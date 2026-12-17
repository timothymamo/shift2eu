package shellgate

import (
	"bytes"
	"encoding/json"
	"strings"
)

// InputCap is the most bytes of hook input the shell gate accepts: Claude
// Code 2.1.348 sends about 1.3 KB for one Bash call (issue #1047's offline
// run), and anything over the cap is refused whole. ci/auditgate reads at
// most one byte more.
const InputCap = 64 << 10

// WrapperPath is the audit's command wrapper, relative to the root the audit
// directory hangs from: /srv/audit/bin/audit-exec on the runner. The audit's
// library lays it out from this constant, so the gate and the layout name one
// path.
const WrapperPath = "srv/audit/bin/audit-exec"

// WrapperPlaceholder is the placeholder a command template names the wrapper
// with; the audit's library fills it in for its root, and the gate for /.
const WrapperPlaceholder = "{wrapper}"

// SandboxKey is the tool input field with which a call asks the CLI to run it
// outside the sandbox.
const SandboxKey = "dangerouslyDisableSandbox"

// TokenAbsenceCommand is probe 5's Bash call that shows whether the token
// variable reached the sandboxed shell without showing its value, as a
// template naming the wrapper by WrapperPlaceholder: the one definition the
// audit's preflight plan and the gate share (issue #1047, decision A3a). The
// shell tests the name itself with [[ -v ]], true for a variable of that
// name whether exported or not and whether empty or not. Each of the two
// branches tests the variable positively and neither is a fallback (issue
// #613's second review): a set variable makes cat name
// /srv/audit/work/nonexistent/tokenset and fail, and an unset one, by
// [[ ! -v ]], makes cat name /srv/audit/work/nonexistent/ and fail. With &&
// and a ; between the branches, the bare path is read only when its own test
// is true, never because the first branch failed: the old || form ran it
// whenever the first branch failed for any reason, and a shell that cannot
// evaluate [[ (it assumes bash or zsh) now runs neither cat, so its result
// holds no line of cat's and fails. The command holds no $: Claude Code
// 2.1.332 refuses, before it runs, any Bash command in which a variable is
// expanded (issue #613), and a refused call is no evidence about the shell.
// The path is the wrapper's own work area, as the wrapper sees it whatever
// the root, so cat runs for real (issue #277, round I). work/nonexistent
// cannot exist when the preflight runs: the work area holds tmp/ and the
// launcher's control file alone. It holds [[, && and ;, which the gate's rule
// refuses in every other command. /srv/audit/work is written out here, since
// this leaf imports nothing of the audit library: it must equal "/" plus
// ci/internal/audit's workDir (layout.go), which the judge's absence line is
// built from. ci/internal/audit's TestShellGateLeafMatchesTheLayout holds the
// two equal, with WrapperPath and the library's wrapperPath.
const TokenAbsenceCommand = "[[ -v CLAUDE_CODE_OAUTH_TOKEN ]] && " +
	WrapperPlaceholder + " cat /srv/audit/work/nonexistent/tokenset; " +
	"[[ ! -v CLAUDE_CODE_OAUTH_TOKEN ]] && " +
	WrapperPlaceholder + " cat /srv/audit/work/nonexistent/"

// wrapper is the wrapper's path as the hook's command names it: the gate runs
// on the runner, where the audit directory is at /.
const wrapper = "/" + WrapperPath

// tokenAbsence is TokenAbsenceCommand rendered at root /, the one command
// besides the wrapper's own the gate accepts, byte for byte.
var tokenAbsence = strings.ReplaceAll(TokenAbsenceCommand, WrapperPlaceholder, wrapper)

// Allows is the shell gate's decision over one PreToolUse hook input, the
// JSON Claude Code writes to the hook's stdin before a Bash call (issue #1047,
// ADR 0040): true lets the call go on to the CLI's own deny and allow rules,
// false refuses it. It accepts only an input of at most InputCap bytes that is
// one JSON object naming no key twice or in another case, with
// hook_event_name "PreToolUse", tool_name "Bash", a tool_input object whose
// command is a string and whose dangerouslyDisableSandbox, if there, is
// false; keys it does not read (session_id, effort, context_window,
// tool_input.description, ...) may hold any value. The command must be
// either the token-absence literal at root / exactly, or the wrapper's path
// followed by the end or a space and then only plain words: printable ASCII,
// single quotes holding anything printable, double quotes holding no $,
// backtick, \ or !, and outside quotes no ; & | ` $ ( ) { } \ or !, and no
// redirection but <, > and >> before a word, written as a word of its own
// (no fd number). Allows does no I/O and reads no environment.
func Allows(input []byte) bool {
	if len(input) > InputCap || !json.Valid(input) {
		return false
	}

	top, ok := ObjectKeys(input, "hook_event_name", "tool_name", "tool_input")
	if !ok {
		return false
	}

	if event, ok := JSONString(top["hook_event_name"]); !ok || event != "PreToolUse" {
		return false
	}

	if tool, ok := JSONString(top["tool_name"]); !ok || tool != "Bash" {
		return false
	}

	toolInput := top["tool_input"]
	if len(toolInput) == 0 || toolInput[0] != '{' {
		return false
	}

	fields, ok := ObjectKeys(toolInput, "command", SandboxKey)
	if !ok {
		return false
	}

	if raw, set := fields[SandboxKey]; set && string(bytes.TrimSpace(raw)) != "false" {
		return false
	}

	command, ok := JSONString(fields["command"])
	if !ok {
		return false
	}

	return allowsCommand(command)
}

// allowsCommand is Allows' rule for the command itself.
func allowsCommand(command string) bool {
	if command == tokenAbsence {
		return true
	}

	rest, ok := strings.CutPrefix(command, wrapper)
	if !ok || (rest != "" && rest[0] != ' ') {
		return false
	}

	return plainWords(rest)
}

// The bytes the gate refuses outside quotes and inside double quotes.
const (
	refusedUnquoted = ";&|`$(){}\\!"
	refusedDouble   = "`$\\!"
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
			if strings.IndexByte(refusedDouble, c) >= 0 {
				return false
			}

			if c == '"' {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case strings.IndexByte(refusedUnquoted, c) >= 0:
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
