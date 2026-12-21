package publish

// The core's constants (ADR 0040, "The publish program's core").
const (
	// SchemaVersion is the one result schema the core reads.
	SchemaVersion = 2

	// MaxResultBytes is the largest result the core reads: 4 MiB.
	MaxResultBytes = 4 << 20

	// FindingLimit is the most findings a result may hold. A result over it
	// is refused whole, never truncated.
	FindingLimit = 100

	// ModelName is the model the audit runs, as the report's Scope names it:
	// the core's constant, never the result's.
	ModelName = "claude-fable-5-2"

	// ModelEffort is the model's effort, as the report's Scope names it.
	ModelEffort = "high"
)

// GapThresholdDays is the gap threshold: the longest month, 31 days, plus 7
// days of slack, for the cron 17 4 3 * *. The report's gap line is stated in
// it, and test/architecture holds it to this one integer literal.
const GapThresholdDays = 38

// historySecretsCheck is the check id of gitleaks on the history: every
// finding of it is a draft advisory naming the commit and the rule only.
const historySecretsCheck = "history-secrets"

// checkNames lists every check id in the coverage table's order, with the name
// the table renders it by.
var checkNames = []struct{ id, name string }{
	{"dependencies", "govulncheck (source) and osv-scanner"},
	{historySecretsCheck, "gitleaks on the full history"},
	{"workflows", "zizmor and actionlint"},
	{"scorecard", "OpenSSF scorecard"},
	{"scorecard-admin", "OpenSSF scorecard checks that need admin read"},
	{"release-integrity", "Release checksums, attestations and signatures"},
	{"image-pull", "Image pulls from GHCR"},
	{"binary-vulnerabilities", "govulncheck on the release binaries"},
	{"image-scan", "trivy on the image and its SBOM"},
	{"image-runtime", "The image's runtime settings"},
	{"hostile-inventories", "The CLI on hostile inventory files"},
	{"fuzzing", "Fuzzing of the committed `Fuzz*` targets"},
	{"supply-chain", "Supply-chain reads"},
	{"tree-review", "The security-audit checklist on the whole tree"},
	{"agent-surface", "What the agents may run"},
}

// globalChecks are the checks whose findings belong to the whole repository
// or release, a score or an advisory id: their fingerprint leaves the file and
// the anchor out (fingerprintInput).
var globalChecks = map[string]bool{
	"scorecard":              true,
	"scorecard-admin":        true,
	"dependencies":           true,
	"binary-vulnerabilities": true,
	"image-scan":             true,
}

// checkClasses classifies every check of checkNames explicitly (issue #1067's
// review): true for a tool-bound check, whose rule is a tool's own id (the
// named cases of validRule and binds), false for a judged one, whose rule is
// a free slug the model words afresh each run. A check missing here has no
// class (checkClass), and the core then treats it as tool-bound: it keeps its
// rule. TestCheckClassPinsEveryCheck ties this table to checkNames, validRule
// and binds.
var checkClasses = map[string]bool{
	"release-integrity":      false,
	"image-pull":             false,
	"image-runtime":          false,
	"hostile-inventories":    false,
	"fuzzing":                false,
	"supply-chain":           false,
	"tree-review":            false,
	"agent-surface":          false,
	"workflows":              true,
	"scorecard":              true,
	"scorecard-admin":        true,
	"dependencies":           true,
	"binary-vulnerabilities": true,
	"image-scan":             true,
	historySecretsCheck:      true,
}

// checkClass returns check's class from checkClasses: toolBound is true for a
// tool-bound check, and ok is false for a check the table does not list.
func checkClass(check string) (toolBound, ok bool) {
	toolBound, ok = checkClasses[check]

	return toolBound, ok
}

// isJudgedCheck reports whether check is one the model judges, its rule a
// label the model words afresh each run: release-integrity, image-pull,
// image-runtime, hostile-inventories, fuzzing, supply-chain, tree-review and
// agent-surface. Their fingerprint leaves the rule out (fingerprintInput,
// issue #1067). It fails closed: a check checkClass does not know is not
// judged, so it keeps its rule.
func isJudgedCheck(check string) bool {
	toolBound, ok := checkClass(check)

	return ok && !toolBound
}

// scorecardChecks is the closed list of OpenSSF scorecard check names a
// scorecard rule may carry, in scorecard's own letter case.
var scorecardChecks = map[string]bool{
	"Binary-Artifacts":       true,
	"Branch-Protection":      true,
	"CI-Tests":               true,
	"CII-Best-Practices":     true,
	"Code-Review":            true,
	"Contributors":           true,
	"Dangerous-Workflow":     true,
	"Dependency-Update-Tool": true,
	"Fuzzing":                true,
	"License":                true,
	"Maintained":             true,
	"Packaging":              true,
	"Pinned-Dependencies":    true,
	"SAST":                   true,
	"SBOM":                   true,
	"Security-Policy":        true,
	"Signed-Releases":        true,
	"Token-Permissions":      true,
	"Vulnerabilities":        true,
	"Webhooks":               true,
}

// whyNotRun maps each why id to the coverage it renders.
var whyNotRun = map[string]string{
	"needs-admin-read": "not run (needs admin read)",
	"no-fuzz-targets":  "not run (no `Fuzz*` targets)",
	"timed-out":        "not run (timed out)",
	"tool-failed":      "not run (tool failed)",
	"results-missing":  "not run (results missing)",
	"read-refused":     "not run (read refused)",
	"image-not-pulled": "not run (image not pulled)",
	"declined":         "not run (declined)",
}

// toolNames is the closed list of tools a result may name.
var toolNames = map[string]bool{
	"actionlint":  true,
	"age":         true,
	"claude-code": true,
	"cosign":      true,
	"gitleaks":    true,
	"go":          true,
	"govulncheck": true,
	"osv-scanner": true,
	"scorecard":   true,
	"trivy":       true,
	"zizmor":      true,
}

// severityRank is the five severities, most severe first: the order the
// findings tables sort by. Any other value is unknown.
var severityRank = map[string]int{
	"critical":      0,
	"high":          1,
	"medium":        2,
	"low":           3,
	"informational": 4,
}

// privateSeverities are the severities that are always private.
var privateSeverities = map[string]bool{
	"critical": true,
	"high":     true,
	"medium":   true,
}

// categories is the closed category vocabulary: true for the four private
// categories. Any other value is unknown, so private.
var categories = map[string]bool{
	"injection":                true,
	"authentication bypass":    true,
	"credential exposure":      true,
	"remote code execution":    true,
	"supply chain":             false,
	"dependency vulnerability": false,
	"configuration":            false,
	"hardening":                false,
	"denial of service":        false,
	"information disclosure":   false,
}

// isCheckID reports whether id is one of the fifteen check ids.
func isCheckID(id string) bool {
	for _, c := range checkNames {
		if c.id == id {
			return true
		}
	}

	return false
}
