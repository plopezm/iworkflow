package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hooksoutbound "iworkflow/internal/modules/task_hooks/domain/ports/outbound"
)

type sessionStub struct {
	request hooksoutbound.AgentSessionRequest
	result  hooksoutbound.AgentSessionResult
	err     error
}

func (s *sessionStub) Run(_ context.Context, request hooksoutbound.AgentSessionRequest) (hooksoutbound.AgentSessionResult, error) {
	s.request = request
	return s.result, s.err
}

func TestDiffExplainerRunsAnEphemeralSessionWithTheDefaultModel(t *testing.T) {
	t.Parallel()
	session := &sessionStub{result: hooksoutbound.AgentSessionResult{Text: "the answer"}}
	explainer := &diffExplainerBridge{}
	explainer.Bind(session)

	text, err := explainer.Explain(context.Background(), "/work/tree", "explain this")

	require.NoError(t, err)
	assert.Equal(t, "the answer", text)
	assert.Equal(t, hooksoutbound.AgentSessionRequest{Dir: "/work/tree", Prompt: "explain this"}, session.request,
		"no runtime, model, thinking or profile override: the workspace default applies")
}

func TestDiffExplainerReportsAFailedSession(t *testing.T) {
	t.Parallel()
	session := &sessionStub{result: hooksoutbound.AgentSessionResult{Failed: true, FailureReason: "exited early"}}
	explainer := &diffExplainerBridge{}
	explainer.Bind(session)

	_, err := explainer.Explain(context.Background(), "/d", "p")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "exited early")
}

func TestDiffExplainerPropagatesTheErrorOfTheSession(t *testing.T) {
	t.Parallel()
	cause := errors.New("cannot start")
	explainer := &diffExplainerBridge{}
	explainer.Bind(&sessionStub{err: cause})

	_, err := explainer.Explain(context.Background(), "/d", "p")

	assert.ErrorIs(t, err, cause)
}

func TestDiffExplainerFailsBeforeTheSessionIsBound(t *testing.T) {
	t.Parallel()
	_, err := (&diffExplainerBridge{}).Explain(context.Background(), "/d", "p")

	assert.Error(t, err)
}
