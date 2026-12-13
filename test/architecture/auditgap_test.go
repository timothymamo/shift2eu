package architecture_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	// auditPublishPackage is the audit's publish core, the package whose one
	// gap constant the check reads (PRD #175 milestone 2, ADR 0040).
	auditPublishPackage = "ci/auditpublish/internal/publish"

	// auditWorkflow is the audit's workflow, which carries the schedule
	// trigger from milestone 3 on.
	auditWorkflow = ".github/workflows/scheduled-security-audit.yml"

	// auditPublishProgram is the audit's publish program's package: a workflow
	// that names it runs the program, with go run or any other command.
	auditPublishProgram = "ci/auditpublish"

	// gapThresholdName is the one constant the report's gap line is stated in.
	gapThresholdName = "GapThresholdDays"

	// gapThresholdDays is the value the pinned constant must have: the longest
	// month, 31 days, plus 7 days of slack, for the monthly cron the ADR
	// records. TestAuditScheduleGapThreshold holds it to at least the workflow's
	// own longest gap plus 7 days, which this literal meets exactly.
	gapThresholdDays = 38
)

// scheduleWord matches the schedule trigger's name as a whole word inside a
// line of the on: value, so a block key, a flow mapping, a flow sequence and a
// scalar are read, and a name that merely starts with schedule is not.
var scheduleWord = regexp.MustCompile(`(^|[^A-Za-z0-9_-])schedule([^A-Za-z0-9_-]|$)`)

// otherLineBreaks are the line breaks YAML may read besides LF and CRLF: a
// bare CR, and YAML 1.1's next line (NEL, U+0085), line separator (LS,
// U+2028) and paragraph separator (PS, U+2029).
const otherLineBreaks = "\r\u0085\u2028\u2029"

// hasScheduleTrigger reports whether a workflow may hold a schedule trigger
// under its top-level on: key. It reads no YAML (the check needs one key of
// the document and the module has no YAML package) and fails closed by
// construction: it never decides what form the on: value takes, it matches
// the schedule word against every line of that value, so no form of the key
// or the value GitHub accepts can hide a schedule.
//
// A leading byte order mark is dropped and CRLF is read as LF. Any other line
// break YAML may read, a bare CR or a NEL, LS or PS anywhere in the file, is
// reported as a schedule: lines are split on LF alone, so the text after such
// a break could hide in what reads as a comment. The root key column is the indent of
// the document's first content line (no blank, no comment), read afresh after
// each document marker (--- or ... at column 0), so a root mapping indented as
// a whole is read like one at column 0. The top-level on key is a line at the
// root column that reads on, "on" or 'on', after an optional explicit-key
// `? ` and before optional blanks and a colon (the colon may be missing only
// after `? `). Its value is every line from the key's line up to the next line
// at or left of the root column, the next top-level key, or the end of the
// document; a line there that starts with `:` (an explicit key's value), `}`
// or `]`, or `- ` (a sequence item at its key's indent), and a comment, ends
// nothing. On the key's line the value after the
// colon is matched, its comment removed; below it every line that is no
// comment is matched, whatever the value starts with: a block mapping, an
// anchor or a tag, a scalar, or a flow mapping or sequence on the key's line
// or the next. Lines under jobs: are never read, since jobs: is the next
// top-level key, so a run: script naming schedule is no trigger, and neither
// is a comment that names it.
//
// A flow mapping or sequence (the value, after its anchor or tag, starts with
// `{` or `[`) is read stricter still: the key's whole line is matched, its
// comment included, and so is every line of the value, comments included.
// Its bracket depth is counted only to tell a malformed value: a quote opens
// a quoted scalar only where a scalar starts (the value's start, or after a
// `{`, a `[`, a `,` or a `:` and blanks), so an apostrophe inside a plain
// scalar such as what's is text, and a # after a blank outside a quoted scalar
// starts a comment. A flow value never closed before the next top-level key or
// the end of the document, or closed with a further non-comment line before
// it, is reported as a schedule, since nothing can tell what triggers such a
// document holds and no unbalanced bracket may make the gap check pass.
//
// The schedule word is matched against the text, never a decoded key, so every
// form whose text need not spell the key fails closed, reported as a schedule:
// a line of the on: value, the key's own line included and comments too, that
// holds a backslash (a double-quoted escape such as \x73 for s), an alias
// (*name where a node starts) or a merge key (<<); a root-column line whose key
// this reader cannot tell from on (see rootKeyUnread: an explicit ? key on a
// later line or as a block scalar, an anchored, tagged or aliased key, a merge
// key, a root flow mapping or sequence such as a JSON document, a
// double-quoted key with an escape); a node on a document marker's own line; a
// document with content but no recognised top-level on key; and a file with no
// recognised on key at all.
func hasScheduleTrigger(workflow []byte) bool {
	// The byte order mark U+FEFF, in UTF-8.
	text := strings.TrimPrefix(string(workflow), "\xef\xbb\xbf")

	// Lines are split on LF alone, so CRLF is read as LF, and any other line
	// break YAML may read (a bare CR, NEL, LS or PS) fails closed.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if strings.ContainsAny(text, otherLineBreaks) {
		return true
	}

	// rootColumn is the indent of the document's top-level keys, -1 until
	// its first content line.
	rootColumn := -1

	// inOn is set while the lines of the top-level on: key's value are read;
	// valueStarted once the value's first content is read, so that a flow
	// value is told apart from a block one.
	inOn, valueStarted := false, false

	// flow is the on: key's flow value while its lines are read, nil
	// otherwise: its bracket depth, quote state and whether it closed.
	var flow *flowValue

	// docContent is set once the current document holds a line that is no
	// comment, docOn once a top-level on key of it is recognised, anyOn once
	// one of any document is: a document with content but no recognised on
	// key, and a file with none at all, are read as holding a schedule.
	docContent, docOn, anyOn := false, false, false

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		comment := strings.HasPrefix(trimmed, "#")

		if indent == 0 && isDocumentMarker(trimmed) {
			// The document ends, and the on: value with it.
			if flow != nil && !flow.closed {
				return true
			}

			if docContent && !docOn {
				return true
			}

			// A node on the marker's own line, such as a root flow mapping,
			// is a root this reader does not read: fail closed.
			if rest := strings.TrimSpace(trimmed[3:]); rest != "" && !strings.HasPrefix(rest, "#") {
				return true
			}

			rootColumn, inOn, valueStarted, flow = -1, false, false, nil
			docContent, docOn = false, false

			continue
		}

		if rootColumn < 0 {
			if comment {
				continue
			}

			rootColumn = indent
		}

		if !comment {
			docContent = true
		}

		if inOn && endsTheOnValue(trimmed, indent, rootColumn) {
			// The next top-level key: an unclosed flow value is malformed.
			if flow != nil && !flow.closed {
				return true
			}

			inOn, flow = false, nil
		}

		if inOn {
			if flow != nil {
				if scheduleWord.MatchString(trimmed) || hidesAKey(trimmed) {
					return true
				}

				switch {
				case flow.closed && !comment:
					// A line after the closed value that is no top-level
					// key: malformed.
					return true
				case flow.closed || (comment && !flow.inQuote()):
				default:
					flow.closed = flow.add(line)
				}

				continue
			}

			if comment {
				continue
			}

			if scheduleWord.MatchString(trimmed) || hidesAKey(trimmed) {
				return true
			}

			if !valueStarted {
				// The value's first content below the key: an explicit
				// key's `:`, an anchor and a tag are no part of it.
				rest := stripProperties(inlineValue(strings.TrimPrefix(trimmed, ":")))
				if rest == "" {
					continue
				}

				valueStarted = true

				if startsAFlowValue(rest) {
					flow = &flowValue{}
					flow.closed = flow.add(rest)
				}
			}

			continue
		}

		if comment || indent != rootColumn {
			continue
		}

		if rootKeyUnread(trimmed) {
			return true
		}

		value, ok := topLevelOn(trimmed)
		if !ok {
			continue
		}

		inOn, valueStarted = true, false
		docOn, anyOn = true, true

		// The whole on: line is read for an escape, an alias or a merge key,
		// its comment included: fail closed.
		if hidesAKey(line) {
			return true
		}

		value = stripProperties(value)

		switch {
		case value == "":
		case startsAFlowValue(value):
			// The whole on: line is matched, its comment included: fail
			// closed.
			if scheduleWord.MatchString(line) {
				return true
			}

			valueStarted = true
			flow = &flowValue{}
			flow.closed = flow.add(value)
		default:
			if scheduleWord.MatchString(value) {
				return true
			}

			valueStarted = true
		}
	}

	// The file ended inside the on: key's flow value, or with a document no
	// recognised on key opens, or with none at all: fail closed.
	return (flow != nil && !flow.closed) || (docContent && !docOn) || !anyOn
}

// aliasNode matches an alias (*name) where a node starts: at the line's start
// or after a blank, a flow indicator, an explicit key's ? or a colon. A * inside
// a plain or quoted scalar, as in a branch glob such as v*.* or ci/**, follows
// another byte and is no alias.
var aliasNode = regexp.MustCompile(`(^|[ \t\[{,?:])\*`)

// hidesAKey reports whether a line of the on: value may spell a key, or bring
// one in, that the schedule word cannot be matched against: a backslash (a
// double-quoted scalar's escape, such as \x73 for s), an alias, or a merge key
// (<<). The line is read whole, its comment included, so a comment that holds
// one fails closed too.
func hidesAKey(line string) bool {
	return strings.Contains(line, `\`) || strings.Contains(line, "<<") || aliasNode.MatchString(line)
}

// rootKeyUnread reports whether a trimmed line at the root column opens a key
// this reader cannot tell from on: an explicit key ? with the key on a later
// line or as a block scalar (| or >), a key with an anchor, a tag or an alias
// before it, a merge key (<<), a flow mapping or sequence as the root or the key
// (the document is then one flow node, as a JSON document is), and a
// double-quoted key that holds an escape.
func rootKeyUnread(trimmed string) bool {
	key := inlineValue(trimmed)

	if strings.HasPrefix(key, "?") {
		key = strings.TrimSpace(key[1:])

		if key == "" || strings.HasPrefix(key, "|") || strings.HasPrefix(key, ">") {
			return true
		}
	}

	for _, prefix := range []string{"&", "!", "*", "<<", "{", "["} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}

	return strings.HasPrefix(key, `"`) && strings.Contains(key, `\`)
}

// isDocumentMarker reports whether a trimmed line at column 0 starts or ends
// a YAML document: ---, or ..., alone or before a blank.
func isDocumentMarker(trimmed string) bool {
	for _, marker := range []string{"---", "..."} {
		if trimmed == marker || strings.HasPrefix(trimmed, marker+" ") || strings.HasPrefix(trimmed, marker+"\t") {
			return true
		}
	}

	return false
}

// endsTheOnValue reports whether a line ends the top-level on: key's value:
// a line at or left of the root column that is no comment and does not start
// with `:` (an explicit key's value), `}` or `]` (a flow value's close), or a
// `-` alone or before a blank (an item of a block sequence YAML lets sit at
// its key's own indent, as in on: and a - schedule line below it).
func endsTheOnValue(trimmed string, indent, rootColumn int) bool {
	if indent > rootColumn || strings.HasPrefix(trimmed, "#") {
		return false
	}

	if trimmed == "-" || strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "-\t") {
		return false
	}

	return !strings.HasPrefix(trimmed, ":") && !strings.HasPrefix(trimmed, "}") && !strings.HasPrefix(trimmed, "]")
}

// startsAFlowValue reports whether a value, its anchor and tag removed, is a
// flow mapping or sequence.
func startsAFlowValue(value string) bool {
	return strings.HasPrefix(value, "{") || strings.HasPrefix(value, "[")
}

// stripProperties returns a value with the anchors (&name) and tags (!tag,
// !!map) before it removed: each runs up to the next blank, and a value that
// is properties only is empty.
func stripProperties(value string) string {
	value = strings.TrimSpace(value)

	for strings.HasPrefix(value, "&") || strings.HasPrefix(value, "!") {
		i := strings.IndexAny(value, " \t")
		if i < 0 {
			return ""
		}

		value = strings.TrimSpace(value[i:])
	}

	return value
}

// flowValue is a top-level on: key's flow mapping or sequence read line by
// line: the depth of the brackets it holds open, the quoted scalar it is
// inside and whether it closed. A bracket inside a quoted scalar or a comment
// counts for nothing.
type flowValue struct {
	depth int
	// quote is the quote character of the scalar the text read so far ends
	// inside, 0 when it ends outside one.
	quote byte
	// last is the last byte read outside a quoted scalar that is no blank, 0
	// before the first: a quote opens a scalar only after a byte that starts
	// one.
	last byte
	// closed is set once every bracket the value opened is closed.
	closed bool
}

// inQuote reports whether the text read so far ends inside a quoted scalar.
func (f *flowValue) inQuote() bool { return f.quote != 0 }

// add reads one more line of the value and reports whether the value is
// closed: every bracket it opened is closed, outside a quoted scalar. A quote
// opens a quoted scalar only where a scalar starts, after nothing yet or after
// a `{`, a `[`, a `,` or a `:` and blanks; elsewhere, as in what's, it is a
// byte of a plain scalar. A # that starts the line or follows a blank outside a
// quoted scalar starts a comment, which ends the line.
func (f *flowValue) add(line string) bool {
	for i := 0; i < len(line); i++ {
		c := line[i]

		switch {
		case f.quote == '"' && c == '\\':
			i++

			continue
		case f.quote == '\'' && c == '\'' && i+1 < len(line) && line[i+1] == '\'':
			// '' is an escaped quote inside a single-quoted scalar.
			i++

			continue
		case f.quote != 0:
			if c == f.quote {
				f.quote = 0
				f.last = c
			}

			continue
		case c == ' ' || c == '\t':
			continue
		case (c == '"' || c == '\'') && startsAScalar(f.last):
			f.quote = c

			continue
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return f.depth == 0
		case c == '{' || c == '[':
			f.depth++
		case c == '}' || c == ']':
			f.depth--
		}

		f.last = c

		if f.depth == 0 {
			return true
		}
	}

	return f.depth == 0 && f.quote == 0
}

// startsAScalar reports whether a scalar may start after the byte last, the
// last one read outside a quoted scalar that is no blank: at the start of the
// value, or after a flow indicator or a key's colon.
func startsAScalar(last byte) bool {
	switch last {
	case 0, '{', '[', ',', ':':
		return true
	}

	return false
}

// onKey matches a trimmed line that opens the top-level on key, its trailing
// comment removed: an optional explicit-key `? `, the key bare or quoted,
// optional blanks, and a colon with the value after it. The colon may be
// missing only after `? `, whose value follows on a `:` line.
var onKey = regexp.MustCompile(`^(\?[ \t]+)?(?:on|"on"|'on')[ \t]*(:(.*))?$`)

// topLevelOn returns the value after a trimmed line's on key, its trailing
// comment removed and its blanks trimmed, and whether the line opens one.
func topLevelOn(trimmed string) (string, bool) {
	m := onKey.FindStringSubmatch(inlineValue(trimmed))
	if m == nil || (m[1] == "" && m[2] == "") {
		return "", false
	}

	return strings.TrimSpace(m[3]), true
}

// inlineValue returns an inline YAML value with its trailing comment removed
// and its spaces trimmed: a comment starts at a # that follows a space, so a
// bare on: is the empty value.
func inlineValue(value string) string {
	if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}

	return strings.TrimSpace(value)
}

// gapDeclaration is one declaration of the constant the check reads.
type gapDeclaration struct {
	file string
	line int
	// kind is the declaration's keyword, const or var.
	kind string
	// literal is the integer literal the declaration assigns, empty when the
	// value is no integer literal.
	literal string
}

// TestGapThresholdIsPinnedOnce reads the audit's publish core and fails unless
// GapThresholdDays is declared exactly once, as an integer literal, and equals
// the threshold the ADR records (PRD #175 milestone 2, ADR 0040). The report's
// gap line and the staleness check of the release-tag and dispatch skills are
// stated in that one number, so a second declaration, a computed value or
// another value would let the two drift apart unseen.
func TestGapThresholdIsPinnedOnce(t *testing.T) {
	t.Parallel()

	declarations, files := gapDeclarations(t)

	if files == 0 {
		t.Fatalf("no Go file of %s was read, so this check would hold nothing; add the package and the constant with it", auditPublishPackage)
	}

	if len(declarations) != 1 {
		t.Fatalf("%s is declared %d times in %s, want exactly once, as an integer literal %d:\n%s",
			gapThresholdName, len(declarations), auditPublishPackage, gapThresholdDays, formatDeclarations(declarations))
	}

	declaration := declarations[0]

	if declaration.kind != "const" {
		t.Errorf("%s:%d: %s is declared with %s, want const: the threshold is one pinned constant",
			declaration.file, declaration.line, gapThresholdName, declaration.kind)
	}

	if declaration.literal != strconv.Itoa(gapThresholdDays) {
		t.Errorf("%s:%d: %s is declared as %q, want the integer literal %d: a computed value or another number would drift from the skills' staleness check and the ADR",
			declaration.file, declaration.line, gapThresholdName, declaration.literal, gapThresholdDays)
	}
}

// TestAuditScheduleGapThreshold holds the audit's schedule trigger, the one
// pinned constant and the two skills' staleness checks to each other (PRD #175
// milestone 3, ADR 0040, "The cadence and the values derived from it"): the
// workflow's cron is one this check can read, GapThresholdDays is at least the
// longest gap between two consecutive dates that cron names plus 7 days of
// slack, and both the release-tag and the dispatch skill's staleness check
// state that same number. A cron the parser cannot read, a constant too small
// for it, or a skill that states another number or none, fails make check.
func TestAuditScheduleGapThreshold(t *testing.T) {
	t.Parallel()

	root := repositoryRoot(t)

	workflow, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(auditWorkflow)))
	if err != nil {
		t.Fatalf("read %s: %v; the audit's schedule trigger is what the gap threshold is derived from", auditWorkflow, err)
	}

	crons, err := scheduleCrons(workflow)

	longest := 0

	if err != nil {
		t.Errorf("%s's schedule trigger holds no cron this check can read (%v): the gap threshold is derived from the cron the ADR records (PRD #175 milestone 3, ADR 0040)", auditWorkflow, err)
	} else {
		for _, expr := range crons {
			gap, err := cronGapDays(expr)
			if err != nil {
				t.Fatalf("%s's cron %q is no form this check supports (%v): the parser reads M H D * * with D a single day of the month from 1 to 28, and M H * * W with W a single day number from 0 to 6, and nothing else (PRD #175 milestone 3)", auditWorkflow, expr, err)
			}

			longest = max(longest, gap)
		}
	}

	threshold := gapThreshold(t)

	if err == nil {
		if want := longest + 7; threshold < want {
			t.Errorf("%s is %d, want at least %d: the cron %q names a gap of %d days, and the threshold is that gap plus 7 days of slack for a late or delayed run (PRD #175 milestone 3, ADR 0040)",
				gapThresholdName, threshold, want, strings.Join(crons, ", "), longest)
		}
	}

	paths := []string{
		filepath.Join(root, ".claude", "skills", "release-tag", "PROJECT.md"),
		filepath.Join(root, ".claude", "skills", "dispatch", "PROJECT.md"),
	}

	if err := checkSkillStaleness(paths, threshold); err != nil {
		t.Error(err)
	}
}

// gapThreshold returns GapThresholdDays as the publish core declares it, failing
// unless it is declared once, as an integer literal: the value every other
// check of the schedule is stated in (PRD #175 milestone 3, ADR 0040).
func gapThreshold(t *testing.T) int {
	t.Helper()

	declarations, files := gapDeclarations(t)
	if files == 0 || len(declarations) != 1 {
		t.Fatalf("%s is declared %d times in %s, want exactly once as an integer literal:\n%s",
			gapThresholdName, len(declarations), auditPublishPackage, formatDeclarations(declarations))
	}

	value, err := strconv.Atoi(declarations[0].literal)
	if err != nil {
		t.Fatalf("%s is declared as %q, want an integer literal: the threshold is one pinned constant", gapThresholdName, declarations[0].literal)
	}

	return value
}

// TestCheckOnlyTheAuditWorkflowPublishes pins the wiring of the audit's other
// workflow check: no workflow but the audit's own names the audit's publish
// program, whether or not a schedule sits behind it, since a report published by
// a workflow the check never reads skips the gap check (ADR 0040). The named
// workflow's absence is no reason to stop before the others.
func TestCheckOnlyTheAuditWorkflowPublishes(t *testing.T) {
	t.Parallel()

	const (
		// publishing is a workflow that runs the audit's publish program, the
		// shape the audit's own workflow has from milestone 3 on.
		publishing = "jobs:\n  publish:\n    runs-on: ubuntu-latest\n    steps:\n      - run: go run ./ci/auditpublish\n"

		// unrelated runs no part of the audit.
		unrelated = "on:\n  push:\n    branches: [main]\njobs:\n  build:\n    steps:\n      - run: make check\n"
	)

	scheduledPublishing := "on:\n  schedule:\n    - cron: '17 4 3 * *'\n" + publishing

	tests := []struct {
		name string
		// workflows are the directory's files, keyed by their slash-separated
		// names.
		workflows map[string]string
		// wantErrContains is the name of the workflow the error must name,
		// empty when no error is wanted.
		wantErrContains string
	}{
		{
			name:            "another workflow runs the publish program on a schedule",
			workflows:       map[string]string{"other.yml": scheduledPublishing},
			wantErrContains: "other.yml",
		},
		{
			// Any workflow but the audit's own that names the publish program is
			// a failure, whether or not a schedule sits behind it.
			name:            "another workflow runs the publish program with no schedule",
			workflows:       map[string]string{"other.yml": "on:\n  workflow_dispatch:\n" + publishing},
			wantErrContains: "other.yml",
		},
		{
			name:      "the audit's workflow alone, with the publish program",
			workflows: map[string]string{filepath.Base(auditWorkflow): scheduledPublishing},
		},
		{
			name:      "no workflows at all",
			workflows: map[string]string{},
		},
		{
			name:      "an unrelated workflow alone",
			workflows: map[string]string{"ci.yml": unrelated},
		},
		{
			name: "the audit's workflow with an unrelated workflow",
			workflows: map[string]string{
				filepath.Base(auditWorkflow): scheduledPublishing,
				"ci.yml":                     unrelated,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := checkOnlyTheAuditWorkflowPublishes(t, writeWorkflows(t, tc.workflows))

			switch {
			case tc.wantErrContains == "":
				if err != nil {
					t.Fatalf("checkOnlyTheAuditWorkflowPublishes() = %v, want no error", err)
				}
			case err == nil:
				t.Fatalf("checkOnlyTheAuditWorkflowPublishes() = nil, want an error naming %s", tc.wantErrContains)
			case !strings.Contains(err.Error(), tc.wantErrContains):
				t.Errorf("checkOnlyTheAuditWorkflowPublishes() = %v, want an error naming the offending workflow %s", err, tc.wantErrContains)
			}
		})
	}
}

// checkOnlyTheAuditWorkflowPublishes returns every workflow in dir but the
// audit's own that names the audit's publish program, joined, nil when there is
// none: the audit's report is published by its own workflow alone, and one that
// ran the same program would publish a report the gap check never sees (ADR
// 0040). A missing audit workflow is no reason to stop: the other workflows are
// read all the same.
func checkOnlyTheAuditWorkflowPublishes(t *testing.T, dir string) error {
	t.Helper()

	var breaches []error

	for _, name := range workflowsRunningThePublishProgram(t, dir) {
		breaches = append(breaches, fmt.Errorf("%s runs the audit's publish program (it names %s), want %s alone to run it: a report published by another workflow skips the gap check",
			name, auditPublishProgram, filepath.Base(auditWorkflow)))
	}

	return errors.Join(breaches...)
}

// auditCronItem matches one item of the schedule trigger's block sequence: a
// - cron: mapping, its value a quoted or a plain scalar.
var auditCronItem = regexp.MustCompile(`^- cron:[ \t]+(.+)$`)

// scheduleCrons returns the cron expressions of a workflow's schedule trigger.
// It reads the plain block form alone, the one the audit workflow writes: a
// top-level on: key whose block holds a schedule: key, whose block holds one
// - cron: item per line and nothing else. Everything else is an error - no
// schedule trigger at all, a schedule trigger with no cron, a flow mapping, a
// scalar schedule, a cron item in another shape - so that the gap check never
// passes over a schedule it cannot read.
func scheduleCrons(workflow []byte) ([]string, error) {
	text := strings.TrimPrefix(string(workflow), "\xef\xbb\xbf")
	text = strings.ReplaceAll(text, "\r\n", "\n")

	if strings.ContainsAny(text, otherLineBreaks) {
		return nil, errors.New("the workflow holds a line break YAML reads and this reader does not")
	}

	if !hasScheduleTrigger([]byte(text)) {
		return nil, errors.New("the workflow has no schedule trigger")
	}

	lines := strings.Split(text, "\n")

	root, on := -1, -1

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if root < 0 {
			root = lineIndent(line)
		}

		if lineIndent(line) == root && trimmed == "on:" {
			on = i

			break
		}
	}

	if on < 0 {
		return nil, errors.New("the workflow's on: key is no plain block mapping this reader reads")
	}

	schedule := -1

	for i := on + 1; i < blockEnd(lines, on, root); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if trimmed == "schedule:" {
			schedule = i

			break
		}
	}

	if schedule < 0 {
		return nil, errors.New("the workflow's on: block holds no schedule: key this reader reads")
	}

	var crons []string

	for i := schedule + 1; i < blockEnd(lines, schedule, lineIndent(lines[schedule])); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		item := auditCronItem.FindStringSubmatch(trimmed)
		if item == nil {
			return nil, fmt.Errorf("the schedule block holds %q, want one - cron: item per line and nothing else", trimmed)
		}

		expr, err := cronScalar(strings.TrimSpace(item[1]))
		if err != nil {
			return nil, err
		}

		crons = append(crons, expr)
	}

	if len(crons) == 0 {
		return nil, errors.New("the schedule trigger holds no cron")
	}

	return crons, nil
}

// blockEnd returns the index of the first line after start that is no comment
// or blank and sits at or left of indent, which is the end of the block the
// line at start opens; len(lines) when no line does.
func blockEnd(lines []string, start, indent int) int {
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if lineIndent(lines[i]) <= indent {
			return i
		}
	}

	return len(lines)
}

// lineIndent returns the indent of a line: its leading spaces.
func lineIndent(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

// cronScalar returns a cron item's value: a single- or double-quoted scalar's
// content, or a plain scalar that holds no quote and no comment.
func cronScalar(value string) (string, error) {
	switch {
	case strings.HasPrefix(value, "'"):
		if len(value) < 2 || !strings.HasSuffix(value, "'") || strings.Contains(value[1:len(value)-1], "'") {
			return "", fmt.Errorf("the cron %q is no single-quoted scalar this reader reads", value)
		}

		return value[1 : len(value)-1], nil
	case strings.HasPrefix(value, `"`):
		if len(value) < 2 || !strings.HasSuffix(value, `"`) || strings.ContainsAny(value[1:len(value)-1], `"\\`) {
			return "", fmt.Errorf("the cron %q is no double-quoted scalar this reader reads", value)
		}

		return value[1 : len(value)-1], nil
	case strings.ContainsAny(value, "'\"#"):
		return "", fmt.Errorf("the cron %q is no plain scalar this reader reads", value)
	default:
		return value, nil
	}
}

// cronGapDays returns the longest gap, in days, between two consecutive dates the
// cron names: 31 for a day of the month, since no month is longer, and 7 for a
// day of the week. Only the two forms of PRD #175 milestone 3 are read - M H D * *
// with D a single day of the month from 1 to 28, and M H * * W with W a single
// day number from 0 to 6 - and every other form or value is an error: a range, a
// list, a step, a month field other than *, a day of the month past 28, a day of
// the week past 6, or a name.
func cronGapDays(expr string) (int, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 || strings.Join(fields, " ") != expr {
		return 0, fmt.Errorf("%q is not a five-field cron", expr)
	}

	if !cronNumber(fields[0], 0, 59) {
		return 0, fmt.Errorf("%q's minute is no plain number from 0 to 59", expr)
	}

	if !cronNumber(fields[1], 0, 23) {
		return 0, fmt.Errorf("%q's hour is no plain number from 0 to 23", expr)
	}

	if fields[3] != "*" {
		return 0, fmt.Errorf("%q's month field is %q, want *, the only month field this check reads", expr, fields[3])
	}

	switch {
	case fields[2] != "*" && fields[4] != "*":
		return 0, fmt.Errorf("%q sets the day of the month and the day of the week both, want exactly one", expr)
	case fields[2] != "*":
		if !cronNumber(fields[2], 1, 28) {
			return 0, fmt.Errorf("%q's day of the month is no plain number from 1 to 28, the day every month has", expr)
		}

		return 31, nil
	case fields[4] != "*":
		if !cronNumber(fields[4], 0, 6) {
			return 0, fmt.Errorf("%q's day of the week is no plain number from 0 to 6", expr)
		}

		return 7, nil
	default:
		return 0, fmt.Errorf("%q names no day of the month and no day of the week", expr)
	}
}

// cronNumber reports whether field is a plain decimal number in lo..hi: a
// range, a list, a step or a name is no number.
func cronNumber(field string, lo, hi int) bool {
	for _, c := range field {
		if c < '0' || c > '9' {
			return false
		}
	}

	n, err := strconv.Atoi(field)

	return err == nil && n >= lo && n <= hi
}

// stalenessDays matches the number of days a staleness line states.
var stalenessDays = regexp.MustCompile(`more than ([0-9]+) days`)

// checkSkillStaleness reports an error unless each of paths states the audit
// schedule's staleness check with threshold days: a line that holds "staleness"
// holds "more than <threshold> days", and every "more than <n> days" on a line
// that holds "staleness" states that same number. A skill that states another
// number, or none, drifts from the publish core's one constant unseen (PRD #175
// milestone 3, ADR 0040).
func checkSkillStaleness(paths []string, threshold int) error {
	var breaches []error

	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			breaches = append(breaches, fmt.Errorf("read %s: %w", path, err))

			continue
		}

		stated := false

		for i, line := range strings.Split(string(data), "\n") {
			if !strings.Contains(strings.ToLower(line), "staleness") {
				continue
			}

			for _, m := range stalenessDays.FindAllStringSubmatch(line, -1) {
				if m[1] != strconv.Itoa(threshold) {
					breaches = append(breaches, fmt.Errorf(`%s:%d states "more than %s days", want %d: the staleness check is stated in %s, the publish core's one constant`,
						path, i+1, m[1], threshold, gapThresholdName))

					continue
				}

				stated = true
			}
		}

		if !stated {
			breaches = append(breaches, fmt.Errorf(`%s holds no staleness line stating "more than %d days": the release-tag and dispatch skills' staleness check names runbook step 9 and fails when the audit's schedule is stale (PRD #175 milestone 3, ADR 0040)`,
				path, threshold))
		}
	}

	return errors.Join(breaches...)
}

// TestScheduleCrons pins the reader of the audit workflow's schedule trigger:
// the plain block form and its comments and quotes are read, and every form or
// item it cannot read is an error rather than a schedule that passes unseen.
func TestScheduleCrons(t *testing.T) {
	t.Parallel()

	const (
		head = "name: Scheduled security audit\non:\n"
		tail = "jobs: {}\n"
	)

	tests := []struct {
		name     string
		workflow string
		want     []string
		// wantErr is a part of the error the case must draw, empty when the
		// crons are read.
		wantErr string
	}{
		{
			name:     "the monthly cron",
			workflow: head + "  workflow_dispatch:\n  schedule:\n    - cron: '17 4 3 * *'\n" + tail,
			want:     []string{"17 4 3 * *"},
		},
		{
			name:     "a weekly cron",
			workflow: head + "  schedule:\n    - cron: '0 3 * * 1'\n  workflow_dispatch:\n" + tail,
			want:     []string{"0 3 * * 1"},
		},
		{
			name:     "two crons, double-quoted, with comments about them",
			workflow: head + "  # The schedule.\n  schedule:\n    # The first.\n    - cron: \"17 4 3 * *\"\n    # The second.\n    - cron: '0 3 * * 1'\n" + tail,
			want:     []string{"17 4 3 * *", "0 3 * * 1"},
		},
		{
			name:     "an unquoted cron",
			workflow: head + "  schedule:\n    - cron: 17 4 3 * *\n" + tail,
			want:     []string{"17 4 3 * *"},
		},
		{
			name:     "no schedule trigger",
			workflow: head + "  workflow_dispatch:\n" + tail,
			wantErr:  "no schedule trigger",
		},
		{
			name:     "a schedule trigger with no cron",
			workflow: head + "  schedule:\n    # The cron comes later.\n" + tail,
			wantErr:  "no cron",
		},
		{
			name:     "a cron without the dash",
			workflow: head + "  schedule:\n    cron: '17 4 3 * *'\n" + tail,
			wantErr:  "cron",
		},
		{
			name:     "a second key beside the cron",
			workflow: head + "  schedule:\n    - cron: '17 4 3 * *'\n      timezone: UTC\n" + tail,
			wantErr:  "cron",
		},
		{
			name:     "a flow schedule",
			workflow: head + "  workflow_dispatch:\n  schedule: [{cron: '17 4 3 * *'}]\n" + tail,
			wantErr:  "schedule",
		},
		{
			name:     "a cron under jobs",
			workflow: head + "  workflow_dispatch:\njobs:\n  audit:\n    steps:\n      - run: echo \"- cron: '17 4 3 * *'\"\n",
			wantErr:  "no schedule trigger",
		},
		{
			// A file with no on: key at all is one the matcher above reads as
			// holding a schedule, so this reader refuses it rather than pass it.
			name:     "an empty workflow",
			workflow: "",
			wantErr:  "on:",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := scheduleCrons([]byte(tc.workflow))

			switch {
			case tc.wantErr != "":
				if err == nil {
					t.Fatalf("scheduleCrons() = %v, want an error naming %q", got, tc.wantErr)
				}

				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("scheduleCrons() = %v, want an error naming %q", err, tc.wantErr)
				}
			case err != nil:
				t.Fatalf("scheduleCrons() = %v, want the crons %v", err, tc.want)
			default:
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("scheduleCrons() mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

// TestCronGapDays pins the gap a cron names: the two forms the PRD supports and
// their gap, and an error for every other form or value.
func TestCronGapDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		expr    string
		want    int
		wantErr bool
	}{
		{name: "the monthly cron", expr: "17 4 3 * *", want: 31},
		{name: "the last day of the month the PRD supports", expr: "59 23 28 * *", want: 31},
		{name: "the first day of the month", expr: "0 0 1 * *", want: 31},
		{name: "a weekly cron", expr: "0 3 * * 1", want: 7},
		{name: "Sunday", expr: "0 3 * * 0", want: 7},
		{name: "Saturday", expr: "0 3 * * 6", want: 7},
		{name: "a day of the month past 28", expr: "0 3 29 * *", wantErr: true},
		{name: "the 31st", expr: "0 3 31 * *", wantErr: true},
		{name: "the 0th", expr: "0 3 0 * *", wantErr: true},
		{name: "a day of the week past 6", expr: "0 3 * * 7", wantErr: true},
		{name: "a day of the week by name", expr: "0 3 * * MON", wantErr: true},
		{name: "a month field", expr: "0 3 * 1 *", wantErr: true},
		{name: "both days", expr: "0 3 3 * 1", wantErr: true},
		{name: "a range", expr: "0 3 1-5 * *", wantErr: true},
		{name: "a list", expr: "0 3 1,15 * *", wantErr: true},
		{name: "a step", expr: "*/15 * * * *", wantErr: true},
		{name: "a step on the day of the week", expr: "0 3 * * */2", wantErr: true},
		{name: "a minute past 59", expr: "60 3 3 * *", wantErr: true},
		{name: "an hour past 23", expr: "0 24 3 * *", wantErr: true},
		{name: "no day of either kind", expr: "0 3 * * *", wantErr: true},
		{name: "four fields", expr: "17 4 3 *", wantErr: true},
		{name: "six fields", expr: "17 4 3 * * *", wantErr: true},
		{name: "a double space", expr: "17  4 3 * *", wantErr: true},
		{name: "empty", expr: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := cronGapDays(tc.expr)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("cronGapDays(%q) = %d, want an error: the check supports M H D * * with D 1..28 and M H * * W with W 0..6, and nothing else", tc.expr, got)
				}

				return
			}

			if err != nil {
				t.Fatalf("cronGapDays(%q) = %v, want %d", tc.expr, err, tc.want)
			}

			if got != tc.want {
				t.Errorf("cronGapDays(%q) = %d, want %d: the longest gap between two consecutive dates the cron names", tc.expr, got, tc.want)
			}
		})
	}
}

// TestCheckSkillStaleness pins the skill-text check: each skill must state the
// staleness check with the threshold's number, a line that states another number
// is refused, and a mention of another number on a line that names no staleness
// check is no staleness line at all.
func TestCheckSkillStaleness(t *testing.T) {
	t.Parallel()

	const (
		releaseTag = "release-tag/PROJECT.md"
		dispatch   = "dispatch/PROJECT.md"
	)

	stated := "- The staleness check fails when the latest counted run is more than 38 days old (runbook step 9).\n"

	tests := []struct {
		name string
		// files are the two skills, keyed by their slash-separated names.
		files map[string]string
		// wantErrContains is the name of the file the error must name, empty
		// when no error is wanted.
		wantErrContains string
	}{
		{
			name:  "both skills state the staleness check with the threshold",
			files: map[string]string{releaseTag: stated, dispatch: stated},
		},
		{
			name:  "the threshold in a sentence with more words after the number",
			files: map[string]string{releaseTag: "Its staleness check fails more than 38 days after the last run.\n", dispatch: stated},
		},
		{
			name:            "the dispatch skill states another number",
			files:           map[string]string{releaseTag: stated, dispatch: "- The staleness check fails when the run is more than 30 days old.\n"},
			wantErrContains: dispatch,
		},
		{
			name:            "the release-tag skill states no staleness check",
			files:           map[string]string{releaseTag: "# No staleness check yet.\n", dispatch: stated},
			wantErrContains: releaseTag,
		},
		{
			name: "a staleness line with the threshold and a second one with another number",
			files: map[string]string{
				releaseTag: stated + "- A delayed staleness check fails after more than 45 days.\n",
				dispatch:   stated,
			},
			wantErrContains: releaseTag,
		},
		{
			name:            "an empty skill",
			files:           map[string]string{releaseTag: stated, dispatch: ""},
			wantErrContains: dispatch,
		},
		{
			// A number of days another check states is no staleness line: the
			// check reads the lines that name the staleness check alone.
			name: "another number on a line that names no staleness check",
			files: map[string]string{
				releaseTag: stated + "- The report flags a gap more than 30 days older than the previous one.\n",
				dispatch:   stated,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := writeWorkflows(t, tc.files)

			err := checkSkillStaleness([]string{
				filepath.Join(dir, filepath.FromSlash(releaseTag)),
				filepath.Join(dir, filepath.FromSlash(dispatch)),
			}, gapThresholdDays)

			switch {
			case tc.wantErrContains == "":
				if err != nil {
					t.Fatalf("checkSkillStaleness() = %v, want no error", err)
				}
			case err == nil:
				t.Fatalf("checkSkillStaleness() = nil, want an error naming %s", tc.wantErrContains)
			case !strings.Contains(err.Error(), tc.wantErrContains):
				t.Errorf("checkSkillStaleness() = %v, want an error naming %s", err, tc.wantErrContains)
			}
		})
	}
}

// writeWorkflows writes the workflows into a fresh temporary directory and
// returns it: the keys are the files' slash-separated names.
func writeWorkflows(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()

	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))

		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("make %s: %v", filepath.Dir(path), err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	return dir
}

// workflowsRunningThePublishProgram returns, in walk order, the workflow files
// under dir, other than the audit's own workflow, that name the audit's publish
// program.
func workflowsRunningThePublishProgram(t *testing.T, dir string) []string {
	t.Helper()

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}

	t.Cleanup(func() { _ = root.Close() })

	var found []string

	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			return nil
		}

		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}

		name := filepath.ToSlash(relative)
		if name == filepath.Base(auditWorkflow) {
			return nil
		}

		data, err := root.ReadFile(relative)
		if err != nil {
			return err
		}

		if strings.Contains(string(data), auditPublishProgram) {
			found = append(found, name)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}

	return found
}

// TestWorkflowsRunningThePublishProgram pins the scan that keeps the publish
// program the audit workflow's own: another workflow that names it is found
// wherever it sits, the audit's own is not, and a workflow that does not name
// it is no hit.
func TestWorkflowsRunningThePublishProgram(t *testing.T) {
	t.Parallel()

	files := map[string]string{
		"ci.yml":                       "jobs:\n  build:\n    steps:\n      - run: make check\n",
		"other.yml":                    "jobs:\n  publish:\n    steps:\n      - run: go run ./ci/auditpublish\n",
		"scheduled-security-audit.yml": "jobs:\n  publish:\n    steps:\n      - run: go run ./ci/auditpublish\n",
		"nested/deep.yml":              "jobs:\n  publish:\n    steps:\n      - run: go run ./ci/auditpublish\n",
	}

	dir := writeWorkflows(t, files)

	got := workflowsRunningThePublishProgram(t, dir)
	slices.Sort(got)

	want := []string{"nested/deep.yml", "other.yml"}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the workflows that run the publish program mismatch (-want +got):\n%s", diff)
	}
}

// TestHasScheduleTrigger pins the matcher the workflow check reads: every form
// GitHub accepts for a schedule trigger, flow mappings and sequences broken over
// several lines among them, and none of the texts that merely name it. A `{` or a
// `[` the document never closes is malformed YAML, and the matcher fails closed
// on it, reading the file as one that holds a schedule: no unbalanced bracket
// makes the gap check pass a workflow whose triggers nothing can read. The
// workflow check's own regexp was a two-space block-style line, so a flow-style
// or a four-space trigger would have passed unseen.
//
// A quote opens a quoted scalar only where a scalar starts: an apostrophe in the
// middle of a plain scalar, as in `what's run`, opens nothing, and a comment is
// no scalar of the flow mapping at all, so neither its apostrophe nor its braces
// may be read as one.
func TestHasScheduleTrigger(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		workflow string
		want     bool
	}{
		{
			name:     "a block-style schedule key",
			workflow: "on:\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "a schedule key at another indent",
			workflow: "on:\n    schedule:\n        - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// YAML lets a block sequence sit at its key's own indent, so the
			// triggers mapping may be written as an on: key and a - line below
			// it at the same column. GitHub reads the sequence as the on: value,
			// and its schedule item as a trigger: a reader that took the - line
			// for the next top-level key saw no schedule at all.
			name:     "a block sequence at the on key's own indent",
			workflow: "on:\n- schedule\n",
			want:     true,
		},
		{
			name:     "a schedule key with a trailing comment",
			workflow: "on:\n  schedule: # the monthly cron, milestone 3\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "a double-quoted schedule key",
			workflow: "on:\n  \"schedule\":\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "a single-quoted schedule key",
			workflow: "on:\n  'schedule':\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "a quoted on key",
			workflow: "\"on\":\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "a flow mapping",
			workflow: "on: {push: {}, schedule: [{cron: '17 4 3 * *'}]}\n",
			want:     true,
		},
		{
			name:     "a flow sequence",
			workflow: "on: [schedule, workflow_dispatch]\n",
			want:     true,
		},
		{
			// A flow mapping may be broken over lines, as a workflow reformatted
			// by hand or by a tool is: the schedule sits on a line of its own,
			// indented inside the braces, and is no less a trigger for it.
			name:     "a flow mapping over several lines",
			workflow: "on: {\n  workflow_dispatch: {},\n  schedule: [{cron: '0 3 * * 1'}]\n}\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     true,
		},
		{
			name:     "a quoted on key with a flow mapping over several lines",
			workflow: "\"on\": {\n  workflow_dispatch: {},\n  'schedule': [{cron: '0 3 * * 1'}]\n}\n",
			want:     true,
		},
		{
			// An apostrophe in the middle of a plain scalar is no quote: YAML opens
			// a quoted scalar where a scalar starts, after a `{`, a `[`, a `,` or a
			// `:` and blanks, and leaves an apostrophe inside a plain scalar alone.
			// Reading `what's` as an opening quote swallowed the brackets after it,
			// the flow mapping ended at the wrong brace, and the schedule on the
			// line below was never read: the workflow passed as one with no trigger
			// while GitHub runs it on a schedule.
			name: "a flow mapping over several lines with apostrophes in plain scalars",
			workflow: `on: {
  workflow_dispatch: {inputs: {mode: {description: what's run, type: choice, options: [full, what's new]}}},
  schedule: [{cron: '0 3 * * 1'}]
}
jobs:
  audit:
    runs-on: ubuntu-latest
`,
			want: true,
		},
		{
			// The same reading of a plain scalar, with the bracket of a later flow
			// sequence behind its apostrophe: the quote the apostrophe opened took
			// the sequence for quoted text, so the depth it closes was never counted.
			name: "a flow mapping over several lines with an apostrophe and a later bracket",
			workflow: `on: {
  workflow_dispatch: {inputs: {mode: {description: what's new, options: [full, fast]}}},
  schedule: [{cron: '0 3 * * 1'}]
}
jobs:
  audit:
    runs-on: ubuntu-latest
`,
			want: true,
		},
		{
			// A comment is no scalar, so the apostrophe and the closing braces in
			// it are neither a quote nor brackets of the flow mapping, and the
			// schedule behind the comment is still a trigger.
			name: "a comment with an apostrophe and braces inside a flow mapping",
			workflow: `on: {
  workflow_dispatch: {} # it's done }}}
  schedule: [{cron: '0 3 * * 1'}]
}
jobs:
  audit:
    runs-on: ubuntu-latest
`,
			want: true,
		},
		{
			// A plain scalar's apostrophe is no reason to report a schedule: the
			// mapping holds none, and reading every flow value that holds an
			// apostrophe as one would pass a workflow nothing triggers on a
			// schedule.
			name:     "a flow mapping over several lines with an apostrophe and no schedule",
			workflow: "on: {\n  workflow_dispatch: {inputs: {mode: {description: what's run}}}\n}\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     false,
		},
		{
			// The same form with no schedule: the trigger is read from the keys
			// the flow mapping holds, not from its braces.
			name:     "a flow mapping over several lines without a schedule",
			workflow: "on: {\n  push: {branches: [main]},\n  workflow_dispatch: {}\n}\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     false,
		},
		{
			// A `{` or a `[` that the document never closes is malformed YAML, so
			// nothing can tell what triggers it holds: the check fails closed and
			// reads the file as one that has a schedule, which the workflow check
			// reports rather than passes. A gap check bypassed by one unbalanced
			// bracket would be no check at all.
			name:     "an unclosed flow mapping",
			workflow: "on: {\n  workflow_dispatch: {}\n",
			want:     true,
		},
		{
			name:     "an unclosed flow mapping ended by the file",
			workflow: "on: {workflow_dispatch: {}",
			want:     true,
		},
		{
			// The next top-level key ends the on: value while a brace is still
			// open: malformed just the same, and read just as failing closed.
			name:     "an unclosed flow mapping ended by the next top-level key",
			workflow: "on: {\n  workflow_dispatch: {}\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     true,
		},
		{
			name:     "an unclosed flow sequence",
			workflow: "on: [workflow_dispatch\n",
			want:     true,
		},
		{
			name:     "an unclosed flow sequence ended by the next top-level key",
			workflow: "on: [workflow_dispatch\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     true,
		},
		{
			name:     "an unclosed flow mapping that holds a schedule anyway",
			workflow: "on: {\n  schedule: [{cron: '0 3 * * 1'}]\n",
			want:     true,
		},
		{
			name:     "a scalar trigger",
			workflow: "on: schedule\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     true,
		},
		{
			name:     "another trigger only",
			workflow: "on: workflow_dispatch\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     false,
		},
		{
			name:     "two other triggers only",
			workflow: "on:\n  push:\n    branches: [main]\n  workflow_dispatch:\n",
			want:     false,
		},
		{
			name:     "a schedule in a step's run text",
			workflow: "on:\n  workflow_dispatch:\njobs:\n  audit:\n    steps:\n      - run: |\n          echo schedule\n",
			want:     false,
		},
		{
			name:     "a schedule line in a run block",
			workflow: "on:\n  workflow_dispatch:\njobs:\n  audit:\n    steps:\n      - run: |\n          on:\n            schedule:\n",
			want:     false,
		},
		{
			name:     "a schedule line in a comment",
			workflow: "on:\n  # schedule:\n  workflow_dispatch:\n",
			want:     false,
		},
		{
			name:     "a schedule mention in a trailing comment",
			workflow: "name: audit # on: [schedule]\non:\n  workflow_dispatch:\n",
			want:     false,
		},
		{
			name:     "a job named schedule-x",
			workflow: "on:\n  workflow_dispatch:\njobs:\n  schedule-x:\n    runs-on: ubuntu-latest\n",
			want:     false,
		},
		{
			// The value of the on: key may carry an anchor before the block
			// mapping it holds, which is what GitHub reads: the trigger is the
			// mapping the anchor names, and the schedule sits in it.
			name:     "an anchored on key",
			workflow: "on: &triggers\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// A tag on the value is no trigger of its own either: the mapping
			// tagged as one is the mapping the on: key holds.
			name:     "a tagged on key",
			workflow: "on: !!map\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// YAML lets blanks sit between a block mapping's key and its colon,
			// and GitHub reads the key the same: schedule : is schedule:.
			name:     "a blank before the nested schedule key's colon",
			workflow: "on:\n  schedule :\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "a blank before the top-level on key's colon",
			workflow: "on :\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// An explicit key, ? schedule, is the same key as schedule:, and the
			// value after it may open on its own line.
			name:     "an explicit nested schedule key",
			workflow: "on:\n  ? schedule\n  : - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			name:     "an explicit top-level on key",
			workflow: "? on\n:\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// A byte order mark is no part of the first key: YAML strips it
			// before the document is read, and a reader that keeps it sees no
			// on: key at all.
			name:     "a byte order mark before the on key",
			workflow: "\ufeffon:\n  schedule:\n    - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// A flow mapping may be the value of a bare on: key and start on
			// the line after it, indented: the nested line is the value, not a
			// nested key of a block mapping.
			name:     "a flow mapping on the line after a bare on key",
			workflow: "on:\n  {schedule: [{cron: '0 3 * * 1'}]}\n",
			want:     true,
		},
		{
			name:     "a flow sequence on the line after a bare on key",
			workflow: "on:\n  [schedule, push]\n",
			want:     true,
		},
		{
			// A document may be indented as a whole: the top-level keys sit at
			// column 2 and the on: mapping under them, which is the same document
			// as one written at column 0.
			name:     "a root mapping indented as a whole",
			workflow: "  on:\n    schedule:\n      - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// A document start marker may be followed by an indented document,
			// whose first content line is then no top-level key at column 0.
			name:     "an indented document after the document start marker",
			workflow: "---\n  on:\n    schedule:\n      - cron: '17 4 3 * *'\n",
			want:     true,
		},
		{
			// The words a schedule would be found by sit in the job's script, not
			// in a trigger: reading the file for them would pass a workflow no
			// schedule runs, so the block's other triggers and the script under
			// jobs: stay no schedule.
			name:     "other triggers and a schedule word in a step's run text",
			workflow: "on:\n  push:\n    branches: [main]\n  workflow_dispatch:\njobs:\n  audit:\n    steps:\n      - run: |\n          echo schedule\n",
			want:     false,
		},
		{
			// The word in a comment on the on: key or in its block is no
			// trigger: a comment is no key of the mapping, whatever it names.
			name:     "a comment that names a schedule on the on key",
			workflow: "on: # no schedule here\n  # no schedule here either\n  workflow_dispatch:\njobs:\n  audit:\n    runs-on: ubuntu-latest\n",
			want:     false,
		},
		{
			// YAML lets a double-quoted key write any character as a hex
			// escape, and GitHub reads the key the escapes spell: this key is
			// schedule, and the trigger is the mapping it names. Matching the
			// key's text rather than decoding it would pass a workflow that
			// runs on a schedule.
			name: "a hex escape in the nested schedule key",
			workflow: `on:
  "\x73chedule":
    - cron: '0 3 * * 1'
`,
			want: true,
		},
		{
			// The same escape in the top-level key: \x6e is n, so the root key
			// is on and its mapping holds the schedule.
			name: "a hex escape in the top-level on key",
			workflow: `"o\x6e":
  schedule:
    - cron: '0 3 * * 1'
`,
			want: true,
		},
		{
			// A document may be one flow mapping from its first byte: the
			// top-level on key sits inside the root braces, with the jobs key
			// beside it, and no line of the file opens with on: at all.
			name: "a root flow mapping",
			workflow: `{on: {schedule: [{cron: '0 3 * * 1'}]}, jobs: {a: {runs-on: ubuntu-latest}}}
`,
			want: true,
		},
		{
			// A JSON document is a YAML document: its on key is quoted and its
			// braces are flow mappings and sequences, which is a schedule
			// trigger like any other.
			name: "a JSON document",
			workflow: `{"on": {"schedule": [{"cron": "0 3 * * 1"}]}}
`,
			want: true,
		},
		{
			// A document start marker may be followed by a flow node on its
			// own line: the root mapping is that flow mapping, and the on key
			// is one of its keys.
			name: "a flow mapping on the document marker's line",
			workflow: `--- {on: {schedule: [{cron: '0 3 * * 1'}]}}
`,
			want: true,
		},
		{
			// An explicit key may put the key alone on the line after the ?
			// indicator and the value alone on the line after the colon: the
			// key is on, the same key as on:, and the schedule is its value.
			name: "an explicit key with the key on the next line",
			workflow: `?
  on
:
  schedule:
    - cron: '0 3 * * 1'
`,
			want: true,
		},
		{
			// An alias names the anchored mapping that holds the schedule, and
			// the on key's value is that mapping: the trigger is there, however
			// the alias is spelled.
			name: "an alias to an anchored mapping",
			workflow: `x-t: &t
  schedule:
    - cron: '0 3 * * 1'
on: *t
`,
			want: true,
		},
		{
			// A merge key merges the anchored mapping into the on key's own,
			// so the schedule the anchor holds is a trigger of this workflow.
			name: "a merge key of an anchored mapping",
			workflow: `x-t: &t
  schedule:
    - cron: '0 3 * * 1'
on:
  <<: *t
`,
			want: true,
		},
		// YAML reads a bare CR as a line break, and YAML 1.1 reads the next
		// line (NEL), the line separator (LS) and the paragraph separator (PS)
		// as ones too, so a comment ends at any of them and the text after it
		// is no comment. A reader that splits only on LF takes each of these
		// documents for a comment and the schedule behind it is a trigger the
		// workflow check never sees.
		{
			name:     "a bare CR line break in a comment on the on key",
			workflow: "on: # c\r  workflow_dispatch:\r  schedule:\r    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a bare CR line break in a comment below the on key",
			workflow: "on:\n  workflow_dispatch:\n  # c\r  schedule:\r    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a bare CR line break in a root comment",
			workflow: "# c\ron:\r  schedule:\r    - cron: '0 1 1 1 1'\n",
			want:     true,
		},
		{
			name:     "a NEL line break in a comment on the on key",
			workflow: "on: # c\u0085  workflow_dispatch:\u0085  schedule:\u0085    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a NEL line break in a comment below the on key",
			workflow: "on:\n  workflow_dispatch:\n  # c\u0085  schedule:\u0085    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a NEL line break in a root comment",
			workflow: "# c\u0085on:\u0085  schedule:\u0085    - cron: '0 1 1 1 1'\n",
			want:     true,
		},
		{
			name:     "a line separator line break in a comment on the on key",
			workflow: "on: # c\u2028  workflow_dispatch:\u2028  schedule:\u2028    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a line separator line break in a comment below the on key",
			workflow: "on:\n  workflow_dispatch:\n  # c\u2028  schedule:\u2028    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a line separator line break in a root comment",
			workflow: "# c\u2028on:\u2028  schedule:\u2028    - cron: '0 1 1 1 1'\n",
			want:     true,
		},
		{
			name:     "a paragraph separator line break in a comment on the on key",
			workflow: "on: # c\u2029  workflow_dispatch:\u2029  schedule:\u2029    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a paragraph separator line break in a comment below the on key",
			workflow: "on:\n  workflow_dispatch:\n  # c\u2029  schedule:\u2029    - cron: '0 1 1 1 1'\njobs: {}\n",
			want:     true,
		},
		{
			name:     "a paragraph separator line break in a root comment",
			workflow: "# c\u2029on:\u2029  schedule:\u2029    - cron: '0 1 1 1 1'\n",
			want:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := hasScheduleTrigger([]byte(tc.workflow)); got != tc.want {
				t.Errorf("hasScheduleTrigger(%q) = %v, want %v", tc.workflow, got, tc.want)
			}
		})
	}
}

// gapDeclarations returns every declaration of GapThresholdDays in the publish
// core's Go files, and how many files were read: a declaration with no value,
// or a value that is no integer literal, is one the check reports with an empty
// literal.
func gapDeclarations(t *testing.T) ([]gapDeclaration, int) {
	t.Helper()

	dir := filepath.Join(repositoryRoot(t), filepath.FromSlash(auditPublishPackage))

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", auditPublishPackage, err)
	}

	var (
		declarations []gapDeclaration
		read         int
	)

	fset := token.NewFileSet()

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}

		name := filepath.Join(dir, entry.Name())

		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}

		read++

		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST && gen.Tok != token.VAR {
				continue
			}

			for _, spec := range gen.Specs {
				values, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}

				for i, ident := range values.Names {
					if ident.Name != gapThresholdName {
						continue
					}

					literal := ""

					if i < len(values.Values) {
						if lit, ok := values.Values[i].(*ast.BasicLit); ok && lit.Kind == token.INT {
							literal = lit.Value
						} else {
							literal = "an expression"
						}
					}

					declarations = append(declarations, gapDeclaration{
						file:    auditPublishPackage + "/" + entry.Name(),
						line:    fset.Position(ident.Pos()).Line,
						kind:    gen.Tok.String(),
						literal: literal,
					})
				}
			}
		}
	}

	return declarations, read
}

// formatDeclarations returns one line per declaration, for a failure message.
func formatDeclarations(declarations []gapDeclaration) string {
	if len(declarations) == 0 {
		return "  (none)"
	}

	lines := make([]string, 0, len(declarations))

	for _, d := range declarations {
		lines = append(lines, "  "+d.file+":"+strconv.Itoa(d.line)+": "+d.kind+" "+gapThresholdName+" "+d.literal)
	}

	return strings.Join(lines, "\n")
}
