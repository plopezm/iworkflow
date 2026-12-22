-- name: InsertNotification :exec
INSERT INTO bot_notifications (id, bot_id, title, body, created_at) VALUES (?, ?, ?, ?, ?);

-- name: ListBotNotifications :many
SELECT id, bot_id, title, body, created_at FROM bot_notifications WHERE bot_id = ?
ORDER BY created_at DESC, id DESC LIMIT ?;
