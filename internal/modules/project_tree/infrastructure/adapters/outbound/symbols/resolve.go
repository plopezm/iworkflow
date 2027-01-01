package symbols

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// resolver finds the project files an import names. It holds the files git lists for the root, the ones the index covers, and
// answers only with those: an ignored file or a name that leaves the root is never a target. Every answer is checked once more
// against the disk, so a symbolic link that leaves the root is not followed.
//
// An import of an external dependency (a package outside the project, a standard library, a bare JavaScript package) names no
// file of the project, so it resolves to nothing.
type resolver struct {
	root     string
	realRoot string
	files    []string
	known    map[string]bool
}

// goModule matches the module line of a go.mod file.
var goModule = regexp.MustCompile(`(?m)^\s*module\s+"?([^"\s]+)"?`)

// dartPackage matches the name line of a pubspec.yaml file.
var dartPackage = regexp.MustCompile(`(?m)^name:\s*['"]?([A-Za-z0-9_]+)`)

// jsExtensions are the extensions a JavaScript or TypeScript specifier may omit, in the order they are tried.
var jsExtensions = []string{".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs"}

// jsSourceAlternatives maps a JavaScript extension to the TypeScript sources it may stand for: TypeScript code imports
// "./x.js" for "x.ts".
var jsSourceAlternatives = map[string][]string{
	".js":  {".ts", ".tsx"},
	".jsx": {".tsx"},
	".mjs": {".mts"},
	".cjs": {".cts"},
}

// newResolver lists the files of root, once for the resolutions that follow it.
func newResolver(ctx context.Context, root string) (*resolver, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve the project root: %w", err)
	}
	files, err := gitListedFiles(ctx, root)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(files))
	for _, file := range files {
		known[file] = true
	}
	return &resolver{root: root, realRoot: real, files: files, known: known}, nil
}

// resolve returns the project files the import target of file names, relative to the root and sorted. An external target
// returns none.
func (r *resolver) resolve(file string, target string) []string {
	var found []string
	switch models.LanguageOf(file) {
	case "go":
		found = r.goTargets(file, target)
	case "javascript":
		found = r.jsTargets(file, target)
	case "rust":
		found = r.rustTargets(file, target)
	case "python":
		found = r.pythonTargets(file, target)
	case "java":
		found = r.javaTargets(file, target)
	case "dart":
		found = r.dartTargets(file, target)
	}
	var out []string
	for _, candidate := range found {
		if _, _, ok := containedRegular(r.root, r.realRoot, candidate); ok {
			out = append(out, candidate)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// importResultOf turns the targets into locations, at line 1 of each file, and keeps at most models.MaxImportTargets of them.
func importResultOf(targets []string) models.ImportResult {
	slices.Sort(targets)
	targets = slices.Compact(targets)
	truncated := len(targets) > models.MaxImportTargets
	targets = targets[:min(len(targets), models.MaxImportTargets)]
	out := make([]models.Location, 0, len(targets))
	for _, target := range targets {
		location, err := models.NewLocation(target, 1)
		if err != nil {
			continue
		}
		out = append(out, location)
	}
	return models.ImportResult{Targets: out, Truncated: truncated}
}

// goTargets resolves a Go import path under the module of file: the package is every Go and templ file of its folder. A
// generated `_templ.go` file is left out when its `.templ` source is in the folder. A path of another module is external.
func (r *resolver) goTargets(file string, target string) []string {
	modDir, module, ok := r.goModuleOf(file)
	if !ok {
		return nil
	}
	var pkgDir string
	switch {
	case target == module:
		pkgDir = modDir
	case strings.HasPrefix(target, module+"/"):
		pkgDir = path.Join(modDir, strings.TrimPrefix(target, module+"/"))
	default:
		return nil
	}
	var out []string
	for _, candidate := range r.files {
		if path.Dir(candidate) != pkgDir {
			continue
		}
		base := path.Base(candidate)
		switch {
		case strings.HasSuffix(base, "_test.go"):
			continue
		case strings.HasSuffix(base, ".templ"):
			out = append(out, candidate)
		case strings.HasSuffix(base, "_templ.go") && r.known[strings.TrimSuffix(candidate, "_templ.go")+".templ"]:
			continue
		case strings.HasSuffix(base, ".go"):
			out = append(out, candidate)
		}
	}
	return out
}

// goModuleOf returns the folder and the module path of the nearest go.mod above file.
func (r *resolver) goModuleOf(file string) (string, string, bool) {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		candidate := path.Join(dir, "go.mod")
		if r.known[candidate] {
			content, ok := readIndexable(r.root, r.realRoot, candidate)
			if !ok {
				return "", "", false
			}
			match := goModule.FindSubmatch(content)
			if match == nil {
				return "", "", false
			}
			return dir, string(match[1]), true
		}
		if dir == "." {
			return "", "", false
		}
	}
}

// jsTargets resolves a relative module specifier: the file it names, with or without its extension, or the index file of
// the folder it names. A bare specifier is a package and resolves to nothing.
func (r *resolver) jsTargets(file string, target string) []string {
	if !strings.HasPrefix(target, "./") && !strings.HasPrefix(target, "../") && target != "." && target != ".." {
		return nil
	}
	base := path.Join(path.Dir(file), target)
	if base == ".." || strings.HasPrefix(base, "../") {
		return nil
	}
	var candidates []string
	if alternatives, ok := jsSourceAlternatives[path.Ext(base)]; ok {
		stem := strings.TrimSuffix(base, path.Ext(base))
		candidates = append(candidates, base)
		for _, alternative := range alternatives {
			candidates = append(candidates, stem+alternative)
		}
	} else {
		candidates = append(candidates, base)
		for _, extension := range jsExtensions {
			candidates = append(candidates, base+extension)
		}
		for _, extension := range jsExtensions {
			candidates = append(candidates, path.Join(base, "index"+extension))
		}
	}
	for _, candidate := range candidates {
		if r.known[candidate] {
			return []string{candidate}
		}
	}
	return nil
}

// rustTargets resolves a `mod` declaration or a `use` path. A path starts at the crate (`crate::`), at the module of the file
// (`self::`), or at its parent (`super::`); a bare path is tried from the module first, then from the crate. Each prefix of
// the path names a module file, `name.rs` or `name/mod.rs`, and the longest one that exists wins. A path into the crate
// root that names no module resolves to the root file.
func (r *resolver) rustTargets(file string, target string) []string {
	spec := strings.TrimSpace(target)
	if before, _, found := strings.Cut(spec, "{"); found {
		spec = before
	}
	if before, _, found := strings.Cut(spec, " as "); found {
		spec = before
	}
	spec = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(spec), "*"), "::")
	if spec == "" {
		return nil
	}
	segments := strings.Split(spec, "::")
	switch segments[0] {
	case "std", "core", "alloc":
		return nil
	}
	module := rustModuleDir(file)
	crate := r.rustCrateSrc(file)
	var bases []string
	crateRoot := false
	switch segments[0] {
	case "crate":
		bases = []string{crate}
		segments = segments[1:]
		crateRoot = true
	case "self":
		bases = []string{module}
		segments = segments[1:]
	case "super":
		base := module
		for len(segments) > 0 && segments[0] == "super" {
			base = path.Dir(base)
			segments = segments[1:]
		}
		bases = []string{base}
	default:
		bases = []string{module, crate}
	}
	for _, base := range bases {
		for k := len(segments); k >= 1; k-- {
			stem := path.Join(base, path.Join(segments[:k]...))
			for _, candidate := range []string{stem + ".rs", path.Join(stem, "mod.rs")} {
				if r.known[candidate] {
					return []string{candidate}
				}
			}
		}
	}
	if crateRoot {
		for _, root := range []string{"lib.rs", "main.rs"} {
			if candidate := path.Join(crate, root); r.known[candidate] {
				return []string{candidate}
			}
		}
	}
	return nil
}

// rustModuleDir is the folder whose files are the submodules of file: the folder of a crate root or of a `mod.rs`, or a folder
// named after the file (pure).
func rustModuleDir(file string) string {
	base := path.Base(file)
	switch base {
	case "mod.rs", "lib.rs", "main.rs":
		return path.Dir(file)
	}
	return path.Join(path.Dir(file), strings.TrimSuffix(base, ".rs"))
}

// rustCrateSrc is the source folder of the crate file belongs to: the folder of the nearest Cargo.toml above it, plus `src`.
func (r *resolver) rustCrateSrc(file string) string {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if r.known[path.Join(dir, "Cargo.toml")] {
			return path.Join(dir, "src")
		}
		if dir == "." {
			return "src"
		}
	}
}

// pythonTargets resolves a dotted module. A relative one (`.x`, `..x`) starts at the package of file and goes up one folder
// per dot after the first; an absolute one starts at the root or at its `src` folder. The module is `name.py`, `name.pyi` or
// `name/__init__.py`. A bare dot names the package of file.
func (r *resolver) pythonTargets(file string, target string) []string {
	dots := len(target) - len(strings.TrimLeft(target, "."))
	rest := target[dots:]
	var bases []string
	if dots > 0 {
		base := path.Dir(file)
		for i := 1; i < dots; i++ {
			base = path.Dir(base)
		}
		bases = []string{base}
	} else {
		bases = []string{".", "src"}
	}
	for _, base := range bases {
		if rest == "" {
			if candidate := path.Join(base, "__init__.py"); r.known[candidate] {
				return []string{candidate}
			}
			continue
		}
		stem := path.Join(base, strings.ReplaceAll(rest, ".", "/"))
		for _, candidate := range []string{stem + ".py", stem + ".pyi", path.Join(stem, "__init__.py")} {
			if r.known[candidate] {
				return []string{candidate}
			}
		}
	}
	return nil
}

// javaTargets resolves a class or a member, or a wildcard package, against the source roots of the project. The longest
// prefix of the name that is a file wins, so a static member resolves to its class. A class in a source root above the
// importing file is preferred over one in another root.
func (r *resolver) javaTargets(file string, target string) []string {
	segments := strings.Split(target, ".")
	if segments[len(segments)-1] == "*" {
		pkg := strings.Join(segments[:len(segments)-1], "/")
		var matches []string
		for _, candidate := range r.files {
			dir := path.Dir(candidate)
			if path.Ext(candidate) == ".java" && (dir == pkg || strings.HasSuffix(dir, "/"+pkg)) {
				matches = append(matches, candidate)
			}
		}
		return preferSourceRoot(file, matches, func(match string) string {
			return strings.TrimSuffix(path.Dir(match), pkg)
		})
	}
	for k := len(segments); k >= 1; k-- {
		suffix := strings.Join(segments[:k], "/") + ".java"
		var matches []string
		for _, candidate := range r.files {
			if candidate == suffix || strings.HasSuffix(candidate, "/"+suffix) {
				matches = append(matches, candidate)
			}
		}
		if len(matches) > 0 {
			return preferSourceRoot(file, matches, func(match string) string {
				return strings.TrimSuffix(match, suffix)
			})
		}
	}
	return nil
}

// preferSourceRoot keeps the matches whose source root (prefix) holds file, and every match when none does. A prefix of ""
// is a root of the project itself, which holds every file (pure).
func preferSourceRoot(file string, matches []string, prefixOf func(string) string) []string {
	var near []string
	for _, match := range matches {
		if prefix := prefixOf(match); prefix == "" || strings.HasPrefix(file, prefix) {
			near = append(near, match)
		}
	}
	if len(near) > 0 {
		return near
	}
	return matches
}

// dartTargets resolves a relative Dart file, and a `package:` import of the package of file from its `lib` folder. Any other
// package and the `dart:` libraries are external.
func (r *resolver) dartTargets(file string, target string) []string {
	switch {
	case strings.HasPrefix(target, "dart:"):
		return nil
	case strings.HasPrefix(target, "package:"):
		name, sub, found := strings.Cut(strings.TrimPrefix(target, "package:"), "/")
		if !found {
			return nil
		}
		pkgDir, pkgName, ok := r.dartPackageOf(file)
		if !ok || name != pkgName {
			return nil
		}
		if candidate := path.Join(pkgDir, "lib", sub); r.known[candidate] {
			return []string{candidate}
		}
		return nil
	default:
		candidate := path.Join(path.Dir(file), target)
		if candidate == ".." || strings.HasPrefix(candidate, "../") || !r.known[candidate] {
			return nil
		}
		return []string{candidate}
	}
}

// dartPackageOf returns the folder and the name of the nearest pubspec.yaml above file.
func (r *resolver) dartPackageOf(file string) (string, string, bool) {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		candidate := path.Join(dir, "pubspec.yaml")
		if r.known[candidate] {
			content, ok := readIndexable(r.root, r.realRoot, candidate)
			if !ok {
				return "", "", false
			}
			match := dartPackage.FindSubmatch(content)
			if match == nil {
				return "", "", false
			}
			return dir, string(match[1]), true
		}
		if dir == "." {
			return "", "", false
		}
	}
}
