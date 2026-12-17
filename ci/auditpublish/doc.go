// Command auditpublish is the scheduled security audit's publish program
// (PRD #175 milestone 2, ADR 0040, "The publish program's GitHub side"), run
// by the audit workflow's model and publish jobs. It has four subcommands,
// the workflow's three and the skills' staleness check:
//
//   - artifacts -job model|publish -gh <path> -tmp <dir>: lists the run's
//     artifacts and fails unless they are exactly the ones the job expects;
//     then writes the artifacts the job downloads, in its download order, as
//     a JSON array of their names, IDs and digests, to <dir>/artifact.json
//     (O_EXCL, mode 0600; a path that exists is outcome 9), which the
//     workflow's download step binds to. A refusal writes nothing.
//   - image -result <path> -tools <dir> -gh <path> -tmp <dir>: on a read-only client with
//     the job's token, checks that the result's tag is the repository's latest
//     release and that its image digest has the release workflow's provenance
//     attestation.
//   - publish -result <path> -reports <dir> -tools <dir> -gh <path> -gitleaks
//     <path> -tmp <dir>: files each private finding's draft advisory, the report's pull
//     request and the issues of the previous report's open public findings,
//     every text scanned before the first write. A creation GitHub refuses
//     as the run's first advisory write publishes the report as not filed
//     and ends with outcome 5; one refused after an earlier advisory write
//     ends with outcome 8, before the report. image and publish also require
//     -tools <dir>, the decrypted checks-publish archive (decision B0a):
//     every tool rule of the result must be one its tool's own output there
//     reports for its file, commit or check (publish.CheckToolRules, issue
//     #1044), checked by image before its first gh call and by publish again
//     after reading the result, before any GitHub call; a refused rule is
//     result refused (exit 3), named in fixed words.
//   - staleness -workflow <path> -state <path> -runs <path> -added <path>
//     -shallow <path>: the release-tag and dispatch skills' check that the
//     audit's schedule still runs (PRD #175 milestone 3, ADR 0040). It reads
//     the five files the caller's own gh and git wrote, asks the core
//     (publish.CheckStaleness) at the current time, and prints one line to
//     standard output alone: "audit schedule alive" (exit 0), the core's
//     reason, or "audit schedule unknown" and the input it could not read
//     (exit 1), a state that is no one state word of the workflows API
//     included; a bad command line is the configuration's line (exit 9). It
//     is dispatched first, before the secret-name refusal below, and reads no
//     variable at all, holds no token, starts no program and writes no step
//     summary: the rest of this paragraph's contract is the workflow's three
//     subcommands'.
//
// It reads the step's environment through one os.LookupEnv, passed to run:
// GH_TOKEN, which it hands to gh unread, GITHUB_SERVER_URL,
// GITHUB_REPOSITORY, GITHUB_RUN_ID and GITHUB_STEP_SUMMARY, for image and
// publish also GITHUB_SHA (40 lowercase hex), and for publish
// AUDIT_FINGERPRINT_KEY (32 bytes or more), and nothing else. image and
// publish refuse a GITHUB_SERVER_URL other than exactly https://github.com.
// Before anything else, the staleness check aside, it refuses to run when
// the App's private key, either age private key or the Claude Code token is
// set in its environment at all.
//
// It prints exactly one line, to standard output and appended to the step
// summary, and exits with that line's code. A refusal's line is
// "<class line>: <check>: see runbook", the check's words from the core's
// fixed list (issue #640); a usage error also writes one
// constant usage text to standard error. A step summary that is unset, not
// absolute or cannot be opened, written or closed fails the run closed: a run
// that would have passed prints the configuration line and exits 9 instead,
// and a failed run keeps its own line and code. No
// argument or environment value, API response, error text, finding text or
// count of private findings reaches any output. The logic is in
// ci/auditpublish/internal/github and the core, ci/auditpublish/internal/publish.
package main
