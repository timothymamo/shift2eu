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

	// postQuantumAgeKeyPrefix is the constant prefix of a post-quantum age
	// private key; legacyAgeKeyPrefix is the legacy age private key's. The
	// keyword check compares against the lower-cased constant prefixes alone:
	// the body of an invented key is no guide to what a real key holds.
	postQuantumAgeKeyPrefix        = "AGE-SECRET-KEY-PQ-1"
	legacyAgeKeyPrefix             = "AGE-SECRET-KEY-1"
	postQuantumAgeKeyKeywordPrefix = "age-secret-key-pq-1"
	legacyAgeKeyKeywordPrefix      = "age-secret-key-1"

	// bech32Alphabet is the 32-character Bech32 alphabet age private keys use.
	bech32Alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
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
// regex and keywords, and nothing else), and the rule with id age-secret-key-pq
// reports post-quantum keys in any case and lower-case legacy keys; upper-case
// legacy keys stay with the default rule, reached by a keyword that appears in
// it (gitleaksPQRuleProblems). The fake keys are built at run time so this file
// holds no key-shaped literal gitleaks itself would flag.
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

	t.Run("reports post-quantum keys in any case and lower-case legacy keys; upper-case legacy keys stay with the default rule, and a keyword reaches it", func(t *testing.T) {
		t.Parallel()

		if got := len(ageKeyBody()); got != 58 {
			t.Fatalf("the invented age key body is %d characters, want 58", got)
		}

		for _, problem := range gitleaksPQRuleProblems(gitleaksRules(entries), postQuantumAgeKeyCases()) {
			t.Errorf("%s %s", gitleaksPQConfigPath, problem)
		}
	})
}

// ageKeyBody is an invented age private key's Bech32 data part: 52 characters
// of a 32-byte seed's data plus the 6 characters of the checksum, never a real
// key. It covers the whole Bech32 alphabet, its 32 characters plus its first
// 26, so a rule that narrows the character class cannot pass, and is built at
// run time so this file holds no key-shaped literal.
func ageKeyBody() string {
	return bech32Alphabet + bech32Alphabet[:58-len(bech32Alphabet)]
}

// postQuantumAgeKey is the post-quantum age private key the added rule must
// report.
func postQuantumAgeKey() string {
	return postQuantumAgeKeyPrefix + strings.ToUpper(ageKeyBody())
}

// legacyAgeKey is an invented legacy age private key, which gitleaks' default
// age-secret-key rule already reports: the added rule must leave it alone.
func legacyAgeKey() string {
	return legacyAgeKeyPrefix + strings.ToUpper(ageKeyBody())
}

// lowerCaseLegacyAgeKey is the lower-case legacy age private key gitleaks'
// case-sensitive default rule misses: the added rule must report it too, so no
// legacy key goes unreported and each is one finding.
func lowerCaseLegacyAgeKey() string {
	return strings.ToLower(legacyAgeKeyPrefix) + ageKeyBody()
}

// gitleaksRegexCase is one text the added rule's regex is tried on, and whether
// the regex must match it.
type gitleaksRegexCase struct {
	name string
	text string
	want bool
}

// postQuantumAgeKeyCases returns the texts the added rule's regex is tried on:
// a post-quantum age private key, upper- and lower-cased, and a lower-case
// legacy age private key, which it must report; an upper-case legacy age
// private key, which gitleaks' case-sensitive default rule reports and it must
// not; and a post-quantum prefix whose body is one character short, which it
// must not.
func postQuantumAgeKeyCases() []gitleaksRegexCase {
	return []gitleaksRegexCase{
		{name: "a post-quantum age private key", text: postQuantumAgeKey(), want: true},
		{name: "a lower-cased post-quantum age private key", text: strings.ToLower(postQuantumAgeKey()), want: true},
		{name: "a lower-cased legacy age private key", text: lowerCaseLegacyAgeKey(), want: true},
		{name: "a legacy age private key", text: legacyAgeKey(), want: false},
		{name: "a post-quantum prefix with a 57-character body", text: postQuantumAgeKeyPrefix + strings.ToUpper(ageKeyBody())[:57], want: false},
		{name: "a lower-case legacy prefix with a 57-character body", text: strings.ToLower(legacyAgeKeyPrefix) + ageKeyBody()[:57], want: false},
	}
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
				reportLine(e.line, "declares the table %s, want only [extend] and one [[rules]] written in the plain one-line form `[extend]` and `[[rules]]`: [[rules.required]] joins what a rule needs to report, [[rules.allowlists]] and [rules.allowlist] allow findings, and an [extend] sub-table overrides gitleaks' default rules", e.header)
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
			case "description":
			case "keywords":
				if _, ok := tomlStringArrayValue(e.value); !ok {
					reportLine(e.line, "holds keywords = %s, want the plain one-line form keywords = [\"...\"] on one line without a trailing comma, the only array shape this check reads", e.value)
				}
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
		report("holds no [[rules]] table, want exactly one rule, the post-quantum age private key rule (issue #975)")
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

// gitleaksProblems returns every problem with the configuration src holds: the
// shape gitleaksConfigProblems allows, then the reporting gitleaksPQRuleProblems
// requires of the age-secret-key-pq rule on postQuantumAgeKeyCases (post-quantum
// keys in any case and lower-case legacy keys; upper-case legacy keys stay with
// the default rule). The tests hand it invented configurations as well as
// dev/gitleaks.toml's.
func gitleaksProblems(src string) []string {
	return append(
		gitleaksConfigProblems(src),
		gitleaksPQRuleProblems(gitleaksRules(parseGitleaksConfig(src)), postQuantumAgeKeyCases())...,
	)
}

// gitleaksRule is one [[rules]] table this check reads from a gitleaks
// configuration: its id, its regex and its keywords.
type gitleaksRule struct {
	id           string
	regex        string
	haveRegex    bool
	keywords     []string
	haveKeywords bool
}

// gitleaksRules reads every [[rules]] table out of the parsed entries. A key
// this check cannot read leaves its field unset, which is a problem of its own.
func gitleaksRules(entries []tomlEntry) []gitleaksRule {
	var rules []gitleaksRule

	for _, e := range entries {
		if e.table {
			if e.header == "[[rules]]" {
				rules = append(rules, gitleaksRule{})
			}

			continue
		}

		if e.section != "rules" || len(rules) == 0 {
			continue
		}

		rule := &rules[len(rules)-1]

		switch {
		case strings.EqualFold(e.key, "id"):
			if value, ok := tomlStringValue(e.value); ok {
				rule.id = value
			}
		case strings.EqualFold(e.key, "regex"):
			if value, ok := tomlStringValue(e.value); ok {
				rule.regex, rule.haveRegex = value, true
			}
		case strings.EqualFold(e.key, "keywords"):
			if value, ok := tomlStringArrayValue(e.value); ok {
				rule.keywords, rule.haveKeywords = value, true
			}
		}
	}

	return rules
}

// gitleaksPQRuleProblems returns every way the [[rules]] table whose id is
// gitleaksPQRuleID fails to report a post-quantum age private key, and nothing
// when it reports it (issue #975).
//
// Only that rule is read. It must match the post-quantum key, upper- and
// lower-cased, and the lower-case legacy key, and leave the upper-case legacy
// key to gitleaks' case-sensitive default age-secret-key rule: a rule matching
// that one too would report it twice, and a legacy false positive would need
// one .gitleaksignore fingerprint per rule id. It must also hold keywords that
// reach both the post-quantum and the lower-case legacy key's constant prefix,
// because gitleaks prefilters on keywords: a misspelt one silently stops the
// rule running.
func gitleaksPQRuleProblems(rules []gitleaksRule, cases []gitleaksRegexCase) []string {
	var problems []string

	report := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	var rule *gitleaksRule

	for i := range rules {
		if rules[i].id == gitleaksPQRuleID {
			rule = &rules[i]

			break
		}
	}

	if rule == nil {
		report("holds no [[rules]] table whose id is %q, want the post-quantum age private key rule (issue #975)", gitleaksPQRuleID)

		return problems
	}

	switch re, err := regexp.Compile(rule.regex); {
	case !rule.haveRegex:
		report("the rule %q holds no regex this check can read, want the one that matches a post-quantum age private key", gitleaksPQRuleID)
	case err != nil:
		report("the rule %q's regex %q does not compile with Go's regexp (gitleaks uses RE2): %v", gitleaksPQRuleID, rule.regex, err)
	default:
		for _, tc := range cases {
			switch {
			case tc.want && !re.MatchString(tc.text):
				report("the rule %q's regex %q does not match %s, want it to", gitleaksPQRuleID, rule.regex, tc.name)
			case !tc.want && re.MatchString(tc.text):
				report("the rule %q's regex %q matches %s, want it not to", gitleaksPQRuleID, rule.regex, tc.name)
			}
		}
	}

	if !rule.haveKeywords || len(rule.keywords) == 0 {
		report("the rule %q holds no keywords, want keywords that reach both a post-quantum age private key and a lower-case legacy age private key: gitleaks runs a rule only on text holding one of its keywords", gitleaksPQRuleID)
	} else {
		reaches := func(prefix string) bool {
			return slices.ContainsFunc(rule.keywords, func(keyword string) bool {
				k := strings.ToLower(keyword)

				return k != "" && strings.Contains(prefix, k)
			})
		}

		switch {
		case !reaches(postQuantumAgeKeyKeywordPrefix):
			report("the rule %q holds the keywords %q, none of which reaches a post-quantum age private key's constant prefix %q, want one that does: gitleaks runs a rule only on text holding one of its keywords, so a misspelt one stops the rule running", gitleaksPQRuleID, rule.keywords, postQuantumAgeKeyKeywordPrefix)
		case !reaches(legacyAgeKeyKeywordPrefix):
			report("the rule %q holds the keywords %q, none of which reaches a lower-case legacy age private key's constant prefix %q, want one that does: gitleaks' default age-secret-key rule is case-sensitive, so this rule must also run on the lower-case legacy key", gitleaksPQRuleID, rule.keywords, legacyAgeKeyKeywordPrefix)
		}
	}

	return problems
}

// inventedGitleaksExtend is the [extend] table of the invented configurations
// below: the one shape gitleaksConfigProblems allows.
const inventedGitleaksExtend = "[extend]\nuseDefault = true\n\n"

// inventedGitleaksRegex matches the post-quantum age key shape and the
// lower-case legacy age key, the regex the repository's rule must hold.
const inventedGitleaksRegex = "(?i:AGE-SECRET-KEY-PQ-1[QPZRY9X8GF2TVDW0S3JN54KHCE6MUA7L]{58})|age-secret-key-1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{58}"

// inventedGitleaksRule returns a [[rules]] table of the shape
// gitleaksConfigProblems allows and the content gitleaksPQRuleProblems requires,
// for id: its regex reports postQuantumAgeKey and only that, and its keyword
// appears in it.
func inventedGitleaksRule(id string) string {
	return inventedGitleaksRuleWith(id, inventedGitleaksRegex, `["age-secret-key-pq-", "age-secret-key-1"]`)
}

// inventedGitleaksRuleWith returns the same table with its regex and keywords
// written as given, for the cases that depart from what the rule must hold.
func inventedGitleaksRuleWith(id, regex, keywords string) string {
	return "[[rules]]\n" +
		"id = " + strconv.Quote(id) + "\n" +
		"description = \"an invented rule\"\n" +
		"regex = '''" + regex + "'''\n" +
		"keywords = " + keywords + "\n"
}

// TestGitleaksConfigShapeRefusesAnOverride pins gitleaksProblems with invented
// configurations: each departs from the shape, or from what the post-quantum
// rule must report, in one way that stops a rule reporting, and must be refused
// with the offending key or text named, while one holding the shape and content
// the file must have is accepted, so the check is not vacuously refusing
// everything. The repository's own file is the other end of that, in
// TestDevGitleaksConfigAddsThePostQuantumAgeRule.
func TestGitleaksConfigShapeRefusesAnOverride(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		// wantRefused says whether gitleaksProblems must refuse src.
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
			name:         "a rule whose keyword appears in no post-quantum key",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, inventedGitleaksRegex, `["invented-"]`),
			wantRefused:  true,
			wantFragment: "holds the keywords",
		},
		{
			name:         "a rule with no keywords",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, inventedGitleaksRegex, `[]`),
			wantRefused:  true,
			wantFragment: "holds no keywords",
		},
		{
			name:         "a rule whose regex matches a legacy age key too",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, `(?i)AGE-SECRET-KEY-(?:PQ-)?1[QPZRY9X8GF2TVDW0S3JN54KHCE6MUA7L]{58}`, `["age-secret-key-pq-", "age-secret-key-1"]`),
			wantRefused:  true,
			wantFragment: "matches a legacy age private key",
		},
		{
			name:         "a rule whose regex narrows the character class to part of the Bech32 alphabet",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, `(?i)AGE-SECRET-KEY-PQ-1[Q9ZR]{58}`, `["age-secret-key-pq-", "age-secret-key-1"]`),
			wantRefused:  true,
			wantFragment: "does not match a post-quantum age private key",
		},
		{
			name:         "a rule whose regex matches no post-quantum age key",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, `INVENTED-NEVER-MATCHES`, `["age-secret-key-pq-", "age-secret-key-1"]`),
			wantRefused:  true,
			wantFragment: "does not match a post-quantum age private key",
		},
		{
			name:         "a rule whose keyword is from an invented key's body",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, inventedGitleaksRegex, `["q9zrq9zr"]`),
			wantRefused:  true,
			wantFragment: "holds the keywords",
		},
		{
			name:         "a rule whose keywords reach a post-quantum key but not a lower-case legacy key",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, inventedGitleaksRegex, `["age-secret-key-pq-"]`),
			wantRefused:  true,
			wantFragment: "lower-case legacy age private key",
		},
		{
			name:         "a table header spelled [[ rules ]]",
			src:          inventedGitleaksExtend + "[[ rules ]]\nid = \"age-secret-key-pq\"\ndescription = \"an invented rule\"\nregex = '''" + inventedGitleaksRegex + "'''\nkeywords = [\"age-secret-key-pq-\", \"age-secret-key-1\"]\n",
			wantRefused:  true,
			wantFragment: "plain one-line form",
		},
		{
			name:         "a keywords array across several lines",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, inventedGitleaksRegex, "[\n  \"age-secret-key-pq-\",\n  \"age-secret-key-1\"\n]"),
			wantRefused:  true,
			wantFragment: `keywords = ["..."] on one line`,
		},
		{
			name:         "a keywords array with a trailing comma",
			src:          inventedGitleaksExtend + inventedGitleaksRuleWith(gitleaksPQRuleID, inventedGitleaksRegex, `["age-secret-key-pq-", "age-secret-key-1",]`),
			wantRefused:  true,
			wantFragment: `keywords = ["..."] on one line`,
		},
		{
			name:         "a regex opened as a multi-line string",
			src:          inventedGitleaksExtend + "[[rules]]\nid = \"age-secret-key-pq\"\ndescription = \"an invented rule\"\nregex = '''\nkeywords = [\"age-secret-key-pq-\", \"age-secret-key-1\"]\n",
			wantRefused:  true,
			wantFragment: "holds no regex this check can read",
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

			problems := gitleaksProblems(tc.src)

			if !tc.wantRefused {
				if len(problems) != 0 {
					t.Fatalf("gitleaksProblems refused an invented configuration of the shape %s must have: %q", gitleaksPQConfigPath, problems)
				}

				return
			}

			if len(problems) == 0 {
				t.Fatalf("gitleaksProblems accepted an invented configuration with %s, want it refused:\n%s", tc.name, tc.src)
			}

			if !slices.ContainsFunc(problems, func(problem string) bool {
				return strings.Contains(problem, tc.wantFragment)
			}) {
				t.Errorf("gitleaksProblems refused a configuration with %s with %q, want one problem naming %q", tc.name, problems, tc.wantFragment)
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
// A value that opens a triple-quoted multi-line string but does not close it is
// unreadable, never a one-character string.
func tomlStringValue(value string) (string, bool) {
	value = strings.TrimSpace(value)

	for _, delim := range []string{"'''", `"""`} {
		if !strings.HasPrefix(value, delim) {
			continue
		}

		if !strings.HasSuffix(value, delim) || len(value) < 2*len(delim) {
			return "", false
		}

		inner := value[len(delim) : len(value)-len(delim)]

		if delim == `"""` {
			unquoted, err := strconv.Unquote(`"` + inner + `"`)
			if err != nil {
				return "", false
			}

			return unquoted, true
		}

		return inner, true
	}

	for _, delim := range []string{"'", `"`} {
		if !strings.HasPrefix(value, delim) || !strings.HasSuffix(value, delim) || len(value) < 2*len(delim) {
			continue
		}

		inner := value[len(delim) : len(value)-len(delim)]

		if delim == `"` {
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

// tomlStringArrayValue extracts the contents of one one-line TOML array of
// string literals from value, the only array shape the configuration may hold.
func tomlStringArrayValue(value string) ([]string, bool) {
	value = strings.TrimSpace(value)
	if len(value) < 2 || !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil, false
	}

	inner := strings.TrimSpace(value[1 : len(value)-1])
	if inner == "" {
		return nil, true
	}

	var (
		values []string
		item   strings.Builder
		quote  byte
	)

	flush := func() bool {
		s, ok := tomlStringValue(item.String())
		if !ok {
			return false
		}

		values = append(values, s)
		item.Reset()

		return true
	}

	for i := 0; i < len(inner); i++ {
		c := inner[i]

		switch {
		case quote != 0:
			item.WriteByte(c)

			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
			item.WriteByte(c)
		case c == ',':
			if !flush() {
				return nil, false
			}
		default:
			item.WriteByte(c)
		}
	}

	if quote != 0 || !flush() {
		return nil, false
	}

	return values, true
}
