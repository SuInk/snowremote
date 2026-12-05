package uiapp

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every text said through tr has its English, with the same verbs.
func TestEnglishCatalogCoversTexts(t *testing.T) {
	var en map[string]string
	if err := json.Unmarshal(enCatalog, &en); err != nil {
		t.Fatal(err)
	}
	verbs := regexp.MustCompile(`%[-+# 0]*[0-9.]*[a-zA-Z%]`)
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "tr" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			zh, _ := strconv.Unquote(lit.Value)
			got, ok := en[zh]
			if !ok || got == "" {
				t.Errorf("%s: no English for %q", fset.Position(lit.Pos()), zh)
				return true
			}
			if !slices.Equal(verbs.FindAllString(zh, -1), verbs.FindAllString(got, -1)) {
				t.Errorf("%s: %q and %q say different verbs", fset.Position(lit.Pos()), zh, got)
			}
			return true
		})
	}
}

func TestTrSaysEnglish(t *testing.T) {
	english.Store(true)
	defer english.Store(false)
	if got := tr("设置"); got == "设置" {
		t.Errorf("tr(设置) = %q, want English", got)
	}
	if got := tr("没有这条文字"); got != "没有这条文字" {
		t.Errorf("unknown text = %q, want it unchanged", got)
	}
}
