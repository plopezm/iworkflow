package application

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Limits of the chat screen: how many conversations it lists, how many messages of one it shows, and how many open
// permission requests it looks at to find the bot's.
const (
	chatSessionsLimit   = 50
	chatTranscriptLimit = 200
	chatPendingLimit    = 200
)

// OpenRequestLister lists the permission requests awaiting the user. The permission book satisfies it.
type OpenRequestLister interface {
	ListOpenRequests(ctx context.Context, limit int) ([]outbound.PermissionRequest, error)
}

// ChatDeps are the collaborators of the chat.
type ChatDeps struct {
	Bots        outbound.BotRepository
	Memory      MemoryDeps
	Runner      TurnRunner
	Permissions OpenRequestLister
}

// Conversation is the transcript of a conversation: its messages, oldest first, and whether older ones were left out.
type Conversation struct {
	Messages []models.Message
	Limited  bool
}

// ChatTurns runs the answers of the chat. A send records the user's message and starts a turn: a goroutine the chat owns,
// on a context Run owns. Run returns only after every send and turn in progress has returned, so a stopped chat leaves nothing
// behind. One conversation has at most one turn in progress: a second message is refused until the first answer ends. A turn
// ends with its answer, or with a note that says how it ended (stopped, interrupted, failed or empty), so a reload shows it.
//
// A bot's chat can also be closed on its own, which is how a deletion stops it: StopBot refuses the bot's new sends, cancels
// its answers and waits until each has recorded its ending; ReopenBot undoes the closing when the deletion fails.
type ChatTurns struct {
	deps ChatDeps

	// mu guards everything below. wg counts the sends and turns in progress, from the moment a send is accepted until its
	// answer has recorded its ending: Run waits on wg after it has stopped accepting, and no send is added after that.
	mu      sync.Mutex
	running bool
	base    context.Context
	turns   map[string]*chatTurn
	// work counts, per bot, the sends and turns in progress; closed holds the bots whose chat is stopped.
	work   map[string]*botWork
	closed map[string]bool
	wg     sync.WaitGroup
}

// botWork counts one bot's sends and turns in progress. idle is open while count is above zero and closed when it drops back
// to zero, so StopBot can wait for the bot without waiting for the others.
type botWork struct {
	count int
	idle  chan struct{}
}

// chatTurn is an answer in progress. stopped is set under ChatTurns.mu when someone asks the answer to stop, or when the bot's
// chat is closed.
type chatTurn struct {
	botID   string
	ctx     context.Context
	cancel  context.CancelFunc
	stopped bool
}

// NewChatTurns builds the chat. It does nothing until Run.
func NewChatTurns(deps ChatDeps) *ChatTurns {
	return &ChatTurns{
		deps:   deps,
		turns:  map[string]*chatTurn{},
		work:   map[string]*botWork{},
		closed: map[string]bool{},
	}
}

// Accepting reports whether Run is active. Sends are refused until it is.
func (c *ChatTurns) Accepting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// Run accepts sends until ctx ends. When ctx ends, every turn in progress is cancelled, and Run returns once each send and each
// turn has recorded its ending. It fails with ErrChatRunning when the chat already runs.
func (c *ChatTurns) Run(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return berrors.ErrChatRunning
	}
	c.running = true
	c.base = ctx
	c.mu.Unlock()

	<-ctx.Done()

	c.mu.Lock()
	c.running = false
	for _, turn := range c.turns {
		turn.cancel()
	}
	c.mu.Unlock()
	c.wg.Wait()
	return nil
}

// Send records the user's message in a conversation and starts its answer. An empty sessionID starts a new conversation,
// and the returned id is the conversation the answer belongs to. It fails with ErrEmptyMessage, ErrBotNotFound,
// ErrBotPaused, ErrSessionNotFound (an unknown conversation, or a scheduled run), ErrTurnInProgress (the conversation has an
// answer still in progress) or ErrChatStopped (the chat is not running, or the bot's chat is closed). A refused message records
// nothing. A message that is stored is never refused: if the chat stops after it was stored, its answer ends with a note that
// says so, and the send succeeds.
func (c *ChatTurns) Send(ctx context.Context, botID string, sessionID string, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("send message: %w", berrors.ErrEmptyMessage)
	}
	if err := c.enter(botID); err != nil {
		return "", fmt.Errorf("send message: %w", err)
	}
	started := false
	defer func() {
		if !started {
			c.leave(botID)
		}
	}()
	bot, err := c.deps.Bots.GetBot(ctx, botID)
	if err != nil {
		return "", fmt.Errorf("send message: read bot: %w", err)
	}
	if bot.Paused() {
		return "", fmt.Errorf("send message: %w", berrors.ErrBotPaused)
	}
	if sessionID == "" {
		sessionID = c.deps.Memory.IDs.NewID()
	} else if err := c.checkConversation(ctx, botID, sessionID); err != nil {
		return "", fmt.Errorf("send message: %w", err)
	}
	turn, err := c.reserve(botID, sessionID)
	if err != nil {
		return "", fmt.Errorf("send message: %w", err)
	}
	// The message is recorded before the answer starts: the screen shows it at once, and a refused send never gets here.
	if _, err := NewRecordMessage(c.deps.Memory).Execute(ctx, botID, MessageInput{
		SessionID: sessionID, Kind: models.SessionChat, Role: models.RoleUser, Content: text,
	}); err != nil {
		c.release(botID, sessionID)
		return "", fmt.Errorf("send message: %w", err)
	}
	// From here the message is stored, so the send cannot fail. A turn that was cancelled meanwhile ends at once, with its note.
	input := RunInput{BotID: botID, SessionID: sessionID, Text: text, Instruction: text, Kind: models.SessionChat, UserRecorded: true}
	started = true
	c.start(botID, sessionID, turn, input)
	return sessionID, nil
}

// Stop asks the answer of a conversation to stop. It is recorded as stopped when the answer ends. It fails with
// ErrTurnNotRunning when the conversation has no answer in progress.
func (c *ChatTurns) Stop(_ context.Context, botID string, sessionID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn, ok := c.turns[turnKey(botID, sessionID)]
	if !ok {
		return fmt.Errorf("stop reply: %w", berrors.ErrTurnNotRunning)
	}
	turn.stopped = true
	turn.cancel()
	return nil
}

// StopBot closes the bot's chat: its sends are refused from now on, its answers are stopped, and it returns once each of them
// has recorded its ending, or when ctx ends first. It is the chat's part of deleting the bot. ReopenBot undoes it.
func (c *ChatTurns) StopBot(ctx context.Context, botID string) error {
	c.mu.Lock()
	c.closed[botID] = true
	for _, turn := range c.turns {
		if turn.botID == botID {
			turn.stopped = true
			turn.cancel()
		}
	}
	var idle chan struct{}
	if work := c.work[botID]; work != nil {
		idle = work.idle
	}
	c.mu.Unlock()
	if idle == nil {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("stop the chat of bot %s: %w", botID, ctx.Err())
	}
}

// ReopenBot lets the bot's chat accept sends again after StopBot. The deletion calls it when it fails.
func (c *ChatTurns) ReopenBot(botID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.closed, botID)
}

// Running reports whether the conversation has an answer in progress.
func (c *ChatTurns) Running(botID string, sessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.turns[turnKey(botID, sessionID)]
	return ok
}

// Stopping reports whether the conversation's answer in progress is being stopped. It is false when there is none.
func (c *ChatTurns) Stopping(botID string, sessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	turn, ok := c.turns[turnKey(botID, sessionID)]
	return ok && turn.stopped
}

// Sessions lists the bot's conversations, the one written to last first. Scheduled runs are not listed.
func (c *ChatTurns) Sessions(ctx context.Context, botID string) (sessions []models.SessionSummary, err error) {
	_, store, err := openBotMemory(ctx, c.deps.Memory, botID)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer closeStore(store, &err)
	sessions, err = store.ListSessions(ctx, models.SessionChat, chatSessionsLimit)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	return sessions, nil
}

// Transcript returns the last messages of a conversation. It fails with ErrSessionNotFound for an unknown conversation and
// for a scheduled run, which is not a conversation.
func (c *ChatTurns) Transcript(ctx context.Context, botID string, sessionID string) (conversation Conversation, err error) {
	_, store, err := openBotMemory(ctx, c.deps.Memory, botID)
	if err != nil {
		return Conversation{}, fmt.Errorf("read conversation: %w", err)
	}
	defer closeStore(store, &err)
	session, err := store.GetSession(ctx, sessionID)
	if err != nil {
		return Conversation{}, fmt.Errorf("read conversation: %w", err)
	}
	if session.Kind() != models.SessionChat {
		return Conversation{}, fmt.Errorf("read conversation: %w: a scheduled run is not a conversation", berrors.ErrSessionNotFound)
	}
	messages, err := store.ListMessages(ctx, sessionID, chatTranscriptLimit+1)
	if err != nil {
		return Conversation{}, fmt.Errorf("read conversation: %w", err)
	}
	if len(messages) > chatTranscriptLimit {
		return Conversation{Messages: messages[len(messages)-chatTranscriptLimit:], Limited: true}, nil
	}
	return Conversation{Messages: messages}, nil
}

// PendingPermissions returns the permission requests of this bot that await the user. The chat only lists them: the user
// answers them on the permissions screen, and the bot never does.
func (c *ChatTurns) PendingPermissions(ctx context.Context, botID string) ([]outbound.PermissionRequest, error) {
	requests, err := c.deps.Permissions.ListOpenRequests(ctx, chatPendingLimit)
	if err != nil {
		return nil, fmt.Errorf("list permission requests: %w", err)
	}
	var pending []outbound.PermissionRequest
	for _, request := range requests {
		if request.Actor == botID {
			pending = append(pending, request)
		}
	}
	return pending, nil
}

// checkConversation fails with ErrSessionNotFound unless the conversation exists and is a chat.
func (c *ChatTurns) checkConversation(ctx context.Context, botID string, sessionID string) (err error) {
	_, store, err := openBotMemory(ctx, c.deps.Memory, botID)
	if err != nil {
		return fmt.Errorf("open conversation: %w", err)
	}
	defer closeStore(store, &err)
	session, err := store.GetSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("check conversation: %w", err)
	}
	if session.Kind() != models.SessionChat {
		return fmt.Errorf("%w: a scheduled run is not a conversation", berrors.ErrSessionNotFound)
	}
	return nil
}

// enter counts a send of the bot in progress. It fails with ErrChatStopped when the chat does not run or the bot's chat is closed.
// Every enter is matched by one leave.
func (c *ChatTurns) enter(botID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running || c.closed[botID] {
		return berrors.ErrChatStopped
	}
	work := c.work[botID]
	if work == nil {
		work = &botWork{}
		c.work[botID] = work
	}
	if work.count == 0 {
		work.idle = make(chan struct{})
	}
	work.count++
	c.wg.Add(1)
	return nil
}

// leave ends a send or turn counted by enter.
func (c *ChatTurns) leave(botID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	work := c.work[botID]
	work.count--
	if work.count == 0 {
		close(work.idle)
		delete(c.work, botID)
	}
	c.wg.Done()
}

// reserve takes the conversation's one turn slot. It fails when the chat does not run, the bot's chat is closed, or the slot is
// taken.
func (c *ChatTurns) reserve(botID string, sessionID string) (*chatTurn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running || c.closed[botID] {
		return nil, berrors.ErrChatStopped
	}
	key := turnKey(botID, sessionID)
	if _, busy := c.turns[key]; busy {
		return nil, berrors.ErrTurnInProgress
	}
	ctx, cancel := context.WithCancel(c.base)
	turn := &chatTurn{botID: botID, ctx: ctx, cancel: cancel}
	c.turns[key] = turn
	return turn, nil
}

// release gives the slot back when the turn never starts.
func (c *ChatTurns) release(botID string, sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := turnKey(botID, sessionID)
	if turn, ok := c.turns[key]; ok {
		delete(c.turns, key)
		turn.cancel()
	}
}

// start runs the turn in a goroutine the chat owns. The turn is not bound to the send: it lives on the chat's context, so the
// request that sent the message may end without ending the answer.
func (c *ChatTurns) start(botID string, sessionID string, turn *chatTurn, input RunInput) {
	go c.runTurn(turn.ctx, botID, sessionID, turn, input)
}

// runTurn runs the answer, records how it ended, and frees the slot. The slot is freed before the send is left, so a reader
// that sees the conversation idle also sees its ending. An ending that cannot be recorded is logged with the answer's error:
// the conversation then shows only what was stored, and the next message can still be sent.
func (c *ChatTurns) runTurn(ctx context.Context, botID string, sessionID string, turn *chatTurn, input RunInput) {
	defer c.leave(botID)
	result, err := c.deps.Runner.Execute(ctx, input)
	if content := c.ending(turn, result, err); content != "" {
		// The turn's context may be cancelled already: the ending is recorded on a context that is not.
		if noteErr := c.note(context.WithoutCancel(ctx), botID, sessionID, content); noteErr != nil {
			slog.Error("bots chat: an ending was not recorded",
				"bot", botID, "session", sessionID, "ending", content, "answer_error", err, "error", noteErr)
		}
	}
	c.finish(botID, sessionID, turn)
}

// ending is the note that says how a turn ended, or empty when the recorded answer is the ending.
func (c *ChatTurns) ending(turn *chatTurn, result RunResult, err error) string {
	c.mu.Lock()
	stopped := turn.stopped
	c.mu.Unlock()
	switch {
	case err == nil && strings.TrimSpace(result.Text) == "":
		return NoteEmpty
	case err == nil:
		return ""
	case stopped:
		return NoteStopped
	case turn.ctx.Err() != nil:
		return NoteInterrupted
	default:
		return NoteFailed + ": " + err.Error()
	}
}

// note records a message that says how a turn ended.
func (c *ChatTurns) note(ctx context.Context, botID string, sessionID string, content string) error {
	_, err := NewRecordMessage(c.deps.Memory).Execute(ctx, botID, MessageInput{
		SessionID: sessionID, Kind: models.SessionChat, Role: models.RoleSystem, Content: content,
	})
	if err != nil {
		return fmt.Errorf("record the ending: %w", err)
	}
	return nil
}

// finish frees the conversation's slot and the turn's context.
func (c *ChatTurns) finish(botID string, sessionID string, turn *chatTurn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.turns, turnKey(botID, sessionID))
	turn.cancel()
}

// turnKey identifies a conversation's slot. The bot is part of it, so two bots never share a slot.
func turnKey(botID string, sessionID string) string {
	return botID + "\x00" + sessionID
}
