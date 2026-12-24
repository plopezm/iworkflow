package guard

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// bwrapLayout is what parseBwrap finds in a bwrap command line.
type bwrapLayout struct {
	flags    []string
	tmpfs    []string
	writable [][2]string
	readonly [][2]string
	setenv   map[string]string
	command  []string
	chdir    string
}

// parseBwrap splits a bwrap argv into its flags, binds and environment, and the command after "--". It knows the arity of
// every flag bwrapArgv emits and fails the test on an unknown one, so a new flag cannot slip past these checks.
func parseBwrap(t *testing.T, args []string) bwrapLayout {
	t.Helper()
	layout := bwrapLayout{setenv: map[string]string{}}
	arity1 := map[string]bool{"--proc": true, "--dev": true, "--chdir": true, "--cap-drop": true}
	require.NotEmpty(t, args, "bwrap argv is empty")
	require.Equal(t, "/usr/bin/bwrap", args[0], "the program comes first")
	for i := 1; i < len(args); {
		arg := args[i]
		switch {
		case arg == "--":
			layout.command = slices.Clone(args[i+1:])
			return layout
		case arg == "--bind" || arg == "--bind-try" || arg == "--dev-bind" || arg == "--dev-bind-try":
			require.Less(t, i+2, len(args), "bind flag without arguments")
			layout.writable = append(layout.writable, [2]string{args[i+1], args[i+2]})
			i += 3
		case arg == "--ro-bind" || arg == "--ro-bind-try":
			require.Less(t, i+2, len(args), "bind flag without arguments")
			layout.readonly = append(layout.readonly, [2]string{args[i+1], args[i+2]})
			i += 3
		case arg == "--setenv":
			require.Less(t, i+2, len(args), "setenv without arguments")
			layout.setenv[args[i+1]] = args[i+2]
			i += 3
		case arg == "--tmpfs":
			require.Less(t, i+1, len(args), "tmpfs without its path")
			layout.tmpfs = append(layout.tmpfs, args[i+1])
			i += 2
		case arg == "--unshare-all" || arg == "--share-net" || arg == "--die-with-parent" || arg == "--new-session" || arg == "--clearenv":
			layout.flags = append(layout.flags, arg)
			i++
		case arity1[arg]:
			require.Less(t, i+1, len(args), "flag without its argument")
			layout.flags = append(layout.flags, arg)
			if arg == "--chdir" {
				layout.chdir = args[i+1]
			}
			i += 2
		default:
			t.Fatalf("unexpected bwrap token %q: update parseBwrap and the policy checks", arg)
		}
	}
	t.Fatal("bwrap argv has no -- separator")
	return layout
}

const testRoot string = "/srv/bots/bot1"

func TestBwrapArgvDeniesNetworkUnlessAllowed(t *testing.T) {
	denied := parseBwrap(t, bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, []string{"/bin/true"}))
	require.Contains(t, denied.flags, "--unshare-all", "the network namespace must be unshared")
	require.NotContains(t, denied.flags, "--share-net")

	allowed := parseBwrap(t, bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot, AllowNetwork: true}, []string{"/bin/true"}))
	require.Contains(t, allowed.flags, "--share-net")
}

func TestBwrapArgvOnlyTheRootIsWritable(t *testing.T) {
	layout := parseBwrap(t, bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, []string{"/bin/true"}))
	require.Equal(t, [][2]string{{testRoot, SandboxRoot}}, layout.writable, "the root must be the only writable bind, mounted at the fixed path")

	sources := make([]string, 0, len(layout.readonly))
	for _, bind := range layout.readonly {
		require.Equal(t, bind[0], bind[1], "read-only binds keep their own path")
		sources = append(sources, bind[0])
	}
	require.ElementsMatch(t, []string{"/usr", "/bin", "/lib", "/lib64", "/etc"}, sources)
	require.Equal(t, []string{"/tmp"}, layout.tmpfs, "scratch space is a private tmpfs, not the host's /tmp")
	require.Equal(t, SandboxRoot, layout.setenv["HOME"])
}

func TestBwrapArgvPassesNoHostEnvironment(t *testing.T) {
	layout := parseBwrap(t, bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, []string{"/bin/true"}))
	require.Contains(t, layout.flags, "--clearenv")
	require.Equal(t, map[string]string{"PATH": safePath, "HOME": SandboxRoot, "LANG": "C"}, layout.setenv,
		"only the scrubbed variables may be set; nothing is passed from the host")
}

func TestBwrapArgvHardeningFlagsArePresent(t *testing.T) {
	layout := parseBwrap(t, bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, []string{"/bin/true"}))
	require.Subset(t, layout.flags, []string{"--unshare-all", "--die-with-parent", "--new-session", "--clearenv", "--cap-drop"})
	require.Contains(t, layout.flags, "--proc")
	require.Contains(t, layout.flags, "--dev")
	require.Contains(t, layout.flags, "--chdir")
}

func TestBwrapArgvEndsWithTheCommandAfterSeparator(t *testing.T) {
	inner := []string{"/bin/sh", "-c", "echo --bind /"}
	layout := parseBwrap(t, bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, inner))
	require.Equal(t, inner, layout.command, "the command must follow -- untouched, so its own dashes are not bwrap flags")
}

func TestBubblewrapWrapRefusesUnsafeRoots(t *testing.T) {
	sb, err := NewBubblewrap("/usr/bin/bwrap")
	require.NoError(t, err)
	for _, root := range []string{"", "relative/dir", "/", "/srv/../etc", "/srv/bot\x00"} {
		_, err := sb.Wrap(Confinement{Root: root}, []string{"/bin/true"})
		require.Error(t, err, "root %q must be refused", root)
	}
	_, err = NewBubblewrap("bwrap")
	require.Error(t, err, "the bwrap path must be absolute")
}

func TestSeatbeltProfileWritesOnlyUnderRoot(t *testing.T) {
	denied, err := seatbeltProfile(Confinement{Root: testRoot})
	require.NoError(t, err)
	require.Contains(t, denied, "(deny default)")
	require.Contains(t, denied, `(allow file-read* file-write* (subpath "`+testRoot+`"))`)
	require.Equal(t, 1, strings.Count(denied, "file-write*"), "only the root may be written")
	require.NotContains(t, denied, "network")

	allowed, err := seatbeltProfile(Confinement{Root: testRoot, AllowNetwork: true})
	require.NoError(t, err)
	require.Contains(t, allowed, "(allow network*)")
}

func TestSeatbeltProfileRefusesRootsThatWouldBreakQuoting(t *testing.T) {
	for _, root := range []string{`/srv/bot"1`, `/srv/bot\1`, "/srv/bot\n1", "/"} {
		_, err := seatbeltProfile(Confinement{Root: root})
		require.Error(t, err, "root %q must be refused", root)
	}
}

func TestSeatbeltWrapBuildsSandboxExecCommand(t *testing.T) {
	sb, err := NewSeatbelt("/usr/bin/sandbox-exec")
	require.NoError(t, err)
	argv, err := sb.Wrap(Confinement{Root: testRoot}, []string{"/bin/sh", "-c", "true"})
	require.NoError(t, err)
	require.Equal(t, "/usr/bin/sandbox-exec", argv[0])
	require.Equal(t, "-p", argv[1])
	require.Equal(t, []string{"/bin/sh", "-c", "true"}, argv[3:])
}

func TestBwrapArgvShowsTheHostRootOnlyAsTheBindSource(t *testing.T) {
	args := bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, []string{"/bin/true"})
	layout := parseBwrap(t, args)

	require.Equal(t, SandboxRoot, layout.chdir, "the command starts in the fixed path")
	occurrences := 0
	for _, arg := range args {
		if strings.Contains(arg, testRoot) {
			occurrences++
		}
	}
	require.Equal(t, 1, occurrences, "the host path of the root appears once, as the source of the bind")
}

func TestRemapRootRewritesOnlyArgumentsThatStartAtTheRoot(t *testing.T) {
	in := []string{
		testRoot + "/skills/run.sh",
		testRoot,
		testRoot + "-old/x",
		"--out=" + testRoot + "/o",
		"/usr/bin/env",
		"plain",
	}

	got := remapRoot(in, testRoot, SandboxRoot)

	require.Equal(t, []string{
		SandboxRoot + "/skills/run.sh",
		SandboxRoot,
		testRoot + "-old/x",
		"--out=" + testRoot + "/o",
		"/usr/bin/env",
		"plain",
	}, got)
	require.Equal(t, testRoot+"/skills/run.sh", in[0], "the input slice is not changed")
}

func TestBwrapArgvRunsAScriptAddressedByItsHostPathAtTheFixedPath(t *testing.T) {
	args := bwrapArgv("/usr/bin/bwrap", Confinement{Root: testRoot}, []string{testRoot + "/skills/run.sh", "x"})

	require.Equal(t, []string{SandboxRoot + "/skills/run.sh", "x"}, parseBwrap(t, args).command)
}
