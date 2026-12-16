// Command irelay is the relay node: a minimal executor that a master iworkflow drives over HTTP/2 with mutual TLS.
// It has no interface. Its configuration comes from flags, with environment fallbacks, and it prints the fingerprint
// the master must be given when it is added to the settings.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay"
)

// Exit codes: 2 for a configuration the operator must fix, 1 for a failure while running.
const (
	exitOK      int = 0
	exitRuntime int = 1
	exitUsage   int = 2
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run starts the node with the given arguments and returns the exit code. It returns when ctx is cancelled.
func run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	cfg, showVersion, err := parseConfig(args, os.Getenv)
	if err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitUsage
	}
	if showVersion {
		writeLine(stdout, fmt.Sprintf("irelay: relay protocol version %d", relayproto.ProtocolVersion))
		return exitOK
	}
	if err := cfg.Validate(); err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitUsage
	}
	identity, err := irelay.LoadIdentity(cfg.DataDir, cfg.Name, time.Now())
	if err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitRuntime
	}
	printStartup(stdout, cfg, identity)
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	if err := irelay.Serve(ctx, cfg, logger); err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitRuntime
	}
	return exitOK
}

// printStartup shows the block the operator copies into iworkflow. The identity is loaded again by Serve; it is the
// same file, so the fingerprint printed here is the one the node presents.
func printStartup(w io.Writer, cfg irelay.Config, identity relayproto.Identity) {
	rule := "============================================================"
	writeLine(w, rule)
	writeLine(w, fmt.Sprintf(" irelay %q is starting", cfg.Name))
	writeLine(w, fmt.Sprintf("   Listen:      %s", cfg.Listen))
	writeLine(w, fmt.Sprintf("   Fingerprint: %s", identity.Fingerprint))
	writeLine(w, "")
	writeLine(w, " Paste this fingerprint in iworkflow > Settings > Relay nodes.")
	writeLine(w, rule)
}

// writeLine writes one line of operator output. A failed write to the terminal has no recovery path, and the exit
// code already reports the outcome of the node, so the write error is dropped on purpose.
func writeLine(w io.Writer, line string) {
	_, _ = io.WriteString(w, line+"\n") //nolint:errcheck // terminal output has no recovery path; see the comment above
}

// parseConfig reads the flags. Each flag defaults to its environment variable, and the flags win when both are set.
// IRELAY_ROOTS is a path list; repeated --root flags replace it. The config is not validated here.
func parseConfig(args []string, env func(string) string) (irelay.Config, bool, error) {
	cfg, err := irelay.DefaultConfig()
	if err != nil {
		return irelay.Config{}, false, fmt.Errorf("default configuration: %w", err)
	}
	cfg.Listen = envOr(env, "IRELAY_LISTEN", cfg.Listen)
	cfg.DataDir = envOr(env, "IRELAY_DATA_DIR", cfg.DataDir)
	cfg.MasterFingerprint = envOr(env, "IRELAY_MASTER_FINGERPRINT", "")
	cfg.Name = envOr(env, "IRELAY_NAME", cfg.Name)
	if list := env("IRELAY_ROOTS"); list != "" {
		cfg.Roots = filepath.SplitList(list)
	}

	var showVersion bool
	var roots rootList
	flags := flag.NewFlagSet("irelay", flag.ContinueOnError)
	flags.StringVar(&cfg.Listen, "listen", cfg.Listen, "address to listen on, host:port (env IRELAY_LISTEN)")
	flags.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "folder for the node certificate (env IRELAY_DATA_DIR)")
	flags.StringVar(&cfg.MasterFingerprint, "master-fingerprint", cfg.MasterFingerprint, "fingerprint of the master certificate (env IRELAY_MASTER_FINGERPRINT)")
	flags.StringVar(&cfg.Name, "name", cfg.Name, "node name shown to the master (env IRELAY_NAME)")
	flags.Var(&roots, "root", "absolute folder the node may work inside; repeatable (env IRELAY_ROOTS is a path list)")
	flags.BoolVar(&showVersion, "version", false, "print the relay protocol version and exit")
	if err := flags.Parse(args); err != nil {
		return irelay.Config{}, false, fmt.Errorf("parse flags: %w", err)
	}
	if len(roots) > 0 {
		cfg.Roots = roots
	}
	return cfg, showVersion, nil
}

func envOr(env func(string) string, name string, fallback string) string {
	if value := env(name); value != "" {
		return value
	}
	return fallback
}

// rootList collects repeated --root flags.
type rootList []string

func (r *rootList) String() string {
	return strings.Join(*r, string(os.PathListSeparator))
}

func (r *rootList) Set(value string) error {
	*r = append(*r, value)
	return nil
}
