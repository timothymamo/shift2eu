// Pins the per-run resource collector of PRD #646 milestone 2, dot-agent-deck-collector (issue #646), in
// dev/lima.yaml: the asset of the deck's own release, checked against that release's checksums.txt before it is
// installed into ~/.local/bin, where `dot-agent-deck upgrade` replaces it, so a Renovate bump of
// dotAgentDeckVersion moves both (M2.2); the systemd user unit that runs it against the local Collector every
// 60 s (decision 8), without the flags that would send a worktree's path or every user's processes (M2.1); and
// the environment file the unit reads, whose only variable is the local Collector's endpoint - no key, no
// headers - and the variables the unit unsets, so nothing the user manager's environment carries overrides that
// file. The guard that decides on a reinstall compares the whole version line, as a fixed string, because
// `--version` prints "<binary> <version>" and a substring match takes an installed 0.51.40 for a pin of 0.51.4.
// The deck's own guard is the release's other install and compares the same way (issue #761), so the checks below
// run over both binaries.
// The probe waits for the collector, so a VM that did not get it fails make vm-create rather than the switch.
//
// The tests read dev/lima.yaml only: nothing is installed, no release is fetched and no key is read (CLAUDE.md
// rules 2 and 3).
package devenv_test

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The per-run collector's names and paths, as PRD #646's milestone 2 and its decision 8 fix them. "Collector"
// alone is otelcol-contrib in the other files of this package; here it is the resource collector.
const (
	deckCollectorBinary = "dot-agent-deck-collector"
	deckCollectorAsset  = "dot-agent-deck-collector-linux-"

	// deckCollectorReleaseBase is the release the collector comes from: the deck's own, pinned by the one param
	// that moves both (M2.2, decision 11).
	deckCollectorReleaseBase = "https://github.com/vfarcic/dot-agent-deck/releases/download/${PARAM_dotAgentDeckVersion}"

	// deckCollectorVersionMatch is what the reinstall compares the installed binary's version with: the same
	// param, without its leading v, as the deck's own install does.
	deckCollectorVersionMatch = "${PARAM_dotAgentDeckVersion#v}"

	// deckCollectorVersionLine is the whole line the installed collector prints for the pinned release, which is
	// what the guard has to match: clap's version flag writes "<binary> <version>", and the release's version
	// carries no leading v (PRD #646 M2.2).
	deckCollectorVersionLine = deckCollectorBinary + " " + deckCollectorVersionMatch

	// deckCollectorInstalledBinDir is the directory the collector is installed into: the one `dot-agent-deck
	// upgrade` replaces a collector in, beside the deck's own binary (the collector's documentation, Upgrading).
	deckCollectorInstalledBinDir = ".local/bin"

	deckCollectorServiceUnit = "dot-agent-deck-collector.service"
	deckCollectorEndpoint    = "http://127.0.0.1:4318"

	// deckCollectorEnvPath is the path the collector's unit reads its environment file from, and the one provisioning
	// writes it to: beside the telemetry switch, root-owned and world-readable, outside the directories that hold
	// secrets, because the file's only variable is the local Collector's endpoint (dev/lima.yaml, PRD #646's Secrets
	// section, decision 5).
	deckCollectorEnvPath = "/usr/local/lib/shift2eu/telemetry/collector.env"

	// deckCollectorEnvForbiddenDirs are the directories the collector's environment file may not live in: the two that
	// hold secrets, the agents' keys and the Collector's ingest key. The file is no secret itself, and a collector.env
	// under either reads like one, so the unit may not name a path there (PRD #646's Secrets section, decision 5).
	// systemd spells the VM user's home %h, a shell ~ or $HOME.
	deckCollectorEnvForbiddenDirHome = "%h/.config/dot-agent-deck"
	deckCollectorEnvForbiddenDirKey  = "/etc/shift2eu"

	// deckCollectorUserUnitDirEtc is the only directory provisioning writes the collector's user unit into:
	// /etc/systemd/user, where the notifier's units live, root-owned, so a branch's edit of the template changes
	// nothing the VM runs until it is provisioned again. The VM user's own directory holds no copy; a unit there would
	// be the VM user's file rather than provisioning's, which is the case this test does not cover (issue #762).
	deckCollectorUserUnitDirEtc = "/etc/systemd/user/"

	// deckCollectorUserUnitDirHome is the VM user's own unit directory, which provisioning never writes the collector's
	// unit into, and which the checks refuse: it is not the root-owned copy the switch enables, and its writer would be
	// the VM user (issue #762).
	deckCollectorUserUnitDirHome = ".config/systemd/user/"

	// deckBinary is the deck's own binary, the release's other install: its version flag prints
	// "dot-agent-deck <version>", as `~/.local/bin/dot-agent-deck --version` shows at the pinned release
	// (issue #761).
	deckBinary = "dot-agent-deck"
	// deckAsset is the name of the deck's per-architecture asset in that release, up to the architecture.
	deckAsset = "dot-agent-deck-linux-"
	// deckVersionLine is the whole line the installed deck prints for the pinned release, which its guard has to
	// match: the release's version carries no leading v, as the collector's does not.
	deckVersionLine = deckBinary + " " + deckCollectorVersionMatch
)

// deckReleaseInstall is one of the two binaries dev/lima.yaml installs from the deck's release into ~/.local/bin,
// the deck itself and the per-run resource collector beside it: both guards compare the same pin, so one check
// covers both (PRD #646 M2.2, issue #761).
type deckReleaseInstall struct {
	// name is the binary's name, which its `--version` prints in front of its version.
	name string
	// asset is the name of the release's per-architecture asset, up to the architecture.
	asset string
	// versionLine is the whole line the installed binary prints for the pinned release.
	versionLine string
	// versionMatch is what the guard compares that line with: dotAgentDeckVersion without its leading v.
	versionMatch string
}

var (
	// deckInstall is the deck's own binary (issue #761).
	deckInstall = deckReleaseInstall{name: deckBinary, asset: deckAsset, versionLine: deckVersionLine, versionMatch: deckCollectorVersionMatch}

	// deckCollectorInstall is the per-run resource collector beside it (PRD #646 M2.2).
	deckCollectorInstall = deckReleaseInstall{name: deckCollectorBinary, asset: deckCollectorAsset, versionLine: deckCollectorVersionLine, versionMatch: deckCollectorVersionMatch}
)

// names reports whether one shell line runs the binary this install replaces: by its name alone (`dot-agent-deck
// --version`) or inside a quoted path (`"$HOME/.local/bin/dot-agent-deck" --version`). The name has to be the
// whole word, or the deck's guard is found in the collector's line, whose name starts with the deck's.
func (install deckReleaseInstall) names(line string) bool {
	for _, command := range commandWords(line) {
		for _, word := range command {
			word = strings.Trim(word, `"'`)

			if word == install.name || strings.HasSuffix(word, "/"+install.name) {
				return true
			}
		}
	}

	return false
}

// versionGrep matches a grep that compares an installed version with the pin, capturing its flags and the pattern it
// takes, so a check can demand both that the pattern is the whole version line and the two flags that make the
// comparison exact: the whole line (-x) and a fixed string (-F).
var versionGrep = regexp.MustCompile(`\bgrep((?:\s+-[A-Za-z]+)+)\s+("[^"]*"|'[^']*')`)

// versionShellGuard matches the other exact form the guard may take: a test of the binary's whole `--version`
// output against the pinned line, as in `[ "$(... --version)" = "<the pinned line>" ]`.
func versionShellGuard(install deckReleaseInstall) *regexp.Regexp {
	return regexp.MustCompile(`\[\s+["']\$\([^()]*` + regexp.QuoteMeta(install.name) +
		`[^()]*--version[^()]*\)["']\s+(?:=|==|!=)\s+["']` + regexp.QuoteMeta(install.versionLine) + `["']\s+\]`)
}

// deckCollectorUnsetEnv is one variable the unit has to unset, with the reason a user manager's copy of it
// breaks the collector: systemd applies UnsetEnvironment= after EnvironmentFile= (systemd.exec(5)), so the
// unit is what keeps every source but that file from reaching the collector (PRD #646 M2.1, Secrets).
type deckCollectorUnsetEnv struct {
	name string
	why  string
}

// deckCollectorUnsetEnvNames are the variables the unit has to unset: the endpoint-only file it reads is the one
// switch (decision 4), and nothing the user manager's environment carries may send the samples elsewhere, hold a
// key, add a resource attribute, change the protocol or turn the export off.
var deckCollectorUnsetEnvNames = []deckCollectorUnsetEnv{
	{name: "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", why: "an inherited metrics endpoint sends the samples somewhere other than the local Collector"},
	{name: "OTEL_EXPORTER_OTLP_HEADERS", why: "an inherited header carries a key the unit's file must not hold"},
	{name: "OTEL_EXPORTER_OTLP_METRICS_HEADERS", why: "an inherited metrics header carries a key the unit's file must not hold"},
	{name: "OTEL_RESOURCE_ATTRIBUTES", why: "an inherited resource attribute travels with every sample the Collector forwards"},
	{name: "OTEL_EXPORTER_OTLP_PROTOCOL", why: "an inherited protocol such as grpc makes the collector refuse to start (upstream returns UnsupportedProtocol for it)"},
	{name: "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", why: "an inherited metrics protocol such as grpc makes the collector refuse to start (upstream returns UnsupportedProtocol for it)"},
	{name: "OTEL_SDK_DISABLED", why: "an inherited true turns the export off while the switch reads on, and the key file is the one switch"},
	{name: "OTEL_METRICS_EXPORTER", why: "an inherited value such as none drops every sample while the switch reads on, and the key file is the one switch"},
	{name: "OTEL_SERVICE_NAME", why: "an inherited free-form value becomes service.name on every sample and reaches Honeycomb, and the runbook queries the default dot-agent-deck-collector"},
}

// deckCollectorUnsetEnvList returns the names of deckCollectorUnsetEnvNames, in the order the unit is to name them.
func deckCollectorUnsetEnvList() []string {
	names := make([]string, 0, len(deckCollectorUnsetEnvNames))

	for _, env := range deckCollectorUnsetEnvNames {
		names = append(names, env.name)
	}

	return names
}

// deckCollectorForbiddenFlags are the collector's flags that would send more than PRD #646's Privacy table
// allows: each worktree's path, every user's processes with their numeric user id, or a sample printed to the
// journal. The unit passes none of them (M2.1).
var deckCollectorForbiddenFlags = []string{"--send-worktree-paths", "--all-users", "--stdout"}

// deckCollectorForbiddenEnvNames are the names the collector's environment file may never carry: the key, its
// headers and the variables that would hold either. The collector sends to the local Collector, which holds the
// key, so its own file needs no more than the endpoint (PRD #646's Secrets section, decisions 2 and 5).
var deckCollectorForbiddenEnvNames = []string{
	"OTEL_EXPORTER_OTLP_HEADERS",
	"OTEL_EXPORTER_OTLP_METRICS_HEADERS",
	"HONEYCOMB",
	"x-honeycomb-team",
}

// TestLimaTemplatePinsThePerRunCollector pins M2.2: dev/lima.yaml installs the per-run resource collector from the
// release dotAgentDeckVersion pins, checked against that release's checksums.txt before it is installed, into the
// directory the deck's own upgrade replaces it in, and reinstalls it from the collector's own version - so a
// Renovate bump moves both, and a VM that has the deck already gets a collector it lacks or has left behind.
func TestLimaTemplatePinsThePerRunCollector(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)

	// The collector has no pin of its own: it is the deck's release's asset, so a second version or checksum
	// param would let the two drift apart, which M2.2 exists to prevent.
	for _, entry := range limaParamEntries(t, template) {
		if strings.Contains(strings.ToLower(entry.name), "collector") {
			t.Errorf("%s line %d: the param: block holds %s, a pin of its own for the per-run resource collector: the collector comes from the release dotAgentDeckVersion pins, so that one Renovate bump moves both, and a separate version or checksum param lets the deck and its collector move apart (PRD #646 M2.2)\n\t%s",
				limaTemplateRepoPath, entry.line, entry.name, entry.comment)
		}
	}

	code := strings.Join(limaProvisionCodeLines(t, template), "\n")

	for _, problem := range installProblems(deckCollectorInstall, code) {
		t.Errorf("%s's provisioning installs the per-run resource collector in a way PRD #646 M2.2 does not hold: %s",
			limaTemplateRepoPath, problem)
	}
}

// TestPerRunCollectorInstallChecksBite proves each check of installProblems on the collector's install, on code
// that breaks one thing: a check no broken install trips would pass the template without checking anything.
func TestPerRunCollectorInstallChecksBite(t *testing.T) {
	t.Parallel()

	goodInstall := deckReleaseGoodInstall(deckCollectorInstall)

	cases := []struct {
		name string
		code string
		// want is the fragment of the finding the code has to produce, and "" when the code has to pass.
		want string
	}{
		{
			name: "the install the template has",
			code: goodInstall,
		},
		{
			name: "the checksum check is gone",
			code: strings.Replace(goodInstall, "  (cd \"${tmp}\" && grep \" ${asset}\\$\" checksums.txt | sha256sum --check --strict)\n", "", 1),
			want: "sha256sum --check --strict",
		},
		{
			name: "the check runs before checksums.txt is downloaded",
			code: strings.Replace(strings.Replace(goodInstall,
				"  (cd \"${tmp}\" && grep \" ${asset}\\$\" checksums.txt | sha256sum --check --strict)\n", "", 1),
				"  asset=\"dot-agent-deck-collector-linux-${arch}\"\n",
				"  asset=\"dot-agent-deck-collector-linux-${arch}\"\n  grep \" ${asset}\\$\" checksums.txt | sha256sum --check --strict\n", 1),
			want: "before checksums.txt is downloaded",
		},
		{
			name: "the guard tests the whole version line instead of grepping it",
			code: strings.Replace(goodInstall,
				`if ! "$HOME/.local/bin/dot-agent-deck-collector" --version 2>/dev/null | grep -qxF "`+deckCollectorVersionLine+`"; then`,
				`if [ "$("$HOME/.local/bin/dot-agent-deck-collector" --version 2>/dev/null)" != "`+deckCollectorVersionLine+`" ]; then`, 1),
		},
		{
			name: "the guard greps for the pin anywhere in the version output",
			code: strings.Replace(goodInstall, "grep -qxF ", "grep -q ", 1),
			want: "-F",
		},
		{
			name: "the guard matches a substring of the version line",
			code: strings.Replace(goodInstall, "grep -qxF ", "grep -qF ", 1),
			want: "-x",
		},
		{
			name: "the guard matches the version line with whole-line and fixed-string flags but only the version as the pattern",
			code: strings.Replace(goodInstall, "grep -qxF \""+deckCollectorVersionLine+"\"", "grep -qxF \""+deckCollectorVersionMatch+"\"", 1),
			want: "in no form this test can call exact",
		},
		{
			name: "the release's checksums.txt is never downloaded",
			code: strings.Replace(goodInstall, "  curl -fsSL -o \"${tmp}/checksums.txt\" \"${base}/checksums.txt\"\n", "", 1),
			want: "against the release's checksums.txt",
		},
		{
			name: "the download is on another version expression",
			code: strings.ReplaceAll(goodInstall, deckCollectorReleaseBase,
				"https://github.com/vfarcic/dot-agent-deck/releases/download/${PARAM_dotAgentDeckCollectorVersion}"),
			want: "releases/download/${PARAM_dotAgentDeckVersion}",
		},
		{
			name: "the binary is installed without its mode",
			code: strings.Replace(goodInstall, "install -m 0755 ", "install ", 1),
			want: "0755",
		},
		{
			name: "the binary is installed where the deck's upgrade does not replace it",
			code: strings.ReplaceAll(goodInstall, "$HOME/.local/bin/dot-agent-deck-collector", "/usr/local/bin/dot-agent-deck-collector"),
			want: "~/" + deckCollectorInstalledBinDir,
		},
		{
			name: "no line asks the installed collector for its version",
			code: `if ! dot-agent-deck --version 2>/dev/null | grep -q "${PARAM_dotAgentDeckVersion#v}"; then
  install -m 0755 "${tmp}/dot-agent-deck-collector-linux-${arch}" "$HOME/.local/bin/dot-agent-deck-collector"
fi`,
			want: "`" + deckCollectorBinary + " --version`",
		},
		{
			name: "the guard compares no version with the pinned release",
			code: strings.Replace(goodInstall, "grep -qxF \""+deckCollectorVersionLine+"\"", "true", 1),
			want: "compare its version with " + deckCollectorVersionMatch,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := installProblems(deckCollectorInstall, tc.code)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("installProblems reports %v for an install that does everything M2.2 asks, so the check refuses a correct provisioning (PRD #646 M2.2)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("installProblems holds no finding with %q for %s, so the check that rule exists for does not bite (PRD #646 M2.2): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// deckReleaseGoodInstall returns the install of one of the deck release's binaries as dev/lima.yaml is to write it:
// the guard that asks the installed binary for its version and compares the whole line with the pin as a fixed
// string, the release's per-architecture asset and its checksums.txt from that same pin, the SHA-256 check before
// the install, the install into ~/.local/bin with the execute bit, and the cleanup. The bite tests break one thing
// in it at a time.
func deckReleaseGoodInstall(install deckReleaseInstall) string {
	return fmt.Sprintf(`if ! "%[4]s" --version 2>/dev/null | grep -qxF "%[1]s %[2]s"; then
  arch="$(dpkg --print-architecture)"
  asset="%[3]s${arch}"
  base="%[5]s"
  tmp="$(mktemp -d)"
  curl -fsSL -o "${tmp}/${asset}" "${base}/${asset}"
  curl -fsSL -o "${tmp}/checksums.txt" "${base}/checksums.txt"
  (cd "${tmp}" && grep " ${asset}\$" checksums.txt | sha256sum --check --strict)
  install -m 0755 "${tmp}/${asset}" "%[4]s"
  rm -rf "${tmp}"
fi`,
		install.name, install.versionMatch, install.asset, "$HOME/"+deckCollectorInstalledBinDir+"/"+install.name, deckCollectorReleaseBase)
}

// deckPin returns dotAgentDeckVersion from the template's param: block without its leading v: the version every
// asset of that release prints after its name.
func deckPin(t *testing.T, template string) string {
	t.Helper()

	for _, entry := range limaParamEntries(t, template) {
		if entry.name == "dotAgentDeckVersion" {
			return strings.TrimPrefix(entry.value, "v")
		}
	}

	t.Fatalf("%s's param: block holds no dotAgentDeckVersion, so neither the deck nor its collector is pinned to a release", limaTemplateRepoPath)

	return ""
}

// grepAccepts runs a guard's grep under bash over one version line and reports whether it accepted it, failing the
// test when the command fails for another reason than a line it does not match.
func grepAccepts(t *testing.T, grepCommand, versionOutput string) bool {
	t.Helper()

	cmd := exec.Command("bash", "-c", grepCommand)
	cmd.Env = envList(map[string]string{"PATH": "/usr/bin:/bin:/usr/local/bin"})
	cmd.Stdin = strings.NewReader(versionOutput + "\n")

	err := cmd.Run()

	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}

	if err != nil {
		t.Fatalf("run %q over %q: %v", grepCommand, versionOutput, err)
	}

	return true
}

// TestLimaTemplatePinsTheDeckBinaryExactly pins issue #761: dev/lima.yaml decides whether to reinstall the deck by
// comparing the whole line its `--version` prints with dotAgentDeckVersion as a fixed string, the way the collector
// beside it compares its own (PRD #646 M2.2). A guard that matches the pin anywhere in the line takes an installed
// `dot-agent-deck 0.51.50` for the pin `dot-agent-deck 0.51.5`, so the VM keeps a release nobody pinned and nothing
// says so.
func TestLimaTemplatePinsTheDeckBinaryExactly(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	code := strings.Join(limaProvisionCodeLines(t, template), "\n")

	t.Run("the guard compares the whole version line", func(t *testing.T) {
		t.Parallel()

		for _, problem := range installProblems(deckInstall, code) {
			t.Errorf("%s's provisioning installs the deck in a way issue #761 does not hold: %s", limaTemplateRepoPath, problem)
		}
	})

	t.Run("a near-miss version is stale", func(t *testing.T) {
		t.Parallel()

		pin := deckPin(t, template)
		lines := strings.Split(code, "\n")

		guard := installGuard(lines, deckInstall)
		if guard < 0 {
			t.Fatalf("%s runs no `%s --version` line, so nothing decides whether to reinstall the deck (issue #761)", limaTemplateRepoPath, deckBinary)
		}

		match := versionGrep.FindStringSubmatch(lines[guard])
		if match == nil {
			t.Fatalf("%s's guard for the deck, %q, greps no version line, so the verdict it reaches cannot be run here: the guard has to grep the whole version line as a fixed string, as the collector's does (issue #761)",
				limaTemplateRepoPath, strings.TrimSpace(lines[guard]))
		}

		grepCommand := strings.ReplaceAll(match[0], "${PARAM_dotAgentDeckVersion#v}", pin)
		grepCommand = strings.ReplaceAll(grepCommand, "${PARAM_dotAgentDeckVersion}", "v"+pin)

		pinned := deckBinary + " " + pin

		if !grepAccepts(t, grepCommand, pinned) {
			t.Errorf("%s's guard for the deck, %q, judges an installed %q stale, so every boot reinstalls the deck (issue #761)",
				limaTemplateRepoPath, grepCommand, pinned)
		}

		if nearMiss := deckBinary + " " + pin + "0"; grepAccepts(t, grepCommand, nearMiss) {
			t.Errorf("%s's guard for the deck, %q, judges an installed %q current against the pin %q, so a substring match leaves the VM on a release nobody pinned and the reinstall never happens (issue #761)",
				limaTemplateRepoPath, grepCommand, nearMiss, pinned)
		}
	})
}

// TestDeckInstallChecksBite proves every check of installProblems on the deck's own install, on code that breaks one
// thing: a guard that takes a near-miss version for the pin, one that matches only the version rather than the whole
// line, the collector's guard in the deck's place, and the download, the checksum check and the install (issue #761).
func TestDeckInstallChecksBite(t *testing.T) {
	t.Parallel()

	goodInstall := deckReleaseGoodInstall(deckInstall)

	cases := []struct {
		name string
		code string
		// want is the fragment of the finding the code has to produce, and "" when the code has to pass.
		want string
	}{
		{
			name: "the install the template is to have",
			code: goodInstall,
		},
		{
			name: "the guard takes a near-miss version for the pin",
			code: strings.Replace(goodInstall, "grep -qxF ", "grep -q ", 1),
			want: "-x",
		},
		{
			name: "the guard takes a near-miss version for the pin, matching whole lines as a regular expression",
			code: strings.Replace(goodInstall, "grep -qxF ", "grep -qx ", 1),
			want: "-F",
		},
		{
			name: "the guard matches only the version rather than the whole version line",
			code: strings.Replace(goodInstall, "grep -qxF \""+deckVersionLine+"\"", "grep -qxF \""+deckCollectorVersionMatch+"\"", 1),
			want: "in no form this test can call exact",
		},
		{
			name: "the guard is the collector's, which the deck's version line never satisfies",
			code: deckReleaseGoodInstall(deckCollectorInstall),
			want: "`" + deckBinary + " --version`",
		},
		{
			name: "the guard compares no version with the pinned release",
			code: strings.Replace(goodInstall, "grep -qxF \""+deckVersionLine+"\"", "true", 1),
			want: "compare its version with " + deckCollectorVersionMatch,
		},
		{
			name: "the release's checksums.txt is never downloaded",
			code: strings.Replace(goodInstall, "  curl -fsSL -o \"${tmp}/checksums.txt\" \"${base}/checksums.txt\"\n", "", 1),
			want: "against the release's checksums.txt",
		},
		{
			name: "the download is on another version expression",
			code: strings.ReplaceAll(goodInstall, deckCollectorReleaseBase,
				"https://github.com/vfarcic/dot-agent-deck/releases/download/${PARAM_dotAgentDeckVersionUnpinned}"),
			want: "releases/download/${PARAM_dotAgentDeckVersion}",
		},
		{
			name: "the binary is installed without its mode",
			code: strings.Replace(goodInstall, "install -m 0755 ", "install ", 1),
			want: "0755",
		},
		{
			name: "the binary is installed where the deck's upgrade does not replace it",
			code: strings.ReplaceAll(goodInstall, "$HOME/.local/bin/"+deckBinary, "/usr/local/bin/"+deckBinary),
			want: "~/" + deckCollectorInstalledBinDir,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := installProblems(deckInstall, tc.code)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("installProblems reports %v for the deck's install holding everything issue #761 asks, so the check refuses a correct provisioning", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("installProblems holds no finding with %q for %s, so the check that rule exists for does not bite (issue #761): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// TestLimaTemplateRunsThePerRunCollectorAsAUserService pins M2.1 and decision 8: provisioning writes the
// collector's systemd user unit, runs the installed binary with --interval 60 - never with the flags that would
// send a worktree's path or every user's processes - and gives it the environment file whose only variable is
// the local Collector's endpoint, so it sends to the Collector that holds the key and needs no key of its own.
func TestLimaTemplateRunsThePerRunCollectorAsAUserService(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	lines := limaProvisionCodeLines(t, template)

	unit, ok := perRunCollectorUnit(t, template)
	if !ok {
		t.Fatalf("%s's provisioning writes no systemd user unit whose ExecStart runs %s (as a heredoc, as it writes every file of the VM, so the VM's copy cannot drift from the repository's): nothing samples the runs' CPU, memory and disk, so the M2.1 figures never arrive (PRD #646 M2.1 and decision 8)",
			limaTemplateRepoPath, deckCollectorBinary)
	}

	for _, problem := range perRunCollectorUnitProblems(unit) {
		t.Errorf("%s: the per-run resource collector's user unit %s (PRD #646 M2.1 and decision 8)",
			limaTemplateRepoPath, problem)
	}

	// The switch enables the unit through the VM user's manager, so provisioning has to write it where that
	// manager reads the root-owned copy it enables: /etc/systemd/user, where the notifier's units live (issue #762).
	for _, problem := range perRunCollectorUnitPlacementProblems(lines) {
		t.Errorf("%s's provisioning %s, the user unit the telemetry switch enables (PRD #646 M2.1, decision 4)",
			limaTemplateRepoPath, problem)
	}

	// The unit's EnvironmentFile= names the file provisioning writes, and that file's only variable is the local
	// Collector's endpoint: no key, no headers, and no address that reaches Honeycomb without the local Collector
	// (PRD #646's Secrets section).
	envPath := perRunCollectorEnvPath(unit)
	if envPath == "" {
		t.Fatalf("%s's %s names no EnvironmentFile=, so the collector starts with no endpoint at all (PRD #646 M2.1, decision 8)\n%s",
			limaTemplateRepoPath, deckCollectorServiceUnit, unit)
	}

	for _, problem := range perRunCollectorEnvFileWriteProblems(lines, envPath) {
		t.Errorf("%s's provisioning %s, the file %s's EnvironmentFile= names: provisioning is its only writer, so a VM created or re-provisioned has the endpoint without a hand-written file (PRD #646's Secrets section, M2.1, decision 8)",
			limaTemplateRepoPath, problem, deckCollectorServiceUnit)
	}

	envBody, ok := perRunCollectorEnvFile(t, template)
	if !ok {
		t.Fatalf("%s's provisioning writes no environment file whose only variable is OTEL_EXPORTER_OTLP_ENDPOINT=%s (a heredoc of NAME=value lines, as it writes the Collector's key file's neighbours): that file is what %s's EnvironmentFile= names, and without the endpoint the collector sends nothing (PRD #646 M2.1 and its Secrets section)",
			limaTemplateRepoPath, deckCollectorEndpoint, deckCollectorServiceUnit)
	}

	for _, problem := range perRunCollectorEnvFileProblems(envBody) {
		t.Errorf("%s: the per-run resource collector's environment file %s, the one %s's EnvironmentFile= names (PRD #646 M2.1 and its Secrets section, decisions 2 and 5)",
			limaTemplateRepoPath, problem, deckCollectorServiceUnit)
	}
}

// TestPerRunCollectorUnitPlacementChecksBite proves the check on where provisioning writes the collector's user unit,
// on provisioning that writes it into the VM user's own directory instead: a check that accepted either directory
// would pass a unit the VM user, not provisioning, owns (issue #762).
func TestPerRunCollectorUnitPlacementChecksBite(t *testing.T) {
	t.Parallel()

	// The lines dev/lima.yaml's provisioning writes the unit with: the heredoc that stages it in the step's temporary
	// directory, the install under the name the move replaces, and the move into place.
	goodWrite := []string{
		`cat >"${tmp}/` + deckCollectorServiceUnit + `" <<'DECKCOLLECTORUNIT'`,
		"[Service]",
		"DECKCOLLECTORUNIT",
		`install -o root -g root -m 0644 "${tmp}/` + deckCollectorServiceUnit + `" ` + deckCollectorUserUnitDirEtc + deckCollectorServiceUnit + ".new",
		`mv -f ` + deckCollectorUserUnitDirEtc + deckCollectorServiceUnit + ".new " + deckCollectorUserUnitDirEtc + deckCollectorServiceUnit,
	}

	cases := []struct {
		name string
		code []string
		want string
	}{
		{
			name: "the lines the template has",
			code: goodWrite,
		},
		{
			name: "the unit is written into the VM user's own directory instead",
			code: slices.Replace(slices.Clone(goodWrite), 3, 5,
				`install -o root -g root -m 0644 "${tmp}/`+deckCollectorServiceUnit+`" $HOME/`+deckCollectorUserUnitDirHome+deckCollectorServiceUnit+".new",
				`mv -f $HOME/`+deckCollectorUserUnitDirHome+deckCollectorServiceUnit+".new $HOME/"+deckCollectorUserUnitDirHome+deckCollectorServiceUnit),
			want: "$HOME/" + deckCollectorUserUnitDirHome + deckCollectorServiceUnit,
		},
		{
			// A branch that adds a user-owned copy beside the root-owned one (issue #777's comment, point 5): the
			// /etc write is what the switch enables, and the copy under the VM user's ~/.config/systemd/user is the
			// VM user's own file, which a branch's edit changes before the VM is provisioned again. A check that stops
			// at the first /etc write passes this template, so every target that is not the /etc path is a problem.
			name: "the unit is written under /etc/systemd/user and again into the VM user's own directory",
			code: slices.Concat(slices.Clone(goodWrite), []string{
				`install -o root -g root -m 0644 "${tmp}/` + deckCollectorServiceUnit + `" $HOME/` + deckCollectorUserUnitDirHome + deckCollectorServiceUnit + ".new",
				`mv -f $HOME/` + deckCollectorUserUnitDirHome + deckCollectorServiceUnit + ".new $HOME/" + deckCollectorUserUnitDirHome + deckCollectorServiceUnit,
			}),
			want: "$HOME/" + deckCollectorUserUnitDirHome + deckCollectorServiceUnit,
		},
		{
			name: "no line writes the unit at all",
			code: []string{"true"},
			want: deckCollectorUserUnitDirEtc + deckCollectorServiceUnit,
		},
		// The directories beside /etc/systemd/user a prefix comparison accepts (issue #777, the reviewer's finding 6):
		// systemd reads no unit from /etc/systemd/userfoo or from /etc/systemd/user.d, so a template that writes the
		// unit there leaves the switch enabling a file nobody wrote, and a check that compares the target's start with
		// the directory string passes it.
		{
			name: "the unit is written to a directory whose name only starts with /etc/systemd/user",
			code: slices.Replace(slices.Clone(goodWrite), 3, 5,
				`install -o root -g root -m 0644 "${tmp}/`+deckCollectorServiceUnit+`" `+strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/")+"foo/"+deckCollectorServiceUnit+".new",
				`mv -f `+strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/")+"foo/"+deckCollectorServiceUnit+".new "+strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/")+"foo/"+deckCollectorServiceUnit),
			want: strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/") + "foo/" + deckCollectorServiceUnit,
		},
		{
			name: "the unit is written into a directory beside /etc/systemd/user",
			code: slices.Replace(slices.Clone(goodWrite), 3, 5,
				`install -o root -g root -m 0644 "${tmp}/`+deckCollectorServiceUnit+`" `+strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/")+".d/"+deckCollectorServiceUnit+".new",
				`mv -f `+strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/")+".d/"+deckCollectorServiceUnit+".new "+strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/")+".d/"+deckCollectorServiceUnit),
			want: strings.TrimSuffix(deckCollectorUserUnitDirEtc, "/") + ".d/" + deckCollectorServiceUnit,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := perRunCollectorUnitPlacementProblems(tc.code)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("perRunCollectorUnitPlacementProblems reports %v for provisioning that writes the unit where the switch's manager reads it, so the check refuses a correct write", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("perRunCollectorUnitPlacementProblems holds no finding with %q for %s, so the check that rule exists for does not bite (issue #762): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// perRunCollectorUnitPlacementProblems returns what provisioning's lines are missing from writing the collector's
// user unit where the VM user's manager reads the root-owned copy the telemetry switch enables: a command that puts it
// at /etc/systemd/user/dot-agent-deck-collector.service, as provisioning puts the notifier's units there. The VM
// user's own ~/.config/systemd/user is refused: a unit there is the VM user's own file, not provisioning's, so a
// branch's edit of it changes what the VM runs without a re-provisioning, and the root-owned copy is what keeps an
// edit of the template off the running unit (dev/lima.yaml, issue #762).
func perRunCollectorUnitPlacementProblems(lines []string) []string {
	want := deckCollectorUserUnitDirEtc + deckCollectorServiceUnit

	var (
		placed bool
		others []string
	)

	// Every command that writes a file holding the unit's name is looked at, not only the first good one: a template
	// that writes the root-owned copy and also a user-owned one under ~/.config/systemd/user must be a finding (issue
	// #777's comment, point 5). The step's staging file in its temporary directory and the name under
	// /etc/systemd/user the move replaces are the two shapes the write goes through on its way there.
	for _, line := range lines {
		for _, words := range commandWords(line) {
			target := commandFileTarget(words)
			if !strings.Contains(target, deckCollectorServiceUnit) {
				continue
			}

			switch {
			case target == want:
				placed = true
			case strings.HasPrefix(target, deckCollectorUserUnitDirEtc), strings.HasPrefix(target, "${tmp}/"):
			default:
				others = append(others, target)
			}
		}
	}

	var problems []string

	if !placed {
		problems = append(problems, fmt.Sprintf("writes no %s: provisioning is what puts the unit into %s, so a VM created or re-provisioned has it without a hand-written file (PRD #646 M2.1, decision 4, issue #762)",
			want, deckCollectorUserUnitDirEtc))
	}

	if len(others) > 0 {
		problems = append(problems, fmt.Sprintf("writes the unit to %s, beside or instead of %s: the switch enables the root-owned copy in /etc/systemd/user, the one a branch's edit of the template cannot change before the VM is provisioned again, and a unit in the VM user's own directory is the VM user's file (PRD #646 M2.1, decision 4, issue #762)",
			strings.Join(others, ", "), want))
	}

	return problems
}

// TestPerRunCollectorEnvFileWriteChecksBite proves the check on the line that puts the collector's environment file
// where its unit reads it, on provisioning that writes it under another base name or moves it to another path: a
// check that accepted any write of a file named collector.env would pass a unit whose EnvironmentFile= names a file
// provisioning never puts there, and the collector would start with no endpoint at all (issue #762).
func TestPerRunCollectorEnvFileWriteChecksBite(t *testing.T) {
	t.Parallel()

	// The lines dev/lima.yaml's provisioning writes the file with: the heredoc that stages it in the step's temporary
	// directory, the install beside the telemetry switch under the name the move replaces, and the move into place.
	goodWrite := []string{
		`cat >"${tmp}/collector.env" <<'DECKCOLLECTORENV'`,
		"OTEL_EXPORTER_OTLP_ENDPOINT=" + deckCollectorEndpoint,
		"DECKCOLLECTORENV",
		`install -o root -g root -m 0644 "${tmp}/collector.env" ` + deckCollectorEnvPath + ".new",
		`mv -f ` + deckCollectorEnvPath + ".new " + deckCollectorEnvPath,
	}

	cases := []struct {
		name string
		code []string
		want string
	}{
		{
			name: "the lines the template has",
			code: goodWrite,
		},
		{
			name: "the file is moved into place under another path than the unit names",
			code: slices.Replace(slices.Clone(goodWrite), 4, 5,
				`mv -f `+deckCollectorEnvPath+".new /usr/local/lib/shift2eu/telemetry/per-run.env"),
			want: "at " + deckCollectorEnvPath,
		},
		{
			name: "the file is written under another base name",
			code: []string{
				`cat >"${tmp}/per-run.env" <<'DECKCOLLECTORENV'`,
				"OTEL_EXPORTER_OTLP_ENDPOINT=" + deckCollectorEndpoint,
				"DECKCOLLECTORENV",
				`install -o root -g root -m 0644 "${tmp}/per-run.env" /usr/local/lib/shift2eu/telemetry/per-run.env.new`,
				`mv -f /usr/local/lib/shift2eu/telemetry/per-run.env.new ` + deckCollectorEnvPath,
			},
			want: perRunCollectorBaseName(deckCollectorEnvPath),
		},
		{
			name: "no line writes it at all",
			code: []string{"true"},
			want: "at " + deckCollectorEnvPath,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := perRunCollectorEnvFileWriteProblems(tc.code, deckCollectorEnvPath)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("perRunCollectorEnvFileWriteProblems reports %v for provisioning that writes the file where the unit reads it, so the check refuses a correct write", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("perRunCollectorEnvFileWriteProblems holds no finding with %q for %s, so the check that rule exists for does not bite (issue #762): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// perRunCollectorEnvFileWriteProblems returns what provisioning's lines are missing from writing the file the unit
// reads its endpoint from: the heredoc that stages it under the step's own base name, and the command that puts it at
// exactly the path the unit's EnvironmentFile= names - an install, a move, a copy or a redirect. It reports nothing
// when both are there. A file written under another name, or moved to another path, leaves the unit reading a file
// provisioning never writes, so the collector starts with no endpoint and nothing says so (issue #762).
func perRunCollectorEnvFileWriteProblems(lines []string, envPath string) []string {
	base := perRunCollectorBaseName(envPath)

	var problems []string

	if !slices.ContainsFunc(lines, func(line string) bool { return perRunCollectorWritesFile(line, base) }) {
		problems = append(problems, fmt.Sprintf("writes no %s: %s's EnvironmentFile= names it, and provisioning is its only writer, so a VM created or re-provisioned has the endpoint without a hand-written file (PRD #646's Secrets section, M2.1)",
			base, deckCollectorServiceUnit))
	}

	if !slices.ContainsFunc(lines, func(line string) bool { return perRunCollectorWritesFileAt(line, envPath) }) {
		problems = append(problems, fmt.Sprintf("writes no file at %s, the path %s's EnvironmentFile= names: no line installs, moves, copies or redirects anything to that path, so the unit reads a file provisioning never writes (PRD #646 M2.1, decision 8, issue #762)",
			envPath, deckCollectorServiceUnit))
	}

	return problems
}

// perRunCollectorWritesFileAt reports whether one provisioning line puts a file at exactly path: an install, move,
// copy or link whose last argument is path, or a `>path` redirect on the command that writes it.
func perRunCollectorWritesFileAt(line, path string) bool {
	for _, words := range commandWords(line) {
		if commandFileTarget(words) == path {
			return true
		}
	}

	return false
}

// commandFileTarget returns the path one simple command writes or moves a file into, without its quotes, and "" for a
// command that writes no file: the word after a `>` or `>>` redirect, or the last word of install, mv, cp and ln,
// which take their target last. A command of no words writes no file.
func commandFileTarget(words []string) string {
	if len(words) == 0 {
		return ""
	}

	switch strings.Trim(words[0], `"'`) {
	case ">", ">>":
		if len(words) > 1 {
			return strings.Trim(words[1], `"'`)
		}
	case "cat", "tee", "printf", "echo":
		for _, word := range words[1:] {
			if target, ok := strings.CutPrefix(word, ">"); ok {
				return strings.Trim(strings.TrimLeft(target, ">"), `"'`)
			}
		}
	case "install", "mv", "cp", "ln":
		if len(words) > 1 {
			return strings.Trim(words[len(words)-1], `"';`)
		}
	}

	return ""
}

// TestPerRunCollectorUnitChecksBite proves each check of perRunCollectorUnitProblems on a unit that breaks one
// rule: the interval, each forbidden flag, the priority, the restart, the environment file and the install
// target.
func TestPerRunCollectorUnitChecksBite(t *testing.T) {
	t.Parallel()

	const goodUnit = `[Unit]
Description=dot-agent-deck per-run resource collector

[Service]
ExecStart=%h/.local/bin/dot-agent-deck-collector --interval 60
EnvironmentFile=` + deckCollectorEnvPath + `
UnsetEnvironment=OTEL_EXPORTER_OTLP_METRICS_ENDPOINT OTEL_EXPORTER_OTLP_HEADERS OTEL_EXPORTER_OTLP_METRICS_HEADERS OTEL_RESOURCE_ATTRIBUTES OTEL_EXPORTER_OTLP_PROTOCOL OTEL_EXPORTER_OTLP_METRICS_PROTOCOL OTEL_SDK_DISABLED OTEL_METRICS_EXPORTER OTEL_SERVICE_NAME
Nice=10
Restart=on-failure

[Install]
WantedBy=default.target
`

	cases := []struct {
		name string
		unit string
		want string
	}{
		{
			name: "the unit the checks accept",
			unit: goodUnit,
		},
		{
			name: "the collector runs at the default interval",
			unit: strings.Replace(goodUnit, "--interval 60", "--interval 15", 1),
			want: "does not sample every 60 s",
		},
		{
			name: "the unit sends each worktree's path",
			unit: strings.Replace(goodUnit, "--interval 60", "--interval 60 --send-worktree-paths", 1),
			want: "--send-worktree-paths",
		},
		{
			name: "the unit collects every user's processes",
			unit: strings.Replace(goodUnit, "--interval 60", "--interval 60 --all-users", 1),
			want: "--all-users",
		},
		{
			name: "the unit prints its samples instead of sending them",
			unit: strings.Replace(goodUnit, "--interval 60", "--interval 60 --stdout", 1),
			want: "--stdout",
		},
		{
			name: "the unit runs at the agents' priority",
			unit: strings.Replace(goodUnit, "Nice=10\n", "", 1),
			want: "Nice=10",
		},
		{
			name: "the unit is not restarted when the collector dies",
			unit: strings.Replace(goodUnit, "Restart=on-failure\n", "", 1),
			want: "Restart=on-failure",
		},
		{
			name: "the unit reads no environment file",
			unit: strings.Replace(goodUnit, "EnvironmentFile="+deckCollectorEnvPath+"\n", "", 1),
			want: "EnvironmentFile=",
		},
		{
			name: "the unit reads its environment file from the directory the agents' keys live in",
			unit: strings.Replace(goodUnit, "EnvironmentFile="+deckCollectorEnvPath, "EnvironmentFile="+deckCollectorEnvForbiddenDirHome+"/collector.env", 1),
			want: deckCollectorEnvForbiddenDirHome,
		},
		{
			name: "the unit reads its environment file from the directory the Collector's key lives in, as an optional file",
			unit: strings.Replace(goodUnit, "EnvironmentFile="+deckCollectorEnvPath, "EnvironmentFile=-"+deckCollectorEnvForbiddenDirKey+"/collector.env", 1),
			want: deckCollectorEnvForbiddenDirKey,
		},
		{
			name: "the unit leaves the environment it inherits in place",
			unit: strings.Replace(goodUnit, "UnsetEnvironment="+strings.Join(deckCollectorUnsetEnvList(), " ")+"\n", "", 1),
			want: "UnsetEnvironment=",
		},
		{
			name: "the unit unsets the endpoint but not every inherited variable",
			unit: strings.Replace(goodUnit, " OTEL_RESOURCE_ATTRIBUTES", "", 1),
			want: "OTEL_RESOURCE_ATTRIBUTES",
		},
		{
			name: "the unit lets an inherited OTEL_SDK_DISABLED switch the export off",
			unit: strings.Replace(goodUnit, " OTEL_SDK_DISABLED", "", 1),
			want: "OTEL_SDK_DISABLED",
		},
		{
			name: "the unit unsets the metrics headers but not the headers themselves",
			unit: strings.Replace(goodUnit, "OTEL_EXPORTER_OTLP_HEADERS ", "", 1),
			want: "OTEL_EXPORTER_OTLP_HEADERS",
		},
		{
			name: "the unit starts only with a user logged in",
			unit: strings.Replace(goodUnit, "WantedBy=default.target\n", "", 1),
			want: "WantedBy=default.target",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := perRunCollectorUnitProblems(tc.unit)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("perRunCollectorUnitProblems reports %v for a unit that does everything M2.1 and decision 8 ask, so the check refuses a correct unit", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("perRunCollectorUnitProblems holds no finding with %q for %s, so the check that rule exists for does not bite (PRD #646 M2.1 and decision 8): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// TestPerRunCollectorEnvFileChecksBite proves each check of perRunCollectorEnvFileProblems on a file that breaks
// one rule: a second variable, the key under any of its names, and an endpoint that reaches Honeycomb without
// the local Collector.
func TestPerRunCollectorEnvFileChecksBite(t *testing.T) {
	t.Parallel()

	const goodEnvFile = "OTEL_EXPORTER_OTLP_ENDPOINT=" + deckCollectorEndpoint + "\n"

	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "the file the checks accept",
			body: goodEnvFile,
		},
		{
			name: "a second variable",
			body: goodEnvFile + "OTEL_SERVICE_NAME=dot-agent-deck-collector\n",
			want: "OTEL_SERVICE_NAME",
		},
		{
			name: "the headers variable",
			body: goodEnvFile + "OTEL_EXPORTER_OTLP_HEADERS=x-honeycomb-team=placeholder\n",
			want: "OTEL_EXPORTER_OTLP_HEADERS",
		},
		{
			name: "the metrics headers variable",
			body: goodEnvFile + "OTEL_EXPORTER_OTLP_METRICS_HEADERS=x-honeycomb-team=placeholder\n",
			want: "OTEL_EXPORTER_OTLP_METRICS_HEADERS",
		},
		{
			name: "the key itself",
			body: goodEnvFile + "HONEYCOMB_API_KEY=placeholder\n",
			want: "HONEYCOMB",
		},
		{
			name: "the endpoint of Honeycomb instead of the local Collector",
			body: "OTEL_EXPORTER_OTLP_ENDPOINT=https://api.eu1.honeycomb.io\n",
			want: "https://",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := perRunCollectorEnvFileProblems(tc.body)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("perRunCollectorEnvFileProblems reports %v for the endpoint-only file the collector is given, so the check refuses a correct file (PRD #646's Secrets section)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("perRunCollectorEnvFileProblems holds no finding with %q for %s, so the check that rule exists for does not bite (PRD #646's Secrets section, decisions 2 and 5): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// TestLimaProbeWaitsForThePerRunCollector pins that make vm-create fails visibly when the collector did not
// install (PRD #646 M2.2): the probe is what limactl start waits on, so a VM whose collector is missing passes
// provisioning only if the probe never asks for it, and the user unit the switch enables then has no binary.
func TestLimaProbeWaitsForThePerRunCollector(t *testing.T) {
	t.Parallel()

	probe := limaProbeScript(t, readRepoFile(t, limaTemplateRepoPath))

	for _, problem := range perRunCollectorProbeProblems(probe) {
		t.Errorf("%s's probe %s", limaTemplateRepoPath, problem)
	}
}

// TestPerRunCollectorProbeChecksBite proves perRunCollectorProbeProblems on the two forms it accepts and on a
// probe that waits for the deck alone: a check that accepted any probe would pass a template whose VM never gets
// the collector.
func TestPerRunCollectorProbeChecksBite(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		probe []string
		want  string
	}{
		{
			name:  "the probe the check accepts",
			probe: []string{"for bin in go " + deckCollectorBinary + " gh; do", "  true", "done"},
		},
		{
			name:  "the probe checks the collector is executable",
			probe: []string{"for bin in go gh; do", "  true", "done", `test -x "$HOME/` + deckCollectorInstalledBinDir + `/` + deckCollectorBinary + `"`},
		},
		{
			name:  "the probe waits for the deck but not for its collector",
			probe: []string{"for bin in go dot-agent-deck gh; do", "  true", "done"},
			want:  "waits for no " + deckCollectorBinary,
		},
		{
			name:  "the probe checks another file is executable",
			probe: []string{"for bin in go gh; do", "  true", "done", `test -x "$HOME/.local/bin/dot-agent-deck"`},
			want:  "waits for no " + deckCollectorBinary,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := perRunCollectorProbeProblems(tc.probe)

			switch {
			case tc.want == "" && len(problems) > 0:
				t.Errorf("perRunCollectorProbeProblems reports %v for a probe that waits for the collector, so the check refuses a correct probe (PRD #646 M2.2)", problems)
			case tc.want != "" && !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.want) }):
				t.Errorf("perRunCollectorProbeProblems holds no finding with %q for %s, so the check that rule exists for does not bite (PRD #646 M2.2): %v",
					tc.want, tc.name, problems)
			}
		})
	}
}

// perRunCollectorProbeProblems returns what dev/lima.yaml's probe is missing to wait for the per-run resource
// collector: the binary in the loop that waits for every tool, or a line that checks it is executable. It reports
// nothing when the probe waits for it.
func perRunCollectorProbeProblems(probe []string) []string {
	for _, line := range probe {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "for bin in "); ok && strings.Contains(rest, deckCollectorBinary) {
			return nil
		}

		for _, words := range commandWords(line) {
			if len(words) == 3 && words[0] == "test" && words[1] == "-x" && strings.Contains(words[2], deckCollectorBinary) {
				return nil
			}
		}
	}

	return []string{fmt.Sprintf("waits for no %s: the loop that waits for the tools names none of it, and no `test -x` line checks ~/%s/%s, so a VM whose collector did not install passes the probe and make vm-create reports success while the switch then enables a unit whose binary is missing (PRD #646 M2.2)",
		deckCollectorBinary, deckCollectorInstalledBinDir, deckCollectorBinary)}
}

// versionGuardProblems returns what a guard that does compare one binary's installed version with the deck's pin is
// missing from comparing it exactly, and nothing when it is one of the two exact forms: `grep -qxF` of the whole
// version line, or a test of the whole `--version` output against that line. Anything looser is not exact: the
// binary prints "<name> <version>", so an installed 0.51.50 satisfies a substring or regexp match for a pin of
// 0.51.5 and provisioning skips the reinstall the pin exists for (PRD #646 M2.2, issue #761).
func versionGuardProblems(install deckReleaseInstall, line string) []string {
	if versionShellGuard(install).MatchString(line) {
		return nil
	}

	guard := versionGrep.FindStringSubmatch(line)
	if guard == nil || strings.Trim(guard[2], `"'`) != install.versionLine {
		return []string{fmt.Sprintf("the line that decides whether to (re)install %s, %q, compares its version with %s in no form this test can call exact: it has to grep the whole version line as a fixed string (`grep -qxF %q`) or test the whole `--version` output against it (`[ \"$(... --version)\" = %q ]`), or an installed 0.51.50 satisfies a pin of 0.51.5 and the reinstall is skipped (PRD #646 M2.2, issue #761)",
			install.name, line, install.versionMatch, install.versionLine, install.versionLine)}
	}

	flags := guard[1]

	var problems []string

	if !strings.Contains(flags, "x") {
		problems = append(problems, fmt.Sprintf("compares the installed version of %s with %s without matching the whole line (-x), so an installed 0.51.50 passes for the pin 0.51.5 and provisioning skips the reinstall %s needs (PRD #646 M2.2, issue #761)",
			install.name, install.versionMatch, install.name))
	}

	if !strings.Contains(flags, "F") {
		problems = append(problems, fmt.Sprintf("compares the installed version of %s with %s as a regular expression (-F is missing), so a version holding a regexp metacharacter matches a line it does not name (PRD #646 M2.2, issue #761)",
			install.name, install.versionMatch))
	}

	return problems
}

// perRunCollectorUnsetNames returns the variable names the unit's UnsetEnvironment= lines hold, in the order they
// name them.
func perRunCollectorUnsetNames(lines []string) []string {
	var names []string

	for _, line := range lines {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "UnsetEnvironment=")
		if !ok {
			continue
		}

		for _, name := range strings.Fields(value) {
			names = append(names, strings.Trim(name, `"'`))
		}
	}

	return names
}

// installProblems returns what the provisioning's code is missing from the install of one of the deck release's
// binaries into ~/.local/bin (M2.2, issue #761): the guard that asks the installed binary for its version and
// compares the whole line with the deck's pin, the download of the release's asset and its checksums.txt from that
// same pin, the SHA-256 check before the install, and the install itself into ~/.local/bin with the execute bit.
// It reports nothing when the install holds all of it.
func installProblems(install deckReleaseInstall, code string) []string {
	lines := strings.Split(code, "\n")

	guard := installGuard(lines, install)
	if guard < 0 {
		return []string{fmt.Sprintf("no line runs `%s --version` to decide whether the installed copy is the pinned release, so a VM whose copy is missing or older never gets one (PRD #646 M2.2, issue #761)",
			install.name)}
	}

	var problems []string

	if !strings.Contains(lines[guard], install.versionMatch) {
		problems = append(problems, fmt.Sprintf("the line that decides whether to (re)install %s, %q, does not compare its version with %s - the deck's own pin - so a copy left on an older release when the deck moved is never replaced (PRD #646 M2.2, issue #761)",
			install.name, strings.TrimSpace(lines[guard]), install.versionMatch))
	} else {
		problems = append(problems, versionGuardProblems(install, strings.TrimSpace(lines[guard]))...)
	}

	installLine := -1

	for i := guard + 1; i < len(lines); i++ {
		if installInstallsHere(install, lines[i]) {
			installLine = i

			break
		}
	}

	if installLine < 0 {
		return append(problems, fmt.Sprintf("no line installs %s into ~/%s/%s, the directory `dot-agent-deck upgrade` replaces it in, so an upgrade of the deck leaves it behind (PRD #646 M2.2, issue #761)",
			install.name, deckCollectorInstalledBinDir, install.name))
	}

	block := lines[guard : installLine+1]

	problems = append(problems, installDownloadProblems(install, block)...)

	if line := strings.TrimSpace(lines[installLine]); !strings.Contains(line, "0755") {
		problems = append(problems, fmt.Sprintf("the install line %q installs %s without `-m 0755`: the file is run, so it has to be executable (PRD #646 M2.2, issue #761)",
			line, install.name))
	}

	return problems
}

// installGuard returns the index of the provisioning line that asks one of the release's binaries for its version,
// and -1 when the code holds none.
func installGuard(lines []string, install deckReleaseInstall) int {
	return slices.IndexFunc(lines, func(line string) bool {
		return install.names(line) && strings.Contains(line, "--version")
	})
}

// installInstallsHere reports whether one provisioning line installs one of the release's binaries into
// ~/.local/bin, where the deck lives and its upgrade replaces both of them.
func installInstallsHere(install deckReleaseInstall, line string) bool {
	return strings.Contains(line, "install ") &&
		install.names(line) &&
		strings.Contains(line, deckCollectorInstalledBinDir)
}

// installDownloadProblems returns what the guard-to-install block of one binary's step is missing from its download
// and its check: the release's URL on the deck's pin, the per-architecture asset, the release's checksums.txt and
// the SHA-256 check of the asset before it is installed.
func installDownloadProblems(install deckReleaseInstall, block []string) []string {
	var problems []string

	if !slices.ContainsFunc(block, func(line string) bool { return strings.Contains(line, deckCollectorReleaseBase) }) {
		problems = append(problems, fmt.Sprintf("no line downloads it from %q: %s is an asset of the deck's own release, so any other version expression lets a Renovate bump move the deck and leave it behind (PRD #646 M2.2, issue #761, decision 11)",
			deckCollectorReleaseBase, install.name))
	}

	if !slices.ContainsFunc(block, func(line string) bool { return strings.Contains(line, install.asset) }) {
		problems = append(problems, fmt.Sprintf("no line names the release's per-architecture asset, %s${arch}, which is what the release's checksums.txt lists (PRD #646 M2.2, issue #761)",
			install.asset))
	}

	checksums := slices.IndexFunc(block, func(line string) bool {
		return strings.Contains(line, "checksums.txt") && strings.Contains(line, "curl")
	})
	if checksums < 0 {
		problems = append(problems, fmt.Sprintf("no line downloads the release's checksums.txt, so nothing checks %s against the release's checksums.txt: the file comes from the same release, so it guards integrity, not authenticity (PRD #646 M2.2, issue #761)",
			install.name))
	}

	check := slices.IndexFunc(block, func(line string) bool {
		return strings.Contains(line, "checksums.txt") && strings.Contains(line, "sha256sum") && strings.Contains(line, "--strict")
	})
	if check < 0 {
		problems = append(problems, fmt.Sprintf("no line runs `sha256sum --check --strict` on the release's checksums.txt, the check the deck's own binary is installed after, so an unverified %s is installed (PRD #646 M2.2, ADR 0017, issue #761)",
			install.name))
	} else if checksums >= 0 && check < checksums {
		problems = append(problems, "the checksum check runs before checksums.txt is downloaded, so it checks nothing (PRD #646 M2.2, ADR 0017)")
	}

	return problems
}

// perRunCollectorUnit returns the text of the systemd user unit that runs the per-run resource collector, as
// dev/lima.yaml writes it into the VM (a heredoc body, or a repository file it embeds byte for byte), and
// whether the template holds one.
func perRunCollectorUnit(t *testing.T, template string) (string, bool) {
	t.Helper()

	for _, body := range limaHereDocumentBodies(t, template) {
		if !strings.Contains(body, "[Service]") || !strings.Contains(body, "ExecStart=") {
			continue
		}

		if !strings.Contains(body, deckCollectorBinary) {
			continue
		}

		return body, true
	}

	return "", false
}

// perRunCollectorEnvPath returns the value of the unit's EnvironmentFile= line, without its quotes, and "" when
// the unit names none.
func perRunCollectorEnvPath(unit string) string {
	for _, line := range strings.Split(unit, "\n") {
		line = strings.TrimSpace(line)

		if value, ok := strings.CutPrefix(line, "EnvironmentFile="); ok {
			return strings.Trim(value, `"'`)
		}
	}

	return ""
}

// perRunCollectorBaseName returns the last element of a file path, so a unit's EnvironmentFile=%h/... and the
// line provisioning writes that file with can be compared.
func perRunCollectorBaseName(path string) string {
	return path[strings.LastIndex(path, "/")+1:]
}

// perRunCollectorEnvFile returns the body of the environment file the per-run collector's unit reads, and whether
// the template writes one: the one heredoc whose every line is blank, a comment or a NAME=value assignment, and
// whose names hold the endpoint.
func perRunCollectorEnvFile(t *testing.T, template string) (string, bool) {
	t.Helper()

	for _, body := range limaHereDocumentBodies(t, template) {
		names, ok := perRunCollectorEnvNames(body)
		if !ok || !slices.Contains(names, "OTEL_EXPORTER_OTLP_ENDPOINT") {
			continue
		}

		return body, true
	}

	return "", false
}

// perRunCollectorEnvNames returns the names a body assigns, and whether the body has the shape of an environment
// file: every line of it is blank, a comment or a NAME=value assignment.
func perRunCollectorEnvNames(body string) ([]string, bool) {
	var names []string

	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		name, _, ok := strings.Cut(line, "=")
		if !ok || name == "" || strings.ContainsAny(name, " \t\"'$") {
			return nil, false
		}

		names = append(names, name)
	}

	return names, true
}

// perRunCollectorEnvValue returns the value one variable of an environment file's body is set to, without its
// quotes, and "" when the body sets it not.
func perRunCollectorEnvValue(body, name string) string {
	for _, line := range strings.Split(body, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), name+"="); ok {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}

	return ""
}

// perRunCollectorUnitProblems returns what a systemd user unit of the per-run resource collector is missing from
// PRD #646's M2.1 and decision 8, and every flag and variable it may not hold. It reports nothing for a unit that
// samples every 60 s, at a lower priority, restarts on failure, reads its endpoint file and starts with the
// user's manager.
func perRunCollectorUnitProblems(unit string) []string {
	lines := strings.Split(unit, "\n")

	var problems []string

	execStart := ""

	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "ExecStart=") && strings.Contains(trimmed, deckCollectorBinary) {
			execStart = trimmed

			break
		}
	}

	switch {
	case execStart == "":
		problems = append(problems, fmt.Sprintf("holds no ExecStart= running %s, so the unit starts nothing", deckCollectorBinary))
	case !strings.Contains(execStart, "--interval 60") && !strings.Contains(execStart, "--interval=60"):
		problems = append(problems, fmt.Sprintf("runs %q, which does not sample every 60 s: decision 8 fixed the interval at 60 s, one sample a minute rather than the default's four, and the questions are about runs that last hours",
			execStart))
	}

	for _, flag := range deckCollectorForbiddenFlags {
		if slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, flag) }) {
			problems = append(problems, fmt.Sprintf("names %s, so it would send more than PRD #646's Privacy table allows: each worktree's path holds the maintainer's user name, every user's processes come with their numeric user id, and a sample in the journal is a sample nobody asked for (M2.1)",
				flag))
		}
	}

	if unset := perRunCollectorUnsetNames(lines); len(unset) == 0 {
		problems = append(problems, fmt.Sprintf("holds no UnsetEnvironment= line: the unit inherits the VM user manager's environment, and anything it holds under %s overrides the endpoint-only environment file the collector reads (PRD #646 M2.1 and its Secrets section)",
			strings.Join(deckCollectorUnsetEnvList(), ", ")))
	} else {
		for _, env := range deckCollectorUnsetEnvNames {
			if !slices.Contains(unset, env.name) {
				problems = append(problems, fmt.Sprintf("names no %s in its UnsetEnvironment= line: %s (decision 4)",
					env.name, env.why))
			}
		}
	}

	for _, want := range []struct{ setting, why string }{
		{setting: "Nice=10", why: "the collector gives way to the agents when the VM is busy"},
		{setting: "Restart=on-failure", why: "a collector that dies is started again, so the figures do not stop silently"},
		{setting: "EnvironmentFile=", why: "it reads its endpoint from the file whose only variable the endpoint is"},
		{setting: "WantedBy=default.target", why: "a user unit is enabled through the user's default target, which is what the switch's `systemctl --user enable` marks"},
	} {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), want.setting) }) {
			problems = append(problems, fmt.Sprintf("holds no %s line: %s (decision 8, M2.1)", want.setting, want.why))
		}
	}

	// The file holds the local Collector's endpoint and nothing else, so it is no secret: it belongs beside the
	// telemetry switch, not in a directory that holds the agents' keys or the Collector's ingest key, where a
	// collector.env reads like a key file and a maintainer's copy of one would be mistaken for it (PRD #646's Secrets
	// section, decision 5).
	envPath := strings.TrimPrefix(perRunCollectorEnvPath(unit), "-")

	for _, dir := range []string{deckCollectorEnvForbiddenDirHome, deckCollectorEnvForbiddenDirKey} {
		if envPath != dir && !strings.HasPrefix(envPath, dir+"/") {
			continue
		}

		problems = append(problems, fmt.Sprintf("names EnvironmentFile=%s, under %s, a directory that holds secrets: the collector's environment file holds the local Collector's endpoint alone, so it is no secret and has to live beside the telemetry switch, outside the directories the keys are in (PRD #646's Secrets section, decision 5)",
			envPath, dir))
	}

	return problems
}

// perRunCollectorEnvFileProblems returns what the per-run collector's environment file holds that it may not, and
// what it is missing: one variable, the local Collector's endpoint, and no name of the key, no header and no
// address that reaches Honeycomb without the local Collector.
func perRunCollectorEnvFileProblems(body string) []string {
	names, ok := perRunCollectorEnvNames(body)
	if !ok {
		return []string{"is no environment file: every line of it has to be blank, a comment or a NAME=value assignment"}
	}

	var problems []string

	if len(names) != 1 || names[0] != "OTEL_EXPORTER_OTLP_ENDPOINT" {
		problems = append(problems, fmt.Sprintf("sets %s, and the collector's file sets OTEL_EXPORTER_OTLP_ENDPOINT alone: it sends through the local Collector, which holds the key, so its own file needs no other variable (PRD #646's Secrets section)",
			strings.Join(names, ", ")))
	}

	if value := perRunCollectorEnvValue(body, "OTEL_EXPORTER_OTLP_ENDPOINT"); value != deckCollectorEndpoint {
		problems = append(problems, fmt.Sprintf("sets OTEL_EXPORTER_OTLP_ENDPOINT=%q, want %q: the per-run collector sends to the local Collector, which trims what it forwards and holds the key (PRD #646's Secrets section, decision 2)",
			value, deckCollectorEndpoint))
	}

	for _, forbidden := range deckCollectorForbiddenEnvNames {
		if strings.Contains(strings.ToUpper(body), strings.ToUpper(forbidden)) {
			problems = append(problems, fmt.Sprintf("names %s: the per-run collector needs no key and no header, because the local Collector is what holds them, and a file the VM user can read must not carry either (PRD #646's Secrets section, decisions 2 and 5)",
				forbidden))
		}
	}

	if strings.Contains(body, "https://") {
		problems = append(problems, fmt.Sprintf("names an https:// address: it sends to the local Collector at %s, and an endpoint of its own would spend the key without the trim (PRD #646 decisions 2 and 9)",
			deckCollectorEndpoint))
	}

	return problems
}

// perRunCollectorWritesFile reports whether one provisioning line writes the file a unit's EnvironmentFile=
// names, so provisioning - not the maintainer's hand - puts it on the VM.
func perRunCollectorWritesFile(line, base string) bool {
	if base == "" || !strings.Contains(line, base) || strings.HasPrefix(line, "EnvironmentFile=") {
		return false
	}

	for _, verb := range []string{"install ", "cat >", "tee ", "printf ", "echo ", ">"} {
		if strings.Contains(line, verb) {
			return true
		}
	}

	return false
}
