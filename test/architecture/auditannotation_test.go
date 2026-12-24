package architecture_test

import (
	"slices"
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
// reads the words after echo as the ::error (or any other workflow command's) text, so only those words are the
// annotation, and every echo on a line is read, not only the first (issue #894, items 1 and 2); a line that
// prints one in any other form - printf, echo -e, an echo whose text starts outside double quotes - is
// refused (issue #863). The rule judges an annotation only when the whole of it sits
// inside one pair of double quotes: an opening quote, inner quotes only escaped or inside a ${...}, $(...) or
// `...` substitution, and one closing quote that nothing but whitespace and then a command of its own -
// nothing, a redirection, ;, && or || - follows, or a single pipe to a tee that is the pipeline's last stage
// (issue #902, auditAnnotationQuoteEndsTheText). A line that prints one unquoted is refused, because bash
// pathname-expands an unquoted word after substituting it, and a rendering keeps *, ? and [, so a rendering of
// a name holding one of them is a pattern whose matching directory entry is printed raw, and a bare $name
// word-splits on the value's whitespace (issue #863).
const auditAnnotationEchoMark = "echo "

// auditAnnotationCommandMark is how a workflow command starts: :: and then a letter, the first of the
// command's name. A line that says echo and then another word prints no workflow command, whatever the rest of
// it holds (issue #863). The runner reads the name case-insensitively and
// un-escapes % in the data of every command it reads, so an ::ERROR, a ::Warning, a ::group:: or a ::debug::
// prints a path as raw as an ::error does, and the rule judges every workflow command alike, whatever its name
// (issue #894, item 2).
const auditAnnotationCommandMark = "::"

// auditAnnotationLegacyCommandMark is how the legacy form of a workflow command starts: ##[ and then a letter,
// as in ##[error], ##[warning] or ##[group]. The runner reads it, case-insensitively, at the start of a printed
// line and un-escapes % in its data as it does in a ::<name> command's, so the rule judges it as it judges the
// :: form (issue #894). The rule reads the source, not what bash prints, so
// it refuses, deliberately, every shape that spells ##[ and a letter, or :: and a letter, outside an annotation
// it reads, even where bash prints no command: a prefix strip whose pattern opens with a letter class, as
// ${x##[a-z]*}, or an IPv6 literal such as fe80::a. That fails closed, and no current line holds one; write
// the class as ${x##[[:lower:]]*}, where no letter follows the ##[, or keep the address out of the three steps.
// A strip such as ${x##* } or ${x##[[:space:]]} is left alone: no [ follows its ##, or no letter does.
const auditAnnotationLegacyCommandMark = "##["

// auditAnnotationCommandMarks are the two ways a workflow command starts, each followed by a letter.
var auditAnnotationCommandMarks = []string{auditAnnotationCommandMark, auditAnnotationLegacyCommandMark}

// auditAnnotationScans is the work one scan of a step's bytes takes: every byte comparison a helper makes, counted so
// that the tests pin the helpers' cost by what they do and not by a clock (issue #940). The three Work functions call no
// strings or bytes search: every comparison they make is one of the loops that count here, so the count is the whole of
// their work, and a later edit that searched a line with a library call would do work these tests cannot see.
type auditAnnotationScans int

// auditAnnotationCommandWord reports whether word, the first word of the text after echo, starts a workflow
// command: :: or ##[, and then a letter, in either case.
func auditAnnotationCommandWord(word string) bool {
	starts, _ := auditAnnotationCommandWordWork(word)

	return starts
}

// auditAnnotationCommandWordWork is auditAnnotationCommandWord and the scans it took, so the work of the answer is
// counted rather than timed (issue #940).
func auditAnnotationCommandWordWork(word string) (starts bool, work auditAnnotationScans) {
	for _, mark := range auditAnnotationCommandMarks {
		if len(word) < len(mark) {
			continue
		}

		matched := true

		for i := range len(mark) {
			work++

			if word[i] != mark[i] {
				matched = false

				break
			}
		}

		if !matched || len(word) == len(mark) {
			continue
		}

		work++

		if auditAnnotationLetter(word[len(mark)]) {
			return true, work
		}
	}

	return false, work
}

// auditAnnotationLetter reports whether c is an ASCII letter, of either case.
func auditAnnotationLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// auditAnnotationHoldsACommand reports whether text holds a workflow command anywhere: :: or ##[, and then a
// letter.
func auditAnnotationHoldsACommand(text string) bool {
	held, _ := auditAnnotationHoldsACommandWork(text)

	return held
}

// auditAnnotationHoldsACommandWork is auditAnnotationHoldsACommand and the scans both marks' reads took, so the work of
// the answer is counted rather than timed (issue #940).
func auditAnnotationHoldsACommandWork(text string) (held bool, work auditAnnotationScans) {
	for _, mark := range auditAnnotationCommandMarks {
		found, reads := auditAnnotationHoldsMarkWork(text, mark)

		work += reads
		if found {
			return true, work
		}
	}

	return false, work
}

// auditAnnotationHoldsMark reports whether text holds mark followed by a letter anywhere.
func auditAnnotationHoldsMark(text, mark string) bool {
	held, _ := auditAnnotationHoldsMarkWork(text, mark)

	return held
}

// auditAnnotationHoldsMarkWork is auditAnnotationHoldsMark and the scans it took, so the work of the answer is counted
// rather than timed (issue #940): every start byte of text is compared against the mark byte by byte, and each
// comparison is one scan. A mark's read costs the line's length times the mark's at most, which is linear in the line for
// a mark of a fixed length; a reader that searched the line again from every start position would count the line's square
// and fail TestAuditAnnotationHelperScansStayLinear.
func auditAnnotationHoldsMarkWork(text, mark string) (held bool, work auditAnnotationScans) {
	for from := 0; ; {
		at := -1

		for i := from; i+len(mark) <= len(text); i++ {
			matched := true

			for k := range len(mark) {
				work++

				if text[i+k] != mark[k] {
					matched = false

					break
				}
			}

			if matched {
				at = i

				break
			}
		}

		if at < 0 {
			return false, work
		}

		from = at + len(mark)
		if from < len(text) {
			work++

			if auditAnnotationLetter(text[from]) {
				return true, work
			}
		}
	}
}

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
// short and every entry is a value the runner image or the session cannot word (issue #863).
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
// issue #863).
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
// (issue #863). The bare and the backtick shapes of the same break, and a name the step assigns a rendering
// and something else beside, are refused too (issue #863); auditAnnotationRefusals judges both this workflow
// and the small synthetic steps of TestAuditAnnotationRefusalsJudgesAStep.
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
				t.Errorf("%s's step %q, line %d: %s (issue #882, issue #863)", auditWorkflow, name, refusal.line, refusal.problem)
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
// the workflow does not hold today cannot slip through it later (issue #863): each row is a step's own lines,
// and the annotation's text is the words after echo, which the rule judges only when the whole of them sits
// inside one pair of double quotes - a quote that closes again before the text's end leaves the rest unquoted,
// and the line is refused on its own, since bash pathname-expands an unquoted word after substituting it, so a
// rendering of a name holding a glob character prints the entry it matches raw. A line that holds ::error in
// another form than echo "::error ..." is refused too, so no printf or echo -e carries an annotation past the
// rule unseen. A bare $name may print only a variable every assignment of which renders the path and which the
// step words nowhere else, and only after that rendering; a positional parameter, a backtick substitution, an
// assignment that renders a path and appends a raw value beside the rendering, and a second, raw assignment of
// a rendered name - by =, +=, an array element, read, for, printf -v, mapfile, readarray or a nameref
// declaration - are all refused, and so is a rendering assigned where no command starts, as in a nameref
// declaration's argument.
//
// Issue #894's items 1 to 3 extend the same table: a line's further commands hold annotations of their own,
// which the rule judges as it judges the first (item 1); ::warning and ::notice reach the log through the same
// un-escaping of % as ::error, so the rule judges their text too (item 2); and the parentheses inside a
// $(...)'s own quotes belong to the substitution, so a correct annotation that holds one is accepted, and one
// whose tr still renders the control characters alone is refused for that tr, naming the whole substitution.
// Issue #894 also tightens the renderings and the command word: a ${...} rendering is exactly ${, a plain
// identifier and the tail; a $(...) rendering is one pipeline whose last stage is exactly the tr; a $(( is
// arithmetic only when it closes in )); and every ::<name> workflow command, and every one of the legacy
// ##[<name>] form, its name in either case, is judged. Issue #902 adds the marks bash assembles from
// expansions, backslashes and numeric escapes, and an annotation piped to tee, whose targets and whose
// redirection's are narrowed to the ones a step honestly writes, and a trailing comment, which is no
// annotation at all.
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
		// The ${...} rendering is exactly ${, a plain identifier and //[[:cntrl:]%]/?}: a substitution that only
		// starts and ends with those bytes is no rendering, whatever its own quotes and braces make a prefix and
		// suffix test of the whole item read (issue #894).
		// In each row below bash prints the substitution's value as it is - a quote the substitution opens closes
		// inside it, so the rendering's tail follows a raw ${node} as literal text - and the rule names the whole
		// item the line prints, as it names every other rendering and expansion it refuses.
		{
			name: "a rendering whose ${x:-...} opens a single quote the text closes before the rendering ends",
			code: []string{
				`echo "::error title=Audit model::found ${x:-'}${node}'//[[:cntrl:]%]/?}: see runbook step 10"`,
			},
			want: []string{"${x:-'}${node}'//[[:cntrl:]%]/?}"},
		},
		{
			name: "a rendering whose ${x:-...} opens a double quote the text closes before the rendering ends",
			code: []string{
				`echo "::error title=Audit model::found ${x:-"}${node}"//[[:cntrl:]%]/?}: see runbook step 10"`,
			},
			want: []string{`${x:-"}${node}"//[[:cntrl:]%]/?}`},
		},
		{
			name: "a rendering nested inside another name's default value",
			code: []string{
				`echo "::error title=Audit model::${x:-${node}//[[:cntrl:]%]/?}see runbook step 10"`,
			},
			want: []string{"${x:-${node}//[[:cntrl:]%]/?}"},
		},
		{
			name: "a rendering nested inside another name's alternate value",
			code: []string{
				`echo "::error title=Audit model::${x:+"${node}"//[[:cntrl:]%]/?}see runbook step 10"`,
			},
			want: []string{`${x:+"${node}"//[[:cntrl:]%]/?}`},
		},
		// A $(...) is the same rendering only when its last top-level pipeline stage is exactly
		// tr '[:cntrl:]%' '?' and no ;, && or || splits the substitution at top level: a tr that another word of
		// the substitution spells, or one stage that runs after a command which printed the name as it is,
		// renders nothing the annotation prints (issue #894). The rule names the whole substitution it refuses, never the tr alone, as it names a $(...) whose
		// tr renders the control characters alone.
		{
			name: "a $(...) whose first command prints the name and whose last command's tr renders nothing of it",
			code: []string{
				`echo "::error title=Audit model::$(printf '%s' "a)"; echo "${node}"; print x | tr '[:cntrl:]%' '?')"`,
			},
			want: []string{`$(printf '%s' "a)"; echo "${node}"; print x | tr '[:cntrl:]%' '?')`},
		},
		{
			name: "a $(...) whose echo prints the name and whose last stage renders true's output",
			code: []string{
				`echo "::error title=Audit model::$(echo "${node}"; true | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
			want: []string{`$(echo "${node}"; true | tr '[:cntrl:]%' '?')`},
		},
		{
			name: "a $(...) whose tr is only a word of another command's argument",
			code: []string{
				`echo "::error title=Audit model::$(cat /x; : "tr '[:cntrl:]%' '?'")see runbook step 10"`,
			},
			want: []string{`$(cat /x; : "tr '[:cntrl:]%' '?'")`},
		},
		{
			name: "a $(...) whose tr stands after a && stage",
			code: []string{
				`echo "::error title=Audit model::$(printf '%s' "${node}" && printf '%s' "x" | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
			want: []string{`$(printf '%s' "${node}" && printf '%s' "x" | tr '[:cntrl:]%' '?')`},
		},
		{
			name: "a $(...) whose tr stands after a || stage",
			code: []string{
				`echo "::error title=Audit model::$(printf '%s' "${node}" || printf '%s' "x" | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
			want: []string{`$(printf '%s' "${node}" || printf '%s' "x" | tr '[:cntrl:]%' '?')`},
		},
		{
			name: "a $(...) whose one pipeline renders the name through tr",
			code: []string{
				`echo "::error title=Audit model::found $(printf '%s' "${node}" | tr '[:cntrl:]%' '?') here: see runbook step 10"`,
			},
		},
		// $((...)) is a shell arithmetic value only when what it holds is arithmetic: a rule that read the $((
		// prefix alone would accept a $(( that runs a command through a subshell as a number (issue #894). The
		// workflow prints one arithmetic value - the node set
		// check's count of the recorded nodes, which nests its $(...) inside the $((...) and the existing row "a
		// quoted annotation whose nested substitutions hold inner quotes" already keeps - so the accepted
		// direction is pinned here on the same kind of value, a number no raw expansion hides behind.
		{
			name: "an arithmetic value that runs a command through a subshell",
			code: []string{
				`echo "::error title=Audit model::found $((cat /srv/audit/node.paths) ): see runbook step 10"`,
			},
			want: []string{"$((cat /srv/audit/node.paths) )"},
		},
		{
			name: "an arithmetic value the step counts",
			code: []string{
				`echo "::error title=Audit model::the upload action's tree check counted $((found + 1)) entries: see runbook step 10"`,
			},
		},
		// The runner reads a workflow command's name case-insensitively, and it un-escapes % in the data of
		// every command it reads, not only of ::error, ::warning and ::notice: an ::ERROR or a ::group:: prints
		// the path it holds as raw as their ::error twin does (issue #894). The
		// workflow prints no command of another name today - each of its 100 annotations is an echo "::error -
		// so judging them creates no false refusal on it.
		{
			name: "an ::ERROR annotation printing a raw expansion",
			code: []string{
				`echo "::ERROR title=Audit model::found ${node}: see runbook step 10"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a ::Warning annotation printing a raw expansion",
			code: []string{
				`echo "::Warning title=Audit model::found ${node}: see runbook step 10"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a ::group:: command printing a raw expansion",
			code: []string{
				`echo "::group::found ${node}"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a ::debug:: command printing a raw expansion",
			code: []string{
				`echo "::debug::found ${node}"`,
			},
			want: []string{"${node}"},
		},
		// An echo inside another echo's quoted text is that echo's text, not a command, so it prints no
		// annotation and must not be judged as one (issue #894). The line below
		// is the one real echo printing plain text: bash prints x echo ::error ::safe; <node> as one line, which
		// starts no workflow command, so the line is accepted. No shape of it escapes the rule's refusals
		// either: a false echo whose text is left unquoted, or whose quote does not end the echo, is refused as
		// the line it is, and one that closes at the real quote hands the rest of the line back to the rule,
		// which reads the real annotation a shell runs there.
		{
			name: "an echo inside another echo's quoted text, which prints no annotation",
			code: []string{
				`echo "x echo "::error ::safe"; ${node}"`,
			},
		},
		// A line's second annotation is judged as the first, and the forms a first annotation may take are the
		// forms a second may take too: a ::notice after an ::error, each a correct echo "::notice ..." whose
		// text holds no expansion, prints no raw path, so the line is accepted (issue #894, the accept direction
		// of the second-annotation gap its item 1 closed).
		{
			name: "a ::notice annotation after an ::error annotation, neither printing an expansion",
			code: []string{
				`echo "::error title=Audit model::the first here: see runbook step 10"; echo "::notice title=Audit model::the second here: see runbook step 10"`,
			},
		},
		// The GitHub runner also reads the legacy workflow-command form, ##[error], ##[warning], ##[group] and
		// so on, case-insensitively, at the start of a printed line, and un-escapes % in its data as it does in
		// a ::<name> command's. A rule that judged no ##[...] would accept a line that prints one whatever path
		// its text holds raw, so the legacy form would carry a %0A past every refusal the ::form gets (issue
		// #894). Each refused row below is its ::twin, which the rule
		// already refuses, and each wants the raw expansion the rule names there.
		{
			name: "a legacy ##[error] command printing a raw expansion",
			code: []string{
				`echo "##[error]found ${node}: see runbook step 10"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a legacy ##[warning] command printing a raw expansion",
			code: []string{
				`echo "##[warning]found ${node}"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a legacy ##[group] command printing a raw expansion",
			code: []string{
				`echo "##[group]found ${node}"`,
			},
			want: []string{"${node}"},
		},
		{
			name: "a legacy ##[ERROR] command printing a raw expansion",
			code: []string{
				`echo "##[ERROR]found ${node}: see runbook step 10"`,
			},
			want: []string{"${node}"},
		},
		// The legacy form follows the same "outside double quotes" convention as the ::form: an unquoted
		// legacy command is refused as the line it is, before the rule judges what it prints.
		{
			name: "a legacy ##[error] command outside double quotes, printing a rendering",
			code: []string{
				`echo ##[error]found ${node//[[:cntrl:]%]/?}`,
			},
			want: []string{`echo ##[error]found ${node//[[:cntrl:]%]/?}`},
		},
		// The legacy form is judged as the ::form is: one whose whole text sits inside one pair of double
		// quotes and renders its path is accepted, and a line that holds ## but starts no command anywhere is
		// no annotation at all, so the rule leaves it alone.
		{
			name: "a legacy ##[error] command whose quoted text renders the path",
			code: []string{
				`echo "##[error]found ${node//[[:cntrl:]%]/?}: see runbook step 10"`,
			},
		},
		{
			name: "a line that holds ## but starts no workflow command",
			code: []string{
				`echo "the count is ## ${n}"`,
			},
		},
		// A variable the step renders is rendered only when every assignment of it assigns exactly
		// ${<name>//[[:cntrl:]%]/?}, ${ and a plain identifier and the tail, as the ${...} an annotation prints
		// must be: a name that merely starts and ends the item as a loose prefix and suffix test of the
		// assignment reads it is no rendering, and bash prints what the substitution around that name holds
		// instead. In the three rows below the name holds the - default, the + alternate value or the ? error
		// operator, so a set a makes the substitution print a's raw value, control characters and % as they
		// are, and the assignment renders nothing: the rule names the variable the annotation prints, as it
		// names every variable the step never rendered (issue #894). The
		// accepted direction - an assignment that renders a plain name, printed as ${shown} - is this table's
		// first row, "a rendering printed through the step's own variable", so no KEEP row repeats it here.
		{
			name: "an assignment whose rendering is a ${a-b...} of a plain name, which prints a's raw value",
			code: []string{
				`shown="${a-b//[[:cntrl:]%]/?}"`,
				`echo "::error title=Audit model::found ${shown}: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "an assignment whose rendering is a ${a+b...} of a plain name, which prints a's raw value",
			code: []string{
				`shown="${a+b//[[:cntrl:]%]/?}"`,
				`echo "::error title=Audit model::found ${shown}: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		{
			name: "an assignment whose rendering is a ${a?b...} of a plain name, which prints a's raw value",
			code: []string{
				`shown="${a?b//[[:cntrl:]%]/?}"`,
				`echo "::error title=Audit model::found ${shown}: see runbook step 10"`,
			},
			want: []string{"${shown}"},
		},
		// A # that starts a word inside a $(...) starts a comment, and the comment runs to the end of the
		// line, so the substitution the line ends in is not the substitution bash runs: the comment swallows the
		// tr the rule read as the pipeline's last stage, the command substitution goes on to the next line, and
		// what the annotation prints is the command's own output with its control characters and % as they are.
		// The rule cannot read the line it is given, so each refused row below wants the line, as every row that
		// pins a form the rule cannot read does - the substitution the rule would have judged is not the one bash
		// runs - and never just the substitution (issue #894). A # inside
		// quotes is the quoted text's own character, so the two KEEP rows below stay accepted.
		{
			name: "a # comment inside a $(...) that ends the line's command, the substitution closing on the next line, refused as the line",
			code: []string{
				`echo "::error title=Audit model::$(cat x # | tr '[:cntrl:]%' '?')"`,
				`)"`,
			},
			want: []string{
				`echo "::error title=Audit model::$(cat x # | tr '[:cntrl:]%' '?')"`,
			},
		},
		{
			name: "a # comment inside a $(...) whose tr the comment swallows, refused as the line",
			code: []string{
				`echo "::error title=Audit model::$(cat "${node}" #| tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::$(cat "${node}" #| tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a # inside a double-quoted word of a $(...)",
			code: []string{
				`echo "::error title=Audit model::the entries are: $(printf '%s' "a#b" | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a # inside a single-quoted word of a $(...)",
			code: []string{
				`echo "::error title=Audit model::the entries are: $(printf '%s' 'a#b' | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		// Bash starts a comment on an unquoted # that begins a word, and a # after the ) that closes a
		// subshell, or after a redirection operator, < or >, begins one as a # after a blank does: that ) is an
		// operator and ends the word before it. After a ), the ) a reader takes for the substitution's end
		// falls into the comment, bash never runs the tr after it, and the annotation prints the command's own
		// output, raw; after a < or >, the redirection loses its target and bash rejects the line. Either way
		// it is a line the rule cannot read, so it refuses it, and each refused row below wants the line, as the
		// rows above do (the bytes that start a comment sit in auditAnnotationCommentAfter; issue #894). A # that
		// starts no word is no comment, so the last row, a
		// ${x#pat} strip, stays accepted.
		{
			name: "a # comment after the ) of a subshell in a $(...), refused as the line",
			code: []string{
				`echo "::error title=Audit model::$( (cat "${node}")#| tr '[:cntrl:]%' '?')"`,
				`)"`,
			},
			want: []string{
				`echo "::error title=Audit model::$( (cat "${node}")#| tr '[:cntrl:]%' '?')"`,
			},
		},
		{
			name: "a # comment after a > redirection in a $(...), refused as the line",
			code: []string{
				`echo "::error title=Audit model::$(cat "${node}" >#y | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::$(cat "${node}" >#y | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a # comment after a < redirection in a $(...), refused as the line",
			code: []string{
				`echo "::error title=Audit model::$(tr '[:cntrl:]%' '?' <#y | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
			want: []string{
				`echo "::error title=Audit model::$(tr '[:cntrl:]%' '?' <#y | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		{
			name: "a # that starts no word in a $(...), a ${x#pat} strip",
			code: []string{
				`echo "::error title=Audit model::$(printf '%s' "${node#/}" | tr '[:cntrl:]%' '?')see runbook step 10"`,
			},
		},
		// The runner reads the words between :: and the first space - or between ##[ and ] - as the workflow
		// command's name, and bash substitutes an expansion, a backtick substitution or a word the quotes around
		// the name leave open before the runner reads it: echo "::${level} ..." with level=error prints an
		// ::error as any other, and one whose text holds a raw path breaks the annotation then. The rule reads a
		// command only when a letter follows :: or ##[, so each row below prints a command it cannot name and
		// therefore cannot judge, and each wants the line, the form it cannot read, as the printf and echo -e
		// rows above do (issue #894). The last two rows are the same name written with a quote and with the
		// quotes of the text around it: the source of echo ":"":error ..." holds no :: at all - two quotes sit
		// between its colons, and bash drops them - so a rule that read the mark only as written would find no
		// command in it to refuse, and the runner still reads an ::error whose text it prints as it is.
		{
			name: "a workflow command whose name is a ${...} expansion, refused as the line",
			code: []string{
				`level=error`,
				`echo "::${level} title=t::$(cat x)"`,
			},
			want: []string{`echo "::${level} title=t::$(cat x)"`},
		},
		{
			name: "a legacy workflow command whose name is a ${...} expansion, refused as the line",
			code: []string{
				`level=error`,
				`echo "##[${level}]found ${node}"`,
			},
			want: []string{`echo "##[${level}]found ${node}"`},
		},
		{
			name: "a workflow command whose name is a backtick substitution, refused as the line",
			code: []string{
				`level=error`,
				"echo \"::`level` title=t::${node}\"",
			},
			want: []string{"echo \"::`level` title=t::${node}\""},
		},
		{
			name: "a workflow command whose name starts in another quote, refused as the line",
			code: []string{
				`echo "::"error" title=t::${node}"`,
			},
			want: []string{`echo "::"error" title=t::${node}"`},
		},
		{
			name: "a workflow command whose name sits in the quotes of the text before it, refused as the line",
			code: []string{
				`echo ":"":error title=t::${node}"`,
			},
			want: []string{`echo ":"":error title=t::${node}"`},
		},
		// A mark bash builds from expansions or escapes is no mark the source spells literally, yet bash prints
		// the command, and the annotation's raw text breaks the log as any other does. Each row below prints
		// the command in bash and wants the line, the form the rule cannot read, as the rows above do (issue
		// #902, item 1). The first two put an expansion between the mark's bytes (#${e}#[error] and
		// ##${b}error] print ##[error], with e set to the empty word and b to [); the rest spell :: with bash's
		// own escapes - a backslash escape (:\:error, whose backslash is no escape inside double quotes, so
		// bash prints ::error only for the unquoted word), ANSI-C hex escapes ($'\x3a\x3aerror') and printf's
		// octal escapes ('\072\072error').
		{
			name: "a legacy workflow command whose mark an expansion splits, refused as the line",
			code: []string{
				`e=`,
				`echo "#${e}#[error]found ${node}"`,
			},
			want: []string{`echo "#${e}#[error]found ${node}"`},
		},
		{
			name: "a legacy workflow command whose mark holds an expansion, refused as the line",
			code: []string{
				`b=[`,
				`echo "##${b}error]found ${node}"`,
			},
			want: []string{`echo "##${b}error]found ${node}"`},
		},
		{
			name: "a workflow command whose mark a backslash escape splits, refused as the line",
			code: []string{
				`echo :\:error title=Audit model: found ${node}: see runbook step 10`,
			},
			want: []string{`echo :\:error title=Audit model: found ${node}: see runbook step 10`},
		},
		{
			name: "a workflow command whose mark is spelled with ANSI-C hex escapes, refused as the line",
			code: []string{
				`echo $'\x3a\x3aerror title=Audit model: found '"${node}"`,
			},
			want: []string{`echo $'\x3a\x3aerror title=Audit model: found '"${node}"`},
		},
		{
			name: "a workflow command whose mark is spelled with printf octal escapes, refused as the line",
			code: []string{
				`printf '\072\072error title=Audit model: found %s\n' "${node}"`,
			},
			want: []string{`printf '\072\072error title=Audit model: found %s\n' "${node}"`},
		},
		// An expansion right before the mark's first literal byte may stand for that byte too, so
		// "${c}:error" prints an ::error although the source spells a single colon, and the rule refuses
		// the line. A # that is a parameter expansion's operator is no mark byte, though: ${x#"${y}"}
		// strips a prefix and prints no command, so that line stays accepted. The words after an operator
		// are read on from their own first byte, so a mark a ${x:-...} default word holds is still
		// judged and refused (issue #902).
		{
			name: "a workflow command whose mark an expansion stands before, refused as the line",
			code: []string{
				`c=:`,
				`printf "${c}:error title=Audit model: found ${node}: see runbook step 10\n"`,
			},
			want: []string{`printf "${c}:error title=Audit model: found ${node}: see runbook step 10\n"`},
		},
		{
			name: "a # that is a ${name#...} operator stripping a quoted prefix",
			code: []string{
				`runner=/opt/ai-review`,
				`target=/opt/ai-review/vendor/externals.tgz`,
				`release="${target#"${runner}"/externals.}"`,
			},
		},
		{
			name: "a workflow command inside a ${x:-...} default word, refused as the line",
			code: []string{
				`printf '%s\n' "${x:-::error title=Audit model: found ${node}: see runbook step 10}"`,
			},
			want: []string{`printf '%s\n' "${x:-::error title=Audit model: found ${node}: see runbook step 10}"`},
		},
		// A pipe after an annotation's closing quote starts another command, never a further word of the
		// annotation, so a line that prints a correct annotation and pipes the log through tee prints the
		// same annotation the accepted row "a quoted annotation redirected to the step's own output" above
		// prints. The rule once refused it, as the line and for the variable the tee's own words hold, so the
		// two rows below pin the accepted direction (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee to the step summary",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY"`,
			},
		},
		{
			name: "a quoted annotation piped through tee to stderr",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee /dev/stderr`,
			},
		},
		// Only tee prints the annotation as echo printed it: any other pipeline stage may change what
		// reaches the log, so the annotation stays unquoted to the line's end and the line is refused. And
		// the rest of the line after the tee is read as the rest of the line, so a second, unread annotation
		// after it is refused too (issue #902, item 2).
		{
			name: "a quoted annotation piped through grep, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | grep -F 'found no node file'`,
			},
			want: []string{`echo "::error title=Audit model: found no node file: see runbook step 10" | grep -F 'found no node file'`},
		},
		{
			name: "a second, unread annotation after a quoted one piped through tee, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY"; echo "::${level} title=t: found ${node}"`,
			},
			want: []string{`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY"; echo "::${level} title=t: found ${node}"`},
		},
		// A tee prints the annotation as echo printed it only while tee is the last stage: a stage after it,
		// a process substitution among its own words, or a tr or sed that turns the rendering's ? back into the
		// % it replaced all rewrite the text on its way to the log, so a name holding a literal %0A reaches the
		// log as the break the rendering removed, and the line is refused as the line a non-tee stage's is.
		// These rows pin the refusal the rule's own words ask for (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee and then through a tr that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee | tr '?' '%'`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee | tr '?' '%'`},
		},
		{
			name: "a quoted annotation piped through tee into a file and then through a sed that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee /dev/null | sed 's/?/%/g'`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee /dev/null | sed 's/?/%/g'`},
		},
		{
			name: "a quoted annotation piped through tee into a process substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee >(tr '?' '%')`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee >(tr '?' '%')`},
		},
		// |& is one operator, not the single pipe the rule accepts before tee, so the line prints an
		// annotation the rule reads, refused as the line (issue #902, item 2).
		{
			name: "a quoted annotation piped to a tee with |&, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" |& tee /dev/stderr`,
			},
			want: []string{`echo "::error title=Audit model: found no node file: see runbook step 10" |& tee /dev/stderr`},
		},
		// The mark a $'...' word prints is no literal mark the rule reads, and a printf format's \0NNN octal
		// escape is as unreadable as its \NNN form, so both lines are refused as the line (issue #902, item 1).
		{
			name: "a workflow command whose mark a $'...' word spells, refused as the line",
			code: []string{
				`echo $'::error title=Audit model: found no node file: see runbook step 10'`,
			},
			want: []string{`echo $'::error title=Audit model: found no node file: see runbook step 10'`},
		},
		{
			name: "a workflow command whose mark is spelled with printf \\0NNN octal escapes, refused as the line",
			code: []string{
				`printf '\0072\0072error title=Audit model: found %s\n' "${node}"`,
			},
			want: []string{`printf '\0072\0072error title=Audit model: found %s\n' "${node}"`},
		},
		// The escape check reads every form of a numeric escape, not only the \xNN and the \NNN forms the rows
		// above pin: \uNNNN (\u003a for :, \u005b for [), the bare octal \NNN (\133 for [) and \x23 for # each
		// spell a mark byte printf prints as that byte, so the line that prints the command is refused as the
		// line (issue #902, item 1).
		{
			name: "a workflow command whose mark is spelled with printf \\u escapes, refused as the line",
			code: []string{
				`printf '\u003a\u003aerror title=Audit model: found %s\n' "${node}"`,
			},
			want: []string{`printf '\u003a\u003aerror title=Audit model: found %s\n' "${node}"`},
		},
		{
			name: "a legacy workflow command whose mark is spelled with a printf \\u escape, refused as the line",
			code: []string{
				`printf '##\u005berror]found %s\n' "${node}"`,
			},
			want: []string{`printf '##\u005berror]found %s\n' "${node}"`},
		},
		{
			name: "a legacy workflow command whose mark is spelled with a bare printf octal escape, refused as the line",
			code: []string{
				`printf '##\133error]found %s\n' "${node}"`,
			},
			want: []string{`printf '##\133error]found %s\n' "${node}"`},
		},
		{
			name: "a legacy workflow command whose mark is spelled with printf \\x hex escapes, refused as the line",
			code: []string{
				`printf '\x23\x23[error]found %s\n' "${node}"`,
			},
			want: []string{`printf '\x23\x23[error]found %s\n' "${node}"`},
		},
		// The escape check reads the digits of the form each escape spells and no other: a \0 that no octal
		// digit follows is the NUL byte and printf prints the x3a after it as itself, and \x58 is X, so neither
		// line spells a mark byte, prints a workflow command or is refused (issue #902, item 2).
		{
			name: "a printf format holding a \\0 that no octal digit follows",
			code: []string{
				`printf 'a\0x3ab'`,
			},
		},
		{
			name: "a printf format holding a \\x escape of no mark byte",
			code: []string{
				`printf '\x58'`,
			},
		},
		// A tab ends tee's word as a space does, so the annotation is the same accepted one the space spelling
		// above prints, and the rule once refused it as the line (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee, a tab before its -a",
			code: []string{
				"echo \"::error title=Audit model: found no node file: see runbook step 10\" | tee\t-a \"$GITHUB_STEP_SUMMARY\"",
			},
		},
		// A tee's own words may run a command that rewrites the annotation on its way to the log while the
		// stage after the pipe is still tee alone: a command substitution among the tee's words names the file
		// tee writes, so tr '?' '%' >&2 hands tee the % it restored, and the %0A of a name reaches the log as
		// the break the rendering removed. Neither spelling, unquoted or double-quoted, nor a backtick
		// substitution, is the tee's own word: each opens a command outside the annotation and the line is
		// refused as the line (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee to an unquoted command substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee $(tr '?' '%' >&2)`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee $(tr '?' '%' >&2)`},
		},
		{
			name: "a quoted annotation piped through tee to a double-quoted command substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee "$(tr '?' '%' >&2)"`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee "$(tr '?' '%' >&2)"`},
		},
		{
			name: "a quoted annotation piped through tee to a backtick substitution that restores %, refused as the line",
			code: []string{
				"echo \"::error title=x: found ${n//[[:cntrl:]%]/?}\" | tee `tr '?' '%' >&2`",
			},
			want: []string{"echo \"::error title=x: found ${n//[[:cntrl:]%]/?}\" | tee `tr '?' '%' >&2`"},
		},
		// A $'...' word is quoted too, and a quote escaped inside it ends no word of the tee's: the row's word
		// prints a lone quote and the stages after it rewrite the annotation as any unquoted pipeline does, so
		// the line is refused as the line (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee to a $'...' word holding an escaped quote, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee $'\'' | tr '?' '%' #'`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee $'\'' | tr '?' '%' #'`},
		},
		// A backslash at the end of the tee's line continues the command on the next one, where a tr that
		// restores % runs: the first line is the line that pipelines the annotation into a stage after tee and
		// is refused as the line, as the single-line spelling above is (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee at a line's end, continued with a tr that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee \`,
				`| tr '?' '%'`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee \`},
		},
		// A tee that writes the step summary alone, with --append or -a, or that redirects its own output to
		// /dev/null, rewrites nothing: the annotation reaches the log as echo printed it, and the rows pin the
		// accepted direction the rows above must not narrow (issue #902, item 2).
		{
			name: "a quoted annotation piped through tee --append to the step summary",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee --append "${GITHUB_STEP_SUMMARY}"`,
			},
		},
		{
			name: "a quoted annotation piped through tee -a to the step summary, its own output redirected",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY" >/dev/null`,
			},
		},
		// The allow list's edges: the step summary braced as "${GITHUB_STEP_SUMMARY}" and a ; that ends the
		// tee's command are accepted, while a glob or a brace expansion among the tee's words names no file the
		// list lets tee write and is refused as the line (issue #902). The braces are read as the word they are,
		// so only the step summary may be braced: they accept no other name, and the "$BASH_ENV" row below
		// stays refused.
		{
			name: "a quoted annotation piped through tee to a braced variable, its own output redirected to a descriptor",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "${GITHUB_STEP_SUMMARY}" >&2`,
			},
		},
		{
			name: "a quoted annotation piped through tee to stderr, another command after it",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee /dev/stderr; echo done`,
			},
		},
		{
			name: "a quoted annotation piped through tee to a glob, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee *`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee *`},
		},
		{
			name: "a quoted annotation piped through tee to a brace expansion, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee {a,b}`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee {a,b}`},
		},
		// A # that starts a word ends bash's line: what follows it is a comment, never a further pipeline
		// stage, so a trailing comment after an accepted tee, and one after the annotation alone, leaves the
		// annotation accepted. A # inside a word starts no comment, so the stage after the tee is read and the
		// line is refused as the line (issue #902).
		{
			name: "a quoted annotation piped through tee to the step summary, a trailing comment holding a pipe",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY" # a | b`,
			},
		},
		{
			name: "a quoted annotation, a trailing comment holding a pipe",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # a | b`,
			},
		},
		{
			name: "a quoted annotation piped through tee to a file whose name holds a #, then through a tr that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee a#b | tr '?' '%'`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee a#b | tr '?' '%'`},
		},
		// A # ends the line only where a word may start: a redirection still wants its target, so a # after
		// the > names none and bash reports a syntax error rather than reading a comment, and the line is
		// refused as the line (issue #902).
		{
			name: "a quoted annotation piped through tee to the step summary, a redirection whose target is a comment, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY" > # c`,
			},
			want: []string{`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -a "$GITHUB_STEP_SUMMARY" > # c`},
		},
		// Only a blank separates the pipe from its stage and tee's own words: a vertical tab before tee, or a
		// no-break space before its -a, makes another word there, so the stage is no tee and the line is
		// refused as the line (issue #902).
		{
			name: "a quoted annotation piped through a stage whose tee starts after a vertical tab, refused as the line",
			code: []string{
				"echo \"::error title=Audit model: found no node file: see runbook step 10\" |\vtee -a \"$GITHUB_STEP_SUMMARY\"",
			},
			want: []string{"echo \"::error title=Audit model: found no node file: see runbook step 10\" |\vtee -a \"$GITHUB_STEP_SUMMARY\""},
		},
		{
			name: "a quoted annotation piped through a tee whose -a starts after a no-break space, refused as the line",
			code: []string{
				"echo \"::error title=Audit model: found no node file: see runbook step 10\" | tee\u00a0-a \"$GITHUB_STEP_SUMMARY\"",
			},
			want: []string{"echo \"::error title=Audit model: found no node file: see runbook step 10\" | tee\u00a0-a \"$GITHUB_STEP_SUMMARY\""},
		},
		// A redirection after the annotation's closing quote opens a command of its own as the ; of a command
		// list does, and the redirection's target may run one: a process substitution or a command substitution
		// among its words prints the annotation as the line's command wrote it, then hands the text to a command
		// that rewrites it on its way to the log, so a tr '?' '%' there turns the rendering's ? back into the %
		// of a name's literal %0A. The target is therefore read as the tee's own words are (issue #902), and the
		// rows below refuse the line a target the rule cannot read. The accepted direction stays the one a step
		// needs: a descriptor, >&3, which is the row "a quoted annotation redirected to the step's own output"
		// above, a redirection of stderr only, 2>/dev/null and 2>&1, and the two files such a redirection may
		// name, /dev/null and /dev/stderr, each of which changes nothing of the text.
		{
			name: "a quoted annotation redirected to a process substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" > >(tr '?' '%')`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" > >(tr '?' '%')`},
		},
		{
			name: "a quoted annotation appended to a process substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" >> >(tr '?' '%')`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" >> >(tr '?' '%')`},
		},
		{
			name: "a quoted annotation redirected to a command substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" > $(tr '?' '%' >&2)`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" > $(tr '?' '%' >&2)`},
		},
		// The descriptor a redirection names is a word of its own, read as the target is: 2> >(...) sends the
		// annotation's stderr to the same command a bare > would, so the line is refused as the line (issue
		// #902).
		{
			name: "a quoted annotation whose stderr is redirected to a process substitution that restores %, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" 2> >(tr '?' '%')`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" 2> >(tr '?' '%')`},
		},
		// A file the redirection's list does not name hands the annotation to a later reader rather than to
		// the log, so the line is refused as the line (issue #902).
		{
			name: "a quoted annotation redirected to a plain file, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" > somefile`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" > somefile`},
		},
		{
			name: "a quoted annotation redirected to /dev/null",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" > /dev/null`,
			},
		},
		{
			name: "a quoted annotation redirected to stderr",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" >&2`,
			},
		},
		// A descriptor on the left of a redirection picks the stream that redirection sends: 2>/dev/null and
		// 2>&1 move the command's stderr, which holds none of the annotation, so its own output - the log's -
		// stays as echo printed it and the annotation is accepted (issue #902).
		{
			name: "a quoted annotation whose stderr is redirected to /dev/null",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" 2>/dev/null`,
			},
		},
		{
			name: "a quoted annotation whose stderr is redirected to its stdout",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" 2>&1`,
			},
		},
		// The files a tee may name are narrowed to the honest uses: the step summary, which the log's reader
		// writes the annotation to on purpose, and /dev/stdout, /dev/stderr and /dev/null, which change nothing
		// of the text. Every other target hands the annotation to something else - /dev/fd/3 to a descriptor the
		// step opened, $BASH_ENV and $GITHUB_ENV to the next step's shell or environment, a plain file to a later
		// command that may re-read it - so the tee's words no longer prove the annotation reaches the log as echo
		// printed it and the line is refused as the line (issue #902). A redirection among the
		// tee's own words is read the same way, so a 1>/dev/fd/3 beside an accepted /dev/null is refused too.
		{
			name: "a quoted annotation piped through tee to a descriptor path, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee /dev/fd/3`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee /dev/fd/3`},
		},
		{
			name: "a quoted annotation piped through tee to /dev/null, its own output redirected to a descriptor path, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee /dev/null 1>/dev/fd/3`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee /dev/null 1>/dev/fd/3`},
		},
		{
			name: "a quoted annotation piped through tee to $BASH_ENV, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee -a "$BASH_ENV"`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee -a "$BASH_ENV"`},
		},
		{
			name: "a quoted annotation piped through tee to $GITHUB_ENV, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee -a "$GITHUB_ENV"`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee -a "$GITHUB_ENV"`},
		},
		{
			name: "a quoted annotation piped through tee to a plain file, refused as the line",
			code: []string{
				`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee somefile`,
			},
			want: []string{`echo "::error title=x: found ${n//[[:cntrl:]%]/?}" | tee somefile`},
		},
		{
			name: "a quoted annotation piped through tee to stdout",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee /dev/stdout`,
			},
		},
		{
			name: "a quoted annotation piped through tee only to /dev/null",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee /dev/null`,
			},
		},
		// tee's -a and -i have the long spellings --append and --ignore-interrupts, which change no byte of
		// what tee writes, and -- ends its options so the word after it is a file: each spelling names the
		// summary or /dev/stderr the short rows above already accept, so the allow list must read them as the
		// options they are (issue #902).
		{
			name: "a quoted annotation piped through tee --append= to the step summary",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee --append="$GITHUB_STEP_SUMMARY"`,
			},
		},
		{
			name: "a quoted annotation piped through tee -- to stderr",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" | tee -- /dev/stderr`,
			},
		},
		// A # that starts a word ends bash's line, so what follows it is a comment bash never runs: a comment
		// prints nothing, and no command, expansion or escape it holds can reach the log. The rule therefore
		// reads no annotation in it and judges no mark it spells - a literal ::error line quoted in the comment
		// no more than the \x3a\x3a a trailing comment assembles - as it already reads no mark after the
		// annotation's own # (issue #902).
		{
			name: "a quoted annotation whose trailing comment names an ::error line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # ::error raw ${n}`,
			},
		},
		{
			name: "a quoted annotation whose trailing comment spells the mark with numeric escapes",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # \x3a\x3a raw ${n}`,
			},
		},
		// A lone | or a redirection after a compound command's own closer is what the words right after the
		// annotation's closing quote never are, yet it is where such a command ends: a { ...; } group, a for
		// loop's done, an if's fi or a function body can hold the annotation and then hand the text it printed
		// to a stage or a redirection target that rewrites it, a tr '?' '%' among them, which turns the
		// rendering's ? back into the % of a name's literal %0A. The rule reads the rest of the line after the
		// annotation as the further commands it is (issue #902), so each row below is refused as the line, and
		// the last one is the $BASH_ENV tee the rows above already refuse where it stands right after the
		// annotation's quote.
		{
			name: "a quoted annotation a group's closer hands to a tr that restores %, refused as the line",
			code: []string{
				`{ echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; } | tr '?' '%'`,
			},
			want: []string{`{ echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; } | tr '?' '%'`},
		},
		{
			name: "a quoted annotation a group's closer redirects to a process substitution that restores %, refused as the line",
			code: []string{
				`{ echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; } > >(tr '?' '%')`,
			},
			want: []string{`{ echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; } > >(tr '?' '%')`},
		},
		{
			name: "a quoted annotation a for loop's done hands to a tr that restores %, refused as the line",
			code: []string{
				`for x in 1; do echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; done | tr '?' '%'`,
			},
			want: []string{`for x in 1; do echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; done | tr '?' '%'`},
		},
		{
			name: "a quoted annotation an if's fi redirects to a process substitution that restores %, refused as the line",
			code: []string{
				`if true; then echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; fi > >(tr '?' '%')`,
			},
			want: []string{`if true; then echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; fi > >(tr '?' '%')`},
		},
		{
			name: "a quoted annotation a function's closer hands to a tr that restores %, refused as the line",
			code: []string{
				`f() { echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; }; f | tr '?' '%'`,
			},
			want: []string{`f() { echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; }; f | tr '?' '%'`},
		},
		{
			name: "a quoted annotation a group's closer pipes through tee to $BASH_ENV, refused as the line",
			code: []string{
				`{ echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; } | tee -a "$BASH_ENV"`,
			},
			want: []string{`{ echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; } | tee -a "$BASH_ENV"`},
		},
		// bash accepts a redirection before the command name, so the words to the left of the annotation's echo
		// send the line's output to a target the rows above refuse to the right of the annotation's closing
		// quote: a > >(tr '?' '%') hands it to the process substitution that restores the %, a plain file hands
		// it to a later reader, and an exec repoints the shell's own stdout for what follows. The rule reads the
		// words after that quote only, so each row below is refused as the line (issue #902).
		{
			name: "a quoted annotation whose line redirects its stdout to a process substitution that restores % before the echo, refused as the line",
			code: []string{
				`> >(tr '?' '%') echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`,
			},
			want: []string{`> >(tr '?' '%') echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`},
		},
		{
			name: "a quoted annotation whose line redirects its stdout by descriptor to a process substitution that restores % before the echo, refused as the line",
			code: []string{
				`1> >(tr '?' '%') echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`,
			},
			want: []string{`1> >(tr '?' '%') echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`},
		},
		{
			name: "a quoted annotation a group's leading redirection hands to a process substitution that restores %, refused as the line",
			code: []string{
				`{ > >(tr '?' '%') echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; }`,
			},
			want: []string{`{ > >(tr '?' '%') echo "::error title=x: found ${n//[[:cntrl:]%]/?}"; }`},
		},
		{
			name: "a quoted annotation whose line redirects its stdout to a plain file before the echo, refused as the line",
			code: []string{
				`>somefile echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`,
			},
			want: []string{`>somefile echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`},
		},
		{
			name: "a quoted annotation whose redirection before the echo appends the line's output to $BASH_ENV, refused as the line",
			code: []string{
				`true; >>"$BASH_ENV" echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`,
			},
			want: []string{`true; >>"$BASH_ENV" echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`},
		},
		{
			name: "a quoted annotation whose line repoints the shell's stdout through exec to a process substitution that restores %, refused as the line",
			code: []string{
				`exec > >(tr '?' '%'); echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`,
			},
			want: []string{`exec > >(tr '?' '%'); echo "::error title=x: found ${n//[[:cntrl:]%]/?}"`},
		},
		// The words before the echo are read for the redirections alone, and a > the line holds as a comparison
		// is one of them: the rule reads (( n > 0 )) as a redirection to a target it does not accept and refuses
		// the line, deliberately, since it cannot tell the two apart (issue #902).
		{
			name: "a quoted annotation whose command a comparison's && runs, refused as the line",
			code: []string{
				`(( n > 0 )) && echo "::error title=Audit model: found no node file: see runbook step 10"`,
			},
			want: []string{
				`(( n > 0 )) && echo "::error title=Audit model: found no node file: see runbook step 10"`,
			},
		},
		// The two redirects a step honestly writes to the left of the echo hand the annotation to /dev/null and
		// to stderr, so they stay accepted there, and a lone | before the echo only makes it a later stage of
		// the pipeline, whose own output is not piped on (issue #902).
		{
			name: "a quoted annotation whose stderr the line sends to /dev/null before the echo",
			code: []string{
				`2>/dev/null echo "::error title=Audit model: found no node file: see runbook step 10"`,
			},
		},
		{
			name: "a quoted annotation whose line sends stdout to stderr before the echo",
			code: []string{
				`>&2 echo "::error title=Audit model: found no node file: see runbook step 10"`,
			},
		},
		{
			name: "a quoted annotation a lone pipe before the echo makes a later stage of the pipeline",
			code: []string{
				`cmd | echo "::error title=Audit model: found no node file: see runbook step 10"`,
			},
		},
		// The refusal above must not narrow the ; that ends the annotation's own command: what follows it runs
		// as a command of its own, and an echo of plain text, an && true || false and an exit 1 each print no
		// command that rewrites the annotation, so their lines stay accepted (issue #902).
		{
			name: "a quoted annotation whose command a ; ends, a second echo after it",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; echo done`,
			},
		},
		{
			name: "a quoted annotation whose command && and || end, no command that rewrites it",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" && true || false`,
			},
		},
		{
			name: "a quoted annotation whose command a ; ends, an exit after it",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; exit 1`,
			},
		},
		// The words after that ; are read as the further commands they are, so a pipe or a redirection there
		// is judged by what it hands the line's output to (issue #902): a second echo whose stderr goes to its
		// stdout and whose output goes to /dev/null changes nothing of what reaches the log, and a pipe spelled
		// inside a single-quoted word is no pipeline stage, while an output redirection to a plain file hands
		// that echo's text to a later reader and refuses the line. The same holds for a nested annotation: the
		// || { ...; exit 1; } group the model job writes prints on and hands its output to nothing.
		{
			name: "a quoted annotation whose command a ; ends, followed by an echo whose stderr goes to its stdout and its output to /dev/null",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; echo x 2>&1 >/dev/null`,
			},
		},
		{
			name: "a quoted annotation whose command a ; ends, followed by an echo whose single-quoted word holds a pipe",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; echo 'a|b'`,
			},
		},
		{
			name: "a quoted annotation ended by ||, a second annotation inside the group that follows it and exits",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" || { echo "::error title=Audit model: found no node file: see runbook step 10"; exit 1; }`,
			},
		},
		{
			name: "a quoted annotation whose command a ; ends, followed by an echo redirected to a plain file, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; echo x > out`,
			},
			want: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; echo x > out`,
			},
		},
		// The # that ends a comment ends nothing in an unquoted here-doc body, where bash reads the # as a
		// word of the command the runner sees: the legacy ##[ mark after it still prints a command, and the
		// field the step has not rendered breaks the log through it, so the body line is the line the rule
		// refuses (issue #902). A cut comment is therefore still read for the ##[ mark, while a :: mark is read
		// only at a line's start and stays unread in a comment: the single-line spelling after the here-doc row
		// is refused as the line, and the trailing comment whose :: mark the accepted row above holds stays
		// accepted.
		{
			name: "a legacy workflow command in an unquoted here-doc body, refused as the body line",
			code: []string{
				`cat <<EOF`,
				`echo "::error title=Audit model: found no node file: see runbook step 10" # ##[error]${raw}`,
				`EOF`,
			},
			want: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # ##[error]${raw}`,
			},
		},
		{
			name: "a quoted annotation whose trailing comment holds a legacy workflow command, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # ##[error]${raw}`,
			},
			want: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # ##[error]${raw}`,
			},
		},
		// The cut comment is read for the legacy ##[ mark however it spells its bytes, so the # of a ##[error]
		// written with \x23 escapes is refused as the literal # is, where the :: escapes of the accepted row
		// above are left alone (issue #902).
		{
			name: "a quoted annotation whose trailing comment spells the legacy mark with \\x23 escapes, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # \x23\x23[error]${raw}`,
			},
			want: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10" # \x23\x23[error]${raw}`,
			},
		},
		// A ; ends the annotation's command list, and the # that follows it starts a word of its own there, so
		// the comment runs to the line's end and the rule reads it whole, as it reads any word after the ;: the
		// :: mark in it is refused with the line, deliberately, where the comment after the annotation's own
		// closing quote is left alone (issue #902).
		{
			name: "a quoted annotation whose command a ; ends, a comment after it naming an ::error line, refused as the line",
			code: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; # ::error raw ${n}`,
			},
			want: []string{
				`echo "::error title=Audit model: found no node file: see runbook step 10"; # ::error raw ${n}`,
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

// TestAuditAnnotationMarkReaderWorkStaysLinear pins the rule's cost over the line shape issue #902's reader exists for
// in the work the reader does, not in time: one line of 160 ${a} expansions and no literal mark byte, read for each of
// the two marks. auditAnnotationMarkAt tries every number of a mark's missing bytes at each of them, so before
// auditAnnotationMarkReader remembered its answers the line was read once per path through the expansions, about
// 290 ms, and the rule the audit's own check runs over every workflow it reads took that long on a line a session
// writes as easily as any other; the reader remembers the answer for every position and state, which keeps that work
// affine in the line's length. A rule that stops remembering that answer is what this test holds out. It counts the
// calls the reader makes and the answers it evaluates instead of timing them, so no clock and no machine's load decides
// the verdict (CLAUDE.md, Testing: default tests never depend on time or map order). What it counts is the reader's own
// walk and nothing wider: the byte scans of the helpers around it, auditAnnotationOpaqueEnd's and
// auditAnnotationExpansionScan's among them, move no counter here.
//
// auditAnnotationReadMark reports the work of one read of one mark: Calls is every call of the reader's markAt, the
// answered ones included, and Evaluations is every run of auditAnnotationMarkAt, one per answer the reader did not
// have. Three bounds follow from that structure, and none of them from a measured number:
//
//   - Evaluations stays inside the reader's key space. An answer is keyed by the position the read starts at, of which
//     a line of n bytes has n+1 since a read may start at its end, and by the state: the mark's matched bytes, 0 to
//     len(mark), so len(mark)+1 of them, and the literal, split and held bytes, 8. A key is evaluated only where the
//     reader has no answer for it, so the reader evaluates each key at most once, and
//     Evaluations <= (len(line)+1) * (len(mark)+1) * 8.
//   - Every evaluation makes a bounded number of calls: one at the next byte for a matched mark byte, one for a quote
//     or a backslash that splits the mark, or one per number of held bytes, len(mark)-matched+1 tries and so at most
//     len(mark)+1 of them; and the rule starts a read at most once per byte of the line. So
//     Calls <= len(line) + Evaluations * (len(mark)+1).
//
// Together the two make the counted work affine in the line's length, with a constant that depends on the mark alone:
// Calls <= len(line) + (len(line)+1) * (len(mark)+1) * 8 * (len(mark)+1). A reader without the memo evaluates one line
// once per path through its expansions, whose count grows far past that bound with the expansions the line holds, as
// the 290 ms did, and stays outside it whatever the machine's speed. The counters read the reader's own walk, not a
// rule's whole cost: the helpers' scans of the line's bytes, in auditAnnotationOpaqueEnd, auditAnnotationExpansionScan,
// auditAnnotationExpansionOperator and the rest of auditAnnotationRefusals, are not counted here.
//
// The counts are also held positive, and Calls above Evaluations, so that a reader which walked nothing is not read as
// cheap, nor is one that answered every call from a table filled before the line was walked: on this line no literal
// mark byte, quote or backslash stands, so no state's literal or split byte is ever set, and a read lands on a start
// byte or on an expansion's end. Each of the 160 expansions starts a ${a} that closes four bytes later, and its read
// tries len(mark)+1 numbers of held bytes at that end; the held reads short of the mark try the rest of the numbers
// again, (len(mark)+1)*(len(mark)+2)/2 - 1 calls a block, and the last expansion's held reads reach the line's end and
// call nothing. The 160 expansions therefore make at least 160*(len(mark)+1) + 159*((len(mark)+1)*(len(mark)+2)/2 - 1)
// calls, 1,275 for :: and 2,071 for ##[, where a line of 642 bytes has 643 positions a key can name (0 to 642: a
// recursion reaches the line's end, the start loop never does) and at most len(mark)+1 held states of each of the 160
// expansion ends: at most 1,123 and 1,283 evaluations. The calls outnumber the evaluations on this line by its own
// structure, before any clock could say a thing about it (issue #902).
func TestAuditAnnotationMarkReaderWorkStaysLinear(t *testing.T) {
	t.Parallel()

	// The line of issue #902's report: two bytes of prefix and 160 ${a} words, 642 bytes in all, and no literal mark
	// byte, so the reader walks the whole of it.
	line := "x=" + strings.Repeat("${a}", 160)

	// The line prints no workflow command, so the rule reports none: a rule read over another line says nothing of the
	// work this one costs.
	if refusals := auditAnnotationRefusals([]string{line}); len(refusals) != 0 {
		t.Fatalf("the rule reported %d refusals over the %d-byte line of 160 expansions, want none: the line prints no workflow command, so the work counted here is the walk of a line the rule reads whole (issue #902)",
			len(refusals), len(line))
	}

	for _, mark := range auditAnnotationCommandMarks {
		t.Run("the "+mark+" mark", func(t *testing.T) {
			t.Parallel()

			held, work := auditAnnotationReadMark(line, mark)

			if held {
				t.Fatalf("auditAnnotationReadMark read the %q mark out of the %d-byte line of 160 expansions, want it unheld: the line holds no literal mark byte, quote or backslash, so no state can hold a matched mark byte and no read can answer true, and a count taken over a read that answered true is a count of another line (issue #902)",
					mark, len(line))
			}

			if rule := auditAnnotationHoldsUnreadMark(line, mark); rule != held {
				t.Fatalf("auditAnnotationHoldsUnreadMark read the %q mark as held=%t where auditAnnotationReadMark read it as held=%t over the same %d-byte line: the rule's answer is that read's answer, or the work counted beside it is the work of another question (issue #902)",
					mark, rule, held, len(line))
			}

			if work.Calls <= 0 || work.Evaluations <= 0 {
				t.Fatalf("auditAnnotationReadMark counted %d calls and %d evaluations over the %d-byte line of the %q mark, want both positive: a reader that walked no byte of the line says nothing of the work of walking it (issue #902)",
					work.Calls, work.Evaluations, len(line), mark)
			}

			if space := (len(line) + 1) * (len(mark) + 1) * 8; work.Evaluations > space {
				t.Fatalf("auditAnnotationReadMark evaluated an answer %d times over the %d-byte line of the %q mark, want at most the %d keys of the reader's space (the %d positions, the %d numbers of matched bytes and the 8 states of the three flags): a reader without the memo evaluates one line once per path through its expansions, and a line a session writes can hold as many expansions as it likes (issue #902)",
					work.Evaluations, len(line), mark, space, len(line)+1, len(mark)+1)
			}

			if bound := len(line) + work.Evaluations*(len(mark)+1); work.Calls > bound {
				t.Fatalf("auditAnnotationReadMark called markAt %d times over the %d-byte line of the %q mark, want at most the %d start bytes plus %d calls for each of its %d evaluations = %d: an evaluation makes one call at the next byte for a matched mark byte, one for a quote or a backslash, or one for each of at most len(mark)+1 numbers of held bytes, and none makes more than len(mark)+1 (issue #902)",
					work.Calls, len(line), mark, len(line), len(mark)+1, work.Evaluations, bound)
			}

			if work.Calls <= work.Evaluations {
				t.Fatalf("auditAnnotationReadMark called markAt %d times and evaluated %d answers over the %d-byte line of the %q mark, want more calls than evaluations: the 160 expansions fan out to the next one and the held reads they leave fan out again, 1,275 calls for :: and 2,071 for ##[ against at most 1,123 and 1,283 evaluations, so a reader whose calls do not exceed its evaluations answered no call it had already answered, or walked another line (issue #902)",
					work.Calls, work.Evaluations, len(line), mark)
			}
		})
	}
}

// TestAuditAnnotationHelperScansStayLinear pins the byte scans of the three helpers the rule reads a line's workflow
// commands with - auditAnnotationHoldsACommand, auditAnnotationHoldsMark and auditAnnotationCommandWord - in the work each
// helper does, not in time (issue #940). The mark reader's own work is counted by TestAuditAnnotationMarkReaderWorkStaysLinear
// (issue #902); the helpers around it walk the same step text byte by byte, and a later change could make one of them scan
// the line once per byte of it, or each of its words, without any test noticing.
//
// Each row builds a line from a unit repeated n times and reads the helper over it at lengths that double, so a helper
// that scans the line once per byte doubles its work with the line (linear), one that scans it once per pair of bytes
// quadruples it (quadratic), and one that reads only a word's first bytes does not grow at all. The bound is
// auditAnnotationWorkGrowsAtMostLinearly, and TestAuditAnnotationScanBoundRefusesAQuadraticGrowth pins that the bound
// refuses a count that grows with the line's square, so a bound loosened until nothing fails is itself a failure.
//
// The counts are also held positive at the shortest length: a helper that walked nothing is not read as cheap, and a
// helper's scans are its own, not a clock's and not another helper's (CLAUDE.md, Testing: default tests never depend on
// time or map order).
//
// Every row reads its helper twice, once through the shipped function the rule calls and once through the Work variant the
// count comes from, and holds the two answers equal: the shipped function is what the rule refuses a line with, so a
// later edit that stopped delegating to the counted loop would leave the suite green with the counted work no longer the
// helper's work. Two rows are mark-dense - a line of `::` and one of `##` with no `[` after it - where a reader that
// restarted its scan one byte past a match, or re-read the line per match, would show (issue #940).
func TestAuditAnnotationHelperScansStayLinear(t *testing.T) {
	t.Parallel()

	// lengths are the line lengths each row is read at, doubling: every pair is one doubling of the input, and the work of
	// the longer line is held to twice the work of the shorter one.
	lengths := []int{128, 256, 512, 1024}

	tests := []struct {
		name string
		unit string // the line is this repeated to the row's length
		// held is the shipped helper, whose answer the counted read has to be.
		held func(string) bool
		// read reads the same line through the helper's Work variant: its answer, and the scans it counted.
		read func(string) (bool, auditAnnotationScans)
		// why says what the helper scans and why the bound follows, carried by every failure of the row.
		why string
	}{
		{
			name: "auditAnnotationHoldsMark over a line with no mark",
			unit: "a",
			held: func(line string) bool { return auditAnnotationHoldsMark(line, auditAnnotationCommandMark) },
			read: func(line string) (bool, auditAnnotationScans) {
				return auditAnnotationHoldsMarkWork(line, auditAnnotationCommandMark)
			},
			why: "the :: mark is two bytes the line never holds, so the helper reads every start byte and one of the two the mark has; a helper that still called strings.Index once per start position would scan the line once per position, and the doubling would quadruple its count",
		},
		{
			name: "auditAnnotationHoldsMark over a line with no legacy mark",
			unit: "a",
			held: func(line string) bool { return auditAnnotationHoldsMark(line, auditAnnotationLegacyCommandMark) },
			read: func(line string) (bool, auditAnnotationScans) {
				return auditAnnotationHoldsMarkWork(line, auditAnnotationLegacyCommandMark)
			},
			why: "the ##[ mark is three bytes and the line holds no #, so every start position is compared against the mark's first byte and no more; the count is one pass over the line",
		},
		{
			name: "auditAnnotationHoldsMark over a line of the :: mark repeated",
			unit: "::",
			held: func(line string) bool { return auditAnnotationHoldsMark(line, auditAnnotationCommandMark) },
			read: func(line string) (bool, auditAnnotationScans) {
				return auditAnnotationHoldsMarkWork(line, auditAnnotationCommandMark)
			},
			why: "the line holds the mark at every other byte, so the reader finds a match at each one and continues after it: a reader that restarted one byte past the match instead would read each byte twice, and one that read the whole line again per match would count its square",
		},
		{
			name: "auditAnnotationHoldsMark over a line of ## with no [ after it",
			unit: "##",
			held: func(line string) bool { return auditAnnotationHoldsMark(line, auditAnnotationLegacyCommandMark) },
			read: func(line string) (bool, auditAnnotationScans) {
				return auditAnnotationHoldsMarkWork(line, auditAnnotationLegacyCommandMark)
			},
			why: "every start position holds the mark's first two bytes and refuses its third, so the count is three comparisons a position: a reader that rescanned from each position for the whole mark would count more than the three bytes the mark has, and the doubling would show it",
		},
		{
			name: "auditAnnotationHoldsACommand over a line with no mark",
			unit: "a",
			held: auditAnnotationHoldsACommand,
			read: auditAnnotationHoldsACommandWork,
			why:  "both marks are read over the whole line, so the count is the two helpers' counts added together, and it stays one pass over the line",
		},
		{
			name: "auditAnnotationCommandWord over a word that starts the :: mark",
			unit: ":",
			held: auditAnnotationCommandWord,
			read: auditAnnotationCommandWordWork,
			why:  "the helper reads the mark's two bytes and the letter after them, so its count is a constant of the marks and does not grow with the word: a row whose word is all colons reads the mark and fails on the third byte, and one long enough to hold a letter after it reads the same two bytes and the letter",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			previous := 0

			for i, length := range lengths {
				line := strings.Repeat(tc.unit, length/len(tc.unit)+1)[:length]

				counted, work := tc.read(line)
				if held := tc.held(line); held != counted {
					t.Fatalf("%s reads the %d-byte line of %q as held=%t, where the Work variant whose scans this row counts reads it as held=%t: the shipped helper has to be the one whose work is counted, or the row pins the cost of a function the rule no longer calls (issue #940); %s",
						tc.name, length, tc.unit, held, counted, tc.why)
				}

				if work <= 0 {
					t.Fatalf("%s counted %d byte scans over a %d-byte line, want more than none: a helper that walked no byte of the line says nothing of the work of walking it, and the bound below would pass it (issue #940); %s",
						tc.name, work, length, tc.why)
				}

				if i > 0 && !auditAnnotationWorkGrowsAtMostLinearly(previous, int(work)) {
					t.Fatalf("%s counted %d byte scans over a %d-byte line where the %d-byte line took %d, which is not a growth at most linear in the line: doubling the line has to at most double the scans, plus the constant %d of the line's own edges, and %d over %d is a factor of %.1f. A helper that scans the line once per start position, or once per pair of them, is the quadratic walk this bound exists to refuse (issue #940); %s",
						tc.name, work, length, length/2, previous, auditAnnotationScanLeeway, work, previous, float64(work)/float64(previous), tc.why)
				}

				previous = int(work)
			}
		})
	}
}

// auditAnnotationScanLeeway is the few scans a doubling of the input may add over twice the shorter line's count: a walk
// that compares every start byte of a line of n bytes makes n-1 or n comparisons, and the mark's own length decides how
// many start positions its last match loses, so the longest mark the helpers read - the three bytes of ##[ - leaves six
// comparisons of the line's edge that twice the shorter line's count alone does not hold. It is a constant of the marks,
// not of the line: a count that quadruples with the input passes it only by being linear (issue #940).
const auditAnnotationScanLeeway = 8

// auditAnnotationWorkGrowsAtMostLinearly reports whether work, the byte scans of an input twice the length of the one
// that took previous, grows at most linearly: at most twice the scans of the shorter input, plus the constant
// auditAnnotationScanLeeway of the line's own edges. It is the bound the helper tests read, and a count that grows with
// the input's square is what it refuses (issue #940).
func auditAnnotationWorkGrowsAtMostLinearly(previous, work int) bool {
	return work <= 2*previous+auditAnnotationScanLeeway
}

// TestAuditAnnotationScanBoundRefusesAQuadraticGrowth pins auditAnnotationWorkGrowsAtMostLinearly on the counts it has to
// decide, since a bound that accepts every growth is no bound: a count that doubles with the input passes it, a count
// that quadruples with it - the shape of a scan of the whole line at every byte of the line - fails it, and so does one
// that grows by any factor above two plus the constant leeway of the line's own edges (issue #940).
func TestAuditAnnotationScanBoundRefusesAQuadraticGrowth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		previous int // the scans of an input of n bytes
		work     int // the scans of the same input at 2n
		want     bool
		why      string
	}{
		{
			name:     "a count that doubles with the input",
			previous: 1024,
			work:     2048,
			want:     true,
			why:      "one scan per byte of the line is the linear pass the helpers take, and doubling the line doubles it",
		},
		{
			name:     "a count just past twice the input, within the leeway",
			previous: 1000,
			work:     2003,
			want:     true,
			why:      "the bound is twice the shorter input plus the constant the mark's own edges make, so a count a few scans over the double is the walk the helpers take and not a quadratic one",
		},
		{
			name:     "a count that doubles with the input and the line's last start byte",
			previous: 127,
			work:     255,
			want:     true,
			why:      "a walk of a line of n bytes makes n-1 comparisons, so doubling the line gives 2n-2 and not exactly twice n-1: the constant auditAnnotationScanLeeway holds the one or two comparisons of the line's edge, and a helper held to exactly twice would fail on every line",
		},
		{
			name:     "a count half again the input's double",
			previous: 127,
			work:     300,
			want:     false,
			why:      "the leeway is a constant of the marks and not of the line: a count that grows 2.4 times with a doubled input is past the linear pass, and one that grows 4 times is the quadratic walk the tests exist for",
		},
		{
			name:     "a count that quadruples with the input",
			previous: 1024,
			work:     4096,
			want:     false,
			why:      "a scan of the whole line at every byte of it is n^2/2: the input doubled and the count quadrupled, which is the quadratic walk TestAuditAnnotationMarkReaderWorkStaysLinear exists for and the helpers' rows are held to",
		},
		{
			name:     "a count that grows eightfold with the input",
			previous: 64,
			work:     512,
			want:     false,
			why:      "a walk that reads every pair of the line's bytes grows with its cube; the bound refuses every factor above two, so a looser quadratic passes it only by being wrong",
		},
		{
			name:     "a count that does not grow at all",
			previous: 3,
			work:     3,
			want:     true,
			why:      "a helper that reads only the mark's own bytes, as auditAnnotationCommandWord does, scans the same constant whatever the word's length",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := auditAnnotationWorkGrowsAtMostLinearly(tc.previous, tc.work); got != tc.want {
				t.Fatalf("auditAnnotationWorkGrowsAtMostLinearly(%d, %d) = %t, want %t: %s (issue #940)",
					tc.previous, tc.work, got, tc.want, tc.why)
			}
		})
	}
}

// auditAnnotationRefusals judges one step's lines against the rule, the control characters alone and the raw
// printings of the workflow commands it prints: every ::error, ::warning, ::notice and other ::<name> command on
// a line, and every command of the legacy ##[<name>] form, its name in either case, not only the first (issue
// #882, issue #863, issue #894, items 1 and 2).
func auditAnnotationRefusals(code []string) []auditAnnotationRefusal {
	var refusals []auditAnnotationRefusal

	rendered := auditAnnotationRenderedVariables(code)

	for i, line := range code {
		if strings.Contains(line, "[[:cntrl:]]/?}") {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "renders a name with the control characters alone: want every path expansion of the step to replace ${x//[[:cntrl:]%]/?}, so a name holding a %0A, which GitHub un-escapes in an annotation's text, breaks no line of it (issue #882, issue #863)",
			})
		}

		if strings.Contains(line, "tr '[:cntrl:]' '?'") {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "prints the upload action's entries with a tr that replaces the control characters alone: want the tr to replace tr '[:cntrl:]%' '?' too, so an entry holding a %0A breaks no line of the annotation's text (issue #882, issue #863)",
			})
		}

		echoes := auditAnnotationEchoes(line)

		if auditAnnotationUnread(line, echoes) {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "prints a workflow command (::error, ::warning, ::notice or any other ::<name>, or the legacy ##[<name>], in either case) other than as echo \"::error ...\": want every workflow command printed as echo \"::<name> ...\" (or echo \"##[<name>]...\"), the one form this rule reads, because printf, echo -e, an echo whose text starts outside its double quotes, and a mark or name that expansions, quotes, backslashes or numeric escapes assemble each print a command the rule cannot judge; the rule fails closed, so a : between two expansions, as in PATH=\"${tool}:${PATH}\" or chown \"${uid}:${gid}\", is refused too, and so is \"${uid}\"':'\"${gid}\": join the values in a printf format, where no expansion, quote or backslash borders the :, as printf -v owner '%s:%s' \"${uid}\" \"${gid}\" (issue #863, issue #894, items 1 and 2, issue #902)",
			})
		}

		if at := slices.IndexFunc(echoes, func(echo auditAnnotationEcho) bool { return !echo.quoted }); at >= 0 {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: auditAnnotationUnquotedProblem(echoes[at].handOff),
			})
		}

		if auditAnnotationHandsOnLater(line, echoes) {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    strings.TrimSpace(line),
				problem: "holds a pipe, a process substitution or an output redirection to a target the rule does not accept after the command that prints the annotation, or a process substitution or such a redirection before its echo: want no unquoted lone |, no >( or <( and no output redirection to anything but /dev/null, /dev/stdout, /dev/stderr or a descriptor after the ;, && or || that ends the annotation's command, and no >( or <( and no such redirection anywhere before the annotation's echo, because bash accepts a redirection before a command's name, as > >(tr '?' '%') echo \"::error ...\", and an exec > >(...); earlier on the line repoints the shell's stdout, and because a compound command's closer, as in { echo \"::error ...\"; } | tr '?' '%', a loop's done | ..., an if's fi > >(...) or a function called later on the line, hands the annotation to it, and a tr '?' '%' among such stages turns the rendering's ? back into the % of a name's literal %0A; the rule does not parse compound commands, so it fails closed on every such word, wherever it stands after the annotation on the same line (issue #902)",
			})
		}

		for _, echo := range echoes {
			refusals = append(refusals, auditAnnotationPrintingRefusals(echo.text, rendered, i)...)
		}
	}

	return refusals
}

// auditAnnotationHandsOnLater reports whether the line, after a quoted annotation's accepted words have ended
// at a ;, && or || (auditAnnotationQuoteEndsTheText), holds a word that may hand the annotation's text on to a
// command that rewrites it: an unquoted lone | (not ||; |& is one), a >( or <( process substitution, or an
// output redirection whose target auditAnnotationRedirectionTargets does not name and that is no descriptor
// (issue #902). A compound command - a { ...; } group, a loop's done, an if's fi, a function called later on
// the line - may hold the annotation and end after its closing quote's ;, and what follows its closer then
// receives what the annotation printed. The rule does not parse compound commands: it reads every such word
// from the accepted words' end to the next annotation's echo, or to the line's end, a comment included, and
// fails closed on it. An annotation whose own words a comment ends hands nothing on.
//
// It also reads the bytes before the first quoted annotation's echo, for the redirections alone (issue #902):
// bash accepts a redirection before a command's name, as > >(tr '?' '%') echo "::error ...", >somefile echo
// "::error ..." or { > >(...) echo "::error ..."; }, and an exec > >(...); earlier on the line repoints the
// shell's own stdout, so a >( or <( or an output redirection to a target the rule does not accept anywhere
// before the echo refuses the line, while 2>/dev/null echo "::error ..." and >&2 echo "::error ..." stay
// accepted. A lone | there is no hand-off of the annotation's output (the echo is then a later stage of the
// pipeline, its own output not piped on), so the prefix refuses none; nor does the || of cmd || { echo
// "::error ..."; exit 1; }. The bytes between two annotations are read from the first one's accepted words'
// end, above, pipes included.
func auditAnnotationHandsOnLater(line string, echoes []auditAnnotationEcho) bool {
	if len(echoes) > 0 && echoes[0].quoted {
		before := echoes[0].start - len(auditAnnotationEchoMark)
		if auditAnnotationHandsOn(line[:before], false) {
			return true
		}
	}

	for k, echo := range echoes {
		if !echo.quoted || echo.comment {
			continue
		}

		to := len(line)
		if k+1 < len(echoes) {
			to = echoes[k+1].start
		}

		if auditAnnotationHandsOn(line[echo.tail:to], true) {
			return true
		}
	}

	return false
}

// auditAnnotationHandsOn reports whether words hold, outside single and double quotes and past backslash
// escapes, a >( or <(, an output redirection auditAnnotationRedirectionTargetEnd does not accept, or, when
// pipes is set, a lone |.
func auditAnnotationHandsOn(words string, pipes bool) bool {
	var quote byte

	for i := 0; i < len(words); i++ {
		c := words[i]

		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '\\':
			i++
		case quote == '"':
			if c == '"' {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '|':
			if i+1 < len(words) && words[i+1] == '|' {
				i++

				continue
			}

			if pipes {
				return true
			}
		case (c == '>' || c == '<') && i+1 < len(words) && words[i+1] == '(':
			return true
		case c == '>':
			end, ok := auditAnnotationRedirectionTargetEnd(words[i+1:])
			if !ok {
				return true
			}

			i += end
		}
	}

	return false
}

// auditAnnotationRedirectionTargetEnd reads after, the bytes after an output redirection's >, as the rest of
// the operator (>>, >|, >&) and its target: a descriptor digit or - after the &, or a word
// auditAnnotationRedirectionTargets names, in the same word or after blanks. It returns the bytes it read and
// whether the target is one of those; any other target, an empty one or >&file among them, fails closed.
func auditAnnotationRedirectionTargetEnd(after string) (int, bool) {
	at := 0
	if at < len(after) && (after[at] == '>' || after[at] == '|') {
		at++
	}

	if at < len(after) && after[at] == '&' {
		at++
		if at < len(after) && (after[at] >= '0' && after[at] <= '9' || after[at] == '-') {
			return at + 1, true
		}

		return at, false
	}

	trimmed := strings.TrimLeft(after[at:], auditAnnotationBlanks)
	at = len(after) - len(trimmed)

	end := strings.IndexAny(trimmed, auditAnnotationBlanks+";&|<>()")
	if end < 0 {
		end = len(trimmed)
	}

	return at + end, auditAnnotationRedirectionTargets[trimmed[:end]]
}

// auditAnnotationUnquotedProblem names what is wrong with an annotation the rule cannot read as quoted, by how it
// hands its quoted text on (auditAnnotationHandOff): to a pipeline stage or a redirection target the rule does
// not accept, or, when it hands it to nothing, as a text that does not sit inside one pair of double quotes.
func auditAnnotationUnquotedProblem(handOff byte) string {
	switch handOff {
	case '|':
		return "pipes the annotation into a stage the rule does not accept: want no pipe after the annotation's closing quote, or a single pipe to tee as the pipeline's last stage whose words are only -a, --append, -i, --ignore-interrupts, --, the files \"$GITHUB_STEP_SUMMARY\", /dev/stdout, /dev/stderr or /dev/null, and output redirections to /dev/null, /dev/stdout, /dev/stderr or a descriptor, because any other stage, or a command among the tee's words, may rewrite the annotation on its way to the log, as a tr '?' '%' turns the rendering's ? back into the % of a name's literal %0A, and any other file hands it to a later reader (issue #902)"
	case '>':
		return "redirects the annotation to a target the rule does not accept: want an output redirection after the annotation's closing quote to name /dev/null, /dev/stdout, /dev/stderr or a descriptor such as >&2 or >&3, written as >, >> or a descriptor digit and >, and no &>, &>> or input redirection (<, <>, <<, <<<) there, which the rule does not read, because any other target, as a process substitution >(tr '?' '%') or a command substitution, may run a command that rewrites the annotation on its way to the log, and a file hands it to a later reader (issue #902)"
	default:
		return "prints an annotation outside double quotes: want the annotation's whole text inside one pair of double quotes, because bash pathname-expands an unquoted word after substituting it and the rendering keeps *, ? and [, so a rendering of a name holding one of them becomes a pattern and the directory entry it matches is printed as it is, newline and all, and a bare $name word-splits on the value's whitespace (issue #863, issue #894, item 1)"
	}
}

// auditAnnotationPrintingRefusals judges what one annotation's text prints, on the step's line index i: every
// ${...} and $(...) a rendering, a value that is no path or a variable the step rendered first, no backtick
// substitution and no bare expansion other than such a variable (issue #882, issue #863).
func auditAnnotationPrintingRefusals(text string, rendered map[string]int, i int) []auditAnnotationRefusal {
	var refusals []auditAnnotationRefusal

	for _, printing := range auditAnnotationPrintings(text) {
		if strings.HasPrefix(printing, "`") {
			refusals = append(refusals, auditAnnotationRefusal{
				line:    i + 1,
				text:    printing,
				problem: "prints the backtick substitution " + printing + " in its annotation: want the annotation's text to hold no backtick, because this rule cannot see what a backtick runs and a path it prints with its control characters and % as they are breaks the annotation's text: write the substitution as $(...), which the rule judges (issue #882, issue #863)",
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
				problem: "prints the bare expansion " + printing + " in its annotation: want a bare $name only for the step's own rendered variable, after the line that renders it (then $shown may stand for ${shown}), and never a positional parameter or another special name: an unquoted $name word-splits on the value's whitespace and shows this rule nothing of what the line prints, and a raw name prints a path with its control characters and % as they are (issue #882, issue #863)",
			})

			continue
		}

		refusals = append(refusals, auditAnnotationRefusal{
			line:    i + 1,
			text:    printing,
			problem: "prints the expansion " + printing + " in its annotation: want every ${...} and $(...) an annotation prints to be a rendering (exactly ${<name>//[[:cntrl:]%]/?}, or a $(...) that is one pipeline whose last stage is exactly tr '[:cntrl:]%' '?'), an arithmetic $((...)) that closes in )), a variable the step rendered first, or a value that is no path (" + auditAnnotationValueExpansionList() + "): a raw expansion prints a path the runner image or a session chose with its control characters and % as they are, so GitHub un-escapes a %0A in it into a line break, or a newline in it starts a second workflow command (issue #882, issue #863)",
		})
	}

	return refusals
}

// auditAnnotationEcho is one annotation a line prints through echo: its text (inside the quotes when quoted, or
// when a pipe or a redirection the rule does not accept follows the closing quote, otherwise the rest of the
// line after echo, an opening quote dropped), whether the whole of that text sits inside one pair of double
// quotes, how an unquoted one hands its quoted text on (auditAnnotationHandOff), the bytes [start, end) of the
// line the annotation covers, and, for a quoted one, the byte tail where the words after it that the rule
// accepts end (auditAnnotationQuoteEndsTheText) and whether a comment starts there and runs to the line's end.
type auditAnnotationEcho struct {
	text       string
	quoted     bool
	handOff    byte
	start, end int
	tail       int
	comment    bool
}

// auditAnnotationEchoes returns every annotation the line prints through echo, in order: the words after an
// echo whose first word is a workflow command, :: or ##[ and a letter (::error, ::warning, ::notice, ::group::,
// ##[error], ##[group], in either case). The runner reads the unquoted form as the same command, so a line
// that holds echo ::error ... prints an annotation too - one the rule refuses for being unquoted - and an echo
// followed by another word prints none, whatever else it holds (issue #863). A quoted annotation ends at its
// closing quote, and the line's further commands are read on from there, so a second annotation after a first
// one is judged as the one it is (issue #894, item 1), unless a comment ends the line, in which no echo runs
// (issue #902); an unquoted one runs to the line's end, which the rule refuses whole.
func auditAnnotationEchoes(line string) []auditAnnotationEcho {
	var echoes []auditAnnotationEcho

	for from := 0; ; {
		at := strings.Index(line[from:], auditAnnotationEchoMark)
		if at < 0 {
			return echoes
		}

		start := from + at + len(auditAnnotationEchoMark)
		after := line[start:]
		text := strings.TrimPrefix(after, `"`)

		word, _, _ := strings.Cut(text, " ")
		if !auditAnnotationCommandWord(word) || auditAnnotationHoldsComment(after) {
			// No annotation, or one whose $(...) a comment cuts short: the rule reads neither, so a command
			// it holds stays outside every annotation, and auditAnnotationUnread refuses the line.
			from = start

			continue
		}

		closing := auditAnnotationClosingQuote(after)
		if closing < 0 {
			return append(echoes, auditAnnotationEcho{text: text, start: start, end: len(line)})
		}

		tail, comment, ok := auditAnnotationQuoteEndsTheText(after[closing+1:])
		if !ok {
			handOff := auditAnnotationHandOff(after[closing+1:])
			if handOff != 0 {
				// A pipe or a redirection ends echo's words: what the annotation prints is its quoted text,
				// and what it is handed to, which may rewrite it, refuses the line (issue #902).
				text = after[1:closing]
			}

			return append(echoes, auditAnnotationEcho{text: text, handOff: handOff, start: start, end: len(line)})
		}

		echoes = append(echoes, auditAnnotationEcho{
			text: after[1:closing], quoted: true, start: start, end: start + closing + 1,
			tail: start + closing + 1 + tail, comment: comment,
		})
		if comment {
			// The comment ends the line: no echo in it runs.
			return echoes
		}

		from = start + closing + 1
	}
}

// auditAnnotationUnread reports whether the line prints a workflow command the rule cannot read: a :: or a ##[,
// and a letter, outside every annotation auditAnnotationEchoes read from it, as printf, echo -e or an echo whose
// text starts outside double quotes print one, on a line that is no comment (issue #863, issue #894, items 1
// and 2), a command whose mark or name bash assembles, as auditAnnotationHoldsUnreadName reads it, wherever it
// sits (issue #894, issue #902), and a mark byte spelled with a numeric escape (issue #902). A comment is cut
// only where the words a quoted annotation's closing quote, its tee or its redirections are followed by end
// (auditAnnotationQuoteEndsTheText), and the comment cut there, like a line that is a comment whole, is read
// only for the legacy ##[ mark (auditAnnotationHoldsLegacyCommand): the runner reads a :: mark only at a
// printed line's start, which a comment's words never are, but it reads ##[ anywhere in a line, and a # in an
// unquoted here-doc body is no comment, so the line the rule reads as one may print that mark (issue #902).
// After a ;, && or || the rest of the line is read whole, a comment in it included. A bash prefix strip such
// as ${built##* } holds no ##[ and a letter, so the rule leaves it alone; one that does, as ${x##[a-z]*}, and
// an IPv6 literal such as fe80::a are refused, deliberately, although bash prints no command for them: the
// check fails closed, and the way around it is ${x##[[:lower:]]*} (issue #894).
func auditAnnotationUnread(line string, echoes []auditAnnotationEcho) bool {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return auditAnnotationHoldsLegacyCommand(line)
	}

	var outside strings.Builder

	from, to := 0, len(line)
	for _, echo := range echoes {
		outside.WriteString(line[from:echo.start])
		outside.WriteString(" ")

		from = echo.end
		if echo.comment {
			to = echo.tail
		}
	}

	// A comment that ends the line after the last annotation is read for the legacy mark alone.
	outside.WriteString(line[from:to])

	out := outside.String()

	return auditAnnotationHoldsACommand(out) || auditAnnotationHoldsUnreadName(out) || auditAnnotationHoldsEscapedMarkByte(out) ||
		auditAnnotationHoldsLegacyCommand(line[to:])
}

// auditAnnotationHoldsLegacyCommand reports whether text, a comment, may print the legacy ##[ mark of a
// workflow command, as auditAnnotationUnread reads the rest of a line for both marks: a literal ##[ and a
// letter, a ##[ whose bytes or name bash assembles (auditAnnotationHoldsUnreadMark), or a # or [ spelled with
// a numeric escape (fails closed, as auditAnnotationHoldsEscapedMarkByte does for every mark byte).
func auditAnnotationHoldsLegacyCommand(text string) bool {
	return auditAnnotationHoldsMark(text, auditAnnotationLegacyCommandMark) ||
		auditAnnotationHoldsUnreadMark(text, auditAnnotationLegacyCommandMark) ||
		auditAnnotationHoldsEscapedByte(text, auditAnnotationLegacyMarkBytes)
}

// auditAnnotationNameExpanders are the bytes that, right after :: or ##[, make bash write the workflow
// command's name: an expansion, a backtick substitution, a quote that the name goes on in, or a backslash
// escape.
const auditAnnotationNameExpanders = "$`\"'\\"

// auditAnnotationHoldsUnreadName reports whether text holds a workflow command whose mark or name bash
// assembles, so that the source spells no literal mark and letter the rule can read:
//
//   - :: or ##[ and then a $, a backtick, a quote or a backslash, as in "::${level} ...", "::`level` ..." or
//     "::"error" ...": bash writes the name;
//   - a mark whose own bytes quotes or backslashes split, as ":"":error ..." or :\:error do, and then a letter:
//     bash drops the quotes and the backslash and prints the mark;
//   - a mark an expansion splits, holds or stands next to, as #${e}#[error], ##${b}error] or ${c}:error: an
//     expansion, a backtick substitution, or a $'...' or $"..." word between the mark's bytes, or right before
//     its first literal byte, may stand for any of its missing bytes, and then a letter or one of the bytes
//     above follows.
//
// The runner reads the command bash prints, so the rule, which names a command only by the letter after its
// literal mark, cannot read such a line and refuses it. It fails closed: an expansion beside a mark byte is
// read as the bytes the mark lacks, whatever it holds, so "${a}:${b}", PATH="${tool}:${PATH}" and
// chown "${uid}:${gid}" are refused although bash prints no command when a ends in no colon (issue #894, issue
// #902). Quotes around the : do not help, since they may split a mark: "${uid}"':'"${gid}" is refused too.
// The way around it is a : that no expansion, quote or backslash borders, as in a printf format:
// printf -v owner '%s:%s' "${uid}" "${gid}" and then chown "${owner}".
//
// A class of limits remains (issue #902): the rule reads marks the source spells with literal bytes, split by
// expansions, quotes or escapes, so a mark an expansion spells whole, as ${m}error with m set to ::, or one a
// command computes is not seen: a brace expansion ({::,}error, {:,}:error), printf arguments (printf '%s:error'
// :, printf '%c%c' : :), a glob (?:error), several writes that form one line (echo -n :; echo ...) or that
// rewrite one another, as a later command re-reading the file a tee wrote (| tee -a "$GITHUB_STEP_SUMMARY",
// then tr '?' '%' < "$GITHUB_STEP_SUMMARY"), and tr, rev or base64. Reading them would take a rule that refused every ${...} followed by a letter, and such a rule
// would refuse honest annotations such as ${shown}found. A mark spelled with numeric escapes, as
// $'\x3a\x3aerror' or printf '\072\072error', is auditAnnotationHoldsEscapedMarkByte's.
//
// Two limits of where an accepted annotation's text goes remain too (issue #902):
//
//   - a descriptor is accepted as a redirection's target, >&3, without following where the step pointed it: an
//     exec 3> >(tr '?' '%') earlier in the step hands the annotation to a command that rewrites it; and an
//     exec > >(tr '?' '%') or exec 1>&3 on an earlier line that points the step's stdout itself elsewhere
//     rewrites every annotation after it, a bare one, one redirected > /dev/stdout and one piped | tee
//     /dev/stdout alike (on the annotation's own line, before its echo, a >( or <( and a redirection to a
//     target the rule does not accept are refused, but exec 1>&3 there is a descriptor and stays accepted);
//   - the rule reads one line at a time: a pipe, a process substitution or a redirection on the annotation's
//     own line after the ;, && or || that ends its command, and a process substitution or a redirection
//     before its echo, is refused (auditAnnotationHandsOnLater), but one on another line is not seen: the
//     closer of a { ...; }, a $( ... ), a loop or an if that spans lines, or a later line that calls a function holding the annotation and pipes it on.
//
// The line reading fails closed on one edge: a > the line holds as a comparison, not a redirection, as in
// (( n > 0 )) or [[ a > b ]] before or after the echo on the annotation's own line, is read as a redirection
// and the line is refused. Put the test on a line of its own.
func auditAnnotationHoldsUnreadName(text string) bool {
	return slices.ContainsFunc(auditAnnotationCommandMarks, func(mark string) bool {
		return auditAnnotationHoldsUnreadMark(text, mark)
	})
}

// auditAnnotationHoldsUnreadMark reports whether text holds the workflow command mark mark, :: or ##[, whose
// bytes or name bash assembles, as auditAnnotationHoldsUnreadName reads it. It is auditAnnotationReadMark's
// answer, so the rule and the work TestAuditAnnotationMarkReaderWorkStaysLinear counts come from one walk.
func auditAnnotationHoldsUnreadMark(text, mark string) bool {
	held, _ := auditAnnotationReadMark(text, mark)

	return held
}

// auditAnnotationMarkWork is the work one read of one mark takes.
type auditAnnotationMarkWork struct {
	Calls       int // every call of the reader's markAt, the answered ones included
	Evaluations int // every run of auditAnnotationMarkAt, one per answer the reader did not have
}

// auditAnnotationReadMark reports whether text holds the mark, and the work of reading it: the reads start at
// every byte of text but an expansion's operator, and share one reader. The work is counted so that the rule's
// cost over a line of many expansions is pinned by what the reader does, not by a clock (issue #902).
func auditAnnotationReadMark(text, mark string) (held bool, work auditAnnotationMarkWork) {
	reader := newAuditAnnotationMarkReader(text, mark)

	for i := range len(text) {
		if auditAnnotationExpansionOperator(text, i) {
			continue
		}

		if reader.markAt(i, auditAnnotationMarkState{}) {
			return true, reader.work
		}
	}

	return false, reader.work
}

// auditAnnotationExpansionOperator reports whether the byte at at is the operator of a parameter expansion,
// right after ${ and a name, or the second byte of a doubled one: the # of ${x#"${y}"}, the ## of ${x##*/} or
// the : of ${x:-y}. Bash prints no operator, so a mark that starts there starts no command bash prints (issue
// #902). The words after the operator are read on from their own first byte, so a default value such as
// ${x:-::error} is still read.
func auditAnnotationExpansionOperator(text string, at int) bool {
	start := at
	if start > 0 && text[start-1] == text[at] {
		start--
	}

	for _, from := range []int{at, start} {
		name := from
		for name > 0 && auditAnnotationNameByte(text[name-1]) {
			name--
		}

		if name < from && name >= 2 && text[name-2:name] == "${" {
			return true
		}
	}

	return false
}

// auditAnnotationMarkState is how far auditAnnotationMarkAt has read a mark: the mark's bytes it matched, and
// whether one of them stood literally in the text, quotes or backslashes split them, and an expansion stood
// for some of them.
type auditAnnotationMarkState struct {
	matched              int
	literal, split, held bool
}

// auditAnnotationMarkKey is one position and state auditAnnotationMarkReader has read a mark from.
type auditAnnotationMarkKey struct {
	at    int
	state auditAnnotationMarkState
}

// auditAnnotationMarkReader reads one mark in one text, and remembers the answer for every position and state
// it read from: the answer depends on nothing else, so the reads that start at every byte of the text share
// it, and a line of many expansions, each of which may stand for any number of the mark's bytes, is read once
// per position and state instead of once per path through them (issue #902). It counts its work in work, its
// calls and the answers it evaluates, so a test pins that cost without a clock (issue #902); the counter is
// held by value and belongs to one reader, used through a pointer, so parallel tests share none and no caller
// can hand it a nil counter.
type auditAnnotationMarkReader struct {
	text, mark string
	seen       map[auditAnnotationMarkKey]bool
	work       auditAnnotationMarkWork
}

// newAuditAnnotationMarkReader returns a reader of mark in text that remembers nothing yet and has counted no
// work.
func newAuditAnnotationMarkReader(text, mark string) *auditAnnotationMarkReader {
	return &auditAnnotationMarkReader{text: text, mark: mark, seen: map[auditAnnotationMarkKey]bool{}}
}

// markAt is auditAnnotationMarkAt, remembered: every call counts in the reader's Calls, and every answer it
// did not have in its Evaluations.
func (r *auditAnnotationMarkReader) markAt(at int, state auditAnnotationMarkState) bool {
	r.work.Calls++

	key := auditAnnotationMarkKey{at: at, state: state}
	if got, ok := r.seen[key]; ok {
		return got
	}

	r.work.Evaluations++
	got := auditAnnotationMarkAt(r, at, state)
	r.seen[key] = got

	return got
}

// auditAnnotationMarkAt reports whether r's text, read from at in state, spells r's mark and then a name the
// rule cannot read, as auditAnnotationHoldsUnreadName describes: quotes and backslashes may sit between the
// mark's bytes once one is matched, and an expansion anywhere in the mark may stand for any number of its
// missing bytes, every number of which is tried. A mark no literal byte of which stands in the text is the
// limit auditAnnotationHoldsUnreadName names (issue #902).
func auditAnnotationMarkAt(r *auditAnnotationMarkReader, at int, state auditAnnotationMarkState) bool {
	text, mark := r.text, r.mark

	if state.matched == len(mark) {
		if !state.literal || at >= len(text) {
			return false
		}

		return strings.IndexByte(auditAnnotationNameExpanders, text[at]) >= 0 ||
			(state.split || state.held) && auditAnnotationLetter(text[at])
	}

	if at >= len(text) {
		return false
	}

	switch {
	case text[at] == mark[state.matched]:
		next := state
		next.matched++
		next.literal = true

		return r.markAt(at+1, next)
	case (state.matched > 0 || state.held) && strings.IndexByte(`"'\`, text[at]) >= 0:
		next := state
		next.split = true

		return r.markAt(at+1, next)
	}

	end := auditAnnotationOpaqueEnd(text, at)
	if end < 0 {
		return false
	}

	for matched := state.matched; matched <= len(mark); matched++ {
		next := state
		next.matched = matched
		next.held = true

		if r.markAt(end, next) {
			return true
		}
	}

	return false
}

// auditAnnotationOpaqueEnd returns the byte after the item that starts at at and whose value bash writes, so
// the rule cannot read it: a ${...} or $(...) expansion, a $name or a one-character special parameter, a
// $'...' or $"..." word, or a backtick substitution. It returns -1 when no such item starts there, and the
// text's length for one the text never closes.
func auditAnnotationOpaqueEnd(text string, at int) int {
	if text[at] == '`' {
		if end := strings.IndexByte(text[at+1:], '`'); end >= 0 {
			return at + end + 2
		}

		return len(text)
	}

	if text[at] != '$' || at+1 >= len(text) {
		return -1
	}

	switch c := text[at+1]; {
	case c == '{' || c == '(':
		close := byte('}')
		if c == '(' {
			close = ')'
		}

		if end := auditAnnotationExpansionClose(text, at+1, c, close); end >= 0 {
			return end + 1
		}

		return len(text)
	case c == '\'':
		for i := at + 2; i < len(text); i++ {
			switch text[i] {
			case '\\':
				i++
			case '\'':
				return i + 1
			}
		}

		return len(text)
	case c == '"':
		if end := auditAnnotationClosingQuote(text[at+1:]); end >= 0 {
			return at + 1 + end + 1
		}

		return len(text)
	case auditAnnotationNameStart(c):
		end := at + 1
		for end < len(text) && auditAnnotationNameByte(text[end]) {
			end++
		}

		return end
	case c >= '0' && c <= '9' || strings.IndexByte("?@*#-!$", c) >= 0:
		return at + 2
	default:
		return -1
	}
}

// auditAnnotationMarkBytes are the bytes the two workflow command marks, :: and ##[, are made of.
const auditAnnotationMarkBytes = ":#["

// auditAnnotationHoldsEscapedMarkByte reports whether text spells a byte of a workflow command's mark - :, #
// or [ - with a numeric escape: \x3a, \072, \0072, \u003a or \U0000003a and their twins for # and [. printf
// prints its format's escapes as the bytes they stand for, and echo -e, printf's %b and a $'...' word do too,
// so a mark spelled that way, as $'\x3a\x3aerror' or printf '\072\072error', prints a workflow command whose
// mark the source does not hold (issue #902). The rule reads the escape wherever it stands, outside every
// annotation it reads, and takes every number of digits the escape may hold: it fails closed, and refuses an
// escaped : even where no command follows, or where the quotes around it keep bash and echo from reading it.
func auditAnnotationHoldsEscapedMarkByte(text string) bool {
	return auditAnnotationHoldsEscapedByte(text, auditAnnotationMarkBytes)
}

// auditAnnotationLegacyMarkBytes are the bytes the legacy mark, ##[, is made of.
const auditAnnotationLegacyMarkBytes = "#["

// auditAnnotationHoldsEscapedByte reports whether text spells one of bytes with a numeric escape, every number
// of digits the escape may hold read as auditAnnotationHoldsEscapedMarkByte reads them.
func auditAnnotationHoldsEscapedByte(text, bytes string) bool {
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '\\' {
			continue
		}

		for _, value := range auditAnnotationEscapeValues(text[i+1:]) {
			if strings.ContainsFunc(bytes, func(mark rune) bool { return int(mark) == value }) {
				return true
			}
		}
	}

	return false
}

// auditAnnotationEscapeValues returns every value the numeric escape whose body, the bytes after its
// backslash, starts rest may stand for: \x and one or two hexadecimal digits, \u and up to four, \U and up to
// eight, or one to three octal digits, and after a 0 also the one to three octal digits that follow it, as echo
// -e reads \0NNN. A body that starts no numeric escape stands for none.
func auditAnnotationEscapeValues(rest string) []int {
	switch rest[0] {
	case 'x':
		return auditAnnotationDigitPrefixes(rest[1:], 2, 16)
	case 'u':
		return auditAnnotationDigitPrefixes(rest[1:], 4, 16)
	case 'U':
		return auditAnnotationDigitPrefixes(rest[1:], 8, 16)
	}

	values := auditAnnotationDigitPrefixes(rest, 3, 8)
	if rest[0] == '0' {
		values = append(values, auditAnnotationDigitPrefixes(rest[1:], 3, 8)...)
	}

	return values
}

// auditAnnotationDigitPrefixes returns the value of each of digits' first one to most bytes, read in base,
// for as long as each byte is a digit of that base.
func auditAnnotationDigitPrefixes(digits string, most, base int) []int {
	var values []int

	value := 0

	for n := 0; n < most && n < len(digits); n++ {
		c := digits[n]
		if c >= 'A' && c <= 'F' {
			c += 'a' - 'A'
		}

		digit := strings.IndexByte("0123456789abcdef"[:base], c)
		if digit < 0 {
			break
		}

		value = value*base + digit
		values = append(values, value)
	}

	return values
}

// auditAnnotationClosingQuote returns the byte of after, the words after echo, that closes the double quote
// after opens: the first quote that is neither escaped (\") nor inside a ${...}, $(...) or `...` substitution,
// or -1 when after opens no double quote or never closes it. The annotation is quoted only when nothing but
// whitespace, a redirection, ;, && or || follows that quote - a command that quotes its own words; a quote that
// closes before the text's end opens a word bash expands unquoted, so the line is refused (issue #863).
func auditAnnotationClosingQuote(after string) int {
	if !strings.HasPrefix(after, `"`) {
		return -1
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
				return -1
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
				return -1
			}

			i = end + 1
		case '"':
			return i
		default:
			i++
		}
	}

	// The text never closes the quote it opens.
	return -1
}

// auditAnnotationQuoteEndsTheText reports whether rest, what follows the annotation's closing quote, lets that
// quote close the annotation, and returns the byte of rest where the words it accepts end, as
// auditAnnotationTailWords returns it, and whether a comment starts there and runs to the line's end. The quote
// closes the annotation when output redirections the allow list of auditAnnotationTailWords
// names, and then the line's end, a comment (a # that starts a word), ;, && or ||, follow it: the redirections
// hand the text to a descriptor or to a file that changes none of it, and the rest ends the echo command and
// starts its own words under their own quoting (issue #863). A single pipe to tee as the pipeline's last stage
// closes it too, when the tee's words are ones the same allow list names: tee prints the annotation as echo
// printed it, to its own output and to the files it names (issue #902).
//
// Any other pipeline stage could change what reaches the log, and so could a stage after the tee, a command
// among its words or a redirection's target: | tee | tr '?' '%', | tee >(tr '?' '%'), | tee $(tr '?' '%' >&2)
// and > >(tr '?' '%') each turn the rendering's ? back into the % of a name's literal %0A. The annotation then
// stays unquoted to the line's end and the line is refused. |& is no single pipe and is refused too. The tee's
// own words are outside the annotation, where the rule reads them for marks as it reads the rest of the line.
// A comment is cut only where the accepted words end, right after the closing quote, the tee or the
// redirections: there it is read only for the legacy ##[ mark, which the runner reads anywhere in a line
// (auditAnnotationUnread). After a ;, && or || the rest of the line is read whole, a comment in it included,
// both for marks and for a stage or a redirection that hands the annotation on
// (auditAnnotationHandsOnLater). A tee to "$GITHUB_STEP_SUMMARY" is accepted for the log's sake; how the
// summary renders a name as Markdown or HTML (markup injection) is outside this rule's scope.
func auditAnnotationQuoteEndsTheText(rest string) (int, bool, bool) {
	trimmed := strings.TrimLeft(rest, auditAnnotationBlanks)

	if stage, ok := strings.CutPrefix(trimmed, "|"); ok && !strings.HasPrefix(stage, "|") && !strings.HasPrefix(stage, "&") {
		stage = strings.TrimLeft(stage, auditAnnotationBlanks)

		// The tee is its own word: "tee" and then a blank or the line's end. Any other byte after it, a \v,
		// a \f or a no-break space among them, makes another word, which is no tee (fails closed).
		tail, ok := strings.CutPrefix(stage, "tee")
		if !ok || tail != "" && strings.IndexByte(auditAnnotationBlanks, tail[0]) < 0 {
			return 0, false, false
		}

		end, comment, ok := auditAnnotationTailWords(tail, true)

		return len(rest) - len(tail) + end, comment, ok
	}

	return auditAnnotationTailWords(rest, false)
}

// auditAnnotationHandOff reports how rest, what follows a closing quote that does not close the annotation,
// hands the quoted text on: '|' when a pipe follows it, '>' when a redirection does - an output one, &> and
// &>> among them, or an input one, <, <>, << or <<<, with or without a descriptor digit before it, which
// the allow list names none of - and 0 when another word does, one bash joins to the annotation's text.
func auditAnnotationHandOff(rest string) byte {
	rest = strings.TrimLeft(rest, auditAnnotationBlanks)
	if strings.HasPrefix(rest, "|") {
		return '|'
	}

	// The operator, past the & of &> and &>>, or past a descriptor digit.
	operator := rest
	if strings.HasPrefix(operator, "&>") || operator != "" && operator[0] >= '0' && operator[0] <= '9' {
		operator = operator[1:]
	}

	if strings.HasPrefix(operator, ">") || strings.HasPrefix(operator, "<") {
		return '>'
	}

	return 0
}

// auditAnnotationBlanks are the bytes that separate the words auditAnnotationQuoteEndsTheText and
// auditAnnotationTailWords read: bash's blanks, space and tab. Any other whitespace is a byte of a word.
const auditAnnotationBlanks = " \t"

// auditAnnotationLineEnds reports whether trimmed, text with its leading blanks trimmed, ends bash's line: it is
// empty, or it starts with a # that starts a word, because blanks preceded it, so the rest is a comment and
// no further stage or command (issue #902). A # inside a word, right after the byte before it, starts none.
func auditAnnotationLineEnds(text, trimmed string) bool {
	return trimmed == "" || trimmed[0] == '#' && len(trimmed) < len(text)
}

// auditAnnotationTeeOptions are the options a tee after an annotation may take: append, and ignore SIGINT.
// Neither changes what tee writes.
var auditAnnotationTeeOptions = map[string]bool{"-a": true, "--append": true, "-i": true, "--ignore-interrupts": true}

// auditAnnotationTeeOptionsEnd is the word that ends tee's options: every word after it is a file.
const auditAnnotationTeeOptionsEnd = "--"

// auditAnnotationTeeTargets are the files a tee after an annotation may name: the step summary, which a step
// writes the annotation to on purpose, and the three devices that change none of the text. Any other file
// hands the annotation on to something else - /dev/fd/3 to a descriptor the step opened, "$BASH_ENV" or
// "$GITHUB_ENV" to the next step's shell or environment, a plain file to a later command that may re-read it -
// so the list fails closed on it.
var auditAnnotationTeeTargets = map[string]bool{
	`"$GITHUB_STEP_SUMMARY"`:   true,
	`"${GITHUB_STEP_SUMMARY}"`: true,
	"/dev/stdout":              true,
	"/dev/stderr":              true,
	"/dev/null":                true,
}

// auditAnnotationRedirectionTargets are the files an output redirection after an annotation, or after its tee,
// may name: the three devices that change none of the text. A descriptor, as >&2 or >&3, is the redirection's
// other honest target (auditAnnotationRedirection).
var auditAnnotationRedirectionTargets = map[string]bool{"/dev/stdout": true, "/dev/stderr": true, "/dev/null": true}

// auditAnnotationTeeWordEnds are the bytes that end one of the words auditAnnotationTailWords reads: blanks, and
// the first byte of ;, &&, || and every other control operator.
const auditAnnotationTeeWordEnds = " \t;&|"

// auditAnnotationTailWords reports whether words, what follows an annotation's closing quote (tee false) or the
// tee of a piped annotation (tee true), are only words an allow list names before the line ends, a comment (a #
// that starts a word, as auditAnnotationLineEnds reads it) ends it, or a ;, && or || ends the command, so
// nothing after the annotation runs a command that may rewrite it (issue #902). It returns the byte of words
// where those words end - the line's end, the # of the comment, or the ;, && or || - whether a comment starts
// there, and whether the words are such words:
//
//   - an output redirection, as auditAnnotationRedirection reads it: an optional descriptor digit, > or >>, and
//     then a descriptor (>&2, 2>&1, >&3) or a file of auditAnnotationRedirectionTargets, in the same word or the
//     next one (>/dev/null, > /dev/null);
//   - after a tee, an option of auditAnnotationTeeOptions, --append=<file>, or the -- that ends the options,
//     each before that --;
//   - after a tee, a file of auditAnnotationTeeTargets: "$GITHUB_STEP_SUMMARY" or "${GITHUB_STEP_SUMMARY}",
//     /dev/stdout, /dev/stderr or /dev/null.
//
// The list fails closed: any other word - a pipe or |&, a command, backtick or process substitution, a $'...'
// word, a backslash (a line's continuation among them), an unquoted $, a glob, a brace, a single quote, a file
// the lists do not name - may run a command that rewrites the annotation on its way to the log, or hand it to
// one, so the annotation is then not quoted and the line is refused.
func auditAnnotationTailWords(words string, tee bool) (int, bool, bool) {
	options, expectTarget := tee, false

	for at := 0; ; {
		trimmed := strings.TrimLeft(words[at:], auditAnnotationBlanks)
		blanks := len(words[at:]) - len(trimmed)

		if auditAnnotationLineEnds(words[at:], trimmed) {
			return at + blanks, trimmed != "", !expectTarget
		}

		at += blanks

		if strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "&&") || strings.HasPrefix(trimmed, "||") {
			return at, false, !expectTarget
		}

		end := auditAnnotationTeeWordEnd(trimmed)
		word := trimmed[:end]
		at += end

		switch {
		case word == "":
			// A control operator the list does not name, such as | or a lone &.
			return at, false, false
		case expectTarget:
			if !auditAnnotationRedirectionTargets[word] {
				return at, false, false
			}

			expectTarget = false
		case options && word == auditAnnotationTeeOptionsEnd:
			options = false
		case options && auditAnnotationTeeOptions[word]:
		case options && strings.HasPrefix(word, "--append="):
			if !auditAnnotationTeeTargets[strings.TrimPrefix(word, "--append=")] {
				return at, false, false
			}
		case tee && auditAnnotationTeeTargets[word]:
		default:
			target, ok := auditAnnotationRedirection(word)
			if !ok {
				return at, false, false
			}

			expectTarget = target == ""
		}
	}
}

// auditAnnotationTeeWordEnd returns the byte that ends the word words starts with: the first of
// auditAnnotationTeeWordEnds, except the & of a >& redirection, or the end of words.
func auditAnnotationTeeWordEnd(words string) int {
	for end := 0; end < len(words); end++ {
		if strings.IndexByte(auditAnnotationTeeWordEnds, words[end]) < 0 {
			continue
		}

		if words[end] != '&' || end == 0 || words[end-1] != '>' {
			return end
		}
	}

	return len(words)
}

// auditAnnotationRedirection reads word as an output redirection: an optional file descriptor digit, > or >>,
// and then a descriptor (&2, &3) or a file of auditAnnotationRedirectionTargets. It returns the file or
// descriptor, empty when the file is the next word (> /dev/null), and whether word is such a redirection.
func auditAnnotationRedirection(word string) (string, bool) {
	if word != "" && word[0] >= '0' && word[0] <= '9' {
		word = word[1:]
	}

	rest, ok := strings.CutPrefix(word, ">")
	if !ok {
		return "", false
	}

	rest = strings.TrimPrefix(rest, ">")

	if rest == "" {
		return "", true
	}

	if fd, ok := strings.CutPrefix(rest, "&"); ok {
		return rest, len(fd) == 1 && fd[0] >= '0' && fd[0] <= '9'
	}

	return rest, auditAnnotationRedirectionTargets[rest]
}

// auditAnnotationBare reports whether the item an ::error line prints is a bare expansion, $name or $1, which
// no rendering covers as written (issue #863).
func auditAnnotationBare(printing string) bool {
	return strings.HasPrefix(printing, "$") && !strings.HasPrefix(printing, "${") && !strings.HasPrefix(printing, "$(")
}

// auditAnnotationPrintings returns what an ::error line's text prints, in the order the items start, each
// whole: a ${...} or $(...) expansion, a bare $name or $1, and a backtick substitution. A nested item is part
// of the one that holds it, never an item of its own, since the outer one is what the line prints or what a
// rendering covers (issue #863).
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
// it are its own, so a quote there ends nothing of the text around it (issue #863). A
// brace or parenthesis inside those quotes, or escaped by a backslash, is the quoted text's own character and
// neither opens nor closes the expansion, so a $(printf '%s' "a)b") is read whole (issue #894, item 3). An
// unquoted # that starts a word inside a $(...) starts a bash comment that runs to the line's end, so no ) after
// it closes the substitution on this line, and the text never closes it (issue #894).
func auditAnnotationExpansionClose(text string, at int, open, close byte) int {
	end, _ := auditAnnotationExpansionScan(text, at, open, close)

	return end
}

// auditAnnotationCommentAfter are the bytes after which an unquoted # starts a bash comment: a blank, and the
// operators that end the word before them - |, (, ;, &, the ) that closes a subshell, and the redirections <
// and > (issue #894).
const auditAnnotationCommentAfter = " \t|(;&)<>"

// auditAnnotationExpansionScan returns what auditAnnotationExpansionClose returns, and whether the $(...) the
// text opens at at holds a bash comment: an unquoted # that starts a word - the body's first byte, or a # after
// one of auditAnnotationCommentAfter - at any depth of the substitution's own parentheses. A # that starts no
// word, as in ${x#pat}, $# or 16#ff, is no comment, and neither is one inside quotes (issue #894).
func auditAnnotationExpansionScan(text string, at int, open, close byte) (int, bool) {
	depth := 0

	for i := at; i < len(text); i++ {
		switch text[i] {
		case '#':
			if open == '(' && depth > 0 && strings.IndexByte(auditAnnotationCommentAfter, text[i-1]) >= 0 {
				// The comment swallows the rest of the line, every ) in it too.
				return -1, true
			}
		case '\\':
			i++
		case '\'':
			end := strings.IndexByte(text[i+1:], '\'')
			if end < 0 {
				return -1, false
			}

			i += end + 1
		case '"':
			end := auditAnnotationClosingQuote(text[i:])
			if end < 0 {
				return -1, false
			}

			i += end
		case open:
			depth++
		case close:
			depth--

			if depth == 0 {
				return i, false
			}
		}
	}

	return -1, false
}

// auditAnnotationHoldsComment reports whether text, the words after an echo, opens a $(...) that holds a bash
// comment: the comment swallows the rest of the line, so the substitution bash runs is not the one the line
// seems to close, and the rule cannot read what the annotation prints (issue #894). text runs to the line's
// end, so a comment in a later command's $(...), after the echo's own annotation has ended, also un-reads that
// earlier, well-formed annotation: the check fails closed and refuses the line.
func auditAnnotationHoldsComment(text string) bool {
	for i := 0; i+1 < len(text); i++ {
		switch {
		case text[i] == '\\':
			i++
		case text[i] == '$' && text[i+1] == '(':
			if _, comment := auditAnnotationExpansionScan(text, i+1, '(', ')'); comment {
				return true
			}
		}
	}

	return false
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
// (issue #863).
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
// (issue #863).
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
// a value that holds anything beside the rendering is no rendering (issue #863). It sees only the name= form
// of an assignment that starts a command; auditAnnotationNameOnlyRendered refuses every other way the step can
// put a value in the name, and an assignment that is no command of its own, such as a builtin's argument, is
// no rendering either.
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
// rule counts, which errs on the side of refusing the line (issue #863).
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

// auditAnnotationRendering reports whether value is exactly "${<name>//[[:cntrl:]%]/?}": a double quote, the
// rendering an annotation may print - ${, a plain identifier and the tail, nothing else - and a closing double
// quote. A name that holds an operator, as ${a-b...}, ${a+b...} or ${a?b...} do, makes the substitution print
// a's raw value, so such an assignment renders nothing (issue #894).
func auditAnnotationRendering(value string) bool {
	if len(value) < 2 || !strings.HasPrefix(value, `"`) || !strings.HasSuffix(value, `"`) {
		return false
	}

	return auditAnnotationRenderingExpansion(value[1 : len(value)-1])
}

// auditAnnotationExpansionSafe reports whether an ::error line may print the item as the step holds it: one
// of the two renderings, a value that is no path, a variable every assignment of which renders the path and
// whose rendering comes before the line, or the same variable printed bare (issue #863). A bare name passes
// here only inside a double-quoted annotation: auditAnnotationRefusals refuses an unquoted annotation on its
// own, before it judges what the line prints.
func auditAnnotationExpansionSafe(expansion string, rendered map[string]int, line int) bool {
	// ${x//[[:cntrl:]%]/?} is the rendering of a path: the control characters and % become ?. It is exactly
	// ${, a plain identifier and the tail, so no default, alternate value or quote inside it prints a raw name
	// beside the rendering (issue #894).
	if auditAnnotationRenderingExpansion(expansion) {
		return true
	}

	// $((...)) is a shell arithmetic value, a number such as the line count of /srv/audit/node.paths, only when
	// bash reads it as arithmetic: the (( closes in )) at the item's end. A $(( whose inner parenthesis closes
	// anywhere else is a command substitution running a subshell, judged as any other $(...) below (issue
	// #894).
	if auditAnnotationArithmetic(expansion) {
		return true
	}

	// $(... | tr '[:cntrl:]%' '?') is the same rendering, through tr, of a listing's entries: one pipeline
	// whose last stage is that tr (issue #894).
	if auditAnnotationTrPipeline(expansion) {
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

// auditAnnotationRenderingTail is what closes the ${...} rendering of a path.
const auditAnnotationRenderingTail = "//[[:cntrl:]%]/?}"

// auditAnnotationRenderingTr is the last stage of the $(...) rendering of a listing's entries.
const auditAnnotationRenderingTr = "tr '[:cntrl:]%' '?'"

// auditAnnotationRenderingGNUTr is that stage by GNU's path, as the audit's workflow writes it since issue
// #577 (its checker refuses the bare tr there): the same rendering.
const auditAnnotationRenderingGNUTr = "/usr/bin/gnu" + auditAnnotationRenderingTr

// auditAnnotationRenderingExpansion reports whether expansion is exactly ${<name>//[[:cntrl:]%]/?}: ${, a
// plain identifier and the tail, nothing else (issue #894).
func auditAnnotationRenderingExpansion(expansion string) bool {
	name, ok := strings.CutPrefix(expansion, "${")
	if !ok {
		return false
	}

	name, ok = strings.CutSuffix(name, auditAnnotationRenderingTail)
	if !ok || name == "" || !auditAnnotationNameStart(name[0]) {
		return false
	}

	for i := range len(name) {
		if !auditAnnotationNameByte(name[i]) {
			return false
		}
	}

	return true
}

// auditAnnotationArithmetic reports whether expansion is a $((...)) bash reads as arithmetic: the parenthesis
// after $( closes right before the item's last byte, a ), so the item closes in )). Bash reads a $(( whose
// inner parenthesis closes anywhere else, as in $((cat /x) ), as a command substitution running a subshell
// (issue #894).
func auditAnnotationArithmetic(expansion string) bool {
	if !strings.HasPrefix(expansion, "$((") || !strings.HasSuffix(expansion, "))") {
		return false
	}

	return auditAnnotationExpansionClose(expansion, 2, '(', ')') == len(expansion)-2
}

// auditAnnotationTrPipeline reports whether expansion is a $(...) whose body is one pipeline - no ;, &, &&, ||
// or newline at its top level - and whose last top-level stage is exactly tr '[:cntrl:]%' '?'. Top level is
// outside quotes, escapes, nested substitutions and subshell parentheses, so a tr that another command's
// argument spells, or a stage after a command that printed the name as it is, renders nothing the annotation
// prints (issue #894).
//
// The rule judges what the substitution prints on stdout, which is what the annotation holds: a stage that
// writes to stderr (tee /dev/stderr, >&2) or an arithmetic error bash reports there is outside it, as it is for
// any other line of the step. A one-stage $(tr '[:cntrl:]%' '?' < file) is refused on purpose: the rule wants
// the tr as the last stage of a pipeline, which keeps its surface small, and no line needs the one-stage form.
func auditAnnotationTrPipeline(expansion string) bool {
	if !strings.HasPrefix(expansion, "$(") || !strings.HasSuffix(expansion, ")") {
		return false
	}

	body := expansion[2 : len(expansion)-1]
	last := 0
	depth := 0

	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case '\'':
			end := strings.IndexByte(body[i+1:], '\'')
			if end < 0 {
				return false
			}

			i += end + 1
		case '"':
			end := auditAnnotationClosingQuote(body[i:])
			if end < 0 {
				return false
			}

			i += end
		case '`':
			end := strings.IndexByte(body[i+1:], '`')
			if end < 0 {
				return false
			}

			i += end + 1
		case '$':
			if i+1 >= len(body) || body[i+1] != '(' && body[i+1] != '{' {
				continue
			}

			open, close := byte('('), byte(')')
			if body[i+1] == '{' {
				open, close = '{', '}'
			}

			end := auditAnnotationExpansionClose(body, i+1, open, close)
			if end < 0 {
				return false
			}

			i = end
		case '(':
			depth++
		case ')':
			depth--
		case ';', '&', '\n':
			if depth == 0 {
				return false
			}
		case '|':
			if depth != 0 {
				continue
			}

			if i+1 < len(body) && body[i+1] == '|' {
				return false
			}

			last = i + 1
		}
	}

	stage := strings.TrimSpace(body[last:])

	return last > 0 && (stage == auditAnnotationRenderingTr || stage == auditAnnotationRenderingGNUTr)
}

// auditAnnotationValueExpansionList returns the value expansions the ::error lines may print, for a refusal's
// message: the values a step prints as they are, because none of them is a path (issue #863).
func auditAnnotationValueExpansionList() string {
	return strings.Join(auditAnnotationValueExpansions, ", ")
}
