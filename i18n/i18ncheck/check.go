// Package i18ncheck provides reusable AST-based tests verifying that every
// literal translation call has a matching entry and consistent format verbs,
// and that UI code does not hardcode untranslated Chinese literals.
package i18ncheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Options configures static catalog verification.
type Options struct {
	// Dirs are root directories to scan for non-test .go files.
	Dirs []string
	// Translations is the English -> zh-CN translation map.
	Translations map[string]string
	// PackageName is the selector qualifier to recognize (default "i18n").
	PackageName string
	// MinKeys fails the test if fewer than MinKeys translation calls are found,
	// catching misconfigured Dirs or broken AST scanning.
	MinKeys int
	// SkipChineseDirs lists path segments skipped by CheckNoChineseInCode
	// (e.g. "internal/i18n", "internal/lyrics").
	SkipChineseDirs []string
	// ExtraKeys are keys consumed dynamically (e.g. via Ago()) that must exist
	// in Translations even if not called directly in scanned files.
	ExtraKeys []string
	// AllowMethodNames lists extra receiver method names (e.g. "t", "tc") whose
	// first string literal argument (and second for "tc") should be verified.
	AllowMethodNames []string
}

var (
	verbRe      = regexp.MustCompile(`%(\[\d+\])?[-+# 0-9.]*[a-zA-Z]`)
	verbIndexRe = regexp.MustCompile(`\[\d+\]`)
	hanRe       = regexp.MustCompile(`\p{Han}`)
)

// CheckCatalog verifies that every literal T/Tf/TC/N call in opts.Dirs exists
// in opts.Translations and preserves the exact multiset of fmt verbs.
func CheckCatalog(t *testing.T, opts Options) {
	t.Helper()
	pkgName := opts.PackageName
	if pkgName == "" {
		pkgName = "i18n"
	}
	seen := 0
	walkGoFiles(t, opts.Dirs, func(path string, f *ast.File, fset *token.FileSet) {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			key, hasArgs, ok := extractKey(call, pkgName, opts.AllowMethodNames)
			if !ok {
				return true
			}
			seen++
			zh, ok := opts.Translations[key]
			if !ok {
				t.Errorf("%s: missing zh-CN translation for %q", fset.Position(call.Pos()), key)
				return true
			}
			if hasArgs && !sameVerbs(key, zh) {
				t.Errorf("%s: translation for %q has mismatched format verbs: %q", fset.Position(call.Pos()), key, zh)
			}
			return true
		})
	})
	for _, key := range opts.ExtraKeys {
		zh, ok := opts.Translations[key]
		if !ok {
			t.Errorf("missing required zh-CN translation for %q", key)
			continue
		}
		if !sameVerbs(key, zh) {
			t.Errorf("translation for %q has mismatched format verbs: %q", key, zh)
		}
	}
	if opts.MinKeys > 0 && seen < opts.MinKeys {
		t.Errorf("found only %d translation calls (expected >= %d); check Dirs", seen, opts.MinKeys)
	}
}

// CheckNoChineseInCode verifies that non-test Go files under opts.Dirs contain
// no hardcoded Han characters in string literals outside SkipChineseDirs.
func CheckNoChineseInCode(t *testing.T, opts Options) {
	t.Helper()
	walkGoFiles(t, opts.Dirs, func(path string, f *ast.File, fset *token.FileSet) {
		norm := filepath.ToSlash(path)
		for _, skip := range opts.SkipChineseDirs {
			if skip != "" && strings.Contains(norm, filepath.ToSlash(skip)) {
				return
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING && hanRe.MatchString(lit.Value) {
				t.Errorf("%s: hardcoded Chinese string literal %s", fset.Position(lit.Pos()), lit.Value)
			}
			return true
		})
	})
}

func walkGoFiles(t *testing.T, dirs []string, visit func(path string, f *ast.File, fset *token.FileSet)) {
	t.Helper()
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			visit(path, f, fset)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func extractKey(call *ast.CallExpr, pkgName string, methodNames []string) (string, bool, bool) {
	var name string
	isContext := false
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		name = fn.Name
		isContext = name == "TC"
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == pkgName {
			name = fn.Sel.Name
			isContext = name == "TC"
		} else if slices.Contains(methodNames, fn.Sel.Name) {
			name = fn.Sel.Name
			isContext = strings.EqualFold(name, "tc")
		} else {
			return "", false, false
		}
	default:
		return "", false, false
	}
	allowed := name == "T" || name == "Tf" || name == "N" || name == "TC" || slices.Contains(methodNames, name)
	if !allowed || len(call.Args) == 0 {
		return "", false, false
	}
	text, ok := stringLiteral(call.Args[0])
	if !ok {
		return "", false, false
	}
	if !isContext {
		hasArgs := name == "Tf" || len(call.Args) > 1
		return text, hasArgs, true
	}
	if len(call.Args) < 2 {
		return "", false, false
	}
	ctx, ok := stringLiteral(call.Args[1])
	return text + "|" + ctx, len(call.Args) > 2, ok
}

func stringLiteral(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// sameVerbs compares format verbs while allowing argument reordering via %[2]s
// and ignoring escaped literal percent signs (%%).
func sameVerbs(src, dst string) bool {
	extract := func(s string) []string {
		cleaned := strings.ReplaceAll(s, "%%", "")
		raw := verbRe.FindAllString(cleaned, -1)
		out := make([]string, 0, len(raw))
		for _, v := range raw {
			out = append(out, verbIndexRe.ReplaceAllString(v, ""))
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(extract(src), extract(dst))
}
