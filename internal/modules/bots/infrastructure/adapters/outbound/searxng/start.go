package searxng

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	healthPath     = "/healthz"
	healthInterval = 200 * time.Millisecond
	logFile        = "server.log"
)

// settingsTemplate keeps the defaults of the release and changes only what the app needs: loopback, JSON answers, no rate
// limiter (the only client is the app).
const settingsTemplate = `use_default_settings: true
server:
  bind_address: "127.0.0.1"
  port: %d
  secret_key: "%s"
  limiter: false
  image_proxy: false
search:
  formats:
    - html
    - json
`

// process is a launched instance.
type process struct {
	url  string
	done chan struct{}
	stop func()
}

func (p *process) URL() string           { return p.url }
func (p *process) Done() <-chan struct{} { return p.done }

// Stop kills the instance and waits until it is gone.
func (p *process) Stop() {
	p.stop()
	<-p.done
}

// Start launches the installed instance on a free loopback port and waits until it answers.
func (e *Engine) Start(ctx context.Context) (outbound.LocalSearchProcess, error) {
	port, err := freePort(ctx)
	if err != nil {
		return nil, err
	}
	key, err := secretKey()
	if err != nil {
		return nil, err
	}
	settings := filepath.Join(e.dir(), "settings.yml")
	if err := os.WriteFile(settings, fmt.Appendf(nil, settingsTemplate, port, key), 0o600); err != nil {
		return nil, fmt.Errorf("write the SearXNG settings: %w", err)
	}
	log, err := os.OpenFile(filepath.Join(e.dir(), logFile), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the SearXNG log: %w", err)
	}
	command := exec.Command(e.venvPython(), "-m", "searx.webapp") //nolint:gosec,noctx // a path the engine owns; Stop ends the process, not a context
	command.Dir = e.sourceDir()
	command.Env = childEnv("SEARXNG_SETTINGS_PATH=" + settings)
	command.Stdout = log
	command.Stderr = log
	command.WaitDelay = 2 * time.Second
	isolate(command)

	instance := &process{url: "http://127.0.0.1:" + strconv.Itoa(port), done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		defer close(instance.done)
		defer func() { _ = log.Close() }() // The child holds its own descriptor; nothing is buffered here.
		// Linux ends the child with the thread that started it (see isolate), so this goroutine keeps its thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := command.Start()
		started <- err
		if err == nil {
			_ = command.Wait() // The exit is reported by done; the reason is in the log.
			// The webapp may have left children in its group; they must not outlive it. Kill is a no-op when none are left.
			_ = kill(command)
		}
	}()
	if err := <-started; err != nil {
		<-instance.done
		return nil, fmt.Errorf("start SearXNG: %w", err)
	}
	instance.stop = func() {
		select {
		case <-instance.done:
		default:
			_ = kill(command) // It may have just exited; done is what confirms it.
		}
	}
	if err := e.waitHealthy(ctx, instance); err != nil {
		instance.Stop()
		return nil, fmt.Errorf("start SearXNG: %w: %s", err, e.logTail())
	}
	return instance, nil
}

// waitHealthy returns once the instance answers, or fails when it exits or takes too long.
func (e *Engine) waitHealthy(ctx context.Context, instance *process) error {
	ctx, cancel := context.WithTimeout(ctx, e.startTimeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	ticker := time.NewTicker(healthInterval)
	defer ticker.Stop()
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, instance.url+healthPath, nil)
		if err != nil {
			return fmt.Errorf("health check: %w", err)
		}
		if response, err := client.Do(request); err == nil {
			_, _ = io.Copy(io.Discard, response.Body) // Only the status matters.
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("it did not answer: %w", ctx.Err())
		case <-instance.done:
			return errors.New("it exited")
		case <-ticker.C:
		}
	}
}

func (e *Engine) logTail() string {
	content, err := os.ReadFile(filepath.Join(e.dir(), logFile))
	if err != nil {
		return ""
	}
	return tail(content)
}

// freePort asks the system for a loopback port. Another process could take it before SearXNG does; the start then fails
// and the next attempt picks another one.
func freePort(ctx context.Context) (port int, err error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("find a free port: %w", err)
	}
	defer func() { err = errors.Join(err, listener.Close()) }()
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("find a free port: not a TCP address")
	}
	return address.Port, nil
}
