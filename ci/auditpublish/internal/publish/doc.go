// Package publish is the model-free core of the scheduled security audit's
// publish job (PRD #175 milestone 2, ADR 0040, "The publish program's core"):
// it decides what the audit publishes and renders it, and does no I/O.
//
// It validates the model's structured result fail-closed (ParseResult: the
// schema, its caps, printable ASCII as the only text a field holds, unknown
// and duplicate fields, the finding limit, each check's rule shape and the
// anchor's), places
// each finding public or private from its check, severity, confirmation and
// category alone (Place), computes its fingerprint from its check, rule, file
// and anchor (the file and anchor left out for a global check, issue #1042;
// the rule left out for a check the model judges, issue #1067),
// plain for a public finding and an HMAC with the fingerprint key for a
// private one, refuses two findings with one fingerprint, derives each public
// finding's status and drops a recorded false positive from the previous
// merged report, lists each finding a dismissal dropped by its fingerprint and
// check id alone (the Suppressed findings section, issue #1071), keeps the public row of a finding that turns private,
// derives the per-check coverage from a fixed vocabulary,
// escapes every model-written text into a code span or a fenced code block,
// renders the report and the fixed branch, pull request and commit templates,
// reads the previous report's findings table back (PublicFindings), returns
// the rows of it that the run's own report, by the same plan, holds open
// (OpenFindings) and renders the security issue of a merged public finding (RenderIssue),
// renders a private finding's draft advisory (PrivateFindings,
// RenderAdvisory: the only text that holds a finding's evidence) and reads
// and sets the status line an advisory tracks its finding by
// (ParseAdvisoryStatus, SetAdvisoryStatus, AdvisoryFingerprint),
// flags a gap in the schedule against GapThresholdDays, decides whether the
// schedule is stale against the same threshold (CheckStaleness: the
// workflow's state, its schedule trigger, its latest counted run or, without
// one, the clone's depth and the commit that added the schedule, each date
// within a day's clock skew ahead, at a time its caller passes; it names a
// state only when it is one the workflows API reports, and tells any other as
// an unknown state, never its value; PRD #175 milestone 3), scans every text it
// would publish for tokens, keys and encoded runs, and maps each outcome to an
// exit code and one summary line that holds no finding's text: the class's
// words and the failed check's, from the fixed list of checks (FailedCheck,
// Refuse) the core, the GitHub side and the entry point mark their refusals
// with (issue #640).
//
// CheckToolRules binds a finding's tool rule to the tool's own output the
// checks job kept (ToolOutputs, issue #1044): zizmor's and actionlint's hits
// per file, scorecard's scored checks, the advisories govulncheck, osv-scanner
// and trivy reported and their own aliases, and gitleaks' rules per commit and
// file, each tool's id folded as the skill folds it. Its pairs stay inside it,
// and its refusal names the finding's field path alone.
//
// The package opens no file and no connection, reads no environment variable
// and no clock, and starts no process: ci/auditpublish, its entry point, reads
// the result, the merged reports, the run's variables and the fingerprint key,
// runs gitleaks and calls GitHub, and passes the core what it read. Its errors
// name a field and a rule, never a value.
package publish
