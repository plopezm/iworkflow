package dto

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"iworkflow/internal/core/i18n"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// Boundary limits of the task forms. The body limit covers the images plus the fields, so an oversized upload
// is refused before it is read into memory.
const (
	MaxBaseBranchLength  = 255
	maxFormBytes         = MaxTaskFormBytes
	MaxTaskFormBytes     = models.MaxAttachmentsPerTask*models.MaxAttachmentBytes + 1<<20
	formMemoryBytes      = 1 << 20
	imagesField          = "images"
	relatedProjectField  = "related_project_id"
	editableProjectField = "project_id"
)

// ProjectBaseBranchPrefix starts the name of the base branch field of an editable project: the field is the prefix
// followed by the workspace id, so each project carries its own branch. The create page names its selects with it.
const ProjectBaseBranchPrefix = "project_base_branch_"

// Link kinds as the form sends them.
const (
	linkKindNext     = "next"
	linkKindParallel = "parallel"
)

// TaskForm is the create or edit form of a task as the browser sent it. Its fields are raw: ToNewTask and
// ToUpdate validate them and refuse the whole form on the first error, so nothing is stored from a rejected form.
type TaskForm struct {
	WorkspaceID string
	Title       string
	Prompt      string
	Priority    string
	// ViewMode is the agent mode of the task; empty makes it follow the default agent mode of the user.
	ViewMode      string
	BaseBranch    string
	MemoryLimit   string
	CPULimit      string
	AgentRuntime  string
	AgentModel    string
	AgentThinking string
	AgentProfile  string
	// Node is the irelay node the task runs on, as the run-on selector sent it; empty is this PC.
	Node     string
	StartNow bool
	// ShowAdvanced says the advanced options were open: the limits count only then (Rust parity). A hidden
	// limit is ignored, not validated, so the default from the settings applies.
	ShowAdvanced bool
	LinkKind     string
	LinkAnchor   string
	// ReturnTo is the screen the create tab was opened from; the create returns there. It is validated where it is used.
	ReturnTo  string
	RemoveIDs []string
	// RelatedProjectIDs are the workspaces the task relates to, as the repeated related_project_id fields sent them.
	// ToNewTask drops the primary and the workspaces that are editable projects too: a workspace in both lists is an
	// editable project only, because the picker holds one mode per workspace and the browser may still send both. The
	// domain trims them, drops the blank ones and the duplicates, and rejects the invalid ones.
	RelatedProjectIDs []string
	// ProjectIDs are the editable projects of a new task, as the repeated project_id fields sent them, in order. ToNewTask
	// drops the primary (the task's own workspace) and the repeated ids, the first occurrence wins.
	ProjectIDs []string
	// ProjectBaseBranches holds the base branch chosen for each editable project, by workspace id. A missing or blank
	// entry means the workspace base branch.
	ProjectBaseBranches map[string]string
	// Images are the files of the multipart "images" field, in the order sent: images and any other file of the task form.
	Images []FormImage
}

// FormImage is an uploaded file. Its type is the one the bytes sniff to, not the one the browser declared.
type FormImage struct {
	Name     string
	MimeType string
	Data     []byte
}

// ErrFormTooLarge is returned when the body of the composer's message is bigger than its upload limit.
var ErrFormTooLarge = formErr(msgFormTooLarge, nil)

// ErrTaskFormTooLarge is returned when the body of a task form is bigger than its upload limit.
var ErrTaskFormTooLarge = formErr(msgTaskFormTooLarge, nil)

// ParseTaskForm reads a multipart task form. The body is capped before parsing, and every image is read up to
// its limit: an image over the limit is refused with its name.
func ParseTaskForm(w http.ResponseWriter, r *http.Request) (TaskForm, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	defer removeUploads(r)
	values, files, err := readFormValues(r, ErrTaskFormTooLarge)
	if err != nil {
		return TaskForm{}, err
	}
	form := TaskForm{
		WorkspaceID:       first(values, "workspace_id"),
		Title:             first(values, "title"),
		Prompt:            first(values, "prompt"),
		Priority:          first(values, "priority"),
		ViewMode:          first(values, "view_mode"),
		BaseBranch:        first(values, "base_branch"),
		MemoryLimit:       first(values, "memory_limit_mb"),
		CPULimit:          first(values, "cpu_limit_percent"),
		AgentRuntime:      first(values, "agent_runtime"),
		AgentModel:        first(values, "agent_model"),
		AgentThinking:     first(values, "agent_thinking"),
		AgentProfile:      first(values, "agent_profile"),
		Node:              first(values, "node_id"),
		StartNow:          first(values, "start_now") == "on",
		ShowAdvanced:      first(values, "show_advanced") == "on",
		LinkKind:          first(values, "link_kind"),
		LinkAnchor:        first(values, "link_anchor"),
		ReturnTo:          first(values, "return_to"),
		RemoveIDs:         values["remove_attachment_ids"],
		RelatedProjectIDs: values[relatedProjectField],
		ProjectIDs:        values[editableProjectField],
	}
	form.ProjectBaseBranches = projectBaseBranches(values, form.ProjectIDs)
	attachments, err := readAttachments(files[imagesField])
	if err != nil {
		return TaskForm{}, err
	}
	form.Images = attachments
	return form, nil
}

// projectBaseBranches reads the base branch field of each editable project, keyed by its trimmed workspace id.
func projectBaseBranches(values url.Values, ids []string) map[string]string {
	branches := make(map[string]string, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		branches[id] = first(values, ProjectBaseBranchPrefix+id)
	}
	return branches
}

// removeUploads deletes the temporary files of a parsed multipart form; the parsers copy what they keep into memory. The
// server removes only the files of the request it received, and a middleware hands the handler a copy of it.
func removeUploads(r *http.Request) {
	if r.MultipartForm == nil {
		return
	}
	if err := r.MultipartForm.RemoveAll(); err != nil {
		slog.Warn("could not delete the temporary files of an upload", "error", err)
	}
}

// readFormValues reads a multipart form, or a url-encoded one (without files). A body over the bound of the form is
// refused with refusal, the wording of the form that was sent; a body that is neither kind is refused.
func readFormValues(r *http.Request, refusal error) (url.Values, map[string][]*multipart.FileHeader, error) {
	err := r.ParseMultipartForm(formMemoryBytes)
	if err == nil {
		return r.MultipartForm.Value, r.MultipartForm.File, nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, nil, refusal
	}
	if !errors.Is(err, http.ErrNotMultipart) {
		return nil, nil, &FormError{Message: msgFormUnreadable, Cause: err}
	}
	mediaType, _, parseErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if parseErr != nil || mediaType != "application/x-www-form-urlencoded" {
		return nil, nil, formErr(msgFormInvalid, nil)
	}
	if err := r.ParseForm(); err != nil {
		return nil, nil, fmt.Errorf("leer el formulario: %w", err)
	}
	return r.PostForm, nil, nil
}

// first is the first value of a form field, or empty when the field was not sent.
func first(values map[string][]string, name string) string {
	if list := values[name]; len(list) > 0 {
		return strings.TrimSpace(list[0])
	}
	return ""
}

// readImages reads every uploaded image of the composer up to the image limit. An empty file input part is not an
// image, and the type of each image is sniffed from its bytes, so a file renamed to .png is judged by what it holds.
func readImages(headers []*multipart.FileHeader) ([]FormImage, error) {
	return readUploads(headers, imageTooBig, imageUnreadable)
}

// readAttachments reads every uploaded file of the task form up to the file limit. Any type is read: the domain decides
// what a file may be. The type of each file is sniffed from its bytes, as for an image.
func readAttachments(headers []*multipart.FileHeader) ([]FormImage, error) {
	return readUploads(headers, fileTooBig, fileUnreadable)
}

// readUploads reads each uploaded file up to the size limit. An empty file input part is skipped, and a file over the
// limit is refused with the wording of its form (tooBig, unreadable).
func readUploads(headers []*multipart.FileHeader, tooBig func(string) *FormError, unreadable func(string) *FormError) ([]FormImage, error) {
	images := make([]FormImage, 0, len(headers))
	for _, header := range headers {
		if header.Filename == "" || header.Size == 0 {
			continue
		}
		if header.Size > models.MaxAttachmentBytes {
			return nil, tooBig(header.Filename)
		}
		data, err := readUpload(header, tooBig, unreadable)
		if err != nil {
			return nil, err
		}
		images = append(images, FormImage{Name: header.Filename, MimeType: http.DetectContentType(data), Data: data})
	}
	return images, nil
}

// imageTooBig is the refusal of an image over the image limit, in the composer's wording.
func imageTooBig(name string) *FormError {
	return formErr(msgImageTooBig, map[string]string{"name": name, "mib": strconv.Itoa(models.MaxImageBytes >> 20)})
}

// fileTooBig is the refusal of a file over the limit, in the task form's wording.
func fileTooBig(name string) *FormError {
	return formErr(msgFileTooBig, map[string]string{"name": name, "mib": strconv.Itoa(models.MaxAttachmentBytes >> 20)})
}

// imageUnreadable is the refusal of an image that cannot be opened, in the composer's wording.
func imageUnreadable(name string) *FormError {
	return formErr(msgImageUnreadable, map[string]string{"name": name})
}

// fileUnreadable is the refusal of a file that cannot be opened, in the task form's wording.
func fileUnreadable(name string) *FormError {
	return formErr(msgFileUnreadable, map[string]string{"name": name})
}

// readUpload reads one uploaded file, up to its limit: a file that grew past the limit is refused.
func readUpload(header *multipart.FileHeader, tooBig func(string) *FormError, unreadable func(string) *FormError) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		refusal := unreadable(header.Filename)
		refusal.Cause = err
		return nil, refusal
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, models.MaxAttachmentBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: no se pudo leer el archivo: %w", header.Filename, err)
	}
	if len(data) > models.MaxAttachmentBytes {
		return nil, tooBig(header.Filename)
	}
	return data, nil
}

// ToNewTask validates the create form and maps it to the domain input. A linked task carries its link, and its
// start request is left to the use case, which never starts a linked task.
func (f TaskForm) ToNewTask() (models.NewTask, *application.TaskLink, error) {
	if _, err := uuid.Parse(f.WorkspaceID); err != nil {
		return models.NewTask{}, nil, formErr(msgWorkspaceInvalid, nil)
	}
	input, err := f.baseTask()
	if err != nil {
		return models.NewTask{}, nil, err
	}
	link, err := f.parseLink()
	if err != nil {
		return models.NewTask{}, nil, err
	}
	attachments, err := f.attachmentsToDomain(0)
	if err != nil {
		return models.NewTask{}, nil, err
	}
	projects, err := f.projectsToDomain()
	if err != nil {
		return models.NewTask{}, nil, err
	}
	input.WorkspaceID = f.WorkspaceID
	input.Attachments = attachments
	input.StartNow = f.StartNow
	input.RelatedProjectIDs = f.relatedToDomain(projects)
	input.Projects = projects
	return input, link, nil
}

// projectsToDomain maps the editable projects of the create form, each with its base branch, in the order chosen. The
// primary workspace, the blank ids and the repeated ids are dropped here (the first occurrence wins), and a branch is
// checked like base_branch. An id that is not a workspace id is kept: the domain refuses it.
func (f TaskForm) projectsToDomain() ([]models.TaskProject, error) {
	own := strings.TrimSpace(f.WorkspaceID)
	var projects []models.TaskProject
	seen := make(map[string]bool, len(f.ProjectIDs))
	for _, raw := range f.ProjectIDs {
		id := strings.TrimSpace(raw)
		if id == "" || id == own || seen[id] {
			continue
		}
		seen[id] = true
		branch, err := parseBaseBranch(f.ProjectBaseBranches[id])
		if err != nil {
			return nil, err
		}
		project := models.TaskProject{WorkspaceID: id}
		if branch != nil {
			project.BaseBranch = *branch
		}
		projects = append(projects, project)
	}
	return projects, nil
}

// relatedToDomain is the related projects of a new task without the primary and without the editable projects, in the
// order sent. An editable project is never also related: the editable one wins, as the form documents it.
func (f TaskForm) relatedToDomain(projects []models.TaskProject) []string {
	own := strings.TrimSpace(f.WorkspaceID)
	editable := make(map[string]bool, len(projects))
	for _, project := range projects {
		editable[project.WorkspaceID] = true
	}
	related := make([]string, 0, len(f.RelatedProjectIDs))
	for _, raw := range f.RelatedProjectIDs {
		id := strings.TrimSpace(raw)
		if id == "" || id == own || editable[id] {
			continue
		}
		related = append(related, id)
	}
	return related
}

// ToUpdate validates the edit form and maps it to the update input. kept is how many stored images the task keeps
// (those not removed), so that the images it ends with stay within the limit.
func (f TaskForm) ToUpdate(kept int) (application.UpdateInput, error) {
	input, err := f.baseTask()
	if err != nil {
		return application.UpdateInput{}, err
	}
	attachments, err := f.attachmentsToDomain(kept)
	if err != nil {
		return application.UpdateInput{}, err
	}
	removed := make([]string, 0, len(f.RemoveIDs))
	for _, id := range f.RemoveIDs {
		if _, parseErr := uuid.Parse(id); parseErr != nil {
			return application.UpdateInput{}, formErr(msgRemovedAttachmentInvalid, nil)
		}
		removed = append(removed, id)
	}
	projects, err := f.projectsToDomain()
	if err != nil {
		return application.UpdateInput{}, err
	}
	return application.UpdateInput{
		Title:             input.Title,
		Prompt:            input.Prompt,
		Priority:          input.Priority,
		Limits:            input.Limits,
		Agent:             input.Agent,
		ViewMode:          input.ViewMode,
		NodeID:            input.NodeID,
		BaseBranch:        input.BaseBranch,
		Attachments:       attachments,
		RemoveIDs:         removed,
		RelatedProjectIDs: f.relatedToDomain(projects),
		ReplaceProjects:   true,
		Projects:          projects,
	}, nil
}

// baseTask validates the fields the create and the edit share: priority, limits and base branch. Title and
// prompt are validated by the domain, which owns their rules.
func (f TaskForm) baseTask() (models.NewTask, error) {
	var err error
	priority := models.DefaultTaskPriority
	if f.Priority != "" {
		parsed, err := models.ParseTaskPriority(f.Priority)
		if err != nil {
			return models.NewTask{}, err //nolint:wrapcheck // the domain error text is user-visible
		}
		priority = parsed
	}
	var memory, cpu *uint32
	var agent models.TaskAgentOptions
	if f.ShowAdvanced {
		memory, err = parseLimit(f.MemoryLimit, msgRAMLimitInvalid)
		if err != nil {
			return models.NewTask{}, err
		}
		cpu, err = parseLimit(f.CPULimit, msgCPULimitInvalid)
		if err != nil {
			return models.NewTask{}, err
		}
		if f.AgentRuntime != "" {
			rt, err := models.ParseRuntimeID(f.AgentRuntime)
			if err != nil {
				return models.NewTask{}, err //nolint:wrapcheck // the domain error text is user-visible
			}
			agent.Runtime = &rt
		}
		agent.ModelProvider, agent.ModelID = parseAgentModel(f.AgentModel)
		if f.AgentThinking != "" {
			thinking := strings.TrimSpace(f.AgentThinking)
			agent.Thinking = &thinking
		}
		if f.AgentProfile != "" {
			profile := strings.TrimSpace(f.AgentProfile)
			agent.Profile = &profile
		}
		if agent.Runtime != nil && agent.Runtime.String() == "cursor" {
			agent.Thinking = nil
			agent.Profile = nil
		}
		if agent.Runtime != nil && agent.Runtime.String() == "claude" {
			agent.Profile = nil
		}
	}
	branch, err := parseBaseBranch(f.BaseBranch)
	if err != nil {
		return models.NewTask{}, err
	}
	return models.NewTask{
		Title:      f.Title,
		Prompt:     f.Prompt,
		Priority:   priority,
		Limits:     models.ResourceLimits{MemoryMB: memory, CPUPercent: cpu},
		Agent:      agent,
		ViewMode:   models.AgentViewMode(strings.TrimSpace(f.ViewMode)),
		NodeID:     strings.TrimSpace(f.Node),
		BaseBranch: branch,
	}, nil
}

func parseAgentModel(raw string) (provider *string, model *string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if strings.Contains(trimmed, "\u0001") {
		p, m, _ := strings.Cut(trimmed, "\u0001")
		return ptrIfNotEmpty(p), ptrIfNotEmpty(m)
	}
	if strings.Contains(trimmed, "/") {
		p, m, _ := strings.Cut(trimmed, "/")
		return ptrIfNotEmpty(p), ptrIfNotEmpty(m)
	}
	return nil, &trimmed
}

func ptrIfNotEmpty(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// parseLimit reads an optional positive whole number. Empty means the default from the settings.
func parseLimit(raw string, invalid i18n.Msg) (*uint32, error) {
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || value == 0 {
		return nil, formErr(invalid, nil)
	}
	limit := uint32(value)
	return &limit, nil
}

// parseBaseBranch checks the base branch. Empty means the workspace base branch. A name that starts with a dash
// would read as a git option, so it is refused.
func parseBaseBranch(raw string) (*string, error) {
	branch := strings.TrimSpace(raw)
	if branch == "" {
		return nil, nil
	}
	if len(branch) > MaxBaseBranchLength {
		return nil, formErr(msgBranchTooLong, map[string]string{"max": strconv.Itoa(MaxBaseBranchLength)})
	}
	if strings.HasPrefix(branch, "-") {
		return nil, formErr(msgBranchInvalid, nil)
	}
	return &branch, nil
}

// parseLink reads the optional dependency of a new task. A kind needs an anchor, and an anchor needs a kind.
func (f TaskForm) parseLink() (*application.TaskLink, error) {
	if f.LinkKind == "" && f.LinkAnchor == "" {
		return nil, nil
	}
	anchor, err := models.ParseTaskID(f.LinkAnchor)
	if err != nil {
		return nil, formErr(msgLinkedTaskInvalid, nil)
	}
	switch f.LinkKind {
	case linkKindNext:
		return &application.TaskLink{Kind: application.LinkNext, Anchor: anchor}, nil
	case linkKindParallel:
		return &application.TaskLink{Kind: application.LinkParallel, Anchor: anchor}, nil
	default:
		return nil, formErr(msgLinkKindInvalid, nil)
	}
}

// attachmentsToDomain validates the new files and encodes them as the domain expects. kept is the number of stored
// attachments the task keeps; the total must stay within models.MaxAttachmentsPerTask.
func (f TaskForm) attachmentsToDomain(kept int) ([]models.FileAttachment, error) {
	if kept+len(f.Images) > models.MaxAttachmentsPerTask {
		return nil, formErr(msgTooManyFiles, map[string]string{"max": strconv.Itoa(models.MaxAttachmentsPerTask)})
	}
	files := make([]models.FileAttachment, 0, len(f.Images))
	for _, file := range f.Images {
		validated, err := models.FileAttachment{
			Name:     file.Name,
			MimeType: file.MimeType,
			Data:     base64.StdEncoding.EncodeToString(file.Data),
		}.Validated()
		if err != nil {
			return nil, err //nolint:wrapcheck // the domain error text is user-visible
		}
		files = append(files, validated)
	}
	return files, nil
}
