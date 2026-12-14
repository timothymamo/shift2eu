package calledcheck

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The rules' ids, as a Violation names them.
const (
	RuleCheckoutRef       = "checkout-ref"
	RuleGuard             = "guard"
	RuleEnvironment       = "environment"
	RuleSecretBeforeBuild = "secret-before-build"
	RuleUnreadable        = "unreadable"
)

// Violation is one broken rule: the line it is on, the rule's id and what is
// wrong. Message may quote the file's text as it is.
type Violation struct {
	Line    int
	Rule    string
	Message string
}

// pinLine is the caller's one pin of agent-ci's called workflow: a 40-hex
// commit and its release's version comment.
var pinLine = regexp.MustCompile(`(?m)^ *uses: timothymamo/agent-ci/\.github/workflows/ai-review\.yml@([0-9a-f]{40}) # v[0-9]+\.[0-9]+\.[0-9]+$`)

// ErrPin is the error of a caller that holds no single pin of the one shape.
var ErrPin = errors.New("the caller holds no single agent-ci pin of the shape uses: timothymamo/agent-ci/.github/workflows/ai-review.yml@<40 hex> # vX.Y.Z")

// Pin returns the agent-ci commit the caller pins, from its one pin line.
func Pin(caller []byte) (string, error) {
	m := pinLine.FindAllStringSubmatch(string(caller), -1)
	if len(m) != 1 {
		return "", fmt.Errorf("%w: it holds %d", ErrPin, len(m))
	}

	return m[0][1], nil
}

// The guard's three conjuncts, each verbatim.
var guardConjuncts = []string{
	"github.event_name == 'pull_request_target'",
	"!github.event.pull_request.draft",
	"github.event.pull_request.head.repo.full_name == github.repository",
}

// stepKeys are the keys a workflow step holds.
var stepKeys = []string{
	"name", "id", "uses", "with", "env", "run", "if", "working-directory",
	"shell", "timeout-minutes", "continue-on-error",
}

const (
	reviewEnvironment = "ai-review"
	agentCIRepository = "${{ job.workflow_repository }}"
	agentCISHA        = "${{ job.workflow_sha }}"
)

// headRef is a step line that reaches the pull request's code: its head, its
// head branch or its ref.
var headRef = regexp.MustCompile(`(?i)github\.event\.pull_request\.head\.|github\.head_ref|refs/pull/|pull/\$\{\{`)

// secretRef is what an expression must not name before the build and the
// install: a secret, or a step's token output.
var secretRef = regexp.MustCompile(`(?i)\bsecrets\b|\bsteps\s*\.\s*[A-Za-z0-9_-]+\s*\.\s*outputs\s*\.\s*token\b`)

// appTokenUses is a step that mints an App token.
var appTokenUses = regexp.MustCompile(`(?i)\buses:\s*["']?actions/create-github-app-token\b`)

// Check returns the called workflow's violations, sorted by line and then
// rule; nil when it holds every rule.
func Check(called []byte) []Violation {
	top, raw, bad := read(string(called))
	if bad != nil {
		return []Violation{*bad}
	}

	jobs, bad := structure(top)
	if bad != nil {
		return []Violation{*bad}
	}

	var out []Violation

	exempt := map[int]bool{}

	for _, job := range jobs {
		steps := find(job.mapping, "steps").items
		out = append(out, checkoutRef(steps, raw)...)
		out = append(out, guard(job)...)
		out = append(out, environment(job)...)

		v, after := buildFirst(job, steps)
		out = append(out, v...)

		for _, s := range after {
			for i := s.first; i <= s.last; i++ {
				exempt[i] = true
			}
		}
	}

	out = append(out, secretLines(raw, exempt)...)

	if len(out) == 0 {
		return nil
	}

	slices.SortStableFunc(out, func(a, b Violation) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}

		return strings.Compare(a.Rule, b.Rule)
	})

	return slices.CompactFunc(out, func(a, b Violation) bool { return a.Line == b.Line && a.Rule == b.Rule })
}

// structure returns the jobs, each a mapping with a sequence of steps whose
// every item is a mapping of a step's keys, or the first way the document
// departs from that.
func structure(top []*entry) ([]*entry, *Violation) {
	jobs := find(top, "jobs")
	if jobs == nil || len(jobs.mapping) == 0 {
		num := 1
		if jobs != nil {
			num = jobs.num
		}

		return nil, unreadable(num, "no jobs: mapping")
	}

	for _, job := range jobs.mapping {
		if job.mapping == nil {
			return nil, unreadable(job.num, "a job that is no mapping")
		}

		steps := find(job.mapping, "steps")
		if steps == nil || len(steps.items) == 0 {
			return nil, unreadable(job.num, "a job with no steps: sequence")
		}

		for _, s := range steps.items {
			if s.mapping == nil {
				return nil, unreadable(s.num, "a step that is no mapping")
			}

			for _, e := range s.mapping {
				if !slices.Contains(stepKeys, e.key) {
					return nil, unreadable(e.num, "a step key "+e.key+" no workflow step has")
				}
			}
		}
	}

	return jobs.mapping, nil
}

// checkoutRef holds rule checkout-ref over a job's steps.
func checkoutRef(steps []*item, raw []string) []Violation {
	var out []Violation

	for _, s := range steps {
		if uses := find(s.mapping, "uses"); uses != nil && strings.HasPrefix(uses.value, "actions/checkout@") {
			out = append(out, checkoutWith(find(s.mapping, "with"))...)
		}

		for i := s.first; i <= s.last; i++ {
			if headRef.MatchString(raw[i]) {
				out = append(out, Violation{Line: i + 1, Rule: RuleCheckoutRef, Message: fmt.Sprintf(
					"%s reaches the pull request's code (its head, its head branch or its ref): nothing of the pull request is checked out, fetched or built",
					strings.TrimSpace(raw[i]))})
			}
		}
	}

	return out
}

// checkoutWith holds a checkout's with:: ref: and repository: only together,
// and then only agent-ci at the called commit.
func checkoutWith(with *entry) []Violation {
	if with == nil {
		return nil
	}

	ref, repo := find(with.mapping, "ref"), find(with.mapping, "repository")
	if ref == nil && repo == nil {
		return nil
	}

	const why = "a checkout with ref: or repository: holds both, exactly repository: " + agentCIRepository +
		" and ref: " + agentCISHA + " (agent-ci at the called commit); the project's checkout holds neither, so it is the base branch"

	var out []Violation

	for _, e := range []*entry{repo, ref} {
		if e == nil {
			continue
		}

		want := agentCISHA
		if e.key == "repository" {
			want = agentCIRepository
		}

		if e.value != want || ref == nil || repo == nil {
			out = append(out, Violation{Line: e.num, Rule: RuleCheckoutRef, Message: fmt.Sprintf("%s: %s: %s", e.key, e.value, why)})
		}
	}

	return out
}

// guard holds rule guard on a job's if:.
func guard(job *entry) []Violation {
	cond := find(job.mapping, "if")
	if cond == nil {
		return []Violation{{Line: job.num, Rule: RuleGuard, Message: "the job " + job.key + " has no if:, want the && chain of " + strings.Join(guardConjuncts, ", ")}}
	}

	text := cond.value
	if cond.isBlock {
		parts := make([]string, 0, len(cond.block))
		for _, l := range cond.block {
			parts = append(parts, l.text)
		}

		text = strings.Join(parts, " ")
	}

	text = strings.Join(strings.Fields(text), " ")
	if inner, ok := strings.CutPrefix(text, "${{"); ok {
		if inner, ok = strings.CutSuffix(inner, "}}"); ok {
			text = strings.TrimSpace(inner)
		}
	}

	if strings.Contains(text, "||") || strings.ContainsAny(text, "()") {
		return []Violation{{Line: cond.num, Rule: RuleGuard, Message: "the job " + job.key + "'s if: holds || or a parenthesis, want a chain of && alone, which every conjunct can only narrow"}}
	}

	var parts []string
	for p := range strings.SplitSeq(text, "&&") {
		parts = append(parts, strings.TrimSpace(p))
	}

	var missing []string

	for _, c := range guardConjuncts {
		if !slices.Contains(parts, c) {
			missing = append(missing, c)
		}
	}

	if len(missing) > 0 {
		return []Violation{{Line: cond.num, Rule: RuleGuard, Message: "the job " + job.key + "'s if: holds no " + strings.Join(missing, ", ") +
			": the review runs on pull_request_target alone, never on a draft or a fork's pull request"}}
	}

	return nil
}

// environment holds rule environment on a job.
func environment(job *entry) []Violation {
	env := find(job.mapping, "environment")
	if env == nil {
		return []Violation{{Line: job.num, Rule: RuleEnvironment, Message: "the job " + job.key + " names no environment:, want " + reviewEnvironment + ", whose secrets only main's copy of the caller reads"}}
	}

	if env.mapping != nil || env.items != nil || env.isBlock || env.value != reviewEnvironment {
		// The value is quoted as it is: the caller escapes what it prints.
		return []Violation{{Line: env.num, Rule: RuleEnvironment, Message: `environment: is "` + env.value + `", want the plain scalar ` + reviewEnvironment + ", whose secrets only main's copy of the caller reads"}}
	}

	return nil
}

// runText is a step's script.
func runText(s *item) string {
	run := find(s.mapping, "run")
	if run == nil {
		return ""
	}

	if !run.isBlock {
		return run.value
	}

	parts := make([]string, 0, len(run.block))
	for _, l := range run.block {
		parts = append(parts, l.text)
	}

	return strings.Join(parts, "\n")
}

// buildFirst finds a job's build and install steps, and returns the steps
// after the later of them, the only ones that may hold a secret; with either
// missing it returns the violation and every step, so the job's steps draw no
// other message of the rule.
func buildFirst(job *entry, steps []*item) ([]Violation, []*item) {
	build, install := -1, -1

	for i, s := range steps {
		text := runText(s)
		if build < 0 && strings.Contains(text, "go build") && strings.Contains(text, "./ci/aireview") {
			build = i
		}

		if install < 0 && strings.Contains(text, "install-claude-code.sh") {
			install = i
		}
	}

	if build < 0 || install < 0 {
		return []Violation{{Line: job.num, Rule: RuleSecretBeforeBuild, Message: "the job " + job.key +
			": the build or the CLI install step was not found, so no step can be shown to hold no secret before them"}}, steps
	}

	return nil, steps[max(build, install)+1:]
}

// secretLines holds rule secret-before-build on every line but exempt's: no
// expression names a secret or a step's token output, and no step mints an
// App token. An expression may run over several lines.
func secretLines(raw []string, exempt map[int]bool) []Violation {
	var out []Violation

	inExpr := false

	for i, l := range raw {
		if exempt[i] {
			inExpr = false

			continue
		}

		hit := appTokenUses.MatchString(l)

		for s := l; s != ""; {
			if !inExpr {
				j := strings.Index(s, "${{")
				if j < 0 {
					break
				}

				s, inExpr = s[j+3:], true

				continue
			}

			seg, rest, closed := strings.Cut(s, "}}")
			if secretRef.MatchString(seg) {
				hit = true
			}

			if !closed {
				break
			}

			s, inExpr = rest, false
		}

		if hit {
			out = append(out, Violation{Line: i + 1, Rule: RuleSecretBeforeBuild, Message: fmt.Sprintf(
				"%s names a secret or a token, or mints one, before the reviewer is built and the CLI installed (or outside the steps, where it reaches every step)",
				strings.TrimSpace(l))})
		}
	}

	return out
}
