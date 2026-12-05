package main

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// This file holds the generator's own rules for the call wrapper a source's
// script writes in front of the step calls it covers (GCP's api_read, issue
// #871): which calls are wrapped and with which API, which guide shapes the
// generator refuses because a wrapper in front of the call could not cover it,
// and the command groups the GCP wrapper names an API for. It is an internal
// test (package main) because callWrapper, wrapCalls, markStatement and
// gcpGroupServices are unexported.

// TestMarkStatement holds the wrapping markStatement writes to the guide's own
// calls: every call of the CLI in command position, a statement's first word,
// after then, do, else, ;, | or a line break inside a compound command, and a
// substitution's first, gets the wrapper's name and the API its command group
// needs; an assigned substitution opens with in_assignment first, so bash 3.2's
// ERR trap marks nothing inside it; the calls the wrapper leaves bare, the
// Cloud Asset listing the inventory is built on, and every call of a source
// with no wrapper stay as the guide writes them (issue #871).
func TestMarkStatement(t *testing.T) {
	t.Parallel()

	wrapper := gcpWrapper()

	tests := []struct {
		name    string
		wrapper *callWrapper
		lines   []string
		want    []string
	}{{
		name:    "a call in command position names its API",
		wrapper: wrapper,
		lines:   []string{`gcloud compute disks list --project="$project"`},
		want:    []string{`api_read compute.googleapis.com gcloud compute disks list --project="$project"`},
	}, {
		// The generated script's dns record-sets call: the substitution opens
		// with in_assignment and the wrapper follows it, so the wrapper runs the
		// bare call at run time and the trap still ignores a failure inside it.
		name:    "an assigned substitution opens with in_assignment, then the wrapper",
		wrapper: wrapper,
		lines:   []string{`if routed_types=$(gcloud dns record-sets list --zone="$zone" --format='value(type)'); then`},
		want:    []string{`if routed_types=$(in_assignment; api_read dns.googleapis.com gcloud dns record-sets list --zone="$zone" --format='value(type)'); then`},
	}, {
		// A ; at a statement's top level is refused long before this, so the only
		// ; the generator reads is inside a compound command, where the next word
		// is in command position too.
		name:    "a call after a ; inside a compound command is wrapped",
		wrapper: wrapper,
		lines:   []string{`if has file.googleapis.com/Instance; then zone=one; gcloud filestore instances list --location=one; fi`},
		want:    []string{`if has file.googleapis.com/Instance; then zone=one; api_read file.googleapis.com gcloud filestore instances list --location=one; fi`},
	}, {
		name:    "a call after a pipeline's | is wrapped",
		wrapper: wrapper,
		lines:   []string{`jq -r '.name' "$out/assets.json" | gcloud compute disks list`},
		want:    []string{`jq -r '.name' "$out/assets.json" | api_read compute.googleapis.com gcloud compute disks list`},
	}, {
		name:    "a call after then is wrapped",
		wrapper: wrapper,
		lines:   []string{`if has file.googleapis.com/Instance; then gcloud filestore instances list; fi`},
		want:    []string{`if has file.googleapis.com/Instance; then api_read file.googleapis.com gcloud filestore instances list; fi`},
	}, {
		name:    "a call after do is wrapped",
		wrapper: wrapper,
		lines:   []string{`for zone in one; do gcloud dns record-sets list --zone="$zone"; done`},
		want:    []string{`for zone in one; do api_read dns.googleapis.com gcloud dns record-sets list --zone="$zone"; done`},
	}, {
		name:    "a call after else is wrapped",
		wrapper: wrapper,
		lines:   []string{`if has x; then echo '[]'; else gcloud sql instances list; fi`},
		want:    []string{`if has x; then echo '[]'; else api_read sqladmin.googleapis.com gcloud sql instances list; fi`},
	}, {
		// The inventory is built on the Cloud Asset listing, so its failure must
		// fail the step: it is the one call left bare.
		name:    "the Cloud Asset listing is left bare",
		wrapper: wrapper,
		lines:   []string{`gcloud asset search-all-resources --format=json > "$out/assets.json"`},
		want:    []string{`gcloud asset search-all-resources --format=json > "$out/assets.json"`},
	}, {
		name:    "a call on a statement's later line is wrapped on that line",
		wrapper: wrapper,
		lines:   []string{`gcloud compute disks list \`, `  --project="$project" > "$out/disks.json"`},
		want:    []string{`api_read compute.googleapis.com gcloud compute disks list \`, `  --project="$project" > "$out/disks.json"`},
	}, {
		// AWS and Azure have no wrapper: their scripts' calls stay as the guide
		// writes them.
		name:    "no wrapper leaves the guide's call as it is",
		wrapper: nil,
		lines:   []string{`gcloud compute disks list --project="$project"`},
		want:    []string{`gcloud compute disks list --project="$project"`},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := markStatement(tc.lines, tc.wrapper)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("markStatement(%q) marked (-want +got):\n%s", tc.lines, diff)
			}
		})
	}
}

// TestWrapCalls holds the generator's refusal to wrap a guide shape it cannot
// cover: a step whose CLI stands outside command position, where no wrapper in
// front of it could catch the call's failure; a step's call whose command group
// the wrapper names no API for, the one on the next line after a \ included,
// since the service to write is not on the call's line; and a helper function
// that calls the CLI at all, which no step's wrapper reaches. Every refusal
// names the guide's heading and what it refused. A step it accepts gets the
// wrapper, which writeStepFunctions then writes in front of its calls
// (issue #871).
func TestWrapCalls(t *testing.T) {
	t.Parallel()

	const heading = "Collect from GCP"

	stepNamed := func(lines ...string) []step {
		return []step{{number: 1, name: "Writes the list.", body: []statement{{lines: lines}}}}
	}

	tests := []struct {
		name        string
		steps       []step
		definitions []definition
		// holds are the texts the refusal must name; empty means it is accepted.
		holds []string
	}{{
		name:  "a step's call of a group the wrapper names an API for is accepted",
		steps: stepNamed(`gcloud compute disks list --project="$project" > "$out/disks.json"`),
	}, {
		name:  "the Cloud Asset listing is accepted bare",
		steps: stepNamed(`gcloud asset search-all-resources --format=json > "$out/assets.json"`),
	}, {
		name:  "a call the program xargs runs is refused, outside command position",
		steps: stepNamed(`jq -r '.[].name' "$out/assets.json" | xargs gcloud compute disks describe`),
		holds: []string{heading, "Writes the list.", "outside command position"},
	}, {
		name:  "a call of a group the wrapper names no API for is refused",
		steps: stepNamed(`gcloud spanner instances list --project="$project"`),
		holds: []string{heading, "Writes the list.", `"spanner"`, "names no API"},
	}, {
		// A group on the next line, where a \ continuation put it: the generator
		// reads one line to find the service it must write, so it refuses the
		// shape instead of wrapping the call with no API.
		name:  "a call whose group a continuation moves to the next line is refused",
		steps: stepNamed(`gcloud \`, `  compute disks list --project="$project"`),
		holds: []string{heading, "Writes the list.", "names no API"},
	}, {
		name: "a helper function calling the CLI is refused",
		definitions: []definition{{body: []statement{{
			lines: []string{`has() {`, `  gcloud compute disks list > /dev/null`, `}`},
		}}}},
		holds: []string{heading, "defines a function calling gcloud"},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			wrapper := gcpWrapper()
			steps := tc.steps

			err := wrapCalls(heading, wrapper, steps, tc.definitions)

			if len(tc.holds) > 0 {
				if err == nil {
					t.Fatalf("wrapCalls(%v) = nil, want a refusal naming %q", steps, tc.holds)
				}

				for _, want := range tc.holds {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("wrapCalls(%v) refused with %q, want the refusal to name %q", steps, err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("wrapCalls(%v): %v", steps, err)
			}

			for i := range steps {
				if steps[i].wrapper != wrapper {
					t.Errorf("wrapCalls(%v) left step %d without the wrapper, so writeStepFunctions would write no %s in front of its calls", steps, i+1, wrapper.name)
				}
			}
		})
	}
}

// TestCommandGroup holds commandGroup to the word it reads: the call's first
// word after the CLI's on its own line, and "" at the line's end, so a call
// whose command group a \ continuation moved to the next line is wrapped only
// with what names no API, which wrapCalls refuses (issue #871).
func TestCommandGroup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rest string
		want string
	}{
		{name: "the first word after the CLI", rest: ` compute disks list`, want: "compute"},
		{name: "a leading tab is no part of it", rest: "\tcompute disks list", want: "compute"},
		{name: "the only word", rest: " compute", want: "compute"},
		{name: "the line ends after the CLI", rest: "", want: ""},
		{name: "the line ends after the CLI's spaces", rest: "   ", want: ""},
		{name: "a continuation is a word of its own", rest: ` \`, want: `\`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := commandGroup(tc.rest); got != tc.want {
				t.Errorf("commandGroup(%q) = %q, want %q", tc.rest, got, tc.want)
			}
		})
	}
}

// TestWrapperService holds the wrapper to the API it names for a call, from the
// call's command group alone, and to naming none for a group the table lacks:
// the generator writes the service it gets between the wrapper's name and the
// call, and wrapCalls refuses a call whose group it gets none for (issue
// #871).
func TestWrapperService(t *testing.T) {
	t.Parallel()

	wrapper := gcpWrapper()

	tests := []struct {
		name        string
		rest        string
		wantService string
		wantOK      bool
	}{
		{name: "a group the table names", rest: ` compute disks list`, wantService: "compute.googleapis.com", wantOK: true},
		{name: "a group whose API's name is not its own", rest: ` sql instances list`, wantService: "sqladmin.googleapis.com", wantOK: true},
		{name: "a group the table lacks", rest: ` spanner instances list`, wantService: "", wantOK: false},
		{name: "the bare Cloud Asset listing, which the table lacks too", rest: ` asset search-all-resources`, wantService: "", wantOK: false},
		{name: "the line ends after the CLI", rest: "", wantService: "", wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotService, gotOK := wrapper.service(tc.rest)
			if gotService != tc.wantService || gotOK != tc.wantOK {
				t.Errorf("service(%q) = %q, %t, want %q, %t", tc.rest, gotService, gotOK, tc.wantService, tc.wantOK)
			}
		})
	}
}

// TestGCPWrapper holds the GCP wrapper to its parts: the CLI whose calls it
// covers, the script function it names, the one call left bare, the Cloud Asset
// listing the inventory is built on, and the command-group table it takes its
// services from (issue #871).
func TestGCPWrapper(t *testing.T) {
	t.Parallel()

	wrapper := gcpWrapper()

	if wrapper.cli != "gcloud" {
		t.Errorf("gcpWrapper().cli = %q, want %q: the wrapper covers the gcloud CLI's calls", wrapper.cli, "gcloud")
	}

	if wrapper.name != "api_read" {
		t.Errorf("gcpWrapper().name = %q, want %q: the GCP script's call-helper is api_read", wrapper.name, "api_read")
	}

	if diff := cmp.Diff([]string{"asset search-all-resources"}, wrapper.bare); diff != "" {
		t.Errorf("gcpWrapper().bare (-want +got):\n%s", diff)
	}

	if diff := cmp.Diff(gcpGroupServices(), wrapper.services); diff != "" {
		t.Errorf("gcpWrapper().services (-want +got):\n%s", diff)
	}
}

// TestGCPGroupServices pins the command groups whose calls the GCP wrapper
// wraps to the service name of the API each needs (issue #871): a step's call
// of a group not here is refused, so the table is exactly the groups the
// script wraps, each API's name spelled as the not enabled answer spells it,
// <name>.googleapis.com.
func TestGCPGroupServices(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		"artifacts":     "artifactregistry.googleapis.com",
		"compute":       "compute.googleapis.com",
		"container":     "container.googleapis.com",
		"dns":           "dns.googleapis.com",
		"filestore":     "file.googleapis.com",
		"functions":     "cloudfunctions.googleapis.com",
		"managed-kafka": "managedkafka.googleapis.com",
		"memorystore":   "memorystore.googleapis.com",
		"pubsub":        "pubsub.googleapis.com",
		"redis":         "redis.googleapis.com",
		"sql":           "sqladmin.googleapis.com",
		"storage":       "storage.googleapis.com",
	}

	if diff := cmp.Diff(want, gcpGroupServices()); diff != "" {
		t.Errorf("gcpGroupServices() (-want +got):\n%s", diff)
	}
}
