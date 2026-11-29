-- +goose Up
-- An empty view mode means "follow the default agent mode of the user". Until now every task stored a copy of the
-- default taken when it was created, with no way to tell it from a manual choice, so all of them follow it again.
UPDATE tasks SET view_mode = '';

-- +goose Down
UPDATE tasks SET view_mode = 'chat' WHERE view_mode = '';
