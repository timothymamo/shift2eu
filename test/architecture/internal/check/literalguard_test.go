package check_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// The audit workflow's check compiles its patterns guarded by a literal every
// match holds, and runs a pattern only on a string that holds it (issue #799):
// the literal must be one every match holds, or the guard would hide a match
// and change a verdict.

func TestRequiredLiteral(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, pattern, want string
	}{
		{"a plain literal", `abc`, "abc"},
		{"the longest literal of a concatenation", `(?:^|\s)--security-opt[ =]"?([^\s"]*)`, "--security-opt"},
		{"a literal inside a capture", `x?(docker cp )y?`, "docker cp "},
		{"a literal repeated at least once", `(?:abc)+`, "abc"},
		{"a literal repeated at least twice", `(?:abc){2,}`, "abc"},
		{"a literal quoted with QuoteMeta", `\A[ \t]*` + `echo "\$\{rc\}"`, `echo "${rc}"`},
		{"a literal across lines", `(?m)^[ \t]*fi\n[ \t]+done$`, "done"},
		{"no literal in a case-insensitive pattern", `(?i)secrets`, ""},
		{"no literal in a case-insensitive part", `x(?i:secrets)`, "x"},
		{"no literal in an alternation", `docker|podman`, ""},
		{"no literal in an optional part", `(?:abc)?d`, "d"},
		{"no literal in a starred part", `(?:abc)*`, ""},
		{"no literal in a part that may repeat zero times", `(?:abc){0,2}`, ""},
		{"no literal holding the replacement character", "�ab", ""},
		{"no literal in a class", `[ab]+`, ""},
		{"no literal in an empty pattern", ``, ""},
		{"no literal in a pattern that does not parse", `(`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := check.RequiredLiteral(tt.pattern); got != tt.want {
				t.Errorf("RequiredLiteral(%q) = %q, want %q", tt.pattern, got, tt.want)
			}
		})
	}
}

// guardPatterns are patterns of the audit workflow's check's kinds: a literal
// behind a line start, beside an alternation, across lines, with submatches,
// matching more than once on a line, and a case-insensitive one with no
// literal at all.
var guardPatterns = []string{
	`(?:^|\s)--security-opt[ =]"?([^\s"]*)`,
	`(?:^|[\s;&|("'])(--volume|--mount|--privileged|--(?:network|net)[ =]host)(?:$|[\s=;&|)"'])`,
	`(?:^|\s)--tmpfs[ =](\S+)`,
	`(?m)^[ \t]*` + `ran_any=0$`,
	`(?m)^[ \t]*fi\n[ \t]+done$`,
	`\bsecrets\s*:\s*inherit\b`,
	`(?i)\bsecrets\s*\.\s*([A-Za-z0-9_-]+)`,
	`(?i)\b(?:(secrets|vars)\s*\.\s*([A-Za-z0-9_-]+)|(github\s*\.\s*token)\b)`,
	"�ab",
	`b`,
	``,
}

// guardInputs are strings that hold a pattern's literal with and without a
// match, more than one match, no literal, an invalid byte, and nothing.
var guardInputs = []string{
	"",
	"docker create --security-opt no-new-privileges --security-opt=seccomp",
	"--security-opt",
	"x--security-opt y",
	"docker run --mount type=bind --privileged --net host",
	"  --tmpfs /tmp:rw --tmpfs=/x",
	"  ran_any=0\n  ran_any=0 ",
	"    fi\n    done\n  fi\n done",
	"secrets: inherit and secrets :inherit",
	"${{ SECRETS.key }} ${{ github . TOKEN }} vars.x",
	"${{ SECRETS.KEY }}",
	"${{ secrets.key }}",
	"${{ GitHub.Token }}",
	"\xffab and �ab",
	"\xffab",
	"abc",
}

func TestGuardedRegexpAnswersAsTheRegexp(t *testing.T) {
	t.Parallel()

	for _, pattern := range guardPatterns {
		for _, s := range guardInputs {
			guarded, plain := check.GuardedAndPlain(pattern, s)
			if diff := cmp.Diff(plain, guarded); diff != "" {
				t.Errorf("pattern %q on %q: the guarded regexp answers otherwise (-regexp +guarded):\n%s", pattern, s, diff)
			}
		}
	}
}
