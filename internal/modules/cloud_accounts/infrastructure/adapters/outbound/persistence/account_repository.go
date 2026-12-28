// Package persistence implements the account store port on SQLite through sqlc. It stores configuration, connection
// state and bot assignment only: no secret ever reaches this package.
package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"modernc.org/sqlite"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence/gen"
)

// SQLite extended result codes the repository maps to business errors.
const (
	sqliteConstraintUnique     = 2067
	sqliteConstraintForeignKey = 787
)

// AccountRepository stores the accounts, their connection state and their bot assignment.
type AccountRepository struct {
	db      *sql.DB
	queries *gen.Queries
}

var _ outbound.AccountStore = (*AccountRepository)(nil)

// NewAccountRepository builds the repository on an open, migrated database.
func NewAccountRepository(db *sql.DB) *AccountRepository {
	return &AccountRepository{db: db, queries: gen.New(db)}
}

// Create stores a new account. A used alias returns errors.ErrAliasTaken.
func (r *AccountRepository) Create(ctx context.Context, account models.Account) error {
	settings := account.Settings()
	err := r.queries.InsertAccount(ctx, gen.InsertAccountParams{
		ID:           account.ID(),
		Alias:        account.Alias(),
		Kind:         string(account.Kind()),
		Auth:         string(account.Auth()),
		ClientID:     settings.ClientID,
		Tenant:       settings.Tenant,
		AuthorityUrl: settings.AuthorityURL,
		ResourceUri:  settings.ResourceURI,
		RedirectPort: int64(settings.RedirectPort),
		EwsUrl:       settings.EWSURL,
		UserName:     settings.UserName,
		Connected:    boolInt(account.Connected()),
		LastError:    account.LastError(),
	})
	if isSQLiteCode(err, sqliteConstraintUnique) {
		return cerrors.ErrAliasTaken
	}
	if err != nil {
		return fmt.Errorf("%w: insert account: %w", cerrors.ErrRepository, err)
	}
	return nil
}

// Get returns one account with its bots.
func (r *AccountRepository) Get(ctx context.Context, id string) (models.Account, error) {
	row, err := r.queries.GetAccount(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Account{}, cerrors.ErrAccountNotFound
	}
	if err != nil {
		return models.Account{}, fmt.Errorf("%w: get account: %w", cerrors.ErrRepository, err)
	}
	bots, err := r.queries.ListAssignmentsForAccount(ctx, id)
	if err != nil {
		return models.Account{}, fmt.Errorf("%w: list bots of account: %w", cerrors.ErrRepository, err)
	}
	return toAccount(rowFields(row), bots)
}

// List returns every account ordered by alias, each with its bots.
func (r *AccountRepository) List(ctx context.Context) ([]models.Account, error) {
	rows, err := r.queries.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: list accounts: %w", cerrors.ErrRepository, err)
	}
	assignments, err := r.assignmentsByAccount(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]models.Account, 0, len(rows))
	for _, row := range rows {
		account, err := toAccount(rowFields(row), assignments[row.ID])
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

// ListForBot returns the accounts assigned to one bot, ordered by alias.
func (r *AccountRepository) ListForBot(ctx context.Context, botID string) ([]models.Account, error) {
	rows, err := r.queries.ListAccountsForBot(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("%w: list accounts of bot: %w", cerrors.ErrRepository, err)
	}
	assignments, err := r.assignmentsByAccount(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]models.Account, 0, len(rows))
	for _, row := range rows {
		account, err := toAccount(rowFields(row), assignments[row.ID])
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

// Delete removes the account, its assignment included. It returns errors.ErrAccountNotFound for an unknown id.
func (r *AccountRepository) Delete(ctx context.Context, id string) error {
	changed, err := r.queries.DeleteAccount(ctx, id)
	if err != nil {
		return fmt.Errorf("%w: delete account: %w", cerrors.ErrRepository, err)
	}
	if changed == 0 {
		return cerrors.ErrAccountNotFound
	}
	return nil
}

// SetConnection stores the connection state and the safe last error.
func (r *AccountRepository) SetConnection(ctx context.Context, id string, connected bool, lastError string) error {
	changed, err := r.queries.SetAccountConnection(ctx, gen.SetAccountConnectionParams{
		Connected: boolInt(connected), LastError: lastError, ID: id,
	})
	if err != nil {
		return fmt.Errorf("%w: set connection: %w", cerrors.ErrRepository, err)
	}
	if changed == 0 {
		return cerrors.ErrAccountNotFound
	}
	return nil
}

// SetLastError stores the safe last error and nothing else: the connection state is not read or written.
func (r *AccountRepository) SetLastError(ctx context.Context, id string, lastError string) error {
	changed, err := r.queries.SetAccountLastError(ctx, gen.SetAccountLastErrorParams{LastError: lastError, ID: id})
	if err != nil {
		return fmt.Errorf("%w: set last error: %w", cerrors.ErrRepository, err)
	}
	if changed == 0 {
		return cerrors.ErrAccountNotFound
	}
	return nil
}

// SetBots replaces the assignment in one transaction: either the whole new list is stored or the old one stays.
func (r *AccountRepository) SetBots(ctx context.Context, id string, botIDs []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin assignment: %w", cerrors.ErrRepository, err)
	}
	defer func() { _ = tx.Rollback() }()

	queries := r.queries.WithTx(tx)
	if _, err := queries.GetAccount(ctx, id); errors.Is(err, sql.ErrNoRows) {
		return cerrors.ErrAccountNotFound
	} else if err != nil {
		return fmt.Errorf("%w: read account: %w", cerrors.ErrRepository, err)
	}
	if err := queries.DeleteAssignmentsForAccount(ctx, id); err != nil {
		return fmt.Errorf("%w: clear assignment: %w", cerrors.ErrRepository, err)
	}
	for _, botID := range botIDs {
		err := queries.InsertAssignment(ctx, gen.InsertAssignmentParams{AccountID: id, BotID: botID})
		if isSQLiteCode(err, sqliteConstraintForeignKey) {
			return cerrors.ErrBotNotFound
		}
		if err != nil {
			return fmt.Errorf("%w: assign bot: %w", cerrors.ErrRepository, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit assignment: %w", cerrors.ErrRepository, err)
	}
	return nil
}

func (r *AccountRepository) assignmentsByAccount(ctx context.Context) (map[string][]string, error) {
	rows, err := r.queries.ListAssignments(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: list assignments: %w", cerrors.ErrRepository, err)
	}
	byAccount := make(map[string][]string, len(rows))
	for _, row := range rows {
		byAccount[row.AccountID] = append(byAccount[row.AccountID], row.BotID)
	}
	return byAccount, nil
}

// accountFields is the stored shape of an account, shared by the three row types the queries return.
type accountFields struct {
	id, alias, kind, auth, clientID, tenant, authorityURL, resourceURI, ewsURL, userName, lastError string
	redirectPort                                                                                    int64
	connected                                                                                       int64
}

func rowFields(row gen.CloudAccount) accountFields {
	return accountFields{
		id: row.ID, alias: row.Alias, kind: row.Kind, auth: row.Auth, clientID: row.ClientID, tenant: row.Tenant,
		authorityURL: row.AuthorityUrl, resourceURI: row.ResourceUri, ewsURL: row.EwsUrl, userName: row.UserName,
		lastError: row.LastError, redirectPort: row.RedirectPort, connected: row.Connected,
	}
}

// toAccount rebuilds the domain account, validating what was stored: a row that no longer satisfies the domain is an
// error, never a silently repaired account.
func toAccount(f accountFields, botIDs []string) (models.Account, error) {
	settings := models.Settings{
		ClientID: f.clientID, Tenant: f.tenant, AuthorityURL: f.authorityURL, ResourceURI: f.resourceURI,
		RedirectPort: int(f.redirectPort), EWSURL: f.ewsURL, UserName: f.userName,
	}
	account, err := models.NewAccount(f.id, f.alias, models.Kind(f.kind), models.Auth(f.auth), settings)
	if err != nil {
		return models.Account{}, fmt.Errorf("%w: stored account %s: %w", cerrors.ErrRepository, f.id, err)
	}
	account = account.WithConnection(f.connected != 0, f.lastError)
	account, err = account.WithBots(botIDs)
	if err != nil {
		return models.Account{}, fmt.Errorf("%w: stored bots of %s: %w", cerrors.ErrRepository, f.id, err)
	}
	return account, nil
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func isSQLiteCode(err error, code int) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == code
}
