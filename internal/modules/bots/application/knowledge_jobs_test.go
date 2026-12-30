package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// fakeLocalSources is the file and folder reader a test gives the jobs: it locates a path to a kind and locator, and reads
// the text a path holds. gate, when set, blocks every read until it is closed, so a test sees the job while it runs.
type fakeLocalSources struct {
	kind    models.KnowledgeKind
	locator string
	refuse  error
	text    string
	items   []application.FolderFileText
	notes   []application.KnowledgeNote
	readErr error
	gate    chan struct{}
	reads   atomic.Int32
}

func (f *fakeLocalSources) Locate(context.Context, string, string) (models.KnowledgeKind, string, error) {
	if f.refuse != nil {
		return "", "", f.refuse
	}
	return f.kind, f.locator, nil
}

func (f *fakeLocalSources) Read(ctx context.Context, _ string, _ models.KnowledgeKind, _ string) (application.LocalSource, error) {
	f.reads.Add(1)
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return application.LocalSource{}, ctx.Err()
		}
	}
	if f.readErr != nil {
		return application.LocalSource{}, f.readErr
	}
	return application.LocalSource{Text: f.text, Items: f.items, Notes: f.notes}, nil
}

// jobsOf builds the jobs of a fixture with the reader given, and closes them when the test ends.
func jobsOf(t *testing.T, f memFixture, sources application.LocalSources) *application.KnowledgeJobs {
	t.Helper()
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f))
	t.Cleanup(jobs.Close)
	return jobs
}

// settle waits until no job of the bot runs, and returns the jobs of the bot.
func settle(t *testing.T, jobs *application.KnowledgeJobs, botID string) []application.KnowledgeJob {
	t.Helper()
	var list []application.KnowledgeJob
	require.Eventually(t, func() bool {
		list = jobs.ForBot(botID)
		for _, job := range list {
			if job.State == application.KnowledgeRunning {
				return false
			}
		}
		return true
	}, 5*time.Second, 5*time.Millisecond, "the jobs of the bot should settle")
	return list
}

func TestStartAnswersBeforeTheSourceIsIngested(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha", gate: make(chan struct{})}
	jobs := jobsOf(t, f, sources)

	job, started, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
	require.NoError(t, err)

	assert.True(t, started)
	assert.Equal(t, application.KnowledgeRunning, job.State, "the reading runs in the background, so Start answers while it is pending")
	assert.Equal(t, models.KnowledgeFile, job.Kind)
	close(sources.gate)
	done := settle(t, jobs, "vec")
	require.Len(t, done, 1)
	assert.Equal(t, application.KnowledgeDone, done[0].State)
}

func TestTheSameSourceIsNotIngestedTwiceAtOnce(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFolder, locator: "/work/docs", items: []application.FolderFileText{{Name: "a.md", Content: "alpha"}}, gate: make(chan struct{})}
	jobs := jobsOf(t, f, sources)

	first, startedFirst, err := jobs.Start(context.Background(), "vec", "/work/docs")
	require.NoError(t, err)
	second, startedSecond, err := jobs.Start(context.Background(), "vec", "/work/docs")
	require.NoError(t, err)

	assert.True(t, startedFirst)
	assert.False(t, startedSecond, "a second request for a source in progress joins it")
	assert.Equal(t, first.ID, second.ID)
	close(sources.gate)
	settle(t, jobs, "vec")
	assert.Equal(t, int32(1), sources.reads.Load(), "the source is read once")
}

func TestAFinishedFileJobKeepsItsSourceAndItsNotes(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha one\n\nbeta two", notes: []application.KnowledgeNote{{Code: application.NoteFileCut, Limit: 512}}}
	jobs := jobsOf(t, f, sources)

	_, _, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
	require.NoError(t, err)

	done := settle(t, jobs, "vec")
	require.Len(t, done, 1)
	assert.Equal(t, application.KnowledgeDone, done[0].State)
	assert.Equal(t, "file: /work/notes.md", done[0].Write.Source.Label())
	assert.Equal(t, 2, done[0].Write.Chunks)
	assert.Equal(t, []application.KnowledgeNote{{Code: application.NoteFileCut, Limit: 512}}, done[0].Notes, "the reader's notes reach the job as codes, so the user sees them in its language")
}

func TestAFinishedFolderJobCountsItsFiles(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFolder, locator: "/work/docs", items: []application.FolderFileText{
		{Name: "a.md", Content: "alpha"}, {Name: "b.md", Content: "beta"},
	}}
	jobs := jobsOf(t, f, sources)

	_, _, err := jobs.Start(context.Background(), "vec", "/work/docs")
	require.NoError(t, err)

	done := settle(t, jobs, "vec")
	require.Len(t, done, 1)
	assert.Equal(t, application.KnowledgeDone, done[0].State)
	assert.Equal(t, 2, done[0].Write.Files)
}

func TestAFailedReadEndsTheJobWithItsReason(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/bin.dat", readErr: fmt.Errorf("/work/bin.dat is binary: %w", application.ErrSourceNotText)}
	jobs := jobsOf(t, f, sources)

	_, _, err := jobs.Start(context.Background(), "vec", "/work/bin.dat")
	require.NoError(t, err)

	failed := settle(t, jobs, "vec")
	require.Len(t, failed, 1)
	assert.Equal(t, application.KnowledgeFailed, failed[0].State)
	assert.Equal(t, application.FailureNotText, failed[0].Failure, "the reason is a code the card translates")
	assert.Contains(t, failed[0].Err, "binary", "the English reason stays for the logs")
}

// A read that fails for no kind it knows is unreadable; a protected file is named as protected, whatever its words.
func TestAFailedReadNamesItsKind(t *testing.T) {
	cases := map[string]struct {
		readErr error
		want    application.KnowledgeFailure
	}{
		"protected":    {readErr: fmt.Errorf("read the source: %w", application.ErrSourceProtected), want: application.FailureProtected},
		"refused":      {readErr: fmt.Errorf("outside: %w", application.ErrSourceRefused), want: application.FailureRefused},
		"not a source": {readErr: application.ErrSourceNotFileOrFolder, want: application.FailureNotSource},
		"empty":        {readErr: application.ErrSourceEmpty, want: application.FailureEmpty},
		"unknown":      {readErr: errors.New("disk on fire"), want: application.FailureUnreadable},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newMemFixture(t, 12)
			sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/x.md", readErr: tc.readErr}
			jobs := jobsOf(t, f, sources)

			_, _, err := jobs.Start(context.Background(), "vec", "/work/x.md")
			require.NoError(t, err)

			failed := settle(t, jobs, "vec")
			require.Len(t, failed, 1)
			assert.Equal(t, tc.want, failed[0].Failure)
		})
	}
}

func TestARefusedPathStartsNoJob(t *testing.T) {
	f := newMemFixture(t, 12)
	refusal := errors.New("the path is outside the bot's directory")
	sources := &fakeLocalSources{refuse: refusal}
	jobs := jobsOf(t, f, sources)

	_, started, err := jobs.Start(context.Background(), "vec", "/etc/passwd")

	require.ErrorIs(t, err, refusal, "the refusal is answered at once, with its reason")
	assert.False(t, started)
	assert.Empty(t, jobs.ForBot("vec"))
	assert.Equal(t, int32(0), sources.reads.Load())
}

func TestCloseWaitsForTheRunningJobAndCancelsIt(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha", gate: make(chan struct{})}
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f))
	_, _, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
	require.NoError(t, err)

	jobs.Close()

	list := jobs.ForBot("vec")
	require.Len(t, list, 1)
	assert.Equal(t, application.KnowledgeFailed, list[0].State, "a job the shutdown cancels ends as failed, not left running")
}

func TestStartAfterCloseIsRefused(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha"}
	jobs := application.NewKnowledgeJobs(context.Background(), sources, newKnowledgeUses(f))
	jobs.Close()

	_, started, err := jobs.Start(context.Background(), "vec", "/work/notes.md")

	require.Error(t, err)
	assert.False(t, started)
}

// locatingSources judges an asked path to a locator that is not the path (a link, say): the reader must get the locator.
type locatingSources struct {
	locator string
	mu      sync.Mutex
	read    []string
}

func (s *locatingSources) Locate(context.Context, string, string) (models.KnowledgeKind, string, error) {
	return models.KnowledgeFile, s.locator, nil
}

func (s *locatingSources) Read(_ context.Context, _ string, _ models.KnowledgeKind, path string) (application.LocalSource, error) {
	s.mu.Lock()
	s.read = append(s.read, path)
	s.mu.Unlock()
	return application.LocalSource{Text: "alpha"}, nil
}

// The reader is given the path the judge located, never the path the user asked: a link is read where it points.
func TestTheReaderGetsTheLocatedPath(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &locatingSources{locator: "/work/real/notes.md"}
	jobs := jobsOf(t, f, sources)

	_, _, err := jobs.Start(context.Background(), "vec", "/work/link/notes.md")
	require.NoError(t, err)
	settle(t, jobs, "vec")

	sources.mu.Lock()
	defer sources.mu.Unlock()
	assert.Equal(t, []string{"/work/real/notes.md"}, sources.read)
}

// panickingSources panics while it reads: the runner must end the job as failed, not crash the server.
type panickingSources struct{ fakeLocalSources }

func (p *panickingSources) Read(context.Context, string, models.KnowledgeKind, string) (application.LocalSource, error) {
	panic("reader bug")
}

func TestAPanickingReadFailsTheJobAndTheRunnerSurvives(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &panickingSources{fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md"}}
	jobs := jobsOf(t, f, sources)

	_, _, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
	require.NoError(t, err)

	failed := settle(t, jobs, "vec")
	require.Len(t, failed, 1)
	assert.Equal(t, application.KnowledgeFailed, failed[0].State)
	assert.Equal(t, application.FailureStopped, failed[0].Failure)
	assert.Contains(t, failed[0].Err, "reader bug")
}

// CancelBot ends the ingests of a deleted bot: they stop reading and store nothing.
func TestCancelBotEndsItsRunningIngests(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha", gate: make(chan struct{})}
	jobs := jobsOf(t, f, sources)
	_, _, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
	require.NoError(t, err)

	jobs.CancelBot("vec")

	list := settle(t, jobs, "vec")
	require.Len(t, list, 1)
	assert.Equal(t, application.KnowledgeFailed, list[0].State, "the ingest of a deleted bot ends")
}

// The history of the finished ingests is bounded: a long run of ingests keeps only the latest ones.
func TestFinishedJobsAreBounded(t *testing.T) {
	f := newMemFixture(t, 12)
	sources := &fakeLocalSources{kind: models.KnowledgeFile, locator: "/work/notes.md", text: "alpha"}
	jobs := jobsOf(t, f, sources)

	for range 80 {
		_, _, err := jobs.Start(context.Background(), "vec", "/work/notes.md")
		require.NoError(t, err)
		settle(t, jobs, "vec")
	}

	assert.LessOrEqual(t, len(jobs.ForBot("vec")), application.MaxFinishedJobs, "the history keeps a bounded number of finished ingests")
}
