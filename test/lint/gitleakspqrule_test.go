package lint_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	// gitleaksPQConfigPath is the repository's gitleaks configuration: a
	// non-default path, passed explicitly with --config to every gitleaks run,
	// because gitleaks reads a repository-root .gitleaks.toml implicitly and that
	// could silence rules (issue #975).
	gitleaksPQConfigPath = "dev/gitleaks.toml"

	// gitleaksPQRuleID is the id of the one rule the configuration adds. It is
	// not one of gitleaks' default rule ids (whose age rule is age-secret-key):
	// no rule id may be, because under [extend] useDefault = true a [[rules]]
	// entry whose id equals a default rule's is merged into that default rule.
	gitleaksPQRuleID = "age-secret-key-pq"
)

// tomlEntry is one table header or key/value assignment this check reads from
// dev/gitleaks.toml. The module adds no TOML library, so the file is read line
// by line, with comments stripped, which is all its shape needs.
type tomlEntry struct {
	line    int
	section string
	header  string
	key     string
	value   string
	table   bool
}

// TestDevGitleaksConfigAddsThePostQuantumAgeRule pins the repository's gitleaks
// configuration (issue #975): git tracks dev/gitleaks.toml, its whole shape is
// the one that can only add findings, never hide one (gitleaksConfigProblems:
// [extend] useDefault = true and one [[rules]] table holding id, description,
// regex and keywords, and nothing else), and that rule matches both a
// post-quantum age private key and a legacy one, while refusing a post-quantum
// prefix whose data part is one character short. The fake keys are built at run time so this file holds no
// key-shaped literal gitleaks itself would flag.
func TestDevGitleaksConfigAddsThePostQuantumAgeRule(t *testing.T) {
	t.Parallel()

	if files := trackedFiles(t); !slices.Contains(files, gitleaksPQConfigPath) {
		t.Fatalf("git tracks no %s, want the repository gitleaks configuration that extends gitleaks' default rules with the post-quantum age private key rule (issue #975); it must live at a non-default path so no scan reads it implicitly", gitleaksPQConfigPath)
	}

	body, err := os.ReadFile(filepath.Join(moduleRoot(t), filepath.FromSlash(gitleaksPQConfigPath)))
	if err != nil {
		t.Fatalf("read %s: %v", gitleaksPQConfigPath, err)
	}

	entries := parseGitleaksConfig(string(body))

	t.Run("has only the shape that can add a rule", func(t *testing.T) {
		t.Parallel()

		// The whole shape is pinned, not a list of keys to avoid: with
		// [extend] useDefault = true a [[rules]] entry whose id equals a default
		// rule's is merged into that default rule, so an entry spelled
		// age-secret-key with a regex of its own, or with entropy = 9.0, stops
		// the legacy age key being reported while still holding only keys a
		// narrower check allowed.
		for _, problem := range gitleaksConfigProblems(string(body)) {
			t.Errorf("%s %s", gitleaksPQConfigPath, problem)
		}
	})

	t.Run("matches both age key shapes and refuses a short body", func(t *testing.T) {
		t.Parallel()

		// pqBody is an invented post-quantum age private key's Bech32 data
		// part: 52 characters of a 32-byte seed's data plus the 6 characters
		// of the checksum, never a real key. It repeats four letters of the
		// Bech32 alphabet, as ci/auditpublish/internal/publish/scan_test.go
		// does, so no key-shaped literal is committed.
		pqBody := strings.Repeat("Q9ZR", 14) + "Q9"
		if len(pqBody) != 58 {
			t.Fatalf("the invented post-quantum body is %d characters, want 58", len(pqBody))
		}

		cases := []struct {
			name string
			text string
			want bool
		}{
			{"a post-quantum age private key", "AGE-SECRET-KEY-PQ-1" + pqBody, true},
			{"a legacy age private key", "AGE-SECRET-KEY-1" + strings.Repeat("Q", 58), true},
			{"a post-quantum prefix with a 57-character body", "AGE-SECRET-KEY-PQ-1" + pqBody[:57], false},
		}

		var regexes []string

		for _, e := range entries {
			if e.table || !strings.EqualFold(e.key, "regex") {
				continue
			}

			value, ok := tomlStringValue(e.value)
			if !ok {
				t.Errorf("%s line %d holds regex = %q, want one TOML string literal this check can read", gitleaksPQConfigPath, e.line, e.value)

				continue
			}

			regexes = append(regexes, value)
		}

		if len(regexes) == 0 {
			t.Fatalf("%s holds no regex, want a rule that matches post-quantum and legacy age private keys (issue #975)", gitleaksPQConfigPath)
		}

		for _, expr := range regexes {
			re, err := regexp.Compile(expr)
			if err != nil {
				t.Errorf("%s's regex %q does not compile with Go's regexp (gitleaks uses RE2): %v", gitleaksPQConfigPath, expr, err)

				continue
			}

			ok := true

			for _, tc := range cases {
				if re.MatchString(tc.text) != tc.want {
					ok = false

					break
				}
			}

			if ok {
				return
			}
		}

		t.Errorf("%s's regexes %q match no rule that matches a post-quantum age private key and a legacy one while refusing a post-quantum prefix with a 57-character body (issue #975)", gitleaksPQConfigPath, regexes)
	})
}

// gitleaksConfigProblems returns every way src departs from the only shape the
// repository's gitleaks configuration may have, and nothing when it has it
// (issue #975). It runs on a whole configuration's text, so the test can hand it
// invented ones as well as dev/gitleaks.toml's.
//
// The configuration may only add. It extends gitleaks' embedded default rules
// ([extend] useDefault = true) and adds exactly one rule of its own, holding
// only id, description, regex and keywords. Everything else takes a report
// away. With useDefault a [[rules]] entry whose id equals a default rule's id
// is MERGED into that default rule, and the entry's regex, entropy,
// secretGroup and path replace the default's: an entry spelled age-secret-key
// with a regex that never matches, or with entropy = 9.0, silently stops the
// legacy age key being reported while looking like a rule of its own. A
// [[rules.required]] entry joins what a rule needs to report, an allowlist
// sub-table allows findings, and skipReport, disabledRules and [extend] url
// each silence them on their own. So the file's whole shape is pinned.
func gitleaksConfigProblems(src string) []string {
	entries := parseGitleaksConfig(src)

	var problems []string

	report := func(reason string) {
		problems = append(problems, reason)
	}

	reportLine := func(line int, format string, args ...any) {
		report(fmt.Sprintf("line %d: %s", line, fmt.Sprintf(format, args...)))
	}

	extendTables, ruleTables := 0, 0
	useDefault := "" // the value [extend] useDefault is set to, empty when it is not set
	haveRegex := false

	var ids []string

	// refused holds the sections of the tables already reported, whose keys add
	// no second problem for the same table.
	refused := map[string]bool{}

	for _, e := range entries {
		if e.table {
			switch e.header {
			case "[extend]":
				extendTables++

				if extendTables > 1 {
					reportLine(e.line, "declares [extend] a second time, want exactly one [extend] table")
				}
			case "[[rules]]":
				ruleTables++

				if ruleTables > 1 {
					reportLine(e.line, "declares a second [[rules]] table, want exactly one rule: every further rule is one more line that can silence a finding")
				}
			default:
				refused[e.section] = true
				reportLine(e.line, "declares the table %s, want only [extend] and one [[rules]]: [[rules.required]] joins what a rule needs to report, [[rules.allowlists]] and [rules.allowlist] allow findings, and an [extend] sub-table overrides gitleaks' default rules", e.header)
			}

			continue
		}

		if refused[e.section] {
			continue
		}

		switch e.section {
		case "extend":
			switch {
			case e.key != "useDefault":
				reportLine(e.line, "sets [extend] %s, want [extend] to hold only useDefault = true: any other key replaces or overrides gitleaks' default rules", e.key)
			case strings.TrimSpace(e.value) != "true":
				reportLine(e.line, "sets [extend] useDefault = %s, want true: the configuration adds its rule to gitleaks' default rules rather than replacing them", e.value)
				useDefault = strings.TrimSpace(e.value)
			default:
				useDefault = "true"
			}
		case "rules":
			switch e.key {
			case "id":
				value, ok := tomlStringValue(e.value)
				if !ok {
					reportLine(e.line, "holds id = %s, want one TOML string literal this check can read", e.value)

					continue
				}

				ids = append(ids, value)
			case "regex":
				haveRegex = true
			case "description", "keywords":
			default:
				reportLine(e.line, "sets [[rules]] %s, want the rule to hold only id, description, regex and keywords: entropy, secretGroup, path and skipReport each take findings away, and an id naming a default rule overrides it", e.key)
			}
		default:
			reportLine(e.line, "sets %s outside [extend] and [[rules]], want the key in one of those two tables", e.key)
		}
	}

	if extendTables == 0 {
		report("holds no [extend] table, want [extend] useDefault = true: the configuration extends gitleaks' default rules rather than replacing them")
	} else if useDefault == "" {
		report("holds no [extend] useDefault = true, want the configuration to extend gitleaks' default rules")
	}

	if ruleTables == 0 {
		report("holds no [[rules]] table, want exactly one rule, the post-quantum and legacy age private key rule (issue #975)")
	}

	for _, id := range ids {
		if id != gitleaksPQRuleID {
			report("gives a rule the id " + strconv.Quote(id) + ", want exactly " + strconv.Quote(gitleaksPQRuleID) + ": under [extend] useDefault = true a [[rules]] entry whose id equals a gitleaks default rule's id is merged into that default rule, and its regex, entropy, secretGroup and path replace the default's, which stops the default's match being reported")
		}
	}

	if ruleTables > 0 && len(ids) == 0 {
		report("holds no [[rules]] id, want exactly " + strconv.Quote(gitleaksPQRuleID))
	}

	if ruleTables > 0 && !haveRegex {
		report("holds no [[rules]] regex, want the rule to name the key shape it matches")
	}

	return problems
}

// inventedGitleaksExtend is the [extend] table of the invented configurations
// below: the one shape gitleaksConfigProblems allows.
const inventedGitleaksExtend = "[extend]\nuseDefault = true\n\n"

// inventedGitleaksRule returns a [[rules]] table of the shape
// gitleaksConfigProblems allows, for id, holding only the keys it may hold.
func inventedGitleaksRule(id string) string {
	return "[[rules]]\n" +
		"id = " + strconv.Quote(id) + "\n" +
		"description = \"an invented rule\"\n" +
		"regex = '''INVENTED-NEVER-MATCHES'''\n" +
		"keywords = [\"invented-\"]\n"
}

// TestGitleaksConfigShapeRefusesAnOverride pins gitleaksConfigProblems with
// invented configurations: each departs from the shape in one way that stops a
// rule reporting, and must be refused with the offending key named, while one
// holding the shape the file must have is accepted, so the check is not
// vacuously refusing everything. The repository's own file is the other end of
// that, in TestDevGitleaksConfigAddsThePostQuantumAgeRule.
func TestGitleaksConfigShapeRefusesAnOverride(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		// wantRefused says whether gitleaksConfigProblems must refuse src.
		wantRefused bool
		// wantFragment is what the refusal must name.
		wantFragment string
	}{
		{
			name: "the shape the repository's configuration has",
			src:  inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID),
		},
		{
			name:         "a rule that takes a default rule's id",
			src:          inventedGitleaksExtend + inventedGitleaksRule("age-secret-key"),
			wantRefused:  true,
			wantFragment: "\"age-secret-key\"",
		},
		{
			name:         "a rule that sets entropy",
			src:          inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID) + "entropy = 9.0\n",
			wantRefused:  true,
			wantFragment: "[[rules]] entropy",
		},
		{
			name:         "a rule that sets secretGroup",
			src:          inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID) + "secretGroup = 1\n",
			wantRefused:  true,
			wantFragment: "[[rules]] secretGroup",
		},
		{
			name:         "a rule that sets skipReport",
			src:          inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID) + "skipReport = true\n",
			wantRefused:  true,
			wantFragment: "[[rules]] skipReport",
		},
		{
			name:         "a rule with a required sub-table",
			src:          inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID) + "[[rules.required]]\nid = \"invented\"\n",
			wantRefused:  true,
			wantFragment: "[[rules.required]]",
		},
		{
			name:         "a rule with an allowlist sub-table",
			src:          inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID) + "[[rules.allowlists]]\npaths = ['''invented''']\n",
			wantRefused:  true,
			wantFragment: "[[rules.allowlists]]",
		},
		{
			name:         "a second rule",
			src:          inventedGitleaksExtend + inventedGitleaksRule(gitleaksPQRuleID) + inventedGitleaksRule(gitleaksPQRuleID),
			wantRefused:  true,
			wantFragment: "second [[rules]] table",
		},
		{
			name:         "an extra key in [extend]",
			src:          "[extend]\nuseDefault = true\ndisabledRules = [\"age-secret-key\"]\n\n" + inventedGitleaksRule(gitleaksPQRuleID),
			wantRefused:  true,
			wantFragment: "[extend] disabledRules",
		},
		{
			name:         "an [extend] that does not extend the defaults",
			src:          "[extend]\nuseDefault = false\n\n" + inventedGitleaksRule(gitleaksPQRuleID),
			wantRefused:  true,
			wantFragment: "useDefault = false",
		},
		{
			name:         "a configuration that only extends the defaults",
			src:          inventedGitleaksExtend,
			wantRefused:  true,
			wantFragment: "holds no [[rules]] table",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := gitleaksConfigProblems(tc.src)

			if !tc.wantRefused {
				if len(problems) != 0 {
					t.Fatalf("gitleaksConfigProblems refused an invented configuration of the shape %s must have: %q", gitleaksPQConfigPath, problems)
				}

				return
			}

			if len(problems) == 0 {
				t.Fatalf("gitleaksConfigProblems accepted an invented configuration with %s, want it refused:\n%s", tc.name, tc.src)
			}

			if !slices.ContainsFunc(problems, func(problem string) bool {
				return strings.Contains(problem, tc.wantFragment)
			}) {
				t.Errorf("gitleaksConfigProblems refused a configuration with %s with %q, want one problem naming %q", tc.name, problems, tc.wantFragment)
			}
		})
	}
}

// parseGitleaksConfig reads dev/gitleaks.toml into table headers and key/value
// assignments, stripping # comments outside TOML strings.
func parseGitleaksConfig(src string) []tomlEntry {
	var entries []tomlEntry

	section := ""

	for i, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(stripTOMLComment(raw))
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "[") {
			section = strings.TrimSpace(strings.TrimRight(strings.TrimLeft(line, "["), "]"))
			entries = append(entries, tomlEntry{line: i + 1, section: section, header: line, table: true})

			continue
		}

		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}

		entries = append(entries, tomlEntry{
			line:    i + 1,
			section: section,
			key:     strings.Trim(strings.TrimSpace(key), `"'`),
			value:   strings.TrimSpace(value),
		})
	}

	return entries
}

// stripTOMLComment removes a # comment from one line of TOML, leaving # inside
// single- or double-quoted strings alone.
func stripTOMLComment(line string) string {
	var quote byte

	triple := false
	escaped := false

	for i := 0; i < len(line); i++ {
		c := line[i]

		if escaped {
			escaped = false

			continue
		}

		if quote == '"' && c == '\\' && !triple {
			escaped = true

			continue
		}

		if triple {
			if c == quote && i+2 < len(line) && line[i+1] == quote && line[i+2] == quote {
				i += 2

				triple = false
				quote = 0
			}

			continue
		}

		if quote != 0 {
			if c == quote {
				quote = 0
			}

			continue
		}

		if c == '\'' || c == '"' {
			if i+2 < len(line) && line[i+1] == c && line[i+2] == c {
				i += 2

				quote = c
				triple = true

				continue
			}

			quote = c

			continue
		}

		if c == '#' {
			return line[:i]
		}
	}

	return line
}

// tomlStringValue extracts one TOML string literal from value, single- or
// double-quoted, one line; triple-quoted literals must close on the same line.
func tomlStringValue(value string) (string, bool) {
	value = strings.TrimSpace(value)

	for _, delim := range []string{"'''", `"""`, "'", `"`} {
		if !strings.HasPrefix(value, delim) || !strings.HasSuffix(value, delim) || len(value) < 2*len(delim) {
			continue
		}

		inner := value[len(delim) : len(value)-len(delim)]

		if delim == `"` || delim == `"""` {
			unquoted, err := strconv.Unquote(`"` + inner + `"`)
			if err != nil {
				return "", false
			}

			return unquoted, true
		}

		return inner, true
	}

	return "", false
}
