package searxng

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	// healthPath answers with the instance name, which is the token of this launch.
	healthPath     = "/config"
	healthInterval = 200 * time.Millisecond
	logFile        = "server.log"
	settingsFile   = "settings.yml"
)

// settingsTemplate keeps the defaults of the release and changes only what the app needs: loopback, JSON answers, no rate
// limiter (the only client is the app). The instance name is the launch's token, which the health check reads back.
const settingsTemplate = `use_default_settings: true
general:
  instance_name: "%s"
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
	url     string
	done    chan struct{}
	stop    func()
	logTail func() string
}

func (p *process) URL() string           { return p.url }
func (p *process) Done() <-chan struct{} { return p.done }

// LogTail is the end of the instance's log on one line, bounded. The app logs it when the instance exits unexpectedly.
func (p *process) LogTail() string { return p.logTail() }

// Stop kills the instance and waits until it is gone.
func (p *process) Stop() {
	p.stop()
	<-p.done
}

// Start launches the installed instance on a free loopback port and waits until it answers with its token.
func (e *Engine) Start(ctx context.Context) (outbound.LocalSearchProcess, error) {
	inst, err := e.locate(ctx)
	if err != nil {
		return nil, err
	}
	if !inst.ready() {
		return nil, errors.New("SearXNG is not installed: install it first")
	}
	port, err := freePort(ctx)
	if err != nil {
		return nil, err
	}
	key, err := randomToken()
	if err != nil {
		return nil, err
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	settings := filepath.Join(inst.folder, settingsFile)
	if err := os.WriteFile(settings, fmt.Appendf(nil, settingsTemplate, token, port, key), 0o600); err != nil {
		return nil, fmt.Errorf("write the SearXNG settings: %w", err)
	}
	script, err := writeWatchdog(inst.folder)
	if err != nil {
		return nil, err
	}
	log, err := os.OpenFile(filepath.Join(inst.folder, logFile), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the SearXNG log: %w", err)
	}
	command := exec.Command(inst.venvPython(), watchedArgs(script, "searx.webapp")...) //nolint:gosec,noctx // a path the engine owns; Stop ends the process, not a context
	command.Dir = inst.sourceDir()
	command.Env = childEnv("SEARXNG_SETTINGS_PATH=" + settings)
	command.Stdout = log
	command.Stderr = log
	command.WaitDelay = 2 * time.Second
	isolate(command)
	// The app keeps this pipe's write end open for the whole life of the instance: when the app exits, the watchdog sees
	// end of file and ends SearXNG. Wait closes the pipe once the instance is gone.
	stdin, err := command.StdinPipe()
	if err != nil {
		_ = log.Close()
		return nil, fmt.Errorf("start SearXNG: %w", err)
	}

	instance := &process{
		url:     "http://127.0.0.1:" + strconv.Itoa(port),
		done:    make(chan struct{}),
		logTail: func() string { return readLogTail(inst.folder) },
	}
	started := make(chan error, 1)
	go func() {
		defer close(instance.done)
		defer func() { _ = log.Close() }() // The child holds its own descriptor; nothing is buffered here.
		err := command.Start()
		started <- err
		if err == nil {
			_ = command.Wait() // The exit is reported by done; the reason is in the log.
			// The webapp may have left children behind; they must not outlive it (see killLeftovers).
			killLeftovers(command)
		}
	}()
	if err := <-started; err != nil {
		<-instance.done
		_ = stdin.Close()
		return nil, fmt.Errorf("start SearXNG: %w", err)
	}
	instance.stop = func() { //nolint:contextcheck // Stop has no caller context: the kill must run whatever ctx did.
		select {
		case <-instance.done:
		default:
			_ = kill(command) // It may have just exited; done is what confirms it.
		}
	}
	if err := waitHealthy(ctx, instance, token, e.startTimeout); err != nil {
		instance.Stop()
		return nil, fmt.Errorf("start SearXNG: %w: %s", err, readLogTail(inst.folder))
	}
	return instance, nil
}

// waitHealthy returns once the launched instance answers with its token, or fails when it exits or takes too long. Another
// listener on the port answers with another name, so it is not accepted.
func waitHealthy(ctx context.Context, instance *process, token string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	ticker := time.NewTicker(healthInterval)
	defer ticker.Stop()
	for {
		if err := probe(ctx, client, instance.url, token); err == nil {
			return nil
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

// probe asks the instance for its name and accepts it only when the name is this launch's token.
func probe(ctx context.Context, client *http.Client, base string, token string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+healthPath, nil)
	if err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("health check: status %d", response.StatusCode)
	}
	var config struct {
		InstanceName string `json:"instance_name"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&config); err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	if config.InstanceName != token {
		return errors.New("health check: another instance answers")
	}
	return nil
}

func readLogTail(folder string) string {
	content, err := os.ReadFile(filepath.Join(folder, logFile))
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
