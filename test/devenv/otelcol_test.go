// Pins the local OpenTelemetry Collector of PRD #646 milestone 1 in dev/lima.yaml (issue #646): the
// otelcol-contrib release pinned by version and by a SHA-256 per architecture, each with its Renovate
// comment, the checksum checked before the archive is extracted (decision 10), the dedicated system user the
// service runs as (decision 2), the configuration dev/otelcol.yaml installed byte for byte, the on/off switch
// dev/telemetry-switch.sh installed byte for byte, the system unit that runs the installed Collector, the key
// file provisioning never writes (decisions 4 and 5), and the port forward that keeps a process on the Mac
// from writing into the Honeycomb environment through the VM's key (decision 9).
//
// The tests read dev/lima.yaml, dev/otelcol.yaml and the runbook's Observability section only: no Collector is
// installed, no Honeycomb account is reached and no key is read (CLAUDE.md rules 2 and 3).
package devenv_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// devEnvironmentDocPath is the runbook whose Observability section holds the filesystem query of PRD #646 M3.2.
const devEnvironmentDocPath = "docs/dev-environment.md"

// The Collector's paths in the repository and in the VM, as PRD #646's decisions fix them.
const (
	otelcolConfigRepoPath  = "dev/otelcol.yaml"
	otelcolSwitchRepoPath  = "dev/telemetry-switch.sh"
	otelcolInstalledConfig = "/etc/shift2eu/otelcol.yaml"
	otelcolInstalledSwitch = "/usr/local/lib/shift2eu/telemetry/telemetry-switch.sh"
	otelcolKeyFilePath     = "/etc/shift2eu/otelcol.env"
	otelcolServiceUnit     = "otelcol.service"
	otelcolSystemUser      = "otelcol"
	otelcolRenovateDepName = "open-telemetry/opentelemetry-collector-releases"
)

// otelcolVersionShape is the shape of the release tag the version param holds: otelcol-contrib's releases are
// plain semantic versions with a leading v.
var otelcolVersionShape = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// otelcolDigestShape is the shape of the SHA-256 the two architecture params hold: 64 lowercase hex digits.
var otelcolDigestShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

// limaParamEntry is one entry of dev/lima.yaml's param: block: its name, its value without the quotes, the
// comment line directly above it (empty for a param without one) and the entry's line number.
type limaParamEntry struct {
	name    string
	value   string
	comment string
	line    int
}

// limaParamEntries returns every entry of the template's top-level param: block, in the order the template
// writes them, with the comment line directly above each one, which is where Renovate's annotation sits
// (CLAUDE.md rule 7).
func limaParamEntries(t *testing.T, template string) []limaParamEntry {
	t.Helper()

	lines := strings.Split(template, "\n")

	start := slices.Index(lines, "param:")
	if start < 0 {
		t.Fatalf("%s has no top-level param: block, so no tool version is pinned there (PRD #646 decision 10)", limaTemplateRepoPath)
	}

	var entries []limaParamEntry

	for i := start + 1; i < len(lines); i++ {
		line := lines[i]

		if strings.TrimSpace(line) == "" {
			continue
		}

		if !strings.HasPrefix(line, "  ") {
			break
		}

		match := limaParamValue.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		entry := limaParamEntry{name: match[1], value: strings.TrimSpace(match[2]), line: i + 1}

		if i > start+1 {
			above := strings.TrimSpace(lines[i-1])
			if strings.HasPrefix(above, "#") {
				entry.comment = above
			}
		}

		entries = append(entries, entry)
	}

	return entries
}

// otelcolParamWithComment returns the one entry of the param: block whose comment line directly above it holds
// every fragment wanted, and fails the test when there is none or more than one.
func otelcolParamWithComment(t *testing.T, entries []limaParamEntry, why string, wanted ...string) limaParamEntry {
	t.Helper()

	var found []limaParamEntry

	for _, entry := range entries {
		holds := true

		for _, want := range wanted {
			if !strings.Contains(entry.comment, want) {
				holds = false

				break
			}
		}

		if holds {
			found = append(found, entry)
		}
	}

	switch len(found) {
	case 1:
		return found[0]
	case 0:
		t.Fatalf("%s: no param of dev/lima.yaml has a line holding %s directly above it (%s): the pin needs the Renovate comment on the line above it, or nothing bumps it (CLAUDE.md rule 7)",
			limaTemplateRepoPath, strings.Join(wanted, " "), why)
	default:
		t.Fatalf("%s: %d params have a line holding %s directly above them, want exactly one (%s)",
			limaTemplateRepoPath, len(found), strings.Join(wanted, " "), why)
	}

	return limaParamEntry{}
}

// otelcolDigestParam returns the one entry of the param: block that holds the SHA-256 of the release's archive for
// one architecture, and fails the test when there is none or more than one. Its name tells the architectures apart:
// both digest params carry the identical Renovate comment, because the custom manager in .github/renovate.json5
// reads the digest from the line above each one, so the comment alone cannot say which architecture a param is for.
// The comment must still name the attachments of the release's repository, as the gh, cosign and shellcheck digests
// do (CLAUDE.md rule 7).
func otelcolDigestParam(t *testing.T, entries []limaParamEntry, version limaParamEntry, arch string) limaParamEntry {
	t.Helper()

	var found []limaParamEntry

	for _, entry := range entries {
		if !strings.Contains(strings.ToLower(entry.name), arch) {
			continue
		}

		if !strings.Contains(entry.comment, "datasource=github-release-attachments") ||
			!strings.Contains(entry.comment, "depName="+otelcolRenovateDepName) {
			continue
		}

		found = append(found, entry)
	}

	wanted := strings.Join([]string{"datasource=github-release-attachments", "depName=" + otelcolRenovateDepName}, " ")

	switch len(found) {
	case 1:
		return found[0]
	case 0:
		t.Fatalf("%s: no param whose name tells the %s architecture apart has a line holding %s directly above it (the SHA-256 of otelcol-contrib_%s_linux_%s.tar.gz): the pin needs the Renovate comment on the line above it, or nothing bumps it when the release moves (PRD #646 decision 10, CLAUDE.md rule 7)",
			limaTemplateRepoPath, arch, wanted, version.value, arch)
	default:
		t.Fatalf("%s: %d params whose name tells the %s architecture apart have a line holding %s directly above them, want exactly one (the SHA-256 of otelcol-contrib_%s_linux_%s.tar.gz)",
			limaTemplateRepoPath, len(found), arch, wanted, version.value, arch)
	}

	return limaParamEntry{}
}

// TestLimaTemplatePinsTheCollector pins the install of otelcol-contrib (PRD #646 decisions 2 and 10): a param
// for the release, a param for the release's SHA-256 per architecture, all three with the Renovate annotation
// that keeps them moving together, and a provisioning step that checks the digest before it extracts.
func TestLimaTemplatePinsTheCollector(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	entries := limaParamEntries(t, template)

	version := otelcolParamWithComment(t, entries,
		"the otelcol-contrib release the VM installs",
		"datasource=github-releases", "depName="+otelcolRenovateDepName)

	if !otelcolVersionShape.MatchString(version.value) {
		t.Errorf("%s line %d: %s = %q is no release tag: otelcol-contrib's releases are v<major>.<minor>.<patch> (PRD #646 decision 10)",
			limaTemplateRepoPath, version.line, version.name, version.value)
	}

	if version.value == "" {
		return
	}

	digests := make([]limaParamEntry, 0, 2)

	for _, arch := range []string{"amd64", "arm64"} {
		digest := otelcolDigestParam(t, entries, version, arch)

		if !strings.Contains(digest.comment, "digestVersion="+version.value) {
			t.Errorf("%s line %d: %s has %q directly above it, whose digestVersion is not %s: the version and both digests move together in one Renovate PR, and a digest left behind when the version moved has to fail provisioning, not install an unverified archive (PRD #646 decision 10, ADR 0017)",
				limaTemplateRepoPath, digest.line, digest.name, digest.comment, version.value)
		}

		if !otelcolDigestShape.MatchString(digest.value) {
			t.Errorf("%s line %d: %s = %q is no SHA-256: 64 lowercase hex digits, as gh's, cosign's and shellcheck's pins are (PRD #646 decision 10, ADR 0017). A digest left behind when the version moved has to fail provisioning, not install an unverified archive",
				limaTemplateRepoPath, digest.line, digest.name, digest.value)
		}

		digests = append(digests, digest)
	}

	step, ok := otelcolInstallStep(t, template, version, digests)
	if !ok {
		t.Fatalf("%s: no provisioning step downloads otelcol-contrib_<%s>_linux_<arch>.tar.gz and checks it against both %s and %s before it extracts: the version and the digests have to be checked together, or the archive is installed unverified (PRD #646 decision 10, ADR 0017)",
			limaTemplateRepoPath, version.name, digests[0].name, digests[1].name)
	}

	code := withoutComments(step.text())

	for _, want := range []struct {
		fragment string
		why      string
	}{
		{"otelcol-contrib_", "the release's asset name"},
		{"_linux_", "the asset's per-architecture suffix"},
		{".tar.gz", "the release's archive"},
		{"${PARAM_" + version.name + "}", "the pinned version, read as a param"},
		{"dpkg --print-architecture", "the guest's architecture, which picks the digest"},
	} {
		if !strings.Contains(code, want.fragment) {
			t.Errorf("%s step %d: the step that installs otelcol-contrib holds no %q (%s), so it installs something other than the pinned release (PRD #646 decision 10)",
				limaTemplateRepoPath, step.header, want.fragment, want.why)
		}
	}

	if problems := otelcolChecksumProblems(code); len(problems) > 0 {
		t.Errorf("%s step %d: the step that installs otelcol-contrib does not check the archive's SHA-256 before it extracts it: %s (want `check_pinned_sha256`, as gh, cosign and shellcheck use, or `sha256sum --check` followed by `tar`; PRD #646 decision 10, ADR 0017)\n%s",
			limaTemplateRepoPath, step.header, strings.Join(problems, "; "), code)
	}

	if problems := otelcolSignatureProblems(code); len(problems) > 0 {
		t.Errorf("%s step %d: the step that installs otelcol-contrib names no signature check of the release, so the archive is installed after its SHA-256 alone, which names no signer: %s (PRD #646 decision 10, ADR 0017; the pinned cosign verifies the release's `.sigstore.json` bundle against the workflow that published it, as the cosign install above verifies its own)\n%s",
			limaTemplateRepoPath, step.header, strings.Join(problems, "; "), code)
	}
	useradd := ""
	for _, line := range limaProvisionCodeLines(t, template) {
		if strings.Contains(line, "useradd") && strings.Contains(line, otelcolSystemUser) {
			useradd = line

			break
		}
	}

	if useradd == "" {
		t.Errorf("%s: no provisioning line creates the %s system user, so the Collector would run as the VM user, whose files and environment every agent shares (PRD #646 decision 2)",
			limaTemplateRepoPath, otelcolSystemUser)
	} else {
		if !strings.Contains(useradd, "--system") && !strings.Contains(useradd, " -r ") {
			t.Errorf("%s creates %s with %q, which does not make it a system account: the account exists for one service, has no aging and no home (PRD #646 decision 2)",
				limaTemplateRepoPath, otelcolSystemUser, useradd)
		}

		if !strings.Contains(useradd, "nologin") && !strings.Contains(useradd, "/bin/false") {
			t.Errorf("%s creates %s with %q, which gives it a login shell: nothing may log in as the account that holds the ingest key (PRD #646 decision 2)",
				limaTemplateRepoPath, otelcolSystemUser, useradd)
		}
	}
}

// otelcolInstallStep returns the provisioning step that installs otelcol-contrib, and whether there is one:
// its code names the release's archive, the version param, both digest params, and checks the digest before it
// extracts.
func otelcolInstallStep(t *testing.T, template string, version limaParamEntry, digests []limaParamEntry) (provisionScript, bool) {
	t.Helper()

	for _, script := range provisionScripts(t, template) {
		code := withoutComments(script.text())

		if !strings.Contains(code, "otelcol-contrib") || !strings.Contains(code, ".tar.gz") {
			continue
		}

		if !strings.Contains(code, version.name) {
			continue
		}

		names := true

		for _, digest := range digests {
			if !strings.Contains(code, digest.name) {
				names = false
			}
		}

		if names {
			return script, true
		}
	}

	return provisionScript{}, false
}

// otelcolChecksumProblems returns what the install step's code is missing from the archive's SHA-256 check, one
// message per missing part, and nothing when the digest is checked before the archive is extracted. The check is
// the otelcol-contrib section's alone, from the archive's name on: the same step also installs cosign and gh,
// whose own `check_pinned_sha256` and `tar` run earlier, and a search over the whole step would take one of their
// checks for the Collector's.
func otelcolChecksumProblems(code string) []string {
	anchor := strings.Index(code, "otelcol-contrib_")
	if anchor < 0 {
		return []string{"the step names no otelcol-contrib archive, so there is no install to check"}
	}

	block := code[anchor:]

	verify := otelcolFirstIndex(block, "check_pinned_sha256", "sha256sum --check", "sha256sum -c")
	if verify < 0 {
		return []string{"the otelcol-contrib section runs no `check_pinned_sha256` (as gh, cosign and shellcheck use) nor `sha256sum --check`, so the archive it extracts is the one whose digest nobody checked"}
	}

	if extract := otelcolFirstIndex(block, "tar -C", "tar -x", "-xzf"); extract >= 0 && verify > extract {
		return []string{"the otelcol-contrib section's checksum check runs after `tar` extracts the archive, so an unverified archive is unpacked on the VM"}
	}

	return nil
}

// TestOtelcolChecksumProblemsBites pins that the checksum check the install step is held to is the
// otelcol-contrib section's: the same step installs cosign and gh, whose own `check_pinned_sha256` and `tar`
// run before the Collector's archive is named, so a check that read the whole step would pass an archive nobody
// verified. Every row but the passing one breaks the code in one way, and the finding has to name it.
func TestOtelcolChecksumProblemsBites(t *testing.T) {
	t.Parallel()

	// earlierInstalls is the step's text before the Collector's archive: the gh and cosign installs, each checked
	// and extracted with the same helper and the same `tar` the Collector's own install uses.
	const earlierInstalls = "check_pinned_sha256 \"${tmp}/cosign.tgz\" cosignSha256 a b\n" +
		"tar -C \"${tmp}/c\" -xzf \"${tmp}/cosign.tgz\"\n" +
		"check_pinned_sha256 \"${tmp}/gh.tgz\" ghSha256 a b\n" +
		"tar -C \"${tmp}/g\" -xzf \"${tmp}/gh.tgz\"\n"

	// collector installs the Collector's archive, named as dev/lima.yaml names it, with check after name when it
	// is true and not otherwise.
	collector := func(checkBeforeExtract bool) string {
		install := "name=\"otelcol-contrib_1.2.3_linux_amd64\"\n"
		check := "check_pinned_sha256 \"${tmp}/${name}.tar.gz\" otelcolContribSha256 a b\n"
		extract := "tar -C \"${tmp}/x\" -xzf \"${tmp}/${name}.tar.gz\"\n"

		if checkBeforeExtract {
			return install + check + extract
		}

		return install + extract + check
	}

	cases := []struct {
		name string
		code string
		want string // the part of the finding the code has to produce, and "" when the code has to pass
	}{
		{
			name: "the earlier installs' checksum checks do not cover the Collector's archive",
			code: earlierInstalls + "name=\"otelcol-contrib_1.2.3_linux_amd64\"\n" +
				"tar -C \"${tmp}/x\" -xzf \"${tmp}/${name}.tar.gz\"\n",
			want: "runs no `check_pinned_sha256`",
		},
		{
			name: "the Collector's own archive is checked before it is extracted",
			code: earlierInstalls + collector(true),
		},
		{
			name: "the check runs after the archive is extracted",
			code: earlierInstalls + collector(false),
			want: "after `tar`",
		},
		{
			name: "the step names no otelcol-contrib archive",
			code: earlierInstalls,
			want: "names no otelcol-contrib archive",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := otelcolChecksumProblems(tc.code)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("otelcolChecksumProblems reports %v for code whose Collector archive is checked before it is extracted, so the check refuses a correct install (PRD #646 decision 10, ADR 0017)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("otelcolChecksumProblems holds no finding with %q for %s, so the check that rule exists for does not bite (PRD #646 decision 10, ADR 0017): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// otelcolFirstIndex returns the position of the first of the fragments the code holds, or -1 when it holds none.
func otelcolFirstIndex(code string, fragments ...string) int {
	first := -1

	for _, fragment := range fragments {
		if at := strings.Index(code, fragment); at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}

	return first
}

// otelcolSignatureProblems returns what the install step's code is missing from the signature check the release's
// own documentation asks for, one message per missing part, and nothing when the step verifies the release's
// signature before it extracts. The check is cosign's `verify-blob` on the release's `.sigstore.json` bundle, with
// the OIDC issuer GitHub Actions issues a workflow's certificate from and an identity naming the workflow that
// published the release - the same style the cosign install above uses.
func otelcolSignatureProblems(code string) []string {
	const (
		issuer   = "https://token.actions.githubusercontent.com"
		identity = "https://github.com/open-telemetry/opentelemetry-collector-releases/.github/workflows/"
	)

	var problems []string

	// The step is the whole provisioning script, whose earlier cosign and gh installs run `verify-blob` and `tar` of
	// their own: the check is the otelcol-contrib section's, from the archive's name on.
	anchor := strings.Index(code, "otelcol-contrib_")
	if anchor < 0 {
		return []string{"the step names no otelcol-contrib archive, so there is no install to verify"}
	}

	block := code[anchor:]

	verify := strings.Index(block, "verify-blob")
	if verify < 0 {
		problems = append(problems, "the step runs no cosign `verify-blob` on the release, so nothing checks who signed the archive it installs")
	}

	if !strings.Contains(block, "--bundle") || !strings.Contains(block, ".sigstore.json") {
		problems = append(problems, "the step verifies no `--bundle` naming the release's `<asset>.sigstore.json`, the signed certificate and Rekor inclusion proof the release publishes with the archive")
	}

	if !strings.Contains(block, "--certificate-oidc-issuer") || !strings.Contains(block, issuer) {
		problems = append(problems, fmt.Sprintf("the step names no `--certificate-oidc-issuer %s`, the issuer of the workflow certificate the release was signed with, so any certificate verifies", issuer))
	}

	if !strings.Contains(block, "--certificate-identity") || !strings.Contains(block, identity) {
		problems = append(problems, fmt.Sprintf("the step names no `--certificate-identity` (or -regexp) holding %s, so a signature from any workflow of any repository verifies", identity))
	}

	checksum := otelcolFirstIndex(block, "check_pinned_sha256", "sha256sum --check", "sha256sum -c")
	extract := otelcolFirstIndex(block, "tar -C", "tar -x", "-xzf")

	if verify >= 0 && checksum >= 0 && verify < checksum {
		problems = append(problems, "the step's `verify-blob` runs before the SHA-256 check, so the archive is verified by a cosign of unknown integrity")
	}

	if verify >= 0 && extract >= 0 && verify > extract {
		problems = append(problems, "the step's `verify-blob` runs after the archive is extracted, so an unverified archive is unpacked on the VM")
	}

	return problems
}

// limaHereDocumentBodyThatIs returns the body of the one heredoc of dev/lima.yaml's provisioning that is want
// byte for byte, and whether the template holds such a body.
func limaHereDocumentBodyThatIs(t *testing.T, template, want string) bool {
	t.Helper()

	for _, body := range limaHereDocumentBodies(t, template) {
		if body == want {
			return true
		}
	}

	return false
}

// TestLimaTemplateInstallsTheCollector pins the installation of PRD #646 milestone 1 (decisions 2, 4, 5 and 10):
// dev/lima.yaml embeds dev/otelcol.yaml and dev/telemetry-switch.sh verbatim, so the VM's copies cannot drift
// from the repository's, installs each root-owned with the mode it needs, writes the system unit that runs the
// installed Collector against the installed configuration, never writes the key file, and ignores guest port
// 4318 so no process on the Mac can spend the maintainer's key.
func TestLimaTemplateInstallsTheCollector(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)

	// The copy has to match byte for byte, so the byte-for-byte compare covers every section of the file, the
	// hostmetrics receiver of M3 and the mount point label included (PRD #646 milestones 1 and 3).
	t.Run("the configuration", func(t *testing.T) {
		t.Parallel()

		want := readRepoFile(t, otelcolConfigRepoPath)

		if !limaHereDocumentBodyThatIs(t, template, want) {
			t.Errorf("%s embeds no heredoc that is %s byte for byte: the VM installs the template's copy, which no agent can write, and this repository's tests check the file - so change both together (PRD #646 milestones 1 and 4, as the tester's wrapper and the notifier are installed)",
				limaTemplateRepoPath, otelcolConfigRepoPath)
		}

		assertLimaInstalls(t, template, otelcolInstalledConfig, "0644")
	})

	t.Run("the switch", func(t *testing.T) {
		t.Parallel()

		want := readRepoFile(t, otelcolSwitchRepoPath)

		if !limaHereDocumentBodyThatIs(t, template, want) {
			t.Errorf("%s embeds no heredoc that is %s byte for byte: provisioning and make deck-restart run the installed copy, which no agent can write, and these tests run the file - so change both together (PRD #646 decision 4)",
				limaTemplateRepoPath, otelcolSwitchRepoPath)
		}

		assertLimaInstalls(t, template, otelcolInstalledSwitch, "0755")
	})

	t.Run("the system unit", func(t *testing.T) {
		t.Parallel()

		lines := limaProvisionCodeLines(t, template)

		for _, want := range []struct {
			fragment string
			why      string
		}{
			{"User=" + otelcolSystemUser, "the service's user, the account the key file's group belongs to"},
			{"EnvironmentFile=" + otelcolKeyFilePath, "the key file the Collector reads HONEYCOMB_API_KEY from, so the key is in one process's environment and in no agent's"},
			{"ConditionPathExists=" + otelcolKeyFilePath, "the condition that keeps the Collector from starting while the key file is absent (M1.1)"},
			{"NoNewPrivileges=yes", "the unit's no-new-privileges, so the process that holds the key cannot gain more"},
			{"SystemCallFilter=@system-service", "the system-call filter, which leaves the Collector the calls a service needs and nothing else"},
			{"SystemCallErrorNumber=EPERM", "the error the filter answers a forbidden call with: without it the kernel sends SIGSYS and the Collector dies, while EPERM fails the one call and leaves the process up"},
			{"SystemCallArchitectures=native", "the architecture restriction, which refuses a call through a 32-bit compatibility table"},
			{"ProtectProc=invisible", "the process-filesystem hiding, so the process holding the key reads no other process's files"},
			{"ProcSubset=pid", "the subset of /proc the unit sees, which drops the files that describe the kernel and the machine"},
			{"UMask=0077", "the umask, so a file the Collector writes is nobody else's to read"},
			{"MemoryMax=", "a memory cap, so a burst of agents cannot take the VM's memory with the Collector's queue"},
			{"Environment=GOMEMLIMIT=", "the Go runtime's own memory limit, which keeps the Collector's heap inside the unit's cap instead of only being killed at it"},
		} {
			if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, want.fragment) }) {
				t.Errorf("%s's provisioning holds no line with %q: %s (PRD #646 decisions 2, 4 and 5)",
					limaTemplateRepoPath, want.fragment, want.why)
			}
		}

		execStart := ""

		for _, line := range lines {
			if strings.HasPrefix(line, "ExecStart=") && strings.Contains(line, "otelcol-contrib") {
				execStart = line

				break
			}
		}

		switch {
		case execStart == "":
			t.Errorf("%s's provisioning writes no ExecStart running otelcol-contrib, so %s starts nothing (PRD #646 decisions 2 and 10)",
				limaTemplateRepoPath, otelcolServiceUnit)
		case !strings.Contains(execStart, "--config") || !strings.Contains(execStart, otelcolInstalledConfig):
			t.Errorf("%s's %s runs %q, whose arguments do not name the installed configuration %s with --config: the installed copy is what the unit reads, never the workspace's (PRD #646 decision 2)",
				limaTemplateRepoPath, otelcolServiceUnit, execStart, otelcolInstalledConfig)
		}
	})

	t.Run("the key file stays absent", func(t *testing.T) {
		t.Parallel()

		for _, line := range limaProvisionCodeLines(t, template) {
			if otelcolWritesKeyFile(line) {
				t.Errorf("%s's provisioning writes %s: %q. Provisioning leaves the key file absent, so the Collector does not start and the drop-in is absent (M1.1); the maintainer puts the key there with make vm-telemetry-key, which is the only writer (PRD #646 decisions 4 and 5)",
					limaTemplateRepoPath, otelcolKeyFilePath, line)
			}
		}
	})

	t.Run("port 4318 is not forwarded", func(t *testing.T) {
		t.Parallel()

		forwards := limaPortForwards(t, template)

		if len(forwards) == 0 {
			t.Fatalf("%s declares no portForwards rule: Lima forwards 127.0.0.1:4318 to the Mac by default, so any process on the Mac could push data through the Collector with the maintainer's key (PRD #646 decision 9, M1.3a)",
				limaTemplateRepoPath)
		}

		first := forwards[0]

		if first.guestPort != "4318" {
			t.Errorf("%s's first portForwards rule forwards guest port %q, want 4318: Lima applies the first rule that matches, so the rule that ignores the Collector's port has to come first (PRD #646 decision 9, M1.3a)",
				limaTemplateRepoPath, first.guestPort)
		}

		if !first.ignore {
			t.Errorf("%s's first portForwards rule for guest port %q has no `ignore: true`: without it Lima forwards the Collector's port to the Mac, and a process there spends the maintainer's key on the free plan (PRD #646 decision 9, M1.3a)",
				limaTemplateRepoPath, first.guestPort)
		}
	})
}

// limaPortForward is one entry of dev/lima.yaml's top-level portForwards: list.
type limaPortForward struct {
	guestPort string
	ignore    bool
	lines     []string
}

// limaPortForwards returns the entries of the template's top-level portForwards: list, in the order Lima reads
// them, which is the order it matches a connection in.
func limaPortForwards(t *testing.T, template string) []limaPortForward {
	t.Helper()

	lines := strings.Split(template, "\n")

	start := slices.Index(lines, "portForwards:")

	if start < 0 {
		return nil
	}

	var forwards []limaPortForward

	current := -1

	for _, line := range lines[start+1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}

		if !strings.HasPrefix(line, " ") {
			break
		}

		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			forwards = append(forwards, limaPortForward{})
			current = len(forwards) - 1

			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
		}

		if current < 0 {
			continue
		}

		forwards[current].lines = append(forwards[current].lines, trimmed)

		if value, ok := strings.CutPrefix(trimmed, "guestPort:"); ok {
			forwards[current].guestPort = strings.Trim(strings.TrimSpace(value), `"'`)
		}

		if value, ok := strings.CutPrefix(trimmed, "ignore:"); ok {
			forwards[current].ignore = strings.TrimSpace(value) == "true"
		}
	}

	return forwards
}

// otelcolWritesKeyFile reports whether one line of dev/lima.yaml's provisioning writes the Collector's key file:
// a redirect, install, tee, cp, mv, touch or mkdir naming it. The unit's EnvironmentFile= and
// ConditionPathExists= read it and are no writes.
func otelcolWritesKeyFile(line string) bool {
	if !strings.Contains(line, otelcolKeyFilePath) {
		return false
	}

	if strings.HasPrefix(line, "EnvironmentFile=") || strings.HasPrefix(line, "ConditionPathExists=") {
		return false
	}

	for _, verb := range []string{">", "install ", "tee ", "cp ", "mv ", "touch ", "mkdir ", "cat ", "printf "} {
		if strings.Contains(line, verb) {
			return true
		}
	}

	return false
}

// TestDevEnvironmentShowsTheFilesystemQuery pins PRD #646 M3.2 in the runbook: the Observability section of
// docs/dev-environment.md holds the query that shows the free space of the root file system over time and the Go
// build cache's share of the disk, so the maintainer can tell from Honeycomb whether the disk is what blocks a run.
// The section has to name the metric the filesystem scraper sends, the mount point of the root file system and the
// cache, whichever way the query spells them.
func TestDevEnvironmentShowsTheFilesystemQuery(t *testing.T) {
	t.Parallel()

	section := otelcolMarkdownSection(t, readRepoFile(t, devEnvironmentDocPath), "## Observability")

	for _, want := range []struct {
		name      string
		fragments []string
		why       string
	}{
		{
			name:      "the filesystem metric",
			fragments: []string{"system.filesystem.usage"},
			why:       "the hostmetrics filesystem scraper sends it, and no other point holds the free space of a file system (PRD #646 M3.1)",
		},
		{
			name:      "the root file system",
			fragments: []string{"mountpoint", "/"},
			why:       "the query has to name the mount point of the root file system, whose free space M3.2 asks for, on one line with the attribute it filters (PRD #646 M3.2)",
		},
		{
			name:      "the free space",
			fragments: []string{"state", "free"},
			why:       "system.filesystem.usage counts the bytes a file system holds by state, and the free space is its state=free point (PRD #646 M3.2)",
		},
		{
			name:      "the Go build cache",
			fragments: []string{"Go build cache"},
			why:       "the cache is what fills the VM's disk between two agent runs, and M3.2 asks for its share of the free space over time (PRD #646 M3.2)",
		},
	} {
		t.Run(want.name, func(t *testing.T) {
			t.Parallel()

			if !otelcolLineHolds(section, want.fragments...) {
				t.Errorf("the Observability section of %s holds no line with %s: %s (PRD #646 M3.2)",
					devEnvironmentDocPath, strings.Join(want.fragments, " and "), want.why)
			}
		})
	}
}

// otelcolMarkdownSection returns one level-two section of a Markdown document - its heading's line to the next
// level-two heading - and fails the test when the document has no such heading.
func otelcolMarkdownSection(t *testing.T, document, heading string) string {
	t.Helper()

	lines := strings.Split(document, "\n")

	start := slices.Index(lines, heading)
	if start < 0 {
		t.Fatalf("the document holds no %q heading, so this test cannot pin what the section says (PRD #646 M3.2)", heading)
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i

			break
		}
	}

	return strings.Join(lines[start:end], "\n")
}

// otelcolLineHolds reports whether one line of text holds every fragment.
func otelcolLineHolds(text string, fragments ...string) bool {
	return slices.ContainsFunc(strings.Split(text, "\n"), func(line string) bool {
		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				return false
			}
		}

		return true
	})
}

// TestClaudeMdRuleThreeNamesTheCollectorsKeyFile pins CLAUDE.md's rule 3 next to the deny rules (PRD #646
// decision 5): the file that holds the ingest key belongs in the rule that forbids reading a credential's
// files, beside the deck's daemon.env, or the rule an agent reads names only the older one.
func TestClaudeMdRuleThreeNamesTheCollectorsKeyFile(t *testing.T) {
	t.Parallel()

	lines := strings.Split(readRepoFile(t, "CLAUDE.md"), "\n")

	start := -1

	for i, line := range lines {
		if strings.HasPrefix(line, "3. **Never handle credentials yourself.**") {
			start = i

			break
		}
	}

	if start < 0 {
		t.Fatalf("CLAUDE.md has no rule 3 (%q), so this test cannot tell what the rule tells the agents about the Collector's key file (PRD #646 decision 5)", "3. **Never handle credentials yourself.**")
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "4. **") {
			end = i

			break
		}
	}

	rule := strings.Join(lines[start:end], "\n")

	if !strings.Contains(rule, "daemon.env") {
		t.Errorf("CLAUDE.md's rule 3 no longer names ~/.config/dot-agent-deck/daemon.env, so this test pins nothing about the file beside it (PRD #646 decision 5):%s", rule)
	}

	if !strings.Contains(rule, otelcolKeyFilePath) {
		t.Errorf("CLAUDE.md's rule 3 does not name %s beside daemon.env: the file holds the Honeycomb ingest key, the rule is what an agent reads before it reaches for a credential's file, and the deny rules are only the second layer (PRD #646 decision 5, M1.5):%s",
			otelcolKeyFilePath, rule)
	}
}
