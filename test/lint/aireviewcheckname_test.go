// Pins the name GitHub's checks list gives the AI review (issue #949): the caller workflow's job, review,
// and the called workflow's job, AI review, which together read review / AI review. An agent that waits
// for or reports a check compares the name it read in a skill with `gh pr checks`' output, so the files
// that name the check name it the way that output shows it.
package lint_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// aiReviewCheckName is the AI review's check, as GitHub names it (issue #949): the name of the job in
// .github/workflows/ai-review.yml and of the job it calls in timothymamo/agent-ci's workflow.
const aiReviewCheckName = "review / AI review"

// aiReviewCheckNamePaths are the files that name the check to the agents and the maintainer: the skill
// the releaser runs, its project rules, the page that says what the agents do, and CLAUDE.md.
var aiReviewCheckNamePaths = []string{
	".claude/skills/pr-create/PROJECT.md",
	".claude/skills/pr-create/SKILL.md",
	"CLAUDE.md",
	"docs/contributing/agents.md",
}

// aiReviewQuotedCheckName matches the check named in backticks or in double quotes: the way these files
// write a check's name a reader compares with `gh pr checks`' output. A quoted "AI review" is the name
// without its job, which no check has (issue #949).
var aiReviewQuotedCheckName = regexp.MustCompile("`AI review`|\"AI review\"")

// aiReviewCheckPhrase is the check named in prose: "AI review check", without the job GitHub puts in
// front of it (issue #949).
const aiReviewCheckPhrase = "AI review check"

// TestTheAIReviewCheckIsNamedReviewAIReview pins that every file that names the AI review's check names
// it review / AI review (issue #949): each one names the check at least once, and none names it as a
// quoted `AI review` or as an "AI review check" that carries no job.
func TestTheAIReviewCheckIsNamedReviewAIReview(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	for _, rel := range aiReviewCheckNamePaths {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()

			src, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v; it names the AI review's check to the agents (issue #949)", rel, err)
			}

			if !strings.Contains(string(src), aiReviewCheckName) {
				t.Errorf("%s: nothing names the check %q: the AI review's check is the caller's job and the called workflow's job, review / AI review (issue #949)", rel, aiReviewCheckName)
			}

			for i, raw := range strings.Split(string(src), "\n") {
				line := strings.TrimSpace(raw)

				for _, bare := range aiReviewQuotedCheckName.FindAllString(raw, -1) {
					t.Errorf("%s: line %d: %q names the check %s, want %q: a reader compares the name with `gh pr checks`' output, which shows the job and the called workflow's job (issue #949)", rel, i+1, line, bare, aiReviewCheckName)
				}

				if strings.Contains(raw, aiReviewCheckPhrase) {
					t.Errorf("%s: line %d: %q names the check as an %s, want %q: a reader compares the name with `gh pr checks`' output, which shows the job and the called workflow's job (issue #949)", rel, i+1, line, aiReviewCheckPhrase, aiReviewCheckName)
				}
			}
		})
	}
}
