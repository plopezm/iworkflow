// Package serverboot is the start-up shared by the web server binaries: iworkflow (the desktop shell's server) and
// iworkflow-server (headless). It mirrors the start-up of the Rust version: it reads the command line, opens the
// database, reads the saved network settings, listens, opens the browser when the program does, and serves until a
// signal or a restart request asks it to stop.
package serverboot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"iworkflow/internal/app"
	"iworkflow/internal/core/config"
	"iworkflow/internal/core/db"
	"iworkflow/internal/core/gitx"
	"iworkflow/internal/core/launch"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/logfile"
	"iworkflow/internal/core/logx"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/restart"
	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/core/site"
)

const (
	// defaultSiteAddr is the development address; the packaged defaults move the port.
	defaultSiteAddr string = "127.0.0.1:3000"
	defaultSiteRoot string = "web/static"
	readHeaderLimit        = 10 * time.Second
	shutdownTimeout        = 10 * time.Second
	exitUsage              = 2
	logLevelVar     string = "IWF_LOG_LEVEL"
	logMaxMBVar     string = "IWF_LOG_MAX_MB"
	logBackupsVar   string = "IWF_LOG_BACKUPS"
	engramURLVar    string = "IWF_ENGRAM_URL"
	defaultLogMaxMB        = 10
	defaultBackups         = 5
)

// relayMasterName is the name of the master certificate the relay nodes pin.
const relayMasterName string = "iworkflow-master"

// Program identifies the binary that runs the start-up. Each main package builds one.
type Program struct {
	// Name is the executable name: the usage text and the log lines name it.
	Name string
	// Version is the build version, stamped by the main package at build time.
	Version string
	// OpensBrowser reports whether the server opens the web UI once it listens. Only the desktop program does.
	OpensBrowser bool
}

// Main runs the server with args (the command line without the executable name) and returns the process exit code,
// which the main package passes to os.Exit. stdin feeds the hook command of the terminal agents.
func Main(program Program, args []string, stdin io.Reader) int {
	// The hook command of the terminal agents runs first: a hook must not open the log, read the .env or move the data folder.
	if len(args) > 0 && args[0] == sidechannel.Command {
		return runSideChannel(args[1:], stdin)
	}
	// Loaded first, like the Rust server: the file can set the log level and every IWF_* variable.
	dotEnvPath, dotEnvErr := loadDotEnv()
	// A requested move of the data folder runs before anything is opened in it (the log and the database live there).
	if err := moveDataFolder(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logOutput, closeLog, logFileErr := openLogOutput(os.Getenv)
	logger := slog.New(logx.NewStackHandler(slog.NewTextHandler(logOutput, &slog.HandlerOptions{Level: logLevel(os.Getenv(logLevelVar))})))
	// Many handlers log through the package-level slog functions; this sends them to the same file.
	slog.SetDefault(logger)
	if logFileErr != nil {
		logger.Warn("could not open the log file; logging to stderr only", "error", logFileErr)
	}
	if dotEnvErr != nil {
		logger.Warn("could not read the .env file", "error", dotEnvErr)
	} else if dotEnvPath != "" {
		logger.Debug("loaded the .env file", "path", dotEnvPath)
	}
	logger.Debug(program.Name+" version", "version", program.Version)
	code := run(logger, program, args)
	closeLog()
	return code
}

// moveDataFolder applies a pending move of the data folder. Progress goes to stderr: no log file exists yet,
// and the desktop shell reads these lines to know the start is slow on purpose.
func moveDataFolder() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return applyPendingMove(ctx, os.Getenv, logger)
}

// openLogOutput returns stderr teed into a size-rotated, gzip-compressed log file. The file is
// <data folder>/logs/iworkflow.log (IWF_HOME, default ~/.iworkflow), rotates past
// IWF_LOG_MAX_MB megabytes and keeps IWF_LOG_BACKUPS compressed backups. When the file cannot be
// opened it returns stderr, the close function and the error.
func openLogOutput(getenv func(string) string) (io.Writer, func(), error) {
	noop := func() {}
	dataDir, err := config.DataDir(getenv)
	if err != nil {
		return os.Stderr, noop, nil // no data folder known: stderr only
	}
	path := logfile.DefaultPath(dataDir)
	maxMB := positiveInt(getenv(logMaxMBVar), defaultLogMaxMB)
	backups := positiveInt(getenv(logBackupsVar), defaultBackups)
	file, err := logfile.Open(path, int64(maxMB)<<20, backups)
	if err != nil {
		return os.Stderr, noop, fmt.Errorf("log file %s: %w", path, err)
	}
	return io.MultiWriter(os.Stderr, file), func() { _ = file.Close() }, nil // closing at exit: nothing to recover
}

// positiveInt parses a positive integer, else returns fallback.
func positiveInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}

// loadDotEnv loads the .env of the working folder or its ancestors. A missing folder is not fatal.
func loadDotEnv() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("working directory: %w", err)
	}
	path, err := config.LoadDotEnv(dir)
	if err != nil {
		return "", fmt.Errorf("dotenv: %w", err)
	}
	return path, nil
}

// logLevel reads the log level: "debug" turns on the request log, anything else keeps info.
func logLevel(value string) slog.Level {
	if value == "debug" {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

// parseCommand reads the command line of program. Only the desktop program may open the browser: the headless server
// never does, whatever the options say.
func parseCommand(program Program, args []string) (launch.Command, error) {
	command, err := launch.Parse(program.Name, args)
	if err != nil {
		return launch.Command{}, fmt.Errorf("parse command line: %w", err)
	}
	if !program.OpensBrowser {
		command.Options.OpenBrowser = false
	}
	return command, nil
}

// run returns the process exit code.
func run(logger *slog.Logger, program Program, args []string) int {
	command, err := parseCommand(program, args)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	if command.Help {
		fmt.Println(launch.UsageFor(program.Name))
		return 0
	}

	if command.Version {
		fmt.Println(program.Version)
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	restartHandle := restart.NewHandle()
	if err := serve(ctx, logger, program, command.Options, restartHandle); err != nil {
		logger.Error(program.Name+" stopped", "error", err)
		return 1
	}
	return afterShutdown(ctx, logger, args, restartHandle)
}

// afterShutdown does what the Rust main does once the server has stopped: a supervised process exits
// with the restart code so the supervisor starts it again, an unsupervised one starts a copy of itself.
func afterShutdown(ctx context.Context, logger *slog.Logger, args []string, restartHandle *restart.Handle) int {
	switch restart.Decide(restartHandle.IsRequested(), restart.IsSupervised()) {
	case restart.ActionHandOver:
		return restart.ExitCode
	case restart.ActionRespawn:
		if err := restart.Respawn(ctx, args); err != nil {
			logger.Error("cannot restart the server", "error", err)
			return 1
		}
		return 0
	default:
		return 0
	}
}

// serve runs the server until it is stopped. It returns when the shutdown is complete.
func serve(ctx context.Context, logger *slog.Logger, program Program, options launch.Options, restartHandle *restart.Handle) error {
	// Worktrees with long paths fail on Windows without core.longpaths; it is not fatal.
	if err := gitx.EnableLongPaths(ctx); err != nil {
		logger.Warn("cannot enable core.longpaths in git", "error", err)
	}

	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	handle, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = handle.Close() }()
	if err := db.Migrate(ctx, handle); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	siteOptions, addrPinned, err := siteOptionsFrom(options)
	if err != nil {
		return err
	}
	// The bind address is read once at start-up: the saved network-access choice applies after a
	// restart, and an explicit --addr (or IWORKFLOW_ADDR) always takes precedence.
	prefs, err := app.LoadPreferences(ctx, handle, logger)
	if err != nil {
		return fmt.Errorf("load preferences: %w", err)
	}
	locked := addrPinned
	addr := listen.ResolveListenAddr(siteOptions.SiteAddr, locked, prefs.NetworkAccess, prefs.SavedAddress, prefs.SavedPort)
	// The server is HTTPS only: HTTP/2 needs TLS and the microphone of the voice dictation needs a secure context.
	// Only IWF_TLS=off, meant for tests and CI, serves plain HTTP.
	secure, err := secureListener(ctx, os.Getenv, cfg.DataDir, addr, listenOn)
	if err != nil {
		return err
	}
	bind := bindFunc(listenOn)
	var tlsPort uint16
	if secure != nil {
		addr, bind, tlsPort = secure.addr, secure.listen, secure.port
	} else {
		logger.Warn("TLS is switched off (IWF_TLS=off): the server speaks plain HTTP, which is only meant for tests")
	}
	info := listen.Info{
		Addr:          addr,
		LockedByEnv:   locked,
		TokenRequired: !addr.Addr().IsLoopback() && prefs.RequireToken,
		TLSPort:       tlsPort,
	}

	// The master certificate is created once and reused, so the fingerprint a node pinned stays valid across restarts.
	// Relay nodes are optional: an unreadable identity leaves them unreachable instead of stopping the whole server.
	relayIdentity, err := relayproto.LoadOrCreateIdentity(filepath.Join(cfg.DataDir, "relay"), relayMasterName, time.Now())
	if err != nil {
		logger.Warn("relay identity unavailable; relay nodes will be unreachable", "error", err)
		relayIdentity = relayproto.Identity{}
	}

	application, err := app.New(ctx, app.Deps{
		DB:            handle,
		Config:        cfg,
		Logger:        logger,
		StaticDir:     siteOptions.SiteRoot,
		Listen:        info,
		Preferences:   prefs,
		Restart:       restartHandle,
		Version:       program.Version,
		EngramURL:     strings.TrimSpace(os.Getenv(engramURLVar)),
		RelayIdentity: relayIdentity,
	})
	if err != nil {
		return fmt.Errorf("compose application: %w", err)
	}
	// The modules release what they hold once serving has ended. The release is registered only after the bind has
	// succeeded: a failed bind has started nothing, and a failed start releases inside bindThenStart.
	release := func() { shutdownApplication(ctx, logger, application) }
	listener, err := bindThenStart(ctx, addr.String(), bind, application.Start, release)
	if err != nil {
		return err
	}
	defer release()
	logAccess(ctx, logger, info, prefs)
	scheme := "http"
	if secure != nil {
		scheme = "https"
	}
	logger.Info("listening", "url", scheme+"://"+addr.String())
	if options.OpenBrowser {
		url := launch.BrowserURL(addr, secure != nil)
		if err := launch.OpenBrowser(ctx, url); err != nil {
			logger.Warn("open the URL manually in the browser", "url", url, "error", err)
		}
	}

	server := &http.Server{
		Handler:           application.Router(),
		ReadHeaderTimeout: readHeaderLimit,
	}
	return serveUntilStopped(ctx, logger, server, []net.Listener{listener}, restartHandle)
}

// bindFunc opens the listener of the server, startFunc starts the application.
type (
	bindFunc  func(ctx context.Context, addr string) (net.Listener, error)
	startFunc func(ctx context.Context) error
)

// listenOn opens the TCP listener of the server.
func listenOn(ctx context.Context, addr string) (net.Listener, error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("open listener: %w", err)
	}
	return listener, nil
}

// bindThenStart binds the address and then starts the application. The bind comes first, so a second instance on a
// taken address fails before it reconciles or sweeps the data the live instance owns: a failed bind starts nothing and
// has nothing to stop. A failed start closes the listener and calls stop, which releases what the application began;
// after a successful start the caller owns the release.
func bindThenStart(ctx context.Context, addr string, bind bindFunc, start startFunc, stop func()) (net.Listener, error) {
	listener, err := bind(ctx, addr)
	if err != nil {
		return nil, fmt.Errorf("bind %s: %w", addr, err)
	}
	if err := start(ctx); err != nil {
		_ = listener.Close()
		stop()
		return nil, fmt.Errorf("start application: %w", err)
	}
	return listener, nil
}

// shutdownApplication releases the modules within the application's shutdown budget. The signal context is already done when
// it runs, so the deadline starts from its values without its cancellation.
func shutdownApplication(ctx context.Context, logger *slog.Logger, application *app.App) {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), application.ShutdownBudget())
	defer cancel()
	if err := application.Shutdown(stopCtx); err != nil {
		logger.Warn("cannot release the modules on shutdown", "error", err)
	}
}

// siteOptionsFrom returns the site settings and whether the address was pinned: the command line
// wins, then the environment, then the packaged defaults.
func siteOptionsFrom(options launch.Options) (site.Options, bool, error) {
	value := options.Addr
	if value == "" {
		value, _ = listen.LookupSiteAddr()
	}
	pinned := value != ""
	if !pinned {
		value = defaultSiteAddr
	}
	addr, err := netip.ParseAddrPort(value)
	if err != nil {
		return site.Options{}, false, fmt.Errorf("invalid listen address (--addr or %s): %w", listen.SiteAddrVar, err)
	}
	root := defaultSiteRoot
	if options.SiteRoot != "" {
		root = options.SiteRoot
	}
	return site.WithPackagedDefaults(site.Options{SiteRoot: root, SiteAddr: addr}, options.SiteRoot != "", pinned), pinned, nil
}

// logAccess tells the operator how other devices reach the server, and warns when it is open
// without a token.
func logAccess(ctx context.Context, logger *slog.Logger, info listen.Info, prefs app.Preferences) {
	host := "<IP>"
	if ip, ok := listen.LocalNetworkIP(ctx); ok {
		host = ip.String()
	}
	link := app.AccessLink(host, info.Addr.Port(), prefs.Token)
	if info.TLSPort != 0 {
		link = app.SecureAccessLink(host, info.TLSPort, prefs.Token)
	}
	logger.Info("access token", "token", prefs.Token.Value(), "link", link)
	if info.TokenRequired {
		logger.Info("network access is protected by a token", "link", link)
		return
	}
	if !info.Addr.Addr().IsLoopback() {
		logger.Warn("the server is reachable from the network WITHOUT an access token")
	}
}

// serveUntilStopped serves until a signal, a restart request or a serve failure, then shuts down.
// Open event streams do not end on their own, so the shutdown has a deadline and then forces the close.
func serveUntilStopped(ctx context.Context, logger *slog.Logger, server *http.Server, listeners []net.Listener, restartHandle *restart.Handle) error {
	serveErr := make(chan error, len(listeners))
	for _, listener := range listeners {
		go func() { serveErr <- server.Serve(listener) }()
	}

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		logger.Info("shutdown requested")
	case <-restartHandle.Requested():
		logger.Info("restart requested from the interface")
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Warn("open connections after the shutdown deadline; forcing the shutdown", "timeout", shutdownTimeout, "error", err)
		_ = server.Close()
	}
	for range listeners {
		if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
	}
	return nil
}
