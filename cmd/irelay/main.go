// Command irelay is the relay node: a minimal executor that a master iworkflow drives over HTTP/2 with mutual TLS.
// It has no interface. Its configuration comes from flags, with environment fallbacks, and it prints the fingerprint
// the master must be given when it is added to the settings.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/irelay"
)

// Exit codes: 2 for a configuration the operator must fix, 1 for a failure while running.
const (
	exitOK      int = 0
	exitRuntime int = 1
	exitUsage   int = 2
)

func main() {
	// The hook command of the agents runs this binary with the side-channel subcommand, so it answers before any node
	// configuration is read: a hook must not start a server.
	if len(os.Args) > 1 && os.Args[1] == sidechannel.Command {
		os.Exit(runSideChannel(os.Stdin, os.Args[2:], os.Stderr))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run starts the node with the given arguments and returns the exit code. It returns when ctx is cancelled.
func run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	cfg, showVersion, err := parseConfig(args, os.Getenv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		// The flag set has already printed the usage to stderr; asking for help is not a failure.
		return exitOK
	}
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
	warnUnusableAgentBins(stderr, cfg.AgentBins)
	roots, err := irelay.NewRoots(cfg.Roots)
	if err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitUsage
	}
	identity, err := irelay.LoadIdentity(cfg.DataDir, cfg.Name, time.Now())
	if err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitRuntime
	}
	// The port is bound before anything is printed, so the block shows the address the node really serves on. A port
	// that cannot be bound fails here with no block printed.
	ln, err := irelay.Listen(ctx, cfg.Listen)
	if err != nil {
		writeLine(stderr, "irelay: "+err.Error())
		return exitRuntime
	}
	printStartup(stdout, cfg, ln.Addr().String(), identity)
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	// The node answers its symbol and navigation routes from one index, which lives as long as the node.
	index := newNodeSymbolIndex(cfg.DataDir) //nolint:contextcheck // the index outlives every request: its loop is owned by the searcher, and the process ends with the node
	// The hub is the one the node's producers publish into and the master's event stream reads from.
	hub := irelay.NewEventHub(logger)
	if err := irelay.ServeListener(ctx, ln, identity, cfg.MasterFingerprint, roots, cfg.Limits, hub, logger, irelay.WithAgentBins(cfg.AgentBins), irelay.WithSymbolIndex(index), irelay.WithNavigator(index)); err != nil { //nolint:contextcheck // the node's symbol index outlives every request: its loop is owned by the searcher, and the process ends with the node
		writeLine(stderr, "irelay: "+err.Error())
		return exitRuntime
	}
	return exitOK
}

// warnUnusableAgentBins names, before the node starts, each agent program override whose file cannot run. The node still
// starts: the program then answers as missing on the capability route and a launch of it is refused, but the operator sees
// the cause here instead of finding it at the first refusal.
func warnUnusableAgentBins(w io.Writer, bins map[string]string) {
	programs, err := irelay.NewPrograms(bins)
	if err != nil {
		return
	}
	for _, name := range programs.Unusable() {
		writeLine(w, fmt.Sprintf("irelay: warning: the agent program %s is set to %s, which is missing or not an executable file; launches of %s are refused on this node", name, bins[name], name))
	}
}

// printStartup shows the block the operator copies into iworkflow. It runs once the port is bound: listen is the address
// the node serves on, and the identity is the one the node presents.
func printStartup(w io.Writer, cfg irelay.Config, listen string, identity relayproto.Identity) {
	rule := "============================================================"
	writeLine(w, rule)
	writeLine(w, fmt.Sprintf(" irelay %q is starting", cfg.Name))
	writeLine(w, fmt.Sprintf("   Listen:      %s", listen))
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
// IRELAY_ROOTS is a path list; repeated --root flags replace it. The config is not validated here. The flag errors and
// the usage go to output; a help request returns an error that wraps flag.ErrHelp.
func parseConfig(args []string, env func(string) string, output io.Writer) (irelay.Config, bool, error) {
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
	bins := agentBinList{}
	if err := bins.setList(env("IRELAY_AGENT_BIN")); err != nil {
		return irelay.Config{}, false, fmt.Errorf("IRELAY_AGENT_BIN: %w", err)
	}
	if value := env("IRELAY_MAX_BUNDLE_BYTES"); value != "" {
		bytes, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return irelay.Config{}, false, fmt.Errorf("IRELAY_MAX_BUNDLE_BYTES must be a number of bytes: %w", err)
		}
		cfg.Limits.MaxBundleBytes = bytes
	}
	if value := env("IRELAY_GIT_TIMEOUT"); value != "" {
		limit, err := time.ParseDuration(value)
		if err != nil {
			return irelay.Config{}, false, fmt.Errorf("IRELAY_GIT_TIMEOUT must be a duration such as 2m: %w", err)
		}
		cfg.Limits.GitTimeout = limit
	}
	if value := env("IRELAY_TRANSFER_TIMEOUT"); value != "" {
		limit, err := time.ParseDuration(value)
		if err != nil {
			return irelay.Config{}, false, fmt.Errorf("IRELAY_TRANSFER_TIMEOUT must be a duration such as 10m: %w", err)
		}
		cfg.Limits.TransferTimeout = limit
	}

	var showVersion bool
	var roots rootList
	flags := flag.NewFlagSet("irelay", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&cfg.Listen, "listen", cfg.Listen, "address to listen on, host:port (env IRELAY_LISTEN)")
	flags.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "folder for the node certificate (env IRELAY_DATA_DIR)")
	flags.StringVar(&cfg.MasterFingerprint, "master-fingerprint", cfg.MasterFingerprint, "fingerprint of the master certificate (env IRELAY_MASTER_FINGERPRINT)")
	flags.StringVar(&cfg.Name, "name", cfg.Name, "node name shown to the master (env IRELAY_NAME)")
	flags.Var(&roots, "root", "absolute folder the node may work inside; repeatable (env IRELAY_ROOTS is a path list)")
	flags.Int64Var(&cfg.Limits.MaxBundleBytes, "max-bundle-bytes", cfg.Limits.MaxBundleBytes, "largest git bundle one upload may carry, in bytes (env IRELAY_MAX_BUNDLE_BYTES)")
	flags.DurationVar(&cfg.Limits.GitTimeout, "git-timeout", cfg.Limits.GitTimeout, "time limit of one git command (env IRELAY_GIT_TIMEOUT)")
	flags.DurationVar(&cfg.Limits.TransferTimeout, "transfer-timeout", cfg.Limits.TransferTimeout, "time limit of one git command that reads a bundle (env IRELAY_TRANSFER_TIMEOUT)")
	flags.Var(bins, "agent-bin", "the file an agent program runs, as name=path; repeatable, a flag replaces the env entry of its name (env IRELAY_AGENT_BIN is name=path,name=path)")
	flags.BoolVar(&showVersion, "version", false, "print the relay protocol version and exit")
	if err := flags.Parse(args); err != nil {
		return irelay.Config{}, false, fmt.Errorf("parse flags: %w", err)
	}
	if len(roots) > 0 {
		cfg.Roots = roots
	}
	cfg.AgentBins = bins
	return cfg, showVersion, nil
}

// agentBinList is the set of agent program overrides, keyed by program name. It is the value of the repeated --agent-bin
// flag and of IRELAY_AGENT_BIN: a later entry of the same name replaces an earlier one, so a flag wins over the environment.
type agentBinList map[string]string

func (a agentBinList) String() string { return "" }

// Set reads one name=path entry from a --agent-bin flag.
func (a agentBinList) Set(value string) error {
	name, path, err := splitAgentBin(value)
	if err != nil {
		return err
	}
	a[name] = path
	return nil
}

// setList reads the comma-separated name=path entries of IRELAY_AGENT_BIN. An empty list sets nothing.
func (a agentBinList) setList(list string) error {
	for _, entry := range strings.Split(list, ",") {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		if err := a.Set(entry); err != nil {
			return err
		}
	}
	return nil
}

// splitAgentBin splits one name=path entry. The name and the path are both required; the path may hold '=' after the first.
func splitAgentBin(entry string) (string, string, error) {
	name, path, found := strings.Cut(strings.TrimSpace(entry), "=")
	if !found || name == "" || path == "" {
		return "", "", fmt.Errorf("an agent program entry must be name=path, got %q", entry)
	}
	if strings.IndexFunc(name, unicode.IsSpace) >= 0 {
		return "", "", fmt.Errorf("an agent program name must not hold a space: %q", entry)
	}
	return name, path, nil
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

// runSideChannel is the hook command of the agents on this node: `irelay side-channel claude --events <file>` reads the
// hook input from stdin and appends the events it translates to the events file, the same translation the master's side
// channel makes. The target must be claude, the only program whose hooks the node translates.
func runSideChannel(stdin io.Reader, args []string, stderr io.Writer) int {
	if len(args) > 0 && args[0] == sidechannel.CodexTarget {
		return runCodexSideChannel(stdin, args[1:], stderr)
	}
	if len(args) == 0 || args[0] != sidechannel.ClaudeTarget {
		writeLine(stderr, "irelay side-channel: the target must be "+sidechannel.ClaudeTarget)
		return exitUsage
	}
	flags := flag.NewFlagSet(sidechannel.Command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	events := flags.String(strings.TrimPrefix(sidechannel.EventsFlag, "--"), "", "the events file to append to")
	if err := flags.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if len(flags.Args()) != 0 || *events == "" {
		writeLine(stderr, "irelay side-channel: usage: irelay side-channel claude --events <file>")
		return exitUsage
	}
	if err := sidechannel.RunHook(stdin, *events); err != nil {
		writeLine(stderr, "irelay side-channel: "+err.Error())
		return exitRuntime
	}
	return exitOK
}

// runCodexSideChannel is the hook command of a codex launch on this node: `irelay side-channel codex --event <name>`. The
// events file is the one the node gives the launch in the environment (sidechannel.PiEventsEnv); without it the hook does
// nothing, as in a codex session outside iworkflow.
func runCodexSideChannel(stdin io.Reader, args []string, stderr io.Writer) int {
	if len(args) != 2 || args[0] != sidechannel.CodexEventFlag || args[1] == "" {
		writeLine(stderr, "irelay side-channel: usage: irelay side-channel codex --event <name>")
		return exitUsage
	}
	if err := sidechannel.RunCodexHook(stdin, args[1], os.Getenv(sidechannel.PiEventsEnv)); err != nil {
		writeLine(stderr, "irelay side-channel: "+err.Error())
		return exitRuntime
	}
	return exitOK
}
