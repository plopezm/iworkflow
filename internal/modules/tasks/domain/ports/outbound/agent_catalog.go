package outbound

import "context"

// AgentModelOption is an orchestrator model available for an agent runtime.
type AgentModelOption struct {
	Provider string
	Model    string
}

// AgentCatalogInfo represents the configuration options available for a specific agent runtime,
// indicating which features (models, thinking/effort levels, profiles) the agent supports.
type AgentCatalogInfo struct {
	// ChosenRuntime is the agent the user chose in the agent settings; empty until one is chosen. There is no default.
	ChosenRuntime   string
	Runtimes        []string
	SelectedRuntime string
	SupportsModels  bool
	// ModelsPending is true while the models of SelectedRuntime are still being listed in the background: the form shows
	// a loading slot and polls until the list arrives. It is false for every other model failure.
	ModelsPending    bool
	Models           []AgentModelOption
	DefaultModel     string
	SupportsThinking bool
	ThinkingLevels   []string
	DefaultThinking  string
	SupportsProfiles bool
	Profiles         []string
	ActiveProfile    string
	DefaultProfile   string
}

// AgentCatalogPort provides runtime metadata, models, thinking levels, and profiles for task forms,
// abstracting the agent_settings module away from the tasks domain.
type AgentCatalogPort interface {
	CatalogForRuntime(ctx context.Context, runtime string) (AgentCatalogInfo, error)
}
