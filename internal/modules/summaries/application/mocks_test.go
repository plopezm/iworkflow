package application_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

type fakeSource struct {
	tasks   []outbound.TaskInfo
	changes map[string]string
}

func (f *fakeSource) List(context.Context) ([]outbound.TaskInfo, error) { return f.tasks, nil }

func (f *fakeSource) Get(_ context.Context, id string) (outbound.TaskInfo, bool, error) {
	for _, task := range f.tasks {
		if task.ID == id {
			return task, true, nil
		}
	}
	return outbound.TaskInfo{}, false, nil
}
func (f *fakeSource) Changes(_ context.Context, id string) (string, error) {
	return f.changes[id], nil
}

type fakeLinks struct {
	links map[string]outbound.Link
	err   error
}

func (f *fakeLinks) Resolve(_ context.Context, id string) (outbound.Link, error) {
	return f.links[id], f.err
}

type fakeExplainer struct {
	mu      sync.Mutex
	prompts []string
	dirs    []string
	answer  string
	err     error
}

func (f *fakeExplainer) Explain(_ context.Context, dir string, prompt string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dirs = append(f.dirs, dir)
	f.prompts = append(f.prompts, prompt)
	return f.answer, f.err
}

// fakeKeyPoints keeps the key points in memory; getErr, saveErr and deleteErr make the store fail.
type fakeKeyPoints struct {
	points    map[string]string
	savedAt   time.Time
	saves     int
	deletes   int
	getErr    error
	saveErr   error
	deleteErr error
}

func (f *fakeKeyPoints) Delete(_ context.Context, id string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.points, id)
	f.deletes++
	return nil
}

func (f *fakeKeyPoints) Save(_ context.Context, id string, points string, at time.Time) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.points == nil {
		f.points = map[string]string{}
	}
	f.points[id] = points
	f.savedAt = at
	f.saves++
	return nil
}

func (f *fakeKeyPoints) Get(_ context.Context, id string) (string, bool, error) {
	if f.getErr != nil {
		return "", false, f.getErr
	}
	points, ok := f.points[id]
	return points, ok, nil
}

type fakeStore struct {
	files map[string][]byte
	err   error
}

func (f *fakeStore) Save(_ context.Context, name string, content []byte) error {
	if f.err != nil {
		return f.err
	}
	if f.files == nil {
		f.files = map[string][]byte{}
	}
	f.files[name] = content
	return nil
}

func (f *fakeStore) List(context.Context) ([]outbound.StoredSummary, error) {
	out := make([]outbound.StoredSummary, 0, len(f.files))
	for name, data := range f.files {
		out = append(out, outbound.StoredSummary{Name: name, Size: int64(len(data))})
	}
	return out, nil
}

func (f *fakeStore) Read(_ context.Context, name string) ([]byte, error) {
	data, ok := f.files[name]
	if !ok {
		return nil, fmt.Errorf("missing %s", name)
	}
	return data, nil
}
