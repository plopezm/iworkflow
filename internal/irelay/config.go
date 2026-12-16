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
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

const (
	// DefaultListen is the port the node listens on unless configured otherwise.
	DefaultListen string = ":9443"

	defaultDataDirName string = ".irelay"
	defaultName        string = "irelay"
	fingerprintHexLen  int    = 64
	maxPort            int    = 65535
)

// Config is everything the node needs to start. Validate checks it and normalizes the fingerprint and the roots.
type Config struct {
	Listen            string
	DataDir           string
	Roots             []string
	MasterFingerprint string
	Name              string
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
