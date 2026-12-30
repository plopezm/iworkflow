package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// errKnowledgeJobsClosed is what Start answers once the jobs are closed (the app is shutting down).
var errKnowledgeJobsClosed = errors.New("the knowledge sources are closed: the app is shutting down")

// KnowledgeJobState is where a background ingest of a file or a folder stands.
type KnowledgeJobState string

const (
	// KnowledgeRunning is an ingest that has not finished.
	KnowledgeRunning KnowledgeJobState = "running"
	// KnowledgeDone is an ingest that stored its source.
	KnowledgeDone KnowledgeJobState = "done"
	// KnowledgeFailed is an ingest that stored nothing; Err says why.
	KnowledgeFailed KnowledgeJobState = "failed"
)

// LocalSource is the text a file or a folder gives to its source: the text of a file, or one item per file of a folder, and
// the notes (as codes) of what the reading left out or cut.
type LocalSource struct {
	Text  string
	Items []FolderFileText
	Notes []KnowledgeNote
}

// LocalSources is the port that reads files and folders of the server for knowledge sources. Locate judges a path before any
// reading and names its kind and its real path (the locator); a path that may not be read is refused there with its reason.
// Read returns the text of an already located path. Both keep the rules of the bot's file tools: the bot's directory and its
// assigned workspaces, the protected files left out, and the limits.
type LocalSources interface {
	Locate(ctx context.Context, botID string, path string) (models.KnowledgeKind, string, error)
	Read(ctx context.Context, botID string, kind models.KnowledgeKind, path string) (LocalSource, error)
}

// MaxFinishedJobs bounds the history of the ingests: the finished ones beyond it are forgotten, the running ones never are.
const MaxFinishedJobs = 50

// KnowledgeJob is one background ingest of a file or a folder. Notes are what the reading left out or cut, and Write is the
// result of a done job. Failure names why a failed job stopped, and Err is the same reason in English, for the logs.
type KnowledgeJob struct {
	ID      string
	BotID   string
	Kind    models.KnowledgeKind
	Locator string
	State   KnowledgeJobState
	Write   KnowledgeWrite
	Notes   []KnowledgeNote
	Failure KnowledgeFailure
	Err     string
	// cancel stops the ingest of this job alone: a deleted bot's ingests are cancelled with it (see CancelBot).
	cancel context.CancelFunc
}

// KnowledgeJobs runs the ingests of files and folders in the background. The jobs run on goroutines the runner owns: they
// stop when the context it was built with ends, and Close waits for them. A source that is already being ingested is not
// ingested twice at once. With a store (see WithStore) the pending ingests survive a restart: Resume starts them again.
type KnowledgeJobs struct {
	ctx     context.Context
	cancel  context.CancelFunc
	sources LocalSources
	uses    KnowledgeUses
	// store keeps the pending ingests; nil keeps them in memory only.
	store outbound.KnowledgeJobStore

	mu     sync.Mutex
	closed bool
	seq    int
	jobs   []*KnowledgeJob
	active map[string]*KnowledgeJob
	wg     sync.WaitGroup
}

// NewKnowledgeJobs builds the runner. Its jobs end when parent ends or when Close is called.
func NewKnowledgeJobs(parent context.Context, sources LocalSources, uses KnowledgeUses) *KnowledgeJobs {
	ctx, cancel := context.WithCancel(parent)
	return &KnowledgeJobs{ctx: ctx, cancel: cancel, sources: sources, uses: uses, active: map[string]*KnowledgeJob{}}
}

// WithStore keeps the pending ingests in store, so Resume can start them again after a restart. Call it before the first Start.
func (j *KnowledgeJobs) WithStore(store outbound.KnowledgeJobStore) *KnowledgeJobs {
	j.store = store
	return j
}

// Start judges the path and starts its ingest in the background, and answers at once with the job. started is false when the
// same source of the bot is already being ingested: the answer is that job, and no second ingest starts. It fails, and starts
// nothing, when the path may not be read (the reason is the error), when the runner is closed, or when the pending ingest cannot
// be stored.
func (j *KnowledgeJobs) Start(ctx context.Context, botID string, path string) (job KnowledgeJob, started bool, err error) {
	kind, locator, err := j.sources.Locate(ctx, botID, path)
	if err != nil {
		return KnowledgeJob{}, false, fmt.Errorf("add knowledge: %w", err)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return KnowledgeJob{}, false, errKnowledgeJobsClosed
	}
	if running, ok := j.active[botID+"\x00"+locator]; ok {
		return running.snapshot(), false, nil
	}
	if j.store != nil {
		if err := j.store.SaveKnowledgeJob(ctx, outbound.PendingKnowledgeJob{BotID: botID, Path: path, Locator: locator}); err != nil {
			return KnowledgeJob{}, false, fmt.Errorf("add knowledge: save the pending ingest: %w", err)
		}
	}
	return j.startLocked(botID, path, kind, locator).snapshot(), true, nil //nolint:contextcheck // the ingest runs on the app's lifetime, not on the request
}

// Resume starts again the ingests a previous run of the app left pending. Each source is judged again with the access rules of
// the moment, as a new ingest would be: a source the bot may no longer read ends as a failed job with its reason, and nothing is
// read. A source that is already being ingested is not started twice.
func (j *KnowledgeJobs) Resume(ctx context.Context) error {
	if j.store == nil {
		return nil
	}
	pending, err := j.store.ListKnowledgeJobs(ctx)
	if err != nil {
		return fmt.Errorf("resume knowledge: %w", err)
	}
	var errs []error
	for _, row := range pending {
		if err := j.resumeOne(ctx, row); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// resumeOne judges one pending source again and starts it, or records its refusal.
func (j *KnowledgeJobs) resumeOne(ctx context.Context, row outbound.PendingKnowledgeJob) error {
	kind, locator, locateErr := j.sources.Locate(ctx, row.BotID, row.Path)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	if locateErr != nil {
		j.recordLocked(&KnowledgeJob{BotID: row.BotID, Locator: row.Locator, State: KnowledgeFailed, Failure: failureOf(locateErr, FailureOther), Err: locateErr.Error()})
		return j.forgetRow(ctx, row.BotID, row.Locator)
	}
	if _, ok := j.active[row.BotID+"\x00"+locator]; ok {
		return nil
	}
	if locator != row.Locator {
		if err := j.store.SaveKnowledgeJob(ctx, outbound.PendingKnowledgeJob{BotID: row.BotID, Path: row.Path, Locator: locator}); err != nil {
			return fmt.Errorf("resume knowledge: save the pending ingest: %w", err)
		}
		if err := j.forgetRow(ctx, row.BotID, row.Locator); err != nil {
			return err
		}
	}
	j.startLocked(row.BotID, row.Path, kind, locator) //nolint:contextcheck // resumed ingests run on the app's lifetime
	return nil
}

// startLocked creates the job of a source, registers it as running and starts its ingest. The lock is held.
func (j *KnowledgeJobs) startLocked(botID string, path string, kind models.KnowledgeKind, locator string) *KnowledgeJob {
	j.seq++
	// The ingest outlives the request that started it: it runs on the lifetime of the jobs, not on the caller's context.
	ctx, cancel := context.WithCancel(j.ctx) //nolint:contextcheck // the job is bound to the app's lifetime, not to the request
	created := &KnowledgeJob{ID: "knowledge-" + strconv.Itoa(j.seq), BotID: botID, Kind: kind, Locator: locator, State: KnowledgeRunning, cancel: cancel}
	j.jobs = append(j.jobs, created)
	j.trim()
	key := botID + "\x00" + locator
	j.active[key] = created
	j.wg.Go(func() { j.run(ctx, key, created, path) })
	return created
}

// recordLocked adds a job that ended before it ran (a resumed source that is refused now). The lock is held.
func (j *KnowledgeJobs) recordLocked(job *KnowledgeJob) {
	j.seq++
	job.ID = "knowledge-" + strconv.Itoa(j.seq)
	j.jobs = append(j.jobs, job)
	j.trim()
}

// forgetRow removes the pending row of a source. It runs on the jobs' lifetime, so the caller's context does not cut it short.
func (j *KnowledgeJobs) forgetRow(ctx context.Context, botID string, locator string) error {
	if j.store == nil {
		return nil
	}
	if err := j.store.DeleteKnowledgeJob(ctx, botID, locator); err != nil {
		return fmt.Errorf("resume knowledge: forget the pending ingest: %w", err)
	}
	return nil
}

// trim forgets the oldest finished jobs beyond MaxFinishedJobs. It is called with the lock held.
func (j *KnowledgeJobs) trim() {
	for len(j.jobs) > MaxFinishedJobs {
		i := slices.IndexFunc(j.jobs, func(job *KnowledgeJob) bool { return job.State != KnowledgeRunning })
		if i < 0 {
			return
		}
		j.jobs = slices.Delete(j.jobs, i, i+1)
	}
}

// run ingests the job's source and records its outcome. It is the only writer of the job once it runs. A panic in the reader or
// the ingest ends the job as failed: it never stops the runner.
func (j *KnowledgeJobs) run(ctx context.Context, key string, job *KnowledgeJob, path string) {
	defer job.cancel()
	write, notes, failure, err := j.safeIngest(ctx, job, path)
	j.mu.Lock()
	delete(j.active, key)
	if err != nil {
		job.State = KnowledgeFailed
		job.Failure = failure
		job.Err = err.Error()
	} else {
		job.State = KnowledgeDone
		job.Write = write
		job.Notes = notes
	}
	j.mu.Unlock()
	// The app stops with this ingest unfinished: the source stays pending, so the next start resumes it.
	if err != nil && j.ctx.Err() != nil {
		return
	}
	j.forget(job.BotID, job.Locator) //nolint:contextcheck // the row is forgotten on the app's lifetime, so a cancelled ingest still clears it
}

// forget removes the pending row of a source that ended. A row that cannot be removed stays, and the next start ingests the
// source again, which replaces its memory.
func (j *KnowledgeJobs) forget(botID string, locator string) {
	if j.store == nil {
		return
	}
	if err := j.store.DeleteKnowledgeJob(context.WithoutCancel(j.ctx), botID, locator); err != nil {
		slog.Default().Warn("a finished knowledge ingest could not be forgotten; it will be ingested again on the next start", "error", err)
	}
}

// safeIngest is ingest, with a panic of the reader or of the ingest turned into the error of the job, stopped.
func (j *KnowledgeJobs) safeIngest(ctx context.Context, job *KnowledgeJob, path string) (write KnowledgeWrite, notes []KnowledgeNote, failure KnowledgeFailure, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			write, notes, failure = KnowledgeWrite{}, nil, FailureStopped
			err = fmt.Errorf("the ingest stopped unexpectedly: %v", recovered)
		}
	}()
	return j.ingest(ctx, job.BotID, job.Kind, job.Locator)
}

// ingest reads the located source and stores it with the ingest use cases, which keep their limits and their embeddings notes. The
// reader gets the located locator, never the path the user asked: a link is read where it points. A failure names its code.
func (j *KnowledgeJobs) ingest(ctx context.Context, botID string, kind models.KnowledgeKind, locator string) (KnowledgeWrite, []KnowledgeNote, KnowledgeFailure, error) {
	source, err := j.sources.Read(ctx, botID, kind, locator)
	if err != nil {
		// The reader's error already names the path, so it is not repeated here.
		return KnowledgeWrite{}, nil, failureOf(err, FailureUnreadable), fmt.Errorf("read the source: %w", err)
	}
	notes := append([]KnowledgeNote(nil), source.Notes...)
	var write KnowledgeWrite
	switch kind {
	case models.KnowledgeFile:
		write, err = j.uses.Ingest.Execute(ctx, botID, kind, locator, source.Text)
		if err == nil && write.Cut {
			notes = append(notes, KnowledgeNote{Code: NoteTextCut, Limit: models.MaxKnowledgeLength})
		}
	case models.KnowledgeFolder:
		write, err = j.uses.Folder.Execute(ctx, botID, locator, source.Items)
		if err == nil && write.CutFiles > 0 {
			notes = append(notes, KnowledgeNote{Code: NoteFilesCut, Count: write.CutFiles, Limit: models.MaxKnowledgeLength})
		}
	default:
		return KnowledgeWrite{}, nil, FailureNotSource, fmt.Errorf("%s is not a file or a folder", locator)
	}
	if err != nil {
		return KnowledgeWrite{}, nil, failureOf(err, FailureOther), err
	}
	if write.EmbedError != nil {
		notes = append(notes, KnowledgeNote{Code: NoteEmbeddingsKept})
	}
	return write, notes, "", nil
}

// ForBot lists the jobs of a bot in the order they started. Each is a copy: it does not change as the jobs run.
func (j *KnowledgeJobs) ForBot(botID string) []KnowledgeJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	var list []KnowledgeJob
	for _, job := range j.jobs {
		if job.BotID == botID {
			list = append(list, job.snapshot())
		}
	}
	return list
}

// CancelBot cancels the running ingests of a bot, which is being deleted: they stop reading and store nothing, and end as failed.
func (j *KnowledgeJobs) CancelBot(botID string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, job := range j.jobs {
		if job.BotID == botID && job.State == KnowledgeRunning {
			job.cancel()
		}
	}
}

// Close refuses new jobs, cancels the running ones and waits until every job has ended. It can be called more than once.
func (j *KnowledgeJobs) Close() {
	j.mu.Lock()
	j.closed = true
	j.mu.Unlock()
	j.cancel()
	j.wg.Wait()
}

// snapshot is a copy of the job that carries no shared state.
func (job *KnowledgeJob) snapshot() KnowledgeJob {
	copied := *job
	copied.Notes = append([]KnowledgeNote(nil), job.Notes...)
	return copied
}
