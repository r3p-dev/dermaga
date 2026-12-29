package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const uiRoutes = "../../ui/src/routes"

// hrefPath renders a string expression as a path: literals as written, everything else as "x".
func hrefPath(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		s, _ := strconv.Unquote(v.Value)
		return s
	case *ast.BinaryExpr:
		return hrefPath(v.X) + hrefPath(v.Y)
	default:
		return "x"
	}
}

func uiRouteExists(dir string, segments []string) bool {
	if len(segments) == 0 {
		_, err := os.Stat(filepath.Join(dir, "+page.svelte"))
		return err == nil
	}
	if uiRouteExists(filepath.Join(dir, segments[0]), segments[1:]) {
		return true
	}
	params, _ := os.ReadDir(dir)
	for _, p := range params {
		if p.IsDir() && strings.HasPrefix(p.Name(), "[") && uiRouteExists(filepath.Join(dir, p.Name()), segments[1:]) {
			return true
		}
	}
	return false
}

func uiHrefExists(href string) bool {
	path, _, _ := strings.Cut(href, "?")
	return uiRouteExists(uiRoutes, strings.FieldsFunc(path, func(r rune) bool { return r == '/' }))
}

// Every link the server puts in a notification or a warning must open a page of the panel. Links are
// read from the source, so a new Href is checked without adding it here.
func TestEveryEmittedHrefIsAPanelRoute(t *testing.T) {
	for _, bad := range []string{"/apps/x/deployments/x", "/nope", "/databases"} {
		if uiHrefExists(bad) {
			t.Fatalf("negative control: %q must not match a route", bad)
		}
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		check := func(value ast.Expr) {
			href := hrefPath(value)
			if !strings.HasPrefix(href, "/") {
				return // passes on a link that is built, and checked, elsewhere
			}
			checked++
			if !uiHrefExists(href) {
				t.Errorf("%s: %q is not a page in ui/src/routes", fset.Position(value.Pos()), href)
			}
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.KeyValueExpr:
				if k, ok := v.Key.(*ast.Ident); ok && k.Name == "Href" {
					check(v.Value)
				}
			case *ast.AssignStmt:
				for i, lhs := range v.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name == "href" && i < len(v.Rhs) {
						check(v.Rhs[i])
					}
				}
			}
			return true
		})
	}
	if checked < 10 {
		t.Fatalf("only %d links found; the scan no longer sees them", checked)
	}
}
