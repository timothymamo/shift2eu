package architecture_test

import (
	"strings"
	"testing"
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

// auditAnnotationEchoMark is how a line of the three steps starts the annotation it prints: the runner reads
// the words after echo " as the ::error command's text, so only those words are the annotation.
const auditAnnotationEchoMark = `echo "::error`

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
// (issue #863's review round 3, audit finding A1).
func TestScheduledSecurityAuditWorkflowRendersThePercentOfEveryAnnotationPath(t *testing.T) {
	t.Parallel()

	document := string(readRepositoryFile(t, auditWorkflow))

	for _, name := range auditAnnotationSteps {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			code := auditStepCode(t, document, auditWorkflow, "      - name: "+name)
			rendered := auditAnnotationRenderedVariables(code)

			for i, line := range code {
				if strings.Contains(line, "[[:cntrl:]]/?}") {
					t.Errorf("%s's step %q renders a name on its line %d as %q, with the control characters alone: want every path expansion of the step to replace %s, so a name holding a %%0A, which GitHub un-escapes in an annotation's text, breaks no line of it (issue #882, issue #863's review round 2, findings 1 and 2)", auditWorkflow, name, i+1, strings.TrimSpace(line), "${x//[[:cntrl:]%]/?}")
				}

				if strings.Contains(line, "tr '[:cntrl:]' '?'") {
					t.Errorf("%s's step %q prints the upload action's entries on its line %d as %q, with a tr that replaces the control characters alone: want the tr to replace %s too, so an entry holding a %%0A breaks no line of the annotation's text (issue #882, issue #863's review round 2, finding 2)", auditWorkflow, name, i+1, strings.TrimSpace(line), "tr '[:cntrl:]%' '?'")
				}

				text, ok := auditAnnotationEchoText(line)
				if !ok {
					continue
				}

				for _, expansion := range auditAnnotationExpansions(text) {
					if auditAnnotationExpansionSafe(expansion, rendered) {
						continue
					}

					t.Errorf("%s's step %q prints %q in the ::error line on its line %d: want every ${...} and $(...) an ::error line prints to be a rendering (${x//[[:cntrl:]%%]/?}, or a pipeline holding tr '[:cntrl:]%%' '?'), a variable the step rendered first, or a value that is no path (%s): a raw expansion prints a path the runner image or a session chose with its control characters and %% as they are, so GitHub un-escapes a %%0A in it into a line break, or a newline in it starts a second workflow command (issue #882, issue #863's review round 3, audit finding A1)", auditWorkflow, name, expansion, i+1, auditAnnotationValueExpansionList())
				}
			}
		})
	}
}

// auditAnnotationEchoText returns the text the line prints as its ::error annotation, and whether the line
// prints one at all: the words after echo ", which are the annotation's text alone. A line that says
// echo "::error nowhere prints no annotation, whatever else it holds (issue #863's review round 3).
func auditAnnotationEchoText(line string) (string, bool) {
	at := strings.Index(line, auditAnnotationEchoMark)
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
