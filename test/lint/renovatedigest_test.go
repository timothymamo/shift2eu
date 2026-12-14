// Pins issue #942: every SHA-256 the repository pins in the files its Renovate customManagers read is read
// by exactly one of them, beside the version it belongs to, so a digest that moves is a digest Renovate
// moves with its version, and a digest no rule reads is caught here rather than going stale unnoticed.
//
// The files are derived, never listed by hand: the workflows and dev/*.sh, which pin their digests by hand, the
// Makefile, its mk/*.mk includes and .github/*.y{a,}ml, so a digest moved out of a workflow into one of them is
// still read here, together with every file of the repository that a customManager capturing a currentDigest
// scans (renovateManagerScans), which adds infra/tofu.yaml's three OpenTofu release assets and
// infra/site/container.tf's Caddy image. In those files every run of 64 hexadecimal digits is classified by the
// form it has in the file, and any other run of hexadecimal digits — 64 or more, so a value glued to a name is
// found too — fails the test naming file and line rather than being skipped silently. Nothing else of the tree is
// scanned: a Dockerfile's images are the built-in dockerfile manager's (no customManager reads them), a lock
// file's integrity hashes (infra/site/.terraform.lock.hcl's `zh:` lines among them) and the digests of testdata
// fixtures are no pins this test classifies, and the tree walk leaves out the build output, the vendored
// dependencies and the other units' worktrees (renovateRepositoryFiles). The three forms the repository pins
// (CLAUDE.md rule 7):
//
//   - A GitHub release asset's digest: bare digits, under a `# renovate: datasource=
//     github-release-attachments depName=... digestVersion=...` comment, which names the version. The
//     annotation may sit above a prose comment line of its own, and it is the nearest `# renovate:` line of
//     the comment block above the pin that classifies it. The manager that reads the workflows' and
//     infra/tofu.yaml's digests, and the one that reads dev/actionlint.sh's and dev/gitleaks.sh's second
//     matchString, must capture it as currentDigest and the digestVersion as currentValue.
//   - A container image's digest: the digits written after the image's tag, as `@sha256:<them>`, under a
//     `# renovate: datasource=docker ...` comment (the comment block's nearest annotation, so a prose line
//     between the two is read too). The manager that reads annotated versions must capture the digest as
//     currentDigest and the tag beside it as currentValue.
//   - A .deb download's digest: bare digits assigned to a `*_DEB_SHA256` variable whose comment block names
//     both the .deb and the Packages index the download comes from, and names no other datasource: it is no
//     release asset, so Renovate cannot update it. No manager may capture it as currentDigest, and the deb
//     manager (datasource deb) must instead capture the version beside it, the `*_VERSION` assignment
//     nearest above the digest, as currentValue. The rule that replaces the digest by hand when the version
//     moves is a packageRule's prBodyNotes in .github/renovate.json5.
//
// Reading Renovate's regular expressions: a customManager's matchStrings are JavaScript regular
// expressions, compiled here with Go's regexp without a rewrite. The one difference in spelling, the named
// group `(?<name>...)`, Go's regexp reads too (since Go 1.22), and the expressions the configuration holds
// use nothing else RE2 lacks. A manager's managerFilePatterns are read as Renovate reads them: a pattern
// wrapped in slashes is a regular expression against the slash-separated path from the repository root, and
// any other is a glob (renovateManagerScans, aireviewrenovate_test.go). The configuration sets no
// matchStringsStrategy today, so Renovate's default, "any", applies: every matchString is tried on its own
// and each of its matches is a candidate update, which is what this test counts. The real-repository case
// refuses a manager that sets another strategy instead of reading it (parseCustomManagers reads it, and
// refuses one no Renovate reads, aireviewrenovate_test.go).
//
// A match captures a pin when its currentDigest group's byte range overlaps the pin's own — the group that
// starts at the value's first digit and the one that starts at the quote before it read the same text — and
// both hold the same digits, whatever offset the match itself starts at; its currentValue group must then
// hold the version beside the pin, exactly as the file writes it. The quotation marks are part of that text:
// Renovate uses the captured text verbatim, so a group that starts at the value's quote hands it an invalid
// value, which it skips (skipReason invalid-value) rather than bumping, and the pin goes stale without a
// finding — which is what this test exists to catch. Counting by the group's range rather than by its start
// offset matters: the
// scheduled audit pins age's digest in three jobs and gitleaks's in two, with the same digits each time, so
// each copy needs its own annotation and its own match, which a count by value alone could not tell apart,
// and copies in different jobs keep disjoint ranges, so they are no second reader of one another.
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

// digestPinGlobs are the files whose digests this test derives by glob, whatever the configuration says: the
// workflows, where ci.yml's, release.yml's and the scheduled audit's pins live; .github/'s own YAML files,
// .github/claude-code.yaml among them; the Makefile, its mk/*.mk includes, where the container image pins
// moved (docs/adr/0057); and the two dev/ scripts make lint-core runs (docs/adr/0057). The rest of the file set
// is derived from the configuration itself: every repository file a customManager capturing a currentDigest
// scans, which is how infra/tofu.yaml's release assets and infra/site/container.tf's image join them
// (digestPinnedFiles).
var digestPinGlobs = []string{
	".github/workflows/*.yaml",
	".github/workflows/*.yml",
	".github/*.yaml",
	".github/*.yml",
	"Makefile",
	"mk/*.mk",
	"dev/*.sh",
}

const (
	// digestLength is the number of hexadecimal digits a SHA-256 is written with. A run of digits of another
	// length is a digest of another algorithm, or two values run together, and no pin.
	digestLength = 64

	// releaseAssetDatasource is the datasource the annotation above a GitHub release asset's digest names.
	releaseAssetDatasource = "github-release-attachments"

	// dockerDatasource is the datasource the annotation above a container image's digest names.
	dockerDatasource = "docker"

	// debDatasource is the datasource the annotation above a .deb's version names.
	debDatasource = "deb"

	// dockerDigestPrefix precedes the digits of a container image's digest, after the image's tag.
	dockerDigestPrefix = "sha256:"

	// debFileSuffix is what a .deb comment names the download's file type by.
	debFileSuffix = ".deb"

	// debDigestSuffix ends the name of a variable holding the SHA-256 of a .deb download.
	debDigestSuffix = "_DEB_SHA256"

	// debVersionSuffix ends the name of the variable holding the version that digest belongs to.
	debVersionSuffix = "_VERSION"

	// debIndexComment is the word a .deb digest's comment names the index the download comes from.
	debIndexComment = "Packages"
)

// sha256HexRun finds a run of 64 or more hexadecimal digits, whatever it is glued to: the run's boundary is
// read by hexRuns, so an underscore before a digest, which a word boundary would read as part of a word,
// does not hide it. Either case is matched, so an upper-case digest is classified and refused rather than
// skipped. A 40-digit git SHA is shorter than the run, so it stays out.
var sha256HexRun = regexp.MustCompile(`[0-9a-fA-F]{64,}`)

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
	// digestPinReleaseAsset is a GitHub release asset's SHA-256, under its annotation.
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
	case digestPinDeb:
		return ".deb download's digest"
	default:
		return fmt.Sprintf("digest of an unknown class (%d)", int(k))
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

// commentBlockAbove returns the text of the comment lines directly above line i, as written, the nearest
// `# renovate:` annotation among them and the byte offset of its "#". The nearest annotation classifies the
// pin below the block, not the line directly above it: a release asset's annotation may sit above a prose
// line of its own, and a .deb digest's block names the .deb and the Packages index in prose. An empty text
// and an offset of -1 say the block holds no annotation.
func (f digestFile) commentBlockAbove(i int) (block, annotation string, annotationAt int) {
	var lines []string

	annotationAt = -1

	for j := i - 1; j >= 0; j-- {
		line := strings.TrimSpace(f.lines[j])
		if !strings.HasPrefix(line, "#") {
			break
		}

		lines = append(lines, line)

		// Walking up, the first annotation found is the one nearest the pin.
		if col := renovateAnnotationColumn(f.lines[j]); col >= 0 && annotationAt < 0 {
			annotation = line
			annotationAt = f.start[j] + col
		}
	}

	slices.Reverse(lines)

	return strings.Join(lines, "\n"), annotation, annotationAt
}

// hexRuns returns where each run of 64 or more hexadecimal digits starts and ends in line, leaving out the
// runs a letter or a digit continues: such a run is part of a longer word, no digest.
func hexRuns(line string) [][2]int {
	var runs [][2]int

	for _, at := range sha256HexRun.FindAllStringIndex(line, -1) {
		if at[0] > 0 && isAlphanumeric(line[at[0]-1]) {
			continue
		}

		if at[1] < len(line) && isAlphanumeric(line[at[1]]) {
			continue
		}

		runs = append(runs, [2]int{at[0], at[1]})
	}

	return runs
}

// isAlphanumeric reports whether b is one of the digits and letters a run of hexadecimal digits glued to it
// would be part of a longer word with.
func isAlphanumeric(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// digestAssignmentAt returns the name of a line's assignment, its value and the column the value's text
// starts at — the quote of a quoted value skipped, as a manager's currentValue group skips it — and false
// when the line holds no assignment.
func digestAssignmentAt(line string) (name, value string, col int, ok bool) {
	match := digestAssignment.FindStringSubmatchIndex(line)
	if match == nil {
		return "", "", 0, false
	}

	at := match[4]
	raw := line[at:match[5]]
	text := strings.TrimLeft(raw, " \t\"'")

	return line[match[2]:match[3]], strings.Trim(strings.TrimSpace(text), `"'`), at + len(raw) - len(text), true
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

// digestDigits trims the forms a match may capture a digest in — the `sha256:` prefix a container image's
// digest carries and the quotes a YAML value is written with — so a comparison with the pin's own digits
// fails closed: a capture that holds another value at the pin's offset is no reader of the pin.
func digestDigits(text string) string {
	return strings.Trim(strings.TrimPrefix(strings.Trim(text, `"'`), dockerDigestPrefix), `"'`)
}

// digestPin is one SHA-256 a file pins: the text a customManager match must capture as currentDigest, the
// version beside it, and where each sits in the file.
type digestPin struct {
	file   string
	line   int // the line the digest is on, 1-based
	kind   digestPinKind
	digest string // the form the file writes: the 64 digits, or sha256:<them>
	// digestAt is the byte offset the digest starts at in the file: a match's currentDigest group reads this pin
	// when its own range overlaps [digestAt, digestAt+len(digest)) and holds the same digits, so for a container
	// image it starts at the "sha256:" before the digits.
	digestAt int
	version  string // the digestVersion the annotation names, the image's tag, or the .deb's version
	// annotation is the nearest `# renovate:` line of the comment block above the digest, empty when it has
	// none, and annotationAt is the byte offset of its "#", -1 when it has none.
	annotation   string
	annotationAt int
	// versionAt and versionLine are the byte offset of a .deb's version text and its line, 1-based, and are
	// unset for the other two classes: the deb manager reads the version's update from there.
	versionAt   int
	versionLine int
	// versionAnnotation is the nearest `# renovate:` line of the comment block above the .deb's version line,
	// empty when it has none, and versionAnnotationAt is the byte offset of its "#", -1 when it has none.
	versionAnnotation   string
	versionAnnotationAt int
	// versionVar is the variable a .deb digest's version is read from, empty for the other two classes.
	versionVar string
}

// digestPins returns every SHA-256 the file pins, classified, with a finding for each run of digits that is
// no SHA-256, each that falls in no class and each that misses a text beside it: an annotation naming no
// digestVersion, a .deb digest whose version line is missing or is not the nearest one above it.
func (f digestFile) digestPins() ([]digestPin, []string) {
	var pins []digestPin

	var findings []string

	for i, line := range f.lines {
		for _, run := range hexRuns(line) {
			if length := run[1] - run[0]; length != digestLength {
				findings = append(findings, fmt.Sprintf("%s:%d: %q is a run of %d hexadecimal characters, want the %d of a SHA-256: a run of another length is a digest of another algorithm, or two values run together, and no customManager reads it as this test does (CLAUDE.md rule 7, issue #942)",
					f.rel, i+1, line[run[0]:run[1]], length, digestLength))

				continue
			}

			pin, finding := f.classifyPin(i, line, run[0])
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
	digits := line[col : col+digestLength]
	block, annotation, annotationAt := f.commentBlockAbove(i)

	pin := digestPin{
		file:         f.rel,
		line:         i + 1,
		digest:       digits,
		digestAt:     f.start[i] + col,
		annotation:   annotation,
		annotationAt: annotationAt,
	}

	// A container image's digest follows the image's tag: "@sha256:<digits>".
	afterTag := col >= len(dockerDigestPrefix)+1 && line[col-len(dockerDigestPrefix)-1:col] == "@"+dockerDigestPrefix
	if afterTag {
		pin.digest = dockerDigestPrefix + digits
		pin.digestAt = f.start[i] + col - len(dockerDigestPrefix)
	}

	switch {
	// A GitHub release asset's digest sits under the annotation that names its release.
	case annotationNamesDatasource(annotation, releaseAssetDatasource):
		pin.kind = digestPinReleaseAsset

		version := digestVersionAssignment.FindStringSubmatch(annotation)
		if version == nil {
			return digestPin{}, fmt.Sprintf("%s:%d: the annotation above the SHA-256 %s names no digestVersion, so nothing says which release the digest is of and Renovate cannot look up the asset it replaces (CLAUDE.md rule 7, issue #942)",
				f.rel, i+1, digits)
		}

		pin.version = version[1]

		return pin, ""

	// A container image's digest: written after the image's tag, or under an annotation naming the docker
	// datasource.
	case annotationNamesDatasource(annotation, dockerDatasource), afterTag:
		pin.kind = digestPinDocker

		if tag := dockerTagBeforeDigest.FindStringSubmatch(line); tag != nil {
			pin.version = tag[1]
		}

		return pin, ""
	}

	name, _, _, _ := digestAssignmentAt(line)

	// A .deb download's digest is no release asset: its name says so, its comment block names the .deb and
	// the Packages index, and no annotation in that block gives it a datasource of its own — the annotation
	// above the version beside it is the deb datasource's.
	if (annotationAt < 0 || annotationNamesDatasource(annotation, debDatasource)) &&
		strings.HasSuffix(name, debDigestSuffix) &&
		strings.Contains(block, debFileSuffix) &&
		strings.Contains(block, debIndexComment) {
		return f.debPin(i, pin, name)
	}

	return digestPin{}, fmt.Sprintf("%s:%d: the SHA-256 %s is no pin this test reads: it is neither a GitHub release asset's (no %q annotation naming %s in the comment block above it), nor a container image's (no %q before it), nor a .deb download's (no %s variable name under a comment naming a %s and a %s index); a pin with no class is one this test cannot check, so the class is either added here or the value is no pin (CLAUDE.md rule 7, issue #942)",
		f.rel, i+1, digits, renovateComment, releaseAssetDatasource, "@"+dockerDigestPrefix, debDigestSuffix, debFileSuffix, debIndexComment)
}

// debPin reads the .deb digest on line i: the version assignment nearest above it, within the same block of
// the file, and the annotation that version line sits under, which is what the deb manager bumps.
func (f digestFile) debPin(i int, pin digestPin, name string) (digestPin, string) {
	versionVar := strings.TrimSuffix(name, debDigestSuffix) + debVersionSuffix

	pin.kind = digestPinDeb
	pin.versionVar = versionVar

	for j := i - 1; j >= 0; j-- {
		line := strings.TrimSpace(f.lines[j])

		// A blank line ends the block: the version a .deb's digest belongs to sits in the same YAML mapping or
		// shell block as the digest, and a version read from beyond it could belong to another one.
		if line == "" {
			break
		}

		if strings.HasPrefix(line, "#") {
			continue
		}

		other, value, col, _ := digestAssignmentAt(f.lines[j])
		if other != versionVar {
			return digestPin{}, fmt.Sprintf("%s:%d: the .deb digest %s of %s has no %s line above it in its block: the nearest line above is %q, and a version read from elsewhere in the file could belong to another digest, so nothing says which version this digest belongs to (CLAUDE.md rule 7, issue #942)",
				f.rel, i+1, pin.digest, name, versionVar, line)
		}

		pin.version = value
		pin.versionAt = f.start[j] + col
		pin.versionLine = j + 1

		_, pin.versionAnnotation, pin.versionAnnotationAt = f.commentBlockAbove(j)

		return pin, ""
	}

	return digestPin{}, fmt.Sprintf("%s:%d: the .deb digest %s of %s sits under no %s line, so nothing says which version it belongs to: the version line sits above the digest's comment block, with the annotation the deb manager bumps it through (CLAUDE.md rule 7, issue #942)",
		f.rel, i+1, pin.digest, name, versionVar)
}

// digestCapture is one match of a customManager's matchString over a file: where it starts, where and what
// it captures as the version and the digest, and the dependency it names — the depName and datasource its
// groups capture, empty when it captures none, and the packageName a packageName group captures beside the
// depName — which a packageRule's matchers are read against (issue #981).
type digestCapture struct {
	manager     string
	start       int
	depName     string
	packageName string
	datasource  string
	version     string
	versionAt   int
	hasVersion  bool
	digest      string
	digestAt    int
	hasDigest   bool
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
			depNameIndex := re.SubexpIndex("depName")
			datasourceIndex := re.SubexpIndex("datasource")
			packageNameIndex := re.SubexpIndex("packageName")

			for _, match := range re.FindAllStringSubmatchIndex(f.src, -1) {
				capture := digestCapture{
					manager:     manager.description,
					start:       match[0],
					depName:     captureGroup(f.src, match, depNameIndex),
					packageName: captureGroup(f.src, match, packageNameIndex),
					datasource:  captureGroup(f.src, match, datasourceIndex),
				}

				if versionIndex >= 0 {
					if at := 2 * versionIndex; at+1 < len(match) && match[at] >= 0 {
						capture.version = f.src[match[at]:match[at+1]]
						capture.versionAt = match[at]
						capture.hasVersion = true
					}
				}

				if digestIndex >= 0 {
					if at := 2 * digestIndex; at+1 < len(match) && match[at] >= 0 {
						capture.digest = f.src[match[at]:match[at+1]]
						capture.digestAt = match[at]
						capture.hasDigest = true
					}
				}

				captures = append(captures, capture)
			}
		}
	}

	return captures
}

// captureGroup returns the text a match's group index captured, and an empty text when the expression names
// no such group (index -1) or the match left it unset.
func captureGroup(src string, match []int, index int) string {
	if index < 0 {
		return ""
	}

	if at := 2 * index; at+1 < len(match) && match[at] >= 0 {
		return src[match[at]:match[at+1]]
	}

	return ""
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

	if p.annotationAt < 0 {
		return []string{fmt.Sprintf("%s:%d: the %s %s has no %q annotation in the comment block above it, so no customManager reads it and no bump of the version beside it moves the digest (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.kind, p.digest, renovateComment)}
	}

	if p.kind == digestPinDocker && !annotationNamesDatasource(p.annotation, dockerDatasource) {
		return []string{fmt.Sprintf("%s:%d: the annotation in the comment block above the container image's digest %s is %q, which names no %s: Renovate looks the image up in another datasource, so it proposes no tag that belongs to it (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.digest, p.annotation, dockerDatasource)}
	}

	readers := p.digestReaders(captures)

	switch len(readers) {
	case 0:
		return []string{fmt.Sprintf("%s:%d: no customManager that scans %s captures the %s %s under its annotation as currentDigest, so Renovate never bumps it: a matchString that reads the %s annotation above it must capture the digest as currentDigest and the version beside it as currentValue (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, p.file, p.kind, p.digest, p.annotation)}
	case 1:
		// The text the group captures is the text Renovate uses: a rule that captures the version with its
		// quotes hands it an invalid value, which it skips (skipReason invalid-value) instead of bumping.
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

// digestReaders returns the matches that read this pin's own digest: those whose currentDigest group covers
// part of the pin's own range and holds the same digits, whatever offset the match or its group starts at.
// Counting by the group's range tells the copies of one digest apart — each copy has its own range — and
// catches a group that starts at the value's quote, or a match with a leading context, where counting by one
// start offset would miss either.
func (p digestPin) digestReaders(captures []digestCapture) []digestCapture {
	var readers []digestCapture

	for _, capture := range captures {
		if p.captureReadsDigest(capture) {
			readers = append(readers, capture)
		}
	}

	return readers
}

// captureReadsDigest reports whether a capture's currentDigest group reads this pin: its group's byte range
// overlaps the pin's own and the digits the two hold are the same. A group that starts at the value's quote and
// one that starts at its first digit cover the same digits, so both read it; a group that covers another value
// at the pin's range does not.
func (p digestPin) captureReadsDigest(capture digestCapture) bool {
	if !capture.hasDigest || !rangesOverlap(capture.digestAt, len(capture.digest), p.digestAt, len(p.digest)) {
		return false
	}

	return digestDigits(capture.digest) == digestDigits(p.digest)
}

// rangesOverlap reports whether the byte range that starts at at with length n covers part of the range that
// starts at otherAt with length otherLen.
func rangesOverlap(at, n, otherAt, otherLen int) bool {
	return at < otherAt+otherLen && otherAt < at+n
}

// debFindings returns what disagrees with a .deb digest's class: no manager may read the digest itself, the
// version beside it must be read exactly once, and that version's annotation must name the deb datasource, which
// is what bumps a version Renovate can check the download against.
func (p digestPin) debFindings(captures []digestCapture) []string {
	var findings []string

	for _, capture := range captures {
		if !p.captureReadsDigest(capture) {
			continue
		}

		findings = append(findings, fmt.Sprintf("%s:%d: the customManager described %q captures the .deb digest %s as currentDigest: a .deb is no GitHub release asset, so Renovate cannot update this digest, and the rule that replaces it by hand is the deb datasource's packageRule in %s, whose prBodyNotes say how (CLAUDE.md rule 7, issue #942)",
			p.file, p.line, capture.manager, p.digest, renovateConfigPath))
	}

	if p.versionAnnotationAt < 0 {
		return append(findings, fmt.Sprintf("%s:%d: the %s line beside the .deb digest %s has no %q annotation above it, so no customManager bumps the version and the digest beside it goes stale without a sound (CLAUDE.md rule 7, issue #942)",
			p.file, p.versionLine, p.versionVar, p.digest, renovateComment))
	}

	if !annotationNamesDatasource(p.versionAnnotation, debDatasource) {
		return append(findings, fmt.Sprintf("%s:%d: the annotation above the %s line beside the .deb digest %s is %q, which names no %s: the deb datasource is what bumps a version the download can be checked against, and another datasource's manager finds no .deb release to move it to (CLAUDE.md rule 7, issue #942)",
			p.file, p.versionLine, p.versionVar, p.digest, p.versionAnnotation, debDatasource))
	}

	readers := p.dependencyReaders(captures)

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

// captureReadsVersion reports whether a capture's currentValue group reads this .deb's version: its group's
// byte range overlaps the version's own and the text it holds is that version, exactly as the file writes it.
// Both are needed. A group that captures a prefix of the value — `[0-9.]+` over `0.9.0-1ubuntu0.3` — covers part
// of its range, but Renovate would bump the prefix alone and leave the rest behind, so it reads no version the
// digest belongs to; a group that holds the same text at another offset reads another variable's version. The
// comparison is on the exact text, because that is what Renovate uses: a group that starts at the value's quote
// captures it too — `"[^"]+"` over `"0.9.0-1ubuntu0.3"` — and Renovate skips the invalid value rather than
// bumping the version, so such a group reads no version either.
func (p digestPin) captureReadsVersion(capture digestCapture) bool {
	if !capture.hasVersion || !rangesOverlap(capture.versionAt, len(capture.version), p.versionAt, len(p.version)) {
		return false
	}

	return capture.version == p.version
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

// digestManagerCapturesDigest reports whether a customManager reads a digest at all: one of its matchStrings names
// a currentDigest group, as the compiled expression's group index says, rather than the text spelling it. A
// manager that names none reads versions only, so no file it scans carries a digest this test has to derive.
func digestManagerCapturesDigest(t *testing.T, m renovateManager) bool {
	t.Helper()

	for _, expr := range m.matchStrings {
		if compileRenovateRegexp(t, m, expr).SubexpIndex("currentDigest") >= 0 {
			return true
		}
	}

	return false
}

// digestPinnedFiles reads the file set this test derives pins from, keyed by slash-separated path from the
// root: the globs above, and every repository file a customManager capturing a currentDigest scans.
func digestPinnedFiles(t *testing.T, root string, managers []renovateManager) map[string]string {
	t.Helper()

	var digestManagers []renovateManager

	for _, manager := range managers {
		if digestManagerCapturesDigest(t, manager) {
			digestManagers = append(digestManagers, manager)
		}
	}

	if len(digestManagers) == 0 {
		t.Fatalf("%s: no customManager captures a currentDigest, so no file holds a digest this test reads (CLAUDE.md rule 7, issue #942)", renovateConfigPath)
	}

	paths := map[string]bool{}

	for _, rel := range renovateFiles(t, root, digestPinGlobs) {
		paths[rel] = true
	}

	for _, rel := range renovateRepositoryFiles(t, root) {
		for _, manager := range digestManagers {
			if renovateManagerScans(t, manager, rel) {
				paths[rel] = true

				break
			}
		}
	}

	files := make(map[string]string, len(paths))

	for rel := range paths {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v; the digests this test classifies are the files' (CLAUDE.md rule 7, issue #942)", rel, err)
		}

		files[rel] = string(src)
	}

	if len(files) == 0 {
		t.Fatalf("no file of %v, or of the files a customManager capturing a currentDigest scans, holds a pin, so this test proves nothing: the workflows', dev/'s and infra/tofu.yaml's SHA-256s are what it is about (CLAUDE.md rule 7, issue #942)", digestPinGlobs)
	}

	return files
}

// TestDigestPinnedFilesPrunesBuildOutputAtAnyDepth pins which files the walk behind digestPinnedFiles leaves
// out: bin/ and .cache/ wherever they sit, a nested fixture's build output and cache as well as the root's,
// and not only the root's (issue #981). digestPinnedFiles lists every file a manager capturing a currentDigest
// scans, whatever the file holds; the fixture manager scans every file, so the list is exactly what the walk
// keeps. The pin each file holds only gives that manager's currentDigest group something to capture. The
// walk's own pruning is pinned by TestTheRepositoryWalkListsOnlyTheRepositorysOwnFiles in
// aireviewrenovate_test.go; this test pins that digestPinnedFiles uses that walk rather than a listing of its
// own.
func TestDigestPinnedFilesPrunesBuildOutputAtAnyDepth(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	// A bare SHA-256 under a name, which the fixture manager reads as currentDigest, so every file the walk
	// lists is a file the digest audit reads. The digits are no real digest.
	pin := "PIN_SHA256: \"" + strings.Repeat("a", 64) + "\"\n"

	files := map[string]string{
		"sub/ordinary.yml":      pin,
		"sub/deeper/inner.yml":  pin,
		"sub/bin/pinned.yml":    pin,
		"sub/.cache/pinned.yml": pin,
		"bin/pinned.yml":        pin,
		".cache/pinned.yml":     pin,
	}

	for rel, body := range files {
		file := filepath.Join(root, filepath.FromSlash(rel))

		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatalf("create the directory of %s: %v", rel, err)
		}

		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	managers := []renovateManager{
		{
			description:  "fixture: every file's SHA-256",
			filePatterns: []string{`/.*/`},
			matchStrings: []string{`(?<currentDigest>[a-f0-9]{64})`},
		},
	}

	var got []string

	for rel := range digestPinnedFiles(t, root, managers) {
		got = append(got, rel)
	}

	sort.Strings(got)

	want := []string{"sub/deeper/inner.yml", "sub/ordinary.yml"}

	if !slices.Equal(got, want) {
		t.Errorf("digestPinnedFiles derived %v, want %v: the walk leaves the build output, bin/, and the cache, .cache/, out by name wherever they sit, so a pin under a nested one is no file the audit reads, and a pin under another directory is (issue #981)", got, want)
	}
}

// TestEveryPinnedDigestIsReadByOneRenovateManager pins that the repository's own pins are read: it derives
// every SHA-256 from the workflows, dev/ and every file a customManager capturing a digest scans, classifies
// each, and fails on one no manager captures, one two managers capture, one whose match reads another
// version, one whose form names another datasource, or one that falls in no class at all.
func TestEveryPinnedDigestIsReadByOneRenovateManager(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	managers := renovateCustomManagers(t, root)

	// Renovate's default, "any", is what digestPinAudit counts, each matchString on its own, and a strategy
	// of "combination" or "recursive" makes a match mean something else.
	for _, manager := range managers {
		if manager.strategy != "" && manager.strategy != "any" {
			t.Errorf("%s: the customManager described %q sets matchStringsStrategy %q: this test reads every matchString on its own, which is Renovate's default \"any\", so the manager's strategy is read here before it is relied on (CLAUDE.md rule 7, issue #942)",
				renovateConfigPath, manager.description, manager.strategy)
		}
	}

	pins, findings := digestPinAudit(t, managers, digestPinnedFiles(t, root, managers))

	for _, finding := range findings {
		t.Error(finding)
	}

	found := map[digestPinKind]int{}
	for _, pin := range pins {
		found[pin.kind]++
	}

	for _, kind := range []digestPinKind{digestPinReleaseAsset, digestPinDocker, digestPinDeb} {
		if found[kind] == 0 {
			t.Errorf("the files this test derives pins from pin no %s, so it checks nothing of that class: the workflows, dev/ and infra/tofu.yaml pin every one of them (CLAUDE.md rule 7, issue #942)", kind)
		}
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

// TestDigestPinAudit pins the audit's verdict on a file that is well formed and on the ways it is not: a pin
// no rule captures, a pin two rules capture, a rule that reads the version but leaves the digest, a value
// that is no SHA-256 or falls in no class, and the forms that used to slip through — an annotation above a
// prose line over a .deb digest, a second match with a leading context, a version read from elsewhere in the
// file. The cases hold their files and their managers in memory, so each verdict is the audit's alone.
func TestDigestPinAudit(t *testing.T) {
	t.Parallel()

	// The fixture pins are no real digests: the audit reads a pin's form, not its value.
	release := strings.Repeat("a", 64)
	docker := dockerDigestPrefix + strings.Repeat("b", 64)
	deb := strings.Repeat("c", 64)

	document := digestFixtureDocument(release, docker, deb)
	managers := digestFixtureManagers()

	// fixtureManagers returns the fixture's managers with the case's own appended, so a case adds the rule it
	// is about to a file whose three pins are all read.
	fixtureManagers := func(extra ...renovateManager) []renovateManager {
		return append(digestFixtureManagers(), extra...)
	}

	// A rule that reads the version annotation and stops there: the digest below it is no part of the
	// match, which is how a matchString loses its currentDigest group.
	versionOnly := digestFixtureManagers()
	versionOnly[0].matchStrings = []string{
		`# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\S+) digestVersion=(?<currentValue>\S+)\s+\S+:\s*"[a-f0-9]{64}"`,
	}

	// A second rule that reads the same pin: two customManagers that capture one digest.
	doubled := fixtureManagers(renovateManager{
		description:  "fixture: the same release asset's SHA-256, read again",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: digestFixtureManagers()[0].matchStrings,
	})

	// A second rule whose match starts at the top of the file, a leading context ahead of the annotation, but
	// captures the same digest at the same offset: one text bumped twice all the same.
	leadingContext := fixtureManagers(renovateManager{
		description:  "fixture: the same release asset's SHA-256, from a match with a leading context",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: []string{
			`(?s)\A.{0,400}?# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\S+) digestVersion=(?<currentValue>\S+)\s+\S+:\s*"(?<currentDigest>[a-f0-9]{64})"`,
		},
	})

	// A second rule that reads the same release asset's digest with a currentDigest group that starts at the
	// value's quote rather than at its digits: the group still covers the pin, so the pin is read twice.
	quotedDigest := fixtureManagers(renovateManager{
		description:  "fixture: the same release asset's SHA-256, its group starting at the value's quote",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: []string{
			`# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\S+) digestVersion=(?<currentValue>\S+)\s+\S+:\s*(?<currentDigest>"[a-f0-9]{64}")`,
		},
	})

	// A rule that reads the .deb download's SHA-256 as a digest, which no manager may do: the deb datasource
	// bumps the version and the digest is replaced by hand.
	debDigestReader := fixtureManagers(renovateManager{
		description:  "fixture: the .deb download's SHA-256, read as a digest",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: []string{
			`BUBBLEWRAP_DEB_SHA256:\s*"(?<currentDigest>[a-f0-9]{64})"`,
		},
	})

	// A second rule that reads the .deb's version: the deb datasource bumps one version, not two.
	debVersionTwice := fixtureManagers(renovateManager{
		description:  "fixture: the .deb's version, read again",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: []string{
			`# renovate: datasource=(?<datasource>deb) depName=(?<depName>\S+)\s+BUBBLEWRAP_VERSION:\s*(?<currentValue>\S+)`,
		},
	})

	// A rule that reads the .deb's version down to its numeric prefix, `[0-9.]+` over `0.9.0-1ubuntu0.3`: its
	// group covers part of the version's text, but Renovate would bump "0.9.0" alone and leave "-1ubuntu0.3"
	// behind, so it reads no version the digest belongs to. The other two pins stay read, by a rule that reads
	// the container image's annotated value on its own.
	debVersionPrefix := []renovateManager{
		digestFixtureManagers()[0],
		{
			description:  "fixture: the container image's annotated value",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=docker depName=(?<depName>\S+)\s+BUILDKIT_VERSION:\s*"?(?<currentValue>[^"\s@]+)@(?<currentDigest>sha256:[a-f0-9]{64})`,
			},
		},
		{
			description:  "fixture: the .deb's version, read down to its numeric prefix",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=deb depName=bubblewrap\s+BUBBLEWRAP_VERSION:\s*"?(?<currentValue>[0-9.]+)`,
			},
		},
	}

	// A rule that reads the release asset's version down to a prefix, `v[0-9]+\.[0-9]+` over "v0.12.0": its
	// group still covers the digest, so the pin is read, but the text it reads as the version is not the one
	// the annotation names, and a bump would move the digest away from it.
	releaseVersionPrefix := []renovateManager{
		{
			description:  "fixture: the release asset's SHA-256, the version read down to a prefix",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\S+) digestVersion=(?<currentValue>v[0-9]+\.[0-9]+)\.[0-9]+\s+\S+:\s*"(?<currentDigest>[a-f0-9]{64})"`,
			},
		},
		digestFixtureManagers()[1],
	}

	// A rule whose container image's version group starts at the value's quote, `"[^"@]+` over
	// `BUILDKIT_VERSION: "v0.35.1@sha256:<digits>"`: Renovate's currentValue is then the tag with the value's
	// opening quote, no tag of the image, so it finds no version to bump and the digest beside it goes stale.
	// The other two pins stay read, by a rule that reads the .deb's version on its own.
	dockerVersionQuoted := []renovateManager{
		digestFixtureManagers()[0],
		{
			description:  "fixture: the container image's value, its version captured with the value's quote",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=docker depName=(?<depName>\S+)\s+BUILDKIT_VERSION:\s*(?<currentValue>"[^"@]+)@(?<currentDigest>sha256:[a-f0-9]{64})`,
			},
		},
		{
			description:  "fixture: the .deb's version",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=deb depName=(?<depName>\S+)\s+BUBBLEWRAP_VERSION:\s*(?<currentValue>\S+)`,
			},
		},
	}

	// A rule whose .deb version group starts at the value's quote, `"[^"]+"` over
	// `BUBBLEWRAP_VERSION: "0.9.0-1ubuntu0.3"`: Renovate's currentValue is then the version with its quotes,
	// no version the download can be checked against, so the digest beside it is never replaced. The other two
	// pins stay read, by a rule that reads the container image's annotated value on its own.
	debVersionQuoted := []renovateManager{
		digestFixtureManagers()[0],
		{
			description:  "fixture: the container image's annotated value",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=docker depName=(?<depName>\S+)\s+BUILDKIT_VERSION:\s*"?(?<currentValue>[^"\s@]+)@(?<currentDigest>sha256:[a-f0-9]{64})`,
			},
		},
		{
			description:  "fixture: the .deb's version, its group starting at the value's quote",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=deb depName=bubblewrap\s+BUBBLEWRAP_VERSION:\s*(?<currentValue>"[^"]+")`,
			},
		},
	}

	// The document's container image value written with a quote around it, the form a quoted YAML value takes:
	// the pin is the same tag and digest, now where a rule's currentValue group can capture the quote too.
	quotedImage := strings.Replace(document,
		"  BUILDKIT_VERSION: v0.35.1@"+docker+"\n",
		"  BUILDKIT_VERSION: \"v0.35.1@"+docker+"\"\n", 1)

	// The document's .deb version written with a quote around it, as the quoted YAML value above the digest's
	// comment block: the pin is the same version, now where a rule's currentValue group can capture the quote.
	quotedDebVersion := strings.Replace(document,
		"  BUBBLEWRAP_VERSION: 0.9.0-1ubuntu0.3\n",
		"  BUBBLEWRAP_VERSION: \"0.9.0-1ubuntu0.3\"\n", 1)

	// The release asset's annotation above a prose line of its own, over a .deb digest: the nearest
	// annotation is the release asset's, so the value is that class and one rule must read it, where the line
	// directly above it used to make it a .deb's and let it through.
	underAnnotation := document + "  # renovate: datasource=deb depName=example-tool\n" +
		"  EXAMPLE_VERSION: 2.1.0-1\n" +
		"  # renovate: datasource=github-release-attachments depName=example/tool digestVersion=v2.1.0\n" +
		"  # SHA-256 of example-tool_<version>_amd64.deb in noble-updates' Packages index.\n" +
		fmt.Sprintf("  EXAMPLE_DEB_SHA256: %q\n", strings.Repeat("e", 64))

	// The .deb's version line is not the nearest assignment above the digest: the version of another
	// variable sits in between, and the first BUBBLEWRAP_VERSION of the file says nothing about this digest.
	nearerVersion := strings.Replace(document,
		"  # SHA-256 of bubblewrap_<version>_amd64.deb",
		"  OTHER_VERSION: 9.9.9\n  # SHA-256 of bubblewrap_<version>_amd64.deb", 1)

	// The .deb's version under an annotation naming another datasource: the deb datasource is what bumps a
	// version Renovate can check the download against, and a github-releases manager finds no such release.
	versionUnderOtherDatasource := strings.Replace(document,
		"  # renovate: datasource=deb depName=bubblewrap\n",
		"  # renovate: datasource=github-releases depName=bubblewrap\n", 1)

	cases := []struct {
		name     string
		managers []renovateManager
		document string
		findings int
		want     []string
		// kinds are the classes the case's document pins, all three when it sets none: a case whose
		// finding is that a pin cannot be read still holds every class the other cases read.
		kinds []digestPinKind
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
			name:     "two rules match one pin, the second from a match that starts earlier",
			managers: leadingContext,
			document: document,
			findings: 1,
			want:     []string{"2 customManager matches capture the GitHub release asset's digest", "\"fixture: the same release asset's SHA-256, from a match with a leading context\""},
		},
		{
			name:     "two rules match one pin, the second starting its group at the value's quote",
			managers: quotedDigest,
			document: document,
			findings: 1,
			want:     []string{"2 customManager matches capture the GitHub release asset's digest", `"fixture: the same release asset's SHA-256, its group starting at the value's quote"`},
		},
		{
			name:     "the .deb's version under an annotation naming another datasource",
			managers: managers,
			document: versionUnderOtherDatasource,
			findings: 1,
			want:     []string{"BUBBLEWRAP_VERSION", "names no deb", "datasource=github-releases"},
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
		{
			name:     "a release-asset annotation above a prose line over a .deb digest",
			managers: managers,
			document: underAnnotation,
			findings: 1,
			want:     []string{"the GitHub release asset's digest " + strings.Repeat("e", 64), "no customManager that scans .github/workflows/ci.yml captures"},
		},
		{
			name:     "a container image's digest under a github-releases annotation",
			managers: managers,
			document: document + "  # renovate: datasource=github-releases depName=moby/buildkit\n" +
				"  OTHER_BUILDKIT: v0.99.0@" + dockerDigestPrefix + strings.Repeat("f", 64) + "\n",
			findings: 1,
			want:     []string{"which names no docker"},
		},
		{
			name:     "a rule captures the .deb digest as a digest",
			managers: debDigestReader,
			document: document,
			findings: 1,
			want:     []string{`captures the .deb digest ` + deb + ` as currentDigest`, `"fixture: the .deb download's SHA-256, read as a digest"`},
		},
		{
			name:     "the .deb's version read by two rules",
			managers: debVersionTwice,
			document: document,
			findings: 1,
			want:     []string{"2 customManager matches capture the version beside the .deb digest", `"fixture: the .deb's version, read again"`},
		},
		{
			name:     "a rule captures the .deb's version down to its numeric prefix",
			managers: debVersionPrefix,
			document: document,
			findings: 1,
			want:     []string{"no customManager captures the version beside the .deb digest"},
		},
		{
			name:     "a rule captures the release asset's version down to a prefix",
			managers: releaseVersionPrefix,
			document: document,
			findings: 1,
			want:     []string{"reads the version beside it as \"v0.12\", want \"v0.12.0\""},
		},
		{
			name:     "a rule captures the container image's version with the value's quote",
			managers: dockerVersionQuoted,
			document: quotedImage,
			findings: 1,
			want:     []string{`reads the version beside it as "\"v0.35.1", want "v0.35.1"`},
		},
		{
			name:     "a rule captures the .deb's version with its quotes",
			managers: debVersionQuoted,
			document: quotedDebVersion,
			findings: 1,
			want:     []string{"no customManager captures the version beside the .deb digest"},
		},
		{
			name:     "the .deb's version annotation removed",
			managers: managers,
			document: strings.Replace(document, "  # renovate: datasource=deb depName=bubblewrap\n", "", 1),
			findings: 1,
			want:     []string{"BUBBLEWRAP_VERSION line beside the .deb digest", "annotation above it"},
		},
		{
			name:     "the .deb's version line is not the nearest above the digest",
			managers: managers,
			document: nearerVersion,
			findings: 1,
			want:     []string{"has no BUBBLEWRAP_VERSION line above it in its block", `"OTHER_VERSION: 9.9.9"`},
			// The .deb digest whose version cannot be read is the finding, so it is no pin the audit
			// returns; the other two classes are untouched.
			kinds: []digestPinKind{digestPinReleaseAsset, digestPinDocker},
		},
		{
			name:     "an upper-case release-asset digest",
			managers: managers,
			document: document + "  # renovate: datasource=github-release-attachments depName=example/tool digestVersion=v1.0.0\n" +
				"  EXAMPLE_SHA256: \"" + strings.Repeat("ABCDEF01", 8) + "\"\n",
			findings: 1,
			want:     []string{"no customManager that scans .github/workflows/ci.yml captures the GitHub release asset's digest"},
		},
		{
			name:     "a run of hexadecimal digits that is no SHA-256",
			managers: managers,
			document: document + "  MYSTERY_" + strings.Repeat("a1", 64) + "\n",
			findings: 1,
			want:     []string{"is a run of 128 hexadecimal characters, want the 64 of a SHA-256"},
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

			for _, kind := range []digestPinKind{digestPinReleaseAsset, digestPinDocker, digestPinDeb} {
				if tc.kinds != nil && !slices.Contains(tc.kinds, kind) {
					continue
				}

				if !slices.Contains(kinds, kind) {
					t.Errorf("digestPinAudit classified the fixture's pins as %v, which holds no %s: every case reads all three classes", kinds, kind)
				}
			}

			if len(findings) != tc.findings {
				t.Errorf("digestPinAudit reported %d findings, want %d: %v", len(findings), tc.findings, findings)
			}

			for _, want := range tc.want {
				if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, want) }) {
					t.Errorf("no finding mentions %q: %v", want, findings)
				}
			}
		})
	}
}
