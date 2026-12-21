package lint_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// forbidigoTags are the tags of forbidigo's groups whose exclusion rules
// TestForbidigoExclusionsDropOneGroup pins entry by entry, each of which starts
// the msg of every entry in its group (.golangci.yml,
// linters.settings.forbidigo). The tags of the two composition-root groups,
// compositionRootTags, are pinned by what their rules select instead of by the
// text of a path regexp, in TestCompositionRootExclusions.
var forbidigoTags = []string{
	"cloud-read-only",
	"domain-is-pure",
	testutilNoEnvTag,
	cliNoEnvOrProcessTag,
	inventoryFileNoEnvTag,
	e2eNoEnvTag,
	testsNoProcessStateTag,
	claudeCodeLauncherEnvTag,
	claudeCodeLauncherOneProcessTag,
	siteBuilderEnvTag,
	inventoryScriptsEnvTag,
	pdfuaCheckEnvTag,
	claudeCodePinEnvTag,
	aiReviewCallEnvTag,
	siteCheckEnvTag,
	auditExecEnvTag,
	auditRunEnvTag,
	auditLibraryEnvTag,
	auditPublishMainEnvTag,
	auditPublishGitHubEnvTag,
	siteDeployEnvTag,
	auditGateEnvTag,
	auditGateOSFileTag,
}

// auditGateEnvTag is the tag of the audit shell gate's environment group
// (issue #1047, ADR 0040's shell-gate amendment), which has no exception.
const auditGateEnvTag = "audit-gate-env"

// auditGateOSFileTag is the tag of the audit shell gate's os.File group (issue
// #1063, ADR 0040's shell-gate amendment), which holds under ci/auditgate/ and
// ci/internal/shellgate/ and has no exception.
const auditGateOSFileTag = "audit-gate-os-file"

// auditPublishMainEnvTag is the tag of the audit publish entry point's
// environment group (PRD #175 milestone 2, ADR 0040), and
// auditPublishLookupEnvMsg the msg of its one entry with an exception: the
// os.LookupEnv ci/auditpublish/main.go passes to run.
const (
	auditPublishMainEnvTag   = "audit-publish-main-env"
	auditPublishLookupEnvMsg = "audit-publish-main-env: os.LookupEnv is used in ci/auditpublish/main.go only, passed to run (ADR 0040); a test passes a lookup function of its own"
)

// auditPublishGitHubEnvTag is the tag of the audit publish library's
// environment group (PRD #175 milestone 2, ADR 0040), and
// auditPublishEnvironMsg the msg of its one entry with an exception: the
// os.Environ with which the fakes in fake_test.go record the environment the
// library gave them.
const (
	auditPublishGitHubEnvTag = "audit-publish-github-env"
	auditPublishEnvironMsg   = "audit-publish-github-env: os.Environ is used in fake_test.go only, where the fake gh and gitleaks record the environment the library gave them (ADR 0040)"
)

// siteDeployEnvTag is the tag of the site deploy program's environment group
// (PRD #297 milestone 3), and siteDeployLookupEnvMsg and siteDeployExecMsg the
// msgs of its two entries with an exception: the os.LookupEnv ci/sitedeploy/
// main.go passes to environment, and package os/exec, with which
// ci/sitedeploy/internal/deploy/livepage_test.go builds the real site bundle
// offline (issue #514), in that file alone.
const (
	siteDeployEnvTag       = "site-deploy-env"
	siteDeployLookupEnvMsg = "site-deploy-env: os.LookupEnv is used in ci/sitedeploy/main.go only, passed to environment (PRD #297); a test passes a lookup function of its own"
	siteDeployExecMsg      = "site-deploy-env: os/exec is used in ci/sitedeploy/internal/deploy/livepage_test.go only, to build the real bundle offline (issue #514)"
)

// auditLibraryEnvTag is the tag of the audit library's environment group (issue
// #277, ADR 0040's model-job amendment), which refuses the environment reads, the home,
// config and cache lookups and os.ExpandEnv in ci/internal/audit's production
// files. The library starts bwrap and sudo, so its entries name no process
// start and the group needs no exception.
const auditLibraryEnvTag = "audit-library-env"

// auditRunEnvTag is the tag of the audit launcher's environment group (issue
// #277, ADR 0040's model-job amendment), and auditRunLookupEnvMsg the msg of its one
// entry with an exception: the os.LookupEnv ci/auditrun/main.go passes to run.
const (
	auditRunEnvTag       = "audit-run-env"
	auditRunLookupEnvMsg = "audit-run-env: os.LookupEnv is used in ci/auditrun/main.go only, passed to run (ADR 0040); a test passes a lookup function of its own"
)

// auditExecEnvTag is the tag of the audit command wrapper's environment group
// (issue #277, ADR 0040's model-job amendment), and auditExecExecMsg the msg of its one
// entry with an exception: the syscall.Exec ci/auditexec/main.go passes to run.
const (
	auditExecEnvTag  = "audit-exec-env"
	auditExecExecMsg = "audit-exec-env: syscall.Exec is used in ci/auditexec/main.go only, passed to run (ADR 0040); a test passes a fake exec of its own"
)

// auditExecChdirMsg is the msg with which the tests-no-process-state group
// refuses os.Chdir, the call ci/auditexec/main.go passes to run (issue #277,
// round G, ADR 0040's model-job amendment). That entry matches every call named Chdir,
// whatever it is called on, so the group's fourth exclusion rule drops that entry
// in that one file and no other file, and testsprocessstate_test.go's
// processStateCallException keeps the drop to the one expression.
const auditExecChdirMsg = "tests-no-process-state: a test changes no environment variable and no working directory, which every test of the process shares; pass the value to the code under test through a fake or a parameter (CLAUDE.md rule 3)"

// siteBuilderEnvTag is the tag of the site builder's environment group (PRD
// #297 milestone 2).
const siteBuilderEnvTag = "site-builder-env"

// inventoryScriptsEnvTag is the tag of the environment group of the inventory
// scripts' generator and its guide library (PRD #828, ADR 0056).
const inventoryScriptsEnvTag = "inventory-scripts-env"

// pdfuaCheckEnvTag is the tag of the environment group of the PDF/UA check
// and its ratchet library (PRD #891 milestone 1, ADR 0058).
const pdfuaCheckEnvTag = "pdfua-check-env"

// claudeCodePinEnvTag is the tag of the Claude Code pin check's environment
// group (issue #276).
const claudeCodePinEnvTag = "claude-code-pin-env"

// aiReviewCallEnvTag is the tag of the called AI review workflow check's
// environment group (issue #1000).
const aiReviewCallEnvTag = "ai-review-call-env"

// siteCheckEnvTag is the tag of the live site check's environment group (PRD
// #297 milestone 3).
const siteCheckEnvTag = "site-check-env"

// claudeCodeLauncherEnvTag is the tag of the Claude Code launcher's environment
// group (issue #277), named ai-reviewer-env until the AI reviewer moved to
// agent-ci (issue #949). It has no exception.
const claudeCodeLauncherEnvTag = "claude-code-launcher-env"

// exclusionRule is one rule of linters.exclusions.rules in .golangci.yml.
type exclusionRule struct {
	line    int               // of its first key
	fields  map[string]string // each scalar key, unquoted
	linters []string          // nil when the rule names no linters
}

// TestForbidigoExclusionsDropOneGroup checks every rule of
// linters.exclusions.rules that drops forbidigo issues, read from
// .golangci.yml, offline and without golangci-lint. Such a rule names
// forbidigo alone, and its text is a text of one group, so it matches the quoted
// msg at the end of an issue and cannot drop another group's issue on a call
// that passes the tag as a string: either the group's whole form,
// 'because "<tag>: [^"]*"$', or the narrower form that instantiates it with the
// msg of one entry, which drops that entry's issues only. The rules of every
// group pinned here are pinned exactly, so a new group states its own: the
// cloud-read-only group has none, and the domain-is-pure group exactly two,
// one for every path outside internal/domain/ and one for every _test.go file.
// The composition-root groups are pinned by what their rules select:
// TestCompositionRootExclusions. A rule that names no linters would drop
// forbidigo issues too, so every rule names its linters.
func TestForbidigoExclusionsDropOneGroup(t *testing.T) {
	t.Parallel()

	got := map[string][]map[string]string{}
	for _, tag := range forbidigoTags {
		got[tag] = nil
	}
	root := moduleRoot(t)
	for _, r := range exclusionRules(t, root) {
		if r.linters == nil {
			t.Errorf(".golangci.yml:%d: an exclusion rule with no linters drops every linter's issues, forbidigo's included; name its linters", r.line)
			continue
		}
		if !slices.Contains(r.linters, "forbidigo") {
			continue
		}
		if len(r.linters) != 1 {
			t.Errorf(".golangci.yml:%d: an exclusion rule for forbidigo names linters %q; give forbidigo a rule of its own", r.line, r.linters)
			continue
		}
		text := r.fields["text"]
		tag, ok := groupOfText(t, root, text)
		if !ok {
			t.Errorf(".golangci.yml:%d: forbidigo exclusion text %q; want a text of a group of %q, either 'because \"<tag>: [^\"]*\"$' or that text with one entry's msg in place of [^\"]*",
				r.line, text, slices.Concat(forbidigoTags, compositionRootTags))
			continue
		}
		if slices.Contains(compositionRootTags, tag) {
			continue // TestCompositionRootExclusions pins its scope and its one exception
		}
		got[tag] = append(got[tag], r.fields)
	}

	domainIsPure := `because "domain-is-pure: [^"]*"$`
	want := map[string][]map[string]string{
		"cloud-read-only": nil,
		"domain-is-pure": {
			{"path-except": `^internal/domain/`, "text": domainIsPure},
			{"path": `_test\.go$`, "text": domainIsPure},
		},
		// The helpers every test shares (issue #144): one rule, for every path
		// outside internal/testutil/, so the group holds where the helpers are
		// and nowhere else.
		testutilNoEnvTag: {
			{"path-except": `^internal/testutil/`, "text": groupText(testutilNoEnvTag)},
		},
		// The CLI's production code (issue #152): one rule, for every path
		// outside internal/cli/, so the group holds where the CLI is and
		// nowhere else. The roots' own groups take over under cmd/.
		cliNoEnvOrProcessTag: {
			{"path-except": `^internal/cli/`, "text": groupText(cliNoEnvOrProcessTag)},
		},
		// The inventory-file reader (issue #152): one rule, for every path
		// outside internal/adapter/source/inventoryfile/, so the group holds
		// where the reader is and nowhere else. It holds the reader's
		// _test.go files too, as cli-no-env-or-process holds the CLI's.
		inventoryFileNoEnvTag: {
			{"path-except": `^internal/adapter/source/inventoryfile/`, "text": groupText(inventoryFileNoEnvTag)},
		},
		// The e2e tier (issue #167): one rule, for every path outside
		// test/e2e/, so the group holds there and nowhere else, _test.go
		// files included.
		e2eNoEnvTag: {
			{"path-except": `^test/e2e/`, "text": groupText(e2eNoEnvTag)},
		},
		// Every test that belongs to this project (issue #153): one rule, for
		// the two test binaries that deliberately set the go command's own
		// variables (GOCACHE, GOFLAGS, HOME) to run it in a known environment.
		// The group holds for every other path, the adapters' and the domain's
		// tests and the e2e ones included, so a future source adapter test that
		// sets AWS_PROFILE is refused rather than left to review.
		testsNoProcessStateTag: {
			{"path": `^test/(?:lint|architecture)/`, "text": groupText(testsNoProcessStateTag)},
			// The one call-level exception (the audit's command wrapper, issue
			// #277 round G, ADR 0040's model-job amendment): os.Chdir, which
			// ci/auditexec/main.go passes to run to change into the audit's work
			// directory before the exec. The group's entry matches every Chdir,
			// so the text is that entry's msg and the path is that one file, the
			// same shape as audit-exec-env's syscall.Exec exception.
			{"path": `^ci/auditexec/main\.go$`, "text": narrowedTextOf(auditExecChdirMsg)},
		},
		// The Claude Code launcher of the scheduled audit (issue #277): one rule
		// for every path outside ci/internal/claudecode/, so the group holds
		// there and nowhere else, _test.go files included.
		claudeCodeLauncherEnvTag: {
			{"path-except": `^ci/internal/claudecode/`, "text": groupText(claudeCodeLauncherEnvTag)},
		},
		// The launcher runs the one Claude Code CLI call with
		// exec.CommandContext, writes the system prompt to a temporary file and
		// removes the directories it made, and reads no file. Two rules scope
		// the group to its non-test files: one drops it in its _test.go files,
		// which read and run what they test the way a test does, and one
		// outside the launcher.
		claudeCodeLauncherOneProcessTag: {
			{"path": `^ci/internal/claudecode/.*_test\.go$`, "text": groupText(claudeCodeLauncherOneProcessTag)},
			{"path-except": `^ci/internal/claudecode/`, "text": groupText(claudeCodeLauncherOneProcessTag)},
		},
		// The site's builder (PRD #297 milestone 2): one rule for every path
		// outside ci/sitebuild/, so the group holds there and nowhere else,
		// _test.go files included.
		siteBuilderEnvTag: {
			{"path-except": `^ci/sitebuild/`, "text": groupText(siteBuilderEnvTag)},
		},
		// The inventory scripts' generator and its guide library (PRD #828):
		// one rule for every path outside ci/inventoryscripts/ and
		// ci/internal/inventoryguide/, so the group holds there and nowhere
		// else, _test.go files included.
		inventoryScriptsEnvTag: {
			{"path-except": `^ci/(?:inventoryscripts|internal/inventoryguide)/`, "text": groupText(inventoryScriptsEnvTag)},
		},
		// The PDF/UA check and its ratchet library (PRD #891 milestone 1):
		// one rule for every path outside ci/pdfuacheck/, so the group holds
		// there and nowhere else, _test.go files included.
		pdfuaCheckEnvTag: {
			{"path-except": `^ci/pdfuacheck/`, "text": groupText(pdfuaCheckEnvTag)},
		},
		// The Claude Code pin check (issue #276): one rule for every path
		// outside ci/claudecodepin/, so the group holds there and nowhere else,
		// _test.go files included.
		claudeCodePinEnvTag: {
			{"path-except": `^ci/claudecodepin/`, "text": groupText(claudeCodePinEnvTag)},
		},
		// The called AI review workflow check (issue #1000): one rule for every
		// path outside ci/aireviewcall/, so the group holds there and nowhere
		// else, _test.go files included.
		aiReviewCallEnvTag: {
			{"path-except": `^ci/aireviewcall/`, "text": groupText(aiReviewCallEnvTag)},
		},
		// The live site check (PRD #297 milestone 3): one rule for every path
		// outside ci/sitecheck/, so the group holds there and nowhere else,
		// _test.go files included.
		siteCheckEnvTag: {
			{"path-except": `^ci/sitecheck/`, "text": groupText(siteCheckEnvTag)},
		},
		// The audit's command wrapper (issue #277, ADR 0040's model-job amendment): one
		// rule for every path outside ci/auditexec/, so the group holds there
		// and nowhere else, _test.go files included, and the one exception, the
		// syscall.Exec entry's msg alone, in ci/auditexec/main.go alone.
		auditExecEnvTag: {
			{"path-except": `^ci/auditexec/`, "text": groupText(auditExecEnvTag)},
			{"path": `^ci/auditexec/main\.go$`, "text": narrowedTextOf(auditExecExecMsg)},
		},
		// The audit's shell gate (issue #1047, ADR 0040's shell-gate
		// amendment): one rule for every path outside ci/auditgate/, so the
		// group holds there and nowhere else, _test.go files included, with no
		// exception.
		auditGateEnvTag: {
			{"path-except": `^ci/auditgate/`, "text": groupText(auditGateEnvTag)},
		},
		// The audit's shell gate and its decision leaf (issue #1063, ADR 0040's
		// shell-gate amendment): one rule for every path outside ci/auditgate/
		// and ci/internal/shellgate/, so the group holds there and nowhere else,
		// _test.go files included, with no exception.
		auditGateOSFileTag: {
			{"path-except": `^ci/(?:auditgate|internal/shellgate)/`, "text": groupText(auditGateOSFileTag)},
		},
		// The audit's launcher (issue #277, ADR 0040's model-job amendment): one rule for
		// every path outside ci/auditrun/, so the group holds there and nowhere
		// else, _test.go files included, and the one exception, the
		// os.LookupEnv entry's msg alone, in ci/auditrun/main.go alone.
		auditRunEnvTag: {
			{"path-except": `^ci/auditrun/`, "text": groupText(auditRunEnvTag)},
			{"path": `^ci/auditrun/main\.go$`, "text": narrowedTextOf(auditRunLookupEnvMsg)},
		},
		// The site deploy program (PRD #297 milestone 3): one rule for every
		// path outside ci/sitedeploy/, so the group holds there and nowhere
		// else, _test.go files included, and two exceptions, each the msg of
		// one entry alone: os.LookupEnv, which ci/sitedeploy/main.go passes to
		// environment, in that file alone, and package os/exec, with which
		// ci/sitedeploy/internal/deploy/livepage_test.go builds the real site
		// bundle (issue #514), in that file alone.
		siteDeployEnvTag: {
			{"path-except": `^ci/sitedeploy/`, "text": groupText(siteDeployEnvTag)},
			{"path": `^ci/sitedeploy/main\.go$`, "text": narrowedTextOf(siteDeployLookupEnvMsg)},
			{"path": `^ci/sitedeploy/internal/deploy/livepage_test\.go$`, "text": narrowedTextOf(siteDeployExecMsg)},
		},
		// The audit's library (issue #277, ADR 0040's model-job amendment): one rule for
		// every path outside ci/internal/audit/, so the group holds there and
		// nowhere else, _test.go files included. The library reads no
		// environment variable at all - the caller hands it what it read - and
		// its entries name no process start, so the group has no exception:
		// bwrap and sudo stay what the library starts. The one place of the
		// audit that may read a variable is ci/auditrun/main.go, whose
		// os.LookupEnv audit-run-env states as its own exception.
		auditLibraryEnvTag: {
			{"path-except": `^ci/internal/audit/`, "text": groupText(auditLibraryEnvTag)},
		},
		// The audit's publish entry point (PRD #175 milestone 2, ADR 0040): the
		// files of ci/auditpublish/ outside its internal/ tree, _test.go files
		// included, and the one exception, the os.LookupEnv entry's msg alone,
		// in ci/auditpublish/main.go alone.
		auditPublishMainEnvTag: {
			{"path-except": `^ci/auditpublish/`, "text": groupText(auditPublishMainEnvTag)},
			{"path": `^ci/auditpublish/internal/`, "text": groupText(auditPublishMainEnvTag)},
			{"path": `^ci/auditpublish/main\.go$`, "text": narrowedTextOf(auditPublishLookupEnvMsg)},
		},
		// The audit's publish library (PRD #175 milestone 2, ADR 0040): every
		// file under ci/auditpublish/internal/github/, _test.go files included,
		// and the one exception, the os.Environ entry's msg alone, in
		// fake_test.go alone.
		auditPublishGitHubEnvTag: {
			{"path-except": `^ci/auditpublish/internal/github/`, "text": groupText(auditPublishGitHubEnvTag)},
			{"path": `^ci/auditpublish/internal/github/fake_test\.go$`, "text": narrowedTextOf(auditPublishEnvironMsg)},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the forbidigo exclusion rules of .golangci.yml, by group (-want +got):\n%s", diff)
	}
}

// groupOfText returns the tag whose exclusion text text is, in either form the
// group's rules may have: groupText(tag), the group's whole form, or narrowedText
// with the msg of one entry of the group (narrowedTextOf), the single exception a
// group may state for one function in one file (TestCompositionRootExclusions).
//
// A narrower text is no group's unless it drops exactly one entry's issue of the
// group: a body such as .* drops every entry's, and would be classified as an
// exception while it allows the whole group.
func groupOfText(t *testing.T, root, text string) (string, bool) {
	t.Helper()

	tags := slices.Concat(forbidigoTags, compositionRootTags)
	for _, tag := range tags {
		if text == groupText(tag) {
			return tag, true
		}
	}
	m := narrowedText.FindStringSubmatch(text)
	if m == nil || !slices.Contains(tags, m[1]) {
		return "", false
	}
	narrowed, err := regexp.Compile(text)
	if err != nil {
		return "", false
	}
	matched := 0
	for _, e := range forbidigoEntries(t, root) {
		if !strings.HasPrefix(e.msg, m[1]+": ") {
			continue
		}
		if narrowed.MatchString(issueText("name", e.msg)) {
			matched++
		}
	}
	return m[1], matched == 1
}

// narrowedTextOf returns the exclusion text that drops the issue of the entry
// with msg alone: the group's text with msg, regex-escaped, in place of [^"]*.
func narrowedTextOf(msg string) string {
	return `because "` + regexp.QuoteMeta(msg) + `"$`
}

// groupText returns the exclusion text that drops every issue of the group with
// tag: the documented form, which matches the quoted msg at the end of an issue.
func groupText(tag string) string {
	return `because "` + tag + `: [^"]*"$`
}

// narrowedText matches an exclusion text that names one entry's msg in place of a
// group's whole text, and captures the group's tag.
var narrowedText = regexp.MustCompile(`^because "([^":]+): [^"]*"\$$`)

// exclusionRules reads linters.exclusions.rules from .golangci.yml under root
// through parseExclusionRules, and fails the test when the file holds no rule.
func exclusionRules(t *testing.T, root string) []exclusionRule {
	t.Helper()

	config, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := parseExclusionRules(config)
	if err != nil {
		t.Fatalf("read .golangci.yml: %v", err)
	}
	if len(rules) == 0 {
		t.Fatal(".golangci.yml holds no exclusion rule")
	}
	return rules
}

// parseExclusionRules reads linters.exclusions.rules from doc, a whole
// .golangci.yml, with the shared line reader of test/internal/yamlread, which
// refuses what it does not follow rather than guess at it: every rule is a
// block mapping of plain keys, each key's value one scalar on its line but
// linters, a list of linter names in flow ([a, b]) or block (- a) form. A rule
// written another way is an error, so it is never silently skipped.
func parseExclusionRules(doc []byte) ([]exclusionRule, error) {
	lines, err := yamlread.SplitLines(doc)
	if err != nil {
		return nil, err
	}
	block, err := yamlread.Walk(lines, "linters", "exclusions", "rules")
	if err != nil {
		return nil, err
	}
	items, err := yamlread.Sequence(block)
	if err != nil {
		return nil, fmt.Errorf("linters: exclusions: rules: %w", err)
	}

	rules := make([]exclusionRule, 0, len(items))
	for _, it := range items {
		r, err := exclusionRuleOf(it)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	return rules, nil
}

// exclusionRuleOf reads one entry of linters.exclusions.rules.
func exclusionRuleOf(it yamlread.Item) (exclusionRule, error) {
	entries, err := yamlread.Mapping(it.Lines)
	if err != nil {
		return exclusionRule{}, fmt.Errorf("line %d: an exclusion rule test/lint cannot read: %w", it.Num, err)
	}
	if len(entries) == 0 {
		return exclusionRule{}, fmt.Errorf("line %d: an empty exclusion rule", it.Num)
	}

	r := exclusionRule{line: it.Num, fields: map[string]string{}}
	for _, e := range entries {
		if e.Key == "linters" {
			linters, err := yamlread.List(e)
			if err != nil {
				return exclusionRule{}, fmt.Errorf("line %d: exclusion rule linters: %w", e.Num, err)
			}
			// An empty list names no linter, so it drops every linter's
			// issues, as a rule with no linters key does.
			if len(linters) > 0 {
				r.linters = linters
			}
			continue
		}
		value, err := yamlread.Single(e)
		if err != nil {
			return exclusionRule{}, fmt.Errorf("line %d: an exclusion rule key test/lint cannot read: %w", e.Num, err)
		}
		r.fields[e.Key] = value
	}
	return r, nil
}

// exclusionDoc returns a .golangci.yml whose linters.exclusions.rules hold the
// lines rules, each already indented under the rules key: the keys
// parseExclusionRules walks, so a case of TestParseExclusionRules below holds
// nothing but the rules it is about. Its first rule starts on line 4.
func exclusionDoc(rules string) string {
	return "linters:\n  exclusions:\n    rules:\n" + rules
}

// exclusionDocTrailingKeys closes the rules block with a top-level key of its
// own. A case whose one rule is a key with no value at all needs it: a rules
// key with no entry below it is a document no caller accepts, so without a key
// after the rules there would be nothing to read the empty entry from.
const exclusionDocTrailingKeys = "\nissues:\n  max-issues-per-linter: 0\n"

// TestParseExclusionRules pins parseExclusionRules, the seam that reads
// linters.exclusions.rules from .golangci.yml: exclusionRules reads the file
// and hands the document to it, so a rule no test reads from disk is still
// read here.
//
// golangci-lint matches a rule that names no linter against every linter, so an
// empty linters list must never be read as "not a forbidigo rule". It is read
// as a rule that names no linter (nil linters), not as an error: the reader
// says what the document says, and TestForbidigoExclusionsDropOneGroup is what
// rejects such a rule, with a message that says why.
//
// Every other way of writing a rule that this reader does not follow is an
// error rather than a guess, so a rule is never silently skipped: a repeated
// key, an upper-case key, a block scalar, a double-quoted text with an escape,
// an anchor or an alias, a single-quoted text that doubles a quote to escape
// it (which YAML would unescape, and this reader refuses to decode), and a
// closing bracket inside a comment, which a comment swallows.
func TestParseExclusionRules(t *testing.T) {
	t.Parallel()

	// ruleLine is the line of the one rule of a document exclusionDoc builds.
	const ruleLine = 4

	tests := []struct {
		name    string
		config  string
		want    []exclusionRule
		wantErr bool
	}{
		{
			name:   "a linters list in block form names its one linter",
			config: exclusionDoc("      - linters:\n          - forbidigo\n"),
			want: []exclusionRule{{
				line:    ruleLine,
				fields:  map[string]string{},
				linters: []string{"forbidigo"},
			}},
		},
		{
			name:   "a linters list in flow form names every linter in it, in order",
			config: exclusionDoc("      - linters: [forbidigo, gosec]\n"),
			want: []exclusionRule{{
				line:    ruleLine,
				fields:  map[string]string{},
				linters: []string{"forbidigo", "gosec"},
			}},
		},
		{
			name: "a rule reads every key and the linters together",
			config: exclusionDoc(`      - linters: [forbidigo]
        path: _test\.go$
        text: 'because "domain-is-pure: [^"]*"$'
`),
			want: []exclusionRule{{
				line: ruleLine,
				fields: map[string]string{
					"path": `_test\.go$`,
					"text": `because "domain-is-pure: [^"]*"$`,
				},
				linters: []string{"forbidigo"},
			}},
		},

		// A rule that names no linter matches every linter's issues, forbidigo's
		// included: the reader reports it as naming none, never as a rule that
		// names one or as no rule at all.
		{
			name:   "an empty linters flow list names no linter",
			config: exclusionDoc("      - linters: []\n"),
			want: []exclusionRule{{
				line:   ruleLine,
				fields: map[string]string{},
			}},
		},
		{
			name:   "an empty linters key names no linter",
			config: exclusionDoc("      - linters:\n") + exclusionDocTrailingKeys,
			want: []exclusionRule{{
				line:   ruleLine,
				fields: map[string]string{},
			}},
		},
		{
			name:   "a rule with no linters key names no linter",
			config: exclusionDoc("      - path: _test\\.go$\n"),
			want: []exclusionRule{{
				line:   ruleLine,
				fields: map[string]string{"path": `_test\.go$`},
			}},
		},

		// Every other way of writing a rule is refused, not guessed at.
		{
			name:    "a repeated key is an error",
			config:  exclusionDoc("      - linters: [forbidigo]\n        text: 'a'\n        text: 'b'\n"),
			wantErr: true,
		},
		{
			name:    "an upper-case key is an error",
			config:  exclusionDoc("      - linters: [forbidigo]\n        Text: 'a'\n"),
			wantErr: true,
		},
		{
			name:    "a literal block scalar text is an error",
			config:  exclusionDoc("      - linters: [forbidigo]\n        text: |\n          because a tag: x$\n"),
			wantErr: true,
		},
		{
			name: "a double-quoted text with an escape is an error",
			config: exclusionDoc(`      - linters: [forbidigo]
        text: "because \"x\"$"
`),
			wantErr: true,
		},
		{
			name:    "an anchored text is an error",
			config:  exclusionDoc("      - linters: [forbidigo]\n        text: &t 'a'\n"),
			wantErr: true,
		},
		{
			name:    "an aliased text is an error",
			config:  exclusionDoc("      - linters: [forbidigo]\n        text: *t\n"),
			wantErr: true,
		},
		{
			// YAML reads 'it''s' as it's; this reader refuses to decode the
			// escape rather than keep the quotes it does not decode.
			name:    "a single-quoted text with '' escaping is an error",
			config:  exclusionDoc("      - linters: [forbidigo]\n        text: 'it''s'\n"),
			wantErr: true,
		},
		{
			// A comment runs to the end of the line, so the bracket in it does
			// not close the list.
			name:    "a bracket in a comment inside a linters flow list is an error",
			config:  exclusionDoc("      - linters: [forbidigo # ]\n"),
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseExclusionRules([]byte(tc.config))

			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseExclusionRules() = %v, nil; want an error", got)
				}

				return
			}

			if err != nil {
				t.Fatalf("parseExclusionRules(): %v", err)
			}

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(exclusionRule{})); diff != "" {
				t.Errorf("parseExclusionRules() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
