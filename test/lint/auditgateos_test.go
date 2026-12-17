package lint_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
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
// name behind a bare one, so the allow list cannot be checked reliably; a
// blank import, refused because the gate imports os only to name Exit, Stdin and
// Stderr; and a body-less function declaration, which assembly, cgo or a linked
// object can implement past the allow list. It walks every selector in the
// file, not only a call, so an os name stored in a variable (var getwd =
// os.Getwd) is caught too. The three allowed names are allowed only where the
// gate uses them: os.Exit as the function of a call, never as a value, and
// os.Stdin and os.Stderr as a direct argument of a call, never selected on,
// stored, returned, type-asserted or addressed, so a method on an allowed value
// or a local copy of it cannot escape the list. A file that imports no package
// os passes, whatever a variable named os holds; a file that imports another
// package as os passes as well, since the import path is what decides. The
// import path literal is decoded as the compiler reads it, so a raw-string or
// escaped import of os is held to the list too. It resolves a selector by that
// import path alone and does not resolve scopes, so a file that imports os and
// also declares a parameter, receiver or local named os has that name's
// selectors reported as os: a deliberate over-approximation, safe because this
// gate refuses rather than allows.
func auditGateOSProblems(rel string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}

	var problems []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body != nil {
			continue
		}
		problems = append(problems, fmt.Sprintf(
			"%s:%d: func %s has no body; a body-less declaration can be implemented in assembly, cgo or a linked object, past the audit-gate os allow list (%s); issue #1049, ADR 0040",
			rel, fset.Position(fn.Pos()).Line, fn.Name.Name, auditGateOSAllowListText()))
	}

	names, positions, err := importedNames(f, "os")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	if len(names) == 0 {
		return problems, nil
	}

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

	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return false
		}
		var parent ast.Node
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		stack = append(stack, n)

		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := anyName(sel.X, named)
		if !ok {
			return true
		}
		name := sel.Sel.Name
		at := fmt.Sprintf("%s:%d", rel, fset.Position(sel.Pos()).Line)
		if !slices.Contains(auditGateOSAllowed, name) {
			problems = append(problems, fmt.Sprintf(
				"%s: %s.%s is not in the audit-gate os allow list (%s); issue #1049, ADR 0040",
				at, pkg, name, auditGateOSAllowListText()))
			return true
		}
		switch name {
		case "Exit":
			call, ok := parent.(*ast.CallExpr)
			if !ok || call.Fun != sel {
				problems = append(problems, fmt.Sprintf(
					"%s: %s.%s is only allowed as the function of a call (%s.%s(...)); issue #1049, ADR 0040",
					at, pkg, name, pkg, name))
			}
		case "Stdin", "Stderr":
			call, ok := parent.(*ast.CallExpr)
			direct := false
			if ok {
				for _, arg := range call.Args {
					if arg == sel {
						direct = true
						break
					}
				}
			}
			if !direct {
				problems = append(problems, fmt.Sprintf(
					"%s: %s.%s is only allowed as a direct argument of a call; issue #1049, ADR 0040",
					at, pkg, name))
			}
		}
		return true
	})

	return problems, nil
}

// TestAuditGateUsesOnlyAllowedOSNames holds the real ci/auditgate tree to
// auditGateOSProblems: every non-test Go file uses package os only in the
// allow list's forms, and imports os at least once so the check cannot pass
// vacuously; and every file under ci/auditgate, recursively and test Go files
// included, is a .go file (auditGateNonGoProblems), so assembly, cgo or a
// linked object cannot reach the OS past the allow list. The gate's code
// complies today; the allow list is what holds when a later release of Go adds
// an os function that forbidigo's audit-gate-env group does not name.
func TestAuditGateUsesOnlyAllowedOSNames(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)
	files := 0
	sawOS := false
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
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		names, _, err := importedNames(f, "os")
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if len(names) > 0 {
			sawOS = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	for _, p := range refused {
		t.Error(p)
	}
	treeFiles, err := auditGateTreeFiles(root)
	if err != nil {
		t.Fatalf("list ci/auditgate: %v", err)
	}
	for _, p := range auditGateNonGoProblems(treeFiles) {
		t.Error(p)
	}
	if files == 0 {
		t.Fatal("no non-test Go file found under ci/auditgate")
	}
	if !sawOS {
		t.Error("no non-test Go file under ci/auditgate imports os; the allow-list check would pass without observing the gate's os use")
	}
}

// auditGateTreeFiles returns every file under dir/ci/auditgate, recursively,
// as slash-separated paths relative to dir, in lexical order. It reads names
// only, through an os.Root so no path can leave dir.
func auditGateTreeFiles(dir string) ([]string, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	var rels []string
	err = fs.WalkDir(r.FS(), "ci/auditgate", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rels = append(rels, rel)
		return nil
	})
	return rels, err
}

// auditGateNonGoProblems returns what is wrong with rels, the slash-separated
// paths relative to the module root of every file under ci/auditgate, one line
// each: only .go files are allowed, test files included, because a non-Go file
// (assembly, cgo or a linked object) can reach the OS past the os allow list
// and forbidigo's deny list. The walk over the real tree is the caller's; this
// pure half is pinned by TestAuditGateNonGoProblems.
func auditGateNonGoProblems(rels []string) []string {
	var problems []string
	for _, rel := range rels {
		if strings.HasSuffix(rel, ".go") {
			continue
		}
		problems = append(problems, fmt.Sprintf(
			"%s: only .go files are allowed under ci/auditgate, because a non-Go file (assembly, cgo or a linked object) can reach the OS past the audit-gate os allow list (%s); issue #1049, ADR 0040",
			rel, auditGateOSAllowListText()))
	}
	return problems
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

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Stdin, os.Stderr)) }

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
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
			// The round-3 review's finding R1: a raw-string import path is the
			// same package os to the compiler, so the check must decode the
			// literal before comparing it.
			name: "a raw-string import of os is the same package",
			src:  "package main\n\nimport `os`\n\nfunc main() { _, _ = os.Getwd() }\n",
			want: []string{
				rel + `:5: os.Getwd is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-3 review's finding R1: an escaped import path is the
			// same package os to the compiler, so the check must decode the
			// literal before comparing it.
			name: "an escaped import path of os is the same package",
			src:  "package main\n\nimport \"o\\x73\"\n\nfunc main() { _, _ = os.Getwd() }\n",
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
			name: "os.Stdin selected on is refused",
			src: `package main

import "os"

func main() { os.Stdin.Chmod(0) }
`,
			want: []string{
				rel + `:5: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "os.Stderr selected on is refused",
			src: `package main

import "os"

func main() { _ = os.Stderr.Fd() }
`,
			want: []string{
				rel + `:5: os.Stderr is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "os.Stdin stored in a variable is refused",
			src: `package main

import "os"

func main() { f := os.Stdin; _ = f }
`,
			want: []string{
				rel + `:5: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "os.Exit as a value is refused",
			src: `package main

import "os"

var e = os.Exit
`,
			want: []string{
				rel + `:5: os.Exit is only allowed as the function of a call (os.Exit(...)); issue #1049, ADR 0040`,
			},
		},
		{
			name: "aliased os.Exit called with the allowed streams",
			src: `package main

import (
	"io"
	xos "os"
)

func main() { xos.Exit(run(xos.Stdin, xos.Stderr)) }

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
		},
		{
			name: "method expression on os.File is refused",
			src: `package main

import "os"

var _ = (*os.File).Chmod
`,
			want: []string{
				rel + `:5: os.File is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an os type is refused",
			src: `package main

import "os"

var _ *os.File
`,
			want: []string{
				rel + `:5: os.File is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an os composite literal is refused",
			src: `package main

import "os"

var _ = os.ProcAttr{}
`,
			want: []string{
				rel + `:5: os.ProcAttr is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a body-less function declaration is refused",
			src: `package main

func raw()
`,
			want: []string{
				rel + `:3: func raw has no body; a body-less declaration can be implemented in assembly, cgo or a linked object, past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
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
			// The round-3 review's finding R2: the check resolves nothing by
			// scope, so a parameter named os is over-refused, which is safe
			// for this gate.
			name: "a parameter named os is over-refused",
			src: `package main

import "os"

func helper(os struct{ Getwd int }) { _ = os.Getwd }
`,
			want: []string{
				rel + `:5: os.Getwd is not in the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "another allowed package imported as os",
			src: `package main

import os "io"

var _ = os.Reader(nil)
`,
		},
		{
			name: "the real main.go shape with aliased io is allowed",
			src: `package main

import (
	xio "io"
	xos "os"
)

func main() { xos.Exit(run(xos.Stdin, xos.Stderr)) }

func run(stdin xio.Reader, stderr xio.Writer) int { return 0 }
`,
		},
		{
			// The round-4 reviewer's finding: a generic helper lets os.Stdin
			// escape with no os selector and past depguard and forbidigo.
			name: "a generic helper hiding os.Stdin is refused",
			src: `package main

import "os"

func id[T any](v T) T { return v }

func main() {
	f := id(os.Stdin)
	_ = f.Chmod(0)
}
`,
			want: []string{
				rel + `:5: generic func id is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:8: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic helper's result selected on is refused",
			src: `package main

import "os"

func id[T any](v T) T { return v }

func main() {
	_ = id(os.Stdin).Chmod(0)
}
`,
			want: []string{
				rel + `:5: generic func id is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:8: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic leak helper is refused",
			src: `package main

import "os"

func leak[T interface{ Chmod(int) error }, M any](v T, m M) { _ = v.Chmod(m) }

func main() {
	leak(os.Stdin, 0)
}
`,
			want: []string{
				rel + `:5: generic func leak is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:8: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a conversion to an interface type is refused",
			src: `package main

import "os"

func main() {
	_ = interface{ Truncate(int64) error }(os.Stderr).Truncate(0)
}
`,
			want: []string{
				rel + `:6: os.Stderr is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "an any conversion then type assertion is refused",
			src: `package main

import "os"

func main() {
	_ = any(os.Stdin).(interface{ Chown(int, int) error }).Chown(0, 0)
}
`,
			want: []string{
				rel + `:6: type assertion is refused in ci/auditgate, because it can turn an os.Stdin or os.Stderr value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:6: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a package function that type-asserts an io.Reader is refused",
			src: `package main

import (
	"io"
	"os"
)

func g(r io.Reader) {
	_, _ = r.(interface{ Readdirnames(int) ([]string, error) }).Readdirnames(-1)
}

func main() {
	g(os.Stdin)
}
`,
			want: []string{
				rel + `:9: type assertion is refused in ci/auditgate, because it can turn an os.Stdin or os.Stderr value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a call to a function taking any is refused",
			src: `package main

import "os"

func g(r any) { _ = r }

func main() {
	g(os.Stdin)
}
`,
			want: []string{
				rel + `:8: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a call to an undeclared function is refused",
			src: `package main

import "os"

func main() {
	undeclared(os.Stdin)
}
`,
			want: []string{
				rel + `:6: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a method call is refused",
			src: `package main

import "os"

type t struct{}

func (t) m(any) {}

func main() {
	var v t
	v.m(os.Stdin)
}
`,
			want: []string{
				rel + `:11: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a type switch is refused",
			src: `package main

func f(r any) {
	switch r.(type) {
	}
}
`,
			want: []string{
				rel + `:4: type assertion is refused in ci/auditgate, because it can turn an os.Stdin or os.Stderr value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic type is refused",
			src: `package main

type box[T any] struct{ v T }
`,
			want: []string{
				rel + `:3: generic type box is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic function literal is refused",
			src: `package main

var f = func[T any](v T) T { return v }
`,
			want: []string{
				rel + `:3: generic function literal is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a C import is refused",
			src: `package main

import "C"
`,
			want: []string{
				rel + `:3: import "C" is not in the audit-gate import allow list (io, os, github.com/timothymamo/shift2eu/ci/internal/shellgate); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an unsafe import is refused",
			src: `package main

import "unsafe"
`,
			want: []string{
				rel + `:3: import "unsafe" is not in the audit-gate import allow list (io, os, github.com/timothymamo/shift2eu/ci/internal/shellgate); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a syscall import is refused",
			src: `package main

import "syscall"
`,
			want: []string{
				rel + `:3: import "syscall" is not in the audit-gate import allow list (io, os, github.com/timothymamo/shift2eu/ci/internal/shellgate); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a reflect import is refused",
			src: `package main

import "reflect"
`,
			want: []string{
				rel + `:3: import "reflect" is not in the audit-gate import allow list (io, os, github.com/timothymamo/shift2eu/ci/internal/shellgate); issue #1049, ADR 0040`,
			},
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

// TestAuditGateNonGoProblems pins auditGateNonGoProblems, the pure half of
// TestAuditGateUsesOnlyAllowedOSNames' non-Go file check: every file under
// ci/auditgate, test Go files included, is a .go file.
func TestAuditGateNonGoProblems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rels []string
		want []string
	}{
		{
			name: "Go files including tests are allowed",
			rels: []string{"ci/auditgate/main.go", "ci/auditgate/main_test.go"},
		},
		{
			name: "an assembly file is refused",
			rels: []string{"ci/auditgate/main.go", "ci/auditgate/sys_amd64.s"},
			want: []string{
				`ci/auditgate/sys_amd64.s: only .go files are allowed under ci/auditgate, because a non-Go file (assembly, cgo or a linked object) can reach the OS past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a linked object is refused",
			rels: []string{"ci/auditgate/sys.syso"},
			want: []string{
				`ci/auditgate/sys.syso: only .go files are allowed under ci/auditgate, because a non-Go file (assembly, cgo or a linked object) can reach the OS past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a C file is refused",
			rels: []string{"ci/auditgate/sys.c"},
			want: []string{
				`ci/auditgate/sys.c: only .go files are allowed under ci/auditgate, because a non-Go file (assembly, cgo or a linked object) can reach the OS past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tt.want, auditGateNonGoProblems(tt.rels)); diff != "" {
				t.Errorf("auditGateNonGoProblems() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
