package guard

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Seatbelt confines commands with sandbox-exec on macOS. Its profile denies everything by default, allows reads of the
// system directories, and allows reads and writes only under Root. The network is denied unless the command may use it.
// The profile is built by a pure function, so it can be checked on any platform.
type Seatbelt struct {
	bin string
}

// NewSeatbelt builds the sandbox for the sandbox-exec program at bin, which must be an absolute path.
func NewSeatbelt(bin string) (Seatbelt, error) {
	if !filepath.IsAbs(bin) {
		return Seatbelt{}, fmt.Errorf("%w: sandbox-exec path must be absolute", ErrInvalidConfig)
	}
	return Seatbelt{bin: bin}, nil
}

// Name implements Sandbox.
func (Seatbelt) Name() string {
	return "sandbox-exec"
}

// Wrap implements Sandbox.
func (s Seatbelt) Wrap(conf Confinement, argv []string) ([]string, error) {
	if err := conf.validate(); err != nil {
		return nil, err
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("%w: empty command", ErrInvalidRequest)
	}
	profile, err := seatbeltProfile(conf)
	if err != nil {
		return nil, err
	}
	return append([]string{s.bin, "-p", profile}, argv...), nil
}

// seatbeltProfile returns the sandbox-exec profile for conf. Root is written inside a quoted string, so a quote,
// a backslash or a control character in it would change the profile; such roots are refused.
func seatbeltProfile(conf Confinement) (string, error) {
	if err := conf.validate(); err != nil {
		return "", err
	}
	if err := profileSafe(conf.Root); err != nil {
		return "", err
	}
	for _, mount := range conf.Extra {
		if err := profileSafe(mount.Path); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	b.WriteString("(version 1)\n")
	b.WriteString("(deny default)\n")
	b.WriteString("(allow process-fork)\n")
	b.WriteString("(allow process-exec)\n")
	b.WriteString("(allow signal (target self))\n")
	b.WriteString("(allow sysctl-read)\n")
	b.WriteString("(allow mach-lookup)\n")
	b.WriteString("(allow file-read* (subpath \"/usr\") (subpath \"/bin\") (subpath \"/sbin\") (subpath \"/System\") " +
		"(subpath \"/Library\") (subpath \"/private/etc\") (subpath \"/private/var/db/dyld\") " +
		"(literal \"/\") (literal \"/dev/null\") (literal \"/dev/random\") (literal \"/dev/urandom\"))\n")
	b.WriteString("(allow file-read* file-write* (subpath \"" + conf.Root + "\"))\n")
	for _, mount := range conf.Extra {
		if mount.Write {
			b.WriteString("(allow file-read* file-write* (subpath \"" + mount.Path + "\"))\n")
		} else {
			b.WriteString("(allow file-read* (subpath \"" + mount.Path + "\"))\n")
		}
	}
	b.WriteString("(allow file-write-data (literal \"/dev/null\"))\n")
	if conf.AllowNetwork {
		b.WriteString("(allow network*)\n")
	}
	return b.String(), nil
}

// profileSafe refuses a path that cannot be written inside a quoted string of the profile: a quote, a backslash or a control
// character would change the profile.
func profileSafe(path string) error {
	if strings.IndexFunc(path, func(r rune) bool { return r < 0x20 || r == '"' || r == '\\' }) >= 0 {
		return fmt.Errorf("%w: sandbox path contains a quote, backslash or control character", ErrInvalidRoot)
	}
	return nil
}
