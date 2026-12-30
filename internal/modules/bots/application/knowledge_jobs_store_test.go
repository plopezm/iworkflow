package application_test

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// memJobStore is the store of the pending ingests a test gives the jobs: one row per bot and located source.
type memJobStore struct {
	mu      sync.Mutex
	rows    map[string]outbound.PendingKnowledgeJob
	listErr error
}

func newMemJobStore(rows ...outbound.PendingKnowledgeJob) *memJobStore {
	store := &memJobStore{rows: map[string]outbound.PendingKnowledgeJob{}}
	for _, row := range rows {
		store.rows[row.BotID+"\x00"+row.Locator] = row
	}
	return store
}

func (s *memJobStore) SaveKnowledgeJob(_ context.Context, job outbound.PendingKnowledgeJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[job.BotID+"\x00"+job.Locator] = job
	return nil
}

func (s *memJobStore) DeleteKnowledgeJob(_ context.Context, botID string, locator string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.rows, botID+"\x00"+locator)
	return nil
}

func (s *memJobStore) ListKnowledgeJobs(context.Context) ([]outbound.PendingKnowledgeJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listErr != nil {
		return nil, s.listErr
	}
	list := make([]outbound.PendingKnowledgeJob, 0, len(s.rows))
	for _, row := range s.rows {
		list = append(list, row)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Locator < list[j].Locator })
	return list, nil
}

// pending is the rows the store holds, in locator order.
func (s *memJobStore) pending(t *testing.T) []outbound.PendingKnowledgeJob {
	t.Helper()
	list, err := s.ListKnowledgeJobs(context.Background())
	require.NoError(t, err)
	return list
}

// A pending ingest is stored from the moment it starts until it finishes, so a restart finds it.
func TestAPendingIngestIsStoredUntilItFinishes(t *testing.T) {
	f := newMemFixture(t, 12)
	store := newMemJobStore()
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha", gate: make(chan struct{})}
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f)).WithStore(store)
	t.Cleanup(jobs.Close)

	_, started, err := jobs.Start(context.Background(), "vec", "/work/notes.md")

	require.NoError(t, err)
	require.True(t, started)
	assert.Equal(t, []outbound.PendingKnowledgeJob{{BotID: "vec", Path: "/work/notes.md", Locator: "/work/notes.md"}}, store.pending(t))
	close(sources.gate)
	settle(t, jobs, "vec")
	assert.Empty(t, store.pending(t), "a finished ingest leaves nothing pending")
}

// The shutdown interrupts the ingest, but the source stays pending: the next start resumes it.
func TestAnIngestInterruptedByShutdownStaysPending(t *testing.T) {
	f := newMemFixture(t, 12)
	store := newMemJobStore()
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha", gate: make(chan struct{})}
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f)).WithStore(store)
	_, _, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
	require.NoError(t, err)

	jobs.Close()

	assert.Len(t, store.pending(t), 1, "the source the shutdown interrupted is still pending")
}

// A restarted app resumes each pending source once: a second resume while the first runs starts nothing more.
func TestResumeStartsEachPendingSourceOnce(t *testing.T) {
	f := newMemFixture(t, 12)
	store := newMemJobStore(outbound.PendingKnowledgeJob{BotID: "vec", Path: "/work/notes.md", Locator: "/work/notes.md"})
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha", gate: make(chan struct{})}
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f)).WithStore(store)
	t.Cleanup(jobs.Close)

	require.NoError(t, jobs.Resume(context.Background()))
	require.NoError(t, jobs.Resume(context.Background()))
	require.Eventually(t, func() bool { return sources.reads.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	close(sources.gate)

	list := settle(t, jobs, "vec")
	require.Len(t, list, 1)
	assert.Equal(t, application.KnowledgeDone, list[0].State)
	assert.Equal(t, int32(1), sources.reads.Load(), "the source is read once")
	assert.Empty(t, store.pending(t))
}

// The access rules hold at resume time: a source the bot may no longer read fails with its reason, and nothing is read.
func TestResumeChecksTheAccessAgain(t *testing.T) {
	f := newMemFixture(t, 12)
	store := newMemJobStore(outbound.PendingKnowledgeJob{BotID: "vec", Path: "/work/notes.md", Locator: "/work/notes.md"})
	sources := &fakeLocalSources{refuse: errors.New("the path is outside the bot's directory")}
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f)).WithStore(store)
	t.Cleanup(jobs.Close)

	require.NoError(t, jobs.Resume(context.Background()))

	list := jobs.ForBot("vec")
	require.Len(t, list, 1, "the refused source is shown as a failed job")
	assert.Equal(t, application.KnowledgeFailed, list[0].State)
	assert.NotEmpty(t, list[0].Err)
	assert.Equal(t, int32(0), sources.reads.Load(), "a refused source is never read")
	assert.Empty(t, store.pending(t), "a refused source is no longer pending")
}

// A store that cannot list the pending ingests fails the resume with its reason.
func TestResumeReportsAStoreThatCannotBeRead(t *testing.T) {
	f := newMemFixture(t, 12)
	store := newMemJobStore()
	store.listErr = errors.New("the database is locked")
	jobs := application.NewKnowledgeJobs(context.Background(), &fakeLocalSources{}, newKnowledgeUses(f)).WithStore(store)
	t.Cleanup(jobs.Close)

	err := jobs.Resume(context.Background())

	require.ErrorContains(t, err, "the database is locked")
}
