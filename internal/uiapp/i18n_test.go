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
		ast.PreorderStack(f, nil, func(n ast.Node, stack []ast.Node) bool {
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
			// Matching translations can still produce %!(EXTRA ...) if a plain
			// label is formatted with a provider name (#10).
			parent, _ := stack[len(stack)-1].(*ast.CallExpr)
			if parent != nil && len(parent.Args) > 1 && parent.Args[0] == call {
				if sel, ok := parent.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && !verbs.MatchString(strings.ReplaceAll(zh, "%%", "")) {
					t.Errorf("%s: Sprintf passes arguments to plain text %q", fset.Position(lit.Pos()), zh)
				}
			}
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

func TestThisMacElsewhere(t *testing.T) {
	for mac, want := range map[string]string{
		"其他设备控制这台 Mac":           "其他设备控制这台电脑",
		"已关闭。这台 Mac 仍然可以去连别的电脑。": "已关闭。这台电脑仍然可以去连别的电脑。",
		"%s 连上了这台 Mac":           "%s 连上了这台电脑",
		"此 Mac":                  "这台电脑",
		"This Mac's public key":  "This computer's public key",
	} {
		if got := notMac.Replace(mac); got != want {
			t.Errorf("%q = %q, want %q", mac, got, want)
		}
	}
	// What the texts say of a Mac otherwise is about Macs, not this computer.
	var en map[string]string
	if err := json.Unmarshal(enCatalog, &en); err != nil {
		t.Fatal(err)
	}
	for zh, text := range en {
		if strings.Contains(notMac.Replace(zh), "这台 Mac") || strings.Contains(notMac.Replace(text), "this Mac") {
			t.Errorf("%q still says this Mac", zh)
		}
	}
}
