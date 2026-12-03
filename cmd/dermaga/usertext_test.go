package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// requirementID matches the PRD and ARCHITECTURE requirement and decision IDs (SEC-3, DEP-10, DEC-44, …).
var requirementID = regexp.MustCompile(`\b(ADM|APP|AUD|DASH|DEC|DEP|DISK|DOC|GHA|HOST|INST|LAP|LOCK|LOG|MIG|NFR|REL|RUN|SEC|SETUP|SRV|TLS|UI|UPD|WIZ)-[0-9]+\b`)

// Owner rule: requirement IDs belong in comments and tests, never in text a person sees (HTTP errors, CLI
// output, logs, error messages). Every string literal in production Go code is such text, or can become it.
func TestNoRequirementIDsInUserVisibleText(t *testing.T) {
	for _, root := range []string{".", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if id := requirementID.FindString(lit.Value); id != "" {
						t.Errorf("%s: %s in %s", fset.Position(lit.Pos()), id, lit.Value)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
