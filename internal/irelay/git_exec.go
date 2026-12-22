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
	"time"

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

	// gitWaitDelay bounds how long a killed git command may keep its output pipes open before the node closes them.
	gitWaitDelay time.Duration = 5 * time.Second
)

var repoKeyPattern *regexp.Regexp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// apiError is a refusal the node answers with a status and a protocol error code. Its message is the only text the
// master sees; cause is the detail the node logs, such as git's own stderr.
type apiError struct {
	status  int
	code    relayproto.ErrorCode
	message string
	cause   error
}

func (e *apiError) Error() string {
	return e.message
}

func newAPIError(status int, code relayproto.ErrorCode, format string, args ...any) *apiError {
	return &apiError{status: status, code: code, message: fmt.Sprintf(format, args...)}
}

// withCause keeps the detail of a refusal for the node log.
func (e *apiError) withCause(cause error) *apiError {
	e.cause = cause
	return e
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

// gitTimeoutError is a git command the node stopped because it ran past its time limit.
type gitTimeoutError struct {
	args  string
	limit time.Duration
}

func (e *gitTimeoutError) Error() string {
	return fmt.Sprintf("git %s ran past its %s limit", e.args, e.limit)
}

// runGit runs git in dir (the current folder when dir is empty) and returns its trimmed stdout. The command is stopped
// when it runs past timeout, and when ctx is cancelled. Git gets no credentials and never prompts: GIT_* variables of
// the environment are dropped, GIT_TERMINAL_PROMPT=0 is set and the credential helper list is emptied. The node cache
// has no remotes, so no command here reaches origin.
func runGit(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	out, err := runGitRaw(ctx, timeout, dir, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// runGitRaw is runGit without the trimming: the stdout is what git wrote, so the content of a file keeps its last newline.
func runGitRaw(ctx context.Context, timeout time.Duration, dir string, args ...string) (string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"-c", "credential.helper="}, args...)
	cmd := exec.CommandContext(cmdCtx, "git", full...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	cmd.WaitDelay = gitWaitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	joined := strings.Join(args, " ")
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("git %s stopped: %w", joined, ctxErr)
		}
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			return "", &gitTimeoutError{args: joined, limit: timeout}
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", &gitFailure{args: joined, code: exit.ExitCode(), stderr: strings.TrimSpace(stderr.String())}
		}
		return "", fmt.Errorf("run git %s: %w", joined, err)
	}
	return stdout.String(), nil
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
func (h *GitHandler) refExists(ctx context.Context, repo string, ref string) (bool, error) {
	_, err := runGit(ctx, h.limits.GitTimeout, repo, "rev-parse", "--verify", "--quiet", ref)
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
func (h *GitHandler) checkRefFormat(ctx context.Context, ref string) error {
	_, err := runGit(ctx, h.limits.GitTimeout, "", "check-ref-format", ref)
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
func (h *GitHandler) validateSourceRef(ctx context.Context, ref string) error {
	if !strings.HasPrefix(ref, "refs/") {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "ref %q must be a full ref name such as refs/heads/main", ref)
	}
	return h.checkRefFormat(ctx, ref)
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
