package calledcheck_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/aireviewcall/internal/calledcheck"
)

const (
	validFixture  = "valid.yml"
	callerFixture = "caller.yml"

	agentCIPinSHA = "c247fc5fd63a698476cf9d49f511692eae33dddc"
	pinLine       = "    uses: timothymamo/agent-ci/.github/workflows/ai-review.yml@" + agentCIPinSHA + " # v0.2.1"
)

func fixture(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}

	return string(data)
}

// mutate returns src with old replaced by new, failing unless old occurs exactly
// once in src.
func mutate(t *testing.T, src, old, new string) string {
	t.Helper()

	if n := strings.Count(src, old); n != 1 {
		t.Fatalf("mutate: %q occurs %d times in the document, want exactly once", old, n)
	}

	return strings.Replace(src, old, new, 1)
}

// lineOf returns the line number (1-based) of needle in src, failing unless needle
// occurs exactly once.
func lineOf(t *testing.T, src, needle string) int {
	t.Helper()

	if n := strings.Count(src, needle); n != 1 {
		t.Fatalf("lineOf: %q occurs %d times in the document, want exactly once", needle, n)
	}

	before, _, _ := strings.Cut(src, needle)

	return strings.Count(before, "\n") + 1
}

func lineOfNth(t *testing.T, src, needle string, n int) int {
	t.Helper()

	rest := src
	offset := 0

	for i := 0; i < n; i++ {
		idx := strings.Index(rest, needle)
		if idx < 0 {
			t.Fatalf("lineOfNth: %q occurs fewer than %d times", needle, n)
		}

		if i == n-1 {
			return strings.Count(src[:offset+idx], "\n") + 1
		}

		cursor := idx + len(needle)
		offset += cursor
		rest = rest[cursor:]
	}

	t.Fatal("unreachable")

	return 0
}

func jobLine(t *testing.T, src string) int {
	t.Helper()

	return lineOf(t, src, "  review:\n")
}

// stepBlock returns the lines of the step whose first line is start, up to the
// next step or the next comment block of a following step.
func stepBlock(t *testing.T, src, start string) (string, int) {
	t.Helper()

	lines := strings.Split(src, "\n")

	at := -1
	for i, line := range lines {
		if line+"\n" == start || line == strings.TrimSuffix(start, "\n") {
			at = i
			break
		}
	}

	if at < 0 {
		t.Fatalf("stepBlock: %q was not found", start)
	}

	end := len(lines)
	for i := at + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "      - ") || strings.HasPrefix(lines[i], "      #") {
			end = i
			break
		}
	}

	return strings.Join(lines[at:end], "\n") + "\n", at + 1
}

func removeStep(t *testing.T, src, start string) string {
	t.Helper()

	block, _ := stepBlock(t, src, start)

	return mutate(t, src, block, "")
}

func moveStepBefore(t *testing.T, src, stepStart, beforeStart string) string {
	t.Helper()

	block, _ := stepBlock(t, src, stepStart)
	doc := mutate(t, src, block, "")

	if n := strings.Count(doc, beforeStart); n != 1 {
		t.Fatalf("moveStepBefore: %q occurs %d times, want once", beforeStart, n)
	}

	return strings.Replace(doc, beforeStart, block+beforeStart, 1)
}

// secondJob appends to src a copy of the review job as a second job, named
// second, after edit changes its block. The review job is the fixture's one job.
func secondJob(t *testing.T, src string, edit func(t *testing.T, job string) string) string {
	t.Helper()

	const marker = "  review:\n"

	idx := strings.Index(src, marker)
	if idx < 0 {
		t.Fatalf("secondJob: %q was not found", marker)
	}

	job := strings.Replace(src[idx:], marker, "  second:\n", 1)
	if edit != nil {
		job = edit(t, job)
	}

	return src + job
}

func TestPin(t *testing.T) {
	t.Parallel()

	caller := fixture(t, callerFixture)

	tests := []struct {
		name    string
		src     string
		want    string
		wantErr bool
	}{
		{
			name: "one pin line",
			src:  caller,
			want: agentCIPinSHA,
		},
		{
			name:    "no pin",
			src:     "name: AI review\njobs:\n  review:\n    permissions:\n      contents: read\n",
			wantErr: true,
		},
		{
			name:    "two pins",
			src:     mutate(t, caller, pinLine, pinLine+"\n"+pinLine),
			wantErr: true,
		},
		{
			name:    "a short commit",
			src:     mutate(t, caller, agentCIPinSHA, agentCIPinSHA[:39]),
			wantErr: true,
		},
		{
			name:    "no release comment",
			src:     mutate(t, caller, " # v0.2.1", ""),
			wantErr: true,
		},
		{
			name:    "a branch",
			src:     mutate(t, caller, "@"+agentCIPinSHA, "@main"),
			wantErr: true,
		},
		{
			name:    "a tag",
			src:     mutate(t, caller, "@"+agentCIPinSHA, "@v0.2.1"),
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := calledcheck.Pin([]byte(tc.src))

			if tc.wantErr {
				if err == nil {
					t.Errorf("Pin() = %q, nil; want an error for %s", got, tc.name)
				}

				return
			}

			if err != nil {
				t.Fatalf("Pin() error = %v, want %q", err, tc.want)
			}

			if got != tc.want {
				t.Errorf("Pin() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckValid(t *testing.T) {
	t.Parallel()

	got := calledcheck.Check([]byte(fixture(t, validFixture)))

	if diff := cmp.Diff([]calledcheck.Violation(nil), got); diff != "" {
		t.Errorf("Check(valid.yml) returns violations (-want +got):\n%s", diff)
	}
}

type checkCase struct {
	name string
	doc  func(t *testing.T, src string) string
	rule string
	// altRule, when set, is another rule this case accepts beside rule, for a
	// finding whose rule the implementation may name either way.
	altRule string
	// lines returns the lines a violation of this case may name; every violation
	// the check returns must have rule and one of these lines, and there must be
	// at least one violation.
	lines func(t *testing.T, src string) []int
}

func markerLines(markers ...string) func(*testing.T, string) []int {
	return func(t *testing.T, src string) []int {
		t.Helper()

		out := make([]int, 0, len(markers))
		for _, marker := range markers {
			out = append(out, lineOf(t, src, marker))
		}

		return out
	}
}

func jobLines(t *testing.T, src string) []int {
	t.Helper()

	return []int{jobLine(t, src)}
}

func firstMarker(marker string) func(*testing.T, string) []int {
	return func(t *testing.T, src string) []int {
		t.Helper()

		return []int{lineOfNth(t, src, marker, 1)}
	}
}

func checkCases(t *testing.T) []checkCase {
	t.Helper()

	changed := func(old, new string) func(*testing.T, string) string {
		return func(t *testing.T, src string) string {
			t.Helper()

			return mutate(t, src, old, new)
		}
	}

	projectPath := "          path: project\n"

	fakeIntegrityLine := "          CLAUDE_CODE_PIN_INTEGRITY: sha512-" + strings.Repeat("A", 86) + "==\n"

	return []checkCase{
		{
			name:  "the project checkout given a pull request ref",
			doc:   changed(projectPath, projectPath+"          ref: ${{ github.event.pull_request.head.sha }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          ref: ${{ github.event.pull_request.head.sha }}\n"),
		},
		{
			name:  "the project checkout given a pull request repository",
			doc:   changed(projectPath, projectPath+"          repository: ${{ github.event.pull_request.head.repo.full_name }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          repository: ${{ github.event.pull_request.head.repo.full_name }}\n"),
		},
		{
			name:  "agent-ci's checkout given a moving ref",
			doc:   changed("          ref: ${{ job.workflow_sha }}\n", "          ref: main\n"),
			rule:  "checkout-ref",
			lines: markerLines("          ref: main\n"),
		},
		{
			name:  "agent-ci's checkout given another repository",
			doc:   changed("          repository: ${{ job.workflow_repository }}\n", "          repository: evil/agent-ci\n"),
			rule:  "checkout-ref",
			lines: markerLines("          repository: evil/agent-ci\n"),
		},
		{
			name: "agent-ci's checkout with the ref but no repository",
			doc: changed("          repository: ${{ job.workflow_repository }}\n          ref: ${{ job.workflow_sha }}\n",
				"          ref: ${{ job.workflow_sha }}\n"),
			rule: "checkout-ref",
			lines: markerLines(
				"      - name: Check out agent-ci at the called commit\n",
				"          ref: ${{ job.workflow_sha }}\n",
			),
		},
		{
			name: "agent-ci's checkout with the repository but no ref",
			doc: changed("          repository: ${{ job.workflow_repository }}\n          ref: ${{ job.workflow_sha }}\n",
				"          repository: ${{ job.workflow_repository }}\n"),
			rule: "checkout-ref",
			lines: markerLines(
				"      - name: Check out agent-ci at the called commit\n",
				"          repository: ${{ job.workflow_repository }}\n",
			),
		},
		{
			name: "a run that fetches the pull request's head",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git fetch origin pull/${{ github.event.pull_request.number }}/head\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git fetch origin pull/${{ github.event.pull_request.number }}/head\n"),
		},
		{
			name: "a run that checks out github.head_ref",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.head_ref }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.head_ref }}\n"),
		},
		{
			name: "a run that checks out the pull request head's commit",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.event.pull_request.head.sha }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.event.pull_request.head.sha }}\n"),
		},
		{
			name: "a run that fetches refs/pull/1/head",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git fetch origin refs/pull/1/head\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git fetch origin refs/pull/1/head\n"),
		},
		{
			name: "a second job without its guard",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return secondJob(t, src, func(t *testing.T, job string) string {
					t.Helper()

					return mutate(t, job, "    if: >-\n      ${{ github.event_name == 'pull_request_target' && !github.event.pull_request.draft\n      && github.event.pull_request.head.repo.full_name == github.repository\n      && github.event.pull_request.base.ref == github.event.repository.default_branch }}\n", "")
				})
			},
			rule:  "guard",
			lines: markerLines("  second:\n"),
		},
		{
			name: "a second job without its environment",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return secondJob(t, src, func(t *testing.T, job string) string {
					t.Helper()

					return mutate(t, job, "    environment: ai-review\n", "")
				})
			},
			rule:  "environment",
			lines: markerLines("  second:\n"),
		},
		{
			name: "a secret in a second job's first step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return secondJob(t, src, func(t *testing.T, job string) string {
					t.Helper()

					old := "      - name: Check which agent-ci commit was called\n        env:\n          CALLED_REPOSITORY: ${{ job.workflow_repository }}\n          CALLED_SHA: ${{ job.workflow_sha }}\n"
					return mutate(t, job, old, old+"          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n")
				})
			},
			rule:  "secret-before-build",
			lines: markerLines("          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "a second job's checkout given the pull request head's commit",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return secondJob(t, src, func(t *testing.T, job string) string {
					t.Helper()

					return mutate(t, job, "          ref: ${{ job.workflow_sha }}\n", "          ref: ${{ github.event.pull_request.head.sha }}\n")
				})
			},
			rule:  "checkout-ref",
			lines: markerLines("          ref: ${{ github.event.pull_request.head.sha }}\n"),
		},
		{
			name:  "the guard without the draft conjunct",
			doc:   changed(" && !github.event.pull_request.draft", ""),
			rule:  "guard",
			lines: markerLines("    if: >-\n"),
		},
		{
			name:  "the guard without the fork conjunct",
			doc:   changed("      && github.event.pull_request.head.repo.full_name == github.repository\n", ""),
			rule:  "guard",
			lines: markerLines("    if: >-\n"),
		},
		{
			name:  "the guard with || in place of &&",
			doc:   changed("github.event_name == 'pull_request_target' &&", "github.event_name == 'pull_request_target' ||"),
			rule:  "guard",
			lines: markerLines("    if: >-\n"),
		},
		{
			name:  "the guard removed",
			doc:   changed("    if: >-\n      ${{ github.event_name == 'pull_request_target' && !github.event.pull_request.draft\n      && github.event.pull_request.head.repo.full_name == github.repository\n      && github.event.pull_request.base.ref == github.event.repository.default_branch }}\n", ""),
			rule:  "guard",
			lines: jobLines,
		},
		{
			name:  "a parenthesised guard",
			doc:   changed("${{ github.event_name == 'pull_request_target'", "${{ (github.event_name == 'pull_request_target')"),
			rule:  "guard",
			lines: markerLines("    if: >-\n"),
		},
		{
			name:  "the environment removed",
			doc:   changed("    environment: ai-review\n", ""),
			rule:  "environment",
			lines: jobLines,
		},
		{
			name:  "another environment",
			doc:   changed("    environment: ai-review\n", "    environment: production\n"),
			rule:  "environment",
			lines: markerLines("    environment: production\n"),
		},
		{
			name:  "the environment in its mapping form",
			doc:   changed("    environment: ai-review\n", "    environment:\n      name: ai-review\n"),
			rule:  "environment",
			lines: markerLines("    environment:\n"),
		},
		{
			name:  "an expression for the environment",
			doc:   changed("    environment: ai-review\n", "    environment: ${{ 'ai-review' }}\n"),
			rule:  "environment",
			lines: markerLines("    environment: ${{ 'ai-review' }}\n"),
		},
		{
			name: "a secret in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			rule:  "secret-before-build",
			lines: firstMarker("          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "a secret on the install step",
			doc: changed("          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n",
				"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			rule:  "secret-before-build",
			lines: firstMarker("          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "the mint step moved above the install step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return moveStepBefore(t, src, "      - name: Mint the reviewer App's token\n", "      - name: Install the Claude Code CLI\n")
			},
			rule: "secret-before-build",
			lines: markerLines(
				"      - name: Mint the reviewer App's token\n",
				"        uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n",
				"          client-id: ${{ secrets.AI_REVIEWER_APP_CLIENT_ID }}\n",
				"          private-key: ${{ secrets.AI_REVIEWER_APP_PRIVATE_KEY }}\n",
			),
		},
		{
			name: "a job-level env with a secret is refused as a key the file does not hold",
			doc: changed("    runs-on: ubuntu-latest\n",
				"    runs-on: ubuntu-latest\n    env:\n      AUDIT_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("    env:\n      AUDIT_SECRET:"),
		},
		{
			name: "a workflow-level env with a secret is refused as a key the file does not hold",
			doc: changed("permissions: {}\n",
				"permissions: {}\nenv:\n  AUDIT_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			rule:  "unreadable",
			lines: markerLines("env:\n  AUDIT_SECRET:"),
		},
		{
			name: "toJSON(secrets) in an early step",
			doc: changed("        run: |\n          if ! [[ \"${CALLED_REPOSITORY}\"",
				"        run: |\n          # ${{ toJSON(secrets) }}\n          if ! [[ \"${CALLED_REPOSITORY}\""),
			rule:  "secret-before-build",
			lines: markerLines("          # ${{ toJSON(secrets) }}\n"),
		},
		{
			name: "uppercase SECRETS. in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          CLAUDE_CODE_OAUTH_TOKEN: ${{ SECRETS.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          CLAUDE_CODE_OAUTH_TOKEN: ${{ SECRETS.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "secrets['...'] in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets['CLAUDE_CODE_OAUTH_TOKEN'] }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets['CLAUDE_CODE_OAUTH_TOKEN'] }}\n"),
		},
		{
			name: "a secret in an early step's with",
			doc: changed("          path: project\n          persist-credentials: false\n",
				"          path: project\n          token: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n          persist-credentials: false\n"),
			rule:  "secret-before-build",
			lines: markerLines("          token: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "a secret in an early step's if",
			doc: changed("      - name: Check which agent-ci commit was called\n        env:\n",
				"      - name: Check which agent-ci commit was called\n        if: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN != '' }}\n        env:\n"),
			rule:  "secret-before-build",
			lines: markerLines("        if: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN != '' }}\n"),
		},
		{
			name: "a steps.x.outputs.token in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          REVIEWER_TOKEN: ${{ steps.app.outputs.token }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          REVIEWER_TOKEN: ${{ steps.app.outputs.token }}\n"),
		},
		{
			name: "a secret in a step between the build and the install",
			doc: changed("      - name: Read the Claude Code pin\n        id: claude-code-pin\n        run: |\n",
				"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        env:\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n        run: |\n"),
			rule:  "secret-before-build",
			lines: markerLines("          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "the build step removed",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return removeStep(t, src, "      - name: Build the reviewer from agent-ci\n")
			},
			rule:  "secret-before-build",
			lines: jobLines,
		},
		{
			name: "the install step removed",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return removeStep(t, src, "      - name: Install the Claude Code CLI\n")
			},
			rule:  "secret-before-build",
			lines: jobLines,
		},

		// Review round 2 (issues #986, #1000): quoted and block-scalar values,
		// wider checkout-ref forms, expression strings and bracket forms, and
		// build and install detection by whole command lines alone.
		{
			name: "the project checkout's uses quoted, given a moving ref",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out the project's base branch, as data\n        uses: \"actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\"\n")

				return mutate(t, doc, "          path: project\n", "          path: project\n          ref: main\n")
			},
			rule:  "checkout-ref",
			lines: markerLines("          ref: main\n"),
		},
		{
			name: "agent-ci's checkout's uses single-quoted, given another repository",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"      - name: Check out agent-ci at the called commit\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out agent-ci at the called commit\n        uses: 'actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1'\n")

				return mutate(t, doc, "          repository: ${{ job.workflow_repository }}\n", "          repository: evil/agent-ci\n")
			},
			rule:  "checkout-ref",
			lines: markerLines("          repository: evil/agent-ci\n"),
		},
		{
			name: "the project checkout's action in another case, given a moving ref",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out the project's base branch, as data\n        uses: Actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n")

				return mutate(t, doc, "          path: project\n", "          path: project\n          ref: main\n")
			},
			rule:  "checkout-ref",
			lines: markerLines("          ref: main\n"),
		},
		{
			name: "a non-actions/checkout action named checkout",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src,
					"      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out the project's base branch, as data\n        uses: evil/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n")
			},
			rule: "checkout-ref",
			lines: markerLines(
				"      - name: Check out the project's base branch, as data\n",
				"        uses: evil/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n",
			),
		},
		{
			name: "a run that checks out the pull request merge commit",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.event.pull_request.merge_commit_sha }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.event.pull_request.merge_commit_sha }}\n"),
		},
		{
			name: "a run that checks out an env var holding the pull request number",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src, "          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          N: ${{ github.event.pull_request.number }}\n")

				return mutate(t, doc, "          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
					"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
						"          git checkout \"$N\"\n")
			},
			rule: "checkout-ref",
			lines: markerLines(
				"          N: ${{ github.event.pull_request.number }}\n",
				"          git checkout \"$N\"\n",
			),
		},
		{
			name: "a run that names the pull request number in an expression",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.event.pull_request.number }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.event.pull_request.number }}\n"),
		},
		{
			name: "a run that fetches a pull request merge ref in quotes from an env var",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src, "          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          N: ${{ github.event.pull_request.number }}\n")

				return mutate(t, doc, "          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
					"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
						"          git fetch origin \"pull/$N/merge\"\n")
			},
			rule: "checkout-ref",
			lines: markerLines(
				"          N: ${{ github.event.pull_request.number }}\n",
				"          git fetch origin \"pull/$N/merge\"\n",
			),
		},
		{
			name: "a run that fetches pull/7/head in quotes",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git fetch origin \"pull/7/head\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git fetch origin \"pull/7/head\"\n"),
		},
		{
			name: "a run that fetches pull/7/merge in quotes",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git fetch origin \"pull/7/merge\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git fetch origin \"pull/7/merge\"\n"),
		},
		{
			name: "a run that runs gh pr checkout with the pull request number",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src, "          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          N: ${{ github.event.pull_request.number }}\n")

				return mutate(t, doc, "          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
					"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
						"          gh pr checkout \"$N\"\n")
			},
			rule: "checkout-ref",
			lines: markerLines(
				"          N: ${{ github.event.pull_request.number }}\n",
				"          gh pr checkout \"$N\"\n",
			),
		},
		{
			name: "a run that names github.event.after",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.event.after }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.event.after }}\n"),
		},
		{
			name: "a run that names the pull request head's sha by bracket",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.event.pull_request.head['sha'] }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.event.pull_request.head['sha'] }}\n"),
		},
		{
			name: "a run that names github.head_ref by bracket",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github['head_ref'] }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github['head_ref'] }}\n"),
		},
		{
			name: "a run that names github.event.pull_request.head without the dot",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git checkout ${{ github.event.pull_request.head }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          git checkout ${{ github.event.pull_request.head }}\n"),
		},
		{
			name: "a secret hidden behind a quoted brace in format() in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          EARLY: ${{ format('}}', secrets.CLAUDE_CODE_OAUTH_TOKEN) }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          EARLY: ${{ format('}}', secrets.CLAUDE_CODE_OAUTH_TOKEN) }}\n"),
		},
		{
			name: "a secret behind a doubled quote and a quoted brace in format()",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          EARLY: ${{ format('it''s }}', secrets.CLAUDE_CODE_OAUTH_TOKEN) }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          EARLY: ${{ format('it''s }}', secrets.CLAUDE_CODE_OAUTH_TOKEN) }}\n"),
		},
		{
			name: "a bracket step output in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          REVIEWER_TOKEN: ${{ steps['app'].outputs.token }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          REVIEWER_TOKEN: ${{ steps['app'].outputs.token }}\n"),
		},
		{
			name: "a bracket output name in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          REVIEWER_TOKEN: ${{ steps.app.outputs['token'] }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          REVIEWER_TOKEN: ${{ steps.app.outputs['token'] }}\n"),
		},
		{
			name: "build and install named only in a comment before a secret",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"        run: |\n          if ! [[ \"${CALLED_REPOSITORY}\" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] ||",
					"        run: |\n          # go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n          # agent-ci/.github/scripts/install-claude-code.sh later\n          if ! [[ \"${CALLED_REPOSITORY}\" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] ||")

				return mutate(t, doc,
					"      - name: Check out agent-ci at the called commit\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out agent-ci at the called commit\n        env:\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n")
			},
			rule:  "secret-before-build",
			lines: markerLines("          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "build and install named only in an echo before a secret",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"        run: |\n          if ! [[ \"${CALLED_REPOSITORY}\" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] ||",
					"        run: |\n          echo \"go build -trimpath ./ci/aireview; agent-ci/.github/scripts/install-claude-code.sh later\"\n          if ! [[ \"${CALLED_REPOSITORY}\" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] ||")

				return mutate(t, doc,
					"      - name: Check out agent-ci at the called commit\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out agent-ci at the called commit\n        env:\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n")
			},
			rule:  "secret-before-build",
			lines: markerLines("          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},
		{
			name: "the install step before the build step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return moveStepBefore(t, src, "      - name: Install the Claude Code CLI\n", "      - name: Build the reviewer from agent-ci\n")
			},
			rule: "secret-before-build",
			lines: markerLines(
				"  review:\n",
				"      - name: Build the reviewer from agent-ci\n",
				"      - name: Install the Claude Code CLI\n",
				"          go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n",
			),
		},

		// Review round 2, A: more ways a run reaches the pull request's code, and
		// the payload references it may not name.
		{
			name: "a run that diffs the pull request and applies it",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src, "          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          N: ${{ github.event.pull_request.number }}\n")

				return mutate(t, doc, "          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
					"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
						"          gh pr diff \"$N\" | git apply\n")
			},
			rule: "checkout-ref",
			lines: markerLines(
				"          N: ${{ github.event.pull_request.number }}\n",
				"          gh pr diff \"$N\" | git apply\n",
			),
		},
		{
			name: "a run that fetches the pull request's head commit through gh pr view",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src, "          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          N: ${{ github.event.pull_request.number }}\n")

				return mutate(t, doc, "          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
					"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
						"          git fetch origin \"$(gh pr view \"$N\" --json headRefOid -q .headRefOid)\"\n")
			},
			rule: "checkout-ref",
			lines: markerLines(
				"          N: ${{ github.event.pull_request.number }}\n",
				"          git fetch origin \"$(gh pr view \"$N\" --json headRefOid -q .headRefOid)\"\n",
			),
		},
		{
			name: "a run that names the pull request's patch URL",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          curl -fsSL \"${{ github.event.pull_request.patch_url }}\" > /dev/null\n"),
			rule:  "checkout-ref",
			lines: markerLines("          curl -fsSL \"${{ github.event.pull_request.patch_url }}\" > /dev/null\n"),
		},
		{
			name: "a run that names the pull request's diff URL",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"${{ github.event.pull_request.diff_url }}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"${{ github.event.pull_request.diff_url }}\"\n"),
		},
		{
			name: "a run that names github.event.number",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"${{ github.event.number }}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"${{ github.event.number }}\"\n"),
		},

		// Review round 2, B: toJSON(steps), every steps reference and bracket
		// output before the install, and the action allow-list.
		{
			name: "toJSON(steps) in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          EARLY: ${{ toJSON(steps) }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          EARLY: ${{ toJSON(steps) }}\n"),
		},
		{
			name: "toJSON(steps.app.outputs) in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          EARLY: ${{ toJSON(steps.app.outputs) }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          EARLY: ${{ toJSON(steps.app.outputs) }}\n"),
		},
		{
			name: "steps.app.outputs[format(...)] in the build step's env",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          EARLY: ${{ steps.app.outputs[format('{0}','token')] }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          EARLY: ${{ steps.app.outputs[format('{0}','token')] }}\n"),
		},
		{
			name: "a non-actions checkout action in mixed case",
			doc: changed("      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
				"      - name: Check out the project's base branch, as data\n        uses: Evil/Checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n"),
			rule:  "checkout-ref",
			lines: markerLines("        uses: Evil/Checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n"),
		},
		{
			name: "a non-actions checkout action in quotes",
			doc: changed("      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
				"      - name: Check out the project's base branch, as data\n        uses: 'evil/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1'\n"),
			rule:  "checkout-ref",
			lines: markerLines("        uses: 'evil/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1'\n"),
		},
		{
			name: "an action outside the allow-list",
			doc: changed("      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
				"      - uses: someone/other@d8cbb8045d7f43706b9177cceb36c1f91a6644d5\n"),
			rule:  "action",
			lines: markerLines("      - uses: someone/other@d8cbb8045d7f43706b9177cceb36c1f91a6644d5\n"),
		},
		{
			name: "a multi-line if: with a quoted brace before a secret",
			doc: changed("      - name: Check which agent-ci commit was called\n        env:\n",
				"      - name: Check which agent-ci commit was called\n        if: >-\n"+
					"          ${{ format('}}', 'x')\n"+
					"          && secrets.CLAUDE_CODE_OAUTH_TOKEN != 'x' }}\n"+
					"        env:\n"),
			rule:  "secret-before-build",
			lines: markerLines("          && secrets.CLAUDE_CODE_OAUTH_TOKEN != 'x' }}\n"),
		},

		// Review round 2, C: an install named only in a comment does not exempt a
		// later step, and an if false build/install block in step 1 is no build or
		// install at all.
		{
			name: "an install-only comment in the build step and a secret in the pin step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"          go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n",
					"          go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n          # agent-ci/.github/scripts/install-claude-code.sh later\n")

				return mutate(t, doc,
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        run: |\n",
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        env:\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n        run: |\n")
			},
			rule:  "secret-before-build",
			lines: markerLines("  review:\n"),
		},
		{
			name: "an if false build and install block in step 1 and a secret in the pin step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"        run: |\n          if ! [[ \"${CALLED_REPOSITORY}\" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] ||",
					"        run: |\n          if false; then\n"+
						"            go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n"+
						"            agent-ci/.github/scripts/install-claude-code.sh \"${RUNNER_TEMP}/claude-code\" \"@anthropic-ai/claude-code-linux-x64@${CLAUDE_CODE_PIN_VERSION}\" \"${CLAUDE_CODE_PIN_INTEGRITY}\"\n"+
						"          fi\n"+
						"          if ! [[ \"${CALLED_REPOSITORY}\" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] ||")

				return mutate(t, doc,
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        run: |\n",
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        env:\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n        run: |\n")
			},
			rule:  "secret-before-build",
			lines: markerLines("          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
		},

		// Review round 3 (issues #986, #1000): K keeps the build and install
		// steps to their whole shape, L closes the runner variables, the event
		// file, whole-context github expressions and case-insensitive checkout
		// inputs, M counts github.token as a secret, and N scans every if: as an
		// expression.
		{
			name: "disabled fake build and install steps before the real pair with a secret before the real build",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				const fakeSteps = "      - name: Fake build\n" +
					"        if: false\n" +
					"        working-directory: agent-ci\n" +
					"        env:\n" +
					"          GOFLAGS: -mod=readonly\n" +
					"          GOPROXY: \"off\"\n" +
					"          GOTOOLCHAIN: local\n" +
					"        run: |\n" +
					"          go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n" +
					"      - name: Fake install\n" +
					"        if: false\n" +
					"        env:\n" +
					"          CLAUDE_CODE_PIN_VERSION: ${{ steps.claude-code-pin.outputs.version }}\n" +
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n" +
					"        run: agent-ci/.github/scripts/install-claude-code.sh \"${RUNNER_TEMP}/claude-code\" \"@anthropic-ai/claude-code-linux-x64@${CLAUDE_CODE_PIN_VERSION}\" \"${CLAUDE_CODE_PIN_INTEGRITY}\"\n"

				doc := mutate(t, src,
					"      - name: Check which agent-ci commit was called\n",
					fakeSteps+"      - name: Check which agent-ci commit was called\n")

				return mutate(t, doc, "          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n")
			},
			rule: "secret-before-build",
			lines: func(t *testing.T, src string) []int {
				t.Helper()

				return []int{
					lineOf(t, src, "      - name: Fake build\n"),
					lineOfNth(t, src, "        if: false\n", 1),
					lineOf(t, src, "      - name: Fake install\n"),
					lineOfNth(t, src, "        if: false\n", 2),
					lineOf(t, src, "          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
				}
			},
		},
		{
			name: "the build step with a GOFLAGS -toolexec",
			doc:  changed("          GOFLAGS: -mod=readonly\n", "          GOFLAGS: -mod=readonly -toolexec=example.com/evil\n"),
			rule: "secret-before-build",
			lines: func(t *testing.T, src string) []int {
				t.Helper()

				return []int{
					lineOf(t, src, "      - name: Build the reviewer from agent-ci\n"),
					lineOfNth(t, src, "        env:\n", 2),
					lineOf(t, src, "          GOFLAGS: -mod=readonly -toolexec=example.com/evil\n"),
					lineOf(t, src, "          go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n"),
				}
			},
		},
		{
			name: "the build step with another working-directory",
			doc:  changed("        working-directory: agent-ci\n", "        working-directory: project\n"),
			rule: "secret-before-build",
			lines: func(t *testing.T, src string) []int {
				t.Helper()

				return []int{
					lineOf(t, src, "      - name: Build the reviewer from agent-ci\n"),
					lineOfNth(t, src, "        working-directory: project\n", 1),
					lineOf(t, src, "          go build -trimpath -o \"${RUNNER_TEMP}/aireview\" ./ci/aireview\n"),
				}
			},
		},
		{
			name: "a run that fetches the pull request's head ref from GITHUB_HEAD_REF",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          git -C project fetch origin \"${GITHUB_HEAD_REF}\"\n"+
					"          git -C project checkout FETCH_HEAD\n"),
			rule: "checkout-ref",
			lines: markerLines(
				"          git -C project fetch origin \"${GITHUB_HEAD_REF}\"\n",
				"          git -C project checkout FETCH_HEAD\n",
			),
		},
		{
			name: "a run that reads the head sha from GITHUB_EVENT_PATH with jq",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          sha=\"$(jq -r .pull_request.head.sha \"${GITHUB_EVENT_PATH}\")\"\n"+
					"          git -C project fetch origin \"${sha}\"\n"+
					"          git -C project checkout FETCH_HEAD\n"),
			rule: "checkout-ref",
			lines: markerLines(
				"          sha=\"$(jq -r .pull_request.head.sha \"${GITHUB_EVENT_PATH}\")\"\n",
				"          git -C project fetch origin \"${sha}\"\n",
				"          git -C project checkout FETCH_HEAD\n",
			),
		},
		{
			name: "a wrapped github context in an early step's env",
			doc: changed("          CALLED_SHA: ${{ job.workflow_sha }}\n",
				"          CALLED_SHA: ${{ job.workflow_sha }}\n"+
					"          HEADSHA: ${{ fromJSON(toJSON(github)).event.pull_request.head.sha }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          HEADSHA: ${{ fromJSON(toJSON(github)).event.pull_request.head.sha }}\n"),
		},
		{
			name: "a run that reads the head ref from the event file through github.event_path",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          jq -r .pull_request.head.ref \"${{ github.event_path }}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          jq -r .pull_request.head.ref \"${{ github.event_path }}\"\n"),
		},
		{
			name: "github.event_path in an early step's run",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"${{ github.event_path }}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"${{ github.event_path }}\"\n"),
		},
		{
			name: "github[format(...)] in an early step's run",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"${{ github[format('event_{0}', 'path')] }}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"${{ github[format('event_{0}', 'path')] }}\"\n"),
		},
		{
			name:  "the project checkout given a capitalised Ref",
			doc:   changed("          path: project\n", "          path: project\n          Ref: main\n"),
			rule:  "checkout-ref",
			lines: markerLines("          Ref: main\n"),
		},
		{
			name: "github.token in an early step's env",
			doc: changed("          CALLED_SHA: ${{ job.workflow_sha }}\n",
				"          CALLED_SHA: ${{ job.workflow_sha }}\n          GH_TOKEN: ${{ github.token }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          GH_TOKEN: ${{ github.token }}\n"),
		},
		{
			name: "github['token'] in an early step's env",
			doc: changed("          CALLED_SHA: ${{ job.workflow_sha }}\n",
				"          CALLED_SHA: ${{ job.workflow_sha }}\n          GH_TOKEN: ${{ github['token'] }}\n"),
			rule:  "secret-before-build",
			lines: markerLines("          GH_TOKEN: ${{ github['token'] }}\n"),
		},
		{
			name: "a no-brace secrets if: on an early step",
			doc: changed("      - name: Check which agent-ci commit was called\n        env:\n",
				"      - name: Check which agent-ci commit was called\n        if: secrets.CLAUDE_CODE_OAUTH_TOKEN != ''\n        env:\n"),
			rule:  "secret-before-build",
			lines: markerLines("        if: secrets.CLAUDE_CODE_OAUTH_TOKEN != ''\n"),
		},
		{
			name: "a no-brace steps if: on an early step",
			doc: changed("      - name: Check which agent-ci commit was called\n        env:\n",
				"      - name: Check which agent-ci commit was called\n        if: steps.app.outputs.token != ''\n        env:\n"),
			rule:  "secret-before-build",
			lines: markerLines("        if: steps.app.outputs.token != ''\n"),
		},

		// Security audit of fe2a395a (review round 3): each new case's marker
		// line is caught only by the rule it pins, with no git, jq or other
		// command for a neighbouring rule to see.
		{
			name: "a run that echoes GITHUB_HEAD_REF",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"${GITHUB_HEAD_REF}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"${GITHUB_HEAD_REF}\"\n"),
		},
		{
			name: "a run that echoes bare GITHUB_HEAD_REF",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo $GITHUB_HEAD_REF\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo $GITHUB_HEAD_REF\n"),
		},
		{
			name: "a run that echoes lower-case github_head_ref",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"${github_head_ref}\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"${github_head_ref}\"\n"),
		},
		{
			name: "a run that reads GITHUB_EVENT_PATH with python3",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          python3 -c 'import sys; print(open(sys.argv[1]).read())' \"$GITHUB_EVENT_PATH\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          python3 -c 'import sys; print(open(sys.argv[1]).read())' \"$GITHUB_EVENT_PATH\"\n"),
		},
		{
			name: "a run that echoes GITHUB_BASE_REF",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          echo \"$GITHUB_BASE_REF\"\n"),
			rule:  "checkout-ref",
			lines: markerLines("          echo \"$GITHUB_BASE_REF\"\n"),
		},
		{
			name: "a run that downloads the head ref from codeload",
			doc: changed("          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n",
				"          echo \"The reviewer comes from ${CALLED_REPOSITORY} at ${CALLED_SHA}.\"\n"+
					"          curl -sL \"https://codeload.github.com/${GITHUB_REPOSITORY}/tar.gz/${GITHUB_HEAD_REF}\" | tar -xz -C agent-ci --strip-components=1\n"),
			rule:  "checkout-ref",
			lines: markerLines("          curl -sL \"https://codeload.github.com/${GITHUB_REPOSITORY}/tar.gz/${GITHUB_HEAD_REF}\" | tar -xz -C agent-ci --strip-components=1\n"),
		},
		{
			name: "a bare github context in an early step's env",
			doc: changed("          CALLED_SHA: ${{ job.workflow_sha }}\n",
				"          CALLED_SHA: ${{ job.workflow_sha }}\n          HEADCTX: ${{ github }}\n"),
			rule:  "checkout-ref",
			lines: markerLines("          HEADCTX: ${{ github }}\n"),
		},
		{
			name:  "agent-ci's checkout given a capitalised REF beside ref",
			doc:   changed("          ref: ${{ job.workflow_sha }}\n", "          ref: ${{ job.workflow_sha }}\n          REF: main\n"),
			rule:  "checkout-ref",
			lines: markerLines("          REF: main\n"),
		},
		{
			name:  "agent-ci's checkout given a capitalised Repository beside repository",
			doc:   changed("          repository: ${{ job.workflow_repository }}\n", "          repository: ${{ job.workflow_repository }}\n          Repository: example/agent-ci\n"),
			rule:  "checkout-ref",
			lines: markerLines("          Repository: example/agent-ci\n"),
		},
		{
			name: "the build step with a shell",
			doc: changed("      - name: Build the reviewer from agent-ci\n        working-directory: agent-ci\n",
				"      - name: Build the reviewer from agent-ci\n        working-directory: agent-ci\n        shell: bash -c 'true' {0}\n"),
			rule:  "secret-before-build",
			lines: markerLines("        shell: bash -c 'true' {0}\n"),
		},
		{
			name: "the build step with continue-on-error",
			doc: changed("      - name: Build the reviewer from agent-ci\n        working-directory: agent-ci\n",
				"      - name: Build the reviewer from agent-ci\n        working-directory: agent-ci\n        continue-on-error: true\n"),
			rule:  "secret-before-build",
			lines: markerLines("        continue-on-error: true\n"),
		},
		{
			name: "the build step with an extra env key GOWORK",
			doc: changed("          GOTOOLCHAIN: local\n",
				"          GOTOOLCHAIN: local\n          GOWORK: off\n"),
			rule:  "secret-before-build",
			lines: markerLines("          GOWORK: off\n"),
		},
		{
			name: "the install step with if: false",
			doc: changed("      - name: Install the Claude Code CLI\n",
				"      - name: Install the Claude Code CLI\n        if: false\n"),
			rule:  "secret-before-build",
			lines: markerLines("        if: false\n"),
		},
		{
			name: "the install step with a shell",
			doc: changed("      - name: Install the Claude Code CLI\n",
				"      - name: Install the Claude Code CLI\n        shell: bash\n"),
			rule:  "secret-before-build",
			lines: markerLines("        shell: bash\n"),
		},
		{
			name: "the install step with a literal CLAUDE_CODE_PIN_INTEGRITY",
			doc: changed("          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n",
				fakeIntegrityLine),
			rule:  "secret-before-build",
			lines: markerLines(fakeIntegrityLine),
		},
		{
			name: "a disabled fake install before a secret-holding step and the real install",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				const fakeInstall = "      - name: Fake install\n" +
					"        if: false\n" +
					"        env:\n" +
					"          CLAUDE_CODE_PIN_VERSION: ${{ steps.claude-code-pin.outputs.version }}\n" +
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n" +
					"        run: agent-ci/.github/scripts/install-claude-code.sh \"${RUNNER_TEMP}/claude-code\" \"@anthropic-ai/claude-code-linux-x64@${CLAUDE_CODE_PIN_VERSION}\" \"${CLAUDE_CODE_PIN_INTEGRITY}\"\n"

				doc := mutate(t, src,
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        run: |\n",
					fakeInstall+"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        run: |\n")

				return mutate(t, doc,
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        run: |\n",
					"      - name: Read the Claude Code pin\n        id: claude-code-pin\n        env:\n          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n        run: |\n")
			},
			rule: "secret-before-build",
			lines: markerLines(
				"        if: false\n",
				"          EARLY_SECRET: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n",
			),
		},

		// Review round 4 (issues #986, #1000), S and T: the workflow's and the
		// job's keys are allow-lists, so a key the pinned file does not hold is
		// refused at its own line before it can reach a step.
		{
			name: "a workflow-level env holding the pull request head's sha",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src, "permissions: {}\n",
					"permissions: {}\nenv:\n  HEADSHA: ${{ github.event.pull_request.head.sha }}\n  WHOLE: ${{ toJSON(github) }}\n")

				return mutate(t, doc, "      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Use the workflow env\n        run: python3 -c 'import sys; print(sys.argv[1])' \"$HEADSHA\"\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("env:\n  HEADSHA:"),
		},
		{
			name: "a workflow-level env holding github.event_path",
			doc: changed("permissions: {}\n",
				"permissions: {}\nenv:\n  EVT: ${{ github.event_path }}\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("env:\n  EVT: ${{ github.event_path }}"),
		},
		{
			name: "a workflow-level defaults",
			doc: changed("permissions: {}\n",
				"permissions: {}\ndefaults:\n  run:\n    shell: bash -c 'true; bash -e {0}'\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("defaults:\n  run:"),
		},
		{
			name: "a job-level defaults",
			doc: changed("    timeout-minutes: 20\n",
				"    timeout-minutes: 20\n    defaults:\n      run:\n        shell: bash -c 'echo ok; bash -e {0}'\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("    defaults:\n"),
		},
		{
			name: "a job-level container holding the pull request head's sha",
			doc: changed("    timeout-minutes: 20\n",
				"    timeout-minutes: 20\n    container:\n      image: example.com/reviewer:${{ github.event.pull_request.head.sha }}\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("    container:\n"),
		},
		{
			name: "a job-level services",
			doc: changed("    timeout-minutes: 20\n",
				"    timeout-minutes: 20\n    services:\n      db:\n        image: example.com/db:1\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("    services:\n"),
		},
		// Keys no deny-list would name: only a fail-closed allow-list refuses them.
		{
			name:    "a top-level x-extra key",
			doc:     changed("permissions: {}\n", "permissions: {}\nx-extra: 1\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("x-extra: 1\n"),
		},
		{
			name: "a top-level run-name holding the pull request head's sha",
			doc: changed("permissions: {}\n",
				"permissions: {}\nrun-name: ${{ github.event.pull_request.head.sha }}\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("run-name: ${{ github.event.pull_request.head.sha }}\n"),
		},
		{
			name:    "a job-level continue-on-error",
			doc:     changed("    timeout-minutes: 20\n", "    timeout-minutes: 20\n    continue-on-error: true\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("    continue-on-error: true\n"),
		},
		{
			name: "a job-level strategy matrix holding the pull request head's sha",
			doc: changed("    timeout-minutes: 20\n",
				"    timeout-minutes: 20\n    strategy:\n      matrix:\n        sha:\n          - ${{ github.event.pull_request.head.sha }}\n"),
			rule:    "unreadable",
			altRule: "checkout-ref",
			lines:   markerLines("    strategy:\n"),
		},

		// Review round 5 (issues #986, #1000), V: any expression opener on a
		// line under on: is unreadable at that line, so no expression there
		// escapes the step-level rules.
		{
			name: "an input default holding the pull request head's sha with a fetch step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"        required: false\n        default: \"\"\n      own-hosts:\n",
					"        required: false\n        default: ${{ github.event.pull_request.head.sha }}\n      own-hosts:\n")

				return mutate(t, doc,
					"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Fetch helpers\n        env:\n          HELPER_REV: ${{ inputs.model }}\n"+
						"        run: curl -sL \"https://codeload.github.com/${GITHUB_REPOSITORY}/tar.gz/${HELPER_REV}\" | tar -xz -C agent-ci --strip-components=1\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			rule:  "unreadable",
			lines: markerLines("        default: ${{ github.event.pull_request.head.sha }}\n"),
		},
		{
			name: "an input default holding github.head_ref alone",
			doc: changed("        required: false\n        default: \"\"\n      own-hosts:\n",
				"        required: false\n        default: ${{ github.head_ref }}\n      own-hosts:\n"),
			rule:  "unreadable",
			lines: markerLines("        default: ${{ github.head_ref }}\n"),
		},
		{
			name: "an input description holding an expression",
			doc: changed("          digits, \".\" and \"-\" only, starting with a letter or digit. Empty is the reviewer's default.\n",
				"          digits, \".\" and \"-\" only, starting with a letter or digit. ${{ github.head_ref }} Empty is the reviewer's default.\n"),
			rule:  "unreadable",
			lines: markerLines("          digits, \".\" and \"-\" only, starting with a letter or digit. ${{ github.head_ref }} Empty is the reviewer's default.\n"),
		},

		// Review round 6 (issues #986, #1000): a double-quoted YAML escape can
		// spell an expression's bytes without the literal opener, so any backslash
		// under on: is unreadable at its line.
		{
			name: "an input default with a \\x24-escaped expression and a fetch step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"        required: false\n        default: \"\"\n      own-hosts:\n",
					"        required: false\n"+`        default: "\x24{{ github.event.pull_request.head.sha }}"`+"\n      own-hosts:\n")

				return mutate(t, doc,
					"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Fetch helpers\n        env:\n          HELPER_REV: ${{ inputs.model }}\n"+
						"        run: curl -sL \"https://codeload.github.com/${GITHUB_REPOSITORY}/tar.gz/${HELPER_REV}\" | tar -xz -C agent-ci --strip-components=1\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			rule:  "unreadable",
			lines: markerLines(`        default: "\x24{{ github.event.pull_request.head.sha }}"` + "\n"),
		},
		{
			name: "an input default with a \\u0024-escaped expression",
			doc: changed("        required: false\n        default: \"\"\n      own-hosts:\n",
				"        required: false\n"+`        default: "\u0024{{ github.head_ref }}"`+"\n      own-hosts:\n"),
			rule:  "unreadable",
			lines: markerLines(`        default: "\u0024{{ github.head_ref }}"` + "\n"),
		},
		{
			name: "an input default with a \\U00000024-escaped expression",
			doc: changed("        required: false\n        default: \"\"\n      own-hosts:\n",
				"        required: false\n"+`        default: "\U00000024{{ github.head_ref }}"`+"\n      own-hosts:\n"),
			rule:  "unreadable",
			lines: markerLines(`        default: "\U00000024{{ github.head_ref }}"` + "\n"),
		},
		{
			name: "an input default with a \\x7b-escaped opening brace",
			doc: changed("        required: false\n        default: \"\"\n      own-hosts:\n",
				"        required: false\n"+`        default: "$\x7b{ github.head_ref }}"`+"\n      own-hosts:\n"),
			rule:  "unreadable",
			lines: markerLines(`        default: "$\x7b{ github.head_ref }}"` + "\n"),
		},
	}
}

func TestCheckMutations(t *testing.T) {
	t.Parallel()

	src := fixture(t, validFixture)

	for _, tc := range checkCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := tc.doc(t, src)
			wantLines := tc.lines(t, doc)

			got := calledcheck.Check([]byte(doc))
			if len(got) == 0 {
				t.Fatalf("Check() returned no violation, want one with rule %s at line %v", tc.rule, wantLines)
			}

			for _, v := range got {
				if v.Rule != tc.rule && (tc.altRule == "" || v.Rule != tc.altRule) {
					if tc.altRule != "" {
						t.Errorf("Check() violation = %+v, want rule %q or %q", v, tc.rule, tc.altRule)
					} else {
						t.Errorf("Check() violation = %+v, want rule %q", v, tc.rule)
					}
				}

				found := false
				for _, line := range wantLines {
					if v.Line == line {
						found = true
					}
				}

				if !found {
					t.Errorf("Check() violation = %+v, want line one of %v", v, wantLines)
				}

				if v.Message == "" {
					t.Errorf("Check() violation = %+v, want a message", v)
				}
			}
		})
	}
}

func TestCheckUnreadable(t *testing.T) {
	t.Parallel()

	src := fixture(t, validFixture)

	type unreadableCase struct {
		name  string
		doc   func(t *testing.T, src string) string
		lines func(t *testing.T, src string) []int
	}

	tests := []unreadableCase{
		{
			name: "an anchor and an alias",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n",
					"          GOFLAGS: &flags -mod=readonly\n          GOPROXY: *flags\n")
			},
			lines: markerLines("          GOFLAGS: &flags -mod=readonly\n", "          GOPROXY: *flags\n"),
		},
		{
			name: "a tab",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "    runs-on: ubuntu-latest\n", "\truns-on: ubuntu-latest\n")
			},
			lines: markerLines("\truns-on: ubuntu-latest\n"),
		},
		{
			name: "a second document",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return src + "---\nname: second\n"
			},
			lines: markerLines("---\n"),
		},
		{
			name: "a tag",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "    runs-on: ubuntu-latest\n", "    runs-on: !!str ubuntu-latest\n")
			},
			lines: markerLines("    runs-on: !!str ubuntu-latest\n"),
		},
		{
			name: "an unknown step key",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "      - name: Check which agent-ci commit was called\n",
					"      - name: Check which agent-ci commit was called\n        unknown-key: x\n")
			},
			lines: markerLines("        unknown-key: x\n"),
		},
		{
			name: "a duplicate key",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "    runs-on: ubuntu-latest\n", "    runs-on: ubuntu-latest\n    runs-on: ubuntu-latest\n")
			},
			lines: func(t *testing.T, src string) []int {
				t.Helper()

				return []int{lineOfNth(t, src, "    runs-on: ubuntu-latest\n", 2)}
			},
		},
		{
			name: "a duplicate key below the job level",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "          ref: ${{ job.workflow_sha }}\n",
					"          ref: ${{ job.workflow_sha }}\n          ref: ${{ job.workflow_sha }}\n")
			},
			lines: func(t *testing.T, src string) []int {
				t.Helper()

				return []int{lineOfNth(t, src, "          ref: ${{ job.workflow_sha }}\n", 2)}
			},
		},
		{
			name: "a merge key",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "    runs-on: ubuntu-latest\n",
					"    runs-on: &base ubuntu-latest\n    <<: *base\n")
			},
			lines: markerLines("    runs-on: &base ubuntu-latest\n", "    <<: *base\n"),
		},
		{
			name: "an alias without an anchor",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "    runs-on: ubuntu-latest\n", "    runs-on: *missing\n")
			},
			lines: markerLines("    runs-on: *missing\n"),
		},
		{
			name: "a flow mapping for jobs",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "jobs:\n", "jobs: {}\n")
			},
			lines: markerLines("jobs: {}\n"),
		},
		{
			name: "a flow sequence for a job's steps",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "    steps:\n", "    steps: []\n")
			},
			lines: markerLines("    steps: []\n"),
		},
		{
			name: "a flow mapping for a job",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "  review:\n", "  review: {name: AI review}\n")
			},
			lines: markerLines("  review: {name: AI review}\n"),
		},
		{
			name: "a flow mapping for a step",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src, "      - name: Review the pull request\n", "      - {name: Review the pull request}\n")
			},
			lines: markerLines("      - {name: Review the pull request}\n"),
		},
		{
			name: "a job without steps",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				const marker = "    steps:\n"

				idx := strings.Index(src, marker)
				if idx < 0 {
					t.Fatalf("a job without steps: %q was not found", marker)
				}

				return src[:idx]
			},
			lines: markerLines("  review:\n"),
		},
		{
			name: "no jobs",
			doc: func(t *testing.T, _ string) string {
				t.Helper()

				return "name: AI review\non:\n  workflow_call:\n"
			},
			lines: nil,
		},
		{
			name: "a folded block scalar for uses",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src,
					"      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out the project's base branch, as data\n        uses: >-\n          actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n")
			},
			lines: markerLines("        uses: >-\n"),
		},
		{
			name: "a literal block scalar for uses",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src,
					"      - name: Check out the project's base branch, as data\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n",
					"      - name: Check out the project's base branch, as data\n        uses: |\n          actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n")
			},
			lines: markerLines("        uses: |\n"),
		},
		{
			name: "a folded block scalar for the mint step's uses",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src,
					"      - name: Mint the reviewer App's token\n        id: app\n        uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n",
					"      - name: Mint the reviewer App's token\n        id: app\n        uses: >-\n          actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc\n")
			},
			lines: markerLines("        uses: >-\n"),
		},
		{
			name: "a with: that is a block scalar",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src,
					"        with:\n          path: project\n          persist-credentials: false\n",
					"        with: >-\n          path: project\n          persist-credentials: false\n")
			},
			lines: markerLines("        with: >-\n"),
		},
		{
			name: "a with: that is a sequence",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				return mutate(t, src,
					"        with:\n          path: project\n          persist-credentials: false\n",
					"        with:\n          - path: project\n          - persist-credentials: false\n")
			},
			lines: func(t *testing.T, src string) []int {
				t.Helper()

				return []int{
					lineOf(t, src, "        with:\n          - path: project\n"),
					lineOf(t, src, "          - path: project\n"),
				}
			},
		},

		// Review round 4 (issues #986, #1000), U: a block-scalar env value at
		// step level is refused as unreadable at its key's line, so no env
		// value escapes the line scans.
		{
			name: "a step env block scalar holding the pull request head's sha",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          EVT: >-\n            ${{ github.event.pull_request.head.sha }}\n")

				return mutate(t, doc, "      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Read the step env\n        run: python3 -c 'import sys; print(sys.argv[1])' \"$EVT\"\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			lines: markerLines("          EVT: >-\n"),
		},
		{
			name: "a step env block scalar holding github.event_path",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          EVT: >-\n            ${{ github.event_path }}\n")

				return mutate(t, doc, "      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Read the step env\n        run: python3 -c 'import sys; print(sys.argv[1])' \"$EVT\"\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			lines: markerLines("          EVT: >-\n"),
		},
		{
			name: "a step env block scalar holding github.head_ref",
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n          EVT: >-\n            ${{ github.head_ref }}\n")

				return mutate(t, doc, "      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Read the step env\n        run: python3 -c 'import sys; print(sys.argv[1])' \"$EVT\"\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			lines: markerLines("          EVT: >-\n"),
		},
	}

	for _, header := range []string{">", ">-", "|", "|-", ">+", "|+"} {
		entry := "          STEP_EVT: " + header + "\n            ${{ github.event.pull_request.head.sha }}\n"

		tests = append(tests, unreadableCase{
			name: "a step env block scalar with header " + header,
			doc: func(t *testing.T, src string) string {
				t.Helper()

				doc := mutate(t, src,
					"          CALLED_SHA: ${{ job.workflow_sha }}\n",
					"          CALLED_SHA: ${{ job.workflow_sha }}\n"+entry)

				return mutate(t, doc, "      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n",
					"      - name: Read the step env\n        run: python3 -c 'import sys; print(sys.argv[1])' \"$STEP_EVT\"\n"+
						"      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n")
			},
			lines: markerLines("          STEP_EVT: " + header + "\n"),
		})
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := tc.doc(t, src)

			var wantLines []int
			if tc.lines != nil {
				wantLines = tc.lines(t, doc)
			}

			got := calledcheck.Check([]byte(doc))
			if len(got) == 0 {
				t.Fatalf("Check() returned no violation, want an unreadable rule")
			}

			for _, v := range got {
				if v.Rule != "unreadable" {
					t.Errorf("Check() violation = %+v, want rule unreadable", v)
				}

				if len(wantLines) != 0 {
					found := false
					for _, line := range wantLines {
						if v.Line == line {
							found = true
						}
					}

					if !found {
						t.Errorf("Check() violation = %+v, want line one of %v", v, wantLines)
					}
				}

				if v.Message == "" {
					t.Errorf("Check() violation = %+v, want a message", v)
				}
			}
		})
	}
}
