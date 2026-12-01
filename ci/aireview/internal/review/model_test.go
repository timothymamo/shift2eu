// Pins the model the AI reviewer asks for (issue #779): the maintainer moved the repository's GitHub reviewer from
// Claude Opus 5.5 to Claude Sonnet 5.5, one more model choice among the agents'. The launcher passes this value with
// --model, so the constant is the whole choice, and the test names the ID rather than reading it back: a change of the
// vendor's default must not pass for the reviewer's model unnoticed.
//
// The scheduled audit has a model of its own (ci/internal/audit) and is unchanged, so nothing here pins it.
package review_test

import (
	"testing"

	"github.com/timothymamo/shift2eu/ci/aireview/internal/review"
)

// TestModelIsSonnet pins review.Model: the reviewer runs on Sonnet 5.5 since issue #779, while the in-unit reviewer
// and the tester run pi on DeepSeek and the auditor stays on Claude Opus.
func TestModelIsSonnet(t *testing.T) {
	t.Parallel()

	const want = "claude-sonnet-5-5"

	if review.Model != want {
		t.Errorf("review.Model is %q, want %q: the AI reviewer's model is a decision of the maintainer's, and the launcher passes this value with --model (ADR 0033, issue #779)", review.Model, want)
	}
}
