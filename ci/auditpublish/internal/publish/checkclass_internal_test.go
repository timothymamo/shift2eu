// This file is in package publish rather than publish_test on purpose: the
// fail-closed classification of a check as tool-bound or judged (checkClass),
// validRule's named rule shapes, binds' tool branches and globalChecks are all
// unexported, and this file pins them against each other and against the full
// list of checkNames (issue #1067's review).

package publish

import "testing"

// TestCheckClassPinsEveryCheck pins that every check of checkNames has an
// explicit class in this test, that checkClass returns it, and that the class
// agrees with the two other places the core decides a check is a tool's:
// validRule's named (non-slug) rule shape and binds' tool branch. The probe
// rule is the lowercase slug "probe-rule", which validRule's default branch
// accepts for a judged check and each tool's named shape refuses, and which
// binds with no tool output rejects for every tool-bound check and accepts for
// every judged one; so both functions can be driven per check without a full
// tool output.
func TestCheckClassPinsEveryCheck(t *testing.T) {
	t.Parallel()

	// expected lists every check of checkNames explicitly: true for the seven
	// tool-bound checks (the named cases of validRule and binds), false for the
	// eight judged checks. A check added to checkNames without a row here fails
	// the test, so no check can fall into a default class.
	expected := map[string]bool{
		// Judged: the model's rule is a free lowercase kebab slug.
		"release-integrity":   false,
		"image-pull":          false,
		"image-runtime":       false,
		"hostile-inventories": false,
		"fuzzing":             false,
		"supply-chain":        false,
		"tree-review":         false,
		"agent-surface":       false,
		// Tool-bound: the rule is a tool's own id (validRule's named shapes).
		"workflows":              true,
		"scorecard":              true,
		"scorecard-admin":        true,
		"dependencies":           true,
		"binary-vulnerabilities": true,
		"image-scan":             true,
		historySecretsCheck:      true,
	}

	const probeRule = "probe-rule"

	listed := make(map[string]bool, len(checkNames))

	for _, c := range checkNames {
		listed[c.id] = true

		want, known := expected[c.id]
		if !known {
			t.Errorf("checkNames holds %q, which this test's class table does not list: every check must be classified explicitly as tool-bound or judged (issue #1067's review)", c.id)

			continue
		}

		toolBound, ok := checkClass(c.id)
		if !ok {
			t.Errorf("checkClass(%q) ok = false, want true: every check of checkNames has a class (issue #1067's review)", c.id)

			continue
		}

		if toolBound != want {
			t.Errorf("checkClass(%q) toolBound = %v, want %v: the class table classifies it as %s (issue #1067's review)",
				c.id, toolBound, want, classWord(want))
		}

		named := !validRule(c.id, probeRule)
		if named != want {
			t.Errorf("validRule(%q, %q) = %v, so its rule shape is %s, but the class table wants %s: every check validRule gives a named (non-slug) rule shape must be tool-bound, and a judged check accepts a slug (issue #1067's review)",
				c.id, probeRule, !named, shapeWord(named), classWord(want))
		}

		probe := Finding{Check: c.id, Rule: probeRule, File: "probe.yml"}
		bindsAsTool := !(toolReports{}).binds(probe)
		if bindsAsTool != want {
			t.Errorf("binds(%q, rule %q) on no tool report = %v, so binds treats the check as %s, but the class table wants %s: every check binds treats as a tool's must be tool-bound, and a judged check binds by default (issue #1067's review)",
				c.id, probeRule, !bindsAsTool, bindsWord(bindsAsTool), classWord(want))
		}
	}

	for id := range expected {
		if !listed[id] {
			t.Errorf("the class table lists %q, which checkNames does not hold: the table names exactly the checks of checkNames (issue #1067's review)", id)
		}
	}

	for id := range checkClasses {
		if !listed[id] {
			t.Errorf("checkClasses holds %q, which checkNames does not hold: every key of the class table must classify a check of checkNames (issue #1067's review)", id)
		}
	}

	if _, ok := checkClass("not-a-check"); ok {
		t.Error(`checkClass("not-a-check") ok = true, want false: only the checks of checkNames have a class`)
	}
}

// classWord names a class for a failure message.
func classWord(toolBound bool) string {
	if toolBound {
		return "tool-bound"
	}

	return "judged"
}

// shapeWord names validRule's rule shape for a failure message.
func shapeWord(named bool) string {
	if named {
		return "a tool's named (non-slug) one"
	}

	return "a slug"
}

// bindsWord names what binds treated a check as for a failure message.
func bindsWord(asTool bool) string {
	if asTool {
		return "a tool's"
	}

	return "a judged check"
}

// TestGlobalChecksKeepTheirRule pins that no global check ever drops its rule
// from its fingerprint, even if it is judged (issue #1067's review): two rules
// give two plain fingerprints for every check of globalChecks. None is judged
// today (all five are tool-bound), so this both pins today's behaviour and
// guards the day a global check becomes judged without leaving its rule in.
func TestGlobalChecksKeepTheirRule(t *testing.T) {
	t.Parallel()

	for check := range globalChecks {
		t.Run(check, func(t *testing.T) {
			t.Parallel()

			first := Finding{Check: check, Rule: "tool-rule-one"}
			second := first
			second.Rule = "tool-rule-two"

			if a, b := PlainFingerprint(first), PlainFingerprint(second); a == b {
				t.Errorf("PlainFingerprint of global check %q is %q for both rule %q and rule %q, want different: a global check never drops its rule from its fingerprint, judged or not (issue #1067)",
					check, a, first.Rule, second.Rule)
			}
		})
	}
}
