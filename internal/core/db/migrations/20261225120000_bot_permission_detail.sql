-- +goose Up
-- A pending request keeps the full text of what it will run (the arguments of a tool call), so the permissions screen shows the
-- whole call the user decides on, not only its summary. The limit is bytes, the guard's MaxDetailBytes (16 KiB): a request above
-- it is refused when it is made, and the table refuses it too. The rows that predate the column keep an empty detail. The
-- detail is not part of the match of an answer, so the existing grants and requests do not change meaning.
ALTER TABLE bot_permission_requests ADD COLUMN detail TEXT NOT NULL DEFAULT '' CHECK (length(CAST(detail AS BLOB)) <= 16384);

-- +goose Down
-- The column goes; every row, index, and the summary column stay as they were.
ALTER TABLE bot_permission_requests DROP COLUMN detail;
