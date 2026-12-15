package calledcheck

import (
	"regexp"
	"slices"
	"strings"
)

// line is one line of the document.
type line struct {
	num    int
	indent int
	// text is the line without its indentation.
	text string
	// empty is a line of whitespace alone; comment is a line whose text
	// starts with #. Outside a block scalar both carry nothing.
	empty, comment bool
}

// entry is one key of a block mapping.
type entry struct {
	key    string
	num    int
	indent int
	// value is the inline value, its trailing comment cut, "" for none.
	value string
	// isBlock is a literal or folded block scalar, whose lines are block.
	isBlock bool
	block   []line
	// mapping and items are the nested block mapping or block sequence.
	mapping []*entry
	items   []*item
}

// item is one item of a block sequence: a scalar or a mapping. first and last
// are the indexes of its first and last lines in the document, the comment
// lines after it included.
type item struct {
	num         int
	value       string
	mapping     []*entry
	first, last int
}

// reader reads the document's lines into entries, and stops at the first line
// it cannot follow.
type reader struct {
	lines []line
	pos   int
	bad   *Violation
}

// keyShape is a key the reader follows: a plain name, as a workflow's keys
// are. A quoted key, a merge key (<<), a complex key (?) or an anchored,
// aliased or tagged one is not.
var keyShape = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// blockIndicators are the block scalar headers the reader follows; any other
// header (an indentation digit) is refused.
var blockIndicators = []string{"|", "|-", "|+", ">", ">-", ">+"}

// splitLines splits src into lines, numbered from 1.
func splitLines(src string) []line {
	raw := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	out := make([]line, 0, len(raw))

	for i, r := range raw {
		text := strings.TrimLeft(r, " ")
		trimmed := strings.TrimSpace(text)
		out = append(out, line{
			num:     i + 1,
			indent:  len(r) - len(text),
			text:    text,
			empty:   trimmed == "",
			comment: strings.HasPrefix(trimmed, "#"),
		})
	}

	return out
}

// prescan refuses what no line of a workflow holds, wherever it is: a tab, a
// document marker and a directive.
func prescan(raw []string) *Violation {
	for i, r := range raw {
		switch {
		case strings.Contains(r, "\t"):
			return unreadable(i+1, "the line holds a tab")
		case r == "---" || strings.HasPrefix(r, "--- ") || r == "..." || strings.HasPrefix(r, "... "):
			return unreadable(i+1, "a document marker: the file is one document")
		case strings.HasPrefix(r, "%"):
			return unreadable(i+1, "a directive")
		}
	}

	return nil
}

func unreadable(num int, msg string) *Violation {
	return &Violation{Line: num, Rule: RuleUnreadable, Message: msg + ", which this reader does not follow, so the file is refused"}
}

func (r *reader) fail(num int, msg string) {
	if r.bad == nil {
		r.bad = unreadable(num, msg)
	}
}

// skip moves past empty and comment lines.
func (r *reader) skip() {
	for r.pos < len(r.lines) && (r.lines[r.pos].empty || r.lines[r.pos].comment) {
		r.pos++
	}
}

func isItem(text string) bool {
	return text == "-" || strings.HasPrefix(text, "- ")
}

// splitKey splits a key: value line.
func splitKey(text string) (key, rest string, ok bool) {
	if k, v, found := strings.Cut(text, ": "); found {
		return k, strings.TrimSpace(v), true
	}

	if k, found := strings.CutSuffix(text, ":"); found {
		return k, "", true
	}

	return "", "", false
}

// cutComment cuts a plain scalar's trailing comment; a quoted scalar is kept
// as it is.
func cutComment(value string) string {
	if strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "'") {
		return value
	}

	if i := strings.Index(value, " #"); i >= 0 {
		return strings.TrimSpace(value[:i])
	}

	return value
}

// scalarRefused names why an inline scalar is outside the subset, "" when it
// is not.
func scalarRefused(key, value string) string {
	switch value[0] {
	case '&':
		return "an anchor"
	case '*':
		return "an alias"
	case '!':
		return "a tag"
	case '|', '>':
		return "a block scalar header this reader does not follow"
	case '%', '@', '`':
		return "a reserved character at a scalar's start"
	case '{', '[':
		if key == "permissions" && value == "{}" {
			return ""
		}

		return "a flow collection"
	}

	return ""
}

// mapping reads a block mapping whose keys are at indent.
func (r *reader) mapping(indent int) []*entry {
	var out []*entry

	seen := map[string]bool{}

	for r.bad == nil {
		r.skip()

		if r.pos >= len(r.lines) {
			break
		}

		l := r.lines[r.pos]
		if l.indent < indent {
			break
		}

		if l.indent > indent {
			r.fail(l.num, "a line indented past its mapping's keys")

			break
		}

		if isItem(l.text) {
			// A sequence at the indentation of its parent's key belongs to the
			// parent; anywhere else it is no key.
			break
		}

		e := r.entry(l, indent)
		if e == nil {
			break
		}

		if seen[e.key] {
			r.fail(e.num, "a duplicate key "+e.key)

			break
		}

		seen[e.key] = true
		out = append(out, e)
	}

	return out
}

// entry reads one key and its value, the line at r.pos being l.
func (r *reader) entry(l line, indent int) *entry {
	key, rest, ok := splitKey(l.text)
	if !ok || !keyShape.MatchString(key) {
		r.fail(l.num, "a line that is no key: value this reader can read")

		return nil
	}

	e := &entry{key: key, num: l.num, indent: indent}
	r.pos++
	rest = cutComment(rest)

	switch {
	case rest == "":
		r.skip()

		if r.pos >= len(r.lines) {
			return e
		}

		next := r.lines[r.pos]

		switch {
		case isItem(next.text) && next.indent >= indent:
			e.items = r.sequence(next.indent)
		case next.indent > indent:
			e.mapping = r.mapping(next.indent)
		}
	case slices.Contains(blockIndicators, rest):
		e.isBlock = true

		for r.pos < len(r.lines) {
			b := r.lines[r.pos]
			if !b.empty && b.indent <= indent {
				break
			}

			e.block = append(e.block, b)
			r.pos++
		}
	default:
		if why := scalarRefused(key, rest); why != "" {
			r.fail(l.num, why)

			return nil
		}

		e.value = rest
		r.continued(indent)
	}

	return e
}

// continued refuses a line indented under a key whose value was inline: a
// multi-line scalar or flow collection.
func (r *reader) continued(indent int) {
	at := r.pos
	r.skip()

	if r.pos < len(r.lines) && r.lines[r.pos].indent > indent {
		r.fail(r.lines[r.pos].num, "a value continued on the next line")
	}

	r.pos = at
}

// sequence reads a block sequence whose dashes are at indent.
func (r *reader) sequence(indent int) []*item {
	var out []*item

	for r.bad == nil {
		r.skip()

		if r.pos >= len(r.lines) {
			break
		}

		l := r.lines[r.pos]
		if l.indent < indent || (l.indent == indent && !isItem(l.text)) {
			break
		}

		if l.indent > indent {
			r.fail(l.num, "a line indented past its sequence's items")

			break
		}

		it := &item{num: l.num, first: r.pos}
		rest := strings.TrimLeft(strings.TrimPrefix(l.text, "-"), " ")
		inner := indent + len(l.text) - len(rest)

		switch key, _, isKey := splitKey(rest); {
		case rest == "":
			r.pos++
			r.skip()

			if r.pos < len(r.lines) && r.lines[r.pos].indent > indent {
				if isItem(r.lines[r.pos].text) {
					r.fail(r.lines[r.pos].num, "a sequence nested in a sequence")

					break
				}

				it.mapping = r.mapping(r.lines[r.pos].indent)
			}
		case rest[0] == '{' || rest[0] == '[':
			r.fail(l.num, "a flow collection")
		case isKey && keyShape.MatchString(key):
			// The item's first key sits on the dash's line: read it as a line
			// of the item's mapping, at the indentation its text starts at.
			r.lines[r.pos] = line{num: l.num, indent: inner, text: rest}
			it.mapping = r.mapping(inner)
		default:
			if why := scalarRefused("", rest); why != "" {
				r.fail(l.num, why)

				break
			}

			it.value = cutComment(rest)
			r.pos++
			r.continued(indent)
		}

		it.last = r.pos - 1
		out = append(out, it)
	}

	return out
}

// read reads the document's top-level mapping, or returns the first line it
// cannot follow.
func read(src string) ([]*entry, []string, *Violation) {
	raw := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	if bad := prescan(raw); bad != nil {
		return nil, raw, bad
	}

	r := &reader{lines: splitLines(src)}
	top := r.mapping(0)

	if r.bad == nil {
		r.skip()

		if r.pos < len(r.lines) {
			r.fail(r.lines[r.pos].num, "a line outside the document's top-level mapping")
		}
	}

	return top, raw, r.bad
}

// find returns the entry of key, nil for none.
func find(m []*entry, key string) *entry {
	for _, e := range m {
		if e.key == key {
			return e
		}
	}

	return nil
}
