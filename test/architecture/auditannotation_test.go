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
// reads the words after echo as the ::error command's text, so only those words are the annotation, and a line
// that prints one in any other form - printf, echo -e, an echo whose text starts outside double quotes - is
// refused (issue #863's audit, finding N1). The rule judges an annotation only when the whole of it sits
// inside one pair of double quotes: an opening quote, inner quotes only escaped or inside a ${...}, $(...) or
// `...` substitution, and one closing quote that nothing but whitespace and then a command of its own -
// nothing, a redirection, ;, && or || - follows. A line that prints one unquoted is refused, because bash
// pathname-expands an unquoted word after substituting it, and a rendering keeps *, ? and [, so a rendering of
// a name holding one of them is a pattern whose matching directory entry is printed raw, and a bare $name
// word-splits on the value's whitespace (issue #863's audit, findings L1 and L1b).
const auditAnnotationEchoMark = "echo "

// auditAnnotationErrorWord is the first word of an annotation's text: a line that says echo and then another
// word prints no ::error command, whatever the rest of it holds (issue #863's review round 3, finding 2).
const auditAnnotationErrorWord = "::error"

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
//
// The bare forms are refused unless they are the step's own rendered variable: an unquoted $name word-splits
// on the value's whitespace, so ${name} is the shape that shows the rule what the line prints, and $shown may
// stand for ${shown} alone, inside a double-quoted annotation, once every assignment of shown renders the path,
// the step words it nowhere else, and that line comes first.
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
// 3, and audit findings B2, L1, L1b, L2 and N1): each row is a step's own lines, and the annotation's text is
// the words after echo, which the rule judges only when the whole of them sits inside one pair of double
// quotes - a quote that closes again before the text's end leaves the rest unquoted, and the line is refused
// on its own, since bash pathname-expands an unquoted word after substituting it, so a rendering of a name
// holding a glob character prints the entry it matches raw. A line that holds ::error in another form than
// echo "::error ..." is refused too, so no printf or echo -e carries an annotation past the rule unseen. A bare
// $name may print only a variable every assignment of which renders the path and which the step words nowhere
// else, and only after that rendering; a positional parameter, a backtick substitution, an assignment that
// renders a path and appends a raw value beside the rendering, and a second, raw assignment of a rendered name
// - by =, +=, an array element, read, for, printf -v, mapfile, readarray or a nameref declaration - are all
// refused, and so is a rendering assigned where no command starts, as in a nameref declaration's argument.
//
// Issue #894's items 1 to 3 extend the same table: a line's further commands hold annotations of their own,
// which the rule judges as it judges the first (item 1); ::warning and ::notice reach the log through the same
// un-escaping of % as ::error, so the rule judges their text too (item 2); and the parentheses inside a
// $(...)'s own quotes belong to the substitution, so a correct annotation that holds one is accepted, and one
// whose tr still renders the control characters alone is refused for that tr, naming the whole substitution.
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
			name: "a braced name the step never rendered, with a suffix stripped",
			code: []string{
				`recorded="$(cat /srv/audit/node.paths)"`,
				`nl=$'\n'`,
				`echo "::error title=Audit model::the runner root check found a root other than the one /srv/audit/node.paths records: ${recorded%%"${nl}"*}: see runbook step 10"`,
			},
			want: []string{`${recorded%%"${nl}"*}`},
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
			want: []string{
				`echo ::error title=Audit model::the runner root check found a root other than the one ${recorded} records: see runbook step 10`,
				"${recorded}",
			},
		},
		{
			name: "an unquoted annotation printing a rendering",
			code: []string{
				`echo ::error title=Audit model::the runner node check found ${node//[[:cntrl:]%]/?}, which is no regular file: see runbook step 10`,
			},
			want: []string{
				`echo ::error title=Audit model::the runner node check found ${node//[[:cntrl:]%]/?}, which is no regular file: see runbook step 10`,
			},
		},
		{
			name: "an unquoted annotation printing the step's own rendered variable bare",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`echo ::error title=Audit model::the runner node check found $shown, which is no regular file: see runbook step 10`,
			},
			want: []string{
				`echo ::error title=Audit model::the runner node check found $shown, which is no regular file: see runbook step 10`,
			},
		},
		{
			name: "an annotation whose quotes close again around a rendering",
			code: []string{
				`echo "::error title=Audit model::found "${node//[[:cntrl:]%]/?}" end"`,
			},
			want: []string{
				`echo "::error title=Audit model::found "${node//[[:cntrl:]%]/?}" end"`,
			},
		},
		{
			name: "an annotation whose quotes close again around the step's own rendered variable",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`echo "::error title=Audit model::found "$shown" end"`,
			},
			want: []string{
				`echo "::error title=Audit model::found "$shown" end"`,
			},
		},
		{
			name: "an annotation whose quotes close before an unquoted rendering",
			code: []string{
				`echo "::error title=Audit model::found" ${node//[[:cntrl:]%]/?}`,
			},
			want: []string{
				`echo "::error title=Audit model::found" ${node//[[:cntrl:]%]/?}`,
			},
		},
		{
			name: "a quoted annotation redirected to the step's own output",
			code: []string{
				`echo "::error title=Audit model::the upload action's tree could not be read: see runbook step 10" >&3`,
			},
		},
		{
			name: "a quoted annotation whose inner quotes sit inside a $(...) substitution",
			code: []string{
				`echo "::error title=Audit model::the manifest check found no digest of the upload action's code under /home/runner/work/_actions/actions/upload-artifact, whose entries are: $(find "/home/runner/work/_actions/actions/upload-artifact" -mindepth 1 -printf '%p ' | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a quoted annotation whose nested substitutions hold inner quotes",
			code: []string{
				`echo "::error title=Audit model::the node set check found ${#nodes[@]} runner nodes where /srv/audit/node.paths records $(($(printf '%s\n' "${recorded}" | wc -l) - 1)): see runbook step 10"`,
			},
		},
		{
			name: "a quoted annotation that ends a command list",
			code: []string{
				`recorded="$(cat /srv/audit/node.paths)" || { echo "::error title=Audit model::the node set check could not read /srv/audit/node.paths: see runbook step 10"; exit 1; }`,
			},
		},
		// A line may hold more than one command: the annotation of a command that follows a recognised echo is
		// an annotation of the step too, and the rule judges it as the annotation it is, never stops at the first
		// echo it read (issue #894, item 1). The three rows below print a second annotation the rule refuses in
		// the form it would refuse a first one - outside double quotes, through echo -e, and with its quotes
		// closing around a rendering - and each wants the line the rule refuses, as it already names the line of
		// an annotation printed in a form it cannot read and of one printed outside double quotes.
		{
			name: "a second, unquoted annotation after a quoted one, ended by a semicolon",
			code: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10"; echo ::error title=Audit model::the second here: see runbook step 10`,
			},
			want: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10"; echo ::error title=Audit model::the second here: see runbook step 10`,
			},
		},
		{
			name: "a second annotation after a quoted one, printed through echo -e",
			code: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10" && echo -e "::error title=Audit model::the second here: see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10" && echo -e "::error title=Audit model::the second here: see runbook step 10"`,
			},
		},
		{
			name: "a second annotation after a quoted one, whose quotes close again around a rendering",
			code: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10"; echo "::error title=Audit model::the second "${node//[[:cntrl:]%]/?}" here: see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10"; echo "::error title=Audit model::the second "${node//[[:cntrl:]%]/?}" here: see runbook step 10"`,
			},
		},
		// The rule holds the same annotation text whichever workflow command prints it: a ::warning and a
		// ::notice reach the maintainer's log through the same un-escaping of %, so a raw path in one of them
		// is the break the rule refuses in an ::error line (issue #894, item 2).
		{
			name: "a ::warning annotation printing a raw expansion",
			code: []string{
				`echo "::warning title=Audit model::the runner node check found ${node}: see runbook step 10"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a ::notice annotation printed outside double quotes",
			code: []string{
				`echo ::notice title=Audit model::the runner node check found ${node//[[:cntrl:]%]/?}, which is no regular file: see runbook step 10`,
			},
			want: []string{
				`echo ::notice title=Audit model::the runner node check found ${node//[[:cntrl:]%]/?}, which is no regular file: see runbook step 10`,
			},
		},
		// A parenthesis inside the quotes of a $(...) substitution is the substitution's own character, not one
		// that opens or closes the $(...): the rule reads the substitution whole, so a correct annotation that
		// holds one is safe as it stands, and one whose tr still replaces the control characters alone is refused
		// for that tr - the text the rule names is the substitution the line prints, never a cut one (issue #894,
		// item 3).
		{
			name: "a quoted annotation whose $(...) holds a ( inside quotes",
			code: []string{
				`echo "::error title=Audit model::the entries are: $(printf '%s' "no(ne" | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a quoted annotation whose $(...) holds a ) inside quotes",
			code: []string{
				`echo "::error title=Audit model::the entries are: $(printf '%s' "no)ne" | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a quoted annotation whose $(...) holds a ) inside quotes, and a tr that renders the control characters alone",
			code: []string{
				`echo "::error title=Audit model::the entries are: $(printf '%s' "a)b" | tr '[:cntrl:]' '?')see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::the entries are: $(printf '%s' "a)b" | tr '[:cntrl:]' '?')see runbook step 10"`,
				`$(printf '%s' "a)b" | tr '[:cntrl:]' '?')`,
			},
		},
		{
			name: "a quoted annotation holding an escaped quote",
			code: []string{
				`echo "::error title=Audit model::found \"${node//[[:cntrl:]%]/?}\" here: see runbook step 10"`,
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
			name: "an appending assignment of a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`shown+="${node}"`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "an array element assignment of a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`shown[0]="${node}"`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a read into a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`read -r shown < /srv/audit/node.paths`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a for loop that assigns a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`for shown in "${nodes[@]}"; do`,
				`  :`,
				`done`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a printf -v into a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`printf -v shown '%s' "${node}"`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a mapfile into a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`mapfile -t shown < /srv/audit/node.paths`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a readarray into a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`readarray -t shown < /srv/audit/node.paths`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a nameref declaration of a rendered name",
			code: []string{
				`shown="${node//[[:cntrl:]%]/?}"`,
				`local -n shown`,
				`echo "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "a nameref declaration that assigns a rendering",
			code: []string{
				`local -n shown="${node//[[:cntrl:]%]/?}"`,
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
		{
			name: "a printf that prints an annotation",
			code: []string{
				`printf '::error title=Audit model::found %s\n' "${node}"`,
			},
			want: []string{
				`printf '::error title=Audit model::found %s\n' "${node}"`,
			},
		},
		{
			name: "an echo -e that prints an annotation",
			code: []string{
				`echo -e "::error title=Audit model::found ${node}"`,
			},
			want: []string{
				`echo -e "::error title=Audit model::found ${node}"`,
			},
		},
		{
			name: "an echo whose annotation starts inside single quotes",
			code: []string{
				`echo '::error title=Audit model::found'"${node}"`,
			},
			want: []string{
				`echo '::error title=Audit model::found'"${node}"`,
			},
		},
		{
			name: "a comment that names an ::error line",
			code: []string{
				`# the check's ::error line names the path`,
			},
		},
		{
			name: "an annotation whose text names the ::error command",
			code: []string{
				`echo "::error title=Audit model::the ::error line the check prints names the path: see runbook step 10"`,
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
// printings of the ::error lines it prints (issue #882, issue #863's review rounds 2 and 3).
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

		text, quoted, ok := auditAnnotationEchoText(line)
		if !ok {
			if strings.Contains(line, auditAnnotationErrorWord) && !strings.HasPrefix(strings.TrimSpace(line), "#") {
				refusals = append(refusals, auditAnnotationRefusal{
					line:    i + 1,
					text:    strings.TrimSpace(line),
					problem: "prints an ::error annotation other than as echo \"::error ...\": want every annotation printed as echo \"::error ...\", the one form this rule reads, because printf, echo -e and an echo whose text starts outside its double quotes each print an annotation the rule cannot judge (issue #863's audit, finding N1)",
				})
			}

			continue
		}

		if !quoted {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "prints its ::error annotation outside double quotes: want the annotation's whole text inside one pair of double quotes, because bash pathname-expands an unquoted word after substituting it and the rendering keeps *, ? and [, so a rendering of a name holding one of them becomes a pattern and the directory entry it matches is printed as it is, newline and all, and a bare $name word-splits on the value's whitespace (issue #863's audit, finding L1)",
			})
		}

		for _, printing := range auditAnnotationPrintings(text) {
			if strings.HasPrefix(printing, "`") {
				refusals = append(refusals, auditAnnotationRefusal{
					line:    i + 1,
					text:    printing,
					problem: "prints the backtick substitution " + printing + " in its ::error line: want the annotation's text to hold no backtick, because this rule cannot see what a backtick runs and a path it prints with its control characters and % as they are breaks the annotation's text: write the substitution as $(...), which the rule judges (issue #882, issue #863's review round 3, finding 2)",
				})

				continue
			}

			if auditAnnotationExpansionSafe(printing, rendered, i) {
				continue
			}

			if auditAnnotationBare(printing) {
				refusals = append(refusals, auditAnnotationRefusal{
					line:    i + 1,
					text:    printing,
					problem: "prints the bare expansion " + printing + " in its ::error line: want a bare $name only for the step's own rendered variable, after the line that renders it (then $shown may stand for ${shown}), and never a positional parameter or another special name: an unquoted $name word-splits on the value's whitespace and shows this rule nothing of what the line prints, and a raw name prints a path with its control characters and % as they are (issue #882, issue #863's review round 3, finding 2)",
				})

				continue
			}

			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    printing,
				problem: "prints the expansion " + printing + " in its ::error line: want every ${...} and $(...) an ::error line prints to be a rendering (${x//[[:cntrl:]%]/?}, or a pipeline holding tr '[:cntrl:]%' '?'), a variable the step rendered first, or a value that is no path (" + auditAnnotationValueExpansionList() + "): a raw expansion prints a path the runner image or a session chose with its control characters and % as they are, so GitHub un-escapes a %0A in it into a line break, or a newline in it starts a second workflow command (issue #882, issue #863's review round 3, audit finding A1)",
			})
		}
	}

	return refusals
}

// auditAnnotationEchoText returns the text the line prints as its ::error annotation, whether the whole of
// that text sits inside one pair of double quotes, and whether the line prints an annotation at all: the words
// after echo whose first word is ::error. The runner reads the unquoted form as the same command, so a line
// that holds echo ::error ... prints an annotation too - one the rule refuses for being unquoted - and a line
// that says echo and then another word prints none, whatever else it holds (issue #863's review round 3,
// finding 2, and its audit finding L1).
func auditAnnotationEchoText(line string) (text string, quoted, ok bool) {
	for rest := line; ; {
		at := strings.Index(rest, auditAnnotationEchoMark)
		if at < 0 {
			return "", false, false
		}

		after := rest[at+len(auditAnnotationEchoMark):]
		quoted = auditAnnotationQuoted(after)
		text = strings.TrimPrefix(after, `"`)
		rest = text

		word, _, _ := strings.Cut(text, " ")
		if strings.HasPrefix(word, auditAnnotationErrorWord) {
			return text, quoted, true
		}
	}
}

// auditAnnotationQuoted reports whether the words after echo hold the whole annotation inside one pair of
// double quotes: the opening quote, then text whose quotes are escaped (\") or sit inside a ${...}, $(...) or
// `...` substitution, and one closing quote that nothing but whitespace, a redirection, ;, && or || follows - a
// command that quotes its own words. A quote that closes before the text's end opens a word bash expands
// unquoted, so the annotation is not quoted and the line is refused (issue #863's audit, finding L1b).
func auditAnnotationQuoted(after string) bool {
	if !strings.HasPrefix(after, `"`) {
		return false
	}

	for i := 1; i < len(after); {
		switch after[i] {
		case '\\':
			// \" and \\ are the text's own characters, not the quote that ends it.
			i += 2
		case '`':
			// A backtick substitution quotes its own words: its output is what the annotation holds.
			end := strings.IndexByte(after[i+1:], '`')
			if end < 0 {
				return false
			}

			i += end + 2
		case '$':
			var open, close byte

			switch {
			case i+1 >= len(after):
				i++

				continue
			case after[i+1] == '{':
				open, close = '{', '}'
			case after[i+1] == '(':
				open, close = '(', ')'
			default:
				i++

				continue
			}

			end := auditAnnotationExpansionClose(after, i+1, open, close)
			if end < 0 {
				return false
			}

			i = end + 1
		case '"':
			return auditAnnotationQuoteEndsTheText(after[i+1:])
		default:
			i++
		}
	}

	// The text never closes the quote it opens.
	return false
}

// auditAnnotationQuoteEndsTheText reports whether rest, what follows the annotation's closing quote, lets that
// quote close the annotation: whitespace and then nothing, a redirection, or ;, && and ||, which end the echo
// command and start their own words under their own quoting (issue #863's audit, finding L1b).
func auditAnnotationQuoteEndsTheText(rest string) bool {
	rest = strings.TrimLeft(rest, " \t")

	if rest == "" {
		return true
	}

	return rest[0] == '>' || strings.HasPrefix(rest, ";") || strings.HasPrefix(rest, "&&") || strings.HasPrefix(rest, "||")
}

// auditAnnotationBare reports whether the item an ::error line prints is a bare expansion, $name or $1, which
// no rendering covers as written (issue #863's review round 3, finding 2).
func auditAnnotationBare(printing string) bool {
	return strings.HasPrefix(printing, "$") && !strings.HasPrefix(printing, "${") && !strings.HasPrefix(printing, "$(")
}

// auditAnnotationPrintings returns what an ::error line's text prints, in the order the items start, each
// whole: a ${...} or $(...) expansion, a bare $name or $1, and a backtick substitution. A nested item is part
// of the one that holds it, never an item of its own, since the outer one is what the line prints or what a
// rendering covers (issue #863's review round 3, findings 2 and 3).
func auditAnnotationPrintings(text string) []string {
	var out []string

	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '`':
			end := strings.IndexByte(text[i+1:], '`')
			if end < 0 {
				// A substitution the text never closes: the whole rest of it is what the line runs.
				return append(out, text[i:])
			}

			out = append(out, text[i:i+end+2])

			i += end + 1
		case '$':
			if i+1 >= len(text) {
				continue
			}

			var open, close byte

			switch text[i+1] {
			case '{':
				open, close = '{', '}'
			case '(':
				open, close = '(', ')'
			case '\'', '"':
				// $'...' and $"..." quote the words they hold: neither expands a name.
				continue
			default:
				j := i + 1
				for j < len(text) && auditAnnotationNameByte(text[j]) {
					j++
				}

				if j == i+1 {
					// $1, $?, $@, $*, $#, $- and $!: one character, and no name this rule knows.
					j++
				}

				out = append(out, text[i:j])

				i = j - 1

				continue
			}

			end := auditAnnotationExpansionClose(text, i+1, open, close)
			if end < 0 {
				// An expansion the line never closes: the whole rest of the text is what it prints.
				return append(out, text[i:])
			}

			out = append(out, text[i:end+1])

			i = end
		}
	}

	return out
}

// auditAnnotationExpansionClose returns the byte that closes the ${...} or $(...) the text opens at at, or -1
// when the text never closes it: the expansion's own nested braces or parentheses count, and the quotes inside
// it are its own, so a quote there ends nothing of the text around it (issue #863's audit, finding L1b).
func auditAnnotationExpansionClose(text string, at int, open, close byte) int {
	depth := 0

	for i := at; i < len(text); i++ {
		if text[i] == open {
			depth++

			continue
		}

		if text[i] != close {
			continue
		}

		depth--

		if depth == 0 {
			return i
		}
	}

	return -1
}

// auditAnnotationNameByte reports whether c may sit in a shell variable's name.
func auditAnnotationNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// auditAnnotationNameStart reports whether c may start a shell variable's name.
func auditAnnotationNameStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// auditAnnotationAssignment is one assignment a step's line makes: the name, the line's index, the byte the
// name starts at in that line, and the rest of the line as the name's value.
type auditAnnotationAssignment struct {
	name  string
	line  int
	col   int
	value string
}

// auditAnnotationRenderedVariables returns the variables the step renders, by name and with the index of the
// first line that renders each: a variable counts as rendered only when every assignment of it in the step
// assigns exactly "${<name>//[[:cntrl:]%]/?}" - the rendering closes the value, so no raw value rides beside
// it - and the step words it nowhere else, neither in an assignment the helper's name= scan does not see
// (+=, an array element, read, for, printf -v, mapfile, readarray, a nameref declaration or another bare
// word) nor in one that starts no command of its own, such as a builtin's argument, nor before the rendering.
// An ::error line may print such a variable only after that line. Printing it as ${x}, or with a literal prefix
// or suffix stripped (${x%/bin/node}), is then safe: stripping cannot put a control character or a % back
// (issue #863's review round 3, findings 2 and 3, and its audit findings B2, L2.1 and the follow-up to it).
func auditAnnotationRenderedVariables(code []string) map[string]int {
	assigned := make(map[string][]auditAnnotationAssignment)

	for i, line := range code {
		for _, assignment := range auditAnnotationAssignments(line, i) {
			assigned[assignment.name] = append(assigned[assignment.name], assignment)
		}
	}

	rendered := make(map[string]int)

	for name, assignments := range assigned {
		first, rendering := -1, true

		for _, assignment := range assignments {
			if !auditAnnotationRendering(assignment.value) {
				rendering = false

				break
			}

			if first < 0 || assignment.line < first {
				first = assignment.line
			}
		}

		if rendering && first >= 0 && auditAnnotationNameOnlyRendered(code, name) {
			rendered[name] = first
		}
	}

	return rendered
}

// auditAnnotationNameOnlyRendered reports whether the step words name only as the name of a rendering
// assignment and inside an expansion: read, for, printf -v, mapfile, readarray, a nameref declaration, += and
// an array element each put a value in the name without an = this helper reads as an assignment, and a bare
// word of it prints what it holds wherever it stands, so any such occurrence leaves the name unrendered
// (issue #863's audit, finding L2.1).
func auditAnnotationNameOnlyRendered(code []string, name string) bool {
	for i, line := range code {
		renderings := make(map[int]bool)

		for _, assignment := range auditAnnotationAssignments(line, i) {
			if assignment.name == name && auditAnnotationRendering(assignment.value) {
				renderings[assignment.col] = true
			}
		}

		if !auditAnnotationWordsOfName(line, name, renderings) {
			return false
		}
	}

	return true
}

// auditAnnotationWordsOfName reports whether each occurrence of name in the line is the name of one of the
// line's rendering assignments, at renderings, or sits inside an expansion that prints the value the step
// rendered into it.
func auditAnnotationWordsOfName(line, name string, renderings map[int]bool) bool {
	for at := 0; at+len(name) <= len(line); at++ {
		if line[at:at+len(name)] != name {
			continue
		}

		if at > 0 && auditAnnotationNameByte(line[at-1]) {
			continue
		}

		if end := at + len(name); end < len(line) && auditAnnotationNameByte(line[end]) {
			continue
		}

		if renderings[at] || auditAnnotationExpansionHolds(line, at) {
			continue
		}

		return false
	}

	return true
}

// auditAnnotationExpansionHolds reports whether the name starting at at sits inside an expansion of the line,
// ${name...} or $name, which prints the value the step rendered into the name.
func auditAnnotationExpansionHolds(line string, at int) bool {
	if at == 0 {
		return false
	}

	if line[at-1] == '$' {
		return true
	}

	return line[at-1] == '{' && at >= 2 && line[at-2] == '$'
}

// auditAnnotationAssignments returns the assignments the line makes, each name with the byte it starts at and
// the rest of the line as its value: a name the step assigns more than once is judged by every assignment, and
// a value that holds anything beside the rendering is no rendering (issue #863's review round 3, audit finding
// B2). It sees only the name= form of an assignment that starts a command; auditAnnotationNameOnlyRendered
// refuses every other way the step can put a value in the name, and an assignment that is no command of its
// own, such as a builtin's argument, is no rendering either (issue #863's audit, finding L2.1 and its
// follow-up).
func auditAnnotationAssignments(line string, index int) []auditAnnotationAssignment {
	var out []auditAnnotationAssignment

	for i := 0; i < len(line); i++ {
		if line[i] != '=' {
			continue
		}

		// ==, !=, <=, >=, +=, := and the like assign nothing.
		if i+1 < len(line) && line[i+1] == '=' {
			continue
		}

		if i > 0 && strings.ContainsRune("!<>+=:&|\"'", rune(line[i-1])) {
			continue
		}

		start := i

		for start > 0 && auditAnnotationNameByte(line[start-1]) {
			start--
		}

		if start == i || !auditAnnotationNameStart(line[start]) {
			continue
		}

		if !auditAnnotationAssignmentStartsACommand(line, start) {
			continue
		}

		out = append(out, auditAnnotationAssignment{name: line[start:i], line: index, col: start, value: strings.TrimSpace(line[i+1:])})
	}

	return out
}

// auditAnnotationAssignmentStartsACommand reports whether the name at at opens a command: the line's own
// start, or a position after ;, && or || alone. An assignment that starts no command of its own - a builtin's
// argument such as local -n shown="${node//[[:cntrl:]%]/?}", or a word after { or ( - assigns no rendering the
// rule counts, which errs on the side of refusing the line (issue #863's audit, finding L2.1's follow-up).
func auditAnnotationAssignmentStartsACommand(line string, at int) bool {
	start := at

	for start > 0 && (line[start-1] == ' ' || line[start-1] == '\t') {
		start--
	}

	if start == 0 {
		return true
	}

	if line[start-1] == ';' {
		return true
	}

	return start >= 2 && (line[start-2] == '&' && line[start-1] == '&' || line[start-2] == '|' && line[start-1] == '|')
}

// auditAnnotationRendering reports whether value is exactly "${<name>//[[:cntrl:]%]/?}": one $, the rendering
// closing the value, and a name inside it.
func auditAnnotationRendering(value string) bool {
	const tail = "//[[:cntrl:]%]/?}"

	if len(value) < 2 || !strings.HasPrefix(value, `"`) || !strings.HasSuffix(value, `"`) {
		return false
	}

	inner := value[1 : len(value)-1]

	if strings.Count(inner, "$") != 1 || !strings.HasPrefix(inner, "${") || !strings.HasSuffix(inner, tail) {
		return false
	}

	name := strings.TrimSuffix(strings.TrimPrefix(inner, "${"), tail)

	return name != "" && !strings.ContainsAny(name, `$/{} "`)
}

// auditAnnotationExpansionSafe reports whether an ::error line may print the item as the step holds it: one
// of the two renderings, a value that is no path, a variable every assignment of which renders the path and
// whose rendering comes before the line, or the same variable printed bare (issue #863's review round 3,
// findings 2 and 3, and audit findings A1 and B2). A bare name passes here only inside a double-quoted
// annotation: auditAnnotationRefusals refuses an unquoted annotation on its own, before it judges what the
// line prints (issue #863's audit, finding L1).
func auditAnnotationExpansionSafe(expansion string, rendered map[string]int, line int) bool {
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

	// $shown, in a double-quoted annotation: the same variable, printed bare, once the step rendered it before
	// this line.
	if name, ok := strings.CutPrefix(expansion, "$"); ok && name != "" && auditAnnotationNameStart(name[0]) {
		first, rendered := rendered[name]

		return rendered && first < line
	}

	for name, first := range rendered {
		if first >= line {
			// The line prints the name before the step renders it: what it prints is the raw value.
			continue
		}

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
