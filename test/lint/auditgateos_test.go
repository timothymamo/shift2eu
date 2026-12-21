package lint_test

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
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

// auditGateFile is one Go file held to the audit-gate rules: its path relative
// to the module root and its content.
type auditGateFile struct {
	rel string
	src []byte
}

// auditGateImportAllowed is the exact allow list of import paths for the
// audit's shell gate, ci/auditgate: io, os and the gate's own decision library
// shellgate (issue #1049, ADR 0040). It duplicates depguard's rules on purpose:
// this AST check is the first layer, depguard the second.
var auditGateImportAllowed = []string{
	"io",
	"os",
	"github.com/timothymamo/shift2eu/ci/internal/shellgate",
}

// auditGateImportAllowListText renders auditGateImportAllowed for a finding's
// message.
func auditGateImportAllowListText() string {
	return strings.Join(auditGateImportAllowed, ", ")
}

// auditGateOSProblems returns what is wrong with files, the non-test Go files
// of ci/auditgate as one package, one line each. It refuses every import whose
// decoded path is not in auditGateImportAllowed (io, os and shellgate), a first
// layer on top of depguard; every type assertion (ast.TypeAssertExpr, which
// covers a type switch's x.(type)), because a type assertion can turn an
// os.Stdin or os.Stderr value back into an *os.File and call its methods past
// the allow list; every function literal, because it can be bound to a local
// name or take the streams at another type than io.Reader or io.Writer; every
// generic function and type, because generic code can pass os.Stdin or
// os.Stderr past a positional check; every declaration other than a
// package-level function declaration itself that declares an identifier with
// the name of a package-level function of the checked files (a local := or
// var, const or type declaration, parameter, result, receiver or range
// variable), because a local name could stand in for the package function
// whose parameters the callee check sees; a package-level function name
// declared more than once across the checked files, naming each later
// file:line and the name and keeping the first declaration, because a later
// declaration could overwrite the callee the check resolves by name; a file
// not directly in ci/auditgate, because a subdirectory is its own package; a
// file whose package clause is not main; a build constraint (//go:build or
// // +build) in a non-test file, because the go command could exclude the
// file; a file name with a GOOS or GOARCH suffix, for the same reason; a
// body-less function declaration, which assembly, cgo or a linked object can
// implement past the allow list; a dot import of os, which hides every os name
// behind a bare one; a blank import of os, refused because the gate imports os
// only to name Exit, Stdin and Stderr; and a selector on the imported package os
// whose name is not in auditGateOSAllowed, resolved through every import name
// the file gives the package, so an aliased import (import xos "os") is held to
// the same list. It walks every selector in every file, not only a call, so an
// os name stored in a variable (var getwd = os.Getwd) is caught too.
//
// The three allowed os names are allowed only where the gate uses them:
// os.Exit as the function of a call, never as a value, and os.Stdin and
// os.Stderr only as a direct argument of a call whose function is a bare
// identifier naming a non-generic package function declaration (no receiver, no
// type parameters) in any of the checked files, and whose parameter at that
// argument's position is written as io.Reader or io.Writer, a selector on the
// file's io import resolved by decoded path, aliases included. Anything else, a
// conversion, a builtin such as any(...), a generic or undeclared callee, a
// method call or a parameter of another type, is refused, so the value cannot
// escape the list through a generic helper, an interface conversion or a type
// assertion. It resolves an import by its decoded path alone and does not
// resolve scopes, so a file that imports os and also declares a parameter,
// receiver or local named os has that name's selectors reported as os: a
// deliberate over-approximation, safe because this gate refuses rather than
// allows. A file that imports no package os passes its os selectors, whatever a
// variable named os holds; a file that imports another package as os passes as
// well, since the import path is what decides.
func auditGateOSProblems(files []auditGateFile) ([]string, error) {
	type parsedFile struct {
		rel         string
		f           *ast.File
		fset        *token.FileSet
		ioNames     []string
		osNames     []string
		osPositions []token.Pos
		osDotted    bool
	}

	parsed := make([]parsedFile, 0, len(files))
	for _, file := range files {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file.rel, file.src, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		ioNames, _, err := importedNames(f, "io")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.rel, err)
		}
		osNames, osPositions, err := importedNames(f, "os")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.rel, err)
		}
		parsed = append(parsed, parsedFile{
			rel:         file.rel,
			f:           f,
			fset:        fset,
			ioNames:     auditGateSelectorNames(ioNames),
			osNames:     osNames,
			osPositions: osPositions,
			osDotted:    slices.Contains(osNames, "."),
		})
	}

	var problems []string
	for _, pf := range parsed {
		rel, f, fset := pf.rel, pf.f, pf.fset
		if problem := auditGateSubdirProblem(rel); problem != "" {
			problems = append(problems, problem)
		}
		if suffix := auditGateFileSuffix(rel); suffix != "" {
			problems = append(problems, fmt.Sprintf(
				"%s: file name has the GOOS/GOARCH suffix _%s, so the go command could exclude it on another platform and hide its declarations from the audit-gate os allow list (%s); issue #1049, ADR 0040",
				rel, suffix, auditGateOSAllowListText()))
		}
		if f.Name.Name != "main" {
			problems = append(problems, fmt.Sprintf(
				"%s:%d: package %s is refused under ci/auditgate: every non-test Go file must be package main directly in ci/auditgate, so the audit-gate os allow list (%s) sees one package; issue #1049, ADR 0040",
				rel, fset.Position(f.Name.Pos()).Line, f.Name.Name, auditGateOSAllowListText()))
		}
		for _, group := range f.Comments {
			for _, c := range group.List {
				if c.Pos() >= f.Package || (!constraint.IsGoBuild(c.Text) && !constraint.IsPlusBuild(c.Text)) {
					continue
				}
				problems = append(problems, fmt.Sprintf(
					"%s:%d: build constraint %s is refused in a non-test file under ci/auditgate, because a build could exclude the file and hide its declarations from the audit-gate os allow list (%s); issue #1049, ADR 0040",
					rel, fset.Position(c.Slash).Line, c.Text, auditGateOSAllowListText()))
			}
		}
	}

	// Collect the package-level functions of every checked file first: the
	// gate's package spans files, so run may be declared in another file than
	// main. Only a non-generic package function can take the streams, and only
	// through an io.Reader or io.Writer parameter. A duplicate name is refused
	// and never overwrites the first declaration, so a later file cannot mask
	// the callee.
	callees := make(map[string][]bool)
	funcNames := make(map[string]bool)
	declared := make(map[string]string)
	for _, pf := range parsed {
		for _, decl := range pf.f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			name := fn.Name.Name
			funcNames[name] = true
			at := fmt.Sprintf("%s:%d", pf.rel, pf.fset.Position(fn.Pos()).Line)
			if first, duplicate := declared[name]; duplicate {
				problems = append(problems, fmt.Sprintf(
					"%s: package-level func %s is declared more than once under ci/auditgate (first at %s), so a later declaration could overwrite the callee the audit-gate os allow list resolves by name (%s); issue #1049, ADR 0040",
					at, name, first, auditGateOSAllowListText()))
				continue
			}
			declared[name] = at
			if auditGateTypeParamCount(fn.Type.TypeParams) > 0 {
				continue
			}
			callees[name] = auditGateParamKinds(fn.Type, pf.ioNames)
		}
	}

	for _, pf := range parsed {
		rel, f, fset := pf.rel, pf.f, pf.fset

		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body != nil {
				continue
			}
			problems = append(problems, fmt.Sprintf(
				"%s:%d: func %s has no body; a body-less declaration can be implemented in assembly, cgo or a linked object, past the audit-gate os allow list (%s); issue #1049, ADR 0040",
				rel, fset.Position(fn.Pos()).Line, fn.Name.Name, auditGateOSAllowListText()))
		}

		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, fmt.Errorf("%s: import path %s cannot be decoded: %w", rel, imp.Path.Value, err)
			}
			if !slices.Contains(auditGateImportAllowed, path) {
				problems = append(problems, fmt.Sprintf(
					"%s:%d: import %q is not in the audit-gate import allow list (%s); issue #1049, ADR 0040",
					rel, fset.Position(imp.Pos()).Line, path, auditGateImportAllowListText()))
			}
		}

		named := make([]string, 0, len(pf.osNames))
		for i, name := range pf.osNames {
			switch name {
			case ".":
				problems = append(problems, fmt.Sprintf(
					"%s:%d: import . \"os\" (dot import) hides every os name behind a bare one, so the audit-gate os allow list (%s) cannot be checked reliably; issue #1049, ADR 0040",
					rel, fset.Position(pf.osPositions[i]).Line, auditGateOSAllowListText()))
			case "_":
				problems = append(problems, fmt.Sprintf(
					"%s:%d: import _ \"os\" (blank import) is refused, because the audit-gate os allow list (%s) names the only os use the gate makes; issue #1049, ADR 0040",
					rel, fset.Position(pf.osPositions[i]).Line, auditGateOSAllowListText()))
			default:
				named = append(named, name)
			}
		}

		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if auditGateTypeParamCount(d.Type.TypeParams) > 0 {
					problems = append(problems, fmt.Sprintf(
						"%s:%d: generic func %s is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (%s); issue #1049, ADR 0040",
						rel, fset.Position(d.Pos()).Line, d.Name.Name, auditGateOSAllowListText()))
				}
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || auditGateTypeParamCount(ts.TypeParams) == 0 {
						continue
					}
					problems = append(problems, fmt.Sprintf(
						"%s:%d: generic type %s is refused in ci/auditgate, because generic code can pass os.Stdin or os.Stderr past the audit-gate os allow list (%s); issue #1049, ADR 0040",
						rel, fset.Position(ts.Pos()).Line, ts.Name.Name, auditGateOSAllowListText()))
				}
			}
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

			switch node := n.(type) {
			case *ast.TypeAssertExpr:
				problems = append(problems, fmt.Sprintf(
					"%s:%d: type assertion is refused in ci/auditgate, because it can turn an os.Stdin or os.Stderr value back into an *os.File and call its methods past the audit-gate os allow list (%s); issue #1049, ADR 0040",
					rel, fset.Position(node.Pos()).Line, auditGateOSAllowListText()))
			case *ast.FuncLit:
				problems = append(problems, fmt.Sprintf(
					"%s:%d: function literal is refused in ci/auditgate, because a function literal can stand in for a package function or take os.Stdin or os.Stderr as another type, past the audit-gate os allow list (%s); issue #1049, ADR 0040",
					rel, fset.Position(node.Pos()).Line, auditGateOSAllowListText()))
			case *ast.AssignStmt:
				if node.Tok != token.DEFINE {
					break
				}
				for _, lhs := range node.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						problems = auditGateShadowProblem(problems, rel, fset, id, funcNames)
					}
				}
			case *ast.ValueSpec:
				for _, id := range node.Names {
					problems = auditGateShadowProblem(problems, rel, fset, id, funcNames)
				}
			case *ast.TypeSpec:
				problems = auditGateShadowProblem(problems, rel, fset, node.Name, funcNames)
			case *ast.RangeStmt:
				if node.Tok != token.DEFINE {
					break
				}
				for _, expr := range []ast.Expr{node.Key, node.Value} {
					if id, ok := expr.(*ast.Ident); ok {
						problems = auditGateShadowProblem(problems, rel, fset, id, funcNames)
					}
				}
			case *ast.FuncDecl:
				for _, fl := range []*ast.FieldList{node.Recv, node.Type.Params, node.Type.Results} {
					problems = auditGateShadowFields(problems, rel, fset, fl, funcNames)
				}
			case *ast.SelectorExpr:
				if pf.osDotted {
					return true
				}
				pkg, ok := anyName(node.X, named)
				if !ok {
					return true
				}
				name := node.Sel.Name
				at := fmt.Sprintf("%s:%d", rel, fset.Position(node.Pos()).Line)
				if !slices.Contains(auditGateOSAllowed, name) {
					problems = append(problems, fmt.Sprintf(
						"%s: %s.%s is not in the audit-gate os allow list (%s); issue #1049, ADR 0040",
						at, pkg, name, auditGateOSAllowListText()))
					return true
				}
				switch name {
				case "Exit":
					call, ok := parent.(*ast.CallExpr)
					if !ok || call.Fun != node {
						problems = append(problems, fmt.Sprintf(
							"%s: %s.%s is only allowed as the function of a call (%s.%s(...)); issue #1049, ADR 0040",
							at, pkg, name, pkg, name))
					}
				case "Stdin", "Stderr":
					if !auditGateOSStreamAllowed(node, parent, callees) {
						problems = append(problems, fmt.Sprintf(
							"%s: %s.%s is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040",
							at, pkg, name))
					}
				}
			}
			return true
		})
	}

	return problems, nil
}

// auditGateSubdirProblem returns the problem for rel, a file under
// ci/auditgate, when it is not directly in ci/auditgate: a subdirectory is
// its own package, which the audit-gate os allow list does not check.
func auditGateSubdirProblem(rel string) string {
	if path.Dir(rel) == "ci/auditgate" {
		return ""
	}
	return fmt.Sprintf(
		"%s: only files directly in ci/auditgate are allowed; a subdirectory is refused, because the audit-gate os allow list (%s) checks one package in one directory; issue #1049, ADR 0040",
		rel, auditGateOSAllowListText())
}

// auditGateDirectFileProblems returns what is wrong with rels, the
// slash-separated paths relative to the module root of every file under
// ci/auditgate, test files included: each must sit directly in ci/auditgate.
// The walk over the real tree is the caller's; this pure half is pinned by
// TestAuditGateDirectFileProblems.
func auditGateDirectFileProblems(rels []string) []string {
	var problems []string
	for _, rel := range rels {
		if problem := auditGateSubdirProblem(rel); problem != "" {
			problems = append(problems, problem)
		}
	}
	return problems
}

// auditGateKnownGOOS and auditGateKnownGOARCH are the GOOS and GOARCH values
// the go command matches as file name suffixes, mirroring KnownOS and KnownArch
// in the pinned toolchain's $GOROOT/src/internal/syslist/syslist.go (past,
// present and future values, a superset of the supported ports, which
// go/build's name matching also uses). They are listed explicitly rather than
// checked with go/build's build.Default.MatchFile: MatchFile reads a real file
// and matches against the host build context, not a passed-in name and source,
// while this check is pure and must refuse a suffix on any host.
var (
	auditGateKnownGOOS = []string{
		"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios",
		"js", "linux", "nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1",
		"windows", "zos",
	}
	auditGateKnownGOARCH = []string{
		"386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64",
		"mips", "mipsle", "mips64", "mips64le", "mips64p32", "mips64p32le", "ppc",
		"ppc64", "ppc64le", "riscv", "riscv64", "s390", "s390x", "sparc", "sparc64",
		"wasm",
	}
)

// TestAuditGateKnownPortsMatchToolchain holds auditGateKnownGOOS and
// auditGateKnownGOARCH to the go command's known GOOS/GOARCH list of the
// toolchain the test runs under: KnownOS and KnownArch in
// $GOROOT/src/internal/syslist/syslist.go, the table the go command and
// go/build match file name suffixes against. That list is a superset of the
// supported ports (`go tool dist list`): a file x_zos.go is excluded on linux
// even though zos is no port, so the check must refuse such a suffix too. The
// two lists are the values auditGateFileSuffix refuses as file name suffixes,
// so a value the toolchain dropped is one the go command no longer treats as a
// GOOS or GOARCH and a value it added is a suffix the check would miss. It asks
// the go command for GOROOT offline, through the same child environment the
// other test/lint go commands use, reads and parses the syslist file, and
// reports every missing and extra value by name. A file or map it cannot find
// fails the test, so a Go release that moves the table fails loudly instead of
// passing silently.
func TestAuditGateKnownPortsMatchToolchain(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "go", "env", "GOROOT")
	cmd.Dir = moduleRoot(t)
	cmd.Env = childEnv(offlineEnv...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		t.Fatal("go env GOROOT returned no path")
	}

	syslistPath := filepath.Join(goroot, "src", "internal", "syslist", "syslist.go")
	src, err := os.ReadFile(syslistPath)
	if err != nil {
		t.Fatalf("read the go command's known GOOS/GOARCH list %s: %v", syslistPath, err)
	}
	knownOS, knownArch, err := auditGateSyslistMaps(syslistPath, src)
	if err != nil {
		t.Fatalf("parse the go command's known GOOS/GOARCH list: %v", err)
	}

	for _, tc := range []struct {
		name string
		list []string
		want map[string]bool
	}{
		{name: "GOOS", list: auditGateKnownGOOS, want: knownOS},
		{name: "GOARCH", list: auditGateKnownGOARCH, want: knownArch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := make(map[string]bool, len(tc.list))
			for _, value := range tc.list {
				got[value] = true
			}

			var missing, extra []string

			for value := range tc.want {
				if !got[value] {
					missing = append(missing, value)
				}
			}

			for value := range got {
				if !tc.want[value] {
					extra = append(extra, value)
				}
			}

			slices.Sort(missing)
			slices.Sort(extra)

			if len(missing) > 0 || len(extra) > 0 {
				t.Errorf("auditGateKnown%s is missing %v and has extra %v: the list must equal KnownOS/KnownArch of the pinned toolchain's internal/syslist (%s), the go command's known GOOS/GOARCH list that auditGateFileSuffix matches as file name suffixes (issue #1063, ADR 0040)",
					tc.name, missing, extra, syslistPath)
			}
		})
	}
}

// TestAuditGateSyslistMaps pins auditGateSyslistMaps: the map entries must be
// the identifier true, so a key with any other value fails naming the key and
// is not silently read as present (issue #1063).
func TestAuditGateSyslistMaps(t *testing.T) {
	t.Parallel()

	const validArch = "var KnownArch = map[string]bool{\"amd64\": true}\n"

	tests := []struct {
		name    string
		os      string
		arch    string
		wantErr string
		wantKey string
	}{
		{
			name: "all true entries",
			os:   `var KnownOS = map[string]bool{"linux": true}`,
		},
		{
			name:    "a false entry",
			os:      `var KnownOS = map[string]bool{"linux": false}`,
			wantErr: "not the identifier true",
			wantKey: `"linux"`,
		},
		{
			name:    "a non-identifier value",
			os:      `var KnownOS = map[string]bool{"linux": 1}`,
			wantErr: "not the identifier true",
			wantKey: `"linux"`,
		},
		{
			name:    "another identifier as value",
			os:      `var KnownOS = map[string]bool{"linux": yes}`,
			wantErr: "not the identifier true",
			wantKey: `"linux"`,
		},
		{
			name:    "a false entry in KnownArch",
			os:      `var KnownOS = map[string]bool{"linux": true}`,
			arch:    `var KnownArch = map[string]bool{"amd64": false}` + "\n",
			wantErr: "not the identifier true",
			wantKey: `"amd64"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			arch := tc.arch
			if arch == "" {
				arch = validArch
			}

			knownOS, knownArch, err := auditGateSyslistMaps("syslist.go", []byte("package syslist\n\n"+tc.os+"\n"+arch))

			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("auditGateSyslistMaps() error = %v, want nil", err)
				}
				if !knownOS["linux"] || !knownArch["amd64"] {
					t.Errorf("auditGateSyslistMaps() = %v, %v; want linux and amd64", knownOS, knownArch)
				}

				return
			}

			if err == nil {
				t.Fatalf("auditGateSyslistMaps() error = nil, want an error containing %q and %s", tc.wantErr, tc.wantKey)
			}
			if !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), tc.wantKey) {
				t.Errorf("auditGateSyslistMaps() error = %q, want it to contain %q and name key %s", err.Error(), tc.wantErr, tc.wantKey)
			}
		})
	}
}

// auditGateSyslistMaps parses src, the content of $GOROOT's
// internal/syslist/syslist.go at syslistPath, and returns the string-key sets
// of its KnownOS and KnownArch map variables. It fails when either map is not
// found or is not a map literal with string literal keys and the identifier
// true as every value, so a Go release that moves or reshapes the table fails
// the test rather than passing it silently.
func auditGateSyslistMaps(syslistPath string, src []byte) (knownOS, knownArch map[string]bool, err error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, syslistPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, err
	}

	found := make(map[string]map[string]bool, 2)
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name != "KnownOS" && name.Name != "KnownArch" {
					continue
				}
				if len(vs.Values) != len(vs.Names) {
					return nil, nil, fmt.Errorf("%s: %s is not one map literal per name", syslistPath, name.Name)
				}
				lit, ok := vs.Values[i].(*ast.CompositeLit)
				if !ok {
					return nil, nil, fmt.Errorf("%s: %s is not a map literal", syslistPath, name.Name)
				}
				values := make(map[string]bool, len(lit.Elts))
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						return nil, nil, fmt.Errorf("%s: %s has an entry that is not a key-value pair", syslistPath, name.Name)
					}
					key, ok := kv.Key.(*ast.BasicLit)
					if !ok || key.Kind != token.STRING {
						return nil, nil, fmt.Errorf("%s: %s has a key that is not a string literal", syslistPath, name.Name)
					}
					value, err := strconv.Unquote(key.Value)
					if err != nil {
						return nil, nil, fmt.Errorf("%s: %s key %s: %w", syslistPath, name.Name, key.Value, err)
					}
					ident, ok := kv.Value.(*ast.Ident)
					if !ok || ident.Name != "true" {
						return nil, nil, fmt.Errorf("%s: %s key %q has a value that is not the identifier true: the map literal must hold only true entries", syslistPath, name.Name, value)
					}
					values[value] = true
				}
				found[name.Name] = values
			}
		}
	}

	for _, name := range []string{"KnownOS", "KnownArch"} {
		if _, ok := found[name]; !ok {
			return nil, nil, fmt.Errorf("%s does not declare %s; the go command's known GOOS/GOARCH list moved or was renamed", syslistPath, name)
		}
	}

	return found["KnownOS"], found["KnownArch"], nil
}

// auditGateFileSuffix returns the GOOS or GOARCH suffix of rel's file name
// ("linux", "amd64" or "windows_arm64"), or "" when its name has none. It
// follows go/build's name matching: everything before the first underscore is
// ignored, so linux.go carries no suffix and main_linux.go does.
func auditGateFileSuffix(rel string) string {
	name, _, _ := strings.Cut(path.Base(rel), ".")
	i := strings.Index(name, "_")
	if i < 0 {
		return ""
	}
	parts := strings.Split(name[i:], "_")
	if n := len(parts); n > 0 && parts[n-1] == "test" {
		parts = parts[:n-1]
	}
	n := len(parts)
	if n >= 2 && slices.Contains(auditGateKnownGOOS, parts[n-2]) && slices.Contains(auditGateKnownGOARCH, parts[n-1]) {
		return parts[n-2] + "_" + parts[n-1]
	}
	if n >= 1 && (slices.Contains(auditGateKnownGOOS, parts[n-1]) || slices.Contains(auditGateKnownGOARCH, parts[n-1])) {
		return parts[n-1]
	}
	return ""
}

// auditShellgateBasicConcreteTypes are the predeclared concrete types a type
// assertion in ci/internal/shellgate may name: an assertion to one of them
// cannot carry an *os.File's methods. Every other assertion, and every type
// switch, is refused. The leaf's one assertion today,
// ci/internal/shellgate/json.go's tok.(string), is why this exception exists;
// it cannot expose Close, Truncate, Fd, Seek or Name.
var auditShellgateBasicConcreteTypes = []string{
	"bool", "byte", "complex64", "complex128", "float32", "float64",
	"int", "int8", "int16", "int32", "int64", "rune", "string",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
}

// auditShellgatePredeclaredTypes are the predeclared type names that a type
// declaration in ci/internal/shellgate may not reuse. The assertion allow list
// resolves a basic concrete type by name alone, so a type declaration beside it
// could give that name an *os.File's methods; any, comparable and error are
// refused with the basic types so the set is every predeclared type name.
var auditShellgatePredeclaredTypes = []string{
	"any", "bool", "byte", "comparable", "complex64", "complex128", "error",
	"float32", "float64", "int", "int8", "int16", "int32", "int64", "rune",
	"string", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
}

// auditShellgateTypeAssertionProblems returns what is wrong with files, the
// non-test Go files of ci/internal/shellgate taken together, one line each:
// every type assertion or type switch (ast.TypeAssertExpr) except an assertion
// to a predeclared concrete type; every generic function and generic type
// (type parameters), because generic code can carry an io.Reader or io.Writer
// value past the position check; every type declaration (ast.TypeSpec,
// package-level or local, alias or not) whose name is a predeclared type name
// (auditShellgatePredeclaredTypes), because the assertion allow list resolves a
// basic type by name and a declaration could give that name an *os.File's
// methods; and every body-less function declaration, because assembly, cgo or a
// linked object can implement it past the allow list.
func auditShellgateTypeAssertionProblems(files []auditGateFile) ([]string, error) {
	var problems []string
	for _, file := range files {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file.rel, file.src, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.rel, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.FuncDecl:
				if auditGateTypeParamCount(node.Type.TypeParams) > 0 {
					problems = append(problems, fmt.Sprintf(
						"%s:%d: generic func %s is refused in ci/internal/shellgate, because generic code can carry an io.Reader or io.Writer value back into an *os.File past the audit-gate os allow list (%s); issue #1049, ADR 0040",
						file.rel, fset.Position(node.Pos()).Line, node.Name.Name, auditGateOSAllowListText()))
				}
				if node.Body == nil {
					problems = append(problems, fmt.Sprintf(
						"%s:%d: func %s has no body; a body-less declaration can be implemented in assembly, cgo or a linked object, past the audit-gate os allow list (%s); issue #1049, ADR 0040",
						file.rel, fset.Position(node.Pos()).Line, node.Name.Name, auditGateOSAllowListText()))
				}
			case *ast.TypeSpec:
				if auditGateTypeParamCount(node.TypeParams) > 0 {
					problems = append(problems, fmt.Sprintf(
						"%s:%d: generic type %s is refused in ci/internal/shellgate, because generic code can carry an io.Reader or io.Writer value back into an *os.File past the audit-gate os allow list (%s); issue #1049, ADR 0040",
						file.rel, fset.Position(node.Pos()).Line, node.Name.Name, auditGateOSAllowListText()))
				}
				if slices.Contains(auditShellgatePredeclaredTypes, node.Name.Name) {
					problems = append(problems, fmt.Sprintf(
						"%s:%d: type declaration %s is refused in ci/internal/shellgate, because it reuses a predeclared type name that the type-assertion allow list resolves by name, so the type could carry an *os.File's methods past the audit-gate os allow list (%s); issue #1049, ADR 0040",
						file.rel, fset.Position(node.Pos()).Line, node.Name.Name, auditGateOSAllowListText()))
				}
			case *ast.TypeAssertExpr:
				if id, ok := node.Type.(*ast.Ident); ok && slices.Contains(auditShellgateBasicConcreteTypes, id.Name) {
					return true
				}
				problems = append(problems, fmt.Sprintf(
					"%s:%d: type assertion or type switch is refused in ci/internal/shellgate, because a function taking any can turn an io.Reader or io.Writer value back into an *os.File and call its methods past the audit-gate os allow list (%s); issue #1049, ADR 0040",
					file.rel, fset.Position(node.Pos()).Line, auditGateOSAllowListText()))
			}
			return true
		})
	}
	return problems, nil
}

// auditGateSelectorNames returns names without the "." of a dot import and the
// "_" of a blank import, the import names a selector can never name a package
// through.
func auditGateSelectorNames(names []string) []string {
	var out []string
	for _, name := range names {
		if name == "." || name == "_" {
			continue
		}
		out = append(out, name)
	}
	return out
}

// auditGateTypeParamCount returns how many type parameters fl declares, 0 when
// fl is nil or empty.
func auditGateTypeParamCount(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	n := 0
	for _, field := range fl.List {
		if len(field.Names) == 0 {
			n++
			continue
		}
		n += len(field.Names)
	}
	return n
}

// auditGateShadowFields appends a problem for every identifier in fl, a
// receiver, parameter or result list, named like a package-level function of
// the checked files.
func auditGateShadowFields(problems []string, rel string, fset *token.FileSet, fl *ast.FieldList, funcNames map[string]bool) []string {
	if fl == nil {
		return problems
	}
	for _, field := range fl.List {
		for _, id := range field.Names {
			problems = auditGateShadowProblem(problems, rel, fset, id, funcNames)
		}
	}
	return problems
}

// auditGateShadowProblem appends a problem when id names a package-level
// function of the checked files, so a local name could stand in for the
// package function the callee check resolves by name.
func auditGateShadowProblem(problems []string, rel string, fset *token.FileSet, id *ast.Ident, funcNames map[string]bool) []string {
	if id == nil || !funcNames[id.Name] {
		return problems
	}
	return append(problems, fmt.Sprintf(
		"%s:%d: declaration of %s shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (%s); issue #1049, ADR 0040",
		rel, fset.Position(id.Pos()).Line, id.Name, auditGateOSAllowListText()))
}

// auditGateParamKinds returns, for each parameter of fn in order, whether its
// declared type is io.Reader or io.Writer written as a selector on one of
// ioNames, the local names the declaring file gives package io.
func auditGateParamKinds(fn *ast.FuncType, ioNames []string) []bool {
	if fn.Params == nil {
		return nil
	}
	var kinds []bool
	for _, field := range fn.Params.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		allowed := auditGateIOStreamType(field.Type, ioNames)
		for range count {
			kinds = append(kinds, allowed)
		}
	}
	return kinds
}

// auditGateIOStreamType reports whether expr is io.Reader or io.Writer written
// as a selector on one of ioNames, the local names of package io.
func auditGateIOStreamType(expr ast.Expr, ioNames []string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if _, ok := anyName(sel.X, ioNames); !ok {
		return false
	}
	return sel.Sel.Name == "Reader" || sel.Sel.Name == "Writer"
}

// auditGateOSStreamAllowed reports whether sel, an os.Stdin or os.Stderr
// selector whose direct AST parent is parent, is a direct argument of a call
// whose function is a bare identifier naming a package function in callees and
// whose parameter at that argument's position is io.Reader or io.Writer.
func auditGateOSStreamAllowed(sel *ast.SelectorExpr, parent ast.Node, callees map[string][]bool) bool {
	call, ok := parent.(*ast.CallExpr)
	if !ok {
		return false
	}
	index := -1
	for i, arg := range call.Args {
		if arg == sel {
			index = i
			break
		}
	}
	if index < 0 {
		return false
	}
	fun, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	kinds, ok := callees[fun.Name]
	return ok && index < len(kinds) && kinds[index]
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
	var checked []auditGateFile
	sawOS := false
	refused, err := walkGoFiles(root, skipDir, func(rel string, src []byte) error {
		if !strings.HasPrefix(rel, "ci/auditgate/") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		checked = append(checked, auditGateFile{rel: rel, src: src})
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
	problems, err := auditGateOSProblems(checked)
	if err != nil {
		t.Fatalf("auditGateOSProblems: %v", err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	files := len(checked)
	treeFiles, err := auditGateTreeFiles(root)
	if err != nil {
		t.Fatalf("list ci/auditgate: %v", err)
	}
	for _, p := range auditGateNonGoProblems(treeFiles) {
		t.Error(p)
	}
	for _, p := range auditGateDirectFileProblems(treeFiles) {
		t.Error(p)
	}
	if files == 0 {
		t.Fatal("no non-test Go file found under ci/auditgate")
	}
	if !sawOS {
		t.Error("no non-test Go file under ci/auditgate imports os; the allow-list check would pass without observing the gate's os use")
	}
}

// auditTreeFiles returns every file under dir/sub, recursively, as
// slash-separated paths relative to dir, in lexical order. It reads names only,
// through an os.Root so no path can leave dir.
func auditTreeFiles(dir, sub string) ([]string, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	var rels []string
	err = fs.WalkDir(r.FS(), sub, func(rel string, d fs.DirEntry, err error) error {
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

// auditGateTreeFiles returns every file under dir/ci/auditgate, recursively.
func auditGateTreeFiles(dir string) ([]string, error) {
	return auditTreeFiles(dir, "ci/auditgate")
}

// auditNonGoProblems returns what is wrong with rels, the slash-separated
// paths relative to root of every file under root, one line each: only .go
// files are allowed, test files included, because a non-Go file (assembly, cgo
// or a linked object) can reach the OS past the os allow list and forbidigo's
// deny list. The walk over the real tree is the caller's; this pure half is
// pinned by TestAuditGateNonGoProblems.
func auditNonGoProblems(rels []string, root string) []string {
	var problems []string
	for _, rel := range rels {
		if strings.HasSuffix(rel, ".go") {
			continue
		}
		problems = append(problems, fmt.Sprintf(
			"%s: only .go files are allowed under %s, because a non-Go file (assembly, cgo or a linked object) can reach the OS past the audit-gate os allow list (%s); issue #1049, ADR 0040",
			rel, root, auditGateOSAllowListText()))
	}
	return problems
}

// auditGateNonGoProblems is auditNonGoProblems for ci/auditgate.
func auditGateNonGoProblems(rels []string) []string {
	return auditNonGoProblems(rels, "ci/auditgate")
}

// TestAuditGateOSProblems pins auditGateOSProblems, the seam of
// TestAuditGateUsesOnlyAllowedOSNames, on fixtures: the real tree uses only the
// three allowed names, so the fixtures are what prove the check refuses every
// other os identifier and resolves os by its import path, through an alias too.
func TestAuditGateOSProblems(t *testing.T) {
	t.Parallel()

	const rel = "ci/auditgate/probe.go"
	tests := []struct {
		name  string
		src   string
		extra []auditGateFile
		want  []string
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
			name: "run declared in a second file of the same package is allowed",
			src: `package main

import "os"

func main() { os.Exit(run(os.Stdin, os.Stderr)) }
`,
			extra: []auditGateFile{{
				rel: "ci/auditgate/run.go",
				src: []byte(`package main

import "io"

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`),
			}},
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
		{
			// The round-5 review's finding: the callee is matched by name
			// only, so a local function literal named like a package function
			// with io.Reader and io.Writer parameters lets os.Stdin through.
			name: "a function literal shadowing a package function is refused",
			src: `package main

import (
	"io"
	"os"
)

func main() {
	run := func(c interface{ Close() error }, w io.Writer) int {
		_ = c.Close()
		return 0
	}
	os.Exit(run(os.Stdin, os.Stderr))
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:9: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:9: function literal is refused in ci/auditgate, because a function literal can stand in for a package function or take os.Stdin or os.Stderr as another type, past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-5 review's finding, without a function literal: a
			// local variable holding another package function shadows a
			// package function's allowed parameter types.
			name: "a local variable assigned a package function is refused",
			src: `package main

import (
	"io"
	"os"
)

func main() {
	run := other
	os.Exit(run(os.Stdin, os.Stderr))
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }

func other(c interface{ Close() error }, w io.Writer) int {
	_ = c.Close()
	return 0
}
`,
			want: []string{
				rel + `:9: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-5 review's finding: a parameter named like a package
			// function shadows it for the whole function body.
			name: "a parameter shadowing a package function is refused",
			src: `package main

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Stdin, os.Stderr)) }

func f(run func(interface{ Close() error }, io.Writer) int) {
	os.Exit(run(os.Stdin, os.Stderr))
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:10: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a local var declaration shadowing a package function is refused",
			src: `package main

import (
	"io"
	"os"
)

func main() {
	var run = other
	os.Exit(run(os.Stdin, os.Stderr))
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }

func other(c interface{ Close() error }, w io.Writer) int {
	_ = c.Close()
	return 0
}
`,
			want: []string{
				rel + `:9: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a range variable shadowing a package function is refused",
			src: `package main

import "io"

func main() {
	for run := range []int{1} {
		_ = run
	}
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:6: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a function literal anywhere is refused",
			src: `package main

func main() { _ = func() {} }
`,
			want: []string{
				rel + `:3: function literal is refused in ci/auditgate, because a function literal can stand in for a package function or take os.Stdin or os.Stderr as another type, past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-6 review's finding B1: a safe run in a subpackage
			// overwrote the dangerous run of package main in the callee
			// map, so main's os.Stdin call was allowed.
			name: "a safe run in a subpackage does not mask the vulnerable run in main",
			src: `package main

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Stdin, os.Stderr)) }

func run(c interface{ Chown(int, int) error }, w io.Writer) int {
	_ = c
	_ = w
	return 0
}
`,
			extra: []auditGateFile{{
				rel: "ci/auditgate/sub/run.go",
				src: []byte(`package sub

import "io"

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`),
			}},
			want: []string{
				`ci/auditgate/sub/run.go: only files directly in ci/auditgate are allowed; a subdirectory is refused, because the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) checks one package in one directory; issue #1049, ADR 0040`,
				`ci/auditgate/sub/run.go:1: package sub is refused under ci/auditgate: every non-test Go file must be package main directly in ci/auditgate, so the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) sees one package; issue #1049, ADR 0040`,
				`ci/auditgate/sub/run.go:5: package-level func run is declared more than once under ci/auditgate (first at ci/auditgate/probe.go:10), so a later declaration could overwrite the callee the audit-gate os allow list resolves by name (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:8: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			// The round-6 review's finding B2: a safe run behind
			// //go:build ignore overwrote the dangerous one, though the
			// build excludes the file and the parser did not.
			name: "a build-tagged safe run does not mask the vulnerable run",
			src: `package main

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Stdin, os.Stderr)) }

func run(c interface{ Chown(int, int) error }, w io.Writer) int {
	_ = c
	_ = w
	return 0
}
`,
			extra: []auditGateFile{{
				rel: "ci/auditgate/zz_safe.go",
				src: []byte(`//go:build ignore

package main

import "io"

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`),
			}},
			want: []string{
				`ci/auditgate/zz_safe.go:1: build constraint //go:build ignore is refused in a non-test file under ci/auditgate, because a build could exclude the file and hide its declarations from the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				`ci/auditgate/zz_safe.go:7: package-level func run is declared more than once under ci/auditgate (first at ci/auditgate/probe.go:10), so a later declaration could overwrite the callee the audit-gate os allow list resolves by name (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				rel + `:8: os.Stdin is only allowed as an argument of a call to a package function whose parameter at that position is io.Reader or io.Writer; issue #1049, ADR 0040`,
			},
		},
		{
			// The round-6 review's finding B: a package-level function
			// name declared twice in one package is refused, naming the
			// later declaration, never overwritten.
			name: "a same-package duplicate function name is refused",
			src: `package main

func run() {}
`,
			extra: []auditGateFile{{
				rel: "ci/auditgate/run.go",
				src: []byte(`package main

func run() {}
`),
			}},
			want: []string{
				`ci/auditgate/run.go:3: package-level func run is declared more than once under ci/auditgate (first at ci/auditgate/probe.go:3), so a later declaration could overwrite the callee the audit-gate os allow list resolves by name (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a build constraint alone is refused",
			src: `//go:build linux

package main

func main() {}
`,
			want: []string{
				rel + `:1: build constraint //go:build linux is refused in a non-test file under ci/auditgate, because a build could exclude the file and hide its declarations from the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a +build constraint alone is refused",
			src: `// +build linux

package main

func main() {}
`,
			want: []string{
				rel + `:1: build constraint // +build linux is refused in a non-test file under ci/auditgate, because a build could exclude the file and hide its declarations from the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a GOOS-suffixed file name is refused",
			src:  `package main` + "\n",
			extra: []auditGateFile{{
				rel: "ci/auditgate/main_linux.go",
				src: []byte("package main\n"),
			}},
			want: []string{
				`ci/auditgate/main_linux.go: file name has the GOOS/GOARCH suffix _linux, so the go command could exclude it on another platform and hide its declarations from the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a GOARCH-suffixed file name is refused",
			src:  `package main` + "\n",
			extra: []auditGateFile{{
				rel: "ci/auditgate/sys_amd64.go",
				src: []byte("package main\n"),
			}},
			want: []string{
				`ci/auditgate/sys_amd64.go: file name has the GOOS/GOARCH suffix _amd64, so the go command could exclude it on another platform and hide its declarations from the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a GOOS and GOARCH suffixed file name is refused",
			src:  `package main` + "\n",
			extra: []auditGateFile{{
				rel: "ci/auditgate/sys_windows_arm64.go",
				src: []byte("package main\n"),
			}},
			want: []string{
				`ci/auditgate/sys_windows_arm64.go: file name has the GOOS/GOARCH suffix _windows_arm64, so the go command could exclude it on another platform and hide its declarations from the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a non-main package is refused",
			src:  `package sub` + "\n",
			want: []string{
				rel + `:1: package sub is refused under ci/auditgate: every non-test Go file must be package main directly in ci/auditgate, so the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) sees one package; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a label named like a package function is allowed",
			src: `package main

import "io"

func main() {
run:
	for {
		break run
	}
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
		},
		{
			// The round-6 review's nit N1: pin the const declaration.
			name: "a const declaration shadowing a package function is refused",
			src: `package main

import "io"

func main() {
	const run = 1
	_ = run
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:6: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-6 review's nit N1: pin the type declaration.
			name: "a type declaration shadowing a package function is refused",
			src: `package main

import "io"

func main() {
	type run int
	var _ run
}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:6: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-6 review's nit N1: pin the receiver declaration.
			name: "a receiver shadowing a package function is refused",
			src: `package main

import "io"

type t struct{}

func (run t) m() {}

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:7: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			// The round-6 review's nit N1: pin the named result declaration.
			name: "a named result shadowing a package function is refused",
			src: `package main

import "io"

func f() (run int) { return 0 }

func run(stdin io.Reader, stderr io.Writer) int { return 0 }
`,
			want: []string{
				rel + `:5: declaration of run shadows a package-level function of ci/auditgate, so a local name could stand in for it in a call taking os.Stdin or os.Stderr past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := []auditGateFile{{rel: rel, src: []byte(tt.src)}}
			files = append(files, tt.extra...)
			got, err := auditGateOSProblems(files)
			if err != nil {
				t.Fatalf("auditGateOSProblems(): %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("auditGateOSProblems() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAuditGateDirectFileProblems pins auditGateDirectFileProblems, the pure
// half of TestAuditGateUsesOnlyAllowedOSNames' direct-file check: every file
// under ci/auditgate, test Go files included, sits directly in ci/auditgate.
func TestAuditGateDirectFileProblems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rels []string
		want []string
	}{
		{
			name: "files directly in ci/auditgate are allowed",
			rels: []string{"ci/auditgate/main.go", "ci/auditgate/main_test.go", "ci/auditgate/doc.go"},
		},
		{
			name: "a file in a subdirectory is refused",
			rels: []string{"ci/auditgate/main.go", "ci/auditgate/sub/run.go"},
			want: []string{
				`ci/auditgate/sub/run.go: only files directly in ci/auditgate are allowed; a subdirectory is refused, because the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) checks one package in one directory; issue #1049, ADR 0040`,
			},
		},
		{
			name: "a file in a nested subdirectory is refused",
			rels: []string{"ci/auditgate/a/b/c.go"},
			want: []string{
				`ci/auditgate/a/b/c.go: only files directly in ci/auditgate are allowed; a subdirectory is refused, because the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr) checks one package in one directory; issue #1049, ADR 0040`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tt.want, auditGateDirectFileProblems(tt.rels)); diff != "" {
				t.Errorf("auditGateDirectFileProblems() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestShellgateTypeAssertionProblems pins auditShellgateTypeAssertionProblems:
// a type assertion or type switch in ci/internal/shellgate's non-test files can
// turn an io.Reader or io.Writer value passed by ci/auditgate into an *os.File
// and call its methods with no import (the round-6 auditor's L1). The one
// assertion the leaf carries today, json.go's tok.(string), is a predeclared
// basic concrete type and cannot carry a method: it is allowed. A generic
// function or type, a type declaration that reuses a predeclared type name the
// allow list resolves by name, and a body-less function declaration are refused
// too (round-7 findings F1 and F2).
func TestShellgateTypeAssertionProblems(t *testing.T) {
	t.Parallel()

	const shellgateRel = "ci/internal/shellgate/probe.go"
	tests := []struct {
		name  string
		src   string
		extra []auditGateFile
		want  []string
	}{
		{
			name: "an interface type assertion is refused",
			src: `package shellgate

func g(r any) {
	_ = r.(interface{ Truncate(int64) error; Close() error })
}
`,
			want: []string{
				shellgateRel + `:4: type assertion or type switch is refused in ci/internal/shellgate, because a function taking any can turn an io.Reader or io.Writer value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a type switch is refused",
			src: `package shellgate

func g(r any) {
	switch r.(type) {
	}
}
`,
			want: []string{
				shellgateRel + `:4: type assertion or type switch is refused in ci/internal/shellgate, because a function taking any can turn an io.Reader or io.Writer value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an assertion to a local interface type is refused",
			src: `package shellgate

type closer interface{ Close() error }

func g(r any) { _ = r.(closer) }
`,
			want: []string{
				shellgateRel + `:5: type assertion or type switch is refused in ci/internal/shellgate, because a function taking any can turn an io.Reader or io.Writer value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an assertion to a type parameter is refused",
			src: `package shellgate

func g[T any](r any) { _ = r.(T) }
`,
			want: []string{
				shellgateRel + `:3: generic func g is refused in ci/internal/shellgate, because generic code can carry an io.Reader or io.Writer value back into an *os.File past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
				shellgateRel + `:3: type assertion or type switch is refused in ci/internal/shellgate, because a function taking any can turn an io.Reader or io.Writer value back into an *os.File and call its methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "an assertion to a predeclared concrete type is allowed",
			src: `package shellgate

func g(tok any) {
	_, _ = tok.(string)
}
`,
		},
		{
			name: "a package-level type declaration named string is refused",
			src: `package shellgate

type string interface{ Close() error }

func Leak(r any) error { return r.(string).Close() }
`,
			want: []string{
				shellgateRel + `:3: type declaration string is refused in ci/internal/shellgate, because it reuses a predeclared type name that the type-assertion allow list resolves by name, so the type could carry an *os.File's methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a type alias named bool is refused",
			src: `package shellgate

type bool = interface{ Truncate(int64) error }

func Leak(r any) { r.(bool).Truncate(0) }
`,
			want: []string{
				shellgateRel + `:3: type declaration bool is refused in ci/internal/shellgate, because it reuses a predeclared type name that the type-assertion allow list resolves by name, so the type could carry an *os.File's methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a function-local type declaration named int is refused",
			src: `package shellgate

func Leak(r any) error {
	type int interface{ Close() error }
	return r.(int).Close()
}
`,
			want: []string{
				shellgateRel + `:4: type declaration int is refused in ci/internal/shellgate, because it reuses a predeclared type name that the type-assertion allow list resolves by name, so the type could carry an *os.File's methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a type declaration named any is refused",
			src: `package shellgate

type any interface{ Close() error }
`,
			want: []string{
				shellgateRel + `:3: type declaration any is refused in ci/internal/shellgate, because it reuses a predeclared type name that the type-assertion allow list resolves by name, so the type could carry an *os.File's methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic function with a type parameter named string is refused",
			src: `package shellgate

func LeakTP[string interface{ Close() error }](r any) error { return r.(string).Close() }
`,
			want: []string{
				shellgateRel + `:3: generic func LeakTP is refused in ci/internal/shellgate, because generic code can carry an io.Reader or io.Writer value back into an *os.File past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic function with a type parameter named uint8 is refused",
			src: `package shellgate

func C[uint8 interface{ Close() error }](r any) error { return r.(uint8).Close() }
`,
			want: []string{
				shellgateRel + `:3: generic func C is refused in ci/internal/shellgate, because generic code can carry an io.Reader or io.Writer value back into an *os.File past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a generic type is refused",
			src: `package shellgate

type box[T any] struct{ v T }
`,
			want: []string{
				shellgateRel + `:3: generic type box is refused in ci/internal/shellgate, because generic code can carry an io.Reader or io.Writer value back into an *os.File past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a type declaration of string in another file refuses an assertion to string",
			src: `package shellgate

func Leak(r any) error { return r.(string).Close() }
`,
			extra: []auditGateFile{{
				rel: "ci/internal/shellgate/shadow.go",
				src: []byte(`package shellgate

type string interface{ Close() error }
`),
			}},
			want: []string{
				`ci/internal/shellgate/shadow.go:3: type declaration string is refused in ci/internal/shellgate, because it reuses a predeclared type name that the type-assertion allow list resolves by name, so the type could carry an *os.File's methods past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
		{
			name: "a body-less function declaration is refused",
			src: `package shellgate

func raw()
`,
			want: []string{
				shellgateRel + `:3: func raw has no body; a body-less declaration can be implemented in assembly, cgo or a linked object, past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := []auditGateFile{{rel: shellgateRel, src: []byte(tt.src)}}
			files = append(files, tt.extra...)
			got, err := auditShellgateTypeAssertionProblems(files)
			if err != nil {
				t.Fatalf("auditShellgateTypeAssertionProblems(): %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("auditShellgateTypeAssertionProblems() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestShellgateHasNoRefusedTypeAssertions holds the real ci/internal/shellgate
// tree to auditShellgateTypeAssertionProblems and auditNonGoProblems: its
// non-test files carry no type assertion or type switch that can expose an
// *os.File's methods, no generic function or type, no type declaration reusing
// a predeclared type name and no body-less function, and every file under the
// leaf, recursively, is a .go file. The leaf's one assertion, json.go's
// tok.(string), is to a predeclared concrete type and is allowed (round-6
// auditor's L1; round-7 F1 and F2).
func TestShellgateHasNoRefusedTypeAssertions(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)
	var checked []auditGateFile
	refused, err := walkGoFiles(root, skipDir, func(rel string, src []byte) error {
		if !strings.HasPrefix(rel, "ci/internal/shellgate/") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		checked = append(checked, auditGateFile{rel: rel, src: src})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	for _, p := range refused {
		t.Error(p)
	}
	if len(checked) == 0 {
		t.Fatal("no non-test Go file found under ci/internal/shellgate")
	}
	problems, err := auditShellgateTypeAssertionProblems(checked)
	if err != nil {
		t.Fatalf("auditShellgateTypeAssertionProblems: %v", err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	shellgateFiles, err := auditTreeFiles(root, "ci/internal/shellgate")
	if err != nil {
		t.Fatalf("list ci/internal/shellgate: %v", err)
	}
	for _, p := range auditNonGoProblems(shellgateFiles, "ci/internal/shellgate") {
		t.Error(p)
	}
}

// TestAuditGateNonGoProblems pins auditGateNonGoProblems, the pure half of
// TestAuditGateUsesOnlyAllowedOSNames' non-Go file check: every file under
// ci/auditgate, test Go files included, is a .go file, and the same check for
// ci/internal/shellgate.
func TestAuditGateNonGoProblems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		dir  string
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
		{
			name: "a shellgate assembly file is refused",
			dir:  "ci/internal/shellgate",
			rels: []string{"ci/internal/shellgate/gate.go", "ci/internal/shellgate/leak_arm64.s"},
			want: []string{
				`ci/internal/shellgate/leak_arm64.s: only .go files are allowed under ci/internal/shellgate, because a non-Go file (assembly, cgo or a linked object) can reach the OS past the audit-gate os allow list (os.Exit, os.Stdin, os.Stderr); issue #1049, ADR 0040`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := tt.dir
			if dir == "" {
				dir = "ci/auditgate"
			}
			if diff := cmp.Diff(tt.want, auditNonGoProblems(tt.rels, dir)); diff != "" {
				t.Errorf("auditNonGoProblems() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
