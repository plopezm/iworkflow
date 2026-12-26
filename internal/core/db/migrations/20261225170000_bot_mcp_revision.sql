-- +goose Up
-- The revision of each MCP server: a random token that changes whenever the server's identity changes (its target, its token,
-- its auth header or its environment values). The approval scope of the server's tools carries it, so an edited or re-added server
-- is a new scope and the grants on the old one stop applying. A row that exists before this migration gets a fresh random one.
ALTER TABLE bot_mcp_servers ADD COLUMN revision TEXT NOT NULL DEFAULT '';
UPDATE bot_mcp_servers SET revision = lower(hex(randomblob(16))) WHERE revision = '';

-- +goose Down
-- The revision goes; the servers keep their definitions.
ALTER TABLE bot_mcp_servers DROP COLUMN revision;
