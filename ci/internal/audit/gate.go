package audit

import (
	"bytes"
	"encoding/json"
	"strings"
)

// GateInputCap is the most bytes of hook input the shell gate accepts: Claude
// Code 2.1.348 sends about 1.3 KB for one Bash call (issue #1047's offline
// run), and anything over the cap is refused whole. ci/auditgate reads at
// most one byte more.
const GateInputCap = 64 << 10

// gateWrapper is the wrapper's path as the hook's command names it: the gate
// runs on the runner, where the audit directory is at /.
const gateWrapper = "/" + wrapperPath

// gateTokenAbsence is probe 5's token-absence command rendered at root /, the
// one command besides the wrapper's own the gate accepts, byte for byte
// (issue #1047, decision A3a). It holds [[, && and ;, which the gate's
// rule refuses in every other command.
var gateTokenAbsence = Targets{Root: "/"}.replace(tokenAbsenceCommand)

// Gate is the shell gate's decision over one PreToolUse hook input, the JSON
// Claude Code writes to the hook's stdin before a Bash call (issue #1047, ADR
// 0040): true lets the call go on to the CLI's own deny and allow rules,
// false refuses it. It accepts only an input of at most GateInputCap bytes
// that is one JSON object naming no key twice or in another case, with
// hook_event_name "PreToolUse", tool_name "Bash", a tool_input object whose
// command is a string and whose dangerouslyDisableSandbox, if there, is
// false; keys it does not read (session_id, effort, context_window,
// tool_input.description, ...) may hold any value. The command must be
// either the token-absence literal at root / exactly, or the wrapper's path
// followed by the end or a space and then only plain words: printable ASCII,
// single quotes holding anything printable, double quotes holding no $,
// backtick, \ or !, and outside quotes no ; & | ` $ ( ) { } \ or !, and no
// redirection but <, > and >> before a word, written as a word of its own
// (no fd number). Gate does no I/O and reads no environment.
func Gate(input []byte) bool {
	if len(input) > GateInputCap || !json.Valid(input) {
		return false
	}

	top, ok := objectKeys(input, "hook_event_name", "tool_name", "tool_input")
	if !ok {
		return false
	}

	if event, ok := jsonString(top["hook_event_name"]); !ok || event != "PreToolUse" {
		return false
	}

	if tool, ok := jsonString(top["tool_name"]); !ok || tool != "Bash" {
		return false
	}

	toolInput := top["tool_input"]
	if len(toolInput) == 0 || toolInput[0] != '{' {
		return false
	}

	fields, ok := objectKeys(toolInput, "command", sandboxKey)
	if !ok {
		return false
	}

	if raw, set := fields[sandboxKey]; set && string(bytes.TrimSpace(raw)) != "false" {
		return false
	}

	command, ok := jsonString(fields["command"])
	if !ok {
		return false
	}

	return gateCommand(command)
}

// gateCommand is Gate's rule for the command itself.
func gateCommand(command string) bool {
	if command == gateTokenAbsence {
		return true
	}

	rest, ok := strings.CutPrefix(command, gateWrapper)
	if !ok || (rest != "" && rest[0] != ' ') {
		return false
	}

	return plainWords(rest)
}

// The bytes the gate refuses outside quotes and inside double quotes.
const (
	gateRefusedUnquoted = ";&|`$(){}\\!"
	gateRefusedDouble   = "`$\\!"
)

// plainWords reports whether s, the wrapper's arguments, holds only plain
// words and the redirections the gate allows.
func plainWords(s string) bool {
	var quote byte

	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7e {
			return false
		}

		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case quote == '"':
			if strings.IndexByte(gateRefusedDouble, c) >= 0 {
				return false
			}

			if c == '"' {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case strings.IndexByte(gateRefusedUnquoted, c) >= 0:
			return false
		case c == '<' || c == '>':
			next, ok := redirection(s, i)
			if !ok {
				return false
			}

			i = next - 1
		}
	}

	return quote == 0
}

// redirection checks the redirection that starts at s[i], a < or a > outside
// quotes, and returns the index of the word it names. It must follow a space,
// so no fd number comes before it, be <, > or >>, and be followed by a word:
// spaces, then a byte that starts no other redirection.
func redirection(s string, i int) (int, bool) {
	if i == 0 || s[i-1] != ' ' {
		return 0, false
	}

	j := i + 1
	if s[i] == '>' && j < len(s) && s[j] == '>' {
		j++
	}

	for j < len(s) && s[j] == ' ' {
		j++
	}

	if j == len(s) || s[j] == '<' || s[j] == '>' {
		return 0, false
	}

	return j, true
}
