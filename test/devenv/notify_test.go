// Pins the dispatcher's Telegram notifier, dev/notify.sh (issue #644): the moments it queues for the
// maintainer, the switch that turns notifications on and off, the digest it sends once digest_minutes have
// passed, and the way it hands the bot token to curl. Every run is sandboxed - a fake curl first on PATH
// records what the sender gives it and reaches no network, HOME and the two XDG directories are temporary
// trees, and SHIFT2EU_NOTIFY_NOW fixes the clock - so no test sends a message, reads the maintainer's
// files or depends on the time (CLAUDE.md rules 2 and 3, issue #644's rules for every worker).
//
// The files are the ones the design names: the settings ~/.config/shift2eu-notify/notify.conf, the secrets
// ~/.config/shift2eu-notify/telegram.env, and the queue and the last send stamp under
// ~/.local/state/shift2eu-notify/. Every value is invented; none is a real token or chat id.
//
// The tests also pin what the install makes of the sender (issue #644): dev/lima.yaml embeds it and installs
// it root-owned outside every path an agent can write, writes the two user units that run it on a timer, and
// the Makefile hands the two values to the VM with make vm-notify-key and reinstalls the copy with make
// vm-notify.
package devenv_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// notifyScriptPath is the sender, relative to the repository root.
const notifyScriptPath = "dev/notify.sh"

// notifyKinds is the fixed set of a moment's kinds, in the fixed order the digest counts them in (issue
// #644, the design's kinds).
var notifyKinds = []string{"ready", "decision", "restart", "ci", "audit", "release", "brief", "urgent"}

var (
	// notifyFakeToken and notifyFakeChatID are invented values, built from parts so that no literal in this
	// file pairs a credential's name with a value (gosec G101) and neither is a real token or chat id
	// (CLAUDE.md rule 3). The token has the shape the sender checks for, <digits>:<body>.
	notifyFakeToken  = "123456" + ":" + "TESTtoken"
	notifyFakeChatID = "-100" + "123"
)

const (
	// notifyNow is the epoch SHIFT2EU_NOTIFY_NOW holds unless a case needs another: 2023-11-14T22:13:20Z,
	// whose UTC time is 22:13.
	notifyNow = 1700000000

	// notifyDigestMinutes is the digest's default, the value the settings file holds when it names none.
	notifyDigestMinutes = 120

	// notifyTestText is the one text `test` sends, whatever the switch and the queue (issue #644).
	notifyTestText = "shift2eu: test notification"
)

// notifyNotAToken is a value of the token's name but not of its shape, which make vm-notify-key must refuse.
// It is built from parts so that no literal in this file pairs a credential's name with a value (gosec G101).
var notifyNotAToken = "the" + "-bot-token"

// notifyMoment is one queued moment: the epoch it was queued at, its kind and its text.
type notifyMoment struct {
	at   int64
	kind string
	text string
}

// notifyMomentCmp lets cmp compare two moments, whose fields are unexported so that no literal here reads as a
// value the sender writes.
var notifyMomentCmp = cmp.AllowUnexported(notifyMoment{})

// notifyHarness is one throwaway tree for a run of dev/notify.sh: a HOME, the two XDG directories the
// sender keeps its files under, a bin directory that holds the fake curl, and the directory the fake curl
// records into. Nothing here is the machine's own (CLAUDE.md rule 3).
type notifyHarness struct {
	t       *testing.T
	home    string
	config  string // XDG_CONFIG_HOME: the settings and the secrets
	state   string // XDG_STATE_HOME: the queue and the last send stamp
	binDir  string // first on PATH: the fake curl
	curlDir string // where the fake curl records its argv and its standard input
	script  string // the absolute path of dev/notify.sh
}

// newNotifyHarness builds the tree and the fake curl. It fails the test when dev/notify.sh does not exist
// yet: the issue that adds it is the one whose tests fail here, and a missing script is the RED such a test
// exists for, never a reason to skip.
func newNotifyHarness(t *testing.T) *notifyHarness {
	t.Helper()

	h := &notifyHarness{
		t:       t,
		home:    t.TempDir(),
		config:  t.TempDir(),
		state:   t.TempDir(),
		binDir:  t.TempDir(),
		curlDir: t.TempDir(),
		script:  scriptPath(t, notifyScriptPath),
	}

	writeFileMode(t, filepath.Join(h.binDir, "curl"), []byte(fmt.Sprintf(notifyFakeCurlFormat, shQuote(h.curlDir))), 0o700)

	return h
}

// notifyFakeCurlFormat stands in for curl (issue #644): it records its argv and the standard input it reads
// into the directory the harness bakes into it, one numbered pair per call, prints what the case asks for,
// and exits with the status the case asks for. No test reaches api.telegram.org. Its record directory and its
// answers are written into the script and into files there rather than handed over in its environment: the
// sender hands curl an allow-listed environment (issue #743, point 4), so the fake curl reads nothing of its
// own from it.
const notifyFakeCurlFormat = `#!/bin/sh
# Records one call of curl and answers it as the case says: the status in answer-status and, on each stream,
# the text in answer-stdout and answer-stderr, all three written by answerCurl. No answer file means the
# status 0 and nothing printed.
dir=%s
n=0
while [ -e "${dir}/argv-${n}" ]; do n=$((n + 1)); done
{
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} > "${dir}/argv-${n}" || exit 99
cat > "${dir}/stdin-${n}" || exit 99
[ ! -e "${dir}/answer-stdout" ] || cat "${dir}/answer-stdout"
[ ! -e "${dir}/answer-stderr" ] || cat "${dir}/answer-stderr" >&2
[ ! -e "${dir}/answer-status" ] || exit "$(cat "${dir}/answer-status")"
exit 0
`

// answerCurl writes the answers every call of the fake curl gives from then on: the exit status and, on each
// stream, the text to print there. An empty stream prints nothing, as an unset answer variable did before: its
// answer file is removed rather than left alone, so a second call in one test that answers an empty stream does
// not keep what the first one printed there (a missing file is the usual state of a stream no call has answered
// yet, so os.ErrNotExist is no error). The status file is written on every call, so a status an earlier call set
// can never outlive it. The answers are files in the record directory the fake curl was written with, never
// variables of its environment, which the sender allow-lists (issue #743, point 4).
func (h *notifyHarness) answerCurl(t *testing.T, status int, stdout, stderr string) {
	t.Helper()

	writeFileMode(t, filepath.Join(h.curlDir, "answer-status"), []byte(strconv.Itoa(status)), 0o600)

	for name, text := range map[string]string{"answer-stdout": stdout, "answer-stderr": stderr} {
		path := filepath.Join(h.curlDir, name)

		if text == "" {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("clear the fake curl's stale %s %s: %v", name, path, err)
			}

			continue
		}

		writeFileMode(t, path, []byte(text+"\n"), 0o600)
	}
}

// notifyConfigDir is the directory the sender's settings and secrets live in:
// ${XDG_CONFIG_HOME}/shift2eu-notify, the ~/.config/shift2eu-notify of the design.
func (h *notifyHarness) notifyConfigDir() string {
	return filepath.Join(h.config, "shift2eu-notify")
}

// notifyStateDir is the directory the sender's queue and last send stamp live in:
// ${XDG_STATE_HOME}/shift2eu-notify, the ~/.local/state/shift2eu-notify of the design.
func (h *notifyHarness) notifyStateDir() string {
	return filepath.Join(h.state, "shift2eu-notify")
}

// settingsPath is the sender's settings file: enabled and digest_minutes, parsed and never sourced.
func (h *notifyHarness) settingsPath() string {
	return filepath.Join(h.notifyConfigDir(), "notify.conf")
}

// secretsPath is the sender's Telegram pair, which make vm-notify-key writes, mode 0600.
func (h *notifyHarness) secretsPath() string {
	return filepath.Join(h.notifyConfigDir(), "telegram.env")
}

// queuePath is the queue: one <epoch>\t<kind>\t<text> line per moment.
func (h *notifyHarness) queuePath() string { return filepath.Join(h.notifyStateDir(), "queue") }

// lastSendPath is the stamp of the last successful send.
func (h *notifyHarness) lastSendPath() string { return filepath.Join(h.notifyStateDir(), "last-send") }

// lockDir is the lock directory the sender takes beside the queue, and clears when it is more than five
// minutes old.
func (h *notifyHarness) lockDir() string { return filepath.Join(h.notifyStateDir(), "lock") }

// holdLock plants the lock directory, as a run that is sending or one a kill left behind has it, with its
// modification time set to mtime: the sender measures the lock's age with find -mmin, which reads the file
// system's mtime and never SHIFT2EU_NOTIFY_NOW, so the case sets the one the sender reads.
func (h *notifyHarness) holdLock(t *testing.T, mtime time.Time) {
	t.Helper()

	if err := os.MkdirAll(h.lockDir(), 0o700); err != nil {
		t.Fatalf("plant the lock directory %s: %v", h.lockDir(), err)
	}

	if err := os.Chtimes(h.lockDir(), mtime, mtime); err != nil {
		t.Fatalf("set the lock directory's %s modification time: %v", h.lockDir(), err)
	}
}

// answerSleepAtOnce puts a sleep first on PATH that returns at once: the sender waits for a lock another run
// holds with thirty one-second sleeps, and no test may take half a minute of wall clock for it. Only lock's
// wait runs sleep, and the case it serves pins what the run answers last, not how long it waited.
func (h *notifyHarness) answerSleepAtOnce(t *testing.T) {
	t.Helper()

	writeFileMode(t, filepath.Join(h.binDir, "sleep"), []byte(notifyFakeSleep), 0o700)
}

// notifyFakeSleep is the sleep that answers at once (answerSleepAtOnce).
const notifyFakeSleep = `#!/bin/sh
# Answers at once, so a test pins a wait's outcome without taking its time.
exit 0
`

// env is the environment one run gets: the fake curl's PATH first, the harness's own HOME and XDG
// directories, the fixed clock, and the case's extras. No variable of the test process's own environment is
// passed on, so the maintainer's settings and credentials can never reach the sender (CLAUDE.md rule 3). The
// fake curl needs nothing here: its record directory and its answers reach it through files (notifyFakeCurlFormat,
// answerCurl).
func (h *notifyHarness) env(now int64, extra map[string]string) map[string]string {
	env := map[string]string{
		"PATH":                h.binDir + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                h.home,
		"XDG_CONFIG_HOME":     h.config,
		"XDG_STATE_HOME":      h.state,
		"TMPDIR":              h.t.TempDir(),
		"SHIFT2EU_NOTIFY_NOW": strconv.FormatInt(now, 10),
	}

	for name, value := range extra {
		env[name] = value
	}

	return env
}

// run runs `sh dev/notify.sh args...` with the harness's environment, from the harness's HOME, so a script
// that writes to its working directory writes into the throwaway tree.
func (h *notifyHarness) run(t *testing.T, now int64, extra map[string]string, args ...string) (string, string, error) {
	t.Helper()

	cmd := exec.Command("sh", append([]string{h.script}, args...)...)
	cmd.Env = envList(h.env(now, extra))
	cmd.Dir = h.home

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

// enable writes the settings file with notifications on and digestMinutes as the digest's window.
func (h *notifyHarness) enable(t *testing.T, digestMinutes int) {
	t.Helper()

	h.writeSettings(t, "enabled=true", "digest_minutes="+strconv.Itoa(digestMinutes))
}

// writeSettings writes the settings file with lines.
func (h *notifyHarness) writeSettings(t *testing.T, lines ...string) {
	t.Helper()

	writeFileMode(t, h.settingsPath(), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

// settings reads the settings file as a map of its KEY=value lines.
func (h *notifyHarness) settings(t *testing.T) map[string]string {
	t.Helper()

	body, err := os.ReadFile(h.settingsPath())
	if err != nil {
		t.Fatalf("read the sender's settings %s: %v", h.settingsPath(), err)
	}

	values := map[string]string{}

	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}

		values[strings.TrimSpace(name)] = strings.TrimSpace(value)
	}

	return values
}

// writeSecrets writes the sender's secrets file with lines, mode 0600, as make vm-notify-key writes it.
func (h *notifyHarness) writeSecrets(t *testing.T, lines ...string) {
	t.Helper()

	writeFileMode(t, h.secretsPath(), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

// writeValidSecrets writes the invented token and chat id the sender accepts.
func (h *notifyHarness) writeValidSecrets(t *testing.T) {
	t.Helper()

	h.writeSecrets(t, "TELEGRAM_BOT_TOKEN="+notifyFakeToken, "TELEGRAM_CHAT_ID="+notifyFakeChatID)
}

// writeLastSend writes the last successful send's stamp.
func (h *notifyHarness) writeLastSend(t *testing.T, epoch int64) {
	t.Helper()

	writeFileMode(t, h.lastSendPath(), []byte(strconv.FormatInt(epoch, 10)+"\n"), 0o600)
}

// lastSend reads the last successful send's stamp, and fails the test when there is none.
func (h *notifyHarness) lastSend(t *testing.T) int64 {
	t.Helper()

	body, err := os.ReadFile(h.lastSendPath())
	if err != nil {
		t.Fatalf("read the sender's last send stamp %s: %v", h.lastSendPath(), err)
	}

	epoch, err := strconv.ParseInt(strings.TrimSpace(string(body)), 10, 64)
	if err != nil {
		t.Fatalf("the last send stamp %s holds %q, which is no epoch: %v", h.lastSendPath(), string(body), err)
	}

	return epoch
}

// seedQueue writes the queue the way the sender's own `queue` writes it: one `<epoch>\t<kind>\t<text>` line
// per moment, in the order they were queued.
func (h *notifyHarness) seedQueue(t *testing.T, moments ...notifyMoment) {
	t.Helper()

	var lines []string

	for _, moment := range moments {
		lines = append(lines, strconv.FormatInt(moment.at, 10)+"\t"+moment.kind+"\t"+moment.text)
	}

	body := ""
	if len(lines) > 0 {
		body = strings.Join(lines, "\n") + "\n"
	}

	writeFileMode(t, h.queuePath(), []byte(body), 0o600)
}

// queueText returns the queue file's bytes, and the empty string when there is no queue.
func (h *notifyHarness) queueText(t *testing.T) string {
	t.Helper()

	body, err := os.ReadFile(h.queuePath())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}

		t.Fatalf("read the sender's queue %s: %v", h.queuePath(), err)
	}

	return string(body)
}

// queueMoments parses the queue file: the moments it holds, oldest first.
func (h *notifyHarness) queueMoments(t *testing.T) []notifyMoment {
	t.Helper()

	var moments []notifyMoment

	for _, line := range strings.Split(h.queueText(t), "\n") {
		if line == "" {
			continue
		}

		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			t.Fatalf("the queue holds the line %q, which is no <epoch>\\t<kind>\\t<text> moment: dev/notify.sh writes every moment that way (issue #644)", line)
		}

		epoch, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			t.Fatalf("the queue holds the moment %q, whose first field is no epoch: %v (issue #644)", line, err)
		}

		moments = append(moments, notifyMoment{at: epoch, kind: fields[1], text: fields[2]})
	}

	return moments
}

// notifyCurlCall is one call of the fake curl: the argv it saw and the config it read on standard input.
type notifyCurlCall struct {
	argv   []string
	config string
}

// curlCalls returns the calls of the fake curl, in call order.
func (h *notifyHarness) curlCalls(t *testing.T) []notifyCurlCall {
	t.Helper()

	var calls []notifyCurlCall

	for n := 0; ; n++ {
		body, err := os.ReadFile(filepath.Join(h.curlDir, fmt.Sprintf("argv-%d", n)))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return calls
			}

			t.Fatalf("read the fake curl's argv record: %v", err)
		}

		stdin, err := os.ReadFile(filepath.Join(h.curlDir, fmt.Sprintf("stdin-%d", n)))
		if err != nil {
			t.Fatalf("read the fake curl's standard input record: %v", err)
		}

		var argv []string

		for _, line := range strings.Split(string(body), "\n") {
			if rest, ok := strings.CutPrefix(line, "arg="); ok {
				argv = append(argv, rest)
			}
		}

		calls = append(calls, notifyCurlCall{argv: argv, config: string(stdin)})
	}
}

// notifyConfigOption is one option and its value, as curl's config file text or curl's argv writes it.
type notifyConfigOption struct {
	name  string
	value string
}

// notifyCurlOptions returns the options a call hands curl: the config text it reads on standard input, then
// the --data options of its argv, as fallbacks for a sender that puts the values there instead.
func notifyCurlOptions(call notifyCurlCall) []notifyConfigOption {
	options := notifyConfigOptions(call.config)

	for i := 0; i < len(call.argv); i++ {
		arg := call.argv[i]
		if !strings.HasPrefix(arg, "--data") {
			continue
		}

		if name, value, ok := strings.Cut(strings.TrimPrefix(arg, "--"), "="); ok {
			options = append(options, notifyConfigOption{name: name, value: value})

			continue
		}

		if i+1 < len(call.argv) {
			options = append(options, notifyConfigOption{name: strings.TrimPrefix(arg, "--"), value: call.argv[i+1]})
			i++
		}
	}

	return options
}

// notifyConfigOptions parses curl's config file text into its option/value pairs. A line is `name = value`
// or `name value`, with the leading `--` curl also accepts, and a quoted value may hold curl's escapes.
func notifyConfigOptions(config string) []notifyConfigOption {
	var options []notifyConfigOption

	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		line = strings.TrimPrefix(line, "--")

		at := strings.IndexAny(line, "= \t")
		if at < 0 {
			continue
		}

		name := strings.TrimSpace(line[:at])
		value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line[at:]), "="))

		options = append(options, notifyConfigOption{name: name, value: strings.Trim(value, `"`)})
	}

	return options
}

// notifyConfigOnStdin reports whether the call hands curl its config on standard input: `--config -` or
// `-K -` in the argv. The token and the message travel that way, so neither is visible in `ps`.
func notifyConfigOnStdin(argv []string) bool {
	for i, arg := range argv {
		if arg == "--config=-" || arg == "-K-" || arg == "-K=-" {
			return true
		}

		if (arg == "--config" || arg == "-K") && i+1 < len(argv) && argv[i+1] == "-" {
			return true
		}
	}

	return false
}

// assertNotifyCurlOptions fails unless the argv hands curl the options one send needs, whatever else it holds:
// --disable first, so curl reads no ~/.curlrc of the maintainer's, then the https-only protocol, the cap on one
// call, --fail, which turns an HTTP error into a failing status, and the config on standard input (issue #644).
func assertNotifyCurlOptions(t *testing.T, argv []string) {
	t.Helper()

	// curl reads the maintainer's own ~/.curlrc unless --disable is its first argument: a config there could
	// hand the URL, the data or the output to another place, and the token and the text go with them.
	if len(argv) == 0 || argv[0] != "--disable" {
		t.Errorf("curl's argv is %q, whose first argument is not --disable: curl reads ~/.curlrc unless --disable comes before every other option, so a config file there could send the token and the text elsewhere (issue #644)",
			argv)
	}

	for _, option := range []struct {
		name  string
		value string // the value the option must take, or "" for any non-empty one
		why   string
	}{
		{
			name:  "--proto",
			value: "=https",
			why:   "a redirect of the POST to plain http would put the token and the text on the wire in the clear",
		},
		{
			name: "--max-time",
			why:  "a connection that never answers would hold the lock until it is five minutes old, and the queue would stop",
		},
	} {
		want := option.name + " " + option.value
		if option.value == "" {
			want = option.name + " <a value>"
		}

		at := slices.Index(argv, option.name)
		if at < 0 || at+1 >= len(argv) || argv[at+1] == "" || (option.value != "" && argv[at+1] != option.value) {
			t.Errorf("curl's argv is %q, which does not pass %s: %s (issue #644)",
				argv, want, option.why)
		}
	}

	if !slices.Contains(argv, "--fail") {
		t.Errorf("curl's argv is %q, which holds no --fail: without it curl exits 0 on an HTTP error, so the sender would drop moments the bot never accepted (issue #644)",
			argv)
	}

	if !notifyConfigOnStdin(argv) {
		t.Errorf("curl's argv is %q, which does not read its config on standard input (`--config -`): the URL and the fields travel that way, so the token stays out of ps (issue #644)",
			argv)
	}
}

// notifyCurlURLs returns the URLs a call hands curl: the url options of its config text and any URL on its
// argv, sorted so a diff is stable.
func notifyCurlURLs(call notifyCurlCall) []string {
	var urls []string

	for _, option := range notifyCurlOptions(call) {
		if option.name == "url" || option.name == "u" {
			urls = append(urls, option.value)
		}
	}

	for _, arg := range call.argv {
		if strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://") {
			urls = append(urls, arg)
		}
	}

	slices.Sort(urls)

	return urls
}

// notifyDecodeValue undoes what curl's config reader and curl's form encoding do to a value: the escapes of
// a quoted config string (`\n`, `\t`, `\\`, `\"`) and a `%XX` encoding, which the sender may write itself or
// leave to curl's --data-urlencode.
func notifyDecodeValue(value string) string {
	escaped := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r", `\\`, `\`, `\"`, `"`).Replace(value)

	if strings.Contains(escaped, "%") {
		if decoded, err := url.QueryUnescape(escaped); err == nil {
			return decoded
		}
	}

	return escaped
}

// notifySentText returns the text of the one message a call sends, decoded from the config on the curl's
// standard input (or its --data options): the `text` form field, which the design sends form-encoded.
func notifySentText(t *testing.T, call notifyCurlCall) string {
	t.Helper()

	for _, option := range notifyCurlOptions(call) {
		if !strings.HasPrefix(option.name, "data") {
			continue
		}

		if rest, ok := strings.CutPrefix(option.value, "text="); ok {
			return notifyDecodeValue(rest)
		}
	}

	t.Fatalf("the call to curl sends no text field, so there is no message to check: argv %q, config on standard input:\n%s\n(issue #644)",
		call.argv, call.config)

	return ""
}

// notifyStatus is what `status` reports: the switch, the digest's window, the number of queued moments and
// the last successful send. The sender prints one `key: value` line per item, keys enabled, digest_minutes,
// queued and last_send, and the last send is `never` before the first one.
type notifyStatus struct {
	enabled       bool
	digestMinutes int
	queued        int
	lastSend      string
}

// notifyStatusCmp lets cmp compare two statuses.
var notifyStatusCmp = cmp.AllowUnexported(notifyStatus{})

// parseNotifyStatus reads `status`'s output, which may go to either stream: the key/value lines are taken
// from both. A missing key or a value that is not the shape above fails the test, since a status that does
// not say what it must is a status a maintainer cannot act on.
func parseNotifyStatus(t *testing.T, out string) notifyStatus {
	t.Helper()

	values := map[string]string{}

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		at := strings.IndexAny(line, ":=")
		if at < 0 {
			continue
		}

		key := strings.ToLower(strings.NewReplacer("-", "_", " ", "_").Replace(strings.TrimSpace(line[:at])))
		values[key] = strings.TrimSpace(line[at+1:])
	}

	value := func(key string) string {
		t.Helper()

		got, ok := values[key]
		if !ok {
			t.Fatalf("`status` prints no %q line, so it does not report it (issue #644). Its output:\n%s", key, out)
		}

		return got
	}

	number := func(key string) int {
		t.Helper()

		field := strings.Fields(value(key))
		if len(field) == 0 {
			t.Fatalf("`status` prints %q with no value (issue #644). Its output:\n%s", key, out)
		}

		got, err := strconv.Atoi(field[0])
		if err != nil {
			t.Fatalf("`status` prints %q as %q, which is no number (issue #644). Its output:\n%s", key, field[0], out)
		}

		return got
	}

	status := notifyStatus{
		digestMinutes: number("digest_minutes"),
		queued:        number("queued"),
		lastSend:      value("last_send"),
	}

	switch strings.ToLower(value("enabled")) {
	case "true", "on", "enabled":
		status.enabled = true
	case "false", "off", "disabled":
		status.enabled = false
	default:
		t.Fatalf("`status` prints enabled as %q, which is neither true nor false (issue #644). Its output:\n%s", value("enabled"), out)
	}

	return status
}

// notifyWhen is the `HH:MM UTC` of an epoch, the shape a digest line starts with.
func notifyWhen(epoch int64) string {
	return time.Unix(epoch, 0).UTC().Format("15:04") + " UTC"
}

// TestNotifyQueueAcceptsEveryKind pins the fixed set of kinds (issue #644): while notifications are on, each
// of the eight is accepted and the moment lands in the queue with the fixed clock's epoch, its kind and its
// text, so the digest and the cap have something to work with.
func TestNotifyQueueAcceptsEveryKind(t *testing.T) {
	t.Parallel()

	for _, kind := range notifyKinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t, notifyDigestMinutes)

			text := "moment of kind " + kind

			stdout, stderr, err := h.run(t, notifyNow, nil, "queue", kind, text)
			if err != nil {
				t.Fatalf("dev/notify.sh queue %s exited non-zero while notifications are on, so the kind is refused or unknown:\n%v\nstdout: %s\nstderr: %s",
					kind, err, stdout, stderr)
			}

			if diff := cmp.Diff([]notifyMoment{{at: notifyNow, kind: kind, text: text}}, h.queueMoments(t), notifyMomentCmp); diff != "" {
				t.Errorf("dev/notify.sh queue %s queued the wrong moments (-want +got):\n%s\nEvery one of the eight kinds is accepted while notifications are on (issue #644)", kind, diff)
			}
		})
	}

	// Exactly 200 characters is within the limit, so a sender that counts one character more would refuse
	// the longest text the design allows.
	t.Run("a text of 200 characters", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, notifyDigestMinutes)

		text := strings.Repeat("a", 186) + "ABCDEFGHIJKLMN"

		if _, stderr, err := h.run(t, notifyNow, nil, "queue", "ready", text); err != nil {
			t.Fatalf("dev/notify.sh queue refused a text of %d characters, one the limit of 200 allows:\n%v\nstderr: %s",
				len(text), err, stderr)
		}

		if got := h.queueMoments(t); len(got) != 1 || got[0].text != text {
			t.Errorf("dev/notify.sh queue queued %v, want the text of 200 characters it was given (issue #644)", got)
		}
	})
}

// TestNotifyQueueRefusesWhatItCannotSend pins the sender's refusals (issue #644): an unknown kind, a text
// with a newline, a character outside the allowed set, or more than 200 characters exits 2 and queues
// nothing. A refused text is never echoed either: it may quote anything, including a command whose output
// nobody wants in a log.
func TestNotifyQueueRefusesWhatItCannotSend(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		kind string
		text string
		// echoed are the parts of the refused text that must not appear in either stream.
		echoed []string
	}{
		{name: "an unknown kind", kind: "urgently", text: "PR #644 ready for merge", echoed: []string{"PR #644 ready for merge"}},
		{name: "a text with a newline", kind: "ready", text: "PR #644 ready\nand a second line", echoed: []string{"and a second line"}},
		{name: "a text with a dollar sign", kind: "ready", text: "spent $5 on the run", echoed: []string{"spent $5 on the run"}},
		{name: "a text with a backtick", kind: "ready", text: "run `make check` first", echoed: []string{"run `make check` first"}},
		{
			name:   "a text of 201 characters",
			kind:   "ready",
			text:   strings.Repeat("z", 188) + "toolongmarker",
			echoed: []string{"toolongmarker"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t, notifyDigestMinutes)

			stdout, stderr, err := h.run(t, notifyNow, nil, "queue", tc.kind, tc.text)
			if got := exitStatusOf(t, err); got != 2 {
				t.Fatalf("dev/notify.sh queue with %s exited %d, want 2: a moment it cannot send is refused with that status (issue #644)\nstdout: %s\nstderr: %s",
					tc.name, got, stdout, stderr)
			}

			if queued := h.queueText(t); queued != "" {
				t.Errorf("dev/notify.sh queue queued %q although it refused %s: a refused moment is never queued (issue #644)", queued, tc.name)
			}

			for _, part := range tc.echoed {
				if strings.Contains(stdout+stderr, part) {
					t.Errorf("dev/notify.sh queue's output echoes %q although it refused %s: a refused text may hold anything and is never printed (issue #644)\nstdout: %s\nstderr: %s",
						part, tc.name, stdout, stderr)
				}
			}
		})
	}
}

// TestNotifySwitchTurnsNotificationsOnAndOff pins the switch (issue #644): without a settings file
// notifications are off with a 120-minute digest, `on` and `off` write enabled and keep the digest_minutes
// the file already held, and `status` reports the switch, the window, the queued count and the last send
// without ever printing a moment's text or a secret.
func TestNotifySwitchTurnsNotificationsOnAndOff(t *testing.T) {
	t.Parallel()

	t.Run("no settings file: off, 120 minutes, nothing queued, never sent", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)

		stdout, stderr, err := h.run(t, notifyNow, nil, "status")
		if err != nil {
			t.Fatalf("dev/notify.sh status exited non-zero without a settings file: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		want := notifyStatus{enabled: false, digestMinutes: notifyDigestMinutes, queued: 0, lastSend: "never"}

		if diff := cmp.Diff(want, parseNotifyStatus(t, stdout+stderr), notifyStatusCmp); diff != "" {
			t.Errorf("dev/notify.sh status reports the wrong state without a settings file (-want +got):\n%s\nAn absent settings file means notifications are off, with the 120-minute digest and nothing queued (issue #644)", diff)
		}
	})

	t.Run("on keeps the digest_minutes the file holds", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=false", "digest_minutes=45")

		if _, stderr, err := h.run(t, notifyNow, nil, "on"); err != nil {
			t.Fatalf("dev/notify.sh on exited non-zero: %v\nstderr: %s", err, stderr)
		}

		want := map[string]string{"enabled": "true", "digest_minutes": "45"}
		if diff := cmp.Diff(want, h.settings(t)); diff != "" {
			t.Errorf("dev/notify.sh on wrote the wrong settings (-want +got):\n%s\nIt writes enabled=true and keeps the digest_minutes the file held (issue #644)", diff)
		}
	})

	t.Run("off keeps the digest_minutes the file holds", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, 45)

		if _, stderr, err := h.run(t, notifyNow, nil, "off"); err != nil {
			t.Fatalf("dev/notify.sh off exited non-zero: %v\nstderr: %s", err, stderr)
		}

		want := map[string]string{"enabled": "false", "digest_minutes": "45"}
		if diff := cmp.Diff(want, h.settings(t)); diff != "" {
			t.Errorf("dev/notify.sh off wrote the wrong settings (-want +got):\n%s\nIt writes enabled=false and keeps the digest_minutes the file held (issue #644)", diff)
		}
	})

	t.Run("status reports the last send's stamp", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, 45)
		h.writeLastSend(t, notifyNow-600)

		stdout, stderr, err := h.run(t, notifyNow, nil, "status")
		if err != nil {
			t.Fatalf("dev/notify.sh status exited non-zero: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		status := parseNotifyStatus(t, stdout+stderr)

		if !strings.Contains(status.lastSend, strconv.FormatInt(notifyNow-600, 10)) {
			t.Errorf("dev/notify.sh status reports the last send as %q, which does not hold the stamp %d the last successful send wrote: status says when the last digest went out, which is what the next one is measured from (issue #644)",
				status.lastSend, notifyNow-600)
		}
	})

	t.Run("status reports the queue's count, never a moment's text nor a secret", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, 45)
		h.writeValidSecrets(t)
		h.seedQueue(t,
			notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"},
			notifyMoment{at: notifyNow + 60, kind: "ci", text: "PR #646 job failed after re-run"},
		)

		stdout, stderr, err := h.run(t, notifyNow, nil, "status")
		if err != nil {
			t.Fatalf("dev/notify.sh status exited non-zero:\n%v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		out := stdout + stderr

		want := notifyStatus{enabled: true, digestMinutes: 45, queued: 2, lastSend: "never"}
		if diff := cmp.Diff(want, parseNotifyStatus(t, out), notifyStatusCmp); diff != "" {
			t.Errorf("dev/notify.sh status reports the wrong state (-want +got):\n%s\nIt reports the switch, the digest's window, the number of queued moments and the last send (issue #644)", diff)
		}

		for _, text := range []string{"91d96b2", "job failed after re-run"} {
			if strings.Contains(out, text) {
				t.Errorf("dev/notify.sh status prints %q, a moment's text: status reports the count and never a queued line, which may hold anything a dispatch queued (issue #644)\noutput: %s",
					text, out)
			}
		}

		assertNoSecrets(t, "dev/notify.sh status's output", out, []secret{
			{kind: "the bot token", value: notifyFakeToken},
			{kind: "the chat id", value: notifyFakeChatID},
		})
	})
}

// TestNotifyOffQueuesNothingAndSendsNothing pins the switch's other half (issue #644): while notifications
// are off a moment is neither queued nor sent. `queue` exits 0 and says why in one line, and `send` touches
// nothing, the queue included, so a queue an earlier run left waits for the moment the switch goes on.
func TestNotifyOffQueuesNothingAndSendsNothing(t *testing.T) {
	t.Parallel()

	t.Run("queue while off queues nothing and says so", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)

		stdout, stderr, err := h.run(t, notifyNow, nil, "queue", "ready", "PR #644 91d96b2 ready for merge")
		if err != nil {
			t.Fatalf("dev/notify.sh queue exited non-zero while notifications are off: a moment queued while off is dropped, not an error (issue #644)\nstdout: %s\nstderr: %s", stdout, stderr)
		}

		if queued := h.queueText(t); queued != "" {
			t.Errorf("dev/notify.sh queue queued %q while notifications are off: nothing is queued while the switch is off, so no stale moment burst arrives when it goes on (issue #644)", queued)
		}

		if !strings.Contains(strings.ToLower(stderr), "notifications are off") {
			t.Errorf("dev/notify.sh queue says nothing about notifications being off on stderr, so a dispatcher cannot tell a queued moment from a dropped one (issue #644)\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}
	})

	t.Run("send while off calls no curl", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=false", "digest_minutes="+strconv.Itoa(notifyDigestMinutes))
		h.writeValidSecrets(t)
		h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

		before := h.queueText(t)

		stdout, stderr, err := h.run(t, notifyNow, nil, "send")
		if err != nil {
			t.Fatalf("dev/notify.sh send exited non-zero while notifications are off: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		if calls := h.curlCalls(t); len(calls) != 0 {
			t.Errorf("dev/notify.sh send called curl %d time(s) while notifications are off: nothing is sent while the switch is off (issue #644)", len(calls))
		}

		if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
			t.Errorf("dev/notify.sh send changed the queue while notifications are off (-want +got):\n%s\nThe queue waits untouched for the moment the switch goes on (issue #644)", diff)
		}
	})
}

// TestNotifySendSendsOneMessageWhenTheDigestIsDue pins the send's timing (issue #644): an empty queue and a
// digest that is not due cost no call of curl, and a due digest sends exactly one message and empties the
// queue. The urgent kind skips the wait: it is the moment that says the dispatcher is stuck or the audit
// failed twice, and holding it for the digest would be too late.
func TestNotifySendSendsOneMessageWhenTheDigestIsDue(t *testing.T) {
	t.Parallel()

	moment := notifyMoment{at: notifyNow - 60, kind: "ready", text: "PR #644 91d96b2 ready for merge"}

	cases := []struct {
		name     string
		moments  []notifyMoment
		lastSend int64 // the stamp of the last successful send
		hasLast  bool
		wantCurl int
	}{
		{
			name:     "an empty queue",
			wantCurl: 0,
		},
		{
			name:     "the digest is not due yet",
			moments:  []notifyMoment{moment},
			lastSend: notifyNow - (notifyDigestMinutes-1)*60,
			hasLast:  true,
			wantCurl: 0,
		},
		{
			name:     "no send yet",
			moments:  []notifyMoment{moment},
			wantCurl: 1,
		},
		{
			name:     "the digest is due",
			moments:  []notifyMoment{moment},
			lastSend: notifyNow - (notifyDigestMinutes+1)*60,
			hasLast:  true,
			wantCurl: 1,
		},
		{
			name:     "an urgent moment skips the wait",
			moments:  []notifyMoment{moment, {at: notifyNow - 30, kind: "urgent", text: "the dispatcher is stuck"}},
			lastSend: notifyNow - (notifyDigestMinutes-1)*60,
			hasLast:  true,
			wantCurl: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t, notifyDigestMinutes)
			h.writeValidSecrets(t)
			h.seedQueue(t, tc.moments...)

			if tc.hasLast {
				h.writeLastSend(t, tc.lastSend)
			}

			before := h.queueText(t)

			stdout, stderr, err := h.run(t, notifyNow, nil, "send")
			if err != nil {
				t.Fatalf("dev/notify.sh send exited non-zero: a send reports its result on stderr and exits 0, so the timer's unit never fails and retries at the next tick (issue #644)\n%v\nstdout: %s\nstderr: %s",
					err, stdout, stderr)
			}

			calls := h.curlCalls(t)
			if len(calls) != tc.wantCurl {
				t.Fatalf("dev/notify.sh send called curl %d time(s), want %d: one digest is one message, and no digest due is no call (issue #644)\nstdout: %s\nstderr: %s",
					len(calls), tc.wantCurl, stdout, stderr)
			}

			if tc.wantCurl == 0 {
				if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
					t.Errorf("dev/notify.sh send changed the queue although it sent nothing (-want +got):\n%s\nThe moments wait for the digest that is due (issue #644)", diff)
				}

				return
			}

			if queued := h.queueMoments(t); len(queued) != 0 {
				t.Errorf("dev/notify.sh send emptied no queue although it sent the digest: %v are still queued and would be sent twice (issue #644)", queued)
			}

			if got := h.lastSend(t); got != notifyNow {
				t.Errorf("dev/notify.sh send stamped the last send as %d, want %d, the fixed clock the send ran at: the next digest is measured from it (issue #644)",
					got, notifyNow)
			}
		})
	}

	// A send that has just happened leaves nothing to send: the timer ticks again five minutes later, with no
	// new moment and a digest that is not due.
	t.Run("a later send with no new moment calls no curl", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, notifyDigestMinutes)
		h.writeValidSecrets(t)
		h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

		if _, stderr, err := h.run(t, notifyNow, nil, "send"); err != nil {
			t.Fatalf("the first dev/notify.sh send exited non-zero: %v\nstderr: %s", err, stderr)
		}

		if calls := h.curlCalls(t); len(calls) != 1 {
			t.Fatalf("the first dev/notify.sh send called curl %d time(s), want 1", len(calls))
		}

		if _, stderr, err := h.run(t, notifyNow+300, nil, "send"); err != nil {
			t.Fatalf("the second dev/notify.sh send exited non-zero: %v\nstderr: %s", err, stderr)
		}

		if calls := h.curlCalls(t); len(calls) != 1 {
			t.Errorf("dev/notify.sh send called curl %d time(s) after the digest went out and nothing new was queued, want the 1 call of the first send: an empty queue and a digest that is not due send nothing (issue #644)",
				len(calls))
		}
	})
}

// TestNotifySendLeavesTheQueueToTheRunThatHoldsTheLock pins the lock around the queue (issue #644): a lock
// directory younger than five minutes says another run is appending or sending, so this run sends nothing,
// keeps the queue and exits 0, and the timer's next tick tries again; a lock older than five minutes is what
// a killed run left behind, so it is cleared and the digest goes out. The sender judges the age with find
// -mmin, which reads the file system's mtime, so the case plants the directory and sets that mtime itself:
// SHIFT2EU_NOTIFY_NOW moves only the sender's own clock, not the one the lock is measured against.
func TestNotifySendLeavesTheQueueToTheRunThatHoldsTheLock(t *testing.T) {
	t.Parallel()

	moment := notifyMoment{at: notifyNow - 60, kind: "ready", text: "PR #644 91d96b2 ready for merge"}

	cases := []struct {
		name     string
		age      time.Duration // how long before now the lock directory was last written
		wantCurl int
	}{
		{
			name:     "another run holds a fresh lock",
			age:      0,
			wantCurl: 0,
		},
		{
			name:     "a killed run left a lock of more than five minutes",
			age:      6 * time.Minute,
			wantCurl: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t, notifyDigestMinutes)
			h.writeValidSecrets(t)
			h.seedQueue(t, moment)
			h.holdLock(t, time.Now().Add(-tc.age))
			// A wait for a fresh lock is thirty one-second sleeps: the fake answers each at once, so the
			// case pins the outcome without taking half a minute of wall clock.
			h.answerSleepAtOnce(t)

			before := h.queueText(t)

			stdout, stderr, err := h.run(t, notifyNow, nil, "send")
			if err != nil {
				t.Fatalf("dev/notify.sh send exited non-zero with a lock directory beside the queue: a send reports its result on stderr and exits 0, so the timer's unit never fails and the next tick tries again (issue #644)\n%v\nstdout: %s\nstderr: %s",
					err, stdout, stderr)
			}

			calls := h.curlCalls(t)
			if len(calls) != tc.wantCurl {
				t.Fatalf("dev/notify.sh send called curl %d time(s) with a lock directory %s old, want %d: a fresh lock is another run's and sends nothing, while a lock of more than five minutes is what a killed run left behind and is cleared (issue #644)\nstdout: %s\nstderr: %s",
					len(calls), tc.age, tc.wantCurl, stdout, stderr)
			}

			if tc.wantCurl == 0 {
				if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
					t.Errorf("dev/notify.sh send changed the queue while another run held the lock (-want +got):\n%s\nThe moments wait for the next tick, which finds the lock gone (issue #644)", diff)
				}

				return
			}

			if queued := h.queueMoments(t); len(queued) != 0 {
				t.Errorf("dev/notify.sh send emptied no queue although it cleared the stale lock and sent the digest: %v are still queued and would be sent twice (issue #644)", queued)
			}

			if _, statErr := os.Stat(h.lockDir()); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("dev/notify.sh send left the lock directory %s behind after the digest went out (stat: %v): a lock no run releases holds every later send until it is five minutes old (issue #644)",
					h.lockDir(), statErr)
			}
		})
	}
}

// TestNotifyDigestHasTheDesignsShape pins the message (issue #644): the first line names the count, the
// second counts the moments per kind in the fixed kind order, a blank line follows, and then one line per
// moment, oldest first, as `HH:MM UTC kind: text`. The text is decoded from the config the sender hands
// curl, which is where the whole message travels.
func TestNotifyDigestHasTheDesignsShape(t *testing.T) {
	t.Parallel()

	moments := []notifyMoment{
		{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"},
		{at: notifyNow + 60, kind: "ready", text: "PR #645 abc1234 ready for merge"},
		{at: notifyNow + 120, kind: "ci", text: "PR #646 job failed after re-run"},
	}

	h := newNotifyHarness(t)
	h.enable(t, notifyDigestMinutes)
	h.writeValidSecrets(t)
	h.seedQueue(t, moments...)

	stdout, stderr, err := h.run(t, notifyNow+180, nil, "send")
	if err != nil {
		t.Fatalf("dev/notify.sh send exited non-zero: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	calls := h.curlCalls(t)
	if len(calls) != 1 {
		t.Fatalf("dev/notify.sh send called curl %d time(s), want 1: the three queued moments are one digest (issue #644)\nstdout: %s\nstderr: %s",
			len(calls), stdout, stderr)
	}

	want := strings.Join([]string{
		"shift2eu: 3 moment(s)",
		"ready 2, ci 1",
		"",
		notifyWhen(moments[0].at) + " ready: " + moments[0].text,
		notifyWhen(moments[1].at) + " ready: " + moments[1].text,
		notifyWhen(moments[2].at) + " ci: " + moments[2].text,
	}, "\n")

	if got := strings.TrimRight(notifySentText(t, calls[0]), "\n"); got != want {
		t.Errorf("dev/notify.sh send's message is not the one the design fixes (issue #644).\ngot:\n%s\nwant:\n%s", got, want)
	}

	// The message goes to the chat the secrets name.
	if got := notifyCurlOptions(calls[0]); !slices.ContainsFunc(got, func(option notifyConfigOption) bool {
		return strings.HasPrefix(option.name, "data") && option.value == "chat_id="+notifyFakeChatID
	}) {
		t.Errorf("the call to curl sends no chat_id=%s field, so the message reaches no chat: options %v (issue #644)", notifyFakeChatID, got)
	}
}

// TestNotifyDigestCountsInTheFixedKindOrder pins that the counts line follows the fixed kind order rather
// than the queue's: a digest queued with the ci moment first still counts ready before ci (issue #644).
func TestNotifyDigestCountsInTheFixedKindOrder(t *testing.T) {
	t.Parallel()

	h := newNotifyHarness(t)
	h.enable(t, notifyDigestMinutes)
	h.writeValidSecrets(t)
	h.seedQueue(t,
		notifyMoment{at: notifyNow, kind: "ci", text: "PR #646 job failed after re-run"},
		notifyMoment{at: notifyNow + 60, kind: "ready", text: "PR #644 91d96b2 ready for merge"},
	)

	if _, stderr, err := h.run(t, notifyNow+120, nil, "send"); err != nil {
		t.Fatalf("dev/notify.sh send exited non-zero: %v\nstderr: %s", err, stderr)
	}

	calls := h.curlCalls(t)
	if len(calls) != 1 {
		t.Fatalf("dev/notify.sh send called curl %d time(s), want 1", len(calls))
	}

	lines := strings.Split(strings.TrimRight(notifySentText(t, calls[0]), "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("the digest holds %d line(s), want the count line after the first line (issue #644):\n%s", len(lines), strings.Join(lines, "\n"))
	}

	if want := "ready 1, ci 1"; lines[1] != want {
		t.Errorf("the digest's counts line is %q, want %q: the counts follow the fixed kind order (ready, decision, restart, ci, audit, release, brief, urgent), whatever order the moments were queued in (issue #644)\ngot:\n%s",
			lines[1], want, strings.Join(lines, "\n"))
	}
}

// TestNotifyDigestIsCappedAtTheMessageLimit pins the cap (issue #644): with more moments than one message
// holds, the digest stays within 4096 characters, the moments it shows are the oldest ones whole, and the
// last line says how many it left out, so a maintainer knows the digest is a summary. The counts line still
// counts the whole queue, which is what the digest is reporting on.
func TestNotifyDigestIsCappedAtTheMessageLimit(t *testing.T) {
	t.Parallel()

	const (
		cap      = 4096
		queued   = 60
		textBody = 130
	)

	h := newNotifyHarness(t)
	h.enable(t, notifyDigestMinutes)
	h.writeValidSecrets(t)

	moments := make([]notifyMoment, 0, queued)
	for i := range queued {
		moments = append(moments, notifyMoment{
			at:   notifyNow + int64(i)*60,
			kind: notifyKinds[i%len(notifyKinds)],
			text: fmt.Sprintf("moment %02d %s", i, strings.Repeat("x", textBody)),
		})
	}

	h.seedQueue(t, moments...)

	if _, stderr, err := h.run(t, notifyNow+int64(queued)*60, nil, "send"); err != nil {
		t.Fatalf("dev/notify.sh send exited non-zero: %v\nstderr: %s", err, stderr)
	}

	calls := h.curlCalls(t)
	if len(calls) != 1 {
		t.Fatalf("dev/notify.sh send called curl %d time(s), want 1: the whole queue is one capped digest (issue #644)", len(calls))
	}

	text := strings.TrimRight(notifySentText(t, calls[0]), "\n")

	if len(text) > cap {
		t.Errorf("the digest is %d characters long, want at most %d: Telegram refuses a longer message, so the sender has to cap it (issue #644)", len(text), cap)
	}

	lines := strings.Split(text, "\n")
	if len(lines) < 4 {
		t.Fatalf("the digest holds %d line(s), want the count line, a blank line, moments and the cap line (issue #644):\n%s", len(lines), text)
	}

	if lines[0] != fmt.Sprintf("shift2eu: %d moment(s)", queued) {
		t.Errorf("the digest's first line is %q, want %q: it names every moment the digest reports on, not only the ones that fit (issue #644)", lines[0], fmt.Sprintf("shift2eu: %d moment(s)", queued))
	}

	if lines[2] != "" {
		t.Errorf("the digest's third line is %q, want the blank line between the counts and the moments (issue #644):\n%s", lines[2], text)
	}

	shown := len(lines) - 4

	if shown < 1 {
		t.Fatalf("the digest shows no moment at all although the queue holds %d: a capped digest keeps the oldest ones whole (issue #644):\n%s", queued, text)
	}

	var wantLines []string
	for _, moment := range moments {
		wantLines = append(wantLines, notifyWhen(moment.at)+" "+moment.kind+": "+moment.text)
	}

	if diff := cmp.Diff(wantLines[:shown], lines[3:len(lines)-1]); diff != "" {
		t.Errorf("the digest shows the wrong moment lines, want the oldest %d whole (-want +got):\n%s\nThe cap drops the newest moments and keeps the oldest ones, so a dispatcher's first moments are never lost (issue #644)",
			shown, diff)
	}

	wantCap := fmt.Sprintf("and %d more", queued-shown)
	if lines[len(lines)-1] != wantCap {
		t.Errorf("the digest's last line is %q, want %q: it says how many queued moments the cap left out (issue #644)\nlast lines: %s",
			lines[len(lines)-1], wantCap, strings.Join(lines[max(0, len(lines)-3):], "\n"))
	}
}

// TestNotifySendKeepsTheQueueWhenTheSecretsAreUnusable pins the sender's refusal to send (issue #644): a
// missing secrets file, a missing token or chat id, and a value of the wrong shape each leave the queue for
// the next tick, exit 0, call curl not at all, and say on stderr which name is missing - never a value.
func TestNotifySendKeepsTheQueueWhenTheSecretsAreUnusable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		secrets []string // nil leaves the secrets file out entirely
		named   []string // the names stderr must carry
		values  []string // the values no output may carry
	}{
		{
			name:   "no secrets file",
			named:  []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"},
			values: []string{notifyFakeToken, notifyFakeChatID},
		},
		{
			name:    "no token line",
			secrets: []string{"TELEGRAM_CHAT_ID=" + notifyFakeChatID},
			named:   []string{"TELEGRAM_BOT_TOKEN"},
			values:  []string{notifyFakeChatID},
		},
		{
			name:    "no chat id line",
			secrets: []string{"TELEGRAM_BOT_TOKEN=" + notifyFakeToken},
			named:   []string{"TELEGRAM_CHAT_ID"},
			values:  []string{notifyFakeToken},
		},
		{
			name:    "a token that is no token",
			secrets: []string{"TELEGRAM_BOT_TOKEN=no-colon-in-this-value", "TELEGRAM_CHAT_ID=" + notifyFakeChatID},
			named:   []string{"TELEGRAM_BOT_TOKEN"},
			values:  []string{"no-colon-in-this-value"},
		},
		{
			name:    "a token with no body after its colon",
			secrets: []string{"TELEGRAM_BOT_TOKEN=123456:", "TELEGRAM_CHAT_ID=" + notifyFakeChatID},
			named:   []string{"TELEGRAM_BOT_TOKEN"},
			values:  []string{"123456:"},
		},
		{
			name:    "a chat id that is no number",
			secrets: []string{"TELEGRAM_BOT_TOKEN=" + notifyFakeToken, "TELEGRAM_CHAT_ID=the-chat"},
			named:   []string{"TELEGRAM_CHAT_ID"},
			values:  []string{notifyFakeToken, "the-chat"},
		},
		{
			name:    "a chat id with a sign that is no minus",
			secrets: []string{"TELEGRAM_BOT_TOKEN=" + notifyFakeToken, "TELEGRAM_CHAT_ID=+" + notifyFakeChatID[1:]},
			named:   []string{"TELEGRAM_CHAT_ID"},
			values:  []string{notifyFakeToken},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t, notifyDigestMinutes)
			h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

			if tc.secrets != nil {
				h.writeSecrets(t, tc.secrets...)
			}

			before := h.queueText(t)

			stdout, stderr, err := h.run(t, notifyNow, nil, "send")
			if err != nil {
				t.Fatalf("dev/notify.sh send exited non-zero with %s: a missing or malformed secret is no error, because the timer retries at its next tick (issue #644)\n%v\nstdout: %s\nstderr: %s",
					tc.name, err, stdout, stderr)
			}

			if calls := h.curlCalls(t); len(calls) != 0 {
				t.Errorf("dev/notify.sh send called curl %d time(s) with %s: without a token and a chat id there is no message to send (issue #644)", len(calls), tc.name)
			}

			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue with %s (-want +got):\n%s\nThe moments stay queued for the tick that finds the secrets in place (issue #644)", tc.name, diff)
			}

			for _, name := range tc.named {
				if !strings.Contains(stdout+stderr, name) {
					t.Errorf("dev/notify.sh send's output does not name %s with %s, so a maintainer cannot tell which line to write (issue #644)\nstdout: %s\nstderr: %s",
						name, tc.name, stdout, stderr)
				}
			}

			secrets := make([]secret, 0, len(tc.values))
			for _, value := range tc.values {
				secrets = append(secrets, secret{kind: "value the secrets file holds", value: value})
			}

			assertNoSecrets(t, "dev/notify.sh send's output", stdout+stderr, secrets)
		})
	}
}

// TestNotifyCurlKeepsTheTokenOffItsArgv pins how the sender calls curl (issue #644): the token never reaches
// curl's argv, where `ps` shows it to every process of the VM, so the URL and the data travel in the config
// curl reads on standard input. The one endpoint is the bot's sendMessage - no polling and no webhook, since
// the sender has no inbound path at all - and nothing curl prints reaches the sender's output.
func TestNotifyCurlKeepsTheTokenOffItsArgv(t *testing.T) {
	t.Parallel()

	t.Run("the token travels in curl's standard input", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, notifyDigestMinutes)
		h.writeValidSecrets(t)
		h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

		if _, stderr, err := h.run(t, notifyNow, nil, "send"); err != nil {
			t.Fatalf("dev/notify.sh send exited non-zero: %v\nstderr: %s", err, stderr)
		}

		calls := h.curlCalls(t)
		if len(calls) != 1 {
			t.Fatalf("dev/notify.sh send called curl %d time(s), want 1", len(calls))
		}

		for _, arg := range calls[0].argv {
			if strings.Contains(arg, notifyFakeToken) {
				t.Errorf("curl's argv holds an argument with the bot token: every process of the VM reads argv through ps, so the token reaches it there. The URL and the data go through the config curl reads on standard input (issue #644)\nargv: %q",
					calls[0].argv)
			}
		}

		if !notifyConfigOnStdin(calls[0].argv) {
			t.Errorf("curl's argv is %q, which does not read its config on standard input (`--config -`): the token and the text travel that way, so neither is visible in ps (issue #644)",
				calls[0].argv)
		}

		want := []string{"https://api.telegram.org/bot" + notifyFakeToken + "/sendMessage"}
		if diff := cmp.Diff(want, notifyCurlURLs(calls[0])); diff != "" {
			t.Errorf("the sender calls the wrong endpoint (-want +got):\n%s\nThe one endpoint is the bot's sendMessage: the sender has no inbound path, so it polls no update and sets no webhook (issue #644)",
				diff)
		}

		assertNotifyCurlOptions(t, calls[0].argv)
	})

	t.Run("a failing curl keeps the moment for the next tick and prints nothing", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, notifyDigestMinutes)
		h.writeValidSecrets(t)
		h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

		before := h.queueText(t)

		const marker = "curl printed this sentence"

		h.answerCurl(t, 7, marker, marker)

		stdout, stderr, err := h.run(t, notifyNow, nil, "send")
		if err != nil {
			t.Fatalf("dev/notify.sh send exited non-zero when curl failed: a failed send is retried at the next tick, so it exits 0 (issue #644)\n%v\nstdout: %s\nstderr: %s",
				err, stdout, stderr)
		}

		if calls := h.curlCalls(t); len(calls) != 1 {
			t.Errorf("dev/notify.sh send called curl %d time(s) although curl failed, want 1: a failure is not retried within one run (issue #644)", len(calls))
		}

		if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
			t.Errorf("dev/notify.sh send emptied the queue although curl failed (-want +got):\n%s\nThe moments are only dropped on success, so a failed send is retried at the next tick (issue #644)", diff)
		}

		if strings.Contains(stdout+stderr, marker) {
			t.Errorf("dev/notify.sh send's output holds what curl printed: curl's output is discarded, so a failed call cannot fill the timer's journal with its error pages (issue #644)\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}
	})

	t.Run("the sender names no polling endpoint", func(t *testing.T) {
		t.Parallel()

		// The code lines, not the comments: what the sender may not do is call one, and a comment that
		// explains why it has no inbound path is no call.
		var code []string

		for _, line := range strings.Split(readRepoFile(t, notifyScriptPath), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				continue
			}

			code = append(code, trimmed)
		}

		codeText := strings.Join(code, "\n")

		for _, banned := range []string{"getupdates", "webhook"} {
			if strings.Contains(strings.ToLower(codeText), banned) {
				t.Errorf("%s runs %q: the sender has no inbound path, so it neither polls Telegram's updates nor sets a webhook (issue #644)",
					notifyScriptPath, banned)
			}
		}

		for _, want := range []string{"api.telegram.org/bot", "/sendMessage"} {
			if !strings.Contains(codeText, want) {
				t.Errorf("%s does not build https://api.telegram.org/bot<token>/sendMessage: a bot can only send a message through that endpoint (issue #644)", notifyScriptPath)
			}
		}

		if got := strings.Count(codeText, "api.telegram.org"); got != 1 {
			t.Errorf("%s names api.telegram.org %d time(s), want exactly 1: the one endpoint is https://api.telegram.org/bot<token>/sendMessage, and a second one would be another way out of the VM (issue #644)",
				notifyScriptPath, got)
		}
	})
}

// TestNotifyTestSendsTheFixedMessage pins `test` (issue #644): one message with a fixed text, whatever the
// switch says and whatever is queued, which is what a maintainer sends after make vm-notify-key to see that
// the token and the chat id work. It leaves the queue alone, so the test message is no moment.
func TestNotifyTestSendsTheFixedMessage(t *testing.T) {
	t.Parallel()

	t.Run("while off with an empty queue", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=false", "digest_minutes="+strconv.Itoa(notifyDigestMinutes))
		h.writeValidSecrets(t)

		stdout, stderr, err := h.run(t, notifyNow, nil, "test")
		if err != nil {
			t.Fatalf("dev/notify.sh test exited non-zero while notifications are off: `test` is the run a maintainer uses to check the setup, so the switch does not stop it (issue #644)\n%v\nstdout: %s\nstderr: %s",
				err, stdout, stderr)
		}

		calls := h.curlCalls(t)
		if len(calls) != 1 {
			t.Fatalf("dev/notify.sh test called curl %d time(s), want 1: it sends one message whatever the switch and the queue say (issue #644)\nstdout: %s\nstderr: %s",
				len(calls), stdout, stderr)
		}

		if got := strings.TrimRight(notifySentText(t, calls[0]), "\n"); got != notifyTestText {
			t.Errorf("dev/notify.sh test sent %q, want the fixed %q (issue #644)", got, notifyTestText)
		}

		if queued := h.queueText(t); queued != "" {
			t.Errorf("dev/notify.sh test queued %q: the test message is no moment (issue #644)", queued)
		}
	})

	t.Run("with moments queued, the queue is left alone", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.enable(t, notifyDigestMinutes)
		h.writeValidSecrets(t)
		h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

		before := h.queueText(t)

		if _, stderr, err := h.run(t, notifyNow, nil, "test"); err != nil {
			t.Fatalf("dev/notify.sh test exited non-zero: %v\nstderr: %s", err, stderr)
		}

		if calls := h.curlCalls(t); len(calls) != 1 {
			t.Errorf("dev/notify.sh test called curl %d time(s), want 1", len(calls))
		}

		if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
			t.Errorf("dev/notify.sh test changed the queue (-want +got):\n%s\nThe test message is no moment: the queued ones still wait for their digest (issue #644)", diff)
		}
	})
}

// TestNotifyParsesTheSecretsFileInsteadOfSourcingIt pins the parsing (issue #644): the secrets file is read
// line by line, never sourced or evaluated, so a line that holds a command is a value of the wrong shape and
// runs nothing. A sourced file would run whatever an editor or a paste left in it, in the VM user's
// environment.
func TestNotifyParsesTheSecretsFileInsteadOfSourcingIt(t *testing.T) {
	t.Parallel()

	h := newNotifyHarness(t)
	h.enable(t, notifyDigestMinutes)

	marker := filepath.Join(h.config, "sourced")

	h.writeSecrets(t,
		"TELEGRAM_BOT_TOKEN="+notifyFakeToken,
		"TELEGRAM_CHAT_ID=$(touch "+marker+")",
	)
	h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

	before := h.queueText(t)

	stdout, stderr, err := h.run(t, notifyNow, nil, "send")
	if err != nil {
		t.Fatalf("dev/notify.sh send exited non-zero with a chat id that is a command: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	if _, err := os.Stat(marker); err == nil {
		t.Errorf("dev/notify.sh sourced the secrets file: the line TELEGRAM_CHAT_ID=$(touch %s) created the file, so a line of the file runs as the VM user. The file is parsed line by line, never sourced or evaluated (issue #644)",
			marker)
	}

	if calls := h.curlCalls(t); len(calls) != 0 {
		t.Errorf("dev/notify.sh send called curl %d time(s) with a chat id that is a command: a value of the wrong shape counts as missing, so nothing is sent (issue #644)", len(calls))
	}

	if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
		t.Errorf("dev/notify.sh send changed the queue with an unusable chat id (-want +got):\n%s", diff)
	}

	if !strings.Contains(stdout+stderr, "TELEGRAM_CHAT_ID") {
		t.Errorf("dev/notify.sh send's output does not name TELEGRAM_CHAT_ID although the line is no chat id, so a maintainer cannot tell which line to fix (issue #644)\nstdout: %s\nstderr: %s",
			stdout, stderr)
	}
}

// notifyVMHostFile is the file make vm-notify-key writes in the VM, relative to the VM user's home: the
// Telegram pair the sender reads (issue #644).
var notifyVMHostFile = filepath.Join(".config", "shift2eu-notify", "telegram.env")

// TestMakeVMNotifyKeyWritesTheTelegramPairIntoTheVM pins the host target that delivers the bot token and the
// chat id (issue #644): it reads both from the Mac's environment - never from daemon.env, which every agent in
// the VM can read - and writes them into the VM on standard input, so neither value reaches limactl's argv,
// make's output or a log. The VM's file is mode 0600, as the deck's daemon.env is.
func TestMakeVMNotifyKeyWritesTheTelegramPairIntoTheVM(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)

	env := sb.baseEnv()
	env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
	env["TELEGRAM_BOT_TOKEN"] = notifyFakeToken
	env["TELEGRAM_CHAT_ID"] = notifyFakeChatID

	stdout, stderr, err := runMake(t, []string{"vm-notify-key"}, env)
	if err != nil {
		t.Fatalf("make vm-notify-key exited non-zero with both values set: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	path := sb.vmPath(notifyVMHostFile)

	info, statErr := os.Stat(path)
	if statErr != nil {
		t.Fatalf("make vm-notify-key wrote no %s in the VM: the sender reads the pair there (issue #644): %v\nstdout: %s\nstderr: %s",
			notifyVMHostFile, statErr, stdout, stderr)
	}

	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("the VM's %s is mode %04o, want 0600: it holds the bot token, which sends messages as the bot (issue #644)", notifyVMHostFile, got)
	}

	body, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("read the VM's %s: %v", notifyVMHostFile, readErr)
	}

	want := []string{"TELEGRAM_BOT_TOKEN=" + notifyFakeToken, "TELEGRAM_CHAT_ID=" + notifyFakeChatID}
	if diff := cmp.Diff(sortedEnvLines(strings.Join(want, "\n")), sortedEnvLines(string(body))); diff != "" {
		t.Errorf("make vm-notify-key wrote the wrong lines to the VM's %s (-want +got):\n%s\nIt writes the two values it read from the environment, one NAME=value line each (issue #644)",
			notifyVMHostFile, diff)
	}

	text := stdout + stderr

	for _, name := range []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"} {
		if !strings.Contains(text, name) {
			t.Errorf("make vm-notify-key's output does not name %s among the names it wrote, so a maintainer cannot tell what reached the VM (issue #644)\nstdout: %s\nstderr: %s",
				name, stdout, stderr)
		}
	}

	if !strings.Contains(text, "telegram.env") {
		t.Errorf("make vm-notify-key's output does not say where it wrote the values, so a maintainer cannot tell which file the sender reads (issue #644)\nstdout: %s\nstderr: %s",
			stdout, stderr)
	}

	// The values travel over standard input: neither reaches limactl's argv, which make puts in its own
	// output on a failing line, nor make's output itself.
	assertNoSecrets(t, "make vm-notify-key's output", text, []secret{
		{kind: "the bot token", value: notifyFakeToken},
		{kind: "the chat id", value: notifyFakeChatID},
	})
	assertNoSecrets(t, "the argv make vm-notify-key handed limactl", sb.argvLogText(t), []secret{
		{kind: "the bot token", value: notifyFakeToken},
		{kind: "the chat id", value: notifyFakeChatID},
	})
}

// TestMakeVMNotifyKeyRefusesWhatTheSenderCouldNotUse pins make vm-notify-key's check (issue #644): a value
// that is missing, empty or of the wrong shape is refused before anything is written, so the VM keeps the
// file it has instead of one the sender cannot use - and no value reaches limactl's argv, a write call or
// make's output, since a mistyped value may be a real credential of something else.
func TestMakeVMNotifyKeyRefusesWhatTheSenderCouldNotUse(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		unset []string          // names left out of make's environment entirely
		set   map[string]string // names make sees with another value
		named []string          // the names the refusal must print
	}{
		{
			name:  "no bot token",
			unset: []string{"TELEGRAM_BOT_TOKEN"},
			named: []string{"TELEGRAM_BOT_TOKEN"},
		},
		{
			name:  "no chat id",
			unset: []string{"TELEGRAM_CHAT_ID"},
			named: []string{"TELEGRAM_CHAT_ID"},
		},
		{
			name:  "an empty bot token",
			set:   map[string]string{"TELEGRAM_BOT_TOKEN": ""},
			named: []string{"TELEGRAM_BOT_TOKEN"},
		},
		{
			name:  "an empty chat id",
			set:   map[string]string{"TELEGRAM_CHAT_ID": ""},
			named: []string{"TELEGRAM_CHAT_ID"},
		},
		{
			name:  "a bot token without its colon",
			set:   map[string]string{"TELEGRAM_BOT_TOKEN": notifyNotAToken},
			named: []string{"TELEGRAM_BOT_TOKEN"},
		},
		{
			name:  "a bot token with no body after its colon",
			set:   map[string]string{"TELEGRAM_BOT_TOKEN": "123456:"},
			named: []string{"TELEGRAM_BOT_TOKEN"},
		},
		{
			name:  "a chat id that is no number",
			set:   map[string]string{"TELEGRAM_CHAT_ID": "the-chat"},
			named: []string{"TELEGRAM_CHAT_ID"},
		},
		{
			name:  "a chat id with a plus",
			set:   map[string]string{"TELEGRAM_CHAT_ID": "+" + notifyFakeChatID[1:]},
			named: []string{"TELEGRAM_CHAT_ID"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
			env["TELEGRAM_BOT_TOKEN"] = notifyFakeToken
			env["TELEGRAM_CHAT_ID"] = notifyFakeChatID

			for _, name := range tc.unset {
				delete(env, name)
			}

			for name, value := range tc.set {
				env[name] = value
			}

			// An earlier run's file: a refused run leaves it byte for byte as it was.
			seeded := "TELEGRAM_BOT_TOKEN=an-earlier-value\nTELEGRAM_CHAT_ID=-1\n"
			writeFileMode(t, sb.vmPath(notifyVMHostFile), []byte(seeded), 0o600)

			stdout, stderr, err := runMake(t, []string{"vm-notify-key"}, env)
			if err == nil {
				t.Fatalf("make vm-notify-key exited 0 with %s: it must refuse, so the VM keeps the file it has instead of getting one the sender cannot use (issue #644)\nstdout: %s\nstderr: %s",
					tc.name, stdout, stderr)
			}

			text := stdout + stderr

			if !strings.Contains(text, "Nothing was written") {
				t.Errorf("make vm-notify-key's refusal does not say that nothing was written: a maintainer whose values never reached the VM must not believe they did (issue #644)\nstdout: %s\nstderr: %s",
					stdout, stderr)
			}

			for _, name := range tc.named {
				if !strings.Contains(text, name) {
					t.Errorf("the refusal does not name %s with %s, so a maintainer cannot tell which value to fix (issue #644)\nstdout: %s\nstderr: %s",
						name, tc.name, stdout, stderr)
				}
			}

			body, readErr := os.ReadFile(sb.vmPath(notifyVMHostFile))
			if readErr != nil {
				t.Fatalf("read the VM's %s after a refused make vm-notify-key: %v", notifyVMHostFile, readErr)
			}

			if diff := cmp.Diff(seeded, string(body)); diff != "" {
				t.Errorf("make vm-notify-key rewrote the VM's %s although it refused: the file must be byte for byte what it was (issue #644) (-want +got):\n%s",
					notifyVMHostFile, diff)
			}

			for _, args := range invocations(sb.argvLogText(t), "limactl") {
				if slices.ContainsFunc(args, func(arg string) bool {
					return strings.Contains(arg, "telegram.env") || strings.Contains(arg, "shift2eu-notify")
				}) {
					t.Errorf("make vm-notify-key handed limactl a write of the sender's file although it refused %s: a refused run writes nothing in the VM (issue #644)\nlimactl %q",
						tc.name, args)
				}
			}

			values := []secret{
				{kind: "the bot token", value: notifyFakeToken},
				{kind: "the chat id", value: notifyFakeChatID},
			}

			for _, value := range tc.set {
				values = append(values, secret{kind: "the refused value", value: value})
			}

			assertNoSecrets(t, "make vm-notify-key's refusal", text, values)
			assertNoSecrets(t, "the argv make vm-notify-key handed limactl", sb.argvLogText(t), values)
		})
	}
}

// TestMakeVMNotifyKeyRefusesAFolderThatIsNoFolder pins the folder the pair goes into (issue #644): the VM side
// writes ~/.config/shift2eu-notify/telegram.env, and both the file and the folder must be the VM user's own. A
// ~/.config/shift2eu-notify that is a symlink sends the write through it, to whatever file or folder the link
// names, and one that exists as no folder stops mkdir with an error that names neither the folder nor what it
// wrote: the recipe refuses both before mkdir, as it refuses a target that is a symlink or no regular file, and
// nothing lands through the link.
func TestMakeVMNotifyKeyRefusesAFolderThatIsNoFolder(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// plant puts something other than a folder where the sender's folder belongs, and returns the
		// directory a write through it would land in.
		plant func(t *testing.T, sb *sandbox) string
	}{
		{
			name: "a symlink where the notifier's folder belongs",
			plant: func(t *testing.T, sb *sandbox) string {
				t.Helper()

				elsewhere := filepath.Join(sb.root, "elsewhere")
				if err := os.MkdirAll(elsewhere, 0o700); err != nil {
					t.Fatalf("create %s: %v", elsewhere, err)
				}

				link := sb.vmPath(filepath.Join(".config", "shift2eu-notify"))
				if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
					t.Fatalf("create %s: %v", filepath.Dir(link), err)
				}

				if err := os.Symlink(elsewhere, link); err != nil {
					t.Fatalf("symlink %s to %s: %v", link, elsewhere, err)
				}

				return elsewhere
			},
		},
		{
			name: "a regular file where the notifier's folder belongs",
			plant: func(t *testing.T, sb *sandbox) string {
				t.Helper()

				path := sb.vmPath(filepath.Join(".config", "shift2eu-notify"))
				writeFileMode(t, path, []byte("not a folder\n"), 0o600)

				return filepath.Dir(path)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
			env["TELEGRAM_BOT_TOKEN"] = notifyFakeToken
			env["TELEGRAM_CHAT_ID"] = notifyFakeChatID

			landing := tc.plant(t, sb)

			stdout, stderr, err := runMake(t, []string{"vm-notify-key"}, env)
			if err == nil {
				t.Fatalf("make vm-notify-key exited 0 although ~/.config/shift2eu-notify is no folder, %s: the VM side must refuse it before mkdir and before it writes, so that a link cannot carry the pair to whatever it names (issue #644)\nstdout: %s\nstderr: %s",
					tc.name, stdout, stderr)
			}

			text := stdout + stderr

			if !strings.Contains(text, "Nothing was written") {
				t.Errorf("make vm-notify-key's refusal does not say that nothing was written: a maintainer whose values never reached the VM must not believe they did (issue #644)\nstdout: %s\nstderr: %s",
					stdout, stderr)
			}

			if !strings.Contains(text, "shift2eu-notify") {
				t.Errorf("make vm-notify-key's refusal does not name ~/.config/shift2eu-notify, the path the maintainer must remove, so they cannot tell what to fix (issue #644)\nstdout: %s\nstderr: %s",
					stdout, stderr)
			}

			entries, readErr := os.ReadDir(landing)
			if readErr != nil {
				t.Fatalf("read %s after a refused make vm-notify-key: %v", landing, readErr)
			}

			for _, entry := range entries {
				// The pair's own two names, the file and the temporary the recipe writes beside it before the
				// move: either is what a write that went through the link would leave.
				if entry.Name() == "telegram.env" || strings.HasPrefix(entry.Name(), ".telegram.env.") {
					t.Errorf("make vm-notify-key wrote %s into %s, the place the notifier's folder leads to, although it refused: a refused run writes nothing, and never through a symlink or into the place a folder belongs (issue #644)",
						entry.Name(), landing)
				}
			}

			assertNoSecrets(t, "make vm-notify-key's refusal", text, []secret{
				{kind: "the bot token", value: notifyFakeToken},
				{kind: "the chat id", value: notifyFakeChatID},
			})
		})
	}
}

// notifyInstalledScript is where dev/lima.yaml installs the sender: root-owned, outside every path an agent
// can write, so a branch's edit of dev/notify.sh changes nothing the timer runs until the maintainer runs
// make vm-notify (issue #644, as for the tester's wrapper in issue #692).
const notifyInstalledScript = "/usr/local/lib/shift2eu/notify/notify.sh"

// The units the template writes for the VM user and the target that reinstalls them (issue #644).
const (
	notifyServiceUnit  = "shift2eu-notify.service"
	notifyTimerUnit    = "shift2eu-notify.timer"
	notifyUpdateTarget = "vm-notify"
)

// limaHereDocumentBodies returns the body of every <<'MARKER' heredoc of dev/lima.yaml's provisioning,
// whatever its marker, dedented the way the provision script's YAML block scalar dedents it. The marker of
// an installation is the template's own choice, so a test that pins the file it installs finds the body by
// its content.
func limaHereDocumentBodies(t *testing.T, template string) []string {
	t.Helper()

	var bodies []string

	for _, script := range provisionScripts(t, template) {
		for i, line := range script.script {
			at := strings.Index(line, "<<'")
			if at < 0 {
				continue
			}

			rest := line[at+len("<<'"):]

			end := strings.Index(rest, "'")
			if end < 0 {
				continue
			}

			marker := rest[:end]

			var body []string

			for _, next := range script.script[i+1:] {
				if strings.TrimSpace(next) == marker {
					bodies = append(bodies, strings.Join(body, "\n")+"\n")

					break
				}

				body = append(body, next)
			}
		}
	}

	return bodies
}

// limaProvisionCodeLines returns the code lines of dev/lima.yaml's provisioning - every line of every
// script, the heredocs' bodies included, without the comments - so a test can look for what the VM runs and
// writes without a comment standing in for it.
func limaProvisionCodeLines(t *testing.T, template string) []string {
	t.Helper()

	var lines []string

	for _, script := range provisionScripts(t, template) {
		for _, line := range script.script {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}

			lines = append(lines, trimmed)
		}
	}

	return lines
}

// TestLimaTemplateInstallsTheNotifier pins the install (issue #644): dev/lima.yaml embeds dev/notify.sh
// verbatim, so the VM's copy cannot drift from the repository's, installs it root-owned with the execute bit
// the timer's unit runs it with, and writes the two user units that send the digest every five minutes.
func TestLimaTemplateInstallsTheNotifier(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)

	t.Run("the installed copy", func(t *testing.T) {
		t.Parallel()

		want := readRepoFile(t, notifyScriptPath)

		embedded := false

		for _, body := range limaHereDocumentBodies(t, template) {
			if body == want {
				embedded = true

				break
			}
		}

		if !embedded {
			t.Errorf("%s embeds no heredoc that is %s byte for byte: the VM installs the template's copy, which no agent can write, and these tests run the file - so change both together (issue #644)",
				limaTemplateRepoPath, notifyScriptPath)
		}

		assertLimaInstalls(t, template, notifyInstalledScript, "0755")
	})

	t.Run("the service and its timer", func(t *testing.T) {
		t.Parallel()

		lines := limaProvisionCodeLines(t, template)

		holds := func(want string) bool {
			return slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, want) })
		}

		for _, want := range []struct {
			text string
			why  string
		}{
			{notifyServiceUnit, "a unit file, or the timer has no service to start"},
			{notifyTimerUnit, "a timer, or nothing sends the digest on its own"},
			{"ExecStart=" + notifyInstalledScript + " send", "the service's ExecStart running the installed copy's send subcommand: the timer runs the installed copy, never a workspace copy an agent can edit"},
			{"OnCalendar=", "the timer's schedule, so the digest goes out every five minutes"},
			{"Persistent=true", "the timer's Persistent, so a boot after a missed tick sends the digest instead of waiting for the next one"},
		} {
			if !holds(want.text) {
				t.Errorf("%s's provisioning holds no line with %q, which the notifier needs (%s) (issue #644)",
					limaTemplateRepoPath, want.text, want.why)
			}
		}

		enabled := slices.ContainsFunc(lines, func(line string) bool {
			return strings.Contains(line, "systemctl --user") &&
				strings.Contains(line, "enable") &&
				strings.Contains(line, notifyTimerUnit)
		})

		if !enabled {
			t.Errorf("%s's provisioning never enables %s for the VM user's systemd manager: a timer that is written but not enabled never fires, and the notifier stays silent (issue #644)",
				limaTemplateRepoPath, notifyTimerUnit)
		}
	})
}

// TestMakeReinstallsTheNotifier pins the update step (issue #644): make vm-notify reinstalls the root-owned
// copy and the two units after a merge that changes them, as make vm-pi-tester does for the tester's wrapper.
// The target is a host target, so the workspace's Makefile cannot run it (TestHostTargetsAreEveryTargetThatRuns
// -OnTheMac lists it, and TestHostTargetsRefuseOutsideTheHostClone pins the refusal).
func TestMakeReinstallsTheNotifier(t *testing.T) {
	t.Parallel()

	recipes := makeRecipes(t, readRepoFile(t, makefilePath))

	if _, ok := recipes[notifyUpdateTarget]; !ok {
		t.Fatalf("the Makefile declares no make %s: the installed copy and the units change only when the maintainer reinstalls them, and without a target the VM keeps the copy it was created with (issue #644)",
			notifyUpdateTarget)
	}

	if !strings.Contains(recipes[notifyUpdateTarget], "limactl") {
		t.Errorf("make %s's recipe runs no limactl, so it cannot reinstall anything in the VM (issue #644):\n%s",
			notifyUpdateTarget, recipes[notifyUpdateTarget])
	}
}

// TestNotifyTestRefusesUnusableSecretsLoudly pins `test`'s loud refusal (issue #743, point 3, ADR 0051): `test` is
// the run a maintainer makes after make vm-notify-key to see that the token and the chat id work, so a missing or
// malformed secret exits 1 and says in a line of its own that the test notification was not sent and which name to
// fix - never a value. `send`, which the timer runs, keeps exit 0 in the same cases: a missing secret must not fail
// the timer's unit on every tick (ADR 0051).
func TestNotifyTestRefusesUnusableSecretsLoudly(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		secrets []string // nil leaves the secrets file out entirely
		named   []string // the names the refusal must carry
		values  []string // the values no output may carry
	}{
		{
			name:   "no secrets file",
			named:  []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"},
			values: []string{notifyFakeToken, notifyFakeChatID},
		},
		{
			name:    "no token line",
			secrets: []string{"TELEGRAM_CHAT_ID=" + notifyFakeChatID},
			named:   []string{"TELEGRAM_BOT_TOKEN"},
			values:  []string{notifyFakeChatID},
		},
		{
			name:    "no chat id line",
			secrets: []string{"TELEGRAM_BOT_TOKEN=" + notifyFakeToken},
			named:   []string{"TELEGRAM_CHAT_ID"},
			values:  []string{notifyFakeToken},
		},
		{
			name:    "a malformed token",
			secrets: []string{"TELEGRAM_BOT_TOKEN=" + notifyNotAToken, "TELEGRAM_CHAT_ID=" + notifyFakeChatID},
			named:   []string{"TELEGRAM_BOT_TOKEN"},
			values:  []string{notifyNotAToken, notifyFakeChatID},
		},
		{
			name:    "a malformed chat id",
			secrets: []string{"TELEGRAM_BOT_TOKEN=" + notifyFakeToken, "TELEGRAM_CHAT_ID=the-chat"},
			named:   []string{"TELEGRAM_CHAT_ID"},
			values:  []string{notifyFakeToken, "the-chat"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t, notifyDigestMinutes)
			h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

			if tc.secrets != nil {
				h.writeSecrets(t, tc.secrets...)
			}

			stdout, stderr, err := h.run(t, notifyNow, nil, "test")
			if got := exitStatusOf(t, err); got != 1 {
				t.Errorf("dev/notify.sh test exited %d with %s, want 1: the setup check is the run that tells a maintainer whether the pair make vm-notify-key wrote works, so a secret it cannot use must fail loudly instead of reading as success (issue #743)\nstdout: %s\nstderr: %s",
					got, tc.name, stdout, stderr)
			}

			out := stdout + stderr

			// The message is the test subcommand's own: a maintainer reads the timer's journal for the digest's
			// failures, so the setup check says which run failed, not only that something was not sent.
			if !strings.Contains(out, "test notification") {
				t.Errorf("dev/notify.sh test's output with %s does not say that the test notification was not sent, so the refusal reads as the digest's and a maintainer cannot tell the setup check from the timer's send (issue #743)\nstdout: %s\nstderr: %s",
					tc.name, stdout, stderr)
			}

			for _, name := range tc.named {
				if !strings.Contains(out, name) {
					t.Errorf("dev/notify.sh test's refusal does not name %s with %s, so a maintainer cannot tell which line of telegram.env to fix (issue #743)\nstdout: %s\nstderr: %s",
						name, tc.name, stdout, stderr)
				}
			}

			if calls := h.curlCalls(t); len(calls) != 0 {
				t.Errorf("dev/notify.sh test called curl %d time(s) with %s: without a token and a chat id there is no message to send (issue #743)",
					len(calls), tc.name)
			}

			secrets := make([]secret, 0, len(tc.values))
			for _, value := range tc.values {
				secrets = append(secrets, secret{kind: "value the secrets file holds", value: value})
			}

			assertNoSecrets(t, "dev/notify.sh test's output", out, secrets)

			// The timer's send keeps ADR 0051's rule for the same cases.
			before := h.queueText(t)

			stdout, stderr, sendErr := h.run(t, notifyNow, nil, "send")
			if sendErr != nil {
				t.Errorf("dev/notify.sh send exited non-zero with %s: a missing or malformed secret is no error for the timer's run, which retries at its next tick (ADR 0051, issue #743)\n%v\nstdout: %s\nstderr: %s",
					tc.name, sendErr, stdout, stderr)
			}

			if calls := h.curlCalls(t); len(calls) != 0 {
				t.Errorf("dev/notify.sh send called curl %d time(s) with %s: without a token and a chat id there is no message to send (ADR 0051, issue #743)",
					len(calls), tc.name)
			}

			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue with %s (-want +got):\n%s\nThe moments stay queued for the tick that finds the secrets in place (ADR 0051, issue #743)",
					tc.name, diff)
			}
		})
	}
}

// notifyCurlHeldBack are the variables the VM user's manager environment could hold and curl reads: a proxy, a CA
// bundle, a certificate directory, an extra config file or the TLS key log. The notifier's one way out is the bot's
// sendMessage over https, and the same VM user can set them, so none may reach curl (issue #743, point 4). The last
// one is not curl's: it stands for any variable the sender did not name, which an allow-listed environment holds no
// more than it holds these (CLAUDE.md rule 3's guard, ADR 0051).
var notifyCurlHeldBack = []string{
	"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy",
	"ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy",
	"CURL_CA_BUNDLE", "SSL_CERT_FILE", "SSL_CERT_DIR", "CURL_HOME", "SSLKEYLOGFILE",
	"SHIFT2EU_SENTINEL",
}

// notifyCurlAllowed are the only names the sender may hand curl: where curl is (PATH) and the locale that keeps
// curl's own messages stable (LC_ALL=C, which the call sets for curl alone and never for its own output, which the
// sender classifies with the LC_ALL it exports at the top of the script). Everything else, a proxy or a CA bundle
// included, is left behind.
var notifyCurlAllowed = []string{"LC_ALL", "PATH"}

// notifyEnvCurlFormat is the fake curl of the environment test, written with the directory it records into for the
// reason the test exists: the sender hands curl an allow-listed environment, so a record directory that reached it
// through its own environment would be one of the variables the test says does not reach it. It records the names
// of the variables it got, never a value - the harness builds that environment itself and it holds no real
// credential, and a name is all this test needs, as the sandbox's fake limactl records names only - and it reads
// curl's config from standard input the way the real curl does, so the sender's pipe sees no early end.
const notifyEnvCurlFormat = `#!/bin/sh
# Records the names of the variables in the environment this curl got, never a value.
# The shell that runs this script sets PWD itself, bash adds SHLVL and exports _, so all three are dropped before
# the record: what is left is the environment the sender handed curl, not what the shell put around it.
unset PWD SHLVL
dir=%s
n=0
while [ -e "${dir}/names-${n}" ]; do n=$((n + 1)); done
/usr/bin/env | while IFS= read -r line; do
  case "${line}" in _=*) continue ;; esac
  printf '%%s\n' "${line%%%%=*}"
done > "${dir}/names-${n}"
while IFS= read -r line || [ -n "${line}" ]; do :; done
exit 0
`

// recordCurlEnv replaces the harness's fake curl with the one that records the names of its environment.
func (h *notifyHarness) recordCurlEnv(t *testing.T) {
	t.Helper()

	writeFileMode(t, filepath.Join(h.binDir, "curl"), []byte(fmt.Sprintf(notifyEnvCurlFormat, shQuote(h.curlDir))), 0o700)
}

// curlEnvNames returns the names of the variables the first call of the fake curl got, sorted: the names only,
// never a value.
func (h *notifyHarness) curlEnvNames(t *testing.T) []string {
	t.Helper()

	body, err := os.ReadFile(filepath.Join(h.curlDir, "names-0"))
	if err != nil {
		t.Fatalf("the fake curl recorded no call: the send never reached curl, so this test would pass without looking at anything (issue #743). The fake curl is first on the harness's PATH, so the sender hands curl a PATH: %v", err)
	}

	var names []string

	for _, line := range strings.Split(string(body), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}

// TestNotifyCurlGetsAnAllowListedEnvironment pins the environment of the one call that leaves the VM (issue #743,
// point 4): curl reads a proxy, a CA bundle, a certificate directory, an extra config file and the TLS key log from
// its environment, and the VM user's manager environment is the same user's, so a variable set there would redirect
// or decrypt what the sender posts. The curl call runs with an allow-listed environment (`env -i` with the few
// names it needs), and a planted variable of no meaning to curl reaches it no more than these do.
func TestNotifyCurlGetsAnAllowListedEnvironment(t *testing.T) {
	t.Parallel()

	h := newNotifyHarness(t)
	h.recordCurlEnv(t)
	h.enable(t, notifyDigestMinutes)
	h.writeValidSecrets(t)
	h.seedQueue(t, notifyMoment{at: notifyNow, kind: "ready", text: "PR #644 91d96b2 ready for merge"})

	extra := make(map[string]string, len(notifyCurlHeldBack))
	for _, name := range notifyCurlHeldBack {
		extra[name] = "sentinel-" + name
	}

	stdout, stderr, err := h.run(t, notifyNow, extra, "send")
	if err != nil {
		t.Fatalf("dev/notify.sh send exited non-zero with the environment the case sets: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	names := h.curlEnvNames(t)

	for _, held := range notifyCurlHeldBack {
		if slices.Contains(names, held) {
			t.Errorf("curl's environment holds %s: the VM user's manager environment could set it, and curl would then send the digest through a proxy or trust another CA bundle, so the sender clears these for its one call (issue #743)\nnames: %v",
				held, names)
		}
	}

	var outside []string

	for _, name := range names {
		if !slices.Contains(notifyCurlAllowed, name) {
			outside = append(outside, name)
		}
	}

	if len(outside) != 0 {
		t.Errorf("curl's environment holds %v, which is not on the allow list %v: the call runs with `env -i` and only the names it needs, so a variable the sender did not name cannot reach it (issue #743)\nnames: %v\nstdout: %s\nstderr: %s",
			outside, notifyCurlAllowed, names, stdout, stderr)
	}

	// The one name besides PATH the call carries: LC_ALL=C keeps curl's own messages stable, and a caller that
	// dropped it would go unnoticed.
	if !slices.Contains(names, "LC_ALL") {
		t.Errorf("curl's environment holds no LC_ALL: the sender runs its one call as `env -i PATH=... LC_ALL=C curl`, and LC_ALL=C keeps curl's own messages stable (ADR 0051, issue #743)\nnames: %v\nstdout: %s\nstderr: %s",
			names, stdout, stderr)
	}
}
