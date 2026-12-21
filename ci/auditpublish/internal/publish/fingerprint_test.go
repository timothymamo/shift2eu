package publish_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// fingerprintPrefix is the versioned prefix of a fingerprint's digest input.
// The ADR writes it once; the tests build the input from it rather than from an
// implementation's output.
const fingerprintPrefix = "shift2eu-audit-fingerprint/v2"

// legacyFingerprintPrefix is the version-1 prefix: no v2 fingerprint may equal
// a digest under it.
const legacyFingerprintPrefix = "shift2eu-audit-fingerprint/v1"

// globalFingerprintChecks are the five checks whose file and anchor leave the
// v2 input (ADR 0040, amendment of issue #1042).
var globalFingerprintChecks = map[string]bool{
	"scorecard":              true,
	"scorecard-admin":        true,
	"dependencies":           true,
	"binary-vulnerabilities": true,
	"image-scan":             true,
}

// judgedFingerprintChecks are the eight checks the model judges, whose rule
// leaves the v2 input (issue #1067).
var judgedFingerprintChecks = map[string]bool{
	"release-integrity":   true,
	"image-pull":          true,
	"image-runtime":       true,
	"hostile-inventories": true,
	"fuzzing":             true,
	"supply-chain":        true,
	"tree-review":         true,
	"agent-surface":       true,
}

// fingerprintInput is the ADR's v2 digest input: the versioned prefix, then the
// check, the rule, the file and the anchor, each after a NUL byte. The five
// global checks leave the file and anchor empty, and the eight judged checks
// leave the rule empty.
func fingerprintInput(check, rule, file, anchor string) []byte {
	if globalFingerprintChecks[check] {
		file, anchor = "", ""
	}

	if judgedFingerprintChecks[check] {
		rule = ""
	}

	return []byte(fingerprintPrefix + "\x00" + check + "\x00" + rule + "\x00" + file + "\x00" + anchor)
}

// legacyFingerprintInput is the v1 digest input for a rule, file and sink.
func legacyFingerprintInput(rule, file, sink string) []byte {
	return []byte(legacyFingerprintPrefix + "\x00" + rule + "\x00" + file + "\x00" + sink)
}

// legacyV1Fingerprint returns the v1 plain fingerprint of a rule, file and
// sink: the digest a False positives row of an earlier report holds.
func legacyV1Fingerprint(rule, file, sink string) publish.Fingerprint {
	sum := sha256.Sum256(legacyFingerprintInput(rule, file, sink))

	return publish.Fingerprint("fp-" + hex.EncodeToString(sum[:6]))
}

// vectorFinding returns the finding of one of the spec's test vectors A-E.
func vectorFinding(letter string) publish.Finding {
	switch letter {
	case "A":
		return publish.Finding{
			Check: "workflows", Rule: "zizmor:obfuscation",
			File: ".github/workflows/ci.yml", Line: 505, Sink: "contains",
			Anchor: "jobs.release-tag-rule", Severity: sevLow, Confirmed: true,
			Category: catConfiguration, Scenario: "x", Fix: "a fix",
		}
	case "B":
		return publish.Finding{
			Check: "workflows", Rule: "zizmor:dangerous-triggers",
			File: ".github/workflows/audit-paths.yml", Line: 12, Sink: "on",
			Anchor: "", Severity: sevLow, Confirmed: true,
			Category: catConfiguration, Scenario: "x", Fix: "a fix",
		}
	case "C":
		return publish.Finding{
			Check: "scorecard", Rule: "scorecard:Maintained",
			File: "README.md", Line: 0, Sink: "score",
			Anchor: "", Severity: sevInformational, Confirmed: true,
			Category: catHardening, Scenario: "x", Fix: "a fix",
		}
	case "D":
		return publish.Finding{
			Check: "dependencies", Rule: "GO-2026-1234",
			File: "go.mod", Line: 0, Sink: "module",
			Anchor: "", Severity: sevLow, Confirmed: true,
			Category: catDependency, Scenario: "x", Fix: "a fix",
		}
	default:
		return publish.Finding{
			Check: "tree-review", Rule: "unbounded-read",
			File: "internal/cli/run.go", Line: 0, Sink: "os.Open",
			Anchor: "run", Severity: sevLow, Confirmed: true,
			Category: catHardening, Scenario: "x", Fix: "a fix",
		}
	}
}

// vectorFingerprints are the plain fingerprints of the spec's vectors A-E.
var vectorFingerprints = map[string]publish.Fingerprint{
	"A": "fp-1a8b7e66e087",
	"B": "fp-f5514089aa6b",
	"C": "fp-2fe0c5968ff1",
	"D": "fp-5f552e10aa39",
	// tree-review is a judged check: the rule unbounded-read is left out.
	"E": "fp-5f0aec575723",
}

// testKeyBytes is an invented key of the runbook's minimum length: the bytes of
// a phrase, so the scan tests can find them in a text. It is no credential.
const testKeyBytes = "please-do-not-use-this-key-abcdefgh"

// testKey returns a FingerprintKey over testKeyBytes.
func testKey(t *testing.T) publish.FingerprintKey {
	t.Helper()

	key, err := publish.NewFingerprintKey([]byte(testKeyBytes))
	if err != nil {
		t.Fatalf("NewFingerprintKey over %d bytes: %v", len(testKeyBytes), err)
	}

	return key
}

// TestPlainFingerprintIsTheFirstSixBytesOfTheDigest pins the v2 digest input and
// the spec's test vectors A-E: fp- and the first six bytes of SHA-256 over
// "shift2eu-audit-fingerprint/v2", NUL, check, NUL, rule, NUL, file, NUL,
// anchor, with file and anchor empty for the five global checks and the rule
// empty for the eight judged checks (vector E, tree-review, leaves
// unbounded-read out).
func TestPlainFingerprintIsTheFirstSixBytesOfTheDigest(t *testing.T) {
	t.Parallel()

	shape := regexp.MustCompile(`^fp-[0-9a-f]{12}$`)

	for _, letter := range []string{"A", "B", "C", "D", "E"} {
		t.Run("vector "+letter, func(t *testing.T) {
			t.Parallel()

			f := vectorFinding(letter)
			want := vectorFingerprints[letter]

			sum := sha256.Sum256(fingerprintInput(f.Check, f.Rule, f.File, f.Anchor))
			computed := publish.Fingerprint("fp-" + hex.EncodeToString(sum[:6]))

			got := publish.PlainFingerprint(f)
			if got != want {
				t.Errorf("PlainFingerprint(vector %s) = %q, want %q", letter, got, want)
			}

			if got != computed {
				t.Errorf("PlainFingerprint(vector %s) = %q, want %q: fp- and the first six bytes of SHA-256 over the v2 input", letter, got, computed)
			}

			if !shape.MatchString(string(got)) {
				t.Errorf("PlainFingerprint(vector %s) = %q, want fp- and 12 lowercase hex characters", letter, got)
			}
		})
	}
}

// TestFingerprintStableUnderRewording pins security property 1: no field but
// the check, rule, file and anchor is an input of either digest, so a finding
// keeps its fingerprint when the prose, sink, line, severity or placement
// changes.
func TestFingerprintStableUnderRewording(t *testing.T) {
	t.Parallel()

	base := vectorFinding("A")
	wantPlain := publish.PlainFingerprint(base)

	key := testKey(t)
	wantKeyed, err := publish.KeyedFingerprint(key, base)
	if err != nil {
		t.Fatalf("KeyedFingerprint: %v", err)
	}

	reworded := base
	reworded.Sink = "contains()"
	reworded.Line = 514
	reworded.Scenario = "y"
	reworded.Severity = sevInformational
	reworded.Dismissal = "a dismissal"
	reworded.Private = !base.Private
	reworded.Evidence = "other evidence"
	reworded.Fix = "other fix"

	if got := publish.PlainFingerprint(reworded); got != wantPlain {
		t.Errorf("PlainFingerprint of the reworded finding = %q, want %q: only check, rule, file and anchor are inputs", got, wantPlain)
	}

	if got, err := publish.KeyedFingerprint(key, reworded); err != nil {
		t.Fatalf("KeyedFingerprint of the reworded finding: %v", err)
	} else if got != wantKeyed {
		t.Errorf("KeyedFingerprint of the reworded finding = %q, want %q: the same four parts must keep the keyed digest", got, wantKeyed)
	}
}

// TestFingerprintEveryPartCounts pins security property 1: the check, the rule,
// the file and the anchor each enter the digest, so changing any one of them
// gives another fingerprint.
func TestFingerprintEveryPartCounts(t *testing.T) {
	t.Parallel()

	base := vectorFinding("A")
	baseFingerprint := publish.PlainFingerprint(base)

	changed := map[string]publish.Finding{
		"only the check":  func() publish.Finding { f := base; f.Check = "supply-chain"; return f }(),
		"only the rule":   func() publish.Finding { f := base; f.Rule = "zizmor:template-injection"; return f }(),
		"only the file":   func() publish.Finding { f := base; f.File = ".github/workflows/release.yml"; return f }(),
		"only the anchor": func() publish.Finding { f := base; f.Anchor = "jobs.other"; return f }(),
	}

	seen := map[publish.Fingerprint]string{baseFingerprint: "the base finding"}

	for name, f := range changed {
		got := publish.PlainFingerprint(f)

		if got == baseFingerprint {
			t.Errorf("%s gives the same fingerprint %q as the base finding: every part is an input", name, got)
		}

		if other, dup := seen[got]; dup {
			t.Errorf("%s and %s both give %q, want different fingerprints: every part is an input", name, other, got)
		}

		seen[got] = name
	}
}

// TestFingerprintGlobalChecksIgnoreFileAndAnchor pins the five global checks:
// their fingerprint is the check and rule alone, so the file the model cites
// and its anchor make no difference. A non-global check keeps both in its
// input.
func TestFingerprintGlobalChecksIgnoreFileAndAnchor(t *testing.T) {
	t.Parallel()

	globals := []struct {
		check, rule string
	}{
		{"scorecard", "scorecard:Maintained"},
		{"scorecard-admin", "scorecard:Branch-Protection"},
		{"dependencies", "GO-2026-1234"},
		{"binary-vulnerabilities", "GO-2026-1234"},
		{"image-scan", "CVE-2025-12345"},
	}

	for _, g := range globals {
		t.Run(g.check, func(t *testing.T) {
			t.Parallel()

			first := publish.Finding{Check: g.check, Rule: g.rule, File: "README.md", Anchor: ""}
			second := publish.Finding{Check: g.check, Rule: g.rule, File: "SECURITY.md", Anchor: "x"}

			if a, b := publish.PlainFingerprint(first), publish.PlainFingerprint(second); a != b {
				t.Errorf("PlainFingerprint of %s = %q with README.md and %q with SECURITY.md and anchor x, want one fingerprint: a global check ignores file and anchor", g.check, a, b)
			}
		})
	}

	if got := publish.PlainFingerprint(vectorFinding("C")); got != vectorFingerprints["C"] {
		t.Errorf("PlainFingerprint(vector C) = %q, want %q", got, vectorFingerprints["C"])
	}

	first := vectorFinding("A")
	second := first
	second.File = "README.md"
	second.Anchor = "x"

	if a, b := publish.PlainFingerprint(first), publish.PlainFingerprint(second); a == b {
		t.Errorf("workflows gives the same fingerprint %q with another file and anchor, want different: only the five global checks ignore them", a)
	}
}

// TestFingerprintJudgedChecksIgnoreRule pins issue #1067: the eight checks no
// tool stands behind are judged by the model, so the model's rule word is left
// out of the v2 input (rule empty). Three findings that differ only in their
// rule, the observed drift of one supply-chain finding across three runs,
// therefore share one plain and one keyed fingerprint, and each check keeps the
// v2 input with the rule empty.
func TestFingerprintJudgedChecksIgnoreRule(t *testing.T) {
	t.Parallel()

	driftRules := []string{
		"temporary-ruleset-bypass-unverified",
		"temporary-bypass-actor",
		"temporary-ruleset-bypass",
	}

	tests := []struct {
		name      string
		check     string
		wantPlain publish.Fingerprint
	}{
		{"release-integrity", "release-integrity", "fp-6e060376a533"},
		{"image-pull", "image-pull", "fp-0160e01047d5"},
		{"image-runtime", "image-runtime", "fp-489bbefa95ea"},
		{"hostile-inventories", "hostile-inventories", "fp-a8cafdff6ba0"},
		{"fuzzing", "fuzzing", "fp-b19d633c8a31"},
		{"supply-chain", "supply-chain", "fp-9f2f35201832"},
		{"tree-review", "tree-review", "fp-38dbd62863cf"},
		{"agent-surface", "agent-surface", "fp-fbd82d511ea4"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			key := testKey(t)
			var wantKeyed publish.Fingerprint

			for i, rule := range driftRules {
				f := publish.Finding{
					Check:  tc.check,
					Rule:   rule,
					File:   "docs/dev-environment.md",
					Anchor: "",
				}

				plain := publish.PlainFingerprint(f)
				if plain != tc.wantPlain {
					t.Errorf("PlainFingerprint(%s with rule %q) = %q, want %q: a judged check omits the rule from the v2 input", tc.check, rule, plain, tc.wantPlain)
				}

				keyed, err := publish.KeyedFingerprint(key, f)
				if err != nil {
					t.Fatalf("KeyedFingerprint(%s with rule %q): %v", tc.check, rule, err)
				}

				if i == 0 {
					wantKeyed = keyed

					continue
				}

				if keyed != wantKeyed {
					t.Errorf("KeyedFingerprint(%s with rule %q) = %q, want %q: a judged check omits the rule from the keyed digest too", tc.check, rule, keyed, wantKeyed)
				}
			}
		})
	}
}

// TestFingerprintToolBoundChecksKeepRule pins that a check a tool reports keeps
// its rule in the v2 input (issue #1067): each tool-bound finding keeps its
// exact plain and keyed fingerprint, and two rules of one check still differ.
func TestFingerprintToolBoundChecksKeepRule(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		check      string
		ruleA      string
		ruleB      string
		file       string
		anchor     string
		wantPlainA publish.Fingerprint
		wantPlainB publish.Fingerprint
		wantHMACA  publish.Fingerprint
		wantHMACB  publish.Fingerprint
	}{
		{
			name: "workflows", check: "workflows",
			ruleA: "zizmor:dangerous-triggers", ruleB: "zizmor:cache-poisoning",
			file: ".github/workflows/ci.yml", anchor: "jobs.release-tag-rule",
			wantPlainA: "fp-a697cb71150f", wantPlainB: "fp-e9cfd0aa1bed",
			wantHMACA: "fp-7e5baf232639", wantHMACB: "fp-42e05de71da9",
		},
		{
			name: "scorecard", check: "scorecard",
			ruleA: "scorecard:Contributors", ruleB: "scorecard:Fuzzing",
			file: "README.md", anchor: "",
			wantPlainA: "fp-7d8225bae440", wantPlainB: "fp-0316f33a7e76",
			wantHMACA: "fp-d59d5600bfd6", wantHMACB: "fp-1313d83a1c79",
		},
		{
			name: "scorecard-admin", check: "scorecard-admin",
			ruleA: "scorecard:Branch-Protection", ruleB: "scorecard:Fuzzing",
			file: "README.md", anchor: "",
			wantPlainA: "fp-b3a63016de85", wantPlainB: "fp-154d439c9653",
			wantHMACA: "fp-d9473e82c3b5", wantHMACB: "fp-1f406be7f352",
		},
		{
			name: "dependencies", check: "dependencies",
			ruleA: "GO-2024-0001", ruleB: "GO-2024-0002",
			file: "go.mod", anchor: "",
			wantPlainA: "fp-535111c941b6", wantPlainB: "fp-d2bd98da69d9",
			wantHMACA: "fp-424eb5b13dc1", wantHMACB: "fp-0a48615fa809",
		},
		{
			name: "binary-vulnerabilities", check: "binary-vulnerabilities",
			ruleA: "GO-2024-0001", ruleB: "GO-2024-0002",
			file: "go.mod", anchor: "",
			wantPlainA: "fp-bb03d311b930", wantPlainB: "fp-39fdc6b10bcd",
			wantHMACA: "fp-9040412d24a6", wantHMACB: "fp-9eff39e83ae6",
		},
		{
			name: "image-scan", check: "image-scan",
			ruleA: "CVE-2025-12345", ruleB: "CVE-2025-67890",
			file: "Dockerfile", anchor: "",
			wantPlainA: "fp-b4bd3342c86c", wantPlainB: "fp-06c03ada7665",
			wantHMACA: "fp-027530edb45b", wantHMACB: "fp-b508b1e154c2",
		},
		{
			name: "history-secrets", check: "history-secrets",
			ruleA: "gitleaks:a", ruleB: "gitleaks:b",
			file: testCommit, anchor: "internal/cli/run.go",
			wantPlainA: "fp-8051cb97a34f", wantPlainB: "fp-3c50c474c95c",
			wantHMACA: "fp-80c6a46c5a05", wantHMACB: "fp-f016951d11f7",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			key := testKey(t)
			first := publish.Finding{Check: tc.check, Rule: tc.ruleA, File: tc.file, Anchor: tc.anchor}
			second := publish.Finding{Check: tc.check, Rule: tc.ruleB, File: tc.file, Anchor: tc.anchor}

			if got := publish.PlainFingerprint(first); got != tc.wantPlainA {
				t.Errorf("PlainFingerprint(%s, %q) = %q, want %q: a tool-bound check keeps its rule in the v2 input", tc.check, tc.ruleA, got, tc.wantPlainA)
			}

			if got := publish.PlainFingerprint(second); got != tc.wantPlainB {
				t.Errorf("PlainFingerprint(%s, %q) = %q, want %q: a tool-bound check keeps its rule in the v2 input", tc.check, tc.ruleB, got, tc.wantPlainB)
			}

			firstKeyed, err := publish.KeyedFingerprint(key, first)
			if err != nil {
				t.Fatalf("KeyedFingerprint(%s, %q): %v", tc.check, tc.ruleA, err)
			}

			if firstKeyed != tc.wantHMACA {
				t.Errorf("KeyedFingerprint(%s, %q) = %q, want %q: a tool-bound check keeps its rule in the keyed input", tc.check, tc.ruleA, firstKeyed, tc.wantHMACA)
			}

			secondKeyed, err := publish.KeyedFingerprint(key, second)
			if err != nil {
				t.Fatalf("KeyedFingerprint(%s, %q): %v", tc.check, tc.ruleB, err)
			}

			if secondKeyed != tc.wantHMACB {
				t.Errorf("KeyedFingerprint(%s, %q) = %q, want %q: a tool-bound check keeps its rule in the keyed input", tc.check, tc.ruleB, secondKeyed, tc.wantHMACB)
			}

			if tc.wantPlainA == tc.wantPlainB {
				t.Errorf("%s %q and %q share the plain fingerprint %q, want different: a tool-bound check keeps its rule", tc.check, tc.ruleA, tc.ruleB, tc.wantPlainA)
			}

			if tc.wantHMACA == tc.wantHMACB {
				t.Errorf("%s %q and %q share the keyed fingerprint %q, want different: a tool-bound check keeps its rule", tc.check, tc.ruleA, tc.ruleB, tc.wantHMACA)
			}
		})
	}
}

// TestFingerprintJudgedCheckKeepsFileAndAnchor pins that dropping a judged
// check's rule from the input leaves its file and anchor in it (issue #1067).
func TestFingerprintJudgedCheckKeepsFileAndAnchor(t *testing.T) {
	t.Parallel()

	key := testKey(t)
	base := publish.Finding{
		Check:  "supply-chain",
		Rule:   "temporary-ruleset-bypass",
		File:   "docs/dev-environment.md",
		Anchor: "run",
	}
	basePlain := publish.PlainFingerprint(base)
	baseKeyed, err := publish.KeyedFingerprint(key, base)
	if err != nil {
		t.Fatalf("KeyedFingerprint(base): %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*publish.Finding)
	}{
		{"the file", func(f *publish.Finding) { f.File = "README.md" }},
		{"the anchor", func(f *publish.Finding) { f.Anchor = "other" }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := base
			tc.mutate(&f)

			if got := publish.PlainFingerprint(f); got == basePlain {
				t.Errorf("PlainFingerprint with another %s = %q, want different: a judged check keeps its file and anchor in the v2 input", tc.name, got)
			}

			if got, err := publish.KeyedFingerprint(key, f); err != nil {
				t.Fatalf("KeyedFingerprint with another %s: %v", tc.name, err)
			} else if got == baseKeyed {
				t.Errorf("KeyedFingerprint with another %s = %q, want different: a judged check keeps its file and anchor in the keyed input", tc.name, got)
			}
		})
	}
}

// TestFingerprintInputIsNULSeparated pins the NUL separators: concatenating
// the parts differently cannot land on another finding's fingerprint.
func TestFingerprintInputIsNULSeparated(t *testing.T) {
	t.Parallel()

	first := publish.Finding{Check: "workflows", Rule: "ab", File: "c", Anchor: "d"}
	second := publish.Finding{Check: "workflows", Rule: "a", File: "bc", Anchor: "d"}
	third := publish.Finding{Check: "workflows", Rule: "a", File: "b", Anchor: "cd"}

	if a, b := publish.PlainFingerprint(first), publish.PlainFingerprint(second); a == b {
		t.Errorf("rule ab, file c, anchor d and rule a, file bc, anchor d are both %q, want different fingerprints: the parts are NUL-separated", a)
	}

	if a, b := publish.PlainFingerprint(second), publish.PlainFingerprint(third); a == b {
		t.Errorf("rule a, file bc, anchor d and rule a, file b, anchor cd are both %q, want different fingerprints: the parts are NUL-separated", a)
	}
}

// TestFingerprintV1IsNotV2 pins property 4: the version prefix moves to v2, so
// a v1 digest never equals a v2 one.
func TestFingerprintV1IsNotV2(t *testing.T) {
	t.Parallel()

	e := vectorFinding("E")
	legacySum := sha256.Sum256(legacyFingerprintInput("unbounded-read", "internal/cli/run.go", "run"))
	legacy := publish.Fingerprint("fp-" + hex.EncodeToString(legacySum[:6]))

	if got := publish.PlainFingerprint(e); got == legacy {
		t.Errorf("PlainFingerprint(vector E) = %q, the v1 digest: the input is versioned v2", got)
	}

	for _, letter := range []string{"A", "B", "C", "D", "E"} {
		f := vectorFinding(letter)

		legacyV1Sum := sha256.Sum256([]byte(legacyFingerprintPrefix + "\x00" + f.Check + "\x00" + f.Rule + "\x00" + f.File + "\x00" + f.Anchor))
		legacyV1 := publish.Fingerprint("fp-" + hex.EncodeToString(legacyV1Sum[:6]))

		if got := publish.PlainFingerprint(f); got == legacyV1 {
			t.Errorf("PlainFingerprint(vector %s) = %q, a digest under the v1 prefix: the prefix is v2", letter, got)
		}
	}
}

// TestKeyedFingerprintIsHMAC pins property 3: a private finding's fingerprint is
// HMAC-SHA-256 with the key's bytes over the same v2 input, differs from the
// plain one, is stable, and ignores file and anchor for the global checks too.
func TestKeyedFingerprintIsHMAC(t *testing.T) {
	t.Parallel()

	key := testKey(t)
	a := vectorFinding("A")

	mac := hmac.New(sha256.New, []byte(testKeyBytes))
	mac.Write(fingerprintInput(a.Check, a.Rule, a.File, a.Anchor))

	want := publish.Fingerprint("fp-" + hex.EncodeToString(mac.Sum(nil)[:6]))

	got, err := publish.KeyedFingerprint(key, a)
	if err != nil {
		t.Fatalf("KeyedFingerprint(key, vector A): %v", err)
	}

	if got != want {
		t.Errorf("KeyedFingerprint(key, vector A) = %q, want %q: fp- and the first six bytes of HMAC-SHA-256 over the v2 input", got, want)
	}

	if got == publish.PlainFingerprint(a) {
		t.Errorf("KeyedFingerprint(key, vector A) = %q, the plain fingerprint: a private finding's fingerprint must not be testable without the key", got)
	}

	again, err := publish.KeyedFingerprint(key, a)
	if err != nil {
		t.Fatalf("KeyedFingerprint(key, vector A) a second time: %v", err)
	}

	if again != got {
		t.Errorf("KeyedFingerprint with one key gave %q and then %q, want one fingerprint", got, again)
	}

	longer, err := publish.NewFingerprintKey([]byte(testKeyBytes + "-and-more"))
	if err != nil {
		t.Fatalf("NewFingerprintKey over %d bytes: %v", len(testKeyBytes+"-and-more"), err)
	}

	extended, err := publish.KeyedFingerprint(longer, a)
	if err != nil {
		t.Fatalf("KeyedFingerprint with the longer key: %v", err)
	}

	if extended == got {
		t.Errorf("a key with extra bytes on the end gives the same fingerprint %q, want another: the whole key is the HMAC's key", extended)
	}

	c := vectorFinding("C")
	cReworded := c
	cReworded.File = "SECURITY.md"
	cReworded.Anchor = "x"

	keyedC, err := publish.KeyedFingerprint(key, c)
	if err != nil {
		t.Fatalf("KeyedFingerprint(key, vector C): %v", err)
	}

	if keyedC2, err := publish.KeyedFingerprint(key, cReworded); err != nil {
		t.Fatalf("KeyedFingerprint(key, reworded vector C): %v", err)
	} else if keyedC2 != keyedC {
		t.Errorf("KeyedFingerprint of scorecard = %q and with another file and anchor = %q, want one: a global check ignores them under the key too", keyedC, keyedC2)
	}
}

// TestKeyedFingerprintRefusesAKeyThatWasNeverSet pins that the keyed
// fingerprint fails closed: the zero FingerprintKey is an HMAC under an empty
// key, so it is refused as a configuration error and no fingerprint comes back.
func TestKeyedFingerprintRefusesAKeyThatWasNeverSet(t *testing.T) {
	t.Parallel()

	f := vectorFinding("E")
	got, err := publish.KeyedFingerprint(publish.FingerprintKey{}, f)
	if err == nil {
		t.Fatalf("KeyedFingerprint with a key that was never set returned %q, want an error wrapping ErrConfig", got)
	}

	if !errors.Is(err, publish.ErrConfig) {
		t.Errorf("KeyedFingerprint with a key that was never set: error %v does not wrap ErrConfig", err)
	}

	if got != "" {
		t.Errorf("KeyedFingerprint with a key that was never set returned the fingerprint %q beside its error, want none", got)
	}

	if msg := err.Error(); msg == "" || strings.Contains(msg, testKeyBytes) {
		t.Errorf("KeyedFingerprint with a key that was never set: error %q names a key's bytes, want a field and a rule only", msg)
	}
}

// TestNewFingerprintKey pins the runbook's minimum: the secret's bytes as they
// are, refused below 32 bytes as a configuration error.
func TestNewFingerprintKey(t *testing.T) {
	t.Parallel()

	f := publish.Finding{Check: "tree-review", Rule: "r", File: "f", Anchor: "s"}

	tests := []struct {
		name    string
		length  int
		wantErr bool
	}{
		{"no bytes", 0, true},
		{"one byte", 1, true},
		{"31 bytes, one short", 31, true},
		{"32 bytes, the minimum", 32, false},
		{"64 bytes", 64, false},
		{"a long secret", 200, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			secret := make([]byte, tc.length)
			for i := range secret {
				secret[i] = byte('a' + i%26)
			}

			key, err := publish.NewFingerprintKey(secret)

			switch {
			case tc.wantErr && err == nil:
				t.Fatalf("NewFingerprintKey over %d bytes returned the key %v, want an error wrapping ErrConfig", tc.length, key)
			case !tc.wantErr && err != nil:
				t.Fatalf("NewFingerprintKey over %d bytes: %v", tc.length, err)
			}

			if !tc.wantErr {
				// The key holds the secret's bytes as they are: the fingerprint
				// of a fixed input matches HMAC over those very bytes.
				mac := hmac.New(sha256.New, secret)
				mac.Write(fingerprintInput(f.Check, f.Rule, f.File, f.Anchor))
				want := publish.Fingerprint("fp-" + hex.EncodeToString(mac.Sum(nil)[:6]))

				if got, err := publish.KeyedFingerprint(key, f); err != nil {
					t.Errorf("KeyedFingerprint over a %d-byte secret: %v", tc.length, err)
				} else if got != want {
					t.Errorf("KeyedFingerprint over a %d-byte secret = %q, want %q: the key is the secret's bytes unchanged", tc.length, got, want)
				}

				return
			}

			if !errors.Is(err, publish.ErrConfig) {
				t.Errorf("NewFingerprintKey over %d bytes: error %v does not wrap ErrConfig", tc.length, err)
			}

			// A secret of fewer than eight bytes has no eight-byte run to look
			// for: the needle itself is made of the error's own letters.
			if msg := err.Error(); msg == "" || (len(secret) >= 8 && strings.Contains(msg, string(secret[:8]))) {
				t.Errorf("NewFingerprintKey over %d bytes: error %q names the secret's bytes, want a field and a rule only", tc.length, msg)
			}
		})
	}
}
