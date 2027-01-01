package symbols

import (
	"path/filepath"
	"regexp"
	"strings"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// symbolPattern finds one kind of declaration on a line. Group 1 of re is the name. The first pattern
// that matches a line wins. nested, when set, replaces kind for indented lines (methods in Python or
// Rust impl blocks).
type symbolPattern struct {
	re     *regexp.Regexp
	kind   models.SymbolKind
	nested models.SymbolKind
}

// Declarations are matched line by line with anchored expressions. They are approximate by design:
// the light index is the fallback when codegraph is not available.
var (
	goPatterns = []symbolPattern{
		{regexp.MustCompile(`^func\s+\([^)]*\)\s*([A-Za-z_]\w*)`), models.KindMethod, ""},
		{regexp.MustCompile(`^func\s+([A-Za-z_]\w*)`), models.KindFunction, ""},
		{regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+struct\b`), models.KindStruct, ""},
		{regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+interface\b`), models.KindInterface, ""},
		{regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\b`), models.KindType, ""},
	}
	templPatterns = append([]symbolPattern{
		{regexp.MustCompile(`^templ\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)`), models.KindTemplate, ""},
	}, goPatterns...)
	tsPatterns = []symbolPattern{
		{regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)`), models.KindFunction, ""},
		{regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?class\s+([A-Za-z_$][\w$]*)`), models.KindClass, ""},
		{regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?(?:\([^)]*\)\s*(?::[^=]+)?=>|[A-Za-z_$][\w$]*\s*=>|function\b)`), models.KindFunction, ""},
		{regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][\w$]*)`), models.KindInterface, ""},
		{regexp.MustCompile(`^\s*(?:export\s+)?(?:declare\s+)?type\s+([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*=`), models.KindType, ""},
	}
	rustPatterns = []symbolPattern{
		{regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:const\s+)?(?:async\s+)?(?:unsafe\s+)?(?:extern\s+"[^"]*"\s+)?fn\s+(\w+)`), models.KindFunction, models.KindMethod},
		{regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?struct\s+(\w+)`), models.KindStruct, ""},
		{regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?enum\s+(\w+)`), models.KindEnum, ""},
		{regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?trait\s+(\w+)`), models.KindTrait, ""},
		{regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?type\s+(\w+)`), models.KindType, ""},
		{regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*[;{]`), models.KindModule, ""},
	}
	pythonPatterns = []symbolPattern{
		{regexp.MustCompile(`^\s*(?:async\s+)?def\s+(\w+)`), models.KindFunction, models.KindMethod},
		{regexp.MustCompile(`^\s*class\s+(\w+)`), models.KindClass, ""},
	}
)

// rulesByExtension maps a lower-case file extension to the patterns that read it.
var rulesByExtension = map[string][]symbolPattern{
	".go":    goPatterns,
	".templ": templPatterns,
	".js":    tsPatterns,
	".jsx":   tsPatterns,
	".mjs":   tsPatterns,
	".cjs":   tsPatterns,
	".ts":    tsPatterns,
	".tsx":   tsPatterns,
	".mts":   tsPatterns,
	".cts":   tsPatterns,
	".rs":    rustPatterns,
	".py":    pythonPatterns,
	".pyi":   pythonPatterns,
}

// rulesFor returns the patterns of a supported file, by its extension (pure).
func rulesFor(relative string) ([]symbolPattern, bool) {
	rules, ok := rulesByExtension[strings.ToLower(filepath.Ext(relative))]
	return rules, ok
}

// isIndented reports whether line starts with a space or a tab (pure).
func isIndented(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// extractSymbols finds the declarations of content, one per matching line, with 1-based line numbers (pure).
func extractSymbols(relative string, content []byte, rules []symbolPattern) []models.Symbol {
	var symbols []models.Symbol
	for index, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSuffix(line, "\r")
		for _, rule := range rules {
			match := rule.re.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			kind := rule.kind
			if rule.nested != "" && isIndented(line) {
				kind = rule.nested
			}
			if symbol, err := models.NewSymbol(match[1], kind, relative, index+1); err == nil {
				symbols = append(symbols, symbol)
			}
			break
		}
	}
	return symbols
}
