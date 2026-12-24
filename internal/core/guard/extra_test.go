package guard_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
)

// extraFixture is the guard fixture of bot1 with one extra directory: ws, a workspace outside the bot's root that holds a
// source file, secret-looking files, a .git directory, and a link to a file outside everything.
type extraFixture struct {
	fixture
	ws string
}

func newExtraFixture(t *testing.T) extraFixture {
	t.Helper()
	fx := newFixture(t)
	ws := filepath.Join(fx.base, "ws")
	writeFile(t, filepath.Join(ws, "src", "main.go"))
	writeFile(t, filepath.Join(ws, ".env"))
	writeFile(t, filepath.Join(ws, ".env.local"))
	writeFile(t, filepath.Join(ws, ".git", "config"))
	writeFile(t, filepath.Join(ws, "deploy", "key.pem"))
	writeFile(t, filepath.Join(ws, "id_ed25519"))
	writeFile(t, filepath.Join(ws, "id_ed25519.pub"))
	writeFile(t, filepath.Join(ws, ".ENV"))
	writeFile(t, filepath.Join(ws, "Deploy", "KEY.PEM"))
	writeFile(t, filepath.Join(ws, "ID_RSA"))
	writeFile(t, filepath.Join(ws, ".Git", "config"))
	writeFile(t, filepath.Join(ws, "prod.env"))
	writeFile(t, filepath.Join(ws, "credentials.json"))
	writeFile(t, filepath.Join(ws, "Credentials-backup.txt"))
	writeFile(t, filepath.Join(ws, "putty.PPK"))
	writeFile(t, filepath.Join(ws, ".docker", "config.json"))
	writeFile(t, filepath.Join(ws, "svc", ".Docker", "Config.JSON"))
	writeFile(t, filepath.Join(ws, "config.json"))
	symlink(t, fx.outside, filepath.Join(ws, "link.txt"))
	return extraFixture{fixture: fx, ws: ws}
}

// assigned returns a lookup that gives bot1 the given extra roots.
func assigned(roots ...guard.ExtraRoot) guard.ExtraRootLookup {
	return func(_ context.Context, actor string) ([]guard.ExtraRoot, error) {
		if actor != "bot1" {
			return nil, nil
		}
		return roots, nil
	}
}

// newExtraGuardWith builds a guard over the same fixture as fx with the given extra roots lookup.
func newExtraGuardWith(t *testing.T, fx extraFixture, lookup guard.ExtraRootLookup) *guard.Guard {
	t.Helper()
	store, err := guard.NewMemoryStore(fixedClock{}, &seqIDs{})
	require.NoError(t, err)
	g, err := guard.NewGuard(guard.Config{
		Roots: func(_ context.Context, actor string) (string, error) {
			if actor == "bot1" {
				return fx.root, nil
			}
			return "", errors.New("unknown actor")
		},
		Store:   store,
		Auditor: guard.NewMemoryAuditor(),
		Clock:   fixedClock{},
		Extra:   lookup,
	})
	require.NoError(t, err)
	return g
}

func TestExtraRootIsReadWithoutAGrant(t *testing.T) {
	fx := newExtraFixture(t)
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: false}))

	root, err := g.AuthorizeIn(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "src", "main.go")})

	require.NoError(t, err)
	assert.Equal(t, fx.ws, root, "the root that confines the read is the assigned workspace")
}

func TestExtraRootWriteNeedsTheWriteFlag(t *testing.T) {
	fx := newExtraFixture(t)
	target := filepath.Join(fx.ws, "src", "main.go")
	readOnly := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: false}))
	writable := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: true}))
	ctx := context.Background()

	for _, action := range []guard.Action{guard.ActionWrite, guard.ActionEdit} {
		err := readOnly.Authorize(ctx, guard.Request{Actor: "bot1", Action: action, Target: target})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "a read-only workspace asks for %s", action)

		root, err := writable.AuthorizeIn(ctx, guard.Request{Actor: "bot1", Action: action, Target: target})
		require.NoError(t, err, "a writable workspace allows %s", action)
		assert.Equal(t, fx.ws, root)
	}
}

// TestDeepestAssignedRootDecidesTheMode: when assigned workspaces nest, the deepest one that holds the target decides its mode,
// whatever the order of the assignments. A read-only workspace inside a writable one is not writable.
func TestDeepestAssignedRootDecidesTheMode(t *testing.T) {
	fx := newExtraFixture(t)
	inner := filepath.Join(fx.ws, "docs")
	target := filepath.Join(inner, "readme.md")
	writeFile(t, target)
	outerWrite := guard.ExtraRoot{Path: fx.ws, Write: true}
	innerRead := guard.ExtraRoot{Path: inner, Write: false}
	ctx := context.Background()
	for name, roots := range map[string][]guard.ExtraRoot{
		"outer first": {outerWrite, innerRead},
		"inner first": {innerRead, outerWrite},
	} {
		g := newExtraGuardWith(t, fx, assigned(roots...))

		err := g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: target})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "%s: the read-only nested workspace decides, so the write asks", name)

		root, err := g.AuthorizeIn(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: target})
		require.NoError(t, err, "%s: the nested workspace is still readable", name)
		assert.Equal(t, inner, root, "%s: the nested workspace confines its own files", name)

		root, err = g.AuthorizeIn(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: filepath.Join(fx.ws, "src", "main.go")})
		require.NoError(t, err, "%s: the writable outer workspace still allows writes outside the nested one", name)
		assert.Equal(t, fx.ws, root, "%s", name)
	}
}

// TestDeepestWritableWorkspaceInsideAReadOnlyOneIsWritable: the same rule the other way round. A writable workspace nested in a
// read-only one is writable inside itself, and the read-only one still decides outside it.
func TestDeepestWritableWorkspaceInsideAReadOnlyOneIsWritable(t *testing.T) {
	fx := newExtraFixture(t)
	inner := filepath.Join(fx.ws, "docs")
	target := filepath.Join(inner, "readme.md")
	writeFile(t, target)
	outerRead := guard.ExtraRoot{Path: fx.ws, Write: false}
	innerWrite := guard.ExtraRoot{Path: inner, Write: true}
	ctx := context.Background()
	for name, roots := range map[string][]guard.ExtraRoot{
		"outer first": {outerRead, innerWrite},
		"inner first": {innerWrite, outerRead},
	} {
		g := newExtraGuardWith(t, fx, assigned(roots...))

		root, err := g.AuthorizeIn(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: target})
		require.NoError(t, err, "%s: the writable nested workspace allows the write", name)
		assert.Equal(t, inner, root, "%s", name)

		err = g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: filepath.Join(fx.ws, "src", "main.go")})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "%s: outside the nested workspace the read-only one decides, so the write asks", name)
	}
}

func TestExtraRootRefusesEscapesThroughLinksAndDotDot(t *testing.T) {
	fx := newExtraFixture(t)
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: true}))
	escapes := map[string]string{
		"a symbolic link to a file outside":     filepath.Join(fx.ws, "link.txt"),
		"a dot-dot that climbs out":             fx.ws + "/../outside/secret.txt",
		"a dot-dot after a link out of it":      fx.ws + "/link.txt/../notes.txt",
		"a sibling of the bot's root by prefix": filepath.Join(fx.base, "data", "bot10", "x.txt"),
	}
	for name, target := range escapes {
		root, err := g.AuthorizeIn(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: target})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "%s must ask the user", name)
		assert.Empty(t, root, "%s is not confined by any root", name)
	}
}

func TestExtraRootKeepsSecretsBehindAGrant(t *testing.T) {
	fx := newExtraFixture(t)
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: true}))
	ctx := context.Background()
	secrets := []string{".env", ".env.local", filepath.Join(".git", "config"), filepath.Join("deploy", "key.pem"), "id_ed25519",
		".ENV", filepath.Join(".Git", "config"), filepath.Join("Deploy", "KEY.PEM"), "ID_RSA",
		"prod.env", "credentials.json", "Credentials-backup.txt", "putty.PPK",
		filepath.Join(".docker", "config.json"), filepath.Join("svc", ".Docker", "Config.JSON")}
	for _, secret := range secrets {
		err := g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, secret)})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "%s is a secret: reading it asks the user", secret)
	}
	require.NoError(t, g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "src", "main.go")}),
		"an ordinary file of the workspace is read without asking")
	require.NoError(t, g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "id_ed25519.pub")}),
		"a public key is not a secret")
	require.NoError(t, g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "config.json")}),
		"a config.json outside .docker is not a secret")
}

// TestReadOnlyWorkspaceInsideTheBotDirectoryIsReadOnly: an assigned workspace inside the bot's directory keeps its own mode for
// the paths inside it. Read-only there means write and edit ask; the rest of the bot's directory stays writable, and a read-only
// workspace is confined by itself.
func TestReadOnlyWorkspaceInsideTheBotDirectoryIsReadOnly(t *testing.T) {
	fx := newExtraFixture(t)
	shared := filepath.Join(fx.root, "shared")
	writeFile(t, filepath.Join(shared, "doc.md"))
	ctx := context.Background()
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: shared, Write: false}))

	for _, action := range []guard.Action{guard.ActionWrite, guard.ActionEdit} {
		err := g.Authorize(ctx, guard.Request{Actor: "bot1", Action: action, Target: filepath.Join(shared, "doc.md")})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "a read-only workspace inside the bot directory asks for %s", action)
	}
	root, err := g.AuthorizeIn(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(shared, "doc.md")})
	require.NoError(t, err)
	assert.Equal(t, shared, root, "the read is confined by the workspace that holds it")
	root, err = g.AuthorizeIn(ctx, guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: filepath.Join(fx.root, "notes.txt")})
	require.NoError(t, err, "the rest of the bot directory is still writable")
	assert.Equal(t, fx.root, root)
}

// TestWritableWorkspaceInsideTheBotDirectoryIsConfinedByItself: a writable workspace inside the bot's directory allows writes
// there, and the workspace is the root that confines them.
func TestWritableWorkspaceInsideTheBotDirectoryIsConfinedByItself(t *testing.T) {
	fx := newExtraFixture(t)
	shared := filepath.Join(fx.root, "shared")
	writeFile(t, filepath.Join(shared, "doc.md"))
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: shared, Write: true}))

	root, err := g.AuthorizeIn(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionWrite, Target: filepath.Join(shared, "doc.md")})

	require.NoError(t, err)
	assert.Equal(t, shared, root)
}

// TestAStaleExtraRootPathGrantsNothing: a workspace assigned at a real path whose folder is then replaced by a link to a private
// directory grants nothing. The guard resolves the assigned path on every use and refuses a path that no longer is its own real
// location, so the private directory is not reached through the grant.
func TestAStaleExtraRootPathGrantsNothing(t *testing.T) {
	fx := newExtraFixture(t)
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: fx.ws, Write: true}))
	ctx := context.Background()
	require.NoError(t, os.Rename(fx.ws, fx.ws+"-moved"))
	symlink(t, filepath.Dir(fx.outside), fx.ws)

	for _, action := range []guard.Action{guard.ActionRead, guard.ActionWrite} {
		err := g.Authorize(ctx, guard.Request{Actor: "bot1", Action: action, Target: filepath.Join(fx.ws, "secret.txt")})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "%s: the folder became a link to a private directory, so the grant does not reach it", action)
	}
}

func TestExtraRootThatIsGoneIsIgnored(t *testing.T) {
	fx := newExtraFixture(t)
	gone := filepath.Join(fx.base, "deleted-workspace")
	g := newExtraGuardWith(t, fx, assigned(guard.ExtraRoot{Path: gone, Write: true}))

	err := g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "src", "main.go")})

	var required *guard.PermissionRequiredError
	require.ErrorAs(t, err, &required, "a root that no longer exists grants nothing, and the read asks the user")
}

func TestExtraRootLookupFailureRefusesTheAction(t *testing.T) {
	fx := newExtraFixture(t)
	lookupErr := errors.New("assignments unreadable")
	g := newExtraGuardWith(t, fx, func(context.Context, string) ([]guard.ExtraRoot, error) { return nil, lookupErr })

	err := g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "src", "main.go")})

	require.ErrorIs(t, err, lookupErr, "an unreadable assignment refuses the action, it does not fall back to a grant")
}

func TestWithoutExtraRootsOutsideTheRootStillAsks(t *testing.T) {
	fx := newExtraFixture(t)
	g := newExtraGuardWith(t, fx, nil)

	err := g.Authorize(context.Background(), guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "src", "main.go")})

	var required *guard.PermissionRequiredError
	require.ErrorAs(t, err, &required, "with no assignment the workspace is outside the root and asks, as before")
}
