package guard_test

import (
	"context"
	"errors"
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
		".ENV", filepath.Join(".Git", "config"), filepath.Join("Deploy", "KEY.PEM"), "ID_RSA"}
	for _, secret := range secrets {
		err := g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, secret)})
		var required *guard.PermissionRequiredError
		require.ErrorAs(t, err, &required, "%s is a secret: reading it asks the user", secret)
	}
	require.NoError(t, g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "src", "main.go")}),
		"an ordinary file of the workspace is read without asking")
	require.NoError(t, g.Authorize(ctx, guard.Request{Actor: "bot1", Action: guard.ActionRead, Target: filepath.Join(fx.ws, "id_ed25519.pub")}),
		"a public key is not a secret")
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

// TestSandboxMountsNoAssignedWorkspace: a sandboxed command receives no assigned workspace, read or write. The file tools
// reach them; the commands do not.
func TestSandboxMountsNoAssignedWorkspace(t *testing.T) {
	fx := newExtraFixture(t)
	ws2 := filepath.Join(fx.base, "ws2")
	mkdirs(t, ws2)
	lookup := assigned(guard.ExtraRoot{Path: fx.ws, Write: false}, guard.ExtraRoot{Path: ws2, Write: true})
	g := newExtraGuardWith(t, fx, lookup)
	sb := identitySandbox()
	ex, err := guard.NewExecutor(guard.ExecConfig{
		Guard: g, Auditor: guard.NewMemoryAuditor(), Clock: fixedClock{}, IDs: &seqIDs{},
		Sandboxes: []guard.Sandbox{sb},
	})
	require.NoError(t, err)

	_, err = ex.Run(context.Background(), guard.Spec{Actor: "bot1", Root: fx.root, Command: "true"})
	require.NoError(t, err)

	confs := sb.confinements()
	require.NotEmpty(t, confs)
	last := confs[len(confs)-1]
	assert.Empty(t, last.Extra, "no assigned workspace is mounted into the sandbox")
}
