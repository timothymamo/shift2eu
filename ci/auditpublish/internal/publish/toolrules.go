package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// ToolOutputs are the checks job's raw tool outputs the publish program reads
// from the decrypted checks-publish archive (issue #1044, ADR 0040's
// amendment, decision B0a), keyed by their slash-separated path under the
// checks' results: the names of ToolOutputNames, and every
// BinaryVulnerabilitiesDir/<archive>.json. A key that is missing is an output
// the run did not keep.
type ToolOutputs map[string][]byte

// The fixed paths of the tool outputs, under the checks' results.
const (
	toolZizmor      = "workflows/zizmor.json"
	toolActionlint  = "workflows/actionlint.json"
	toolScorecard   = "scorecard/scorecard.json"
	toolGovulncheck = "govulncheck/module.json"
	toolOSVScanner  = "osv-scanner/scan.json"
	toolImage       = "image-scan/image.json"
	toolSBOM        = "image-scan/sbom.json"
	toolGitleaks    = "gitleaks/history.json"
)

// ToolOutputNames are the fixed tool outputs CheckToolRules reads, besides the
// binary archives' (BinaryVulnerabilitiesDir).
var ToolOutputNames = []string{
	toolZizmor, toolActionlint, toolScorecard, toolGovulncheck,
	toolOSVScanner, toolImage, toolSBOM, toolGitleaks,
}

// BinaryVulnerabilitiesDir is the folder of govulncheck's binary-mode
// outputs, one <archive>.json per release archive.
const BinaryVulnerabilitiesDir = "binary-vulnerabilities"

// maxToolJSONDepth bounds the nesting the parser follows in a tool's output:
// govulncheck's advisories and zizmor's locations nest deeper than the
// result's schema, which keeps maxJSONDepth.
const maxToolJSONDepth = 64

// The tools' rule prefixes, and the placeholder the skill gives an id that
// folds to nothing (decision B6).
const (
	zizmorPrefix     = "zizmor:"
	actionlintPrefix = "actionlint:"
	scorecardPrefix  = "scorecard:"
	gitleaksPrefix   = "gitleaks:"
	offShapeID       = "off-shape-id"
)

// The scorecard scores that make a check a finding (decision B4): 10 is a
// pass, and -1 an inconclusive check, a limit rather than a finding.
const (
	minFindingScore = 0
	maxFindingScore = 9
)

// CheckToolRules refuses, with CheckToolRule (ErrResultInvalid), a result
// one of whose findings, private ones included, carries a tool's rule the
// tool's own output does not report for it (issue #1044, decisions B1 to B7):
//
//   - workflows: zizmor's audit ident (a hit not marked ignored) or
//     actionlint's kind, folded as the skill folds an id, for the finding's
//     file; the placeholder zizmor:off-shape-id or actionlint:off-shape-id
//     only for a file that tool reported a hit for;
//   - scorecard: a check of scorecard's output with a score from 0 to 9;
//     scorecard-admin: never, since those checks are not run;
//   - dependencies: an advisory govulncheck's module scan reported a finding
//     of, or osv-scanner reported, or one of that advisory's own aliases;
//     binary-vulnerabilities the same of the binary scans; image-scan a
//     vulnerability trivy reported for the image or its SBOM, or one of its
//     vendor ids;
//   - history-secrets: gitleaks' rule id, folded, for the finding's commit
//     (its file), and the anchor empty or the file gitleaks named in that
//     commit; gitleaks:off-shape-id only for a commit gitleaks reported.
//
// A tool output that is missing or no JSON gives no pairs, so it refuses only
// a finding that needs it. Every other check keeps the shape check alone. The
// pairs never leave the function, and a refusal names the finding's field
// path, never its rule, file, anchor or commit.
func CheckToolRules(r Result, out ToolOutputs) error {
	reported := readToolOutputs(out)

	for i, f := range r.Findings {
		if !reported.binds(f) {
			return refusal(CheckToolRule, "findings["+strconv.Itoa(i)+"].rule: not reported by its tool")
		}
	}

	return nil
}

// fileRule is a rule a tool reported for one file (or, for gitleaks, one
// commit).
type fileRule struct {
	rule string
	file string
}

// toolReports are the pairs the tools' outputs report.
type toolReports struct {
	// workflowRules are zizmor's and actionlint's (rule, file) pairs, and
	// workflowFiles the files each tool reported a hit for, keyed by the
	// tool's prefix and the file.
	workflowRules map[fileRule]bool
	workflowFiles map[fileRule]bool
	// scorecardChecks are the checks with a score from 0 to 9.
	scorecardChecks map[string]bool
	// The advisory ids and their aliases, per check.
	dependencies map[string]bool
	binaries     map[string]bool
	images       map[string]bool
	// secretRules are gitleaks' (rule, commit) pairs, secretFiles its
	// (rule, commit + file) pairs, and secretCommits the commits it
	// reported.
	secretRules   map[fileRule]bool
	secretFiles   map[fileRule]bool
	secretCommits map[string]bool
}

// readToolOutputs reads every tool output into its pairs.
func readToolOutputs(out ToolOutputs) toolReports {
	t := toolReports{
		workflowRules:   map[fileRule]bool{},
		workflowFiles:   map[fileRule]bool{},
		scorecardChecks: map[string]bool{},
		dependencies:    map[string]bool{},
		binaries:        map[string]bool{},
		images:          map[string]bool{},
		secretRules:     map[fileRule]bool{},
		secretFiles:     map[fileRule]bool{},
		secretCommits:   map[string]bool{},
	}

	t.readZizmor(out[toolZizmor])
	t.readActionlint(out[toolActionlint])
	t.readScorecard(out[toolScorecard])
	readGovulncheck(out[toolGovulncheck], t.dependencies)
	readOSVScanner(out[toolOSVScanner], t.dependencies)

	for name, data := range out {
		if dir, _, ok := strings.Cut(name, "/"); ok && dir == BinaryVulnerabilitiesDir {
			readGovulncheck(data, t.binaries)
		}
	}

	readTrivy(out[toolImage], t.images)
	readTrivy(out[toolSBOM], t.images)
	t.readGitleaks(out[toolGitleaks])

	return t
}

// binds reports whether f's rule is one its tool reported for it.
func (t toolReports) binds(f Finding) bool {
	switch f.Check {
	case "workflows":
		prefix := zizmorPrefix
		if strings.HasPrefix(f.Rule, actionlintPrefix) {
			prefix = actionlintPrefix
		}

		if strings.TrimPrefix(f.Rule, prefix) == offShapeID {
			return t.workflowFiles[fileRule{prefix, f.File}]
		}

		return t.workflowRules[fileRule{f.Rule, f.File}]
	case "scorecard":
		name, ok := strings.CutPrefix(f.Rule, scorecardPrefix)

		return ok && t.scorecardChecks[name]
	case "scorecard-admin":
		return false
	case "dependencies":
		return t.dependencies[f.Rule]
	case "binary-vulnerabilities":
		return t.binaries[f.Rule]
	case "image-scan":
		return t.images[f.Rule]
	case historySecretsCheck:
		if f.Rule == gitleaksPrefix+offShapeID {
			return t.secretCommits[f.File] && (f.Anchor == "" || t.anyFileIn(f.File, f.Anchor))
		}

		if !t.secretRules[fileRule{f.Rule, f.File}] {
			return false
		}

		return f.Anchor == "" || t.secretFiles[fileRule{f.Rule, f.File + "\x00" + f.Anchor}]
	default:
		return true
	}
}

// anyFileIn reports whether gitleaks named file in commit under any rule.
func (t toolReports) anyFileIn(commit, file string) bool {
	for pair := range t.secretFiles {
		if pair.file == commit+"\x00"+file {
			return true
		}
	}

	return false
}

// readZizmor reads zizmor's json-v1 output: an array of findings, each with
// its ident and locations, of which a finding marked ignored is none. A
// location's file is its symbolic key's Local verbatim_path, or given_path in
// older versions, with a leading ./ dropped.
func (t toolReports) readZizmor(data []byte) {
	for _, hit := range toolArray(data) {
		if ignored, ok := member(hit, "ignored"); ok && ignored.kind == jsonBool && ignored.boolean {
			continue
		}

		ident, ok := stringMember(hit, "ident")
		if !ok {
			continue
		}

		locations, _ := member(hit, "locations")
		for _, loc := range locations.items {
			local, ok := path(loc, "symbolic", "key", "Local")
			if !ok {
				continue
			}

			for _, key := range []string{"verbatim_path", "given_path"} {
				if file, ok := stringMember(local, key); ok {
					t.addWorkflow(zizmorPrefix, ident, file)
				}
			}
		}
	}
}

// readActionlint reads actionlint's {{json .}} output: an array of errors,
// each with its kind and filepath.
func (t toolReports) readActionlint(data []byte) {
	for _, hit := range toolArray(data) {
		kind, okKind := stringMember(hit, "kind")
		file, okFile := stringMember(hit, "filepath")

		if okKind && okFile {
			t.addWorkflow(actionlintPrefix, kind, file)
		}
	}
}

// addWorkflow records a workflow tool's hit of id on file.
func (t toolReports) addWorkflow(prefix, id, file string) {
	file = strings.TrimPrefix(file, "./")
	t.workflowRules[fileRule{prefix + foldToolID(id), file}] = true
	t.workflowFiles[fileRule{prefix, file}] = true
}

// readScorecard reads scorecard's JSON output: its checks, each with its
// name and score.
func (t toolReports) readScorecard(data []byte) {
	top, ok := toolValue(data)
	if !ok {
		return
	}

	checks, _ := member(top, "checks")
	for _, check := range checks.items {
		name, okName := stringMember(check, "name")
		score, okScore := member(check, "score")

		if !okName || !okScore || score.kind != jsonNumber {
			continue
		}

		n, err := strconv.Atoi(score.text)
		if err == nil && n >= minFindingScore && n <= maxFindingScore {
			t.scorecardChecks[name] = true
		}
	}
}

// readGovulncheck reads govulncheck's -format json stream into ids: the
// advisory of every finding element, and the aliases of that advisory's own
// osv element. An osv element no finding names is no report: govulncheck
// lists every advisory of the required modules.
func readGovulncheck(data []byte, ids map[string]bool) {
	values, err := parseJSONStream(data, maxToolJSONDepth)
	if err != nil {
		return
	}

	reported := map[string]bool{}

	for _, v := range values {
		if id, ok := path(v, "finding", "osv"); ok && id.kind == jsonString {
			reported[id.text] = true
		}
	}

	for id := range reported {
		ids[id] = true
	}

	for _, v := range values {
		osv, ok := member(v, "osv")
		if !ok {
			continue
		}

		if id, ok := stringMember(osv, "id"); ok && reported[id] {
			addStrings(ids, osv, "aliases")
		}
	}
}

// readOSVScanner reads osv-scanner's JSON output into ids: every
// vulnerability's id and aliases, and every group's ids and aliases.
func readOSVScanner(data []byte, ids map[string]bool) {
	top, ok := toolValue(data)
	if !ok {
		return
	}

	results, _ := member(top, "results")
	for _, result := range results.items {
		packages, _ := member(result, "packages")
		for _, pkg := range packages.items {
			vulns, _ := member(pkg, "vulnerabilities")
			for _, vuln := range vulns.items {
				if id, ok := stringMember(vuln, "id"); ok {
					ids[id] = true
				}

				addStrings(ids, vuln, "aliases")
			}

			groups, _ := member(pkg, "groups")
			for _, group := range groups.items {
				addStrings(ids, group, "ids")
				addStrings(ids, group, "aliases")
			}
		}
	}
}

// readTrivy reads trivy's schema-2 JSON output into ids: every
// vulnerability's id and vendor ids.
func readTrivy(data []byte, ids map[string]bool) {
	top, ok := toolValue(data)
	if !ok {
		return
	}

	results, _ := member(top, "Results")
	for _, result := range results.items {
		vulns, _ := member(result, "Vulnerabilities")
		for _, vuln := range vulns.items {
			if id, ok := stringMember(vuln, "VulnerabilityID"); ok {
				ids[id] = true
			}

			addStrings(ids, vuln, "VendorIDs")
		}
	}
}

// readGitleaks reads gitleaks' JSON report: an array of leaks, of which only
// the rule id, the commit and the file are read, never the match or the
// secret.
func (t toolReports) readGitleaks(data []byte) {
	for _, leak := range toolArray(data) {
		ruleID, okRule := stringMember(leak, "RuleID")
		commit, okCommit := stringMember(leak, "Commit")
		file, okFile := stringMember(leak, "File")

		if !okRule || !okCommit {
			continue
		}

		rule := gitleaksPrefix + foldToolID(ruleID)
		t.secretRules[fileRule{rule, commit}] = true
		t.secretCommits[commit] = true

		if okFile {
			t.secretFiles[fileRule{rule, commit + "\x00" + file}] = true
		}
	}
}

// foldToolID is the skill's fold of a tool's id into a rule's slug ("A tool
// id outside its check's shape"): lowercase, every byte other than an ASCII
// letter or digit a hyphen, runs of hyphens folded and both ends trimmed, and
// a slug over 64 bytes cut to its first 55, trailing hyphens trimmed, with a
// hyphen and the first 8 hex digits of the SHA-256 of the original id. An id
// already in shape folds to itself.
func foldToolID(id string) string {
	var b strings.Builder

	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}

		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)

			continue
		}

		if s := b.String(); s != "" && s[len(s)-1] != '-' {
			b.WriteByte('-')
		}
	}

	slug := strings.TrimRight(b.String(), "-")
	if len(slug) <= maxSlugRuleBytes {
		return slug
	}

	sum := sha256.Sum256([]byte(id))

	return strings.TrimRight(slug[:55], "-") + "-" + hex.EncodeToString(sum[:4])
}

// toolValue parses a tool's output as one JSON value.
func toolValue(data []byte) (jsonValue, bool) {
	values, err := parseJSONStream(data, maxToolJSONDepth)
	if err != nil || len(values) != 1 {
		return jsonValue{}, false
	}

	return values[0], true
}

// toolArray returns the items of a tool's output that is one JSON array.
func toolArray(data []byte) []jsonValue {
	v, ok := toolValue(data)
	if !ok || v.kind != jsonArray {
		return nil
	}

	return v.items
}

// member returns the value of an object's first member named key.
func member(v jsonValue, key string) (jsonValue, bool) {
	if v.kind != jsonObject {
		return jsonValue{}, false
	}

	for _, m := range v.members {
		if m.key == key {
			return m.value, true
		}
	}

	return jsonValue{}, false
}

// stringMember returns an object's member named key when it is a valid
// string.
func stringMember(v jsonValue, key string) (string, bool) {
	m, ok := member(v, key)
	if !ok || m.kind != jsonString || m.invalid {
		return "", false
	}

	return m.text, true
}

// path follows keys from v, one object member at a time.
func path(v jsonValue, keys ...string) (jsonValue, bool) {
	for _, key := range keys {
		next, ok := member(v, key)
		if !ok {
			return jsonValue{}, false
		}

		v = next
	}

	return v, true
}

// addStrings adds every valid string of v's array member key to ids.
func addStrings(ids map[string]bool, v jsonValue, key string) {
	list, ok := member(v, key)
	if !ok || list.kind != jsonArray {
		return
	}

	for _, item := range list.items {
		if item.kind == jsonString && !item.invalid {
			ids[item.text] = true
		}
	}
}
