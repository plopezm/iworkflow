package errors_test

import (
	stderrors "errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
)

func TestOnlyAnUnreachableOrFailingJiraIsTransient(t *testing.T) {
	assert.True(t, jiraerrors.IsTransient(jiraerrors.Remote("HTTP 503")))
	assert.True(t, jiraerrors.IsTransient(fmt.Errorf("wrapped: %w", jiraerrors.Remote("timeout"))))

	for _, err := range []error{
		jiraerrors.Unauthorized(),
		jiraerrors.IssueNotFound("A-1"),
		jiraerrors.NotConfigured(),
		stderrors.New("something else"),
		nil,
	} {
		assert.False(t, jiraerrors.IsTransient(err), "%v", err)
	}
}
