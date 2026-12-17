package lint_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// auditGateOSAllowed is the exact allow list for the os package in the audit's
// shell gate, ci/auditgate: os.Exit, os.Stdin and os.Stderr, the three names it
// reads, writes and exits with (issue #1049, ADR 0040's shell-gate amendment).
// The gate runs unsandboxed, sharing the environment it reads and the files it
// could touch with Claude Code, so every other os name, a new Go function
// included, is refused by an AST check rather than only by forbidigo's deny
// list of known calls (the second layer, audit-gate-env).
var auditGateOSAllowed = []string{"Exit", "Stdin", "Stderr"}

// auditGateOSAllowListText renders auditGateOSAllowed for a finding's message.
func auditGateOSAllowListText() string {
	names := make([]string, len(auditGateOSAllowed))
	for i, name := range auditGateOSAllowed {
		names[i] = "os." + name
	}

	return strings.Join(names, ", ")
}

// auditGateOSProblems returns what is wrong with the uses of package os in src,
// the content of the Go file at rel, one line each: a selector on the imported
// package os whose name is not in auditGateOSAllowed, resolved through every
// import name the file gives the package, so an aliased import
// (import xos "os") is held to the same list; a dot import, which hides every os
// name behind a bare one, so the allow list cannot be checked reliably; and a
// blank import, refused because the gate imports os only to name Exit, Stdin and
// Stderr. It walks every selector in the file, not only a call, so an os name
// stored in a variable (var getwd = os.Getwd) is caught too. A file that imports
// no package os passes, whatever a variable named os holds; a file that imports
// another package as os passes as well, since the import path is what decides.
func auditGateOSProblems(rel string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}

	names, positions := importedNames(f, "os")
	if len(names) == 0 {
		return nil, nil
	}

	var problems []string
	named := make([]string, 0, len(names))
	dotted := false
	for i, name := range names {
		switch name {
		case ".":
			dotted = true
			problems = append(problems, fmt.Sprintf(
				"%s:%d: import . \"os\" (dot import) hides every os name behind a bare one, so the audit-gate os allow list (%s) cannot be checked reliably; issue #1049, ADR 0040",
				rel, fset.Position(positions[i]).Line, auditGateOSAllowListText()))
		case "_":
			problems = append(problems, fmt.Sprintf(
				"%s:%d: import _ \"os\" (blank import) is refused, because the audit-gate os allow list (%s) names the only os use the gate makes; issue #1049, ADR 0040",
				rel, fset.Position(positions[i]).Line, auditGateOSAllowListText()))
		default:
			named = append(named, name)
		}
	}
	if dotted {
		return problems, nil
	}

	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || slices.Contains(auditGateOSAllowed, sel.Sel.Name) {
			return true
		}
		pkg, ok := anyName(sel.X, named)
		if !ok {
			return true
		}

		problems = append(problems, fmt.Sprintf(
			"%s:%d: %s.%s is not in the audit-gate os allow list (%s); issue #1049, ADR 0040",
			rel, fset.Position(sel.Pos()).Line, pkg, sel.Sel.Name, auditGateOSAllowListText()))

		return true
	})

	return problems, nil
}

// TestAuditGateUsesOnlyAllowedOSNames checks every non-test Go file of
// ci/auditgate for a use of package os outside the allow list os.Exit,
// os.Stdin, os.Stderr (auditGateOSProblems). The gate's code complies today;
// the allow list is what holds when a later release of Go adds an os function
// that forbidigo's audit-gate-env group does not name.
func TestAuditGateUsesOnlyAllowedOSNames(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)
	files := 0
	refused, err := walkGoFiles(root, skipDir, func(rel string, src []byte) error {
		if !strings.HasPrefix(rel, "ci/auditgate/") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		files++
		problems, err := auditGateOSProblems(rel, src)
		if err != nil {
			return err
		}
		for _, p := range problems {
			t.Error(p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	for _, p := range refused {
		t.Error(p)
	}
	if files == 0 {
		t.Fatal("no non-test Go file found under ci/auditgate")
	}
}

// TestAuditGateOSProblems pins auditGateOSProblems, the seam of
// TestAuditGateUsesOnlyAllowedOSNames, on fixtures: the real tree uses only the
// three allowed names, so the fixtures are what prove the check refuses every
// other os identifier and resolves os by its import path, through an alias too.
func TestAuditGateOSProblems(t *testing.T) {
	t.Parallel()

	const rel = "ci/auditgate/probe.go"
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "the three allowed names",
			src: `package main

import "os"

func main() { os.Exit(run(os.Stdin, os.Stderr)) }
`,
		},
		{
			name: "Setenv is refused",
			src: `package main

import "os"

func main() { _ = os.Setenv("A", "b") }
`,
			want: []string{
				rel + `:5: os.Setenv is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "Getwd is refused",
			src: `package main

import "os"

func main() { _, _ = os.Getwd() }
`,
			want: []string{
				rel + `:5: os.Getwd is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "Pipe is refused",
			src: `package main

import "os"

func main() { _, _ = os.Pipe() }
`,
			want: []string{
				rel + `:5: os.Pipe is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an aliased import is held to the same list",
			src: `package main

import xos "os"

func main() {
	_ = xos.Exit(0)
	_ = xos.Setenv("A", "b")
}
`,
			want: []string{
				rel + `:7: xos.Setenv is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a dot import is refused",
			src: `package main

import . "os"

func main() { _ = Exit(0) }
`,
			want: []string{
				rel + `:3: import . "os" (dot import) hides every os name behind a bare one, so the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) cannot be checked reliably; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a blank import is refused",
			src: `package main

import _ "os"
`,
			want: []string{
				rel + `:3: import _ "os" (blank import) is refused, because the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) names the only os use the gate makes; issue #1049, ADR 0040`,
			},
		},
		{
			name: "os reached through a package-level variable",
			src: `package main

import "os"

var getwd = os.Getwd
`,
			want: []string{
				rel + `:5: os.Getwd is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a variable named os without importing os",
			src: `package main

func main() {
	os := struct{ Getwd int }{}
	_ = os.Getwd
}
`,
		},
		{
			name: "another package imported as os",
			src: `package main

import os "example.com/other"

var _ = os.Getwd
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := auditGateOSProblems(rel, []byte(tt.src))
			if err != nil {
				t.Fatalf("auditGateOSProblems(): %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("auditGateOSProblems() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
