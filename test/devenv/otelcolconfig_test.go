// Pins the trim of PRD #646 milestone 1 (M1.3) in the Collector's configuration, dev/otelcol.yaml
// (issue #646): the receiver listens on 127.0.0.1:4318 only, nothing else listens, no debug or logging
// exporter leaks the key to the journal, the one exporter is of type otlp_http - otlphttp is the deprecated
// alias a later bump of otelcol-contrib drops - at the EU Honeycomb endpoint with the key read from the
// Collector's own environment, every attribute the Privacy table drops is dropped at every level it can arrive
// at - the resource, the scope, the span, the span event, the metric data point and the log record - and the
// paths the agents' commands carry are redacted in the same contexts, in the log record's body and in the
// span's status message.
//
// Milestone 3 adds the VM's machine metrics (PRD #646 M3): the hostmetrics receiver scrapes every 60 s, with the
// scrapers the PRD names and no process scraper, its file systems limited to the root and the workspace mount by a
// strict mount-point filter (the workspace's path holds the maintainer's user name, so the filter reads it from the
// environment and the data points carry a fixed label instead, and the scraper keeps the virtual file systems, so
// the workspace's own mount survives the default that drops them), its disk and network scrapers limited to the VM's
// one disk and its main interface, and the metrics pipeline reading both receivers through the same trim.
// A workspace data point's mount point and device carry the fixed label, and the mount point's statement is guarded
// against a data point that carries no mount point at all, which OTTL reads as nil.
//
// The file is a JSON document, which is valid YAML, so the tests decode it with encoding/json and check its
// structure, never its text (except the two scans the raw text alone can make: how often the header and the
// variable's name appear). An OTTL statement's string literals are unquoted the way OTTL unquotes them, so the
// pattern a check compiles is the pattern the Collector compiles. The checks are proven to bite by a table of
// small configurations that must fail.
package devenv_test

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// otelcolConfigPath is the Collector's configuration, relative to the repository root.
const otelcolConfigPath = "dev/otelcol.yaml"

// The endpoint the exporter posts to, the address the receiver listens on, and the one reference to the key
// (PRD #646 decisions 1, 2 and 5).
const (
	otelcolHoneycombEndpoint = "https://api.eu1.honeycomb.io"
	otelcolListenAddress     = "127.0.0.1:4318"
	otelcolKeyReference      = "${env:HONEYCOMB_API_KEY}"

	// otelcolExporterType is the exporter's type in otelcol-contrib v0.165.0: `otlphttp`, the type the
	// configuration used until then, is its deprecated alias, which a later bump drops. The exporter is named
	// otelcolExporterType or otelcolExporterType/<x>, and the deprecated spelling is no exporter here.
	otelcolExporterType = "otlp_http"
)

// otelcolHostmetricsReceiver is the receiver M3 enables beside the OTLP one.
const otelcolHostmetricsReceiver = "hostmetrics"

// The hostmetrics receiver of PRD #646 M3: one scrape a minute, and the two file systems, the one disk and the one
// interface the VM's budget counts.
const (
	otelcolHostmetricsInterval = "60s"
	otelcolRootMountPoint      = "/"
	otelcolRootDiskDevice      = "vda"
	otelcolMainInterface       = "eth0"

	// otelcolWorkspaceMountReference is how the receiver names the workspace mount, whose path holds the
	// maintainer's user name: the Collector resolves it from its own environment, so the path is in no file of this
	// repository. otelcolWorkspaceFSType is the mount's type, and naming it is no alternative: the filesystem
	// scraper's filters are ANDed, so a type filter beside the mount-point one keeps nothing.
	otelcolWorkspaceMountReference = "${env:SHIFT2EU_WORKSPACE_MOUNT}"
	otelcolWorkspaceFSType         = "virtiofs"

	// otelcolWorkspaceMountLabel is what a workspace data point's mountpoint attribute carries instead of its path.
	otelcolWorkspaceMountLabel = "workspace"
)

// otelcolHostmetricsScrapers is the scraper set of PRD #646 M3, in the order a failure message reads it: cpu,
// memory, load, paging, disk, filesystem, network and processes. The process scraper (singular) is not among them:
// process names and command lines may not leave the VM (the Privacy table), and a command line can hold anything.
var otelcolHostmetricsScrapers = []string{
	"cpu", "disk", "filesystem", "load", "memory", "network", "paging", "processes",
}

// otelcolHostPathLiterals are the path prefixes the hostmetrics section may not spell out: the workspace mount's
// path holds the maintainer's user name.
var otelcolHostPathLiterals = []string{"/Users/", "/home/"}

// otelcolTrimmedNames is the trim list of PRD #646's Privacy section: what must not leave the VM, whatever
// level it arrives at. Milestone 2 adds the two attributes the per-run resource collector (dot-agent-deck-collector)
// sends only with --send-worktree-paths and --all-users.
var otelcolTrimmedNames = []string{
	"user.email",
	"user.account_uuid",
	"user.account_id",
	"organization.id",
	"user.id",
	"prompt",
	"prompt_text",
	"response",
	"tool_parameters",
	"tool_input",
	"error",
	"body",
	// A stack trace, an exception's message and the command the runtime was started with carry the paths and the
	// arguments of the maintainer's own machine, as the process's arguments do.
	"exception.stacktrace",
	"exception.message",
	"process.command_args",
	"process.command_line",
	"process.command",
	"process.executable.path",
	"process.owner",
	// The account and the host the harness reports: the VM's own name is set by the resource processor, and the
	// host's ids, addresses and hardware address identify the machine the events came from.
	"user.name",
	"host.id",
	"host.ip",
	"host.mac",
	// The model's own content keys: what the agent sent and what the model answered, in the GenAI semantic
	// conventions' spelling.
	"gen_ai.input.messages",
	"gen_ai.output.messages",
	"gen_ai.system_instructions",
	"gen_ai.prompt",
	"gen_ai.completion",
	// What the per-run resource collector sends only when it is asked to: each worktree's path with
	// --send-worktree-paths, and a run's numeric user id with --all-users. The unit passes neither flag (M2.1),
	// and the trim is the backstop for the day one of them is added by mistake: a path holds the maintainer's
	// user name, and a numeric user id names the account the VM's processes run as.
	"deck.worktree.path",
	"deck.run.uid",
}

// otelcolTrimContexts is where an attribute can arrive at besides the resource: the transform processor's
// statement lists, by the context each list holds, and the context's name for a failure message. The scope
// context is in all three lists: a trimmed name among a scope's attributes reaches Honeycomb with every span,
// metric data point and log record that scope makes.
var otelcolTrimContexts = []struct {
	context string
	lists   []string
}{
	{context: "span", lists: []string{"trace_statements"}},
	{context: "spanevent", lists: []string{"trace_statements"}},
	{context: "datapoint", lists: []string{"metric_statements"}},
	{context: "log", lists: []string{"log_statements"}},
	{context: "scope", lists: []string{"trace_statements", "metric_statements", "log_statements"}},
}

// otelcolStatementLists are the transform processor's three statement lists, in a fixed order, so a failure
// message reads the same twice.
var otelcolStatementLists = []string{"log_statements", "metric_statements", "trace_statements"}

// otelcolPathContexts is where a path can arrive at: the contexts whose attributes the transform redacts, and the
// lists each context's statements are written in. The resource and scope contexts arrive in all three lists: a
// path in a resource or scope attribute of a log record leaves the VM with the record.
var otelcolPathContexts = []struct {
	context string
	lists   []string
}{
	{context: "resource", lists: []string{"trace_statements", "metric_statements", "log_statements"}},
	{context: "scope", lists: []string{"trace_statements", "metric_statements", "log_statements"}},
	{context: "span", lists: []string{"trace_statements"}},
	{context: "spanevent", lists: []string{"trace_statements"}},
	{context: "datapoint", lists: []string{"metric_statements"}},
	{context: "log", lists: []string{"log_statements"}},
}

// otelcolPathSamples are the paths a redaction has to cover: a macOS and a Linux home directory, the second with
// a dot in the user's name, which a pattern that stops at the first dot would cut short, a user's name with an
// `s`, a digit, a hyphen and an underscore in it, which a pattern that treats any of them as a separator would cut
// short, and the user's name each path holds, which the redacted value must no longer hold.
var otelcolPathSamples = []struct{ path, user string }{
	{path: "/Users/alice/x", user: "alice"},
	{path: "/home/alice.b/x", user: "alice.b"},
	{path: "/Users/sam-s_1/x", user: "sam-s_1"},
	{path: "/home/jess/x", user: "jess"},
}

// otelcolPathUnchangedSamples are values a path backstop has to leave exactly as they are: the exporter's endpoint,
// the Collector's own path, a folder whose name only starts with `home`, the key file's folder, a model's name and a
// dotted attribute's name. A backstop that reads a bare `home` segment, any dash or any dot where it should read a
// home directory rewrites values that hold no path at all, and changing nothing else is what the trim is for.
//
// A URL that holds a `/home/` path segment is deliberately absent: the backstop redacts it, and ADR 0053 records
// that over-redaction as a known gap.
var otelcolPathUnchangedSamples = []string{
	"https://api.eu1.honeycomb.io/v1/traces",
	"/usr/local/bin/otelcol-contrib",
	"/homeless/x",
	"/etc/shift2eu/otelcol.yaml",
	"claude-opus-5-5",
	"deck.run.id",
}

// otelcolDashPathSamples are the same paths as Claude Code names a project's folder: it turns every slash of the
// folder's path into a dash, so the path arrives as one word, `~/.claude/projects/-Users-alice-agents-x` and
// `/tmp/claude-501/-home-jess-x-y` alike. The user's name is what has to go. In the dash form the name's end cannot
// be told from the next segment, so a redaction that takes the rest of the segment with it is fine: `sam-s_1` is
// required to lose its first token only.
var otelcolDashPathSamples = []struct{ path, user string }{
	{path: "-Users-alice-agents-x", user: "alice"},
	{path: "/tmp/claude-501/-home-sam-s_1-x", user: "sam"},
	{path: "-home-alice.b-agents", user: "alice.b"},
}

// The test configuration's backstop: one pattern for both home directories, its second group the user's name, a
// replacement that keeps neither, and a second statement for the dash form Claude Code writes a folder's path in.
const (
	otelcolTestPathPattern     = `/(Users|home)/([^/\s]+)`
	otelcolTestPathReplacement = "[redacted]"

	// otelcolTestDashPattern is the base configuration's second backstop, the one that covers the dash form. The
	// base carries both, so the checks are shown a configuration that covers both; one row of the bite table drops
	// this one to prove the check that asks for it bites.
	otelcolTestDashPattern = `-(Users|home)-[^/\s]+`

	// otelcolTestExporterName is the one exporter of the test configuration: the type otelcol-contrib v0.165.0
	// names, with an instance suffix, as the real configuration writes it.
	otelcolTestExporterName = "otlp_http/honeycomb"
)

// otelcolTestPathStatements returns the backstop statements of the test configuration: the slash form and the dash
// form, in the order the Collector applies them.
func otelcolTestPathStatements() []any {
	return []any{
		fmt.Sprintf("replace_all_patterns(attributes, \"value\", %q, %q)", otelcolTestPathPattern, otelcolTestPathReplacement),
		fmt.Sprintf("replace_all_patterns(attributes, \"value\", %q, %q)", otelcolTestDashPattern, otelcolTestPathReplacement),
	}
}

// otelcolResourceAttributes is what the resource processor has to set besides dropping the trim list: a fixed
// host name, so no event carries the maintainer's machine name, and the environment the VM is.
var otelcolResourceAttributes = []struct{ key, value string }{
	{key: "host.name", value: "vm-shift2eu"},
	{key: "deployment.environment.name", value: "agents"},
}

// TestOtelcolConfigHoldsTheTrim pins the real configuration: every check below passes on dev/otelcol.yaml, so
// the file the VM installs receives on the loopback only, exports to Honeycomb's EU region alone, and drops
// what the Privacy table drops at every level it can arrive at (PRD #646 M1.3 and M1.4).
func TestOtelcolConfigHoldsTheTrim(t *testing.T) {
	t.Parallel()

	raw := readRepoFile(t, otelcolConfigPath)

	cfg, err := otelcolDecode(raw)
	if err != nil {
		t.Fatalf("%s is no JSON document, which is the shape the tests read it in and valid YAML the Collector loads: %v", otelcolConfigPath, err)
	}

	findings := otelcolConfigFindings(cfg, raw)
	if len(findings) == 0 {
		return
	}

	for _, finding := range findings {
		t.Errorf("%s: %s (PRD #646 M1.3, M1.4 and M3.1: the Collector listens on 127.0.0.1 only, exports to Honeycomb's EU region alone, drops what the Privacy table drops at every level an attribute can arrive at, and scrapes the VM's machine metrics with the file systems, the interface and the label M3 names)", otelcolConfigPath, finding)
	}
}

// TestOtelcolConfigChecksBite proves every check of otelcolConfigFindings on a small configuration it has to
// refuse: a check that no mutation trips would pass the real file without checking anything.
func TestOtelcolConfigChecksBite(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// mutate breaks one rule of a configuration that passes them all.
		mutate func(t *testing.T, cfg map[string]any)
		// want is the fragment of the finding the mutation has to produce.
		want string
	}{
		{
			name: "the receiver listens on every interface",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", "otlp", "protocols", "http")["endpoint"] = "0.0.0.0:4318"
			},
			want: "0.0.0.0:4318",
		},
		{
			name: "the receiver listens to gRPC",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", "otlp", "protocols")["grpc"] = map[string]any{}
			},
			want: "grpc",
		},
		{
			name: "a third receiver",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers")["prometheus"] = map[string]any{"config": map[string]any{}}
			},
			want: "receivers.prometheus",
		},
		{
			name: "no hostmetrics receiver",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "receivers"), otelcolHostmetricsReceiver)
			},
			want: "the configuration holds no hostmetrics receiver",
		},
		{
			name: "the machine metrics scraped every ten seconds",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver)["collection_interval"] = "10s"
			},
			want: "collection_interval",
		},
		{
			name: "a scraper the PRD does not name",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers")["swap"] = map[string]any{}
			},
			want: "want exactly",
		},
		{
			name: "the process scraper enabled",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers")["process"] = map[string]any{}
			},
			want: "scrapers.process",
		},
		{
			name: "a scraper left out",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers"), "paging")
			},
			want: "scrapers holds",
		},
		{
			name: "the filesystem scraper's old include key",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				// otelcol-contrib v0.165.0's filesystem scraper has no include key, and the Collector unmarshals
				// strictly, so this shape never starts the receiver.
				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem")["include"] = map[string]any{
					"match_type":   "strict",
					"mount_points": []any{otelcolRootMountPoint, otelcolWorkspaceMountReference},
				}
			},
			want: "has no include key",
		},
		{
			name: "the mount-point filter left out",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem"), "include_mount_points")
			},
			want: "has no mount-point filter",
		},
		{
			name: "a mount-point filter that matches by pattern",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem", "include_mount_points")["match_type"] = "regexp"
			},
			want: "match_type",
		},
		{
			name: "a workspace mount point named by its path",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountPoints(t, cfg, []any{"/Users/someone/agents/shift2eu/shift2eu-ws"})
			},
			want: "a path of the maintainer's machine",
		},
		{
			name: "the workspace mount point left out",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountPoints(t, cfg, []any{otelcolRootMountPoint})
			},
			want: "the workspace mount is not scraped",
		},
		{
			name: "the root file system left out",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountPoints(t, cfg, []any{otelcolWorkspaceMountReference})
			},
			want: "holds no \"/\"",
		},
		{
			// The filters are ANDed, so the mount's type beside the mount-point filter keeps nothing: the type is no
			// way to name the workspace mount.
			name: "the workspace mount included by its file-system type",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem")["include_fs_types"] = map[string]any{
					"match_type": "strict",
					"fs_types":   []any{otelcolWorkspaceFSType},
				}
			},
			want: "include_fs_types",
		},
		{
			name: "a device filter in the filesystem scraper",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem")["include_devices"] = map[string]any{
					"match_type": "strict",
					"devices":    []any{otelcolRootDiskDevice},
				}
			},
			want: "include_devices",
		},
		{
			name: "the virtual file systems left to their default",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem"), "include_virtual_filesystems")
			},
			want: "include_virtual_filesystems",
		},
		{
			name: "the virtual file systems excluded",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem")["include_virtual_filesystems"] = false
			},
			want: "nodev",
		},
		{
			name: "virtual file systems kept without a mount-point filter",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				// Keeping the virtual file systems widens the set only because the mount-point filter still limits it.
				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers")["filesystem"] = map[string]any{
					"include_virtual_filesystems": true,
				}
			},
			want: "includes every file system",
		},
		{
			name: "the disk scraper includes every device",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "disk"), "include")
			},
			want: "includes every block device",
		},
		{
			name: "a network include that matches by pattern",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "network", "include")["match_type"] = "regexp"
			},
			want: "match_type",
		},
		{
			name: "the loopback interface included",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "network", "include")["interfaces"] = []any{otelcolMainInterface, "lo"}
			},
			want: "loopback interface",
		},
		{
			name: "the metrics pipeline without the host metrics",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "metrics")["receivers"] = []any{"otlp"}
			},
			want: "service.pipelines.metrics.receivers",
		},
		{
			name: "the host metrics in the traces pipeline",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "traces")["receivers"] = []any{"otlp", otelcolHostmetricsReceiver}
			},
			want: "service.pipelines.traces.receivers",
		},
		{
			name: "the workspace mount point's path left unlabelled",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestEditStatements(t, cfg, "metric_statements", "datapoint", func(statement string) (string, bool) {
					if call, ok := otelcolCallArguments(statement, "set"); ok && len(call.args) == 2 && otelcolMountpointTarget(call.args[0]) {
						return "", false
					}

					return statement, true
				})
			},
			want: "holds no set(attributes[",
		},
		{
			name: "a fixed label that is not a literal",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountpointLabel(t, cfg, `set(attributes["mountpoint"], attributes["mountpoint"]) where attributes["mountpoint"] != "/"`)
			},
			want: "want the fixed label",
		},
		{
			name: "a label without the root's own guard",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountpointLabel(t, cfg, fmt.Sprintf(`set(attributes["mountpoint"], %q)`, otelcolWorkspaceMountLabel))
			},
			want: "without the guard",
		},
		{
			// OTTL reads an attribute a data point does not carry as nil, and `nil != "/"` is true: the form that
			// guards only against the root file system labels every point that has no mount point.
			name: "a label guarded only against the root file system",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountpointLabel(t, cfg, fmt.Sprintf(`set(attributes["mountpoint"], %q) where attributes["mountpoint"] != "/"`, otelcolWorkspaceMountLabel))
			},
			want: "without the guard",
		},
		{
			name: "a label whose condition no data point can fail",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetMountpointLabel(t, cfg, fmt.Sprintf(`set(attributes["mountpoint"], %q) where "/" != "x"`, otelcolWorkspaceMountLabel))
			},
			want: "without the guard",
		},
		{
			name: "no device label",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropDeviceLabel(t, cfg)
			},
			want: `holds no set(attributes["device"]`,
		},
		{
			name: "the device label before the mount point's",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestPutDeviceLabelBeforeMountpoint(t, cfg)
			},
			want: "before the mount point label",
		},
		{
			name: "an extension",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				cfg["extensions"] = map[string]any{"health_check": map[string]any{}}
			},
			want: "extensions",
		},
		{
			name: "a debug exporter",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters")["debug"] = map[string]any{"verbosity": "detailed"}
			},
			want: "exporters.debug",
		},
		{
			name: "a logging exporter",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters")["logging"] = map[string]any{}
			},
			want: "exporters.logging",
		},
		{
			name: "the deprecated otlphttp alias as the exporter's type",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				exporters := otelcolTestAt(t, cfg, "exporters")
				exporters["otlphttp/honeycomb"] = exporters[otelcolTestExporterName]
				delete(exporters, otelcolTestExporterName)

				for _, signal := range []string{"traces", "metrics", "logs"} {
					otelcolTestAt(t, cfg, "service", "pipelines", signal)["exporters"] = []any{"otlphttp/honeycomb"}
				}
			},
			want: "otlphttp/honeycomb: otlphttp is the deprecated alias",
		},
		{
			name: "a second exporter beside the one",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters")["otlp_http/second"] = map[string]any{
					"endpoint": otelcolHoneycombEndpoint,
					"headers":  map[string]any{"x-honeycomb-team": otelcolKeyReference},
				}
			},
			want: "want exactly one",
		},
		{
			name: "a header with a literal value",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters", otelcolTestExporterName)["headers"] = map[string]any{"x-honeycomb-team": "hcaik_" + "0000"}
			},
			want: "x-honeycomb-team",
		},
		{
			name: "the key written out instead of read from the environment file",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters", otelcolTestExporterName)["headers"] = map[string]any{"x-honeycomb-team": "${HONEYCOMB_API_KEY}"}
			},
			want: "HONEYCOMB_API_KEY",
		},
		{
			name: "the US endpoint",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters", otelcolTestExporterName)["endpoint"] = "https://api.honeycomb.io"
			},
			want: "https://api.honeycomb.io",
		},
		{
			name: "the Collector's own metrics on every interface",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "telemetry")["metrics"] = map[string]any{
					"readers": []any{map[string]any{
						"pull": map[string]any{"exporter": map[string]any{
							"prometheus": map[string]any{"host": "0.0.0.0", "port": json.Number("8888")},
						}},
					}},
				}
			},
			want: "0.0.0.0",
		},
		{
			name: "the Collector's own metrics on an address that only starts like the loopback",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "telemetry")["metrics"] = map[string]any{
					"readers": []any{
						map[string]any{"pull": map[string]any{"exporter": map[string]any{
							"prometheus": map[string]any{"host": "127.0.0.10", "port": json.Number("8888")},
						}}},
						map[string]any{"push": map[string]any{"exporter": map[string]any{
							"otlp_http": map[string]any{"endpoint": "127.0.0.10:8888"},
						}}},
					},
				}
			},
			want: "127.0.0.10:8888",
		},
		{
			// The name may resolve to ::1 or elsewhere, so the loopback's address is the only host M1 accepts.
			name: "the Collector's own metrics on localhost",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "telemetry")["metrics"] = map[string]any{
					"readers": []any{map[string]any{
						"push": map[string]any{"exporter": map[string]any{
							"otlp_http": map[string]any{"endpoint": "localhost:8888"},
						}},
					}},
				}
			},
			want: "localhost:8888",
		},
		{
			name: "a log level below info",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "telemetry", "logs")["level"] = "debug"
			},
			want: "service.telemetry.logs.level",
		},
		{
			// Without the section the Collector serves its own metrics on the default localhost:8888 endpoint, which
			// the configuration has to say out loud (PRD #646 decision 9).
			name: "no metrics section of the Collector's own telemetry",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "service", "telemetry"), "metrics")
			},
			want: "service.telemetry.metrics",
		},
		{
			name: "no telemetry section of the service at all",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "service"), "telemetry")
			},
			want: "service.telemetry.metrics",
		},
		{
			name: "a pipeline that misses a signal",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "service", "pipelines"), "logs")
			},
			want: "service.pipelines.logs",
		},
		{
			name: "a pipeline whose receivers are not the one receiver",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "traces")["receivers"] = []any{"otlp", "otlp/second"}
			},
			want: "service.pipelines.traces.receivers",
		},
		{
			name: "a pipeline that does not start with the memory limiter",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "traces")["processors"] = []any{"resource/trim", "transform/trim", "batch", "memory_limiter"}
			},
			want: "memory_limiter",
		},
		{
			name: "a pipeline that does not end with the batch processor",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "traces")["processors"] = []any{"memory_limiter", "batch", "resource/trim", "transform/trim"}
			},
			want: "batch",
		},
		{
			name: "a pipeline without the resource processor",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "metrics")["processors"] = []any{"memory_limiter", "transform/trim", "batch"}
			},
			want: "resource processor",
		},
		{
			name: "a pipeline without the transform processor",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "logs")["processors"] = []any{"memory_limiter", "resource/trim", "batch"}
			},
			want: "transform processor",
		},
		{
			name: "a pipeline that exports through another exporter",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "pipelines", "traces")["exporters"] = []any{"debug"}
			},
			want: "service.pipelines.traces.exporters",
		},
		{
			name: "an attribute left in place at the resource level",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetTrim(t, cfg, "resource/trim", "user.email", false)
			},
			want: "user.email at resource",
		},
		{
			name: "a resource attribute with the wrong action",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				for _, attr := range otelcolArray(otelcolTestAt(t, cfg, "processors", "resource/trim")["attributes"]) {
					object := otelcolObject(attr)
					if object["key"] == "user.account_id" {
						object["action"] = "upsert"
					}
				}
			},
			want: "user.account_id at resource",
		},
		{
			name: "user.email left in the span context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "trace_statements", "span", "user.email")
			},
			want: "user.email at span",
		},
		{
			name: "user.email left in the span-event context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "trace_statements", "spanevent", "user.email")
			},
			want: "user.email at spanevent",
		},
		{
			name: "a content attribute left in the data-point context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "metric_statements", "datapoint", "prompt")
			},
			want: "prompt at datapoint",
		},
		{
			name: "an exception's stack trace left in the span-event context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "trace_statements", "spanevent", "exception.stacktrace")
			},
			want: "exception.stacktrace at spanevent",
		},
		{
			name: "the process's arguments left in the span context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "trace_statements", "span", "process.command_args")
			},
			want: "process.command_args at span",
		},
		{
			name: "the model's own prompt left at the resource level",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetTrim(t, cfg, "resource/trim", "gen_ai.prompt", false)
			},
			want: "gen_ai.prompt at resource",
		},
		{
			name: "a host attribute left in the data-point context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "metric_statements", "datapoint", "host.mac")
			},
			want: "host.mac at datapoint",
		},
		{
			name: "user.email left in the scope context of the metric statements",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "metric_statements", "scope", "user.email")
			},
			want: "user.email at scope in metric_statements",
		},
		{
			name: "user.email left in the scope context of the log statements",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "log_statements", "scope", "user.email")
			},
			want: "user.email at scope in log_statements",
		},
		{
			name: "a context whose attributes are not redacted",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropPathStatements(t, cfg, "trace_statements", "spanevent")
			},
			want: "replace_all_patterns",
		},
		{
			name: "a resource context the log statements do not redact",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropPathStatements(t, cfg, "log_statements", "resource")
			},
			want: "a path at resource in log_statements",
		},
		{
			name: "a pattern that matches only the macOS home directory",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetPathStatement(t, cfg, "trace_statements", "span",
					fmt.Sprintf("replace_all_patterns(attributes, \"value\", %q, %q)", `^/Users/[^/]+`, otelcolTestPathReplacement))
			},
			want: "does not match",
		},
		{
			name: "a pattern written with a broken escape",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				// The OTTL string holds a single backslash before the s, which Go's own escapes do not spell, so
				// the Collector refuses the configuration and no path is redacted at all.
				otelcolTestSetPathStatement(t, cfg, "trace_statements", "span",
					`replace_all_patterns(attributes, "value", "/(Users|home)/([^/\s]+)", "[redacted]")`)
			},
			want: "refuses to load the configuration",
		},
		{
			name: "a pattern that treats an s in the user's name as the end of the name",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetPathStatement(t, cfg, "trace_statements", "span",
					fmt.Sprintf("replace_all_patterns(attributes, \"value\", %q, %q)", `/(Users|home)/([^/s]+)`, otelcolTestPathReplacement))
			},
			want: "stops inside the user's name",
		},
		{
			name: "a replacement that keeps the user's name",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetPathStatement(t, cfg, "trace_statements", "span",
					fmt.Sprintf("replace_all_patterns(attributes, \"value\", %q, %q)", otelcolTestPathPattern, "/Users/$${2}"))
			},
			want: "still holds the user's name",
		},
		{
			name: "a backstop that reads only the slash form of a folder's path",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestKeepOnlySlashPathStatements(t, cfg)
			},
			want: "-Users-alice-agents-x",
		},
		{
			name: "a dash backstop greedy enough to rewrite a model's name",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetGreedyDashPathStatement(t, cfg, "trace_statements", "span")
			},
			// The unchanged-values check of the backstop, not the trim's match: a dash form holds no path
			// segment, so a pattern written as one dash and any run of non-separators takes the rest of a word
			// that holds no home directory with it, `claude-opus-5-5` from its first dash on.
			want: "a value that holds no home directory has to stay exactly as it is",
		},
		{
			name: "the log record's body left unredacted",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropBodyPathStatement(t, cfg)
			},
			want: "log record's body",
		},
		{
			name: "the span's status message left in place",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatusClear(t, cfg)
			},
			want: "status.message",
		},
		{
			name: "a whole statement list removed",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "processors", "transform/trim"), "log_statements")
			},
			want: "user.email at log",
		},
		{
			name: "an error mode that does not ignore a failed statement",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "processors", "transform/trim")["error_mode"] = "propagate"
			},
			want: "error_mode",
		},
		{
			name: "the VM's own host name kept",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetTrim(t, cfg, "resource/trim", "host.name", false)
			},
			want: "host.name at resource",
		},
		{
			name: "the environment not set",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestSetTrim(t, cfg, "resource/trim", "deployment.environment.name", false)
			},
			want: "deployment.environment.name at resource",
		},
		{
			name: "the VM's host name left in the span context",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropStatements(t, cfg, "trace_statements", "span", "host.name")
			},
			want: "host.name at span",
		},
		{
			// The self-check M3 exists for: a data point arrives with a mount point or a device that holds a path,
			// and the data-point context is where it has to be redacted.
			name: "a path in a data point's mount point left unredacted",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestDropPathStatements(t, cfg, "metric_statements", "datapoint")
			},
			want: "a path at datapoint",
		},
		{
			name: "the service names no pipelines at all",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				delete(otelcolTestAt(t, cfg, "service"), "pipelines")
			},
			want: "service.pipelines",
		},
	}

	base := otelcolTestConfig()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := otelcolTestClone(t, base)
			tc.mutate(t, cfg)

			raw := otelcolTestJSON(t, cfg)

			findings := otelcolConfigFindings(cfg, raw)

			switch {
			case tc.want == "" && len(findings) > 0:
				t.Errorf("otelcolConfigFindings holds %s for a configuration that breaks no rule, so the check refuses what the rule allows (PRD #646 M3.1):\n%s",
					tc.name, strings.Join(findings, "\n"))
			case tc.want != "" && !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, tc.want) }):
				t.Errorf("otelcolConfigFindings holds no finding with %q for a configuration with %s, so the check that rule exists for does not bite (PRD #646 M1.3, M3.1):\n%s",
					tc.want, tc.name, strings.Join(findings, "\n"))
			}
		})
	}

	// The base configuration itself passes every check: without this row a change that made every check fire
	// would still pass the rows above.
	t.Run("the configuration without a breakage passes", func(t *testing.T) {
		t.Parallel()

		raw := otelcolTestJSON(t, otelcolTestClone(t, base))

		if findings := otelcolConfigFindings(otelcolTestClone(t, base), raw); len(findings) > 0 {
			t.Errorf("otelcolConfigFindings refuses a configuration that breaks no rule, so every row above would pass without a check (PRD #646 M1.3):\n%s",
				strings.Join(findings, "\n"))
		}
	})
}

// otelcolDecode reads the configuration as one JSON document, which is valid YAML too: encoding/json keeps the
// last of two equal keys silently, so a repeated key is checked here as the settings files' reader checks it.
func otelcolDecode(document string) (map[string]any, error) {
	var cfg map[string]any

	dec := json.NewDecoder(strings.NewReader(document))
	dec.UseNumber()

	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode the JSON document: %w", err)
	}

	if cfg == nil {
		return nil, fmt.Errorf("the document is no JSON object")
	}

	if _, err := dec.Token(); err == nil {
		return nil, fmt.Errorf("the document holds more than one JSON value")
	}

	return cfg, nil
}

// otelcolConfigFindings checks one configuration and returns one finding per rule it breaks, each naming the
// rule, the component and - for the trim - the attribute and the level it survives at.
func otelcolConfigFindings(cfg map[string]any, raw string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	receivers := otelcolObject(cfg["receivers"])
	if receivers == nil {
		add("receivers: the configuration holds no receivers object, so nothing can send to the Collector")
	}

	for _, name := range otelcolSortedKeys(receivers) {
		if !slices.Contains([]string{"otlp", otelcolHostmetricsReceiver}, otelcolComponentBase(name)) {
			add("receivers.%s: the Collector receives otlp and hostmetrics alone, so it takes what the deck, the agents and dot-agent-deck-collector send, and the VM's own machine metrics, and nothing else", name)
		}
	}

	findings = append(findings, otelcolHostmetricsFindings(otelcolObject(receivers[otelcolHostmetricsReceiver]))...)

	otlp := otelcolObject(receivers["otlp"])
	if otlp == nil {
		add("receivers.otlp: the configuration holds no otlp receiver, so the daemon and the agents have nowhere to send")
	}

	protocols := otelcolObject(otlp["protocols"])
	if protocols == nil {
		add("receivers.otlp.protocols: the otlp receiver names no protocols object")
	}

	for _, name := range otelcolSortedKeys(protocols) {
		if name != "http" {
			add("receivers.otlp.protocols.%s: M1 listens to OTLP over HTTP alone; every other protocol opens a listener nothing needs", name)
		}
	}

	if endpoint, _ := otelcolObject(protocols["http"])["endpoint"].(string); endpoint != otelcolListenAddress {
		add("receivers.otlp.protocols.http.endpoint = %q, want %q: the receiver listens on the loopback only, or any process on the VM, the Mac included, spends the maintainer's ingest key (PRD #646 decision 9)",
			endpoint, otelcolListenAddress)
	}

	if extensions := otelcolObject(cfg["extensions"]); len(extensions) > 0 {
		add("extensions: M1 runs no extension, but the configuration holds %s: an extension is a listener or a process of its own", strings.Join(otelcolSortedKeys(extensions), ", "))
	}

	service := otelcolObject(cfg["service"])
	if service == nil {
		add("service: the configuration holds no service object, so nothing is pipelined or exported")
	}

	if extensions := otelcolObject(service["extensions"]); len(extensions) > 0 {
		add("service.extensions: M1 enables no extension, but the service starts %s", strings.Join(otelcolSortedKeys(extensions), ", "))
	}

	// Without the metrics section the Collector serves its own metrics on the default localhost:8888 endpoint: the
	// configuration has to switch them off or keep them on the loopback, and a section it never names does neither.
	telemetry := otelcolObject(service["telemetry"])
	metrics := otelcolObject(telemetry["metrics"])

	level, _ := metrics["level"].(string)

	switch {
	case metrics == nil:
		add("service.telemetry.metrics: the configuration names no metrics section, so the Collector serves its own metrics on the default localhost:8888 endpoint; M1 switches them off or keeps them on the loopback")
	case level != "none":
		addresses := otelcolListenAddresses(metrics)
		if len(addresses) == 0 {
			add("service.telemetry.metrics: it names neither level: none nor a reader, so the Collector serves its own metrics on the default localhost:8888 endpoint; M1 switches them off or keeps them on the loopback")
		}

		for _, address := range addresses {
			if host := otelcolListenHost(address); host != "127.0.0.1" {
				add("service.telemetry.metrics listens on %q: the Collector's own metrics stay on 127.0.0.1 only", address)
			}
		}
	}

	if level, _ := otelcolObject(telemetry["logs"])["level"].(string); strings.EqualFold(level, "debug") {
		add("service.telemetry.logs.level = %q: a level below info lets the Collector write its resolved configuration, the exporter's headers among them, to the journal, which the runbook's check reads", level)
	}

	exporters := otelcolObject(cfg["exporters"])
	if exporters == nil {
		add("exporters: the configuration holds no exporters object, so nothing leaves the VM")
	}

	for _, name := range otelcolSortedKeys(exporters) {
		switch base := otelcolComponentBase(name); base {
		case "debug", "logging":
			add("exporters.%s: a %s exporter writes every span, metric and log record, and the exporter's headers with them, to stderr, which systemd keeps in the journal", name, base)
		case "otlphttp":
			add("exporters.%s: otlphttp is the deprecated alias of the otlp_http exporter in otelcol-contrib v0.165.0 and a later bump drops it, so the exporter's type is %s (PRD #646 decision 1)", name, otelcolExporterType)
		case otelcolExporterType:
		default:
			add("exporters.%s: M1 exports through the %s exporter alone, so Honeycomb is the only place the data goes", name, otelcolExporterType)
		}
	}

	honeycomb := map[string]any{}

	for _, name := range otelcolSortedKeys(exporters) {
		if otelcolComponentBase(name) == otelcolExporterType {
			honeycomb[name] = exporters[name]
		}
	}

	if len(honeycomb) == 0 {
		add("exporters: the configuration holds no %s exporter, so nothing reaches Honeycomb", otelcolExporterType)
	}

	if len(honeycomb) > 1 {
		add("exporters: the configuration holds %d %s exporters (%s), want exactly one: one pipeline set sends one environment's events, and a second exporter is a second place they go (PRD #646 decisions 1 and 2)",
			len(honeycomb), otelcolExporterType, strings.Join(otelcolSortedKeys(honeycomb), ", "))
	}

	exporterNames := otelcolSortedKeys(honeycomb)

	for _, name := range otelcolSortedKeys(honeycomb) {
		exporter := otelcolObject(honeycomb[name])

		if endpoint, _ := exporter["endpoint"].(string); endpoint != otelcolHoneycombEndpoint {
			add("exporters.%s.endpoint = %q, want %q: the EU region's ingest endpoint, which a team cannot change after signing up (PRD #646 decision 1)",
				name, endpoint, otelcolHoneycombEndpoint)
		}

		headers := otelcolObject(exporter["headers"])

		if len(headers) != 1 || headers["x-honeycomb-team"] != otelcolKeyReference {
			add("exporters.%s.headers = %v, want exactly {\"x-honeycomb-team\": %q}: the key is read from the Collector's own environment file, so it is in one process and in no agent's environment, and never in this file (PRD #646 decisions 2 and 5)",
				name, headers, otelcolKeyReference)
		}
	}

	if got := strings.Count(raw, "x-honeycomb-team"); got != 1 {
		add("the configuration names x-honeycomb-team %d time(s), want exactly once, in the exporter's headers: every other copy holds, or points at, the key itself", got)
	}

	if got, want := strings.Count(raw, "HONEYCOMB_API_KEY"), strings.Count(raw, otelcolKeyReference); got != want {
		add("the configuration names HONEYCOMB_API_KEY %d time(s) but %q %d time(s): the variable may appear only inside ${env:HONEYCOMB_API_KEY}, a reference the Collector resolves from its environment file, never a value", got, otelcolKeyReference, want)
	}

	pipelines := otelcolObject(service["pipelines"])
	if pipelines == nil {
		add("service.pipelines: the configuration holds no pipelines, so no signal is processed or exported")
	}

	for _, signal := range []string{"traces", "metrics", "logs"} {
		if _, ok := pipelines[signal]; !ok {
			add("service.pipelines.%s: the pipeline is missing, so the %s the agents send is dropped", signal, signal)
		}
	}

	processors := otelcolObject(cfg["processors"])
	resourceProcessors := map[string]struct{}{}
	transformProcessors := map[string]struct{}{}

	for _, signal := range otelcolSortedKeys(pipelines) {
		pipeline := otelcolObject(pipelines[signal])

		// The metrics pipeline reads the OTLP receiver and the hostmetrics one; the other two read OTLP alone, so
		// the machine metrics reach no traces or logs pipeline (PRD #646 M3).
		wantReceivers := []string{"otlp"}
		if signal == "metrics" {
			wantReceivers = []string{otelcolHostmetricsReceiver, "otlp"}
		}

		if receivers := otelcolSortedStrings(otelcolStrings(pipeline["receivers"])); !slices.Equal(receivers, wantReceivers) {
			add("service.pipelines.%s.receivers = %v, want %v: the metrics pipeline reads the OTLP receiver and the hostmetrics one, and the traces and logs pipelines read OTLP alone, so the machine metrics reach no span or log record and the host name and the trim of the metrics pipeline apply to them (PRD #646 M3)",
				signal, receivers, wantReceivers)
		}

		names := otelcolStrings(pipeline["processors"])

		if len(names) == 0 || otelcolComponentBase(names[0]) != "memory_limiter" {
			add("service.pipelines.%s.processors = %v: the pipeline starts with memory_limiter, which caps what a burst of agents costs the VM before anything is batched", signal, names)
		}

		if len(names) == 0 || otelcolComponentBase(names[len(names)-1]) != "batch" {
			add("service.pipelines.%s.processors = %v: the pipeline ends with batch, which is what keeps the request count inside the free plan", signal, names)
		}

		var resource, transform bool

		for _, name := range names {
			switch otelcolComponentBase(name) {
			case "resource":
				resource = true

				resourceProcessors[name] = struct{}{}
			case "transform":
				transform = true

				transformProcessors[name] = struct{}{}
			}
		}

		if !resource {
			add("service.pipelines.%s.processors = %v: the pipeline holds no resource processor, so an attribute that arrives as a resource attribute reaches Honeycomb (PRD #646 M1.3 requires both levels)", signal, names)
		}

		if !transform {
			add("service.pipelines.%s.processors = %v: the pipeline holds no transform processor, so the span, span-event, data-point and log copies of an attribute survive (an attributes processor alone reaches neither resource attributes nor span events)", signal, names)
		}

		exported := otelcolStrings(pipeline["exporters"])

		if len(exported) == 0 {
			add("service.pipelines.%s.exporters: the pipeline exports nothing", signal)
		}

		if len(exporterNames) == 1 && !slices.Equal(exported, exporterNames) {
			add("service.pipelines.%s.exporters = %v, want %v: every pipeline exports to the one %s exporter, so Honeycomb is the only place the data goes",
				signal, exported, exporterNames, otelcolExporterType)
		}

		for _, name := range exported {
			if otelcolComponentBase(name) != otelcolExporterType {
				add("service.pipelines.%s.exporters = %v: the pipeline exports through the %s exporter alone, so Honeycomb is the only place the data goes", signal, exported, otelcolExporterType)
			}
		}
	}

	for _, name := range otelcolSortedSet(resourceProcessors) {
		findings = append(findings, otelcolResourceTrimFindings(name, otelcolObject(processors[name]))...)
	}

	for _, name := range otelcolSortedSet(transformProcessors) {
		findings = append(findings, otelcolTransformTrimFindings(name, otelcolObject(processors[name]))...)
	}

	return findings
}

// otelcolResourceTrimFindings checks one resource processor: it drops every name of the trim list with an action
// delete, and it sets the fixed host name and the environment.
func otelcolResourceTrimFindings(name string, processor map[string]any) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	attributes := map[string]map[string]any{}

	for _, entry := range otelcolArray(processor["attributes"]) {
		object := otelcolObject(entry)

		key, _ := object["key"].(string)
		if key == "" {
			continue
		}

		if _, seen := attributes[key]; !seen {
			attributes[key] = object
		}
	}

	for _, attribute := range otelcolTrimmedNames {
		if got, _ := attributes[attribute]["action"].(string); got != "delete" {
			add("%s at resource: the resource processor %q holds no {\"key\": %q, \"action\": \"delete\"} attribute (its action is %q), so a resource attribute of that name reaches Honeycomb (PRD #646 M1.3)",
				attribute, name, attribute, got)
		}
	}

	for _, want := range otelcolResourceAttributes {
		object, ok := attributes[want.key]

		got, _ := object["value"].(string)
		action, _ := object["action"].(string)

		if !ok || got != want.value || !otelcolUpsertAction(action) {
			add("%s at resource: the resource processor %q does not set it to {\"value\": %q, \"action\": \"upsert|insert\"} (its value is %q, its action %q): a real host name carries the maintainer's machine name, and the environment is how the events of the agents are told from everything else (PRD #646's Privacy table, M1.3)",
				want.key, name, want.value, got, action)
		}
	}

	return findings
}

// otelcolHostmetricsFindings checks the hostmetrics receiver of PRD #646 M3: one scrape a minute, the exact scraper
// set the PRD names and no process scraper, the two included file systems, the one disk device and the one network
// interface, and no literal path of a home directory anywhere in it.
func otelcolHostmetricsFindings(receiver map[string]any) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	if receiver == nil {
		add("receivers.%s: the configuration holds no hostmetrics receiver, so the VM's CPU, memory, load, paging, file system, disk I/O and network points never reach Honeycomb (PRD #646 M3.1)",
			otelcolHostmetricsReceiver)

		return findings
	}

	if got, _ := receiver["collection_interval"].(string); got != otelcolHostmetricsInterval {
		add("receivers.%s.collection_interval = %q, want %q: the data-point budget of PRD #646's \"Metrics data points a day\" counts the machine metrics at one scraped minute, and a shorter interval multiplies them (PRD #646 M3)",
			otelcolHostmetricsReceiver, got, otelcolHostmetricsInterval)
	}

	scrapers := otelcolObject(receiver["scrapers"])

	if names := otelcolSortedKeys(scrapers); !slices.Equal(names, otelcolHostmetricsScrapers) {
		add("receivers.%s.scrapers holds %v, want exactly %v: M3 enables the scrapers the PRD names and no other, so every point that reaches Honeycomb answers a question (PRD #646 M3, Option B)",
			otelcolHostmetricsReceiver, names, otelcolHostmetricsScrapers)
	}

	if _, ok := scrapers["process"]; ok {
		add("receivers.%s.scrapers.process: the process scraper is enabled, so each process's name and command line leave the VM, and a command line can hold anything (PRD #646's Privacy table: process names and command lines are not enabled on the VM)",
			otelcolHostmetricsReceiver)
	}

	findings = append(findings, otelcolFilesystemScraperFindings(otelcolObject(scrapers["filesystem"]))...)
	findings = append(findings, otelcolIncludeFindings(otelcolObject(scrapers["disk"]), "disk", "devices", "block device", []string{otelcolRootDiskDevice})...)
	findings = append(findings, otelcolIncludeFindings(otelcolObject(scrapers["network"]), "network", "interfaces", "network interface", []string{otelcolMainInterface})...)

	// A literal home-directory path in the receiver names the maintainer's account: the workspace mount is read
	// from the environment, never written out here.
	if body, err := json.Marshal(receiver); err == nil {
		for _, literal := range otelcolHostPathLiterals {
			if strings.Contains(string(body), literal) {
				add("receivers.%s holds a literal %q path: the workspace mount's path holds the maintainer's user name, so the receiver reads it from its environment (%s) instead (PRD #646's Privacy table and M3.1)",
					otelcolHostmetricsReceiver, literal, otelcolWorkspaceMountReference)
			}
		}
	}

	return findings
}

// otelcolFilesystemScraperFindings checks the filesystem scraper of otelcol-contrib v0.165.0: it filters by mount
// point, strictly and with the root file system and the workspace mount - the second read from the environment, never
// written out - and it keeps virtual file systems, without which the workspace's own mount is dropped. None of the
// keys the scraper does not have, or that would narrow or widen the set, may appear.
func otelcolFilesystemScraperFindings(scraper map[string]any) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	if scraper == nil {
		return findings
	}

	// The scraper's filters are include_devices, include_fs_types and include_mount_points, and the Collector
	// unmarshals strictly: an include key is no key of this scraper, so the receiver never starts.
	if _, ok := scraper["include"]; ok {
		add("receivers.%s.scrapers.filesystem.include: the filesystem scraper has no include key, so the Collector's strict unmarshalling refuses the receiver and the VM sends no machine metric at all: its filters are include_devices, include_fs_types and include_mount_points, each with its own match_type (PRD #646 M3.1)",
			otelcolHostmetricsReceiver)
	}

	// The filters are ANDed: a type filter beside the mount-point one keeps nothing, and on its own it takes in every
	// mount of that type.
	if _, ok := scraper["include_fs_types"]; ok {
		add("receivers.%s.scrapers.filesystem.include_fs_types: the scraper filters by file-system type, which names no mount point and keeps nothing beside the mount-point filter, because the filters are ANDed (PRD #646's Privacy table limits the scraped file systems to the root and the workspace mount, by their mount points)",
			otelcolHostmetricsReceiver)
	}

	if _, ok := scraper["include_devices"]; ok {
		add("receivers.%s.scrapers.filesystem.include_devices: the scraper filters by device, which M3 does not choose: the two file systems are chosen by mount point alone (PRD #646 M3)",
			otelcolHostmetricsReceiver)
	}

	filter := otelcolObject(scraper["include_mount_points"])
	if filter == nil {
		add("receivers.%s.scrapers.filesystem.include_mount_points: the scraper has no mount-point filter, so it includes every file system the VM has, each mount point's path and device name reach Honeycomb, and one of them holds the maintainer's user name (PRD #646's Privacy table limits the scraped file systems to the root and the workspace mount)",
			otelcolHostmetricsReceiver)
	} else {
		if got, _ := filter["match_type"].(string); got != "strict" {
			add("receivers.%s.scrapers.filesystem.include_mount_points.match_type = %q, want \"strict\": a pattern or glob match widens the included set past the two file systems M3 allows, and a mount point nobody chose reaches Honeycomb (PRD #646 M3)",
				otelcolHostmetricsReceiver, got)
		}

		mounts := otelcolStrings(filter["mount_points"])
		workspace := false

		for _, mount := range mounts {
			switch mount {
			case otelcolRootMountPoint:
			case otelcolWorkspaceMountReference:
				workspace = true
			default:
				add("receivers.%s.scrapers.filesystem.include_mount_points.mount_points holds %q, which is neither the root file system's %q nor the environment reference %q: a mount point written out here is a path of the maintainer's machine, and one named by another reference resolves to no mount the VM chose (PRD #646's Privacy table and M3)",
					otelcolHostmetricsReceiver, mount, otelcolRootMountPoint, otelcolWorkspaceMountReference)
			}
		}

		if !slices.Contains(mounts, otelcolRootMountPoint) {
			add("receivers.%s.scrapers.filesystem.include_mount_points.mount_points = %v holds no %q: the root file system is the one M3.2's query reads, the free space of %s over time (PRD #646 M3)",
				otelcolHostmetricsReceiver, mounts, otelcolRootMountPoint, otelcolRootMountPoint)
		}

		if !workspace {
			add("receivers.%s.scrapers.filesystem.include_mount_points.mount_points = %v holds no %q, so the workspace mount is not scraped: its free space is what keeps an agent run from filling the disk (PRD #646 M3)",
				otelcolHostmetricsReceiver, mounts, otelcolWorkspaceMountReference)
		}
	}

	// The scraper skips every nodev file system unless it is told otherwise, and the workspace's own mount is one
	// of them: the mount-point filter is what keeps the widened set to the two file systems.
	if got, ok := scraper["include_virtual_filesystems"].(bool); !ok || !got {
		add("receivers.%s.scrapers.filesystem.include_virtual_filesystems = %v, want true: it defaults to false, and the scraper then skips every nodev file system, so the workspace mount - a %s mount - is dropped and its free space never reaches Honeycomb (PRD #646 M3)",
			otelcolHostmetricsReceiver, got, otelcolWorkspaceFSType)
	}

	return findings
}

// otelcolIncludeFindings checks one scraper's include filter: it matches strictly and it includes exactly the names
// M3 allows, so no device or interface name the machine carries reaches Honeycomb.
func otelcolIncludeFindings(scraper map[string]any, name, key, noun string, want []string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	if scraper == nil {
		return findings
	}

	include := otelcolObject(scraper["include"])
	if include == nil {
		add("receivers.%s.scrapers.%s: the scraper includes every %s the VM has, so a name nobody chose reaches Honeycomb (PRD #646 M3 limits the %s scraper to %v)",
			otelcolHostmetricsReceiver, name, noun, name, want)

		return findings
	}

	if got, _ := include["match_type"].(string); got != "strict" {
		add("receivers.%s.scrapers.%s.include.match_type = %q, want \"strict\": a pattern or glob match widens the %s set past the one M3 allows (PRD #646 M3)",
			otelcolHostmetricsReceiver, name, got, noun)
	}

	if names := otelcolSortedStrings(otelcolStrings(include[key])); !slices.Equal(names, want) {
		add("receivers.%s.scrapers.%s.include.%s = %v, want exactly %v: the %s scraper reads the VM's own %s alone (PRD #646 M3)",
			otelcolHostmetricsReceiver, name, key, names, want, name, noun)
	}

	if name == "network" && slices.Contains(otelcolStrings(include[key]), "lo") {
		add("receivers.%s.scrapers.network.include.interfaces includes the loopback interface \"lo\", whose points describe no traffic of the VM: M3 includes %s alone (PRD #646 M3)",
			otelcolHostmetricsReceiver, otelcolMainInterface)
	}

	return findings
}

// otelcolTransformTrimFindings checks one transform processor: it ignores a statement that fails, it deletes
// every name of the trim list, and the fixed host name's other value, in each of the contexts, and it redacts the
// paths the agents' commands carry.
func otelcolTransformTrimFindings(name string, processor map[string]any) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	if mode, _ := processor["error_mode"].(string); mode != "ignore" {
		add("error_mode: the transform processor %q sets error_mode %q, want \"ignore\": a statement it cannot evaluate on an event of another shape then drops the whole batch, or fails it", name, mode)
	}

	statements := otelcolTransformStatements(processor)

	names := slices.Clone(otelcolTrimmedNames)

	for _, attribute := range otelcolResourceAttributes {
		if !slices.Contains(names, attribute.key) {
			names = append(names, attribute.key)
		}
	}

	for _, attribute := range names {
		for _, level := range otelcolTrimContexts {
			for _, list := range level.lists {
				deleted := slices.ContainsFunc(statements[list][level.context], func(statement string) bool {
					return otelcolStatementDeletes(statement, attribute)
				})

				if !deleted {
					add("%s at %s in %s: the transform processor %q holds no %s statement deleting it (a %s-context statement), so an attribute of that name that arrives on a %s reaches Honeycomb (PRD #646 M1.3 deletes it in the resource, scope, span, span-event, data-point and log contexts alike)",
						attribute, level.context, list, name, list, level.context, level.context)
				}
			}
		}
	}

	findings = append(findings, otelcolTransformPathFindings(name, statements)...)
	findings = append(findings, otelcolMountpointLabelFindings(name, statements["metric_statements"]["datapoint"])...)

	return findings
}

// otelcolMountpointLabelFindings checks the two rewrites a data point of the workspace file system gets before it
// is exported, both in the data-point context and in this order: the mount point becomes the fixed label, guarded so
// the root file system's own mount point keeps its "/" and so a data point that carries no mount point at all keeps
// none, and then the device becomes the same label, so the virtiofs mount's own name, which holds the workspace's
// path on the Mac, never reaches Honeycomb (PRD #646 M3 and its Privacy table: the workspace mount's path holds the
// maintainer's user name).
func otelcolMountpointLabelFindings(name string, statements []string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	var (
		mountpointAt  = -1
		label         string
		guarded       bool
		deviceAt      = -1
		deviceLabel   string
		deviceGuarded bool
	)

	for at, statement := range statements {
		call, ok := otelcolCallArguments(statement, "set")
		if !ok || len(call.args) != 2 {
			continue
		}

		switch {
		case otelcolMountpointTarget(call.args[0]):
			if mountpointAt >= 0 {
				continue
			}

			mountpointAt, label, guarded = at, call.args[1], otelcolMountpointGuarded(statement)
		case otelcolDeviceTarget(call.args[0]):
			if deviceAt >= 0 {
				continue
			}

			deviceAt, deviceLabel, deviceGuarded = at, call.args[1], otelcolDeviceGuarded(statement)
		}
	}

	if mountpointAt < 0 {
		add("the workspace mount point: the transform processor %q holds no set(attributes[\"mountpoint\"], ...) statement in the data-point context, so a data point of the workspace file system reaches Honeycomb with the mount's path, and the maintainer's user name in it (PRD #646's Privacy table replaces the workspace mount point by a fixed label)", name)
	} else {
		if label != otelcolWorkspaceMountLabel {
			add("the workspace mount point: the transform processor %q sets the data points' mountpoint attribute to %q, want the fixed label %q: a value taken from the mount point carries the workspace's path with it (PRD #646's Privacy table)",
				name, label, otelcolWorkspaceMountLabel)
		}

		if !guarded {
			add("the workspace mount point: the transform processor %q sets the data points' mountpoint attribute without the guard `where attributes[\"mountpoint\"] != nil and attributes[\"mountpoint\"] != \"/\"`: OTTL reads an attribute a data point does not carry as nil, and `nil != \"/\"` is true, so the unguarded form labels every data point that has no mount point at all - the cpu, memory, load, paging, disk and network points of the hostmetrics receiver, and every metric the agents and the per-run collector send - %q, and the root file system's own free space reads as the workspace's (PRD #646 M3 and its Privacy table)",
				name, otelcolWorkspaceMountLabel)
		}
	}

	switch {
	case deviceAt < 0:
		add("the workspace device label: the transform processor %q holds no set(attributes[\"device\"], %q) statement in the data-point context, so a workspace data point reaches Honeycomb with the virtiofs mount's own name as its device, and that name is the workspace's path on the Mac (PRD #646's Privacy table gives the workspace's points the fixed label)",
			name, otelcolWorkspaceMountLabel)
	case deviceAt >= 0 && deviceLabel != otelcolWorkspaceMountLabel:
		add("the workspace device label: the transform processor %q sets the data points' device attribute to %q, want the fixed label %q: the virtiofs mount's own name carries the workspace's path (PRD #646's Privacy table)",
			name, deviceLabel, otelcolWorkspaceMountLabel)
	case !deviceGuarded:
		add("the workspace device label: the transform processor %q sets the data points' device attribute without the condition `where attributes[\"mountpoint\"] == %q`, so it rewrites the device of every data point, the root file system's and the agents' own points with it (PRD #646 M3)",
			name, otelcolWorkspaceMountLabel)
	case mountpointAt >= 0 && deviceAt < mountpointAt:
		add("the workspace device label: the transform processor %q holds the set(attributes[\"device\"], ...) statement before the mount point label, so it reads a mountpoint the label has not rewritten yet and labels no workspace data point at all: the device label comes after the mount point's (PRD #646 M3)",
			name)
	}

	return findings
}

// The two conditions of the workspace mount point's guard, as OTTL writes them once the statement's spaces are gone:
// the data point carries a mount point at all, and it is not the root file system's. The unguarded form labels every
// point without a mount point, because OTTL reads an absent attribute as nil and `nil != "/"` is true.
const (
	otelcolMountpointNotNil  = `attributes["mountpoint"]!=nil`
	otelcolMountpointNotRoot = `attributes["mountpoint"]!="/"`
)

// otelcolMountpointGuarded reports whether one OTTL statement guards the workspace label with both conditions, joined
// by `and`, in whichever order the statement writes them.
func otelcolMountpointGuarded(statement string) bool {
	_, condition, ok := strings.Cut(otelcolCompactStatement(statement), "where")
	if !ok {
		return false
	}

	condition = strings.ReplaceAll(condition, "attributes.mountpoint", `attributes["mountpoint"]`)

	notNil, notRoot := strings.Index(condition, otelcolMountpointNotNil), strings.Index(condition, otelcolMountpointNotRoot)
	if notNil < 0 || notRoot < 0 {
		return false
	}

	if notNil < notRoot {
		return strings.Contains(condition[notNil+len(otelcolMountpointNotNil):notRoot], "and")
	}

	return strings.Contains(condition[notRoot+len(otelcolMountpointNotRoot):notNil], "and")
}

// otelcolDeviceGuarded reports whether one OTTL statement ties the device label to the data points whose mount point
// the label has already rewritten: `where attributes["mountpoint"] == "workspace"`.
func otelcolDeviceGuarded(statement string) bool {
	_, condition, ok := strings.Cut(otelcolCompactStatement(statement), "where")
	if !ok {
		return false
	}

	condition = strings.ReplaceAll(condition, "attributes.mountpoint", `attributes["mountpoint"]`)

	return strings.Contains(condition, fmt.Sprintf(`attributes["mountpoint"]==%q`, otelcolWorkspaceMountLabel))
}

// otelcolMountpointTarget reports whether one OTTL argument names the data point's mountpoint attribute, in either
// spelling OTTL accepts.
func otelcolMountpointTarget(arg string) bool {
	return otelcolNamesAttribute(arg, "mountpoint")
}

// otelcolDeviceTarget reports whether one OTTL argument names the data point's device attribute, in either spelling
// OTTL accepts.
func otelcolDeviceTarget(arg string) bool {
	return otelcolNamesAttribute(arg, "device")
}

// otelcolNamesAttribute reports whether one OTTL argument names the data point's attribute of that name, in either
// spelling OTTL accepts.
func otelcolNamesAttribute(arg, name string) bool {
	compact := strings.ReplaceAll(arg, " ", "")

	return compact == `attributes["`+name+`"]` || compact == "attributes."+name
}

// otelcolTransformPathFindings checks the transform's backstop for the paths the agents' commands carry: in each
// context a replace_all_patterns on the attributes whose pattern matches a path in both a macOS and a Linux home
// directory and whose replacement drops the user's name with it, in the log context the same redaction of the
// record's body, and in the span context the status message cleared. The whole backstop of a context - every
// redaction its statements hold, applied in the order the Collector applies them - also has to redact the dash form
// Claude Code writes a folder's path in, and to leave a value that holds no path exactly as it is.
func otelcolTransformPathFindings(name string, statements map[string]map[string][]string) []string {
	var findings []string

	add := func(format string, args ...any) {
		findings = append(findings, fmt.Sprintf(format, args...))
	}

	for _, level := range otelcolPathContexts {
		for _, list := range level.lists {
			contextStatements := statements[list][level.context]

			statement, ok := otelcolAttributePathStatement(contextStatements)
			if !ok {
				add("%s at %s in %s: the transform processor %q holds no replace_all_patterns(attributes, \"value\", <pattern>, <replacement>) statement in the %s context, so a path the agent's command carries in an attribute of that context reaches Honeycomb (PRD #646's Privacy section: the agents work in the workspace, and every command line they run holds its absolute path)",
					"a path", level.context, list, name, level.context)

				continue
			}

			for _, problem := range otelcolPathRedactionProblems(statement) {
				add("a path at %s in %s: the substitute command of the transform processor %q %s, so a path in an attribute of that context leaves the VM with the user's name in it (PRD #646's Privacy section)",
					level.context, list, name, problem)
			}

			for _, problem := range otelcolPathBackstopProblems(otelcolAttributePathStatements(contextStatements)) {
				add("a path at %s in %s: the backstop of the transform processor %q %s (PRD #646's Privacy section)",
					level.context, list, name, problem)
			}
		}
	}

	bodyStatements := statements["log_statements"]["log"]

	body, ok := otelcolBodyPathStatement(bodyStatements)
	if !ok {
		add("a path in the log record's body: the transform processor %q holds no replace_pattern(body, <pattern>, <replacement>) statement in the log context, so a path in a log record's body reaches Honeycomb (PRD #646's Privacy section)", name)
	} else {
		for _, problem := range otelcolPathRedactionProblems(body) {
			add("a path in the log record's body: the substitute command of the transform processor %q %s, so a path in a body leaves the VM with the user's name in it (PRD #646's Privacy section)", name, problem)
		}

		for _, problem := range otelcolPathBackstopProblems(otelcolBodyPathStatements(bodyStatements)) {
			add("a path in the log record's body: the backstop of the transform processor %q %s (PRD #646's Privacy section)", name, problem)
		}
	}

	cleared := slices.ContainsFunc(statements["trace_statements"]["span"], func(statement string) bool {
		return strings.Contains(otelcolCompactStatement(statement), `set(status.message,"")`)
	})

	if !cleared {
		add("the span's status message: the transform processor %q holds no set(status.message, \"\") statement in the span context, so the error message a failed span carries, and the path in it, reaches Honeycomb (PRD #646's Privacy section)", name)
	}

	return findings
}

// otelcolAttributesPath is one replace_all_patterns statement of a transform processor: the pattern it matches and
// what it puts in the value's place.
type otelcolAttributesPath struct {
	pattern     string
	replacement string
	// err is the first string argument OTTL cannot unquote: an escape OTTL's parser does not know is a
	// configuration the Collector refuses to load, so the redaction never runs.
	err error
}

// otelcolAttributePathStatements returns every statement of one context that redacts the paths of its attributes: a
// replace_all_patterns call on the attributes with the "value" target, in the order the Collector applies them.
func otelcolAttributePathStatements(statements []string) []otelcolAttributesPath {
	var paths []otelcolAttributesPath

	for _, statement := range statements {
		call, ok := otelcolCallArguments(statement, "replace_all_patterns")
		if !ok || len(call.args) != 4 {
			continue
		}

		if call.args[0] != "attributes" || call.args[1] != "value" {
			continue
		}

		paths = append(paths, otelcolAttributesPath{pattern: call.args[2], replacement: call.args[3], err: call.err})
	}

	return paths
}

// otelcolAttributePathStatement returns the first statement of one context that redacts the paths of its
// attributes: a replace_all_patterns call on the attributes with the "value" target.
func otelcolAttributePathStatement(statements []string) (otelcolAttributesPath, bool) {
	paths := otelcolAttributePathStatements(statements)
	if len(paths) == 0 {
		return otelcolAttributesPath{}, false
	}

	return paths[0], true
}

// otelcolBodyPathStatements returns every statement of the log context that redacts the paths of the record's body:
// a replace_pattern call on body, in the order the Collector applies them.
func otelcolBodyPathStatements(statements []string) []otelcolAttributesPath {
	var paths []otelcolAttributesPath

	for _, statement := range statements {
		call, ok := otelcolCallArguments(statement, "replace_pattern")
		if !ok || len(call.args) != 3 {
			continue
		}

		if call.args[0] != "body" {
			continue
		}

		paths = append(paths, otelcolAttributesPath{pattern: call.args[1], replacement: call.args[2], err: call.err})
	}

	return paths
}

// otelcolBodyPathStatement returns the first statement of the log context that redacts the paths of the record's
// body: a replace_pattern call on body.
func otelcolBodyPathStatement(statements []string) (otelcolAttributesPath, bool) {
	paths := otelcolBodyPathStatements(statements)
	if len(paths) == 0 {
		return otelcolAttributesPath{}, false
	}

	return paths[0], true
}

// otelcolPathRedactionProblems returns what is wrong with one redaction, one message per problem: its string
// arguments have to be literals OTTL unquotes, its pattern has to compile and to cover the whole user's name in a
// path of both home directories the agents work under, and its replacement has to drop that name with the
// directory, so the redacted value may not still hold it.
func otelcolPathRedactionProblems(redaction otelcolAttributesPath) []string {
	if redaction.err != nil {
		return []string{fmt.Sprintf("holds %v, so the Collector refuses to load the configuration and redacts no path at all", redaction.err)}
	}

	pattern, replacement := redaction.pattern, redaction.replacement

	var problems []string

	compiled, err := regexp.Compile(strings.ReplaceAll(pattern, "$$", "$"))
	if err != nil {
		return []string{fmt.Sprintf("matches with the pattern %q, which is no regular expression: %v", pattern, err)}
	}

	// The Collector writes a literal `$` as `$$`, and a replacement names a capture group as `${1}`, so the
	// escape comes off before the replacement is applied.
	applied := strings.ReplaceAll(replacement, "$$", "$")

	for _, sample := range otelcolPathSamples {
		matched := compiled.FindStringIndex(sample.path)
		if matched == nil {
			problems = append(problems, fmt.Sprintf("matches with the pattern %q, which does not match %q: the agents work in a macOS and in a Linux home directory, and a pattern that covers one of them leaves the other's paths in the data",
				pattern, sample.path))

			continue
		}

		// The whole user's name has to go with the directory: a pattern that stops at an `s`, a dot, a hyphen, an
		// underscore or a digit of the name redacts the part before it and leaves the rest of the name in the value.
		nameStart := strings.Index(sample.path, sample.user)
		if nameEnd := nameStart + len(sample.user); matched[0] > nameStart || matched[1] < nameEnd {
			problems = append(problems, fmt.Sprintf("matches with the pattern %q, which stops inside the user's name of %q at %q: a name with an `s`, a dot, a hyphen, an underscore or a digit in it is where a pattern that reads one of them as the end of the name stops, and the rest of the name stays in the value (PRD #646's Privacy section)",
				pattern, sample.path, sample.path[matched[0]:matched[1]]))

			continue
		}

		if redacted := compiled.ReplaceAllString(sample.path, applied); strings.Contains(redacted, sample.user) {
			problems = append(problems, fmt.Sprintf("puts the replacement %q in the value, which redacts %q to %q: that still holds the user's name, and the name is what the path has to lose with the directory (PRD #646's Privacy section)",
				replacement, sample.path, redacted))
		}
	}

	return problems
}

// otelcolAppliedPath is one compilation of a path redaction: the pattern the Collector compiles and the replacement
// it applies, with the `$$` escapes OTTL reads unescaped, so what is applied here is what the Collector applies.
type otelcolAppliedPath struct {
	pattern     *regexp.Regexp
	replacement string
}

// otelcolPathBackstopProblems checks one context's whole backstop - every redaction its statements hold, applied in
// the order the Collector applies them - against the values it has to leave exactly as they are and the
// dash-encoded paths it has to redact, one message per problem.
func otelcolPathBackstopProblems(redactions []otelcolAttributesPath) []string {
	applied := make([]otelcolAppliedPath, 0, len(redactions))

	for _, redaction := range redactions {
		// A redaction OTTL cannot read is no redaction the Collector runs, and the check above names it already.
		if redaction.err != nil {
			continue
		}

		pattern, err := regexp.Compile(strings.ReplaceAll(redaction.pattern, "$$", "$"))
		if err != nil {
			continue
		}

		applied = append(applied, otelcolAppliedPath{pattern: pattern, replacement: strings.ReplaceAll(redaction.replacement, "$$", "$")})
	}

	redact := func(value string) string {
		for _, path := range applied {
			value = path.pattern.ReplaceAllString(value, path.replacement)
		}

		return value
	}

	var problems []string

	for _, sample := range otelcolPathUnchangedSamples {
		if redacted := redact(sample); redacted != sample {
			problems = append(problems, fmt.Sprintf("redacts %q to %q, and a value that holds no home directory has to stay exactly as it is: the exporter's endpoint, the Collector's own path, a folder whose name only starts with `home`, the key file's folder, a model's name and a dotted attribute's name are no paths",
				sample, redacted))
		}
	}

	for _, sample := range otelcolDashPathSamples {
		if redacted := redact(sample.path); strings.Contains(redacted, sample.user) {
			problems = append(problems, fmt.Sprintf("leaves %q in the value, redacting the dash-encoded path %q to %q: Claude Code names a project's folder by turning its slashes into dashes (as in `~/.claude/projects/-Users-alice-agents-x`), so a backstop that reads only the slash form leaves the user's name in the value",
				sample.user, sample.path, redacted))
		}
	}

	return problems
}

// otelcolCall is one OTTL statement's call: the arguments with the string literals unquoted the way OTTL unquotes
// them, and the first literal OTTL's parser would refuse.
type otelcolCall struct {
	args []string
	// err is the first string argument that is no literal OTTL unquotes: OTTL writes a string with Go's own
	// escapes, so a stray `\s` is a configuration the Collector refuses to load.
	err error
}

// otelcolCallArguments returns the call of one OTTL statement, `name(a, "b", "c")` as [a b c], with each string
// argument unquoted as OTTL unquotes it - Go's own string literal syntax, applied after the configuration's JSON
// decoding, so a regular expression the file writes as `\\s` arrives at Go's regexp as `\s` and a literal `$`
// stays `$$` for the replacement's own escapes - and whether the statement is that call at all.
func otelcolCallArguments(statement, function string) (otelcolCall, bool) {
	open := function + "("
	if !strings.HasPrefix(statement, open) {
		return otelcolCall{}, false
	}

	rest := statement[len(open):]

	var (
		args    []string
		current strings.Builder
		quoted  bool
		escaped bool
		depth   int
	)

	for i := 0; i < len(rest); i++ {
		c := rest[i]

		switch {
		case escaped:
			current.WriteByte(c)

			escaped = false
		case quoted && c == '\\':
			current.WriteByte(c)

			escaped = true
		case quoted && c == '"':
			quoted = false

			current.WriteByte(c)
		case quoted:
			current.WriteByte(c)
		case c == '"':
			quoted = true

			current.WriteByte(c)
		case c == '(':
			depth++

			current.WriteByte(c)
		case c == ')':
			if depth == 0 {
				args = append(args, strings.TrimSpace(current.String()))

				return otelcolUnquoteArguments(args), true
			}

			depth--

			current.WriteByte(c)
		case c == ',' && depth == 0:
			args = append(args, strings.TrimSpace(current.String()))

			current.Reset()
		default:
			current.WriteByte(c)
		}
	}

	return otelcolCall{}, false
}

// otelcolUnquoteArguments unquotes the arguments that are one string literal, as OTTL's parser does: Go's own
// string syntax. The first literal Go's syntax refuses is kept as written, quotes and backslashes and all, and
// reported, so the finding names it.
func otelcolUnquoteArguments(args []string) otelcolCall {
	call := otelcolCall{args: args}

	for i, arg := range args {
		if !strings.HasPrefix(arg, `"`) {
			continue
		}

		unquoted, err := strconv.Unquote(arg)
		if err != nil {
			if call.err == nil {
				call.err = fmt.Errorf("the string %s, which no Go string literal spells: %w", arg, err)
			}

			continue
		}

		call.args[i] = unquoted
	}

	return call
}

// otelcolCompactStatement returns a statement without its spaces, so `set(status.message, "")` and
// `set(status.message,"")` read the same.
func otelcolCompactStatement(statement string) string {
	return strings.ReplaceAll(statement, " ", "")
}

// otelcolTransformStatements returns the statements of one transform processor, by the list they are written in
// and then the context they apply to. Both shapes are read: the {context, statements} blocks the statements lists
// hold, and the flat form where a statement names its context itself (`delete_key(span.attributes, "user.email")`).
func otelcolTransformStatements(processor map[string]any) map[string]map[string][]string {
	statements := map[string]map[string][]string{}

	for _, list := range otelcolStatementLists {
		byContext := map[string][]string{}

		for _, entry := range otelcolArray(processor[list]) {
			if statement, ok := entry.(string); ok {
				for _, context := range otelcolStatementContexts(statement) {
					byContext[context] = append(byContext[context], statement)
				}

				continue
			}

			block := otelcolObject(entry)
			context, _ := block["context"].(string)

			byContext[context] = append(byContext[context], otelcolStrings(block["statements"])...)
		}

		statements[list] = byContext
	}

	return statements
}

// otelcolStatementContexts returns the contexts a flat OTTL statement names: `span.attributes`, `spanevent.`,
// `datapoint.` and `log.attributes`, or the same context as the statement's leading word.
func otelcolStatementContexts(statement string) []string {
	var contexts []string

	for _, level := range otelcolTrimContexts {
		if strings.Contains(statement, level.context+".attributes") || strings.HasPrefix(statement, level.context+".") {
			if !slices.Contains(contexts, level.context) {
				contexts = append(contexts, level.context)
			}
		}
	}

	return contexts
}

// otelcolStatementDeletes reports whether one OTTL statement deletes an attribute of that name:
// `delete_key(attributes, "<name>")`, or the same call on the context's own attributes.
func otelcolStatementDeletes(statement, name string) bool {
	if !strings.Contains(statement, "delete_key(") {
		return false
	}

	return strings.Contains(statement, `"`+name+`"`)
}

// otelcolListenAddresses returns every address the Collector's own telemetry would listen on: the values of the
// address, endpoint and host keys anywhere in that object, which is where otelcol's readers spell them.
func otelcolListenAddresses(value any) []string {
	var addresses []string

	switch typed := value.(type) {
	case map[string]any:
		for _, key := range otelcolSortedKeys(typed) {
			if text, ok := typed[key].(string); ok {
				switch key {
				case "address", "endpoint", "host":
					addresses = append(addresses, text)
				}

				continue
			}

			addresses = append(addresses, otelcolListenAddresses(typed[key])...)
		}
	case []any:
		for _, entry := range typed {
			addresses = append(addresses, otelcolListenAddresses(entry)...)
		}
	}

	return addresses
}

// otelcolListenHost returns the host an address listens on: the part before the port when the address names one, and
// the whole address otherwise, as a reader's host key names no port. The comparison is on the whole host, so
// `127.0.0.10`, which a prefix check takes for the loopback, is another address, and `localhost` is one too: the
// name may resolve to `::1` or elsewhere (PRD #646 decision 9).
func otelcolListenHost(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		return host
	}

	return address
}

// otelcolUpsertAction reports whether action sets an attribute, as both the resource processor's upsert and its
// older insert do.
func otelcolUpsertAction(action string) bool {
	return action == "upsert" || action == "insert"
}

// otelcolComponentBase returns a component's type: its name without the instance suffix after the slash.
func otelcolComponentBase(name string) string {
	if at := strings.Index(name, "/"); at >= 0 {
		return name[:at]
	}

	return name
}

// otelcolObject returns value as a JSON object, or nil when it is none.
func otelcolObject(value any) map[string]any {
	object, _ := value.(map[string]any)

	return object
}

// otelcolArray returns value as a JSON array, or nil when it is none.
func otelcolArray(value any) []any {
	list, _ := value.([]any)

	return list
}

// otelcolStrings returns the strings of a JSON array, dropping anything else.
func otelcolStrings(value any) []string {
	var list []string

	for _, entry := range otelcolArray(value) {
		if text, ok := entry.(string); ok {
			list = append(list, text)
		}
	}

	return list
}

// otelcolSortedStrings returns a copy of list in a fixed order, so two lists that hold the same names read the
// same.
func otelcolSortedStrings(list []string) []string {
	sorted := slices.Clone(list)

	slices.Sort(sorted)

	return sorted
}

// otelcolSortedKeys returns an object's keys in a fixed order, so a failure message reads the same twice.
func otelcolSortedKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))

	for key := range object {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	return keys
}

// otelcolSortedSet returns a set's members in a fixed order, as otelcolSortedKeys does for an object.
func otelcolSortedSet(set map[string]struct{}) []string {
	members := make([]string, 0, len(set))

	for member := range set {
		members = append(members, member)
	}

	slices.Sort(members)

	return members
}

// otelcolTestConfig returns a configuration that breaks no rule above: what the cases mutate.
func otelcolTestConfig() map[string]any {
	resourceAttributes := make([]any, 0, len(otelcolTrimmedNames)+len(otelcolResourceAttributes))

	for _, name := range otelcolTrimmedNames {
		resourceAttributes = append(resourceAttributes, map[string]any{"key": name, "action": "delete"})
	}

	for _, attribute := range otelcolResourceAttributes {
		resourceAttributes = append(resourceAttributes, map[string]any{
			"key": attribute.key, "value": attribute.value, "action": "upsert",
		})
	}

	deletions := func() []any {
		var statements []any

		for _, name := range otelcolTrimmedNames {
			statements = append(statements, fmt.Sprintf("delete_key(attributes, %q)", name))
		}

		for _, attribute := range otelcolResourceAttributes {
			statements = append(statements, fmt.Sprintf("delete_key(attributes, %q)", attribute.key))
		}

		return statements
	}

	pipeline := func(receivers ...string) map[string]any {
		if len(receivers) == 0 {
			receivers = []string{"otlp"}
		}

		list := make([]any, 0, len(receivers))
		for _, name := range receivers {
			list = append(list, name)
		}

		return map[string]any{
			"receivers":  list,
			"processors": []any{"memory_limiter", "resource/trim", "transform/trim", "batch"},
			"exporters":  []any{otelcolTestExporterName},
		}
	}

	// The backstop every context of the test configuration holds: the same redaction of the paths in an attribute,
	// in both the slash and the dash form.
	path := otelcolTestPathStatements

	withPath := func(statements []any) []any {
		return append(statements, otelcolTestPathStatements()...)
	}

	bodyPath := func() []any {
		return []any{
			fmt.Sprintf("replace_pattern(body, %q, %q)", otelcolTestPathPattern, otelcolTestPathReplacement),
			fmt.Sprintf("replace_pattern(body, %q, %q)", otelcolTestDashPattern, otelcolTestPathReplacement),
		}
	}

	return map[string]any{
		"receivers": map[string]any{
			"otlp": map[string]any{
				"protocols": map[string]any{
					"http": map[string]any{"endpoint": otelcolListenAddress},
				},
			},
			otelcolHostmetricsReceiver: otelcolTestHostmetrics(),
		},
		"processors": map[string]any{
			"memory_limiter": map[string]any{"check_interval": "5s", "limit_mib": json.Number("400")},
			"resource/trim":  map[string]any{"attributes": resourceAttributes},
			"transform/trim": map[string]any{
				"error_mode": "ignore",
				"trace_statements": []any{
					map[string]any{"context": "resource", "statements": path()},
					map[string]any{"context": "scope", "statements": withPath(deletions())},
					map[string]any{"context": "span", "statements": withPath(append(deletions(), fmt.Sprintf("set(status.message, %q)", "")))},
					map[string]any{"context": "spanevent", "statements": withPath(deletions())},
				},
				"metric_statements": []any{
					map[string]any{"context": "resource", "statements": path()},
					map[string]any{"context": "scope", "statements": withPath(deletions())},
					map[string]any{"context": "datapoint", "statements": withPath(append(deletions(), otelcolTestMountpointLabel()...))},
				},
				"log_statements": []any{
					map[string]any{"context": "resource", "statements": path()},
					map[string]any{"context": "scope", "statements": withPath(deletions())},
					map[string]any{"context": "log", "statements": withPath(append(deletions(), bodyPath()...))},
				},
			},
			"batch": map[string]any{},
		},
		"exporters": map[string]any{
			otelcolTestExporterName: map[string]any{
				"endpoint": otelcolHoneycombEndpoint,
				"headers":  map[string]any{"x-honeycomb-team": otelcolKeyReference},
			},
		},
		"service": map[string]any{
			"telemetry": map[string]any{
				"logs":    map[string]any{"level": "info"},
				"metrics": map[string]any{"level": "none"},
			},
			"pipelines": map[string]any{
				"traces":  pipeline(),
				"metrics": pipeline(otelcolHostmetricsReceiver, "otlp"),
				"logs":    pipeline(),
			},
		},
	}
}

// otelcolTestMountpointLabel returns the data-point statements that label the workspace's mount point and its
// device in the test configuration: the mount point guarded so the root file system keeps its own "/" and a data
// point without a mount point keeps none, and the device tied to the mount point the label has rewritten.
func otelcolTestMountpointLabel() []any {
	return []any{
		fmt.Sprintf("set(attributes[\"mountpoint\"], %q) where attributes[\"mountpoint\"] != nil and attributes[\"mountpoint\"] != \"/\"", otelcolWorkspaceMountLabel),
		fmt.Sprintf("set(attributes[\"device\"], %q) where attributes[\"mountpoint\"] == %q", otelcolWorkspaceMountLabel, otelcolWorkspaceMountLabel),
	}
}

// otelcolTestHostmetrics returns the hostmetrics receiver of the test configuration: one scrape a minute, the
// scrapers M3 names, the root and the workspace file system, the root disk and the VM's main interface.
func otelcolTestHostmetrics() map[string]any {
	scrapers := map[string]any{}

	for _, name := range otelcolHostmetricsScrapers {
		scrapers[name] = map[string]any{}
	}

	scrapers["filesystem"] = map[string]any{
		"include_mount_points": map[string]any{
			"match_type":   "strict",
			"mount_points": []any{otelcolRootMountPoint, otelcolWorkspaceMountReference},
		},
		"include_virtual_filesystems": true,
	}
	scrapers["disk"] = map[string]any{
		"include": map[string]any{
			"match_type": "strict",
			"devices":    []any{otelcolRootDiskDevice},
		},
	}
	scrapers["network"] = map[string]any{
		"include": map[string]any{
			"match_type": "strict",
			"interfaces": []any{otelcolMainInterface},
		},
	}

	return map[string]any{
		"collection_interval": otelcolHostmetricsInterval,
		"scrapers":            scrapers,
	}
}

// otelcolTestClone returns a deep copy of a configuration, so a case's mutation reaches no other case.
func otelcolTestClone(t *testing.T, cfg map[string]any) map[string]any {
	t.Helper()

	clone, err := otelcolDecode(otelcolTestJSON(t, cfg))
	if err != nil {
		t.Fatalf("clone the test configuration: %v", err)
	}

	return clone
}

// otelcolTestJSON renders a configuration as the JSON the checks read, including the raw-text scans.
func otelcolTestJSON(t *testing.T, cfg map[string]any) string {
	t.Helper()

	body, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("render the test configuration: %v", err)
	}

	return string(body)
}

// otelcolTestAt returns the object under path, failing the test when a step of it is missing: a base
// configuration that drifted out from under a case must fail loudly, not pass the case's mutation silently.
func otelcolTestAt(t *testing.T, cfg map[string]any, path ...string) map[string]any {
	t.Helper()

	current := cfg

	for at, key := range path {
		next, ok := current[key].(map[string]any)
		if !ok {
			t.Fatalf("the test configuration holds no object at %s: the case cannot mutate what is not there", strings.Join(path[:at+1], "."))
		}

		current = next
	}

	return current
}

// otelcolTestSetTrim adds or removes one attribute of the resource processor the test configuration names.
func otelcolTestSetTrim(t *testing.T, cfg map[string]any, processor, key string, add bool) {
	t.Helper()

	object := otelcolTestAt(t, cfg, "processors", processor)

	attributes := otelcolArray(object["attributes"])

	kept := make([]any, 0, len(attributes))

	for _, entry := range attributes {
		if otelcolObject(entry)["key"] == key {
			continue
		}

		kept = append(kept, entry)
	}

	if add {
		kept = append(kept, map[string]any{"key": key, "value": "vm-shift2eu", "action": "upsert"})
	}

	object["attributes"] = kept
}

// otelcolTestDropStatements removes the statements deleting name from one context's block of the test
// configuration's transform processor.
func otelcolTestDropStatements(t *testing.T, cfg map[string]any, list, context, name string) {
	t.Helper()

	otelcolTestEditStatements(t, cfg, list, context, func(statement string) (string, bool) {
		if otelcolStatementDeletes(statement, name) {
			return "", false
		}

		return statement, true
	})
}

// otelcolTestDropPathStatements removes the path redactions from one context's block of the test configuration's
// transform processor.
func otelcolTestDropPathStatements(t *testing.T, cfg map[string]any, list, context string) {
	t.Helper()

	otelcolTestEditStatements(t, cfg, list, context, func(statement string) (string, bool) {
		if _, ok := otelcolCallArguments(statement, "replace_all_patterns"); ok {
			return "", false
		}

		return statement, true
	})
}

// otelcolTestSetPathStatement puts statement in place of the first path redaction of one context's block.
func otelcolTestSetPathStatement(t *testing.T, cfg map[string]any, list, context, statement string) {
	t.Helper()

	replaced := false

	otelcolTestEditStatements(t, cfg, list, context, func(text string) (string, bool) {
		if replaced {
			return text, true
		}

		if _, ok := otelcolCallArguments(text, "replace_all_patterns"); !ok {
			return text, true
		}

		replaced = true

		return statement, true
	})
}

// otelcolTestSetGreedyDashPathStatement puts a dash backstop in place of the real one in one context's block: a
// pattern of one dash and any run of non-separators, which covers the dash form and every other dashed word with
// it, so the check that a value holding no home directory stays exactly as it is has something to refuse.
func otelcolTestSetGreedyDashPathStatement(t *testing.T, cfg map[string]any, list, context string) {
	t.Helper()

	otelcolTestEditStatements(t, cfg, list, context, func(statement string) (string, bool) {
		path, ok := otelcolAnyPathStatement(statement)
		if !ok || path.pattern != otelcolTestDashPattern {
			return statement, true
		}

		return fmt.Sprintf("replace_all_patterns(attributes, \"value\", %q, %q)", `-[^/[:space:]]+`, otelcolTestPathReplacement), true
	})
}

// otelcolTestKeepOnlySlashPathStatements drops every backstop statement that is not the slash form from the test
// configuration's transform processor, in all three lists and every context: the configuration then reads a path
// only where Claude Code writes it with slashes.
func otelcolTestKeepOnlySlashPathStatements(t *testing.T, cfg map[string]any) {
	t.Helper()

	transform := otelcolTestAt(t, cfg, "processors", "transform/trim")

	for _, list := range otelcolStatementLists {
		blocks := otelcolArray(transform[list])

		for _, entry := range blocks {
			block := otelcolObject(entry)

			var kept []any

			for _, entry := range otelcolArray(block["statements"]) {
				statement, ok := entry.(string)
				if !ok {
					kept = append(kept, entry)

					continue
				}

				path, isPath := otelcolAnyPathStatement(statement)
				if isPath && path.pattern != otelcolTestPathPattern {
					continue
				}

				kept = append(kept, entry)
			}

			block["statements"] = kept
		}
	}
}

// otelcolAnyPathStatement returns the path redaction one statement is, whether it redacts an attribute's value or a
// log record's body, and whether the statement is one at all.
func otelcolAnyPathStatement(statement string) (otelcolAttributesPath, bool) {
	if call, ok := otelcolCallArguments(statement, "replace_all_patterns"); ok && len(call.args) == 4 && call.args[0] == "attributes" && call.args[1] == "value" {
		return otelcolAttributesPath{pattern: call.args[2], replacement: call.args[3], err: call.err}, true
	}

	if call, ok := otelcolCallArguments(statement, "replace_pattern"); ok && len(call.args) == 3 && call.args[0] == "body" {
		return otelcolAttributesPath{pattern: call.args[1], replacement: call.args[2], err: call.err}, true
	}

	return otelcolAttributesPath{}, false
}

// otelcolTestDropBodyPathStatement removes the redaction of the log record's body.
func otelcolTestDropBodyPathStatement(t *testing.T, cfg map[string]any) {
	t.Helper()

	otelcolTestEditStatements(t, cfg, "log_statements", "log", func(statement string) (string, bool) {
		if _, ok := otelcolCallArguments(statement, "replace_pattern"); ok {
			return "", false
		}

		return statement, true
	})
}

// otelcolTestDropStatusClear removes the statement that clears the span's status message.
func otelcolTestDropStatusClear(t *testing.T, cfg map[string]any) {
	t.Helper()

	otelcolTestEditStatements(t, cfg, "trace_statements", "span", func(statement string) (string, bool) {
		if strings.Contains(otelcolCompactStatement(statement), `set(status.message,"")`) {
			return "", false
		}

		return statement, true
	})
}

// otelcolTestSetMountPoints replaces the mount points of the filesystem scraper's mount-point filter in the test
// configuration, keeping the filter's match type.
func otelcolTestSetMountPoints(t *testing.T, cfg map[string]any, mounts []any) {
	t.Helper()

	otelcolTestAt(t, cfg, "receivers", otelcolHostmetricsReceiver, "scrapers", "filesystem", "include_mount_points")["mount_points"] = mounts
}

// otelcolTestDropDeviceLabel removes the data-point statement that labels the workspace's device.
func otelcolTestDropDeviceLabel(t *testing.T, cfg map[string]any) {
	t.Helper()

	otelcolTestEditStatements(t, cfg, "metric_statements", "datapoint", func(statement string) (string, bool) {
		if otelcolTestSetsAttribute(statement, otelcolDeviceTarget) {
			return "", false
		}

		return statement, true
	})
}

// otelcolTestPutDeviceLabelBeforeMountpoint moves the device label of the test configuration's data-point block
// ahead of the mount point label: the device label then reads a mount point no statement has rewritten, so a check
// that reads the order has something to refuse.
func otelcolTestPutDeviceLabelBeforeMountpoint(t *testing.T, cfg map[string]any) {
	t.Helper()

	transform := otelcolTestAt(t, cfg, "processors", "transform/trim")

	reordered := false

	blocks := make([]any, 0, len(otelcolArray(transform["metric_statements"])))

	for _, entry := range otelcolArray(transform["metric_statements"]) {
		block := otelcolObject(entry)

		if block["context"] != "datapoint" {
			blocks = append(blocks, entry)

			continue
		}

		var device any

		kept := make([]any, 0, len(otelcolArray(block["statements"])))

		for _, statement := range otelcolArray(block["statements"]) {
			text, ok := statement.(string)
			if ok && otelcolTestSetsAttribute(text, otelcolDeviceTarget) {
				device = statement

				continue
			}

			kept = append(kept, statement)
		}

		if device == nil {
			t.Fatalf("the test configuration's data-point block holds no set(attributes[\"device\"], ...) statement: the case cannot reorder what is not there")
		}

		statements := make([]any, 0, len(kept)+1)

		for _, statement := range kept {
			if !reordered {
				if text, ok := statement.(string); ok && otelcolTestSetsAttribute(text, otelcolMountpointTarget) {
					statements = append(statements, device)

					reordered = true
				}
			}

			statements = append(statements, statement)
		}

		block["statements"] = statements
		blocks = append(blocks, entry)
	}

	if !reordered {
		t.Fatalf("the test configuration's data-point block holds no set(attributes[\"mountpoint\"], ...) statement: the case cannot reorder what is not there")
	}

	transform["metric_statements"] = blocks
}

// otelcolTestSetsAttribute reports whether one OTTL statement is a `set` of the attribute the target names.
func otelcolTestSetsAttribute(statement string, target func(string) bool) bool {
	call, ok := otelcolCallArguments(statement, "set")

	return ok && len(call.args) == 2 && target(call.args[0])
}

// otelcolTestSetMountpointLabel puts statement in place of the data-point statement of the test configuration that
// labels the workspace mount point.
func otelcolTestSetMountpointLabel(t *testing.T, cfg map[string]any, statement string) {
	t.Helper()

	replaced := false

	otelcolTestEditStatements(t, cfg, "metric_statements", "datapoint", func(text string) (string, bool) {
		if replaced {
			return text, true
		}

		call, ok := otelcolCallArguments(text, "set")
		if !ok || len(call.args) != 2 || !otelcolMountpointTarget(call.args[0]) {
			return text, true
		}

		replaced = true

		return statement, true
	})
}

// otelcolTestEditStatements rewrites the statements of one context's block in one list of the test configuration's
// transform processor: edit returns the statement to write and whether to keep it at all.
func otelcolTestEditStatements(t *testing.T, cfg map[string]any, list, context string, edit func(string) (string, bool)) {
	t.Helper()

	transform := otelcolTestAt(t, cfg, "processors", "transform/trim")

	blocks := otelcolArray(transform[list])
	edited := make([]any, 0, len(blocks))
	found := false

	for _, entry := range blocks {
		block := otelcolObject(entry)

		if block["context"] != context {
			edited = append(edited, entry)

			continue
		}

		found = true

		var kept []any

		for _, entry := range otelcolArray(block["statements"]) {
			statement, ok := entry.(string)
			if !ok {
				kept = append(kept, entry)

				continue
			}

			next, keep := edit(statement)
			if keep {
				kept = append(kept, next)
			}
		}

		block["statements"] = kept
		edited = append(edited, block)
	}

	if !found {
		t.Fatalf("the test configuration holds no %s block in %s: the case cannot mutate what is not there", context, list)
	}

	transform[list] = edited
}
