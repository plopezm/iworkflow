package irelay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"iworkflow/internal/core/relayproto"
)

const (
	// taskBranchPrefix and legacyTaskBranchPrefix mirror the rule of the master (models.IsTaskBranch). The node does not
	// import the master's domain, so the rule is written again here and pinned by a test with the same cases.
	taskBranchPrefix       string = "iwf/"
	legacyTaskBranchPrefix string = "pi/"

	// transferredNamespace holds the refs that bundles delivered, one sub-namespace per repo key. The master's ref
	// names are kept after the "refs/" prefix, so refs/remotes/origin/main is stored at refs/relay/<key>/remotes/origin/main.
	transferredNamespace string = "refs/relay/"
)

var repoKeyPattern *regexp.Regexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// apiError is a refusal the node answers with a status and a protocol error code.
type apiError struct {
	status  int
	code    relayproto.ErrorCode
	message string
}

func (e *apiError) Error() string {
	return e.message
}

func newAPIError(status int, code relayproto.ErrorCode, format string, args ...any) *apiError {
	return &apiError{status: status, code: code, message: fmt.Sprintf(format, args...)}
}

// gitFailure is a git command that ran and exited non-zero. Its stderr carries the reason git gave.
type gitFailure struct {
	args   string
	code   int
	stderr string
}

func (e *gitFailure) Error() string {
	return fmt.Sprintf("git %s failed (exit %d): %s", e.args, e.code, e.stderr)
}

// runGit runs git in dir (the current folder when dir is empty) and returns its trimmed stdout. Git gets no
// credentials and never prompts: GIT_* variables of the environment are dropped, GIT_TERMINAL_PROMPT=0 is set and
// the credential helper list is emptied. The node cache has no remotes, so no command here reaches origin.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	full := append([]string{"-c", "credential.helper="}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("git %s stopped: %w", strings.Join(args, " "), ctxErr)
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", &gitFailure{args: strings.Join(args, " "), code: exit.ExitCode(), stderr: strings.TrimSpace(stderr.String())}
		}
		return "", fmt.Errorf("run git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// gitEnv is the environment git runs with: the caller's variables without any GIT_* one, plus the no-prompt flag and
// the C locale so the messages the node matches on are stable.
func gitEnv() []string {
	environ := []string{}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(strings.ToUpper(kv), "GIT_") {
			continue
		}
		environ = append(environ, kv)
	}
	return append(environ, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
}

// refExists reports whether ref resolves in repo. A missing ref is false, not an error.
func refExists(ctx context.Context, repo string, ref string) (bool, error) {
	_, err := runGit(ctx, repo, "rev-parse", "--verify", "--quiet", ref)
	if err == nil {
		return true, nil
	}
	var failure *gitFailure
	if errors.As(err, &failure) && failure.code == 1 {
		return false, nil
	}
	return false, err
}

// checkRefFormat rejects a ref name git would not store. It runs without a repository: the rule is git's own.
func checkRefFormat(ctx context.Context, ref string) error {
	_, err := runGit(ctx, "", "check-ref-format", ref)
	if err == nil {
		return nil
	}
	var failure *gitFailure
	if errors.As(err, &failure) {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "%q is not a valid ref name", ref)
	}
	return err
}

// validateSourceRef accepts a full ref name, as the master sends it, that git would store.
func validateSourceRef(ctx context.Context, ref string) error {
	if !strings.HasPrefix(ref, "refs/") {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "ref %q must be a full ref name such as refs/heads/main", ref)
	}
	return checkRefFormat(ctx, ref)
}

// validateRepoKey accepts the key the master names a cache repository with. The key becomes a folder name and part of
// a ref name, so it is limited to a safe alphabet and cannot hold "..".
func validateRepoKey(key string) error {
	if !repoKeyPattern.MatchString(key) || strings.Contains(key, "..") {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest,
			"repo key %q must start with a letter or digit and use only letters, digits, dots, dashes and underscores", key)
	}
	return nil
}

// isTaskBranch mirrors models.IsTaskBranch of the master: the branches iworkflow creates for tasks are iwf/... or the
// legacy pi/... Anything else is never created or removed by the node.
func isTaskBranch(name string) bool {
	return strings.HasPrefix(name, taskBranchPrefix) || strings.HasPrefix(name, legacyTaskBranchPrefix)
}

// branchRef is the full ref name of a local branch.
func branchRef(branch string) string {
	return "refs/heads/" + branch
}

// transferredRef is where the node stores a ref a bundle carried for one repo key.
func transferredRef(repo string, source string) string {
	return transferredNamespace + repo + "/" + strings.TrimPrefix(source, "refs/")
}
