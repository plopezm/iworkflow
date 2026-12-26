package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// MCPServers stores the MCP servers of the bots in the bot_mcp_servers table. It implements outbound.MCPServers. A row is read
// back through models.NewMCPServer, so a stored definition that breaks an invariant is refused rather than used.
type MCPServers struct {
	db      *sql.DB
	queries *gen.Queries
}

var _ outbound.MCPServers = (*MCPServers)(nil)

// NewMCPServers builds the store on an open database.
func NewMCPServers(db *sql.DB) *MCPServers {
	return &MCPServers{db: db, queries: gen.New(db)}
}

// mcpColumns is the stored form of a server, column by column; the lists and the environment are JSON text.
type mcpColumns struct {
	id, name, kind, url, authHeader, token, command, args, env, readTools, revision string
	enabled                                                                         bool
}

// ListMCPServers returns the servers of the bot in name order.
func (m *MCPServers) ListMCPServers(ctx context.Context, botID string) ([]models.MCPServer, error) {
	rows, err := m.queries.ListBotMCPServers(ctx, botID)
	if err != nil {
		return nil, repositoryError(err)
	}
	servers := make([]models.MCPServer, 0, len(rows))
	for _, row := range rows {
		server, err := serverOf(botID, mcpColumns{
			id: row.ID, name: row.Name, kind: row.Kind, enabled: row.Enabled != 0, url: row.Url, authHeader: row.AuthHeader,
			token: row.Token, command: row.Command, args: row.Args, env: row.Env, readTools: row.ReadTools, revision: row.Revision,
		})
		if err != nil {
			return nil, err
		}
		servers = append(servers, server)
	}
	return servers, nil
}

// GetMCPServer returns one server of the bot. It fails with ErrMCPServerNotFound.
func (m *MCPServers) GetMCPServer(ctx context.Context, botID string, id string) (models.MCPServer, error) {
	row, err := m.queries.GetBotMCPServer(ctx, gen.GetBotMCPServerParams{BotID: botID, ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return models.MCPServer{}, berrors.ErrMCPServerNotFound
	}
	if err != nil {
		return models.MCPServer{}, repositoryError(err)
	}
	return serverOf(botID, mcpColumns{
		id: row.ID, name: row.Name, kind: row.Kind, enabled: row.Enabled != 0, url: row.Url, authHeader: row.AuthHeader,
		token: row.Token, command: row.Command, args: row.Args, env: row.Env, readTools: row.ReadTools, revision: row.Revision,
	})
}

// InsertMCPServer stores a new server. It fails with ErrBotNotFound when the bot does not exist, and then stores nothing.
func (m *MCPServers) InsertMCPServer(ctx context.Context, server models.MCPServer) error {
	columns, err := columnsOf(server)
	if err != nil {
		return err
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return repositoryError(err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := m.queries.WithTx(tx)
	if _, err := queries.GetBot(ctx, server.BotID()); errors.Is(err, sql.ErrNoRows) {
		return berrors.ErrBotNotFound
	} else if err != nil {
		return repositoryError(err)
	}
	err = queries.InsertBotMCPServer(ctx, gen.InsertBotMCPServerParams{
		BotID: server.BotID(), ID: columns.id, Name: columns.name, Kind: columns.kind, Enabled: boolInt(columns.enabled),
		Url: columns.url, AuthHeader: columns.authHeader, Token: columns.token, Command: columns.command,
		Args: columns.args, Env: columns.env, ReadTools: columns.readTools, Revision: columns.revision,
	})
	if err != nil {
		return repositoryError(err)
	}
	if err := tx.Commit(); err != nil {
		return repositoryError(err)
	}
	return nil
}

// UpdateMCPServer replaces the definition of a stored server. It fails with ErrMCPServerNotFound.
func (m *MCPServers) UpdateMCPServer(ctx context.Context, server models.MCPServer) error {
	columns, err := columnsOf(server)
	if err != nil {
		return err
	}
	rows, err := m.queries.UpdateBotMCPServer(ctx, gen.UpdateBotMCPServerParams{
		Name: columns.name, Kind: columns.kind, Enabled: boolInt(columns.enabled), Url: columns.url,
		AuthHeader: columns.authHeader, Token: columns.token, Command: columns.command, Args: columns.args,
		Env: columns.env, ReadTools: columns.readTools, Revision: columns.revision, BotID: server.BotID(), ID: columns.id,
	})
	if err != nil {
		return repositoryError(err)
	}
	if rows == 0 {
		return berrors.ErrMCPServerNotFound
	}
	return nil
}

// DeleteMCPServer removes a stored server. It fails with ErrMCPServerNotFound.
func (m *MCPServers) DeleteMCPServer(ctx context.Context, botID string, id string) error {
	rows, err := m.queries.DeleteBotMCPServer(ctx, gen.DeleteBotMCPServerParams{BotID: botID, ID: id})
	if err != nil {
		return repositoryError(err)
	}
	if rows == 0 {
		return berrors.ErrMCPServerNotFound
	}
	return nil
}

// columnsOf is the stored form of a server: its lists and environment as JSON. The lists are never null, so they store as [] and {}.
func columnsOf(server models.MCPServer) (mcpColumns, error) {
	if server.Revision() == "" {
		return mcpColumns{}, fmt.Errorf("%w: the server has no revision, so its grants could not be bound to it", berrors.ErrInvalidMCPServer)
	}
	args, err := json.Marshal(server.Args())
	if err != nil {
		return mcpColumns{}, fmt.Errorf("encode MCP server arguments: %w", err)
	}
	env := make(map[string]string, len(server.Env()))
	for _, item := range server.Env() {
		env[item.Name] = item.Value
	}
	encodedEnv, err := json.Marshal(env)
	if err != nil {
		return mcpColumns{}, fmt.Errorf("encode MCP server environment: %w", err)
	}
	readTools, err := json.Marshal(server.ReadTools())
	if err != nil {
		return mcpColumns{}, fmt.Errorf("encode MCP server read tools: %w", err)
	}
	return mcpColumns{
		id: server.ID(), name: server.Name(), kind: string(server.Kind()), enabled: server.Enabled(), url: server.URL(),
		authHeader: server.AuthHeader(), token: server.Token(), command: server.Command(), args: string(args),
		env: string(encodedEnv), readTools: string(readTools), revision: server.Revision(),
	}, nil
}

// serverOf rebuilds a server from its columns through models.NewMCPServer.
func serverOf(botID string, c mcpColumns) (models.MCPServer, error) {
	var args []string
	if err := json.Unmarshal([]byte(c.args), &args); err != nil {
		return models.MCPServer{}, fmt.Errorf("read MCP server %s arguments: %w", c.id, err)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(c.env), &env); err != nil {
		return models.MCPServer{}, fmt.Errorf("read MCP server %s environment: %w", c.id, err)
	}
	var readTools []string
	if err := json.Unmarshal([]byte(c.readTools), &readTools); err != nil {
		return models.MCPServer{}, fmt.Errorf("read MCP server %s read tools: %w", c.id, err)
	}
	values := make([]models.MCPEnvVar, 0, len(env))
	for name, value := range env {
		values = append(values, models.MCPEnvVar{Name: name, Value: value})
	}
	server, err := models.RebuildMCPServer(c.id, botID, models.MCPServerSpec{
		Name: c.name, Kind: models.MCPKind(c.kind), Enabled: c.enabled, URL: c.url, AuthHeader: c.authHeader, Token: c.token,
		Command: c.command, Args: args, Env: values, ReadTools: readTools,
	})
	if err != nil {
		return models.MCPServer{}, fmt.Errorf("read MCP server %s of bot %s: %w", c.id, botID, err)
	}
	if server, err = server.WithRevision(c.revision); err != nil {
		return models.MCPServer{}, fmt.Errorf("read MCP server %s of bot %s: %w", c.id, botID, err)
	}
	return server, nil
}
