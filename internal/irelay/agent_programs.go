package irelay

import (
	"encoding/json"
	"net/http"

	"iworkflow/internal/core/relayproto"
)

// AgentProgramsHandler answers the capability route: which known agent programs this node can run.
type AgentProgramsHandler struct {
	programs Programs
}

// NewAgentProgramsHandler returns the capability route of a node that resolves programs with programs.
func NewAgentProgramsHandler(programs Programs) *AgentProgramsHandler {
	return &AgentProgramsHandler{programs: programs}
}

// Mount registers the capability route on mux, behind the protocol version check.
func (h *AgentProgramsHandler) Mount(mux *http.ServeMux) {
	mux.Handle("GET "+relayproto.AgentProgramsPath, relayproto.RequireVersion(http.HandlerFunc(h.serve)))
}

// serve answers every known program with whether it is available here. It reads nothing from the request but its version.
func (h *AgentProgramsHandler) serve(w http.ResponseWriter, _ *http.Request) {
	result := relayproto.AgentProgramsResult{Programs: make([]relayproto.AgentProgram, 0, len(relayproto.KnownAgentPrograms))}
	for _, name := range relayproto.KnownAgentPrograms {
		result.Programs = append(result.Programs, relayproto.AgentProgram{Name: name, Available: h.programs.Available(name)})
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(result) //nolint:errcheck // the peer may be gone
}
