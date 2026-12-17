// Pins how the scheduled audit's Go packages are held (ADR 0040's model-job
// amendment, issue #277; shell-gate amendment, issue #1047): ci/internal/audit,
// the audit's library, ci/auditrun, the launcher the model step runs, and
// ci/auditgate, the shell gate the CLI runs as its PreToolUse hook. Each gets a
// strict depguard rule of named standard packages - an allow list, not $gostd,
// so a standard package nobody thought of is refused until the list names it -
// and each may import one package of the module: audit-library the shared
// launcher ci/internal/claudecode, audit-main the library ci/internal/audit it
// runs (issue #277, round M, AI 8), and audit-gate neither the audit library
// nor ci/internal/claudecode: its decision lives in a pure leaf package, so the
// hook runs no library code beside it.
//
// The publish program's entry point ci/auditpublish and its GitHub side
// ci/auditpublish/internal/github are held the same way (PRD #175 milestone
// 2, ADR 0040, "The publish program's GitHub side"): audit-publish-main may
// import the GitHub side, and audit-publish-github the publish core.
//
// A lax rule names who may import the library: ci/auditrun, the wrapper
// ci/auditexec and the library's own tests, and nobody else (ci/auditgate
// imports its leaf package, never the library). Go's internal rule already
// keeps ci/internal/ out of the product's reach.
//
// The exact entries of each rule are pinned by pinnedDepguardRules in
// depguardpin_test.go, which the commit that edits .golangci.yml updates; this
// file holds the properties those entries have to keep, so a rule rewritten
// entry by entry still has to say the same thing.
package architecture_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// The rule names, package paths and file scopes ADR 0040's model-job amendment gives the
// audit's two packages.
const (
	auditLibraryRule    = "audit-library"
	auditMainRule       = "audit-main"
	auditGateRule       = "audit-gate"
	auditShellgateRule  = "audit-shellgate"
	auditImportersRule  = "audit-library-importers"
	auditLibraryPackage = "github.com/timothymamo/shift2eu/ci/internal/audit"
	auditMainPackage    = "github.com/timothymamo/shift2eu/ci/auditrun"
	auditGatePackage    = "github.com/timothymamo/shift2eu/ci/auditgate"
	shellgatePackage    = "github.com/timothymamo/shift2eu/ci/internal/shellgate"
	claudeCodeLauncher  = "github.com/timothymamo/shift2eu/ci/internal/claudecode"
	auditLibraryScope   = "**/ci/internal/audit/**"
	auditMainScope      = "**/ci/auditrun/**"
	auditGateScope      = "**/ci/auditgate/**"
	auditShellgateScope = "**/ci/internal/shellgate/**"
	allFilesSelector    = "$all"
	// gostdPackage is the allow entry that would admit every standard package.
	gostdPackage = "$gostd"
	// The importer rule's exceptions: the library's own tests, the launcher and
	// the wrapper, which import it.
	notTheLibraryScope = "!**/ci/internal/audit/**"
	notTheMainScope    = "!**/ci/auditrun/**"
	notTheWrapperScope = "!**/ci/auditexec/**"
)

// The rule names, package paths and file scopes of the publish program's
// entry point and GitHub side (PRD #175 milestone 2, ADR 0040, "The publish
// program's GitHub side").
const (
	auditPublishGitHubRule    = "audit-publish-github"
	auditPublishMainRule      = "audit-publish-main"
	auditPublishGitHubPackage = "github.com/timothymamo/shift2eu/ci/auditpublish/internal/github"
	auditPublishMainPackage   = "github.com/timothymamo/shift2eu/ci/auditpublish"
	auditPublishCorePackage   = "github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
	auditPublishGitHubScope   = "**/ci/auditpublish/internal/github/**"
	auditPublishMainScope     = "**/ci/auditpublish/**"
)

// TestAuditPackagesAreHeldByStrictRules pins the two strict rules: each names
// the packages of the audit's own imports one by one, admits no $gostd, denies
// what would put the audit's decisions in code nobody reviewed, and lets each
// package reach what it runs with - the library the shared Claude Code launcher,
// the launcher the library. The library imports os/exec on purpose, to run the
// wrapper and the CLI, so it is no package of the refused list.
func TestAuditPackagesAreHeldByStrictRules(t *testing.T) {
	t.Parallel()

	rules, err := check.DepguardRules(readRepositoryFile(t, ".golangci.yml"))
	if err != nil {
		t.Fatalf("DepguardRules(.golangci.yml): %v", err)
	}

	cases := []struct {
		name string
		// scope is the packages pattern the rule holds.
		scope string
		// held is the package that pattern holds: the one the rule is about, and
		// the one a failure names.
		held string
		// wantAllowed is the package of the module the rule has to allow.
		wantAllowed string
		// why says what wantAllowed is, so a failure names the package the rule
		// is missing (issue #277, round J nit 7).
		why string
		// extraDenied are packages the rule must not allow beside the common
		// refused list.
		extraDenied []string
		// forbidden are packages the rule must not allow at all, its own allow
		// list having no entry for them.
		forbidden []string
	}{
		{
			name:        auditLibraryRule,
			scope:       auditLibraryScope,
			held:        auditLibraryPackage,
			wantAllowed: claudeCodeLauncher,
			why:         "the shared launcher of the CLI the audit runs",
		},
		{
			name:        auditMainRule,
			scope:       auditMainScope,
			held:        auditMainPackage,
			wantAllowed: auditLibraryPackage,
			why:         "the audit's library, whose preflight and run the launcher calls",
		},
		{
			name:        auditGateRule,
			scope:       auditGateScope,
			held:        auditGatePackage,
			wantAllowed: shellgatePackage,
			why:         "the shell gate's decision lives in a pure leaf package, which the gate calls",
			extraDenied: []string{"os/exec", "net"},
			forbidden:   []string{auditLibraryPackage, claudeCodeLauncher},
		},
		{
			name:        auditShellgateRule,
			scope:       auditShellgateScope,
			held:        shellgatePackage,
			why:         "the shell gate's decision is a pure leaf with no package of the module",
			extraDenied: []string{"os", "syscall", "net"},
			forbidden:   []string{auditLibraryPackage, claudeCodeLauncher},
		},
		{
			name:        auditPublishGitHubRule,
			scope:       auditPublishGitHubScope,
			held:        auditPublishGitHubPackage,
			wantAllowed: auditPublishCorePackage,
			why:         "the publish core, whose texts the GitHub side files",
		},
		{
			name:        auditPublishMainRule,
			scope:       auditPublishMainScope,
			held:        auditPublishMainPackage,
			wantAllowed: auditPublishGitHubPackage,
			why:         "the publish program's GitHub side, which the entry point runs",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rule := auditRuleNamed(t, rules, tc.name)

			if rule.ListMode != "strict" {
				t.Errorf("the depguard rule %s has list-mode %q, want strict: an allow list says what %s may import, so a package added to the standard library later is refused until the list names it", tc.name, rule.ListMode, tc.held)
			}

			if !slices.Contains(rule.Files, tc.scope) {
				t.Errorf("the depguard rule %s holds %v, want it to hold %q: the rule is what keeps %s to its own list", tc.name, rule.Files, tc.scope, tc.held)
			}

			allows := allowsPackages(rule.Allow)

			if slices.Contains(rule.Allow, gostdPackage) {
				t.Errorf("the depguard rule %s allows $gostd, which admits every standard package; name the packages %s imports today, each ending in $", tc.name, tc.held)
			}

			for _, entry := range rule.Allow {
				if !strings.HasSuffix(entry, "$") && entry != gostdPackage {
					t.Errorf("the depguard rule %s allows %q, which is a prefix of a package path; name the package exactly, ending in $", tc.name, entry)
				}
			}

			if tc.wantAllowed != "" && !allows(tc.wantAllowed) {
				t.Errorf("the depguard rule %s does not allow %s, %s: the rule is what keeps %s to the packages its own list names (ADR 0040)", tc.name, tc.wantAllowed, tc.why, tc.held)
			}

			// The audit's containment is what these packages hold: a raw system
			// call, a pointer taken apart or a library loaded into the process
			// would put the audit's decisions in code nobody reviewed.
			for _, denied := range []string{"syscall", "unsafe", "plugin", "runtime/cgo"} {
				if allows(denied) {
					t.Errorf("the depguard rule %s allows %s, which %s may not import", tc.name, denied, tc.held)
				}
			}

			for _, denied := range tc.extraDenied {
				if allows(denied) {
					t.Errorf("the depguard rule %s allows %s, which %s may not import (issue #1047, ADR 0040)", tc.name, denied, tc.held)
				}
			}

			for _, forbidden := range tc.forbidden {
				if allows(forbidden) {
					t.Errorf("the depguard rule %s allows %s, which %s may not import: the shell gate imports neither the audit's library nor the shared Claude Code launcher (issue #1047, ADR 0040)", tc.name, forbidden, tc.held)
				}
			}
		})
	}
}

// TestAuditLibraryImportersAreNamed pins the lax rule around the audit's
// library: it denies the library everywhere, the library's own tests, the
// launcher and the wrapper excepted (ci/auditgate imports its own leaf package,
// never the library), so no other package of ci/ can borrow the audit's checks
// and run them under its own rules.
func TestAuditLibraryImportersAreNamed(t *testing.T) {
	t.Parallel()

	rules, err := check.DepguardRules(readRepositoryFile(t, ".golangci.yml"))
	if err != nil {
		t.Fatalf("DepguardRules(.golangci.yml): %v", err)
	}

	rule := auditRuleNamed(t, rules, auditImportersRule)

	denied := false

	for _, pkg := range rule.Deny {
		if strings.TrimSuffix(pkg, "$") == auditLibraryPackage {
			denied = true
		}
	}

	if !denied {
		t.Errorf("the depguard rule %s denies %v, want it to deny %s: only ci/auditrun and ci/auditexec import the audit's library, and ci/auditgate imports its own leaf package instead (ADR 0040, issue #1047)", auditImportersRule, rule.Deny, auditLibraryPackage)
	}

	if !slices.Contains(rule.Files, allFilesSelector) {
		t.Errorf("the depguard rule %s holds %v, want it to start from %s: the rule is about every file, the exceptions aside", auditImportersRule, rule.Files, allFilesSelector)
	}

	for _, scope := range []string{notTheLibraryScope, notTheMainScope, notTheWrapperScope} {
		if !slices.Contains(rule.Files, scope) {
			t.Errorf("the depguard rule %s holds %v, want it to except %s: that package imports the audit's library (ADR 0040)", auditImportersRule, rule.Files, scope)
		}
	}
}

// auditRuleNamed returns the named rule of rules, and fails the test when the
// document holds none: a rule that went missing leaves a package unheld.
func auditRuleNamed(t *testing.T, rules []check.DepguardRule, name string) check.DepguardRule {
	t.Helper()

	for _, rule := range rules {
		if rule.Name == name {
			return rule
		}
	}

	t.Fatalf(".golangci.yml holds no depguard rule %s, which ADR 0040 gives the audit's packages (\"How Claude Code runs in the model job\", \"The publish program's GitHub side\")", name)

	return check.DepguardRule{}
}

// TestTheAuditsLibraryImportsTheSharedLauncher pins the other half of how the
// audit reaches the CLI: ci/internal/claudecode's own importer rule names the
// audit's library, its one caller since the AI reviewer's library went with
// ci/aireview (issue #949), so the audit's import is not refused and no other
// package may make it.
func TestTheAuditsLibraryImportsTheSharedLauncher(t *testing.T) {
	t.Parallel()

	rules, err := check.DepguardRules(readRepositoryFile(t, ".golangci.yml"))
	if err != nil {
		t.Fatalf("DepguardRules(.golangci.yml): %v", err)
	}

	const launcherImportersRule = "claude-code-launcher-importers"

	rule := auditRuleNamed(t, rules, launcherImportersRule)

	if !slices.Contains(rule.Files, notTheLibraryScope) {
		t.Errorf("the depguard rule %s holds %v, want it to except %s: the audit's library is the launcher's caller (ADR 0040)", launcherImportersRule, rule.Files, notTheLibraryScope)
	}
}

// TestAuditGateLinksNoProcessNetworkOrAuditLibrary pins the shell gate's
// transitive dependency closure (issue #1047, auditor L1): depguard refuses
// only the gate package's direct imports, so this lists everything the program
// is built from. The gate runs unsandboxed as Claude Code's PreToolUse hook
// with the CLI's environment, so its tree reaches no process starter, no
// network package, the shared CLI launcher nor the audit library itself (the
// gate's decision belongs in a pure leaf package, which this test does not
// name).
func TestAuditGateLinksNoProcessNetworkOrAuditLibrary(t *testing.T) {
	t.Parallel()

	root := repositoryRoot(t)
	deps := goListImportPaths(t, root, "list", "-deps", "--", "./ci/auditgate")
	if len(deps) == 0 {
		t.Fatal("go list -deps ./ci/auditgate listed no package, so this check would hold nothing")
	}

	for _, dep := range deps {
		for _, refused := range []string{"os/exec", "net", claudeCodeLauncher, auditLibraryPackage} {
			if dep == refused || (refused == "net" && strings.HasPrefix(dep, "net/")) {
				t.Errorf("go list -deps ./ci/auditgate reaches %s, want none of os/exec, net, %s or %s: the gate is Claude Code's unsandboxed PreToolUse hook, so its build reaches neither a process starter, a network package nor the audit library (issue #1047, ADR 0040)", dep, claudeCodeLauncher, auditLibraryPackage)
			}
		}
	}
}

// allowsPackages returns whether a rule with the allow entries admits pkg, as
// depguard reads them: an entry ending in $ is exact, and any other is a prefix.
func allowsPackages(allow []string) func(pkg string) bool {
	return func(pkg string) bool {
		for _, entry := range allow {
			if exact, ok := strings.CutSuffix(entry, "$"); ok {
				if exact == pkg {
					return true
				}

				continue
			}

			if strings.HasPrefix(pkg, entry) {
				return true
			}
		}

		return false
	}
}
