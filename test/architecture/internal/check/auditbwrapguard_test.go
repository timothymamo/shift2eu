package check_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	auditBwrapGuardLoadStep     = "Load the AppArmor profile for bubblewrap"
	auditBwrapGuardReassertStep = "Re-assert the bubblewrap AppArmor guard"

	// auditBwrapGuardStart is the first line of the guard in both workflow
	// steps: the load step's profile installation precedes it, and the
	// re-assert step runs nothing else. It is the stable marker the test slices
	// each copy by.
	auditBwrapGuardStart = `if ! profiles="$(/usr/bin/sudo /usr/bin/gnucat /sys/kernel/security/apparmor/profiles)"; then`
)

// auditBwrapGuardSystemPaths are the workflow's absolute paths the guard reads
// or runs. The guard keeps them literal: there is no environment hook in the
// production workflow, because an earlier step that wrote a guard root to
// $GITHUB_ENV would point the security guard at planted files. The test alone
// rewrites each of them under t.TempDir() before running the guard.
var auditBwrapGuardSystemPaths = []string{
	"/usr/bin/sudo",
	"/usr/bin/gnucat",
	"/usr/bin/bwrap",
	"/sys/kernel/security/apparmor/profiles",
	"/proc/sys/kernel/apparmor_restrict_unprivileged_userns",
	"/proc/self/attr/apparmor/current",
}

// TestAuditWorkflowBwrapGuardBehaviour pins the behaviour of the bubblewrap
// AppArmor guard in both workflow steps that run it (issue #1095, ADR 0040):
// the guard is extracted from the shipped workflow and its absolute production
// paths are rewritten in the test itself to a private root under t.TempDir(),
// so no root, sudo, AppArmor or real bwrap is needed and the test never touches
// the host's real paths.
//
// The guard reads the loaded profiles through the sudo/gnucat pair, the label
// through bwrap and the sysctl through the sudo/gnucat pair, so the test lays
// out a fake filesystem under the rewritten root with executable stand-ins:
//
//	root/usr/bin/sudo  -> exec "$@"
//	root/usr/bin/gnucat -> /bin/cat "$1"
//	root/usr/bin/bwrap -> prints root/proc/self/attr/apparmor/current
//
// (The `--ro-bind / /` arguments stay as they are; the test's stand-in bwrap
// ignores them.) After the substitution the test fails if the script still
// names any absolute path outside the temp root, so a path it forgot to
// rewrite cannot reach the real system.
//
// The guard must keep failing closed on every refusal, not merely exit
// non-zero for another reason, so each refusal row checks the guard's own
// error text too.
func TestAuditWorkflowBwrapGuardBehaviour(t *testing.T) {
	t.Parallel()

	workflow, err := os.ReadFile(filepath.FromSlash(auditRealWorkflow))
	if err != nil {
		t.Fatalf("read %s: %v", auditRealWorkflow, err)
	}

	scripts := auditBwrapGuardScripts(t, string(workflow))

	const (
		goodProfiles = ":glycin:bwrap (enforce)\nshift2eu-audit-bwrap (unconfined)\n"
		goodLabel    = "shift2eu-audit-bwrap (unconfined)"
		goodSysctl   = "1"
	)

	rows := []struct {
		name           string
		profiles       string
		missingProfile bool
		label          string
		sysctl         string
		// wantError is empty when the guard must accept the state; otherwise it
		// is the guard's own refusal text the row must hold.
		wantError string
	}{
		{
			name:     "the state the first 26.04 run expects passes",
			profiles: goodProfiles,
			label:    goodLabel,
			sysctl:   goodSysctl,
		},
		{
			name:      "a second shift2eu-audit-bwrap profile is refused",
			profiles:  goodProfiles + "shift2eu-audit-bwrap (enforce)\n",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "more than one shift2eu-audit-bwrap profile is loaded",
		},
		{
			name:      "a child profile named bwrap is refused",
			profiles:  goodProfiles + "other//bwrap (enforce)\n",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "the AppArmor profile other//bwrap is still loaded",
		},
		{
			name:      "a child profile named unpriv_bwrap is refused",
			profiles:  goodProfiles + "other//unpriv_bwrap (enforce)\n",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "the AppArmor profile other//unpriv_bwrap is still loaded",
		},
		{
			name:      "a loaded bwrap profile is refused",
			profiles:  goodProfiles + "bwrap (enforce)\n",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "the AppArmor profile bwrap is still loaded",
		},
		{
			name:      "a loaded unpriv_bwrap profile is refused",
			profiles:  goodProfiles + "unpriv_bwrap (enforce)\n",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "the AppArmor profile unpriv_bwrap is still loaded",
		},
		{
			name:      "no loaded shift2eu-audit-bwrap profile is refused",
			profiles:  ":glycin:bwrap (enforce)\n",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "no shift2eu-audit-bwrap profile is loaded",
		},
		{
			name:      "an empty profile list is refused",
			profiles:  "",
			label:     goodLabel,
			sysctl:    goodSysctl,
			wantError: "no AppArmor profile is loaded",
		},
		{
			name:           "an unreadable profile list is refused",
			missingProfile: true,
			label:          goodLabel,
			sysctl:         goodSysctl,
			wantError:      "the loaded AppArmor profiles could not be read",
		},
		{
			name:      "a wrong bubblewrap label is refused",
			profiles:  goodProfiles,
			label:     "shift2eu-audit-bwrap (enforce)",
			sysctl:    goodSysctl,
			wantError: "bubblewrap runs under AppArmor label",
		},
		{
			name:      "the sysctl at 0 is refused",
			profiles:  goodProfiles,
			label:     goodLabel,
			sysctl:    "0",
			wantError: "kernel.apparmor_restrict_unprivileged_userns is not 1",
		},
	}

	writeScript := func(t *testing.T, path, content string) {
		t.Helper()

		if err := os.WriteFile(path, []byte(content), 0o700); err != nil { //nolint:gosec // fake executable stand-in needs the owner execute bit
			t.Fatalf("write fake %s: %v", path, err)
		}
	}

	writeFile := func(t *testing.T, path, content string) {
		t.Helper()

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	for _, step := range []string{auditBwrapGuardLoadStep, auditBwrapGuardReassertStep} {
		script := scripts[step]

		for _, row := range rows {
			t.Run(step+": "+row.name, func(t *testing.T) {
				t.Parallel()

				root := t.TempDir()

				local := script
				for _, path := range auditBwrapGuardSystemPaths {
					local = strings.ReplaceAll(local, path, root+path)
				}

				if bad := auditUnrootedAbsolutePath(local, root); bad != "" {
					t.Fatalf("after rewriting the guard's paths under %s the script still names the absolute path %q outside the temp root, so the test must fail instead of touching the real system:\n%s", root, bad, local)
				}

				for _, dir := range []string{
					"usr/bin",
					"sys/kernel/security/apparmor",
					"proc/sys/kernel",
					"proc/self/attr/apparmor",
				} {
					if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o700); err != nil {
						t.Fatalf("mkdir %s: %v", dir, err)
					}
				}

				writeScript(t, filepath.Join(root, "usr/bin/sudo"), "#!/bin/sh\nexec \"$@\"\n")
				writeScript(t, filepath.Join(root, "usr/bin/gnucat"), "#!/bin/sh\n/bin/cat \"$1\"\n")
				writeScript(t, filepath.Join(root, "usr/bin/bwrap"),
					"#!/bin/sh\n/bin/cat \"${0%/usr/bin/bwrap}/proc/self/attr/apparmor/current\"\n")

				if !row.missingProfile {
					writeFile(t, filepath.Join(root, "sys/kernel/security/apparmor/profiles"), row.profiles)
				}

				writeFile(t, filepath.Join(root, "proc/self/attr/apparmor/current"), row.label+"\n")
				writeFile(t, filepath.Join(root, "proc/sys/kernel/apparmor_restrict_unprivileged_userns"), row.sysctl+"\n")

				cmd := exec.Command("bash", "-c", local)
				// The fakes call /bin/cat by absolute path. A PATH holding only
				// the rewritten bin directory makes any bare command the guard
				// adds resolve to a fake or fail, never to the host's real one.
				cmd.Env = []string{"PATH=" + filepath.Join(root, "usr", "bin")}

				out, err := cmd.CombinedOutput()

				if row.wantError == "" {
					if err != nil {
						t.Errorf("the guard refused the expected 26.04 state: %v\noutput:\n%s", err, out)
					}

					return
				}

				if err == nil {
					t.Errorf("the guard accepted a state it must refuse (%s): want exit non-zero with %q\noutput:\n%s",
						row.name, row.wantError, out)

					return
				}

				if !strings.Contains(string(out), row.wantError) {
					t.Errorf("the guard refused %s without its own error %q, so the row would pass if that refusal were removed and the shell exited non-zero for another reason\noutput:\n%s",
						row.name, row.wantError, out)
				}
			})
		}
	}
}

// auditUnrootedAbsolutePath returns the first absolute path token in script
// that is neither the temp root, under it, nor a bare "/" (the `--ro-bind / /`
// mount points). It fails the test's promise that the rewritten guard names no
// path outside t.TempDir() that it would execute or read.
func auditUnrootedAbsolutePath(script, root string) string {
	isPathStart := func(b byte) bool {
		switch b {
		case ' ', '\t', '\n', '\r', '"', '\'', '=', '(', '<', '>', '|', '&', ';':
			return true
		}

		return false
	}

	isPathEnd := func(b byte) bool {
		switch b {
		case ' ', '\t', '\n', '\r', '"', '\'', '(', ')', '<', '>', '|', '&', ';':
			return true
		}

		return false
	}

	for i := 0; i < len(script); i++ {
		if script[i] != '/' {
			continue
		}

		if i > 0 && !isPathStart(script[i-1]) {
			continue
		}

		end := i + 1
		for end < len(script) && !isPathEnd(script[end]) {
			end++
		}

		token := script[i:end]
		if token == "/" || token == root || strings.HasPrefix(token, root+"/") {
			continue
		}

		return token
	}

	return ""
}

// auditBwrapGuardScripts extracts the guard from each workflow step that runs
// it, as the bash script the step runs from the guard's first line to the end
// of the step's run: block. It slices by stable markers so a missing marker
// fails clearly instead of running an empty or partial guard, and it pins that
// every expected absolute path is present so a renamed path cannot silently
// skip the test's substitution.
func auditBwrapGuardScripts(t *testing.T, workflow string) map[string]string {
	t.Helper()

	scripts := map[string]string{}

	for _, name := range []string{auditBwrapGuardLoadStep, auditBwrapGuardReassertStep} {
		block := auditStepBlock(t, workflow, "      - name: "+name)

		lines := strings.Split(block, "\n")

		runAt := slices.Index(lines, "        run: |")
		if runAt < 0 {
			t.Fatalf("the step %q holds no \"        run: |\" block: %q", name, block)
		}

		var body []string

		for _, line := range lines[runAt+1:] {
			if line == "" {
				continue
			}

			if !strings.HasPrefix(line, "          ") {
				t.Fatalf("the step %q has a run: line with unexpected indentation: %q", name, line)
			}

			body = append(body, strings.TrimPrefix(line, "          "))
		}

		guardAt := slices.Index(body, auditBwrapGuardStart)
		if guardAt < 0 {
			t.Fatalf("the step %q holds no guard start line %q: the test slices each copy by that stable marker and fails clearly when it changes (issue #1095)", name, auditBwrapGuardStart)
		}

		script := "set -euo pipefail\n" + strings.Join(body[guardAt:], "\n") + "\n"

		for _, path := range auditBwrapGuardSystemPaths {
			if !strings.Contains(script, path) {
				t.Fatalf("the step %q's guard does not name the expected absolute path %q: the test rewrites every path the guard reads or runs under t.TempDir() and fails when one is renamed, so it cannot silently skip the substitution and reach the real system (issue #1095)", name, path)
			}
		}

		scripts[name] = script
	}

	return scripts
}
