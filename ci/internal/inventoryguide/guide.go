package inventoryguide

import (
	"fmt"
	"strings"
)

// File is the inventory guide, relative to the module root, slash-separated.
const File = "docs/guide/inventory.md"

// Source is one source the guide documents: its key, which names its section
// of the inventory page and its program (docs/guide/inventory/<key>.jq), the
// name the page shows, and the guide's two headings whose bash blocks are its
// commands, one to collect the provider's output and one to build the
// inventory from it.
type Source struct {
	Key, Name, Collect, Build string
}

// Sources returns the three sources, in the order the page lists them and the
// guide documents them. Each call returns a slice of its own.
func Sources() []Source {
	return []Source{
		{Key: "aws", Name: "AWS", Collect: "Collect from AWS", Build: "Build the AWS inventory"},
		{Key: "gcp", Name: "GCP", Collect: "Collect from GCP", Build: "Build the GCP inventory"},
		{Key: "azure", Name: "Azure", Collect: "Collect from Azure", Build: "Build the Azure inventory"},
	}
}

// Lines splits the guide's bytes into its lines, a CRLF line end read as LF.
func Lines(data []byte) []string {
	return strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
}

// The shortest markers that open a fenced block of the guide. A line opens a
// block with its whole run of the marker's character, three or more, and the
// block closes only on a line of the same character, at least as long, with
// nothing else on it but whitespace (CommonMark).
const (
	fence      = "```"
	tildeFence = "~~~"
)

// fenceOf returns the run of backticks or tildes, three or more, a trimmed line
// starts with, or "" for a line that is no fence.
func fenceOf(trimmed string) string {
	for _, marker := range []string{fence, tildeFence} {
		if strings.HasPrefix(trimmed, marker) {
			return trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, marker[:1]))]
		}
	}

	return ""
}

// closes reports whether a trimmed line closes the fenced block opened by
// open: a run of open's character only, at least as long as open.
func closes(open, trimmed string) bool {
	return len(trimmed) >= len(open) && strings.Trim(trimmed, open[:1]) == ""
}

// SectionCommands returns the commands of the ```bash blocks under the guide's
// heading, up to the next heading, in the guide's order, each block split by
// SplitCommands. Every fenced block, ``` or ~~~, is tracked, whatever its info
// string, so a line starting with # inside one is text and no heading. It
// fails, naming the heading, when the guide holds the heading never or twice,
// when a fenced block under it is a ~~~ block, is not bash or is left open,
// and when the section yields no command: each would ship a page or a script
// that silently lost commands.
func SectionCommands(guide []string, heading string) ([]string, error) {
	start, err := headingLine(guide, heading)
	if err != nil {
		return nil, err
	}

	var (
		commands []string
		block    []string
		open     string // the marker of the bash block the line is in, "" outside one
	)

	for _, line := range guide[start+1:] {
		trimmed := strings.TrimSpace(line)
		marker := fenceOf(trimmed)

		switch {
		case open != "" && closes(open, trimmed):
			open = ""
			commands = append(commands, SplitCommands(block)...)
		case open != "" && strings.HasPrefix(marker, fence) && len(marker) >= len(open):
			// An opening fence inside a block that could have closed it: the
			// block before it was never closed.
			return nil, fmt.Errorf("the inventory guide %s leaves a bash block open under %q", File, heading)
		case open != "":
			block = append(block, line)
		case strings.HasPrefix(marker, tildeFence):
			return nil, fmt.Errorf("the inventory guide %s holds a ~~~ fenced block under %q, want only ```bash blocks: the page would drop it",
				File, heading)
		case marker != "":
			if info := strings.TrimSpace(strings.TrimPrefix(trimmed, marker)); info != "bash" {
				return nil, fmt.Errorf("the inventory guide %s holds a fenced block with info string %q under %q, want only bash blocks: the page would drop it",
					File, info, heading)
			}

			open = marker
			block = nil
		case HeadingText(line) != "":
			return finish(commands, heading)
		}
	}

	if open != "" {
		return nil, fmt.Errorf("the inventory guide %s leaves a bash block open under %q", File, heading)
	}

	return finish(commands, heading)
}

// finish returns a section's commands, failing when it holds none.
func finish(commands []string, heading string) ([]string, error) {
	if len(commands) == 0 {
		return nil, fmt.Errorf("the inventory guide %s holds no bash command under %q", File, heading)
	}

	return commands, nil
}

// headingLine returns the index of the guide's one line that is the heading,
// outside every fenced block, ``` or ~~~, failing when it holds none or more
// than one.
func headingLine(guide []string, heading string) (int, error) {
	found := -1
	open := "" // the marker of the fenced block the line is in, "" outside one

	for i, line := range guide {
		trimmed := strings.TrimSpace(line)

		switch {
		case open != "":
			if closes(open, trimmed) {
				open = ""
			}
		case fenceOf(trimmed) != "":
			open = fenceOf(trimmed)
		case HeadingText(line) == heading:
			if found >= 0 {
				return -1, fmt.Errorf("the inventory guide %s holds the heading %q twice, on lines %d and %d",
					File, heading, found+1, i+1)
			}

			found = i
		}
	}

	if found < 0 {
		return -1, fmt.Errorf("the inventory guide %s has no heading %q", File, heading)
	}

	return found, nil
}

// HeadingText returns the words of a Markdown heading line, without its #s, or
// "" for a line that is no heading: one to six #s, then a space or the line's
// end.
func HeadingText(line string) string {
	trimmed := strings.TrimSpace(line)
	words := strings.TrimLeft(trimmed, "#")

	if level := len(trimmed) - len(words); level == 0 || level > 6 {
		return ""
	}

	if words != "" && words[0] != ' ' && words[0] != '\t' {
		return ""
	}

	return strings.TrimSpace(words)
}

// SplitCommands splits one bash block into the commands a visitor copies, each
// copied on its own: a blank line ends a command that holds code, and a
// comment line starts a new one after code, so a comment is copied with the
// command it describes and never forms a command of its own: a run of comments
// with no code line is dropped, so a block of comments only yields none. Each
// line keeps its text but its trailing white space; a command's leading and
// trailing blank lines are dropped.
func SplitCommands(block []string) []string {
	var (
		commands []string
		current  []string
	)

	hasCode := func() bool {
		for _, line := range current {
			if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				return true
			}
		}

		return false
	}

	flush := func() {
		for len(current) > 0 && strings.TrimSpace(current[0]) == "" {
			current = current[1:]
		}

		for len(current) > 0 && strings.TrimSpace(current[len(current)-1]) == "" {
			current = current[:len(current)-1]
		}

		if hasCode() {
			commands = append(commands, strings.Join(current, "\n"))
		}

		current = nil
	}

	for _, line := range block {
		line = strings.TrimRight(line, " \t")
		trimmed := strings.TrimSpace(line)

		switch {
		case trimmed == "":
			if hasCode() {
				flush()
			}
		case strings.HasPrefix(trimmed, "#"):
			if hasCode() {
				flush()
			}

			current = append(current, line)
		default:
			current = append(current, line)
		}
	}

	flush()

	return commands
}
