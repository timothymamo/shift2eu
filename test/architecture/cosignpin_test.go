package architecture_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// cosignPinWorkflow is the workflow that checks the audit's cosign pin against
// cosign's own signed release (issue #943, ADR 0040's #943 amendment).
const cosignPinWorkflow = ".github/workflows/cosign-pin.yml"

// cosignPinReads is the workflow cosign-pin.yml reads COSIGN_VERSION and
// COSIGN_SHA256 from: the scheduled security audit's, so the pin the audit
// downloads cosign by exists once (issue #943).
const cosignPinReads = ".github/workflows/scheduled-security-audit.yml"

// cosignPinJob is cosign-pin.yml's one job.
const cosignPinJob = "verify-cosign-pin"

// cosignPinScript is the shared decision script the changes step runs (issue
// #1011), and cosignPinPaths are the patterns the step hands it: the audit's
// workflow the pin is read from, this workflow, and the script itself, so a pull
// request that changes the decision runs the full check.
const cosignPinScript = ".github/scripts/pin-paths-changed.sh"

var cosignPinPaths = []string{
	cosignPinReads,
	cosignPinWorkflow,
	cosignPinScript,
}

// cosignPinChangesID is the id of the step that decides whether the change
// touches the cosign pin's paths, and cosignPinChangesGuard the if: condition
// every later step carries.
const (
	cosignPinChangesID    = "changes"
	cosignPinChangesGuard = "steps.changes.outputs.pin != 'false'"
)

// cosignPinInstaller matches the step that installs cosign, by the action's
// name, a commit digest and the version comment Renovate moves with it. The
// digest itself is no part of the pattern: a Renovate bump of the installer
// changes the workflow alone, never this test (ADR 0040, issue #943).
var cosignPinInstaller = regexp.MustCompile(`^sigstore/cosign-installer@[0-9a-f]{40}[ \t]+# v[0-9]+\.[0-9]+\.[0-9]+$`)

// TestCosignPinWorkflow holds cosign-pin.yml's invariants (issue #943): the
// audit's cosign is authentic because its SHA-256 is COSIGN_SHA256, so that pin
// is checked against what cosign signed, with the identity cosign's releases are
// signed by, before the asset is trusted. The workflow runs on every pull
// request, and a pull request runs its own copy of it, so an edit that weakens
// the check would pass its own run unseen: this test is what fails instead, in
// make check, unless the edit changes it too, which shows in the PR's diff
// (ADR 0040's #943 amendment; the same limit as ADR 0033's Claude Code pin).
//
// The check is a function of the workflow's text (cosignPinRefusals), so it can
// run on copies of the file as well as on the file itself (review round 3, A):
// the copies below are weakened in the ways an edit could weaken the check, and
// each one must be refused, with a message naming what it broke. A check that
// matched the joined run: text alone would keep a guard commented out, and one
// that matched a command's words anywhere would keep a flag moved out of the
// command that needs it.
func TestCosignPinWorkflow(t *testing.T) {
	t.Parallel()

	raw := readRepositoryFile(t, cosignPinWorkflow)

	if got := cosignPinRefusals(raw); len(got) != 0 {
		t.Fatalf("%s draws %q, want none: this file is the shape the workflow takes, and every case below is one change from it (ADR 0040, issue #943)", cosignPinWorkflow, got)
	}

	for _, tc := range cosignPinMutations(t, string(raw)) {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := cosignPinRefusals([]byte(tc.doc))
			if len(got) == 0 {
				t.Fatalf("%s with %s draws no message, want one holding %q: a pull request runs its own copy of the workflow, so this test is what refuses the weakened copy (ADR 0040, issue #943)", cosignPinWorkflow, tc.name, tc.want)
			}

			if joined := strings.Join(got, "\n"); !strings.Contains(joined, tc.want) {
				t.Errorf("cosignPinRefusals() = %q for %s, want a message holding %q", got, tc.name, tc.want)
			}
		})
	}
}

// cosignPinMutation is one weakened copy of cosign-pin.yml and the words the
// refusal of it must hold, so that a case cannot pass on a message about
// something else the copy broke.
type cosignPinMutation struct {
	name string
	doc  string
	want string
}

// cosignPinMutations returns the copies of the workflow this test refuses, each
// one change from the file as it stands (review round 3, A): a check commented
// out, a refusal branch that no longer refuses, a flag moved out of the command
// that needs it, a job or a step that may not fail, a second checkout that keeps
// its credentials, a trigger weakened, a shell without its options and an
// installer that installs another cosign. Review round 4's copies add the two
// ways a check still runs and still refuses nothing: a verify-blob command that
// is no longer the command the workflow writes, and a script that ends green or
// carries on from a command that failed (review round 4, B). Review round 5's
// copies add the two ways that scan misses a line it should refuse: a \" that
// opens a phantom quoted span before a || true, and a set +... that turns an
// option back off below the first line (review round 5, B1 and B2).
func cosignPinMutations(t *testing.T, doc string) []cosignPinMutation {
	t.Helper()

	checkout := cosignPinStepUsesLine(t, doc, "actions/checkout@")
	installer := cosignPinStepUsesLine(t, doc, "sigstore/cosign-installer@")
	guardLine := cosignPinGuardLine(t, doc)

	return []cosignPinMutation{
		{
			name: "the verify-blob check commented out",
			doc:  cosignPinReplaced(t, doc, cosignPinVerifyBlobGuard, cosignPinCommented(cosignPinVerifyBlobGuard)),
			want: "cosign verify-blob",
		},
		{
			name: "the release attestation check commented out",
			doc:  cosignPinReplaced(t, doc, cosignPinVerifyAssetGuard, cosignPinCommented(cosignPinVerifyAssetGuard)),
			want: "gh release verify-asset",
		},
		{
			name: "an exit 1 of a refusal branch turned into true",
			doc: cosignPinReplaced(t, doc,
				"            exit 1\n          fi\n"+
					"          sbom=",
				"            true\n          fi\n"+
					"          sbom="),
			want: "refusal branch",
		},
		{
			name: "the signing identity flag moved out of the verify-blob command",
			doc: cosignPinReplaced(t,
				cosignPinReplaced(t, doc,
					cosignPinVerifyAssetGuard,
					cosignPinVerifyAssetGuard+cosignPinMovedIdentityCommand),
				cosignPinIdentityFlag+"\\\n", ""),
			want: "keyless@projectsigstore.iam.gserviceaccount.com",
		},
		{
			name: "continue-on-error on the job",
			doc:  cosignPinReplaced(t, doc, "    timeout-minutes: 10\n", "    timeout-minutes: 10\n    continue-on-error: true\n"),
			want: "continue-on-error",
		},
		{
			name: "a later step gated by if: false instead of the changes output",
			doc:  cosignPinReplaced(t, doc, guardLine, "        if: false\n"),
			want: "if:",
		},
		{
			name: "a later step that is not gated by the changes output",
			doc:  cosignPinReplaced(t, doc, guardLine, ""),
			want: "if:",
		},
		{
			name: "a checkout gated by if: false",
			doc:  cosignPinReplaced(t, doc, checkout, checkout+"        if: false\n"),
			want: "if:",
		},
		{
			name: "a changes step that overrides the shell",
			doc:  cosignPinReplaced(t, doc, "        id: changes\n", "        id: changes\n        shell: bash --noprofile --norc -euo pipefail -f {0}\n"),
			want: "shell:",
		},
		{
			name: "a second checkout that keeps its credentials",
			doc:  cosignPinReplaced(t, doc, checkout, checkout+checkout),
			want: "persist-credentials",
		},
		{
			name: "a checkout that is not two commits deep",
			doc:  cosignPinReplaced(t, doc, "          fetch-depth: 2\n", "          fetch-depth: 1\n"),
			want: "fetch-depth",
		},
		{
			name: "a changes step missing from the job",
			doc:  cosignPinReplaced(t, doc, "        id: changes\n", "        id: other\n"),
			want: "changes",
		},
		{
			name: "a changes step whose run loses a path",
			doc:  cosignPinRunWithoutPattern(t, doc, cosignPinReads),
			want: "exactly",
		},
		{
			name: "a changes step that runs another script",
			doc:  cosignPinRunWithoutScript(t, doc),
			want: "pin-paths-changed.sh",
		},
		{
			name: "push paths without the decision script",
			doc:  cosignPinReplaced(t, doc, "      - .github/scripts/pin-paths-changed.sh\n", ""),
			want: "paths",
		},
		{
			name: "no schedule trigger",
			doc:  cosignPinReplaced(t, doc, cosignPinScheduleTrigger, ""),
			want: "schedule",
		},
		{
			name: "a paths filter under pull_request",
			doc:  cosignPinReplaced(t, doc, "  pull_request:\n", "  pull_request:\n    paths:\n      - site/**\n"),
			want: "paths",
		},
		{
			name: "set -eu in place of set -euo pipefail",
			doc:  cosignPinReplaced(t, doc, "          set -euo pipefail\n", "          set -eu\n"),
			want: "set -euo pipefail",
		},
		{
			name: "a cosign-release override on the installer",
			doc:  cosignPinReplaced(t, doc, installer, installer+"        with:\n          cosign-release: v3.1.5\n"),
			want: "cosign-release",
		},
		// The verify-blob command is pinned whole: a command chained after it, a
		// flag added to it or another positional argument makes it a check of
		// another command than the one the workflow writes, whatever text of the
		// original it still holds (review round 4, B1).
		{
			name: "a || true appended to the verify-blob command",
			doc:  cosignPinReplaced(t, doc, `"${dir}/${sums}"; then`, `"${dir}/${sums}" || true; then`),
			want: "want exactly",
		},
		{
			name: "an --insecure-ignore-tlog flag added to the verify-blob command",
			doc:  cosignPinReplaced(t, doc, cosignPinIdentityFlag+"\\\n", cosignPinIdentityFlag+"\\\n            --insecure-ignore-tlog \\\n"),
			want: "--insecure-ignore-tlog",
		},
		{
			name: "a second positional argument on the verify-blob command",
			doc:  cosignPinReplaced(t, doc, `"${dir}/${sums}"; then`, `"${dir}/${sums}" extra; then`),
			want: "want exactly",
		},
		// A step that ends green, or that carries on from a command that failed,
		// refuses nothing: no exit 0 and no || true and no || : belongs anywhere in
		// the script (review round 4, B2).
		{
			name: "an exit 0 before the first guard",
			doc:  cosignPinReplaced(t, doc, cosignPinGuards[0].first, "          exit 0\n          "+cosignPinGuards[0].first),
			want: "ends the step green",
		},
		{
			name: "a || true appended to the asset's checksum check",
			doc: cosignPinReplaced(t, doc,
				`${dir}/${asset}" | sha256sum --check --strict -; then`,
				`${dir}/${asset}" | sha256sum --check --strict - || true; then`),
			want: "carries on from a command that failed",
		},
		// A backslash outside quotes escapes the byte after it, so a \" opens no
		// quoted span and the || true the shell runs after it is read (review round
		// 5, B1). A set +... turns an option of the first line back off, wherever
		// in the script it stands (review round 5, B2).
		{
			name: "a || true after an escaped quote on the same line",
			doc: cosignPinReplaced(t, doc, "          set -euo pipefail\n",
				"          set -euo pipefail\n          x=\\\"y\\\" || true\n"),
			want: "carries on from a command that failed",
		},
		{
			name: "a set +e after the first line",
			doc:  cosignPinReplaced(t, doc, "          set -euo pipefail\n", "          set -euo pipefail\n          set +e\n"),
			want: "set +e",
		},
		{
			name: "a set +o errexit after the first line",
			doc:  cosignPinReplaced(t, doc, "          set -euo pipefail\n", "          set -euo pipefail\n          set +o errexit\n"),
			want: "set +o errexit",
		},
		{
			name: "a set +o pipefail after the first line",
			doc:  cosignPinReplaced(t, doc, "          set -euo pipefail\n", "          set -euo pipefail\n          set +o pipefail\n"),
			want: "set +o pipefail",
		},
		// A set can turn an option back off in a flag word right after the flag
		// that turned it on: set -u +e is set -u then set +e, and set -o nounset +o
		// errexit turns one option on and another off in one command, so the + word
		// is no word of its own and the scan has to read past the - flags
		// (issue #943's last audit finding).
		{
			name: "a + flag after a - flag in one set",
			doc:  cosignPinReplaced(t, doc, "          set -euo pipefail\n", "          set -euo pipefail\n          set -u +e\n"),
			want: cosignPinSetPlusMessage,
		},
		{
			name: "a set of one option on and another off in flag words",
			doc:  cosignPinReplaced(t, doc, "          set -euo pipefail\n", "          set -euo pipefail\n          set -o nounset +o errexit\n"),
			want: cosignPinSetPlusMessage,
		},
	}
}

// cosignPinSetPlusMessage is the words of the message every set +... draws,
// whatever flag word spells the + option: a mutation that turns an option back
// off is refused by this message and by no other, so a case whose set names its
// + word in no plain set +e form still holds the check to overruling it.
const cosignPinSetPlusMessage = "a set +... turns one of set -euo pipefail's options back off"

// cosignPinReplaced returns doc with old replaced by new, failing when doc does
// not hold old: a mutation that mistypes the workflow would pass its case for
// the wrong reason.
func cosignPinReplaced(t *testing.T, doc, old, new string) string {
	t.Helper()

	if !strings.Contains(doc, old) {
		t.Fatalf("%s holds no %q: a mutation replaces the text the workflow writes, so a copy this test cannot make decides nothing (ADR 0040, issue #943)", cosignPinWorkflow, old)
	}

	return strings.Replace(doc, old, new, 1)
}

// cosignPinRunWithoutPattern returns doc with one pattern removed from the
// changes step's run line, so a copy whose changes step watches fewer paths can
// be refused.
func cosignPinRunWithoutPattern(t *testing.T, doc, pattern string) string {
	t.Helper()

	return cosignPinRewriteChangesRun(t, doc, func(words []string) []string {
		for i := len(words) - 1; i > 0; i-- {
			if words[i] == pattern {
				return append(slices.Clone(words[:i]), words[i+1:]...)
			}
		}

		t.Fatalf("%s's changes step run holds no pattern %q: a mutation removes a path the step must pass", cosignPinWorkflow, pattern)

		return nil
	})
}

// cosignPinRunWithoutScript returns doc with the changes step running another
// script than the shared decision script.
func cosignPinRunWithoutScript(t *testing.T, doc string) string {
	t.Helper()

	return cosignPinRewriteChangesRun(t, doc, func(words []string) []string {
		words[0] = ".github/scripts/other.sh"

		return words
	})
}

// cosignPinRewriteChangesRun rewrites the one line of doc whose command starts
// with the shared decision script, whether it is a run: scalar or a line of a
// run: block, and fails when doc holds no such line. It reads the line's shell
// words with one level of single quotes stripped, and writes every pattern
// argument after the script single-quoted, as the workflow must.
func cosignPinRewriteChangesRun(t *testing.T, doc string, rewrite func([]string) []string) string {
	t.Helper()

	lines := strings.Split(doc, "\n")

	for i, line := range lines {
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		trimmed := strings.TrimSpace(line)
		prefix := ""

		if strings.HasPrefix(trimmed, "run:") {
			prefix = "run: "
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "run:"))
		}

		tokens, _ := cosignPinShellWordList(trimmed)
		if len(tokens) == 0 || tokens[0].text != cosignPinScript {
			continue
		}

		words := make([]string, len(tokens))
		for j, token := range tokens {
			words[j] = token.text
		}

		rewritten := rewrite(words)
		parts := make([]string, len(rewritten))

		for j, word := range rewritten {
			if j == 0 {
				parts[j] = word

				continue
			}

			parts[j] = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}

		lines[i] = indent + prefix + strings.Join(parts, " ")

		return strings.Join(lines, "\n")
	}

	t.Fatalf("%s holds no changes step running %s: a mutation rewrites the decision step's command", cosignPinWorkflow, cosignPinScript)

	return ""
}

// cosignPinCommented returns text with every line commented out, its indentation
// kept: the lines stay in the file, and a check that matches the file's text
// without dropping its comments keeps them too (review round 3, A1).
func cosignPinCommented(text string) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")

	for i, line := range lines {
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		lines[i] = indent + "# " + strings.TrimPrefix(line, indent)
	}

	return strings.Join(lines, "\n") + "\n"
}

// cosignPinStepUsesLine returns the whole line that holds the step using the
// action, with its indentation and its line end, so a mutation adds a step
// beside it without writing the action's digest out here, where Renovate does
// not move it (ADR 0040, issue #943).
func cosignPinStepUsesLine(t *testing.T, doc, action string) string {
	t.Helper()

	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "- uses: "+action) {
			return line + "\n"
		}
	}

	t.Fatalf("%s holds no step using %s: the mutations add a step beside it, and the check holds it (ADR 0040, issue #943)", cosignPinWorkflow, action)

	return ""
}

// cosignPinScheduleTrigger is the workflow's schedule trigger, its cron and the
// comment above it: the weekly run catches an asset replaced under a tag already
// pinned.
const cosignPinScheduleTrigger = "  schedule:\n    - cron: \"0 6 * * 1\" # Mondays, with the Security workflow\n"

// cosignPinGuardLine returns the whole line of doc that guards a later step
// with the changes output, with its indentation and line end, whether the
// condition is written bare or inside a ${{ ... }} expression: a mutation
// replaces the line whichever spelling the workflow uses, so it cannot fail to
// find the text it rewrites. It fails when doc holds no guarded step.
func cosignPinGuardLine(t *testing.T, doc string) string {
	t.Helper()

	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimSpace(line)

		for _, guard := range []string{cosignPinChangesGuard, "${{ " + cosignPinChangesGuard + " }}"} {
			if trimmed == "if: "+guard {
				return line + "\n"
			}
		}
	}

	t.Fatalf("%s holds no step guarded by if: %s or its ${{ ... }} spelling: a mutation rewrites a later step's guard", cosignPinWorkflow, cosignPinChangesGuard)

	return ""
}

// cosignPinIdentityFlag is the signing identity flag as the verify-blob command
// writes it, a \ continuation ending its line.
const cosignPinIdentityFlag = "            --certificate-identity keyless@projectsigstore.iam.gserviceaccount.com "

// cosignPinMovedIdentityCommand is the same flag in a command of its own, below
// the guard: the identity is then no part of the verify-blob the workflow runs,
// and the text of the file still holds it.
const cosignPinMovedIdentityCommand = "          cosign verify-blob --certificate-identity keyless@projectsigstore.iam.gserviceaccount.com \"${dir}/${sums}\"\n"

// cosignPinVerifyBlobGuard is the verify-blob check as cosign-pin.yml writes it:
// the command over its \ continuations, then the branch that refuses a file a
// stranger signed (review round 3, A2 and A3).
const cosignPinVerifyBlobGuard = "          if ! cosign verify-blob --bundle \"${dir}/${sums}.sigstore.json\" \\\n" +
	cosignPinIdentityFlag + "\\\n" +
	"            --certificate-oidc-issuer https://accounts.google.com \"${dir}/${sums}\"; then\n" +
	"            echo \"::error file=${wf}::cosign ${version}: ${sums} is not signed by sigstore/cosign's release signing identity\"\n" +
	"            exit 1\n" +
	"          fi\n"

// cosignPinVerifyAssetGuard is the GitHub attestation check as the workflow
// writes it, with its refusal branch.
const cosignPinVerifyAssetGuard = "          if ! gh release verify-asset \"${version}\" \"${dir}/${asset}\" -R sigstore/cosign; then\n" +
	"            echo \"::error file=${wf}::GitHub's release attestation does not vouch for ${asset} in cosign ${version}\"\n" +
	"            exit 1\n" +
	"          fi\n"

// cosignPinRefusals returns one message for every way raw, the text of
// cosign-pin.yml, departs from the shape issue #943 gives it, and none for the
// file as it stands. It reads the document with the strict line reader
// (test/internal/yamlread), drops the run: script's comment lines before it
// matches anything (a commented-out check is no check), and holds each check to
// the refusal branch that must follow it, so no text is read out of its place
// (review round 3, A1 and A2).
func cosignPinRefusals(raw []byte) []string {
	lines, err := yamlread.SplitLines(raw)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v: the workflow is a YAML document this check reads (ADR 0040, issue #943)", cosignPinWorkflow, err)}
	}

	var out []string

	fail := func(format string, args ...any) {
		out = append(out, fmt.Sprintf(format, args...))
	}

	// on: names pull_request with no filter below or beside it: a path-filtered
	// workflow reports nothing on the pull requests outside its paths, so the
	// maintainer could never make its job a required check (ADR 0040), and the
	// schedule is what catches an asset replaced under a tag already pinned.
	on, err := yamlread.Walk(lines, "on")
	if err != nil {
		return append(out, fmt.Sprintf("%s has no on: trigger block: %v (ADR 0040, issue #943)", cosignPinWorkflow, err))
	}

	triggers, err := yamlread.Mapping(on)
	if err != nil {
		return append(out, fmt.Sprintf("%s: on: %v (ADR 0040, issue #943)", cosignPinWorkflow, err))
	}

	pullRequest, push := -1, -1
	scheduled := false

	for i, trigger := range triggers {
		switch trigger.Key {
		case "pull_request":
			pullRequest = i
		case "push":
			push = i
		case "schedule":
			scheduled = true
		}
	}

	switch {
	case pullRequest < 0:
		fail("%s does not run on pull_request: the check must report on every pull request, so that it can be a required check (ADR 0040, issue #943)", cosignPinWorkflow)
	case triggers[pullRequest].Value != "" || len(triggers[pullRequest].Block) != 0:
		fail("%s runs on pull_request with a filter (%q, %d lines below it): a paths filter reports nothing on the pull requests outside its paths, so the check could not be required (ADR 0040, issue #943)",
			cosignPinWorkflow, triggers[pullRequest].Value, len(triggers[pullRequest].Block))
	}

	if !scheduled {
		fail("%s has no schedule: trigger: the weekly run is what catches an asset replaced under a tag already pinned, which Renovate reports only as a digest PR (ADR 0040, issue #943)", cosignPinWorkflow)
	}

	if push < 0 {
		fail("%s has no push: trigger: a push to main re-checks what was merged when the pin's paths changed (issue #1011)", cosignPinWorkflow)
	} else {
		pushFields, err := yamlread.Mapping(triggers[push].Block)
		if err != nil {
			fail("%s: on.push: %v (issue #1011)", cosignPinWorkflow, err)
		} else {
			branches := []string{}

			if entry, ok := cosignPinFindEntry(pushFields, "branches"); ok {
				if values, err := yamlread.List(entry); err == nil {
					branches = values
				} else {
					fail("%s: on.push.branches: %v (issue #1011)", cosignPinWorkflow, err)
				}
			}

			if !slices.Contains(branches, "main") {
				fail("%s's on.push: does not filter branches to main (%v): a push to main re-checks a merge that changed the pin (issue #1011)", cosignPinWorkflow, branches)
			}

			pathsEntry, ok := cosignPinFindEntry(pushFields, "paths")
			if !ok {
				fail("%s's on.push: has no paths: filter naming %v, so a push to main could not re-check the paths the decision watches (issue #1011)", cosignPinWorkflow, cosignPinPaths)
			} else if values, err := yamlread.List(pathsEntry); err != nil {
				fail("%s's on.push.paths: %v (issue #1011)", cosignPinWorkflow, err)
			} else {
				for _, want := range cosignPinPaths {
					if !slices.Contains(values, want) {
						fail("%s's on.push.paths: %v misses %q: the push paths must list the same paths the changes step watches, including the decision script itself (issue #1011)", cosignPinWorkflow, values, want)
					}
				}
			}
		}
	}

	// permissions: {} at the top level, so no scope reaches a job that does not
	// ask for it. The reader refuses {} as a scalar, so the line's own value is
	// what this reads.
	top, err := yamlread.Mapping(lines)
	if err != nil {
		return append(out, fmt.Sprintf("%s's top level: %v (ADR 0040, issue #943)", cosignPinWorkflow, err))
	}

	permission := ""

	for _, entry := range top {
		if entry.Key == "permissions" {
			permission = strings.TrimSpace(entry.Value)
		}
	}

	if permission != "{}" {
		fail("%s's top-level permissions: is %q, want {}: every scope the job needs is in the job's own permissions: (ADR 0040, issue #943)", cosignPinWorkflow, permission)
	}

	// The job reads the checksums file and the release's attestation with
	// contents: read, and nothing else.
	jobScopes, err := yamlread.Walk(lines, "jobs", cosignPinJob, "permissions")
	if err != nil {
		return append(out, fmt.Sprintf("%s has no jobs.%s.permissions: %v: the check reads the release and its attestation and writes nothing (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, err))
	}

	scopes, err := cosignPinScopes(jobScopes)
	if err != nil {
		return append(out, fmt.Sprintf("%s: jobs.%s.permissions: %v (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, err))
	}

	if want := map[string]string{"contents": "read"}; !equalStringMap(scopes, want) {
		fail("%s's %s job holds permissions: %q, want exactly %q: the check reads the release and its attestation and writes nothing (ADR 0040, issue #943)",
			cosignPinWorkflow, cosignPinJob, scopes, want)
	}

	job, err := yamlread.Walk(lines, "jobs", cosignPinJob)
	if err != nil {
		return append(out, fmt.Sprintf("%s has no jobs.%s: %v (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, err))
	}

	jobEntries, err := yamlread.Mapping(job)
	if err != nil {
		return append(out, fmt.Sprintf("%s: jobs.%s: %v (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, err))
	}

	// A job or a step that may fail without failing, or not run at all, reports
	// a pin it never checked: the refusal must be the job's own failure.
	var steps *yamlread.Entry

	for i, entry := range jobEntries {
		switch entry.Key {
		case "if":
			fail("%s gives the %s job an if: (%q): a skipped job reports nothing on the run it skips, so its status check cannot be required, and it verifies no pin while it is skipped (ADR 0040, issue #943)",
				cosignPinWorkflow, cosignPinJob, entry.Value)
		case "continue-on-error":
			fail("%s gives the %s job continue-on-error: (%q): a check that fails would leave the job green, so the pin would go unverified while the run reported success (ADR 0040, issue #943)",
				cosignPinWorkflow, cosignPinJob, entry.Value)
		case "steps":
			steps = &jobEntries[i]
		}
	}

	if steps == nil {
		return append(out, fmt.Sprintf("%s has no jobs.%s.steps (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob))
	}

	items, err := yamlread.Sequence(steps.Block)
	if err != nil {
		return append(out, fmt.Sprintf("%s: jobs.%s.steps: %v (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, err))
	}

	type stepInfo struct {
		num      int
		id       string
		uses     string
		hasIf    bool
		ifValue  string
		hasRun   bool
		run      yamlread.Entry
		hasShell bool
		shell    string
	}

	checkouts, installers := 0, 0
	checkoutIdx, changesIdx := -1, -1

	var stepInfos []stepInfo

	for idx, item := range items {
		entries, err := yamlread.Mapping(item.Lines)
		if err != nil {
			return append(out, fmt.Sprintf("%s: jobs.%s.steps (line %d): %v (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, item.Num, err))
		}

		step := make(map[string]yamlread.Entry, len(entries))

		for _, entry := range entries {
			step[entry.Key] = entry
		}

		info := stepInfo{num: item.Num}

		if entry, ok := step["if"]; ok {
			info.hasIf = true
			if value, err := yamlread.Single(entry); err == nil {
				info.ifValue = value
			} else {
				info.ifValue = entry.Value
			}
		}

		if entry, ok := step["id"]; ok {
			if value, err := yamlread.Single(entry); err == nil {
				info.id = value
			} else {
				fail("%s: jobs.%s.steps (line %d): id:: %v (issue #1011)", cosignPinWorkflow, cosignPinJob, item.Num, err)
			}
		}

		if entry, ok := step["continue-on-error"]; ok {
			fail("%s gives the step on line %d continue-on-error: (%q): the step's failure would leave the job green, so a pin that does not match its release would pass the check (ADR 0040, issue #943)",
				cosignPinWorkflow, item.Num, entry.Value)
		}

		uses, checkedOut := step["uses"]
		if !checkedOut {
			if run, ok := step["run"]; ok {
				info.hasRun = true
				info.run = run

				if entry, ok := step["shell"]; ok {
					info.hasShell = true
					info.shell = entry.Value
				}
			}

			stepInfos = append(stepInfos, info)

			continue
		}

		info.uses = uses.Value

		switch {
		case strings.HasPrefix(uses.Value, "actions/checkout@"):
			checkouts++

			if checkoutIdx < 0 {
				checkoutIdx = idx
			}

			if !cosignPinPersistsNoCredentials(step) {
				fail("%s's checkout on line %d has no with: persist-credentials: false: the job needs the repository's files and no push credential, and the step's token is one the script never reads (ADR 0040, issue #943)",
					cosignPinWorkflow, item.Num)
			}

			if value, ok := cosignPinWithScalar(step, "fetch-depth"); !ok || value != "2" {
				fail("%s's checkout on line %d sets fetch-depth: %q, want 2: the changes step diffs the merge commit against its first parent (issue #1011)",
					cosignPinWorkflow, item.Num, value)
			}
		case strings.HasPrefix(uses.Value, "sigstore/cosign-installer@"):
			installers++

			if !cosignPinInstaller.MatchString(uses.Value) {
				fail("%s installs cosign with %q, want sigstore/cosign-installer@<40 hex> and a trailing # v<semver>: the action is pinned by digest like every other, and its version comment is what Renovate moves (ADR 0040, issue #943)",
					cosignPinWorkflow, uses.Value)
			}

			if with, ok := step["with"]; ok {
				if err := cosignPinNoReleaseOverride(with, fail); err != nil {
					return append(out, fmt.Sprintf("%s: %v (ADR 0040, issue #943)", cosignPinWorkflow, err))
				}
			}
		}

		stepInfos = append(stepInfos, info)
	}

	switch {
	case checkouts == 0:
		fail("%s's %s job runs no actions/checkout: the script reads %s from the checkout, so the pin would be read from no file at all (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, cosignPinReads)
	case installers == 0:
		fail("%s installs no cosign: cosign verifies the checksums file with the release's signing identity, and the cosign that does it is the action's own, pinned by digest, never the binary the pin is about (ADR 0040, issue #943)", cosignPinWorkflow)
	}

	rawLines := strings.Split(string(raw), "\n")

	changes := 0

	for idx, info := range stepInfos {
		if info.id != cosignPinChangesID {
			continue
		}

		changes++
		changesIdx = idx

		if info.hasIf {
			fail("%s's changes step on line %d carries if: %q, want none: the decision must run on every event (issue #1011)",
				cosignPinWorkflow, info.num, info.ifValue)
		}

		if info.hasShell {
			fail("%s's changes step on line %d carries shell: %q, want none: the step runs under bash's default shell, and every pattern argument is single-quoted so no shell override is needed (issue #1011)",
				cosignPinWorkflow, info.num, info.shell)
		}

		if !info.hasRun {
			fail("%s's changes step on line %d has no run:, want %s with exactly the pin's paths %v (issue #1011)",
				cosignPinWorkflow, info.num, cosignPinScript, cosignPinPaths)

			continue
		}

		text, err := cosignPinStepRunText(rawLines, info.run)
		if err != nil {
			fail("%s's changes step on line %d run:: %v (issue #1011)", cosignPinWorkflow, info.num, err)

			continue
		}

		words, reason := cosignPinDecisionWords(text)
		if reason != "" {
			fail("%s's changes step on line %d runs %q, %s (issue #1011)",
				cosignPinWorkflow, info.num, text, reason)

			continue
		}

		if len(words) == 0 || words[0] != cosignPinScript {
			fail("%s's changes step on line %d runs %q, want %s with exactly the pin's paths %v (issue #1011)",
				cosignPinWorkflow, info.num, text, cosignPinScript, cosignPinPaths)

			continue
		}

		got := slices.Clone(words[1:])
		slices.Sort(got)
		want := slices.Clone(cosignPinPaths)
		slices.Sort(want)

		if !slices.Equal(got, want) {
			fail("%s's changes step on line %d runs %s with paths %v, want exactly %v: a pull request that changes the decision script or a path it watches must run the full check (issue #1011)",
				cosignPinWorkflow, info.num, cosignPinScript, got, want)
		}
	}

	if changes != 1 {
		fail("%s's %s job holds %d steps with id: %s, want exactly one deciding whether the change touches the cosign pin (issue #1011)",
			cosignPinWorkflow, cosignPinJob, changes, cosignPinChangesID)
	}

	if changesIdx >= 0 && checkoutIdx >= 0 && changesIdx != checkoutIdx+1 {
		fail("%s's changes step on line %d is not the step right after the checkout on line %d: the decision reads the diff of the checkout it follows (issue #1011)",
			cosignPinWorkflow, stepInfos[changesIdx].num, stepInfos[checkoutIdx].num)
	}

	if changesIdx >= 0 {
		for idx, info := range stepInfos {
			if idx < changesIdx && info.hasIf {
				fail("%s's step on line %d before the changes step carries if: %q, want none: every step up to and including the decision must run on every event so the decision reads the checkout's merge commit (issue #1011)",
					cosignPinWorkflow, info.num, info.ifValue)
			}

			if idx <= changesIdx {
				continue
			}

			if !info.hasIf {
				fail("%s's step on line %d has no if: guard %q: it must run only when the changes step says the pin may have changed (issue #1011)",
					cosignPinWorkflow, info.num, cosignPinChangesGuard)

				continue
			}

			if info.ifValue != cosignPinChangesGuard && info.ifValue != "${{ "+cosignPinChangesGuard+" }}" {
				fail("%s's step on line %d carries if: %q, want %q: a step that skips itself on another condition verifies no pin, and the job then reports a run in which nothing was checked (issue #1011)",
					cosignPinWorkflow, info.num, info.ifValue, cosignPinChangesGuard)
			}
		}
	}

	verifyRuns := 0

	var script yamlread.Entry

	shell := ""

	for idx, info := range stepInfos {
		if !info.hasRun || idx == changesIdx {
			continue
		}

		verifyRuns++
		script = info.run
		shell = info.shell
	}

	if verifyRuns != 1 {
		return append(out, fmt.Sprintf("%s's %s job holds %d run: steps besides the changes step, want exactly one: the check is one script, so no part of it stands in a step of its own that a pull request could change beside it (ADR 0040, issue #943)",
			cosignPinWorkflow, cosignPinJob, verifyRuns))
	}

	if shell != "" && shell != "bash" {
		fail("%s runs its check with shell: %q, want no shell: at all or bash: the script is written for bash's set -euo pipefail and the guard's [[ ]], where another shell refuses no download (ADR 0040, issue #943)", cosignPinWorkflow, shell)
	}

	body, err := yamlread.LiteralBlock(rawLines, script)
	if err != nil {
		return append(out, fmt.Sprintf("%s: jobs.%s's run: %v: the step's run: | block is the shell this check reads (ADR 0040, issue #943)", cosignPinWorkflow, cosignPinJob, err))
	}

	// No ${{ }} expression reaches a run: body: the values the script reads come
	// from the files and the environment it names, as in the audit's workflow.
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "${{") {
			fail("%s's run: script holds %q: a ${{ }} expression is expanded before the shell runs, so what it names is no value the script reads, and a pull request could edit it beside the check it hides (ADR 0040, issue #943)",
				cosignPinWorkflow, strings.TrimSpace(line))
		}
	}

	// A comment line is no code: the checks below read the script without them,
	// so a guard commented out is a guard missing (review round 3, A1).
	code := cosignPinCode(body)
	commands := strings.Split(code, "\n")

	first := ""

	for _, line := range commands {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			first = trimmed

			break
		}
	}

	if first != "set -euo pipefail" {
		fail("%s's script starts %q, want set -euo pipefail: an unset variable or a failing command before the last guard would carry on into the next check (ADR 0040, issue #943)", cosignPinWorkflow, first)
	}

	// A script that can carry on from a command that failed verifies nothing: an
	// exit 0 anywhere ends the step green, a || true or || : outside quotes
	// swallows the failure of the command before it, and a set +e, set +o errexit
	// or set +o pipefail turns an option of the first line back off, so a guard
	// that found the worst still reports a pass (review round 4, B2; review round
	// 5, B2). All three are read outside quotes: the accepted script's assignment
	// on the line that reads the pin holds a || true of its own inside "$(...)",
	// whose failure the guard below it reads, so that one carries nothing on.
	for _, line := range commands {
		run := cosignPinUnquoted(line)

		if strings.Contains(run, "exit 0") {
			fail("%s's run: script holds %q: an exit 0 ends the step green, so a check that found the worst reports a pass (ADR 0040, issue #943)",
				cosignPinWorkflow, strings.TrimSpace(line))
		}

		if cosignPinSetPlus.MatchString(run) {
			fail("%s's run: script holds %q: a set +... turns one of set -euo pipefail's options back off, so a command that failed carries on into the next check (ADR 0040, issue #943)",
				cosignPinWorkflow, strings.TrimSpace(line))
		}

		if cosignPinCarryOn.MatchString(run) {
			fail("%s's run: script holds %q: a || true or || : outside quotes carries on from a command that failed; keep it inside the $(...) whose guard follows (ADR 0040, issue #943)",
				cosignPinWorkflow, strings.TrimSpace(line))
		}
	}

	for _, want := range []struct {
		name string
		text string
	}{
		{"both values come from the audit's workflow", "wf=" + cosignPinReads},
		{"COSIGN_VERSION is read from the audit's workflow as a release tag", `pin COSIGN_VERSION '^v[0-9]+\.[0-9]+\.[0-9]+$'`},
		{"COSIGN_SHA256 is read from the audit's workflow as a lowercase hex SHA-256", `pin COSIGN_SHA256 '^[0-9a-f]{64}$'`},
		{"the signed file must hold this version's sbom line", `sbom="${asset}_${version#v}_linux_amd64.sbom.json"`},
		{"the signed file's one line for the asset is read", `want="$(awk -v f="${asset}" '$2 == f { print $1 }' "${dir}/${sums}")"`},
	} {
		if !strings.Contains(code, want.text) {
			fail("%s's run: script holds no %q: %s (ADR 0040, issue #943)", cosignPinWorkflow, want.text, want.name)
		}
	}

	for _, guard := range cosignPinGuards {
		cosignPinCheckGuard(fail, code, guard)
	}

	return out
}

// cosignPinGuard is one check of the script: name says what it checks, first is
// the head of the line its if stands on, and want is the whole command the guard
// runs, whole, when its \ continuations make the command more than one line. A
// guard of one line is its own line and sets no want: the command it must run is
// that line, whole (review round 3, A2 and A3; review round 4, B1).
type cosignPinGuard struct {
	name  string
	first string
	want  string
}

// command returns the whole command guard must run.
func (g cosignPinGuard) command() string {
	if g.want != "" {
		return g.want
	}

	return g.first
}

// cosignPinVerifyBlobCommand is the verify-blob command as cosign-pin.yml joins
// it over its \ continuations: pinned whole, so a flag added to it, one moved
// out of it, another positional argument or a command chained after it is
// another command than the one the workflow writes, whatever text of it a
// looser check would still find (review round 4, B1).
const cosignPinVerifyBlobCommand = `if ! cosign verify-blob --bundle "${dir}/${sums}.sigstore.json" ` +
	`--certificate-identity keyless@projectsigstore.iam.gserviceaccount.com ` +
	`--certificate-oidc-issuer https://accounts.google.com "${dir}/${sums}"; then`

// cosignPinGuards are the script's checks, each held together with the branch
// that refuses what it finds: the if ...; then line, the echo "::error ..." line
// that names the cause, the exit 1 that fails the step and the fi, each whole
// and in that order (review round 3, A2). A check whose branch is commented out,
// run together onto one line or turned into a command that carries on refuses
// nothing, whatever its condition.
var cosignPinGuards = []cosignPinGuard{
	{
		name:  "the pin read from the audit's workflow is set on exactly one line",
		first: `if [ -z "${lines}" ] || [ "$(printf '%s\n' "${lines}" | wc -l)" -ne 1 ]; then`,
	},
	{
		name:  "the pin read from the audit's workflow has the shape its regex gives",
		first: `if ! [[ "${REPLY}" =~ $2 ]]; then`,
	},
	{
		name:  "the checksums file is verified with its Sigstore bundle",
		first: "if ! cosign verify-blob",
		want:  cosignPinVerifyBlobCommand,
	},
	{
		name:  "the signed file holds this version's sbom line",
		first: `if [ "$(awk -v f="${sbom}" '$2 == f' "${dir}/${sums}" | wc -l)" -ne 1 ]; then`,
	},
	{
		name:  "the signed file's single line for the asset is a SHA-256",
		first: `if ! [[ "${want}" =~ ^[0-9a-f]{64}$ ]]; then`,
	},
	{
		name:  "the pin is compared with the signed file's line",
		first: `if [ "${digest}" != "${want}" ]; then`,
	},
	{
		name:  "the asset itself is checked against the pin",
		first: `if ! echo "${digest}  ${dir}/${asset}" | sha256sum --check --strict -; then`,
	},
	{
		name:  "GitHub's release attestation is checked for the asset",
		first: `if ! gh release verify-asset "${version}" "${dir}/${asset}" -R sigstore/cosign; then`,
	},
}

// cosignPinCheckGuard holds one guard of the script, read from code, to its
// command and to the refusal branch right after it. The command is the if's own
// line and every line its \ continuations carry, joined, and it must be the
// whole command the guard is written as: a flag on one of those lines is a flag
// of the command, one anywhere else in the step is not, and one that is no part
// of the command the workflow writes is another check (review round 3, A2 and
// A3; review round 4, B1).
func cosignPinCheckGuard(fail func(string, ...any), code string, guard cosignPinGuard) {
	command, after, found := cosignPinCommand(code, guard.first)
	if !found {
		fail("%s's run: script holds no guard %q: %s (ADR 0040, issue #943)", cosignPinWorkflow, guard.first, guard.name)

		return
	}

	if want := guard.command(); command != want {
		fail("%s's guard %q runs %q, want exactly %q: the command is the check the workflow runs, so a flag added to it, one moved out of it, another positional argument or a command chained after it makes it another check (ADR 0040, issue #943)",
			cosignPinWorkflow, guard.first, command, want)
	}

	if !cosignPinBranchHolds(after) {
		fail("%s's guard %q stands without its refusal branch: want an echo \"::error ...\" line, then exit 1, then fi, each whole and right after the guard, so a check that finds the worst still fails the step (ADR 0040, issue #943)",
			cosignPinWorkflow, guard.first)
	}
}

// cosignPinCommand returns the command whose first line starts with first, its
// \ continuation lines joined to it, and the lines after it.
func cosignPinCommand(code, first string) (command string, after []string, found bool) {
	lines := strings.Split(code, "\n")

	for i, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), first) {
			continue
		}

		parts := make([]string, 0, 3)

		j := i
		for ; j < len(lines); j++ {
			if body, ok := strings.CutSuffix(lines[j], `\`); ok {
				parts = append(parts, strings.TrimSpace(body))

				continue
			}

			parts = append(parts, strings.TrimSpace(lines[j]))

			break
		}

		return strings.Join(parts, " "), lines[j+1:], true
	}

	return "", nil, false
}

// cosignPinBranchHolds reports whether after, the lines below a guard, start
// with its refusal branch: an echo "::error ..." line, an exit 1 line and a fi
// line, each whole and in that order, so no two of them are one command.
func cosignPinBranchHolds(after []string) bool {
	kept := make([]string, 0, len(after))

	for _, line := range after {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}

	switch {
	case len(kept) < 3:
		return false
	case !strings.HasPrefix(kept[0], `echo "::error `):
		return false
	case kept[1] != "exit 1":
		return false
	default:
		return kept[2] == "fi"
	}
}

// cosignPinCarryOn matches a || that swallows the failure of the command before
// it: || true and || : (review round 4, B2).
var cosignPinCarryOn = regexp.MustCompile(`\|\|[ \t]*(?:true|:)(?:\z|[^A-Za-z0-9_])`)

// cosignPinSetPlus matches a set +... as a command of its own: set +e, set +o
// errexit and set +o pipefail each turn one of set -euo pipefail's options back
// off, wherever in the script they stand (review round 5, B2). A + flag needs no
// word of its own either: set -u +e and set -o nounset +o errexit turn an option
// on and another off in one command, so the scan reads past the - flags before
// the + word (issue #943's last audit finding, as shellOptionOff in
// test/architecture/internal/check/auditworkflow.go reads it).
var cosignPinSetPlus = regexp.MustCompile(`(?:^|[\s;&|(])set[ \t]+(?:[^\n;&|#]*[ \t])?\+[A-Za-z]`)

// cosignPinUnquoted returns line with every single- and double-quoted span taken
// out, so a scan of what it returns reads the words the shell runs and no text
// of a message: the accepted script's "$(...)" on the line that reads the pin
// holds a || true whose failure the guard below reads, and an error message
// names words that must not be refused as code (review round 4, B2). A backslash
// outside quotes escapes the byte after it, so a \" or \' there opens no quoted
// span and the words the shell runs after it are still read (review round 5, B1).
func cosignPinUnquoted(line string) string {
	var kept strings.Builder

	var quote byte

	for i := 0; i < len(line); i++ {
		c := line[i]

		switch {
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote == 0 && c == '\\':
			i++ // the escaped byte is no quote of its own, so no span opens here
		case quote != 0 && c == '\\' && quote == '"':
			i++ // the escaped byte is no quote and no code of its own
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0:
			kept.WriteByte(c)
		}
	}

	return kept.String()
}

// cosignPinCode returns the script's code, every whole comment line dropped: a
// check commented out is no check, and a commented copy stands in for no command
// (review round 3, A1).
func cosignPinCode(body string) string {
	kept := make([]string, 0, len(body))

	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		kept = append(kept, line)
	}

	return strings.Join(kept, "\n")
}

// cosignPinScopes reads a permissions: block as scopes and values, one entry
// each.
func cosignPinScopes(lines []yamlread.Line) (map[string]string, error) {
	entries, err := yamlread.Mapping(lines)
	if err != nil {
		return nil, err
	}

	scopes := make(map[string]string, len(entries))

	for _, entry := range entries {
		value, err := yamlread.Single(entry)
		if err != nil {
			return nil, err
		}

		scopes[entry.Key] = value
	}

	return scopes, nil
}

// cosignPinFindEntry returns the entry of entries for key, and false when
// entries holds none.
func cosignPinFindEntry(entries []yamlread.Entry, key string) (yamlread.Entry, bool) {
	for _, entry := range entries {
		if entry.Key == key {
			return entry, true
		}
	}

	return yamlread.Entry{}, false
}

// cosignPinWithScalar returns the scalar value of key in the step's with:
// block, and false when the step has no with: block or it does not set key.
func cosignPinWithScalar(step map[string]yamlread.Entry, key string) (string, bool) {
	with, ok := step["with"]
	if !ok {
		return "", false
	}

	entries, err := yamlread.Mapping(with.Block)
	if err != nil {
		return "", false
	}

	entry, ok := cosignPinFindEntry(entries, key)
	if !ok {
		return "", false
	}

	value, err := yamlread.Single(entry)
	if err != nil {
		return "", false
	}

	return value, true
}

// cosignPinPersistsNoCredentials reports whether the checkout step carries
// persist-credentials: false: the job needs the repository's files, and no step
// of it pushes with the token the checkout would leave behind.
func cosignPinPersistsNoCredentials(step map[string]yamlread.Entry) bool {
	value, ok := cosignPinWithScalar(step, "persist-credentials")

	return ok && value == "false"
}

// cosignPinStepRunText reads a step's run: value as the shell runs it: a
// literal block's body or the scalar on the key's line.
func cosignPinStepRunText(rawLines []string, run yamlread.Entry) (string, error) {
	if run.Value == "|" {
		return yamlread.LiteralBlock(rawLines, run)
	}

	return yamlread.Single(run)
}

// cosignPinShellWord is one shell word of the changes step's command line: its
// text with one level of single quotes stripped, whether that pair covered the
// whole word, and the word as written.
type cosignPinShellWord struct {
	text         string
	singleQuoted bool
}

// cosignPinShellWordList splits one command line into shell words, stripping one
// level of single quotes from a word written in them, and returns the reason
// when a quote does not close or stands inside a word. Whitespace separates
// words; it knows no other quoting, because the workflow's decision step writes
// its pattern arguments in single quotes alone.
func cosignPinShellWordList(line string) ([]cosignPinShellWord, string) {
	var words []cosignPinShellWord

	for i := 0; i < len(line); {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}

		if i >= len(line) {
			break
		}

		if line[i] == '\'' {
			end := strings.IndexByte(line[i+1:], '\'')
			if end < 0 {
				return nil, fmt.Sprintf("a single quote never closes in %q", line)
			}

			closeAt := i + 1 + end
			if closeAt+1 < len(line) && line[closeAt+1] != ' ' && line[closeAt+1] != '\t' {
				return nil, fmt.Sprintf("a single-quoted word has text after its closing quote in %q", line)
			}

			words = append(words, cosignPinShellWord{text: line[i+1 : closeAt], singleQuoted: true})
			i = closeAt + 1

			continue
		}

		start := i
		for i < len(line) && line[i] != ' ' && line[i] != '\t' {
			if line[i] == '\'' {
				return nil, fmt.Sprintf("a single quote stands inside a word in %q; write each pattern argument as one single-quoted word", line)
			}

			i++
		}

		words = append(words, cosignPinShellWord{text: line[start:i]})
	}

	return words, ""
}

// cosignPinDecisionWords returns the shell words of the changes step's run:
// script and the reason when it is not one command line with every pattern
// argument single-quoted. The one-line form is the pinned contract: a second
// command line, a set line or a backslash continuation is refused, as is any
// word holding a glob character (*, ? or [) without single quotes, so bash
// expands no pattern into the checkout's files.
func cosignPinDecisionWords(text string) ([]string, string) {
	var line string

	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if line != "" {
			return nil, fmt.Sprintf("runs more than one command line (%q and %q), want exactly one: a second command line, a set line or a continuation is no part of the decision step (issue #1011)", line, trimmed)
		}

		if strings.HasSuffix(trimmed, `\`) {
			return nil, fmt.Sprintf("continues its command onto another line with a backslash (%q), want exactly one command line: the one-line form is the pinned contract (issue #1011)", trimmed)
		}

		line = trimmed
	}

	if line == "" {
		return nil, "runs no command line, want exactly one (issue #1011)"
	}

	tokens, reason := cosignPinShellWordList(line)
	if reason != "" {
		return nil, fmt.Sprintf("cannot read its command line: %s (issue #1011)", reason)
	}

	words := make([]string, len(tokens))

	for i, token := range tokens {
		if strings.ContainsAny(token.text, "*?[") && !token.singleQuoted {
			return nil, fmt.Sprintf("passes %q without single quotes, want '%s': bash would expand a glob character (*, ? or [) into the checkout's files before the script sees it (issue #1011)", token.text, token.text)
		}

		if i > 0 && !token.singleQuoted {
			return nil, fmt.Sprintf("passes %q without single quotes, want '%s': single-quote every pattern argument so bash hands the pattern itself to the script (issue #1011)", token.text, token.text)
		}

		words[i] = token.text
	}

	return words, ""
}

// cosignPinNoReleaseOverride fails for every with: key of the installer that
// asks for another cosign release than the one the action ships and verifies.
func cosignPinNoReleaseOverride(with yamlread.Entry, fail func(string, ...any)) error {
	entries, err := yamlread.Mapping(with.Block)
	if err != nil {
		return fmt.Errorf("the installer's with: %w", err)
	}

	for _, entry := range entries {
		if entry.Key == "cosign-release" {
			fail("%s asks the installer for cosign %q with a with: cosign-release: override: the action verifies the cosign it installs, and an override takes that verification's place (ADR 0040, issue #943)",
				cosignPinWorkflow, entry.Value)
		}
	}

	return nil
}

// equalStringMap reports whether want and got hold the same keys and values.
func equalStringMap(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}

	for key, value := range want {
		if got[key] != value {
			return false
		}
	}

	return true
}
