package components

// CodeHostSettingsCardProps configures the settings card of one provider.
//
// LoadError, when set, replaces the form: the stored settings could not be read. SaveError is the
// message of a failed save; the form then keeps the URL the user typed (BaseURL, InsecureTLS). The
// token is never a prop: the field is always empty, and TokenPlaceholder says whether one is stored.
type CodeHostSettingsCardProps struct {
	ID                 string
	Title              string
	Help               string
	LoadError          string
	SaveError          string
	SaveURL            string
	TestURL            string
	TestResultID       string
	BaseURLLabel       string
	BaseURL            string
	BaseURLPlaceholder string
	TokenLabel         string
	TokenPlaceholder   string
	TokenConfigured    bool
	InsecureTLS        bool
	InsecureTLSLabel   string
	SaveLabel          string
	TestLabel          string
}

// ConnectionResultProps is the answer of the connection test: the authenticated user (OK) or the
// error message. Text is already translated.
type ConnectionResultProps struct {
	Text string
	OK   bool
}

// TaskMergeRequestPanelProps configures the merge request panel that a task screen embeds. The panel
// is a lazy container: it loads its body from MergeRequestPath(TaskID) when it appears, so the
// embedding screen needs no data of its own.
type TaskMergeRequestPanelProps struct {
	TaskID string
	// WorkspaceID picks one project of a multi-project task; empty is the primary one.
	WorkspaceID string
}

// TaskMergeRequestProjectProps is one project of a multi-project task in its merge request tab. Name is the
// heading of its block: the workspace name, or the folder of its worktree when the name is unknown.
// WorkspaceID is empty for the primary project and the workspace of the project otherwise.
type TaskMergeRequestProjectProps struct {
	Name        string
	WorkspaceID string
}

// TaskMergeRequestProjectsProps is the merge request tab of a multi-project task: one titled panel per project,
// in the order given (the primary project first).
type TaskMergeRequestProjectsProps struct {
	TaskID   string
	Projects []TaskMergeRequestProjectProps
}

// TaskMergeRequestBodyProps is the content of the panel after a read or an action.
//
// Error and Notice are shown above the content. Create is set when the task has no request yet (the
// form that opens one); Status is set when it has one. Both are nil when the read failed.
type TaskMergeRequestBodyProps struct {
	TaskID       string
	WorkspaceID  string
	RefreshLabel string
	Error        string
	Notice       string
	Create       *CreateRequestProps
	Status       *MergeRequestStatusProps
}

// SyncProps is the sync strip: how far the branch is from origin and the push that closes the gap.
//
// State is ahead (commits to push), unpublished (origin has no copy), pushed (just confirmed), synced
// (nothing to push) or failed (the last push did not work). Text is the headline, already translated, and
// Count is the number shown in bold at its start, when there is one. Action is the button label; it is
// empty when there is nothing to push.
type SyncProps struct {
	TaskID      string
	WorkspaceID string
	State       string
	Count       string
	Text        string
	Action      string
	Pushing     string
	Hint        string
}

// CreateRequestProps configures the form that opens a merge request. Title keeps the typed title when
// the creation fails. Note is the tooltip of the submit button.
type CreateRequestProps struct {
	Intro            string
	TitleLabel       string
	TitlePlaceholder string
	Title            string
	Note             string
	Action           string
	// Sync is the strip under the intro.
	Sync SyncProps
}

// BadgeProps is a semantic label: Variant is one of ok, warn, error, info, muted.
type BadgeProps struct {
	Text    string
	Variant string
}

// PipelineProps is the latest CI run of a request with its jobs. Summary is the one-line digest
// ("5/6 jobs"); Jobs lists the failed ones first. Expanded opens the job list, which is collapsed
// unless something failed.
type PipelineProps struct {
	Title     string
	Status    BadgeProps
	Summary   string
	WebURL    string
	OpenLabel string
	Expanded  bool
	Jobs      []PipelineJobProps
}

// PipelineJobProps is one CI job.
type PipelineJobProps struct {
	Status     BadgeProps
	Name       string
	StageLabel string
	WebURL     string
	LogLabel   string
}

// MergeRequestStatusProps configures an existing request.
//
// Phase is the single derived state of the request (ready, ci_running, ci_failed, conflicts, blocked,
// merged or closed) and PhaseBadge its label: the user reads one state instead of combining several.
// Open enables the actions (merge and push); MergeReady makes the merge button the primary one.
// Confirm replaces the merge button with the confirmation panel. NoPipeline is the text shown when
// Pipeline is nil.
type MergeRequestStatusProps struct {
	TaskID      string
	WorkspaceID string
	Heading     string
	Branches    string
	Phase       string
	PhaseBadge  BadgeProps
	WebURL      string
	OpenLabel   string
	Pipeline    *PipelineProps
	NoPipeline  string
	Open        bool
	MergeReady  bool
	Confirm     bool
	// ConfirmMessage is the question of the confirmation panel.
	ConfirmMessage string
	// RemoveBranchLabel is the checkbox that also deletes the source branch on merge.
	RemoveBranchLabel string
	// SquashLabel is the checkbox that squashes the commits on merge.
	SquashLabel string
	MergeLabel  string
	MergeButton string
	// Sync is the strip under the heading; it is not shown once merged.
	Sync SyncProps
	// Polling asks the panel to reload itself until the request settles (CI or merge check running).
	Polling bool
	// PollPath is the endpoint of that reload, carrying the number of the next poll.
	PollPath string
	// PollPaused is the note shown when the reloads stopped at the cap while the CI still runs; empty otherwise.
	PollPaused string
	// Merged shows MergedNotice as a success banner.
	Merged       bool
	MergedNotice string
}
