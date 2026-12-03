package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// This file holds the script builder's own rules (PRD #828 decision 3, ADR
// 0056): how a command's statements become steps, how a program is embedded,
// how a name is quoted, and that the generator's own help is no usage error. It
// is an internal test (package main) because collectSteps, step, embedProgram
// and shellQuote are unexported.

// collectStepsWithoutPanic calls collectSteps and turns a panic into the test
// failure the acceptance criterion asks for: a shape the generator cannot read
// is refused, naming the heading, not a panic (N9).
func collectStepsWithoutPanic(t *testing.T, heading, cli string, commands []string) (steps []step, err error) {
	t.Helper()

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("collectSteps(%q) panicked (%v), want a refusal naming the heading %q: a guide shape the generator cannot read fails the generation (PRD #828 decision 3, ADR 0056)",
				commands, recovered, heading)
		}
	}()

	return collectSteps(heading, cli, commands)
}

// TestCollectSteps holds the step builder to its naming rules: a statement that
// starts with the CLI after the first opens a step, a command's comment names
// only its first step, and a step without a comment is named by the first file
// it writes under $out, or refused when it names none.
func TestCollectSteps(t *testing.T) {
	t.Parallel()

	const heading = "Collect from AWS"

	tests := []struct {
		name     string
		commands []string
		want     []step
		holds    []string
	}{{
		name: "a statement starting with the CLI after the first opens a step",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
aws ec2 describe-instances > "$out/instances.json"`},
		want: []step{
			{
				number: 1,
				name:   "volumes.json",
				body:   []statement{{lines: []string{`aws ec2 describe-volumes > "$out/volumes.json"`}}},
			},
			{
				number: 2,
				name:   "instances.json",
				body:   []statement{{lines: []string{`aws ec2 describe-instances > "$out/instances.json"`}}},
			},
		},
	}, {
		name: "a statement that does not start with the CLI stays with its step",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
jq . "$out/volumes.json" > "$out/volumes-done.json"`},
		want: []step{{
			number: 1,
			name:   "volumes.json",
			body: []statement{
				{lines: []string{`aws ec2 describe-volumes > "$out/volumes.json"`}},
				{lines: []string{`jq . "$out/volumes.json" > "$out/volumes-done.json"`}},
			},
		}},
	}, {
		name: "a command's comment names only its first step",
		commands: []string{`# Writes the volumes and the instances.
aws ec2 describe-volumes > "$out/volumes.json"
aws ec2 describe-instances > "$out/instances.json"`},
		want: []step{
			{
				number:  1,
				name:    "Writes the volumes and the instances.",
				comment: []string{"# Writes the volumes and the instances."},
				body:    []statement{{lines: []string{`aws ec2 describe-volumes > "$out/volumes.json"`}}},
			},
			{
				number: 2,
				name:   "instances.json",
				body:   []statement{{lines: []string{`aws ec2 describe-instances > "$out/instances.json"`}}},
			},
		},
	}, {
		name:     "a step without a comment is named by the first file it writes under $out",
		commands: []string{`aws eks list-clusters --output json | jq -r '.clusters[]' > "$out/eks.json"`},
		want: []step{{
			number: 1,
			name:   "eks.json",
			body:   []statement{{lines: []string{`aws eks list-clusters --output json | jq -r '.clusters[]' > "$out/eks.json"`}}},
		}},
	}, {
		name:     "a step with no comment and no file under $out is refused, naming the heading",
		commands: []string{`aws ec2 describe-volumes`},
		holds:    []string{heading, "no comment and names no file"},
	}, {
		// local, export, declare, readonly and typeset keep a command
		// substitution's failure out of the statement's status where the guide
		// checks it, so the generator runs no `local x=$(...)` / `export x=$(...)`
		// the fix of issue #848 cannot mark: it refuses the shape and says why
		// (S1, ADR 0056).
		name: "a substitution assigned through local is refused, naming why",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
local count=$(aws ec2 describe-volumes --output json)`},
		holds: []string{heading, "local", "status"},
	}, {
		name: "a substitution assigned through export is refused, naming why",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
export count=$(aws ec2 describe-volumes --output json)`},
		holds: []string{heading, "export", "status"},
	}, {
		// A declaration command's option words and its later assignment words are
		// part of the same declaration: the substitution is still assigned through
		// the builtin, whose own status hides its failure, so the generator refuses
		// it wherever in the command it stands (reviewer 5, round 2).
		name: "a substitution assigned after a declaration command's option word is refused, naming why",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
local -a count=$(aws ec2 describe-volumes --output json)`},
		holds: []string{heading, "local", "status"},
	}, {
		name: "a substitution assigned after a declaration command's option word and its name is refused, naming why",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
export -n count=$(aws ec2 describe-volumes --output json)`},
		holds: []string{heading, "export", "status"},
	}, {
		name: "a substitution assigned to a declaration command's second name is refused, naming why",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
local count=1 total=$(aws ec2 describe-volumes --output json)`},
		holds: []string{heading, "local", "status"},
	}, {
		name: "a substitution assigned through declare with a readonly option is refused, naming why",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
declare -r count=$(aws ec2 describe-volumes --output json)`},
		holds: []string{heading, "declare", "status"},
	}, {
		name:     "a command of only a comment is refused, naming the heading, not panicking",
		commands: []string{`# nothing but a comment`},
		holds:    []string{heading},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := collectStepsWithoutPanic(t, heading, "aws", tc.commands)

			if len(tc.holds) > 0 {
				if err == nil {
					t.Fatalf("collectSteps(%q) = %v, want a refusal naming %q: a shape the generator cannot name fails the generation", tc.commands, got, tc.holds)
				}

				for _, want := range tc.holds {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("collectSteps(%q) refused with %q, want the refusal to name %q", tc.commands, err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("collectSteps(%q): %v", tc.commands, err)
			}

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(statement{}, step{})); diff != "" {
				t.Errorf("collectSteps(%q) made steps (-want +got):\n%s", tc.commands, diff)
			}
		})
	}
}

// TestWriteStepFunctions holds the step functions the generator writes to the
// shapes ADR 0056 asks for (issue #848): a step's statements stand one after the
// other, never chained with &&, so run_step's ERR trap sees a failure at the
// step's own level; a command substitution a statement assigns to a variable at
// the start of a command opens with in_assignment, so a failure inside it is not
// marked under bash 3.2 too, while one an argument holds, or one inside single
// quotes the guide writes for the CLI, is left as the guide writes it; and a loop
// that stands as a statement of its own runs in a subshell whose own status is
// thrown away by a `:` line before its ), so a failed call in it marks the step
// and the loop goes on, and the step's later statements still run, while a
// pipeline's loop, which already runs in the pipeline's subshell, is not wrapped
// again.
func TestWriteStepFunctions(t *testing.T) {
	t.Parallel()

	const heading = "Collect from AWS"

	tests := []struct {
		name     string
		commands []string
		want     string
	}{{
		name: "an assigned substitution opens with in_assignment",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
count=$(aws ec2 describe-volumes --output json | jq 'length')`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
count=$(in_assignment; aws ec2 describe-volumes --output json | jq 'length')
}
`,
	}, {
		name: "an assigned substitution inside double quotes opens with in_assignment",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
volumes="$(aws ec2 describe-volumes --output json)"`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
volumes="$(in_assignment; aws ec2 describe-volumes --output json)"
}
`,
	}, {
		// An argument's substitution is no assignment: echo and the CLI's own
		// arguments start no assignment, so the trap still marks a failure there
		// at the step's own level (S1, issue #848).
		name: "a substitution an argument holds is left as the guide writes it",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
echo a=$(aws ec2 describe-volumes --output json --query 'length(Volumes)')`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
echo a=$(aws ec2 describe-volumes --output json --query 'length(Volumes)')
}
`,
	}, {
		// A single-quoted word is the CLI's own text, not the shell's: the $(
		// inside it runs nothing, so marking it would put in_assignment into what
		// the CLI reads, and the trap has no substitution there to see (S1).
		name: "a substitution inside single quotes is left as the guide writes it",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
jq 'map(.Size) | "total GiB=$(add)"' "$out/volumes.json" > "$out/volumes-size.txt"`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
jq 'map(.Size) | "total GiB=$(add)"' "$out/volumes.json" > "$out/volumes-size.txt"
}
`,
	}, {
		// The guide handles this substitution's failure itself, and bash 3.2 runs
		// the inherited ERR trap inside it even then: the assignment is in command
		// position after the if's !, so it opens with in_assignment (issue #848).
		name: "a substitution assigned after ! opens with in_assignment",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
if ! count=$(aws ec2 describe-volumes --output json | jq 'length'); then
  echo "counting the volumes failed" >&2
fi`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
if ! count=$(in_assignment; aws ec2 describe-volumes --output json | jq 'length'); then
  echo "counting the volumes failed" >&2
fi
}
`,
	}, {
		// An assignment after ; starts a command of its own, so the second one is
		// in command position too and opens with in_assignment (S1).
		name: "a substitution assigned after ; opens with in_assignment",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
while read -r id; do
  count=1; total=$(aws ec2 describe-volumes --output json --query 'length(Volumes)')
done`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
# In a subshell of its own, so a failed call in the loop marks the step and the
# loop goes on (run_step). Its closing : keeps the loop's status from ending the
# step.
(
while read -r id; do
  count=1; total=$(in_assignment; aws ec2 describe-volumes --output json --query 'length(Volumes)')
done
:
)
}
`,
	}, {
		name: "an arithmetic expansion is no command substitution and is left as the guide writes it",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
count=$(( 64 * 1024 ))`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
count=$(( 64 * 1024 ))
}
`,
	}, {
		name: "a substitution a statement does not assign is left as the guide writes it",
		commands: []string{`for region in $(aws ec2 describe-regions --query 'Regions[].RegionName' --output text); do
  echo "$region" >> "$out/regions.txt"
done`},
		want: `
# Writes regions.txt.
step_1() {
# In a subshell of its own, so a failed call in the loop marks the step and the
# loop goes on (run_step). Its closing : keeps the loop's status from ending the
# step.
(
for region in $(aws ec2 describe-regions --query 'Regions[].RegionName' --output text); do
  echo "$region" >> "$out/regions.txt"
done
:
)
}
`,
	}, {
		name: "a step's statements are not joined with &&",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
jq . "$out/volumes.json" > "$out/volumes-done.json"
aws ec2 describe-instances > "$out/instances.json"`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
jq . "$out/volumes.json" > "$out/volumes-done.json"
}

# Writes instances.json.
step_2() {
aws ec2 describe-instances > "$out/instances.json"
}
`,
	}, {
		// A declaration command's own statement is over at its line's end: the
		// declaration it carried reaches no later line, so an assignment there is an
		// ordinary one and opens with in_assignment, not a refusal (reviewer 5,
		// round 2).
		name: "an assignment after a declaration command's own line opens with in_assignment",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
if [ -n "$out" ]; then
  local count=1
  total=$(aws ec2 describe-volumes --output json | jq 'length')
fi`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
if [ -n "$out" ]; then
  local count=1
  total=$(in_assignment; aws ec2 describe-volumes --output json | jq 'length')
fi
}
`,
	}, {
		// A ; ends the declaration too: the assignment after it starts a command of
		// its own, so it is marked, not refused (reviewer 5, round 2).
		name: "an assignment after a ; in a declaration command's line opens with in_assignment",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
if [ -n "$out" ]; then
  local count=1; total=$(aws ec2 describe-volumes --output json | jq 'length')
fi`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
if [ -n "$out" ]; then
  local count=1; total=$(in_assignment; aws ec2 describe-volumes --output json | jq 'length')
fi
}
`,
	}, {
		// A wrapped loop's own exit status is its last command's, which a failed
		// call can leave non-zero: under bash 5 the subshell then fails at the
		// step's own level, run_step's trap exits, and the statement after the loop
		// never runs, while bash 3.2 runs the later statements. The `:` line before
		// the subshell's ) ends it with status 0, so both bashes go on, and only the
		// loop's own marks report the failure. Not `) || :`: bash runs no ERR trap in
		// a command on the left of ||, a subshell's included, so every mark in the
		// loop would be lost (S2, ADR 0056).
		name: "a wrapped loop's status is ignored, so the step's later statements still run",
		commands: []string{`aws ec2 describe-volumes > "$out/volumes.json"
while read -r id; do
  aws ec2 describe-snapshots --filters "Name=volume-id,Values=$id" > "$out/snapshots-$id.json"
done
jq -s . "$out"/snapshots-*.json > "$out/all-snapshots.json"`},
		want: `
# Writes volumes.json.
step_1() {
aws ec2 describe-volumes > "$out/volumes.json"
# In a subshell of its own, so a failed call in the loop marks the step and the
# loop goes on (run_step). Its closing : keeps the loop's status from ending the
# step.
(
while read -r id; do
  aws ec2 describe-snapshots --filters "Name=volume-id,Values=$id" > "$out/snapshots-$id.json"
done
:
)
jq -s . "$out"/snapshots-*.json > "$out/all-snapshots.json"
}
`,
	}, {
		name: "a loop that stands as a statement of its own is wrapped in a subshell",
		commands: []string{`aws ec2 describe-instances > "$out/instances.json"
while read -r id; do
  echo "$id" >> "$out/ids.txt"
done`},
		want: `
# Writes instances.json.
step_1() {
aws ec2 describe-instances > "$out/instances.json"
# In a subshell of its own, so a failed call in the loop marks the step and the
# loop goes on (run_step). Its closing : keeps the loop's status from ending the
# step.
(
while read -r id; do
  echo "$id" >> "$out/ids.txt"
done
:
)
}
`,
	}, {
		name: "a pipeline's loop runs in the pipeline's subshell and is not wrapped again",
		commands: []string{`aws ec2 describe-instances --output json | while read -r line; do
  echo "$line" >> "$out/instances.txt"
done`},
		want: `
# Writes instances.txt.
step_1() {
aws ec2 describe-instances --output json | while read -r line; do
  echo "$line" >> "$out/instances.txt"
done
}
`,
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			steps, err := collectSteps(heading, "aws", tc.commands)
			if err != nil {
				t.Fatalf("collectSteps(%q): %v", tc.commands, err)
			}

			var got bytes.Buffer

			writeStepFunctions(&got, steps)

			if diff := cmp.Diff(tc.want, got.String()); diff != "" {
				t.Errorf("writeStepFunctions(%q) wrote (-want +got):\n%s", tc.commands, diff)
			}
		})
	}
}

// TestCheckLoopSubshells holds the generator's refusals to ADR 0056's rule that a
// loop standing as a statement of its own runs in a subshell of its own. A later
// statement of the step would never see the value such a loop assigned, so the
// generator refuses that guide shape instead of shipping a script that reads an
// empty variable; a step whose later statements read nothing the loop assigns,
// and the loop's own body reading what it assigns, are accepted (issue #848). A
// loop that is neither a statement's first word nor a pipeline element — one
// nested in an if, a { } group, a case or the guide's helper function, or one
// after && at the statement's top level — runs at the step's own level instead,
// where run_step's ERR trap ends the step at the first failing iteration: the
// generator refuses that shape too, with the reason (S3).
func TestCheckLoopSubshells(t *testing.T) {
	t.Parallel()

	const heading = "Collect from AWS"

	tests := []struct {
		name     string
		commands []string
		// holds are substrings the refusal names; an empty list is a shape the
		// generator accepts.
		holds []string
	}{{
		name: "a later statement of the step that reads a variable the loop assigns is refused",
		commands: []string{`# Collects the volumes of each region.
for region in $(cat "$out/regions.txt"); do
  aws ec2 describe-volumes --region "$region" > "$out/volumes-$region.json"
done
echo "$region" > "$out/last-region.txt"`},
		holds: []string{"Collects the volumes of each region.", "reads $region after a loop that assigns it", "subshell of its own"},
	}, {
		name: "a loop's own body reading the variable it assigns is accepted",
		commands: []string{`# Collects the volumes of each region.
for region in $(cat "$out/regions.txt"); do
  aws ec2 describe-volumes --region "$region" > "$out/volumes-$region.json"
done
echo done > "$out/regions-done.txt"`},
	}, {
		// A loop that is a pipeline element runs in the pipeline's subshell, as a
		// wrapped one does, so the guide's `... | while read` loops are accepted
		// wherever the guide writes them (S3).
		name: "a loop that is a pipeline element, on the line after its pipe, is accepted",
		commands: []string{`aws ec2 describe-instances --output json |
  jq -r '.Reservations[]?.Instances[]?.InstanceId' |
  while read -r id; do
    aws ec2 describe-volumes --instance-id "$id" > "$out/volumes-$id.json"
  done`},
	}, {
		name: "a loop inside an if is refused, naming why",
		commands: []string{`# Collects the volumes of each region.
aws ec2 describe-regions --output json > "$out/regions.json"
if [ -s "$out/regions.json" ]; then
  for region in $(cat "$out/regions.txt"); do
    aws ec2 describe-volumes --region "$region" > "$out/volumes-$region.json"
  done
fi`},
		holds: []string{"Collects the volumes of each region.", "inside an if", "level"},
	}, {
		name: "a loop inside a { } group is refused, naming why",
		commands: []string{`# Writes the volumes and the snapshots.
aws ec2 describe-volumes > "$out/volumes.json"
{
  for region in $(cat "$out/regions.txt"); do
    aws ec2 describe-snapshots --region "$region" > "$out/snapshots-$region.json"
  done
}`},
		holds: []string{"Writes the volumes and the snapshots.", "{ } group", "level"},
	}, {
		name: "a loop inside a case branch is refused, naming why",
		commands: []string{`# Writes the volumes and the snapshots.
aws ec2 describe-volumes > "$out/volumes.json"
case "$out" in
  */volumes)
    for region in $(cat "$out/regions.txt"); do
      aws ec2 describe-snapshots --region "$region" > "$out/snapshots-$region.json"
    done
    ;;
esac`},
		holds: []string{"Writes the volumes and the snapshots.", "inside a case", "level"},
	}, {
		// && runs what follows at the statement's own level, so a loop after it
		// is no longer its statement's first word, which the generator would wrap
		// (S3).
		name: "a loop after && at the statement's top level is refused, naming why",
		commands: []string{`# Writes the volumes and the snapshots.
aws ec2 describe-volumes > "$out/volumes.json" && for region in $(cat "$out/regions.txt"); do
  aws ec2 describe-snapshots --region "$region" > "$out/snapshots-$region.json"
done`},
		holds: []string{"Writes the volumes and the snapshots.", "neither its statement's first word nor a pipeline element", "level"},
	}, {
		name: "a loop inside a function the guide defines is refused, naming why",
		commands: []string{`gather() {
  for region in $(cat "$out/regions.txt"); do
    aws ec2 describe-volumes --region "$region" > "$out/volumes-$region.json"
  done
}`},
		holds: []string{"gather", "function", "level"},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// collectCommands, not collectSteps: a loop in one of the guide's helper
			// functions makes no step, and it runs at the step's own level just the
			// same, so the check has to see the definitions too.
			steps, _, err := collectCommands(heading, "aws", tc.commands)

			if len(tc.holds) == 0 {
				if err != nil {
					t.Fatalf("collectCommands(%q): %v, want the shape accepted: no later statement reads what the loop assigns, and every loop there is a statement's first word or a pipeline element", tc.commands, err)
				}

				if len(steps) == 0 {
					t.Fatalf("collectCommands(%q) made no step, want the guide's loop collected", tc.commands)
				}

				return
			}

			if err == nil {
				t.Fatalf("collectCommands(%q) = %v, want a refusal naming %q: a loop in a subshell of its own, or at the step's own level, is a shape the generator refuses (ADR 0056)", tc.commands, steps, tc.holds)
			}

			for _, want := range tc.holds {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("collectCommands(%q) refused with %q, want the refusal to name %q", tc.commands, err, want)
				}
			}
		})
	}
}

// TestEmbedProgram holds the heredoc embedding to decision 2: the program is
// embedded byte for byte, and one that would end the heredoc early or that the
// heredoc would change is refused.
func TestEmbedProgram(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		program string
		want    string
		holds   []string
	}{{
		name:    "a program with a final line break is embedded byte for byte",
		program: ".resources[]\n",
		want:    ".resources[]\n",
	}, {
		name:    "a program without a final line break is refused",
		program: ".resources[]",
		holds:   []string{"aws.jq", "line break"},
	}, {
		name:    "a program holding the delimiter line is refused",
		program: "jq\n" + jqProgramDelimiter + "\nmore\n",
		holds:   []string{"aws.jq", jqProgramDelimiter},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := embedProgram("aws.jq", []byte(tc.program))

			if len(tc.holds) > 0 {
				if err == nil {
					t.Fatalf("embedProgram(aws.jq, %q) = %q, want a refusal", tc.program, got)
				}

				for _, want := range tc.holds {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("embedProgram(aws.jq, %q) refused with %q, want the refusal to name %q", tc.program, err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("embedProgram(aws.jq, %q): %v", tc.program, err)
			}

			if got != tc.want {
				t.Errorf("embedProgram(aws.jq, %q) = %q, want it embedded byte for byte, %q", tc.program, got, tc.want)
			}
		})
	}
}

// TestShellQuote holds a step name to one single-quoted shell word: a name the
// guide writes may hold a single quote, which the quoting has to close and
// reopen rather than end the word.
func TestShellQuote(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "a plain name", text: "volumes.json", want: `'volumes.json'`},
		{name: "a name with a single quote", text: "the volume's data", want: `'the volume'\''s data'`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := shellQuote(tc.text); got != tc.want {
				t.Errorf("shellQuote(%q) = %q, want %q: a step name is one single-quoted shell word (N8)", tc.text, got, tc.want)
			}
		})
	}
}

// TestGeneratorsFollowTheGuide pins the generator's per-source table to the
// guide (PRD #828 decision 3): each source it generates a script for has the
// guide's first collect command as the setup command it replaces — so a new
// variable there cannot reach the script unset — and a Build command of the
// shape it runs with the embedded program. The table must name every source the
// milestones ship: milestone 2 adds GCP and Azure beside AWS.
func TestGeneratorsFollowTheGuide(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(inventoryguide.File)))
	if err != nil {
		t.Fatalf("read the inventory guide: %v", err)
	}

	guide := inventoryguide.Lines(data)
	sources := inventoryguide.Sources()

	var keys []string

	for _, g := range generators() {
		keys = append(keys, g.key)
	}

	slices.Sort(keys)

	for _, want := range []string{"aws", "gcp", "azure"} {
		if !slices.Contains(keys, want) {
			t.Errorf("generators() writes a script for %v, want every source the milestones ship, %s too: PRD #828 writes one script per source (`make inventory-scripts`)", keys, want)
		}
	}

	for _, g := range generators() {
		source, err := sourceByKey(sources, g.key)
		if err != nil {
			t.Fatalf("the %s generator names a source the guide's library does not: %v", g.key, err)
		}

		collect, err := inventoryguide.SectionCommands(guide, source.Collect)
		if err != nil {
			t.Fatalf("read the guide's commands under %q: %v", source.Collect, err)
		}

		if len(collect) == 0 || collect[0] != g.setup {
			t.Errorf("the %s generator's setup command is not the guide's first command under %q, the one it replaces with the script's options, want exactly\n%s\ngot\n%s",
				g.key, source.Collect, g.setup, firstCommand(collect))
		}

		if _, err := buildCommand(g, source, guide); err != nil {
			t.Errorf("the %s generator does not hold the guide's Build command under %q: %v", g.key, source.Build, err)
		}
	}
}

// firstCommand returns a section's first command, or a note that it has none.
func firstCommand(commands []string) string {
	if len(commands) == 0 {
		return "(no command)"
	}

	return commands[0]
}

// TestRunHelp holds the generator's own help to exit 0: flag.ErrHelp is a
// visitor asking what the program does, not a usage error (N8).
func TestRunHelp(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"-h", "--help"} {
		t.Run(arg, func(t *testing.T) {
			t.Parallel()

			var stderr bytes.Buffer

			if got := run([]string{arg}, &stderr); got != 0 {
				t.Errorf("run(%q) = %d, want 0: the generator's own help is no usage error (N8)\nstderr = %q", arg, got, stderr.String())
			}
		})
	}
}
