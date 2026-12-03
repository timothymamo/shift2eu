package inventoryguide_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// This file holds the checks of the guide extractor (issue #373, item 15; the
// review's findings 2 and 3 and the auditor's 2 and 3), moved here from
// ci/sitebuild with the extractor (PRD #828 decision 3): the inventory page and
// the inventory scripts ship without a source's commands when the extraction
// goes wrong, so every way the guide can break the extraction must fail with an
// error that names the heading, and no fence or comment outside a source's
// section may be read as one of its headings.
//
// The checks read every source's two sections from a guide of their own, as
// the library's callers do. The fixtures are edits of the real guide, never a
// copy of it, so a change to the guide cannot leave a fixture behind.

// commands is one source's commands as the checks read them.
type commands struct {
	collect, build []string
}

// TestSectionCommandsFailsOnABrokenGuide pins the ways the guide can break the
// extraction (issue #373, item 15): a source heading that is gone, a section with
// no bash block, a bash block left open, a section that holds only comments, a
// fenced block under a source heading that is not bash, and the same source
// heading twice. Each must fail, and each failure must name the heading, so a
// visitor is never shown a page or handed a script that silently lost a
// source's commands or the commands after one.
func TestSectionCommandsFailsOnABrokenGuide(t *testing.T) {
	t.Parallel()

	aws := inventoryguide.Sources()[0]
	gcp := inventoryguide.Sources()[1]

	tests := []struct {
		name string
		// heading is the heading the error must name.
		heading string
		// edit applies the break to a guide of its own.
		edit func(t *testing.T, lines []string) []string
	}{
		{
			name:    "a source heading is removed",
			heading: gcp.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withoutHeading(t, lines, gcp.Collect)
			},
		},
		{
			name:    "a heading holds no bash block",
			heading: gcp.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withoutBashBlock(t, lines, gcp.Collect)
			},
		},
		{
			name:    "a bash block is left open",
			heading: aws.Build,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				_, closeAt := bashFence(t, lines, aws.Build)

				return splice(lines, closeAt, closeAt+1, nil)
			},
		},
		{
			name:    "a section holds only comments",
			heading: gcp.Build,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				open, closeAt := bashFence(t, lines, gcp.Build)

				return splice(lines, open+1, closeAt, []string{"# Nothing to collect here."})
			},
		},
		{
			name:    "a section holds a sh block",
			heading: aws.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withExtraFence(t, lines, aws.Collect, "sh")
			},
		},
		{
			name:    "a section holds a text block",
			heading: aws.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withExtraFence(t, lines, aws.Collect, "text")
			},
		},
		{
			name:    "a section holds a block with no info string",
			heading: aws.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withExtraFence(t, lines, aws.Collect, "")
			},
		},
		{
			name:    "a section holds a ~~~ text block",
			heading: aws.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withExtraTildeFence(t, lines, aws.Collect, "text")
			},
		},
		{
			name:    "a section holds a bare ~~~ block",
			heading: aws.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				return withExtraTildeFence(t, lines, aws.Collect, "")
			},
		},
		{
			name:    "the same source heading twice",
			heading: aws.Collect,
			edit: func(t *testing.T, lines []string) []string {
				t.Helper()

				section := []string{
					"### " + aws.Collect,
					"",
					"```bash",
					"aws s3api list-buckets --output json",
					"```",
					"",
				}

				return splice(lines, firstSectionLine(t, lines), firstSectionLine(t, lines), section)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := extract(tc.edit(t, theGuide(t)))
			if err == nil {
				t.Fatalf("SectionCommands returned no error for a guide whose %q section is broken, want an error naming the heading: the page and the script would ship without those commands (issue #373, item 15)", tc.heading)
			}

			if !strings.Contains(err.Error(), tc.heading) {
				t.Errorf("SectionCommands failed with %q, want an error that names the heading %q: a failure that does not say which section broke the build leaves the next reader to find it (issue #373, item 15)",
					err.Error(), tc.heading)
			}
		})
	}
}

// TestSectionCommandsIgnoresHeadingsInsideAFence pins the other half of the
// fence rule (issue #373, item 15, review finding 2): a line that starts with #
// inside a fenced block is text, not a heading, so a ```text block - and a
// ~~~text block, the other fence Markdown writes - that sits before the six
// source sections and shows `# Collect from GCP` is read neither as that
// section's start nor as a second heading of it. A fence opened by N backticks
// closes only on a line of at least N of them (CommonMark), so a shorter run of
// backticks inside a longer fence is text too and ends nothing. The commands
// stay the guide's own.
func TestSectionCommandsIgnoresHeadingsInsideAFence(t *testing.T) {
	t.Parallel()

	guide := theGuide(t)
	gcp := inventoryguide.Sources()[1]

	want, err := extract(guide)
	if err != nil {
		t.Fatalf("SectionCommands failed on docs/guide/inventory.md: %v", err)
	}

	tests := []struct {
		name  string
		fence []string
	}{
		{
			name:  "a ```text block",
			fence: []string{"```text", "# " + gcp.Collect, "```", ""},
		},
		{
			name:  "a ~~~text block",
			fence: []string{"~~~text", "# " + gcp.Collect, "~~~", ""},
		},
		{
			name:  "a ````text block holding a ``` line",
			fence: []string{"````text", "```", "# " + gcp.Collect, "````", ""},
		},
	}

	at := firstSectionLine(t, guide)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := extract(splice(guide, at, at, tc.fence))
			if err != nil {
				t.Fatalf("SectionCommands failed on a guide whose %s before the source sections holds %q, want it read as text: a line starting with # inside that fence is no heading (issue #373, item 15): %v",
					tc.name, "# "+gcp.Collect, err)
			}

			for _, source := range inventoryguide.Sources() {
				for _, step := range []struct {
					name string
					want []string
					got  []string
				}{
					{name: "collect", want: want[source.Key].collect, got: got[source.Key].collect},
					{name: "build", want: want[source.Key].build, got: got[source.Key].build},
				} {
					if !slices.Equal(step.want, step.got) {
						t.Errorf("the %s source's %s commands are %q after %s, want the guide's own %q: the fence's # line ends neither the section nor starts it early (issue #373, item 15)",
							source.Key, step.name, step.got, tc.name, step.want)
					}
				}
			}
		})
	}
}

// TestSectionCommandsKeepsALongerFenceOpen pins the longer-fence half of the
// fence rule (issue #373, item 15, review nit 2): a ```bash block opened by four
// backticks closes only on a line of at least four, so a ``` or ```bash line
// inside it is command text of that block, neither a close nor a second block.
// Closing at the shorter run instead would drop both lines from the commands
// without a word.
func TestSectionCommandsKeepsALongerFenceOpen(t *testing.T) {
	t.Parallel()

	aws := inventoryguide.Sources()[0]

	guide := theGuide(t)
	open, closeAt := bashFence(t, guide, aws.Collect)

	want := "aws s3api list-buckets --output json\n" +
		"```\n" +
		"```bash\n" +
		"aws s3api list-objects-v2 --bucket 123456789012-example"

	block := []string{
		"````bash",
		"aws s3api list-buckets --output json",
		"```",
		"```bash",
		"aws s3api list-objects-v2 --bucket 123456789012-example",
		"````",
	}

	got, err := inventoryguide.SectionCommands(splice(guide, open, closeAt+1, block), aws.Collect)
	if err != nil {
		t.Fatalf("SectionCommands failed on a guide whose %q section holds a ````bash block with ``` lines in it, want it read as one block (issue #373, item 15): %v",
			aws.Collect, err)
	}

	if !slices.Contains(got, want) {
		t.Errorf("the %s collect commands are %q, want one of them %q: a ``` or ```bash line inside a ````bash block is command text, and only a line of four backticks closes the block (issue #373, item 15)",
			aws.Key, got, want)
	}
}

// TestSplitCommands pins how one bash block splits into the commands a visitor
// copies (issue #373, item 15): a blank line ends a command that holds code, a
// comment after code starts the next command and stays with it, a run of
// comments with no code is dropped, and trailing white space is trimmed.
func TestSplitCommands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		block []string
		want  []string
	}{
		{
			name:  "a blank line ends a command",
			block: []string{"a", "", "b"},
			want:  []string{"a", "b"},
		},
		{
			name:  "a comment after code starts the next command",
			block: []string{"# first", "a", "# second", "b"},
			want:  []string{"# first\na", "# second\nb"},
		},
		{
			name:  "a continued command stays one",
			block: []string{"a \\", "  --flag  "},
			want:  []string{"a \\\n  --flag"},
		},
		{
			name:  "comments alone yield no command",
			block: []string{"# only", "", "# comments"},
			want:  nil,
		},
		{
			name:  "leading and trailing blank lines are dropped",
			block: []string{"", "", "a", "", ""},
			want:  []string{"a"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := inventoryguide.SplitCommands(tc.block); !slices.Equal(got, tc.want) {
				t.Errorf("SplitCommands(%q) = %q, want %q (issue #373, item 15)", tc.block, got, tc.want)
			}
		})
	}
}

// TestHeadingText pins what is a Markdown heading: one to six #s, then a space,
// a tab or the line's end.
func TestHeadingText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		line, want string
	}{
		{line: "### Collect from AWS", want: "Collect from AWS"},
		{line: "  # Title  ", want: "Title"},
		{line: "#\tTabbed", want: "Tabbed"},
		{line: "#", want: ""},
		{line: "####### Seven", want: ""},
		{line: "#NoSpace", want: ""},
		{line: "plain text", want: ""},
	}

	for _, tc := range tests {
		if got := inventoryguide.HeadingText(tc.line); got != tc.want {
			t.Errorf("HeadingText(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}

// TestLinesReadsCRLFAsLF pins that a guide saved with CRLF line ends splits into
// the same lines as one saved with LF.
func TestLinesReadsCRLFAsLF(t *testing.T) {
	t.Parallel()

	want := []string{"a", "b", ""}
	if got := inventoryguide.Lines([]byte("a\r\nb\r\n")); !slices.Equal(got, want) {
		t.Errorf("Lines(CRLF) = %q, want %q", got, want)
	}
}

// TestSourcesReturnsAFreshSlice pins that a caller changing the slice Sources
// returns changes no other caller's.
func TestSourcesReturnsAFreshSlice(t *testing.T) {
	t.Parallel()

	first := inventoryguide.Sources()
	first[0].Key = "changed"

	if got := inventoryguide.Sources()[0].Key; got != "aws" {
		t.Errorf("Sources()[0].Key = %q after a caller changed its own copy, want %q", got, "aws")
	}
}

// theGuide reads docs/guide/inventory.md as the callers read it.
func theGuide(t *testing.T) []string {
	t.Helper()

	path := filepath.Join("..", "..", "..", filepath.FromSlash(inventoryguide.File))

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return inventoryguide.Lines(data)
}

// extract reads every source's two sections from guide, as the callers do,
// returning the first error.
func extract(guide []string) (map[string]commands, error) {
	out := make(map[string]commands)

	for _, s := range inventoryguide.Sources() {
		collect, err := inventoryguide.SectionCommands(guide, s.Collect)
		if err != nil {
			return nil, err
		}

		build, err := inventoryguide.SectionCommands(guide, s.Build)
		if err != nil {
			return nil, err
		}

		out[s.Key] = commands{collect: collect, build: build}
	}

	return out, nil
}

// splice returns lines with at most remove lines dropped from at and with insert
// put in their place.
func splice(lines []string, at, remove int, insert []string) []string {
	out := make([]string, 0, len(lines)+len(insert))

	out = append(out, lines[:at]...)
	out = append(out, insert...)

	return append(out, lines[min(remove, len(lines)):]...)
}

// indexOfHeading returns the index of the line of the heading under name,
// failing the test when the guide holds none.
func indexOfHeading(t *testing.T, lines []string, name string) int {
	t.Helper()

	for i, line := range lines {
		if inventoryguide.HeadingText(line) == name {
			return i
		}
	}

	t.Fatalf("docs/guide/inventory.md holds no heading %q, so this fixture cannot break it (issue #373, item 15)", name)

	return -1
}

// withoutHeading returns lines without the heading's line.
func withoutHeading(t *testing.T, lines []string, name string) []string {
	t.Helper()

	at := indexOfHeading(t, lines, name)

	return splice(lines, at, at+1, nil)
}

// bashFence returns the indices of the ```bash line under the heading and of the
// line that closes it, failing the test when the section holds no bash block.
func bashFence(t *testing.T, lines []string, name string) (int, int) {
	t.Helper()

	heading := indexOfHeading(t, lines, name)

	for i := heading + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "```bash" {
			continue
		}

		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "```" {
				return i, j
			}
		}

		t.Fatalf("the ```bash block under %q is never closed, so this fixture cannot break it (issue #373, item 15)", name)
	}

	t.Fatalf("the guide holds no ```bash block under %q, so this fixture cannot break it (issue #373, item 15)", name)

	return -1, -1
}

// withoutBashBlock returns lines without the bash block under the heading.
func withoutBashBlock(t *testing.T, lines []string, name string) []string {
	t.Helper()

	open, closeAt := bashFence(t, lines, name)

	return splice(lines, open, closeAt+1, nil)
}

// withExtraFence returns lines with a fenced block of the info string inserted
// under the heading, before its bash block: a block the extraction must never
// drop without a word.
func withExtraFence(t *testing.T, lines []string, name, info string) []string {
	t.Helper()

	at := indexOfHeading(t, lines, name)

	fence := []string{
		"```" + info,
		"This note is no command: the page shows the commands below it.",
		"```",
		"",
	}

	return splice(lines, at+1, at+1, fence)
}

// withExtraTildeFence returns lines with a ~~~ fenced block of the info string
// inserted under the heading, before its bash block, holding a line that starts
// with #: a ~~~ block is a block as ``` is, so the extraction must never read
// its lines as prose, a heading or a command of the section.
func withExtraTildeFence(t *testing.T, lines []string, name, info string) []string {
	t.Helper()

	at := indexOfHeading(t, lines, name)

	fence := []string{
		"~~~" + info,
		"# A note in a ~~~ block, not a command and not a heading.",
		"~~~",
		"",
	}

	return splice(lines, at+1, at+1, fence)
}

// firstSectionLine returns the index of the guide's first source section heading,
// where the fixtures that must not be read as a heading are inserted.
func firstSectionLine(t *testing.T, lines []string) int {
	t.Helper()

	var headings []string

	for _, source := range inventoryguide.Sources() {
		headings = append(headings, source.Collect, source.Build)
	}

	for i, line := range lines {
		if slices.Contains(headings, inventoryguide.HeadingText(line)) {
			return i
		}
	}

	t.Fatalf("the guide holds no source section, so this fixture read nothing (issue #373, item 15)")

	return -1
}
