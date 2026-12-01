// Pins the launcher's permission-mode check at the level the check itself is
// asked at (issues #592 and #616). The launcher's end-to-end tests cover the
// refusals a line decides; a stream of system elements only decides one at its
// end, and a session that never printed an init element is refused there even
// when no line was refused as it arrived.
package claudecode_test

import (
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/internal/claudecode"
)

// TestModeCheckRefusesAStreamThatEndsWithoutAnInitElement pins the end-of-stream
// branch of ModeCheck.Err (issue #616): a stream that names no type other than
// system, or whose lines are no JSON object, reaches the end with no init
// element read, and is refused as a session that reported no mode - the class
// `missing`, at no line. The launcher asks Err only when the run answered, and
// the CLI's result element is a non-system element it refuses at that line, so
// this branch is reached through the check itself, as the audit's judgement
// asks it; the rows below are that coverage (issue #616 point 1), not a
// behaviour the launcher contradicts.
func TestModeCheckRefusesAStreamThatEndsWithoutAnInitElement(t *testing.T) {
	t.Parallel()

	// initElement is the CLI's system/init element reporting mode.
	initElement := func(mode string) string {
		return `{"type":"system","subtype":"init","permissionMode":` + mode + `,"cwd":"/w"}`
	}

	cases := []struct {
		name string
		// lines are the stream's lines, in order.
		lines []string
		// wantEnd is the class or mode Err names at the stream's end; "" wants
		// no refusal.
		wantEnd string
		// wantNoLineRefused is whether no line may be refused as it arrives, so
		// the refusal is the one decided when the stream ends.
		wantNoLineRefused bool
	}{
		{
			name: "the stream holds system elements only",
			lines: []string{
				`{"type":"system","subtype":"ui_invalidate"}`,
				`{"type":"system","subtype":"notice","message":"a plain string"}`,
			},
			wantEnd:           "missing",
			wantNoLineRefused: true,
		},
		{
			name: "the stream holds lines that are no JSON object",
			lines: []string{
				"not an element",
				`[1,2]`,
				`"a string"`,
			},
			wantEnd:           "missing",
			wantNoLineRefused: true,
		},
		{
			name:    "the stream holds an empty line only",
			lines:   []string{"", "   "},
			wantEnd: "missing",
		},
		{
			name:    "the stream prints two init elements",
			lines:   []string{initElement(`"default"`), initElement(`"default"`)},
			wantEnd: "two init lines",
		},
		{
			name:  "the init element reports the mode asked for",
			lines: []string{initElement(`"default"`), `{"type":"assistant","subtype":"text"}`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			check := claudecode.NewModeCheck("default")

			for _, line := range tc.lines {
				refused := check.Line([]byte(line))

				if tc.wantNoLineRefused && refused {
					t.Fatalf("ModeCheck.Line(%q) refused the session, want the line read and the refusal decided when the stream ends", line)
				}
			}

			err := check.Err()

			if tc.wantEnd == "" {
				if err != nil {
					t.Fatalf("ModeCheck.Err() = %v, want nil: the init element reports the mode the check asks for", err)
				}

				return
			}

			if err == nil {
				t.Fatalf("ModeCheck.Err() = nil, want a refusal naming %q: the stream ended without a report of the mode asked for", tc.wantEnd)
			}

			if err.Expected != "default" {
				t.Errorf("ModeCheck.Err().Expected = %q, want %q", err.Expected, "default")
			}

			if err.Reported != tc.wantEnd {
				t.Errorf("ModeCheck.Err().Reported = %q, want %q: the refusal names the class of a report that names no mode", err.Reported, tc.wantEnd)
			}
		})
	}
}

// TestModeCheckStreamReadsALineOfExactlyTheLauncherCap pins the cap
// ModeCheck.Stream reads a whole stream with (issue #616): it is the launcher's
// own cap on a line of the CLI's stdout, on the line's bytes and without its
// newline, so a line of exactly 4 MiB (maxCLIStdout, ci/internal/claudecode) is
// read as any other and the init element after it still reports its mode. One
// byte more is a cut line: before the init element it refuses the session as
// one that reported no mode, and after it the line is skipped.
func TestModeCheckStreamReadsALineOfExactlyTheLauncherCap(t *testing.T) {
	t.Parallel()

	// capLine is the launcher's cap on a line of the CLI's stdout
	// (maxCLIStdout, ci/internal/claudecode), in bytes and without the newline.
	const capLine = 4 << 20

	// initElement is the CLI's system/init element reporting mode.
	initElement := func(mode string) string {
		return `{"type":"system","subtype":"init","permissionMode":` + mode + `,"cwd":"/w"}` + "\n"
	}

	cases := []struct {
		name string
		// stream is what ModeCheck.Stream reads: a line of the cap's size and
		// the init element, one before the other.
		stream string
		// wantReported is the class Err names at the stream's end; "" wants no
		// refusal.
		wantReported string
	}{
		{
			name:   "a line of exactly the cap comes before the init element",
			stream: strings.Repeat("x", capLine) + "\n" + initElement(`"default"`),
		},
		{
			name:         "a line one byte past the cap comes before the init element",
			stream:       strings.Repeat("x", capLine+1) + "\n" + initElement(`"default"`),
			wantReported: "missing",
		},
		{
			name:   "a line one byte past the cap comes after the init element",
			stream: initElement(`"default"`) + strings.Repeat("x", capLine+1) + "\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			check := claudecode.NewModeCheck("default")

			refused := check.Stream([]byte(tc.stream))
			err := check.Err()

			if want := tc.wantReported != ""; refused != want {
				t.Errorf("ModeCheck.Stream() = %t, want %t: only a line past the cap is cut", refused, want)
			}

			if tc.wantReported == "" {
				if err != nil {
					t.Fatalf("ModeCheck.Err() = %v, want nil: no line is cut - the line is at the cap, or it comes after the init element - so the init element reports the mode asked for", err)
				}

				return
			}

			if err == nil {
				t.Fatalf("ModeCheck.Err() = nil, want a refusal naming %q: a line past the cap before the init element may be an element of the session's turn", tc.wantReported)
			}

			if err.Reported != tc.wantReported {
				t.Errorf("ModeCheck.Err().Reported = %q, want %q: a line cut before the init element is a session that reported no mode", err.Reported, tc.wantReported)
			}
		})
	}
}
