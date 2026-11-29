// Pins how the dispatcher's Telegram notifier is installed (issue #644, ADR 0051) and the two unit files that run
// it, the follow-ups of issue #743: dev/lima.yaml writes the units for a new VM and dev/vm-notify.sh writes them
// again with make vm-notify, so the two copies are compared byte for byte, and the installation is run in a
// sandbox - the fake limactl of sandbox_test.go, a fake sudo that redirects /etc and /usr/local under the
// sandbox's own root, and a recording systemctl - so no test touches a real Lima, the machine's /etc or its
// systemd, and no test reaches a network.
//
// The test of the copies is green while the two files agree, and its planted-difference cases run the same
// comparison on modified copies and require it to name the unit, so it fails if the comparison were a no-op.
package devenv_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// vmNotifyGenerator is the generator make vm-notify runs on the host clone: it prints the script the VM runs.
const vmNotifyGenerator = "dev/vm-notify.sh"

// vmNotifyCall is the function the printed script is, and the last line that calls it: a stream cut short before
// that line installs nothing (issue #692's rule, which dev/vm-notify.sh follows).
const vmNotifyCall = "vm_notify"

// vmNotifyDoneLine is the line the VM prints when it has finished, and the line the make recipe requires of the
// VM's output.
const vmNotifyDoneLine = "vm-notify: done"

// The paths the VM side installs: the sender root-owned outside every workspace mount, and the two user units of
// /etc/systemd/user (issue #644).
const (
	vmNotifyInstallDir = "/usr/local/lib/shift2eu/notify"
	vmNotifyInstalled  = vmNotifyInstallDir + "/notify.sh"
	vmNotifyUnitDir    = "/etc/systemd/user"
)

// notifyUnitFiles are the two systemd user units dev/lima.yaml and dev/vm-notify.sh each write. They are found by
// the file name their here-document's redirection writes: each file picks its own heredoc marker (dev/lima.yaml's
// NOTIFYSERVICE against dev/vm-notify.sh's SHIFT2EU_NOTIFY_SERVICE), so the marker identifies nothing and the
// destination does.
var notifyUnitFiles = []string{notifyServiceUnit, notifyTimerUnit}

// vmNotifySenderMarker is the marker the sender travels under on its way to the VM: dev/vm-notify.sh wraps
// dev/notify.sh in it, and dev/lima.yaml wraps its own copy in it too.
const vmNotifySenderMarker = "SHIFT2EU_NOTIFY_SENDER"

// hereDocumentBody returns the body of the here-document whose opener names marker: every line after the opener up
// to the line that is the marker on its own, each with its newline. It looks for the opener wherever it is, so a
// here-document nested in another one is found as well - dev/vm-notify.sh carries the two units inside the stream
// it prints - and it applies no change to the body: what it returns is the text the VM installs.
func hereDocumentBody(t *testing.T, lines []string, marker, where string) string {
	t.Helper()

	open := -1

	for i, line := range lines {
		if !strings.Contains(line, "<<'"+marker+"'") {
			continue
		}

		if open >= 0 {
			t.Fatalf("%s opens more than one <<'%s' here-document, so this test cannot tell which copy the VM installs (issue #743)", where, marker)
		}

		open = i
	}

	if open < 0 {
		t.Fatalf("%s carries no <<'%s' here-document, so the file it writes never reaches the VM (issue #743)", where, marker)
	}

	for j := open + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == marker {
			return strings.Join(lines[open+1:j], "\n") + "\n"
		}
	}

	t.Fatalf("%s opens a <<'%s' here-document and never ends it, so the shell reads the rest of the file as its body (issue #743)", where, marker)

	return ""
}

// notifyUnitBody returns the body of the here-document a text writes unit with: the opener is the line that names
// the unit in its redirection and opens a here-document (`cat >"${tmp}/<unit>" <<'<marker>'`), and the body runs to
// the line that is that marker on its own, each line with its newline. The marker is read from the opener, so each
// file keeps its own, and the body is returned as it stands: nothing outside the here-document's own lines is
// removed.
func notifyUnitBody(t *testing.T, lines []string, unit, where string) string {
	t.Helper()

	open := -1
	marker := ""

	for i, line := range lines {
		if !strings.Contains(line, unit) {
			continue
		}

		at := strings.Index(line, "<<'")
		if at < 0 {
			continue
		}

		rest := line[at+len("<<'"):]

		end := strings.Index(rest, "'")
		if end < 0 {
			continue
		}

		if open >= 0 {
			t.Fatalf("%s writes %s more than once, so this test cannot tell which copy the VM installs (issue #743)", where, unit)
		}

		open, marker = i, rest[:end]
	}

	if open < 0 {
		t.Fatalf("%s writes no <<'...' here-document for %s, so it installs no such unit (issue #743)", where, unit)
	}

	for j := open + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == marker {
			return strings.Join(lines[open+1:j], "\n") + "\n"
		}
	}

	t.Fatalf("%s opens a <<'%s' here-document for %s and never ends it, so the shell reads the rest of the file as its body (issue #743)", where, marker, unit)

	return ""
}

// notifyUnitCopies returns the two units a text carries, by unit name, each taken from the here-document it is
// written in.
func notifyUnitCopies(t *testing.T, lines []string, where string) map[string]string {
	t.Helper()

	units := make(map[string]string, len(notifyUnitFiles))

	for _, unit := range notifyUnitFiles {
		units[unit] = notifyUnitBody(t, lines, unit, where)
	}

	return units
}

// notifyUnitDrift returns the units whose two copies differ, in the fixed unit order, and a unit one copy leaves
// out. It is the comparison the two files' copies have to pass, kept apart so a test can run it on modified copies
// and prove that a change is caught.
func notifyUnitDrift(templateUnits, updateUnits map[string]string) []string {
	var drift []string

	for _, unit := range notifyUnitFiles {
		template, inTemplate := templateUnits[unit]
		update, inUpdate := updateUnits[unit]

		if !inTemplate || !inUpdate || template != update {
			drift = append(drift, unit)
		}
	}

	return drift
}

// notifyProvisioningLines returns every line of dev/lima.yaml's provisioning scripts, dedented the way Lima's YAML
// block scalar dedents them (provisionScripts reads them through limaBlockContent), which is the one normalisation
// the comparison of the two copies applies: a here-document's body is indented in neither file, so beyond the
// block scalar's dedent the two copies must be identical byte for byte.
func notifyProvisioningLines(t *testing.T, template string) []string {
	t.Helper()

	var lines []string

	for _, script := range provisionScripts(t, template) {
		lines = append(lines, script.script...)
	}

	return lines
}

// TestNotifyUnitsAreTheSameInTheTemplateAndTheUpdate pins the two unit files (issue #743, point 1): dev/lima.yaml
// writes shift2eu-notify.service and shift2eu-notify.timer for a new VM, and dev/vm-notify.sh writes them again
// with make vm-notify, and only a comment kept the two copies equal. The comparison removes the YAML block
// scalar's indentation and nothing else, so a changed schedule, a changed ExecStart, a dropped blank line or a
// trailing space is drift. The plant cases run the same comparison on modified copies and require it to name the
// unit, so the test cannot pass as a comparison that looks at nothing.
func TestNotifyUnitsAreTheSameInTheTemplateAndTheUpdate(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	update := readRepoFile(t, vmNotifyGenerator)

	templateUnits := notifyUnitCopies(t, notifyProvisioningLines(t, template), limaTemplateRepoPath)
	updateUnits := notifyUnitCopies(t, strings.Split(update, "\n"), vmNotifyGenerator)

	// The copies cannot both be empty: each file holds the line that makes its unit the notifier's, so a marker
	// that moved fails here instead of passing a comparison of two empty strings.
	for _, want := range []struct {
		unit  string
		holds string
		why   string
	}{
		{unit: notifyServiceUnit, holds: "ExecStart=" + vmNotifyInstalled + " send", why: "the service runs the installed copy's send subcommand"},
		{unit: notifyTimerUnit, holds: notifyTimerOnCalendar, why: "the timer hands the sender every five-minute tick, and the sender decides which of them is a slot in the configured zone"},
	} {
		for where, units := range map[string]map[string]string{limaTemplateRepoPath: templateUnits, vmNotifyGenerator: updateUnits} {
			if !strings.Contains(units[want.unit], want.holds) {
				t.Errorf("%s writes %s without %q, which the unit needs (%s) (issue #743):\n%s",
					where, want.unit, want.holds, want.why, units[want.unit])
			}
		}
	}

	for _, unit := range notifyUnitDrift(templateUnits, updateUnits) {
		diff := cmp.Diff(templateUnits[unit], updateUnits[unit])
		if diff == "" {
			diff = "(one file writes no " + unit + " at all)"
		}

		t.Errorf("%s and %s write %s differently (-%s +%s):\n%s\nBoth files write the same two units byte for byte, after only the YAML block scalar's indentation is removed, and the VM gets whichever the maintainer installed last (issue #743)",
			limaTemplateRepoPath, vmNotifyGenerator, unit, limaTemplateRepoPath, vmNotifyGenerator, diff)
	}

	plants := []struct {
		name string
		edit func(units map[string]string)
		want []string
	}{
		{
			name: "the copies as they are",
			edit: func(map[string]string) {},
			want: nil,
		},
		{
			name: "a line added to the service",
			edit: func(units map[string]string) {
				units[notifyServiceUnit] += "\n"
			},
			want: []string{notifyServiceUnit},
		},
		{
			// The zoned schedule issue #763 replaced: a timer of its own zone loses the ticks a tz= other than
			// Europe/Amsterdam needs, so it is the drift the comparison has to catch. The plant rewrites whatever
			// schedule the unit names, so it holds both before and after the change to a zone-less timer.
			name: "the timer's schedule changed",
			edit: func(units map[string]string) {
				units[notifyTimerUnit] = notifyReplaceTimerSchedule(units[notifyTimerUnit])
			},
			want: []string{notifyTimerUnit},
		},
		{
			name: "the service's ExecStart changed",
			edit: func(units map[string]string) {
				units[notifyServiceUnit] = strings.Replace(units[notifyServiceUnit], vmNotifyInstalled+" send", vmNotifyInstalled+" test", 1)
			},
			want: []string{notifyServiceUnit},
		},
		{
			name: "the timer left out of one copy",
			edit: func(units map[string]string) {
				delete(units, notifyTimerUnit)
			},
			want: []string{notifyTimerUnit},
		},
		{
			name: "both units changed",
			edit: func(units map[string]string) {
				units[notifyServiceUnit] = strings.Replace(units[notifyServiceUnit], "Type=oneshot", "Type=simple", 1)
				units[notifyTimerUnit] = strings.Replace(units[notifyTimerUnit], "Persistent=true", "Persistent=false", 1)
			},
			want: []string{notifyServiceUnit, notifyTimerUnit},
		},
	}

	for _, plant := range plants {
		t.Run("planted: "+plant.name, func(t *testing.T) {
			t.Parallel()

			modified := make(map[string]string, len(updateUnits))
			for unit, body := range updateUnits {
				modified[unit] = body
			}

			before := modified[notifyServiceUnit] + modified[notifyTimerUnit]

			plant.edit(modified)

			drift := notifyUnitDrift(templateUnits, modified)

			if diff := cmp.Diff(plant.want, drift); diff != "" {
				t.Fatalf("the comparison names the wrong units with %s (-want +got):\n%s\nA planted difference must be caught, or the test above only looks like it compares the copies (issue #743)",
					plant.name, diff)
			}

			// A plant that changes neither body nor the set of units would make its case pass for no reason.
			if len(plant.want) > 0 && before == modified[notifyServiceUnit]+modified[notifyTimerUnit] && len(modified) == len(updateUnits) {
				t.Fatalf("the plant %s changed nothing, so it pins no difference (issue #743)", plant.name)
			}
		})
	}
}

// notifyReplaceTimerSchedule rewrites the timer's OnCalendar line, whatever schedule it names, to a zoned two-hour
// schedule: a plant that pins the drift issue #763 removed holds both before and after the change, when dev/lima.yaml
// and dev/vm-notify.sh still named a zone and when they name none. A unit with no OnCalendar line is returned as it
// stands, so the plant's own "changed nothing" guard reports it instead of this helper passing silently.
func notifyReplaceTimerSchedule(unit string) string {
	lines := strings.Split(unit, "\n")

	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "OnCalendar=") {
			lines[i] = "OnCalendar=Mon..Fri *-*-* 10..18:00/10:00 Europe/Amsterdam"
		}
	}

	return strings.Join(lines, "\n")
}

// notifyServicePathLine is the one line that pins the PATH the installed copy runs with, and the only one the
// service may set: the timer runs it with the VM user's manager environment, whose PATH puts the agent-writable
// ~/.local/bin first, where an agent could plant a curl that saves its standard input - the bot token - without
// matching any deny pattern (issue #743, the audit's finding). Pinning it outside the sender keeps the sender's own
// PATH-only lookup of curl, which the tests observe through the fake curl first on PATH.
const notifyServicePathLine = "Environment=PATH=/usr/bin:/bin"

// notifyPathPinnedPrefix is what every command of docs/dev-environment.md that runs the installed copy begins with:
// the same PATH, handed to the one command the maintainer runs as the VM user, so the sender finds /usr/bin/curl
// rather than a file an agent put in ~/.local/bin (issue #743, the audit's finding).
const notifyPathPinnedPrefix = "/usr/bin/env PATH=/usr/bin:/bin "

// notifyServiceUnsetNames are the variables the service's UnsetEnvironment= has to drop (issues #754 and #763, ADR
// 0051): the timer runs the installed copy with the VM user's manager environment, which any process running as that
// user can change - `systemctl --user set-environment LD_PRELOAD=...`, `import-environment`, or the D-Bus tools that
// do the same - so the library would load inside the sender, where ~/.config/shift2eu-notify/telegram.env is
// readable. LD_AUDIT preloads a shared object before anything else runs, and GCONV_PATH and LOCPATH redirect the
// modules glibc loads while it starts, which is the same route without the two variables a reviewer expects. The
// clock and the zone the sender sends in are the same route (issue #763): SHIFT2EU_NOTIFY_NOW is the sender's fake
// clock, TZDIR is where it looks up the zone notify.conf names, and TZ is the zone date reads, so a name planted
// there would move a digest to any instant or zone the planter likes. The unit drops all eight itself, in the copy
// dev/lima.yaml writes and the one dev/vm-notify.sh writes, and the order of the names is the unit's own.
var notifyServiceUnsetNames = []string{
	"LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "GCONV_PATH", "LOCPATH",
	"SHIFT2EU_NOTIFY_NOW", "TZDIR", "TZ",
}

// notifyServiceUnset returns the variable names a unit's [Service] section drops with its UnsetEnvironment= lines, in
// the order they are written: systemd takes the directive more than once, so a unit may spread them over lines.
func notifyServiceUnset(section []string) []string {
	var names []string

	for _, line := range section {
		value, ok := strings.CutPrefix(line, "UnsetEnvironment=")
		if !ok {
			continue
		}

		names = append(names, strings.Fields(value)...)
	}

	return names
}

// notifyUnitSection returns the code lines of a unit file's [name] section: every line after the header up to the
// next section's header, trimmed, without the blank lines and the comments. It fails when the section is not there
// at all, so a test that pins a line of it cannot pass on a unit that lost the section, and the failure names the
// unit the caller asked about - unitName - not whichever unit the helper was first written for (issue #743).
func notifyUnitSection(t *testing.T, unitName, unit, name, where string) []string {
	t.Helper()

	var lines []string

	in := false

	for _, line := range strings.Split(unit, "\n") {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			in = trimmed == "["+name+"]"

			continue
		}

		if !in || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		lines = append(lines, trimmed)
	}

	if len(lines) == 0 {
		t.Fatal(notifySectionMissing(unitName, name, where))
	}

	return lines
}

// notifySectionMissing is the failure notifyUnitSection gives the unit file that has no [name] section: the file it
// read, the unit the caller asked about, and the section. That unit is part of it, so a call for the timer names the
// timer (issue #743).
func notifySectionMissing(unitName, name, where string) string {
	return fmt.Sprintf("%s writes %s without a [%s] section, so this test cannot tell what the unit runs with (issue #743)", where, unitName, name)
}

// TestNotifyUnitSectionNamesTheUnitItWasGiven pins what notifyUnitSection says about a unit file that lost the
// section the caller asked about (issue #743): the failure names the unit the caller asked about, so a call for the
// timer never blames the service, and the file it read. A test cannot observe a t.Fatalf of a helper it calls from
// inside, so the message is built by notifySectionMissing, which this test calls on its own.
func TestNotifyUnitSectionNamesTheUnitItWasGiven(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		unitName string
		section  string
		want     string
	}{
		{
			name:     "the service",
			unitName: notifyServiceUnit,
			section:  "Service",
			want:     notifyServiceUnit + " without a [Service] section",
		},
		{
			name:     "the timer",
			unitName: notifyTimerUnit,
			section:  "Timer",
			want:     notifyTimerUnit + " without a [Timer] section",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := notifySectionMissing(tc.unitName, tc.section, vmNotifyGenerator)

			if !strings.Contains(got, tc.want) {
				t.Errorf("a %s that lost its section fails with %q, which does not say %q (issue #743)", tc.name, got, tc.want)
			}

			if !strings.Contains(got, vmNotifyGenerator) {
				t.Errorf("the failure %q does not name the file it read, %s (issue #743)", got, vmNotifyGenerator)
			}
		})
	}
}

// TestNotifyServicePinsThePathItRunsWith pins the service's environment (issue #743, the audit's finding): the timer
// starts the installed sender with the VM user's manager environment, whose PATH puts the agent-writable
// ~/.local/bin first, so an agent could plant ~/.local/bin/curl that saves its standard input - the bot token -
// and match no deny pattern. The unit pins PATH to the system directories, in the one copy dev/lima.yaml writes and
// the one dev/vm-notify.sh writes, and sets nothing else: an extra Environment line would be a second way into the
// sender's environment. The same section has to drop the two variables the same manager environment can carry into
// the sender, LD_PRELOAD and LD_LIBRARY_PATH (issue #754).
func TestNotifyServicePinsThePathItRunsWith(t *testing.T) {
	t.Parallel()

	files := []struct {
		where string
		units map[string]string
	}{
		{
			where: limaTemplateRepoPath,
			units: notifyUnitCopies(t, notifyProvisioningLines(t, readRepoFile(t, limaTemplateRepoPath)), limaTemplateRepoPath),
		},
		{
			where: vmNotifyGenerator,
			units: notifyUnitCopies(t, strings.Split(readRepoFile(t, vmNotifyGenerator), "\n"), vmNotifyGenerator),
		},
	}

	for _, file := range files {
		section := notifyUnitSection(t, notifyServiceUnit, file.units[notifyServiceUnit], "Service", file.where)

		var environment []string

		for _, line := range section {
			if strings.HasPrefix(line, "Environment=") || strings.HasPrefix(line, "EnvironmentFile=") {
				environment = append(environment, line)
			}
		}

		// The variables the manager's environment can carry into the sender: any process running as the VM
		// user sets them with `systemctl --user set-environment`, and the library they name then loads
		// inside the sender, where the bot token is readable (issue #754); the clock and the zone the sender
		// sends in are the same route (issue #763).
		unset := notifyServiceUnset(section)

		var missing []string

		for _, name := range notifyServiceUnsetNames {
			if !slices.Contains(unset, name) {
				missing = append(missing, name)
			}
		}

		if len(missing) != 0 {
			t.Errorf("%s writes %s's [Service] without %v in its UnsetEnvironment= lines (it drops %v): the timer runs the installed copy with the VM user's manager environment, which any process running as that user can change with `systemctl --user set-environment` or `import-environment`, and a preloaded library then runs inside the sender, where ~/.config/shift2eu-notify/telegram.env is readable; the clock and the zone the sender sends in are the same route, so a planted SHIFT2EU_NOTIFY_NOW, TZDIR or TZ would move or lose a digest (issues #754 and #763, ADR 0051)\n%s",
				file.where, notifyServiceUnit, missing, unset, file.units[notifyServiceUnit])
		}

		if diff := cmp.Diff([]string{notifyServicePathLine}, environment); diff != "" {
			t.Errorf("%s writes %s's [Service] with the environment lines below, want exactly %q (-want +got):\n%s\nThe timer runs the installed copy with the VM user's manager environment, whose PATH puts the agent-writable ~/.local/bin first: an agent could plant a curl there that saves its standard input, the bot token, and match no deny pattern. The unit pins PATH outside the sender, so the sender keeps finding curl through PATH (issue #743)\n%s",
				file.where, notifyServiceUnit, notifyServicePathLine, diff, file.units[notifyServiceUnit])
		}
	}
}

// notifyInstalledRuns returns the lines of text that run the installed copy: the commands the page tells the
// maintainer to run as the VM user, which the sender's own path names. A run is a line where the installed path
// stands as a whitespace-separated field in command position, so either first on the line or right after the env
// command and its NAME=value assignments - the pinned form the page must keep. Prose that only names the path has
// another field in front of it and is not a run.
func notifyInstalledRuns(text string) []string {
	var runs []string

	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)

		if notifyRunsTheInstalledCopy(trimmed) {
			runs = append(runs, trimmed)
		}
	}

	return runs
}

// notifyRunsTheInstalledCopy reports whether one line runs the installed copy: the path is one of its fields and
// every field in front of it belongs to the env command - the absolute /usr/bin/env of the pinned form, or the bare
// env of a line that dropped the absolute path - and that command's NAME=value assignments. It selects both
// spellings on purpose, so a line that reaches the sender through a bare env or with another PATH is selected and
// then refused by the pinned prefix, instead of being skipped as prose and never looked at.
func notifyRunsTheInstalledCopy(line string) bool {
	fields := strings.Fields(line)

	for at, field := range fields {
		if field == notifyInstalledScript {
			return notifyEnvOnlyFields(fields[:at])
		}
	}

	return false
}

// notifyEnvOnlyFields reports whether fields are all of what stands in front of the installed path in one of its
// runs: an optional env command first, then only its NAME=value assignments. A field that is neither makes the path
// an argument of something else - echo's, or a sentence's - which is not a run of the sender.
func notifyEnvOnlyFields(fields []string) bool {
	env := false

	for _, field := range fields {
		if !env && (field == "/usr/bin/env" || field == "env") {
			env = true

			continue
		}

		if !env || !notifyAssignment(field) {
			return false
		}
	}

	return true
}

// notifyAssignment reports whether field is one NAME=value assignment: a shell name env accepts, then =.
func notifyAssignment(field string) bool {
	name, _, ok := strings.Cut(field, "=")
	if !ok || name == "" {
		return false
	}

	for at, r := range name {
		if r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (at > 0 && r >= '0' && r <= '9') {
			continue
		}

		return false
	}

	return true
}

// TestDevEnvironmentRunsTheInstalledNotifierOnAPinnedPath pins the page's commands (issue #743, the audit's
// finding): a maintainer runs the setup check, and the switch and the status, as the VM user, whose PATH puts the
// agent-writable ~/.local/bin first. Every command that starts the installed copy hands it PATH=/usr/bin:/bin
// through /usr/bin/env, so a curl an agent planted in ~/.local/bin never sees the bot token. The page keeps at
// least the setup check, which the test requires, so the test cannot pass merely because no command is left to
// check.
func TestDevEnvironmentRunsTheInstalledNotifierOnAPinnedPath(t *testing.T) {
	t.Parallel()

	runs := notifyInstalledRuns(readRepoFile(t, devEnvironmentPage))

	if len(runs) == 0 {
		t.Fatalf("%s runs %s on no line: the maintainer's setup check and the switch are run as the VM user, whose PATH puts the agent-writable ~/.local/bin first, and the page is where they are told to run them; this test would otherwise pass without looking at anything (issue #743)",
			devEnvironmentPage, notifyInstalledScript)
	}

	for _, run := range runs {
		if !strings.HasPrefix(run, notifyPathPinnedPrefix) {
			t.Errorf("%s runs it as %q without beginning the line with %q: the VM user's PATH puts the agent-writable ~/.local/bin first, so an agent could plant a curl there that saves its standard input - the bot token - and match no deny pattern (issue #743)",
				devEnvironmentPage, run, notifyPathPinnedPrefix)
		}
	}

	// The setup check is the run the page exists for after make vm-notify-key: without it the page tells no
	// maintainer to send a message, and the lines above would pin nothing anyone runs.
	check := notifyPathPinnedPrefix + notifyInstalledScript + " test"

	if !slices.ContainsFunc(runs, func(run string) bool { return strings.HasPrefix(run, check) }) {
		t.Errorf("%s runs no line beginning %q: the setup check is the run that tells a maintainer whether the token and the chat id work, and it is run with the same pinned PATH as the rest (issue #743)\nruns: %v",
			devEnvironmentPage, check, runs)
	}
}

// TestNotifyInstalledRunsFindsTheInstalledCopysRuns pins the selector the page's test above uses (issue #743): a
// line runs the installed copy when the path is the command there, either first on the line or right after the env
// command and its assignments; a line that only names the path, as another command's argument or in prose, is not a
// run. The selector keeps the bare form and the unpinned env spellings in its answer on purpose, so the test above
// refuses them rather than skipping them; the cases here pin what it selects and what it leaves alone.
func TestNotifyInstalledRunsFindsTheInstalledCopysRuns(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
		// run is what the selector must return: the line is one of the installed copy's runs.
		run bool
		// pinned is what the page's prefix check must make of the line: it begins the pinned form.
		pinned bool
	}{
		{
			name:   "the pinned form",
			text:   notifyPathPinnedPrefix + notifyInstalledScript + " test",
			run:    true,
			pinned: true,
		},
		{
			name: "the bare form of a page the pinned prefix is missing from",
			text: notifyInstalledScript + " test",
			run:  true,
		},
		{
			name: "a bare env with the pinned PATH, which drops the absolute /usr/bin/env",
			text: "env PATH=/usr/bin:/bin " + notifyInstalledScript + " on",
			run:  true,
		},
		{
			name: "another PATH, which puts the agent-writable directory first again",
			text: "/usr/bin/env PATH=/usr/local/bin:/usr/bin:/bin " + notifyInstalledScript + " status",
			run:  true,
		},
		{
			name: "an assignment between the env and the path",
			text: "/usr/bin/env LC_ALL=C PATH=/usr/bin:/bin " + notifyInstalledScript + " status",
			run:  true,
		},
		{
			name: "an argument of another command",
			text: "echo " + notifyPathPinnedPrefix + notifyInstalledScript + " test",
		},
		{
			name: "an argument of a command behind an env",
			text: "/usr/bin/env PATH=/usr/bin:/bin echo " + notifyInstalledScript + " test",
		},
		{
			name: "a prose mention",
			text: "the root-owned notifier " + notifyInstalledScript + ", and the timer runs its send",
		},
		{
			name: "a mention inside a code span",
			text: "runs `" + notifyInstalledScript + "` and the timer",
		},
		{
			name: "a line that names something else",
			text: "make vm-notify",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runs := notifyInstalledRuns(tc.text)

			if got := len(runs) > 0; got != tc.run {
				t.Fatalf("notifyInstalledRuns(%q) selected %v, want %v: a line that runs the installed copy must be selected, so the page's pinned path is checked on it, and a line that only names it must not be, so prose is not read as a command (issue #743)",
					tc.text, runs, tc.run)
			}

			pinned := slices.ContainsFunc(runs, func(run string) bool { return strings.HasPrefix(run, notifyPathPinnedPrefix) })

			if pinned != tc.pinned {
				t.Errorf("the pinned prefix %q is found on %v, want %v: only the form the page keeps may pass the check above, and a bare env or another PATH must be refused there (issue #743)",
					notifyPathPinnedPrefix, pinned, tc.pinned)
			}
		})
	}
}

// notifierMentions returns what text says about the installed copy outside its comments: the lines that name it,
// trimmed, and the ones whose mention does not carry the pinned prefix right in front of it. A Makefile comment is
// skipped, because it is prose the maintainer reads and not a line that runs anything.
func notifierMentions(text string) (mentions, unpinned []string) {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "#") || !strings.Contains(trimmed, notifyInstalledScript) {
			continue
		}

		mentions = append(mentions, trimmed)

		for at := 0; ; {
			next := strings.Index(trimmed[at:], notifyInstalledScript)
			if next < 0 {
				break
			}

			next += at

			if !strings.HasSuffix(trimmed[:next], notifyPathPinnedPrefix) {
				unpinned = append(unpinned, trimmed)

				break
			}

			at = next + len(notifyInstalledScript)
		}
	}

	return mentions, unpinned
}

// TestMakefileRunsTheInstalledNotifierOnThePinnedPath pins the Makefile's own mention of the installed copy (issue
// #743): make vm-notify-key ends its success message by telling the maintainer to run the setup check, and that
// instruction is a command the maintainer copies, so the path in it carries the same /usr/bin/env PATH=/usr/bin:/bin
// the page's runs do. The page's selector does not apply here - make quotes the message inside an echo, so the path
// is not in command position - and every occurrence of the path outside a Makefile comment must stand behind the
// pinned prefix instead. The comment above the recipe names the sender by its bare name, so no prose is checked.
func TestMakefileRunsTheInstalledNotifierOnThePinnedPath(t *testing.T) {
	t.Parallel()

	mentions, unpinned := notifierMentions(readRepoFile(t, makefilePath))

	if len(mentions) == 0 {
		t.Fatalf("%s names %s on no line outside a comment: make vm-notify-key ends by telling the maintainer to run the setup check with the installed copy, and this test would otherwise pass without looking at anything (issue #743)",
			makefilePath, notifyInstalledScript)
	}

	if diff := cmp.Diff([]string(nil), unpinned); diff != "" {
		t.Errorf("%s names the installed copy without the pinned prefix %q in front of it on the lines below (-want +got):\n%s\nThe success message tells the maintainer to run the setup check, and the VM user's PATH puts the agent-writable ~/.local/bin first, so a curl an agent planted there could save its standard input, the bot token (issue #743)",
			makefilePath, notifyPathPinnedPrefix, diff)
	}

	// The check above is only as good as its reading of the file: planted text pins what it refuses, so a helper that
	// matched nothing could not pass it for a Makefile whose message lost the pinned PATH.
	planted := []struct {
		name     string
		text     string
		mentions int
		unpinned int
	}{
		{
			name:     "the pinned success message",
			text:     "\techo \"written; check them with " + notifyPathPinnedPrefix + notifyInstalledScript + " test in the VM\"\n",
			mentions: 1,
		},
		{
			name:     "a message that lost the pinned PATH",
			text:     "\techo \"written; check them with " + notifyInstalledScript + " test in the VM\"\n",
			mentions: 1,
			unpinned: 1,
		},
		{
			name:     "a message that reaches it through a bare env",
			text:     "\techo \"written; check them with env PATH=/usr/bin:/bin " + notifyInstalledScript + " test in the VM\"\n",
			mentions: 1,
			unpinned: 1,
		},
		{
			name: "a comment that names the path, which is prose",
			text: "# installs it at " + notifyInstalledScript + " in the VM\n",
		},
	}

	for _, tc := range planted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mentions, unpinned := notifierMentions(tc.text)

			if len(mentions) != tc.mentions || len(unpinned) != tc.unpinned {
				t.Fatalf("notifierMentions(%q) read %d mentions and %d unpinned, want %d and %d: a planted %s must be read as such, or the check above only looks like it pins the message (issue #743)",
					tc.text, len(mentions), len(unpinned), tc.mentions, tc.unpinned, tc.name)
			}
		})
	}
}

// vmNotifyStream runs dev/vm-notify.sh for sender and returns the script it prints, which is what make vm-notify
// pipes into limactl.
func vmNotifyStream(t *testing.T, sb *sandbox, sender string) string {
	t.Helper()

	stdout, stderr, err := sb.run(t, scriptPath(t, vmNotifyGenerator), []string{sender}, sb.baseEnv(), "")
	if err != nil {
		t.Fatalf("%s exited non-zero for %s: %v\nstderr: %s", vmNotifyGenerator, sender, err, stderr)
	}

	if strings.TrimSpace(stdout) == "" {
		t.Fatalf("%s printed nothing for %s: the VM would run an empty script", vmNotifyGenerator, sender)
	}

	return stdout
}

// TestVMNotifyGeneratorPrintsTheScriptTheVMRuns pins what make vm-notify sends the VM (issue #743, point 2): the
// generator exits 0 on the repository's own sender, what it prints parses with sh -n, its last line is the call
// that runs the installation, the sender travels inside it byte for byte, and each unit it writes is the one
// dev/lima.yaml writes.
func TestVMNotifyGeneratorPrintsTheScriptTheVMRuns(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)
	stream := vmNotifyStream(t, sb, scriptPath(t, notifyScriptPath))

	cmd := exec.Command("sh", "-n")
	cmd.Env = envList(sb.baseEnv())
	cmd.Stdin = strings.NewReader(stream)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("what %s prints does not parse, so limactl's `sh -s` runs nothing of it: %v\n%s", vmNotifyGenerator, err, out)
	}

	lines := strings.Split(strings.TrimSuffix(stream, "\n"), "\n")

	if got := lines[len(lines)-1]; got != vmNotifyCall {
		t.Errorf("the script %s prints ends with %q, want %q: without that last line nothing calls the function that installs, so a whole stream installs nothing (issue #692, issue #743)",
			vmNotifyGenerator, got, vmNotifyCall)
	}

	if diff := cmp.Diff(readRepoFile(t, notifyScriptPath), hereDocumentBody(t, lines, vmNotifySenderMarker, vmNotifyGenerator+"'s stream")); diff != "" {
		t.Errorf("the stream %s prints does not carry %s byte for byte, so the VM would install a sender that is not the one the tests run (-want +got):\n%s\nThe sender is the file the dispatcher's queue and digest are pinned against, and only the installed copy runs (issue #644, issue #743)",
			vmNotifyGenerator, notifyScriptPath, diff)
	}

	templateUnits := notifyUnitCopies(t, notifyProvisioningLines(t, readRepoFile(t, limaTemplateRepoPath)), limaTemplateRepoPath)
	streamUnits := notifyUnitCopies(t, lines, vmNotifyGenerator+"'s stream")

	for _, unit := range notifyUnitFiles {
		if diff := cmp.Diff(templateUnits[unit], streamUnits[unit]); diff != "" {
			t.Errorf("the stream %s prints writes %s differently from what %s writes in the VM (-want +got):\n%s\nThe two copies must be the same unit, or a VM keeps the one the last installation wrote (issue #743)",
				vmNotifyGenerator, unit, limaTemplateRepoPath, diff)
		}
	}
}

// TestVMNotifyGeneratorRefusesASenderItsHereDocumentCannotCarry pins the generator's refusals (issue #743): a
// sender that is not there, is empty, holds its own here-document's delimiter line, or does not end with a newline
// would not travel byte for byte, so the generator refuses it before it prints anything and make sends the VM
// nothing.
func TestVMNotifyGeneratorRefusesASenderItsHereDocumentCannotCarry(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// content returns what the case writes into the sender; nil leaves it missing.
		content func(sender string) string
	}{
		{name: "the sender is missing", content: nil},
		{name: "the sender is empty", content: func(string) string { return "" }},
		{name: "the sender holds its here-document's delimiter line", content: func(sender string) string {
			return sender + vmNotifySenderMarker + "\n"
		}},
		{name: "the sender does not end with a newline", content: func(sender string) string {
			return strings.TrimSuffix(sender, "\n")
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)
			sender := filepath.Join(t.TempDir(), "notify.sh")

			if tc.content != nil {
				writeFileMode(t, sender, []byte(tc.content(readRepoFile(t, notifyScriptPath))), 0o755)
			}

			stdout, stderr, err := sb.run(t, scriptPath(t, vmNotifyGenerator), []string{sender}, sb.baseEnv(), "")
			if err == nil {
				t.Fatalf("%s exited 0 with %s: the refusal is what keeps a cut sender out of the VM (issue #743)", vmNotifyGenerator, tc.name)
			}

			if stdout != "" {
				t.Errorf("%s printed %q on stdout with %s, although it refused: make pipes stdout into the VM, so a part of the script would run there (issue #743)\nstderr: %s",
					vmNotifyGenerator, stdout, tc.name, stderr)
			}

			if !strings.Contains(stderr, sender) {
				t.Errorf("%s's refusal does not name %s, the file it refused, so a maintainer cannot tell which one to fix (issue #743): %s",
					vmNotifyGenerator, sender, stderr)
			}
		})
	}

	// The generator takes exactly one argument, the sender the make recipe hands it: run without one, it names its
	// usage and prints nothing, so make never pipes a script built from nothing into the VM.
	t.Run("no sender argument", func(t *testing.T) {
		t.Parallel()

		sb := newSandbox(t)

		stdout, stderr, err := sb.run(t, scriptPath(t, vmNotifyGenerator), nil, sb.baseEnv(), "")
		if err == nil {
			t.Fatalf("%s exited 0 without the sender argument, so make vm-notify could print and send a script built from nothing (issue #743)", vmNotifyGenerator)
		}

		if stdout != "" {
			t.Errorf("%s printed %q on stdout without the sender argument: make pipes stdout into the VM (issue #743)\nstderr: %s",
				vmNotifyGenerator, stdout, stderr)
		}

		if !strings.Contains(stderr, "usage") {
			t.Errorf("%s's refusal without the sender argument does not name its usage, so a maintainer cannot tell how to run it (issue #743): %s",
				vmNotifyGenerator, stderr)
		}
	})
}

// notifyRootInstall reports whether args is one install call that writes dest with mode and asks root for both
// the owner and the group. A fake sudo cannot change ownership - the tests run as the user who runs them - so the
// ownership is pinned where it is observable: in what the VM side asks root for.
func notifyRootInstall(args []string, dest, mode string) bool {
	if len(args) == 0 || args[0] != "install" || args[len(args)-1] != dest {
		return false
	}

	var owner, group, got string

	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-m":
			got = args[i+1]
		case "-o":
			owner = args[i+1]
		case "-g":
			group = args[i+1]
		}
	}

	return got == mode && owner == "root" && group == "root"
}

// TestVMNotifyScriptInstallsTheNotifierAndItsUnits pins what the printed script does in the VM (issue #743, point
// 2): run with sh -s as limactl runs it, it installs the sender byte for byte as /usr/local/lib/shift2eu/notify/
// notify.sh, mode 0755, and the two units into /etc/systemd/user, mode 0644, each staged as a hidden .<name>.new
// and moved into place, ownership asked of root as -o root -g root; it reloads the user manager and enables the
// timer; and it prints the line the make recipe requires. A fake sudo redirects /etc and /usr/local under the
// sandbox's root, so no test touches the machine it runs on.
func TestVMNotifyScriptInstallsTheNotifierAndItsUnits(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)
	sb.useFakeVMSudo(t)
	sb.useFakeSystemctl(t)

	stream := vmNotifyStream(t, sb, scriptPath(t, notifyScriptPath))

	stdout, stderr, err := sb.runStream(t, sb.baseEnv(), stream)
	if err != nil {
		t.Fatalf("the script %s prints exited non-zero in the VM: %v\nstdout: %s\nstderr: %s", vmNotifyGenerator, err, stdout, stderr)
	}

	if lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n"); !slices.Contains(lines, vmNotifyDoneLine) {
		t.Errorf("the script %s prints never writes %q on stdout, the line the make recipe requires; without it make fails the installation although it finished (issue #743)\nstdout: %s\nstderr: %s",
			vmNotifyGenerator, vmNotifyDoneLine, stdout, stderr)
	}

	templateUnits := notifyUnitCopies(t, notifyProvisioningLines(t, readRepoFile(t, limaTemplateRepoPath)), limaTemplateRepoPath)

	files := []struct {
		name string
		path string
		mode os.FileMode
		want string
	}{
		{
			name: "the sender",
			path: filepath.Join(sb.root, filepath.FromSlash(vmNotifyInstalled)),
			mode: 0o755,
			want: readRepoFile(t, notifyScriptPath),
		},
		{
			name: "the service unit",
			path: filepath.Join(sb.root, filepath.FromSlash(vmNotifyUnitDir), notifyServiceUnit),
			mode: 0o644,
			want: templateUnits[notifyServiceUnit],
		},
		{
			name: "the timer unit",
			path: filepath.Join(sb.root, filepath.FromSlash(vmNotifyUnitDir), notifyTimerUnit),
			mode: 0o644,
			want: templateUnits[notifyTimerUnit],
		},
	}

	for _, file := range files {
		info, statErr := os.Stat(file.path)
		if statErr != nil {
			t.Fatalf("the script %s prints installed no %s at %s: the timer runs the installed copy, never the workspace's (issue #644, issue #743): %v\nstdout: %s\nstderr: %s",
				vmNotifyGenerator, file.name, file.path, statErr, stdout, stderr)
		}

		if perm := info.Mode().Perm(); perm != file.mode {
			t.Errorf("the script %s prints installed %s as mode %04o, want %04o (issue #743)\nstdout: %s",
				vmNotifyGenerator, file.name, perm, file.mode, stdout)
		}

		body, readErr := os.ReadFile(file.path)
		if readErr != nil {
			t.Fatalf("read %s: %v", file.path, readErr)
		}

		if diff := cmp.Diff(file.want, string(body)); diff != "" {
			t.Errorf("the script %s prints installed %s with other content than the file it is (-want +got):\n%s\n(issue #743)",
				vmNotifyGenerator, file.name, diff)
		}
	}

	// Ownership and staging: each file is installed as a hidden .<name>.new beside its destination, with the mode
	// the destination gets, asking root for the owner and the group, and then moved into place with mv -f.
	staged := []struct {
		mode string
		dest string
	}{
		{mode: "0755", dest: vmNotifyInstalled},
		{mode: "0644", dest: vmNotifyUnitDir + "/" + notifyServiceUnit},
		{mode: "0644", dest: vmNotifyUnitDir + "/" + notifyTimerUnit},
	}

	sudoCalls := invocations(sb.argvLogText(t), "sudo")

	for _, file := range staged {
		newPath := filepath.Join(filepath.Dir(file.dest), "."+filepath.Base(file.dest)+".new")

		if !slices.ContainsFunc(sudoCalls, func(args []string) bool { return notifyRootInstall(args, newPath, file.mode) }) {
			t.Errorf("the script %s prints never installs %s as %q, mode %s, as root: the VM's copy is root-owned outside every path an agent can write, and it is staged beside its destination before the move (issue #644, issue #743)\nsudo calls: %v",
				vmNotifyGenerator, file.dest, newPath, file.mode, sudoCalls)
		}

		if moved := slices.ContainsFunc(sudoCalls, func(args []string) bool {
			return slices.Equal(args, []string{"mv", "-f", newPath, file.dest})
		}); !moved {
			t.Errorf("the script %s prints never moves %s into place with `mv -f`: the staged copy is what a crash leaves behind, so the move is what makes the installation whole (issue #743)\nsudo calls: %v",
				vmNotifyGenerator, file.dest, sudoCalls)
		}
	}

	// The timer is enabled for the VM user, after a reload: a unit that is written but never enabled never fires.
	want := [][]string{
		{"--user", "daemon-reload"},
		{"--user", "enable", "--now", notifyTimerUnit},
	}

	if diff := cmp.Diff(want, invocations(sb.argvLogText(t), "systemctl")); diff != "" {
		t.Errorf("the script %s prints asks the VM user's manager for the wrong calls (-want +got):\n%s\nIt reloads the user manager after writing the units and then enables the timer, or the notifier never sends a digest (issue #644, issue #743)",
			vmNotifyGenerator, diff)
	}
}

// notifyNoParseRefusal is the VM side's refusal of a sender that does not parse, which it prints before it installs
// anything (issue #743): only a sender the shell can parse is installed, because the timer runs the installed copy
// and a broken one would fail silently on every tick.
const notifyNoParseRefusal = "the sender does not parse; nothing installed"

// TestVMNotifyScriptRefusesASenderThatDoesNotParse pins the VM side's parse check (issue #743, the review's first
// finding): the generator carries a sender the shell cannot parse - it is neither empty nor missing, holds no
// delimiter line and ends with a newline, so only `sh -n` catches it - and the printed script then installs
// nothing: it exits non-zero, prints the refusal, leaves /usr/local and /etc/systemd/user alone, and asks neither
// sudo nor systemctl for anything. Without the check the script installs the unparsable sender and reports a
// finished installation.
func TestVMNotifyScriptRefusesASenderThatDoesNotParse(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)
	sb.useFakeVMSudo(t)
	sb.useFakeSystemctl(t)

	sender := filepath.Join(t.TempDir(), "notify.sh")

	// A sender every other check lets through and `sh -n` does not: the `if` is never closed.
	writeFileMode(t, sender, []byte("#!/bin/sh\nif true; then\n\techo unterminated\n"), 0o755)

	stream := vmNotifyStream(t, sb, sender)

	stdout, stderr, err := sb.runStream(t, sb.baseEnv(), stream)
	if err == nil {
		t.Fatalf("the script %s prints exited 0 with a sender that does not parse: it would then install a sender the timer runs and that fails on every tick (issue #743)\nstdout: %s\nstderr: %s",
			vmNotifyGenerator, stdout, stderr)
	}

	if !strings.Contains(stderr, notifyNoParseRefusal) {
		t.Errorf("the script %s prints refuses a sender that does not parse without saying %q, so a maintainer cannot tell why the installation stopped (issue #743)\nstdout: %s\nstderr: %s",
			vmNotifyGenerator, notifyNoParseRefusal, stdout, stderr)
	}

	// Nothing installed: the two directories the script creates are not there, so nothing was staged either.
	for _, dir := range []string{"/usr/local", vmNotifyUnitDir} {
		path := filepath.Join(sb.root, filepath.FromSlash(dir))

		if _, statErr := os.Stat(path); statErr == nil {
			t.Errorf("the script %s prints created %s although the sender does not parse: the parse check comes before the first install, so a refused run writes nothing the timer could start (issue #743)\nstdout: %s\nstderr: %s",
				vmNotifyGenerator, path, stdout, stderr)
		}
	}

	for _, tool := range []string{"sudo", "systemctl"} {
		if calls := invocations(sb.argvLogText(t), tool); len(calls) != 0 {
			t.Errorf("the script %s prints called %s %d time(s) although the sender does not parse: a refused run installs nothing and asks the user manager for nothing (issue #743)\ncalls: %v\nstdout: %s\nstderr: %s",
				vmNotifyGenerator, tool, len(calls), calls, stdout, stderr)
		}
	}
}

// cloneNotifyTree copies the Makefile, dev/lima.yaml and the notifier's two files into a fresh clone outside the
// sandbox's workspace - the maintainer's host clone layout, where a host target may run - with dev/vm-notify.sh
// replaced by generator, so one make recipe can be run against a stand-in the test writes instead of the
// worktree's.
func cloneNotifyTree(t *testing.T, sb *sandbox, generator string) string {
	t.Helper()

	root := writeClone(t, filepath.Join(sb.root, "host", "shift2eu"))

	writeFileMode(t, filepath.Join(root, notifyScriptPath), []byte(readRepoFile(t, notifyScriptPath)), 0o755)
	writeFileMode(t, filepath.Join(root, vmNotifyGenerator), []byte(generator), 0o755)

	return root
}

// TestMakeVMNotifyFailsWhenTheStreamIsNotWhole pins the recipe's own guards (issue #743, point 2): a generator
// that fails, or that prints a stream whose last line is not the call, fails make before limactl is reached; and
// a stream that reaches the VM whose output holds no done line fails make too, instead of looking like a finished
// installation.
func TestMakeVMNotifyFailsWhenTheStreamIsNotWhole(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		generator string
		// silent makes the fake limactl answer like a connection that dropped after the stream arrived: it takes
		// the whole script and prints nothing, so sh -s exits 0.
		silent bool
		// wantLimactl is whether the recipe may reach the VM at all: only for a stream it generated whole.
		wantLimactl bool
		// names is the text make's refusal must hold, when the case names one.
		names string
	}{
		{
			name:      "the generator fails",
			generator: "#!/bin/sh\necho 'vm-notify: the sender is not there' >&2\nexit 1\n",
		},
		{
			name:      "the generator prints no whole script",
			generator: "#!/bin/sh\nprintf 'set -eu\\necho installed nothing\\n'\n",
			names:     "printed no whole script",
		},
		{
			name:        "the VM prints no done line",
			generator:   "#!/bin/sh\nprintf 'set -eu\\nvm_notify() {\\n  echo installed nothing\\n}\\nvm_notify\\n'\n",
			silent:      true,
			wantLimactl: true,
			names:       vmNotifyDoneLine,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)
			clone := cloneNotifyTree(t, sb, tc.generator)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
			env["SHIFT2EU_TEST_LIMA_CAPTURE"] = filepath.Join(sb.root, "lima-stdin.log")

			if tc.silent {
				env["SHIFT2EU_TEST_LIMA_SILENT"] = "1"
			}

			stdout, stderr, err := runMakeIn(t, clone, []string{"vm-notify"}, env)
			if err == nil {
				t.Fatalf("make vm-notify exited 0 although %s\nstdout: %s\nstderr: %s", tc.name, stdout, stderr)
			}

			called := len(invocations(sb.argvLogText(t), "limactl")) > 0

			switch {
			case !tc.wantLimactl && called:
				t.Errorf("make vm-notify called limactl with %v although %s: the recipe generates the script first and sends only a whole one, so the VM is never handed a cut stream (issue #743)",
					invocations(sb.argvLogText(t), "limactl"), tc.name)
			case tc.wantLimactl && !called:
				t.Errorf("make vm-notify never handed the whole script to limactl although %s\nstdout: %s\nstderr: %s", tc.name, stdout, stderr)
			}

			if tc.names != "" && !strings.Contains(stdout+stderr, tc.names) {
				t.Errorf("make vm-notify fails without naming %q, so a maintainer cannot tell why the installation did not finish (issue #743)\nstdout: %s\nstderr: %s",
					tc.names, stdout, stderr)
			}
		})
	}
}

// TestMakeVMNotifyInstallsTheNotifierInTheVM runs the command the maintainer runs after a merge (issue #743,
// point 2): make vm-notify, in the host clone layout, with the fake limactl of sandbox_test.go. It reaches the VM
// once, installs the sender and the two units with the modes above, and ends with the done line the recipe
// requires.
func TestMakeVMNotifyInstallsTheNotifierInTheVM(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)
	sb.useFakeVMSudo(t)
	sb.useFakeSystemctl(t)

	clone := cloneNotifyTree(t, sb, readRepoFile(t, vmNotifyGenerator))

	env := sb.baseEnv()
	env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"

	stdout, stderr, err := runMakeIn(t, clone, []string{"vm-notify"}, env)
	if err != nil {
		t.Fatalf("make vm-notify exited non-zero with the repository's own generator: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	if !strings.Contains(stdout+stderr, vmNotifyDoneLine) {
		t.Errorf("make vm-notify's output holds no %q although the VM printed it: the recipe prints what the VM printed (issue #743)\nstdout: %s\nstderr: %s",
			vmNotifyDoneLine, stdout, stderr)
	}

	if calls := invocations(sb.argvLogText(t), "limactl"); len(calls) != 1 {
		t.Errorf("make vm-notify called limactl %d time(s), want 1: the installation is one stream over one session (issue #743): %v", len(calls), calls)
	}

	for _, path := range []string{
		filepath.Join(sb.root, filepath.FromSlash(vmNotifyInstalled)),
		filepath.Join(sb.root, filepath.FromSlash(vmNotifyUnitDir), notifyServiceUnit),
		filepath.Join(sb.root, filepath.FromSlash(vmNotifyUnitDir), notifyTimerUnit),
	} {
		if _, statErr := os.Stat(path); statErr != nil {
			t.Errorf("make vm-notify installed nothing at %s: the maintainer's run after a merge is what puts the sender and the two units in the VM (issue #743): %v\nstdout: %s\nstderr: %s",
				path, statErr, stdout, stderr)
		}
	}
}
