//go:build unix

package searxng

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pythonEntry is one entry of a test python archive; its content is used for regular files only.
type pythonEntry struct {
	name     string
	typeflag byte
	mode     int64
	content  string
	link     string
}

// pythonArchive packs entries into a gzipped tar, the way python-build-standalone does: one top folder named python.
func pythonArchive(t *testing.T, entries ...pythonEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	for _, entry := range entries {
		header := &tar.Header{Name: entry.name, Typeflag: entry.typeflag, Mode: entry.mode, Linkname: entry.link}
		if entry.typeflag == tar.TypeReg {
			header.Size = int64(len(entry.content))
		}
		require.NoError(t, writer.WriteHeader(header))
		if entry.typeflag == tar.TypeReg {
			_, err := writer.Write([]byte(entry.content))
			require.NoError(t, err)
		}
	}
	require.NoError(t, writer.Close())
	require.NoError(t, compressed.Close())
	return buffer.Bytes()
}

// servePortable serves an archive whose python/bin/python3 is a fake python in its own folder, and returns the release for
// it (reporting version), that folder, and the count of downloads. The fake is the one rig uses: it logs its calls there.
func servePortable(t *testing.T, reports string) (*pythonRelease, string, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	python := fakePython(t, dir, "true")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "version"), []byte(reports+"\n"), 0o600))
	script, err := os.ReadFile(python)
	require.NoError(t, err)
	content := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeReg, mode: 0o755, content: string(script)},
	)
	hits := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(content)
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(content)
	return &pythonRelease{
		version: reports, url: server.URL, checksum: hex.EncodeToString(sum[:]),
		maxArchive: maxPythonArchiveBytes, maxUnpacked: maxPythonUnpackedBytes,
	}, dir, hits
}

// portableCalls are the calls the fake portable python received, in its own folder.
func portableCalls(t *testing.T, dir string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, "calls"))
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(content)
}

// missingPython is a system python name that is not installed.
func missingPython(t *testing.T) []string {
	t.Helper()
	return []string{filepath.Join(t.TempDir(), "missing")}
}

func TestPortablePythonIsPinnedForEachSupportedPlatform(t *testing.T) {
	// The checksums are the release's own SHA256SUMS lines for cpython-3.13.18+20261215, install_only_stripped.
	cases := map[string]struct{ triple, checksum string }{
		"linux/amd64":   {"x86_64-unknown-linux-gnu", "ff74eb4cbfedf13968cb04545b4626bbcd1c05bf976f7dbaa625cb5143ef44b7"},
		"linux/arm64":   {"aarch64-unknown-linux-gnu", "6ba18019c976442543df14609e3c8d32943a85dff417900cea3fc9290a61748d"},
		"darwin/amd64":  {"x86_64-apple-darwin", "f42a1c210e73a27dcbecb5bafc0ef6733b5d9f2606c73fc714ecef3e3428cfc0"},
		"darwin/arm64":  {"aarch64-apple-darwin", "d48c41b0e03bb060c3a87e18b00e4b1947671fb0286fa6c9066e1637f40c82c8"},
		"windows/amd64": {"x86_64-pc-windows-msvc", "8eeb270d51cc9cd544cb6c314719f170b251859b61016ec7915494d016ef5932"},
	}
	for platform, want := range cases {
		goos, goarch, _ := strings.Cut(platform, "/")
		t.Run(platform, func(t *testing.T) {
			release := portablePython(goos, goarch)
			require.NotNil(t, release)
			assert.Equal(t, "https://github.com/astral-sh/python-build-standalone/releases/download/20261215/cpython-3.13.18%2B20261215-"+want.triple+"-install_only_stripped.tar.gz", release.url)
			assert.Equal(t, want.checksum, release.checksum)
			assert.Equal(t, "Python 3.13.18", release.version)
			assert.Equal(t, int64(maxPythonArchiveBytes), release.maxArchive)
			assert.Equal(t, int64(maxPythonUnpackedBytes), release.maxUnpacked)
		})
	}
	assert.Nil(t, portablePython("freebsd", "amd64"), "no release for this platform")
	assert.Nil(t, portablePython("linux", "386"), "no release for this platform")
}

// S1: a system python is the first option; the portable one is the fallback when no candidate is found.
func TestInstallFallsBackToThePortablePythonWithoutASystemOne(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	portable, dir, hits := servePortable(t, "Python 3.13.18")
	r.portable = portable

	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, int32(1), hits.Load(), "the portable Python is downloaded once")
	inst := r.install(t)
	assert.Equal(t, "Python 3.13.18", inst.version)
	assert.Equal(t, filepath.Join(inst.folder, "python", "bin", "python3"), inst.python)
	assert.Contains(t, portableCalls(t, dir), " venv ", "the venv is made by the portable Python")
	assert.Contains(t, portableCalls(t, dir), "pip install")
	assert.Zero(t, r.callCount(t, " venv "), "no system python ran")
}

// S1: the system python stays the first option: the portable one is not downloaded while it works.
func TestInstallPrefersTheSystemPythonOverThePortableOne(t *testing.T) {
	r := testEngine(t, "true", release)
	portable, _, hits := servePortable(t, "Python 3.13.18")
	r.portable = portable

	require.NoError(t, r.Install(context.Background()))

	assert.Zero(t, hits.Load(), "nothing is downloaded when a system python works")
	assert.Equal(t, "Python 3.99.0", r.install(t).version)
}

// S1: a system python that cannot make a venv falls back to the portable one.
func TestInstallFallsBackToThePortablePythonWhenTheSystemVenvFails(t *testing.T) {
	r := testEngine(t, "true", release)
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "fail-venv"), []byte("yes"), 0o600))
	portable, _, hits := servePortable(t, "Python 3.13.18")
	r.portable = portable

	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, int32(1), hits.Load())
	assert.Equal(t, "Python 3.13.18", r.install(t).version)
}

// S1: a system python too old for SearXNG is no candidate, so the portable one is used.
func TestInstallFallsBackToThePortablePythonWhenTheSystemOneIsTooOld(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.9.18")
	portable, _, hits := servePortable(t, "Python 3.13.18")
	r.portable = portable

	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, int32(1), hits.Load())
	assert.Equal(t, "Python 3.13.18", r.install(t).version)
}

// S1 scope: a system python that installs the requirements badly is a pip failure, not a venv one. It is reported as before
// and the portable Python is not downloaded.
func TestInstallDoesNotFallBackToThePortablePythonWhenPipFails(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setPipFails(t, true)
	portable, _, hits := servePortable(t, "Python 3.13.18")
	r.portable = portable

	require.ErrorContains(t, r.Install(context.Background()), "install the requirements")
	assert.Zero(t, hits.Load())
}

// S2: a checksum mismatch fails the install and leaves no usable installation.
func TestInstallRefusesAPortablePythonWithAnotherChecksum(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	portable, dir, _ := servePortable(t, "Python 3.13.18")
	portable.checksum = strings.Repeat("0", 64)
	r.portable = portable

	require.ErrorContains(t, r.Install(context.Background()), "checksum mismatch")

	installs, err := r.installs(context.Background())
	require.NoError(t, err)
	inst := installs[len(installs)-1]
	assert.False(t, inst.ready())
	assert.NoFileExists(t, inst.python)
	assert.NoDirExists(t, inst.folder, "the failed installation is removed")
	assert.NotContains(t, portableCalls(t, dir), " venv ")
}

// S2: the interpreter is run once after unpacking; one that reports another version is refused.
func TestInstallRefusesAPortablePythonThatReportsAnotherVersion(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	portable, _, _ := servePortable(t, "Python 3.13.17")
	portable.version = "Python 3.13.18"
	r.portable = portable

	require.ErrorContains(t, r.Install(context.Background()), "Python 3.13.17")
	assert.Zero(t, r.callCount(t, " venv "))
}

// S2: the download is bounded: an archive larger than its bound fails before it is unpacked.
func TestInstallRefusesAPortableArchiveOverItsBound(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	portable, _, hits := servePortable(t, "Python 3.13.18")
	portable.maxArchive = 16
	r.portable = portable

	require.ErrorContains(t, r.Install(context.Background()), "larger than")
	assert.Equal(t, int32(1), hits.Load())
	installs, err := r.installs(context.Background())
	require.NoError(t, err)
	assert.False(t, installs[len(installs)-1].ready())
}

// S2: the unpacked size is bounded too; the install is refused and leaves nothing ready.
func TestInstallRefusesAPortablePythonOverItsUnpackedBound(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	portable, _, _ := servePortable(t, "Python 3.13.18")
	portable.maxUnpacked = 8
	r.portable = portable

	require.ErrorContains(t, r.Install(context.Background()), "larger than")
	installs, err := r.installs(context.Background())
	require.NoError(t, err)
	assert.False(t, installs[len(installs)-1].ready())
}

// S3: the portable Python lives in its installation folder, which is named apart from a system one for the same version.
func TestPortableInstallIsNamedApartFromASystemOneWithTheSameVersion(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.13.18")
	portable, _, _ := servePortable(t, "Python 3.13.18")
	r.portable = portable

	installs, err := r.installs(context.Background())

	require.NoError(t, err)
	require.Len(t, installs, 2)
	assert.NotEqual(t, installs[0].folder, installs[1].folder)
	assert.Equal(t, "Python 3.13.18", installs[1].version)
	assert.NotNil(t, installs[1].portable)
}

// S3: an interrupted portable build is recovered by the next install, and its leftovers are removed with it.
func TestInstallRemovesAnInterruptedPortableBuild(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	// A build killed while its portable Python was being unpacked: a folder under our name with the python folder in it.
	interrupted := filepath.Join(r.root, "aaaaaaaaaaaa-bbbbbbbbbbbb")
	write(t, filepath.Join(interrupted, "python", "bin", "python3"), "partial")
	age(t, interrupted)
	portable, _, _ := servePortable(t, "Python 3.13.18")
	r.portable = portable

	require.NoError(t, r.Install(context.Background()))

	assert.NoDirExists(t, interrupted)
	assert.FileExists(t, filepath.Join(r.install(t).folder, markerFile))
}

// S4: without a system python and without a portable one for the platform, the error names what is needed.
func TestInstallWithoutPythonOnAPlatformWithoutAPortableOne(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	r.portable = nil

	err := r.Install(context.Background())

	require.ErrorContains(t, err, "Python 3.10 or newer with venv is needed")
	assert.ErrorContains(t, err, "no portable Python")
	assert.Zero(t, r.callCount(t, " venv "))
}

// S2: links are kept when they stay inside the folder, and the interpreter's file modes are kept.
func TestUnpackPythonKeepsLinksAndExecutableBits(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "python")
	archive := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/bin/python3.13", typeflag: tar.TypeReg, mode: 0o755, content: "interpreter"},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeSymlink, mode: 0o777, link: "python3.13"},
		pythonEntry{name: "python/share/terminfo/1/1178", typeflag: tar.TypeSymlink, mode: 0o777, link: "../a/adm1178"},
		pythonEntry{name: "python/lib/data.txt", typeflag: tar.TypeReg, mode: 0o644, content: "data"},
	)

	require.NoError(t, unpackPython(bytes.NewReader(archive), dest, maxPythonUnpackedBytes))

	link, err := os.Readlink(filepath.Join(dest, "bin", "python3"))
	require.NoError(t, err)
	assert.Equal(t, "python3.13", link)
	target, err := os.Readlink(filepath.Join(dest, "share", "terminfo", "1", "1178"))
	require.NoError(t, err)
	assert.Equal(t, "../a/adm1178", target, "a dangling link inside the folder is kept")
	info, err := os.Stat(filepath.Join(dest, "bin", "python3.13"))
	require.NoError(t, err)
	assert.NotZero(t, info.Mode().Perm()&0o100, "the interpreter stays executable")
	content, err := os.ReadFile(filepath.Join(dest, "lib", "data.txt"))
	require.NoError(t, err)
	assert.Equal(t, "data", string(content))
}

// S2: no entry may escape the destination. Each case is refused, and nothing is written outside the folder.
func TestUnpackPythonRefusesEntriesThatEscape(t *testing.T) {
	cases := map[string][]pythonEntry{
		"absolute link": {
			{name: "python/bin/python", typeflag: tar.TypeSymlink, mode: 0o777, link: "/etc/passwd"},
		},
		"link above the folder": {
			{name: "python/bin/up", typeflag: tar.TypeSymlink, mode: 0o777, link: "../../../escape"},
		},
		"link through a link to outside": {
			{name: "python/out", typeflag: tar.TypeSymlink, mode: 0o777, link: "../../outside"},
			{name: "python/out/file", typeflag: tar.TypeReg, mode: 0o644, content: "x"},
		},
		"climb after a name, links made first": {
			{name: "python/sub/up", typeflag: tar.TypeSymlink, mode: 0o777, link: ".."},
			{name: "python/esc", typeflag: tar.TypeSymlink, mode: 0o777, link: "sub/up/.."},
		},
		"climb after a name, escaping link made last": {
			{name: "python/esc", typeflag: tar.TypeSymlink, mode: 0o777, link: "sub/up/.."},
			{name: "python/sub/up", typeflag: tar.TypeSymlink, mode: 0o777, link: ".."},
		},
		"hard link": {
			{name: "python/bin/hard", typeflag: tar.TypeLink, mode: 0o644, link: "python/bin/python3.13"},
		},
		"device": {
			{name: "python/dev/null", typeflag: tar.TypeChar, mode: 0o644},
		},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			dest := filepath.Join(parent, "python")
			require.NoError(t, os.MkdirAll(filepath.Join(parent, "outside"), 0o700))
			archive := pythonArchive(t, append([]pythonEntry{{name: "python/", typeflag: tar.TypeDir, mode: 0o755}}, entries...)...)

			require.Error(t, unpackPython(bytes.NewReader(archive), dest, maxPythonUnpackedBytes))

			outside, err := os.ReadDir(filepath.Join(parent, "outside"))
			require.NoError(t, err)
			assert.Empty(t, outside, "nothing is written outside the folder")
			assert.NoFileExists(t, filepath.Join(parent, "escape"))
		})
	}
}

// S2: the bound is compared without adding, so a size that would wrap an int64 total is still refused. The first entry is
// within the bound; the second is far larger, and its body is never written.
func TestUnpackPythonRefusesASizeThatWouldOverflow(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "python")
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	require.NoError(t, writer.WriteHeader(&tar.Header{Name: "python/", Typeflag: tar.TypeDir, Mode: 0o755}))
	require.NoError(t, writer.WriteHeader(&tar.Header{Name: "python/small", Typeflag: tar.TypeReg, Mode: 0o644, Size: 10}))
	_, err := writer.Write(make([]byte, 10))
	require.NoError(t, err)
	require.NoError(t, writer.WriteHeader(&tar.Header{Name: "python/huge", Typeflag: tar.TypeReg, Mode: 0o644, Size: math.MaxInt64 - 5}))
	_ = writer.Close() // The missing body makes Close fail; the stream up to the huge header is what is read.
	require.NoError(t, compressed.Close())

	err = unpackPython(bytes.NewReader(buffer.Bytes()), dest, 16)

	require.ErrorContains(t, err, "larger than")
	assert.NoFileExists(t, filepath.Join(dest, "huge"))
}

// S4: a portable Python that cannot start here, as on musl where its glibc loader is missing, fails the install and says
// what is needed.
func TestInstallSaysWhatIsNeededWhenThePortablePythonDoesNotStart(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	content := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeReg, mode: 0o755, content: "#!/lib64/no-such-loader\n"},
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(content) }))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(content)
	r.portable = &pythonRelease{
		version: "Python 3.13.18", url: server.URL, checksum: hex.EncodeToString(sum[:]),
		maxArchive: maxPythonArchiveBytes, maxUnpacked: maxPythonUnpackedBytes,
	}

	err := r.Install(context.Background())

	require.ErrorContains(t, err, "Python 3.10 or newer with venv is needed")
	assert.Zero(t, r.callCount(t, " venv "))
}

// S2: an entry never replaces what an earlier entry made. A file over a link would be written through the link, so it is refused
// and the link's target is left as it was.
func TestUnpackPythonRefusesAFileOverAnEarlierEntry(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "python")
	archive := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/bin/python3.13", typeflag: tar.TypeReg, mode: 0o755, content: "interpreter"},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeSymlink, mode: 0o777, link: "python3.13"},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeReg, mode: 0o755, content: "replaced"},
	)

	require.Error(t, unpackPython(bytes.NewReader(archive), dest, maxPythonUnpackedBytes))

	content, err := os.ReadFile(filepath.Join(dest, "bin", "python3.13"))
	require.NoError(t, err)
	assert.Equal(t, "interpreter", string(content))
}

// S2: the unpacked size is bounded: an entry that would pass the bound is refused before any byte is written.
func TestUnpackPythonBoundsTheUnpackedSize(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "python")
	archive := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/big", typeflag: tar.TypeReg, mode: 0o644, content: "0123456789"},
	)

	err := unpackPython(bytes.NewReader(archive), dest, 4)

	require.ErrorContains(t, err, "larger than")
	assert.NoFileExists(t, filepath.Join(dest, "big"))
}

// PRESERVE: a system install keeps the folder name of the releases before the portable Python, so one made by an earlier build
// is still found as ready. The name is the pinned commit and a hash of the commit, checksum, lock and python version.
func TestSystemInstallKeepsItsFolderName(t *testing.T) {
	r := testEngine(t, "true", release)

	installs, err := r.installs(context.Background())

	require.NoError(t, err)
	require.Len(t, installs, 1, "no portable Python in this test: one system install")
	assert.Equal(t, filepath.Join(r.root, "34c191342322-1fa1cf2b5c4f"), installs[0].folder)
	assert.Nil(t, installs[0].portable)
}

// serveScript serves a portable Python archive whose interpreter is script, and returns its release and the count of downloads.
func serveScript(t *testing.T, script string) (*pythonRelease, *atomic.Int32) {
	t.Helper()
	content := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeReg, mode: 0o755, content: script},
	)
	hits := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(content)
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(content)
	return &pythonRelease{
		version: "Python 3.13.18", url: server.URL, checksum: hex.EncodeToString(sum[:]),
		maxArchive: maxPythonArchiveBytes, maxUnpacked: maxPythonUnpackedBytes,
	}, hits
}

const needPhrase = "Python 3.10 or newer with venv is needed"

// R4-001: a portable Python that cannot start on this machine is remembered under the root, so a later attempt (after a
// restart, with the same release) fails without downloading it again.
func TestPortableStartFailureIsNotDownloadedAgain(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	broken, hits := serveScript(t, "#!/lib64/no-such-loader\n")
	r.portable = broken
	ctx := context.Background()

	require.ErrorContains(t, r.Install(ctx), needPhrase)
	restarted := *r.Engine
	err := restarted.Install(ctx)

	require.ErrorContains(t, err, needPhrase)
	assert.ErrorContains(t, err, filepath.Join(r.root, portableFailedFile), "the marker is named so the user can delete it")
	assert.ErrorContains(t, err, "no such file or directory", "the original start error is kept")
	assert.Equal(t, int32(1), hits.Load(), "the broken release is not downloaded again")
}

// R3-001: a start that fails for a reason that may pass (here the interpreter is not executable, as with a permission or noexec
// mount) is not remembered: the next attempt downloads and tries again.
func TestPortableTransientStartFailureIsNotRemembered(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	content := pythonArchive(t,
		pythonEntry{name: "python/", typeflag: tar.TypeDir, mode: 0o755},
		pythonEntry{name: "python/bin/python3", typeflag: tar.TypeReg, mode: 0o644, content: "#!/bin/sh\necho 'Python 3.13.18'\n"},
	)
	hits := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(content)
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(content)
	r.portable = &pythonRelease{
		version: "Python 3.13.18", url: server.URL, checksum: hex.EncodeToString(sum[:]),
		maxArchive: maxPythonArchiveBytes, maxUnpacked: maxPythonUnpackedBytes,
	}

	require.ErrorContains(t, r.Install(context.Background()), needPhrase)
	require.ErrorContains(t, r.Install(context.Background()), needPhrase)

	assert.Equal(t, int32(2), hits.Load(), "the failed start is downloaded again")
	assert.NoFileExists(t, filepath.Join(r.root, portableFailedFile))
}

// R3-002: a portable Python that runs and exits non-zero is not remembered either: it ran, so the release is not known broken.
func TestPortableExitingNonZeroIsNotRemembered(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	broken, hits := serveScript(t, "#!/bin/sh\nexit 3\n")
	r.portable = broken

	require.ErrorContains(t, r.Install(context.Background()), needPhrase)
	require.ErrorContains(t, r.Install(context.Background()), needPhrase)

	assert.Equal(t, int32(2), hits.Load())
	assert.NoFileExists(t, filepath.Join(r.root, portableFailedFile))
}

// R4-001: the remembered failure belongs to one release. A release that changed (another checksum) is tried again.
func TestPortableStartFailureIsForgottenWhenTheReleaseChanges(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	broken, _ := serveScript(t, "#!/lib64/no-such-loader\n")
	r.portable = broken
	require.ErrorContains(t, r.Install(context.Background()), needPhrase)

	fixed, _, hits := servePortable(t, "Python 3.13.18")
	r.portable = fixed
	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, int32(1), hits.Load(), "the new release is downloaded")
	assert.Equal(t, "Python 3.13.18", r.install(t).version)
}

// R4-001: only a failure to start is remembered. A start that timed out says nothing about the release, so the next attempt
// downloads and tries again.
func TestPortableStartTimeoutIsNotRemembered(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	slow, hits := serveScript(t, "#!/bin/sh\nexec sleep 30\n")
	r.portable = slow

	for attempt := 1; attempt <= 2; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
		err := r.Install(ctx)
		cancel()
		require.Error(t, err)
		assert.Equal(t, int32(attempt), hits.Load(), "attempt %d downloads again", attempt)
	}
}

// R4-001: a system python installed after a remembered failure still works; the remembered release is not used.
func TestPortableStartFailureDoesNotBlockASystemPython(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	broken, hits := serveScript(t, "#!/lib64/no-such-loader\n")
	r.portable = broken
	require.ErrorContains(t, r.Install(context.Background()), needPhrase)

	r.pythons = []string{r.python}
	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, int32(1), hits.Load(), "nothing is downloaded once a system python works")
	assert.Equal(t, "Python 3.99.0", r.install(t).version)
}

// R4-002: when the portable fallback fails, the reason each system candidate was skipped stays in the error.
func TestInstallKeepsWhyASystemPythonWasSkipped(t *testing.T) {
	r := testEngine(t, "true", release)
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "fail-venv"), []byte("yes"), 0o600))
	r.pythons = []string{r.python, secondPython(t, "Python 3.9.18")}
	broken, _ := serveScript(t, "#!/lib64/no-such-loader\n")
	r.portable = broken

	err := r.Install(context.Background())

	require.ErrorContains(t, err, needPhrase)
	assert.ErrorContains(t, err, "create the virtual environment", "the system venv failure")
	assert.ErrorContains(t, err, "Python 3.9.18", "the candidate that is too old")
	assert.ErrorContains(t, err, "is too old")
}

// R4-001: a download that fails its checksum says nothing about the interpreter, so it is not remembered: the same release,
// served correctly, is downloaded and used.
func TestPortableChecksumFailureIsNotRemembered(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = missingPython(t)
	good, _, hits := servePortable(t, "Python 3.13.18")
	wrong := *good
	wrong.checksum = strings.Repeat("0", 64)
	r.portable = &wrong
	require.ErrorContains(t, r.Install(context.Background()), "checksum mismatch")

	r.portable = good
	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, int32(2), hits.Load(), "the failed download, then the corrected one")
	assert.NoFileExists(t, filepath.Join(r.root, portableFailedFile))
}
