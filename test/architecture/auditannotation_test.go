package architecture_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// auditAnnotationSteps are the model job's three model-free steps whose lines name the paths they read
// (issue #863): the step that locks the upload action's tree and the runner's nodes, the step that records
// their digests, and the step that verifies them. They run before and after the model session, and every
// path they print is one the runner image, the workflow, or a process the session left behind chose.
var auditAnnotationSteps = []string{
	"Make the upload action's tree and the runner's node immutable",
	"Record the upload action's digests",
	"Verify the upload action's digests",
}

// auditAnnotationEchoMark is how a line of the three steps may start the annotation it prints: the runner
// reads the words after echo, quoted or not, as the ::error command's text, so only those words are the
// annotation.
const auditAnnotationEchoMark = "echo "

// auditAnnotationValueExpansions are the expansions an ::error line may print as the step holds them,
// because the value is no path and a name cannot reach it, each with why in the comment above it:
//
//   - ${aowner} and ${amode}: the uid and the mode the step's own `stat -c '%u %a'` printed of a directory,
//     a decimal and an octal number (or empty where the read failed, which the rule refuses), never a name;
//   - ${flags}: the first word of the step's own lsattr line, the flag letters lsattr writes
//     ("----i---------e-------"), never a name;
//   - ${#nodes[@]}: the number of nodes the step's own glob matched, a count.
//
// A value that is a path is printed through one of the two renderings below instead, so this list stays
// short and every entry is a value the runner image or the session cannot word (issue #863's review round 3,
// audit finding A1).
var auditAnnotationValueExpansions = []string{
	"${aowner}",
	"${amode}",
	"${flags}",
	"${#nodes[@]}",
}

// TestScheduledSecurityAuditWorkflowRendersThePercentOfEveryAnnotationPath pins one rule over the model
// job's three model-free steps: every path an ::error line prints, and every name those lines read - the
// node a step shows beside its path, the entries of the upload action's tree, the runner root
// /srv/audit/node.paths records - renders the path's control characters AND % as ? (issue #882's two items,
// issue #863's review round 2, findings 1 and 2, and its round 3 audit finding A1).
//
// Replacing the control characters keeps a refusal one line, so a name holding a newline starts no second
// workflow command. Replacing % as well is what keeps a name holding a literal %0A from breaking the
// annotation's text over lines: GitHub un-escapes %0A after it has parsed the command line, so the text the
// maintainer reads is not the text the step printed. The two renderings are one rule and one substitution
// each (${x//[[:cntrl:]%]/?}, tr '[:cntrl:]%' '?'), so the step that renders a name with the control
// characters alone - the shape the four node refusals had before issue #882, and the rest of the two steps'
// names still have - is refused here, in whichever of the three steps it sits.
//
// The rule is the annotation's whole text, not just the renderings it happens to hold: every ${...} and
// $(...) an ::error line prints is one of the two renderings, a value that is no path (the list above), or a
// variable the step rendered first (x="${y//[[:cntrl:]%]/?}", printed as ${x} or with a literal suffix
// stripped, ${x%/bin/node}). A raw expansion therefore fails it too, wherever it sits: the verify step
// printed the recorded runner root as ${recorded%%"${nl}"*} in seven ::error lines, and a root the record
// step accepted with a literal %0A in its name was the exact break of #882 (a) that this rule now refuses
// (issue #863's review round 3, audit finding A1). The bare and the backtick shapes of the same break, and a
// name the step assigns a rendering and something else beside, are refused too (issue #863's review round 3,
// findings 2 and 3, and audit finding B2); auditAnnotationRefusals judges both this workflow and the small
// synthetic steps of TestAuditAnnotationRefusalsJudgesAStep.
func TestScheduledSecurityAuditWorkflowRendersThePercentOfEveryAnnotationPath(t *testing.T) {
	t.Parallel()

	document := string(readRepositoryFile(t, auditWorkflow))

	for _, name := range auditAnnotationSteps {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			code := auditStepCode(t, document, auditWorkflow, "      - name: "+name)

			for _, refusal := range auditAnnotationRefusals(code) {
				t.Errorf("%s's step %q, line %d: %s (issue #882, issue #863's review rounds 2 and 3, audit finding A1)", auditWorkflow, name, refusal.line, refusal.problem)
			}
		})
	}
}

// auditAnnotationRefusal is one way a step's lines break the rule: the step-relative line that breaks it,
// the text the rule names, and what the rule wants there instead, with why.
type auditAnnotationRefusal struct {
	line    int
	text    string
	problem string
}

// TestAuditAnnotationRefusalsJudgesAStep pins the rule on small synthetic steps, one shape each, so a shape
// the workflow does not hold today cannot slip through it later (issue #863's review round 3, findings 2 and
// 3, and audit finding B2). Each row is a step's own lines: the annotation's text is the words after echo,
// quoted or not; a bare $name may print only a variable every assignment of which renders the path, and only
// after that rendering; a positional parameter, a backtick substitution, an assignment that renders a path
// and appends a raw value beside the rendering, and a second, raw assignment of a rendered name are all
// refused.
func TestAuditAnnotationRefusalsJudgesAStep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		code []string
		// want are the texts the rule names, one per refusal, in the order the lines break it.
		want []string
	}{
		{
			name: "a rendering printed through the step's own variable",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
		},
		{
			name: "the step's own rendered variable, printed bare",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`echo "::error title=Audit model::the runner node check found $shown, which is no regular file: see runbook step 10"`,
			},
		},
		{
			name: "a bare name the step never rendered",
			code: []string{
				`echo "::error title=Audit model::the runner root check found a root other than the one /srv/audit/node.paths records, $recorded: see runbook step 10"`,
			},
			want: []string{"$recorded"},
		},
		{
			name: "a positional parameter",
			code: []string{
				`echo "::error title=Audit model::the runner root check found a root other than the one $1 records: see runbook step 10"`,
			},
			want: []string{"$1"},
		},
		{
			name: "an unquoted annotation printing a raw expansion",
			code: []string{
				`echo ::error title=Audit model::the runner root check found a root other than the one ${recorded} records: see runbook step 10`,
			},
			want: []string{"${recorded}"},
		},
		{
			name: "an unquoted annotation printing a rendering",
			code: []string{
				`echo ::error title=Audit model::the runner node check found ${node//[[:cntrl:]%]/?}, which is no regular file: see runbook step 10`,
			},
		},
		{
			name: "a backtick substitution",
			code: []string{
				"echo \"::error title=Audit model::the node set check found `cat /srv/audit/node.paths`: see runbook step 10\"",
			},
			want: []string{"`cat /srv/audit/node.paths`"},
		},
		{
			name: "an assignment that renders a path and appends a raw value",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}${recorded}"`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a second, raw assignment of a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`shown="${node}"`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a print before the assignment that renders the name",
			code: []string{
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
				`shown="${node//[[:cntrl:]%]/?}"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a value that is no path",
			code: []string{
				`echo "::error title=Audit model::the cache directory check found a directory with owner ${aowner} and mode ${amode}: see runbook step 10"`,
			},
		},
		{
			name: "a rendering that replaces the control characters alone",
			code: []string{
				`echo "::error title=Audit model::the runner node check found ${node//[[:cntrl:]]/?}, which is no regular file: see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::the runner node check found ${node//[[:cntrl:]]/?}, which is no regular file: see runbook step 10"`,
				"${node//[[:cntrl:]]/?}",
			},
		},
		{
			name: "a tr that replaces the control characters alone",
			code: []string{
				`echo "::error title=Audit model::the entries are: $(find /home/runner/work -mindepth 1 -printf '%p ' | tr '[:cntrl:]' '?')see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::the entries are: $(find /home/runner/work -mindepth 1 -printf '%p ' | tr '[:cntrl:]' '?')see runbook step 10"`,
				"$(find /home/runner/work -mindepth 1 -printf '%p ' | tr '[:cntrl:]' '?')",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, refusal := range auditAnnotationRefusals(tc.code) {
				got = append(got, refusal.text)
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("auditAnnotationRefusals(%q) reported the texts below, want the ones the rule names (-want +got):\n%s", tc.code, diff)
			}
		})
	}
}

// auditAnnotationRefusals judges one step's lines against the rule, the control characters alone and the raw
// expansions of the ::error lines it prints (issue #882, issue #863's review rounds 2 and 3).
func auditAnnotationRefusals(code []string) []auditAnnotationRefusal {
	var refusals []auditAnnotationRefusal

	rendered := auditAnnotationRenderedVariables(code)

	for i, line := range code {
		if strings.Contains(line, "[[:cntrl:]]/?}") {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "renders a name with the control characters alone: want every path expansion of the step to replace ${x//[[:cntrl:]%]/?}, so a name holding a %0A, which GitHub un-escapes in an annotation's text, breaks no line of it (issue #882, issue #863's review round 2, findings 1 and 2)",
			})
		}

		if strings.Contains(line, "tr '[:cntrl:]' '?'") {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "prints the upload action's entries with a tr that replaces the control characters alone: want the tr to replace tr '[:cntrl:]%' '?' too, so an entry holding a %0A breaks no line of the annotation's text (issue #882, issue #863's review round 2, finding 2)",
			})
		}

		text, ok := auditAnnotationEchoText(line)
		if !ok {
			continue
		}

		for _, expansion := range auditAnnotationExpansions(text) {
			if auditAnnotationExpansionSafe(expansion, rendered) {
				continue
			}

			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    expansion,
				problem: "prints the expansion " + expansion + " in its ::error line: want every ${...} and $(...) an ::error line prints to be a rendering (${x//[[:cntrl:]%]/?}, or a pipeline holding tr '[:cntrl:]%' '?'), a variable the step rendered first, or a value that is no path (" + auditAnnotationValueExpansionList() + "): a raw expansion prints a path the runner image or a session chose with its control characters and % as they are, so GitHub un-escapes a %0A in it into a line break, or a newline in it starts a second workflow command (issue #882, issue #863's review round 3, audit finding A1)",
			})
		}
	}

	return refusals
}

// auditAnnotationEchoText returns the text the line prints as its ::error annotation, and whether the line
// prints one at all: the words after echo ", which are the annotation's text alone. A line that says
// echo "::error nowhere prints no annotation, whatever else it holds (issue #863's review round 3).
func auditAnnotationEchoText(line string) (string, bool) {
	at := strings.Index(line, auditAnnotationEchoMark+`"::error`)
	if at < 0 {
		return "", false
	}

	return line[at+len(`echo "`):], true
}

// auditAnnotationExpansions returns the top-level ${...} and $(...) expansions of text, in the order they
// start, each whole: a nested expansion is part of the one that holds it, never an entry of its own, since
// the outer one is what the line prints or what a rendering covers (issue #863's review round 3).
func auditAnnotationExpansions(text string) []string {
	var out []string

	for i := 0; i+1 < len(text); i++ {
		if text[i] != '$' {
			continue
		}

		var open, close byte

		switch text[i+1] {
		case '{':
			open, close = '{', '}'
		case '(':
			open, close = '(', ')'
		default:
			continue
		}

		depth, j := 0, i+1

		for ; j < len(text); j++ {
			if text[j] == open {
				depth++

				continue
			}

			if text[j] != close {
				continue
			}

			depth--

			if depth == 0 {
				break
			}
		}

		if j >= len(text) {
			// An expansion the line never closes: the whole rest of the text is what it prints.
			return append(out, text[i:])
		}

		out = append(out, text[i:j+1])

		i = j
	}

	return out
}

// auditAnnotationRenderedVariables returns the variables the step renders before it prints them, by name and
// with the line that renders them: a variable assigned a ${...//[[:cntrl:]%]/?} expansion holds a rendering
// of a path, so an ::error line may print it as ${x}, or with a literal prefix or suffix stripped
// (${x%/bin/node}): stripping cannot put a control character or a % back (issue #863's review round 3).
func auditAnnotationRenderedVariables(code []string) map[string]string {
	rendered := make(map[string]string)

	for _, line := range code {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || name == "" || strings.ContainsAny(name, ` "${}`) || !strings.HasPrefix(value, `"${`) {
			continue
		}

		if strings.Contains(value, "//[[:cntrl:]%]/?}") {
			rendered[name] = strings.TrimSpace(line)
		}
	}

	return rendered
}

// auditAnnotationExpansionSafe reports whether an ::error line may print the expansion as the step holds it:
// one of the two renderings, a value that is no path, or a variable the step rendered first (issue #863's
// review round 3, audit finding A1).
func auditAnnotationExpansionSafe(expansion string, rendered map[string]string) bool {
	// ${x//[[:cntrl:]%]/?} is the rendering of a path: the control characters and % become ?.
	if strings.HasPrefix(expansion, "${") && strings.HasSuffix(expansion, "//[[:cntrl:]%]/?}") {
		return true
	}

	// $(... | tr '[:cntrl:]%' '?') is the same rendering, through tr, of a listing's entries.
	if strings.HasPrefix(expansion, "$(") && strings.Contains(expansion, "tr '[:cntrl:]%' '?'") {
		return true
	}

	// $((...)) is a shell arithmetic value: a number, the line count of /srv/audit/node.paths.
	if strings.HasPrefix(expansion, "$((") {
		return true
	}

	for _, allowed := range auditAnnotationValueExpansions {
		if expansion == allowed {
			return true
		}
	}

	for name := range rendered {
		if expansion == "${"+name+"}" {
			return true
		}

		// ${x%...}, ${x%%...}, ${x#...} and ${x##...}: the rendering with a literal prefix or suffix
		// stripped, which cannot put a control character or a % back.
		if rest, ok := strings.CutPrefix(expansion, "${"+name); ok && rest != "" && (rest[0] == '%' || rest[0] == '#') {
			return true
		}
	}

	return false
}

// auditAnnotationValueExpansionList returns the value expansions the ::error lines may print, for a refusal's
// message: the values a step prints as they are, because none of them is a path (issue #863's review round 3).
func auditAnnotationValueExpansionList() string {
	return strings.Join(auditAnnotationValueExpansions, ", ")
}
