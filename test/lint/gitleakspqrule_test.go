package lint_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// gitleaksPQConfigPath is the repository's gitleaks configuration: a
// non-default path, passed explicitly with --config to every gitleaks run,
// because gitleaks reads a repository-root .gitleaks.toml implicitly and that
// could silence rules (issue #975).
const gitleaksPQConfigPath = "dev/gitleaks.toml"

// tomlEntry is one table header or key/value assignment this check reads from
// dev/gitleaks.toml. The module adds no TOML library, so the file is read line
// by line, with comments stripped, which is all its shape needs.
type tomlEntry struct {
	line    int
	section string
	key     string
	value   string
	table   bool
}

// TestDevGitleaksConfigAddsThePostQuantumAgeRule pins the repository's gitleaks
// configuration (issue #975): git tracks dev/gitleaks.toml, it extends
// gitleaks' default rules with [extend] useDefault = true, it adds no allowlist
// or path and disables no rule (so it can only add findings, never hide one),
// and one of its rules matches both a post-quantum age private key and a legacy
// one, while refusing a post-quantum prefix whose data part is one character
// short. The fake keys are built at run time so this file holds no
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

	t.Run("extends the default rules", func(t *testing.T) {
		t.Parallel()

		for _, e := range entries {
			if e.table || !strings.EqualFold(e.section, "extend") || !strings.EqualFold(e.key, "useDefault") {
				continue
			}

			if strings.TrimSpace(e.value) == "true" {
				return
			}

			t.Fatalf("%s line %d sets [extend] useDefault = %q, want true: the configuration adds its rule to gitleaks' default rules", gitleaksPQConfigPath, e.line, e.value)
		}

		t.Errorf("%s holds no [extend] useDefault = true, want the configuration to extend gitleaks' default rules rather than replace them", gitleaksPQConfigPath)
	})

	t.Run("adds no allowlist, disabled rule or path", func(t *testing.T) {
		t.Parallel()

		for _, e := range entries {
			if e.table {
				if strings.Contains(strings.ToLower(e.section), "allowlist") {
					t.Errorf("%s line %d declares the table [%s], want no allowlist table: the configuration may only add rules, never allow or silence one", gitleaksPQConfigPath, e.line, e.section)
				}

				continue
			}

			key := strings.ToLower(e.key)

			switch key {
			case "disabledrules":
				t.Errorf("%s line %d sets disabledRules, want no rule disabled: the configuration may only add rules", gitleaksPQConfigPath, e.line)
			case "allowlist", "allowlists":
				t.Errorf("%s line %d sets %s, want no allowlist: the configuration may only add rules", gitleaksPQConfigPath, e.line, e.key)
			case "path", "paths":
				t.Errorf("%s line %d sets %s, want no path or paths key: the configuration may only add rules", gitleaksPQConfigPath, e.line, e.key)
			case "url":
				if strings.EqualFold(e.section, "extend") {
					t.Errorf("%s line %d sets [extend] url, want the configuration to extend gitleaks' embedded default rules, not a remote configuration", gitleaksPQConfigPath, e.line)
				}
			}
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
			entries = append(entries, tomlEntry{line: i + 1, section: section, table: true})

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
