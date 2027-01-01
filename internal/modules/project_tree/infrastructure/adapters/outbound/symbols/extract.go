package symbols

import (
	"path/filepath"
	"regexp"
	"strings"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// symbolPattern finds one kind of declaration on a line. Group 1 of re is the name. The first pattern
// that matches a line wins. nested, when set, replaces kind for indented lines (methods in Python or
// Rust impl blocks). callLike marks a pattern that can also match a call or a control statement such as
// `if (x) {`; its names are checked against controlWords.
type symbolPattern struct {
	re       *regexp.Regexp
	kind     models.SymbolKind
	nested   models.SymbolKind
	callLike bool
}

// importHit is one import found by an importer: the target as written and its 1-based line.
type importHit struct {
	target string
	line   int
}

// languageRules are the declarations and the imports of one language.
type languageRules struct {
	symbols []symbolPattern
	imports func(lines []string) []importHit
}

// controlWords are the words a call-like pattern can take for a name, which are never declarations.
var controlWords = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true, "return": true, "else": true, "do": true,
	"try": true, "new": true, "throw": true, "assert": true, "super": true, "this": true, "await": true, "yield": true,
}

// Declarations are matched line by line with anchored expressions. They are approximate by design:
// the symbol index is the fallback when codegraph is not available.
var (
	goPatterns = []symbolPattern{
		{re: regexp.MustCompile(`^func\s+\([^)]*\)\s*([A-Za-z_]\w*)`), kind: models.KindMethod},
		{re: regexp.MustCompile(`^func\s+([A-Za-z_]\w*)`), kind: models.KindFunction},
		{re: regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+struct\b`), kind: models.KindStruct},
		{re: regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+interface\b`), kind: models.KindInterface},
		{re: regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\b`), kind: models.KindType},
	}
	templPatterns = append([]symbolPattern{
		{re: regexp.MustCompile(`^templ\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)`), kind: models.KindTemplate},
	}, goPatterns...)
	tsPatterns = []symbolPattern{
		{re: regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)`), kind: models.KindFunction},
		{re: regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?class\s+([A-Za-z_$][\w$]*)`), kind: models.KindClass},
		{re: regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?(?:\([^)]*\)\s*(?::[^=]+)?=>|[A-Za-z_$][\w$]*\s*=>|function\b)`), kind: models.KindFunction},
		{re: regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][\w$]*)`), kind: models.KindInterface},
		{re: regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?type\s+([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*=`), kind: models.KindType},
	}
	rustPatterns = []symbolPattern{
		{re: regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:async\s+)?(?:unsafe\s+)?(?:extern\s+"[^"]*"\s+)?fn\s+(\w+)`), kind: models.KindFunction, nested: models.KindMethod},
		{re: regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?struct\s+(\w+)`), kind: models.KindStruct},
		{re: regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?enum\s+(\w+)`), kind: models.KindEnum},
		{re: regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?trait\s+(\w+)`), kind: models.KindTrait},
		{re: regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?type\s+(\w+)`), kind: models.KindType},
		{re: regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*[;{]`), kind: models.KindModule},
	}
	pythonPatterns = []symbolPattern{
		{re: regexp.MustCompile(`^\s*(?:async\s+)?def\s+(\w+)`), kind: models.KindFunction, nested: models.KindMethod},
		{re: regexp.MustCompile(`^\s*class\s+(\w+)`), kind: models.KindClass},
	}
	javaModifiers = `(?:(?:public|protected|private|abstract|static|final|sealed|non-sealed|strictfp)\s+)*`
	javaPatterns  = []symbolPattern{
		{re: regexp.MustCompile(`^\s*` + javaModifiers + `(?:@interface|interface)\s+([A-Za-z_$][\w$]*)`), kind: models.KindInterface},
		{re: regexp.MustCompile(`^\s*` + javaModifiers + `enum\s+([A-Za-z_$][\w$]*)`), kind: models.KindEnum},
		{re: regexp.MustCompile(`^\s*` + javaModifiers + `record\s+([A-Za-z_$][\w$]*)\s*[(<]`), kind: models.KindRecord},
		{re: regexp.MustCompile(`^\s*` + javaModifiers + `class\s+([A-Za-z_$][\w$]*)`), kind: models.KindClass},
		// A method has a modifier, a result type and a name followed by its parameters, and sits inside a type.
		{re: regexp.MustCompile(`^\s+(?:@\w+(?:\([^)]*\))?\s+)*(?:(?:public|protected|private|static|final|abstract|synchronized|native|default|strictfp)\s+)+(?:<[^>]+>\s+)?[\w$.<>\[\],?\s]+?\s+([A-Za-z_$][\w$]*)\s*\(`), kind: models.KindMethod, callLike: true},
		// A constructor is named after its class: a name, its parameters and a body. It comes before the package-private
		// method, which would take its visibility for a result type.
		{re: regexp.MustCompile(`^\s+(?:(?:public|protected|private)\s+)?([A-Z][\w$]*)\s*\([^;]*\)\s*(?:throws\s[^{;]*)?\{\s*$`), kind: models.KindConstructor},
		// A package-private method has no modifier: a result type, a name, its parameters and a body.
		{re: regexp.MustCompile(`^\s+(?:@\w+\s+)*(?:<[^>]+>\s+)?[\w$.<>\[\],?]+\s+([A-Za-z_$][\w$]*)\s*\([^;]*\)\s*(?:throws\s[^{;]*)?\{\s*$`), kind: models.KindMethod, callLike: true},
	}
	dartPatterns = []symbolPattern{
		{re: regexp.MustCompile(`^\s*(?:(?:abstract|base|final|sealed|interface|mixin|macro)\s+)*class\s+([A-Za-z_$][\w$]*)`), kind: models.KindClass},
		{re: regexp.MustCompile(`^\s*mixin\s+(?:class\s+)?([A-Za-z_$][\w$]*)`), kind: models.KindMixin},
		{re: regexp.MustCompile(`^\s*enum\s+([A-Za-z_$][\w$]*)`), kind: models.KindEnum},
		{re: regexp.MustCompile(`^\s*extension(?:\s+type)?\s+([A-Za-z_$][\w$]*)`), kind: models.KindExtension},
		{re: regexp.MustCompile(`^\s*typedef\s+([A-Za-z_$][\w$]*)`), kind: models.KindType},
		// A function or method has a body or an arrow after its parameters; an indented one is a method.
		{re: regexp.MustCompile(`^\s*(?:(?:static|external|const|final|late|factory|get|set)\s+)*(?:[\w$<>?,.\[\]]+\s+)?([A-Za-z_$][\w$]*)\s*(?:<[^>()]*>)?\s*\([^;]*\)\s*(?:async\*?|async|sync\*)?\s*(?:\{|=>)`), kind: models.KindFunction, nested: models.KindMethod, callLike: true},
	}
)

var (
	goImportLine  = regexp.MustCompile(`^\s*(?:import\s+)?(?:[A-Za-z_.][\w.]*\s+)?"([^"]+)"`)
	goImportBlock = regexp.MustCompile(`^\s*import\s*\(`)
	goImportOne   = regexp.MustCompile(`^\s*import\s+(?:[A-Za-z_.][\w.]*\s+)?"([^"]+)"`)
	jsOpen        = regexp.MustCompile(`^\s*(?:import|export)\s*(?:type\s*)?[{*]`)
	rustOpen      = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?use\s`)
	dartOpen      = regexp.MustCompile(`^\s*(?:import|export|part)\s*$`)
	jsImportFrom  = regexp.MustCompile(`\b(?:import|export)\b[^'";]*?\bfrom\s*['"]([^'"]+)['"]`)
	jsImportBare  = regexp.MustCompile(`^\s*import\s*['"]([^'"]+)['"]`)
	jsRequire     = regexp.MustCompile(`\brequire\(\s*['"]([^'"]+)['"]\s*\)`)
	jsDynamic     = regexp.MustCompile(`\bimport\(\s*['"]([^'"]+)['"]\s*\)`)
	rustUse       = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+([^;]+);`)
	rustMod       = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*;`)
	pyImport      = regexp.MustCompile(`^\s*import\s+([^#]+)`)
	pyFrom        = regexp.MustCompile(`^\s*from\s+(\.*\s*[\w.]*)\s+import\b`)
	javaImport    = regexp.MustCompile(`^\s*import\s+(?:static\s+)?([\w.]+(?:\.\*)?)\s*;`)
	dartImport    = regexp.MustCompile(`^\s*(?:import|export|part)\s+['"]([^'"]+)['"]`)
)

// rulesByExtension maps a lower-case file extension to the rules that read it.
var rulesByExtension = map[string]languageRules{
	".go":    {symbols: goPatterns, imports: goImports},
	".templ": {symbols: templPatterns, imports: goImports},
	".js":    {symbols: tsPatterns, imports: jsImports},
	".jsx":   {symbols: tsPatterns, imports: jsImports},
	".mjs":   {symbols: tsPatterns, imports: jsImports},
	".cjs":   {symbols: tsPatterns, imports: jsImports},
	".ts":    {symbols: tsPatterns, imports: jsImports},
	".tsx":   {symbols: tsPatterns, imports: jsImports},
	".mts":   {symbols: tsPatterns, imports: jsImports},
	".cts":   {symbols: tsPatterns, imports: jsImports},
	".rs":    {symbols: rustPatterns, imports: rustImports},
	".py":    {symbols: pythonPatterns, imports: pythonImports},
	".pyi":   {symbols: pythonPatterns, imports: pythonImports},
	".java":  {symbols: javaPatterns, imports: javaImports},
	".dart":  {symbols: dartPatterns, imports: dartImports},
}

// rulesFor returns the rules of a supported file, by its extension (pure).
func rulesFor(relative string) (languageRules, bool) {
	rules, ok := rulesByExtension[strings.ToLower(filepath.Ext(relative))]
	return rules, ok
}

// firstWord is the first word of line, for the statements a call-like pattern must not take for a declaration (pure).
func firstWord(line string) string {
	if fields := strings.Fields(line); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

// isIndented reports whether line starts with a space or a tab (pure).
func isIndented(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// extractFacts returns the declarations and the imports of one file, by its extension. A file of an unsupported
// language has neither (pure).
func extractFacts(relative string, content []byte) ([]models.Symbol, []models.Import) {
	rules, ok := rulesFor(relative)
	if !ok {
		return nil, nil
	}
	lines := splitLines(content)
	var imports []models.Import
	if rules.imports != nil {
		for _, hit := range rules.imports(lines) {
			imported, err := models.NewImport(relative, hit.target, hit.line)
			if err == nil {
				imports = append(imports, imported)
			}
		}
	}
	return extractSymbols(relative, lines, rules.symbols), imports
}

// splitLines splits content into lines without their carriage returns (pure).
func splitLines(content []byte) []string {
	lines := strings.Split(string(content), "\n")
	for index, line := range lines {
		lines[index] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// extractSymbols finds the declarations of lines, one per matching line, with 1-based line numbers (pure).
func extractSymbols(relative string, lines []string, patterns []symbolPattern) []models.Symbol {
	var symbols []models.Symbol
	for index, line := range lines {
		for _, pattern := range patterns {
			match := pattern.re.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			if pattern.callLike && (controlWords[match[1]] || controlWords[firstWord(line)]) {
				break
			}
			kind := pattern.kind
			if pattern.nested != "" && isIndented(line) {
				kind = pattern.nested
			}
			if symbol, err := models.NewSymbol(match[1], kind, relative, index+1); err == nil {
				symbols = append(symbols, symbol)
			}
			break
		}
	}
	return symbols
}

// goImports reads the imports of Go and templ files: single imports and the entries of import blocks (pure).
func goImports(lines []string) []importHit {
	var hits []importHit
	inBlock := false
	for index, line := range lines {
		if inBlock {
			if strings.HasPrefix(strings.TrimSpace(line), ")") {
				inBlock = false
				continue
			}
			if match := goImportLine.FindStringSubmatch(line); match != nil {
				hits = append(hits, importHit{target: match[1], line: index + 1})
			}
			continue
		}
		if goImportBlock.MatchString(line) {
			inBlock = true
			continue
		}
		if match := goImportOne.FindStringSubmatch(line); match != nil {
			hits = append(hits, importHit{target: match[1], line: index + 1})
		}
	}
	return hits
}

// statement is one import-like statement: its text, with the lines it wraps over joined by spaces, and the line it starts at.
type statement struct {
	text string
	line int
}

// maxWrappedLines bounds how many lines one wrapped statement joins.
const maxWrappedLines int = 50

// statementsOf returns the lines as statements. A line that matches open and is not done yet joins the lines after it,
// until done reports its text complete, given the next line too, so a wrapped statement is read as one from the line it
// starts at (pure).
func statementsOf(lines []string, open *regexp.Regexp, done func(text string, next string) bool) []statement {
	out := make([]statement, 0, len(lines))
	for index := 0; index < len(lines); index++ {
		text, end := lines[index], index
		if open.MatchString(text) {
			for end+1 < len(lines) && end-index < maxWrappedLines {
				next := ""
				if end+1 < len(lines) {
					next = lines[end+1]
				}
				if done(text, next) {
					break
				}
				end++
				text += " " + strings.TrimSpace(lines[end])
			}
		}
		out = append(out, statement{text: text, line: index + 1})
		index = end
	}
	return out
}

// hasQuote reports whether text names a module, which is quoted (pure).
func hasQuote(text string) bool {
	return strings.ContainsAny(text, `'"`)
}

// fromLine starts the line that completes an export list with its module.
var fromLine = regexp.MustCompile(`^\s*from\b`)

// jsDone tells whether a JavaScript statement is complete: it names a module, ends with a semicolon, or closes its brace list
// with no `from` on the next line, such as `export { a }` or `export {}`, which names no module.
func jsDone(text string, next string) bool {
	if hasQuote(text) || strings.Contains(text, ";") {
		return true
	}
	return strings.Contains(text, "}") && !fromLine.MatchString(next)
}

// jsImports reads the module specifiers of JavaScript and TypeScript: import, export from, side-effect import,
// require and dynamic import, also when an import list wraps over lines (pure).
func jsImports(lines []string) []importHit {
	var hits []importHit
	for _, st := range statementsOf(lines, jsOpen, jsDone) {
		seen := map[string]bool{}
		for _, re := range []*regexp.Regexp{jsImportFrom, jsImportBare, jsRequire, jsDynamic} {
			for _, match := range re.FindAllStringSubmatch(st.text, -1) {
				if !seen[match[1]] {
					seen[match[1]] = true
					hits = append(hits, importHit{target: match[1], line: st.line})
				}
			}
		}
	}
	return hits
}

// rustImports reads the `use` paths, also those that wrap over lines, and the `mod name;` declarations of Rust (pure).
func rustImports(lines []string) []importHit {
	var hits []importHit
	for _, st := range statementsOf(lines, rustOpen, func(text string, _ string) bool { return strings.Contains(text, ";") }) {
		if match := rustUse.FindStringSubmatch(st.text); match != nil {
			hits = append(hits, importHit{target: strings.TrimSpace(match[1]), line: st.line})
		} else if match := rustMod.FindStringSubmatch(st.text); match != nil {
			hits = append(hits, importHit{target: match[1], line: st.line})
		}
	}
	return hits
}

// pythonImports reads `import a, b as c` and `from .x import y` lines, also the indented ones (pure).
func pythonImports(lines []string) []importHit {
	var hits []importHit
	for index, line := range lines {
		if match := pyFrom.FindStringSubmatch(line); match != nil {
			hits = append(hits, importHit{target: strings.ReplaceAll(match[1], " ", ""), line: index + 1})
			continue
		}
		match := pyImport.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		for _, part := range strings.Split(match[1], ",") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), " as ")
			if name = strings.TrimSpace(name); name != "" {
				hits = append(hits, importHit{target: name, line: index + 1})
			}
		}
	}
	return hits
}

// javaImports reads `import a.b.C;`, static imports and wildcard imports (pure).
func javaImports(lines []string) []importHit {
	var hits []importHit
	for index, line := range lines {
		if match := javaImport.FindStringSubmatch(line); match != nil {
			hits = append(hits, importHit{target: match[1], line: index + 1})
		}
	}
	return hits
}

// dartImports reads the import, export and part directives of Dart, also when the keyword stands on a line of its own (pure).
func dartImports(lines []string) []importHit {
	var hits []importHit
	for _, st := range statementsOf(lines, dartOpen, func(text string, _ string) bool { return hasQuote(text) }) {
		if match := dartImport.FindStringSubmatch(st.text); match != nil {
			hits = append(hits, importHit{target: match[1], line: st.line})
		}
	}
	return hits
}
