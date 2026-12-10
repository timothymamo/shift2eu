package main

import (
	"errors"
	"io/fs"
	"maps"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/aireview/internal/review"
)

// TestReadInstructionsFailsClosedWithoutAProjectFile pins that the reviewer
// refuses to run when either skill's PROJECT.md is missing from main's checkout
// (issue #918): each SKILL.md is the template's copy, and shift2eu's own review
// and audit rules are in the PROJECT.md beside it, so a review without one would
// run on half its instructions and look like a whole one. With every file there,
// each one reaches its own field whole.
//
// The checkout is a fake: a map read by the function readInstructions is given
// in place of os.ReadFile, so no test changes the working directory.
func TestReadInstructionsFailsClosedWithoutAProjectFile(t *testing.T) {
	t.Parallel()

	all := map[string]string{
		claudeMDPath:             "CLAUDE-MD",
		reviewChangePath:         "REVIEW-CHANGE-SKILL",
		reviewChangeProjectPath:  "REVIEW-CHANGE-PROJECT",
		securityAuditPath:        "SECURITY-AUDIT-SKILL",
		securityAuditProjectPath: "SECURITY-AUDIT-PROJECT",
	}

	tests := []struct {
		name    string
		missing string
	}{
		{name: "review-change PROJECT.md missing", missing: reviewChangeProjectPath},
		{name: "security-audit PROJECT.md missing", missing: securityAuditProjectPath},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			files := maps.Clone(all)
			delete(files, tc.missing)

			got, err := readInstructions(fakeCheckout(files))
			if err == nil {
				t.Fatalf("readInstructions() without %s: no error, want one: a review without the project's own rules must fail, not run on the template's SKILL.md alone (issue #918)", tc.missing)
			}

			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("readInstructions() error %q does not wrap fs.ErrNotExist, the read's own error", err)
			}

			if !strings.Contains(err.Error(), tc.missing) {
				t.Errorf("readInstructions() error %q does not name %s, so the failed run does not say which file main's checkout lacks", err, tc.missing)
			}

			if diff := cmp.Diff(review.Instructions{}, got); diff != "" {
				t.Errorf("readInstructions() without %s returned instructions (-want +got):\n%s", tc.missing, diff)
			}
		})
	}

	t.Run("every file present", func(t *testing.T) {
		t.Parallel()

		got, err := readInstructions(fakeCheckout(all))
		if err != nil {
			t.Fatalf("readInstructions() with every file present: %v", err)
		}

		want := review.Instructions{
			ClaudeMD:             "CLAUDE-MD",
			ReviewChangeSkill:    "REVIEW-CHANGE-SKILL",
			ReviewChangeProject:  "REVIEW-CHANGE-PROJECT",
			SecurityAuditSkill:   "SECURITY-AUDIT-SKILL",
			SecurityAuditProject: "SECURITY-AUDIT-PROJECT",
		}

		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("readInstructions() (-want +got):\n%s", diff)
		}
	})
}

// fakeCheckout returns a read function over files: a path not in files answers
// an error wrapping fs.ErrNotExist, as os.ReadFile does.
func fakeCheckout(files map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		content, ok := files[name]
		if !ok {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}

		return []byte(content), nil
	}
}
