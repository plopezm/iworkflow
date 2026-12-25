package models

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxPromptLength is the longest system prompt, in characters.
const maxPromptLength = 20000

// Toolset names a group of tools a bot may be given.
type Toolset string

const (
	// ToolMemory saves, edits and deletes the bot's own memories.
	ToolMemory Toolset = "memory"
	// ToolSessionSearch searches past conversations and runs.
	ToolSessionSearch Toolset = "session_search"
	// ToolSkillManage creates and edits the bot's own skills.
	ToolSkillManage Toolset = "skill_manage"
	// ToolCronJobs manages the bot's own schedules.
	ToolCronJobs Toolset = "cronjob_manage"
	// ToolNotify shows a notification in the app.
	ToolNotify Toolset = "notify"
	// ToolHTTP makes outgoing HTTP requests.
	ToolHTTP Toolset = "http_request"
	// ToolSkills lists and views the markdown skills of the bot (skills_list, skill_view).
	ToolSkills Toolset = "skills"
	// ToolSkillScripts runs the executable skills of the bot (skill_run).
	ToolSkillScripts Toolset = "skill_scripts"
	// ToolFS reads, writes and edits files inside the bot's directory (read, write, edit).
	ToolFS Toolset = "fs"
	// ToolBash runs shell commands in the bot's directory, through the guard's executor.
	ToolBash Toolset = "bash"
	// ToolWeb reaches the internet (web_search, web_fetch).
	ToolWeb Toolset = "web"
	// ToolIntegrations lists and runs the actions of the external integrations (integrations). Reads run freely; writes ask first.
	ToolIntegrations Toolset = "integrations"
	// ToolWorkspaces lists the registered workspaces and registers a folder as one (workspaces). Registering asks first.
	ToolWorkspaces Toolset = "workspaces"
	// ToolTasks lists and reads the tasks, and creates and starts them (tasks). Creating and starting ask first.
	ToolTasks Toolset = "tasks"
	// ToolKnowledge adds text and web pages as the bot's knowledge sources, lists them and removes one (knowledge). It is off
	// by default, and a web page goes through the same guarded fetch as web_fetch.
	ToolKnowledge Toolset = "knowledge"
)

var allToolsets = [...]Toolset{ToolMemory, ToolSessionSearch, ToolSkillManage, ToolCronJobs, ToolNotify, ToolHTTP, ToolSkills, ToolSkillScripts, ToolFS, ToolBash, ToolWeb, ToolIntegrations, ToolWorkspaces, ToolTasks, ToolKnowledge}

// Toolsets returns every known toolset, in display order.
func Toolsets() []Toolset { return append([]Toolset(nil), allToolsets[:]...) }

// Effort is how much reasoning the chat model is asked to spend; empty leaves the provider default.
type Effort string

const (
	// EffortLow asks for little reasoning.
	EffortLow Effort = "low"
	// EffortMedium asks for balanced reasoning.
	EffortMedium Effort = "medium"
	// EffortHigh asks for deep reasoning.
	EffortHigh Effort = "high"
)

// ModelRef is a model served by one provider.
type ModelRef struct {
	ProviderID string
	Model      string
}

// IsZero reports whether no model is set.
func (m ModelRef) IsZero() bool { return m.ProviderID == "" && m.Model == "" }

// BotSpec is the editable data of a bot.
type BotSpec struct {
	Name         string
	SystemPrompt string
	Chat         ModelRef
	Embedding    ModelRef
	// Effort is optional; Workdir is the absolute directory the bot is confined to.
	Effort   Effort
	Workdir  string
	Toolsets []Toolset
	Paused   bool
}

// Bot is a configured agent: a system prompt, a chat model with its effort, an optional embeddings model for its
// memory, the directory it is confined to and the toolsets it may use. A paused bot never runs its schedules.
type Bot struct {
	id           string
	name         string
	systemPrompt string
	chat         ModelRef
	embedding    ModelRef
	effort       Effort
	workdir      string
	// workdirReal is the real path the directory had when the bot was saved; empty means no record yet.
	workdirReal string
	toolsets    []Toolset
	paused      bool
}

// NewBot validates the spec and builds the bot. The id must be a safe file name (see ValidateID), because the bot's
// memory file is named after it. The chat model and the workdir are required; the embeddings model is optional but
// must carry both provider and model. The workdir must be an absolute path and is stored cleaned. Toolsets are
// deduplicated and sorted.
func NewBot(id string, spec BotSpec) (Bot, error) {
	if err := ValidateID(id); err != nil {
		return Bot{}, fmt.Errorf("%w: %w", berrors.ErrInvalidBot, err)
	}
	name := strings.TrimSpace(spec.Name)
	systemPrompt := spec.SystemPrompt
	chat := ModelRef{ProviderID: strings.TrimSpace(spec.Chat.ProviderID), Model: strings.TrimSpace(spec.Chat.Model)}
	embedding := ModelRef{ProviderID: strings.TrimSpace(spec.Embedding.ProviderID), Model: strings.TrimSpace(spec.Embedding.Model)}
	workdir := strings.TrimSpace(spec.Workdir)
	if workdir != "" {
		workdir = filepath.Clean(workdir)
	}
	switch {
	case name == "":
		return Bot{}, invalidBot("the name is required")
	case utf8.RuneCountInString(name) > maxNameLength:
		return Bot{}, invalidBot("the name is too long")
	case utf8.RuneCountInString(systemPrompt) > maxPromptLength:
		return Bot{}, invalidBot("the system prompt is too long")
	case chat.ProviderID == "" || chat.Model == "":
		return Bot{}, invalidBot("the chat provider and model are required")
	case (embedding.ProviderID == "") != (embedding.Model == ""):
		return Bot{}, invalidBot("the embeddings provider and model go together")
	case spec.Effort != "" && spec.Effort != EffortLow && spec.Effort != EffortMedium && spec.Effort != EffortHigh:
		return Bot{}, invalidBot(fmt.Sprintf("%q is not an effort", spec.Effort))
	case workdir == "":
		return Bot{}, invalidBot("the directory is required")
	case !filepath.IsAbs(workdir):
		return Bot{}, invalidBot("the directory must be an absolute path")
	}
	clean, err := normalizeToolsets(spec.Toolsets)
	if err != nil {
		return Bot{}, err
	}
	return Bot{
		id: id, name: name, systemPrompt: systemPrompt, chat: chat, embedding: embedding,
		effort: spec.Effort, workdir: workdir, toolsets: clean, paused: spec.Paused,
	}, nil
}

func normalizeToolsets(toolsets []Toolset) ([]Toolset, error) {
	known := map[Toolset]bool{}
	for _, toolset := range allToolsets {
		known[toolset] = true
	}
	seen := map[Toolset]bool{}
	clean := make([]Toolset, 0, len(toolsets))
	for _, toolset := range toolsets {
		if !known[toolset] {
			return nil, invalidBot(fmt.Sprintf("%q is not a toolset", toolset))
		}
		if !seen[toolset] {
			seen[toolset] = true
			clean = append(clean, toolset)
		}
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i] < clean[j] })
	return clean, nil
}

// ID is the stable identifier of the bot.
func (b Bot) ID() string { return b.id }

// Name is the label of the bot.
func (b Bot) Name() string { return b.name }

// SystemPrompt is the standing instruction of the bot.
func (b Bot) SystemPrompt() string { return b.systemPrompt }

// Chat is the model that answers.
func (b Bot) Chat() ModelRef { return b.chat }

// Embedding is the model that indexes the memory; zero when the bot uses lexical search only.
func (b Bot) Embedding() ModelRef { return b.embedding }

// Effort is the reasoning effort asked of the chat model; empty means the provider default.
func (b Bot) Effort() Effort { return b.effort }

// Workdir is the absolute directory the bot is confined to; leaving it needs the user's permission.
func (b Bot) Workdir() string { return b.workdir }

// RealWorkdir is the real path the directory had when the bot was saved, or empty when no record exists yet.
func (b Bot) RealWorkdir() string { return b.workdirReal }

// WithRealWorkdir returns the bot with real recorded as the real path of its directory. real is empty (no record) or an
// absolute clean path; the bot itself is not changed.
func (b Bot) WithRealWorkdir(real string) (Bot, error) {
	if real != "" && (!filepath.IsAbs(real) || filepath.Clean(real) != real || strings.ContainsRune(real, 0)) {
		return Bot{}, invalidBot("the recorded directory must be an absolute clean path")
	}
	b.workdirReal = real
	return b, nil
}

// Toolsets returns a copy of the enabled toolsets, sorted.
func (b Bot) Toolsets() []Toolset { return append([]Toolset(nil), b.toolsets...) }

// Has reports whether the toolset is enabled.
func (b Bot) Has(toolset Toolset) bool {
	for _, enabled := range b.toolsets {
		if enabled == toolset {
			return true
		}
	}
	return false
}

// Paused reports whether the bot is stopped: it neither answers schedules nor runs jobs.
func (b Bot) Paused() bool { return b.paused }

func invalidBot(reason string) error { return fmt.Errorf("%w: %s", berrors.ErrInvalidBot, reason) }
