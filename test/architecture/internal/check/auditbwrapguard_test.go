package check_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestAuditWorkflowBwrapGuardBehaviour pins the behaviour of the bubblewrap
// AppArmor guard in both workflow steps that run it (issue #1095, ADR 0040):
// the guard is extracted from the shipped workflow and run by bash against a
// private input root under t.TempDir(), so no root, sudo, AppArmor or real
// bwrap is needed.
//
// The guard's input root is the optional environment variable
// AUDIT_BWRAP_GUARD_ROOT, empty in production:
//
//	guard_root="${AUDIT_BWRAP_GUARD_ROOT:-}"
//
// With it empty every path is the workflow's absolute production path; with it
// set every path the guard reads or runs is under the root:
//
//	${guard_root}/usr/bin/sudo
//	${guard_root}/usr/bin/gnucat
//	${guard_root}/usr/bin/bwrap
//	${guard_root}/sys/kernel/security/apparmor/profiles
//	${guard_root}/proc/sys/kernel/apparmor_restrict_unprivileged_userns
//	${guard_root}/proc/self/attr/apparmor/current
//
// (The `--ro-bind / /` arguments stay as they are; the test's stand-in bwrap
// ignores them.) The guard reads the loaded profiles through the sudo/gnucat
// pair, the label through bwrap and the sysctl through the sudo/gnucat pair, so
// the test lays out a fake filesystem with executable stand-ins:
//
//	root/usr/bin/sudo  -> exec "$@"
//	root/usr/bin/gnucat -> /bin/cat "$1"
//	root/usr/bin/bwrap -> prints root/proc/self/attr/apparmor/current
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
		loadStep     = "Load the AppArmor profile for bubblewrap"
		reassertStep = "Re-assert the bubblewrap AppArmor guard"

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

		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", path, err)
		}
	}

	writeFile := func(t *testing.T, path, content string) {
		t.Helper()

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	for _, step := range []string{loadStep, reassertStep} {
		script := scripts[step]

		// Pin the input-root interface before running anything: without it the
		// guard would reach the host's /usr/bin/sudo and real AppArmor state.
		for _, want := range []string{
			`guard_root="${AUDIT_BWRAP_GUARD_ROOT:-}"`,
			"${guard_root}/usr/bin/sudo",
			"${guard_root}/usr/bin/gnucat",
			"${guard_root}/usr/bin/bwrap",
			"${guard_root}/sys/kernel/security/apparmor/profiles",
			"${guard_root}/proc/sys/kernel/apparmor_restrict_unprivileged_userns",
			"${guard_root}/proc/self/attr/apparmor/current",
		} {
			if !strings.Contains(script, want) {
				t.Fatalf("the %q step's guard does not hold %q: the guard must take the optional input root AUDIT_BWRAP_GUARD_ROOT (guard_root=\"${AUDIT_BWRAP_GUARD_ROOT:-}\") and prefix every path it reads or runs with ${guard_root}, so the test can observe its refusals under t.TempDir() with no root, sudo or AppArmor (issue #1095)", step, want)
			}
		}

		for _, row := range rows {
			t.Run(step+": "+row.name, func(t *testing.T) {
				t.Parallel()

				root := t.TempDir()

				for _, dir := range []string{
					"usr/bin",
					"sys/kernel/security/apparmor",
					"proc/sys/kernel",
					"proc/self/attr/apparmor",
				} {
					if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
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

				cmd := exec.Command("bash", "-c", script)
				cmd.Env = []string{"AUDIT_BWRAP_GUARD_ROOT=" + root}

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

// auditBwrapGuardScripts extracts the guard from each workflow step that runs
// it, as the bash script the step runs from the guard_root binding to the end
// of the step's run: block. It pins that both steps hold the same guard input
// shape and fails when the guard is not there.
func auditBwrapGuardScripts(t *testing.T, workflow string) map[string]string {
	t.Helper()

	scripts := map[string]string{}

	for _, name := range []string{
		"Load the AppArmor profile for bubblewrap",
		"Re-assert the bubblewrap AppArmor guard",
	} {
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

		guardAt := slices.Index(body, `guard_root="${AUDIT_BWRAP_GUARD_ROOT:-}"`)
		if guardAt < 0 {
			t.Fatalf("the step %q holds no guard_root=\"${AUDIT_BWRAP_GUARD_ROOT:-}\" line: the guard must take the optional input root so the behavioural test can run it without root, sudo or AppArmor (issue #1095)", name)
		}

		scripts[name] = "set -euo pipefail\n" + strings.Join(body[guardAt:], "\n") + "\n"
	}

	return scripts
}
