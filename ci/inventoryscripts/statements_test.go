package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// This file holds splitStatements to the shell shapes the guide writes (PRD
// #828 decision 3, ADR 0056): the statements it splits a command into and the
// text it refuses rather than chain into a script that runs something else. It
// is an internal test (package main) because splitStatements and statement are
// unexported.

// TestSplitStatements holds the splitter to the guide's shapes: each accepted
// case is the code lines of one command and the statements they make, and each
// refusal is text the splitter may not read.
func TestSplitStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		code []string
		want []statement
		// refused marks the cases the splitter has to refuse; holds are
		// substrings the refusal names.
		refused bool
		holds   []string
	}{{
		name: "plain statements",
		code: []string{
			`aws ec2 describe-volumes > "$out/volumes.json"`,
			`aws ec2 describe-instances > "$out/instances.json"`,
		},
		want: []statement{
			{lines: []string{`aws ec2 describe-volumes > "$out/volumes.json"`}},
			{lines: []string{`aws ec2 describe-instances > "$out/instances.json"`}},
		},
	}, {
		name: "a backslash continuation",
		code: []string{
			`aws ec2 describe-volumes --output json \`,
			`  > "$out/volumes.json"`,
		},
		want: []statement{{lines: []string{
			`aws ec2 describe-volumes --output json \`,
			`  > "$out/volumes.json"`,
		}}},
	}, {
		name: "a pipe continuation",
		code: []string{
			`aws sns list-topics --output json |`,
			`  jq -r '.Topics[]?.TopicArn' > "$out/topics.json"`,
		},
		want: []statement{{lines: []string{
			`aws sns list-topics --output json |`,
			`  jq -r '.Topics[]?.TopicArn' > "$out/topics.json"`,
		}}},
	}, {
		name: "an && continuation",
		code: []string{
			`test -f "$out/volumes.json" &&`,
			`  jq . "$out/volumes.json"`,
		},
		want: []statement{{lines: []string{
			`test -f "$out/volumes.json" &&`,
			`  jq . "$out/volumes.json"`,
		}}},
	}, {
		name: "an || continuation",
		code: []string{
			`jq . "$out/volumes.json" ||`,
			`  true`,
		},
		want: []statement{{lines: []string{
			`jq . "$out/volumes.json" ||`,
			`  true`,
		}}},
	}, {
		name: "single quotes hide a separator",
		code: []string{`jq -r 'a;b|c && d' "$out/volumes.json"`},
		want: []statement{{lines: []string{`jq -r 'a;b|c && d' "$out/volumes.json"`}}},
	}, {
		name: "double quotes hide a separator",
		code: []string{`aws ec2 describe-volumes --query "a;b|c && d" > "$out/volumes.json"`},
		want: []statement{{lines: []string{`aws ec2 describe-volumes --query "a;b|c && d" > "$out/volumes.json"`}}},
	}, {
		name: "${...} stays in its word",
		code: []string{`echo "${VAR:-a;b|c}" > "$out/word.txt"`},
		want: []statement{{lines: []string{`echo "${VAR:-a;b|c}" > "$out/word.txt"`}}},
	}, {
		name: "$(...) is one substitution",
		code: []string{`aws s3api get-bucket-versioning --bucket $(cat bucket.txt) > "$out/versioning.json"`},
		want: []statement{{lines: []string{`aws s3api get-bucket-versioning --bucket $(cat bucket.txt) > "$out/versioning.json"`}}},
	}, {
		name: "{ ... } is one group",
		code: []string{
			`{ echo a`,
			`  echo b`,
			`} > "$out/group.txt"`,
		},
		want: []statement{{lines: []string{
			`{ echo a`,
			`  echo b`,
			`} > "$out/group.txt"`,
		}}},
	}, {
		name: "( ... ) is one subshell",
		code: []string{
			`(`,
			`  echo a`,
			`) > "$out/subshell.txt"`,
		},
		want: []statement{{lines: []string{
			`(`,
			`  echo a`,
			`) > "$out/subshell.txt"`,
		}}},
	}, {
		name: "if nesting",
		code: []string{
			`if [ -f "$out/volumes.json" ]; then`,
			`  jq . "$out/volumes.json"`,
			`else`,
			`  true`,
			`fi`,
		},
		want: []statement{{lines: []string{
			`if [ -f "$out/volumes.json" ]; then`,
			`  jq . "$out/volumes.json"`,
			`else`,
			`  true`,
			`fi`,
		}}},
	}, {
		name: "while nesting",
		code: []string{
			`while read -r bucket; do`,
			`  echo "$bucket"`,
			`done`,
		},
		want: []statement{{lines: []string{
			`while read -r bucket; do`,
			`  echo "$bucket"`,
			`done`,
		}}},
	}, {
		name: "case nesting",
		code: []string{
			`case $1 in`,
			`  start) run=1 ;;`,
			`  *) run=0 ;;`,
			`esac`,
		},
		want: []statement{{lines: []string{
			`case $1 in`,
			`  start) run=1 ;;`,
			`  *) run=0 ;;`,
			`esac`,
		}}},
	}, {
		name: "a comment line before a command",
		code: []string{
			`# Writes the volumes.`,
			`aws ec2 describe-volumes > "$out/volumes.json"`,
		},
		want: []statement{{lines: []string{
			`# Writes the volumes.`,
			`aws ec2 describe-volumes > "$out/volumes.json"`,
		}}},
	}, {
		name:    "a here document",
		code:    []string{`cat <<EOF`, `x`, `EOF`},
		refused: true,
		holds:   []string{"here document"},
	}, {
		name:    "a backtick substitution",
		code:    []string{"echo `date` > \"$out/date.txt\""},
		refused: true,
		holds:   []string{"backtick"},
	}, {
		name:    "two statements on one line",
		code:    []string{`echo a; echo b`},
		refused: true,
		holds:   []string{"two statements on one line"},
	}, {
		name:    "a comment after a statement",
		code:    []string{`echo a # why`},
		refused: true,
		holds:   []string{"comment"},
	}, {
		name:    "a statement left open",
		code:    []string{`echo "unterminated`},
		refused: true,
		holds:   []string{"left open"},
	}, {
		name:    "a statement ending in a single &",
		code:    []string{`aws s3api list-buckets &`},
		refused: true,
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := splitStatements(tc.code)

			if tc.refused {
				if err == nil {
					t.Fatalf("splitStatements(%q) = %v, want a refusal: the splitter chains what it reads with &&, so this text would make a script that runs something else (PRD #828 decision 3)", tc.code, got)
				}

				if !errors.Is(err, errUnsupported) {
					t.Errorf("splitStatements(%q) refused with %v, want a refusal that wraps errUnsupported", tc.code, err)
				}

				for _, want := range tc.holds {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("splitStatements(%q) refused with %q, want the refusal to name %q", tc.code, err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("splitStatements(%q): %v", tc.code, err)
			}

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(statement{})); diff != "" {
				t.Errorf("splitStatements(%q) made statements (-want +got):\n%s", tc.code, diff)
			}
		})
	}
}
