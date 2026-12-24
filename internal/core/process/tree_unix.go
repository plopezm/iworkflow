//go:build unix

package process

import (
	"context"
	"os"
	"sync"
	"time"
)

// sampleEvery is how often a Tree records the descendants of its root while the root lives.
const sampleEvery time.Duration = 50 * time.Millisecond

// treeBudget bounds each process listing a Tree makes, so a stuck /proc or ps cannot hang a kill.
const treeBudget time.Duration = 5 * time.Second

// Tree is the process tree of one started process: the root, whose pid is also its process group id, and everything it
// starts. A goroutine owned by the Tree records the root's descendants while the root lives, because a child that
// leaves the group is re-parented as soon as its parent exits and then cannot be found by walking the tree.
type Tree struct {
	root      int
	survivors *Survivors
	stop      chan struct{}
	done      chan struct{}
	stopOnce  sync.Once
}

// Watch starts recording the descendants of root. Call it right after the process starts: the first sample is taken
// at once. Kill ends the sampler and waits for it. Cancelling ctx does not stop the recording: only Kill does, so a
// process that is killed on cancel is still found.
func Watch(ctx context.Context, root int) *Tree {
	tree := &Tree{root: root, survivors: NewSurvivors(), stop: make(chan struct{}), done: make(chan struct{})}
	go tree.sample(context.WithoutCancel(ctx))
	return tree
}

// sample records the descendants of the root every sampleEvery until the Tree is stopped.
func (t *Tree) sample(ctx context.Context) {
	defer close(t.done)
	ticker := time.NewTicker(sampleEvery)
	defer ticker.Stop()
	for {
		listing, cancel := context.WithTimeout(ctx, treeBudget)
		t.survivors.Track(listing, t.root)
		cancel()
		select {
		case <-t.stop:
			return
		case <-ticker.C:
		}
	}
}

// stopSampler ends the sampler and waits until it has returned. It is safe to call more than once.
func (t *Tree) stopSampler() {
	t.stopOnce.Do(func() { close(t.stop) })
	<-t.done
}

// Kill ends the whole tree. It stops the sampler, then records the root's live descendants while the root may still
// exist, kills the process group, kills what was recorded and is still the same process, and kills the processes that
// still hold one of pipes: the command's output pipes, which an escaped child keeps open. It serves both a timeout or
// cancel, while the root runs, and the normal exit, to reap what the root left behind. A group that is already gone is
// not an error. ctx does not cut the kill short: it runs even when ctx is done, since that is when it is needed.
func (t *Tree) Kill(ctx context.Context, pipes ...*os.File) error {
	t.stopSampler()
	listing, cancel := context.WithTimeout(context.WithoutCancel(ctx), treeBudget)
	t.survivors.Track(listing, t.root)
	cancel()
	groupErr := KillGroup(t.root)
	t.survivors.Kill()
	t.survivors.TrackHolders(pipes...)
	t.survivors.Kill()
	return groupErr
}
