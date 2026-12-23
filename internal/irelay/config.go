// Package irelay is the relay node: a minimal executor that a master iworkflow reaches over HTTP/2 with mutual TLS.
// The node holds no master state and has no interface. Its only inputs are the listen address, the folder for its
// identity, the master fingerprint it accepts and the roots it may work inside.
//
// The package imports internal/core only; it must never import internal/modules.
package irelay

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// DefaultListen is the port the node listens on unless configured otherwise.
	DefaultListen string = ":9443"

	defaultMaxBundleBytes int64 = 2 << 30
	// maxBundleBytesCeiling is the largest cap a node accepts. Above it the cap plus the frame, and the free-space factor
	// applied to a declared size, would overflow int64, so the size checks could accept any upload.
	maxBundleBytesCeiling  int64         = math.MaxInt64 / 4
	defaultUploadIdle      time.Duration = 30 * time.Second
	defaultIncomingTTL     time.Duration = time.Hour
	defaultGitTimeout      time.Duration = 2 * time.Minute
	defaultTransferTimeout time.Duration = 10 * time.Minute

	defaultDataDirName string = ".irelay"
	defaultName        string = "irelay"
	fingerprintHexLen  int    = 64
	maxPort            int    = 65535
)

// Limits bound what the node accepts and how long git may run. Every field must be positive.
type Limits struct {
	// MaxBundleBytes caps the bundle one upload may carry, counted while it streams.
	MaxBundleBytes int64
	// UploadIdle is the longest silence allowed on an upload before the node cuts it. A slow upload that keeps moving is
	// never cut, so the cap is on inactivity, not on the total time.
	UploadIdle time.Duration
	// IncomingTTL is the age after which an unfinished upload file is swept. An upload in progress keeps its file fresh.
	IncomingTTL time.Duration
	// GitTimeout bounds each git command that does not read a bundle.
	GitTimeout time.Duration
	// TransferTimeout bounds each git command that reads a bundle: bundle verification and the fetch that imports it.
	TransferTimeout time.Duration
}

// DefaultLimits returns the limits a node uses unless configured otherwise: a 2 GiB bundle cap, 30 s of upload silence,
// unfinished uploads swept after an hour, 2 min per git command and 10 min per bundle transfer command.
func DefaultLimits() Limits {
	return Limits{
		MaxBundleBytes:  defaultMaxBundleBytes,
		UploadIdle:      defaultUploadIdle,
		IncomingTTL:     defaultIncomingTTL,
		GitTimeout:      defaultGitTimeout,
		TransferTimeout: defaultTransferTimeout,
	}
}

// Validate reports the first limit that is not positive.
func (l Limits) Validate() error {
	switch {
	case l.MaxBundleBytes <= 0:
		return errors.New("max bundle bytes must be positive")
	case l.MaxBundleBytes > maxBundleBytesCeiling:
		return fmt.Errorf("max bundle bytes must be at most %d", maxBundleBytesCeiling)
	case l.UploadIdle <= 0:
		return errors.New("upload idle timeout must be positive")
	case l.IncomingTTL <= 0:
		return errors.New("incoming upload age must be positive")
	case l.GitTimeout <= 0:
		return errors.New("git timeout must be positive")
	case l.TransferTimeout <= 0:
		return errors.New("transfer timeout must be positive")
	}
	return nil
}

// Config is everything the node needs to start. Validate checks it and normalizes the fingerprint and the roots.
type Config struct {
	Listen            string
	DataDir           string
	Roots             []string
	MasterFingerprint string
	Name              string
	Limits            Limits
	// AgentBins are the operator's paths of agent programs (irelay --agent-bin name=path), keyed by the program name.
	AgentBins map[string]string
}

// DefaultConfig returns the configuration with every default filled in. Roots and the master fingerprint have no
// default: the operator must set them.
func DefaultConfig() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("find the home folder for the default data dir: %w", err)
	}
	name, err := os.Hostname()
	if err != nil {
		return Config{}, fmt.Errorf("read the host name for the default node name: %w", err)
	}
	if name == "" {
		name = defaultName
	}
	return Config{
		Listen:  DefaultListen,
		DataDir: filepath.Join(home, defaultDataDirName),
		Name:    name,
		Limits:  DefaultLimits(),
	}, nil
}

// Validate checks every field and stores the normalized form: the fingerprint in lowercase hex without separators,
// and each root as its symlink-free absolute path.
func (c *Config) Validate() error {
	if err := validateListen(c.Listen); err != nil {
		return err
	}
	fingerprint, err := normalizeFingerprint(c.MasterFingerprint)
	if err != nil {
		return err
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return errors.New("data dir is required")
	}
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("node name is required")
	}
	if _, err := NewPrograms(c.AgentBins); err != nil {
		return err
	}
	if err := c.Limits.Validate(); err != nil {
		return fmt.Errorf("invalid limits: %w", err)
	}
	roots, err := NewRoots(c.Roots)
	if err != nil {
		return err
	}
	c.MasterFingerprint = fingerprint
	c.Roots = roots.Dirs()
	return nil
}

func validateListen(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address %q must be host:port, for example %s: %w", addr, DefaultListen, err)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 0 || number > maxPort {
		return fmt.Errorf("listen address %q must be host:port with a port between 0 and %d", addr, maxPort)
	}
	return nil
}

// normalizeFingerprint accepts the fingerprint as the master or the operator copies it (any case, colons or spaces)
// and returns the 64 lowercase hex digits the pinning compares against.
func normalizeFingerprint(raw string) (string, error) {
	normalized := strings.ToLower(strings.Map(func(r rune) rune {
		if r == ':' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, raw))
	if normalized == "" {
		return "", errors.New("master fingerprint is required: paste the fingerprint irelay prints at start-up")
	}
	if len(normalized) != fingerprintHexLen {
		return "", fmt.Errorf("master fingerprint must be 64 hex digits (the SHA-256 of the master certificate), got %d", len(normalized))
	}
	if _, err := hex.DecodeString(normalized); err != nil {
		return "", fmt.Errorf("master fingerprint must be 64 hex digits (the SHA-256 of the master certificate): %w", err)
	}
	return normalized, nil
}
