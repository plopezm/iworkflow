package application_test

import (
	"context"
	"fmt"
	"io/fs"
	"sync"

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

func (f *fakeStore) Delete(_ context.Context, name string) error {
	if f.err != nil {
		return f.err
	}
	if _, ok := f.files[name]; !ok {
		return fmt.Errorf("missing %s: %w", name, fs.ErrNotExist)
	}
	delete(f.files, name)
	return nil
}

// fakeAgent answers the prompt of each task by its directory and records the prompts it received.
type fakeAgent struct {
	mu      sync.Mutex
	answers map[string]string
	err     error
	prompts map[string]string
	choices []outbound.AgentChoice
}

func (f *fakeAgent) Run(_ context.Context, dir string, prompt string, choice outbound.AgentChoice) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.choices = append(f.choices, choice)
	if f.prompts == nil {
		f.prompts = map[string]string{}
	}
	f.prompts[dir] = prompt
	return f.answers[dir], f.err
}

// fakeSettings keeps the switch in memory; err makes the read fail.
type fakeSettings struct {
	enabled   bool
	err       error
	choice    outbound.AgentChoice
	choiceErr error
}

func (f *fakeSettings) Choice(context.Context) (outbound.AgentChoice, error) {
	return f.choice, f.choiceErr
}

func (f *fakeSettings) SetChoice(_ context.Context, choice outbound.AgentChoice) error {
	if f.choiceErr != nil {
		return f.choiceErr
	}
	f.choice = choice
	return nil
}

// fakeCatalog offers fixed runtimes, models and thinking levels by runtime; err makes the listing fail.
type fakeCatalog struct {
	runtimes []string
	models   map[string][]string
	thinking map[string][]string
	err      error
	// thinkingErr makes only the effort lookup fail.
	thinkingErr error
}

func (f *fakeCatalog) Runtimes(context.Context) ([]string, error) { return f.runtimes, f.err }

func (f *fakeCatalog) Models(_ context.Context, runtime string) ([]string, error) {
	return f.models[runtime], f.err
}

func (f *fakeCatalog) Thinking(_ context.Context, runtime string) ([]string, error) {
	if f.thinkingErr != nil {
		return nil, f.thinkingErr
	}
	return f.thinking[runtime], f.err
}

func (f *fakeSettings) Enabled(context.Context) (bool, error) { return f.enabled, f.err }

func (f *fakeSettings) SetEnabled(_ context.Context, enabled bool) error {
	f.enabled = enabled
	return f.err
}
