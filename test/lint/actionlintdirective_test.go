package lint_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The actionlint inline ignore comment syntax this repository accepts, as
// kjanat/actionlint v1.17.1 documents it at docs/config.md ("Inline cache policy
// exceptions"): a comment whose trimmed text starts with
//
//	actionlint:ignore <rule>[,<rule>...] -- <reason>
//
// or
//
//	actionlint:ignore-next-line <rule>[,<rule>...] -- <reason>
//
// The selectors are a comma-separated list of exact cache policy rule IDs
// (cache-call-unrestricted, cache-operation, cache-write-untrusted), and the
// reason follows the first " -- " and is not empty. Only those two directive
// words are directives; prose that merely mentions actionlint:ignore is not.
// The checker is a helper in this test package because test/lint holds no
// production Go files.

var actionlintIgnoreRules = []string{"cache-call-unrestricted", "cache-operation", "cache-write-untrusted"}

// actionlintDirectiveProblems returns what in src, the content of path, breaks
// the rule that an actionlint:ignore or actionlint:ignore-next-line comment
// names its rule(s) and gives a reason, one line each in line order, of the
// form "path:line: why"; nil when nothing does.
func actionlintDirectiveProblems(path string, src []byte) []string {
	var problems []string

	for i, line := range strings.Split(string(src), "\n") {
		line = strings.TrimSuffix(line, "\r")

		if why := checkActionlintDirectiveLine(line); why != "" {
			problems = append(problems, fmt.Sprintf("%s:%d: %s", path, i+1, why))
		}
	}

	return problems
}

// checkActionlintDirectiveLine checks every comment of line that is a
// directive. The scan is plain and fails closed (issue #1096): every line is
// scanned on its own, and every # at the line's start or after a delimiter of
// startsComment starts a comment, whatever the quotes around it, even on a
// line of a run: | block scalar's body. go.mod holds no YAML parser, and a
// line scanner cannot know the YAML context a line sits in (a block scalar's
// body, a sibling key, a decoy comment that looks like a header), so any
// attempt to skip quoted strings can hide a malformed directive that YAML
// reads as a comment. Refusing more is safe: a quoted "# actionlint:ignore"
// in a script is refused as a malformed directive, and a script line that
// needs such text can avoid the " #" sequence (for example by splitting the
// string). A comment whose first word only starts with
// actionlint:ignore (such as actionlint:ignore" left by a closing quote) is
// refused as a malformed directive.
func checkActionlintDirectiveLine(line string) string {
	for i := 0; i < len(line); i++ {
		if !startsComment(line, i) {
			continue
		}

		comment := strings.TrimSpace(line[i+1:])
		word, rest := comment, ""
		if at := strings.IndexAny(comment, " \t"); at >= 0 {
			word, rest = comment[:at], comment[at+1:]
		}
		if !strings.HasPrefix(word, "actionlint:ignore") {
			continue
		}

		if word != "actionlint:ignore" && word != "actionlint:ignore-next-line" {
			return fmt.Sprintf("%q is no directive word, want \"# actionlint:ignore <rule> -- why\" or \"# actionlint:ignore-next-line <rule> -- why\"", word)
		}

		if why := checkActionlintDirective(word, strings.TrimSpace(rest)); why != "" {
			return why
		}
	}

	return ""
}

func startsComment(line string, i int) bool {
	if line[i] != '#' {
		return false
	}
	if i == 0 {
		return true
	}
	return strings.IndexByte(" \t;&|()", line[i-1]) >= 0
}

func checkActionlintDirective(word, rest string) string {
	selectors, reason, ok := actionlintDirectiveSplit(rest)
	if !ok || strings.TrimSpace(reason) == "" {
		return fmt.Sprintf("%s gives no reason, want \"# %s <rule> -- why\" with a nonempty reason after \" -- \"", word, word)
	}

	selectors = strings.TrimSpace(selectors)
	if selectors == "" {
		return fmt.Sprintf("%s names no rule, want a rule such as %s", word, actionlintIgnoreRules[0])
	}

	for selector := range strings.SplitSeq(selectors, ",") {
		if !slices.Contains(actionlintIgnoreRules, selector) {
			return fmt.Sprintf("%s names %q, want exact rule IDs from %s", word, selector, strings.Join(actionlintIgnoreRules, ", "))
		}
	}

	return ""
}

// actionlintDirectiveSplit separates a directive's selector list from its
// reason at the first "--" that whitespace (a space or a tab) surrounds, or
// that starts rest and whitespace follows: then the list is empty, a
// directive that names no rule.
func actionlintDirectiveSplit(rest string) (selectors, reason string, ok bool) {
	for i := 0; i+2 < len(rest); i++ {
		if rest[i] == '-' && rest[i+1] == '-' && (i == 0 || rest[i-1] == ' ' || rest[i-1] == '\t') && (rest[i+2] == ' ' || rest[i+2] == '\t') {
			return rest[:i], rest[i+2:], true
		}
	}

	return "", "", false
}

func TestActionlintDirectiveChecker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		src     string
		want    bool // the line is refused
		wantMsg string
	}{
		{
			name: "trailing ignore with a rule and a reason",
			src:  "cache-mode: write # actionlint:ignore cache-write-untrusted -- jobs use reviewed default-branch code only\n",
		},
		{
			name: "ignore-next-line with a rule and a reason",
			src:  "    # actionlint:ignore-next-line cache-call-unrestricted -- reviewed callee manages its own cache limit\n    uses: example/repository/.github/workflows/report.yml@main\n",
		},
		{
			name: "several rules in one selector list",
			src:  "# actionlint:ignore cache-call-unrestricted,cache-operation -- both reviewed for this call\n",
		},
		{
			name: "a reason holding a double dash",
			src:  "# actionlint:ignore cache-operation -- reviewed -- the callee owns the cache key\n",
		},
		{
			name: "prose that mentions a directive",
			src:  "# See actionlint:ignore in the actionlint manual\n",
		},
		{
			name: "another comment about actionlint",
			src:  "# actionlint reads workflows and expressions\n",
		},
		{
			name: "ignore with no rule and no reason",
			src:  "# actionlint:ignore\n",
			want: true,
		},
		{
			name: "ignore with a rule and no reason",
			src:  "# actionlint:ignore cache-write-untrusted\n",
			want: true,
		},
		{
			name: "ignore with a reason and no rule",
			src:  "# actionlint:ignore -- reviewed exception\n",
			want: true,
		},
		{
			name:    "ignore with a leading double dash and no rule names no rule",
			src:     "# actionlint:ignore -- reason\n",
			want:    true,
			wantMsg: "names no rule",
		},
		{
			name: "ignore with an empty reason",
			src:  "# actionlint:ignore cache-write-untrusted --\n",
			want: true,
		},
		{
			name: "ignore with a reason of spaces",
			src:  "# actionlint:ignore cache-write-untrusted --   \n",
			want: true,
		},
		{
			name: "ignore with an empty selector",
			src:  "# actionlint:ignore , -- reviewed exception\n",
			want: true,
		},
		{
			name: "ignore with an unknown rule",
			src:  "# actionlint:ignore not-a-cache-rule -- reviewed exception\n",
			want: true,
		},
		{
			name: "ignore-next-line with a rule and no reason",
			src:  "# actionlint:ignore-next-line cache-call-unrestricted\n",
			want: true,
		},
		{
			name: "ignore-next-line with a reason and no rule",
			src:  "# actionlint:ignore-next-line -- reviewed exception\n",
			want: true,
		},
		{
			name: "a trailing comment missing its reason",
			src:  "cache-mode: write # actionlint:ignore cache-write-untrusted\n",
			want: true,
		},
		{
			name: "a tab after ignore with no reason",
			src:  "# actionlint:ignore\tcache-write-untrusted\n",
			want: true,
		},
		{
			name: "a tab after ignore-next-line with no reason",
			src:  "# actionlint:ignore-next-line\tcache-call-unrestricted\n",
			want: true,
		},
		{
			name: "a tab after ignore with a rule and a reason",
			src:  "# actionlint:ignore\tcache-write-untrusted -- reviewed exception\n",
		},
		{
			name: "a tab between the rule and the separator",
			src:  "# actionlint:ignore cache-write-untrusted\t-- reviewed exception\n",
		},
		{
			name: "a tab between ignore and its rule, and between rule and separator",
			src:  "# actionlint:ignore-next-line\tcache-call-unrestricted\t-- reviewed exception\n",
		},
		{
			name: "a trailing comment with a tab after ignore and no reason",
			src:  "cache-mode: write # actionlint:ignore\tcache-write-untrusted\n",
			want: true,
		},
		{
			name: "a malformed directive after a balanced quote in a one-line plain scalar is refused",
			src:  "run: echo \"x # actionlint:ignore\"\n",
			want: true,
		},
		{
			name: "a hash inside a double-quoted string in a block scalar body is read as a comment, failing closed",
			src:  "run: |\n  echo \"see # actionlint:ignore -- reviewed exception\"\n",
			want: true,
		},
		{
			name: "a hash inside a single-quoted string in a block scalar body is read as a comment, failing closed",
			src:  "run: |\n  echo 'see # actionlint:ignore -- reviewed exception'\n",
			want: true,
		},
		{
			name: "a real directive after a quoted hash in a block scalar body is still checked",
			src:  "run: |\n  echo \"a # b\" # actionlint:ignore\n",
			want: true,
		},
		{
			name: "a decoy comment that looks like a block scalar header fails closed",
			src:  "# example: |\n  run: echo \"x # actionlint:ignore\"\n",
			want: true,
		},
		{
			name: "a sibling key after a sequence item's block scalar header fails closed",
			src:  "- run: |\n  shell: a ' # actionlint:ignore x'\n",
			want: true,
		},
		{
			name: "a continuation line after a non-header run line fails closed",
			src:  "run: echo - >\n  \"a # actionlint:ignore\"\n",
			want: true,
		},
		{
			name: "a block scalar header with a trailing comment still checks its body, failing closed",
			src:  "run: | # note\n  echo \"a # actionlint:ignore\"\n",
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := actionlintDirectiveProblems("x.yml", []byte(tc.src))
			if tc.want && len(got) == 0 {
				t.Errorf("actionlintDirectiveProblems(%q) = nil, want a refusal: %s is a directive without a rule or a reason (issue #576)", tc.src, tc.name)
			}
			if tc.wantMsg != "" && !strings.Contains(strings.Join(got, "\n"), tc.wantMsg) {
				t.Errorf("actionlintDirectiveProblems(%q) = %q, want a refusal naming %q", tc.src, got, tc.wantMsg)
			}
			if !tc.want && len(got) != 0 {
				t.Errorf("actionlintDirectiveProblems(%q) = %q, want nil", tc.src, got)
			}
		})
	}
}

// TestTrackedWorkflowsNameTheirActionlintIgnoreRules extends the actionlint
// directive rule to every tracked workflow under .github/workflows, .yml and
// .yaml alike: a comment that silences a cache policy finding must name the
// rule it silences and give a reason (ADR 0022, #576, #577).
func TestTrackedWorkflowsNameTheirActionlintIgnoreRules(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	var scanned []string

	for _, rel := range trackedFiles(t) {
		if !strings.HasPrefix(rel, ".github/workflows/") || (!strings.HasSuffix(rel, ".yml") && !strings.HasSuffix(rel, ".yaml")) {
			continue
		}

		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}

			t.Fatalf("read %s: %v", rel, err)
		}

		scanned = append(scanned, rel)

		for _, problem := range actionlintDirectiveProblems(rel, src) {
			t.Error(problem)
		}
	}

	if len(scanned) == 0 {
		t.Fatal("found no tracked workflow to check; the .github/workflows walk is broken")
	}

	for _, rel := range []string{".github/workflows/ci.yml"} {
		if !slices.Contains(scanned, rel) {
			t.Errorf("the scan skipped %s, a tracked workflow", rel)
		}
	}

	t.Logf("checked %d tracked workflows", len(scanned))
}
