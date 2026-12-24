package check_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// The move to ubuntu-26.04 and the switch to kjanat/actionlint (issues #576
// and #577, ADR 0040's amendment on the runner image): the label, the GNU
// coreutils by their /usr/bin/gnu<tool> paths and their per-job check, the
// bwrap AppArmor removal and guard, the script files' bash shebang and the
// resolute bubblewrap and socat pins.

const auditRealWorkflow = "../../../../.github/workflows/scheduled-security-audit.yml"

// The per-job GNU coreutil lists of #577 section 2, re-derived from the
// workflow on this branch: every coreutil its run: scripts call, the wrapper's
// 11 in the model job, readlink for the GNU check's own tool, and true for the
// model job's sudo check.
const (
	auditChecksGNUList  = "basename cat chmod cp cut dirname head install ln mkdir readlink rm seq sha256sum sort tail timeout touch tr wc"
	auditModelGNUList   = "base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc"
	auditPublishGNUList = "install ls mkdir readlink rm sha256sum"
)

func TestAuditWorkflowPinsUbuntu2604AndKjanatActionlint(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if got := strings.Count(acceptedWorkflow, "    runs-on: ubuntu-26.04\n"); got != 3 {
		t.Errorf("the accepted shape holds %d runs-on: ubuntu-26.04 lines, want 3, one on each job (issues #576, #577)", got)
	}

	if strings.Contains(acceptedWorkflow, "ubuntu-24.04") {
		t.Errorf("the accepted shape still names ubuntu-24.04, want ubuntu-26.04 on every job (issue #577)")
	}

	for _, want := range []string{
		"          # renovate: datasource=github-releases depName=kjanat/actionlint\n          ACTIONLINT_VERSION: v1.17.1\n",
		"          # renovate: datasource=github-release-attachments depName=kjanat/actionlint digestVersion=v1.17.1\n",
		"https://github.com/kjanat/actionlint/releases/download/",
	} {
		if !strings.Contains(acceptedWorkflow, want) {
			t.Errorf("the accepted shape holds no %q, want the kjanat/actionlint v1.17.1 pin (issue #576)", want)
		}
	}

	if strings.Contains(acceptedWorkflow, "rhysd/actionlint") {
		t.Errorf("the accepted shape still names rhysd/actionlint, want kjanat/actionlint v1.17.1 (issue #576)")
	}

	for _, tc := range []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "ubuntu-latest on the jobs",
			doc:  mutateEvery(t, acceptedWorkflow, "    runs-on: ubuntu-26.04\n", "    runs-on: ubuntu-latest\n"),
			want: []string{"ubuntu-26.04"},
		},
		{
			name: "ubuntu-24.04 on the jobs",
			doc:  mutateEvery(t, acceptedWorkflow, "    runs-on: ubuntu-26.04\n", "    runs-on: ubuntu-24.04\n"),
			want: []string{"ubuntu-26.04"},
		},
		{
			name: "the old rhysd actionlint owner and URL",
			doc: mutate(t, mutate(t,
				mutateEvery(t, mutateEvery(t, acceptedWorkflow,
					"depName=kjanat/actionlint", "depName=rhysd/actionlint"),
					"https://github.com/kjanat/actionlint/", "https://github.com/rhysd/actionlint/"),
				"digestVersion=v1.17.1", "digestVersion=v1.7.12"),
				"ACTIONLINT_VERSION: v1.17.1", "ACTIONLINT_VERSION: v1.7.12"),
			want: []string{"kjanat/actionlint"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want,
				"the runner label or actionlint owner of "+tc.name)
		})
	}

	t.Run("the runs-on refusal names the /usr/bin/gnu paths", func(t *testing.T) {
		t.Parallel()

		doc := mutateEvery(t, acceptedWorkflow, "    runs-on: ubuntu-26.04\n", "    runs-on: ubuntu-latest\n")

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
			[]string{"runs-on", "ubuntu-26.04", "/usr/bin/gnu"},
			"the runs-on refusal naming the GNU coreutil paths")
	})
}

func TestAuditWorkflowRequiresGNUCoreutilPathsAndLists(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	cases := []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "a bare mkdir in the checks job",
			doc: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnumkdir -p \"${RUNNER_TEMP}/results/govulncheck\"\n",
				"          mkdir -p \"${RUNNER_TEMP}/results/govulncheck\"\n"),
			want: []string{"mkdir", "/usr/bin/gnu"},
		},
		{
			name: "a bare install under sudo in the model job",
			doc: mutate(t, acceptedWorkflow,
				"          /usr/bin/sudo /usr/bin/gnuinstall -d -o root -g root -m 0755 /srv /srv/audit\n",
				"          /usr/bin/sudo /usr/bin/install -d -o root -g root -m 0755 /srv /srv/audit\n"),
			want: []string{"install", "/usr/bin/gnu"},
		},
		{
			name: "a bare mkdir in the publish job",
			doc: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnumkdir -p \"${bin}\" \"${dl}\"\n",
				"          mkdir -p \"${bin}\" \"${dl}\"\n"),
			want: []string{"mkdir", "/usr/bin/gnu"},
		},
		{
			name: "a bare timeout in the checks job",
			doc: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnutimeout 8m osv-scanner scan source --recursive . > \"${out}/repository.json\" 2> \"${out}/repository.stderr\" || rc=$?\n",
				"          timeout 8m osv-scanner scan source --recursive . > \"${out}/repository.json\" 2> \"${out}/repository.stderr\" || rc=$?\n"),
			want: []string{"timeout", "/usr/bin/gnu"},
		},
		{
			name: "a bare timeout in the model job",
			doc: mutate(t, acceptedWorkflow,
				"          if ! /usr/bin/gnutimeout --kill-after=5 60 /usr/bin/gnusha256sum --check --strict /srv/audit/actions.sha256; then\n",
				"          if ! timeout --kill-after=5 60 /usr/bin/gnusha256sum --check --strict /srv/audit/actions.sha256; then\n"),
			want: []string{"timeout", "/usr/bin/gnu"},
		},
		{
			name: "a bare timeout in the publish job",
			doc: mutate(t, acceptedWorkflow,
				"          if ! ci/auditpublish artifacts -job publish -gh \"$(command -v gh)\" -tmp \"${RUNNER_TEMP}\"; then\n",
				"          if ! ci/auditpublish artifacts -job publish -gh \"$(command -v gh)\" -tmp \"${RUNNER_TEMP}\"; then\n          timeout 1m true\n"),
			want: []string{"timeout", "/usr/bin/gnu"},
		},
		{
			name: "checks list missing mkdir",
			doc: mutate(t, acceptedWorkflow,
				"          for tool in "+auditChecksGNUList+"; do\n",
				"          for tool in "+strings.Replace(" "+auditChecksGNUList+" ", " mkdir ", " ", 1)+"; do\n"),
			want: []string{"Check the GNU coreutils", "mkdir"},
		},
		{
			name: "model list missing chown",
			doc: mutate(t, acceptedWorkflow,
				"          for tool in "+auditModelGNUList+"; do\n",
				"          for tool in "+strings.Replace(" "+auditModelGNUList+" ", " chown ", " ", 1)+"; do\n"),
			want: []string{"Check the GNU coreutils", "chown"},
		},
		{
			name: "model list missing ln",
			doc: mutate(t, acceptedWorkflow,
				"          for tool in "+auditModelGNUList+"; do\n",
				"          for tool in "+strings.Replace(" "+auditModelGNUList+" ", " ln ", " ", 1)+"; do\n"),
			want: []string{"Check the GNU coreutils", "ln"},
		},
		{
			name: "publish list missing rm",
			doc: mutate(t, acceptedWorkflow,
				"          for tool in "+auditPublishGNUList+"; do\n",
				"          for tool in "+strings.Replace(" "+auditPublishGNUList+" ", " rm ", " ", 1)+"; do\n"),
			want: []string{"Check the GNU coreutils", "rm"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.name)
		})
	}

	const govulncheckMkdir = "          /usr/bin/gnumkdir -p \"${RUNNER_TEMP}/results/govulncheck\"\n"

	for _, tc := range []struct {
		name string
		cmd  string
		want []string
	}{
		{"sudo -u runner mkdir x", "sudo -u runner mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo --user=runner mkdir x", "sudo --user=runner mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"xargs -I {} mkdir {}", "xargs -I {} mkdir {}", []string{"mkdir", "/usr/bin/gnu"}},
		{"xargs -n 1 mkdir", "xargs -n 1 mkdir", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo FOO=bar mkdir x", "sudo FOO=bar mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo -uroot mkdir x", "sudo -uroot mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"xargs -I{} mkdir {}", "xargs -I{} mkdir {}", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo -Eu root mkdir x", "sudo -Eu root mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo -- mkdir x", "sudo -- mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo \"FOO=bar\" mkdir x", "sudo \"FOO=bar\" mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo 'FOO=bar' mkdir x", "sudo 'FOO=bar' mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo -- FOO=bar mkdir x", "sudo -- FOO=bar mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"sudo -- \"FOO=bar\" mkdir x", "sudo -- \"FOO=bar\" mkdir x", []string{"mkdir", "/usr/bin/gnu"}},
		{"xargs -- mkdir", "xargs -- mkdir", []string{"mkdir", "/usr/bin/gnu"}},
	} {
		t.Run("command option value: "+tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, govulncheckMkdir, "          "+tc.cmd+"\n")

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), tc.want,
				"the bare coreutil behind "+tc.name)
		})
	}

	for _, tc := range []struct {
		name string
		cmd  string
		want []string
	}{
		{"an unrecognised sudo option", "sudo --frobnicate runner mkdir x", []string{"sudo", "--frobnicate", "an option this check does not know"}},
		{"an unrecognised xargs option", "xargs --frobnicate 1 mkdir", []string{"xargs", "--frobnicate", "an option this check does not know"}},
		{"sudo -h fails closed", "sudo -h mkdir x", []string{"sudo", "-h"}},
		{"sudo --host=x fails closed", "sudo --host=x mkdir y", []string{"sudo", "--host=x"}},
		{"sudo FOO-1=x mkdir x", "sudo FOO-1=x mkdir x", []string{"sudo"}},
		{"sudo -- FOO-1=x mkdir x", "sudo -- FOO-1=x mkdir x", []string{"sudo"}},
		{"sudo /x=y mkdir x", "sudo /x=y mkdir x", []string{"sudo"}},
		{"sudo -- /x=y mkdir x", "sudo -- /x=y mkdir x", []string{"sudo"}},
		{"sudo FOO+=bar true", "sudo FOO+=bar true", []string{"sudo FOO+=bar"}},
		{"sudo a[0]=x true", "sudo a[0]=x true", []string{"sudo a[0]=x"}},
		{"sudo -- FOO+=bar true", "sudo -- FOO+=bar true", []string{"sudo FOO+=bar"}},
		{"sudo -- a[0]=x true", "sudo -- a[0]=x true", []string{"sudo a[0]=x"}},
	} {
		t.Run(tc.name+" fails closed", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, govulncheckMkdir, "          "+tc.cmd+"\n")

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), tc.want,
				"the scanner refusing "+tc.name+" rather than passing it")
		})
	}

	// Ubuntu 26.04's sudo is sudo-rs, whose grammar around an assignment is
	// unconfirmed, so a dash word after an assignment word or sudo's -- is
	// refused with its own message rather than taken as the command, not as
	// an option this check does not know (issues #1096 and #1097). A word
	// holding = that is no NAME=value sudo takes as an assignment (FOO+=bar,
	// a[0]=x, FOO-1=x) is refused with a message of its own too, not the
	// unknown-option one: it is no option (issue #1096). The injected line
	// still draws its step's pinned-script refusal, so each row pins that the
	// coreutil scanner itself refuses the word.
	const sudoUnknownAssign = "a word with = that is no NAME=value sudo takes as an assignment"

	for _, tc := range []struct {
		name    string
		cmd     string
		want    []string
		notWant []string
	}{
		{
			name:    "sudo FOO=bar -u root mkdir x",
			cmd:     "sudo FOO=bar -u root mkdir x",
			want:    []string{"sudo -u", "a dash word after sudo's -- or an assignment, where sudo-rs's grammar is unconfirmed"},
			notWant: []string{"an option this check does not know", sudoUnknownAssign},
		},
		{
			name:    "sudo FOO=x -u root sha256sum f",
			cmd:     "sudo FOO=x -u root sha256sum f",
			want:    []string{"sudo -u", "a dash word after sudo's -- or an assignment, where sudo-rs's grammar is unconfirmed"},
			notWant: []string{"an option this check does not know", sudoUnknownAssign},
		},
		{
			name:    "sudo FOO=x -- mkdir x",
			cmd:     "sudo FOO=x -- mkdir x",
			want:    []string{"sudo --", "a dash word after sudo's -- or an assignment, where sudo-rs's grammar is unconfirmed"},
			notWant: []string{"an option this check does not know", sudoUnknownAssign},
		},
		{
			name:    "sudo FOO+=bar true",
			cmd:     "sudo FOO+=bar true",
			want:    []string{"sudo FOO+=bar", sudoUnknownAssign},
			notWant: []string{"an option this check does not know"},
		},
		{
			name:    "sudo a[0]=x true",
			cmd:     "sudo a[0]=x true",
			want:    []string{"sudo a[0]=x", sudoUnknownAssign},
			notWant: []string{"an option this check does not know"},
		},
		{
			name:    "sudo -- FOO+=bar true",
			cmd:     "sudo -- FOO+=bar true",
			want:    []string{"sudo FOO+=bar", sudoUnknownAssign},
			notWant: []string{"an option this check does not know"},
		},
		{
			name:    "sudo -- a[0]=x true",
			cmd:     "sudo -- a[0]=x true",
			want:    []string{"sudo a[0]=x", sudoUnknownAssign},
			notWant: []string{"an option this check does not know"},
		},
		{
			name:    "sudo FOO-1=x true",
			cmd:     "sudo FOO-1=x true",
			want:    []string{"sudo FOO-1=x", sudoUnknownAssign},
			notWant: []string{"an option this check does not know"},
		},
	} {
		t.Run("a sudo assignment word or dash word after an assignment fails closed: "+tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, govulncheckMkdir, "          "+tc.cmd+"\n")
			got := check.AuditWorkflow([]byte(doc))

			auditRequireNewRefusalOf(t, accepted, got, tc.want,
				"the scanner refusing "+tc.cmd+" after its assignment rather than passing it")

			fresh := strings.Join(auditFreshNewMessages(t, accepted, got, tc.want,
				"the scanner refusing "+tc.cmd+" after its assignment rather than passing it"), "\n")
			for _, unwanted := range tc.notWant {
				if strings.Contains(fresh, unwanted) {
					t.Errorf("AuditWorkflow() = %q, want no message holding %q: a sudo assignment word or dash word after an assignment needs its own message, not the other's (issue #1096)", fresh, unwanted)
				}
			}
		})
	}
}

// auditGNUStepBlock finds the "Check the GNU coreutils" step block whose for
// loop names list, the list making it unique among the three jobs.
func auditGNUStepBlock(t *testing.T, doc, list string) string {
	t.Helper()

	marker := "          for tool in " + list + "; do\n"
	if got := strings.Count(doc, marker); got != 1 {
		t.Fatalf("the fixture holds the GNU coreutils loop %q %d times, want once", marker, got)
	}

	at := strings.Index(doc, marker)
	head := "      - name: Check the GNU coreutils\n"
	start := strings.LastIndex(doc[:at], head)
	if start < 0 {
		t.Fatalf("the GNU coreutils loop %q has no step head %q before it", marker, head)
	}

	endRel := strings.Index(doc[at:], "\n          done\n")
	if endRel < 0 {
		t.Fatalf("the GNU coreutils loop %q has no closing done", marker)
	}

	end := at + endRel + len("\n          done\n")

	return doc[start:end]
}

func TestAuditWorkflowPinsTheGNUCoreutilsCheckInEveryJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	for _, job := range []struct {
		name string
		list string
	}{
		{"checks", auditChecksGNUList},
		{"model", auditModelGNUList},
		{"publish", auditPublishGNUList},
	} {
		t.Run(job.name+": missing GNU coreutils step", func(t *testing.T) {
			t.Parallel()

			block := auditGNUStepBlock(t, acceptedWorkflow, job.list)
			doc := mutate(t, acceptedWorkflow, block, "")

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{"Check the GNU coreutils"},
				"the "+job.name+" job without its GNU coreutils check")
		})
	}

	moveAfter := func(t *testing.T, list, afterHead string) string {
		t.Helper()

		doc := mutate(t, acceptedWorkflow, auditGNUStepBlock(t, acceptedWorkflow, list), "")
		block := auditGNUStepBlock(t, acceptedWorkflow, list)
		after := auditStepBlock(t, doc, afterHead)

		return mutate(t, doc, after, after+block)
	}

	for _, tc := range []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "checks GNU check after the record step",
			doc:  moveAfter(t, auditChecksGNUList, "      - name: Record the audited commit and the latest release tag"),
			want: []string{"Check the GNU coreutils", "before"},
		},
		{
			name: "model GNU check after the fetch step",
			doc:  moveAfter(t, auditModelGNUList, "      - name: Fetch the audited commit"),
			want: []string{"Check the GNU coreutils", "before"},
		},
		{
			name: "publish GNU check after the download step",
			doc:  moveAfter(t, auditPublishGNUList, "      - name: List the run's artifacts and download the model's ciphertext"),
			want: []string{"Check the GNU coreutils", "before"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.name)
		})
	}

	checksBlock := auditGNUStepBlock(t, acceptedWorkflow, auditChecksGNUList)

	t.Run("the gnureadlink check after the tool loop", func(t *testing.T) {
		t.Parallel()

		lines := strings.SplitAfter(checksBlock, "\n")
		// lines[3] is set, lines[4:13] are the gnureadlink dpkg-query, --version
		// check and its case; the loop follows from line 13 to the closing done.
		if len(lines) < 16 || !strings.Contains(lines[4], "/usr/bin/gnureadlink") {
			t.Fatalf("the checks GNU coreutils step is not the shape this case reorders: %q", checksBlock)
		}

		reordered := strings.Join(lines[:4], "") + strings.Join(lines[13:], "") + strings.Join(lines[4:13], "")
		doc := mutate(t, acceptedWorkflow, checksBlock, reordered)

		auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)),
			[]string{"Check the GNU coreutils", "gnureadlink", "first"},
			"the GNU coreutils check that verifies the tools before gnureadlink")
	})

	for _, tc := range []struct {
		name string
		old  string
		new  string
		want []string
	}{
		{
			name: "the dpkg-query ownership check dropped",
			old:  "            /usr/bin/dpkg-query -S \"/usr/bin/gnu${tool}\" | /usr/bin/grep -x \"gnu-coreutils: /usr/bin/gnu${tool}\" >/dev/null\n",
			new:  "",
			want: []string{"Check the GNU coreutils", "dpkg-query"},
		},
		{
			name: "the dpkg-query ownership check with grep -qx",
			old:  "            /usr/bin/dpkg-query -S \"/usr/bin/gnu${tool}\" | /usr/bin/grep -x \"gnu-coreutils: /usr/bin/gnu${tool}\" >/dev/null\n",
			new:  "            /usr/bin/dpkg-query -S \"/usr/bin/gnu${tool}\" | /usr/bin/grep -qx \"gnu-coreutils: /usr/bin/gnu${tool}\"\n",
			want: []string{"Check the GNU coreutils", "grep -x", ">/dev/null"},
		},
		{
			name: "the gnureadlink -f path check dropped",
			old: "            resolved=\"$(/usr/bin/gnureadlink -f \"/usr/bin/gnu${tool}\")\"\n" +
				"            if [ \"${resolved}\" != \"/usr/bin/gnu${tool}\" ]; then\n" +
				"              echo \"::error title=Audit checks::/usr/bin/gnu${tool} is not its own path: see runbook step 11\"\n" +
				"              exit 1\n" +
				"            fi\n",
			new:  "",
			want: []string{"Check the GNU coreutils", "gnureadlink -f"},
		},
		{
			name: "the version parameter expansion changed",
			old:  "            case \"${version%%$'\\n'*}\" in\n",
			new:  "            case \"${version}\" in\n",
			want: []string{"Check the GNU coreutils", "${version%%"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			block := strings.Replace(checksBlock, tc.old, tc.new, 1)
			if block == checksBlock {
				t.Fatalf("the checks GNU coreutils step holds no %q to change", tc.old)
			}

			doc := mutate(t, acceptedWorkflow, checksBlock, block)
			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), tc.want,
				"the GNU coreutils check with "+tc.name)
		})
	}
}

func TestAuditWorkflowScriptFilesUseBashShebang(t *testing.T) {
	t.Parallel()

	workflow, err := os.ReadFile(filepath.FromSlash(auditRealWorkflow))
	if err != nil {
		t.Fatalf("read %s: %v", auditRealWorkflow, err)
	}

	scriptPattern := regexp.MustCompile(`(?:^|[ \t"'=])((?:[A-Za-z0-9._-]+/)*[A-Za-z0-9._-]+\.sh)(?:$|[ \t"'])`)

	// The script files are read through the repository's root, so no path the workflow names reaches
	// past it.
	repo, err := os.OpenRoot(filepath.FromSlash("../../../.."))
	if err != nil {
		t.Fatalf("open the repository's root: %v", err)
	}

	t.Cleanup(func() { _ = repo.Close() })

	var scripts []string

	for _, line := range strings.Split(string(workflow), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		for _, m := range scriptPattern.FindAllStringSubmatch(line, -1) {
			rel := m[1]
			if !strings.HasPrefix(rel, ".github/scripts/") || strings.Contains(rel, ".github/workflows/") {
				continue
			}

			if _, err := repo.Stat(filepath.FromSlash(rel)); err != nil {
				continue
			}

			if !containsString(scripts, rel) {
				scripts = append(scripts, rel)
			}
		}
	}

	want := ".github/scripts/install-claude-code.sh"
	if !containsString(scripts, want) {
		t.Fatalf("%s names no script file %s, want the install script the model job runs (issue #577)", auditRealWorkflow, want)
	}

	for _, rel := range scripts {
		body, err := repo.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		first, _, _ := strings.Cut(string(body), "\n")
		first = strings.TrimSuffix(first, "\r")

		if first != "#!/bin/bash" {
			t.Errorf("%s starts with %q, want exactly %q: the model job on ubuntu-26.04 must not run the shebang's env through uutils' /usr/bin/env, and /bin/bash is the same path on every Ubuntu runner (issue #577, ADR 0040)", rel, first, "#!/bin/bash")
		}
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}

	return false
}

// auditReplaceInStep returns doc with old replaced by new inside the step whose
// head line is head, failing unless old occurs once in that step.
func auditReplaceInStep(t *testing.T, doc, head, old, new string) string {
	t.Helper()

	block := auditStepBlock(t, doc, head)
	if got := strings.Count(block, old); got != 1 {
		t.Fatalf("the step %q holds %q %d times, want exactly once", head, old, got)
	}

	return mutate(t, doc, block, strings.Replace(block, old, new, 1))
}

func TestAuditWorkflowPinsTheBwrapAppArmorRemovalAndGuard(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	const (
		loadStepName = "Load the AppArmor profile for bubblewrap"
		reStepName   = "Re-assert the bubblewrap AppArmor guard"
		stopStepName = "Stop Docker and remove the runner user's sudo rule"

		loadHead = "      - name: " + loadStepName
		reHead   = "      - name: " + reStepName
		stopHead = "      - name: " + stopStepName

		removeLine  = "          /usr/bin/sudo /usr/sbin/apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict\n"
		loadLine    = "          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n"
		disableLine = "          /usr/bin/sudo /usr/bin/gnuln -sf /etc/apparmor.d/bwrap-userns-restrict /etc/apparmor.d/disable/bwrap-userns-restrict\n"

		guardReadBlock = "          if ! profiles=\"$(/usr/bin/sudo /usr/bin/gnucat /sys/kernel/security/apparmor/profiles)\"; then\n" +
			"            echo \"::error title=Audit model::the loaded AppArmor profiles could not be read: see runbook step 10\"\n" +
			"            exit 1\n" +
			"          fi\n"
		guardReadSudo   = "/usr/bin/sudo /usr/bin/gnucat /sys/kernel/security/apparmor/profiles"
		guardReadNoSudo = "/usr/bin/gnucat /sys/kernel/security/apparmor/profiles"
		guardName       = "            if [ \"${name}\" = \"shift2eu-audit-bwrap\" ]; then\n"
		guardRefuse     = "              bwrap|unpriv_bwrap|*//unpriv_bwrap|*//bwrap)\n"
		guardLabelBlock = "          label=\"$(/usr/bin/bwrap --unshare-all --die-with-parent --ro-bind / / /usr/bin/gnucat /proc/self/attr/apparmor/current)\"\n" +
			"          if [ \"${label}\" != \"shift2eu-audit-bwrap (unconfined)\" ]; then\n" +
			"            echo \"::error title=Audit model::bubblewrap runs under AppArmor label ${label}, want shift2eu-audit-bwrap (unconfined): see runbook step 10\"\n" +
			"            exit 1\n" +
			"          fi\n"
		guardLabelLine = "          if [ \"${label}\" != \"shift2eu-audit-bwrap (unconfined)\" ]; then\n"
		guardSeen      = "          seen=\"\"\n"
		guardSysctl    = "          if [ \"$(/usr/bin/sudo /usr/bin/gnucat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)\" != \"1\" ]; then\n"
	)

	loadBlock := auditStepBlock(t, acceptedWorkflow, loadHead)
	reBlock := auditStepBlock(t, acceptedWorkflow, reHead)
	stopBlock := auditStepBlock(t, acceptedWorkflow, stopHead)

	if !strings.Contains(loadBlock, "apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict") ||
		!strings.Contains(loadBlock, "apparmor_parser -r .github/security-audit/bwrap.apparmor") {
		t.Fatalf("the Load step holds no removal-then-load of the bwrap profiles: %q", loadBlock)
	}

	if strings.Contains(acceptedWorkflow, "/sys/kernel/security/apparmor/policy/profiles/*/attach") ||
		strings.Contains(acceptedWorkflow, "/sys/kernel/security/apparmor/policy/namespaces/*/profiles/*/attach") {
		t.Fatalf("the accepted shape still reads a per-profile attach glob, want the name set and the behavioural bwrap check instead")
	}

	guardFrom := strings.Index(loadBlock, guardReadBlock)
	if guardFrom < 0 {
		t.Fatalf("the Load step holds no bubblewrap guard: %q", loadBlock)
	}

	cases := []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "the removal after the load",
			doc: mutate(t, acceptedWorkflow,
				removeLine+disableLine+loadLine,
				disableLine+loadLine+removeLine),
			want: []string{loadStepName, "apparmor_parser -R", "before"},
		},
		{
			name: "the removal dropped",
			doc:  mutate(t, acceptedWorkflow, removeLine, ""),
			want: []string{loadStepName, "apparmor_parser -R"},
		},
		{
			name: "the load step's guard dropped",
			doc:  mutate(t, acceptedWorkflow, loadBlock, loadBlock[:guardFrom]),
			want: []string{loadStepName, "guard"},
		},
		{
			name: "the shift2eu-audit-bwrap name check dropped",
			doc: mutateEvery(t, acceptedWorkflow,
				guardName,
				"            if false; then\n"),
			want: []string{"shift2eu-audit-bwrap"},
		},
		{
			name: "the bwrap and unpriv_bwrap name check dropped",
			doc: mutateEvery(t, acceptedWorkflow,
				guardRefuse,
				"              no_such_profile)\n"),
			want: []string{"unpriv_bwrap"},
		},
		{
			name: "the sysctl check dropped",
			doc: mutateEvery(t, acceptedWorkflow,
				guardSysctl,
				"          if false; then\n"),
			want: []string{"apparmor_restrict_unprivileged_userns"},
		},
		{
			name: "the re-assertion step dropped",
			doc:  mutate(t, acceptedWorkflow, reBlock, ""),
			want: []string{reStepName},
		},
		{
			name: "the re-assertion step after the hardening step",
			doc:  mutate(t, mutate(t, acceptedWorkflow, reBlock, ""), stopBlock, stopBlock+reBlock),
			want: []string{reStepName, "before"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.name)
		})
	}

	for _, tc := range []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "the disable symlink dropped",
			doc:  auditReplaceInStep(t, acceptedWorkflow, loadHead, disableLine, ""),
			want: []string{loadStepName, "/etc/apparmor.d/disable/bwrap-userns-restrict"},
		},
		{
			name: "the disable symlink after the load",
			doc:  auditReplaceInStep(t, acceptedWorkflow, loadHead, disableLine+loadLine, loadLine+disableLine),
			want: []string{loadStepName, "gnuln", "before"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.name)
		})
	}

	for _, step := range []struct {
		name string
		head string
	}{
		{loadStepName, loadHead},
		{reStepName, reHead},
	} {
		for _, tc := range []struct {
			name string
			old  string
			new  string
			want []string
		}{
			{
				name: "profiles-list read missing",
				old:  guardReadBlock,
				new:  "",
				want: []string{"/sys/kernel/security/apparmor/profiles"},
			},
			{
				name: "profiles-list read not through /usr/bin/sudo /usr/bin/gnucat",
				old:  guardReadSudo,
				new:  guardReadNoSudo,
				want: []string{"/usr/bin/sudo /usr/bin/gnucat /sys/kernel/security/apparmor/profiles"},
			},
			{
				name: "exact shift2eu-audit-bwrap check missing",
				old:  guardName,
				new:  "            if false; then\n",
				want: []string{"shift2eu-audit-bwrap"},
			},
			{
				name: "bwrap and unpriv_bwrap refusal missing",
				old:  guardRefuse,
				new:  "              no_such_profile)\n",
				want: []string{"unpriv_bwrap"},
			},
			{
				name: "namespaced bwrap refusal missing",
				old:  guardRefuse,
				new:  "              bwrap|unpriv_bwrap)\n",
				want: []string{"//unpriv_bwrap"},
			},
			{
				name: "apparmor sub-namespace refusal added",
				old:  guardRefuse,
				new:  "              bwrap|unpriv_bwrap|*//unpriv_bwrap|*//bwrap|:*:bwrap)\n",
				want: []string{"bwrap|unpriv_bwrap|*//unpriv_bwrap|*//bwrap)"},
			},
			{
				name: "behavioural bwrap check missing",
				old:  guardLabelBlock,
				new:  "",
				want: []string{"/usr/bin/bwrap --unshare-all"},
			},
			{
				name: "behavioural bwrap check compares another label",
				old:  guardLabelLine,
				new:  "          if [ \"${label}\" != \"shift2eu-audit-bwrap\" ]; then\n",
				want: []string{"shift2eu-audit-bwrap (unconfined)"},
			},
			{
				name: "per-profile attach glob returns",
				old:  guardSeen,
				new:  guardSeen + "          for attach in /sys/kernel/security/apparmor/policy/profiles/*/attach; do\n",
				want: []string{"profiles/*/attach"},
			},
			{
				name: "sysctl check dropped",
				old:  guardSysctl,
				new:  "          if false; then\n",
				want: []string{"apparmor_restrict_unprivileged_userns"},
			},
		} {
			t.Run(step.name+": "+tc.name, func(t *testing.T) {
				t.Parallel()

				doc := auditReplaceInStep(t, acceptedWorkflow, step.head, tc.old, tc.new)
				want := append([]string{step.name}, tc.want...)

				auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), want, step.name+" "+tc.name)
			})
		}
	}

	if got := strings.Index(acceptedWorkflow, reHead+"\n"); got < 0 || got > strings.Index(acceptedWorkflow, stopHead+"\n") {
		t.Errorf("the accepted shape does not place %q before %q: the guard is re-asserted just before the hardening step (issue #577, ADR 0040)", reHead, stopHead)
	}
}

// auditResolutePinProblems returns every way doc fails the resolute bubblewrap
// and socat pins of #577 section 4: the resolute versions and digests, the GNU
// sha256sum check, and the bubblewrap version check after dpkg -i.
func auditResolutePinProblems(doc string) []string {
	var problems []string

	for _, want := range []string{
		"BUBBLEWRAP_VERSION: 0.11.1-1ubuntu0.3",
		`BUBBLEWRAP_DEB_SHA256: "d3a6c1b6b0e0474eaed6dbd055c0d601fd875af153976a0dc4aae75f4ea10868"`,
		"SOCAT_VERSION: 1.8.1.1-1ubuntu0.1",
		`SOCAT_DEB_SHA256: "7e216496b3dfd7c0d7d655f5230e3062c0db028e0a95afff79b00ee17f557188"`,
		`[ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`,
		`[ "$(/usr/bin/dpkg-query -W -f='${Version}' socat)" = "${SOCAT_VERSION}" ]`,
	} {
		if !strings.Contains(doc, want) {
			problems = append(problems, "holds no "+want)
		}
	}

	for _, refused := range []string{
		"BUBBLEWRAP_VERSION: 0.9.0-1ubuntu0.3",
		"SOCAT_VERSION: 1.8.0.0-4ubuntu0.1",
		`BUBBLEWRAP_DEB_SHA256: "2461f1beee9cb04c8942739fe1a2b37e7b7c2a3d518f0779dc75f9245baa3094"`,
		`SOCAT_DEB_SHA256: "46e854289b6b1c97e28be5d9293bea61e8633d00d6a65d9513f019c7232696fe"`,
	} {
		if strings.Contains(doc, refused) {
			problems = append(problems, "still holds the noble pin "+refused)
		}
	}

	dpkgAt := strings.Index(doc, `/usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`)
	versionAt := strings.Index(doc, `[ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`)
	if dpkgAt >= 0 && versionAt >= 0 && versionAt < dpkgAt {
		problems = append(problems, "checks bubblewrap's installed version before dpkg -i")
	}
	socatAt := strings.Index(doc, `[ "$(/usr/bin/dpkg-query -W -f='${Version}' socat)" = "${SOCAT_VERSION}" ]`)
	if dpkgAt >= 0 && socatAt >= 0 && socatAt < dpkgAt {
		problems = append(problems, "checks socat's installed version before dpkg -i")
	}

	if !strings.Contains(doc, `/usr/bin/gnusha256sum --check --strict -`) {
		problems = append(problems, "checks no digest with /usr/bin/gnusha256sum")
	}

	if strings.Contains(doc, `| sha256sum --check --strict -`) {
		problems = append(problems, "checks a digest with bare sha256sum")
	}

	return problems
}

func TestAuditWorkflowPinsResoluteBubblewrapAndSocat(t *testing.T) {
	t.Parallel()

	fixture := string(auditWorkflowFixtureBytes(t))
	workflow, err := os.ReadFile(filepath.FromSlash(auditRealWorkflow))
	if err != nil {
		t.Fatalf("read %s: %v", auditRealWorkflow, err)
	}

	for _, tc := range []struct {
		name string
		doc  string
	}{
		{"valid.yml", fixture},
		{"the shipped workflow", string(workflow)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if problems := auditResolutePinProblems(tc.doc); len(problems) != 0 {
				t.Errorf("%s fails the resolute bubblewrap and socat pins: %v (issue #577, ADR 0040)", tc.name, problems)
			}
		})
	}

	install := auditStepBlock(t, fixture, "      - name: Install the pinned tools")

	for _, tc := range []struct {
		name string
		doc  string
		want string
	}{
		{"the resolute pins", install, ""},
		{
			name: "a noble bubblewrap pin",
			doc:  strings.Replace(install, "BUBBLEWRAP_VERSION: 0.11.1-1ubuntu0.3", "BUBBLEWRAP_VERSION: 0.9.0-1ubuntu0.3", 1),
			want: "still holds the noble pin BUBBLEWRAP_VERSION: 0.9.0-1ubuntu0.3",
		},
		{
			name: "a noble socat pin",
			doc:  strings.Replace(install, "SOCAT_VERSION: 1.8.1.1-1ubuntu0.1", "SOCAT_VERSION: 1.8.0.0-4ubuntu0.1", 1),
			want: "still holds the noble pin SOCAT_VERSION: 1.8.0.0-4ubuntu0.1",
		},
		{
			name: "the bubblewrap version check before dpkg -i",
			doc: mutate(t, install,
				`          /usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`+"\n"+
					`          [ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`,
				`          [ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`+"\n"+
					`          /usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`),
			want: "checks bubblewrap's installed version before dpkg -i",
		},
		{
			name: "the socat version check dropped",
			doc: mutate(t, install,
				"\n          [ \"$(/usr/bin/dpkg-query -W -f='${Version}' socat)\" = \"${SOCAT_VERSION}\" ]", ""),
			want: "dpkg-query -W -f='${Version}' socat",
		},
		{
			name: "the socat version check before dpkg -i",
			doc: mutate(t, install,
				`          /usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`+"\n"+
					`          [ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`+"\n"+
					`          [ "$(/usr/bin/dpkg-query -W -f='${Version}' socat)" = "${SOCAT_VERSION}" ]`,
				`          [ "$(/usr/bin/dpkg-query -W -f='${Version}' socat)" = "${SOCAT_VERSION}" ]`+"\n"+
					`          /usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`+"\n"+
					`          [ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`),
			want: "checks socat's installed version before dpkg -i",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := strings.Join(auditResolutePinProblems(tc.doc), "\n")
			if tc.want == "" {
				if problems != "" {
					t.Errorf("%s = %q, want no problem", tc.name, problems)
				}

				return
			}

			if !strings.Contains(problems, tc.want) {
				t.Errorf("%s = %q, want a problem holding %q", tc.name, problems, tc.want)
			}
		})
	}
}
