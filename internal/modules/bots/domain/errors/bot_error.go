// Package errors holds the business errors of the bots module.
package errors

import (
	"errors"
	"fmt"
)

// Sentinel errors. Callers test them with errors.Is.
var (
	// ErrInvalidBot means a field of the bot breaks an invariant.
	ErrInvalidBot = errors.New("invalid bot")
	// ErrBotNotFound means no bot has the requested id.
	ErrBotNotFound = errors.New("bot not found")
	// ErrInvalidProvider means a field of the model provider breaks an invariant.
	ErrInvalidProvider = errors.New("invalid provider")
	// ErrProviderNotFound means no provider has the requested id.
	ErrProviderNotFound = errors.New("provider not found")
	// ErrInvalidFetchException means a web_fetch or http_request exception breaks an invariant: its port is outside 0-65535
	// (0 is any port of the host). Nothing is stored.
	ErrInvalidFetchException = errors.New("invalid fetch exception")
	// ErrProviderInUse means a bot still uses the provider, so it cannot be deleted.
	ErrProviderInUse = errors.New("provider in use")
	// ErrRepository means the storage failed.
	ErrRepository = errors.New("bot storage failed")
	// ErrInvalidID means an id is not a safe name: only ASCII letters, digits, '-' and '_', at most 64 characters.
	// Ids become file names, so anything else is refused before a path is built.
	ErrInvalidID = errors.New("invalid id")
	// ErrInvalidMemory means a memory, its content or a memory query breaks an invariant.
	ErrInvalidMemory = errors.New("invalid memory")
	// ErrMemoryNotFound means the bot has no memory with the requested id.
	ErrMemoryNotFound = errors.New("memory not found")
	// ErrInvalidKnowledge means a knowledge source breaks an invariant: its kind, name, address or content.
	ErrInvalidKnowledge = errors.New("invalid knowledge")
	// ErrKnowledgeNotFound means the bot has no knowledge source with the requested id.
	ErrKnowledgeNotFound = errors.New("knowledge source not found")
	// ErrKnowledgeLimit means the bot keeps the most knowledge sources it can; one must be removed before another is added.
	ErrKnowledgeLimit = errors.New("knowledge source limit reached")
	// ErrInvalidSession means a session, a message or its role or kind breaks an invariant.
	ErrInvalidSession = errors.New("invalid session")
	// ErrSessionNotFound means the bot has no session with the requested id.
	ErrSessionNotFound = errors.New("session not found")
	// ErrEmptyMessage means a chat message has no text: nothing is sent.
	ErrEmptyMessage = errors.New("empty message")
	// ErrTurnInProgress means the conversation already has an answer in progress; a second message waits for it to end.
	ErrTurnInProgress = errors.New("a reply is already in progress in this conversation")
	// ErrTurnNotRunning means the conversation has no answer in progress, so there is nothing to stop.
	ErrTurnNotRunning = errors.New("no reply is in progress in this conversation")
	// ErrChatStopped means the chat is not running (iworkflow has not started it yet, or it is shutting down).
	ErrChatStopped = errors.New("chat is not running")
	// ErrChatRunning means the chat already runs; only one Run drives it.
	ErrChatRunning = errors.New("chat is already running")
	// ErrMemoryStorage means the bot's memory file could not be opened, read, written or removed.
	ErrMemoryStorage = errors.New("bot memory storage failed")
	// ErrEmbedding means the embeddings could not be computed; the memory is then kept lexical-only.
	ErrEmbedding = errors.New("embedding failed")
	// ErrEmbeddingsUnsupported means the provider of the model does not serve embeddings (Anthropic is chat only).
	ErrEmbeddingsUnsupported = errors.New("provider does not serve embeddings")
	// ErrBotPaused means the bot is paused, so it does not run.
	ErrBotPaused = errors.New("bot is paused")
	// ErrRunLimit means a run reached its iteration limit before the model answered without tool calls.
	ErrRunLimit = errors.New("run reached its iteration limit")
	// ErrProviderRequest means a call to a model provider failed: the network, or a non-2xx answer. Its message never
	// carries the provider secret.
	ErrProviderRequest = errors.New("model provider request failed")
	// ErrProviderResponse means a model provider answered with something the adapter cannot read.
	ErrProviderResponse = errors.New("unexpected model provider response")
	// ErrInvalidSkill means a skill breaks an invariant: its name, description, kind, instructions, command, input
	// schema or timeout, or a name reserved for a built-in tool.
	ErrInvalidSkill = errors.New("invalid skill")
	// ErrSkillNotFound means the bot has no skill with the requested name.
	ErrSkillNotFound = errors.New("skill not found")
	// ErrSkillExists means the bot already has a skill with that name.
	ErrSkillExists = errors.New("skill already exists")
	// ErrInvalidSkillInput means the input a model sent does not satisfy the input schema of a script skill.
	ErrInvalidSkillInput = errors.New("invalid skill input")
	// ErrSkillPath means a script skill names a path outside the bot's directory, directly or through a symbolic link.
	ErrSkillPath = errors.New("script path is outside the bot's directory")
	// ErrInvalidSchedule means a schedule breaks an invariant: its name, prompt, skills, when or time zone, or a when
	// that cannot be read or lies in the past. The message says which.
	ErrInvalidSchedule = errors.New("invalid schedule")
	// ErrScheduleNotFound means the bot has no schedule with the requested id. Another bot's schedule is reported the same
	// way, so an id reveals nothing about other bots.
	ErrScheduleNotFound = errors.New("schedule not found")
	// ErrScheduleCompleted means a one-shot schedule already ran, so it cannot be resumed; run it now instead.
	ErrScheduleCompleted = errors.New("schedule already completed")
	// ErrScheduleLimit means the bot already has the most schedules it may keep.
	ErrScheduleLimit = errors.New("too many schedules for this bot")
	// ErrScheduleRunning means the schedule already has a run in progress, so a second one is refused.
	ErrScheduleRunning = errors.New("schedule is already running")
	// ErrTooManyRuns means the scheduler already runs the most executions it allows at once.
	ErrTooManyRuns = errors.New("too many runs in progress")
	// ErrSchedulerStopped means the scheduler is not running, so it cannot start or stop a run.
	ErrSchedulerStopped = errors.New("scheduler is not running")
	// ErrSchedulerRunning means Run was called on a scheduler that already runs.
	ErrSchedulerRunning = errors.New("scheduler is already running")
	// ErrExecutionNotFound means the bot has no execution with the requested id.
	ErrExecutionNotFound = errors.New("execution not found")
	// ErrExecutionNotRunning means the execution is not in progress (it finished, or it never existed for this bot).
	ErrExecutionNotRunning = errors.New("execution is not running")
	// ErrInvalidNotification means a notification's title or body breaks an invariant.
	ErrInvalidNotification = errors.New("invalid notification")
	// ErrNotificationExists means a notification with the id is already stored, so the notice it carries was given before.
	ErrNotificationExists = errors.New("notification already stored")
	// ErrInvalidChange means a change of the history breaks an invariant: its entity, action, actor, states or id.
	ErrInvalidChange = errors.New("invalid change")
	// ErrChangeNotFound means the bot has no change in its history with the requested id.
	ErrChangeNotFound = errors.New("change not found")
	// ErrChangeReverted means the change was already reverted, so it cannot be reverted again.
	ErrChangeReverted = errors.New("change already reverted")
	// ErrRevertConflict means the memory or skill a change touched changed after that change, so reverting it would
	// overwrite the later work. Nothing is changed; the later change must be reverted first.
	ErrRevertConflict = errors.New("revert conflicts with a later change")
	// ErrScriptSkillForbidden means the bot tried to create, edit or delete a script skill. Script skills run commands, so
	// only the user, who grants them, may create or change one.
	ErrScriptSkillForbidden = errors.New("the bot cannot create or change a script skill")

	// ErrInvalidWebSearch means the web search settings are refused: an unknown provider, a missing address or key, or a
	// stored key that would be sent to another endpoint.
	ErrInvalidWebSearch = errors.New("invalid web search settings")

	// ErrPermissionNotFound means no permission request has the id.
	ErrPermissionNotFound = errors.New("permission request not found")

	// ErrPermissionDecided means the permission request already has the user's decision.
	ErrPermissionDecided = errors.New("permission request already decided")

	// ErrGrantNotFound means no permission grant has the id.
	ErrGrantNotFound = errors.New("permission grant not found")

	// ErrInvalidPermissionDecision means the decision is not allow once, allow always or deny.
	ErrInvalidPermissionDecision = errors.New("invalid permission decision")

	// ErrInvalidWorkspaceAccess means a workspace assignment breaks an invariant: its workspace id is blank or not valid text.
	ErrInvalidWorkspaceAccess = errors.New("invalid workspace access")
	// ErrWorkspaceNotFound means no registered workspace has the id, so it cannot be assigned to the bot.
	ErrWorkspaceNotFound = errors.New("workspace not found")
	// ErrWorkspaceRefused means a workspace cannot be assigned to a bot: its path is or contains the app data folder or the
	// home folder, or it lies inside the data folder, where the bots' databases and tokens are.
	ErrWorkspaceRefused = errors.New("workspace cannot be given to a bot")
)

// ProviderStatusError is a non-2xx answer of a model provider. Message is the provider's own text, truncated and with
// the secret redacted. Callers read Status with errors.As; errors.Is(err, ErrProviderRequest) holds too.
type ProviderStatusError struct {
	Status  int
	Message string
}

// Error reports the status and the truncated message.
func (e *ProviderStatusError) Error() string {
	return fmt.Sprintf("model provider answered %d: %s", e.Status, e.Message)
}

// Is makes the status error match ErrProviderRequest.
func (e *ProviderStatusError) Is(target error) bool { return target == ErrProviderRequest }
