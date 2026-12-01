// Pins the dispatcher's Telegram notifier, dev/notify.sh (issues #644 and #763, ADR 0051): the current state
// it queues for the maintainer - one entry per PR and one per decision, replaceable and removable with resolve,
// plus the immediate blocker and restart-ready entries - the switch that turns notifications on and off, the
// weekday slots in the configured zone, the message a slot sends, and the way it hands the bot token to curl.
// Every run is sandboxed - a fake curl first on PATH records what the sender gives it and reaches no network,
// HOME and the two XDG directories are temporary trees, and SHIFT2EU_NOTIFY_NOW fixes the clock - so no test
// sends a message, reads the maintainer's files or depends on the time (CLAUDE.md rules 2 and 3, issue #763).
//
// The files are the ones the design names: the settings ~/.config/shift2eu-notify/notify.conf, the secrets
// ~/.config/shift2eu-notify/telegram.env, and the queue and the send stamps under
// ~/.local/state/shift2eu-notify/. Every value is invented; none is a real token or chat id. The queue's own
// layout is no part of the design: a case builds it with `queue` and `resolve` and reads the messages `send`
// gives the fake curl, never the file. The one exception is TestNotifyDropsTheOldQueueFormat, which writes the
// format of before issue #763 into the queue by hand, because no subcommand writes it any more and a test can
// prove it is dropped only by planting it (issue #781, point 5).
//
// The tests also pin what the install makes of the sender (issue #644): dev/lima.yaml embeds it and installs it
// root-owned outside every path an agent can write, writes the two user units that run it on a timer at the
// design's weekday slots, and the Makefile hands the two values to the VM with make vm-notify-key and
// reinstalls the copy with make vm-notify.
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
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// notifyScriptPath is the sender, relative to the repository root.
const notifyScriptPath = "dev/notify.sh"

var (
	// notifyFakeToken and notifyFakeChatID are invented values, built from parts so that no literal in this
	// file pairs a credential's name with a value (gosec G101) and neither is a real token or chat id
	// (CLAUDE.md rule 3). The token has the shape the sender checks for, <digits>:<body>.
	notifyFakeToken  = "123456" + ":" + "TESTtoken"
	notifyFakeChatID = "-100" + "123"
)

const (
	// notifyZone is the digest's zone when notify.conf names no tz=: the design's Europe/Amsterdam (issue
	// #763).
	notifyZone = "Europe/Amsterdam"

	// notifyTestText is the one text `test` sends, whatever the switch and the queue (issue #644).
	notifyTestText = "shift2eu: test notification"

	// notifyRestartReadyLine is the one line a restart-ready entry becomes (issue #763).
	notifyRestartReadyLine = "Ready for restart"

	// notifyTimerOnCalendar is the schedule the timer fires on, in both copies of the unit: every five minutes,
	// with no zone of its own (issue #763). The sender decides which tick is a slot, in the zone notify.conf's
	// tz= names, so a timer has no window and no zone: a zoned schedule such as
	// `Mon..Fri *-*-* 10..18:00/5:00 Europe/Amsterdam` fires on Amsterdam's ticks alone, and a tz= other than
	// Amsterdam then loses slots - with tz=UTC in winter the timer never fires at 18:00 UTC, because its own
	// 19:00 Amsterdam tick is past the last hour it names.
	notifyTimerOnCalendar = "OnCalendar=*:0/5"

	// notifyCap is Telegram's message limit: a longer message is refused, so the sender caps the digest and
	// counts what it left out (ADR 0051, issue #763).
	notifyCap = 4096

	// notifySlotSent is the line a slot's send prints once it posted the digest, dropped what it delivered and
	// marked the slot as sent, the slot's stamp ("<date> <HH>:00" in the zone) in it; notifyImmediateSent is the
	// line an immediate send prints once everything it picked went out and left the queue. Both are pinned
	// positively by a case whose send went cleanly, and the negative check of the runs that could not finish
	// formats the very same constants, so a change of wording breaks the positive check too (issue #781, points 3
	// and 4).
	notifySlotSent      = "sent the %s slot's message"
	notifyImmediateSent = "sent the immediate entries"
)

// notifyNotAToken is a value of the token's name but not of its shape, which make vm-notify-key must refuse.
// It is built from parts so that no literal in this file pairs a credential's name with a value (gosec G101).
var notifyNotAToken = "the" + "-bot-token"

// notifyAt returns the epoch of a wall-clock time in zone: the fake clock a case hands the sender. It fails the
// test rather than returning a zero time, so no case can pass by running at 1970 (issue #763).
func notifyAt(t *testing.T, zone, date string, hour, minute int) int64 {
	t.Helper()

	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatalf("load the zone %s: %v", zone, err)
	}

	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		t.Fatalf("read the date %s in %s: %v", date, zone, err)
	}

	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc).Unix()
}

// notifyDigest is the message the design fixes for a slot (issue #763): the header with the count of each
// section that holds something, then each such section, each with the blank line before it. An empty section
// is left out with its blank line and its count, so a digest of nothing but decisions opens with the blank
// line the header gives it. A decision is a pair of lines - its numbered target and its text - so the header
// counts decisions, not lines.
func notifyDigest(prs []string, decisions [][2]string) string {
	lines := []string{notifyHeader(len(prs), len(decisions))}

	if len(prs) > 0 {
		lines = append(lines, "")
		lines = append(lines, prs...)
	}

	if len(decisions) > 0 {
		lines = append(lines, "")

		for _, decision := range decisions {
			lines = append(lines, decision[0], decision[1])
		}
	}

	return strings.Join(lines, "\n")
}

// notifyHeader is the digest's first line the maintainer fixed on 2026-11-30 (issue #763): each non-zero count
// with its noun, in the singular for one ("1 PR", "1 Decision"), the PRs before the decisions, joined by
// "and", after "There is" when the first count named is one and "There are" otherwise.
func notifyHeader(prs, decisions int) string {
	noun := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}

		return fmt.Sprintf("%d %s", n, many)
	}

	var parts []string

	first := 0

	if prs > 0 {
		parts = append(parts, noun(prs, "PR", "PRs"))
		first = prs
	}

	if decisions > 0 {
		parts = append(parts, noun(decisions, "Decision", "Decisions"))

		if first == 0 {
			first = decisions
		}
	}

	verb := "There are "
	if first == 1 {
		verb = "There is "
	}

	return verb + strings.Join(parts, " and ") + " waiting on you:"
}

// notifyHarness is one throwaway tree for a run of dev/notify.sh: a HOME, the two XDG directories the
// sender keeps its files under, a bin directory that holds the fake curl, and the directory the fake curl
// records into. Nothing here is the machine's own (CLAUDE.md rule 3).
type notifyHarness struct {
	t       *testing.T
	home    string
	config  string // XDG_CONFIG_HOME: the settings and the secrets
	state   string // XDG_STATE_HOME: the queue and the send stamps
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

// notifyStateDir is the directory the sender's queue and send stamps live in:
// ${XDG_STATE_HOME}/shift2eu-notify, the ~/.local/state/shift2eu-notify of the design.
func (h *notifyHarness) notifyStateDir() string {
	return filepath.Join(h.state, "shift2eu-notify")
}

// settingsPath is the sender's settings file: enabled and tz, parsed and never sourced.
func (h *notifyHarness) settingsPath() string {
	return filepath.Join(h.notifyConfigDir(), "notify.conf")
}

// secretsPath is the sender's Telegram pair, which make vm-notify-key writes, mode 0600.
func (h *notifyHarness) secretsPath() string {
	return filepath.Join(h.notifyConfigDir(), "telegram.env")
}

// queuePath is the queue the sender keeps its entries in.
func (h *notifyHarness) queuePath() string { return filepath.Join(h.notifyStateDir(), "queue") }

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
// holds with ninety one-second sleeps, and no test may take a minute and a half of wall clock for it. Only lock's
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

// refuseQueueRewrite puts a fake mv first on PATH that cannot put a temporary file over the queue, the way a state
// directory the sender cannot write in - a full disk, a read-only file system - fails that move. Every other move is
// the machine's own mv, so the slot's stamp is still written as it otherwise would be, and the case pins what a send
// makes of a drop_entries that returned non-zero and of nothing else. It is planted after the queue is built: queue
// and resolve move a temporary file over the queue too, and the run under test is a send.
func (h *notifyHarness) refuseQueueRewrite(t *testing.T) {
	t.Helper()

	fake := fmt.Sprintf(notifyFakeMoveFormat, shQuote(h.queuePath()), shQuote(realTool(t, "mv")))
	writeFileMode(t, filepath.Join(h.binDir, "mv"), []byte(fake), 0o700)
}

// allowQueueRewrite takes the fake mv away again (refuseQueueRewrite), so the next send moves its temporary file over
// the queue as usual: the retry of a slot whose earlier run could not drop what it delivered.
func (h *notifyHarness) allowQueueRewrite(t *testing.T) {
	t.Helper()

	if err := os.Remove(filepath.Join(h.binDir, "mv")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("put the machine's own mv back in %s: %v", h.binDir, err)
	}
}

// notifyFakeMoveFormat is the mv that cannot replace the queue (refuseQueueRewrite): the machine's own mv for every
// other destination, and for the sender's queue the failure of a directory it cannot write in.
const notifyFakeMoveFormat = `#!/bin/sh
# The machine's own mv, but for the sender's queue: a temporary file cannot be put over it, as in a state directory
# the sender cannot write in, so drop_entries reports the queue it could not rewrite.
dest=
for a in "$@"; do dest="$a"; done
if [ "${dest}" = %s ]; then
  echo "mv: cannot move onto ${dest}: the file system is read only" >&2
  exit 1
fi
exec %s "$@"
`

// refuseSentTemp puts a fake mktemp first on PATH that cannot make the temporary file a send records what it
// delivered in, the way a state directory the sender cannot write in - a full disk, a read-only file system -
// fails that mktemp. Every other temporary file is the machine's own mktemp, so the queue's rewrites and the slot's
// stamp are made as they otherwise would be, and the case pins what a send makes of the delivered list it could not
// make and of nothing else. It is planted after the queue is built: queue and resolve make temporary files too, and
// the run under test is a send.
func (h *notifyHarness) refuseSentTemp(t *testing.T) {
	t.Helper()

	h.refuseTemp(t, "*/.sent.XXXXXX")
}

// sealSentTemp puts a fake mktemp first on PATH that makes the temporary file a send records what it delivered in and
// then takes every write permission from it, the way a full disk with free inodes leaves it: mktemp still makes the
// empty file, the post goes out, and the write of the entries that went out into it fails. Every other temporary file
// - the queue's rewrites and the slot's stamp - is the machine's own, so the case pins what a send makes of a delivered
// list it could not write into, and of nothing else. It is planted after the queue is built, as refuseSentTemp is
// (issue #781, point 6).
func (h *notifyHarness) sealSentTemp(t *testing.T) {
	t.Helper()

	fake := fmt.Sprintf(notifyFakeSealedMktempFormat, shQuote(realTool(t, "mktemp")))
	writeFileMode(t, filepath.Join(h.binDir, "mktemp"), []byte(fake), 0o700)
}

// refuseQueueTemp puts a fake mktemp first on PATH that cannot make the temporary file a rewrite of the queue writes
// the new queue in, the way a full disk or a state directory the sender cannot write in fails it, while the send's
// delivered list (.sent.XXXXXX) and the slot's stamp (.last-slot.XXXXXX) are still the machine's own. The queue itself
// stays as it is, so the case pins what a send makes of a rewrite it could not do and of nothing else. It is planted
// after the queue is built, as refuseSentTemp is (issue #781, point 7).
func (h *notifyHarness) refuseQueueTemp(t *testing.T) {
	t.Helper()

	h.refuseTemp(t, "*/.queue.XXXXXX")
}

// refuseLastSlotTemp puts a fake mktemp first on PATH that cannot make the temporary file write_last_slot writes the
// slot's stamp in, while every other temporary file - the delivered list and the queue's rewrites included - is the
// machine's own: the case pins what a slot's send makes of a stamp it could not write and of nothing else. It is
// planted after the queue is built, as refuseSentTemp is (issue #781, point 3).
func (h *notifyHarness) refuseLastSlotTemp(t *testing.T) {
	t.Helper()

	h.refuseTemp(t, "*/.last-slot.XXXXXX")
}

// refuseTemp plants the fake mktemp that fails for the one template, with the machine's own mktemp for every other
// one (refuseSentTemp, refuseQueueTemp, refuseLastSlotTemp).
func (h *notifyHarness) refuseTemp(t *testing.T, template string) {
	t.Helper()

	fake := fmt.Sprintf(notifyFakeMktempFormat, template, shQuote(realTool(t, "mktemp")))
	writeFileMode(t, filepath.Join(h.binDir, "mktemp"), []byte(fake), 0o700)
}

// allowSentTemp takes the fake mktemp away again (refuseSentTemp), so the next send makes its delivered list as
// usual: the retry of a slot whose earlier run could not make one.
func (h *notifyHarness) allowSentTemp(t *testing.T) {
	t.Helper()

	h.allowTemp(t)
}

// allowTemp takes the fake mktemp away again (refuseTemp), whichever template it was planted for, so the next send
// makes its temporary files as usual: the retry of a run whose earlier one could not make one.
func (h *notifyHarness) allowTemp(t *testing.T) {
	t.Helper()

	if err := os.Remove(filepath.Join(h.binDir, "mktemp")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("put the machine's own mktemp back in %s: %v", h.binDir, err)
	}
}

// notifyFakeMktempFormat is the mktemp that cannot make one of the sender's temporary files (refuseTemp): the
// machine's own mktemp for every other template, and for the template the case names - the send's delivered list
// (${state_dir}/.sent.XXXXXX), a rewrite of the queue (${state_dir}/.queue.XXXXXX) or the slot's stamp
// (${state_dir}/.last-slot.XXXXXX) - the failure of a directory the sender cannot write in. The template is the last
// argument mktemp is given, which is the one the sender passes.
const notifyFakeMktempFormat = `#!/bin/sh
# The machine's own mktemp, but for the one of the sender's temporary files named below: a file for that template
# cannot be made, as in a state directory the sender cannot write in, so the step that needed it stops there.
template=
for a in "$@"; do template="$a"; done
case "${template}" in
%s)
  echo "mktemp: cannot make ${template}: the file system is read only" >&2
  exit 1
  ;;
esac
exec %s "$@"
`

// notifyFakeSealedMktempFormat is the mktemp that makes the send's delivered list and then makes it unwritable
// (sealSentTemp): the machine's own mktemp for every other template, and for the delivered list it makes the file and
// takes every write permission from it, the state a full disk with free inodes leaves - the file exists, so the post
// that delivers the entries succeeds, and the write of those entries into it fails.
const notifyFakeSealedMktempFormat = `#!/bin/sh
# The machine's own mktemp, but for the delivered list a send records what it delivered in: the file is made and then
# made unwritable, so the post goes out and recording the entries that went out fails.
real=%s
template=
for a in "$@"; do template="$a"; done
case "${template}" in
*/.sent.XXXXXX)
  made="$("${real}" "$@")" || exit 1
  chmod 0400 "${made}" || exit 1
  printf '%%s\n' "${made}"
  ;;
*)
  exec "${real}" "$@"
  ;;
esac
`

// notifyHeldPost is a `send` a case starts itself, so that it can stop the run with a signal while its post is in
// flight (holdPost).
type notifyHeldPost struct {
	cmd     *exec.Cmd
	release string // the file that lets the fake curl end its post
	stdout  *bytes.Buffer
	stderr  *bytes.Buffer
	waited  bool // whether Wait has returned; a case that never stopped the run leaves the reaping to the cleanup
}

// holdPost starts `send` at the fixed clock with a fake curl that holds its post open, and waits, with a bound, for
// the post to be in flight: the fake curl creates its marker file once it has the message, which is the run's own word
// that it is inside post - with everything it makes before the post already made (make_send_files) and every path
// after it yet to run. No process of it outlives the case: the fake curl ends as soon as the case releases it, and the
// cleanup ends both the post and a run the case did not get to stop itself (issue #781).
func (h *notifyHarness) holdPost(t *testing.T, now int64) *notifyHeldPost {
	t.Helper()

	started := filepath.Join(h.curlDir, "started")
	post := &notifyHeldPost{release: filepath.Join(h.curlDir, "release")}

	writeFileMode(t, filepath.Join(h.binDir, "curl"),
		[]byte(fmt.Sprintf(notifyHeldCurlFormat, shQuote(h.curlDir), shQuote(started), shQuote(post.release))), 0o700)

	post.cmd, post.stdout, post.stderr = h.command(t, now, nil, "send")

	if err := post.cmd.Start(); err != nil {
		t.Fatalf("start dev/notify.sh send: %v", err)
	}

	// Whatever the case does next, its post ends and its run is reaped: a case that fails before it stops the send
	// itself would otherwise leave the fake curl waiting out its bound, and the run waiting for that post.
	t.Cleanup(func() {
		post.releasePost(t)

		if post.waited {
			return
		}

		// The case failed before it stopped the run: end the run it started, the way the case would have, so no process
		// of the test outlives it (CLAUDE.md rule 10: only the process this test started is signalled).
		if err := post.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("end the run of dev/notify.sh send the case left: %v", err)
		}

		if err := post.cmd.Wait(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Errorf("wait for the run of dev/notify.sh send the case left: %v", err)
			}
		}
	})

	awaitNotifyFile(t, started,
		"the run never reached its post, so the case cannot stop it while the temporary files it made before the post are there")

	return post
}

// stop sends SIGTERM to the run - the run's own shell, never a process group and never a process the test did not
// start (CLAUDE.md rule 10) - releases its post, so the shell gets to run its trap as soon as the post it waits for
// ends, and returns the status the run exited with.
func (post *notifyHeldPost) stop(t *testing.T) int {
	t.Helper()

	if err := post.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM to the run of dev/notify.sh send: %v", err)
	}

	post.releasePost(t)

	err := post.cmd.Wait()
	post.waited = true

	return exitStatusOf(t, err)
}

// releasePost lets the held fake curl end its post: the case's word that the message may go through.
func (post *notifyHeldPost) releasePost(t *testing.T) {
	t.Helper()

	writeFileMode(t, post.release, []byte("released\n"), 0o600)
}

// output is what the run printed on both streams.
func (post *notifyHeldPost) output() string { return post.stdout.String() + post.stderr.String() }

// notifyHeldCurlFormat is the fake curl that holds a post open (holdPost): it records the call as notifyFakeCurlFormat
// does, creates the marker file the case waits for, and then waits for the release file, in short sleeps, so the shell
// that runs the sender waits for it - as it waits for the real curl - until the case's signal has been taken and the
// post ends. It gives up after thirty seconds, so no run can wait forever for a case that never releases it.
const notifyHeldCurlFormat = `#!/bin/sh
# Records one call of curl and then holds it open: the marker file is the case's word that the post is in flight, and
# the release file is the case's word that it may end.
dir=%s
started=%s
release=%s
n=0
while [ -e "${dir}/argv-${n}" ]; do n=$((n + 1)); done
{
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} > "${dir}/argv-${n}" || exit 99
cat > "${dir}/stdin-${n}" || exit 99
: > "${started}" || exit 99
tries=0
while [ ! -e "${release}" ]; do
  tries=$((tries + 1))
  [ "${tries}" -lt 600 ] || exit 98
  sleep 0.05
done
exit 0
`

// awaitNotifyFile waits, with a bound, for the file at path to appear, and fails the test when it does not, saying
// what the case needed it for: a run's own marker file in place of a sleep long enough for the run to have got there.
func awaitNotifyFile(t *testing.T, path, what string) {
	t.Helper()

	const bound = 10 * time.Second

	deadline := time.Now().Add(bound)

	for {
		_, err := os.Stat(path)
		if err == nil {
			return
		}

		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("read %s: %v", path, err)
		}

		if !time.Now().Before(deadline) {
			t.Fatalf("%s did not appear within %s: %s", path, bound, what)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// sentTempFiles returns the temporary files a send makes its delivered list in, as the state directory holds them:
// mktemp's ${state_dir}/.sent.XXXXXX leaves .sent.<six characters>, which the sender removes once it has dropped the
// entries the list holds - on the path that exits 1 included (dev/notify.sh, send_slot and send_immediate).
func (h *notifyHarness) sentTempFiles(t *testing.T) []string {
	t.Helper()

	return h.stateTempFiles(t, ".sent.*", "the temporary file a send records what it delivered in")
}

// queueTempFiles returns the temporary files a send makes the new queue in, as the state directory holds them:
// mktemp's ${state_dir}/.queue.XXXXXX leaves .queue.<six characters>, which the sender removes once it has moved the
// new queue over the queue - on the path that exits 1 included (dev/notify.sh, send_slot and send_immediate, or a
// signal's cleanup).
func (h *notifyHarness) queueTempFiles(t *testing.T) []string {
	t.Helper()

	return h.stateTempFiles(t, ".queue.*", "the temporary file a send writes the new queue in")
}

// stateTempFiles returns the files in the state directory whose name matches mktemp's pattern, what being the words
// that name the file in a failure message.
func (h *notifyHarness) stateTempFiles(t *testing.T, pattern, what string) []string {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join(h.notifyStateDir(), pattern))
	if err != nil {
		t.Fatalf("list %s in %s: %v", what, h.notifyStateDir(), err)
	}

	return paths
}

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

	cmd, stdout, stderr := h.command(t, now, extra, args...)
	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

// command builds one run of dev/notify.sh with the harness's environment, from the harness's HOME, and its two output
// buffers, without starting it: run starts it and waits, and a case that stops the run itself - with a signal, while
// its post is in flight (holdPost) - starts it through Start and waits through Wait.
func (h *notifyHarness) command(t *testing.T, now int64, extra map[string]string, args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()

	cmd := exec.Command("sh", append([]string{h.script}, args...)...)
	cmd.Env = envList(h.env(now, extra))
	cmd.Dir = h.home

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	return cmd, &stdout, &stderr
}

// enable writes the settings file with notifications on and the zone the design defaults to when tz= is absent.
func (h *notifyHarness) enable(t *testing.T) {
	t.Helper()

	h.writeSettings(t, "enabled=true")
}

// enableIn writes the settings file with notifications on in zone.
func (h *notifyHarness) enableIn(t *testing.T, zone string) {
	t.Helper()

	h.writeSettings(t, "enabled=true", "tz="+zone)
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

// appendQueueLines adds lines to the queue as it stands, one per line with its trailing newline, without reading or
// rewriting what is already in it: the one way to put there the lines no subcommand of the sender can write any more,
// which is what a queue carried across issue #763 holds beside the current state's entries (its old
// <epoch><TAB><kind><TAB><text> lines). The current state's own entries are queued through the sender itself.
func (h *notifyHarness) appendQueueLines(t *testing.T, lines []string) {
	t.Helper()

	queue, err := os.OpenFile(h.queuePath(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open the sender's queue %s to plant the old format's line(s): %v", h.queuePath(), err)
	}

	_, writeErr := queue.WriteString(strings.Join(lines, "\n") + "\n")
	closeErr := queue.Close()

	if writeErr != nil {
		t.Fatalf("plant the old format's line(s) in the sender's queue %s: %v", h.queuePath(), writeErr)
	}

	if closeErr != nil {
		t.Fatalf("close the sender's queue %s: %v", h.queuePath(), closeErr)
	}
}

// mustQueue runs `queue` with args and fails the test when the sender refuses it: every call the design names
// is accepted, and a refusal of one of them is the RED case of issue #763.
func (h *notifyHarness) mustQueue(t *testing.T, now int64, args ...string) {
	t.Helper()

	stdout, stderr, err := h.run(t, now, nil, append([]string{"queue"}, args...)...)
	if err != nil {
		t.Fatalf("dev/notify.sh queue %s exited non-zero, so the sender refused a call the design names (issue #763):\n%v\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), err, stdout, stderr)
	}
}

// mustResolve runs `resolve` with args and fails the test when the sender exits non-zero: resolving an entry,
// or one that does not exist, is never an error (issue #763).
func (h *notifyHarness) mustResolve(t *testing.T, now int64, args ...string) {
	t.Helper()

	stdout, stderr, err := h.run(t, now, nil, append([]string{"resolve"}, args...)...)
	if err != nil {
		t.Fatalf("dev/notify.sh resolve %s exited non-zero, want 0: resolving an entry removes it, and resolving one that does not exist changes nothing (issue #763):\n%v\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), err, stdout, stderr)
	}
}

// mustSend runs `send` at the fixed clock and fails the test when it exits non-zero: the timer's unit must
// never fail, whatever the send found (ADR 0051). It returns the run's output on both streams, so a case whose
// send went cleanly can pin the line it prints (issue #781, point 4).
func (h *notifyHarness) mustSend(t *testing.T, now int64, extra map[string]string) string {
	t.Helper()

	stdout, stderr, err := h.run(t, now, extra, "send")
	if err != nil {
		t.Fatalf("dev/notify.sh send exited non-zero at the case's clock: a send reports its result on stderr and exits 0, so the timer's unit never fails and the next tick tries again (ADR 0051, issue #763)\n%v\nstdout: %s\nstderr: %s",
			err, stdout, stderr)
	}

	return stdout + stderr
}

// sentMessages returns the text of every message the sender gave the fake curl, in call order, without a
// trailing newline. It is the one thing a test reads: the message is what the maintainer sees (issue #763).
func (h *notifyHarness) sentMessages(t *testing.T) []string {
	t.Helper()

	var messages []string

	for _, call := range h.curlCalls(t) {
		messages = append(messages, strings.TrimSuffix(notifySentText(t, call), "\n"))
	}

	return messages
}

// notifyStatus is what `status` reports: the switch and the number of queued entries. The zone and the last
// send are the sender's to report as it likes, and a case that needs them reads the keys it names (issue #763).
type notifyStatus struct {
	enabled bool
	queued  int
}

// notifyStatusCmp lets cmp compare two statuses.
var notifyStatusCmp = cmp.AllowUnexported(notifyStatus{})

// status runs `status` and reads its output, which may go to either stream: the key/value lines are taken
// from both.
func (h *notifyHarness) status(t *testing.T, now int64) notifyStatus {
	t.Helper()

	stdout, stderr, err := h.run(t, now, nil, "status")
	if err != nil {
		t.Fatalf("dev/notify.sh status exited non-zero: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	return parseNotifyStatus(t, stdout+stderr)
}

// parseNotifyStatus reads `status`'s output, which may go to either stream: the key/value lines are taken
// from both. A missing key or a value that is not the shape above fails the test, since a status that does
// not say what it must is a status a maintainer cannot act on. The switch and the queued count are what a
// case reads; any other line is the sender's own and is not checked.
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
			t.Fatalf("`status` prints no %q line, so it does not report it (issue #763). Its output:\n%s", key, out)
		}

		return got
	}

	field := strings.Fields(value("queued"))
	if len(field) == 0 {
		t.Fatalf("`status` prints %q with no value (issue #763). Its output:\n%s", "queued", out)
	}

	queued, err := strconv.Atoi(field[0])
	if err != nil {
		t.Fatalf("`status` prints %q as %q, which is no number (issue #763). Its output:\n%s", "queued", field[0], out)
	}

	status := notifyStatus{queued: queued}

	switch strings.ToLower(value("enabled")) {
	case "true", "on", "enabled":
		status.enabled = true
	case "false", "off", "disabled":
		status.enabled = false
	default:
		t.Fatalf("`status` prints enabled as %q, which is neither true nor false (issue #763). Its output:\n%s", value("enabled"), out)
	}

	return status
}

// notifyStatusZone returns the zone `status` reports on its tz: line: the zone the sender reads the clock and the
// window in, which is the design's Europe/Amsterdam whenever notify.conf's tz= is no zone (issue #763).
func notifyStatusZone(t *testing.T, h *notifyHarness, now int64) string {
	t.Helper()

	stdout, stderr, err := h.run(t, now, nil, "status")
	if err != nil {
		t.Fatalf("dev/notify.sh status exited non-zero: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	for _, line := range strings.Split(stdout+stderr, "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), "tz") {
			return strings.TrimSpace(value)
		}
	}

	t.Fatalf("`status` prints no tz: line, so it does not report the zone the sender sends in (issue #763). Its output:\n%s", stdout+stderr)

	return ""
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
		t.Errorf("curl's argv is %q, which holds no --fail: without it curl exits 0 on an HTTP error, so the sender would drop entries the bot never accepted (issue #644)",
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

// notifyFormField returns the value one call sends as one form field, decoded as notifySentText decodes the text:
// the `name=value` of a data option of the config on standard input (or of its argv). The second result is false
// when the call sends no such field.
func notifyFormField(call notifyCurlCall, field string) (string, bool) {
	for _, option := range notifyCurlOptions(call) {
		if !strings.HasPrefix(option.name, "data") {
			continue
		}

		if rest, ok := strings.CutPrefix(option.value, field+"="); ok {
			return notifyDecodeValue(rest), true
		}
	}

	return "", false
}

// assertNotifyChatID fails unless every call of curl sends want as its chat_id form field (issue #781, point 2):
// the sender reads TELEGRAM_CHAT_ID from telegram.env, so a message to any other chat - an empty field, a value
// of the case's own invention, the token in its place - is a message the maintainer never gets, whatever its text.
// It is asserted in the cases whose send went cleanly, where the chat id appears nowhere else.
func assertNotifyChatID(t *testing.T, calls []notifyCurlCall, want string) {
	t.Helper()

	if len(calls) == 0 {
		t.Errorf("no call of curl was recorded, so none carries chat_id=%s: every send goes to the chat TELEGRAM_CHAT_ID names in telegram.env (issue #781, point 2)", want)

		return
	}

	for n, call := range calls {
		got, ok := notifyFormField(call, "chat_id")
		if !ok {
			t.Errorf("the %d. call of curl sends no chat_id form field, so the message goes nowhere a maintainer reads (issue #781, point 2)\nargv: %q\nconfig on standard input:\n%s", n+1, call.argv, call.config)

			continue
		}

		if got != want {
			t.Errorf("the %d. call of curl sends chat_id=%q, want %q, the TELEGRAM_CHAT_ID telegram.env holds: the sender hands curl the chat id it read there, so a message to another chat is one the maintainer never gets (issue #781, point 2)\nargv: %q\nconfig on standard input:\n%s",
				n+1, got, want, call.argv, call.config)
		}
	}
}

// TestNotifyQueueAcceptsTheCurrentStateKinds pins the calls the design gives the dispatcher (issue #763): a PR
// with its number and at most six words, a decision on a PR or an issue, a blocker and a restart-ready, each
// accepted while notifications are on, and each becoming the message the design fixes - a digest entry for the
// first two, a single line for the immediate kinds. A text of six words and one of 200 characters are within
// the limits, so a sender that counted one more would refuse the longest the design allows.
func TestNotifyQueueAcceptsTheCurrentStateKinds(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	cases := []struct {
		name string
		args []string
		want string // the one message a send gives
	}{
		{
			name: "a PR",
			args: []string{"pr", "101", "fix the site check"},
			want: notifyDigest([]string{"PR #101 fix the site check"}, nil),
		},
		{
			name: "a PR with six words",
			args: []string{"pr", "101", "one two three four five six"},
			want: notifyDigest([]string{"PR #101 one two three four five six"}, nil),
		},
		{
			name: "a decision on a PR",
			args: []string{"decision", "101", "pr", "Merge before or after the release"},
			want: notifyDigest(nil, [][2]string{{"Decision 1 for PR #101:", "Merge before or after the release"}}),
		},
		{
			name: "a decision on an issue",
			args: []string{"decision", "763", "issue", "Decide the order of the two releases"},
			want: notifyDigest(nil, [][2]string{{"Decision 1 for Issue #763:", "Decide the order of the two releases"}}),
		},
		{
			name: "a blocker",
			args: []string{"blocker", "The publish fails twice"},
			want: "Blocker: The publish fails twice",
		},
		{
			name: "a blocker of 200 characters",
			args: []string{"blocker", strings.Repeat("a", 186) + "ABCDEFGHIJKLMN"},
			want: "Blocker: " + strings.Repeat("a", 186) + "ABCDEFGHIJKLMN",
		},
		{
			name: "a restart-ready",
			args: []string{"restart-ready"},
			want: notifyRestartReadyLine,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)

			h.mustQueue(t, monday-60, tc.args...)
			h.mustSend(t, monday, nil)

			if diff := cmp.Diff([]string{tc.want}, h.sentMessages(t)); diff != "" {
				t.Errorf("dev/notify.sh queue %s then send gave the messages below, want the one the design fixes (-want +got):\n%s\nA PR and a decision are digest entries and an immediate kind is one line of its own (issue #763)",
					strings.Join(tc.args, " "), diff)
			}
		})
	}
}

// TestNotifyQueueRefusesWhatItCannotSend pins the sender's refusals (issues #644 and #763): a kind the design
// dropped, a kind it never had, a PR number that is no number, a decision whose target is neither pr nor issue,
// a PR text of more than six words, and a text that holds a newline, a character outside the allowed set or
// more than 200 characters all exit 2 and queue nothing. A refused text is never echoed either: it may quote
// anything, including a command whose output nobody wants in a log.
func TestNotifyQueueRefusesWhatItCannotSend(t *testing.T) {
	t.Parallel()

	// The kinds the design dropped (issue #763): the moments of the old log are the current state's entries or
	// nothing now, so a dispatcher that still queues one is told it was refused instead of being ignored.
	dropped := []string{"ready", "restart", "ci", "audit", "release", "brief", "urgent"}

	var cases []struct {
		name   string
		args   []string
		echoed []string
	}

	for _, kind := range dropped {
		cases = append(cases, struct {
			name   string
			args   []string
			echoed []string
		}{
			name:   "the dropped kind " + kind,
			args:   []string{kind, "PR #644 91d96b2 ready for merge"},
			echoed: []string{"91d96b2"},
		})
	}

	cases = append(cases,
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "an unknown kind", args: []string{"urgently", "PR #644 91d96b2 ready for merge"}, echoed: []string{"91d96b2"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a PR number that is no number", args: []string{"pr", "101a", "fix the site check"}, echoed: []string{"fix the site check"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a PR number with a sign", args: []string{"pr", "-101", "fix the site check"}, echoed: []string{"fix the site check"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "an empty PR number", args: []string{"pr", "", "fix the site check"}, echoed: []string{"fix the site check"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a decision whose target is neither pr nor issue", args: []string{"decision", "101", "branch", "merge it after the release"}, echoed: []string{"merge it after the release"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a decision number that is no number", args: []string{"decision", "101a", "pr", "merge it after the release"}, echoed: []string{"merge it after the release"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a PR text of seven words", args: []string{"pr", "101", "one two three four five six seven"}, echoed: []string{"one two three four five six seven"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a text with a newline", args: []string{"blocker", "the disk is full\nand a second line"}, echoed: []string{"and a second line"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a text with a dollar sign", args: []string{"blocker", "spent $5 on the run"}, echoed: []string{"spent $5 on the run"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a text with a backtick", args: []string{"blocker", "run `make check` first"}, echoed: []string{"run `make check` first"}},
		struct {
			name   string
			args   []string
			echoed []string
		}{name: "a text of 201 characters", args: []string{"blocker", strings.Repeat("z", 188) + "toolongmarker"}, echoed: []string{"toolongmarker"}},
	)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)

			stdout, stderr, err := h.run(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0), nil, append([]string{"queue"}, tc.args...)...)
			if got := exitStatusOf(t, err); got != 2 {
				t.Fatalf("dev/notify.sh queue with %s exited %d, want 2: a call it cannot send is refused with that status (issues #644 and #763)\nstdout: %s\nstderr: %s",
					tc.name, got, stdout, stderr)
			}

			if queued := h.queueText(t); queued != "" {
				t.Errorf("dev/notify.sh queue queued %q although it refused %s: a refused call is never queued (issue #763)", queued, tc.name)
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

// TestNotifyQueueKeepsOneEntryPerTarget pins the current state's one-entry-per-target rule (issue #763): queuing
// the same PR, or the same decision on the same PR or issue, again replaces its text instead of adding a second
// entry, and the entry keeps the position it was first queued in. Four calls therefore make four entries, and
// the slot's digest holds one line or one numbered decision per entry.
func TestNotifyQueueKeepsOneEntryPerTarget(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)

	h.mustQueue(t, monday-600, "pr", "101", "fix the site check")
	h.mustQueue(t, monday-540, "pr", "102", "add the PDF table")
	h.mustQueue(t, monday-480, "pr", "101", "fix the live site check")
	h.mustQueue(t, monday-420, "decision", "101", "pr", "Merge before or after the release")
	h.mustQueue(t, monday-360, "decision", "763", "issue", "Decide the order of the two releases")
	h.mustQueue(t, monday-300, "decision", "101", "pr", "Merge before the release")

	if got := h.status(t, monday-60).queued; got != 4 {
		t.Errorf("`status` reports %d queued entries after the same PR and the same decision were queued twice each, want 4: queuing a target again replaces its entry, it adds none (issue #763)", got)
	}

	h.mustSend(t, monday, nil)

	want := notifyDigest(
		[]string{"PR #101 fix the live site check", "PR #102 add the PDF table"},
		[][2]string{
			{"Decision 1 for PR #101:", "Merge before the release"},
			{"Decision 2 for Issue #763:", "Decide the order of the two releases"},
		},
	)

	if diff := cmp.Diff([]string{want}, h.sentMessages(t)); diff != "" {
		t.Errorf("the slot's message after a re-queue is not the one the design fixes (-want +got):\n%s\nA re-queued target keeps its entry, its position and its number, and carries the text of the last queue (issue #763)",
			diff)
	}
}

// TestNotifyResolveRemovesTheEntry pins resolve (issue #763): resolving a PR or a decision removes that entry
// before the next slot, the remaining decisions are numbered afresh at send time, and resolving an entry that
// does not exist exits 0 and changes nothing.
func TestNotifyResolveRemovesTheEntry(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)

	h.mustQueue(t, monday-600, "pr", "101", "fix the site check")
	h.mustQueue(t, monday-540, "pr", "102", "add the PDF table")
	h.mustQueue(t, monday-480, "decision", "101", "pr", "Merge before or after the release")
	h.mustQueue(t, monday-420, "decision", "763", "issue", "Decide the order of the two releases")

	h.mustResolve(t, monday-300, "pr", "101")
	h.mustResolve(t, monday-240, "decision", "763", "issue")

	if got := h.status(t, monday-180).queued; got != 2 {
		t.Errorf("`status` reports %d queued entries after two of four were resolved, want 2: resolve removes the entry (issue #763)", got)
	}

	h.mustSend(t, monday, nil)

	want := notifyDigest(
		[]string{"PR #102 add the PDF table"},
		[][2]string{{"Decision 1 for PR #101:", "Merge before or after the release"}},
	)

	if diff := cmp.Diff([]string{want}, h.sentMessages(t)); diff != "" {
		t.Errorf("the slot's message after two resolves is not the one the design fixes (-want +got):\n%s\nA resolved entry is gone at the next slot, and the decisions that remain are numbered 1..D at send time (issue #763)",
			diff)
	}

	// Resolving what is not there is no error and leaves the state as it was: the dispatcher may call it twice.
	before := h.queueText(t)

	h.mustResolve(t, monday+60, "pr", "999")
	h.mustResolve(t, monday+60, "decision", "42", "pr")
	h.mustResolve(t, monday+60, "decision", "102", "issue")

	if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
		t.Errorf("resolving entries that do not exist changed the queue (-want +got):\n%s\nResolving what is not there exits 0 and changes nothing (issue #763)", diff)
	}

	// And the entries that remain still go out at the next slot.
	h.mustSend(t, notifyAt(t, notifyZone, "2026-03-30", 12, 0), nil)

	if diff := cmp.Diff([]string{want, want}, h.sentMessages(t)); diff != "" {
		t.Errorf("the next slot after the resolves sent the wrong messages (-want +got):\n%s\nA resolve leaves the entries it did not name open, and they are the current state the next slot sends again (issue #763)",
			diff)
	}
}

// TestNotifyDropsTheOldQueueFormat pins the queue a VM carries across issue #763: before it, every line was
// <epoch><TAB><kind><TAB><text>, a log of moments with kinds such as ready and urgent, and no subcommand writes that
// any more. A queue file that still holds such lines beside the current state's entries must not count them, must not
// send them, and loses them at the next rewrite of the queue - queue and resolve both rewrite it - so the state a
// dispatcher sees is the current state alone. The sender may say on stderr how many lines it dropped; it never prints
// their text, which may hold anything a dispatch queued.
//
// It is the one test that writes the queue's layout itself (issue #781, point 5, and the package comment's rule): no
// subcommand writes the format of before issue #763 any more, so the only way to prove a rewrite drops it is to plant
// it by hand - the old lines through appendQueueLines and the assertion that greps for them. A case of the current
// state's entries is built through queue and resolve as every other test builds it.
func TestNotifyDropsTheOldQueueFormat(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	// The lines the format of before issue #763 wrote, and the texts of them, which no output may carry.
	old := []string{
		"1764547200\tready\tPR 644 is ready for merge",
		"1764547260\turgent\tThe disk is full and no unit runs",
		"1764547320\tci\tThe audit job failed again",
	}

	oldTexts := []string{
		"PR 644 is ready for merge",
		"The disk is full and no unit runs",
		"The audit job failed again",
	}

	// The current state's own entries, which the sender writes today as <kind><TAB><key><TAB><text>: the calls that
	// queue them, through the sender's own queue (mustQueue), so this test knows the layout of the old format alone,
	// the one no subcommand can write any more.
	current := [][]string{
		{"pr", "101", "fix the site check"},
		{"decision", "101", "pr", "Merge before or after the release"},
	}

	cases := []struct {
		name string
		// rewrite is the call that rewrites the queue: queue and resolve both do.
		rewrite   []string
		prs       []string
		decisions [][2]string
	}{
		{
			name:    "a queue rewrite",
			rewrite: []string{"queue", "pr", "102", "add the PDF table"},
			prs:     []string{"PR #101 fix the site check", "PR #102 add the PDF table"},
			decisions: [][2]string{
				{"Decision 1 for PR #101:", "Merge before or after the release"},
			},
		},
		{
			name:    "a resolve rewrite",
			rewrite: []string{"resolve", "pr", "101"},
			decisions: [][2]string{
				{"Decision 1 for PR #101:", "Merge before or after the release"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)

			for i, args := range current {
				h.mustQueue(t, monday-1200+int64(i)*60, args...)
			}

			// The old format's lines beside them, planted by hand: this is the queue a VM carries across issue #763,
			// and the case's own queue or resolve call below is the rewrite that must drop it.
			h.appendQueueLines(t, old)

			stdout, stderr, err := h.run(t, monday-180, nil, tc.rewrite...)
			if err != nil {
				t.Fatalf("dev/notify.sh %s exited non-zero with a queue that still holds the old format's lines: %v\nstdout: %s\nstderr: %s",
					strings.Join(tc.rewrite, " "), err, stdout, stderr)
			}

			want := len(tc.prs) + len(tc.decisions)

			if got := h.status(t, monday-120).queued; got != want {
				t.Errorf("`status` reports %d queued entries after the rewrite, want %d: the queue holds <epoch><TAB><kind><TAB><text> lines from before issue #763 beside the current state's entries, and the rewrite drops them instead of counting them as work that waits on the maintainer (issue #763)\nqueue:\n%s",
					got, want, h.queueText(t))
			}

			h.mustSend(t, monday, nil)

			if diff := cmp.Diff([]string{notifyDigest(tc.prs, tc.decisions)}, h.sentMessages(t)); diff != "" {
				t.Errorf("the slot after the rewrite sent the messages below (-want +got):\n%s\nThe current state's entries are kept and sent as usual, and the old format's lines are neither sent nor counted (issue #763)",
					diff)
			}

			// The old lines are gone from the queue, and their text never reached the sender's output or a message.
			if queued := h.queueText(t); strings.Contains(queued, "\tready\t") || strings.Contains(queued, "\turgent\t") || strings.Contains(queued, "\tci\t") {
				t.Errorf("the queue still holds an old format's line after the rewrite: the rewrite writes the current state's entries alone, so a queue carried across issue #763 cannot grow them back (issue #763)\nqueue:\n%s", queued)
			}

			out := stdout + stderr
			for _, text := range oldTexts {
				if strings.Contains(out, text) {
					t.Errorf("the sender's output holds %q, the text of an old format's line: the sender may say how many lines it dropped, never their text, which may hold anything a dispatch queued (issue #763)\noutput: %s",
						text, out)
				}

				for _, message := range h.sentMessages(t) {
					if strings.Contains(message, text) {
						t.Errorf("a message holds %q, the text of an old format's line: the dropped lines are never sent (issue #763)\nmessage:\n%s", text, message)
					}
				}
			}
		})
	}
}

// TestNotifySendAtTheWeekdaySlots pins when the digest goes out (issue #763): Monday to Friday, at 10:00,
// 12:00, 14:00, 16:00 and 18:00 local, each slot due for its first ten minutes. Every other tick - ten
// minutes into a slot, between slots, before the window opens, after it closes, and all weekend - sends
// nothing and keeps the queue, which is the whole point of fixed slots: the maintainer gets one message at a
// time that is not a surprise.
func TestNotifySendAtTheWeekdaySlots(t *testing.T) {
	t.Parallel()

	prs := []string{"PR #101 fix the site check"}

	cases := []struct {
		name   string
		date   string
		hour   int
		minute int
		sent   bool
	}{
		{name: "Monday 10:00", date: "2026-03-30", hour: 10, sent: true},
		{name: "Monday 12:05", date: "2026-03-30", hour: 12, minute: 5, sent: true},
		{name: "Monday 14:00", date: "2026-03-30", hour: 14, sent: true},
		{name: "Monday 16:09", date: "2026-03-30", hour: 16, minute: 9, sent: true},
		{name: "Monday 18:00", date: "2026-03-30", hour: 18, sent: true},
		{name: "Monday 10:10", date: "2026-03-30", hour: 10, minute: 10},
		{name: "Monday 11:30", date: "2026-03-30", hour: 11, minute: 30},
		{name: "Monday 09:59", date: "2026-03-30", hour: 9, minute: 59},
		{name: "Monday 18:10", date: "2026-03-30", hour: 18, minute: 10},
		{name: "Monday 19:00", date: "2026-03-30", hour: 19},
		{name: "Tuesday 08:00", date: "2026-03-31", hour: 8},
		{name: "Saturday 12:00", date: "2026-03-28", hour: 12},
		{name: "Sunday 10:00", date: "2026-03-29", hour: 10},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			at := notifyAt(t, notifyZone, tc.date, tc.hour, tc.minute)

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)
			h.mustQueue(t, at-3600, "pr", "101", "fix the site check")

			h.mustSend(t, at, nil)

			if !tc.sent {
				if calls := h.curlCalls(t); len(calls) != 0 {
					t.Errorf("dev/notify.sh send called curl %d time(s) at %s, want none: the digest goes out at the five weekday slots, in the ten minutes each is due, and at no other tick (issue #763)\nmessages: %v",
						len(calls), tc.name, h.sentMessages(t))
				}

				if got := h.status(t, at).queued; got != 1 {
					t.Errorf("`status` reports %d queued entries after a tick at %s sent nothing, want the 1 the open PR makes: a tick that is no slot keeps the queue for the slot that follows (issue #763)", got, tc.name)
				}

				return
			}

			if diff := cmp.Diff([]string{notifyDigest(prs, nil)}, h.sentMessages(t)); diff != "" {
				t.Errorf("the slot at %s sent the wrong message(s) (-want +got):\n%s\nA slot sends the open entries as one digest (issue #763)", tc.name, diff)
			}
		})
	}
}

// TestNotifySendFollowsTheZoneAndNotTheClock pins that the slots are the configured zone's (issue #763):
// notify.conf's tz= decides, and the default is Europe/Amsterdam, across a daylight-saving change in both
// directions; the VM's own clock zone, TZ in the environment, changes nothing. The epochs are built with Go's
// Europe/Amsterdam, and the test first pins its own arithmetic - 10:00 CEST is 08:00 UTC and 10:00 CET is
// 09:00 UTC - so a case cannot pass by comparing two of the same mistake.
func TestNotifySendFollowsTheZoneAndNotTheClock(t *testing.T) {
	t.Parallel()

	for _, offset := range []struct {
		name string
		got  int64
		want time.Time
	}{
		{
			name: "Monday 2026-03-30 10:00 CEST is 08:00 UTC",
			got:  notifyAt(t, notifyZone, "2026-03-30", 10, 0),
			want: time.Date(2026, 3, 30, 8, 0, 0, 0, time.UTC),
		},
		{
			name: "Monday 2026-10-26 10:00 CET is 09:00 UTC",
			got:  notifyAt(t, notifyZone, "2026-10-26", 10, 0),
			want: time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC),
		},
	} {
		if offset.got != offset.want.Unix() {
			t.Fatalf("this test's own clock is wrong: %s, but it computed %d, want %d: without the offset the daylight-saving cases below pin nothing (issue #763)",
				offset.name, offset.got, offset.want.Unix())
		}
	}

	cases := []struct {
		name string
		// zone is the tz= line the settings hold; "" leaves it out, which is the design's default.
		zone string
		// date, hour and minute are the local wall clock of the fake clock, in the zone the case reads it in:
		// the settings' own when zone is set, Europe/Amsterdam for the default, UTC for the tz=UTC case.
		date   string
		hour   int
		minute int
		// envTZ is the TZ the run gets in its environment, the VM's clock zone, which must change nothing.
		envTZ string
		sent  bool
	}{
		{name: "10:00 CEST on the Monday after the change", zone: notifyZone, date: "2026-03-30", hour: 10, sent: true},
		{name: "11:00 CEST on that Monday is no slot", zone: notifyZone, date: "2026-03-30", hour: 11},
		{name: "10:00 CET on the Monday after the change back", zone: notifyZone, date: "2026-10-26", hour: 10, sent: true},
		{name: "09:00 CET on that Monday is no slot", zone: notifyZone, date: "2026-10-26", hour: 9},
		{name: "the default zone is Europe/Amsterdam", date: "2026-03-30", hour: 10, sent: true},
		{name: "the default zone's 11:00 is no slot", date: "2026-03-30", hour: 11},
		{name: "tz=UTC makes 10:00 UTC a slot", zone: "UTC", date: "2026-03-30", hour: 10, sent: true},
		{name: "tz=UTC's 11:00 is no slot", zone: "UTC", date: "2026-03-30", hour: 11},
		{name: "a VM clock in UTC changes nothing", date: "2026-03-30", hour: 10, envTZ: "UTC", sent: true},
		{name: "a VM clock in UTC sends nothing at the default zone's 11:00", date: "2026-03-30", hour: 11, envTZ: "UTC"},
		{name: "a VM clock in New York changes nothing", date: "2026-03-30", hour: 10, envTZ: "America/New_York", sent: true},
		{name: "a VM clock in New York sends nothing at the default zone's 11:00", date: "2026-03-30", hour: 11, envTZ: "America/New_York"},
		{name: "tz=UTC beats a VM clock in New York", zone: "UTC", date: "2026-03-30", hour: 10, envTZ: "America/New_York", sent: true},
		{name: "tz=UTC sends nothing at 11:00 UTC", zone: "UTC", date: "2026-03-30", hour: 11, envTZ: "America/New_York"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			readZone := notifyZone
			if tc.zone != "" {
				readZone = tc.zone
			}

			at := notifyAt(t, readZone, tc.date, tc.hour, tc.minute)

			extra := map[string]string{}
			if tc.envTZ != "" {
				extra["TZ"] = tc.envTZ
			}

			h := newNotifyHarness(t)
			if tc.zone == "" {
				h.enable(t)
			} else {
				h.enableIn(t, tc.zone)
			}
			h.writeValidSecrets(t)
			h.mustQueue(t, at-3600, "pr", "101", "fix the site check")

			h.mustSend(t, at, extra)

			if !tc.sent {
				if calls := h.curlCalls(t); len(calls) != 0 {
					t.Errorf("dev/notify.sh send called curl %d time(s) at %s, want none: the slots are the zone notify.conf names (Europe/Amsterdam when it names none), never the VM's clock zone (issue #763)\nmessages: %v",
						len(calls), tc.name, h.sentMessages(t))
				}

				return
			}

			if diff := cmp.Diff([]string{notifyDigest([]string{"PR #101 fix the site check"}, nil)}, h.sentMessages(t)); diff != "" {
				t.Errorf("the slot at %s sent the wrong message(s) (-want +got):\n%s\nThe slot is the configured zone's, and the VM's clock zone changes nothing (issue #763)", tc.name, diff)
			}
		})
	}
}

// TestNotifyFallsBackToAmsterdamForASettingsZoneThatIsNoZone pins the zone's fallback (issue #763): the sender reads
// the zone from notify.conf's tz=, and a value that is no zone of the tz database falls back to Europe/Amsterdam.
// Left as it stands, such a value is worse than useless: date reads a zone it cannot parse as UTC without a word, so
// the slots would move to UTC's ticks, and a tz= a maintainer mistyped would quietly change when the digest goes out.
// An absolute path, a path that climbs out of the zoneinfo tree, a directory, a name with a character outside the set,
// a name no zoneinfo file answers to, and a file under zoneinfo that is no zone at all all leave the slots
// Amsterdam's - a digest at 10:00 Amsterdam, which is 08:00 UTC that Monday, and nothing at 11:00.
func TestNotifyFallsBackToAmsterdamForASettingsZoneThatIsNoZone(t *testing.T) {
	t.Parallel()

	ten := notifyAt(t, notifyZone, "2026-03-30", 10, 0)
	eleven := notifyAt(t, notifyZone, "2026-03-30", 11, 0)

	// This test's own arithmetic, before it pins the sender's: 10:00 Amsterdam on that Monday is 08:00 UTC toward
	// the end of March, so a sender that fell back to UTC sends nothing at that instant and the cases below could
	// not tell the two zones apart.
	if want := time.Date(2026, 3, 30, 8, 0, 0, 0, time.UTC).Unix(); ten != want {
		t.Fatalf("this test's own clock is wrong: 10:00 Amsterdam on 2026-03-30 is %d, but 08:00 UTC is %d: without the offset the fallback cases below pin nothing (issue #763)",
			ten, want)
	}

	cases := []struct {
		name string
		zone string
		// needs is a file under the zoneinfo directory the case can only be built when the machine has it. It is a
		// file, not a zone: zone.tab is a table of the zones and leapseconds a table of the leap seconds, neither
		// with the TZif header a zone file opens with, and date reads what it cannot parse as UTC.
		needs string
	}{
		{name: "a path that climbs out of the zoneinfo tree", zone: "../../etc/passwd"},
		{name: "an absolute path", zone: "/etc/localtime"},
		{name: "a directory", zone: "Europe"},
		{name: "a name no zoneinfo file answers to", zone: "Nowhere/City"},
		{name: "a character outside the allowed set", zone: "Europe/Amst$rdam"},
		{name: "a file under zoneinfo that is no zone", zone: "zone.tab", needs: "/usr/share/zoneinfo/zone.tab"},
		{name: "a file under zoneinfo that is no zone and whose name the set allows", zone: "leapseconds", needs: "/usr/share/zoneinfo/leapseconds"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.needs != "" {
				if _, err := os.Stat(tc.needs); err != nil {
					t.Skipf("this machine has no %s, so the case cannot plant a file under zoneinfo that is no zone (issue #763)", tc.needs)
				}
			}

			h := newNotifyHarness(t)
			h.enableIn(t, tc.zone)
			h.writeValidSecrets(t)
			h.mustQueue(t, ten-3600, "pr", "101", "fix the site check")

			if got := notifyStatusZone(t, h, ten-60); got != notifyZone {
				t.Errorf("`status` reports tz: %s with tz=%s in notify.conf, want %s: a tz= that is no zone is ignored and the design's zone stands, so a mistyped or planted value cannot move the slots to whatever date answers with (issue #763)",
					got, tc.zone, notifyZone)
			}

			h.mustSend(t, ten, nil)

			if diff := cmp.Diff([]string{notifyDigest([]string{"PR #101 fix the site check"}, nil)}, h.sentMessages(t)); diff != "" {
				t.Errorf("the send at 10:00 Amsterdam with tz=%s gave the messages below (-want +got):\n%s\nA tz= that is no zone falls back to Europe/Amsterdam, so the slot is Amsterdam's 10:00 - 08:00 UTC that Monday - and not UTC's (issue #763)",
					tc.zone, diff)
			}

			h.mustSend(t, eleven, nil)

			if got := len(h.sentMessages(t)); got != 1 {
				t.Errorf("the send at 11:00 Amsterdam with tz=%s called curl %d time(s) in all, want the 1 of the 10:00 slot: 11:00 is no slot in the zone the sender fell back to (issue #763)\nmessages: %v",
					tc.zone, got, h.sentMessages(t))
			}
		})
	}
}

// TestNotifySendsOneDigestPerSlot pins the current state across slots (issue #763): the first send in a slot
// sends the digest and a second tick of the same slot sends nothing more; the entries stay open, so the next
// slot sends them again; and an entry the dispatcher resolved is gone from it.
func TestNotifySendsOneDigestPerSlot(t *testing.T) {
	t.Parallel()

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)
	h.mustQueue(t, notifyAt(t, notifyZone, "2026-03-30", 9, 0), "pr", "101", "fix the site check")

	ten := notifyAt(t, notifyZone, "2026-03-30", 10, 0)
	out := h.mustSend(t, ten, nil)

	// The chat the message goes to: the case's own invented chat id, which telegram.env holds and nothing else in
	// a passing send names (issue #781, point 2).
	assertNotifyChatID(t, h.curlCalls(t), notifyFakeChatID)

	// The line the tick prints when it went cleanly, pinned positively: the negative check of the runs that could
	// not finish formats the same constant, so a change of wording breaks both (issue #781, point 4).
	if line := fmt.Sprintf(notifySlotSent, "2026-03-30 10:00"); !strings.Contains(out, line) {
		t.Errorf("the 10:00 slot's send prints no %q, so a maintainer reading the timer's log cannot tell a slot that went cleanly from one that did not (issue #781, point 4)\noutput: %s",
			line, out)
	}

	first := h.sentMessages(t)
	if len(first) != 1 {
		t.Fatalf("the 10:00 slot called curl %d time(s), want 1: one slot is one message (issue #763)", len(first))
	}

	// The next tick of the same slot: the timer runs every five minutes, so the slot's second tick has to be
	// recognised as one already sent.
	h.mustSend(t, ten+300, nil)

	if got := len(h.sentMessages(t)); got != 1 {
		t.Errorf("a second send in the same slot called curl %d time(s) in all, want the 1 of the first: a slot sends once, whatever the timer's tick (issue #763)", got)
	}

	if got := h.status(t, ten+300).queued; got != 1 {
		t.Errorf("`status` reports %d queued entries after the slot sent the open PR, want 1: the digest is the current state, and its entries stay open until the dispatcher resolves them (issue #763)", got)
	}

	// The next slot: the open PR goes out again, in the same words.
	noon := notifyAt(t, notifyZone, "2026-03-30", 12, 0)
	h.mustSend(t, noon, nil)

	if diff := cmp.Diff([]string{first[0], first[0]}, h.sentMessages(t)); diff != "" {
		t.Errorf("the 12:00 slot sent the wrong messages (-want +got):\n%s\nAn open entry is part of the current state, so every slot sends it again until it is resolved (issue #763)", diff)
	}

	// A resolved entry is gone from the next slot.
	h.mustResolve(t, noon+60, "pr", "101")
	h.mustSend(t, notifyAt(t, notifyZone, "2026-03-30", 14, 0), nil)

	if got := len(h.sentMessages(t)); got != 2 {
		t.Errorf("the 14:00 slot called curl %d time(s) in all, want the 2 of the earlier slots: with no PR and no decision open the slot sends nothing at all (issue #763)\nmessages: %v",
			got, h.sentMessages(t))
	}

	h.mustQueue(t, notifyAt(t, notifyZone, "2026-03-30", 15, 0), "decision", "101", "pr", "Merge before or after the release")
	h.mustSend(t, notifyAt(t, notifyZone, "2026-03-30", 16, 0), nil)

	want := notifyDigest(nil, [][2]string{{"Decision 1 for PR #101:", "Merge before or after the release"}})
	if diff := cmp.Diff([]string{first[0], first[0], want}, h.sentMessages(t)); diff != "" {
		t.Errorf("the 16:00 slot sent the wrong messages (-want +got):\n%s\nAn open decision is part of the current state the slot sends (issue #763)", diff)
	}
}

// TestNotifyDigestIsTheCurrentStateInTheDesignsFormat pins the message exactly (issue #763, ADR 0051): the
// header with the count of each non-empty section, in the singular for one ("There is 1 PR and 2 Decisions",
// "There are 2 PRs and 1 Decision", the maintainer on 2026-11-30), a blank line, the PRs in the order they
// were first queued, a blank line and the decisions in that order, each numbered 1..D as it is sent. An empty
// section is left out with the blank line before it and its count. The message holds no time and no date: it
// is the state, not a log of moments.
func TestNotifyDigestIsTheCurrentStateInTheDesignsFormat(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	cases := []struct {
		name string
		// queue runs the queue calls of the case; resolve, after them, the resolves.
		queue [][]string
		// resolve runs after queue, before the send.
		resolve [][]string
		want    string
	}{
		{
			name: "two PRs and two decisions",
			queue: [][]string{
				{"pr", "101", "fix the site check"},
				{"pr", "102", "add the PDF table"},
				{"decision", "101", "pr", "Merge before or after the release"},
				{"decision", "763", "issue", "Decide the order of the two releases"},
			},
			want: strings.Join([]string{
				"There are 2 PRs and 2 Decisions waiting on you:",
				"",
				"PR #101 fix the site check",
				"PR #102 add the PDF table",
				"",
				"Decision 1 for PR #101:",
				"Merge before or after the release",
				"Decision 2 for Issue #763:",
				"Decide the order of the two releases",
			}, "\n"),
		},
		{
			name: "one PR and one decision",
			queue: [][]string{
				{"pr", "101", "fix the site check"},
				{"decision", "101", "pr", "Merge before or after the release"},
			},
			want: strings.Join([]string{
				"There is 1 PR and 1 Decision waiting on you:",
				"",
				"PR #101 fix the site check",
				"",
				"Decision 1 for PR #101:",
				"Merge before or after the release",
			}, "\n"),
		},
		{
			name: "one PR and two decisions",
			queue: [][]string{
				{"pr", "101", "fix the site check"},
				{"decision", "101", "pr", "Merge before or after the release"},
				{"decision", "763", "issue", "Decide the order of the two releases"},
			},
			want: strings.Join([]string{
				"There is 1 PR and 2 Decisions waiting on you:",
				"",
				"PR #101 fix the site check",
				"",
				"Decision 1 for PR #101:",
				"Merge before or after the release",
				"Decision 2 for Issue #763:",
				"Decide the order of the two releases",
			}, "\n"),
		},
		{
			name: "two PRs and one decision",
			queue: [][]string{
				{"pr", "101", "fix the site check"},
				{"pr", "102", "add the PDF table"},
				{"decision", "101", "pr", "Merge before or after the release"},
			},
			want: strings.Join([]string{
				"There are 2 PRs and 1 Decision waiting on you:",
				"",
				"PR #101 fix the site check",
				"PR #102 add the PDF table",
				"",
				"Decision 1 for PR #101:",
				"Merge before or after the release",
			}, "\n"),
		},
		{
			name:  "one PR and no decision",
			queue: [][]string{{"pr", "101", "fix the site check"}},
			want: strings.Join([]string{
				"There is 1 PR waiting on you:",
				"",
				"PR #101 fix the site check",
			}, "\n"),
		},
		{
			name:  "no PR and one decision",
			queue: [][]string{{"decision", "763", "issue", "Decide the order of the two releases"}},
			want: strings.Join([]string{
				"There is 1 Decision waiting on you:",
				"",
				"Decision 1 for Issue #763:",
				"Decide the order of the two releases",
			}, "\n"),
		},
		{
			name: "no PR and two decisions",
			queue: [][]string{
				{"decision", "101", "pr", "Merge before or after the release"},
				{"decision", "763", "issue", "Decide the order of the two releases"},
			},
			want: strings.Join([]string{
				"There are 2 Decisions waiting on you:",
				"",
				"Decision 1 for PR #101:",
				"Merge before or after the release",
				"Decision 2 for Issue #763:",
				"Decide the order of the two releases",
			}, "\n"),
		},
		{
			name: "the counts are computed at send time",
			queue: [][]string{
				{"pr", "101", "fix the site check"},
				{"pr", "102", "add the PDF table"},
				{"decision", "101", "pr", "Merge before or after the release"},
			},
			resolve: [][]string{{"pr", "101"}, {"decision", "101", "pr"}},
			want: strings.Join([]string{
				"There is 1 PR waiting on you:",
				"",
				"PR #102 add the PDF table",
			}, "\n"),
		},
		{
			name: "the decisions are numbered at send time",
			queue: [][]string{
				{"decision", "101", "pr", "Merge before or after the release"},
				{"decision", "102", "pr", "Merge it after the release"},
				{"decision", "763", "issue", "Decide the order of the two releases"},
			},
			resolve: [][]string{{"decision", "101", "pr"}},
			want: strings.Join([]string{
				"There are 2 Decisions waiting on you:",
				"",
				"Decision 1 for PR #102:",
				"Merge it after the release",
				"Decision 2 for Issue #763:",
				"Decide the order of the two releases",
			}, "\n"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)

			for i, args := range tc.queue {
				h.mustQueue(t, monday-3600+int64(i)*60, args...)
			}

			for i, args := range tc.resolve {
				h.mustResolve(t, monday-1200+int64(i)*60, args...)
			}

			h.mustSend(t, monday, nil)

			messages := h.sentMessages(t)
			if len(messages) != 1 {
				t.Fatalf("the slot called curl %d time(s), want 1: the open entries are one digest (issue #763)\nmessages: %v", len(messages), messages)
			}

			if messages[0] != tc.want {
				t.Errorf("the digest is not the message the design fixes (issue #763).\ngot:\n%s\nwant:\n%s", messages[0], tc.want)
			}

			// The message is the state, not a log: no time, no date, no trailing blank line.
			for _, banned := range []string{"UTC", "2026", "10:00", "CEST", "CET"} {
				if strings.Contains(messages[0], banned) {
					t.Errorf("the digest holds %q, a time or a date: the message is the current state, with no time and no date (issue #763)\nmessage:\n%s", banned, messages[0])
				}
			}

			// One trailing newline is the form field's own; a blank line at the end is not, so only the latter is
			// refused.
			raw := notifySentText(t, h.curlCalls(t)[0])
			if strings.HasSuffix(raw, "\n\n") {
				t.Errorf("the digest ends with a blank line: the message ends with its last line (issue #763)\nmessage:\n%s", raw)
			}
		})
	}
}

// TestNotifySendsNothingAtASlotWithNothingOpen pins the quiet slot (issue #763): with no PR and no decision open
// and no immediate entry waiting, the slot sends nothing at all - no message, no call of curl - so the
// maintainer is not woken by a digest that says nothing.
func TestNotifySendsNothingAtASlotWithNothingOpen(t *testing.T) {
	t.Parallel()

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)

	h.mustSend(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0), nil)

	if calls := h.curlCalls(t); len(calls) != 0 {
		t.Errorf("dev/notify.sh send called curl %d time(s) at a slot with nothing open, want none: with no PR and no decision open the slot sends nothing at all (issue #763)\nmessages: %v",
			len(calls), h.sentMessages(t))
	}
}

// TestNotifySendsAnImmediateEntryAtOnce pins the immediate kinds inside the window (issue #763): a blocker or a
// restart-ready that is queued between slots goes out at once as one single-line message of its own, and it
// leaves the queue once sent. Identical blocker text is queued once, two restart-readies make one line, and an
// open PR waits for its slot while the blocker goes out.
func TestNotifySendsAnImmediateEntryAtOnce(t *testing.T) {
	t.Parallel()

	betweenSlots := notifyAt(t, notifyZone, "2026-03-30", 11, 25)

	cases := []struct {
		name string
		// queue runs the queue calls of the case, at 11:20.
		queue [][]string
		want  []string // the messages the send gives, in order
	}{
		{
			name:  "a blocker",
			queue: [][]string{{"blocker", "The publish fails twice"}},
			want:  []string{"Blocker: The publish fails twice"},
		},
		{
			name:  "a restart-ready",
			queue: [][]string{{"restart-ready"}},
			want:  []string{notifyRestartReadyLine},
		},
		{
			name:  "the same blocker twice",
			queue: [][]string{{"blocker", "The publish fails twice"}, {"blocker", "The publish fails twice"}},
			want:  []string{"Blocker: The publish fails twice"},
		},
		{
			name:  "two different blockers",
			queue: [][]string{{"blocker", "The publish fails twice"}, {"blocker", "The disk is full"}},
			want:  []string{"Blocker: The publish fails twice", "Blocker: The disk is full"},
		},
		{
			name:  "a restart-ready twice",
			queue: [][]string{{"restart-ready"}, {"restart-ready"}},
			want:  []string{notifyRestartReadyLine},
		},
		{
			name:  "a blocker and a restart-ready",
			queue: [][]string{{"blocker", "The publish fails twice"}, {"restart-ready"}},
			want:  []string{"Blocker: The publish fails twice", notifyRestartReadyLine},
		},
		{
			name:  "an open PR waits for its slot while the blocker goes out",
			queue: [][]string{{"pr", "101", "fix the site check"}, {"blocker", "The publish fails twice"}},
			want:  []string{"Blocker: The publish fails twice"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)

			for i, args := range tc.queue {
				h.mustQueue(t, betweenSlots-300+int64(i)*60, args...)
			}

			out := h.mustSend(t, betweenSlots, nil)

			// The chat the message goes to: the case's own invented chat id, which telegram.env holds and nothing else
			// in a passing send names (issue #781, point 2).
			assertNotifyChatID(t, h.curlCalls(t), notifyFakeChatID)

			// The line an immediate send prints when everything it picked went out, pinned positively: the negative
			// check of the runs that could not finish formats the same constant (issue #781, point 4).
			if !strings.Contains(out, notifyImmediateSent) {
				t.Errorf("the send between slots prints no %q although every immediate entry went out and left the queue, so a maintainer reading the timer's log cannot tell it from a tick that posted nothing (issue #781, point 4)\noutput: %s",
					notifyImmediateSent, out)
			}

			if diff := cmp.Diff(tc.want, h.sentMessages(t)); diff != "" {
				t.Errorf("the send between slots gave the messages below, want one single-line message per immediate entry (-want +got):\n%s\nA blocker and a restart-ready are sent at once inside the window, and an open PR waits for its slot (issue #763)",
					diff)
			}

			// What was sent is gone; an open PR stays.
			h.mustSend(t, betweenSlots+300, nil)

			if diff := cmp.Diff(tc.want, h.sentMessages(t)); diff != "" {
				t.Errorf("the tick after the immediate send sent something more (-want +got):\n%s\nAn immediate entry is removed once sent, so the next tick finds nothing to send (issue #763)",
					diff)
			}
		})
	}

	// An immediate entry goes out at once anywhere inside the window, up to the last tick before 18:00.
	t.Run("a blocker at 17:55", func(t *testing.T) {
		t.Parallel()

		at := notifyAt(t, notifyZone, "2026-03-30", 17, 55)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, at-60, "blocker", "The disk is full")

		h.mustSend(t, at, nil)

		if diff := cmp.Diff([]string{"Blocker: The disk is full"}, h.sentMessages(t)); diff != "" {
			t.Errorf("a blocker queued at 17:55 gave the messages below (-want +got):\n%s\nThe window of the immediate kinds runs from 10:00 up to, but not including, 18:00 local, and a blocker inside it goes out at once (issue #763)", diff)
		}
	})

	// 18:00 is the last slot, not the window's open end: a blocker queued after the 18:00 slot went out waits for
	// the next weekday's 10:00 message, and the tick that finds it sends it no sooner.
	t.Run("a blocker queued after the 18:00 slot waits for the next weekday's", func(t *testing.T) {
		t.Parallel()

		slot := notifyAt(t, notifyZone, "2026-03-30", 18, 0)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, slot-3600, "pr", "101", "fix the site check")

		h.mustSend(t, slot, nil)

		slotMessage := notifyDigest([]string{"PR #101 fix the site check"}, nil)
		if diff := cmp.Diff([]string{slotMessage}, h.sentMessages(t)); diff != "" {
			t.Fatalf("the 18:00 slot gave the messages below (-want +got):\n%s\nThe 18:00 slot sends the open entries as one digest, whether or not an immediate entry waits (issue #763)", diff)
		}

		// Queued at 18:03, and the timer's next tick is 18:05: inside the old ten-minute tail of the slot, which
		// is past the window the immediate kinds go out in.
		h.mustQueue(t, slot+180, "blocker", "The disk is full")
		h.mustSend(t, slot+300, nil)

		if diff := cmp.Diff([]string{slotMessage}, h.sentMessages(t)); diff != "" {
			t.Errorf("the 18:05 tick gave the messages below (-want +got):\n%s\nAn immediate entry goes out at once only from 10:00 to before 18:00 in the zone, so one queued at 18:03 is not sent at 18:05; it leads the next weekday's slot (issue #763)", diff)
		}

		if got := h.status(t, slot+300).queued; got != 2 {
			t.Errorf("`status` reports %d queued entries after the 18:05 tick, want the 2 of the open PR and the blocker: a tick that sends nothing keeps the queue (issue #763)", got)
		}

		// Tuesday's 10:00 is the next slot: the blocker's line leads the digest, and the send removes it.
		tuesday := notifyAt(t, notifyZone, "2026-03-31", 10, 0)
		h.mustSend(t, tuesday, nil)

		want := "Blocker: The disk is full\n\n" + slotMessage
		if diff := cmp.Diff([]string{slotMessage, want}, h.sentMessages(t)); diff != "" {
			t.Errorf("the next weekday's 10:00 slot gave the messages below (-want +got):\n%s\nThe immediate entries inside the window's hours only go out at once between 10:00 and 18:00, and one queued after that leads the next weekday's 10:00 message - its line, a blank line, the digest (issue #763)", diff)
		}

		if got := h.status(t, tuesday+60).queued; got != 1 {
			t.Errorf("`status` reports %d queued entries after the next weekday's slot, want the 1 open PR: the blocker is removed by the send that led with it (issue #763)", got)
		}
	})
}

// TestNotifySendsAtMostThreeImmediatePostsPerTick pins the cap on the immediate posts (issue #763): a tick that
// finds many immediate entries posts the three oldest and keeps the rest, because one send holds the queue's lock
// for a few seconds per call of curl, and a backlog of them would hold it for longer than the five minutes after which
// such a lock is stale - another run would then clear the lock of a live send. The three that went out are removed,
// the next tick posts the two that stayed, and a tick with nothing left calls curl no more.
func TestNotifySendsAtMostThreeImmediatePostsPerTick(t *testing.T) {
	t.Parallel()

	betweenSlots := notifyAt(t, notifyZone, "2026-03-30", 11, 25)

	blockers := []string{
		"The publish fails twice",
		"The disk is full",
		"The audit publishes nothing",
		"The VM has no swap left",
		"The release gate fails",
	}

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)

	for i, text := range blockers {
		h.mustQueue(t, betweenSlots-600+int64(i)*60, "blocker", text)
	}

	h.mustSend(t, betweenSlots, nil)

	first := make([]string, 0, 3)
	for _, text := range blockers[:3] {
		first = append(first, "Blocker: "+text)
	}

	if diff := cmp.Diff(first, h.sentMessages(t)); diff != "" {
		t.Errorf("the tick with five blockers queued gave the messages below, want the three oldest (-want +got):\n%s\nOne tick posts at most three immediate entries and keeps the rest, so the send never holds the queue's lock long enough for another run to clear it as stale; the oldest go first (issue #763)",
			diff)
	}

	if got := h.status(t, betweenSlots+60).queued; got != 2 {
		t.Errorf("`status` reports %d queued entries after the tick posted three of the five, want the 2 the cap kept: the entries a tick did not send stay queued for the next tick (issue #763)", got)
	}

	// The next tick posts the two that stayed.
	h.mustSend(t, betweenSlots+300, nil)

	all := append(slices.Clone(first), "Blocker: "+blockers[3], "Blocker: "+blockers[4])

	if diff := cmp.Diff(all, h.sentMessages(t)); diff != "" {
		t.Errorf("the next tick gave the messages below, want the two the cap left (-want +got):\n%s\nThe entries a tick kept are the next tick's, in the order they were queued (issue #763)", diff)
	}

	// And nothing is left: a third tick posts nothing at all.
	h.mustSend(t, betweenSlots+600, nil)

	if got := len(h.sentMessages(t)); got != len(all) {
		t.Errorf("the tick after the queue emptied called curl %d time(s) in all, want the %d of the two ticks that sent: an immediate entry is removed by the tick that posts it (issue #763)\nmessages: %v",
			got, len(all), h.sentMessages(t))
	}

	if got := h.status(t, betweenSlots+660).queued; got != 0 {
		t.Errorf("`status` reports %d queued entries after every blocker was posted, want 0 (issue #763)", got)
	}
}

// TestNotifyKeepsAnImmediateEntryOutsideTheWindow pins the other half of the immediate kinds (issue #763):
// outside the window - all weekend, and before 10:00 on a weekday - nothing is sent at all, and the entries
// wait; the next slot's message leads with their lines, then the digest, and they are removed by that send.
func TestNotifyKeepsAnImmediateEntryOutsideTheWindow(t *testing.T) {
	t.Parallel()

	saturday := notifyAt(t, notifyZone, "2026-03-28", 12, 0)
	mondayEarly := notifyAt(t, notifyZone, "2026-03-30", 8, 0)
	mondaySlot := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)

	h.mustQueue(t, saturday-3600, "pr", "101", "fix the site check")
	h.mustQueue(t, saturday-3600, "blocker", "The publish fails twice")
	h.mustQueue(t, saturday-3000, "restart-ready")

	h.mustSend(t, saturday, nil)
	h.mustSend(t, mondayEarly, nil)

	if calls := h.curlCalls(t); len(calls) != 0 {
		t.Errorf("dev/notify.sh send called curl %d time(s) outside the window, want none: at the weekend and before a weekday's 10:00 slot nothing is ever sent, and the queue is kept (issue #763)\nmessages: %v",
			len(calls), h.sentMessages(t))
	}

	if got := h.status(t, mondayEarly).queued; got != 3 {
		t.Errorf("`status` reports %d queued entries outside the window, want the 3 that were queued: an entry outside the window waits for the next slot (issue #763)", got)
	}

	h.mustSend(t, mondaySlot, nil)

	want := "Blocker: The publish fails twice\n" + notifyRestartReadyLine + "\n\n" +
		notifyDigest([]string{"PR #101 fix the site check"}, nil)

	if diff := cmp.Diff([]string{want}, h.sentMessages(t)); diff != "" {
		t.Errorf("the first slot's message is not the one the design fixes (-want +got):\n%s\nThe immediate entries that waited outside the window lead the slot's message - their lines, a blank line, the digest - and are removed by that send (issue #763)",
			diff)
	}

	if got := h.status(t, mondaySlot).queued; got != 1 {
		t.Errorf("`status` reports %d queued entries after the slot sent the immediate entries and the digest, want the 1 open PR: the immediate entries are removed once sent, and the PR stays open (issue #763)", got)
	}

	// The same slot's next tick sends nothing: the immediate entries are gone and the slot has gone out.
	h.mustSend(t, mondaySlot+300, nil)

	if got := len(h.sentMessages(t)); got != 1 {
		t.Errorf("a second tick of the slot called curl %d time(s) in all, want the 1 of the slot: the immediate entries are removed by the slot's send, and the slot is sent (issue #763)\nmessages: %v",
			got, h.sentMessages(t))
	}

	// The next slot sends the digest alone.
	h.mustSend(t, notifyAt(t, notifyZone, "2026-03-30", 12, 0), nil)

	digest := notifyDigest([]string{"PR #101 fix the site check"}, nil)
	if diff := cmp.Diff([]string{want, digest}, h.sentMessages(t)); diff != "" {
		t.Errorf("the 12:00 slot sent the wrong messages (-want +got):\n%s\nThe immediate entries are gone after the slot that led with them (issue #763)", diff)
	}

	// A slot with only immediate entries pending sends just their lines, with no digest around them.
	t.Run("a slot with only an immediate entry", func(t *testing.T) {
		t.Parallel()

		slot := notifyAt(t, notifyZone, "2026-03-31", 10, 0)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, slot-3600, "blocker", "The publish fails twice")

		h.mustSend(t, slot, nil)

		if diff := cmp.Diff([]string{"Blocker: The publish fails twice"}, h.sentMessages(t)); diff != "" {
			t.Errorf("a slot with only a blocker pending gave the messages below (-want +got):\n%s\nWith no PR and no decision open the message is just the immediate lines (issue #763)", diff)
		}
	})
}

// TestNotifySwitchTurnsNotificationsOnAndOff pins the switch (issue #763): without a settings file
// notifications are off and nothing is queued, `on` and `off` write enabled and keep the zone the file holds,
// and `status` reports the switch and the queued count without ever printing an entry's text or a secret.
func TestNotifySwitchTurnsNotificationsOnAndOff(t *testing.T) {
	t.Parallel()

	t.Run("no settings file: off and nothing queued", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)

		want := notifyStatus{enabled: false, queued: 0}

		if diff := cmp.Diff(want, h.status(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0)), notifyStatusCmp); diff != "" {
			t.Errorf("dev/notify.sh status reports the wrong state without a settings file (-want +got):\n%s\nAn absent settings file means notifications are off, with nothing queued (issue #763)", diff)
		}
	})

	t.Run("on keeps the zone the file holds and drops digest_minutes", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=false", "tz=UTC", "digest_minutes=45")

		if _, stderr, err := h.run(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0), nil, "on"); err != nil {
			t.Fatalf("dev/notify.sh on exited non-zero: %v\nstderr: %s", err, stderr)
		}

		want := map[string]string{"enabled": "true", "tz": "UTC"}
		if diff := cmp.Diff(want, h.settings(t)); diff != "" {
			t.Errorf("dev/notify.sh on wrote the settings below (-want +got):\n%s\non writes the switch and keeps the zone the file held, and drops the digest_minutes= line an installed file still carries: the redesign removed it, and no installed file may need editing by hand (issue #763)",
				diff)
		}
	})

	t.Run("off keeps the zone the file holds and drops digest_minutes", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=true", "tz=UTC", "digest_minutes=45")

		if _, stderr, err := h.run(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0), nil, "off"); err != nil {
			t.Fatalf("dev/notify.sh off exited non-zero: %v\nstderr: %s", err, stderr)
		}

		want := map[string]string{"enabled": "false", "tz": "UTC"}
		if diff := cmp.Diff(want, h.settings(t)); diff != "" {
			t.Errorf("dev/notify.sh off wrote the settings below (-want +got):\n%s\noff writes the switch and keeps the zone the file held, and drops the digest_minutes= line an installed file still carries: the redesign removed it, and no installed file may need editing by hand (issue #763)",
				diff)
		}
	})

	t.Run("status reports the queue's count, never an entry's text nor a secret", func(t *testing.T) {
		t.Parallel()

		monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")
		h.mustQueue(t, monday-3500, "blocker", "The publish fails twice")

		stdout, stderr, err := h.run(t, monday-60, nil, "status")
		if err != nil {
			t.Fatalf("dev/notify.sh status exited non-zero:\n%v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		out := stdout + stderr

		want := notifyStatus{enabled: true, queued: 2}
		if diff := cmp.Diff(want, parseNotifyStatus(t, out), notifyStatusCmp); diff != "" {
			t.Errorf("dev/notify.sh status reports the wrong state (-want +got):\n%s\nIt reports the switch and the number of queued entries (issue #763)", diff)
		}

		for _, text := range []string{"fix the site check", "The publish fails twice"} {
			if strings.Contains(out, text) {
				t.Errorf("dev/notify.sh status prints %q, an entry's text: status reports the count and never a queued entry, which may hold anything a dispatch queued (issue #763)\noutput: %s",
					text, out)
			}
		}

		assertNoSecrets(t, "dev/notify.sh status's output", out, []secret{
			{kind: "the bot token", value: notifyFakeToken},
			{kind: "the chat id", value: notifyFakeChatID},
		})
	})
}

// TestNotifyOffQueuesNothingAndSendsNothing pins the switch's other half (issue #763): while notifications are
// off no entry is queued and nothing is sent. `queue` exits 0 and says why in one line, and `send` touches
// nothing, the queue included, so nothing stale waits for the moment the switch goes on.
func TestNotifyOffQueuesNothingAndSendsNothing(t *testing.T) {
	t.Parallel()

	t.Run("queue while off queues nothing and says so", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)

		stdout, stderr, err := h.run(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0), nil, "queue", "pr", "101", "fix the site check")
		if err != nil {
			t.Fatalf("dev/notify.sh queue exited non-zero while notifications are off: an entry queued while off is dropped, not an error (issue #763)\nstdout: %s\nstderr: %s", stdout, stderr)
		}

		if queued := h.queueText(t); queued != "" {
			t.Errorf("dev/notify.sh queue queued %q while notifications are off: nothing is queued while the switch is off, so no stale entry arrives when it goes on (issue #763)", queued)
		}

		if !strings.Contains(strings.ToLower(stderr), "notifications are off") {
			t.Errorf("dev/notify.sh queue says nothing about notifications being off on stderr, so a dispatcher cannot tell a queued entry from a dropped one (issue #763)\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}
	})

	t.Run("send while off calls no curl", func(t *testing.T) {
		t.Parallel()

		monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=false")
		h.writeValidSecrets(t)
		h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

		// The entries were queued while off, so nothing reached the queue: send has nothing to send either.
		before := h.queueText(t)

		h.mustSend(t, monday, nil)

		if calls := h.curlCalls(t); len(calls) != 0 {
			t.Errorf("dev/notify.sh send called curl %d time(s) while notifications are off: nothing is sent while the switch is off (issue #763)", len(calls))
		}

		if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
			t.Errorf("dev/notify.sh send changed the queue while notifications are off (-want +got):\n%s\nNothing is stored or sent while the switch is off (issue #763)", diff)
		}
	})
}

// TestNotifyIgnoresDigestMinutes pins the documented no-op (issue #763): digest_minutes is a line the installed
// notify.conf files still carry, and the sender accepts and ignores it. A file with any value in it still sends
// at the slots and still sends nothing between them, so no installed file needs editing for the redesign.
func TestNotifyIgnoresDigestMinutes(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	cases := []struct {
		name    string
		minutes string
		sent    bool
		date    string
		hour    int
		minute  int
	}{
		{name: "an installed digest_minutes=120 at a slot", minutes: "120", sent: true, date: "2026-03-30", hour: 10},
		{name: "an installed digest_minutes=120 between slots", minutes: "120", date: "2026-03-30", hour: 11, minute: 30},
		{name: "a digest_minutes=1 still waits for a slot", minutes: "1", date: "2026-03-30", hour: 10, minute: 30},
		{name: "a digest_minutes=1440 does not hold a slot back", minutes: "1440", sent: true, date: "2026-03-30", hour: 12},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			at := notifyAt(t, notifyZone, tc.date, tc.hour, tc.minute)

			h := newNotifyHarness(t)
			h.writeSettings(t, "enabled=true", "digest_minutes="+tc.minutes)
			h.writeValidSecrets(t)
			h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

			h.mustSend(t, at, nil)

			if !tc.sent {
				if calls := h.curlCalls(t); len(calls) != 0 {
					t.Errorf("dev/notify.sh send called curl %d time(s) with digest_minutes=%s outside a slot, want none: digest_minutes is a no-op the file may still hold, never a window (issue #763)\nmessages: %v",
						len(calls), tc.minutes, h.sentMessages(t))
				}

				return
			}

			if diff := cmp.Diff([]string{notifyDigest([]string{"PR #101 fix the site check"}, nil)}, h.sentMessages(t)); diff != "" {
				t.Errorf("dev/notify.sh send with digest_minutes=%s sent the wrong message(s) (-want +got):\n%s\nThe slots decide, and digest_minutes is ignored (issue #763)", tc.minutes, diff)
			}
		})
	}
}

// TestNotifyDigestIsCappedAtTheMessageLimit pins the cap (issue #763, ADR 0051): Telegram refuses a message
// over 4096 characters, so the sender shows the entries that fit whole, oldest first, and ends with a line
// saying how many it left out. The entries stay open - the digest is the current state, not a log a cap
// consumes -, so the next slot sends them again.
func TestNotifyDigestIsCappedAtTheMessageLimit(t *testing.T) {
	t.Parallel()

	const (
		queued   = 60
		textBody = 150
	)

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)

	var prs []string

	for i := range queued {
		text := fmt.Sprintf("moment %02d %s", i, strings.Repeat("x", textBody))

		h.mustQueue(t, monday-3600+int64(i)*60, "pr", strconv.Itoa(1000+i), text)
		prs = append(prs, fmt.Sprintf("PR #%d %s", 1000+i, text))
	}

	h.mustSend(t, monday, nil)

	messages := h.sentMessages(t)
	if len(messages) != 1 {
		t.Fatalf("dev/notify.sh send called curl %d time(s), want 1: the whole state is one capped digest (issue #763)\nmessages: %v", len(messages), messages)
	}

	text := messages[0]

	if len(text) > notifyCap {
		t.Errorf("the digest is %d characters long, want at most %d: Telegram refuses a longer message, so the sender has to cap it (ADR 0051, issue #763)", len(text), notifyCap)
	}

	lines := strings.Split(text, "\n")
	if len(lines) < 4 {
		t.Fatalf("the digest holds %d line(s), want the header, a blank line, entries and the cap line (issue #763):\n%s", len(lines), text)
	}

	wantHead := notifyHeader(queued, 0)
	if lines[0] != wantHead {
		t.Errorf("the digest's first line is %q, want %q: it counts every open entry, not only the ones that fit (issue #763)", lines[0], wantHead)
	}

	if lines[1] != "" {
		t.Errorf("the digest's second line is %q, want the blank line between the header and the PRs (issue #763):\n%s", lines[1], text)
	}

	shown := len(lines) - 3

	if shown < 1 {
		t.Fatalf("the digest shows no entry at all although %d are open: a capped digest keeps the oldest ones whole (issue #763):\n%s", queued, text)
	}

	if diff := cmp.Diff(prs[:shown], lines[2:len(lines)-1]); diff != "" {
		t.Errorf("the digest shows the wrong entry lines, want the oldest %d whole (-want +got):\n%s\nThe cap drops the newest entries and keeps the oldest ones, so the dispatcher's first entries are never lost (issue #763)",
			shown, diff)
	}

	wantCapLine := fmt.Sprintf("and %d more", queued-shown)
	if lines[len(lines)-1] != wantCapLine {
		t.Errorf("the digest's last line is %q, want %q: it says how many open entries the cap left out (issue #763)\nlast lines: %s",
			lines[len(lines)-1], wantCapLine, strings.Join(lines[max(0, len(lines)-3):], "\n"))
	}

	// The cap consumes nothing: the entries are still the current state.
	if got := h.status(t, monday+60).queued; got != queued {
		t.Errorf("`status` reports %d queued entries after the capped digest went out, want %d: a capped digest cuts what it shows, never the state itself (issue #763)", got, queued)
	}
}

// TestNotifySendLeavesTheQueueToTheRunThatHoldsTheLock pins the lock around the queue (issue #644): a lock
// directory younger than five minutes says another run is appending or sending, so this run sends nothing,
// keeps the queue and exits 0, and the timer's next tick tries again; a lock older than five minutes is what
// a killed run left behind, so it is cleared and the digest goes out. The sender judges the age with find
// -mmin, which reads the file system's mtime, so the case plants the directory and sets that mtime itself:
// SHIFT2EU_NOTIFY_NOW moves only the sender's own clock, not the one the lock is measured against.
func TestNotifySendLeavesTheQueueToTheRunThatHoldsTheLock(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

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
			h.enable(t)
			h.writeValidSecrets(t)
			h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")
			h.holdLock(t, time.Now().Add(-tc.age))
			// A wait for a fresh lock is ninety one-second sleeps: the fake answers each at once, so the
			// case pins the outcome without taking a minute and a half of wall clock.
			h.answerSleepAtOnce(t)

			before := h.queueText(t)

			h.mustSend(t, monday, nil)

			calls := h.curlCalls(t)
			if len(calls) != tc.wantCurl {
				t.Fatalf("dev/notify.sh send called curl %d time(s) with a lock directory %s old, want %d: a fresh lock is another run's and sends nothing, while a lock of more than five minutes is what a killed run left behind and is cleared (issue #644)\nmessages: %v",
					len(calls), tc.age, tc.wantCurl, h.sentMessages(t))
			}

			if tc.wantCurl == 0 {
				if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
					t.Errorf("dev/notify.sh send changed the queue while another run held the lock (-want +got):\n%s\nThe entries wait for the next tick, which finds the lock gone (issue #644)", diff)
				}

				return
			}

			if _, statErr := os.Stat(h.lockDir()); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("dev/notify.sh send left the lock directory %s behind after the digest went out (stat: %v): a lock no run releases holds every later send until it is five minutes old (issue #644)",
					h.lockDir(), statErr)
			}

			entries, readErr := os.ReadDir(h.notifyStateDir())
			if readErr != nil {
				t.Fatalf("read %s after a run cleared the stale lock: %v", h.notifyStateDir(), readErr)
			}

			for _, entry := range entries {
				// The holder the clearing move makes: it goes away with the stale lock it carried, so a run that
				// clears a lock leaves the state directory as it found it (issue #763).
				if strings.HasPrefix(entry.Name(), ".lock.stale.") {
					t.Errorf("dev/notify.sh send left the holder %s in %s after clearing the stale lock: the directory's own move and removal take it away, apart from a run killed mid-way (issue #763)",
						entry.Name(), h.notifyStateDir())
				}
			}

			if diff := cmp.Diff([]string{notifyDigest([]string{"PR #101 fix the site check"}, nil)}, h.sentMessages(t)); diff != "" {
				t.Errorf("the run that cleared the stale lock sent the wrong message (-want +got):\n%s\nThe cleared lock releases the digest the killed run never sent (issue #644, issue #763)", diff)
			}
		})
	}
}

// TestNotifySendKeepsTheQueueWhenTheSecretsAreUnusable pins the sender's refusal to send (issues #644 and
// #763): a missing secrets file, a missing token or chat id, and a value of the wrong shape each leave the
// entries for the next tick, exit 0, call curl not at all, and say on stderr which name is missing - never a
// value. The slot that could not be sent stays due, so the tick that finds the secrets in place still sends.
func TestNotifySendKeepsTheQueueWhenTheSecretsAreUnusable(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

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
			h.enable(t)
			h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

			if tc.secrets != nil {
				h.writeSecrets(t, tc.secrets...)
			}

			before := h.queueText(t)

			stdout, stderr, err := h.run(t, monday, nil, "send")
			if err != nil {
				t.Fatalf("dev/notify.sh send exited non-zero with %s: a missing or malformed secret is no error, because the timer retries at its next tick (issue #644)\n%v\nstdout: %s\nstderr: %s",
					tc.name, err, stdout, stderr)
			}

			if calls := h.curlCalls(t); len(calls) != 0 {
				t.Errorf("dev/notify.sh send called curl %d time(s) with %s: without a token and a chat id there is no message to send (issue #644)", len(calls), tc.name)
			}

			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue with %s (-want +got):\n%s\nThe entries stay queued for the tick that finds the secrets in place (issue #644)", tc.name, diff)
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

			// The slot is not marked sent by a run that could not send: five minutes later, with the secrets in
			// place, the same slot's tick sends the digest.
			h.writeValidSecrets(t)

			h.mustSend(t, monday+300, nil)

			if diff := cmp.Diff([]string{notifyDigest([]string{"PR #101 fix the site check"}, nil)}, h.sentMessages(t)); diff != "" {
				t.Errorf("the tick after the unusable secrets sent the wrong message(s) (-want +got):\n%s\nA send that could not go out leaves the slot due, so the timer's next tick sends it (issue #763)",
					diff)
			}
		})
	}
}

// TestNotifySendFailsWhenTheSentEntriesCannotBeDropped pins what a send makes of a queue it cannot rewrite (issue
// #763): the message went out, and drop_entries could not remove the entries it delivered, as a full disk or a state
// directory the sender cannot write in fails it. The run has already posted, so a success would hide a line that goes
// out twice: the slot marked sent while the blocker it led with stays queued for the next tick, or a blocker posted
// once more five minutes on. So the run exits non-zero, prints no success line, posts one message and no other, leaves
// the queue as it found it, and leaves the slot due, so the slot's next tick sends the message again.
func TestNotifySendFailsWhenTheSentEntriesCannotBeDropped(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// now is the tick the send runs at: the 18:00 slot's, which sends the digest, or one between slots, which
		// sends the immediate entries.
		now int64
		// want is the one message the run posts before the drop fails: the blocker's line and the digest, or the
		// blocker's line alone.
		want string
		// success is the fragment of the line the tick prints when the drop works, which a run that could not drop
		// may not print.
		success string
		// retry is the next tick of the same slot, once the queue is writable again, or 0 when the case needs none.
		// The 18:00 slot has one that tells the two outcomes apart: after 18:00 nothing is sent between slots, so a
		// tick that speaks again is a slot that was left due.
		retry int64
	}{
		{
			name:    "the 18:00 slot's digest",
			now:     notifyAt(t, notifyZone, "2026-03-30", 18, 0),
			want:    "Blocker: The publish fails twice\n\n" + notifyDigest([]string{"PR #101 fix the site check"}, nil),
			success: fmt.Sprintf(notifySlotSent, "2026-03-30 18:00"),
			retry:   notifyAt(t, notifyZone, "2026-03-30", 18, 5),
		},
		{
			name:    "the immediate send between slots",
			now:     notifyAt(t, notifyZone, "2026-03-30", 11, 25),
			want:    "Blocker: The publish fails twice",
			success: notifyImmediateSent,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)
			// The blocker is what the sent message delivers and drop_entries then has to remove; the PR waits for its
			// slot and is the tick after the failed run's own business.
			h.mustQueue(t, tc.now-3600, "blocker", "The publish fails twice")
			h.mustQueue(t, tc.now-3540, "pr", "101", "fix the site check")

			// The queue as the dispatcher left it: a send that could not remove what it delivered changes nothing.
			before := h.queueText(t)

			// From here on the queue cannot be rewritten, while every other write, the slot's stamp included, still
			// works: the case pins what a send makes of a drop_entries that returned non-zero, and nothing else.
			h.refuseQueueRewrite(t)

			stdout, stderr, err := h.run(t, tc.now, nil, "send")
			if status := exitStatusOf(t, err); status != 1 {
				t.Errorf("dev/notify.sh send exited %d although the queue could not be rewritten after the post, want 1: the message went out and the entries it delivered are still queued, so a run that reports success hides a line that goes out twice - a slot marked sent while the blocker it led with waits for the next tick, or the same blocker posted again at the next tick between slots. The sender's own comments fix that failure at 1 (issue #763)\nstdout: %s\nstderr: %s",
					status, stdout, stderr)
			}

			if out := stdout + stderr; strings.Contains(out, tc.success) {
				t.Errorf("dev/notify.sh send prints %q although the queue could not be rewritten: a run that could not remove the entries it delivered must not report that the send went cleanly (issue #763)\noutput: %s",
					tc.success, out)
			}

			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue although the entries it delivered could not be removed from it (-want +got):\n%s\nThe entries stay queued for the tick that tries again, and the run says so instead of claiming it sent them (issue #763)",
					diff)
			}

			// The delivered list the run made in the state directory is gone: send_slot and send_immediate remove it on
			// the path that exits 1, so runs that could not drop what they delivered do not fill the state directory.
			if leftovers := h.sentTempFiles(t); len(leftovers) != 0 {
				t.Errorf("dev/notify.sh send left the temporary file(s) %v in %s after the entries it delivered could not be removed: the run removes the delivered list it made before it exits 1, so a failing send does not fill the state directory with the lists of its failed runs (issue #763)",
					leftovers, h.notifyStateDir())
			}

			messages := h.sentMessages(t)
			if len(messages) != 1 {
				t.Fatalf("dev/notify.sh send posted %d message(s), want the 1 it delivered before the drop failed: the sender posts once and does not send again in a run that could not record what it sent (issue #763)\nmessages: %v",
					len(messages), messages)
			}

			if messages[0] != tc.want {
				t.Errorf("the message the run posted is not the one the tick due sends (issue #763).\ngot:\n%s\nwant:\n%s", messages[0], tc.want)
			}

			if tc.retry == 0 {
				return
			}

			// The same slot's next tick, with the queue writable again: a run that could not drop what it delivered
			// neither marks the slot sent nor loses the entries.
			h.allowQueueRewrite(t)
			h.mustSend(t, tc.retry, nil)

			if diff := cmp.Diff([]string{tc.want, tc.want}, h.sentMessages(t)); diff != "" {
				t.Errorf("the slot's next tick sent the messages below (-want +got):\n%s\nA send that could not remove what it delivered leaves the slot due, so its next tick sends the same message again (issue #763)",
					diff)
			}
		})
	}
}

// TestNotifySendFailsWhenItCannotMakeTheDeliveredFile pins what a send makes of a temporary file it cannot make
// (issue #763, issue #781 point 1): both paths write what they delivered into a file under the state directory,
// which drop_entries then reads, and a full disk or a state directory the sender cannot write in fails that mktemp.
// Both make that file before they post anything, so the run posts nothing at all, exits 1 and says why on stderr.
// The slot the run was for stays due and every entry stays queued: a send that posted first and only then found it
// could not record what it delivered leaves the slot due, so the same digest goes out again at the slot's next tick
// - the duplicate issue #781, point 1 is about.
func TestNotifySendFailsWhenItCannotMakeTheDeliveredFile(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// now is the tick the send runs at: the 18:00 slot's, which sends the digest, or one between slots, which
		// sends the immediate entries.
		now int64
		// want is what the run posts although it cannot make its delivered list: nothing, on either path, because
		// both make that file before they post.
		want []string
		// again is a second send at the same slot's time, before the failure is lifted, or 0 when the case needs none:
		// the state directory is still unwritable, so it posts nothing either and every entry stays queued.
		again int64
		// sent is what the slot's next tick posts once mktemp works again, or nil when the case needs none.
		sent []string
		// after is a further tick inside the same slot's due window, at which the slot is already marked sent, or 0
		// when the case needs none: nothing more may go out, or the same digest is posted twice.
		after int64
	}{
		{
			name:  "the 18:00 slot's digest",
			now:   notifyAt(t, notifyZone, "2026-03-30", 18, 0),
			again: notifyAt(t, notifyZone, "2026-03-30", 18, 5),
			sent:  []string{"Blocker: The publish fails twice\n\n" + notifyDigest([]string{"PR #101 fix the site check"}, nil)},
			after: notifyAt(t, notifyZone, "2026-03-30", 18, 9),
		},
		{
			name: "the immediate send between slots",
			now:  notifyAt(t, notifyZone, "2026-03-30", 11, 25),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)
			// The blocker is the immediate entry the tick leads with; the PR waits for its slot.
			h.mustQueue(t, tc.now-3600, "blocker", "The publish fails twice")
			h.mustQueue(t, tc.now-3540, "pr", "101", "fix the site check")

			// The queue as the dispatcher left it: a send that stumbled on the temporary file changes nothing.
			before := h.queueText(t)

			// From here on no delivered list can be made, while every other temporary file, the queue's and the slot's
			// stamp included, still is: the case pins what a send makes of that mktemp alone.
			h.refuseSentTemp(t)

			attempts := []int64{tc.now}
			if tc.again != 0 {
				attempts = append(attempts, tc.again)
			}

			for n, at := range attempts {
				stdout, stderr, err := h.run(t, at, nil, "send")
				if status := exitStatusOf(t, err); status != 1 {
					t.Errorf("dev/notify.sh send exited %d on its %d. run although the temporary file it records what it delivered in could not be made, want 1: a send that cannot make it has delivered nothing it can drop, so it stops with the failure status both of the sender's comments fix (issue #763)\nstdout: %s\nstderr: %s",
						status, n+1, stdout, stderr)
				}

				// The line names the reason on stderr, besides mktemp's own error: the timer's log is all the maintainer
				// sees of the tick.
				if !strings.Contains(stderr, "could not make a temporary file") {
					t.Errorf("dev/notify.sh send exits 1 on its %d. run without a stderr line that says %q: the run stops on its own mktemp's failure, and a line naming the reason is what tells a maintainer reading the timer's log what stopped the send (issue #763)\nstdout: %s\nstderr: %s",
						n+1, "could not make a temporary file", stdout, stderr)
				}

				if out := stdout + stderr; strings.Contains(out, "could not remove the sent entries") {
					t.Errorf("dev/notify.sh send's %d. run blames the queue's rewrite for a temporary file it could not make: the run never reached drop_entries, so the line names the temporary file and nothing else (issue #763)\noutput: %s",
						n+1, out)
				}

				if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
					t.Errorf("dev/notify.sh send's %d. run changed the queue although it could not make the file it records what it delivered in (-want +got):\n%s\nNothing was dropped, so every entry stays queued for the tick that tries again (issue #763)",
						n+1, diff)
				}

				if diff := cmp.Diff(tc.want, h.sentMessages(t)); diff != "" {
					t.Errorf("dev/notify.sh send's %d. run posted the messages below although it could not make the file it records what it delivered in (-want +got):\n%s\nBoth send paths make that file before they post anything, so a run that cannot make it posts nothing at all: a digest posted first and then left due goes out again at the slot's next tick, the duplicate issue #781, point 1 is about (issue #781, point 1)",
						n+1, diff)
				}
			}

			if tc.sent == nil {
				return
			}

			// Once mktemp works again the slot's next tick sends the digest once and marks the slot sent: a run that
			// could not make its delivered list neither marked it nor lost the entries.
			h.allowSentTemp(t)
			h.mustSend(t, tc.again, nil)

			if diff := cmp.Diff(tc.sent, h.sentMessages(t)); diff != "" {
				t.Errorf("the slot's next tick, with mktemp working again, sent the messages below (-want +got):\n%s\nA run that could not make the file it records what it delivered in posts nothing and marks nothing, so the slot stays due for the tick that can send it (issue #781, point 1)",
					diff)
			}

			// The tick that went cleanly marked the slot sent, so a later tick inside the same slot's due window posts
			// nothing more.
			h.mustSend(t, tc.after, nil)

			if diff := cmp.Diff(tc.sent, h.sentMessages(t)); diff != "" {
				t.Errorf("a further tick inside the slot's due window sent the messages below (-want +got):\n%s\nThe tick that posted the digest marked the slot sent, so no tick of the same slot posts it again (issue #781, point 1)",
					diff)
			}
		})
	}
}

// TestNotifySendFailsWhenItCannotWriteTheSlotStamp pins what a slot's send makes of a stamp it cannot write (issue
// #781, point 3): write_last_slot records the slot as sent after the post, and a state directory that cannot hold its
// temporary file - a full disk, a read-only file system - fails that mktemp. The message has already gone out, so a
// run that printed the success line and exited 0 would report a slot it could not mark: the timer's next tick inside
// the slot's due window sends the same digest again. The run exits 1, says on stderr what it could not write and
// prints no success line, and the entries stay queued as the current state they are.
func TestNotifySendFailsWhenItCannotWriteTheSlotStamp(t *testing.T) {
	t.Parallel()

	ten := notifyAt(t, notifyZone, "2026-03-30", 10, 0)
	digest := notifyDigest([]string{"PR #101 fix the site check"}, nil)

	h := newNotifyHarness(t)
	h.enable(t)
	h.writeValidSecrets(t)
	h.mustQueue(t, ten-3600, "pr", "101", "fix the site check")

	// Only the stamp's temporary file cannot be made: the queue's rewrites and the delivered list are made as usual,
	// so the case pins what a send makes of the stamp alone.
	h.refuseLastSlotTemp(t)

	stdout, stderr, err := h.run(t, ten, nil, "send")
	if status := exitStatusOf(t, err); status != 1 {
		t.Errorf("dev/notify.sh send exited %d although the slot's stamp could not be written, want 1: the message went out and the slot is still due, so a run that exits 0 reports a send it could not record (issue #781, point 3)\nstdout: %s\nstderr: %s",
			status, stdout, stderr)
	}

	if line := fmt.Sprintf(notifySlotSent, "2026-03-30 10:00"); strings.Contains(stdout+stderr, line) {
		t.Errorf("dev/notify.sh send prints %q although it could not mark the slot sent: a run that could not write the stamp sends the same digest again at the slot's next tick, so it must not report that the slot went cleanly (issue #781, point 3)\noutput: %s",
			line, stdout+stderr)
	}

	if !strings.Contains(stderr, "could not write") {
		t.Errorf("dev/notify.sh send exits 1 without a stderr line that says %q: the run stops on the stamp it could not write, and a line naming that is what tells a maintainer reading the timer's log why the same digest arrives twice (issue #781, point 3)\nstdout: %s\nstderr: %s",
			"could not write", stdout, stderr)
	}

	// The message itself went out once: write_last_slot runs after the post.
	if diff := cmp.Diff([]string{digest}, h.sentMessages(t)); diff != "" {
		t.Errorf("the run posted the messages below (-want +got):\n%s\nThe slot's message goes out before the stamp is written, so the case pins a stamp that failed alone (issue #781, point 3)",
			diff)
	}

	// The PR is the current state and stays queued until the dispatcher resolves it, and the slot is still due.
	if got := h.status(t, ten+60).queued; got != 1 {
		t.Errorf("`status` reports %d queued entries after a send that could not write the slot's stamp, want the 1 open PR: the digest is the current state, so its entries stay queued whatever the stamp says (issue #781, point 3)",
			got)
	}

	// The slot's next tick, with the stamp writable again, sends the same digest and marks the slot then.
	h.allowTemp(t)
	h.mustSend(t, ten+300, nil)

	if diff := cmp.Diff([]string{digest, digest}, h.sentMessages(t)); diff != "" {
		t.Errorf("the slot's next tick sent the messages below (-want +got):\n%s\nA run that could not write the stamp leaves the slot due, so its next tick sends the same digest once more and marks it then (issue #781, point 3)",
			diff)
	}

	h.mustSend(t, ten+360, nil)

	if diff := cmp.Diff([]string{digest, digest}, h.sentMessages(t)); diff != "" {
		t.Errorf("a further tick inside the slot's due window sent the messages below (-want +got):\n%s\nThe retry that could write the stamp marked the slot sent, so no later tick of the slot posts the digest again (issue #781, point 3)",
			diff)
	}
}

// TestNotifySendFailsWhenItCannotRecordWhatItSent pins the audit's L1 on the notifier (issue #781, point 6): both
// send paths make the file they record what they delivered in before they post, so a state directory that cannot hold
// it posts nothing (TestNotifySendFailsWhenItCannotMakeTheDeliveredFile), but the writes of the delivered entries into
// it, after the post, are unchecked. On a full disk that has free inodes mktemp still makes the empty file and the post
// goes out, while the write of what went out into it fails: the list stays empty, so drop_entries finds nothing to drop,
// every entry stays queued, and the run reports a send it could not record - the immediate path exits 0 with no line at
// all, and the next tick posts the same blocker again. The run exits 1, names on stderr what it could not record and
// prints no success line. It cannot drop an entry it never recorded, so the entries stay queued for the tick that can
// drop them: the repost the tick after it makes is what the exit status makes visible, and no case here pins how often
// it repeats.
func TestNotifySendFailsWhenItCannotRecordWhatItSent(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root writes a mode 0400 file, so it cannot stand in for the delivered list a full disk will not take")
	}

	cases := []struct {
		name string
		// now is the tick the send runs at: the 18:00 slot's, which sends the digest, or one between slots, which
		// sends the immediate entries.
		now int64
		// want is the one message the tick posts before recording it fails: the blocker's line and the digest, or the
		// blocker's line alone.
		want string
		// success is the fragment of the line a run that recorded what it sent prints, which a run that could not may
		// not print.
		success string
		// again is the next tick with the same fault, or 0 when the case needs none. That tick may post the entry again -
		// the failed run could not drop it - so the case pins what it says of itself, never how often the repost repeats.
		again int64
	}{
		{
			name:    "the immediate send between slots",
			now:     notifyAt(t, notifyZone, "2026-03-30", 11, 0),
			want:    "Blocker: The publish fails twice",
			success: notifyImmediateSent,
			again:   notifyAt(t, notifyZone, "2026-03-30", 11, 1),
		},
		{
			name:    "the 18:00 slot's digest",
			now:     notifyAt(t, notifyZone, "2026-03-30", 18, 0),
			want:    "Blocker: The publish fails twice\n\n" + notifyDigest([]string{"PR #101 fix the site check"}, nil),
			success: fmt.Sprintf(notifySlotSent, "2026-03-30 18:00"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)
			// The blocker is the entry both paths deliver - on its own between slots, and in the 18:00 slot's digest
			// beside the PR that waits for its slot.
			h.mustQueue(t, tc.now-3600, "blocker", "The publish fails twice")
			h.mustQueue(t, tc.now-3540, "pr", "101", "fix the site check")

			// From here on the delivered list is made - so the post goes out - and cannot be written into, as a full disk
			// with free inodes leaves it: the run cannot record what it delivered, while every other write works.
			h.sealSentTemp(t)

			// A tick of the same fault: the first one, and the immediate case's next one at 11:01, which reposts the entry
			// the failed run could not drop. Each has to say what it could not record, exit 1 and print no success line.
			check := func(at int64, nth int) {
				t.Helper()

				stdout, stderr, err := h.run(t, at, nil, "send")

				if status := exitStatusOf(t, err); status != 1 {
					t.Errorf("dev/notify.sh send exited %d on its %d. run although it could not record what it sent, want 1: the message went out and the entries it delivered stay queued, so the next tick posts them again, and a run that exits 0 leaves that out of the timer's log - the immediate path's silent 0 is the audit's finding L1 (issue #781, point 6)\nstdout: %s\nstderr: %s",
						status, nth, stdout, stderr)
				}

				// The line names the reason on stderr: the timer's log is all the maintainer sees of the tick.
				if !strings.Contains(stderr, "could not record the sent entries") {
					t.Errorf("dev/notify.sh send's %d. run exits 1 without a stderr line that says %q: the run stops on the write of the entries that went out, and a line naming that is what tells a maintainer reading the timer's log why the same blocker arrives twice (issue #781, point 6)\nstdout: %s\nstderr: %s",
						nth, "could not record the sent entries", stdout, stderr)
				}

				if out := stdout + stderr; strings.Contains(out, tc.success) {
					t.Errorf("dev/notify.sh send's %d. run prints %q although it could not record what it sent: a run whose entries stay queued must not report that the send went cleanly (issue #781, point 6)\noutput: %s",
						nth, tc.success, out)
				}

				// The run's own temporary files are gone, so the state directory a run that could not record what it sent
				// leaves holds neither the delivered list nor the new queue of a run that could not use them (issue #781).
				if leftovers := h.sentTempFiles(t); len(leftovers) != 0 {
					t.Errorf("dev/notify.sh send's %d. run left the temporary file(s) %v in %s after it could not record what it sent: the run removes the delivered list it made and the new queue it wrote before it exits 1, so a failing send does not fill the state directory with the files of its failed runs (issue #781)\noutput: %s",
						nth, leftovers, h.notifyStateDir(), stdout+stderr)
				}

				if leftovers := h.queueTempFiles(t); len(leftovers) != 0 {
					t.Errorf("dev/notify.sh send's %d. run left the temporary file(s) %v in %s after it could not record what it sent: the new queue make_send_files made before the post is removed with the delivered list, so a failing send leaves no half-written queue behind (issue #781)\noutput: %s",
						nth, leftovers, h.notifyStateDir(), stdout+stderr)
				}
			}

			check(tc.now, 1)

			// The post itself went out, and what the tick due carries is what it delivered: the failure is recording it,
			// never the post.
			if diff := cmp.Diff([]string{tc.want}, h.sentMessages(t)); diff != "" {
				t.Errorf("the run posted the messages below (-want +got):\n%s\nBoth paths post before they record what they delivered, so the case pins a write that failed after the message went out (issue #781, point 6)",
					diff)
			}

			if tc.again == 0 {
				return
			}

			// The next tick, with the same fault. It may post the blocker again - the failed run could not drop it - and
			// that repost is what the exit status makes visible; what it may not do is claim the send went cleanly.
			check(tc.again, 2)
		})
	}
}

// TestNotifySendRemovesItsTempFilesWhenASignalStopsIt pins what a `send` makes of a signal while its post is in
// flight (issue #781): both paths make the two temporary files their drop needs before they post, and a run that is
// ended while it waits for curl leaves them there unless it removes them on the way out - the state directory of a
// run the timer stops fills with one delivered list and one new queue per signal, and the queue's lock stays behind,
// so the next tick waits for a lock whose holder is gone. The run's EXIT trap removes the files and releases the
// lock, and the signal's own trap makes it exit 1: a tick that did not finish is a failed tick in the timer's log,
// and the entries it did not drop stay queued for the next one.
func TestNotifySendRemovesItsTempFilesWhenASignalStopsIt(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// now is the tick the send runs at: one between slots, which posts the immediate entries one by one, or the
		// 18:00 slot's, which posts the digest.
		now int64
	}{
		{
			name: "the immediate send between slots",
			now:  notifyAt(t, notifyZone, "2026-03-30", 11, 0),
		},
		{
			name: "the 18:00 slot's digest",
			now:  notifyAt(t, notifyZone, "2026-03-30", 18, 0),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)
			// The blocker is the entry both paths deliver - on its own between slots, and in the 18:00 slot's digest
			// beside the PR that waits for its slot.
			h.mustQueue(t, tc.now-3600, "blocker", "The publish fails twice")
			h.mustQueue(t, tc.now-3540, "pr", "101", "fix the site check")

			before := h.queueText(t)

			// The post is in flight - the fake curl has the message and holds it - so the temporary files
			// make_send_files made are there and every path after the post has yet to run.
			post := h.holdPost(t, tc.now)

			if status := post.stop(t); status != 1 {
				t.Errorf("dev/notify.sh send exited %d after SIGTERM stopped it in its post, want 1: the run did not finish, so the timer's log has to show a failed tick, and its entries are still queued for the next one (issue #781)\noutput: %s",
					status, post.output())
			}

			if leftovers := h.sentTempFiles(t); len(leftovers) != 0 {
				t.Errorf("dev/notify.sh send left the temporary file(s) %v in %s after a signal stopped it in its post: the run removes the delivered list it made and releases the queue before it exits, so a signal does not fill the state directory with the files of the run it stopped (issue #781)\noutput: %s",
					leftovers, h.notifyStateDir(), post.output())
			}

			if leftovers := h.queueTempFiles(t); len(leftovers) != 0 {
				t.Errorf("dev/notify.sh send left the temporary file(s) %v in %s after a signal stopped it in its post: the new queue make_send_files made before the post is removed with the delivered list, so a signal leaves no half-written queue behind (issue #781)\noutput: %s",
					leftovers, h.notifyStateDir(), post.output())
			}

			// The lock the run held is released too: a lock directory left behind blocks the next tick until find
			// calls it more than five minutes old, so the entries a stopped run kept wait five minutes for a run that
			// is gone.
			if _, err := os.Stat(h.lockDir()); err == nil {
				t.Errorf("dev/notify.sh send left its lock directory %s behind after a signal stopped it in its post: the run releases the lock on the way out, so the next tick does not wait for a lock whose holder is gone (issue #781)\noutput: %s",
					h.lockDir(), post.output())
			} else if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("read the lock directory %s: %v", h.lockDir(), err)
			}

			// Nothing was dropped: the signal came before the message went through, so every entry stays queued for the
			// tick that can finish, and the next slot's digest still holds it.
			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue although a signal stopped it in its post (-want +got):\n%s\nA run that dropped nothing keeps every entry queued, and the next tick posts it again (issue #781)",
					diff)
			}
		})
	}
}

// TestNotifySendPostsNothingWhenTheQueueCannotBeRewritten pins the audit's Low on the notifier (issue #781, point 7):
// the immediate path drops the entries it delivered after it posts them, and with a queue it cannot rewrite - a state
// directory the sender cannot create files in, as a read-only file system or the wrong permissions leave it (a full
// disk is no such state: with free inodes mktemp still makes its file) - a run that posts first keeps the blocker
// queued for the next tick: one repost every five minutes until the window closes, each run exiting 1. Both send paths
// make the temporary files their drop needs before they post, so a state whose drop would fail means no post at all:
// the run exits 1, says on stderr which temporary file it could not make, and every entry stays queued for the tick that
// can rewrite the queue.
func TestNotifySendPostsNothingWhenTheQueueCannotBeRewritten(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// now is the tick the send runs at: one between slots, which sends the immediate entries, or the 18:00
		// slot's, which sends the digest.
		now int64
		// want is the one message the tick posts once the queue can be rewritten again.
		want string
	}{
		{
			name: "the immediate send between slots",
			now:  notifyAt(t, notifyZone, "2026-03-30", 11, 0),
			want: "Blocker: The publish fails twice",
		},
		{
			name: "the 18:00 slot's digest",
			now:  notifyAt(t, notifyZone, "2026-03-30", 18, 0),
			want: "Blocker: The publish fails twice\n\n" + notifyDigest([]string{"PR #101 fix the site check"}, nil),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.writeValidSecrets(t)
			h.mustQueue(t, tc.now-3600, "blocker", "The publish fails twice")
			h.mustQueue(t, tc.now-3540, "pr", "101", "fix the site check")

			before := h.queueText(t)

			// The queue's own temporary file cannot be made, while the delivered list's and the stamp's still are: a
			// drop would fail, so the tick may not post anything.
			h.refuseQueueTemp(t)

			// Two ticks: the second is what reposts the blocker every five minutes today.
			for _, at := range []int64{tc.now, tc.now + 60} {
				stdout, stderr, err := h.run(t, at, nil, "send")
				if status := exitStatusOf(t, err); status != 1 {
					t.Errorf("dev/notify.sh send exited %d although the queue could not be rewritten, want 1: the run makes no post and keeps the queue, and the timer's log has to show that the tick could not do its work (issue #781, point 7)\nstdout: %s\nstderr: %s",
						status, stdout, stderr)
				}

				// The line names the queue's temporary file on stderr, besides mktemp's own error: the tick stops there
				// and the timer's log is all the maintainer sees of it.
				if !strings.Contains(stderr, "could not make a temporary file") {
					t.Errorf("dev/notify.sh send exits 1 without a stderr line that says %q: the run stops on the queue's temporary file, and a line naming that is what tells a maintainer reading the timer's log why nothing went out (issue #781, point 7)\nstdout: %s\nstderr: %s",
						"could not make a temporary file", stdout, stderr)
				}
			}

			if calls := h.curlCalls(t); len(calls) != 0 {
				t.Errorf("dev/notify.sh send called curl %d time(s) in two ticks although it could not rewrite the queue, want none: a blocker posted by a tick whose drop then fails stays queued, so the next tick posts the same blocker again - one repost every five minutes until the window closes (issue #781, point 7)\nmessages: %v",
					len(calls), h.sentMessages(t))
			}

			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue although it could not rewrite it (-want +got):\n%s\nA run that posts nothing drops nothing, so every entry stays queued for the tick that can rewrite the queue (issue #781, point 7)",
					diff)
			}

			// Once the queue can be rewritten the next tick sends what the two failed ones kept.
			h.allowTemp(t)
			h.mustSend(t, tc.now+120, nil)

			if diff := cmp.Diff([]string{tc.want}, h.sentMessages(t)); diff != "" {
				t.Errorf("the tick after the failure was lifted sent the messages below (-want +got):\n%s\nA run that keeps its entries for a queue it could not rewrite leaves them for the tick that can (issue #781, point 7)",
					diff)
			}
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

		monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

		h.mustSend(t, monday, nil)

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

	t.Run("a failing curl keeps the entry for the next tick and prints nothing", func(t *testing.T) {
		t.Parallel()

		monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

		before := h.queueText(t)

		const marker = "curl printed this sentence"

		h.answerCurl(t, 7, marker, marker)

		stdout, stderr, err := h.run(t, monday, nil, "send")
		if err != nil {
			t.Fatalf("dev/notify.sh send exited non-zero when curl failed: a failed send is retried at the next tick, so it exits 0 (issue #644)\n%v\nstdout: %s\nstderr: %s",
				err, stdout, stderr)
		}

		if calls := h.curlCalls(t); len(calls) != 1 {
			t.Errorf("dev/notify.sh send called curl %d time(s) although curl failed, want 1: a failure is not retried within one run (issue #644)", len(calls))
		}

		if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
			t.Errorf("dev/notify.sh send changed the queue although curl failed (-want +got):\n%s\nThe entries are the current state and are dropped only on success, so a failed send is retried at the next tick (issue #644, issue #763)", diff)
		}

		if strings.Contains(stdout+stderr, marker) {
			t.Errorf("dev/notify.sh send's output holds what curl printed: curl's output is discarded, so a failed call cannot fill the timer's journal with its error pages (issue #644)\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}

		// A failed call does not mark the slot as sent: the next tick of the same slot sends it.
		h.answerCurl(t, 0, "", "")

		h.mustSend(t, monday+300, nil)

		// The fake curl records every call, the refused one too, so the two messages are the digest the sender
		// built for the failed attempt and the one the retry sends: the tick after the failure sends the same
		// current state, and nothing else is added to it (issue #763).
		digest := notifyDigest([]string{"PR #101 fix the site check"}, nil)

		if diff := cmp.Diff([]string{digest, digest}, h.sentMessages(t)); diff != "" {
			t.Errorf("the refused call and the tick after it sent the wrong message(s) (-want +got):\n%s\nA failed send leaves the slot due, because nothing reached the chat, so the retry sends the same current state (issue #763)", diff)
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
// the token and the chat id work. It leaves the queue alone, so the test message is no entry.
func TestNotifyTestSendsTheFixedMessage(t *testing.T) {
	t.Parallel()

	t.Run("while off with an empty queue", func(t *testing.T) {
		t.Parallel()

		h := newNotifyHarness(t)
		h.writeSettings(t, "enabled=false", "digest_minutes=120")
		h.writeValidSecrets(t)

		if _, stderr, err := h.run(t, notifyAt(t, notifyZone, "2026-03-30", 10, 0), nil, "test"); err != nil {
			t.Fatalf("dev/notify.sh test exited non-zero while notifications are off: `test` is the run a maintainer uses to check the setup, so the switch does not stop it (issue #644)\n%v\nstderr: %s",
				err, stderr)
		}

		if diff := cmp.Diff([]string{notifyTestText}, h.sentMessages(t)); diff != "" {
			t.Errorf("dev/notify.sh test sent the wrong message(s) (-want +got):\n%s\nIt sends one message with the fixed text, whatever the switch and the queue say (issue #644)", diff)
		}

		if queued := h.queueText(t); queued != "" {
			t.Errorf("dev/notify.sh test queued %q: the test message is no entry (issue #644)", queued)
		}
	})

	t.Run("with entries queued, the queue is left alone", func(t *testing.T) {
		t.Parallel()

		monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

		h := newNotifyHarness(t)
		h.enable(t)
		h.writeValidSecrets(t)
		h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

		before := h.queueText(t)

		if _, stderr, err := h.run(t, monday-60, nil, "test"); err != nil {
			t.Fatalf("dev/notify.sh test exited non-zero: %v\nstderr: %s", err, stderr)
		}

		if diff := cmp.Diff([]string{notifyTestText}, h.sentMessages(t)); diff != "" {
			t.Errorf("dev/notify.sh test sent the wrong message(s) (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
			t.Errorf("dev/notify.sh test changed the queue (-want +got):\n%s\nThe test message is no entry: the queued ones still wait for their slot (issue #644)", diff)
		}
	})
}

// TestNotifyParsesTheSecretsFileInsteadOfSourcingIt pins the parsing (issue #644): the secrets file is read
// line by line, never sourced or evaluated, so a line that holds a command is a value of the wrong shape and
// runs nothing. A sourced file would run whatever an editor or a paste left in it, in the VM user's
// environment.
func TestNotifyParsesTheSecretsFileInsteadOfSourcingIt(t *testing.T) {
	t.Parallel()

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	h := newNotifyHarness(t)
	h.enable(t)

	marker := filepath.Join(h.config, "sourced")

	h.writeSecrets(t,
		"TELEGRAM_BOT_TOKEN="+notifyFakeToken,
		"TELEGRAM_CHAT_ID=$(touch "+marker+")",
	)
	h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

	before := h.queueText(t)

	stdout, stderr, err := h.run(t, monday, nil, "send")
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

// notifyUnitCopyFiles returns the two units as each of the two files writes them: dev/lima.yaml's provisioning
// and dev/vm-notify.sh's stream. Both copies are read the same way, so a test can pin what the VM installs
// before the two are compared (issue #743).
func notifyUnitCopyFiles(t *testing.T) []struct {
	where string
	units map[string]string
} {
	t.Helper()

	template := readRepoFile(t, limaTemplateRepoPath)

	return []struct {
		where string
		units map[string]string
	}{
		{
			where: limaTemplateRepoPath,
			units: notifyUnitCopies(t, notifyProvisioningLines(t, template), limaTemplateRepoPath),
		},
		{
			where: vmNotifyGenerator,
			units: notifyUnitCopies(t, strings.Split(readRepoFile(t, vmNotifyGenerator), "\n"), vmNotifyGenerator),
		},
	}
}

// TestNotifyTimerFiresEveryFiveMinutesWithNoZone pins the timer's schedule in both copies of the unit (issue
// #763): every five minutes of every day, with no window and no zone of its own - and exactly one OnCalendar
// line, since a second schedule is a second way the message goes out. The window (Monday to Friday, 10:00 up
// to 18:10), the five slots in it and the zone are the sender's, read from notify.conf's tz=: a timer that
// pinned its own zone would fire on that zone's ticks, and a tz= other than the timer's would lose slots -
// with tz=UTC in winter there is no tick at 18:00 UTC, because the timer's own 19:00 Amsterdam tick is past
// the last hour it names. Every tick reaches the sender, and the sender decides.
func TestNotifyTimerFiresEveryFiveMinutesWithNoZone(t *testing.T) {
	t.Parallel()

	for _, file := range notifyUnitCopyFiles(t) {
		section := notifyUnitSection(t, notifyTimerUnit, file.units[notifyTimerUnit], "Timer", file.where)

		var schedules []string

		for _, line := range section {
			if strings.HasPrefix(line, "OnCalendar=") {
				schedules = append(schedules, line)
			}
		}

		if diff := cmp.Diff([]string{notifyTimerOnCalendar}, schedules); diff != "" {
			t.Errorf("%s writes %s's [Timer] with the schedules below, want exactly %q (-want +got):\n%s\nThe sender decides which tick is a slot, in the zone notify.conf names, so the timer has to hand it every five-minute tick of every day and own no window and no zone: a zoned schedule loses the ticks a tz= other than its own needs (issue #763)\n%s",
				file.where, notifyTimerUnit, notifyTimerOnCalendar, diff, file.units[notifyTimerUnit])
		}
	}
}

// TestLimaTemplateInstallsTheNotifier pins the install (issue #644): dev/lima.yaml embeds dev/notify.sh
// verbatim, so the VM's copy cannot drift from the repository's, installs it root-owned with the execute bit
// the timer's unit runs it with, and writes the two user units that send the digest at the weekday slots.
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
			{notifyTimerOnCalendar, "the timer's schedule: every five-minute tick of every day, so the sender sees the ticks it turns into slots in the configured zone, whatever zone notify.conf names"},
			{"Persistent=true", "the timer's Persistent, so a boot after a missed slot sends the digest instead of waiting for the next one"},
		} {
			if !holds(want.text) {
				t.Errorf("%s's provisioning holds no line with %q, which the notifier needs (%s) (issue #644, issue #763)",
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

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newNotifyHarness(t)
			h.enable(t)
			h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

			if tc.secrets != nil {
				h.writeSecrets(t, tc.secrets...)
			}

			stdout, stderr, err := h.run(t, monday, nil, "test")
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

			// The timer's send keeps ADR 0051's rule for the same cases: exit 0, no curl, and the entries kept.
			before := h.queueText(t)

			stdout, stderr, sendErr := h.run(t, monday, nil, "send")
			if sendErr != nil {
				t.Errorf("dev/notify.sh send exited non-zero with %s: a missing or malformed secret is no error for the timer's run, which retries at its next tick (ADR 0051, issue #743)\n%v\nstdout: %s\nstderr: %s",
					tc.name, sendErr, stdout, stderr)
			}

			if calls := h.curlCalls(t); len(calls) != 0 {
				t.Errorf("dev/notify.sh send called curl %d time(s) with %s: without a token and a chat id there is no message to send (ADR 0051, issue #743)",
					len(calls), tc.name)
			}

			if diff := cmp.Diff(before, h.queueText(t)); diff != "" {
				t.Errorf("dev/notify.sh send changed the queue with %s (-want +got):\n%s\nA missing secret leaves the entries open, and resolving them is the dispatcher's job (ADR 0051, issue #743)",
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

	monday := notifyAt(t, notifyZone, "2026-03-30", 10, 0)

	h := newNotifyHarness(t)
	h.recordCurlEnv(t)
	h.enable(t)
	h.writeValidSecrets(t)
	h.mustQueue(t, monday-3600, "pr", "101", "fix the site check")

	extra := make(map[string]string, len(notifyCurlHeldBack))
	for _, name := range notifyCurlHeldBack {
		extra[name] = "sentinel-" + name
	}

	stdout, stderr, err := h.run(t, monday, extra, "send")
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
