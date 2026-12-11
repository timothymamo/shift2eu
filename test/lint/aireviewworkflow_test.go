// Pins the shape of .github/workflows/ai-review.yml, the caller of agent-ci's AI review (issue #949,
// ADR 0033). The workflow keeps its path and stops holding a review of its own: it hands every pull
// request into main to timothymamo/agent-ci's reusable workflow, pinned to a commit and to the release
// that commit is, with the three secrets by name and nothing else. What the called workflow runs, which
// environment holds the secrets, the guard that skips drafts and forks, and the concurrency that cancels
// the review in progress are the called workflow's now, so this file holds no such setting of its own.
package lint_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// aiReviewWorkflowPath is the AI reviewer's caller workflow (issue #949, ADR 0033), the file whose check
// GitHub shows as review / AI review.
const aiReviewWorkflowPath = ".github/workflows/ai-review.yml"

// agentCIPin is the reusable workflow the caller runs: agent-ci's AI review at the commit agent-ci's
// v0.2.0 tag points at (issue #949). Renovate moves the pin and this constant together: its rule in
// .github/renovate.json5 (test/lint/agentcirenovate_test.go) keeps the commit and the # vX.Y.Z comment
// beside it in a pull request of their own.
const agentCIPin = "timothymamo/agent-ci/.github/workflows/ai-review.yml@de248708cef1ed173915f18b86238474eff805fe"

// agentCIPinVersion is the release the pinned commit is, the trailing comment that moves with the pin.
const agentCIPinVersion = "v0.2.0"

// agentCIInputs are the with: inputs the caller sets, exactly: whether the review may request changes,
// on the maintainer's repository variable, and the hosts the review reads before it posts a finding
// with one, so a link the model made up or truncated is never posted (issue #949).
var agentCIInputs = map[string]string{
	"request-changes": "${{ vars.AI_REVIEW_REQUEST_CHANGES == 'true' }}",
	"own-hosts":       "shift2eu.com www.shift2eu.com",
}

// agentCISecretNames are the secrets the caller hands the called workflow, by name: the reviewer App's
// client ID and private key and the maintainer's Claude subscription token. The called workflow's
// environment holds them, which is why the caller passes them one by one and never with
// `secrets: inherit` (issue #949).
var agentCISecretNames = []string{
	"AI_REVIEWER_APP_CLIENT_ID",
	"AI_REVIEWER_APP_PRIVATE_KEY",
	"CLAUDE_CODE_OAUTH_TOKEN",
}

// aiReviewJobKeys are the only keys the caller's job may hold: the reusable workflow it runs, the
// permissions its own token has, the inputs it sets and the secrets it passes. A caller's job sets
// nothing else: runs-on, steps, environment, concurrency and if belong to the called workflow, which
// then decides them (issue #949).
var aiReviewJobKeys = []string{"permissions", "secrets", "uses", "with"}

// aiReviewWorkflowKeys are the only top-level keys of the caller: its name, its trigger, the token's
// default permissions and its one job. In particular the workflow holds no concurrency: a new push
// cancels the review in progress in the called workflow (issue #949).
var aiReviewWorkflowKeys = []string{"jobs", "name", "on", "permissions"}

// aiReviewInstallScript is the installer that unpacks the Claude Code CLI from .github/claude-code.yaml,
// which the scheduled audit's workflow runs (ADR 0040): the AI review's called workflow installs its own
// CLI now, so this caller names no installer. claudecodepinworkflow_test.go pins that the installer reads
// the one pin file.
const aiReviewInstallScript = ".github/scripts/install-claude-code.sh"

// aiReviewPinnedReusableWorkflow matches the uses: of a reusable workflow pinned to a commit, the way an
// action is pinned (CLAUDE.md rule 7): an owner and a repository, a workflow file and a 40-hex-digit
// commit.
var aiReviewPinnedReusableWorkflow = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/\.github/workflows/[A-Za-z0-9_.-]+\.ya?ml@[0-9a-f]{40}$`)

// aiReviewWorkflow is the parsed caller: its source, its content lines and its one job.
type aiReviewWorkflow struct {
	src   []byte
	lines []yamlread.Line
	job   yamlread.Entry
}

// readAIReviewWorkflow reads and parses the AI reviewer's caller workflow.
func readAIReviewWorkflow(t *testing.T) aiReviewWorkflow {
	t.Helper()

	src, err := os.ReadFile(filepath.Join(moduleRoot(t), aiReviewWorkflowPath))
	if err != nil {
		t.Fatalf("read %s: %v; issue #949 makes it the caller of agent-ci's AI review", aiReviewWorkflowPath, err)
	}

	lines, err := yamlread.SplitLines(src)
	if err != nil {
		t.Fatalf("%s: read the workflow: %v", aiReviewWorkflowPath, err)
	}

	jobs, ok := aiReviewEntry(t, lines, "jobs")
	if !ok {
		t.Fatalf("%s: the workflow has no jobs:", aiReviewWorkflowPath)
	}

	jobFields := aiReviewFields(t, jobs.Block, "jobs:")

	if len(jobFields) != 1 {
		t.Fatalf("%s: jobs: holds %d jobs, want the one that calls agent-ci's reusable workflow (issue #949)", aiReviewWorkflowPath, len(jobFields))
	}

	return aiReviewWorkflow{src: src, lines: lines, job: jobFields[0]}
}

// TestAIReviewWorkflowCallsAgentCIsReusableWorkflow pins the caller's shape (issue #949, ADR 0033): main's
// copy of the workflow runs on pull_request_target for the pull request's events into main only, grants
// GITHUB_TOKEN nothing at the workflow level and reads the repository and the pull request at the job
// level, and hands the pull request to timothymamo/agent-ci's reusable workflow at a pinned commit with
// the two inputs and the three secrets by name and no other setting of its own.
func TestAIReviewWorkflowCallsAgentCIsReusableWorkflow(t *testing.T) {
	t.Parallel()

	workflow := readAIReviewWorkflow(t)

	t.Run("pull_request_target on main is the only trigger", func(t *testing.T) {
		t.Parallel()

		on, ok := aiReviewEntry(t, workflow.lines, "on")
		if !ok {
			t.Fatalf("%s: the workflow has no on: trigger, so no pull request is reviewed (issue #949)", aiReviewWorkflowPath)
		}

		if on.Value != "" {
			t.Fatalf("%s: line %d: on: %s, want a block of triggers; pull_request_target is the only one that runs main's copy of the workflow whatever the pull request changes (ADR 0033)", aiReviewWorkflowPath, on.Num, on.Value)
		}

		triggers := aiReviewFields(t, on.Block, "on:")

		if len(triggers) != 1 || triggers[0].Key != "pull_request_target" {
			keys := make([]string, 0, len(triggers))
			for _, trigger := range triggers {
				keys = append(keys, trigger.Key)
			}

			t.Fatalf("%s: on: holds %v, want pull_request_target: only it runs main's copy of the workflow and can read the secrets the review posts with (ADR 0033, issue #949)", aiReviewWorkflowPath, keys)
		}

		var types, branches []string

		var sawTypes, sawBranches bool

		for _, field := range aiReviewFields(t, triggers[0].Block, "on: pull_request_target:") {
			var err error

			switch field.Key {
			case "types":
				sawTypes = true

				types, err = yamlread.List(field)
			case "branches":
				sawBranches = true

				branches, err = yamlread.List(field)
			default:
				t.Errorf("%s: line %d: pull_request_target: has %s:, want types: and branches: only: every pull request into main is reviewed, and nothing else starts one (issue #949)", aiReviewWorkflowPath, field.Num, field.Key)
			}

			if err != nil {
				t.Fatalf("%s: read the trigger's %s:: %v", aiReviewWorkflowPath, field.Key, err)
			}
		}

		if !sawTypes {
			t.Errorf("%s: pull_request_target: has no types:, want opened, reopened, ready_for_review and synchronize (issue #949)", aiReviewWorkflowPath)
		} else {
			want := []string{"opened", "ready_for_review", "reopened", "synchronize"}

			got := slices.Clone(types)
			slices.Sort(got)

			if !slices.Equal(want, got) {
				t.Errorf("%s: pull_request_target: types are %v, want %v: a pull request is reviewed when it is opened, reopened, marked ready and pushed to (ADR 0033, issue #949)", aiReviewWorkflowPath, types, want)
			}
		}

		if !sawBranches {
			t.Errorf("%s: pull_request_target: has no branches:, want branches: [main] (issue #949)", aiReviewWorkflowPath)
		} else if !slices.Equal([]string{"main"}, branches) {
			t.Errorf("%s: pull_request_target: branches are %v, want [main] (issue #949)", aiReviewWorkflowPath, branches)
		}
	})

	t.Run("the workflow grants nothing", func(t *testing.T) {
		t.Parallel()

		if entry, ok := aiReviewEntry(t, workflow.lines, "permissions"); !ok {
			t.Errorf("%s: the workflow declares no permissions:, so it takes the repository's default token permissions; it grants nothing at this level (issue #949)", aiReviewWorkflowPath)
		} else if entry.Value != "{}" {
			t.Errorf("%s: line %d: the workflow's permissions: is %q, want exactly {}: the job's own permissions: are the only ones any step has (issue #949)", aiReviewWorkflowPath, entry.Num, entry.Value)
		}
	})

	t.Run("one job, review, calls the reusable workflow at a pinned commit and release", func(t *testing.T) {
		t.Parallel()

		if workflow.job.Key != "review" {
			t.Fatalf("%s: jobs: holds %s, want review: GitHub names the check after the job and the called workflow's job, review / AI review (issue #949)", aiReviewWorkflowPath, workflow.job.Key)
		}

		fields := aiReviewFields(t, workflow.job.Block, "job "+workflow.job.Key)

		uses, ok := aiReviewFind(fields, "uses")
		if !ok {
			t.Fatalf("%s: job %s has no uses:, so it runs no reusable workflow (issue #949)", aiReviewWorkflowPath, workflow.job.Key)
		}

		pin := aiReviewScalar(t, uses)

		if !aiReviewPinnedReusableWorkflow.MatchString(pin) {
			t.Errorf("%s: line %d: uses: %s is no reusable workflow pinned to a 40-hex-digit commit; it is pinned like an action (CLAUDE.md rule 7, issue #949)", aiReviewWorkflowPath, uses.Num, pin)
		}

		if pin != agentCIPin {
			t.Errorf("%s: line %d: the caller runs %s, want %s: agent-ci's AI review at the commit its v0.2.0 tag points at (issue #949); a Renovate bump moves this pin, the comment beside it and this test's constant together", aiReviewWorkflowPath, uses.Num, pin, agentCIPin)
		}

		// The comment after the pin is the release the commit is, which Renovate writes and moves with the
		// commit: a reader checks one against the other, and a pin with no release beside it tells them
		// nothing about what runs.
		line := strings.Split(string(workflow.src), "\n")[uses.Num-1]

		_, after, ok := strings.Cut(line, "uses:")
		if !ok {
			t.Fatalf("%s: line %d: %q holds no uses:, though the reader found one there", aiReviewWorkflowPath, uses.Num, line)
		}

		_, comment, ok := strings.Cut(after, "#")
		if !ok {
			t.Fatalf("%s: line %d: %q holds no # comment, want the release the pinned commit is, %s (issue #949)", aiReviewWorkflowPath, uses.Num, strings.TrimSpace(line), agentCIPinVersion)
		}

		if got := strings.TrimSpace(comment); got != agentCIPinVersion {
			t.Errorf("%s: line %d: the pin's comment is %q, want %q, the release the commit is (issue #949)", aiReviewWorkflowPath, uses.Num, got, agentCIPinVersion)
		}
	})

	t.Run("the job reads the repository and the pull request and nothing else", func(t *testing.T) {
		t.Parallel()

		fields := aiReviewFields(t, workflow.job.Block, "job "+workflow.job.Key)

		permissions, ok := aiReviewFind(fields, "permissions")
		if !ok {
			t.Fatalf("%s: job %s declares no permissions:, so it takes the repository's default token permissions (issue #949)", aiReviewWorkflowPath, workflow.job.Key)
		}

		got := map[string]string{}

		for _, scope := range aiReviewFields(t, permissions.Block, "job "+workflow.job.Key+": permissions:") {
			got[scope.Key] = aiReviewScalar(t, scope)
		}

		want := map[string]string{"contents": "read", "pull-requests": "read"}

		if !maps.Equal(want, got) {
			t.Errorf("%s: job %s: permissions: is %v, want exactly %v: the called workflow reads the pull request with the App's own token and writes with it, and GITHUB_TOKEN only reads (ADR 0033, issue #949)", aiReviewWorkflowPath, workflow.job.Key, got, want)
		}
	})

	t.Run("the job sets the two inputs and no others", func(t *testing.T) {
		t.Parallel()

		fields := aiReviewFields(t, workflow.job.Block, "job "+workflow.job.Key)

		with, ok := aiReviewFind(fields, "with")
		if !ok {
			t.Fatalf("%s: job %s sets no with: inputs, want %v (issue #949)", aiReviewWorkflowPath, workflow.job.Key, agentCIInputs)
		}

		got := map[string]string{}

		for _, input := range aiReviewFields(t, with.Block, "job "+workflow.job.Key+": with:") {
			got[input.Key] = aiReviewScalar(t, input)
		}

		if !maps.Equal(agentCIInputs, got) {
			t.Errorf("%s: job %s: with: is %v, want exactly %v: whether the review may request changes follows the maintainer's repository variable, and the review posts a finding with a link only on the site's own hosts (issue #949)", aiReviewWorkflowPath, workflow.job.Key, got, agentCIInputs)
		}
	})

	t.Run("the job passes the three secrets by name and no others", func(t *testing.T) {
		t.Parallel()

		fields := aiReviewFields(t, workflow.job.Block, "job "+workflow.job.Key)

		secrets, ok := aiReviewFind(fields, "secrets")
		if !ok {
			t.Fatalf("%s: job %s passes no secrets:, so the called workflow has no reviewer App and no Claude subscription token (issue #949)", aiReviewWorkflowPath, workflow.job.Key)
		}

		if secrets.Value != "" {
			t.Fatalf("%s: line %d: secrets: %s, want the three secrets by name: secrets: inherit hands the called workflow every secret this repository has, and the review needs three (issue #949)", aiReviewWorkflowPath, secrets.Num, secrets.Value)
		}

		got := map[string]string{}

		for _, line := range secrets.Block {
			name, value, ok := strings.Cut(line.Text, ":")
			if !ok {
				t.Errorf("%s: line %d: %q names no secret: it is neither a secret's name nor a value (issue #949)", aiReviewWorkflowPath, line.Num, line.Text)

				continue
			}

			if _, twice := got[name]; twice {
				t.Errorf("%s: line %d: %s is passed twice (issue #949)", aiReviewWorkflowPath, line.Num, name)
			}

			got[name] = strings.TrimSpace(value)
		}

		// Each secret reaches the called workflow as this repository's secret of the same name, and no
		// other value reaches it: an expression that reads anything but the secret itself, or a second
		// secret, is a value the review was not meant to have (issue #949).
		want := make(map[string]string, len(agentCISecretNames))
		for _, name := range agentCISecretNames {
			want[name] = "${{ secrets." + name + " }}"
		}

		if !maps.Equal(want, got) {
			t.Errorf("%s: job %s passes %v, want exactly %v: each secret reaches the called workflow as this repository's secret of the same name, and no other does (issue #949)", aiReviewWorkflowPath, workflow.job.Key, got, want)
		}
	})

	t.Run("the caller holds no setting of the called job", func(t *testing.T) {
		t.Parallel()

		top := aiReviewFields(t, workflow.lines, "the workflow's keys")

		keys := make([]string, 0, len(top))
		for _, field := range top {
			keys = append(keys, field.Key)
		}

		slices.Sort(keys)

		if !slices.Equal(aiReviewWorkflowKeys, keys) {
			t.Errorf("%s: the workflow's keys are %v, want exactly %v: its name, its trigger, the default token permissions and its one job; no concurrency of its own, because the called workflow cancels the review in progress when a new push arrives (issue #949)", aiReviewWorkflowPath, keys, aiReviewWorkflowKeys)
		}

		keys = keys[:0]

		for _, field := range aiReviewFields(t, workflow.job.Block, "job "+workflow.job.Key) {
			keys = append(keys, field.Key)
		}

		slices.Sort(keys)

		if !slices.Equal(aiReviewJobKeys, keys) {
			t.Errorf("%s: job %s's keys are %v, want exactly %v: the reusable workflow it runs, its own permissions, its inputs and its secrets; runs-on, steps, environment, concurrency and if belong to the called workflow, which then sets them (issue #949)", aiReviewWorkflowPath, workflow.job.Key, keys, aiReviewJobKeys)
		}
	})

	t.Run("no line names an Anthropic API key", func(t *testing.T) {
		t.Parallel()

		for i, line := range strings.Split(string(workflow.src), "\n") {
			if !strings.Contains(line, "ANTHROPIC_API_KEY") {
				continue
			}

			// A comment that says why one must not be set is what the file should hold; a value is not.
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}

			t.Errorf("%s: line %d: %q names ANTHROPIC_API_KEY; Claude Code bills the API instead of the maintainer's subscription whenever one is set, so nothing here sets or reads one (ADR 0033, issue #949)", aiReviewWorkflowPath, i+1, strings.TrimSpace(line))
		}
	})
}

// aiReviewEntry returns the entry of the mapping lines for key, and false when the mapping holds none.
func aiReviewEntry(t *testing.T, lines []yamlread.Line, key string) (yamlread.Entry, bool) {
	t.Helper()

	return aiReviewFind(aiReviewFields(t, lines, key), key)
}

// aiReviewFields returns the entries of the block mapping lines.
func aiReviewFields(t *testing.T, lines []yamlread.Line, where string) []yamlread.Entry {
	t.Helper()

	fields, err := yamlread.Mapping(lines)
	if err != nil {
		t.Fatalf("%s: read the mapping that holds %s: %v", aiReviewWorkflowPath, where, err)
	}

	return fields
}

// aiReviewFind returns the entry of fields for key, and false when fields holds none.
func aiReviewFind(fields []yamlread.Entry, key string) (yamlread.Entry, bool) {
	for _, field := range fields {
		if field.Key == key {
			return field, true
		}
	}

	return yamlread.Entry{}, false
}

// aiReviewScalar reads the value of e as one scalar, with a trailing comment removed.
func aiReviewScalar(t *testing.T, e yamlread.Entry) string {
	t.Helper()

	value, err := yamlread.Single(e)
	if err != nil {
		t.Fatalf("%s: line %d: read %s:: %v", aiReviewWorkflowPath, e.Num, e.Key, err)
	}

	return value
}

// aiReviewPinnedAction matches a uses: that names an action pinned to a commit: the 40-hex-digit SHA
// every action of this repository's workflows is pinned with (CLAUDE.md rule 7). It reads the workflow
// with test/internal/yamlread, the strict line reader the other tests of this package read YAML with;
// values that hold a ${{ }} expression are read as written, since that reader takes no expression.
var aiReviewPinnedAction = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*@[0-9a-f]{40}$`)

// aiReviewShellWord matches one shell word of a run: script's line: a double-quoted string, which the
// workflows run every path in so a path never ends at a space, or an unquoted run of characters that are
// neither a space nor a quote.
var aiReviewShellWord = regexp.MustCompile(`"[^"]*"|[^" ]+`)

// aiReviewBlockHeader matches a run: whose script is a block: a block scalar's header, | or >, with an
// optional chomping indicator (+ or -) and an optional explicit indentation digit, in either order (YAML
// 1.2, block scalar header). Such a value has the script in the block's lines, not on the key's line.
var aiReviewBlockHeader = regexp.MustCompile(`^[|>](?:[+-][1-9]?|[1-9][+-]?)?$`)

// aiReviewBlockIndicator reports whether value is a block scalar's header, which a run: that holds a
// block script has on its own line: the script is in the block's lines, and the header is no line of it.
func aiReviewBlockIndicator(value string) bool {
	return aiReviewBlockHeader.MatchString(value)
}

// aiReviewShellWords returns the shell words of one line of a run: script, the quotes of a quoted word
// removed: no word of the scripts this test reads holds a space, so splitting on spaces keeps every path
// whole, and a path is quoted.
func aiReviewShellWords(line string) []string {
	words := aiReviewShellWord.FindAllString(line, -1)

	for i, word := range words {
		words[i] = strings.Trim(word, `"`)
	}

	return words
}

// aiReviewStepFields returns the keys of one step.
func aiReviewStepFields(t *testing.T, step yamlread.Item) []yamlread.Entry {
	t.Helper()

	return aiReviewFields(t, step.Lines, "a step's keys")
}

// aiReviewUses returns the action one step uses, as written, and false when the step uses none. The value
// is read as a scalar, so a version comment after the pin (" # v7.0.1") is no part of it.
func aiReviewUses(t *testing.T, fields []yamlread.Entry) (string, bool) {
	t.Helper()

	uses, ok := aiReviewFind(fields, "uses")
	if !ok {
		return "", false
	}

	return aiReviewScalar(t, uses), true
}

// aiReviewText returns every text of e: its value and the lines of its block, joined by newlines.
func aiReviewText(e yamlread.Entry) string {
	texts := []string{e.Value}
	for _, line := range e.Block {
		texts = append(texts, line.Text)
	}

	return strings.Join(texts, "\n")
}

// aiReviewWithFields returns the entries of one step's with: block, and false when the step has none.
func aiReviewWithFields(t *testing.T, fields []yamlread.Entry) ([]yamlread.Entry, bool) {
	t.Helper()

	with, ok := aiReviewFind(fields, "with")
	if !ok {
		return nil, false
	}

	return aiReviewFields(t, with.Block, "a step's with:"), true
}

// aiReviewWithScalar returns the value of key in one step's with: block, and false when the step has no
// with: block or it does not set key.
func aiReviewWithScalar(t *testing.T, fields []yamlread.Entry, key string) (string, bool) {
	t.Helper()

	withFields, ok := aiReviewWithFields(t, fields)
	if !ok {
		return "", false
	}

	for _, field := range withFields {
		if field.Key == key {
			return aiReviewScalar(t, field), true
		}
	}

	return "", false
}
