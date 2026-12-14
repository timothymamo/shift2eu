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

// RuleAction is the id of the rule that holds a step's action to the
// allow-list.
const RuleAction = "action"

// allowedActions are the actions a step may run (allow-list, review round 2,
// A'), each at a 40-hex commit: the ones agent-ci's file at c247fc5f runs. A
// pin bump that adds another fails the check until it is reviewed here.
var allowedActions = []string{"actions/checkout", "actions/setup-go", "actions/create-github-app-token"}

// commitRef is a uses: ref of a full commit.
var commitRef = regexp.MustCompile(`^[0-9a-f]{40}$`)

// headRef is a step line, its bracket dereferences read as dots, that reaches
// the pull request's code: its ref in any form, or a command that fetches,
// checks out, reads or applies it.
var headRef = regexp.MustCompile(`(?i)refs/pull/|\bpull/[^/\s]+/(?:head|merge)\b|pull/\$\{\{|` +
	`\bgh\s+pr\s+(?:checkout|diff|view)\b|\bgit\s+apply\b`)

// eventRef is a reference to the event's payload or the head branch, the
// whole github.event included: outside the job's if:, only the pull request's
// number, as an env: value no script line reads, is allowed (allow-list,
// review round 2, B').
var eventRef = regexp.MustCompile(`(?i)\bgithub\s*\.\s*(?:event(?:\s*\.\s*[A-Za-z0-9_.-]+|\b)|head_ref\b)`)

// allowedEventRef is the one payload reference a step may hold, as an env:
// value.
const allowedEventRef = "github.event.pull_request.number"

// bracketDeref is an expression's dereference by a quoted name, ['name'],
// which reads as .name.
var bracketDeref = regexp.MustCompile(`\[\s*'([^'\]]*)'\s*\]`)

// secretRef is what an expression, its bracket dereferences read as dots,
// must not name before the build and the install: a secret, or any steps
// reference but the pin step's two outputs (allowedStepsRef), toJSON(steps)
// included (allow-list, review round 2, B').
var secretRef = regexp.MustCompile(`(?i)\bsecrets\b|\bsteps\b`)

// allowedStepsRef is the one steps reference an expression may hold before
// the install: the Claude Code pin step's version and integrity outputs.
var allowedStepsRef = regexp.MustCompile(`\bsteps\.claude-code-pin\.outputs\.(?:version|integrity)\b`)

// appTokenUses is a line that mints an App token, as the file spells it; a
// step's uses: is also read unquoted (mints).
var appTokenUses = regexp.MustCompile(`(?i)\buses:\s*["']?actions/create-github-app-token\b`)

// The build's and the install's scripts, each exactly the script of its step
// in agent-ci's file at c247fc5f (review round 2, C'): a comment, an echo or
// an if false block elsewhere never counts as either.
const (
	buildScript   = `go build -trimpath -o "${RUNNER_TEMP}/aireview" ./ci/aireview`
	installScript = `agent-ci/.github/scripts/install-claude-code.sh "${RUNNER_TEMP}/claude-code" "@anthropic-ai/claude-code-linux-x64@${CLAUDE_CODE_PIN_VERSION}" "${CLAUDE_CODE_PIN_INTEGRITY}"`
)

// derefs reads an expression's bracket dereferences as dots.
func derefs(s string) string {
	return bracketDeref.ReplaceAllString(s, ".$1")
}

// unquote returns a scalar's value: a single-quoted scalar with each doubled
// quote read as one, a double-quoted one without escapes, or a plain one as it is; ok is
// false for a quoted scalar it cannot read (an escape, no closing quote, or
// text after it but a comment).
func unquote(v string) (string, bool) {
	if v == "" || (v[0] != '"' && v[0] != '\'') {
		return v, true
	}

	q := v[0]

	var b strings.Builder

	for i := 1; i < len(v); i++ {
		c := v[i]

		switch {
		case q == '"' && c == '\\':
			return "", false
		case c == q && q == '\'' && i+1 < len(v) && v[i+1] == '\'':
			b.WriteByte('\'')
			i++
		case c == q:
			rest := strings.TrimSpace(v[i+1:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return "", false
			}

			return b.String(), true
		default:
			b.WriteByte(c)
		}
	}

	return "", false
}

// scalar returns an entry's inline scalar, unquoted; ok is false for a block
// scalar, a mapping, a sequence or a quoted scalar unquote cannot read.
func scalar(e *entry) (string, bool) {
	if e.isBlock || e.mapping != nil || e.items != nil {
		return "", false
	}

	return unquote(e.value)
}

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

	exempt, mints := map[int]bool{}, map[int]bool{}

	for _, job := range jobs {
		steps := find(job.mapping, "steps").items
		out = append(out, actions(steps)...)
		out = append(out, checkoutRef(job, steps, raw)...)

		for _, s := range steps {
			if strings.Contains(usesOf(s), "create-github-app-token") {
				mints[find(s.mapping, "uses").num-1] = true
			}
		}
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

	out = append(out, secretLines(raw, exempt, mints)...)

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

			if bad := stepShape(s); bad != nil {
				return nil, bad
			}
		}
	}

	return jobs.mapping, nil
}

// stepShape refuses a step's uses: that is no inline scalar it can read, and
// a with: that is no block mapping: the rules compare their values, so a value
// they cannot read fails closed.
func stepShape(s *item) *Violation {
	if uses := find(s.mapping, "uses"); uses != nil {
		if _, ok := scalar(uses); !ok {
			return unreadable(uses.num, "a uses: that is no plain or quoted scalar without escapes")
		}
	}

	if with := find(s.mapping, "with"); with != nil && (with.mapping == nil || with.isBlock || with.items != nil) {
		return unreadable(with.num, "a with: that is no block mapping")
	}

	return nil
}

// usesOf returns a step's action, unquoted and in lower case, "" for none.
func usesOf(s *item) string {
	uses := find(s.mapping, "uses")
	if uses == nil {
		return ""
	}

	v, _ := scalar(uses)

	return strings.ToLower(v)
}

// actions holds rule action, and rule checkout-ref's part on actions, over a
// job's steps: every step's action is one of allowedActions at a 40-hex
// commit; an action named checkout that is not actions/checkout is a
// checkout-ref violation, any other an action violation.
func actions(steps []*item) []Violation {
	var out []Violation

	for _, s := range steps {
		e := find(s.mapping, "uses")
		if e == nil {
			continue
		}

		v, _ := scalar(e)
		name, ref, _ := strings.Cut(v, "@")
		name = strings.ToLower(name)

		switch {
		case slices.Contains(allowedActions, name) && commitRef.MatchString(ref):
			if name == "actions/checkout" {
				out = append(out, checkoutWith(find(s.mapping, "with"))...)
			}
		case strings.Contains(name, "checkout"):
			out = append(out, Violation{Line: e.num, Rule: RuleCheckoutRef, Message: fmt.Sprintf(
				"uses: %s: a checkout by an action other than actions/checkout at a 40-hex commit, whose ref and repository the rule cannot hold", e.value)})
		default:
			out = append(out, Violation{Line: e.num, Rule: RuleAction, Message: fmt.Sprintf(
				"uses: %s: want one of %s, each at a 40-hex commit: the actions agent-ci's called workflow runs", e.value, strings.Join(allowedActions, ", "))})
		}
	}

	return out
}

// checkoutRef holds rule checkout-ref's line part over a job's steps: no step
// line names the pull request's ref or runs a command that fetches, checks
// out, reads or applies it, and the event's payload is named only as
// allowedEventRef, as the value of an env: variable (the job's or a step's)
// that no script line of the job names.
func checkoutRef(job *entry, steps []*item, raw []string) []Violation {
	var out []Violation

	var scripts []string

	for _, s := range steps {
		for _, i := range runLines(s) {
			scripts = append(scripts, raw[i])
		}
	}

	envLines := envValueLines(find(job.mapping, "env"))

	for _, s := range steps {
		for k, v := range envValueLines(find(s.mapping, "env")) {
			envLines[k] = v
		}
	}

	check := func(i int) {
		l := derefs(raw[i])
		if headRef.MatchString(l) {
			out = append(out, headViolation(i, raw))
		}

		for _, m := range eventRef.FindAllString(l, -1) {
			ref := strings.ToLower(strings.Join(strings.Fields(m), ""))
			if name, ok := envLines[i]; ok && ref == allowedEventRef && !namedIn(name, scripts) {
				continue
			}

			out = append(out, Violation{Line: i + 1, Rule: RuleCheckoutRef, Message: fmt.Sprintf(
				"%s names %s: outside the job's if:, a step names the event's payload only as %s, the value of an env: variable no script line names",
				strings.TrimSpace(raw[i]), m, allowedEventRef)})
		}
	}

	lines := make([]int, 0, len(envLines))
	for i := range envLines {
		lines = append(lines, i)
	}

	slices.Sort(lines)

	for _, i := range lines {
		check(i)
	}

	for _, s := range steps {
		for i := s.first; i <= s.last; i++ {
			if _, ok := envLines[i]; !ok {
				check(i)
			}
		}
	}

	return out
}

func headViolation(i int, raw []string) Violation {
	return Violation{Line: i + 1, Rule: RuleCheckoutRef, Message: fmt.Sprintf(
		"%s reaches the pull request's code (its ref, or a command that fetches, checks out, reads or applies it): nothing of the pull request is checked out, fetched or built",
		strings.TrimSpace(raw[i]))}
}

// envValueLines returns the document index of each of an env: mapping's
// lines, with its variable's name.
func envValueLines(env *entry) map[int]string {
	out := map[int]string{}
	if env == nil {
		return out
	}

	for _, e := range env.mapping {
		out[e.num-1] = e.key
	}

	return out
}

// namedIn reports whether a script line names a variable, as a word.
func namedIn(name string, scripts []string) bool {
	re := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`)

	return slices.ContainsFunc(scripts, re.MatchString)
}

// runLines returns the indexes in the document of a step's script lines.
func runLines(s *item) []int {
	run := find(s.mapping, "run")
	if run == nil {
		return nil
	}

	if !run.isBlock {
		return []int{run.num - 1}
	}

	out := make([]int, 0, len(run.block))
	for _, l := range run.block {
		out = append(out, l.num-1)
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

		if v, ok := scalar(e); !ok || v != want || ref == nil || repo == nil {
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

	text, ok := unquote(cond.value)
	if !ok {
		return []Violation{{Line: cond.num, Rule: RuleGuard, Message: "the job " + job.key + "'s if: is a quoted scalar this check cannot read"}}
	}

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

	if v, ok := scalar(env); !ok || v != reviewEnvironment {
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
		v, _ := unquote(run.value)

		return v
	}

	parts := make([]string, 0, len(run.block))
	for _, l := range run.block {
		parts = append(parts, l.text)
	}

	return strings.Join(parts, "\n")
}

// isScript reports whether a step's whole script is exactly script.
func isScript(s *item, script string) bool {
	return strings.TrimSpace(runText(s)) == script
}

// buildFirst finds a job's build and install steps, each by its whole script
// (buildScript, installScript), and returns the steps after the install, the
// only ones that may hold a secret; with either missing, or the install
// before the build, it returns the violation and every step, so the job's
// steps draw no other message of the rule.
func buildFirst(job *entry, steps []*item) ([]Violation, []*item) {
	build, install := -1, -1

	for i, s := range steps {
		if build < 0 && isScript(s, buildScript) {
			build = i
		}

		if install < 0 && isScript(s, installScript) {
			install = i
		}
	}

	if build < 0 || install < 0 {
		return []Violation{{Line: job.num, Rule: RuleSecretBeforeBuild, Message: "the job " + job.key +
			": the build or the CLI install step was not found, so no step can be shown to hold no secret before them"}}, steps
	}

	if install <= build {
		return []Violation{{Line: steps[install].num, Rule: RuleSecretBeforeBuild, Message: "the job " + job.key +
			": the CLI install step runs before the reviewer's build, want the build, then the install, then the first secret"}}, steps
	}

	return nil, steps[install+1:]
}

// exprScanner follows ${{ ... }} expressions over the document's lines: a
// '}}' inside a single-quoted string literal (a doubled quote its escaped
// quote) closes none, over as many lines as the expression runs.
type exprScanner struct {
	inExpr, inStr bool
}

// segments returns the parts of l inside an expression.
func (x *exprScanner) segments(l string) []string {
	var out []string

	start := 0
	if !x.inExpr {
		start = -1
	}

	for i := 0; i < len(l); i++ {
		switch {
		case !x.inExpr:
			if strings.HasPrefix(l[i:], "${{") {
				x.inExpr, start = true, i+3
				i += 2
			}
		case x.inStr:
			if l[i] == '\'' {
				if i+1 < len(l) && l[i+1] == '\'' {
					i++
				} else {
					x.inStr = false
				}
			}
		case l[i] == '\'':
			x.inStr = true
		case strings.HasPrefix(l[i:], "}}"):
			out = append(out, l[start:i])
			x.inExpr, start = false, -1
			i++
		}
	}

	if x.inExpr && start >= 0 {
		out = append(out, l[start:])
	}

	return out
}

// secretLines holds rule secret-before-build on every line but exempt's: no
// expression names a secret or any steps reference but the Claude Code pin
// step's version and integrity outputs, and no step mints an App token (mints
// are the uses: lines of such steps). An expression may run over several
// lines.
func secretLines(raw []string, exempt, mints map[int]bool) []Violation {
	var out []Violation

	var x exprScanner

	for i, l := range raw {
		if exempt[i] {
			x = exprScanner{}

			continue
		}

		hit := mints[i] || appTokenUses.MatchString(l)

		for _, seg := range x.segments(l) {
			if secretRef.MatchString(allowedStepsRef.ReplaceAllString(derefs(seg), "")) {
				hit = true
			}
		}

		if hit {
			out = append(out, Violation{Line: i + 1, Rule: RuleSecretBeforeBuild, Message: fmt.Sprintf(
				"%s names a secret or a steps reference (but steps.claude-code-pin.outputs.version or .integrity), or mints a token, before the reviewer is built and the CLI installed (or outside the steps, where it reaches every step)",
				strings.TrimSpace(l))})
		}
	}

	return out
}
