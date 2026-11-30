// Pins the local OpenTelemetry Collector of PRD #646 milestone 1 in dev/lima.yaml (issue #646): the
// otelcol-contrib release pinned by version and by a SHA-256 per architecture, each with its Renovate
// comment, the checksum checked before the archive is extracted (decision 10), the dedicated system user the
// service runs as (decision 2), the configuration dev/otelcol.yaml installed byte for byte, the on/off switch
// dev/telemetry-switch.sh installed byte for byte, the system unit that runs the installed Collector, the key
// file provisioning never writes (decisions 4 and 5), and the port forward that keeps a process on the Mac
// from writing into the Honeycomb environment through the VM's key (decision 9).
//
// It also pins milestone 3's two changes (M3.1, ADR 0053): the unit's /proc sandbox has to let the hostmetrics
// receiver's scrapers read the machine-wide /proc files, which `ProcSubset=pid` and `ProtectProc=invisible`
// hide, and provisioning writes the workspace mount's path into a root-owned drop-in of the unit on every boot.
//
// The tests read dev/lima.yaml, dev/otelcol.yaml and the runbook's Observability section only: no Collector is
// installed, no Honeycomb account is reached and no key is read (CLAUDE.md rules 2 and 3).
package devenv_test

import (
	"fmt"
	"os"
	"path/filepath"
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
	otelcolInstalledBin    = "/usr/local/bin/otelcol-contrib"
	otelcolKeyFilePath     = "/etc/shift2eu/otelcol.env"
	otelcolServiceUnit     = "otelcol.service"
	otelcolSystemUser      = "otelcol"
	otelcolRenovateDepName = "open-telemetry/opentelemetry-collector-releases"

	// otelcolWorkspaceDropinPath is the drop-in that carries the workspace mount's path into the unit: the one
	// virtiofs mount of make vm-up, which dev/otelcol.yaml names only as ${env:SHIFT2EU_WORKSPACE_MOUNT} because
	// the path holds the maintainer's user name (PRD #646 M3.1, ADR 0053).
	otelcolWorkspaceDropinPath = "/etc/systemd/system/otelcol.service.d/workspace-mount.conf"

	// otelcolUnitMountInfoVariable and otelcolUnitMountInfoPath are where the otelcol.service unit points the
	// filesystem scraper's mount table: gopsutil honors HOST_PROC_MOUNTINFO, and the unit's own mount table holds
	// the root file system and the workspace mount although ProtectProc=invisible hides /proc/1's entry (PRD #646
	// M3.1, ADR 0053).
	otelcolUnitMountInfoVariable = "HOST_PROC_MOUNTINFO"
	otelcolUnitMountInfoPath     = "/proc/self/mountinfo"
)

// otelcolFindmntVirtiofs is how provisioning reads the VM's one virtiofs mount's target, which is the mount
// point the filesystem scraper labels "workspace" (PRD #646 M3.1).
var otelcolFindmntVirtiofs = regexp.MustCompile(`findmnt[ \t]+-rn[ \t]+-t[ \t]+virtiofs[ \t]+-o[ \t]+TARGET`)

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

	if problems := otelcolSignatureProblems(code, version.name); len(problems) > 0 {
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
// published the release at the pinned version's tag - the same style the cosign install above uses.
func otelcolSignatureProblems(code, versionParam string) []string {
	const issuer = "https://token.actions.githubusercontent.com"

	// The identity is the whole one, never a prefix or a pattern: the release workflow's own file at the pinned
	// version's tag, which the shell expands from the version param, so a Renovate bump keeps it exact.
	identity := "https://github.com/open-telemetry/opentelemetry-collector-releases/.github/workflows/base-release.yaml@refs/tags/${PARAM_" + versionParam + "}"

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

	switch {
	case otelcolFirstIndex(block, "--certificate-identity-regexp", "--certificate-identity_regexp") >= 0:
		problems = append(problems, "the step pins the certificate's identity with `--certificate-identity-regexp`, whose pattern also matches another workflow's or another ref's certificate: M1 names the one identity the release was signed with, `--certificate-identity`")
	case !strings.Contains(block, "--certificate-identity ") && !strings.Contains(block, "--certificate-identity="):
		problems = append(problems, "the step names no `--certificate-identity`, so a signature from any workflow of any repository verifies")
	}

	// Every `--certificate-identity` word on the block's code is the identity cosign checks, and cosign checks the last:
	// a second spelling, an identity a comment names or an identity an echo prints decides nothing or decides wrongly, so
	// the step has to name the one identity alone.
	identities := otelcolCertificateIdentities(block)

	switch {
	case len(identities) == 1 && identities[0] == identity:
	case len(identities) == 1:
		problems = append(problems, fmt.Sprintf("the step's `--certificate-identity` is not %q, the release workflow's file at the pinned version's tag: an identity of another workflow, another ref or another repository verifies an archive that release never built (PRD #646 decision 10, ADR 0017)", identity))
	default:
		problems = append(problems, fmt.Sprintf("the step names `--certificate-identity` %d time(s) (%s), not exactly one, and cosign checks the last: the step has to name %q alone, the release workflow's file at the pinned version's tag, or an archive that release never built verifies (PRD #646 decision 10, ADR 0017)",
			len(identities), strings.Join(identities, ", "), identity))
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

// otelcolCertificateIdentities returns the argument of every `--certificate-identity` word the code holds, with the
// quotes a shell allows around it removed, in the order the code spells them. A backslash-newline continuation is
// joined and a comment is dropped first, so a flag of a comment or of an echo verifies nothing. Both spellings count,
// `--certificate-identity=<identity>` and `--certificate-identity <identity>`, and the longer
// `--certificate-identity-regexp` names no identity at all.
func otelcolCertificateIdentities(block string) []string {
	const flag = "--certificate-identity"

	var identities []string

	for _, line := range strings.Split(strings.ReplaceAll(withoutComments(block), "\\\n", ""), "\n") {
		words := telemetryShellWords(line)

		for at, word := range words {
			switch {
			case strings.HasPrefix(word, flag+"="):
				identities = append(identities, strings.Trim(word[len(flag)+1:], `"'`))
			case word == flag && at+1 < len(words):
				identities = append(identities, strings.Trim(words[at+1], `"'`))
			}
		}
	}

	return identities
}

// TestOtelcolSignatureProblemsBites pins that the identity check names the one workflow and the one ref the release
// was signed with: a check that took any identity under the release's `.github/workflows/` folder, or a regular
// expression in place of the identity, accepts a signature from another workflow, another ref or another repository,
// and the archive the digest pins is then the only thing left (PRD #646 decision 10, ADR 0017).
func TestOtelcolSignatureProblemsBites(t *testing.T) {
	t.Parallel()

	// collector lays out the Collector's section of the install step as dev/lima.yaml writes it: the asset name, the
	// digest check, then cosign's `verify-blob` on the release's bundle with flag and identity, then the extraction.
	collector := func(flag, identity string) string {
		argument := flag + " \"" + identity + "\""
		if strings.HasSuffix(flag, "=") {
			argument = flag + identity
		}

		return "name=\"otelcol-contrib_1.2.3_linux_amd64\"\n" +
			"check_pinned_sha256 \"${tmp}/${name}.tar.gz\" otelcolContribSha256 a b\n" +
			"if ! cosign verify-blob \\\n" +
			"  --bundle \"${tmp}/${name}.tar.gz.sigstore.json\" \\\n" +
			"  --certificate-oidc-issuer https://token.actions.githubusercontent.com \\\n" +
			"  " + argument + " \\\n" +
			"  \"${tmp}/${name}.tar.gz\"; then\n" +
			"  exit 1\n" +
			"fi\n" +
			"tar -C \"${tmp}/x\" -xzf \"${tmp}/${name}.tar.gz\"\n"
	}

	const (
		workflow = "https://github.com/open-telemetry/opentelemetry-collector-releases/.github/workflows/"
		identity = workflow + "base-release.yaml@refs/tags/${PARAM_otelcolContribVersion}"
	)

	cases := []struct {
		name     string
		flag     string
		identity string
		before   string // a line prepended to the install step's code, beside the identity the flag names
		comment  string // a line appended to the install step's code, beside the identity the flag names
		want     string // the part of the finding the code has to produce, and "" when it has to pass
	}{
		{
			name:     "the release workflow's identity at the pinned version's tag",
			flag:     "--certificate-identity",
			identity: identity,
		},
		{
			name:     "another workflow file of the release's repository",
			flag:     "--certificate-identity",
			identity: workflow + "release-contrib.yaml@refs/tags/${PARAM_otelcolContribVersion}",
			want:     "base-release.yaml",
		},
		{
			name:     "a regular expression in place of the identity",
			flag:     "--certificate-identity-regexp",
			identity: workflow + "base-release.yaml@refs/tags/.*",
			want:     "--certificate-identity-regexp",
		},
		{
			name:     "a wildcard where the tag's ref belongs",
			flag:     "--certificate-identity",
			identity: workflow + "base-release.yaml@refs/tags/*",
			want:     "@refs/tags/${PARAM_otelcolContribVersion}",
		},
		{
			name:     "a branch's ref instead of the tag's",
			flag:     "--certificate-identity",
			identity: workflow + "base-release.yaml@refs/heads/main",
			want:     "@refs/tags/${PARAM_otelcolContribVersion}",
		},
		{
			name:     "no ref suffix at all",
			flag:     "--certificate-identity",
			identity: workflow + "base-release.yaml",
			want:     "@refs/tags/${PARAM_otelcolContribVersion}",
		},
		{
			name:     "the release's identity in a comment beside another identity",
			flag:     "--certificate-identity",
			identity: workflow + "release-contrib.yaml@refs/tags/${PARAM_otelcolContribVersion}",
			comment:  "# the release was signed by " + identity,
			want:     "base-release.yaml",
		},
		{
			name:     "the release's identity echoed beside another identity",
			flag:     "--certificate-identity",
			identity: workflow + "release-contrib.yaml@refs/tags/${PARAM_otelcolContribVersion}",
			comment:  "echo \"" + identity + "\"",
			want:     "base-release.yaml",
		},
		{
			name:     "a suffix after the pinned tag's ref",
			flag:     "--certificate-identity",
			identity: identity + "-rc",
			want:     "@refs/tags/${PARAM_otelcolContribVersion}",
		},
		{
			name:     "a suffix on the version param's closing brace",
			flag:     "--certificate-identity",
			identity: identity + "x",
			want:     "@refs/tags/${PARAM_otelcolContribVersion}",
		},
		// The rows below pin that every `--certificate-identity` word is read and comments are dropped (issue #755
		// point 3, the reviewer's round 2): cosign checks the last spelling, so a second one, or a good one in a
		// comment beside the real bad one, has to fail as a bad identity alone does.
		{
			name:     "two = spellings, the last one another workflow's",
			flag:     "--certificate-identity=",
			identity: identity,
			comment:  "--certificate-identity=" + workflow + "release-contrib.yaml@refs/tags/${PARAM_otelcolContribVersion}",
			want:     "release-contrib.yaml",
		},
		{
			name:     "a comment naming the release's identity before the real one names another",
			flag:     "--certificate-identity",
			identity: workflow + "release-contrib.yaml@refs/tags/${PARAM_otelcolContribVersion}",
			before:   "# --certificate-identity=" + identity,
			want:     "base-release.yaml",
		},
		{
			name:     "a comment naming the release's identity after the real one names another",
			flag:     "--certificate-identity",
			identity: workflow + "release-contrib.yaml@refs/tags/${PARAM_otelcolContribVersion}",
			comment:  "# --certificate-identity=" + identity,
			want:     "base-release.yaml",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			code := collector(tc.flag, tc.identity)
			if tc.before != "" {
				// The line goes inside the install step's code, after the asset's name that anchors it.
				at := strings.Index(code, "\n") + 1
				code = code[:at] + tc.before + "\n" + code[at:]
			}

			if tc.comment != "" {
				code += tc.comment + "\n"
			}

			problems := otelcolSignatureProblems(code, "otelcolContribVersion")

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("otelcolSignatureProblems reports %v for the release's own identity at the pinned tag, so the check refuses a correct signature (PRD #646 decision 10, ADR 0017)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("otelcolSignatureProblems holds no finding with %q for %s, so a signature of a widened identity verifies (PRD #646 decision 10, ADR 0017): %v",
					tc.want, tc.name, problems)
			}
		})
	}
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

		assertLimaStagesTheLiveConfig(t, template)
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
			{"ProtectSystem=strict", "the read-only system tree, so the process that holds the key writes nothing outside its own temporary files"},
			{"ProtectHome=yes", "the hiding of the home directories, whose files are the VM user's and every agent's"},
			{"RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX", "the address families the Collector needs: the OTLP receiver on a loopback port, the OTLP exporter over TCP and the local unix sockets"},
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

		// The sandbox the unit may keep and the two settings it has to lose for M3.1: the hostmetrics scrapers
		// read the machine's /proc files, which the pid subset and the process-filesystem hiding do not show.
		unit, ok := otelcolUnitBody(t, template)
		if !ok {
			t.Fatalf("%s's provisioning writes no heredoc that is the otelcol.service unit (a [Unit] holding ExecStart=/usr/local/bin/otelcol-contrib --config): without the unit there is no sandbox to hold to the scrapers (PRD #646 M3.1)",
				limaTemplateRepoPath)
		}

		for _, problem := range otelcolUnitSandboxProblems(unit) {
			t.Errorf("%s's %s: %s", limaTemplateRepoPath, otelcolServiceUnit, problem)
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

	// The machine-metrics switch of PR #768 (PRD #646 M3): the script and the template it renders the live
	// configuration from are root-owned copies of the repository's files, as the telemetry switch and the
	// configuration are, and the setting file is the maintainer's alone - provisioning never writes it, so a reboot
	// or a re-provision honours it - and never enables go-build-cache-size.timer for a VM whose setting is off.
	t.Run("the machine-metrics switch", func(t *testing.T) {
		t.Parallel()

		code := strings.Join(limaProvisionCodeLines(t, template), "\n")

		for _, installed := range []struct{ path, mode, why string }{
			{
				path: machineMetricsInstalled,
				mode: "0755",
				why:  "the switch the VM runs: installed from the workspace, an agent could change what the maintainer's command does",
			},
			{
				path: machineMetricsInstalledTemplate,
				mode: "0644",
				why:  "the template the live configuration is rendered from: the live configuration is rewritten by the switch, so the file with hostmetrics in it has to be a root-owned copy of dev/otelcol.yaml",
			},
		} {
			if !otelcolInstalls(code, installed.path, installed.mode) {
				t.Errorf("%s's provisioning installs no %s root-owned with mode %s (`install -o root -g root -m %s ... %s`): %s (PR #768, PRD #646 M3)",
					limaTemplateRepoPath, installed.path, installed.mode, installed.mode, installed.path, installed.why)
			}
		}

		body, readErr := os.ReadFile(filepath.Join(moduleRoot, machineMetricsScriptPath))
		switch {
		case readErr != nil:
			t.Errorf("%s does not exist yet: dev/lima.yaml installs a root-owned copy of it as %s (PR #768, PRD #646 M3): %v",
				machineMetricsScriptPath, machineMetricsInstalled, readErr)
		case !limaHereDocumentBodyThatIs(t, template, string(body)):
			t.Errorf("%s embeds no heredoc that is %s byte for byte: the VM runs the root-owned copy, which no agent can write, and these tests run the file - so change both together (PR #768, PRD #646 M3)",
				limaTemplateRepoPath, machineMetricsScriptPath)
		}

		for _, problem := range machineMetricsProvisioningProblems(t, template) {
			t.Errorf("%s's provisioning: %s", limaTemplateRepoPath, problem)
		}
	})
}

// otelcolStagedAssignment matches the assignment of the variable that holds mktemp's unique name: the name the
// install writes into and the move puts in place (PR #768, PRD #646 M3, fix round F3).
var otelcolStagedAssignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)="?\$\(mktemp`)

// assertLimaStagesTheLiveConfig pins how provisioning installs the live configuration (PR #768, PRD #646 M3, fix round
// F3): mktemp creates a file of a unique name beside it, the install writes into that file - as `"${staged}"`, the
// name mktemp returned - root-owned with mode 0644, and the move puts it in place. An install that names
// `<live>.${staged##*.}` instead derives a second name from the first one's suffix: it writes a file the boot never
// created, and the staged file the run cleans up is then not the file it wrote.
func assertLimaStagesTheLiveConfig(t *testing.T, template string) {
	t.Helper()

	lines := limaProvisionShellLines(t, template, provisionScript{})

	var (
		staged   string
		stagedAt = -1
	)

	for i, line := range lines {
		if !strings.Contains(line, "mktemp") || !strings.Contains(line, "XXXXXX") || !strings.Contains(line, otelcolInstalledConfig) {
			continue
		}

		match := otelcolStagedAssignment.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("%s stages the live configuration with %q, which this test cannot read a variable out of: the install and the move have to name the name mktemp returned (PR #768, PRD #646 M3, fix round F3)",
				limaTemplateRepoPath, line)
		}

		if stagedAt >= 0 {
			t.Fatalf("%s holds more than one line that stages the live configuration with mktemp (%q and %q), want exactly one: this test can no longer tell which one a boot installs (PR #768, PRD #646 M3, fix round F3)",
				limaTemplateRepoPath, lines[stagedAt], line)
		}

		staged, stagedAt = match[1], i
	}

	if stagedAt < 0 {
		t.Fatalf("%s stages the live configuration with no `mktemp %s.XXXXXX`: two overlapping writers - a boot, a make vm-machine-metrics, a make deck-restart - then write one shared file, and the slower one installs the other's unvalidated file (PR #768, PRD #646 M3, fix round F3)",
			limaTemplateRepoPath, otelcolInstalledConfig)
	}

	name := `"${` + staged + `}"`

	installAt := slices.IndexFunc(lines, func(line string) bool {
		return slices.Contains(strings.Fields(line), "install") && machineMetricsNamesStaged(line, staged)
	})
	if installAt < 0 {
		t.Fatalf("%s installs nothing into the file its mktemp created at line %d (%q): the staged file has to be the one written, or the cleanup of a failed or interrupted run removes a file the run never wrote (PR #768, PRD #646 M3, fix round F3)",
			limaTemplateRepoPath, stagedAt+1, lines[stagedAt])
	}

	install := lines[installAt]
	if !strings.Contains(install, name) {
		t.Errorf("%s installs the live configuration with %q, which does not write into %s itself: naming another file derived from mktemp's name (`<live>.${%s##*.}`) writes a path the boot never created, so the cleanup of a failed or interrupted run removes a staged file that is not the one it wrote (PR #768, PRD #646 M3, fix round F3)\nline %d: %s",
			limaTemplateRepoPath, install, name, staged, installAt+1, install)
	}

	fields := strings.Fields(install)

	for _, flag := range []struct{ flag, value, why string }{
		{flag: "-o", value: "root", why: "root's, so no agent or VM user replaces the live configuration the Collector runs"},
		{flag: "-g", value: "root", why: "root's group, so the Collector's own account reads it and nobody else writes it"},
		{flag: "-m", value: "0644", why: "world-readable, so the Collector reads it and no agent writes it"},
	} {
		if !otelcolFlagValue(fields, flag.flag, flag.value) {
			t.Errorf("%s installs the live configuration with %q, which does not carry `%s %s`: the installed file has to be %s (PR #768, PRD #646 M3, fix round F3)",
				limaTemplateRepoPath, install, flag.flag, flag.value, flag.why)
		}
	}

	moveAt := slices.IndexFunc(lines, func(line string) bool {
		return strings.Contains(line, "mv ") && machineMetricsNamesStaged(line, staged) && strings.Contains(line, otelcolInstalledConfig)
	})
	if moveAt < 0 {
		t.Errorf("%s moves no file beside the live configuration into place with its mktemp'd name (%s): the staged file has to be moved into place, or the live configuration is never replaced (PR #768, PRD #646 M3, fix round F3)\nline %d: %s",
			limaTemplateRepoPath, name, installAt+1, install)

		return
	}

	if moveAt < installAt {
		t.Errorf("%s moves the staged file into place at line %d, before it installs it at line %d: an empty file from mktemp then becomes the live configuration (PR #768, PRD #646 M3, fix round F3)\nline %d: %s\nline %d: %s",
			limaTemplateRepoPath, moveAt+1, installAt+1, moveAt+1, lines[moveAt], installAt+1, install)
	}
}

// machineMetricsNamesStaged reports whether a shell line names the variable that holds mktemp's unique name, as `$staged`
// or as `${staged}` and its variants.
func machineMetricsNamesStaged(line, staged string) bool {
	return strings.Contains(line, "$"+staged) || strings.Contains(line, "${"+staged)
}

// otelcolUnitBody returns the body of the heredoc that is the otelcol.service unit - the one naming the unit's
// sections and running the installed Collector - and whether dev/lima.yaml writes such a body.
func otelcolUnitBody(t *testing.T, template string) (string, bool) {
	t.Helper()

	for _, body := range limaHereDocumentBodies(t, template) {
		if strings.Contains(body, "[Unit]") && strings.Contains(body, "ExecStart=/usr/local/bin/otelcol-contrib --config "+otelcolInstalledConfig) {
			return body, true
		}
	}

	return "", false
}

// otelcolUnitSandboxProblems returns what the otelcol.service unit still hides from the hostmetrics receiver's
// scrapers (PRD #646 M3.1, ADR 0053), one message per setting, and nothing when the scrapers can read what they
// scrape:
//
//   - ProcSubset=pid shows the unit only its own processes in /proc and drops every system-wide file there:
//     /proc/stat (cpu and processes), /proc/meminfo, /proc/loadavg, /proc/vmstat and /proc/swaps (paging),
//     /proc/diskstats, /proc/net/dev and /proc/net/*. The cpu, memory, load, paging, disk, network and processes
//     scrapers read those files through gopsutil, so each of them fails while it is set. `all` or no setting at all
//     keeps them.
//   - ProtectProc has to be `invisible`, which hides every other process's /proc entries: nothing the scrapers read
//     is another process's, and `default`, `ptraceable` and `noaccess` leave those files readable, which is more
//     than a process that holds the ingest key needs. invisible hides /proc/1's entry, the file gopsutil lists the
//     machine's mounts from by default, so the unit overrides that path with HOST_PROC_MOUNTINFO, which gopsutil
//     honors: /proc/self/mountinfo is the unit's own mount table and holds the root file system and the workspace
//     mount all the same.
//
// The rest of the unit's sandbox stays as it is: the scrapers read files, not other processes' memory, so
// NoNewPrivileges, ProtectSystem, ProtectHome, the dedicated user, the system-call filter and the address families
// all hold.
func otelcolUnitSandboxProblems(unit string) []string {
	var (
		problems []string

		protectProc    string
		protectProcSet bool

		mountInfo    string
		mountInfoSet bool
	)

	for _, line := range strings.Split(unit, "\n") {
		setting, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}

		switch strings.TrimSpace(setting) {
		case "ProcSubset":
			if subset := strings.TrimSpace(value); subset != "all" {
				problems = append(problems, fmt.Sprintf("the unit sets ProcSubset=%s, which shows the Collector's own processes alone in /proc and hides the machine-wide files the hostmetrics scrapers read: /proc/stat (cpu and processes), /proc/meminfo, /proc/loadavg, /proc/vmstat and /proc/swaps (paging), /proc/diskstats, /proc/net/dev and /proc/net/*. The cpu, memory, load, paging, disk, network and processes scrapers fail while it is set, so M3.1's points never arrive (PRD #646 M3.1, ADR 0053)",
					subset))
			}
		case "ProtectProc":
			protectProc, protectProcSet = strings.TrimSpace(value), true
		case "Environment":
			for _, assignment := range strings.Fields(value) {
				name, target, ok := strings.Cut(assignment, "=")
				if !ok || name != otelcolUnitMountInfoVariable {
					continue
				}

				mountInfo, mountInfoSet = target, true
			}
		}
	}

	switch {
	case !protectProcSet:
		problems = append(problems, "the unit sets no ProtectProc=invisible: the Collector runs as its own unprivileged account and reads the machine's files, not other processes' memory, so `invisible` is the hiding it needs and leaves the scrape reading nothing less (a process that holds the ingest key needs no view of another process's /proc entry; PRD #646 M3.1, ADR 0053)")
	case protectProc != "invisible":
		problems = append(problems,
			fmt.Sprintf("the unit sets ProtectProc=%s, want invisible, which hides every other process's /proc entries: `default`, `ptraceable` and `noaccess` leave them readable, more than the scrapers need from a process that holds the ingest key. The filesystem scraper's mount table reaches the unit as Environment=%s=%s, the unit's own mount table, which holds the root file system and the workspace mount all the same (PRD #646 M3.1, ADR 0053)",
				protectProc, otelcolUnitMountInfoVariable, otelcolUnitMountInfoPath))
	}

	switch {
	case !mountInfoSet:
		problems = append(problems, fmt.Sprintf("the unit sets no Environment=%s=%s: ProtectProc=invisible hides /proc/1's entry, the file gopsutil lists the machine's mounts from by default, so the filesystem scraper fails and the workspace's free space never arrives. %s is the variable gopsutil honors in its place, and the unit's own mount table holds the root file system and the workspace mount all the same (PRD #646 M3.1, ADR 0053)",
			otelcolUnitMountInfoVariable, otelcolUnitMountInfoPath, otelcolUnitMountInfoVariable))
	case mountInfo != otelcolUnitMountInfoPath:
		problems = append(problems, fmt.Sprintf("the unit sets %s=%s, want %s: the unit's own mount table is the one file a process that may not read another process's /proc entry can still read, and it holds the root file system and the workspace mount all the same (PRD #646 M3.1, ADR 0053)",
			otelcolUnitMountInfoVariable, mountInfo, otelcolUnitMountInfoPath))
	}

	return problems
}

// TestOtelcolUnitSandboxProblemsBites pins that the sandbox rule of M3.1 bites both ways: a unit that keeps the pid
// subset, weakens the process-filesystem hiding or reads its mount table from the wrong file is a finding, and a unit
// that shows the whole /proc, hides the other processes' entries and reads its own mount table is none.
func TestOtelcolUnitSandboxProblemsBites(t *testing.T) {
	t.Parallel()

	// unit is the sandbox of otelcol.service as M3.1 needs it: the settings that stay, no pid subset, other
	// processes' /proc entries hidden and the mount table read from the unit's own /proc/self.
	const unit = "[Service]\n" +
		"User=otelcol\n" +
		"NoNewPrivileges=yes\n" +
		"ProtectSystem=strict\n" +
		"ProtectHome=yes\n" +
		"SystemCallFilter=@system-service\n" +
		"RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX\n" +
		"UMask=0077\n" +
		"ProtectProc=invisible\n" +
		"Environment=" + otelcolUnitMountInfoVariable + "=" + otelcolUnitMountInfoPath + "\n"

	cases := []struct {
		name string
		unit string
		want string // the part of the finding the unit has to produce, and "" when it has to pass
	}{
		{
			name: "the sandbox the scrapers can read through",
			unit: unit,
		},
		{
			name: "the whole /proc without a pid subset",
			unit: unit + "ProcSubset=all\n",
		},
		{
			name: "the pid subset is still set",
			unit: unit + "ProcSubset=pid\n",
			want: "/proc/stat (cpu and processes)",
		},
		{
			name: "the process-filesystem hiding is the default",
			unit: unit + "ProtectProc=default\n",
			want: "ProtectProc=default",
		},
		{
			name: "the process-filesystem hiding is noaccess",
			unit: unit + "ProtectProc = noaccess\n",
			want: "ProtectProc=noaccess",
		},
		{
			name: "the process-filesystem hiding is ptraceable",
			unit: unit + "ProtectProc=ptraceable\n",
			want: "ProtectProc=ptraceable",
		},
		{
			name: "no setting of the process-filesystem hiding at all",
			unit: strings.Replace(unit, "ProtectProc=invisible\n", "", 1),
			want: "no ProtectProc=invisible",
		},
		{
			name: "no mount-table variable at all",
			unit: strings.Replace(unit, "Environment="+otelcolUnitMountInfoVariable+"="+otelcolUnitMountInfoPath+"\n", "", 1),
			want: otelcolUnitMountInfoVariable,
		},
		{
			// ProtectProc=invisible hides PID 1's entry, so the default path /proc/1/mountinfo fails.
			name: "the mount table read from PID 1's file",
			unit: unit + "Environment=" + otelcolUnitMountInfoVariable + "=/proc/1/mountinfo\n",
			want: otelcolUnitMountInfoVariable + "=/proc/1/mountinfo",
		},
		{
			name: "the mount table read from /proc/self/mounts",
			unit: unit + "Environment=" + otelcolUnitMountInfoVariable + "=/proc/self/mounts\n",
			want: otelcolUnitMountInfoVariable + "=/proc/self/mounts",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := otelcolUnitSandboxProblems(tc.unit)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("otelcolUnitSandboxProblems reports %v for a unit whose /proc sandbox leaves the scrapers' files readable, so the rule refuses what M3.1 needs (PRD #646 M3.1, ADR 0053)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("otelcolUnitSandboxProblems holds no finding with %q for %s, so the rule that M3.1 exists for does not bite (PRD #646 M3.1, ADR 0053): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// TestLimaTemplateWritesTheWorkspaceMountDropIn pins provisioning's workspace mount drop-in (PRD #646 M3.1,
// ADR 0053): on every boot it reads the VM's one virtiofs mount's target with findmnt, writes it into the
// root-owned 0644 drop-in otelcol.service.d/workspace-mount.conf only when it is a single line of a plain path,
// and removes the drop-in when there is none or more than one, so the filesystem scraper reads / alone. The block
// never names the Collector's key file: the drop-in holds a path, and the key file stays its own one switch.
func TestLimaTemplateWritesTheWorkspaceMountDropIn(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	code := strings.Join(limaProvisionCodeLines(t, template), "\n")

	for _, problem := range otelcolWorkspaceDropinProblems(code) {
		t.Errorf("%s's provisioning: %s", limaTemplateRepoPath, problem)
	}
}

// otelcolWorkspaceDropinProblems returns what the provisioning block that writes the workspace mount's drop-in is
// missing (PRD #646 M3.1, ADR 0053), one message per missing part, and nothing when the block writes and removes
// the drop-in as the milestone asks. The block is the provisioning from its findmnt read to the line that enables
// otelcol.service: the rest of the step installs the Collector and reads its key file, which is no part of it.
func otelcolWorkspaceDropinProblems(code string) []string {
	anchor := strings.Index(code, "findmnt")
	if anchor < 0 {
		return []string{"no provisioning line runs findmnt, so nothing reads the VM's virtiofs workspace mount and the hostmetrics filesystem scraper's mount point is never set (PRD #646 M3.1, ADR 0053)"}
	}

	block := code[anchor:]

	if end := strings.Index(block, "systemctl enable otelcol.service"); end >= 0 {
		block = block[:end]
	}

	lines := strings.Split(block, "\n")

	var problems []string

	if !otelcolFindmntVirtiofs.MatchString(block) {
		problems = append(problems, "the block does not read the VM's one virtiofs mount with `findmnt -rn -t virtiofs -o TARGET`, so the drop-in's value comes from something other than the workspace mount of make vm-up (a configuration file, a guessed path or another file system's mount)")
	}

	if !slices.ContainsFunc(lines, func(line string) bool {
		return strings.HasPrefix(line, "workspace_dropin=") && strings.Contains(line, otelcolWorkspaceDropinPath)
	}) {
		problems = append(problems, fmt.Sprintf("the block sets no workspace_dropin=%s, the drop-in of the unit that carries the mount point to the filesystem scraper", otelcolWorkspaceDropinPath))
	}

	if !slices.ContainsFunc(lines, func(line string) bool {
		return strings.Contains(line, "Environment=SHIFT2EU_WORKSPACE_MOUNT=") && strings.Contains(line, `"${workspace_mount}"`)
	}) {
		problems = append(problems, "the drop-in's `[Service]` sets no `Environment=SHIFT2EU_WORKSPACE_MOUNT=${workspace_mount}`, so dev/otelcol.yaml's ${env:SHIFT2EU_WORKSPACE_MOUNT} reference resolves to an empty mount point and the scraper reads / alone")
	}

	if !slices.ContainsFunc(lines, func(line string) bool {
		return strings.Contains(line, "install ") && strings.Contains(line, "workspace-mount.conf") &&
			strings.Contains(line, "-o root -g root") && strings.Contains(line, "-m 0644")
	}) {
		problems = append(problems, "no `install` writes the drop-in root-owned with mode 0644, so the VM user - and so every agent it runs - could change the mount point the Collector reads")
	}

	if !slices.ContainsFunc(lines, func(line string) bool {
		return strings.Contains(line, "grep -c ''") && strings.Contains(line, "= 1")
	}) {
		problems = append(problems, "the block does not count findmnt's output and require exactly one line, so several virtiofs mounts (or none) would still be written into the drop-in")
	}

	if !strings.Contains(block, "grep -Eqx") || !strings.Contains(block, "/[A-Za-z0-9._/-]+") {
		problems = append(problems, "the block does not hold the target to a plain path with `grep -Eqx '/[A-Za-z0-9._/-]+'`, so a path with a space, a quote or a newline would reach the unit's environment and could break it")
	}

	// A workspace mount under a home directory never reaches the unit: ProtectHome=yes hides /home, /root and
	// /run/user, so the mount point would resolve to nothing and the scraper would read no workspace file system.
	// The block refuses such a target as it refuses no or several mounts (its else branch removes the drop-in).
	if !strings.Contains(block, otelcolWorkspaceProtectedTrees) {
		problems = append(problems, "the block accepts a workspace mount under /home, /root or /run/user: ProtectHome=yes hides those trees from the unit, so the scraper's mount point resolves to nothing and the workspace's free space never arrives. The block refuses such a target as it refuses no or several mounts, by `"+otelcolWorkspaceProtectedTrees+"` (PRD #646 M3.1, ADR 0053)")
	}

	// A target with a `.` or `..` segment names no mount point as it is written: the kernel resolves it, so the
	// drop-in would carry a path the workspace mount's own does not spell, and the scraper's mount point would
	// match no mount as surely as an empty one. The block refuses such a target as it refuses no or several
	// mounts, so the else branch removes the drop-in.
	if !strings.Contains(block, otelcolWorkspaceDotSegment) {
		problems = append(problems, "the block accepts a workspace mount whose target holds a `.` or `..` segment: the kernel resolves such a path, so the drop-in names a mount point the workspace mount's own path does not spell and the filesystem scraper reads no workspace file system. The block refuses such a target as it refuses no or several mounts, by `"+otelcolWorkspaceDotSegment+"` (PRD #646 M3.1, ADR 0053)")
	}

	if _, branch, found := strings.Cut(block, "cmp -s"); !found {
		problems = append(problems, "the block writes the drop-in on every boot without comparing it to the installed copy first, so each boot rewrites the file and reloads systemd although nothing changed")
	} else {
		writeBranch := otelcolBeforeElse(branch)

		if !strings.Contains(writeBranch, "systemctl daemon-reload") {
			problems = append(problems, "the branch that writes the drop-in never runs `systemctl daemon-reload`, so systemd keeps the unit it read before the drop-in changed")
		}
	}

	// A change to the drop-in reaches a running Collector through the telemetry switch, which restarts it after
	// validating the configuration on every provision. The step's own `otelcol-contrib validate` line runs after
	// this block, so a restart here starts a running Collector on a configuration this boot has not validated,
	// and under `set -e` a failing try-restart aborts the rest of the system step (its enable line, its validate
	// and every tool after it).
	for _, verb := range []string{"try-restart", "restart", "start"} {
		if !otelcolCollectorStart(verb).MatchString(block) {
			continue
		}

		problems = append(problems, "the block runs `systemctl "+verb+" otelcol.service`: the drop-in's change reaches the unit by `systemctl daemon-reload` alone, since the step's own `otelcol-contrib validate` line runs after this block and the telemetry switch restarts the Collector after validate on every provision - a restart or a start here runs the Collector on a configuration this boot has not validated, and under `set -e` a failing try-restart aborts the rest of the step (PRD #646 M3.1, ADR 0053)")
	}

	if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "rm -f") }) {
		problems = append(problems, "the block removes no drop-in when there is not exactly one virtiofs mount with a plain path, so an earlier boot's path stays in the unit and the scraper fails on a mount point the VM no longer has")
	} else {
		_, removal, found := strings.Cut(block, "\nelse")
		if !found {
			problems = append(problems, "the block removes the drop-in in no branch of its own, so a boot with no virtiofs mount leaves an earlier boot's path in the unit")
		} else {
			// The removal names the drop-in by the variable it set, as the write branch does: a path spelled out
			// here is a second place the drop-in's own path is written, and the two can drift apart.
			if !strings.Contains(removal, `rm -f "${workspace_dropin}"`) {
				problems = append(problems, "the branch that removes the drop-in removes it by spelling its path out instead of `rm -f \"${workspace_dropin}\"`, so the drop-in's path is written twice and the two copies can drift apart")
			}

			// A removal is a change of the unit as a write is: without a reload systemd keeps the mount point the
			// drop-in named until something else reloads it.
			if !strings.Contains(removal, "systemctl daemon-reload") {
				problems = append(problems, "the branch that removes the drop-in never runs `systemctl daemon-reload`, so systemd keeps the mount point the removed drop-in named and the scraper fails on a file system the VM no longer mounts")
			}
		}

	}

	for _, secret := range []string{otelcolKeyFilePath, "HONEYCOMB_API_KEY"} {
		if strings.Contains(block, secret) {
			problems = append(problems, fmt.Sprintf("the block names %s: the drop-in holds the workspace mount's path alone, the key file is the Collector's one switch and no agent may read or write it (PRD #646 decisions 4 and 5)", secret))
		}
	}

	return problems
}

// otelcolWorkspaceDropinBlock is the provisioning block of dev/lima.yaml that writes the workspace mount's
// drop-in, line for line as the template writes it: the bite rows break it one part at a time.
const otelcolWorkspaceDropinBlock = `workspace_mount="$(findmnt -rn -t virtiofs -o TARGET 2>/dev/null || true)"
workspace_dropin=/etc/systemd/system/otelcol.service.d/workspace-mount.conf
if [ "$(printf '%s' "${workspace_mount}" | grep -c '')" = 1 ] &&
  printf '%s\n' "${workspace_mount}" | grep -Eqx '/[A-Za-z0-9._/-]+' &&
  ! printf '%s\n' "${workspace_mount}" | grep -Eq '(^|/)\.\.?(/|$)' &&
  ! printf '%s\n' "${workspace_mount}" | grep -Eq '^/(home|root|run/user)/'; then
  printf '[Service]\nEnvironment=SHIFT2EU_WORKSPACE_MOUNT=%s\n' "${workspace_mount}" >"${tmp}/workspace-mount.conf"
  if ! cmp -s "${tmp}/workspace-mount.conf" "${workspace_dropin}"; then
    install -d -o root -g root -m 0755 /etc/systemd/system/otelcol.service.d
    install -o root -g root -m 0644 "${tmp}/workspace-mount.conf" "${workspace_dropin}.new"
    mv -f "${workspace_dropin}.new" "${workspace_dropin}"
    systemctl daemon-reload
  fi
else
  echo >&2 "otelcol: found no single virtiofs workspace mount with a plain path outside the home directories; the hostmetrics filesystem scraper reads / alone"
  if [ -e "${workspace_dropin}" ]; then
    rm -f "${workspace_dropin}"
    systemctl daemon-reload
  fi
fi
systemctl enable otelcol.service
`

// TestOtelcolWorkspaceDropinProblemsBites pins that the drop-in rule bites: every part M3.1 asks for - the
// findmnt read, the drop-in's path, the environment line, root ownership with mode 0644, the single line, the
// plain-path and dot-segment checks, the compare, the reload and the removal - is one row that breaks it, and the
// block as the template should write it passes. The rows that write a restart or a start of the Collector into a
// branch pin that the block runs none: a change of the drop-in reaches the unit by the reload alone, and the
// telemetry switch restarts the Collector after validate on every provision (PRD #646 M3.1, ADR 0053).
func TestOtelcolWorkspaceDropinProblemsBites(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		from string // the fragment of the block the row replaces, empty for the block as it is
		to   string // what the row writes instead
		want string // the part of the finding the row has to produce, and "" when it has to pass
	}{
		{
			name: "the block as dev/lima.yaml writes it",
		},
		{
			name: "no findmnt read at all",
			from: `workspace_mount="$(findmnt -rn -t virtiofs -o TARGET 2>/dev/null || true)"`,
			to:   `workspace_mount="/mnt/lima-shift2eu"`,
			want: "runs findmnt",
		},
		{
			name: "another file system's mount is read",
			from: "findmnt -rn -t virtiofs -o TARGET",
			to:   "findmnt -rn -t ext4 -o TARGET",
			want: "virtiofs mount",
		},
		{
			name: "the drop-in is written elsewhere",
			from: "workspace_dropin=/etc/systemd/system/otelcol.service.d/workspace-mount.conf",
			to:   "workspace_dropin=/etc/systemd/system/otelcol.service.d/mount.conf",
			want: otelcolWorkspaceDropinPath,
		},
		{
			name: "the environment line names another variable",
			from: "Environment=SHIFT2EU_WORKSPACE_MOUNT=%s",
			to:   "Environment=SHIFT2EU_WORKSPACE=%s",
			want: "SHIFT2EU_WORKSPACE_MOUNT",
		},
		{
			name: "the drop-in is not root-owned",
			from: `install -o root -g root -m 0644 "${tmp}/workspace-mount.conf"`,
			to:   `install -m 0644 "${tmp}/workspace-mount.conf"`,
			want: "root-owned with mode 0644",
		},
		{
			name: "the drop-in is world-writable",
			from: `install -o root -g root -m 0644 "${tmp}/workspace-mount.conf"`,
			to:   `install -o root -g root -m 0666 "${tmp}/workspace-mount.conf"`,
			want: "root-owned with mode 0644",
		},
		{
			name: "the lines are not counted",
			from: "grep -c ''",
			to:   "grep -c 'x'",
			want: "exactly one line",
		},
		{
			name: "any number of lines is accepted",
			from: "= 1 ]",
			to:   "-ge 1 ]",
			want: "exactly one line",
		},
		{
			name: "the path is not held to a plain character class",
			from: `/[A-Za-z0-9._/-]+`,
			to:   `/.*`,
			want: "plain path",
		},
		{
			name: "the drop-in is rewritten on every boot",
			from: `if ! cmp -s "${tmp}/workspace-mount.conf" "${workspace_dropin}"; then`,
			to:   "if true; then",
			want: "without comparing it",
		},
		{
			name: "systemd is never told to reload",
			from: "    mv -f \"${workspace_dropin}.new\" \"${workspace_dropin}\"\n    systemctl daemon-reload",
			to:   "    mv -f \"${workspace_dropin}.new\" \"${workspace_dropin}\"\n    systemctl restart otelcol.service",
			want: "never runs `systemctl daemon-reload`",
		},
		{
			// The step's own validate line runs after this block: a try-restart here runs a running Collector on
			// a configuration nothing has checked yet.
			name: "the branch that writes the drop-in restarts the Collector before validate",
			from: "    mv -f \"${workspace_dropin}.new\" \"${workspace_dropin}\"\n    systemctl daemon-reload\n",
			to:   "    mv -f \"${workspace_dropin}.new\" \"${workspace_dropin}\"\n    systemctl daemon-reload\n    systemctl try-restart otelcol.service\n",
			want: "systemctl try-restart otelcol.service",
		},
		{
			name: "the branch that removes the drop-in restarts the Collector",
			from: "    rm -f \"${workspace_dropin}\"\n    systemctl daemon-reload\n",
			to:   "    rm -f \"${workspace_dropin}\"\n    systemctl daemon-reload\n    systemctl try-restart otelcol.service\n",
			want: "systemctl try-restart otelcol.service",
		},
		{
			name: "a plain restart of the Collector on change",
			from: "    systemctl daemon-reload\n  fi\nelse",
			to:   "    systemctl daemon-reload\n    systemctl restart otelcol.service\n  fi\nelse",
			want: "systemctl restart otelcol.service",
		},
		{
			// A plain start starts a Collector that is not running, which is what the key file's switch decides.
			name: "the Collector started on change",
			from: "    systemctl daemon-reload\n  fi\nelse",
			to:   "    systemctl daemon-reload\n    systemctl start otelcol.service\n  fi\nelse",
			want: "systemctl start otelcol.service",
		},
		{
			name: "the branch that removes the drop-in never tells systemd to reload",
			from: "    rm -f \"${workspace_dropin}\"\n    systemctl daemon-reload",
			to:   "    rm -f \"${workspace_dropin}\"",
			want: "the branch that removes the drop-in never runs",
		},
		{
			// A `.` or `..` segment names no mount point as it is written: the kernel resolves the path, so the
			// drop-in would hold a mount point the workspace mount's own path does not spell.
			name: "a target with a dot segment is accepted",
			from: " &&\n  " + otelcolWorkspaceDotSegment,
			to:   "",
			want: "`.` or `..` segment",
		},
		{
			name: "the removal spells the drop-in's path out",
			from: `rm -f "${workspace_dropin}"`,
			to:   "rm -f " + otelcolWorkspaceDropinPath,
			want: "spelling its path out",
		},
		{
			// ProtectHome=yes hides /home, /root and /run/user from the unit, so a workspace mount there is no
			// mount point the scraper can read.
			name: "a workspace mount under a home directory is accepted",
			from: " &&\n  ! printf '%s\\n' \"${workspace_mount}\" | grep -Eq '^/(home|root|run/user)/'",
			to:   "",
			want: "ProtectHome=yes",
		},
		{
			name: "the drop-in is never removed",
			from: `rm -f "${workspace_dropin}"`,
			to:   "true",
			want: "removes no drop-in",
		},
		{
			name: "the block names the Collector's key file",
			from: "systemctl enable otelcol.service",
			to:   "EnvironmentFile=" + otelcolKeyFilePath + "\nsystemctl enable otelcol.service",
			want: "names " + otelcolKeyFilePath,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			block := otelcolWorkspaceDropinBlock

			if tc.from != "" {
				if !strings.Contains(block, tc.from) {
					t.Fatalf("the block the bite rows break holds no %q, so this row breaks nothing and pins nothing (PRD #646 M3.1)", tc.from)
				}

				block = strings.Replace(block, tc.from, tc.to, 1)
			}

			problems := otelcolWorkspaceDropinProblems(block)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("otelcolWorkspaceDropinProblems reports %v for the block that writes and removes the drop-in as M3.1 asks, so the rule refuses a correct provisioning (PRD #646 M3.1, ADR 0053)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("otelcolWorkspaceDropinProblems holds no finding with %q for %s, so the rule that part exists for does not bite (PRD #646 M3.1, ADR 0053): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// otelcolWorkspaceDotSegment is the check that refuses a workspace mount's target holding a `.` or `..` segment,
// which names no mount point as it is spelled: a target that passes it reaches the drop-in, one that fails it
// reaches the block's else branch, which removes the drop-in (PRD #646 M3.1, ADR 0053).
const otelcolWorkspaceDotSegment = `! printf '%s\n' "${workspace_mount}" | grep -Eq '(^|/)\.\.?(/|$)'`

// otelcolCollectorStart matches the block starting or restarting the Collector itself, whichever verb it uses:
// the drop-in's change reaches a running Collector through the telemetry switch, which restarts it after
// validating the configuration on every provision, and the step's own validate line runs after the block
// (PRD #646 M3.1, ADR 0053).
func otelcolCollectorStart(verb string) *regexp.Regexp {
	return regexp.MustCompile(`systemctl[ \t]+` + regexp.QuoteMeta(verb) + `[ \t]+otelcol\.service`)
}

// otelcolWorkspaceProtectedTrees is the condition that keeps a findmnt target under a home directory out of the
// drop-in: ProtectHome=yes hides /home, /root and /run/user from the unit, so a mount point there resolves to
// nothing and the scraper reads no workspace file system (PRD #646 M3.1, ADR 0053).
const otelcolWorkspaceProtectedTrees = `! printf '%s\n' "${workspace_mount}" | grep -Eq '^/(home|root|run/user)/'`

// otelcolBeforeElse returns the part of one shell if-branch that runs before its `else`, so a check on a branch
// does not read what the other one does: the whole block from the branch's start to its first `\nelse`.
func otelcolBeforeElse(branch string) string {
	if end := strings.Index(branch, "\nelse"); end >= 0 {
		return branch[:end]
	}

	return branch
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

	// The root file system's row: the query has to spell the filter it selects the mount point with, and the row
	// that named the words "mountpoint" and "/" apart passed on a line that holds both and spells no filter at
	// all (issue #771).
	rootFileSystem := struct {
		name      string
		fragments []string
		why       string
	}{
		name:      "the root file system",
		fragments: []string{"`mountpoint` = `/`"},
		why:       "the query has to spell the filter that selects the root file system, `mountpoint` = `/`, on one line: a reader who names the mount point without the filter queries every mount point, the Mac's shared disk included (PRD #646 M3.2)",
	}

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
		rootFileSystem,
		{
			name:      "the free space",
			fragments: []string{"state", "free"},
			why:       "system.filesystem.usage counts the bytes a file system holds by state, and the free space is its state=free point (PRD #646 M3.2)",
		},
		{
			name:      "the Go build cache's size point",
			fragments: []string{otelcolGoBuildCacheMetric},
			why:       "the cache is what fills the VM's disk between two agent runs, and M3.2 asks for its size over time beside the root file system's free space: the size point is its own metric now, not a step the cache's growth leaves in `free` (PRD #646 M3.2)",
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

	// The row bites - a line of the section itself, which names the attribute and holds a path and spells no
	// filter, passed the row this test held before issue #771.
	t.Run("a mount point that spells no filter is no query", func(t *testing.T) {
		t.Parallel()

		unfiltered := "no `mountpoint`, `device` or other value that holds `/Users/` or `/home/`"

		if otelcolLineHolds(unfiltered, rootFileSystem.fragments...) {
			t.Errorf("the root file system's row passes the line %q with %v, so a section that names the attribute and a path without spelling the query's filter passes it: want the row to hold the filter `mountpoint` = `/` itself (PRD #646 M3.2, issue #771)",
				unfiltered, rootFileSystem.fragments)
		}
	})

	// The cache's size is its own point now, so no line may still defer it to a later signal: a runbook that says so
	// sends a maintainer to a query the section itself calls useless.
	t.Run("no line defers the cache's size to a later signal", func(t *testing.T) {
		t.Parallel()

		for _, deferred := range []string{"further signal", "later milestone"} {
			if otelcolLineHolds(section, deferred) {
				t.Errorf("the Observability section of %s holds a line with %q: the Go build cache's size is %s, one gauge of its own over time, so the section names that point instead of deferring the cache's share to a later signal (PRD #646 M3.2)",
					devEnvironmentDocPath, deferred, otelcolGoBuildCacheMetric)
			}
		}
	})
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
