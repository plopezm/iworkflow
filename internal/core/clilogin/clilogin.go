// Package clilogin runs the browser login of a vendor CLI (`claude auth login`, `codex login`) and reports its state. It is
// transversal: the bots module signs its providers in through it, and the agent screens will reuse it. It never reads or
// keeps what the CLI prints beyond what the snapshot needs: the authorization URL, whether the CLI waits for a pasted code,
// and how the last login ended. Neither the URL, nor the code, nor the output is logged or returned in an error.
package clilogin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// DefaultTimeout ends a login that the user does not finish.
const DefaultTimeout = 5 * time.Minute

const (
	// maxOutput caps what is kept of the output of a login: the URL and the prompt come first, the rest is only scanned.
	maxOutput = 64 << 10
	// maxCode caps a pasted code.
	maxCode = 4096
	// killGrace bounds how long the output may stay open after the process is gone.
	killGrace = 5 * time.Second
)

// Errors the runner returns. Callers match them with errors.Is.
var (
	// ErrBusy means a login for the same CLI is already in progress: at most one runs per CLI.
	ErrBusy = errors.New("a login for this CLI is already in progress")
	// ErrNotActive means there is no login in progress for the CLI.
	ErrNotActive = errors.New("no login is in progress for this CLI")
	// ErrNoCodePrompt means the CLI is not waiting for a pasted code now.
	ErrNoCodePrompt = errors.New("the CLI is not waiting for a code")
	// ErrClosed means the runner was closed: no login starts after that.
	ErrClosed = errors.New("the login runner is closed")
)

// Outcome says how a finished login ended.
type Outcome string

const (
	// OutcomeDone means the CLI exited with status 0. The caller still checks the login itself.
	OutcomeDone Outcome = "done"
	// OutcomeFailed means the CLI exited with another status, or could not start.
	OutcomeFailed Outcome = "failed"
	// OutcomeCanceled means the login was cancelled or the runner closed.
	OutcomeCanceled Outcome = "canceled"
	// OutcomeTimedOut means the login ran past its timeout and was killed.
	OutcomeTimedOut Outcome = "timed_out"
)

// Spec describes one login.
type Spec struct {
	// Key names the CLI: one login per key at a time.
	Key string
	// Binary is the resolved path of the CLI. The caller looks it up, so the runner never guesses a binary.
	Binary string
	Args   []string
	// Env is the whole environment of the CLI. The caller filters it; nil inherits nothing.
	Env []string
	// Timeout ends the login. Zero means DefaultTimeout.
	Timeout time.Duration
	// CodePrompt is the text the CLI prints when it reads a pasted code from stdin. Empty means the CLI takes no code.
	CodePrompt string
}

// Snapshot is what the caller shows of a login.
type Snapshot struct {
	// Active says a login is running for the key.
	Active bool
	// URL is the authorization URL the CLI printed, empty until it prints one.
	URL string
	// AcceptsCode says the CLI waits for a pasted code now.
	AcceptsCode bool
	// Outcome is how the last finished login ended, empty when none did since the runner started.
	Outcome Outcome
}

// Runner owns the logins of the CLIs. Each login is a process of its own group, and the runner ends it on cancel, on timeout
// and on Close. Its methods are safe for concurrent use.
type Runner struct {
	mu     sync.Mutex
	active map[string]*login
	last   map[string]Outcome
	closed bool
	wg     sync.WaitGroup
}

// NewRunner returns a runner with no login.
func NewRunner() *Runner {
	return &Runner{active: map[string]*login{}, last: map[string]Outcome{}}
}

// Start runs the login. It returns ErrBusy while another login of the same key runs, and ErrClosed after Close. A CLI that
// cannot start records OutcomeFailed for the key and returns the start error without its output.
func (r *Runner) Start(spec Spec) error {
	if spec.Key == "" || spec.Binary == "" {
		return errors.New("clilogin: a login needs a key and a binary")
	}
	if spec.Timeout <= 0 {
		spec.Timeout = DefaultTimeout
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrClosed
	}
	if _, busy := r.active[spec.Key]; busy {
		return ErrBusy
	}
	l := &login{key: spec.Key, codePrompt: spec.CodePrompt, stop: make(chan struct{}), done: make(chan struct{})}
	// The process is ended by its group (cancel, timeout, Close), not by a context, so the command never takes one.
	cmd := exec.CommandContext(context.Background(), spec.Binary, spec.Args...)
	cmd.Env = spec.Env
	cmd.Stdout = &scanner{l: l}
	cmd.Stderr = &scanner{l: l}
	cmd.WaitDelay = killGrace
	stdin, err := cmd.StdinPipe()
	if err != nil {
		r.last[spec.Key] = OutcomeFailed
		return fmt.Errorf("clilogin: stdin of the CLI: %w", err)
	}
	l.stdin = stdin
	setGroup(cmd)
	if err := cmd.Start(); err != nil {
		r.last[spec.Key] = OutcomeFailed
		return fmt.Errorf("clilogin: start the CLI: %w", err)
	}
	l.cmd = cmd
	delete(r.last, spec.Key)
	r.active[spec.Key] = l
	r.wg.Add(1)
	go r.supervise(l, spec.Timeout)
	return nil
}

// supervise waits for the process and owns its end: exit, timeout, or a stop from Cancel or Close.
func (r *Runner) supervise(l *login, timeout time.Duration) {
	defer r.wg.Done()
	// Wait is run here and its result received below, so no goroutine is left behind.
	waitCh := make(chan error, 1)
	go func() { waitCh <- l.cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var err error
	select {
	case err = <-waitCh:
	case <-timer.C:
		l.end(OutcomeTimedOut)
		l.kill()
		err = <-waitCh
	case <-l.stop:
		l.kill()
		err = <-waitCh
	}
	outcome := l.endedWith()
	if outcome == "" {
		outcome = OutcomeFailed
		if err == nil {
			outcome = OutcomeDone
		}
	}
	r.mu.Lock()
	delete(r.active, l.key)
	r.last[l.key] = outcome
	r.mu.Unlock()
	close(l.done)
}

// Snapshot reports the login of the key.
func (r *Runner) Snapshot(key string) Snapshot {
	r.mu.Lock()
	l, active := r.active[key]
	outcome := r.last[key]
	r.mu.Unlock()
	if !active {
		return Snapshot{Outcome: outcome}
	}
	url, accepts := l.view()
	return Snapshot{Active: true, URL: url, AcceptsCode: accepts}
}

// Cancel ends the login of the key and its processes. It returns ErrNotActive when none runs.
func (r *Runner) Cancel(key string) error {
	r.mu.Lock()
	l, active := r.active[key]
	r.mu.Unlock()
	if !active {
		return ErrNotActive
	}
	l.stopOnce.Do(func() {
		l.end(OutcomeCanceled)
		close(l.stop)
	})
	// The answer comes once the login is gone, so a status read right after it does not still see the sign-in running.
	<-l.done
	return nil
}

// SubmitCode writes a pasted code to the CLI. It is refused unless the CLI is waiting for one. The code is never logged.
func (r *Runner) SubmitCode(key string, code string) error {
	r.mu.Lock()
	l, active := r.active[key]
	r.mu.Unlock()
	if !active {
		return ErrNotActive
	}
	code = strings.TrimSpace(code)
	if code == "" || len(code) > maxCode || strings.ContainsAny(code, "\r\n") {
		return errors.New("clilogin: the code must be one line of text")
	}
	return l.submit(code)
}

// Close ends every login, kills its processes, waits until they are gone, and refuses new logins.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	logins := make([]*login, 0, len(r.active))
	for _, l := range r.active {
		logins = append(logins, l)
	}
	r.mu.Unlock()
	for _, l := range logins {
		l.stopOnce.Do(func() {
			l.end(OutcomeCanceled)
			close(l.stop)
		})
	}
	r.wg.Wait()
}

// login is one running CLI process and what its output says.
type login struct {
	key        string
	codePrompt string
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stop       chan struct{}
	stopOnce   sync.Once
	// done is closed once the login has left the runner's active set.
	done chan struct{}

	mu     sync.Mutex
	output bytes.Buffer
	url    string
	// urlDone says the URL is final: a non-URL character follows it in the output, so no later write extends it.
	urlDone   bool
	prompts   int
	submitted int
	ended     Outcome
	killOnce  sync.Once
}

// scanner receives the output of the CLI: it keeps a capped copy and reads the URL and the prompt from it.
type scanner struct{ l *login }

// Write keeps what fits and scans the rest; it never fails, so the CLI never blocks on a full pipe.
func (s *scanner) Write(p []byte) (int, error) {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	if room := maxOutput - s.l.output.Len(); room > 0 {
		if len(p) > room {
			s.l.output.Write(p[:room])
		} else {
			s.l.output.Write(p)
		}
	}
	s.l.scan()
	return len(p), nil
}

var urlPattern = regexp.MustCompile(`https://[^\s"'<>]+`)

// scan updates the URL and the prompt count from the output kept so far. The caller holds l.mu.
func (l *login) scan() {
	if !l.urlDone {
		if loc := urlPattern.FindIndex(l.output.Bytes()); loc != nil {
			l.url = string(l.output.Bytes()[loc[0]:loc[1]])
			// A match that runs to the end of the output may still grow with the next write.
			l.urlDone = loc[1] < l.output.Len()
		}
	}
	if l.codePrompt != "" {
		l.prompts = strings.Count(l.output.String(), l.codePrompt)
	}
}

func (l *login) view() (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.url, l.prompts > l.submitted
}

func (l *login) submit(code string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.prompts <= l.submitted {
		return ErrNoCodePrompt
	}
	if _, err := io.WriteString(l.stdin, code+"\n"); err != nil {
		return fmt.Errorf("clilogin: send the code: %w", err)
	}
	l.submitted = l.prompts
	return nil
}

// end records how the login ends, the first reason only: a timeout that races a cancel keeps the first.
func (l *login) end(outcome Outcome) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended == "" {
		l.ended = outcome
	}
}

func (l *login) endedWith() Outcome {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ended
}

// kill ends the whole process group of the CLI. The group is the CLI's own (see process.SetProcessGroup), so what it
// started dies with it. A group that is already gone is not an error.
func (l *login) kill() {
	l.killOnce.Do(func() { killGroup(l.cmd) })
}
