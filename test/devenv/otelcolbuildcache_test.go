// Pins the Go build cache's size as a point of its own, PRD #646 milestone 3 (M3.2): provisioning installs a
// root-owned script outside the workspace mount, the VM user's systemd manager runs it from a oneshot service every
// 300 s, and the script posts one OTLP/HTTP JSON gauge named go.build_cache.size, unit By, with one data point that
// carries no attribute, to the local Collector's receiver alone. The point then goes through the metrics pipeline of
// dev/otelcol.yaml as it is, which is the trim and the fixed host name, so the cache's share of the disk shows over
// time beside the root file system's free space (ADR 0053).
//
// The tests read dev/lima.yaml only: nothing is installed, no Collector is reached and no key file is read
// (CLAUDE.md rules 2 and 3).
package devenv_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The Go build cache's size point (PRD #646 M3.2): the installed script, the two units, the metric and the one
// endpoint the script posts to.
const (
	otelcolGoBuildCacheScriptPath  = "/usr/local/lib/shift2eu/go-build-cache-size.sh"
	otelcolGoBuildCacheServiceUnit = "go-build-cache-size.service"
	otelcolGoBuildCacheTimerUnit   = "go-build-cache-size.timer"
	otelcolGoBuildCacheMetric      = "go.build_cache.size"
	otelcolGoBuildCacheUnit        = "By"
	otelcolGoBuildCacheEndpoint    = "http://127.0.0.1:4318/v1/metrics"
	otelcolGoBuildCacheLifetime    = "300"
	otelcolGoBuildCacheSchedule    = "*:0/5"
	otelcolGoBuildCacheUnitDir     = "/etc/systemd/user/"
	otelcolGoBuildCacheUnitMode    = "0644"
)

// otelcolGoBuildCacheIdleScheduling is the service's I/O class: its five-minute du walks the whole cache and reads
// every file in it, and an idle class keeps that read from competing with the agent runs whose disk it measures
// (issue #771).
const otelcolGoBuildCacheIdleScheduling = "IOSchedulingClass=idle"

// otelcolGoBuildCacheUnsetLine is the line that drops the loader variables the VM user's manager environment could
// carry into the script: the five the notifier's user service also drops (issues #754 and #771, ADR 0051). The
// notifier drops three more of its own, its clock and zone (issue #763), which the script does not read.
const otelcolGoBuildCacheUnsetLine = "UnsetEnvironment=LD_PRELOAD LD_LIBRARY_PATH LD_AUDIT GCONV_PATH LOCPATH"

// otelcolGoBuildCacheMinuteSchedule is the other spelling of the timer's 300 s that systemd accepts, so the check
// pins the interval rather than the key: OnUnitActiveSec=300.
const otelcolGoBuildCacheMinuteSchedule = "OnUnitActiveSec=" + otelcolGoBuildCacheLifetime

// TestLimaTemplateSendsTheGoBuildCacheSize pins the size point in the template (PRD #646 M3.2): the script, the
// units, their install lines and the timer the VM user's manager enables, so the cache's size reaches Honeycomb
// every five minutes without an agent's help.
func TestLimaTemplateSendsTheGoBuildCacheSize(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	code := strings.Join(limaProvisionCodeLines(t, template), "\n")

	var user strings.Builder

	for _, script := range provisionScripts(t, template) {
		if script.mode != "user" {
			continue
		}

		user.WriteString(strings.Join(script.script, "\n"))
		user.WriteString("\n")
	}

	for _, problem := range otelcolGoBuildCacheProblems(code, user.String()) {
		t.Errorf("%s's provisioning: %s", limaTemplateRepoPath, problem)
	}
}

// otelcolGoBuildCacheProblems returns what dev/lima.yaml's provisioning is missing for the Go build cache's size
// point (PRD #646 M3.2, ADR 0053), one message per missing part, and nothing when it installs the script, writes the
// two units, installs them for the VM user and enables the timer there. code is the whole provisioning and user the
// user step's code, so the enabling is pinned where only the VM user's manager reads it.
func otelcolGoBuildCacheProblems(code, user string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	script, found := otelcolHeredocHolding(code, otelcolGoBuildCacheMetric, "curl")

	switch {
	case !found:
		add("the provisioning writes no heredoc holding both a %s metric and a curl call, so nothing measures the Go build cache and M3.2's own point is never sent (the Go build cache is what fills the VM's disk between two agent runs)",
			otelcolGoBuildCacheMetric)
	default:
		findings = append(findings, otelcolGoBuildCacheScriptFindings(script)...)
	}

	if !otelcolInstalls(code, otelcolGoBuildCacheScriptPath, "0755") {
		add("the provisioning installs no %s root-owned with mode 0755 (`install -o root -g root -m 0755 ... %s`): installed from the workspace, an agent could change what the timer runs, and a script without its execute bit fails on every tick",
			otelcolGoBuildCacheScriptPath, otelcolGoBuildCacheScriptPath)
	}

	service, found := otelcolHeredocNamed(code, otelcolGoBuildCacheServiceUnit)
	if !found {
		add("the provisioning writes no %s, so the timer has nothing to start and the size point never goes out", otelcolGoBuildCacheServiceUnit)
	} else {
		if !slices.ContainsFunc(strings.Split(service, "\n"), func(line string) bool {
			return strings.TrimSpace(line) == "Type=oneshot"
		}) {
			add("the %s unit is no Type=oneshot unit: the script measures the cache once and exits, and a simple unit would read as failed or as running forever, so the timer would never fire again",
				otelcolGoBuildCacheServiceUnit)
		}

		if !slices.ContainsFunc(strings.Split(service, "\n"), func(line string) bool {
			return strings.HasPrefix(strings.TrimSpace(line), "ExecStart=") && strings.Contains(line, otelcolGoBuildCacheScriptPath)
		}) {
			add("the %s unit's ExecStart does not run the installed %s: the VM runs the root-owned copy outside the workspace, never a script of the mount an agent writes",
				otelcolGoBuildCacheServiceUnit, otelcolGoBuildCacheScriptPath)
		}

		// The one hardening line the VM user's own manager applies without user namespaces: the script needs no
		// privilege to read the cache and post to the loopback, and a setuid binary it started would inherit the
		// unit's place in a shell an agent shares.
		if !slices.ContainsFunc(strings.Split(service, "\n"), func(line string) bool {
			return strings.TrimSpace(line) == "NoNewPrivileges=yes"
		}) {
			add("the %s unit sets no NoNewPrivileges=yes: the script measures a directory and posts to the loopback, which needs no privilege, and the line is the one hardening a user manager applies without user namespaces - without it a setuid binary the script started keeps the privilege it gained (PRD #646 M3.2, ADR 0053)",
				otelcolGoBuildCacheServiceUnit)
		}

		// The line the notifier's user service carries (issue #754, ADR 0051) and this one lacked: the timer runs the
		// installed script with the VM user's manager environment, which any process running as that user can change
		// (`systemctl --user set-environment LD_PRELOAD=...`, `import-environment`, the D-Bus tools that do the
		// same), so a preloaded library or a redirected GCONV_PATH/LOCPATH would load inside the script (issue #771).
		if !slices.ContainsFunc(strings.Split(service, "\n"), func(line string) bool {
			return strings.TrimSpace(line) == otelcolGoBuildCacheUnsetLine
		}) {
			add("the %s unit does not carry `%s`: the timer runs the installed script with the VM user's manager environment, which any process running as that user can change (`systemctl --user set-environment LD_PRELOAD=...`, `import-environment`), so a preloaded library or a redirected GCONV_PATH/LOCPATH loads inside the script - the notifier's user service drops the same five loader variables (PRD #646 M3.2, ADR 0051, issue #771)",
				otelcolGoBuildCacheServiceUnit, otelcolGoBuildCacheUnsetLine)
		}

		// The five-minute du reads every file of the cache: at the default class it competes with the agent runs
		// whose disk it measures (issue #771).
		if !slices.ContainsFunc(strings.Split(service, "\n"), func(line string) bool {
			return strings.TrimSpace(line) == otelcolGoBuildCacheIdleScheduling
		}) {
			add("the %s unit names no `%s`: its du walks the whole cache every five minutes, and an idle I/O class keeps that read from competing with the agent runs whose disk it measures (PRD #646 M3.2, issue #771)",
				otelcolGoBuildCacheServiceUnit, otelcolGoBuildCacheIdleScheduling)
		}
	}

	timer, found := otelcolHeredocNamed(code, otelcolGoBuildCacheTimerUnit)
	if !found {
		add("the provisioning writes no %s, so the size point goes out only when someone starts the service by hand and the cache's growth stays invisible between two runs",
			otelcolGoBuildCacheTimerUnit)
	} else {
		if !strings.Contains(timer, "[Timer]") {
			add("the %s unit holds no [Timer] section, so it schedules nothing", otelcolGoBuildCacheTimerUnit)
		}

		if interval, ok := otelcolGoBuildCacheTimerInterval(timer); !ok {
			add("the %s unit names no interval: want OnCalendar=%s (every 300 s) or %s, so the cache's size is one point every five minutes - the data-point budget of PRD #646's \"Metrics data points a day\" counts it at that rate and a shorter one multiplies it",
				otelcolGoBuildCacheTimerUnit, otelcolGoBuildCacheSchedule, otelcolGoBuildCacheMinuteSchedule)
		} else if interval != otelcolGoBuildCacheSchedule && interval != otelcolGoBuildCacheMinuteSchedule {
			add("the %s unit fires at %q, want OnCalendar=%s (every 300 s) or %s: the cache's size is one point every five minutes, and another interval multiplies the data points the free plan counts (PRD #646 M3.2)",
				otelcolGoBuildCacheTimerUnit, interval, otelcolGoBuildCacheSchedule, otelcolGoBuildCacheMinuteSchedule)
		}

		if !strings.Contains(timer, "WantedBy=timers.target") {
			add("the %s unit holds no WantedBy=timers.target, so enabling it starts no timer", otelcolGoBuildCacheTimerUnit)
		}
	}

	for _, unit := range []string{otelcolGoBuildCacheServiceUnit, otelcolGoBuildCacheTimerUnit} {
		if !otelcolInstalls(code, otelcolGoBuildCacheUnitDir+unit, otelcolGoBuildCacheUnitMode) {
			add("the provisioning installs no %s root-owned with mode %s, so the VM user - and so every agent it runs - could change what the timer runs",
				otelcolGoBuildCacheUnitDir+unit, otelcolGoBuildCacheUnitMode)
		}
	}

	if !slices.ContainsFunc(strings.Split(user, "\n"), func(line string) bool {
		return strings.Contains(line, "systemctl --user") &&
			strings.Contains(line, "enable") &&
			strings.Contains(line, otelcolGoBuildCacheTimerUnit)
	}) {
		add("the user step never enables %s for the VM user's systemd manager: a timer that is written but not enabled never fires, and the cache's size reaches no one",
			otelcolGoBuildCacheTimerUnit)
	}

	return findings
}

// otelcolGoBuildCacheTimerInterval returns the timer's schedule and whether it names one at all: the value of its
// first OnCalendar= or OnUnitActiveSec= line.
func otelcolGoBuildCacheTimerInterval(timer string) (string, bool) {
	for _, line := range strings.Split(timer, "\n") {
		setting, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}

		switch setting {
		case "OnCalendar":
			return strings.TrimSpace(value), true
		case "OnUnitActiveSec":
			return "OnUnitActiveSec=" + strings.TrimSpace(value), true
		}
	}

	return "", false
}

// otelcolGoBuildCacheScriptFindings checks the script that measures the cache and posts its size: the cache it
// measures, the one endpoint it posts to, the curl it posts with, the exit status a Collector that is off leaves,
// and the payload's one gauge.
func otelcolGoBuildCacheScriptFindings(script string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	// The cache the point has to measure: the Go build cache of the VM user, GOCACHE when it is set and the Go
	// toolchain's own default otherwise.
	for _, want := range []struct{ fragment, why string }{
		{fragment: "GOCACHE", why: "the GOCACHE the VM user's Go commands fill"},
		{fragment: "XDG_CACHE_HOME", why: "the default ${XDG_CACHE_HOME:-$HOME/.cache}/go-build"},
		{fragment: "go-build", why: "the default ${XDG_CACHE_HOME:-$HOME/.cache}/go-build"},
	} {
		if !strings.Contains(script, want.fragment) {
			add("the script never reads %s, which is %s: the point has to measure the cache the VM's Go commands fill, or it says nothing about the disk (PRD #646 M3.2)",
				want.fragment, want.why)
		}
	}

	if !strings.Contains(script, "du ") || (!strings.Contains(script, "-sb") && !strings.Contains(script, "--bytes")) {
		add("the script measures no size in bytes with `du -sb` (or `du --summarize --bytes`): the point is the cache's size in bytes, which is what the disk's free space loses (PRD #646 M3.2)")
	}

	// The one endpoint: the Collector's receiver on the loopback. Another URL - a second send, a fallback, a remote
	// collector - would take the point somewhere else, and no other process of the VM holds a key.
	if urls := otelcolURLs(script); !slices.Equal(urls, []string{otelcolGoBuildCacheEndpoint}) {
		add("the script holds the URLs %v, want exactly %q: the point goes to the local Collector and to no other host, so the script names no address besides the receiver's own - a remote one would need a key the VM user must not hold (PRD #646 M3.2 and decisions 2 and 5)",
			urls, otelcolGoBuildCacheEndpoint)
	}

	curl := otelcolShellCommand(script, "curl")

	if curl == "" {
		add("the script runs no curl, so it posts the size nowhere: the point reaches the local Collector over OTLP/HTTP with the tools the VM has (PRD #646 M3.2)")
	} else {
		findings = append(findings, otelcolGoBuildCacheCurlFindings(curl)...)

		if !strings.Contains(curl, "--max-time") {
			add("the script's curl call names no --max-time: a Collector that accepts the connection and never answers would leave the oneshot unit running until systemd kills it (PRD #646 M3.2)")
		}

		if !otelcolSendsPOST(curl) {
			add("the script's curl call is no POST of a body (`-X POST`, or -d, --data, --data-binary or --json): the receiver takes the payload in the request's body, and a GET carries none (PRD #646 M3.2)")
		}

		// The key file is the switch of the whole telemetry, so a Collector that is off is the normal case: the
		// send's failure may not fail the timer's unit on every tick.
		if !slices.ContainsFunc([]string{"|| true", "|| exit 0", "|| :"}, func(fragment string) bool {
			return strings.Contains(curl, fragment)
		}) {
			add("the script does not tolerate a failed send (`|| true`, `|| exit 0` or `|| :` on the curl call): a Collector that is off - the VM has no key file - is the normal case, and the timer's unit fails on every tick instead of leaving it off")
		}
	}

	for _, secret := range []string{"/etc/shift2eu", "otelcol.env", "HONEYCOMB", "x-honeycomb-team", "hcaik_"} {
		if strings.Contains(script, secret) {
			add("the script names %q: the size point needs no key, the Collector holds the only copy, and the script's environment carries no header (PRD #646 decisions 2 and 5)",
				secret)
		}
	}

	findings = append(findings, otelcolGoBuildCachePayloadFindings(script)...)

	return findings
}

// otelcolGoBuildCacheCurlFindings checks that the script's one curl call is isolated as the notifier's post() is
// (issue #743): the VM user's own files and environment may neither redirect the point nor read another bundle, so
// the call runs under env -i with an allow list, --disable, --noproxy '*' and the one protocol it needs.
func otelcolGoBuildCacheCurlFindings(curl string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	// curl reads the VM user's own ~/.curlrc and the user manager's environment unless it is isolated: a config
	// there could add a trace, a proxy or --insecure, and HTTPS_PROXY, CURL_CA_BUNDLE, SSL_CERT_FILE and their
	// kind could send the point elsewhere or read another bundle. The notifier's post() isolates its call the same
	// way, and the script is run by the VM user's manager, whose environment an agent's shell can change.
	if !strings.HasPrefix(strings.TrimSpace(curl), "env -i ") {
		add("the script's curl call does not run under `env -i` (`env -i PATH=/usr/bin:/bin LC_ALL=C curl ...`): the VM user's environment could carry a proxy or a CA variable (HTTPS_PROXY, NO_PROXY, CURL_CA_BUNDLE, SSL_CERT_FILE, ...) that sends the point to another host or reads another bundle, and the notifier's post() already isolates its own call that way (PRD #646 M3.2, issue #743)")
	}

	for _, want := range []struct{ fragment, why string }{
		{fragment: "PATH=/usr/bin:/bin", why: "the allow list's PATH, so the call finds the system's curl and no program of the VM user's"},
		{fragment: "LC_ALL=C", why: "curl's own messages in one locale, as post() sets it"},
		{fragment: "--disable", why: "curl reads no ~/.curlrc of the VM user's, which could add a trace, a proxy or --insecure"},
		{fragment: "--noproxy '*'", why: "no proxy takes the loopback send to another host, whatever the environment says"},
		{fragment: "--proto =http", why: "the point is plain HTTP on the loopback and nothing else, as post() pins =https"},
	} {
		if !strings.Contains(curl, want.fragment) {
			add("the script's curl call names no %s: %s (PRD #646 M3.2, issue #743)", want.fragment, want.why)
		}
	}

	// curl honours --disable only as its first argument: one that follows another argument reads the VM user's
	// ~/.curlrc all the same, which could add a trace, a proxy or --insecure. So the call names it right after the
	// env -i allow list, where a later edit cannot quietly leave it too late.
	if !strings.HasPrefix(strings.TrimSpace(curl), "env -i PATH=/usr/bin:/bin LC_ALL=C curl --disable") {
		add("the script's curl call does not start with `curl --disable` after its `env -i` allow list (`env -i PATH=/usr/bin:/bin LC_ALL=C curl --disable ...`): curl honours --disable only as its first argument, so a call that names it after another one still reads the VM user's ~/.curlrc, which could add a trace, a proxy or --insecure (PRD #646 M3.2, issue #743)")
	}

	return findings
}

// otelcolGoBuildCachePayloadFindings checks the payload the script posts: one gauge named go.build_cache.size in
// bytes, one data point, and no attribute anywhere - so neither the cache's path nor the VM user's home reaches
// Honeycomb with the size.
func otelcolGoBuildCachePayloadFindings(script string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	// The payload is a shell-quoted JSON document: OTTL and JSON write a quote as \" inside it, and a shell
	// interpolation is no JSON token. Both come off before the structure is read.
	payload := otelcolCompactedJSON(strings.ReplaceAll(script, `\"`, `"`))

	if got := strings.Count(payload, `"name":"`+otelcolGoBuildCacheMetric+`"`); got != 1 {
		add("the payload names the metric %s %d time(s), want once as `\"name\":\"%s\"`: the cache's size is one metric (PRD #646 M3.2)",
			otelcolGoBuildCacheMetric, got, otelcolGoBuildCacheMetric)
	}

	for _, want := range []struct{ fragment, why string }{
		{fragment: `"unit":"` + otelcolGoBuildCacheUnit + `"`, why: "the unit By, so the size reads in bytes like the file systems' points"},
		{fragment: `"gauge":{"dataPoints":[{`, why: "a gauge with one data point, which is what a size read at a moment is"},
	} {
		if !strings.Contains(payload, want.fragment) {
			add("the payload holds no %s: %s (PRD #646 M3.2)", want.fragment, want.why)
		}
	}

	if got := strings.Count(payload, `"dataPoints":[`); got != 1 {
		add("the payload holds %d data-point lists, want one metric's: the cache's size is one point (PRD #646 M3.2)", got)
	}

	point, ok := otelcolGoBuildCacheDataPoint(payload)
	if !ok {
		add("the payload's data point is no single JSON object (`\"dataPoints\":[{...}]`), so the receiver cannot read the size (PRD #646 M3.2)")
	} else {
		if got := strings.Count(otelcolWithoutShellInterpolation(point), "{"); got != 1 {
			add("the payload's data point holds %d JSON objects, want the point alone: the size is a number and no attribute is set on it (PRD #646 M3.2 and its Privacy table)", got)
		}

		for _, leaked := range []string{"path", "dir", "HOME", "XDG_CACHE_HOME", "GOCACHE", "mountpoint", "device"} {
			if strings.Contains(point, leaked) {
				add("the payload's data point holds %q, so the cache's directory, the VM user's home or the workspace's path reaches Honeycomb with the size: the point carries the number alone, and the Collector sets the resource's host name (PRD #646 M3.2 and its Privacy table)",
					leaked)
			}
		}
	}

	if strings.Contains(payload, `"attributes"`) {
		add("the payload sets attributes: the size's point carries no attribute at all, so no key or value of the VM's filesystem is part of it, and the Collector's resource processor is what names the host (PRD #646 M3.2 and its Privacy table)")
	}

	return findings
}

// otelcolGoBuildCacheDataPoint returns the one data point of a compacted payload: the text of the first JSON object
// after its data-point list, and whether it found a list at all.
func otelcolGoBuildCacheDataPoint(payload string) (string, bool) {
	at := strings.Index(payload, `"dataPoints":[{`)
	if at < 0 {
		return "", false
	}

	point := payload[at+len(`"dataPoints":[{`):]

	end := strings.Index(point, "}]")
	if end < 0 {
		return "", false
	}

	return "{" + point[:end], true
}

// otelcolURLs returns every URL a shell text holds, in order: a scheme, `://` and everything up to a quote, a space
// or a line's end.
func otelcolURLs(text string) []string {
	var urls []string

	rest := text

	for {
		at := strings.Index(rest, "://")
		if at < 0 {
			return urls
		}

		start := at

		for start > 0 && otelcolSchemeByte(rest[start-1]) {
			start--
		}

		end := at + len("://")

		for end < len(rest) && !strings.ContainsRune("\"' \t\n\\", rune(rest[end])) {
			end++
		}

		urls = append(urls, rest[start:end])

		rest = rest[end:]
	}
}

// otelcolSchemeByte reports whether one byte of a URL's scheme or host belongs to it: a letter, a digit or one of the
// separators a scheme and a host use.
func otelcolSchemeByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '+', c == '-', c == '.', c == '_':
		return true
	}

	return false
}

// otelcolShellCommand returns the first line of a shell text that runs the command, with the line continuations
// joined so one call reads as one line, and "" when it runs none.
func otelcolShellCommand(script, command string) string {
	joined := strings.ReplaceAll(script, "\\\n", " ")

	for _, line := range strings.Split(joined, "\n") {
		if slices.Contains(strings.Fields(line), command) {
			return line
		}
	}

	return ""
}

// otelcolSendsPOST reports whether one curl call posts a body: the request's method is POST, or one of curl's data
// flags makes it a POST.
func otelcolSendsPOST(curl string) bool {
	for _, fragment := range []string{"-X POST", "-XPOST", "--request POST", "--request=POST"} {
		if strings.Contains(curl, fragment) {
			return true
		}
	}

	for _, fragment := range []string{"--data-binary", "--data-raw", "--data", "--json", " -d "} {
		if strings.Contains(curl, fragment) {
			return true
		}
	}

	return false
}

// otelcolCompactedJSON returns a shell-quoted JSON document with its spaces, tabs and line breaks gone, so a key and
// its value read the same however the script formats them.
func otelcolCompactedJSON(text string) string {
	return strings.NewReplacer(" ", "", "\t", "", "\n", "").Replace(text)
}

// otelcolWithoutShellInterpolation returns a text without its shell interpolations, `${...}` and `$(...)`, which a
// JSON reader takes for braces: the payload's size is one of them.
func otelcolWithoutShellInterpolation(text string) string {
	var stripped strings.Builder

	for i := 0; i < len(text); i++ {
		if text[i] != '$' || i+1 >= len(text) || (text[i+1] != '{' && text[i+1] != '(') {
			stripped.WriteByte(text[i])

			continue
		}

		closer := byte('}')
		if text[i+1] == '(' {
			closer = ')'
		}

		end := strings.IndexByte(text[i+2:], closer)
		if end < 0 {
			stripped.WriteByte(text[i])

			continue
		}

		i += 2 + end
	}

	return stripped.String()
}

// otelcolHeredoc is one heredoc of a provisioning text: the code line that starts it and its body.
type otelcolHeredoc struct {
	start string
	body  string
}

// otelcolHeredocs returns every heredoc of a provisioning text - the code lines of dev/lima.yaml or a fixture block -
// with the line that starts it, so a test finds a body by the file its line writes or by what the body holds.
func otelcolHeredocs(code string) []otelcolHeredoc {
	var heredocs []otelcolHeredoc

	lines := strings.Split(code, "\n")

	for i, line := range lines {
		at := strings.Index(line, "<<")
		if at < 0 {
			continue
		}

		marker := strings.Trim(strings.TrimSpace(line[at+len("<<"):]), "'")
		if marker == "" || strings.ContainsAny(marker, " \t<>") {
			continue
		}

		var body []string

		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == marker {
				heredocs = append(heredocs, otelcolHeredoc{start: line, body: strings.Join(body, "\n") + "\n"})

				break
			}

			body = append(body, next)
		}
	}

	return heredocs
}

// otelcolHeredocHolding returns the body of the first heredoc that holds every fragment.
func otelcolHeredocHolding(code string, fragments ...string) (string, bool) {
	for _, heredoc := range otelcolHeredocs(code) {
		holds := true

		for _, fragment := range fragments {
			if !strings.Contains(heredoc.body, fragment) {
				holds = false

				break
			}
		}

		if holds {
			return heredoc.body, true
		}
	}

	return "", false
}

// otelcolHeredocNamed returns the body of the heredoc whose starting line names name, which is how the template's
// `cat >"${tmp}/<unit>" <<'MARKER'` line says which file it writes.
func otelcolHeredocNamed(code, name string) (string, bool) {
	for _, heredoc := range otelcolHeredocs(code) {
		if strings.Contains(heredoc.start, name) {
			return heredoc.body, true
		}
	}

	return "", false
}

// otelcolInstalls reports whether one line of a provisioning text installs path as root's with that mode: `install
// -o root -g root -m <mode> <source> <path>`.
func otelcolInstalls(code, path, mode string) bool {
	for _, line := range strings.Split(code, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))

		if !slices.Contains(fields, "install") || !strings.Contains(line, path) {
			continue
		}

		if otelcolFlagValue(fields, "-o", "root") && otelcolFlagValue(fields, "-g", "root") && otelcolFlagValue(fields, "-m", mode) {
			return true
		}
	}

	return false
}

// otelcolFlagValue reports whether a command's fields carry the flag with that value, `-m 0755` as well as `-m=0755`.
func otelcolFlagValue(fields []string, flag, value string) bool {
	if slices.Contains(fields, flag+"="+value) || slices.Contains(fields, flag+value) {
		return true
	}

	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == flag && fields[i+1] == value {
			return true
		}
	}

	return false
}

// otelcolGoBuildCacheBlock returns the provisioning block of dev/lima.yaml that installs and enables the Go build
// cache's size point, as the template writes it: the system step's block, comments and all, from the line that
// writes the script's heredoc through the block's last install line, and after it the user step's one line that
// enables the timer. The bite rows break that text one part at a time.
//
// The block is derived from the template and never copied into a constant of its own: a copy pins a script no VM
// runs as soon as the template's own script moves on, and every row below would then pass on text nobody installs
// (issue #771). The derivation stops the test when either end is gone - a restructured or moved block - so the rows
// never quietly break a shorter block than the one the VM runs.
func otelcolGoBuildCacheBlock(t *testing.T) string {
	t.Helper()

	const (
		opens  = `cat >"${tmp}/go-build-cache-size.sh" <<'GOBUILDCACHESIZESH'`
		closes = `mv -f /etc/systemd/user/go-build-cache-size.timer.new /etc/systemd/user/go-build-cache-size.timer`
		enable = "systemctl --user enable --now " + otelcolGoBuildCacheTimerUnit
	)

	var (
		block    []string
		enabling []string
	)

	for _, provision := range provisionScripts(t, readRepoFile(t, limaTemplateRepoPath)) {
		lines := provision.script

		if block == nil {
			for start, line := range lines {
				if strings.TrimSpace(line) != opens {
					continue
				}

				// The block ends at the first closing line after its opening (issue #777's comment, point 7): a later
				// line of the same text belongs to no block these rows break.
				for end := start; end < len(lines); end++ {
					if strings.TrimSpace(lines[end]) == closes {
						block = lines[start : end+1]

						break
					}
				}

				break
			}
		}

		for _, line := range lines {
			if strings.Contains(line, enable) {
				enabling = append(enabling, strings.TrimSpace(line))
			}
		}
	}

	if len(block) == 0 {
		t.Fatalf("%s writes no block from `%s` through `%s`, so the Go build cache's size point is no longer the block these rows break (PRD #646 M3.2, issue #771)",
			limaTemplateRepoPath, opens, closes)
	}

	if len(enabling) != 1 {
		t.Fatalf("%s holds `%s` on %d line(s), want exactly one: these rows break the template's own line, and a second copy would be the copy that leaves the rows passing while the VM runs the other (PRD #646 M3.2, issue #771)",
			limaTemplateRepoPath, enable, len(enabling))
	}

	return strings.Join(block, "\n") + "\n" + enabling[0] + "\n"
}

// TestOtelcolGoBuildCacheProblemsBites pins that the size point's rule bites: every part M3.2 asks for - the script
// and the cache it measures, the one endpoint, the timeout and the tolerated failure, the payload's name, unit and
// single point without an attribute, the oneshot service, the timer and its 300 s, the installs and the enabling -
// is one row that breaks it, and the block as the template should write it passes.
func TestOtelcolGoBuildCacheProblemsBites(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		from string // the fragment of the block the row replaces, empty for the block as it is
		to   string // what the row writes instead
		want string // the part of the finding the row has to produce, and "" when it has to pass
	}{
		{
			name: "the block as dev/lima.yaml should write it",
		},
		{
			name: "another URL",
			from: otelcolGoBuildCacheEndpoint,
			to:   "http://192.0.2.10:4318/v1/metrics",
			want: "want exactly",
		},
		{
			name: "a second URL beside the receiver",
			from: otelcolGoBuildCacheEndpoint,
			to:   otelcolGoBuildCacheEndpoint + ` || curl -fsS --max-time 10 -X POST https://api.example.com/v1/metrics`,
			want: "want exactly",
		},
		{
			name: "a path attribute in the payload",
			from: `"asInt":"${size}"`,
			to:   `"asInt":"${size}","attributes":[{"key":"path","value":{"stringValue":"${cache}"}}]`,
			want: `holds "path"`,
		},
		{
			name: "a directory attribute in the payload",
			from: `"asInt":"${size}"`,
			to:   `"asInt":"${size}","attributes":[{"key":"dir","value":{"stringValue":"/home/someone/.cache/go-build"}}]`,
			want: `holds "dir"`,
		},
		{
			name: "a sum instead of a gauge",
			from: `"gauge":{"dataPoints":[`,
			to:   `"sum":{"dataPoints":[`,
			want: "gauge",
		},
		{
			name: "a unit that is not bytes",
			from: `"unit":"By"`,
			to:   `"unit":"1"`,
			want: "unit",
		},
		{
			name: "the cache's size measured in blocks",
			from: "du -sb --",
			to:   "du -s --",
			want: "measures no size in bytes",
		},
		{
			name: "the script reads the Collector's key file",
			from: `size="$(du -sb`,
			to:   ". /etc/shift2eu/otelcol.env\nsize=\"$(du -sb",
			want: "/etc/shift2eu",
		},
		{
			name: "no timeout on the send",
			from: "--max-time 10",
			to:   "",
			want: "--max-time",
		},
		{
			// The du call keeps its own `|| true`: this row takes the one off the send.
			name: "the send's failure fails the unit",
			from: otelcolGoBuildCacheEndpoint + " 2>/dev/null || true",
			to:   otelcolGoBuildCacheEndpoint + " 2>/dev/null",
			want: "tolerate a failed send",
		},
		{
			name: "a missing timer",
			from: `cat >"${tmp}/go-build-cache-size.timer" <<'GOBUILDCACHESIZETIMER'`,
			to:   `true <<'GOBUILDCACHESIZETIMER'`,
			want: "writes no go-build-cache-size.timer",
		},
		{
			name: "another interval",
			from: "OnCalendar=*:0/5",
			to:   "OnCalendar=*:0/1",
			want: "fires at",
		},
		{
			name: "no interval at all",
			from: "OnCalendar=*:0/5",
			to:   "",
			want: "names no interval",
		},
		{
			name: "the timer's own spelling of the 300 seconds is accepted",
			from: "OnCalendar=*:0/5",
			to:   "OnUnitActiveSec=300",
		},
		{
			name: "a simple service instead of a oneshot",
			from: "Type=oneshot",
			to:   "Type=simple",
			want: "Type=oneshot",
		},
		{
			// The one hardening a user manager applies without user namespaces.
			name: "the service keeps the privilege of a setuid binary",
			from: "NoNewPrivileges=yes\n",
			to:   "",
			want: "NoNewPrivileges=yes",
		},
		{
			// The line the notifier's user service carries (issue #754, ADR 0051).
			name: "the service inherits the VM user manager's loader variables",
			from: otelcolGoBuildCacheUnsetLine + "\n",
			to:   "",
			want: "does not carry",
		},
		{
			name: "one loader variable left in",
			from: otelcolGoBuildCacheUnsetLine,
			to:   "UnsetEnvironment=LD_PRELOAD LD_LIBRARY_PATH LD_AUDIT GCONV_PATH",
			want: "does not carry",
		},
		{
			name: "the five-minute du at the default I/O class",
			from: otelcolGoBuildCacheIdleScheduling + "\n",
			to:   "",
			want: otelcolGoBuildCacheIdleScheduling,
		},
		{
			name: "another I/O class than idle",
			from: otelcolGoBuildCacheIdleScheduling,
			to:   "IOSchedulingClass=best-effort",
			want: otelcolGoBuildCacheIdleScheduling,
		},
		{
			// curl honours --disable only as its first argument (issue #743).
			name: "curl reads the VM user's own curlrc after all",
			from: "curl --disable ",
			to:   "curl -fsS --disable ",
			want: "does not start with `curl --disable`",
		},
		{
			// The notifier's post() isolates its call the same way (issue #743).
			name: "the curl runs in the VM user's environment",
			from: "env -i PATH=/usr/bin:/bin LC_ALL=C curl",
			to:   "PATH=/usr/bin:/bin LC_ALL=C curl",
			want: "does not run under `env -i`",
		},
		{
			name: "the allow list holds no PATH",
			from: "env -i PATH=/usr/bin:/bin LC_ALL=C curl",
			to:   "env -i LC_ALL=C curl",
			want: "names no PATH=/usr/bin:/bin",
		},
		{
			name: "no locale for curl",
			from: " LC_ALL=C",
			to:   "",
			want: "names no LC_ALL=C",
		},
		{
			name: "curl reads the VM user's own curlrc",
			from: "--disable ",
			to:   "",
			want: "names no --disable",
		},
		{
			name: "a proxy may take the loopback send elsewhere",
			from: "--noproxy '*'",
			to:   "",
			want: "names no --noproxy '*'",
		},
		{
			name: "another protocol than plain HTTP",
			from: "--proto =http",
			to:   "",
			want: "names no --proto =http",
		},
		{
			name: "the script installed from the workspace",
			from: `install -o root -g root -m 0755 "${tmp}/go-build-cache-size.sh" /usr/local/lib/shift2eu/go-build-cache-size.sh.new`,
			to:   `install -m 0755 "${tmp}/go-build-cache-size.sh" /usr/local/lib/shift2eu/go-build-cache-size.sh.new`,
			want: "root-owned with mode 0755",
		},
		{
			name: "the timer enabled by no user step",
			from: "systemctl --user enable --now go-build-cache-size.timer",
			to:   "true",
			want: "never enables",
		},
	}

	// The template's own block, so no row below pins a script the VM does not install.
	template := otelcolGoBuildCacheBlock(t)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The payload is a shell double-quoted string, so its JSON quotes carry the shell's backslash: the rows
			// break the text the check reads, which unescapes that backslash before it reads the JSON.
			block := strings.ReplaceAll(template, `\"`, `"`)

			if tc.from != "" {
				if !strings.Contains(block, tc.from) {
					t.Fatalf("the block the bite rows break holds no %q, so this row breaks nothing and pins nothing (PRD #646 M3.2)", tc.from)
				}

				block = strings.Replace(block, tc.from, tc.to, 1)
			}

			findings := otelcolGoBuildCacheProblems(block, block)

			switch {
			case tc.want == "" && len(findings) > 0:
				t.Errorf("otelcolGoBuildCacheProblems reports %v for the block that installs and enables the size point as M3.2 asks, so the rule refuses a correct provisioning (PRD #646 M3.2, ADR 0053)", findings)
			case tc.want != "" && !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, tc.want) }):
				t.Errorf("otelcolGoBuildCacheProblems holds no finding with %q for %s, so the rule that part exists for does not bite (PRD #646 M3.2, ADR 0053): %v",
					tc.want, tc.name, findings)
			}
		})
	}
}
