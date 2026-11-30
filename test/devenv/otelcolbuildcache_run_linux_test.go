//go:build linux

// Pins what the Go build cache's size script of dev/lima.yaml DOES, by running it, rather than only what its text
// says (PRD #646 M3.2, ADR 0053): the one gauge it posts, named go.build_cache.size and measured in bytes, the one
// data point it carries - its size and its time, and no attribute anywhere - and the cache it measures, so the
// cache's share of the VM's disk reaches the local Collector as a number that says nothing of the directory it
// came from.
//
// otelcolbuildcache_test.go pins the script's text in the template. This file runs the template's own heredoc body
// against a fake home, so a payload that does not parse, a size that is not the cache's, or a value that names the
// cache's directory fails here instead of in the Collector's log. The script's curl call is isolated with `env -i`
// and a fixed PATH, so the copy the test runs patches that PATH to reach the fake curl; the comment of
// goBuildCacheSizeScript says so. Nothing reaches 127.0.0.1:4318, no Collector is installed and no key file is read
// (CLAUDE.md rules 2 and 3). Linux only: the cases run bash and the script's own du, cut and date, and du -sb and
// date +%s%N are GNU's, which a Mac's BSD tools do not provide - `make test` runs them in the VM. Lint type-checks
// the files of the Linux host it runs in, and no release target compiles this one: the windows and darwin packages
// hold nothing that runs a shell script.
package devenv_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// goBuildCacheFakeCurl stands in for curl: it records every call's argv - one argument per line, and a line holding
// --call-end after each call - in the record directory it was written with, and exits with the status of that
// directory's answer-status file. It reads nothing from its environment, since the script hands it a cleared one
// (env -i), so the directory's path is part of its text.
const goBuildCacheFakeCurl = `#!/bin/sh
printf '%s\n' "$@" >> '<dir>/calls'
printf '%s\n' --call-end >> '<dir>/calls'
status=0
if [ -f '<dir>/answer-status' ]; then
  read -r status < '<dir>/answer-status'
fi
exit "$status"
`

// goBuildCacheCallEnd is the line the fake curl writes after each call's arguments, so a call with no argument is
// still one call and the calls stay apart.
const goBuildCacheCallEnd = "--call-end"

// goBuildCacheCase is one run of the script: the cache it starts from and what the run must post.
type goBuildCacheCase struct {
	name string
	// noCache says the case writes no cache directory at all: a VM whose agents have not run Go yet.
	noCache bool
	// gocache says the case sets GOCACHE to a second cache directory, which is then the one measured.
	gocache bool
	// curlStatus is the status the fake curl exits with: 7 is curl's refused connection, which a Collector that
	// is off - the VM has no key file - gives.
	curlStatus int
	// wantCall says the case expects exactly one call of curl.
	wantCall bool
}

// goBuildCacheCases are the runs the script must handle: the cache of the VM user, no cache yet, a Collector that
// is off, and a cache GOCACHE names elsewhere.
var goBuildCacheCases = []goBuildCacheCase{
	{name: "the-cache-of-the-vm-user", wantCall: true},
	{name: "no-cache-yet", noCache: true},
	{name: "a-collector-that-is-off", curlStatus: 7, wantCall: true},
	{name: "gocache-names-another-cache", gocache: true, wantCall: true},
}

// TestGoBuildCacheSizeScript runs the size script dev/lima.yaml installs and pins what it posts: one call to the
// Collector's receiver, a gauge named go.build_cache.size in bytes with one data point that holds the cache's du
// -sb total, its time and no attribute, and never the cache's own path. The runs exit 0 whatever the send's answer
// is, and a cache that is not there posts nothing at all.
func TestGoBuildCacheSizeScript(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"bash", "du", "cut", "date"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed: the script under test runs it", tool)
		}
	}

	script := goBuildCacheSizeScript(t)

	for _, tc := range goBuildCacheCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runGoBuildCacheCase(t, script, tc)
		})
	}
}

// goBuildCacheSizeScript returns the body of the heredoc that measures the cache and posts its size, as the
// template writes it. The copy the cases run is patched to find their fake curl: the script hands curl
// `env -i PATH=/usr/bin:/bin LC_ALL=C`, so a fake in a temporary directory is unreachable as it stands, and the case
// replaces that one allow list in its own copy - a change of the copy alone, never of what the template installs.
func goBuildCacheSizeScript(t *testing.T) string {
	t.Helper()

	code := strings.Join(limaProvisionCodeLines(t, readRepoFile(t, limaTemplateRepoPath)), "\n")

	script, found := otelcolHeredocHolding(code, otelcolGoBuildCacheMetric, "curl")
	if !found {
		t.Fatalf("%s writes no heredoc that measures the Go build cache (%s) and posts it with curl, so there is no script to run (PRD #646 M3.2)",
			limaTemplateRepoPath, otelcolGoBuildCacheMetric)
	}

	return script
}

// goBuildCacheHarness is one run's tree: the home the script measures under, the fake curl's record directory, the
// bin directory its copy reads curl from, and the script itself.
type goBuildCacheHarness struct {
	home      string // HOME of the run
	fakeBin   string // first on the script's PATH: the fake curl
	recordDir string // where the fake curl records its calls and reads its answer
	cache     string // the cache HOME holds, unless the case has none
	other     string // the cache GOCACHE names, when the case sets it
	script    string // the copy of the script the case runs
	env       map[string]string
}

// runGoBuildCacheCase builds a tree for tc, runs the script in it and pins what the run did.
func runGoBuildCacheCase(t *testing.T, script string, tc goBuildCacheCase) {
	t.Helper()

	harness := newGoBuildCacheHarness(t, script, tc)

	stdout, stderr, err := harness.run(t)
	if err != nil {
		t.Errorf("%s: the script exited %v, want exit 0: a Collector that is off and a cache that is not there are the normal cases, and the timer's unit must not fail on every tick\nstdout: %s\nstderr: %s",
			tc.name, err, stdout, stderr)
	}

	calls := harness.curlCalls(t)

	if !tc.wantCall {
		if len(calls) != 0 {
			t.Errorf("%s: the script called curl %d time(s), want none: there is no cache to measure, so no point is sent (PRD #646 M3.2)\ncalls: %v",
				tc.name, len(calls), calls)
		}

		return
	}

	if len(calls) != 1 {
		t.Fatalf("%s: the script called curl %d time(s), want exactly one: the cache's size is one point to the local Collector's receiver (PRD #646 M3.2)\ncalls: %v",
			tc.name, len(calls), calls)
	}

	assertGoBuildCacheSend(t, tc.name, calls[0], harness.measuredCache(t, tc))
}

// newGoBuildCacheHarness builds one run's tree: a home whose cache holds files of known sizes, the fake curl with
// its record directory, and the copy of the script that finds it.
func newGoBuildCacheHarness(t *testing.T, script string, tc goBuildCacheCase) *goBuildCacheHarness {
	t.Helper()

	base := t.TempDir()

	harness := &goBuildCacheHarness{
		home:      filepath.Join(base, "home"),
		fakeBin:   filepath.Join(base, "bin"),
		recordDir: filepath.Join(base, "curl"),
		cache:     filepath.Join(base, "home", ".cache", "go-build"),
		other:     filepath.Join(base, "other-gocache"),
		script:    filepath.Join(base, "go-build-cache-size.sh"),
	}

	if !tc.noCache {
		writeGoBuildCache(t, harness.cache, 5120, 7, 333)
	}

	if tc.gocache {
		writeGoBuildCache(t, harness.other, 11, 4096)
	}

	// The home is the run's working directory even when the case writes no cache into it, and the fake curl's
	// record directory holds its calls whatever its answer is.
	for _, dir := range []string{harness.home, harness.recordDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	writeFileMode(t, filepath.Join(harness.fakeBin, "curl"),
		[]byte(strings.ReplaceAll(goBuildCacheFakeCurl, "<dir>", harness.recordDir)), 0o700)

	if tc.curlStatus != 0 {
		writeFileMode(t, filepath.Join(harness.recordDir, "answer-status"),
			[]byte(strconv.Itoa(tc.curlStatus)), 0o600)
	}

	// The script's own curl runs under `env -i PATH=/usr/bin:/bin LC_ALL=C`, which the fake cannot be reached
	// through: its copy alone names the fake's directory first on that PATH. The fragment has to be the curl's own,
	// and the only one: a second copy - or an earlier one a later edit adds - would be the copy patched, the curl's
	// own allow list would stay whole, and the real curl would post to 127.0.0.1:4318 from a default run.
	const allowList = "env -i PATH=/usr/bin:/bin "

	if got := strings.Count(script, allowList); got != 1 {
		t.Fatalf("the script holds `env -i PATH=/usr/bin:/bin ` %d time(s), want exactly once: the cases patch that one fragment to reach a fake curl, and patching another copy would leave the curl's own allow list whole and let the real curl post to 127.0.0.1:4318 from a default run (PRD #646 M3.2, issue #743)",
			got)
	}

	patched := strings.Replace(script, allowList, "env -i PATH="+harness.fakeBin+":/usr/bin:/bin ", 1)
	if strings.Contains(patched, allowList) {
		t.Fatalf("the patched script still holds `env -i PATH=/usr/bin:/bin `, so its curl would reach the real binary and post to 127.0.0.1:4318 from a default run (PRD #646 M3.2, issue #743)")
	}

	writeFileMode(t, harness.script, []byte(patched), 0o700)

	harness.env = map[string]string{
		"HOME": harness.home,
		"PATH": harness.fakeBin + ":/usr/bin:/bin",
	}

	if tc.gocache {
		harness.env["GOCACHE"] = harness.other
	}

	return harness
}

// writeGoBuildCache writes a cache directory with one file per size in bytes, as Go's own cache holds them: a
// directory's own du figure is the file system's, which the cases compare against du's own total rather than a sum.
func writeGoBuildCache(t *testing.T, dir string, sizes ...int) {
	t.Helper()

	for i, size := range sizes {
		writeFileMode(t, filepath.Join(dir, "00", "file-"+strconv.Itoa(i)+"-a"),
			[]byte(strings.Repeat("x", size)), 0o600)
	}
}

// run runs the case's copy of the script under the case's environment, with nothing else in it: the script reads
// HOME and GOCACHE and finds curl, du, cut, date and env on its PATH.
func (h *goBuildCacheHarness) run(t *testing.T) (stdout, stderr string, err error) {
	t.Helper()

	cmd := exec.Command("bash", h.script)
	cmd.Dir = h.home
	cmd.Env = envList(h.env)

	var out, errOut strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errOut

	err = cmd.Run()

	return out.String(), errOut.String(), err
}

// measuredCache returns the directory the case's point must measure: GOCACHE's cache when the case sets it and the
// VM user's default otherwise.
func (h *goBuildCacheHarness) measuredCache(t *testing.T, tc goBuildCacheCase) string {
	t.Helper()

	if tc.gocache {
		return h.other
	}

	return h.cache
}

// curlCalls returns the calls the fake curl recorded, in call order: one argument list per call.
func (h *goBuildCacheHarness) curlCalls(t *testing.T) [][]string {
	t.Helper()

	body, err := os.ReadFile(filepath.Join(h.recordDir, "calls"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		t.Fatalf("read the fake curl's record: %v", err)
	}

	var (
		calls [][]string
		call  []string
	)

	for _, line := range strings.Split(string(body), "\n") {
		if line == "" {
			continue
		}

		if line == goBuildCacheCallEnd {
			calls = append(calls, call)
			call = nil

			continue
		}

		call = append(call, line)
	}

	if len(call) > 0 {
		t.Fatalf("the fake curl's record ends inside a call, without its %q line: %q", goBuildCacheCallEnd, string(body))
	}

	return calls
}

// assertGoBuildCacheSend pins the one call the script makes: its URL, the payload's structure and the size it
// carries, so the point is the cache's own and says nothing of where it is (PRD #646 M3.2 and its Privacy table).
func assertGoBuildCacheSend(t *testing.T, name string, call []string, cache string) {
	t.Helper()

	urls := 0

	for _, arg := range call {
		if strings.Contains(arg, "://") {
			urls++

			if arg != otelcolGoBuildCacheEndpoint {
				t.Errorf("%s: the script's curl call names %q, want %q: the point goes to the local Collector's receiver and to no other host (PRD #646 M3.2)",
					name, arg, otelcolGoBuildCacheEndpoint)
			}
		}
	}

	if urls != 1 {
		t.Errorf("%s: the script's curl call names %d URL(s), want the receiver's one: %q (PRD #646 M3.2)", name, urls, call)
	}

	body := goBuildCacheRequestBody(t, name, call)

	if strings.Contains(body, `"attributes"`) {
		t.Errorf("%s: the payload sets attributes: the size's point carries no attribute at all, so no key or value of the VM's filesystem is part of it, and the Collector's resource processor is what names the host (PRD #646 M3.2 and its Privacy table)\nbody: %s",
			name, body)
	}

	var payload goBuildCachePayload
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("%s: the payload does not parse as OTLP/HTTP JSON, so the receiver drops it: %v\nbody: %s", name, err, body)
	}

	metric := goBuildCacheMetricOf(t, name, payload)
	if metric.Name != otelcolGoBuildCacheMetric {
		t.Errorf("%s: the payload's metric is named %q, want %q: the cache's size is one metric of its own (PRD #646 M3.2)",
			name, metric.Name, otelcolGoBuildCacheMetric)
	}

	if metric.Unit != otelcolGoBuildCacheUnit {
		t.Errorf("%s: the payload's metric is in %q, want %q: the size reads in bytes, like the file systems' points (PRD #646 M3.2)",
			name, metric.Unit, otelcolGoBuildCacheUnit)
	}

	if metric.Gauge == nil || len(metric.Gauge.DataPoints) != 1 {
		t.Fatalf("%s: the payload holds no gauge with exactly one data point, so the cache's size is not one number (PRD #646 M3.2)\nbody: %s", name, body)
	}

	point := metric.Gauge.DataPoints[0]

	if len(point.Attributes) != 0 {
		t.Errorf("%s: the payload's data point carries %d attribute(s), want none (PRD #646 M3.2 and its Privacy table)", name, len(point.Attributes))
	}

	if !isDecimal(point.TimeUnixNano) {
		t.Errorf("%s: the data point's timeUnixNano is %q, want a decimal number of nanoseconds: the Collector's own time is what the point is read at (PRD #646 M3.2)",
			name, point.TimeUnixNano)
	}

	if !isDecimal(point.AsInt) {
		t.Fatalf("%s: the data point's asInt is %q, want a decimal number of bytes: a receiver reads an integer value as a decimal string (PRD #646 M3.2)", name, point.AsInt)
	}

	if want := duBytes(t, cache); point.AsInt != want {
		t.Errorf("%s: the data point says the cache is %s bytes, want %s, du -sb's own total of %s: the point has to measure the cache the VM's Go commands fill, as the disk's free space loses it (PRD #646 M3.2)",
			name, point.AsInt, want, cache)
	}

	if strings.Contains(body, filepath.Dir(filepath.Dir(cache))) {
		t.Errorf("%s: the payload names the cache's own directory: the point carries the number and its time alone, never the path, which holds the VM user's name (PRD #646 M3.2 and its Privacy table)\nbody: %s",
			name, body)
	}
}

// goBuildCacheRequestBody returns the body the call posts: the argument after --data-binary or --data.
func goBuildCacheRequestBody(t *testing.T, name string, call []string) string {
	t.Helper()

	for i, arg := range call {
		if arg != "--data-binary" && arg != "--data" && arg != "--data-raw" {
			continue
		}

		if i+1 >= len(call) {
			t.Fatalf("%s: the curl call's %s holds no body: %q", name, arg, call)
		}

		return call[i+1]
	}

	t.Fatalf("%s: the curl call posts no body (no --data-binary or --data), so the receiver has nothing to read: %q (PRD #646 M3.2)", name, call)

	return ""
}

// goBuildCachePayload is the OTLP/HTTP JSON document the script posts, as far as the cases read it: one resource,
// one scope and one metric.
type goBuildCachePayload struct {
	ResourceMetrics []goBuildCacheResourceMetrics `json:"resourceMetrics"`
}

// goBuildCacheResourceMetrics is one resource of the payload: its scopes and, in no case here, attributes.
type goBuildCacheResourceMetrics struct {
	ScopeMetrics []goBuildCacheScopeMetrics `json:"scopeMetrics"`
}

// goBuildCacheScopeMetrics is one scope of the payload: its metrics.
type goBuildCacheScopeMetrics struct {
	Metrics []goBuildCacheMetric `json:"metrics"`
}

// goBuildCacheMetric is the one metric of the payload.
type goBuildCacheMetric struct {
	Name  string             `json:"name"`
	Unit  string             `json:"unit"`
	Gauge *goBuildCacheGauge `json:"gauge"`
}

// goBuildCacheGauge is the gauge of the metric: exactly one data point.
type goBuildCacheGauge struct {
	DataPoints []goBuildCacheDataPoint `json:"dataPoints"`
}

// goBuildCacheDataPoint is the one data point: the size, its time, and no attribute.
type goBuildCacheDataPoint struct {
	TimeUnixNano string            `json:"timeUnixNano"`
	AsInt        string            `json:"asInt"`
	Attributes   []json.RawMessage `json:"attributes"`
}

// goBuildCacheMetricOf returns the payload's one metric, failing the case when the document holds another number of
// resources, scopes or metrics: one point of one metric is what the script posts.
func goBuildCacheMetricOf(t *testing.T, name string, payload goBuildCachePayload) goBuildCacheMetric {
	t.Helper()

	if len(payload.ResourceMetrics) != 1 {
		t.Fatalf("%s: the payload holds %d resource(s), want one: the Collector is what names the host (PRD #646 M3.2)",
			name, len(payload.ResourceMetrics))
	}

	scopes := payload.ResourceMetrics[0].ScopeMetrics
	if len(scopes) != 1 {
		t.Fatalf("%s: the payload holds %d scope(s), want one (PRD #646 M3.2)", name, len(scopes))
	}

	if len(scopes[0].Metrics) != 1 {
		t.Fatalf("%s: the payload holds %d metric(s), want one: the cache's size is one point (PRD #646 M3.2)", name, len(scopes[0].Metrics))
	}

	return scopes[0].Metrics[0]
}

// duBytes returns du -sb's own total for dir, in bytes: the file system's figure for the directory itself is part
// of it, so the cases compare the point with du rather than with the sum of the files they wrote.
func duBytes(t *testing.T, dir string) string {
	t.Helper()

	out, err := exec.Command("du", "-sb", "--", dir).Output()
	if err != nil {
		t.Fatalf("du -sb %s: %v", dir, err)
	}

	size, _, _ := strings.Cut(string(out), "\t")
	if !isDecimal(size) {
		t.Fatalf("du -sb %s printed %q, want a decimal number of bytes and the path", dir, string(out))
	}

	return size
}

// isDecimal reports whether text is a non-empty run of digits: the shape a receiver reads an integer value and a
// timestamp in.
func isDecimal(text string) bool {
	if text == "" {
		return false
	}

	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}

	return true
}
