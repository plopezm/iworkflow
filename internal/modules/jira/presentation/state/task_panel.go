package state

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"iworkflow/internal/modules/jira/infrastructure/adapters/inbound/dto"
)

// TaskPanelView is everything the Jira panel of a task shows. The handler builds it from the use cases; the template
// only renders it. The form fields keep what the user typed when an action fails, so nothing is lost.
type TaskPanelView struct {
	TaskID string

	// Issue is the issue linked to the task; nil when the task has none.
	Issue       *dto.IssueDTO
	Comments    []dto.CommentDTO
	CommentsErr string
	// Links are the web links of the issue, such as the merge requests of its tasks; LinksErr is a failed read.
	Links          []dto.RemoteLinkDTO
	LinksErr       string
	Transitions    []dto.TransitionDTO
	TransitionsErr string
	// SelectedTransition is the transition the user chose when it failed, so the select keeps it.
	SelectedTransition string
	// LinkKey is the key the user typed when linking failed.
	LinkKey string
	// ActionErr is the outcome of the last action when it failed; shown inline in the panel.
	ActionErr string

	// Finished is true when the task has ended its work; the worklog is then offered as a banner.
	Finished bool
	// Pending is true when there is time not logged yet. Nothing pending disables the register button.
	Pending bool
	// ProposedTime is the proposed time in Jira format (`1h 30m`); empty when nothing is pending.
	ProposedTime string
	// TimeText and Description are the worklog form values; AlsoComment is its optional checkbox.
	TimeText    string
	Description string
	AlsoComment bool
	// Logged is the total logged for the task in Jira format; empty when nothing was logged yet.
	Logged   string
	Worklogs []dto.WorklogDTO
	// WorklogErr is a failure to read the worklog data; the form is still shown.
	WorklogErr string
}

// RootID is the element the panel renders into. Every action answers with it, swapped as a whole.
func (v TaskPanelView) RootID() string {
	return "jira-task-panel-" + v.TaskID
}

// Path is the address of one action of the panel of this task.
func (v TaskPanelView) Path(action string) string {
	return "/jira/tasks/" + v.TaskID + "/" + action
}

// Linked tells whether the task has an issue. The worklog form and the refresh need one.
func (v TaskPanelView) Linked() bool {
	return v.Issue != nil
}

// ShowBanner tells whether the finished-task banner offers a worklog: the task ended and time is pending.
func (v TaskPanelView) ShowBanner() bool {
	return v.Linked() && v.Finished && v.Pending
}

// HasLogged tells whether any worklog was registered for the task.
func (v TaskPanelView) HasLogged() bool {
	return v.Logged != ""
}

// latestCommentCount bounds the comments the panel lists: the panel is a summary, the page has the rest.
const latestCommentCount = 3

// SafeLinkURL reports whether a Jira link may be rendered as an anchor. Anyone can add a remote link in Jira, so only
// http and https are clickable; any other scheme (for example javascript:) is shown as plain text.
func SafeLinkURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return (scheme == "http" || scheme == "https") && parsed.Host != ""
}

// LatestComments returns the most recent comments of the issue, oldest first, at most latestCommentCount of them.
func (v TaskPanelView) LatestComments() []dto.CommentDTO {
	if len(v.Comments) <= latestCommentCount {
		return v.Comments
	}
	return v.Comments[len(v.Comments)-latestCommentCount:]
}

// TransitionLabel is the text of a transition button: the status it leads to, plus the transition name when another
// transition leads to the same status, so two buttons never look alike.
func (v TaskPanelView) TransitionLabel(transition dto.TransitionDTO) string {
	for _, other := range v.Transitions {
		if other.ID != transition.ID && other.ToStatus == transition.ToStatus {
			return transition.Name + " → " + transition.ToStatus
		}
	}
	return transition.ToStatus
}

// StatusOption is one segment of the status selector. The current status has no transition.
type StatusOption struct {
	Status       string
	Label        string
	TransitionID string
	Name         string
	Current      bool
}

// StatusOptions lists the current status and the ones Jira offers in workflow order, so choosing one does not move
// the others. A transition back into the current status is left out: that status is already selected.
func (v TaskPanelView) StatusOptions() []StatusOption {
	current := v.Issue.Status
	options := []StatusOption{{Status: current, Label: current, Current: true}}
	for _, transition := range v.Transitions {
		if transition.ToStatus == current {
			continue
		}
		options = append(options, StatusOption{
			Status:       transition.ToStatus,
			Label:        v.TransitionLabel(transition),
			TransitionID: transition.ID,
			Name:         transition.Name,
		})
	}
	slices.SortStableFunc(options, func(a, b StatusOption) int {
		return cmp.Or(
			cmp.Compare(workflowRank(a.Status), workflowRank(b.Status)),
			cmp.Compare(a.Status, b.Status),
			cmp.Compare(a.TransitionID, b.TransitionID),
		)
	})
	return options
}

// StatusOptionID keys a segment by its text, so a morph keeps each button with its status.
func (v TaskPanelView) StatusOptionID(option StatusOption) string {
	return v.RootID() + "-status-" + url.PathEscape(option.Label)
}

// workflowRank places a status along the usual workflow: to do, working, blocked, review, done.
func workflowRank(status string) int {
	switch StatusVariant(status) {
	case "working":
		return 1
	case "attention":
		return 2
	case "review":
		return 3
	case "done":
		return 4
	default:
		return 0
	}
}
