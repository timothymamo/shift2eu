package check

import (
	"slices"
	"strings"
)

// auditWriteCommands are the commands that write a file their arguments
// name: none runs in a step that holds its writes (writeHold).
var auditWriteCommands = []string{"tee", "cp", "mv", "install", "ln", "dd", "rsync", "touch", "truncate", "mkdir", "sed", "chmod", "chown"}

// auditWriteHoldNames match what a step after the hardening step may not name
// at all (issue #1077 part 2): the runner's file commands, which set a later
// step's outputs, environment or PATH, the user's home and config, which the
// upload action's node and the runner's tools read, and the upload action's
// tree under the runner's _actions folder.
var auditWriteHoldNames = mustCompile(`GITHUB_(?:OUTPUT|ENV|PATH|STATE|STEP_SUMMARY)|\$\{?HOME\b|(?:^|[\s"'=])~/|\.config/|_actions\b`)

// auditSrvAudit finds a path under /srv/audit: in a step that holds its
// writes only the job's root-owned tools under /srv/audit/tools may be named,
// never the records (actions.list, actions.sha256, node.paths) the verify step
// reads.
var auditSrvAudit = mustCompile(`/srv/audit(?:/[^\s"';&|<>()]*)?`)

// writeHold holds a step after the model job's hardening step whose script is
// not pinned (auditStep.holdsWrites, issue #1077 part 2, ADR 0040) to writing
// no file the verify step, the upload action or the runner reads: no
// redirection to a file but /dev/null, no command of auditWriteCommands, no
// name auditWriteHoldNames matches and no /srv/audit path outside its tools.
// The step runs with no sudo, so /srv/audit's root-owned records are safe from
// it already; this hold keeps the line that would try from passing unseen, and
// keeps the step's writes to its own outputs (-result-out, age --output), which
// are options, never the shell's. It is a deny list over an unpinned script:
// an interpreter the step runs could still write; the commands the steps may
// run are left open by the existing rules (issue #1071).
func (a *auditReader) writeHold(first int, path string, lines []string) {
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		num := first + i

		if target, ok := redirectTarget(trimmed); ok {
			a.r.fail("line %d: %s writes %s by a redirection (%q): a step after the hardening step writes no file the verify step, the upload action or the runner reads, so it redirects to /dev/null alone (ADR 0040, issue #1077)",
				num, path, target, trimmed)
		}

		for _, w := range shellWords(unquoted(trimmed)) {
			if slices.Contains(auditWriteCommands, w[strings.LastIndexByte(w, '/')+1:]) {
				a.r.fail("line %d: %s runs %s (%q), a command that writes the files it names: a step after the hardening step writes no file the verify step, the upload action or the runner reads (ADR 0040, issue #1077)",
					num, path, w, trimmed)
			}
		}

		if m := auditWriteHoldNames.FindString(trimmed); m != "" {
			a.r.fail("line %d: %s names %s (%q): a step after the hardening step names none of the runner's file commands, the user's home or config, or the upload action's tree, which a later step or the action reads (ADR 0040, issue #1077)",
				num, path, strings.TrimSpace(m), trimmed)
		}

		for _, p := range auditSrvAudit.FindAllString(trimmed, -1) {
			if !strings.HasPrefix(p, "/srv/audit/tools/") {
				a.r.fail("line %d: %s names %s (%q): a step after the hardening step names only the job's tools under /srv/audit/tools, never the records the verify step reads (actions.list, actions.sha256, node.paths) (ADR 0040, issue #1077)",
					num, path, p, trimmed)
			}
		}
	}
}

// redirectTarget returns the target of the first output redirection of line
// that writes a file, and whether there is one: a > outside single quotes, in
// any form (>, >>, >|, &>, &>>, n>), whose target is not /dev/null, and a >&
// whose target is no file descriptor. A > inside double quotes counts, since
// a $( ... ) there redirects as it does outside, and so does one in
// arithmetic or [[ ]]: it fails closed.
func redirectTarget(line string) (string, bool) {
	single, double := false, false

	for i := 0; i < len(line); i++ {
		c := line[i]

		switch {
		case single:
			single = c != '\''
		case c == '\\':
			i++
		case c == '\'' && !double:
			single = true
		case c == '"':
			double = !double
		case c == '>':
			j := i + 1
			for j < len(line) && (line[j] == '>' || line[j] == '|') {
				j++
			}

			dup := j < len(line) && line[j] == '&'
			if dup {
				j++
			}

			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}

			k := j
			for k < len(line) && !strings.ContainsRune(" \t;&|()<>", rune(line[k])) {
				k++
			}

			target := line[j:k]

			switch {
			case dup && (target == "-" || target != "" && strings.Trim(target, "0123456789") == ""):
			case !dup && unquoted(target) == "/dev/null":
			default:
				return target, true
			}

			i = k - 1
		}
	}

	return "", false
}
