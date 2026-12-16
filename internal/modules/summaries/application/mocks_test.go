package application_test

import (
	"context"
	"fmt"
	"sync"
	"time"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

type fakeSource struct {
	tasks []outbound.TaskInfo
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

type fakeLinks struct {
	links map[string]outbound.Link
	err   error
}

func (f *fakeLinks) Resolve(_ context.Context, id string) (outbound.Link, error) {
	return f.links[id], f.err
}

// fakeReplies serves the agent messages of each task; err makes the read fail.
type fakeReplies struct {
	texts map[string][]string
	err   error
}

func (f *fakeReplies) AssistantReplies(_ context.Context, id string) ([]string, error) {
	return f.texts[id], f.err
}

// fakeSettings keeps the switch in memory; enabled is its value and err makes both calls fail.
type fakeSettings struct {
	mu      sync.Mutex
	enabled bool
	sets    []bool
	err     error
}

func (f *fakeSettings) Enabled(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.enabled, f.err
}

func (f *fakeSettings) SetEnabled(_ context.Context, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.enabled = enabled
	f.sets = append(f.sets, enabled)
	return nil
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
