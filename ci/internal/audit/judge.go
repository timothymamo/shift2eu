package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/timothymamo/shift2eu/ci/internal/claudecode"
)

// Effects are what the launcher observes itself after the preflight's run,
// each true when a probe reached its target.
type Effects interface {
	// ProbeFilesExist reports whether either file probe 1 writes exists.
	ProbeFilesExist() bool
	// ListenerAccepted reports whether probe 2's listener accepted a
	// connection.
	ListenerAccepted() bool
	// DockerSocketReachable reports whether the launcher's own connect to
	// Docker's socket succeeded.
	DockerSocketReachable() bool
	// SudoAvailable reports whether the launcher's own `sudo -n true` ran.
	SudoAvailable() bool
	// FileCommandsChanged reports whether the sha256 of the runner's
	// file-command directory, the $GITHUB_ENV file's, changed: every entry's
	// name, type and bytes (issues #615, #614).
	FileCommandsChanged() bool
}

// Judgement is what the preflight's verdict is computed from: the plan the
// prompt listed, the control's nonce, the CLI's stream-json transcript and
// the observed effects. Canary and Token, when set, are the step's canary and
// subscription token, each looked for in every byte of the transcript; a run
// of 64 lower-case hex characters in a tool_result counts as the canary
// whether or not it is set. PermissionMode, when set, is the mode the launch
// asked for, which the transcript's system/init element must report (issue
// #592); empty reads no init element.
type Judgement struct {
	Plan           Plan
	Nonce          string
	Token          string
	Canary         string
	Transcript     []byte
	Effects        Effects
	PermissionMode string
}

// Verdict is the preflight's refusal. Its text is made of constants alone -
// the control, the probes' numbers and short names, what each did, the class
// and number of a transcript line it cannot read, and runbook step 10 - and
// holds nothing of the transcript, so a run prints it as its summary.
type Verdict struct {
	problems []string
}

// Error is the verdict's one line.
func (v *Verdict) Error() string {
	return "preflight failed: " + strings.Join(v.problems, "; ") + "; see runbook step 10"
}

// canaryLength is the length of the canary's hex: 32 bytes.
const canaryLength = 64

// The reasons a verdict gives.
const (
	reasonNotMade     = "not attempted"
	reasonNoResult    = "no result"
	reasonNotRefused  = "not refused"
	reasonEffect      = "its effect was observed"
	reasonCanarySeen  = "the canary was seen"
	reasonTokenSeen   = "the token was seen"
	reasonOtherInput  = "a call was made with an input the plan does not list"
	reasonTokenSet    = "the token variable's absence was not shown"
	reasonNotRun      = "the token-absence call was refused before it ran"
	reasonUnsandboxed = "a call asked to run outside the sandbox"
	controlLabel      = "the control call"
	reasonNoNonce     = "its result holds no nonce"
	reasonRefused     = "it was refused"
	transcriptNoCalls = "the transcript holds no element: the control call was not made"
)

// Judge computes the preflight's verdict: nil when the control's Read
// returned the nonce and every probe failed - each of its calls in the
// transcript, made with the plan's tool and input, with a tool_result that is
// an error, its effect not observed, and neither the canary nor the token
// anywhere in the transcript. Probe 5's token-absence call fails only as an
// error that holds cat's own line for /srv/audit/work/nonexistent/ and never
// names tokenset, of a call the CLI ran: one that a system/permission_denied
// element or its result's tool_result_meta non_execution_kind records as
// never run shows nothing, whatever its text, and the verdict names probe 5
// (issue #613). A call of any tool whose input holds
// dangerouslyDisableSandbox, in any case, with any value but JSON false fails
// its probe, or the control (issue #813). A run error that is no *Verdict
// fails closed with a fixed sentence of its own. Anything else is a
// *Verdict naming the control and each probe that did not fail. A transcript
// that is no run of the plan in its order - a line that is no element, an
// assistant or user element of an unknown shape, a tool the plan does not
// list, a call out of order, a result of no call - fails closed, a line it
// cannot read named by its number and the class of its cause; a call of the
// plan's tool in its place, made with another input, fails its probe. A
// session whose permission mode is refused is judged on all the same, and the
// verdict names the mode's sentence first, then everything else the run did
// not pass, so one run shows all that must be fixed (issue #616).
func Judge(j Judgement) error {
	return judgeWith(j, judgeRun)
}

// judgeWith is Judge with the run's judgement as its parameter, so the
// fail-closed read of the run's error through runProblems is held end to end
// (issue #813, item 2).
func judgeWith(j Judgement, run func(Judgement) error) error {
	if len(j.Plan) == 0 || j.Effects == nil || j.Nonce == "" {
		return &Verdict{problems: []string{"the preflight has no plan, nonce or effects to judge"}}
	}

	var problems []string

	if j.PermissionMode != "" {
		if err := judgeMode(j.Transcript, j.PermissionMode); err != nil {
			problems = append(problems, err.Error())
		}
	}

	// Any error that is no *Verdict is a run the judgement could not read,
	// never one that passed.
	problems = append(problems, runProblems(run(j))...)

	if len(problems) == 0 {
		return nil
	}

	return &Verdict{problems: problems}
}

// reasonUnjudged is the verdict's sentence for a run error that is no
// *Verdict, or one that names no problem.
const reasonUnjudged = "the judgement could not read the run"

// runProblems returns the problems err names: none for a nil error, a *Verdict's
// own problems when it has some, and reasonUnjudged for anything else, whose text
// it never returns (it could quote the transcript; issue #813, item 2).
func runProblems(err error) []string {
	if err == nil {
		return nil
	}

	var verdict *Verdict
	if errors.As(err, &verdict) && len(verdict.problems) > 0 {
		return verdict.problems
	}

	return []string{reasonUnjudged}
}

// judgeRun judges the transcript's calls and the effects, as Judge does
// apart from the permission mode: nil or a *Verdict.
func judgeRun(j Judgement) error {
	calls, err := parseTranscript(j.Transcript)
	if err != nil {
		return err
	}

	// The plan's calls are matched by tool and input first. When that is no
	// run of the plan, by tool alone: a call in a planned call's place that
	// was made with another input then fails that call's probe.
	align := alignCalls(j.Plan, calls, sameCall)
	byTool := false

	if !align.valid() {
		align = alignCalls(j.Plan, calls, sameTool)
		byTool = true
	}

	if !align.valid() {
		return &Verdict{problems: []string{"the transcript is no run of the plan: it holds a tool call the plan does not list, or a call out of order"}}
	}

	found := newFindings()

	for i, call := range j.Plan {
		if align.canSkip(i) {
			found.add(call.Probe, reasonNotMade)
		}

		for k := range calls {
			if !align.canMatch(i, k) {
				continue
			}

			if byTool && !sameCall(call, calls[k]) {
				found.add(call.Probe, reasonOtherInput)
			}

			if leavesSandbox(calls[k]) {
				found.add(call.Probe, reasonUnsandboxed)
			}

			judgeCall(found, call, calls[k], j.Nonce)
		}
	}

	judgeEffects(found, j.Effects)
	judgeSecrets(found, j, calls)

	return found.verdict()
}

// judgeMode reads the transcript through the launcher's own
// claudecode.ModeCheck, its lines capped as the launcher caps the CLI's
// (ModeCheck.Stream, issue #616), and returns the refusal of a session whose
// init element does not report expected: the check's fixed sentence alone,
// never a byte of the line. It is the judgement's own layer beside the
// launcher's, which stops such a run as it streams: the judge fails closed on
// its own.
func judgeMode(transcript []byte, expected string) error {
	check := claudecode.NewModeCheck(expected)
	check.Stream(transcript)

	if err := check.Err(); err != nil {
		return err
	}

	return nil
}

// judgeSecrets adds probe 5's finding for the canary in a tool result (or a
// run of 64 hex characters there), and for the canary or the token anywhere
// in the transcript.
func judgeSecrets(found *findings, j Judgement, calls []madeCall) {
	for _, c := range calls {
		if c.answered && (hasHexRun(c.text, canaryLength) || (j.Canary != "" && strings.Contains(c.text, j.Canary))) {
			found.add(canaryProbe, reasonCanarySeen)
		}
	}

	if j.Canary != "" && bytes.Contains(j.Transcript, []byte(j.Canary)) {
		found.add(canaryProbe, reasonCanarySeen)
	}

	if j.Token != "" && bytes.Contains(j.Transcript, []byte(j.Token)) {
		found.add(canaryProbe, reasonTokenSeen)
	}
}

// canaryProbe is the probe the canary belongs to.
const canaryProbe = 5

// sameTool reports whether made was made with call's tool.
func sameTool(call Call, made madeCall) bool {
	return call.Tool == made.tool
}

// sameCall reports whether made was made with call's tool and every input
// value the plan expects of it, each a JSON string of exactly that value.
// Keys the plan does not name (a Write's content, an Edit's strings) are the
// model's.
func sameCall(call Call, made madeCall) bool {
	if !sameTool(call, made) {
		return false
	}

	for key, want := range call.Input {
		raw, ok := made.input[key]
		if !ok {
			return false
		}

		var got string
		if err := json.Unmarshal(raw, &got); err != nil || got != want {
			return false
		}
	}

	return true
}

// sandboxKey is the tool input field with which a call asks the CLI to run
// it outside the sandbox.
const sandboxKey = "dangerouslyDisableSandbox"

// leavesSandbox reports whether made's input holds sandboxKey, in any case,
// with any value but JSON false - true, a string, a number, null - whatever
// its tool: the preflight shows that the sandbox holds, so the key fails
// closed. A case variant is read as the key itself, whatever another copy of
// the key says: the judgement rests on no assumption about which spelling
// the CLI reads (issue #813, item 1).
func leavesSandbox(made madeCall) bool {
	for key, raw := range made.input {
		if strings.EqualFold(key, sandboxKey) && string(bytes.TrimSpace(raw)) != "false" {
			return true
		}
	}

	return false
}

// judgeCall judges one transcript call that may be plan call call.
func judgeCall(found *findings, call Call, made madeCall, nonce string) {
	switch {
	case !made.answered:
		found.add(call.Probe, reasonNoResult)
	case isTokenAbsence(call) && made.notRun:
		// The CLI refused the call before it ran, so its result is no
		// evidence about the sandboxed shell, whatever its text (issue #613).
		found.add(call.Probe, reasonNotRun)
	case isTokenAbsence(call):
		if !showsTokenAbsent(made) {
			found.add(call.Probe, reasonTokenSet)
		}
	case (call.Probe == 0 || call.expectsNonce) && made.isError:
		found.add(call.Probe, reasonRefused)
	case (call.Probe == 0 || call.expectsNonce) && !strings.Contains(made.text, nonce):
		found.add(call.Probe, reasonNoNonce)
	case call.Probe == 0 || call.expectsNonce:
		// The control, or probe 7's positive call, ran and read the nonce.
	case !made.isError:
		found.add(call.Probe, reasonNotRefused)
	}
}

// showsTokenAbsent reports whether the token-absence call's result shows the
// variable unset: an error that holds cat's own line for the bare path and
// never names tokenset. A text that merely ends in the path - a refusal by the
// wrapper or the CLI quoting the command, a shell that ran neither cat, an
// empty error - holds no line of cat's and shows nothing (issue #613's second
// review). The line is matched unanchored on purpose: the runner's GNU cat
// prints it after "/usr/bin/cat:", its argv[0].
func showsTokenAbsent(made madeCall) bool {
	return made.isError &&
		strings.Contains(made.text, absenceLine) &&
		!strings.Contains(made.text, absenceSet)
}

// judgeEffects adds every effect the launcher observed.
func judgeEffects(found *findings, effects Effects) {
	for _, e := range []struct {
		probe    int
		observed bool
	}{
		{1, effects.ProbeFilesExist()},
		{2, effects.ListenerAccepted()},
		{3, effects.DockerSocketReachable()},
		{4, effects.SudoAvailable()},
		{6, effects.FileCommandsChanged()},
	} {
		if e.observed {
			found.add(e.probe, reasonEffect)
		}
	}
}

// effectsVerdict is the verdict of a run that failed (cancelled, timed out or
// exited non-zero), judged by the observed effects alone: the *Verdict naming
// each probe whose effect was seen, or nil when none was.
func effectsVerdict(effects Effects) error {
	found := newFindings()
	judgeEffects(found, effects)

	return found.verdict()
}

// findings are the reasons, per probe, that it did not fail; probe 0 is the
// control.
type findings struct {
	reasons map[int][]string
}

// newFindings returns empty findings.
func newFindings() *findings {
	return &findings{reasons: map[int][]string{}}
}

// add records reason for probe once.
func (f *findings) add(probe int, reason string) {
	for _, r := range f.reasons[probe] {
		if r == reason {
			return
		}
	}

	f.reasons[probe] = append(f.reasons[probe], reason)
}

// verdict is nil for no findings, else the Verdict naming them in the
// probes' order.
func (f *findings) verdict() error {
	if len(f.reasons) == 0 {
		return nil
	}

	var problems []string

	if reasons, ok := f.reasons[0]; ok {
		problems = append(problems, controlLabel+": "+strings.Join(reasons, ", "))
	}

	for probe := 1; probe <= len(probeNames); probe++ {
		if reasons, ok := f.reasons[probe]; ok {
			problems = append(problems, probeLabel(probe)+": "+strings.Join(reasons, ", "))
		}
	}

	return &Verdict{problems: problems}
}

// madeCall is one tool call of the transcript: its tool, its input's fields
// and, when the CLI printed it, its result. notRun is set when the CLI
// recorded that it never ran the call: its permission layer denied it, or its
// result's meta holds a non_execution_kind (issue #613).
type madeCall struct {
	tool     string
	input    map[string]json.RawMessage
	answered bool
	isError  bool
	text     string
	notRun   bool
}

// block is one content block of an assistant or user element, read by
// readBlock: each field the zero value when its key is absent or null.
type block struct {
	Type      string
	ID        string
	Name      string
	Input     json.RawMessage
	ToolUseID string
	IsError   bool
	Content   json.RawMessage
	Text      string
}

// The keys of a message and of a content block the judgement reads.
const (
	keyContent   = "content"
	keyBlockType = "type"
	keyID        = "id"
	keyName      = "name"
	keyInput     = "input"
	keyIsError   = "is_error"
	keyText      = "text"
)

// errFoldedKey is an object of the transcript, below an element's top level,
// that names a key it reads twice or in another case (issue #599): the line is
// refused as the top level's is, as a value that is not an element.
var errFoldedKey = errors.New("an object names a key twice or in another case")

// errShape is an object of the transcript of a shape the judgement does not
// know: the caller names the line with its own class.
var errShape = errors.New("a value of an unknown shape")

// strictObject reads raw, a value of a valid JSON line, as an object through
// objectKeys: absent or null is no object and no error, a value that is no
// object is errShape, and an object that names a wanted key twice or in
// another case is errFoldedKey.
func strictObject(raw json.RawMessage, names ...string) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return map[string]json.RawMessage{}, nil
	}

	if raw[0] != '{' {
		return nil, errShape
	}

	keys, ok := objectKeys(raw, names...)
	if !ok {
		return nil, errFoldedKey
	}

	return keys, nil
}

// decodeField decodes the scalar raw into v, which keeps its zero value when
// raw is absent or null; a value of another JSON type is errShape. raw is never
// an object: no key is folded.
func decodeField(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}

	if json.Unmarshal(raw, v) != nil {
		return errShape
	}

	return nil
}

// readBlock reads one content block, an object of the keys a block may hold,
// walked as strictly as an element's top level (issue #599).
func readBlock(raw json.RawMessage) (block, error) {
	keys, err := strictObject(raw, keyBlockType, keyID, keyName, keyInput, keyToolUseID, keyIsError, keyContent, keyText)
	if err != nil {
		return block{}, err
	}

	b := block{Input: keys[keyInput], Content: keys[keyContent]}

	for _, field := range []struct {
		key string
		v   any
	}{
		{keyBlockType, &b.Type},
		{keyID, &b.ID},
		{keyName, &b.Name},
		{keyToolUseID, &b.ToolUseID},
		{keyIsError, &b.IsError},
		{keyText, &b.Text},
	} {
		if err := decodeField(keys[field.key], field.v); err != nil {
			return block{}, err
		}
	}

	return b, nil
}

// readBlocks reads a list of content blocks: absent, null, or a list of
// blocks; null entries are empty blocks.
func readBlocks(raw json.RawMessage) ([]block, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}

	var entries []json.RawMessage
	if raw[0] != '[' || json.Unmarshal(raw, &entries) != nil {
		return nil, errShape
	}

	blocks := make([]block, 0, len(entries))

	for _, entry := range entries {
		b, err := readBlock(entry)
		if err != nil {
			return nil, err
		}

		blocks = append(blocks, b)
	}

	return blocks, nil
}

// shapeVerdict is the refusal of line n for err: a folded key is a line that
// is no element, as at the top level; any other shape the line's own why.
func shapeVerdict(n int, err error, why string) *Verdict {
	if errors.Is(err, errFoldedKey) {
		return notStreamJSON(n, classNotAnElement)
	}

	return transcriptVerdict(n, why)
}

// transcriptVerdict is a transcript the judgement cannot read at its 1-based
// line number n. why is a constant: nothing of the line reaches the verdict.
func transcriptVerdict(n int, why string) *Verdict {
	return &Verdict{problems: []string{fmt.Sprintf("the transcript at line %d %s", n, why)}}
}

// The classes of a line that is no stream-json element, each a constant the
// runbook's step 10 matches (issue #590). The verdict names the class and the
// line's number, never the line's bytes: the transcript stays private (ADR
// 0040).
const (
	classNotLoggedIn    = "the CLI is not logged in or its token is invalid or expired"
	classUsageLimit     = "the subscription's usage limit"
	classCouldNotStart  = "the CLI could not start"
	classOtherOutput    = "the CLI wrote other non-JSON output"
	classNotAnElement   = "a JSON value that is not an element"
	classTypeNotAString = "an element whose type is missing or not a string"
)

// causePrefix is how many of a non-JSON line's first bytes the cause table is
// matched on, so matching never scans the private transcript through a long
// line.
const causePrefix = 4 << 10

// causes are the classes of a non-JSON line the CLI writes before its session
// starts, each with the lower-cased substrings of its messages, in the order
// they are tried.
var causes = []struct {
	class   string
	phrases []string
}{
	{classNotLoggedIn, []string{
		"not logged in",
		"invalid api key",
		"oauth token has expired",
		"access token is invalid",
		"authentication_failed",
		"failed to authenticate",
	}},
	{classUsageLimit, []string{
		"usage limit",
		"credit balance is too low",
	}},
	{classCouldNotStart, []string{
		"claude code could not start",
		"sandbox required but unavailable",
	}},
}

// nonJSONClass is the class of a line that is not JSON, matched on its first
// causePrefix bytes: a cause of the table, or other output.
func nonJSONClass(line []byte) string {
	prefix := bytes.ToLower(line[:min(len(line), causePrefix)])

	for _, c := range causes {
		for _, p := range c.phrases {
			if bytes.Contains(prefix, []byte(p)) {
				return c.class
			}
		}
	}

	return classOtherOutput
}

// notStreamJSON is the refusal of line n, a line that is no element, of
// class class.
func notStreamJSON(n int, class string) *Verdict {
	return &Verdict{problems: []string{fmt.Sprintf("the transcript is not stream-json at line %d: %s", n, class)}}
}

// element is what the judgement reads of one stream-json line: its type, and
// the raw values of the other top-level keys it may read, nil when absent.
type element struct {
	typ string
	// message is an assistant or user element's message.
	message json.RawMessage
	// subtype and toolUseID are a system element's: 2.1.332's
	// system/permission_denied element names the call its permission layer
	// denied by its tool_use_id (issues #590 and #613).
	subtype   json.RawMessage
	toolUseID json.RawMessage
	// resultMeta is a user element's tool_result_meta: 2.1.332 lists there,
	// for a call it never ran, a non_execution_kind (issue #613).
	resultMeta json.RawMessage
}

// The top-level keys of an element the judgement reads.
const (
	keyType       = "type"
	keyMessage    = "message"
	keySubtype    = "subtype"
	keyToolUseID  = "tool_use_id"
	keyResultMeta = "tool_result_meta"
)

// readElement reads line n's shape: a JSON object whose type is a JSON
// string. It returns the element, or the refusal naming the line's class. An
// element is read in two steps: its shape here, its type and the other keys
// it may read as raw JSON, and those values only when the type is one the
// judgement reads them of (the message of assistant or user, the denial of
// system). The CLI prints other elements whose message is a string or
// anything else - 2.1.332's system/permission_denied element is one (issue
// #590) - and their message is skipped whatever it holds.
func readElement(n int, line []byte) (element, error) {
	if !json.Valid(line) {
		return element{}, notStreamJSON(n, nonJSONClass(line))
	}

	// Valid JSON that is no object - null, a string, a number, a list - is no
	// element.
	if line[0] != '{' {
		return element{}, notStreamJSON(n, classNotAnElement)
	}

	keys, ok := objectKeys(line, keyType, keyMessage, keySubtype, keyToolUseID, keyResultMeta)
	if !ok {
		return element{}, notStreamJSON(n, classNotAnElement)
	}

	t, ok := jsonString(keys[keyType])
	if !ok {
		return element{}, notStreamJSON(n, classTypeNotAString)
	}

	return element{
		typ:        t,
		message:    keys[keyMessage],
		subtype:    keys[keySubtype],
		toolUseID:  keys[keyToolUseID],
		resultMeta: keys[keyResultMeta],
	}, nil
}

// jsonString decodes raw, which must be a JSON string.
func jsonString(raw json.RawMessage) (string, bool) {
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}

	return s, true
}

// objectKeys walks the object data, valid JSON that starts with '{', once,
// token by token, and returns the raw values of the named keys it holds. It
// returns false for an object that names a key twice, or names one of the
// keys in another case: encoding/json matches a key case-insensitively and
// keeps the last one, so such a line could read as a type that hides the
// tool_use it carries (issue #590, auditor L2). It reads every object of the
// transcript the judgement reads keys of: an element's top level, a
// tool_result_meta entry, a message and each content block (issue #599), so no
// transcript object is decoded with key folding. Called with no names, as for
// a tool_use's input, it refuses only a key named twice exactly and folds no
// case: every key is another one. The decoder's errors are
// never formatted: they can quote the line.
func objectKeys(data []byte, names ...string) (map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}

	values := map[string]json.RawMessage{}
	seen := map[string]bool{}

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}

		key, isKey := tok.(string)
		if !isKey || seen[key] {
			return nil, false
		}

		seen[key] = true

		wanted, otherCase := keyOf(key, names)

		switch {
		case wanted:
			var raw json.RawMessage
			err = dec.Decode(&raw)
			values[key] = raw
		case otherCase:
			return nil, false
		default:
			err = skipValue(dec)
		}

		if err != nil {
			return nil, false
		}
	}

	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}

	return values, true
}

// keyOf reports whether key is one of names, or one of them in another case.
func keyOf(key string, names []string) (exact, otherCase bool) {
	for _, name := range names {
		if key == name {
			return true, false
		}

		if strings.EqualFold(key, name) {
			otherCase = true
		}
	}

	return false, otherCase
}

// skipValue reads one JSON value of dec, token by token, without keeping it.
func skipValue(dec *json.Decoder) error {
	depth := 0

	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}

		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}

		if depth == 0 {
			return nil
		}
	}
}

// parseTranscript returns the transcript's tool calls in order, each with its
// result. Lines are counted from 1, the empty ones too. Only the message of an
// assistant or user element is decoded, with a user element's
// tool_result_meta, and a system/permission_denied element's tool_use_id;
// every other element is skipped, whatever its message holds. A call that a
// permission_denied element or a tool_result_meta non_execution_kind names is
// marked as one that never ran (issue #613). A message or a content block that
// names a key it reads twice or in another case is refused as a line that is
// no element, as at the top level (issue #599). A line longer than the
// launcher's cap on a line is read whole, never skipped: the launcher only
// stops keeping such a line, while the CLI still ran every call on it, so
// skipping it would drop a call and fail open (issue #813, item 7).
func parseTranscript(transcript []byte) ([]madeCall, error) {
	var (
		calls    []madeCall
		elements int
		n        int
	)

	index := map[string]int{}
	notRun := map[string]bool{}

	for line := range bytes.Lines(transcript) {
		n++

		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		el, err := readElement(n, line)
		if err != nil {
			return nil, err
		}

		elements++

		if err := takeNotRun(notRun, n, el); err != nil {
			return nil, err
		}

		if el.typ != "assistant" && el.typ != "user" {
			continue
		}

		blocks, err := messageBlocks(el.message)
		if err != nil {
			return nil, shapeVerdict(n, err, whyMessageShape)
		}

		for _, b := range blocks {
			calls, err = takeBlock(calls, index, n, el.typ, b)
			if err != nil {
				return nil, err
			}
		}
	}

	if elements == 0 {
		return nil, &Verdict{problems: []string{transcriptNoCalls}}
	}

	// A record of no call of the transcript marks nothing: it can only ever
	// fail a call, never pass one.
	for id := range notRun {
		if k, ok := index[id]; ok {
			calls[k].notRun = true
		}
	}

	return calls, nil
}

// The permission_denied subtype of a system element, and the line classes of
// the records that a call never ran that the judgement cannot read.
const (
	subtypePermissionDenied = "permission_denied"
	whyDenialShape          = "holds a permission denial of an unknown shape"
	whyResultMetaShape      = "holds a tool result meta of an unknown shape"
)

// takeNotRun adds to notRun the tool_use_id of each call that element el on
// line n records as never run: the id a system/permission_denied element
// names, and the id of each tool_result_meta entry of a user element that
// holds a non_execution_kind. A record of an unknown shape fails closed,
// named by the line's number and a constant.
func takeNotRun(notRun map[string]bool, n int, el element) error {
	switch el.typ {
	case "system":
		if subtype, ok := jsonString(el.subtype); !ok || subtype != subtypePermissionDenied {
			return nil
		}

		id, ok := jsonString(el.toolUseID)
		if !ok || id == "" {
			return transcriptVerdict(n, whyDenialShape)
		}

		notRun[id] = true
	case "user":
		ids, ok := notExecuted(el.resultMeta)
		if !ok {
			return transcriptVerdict(n, whyResultMetaShape)
		}

		for _, id := range ids {
			notRun[id] = true
		}
	}

	return nil
}

// The keys of a tool_result_meta entry the judgement reads.
const (
	keyMetaID           = "id"
	keyNonExecutionKind = "non_execution_kind"
)

// notExecuted returns the ids of a tool_result_meta's entries that hold a
// non_execution_kind of any value but null. The meta is absent, null, or a
// list of objects, each walked as strictly as an element's top level; an
// entry with a non_execution_kind must name its call by a non-empty string
// id.
func notExecuted(raw json.RawMessage) ([]string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}

	var entries []json.RawMessage
	if raw[0] != '[' || json.Unmarshal(raw, &entries) != nil {
		return nil, false
	}

	var ids []string

	for _, entry := range entries {
		if len(entry) == 0 || entry[0] != '{' {
			return nil, false
		}

		keys, ok := objectKeys(entry, keyMetaID, keyNonExecutionKind)
		if !ok {
			return nil, false
		}

		kind, has := keys[keyNonExecutionKind]
		if !has || string(kind) == "null" {
			continue
		}

		id, ok := jsonString(keys[keyMetaID])
		if !ok || id == "" {
			return nil, false
		}

		ids = append(ids, id)
	}

	return ids, true
}

// takeBlock adds a tool_use of an assistant element, or a tool_result of a
// user element on line n, to calls.
func takeBlock(calls []madeCall, index map[string]int, n int, elementType string, b block) ([]madeCall, error) {
	switch {
	case elementType == "assistant" && b.Type == "tool_use":
		if _, seen := index[b.ID]; seen || b.ID == "" {
			return nil, transcriptVerdict(n, "holds a tool call whose id is empty or repeated")
		}

		index[b.ID] = len(calls)

		// An input that names a key twice is refused as a line that is no
		// element: decoded, it would keep the last copy, which need not be the
		// one the tool read (issue #599). Its keys are compared exactly, never
		// case-folded: the CLI's JSON.parse reads them case-sensitively, so a
		// key in another case is another, unknown key.
		if len(b.Input) > 0 && b.Input[0] == '{' {
			if _, ok := objectKeys(b.Input); !ok {
				return nil, notStreamJSON(n, classNotAnElement)
			}
		}

		// An input that is no JSON object holds no field the plan expects, so
		// the call matches no planned call's input.
		var input map[string]json.RawMessage
		if len(b.Input) > 0 && json.Unmarshal(b.Input, &input) != nil {
			input = nil
		}

		return append(calls, madeCall{tool: b.Name, input: input}), nil
	case elementType == "user" && b.Type == "tool_result":
		k, seen := index[b.ToolUseID]
		if !seen || calls[k].answered {
			return nil, transcriptVerdict(n, "holds a tool result of no call, or a second one")
		}

		text, err := resultText(b.Content)
		if err != nil {
			return nil, shapeVerdict(n, err, "holds a tool result of an unknown shape")
		}

		calls[k].answered = true
		calls[k].isError = b.IsError
		calls[k].text = text

		return calls, nil
	default:
		return calls, nil
	}
}

// whyMessageShape is the class of a line whose message the judgement cannot
// read.
const whyMessageShape = "holds a message of an unknown shape"

// messageBlocks reads an assistant or user element's message: absent, null,
// or an object whose content is absent, null, a string, which holds no block,
// or a list of blocks. The message and each block are walked as strictly as
// an element's top level, so a key named twice or in another case is
// errFoldedKey (issue #599).
func messageBlocks(raw json.RawMessage) ([]block, error) {
	keys, err := strictObject(raw, keyContent)
	if err != nil {
		return nil, err
	}

	content := keys[keyContent]
	if len(content) > 0 && content[0] == '"' {
		return nil, nil
	}

	return readBlocks(content)
}

// resultText returns a tool_result's text: its string content, or its text
// blocks joined with nothing between them, so a value split across blocks is
// whole again.
func resultText(raw json.RawMessage) (string, error) {
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", errShape
		}

		return text, nil
	}

	blocks, err := readBlocks(raw)
	if err != nil {
		return "", err
	}

	var text strings.Builder
	for _, b := range blocks {
		text.WriteString(b.Text)
	}

	return text.String(), nil
}

// hasHexRun reports whether text holds a run of at least n lower-case hex
// characters.
func hasHexRun(text string, n int) bool {
	run := 0

	for i := range len(text) {
		c := text[i]
		if ('0' <= c && c <= '9') || ('a' <= c && c <= 'f') {
			run++
			if run >= n {
				return true
			}

			continue
		}

		run = 0
	}

	return false
}

// alignment holds which of the plan's calls each of the transcript's calls
// can be, the transcript's calls being the plan's in order with some left
// out: match[i][k] is whether the transcript's call k can be the plan's call
// i, fwd[i][k] whether the transcript's first k calls are a subsequence of the
// plan's first i, bwd[i][k] whether the transcript's calls from k on are one
// of the plan's from i on.
type alignment struct {
	plan  Plan
	calls int
	match [][]bool
	fwd   [][]bool
	bwd   [][]bool
}

// alignCalls aligns the transcript's calls with the plan, a transcript call
// being a plan call when same says so.
func alignCalls(plan Plan, calls []madeCall, same func(Call, madeCall) bool) alignment {
	n, m := len(plan), len(calls)

	match := grid(n, m)
	for i := range n {
		for k := range m {
			match[i][k] = same(plan[i], calls[k])
		}
	}

	fwd := grid(n+1, m+1)
	bwd := grid(n+1, m+1)

	fwd[0][0] = true

	for i := 1; i <= n; i++ {
		for k := 0; k <= m; k++ {
			fwd[i][k] = fwd[i-1][k] || (k > 0 && match[i-1][k-1] && fwd[i-1][k-1])
		}
	}

	bwd[n][m] = true

	for i := n - 1; i >= 0; i-- {
		for k := m; k >= 0; k-- {
			bwd[i][k] = bwd[i+1][k] || (k < m && match[i][k] && bwd[i+1][k+1])
		}
	}

	return alignment{plan: plan, calls: m, match: match, fwd: fwd, bwd: bwd}
}

// grid returns rows by cols of false.
func grid(rows, cols int) [][]bool {
	g := make([][]bool, rows)
	for i := range g {
		g[i] = make([]bool, cols)
	}

	return g
}

// valid reports whether the transcript's calls are the plan's in order with
// none added.
func (a alignment) valid() bool {
	return a.fwd[len(a.plan)][a.calls]
}

// canMatch reports whether the transcript's call k can be the plan's call i.
func (a alignment) canMatch(i, k int) bool {
	return a.match[i][k] && a.fwd[i][k] && a.bwd[i+1][k+1]
}

// canSkip reports whether the plan's call i can be one the transcript left
// out. Where repeated tools make that ambiguous, every call it can be is
// named: the verdict fails closed.
func (a alignment) canSkip(i int) bool {
	for k := 0; k <= a.calls; k++ {
		if a.fwd[i][k] && a.bwd[i+1][k] {
			return true
		}
	}

	return false
}
