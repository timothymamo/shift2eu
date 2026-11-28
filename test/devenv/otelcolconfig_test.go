// Pins the trim of PRD #646 milestone 1 (M1.3) in the Collector's configuration, dev/otelcol.yaml
// (issue #646): the receiver listens on 127.0.0.1:4318 only, nothing else listens, no debug or logging
// exporter leaks the key to the journal, the one exporter is the EU Honeycomb endpoint with the key read from
// the Collector's own environment, and every attribute the Privacy table drops is dropped at every level it can
// arrive at - the resource, the span, the span event, the metric data point and the log record.
//
// The file is a JSON document, which is valid YAML, so the tests decode it with encoding/json and check its
// structure, never its text (except the two scans the raw text alone can make: how often the header and the
// variable's name appear). The checks are proven to bite by a table of small configurations that must fail.
package devenv_test

import (
	"encoding/json"
	"fmt"
	"slices"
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
)

// otelcolTrimmedNames is the trim list of PRD #646's Privacy section: what must not leave the VM, whatever
// level it arrives at.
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
}

// otelcolTrimContexts is where an attribute can arrive at besides the resource: the transform processor's
// statement lists, by the context each list holds, and the context's name for a failure message.
var otelcolTrimContexts = []struct {
	context string
	list    string
}{
	{context: "span", list: "trace_statements"},
	{context: "spanevent", list: "trace_statements"},
	{context: "datapoint", list: "metric_statements"},
	{context: "log", list: "log_statements"},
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
		t.Errorf("%s: %s (PRD #646 M1.3 and M1.4: the Collector listens on 127.0.0.1 only, exports to Honeycomb's EU region alone, and drops what the Privacy table drops at every level an attribute can arrive at)", otelcolConfigPath, finding)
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
			name: "a second receiver",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "receivers")["hostmetrics"] = map[string]any{"collection_interval": "60s"}
			},
			want: "hostmetrics",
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
			name: "a header with a literal value",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters", "otlphttp/honeycomb")["headers"] = map[string]any{"x-honeycomb-team": "hcaik_" + "0000"}
			},
			want: "x-honeycomb-team",
		},
		{
			name: "the key written out instead of read from the environment file",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters", "otlphttp/honeycomb")["headers"] = map[string]any{"x-honeycomb-team": "${HONEYCOMB_API_KEY}"}
			},
			want: "HONEYCOMB_API_KEY",
		},
		{
			name: "the US endpoint",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "exporters", "otlphttp/honeycomb")["endpoint"] = "https://api.honeycomb.io"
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
			name: "a log level below info",
			mutate: func(t *testing.T, cfg map[string]any) {
				t.Helper()

				otelcolTestAt(t, cfg, "service", "telemetry", "logs")["level"] = "debug"
			},
			want: "service.telemetry.logs.level",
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
			if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, tc.want) }) {
				t.Errorf("otelcolConfigFindings holds no finding with %q for a configuration with %s, so the check that rule exists for does not bite (PRD #646 M1.3):\n%s",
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
		if name != "otlp" {
			add("receivers.%s: M1 receives otlp alone, so the Collector takes what the deck, the agents and dot-agent-deck-collector send and nothing else (hostmetrics arrives with M3)", name)
		}
	}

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

	if telemetry := otelcolObject(service["telemetry"]); telemetry != nil {
		if metrics := otelcolObject(telemetry["metrics"]); metrics != nil {
			if level, _ := metrics["level"].(string); level != "none" {
				addresses := otelcolListenAddresses(metrics)
				if len(addresses) == 0 {
					add("service.telemetry.metrics: it names neither level: none nor a reader, so the Collector serves its own metrics on the default localhost:8888 endpoint; M1 switches them off or keeps them on the loopback")
				}

				for _, address := range addresses {
					if !strings.HasPrefix(address, "127.0.0.1") && address != "localhost" {
						add("service.telemetry.metrics listens on %q: the Collector's own metrics stay on 127.0.0.1 only", address)
					}
				}
			}
		}

		if level, _ := otelcolObject(telemetry["logs"])["level"].(string); strings.EqualFold(level, "debug") {
			add("service.telemetry.logs.level = %q: a level below info lets the Collector write its resolved configuration, the exporter's headers among them, to the journal, which the runbook's check reads", level)
		}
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
		default:
			add("exporters.%s: M1 exports through otlphttp alone, so Honeycomb is the only place the data goes", name)
		}
	}

	otlphttp := map[string]any{}

	for _, name := range otelcolSortedKeys(exporters) {
		if otelcolComponentBase(name) == "otlphttp" {
			otlphttp[name] = exporters[name]
		}
	}

	if len(otlphttp) == 0 {
		add("exporters: the configuration holds no otlphttp exporter, so nothing reaches Honeycomb")
	}

	for _, name := range otelcolSortedKeys(otlphttp) {
		exporter := otelcolObject(otlphttp[name])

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

		if receivers := otelcolStrings(pipeline["receivers"]); !slices.Equal(receivers, []string{"otlp"}) {
			add("service.pipelines.%s.receivers = %v, want [otlp]: M1 has one receiver, and a pipeline that reads another reads nothing that runs", signal, receivers)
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

		for _, name := range exported {
			if otelcolComponentBase(name) != "otlphttp" {
				add("service.pipelines.%s.exporters = %v: the pipeline exports through the otlphttp exporter alone, so Honeycomb is the only place the data goes", signal, exported)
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

// otelcolTransformTrimFindings checks one transform processor: it ignores a statement that fails, and it deletes
// every name of the trim list, and the fixed host name's other value, in each of the four contexts.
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
			deleted := slices.ContainsFunc(statements[level.context], func(statement string) bool {
				return otelcolStatementDeletes(statement, attribute)
			})

			if !deleted {
				add("%s at %s: the transform processor %q holds no %s statement deleting it, so an attribute of that name that arrives on a %s reaches Honeycomb (PRD #646 M1.3 deletes it in the span, span-event, data-point and log contexts alike)",
					attribute, level.context, name, level.list, level.context)
			}
		}
	}

	return findings
}

// otelcolTransformStatements returns the statements of one transform processor, keyed by the context each
// applies to. Both shapes are read: the {context, statements} blocks the statements lists hold, and the flat form
// where a statement names its context itself (`delete_key(span.attributes, "user.email")`).
func otelcolTransformStatements(processor map[string]any) map[string][]string {
	statements := map[string][]string{}

	for _, level := range otelcolTrimContexts {
		for _, entry := range otelcolArray(processor[level.list]) {
			if statement, ok := entry.(string); ok {
				for _, context := range otelcolStatementContexts(statement) {
					statements[context] = append(statements[context], statement)
				}

				continue
			}

			block := otelcolObject(entry)
			context, _ := block["context"].(string)

			statements[context] = append(statements[context], otelcolStrings(block["statements"])...)
		}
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

	pipeline := func() map[string]any {
		return map[string]any{
			"receivers":  []any{"otlp"},
			"processors": []any{"memory_limiter", "resource/trim", "transform/trim", "batch"},
			"exporters":  []any{"otlphttp/honeycomb"},
		}
	}

	return map[string]any{
		"receivers": map[string]any{
			"otlp": map[string]any{
				"protocols": map[string]any{
					"http": map[string]any{"endpoint": otelcolListenAddress},
				},
			},
		},
		"processors": map[string]any{
			"memory_limiter": map[string]any{"check_interval": "5s", "limit_mib": json.Number("400")},
			"resource/trim":  map[string]any{"attributes": resourceAttributes},
			"transform/trim": map[string]any{
				"error_mode": "ignore",
				"trace_statements": []any{
					map[string]any{"context": "span", "statements": deletions()},
					map[string]any{"context": "spanevent", "statements": deletions()},
				},
				"metric_statements": []any{
					map[string]any{"context": "datapoint", "statements": deletions()},
				},
				"log_statements": []any{
					map[string]any{"context": "log", "statements": deletions()},
				},
			},
			"batch": map[string]any{},
		},
		"exporters": map[string]any{
			"otlphttp/honeycomb": map[string]any{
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
				"metrics": pipeline(),
				"logs":    pipeline(),
			},
		},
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

	transform := otelcolTestAt(t, cfg, "processors", "transform/trim")

	blocks := otelcolArray(transform[list])

	dropped := make([]any, 0, len(blocks))

	for _, entry := range blocks {
		block := otelcolObject(entry)

		if block["context"] != context {
			dropped = append(dropped, entry)

			continue
		}

		var kept []any

		for _, statement := range otelcolArray(block["statements"]) {
			text, ok := statement.(string)
			if ok && otelcolStatementDeletes(text, name) {
				continue
			}

			kept = append(kept, statement)
		}

		block["statements"] = kept
		dropped = append(dropped, block)
	}

	transform[list] = dropped
}
