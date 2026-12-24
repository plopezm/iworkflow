package application_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// fieldsByKey indexes the described fields by their key, so the tests read one value at a time.
func fieldsByKey(t *testing.T, fields []application.ChangeField) map[string]string {
	t.Helper()
	values := make(map[string]string, len(fields))
	for _, field := range fields {
		_, duplicated := values[field.Key]
		require.False(t, duplicated, "the field %s is described twice", field.Key)
		values[field.Key] = field.Value
	}
	return values
}

func TestDescribeMemoryStateShowsItsTextOnly(t *testing.T) {
	state := `{"id":"mem-1","content":"Prefiere el té","created_at":"2026-12-23T10:00:00.000000000Z","updated_at":"2026-12-23T10:00:00.000000000Z"}`

	fields, err := application.DescribeChangeState(models.EntityMemory, state)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"content": "Prefiere el té"}, fieldsByKey(t, fields))
}

func TestDescribeSkillStateShowsWhatItsNameAndInstructionsSay(t *testing.T) {
	state := `{"name":"resumen","description":"Resume","kind":"markdown","instructions":"Sé breve","command":[],"input_schema":"","timeout_seconds":0,"updated_at":"2026-12-23T10:00:00.000000000Z"}`

	fields, err := application.DescribeChangeState(models.EntitySkill, state)
	require.NoError(t, err)
	values := fieldsByKey(t, fields)
	assert.Equal(t, "resumen", values["name"])
	assert.Equal(t, "Resume", values["description"])
	assert.Equal(t, "markdown", values["kind"])
	assert.Equal(t, "Sé breve", values["instructions"])
	assert.NotContains(t, values, "command", "an empty command is not shown")
	assert.NotContains(t, values, "timeout", "a zero timeout is not shown")
}

func TestDescribeScriptSkillShowsTheCommandAsUnambiguousJSON(t *testing.T) {
	// An earlier snapshot wrote an absent command as null: it is read the same way as an empty one.
	state := `{"name":"hola","description":"Saluda","kind":"script","instructions":"","command":["python3","saluda.py","a b"],"input_schema":"{}","timeout_seconds":5,"updated_at":"2026-12-23T10:00:00.000000000Z"}`

	fields, err := application.DescribeChangeState(models.EntitySkill, state)
	require.NoError(t, err)
	values := fieldsByKey(t, fields)
	assert.Equal(t, `["python3","saluda.py","a b"]`, values["command"], "the arguments keep their boundaries")
	assert.Equal(t, "{}", values["input_schema"])
	assert.Equal(t, "5", values["timeout"])
}

func TestDescribeEmptyStateIsNothing(t *testing.T) {
	fields, err := application.DescribeChangeState(models.EntityMemory, "")
	require.NoError(t, err)
	assert.Empty(t, fields, "an entity that did not exist has no fields")
}

func TestDescribeBrokenSnapshotFailsAsStorage(t *testing.T) {
	_, err := application.DescribeChangeState(models.EntityMemory, `{"content":`)
	require.ErrorIs(t, err, berrors.ErrMemoryStorage)

	_, err = application.DescribeChangeState(models.ChangeEntity("gadget"), `{}`)
	require.ErrorIs(t, err, berrors.ErrInvalidChange)
}
