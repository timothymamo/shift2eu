// Pins issue #942: every SHA-256 the repository pins in its workflows and in dev/ is read by exactly one
// Renovate customManager, beside the version it belongs to, so a digest that moves is a digest Renovate
// moves with its version, and a digest no rule reads is caught here rather than going stale unnoticed.
//
// The pins are derived from the files, never from a list in this test: every run of 64 hexadecimal digits
// in .github/workflows/*.y{a,}ml and dev/*.sh is classified by the form it has in the file, and a value
// that falls in no class fails the test, naming file and line, rather than being skipped silently. The
// three forms the repository pins (CLAUDE.md rule 7):
//
//   - A GitHub release asset's digest: bare digits, on the line below a `# renovate: datasource=
//     github-release-attachments depName=... digestVersion=...` comment, which names the version. The
//     manager that reads the workflows' and infra/tofu.yaml's digests, and the one that reads dev/
//     actionlint.sh's and dev/gitleaks.sh's second matchString, must capture it as currentDigest and the
//     digestVersion as currentValue.
//   - A container image's digest: the digits written after the image's tag, as `@sha256:<them>`, under a
//     `# renovate: datasource=docker ...` comment. The manager that reads annotated versions must capture
//     the digest as currentDigest and the tag beside it as currentValue.
//   - A .deb download's digest: bare digits assigned to a `*_DEB_SHA256` variable whose comment names the
//     Packages index the .deb is in. It is no release asset, so Renovate cannot update it: no manager may
//     capture it as currentDigest, and the deb manager (datasource deb) must instead capture the version
//     beside it, the `*_VERSION` variable, as currentValue. The rule that replaces the digest by hand when
//     the version moves is a packageRule's prBodyNotes in .github/renovate.json5.
//
// Reading Renovate's regular expressions: a customManager's matchStrings are JavaScript regular
// expressions, compiled here with Go's regexp without a rewrite. The one difference in spelling, the named
// group `(?<name>...)`, Go's regexp reads too (since Go 1.22), and the expressions the configuration holds
// use nothing else RE2 lacks. A manager's managerFilePatterns are read as Renovate reads them: a pattern
// wrapped in slashes is a regular expression against the slash-separated path from the repository root, and
// any other is a glob (renovateManagerScans, aireviewrenovate_test.go). No customManager sets
// matchStringsStrategy, so Renovate's default, "any", applies: every matchString is tried on its own and
// each of its matches is a candidate update, which is what this test counts. The real-repository case fails
// when a manager gains such a strategy instead of reading it.
//
// A match captures a pin when it starts at the `# renovate:` comment the pin sits under and fills the group
// as that pin's digest or version. The offset matters: the scheduled audit pins age's and gitleaks's digest
// in two jobs, with the same digits, so each copy must have its own annotation and its own match, which a
// count by value alone could not tell apart.
//
// The configuration is read through the JSON5 tokenizer, the value parser and the customManager helpers of
// aireviewrenovate_test.go, as renovatecaddy_test.go, renovategotoolchain_test.go and
// renovateopentofu_test.go do: they are the package's one reader of the configuration Renovate parses.
package lint_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// digestPinGlobs are the files this test derives the pinned SHA-256s from: the workflows, where ci.yml's,
// release.yml's and the scheduled audit's pins live, and the two dev/ scripts make lint-core runs
// (docs/adr/0057). The container image pins of mk/shift2eu.mk and infra/site/container.tf have their own
// tests (renovatemakedev_test.go, renovatecaddy_test.go): this one covers the files whose digests sit
// beside a version of their own.
var digestPinGlobs = []string{
	".github/workflows/*.yaml",
	".github/workflows/*.yml",
	"dev/*.sh",
}

// sha256Digest finds a SHA-256 written as 64 hexadecimal digits, the form every pin has. The word
// boundaries keep a longer run of digits out (a SHA-512 is 128 of them), and either case is matched, so an
// upper-case digest is classified and refused rather than skipped.
var sha256Digest = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)

const (
	// renovateComment starts an annotation: the comment a customManager's matchString begins at.
	renovateComment = "# renovate:"

	// releaseAssetDatasource is the datasource the annotation above a GitHub release asset's digest names.
	releaseAssetDatasource = "github-release-attachments"

	// dockerDatasource is the datasource the annotation above a container image's digest names.
	dockerDatasource = "docker"

	// dockerDigestPrefix precedes the digits of a container image's digest, after the image's tag.
	dockerDigestPrefix = "sha256:"

	// debDigestSuffix ends the name of a variable holding the SHA-256 of a .deb download.
	debDigestSuffix = "_DEB_SHA256"

	// debVersionSuffix ends the name of the variable holding the version that digest belongs to.
	debVersionSuffix = "_VERSION"

	// debIndexComment is the word a .deb digest's comment names the index the download comes from.
	debIndexComment = "Packages"
)

// digestVersionAssignment reads the release an asset's digest belongs to from its annotation.
var digestVersionAssignment = regexp.MustCompile(`\bdigestVersion=(\S+)`)

// dockerTagBeforeDigest captures the tag a container image's digest follows: the value's tail, so an
// `image=<name>:<tag>` form as setup-buildx-action's driver-opts holds it works too.
var dockerTagBeforeDigest = regexp.MustCompile(`([A-Za-z0-9._+-]+)@sha256:[0-9a-fA-F]{64}`)

// digestAssignment reads a YAML `NAME: value` or a shell `NAME=value` / `NAME:=value` line, the forms the
// pins are written in, and keeps the name and the value.
var digestAssignment = regexp.MustCompile(`^[ \t]*([A-Za-z_][A-Za-z0-9_]*)[ \t]*(?::=|:|=)[ \t]*(.*)$`)

// digestPinKind is the class a pinned SHA-256 falls in, which decides how Renovate must read it.
type digestPinKind int

const (
	// digestPinReleaseAsset is a GitHub release asset's SHA-256, on the line below its annotation.
	digestPinReleaseAsset digestPinKind = iota

	// digestPinDocker is a container image's digest, written after the image's tag.
	digestPinDocker

	// digestPinDeb is a .deb download's SHA-256, which no manager may read as a digest.
	digestPinDeb
)

// String returns the class as a prose reader of a finding reads it.
func (k digestPinKind) String() string {
	switch k {
	case digestPinReleaseAsset:
		return "GitHub release asset's digest"
	case digestPinDocker:
		return "container image's digest"
	default:
		return ".deb download's digest"
	}
}

// digestFile is one file the test derives pins from: its path from the repository root, its text, its
// lines and where each line starts, so a match's byte offset names the line it is on.
type digestFile struct {
	rel   string
	src   string
	lines []string
	start []int
}

// newDigestFile splits a file into the lines the test reads, with each line's byte offset.
func newDigestFile(rel, src string) digestFile {
	lines := strings.Split(src, "\n")
	start := make([]int, len(lines))

	offset := 0

	for i, line := range lines {
		start[i] = offset
		offset += len(line) + 1
	}

	return digestFile{rel: rel, src: src, lines: lines, start: start}
}

// annotationAt returns the byte offset of the "#" that starts line i's `# renovate:` comment, and -1 when
// that line is no annotation. That offset is where a customManager's match starts to read the pin below it.
func (f digestFile) annotationAt(i int) int {
	if i < 0 || i >= len(f.lines) {
		return -1
	}

	line := f.lines[i]

	trimmed := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trimmed, renovateComment) {
		return -1
	}

	return f.start[i] + len(line) - len(trimmed)
}

// commentAbove returns the comment lines directly above line i: how a .deb digest's line names the Packages
// index its download is in.
func (f digestFile) commentAbove(i int) string {
	var block []string

	for j := i - 1; j >= 0; j-- {
		line := strings.TrimSpace(f.lines[j])
		if !strings.HasPrefix(line, "#") {
			break
		}

		block = append(block, line)
	}

	return strings.Join(block, "\n")
}

// digestAssignmentAt returns the name and the value of a line's assignment, and false when the line holds
// none.
func digestAssignmentAt(line string) (name, value string, ok bool) {
	match := digestAssignment.FindStringSubmatch(line)
	if match == nil {
		return "", "", false
	}

	return match[1], strings.Trim(strings.TrimSpace(match[2]), `"'`), true
}

// annotationNamesDatasource reports whether an annotation names datasource=<name>, the datasource Renovate
// looks the pin up in.
func annotationNamesDatasource(annotation, name string) bool {
	for _, field := range strings.Fields(annotation) {
		if field == "datasource="+name {
			return true
		}
	}

	return false
}

// digestPin is one SHA-256 a file pins: the text a customManager match must capture as currentDigest, the
// version beside it, and where the two sit.
type digestPin struct {
	file    string
	line    int // the line the digest is on, 1-based
	kind    digestPinKind
	digest  string // what a match captures as currentDigest: the 64 digits, or sha256:<them>
	version string // the digestVersion the annotation names, the image's tag, or the .deb's version
	at      int    // byte offset of the annotation the pin sits under, -1 when it has none
	// annotation is the text of the comment the pin sits under, empty when it has none.
	annotation string
	// versionAt is the byte offset of the annotation above the version line beside a .deb digest, -1
	// otherwise: the deb manager reads the version's update from there.
	versionAt int
	// versionVar is the variable a .deb digest's version is read from, empty for the other two classes.
	versionVar string
}

// digestPins returns every SHA-256 the file pins, classified, with a finding for each that falls in no class
// or misses a text beside it: an annotation naming no digestVersion, a .deb digest whose version line is
// missing.
func (f digestFile) digestPins() ([]digestPin, []string) {
	var pins []digestPin

	var findings []string

	for i, line := range f.lines {
		for _, at := range sha256Digest.FindAllStringIndex(line, -1) {
			pin, finding := f.classifyPin(i, line, at[0])
			if finding != "" {
				findings = append(findings, finding)

				continue
			}

			pins = append(pins, pin)
		}
	}

	return pins, findings
}

// classifyPin classifies the SHA-256 that starts at column col of line i, and returns either the pin or the
// finding that says why the value is no pin this test reads.
func (f digestFile) classifyPin(i int, line string, col int) (digestPin, string) {
	digits := line[col : col+64]
	above := f.annotationAt(i - 1)

	annotation := ""
	if above >= 0 {
		annotation = f.lines[i-1]
	}

	// A container image's digest follows the image's tag: "@sha256:<digits>".
	if col >= len("@"+dockerDigestPrefix) && line[col-len("@"+dockerDigestPrefix):col] == "@"+dockerDigestPrefix {
		pin := digestPin{
			file:       f.rel,
			line:       i + 1,
			kind:       digestPinDocker,
			digest:     dockerDigestPrefix + digits,
			at:         above,
			annotation: annotation,
		}

		if tag := dockerTagBeforeDigest.FindStringSubmatch(line); tag != nil {
			pin.version = tag[1]
		}

		return pin, ""
	}

	name, _, _ := digestAssignmentAt(line)

	// A GitHub release asset's digest sits under the annotation that names its release.
	if above >= 0 && annotationNamesDatasource(annotation, releaseAssetDatasource) {
		pin := digestPin{file: f.rel, line: i + 1, kind: digestPinReleaseAsset, digest: digits, at: above, annotation: annotation}

		version := digestVersionAssignment.FindStringSubmatch(annotation)
		if version == nil {
			return digestPin{}, fmt.Sprintf("%s:%d: the annotation above the SHA-256 %s names no digestVersion, so nothing says which release the digest is of and Renovate cannot look up the asset it replaces (CLAUDE.md rule 7, issue #942)",
				f.rel, i+1, digits)
		}

		pin.version = version[1]

		return pin, ""
	}

	// A .deb download's digest is no release asset: its name says so, and its comment names the index the
	// download is in.
	if strings.HasSuffix(name, debDigestSuffix) && strings.Contains(f.commentAbove(i), debIndexComment) {
		return f.debPin(i, digits, name)
	}

	return digestPin{}, fmt.Sprintf("%s:%d: the SHA-256 %s is no pin this test reads: it is neither a GitHub release asset's (no %q annotation naming %s above it), nor a container image's (no %q before it), nor a .deb download's (no %s variable name under a comment naming a %s index); a pin with no class is one this test cannot check, so the class is either added here or the value is no pin (CLAUDE.md rule 7, issue #942)",
		f.rel, i+1, digits, renovateComment, releaseAssetDatasource, "@"+dockerDigestPrefix, debDigestSuffix, debIndexComment)
}

// debPin reads the .deb digest on line i: the version variable beside it and the annotation the deb manager
// reads that version's update from.
func (f digestFile) debPin(i int, digits, name string) (digestPin, string) {
	versionVar := strings.TrimSuffix(name, debDigestSuffix) + debVersionSuffix

	pin := digestPin{file: f.rel, line: i + 1, kind: digestPinDeb, digest: digits, at: -1, versionVar: versionVar}

	for j, line := range f.lines {
		other, value, ok := digestAssignmentAt(line)
		if !ok || other != versionVar {
			continue
		}

		pin.version = value
		pin.versionAt = f.annotationAt(j - 1)

		return pin, ""
	}

	return digestPin{}, fmt.Sprintf("%s:%d: the .deb digest %s belongs to %s, and the file holds no %s line to read the version beside it from: the digest is replaced by hand when that version moves, so without the version beside it nothing says when (CLAUDE.md rule 7, issue #942)",
		f.rel, i+1, digits, name, versionVar)
}

// digestCapture is one match of a customManager's matchString over a file: where it starts and what it
// captures as the version and the digest.
type digestCapture struct {
	manager   string
	start     int
	version   string
	digest    string
	hasDigest bool
}

// digestCaptures returns every match of every matchString of every customManager that scans the file.
func (f digestFile) digestCaptures(t *testing.T, managers []renovateManager) []digestCapture {
	t.Helper()

	var captures []digestCapture

	for _, manager := range managers {
		if !renovateManagerScans(t, manager, f.rel) {
			continue
		}

		for _, expr := range manager.matchStrings {
			re := compileRenovateRegexp(t, manager, expr)

			versionIndex := re.SubexpIndex("currentValue")
			digestIndex := re.SubexpIndex("currentDigest")

			for _, match := range re.FindAllStringSubmatchIndex(f.src, -1) {
				capture := digestCapture{manager: manager.description, start: match[0]}

				if versionIndex >= 0 {
					if at := 2 * versionIndex; at+1 < len(match) && match[at] >= 0 {
						capture.version = f.src[match[at]:match[at+1]]
					}
				}

				if digestIndex >= 0 {
					if at := 2 * digestIndex; at+1 < len(match) && match[at] >= 0 {
						capture.digest = f.src[match[at]:match[at+1]]
						capture.hasDigest = true
					}
				}

				captures = append(captures, capture)
			}
		}
	}

	return captures
}

// digestPinAudit classifies every SHA-256 the files pin and checks that Renovate reads each as its class
// requires: a release asset's or a container image's digest is captured as currentDigest by exactly one
// customManager match, which captures the version beside it as currentValue, and a .deb digest is captured
// by none while the version beside it is captured once. It returns the pins it found and one finding per
// pin that disagrees.
func digestPinAudit(t *testing.T, managers []renovateManager, files map[string]string) ([]digestPin, []string) {
	t.Helper()

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}

	sort.Strings(names)

	var pins []digestPin

	var findings []string

	for _, name := range names {
		file := newDigestFile(name, files[name])

		filePins, fileFindings := file.digestPins()
		pins = append(pins, filePins...)
		findings = append(findings, fileFindings...)

		captures := file.digestCaptures(t, managers)

		for _, pin := range filePins {
			findings = append(findings, pin.digestFindings(captures)...)
		}
	}

	sort.Strings(findings)

	return pins, findings
}

// digestFindings returns what disagrees with the class of the pin, and nothing when Renovate reads it as
// that class requires.
func (p digestPin) digestFindings(captures []digestCapture) []string {
	if p.kind == digestPinDeb {
		return p.debFindings(captures)
	}

	if p.at < 0 {
		return []string{fmt.Sprintf("%s:%d: the %s %s has no %q annotation on the line above it, so no customManager reads it and no bump of the version beside it moves the digest (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.kind, p.digest, renovateComment)}
	}

	if p.kind == digestPinDocker && !annotationNamesDatasource(p.annotation, dockerDatasource) {
		return []string{fmt.Sprintf("%s:%d: the annotation above the container image's digest %s is %q, which names no %s: Renovate looks the image up in another datasource, so it proposes no tag that belongs to it (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.digest, strings.TrimSpace(p.annotation), dockerDatasource)}
	}

	var readers []digestCapture

	for _, capture := range captures {
		if capture.hasDigest && capture.digest == p.digest && capture.start == p.at {
			readers = append(readers, capture)
		}
	}

	switch len(readers) {
	case 0:
		return []string{fmt.Sprintf("%s:%d: no customManager that scans %s captures the %s %s under its annotation as currentDigest, so Renovate never bumps it: a matchString that reads the %s annotation above it must capture the digest as currentDigest and the version beside it as currentValue (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.file, p.kind, p.digest, p.annotation)}
	case 1:
		if readers[0].version == p.version {
			return nil
		}

		return []string{fmt.Sprintf("%s:%d: the customManager described %q captures the %s %s as currentDigest but reads the version beside it as %q, want %q: a bump would move the digest away from the version it belongs to (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, readers[0].manager, p.kind, p.digest, readers[0].version, p.version)}
	default:
		return []string{fmt.Sprintf("%s:%d: %d customManager matches capture the %s %s as currentDigest (%s), want exactly one: two rules that read one pin bump the same text twice (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, len(readers), p.kind, p.digest, digestManagerNames(readers))}
	}
}

// debFindings returns what disagrees with a .deb digest's class: no manager may read the digest itself, and
// the version beside it must be read exactly once.
func (p digestPin) debFindings(captures []digestCapture) []string {
	var findings []string

	for _, capture := range captures {
		if !capture.hasDigest || capture.digest != p.digest {
			continue
		}

		findings = append(findings, fmt.Sprintf("%s:%d: the customManager described %q captures the .deb digest %s as currentDigest: a .deb is no GitHub release asset, so Renovate cannot update this digest, and the rule that replaces it by hand is the deb datasource's packageRule in %s, whose prBodyNotes say how (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, capture.manager, p.digest, renovateConfigPath))
	}

	if p.versionAt < 0 {
		return append(findings, fmt.Sprintf("%s:%d: the %s line beside the .deb digest %s has no %q annotation above it, so no customManager bumps the version and the digest beside it goes stale without a sound (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.versionVar, p.digest, renovateComment))
	}

	var readers []digestCapture

	for _, capture := range captures {
		if capture.start == p.versionAt && capture.version == p.version {
			readers = append(readers, capture)
		}
	}

	switch len(readers) {
	case 0:
		findings = append(findings, fmt.Sprintf("%s:%d: no customManager captures the version beside the .deb digest %s, %s (%s), as currentValue, so nothing bumps the version and the digest beside it is never replaced (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.digest, p.versionVar, p.version))
	case 1:
	default:
		findings = append(findings, fmt.Sprintf("%s:%d: %d customManager matches capture the version beside the .deb digest %s, %s, as currentValue (%s), want exactly one: two rules that read one version bump it twice (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, len(readers), p.digest, p.versionVar, digestManagerNames(readers)))
	}

	return findings
}

// digestManagerNames lists the customManagers that matched, so a finding names the rules a reader finds in
// the configuration.
func digestManagerNames(captures []digestCapture) string {
	names := make([]string, 0, len(captures))
	for _, capture := range captures {
		names = append(names, fmt.Sprintf("%q", capture.manager))
	}

	return strings.Join(names, ", ")
}

// digestPinnedFiles reads the files of digestPinGlobs, keyed by their slash-separated path from the root.
func digestPinnedFiles(t *testing.T, root string) map[string]string {
	t.Helper()

	files := map[string]string{}

	for _, pattern := range digestPinGlobs {
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			t.Fatalf("list %s: %v", pattern, err)
		}

		for _, match := range matches {
			rel, err := filepath.Rel(root, match)
			if err != nil {
				t.Fatalf("relative path of %s: %v", match, err)
			}

			src, err := os.ReadFile(match)
			if err != nil {
				t.Fatalf("read %s: %v", match, err)
			}

			files[filepath.ToSlash(rel)] = string(src)
		}
	}

	if len(files) == 0 {
		t.Fatalf("no file of %v holds a pin, so this test proves nothing: the workflows' and dev/'s SHA-256s are what it is about (CLAUDE.md rule 7, issue #942)", digestPinGlobs)
	}

	return files
}

// digestAssertAnyStrategy fails when a customManager sets matchStringsStrategy: Renovate's default, "any",
// is what digestPinAudit counts, each matchString on its own, and a strategy of "combination" or
// "recursive" makes a match mean something else.
func digestAssertAnyStrategy(t *testing.T, root string) {
	t.Helper()

	entries, ok := renovateDocument(t, root)["customManagers"].([]any)
	if !ok {
		t.Fatalf("%s: customManagers is no array, so this test cannot read the managers whose matchStrings it counts (CLAUDE.md rule 7, issue #942)", renovateConfigPath)
	}

	for i, entry := range entries {
		manager, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("%s: customManagers entry %d is no object", renovateConfigPath, i+1)
		}

		strategy, ok := manager["matchStringsStrategy"]
		if !ok {
			continue
		}

		t.Fatalf("%s: the customManager described %q sets matchStringsStrategy %v: this test reads every matchString on its own, which is Renovate's default \"any\", so the manager's strategy is read here before it is relied on (CLAUDE.md rule 7, issue #942)",
			renovateConfigPath, manager["description"], strategy)
	}
}

// TestEveryPinnedDigestIsReadByOneRenovateManager pins that the repository's own pins are read: it derives
// every SHA-256 from the workflows and dev/, classifies each, and fails on one no manager captures, one two
// managers capture, one whose match reads another version, or one that falls in no class at all.
func TestEveryPinnedDigestIsReadByOneRenovateManager(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	digestAssertAnyStrategy(t, root)

	pins, findings := digestPinAudit(t, renovateCustomManagers(t, root), digestPinnedFiles(t, root))

	found := map[digestPinKind]int{}
	for _, pin := range pins {
		found[pin.kind]++
	}

	for _, kind := range []digestPinKind{digestPinReleaseAsset, digestPinDocker, digestPinDeb} {
		if found[kind] == 0 {
			t.Fatalf("%v pins no %s, so this test checks nothing of that class: the workflows and dev/ pin every one of them (CLAUDE.md rule 7, issue #942)", digestPinGlobs, kind)
		}
	}

	for _, finding := range findings {
		t.Error(finding)
	}
}

// digestFixtureFile is the path every fixture case reads, a workflow the fixture managers scan.
const digestFixtureFile = ".github/workflows/ci.yml"

// digestFixtureManagers returns the managers a well-formed fixture holds, shaped like the two the
// repository has for these files: the one that reads a release asset's digest under its annotation, and the
// one that reads an annotated version, with the digest a container image's value carries. A .deb pin's
// version is that second manager's too: the deb packageRule is no manager.
func digestFixtureManagers() []renovateManager {
	return []renovateManager{
		{
			description:  "fixture: SHA-256 of a GitHub release asset",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\S+) digestVersion=(?<currentValue>\S+)\s+\S+:\s*"(?<currentDigest>[a-f0-9]{64})"`,
			},
		},
		{
			description:  "fixture: versions annotated on the line above",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=(?<datasource>\S+) depName=(?<depName>\S+)\s+\S+:\s*"?(?<currentValue>[^"\s@]+)(?:@(?<currentDigest>sha256:[a-f0-9]{64}))?"?`,
			},
		},
	}
}

// digestFixtureDocument builds the fixture workflow: one release asset's pin, one container image's and one
// .deb download's, each with the version beside it.
func digestFixtureDocument(release, docker, deb string) string {
	return fmt.Sprintf(`env:
  # renovate: datasource=github-releases depName=koalaman/shellcheck
  SHELLCHECK_VERSION: "v0.12.0"
  # renovate: datasource=github-release-attachments depName=koalaman/shellcheck digestVersion=v0.12.0
  SHELLCHECK_SHA256: %q
  # renovate: datasource=docker depName=moby/buildkit
  BUILDKIT_VERSION: v0.35.1@%s
  # renovate: datasource=deb depName=bubblewrap
  BUBBLEWRAP_VERSION: 0.9.0-1ubuntu0.3
  # SHA-256 of bubblewrap_<version>_amd64.deb in noble-updates' Packages index.
  BUBBLEWRAP_DEB_SHA256: %q
`, release, docker, deb)
}

// TestDigestPinAudit pins the audit's verdict on a file that is well formed and on the three ways it is not:
// a pin no rule captures, a pin two rules capture, and a rule that reads the version but leaves the digest.
// The cases hold their files and their managers in memory, so each verdict is the audit's alone.
func TestDigestPinAudit(t *testing.T) {
	t.Parallel()

	// The fixture pins are no real digests: the audit reads a pin's form, not its value.
	release := strings.Repeat("a", 64)
	docker := dockerDigestPrefix + strings.Repeat("b", 64)
	deb := strings.Repeat("c", 64)

	document := digestFixtureDocument(release, docker, deb)
	managers := digestFixtureManagers()

	// A rule that reads the version annotation and stops there: the digest below it is no part of the
	// match, which is how a matchString loses its currentDigest group.
	versionOnly := digestFixtureManagers()
	versionOnly[0].matchStrings = []string{
		`# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\S+) digestVersion=(?<currentValue>\S+)\s+\S+:\s*"[a-f0-9]{64}"`,
	}

	// A second rule that reads the same pin: two customManagers that capture one digest.
	doubled := append(digestFixtureManagers(), renovateManager{
		description:  "fixture: the same release asset's SHA-256, read again",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: digestFixtureManagers()[0].matchStrings,
	})

	cases := []struct {
		name     string
		managers []renovateManager
		document string
		findings int
		want     []string
	}{
		{
			name:     "well formed",
			managers: managers,
			document: document,
		},
		{
			name:     "a pin no rule matches",
			managers: managers[1:],
			document: document,
			findings: 1,
			want:     []string{"no customManager that scans .github/workflows/ci.yml captures the GitHub release asset's digest"},
		},
		{
			name:     "a pin two rules match",
			managers: doubled,
			document: document,
			findings: 1,
			want:     []string{"2 customManager matches capture the GitHub release asset's digest", "\"fixture: the same release asset's SHA-256, read again\""},
		},
		{
			name:     "a rule matches the version but not the digest",
			managers: versionOnly,
			document: document,
			findings: 1,
			want:     []string{"captures the GitHub release asset's digest " + release + " under its annotation as currentDigest"},
		},
		{
			name:     "a SHA-256 whose form no class reads",
			managers: managers,
			document: document + "  # SHA-256 of something nothing pins.\n  MYSTERY_SHA256: \"" + strings.Repeat("d", 64) + "\"\n",
			findings: 1,
			want:     []string{".github/workflows/ci.yml:13: the SHA-256 " + strings.Repeat("d", 64) + " is no pin this test reads"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pins, findings := digestPinAudit(t, tc.managers, map[string]string{digestFixtureFile: tc.document})

			kinds := make([]digestPinKind, 0, len(pins))
			for _, pin := range pins {
				kinds = append(kinds, pin.kind)
			}

			wantKinds := []digestPinKind{digestPinReleaseAsset, digestPinDocker, digestPinDeb}
			if !slices.Equal(kinds, wantKinds) {
				t.Fatalf("digestPinAudit classified the fixture's pins as %v, want %v: every case reads all three classes", kinds, wantKinds)
			}

			if len(findings) != tc.findings {
				t.Fatalf("digestPinAudit reported %d findings, want %d: %v", len(findings), tc.findings, findings)
			}

			for _, want := range tc.want {
				if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, want) }) {
					t.Errorf("no finding mentions %q: %v", want, findings)
				}
			}
		})
	}
}
