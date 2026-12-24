package irelay

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hex64 string = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// validFingerprint is the 64 hex digits of hex64 written the way an operator copies them: colon separated.
var validFingerprint string = hex64[:2] + ":" + hex64[2:]

func validConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		Listen:            "127.0.0.1:9443",
		DataDir:           t.TempDir(),
		Roots:             []string{t.TempDir()},
		MasterFingerprint: validFingerprint,
		Name:              "node-1",
		Limits:            DefaultLimits(),
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg, err := DefaultConfig()
	require.NoError(t, err)

	home, err := os.UserHomeDir()
	require.NoError(t, err)
	assert.Equal(t, ":9443", cfg.Listen)
	assert.Equal(t, filepath.Join(home, ".irelay"), cfg.DataDir)
	assert.NotEmpty(t, cfg.Name)
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "valid", mutate: func(*Config) {}},
		{name: "wildcard host", mutate: func(c *Config) { c.Listen = ":9443" }},
		{name: "port zero for ephemeral", mutate: func(c *Config) { c.Listen = "127.0.0.1:0" }},
		{name: "listen without port", mutate: func(c *Config) { c.Listen = "127.0.0.1" }, wantErr: "host:port"},
		{name: "listen with non numeric port", mutate: func(c *Config) { c.Listen = "127.0.0.1:http" }, wantErr: "host:port"},
		{name: "listen with port out of range", mutate: func(c *Config) { c.Listen = ":70000" }, wantErr: "host:port"},
		{name: "listen empty", mutate: func(c *Config) { c.Listen = "" }, wantErr: "host:port"},
		{name: "fingerprint missing", mutate: func(c *Config) { c.MasterFingerprint = "" }, wantErr: "master fingerprint"},
		{name: "fingerprint too short", mutate: func(c *Config) { c.MasterFingerprint = "abcd" }, wantErr: "64 hex"},
		{name: "fingerprint not hex", mutate: func(c *Config) { c.MasterFingerprint = strings.Repeat("z", 64) }, wantErr: "64 hex"},
		{name: "data dir empty", mutate: func(c *Config) { c.DataDir = "" }, wantErr: "data dir"},
		{name: "name empty", mutate: func(c *Config) { c.Name = "" }, wantErr: "name"},
		{name: "no roots", mutate: func(c *Config) { c.Roots = nil }, wantErr: "root"},
		{name: "root missing", mutate: func(c *Config) { c.Roots = []string{filepath.Join(t.TempDir(), "nope")} }, wantErr: "root"},
		{name: "root relative", mutate: func(c *Config) { c.Roots = []string{"relative/dir"} }, wantErr: "absolute"},
		{name: "bundle cap that overflows the size arithmetic", mutate: func(c *Config) { c.Limits.MaxBundleBytes = math.MaxInt64 }, wantErr: "max bundle bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig(t)
			tt.mutate(&cfg)

			err := cfg.Validate()

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestConfigValidateNormalizesFingerprint(t *testing.T) {
	cfg := validConfig(t)
	cfg.MasterFingerprint = " AB:cd " + strings.Repeat("0", 58) + "EF"

	require.NoError(t, cfg.Validate())

	assert.Len(t, cfg.MasterFingerprint, 64)
	assert.Equal(t, strings.ToLower(cfg.MasterFingerprint), cfg.MasterFingerprint)
	assert.NotContains(t, cfg.MasterFingerprint, ":")
	assert.NotContains(t, cfg.MasterFingerprint, " ")
}

func TestConfigValidateResolvesRootsToRealDirectories(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cfg := validConfig(t)
	cfg.Roots = []string{link}

	require.NoError(t, cfg.Validate())

	resolved, err := filepath.EvalSymlinks(real)
	require.NoError(t, err)
	assert.Equal(t, []string{resolved}, cfg.Roots)
}

func TestConfigValidateRejectsRootThatIsAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.txt")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	cfg := validConfig(t)
	cfg.Roots = []string{file}

	err := cfg.Validate()

	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a directory")
}
