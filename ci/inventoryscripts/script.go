package main

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// This file turns a source's guide sections into the parts of its script (PRD
// #828 decision 3, ADR 0056): the collect steps, each a function step_<n> whose
// statements are chained with &&, the Build command with its program and output
// replaced, and the jq program as a quoted heredoc's body (decision 2).

// jqProgramDelimiter is the quoted heredoc's delimiter the program is embedded
// with: a program holding it as a line would end the heredoc early.
const jqProgramDelimiter = "SHIFT2EU_JQ_PROGRAM"

// optionalMark opens the comment of a command the guide marks optional: the
// script runs it only with --with-optional.
const optionalMark = "# Optional"

// step is one collect step: the function the script defines and calls, the
// name it reports it by, the guide's comment it carries and whether it is
// optional.
type step struct {
	number   int
	name     string
	comment  []string
	optional bool
	body     []statement
}

// backtickDirective silences shellcheck's SC2016 on a step whose single-quoted
// --query holds a JMESPath literal in backticks: the splitter refuses a backtick
// outside single quotes, so every one a step holds is the CLI's, not the shell's.
const backtickDirective = "# shellcheck disable=SC2016 # a JMESPath literal in a single-quoted --query, for the CLI, not the shell"

// quotesBacktick reports whether the step's statements hold a backtick, which
// the splitter took only inside single quotes.
func (s step) quotesBacktick() bool {
	for _, st := range s.body {
		for _, line := range st.lines {
			if strings.Contains(line, "`") {
				return true
			}
		}
	}

	return false
}

// function returns the step's shell function's name.
func (s step) function() string {
	return fmt.Sprintf("step_%d", s.number)
}

// collectSteps returns the steps of a source's collect commands after the setup
// command, which the caller has held and taken off. Each command's leading
// comment lines are its comment; its code is split into top-level statements,
// and a statement that starts with the source's CLI, after the first, starts a
// step of its own, so the guide's independent calls fail apart while the
// statements that read what a call just wrote stay chained to it. A step is
// named by its command's comment, when it is the command's first step and the
// command has one, and otherwise by the first file under $out it names.
func collectSteps(heading, cli string, commands []string) ([]step, error) {
	var steps []step

	for _, command := range commands {
		lines := strings.Split(command, "\n")

		var comment []string
		for len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "#") {
			comment = append(comment, lines[0])
			lines = lines[1:]
		}

		statements, err := splitStatements(lines)
		if err != nil {
			return nil, fmt.Errorf("the inventory guide %s holds a command under %q the generator cannot chain: %w\n%s",
				inventoryguide.File, heading, err, command)
		}

		if len(statements) == 0 {
			return nil, fmt.Errorf("the inventory guide %s holds a command under %q with no statement, only comments or blank lines, so it makes no step\n%s",
				inventoryguide.File, heading, command)
		}

		optional := len(comment) > 0 && strings.HasPrefix(strings.TrimSpace(comment[0]), optionalMark)
		first := len(steps)

		for i, st := range statements {
			if i == 0 || st.firstWord() == cli {
				steps = append(steps, step{number: len(steps) + 1, optional: optional})
			}

			steps[len(steps)-1].body = append(steps[len(steps)-1].body, st)
		}

		if len(comment) > 0 {
			steps[first].comment = comment
		}

		for i := first; i < len(steps); i++ {
			name, err := stepName(steps[i])
			if err != nil {
				return nil, fmt.Errorf("the inventory guide %s holds a command under %q %w\n%s",
					inventoryguide.File, heading, err, command)
			}

			steps[i].name = name
		}
	}

	return steps, nil
}

// stepName returns the name a step is reported by: its comment's first line, or
// the first file under $out its statements name.
func stepName(s step) (string, error) {
	if len(s.comment) > 0 {
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.comment[0]), "#")), nil
	}

	const marker = `"$out/`

	for _, st := range s.body {
		for _, line := range st.lines {
			at := strings.Index(line, marker)
			if at < 0 {
				continue
			}

			rest := line[at+len(marker):]
			if end := strings.IndexByte(rest, '"'); end > 0 {
				return rest[:end], nil
			}
		}
	}

	return "", fmt.Errorf(`whose step has no comment and names no file under "$out/", so it has no name to be reported by`)
}

// commentText returns a comment's lines as one line of text, without their #s.
func commentText(comment []string) string {
	words := make([]string, 0, len(comment))

	for _, line := range comment {
		words = append(words, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#")))
	}

	return strings.Join(words, " ")
}

// writeStepFunctions writes each step's function: its comment, the guide's own
// or the name it is reported by, then its statements, verbatim, chained with &&
// (run_step's ERR trap ends the step at its own level, and the chain says the
// same in the text a visitor reads).
func writeStepFunctions(b *bytes.Buffer, steps []step) {
	for _, s := range steps {
		b.WriteString("\n")

		if len(s.comment) > 0 {
			for _, line := range s.comment {
				b.WriteString(strings.TrimSpace(line) + "\n")
			}
		} else {
			fmt.Fprintf(b, "# Writes %s.\n", s.name)
		}

		if s.quotesBacktick() {
			b.WriteString(backtickDirective + "\n")
		}

		fmt.Fprintf(b, "%s() {\n", s.function())

		for i, st := range s.body {
			for j, line := range st.lines {
				b.WriteString(line)

				if j == len(st.lines)-1 && i < len(s.body)-1 {
					b.WriteString(" &&")
				}

				b.WriteString("\n")
			}
		}

		b.WriteString("}\n")
	}
}

// writeStepCalls writes the calls of the steps for one region, each as
// `run_step step_<n> <name>`, the optional ones only with --with-optional,
// indented for the region loop they stand in. run_step, the template's, runs
// the step with pipefail and fail-fast and reports a failure or a warning.
func writeStepCalls(b *bytes.Buffer, steps []step) {
	for _, s := range steps {
		indent := "  "

		if s.optional {
			b.WriteString("  if [ \"$with_optional\" = 1 ]; then\n")

			indent = "    "
		}

		fmt.Fprintf(b, "%srun_step %s %s\n", indent, s.function(), shellQuote(s.name))

		if s.optional {
			b.WriteString("  fi\n")
		}
	}
}

// writeSkippedOptional writes the lines that name, before the collect starts,
// each optional step a run without --with-optional skips and what it then
// lacks, in the guide's own comment.
func writeSkippedOptional(b *bytes.Buffer, steps []step) {
	for _, s := range steps {
		if s.optional && len(s.comment) > 0 {
			fmt.Fprintf(b, "  step_skipped %s\n", shellQuote(commentText(s.comment)))
		}
	}
}

// shellQuote returns text as one single-quoted shell word.
func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// embedProgram returns the program as the body of the quoted heredoc that
// embeds it, byte for byte: it refuses a program holding the delimiter's line,
// which would end the heredoc early, and one that does not end with a line
// break, which the heredoc would add.
func embedProgram(path string, program []byte) (string, error) {
	text := string(program)

	if !strings.HasSuffix(text, "\n") {
		return "", fmt.Errorf("the jq program %s does not end with a line break: the heredoc that embeds it would add one", path)
	}

	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if line == jqProgramDelimiter {
			return "", fmt.Errorf("the jq program %s holds the line %s, on line %d, the delimiter of the quoted heredoc that embeds it (PRD #828 decision 2): rename the line",
				path, jqProgramDelimiter, i+1)
		}
	}

	return text, nil
}
