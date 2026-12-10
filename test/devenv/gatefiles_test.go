// Pins the repository files the Protect main gate rests on (PRD #161 milestones 2 and 3): the gate check,
// make gate-check (agents-host's protect-main-check.sh, since issue #918), which the maintainer runs when the
// release-tag skill asks before a release, with no transition flag any more - the switch-over is done, so a gap
// always fails; .github/CODEOWNERS, which names the
// maintainer for every path and nobody else; and .github/renovate.json5, which never automerges, so a Renovate
// pull request needs the maintainer's approval like any other.
package devenv_test

import (
	"regexp"
	"strings"
	"testing"
)

// The repository files the gate rests on, relative to the repository root.
const (
	codeownersPath = ".github/CODEOWNERS"
	renovatePath   = ".github/renovate.json5"
)

// gateMaintainer is the one code owner the gate accepts: the maintainer, whose approval Protect main requires.
const gateMaintainer = "@timothymamo"

// codeownersRule is one rule of a CODEOWNERS file: the pattern and the owners after it.
type codeownersRule struct {
	pattern string
	owners  []string
}

// parseCodeowners reads a CODEOWNERS file the way GitHub does: a '#' starts a comment that runs to the end of
// the line, a blank line holds no rule, the first field is the pattern and the rest are the owners. It is the
// reading the gate check makes.
func parseCodeowners(body string) []codeownersRule {
	var rules []codeownersRule

	for _, line := range strings.Split(body, "\n") {
		if at := strings.Index(line, "#"); at >= 0 {
			line = line[:at]
		}

		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}

		rules = append(rules, codeownersRule{pattern: fields[0], owners: fields[1:]})
	}

	return rules
}

// The release-tag skill asks the maintainer for the same gate check in its step 2 (SKILL.md, the template's
// copy), and its PROJECT.md states the contract the check must hold for shift2eu, so a maintainer who reads them
// reads the same contract the check has (issue #918).
var releaseTagSkillFiles = []string{
	".claude/skills/release-tag/SKILL.md",
	".claude/skills/release-tag/PROJECT.md",
}

// TestMakefileOffersNoGateTransition pins that the transition flag PRD #161 milestone 3 removed has no way back in
// through the Makefile: no variable through which a run could ask the gate check to let a gap through. The gate
// check itself is make gate-check (mk/gate-check.mk), which runs agents-host's protect-main-check.sh rendered for
// shift2eu (issue #918).
func TestMakefileOffersNoGateTransition(t *testing.T) {
	t.Parallel()

	body := readMakeSources(t)

	if transition, ok := makeVariable(body, "GATE_TRANSITION"); ok {
		t.Errorf("%s still assigns GATE_TRANSITION (%q): the transition mode is gone, so the gate check fails on any gap, always, and a variable that could pass a gap would let a release through it (PRD #161 milestone 3)",
			makefilePath, transition)
	}

	if regexp.MustCompile(`--transition`).MatchString(body) {
		t.Errorf("%s still names --transition, which the gate check no longer accepts (PRD #161 milestone 3): a gap must fail the release in every run",
			makefilePath)
	}
}

// TestReleaseTagSkillAsksTheMaintainerForTheGateCheck pins the other place the contract is written down: the
// release-tag skill's step 2 asks the maintainer to run make gate-check and waits for it to exit 0 (an agent no
// longer runs the check itself since the script went to agents-host, issue #918), so the skill's SKILL.md has to
// name make gate-check, and neither it nor its PROJECT.md may tell a maintainer or an agent to quote a
// `transition:` line, nor offer GATE_TRANSITION or --transition as an option (PRD #161 milestone 3).
func TestReleaseTagSkillAsksTheMaintainerForTheGateCheck(t *testing.T) {
	t.Parallel()

	const skill = ".claude/skills/release-tag/SKILL.md"

	if !strings.Contains(readRepoFile(t, skill), "make gate-check") {
		t.Errorf("%s no longer asks the maintainer for make gate-check, so the release gate's step 2 checks nothing a release depends on (PRD #161 milestone 2, issue #918)", skill)
	}

	for _, name := range releaseTagSkillFiles {
		body := readRepoFile(t, name)

		for _, forbidden := range []string{"--transition", "GATE_TRANSITION", "transition:"} {
			for i, line := range strings.Split(body, "\n") {
				if strings.Contains(line, forbidden) {
					t.Errorf("%s:%d still mentions %q: the transition mode is gone (PRD #161 milestone 3), so the gate check fails on any gap and has no line of a fourth kind to quote: %s",
						name, i+1, forbidden, strings.TrimSpace(line))
				}
			}
		}
	}
}

func TestCodeownersNamesOnlyTheMaintainer(t *testing.T) {
	t.Parallel()

	rules := parseCodeowners(readRepoFile(t, codeownersPath))

	if len(rules) == 0 {
		t.Fatalf("%s holds no rule, so a code-owner review is required from nobody", codeownersPath)
	}

	var everyPath bool

	for _, rule := range rules {
		if rule.pattern == "*" {
			everyPath = true
		}

		if len(rule.owners) == 0 {
			t.Errorf("%s gives the rule %q no owner: a rule without an owner guards nothing, and Protect main's code-owner review is then satisfied by nobody", codeownersPath, rule.pattern)
		}

		for _, owner := range rule.owners {
			if !strings.EqualFold(owner, gateMaintainer) {
				t.Errorf("%s names %q as an owner, want only %s: an approval from any other account, a team or a bot does not satisfy Protect main's code-owner review (PRD #161 milestone 2)",
					codeownersPath, owner, gateMaintainer)
			}
		}
	}

	if !everyPath {
		t.Errorf("%s has no '*' rule, so a path is owned by nobody, and a change to it needs no code owner's approval (PRD #161 milestone 2)", codeownersPath)
	}
}

func TestRenovateNeverAutomeres(t *testing.T) {
	t.Parallel()

	// JSON5 allows the key unquoted and JSON quotes it: both spellings are read, and any value but false fails.
	settings := regexp.MustCompile(`(?m)['"]?automerge['"]?\s*:\s*([A-Za-z]+)`).FindAllStringSubmatch(stripJSON5Comments(readRepoFile(t, renovatePath)), -1)

	for _, setting := range settings {
		if setting[1] != "false" {
			t.Errorf("%s sets automerge: %s: a Renovate pull request needs the maintainer's approval like any other, and gets no bypass of Protect main (PRD #161 milestone 2)", renovatePath, setting[1])
		}
	}
}

// stripJSON5Comments removes the // and /* */ comments of a JSON5 file and leaves its strings alone, so a
// comment that mentions automerge is not read as a setting.
func stripJSON5Comments(body string) string {
	var out strings.Builder

	var quote byte

	for i := 0; i < len(body); i++ {
		switch c := body[i]; {
		case quote != 0:
			out.WriteByte(c)

			if c == '\\' && i+1 < len(body) {
				i++
				out.WriteByte(body[i])
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
			out.WriteByte(c)
		case c == '/' && i+1 < len(body) && body[i+1] == '/':
			for i < len(body) && body[i] != '\n' {
				i++
			}

			if i < len(body) {
				out.WriteByte('\n')
			}
		case c == '/' && i+1 < len(body) && body[i+1] == '*':
			for i += 2; i+1 < len(body) && (body[i] != '*' || body[i+1] != '/'); i++ {
			}

			i++
		default:
			out.WriteByte(c)
		}
	}

	return out.String()
}
