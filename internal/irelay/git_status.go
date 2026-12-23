package irelay

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"iworkflow/internal/core/relayproto"
)

// maxStatusFieldBytes bounds one NUL-terminated field of git status. A path is a few kilobytes at most.
const maxStatusFieldBytes int = 1 << 20

// gitStatusBounded runs git status in folder and returns the changes it reports, at most limit of them. truncated is set when
// git has more: the rest of its output is never read, and git is stopped. The read is bounded by the number of changes, so
// a worktree with a huge status costs the node the same as one at the limit.
func gitStatusBounded(ctx context.Context, timeout time.Duration, folder string, limit int) ([]relayproto.WorktreeChange, bool, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"status", "--porcelain=v1", "-z", "--untracked-files=all"}
	joined := strings.Join(args, " ")
	cmd := exec.CommandContext(cmdCtx, "git", append([]string{"-c", "credential.helper="}, args...)...)
	cmd.Dir = folder
	cmd.Env = gitEnv()
	cmd.WaitDelay = gitWaitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, fmt.Errorf("read git status of %s: %w", folder, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, false, fmt.Errorf("run git %s: %w", joined, err)
	}
	changes, truncated, scanErr := scanWorktreeStatus(stdout, limit)
	if truncated || scanErr != nil {
		// Git has nothing more the answer needs, or its output cannot be read: it is stopped, and its exit is not the answer.
		cancel()
	}
	waitErr := cmd.Wait()
	if truncated {
		return changes, true, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, false, fmt.Errorf("git %s stopped: %w", joined, ctxErr)
	}
	if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
		return nil, false, &gitTimeoutError{args: joined, limit: timeout}
	}
	if scanErr != nil {
		return nil, false, fmt.Errorf("read git status of %s: %w", folder, scanErr)
	}
	var exit *exec.ExitError
	if errors.As(waitErr, &exit) {
		return nil, false, &gitFailure{args: joined, code: exit.ExitCode(), stderr: strings.TrimSpace(stderr.String())}
	}
	if waitErr != nil {
		return nil, false, fmt.Errorf("run git %s: %w", joined, waitErr)
	}
	return changes, false, nil
}

// scanWorktreeStatus reads the NUL-separated porcelain v1 output of git status one entry at a time and keeps at most limit
// changes. It stops reading as soon as it finds a change beyond the limit, and reports that as truncated. Each entry is two
// status columns, a space and the path; a rename or copy carries its original path as the next field, which is skipped.
// Ignored and clean entries are never listed.
func scanWorktreeStatus(source io.Reader, limit int) ([]relayproto.WorktreeChange, bool, error) {
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 0, 4<<10), maxStatusFieldBytes)
	scanner.Split(splitNULField)
	changes := []relayproto.WorktreeChange{}
	for scanner.Scan() {
		field := scanner.Text()
		if len(field) < 4 {
			continue
		}
		index, worktree := rune(field[0]), rune(field[1])
		if isRenameOrCopy(index) || isRenameOrCopy(worktree) {
			if !scanner.Scan() {
				break
			}
		}
		kind, ok := worktreeKind(index, worktree)
		if !ok {
			continue
		}
		if len(changes) == limit {
			return changes, true, nil
		}
		changes = append(changes, relayproto.WorktreeChange{
			Path:     field[3:],
			Kind:     kind,
			Staged:   index != ' ' && index != '?' && index != '!',
			Unstaged: worktree != ' ',
		})
	}
	if err := scanner.Err(); err != nil {
		return changes, false, fmt.Errorf("read the entries of git status: %w", err)
	}
	return changes, false, nil
}

// splitNULField is the bufio split function of NUL-terminated fields: each token is one field, without its NUL.
func splitNULField(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, 0); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}
