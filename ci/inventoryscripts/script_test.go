package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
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
