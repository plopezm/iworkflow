package db_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
)

// Version of the migration that precedes btw_question_conversations (20261225100000).
const btwConversationPreviousVersion int64 = 20261224210000

// btwQuestionColumnCount returns 1 when the btw questions table has the column, 0 when it does not.
func btwQuestionColumnCount(t *testing.T, handle *sql.DB, column string) int {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow("SELECT COUNT(*) FROM pragma_table_info('task_btw_questions') WHERE name = ?", column).Scan(&count))
	return count
}

// The conversation column must revert and re-apply on its own, without touching the questions it does not own.
func TestBtwConversationMigrationDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	require.Equal(t, 1, btwQuestionColumnCount(t, handle, "conversation_id"), "Up must add the column")

	_, err = provider.DownTo(ctx, btwConversationPreviousVersion)
	require.NoError(t, err)
	require.Equal(t, 0, btwQuestionColumnCount(t, handle, "conversation_id"), "Down must drop the column")
	require.Equal(t, 1, btwQuestionColumnCount(t, handle, "question"), "Down must not touch the question column")

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, btwQuestionColumnCount(t, handle, "conversation_id"), "Up must add the column again")
}

// A question stored before the migration becomes a conversation of its own: its id is the conversation id, so the
// tab of the question keeps its address.
func TestBtwConversationMigrationMakesStoredQuestionsOneQuestionConversations(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	_, err = provider.DownTo(ctx, btwConversationPreviousVersion)
	require.NoError(t, err)

	// One connection, with the foreign keys off: the row names a task this test does not create.
	conn, err := handle.Conn(ctx)
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF")
	require.NoError(t, err)
	_, err = conn.ExecContext(ctx, `INSERT INTO task_btw_questions (id, task_id, question, answer, status, asked_at, ended_at)
		VALUES ('q-old', 'task-old', 'Pregunta antigua', 'Respuesta antigua', 'done', '2026-12-01 10:00:00', '2026-12-01 10:00:05')`)
	require.NoError(t, err)
	require.NoError(t, conn.Close())

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	var conversation string
	require.NoError(t, handle.QueryRow("SELECT conversation_id FROM task_btw_questions WHERE id = 'q-old'").Scan(&conversation))
	require.Equal(t, "q-old", conversation, "a stored question is its own conversation")
}
