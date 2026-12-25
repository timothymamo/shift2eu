package check_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// The scheduled security audit's workflow (PRD #175 milestone 2, ADR 0040), and
// what check.AuditWorkflow reads it for.
//
// The accepted shape is testdata/auditworkflow/valid.yml, the workflow PR 5b
// adds as .github/workflows/scheduled-security-audit.yml: three jobs, two
// ciphertexts, and no secret where it does not belong. AuditWorkflow returns
// one message per problem and none for that shape. It reads the document with
// the strict line reader (test/internal/yamlread), as check.ReleasePleaseWorkflow
// and check.ReleaseWorkflow do, and refuses what it does not follow rather than
// guess at it. What it must hold:
//
//   - on: is a plain block whose triggers are workflow_dispatch:, with no
//     inputs:, and one schedule entry, the cron 17 4 3 * *: no other trigger,
//     so no push, pull_request, pull_request_target, workflow_run or
//     issue_comment (PRD #175 milestone 3, ADR 0040).
//   - The one guard condition, textually identical in every job's if: and in
//     the concurrency group:
//     github.ref == 'refs/heads/main' && github.run_attempt == 1 &&
//     (github.event_name == 'schedule' || github.triggering_actor ==
//     github.repository_owner). The group falls through to
//     format('skipped-{0}', github.run_id) for a run whose jobs will be
//     skipped, and cancel-in-progress is false.
//   - permissions: {} at the top level. Each job's scopes are exactly the ones
//     the accepted shape declares, never a write scope and never packages: or
//     id-token. The checks job's are contents, attestations, actions and
//     issues, each read; the model job's are contents and actions, the publish
//     job's contents, actions and attestations.
//   - Each job runs in the security-audit environment on ubuntu-26.04, with a
//     timeout-minutes below 360 and every step's timeout-minutes set. The model
//     job needs checks, the publish job needs model. The checks job refuses a
//     latest release tag that is no vMAJOR.MINOR.PATCH before it records it, as
//     the publish job's attestation step does.
//   - Every checkout is of ${{ github.sha }} with persist-credentials: false and
//     no sparse-checkout.
//   - Every action is pinned to a 40-hex commit with a version comment, except
//     the App token step's action, which is pinned the same way.
//   - No job declares outputs:, no step uses actions/cache, no script runs
//     set -x, and no document holds secrets[, toJSON(secrets) or
//     secrets: inherit.
//   - No ${{ }} reaches a run: body: values reach the shell through env: and
//     files alone.
//   - Each secret is read in exactly one place: CLAUDE_CODE_OAUTH_TOKEN in the
//     model step's step-level env:, AUDIT_MODEL_PRIVATE_KEY in the model job's
//     decrypt step's, AUDIT_PUBLISH_PRIVATE_KEY in the publish job's decrypt
//     step's, AUDIT_APP_PRIVATE_KEY in the publish job's App token step's
//     with:, and AUDIT_FINGERPRINT_KEY in the publish job's step-level env:.
//     The variables AUDIT_MODEL_PUBLIC_KEY, AUDIT_PUBLISH_PUBLIC_KEY and
//     AUDIT_APP_CLIENT_ID are read where the accepted shape reads them. The
//     checks job reads no secret at all, and github.token only in the
//     step-level env: of a step that reads GitHub's API, never in the model
//     job. The model step's env: holds no other secret and no GITHUB_TOKEN.
//   - The artifact hand-offs: the checks job's last steps encrypt its results
//     to vars.AUDIT_MODEL_PUBLIC_KEY and upload checks-result; the model job's
//     last steps encrypt its result to vars.AUDIT_PUBLISH_PUBLIC_KEY and upload
//     model-result. Both carry retention-days: 1, and nothing else is uploaded.
//     Each downloading job runs ci/auditpublish artifacts before it downloads,
//     and fails closed on a name it does not expect or one that appears twice.
//     The artifact's ID and digest are read from the file that check wrote
//     before the guard of their shape runs, so the guard is what no value of
//     another shape passes.
//   - The model job holds no check and runs no container: no step runs
//     gitleaks, govulncheck, osv-scanner, zizmor, actionlint, cosign, trivy or
//     scorecard, and none pulls or runs a docker image. The model-free step that
//     stops Docker, removes the stale Docker socket file the stopped
//     docker.socket leaves on the runner image, and removes the runner user's
//     sudo rule runs before the step that starts ci/auditrun, which runs the
//     sandbox preflight and the audit.
//     The model job reads the Claude Code pin file into the outputs its install
//     step's env: names, and that step is required (test/lint's install check,
//     issue #277).
//   - The model job fetches the audited commit itself, with /usr/bin/git by its
//     absolute path - init, fetch and checkout, and no line that runs git by the
//     bare word the shell resolves through PATH - and runs no action but the
//     artifact upload, the one known to run no post: step: an action's code
//     lives where the model session could have written it, and its post step
//     runs after the model step, by PATH lookup and with ACTIONS_RUNTIME_TOKEN
//     (issue #627). The fetch step's script is pinned exactly - set -euo
//     pipefail and its three commands - and git runs in no other step of the
//     job. No line of the job keeps git's config in its environment either: no
//     env: name of the job or of a step starts with GIT_. Its lines that name
//     /srv/audit/tools are an allow list, not a list of writing verbs: the
//     directory's creation, the three installs, the hardening step's stat lines
//     and the four lines that run the tools, and nothing else (issue #627's
//     third review finding).
//   - Every Go command after the step that runs go mod download carries
//     GOFLAGS=-mod=readonly GOPROXY=off.
//   - The generate GitHub App token step is in the publish job alone, pinned to
//     a commit, and asks for exactly four permissions: permission-contents,
//     permission-pull-requests, permission-issues and
//     permission-repository-advisories, each write, and no other permission
//     (ADR 0040's amendment, issues #986 and #1014). A missing input, an extra
//     one, a value other than write, a repeated key and a case variant of a key
//     are each refused by name. It runs after the checks job and before the
//     publish step.
//   - The publish job verifies the image's provenance attestation with
//     gh attestation verify, its --signer-workflow release.yml and its
//     --source-ref refs/tags/<tag>, before the step that trusts the digest, and
//     for the release's own image, ghcr.io/${GITHUB_REPOSITORY,,}.
//     gitleaks runs the stdin subcommand with --ignore-gitleaks-allow.
//   - No private key is written under /tmp or /run.
//   - Every tool version line has a # renovate: comment above it, and every
//     downloaded tool's SHA-256 line is 64 lower-case hex with a
//     digestVersion= comment of its own.
//   - A document the reader cannot follow, or an empty one, is refused.
//
// The checks job's rows 6 to 15 (PR 5c), added to the shapes above:
//
//   - Nine steps after actionlint, in this order: OpenSSF scorecard; Verify the
//     release's files, signature and attestations; Pull the image anonymously
//     by digest; govulncheck on the release binaries; trivy on the image and its
//     SBOM; Check the image's runtime settings; Run the CLI on hostile inventory
//     files; Fuzz the committed Fuzz targets; Supply-chain reads.
//   - The job's token, as GH_TOKEN in a step-level env:, only on the steps that
//     read GitHub's API: the record of the tag (row 1), zizmor (row 5),
//     scorecard (row 6), the release's verification (row 7) and the supply-chain
//     reads (row 15). No container step holds it, and neither do rows 8, 9 and
//     10, which read no API.
//   - Every container the job creates carries --read-only, --network none,
//     --cap-drop ALL and --security-opt no-new-privileges; row 14's is the only
//     one with a --tmpfs, exactly /scratch:rw,exec,nosuid,size=4g,mode=1777,
//     and it runs from a Go image pinned by @sha256: digest. Nowhere in the
//     workflow is a mount (-v, --volume, --mount), a docker.sock, a
//     --privileged container, --network host or a docker login.
//   - Four guards, each whole: row 7's tag shape, before ${tag} reaches a
//     command line; the image digest's shape in rows 8, 11 and 13; row 14's
//     fuzz target's package and name shape; row 15's ruleset ID shape.
//   - scorecard, cosign and trivy are pinned by version, SHA-256 and a
//     # renovate: comment like every other tool, and scorecard neither
//     publishes nor writes its report anywhere but the results directory; no
//     id-token is asked for.
//   - Every Go command after the module download runs offline: the binary-mode
//     govulncheck of row 9 carries GOFLAGS=-mod=readonly and GOPROXY=off, and
//     the fuzz container of row 14 is handed GOFLAGS and GOPROXY by its
//     docker create.
//
// The two causes left unnamed after PR 5c, which PRD #175's "A failed run is
// visible" wants named:
//
//   - Every tool download's checksum check is held whole: the pin is compared
//     with sha256sum under an if !, the branch's echo names the tool, its job
//     and the runbook step that puts it right, and the exit 1 fails the step.
//     Bare, the step fails with sha256sum's own line alone, which names no
//     cause. The three download steps, the checks job's, the model job's and
//     the publish job's, hold one guard per download, none left bare: the two
//     artifacts' zips are no tool pin, and their digest check is held
//     separately.
//   - docker start is called on a run container alone, the one docker create
//     made with the four flags: the staging container that receives the inputs
//     by docker cp and becomes the image by docker commit is never started.
//
// Round E closes the rest of PRD #175's "A failed run is visible" and the
// workflow's own time budget:
//
//   - A verification that fails is a finding about the release, not a check
//     that did not run. Row 7's five verifications - the checksum check, the
//     attestation of each release file, the image's signature, its provenance
//     and SBOM attestations' signatures, and the SBOM's own attestation -
//     record one branch: rc 124 as release-integrity timed-out, rc 1 (a
//     mismatch, a refused attestation, a refused signature) as
//     release-integrity verification-failed in the results, and any other
//     failure as release-integrity tool-failed. Both records in not-run.txt
//     stay what they are, so the model reads a mismatch as the release's
//     finding and not as a check that never ran.
//   - No step's own timeouts can reach its timeout-minutes, because a step's
//     timeout firing skips every later step, the encrypt step included. A
//     loop's `${SECONDS}` budget stops only the iterations that have not begun,
//     so the step's bound is the larger of the timeouts before the loop and the
//     budget plus one iteration's own timeouts, plus the timeouts after the
//     loop, and a step with no loop holds the sum of its `timeout <N>` values.
//     Row 7's 20-minute budget plus the 2 minutes of the iteration it had
//     begun before that budget are 22, past the 11 minutes of timeouts before
//     the loop, so with the 18 minutes after the loop 40 of its 50, row 8's
//     three timeouts 14 of its 15, row 9's 12-minute budget plus one scan's
//     7 minutes 19 of its 20, row 13's 12-minute budget plus one run's 6
//     minutes and the image's removal 19 of its 20, and row 14's 25-minute
//     budget plus one target's 16 minutes and the image's removal 42 of its 45.
//     A shell function's timeout counts once per call, so a function the step
//     calls many times must hold a budget of its own, and then the step's bound
//     is that budget plus one call's timeouts: row 15's read_api is 12 minutes
//     plus one read's 2, 14 of its 15, however many reads it makes. The checks
//     job's steps add up to 354, with the job's 5 minutes of set-up and post
//     steps inside its 359.
//   - Every step that can fail with a cause the box lists ends with an
//     `::error title=Audit <job>::<kind>: see runbook step <N>` line on that
//     failure, naming no secret and no finding's detail: the hardening step's
//     own commands, the model step that runs the launcher (an expired or
//     revoked token, the subscription's usage limit, a failed preflight and a
//     managed-settings path all read alike from its one constant line, so that
//     step names the class and only a real run tells them apart), the two
//     artifact steps (an unexpected artifact) and the publish step (a refused
//     publish). The three download steps' checksums, round D's guards, are the
//     box's tool-checksum cause and stay as they are.
//
// Round K's fixes, and what the checks job's own records mean:
//
//   - A check of several parts is no one verdict. Rows 7, 13 and 14 set
//     `ran_any=0` before their first part, mark `ran_any=1` right after each
//     part's exit is recorded (comments aside), and record the check as one that
//     did not run only when the flag is still 0 at the step's end:
//     `if [ "${ran_any}" -eq 0 ]; then echo "<check> tool-failed" >>
//     "${results}/not-run.txt"; fi`. A part that timed out or failed is a
//     `limits.txt` line of that check with its `.exit` file, inside a loop or
//     outside it, never a `not-run.txt` line: a run that hung the CLI, a target
//     that timed out and a release file whose attestation failed are results the
//     model reads, and the skill reads a check with any finding, and any
//     verification-failed.txt line, as one that ran. Row 7's unresolved image
//     digest is the same: a limits line, never "not run". The step-level
//     download, pull and staging failures before any part ran keep their
//     not-run records, since no part produced a result yet - row 7's download
//     only at the step's end, its why in a shell variable (round L).
//   - Every `not-run.txt` line of the checks job ends in a why id the publish
//     core's `whyNotRun` holds (ci/auditpublish/internal/publish/vocabulary.go),
//     and the check's own list of them is pinned equal to that map. A part the
//     release or the API answers in another shape - a ruleset ID that is no
//     number, a fuzz target of another shape - is a limits line, never a why.
//   - A checksums.txt that is not empty and holds no well-formed line is a
//     finding about the release: `release-integrity verification-failed` with
//     the limits line that says why, never a tool that failed.
//   - Row 15's budget skips go to `read-skipped.txt` with their own limits line,
//     never to `read-refused.txt`: nothing refused them, and the runbook sends
//     the maintainer to a permission only for a refused read.
//   - fit refuses a timeout it cannot read as whole minutes or seconds
//     (`timeout 1h`, `timeout -k 5 50m`, `timeout 1.5m`), a loop whose header it
//     cannot follow (a body on the header's own line, `do` on a line of its
//     own), an unbudgeted inner loop with a timeout inside a budgeted one, and a
//     timeout a command runs once per argument (`xargs`, `find -exec`).
//
// Round L's fixes, and what a part of a check that ran means:
//
//   - Row 7's download is no whole verdict either: its branches record a
//     `limits.txt` line and the why in a shell variable (`why=timed-out`,
//     `why=tool-failed`, `why=results-missing`), and the step's end writes the
//     one not-run line, `echo "release-integrity ${why:-tool-failed}" >>
//     "${results}/not-run.txt"`, only when `ran_any` is still 0. The image
//     half runs whatever the download did, so a download that failed beside a
//     verification-failed.txt line is that finding, never also a check that did
//     not run. A not-run.txt line inside a step's body is refused unless it is
//     right before that step's `exit 0` (a step-level failure before any part
//     ran, as rows 13 and 14 have).
//   - A run or a target counts as a part that ran only once it started: rows 13
//     and 14 set `ran_any=1` after the create's `continue` guard, so a create
//     that failed counts for nothing, and right after the start's exit is
//     recorded, where a run that began is a part of the check whatever its
//     exit. `ran_any=1` right after a `.create.exit` is refused.
//   - fit follows a loop word after `&&` or `;` as well (a header there is one it
//     must read or refuse), and counts a timeout inside a quoted `sh -c`
//     string: `sh -c 'timeout 50m true'` and
//     `find ... -exec sh -c 'timeout 50m true' \;` are timeouts of the step.
//     A timeout `xargs` or `find -exec`/`-execdir` runs once per argument is
//     refused whatever comes between the runner and the timeout.
//   - Row 13's finding-candidate limits line is held whole, as row 7's malformed
//     checksums record is.
//   - The check's list of why ids and the publish core's `whyNotRun` are pinned
//     equal in both directions.
//
// The check recognises each job's steps by name, and the accepted fixture's
// names are the closed list: a step the check's list does not hold is reported
// with its name, as is a step that is missing or out of order. Every message
// names the key, value, step, secret or artifact it is about: the cases below
// assert a part of that name.
//
// TestAuditWorkflow holds that none of that can change unseen: every case is a
// mutation of the accepted shape, and each must draw a message the accepted
// shape does not.

// auditWorkflowFixture is the accepted shape of the scheduled security audit's
// workflow, the file the repository test holds .github/workflows/
// scheduled-security-audit.yml to.
const auditWorkflowFixture = "testdata/auditworkflow/valid.yml"

// auditPrivilegedShell is the shell: value issue #1077 part 4 gives each of the
// fourteen sudo-capable model job steps: GitHub's default bash options with -p,
// so no start-up file runs while sudo still works. The line sits directly after
// the step's - name: line, before id:, timeout-minutes:, env: and run:.
const (
	auditPrivilegedShell     = "/usr/bin/bash --noprofile --norc -p -eo pipefail {0}"
	auditPrivilegedShellLine = "        shell: " + auditPrivilegedShell + "\n"
)

// auditGuard is the one guard condition: main only, a run's first attempt only,
// the schedule or the owner.
const auditGuard = "github.ref == 'refs/heads/main' && github.run_attempt == 1 && (github.event_name == 'schedule' || github.triggering_actor == github.repository_owner)"

// The texts the cases below replace, each exactly as the accepted fixture
// writes it: a case that mistypes one fails in mutate, not as a case that
// passes for the wrong reason.
const (
	auditConcurrencyGroup = "  group: ${{ " + auditGuard + " && 'scheduled-security-audit' || format('skipped-{0}', github.run_id) }}\n"
	auditCancelProgress   = "  cancel-in-progress: false\n"
	auditDispatchTrigger  = "  workflow_dispatch:\n"
	// auditScheduleTrigger is the one schedule trigger, its comment above it, and
	// auditCron is its one entry: the check holds the cron to that one value, so
	// a case that removes, doubles or changes it is a case of its own.
	auditScheduleTrigger = "  # Monthly, 04:17 UTC on the 3rd: the only place the cadence is set and the\n" +
		"  # only trigger that is no dispatch (PRD #175 milestone 3, ADR 0040, \"The\n" +
		"  # cadence and the values derived from it\").\n" +
		"  schedule:\n" +
		auditCron
	auditCron           = "    - cron: '17 4 3 * *'\n"
	auditCheckoutPin    = "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1"
	auditCheckoutUses   = "        uses: " + auditCheckoutPin + "\n"
	auditCheckoutRef    = "          ref: ${{ github.sha }}\n"
	auditNoCredentials  = "          persist-credentials: false\n"
	auditArtifactUpload = "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2"
	auditChecksIf       = "    timeout-minutes: 359\n    if: ${{ " + auditGuard + " }}\n"
	auditModelIf        = "    timeout-minutes: 215\n    if: ${{ " + auditGuard + " }}\n"
	auditPublishIf      = "    timeout-minutes: 90\n    if: ${{ " + auditGuard + " }}\n"
	// auditChecksPermissions is the checks job's permissions block, whose comment
	// no other job shares: the five read scopes rows 6 to 15 read GitHub with
	// (PR 5c, issue #660). No packages scope, because the image is pulled
	// anonymously, and no id-token: scorecard runs as the CLI, not the action.
	auditChecksPermissions = "    # GITHUB_TOKEN reads only: contents for the checkout, the release tag and the release download;\n" +
		"    # attestations for gh attestation verify (row 7); actions for scorecard's reads of the workflows'\n" +
		"    # runs (row 6); issues for Renovate's Dependency Dashboard and pull-requests for its open pull\n" +
		"    # requests (row 15). The image is public, so no packages scope: it is pulled anonymously (row 8).\n" +
		"    # Nothing here writes, and no read needs admin: what the token is refused is recorded \"not run\".\n" +
		"    permissions:\n" +
		"      contents: read\n" +
		"      attestations: read\n" +
		"      actions: read\n" +
		"      issues: read\n" +
		"      pull-requests: read\n"
	// auditPublishPermissions is the publish job's permissions block, whose
	// comment no other job shares.
	auditPublishPermissions = "    # artifacts, attestations for the image check. The audit App's token writes.\n" +
		"    permissions:\n" +
		"      contents: read\n" +
		"      actions: read\n" +
		"      attestations: read\n"
	// auditModelPermissions is the model job's permissions block, whose comment no
	// other job shares: the fetch is anonymous (the repository is public), so the
	// token reads actions alone, for the artifact listing and the download (the
	// second review finding of issue #627).
	auditModelPermissions = "    # GITHUB_TOKEN reads only actions, for the artifact listing and the download.\n" +
		"    # The fetch is anonymous: the repository is public, and no secret is in a job's env:.\n" +
		"    permissions:\n" +
		"      actions: read\n"
	// auditRecordStep is the checks job's first Go and API step, which the cases
	// that need a script anchor on.
	auditRecordStep = "      - name: Record the audited commit and the latest release tag\n" +
		"        timeout-minutes: 5\n"
	// The tools step's gitleaks pin, with its Renovate comment and the human
	// comment above it, and the publish job's copy of the same pin: every copy
	// of a version and digest is equal, so the constants differ only in the
	// context that makes each unique.
	auditChecksGitleaks = "          # Renovate bumps a version and its digest in one PR (CLAUDE.md rule 7).\n" +
		"          # renovate: datasource=github-releases depName=gitleaks/gitleaks\n" +
		"          GITLEAKS_VERSION: v8.30.0\n" +
		"          # renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.0\n" +
		"          GITLEAKS_SHA256: \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\n"
	auditPublishGitleaks = "          # renovate: datasource=github-releases depName=gitleaks/gitleaks\n" +
		"          GITLEAKS_VERSION: v8.30.0\n" +
		"          # renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.0\n" +
		"          GITLEAKS_SHA256: \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\n" +
		"        run: |\n"
	// auditModelKeyVar is the checks job's encryption step, the one place the
	// model key's public half is read, and the anchor the cases that put another
	// name in a checks-job env: use.
	auditModelKeyVar = "          AUDIT_MODEL_PUBLIC_KEY: ${{ vars.AUDIT_MODEL_PUBLIC_KEY }}\n"
	// auditActionlint is row 5's actionlint run, the pinned release the
	// download step checked, under its own timeout and with its exit recorded:
	// the anchor the cases that put a later Go command in its place use.
	auditActionlint = "/usr/bin/gnutimeout 5m actionlint -format '{{json .}}' > \"${out}/actionlint.json\" 2> \"${out}/actionlint.stderr\" || rc=$?\n"
	// auditChecksActionlintDigest is the download step's actionlint SHA-256 pin as
	// the accepted shape writes it, with the Renovate comment above it: the release
	// the step downloads, compares with it and puts on PATH for row 5 to run by the
	// word the shell resolves (issue #918, item 1). A case drops that pin alone and
	// pins() refuses the version it leaves behind; the version pin alone is no shape
	// the check refuses, so no constant holds it.
	auditChecksActionlintDigest = "          # renovate: datasource=github-release-attachments depName=kjanat/actionlint digestVersion=v1.17.1\n" +
		"          ACTIONLINT_SHA256: \"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee\"\n"
	// auditChecksActionlintDownload and auditChecksActionlintGuard are that
	// download: the curl of the release, and the guard that compares the archive
	// with the pin before the tar puts the binary on PATH. A download step without
	// either fetches an actionlint no pin covers, or fails with sha256sum's own
	// line, and row 5 runs whatever actionlint PATH then holds.
	auditChecksActionlintDownload = "          curl -fsSLo \"${RUNNER_TEMP}/actionlint.tar.gz\" \"https://github.com/kjanat/actionlint/releases/download/${ACTIONLINT_VERSION}/actionlint_${ACTIONLINT_VERSION#v}_linux_amd64.tar.gz\"\n"
	auditChecksActionlintGuard    = "          if ! echo \"${ACTIONLINT_SHA256}  ${RUNNER_TEMP}/actionlint.tar.gz\" | /usr/bin/gnusha256sum --check --strict -; then\n" +
		"            echo \"::error title=Audit checks::actionlint's checksum differs from its pin: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditChecksGitleaksCurl, auditChecksGitleaksGuard and
	// auditChecksGitleaksDownload are the checks job's gitleaks download as the
	// accepted shape writes it: the curl of the release, and the guard that compares
	// it with its pin before the tar puts the binary on PATH. The publish job
	// downloads the same release in the same words, and only the guard's ::error
	// line names the job, so the two are one text, the smallest the fixture holds
	// once: a case that drops one half puts the other back (issue #918, item 1).
	// auditChecksOsvScannerDownload, auditChecksZizmorDownload and their guards are
	// the checks job's other two downloads, each written in one place of the
	// fixture.
	auditChecksGitleaksCurl  = "          curl -fsSLo \"${RUNNER_TEMP}/gitleaks.tar.gz\" \"https://github.com/gitleaks/gitleaks/releases/download/${GITLEAKS_VERSION}/gitleaks_${GITLEAKS_VERSION#v}_linux_x64.tar.gz\"\n"
	auditChecksGitleaksGuard = "          if ! echo \"${GITLEAKS_SHA256}  ${RUNNER_TEMP}/gitleaks.tar.gz\" | /usr/bin/gnusha256sum --check --strict -; then\n" +
		"            echo \"::error title=Audit checks::gitleaks's checksum differs from its pin: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditChecksGitleaksDownload   = auditChecksGitleaksCurl + auditChecksGitleaksGuard
	auditChecksOsvScannerDownload = "          curl -fsSLo \"${RUNNER_TEMP}/osv-scanner\" \"https://github.com/google/osv-scanner/releases/download/${OSV_SCANNER_VERSION}/osv-scanner_linux_amd64\"\n"
	auditChecksOsvScannerGuard    = "          if ! echo \"${OSV_SCANNER_SHA256}  ${RUNNER_TEMP}/osv-scanner\" | /usr/bin/gnusha256sum --check --strict -; then\n" +
		"            echo \"::error title=Audit checks::osv-scanner's checksum differs from its pin: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditChecksZizmorDownload = "          curl -fsSLo \"${RUNNER_TEMP}/zizmor.tar.gz\" \"https://github.com/zizmorcore/zizmor/releases/download/${ZIZMOR_VERSION}/zizmor-x86_64-unknown-linux-gnu.tar.gz\"\n"
	auditChecksZizmorGuard    = "          if ! echo \"${ZIZMOR_SHA256}  ${RUNNER_TEMP}/zizmor.tar.gz\" | /usr/bin/gnusha256sum --check --strict -; then\n" +
		"            echo \"::error title=Audit checks::zizmor's checksum differs from its pin: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditWrapperBuild is the model job's own Go command, the wrapper's build.
	auditWrapperBuild = "GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-exec\" ./ci/auditexec\n"
	// auditGateBuild is the audit shell gate's build line in the accepted shape:
	// CGO_ENABLED=0 is an env assignment on the command, beside GOFLAGS and
	// GOPROXY, so the gate is installed root-owned with no host C library or cgo
	// code linked into it (issue #1063, ADR 0040).
	auditGateBuild             = "          CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	auditGateBuildWithoutCGO   = "          GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	auditGateBuildWithCGO      = "          CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	auditGateBuildSecondCGO    = "          CGO_ENABLED=0 CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	auditGateBuildCGOEnabled01 = "          CGO_ENABLED=01 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	auditGateBuildExtraAssign  = "          CGO_ENABLED=0 CC=gcc GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	// auditGateBuildSecondTrailingSlash is a second build of the audit gate in
	// the same step, spelled with a trailing slash on the package and no
	// CGO_ENABLED=0 on the command: the offline assignments are present, so no
	// other rule of the check refuses it, and it rebuilds the root-owned hook's
	// binary with cgo on before the install line (issue #1063).
	auditGateBuildSecondTrailingSlash = "          GOFLAGS=-mod=readonly GOPROXY=off go build -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate/\n"
	// auditGateBuildSecondModulePath is a second build of the audit gate in the
	// same step that names the package by its module path and writes the same
	// -o output (issue #1063).
	auditGateBuildSecondModulePath = "          GOFLAGS=-mod=readonly GOPROXY=off go build -o \"${RUNNER_TEMP}/audit-gate\" github.com/timothymamo/shift2eu/ci/auditgate\n"
	// auditGateBuildSecondWrapped is a second build of the audit gate in the
	// same step split over a \ continuation: its first line holds go build but
	// no -o or package, its second the -o value and package but no go build
	// (issue #1063, review round 3).
	auditGateBuildSecondWrapped = "          CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath \\\n" +
		"            -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	// auditGateBuildWrapped is the accepted line itself wrapped over a \
	// continuation: the check counts it as the one build but requires the
	// accepted line to appear as one raw line, so it is refused (issue #1063,
	// review round 3).
	auditGateBuildWrapped = "          CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath \\\n" +
		"            -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"
	// auditGateBuildCommented is a second build of the audit gate on a line whose
	// trimmed text starts with #, inside the multi-line double-quoted string of
	// the line before, so its command substitution runs: the check must count
	// comment lines rather than skip them (issue #1063, review round 3).
	auditGateBuildCommented = "          echo \"x\n" +
		"          #$(CGO_ENABLED=1 go build -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate)\"\n"
	// auditGateVersionCheck, auditGateCGOCheck and auditGatePathCheck are the
	// audit-gate binary check issue #1067 adds to the build step, immediately
	// after auditGateBuild. The coder copies these three lines into
	// .github/workflows/scheduled-security-audit.yml after the gate's build
	// line:
	//
	//	          GOFLAGS=-mod=readonly GOPROXY=off go version -m "${RUNNER_TEMP}/audit-gate" > "${RUNNER_TEMP}/audit-gate.version"
	//	          /usr/bin/grep -qxF $'\tbuild\tCGO_ENABLED=0' "${RUNNER_TEMP}/audit-gate.version"
	//	          /usr/bin/grep -qxF $'\tpath\tgithub.com/timothymamo/shift2eu/ci/auditgate' "${RUNNER_TEMP}/audit-gate.version"
	//
	// go version -m writes the binary's build info to a file under RUNNER_TEMP,
	// indenting every info line with a leading TAB, and the two fixed-string
	// whole-line greps require the lines <TAB>build<TAB>CGO_ENABLED=0 and
	// <TAB>path<TAB>github.com/timothymamo/shift2eu/ci/auditgate, failing the
	// step (set -e) when either line is absent. The greps call grep by its
	// absolute path /usr/bin/grep, root-owned on ubuntu-26.04, so no PATH
	// lookup can stand another program in for it. The check refuses a missing
	// check (naming go version -m and audit-gate), a check before the gate's
	// build (naming go version -m and that it comes before), and a check that
	// tests CGO_ENABLED=1 or another package's path (naming CGO_ENABLED=0 or
	// ci/auditgate).
	auditGateVersionCheck = "          GOFLAGS=-mod=readonly GOPROXY=off go version -m \"${RUNNER_TEMP}/audit-gate\" > \"${RUNNER_TEMP}/audit-gate.version\"\n"
	auditGateCGOCheck     = "          /usr/bin/grep -qxF $'\\tbuild\\tCGO_ENABLED=0' \"${RUNNER_TEMP}/audit-gate.version\"\n"
	auditGatePathCheck    = "          /usr/bin/grep -qxF $'\\tpath\\tgithub.com/timothymamo/shift2eu/ci/auditgate' \"${RUNNER_TEMP}/audit-gate.version\"\n"
	auditGateBinaryCheck  = auditGateVersionCheck + auditGateCGOCheck + auditGatePathCheck
	// auditWrapperID is the wrapper build step's id:, the name the hardening
	// step reads the step output bin-sha256 by (issue #1067).
	auditWrapperID = "        id: wrapper\n"
	// auditWrapperDigest is the wrapper build step's last two script lines: the
	// first assigns the digest of the two installed binaries in /srv/audit/bin to
	// a variable, so a failing sha256sum fails the step, and the second records
	// it as the step output bin-sha256, which the hardening step compares with a
	// fresh digest after the runner user's sudo rule is gone (issue #1067).
	auditWrapperDigest = "          bin_sha256=\"$(/usr/bin/gnusha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)\"\n" +
		"          echo \"bin-sha256=${bin_sha256}\" >> \"${GITHUB_OUTPUT}\"\n"
	// auditGateCGOCheckOne is a check that runs go version -m but looks for
	// CGO_ENABLED=1: it tests for the wrong build setting and is refused.
	auditGateCGOCheckOne = "          /usr/bin/grep -qxF $'\\tbuild\\tCGO_ENABLED=1' \"${RUNNER_TEMP}/audit-gate.version\"\n"
	// auditGatePathCheckOther is a check that looks for another package's path:
	// it never tests for ci/auditgate and is refused.
	auditGatePathCheckOther = "          /usr/bin/grep -qxF $'\\tpath\\tgithub.com/timothymamo/shift2eu/ci/auditexec' \"${RUNNER_TEMP}/audit-gate.version\"\n"
	// auditGateCGOBareCheck is the old shape of the CGO_ENABLED=0 check, which
	// calls grep by its bare name and resolves it through PATH: it is refused,
	// naming the absolute /usr/bin/grep the step must call (issue #1067).
	auditGateCGOBareCheck = "          grep -qxF $'\\tbuild\\tCGO_ENABLED=0' \"${RUNNER_TEMP}/audit-gate.version\"\n"
	// auditAppArmorStep is the model job's step whose run: block the cases that
	// change a run scalar's style use: it is one literal block of two lines.
	auditAppArmorStep = "      - name: Load the AppArmor profile for bubblewrap\n" +
		auditPrivilegedShellLine +
		"        timeout-minutes: 5\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          /usr/bin/sudo /usr/sbin/apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict\n" +
		"          /usr/bin/sudo /usr/bin/gnuln -sf /etc/apparmor.d/bwrap-userns-restrict /etc/apparmor.d/disable/bwrap-userns-restrict\n" +
		"          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n" +
		"          if ! profiles=\"$(/usr/bin/sudo /usr/bin/gnucat /sys/kernel/security/apparmor/profiles)\"; then\n" +
		"            echo \"::error title=Audit model::the loaded AppArmor profiles could not be read: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          if [ -z \"${profiles}\" ]; then\n" +
		"            echo \"::error title=Audit model::no AppArmor profile is loaded, want shift2eu-audit-bwrap alone: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          seen=\"\"\n" +
		"          while IFS= read -r line; do\n" +
		"            [ -n \"${line}\" ] || continue\n" +
		"            name=\"${line%% *}\"\n" +
		"            case \"${name}\" in\n" +
		"              bwrap|unpriv_bwrap|*//unpriv_bwrap|*//bwrap)\n" +
		"                echo \"::error title=Audit model::the AppArmor profile ${name} is still loaded: see runbook step 10\"\n" +
		"                exit 1\n" +
		"                ;;\n" +
		"            esac\n" +
		"            if [ \"${name}\" = \"shift2eu-audit-bwrap\" ]; then\n" +
		"              if [ -n \"${seen}\" ]; then\n" +
		"                echo \"::error title=Audit model::more than one shift2eu-audit-bwrap profile is loaded: see runbook step 10\"\n" +
		"                exit 1\n" +
		"              fi\n" +
		"              seen=\"${name}\"\n" +
		"            fi\n" +
		"          done <<< \"${profiles}\"\n" +
		"          if [ -z \"${seen}\" ]; then\n" +
		"            echo \"::error title=Audit model::no shift2eu-audit-bwrap profile is loaded, want exactly one: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          label=\"$(/usr/bin/bwrap --unshare-all --die-with-parent --ro-bind / / /usr/bin/gnucat /proc/self/attr/apparmor/current)\"\n" +
		"          if [ \"${label}\" != \"shift2eu-audit-bwrap (unconfined)\" ]; then\n" +
		"            echo \"::error title=Audit model::bubblewrap runs under AppArmor label ${label}, want shift2eu-audit-bwrap (unconfined): see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          if [ \"$(/usr/bin/sudo /usr/bin/gnucat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)\" != \"1\" ]; then\n" +
		"            echo \"::error title=Audit model::kernel.apparmor_restrict_unprivileged_userns is not 1: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditWrapperInstall is the model job's installation of the wrapper, root-owned
	// with mode 0555 beside the /srv/audit/tools directory its other tools live in
	// (finding M1 of issue #614's review): the anchor of the cases that install a
	// tool somewhere the runner's user can write.
	auditWrapperInstall = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-exec\" /srv/audit/bin/audit-exec\n"
	// auditGateInstallLine is the exact allowed installation of the shell gate
	// in the wrapper build step: the reviewer's case adds it to another step to
	// show the allow list is scoped to that step (issue #1067).
	auditGateInstallLine = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-gate\" /srv/audit/bin/audit-gate\n"
	// auditModelSocat is the model job's own dpkg line, the anchor of the case that
	// writes a $GITHUB_PATH entry in the model job: the install step's lines are
	// shared with the checks job, and this one is the model job's alone.
	auditModelSocat = "          /usr/bin/sudo /usr/bin/dpkg -i \"${dl}/bubblewrap.deb\" \"${dl}/socat.deb\"\n"
	// auditModelArtifactsCommand is the model job's artifact check, the one command
	// of the job that runs a program built from main before the model session: the
	// anchor of the cases that run it through a path the shell resolves. It names
	// gh by its absolute path, as the workflow does: a $(command -v gh) in a line
	// that names the tools directory is a command substitution the tools' allow
	// list refuses (the second review finding of issue #627).
	auditModelArtifactsCommand = "          if ! /srv/audit/tools/auditpublish artifacts -job model -gh /usr/bin/gh -tmp \"${RUNNER_TEMP}\"; then\n"
	// auditAgeInstall is the model job's installation of age, the line that puts
	// the checksummed tarball's binary into the root-owned directory: the anchor of
	// the cases that install it from anywhere else.
	auditAgeInstall = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/downloads/age/age\" /srv/audit/tools/age\n"
	// auditRunnerInstall and auditPublisherInstall are that line for the two
	// programs built from main, the go build -o outputs.
	auditRunnerInstall    = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/auditrun\" /srv/audit/tools/auditrun\n"
	auditPublisherInstall = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/auditpublish\" /srv/audit/tools/auditpublish\n"
	// auditModelPath is the one PATH the model job's steps carry once the model
	// session has run, its fetch step included: the image's own PATH puts
	// directories the runner's user can write (~/.local/bin, ~/.cargo/bin) ahead of
	// /usr/bin, so a write during the session could plant a program a later step
	// resolves by PATH, or a bash (issue #614's review round 2, issue #627).
	auditModelPath = "/usr/sbin:/usr/bin:/sbin:/bin"
	// auditModelPathEnv is the step-level env: head the model job's later steps and
	// its fetch step carry that PATH in, as the accepted fixture writes them.
	auditModelPathEnv = "        env:\n          PATH: " + auditModelPath + "\n"
	// auditHardeningStep is the model-free step that hardens the runner: it must
	// run before the sandbox preflight, which is inside the model step, and it
	// records each of its own commands' failure, so that a run fails with an
	// ::error naming the runbook step instead of with set -e's own line. It
	// removes the stale Docker socket file while sudo still works: stopping
	// docker.socket leaves the file on the runner image (issue #574).
	auditHardeningStep = "      - name: Stop Docker and remove the runner user's sudo rule\n" +
		auditPrivilegedShellLine +
		"        timeout-minutes: 5\n" +
		"        env:\n" +
		"          AUDIT_BIN_SHA256: ${{ steps.wrapper.outputs.bin-sha256 }}\n" +
		"          AUDIT_TOOLS_SHA256: ${{ steps.wrapper.outputs.tools-sha256 }}\n" +
		"          AUDIT_DIGEST_TOOLS_SHA256: ${{ steps.fetch.outputs.digest-tools-sha256 }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          rc=0\n" +
		auditDockerStop +
		"          /usr/bin/sudo /usr/bin/systemctl disable docker.service docker.socket || rc=$?\n" +
		auditDockerSocketRemoval +
		auditToolsDirOwners +
		auditToolsDirWant +
		auditToolsDirCheck +
		auditSudoRuleRemoval +
		"          if [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"::error title=Audit model::the runner could not be hardened: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          if /usr/bin/sudo -n /usr/bin/gnutrue 2> /dev/null; then\n" +
		"            echo \"::error title=Audit model::sudo still works: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		auditDigestToolsCheck +
		auditBinDigestLength +
		auditBinDigestCompare +
		auditToolsDigestCheck +
		auditDockerSocketCheck +
		auditDockerActiveCheck
	// auditDockerStop is the hardening step's stopping of Docker, the line the
	// case that moves the daemon check above the stop anchors on.
	auditDockerStop = "          /usr/bin/sudo /usr/bin/systemctl stop docker.service docker.socket || rc=$?\n"
	// auditDockerSocketRemoval is the hardening step's removal of the stale
	// Docker socket file, which stopping docker.socket leaves behind on the
	// runner image, and auditSudoRuleRemoval the removal of the runner user's
	// sudo rule that follows it (issue #574, ADR 0040). The socket file is
	// removed while sudo still works, and the existence check after both is what
	// still refuses a socket that is there.
	auditDockerSocketRemoval = "          /usr/bin/sudo /usr/bin/gnurm -f /var/run/docker.sock || rc=$?\n"
	auditSudoRuleRemoval     = "          /usr/bin/sudo /usr/bin/gnurm -f /etc/sudoers.d/runner || rc=$?\n"
	// auditDigestToolsCheck and auditToolsDigestCheck are the hardening step's
	// checks of the digest tools' digest, which the fetch step recorded before
	// any step could run sudo, and of the tools' digest, which the wrapper
	// build step recorded (issue #1071 parts 2 and 3b).
	auditDigestToolsCheck = "          [ \"${#AUDIT_DIGEST_TOOLS_SHA256}\" -eq 64 ]\n" +
		"          digest_tools_sha256=\"$(/usr/bin/gnusha256sum /usr/bin/gnusha256sum /usr/bin/gnucut | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)\"\n" +
		"          [ \"${digest_tools_sha256}\" = \"${AUDIT_DIGEST_TOOLS_SHA256}\" ]\n"
	auditToolsDigestCheck = "          [ \"${#AUDIT_TOOLS_SHA256}\" -eq 64 ]\n" +
		"          tools_sha256=\"$(/usr/bin/gnusha256sum /srv/audit/tools/age /srv/audit/tools/auditrun /srv/audit/tools/auditpublish | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)\"\n" +
		"          [ \"${tools_sha256}\" = \"${AUDIT_TOOLS_SHA256}\" ]\n"
	// auditBinDigestLength and auditBinDigestCompare are the hardening step's
	// three lines that check the two installed binaries are the ones the wrapper
	// build step digested: the digest is 64 hex characters long, a fresh digest
	// of the same two files is assigned first (so a failing sha256sum fails the
	// step) and equals it, after the runner user's sudo rule is gone so nothing
	// can change the root-owned files any more (issue #1067).
	auditBinDigestLength  = "          [ \"${#AUDIT_BIN_SHA256}\" -eq 64 ]\n"
	auditBinDigestCompare = "          bin_sha256=\"$(/usr/bin/gnusha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)\"\n" +
		"          [ \"${bin_sha256}\" = \"${AUDIT_BIN_SHA256}\" ]\n"
	// auditBinDigestCompareInline is the old single-line comparison, whose
	// failing command substitution set -e never sees inside the test's argument:
	// the hardening step that holds it instead of the assignment and comparison
	// is refused (issue #1067).
	auditBinDigestCompareInline = "          [ \"$(/usr/bin/gnusha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)\" = \"${AUDIT_BIN_SHA256}\" ]\n"
	// auditToolsDirOwners and auditToolsDirWant are the hardening step's stat of
	// the audit directory's owners and modes and the list it compares them with
	// (round L of issue #614's review): the two lines of the model job that name
	// /srv/audit/tools more than once and are allowed to, and the anchor of the
	// case that writes that stat in another shape.
	auditToolsDirOwners = "          owners=\"$(/usr/bin/gnustat -c '%U:%G %a %n' /srv /srv/audit /srv/audit/bin /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate /srv/audit/checks /srv/audit/tools /srv/audit/tools/age /srv/audit/tools/auditrun /srv/audit/tools/auditpublish)\"\n"
	auditToolsDirWant   = "          want=\"$(printf '%s\\n' 'root:root 755 /srv' 'root:root 755 /srv/audit' 'root:root 555 /srv/audit/bin' 'root:root 555 /srv/audit/bin/audit-exec' 'root:root 555 /srv/audit/bin/audit-gate' 'root:root 555 /srv/audit/checks' 'root:root 555 /srv/audit/tools' 'root:root 555 /srv/audit/tools/age' 'root:root 555 /srv/audit/tools/auditrun' 'root:root 555 /srv/audit/tools/auditpublish')\"\n"
	auditToolsDirCheck  = "          if [ \"${owners}\" != \"${want}\" ]; then\n" +
		"            echo \"::error title=Audit model::the audit directory's owners or modes are not as laid out: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditDockerSocketCheck is the hardening step's refusal of a Docker socket
	// still there after the step removed the file, and auditDockerActiveCheck its
	// refusal of a daemon still running: the removal of the file no longer shows
	// the daemon stopped, so the step asks systemd (issue #574, ADR 0040). Both
	// come after the removals and before the sandbox preflight.
	auditDockerSocketCheck = "          if [ -e /var/run/docker.sock ]; then\n" +
		"            echo \"::error title=Audit model::the Docker socket is still there: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditDockerActiveCheck = "          if /usr/bin/systemctl is-active --quiet docker.service docker.socket; then\n" +
		"            echo \"::error title=Audit model::Docker is still running: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"

	// auditModelEnv is the model step's shipped env: block, exact: its token and
	// integrity lines, whose end the cases that widen the env append to. The
	// canary is made in the script, never in env: (issue #1071 round 6).
	auditModelEnv = "          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n" +
		"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n"
	// auditDigestComment is the note above auditDigestRefusal in the accepted
	// shape's attestation step.
	auditDigestComment = "          # The digest is read as a string alone, and refused unless it is exactly the empty value (the run\n" +
		"          # pulled no image) or one sha256 digest: any other value, a newline in it included, would reach\n" +
		"          # the empty branch below as a not-pulled image otherwise. The step stands alone: it trusts no\n" +
		"          # earlier step to have read the digest.\n"
	// auditDigestRefusal is the attestation step's read of the digest as a string
	// alone, and its refusal of every value that is neither exactly the empty
	// value nor one sha256 digest, before the empty branch can take such a value
	// for a not-pulled image (review round 2, G3). The message a check owes for
	// the step that drops it names the jq that holds it, and so holds
	// select(type == "string").
	auditDigestRefusal = "          if ! digest=\"$(jq -er '.image_digest | select(type == \"string\") | select(. == \"\" or test(\"^sha256:[0-9a-f]{64}\\\\z\"))' \"${RUNNER_TEMP}/result.json\")\"; then\n" +
		"            echo \"::error title=Audit publish::the image digest is no string, no empty value and no sha256 digest: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditDigestRead is the unchecked read the attestation step held before
	// review round 2's G3, and the step the case that removes the refusal puts
	// in its place: any value, a newline in it included, becomes the digest then.
	auditDigestRead = "          digest=\"$(jq -er '.image_digest' \"${RUNNER_TEMP}/result.json\")\"\n"
	// auditTagShapeCheck is the attestation step's tag-shape check, and
	// auditTagShapeCommented a copy of it under comment lines, which no shell
	// runs: the case that moves the check below the verification leaves the
	// copy where the check stood.
	auditTagShapeCheck = "          if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n" +
		"            echo \"::error title=Audit publish::the tag's shape is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditTagShapeCommented = "          # if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n" +
		"          #   echo \"::error title=Audit publish::the tag's shape is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n" +
		"          #   exit 1\n" +
		"          # fi\n"
	// auditZipDigestLine is the model job's download step's check of the zip
	// against the digest of artifact.json, the step the case that comments it out
	// reads no longer.
	auditZipDigestLine = "          echo \"${digest#sha256:}  ${RUNNER_TEMP}/checks-result.zip\" | /usr/bin/gnusha256sum --check --strict -\n"
	// auditChecksArtifactDownloadLine is the line right before it, the code line
	// the case that hides the zip's sha256sum in a trailing comment hangs it on:
	// the comment then stands where the check stood, so the only difference the
	// case makes is the # that hides it.
	auditChecksArtifactDownloadLine = "          gh api \"repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip\" > \"${RUNNER_TEMP}/checks-result.zip\"\n"
	// auditChecksArtifactShapeGuard and auditPublishArtifactShapeGuard are the
	// two download steps' guards of the ID and digest the artifact check wrote
	// to artifact.json: a value that is no ID or no sha256 digest reaches gh
	// api, sha256sum and unzip otherwise. The message each draws names the
	// artifact's ID.
	auditChecksArtifactShapeGuard = "          if [[ ! \"${id}\" =~ ^[0-9]+$ ]] || [[ ! \"${digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            echo \"::error title=Audit model::checks-result has no artifact ID and SHA-256 digest: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditPublishArtifactShapeGuard = "          if [[ ! \"${id}\" =~ ^[0-9]+$ ]] || [[ ! \"${digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            echo \"::error title=Audit publish::model-result has no artifact ID and SHA-256 digest: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditPublishToolsArtifactShapeGuard = "          if [[ ! \"${id}\" =~ ^[0-9]+$ ]] || [[ ! \"${digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            echo \"::error title=Audit publish::checks-publish has no artifact ID and SHA-256 digest: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditArtifactIDRead and auditArtifactDigestRead are the model job's reads
	// of checks-result's ID and digest from the file the artifact check wrote,
	// in the order the step runs them: both before the shape guard, so that no
	// value of another shape reaches gh api, sha256sum or unzip. The publish
	// job reads model-result's the same way, and checks-publish's after it. The
	// message a guard moved above the ID read draws names the ID read.
	auditArtifactIDRead            = "          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n"
	auditArtifactDigestRead        = "          digest=\"$(jq -er '.[] | select(.name == \"checks-result\") | .digest' \"${artifact}\")\"\n"
	auditPublishArtifactIDRead     = "          id=\"$(jq -er '.[] | select(.name == \"model-result\") | .id' \"${artifact}\")\"\n"
	auditPublishArtifactDigestRead = "          digest=\"$(jq -er '.[] | select(.name == \"model-result\") | .digest' \"${artifact}\")\"\n"
	// auditChecksTagShapeCheck is the checks job's own tag-shape check, in the
	// step that records the latest release tag: the guard the publish job's
	// attestation step holds too, with the checks job's own echo, because the
	// result the audit reasons about names a release only when the tag is one.
	// The message each of its breakages draws names the tag's shape.
	auditChecksTagShapeCheck = "          if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n" +
		"            echo \"::error title=Audit checks::the latest release's tag is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditImage is the image the release publishes, ghcr.io/<the repository's
	// owner>/<repository>, read from the run's own GITHUB_REPOSITORY, and
	// auditImageLine the attestation step's head and its line that reads it. The
	// verification is about that image alone, so another image's attestation is
	// no provenance for this release's, and the message a case draws names the
	// image. The step's head is part of it because rows 7, 8, 11 and 13 read the
	// same image (PR 5c), and the attestation step is the one that verifies it.
	auditImage     = "ghcr.io/${GITHUB_REPOSITORY,,}"
	auditImageLine = "      - name: Verify the image's provenance attestation\n" +
		"        timeout-minutes: 10\n" +
		"        env:\n" +
		"          GH_TOKEN: ${{ github.token }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          image=\"" + auditImage + "\"\n"
	// auditChecksSingleFileCheck and auditPublishSingleFileCheck are the two
	// download steps' single-file checks: the unzipped directory holds the one
	// ciphertext and nothing else, and the branch that refuses anything more.
	auditChecksSingleFileCheck = "          if [ \"$(/usr/bin/gnuls -A \"${RUNNER_TEMP}/checks-result\")\" != checks-result.age ]; then\n" +
		"            echo \"::error title=Audit model::checks-result holds more than its ciphertext: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditPublishSingleFileCheck = "          if [ \"$(/usr/bin/gnuls -A \"${RUNNER_TEMP}/model-result\")\" != model-result.age ]; then\n" +
		"            echo \"::error title=Audit publish::model-result holds more than its ciphertext: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditEmptyDigestCheck is the attestation step's branch for a run that
	// pulled no image: a fixed notice and exit 0, the verification skipped.
	auditEmptyDigestCheck = "          if [ -z \"${digest}\" ]; then\n" +
		"            echo \"image not pulled: no provenance attestation to verify\"\n" +
		"            exit 0\n" +
		"          fi\n"
	// auditVerifyFlagLine is the last line of the attestation step's gh
	// verification, whose --deny-self-hosted-runners the case that comments it
	// out leaves in a comment alone.
	auditVerifyFlagLine = "            --deny-self-hosted-runners\n"
	// auditBareVerification is the fixture's verification as the attestation step
	// runs it: bare, so that set -e fails the step for a refused attestation. It
	// has no branch body to break, and the cases of review round 5 that break one
	// put the conditional form below in its place first.
	auditBareVerification = "          gh attestation verify \"oci://${image}@${digest}\" \\\n" +
		"            --repo \"${GITHUB_REPOSITORY}\" \\\n" +
		"            --signer-workflow \"${GITHUB_REPOSITORY}/.github/workflows/release.yml\" \\\n" +
		"            --source-ref \"refs/tags/${tag}\" \\\n" +
		"            --deny-self-hosted-runners\n"
	// auditVerificationRefusal is the refusal the conditional form's branch holds:
	// the named error, then the exit that fails the step. The cases that drop it
	// or weaken it to exit 0 leave the echo alone.
	auditVerificationRefusal = "            echo \"::error title=Audit publish::the image has no provenance attestation from the release workflow at that tag: see runbook step 11\"\n" +
		"            exit 1\n"
	// auditVerificationConditional is the form the repository's workflow runs the
	// verification in, and the check accepts: the condition of an
	// if ! ... > /dev/null; then, whose branch is the refusal above. It is the
	// accepted alternative a pin of the branch body must keep, and the base the
	// cases that break that body change.
	auditVerificationConditional = "          if ! gh attestation verify \"oci://${image}@${digest}\" \\\n" +
		"            --repo \"${GITHUB_REPOSITORY}\" \\\n" +
		"            --signer-workflow \"${GITHUB_REPOSITORY}/.github/workflows/release.yml\" \\\n" +
		"            --source-ref \"refs/tags/${tag}\" \\\n" +
		"            --deny-self-hosted-runners > /dev/null; then\n" +
		auditVerificationRefusal +
		"          fi\n"
	// auditDigestShapeCheck is the attestation step's digest-shape check, the guard
	// the case that drops its exit 1 leaves refusing nothing.
	auditDigestShapeCheck = "          if [[ ! \"${digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            echo \"::error title=Audit publish::the image digest is no sha256 digest: see runbook step 11\"\n" +
		"            exit 1\n"
	// auditReleaseLookup is the checks job's release lookup, whose text the case
	// of review round 5 hides in a backtick comment.
	auditReleaseLookup = "          tag=\"$(gh api \"repos/${GH_REPO}/releases/latest\" --jq .tag_name)\"\n"
	// auditAttestationStep is the publish job's model-free attestation check: it
	// stands alone, reading the digest as a string alone and refusing anything
	// but exactly the empty value or one sha256 digest before the empty branch
	// (review round 2, G3), the tag's shape is held first, an empty digest skips
	// the verification with a fixed notice (the run pulled no image), and a
	// digest that is not sha256 is refused before gh runs.
	auditAttestationStep = "      - name: Verify the image's provenance attestation\n" +
		"        timeout-minutes: 10\n" +
		"        env:\n" +
		"          GH_TOKEN: ${{ github.token }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          image=\"ghcr.io/${GITHUB_REPOSITORY,,}\"\n" +
		auditDigestComment +
		auditDigestRefusal +
		"          tag=\"$(jq -er '.release_tag' \"${RUNNER_TEMP}/result.json\")\"\n" +
		"          if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n" +
		"            echo \"::error title=Audit publish::the tag's shape is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          if [ -z \"${digest}\" ]; then\n" +
		"            echo \"image not pulled: no provenance attestation to verify\"\n" +
		"            exit 0\n" +
		"          fi\n" +
		"          if [[ ! \"${digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            echo \"::error title=Audit publish::the image digest is no sha256 digest: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          gh attestation verify \"oci://${image}@${digest}\" \\\n" +
		"            --repo \"${GITHUB_REPOSITORY}\" \\\n" +
		"            --signer-workflow \"${GITHUB_REPOSITORY}/.github/workflows/release.yml\" \\\n" +
		"            --source-ref \"refs/tags/${tag}\" \\\n" +
		"            --deny-self-hosted-runners\n"
	// auditAppPrivateKey is the App token step's private-key input line.
	auditAppPrivateKey = "          private-key: ${{ secrets.AUDIT_APP_PRIVATE_KEY }}\n"
	// The four permission-* inputs of the publish job's App token step, each a
	// line the cases remove, replace or duplicate (ADR 0040's amendment, issues
	// #986 and #1014).
	auditAppContentsPermission             = "          permission-contents: write\n"
	auditAppPullRequestsPermission         = "          permission-pull-requests: write\n"
	auditAppIssuesPermission               = "          permission-issues: write\n"
	auditAppRepositoryAdvisoriesPermission = "          permission-repository-advisories: write\n"
	// auditAppPermissionList is the four as permissionList names them, in the
	// order the step grants them.
	auditAppPermissionList = "permission-contents: write and permission-pull-requests: write and permission-issues: write and permission-repository-advisories: write"
	// auditAppPermissionAsk is the words every audit App's token permission rule
	// uses for the exact four.
	auditAppPermissionAsk = "the audit App's token asks for exactly " + auditAppPermissionList
	// auditAppTokenStep is the publish job's App token step.
	auditAppTokenStep = "      - name: Mint the audit App's token\n" +
		"        timeout-minutes: 5\n" +
		"        id: app\n" +
		"        uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n" +
		"        with:\n" +
		"          client-id: ${{ vars.AUDIT_APP_CLIENT_ID }}\n" +
		"          # Exactly the four permissions the report needs: contents write for the\n" +
		"          # report's branch, pull-requests write for its pull request, issues write\n" +
		"          # for the audit issues and repository-advisories write for the draft\n" +
		"          # advisories. The token asks for no other permission, so a permission the\n" +
		"          # App is granted later does not reach it (ADR 0040, Amendment: the\n" +
		"          # narrowed token again, and the report commit on main's head, issues #986\n" +
		"          # and #1014).\n" +
		auditAppContentsPermission +
		auditAppPullRequestsPermission +
		auditAppIssuesPermission +
		auditAppRepositoryAdvisoriesPermission +
		"          # The App's key, read from the environment alone.\n" +
		auditAppPrivateKey
	// auditGitleaksStdin is the publish job's second guard: gitleaks over the text
	// it is about to send, through the stdin subcommand.
	auditGitleaksStdin = "          gitleaks stdin --ignore-gitleaks-allow --redact --no-banner < \"${RUNNER_TEMP}/result.json\"\n"
	// auditGitleaksScanStep is that guard's whole step, which runs before the App
	// token is minted: a refused result has no write token minted for it.
	auditGitleaksScanStep = "      - name: Scan the text it is about to publish\n" +
		"        timeout-minutes: 10\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		auditGitleaksStdin
	// auditZizmorStep and auditActionlintStep are the checks job's two lint
	// steps: only zizmor's online audits read GitHub's API, so only it holds the
	// job's token, and each run is under a timeout of its own that records the
	// check "not run" (rows 3 to 5).
	auditZizmorStep = "      - name: zizmor\n" +
		"        timeout-minutes: 10\n" +
		"        env:\n" +
		"          # The one read this row makes of GitHub's API.\n" +
		"          GH_TOKEN: ${{ github.token }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          results=\"${RUNNER_TEMP}/results\"\n" +
		"          out=\"${results}/workflows\"\n" +
		"          /usr/bin/gnumkdir -p \"${out}\"\n" +
		"          rc=0\n" +
		"          /usr/bin/gnutimeout 4m zizmor --format json .github/workflows > \"${out}/zizmor.json\" 2> \"${out}/zizmor.stderr\" || rc=$?\n" +
		"          echo \"${rc}\" > \"${out}/zizmor.exit\"\n" +
		"          if [ \"${rc}\" -eq 124 ]; then\n" +
		"            echo \"workflows timed-out\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"workflows: the zizmor run timed out after 4 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ] && { [ \"${rc}\" -lt 11 ] || [ \"${rc}\" -gt 14 ]; }; then\n" +
		"            echo \"workflows tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n"
	auditActionlintStep = "      - name: actionlint\n" +
		"        timeout-minutes: 10\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          results=\"${RUNNER_TEMP}/results\"\n" +
		"          out=\"${results}/workflows\"\n" +
		"          /usr/bin/gnumkdir -p \"${out}\"\n" +
		"          rc=0\n" +
		"          # The release dev/actionlint.sh pins, as the download step checked it, which finds .github/workflows itself.\n" +
		"          " + auditActionlint +
		"          echo \"${rc}\" > \"${out}/actionlint.exit\"\n" +
		"          if [ \"${rc}\" -eq 124 ]; then\n" +
		"            echo \"workflows timed-out\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"workflows: the actionlint run timed out after 5 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ] && [ \"${rc}\" -ne 1 ]; then\n" +
		"            echo \"workflows tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n"
	// auditZizmorActionlintStep is the single step the two above replace: the
	// shape a case puts back to show that the split is held.
	auditZizmorActionlintStep = "      - name: zizmor and actionlint\n" +
		"        timeout-minutes: 15\n" +
		"        env:\n" +
		"          # The one read this row makes of GitHub's API.\n" +
		"          GH_TOKEN: ${{ github.token }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          zizmor .github/workflows\n" +
		"          " + auditActionlint
	// auditRunCommand is the model step's own command, the one that writes the
	// checked result under $RUNNER_TEMP, run by the launcher's path in the
	// root-owned /srv/audit/tools. Round E wraps it in the guard that
	// names the runbook step a failed run is recovered by, so the case that
	// reads the line is the guard's condition, which holds the command.
	auditRunCommand = "          if ! /srv/audit/tools/auditrun -claude-tarball \"${RUNNER_TEMP}/claude-code/claude-code.tgz\" -claude-integrity \"${CLAUDE_CODE_PIN_INTEGRITY}\" -result-out \"${RUNNER_TEMP}/result.json\"; then\n"
	// auditEncryptResultCommand is the encrypt step's age command: it reads the
	// file the launcher wrote, never the result's path under /srv/audit.
	auditEncryptResultCommand = "          /srv/audit/tools/age --encrypt --recipient \"${AUDIT_PUBLISH_PUBLIC_KEY}\" --output \"${RUNNER_TEMP}/model-result.age\" \"${RUNNER_TEMP}/result.json\"\n"
	// auditModelResultHead is the model job's encryption step, the step that
	// runs right after the model step: the head the case that moves the hardening
	// step past the model step inserts it at.
	auditModelResultHead = "      - name: Encrypt the audit's result to the publish key\n"
	// auditClaudeCodePinStep is the model job's step that reads the Claude Code
	// pin file into the outputs the install step's env: reads: test/lint's
	// install check requires it wherever the CLI is installed (issue #277,
	// round J), so the audit's workflow holds it too.
	auditClaudeCodePinStep = "      - name: Read the Claude Code pin\n" +
		auditPrivilegedShellLine +
		"        id: claude-code-pin\n" +
		"        timeout-minutes: 5\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          pin=.github/claude-code.yaml\n" +
		"          version=\"$(/usr/bin/grep -E '^version: [0-9]+\\.[0-9]+\\.[0-9]+$' \"${pin}\" || true)\"\n" +
		"          integrity=\"$(/usr/bin/grep -E '^integrity: sha512-[A-Za-z0-9+/]{86}==$' \"${pin}\" || true)\"\n" +
		"          if [ \"$(/usr/bin/grep -c '^version:' \"${pin}\")\" != 1 ] || [ \"$(/usr/bin/grep -c '^integrity:' \"${pin}\")\" != 1 ] ||\n" +
		"            [ -z \"${version}\" ] || [ -z \"${integrity}\" ]; then\n" +
		"            echo \"::error title=Claude Code pin::${pin} holds no single exact version: line and sha512 integrity: line\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          {\n" +
		"            printf 'version=%s\\n' \"${version#version: }\"\n" +
		"            printf 'integrity=%s\\n' \"${integrity#integrity: }\"\n" +
		"          } >> \"${GITHUB_OUTPUT}\"\n"
	// auditPublishCommand is the publish step's own command line, the line the
	// step that must come before it is inserted at, wrapped in round E's guard
	// that names the runbook step a refused publish is recovered by. Every path
	// flag is absolute, the reports directory included: the core refuses a
	// relative one on every run (issue #640), so the checkout's own docs
	// directory is named through $GITHUB_WORKSPACE.
	auditPublishCommand = "          if ! ci/auditpublish publish -result \"${RUNNER_TEMP}/result.json\" -reports \"${GITHUB_WORKSPACE}/docs/security/audits\" -tools \"${RUNNER_TEMP}/tools\" -gh \"$(command -v gh)\" -gitleaks \"$(command -v gitleaks)\" -tmp \"${RUNNER_TEMP}\"; then\n"
	// auditImageCommand is the image step's own command line, with the decrypted
	// tool outputs' directory (issue #1044, decision B0a).
	auditImageCommand = "          ci/auditpublish image -result \"${RUNNER_TEMP}/result.json\" -tools \"${RUNNER_TEMP}/tools\" -gh \"$(command -v gh)\" -tmp \"${RUNNER_TEMP}\"\n"
	// auditImageCheckStep is the publish job's image check step, whole.
	auditImageCheckStep = "      - name: Check the image digest and its release\n" +
		"        timeout-minutes: 10\n" +
		"        env:\n" +
		"          GH_TOKEN: ${{ github.token }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		auditImageCommand
	// auditToolsEncryptStep, auditToolsUploadStep and auditToolsDecryptStep are
	// the checks job's tool-output encrypt and upload steps and the publish
	// job's decrypt step (issue #1044, decision B0a).
	auditToolsEncryptStep = "      - name: Encrypt the tool outputs to the publish key\n" +
		"        timeout-minutes: 1\n" +
		"        if: ${{ !cancelled() && (success() || steps.fuzz.outcome == 'failure') }}\n" +
		"        env:\n" +
		"          # The publish key's public half: only the publish job decrypts these\n" +
		"          # tool outputs.\n" +
		"          AUDIT_PUBLISH_PUBLIC_KEY: ${{ vars.AUDIT_PUBLISH_PUBLIC_KEY }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          results=\"${RUNNER_TEMP}/results\"\n" +
		"          (cd \"${results}\" && tar --ignore-failed-read -cf \"${RUNNER_TEMP}/checks-publish.tar\" \\\n" +
		"            workflows/zizmor.json \\\n" +
		"            workflows/actionlint.json \\\n" +
		"            scorecard/scorecard.json \\\n" +
		"            govulncheck/module.json \\\n" +
		"            osv-scanner/scan.json \\\n" +
		"            binary-vulnerabilities/*.json \\\n" +
		"            image-scan/image.json \\\n" +
		"            image-scan/sbom.json \\\n" +
		"            gitleaks/history.json)\n" +
		"          \"${RUNNER_TEMP}/bin/age\" --encrypt --recipient \"${AUDIT_PUBLISH_PUBLIC_KEY}\" --output \"${RUNNER_TEMP}/checks-publish.age\" \"${RUNNER_TEMP}/checks-publish.tar\"\n" +
		"          /usr/bin/gnurm -f \"${RUNNER_TEMP}/checks-publish.tar\"\n"
	auditToolsUploadStep = "      - name: Upload the tool outputs' ciphertext\n" +
		"        timeout-minutes: 1\n" +
		"        if: ${{ !cancelled() && (success() || steps.fuzz.outcome == 'failure') }}\n" +
		"        uses: " + auditArtifactUpload + "\n" +
		"        with:\n" +
		"          # Ciphertext alone crosses: the tool outputs stay on the runner.\n" +
		"          name: checks-publish\n" +
		"          path: ${{ runner.temp }}/checks-publish.age\n" +
		"          retention-days: 1\n" +
		"          if-no-files-found: error\n"
	auditToolsDecryptStep = "      - name: Decrypt the tool outputs\n" +
		"        timeout-minutes: 2\n" +
		"        env:\n" +
		"          # The publish key's private half, in the step that decrypts the tool\n" +
		"          # outputs, and nowhere else: it reaches age on stdin, never a file.\n" +
		"          AUDIT_PUBLISH_PRIVATE_KEY: ${{ secrets.AUDIT_PUBLISH_PRIVATE_KEY }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          printf '%s\\n' \"${AUDIT_PUBLISH_PRIVATE_KEY}\" | \"${RUNNER_TEMP}/bin/age\" --decrypt --identity - --output \"${RUNNER_TEMP}/tools.tar\" \"${RUNNER_TEMP}/checks-publish/checks-publish.age\"\n" +
		"          tar -tvf \"${RUNNER_TEMP}/tools.tar\" > \"${RUNNER_TEMP}/tools.types\"\n" +
		"          tar -tf \"${RUNNER_TEMP}/tools.tar\" > \"${RUNNER_TEMP}/tools.names\"\n" +
		"          types=0\n" +
		"          grep -v '^-' \"${RUNNER_TEMP}/tools.types\" > /dev/null || types=$?\n" +
		"          [ \"${types}\" -le 1 ] || exit 1\n" +
		"          names=0\n" +
		"          grep -Ev '^(workflows/(zizmor|actionlint)\\.json|scorecard/scorecard\\.json|govulncheck/module\\.json|osv-scanner/scan\\.json|binary-vulnerabilities/[^/]+\\.json|image-scan/(image|sbom)\\.json|gitleaks/history\\.json)$' \"${RUNNER_TEMP}/tools.names\" > /dev/null || names=$?\n" +
		"          [ \"${names}\" -le 1 ] || exit 1\n" +
		"          if [ \"${types}\" -eq 0 ] || [ \"${names}\" -eq 0 ]; then\n" +
		"            echo \"::error title=Audit publish::the tool outputs hold an entry outside the nine tool outputs or one that is no regular file: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n" +
		"          /usr/bin/gnumkdir \"${RUNNER_TEMP}/tools\"\n" +
		"          tar -C \"${RUNNER_TEMP}/tools\" --no-same-owner --no-same-permissions -xf \"${RUNNER_TEMP}/tools.tar\"\n" +
		"          /usr/bin/gnurm -f \"${RUNNER_TEMP}/tools.tar\" \"${RUNNER_TEMP}/tools.types\" \"${RUNNER_TEMP}/tools.names\"\n"
	// auditScorecardStep is the checks job's row 6 step, the shortest of the nine
	// PR 5c adds and the one the cases that remove, rename and reorder a step
	// anchor on.
	auditScorecardStep = "      - name: OpenSSF scorecard\n" +
		"        timeout-minutes: 20\n" +
		"        env:\n" +
		"          GH_TOKEN: ${{ github.token }}\n" +
		"          GH_REPO: ${{ github.repository }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          results=\"${RUNNER_TEMP}/results\"\n" +
		"          out=\"${results}/scorecard\"\n" +
		"          /usr/bin/gnumkdir -p \"${out}\"\n" +
		"          checks=\"Binary-Artifacts,CI-Tests,CII-Best-Practices,Code-Review,Contributors,Dangerous-Workflow,Dependency-Update-Tool,Fuzzing,License,Maintained,Packaging,Pinned-Dependencies,SAST,Security-Policy,Signed-Releases,Token-Permissions,Vulnerabilities\"\n" +
		"          rc=0\n" +
		"          /usr/bin/gnutimeout 15m scorecard --repo \"github.com/${GH_REPO}\" --checks \"${checks}\" --format json --show-details > \"${out}/scorecard.json\" 2> \"${out}/scorecard.stderr\" || rc=$?\n" +
		"          echo \"${rc}\" > \"${out}/scorecard.exit\"\n" +
		"          if [ \"${rc}\" -eq 124 ]; then\n" +
		"            echo \"scorecard timed-out\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"scorecard timed out after 15 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"scorecard tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n" +
		"          printf '%s\\n' Branch-Protection Webhooks > \"${out}/admin-checks.txt\"\n" +
		"          echo \"scorecard-admin needs-admin-read\" >> \"${results}/not-run.txt\"\n" +
		"          echo \"finished\"\n"
	// auditScorecardCommand is that step's scorecard command: the CLI, its report
	// in the results directory, and no --publish, which would put the result
	// somewhere the run does not keep it.
	auditScorecardCommand = "          /usr/bin/gnutimeout 15m scorecard --repo \"github.com/${GH_REPO}\" --checks \"${checks}\" --format json --show-details > \"${out}/scorecard.json\" 2> \"${out}/scorecard.stderr\" || rc=$?\n"
	// auditContainerFlags are the flags every container the checks job creates
	// carries (PR 5c): a read-only root filesystem, no network, no capability
	// and no new privilege.
	auditContainerFlags = " --read-only --network none --cap-drop ALL --security-opt no-new-privileges"
	// auditRow11Create and the two flag groups below are row 11's, row 13's and
	// row 14's own docker create lines, each unique to its row: the anchors of
	// the cases that take a flag out of one row alone, since the four flags are
	// the same text in all three.
	auditRow11Create = "cid=\"$(/usr/bin/gnutimeout 2m docker create --read-only --network none --cap-drop ALL --security-opt no-new-privileges --memory 512m --pids-limit 64 \"${image}@${digest}\" version)\" || rc=$?"
	auditRow13Create = " --security-opt no-new-privileges --memory 512m --pids-limit 64 \"audit-hostile:${GITHUB_RUN_ID}\" assess "
	auditRow14Create = " --network none --cap-drop ALL --security-opt no-new-privileges --memory 10g --pids-limit 512 --user 65534:65534"
	// auditHostileCreateFlags is row 13's container's own limits and the image it
	// runs, which no other docker create holds: the anchor the cases that put a
	// flag, a mount or a tmpfs into a container use.
	auditHostileCreateFlags = " --memory 512m --pids-limit 64 \"audit-hostile:${GITHUB_RUN_ID}\" assess "
	// auditFuzzTmpfs is row 14's one tmpfs, exactly the size, mode and flags its
	// go test needs: the only tmpfs any container of the workflow has.
	auditFuzzTmpfs = "--tmpfs /scratch:rw,exec,nosuid,size=4g,mode=1777"
	// auditGoImage is row 14's Go image, pinned by tag and @sha256: digest.
	auditGoImage = "          GO_IMAGE: \"1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280\"\n"
	// auditImagePull is row 8's pull, the line the case that logs in to the
	// registry hangs its docker login on.
	auditImagePull = "          /usr/bin/gnutimeout 8m docker pull --platform linux/amd64 \"${image}@${digest}\" > \"${out}/pull.stdout\" 2> \"${out}/pull.stderr\" || rc=$?\n"
	// auditBinaryGovulncheck is row 9's binary-mode govulncheck, the one Go tool
	// the workflow runs that is no go command, so its offline flags are the
	// step's own.
	auditBinaryGovulncheck = "GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 5m govulncheck -mode=binary"
	// auditFuzzEnvHandoff is the docker create's hand-off of the step's env: to
	// the fuzz container: go test runs offline only with both.
	auditFuzzEnvHandoff = "--env GOFLAGS --env GOPROXY --env GOTOOLCHAIN=local"
	// auditReleaseStepEnv is row 7's env: and the read of the tag it holds the
	// token for, the anchor the case that drops the token uses.
	auditReleaseStepEnv = "          GH_TOKEN: ${{ github.token }}\n" +
		"          GH_REPO: ${{ github.repository }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          results=\"${RUNNER_TEMP}/results\"\n" +
		"          tag=\"$(sed -n 's/^release_tag=//p' \"${results}/target.txt\")\"\n"
	// The checks job's four guards, each whole (PR 5c): row 7's tag shape, before
	// the tag reaches a command line; the image digest's shape, the same four
	// lines in rows 8, 11 and 13; row 14's fuzz target shape; and row 15's
	// ruleset ID shape. A case removes one, drops its exit 1 or runs its branch
	// together onto the echo's line.
	auditReleaseTagGuard = "          if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n" +
		"            echo \"::error title=Audit checks::the recorded release tag is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditDigestGuard = "          if [[ ! \"${digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            echo \"::error title=Audit checks::the recorded image digest is no sha256 digest: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditFuzzShapeGuard = "            if [[ ! \"${name}\" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! \"${pkg}\" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ \"${pkg}\" == *..* ]]; then\n" +
		"              echo \"fuzzing: a target of an unexpected shape was not run\" >> \"${results}/limits.txt\"\n" +
		"              continue\n" +
		"            fi\n"
	// The ruleset ID's shape is refused by a limits line and a continue, never
	// by exit 1 and never by a not-run record: a read the API answers in another
	// shape records that read in the limits and leaves the step to its other
	// reads (round I of PR 5c; a why id no vocabulary holds, round K).
	auditRulesetGuard = "            if [[ ! \"${id}\" =~ ^[0-9]+$ ]]; then\n" +
		"              echo \"supply-chain: a ruleset ID that is no number was not read\" >> \"${results}/limits.txt\"\n" +
		"              continue\n" +
		"            fi\n"
	// The "image was not pulled" branch each of rows 8, 11 and 13 runs right
	// before its digest guard, one message each: the context that lets a case
	// take the guard out of one row alone, since the three guards are identical.
	auditImagePullBranch = "            echo \"image-pull image-not-pulled\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"finished\"\n            exit 0\n          fi\n"
	auditImageRuntimeBranch = "            echo \"image-runtime image-not-pulled\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"finished\"\n            exit 0\n          fi\n"
	auditHostileNotPulledBranch = "            echo \"hostile-inventories image-not-pulled\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"finished\"\n            exit 0\n          fi\n"
	// auditHostileStaging and auditFuzzStaging are rows 13 and 14's staging
	// containers, each created with no flag and no command: docker cp copies the
	// inputs into it and docker commit turns it into the image the row's runs
	// start from, so it is never started itself. A case that starts one hangs a
	// docker start on its create.
	auditHostileStaging = "          staging=\"$(/usr/bin/gnutimeout 1m docker create \"${image}@${digest}\")\" || rc=$?\n"
	auditFuzzStaging    = "          staging=\"$(/usr/bin/gnutimeout 2m docker create \"${image}\")\" || rc=$?\n"
	// auditHostileStagingCreate is the head of row 13's staging create: the one
	// docker create of the checks job whose flags the check does not pin
	// verbatim, so a case that hangs a flag on it is caught by the rule about
	// what no container is given alone.
	auditHostileStagingCreate = "          staging=\"$(/usr/bin/gnutimeout 1m docker create "

	// Round D's anchors (the review's and the audit's findings of PR 5c): the
	// lines and blocks of the accepted shape a case changes to show that the
	// check holds them. Each is a line of its own, exactly as the fixture writes
	// it, so a case that mistypes one fails in mutate.
	//
	// A release file, an archive or the image is the untrusted party: every
	// command that reads one runs under a timeout and records a failure of its
	// own, never as a step that aborts the run's report.
	auditChecksumFilter  = "            /usr/bin/gnutimeout 1m grep -E '^[0-9a-f]{64}  [A-Za-z0-9._+-]+$' \"${rel}/checksums.txt\" > \"${out}/checksums.filtered\" 2> \"${out}/checksums-filter.stderr\" || rc=$?\n"
	auditReleaseChecksum = "            (cd \"${rel}\" && /usr/bin/gnutimeout 5m /usr/bin/gnusha256sum --check --strict \"${out}/checksums.filtered\") > \"${out}/checksums.stdout\" 2> \"${out}/checksums.stderr\" || rc=$?\n"
	// auditReleaseLoopBudget is row 7's attestation loop's overall budget, in
	// seconds of the step, which its timeout-minutes (50) has to be above.
	auditReleaseLoopBudget = "              if [ \"${SECONDS}\" -ge 1200 ]; then\n"
	// auditBinaryUnpack is row 9's unpack: the one member, to stdout, through a
	// size cap, under a timeout.
	auditBinaryUnpack = "              *.tar.gz) /usr/bin/gnutimeout 2m tar -xOzf \"${archive}\" shift2eu 2> \"${out}/${name}.unpack.stderr\" | /usr/bin/gnuhead -c 134217728 > \"${dir}/shift2eu\" || rc=$? ;;\n"
	// auditRuntimeExport is row 11's export and listing: under a timeout, with
	// the image's own tar's stderr out of the log.
	auditRuntimeExport = "          /usr/bin/gnutimeout 4m docker export \"${cid}\" 2> \"${out}/export.stderr\" | tar -tvf - > \"${out}/filesystem.txt\" 2> \"${out}/filesystem.stderr\" || rc=$?\n"
	// auditRuntimeInspect is row 11's read of the image's configuration.
	auditRuntimeInspect = "          /usr/bin/gnutimeout 1m docker image inspect --format '{{json .Config}}' \"${image}@${digest}\" > \"${out}/config.json\" 2> \"${out}/config.stderr\" || rc=$?\n"
	// auditImageSave is row 8's archive of the pulled image, and
	// auditBinaryUnpackZip row 9's zip member.
	auditImageSave       = "          /usr/bin/gnutimeout 4m docker save --output \"${RUNNER_TEMP}/image/image.tar\" \"${image}@${digest}\" 2> \"${out}/save.stderr\" || rc=$?\n"
	auditBinaryUnpackZip = "              *.zip) /usr/bin/gnutimeout 2m unzip -p \"${archive}\" shift2eu.exe 2> \"${out}/${name}.unpack.stderr\" | /usr/bin/gnuhead -c 134217728 > \"${dir}/shift2eu.exe\" || rc=$? ;;\n"
	// auditProvenanceVerify and auditCosignVerify are row 7's reads of the
	// release's attestations and its signature.
	auditProvenanceVerify = "              /usr/bin/gnutimeout 2m gh attestation verify \"${file}\" \\\n"
	auditCosignVerify     = "            /usr/bin/gnutimeout 3m cosign verify \"${ref}\" \\\n"
	// auditHostileCopy and auditHostileCommit are row 13's staging copy and
	// commit, each under a timeout of its own.
	auditHostileCopy   = "          /usr/bin/gnutimeout 1m docker cp \"${stage}\" \"${staging}:/work/\" 2> \"${out}/staging-cp.stderr\" || rc=$?\n"
	auditHostileCommit = "          /usr/bin/gnutimeout 1m docker commit \"${staging}\" \"audit-hostile:${GITHUB_RUN_ID}\" > \"${out}/staging-commit.stdout\" 2> \"${out}/staging-commit.stderr\" || rc=$?\n"
	// auditCorpusCopy is row 13's copy of the committed corpus: -P, so a link an
	// entry of it is never followed on the runner.
	auditCorpusCopy = "          /usr/bin/gnucp -P .github/security-audit/testdata/hostile-inventories/*.json \"${stage}/\"\n"
	// auditFuzzDiscovery is row 14's reading of the tracked files: the signature
	// alone, so Fuzzy( and FuzzHelper( are no targets.
	auditFuzzDiscovery = "            { grep -oE '^func Fuzz[A-Z0-9_][A-Za-z0-9_]*\\(f \\*testing\\.F\\)' \"${file}\" || true; } | sed -e 's/^func //' -e 's/(f \\*testing\\.F)$//' | while IFS= read -r name; do\n"
	// auditTrivyOffline is row 10's offline flag set, which both scans use.
	auditTrivyOffline = "          offline=(--cache-dir \"${RUNNER_TEMP}/trivy-cache\" --skip-db-update --skip-java-db-update --offline-scan --skip-version-check --disable-telemetry --no-progress --scanners vuln --format json)\n"
	// auditTrivyImage is row 10's image scan, which alone passes
	// --skip-check-update: trivy sbom rejects it (issue #658).
	auditTrivyImage = `/usr/bin/gnutimeout 8m trivy image "${offline[@]}" --skip-check-update --input`
	// auditReadAPI and auditReadAPIFilter are row 15's one read: its endpoint's
	// answer through the jq filter its caller names, and the filter's default.
	auditReadAPI       = "            /usr/bin/gnutimeout 2m gh api \"${endpoint}\" --jq \"${filter}\" > \"${out}/api/${name}.json\" 2> \"${out}/api/${name}.stderr\" || rc=$?\n"
	auditReadAPIFilter = "            local name=\"$1\" endpoint=\"$2\" filter=\"${3:-.}\" rc=0\n"
	// auditReadAPIBudget is read_api's budget, at the head of its body (round J of
	// PR 5c): the step's reads number more than 25, each of 2 minutes, far past
	// its 15, so no read starts after its 12th minute. The reads it did not reach
	// are recorded in read-skipped.txt, which the step's end names in the limits
	// (round K: the budget ran out on them, the API refused nothing).
	auditReadAPIBudget = "            # The function's budget: the step's reads number more than 25, each of 2 minutes, far past\n" +
		"            # its 15, so no read starts after 12 minutes of it. The reads it did not reach are recorded in\n" +
		"            # read-skipped.txt, never in read-refused.txt: the budget ran out on them, the API refused\n" +
		"            # nothing, and the step's end names each list in the limits by its own cause.\n" +
		"            if [ \"${SECONDS}\" -ge 720 ]; then\n" +
		"              echo \"${name}\" >> \"${out}/read-skipped.txt\"\n" +
		"              return 0\n" +
		"            fi\n"
	// The four reads that keep names alone: the two variables endpoints and the
	// two secrets endpoints return each entry's value or nothing, so each call
	// passes the filter that keeps the names.
	auditRepositoryVariableNames  = "          read_api repository-variable-names \"repos/${GH_REPO}/actions/variables\" '[.variables[].name]'\n"
	auditEnvironmentVariableNames = "            read_names \"environment-${env}-variable-names\" \"repos/${GH_REPO}/environments/${env}/variables\" '[.variables[].name]'\n"
	auditRepositorySecretNames    = "          read_names repository-secret-names \"repos/${GH_REPO}/actions/secrets\" '[.secrets[].name]'\n"
	auditEnvironmentSecretNames   = "            read_names \"environment-${env}-secret-names\" \"repos/${GH_REPO}/environments/${env}/secrets\" '[.secrets[].name]'\n"

	// Issue #1000's anchors: the secrets reader's App token step, its token in the
	// supply-chain reads step's env:, the fail-closed names reads, and the fetch of
	// agent-ci's called AI review workflow into the results.
	auditSecretsReaderPrivateKey    = "          private-key: ${{ secrets.AUDIT_SECRETS_READER_PRIVATE_KEY }}\n"
	auditSecretsReaderPermissionOne = "          permission-secrets: read\n"
	auditSecretsReaderPermissionTwo = "          permission-environments: read\n"
	auditSecretsReaderStep          = "      - name: Mint the secrets reader's token\n" +
		"        id: secrets-reader\n" +
		"        timeout-minutes: 2\n" +
		"        continue-on-error: true\n" +
		"        if: ${{ !cancelled() && (success() || steps.fuzz.outcome == 'failure') }}\n" +
		"        uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n" +
		"        with:\n" +
		"          client-id: ${{ vars.AUDIT_SECRETS_READER_CLIENT_ID }}\n" +
		auditSecretsReaderPrivateKey +
		auditSecretsReaderPermissionOne +
		auditSecretsReaderPermissionTwo
	auditSecretsReaderTokenEnv   = "          AUDIT_SECRETS_READER_TOKEN: ${{ steps.secrets-reader.outputs.token }}\n"
	auditSecretsReaderOutcomeEnv = "          AUDIT_SECRETS_READER_OUTCOME: ${{ steps.secrets-reader.outcome }}\n"
	auditReadNamesGuard          = "            if [ \"${AUDIT_SECRETS_READER_OUTCOME}\" != success ] || [ -z \"${AUDIT_SECRETS_READER_TOKEN}\" ]; then\n" +
		"              echo \"$1\" >> \"${out}/read-refused.txt\"\n" +
		"              return 0\n" +
		"            fi\n"
	auditReadNamesCall   = "            GH_TOKEN=\"${AUDIT_SECRETS_READER_TOKEN}\" read_api \"$@\"\n"
	auditReaderNotMinted = "          if [ \"${AUDIT_SECRETS_READER_OUTCOME}\" != success ]; then\n" +
		"            echo \"supply-chain: the secrets reader's token was not minted (its client ID or key missing, or the mint refused): the secret and environment variable names were not read: not run (read refused)\" >> \"${results}/limits.txt\"\n" +
		"          fi\n"
	auditAgentCIPinRead  = "          agent_ci_sha=\"$(sed -nE 's#^[[:space:]]*uses:[[:space:]]*timothymamo/agent-ci/\\.github/workflows/ai-review\\.yml@([0-9a-f]{40})[[:space:]]+\\#[[:space:]]*v[0-9]+\\.[0-9]+\\.[0-9]+[[:space:]]*$#\\1#p' .github/workflows/ai-review.yml)\"\n"
	auditAgentCIPinShape = "          if [[ \"${agent_ci_sha}\" =~ ^[0-9a-f]{40}$ ]]; then\n" +
		"            printf 'agent_ci_sha=%s\\n' \"${agent_ci_sha}\" > \"${out}/agent-ci.txt\"\n" +
		"            read_api agent-ci-ai-review \"repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${agent_ci_sha}\" '.content | @base64d'\n" +
		"          else\n" +
		"            echo \"supply-chain: .github/workflows/ai-review.yml holds no single agent-ci pin: agent-ci's ai-review.yml was not fetched\" >> \"${results}/limits.txt\"\n" +
		"          fi\n"
	auditAgentCIRead = "            read_api agent-ci-ai-review \"repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${agent_ci_sha}\" '.content | @base64d'\n"

	// The five checks job's rows that read release bytes record a failure of
	// theirs as a check that did not run, not as a step that stops the job. Row
	// 7's download records it at the step's end, from the why its branch sets
	// (round L's K1), and rows 8, 9, 11 and 13 in the branch that failed.
	auditReleaseDownloadTimedOutWhy   = "            why=timed-out\n"
	auditReleaseDownloadToolFailedWhy = "            why=tool-failed\n"
	auditPullToolFailed               = "echo \"image-pull tool-failed\" >> \"${results}/not-run.txt\""
	auditBinaryToolFailed             = "echo \"binary-vulnerabilities tool-failed\" >> \"${results}/not-run.txt\""
	auditRuntimeTimedOut              = "echo \"image-runtime timed-out\" >> \"${results}/not-run.txt\""
	auditHostileTimedOut              = "echo \"hostile-inventories timed-out\" >> \"${results}/not-run.txt\""
)

// Round E's anchors (PRD #175, "A failed run is visible", and the workflow's own
// time budget): the accepted shape's own verification outcome branches, and the
// ::error lines it adds to every step that can fail with one of the box's
// causes. Each is exactly as the fixture writes it, so a case that mistypes one
// fails in mutate.
var (
	// Row 7's five verifications record one shape of outcome: their exit, then
	// the part marked as one that ran (ran_any, round K), the release's refusal - a
	// checksum mismatch, a refused attestation or a refused signature - as the
	// finding verification-failed in the results, and a timeout or any other
	// failure as a limits line of this check, never as the check that did not run.
	// The checksum check's finding is rc 1 only when the filtered list held
	// well-formed lines, and cosign's signature check reads cosign's own refusal
	// exits, 10 to 13, as the same finding (round I of PR 5c).
	auditChecksumOutcome = auditVerificationBranchWhen("            ", `[ "${rc}" -eq 1 ] && [ -s "${out}/checksums.filtered" ]`,
		"the checksum check timed out after 5 minutes", "the checksum check failed with exit ${rc}")
	auditReleaseFileOutcome = auditVerificationBranch("              ", "the attestation of ${name} timed out after 2 minutes",
		"the attestation of ${name} failed with exit ${rc}")
	auditSignatureOutcome = auditVerificationBranchWhen("            ", `[ "${rc}" -eq 1 ] || { [ "${rc}" -ge 10 ] && [ "${rc}" -le 13 ]; }`,
		"the image's signature timed out after 3 minutes", "the image's signature check failed with exit ${rc}")
	auditAttestedSigOutcome = auditVerificationBranch("              ", "the ${kind} attestation's signature timed out after 3 minutes",
		"the ${kind} attestation's signature check failed with exit ${rc}")
	auditSBOMOutcome = auditVerificationBranch("            ", "the SBOM's attestation timed out after 3 minutes",
		"the SBOM's attestation failed with exit ${rc}")

	// The five ::error lines round E adds, one per step that can fail with a
	// cause PRD #175's box lists: the hardening step's own commands, the model
	// step that runs the launcher (an expired or revoked token, the usage
	// limit, a failed preflight and a managed-settings path cannot be told
	// apart from its one line), the two artifact steps (an unexpected artifact)
	// and the publish step (a refused publish).
	auditHardeningError       = "            echo \"::error title=Audit model::the runner could not be hardened: see runbook step 10\"\n"
	auditRunError             = "            echo \"::error title=Audit model::the audit did not run: see runbook step 10\"\n"
	auditModelArtifactError   = "            echo \"::error title=Audit model::the run's artifacts are unexpected: see runbook step 11\"\n"
	auditPublishArtifactError = "            echo \"::error title=Audit publish::the run's artifacts are unexpected: see runbook step 11\"\n"
	auditPublishError         = "            echo \"::error title=Audit publish::the publish was refused: see runbook step 11\"\n"
)

// Round N's anchors (the AI review's points 4 and 10 on PR #565): row 15's
// Dependency Dashboard read and the limits line it writes when no such issue
// answered, and row 9's branch for an archive whose unpack failed. Each is
// exactly as the fixture writes it, so a case that mistypes one fails in
// mutate.
const (
	// auditRenovateDashboardRead is row 15's read of Renovate's Dependency
	// Dashboard: the open issues alone, with the pull requests filtered out, so
	// the dashboard - the oldest item creator=renovate[bot] answers with - cannot
	// fall off a first page of pull requests.
	auditRenovateDashboardRead = "          read_api renovate-dashboard \"repos/${GH_REPO}/issues?state=open&creator=renovate%5Bbot%5D&per_page=100\" '[.[] | select(.pull_request == null)]'\n"
	// auditRenovateDashboardMissing is row 15's limits line for a read that
	// succeeded and found no open dashboard issue at all: a silent empty answer
	// is said out loud, never read as a clean one.
	auditRenovateDashboardMissing = "          if [ -f \"${out}/api/renovate-dashboard.exit\" ] && [ \"$(/usr/bin/gnucat \"${out}/api/renovate-dashboard.exit\")\" = 0 ] && [ \"$(jq 'length' \"${out}/api/renovate-dashboard.json\")\" = 0 ]; then\n" +
		"            echo \"supply-chain: no open Renovate Dependency Dashboard issue was found\" >> \"${results}/limits.txt\"\n" +
		"          fi\n"
	// auditBinaryUnpackFailure is row 9's branch for an archive whose unpack
	// failed: the timeout recorded as the check that timed out and any other
	// failure as one that did not run, a limits line naming the exit and what 141
	// (the 128 MiB cap) and 124 (the 2-minute timeout) stand for, and the continue
	// that keeps the part of a member head wrote out of the scan.
	auditBinaryUnpackFailure = "            if [ \"${rc}\" -ne 0 ]; then\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                echo \"binary-vulnerabilities timed-out\" >> \"${results}/not-run.txt\"\n" +
		"              else\n" +
		"                echo \"binary-vulnerabilities tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"              fi\n" +
		"              echo \"binary-vulnerabilities: ${name} was not scanned: its unpack exited ${rc} (141: the 128 MiB cap, 124: the 2-minute timeout)\" >> \"${results}/limits.txt\"\n" +
		"              continue\n" +
		"            fi\n"
)

// Issue #660's anchors: row 15's reading of Renovate's open pull requests
// through the pulls endpoint, one page of 100 at a time, each page's unfiltered
// length deciding whether another follows, and the ten-page limit past which
// the step says in the limits what it did not read. The search endpoint the
// step read before answered with the Dependency Dashboard issue and no pull
// request in the first audit run, so it is gone. Each anchor is exactly as the
// fixture writes it, so a case that mistypes one fails in mutate.
const (
	// auditRenovatePullsRead is row 15's read of one page of the repository's
	// open pull requests: count, the page's unfiltered length, beside
	// Renovate's own entries alone, each of the named fields, no body of a title
	// the model would read as an instruction.
	auditRenovatePullsRead = "            read_api \"renovate-pull-requests-${page}\" \"repos/${GH_REPO}/pulls?state=open&per_page=100&page=${page}\" '{count: length, renovate: [.[] | select(.user.login == \"renovate[bot]\") | {number, title, draft, created_at, updated_at, head: .head.ref, labels: [.labels[].name]}]}'\n"
	// auditRenovatePullsStop is the condition that ends the pages before any
	// count is read: a page that left no .exit file (the step's budget skipped
	// it) and one whose exit is not 0 (the API refused it). It is the stop the
	// count guard and the under-100 test below cannot cover: without it the loop
	// reads past a refusal whose answer it cannot count.
	auditRenovatePullsStop = "            if [ ! -f \"${out}/api/renovate-pull-requests-${page}.exit\" ] || [ \"$(/usr/bin/gnucat \"${out}/api/renovate-pull-requests-${page}.exit\")\" != 0 ]; then\n" +
		"              break\n" +
		"            fi\n"
	// auditRenovatePullsCount is row 15's count guard: the page's unfiltered
	// length read once into count, and every answer that is no number of items
	// (a page the read left empty or half written, so jq fails or prints
	// nothing) said in the limits and the pages ended there. Without it the
	// under-100 test below compares a word that is no number, which is false,
	// and the loop reads on and answers a false clean page count.
	auditRenovatePullsCount = "            count=\"$(jq '.count' \"${out}/api/renovate-pull-requests-${page}.json\" 2> /dev/null || true)\"\n" +
		"            if [[ ! \"${count}\" =~ ^[0-9]+$ ]]; then\n" +
		"              echo \"supply-chain: page ${page} of the open pull requests answered no count\" >> \"${results}/limits.txt\"\n" +
		"              break\n" +
		"            fi\n"
	// auditRenovatePullsCountLine is that guard's limits line alone: the one
	// line that tells a page whose count was no number apart from a page of
	// fewer than 100 pull requests.
	auditRenovatePullsCountLine = "              echo \"supply-chain: page ${page} of the open pull requests answered no count\" >> \"${results}/limits.txt\"\n"
	// auditRenovatePullsUnder is the test that ends the pages on a page of fewer
	// than 100 pull requests: the last page, so every later page is empty.
	auditRenovatePullsUnder = "            if [ \"${count}\" -lt 100 ]; then\n" +
		"              break\n" +
		"            fi\n"
	// auditRenovatePullsLimit is the ten-page limit and the limits line it
	// writes: a repository whose tenth page of 100 was full says so, so that
	// Renovate's past it, if any, are a limit the report names and never a clean
	// answer. It comes after the under-100 test, so it speaks only of a page the
	// loop knows to be full.
	auditRenovatePullsLimit = "            if [ \"${page}\" -ge 10 ]; then\n" +
		"              echo \"supply-chain: the tenth page of 100 open pull requests was full: Renovate's past it, if any, were not read\" >> \"${results}/limits.txt\"\n" +
		"              break\n" +
		"            fi\n"
)

// Round F's anchors (PRD #175, the box's last two causes): rows 3 to 5's tool
// runs, each of them under a timeout of its own, and the model job's install
// step's guard around the install script it shares with the AI reviewer. Each
// is exactly as the fixture writes it, so a case that mistypes one fails in
// mutate.
const (
	// auditGovulncheckRun, auditOSVScanRun, auditGitleaksRun and auditZizmorRun
	// are one run of each of rows 3 to 5's tools, whole lines: the tool under its
	// timeout with its exit recorded, so that a tool that hangs is the check that
	// timed out and the check that failed is recorded as not run. A case takes the
	// timeout out of one of them.
	auditGovulncheckRun = "          GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 8m govulncheck -format json ./... > \"${out}/module.json\" 2> \"${out}/module.stderr\" || rc=$?\n"
	auditOSVScanRun     = "          /usr/bin/gnutimeout 8m osv-scanner scan source --recursive . > \"${out}/repository.json\" 2> \"${out}/repository.stderr\" || rc=$?\n"
	auditGitleaksRun    = "          /usr/bin/gnutimeout 15m gitleaks git --ignore-gitleaks-allow --redact --no-banner --log-level error --exit-code 2 --report-format json --report-path \"${out}/history.json\" . 2> \"${out}/history.stderr\" || rc=$?\n"
	auditZizmorRun      = "          /usr/bin/gnutimeout 4m zizmor --format json .github/workflows > \"${out}/zizmor.json\" 2> \"${out}/zizmor.stderr\" || rc=$?\n"

	// auditGovulncheckOutcome, auditGitleaksOutcome and auditZizmorOutcome are
	// rows 3 and 5's tool-failed branches, with the line above each that makes it
	// that row's alone (the module run's limits line, and gitleaks's and zizmor's
	// own labels): the branch that decides which exit codes are the tool's
	// findings and which are the check that failed (round G of PR 5c).
	auditGovulncheckOutcome = "            echo \"dependencies: the module scan timed out after 8 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ]; then\n"
	auditGitleaksOutcome = "            echo \"history-secrets: the history scan timed out after 15 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ] && [ \"${rc}\" -ne 2 ]; then\n"
	auditZizmorOutcome = "            echo \"workflows: the zizmor run timed out after 4 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ] && { [ \"${rc}\" -lt 11 ] || [ \"${rc}\" -gt 14 ]; }; then\n"

	// auditInstallCall is the model job's install step's call of the shared
	// install script, exactly as it ran before round F.
	auditInstallCall = "          .github/scripts/install-claude-code.sh \"${RUNNER_TEMP}/claude-code\" \"@anthropic-ai/claude-code-linux-x64@${CLAUDE_CODE_PIN_VERSION}\" \"${CLAUDE_CODE_PIN_INTEGRITY}\"\n"
)

var (
	// auditInstallError is the install guard's ::error line: the script itself,
	// shared with the AI reviewer, names no runbook step in either of its two
	// lines, so the workflow names the step that recovers both (a pin the pin
	// check holds, or a managed policy on the runner image).
	auditInstallError = "            echo \"::error title=Audit model::the Claude Code CLI did not install: see runbook step 11\"\n"
	// auditInstallGuard is the call under the whole-branch guard round F wraps it
	// in: the refusalBranch shape, the echo and the exit 1 each on a line of its
	// own. A case removes the branch, drops the exit 1 or runs the branch together
	// onto the echo's line.
	auditInstallGuard = "          if ! " + strings.TrimSuffix(strings.TrimPrefix(auditInstallCall, "          "), "\n") + "; then\n" +
		auditInstallError +
		"            exit 1\n" +
		"          fi\n"
)

// Round I's anchors (the reviewer's and the auditor's findings on PR 5c): the
// accepted shape's fixes, each exactly as the fixture writes it, so a case that
// mistypes one fails in mutate.
const (
	// auditSignatureFinding is row 7's cosign verify branch's finding condition,
	// widened to cosign's own refusal exits: v3 maps a missing signature, a
	// missing tag, no matching signature and no certificate on the signature to
	// 10, 11, 12 and 13, which are a finding about the release, never a tool that
	// failed (B1). auditSignatureFindingBefore is the branch that read only 1.
	auditSignatureFinding       = "            elif [ \"${rc}\" -eq 1 ] || { [ \"${rc}\" -ge 10 ] && [ \"${rc}\" -le 13 ]; }; then\n"
	auditSignatureFindingBefore = "            elif [ \"${rc}\" -eq 1 ]; then\n"

	// auditBinaryLoopBudget is row 9's loop budget: six archives of up to 2m tar
	// and 5m govulncheck are 42 minutes against the step's 20, so no archive's
	// scan starts after its 12th minute (M1).
	auditBinaryLoopBudget = "            if [ \"${SECONDS}\" -ge 720 ]; then\n" +
		"              echo \"binary-vulnerabilities: the budget of 12 minutes ran out before $(/usr/bin/gnubasename \"${archive}\")\" >> \"${results}/limits.txt\"\n" +
		"              continue\n" +
		"            fi\n"

	// auditHostileLoopBudget is row 13's run loop's budget: no run starts after
	// 12 minutes of the 20-minute step, so its last run's 6 minutes of timeouts
	// (create, start, kill, inspect and rm) and the image's removal end within it
	// (round J of PR 5c).
	auditHostileLoopBudget = "              if [ \"${SECONDS}\" -ge 720 ]; then\n" +
		"                echo \"hostile-inventories: the budget of 12 minutes ran out before ${name} as ${format}\" >> \"${results}/limits.txt\"\n" +
		"                continue\n" +
		"              fi\n"

	// auditRow8Pull is row 8's pull and the two lines around it: the block the
	// case that retries the pull in a loop with no budget replaces (M1's rule).
	auditRow8Pull = "          rc=0\n" +
		"          /usr/bin/gnutimeout 8m docker pull --platform linux/amd64 \"${image}@${digest}\" > \"${out}/pull.stdout\" 2> \"${out}/pull.stderr\" || rc=$?\n" +
		"          echo \"${rc}\" > \"${out}/pull.exit\"\n"

	// auditFuzzTree and auditFuzzStagingCopy are row 14's staging extraction and
	// its copy of the tree into the staging container: each command under a
	// timeout of its own with its exit recorded (M2).
	auditFuzzTree        = "          git archive --format=tar \"${GITHUB_SHA}\" | /usr/bin/gnutimeout 2m tar -C \"${src}\" -xf - 2> \"${out}/tree.stderr\" || rc=$?\n"
	auditFuzzStagingCopy = "          /usr/bin/gnutimeout 2m docker cp \"${src}\" \"${staging}:/src\" 2> \"${out}/staging-src.stderr\" || rc=$?\n"

	// auditFuzzLoopNext is the line right after row 14's plan-loop time gate in
	// both shapes: a case inserts a line before it to put that line past the
	// gate, whatever the gate's spelling.
	auditFuzzLoopNext = "            n=$((n + 1))\n"

	// auditFuzzStart is row 14's docker start after round 6 of issue #1016:
	// docker start has no --sig-proxy flag, so the start is bounded with timeout
	// -s KILL, whose SIGKILL ends the CLI at the deadline and still exits 124.
	auditFuzzStart = `/usr/bin/gnutimeout -s KILL "$((secs + 120))s" docker start --attach "${cid}"`

	// auditRuntimeState is row 11's read of the run container's exit state, under
	// a timeout of its own: the post-run docker commands are no less hangable
	// than the runs (L1).
	auditRuntimeState = "          /usr/bin/gnutimeout 1m docker inspect --format '{{.State.ExitCode}} {{.State.OOMKilled}}' \"${cid}\" > \"${out}/version.state\" || rc=$?\n"

	// auditReleaseFileGate and auditReleaseFileGateEnd are row 7's gate around
	// the release's file checks: they run only when the download brought the
	// files and checksums.txt with them, and its failure records a check that did
	// not run, never a checksum finding (L2).
	auditReleaseFileGate    = "          if [ \"${rel_ok}\" -eq 1 ]; then\n"
	auditReleaseFileGateEnd = "            done < <(find \"${rel}\" -maxdepth 1 -type f -print0)\n          fi\n"

	// auditLatestDigestShape and auditLatestReleaseShape are row 7's shape checks
	// of the two values latest.txt holds beside the tag: a registry answer or an
	// API answer of another shape is recorded as no value, never as one (L5).
	auditLatestDigestShape = "          if [[ ! \"${latest_digest}\" =~ ^sha256:[0-9a-f]{64}$ ]]; then\n" +
		"            latest_digest=\"\"\n" +
		"          fi\n"
	auditLatestReleaseShape = "          if [[ ! \"${latest_release}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n" +
		"            latest_release=\"\"\n" +
		"          fi\n"

	// auditNoDigestRecord is row 7's else: an image digest it could not resolve
	// leaves the signature and the two attestations unverified, which is a limits
	// line about this check, never a check that did not run (S4, round K).
	auditNoDigestRecord = "          else\n" +
		"            # No digest is no verification: the image's signature and its two attestations were not\n" +
		"            # checked, which is a limits line about this check, never a check that did not run and never\n" +
		"            # a part of it that ran.\n" +
		"            echo \"release-integrity: no image digest, so the image's signature and attestations were not verified\" >> \"${results}/limits.txt\"\n" +
		"          fi\n"

	// auditScorecardToolFailed, auditImagePullToolFailed, auditTrivyImageToolFailed,
	// auditTrivySBOMToolFailed and auditTrivyImageTimedOut are rows 6, 8 and 10's
	// branches for a run that did not time out but failed: scorecard, trivy and
	// docker pull each exit non-zero only on an error, and a check that did not
	// run is recorded in not-run.txt, never left to read as clean (L3).
	auditScorecardToolFailed = "          elif [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"scorecard tool-failed\" >> \"${results}/not-run.txt\"\n"
	auditImagePullToolFailed = "            echo \"image-pull timed out after 8 minutes\" >> \"${results}/limits.txt\"\n" +
		"          elif [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"image-pull tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n"
	auditTrivyImageToolFailed = "              echo \"image-scan: the image scan timed out after 8 minutes\" >> \"${results}/limits.txt\"\n" +
		"            elif [ \"${rc}\" -ne 0 ]; then\n" +
		"              echo \"image-scan tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"            fi\n"
	auditTrivySBOMToolFailed = "              echo \"image-scan: the SBOM scan timed out after 4 minutes\" >> \"${results}/limits.txt\"\n" +
		"            elif [ \"${rc}\" -ne 0 ]; then\n" +
		"              echo \"image-scan tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"            fi\n"
	auditTrivyImageTimedOut = "              echo \"image-scan timed-out\" >> \"${results}/not-run.txt\"\n" +
		"              echo \"image-scan: the image scan timed out after 8 minutes\" >> \"${results}/limits.txt\"\n"

	// auditRulesetExit is the ruleset ID's branch as it read before round I: a
	// shape it does not expect ends the whole step with exit 1, and so the run's
	// report (L6).
	auditRulesetExit = "            if [[ ! \"${id}\" =~ ^[0-9]+$ ]]; then\n" +
		"              echo \"::error title=Audit checks::a ruleset ID is no number: see runbook step 11\"\n" +
		"              exit 1\n" +
		"            fi\n"
)

// Round K's anchors (the reviewer's and the auditor's findings on PR 5c, round
// K): the accepted shape's per-part records (B1), its limits-only records for a
// part that is no whole check (B2), its malformed-checksums record (L4), its
// budget skips (S2), and the shapes the fit tripwire must refuse (L2, S1).
const (
	// The three end-of-step records: a check of several parts is written to
	// not-run.txt only when no part of it produced a result at all, which the
	// flag ran_any counts in shell.
	auditReleaseEndRecord = "          if [ \"${ran_any}\" -eq 0 ]; then\n" +
		"            echo \"release-integrity ${why:-tool-failed}\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n"
	auditHostileEndRecord = "          if [ \"${ran_any}\" -eq 0 ]; then\n" +
		"            echo \"hostile-inventories tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n"
	auditFuzzEndRecord = "          if [ \"${ran_any}\" -eq 0 ]; then\n" +
		"            if [ \"${gated_out}\" -eq 1 ] && [ \"${tool_failed}\" -eq 0 ]; then\n" +
		"              echo \"fuzzing timed-out\" >> \"${results}/not-run.txt\"\n" +
		"            else\n" +
		"              echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"            fi\n" +
		"          fi\n"

	// auditHostileRunCreate, auditHostileRunStart, auditFuzzTargetCreate and
	// auditFuzzTargetStart are rows 13 and 14's per-run and per-target outcomes
	// inside their loops, as round K writes them: the run's exit recorded, the part
	// marked as one that ran once it started (round L's K2, so the create's mark
	// follows its continue guard), and its timeout or failure in the limits, never
	// as the whole check that did not run.
	auditHostileRunCreate = "              echo \"${rc}\" > \"${out}/${run}.create.exit\"\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                echo \"hostile-inventories: the create for ${run} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"              elif [ \"${rc}\" -ne 0 ]; then\n" +
		"                echo \"hostile-inventories: the create for ${run} failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              fi\n"
	auditHostileRunStart = "              echo \"${rc}\" > \"${out}/${run}.exit\"\n" +
		"              ran_any=1\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
		"                echo \"hostile-inventories: ${run} timed out after 60 seconds, a finding candidate of the run\" >> \"${results}/limits.txt\"\n" +
		"              fi\n"
	auditFuzzTargetCreate = "            echo \"${rc}\" > \"${out}/targets/${n}-${name}.create.exit\"\n" +
		"            if [ \"${rc}\" -eq 124 ]; then\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"            elif [ \"${rc}\" -ne 0 ]; then\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"            fi\n"
	auditFuzzTargetStart = "            echo \"${rc}\" > \"${out}/targets/${n}-${name}.exit\"\n" +
		"            /usr/bin/gnutimeout 1m docker inspect --format '{{.State.StartedAt}} {{.State.OOMKilled}}' \"${cid}\" > \"${out}/targets/${n}-${name}.state\" 2>/dev/null || true\n" +
		"            started=\"\"\n" +
		"            oom=\"\"\n" +
		"            read -r started oom < \"${out}/targets/${n}-${name}.state\" || true\n" +
		"            if [ \"${started}\" = \"0001-01-01T00:00:00Z\" ]; then\n" +
		"              echo \"fuzzing: ${pkg} ${name}: docker start failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              tool_failed=1\n" +
		"            else\n" +
		"              ran_any=1\n" +
		"              ran_targets=\"${ran_targets} ${pkg} ${name} (${secs} seconds);\"\n" +
		"              if [ -z \"${started}\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name}: its state could not be read, exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${oom}\" = \"true\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name} was killed for memory\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${oom}\" != \"true\" ] && [ -n \"${started}\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -lt \"$(( ${secs} + 120 ))\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name} was killed (exit 137) before its deadline\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"            fi\n" +
		"            if [ \"${oom}\" != \"true\" ] && { [ \"${rc}\" -eq 124 ] || { [ \"${started}\" != \"\" ] && [ \"${started}\" != \"0001-01-01T00:00:00Z\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -ge \"$((secs + 120))\" ]; }; }; then\n" +
		"              /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
		"              echo \"fuzzing: ${pkg} ${name} timed out after its ${secs} seconds of fuzzing and 120 more\" >> \"${results}/limits.txt\"\n" +
		"            fi\n"

	// auditHostileRunCreateWhole and auditFuzzTargetCreateWhole are those two
	// branches as the accepted shape wrote them before round K: a part's timeout
	// and failure written to not-run.txt as the whole check not running, which is
	// B1. A case puts one back.
	auditHostileRunCreateWhole = "              echo \"${rc}\" > \"${out}/${run}.create.exit\"\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                echo \"hostile-inventories timed-out\" >> \"${results}/not-run.txt\"\n" +
		"                echo \"hostile-inventories: the create for ${run} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"              elif [ \"${rc}\" -ne 0 ]; then\n" +
		"                echo \"hostile-inventories tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"              fi\n"
	auditFuzzTargetCreateWhole = "            echo \"${rc}\" > \"${out}/targets/${n}-${name}.create.exit\"\n" +
		"            if [ \"${rc}\" -eq 124 ]; then\n" +
		"              echo \"fuzzing timed-out\" >> \"${results}/not-run.txt\"\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"            elif [ \"${rc}\" -ne 0 ]; then\n" +
		"              echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"            fi\n"

	// auditReleaseFileOutcomeWhole is one release file's attestation as the
	// accepted shape wrote it before round K: a file's refused attestation read as
	// the whole check that did not run (B1).
	auditReleaseFileOutcomeWhole = "              echo \"${rc}\" > \"${out}/attestations/${name}.exit\"\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                echo \"release-integrity timed-out\" >> \"${results}/not-run.txt\"\n" +
		"                echo \"release-integrity: the attestation of ${name} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"              elif [ \"${rc}\" -eq 1 ]; then\n" +
		"                echo \"release-integrity verification-failed\" >> \"${results}/verification-failed.txt\"\n" +
		"              elif [ \"${rc}\" -ne 0 ]; then\n" +
		"                echo \"release-integrity tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"              fi\n"

	// auditNoDigestNotRun is row 7's else as it read before round K: an image
	// digest that did not resolve written to not-run.txt as the whole check not
	// running (B1, S4).
	auditNoDigestNotRun = "          else\n" +
		"            echo \"release-integrity tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"release-integrity: no image digest, so the image's signature and attestations were not verified\" >> \"${results}/limits.txt\"\n" +
		"          fi\n"

	// auditMalformedChecksums is row 7's record of a checksums.txt that is no
	// empty and holds no well-formed line: a finding about the release, recorded
	// verification-failed, with the limits line that says why (L4).
	auditMalformedChecksums = "            ran_any=1\n" +
		"            # A checksums.txt that holds no well-formed line names no file of the release: that is a\n" +
		"            # finding about the release, recorded verification-failed with the limits line that says why,\n" +
		"            # never a tool that failed and never a silent pass.\n" +
		"            if [ -s \"${rel}/checksums.txt\" ] && [ ! -s \"${out}/checksums.filtered\" ]; then\n" +
		"              echo \"release-integrity verification-failed\" >> \"${results}/verification-failed.txt\"\n" +
		"              echo \"release-integrity: checksums.txt holds no well-formed line\" >> \"${results}/limits.txt\"\n" +
		"            fi\n"

	// auditWhyIDLine is the one not-run line of the checks job that no other rule
	// of the check pins: row 15's scorecard-admin record. The why id it ends in is
	// what the vocabulary test moves, so the check's list of why ids is pinned
	// against ci/auditpublish/internal/publish/vocabulary.go without any other
	// rule standing in for it.
	auditWhyIDLine = "          echo \"scorecard-admin needs-admin-read\" >> \"${results}/not-run.txt\"\n"

	// auditFuzzTargetRm is row 14's removal of a target's container, with the fi of
	// the branch above it, inside the budgeted loop: the lines the case of an
	// unbudgeted inner loop wraps in one.
	auditFuzzTargetRm = "            fi\n            /usr/bin/gnutimeout 1m docker rm -f \"${cid}\" > /dev/null || true\n"
)

// Round L's anchors (the reviewer's K1, K2, K3, K4 and K6 findings and the
// auditor's L1 on PR 5c, round L): row 7's download records the why it did not
// run at the step's end and only there, a run or a target counts only once it
// started, and the shapes fit must follow or refuse are the ones the accepted
// shape writes.
const (
	// auditReleaseDownloadBranches is row 7's download outcome as the accepted
	// shape writes it (K1): each branch records a limits line and the why, and the
	// step's end writes the one not-run line, so that a download that failed
	// beside a finding of the image half is that finding, never also a check that
	// did not run.
	auditReleaseDownloadBranches = "          if [ \"${rc}\" -eq 124 ]; then\n" +
		"            why=timed-out\n" +
		"            echo \"release-integrity: the release download timed out after 5 minutes\" >> \"${results}/limits.txt\"\n" +
		"            rel_ok=0\n" +
		"          elif [ \"${rc}\" -ne 0 ]; then\n" +
		"            why=tool-failed\n" +
		"            echo \"release-integrity: the release download failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"            rel_ok=0\n" +
		"          elif [ ! -s \"${rel}/checksums.txt\" ]; then\n" +
		"            why=results-missing\n" +
		"            echo \"release-integrity: no checksums.txt, so the release's files were neither checksummed nor attested\" >> \"${results}/limits.txt\"\n" +
		"            rel_ok=0\n" +
		"          fi\n"

	// auditReleaseDownloadNotRunBranches is that outcome as K1 finds it: the
	// not-run line written in the download's own branch, while the image half
	// still runs and may record a finding of the same check.
	auditReleaseDownloadNotRunBranches = "          if [ \"${rc}\" -eq 124 ]; then\n" +
		"            why=timed-out\n" +
		"            echo \"release-integrity timed-out\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"release-integrity: the release download timed out after 5 minutes\" >> \"${results}/limits.txt\"\n" +
		"            rel_ok=0\n" +
		"          elif [ \"${rc}\" -ne 0 ]; then\n" +
		"            why=tool-failed\n" +
		"            echo \"release-integrity tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"release-integrity: the release download failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"            rel_ok=0\n" +
		"          elif [ ! -s \"${rel}/checksums.txt\" ]; then\n" +
		"            why=results-missing\n" +
		"            echo \"release-integrity results-missing\" >> \"${results}/not-run.txt\"\n" +
		"            echo \"release-integrity: no checksums.txt, so the release's files were neither checksummed nor attested\" >> \"${results}/limits.txt\"\n" +
		"            rel_ok=0\n" +
		"          fi\n"

	// auditHostileRunCreateFixed and auditFuzzTargetCreateFixed are rows 13 and
	// 14's create outcome as the accepted shape writes it (K2): the exit recorded,
	// its limits lines, and the continue that skips the run, which is the only
	// count a create has (round M's M5: the started run's own ran_any=1 is the
	// one that counts it).
	auditHostileRunCreateFixed = "              echo \"${rc}\" > \"${out}/${run}.create.exit\"\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                echo \"hostile-inventories: the create for ${run} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"              elif [ \"${rc}\" -ne 0 ]; then\n" +
		"                echo \"hostile-inventories: the create for ${run} failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${rc}\" -ne 0 ]; then\n" +
		"                continue\n" +
		"              fi\n"
	auditFuzzTargetCreateFixed = "            echo \"${rc}\" > \"${out}/targets/${n}-${name}.create.exit\"\n" +
		"            if [ \"${rc}\" -eq 124 ]; then\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"            elif [ \"${rc}\" -ne 0 ]; then\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"            fi\n" +
		"            if [ \"${rc}\" -ne 0 ]; then\n" +
		"              tool_failed=1\n" +
		"              continue\n" +
		"            fi\n"

	// auditHostileRunCreateFailed and auditFuzzTargetCreateFailed are those
	// outcomes as K2 finds them: ran_any=1 right after the create's exit, before
	// the continue guard, so a create that failed counts as a run that ran and a
	// check whose every create failed reads as one that ran clean.
	auditHostileRunCreateFailed = "              echo \"${rc}\" > \"${out}/${run}.create.exit\"\n" +
		"              ran_any=1\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                echo \"hostile-inventories: the create for ${run} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"              elif [ \"${rc}\" -ne 0 ]; then\n" +
		"                echo \"hostile-inventories: the create for ${run} failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${rc}\" -ne 0 ]; then\n" +
		"                continue\n" +
		"              fi\n"
	auditFuzzTargetCreateFailed = "            echo \"${rc}\" > \"${out}/targets/${n}-${name}.create.exit\"\n" +
		"            tool_failed=1\n" +
		"            ran_any=1\n" +
		"            if [ \"${rc}\" -eq 124 ]; then\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} timed out after 2 minutes\" >> \"${results}/limits.txt\"\n" +
		"            elif [ \"${rc}\" -ne 0 ]; then\n" +
		"              echo \"fuzzing: the create for ${pkg} ${name} failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"            fi\n" +
		"            if [ \"${rc}\" -ne 0 ]; then\n" +
		"              tool_failed=1\n" +
		"              continue\n" +
		"            fi\n"

	// auditHostileRunStartUnmarked and auditFuzzTargetStartUnmarked are the
	// started run's and target's outcome without the line that counts them: a run
	// that began then counts for nothing, and a check whose every run began is
	// recorded as one that did not run at all.
	auditHostileRunStartUnmarked = "              echo \"${rc}\" > \"${out}/${run}.exit\"\n" +
		"              if [ \"${rc}\" -eq 124 ]; then\n" +
		"                /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
		"                echo \"hostile-inventories: ${run} timed out after 60 seconds, a finding candidate of the run\" >> \"${results}/limits.txt\"\n" +
		"              fi\n"
	auditFuzzTargetStartUnmarked = "            echo \"${rc}\" > \"${out}/targets/${n}-${name}.exit\"\n" +
		"            /usr/bin/gnutimeout 1m docker inspect --format '{{.State.StartedAt}} {{.State.OOMKilled}}' \"${cid}\" > \"${out}/targets/${n}-${name}.state\" 2>/dev/null || true\n" +
		"            started=\"\"\n" +
		"            oom=\"\"\n" +
		"            read -r started oom < \"${out}/targets/${n}-${name}.state\" || true\n" +
		"            if [ \"${started}\" = \"0001-01-01T00:00:00Z\" ]; then\n" +
		"              echo \"fuzzing: ${pkg} ${name}: docker start failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              tool_failed=1\n" +
		"            else\n" +
		"              ran_targets=\"${ran_targets} ${pkg} ${name} (${secs} seconds);\"\n" +
		"              if [ -z \"${started}\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name}: its state could not be read, exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${oom}\" = \"true\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name} was killed for memory\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${oom}\" != \"true\" ] && [ -n \"${started}\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -lt \"$(( ${secs} + 120 ))\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name} was killed (exit 137) before its deadline\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"            fi\n" +
		"            if [ \"${oom}\" != \"true\" ] && { [ \"${rc}\" -eq 124 ] || { [ \"${started}\" != \"\" ] && [ \"${started}\" != \"0001-01-01T00:00:00Z\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -ge \"$((secs + 120))\" ]; }; }; then\n" +
		"              /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
		"              echo \"fuzzing: ${pkg} ${name} timed out after its ${secs} seconds of fuzzing and 120 more\" >> \"${results}/limits.txt\"\n" +
		"            fi\n"

	// auditHostileRunFindingCandidate is row 13's finding-candidate limits line,
	// the one the run's own timeout writes (K6).
	auditHostileRunFindingCandidate = "echo \"hostile-inventories: ${run} timed out after 60 seconds, a finding candidate of the run\" >> \"${results}/limits.txt\""
)

// Round 7 and 8's anchors (issue #1016): row 14's start clock, the timeout
// branch that reads rc 137 past the elapsed time, the inspect of the
// container's state and its never-started and OOM records, a create's failure
// flag, and the plan failure that empties the plan file.
const (
	auditFuzzStateInspect = "            /usr/bin/gnutimeout 1m docker inspect --format '{{.State.StartedAt}} {{.State.OOMKilled}}' \"${cid}\" > \"${out}/targets/${n}-${name}.state\" 2>/dev/null || true\n"
	auditFuzzNeverStarted = "            started=\"\"\n" +
		"            oom=\"\"\n" +
		"            read -r started oom < \"${out}/targets/${n}-${name}.state\" || true\n" +
		"            if [ \"${started}\" = \"0001-01-01T00:00:00Z\" ]; then\n" +
		"              echo \"fuzzing: ${pkg} ${name}: docker start failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              tool_failed=1\n" +
		"            else\n" +
		"              ran_any=1\n" +
		"              ran_targets=\"${ran_targets} ${pkg} ${name} (${secs} seconds);\"\n" +
		"              if [ -z \"${started}\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name}: its state could not be read, exit ${rc}\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${oom}\" = \"true\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name} was killed for memory\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"              if [ \"${oom}\" != \"true\" ] && [ -n \"${started}\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -lt \"$(( ${secs} + 120 ))\" ]; then\n" +
		"                echo \"fuzzing: ${pkg} ${name} was killed (exit 137) before its deadline\" >> \"${results}/limits.txt\"\n" +
		"              fi\n" +
		"            fi\n"
	auditFuzzStartTimeout = "            if [ \"${oom}\" != \"true\" ] && { [ \"${rc}\" -eq 124 ] || { [ \"${started}\" != \"\" ] && [ \"${started}\" != \"0001-01-01T00:00:00Z\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -ge \"$((secs + 120))\" ]; }; }; then\n" +
		"              /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
		"              echo \"fuzzing: ${pkg} ${name} timed out after its ${secs} seconds of fuzzing and 120 more\" >> \"${results}/limits.txt\"\n" +
		"            fi\n"
	auditFuzzStartTimeout124 = "            if [ \"${oom}\" != \"true\" ] && [ \"${rc}\" -eq 124 ]; then\n" +
		"              /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
		"              echo \"fuzzing: ${pkg} ${name} timed out after its ${secs} seconds of fuzzing and 120 more\" >> \"${results}/limits.txt\"\n" +
		"            fi\n"
	auditFuzzCreateGuard = "            if [ \"${rc}\" -ne 0 ]; then\n" +
		"              tool_failed=1\n" +
		"              continue\n" +
		"            fi\n"
	auditFuzzCreateGuardNoFlag = "            if [ \"${rc}\" -ne 0 ]; then\n" +
		"              continue\n" +
		"            fi\n"
	auditFuzzPlanFailed = "          if [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"fuzzing: the plan of the shared budget failed with exit ${rc}, so no target was run\" >> \"${results}/limits.txt\"\n" +
		"            : > \"${out}/plan.txt\"\n" +
		"          fi\n"
	auditFuzzPlanFailedNoEmpty = "          if [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"fuzzing: the plan of the shared budget failed with exit ${rc}, so no target was run\" >> \"${results}/limits.txt\"\n" +
		"          fi\n"
)

// Round M's anchors (the reviewer's S1 and S2 and the auditor's L-1 and L-2 on
// PR 5c, round M): the two step ends the check accepts between a not-run record
// and the exit 0 that follows it, and the shell words that reach the why one of
// them writes.
const (
	// auditHostileStagingCreateEnd is row 13's staging create's own failure
	// record through the copy the step goes on to: the record in its elif, the
	// branch's fi, then the step's own guard, echo "finished" and the exit 0 that
	// ends it, and then the next part. It is the shape M1 breaks, one line at a
	// time, and the copy after it is what tells a record the step went on from.
	auditHostileStagingCreateEnd = "            echo \"hostile-inventories tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n" +
		"          if [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"finished\"\n" +
		"            exit 0\n" +
		"          fi\n" +
		"          rc=0\n" +
		"          /usr/bin/gnutimeout 1m docker cp \"${stage}\" \"${staging}:/work/\""
	// auditFuzzStagingCreateEnd is row 14's, the same shape in another step, so
	// that a rule the check applies to one row alone is caught.
	auditFuzzStagingCreateEnd = "            echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          fi\n" +
		"          if [ \"${rc}\" -ne 0 ]; then\n" +
		"            echo \"finished\"\n" +
		"            exit 0\n" +
		"          fi\n" +
		"          rc=0\n" +
		"          /usr/bin/gnutimeout 2m docker cp \"${src}\" \"${staging}:/src\""
	// auditHostileVerificationFailed is the finding one of row 13's parts writes,
	// which no not-run line may stand beside at the step's end (M1's (a)).
	auditHostileVerificationFailed = "            echo \"hostile-inventories verification-failed\" >> \"${results}/verification-failed.txt\"\n"
	// auditFuzzVerificationFailed is its row 14 counterpart.
	auditFuzzVerificationFailed = "            echo \"fuzzing verification-failed\" >> \"${results}/verification-failed.txt\"\n"
)

// auditWhyNotRunLiteral matches the publish core's whyNotRun map: its
// declaration through its closing brace.
var auditWhyNotRunLiteral = regexp.MustCompile(`(?s)var whyNotRun = map\[string\]string\{\n(.*?)\n\}`)

// auditWhyIDLiteral matches one why id of that map: a quoted key.
var auditWhyIDLiteral = regexp.MustCompile(`"([a-z0-9-]+)":`)

// auditVerificationBranch returns one of row 7's verifications' outcome branch,
// exactly as the accepted fixture writes it (round K): the exit recorded, the part
// marked as one that ran, a timeout and a failure in the limits lines of this
// check, and a refusal of the verification itself recorded as the finding
// verification-failed in the results. A verification whose refusal the tool
// reports with other exit codes passes them as cond (round I of PR 5c).
func auditVerificationBranch(indent, timedOut, failed string) string {
	return auditVerificationBranchWhen(indent, `[ "${rc}" -eq 1 ]`, timedOut, failed)
}

// auditVerificationBranchWhen returns row 7's outcome branch whose finding line
// reads cond, the condition of its elif.
func auditVerificationBranchWhen(indent, cond, timedOut, failed string) string {
	return indent + "ran_any=1\n" +
		indent + "if [ \"${rc}\" -eq 124 ]; then\n" +
		indent + "  echo \"release-integrity: " + timedOut + "\" >> \"${results}/limits.txt\"\n" +
		indent + "elif " + cond + "; then\n" +
		indent + "  echo \"release-integrity verification-failed\" >> \"${results}/verification-failed.txt\"\n" +
		indent + "elif [ \"${rc}\" -ne 0 ]; then\n" +
		indent + "  echo \"release-integrity: " + failed + "\" >> \"${results}/limits.txt\"\n" +
		indent + "fi\n"
}

// auditWithoutFinding returns one of row 7's outcome branches without its
// finding: the elif that reads the release's refusal and the record it writes,
// so that the branch records only a timeout and a tool that failed - the shape
// round E refuses, because the refusal then reads as a check that did not run.
func auditWithoutFinding(branch string) string {
	lines := strings.Split(strings.TrimSuffix(branch, "\n"), "\n")

	out := make([]string, 0, len(lines))

	for i := 0; i < len(lines); i++ {
		if strings.Contains(lines[i], `elif [ "${rc}" -eq 1 ]`) {
			i++

			continue
		}

		out = append(out, lines[i])
	}

	return strings.Join(out, "\n") + "\n"
}

// auditChecksum is one tool download of a download step: the job it runs in,
// the name its error gives it, the env: variable that holds its pin, the shell
// variable the step writes it under and the file the step writes the download
// to, which is the file it checksums.
type auditChecksum struct {
	job, tool, variable, dir, file string
	// step is the name of the step that downloads it: the same file, age.tar.gz,
	// is downloaded in three jobs, so a message that names the file alone says
	// nothing of where the download is (issue #941).
	step string
}

// auditChecksums are the accepted fixture's tool downloads, in the order the
// steps run them: the checks job's eight, the model job's three and the publish
// job's two. Each download is one guard of its own, so a case per download is
// what holds every one of them: a step whose guard is required once would still
// accept a download left bare. The two artifacts' zips are no tool pin: their
// digest comes from artifact.json, the check's own output, and zipDigest holds
// that check. The list is no hand list the check itself reads (issue #941): it is
// what the cases below mutate, one download at a time.
var auditChecksums = []auditChecksum{
	auditDownloadGitleaks, auditDownloadOsvScanner, auditDownloadZizmor, auditDownloadActionlint,
	auditDownloadChecksAge, auditDownloadScorecard, auditDownloadCosign, auditDownloadTrivy,
	auditDownloadBubblewrap, auditDownloadSocat, auditDownloadModelAge,
	auditDownloadPublishGitleaks, auditDownloadPublishAge,
}

// auditDownloadToolsStep is the checks and publish jobs' download step, and
// auditDownloadInstallStep the model job's: the steps the downloads are in.
const (
	auditDownloadToolsStep   = "Download the pinned tools and verify their checksums"
	auditDownloadInstallStep = "Install the pinned tools"
)

// The accepted fixture's downloads, one per curl in its steps: each one's file,
// the env: variable that holds its pin, the shell variable the step writes it
// under and the step it is in. The publish job's age is the one download under a
// variable of its own, ${dl}: a download's file is named the way its step names
// it, and a guard naming another file is no guard of it (issue #941).
var (
	auditDownloadGitleaks        = auditChecksum{"checks", "gitleaks", "GITLEAKS_SHA256", "${RUNNER_TEMP}", "gitleaks.tar.gz", auditDownloadToolsStep}
	auditDownloadOsvScanner      = auditChecksum{"checks", "osv-scanner", "OSV_SCANNER_SHA256", "${RUNNER_TEMP}", "osv-scanner", auditDownloadToolsStep}
	auditDownloadZizmor          = auditChecksum{"checks", "zizmor", "ZIZMOR_SHA256", "${RUNNER_TEMP}", "zizmor.tar.gz", auditDownloadToolsStep}
	auditDownloadActionlint      = auditChecksum{"checks", "actionlint", "ACTIONLINT_SHA256", "${RUNNER_TEMP}", "actionlint.tar.gz", auditDownloadToolsStep}
	auditDownloadChecksAge       = auditChecksum{"checks", "age", "AGE_SHA256", "${RUNNER_TEMP}", "age.tar.gz", auditDownloadToolsStep}
	auditDownloadScorecard       = auditChecksum{"checks", "scorecard", "SCORECARD_SHA256", "${RUNNER_TEMP}", "scorecard.tar.gz", auditDownloadToolsStep}
	auditDownloadCosign          = auditChecksum{"checks", "cosign", "COSIGN_SHA256", "${RUNNER_TEMP}", "cosign", auditDownloadToolsStep}
	auditDownloadTrivy           = auditChecksum{"checks", "trivy", "TRIVY_SHA256", "${RUNNER_TEMP}", "trivy.tar.gz", auditDownloadToolsStep}
	auditDownloadBubblewrap      = auditChecksum{"model", "bubblewrap", "BUBBLEWRAP_DEB_SHA256", "${dl}", "bubblewrap.deb", auditDownloadInstallStep}
	auditDownloadSocat           = auditChecksum{"model", "socat", "SOCAT_DEB_SHA256", "${dl}", "socat.deb", auditDownloadInstallStep}
	auditDownloadModelAge        = auditChecksum{"model", "age", "AGE_SHA256", "${dl}", "age.tar.gz", auditDownloadInstallStep}
	auditDownloadPublishGitleaks = auditChecksum{"publish", "gitleaks", "GITLEAKS_SHA256", "${RUNNER_TEMP}", "gitleaks.tar.gz", auditDownloadToolsStep}
	auditDownloadPublishAge      = auditChecksum{"publish", "age", "AGE_SHA256", "${dl}", "age.tar.gz", auditDownloadToolsStep}
)

// auditChecksumFile returns the file download d writes and checks, as the step
// names it: the message a case expects names that same text.
func auditChecksumFile(d auditChecksum) string {
	return d.dir + "/" + d.file
}

// auditStepLabel returns where download d is, as a message names it, without
// the step's line: the job and the step's name. A message holds the step's line
// between that label and its rule's text, so a case names the two apart, and a
// message that names the file alone fails it (issue #941).
func auditStepLabel(d auditChecksum) string {
	return "jobs: " + d.job + ": step \"" + d.step + "\""
}

// auditChecksumGuard returns download d's checksum check as the accepted fixture
// writes it: sha256sum under an if !, an error naming the tool, its job and the
// runbook step that fixes a pin the download no longer matches, and the exit 1
// that fails the step, each on a line of its own.
func auditChecksumGuard(d auditChecksum) string {
	return "          if ! " + auditChecksumCheck(d) + "; then\n" +
		"            echo \"::error title=Audit " + d.job + "::" + d.tool + "'s checksum differs from its pin: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"
}

// auditChecksumBare returns download d's checksum check as the fixture wrote it
// before the guard, and as a case that breaks one puts it back: sha256sum
// alone, whose failure is its own line and names no cause.
func auditChecksumBare(d auditChecksum) string {
	return "          " + auditChecksumCheck(d) + "\n"
}

// auditChecksumCheck is the comparison both forms are built from: the pin the
// step's env: holds, the file the step downloaded, and sha256sum --check.
func auditChecksumCheck(d auditChecksum) string {
	return "echo \"${" + d.variable + "}  " + auditChecksumFile(d) + "\" | /usr/bin/gnusha256sum --check --strict -"
}

// checksumsOf returns the downloads of the job's steps, in the order the steps
// run them: the ones a case that breaks a whole download step's guards changes
// together, so that a step is held to guard each check it makes whole and not a
// shape one of them keeps.
func checksumsOf(job string) []auditChecksum {
	var out []auditChecksum

	for _, d := range auditChecksums {
		if d.job == job {
			out = append(out, d)
		}
	}

	return out
}

// breakChecksums returns doc with every download of downloads replaced by what
// change returns for it.
func breakChecksums(t *testing.T, doc string, downloads []auditChecksum, change func(d auditChecksum) string) string {
	t.Helper()

	for _, d := range downloads {
		doc = mutate(t, doc, auditChecksumGuard(d), change(d))
	}

	return doc
}

// auditChecksumBreakages are the three ways every guard of one download step
// stops refusing a download that differs from its pin: put back to the bare
// sha256sum line, left without its exit 1, and run together onto the echo's
// line, whose echo, exit and fi are then words of one command that carries on.
var auditChecksumBreakages = []struct {
	name string
	of   func(d auditChecksum) string
}{
	{"put back to the bare sha256sum line", auditChecksumBare},
	{"left without their exit 1", func(d auditChecksum) string {
		return strings.Replace(auditChecksumGuard(d), "            exit 1\n", "", 1)
	}},
	{"run together onto the echo's line", func(d auditChecksum) string {
		return joinedBranch(auditChecksumGuard(d))
	}},
}

// auditDownloadUses are the accepted shape's downloads whose line that uses the
// file a guard checks is a line of its own in one place, with that line: the tar
// that unpacks the download, the dpkg that installs the deb and the install that
// puts the binary on PATH (issue #941). A guard moved below its own use refuses
// nothing the step then unpacks, installs or runs, so the file reaches the
// runner's PATH whether or not it matches its pin. The two gitleaks downloads are
// no row here: the checks and publish jobs' tar lines are one text.
var auditDownloadUses = []struct {
	download auditChecksum
	use      string
}{
	{auditDownloadOsvScanner, `/usr/bin/gnuinstall -m 0755 "${RUNNER_TEMP}/osv-scanner" "${bin}/osv-scanner"`},
	{auditDownloadZizmor, `tar -C "${bin}" -xzf "${RUNNER_TEMP}/zizmor.tar.gz" zizmor`},
	{auditDownloadActionlint, `tar -C "${bin}" -xzf "${RUNNER_TEMP}/actionlint.tar.gz" actionlint`},
	{auditDownloadChecksAge, `tar -C "${RUNNER_TEMP}" -xzf "${RUNNER_TEMP}/age.tar.gz"`},
	{auditDownloadScorecard, `tar -C "${bin}" -xzf "${RUNNER_TEMP}/scorecard.tar.gz" scorecard`},
	{auditDownloadCosign, `/usr/bin/gnuinstall -m 0755 "${RUNNER_TEMP}/cosign" "${bin}/cosign"`},
	{auditDownloadTrivy, `tar -C "${bin}" -xzf "${RUNNER_TEMP}/trivy.tar.gz" trivy`},
	{auditDownloadBubblewrap, `/usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`},
	{auditDownloadSocat, `/usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`},
	{auditDownloadModelAge, `tar -C "${dl}" -xzf "${dl}/age.tar.gz" age/age`},
	{auditDownloadPublishAge, `tar -C "${dl}" -xzf "${dl}/age.tar.gz" age/age`},
}

// auditDownloadWrongFiles are the guards that name another file than the curl
// they follow wrote: the copy of a neighbour's check in a download's place, and a
// file no curl of the step writes at all. Neither is a guard of the download,
// whatever pin it compares (issue #941).
var auditDownloadWrongFiles = []struct {
	name     string
	download auditChecksum
	check    string
}{
	{
		name:     "the checks job's scorecard guard naming trivy's file and pin",
		download: auditDownloadScorecard,
		check:    auditChecksumCheck(auditDownloadTrivy),
	},
	{
		name:     "the checks job's cosign guard naming a file no curl of the step writes",
		download: auditDownloadCosign,
		check:    "echo \"${COSIGN_SHA256}  ${RUNNER_TEMP}/cosign-linux-amd64\" | sha256sum --check --strict -",
	},
}

// auditGuardAfterUse returns doc with download d's guard taken out of its place
// and put back below use, the line that uses the file the guard checks. A use
// line that two steps share (the model and publish jobs' age unpack) is moved
// in d's own step.
func auditGuardAfterUse(t *testing.T, doc string, d auditChecksum, use string) string {
	t.Helper()

	doc = mutate(t, doc, auditChecksumGuard(d), "")

	old := use + "\n"
	if strings.Count(doc, old) == 1 {
		return mutate(t, doc, old, old+auditChecksumGuard(d))
	}

	job := strings.Index(doc, "\n  "+d.job+":\n")
	if job < 0 {
		t.Fatalf("the fixture holds no %s job", d.job)
	}

	step := strings.Index(doc[job:], "\n      - name: "+d.step+"\n")
	if step < 0 {
		t.Fatalf("the %s job holds no step %q", d.job, d.step)
	}

	step += job + 1
	end := strings.Index(doc[step:], "\n      - name: ")
	if end < 0 {
		end = len(doc) - step
	}

	end += step
	block := doc[step:end]

	if got := strings.Count(block, old); got != 1 {
		t.Fatalf("the %s job's step %q holds %q %d times, want exactly once", d.job, d.step, old, got)
	}

	block = strings.Replace(block, old, old+auditChecksumGuard(d), 1)

	return doc[:step] + block + doc[end:]
}

// auditPublishAgeURL is the release URL the publish job's age download reads:
// the cases that rewrite that download's flags keep it.
const auditPublishAgeURL = "https://github.com/FiloSottile/age/releases/download/${AGE_VERSION}/age-${AGE_VERSION#v}-linux-amd64.tar.gz"

// auditPublishAgeCurl is the publish job's age download as the accepted shape
// writes it: the browser of those cases, since its step's spec names no tool, so
// no hand-listed rule holds it and the derived rule is the only one that does.
const auditPublishAgeCurl = `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`

// auditUnreadableDownloads are the downloads the check cannot read, written in
// the publish job's age curl's place: an output file no double quotes make, a
// redirect of curl's output, a pipe after it, curl's own -O and --remote-name,
// and wget. Each is a download, so a check that reads the curls it understands
// and passes over the rest holds none of these to a pin (issue #941's review, A).
var auditUnreadableDownloads = []struct{ name, line string }{
	{"an unquoted -o", `          curl -fsSL -o ${dl}/x "` + auditPublishAgeURL + `"`},
	{"a single-quoted -o", `          curl -fsSL -o '${dl}/x' "` + auditPublishAgeURL + `"`},
	{"a redirect of its output", `          curl -fsSL "` + auditPublishAgeURL + `" > "${dl}/x"`},
	{"a pipe after it", `          curl -fsSL "` + auditPublishAgeURL + `" | tar -xz -C "${bin}"`},
	{"curl's -O in a short-flag group", `          curl -fsSLO "` + auditPublishAgeURL + `"`},
	{"curl's --remote-name", `          curl --remote-name "` + auditPublishAgeURL + `"`},
	{"wget instead of curl", `          wget -O "${dl}/x" "` + auditPublishAgeURL + `"`},
	// A curl that also writes a file by name is a download whose file the reader
	// cannot name: curl writes the URL's last segment for -O, --remote-name and
	// --remote-name-all, -: and --next start a second transfer whose flags the
	// reader would read as this one's, and a second file by name leaves the guard
	// of one of them held by the other (review round 3, B4).
	{"an -o and curl's -O", `          curl -fsSLo "${dl}/age.tar.gz" -O "` + auditPublishAgeURL + `"`},
	{"an --output and curl's --remote-name", `          curl -fsSL --output "${dl}/age.tar.gz" --remote-name "` + auditPublishAgeURL + `"`},
	{"an -o and curl's --remote-name-all", `          curl -fsSLo "${dl}/age.tar.gz" --remote-name-all "` + auditPublishAgeURL + `"`},
	{"an -o and curl's --next", `          curl -fsSLo "${dl}/age.tar.gz" --next "` + auditPublishAgeURL + `"`},
	{"an -o and curl's -:", `          curl -fsSLo "${dl}/age.tar.gz" -: "` + auditPublishAgeURL + `"`},
	// curl accepts any unambiguous prefix of a long option, so the flags below are
	// the ones the accepted shape refuses past their first letters: --remote-nam
	// and --remote-name-al name the URL's last segment, --nex starts a second
	// transfer, and --output-dir moves where -o writes (review round 4, A5).
	{"an --remote-nam beside the -o", `          curl -fsSLo "${dl}/age.tar.gz" --remote-nam "` + auditPublishAgeURL + `"`},
	{"an --remote-name-al beside the -o", `          curl -fsSLo "${dl}/age.tar.gz" --remote-name-al "` + auditPublishAgeURL + `"`},
	{"an --nex beside the -o", `          curl -fsSLo "${dl}/age.tar.gz" --nex "` + auditPublishAgeURL + `"`},
	{"an --output-dir beside the -o", `          curl -fsSLo "${dl}/age.tar.gz" --output-dir "${dl}/sub" "` + auditPublishAgeURL + `"`},
	// Two output flags in one curl command write two files, so the file the guard
	// below names is one of them and the other is held by no guard at all: the
	// command is one the reader cannot read, whatever the spelling of the values
	// (review round 4, A1).
	{"two -o flags, the guarded file last", auditTwoOutputsAgeCurl},
	{"two -o flags, the first unquoted", auditUnquotedFirstOutputAgeCurl},
	// A -O after a $( ) of the curl's own is the curl's -O: the substitution is a
	// command inside the one the curl runs, and its ) ends no command (review
	// round 4, A3).
	{"a -O after a $( ) of its own", `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" "$(basename x)" -O`},
	// A substitution opens where the shell opens one: a \$ inside double quotes is
	// a literal $, so the ( after it opens nothing and the -O after it is the
	// curl's own, and a $( that never closes leaves a command the reader cannot
	// follow to its end (review round 5, A1).
	{"a $( that a backslash escapes", `          curl -fsSL -o "${dl}/age.tar.gz" "\$(" -O "` + auditPublishAgeURL + `"`},
	{"a $( that never closes", `          curl -fsSLo "${dl}/age.tar.gz" "$(cat u"`},
	// --expand-output writes a second file beside the -o's, and -K, --config and
	// its abbreviations read flags from a file: each is an output or an option the
	// reader cannot see, so neither the file nor the guard is the download's
	// (review round 5, A2).
	{"an -o and curl's --expand-output", `          curl -fsSLo "${dl}/age.tar.gz" --expand-output "${dl}/x" "` + auditPublishAgeURL + `"`},
	{"a -K that reads an options file", `          curl -fsSLo "${dl}/age.tar.gz" -K "${dl}/cfg" "` + auditPublishAgeURL + `"`},
	{"a --config that reads an options file", `          curl -fsSLo "${dl}/age.tar.gz" --config "${dl}/cfg" "` + auditPublishAgeURL + `"`},
	{"a --con that reads an options file", `          curl -fsSLo "${dl}/age.tar.gz" --con "${dl}/cfg" "` + auditPublishAgeURL + `"`},
	// --expa is as short as --expand-output gets refused, and -K and -O join the
	// flags of a short-flag group as well as standing alone: curl bundles -K into
	// -sK, and -O and -K into groups that hold a digit (-0O) or a # (-#K), which
	// it reads as -0 and -# beside them (review round 6, A).
	{"a --expa for --expand-output", `          curl -fsSLo "${dl}/age.tar.gz" --expa "${dl}/cfg" "` + auditPublishAgeURL + `"`},
	{"a -K in a short-flag group", `          curl -fsSLo "${dl}/age.tar.gz" -sK "${dl}/cfg" "` + auditPublishAgeURL + `"`},
	{"curl's -O in a short-flag group that holds a digit", `          curl -fsSLo "${dl}/age.tar.gz" -0O "` + auditPublishAgeURL + `"`},
	{"a -K in a short-flag group that holds a #", `          curl -fsSLo "${dl}/age.tar.gz" -#K "${dl}/cfg" "` + auditPublishAgeURL + `"`},
}

// auditTwoOutputsAgeCurl and auditUnquotedFirstOutputAgeCurl are one curl
// command that writes two files by two -o flags, the guarded ${dl}/age.tar.gz
// second: the reader reads one output file per curl, so it reads neither of
// these, and the first writes its second value unquoted as well (review round 4,
// A1).
const (
	auditTwoOutputsAgeCurl          = `          curl -fsSL -o "${dl}/evil" "https://example.com/evil" -o "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`
	auditUnquotedFirstOutputAgeCurl = `          curl -fsSL -o evil "https://example.com/evil" -o "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`
)

// auditWrappedAgeCurl is the publish job's age curl with its flags split across
// \ continuations: one command to the shell, so one download, and the same file
// the check must read (issue #941's review, B).
const auditWrappedAgeCurl = "          curl -fsSLo \\\n" +
	"            \"${dl}/age.tar.gz\" \\\n" +
	"            \"" + auditPublishAgeURL + "\""

// auditLongOutputAgeCurl and auditLongOutputEqualsAgeCurl write the same file by
// --output, with the value after a space and after =: the two forms the check
// must read as a download (issue #941's review, F).
const (
	auditLongOutputAgeCurl       = `          curl -fsSL --output "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`
	auditLongOutputEqualsAgeCurl = `          curl -fsSL --output="${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`
)

// auditHeaderAgeCurl is the same download with a header that holds -o: the flag
// inside the header's value is no output file, and the -o after it is the one
// that writes the file (issue #941's review, E).
const auditHeaderAgeCurl = `          curl -fsSL -H "X-y: -o" -o "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`

// auditNestedAgeGuard is the publish job's age guard inside a block of its own,
// one line below the curl: the guard must be the next command line after the
// curl, at the curl's own indentation, so a guard of an enclosing block holds no
// download (issue #941's review, C).
const auditNestedAgeGuard = "          if [ -z \"${SKIP:-}\" ]; then\n" +
	"            if ! echo \"${AGE_SHA256}  ${dl}/age.tar.gz\" | /usr/bin/gnusha256sum --check --strict -; then\n" +
	"              echo \"::error title=Audit publish::age's checksum differs from its pin: see runbook step 11\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"          fi\n"

// auditAgeUseLine is the publish job's line that unpacks the age download the
// accepted shape writes, and auditAgeUseByName is that use spelt from the
// download's directory, so the line names age.tar.gz and not ${dl}/age.tar.gz:
// a guard below it is not the curl's next line, whatever the tar wrote (issue
// #941's review, C).
const (
	auditAgeUseLine     = `          tar -C "${dl}" -xzf "${dl}/age.tar.gz" age/age`
	auditAgeUseByName   = "          cd \"${dl}\"\n          tar -xzf age.tar.gz\n"
	auditPublishAgeFile = "${dl}/age.tar.gz"
)

// auditAgeCurlInBlock is the publish job's age curl inside an enclosing if, at
// the curl's own indentation below it, with the guard after the enclosing block's
// fi: the curl is one block in from the guard, which is the shallower direction
// of the same fault as auditNestedAgeGuard (review round 3, B1).
const auditAgeCurlInBlock = "          if [ -n \"${SKIP:-}\" ]; then\n" +
	"  " + auditPublishAgeCurl + "\n" +
	"          fi"

// auditQuotedDownloadNames are two lines that name a curl and a wget inside a
// quoted value, after the guarded download: no command runs either, so the
// derived rule holds no download of them (review round 3, B2).
const auditQuotedDownloadNames = "          echo \"::error title=Audit publish::no curl -fsSLo \\\"${dl}/ghost.tar.gz\\\" and no wget -O \\\"${dl}/ghost.tar.gz\\\" in this step: see runbook step 11\""

// auditTwoDownloadsAgeLine are two downloads on one logical line: a second curl
// after a ; and a curl followed by a wget. The reader reads one output flag of
// one curl per line, so a line that runs two downloads is one it cannot read
// (review round 3, B3).
const (
	auditTwoDownloadsAgeLine   = `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"; curl -fsSLo "${dl}/ghost.tar.gz" "` + auditPublishAgeURL + `"`
	auditCurlThenWgetAgeLine   = `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && wget -O "${dl}/ghost.tar.gz" "` + auditPublishAgeURL + `"`
	auditBacktickAgeCurl       = "          x=`curl -fsSLo \"${dl}/age.tar.gz\" \"" + auditPublishAgeURL + "\"`"
	auditAnsiCAgeCurl          = `          x=$'\'' curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`
	auditChainedInstallAgeCurl = `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && sudo install -o root "${dl}/age.tar.gz" "${bin}/age"`
	auditChainedTarAgeCurl     = `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && tar -o "${dl}/z" -xf "${dl}/age.tar.gz"`
)

// auditAbsoluteAgeCurl is the publish job's age curl written by its absolute
// path: the reader reads curl by the word the shell would run, so the download
// is the one the derived rule holds, with or without its guard (review round 3,
// B5).
const auditAbsoluteAgeCurl = `          /usr/bin/curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`

// auditChainedAgeCurls are the publish job's age curl with a second command
// chained onto its own logical line: that command runs after the curl and
// before the guard on the next line, whatever it writes and however it spells
// the file - a use of the download is no use of a spelling, and the guard's
// place is what keeps the file from being read before its pin is checked (review
// round 4, A2).
var auditChainedAgeCurls = []struct{ name, line string }{
	{"a tar that names the file from $dl", `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && tar -xzf "$dl/age.tar.gz" -C "$bin"`},
	{"a tar that names another variable", `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && tar -xf "$f"`},
	{"a subshell that unpacks the file in its own directory", `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && (cd "${dl}" && tar -xzf age.tar.gz)`},
	// This chain only names a file beside the download, and it is still a use: the
	// rule reads the chain, not what each command spells, so the guard below it is
	// as late as one below a tar of the same file (review round 4, A2).
	{"an echo that names a file beside the download", `          curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `" && echo "${dl}/age.tar.gz.bak"`},
}

// auditSubstitutionAgeCurl is the publish job's age download with its URL as a
// $( ) inside double quotes: the substitution is a command of the curl's own,
// and the ) that ends it ends no part of the curl, so the -o after it is the
// curl's output flag and the guard below the curl checks the file it wrote
// (review round 4, A3).
const auditSubstitutionAgeCurl = `          curl -fsSL "$(/usr/bin/gnureadlink u)" -o "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`

// auditEscapedAgeCurl and auditBacktickEscapedAgeCurl are the publish job's age
// curl written with an escaped command word, \curl: the shell runs curl, so the
// download is the one the guard below must hold, and a line that also holds a
// backtick is one the reader cannot follow (review round 4, A4).
const (
	auditEscapedAgeCurl         = `          \curl -fsSLo "${dl}/age.tar.gz" "` + auditPublishAgeURL + `"`
	auditBacktickEscapedAgeCurl = "          x=`\\curl -fsSLo \"${dl}/age.tar.gz\" \"" + auditPublishAgeURL + "\"`"
)

// Issue #944's anchors: the checks job reads go.mod's Go once, puts the toolchain
// that go line fetched first on PATH and switches nothing after it, then holds
// govulncheck to that Go with a self-test and with the GO111MODULE=off go list
// probe go/packages itself uses. Each anchor is exactly as the fixture writes it,
// so a case that mistypes one fails in mutate.
const (
	// auditGoInstallGovulncheck is the install of the pinned govulncheck: (c) and
	// (d) below come after it, since a go install pkg@version looks its module's
	// deprecation up through the proxy and cannot run once GOTOOLCHAIN=local and
	// GOPROXY=off hold.
	auditGoInstallGovulncheck = "          GOBIN=\"${bin}\" go install \"golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}\"\n"

	// auditGoroot reads the GOROOT of the toolchain go.mod's go line names, the
	// one the install fetched, and the guard checks that the go the pin puts on
	// PATH reports exactly go.mod's Go: the runner image's own preinstalled Go is
	// one it cannot be.
	auditGoroot = "          goroot=\"$(GOTOOLCHAIN=\"go${gomod_go}\" go env GOROOT)\"\n"

	auditToolchainGuard = "          if [ \"$(GOTOOLCHAIN=local \"${goroot}/bin/go\" env GOVERSION)\" != \"go${gomod_go}\" ]; then\n" +
		"            echo \"::error title=Audit checks::the go on PATH is not go.mod's go${gomod_go}: see runbook step 11\"\n" +
		"            exit 1\n" +
		"          fi\n"

	// auditGorootPath puts that toolchain first on PATH, and auditToolchainEnv
	// makes every later go command in the job run it: GOTOOLCHAIN=local switches
	// no toolchain, so the go a step runs is the go the probe and govulncheck
	// run, and no older one the runner image holds.
	auditGorootPath    = "          echo \"${goroot}/bin\" >> \"${GITHUB_PATH}\"\n"
	auditToolchainEnv  = "          echo \"GOTOOLCHAIN=local\" >> \"${GITHUB_ENV}\"\n"
	auditSelfTestMkdir = "          /usr/bin/gnumkdir -p \"${RUNNER_TEMP}/results/govulncheck\"\n"

	// auditSelfTest is the source scan's exact command, its stdout thrown away and
	// its stderr in the results directory: run once here, where a govulncheck that
	// cannot load the checkout's packages with go.mod's Go fails the run with a
	// message of its own, rather than writing no verdict in row 3. Its timeout is
	// the scan's own 8 minutes (row 3), so a self-test that hangs can never outlast
	// the check it stands in for.
	auditSelfTest = "          GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 8m govulncheck -format json ./... > /dev/null 2> \"${RUNNER_TEMP}/results/govulncheck/selftest.stderr\" || rc=$?\n"

	// auditReleaseTagsProbe is the probe go/packages makes to read the go it runs
	// with: with GO111MODULE=off no toolchain switch happens, so the release tags
	// are the go on PATH's, and the last of them is that go's language version
	// go1.<minor>. auditReleaseTagsGuard refuses any other, which is the Go an
	// older preinstalled go reports and the one that cannot load go.mod's
	// standard library.
	auditReleaseTagsProbe = "          tags=\"$(GO111MODULE=off go list -e -f '{{context.ReleaseTags}}' -- unsafe)\"\n"
)

var (
	// auditSelfTestError and auditReleaseTagsError are the two probes' ::error
	// lines, each naming runbook step 11: a branch that names none says neither
	// what failed nor how to recover it (PRD #175, a failed run is visible).
	auditSelfTestError = "            echo \"::error title=Audit checks::govulncheck could not load the checkout's packages with go.mod's Go: see runbook step 11\"\n"

	// auditSelfTestBranch is the self-test's failure branch, whole.
	auditSelfTestBranch = "          if [ \"${rc}\" -ne 0 ]; then\n" +
		auditSelfTestError +
		"            exit 1\n" +
		"          fi\n"

	auditReleaseTagsError = "            echo \"::error title=Audit checks::the GO111MODULE=off probe reports another Go than go.mod's go${gomod_minor}: see runbook step 11\"\n"

	// auditReleaseTagsGuard is the probe's last-tag check, whole.
	auditReleaseTagsGuard = "          if [ \"${tags##* }\" != \"go${gomod_minor}]\" ]; then\n" +
		auditReleaseTagsError +
		"            exit 1\n" +
		"          fi\n"
)

// auditWorkflowCase is one case of TestAuditWorkflow: a mutation of the accepted
// shape, and the part of a message it must draw.
type auditWorkflowCase struct {
	name     string
	workflow string
	// wantIn is a part of a message the check must return for the case, and
	// the accepted shape does not draw; "" means no message at all.
	wantIn string
	// wantAll is every part of one message the check must draw for the case and
	// the accepted shape does not, all in that one message, so that a case cannot
	// pass for another rule's refusal of the same line: issue #634's case
	// variants, whose upper-case key the mapping reader refuses too, and every
	// permission-* row on the App token, which pins the permission rule itself by
	// the words it states (issue #984's review).
	wantAll []string
	// wantNot are the words the message the case's wantAll names must not hold:
	// a rule that names the place an entry stands may spell it two ways, and a
	// case pins the one its line is in.
	wantNot []string
	// wantNone are the words no message the case draws may hold: a rule that reads
	// one download's file must not demand a guard for a file another command only
	// names after it (review round 3, B8).
	wantNone []string
}

// TestAuditWorkflowAcceptsTheAcceptedShape pins that the accepted fixture draws
// no message: every case of TestAuditWorkflow is a mutation of it, and a check
// that refuses it would refuse the workflow itself.
func TestAuditWorkflowAcceptsTheAcceptedShape(t *testing.T) {
	t.Parallel()

	if got := check.AuditWorkflow(auditWorkflowFixtureBytes(t)); len(got) != 0 {
		t.Errorf("AuditWorkflow(%s) = %q, want no message: the fixture is the accepted shape of the scheduled audit's workflow", auditWorkflowFixture, got)
	}
}

// auditWorkflowFixtureBytes returns the accepted shape's bytes.
func auditWorkflowFixtureBytes(t *testing.T) []byte {
	t.Helper()

	src, err := os.ReadFile(auditWorkflowFixture)
	if err != nil {
		t.Fatalf("read %s: %v; the accepted shape of the audit workflow is the file every case mutates", auditWorkflowFixture, err)
	}

	return src
}

// auditFuzzGateAtLimit returns doc with row 14's fuzz time gate's limit
// replaced by limit, matching the gate whatever threshold doc currently
// carries: a case can pin the old -ge 2700 gate before and after the workflow
// moves to 2640.
func auditFuzzGateAtLimit(t *testing.T, doc string, limit int) string {
	t.Helper()

	gate := regexp.MustCompile(`(?m)^([ \t]*if \[ "\$\(\(SECONDS \+ 1 \+ secs \+ 480\)\)" -ge )([0-9]+)( \]; then)$`)
	if got := len(gate.FindAllString(doc, -1)); got != 1 {
		t.Fatalf("the fixture holds %d row 14 time gates (if [ \"$((SECONDS + 1 + secs + 480))\" -ge <limit> ]; then), want exactly once", got)
	}

	return gate.ReplaceAllString(doc, "${1}"+strconv.Itoa(limit)+"${3}")
}

// auditFuzzLoopGate returns row 14's fuzz time gate block as doc writes it,
// whatever its limit: a case that edits the gate block works on the fixture in
// hand, whether it still holds the old 2700 gate or has moved to 2640.
func auditFuzzLoopGate(t *testing.T, doc string) string {
	t.Helper()

	gate := regexp.MustCompile(`(?m)^[ \t]*if \[ "\$\(\(SECONDS \+ 1 \+ secs \+ 480\)\)" -ge [0-9]+ \]; then\n[ \t]+gated_out=1\n[ \t]+echo [^\n]*\n[ \t]+continue\n[ \t]*fi(?:\n|$)`)
	found := gate.FindAllString(doc, -1)
	if len(found) != 1 {
		t.Fatalf("the fixture holds %d row 14 time gates, want exactly once", len(found))
	}

	return found[0]
}

// auditCurlDownloadPattern matches a curl download as the check reads one: curl
// as the word a command starts with, also by an absolute path, under sudo and
// escaped (\curl), with an output flag whose value is double-quoted, -o, -o=,
// --output or --output=. The fixture is joined over its \ continuations and
// stripped of its comment lines first, so the pattern counts what the reader
// reads and no line a pull request commented out (issue #941's review, G; review
// round 3, B9; review round 5, A3).
var auditCurlDownloadPattern = regexp.MustCompile(`(?:^|[\s;&|(\\])(?:sudo[ \t]+)?(?:[^\s;&|()]*/)?curl[ \t][^\n]*(?:-[A-Za-z]*o|--output)=?[ \t]*"`)

// auditReadableScript returns doc with every \ continuation joined onto the line
// it continues and every whole comment line dropped: the text the reader reads a
// curl from, so the count of downloads is the count of guards it must find
// (review round 3, B9).
func auditReadableScript(doc string) string {
	var out []string

	cur := ""

	for _, line := range strings.Split(doc, "\n") {
		if body, ok := strings.CutSuffix(line, `\`); ok {
			cur += body + " "

			continue
		}

		out = append(out, cur+line)
		cur = ""
	}

	if cur != "" {
		out = append(out, cur)
	}

	kept := out[:0]

	for _, line := range out {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			kept = append(kept, line)
		}
	}

	return strings.Join(kept, "\n")
}

// TestAuditWorkflowChecksumsCoverEveryCurl pins that auditChecksums names every
// curl download of the accepted shape, one entry each: the cases that remove a
// download's guard are drawn from that list, so a download the list leaves out
// has no case of its own and could be left unguarded without a test failing
// (issue #941's review, G). The fixture is counted, not the list, so a download
// added to the shape fails here until its author adds the entry and its case.
func TestAuditWorkflowChecksumsCoverEveryCurl(t *testing.T) {
	t.Parallel()

	fixture := auditReadableScript(string(auditWorkflowFixtureBytes(t)))
	if got := len(auditCurlDownloadPattern.FindAllStringIndex(fixture, -1)); got != len(auditChecksums) {
		t.Fatalf("%s holds %d curls that write a file, and auditChecksums names %d downloads: add an entry to auditChecksums, and with it the case TestAuditWorkflow draws from it, for every curl download the shape gains, so no download goes without a case that leaves it bare (issue #941)",
			auditWorkflowFixture, got, len(auditChecksums))
	}

	// The pattern counts the forms the reader reads, so a download written in one
	// of them is no download the count leaves out (review round 3, B9).
	for _, form := range []struct{ name, doc string }{
		{"a short-flag group that ends in o", `curl -fsSLo "${dl}/x" "https://example.com/x"`},
		{"-o after =", `curl -o="${dl}/x" "https://example.com/x"`},
		{"--output after a space", `curl --output "${dl}/x" "https://example.com/x"`},
		{"--output after =", `curl --output="${dl}/x" "https://example.com/x"`},
		{"a sudo curl", `sudo curl -fsSLo "${dl}/x" "https://example.com/x"`},
		{"an absolute path", `/usr/bin/curl -fsSLo "${dl}/x" "https://example.com/x"`},
		{"an escaped command word", `\curl -fsSLo "${dl}/x" "https://example.com/x"`},
		{"flags on \\ continuations", "curl -fsSLo \\\n  \"${dl}/x\" \\\n  \"https://example.com/x\""},
	} {
		t.Run("the pattern counts a download written with "+form.name, func(t *testing.T) {
			t.Parallel()

			if got := len(auditCurlDownloadPattern.FindAllStringIndex(auditReadableScript(form.doc), -1)); got != 1 {
				t.Errorf("auditCurlDownloadPattern counts %d downloads in %q, want 1: the pattern reads the forms the check reads, so the fixture's count is the guards the shape must hold (issue #941's review, G)", got, form.doc)
			}
		})
	}
}

// joinedBranch returns guard, a guard's whole header and branch, with the
// branch's lines run together onto the echo's line: the echo, the exit and the
// fi are then words of one command, which prints and carries on - the branch
// refuses nothing while the header still matches.
func joinedBranch(guard string) string {
	lines := strings.Split(strings.TrimSuffix(guard, "\n"), "\n")

	return lines[0] + "\n" + strings.Join(lines[1:], " ") + "\n"
}

// auditLineNumber is a line number the check quotes: a step's "(line N)" and a
// line-ruled message's "line N: ".
var auditLineNumber = regexp.MustCompile(`\(line [0-9]+\)|^line [0-9]+: `)

// auditFresh returns the messages got draws that the accepted shape does not,
// compared without their line numbers: a case that adds or removes a line moves
// every line below it, and the check then reports the same problem at another
// line, which is no complaint of the case's own. A complaint is fresh when the
// accepted shape draws none of its kind; a fixture the check refuses makes every
// case undecidable, so it fails the test here rather than being logged past (the
// reviewer's N2, round K).
func auditFresh(t *testing.T, accepted, got []string) []string {
	t.Helper()

	if len(accepted) != 0 {
		t.Fatalf("the accepted shape %s draws %d messages, want none (%q is the first): every case's fresh diff is taken from them, so a fixture the check refuses decides no case",
			auditWorkflowFixture, len(accepted), accepted[0])
	}

	seen := make(map[string]bool, len(accepted))

	for _, m := range accepted {
		seen[auditLineNumber.ReplaceAllString(m, "(line)")] = true
	}

	out := make([]string, 0, len(got))

	for _, m := range got {
		if !seen[auditLineNumber.ReplaceAllString(m, "(line)")] {
			out = append(out, m)
		}
	}

	return out
}

// auditToolchainEnvEntry returns the step-level env: entry, the key line and its
// value's line, that sets GOTOOLCHAIN to value: the env: form of the shell
// assignment the toolchain rule already reads.
func auditToolchainEnvEntry(value string) string {
	return "        env:\n          GOTOOLCHAIN: " + value + "\n"
}

// TestAuditWorkflowWhyIDsMatchThePublishCore pins the checks job's closed list of
// why ids (round K's B2): every not-run.txt line the checks job writes ends in a
// why id that ci/auditpublish/internal/publish/vocabulary.go's whyNotRun holds,
// read here at test time as the other cross-file pins read theirs, and an id that
// file does not hold is refused. The line the cases move is row 15's
// scorecard-admin record, which no other rule of the check pins: the case's
// message can be the why-id one and no other.
func TestAuditWorkflowWhyIDsMatchThePublishCore(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	for _, id := range auditPublishWhyIDs(t) {
		t.Run("the why id "+id+" is accepted", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, auditWhyIDLine, "          echo \"scorecard-admin "+id+"\" >> \"${results}/not-run.txt\"\n")

			if got := auditFresh(t, accepted, check.AuditWorkflow([]byte(doc))); len(got) != 0 {
				t.Errorf("AuditWorkflow() draws %q for a not-run line whose why id is %q, which vocabulary.go holds: the check's list of why ids is short of it", got, id)
			}
		})
	}

	for _, id := range []string{"unexpected-ruleset", "unexpected-target"} {
		t.Run("the why id "+id+" is refused", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, auditWhyIDLine, "          echo \"scorecard-admin "+id+"\" >> \"${results}/not-run.txt\"\n")

			fresh := auditFresh(t, accepted, check.AuditWorkflow([]byte(doc)))

			joined := strings.Join(fresh, "\n")
			if !strings.Contains(joined, id) || !strings.Contains(joined, "is no why id") {
				t.Errorf("AuditWorkflow() = %q, want a message naming %q as no why id: vocabulary.go holds no such id, so a not-run line ending in it is a why the report cannot render", fresh, id)
			}
		})
	}

	// Round L's K7: the cases above prove every why id vocabulary.go holds is
	// accepted, and an id neither holds is refused, but an id the check holds and
	// the publish core does not would pass them. Both lists are the one set.
	t.Run("the check's list is the publish core's, both ways", func(t *testing.T) {
		t.Parallel()

		want := auditPublishWhyIDs(t)
		got := check.AuditWhyIDs()

		slices.Sort(want)
		slices.Sort(got)

		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("check.AuditWhyIDs() and vocabulary.go's whyNotRun differ (-publish core +check):\n%s\n"+
				"an id only the check holds is a not-run line it accepts and the core cannot render, which publishes no report, "+
				"and an id only the core holds is one the workflow cannot write (PRD #175 milestone 2, ADR 0040)", diff)
		}
	})
}

// auditPublishWhyIDs returns the why ids ci/auditpublish/internal/publish/
// vocabulary.go's whyNotRun map holds, read from the file at test time.
func auditPublishWhyIDs(t *testing.T) []string {
	t.Helper()

	path := filepath.FromSlash("../../../../ci/auditpublish/internal/publish/vocabulary.go")

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v; the check's list of why ids is pinned against it", path, err)
	}

	m := auditWhyNotRunLiteral.FindSubmatch(src)
	if m == nil {
		t.Fatalf("%s holds no var whyNotRun = map[string]string{...}: the check's list of why ids is pinned against it", path)
	}

	var ids []string

	for _, e := range auditWhyIDLiteral.FindAllSubmatch(m[1], -1) {
		ids = append(ids, string(e[1]))
	}

	if len(ids) == 0 {
		t.Fatalf("%s's whyNotRun holds no why id", path)
	}

	return ids
}

// TestAuditWorkflowRunScalars pins issue #1067 part 3: every run: key of
// scheduled-security-audit.yml outside a literal block body is exactly run: |.
// A literal block (|, and nothing else: no |-, >, >-, >+, quoted or plain
// scalar, anchor, tag, flow mapping or next-line value) is the one scalar that
// keeps its lines as written and lets yamlread.LiteralBlock read it, so every
// other run: shape is refused with a message naming run: and wanting a literal
// block (|). Lines indented deeper than a run: | key are its body and are
// skipped, so a run: >- or - run: "x" in a heredoc inside the block is not
// refused. The documents are raw line snippets, including a step's dash
// (- run: >-) and an indented key (  run: >-), because the rule is a line-based
// check of the workflow's run: keys. Every refusal's message holds "run:" and
// "want a literal block (|)"; a folded block scalar's also holds "folded", and
// an unclosed quoted scalar's also holds "does not close".
func TestAuditWorkflowRunScalars(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		doc     string
		wantAll []string
	}{
		{
			name:    "a folded run scalar with clip chomping",
			doc:     "run: >\n  echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
		{
			name:    "a folded run scalar stripping its final newline",
			doc:     "run: >-\n  echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
		{
			name:    "a folded run scalar keeping its final newlines",
			doc:     "run: >+\n  echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
		{
			name:    "a folded run scalar on a step's dash line",
			doc:     "- run: >-\n  echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
		{
			name:    "a folded run scalar indented under a step",
			doc:     "  run: >-\n    echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
		{
			name:    "a literal block run scalar stripping its final newline",
			doc:     "run: |-\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name:    "a single-line plain run scalar",
			doc:     "run: echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name:    "a single-line double-quoted run scalar",
			doc:     "run: \"echo ok\"\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name:    "a single-line single-quoted run scalar",
			doc:     "run: 'echo ok'\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name:    "a double-quoted run scalar that does not close on its line",
			doc:     "run: \"echo ok\n",
			wantAll: []string{"run:", "does not close", "want a literal block (|)"},
		},
		{
			name:    "a single-quoted run scalar that does not close on its line",
			doc:     "run: 'echo ok\n",
			wantAll: []string{"run:", "does not close", "want a literal block (|)"},
		},
		{
			name:    "an indented single-quoted run scalar that does not close on its line",
			doc:     "  run: 'echo ok\n",
			wantAll: []string{"run:", "does not close", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: an anchor on a folded scalar.
			name:    "a run scalar with an anchor and a folded block",
			doc:     "run: &cmd >-\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: a tag on a folded scalar.
			name:    "a run scalar with a tag and a folded block",
			doc:     "run: !!str >-\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: an anchor on an unclosed quote.
			name:    "a run scalar with an anchor and an unclosed quote",
			doc:     "run: &cmd \"a\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: the value on the next indented line.
			name:    "a run scalar whose folded value is on the next line",
			doc:     "run:\n  >-\n    echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: the value on the next indented line.
			name:    "a run scalar whose quoted value is on the next line",
			doc:     "run:\n  \"echo ok\"\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: a run key inside a flow mapping.
			name:    "a run scalar inside a flow mapping",
			doc:     "- {name: x, run: \"a b\"}\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			// A review finding of issue #1067: a plain scalar continued on the
			// next, deeper-indented line.
			name:    "a plain run scalar with a deeper-indented continuation line",
			doc:     "run: echo ok\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name: "a literal block run scalar with clip chomping",
			doc:  "run: |\n  echo ok\n",
		},
		{
			// A step written with the dash on the key's line: the run body is
			// indented past the key and the sibling key at the same indent as
			// run: ends the body without being read as a second run: key (issue
			// #1071 part 2b).
			name: "a literal block run scalar on a step's dash line with a sibling key after its body",
			doc:  "- run: |\n    echo ok\n  shell: bash\n",
		},
		{
			// The body of a run: | block is skipped: neither a run: >- nor a
			// - run: "x" line in a heredoc inside it is a run: key of the
			// workflow, so neither is refused (issue #1067 part 3's review).
			name: "a literal block run scalar with run: lines in its body",
			doc:  "run: |\n  set -euo pipefail\n  cat <<'EOF'\n  run: >-\n  - run: \"x\"\n  EOF\n",
		},
		{
			name:    "a literal block run scalar with an indentation indicator",
			doc:     "run: |2\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name:    "a literal block run scalar with an indentation indicator and strip chomping",
			doc:     "run: |-2\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name:    "a literal block run scalar with a comment after the indicator",
			doc:     "run: | # comment\n  echo ok\n",
			wantAll: []string{"run:", "want a literal block (|)"},
		},
		{
			name: "a literal block run scalar with a tab after the colon",
			doc:  "run:\t|\n  echo ok\n",
		},
		{
			name:    "a folded run scalar with a tab after the colon",
			doc:     "run:\t>-\n  echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
		{
			// The inner run: | is inside another key's literal block; after its
			// deeper body lines are skipped, the real step key ends the skip and
			// its folded scalar is refused.
			name:    "a run: | inside another key's block scalar followed by a real folded step key",
			doc:     "env:\n  FOO: |\n    run: |\n      echo inner\nrun: >-\n  echo ok\n",
			wantAll: []string{"run:", "folded", "want a literal block (|)"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			messages := check.AuditWorkflow([]byte(tc.doc))

			if len(tc.wantAll) == 0 {
				for _, m := range messages {
					for _, marker := range []string{"folded", "quoted scalar", "does not close", "want a literal block (|)"} {
						if strings.Contains(m, marker) {
							t.Errorf("AuditWorkflow(%q) = %q, want no run-scalar refusal naming %q: the style is allowed (issue #1067 part 3)", tc.doc, m, marker)
						}
					}
				}

				return
			}

			for _, m := range messages {
				if slices.ContainsFunc(tc.wantAll, func(want string) bool { return !strings.Contains(m, want) }) {
					continue
				}

				return
			}

			t.Errorf("AuditWorkflow(%q) = %q, want a message holding every one of %q: every run: key outside a literal block body must be exactly run: | (issue #1067 part 3)", tc.doc, messages, tc.wantAll)
		})
	}
}

// TestAuditWorkflow holds the scheduled security audit's workflow to
// check.AuditWorkflow: the frame, the two ciphertexts and the reach of every
// secret. Each case changes one part of the accepted shape and must draw a
// message the accepted shape does not, whose text names the part the case
// changes (wantIn). A case that draws no new message, or one that does not name
// what it broke, fails.
func TestAuditWorkflow(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))
	fuzzGate := auditFuzzLoopGate(t, acceptedWorkflow)

	// Every case's fresh diff is taken from the accepted shape's messages, so a
	// fixture the check refuses decides no case: auditFresh fails the test rather
	// than logging it, and TestAuditWorkflowAcceptsTheAcceptedShape is what
	// refuses the fixture on its own name.

	// withStep returns the accepted workflow with step inserted at the head of
	// the job's steps, named head.
	withStep := func(head, step string) string {
		return mutate(t, acceptedWorkflow, head, step+head)
	}

	// withoutStep returns the accepted workflow with step removed.
	withoutStep := func(step string) string {
		return mutate(t, acceptedWorkflow, step, "")
	}

	// moveStep returns the accepted workflow with step taken out of its place and
	// put back before head: withStep(head, withoutStep(step)) is no move, since
	// withStep always mutates the accepted workflow and so pastes a second copy of
	// the whole document in place of head.
	moveStep := func(head, step string) string {
		return mutate(t, withoutStep(step), head, step+head)
	}

	// The model job's upload step, whose head the cases that add a step to the
	// model job anchor on.
	const auditModelUpload = "      - name: Upload the model's ciphertext\n"

	// auditGoModulesStepHead is the checks job's "Download the Go modules" step
	// as far as its name: the step before it ends with the install step's one
	// GOTOOLCHAIN write, and the model job's step of the same name follows another
	// step, so the two lines name the checks job's step alone. The cases that give
	// that step an env: entry anchor on it, before its timeout-minutes: the
	// reader takes a step's keys by name, in whatever order they stand.
	const auditGoModulesStepHead = auditToolchainEnv + "      - name: Download the Go modules\n"

	// auditGoModulesRunHead is that step through its run script's first command:
	// the cases that add a line to its run script anchor on it, so the line lands
	// inside the checks job's step alone, never the model job's step of the same
	// name.
	const auditGoModulesRunHead = auditGoModulesStepHead + "        timeout-minutes: 13\n        run: |\n          set -euo pipefail\n          go mod download\n"

	// auditChecksJobHead is the checks job's opening, its key and its name line:
	// the case that gives the job an env: entry anchors on it, the job's env: at
	// the indent of its keys and the entry one level deeper.
	const auditChecksJobHead = "  checks:\n    name: Checks\n"

	// procStatusPath is another path under /proc/, which the supply-chain reads
	// rule refuses: no literal in this test names the process's environment file
	// (test/lint TestTestTreeNamesNoProcEnviron).
	procStatusPath := "/proc/1/status"

	tests := []auditWorkflowCase{
		// The accepted shape, and the reading that must not depend on the line
		// ends.
		{name: "the accepted shape", workflow: acceptedWorkflow},
		{name: "CRLF line ends", workflow: strings.ReplaceAll(acceptedWorkflow, "\n", "\r\n")},

		// The triggers: a workflow_dispatch with nothing to fill in, and no other
		// event. Any other trigger lets a run start where no audit belongs, and an
		// input is a value a caller chooses.
		{
			name:     "a push trigger",
			workflow: mutate(t, acceptedWorkflow, auditDispatchTrigger, auditDispatchTrigger+"  push:\n"),
			wantIn:   "push",
		},
		{
			name:     "a pull_request trigger",
			workflow: mutate(t, acceptedWorkflow, auditDispatchTrigger, auditDispatchTrigger+"  pull_request:\n"),
			wantIn:   "pull_request",
		},
		{
			name:     "a pull_request_target trigger",
			workflow: mutate(t, acceptedWorkflow, auditDispatchTrigger, auditDispatchTrigger+"  pull_request_target:\n"),
			wantIn:   "pull_request_target",
		},
		{
			name:     "a workflow_run trigger",
			workflow: mutate(t, acceptedWorkflow, auditDispatchTrigger, auditDispatchTrigger+"  workflow_run:\n"),
			wantIn:   "workflow_run",
		},
		{
			name:     "an issue_comment trigger",
			workflow: mutate(t, acceptedWorkflow, auditDispatchTrigger, auditDispatchTrigger+"  issue_comment:\n"),
			wantIn:   "issue_comment",
		},
		{
			// The schedule is the second and last trigger (PRD #175 milestone 3):
			// without it the audit runs only when the maintainer starts it by
			// hand, and a dead schedule passes unseen.
			name:     "no schedule trigger",
			workflow: mutate(t, acceptedWorkflow, auditScheduleTrigger, ""),
			wantIn:   "schedule",
		},
		{
			// The schedule holds exactly one entry: a second date the cron names
			// is no cadence the gap threshold accounts for.
			name:     "a second cron",
			workflow: mutate(t, acceptedWorkflow, auditCron, auditCron+auditCron),
			wantIn:   "cron",
		},
		{
			name:     "another cron value",
			workflow: mutate(t, acceptedWorkflow, auditCron, "    - cron: '0 3 * * 1'\n"),
			wantIn:   "cron",
		},
		{
			name: "inputs on the dispatch",
			workflow: mutate(t, acceptedWorkflow, auditDispatchTrigger,
				auditDispatchTrigger+"    inputs:\n      force:\n        description: Accept whatever is there\n"),
			wantIn: "inputs",
		},

		// One guard condition, textually identical in every job's if: and in the
		// concurrency group: main only, a run's first attempt only, the schedule or
		// the owner. A weaker guard in one place opens exactly that path.
		{
			name:     "another guard in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditChecksIf, "    timeout-minutes: 359\n    if: ${{ always() }}\n"),
			wantIn:   "guard",
		},
		{
			name:     "another guard in the model job",
			workflow: mutate(t, acceptedWorkflow, auditModelIf, "    timeout-minutes: 215\n    if: ${{ github.ref == 'refs/heads/main' }}\n"),
			wantIn:   "guard",
		},
		{
			name:     "another guard in the publish job",
			workflow: mutate(t, acceptedWorkflow, auditPublishIf, "    timeout-minutes: 90\n    if: ${{ github.ref == 'refs/heads/main' && github.run_attempt == 1 }}\n"),
			wantIn:   "guard",
		},
		{
			name:     "no guard in the publish job",
			workflow: mutate(t, acceptedWorkflow, auditPublishIf, "    timeout-minutes: 90\n"),
			wantIn:   "guard",
		},
		{
			name:     "another guard in the concurrency group",
			workflow: mutate(t, acceptedWorkflow, auditConcurrencyGroup, "  group: ${{ github.ref == 'refs/heads/main' && 'scheduled-security-audit' || format('skipped-{0}', github.run_id) }}\n"),
			wantIn:   "group",
		},
		{
			// A run the guard skips must neither queue behind nor cancel a real
			// one, so its group is its own run's.
			name:     "a group with no skipped fallthrough",
			workflow: mutate(t, acceptedWorkflow, "format('skipped-{0}', github.run_id)", "github.run_id"),
			wantIn:   "skipped-",
		},
		{
			name:     "a concurrency that cancels the run in progress",
			workflow: mutate(t, acceptedWorkflow, auditCancelProgress, "  cancel-in-progress: true\n"),
			wantIn:   "cancel-in-progress",
		},
		{
			name:     "no cancel-in-progress",
			workflow: mutate(t, acceptedWorkflow, auditCancelProgress, ""),
			wantIn:   "cancel-in-progress",
		},

		// GITHUB_TOKEN: nothing at the top level, and only read scopes in a job.
		// The image is public, so no job needs packages.
		{
			name:     "a top-level permissions with a scope",
			workflow: mutate(t, acceptedWorkflow, "permissions: {}\n", "permissions:\n  contents: read\n"),
			wantIn:   "permissions",
		},
		{
			name:     "contents: write in every job",
			workflow: mutateEvery(t, acceptedWorkflow, "      contents: read\n", "      contents: write\n"),
			wantIn:   "write",
		},
		{
			name:     "an extra scope in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, auditChecksPermissions+"      packages: read\n"),
			wantIn:   "packages",
		},
		{
			// Issue #660: row 15 lists the repository's open pull requests page by
			// page through the pulls endpoint, which the checks job's token reads
			// with pull-requests beside issues.
			name:     "the checks job without the pull-requests scope",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, strings.Replace(auditChecksPermissions, "      pull-requests: read\n", "", 1)),
			wantIn:   "pull-requests",
		},
		{
			name:     "a pull-requests write in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, strings.Replace(auditChecksPermissions, "      pull-requests: read\n", "      pull-requests: write\n", 1)),
			wantIn:   "pull-requests",
		},
		{
			// The list of the checks job's scopes is closed: a scope its rows do
			// not read with is refused, so the token reaches no further than they
			// need.
			name:     "another extra scope in the checks job beside pull-requests",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, auditChecksPermissions+"      statuses: read\n"),
			wantIn:   "statuses",
		},
		{
			name:     "an extra scope in the model job",
			workflow: mutate(t, acceptedWorkflow, auditModelPermissions, auditModelPermissions+"      issues: read\n"),
			wantIn:   "issues",
		},
		{
			name:     "an extra scope in the publish job",
			workflow: mutate(t, acceptedWorkflow, auditPublishPermissions, auditPublishPermissions+"      security-events: read\n"),
			wantIn:   "security-events",
		},

		// The environment and the runner are the ones ADR 0040 recorded, for every
		// job: a secret is only limited to main by the environment, and a newer
		// image would change the coreutils and bubblewrap under the audit.
		{
			name:     "no environment on the model job",
			workflow: mutate(t, acceptedWorkflow, "    environment: security-audit\n"+auditModelPermissions, auditModelPermissions),
			wantIn:   "environment",
		},
		{
			name:     "another environment on the publish job",
			workflow: mutate(t, acceptedWorkflow, "    environment: security-audit\n    # GITHUB_TOKEN reads only: contents for the checkout, actions for the\n"+auditPublishPermissions, "    environment: production\n    # GITHUB_TOKEN reads only: contents for the checkout, actions for the\n"+auditPublishPermissions),
			wantIn:   "security-audit",
		},
		{
			name:     "a moving runner image",
			workflow: mutateEvery(t, acceptedWorkflow, "    runs-on: ubuntu-26.04\n", "    runs-on: ubuntu-latest\n"),
			wantIn:   "ubuntu-26.04",
		},
		{
			name:     "the old runner image",
			workflow: mutateEvery(t, acceptedWorkflow, "    runs-on: ubuntu-26.04\n", "    runs-on: ubuntu-24.04\n"),
			wantIn:   "ubuntu-26.04",
		},

		// The jobs run in order: the model job reads the checks' results, the
		// publish job the model's.
		{
			name:     "no needs on the model job",
			workflow: mutate(t, acceptedWorkflow, "    needs: checks\n", ""),
			wantIn:   "needs",
		},
		{
			name:     "no needs on the publish job",
			workflow: mutate(t, acceptedWorkflow, "    needs: model\n", ""),
			wantIn:   "needs",
		},

		// Every checkout is of the main commit the run started on, with no
		// credential kept and no sparse checkout: the audit's copy must be the
		// whole tree its findings quote.
		{
			name:     "a checkout without ref",
			workflow: mutateEvery(t, acceptedWorkflow, auditCheckoutRef, ""),
			wantIn:   "${{ github.sha }}",
		},
		{
			name:     "a checkout keeping the credential",
			workflow: mutateEvery(t, acceptedWorkflow, auditNoCredentials, "          persist-credentials: true\n"),
			wantIn:   "persist-credentials",
		},
		{
			name:     "a checkout without persist-credentials",
			workflow: mutateEvery(t, acceptedWorkflow, auditNoCredentials, ""),
			wantIn:   "persist-credentials",
		},
		{
			name:     "a sparse checkout",
			workflow: mutateEvery(t, acceptedWorkflow, auditNoCredentials, auditNoCredentials+"          sparse-checkout: internal\n"),
			wantIn:   "sparse-checkout",
		},

		// Every step and every job has a timeout, and no job's reaches GitHub's
		// six-hour limit: a hung check or model run ends on the workflow's own
		// terms.
		{
			name:     "a step without a timeout",
			workflow: mutate(t, acceptedWorkflow, auditRecordStep, "      - name: Record the audited commit and the latest release tag\n"),
			wantIn:   "timeout-minutes",
		},
		{
			name:     "a job without a timeout",
			workflow: mutate(t, acceptedWorkflow, "    timeout-minutes: 359\n", ""),
			wantIn:   "timeout-minutes",
		},
		{
			name:     "a job timeout at GitHub's limit",
			workflow: mutate(t, acceptedWorkflow, "    timeout-minutes: 359\n", "    timeout-minutes: 360\n"),
			wantIn:   "timeout-minutes",
		},

		// Every action is pinned to a commit, and says which release that commit
		// is: a tag moves, a commit does not.
		{
			name:     "an action pinned by tag",
			workflow: mutateEvery(t, acceptedWorkflow, auditCheckoutUses, "        uses: actions/checkout@v7.0.1\n"),
			wantIn:   "checkout@v7.0.1",
		},
		{
			name:     "an action pinned without a version comment",
			workflow: mutateEvery(t, acceptedWorkflow, auditCheckoutPin, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1"),
			wantIn:   "version comment",
		},

		// No expression reaches a script: a value from the run reaches the shell
		// through env: and files alone, so no text of it can become a command.
		{
			name: "an expression in a run body",
			workflow: mutate(t, acceptedWorkflow, "          tag=\"$(gh api \"repos/${GH_REPO}/releases/latest\" --jq .tag_name)\"\n",
				"          echo \"${{ github.event_name }}\n          tag=\"$(gh api \"repos/${GH_REPO}/releases/latest\" --jq .tag_name)\"\n"),
			wantIn: "${{",
		},

		// Every environment secret at once is one expression away, and none of the
		// three forms may appear anywhere.
		{
			name:     "a secrets lookup in the bracket form",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          ALL_SECRETS: ${{ secrets[format('{0}', 'AUDIT_APP_PRIVATE_KEY')] }}\n"),
			wantIn:   "secrets[",
		},
		{
			name:     "toJSON(secrets)",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          ALL_SECRETS: ${{ toJSON(secrets) }}\n"),
			wantIn:   "toJSON(secrets)",
		},
		{
			name:     "secrets: inherit",
			workflow: mutate(t, acceptedWorkflow, "    needs: checks\n", "    needs: checks\n    secrets: inherit\n"),
			wantIn:   "inherit",
		},

		// Each secret is read in exactly one place, and each job reads only the
		// one its work needs.
		{
			name:     "the subscription token in the model job's env",
			workflow: mutate(t, acceptedWorkflow, "    needs: checks\n", "    needs: checks\n    env:\n      CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			wantIn:   "CLAUDE_CODE_OAUTH_TOKEN",
		},
		{
			name:     "the subscription token at the workflow level",
			workflow: mutate(t, acceptedWorkflow, "jobs:\n", "env:\n  CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n\njobs:\n"),
			wantIn:   "CLAUDE_CODE_OAUTH_TOKEN",
		},
		{
			name:     "the subscription token in a with: input",
			workflow: mutate(t, acceptedWorkflow, "          name: model-result\n", "          name: model-result\n          token: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"),
			wantIn:   "CLAUDE_CODE_OAUTH_TOKEN",
		},
		{
			name: "the subscription token in a run body",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnuchmod -R a-w /srv/audit/checkout\n",
				"          echo \"${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\" > /dev/null\n          /usr/bin/gnuchmod -R a-w /srv/audit/checkout\n"),
			wantIn: "CLAUDE_CODE_OAUTH_TOKEN",
		},
		{
			name: "the subscription token in a second step",
			workflow: withStep(auditModelUpload, "      - name: Print the token\n"+
				"        timeout-minutes: 5\n"+
				"        env:\n"+
				"          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"+
				"        run: |\n"+
				"          set -euo pipefail\n"+
				"          echo ok\n"),
			wantIn: "CLAUDE_CODE_OAUTH_TOKEN",
		},
		{
			name:     "the model key's private half outside its decrypt step",
			workflow: mutate(t, acceptedWorkflow, "      - name: Copy the checkout into the audit directory\n"+auditPrivilegedShellLine+"        timeout-minutes: 10\n", "      - name: Copy the checkout into the audit directory\n"+auditPrivilegedShellLine+"        timeout-minutes: 10\n        env:\n          AUDIT_MODEL_PRIVATE_KEY: ${{ secrets.AUDIT_MODEL_PRIVATE_KEY }}\n"),
			wantIn:   "AUDIT_MODEL_PRIVATE_KEY",
		},
		{
			name:     "the publish key's private half outside the publish job",
			workflow: mutate(t, acceptedWorkflow, "          PATH: /usr/sbin:/usr/bin:/sbin:/bin\n          AUDIT_PUBLISH_PUBLIC_KEY: ${{ vars.AUDIT_PUBLISH_PUBLIC_KEY }}\n", "          PATH: /usr/sbin:/usr/bin:/sbin:/bin\n          AUDIT_PUBLISH_PUBLIC_KEY: ${{ vars.AUDIT_PUBLISH_PUBLIC_KEY }}\n          AUDIT_PUBLISH_PRIVATE_KEY: ${{ secrets.AUDIT_PUBLISH_PRIVATE_KEY }}\n"),
			wantIn:   "AUDIT_PUBLISH_PRIVATE_KEY",
		},
		{
			name:     "the App's key outside the publish job",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          AUDIT_APP_PRIVATE_KEY: ${{ secrets.AUDIT_APP_PRIVATE_KEY }}\n"),
			wantIn:   "AUDIT_APP_PRIVATE_KEY",
		},
		{
			name:     "the fingerprint key in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          AUDIT_FINGERPRINT_KEY: ${{ secrets.AUDIT_FINGERPRINT_KEY }}\n"),
			wantIn:   "AUDIT_FINGERPRINT_KEY",
		},
		{
			name:     "the fingerprint key in the publish job's env",
			workflow: mutate(t, acceptedWorkflow, "    needs: model\n", "    needs: model\n    env:\n      AUDIT_FINGERPRINT_KEY: ${{ secrets.AUDIT_FINGERPRINT_KEY }}\n"),
			wantIn:   "AUDIT_FINGERPRINT_KEY",
		},
		{
			name:     "a secret in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          AUDIT_PUBLISH_PRIVATE_KEY: ${{ secrets.AUDIT_PUBLISH_PRIVATE_KEY }}\n"),
			wantIn:   "AUDIT_PUBLISH_PRIVATE_KEY",
		},
		{
			name:     "github.token in the checks job's env",
			workflow: mutate(t, acceptedWorkflow, "    timeout-minutes: 359\n", "    timeout-minutes: 359\n    env:\n      GH_TOKEN: ${{ github.token }}\n"),
			wantIn:   "github.token",
		},
		{
			name:     "GITHUB_TOKEN in the model step's env",
			workflow: mutate(t, acceptedWorkflow, auditModelEnv, auditModelEnv+"          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n"),
			wantIn:   "GITHUB_TOKEN",
		},

		// The App's token is minted in the publish job alone, from its own client
		// ID and key, narrowed to the exact four permissions the report needs and
		// no other (ADR 0040's amendment, issues #986 and #1014). Each missing
		// permission, an extra one, a value other than write, a key given twice or
		// a case variant of a key is refused by name, and the rule names the audit
		// App's token, never the secrets reader's.
		{
			name:     "no App token step",
			workflow: withoutStep(auditAppTokenStep),
			wantIn:   "audit App's token",
		},
		{
			name:     "an App token action pinned by tag",
			workflow: mutateEvery(t, acceptedWorkflow, "actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0", "actions/create-github-app-token@v3.4.0"),
			wantIn:   "create-github-app-token@v3.4.0",
		},
		{
			name:     "an App token without permission-contents",
			workflow: mutate(t, acceptedWorkflow, auditAppContentsPermission, ""),
			wantAll:  []string{"holds no permission-contents", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an App token without permission-pull-requests",
			workflow: mutate(t, acceptedWorkflow, auditAppPullRequestsPermission, ""),
			wantAll:  []string{"holds no permission-pull-requests", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an App token without permission-issues",
			workflow: mutate(t, acceptedWorkflow, auditAppIssuesPermission, ""),
			wantAll:  []string{"holds no permission-issues", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an App token without permission-repository-advisories",
			workflow: mutate(t, acceptedWorkflow, auditAppRepositoryAdvisoriesPermission, ""),
			wantAll:  []string{"holds no permission-repository-advisories", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "a workflows permission on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppPrivateKey, auditAppPrivateKey+"          permission-workflows: write\n"),
			wantAll:  []string{"permission-workflows", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an administration permission on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppPrivateKey, auditAppPrivateKey+"          permission-administration: read\n"),
			wantAll:  []string{"permission-administration", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "a security-events permission on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppPrivateKey, auditAppPrivateKey+"          permission-security-events: write\n"),
			wantAll:  []string{"permission-security-events", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "a read permission-contents on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppContentsPermission, "          permission-contents: read\n"),
			wantAll:  []string{`with: permission-contents is "read", want write`, "the audit App's token"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "a permission-contents given twice on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppPrivateKey, auditAppPrivateKey+auditAppContentsPermission),
			wantAll:  []string{"permission-contents", "the audit App's token"},
			wantNot:  []string{"secrets reader"},
		},
		{
			// GitHub Actions reads an input's name without regard to case: the check
			// lower-cases the key before its permission- prefix check, so the
			// permission rule itself refuses a case variant, and the mapping reader's
			// refusal of the upper-case key is a second message that names no rule.
			name:     "a mixed-case permission-contents on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppContentsPermission, "          Permission-Contents: write\n"),
			wantAll:  []string{"Permission-Contents", "the audit App's token"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an upper-case permission-issues on the App token",
			workflow: mutate(t, acceptedWorkflow, auditAppIssuesPermission, "          PERMISSION-ISSUES: write\n"),
			wantAll:  []string{"PERMISSION-ISSUES", "the audit App's token"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "the App token step in the model job",
			workflow: moveStep(auditModelUpload, auditAppTokenStep),
			wantIn:   "audit App's token",
		},

		// Two ciphertexts cross, by exact name, with a one-day retention, and
		// nothing else crosses.
		{
			name:     "another name on the checks' artifact",
			workflow: mutate(t, acceptedWorkflow, "          name: checks-result\n", "          name: checks\n"),
			wantIn:   "checks-result",
		},
		{
			name:     "another name on the model's artifact",
			workflow: mutate(t, acceptedWorkflow, "          name: model-result\n", "          name: audit-result\n"),
			wantIn:   "model-result",
		},
		{
			name:     "another name on the tool outputs' artifact",
			workflow: mutate(t, acceptedWorkflow, "          name: checks-publish\n", "          name: tools\n"),
			wantIn:   "checks-publish",
		},
		{
			name:     "no encrypt of the tool outputs",
			workflow: withoutStep(auditToolsEncryptStep),
			wantIn:   "Encrypt the tool outputs to the publish key",
		},
		{
			name: "the tool outputs' encrypt step to another key",
			workflow: mutate(t, acceptedWorkflow,
				"          # tool outputs.\n          AUDIT_PUBLISH_PUBLIC_KEY: ${{ vars.AUDIT_PUBLISH_PUBLIC_KEY }}\n",
				"          # tool outputs.\n          AUDIT_PUBLISH_PUBLIC_KEY: ${{ vars.AUDIT_MODEL_PUBLIC_KEY }}\n"),
			wantIn: "AUDIT_PUBLISH_PUBLIC_KEY",
		},
		{
			name:     "the tool outputs' archive without one tool's output",
			workflow: mutate(t, acceptedWorkflow, "            scorecard/scorecard.json \\\n", ""),
			wantIn:   "scorecard/scorecard.json",
		},
		{
			name: "the tool outputs' archive without --ignore-failed-read",
			workflow: mutate(t, acceptedWorkflow,
				"          (cd \"${results}\" && tar --ignore-failed-read -cf \"${RUNNER_TEMP}/checks-publish.tar\" \\\n",
				"          (cd \"${results}\" && tar -cf \"${RUNNER_TEMP}/checks-publish.tar\" \\\n"),
			wantIn: "--ignore-failed-read",
		},
		{
			name: "the tool outputs' archive tarring with -C and no cd",
			workflow: mutate(t, acceptedWorkflow,
				"          (cd \"${results}\" && tar --ignore-failed-read -cf \"${RUNNER_TEMP}/checks-publish.tar\" \\\n",
				"          tar --ignore-failed-read -C \"${results}\" -cf \"${RUNNER_TEMP}/checks-publish.tar\" \\\n"),
			wantIn: "(cd \"${results}\"",
		},
		{
			name: "the tool outputs' archive holding another result file",
			workflow: mutate(t, acceptedWorkflow,
				"            gitleaks/history.json)\n",
				"            gitleaks/history.json \\\n            limits.txt)\n"),
			wantIn: "limits.txt",
		},
		{
			name:     "no upload of the tool outputs' ciphertext",
			workflow: withoutStep(auditToolsUploadStep),
			wantIn:   "Upload the tool outputs' ciphertext",
		},
		{
			name:     "no decrypt of the tool outputs",
			workflow: withoutStep(auditToolsDecryptStep),
			wantIn:   "Decrypt the tool outputs",
		},
		{
			name: "the tool outputs' decrypt without the tar type check",
			workflow: mutate(t, acceptedWorkflow,
				"          tar -tvf \"${RUNNER_TEMP}/tools.tar\" > \"${RUNNER_TEMP}/tools.types\"\n", ""),
			wantIn: "tar -tvf",
		},
		{
			name: "the tool outputs' decrypt without the member path check",
			workflow: mutate(t, acceptedWorkflow,
				"          tar -tf \"${RUNNER_TEMP}/tools.tar\" > \"${RUNNER_TEMP}/tools.names\"\n", ""),
			wantIn: "tar -tf",
		},
		{
			name: "the tool outputs' decrypt with the type leg piped through cut",
			workflow: mutate(t, acceptedWorkflow,
				"          types=0\n          grep -v '^-' \"${RUNNER_TEMP}/tools.types\" > /dev/null || types=$?\n",
				"          types=0\n          cut -c1 \"${RUNNER_TEMP}/tools.types\" | grep -v '^-$' > /dev/null || types=$?\n"),
			wantIn: "grep -v '^-'",
		},
		{
			name: "the tool outputs' decrypt without its refusal line",
			workflow: mutate(t, acceptedWorkflow,
				"            echo \"::error title=Audit publish::the tool outputs hold an entry outside the nine tool outputs or one that is no regular file: see runbook step 11\"\n", ""),
			wantIn: "runbook step 11",
		},
		{
			name:     "the publish download without the checks-publish artifact",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir \"${RUNNER_TEMP}/checks-publish\"\n", ""),
			wantIn:   "checks-publish",
		},
		{
			name:     "the publish download of checks-publish without its shape guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishToolsArtifactShapeGuard, ""),
			wantIn:   "artifact's ID",
		},
		{
			name:     "the image command without -tools",
			workflow: mutate(t, acceptedWorkflow, auditImageCommand, strings.Replace(auditImageCommand, " -tools \"${RUNNER_TEMP}/tools\"", "", 1)),
			wantIn:   "-tools",
		},
		{
			name:     "the publish command without -tools",
			workflow: mutate(t, acceptedWorkflow, auditPublishCommand, strings.Replace(auditPublishCommand, " -tools \"${RUNNER_TEMP}/tools\"", "", 1)),
			wantIn:   "-tools",
		},
		{
			name:     "the image check after the App's token",
			workflow: moveStep("      - name: Publish the report\n", auditImageCheckStep),
			wantIn:   "Check the image digest and its release",
		},
		{
			name:     "another retention",
			workflow: mutateEvery(t, acceptedWorkflow, "          retention-days: 1\n", "          retention-days: 7\n"),
			wantIn:   "retention-days",
		},
		{
			name: "an extra upload in the checks job",
			workflow: mutate(t, acceptedWorkflow, "          if-no-files-found: error\n\n  model:\n",
				"          if-no-files-found: error\n"+
					"      - name: Upload the transcripts\n"+
					"        timeout-minutes: 5\n"+
					"        uses: "+auditArtifactUpload+"\n"+
					"        with:\n"+
					"          name: transcripts\n"+
					"          path: /srv/audit/state/out\n"+
					"          retention-days: 1\n"+
					"\n  model:\n"),
			wantIn: "Upload the transcripts",
		},
		{
			name:     "a job output",
			workflow: mutate(t, acceptedWorkflow, "    timeout-minutes: 359\n", "    timeout-minutes: 359\n    outputs:\n      tag: ${{ steps.record.outputs.tag }}\n"),
			wantIn:   "outputs",
		},
		{
			name: "an Actions cache",
			workflow: withStep("      - name: Download the pinned tools and verify their checksums\n        timeout-minutes: 20\n",
				"      - name: Cache the tools\n"+
					"        timeout-minutes: 5\n"+
					"        uses: actions/cache@0057852bfaa89a56745cba8c7296529d2fc39830 # v4.3.0\n"+
					"        with:\n"+
					"          path: ${{ runner.temp }}/bin\n"+
					"          key: tools\n"),
			wantIn: "actions/cache",
		},
		{
			name:     "a script tracing its commands",
			workflow: mutate(t, acceptedWorkflow, "          set -euo pipefail\n          tag=\"$(gh api", "          set -euo pipefail\n          set -x\n          tag=\"$(gh api"),
			wantIn:   "set -x",
		},

		// The model job's tools live in a directory the runner's user cannot write
		// (finding M1 of issue #614's review, ADR 0040): the model session runs
		// between the steps that install the tools and the steps that run them, so
		// the tools are installed root-owned with mode 0555 into /srv/audit/tools
		// and run by that absolute path, never from the job's own bin directory in
		// $RUNNER_TEMP - which the steps appended to $GITHUB_PATH, first on the
		// PATH - and never by a word or a relative path the shell resolves.
		{
			name: "a write to $GITHUB_PATH in the model job",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          echo \"${RUNNER_TEMP}/bin\" >> \"${GITHUB_PATH}\"\n"),
			wantIn: "GITHUB_PATH",
		},
		{
			name:     "the model job's launcher run from the runner's own bin directory",
			workflow: mutate(t, acceptedWorkflow, auditRunCommand, strings.Replace(auditRunCommand, "/srv/audit/tools/auditrun", "\"${RUNNER_TEMP}/bin/auditrun\"", 1)),
			wantIn:   "auditrun",
		},
		{
			name:     "the model job's artifact check run from the runner's own bin directory",
			workflow: mutate(t, acceptedWorkflow, auditModelArtifactsCommand, strings.Replace(auditModelArtifactsCommand, "/srv/audit/tools/auditpublish", "\"${RUNNER_TEMP}/bin/auditpublish\"", 1)),
			wantIn:   "auditpublish",
		},
		// No word of the model job names a tool but by the path it was installed
		// to: a bare age, a path of the checkout's and a path under $RUNNER_TEMP
		// are each a program the model session could have planted, and the shell
		// resolves the first two where the checkout is (round 2 of issue #614's
		// review, ADR 0040).
		{
			name:     "the model job's launcher run from the checkout by a checkout-relative path",
			workflow: mutate(t, acceptedWorkflow, auditRunCommand, strings.Replace(auditRunCommand, "/srv/audit/tools/auditrun", "ci/auditrun", 1)),
			wantIn:   `runs auditrun as "ci/auditrun"`,
		},
		{
			name:     "the model job's launcher run from the checkout by ./ci",
			workflow: mutate(t, acceptedWorkflow, auditRunCommand, strings.Replace(auditRunCommand, "/srv/audit/tools/auditrun", "./ci/auditrun", 1)),
			wantIn:   `runs auditrun as "./ci/auditrun"`,
		},
		{
			name:     "the model job's artifact check run from the checkout by a checkout-relative path",
			workflow: mutate(t, acceptedWorkflow, auditModelArtifactsCommand, strings.Replace(auditModelArtifactsCommand, "/srv/audit/tools/auditpublish", "ci/auditpublish", 1)),
			wantIn:   `runs auditpublish as "ci/auditpublish"`,
		},
		{
			name:     "the model job's encrypt step runs age from a relative bin",
			workflow: mutate(t, acceptedWorkflow, auditEncryptResultCommand, strings.Replace(auditEncryptResultCommand, "/srv/audit/tools/age", "bin/age", 1)),
			wantIn:   `runs age as "bin/age"`,
		},
		{
			name:     "the model job's encrypt step runs age from ./bin",
			workflow: mutate(t, acceptedWorkflow, auditEncryptResultCommand, strings.Replace(auditEncryptResultCommand, "/srv/audit/tools/age", "./bin/age", 1)),
			wantIn:   `runs age as "./bin/age"`,
		},
		{
			name: "the model job's launcher installed by a plain install into the runner's own bin directory",
			workflow: mutate(t, acceptedWorkflow, auditWrapperInstall,
				auditWrapperInstall+"          install -m 0755 \"${RUNNER_TEMP}/auditrun\" \"${RUNNER_TEMP}/bin/auditrun\"\n"),
			wantIn: "auditrun",
		},
		{
			name: "the model job's artifact check installed without the root-owned mode",
			workflow: mutate(t, acceptedWorkflow, auditWrapperInstall,
				auditWrapperInstall+"          /usr/bin/sudo /usr/bin/install -o root -g root -m 0755 \"${RUNNER_TEMP}/auditpublish\" /srv/audit/tools/auditpublish\n"),
			wantIn: "/srv/audit/tools/auditpublish",
		},
		// The scan reads a word, not a line: a tool named after a ;, a |, a &&, a
		// subshell's ( or between backticks is a command of the job like any other,
		// and so is the value of an assignment the steps after it would run (round 2
		// of issue #614's review, ADR 0040).
		{
			name:     "the model job runs age after a semicolon",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          true;age --version\n"),
			wantIn:   `runs age as "age"`,
		},
		{
			name:     "the model job runs age as the right side of a pipe",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          echo x |age --version\n"),
			wantIn:   `runs age as "age"`,
		},
		{
			name:     "the model job runs age after &&",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          true &&age --version\n"),
			wantIn:   `runs age as "age"`,
		},
		{
			name:     "the model job runs age in a command substitution",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          out=\"$(age --version)\"\n"),
			wantIn:   `runs age as "age"`,
		},
		{
			name:     "the model job runs age between backticks",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          out=`age --version`\n"),
			wantIn:   `runs age as "age"`,
		},
		{
			name:     "the model job runs age in a subshell",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          (age --version)\n"),
			wantIn:   `runs age as "age"`,
		},
		{
			name:     "the model job assigns the runner's own age to a variable",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          a=\"${RUNNER_TEMP}/bin/age\"\n"),
			wantIn:   `runs age as "${RUNNER_TEMP}/bin/age"`,
		},
		{
			name:     "the model job assigns the runner's own launcher to a variable",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          a=\"${RUNNER_TEMP}/bin/auditrun\"\n"),
			wantIn:   `runs auditrun as "${RUNNER_TEMP}/bin/auditrun"`,
		},
		{
			name:     "the model job assigns the runner's own artifact check to a variable",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          a=\"${RUNNER_TEMP}/bin/auditpublish\"\n"),
			wantIn:   `runs auditpublish as "${RUNNER_TEMP}/bin/auditpublish"`,
		},
		// Nothing but the three installs and the directory's own creation writes
		// into /srv/audit/tools: a copy, a redirection or a mode change there is a
		// tool the model session's own files could stand in for (round 2 of issue
		// #614's review, ADR 0040).
		{
			name:     "the model job copies a file into its tools' directory",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          /usr/bin/cp \"${RUNNER_TEMP}/x\" /srv/audit/tools/age\n"),
			wantIn:   "writes into /srv/audit/tools",
		},
		{
			name:     "the model job redirects into its tools' directory",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          echo x > /srv/audit/tools/auditrun\n"),
			wantIn:   "writes into /srv/audit/tools",
		},
		{
			name:     "the model job changes a tool's mode in its tools' directory",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          /usr/bin/sudo /usr/bin/chmod 0755 /srv/audit/tools/auditrun\n"),
			wantIn:   "writes into /srv/audit/tools",
		},
		// The sources are pinned too: age comes from the checksummed tarball's
		// binary and the two programs main builds from the go build -o outputs, so
		// no install of a tool reads a file another step, or the session, chose
		// (round 2 of issue #614's review, ADR 0040).
		{
			name:     "the model job's age installed from the runner's own temporary directory",
			workflow: mutate(t, acceptedWorkflow, auditAgeInstall, "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/age/age\" /srv/audit/tools/age\n"),
			wantIn:   `installs age from "${RUNNER_TEMP}/age/age"`,
		},
		{
			name:     "the model job's launcher installed from the runner's own bin directory",
			workflow: mutate(t, acceptedWorkflow, auditRunnerInstall, "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/bin/auditrun\" /srv/audit/tools/auditrun\n"),
			wantIn:   `installs auditrun from "${RUNNER_TEMP}/bin/auditrun"`,
		},
		{
			name:     "the model job's artifact check installed from the checkout",
			workflow: mutate(t, acceptedWorkflow, auditPublisherInstall, "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 ci/auditpublish /srv/audit/tools/auditpublish\n"),
			wantIn:   `installs auditpublish from "ci/auditpublish"`,
		},
		// The installed wrapper and shell gate in /srv/audit/bin are root-owned,
		// mode 0555 and built in the one pinned wrapper build step: every line of
		// the model job that names /srv/audit/bin is held to that allow list, as
		// /srv/audit/tools is, so no later edit replaces either program outside
		// the pinned build step (issue #1067's review).
		{
			name: "the model job's artifact step installing the audit gate again",
			workflow: mutate(t, acceptedWorkflow,
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n",
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n"+
					"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-gate-bad\" /srv/audit/bin/audit-gate\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's artifact step installing the wrapper again",
			workflow: mutate(t, acceptedWorkflow,
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n",
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n"+
					"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-exec-bad\" /srv/audit/bin/audit-exec\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's checkout step installing the audit gate again",
			workflow: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n",
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n"+
					"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-gate-bad\" /srv/audit/bin/audit-gate\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's checkout step installing the wrapper again",
			workflow: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n",
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n"+
					"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-exec-bad\" /srv/audit/bin/audit-exec\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's hardening step installing the audit gate again",
			workflow: mutate(t, acceptedWorkflow,
				auditSudoRuleRemoval,
				auditSudoRuleRemoval+"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-gate-bad\" /srv/audit/bin/audit-gate\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's hardening step installing the wrapper again",
			workflow: mutate(t, acceptedWorkflow,
				auditSudoRuleRemoval,
				auditSudoRuleRemoval+"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-exec-bad\" /srv/audit/bin/audit-exec\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's install step copying over the audit gate",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          /usr/bin/cp \"${RUNNER_TEMP}/audit-gate-bad\" /srv/audit/bin/audit-gate\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's install step moving over the audit gate",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          /usr/bin/mv \"${RUNNER_TEMP}/audit-gate-bad\" /srv/audit/bin/audit-gate\n"),
			wantIn: "/srv/audit/bin",
		},
		// The allow list is scoped to the pinned wrapper build step: the exact
		// allowed gate install line is refused in any other step, so no step can
		// copy a gate into place and then install it with the allowed spelling
		// (issue #1067's review).
		{
			name: "the model job's artifact step installing the pinned audit gate line",
			workflow: mutate(t, acceptedWorkflow,
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n",
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n"+
					auditGateInstallLine),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's checkout step installing the pinned audit gate line",
			workflow: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n",
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n"+
					auditGateInstallLine),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's checkout step copying a gate then installing the pinned line",
			workflow: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n",
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n"+
					"          cp /evil \"${RUNNER_TEMP}/audit-gate\"\n"+
					auditGateInstallLine),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's checkout step changing the audit bin directory's mode",
			workflow: mutate(t, acceptedWorkflow,
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n",
				"          /usr/bin/gnucp -a \"${GITHUB_WORKSPACE}/.\" /srv/audit/checkout/\n"+
					"          /usr/bin/sudo /usr/bin/gnuchmod 0555 /srv/audit/bin\n"),
			wantIn: "/srv/audit/bin",
		},
		{
			name: "the model job's artifact step stating the audit bin directory",
			workflow: mutate(t, acceptedWorkflow,
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n",
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n"+
					auditToolsDirOwners),
			wantIn: "/srv/audit/bin",
		},
		// The model job refuses every line naming $GITHUB_ENV, as it refuses
		// $GITHUB_PATH: a line appended to it sets the environment of every later
		// step of the job, the wrapper build step's included (issue #1067's review).
		// The shipped workflow's model job has no legitimate use: its only mention
		// is a comment, which the line rules skip.
		{
			name: "the model job writes PATH to GITHUB_ENV",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          echo \"PATH=/tmp/x:$PATH\" >> \"$GITHUB_ENV\"\n"),
			wantAll: []string{"GITHUB_ENV", "model job"},
		},
		{
			name: "the model job writes GOENV to GITHUB_ENV",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          echo \"GOENV=${RUNNER_TEMP}/goenv\" >> \"$GITHUB_ENV\"\n"),
			wantAll: []string{"GITHUB_ENV", "model job"},
		},
		// The other channels that set a later step's environment without naming
		// GITHUB_ENV or GITHUB_PATH: the runner's file-command directory, the
		// legacy insecure-commands switch (in a script line and as a step env:
		// key), the old set-env and add-path workflow commands, and bash's
		// indirect expansion of a variable's name (issue #1067's review).
		{
			name: "the model job names the runner file commands directory",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          f=\"$(ls \"${RUNNER_TEMP}\"/_runner_file_commands/set_env_* | head -n 1)\"\n"),
			wantAll: []string{"_runner_file_commands", "model job"},
		},
		{
			name: "the model job sets ACTIONS_ALLOW_UNSECURE_COMMANDS",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          export ACTIONS_ALLOW_UNSECURE_COMMANDS=true\n"),
			wantAll: []string{"ACTIONS_ALLOW_UNSECURE_COMMANDS", "model job"},
		},
		{
			name: "the model job's fetch step sets ACTIONS_ALLOW_UNSECURE_COMMANDS in its env",
			workflow: mutate(t, acceptedWorkflow,
				"          AUDIT_SHA: ${{ github.sha }}\n",
				"          AUDIT_SHA: ${{ github.sha }}\n          ACTIONS_ALLOW_UNSECURE_COMMANDS: \"true\"\n"),
			wantAll: []string{"ACTIONS_ALLOW_UNSECURE_COMMANDS", "model job"},
		},
		{
			name: "the model job emits a set-env workflow command",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          echo \"::set-env name=FOO::bar\"\n"),
			wantAll: []string{"::set-env", "model job"},
		},
		{
			name: "the model job emits an add-path workflow command",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          echo \"::add-path::/opt/x\"\n"),
			wantAll: []string{"::add-path", "model job"},
		},
		{
			name: "the model job expands a name indirectly with ${!",
			workflow: mutate(t, acceptedWorkflow, auditModelSocat,
				auditModelSocat+"          n=PATH; echo \"x=${!n}\"\n"),
			wantAll: []string{"${!", "model job"},
		},
		// After the model session the job's steps carry the root-only PATH: the
		// image's own PATH puts directories the runner's user can write ahead of
		// /usr/bin, so a write during the session could plant a git for
		// actions/checkout's post step to run with the run's token, or a bash (round
		// 2 of issue #614's review, ADR 0040).
		{
			name: "the encrypt step after the model step without the root-only PATH",
			workflow: mutate(t, acceptedWorkflow,
				"          PATH: "+auditModelPath+"\n          AUDIT_PUBLISH_PUBLIC_KEY:",
				"          AUDIT_PUBLISH_PUBLIC_KEY:"),
			wantIn: auditModelPath,
		},
		{
			name: "the encrypt step after the model step with the image's own PATH",
			workflow: mutate(t, acceptedWorkflow,
				"          PATH: "+auditModelPath+"\n          AUDIT_PUBLISH_PUBLIC_KEY:",
				"          PATH: /usr/local/sbin:/usr/local/bin:"+auditModelPath+"\n          AUDIT_PUBLISH_PUBLIC_KEY:"),
			wantIn: auditModelPath,
		},
		{
			name: "the upload step after the model step without the root-only PATH",
			workflow: mutate(t, acceptedWorkflow,
				auditModelPathEnv+"        uses: actions/upload-artifact@",
				"        uses: actions/upload-artifact@"),
			wantIn: auditModelPath,
		},
		{
			name: "the model job's fetch step without the root-only PATH",
			workflow: mutate(t, acceptedWorkflow,
				"          PATH: "+auditModelPath+"\n          AUDIT_SHA:",
				"          AUDIT_SHA:"),
			wantIn: auditModelPath,
		},

		// The model job runs no check, no container and no release code: what it
		// downloads is its checksum-pinned tools, and the model-free hardening
		// step runs while sudo still works, before the sandbox preflight inside
		// the model step.
		{
			name:     "the hardening step after the model step",
			workflow: moveStep(auditModelResultHead, auditHardeningStep),
			wantIn:   "sudo rule",
		},
		{
			name:     "no hardening step",
			workflow: withoutStep(auditHardeningStep),
			wantIn:   "sudo rule",
		},
		// The stale socket file: stopping docker.socket leaves it on the runner
		// image, so the hardening step removes it while sudo still works, after
		// stopping and disabling Docker and before the runner user's sudo rule is
		// removed, and the step's own existence check after both still fails a
		// run whose socket is there (issue #574, ADR 0040). A step that leaves the
		// file behind, removes it once sudo is gone, or removes it without
		// recording its exit hardens nothing, so each case pins the removal rule's
		// own message, never the bare docker.sock that several of the step's
		// messages hold; the two that leave the step without the whole removal
		// line draw that one message and so share its fragment.
		{
			name:     "no removal of the stale Docker socket file",
			workflow: mutate(t, acceptedWorkflow, auditDockerSocketRemoval, ""),
			wantIn:   "runs no /usr/bin/sudo /usr/bin/gnurm -f /var/run/docker.sock || rc=$?, on a line of its own, after Docker is stopped and disabled and before the runner user's sudo rule is removed",
		},
		{
			name:     "the stale Docker socket file removed after the runner user's sudo rule",
			workflow: mutate(t, acceptedWorkflow, auditDockerSocketRemoval+auditToolsDirOwners+auditToolsDirWant+auditToolsDirCheck+auditSudoRuleRemoval, auditSudoRuleRemoval+auditDockerSocketRemoval+auditToolsDirOwners+auditToolsDirWant+auditToolsDirCheck),
			wantIn:   "after /usr/bin/sudo /usr/bin/gnurm -f /etc/sudoers.d/runner || rc=$?, on a line of its own, want it before",
		},
		{
			name:     "the stale Docker socket file removed without recording its exit",
			workflow: mutate(t, acceptedWorkflow, auditDockerSocketRemoval, "          /usr/bin/sudo /usr/bin/gnurm -f /var/run/docker.sock\n"),
			wantIn:   "runs no /usr/bin/sudo /usr/bin/gnurm -f /var/run/docker.sock || rc=$?, on a line of its own, after Docker is stopped and disabled and before the runner user's sudo rule is removed",
		},
		// The step's own refusals of a socket still there and of a daemon still
		// running: the removal of the file shows nothing about the daemon, so a
		// step that keeps no existence check, or one that asks before it removes
		// the file (and so before the sudoers rule goes), hardens nothing. Each
		// case pins its rule's own message: the refusal made absent ("runs no
		// if ...") or the refusal overtaken ("after if ...").
		{
			name:     "no Docker socket existence check",
			workflow: mutate(t, acceptedWorkflow, auditDockerSocketCheck, ""),
			wantIn:   "runs no if [ -e /var/run/docker.sock ]; then",
		},
		{
			name: "the Docker socket existence check before the stale socket file is removed",
			workflow: mutate(t, withoutStep(auditDockerSocketCheck), auditDockerSocketRemoval,
				auditDockerSocketCheck+auditDockerSocketRemoval),
			wantIn: "after if [ -e /var/run/docker.sock ]; then",
		},
		{
			name:     "no Docker daemon check",
			workflow: mutate(t, acceptedWorkflow, auditDockerActiveCheck, ""),
			wantIn:   "runs no if /usr/bin/systemctl is-active --quiet docker.service docker.socket",
		},
		{
			name:     "the Docker daemon check before Docker is stopped",
			workflow: mutate(t, withoutStep(auditDockerActiveCheck), auditDockerStop, auditDockerActiveCheck+auditDockerStop),
			wantIn:   "after if /usr/bin/systemctl is-active --quiet docker.service docker.socket; then",
		},
		// A refusal whose condition is weakened refuses nothing: a condition
		// that can never be true leaves the step's whole line in place while
		// the daemon or the socket it must refuse passes. failureBranch holds a
		// refusal's condition whole, through its ; then, so the appended
		// neutraliser is no required line and the case is refused as the line's
		// absence (issue #574, round 3 of the AI review of PR #586).
		{
			name: "the Docker daemon check's condition neutralised",
			workflow: mutate(t, acceptedWorkflow, auditDockerActiveCheck,
				"          if /usr/bin/systemctl is-active --quiet docker.service docker.socket && false; then\n"+
					"            echo \"::error title=Audit model::Docker is still running: see runbook step 10\"\n"+
					"            exit 1\n"+
					"          fi\n"),
			wantIn: "runs no if /usr/bin/systemctl is-active --quiet docker.service docker.socket; then",
		},
		{
			name: "the Docker socket check's condition neutralised",
			workflow: mutate(t, acceptedWorkflow, auditDockerSocketCheck,
				"          if [ -e /var/run/docker.sock ] && false; then\n"+
					"            echo \"::error title=Audit model::the Docker socket is still there: see runbook step 10\"\n"+
					"            exit 1\n"+
					"          fi\n"),
			wantIn: "runs no if [ -e /var/run/docker.sock ]; then",
		},
		// The step that reads the Claude Code pin file into the outputs the
		// install step's env: names is required: without it the installer takes a
		// version and an integrity from nowhere, or from a pin of its own that
		// ci/claudecodepin never reads (test/lint's install check, issue #277).
		{
			name:     "no Claude Code pin step",
			workflow: withoutStep(auditClaudeCodePinStep),
			wantIn:   "Read the Claude Code pin",
		},
		// Issue #813, item 16: the closed list keeps one place per name, so a job
		// that holds two steps of one name is refused rather than one of them read
		// and the other passed over. The second step is the pin step itself, its
		// script whole, so nothing but the doubled name is the case.
		{
			name:     "a step name twice in the model job",
			workflow: withStep("      - name: Read the Claude Code pin\n", auditClaudeCodePinStep),
			wantIn:   `holds the step "Read the Claude Code pin" twice`,
		},
		{
			name:     "a container in the model job",
			workflow: withStep(auditWrapperBuild, "      - name: Inspect the image\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n          docker pull ghcr.io/timothymamo/shift2eu:latest\n"),
			wantIn:   "docker",
		},
		{
			name:     "gitleaks in the model job",
			workflow: withStep(auditWrapperBuild, "      - name: Scan the history\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n          gitleaks git --redact .\n"),
			wantIn:   "gitleaks",
		},
		{
			name:     "govulncheck in the model job",
			workflow: withStep(auditWrapperBuild, "      - name: Check the modules\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n          govulncheck ./...\n"),
			wantIn:   "govulncheck",
		},
		{
			name:     "osv-scanner in the model job",
			workflow: withStep(auditWrapperBuild, "      - name: Check the modules\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n          osv-scanner scan source .\n"),
			wantIn:   "osv-scanner",
		},
		{
			name:     "zizmor in the model job",
			workflow: withStep(auditWrapperBuild, "      - name: Lint the workflows\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n          zizmor .github/workflows\n"),
			wantIn:   "zizmor",
		},

		// Modules are fetched once, and every later Go command runs offline
		// against what it fetched: a later command that downloads its own module
		// is one no checksum in the workflow pins. The anchor is row 5's actionlint
		// run, and the command that takes its place is the repository's own pin
		// check, a Go command of the module: no tool's module to name, which is what
		// keeps the cases about the two variables and not about a module the tree
		// no longer holds (issue #918, item 1).
		{
			name:     "a later Go command without GOFLAGS",
			workflow: mutate(t, acceptedWorkflow, auditActionlint, "GOPROXY=off go run ./ci/claudecodepin\n"),
			wantIn:   "GOFLAGS",
		},
		{
			name:     "a later Go command without GOPROXY",
			workflow: mutate(t, acceptedWorkflow, auditActionlint, "GOFLAGS=-mod=readonly go run ./ci/claudecodepin\n"),
			wantIn:   "GOPROXY",
		},

		// The audit shell gate is installed root-owned and runs unsandboxed as
		// Claude Code's PreToolUse hook, so its build sets CGO_ENABLED=0 on the
		// command itself, beside GOFLAGS and GOPROXY (issue #1063, ADR 0040).
		{
			name:     "the audit-gate build without CGO_ENABLED=0",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuildWithoutCGO),
			wantIn:   "CGO_ENABLED",
		},
		{
			name:     "the audit-gate build with a second CGO_ENABLED=1 after CGO_ENABLED=0",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuildSecondCGO),
			wantIn:   "CGO_ENABLED",
		},
		{
			name:     "the audit-gate build with CGO_ENABLED=1",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuildWithCGO),
			wantIn:   "CGO_ENABLED",
		},
		{
			name:     "the audit-gate build with CGO_ENABLED=01",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuildCGOEnabled01),
			wantIn:   "CGO_ENABLED",
		},
		// The accepted shape is exactly CGO_ENABLED=0 GOFLAGS=-mod=readonly
		// GOPROXY=off go build ... (issue #1063); the existing offline check
		// pins GOFLAGS and GOPROXY, so the message expectation here stays
		// CGO_ENABLED.
		{
			name:     "the audit-gate build with an unexpected extra assignment between CGO_ENABLED=0 and go build",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuildExtraAssign),
			wantIn:   "CGO_ENABLED",
		},
		// Neither the accepted line's regex nor the offline rule refuses a
		// second build of the gate in the same step, spelled differently and
		// setting GOFLAGS and GOPROXY as the accepted lines do: the step holds
		// exactly one build of the gate, so no second build can rebuild the
		// binary the root-owned hook runs with cgo on (issue #1063).
		{
			name:     "a second audit-gate build with a trailing slash on the package",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuild+auditGateBuildSecondTrailingSlash),
			wantIn:   "audit-gate",
		},
		{
			name:     "a second audit-gate build naming the package by its module path",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuild+auditGateBuildSecondModulePath),
			wantIn:   "audit-gate",
		},
		// A build wrapped over a \ continuation is one logical line, so its
		// go build and its -o value and package are read together, while the
		// accepted line must still appear as one raw line (issue #1063, review
		// round 3).
		{
			name:     "a second audit-gate build wrapped over a continuation",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuild+auditGateBuildSecondWrapped),
			wantIn:   "audit-gate",
		},
		{
			name:     "the accepted audit-gate build wrapped over a continuation",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuildWrapped),
			wantIn:   "audit-gate",
		},
		// A line whose trimmed text starts with # still runs a command
		// substitution inside a multi-line double-quoted string, so comment
		// lines are counted too (issue #1063, review round 3).
		{
			name:     "a second audit-gate build on a # line inside a double-quoted string",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuild+auditGateBuildCommented),
			wantIn:   "audit-gate",
		},

		// Issue #1067: after the gate's build line the workflow checks the
		// built binary itself with go version -m, requiring the recorded build
		// setting CGO_ENABLED=0 and the path
		// github.com/timothymamo/shift2eu/ci/auditgate. The exact lines the
		// coder adds are auditGateVersionCheck, auditGateCGOCheck and
		// auditGatePathCheck above, in that order right after auditGateBuild.
		{
			name:     "the audit-gate binary check missing after the gate's build",
			workflow: mutate(t, acceptedWorkflow, auditGateBinaryCheck, ""),
			wantAll:  []string{"go version -m", "audit-gate"},
		},
		{
			name:     "the audit-gate binary check before the gate's build",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild+auditGateBinaryCheck, auditGateBinaryCheck+auditGateBuild),
			wantAll:  []string{"go version -m", "before"},
		},
		{
			name:     "the audit-gate binary check testing CGO_ENABLED=1 instead of CGO_ENABLED=0",
			workflow: mutate(t, acceptedWorkflow, auditGateCGOCheck, auditGateCGOCheckOne),
			wantIn:   "CGO_ENABLED=0",
		},
		{
			name:     "the audit-gate binary check without its CGO_ENABLED=0 test",
			workflow: mutate(t, acceptedWorkflow, auditGateCGOCheck, ""),
			wantIn:   "CGO_ENABLED=0",
		},
		{
			name:     "the audit-gate binary check testing another package's path instead of ci/auditgate",
			workflow: mutate(t, acceptedWorkflow, auditGatePathCheck, auditGatePathCheckOther),
			wantIn:   "ci/auditgate",
		},
		{
			name:     "the audit-gate binary check without its ci/auditgate path test",
			workflow: mutate(t, acceptedWorkflow, auditGatePathCheck, ""),
			wantIn:   "ci/auditgate",
		},
		{
			name:     "the audit-gate binary check calling grep by its bare name",
			workflow: mutate(t, acceptedWorkflow, auditGateCGOCheck, auditGateCGOBareCheck),
			wantIn:   "/usr/bin/grep",
		},
		{
			name:     "the audit-gate build with its binary check of CGO_ENABLED=0 and ci/auditgate",
			workflow: acceptedWorkflow,
		},

		// Issue #1067 part 3: a run: scalar keeps its lines as written: a
		// literal block (|) is accepted, while a literal block stripping its
		// final newline (|-), a folded scalar or a quoted scalar that does not
		// close on its line is refused.
		{
			name: "the AppArmor step's run scalar stripping its final newline",
			workflow: mutate(t, acceptedWorkflow, auditAppArmorStep,
				strings.Replace(auditAppArmorStep, "        run: |\n", "        run: |-\n", 1)),
			wantIn: `run is "|-", want a literal block (|)`,
		},
		{
			name: "the AppArmor step's run scalar folded and chomped",
			workflow: mutate(t, acceptedWorkflow, auditAppArmorStep,
				strings.Replace(auditAppArmorStep, "        run: |\n", "        run: >-\n", 1)),
			wantIn: "folded",
		},
		{
			name: "the AppArmor step's run scalar a quoted scalar that does not close on its line",
			workflow: mutate(t, acceptedWorkflow, auditAppArmorStep,
				strings.Replace(auditAppArmorStep, "        run: |\n", "        run: \"set -euo pipefail\n", 1)),
			wantIn: "does not close",
		},

		// Issue #944: the source scan's govulncheck loads the module with go/packages, and x/tools probes the go
		// version with a GO111MODULE=off go list that switches no toolchain, so it reports the runner image's own
		// preinstalled Go and not the go1.27.5 that go.mod's go line fetches, whose standard library that Go then
		// cannot load. The checks job reads go.mod's Go, puts the toolchain it fetched first on PATH, switches no
		// toolchain after it, and holds both govulncheck and the probe to that one Go. Each part is missing or in
		// the wrong place here, and each case names the part it takes away.
		{
			name:     "no GOROOT of go.mod's Go read in the install step",
			workflow: mutate(t, acceptedWorkflow, auditGoroot, ""),
			wantIn:   "GOROOT",
		},
		{
			name:     "no guard on the go the toolchain pin puts on PATH",
			workflow: mutate(t, acceptedWorkflow, auditToolchainGuard, ""),
			wantIn:   "GOVERSION",
		},
		{
			name:     "no append of the pinned go's bin to GITHUB_PATH",
			workflow: mutate(t, acceptedWorkflow, auditGorootPath, ""),
			wantIn:   "GITHUB_PATH",
		},
		{
			name:     "GOTOOLCHAIN=local not written to GITHUB_ENV",
			workflow: mutate(t, acceptedWorkflow, auditToolchainEnv, ""),
			wantIn:   "GITHUB_ENV",
		},
		{
			// A go install pkg@version looks the module's deprecation up through the proxy, which the pin's
			// GOTOOLCHAIN=local and the module download's GOPROXY=off stop: the append comes after the install.
			name:     "the pinned go's bin appended to GITHUB_PATH before the govulncheck install",
			workflow: mutate(t, withoutStep(auditGorootPath), auditGoInstallGovulncheck, auditGorootPath+auditGoInstallGovulncheck),
			wantIn:   "govulncheck",
		},
		{
			name:     "GOTOOLCHAIN=local written to GITHUB_ENV before the govulncheck install",
			workflow: mutate(t, withoutStep(auditToolchainEnv), auditGoInstallGovulncheck, auditToolchainEnv+auditGoInstallGovulncheck),
			wantIn:   "govulncheck",
		},
		{
			name:     "no self-test of the source scan",
			workflow: mutate(t, acceptedWorkflow, auditSelfTest, ""),
			wantIn:   "selftest",
		},
		{
			// The self-test runs the scan's exact command, which reads the module: -scan package scans the
			// packages alone and -scan module the requirements alone, and neither reaches a symbol.
			name: "the self-test scanning packages",
			workflow: mutate(t, acceptedWorkflow, auditSelfTest,
				strings.Replace(auditSelfTest, "-format json", "-scan package -format json", 1)),
			wantIn: "-scan",
		},
		{
			name: "the self-test scanning modules",
			workflow: mutate(t, acceptedWorkflow, auditSelfTest,
				strings.Replace(auditSelfTest, "-format json", "-scan module -format json", 1)),
			wantIn: "-scan",
		},
		{
			// The findings are thrown away: the self-test asks whether govulncheck loads the module at all, and a
			// report on stdout is one the log would hold and row 3's results journal none of.
			name: "the self-test's stdout on the terminal",
			workflow: mutate(t, acceptedWorkflow, auditSelfTest,
				strings.Replace(auditSelfTest, " > /dev/null", "", 1)),
			wantIn: "/dev/null",
		},
		{
			name: "the self-test's stdout to a file",
			workflow: mutate(t, acceptedWorkflow, auditSelfTest,
				strings.Replace(auditSelfTest, " > /dev/null", " > \"${RUNNER_TEMP}/results/govulncheck/selftest.json\"", 1)),
			wantIn: "/dev/null",
		},
		{
			// The stderr is the tool's own account of a load that failed, so it goes where the report's other
			// tool output goes: the run's results directory, never the log.
			name: "the self-test's stderr outside the results directory",
			workflow: mutate(t, acceptedWorkflow, auditSelfTest,
				strings.Replace(auditSelfTest, "${RUNNER_TEMP}/results/govulncheck/selftest.stderr", "${RUNNER_TEMP}/selftest.stderr", 1)),
			wantIn: "selftest.stderr",
		},
		{
			name:     "no failure branch on the self-test",
			workflow: mutate(t, acceptedWorkflow, auditSelfTestBranch, ""),
			wantIn:   "runbook step 11",
		},
		{
			name:     "the self-test's failure branch naming no runbook step",
			workflow: mutate(t, acceptedWorkflow, auditSelfTestError, strings.Replace(auditSelfTestError, ": see runbook step 11", "", 1)),
			wantIn:   "runbook step 11",
		},
		{
			name:     "the toolchain guard's failure branch naming no runbook step",
			workflow: mutate(t, acceptedWorkflow, auditToolchainGuard, strings.Replace(auditToolchainGuard, ": see runbook step 11", "", 1)),
			wantIn:   "runbook step 11",
		},
		{
			// The probe go/packages makes, run directly: without it nothing holds the go the scan runs to
			// go.mod's Go outside the install step's own GOTOOLCHAIN.
			name:     "no GO111MODULE=off probe of the release tags",
			workflow: mutate(t, acceptedWorkflow, auditReleaseTagsProbe, ""),
			wantIn:   "ReleaseTags",
		},
		{
			name:     "no guard on the release tags' last tag",
			workflow: mutate(t, acceptedWorkflow, auditReleaseTagsGuard, ""),
			wantIn:   "go${gomod_minor}]",
		},
		{
			name:     "the release tags' guard naming no runbook step",
			workflow: mutate(t, acceptedWorkflow, auditReleaseTagsError, strings.Replace(auditReleaseTagsError, ": see runbook step 11", "", 1)),
			wantIn:   "runbook step 11",
		},
		{
			// One Go in the checks job: GOTOOLCHAIN=local, or go.mod's Go when the install fetches it. auto
			// switches to whatever go.mod names but lets the probe read another Go, and a version written out
			// here is one Renovate cannot move with go.mod's line.
			name:     "GOTOOLCHAIN=auto in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditSelfTestMkdir, auditSelfTestMkdir+"          GOTOOLCHAIN=auto go env GOVERSION\n"),
			wantAll:  []string{"GOTOOLCHAIN", "auto"},
		},
		{
			name:     "a literal Go version in GOTOOLCHAIN",
			workflow: mutate(t, acceptedWorkflow, auditSelfTestMkdir, auditSelfTestMkdir+"          GOTOOLCHAIN=go1.27.5 go env GOVERSION\n"),
			wantAll:  []string{"GOTOOLCHAIN", "go1.27.5"},
		},
		{
			// The one Go of the checks job holds a step's env: as it holds a shell assignment: an env: entry
			// sets GOTOOLCHAIN for every go command of the step, so auto there is the same second Go the
			// assignment form is refused for (issue #944). The refusal names the step's env:, never the job's:
			// a maintainer reading it looks at the step the entry stands in.
			name:     "GOTOOLCHAIN: auto in a checks step's env:",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+auditToolchainEnvEntry("auto")),
			wantAll:  []string{"GOTOOLCHAIN", "auto", "step"},
		},
		{
			name:     "a literal Go version in a checks step's env: GOTOOLCHAIN",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+auditToolchainEnvEntry("go1.27.5")),
			wantAll:  []string{"GOTOOLCHAIN", "go1.27.5", "step"},
		},
		{
			// A flow mapping sets the same variable for the step, in the one line an env: entry's block form
			// spells over two: it is no shape that sets a toolchain the check accepts, so it is refused (issue
			// #944).
			name:     "GOTOOLCHAIN: auto in a checks step's env: flow mapping",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env: { GOTOOLCHAIN: auto }\n"),
			wantAll:  []string{"GOTOOLCHAIN", "auto"},
		},
		{
			name:     "GOTOOLCHAIN: auto beside another variable in a checks step's env: flow mapping",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env: {GOFLAGS: x, GOTOOLCHAIN: auto}\n"),
			wantAll:  []string{"GOTOOLCHAIN", "auto"},
		},
		{
			// local is the value the install step writes to GITHUB_ENV and every later step runs under: a
			// step's own env: entry that names it switches no toolchain, so the check holds it to no
			// refusal.
			name:     "GOTOOLCHAIN: local in a checks step's env:",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+auditToolchainEnvEntry("local")),
		},
		{
			// A job-level env: sets GOTOOLCHAIN for every step of the checks job, so
			// auto there is the same second Go the step's env: and the shell assignment
			// are refused for (issue #944). The refusal names the checks job's env:,
			// never a step's: a maintainer reading it looks at the job the entry stands
			// in.
			name:     "GOTOOLCHAIN: auto in the checks job's env:",
			workflow: mutate(t, acceptedWorkflow, auditChecksJobHead, auditChecksJobHead+"    env:\n      GOTOOLCHAIN: auto\n"),
			wantAll:  []string{"GOTOOLCHAIN", "auto", "the checks job's env:"},
			wantNot:  []string{"a checks step's env:"},
		},
		{
			name: "a literal Go version as the toolchain the GOROOT is read with",
			workflow: mutate(t, acceptedWorkflow, auditGoroot,
				strings.Replace(auditGoroot, "\"go${gomod_go}\"", "\"go1.27.5\"", 1)),
			wantIn: "go1.27.5",
		},

		// The image digest is trusted only after gh attestation verify accepted
		// the release workflow's provenance for exactly that digest and tag.
		{
			name:     "no attestation check",
			workflow: withoutStep(auditAttestationStep),
			wantIn:   "attestation",
		},
		{
			name:     "an attestation check without --signer-workflow",
			workflow: mutate(t, acceptedWorkflow, "            --signer-workflow \"${GITHUB_REPOSITORY}/.github/workflows/release.yml\" \\\n", ""),
			wantIn:   "signer-workflow",
		},
		{
			name:     "an attestation check without --source-ref",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+"            --deny-self-hosted-runners\n", "            --deny-self-hosted-runners\n"),
			wantIn:   "source-ref",
		},
		{
			name: "the attestation check after the publish step",
			workflow: mutate(t, withoutStep(auditAttestationStep), auditPublishCommand,
				auditPublishCommand+auditAttestationStep),
			wantIn: "attestation",
		},

		// No private key is written where the sandboxed tools can read it:
		// Bash's cat reads any world-readable path, and neither /tmp nor /run is
		// denied to it.
		{
			name: "the model key under /tmp",
			workflow: mutate(t, acceptedWorkflow, "          printf '%s\\n' \"${AUDIT_MODEL_PRIVATE_KEY}\" | /srv/audit/tools/age --decrypt",
				"          printf '%s\\n' \"${AUDIT_MODEL_PRIVATE_KEY}\" > /tmp/age.key\n          printf '%s\\n' \"${AUDIT_MODEL_PRIVATE_KEY}\" | /srv/audit/tools/age --decrypt"),
			wantIn: "/tmp",
		},
		{
			name: "the publish key under /run",
			workflow: mutate(t, acceptedWorkflow, "          printf '%s\\n' \"${AUDIT_PUBLISH_PRIVATE_KEY}\" | \"${RUNNER_TEMP}/bin/age\" --decrypt --identity - --output \"${RUNNER_TEMP}/result.json\"",
				"          printf '%s\\n' \"${AUDIT_PUBLISH_PRIVATE_KEY}\" > /run/age.key\n          printf '%s\\n' \"${AUDIT_PUBLISH_PRIVATE_KEY}\" | \"${RUNNER_TEMP}/bin/age\" --decrypt --identity - --output \"${RUNNER_TEMP}/result.json\""),
			wantIn: "/run",
		},

		// The publish job's own scanner is gitleaks over the text it is about to
		// send, on stdin, and it ignores a .gitleaksignore the repository holds.
		{
			name:     "gitleaks not reading stdin",
			workflow: mutate(t, acceptedWorkflow, auditGitleaksStdin, "          gitleaks git --ignore-gitleaks-allow --redact --no-banner .\n"),
			wantIn:   "stdin",
		},
		{
			name:     "gitleaks honouring the allow file",
			workflow: mutate(t, acceptedWorkflow, "gitleaks stdin --ignore-gitleaks-allow --redact", "gitleaks stdin --redact"),
			wantIn:   "ignore-gitleaks-allow",
		},

		// Every tool is pinned by version and checksum, and Renovate moves a
		// version and its digest together (CLAUDE.md rule 7).
		{
			name:     "a tool version without a Renovate comment",
			workflow: mutate(t, acceptedWorkflow, auditChecksGitleaks, "          GITLEAKS_VERSION: v8.30.0\n          # renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.0\n          GITLEAKS_SHA256: \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\n"),
			wantIn:   "renovate",
		},
		{
			name:     "a downloaded tool without a SHA-256",
			workflow: mutate(t, acceptedWorkflow, auditPublishGitleaks, "          # renovate: datasource=github-releases depName=gitleaks/gitleaks\n          GITLEAKS_VERSION: v8.30.0\n        run: |\n"),
			wantIn:   "SHA-256",
		},
		// The checks job runs each of its tools by the word the shell resolves
		// through PATH, so each tool's release must be downloaded, compared with its
		// pin and put on PATH in the step before: a later step's actionlint is the
		// release's own only while its curl and its guard are there, and a pin with
		// no download behind it pins nothing (issue #918, item 1). The SHA-256 case
		// is the one pins() already holds for every downloaded tool, gitleaks,
		// osv-scanner and zizmor among them; the download and its guard are what no
		// rule held, so a workflow that dropped them ran an actionlint no pin covers.
		{
			name:     "gitleaks' download without its curl",
			workflow: mutate(t, acceptedWorkflow, auditChecksGitleaksDownload, auditChecksGitleaksGuard),
			wantIn:   "downloads no gitleaks",
		},
		{
			name:     "gitleaks' download without its checksum guard",
			workflow: mutate(t, acceptedWorkflow, auditChecksGitleaksDownload, auditChecksGitleaksCurl),
			wantIn:   "does not guard gitleaks's download",
		},
		{
			name:     "osv-scanner's download without its curl",
			workflow: mutate(t, acceptedWorkflow, auditChecksOsvScannerDownload, ""),
			wantIn:   "downloads no osv-scanner",
		},
		{
			name:     "osv-scanner's download without its checksum guard",
			workflow: mutate(t, acceptedWorkflow, auditChecksOsvScannerGuard, ""),
			wantIn:   "does not guard osv-scanner's download",
		},
		{
			name:     "zizmor's download without its curl",
			workflow: mutate(t, acceptedWorkflow, auditChecksZizmorDownload, ""),
			wantIn:   "downloads no zizmor",
		},
		{
			name:     "zizmor's download without its checksum guard",
			workflow: mutate(t, acceptedWorkflow, auditChecksZizmorGuard, ""),
			wantIn:   "does not guard zizmor's download",
		},
		{
			name:     "actionlint's download without its curl",
			workflow: mutate(t, acceptedWorkflow, auditChecksActionlintDownload, ""),
			wantIn:   "downloads no actionlint",
		},
		{
			name:     "actionlint's download without its checksum guard",
			workflow: mutate(t, acceptedWorkflow, auditChecksActionlintGuard, ""),
			wantIn:   "does not guard actionlint's download",
		},
		{
			name:     "actionlint's version pinned without its SHA-256",
			workflow: mutate(t, acceptedWorkflow, auditChecksActionlintDigest, ""),
			wantIn:   "ACTIONLINT_SHA256",
		},

		// Review round 1, findings F1, F2 and F4 to F12: the checks the reviewer and
		// the auditor accepted. Each case changes one part of the accepted shape and
		// must draw a message that names it.
		{
			// PR 5c: row 7 reads the release's attestations, so the checks job holds
			// the scope - and exactly the five scopes its rows read with (issue #660
			// added pull-requests for row 15's pulls read).
			name:     "no attestations scope in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, strings.Replace(auditChecksPermissions, "      attestations: read\n", "", 1)),
			wantIn:   "attestations",
		},
		{
			// Scorecard runs as the CLI, never the action: no step of the workflow
			// asks for an id-token.
			name:     "an id-token scope in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, auditChecksPermissions+"      id-token: write\n"),
			wantIn:   "id-token",
		},
		{
			name:     "a write scope in the checks job",
			workflow: mutate(t, acceptedWorkflow, auditChecksPermissions, strings.Replace(auditChecksPermissions, "      issues: read\n", "      issues: write\n", 1)),
			wantIn:   "issues",
		},
		{
			// F5: the split is held, so a step that hands actionlint zizmor's
			// token is refused.
			name:     "zizmor and actionlint in one step",
			workflow: mutate(t, acceptedWorkflow, auditZizmorStep+auditActionlintStep, auditZizmorActionlintStep),
			wantIn:   "zizmor and actionlint",
		},
		{
			name: "the job's token in the actionlint step",
			workflow: mutate(t, acceptedWorkflow, auditActionlintStep, "      - name: actionlint\n"+
				"        timeout-minutes: 10\n"+
				"        env:\n"+
				"          GH_TOKEN: ${{ github.token }}\n"+
				"        run: |\n"+
				"          set -euo pipefail\n"+
				"          "+auditActionlint),
			wantIn: "github.token",
		},
		{
			// F1: the launcher writes the checked bytes under $RUNNER_TEMP, and
			// nothing reads /srv/audit/work/result.json again by its path.
			name: "the encrypt step reading the result under /srv/audit",
			workflow: mutate(t, acceptedWorkflow, auditEncryptResultCommand,
				"          /srv/audit/tools/age --encrypt --recipient \"${AUDIT_PUBLISH_PUBLIC_KEY}\" --output \"${RUNNER_TEMP}/model-result.age\" /srv/audit/work/result.json\n"),
			wantIn: "RUNNER_TEMP",
		},
		{
			name: "no -result-out on the model step",
			workflow: mutate(t, acceptedWorkflow, auditRunCommand,
				strings.Replace(auditRunCommand, " -result-out \"${RUNNER_TEMP}/result.json\"", "", 1)),
			wantIn: "-result-out",
		},
		{
			// F2: an empty digest is the documented "image was not pulled"
			// case, skipped with a fixed notice, never a failed run.
			name: "no empty-digest branch",
			workflow: mutate(t, acceptedWorkflow, "          if [ -z \"${digest}\" ]; then\n"+
				"            echo \"image not pulled: no provenance attestation to verify\"\n"+
				"            exit 0\n"+
				"          fi\n", ""),
			wantIn: "image not pulled",
		},
		{
			// The tag's shape is held whatever the digest is: moving it past
			// the empty branch lets an empty digest skip it.
			name: "the tag's shape checked after the empty-digest branch",
			workflow: mutate(t, mutate(t, acceptedWorkflow, "          if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n"+
				"            echo \"::error title=Audit publish::the tag's shape is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n"+
				"            exit 1\n"+
				"          fi\n", ""),
				"          if [ -z \"${digest}\" ]; then\n"+
					"            echo \"image not pulled: no provenance attestation to verify\"\n"+
					"            exit 0\n"+
					"          fi\n",
				"          if [ -z \"${digest}\" ]; then\n"+
					"            echo \"image not pulled: no provenance attestation to verify\"\n"+
					"            exit 0\n"+
					"          fi\n"+
					"          if [[ ! \"${tag}\" =~ ^v[0-9]+\\.[0-9]+\\.[0-9]+$ ]]; then\n"+
					"            echo \"::error title=Audit publish::the tag's shape is no vMAJOR.MINOR.PATCH: see runbook step 11\"\n"+
					"            exit 1\n"+
					"          fi\n"),
			wantIn: "tag's shape",
		},
		{
			// F7: a refused result has no write token minted for it.
			name:     "the scan of the text after the App's token",
			workflow: moveStep(auditPublishCommand, auditGitleaksScanStep),
			wantIn:   "Scan the text it is about to publish",
		},
		{
			// F8: the decrypted archive and its listings live in one place
			// only, the audit directory.
			name:     "no rm -f of the decrypt step's temporary files",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnurm -f \"${RUNNER_TEMP}/checks.tar\" \"${RUNNER_TEMP}/checks.types\" \"${RUNNER_TEMP}/checks.names\"\n", ""),
			wantIn:   "rm -f",
		},
		{
			// F10: the archive is untrusted, so its entry types are checked.
			name:     "the decrypt step without the tar type check",
			workflow: mutate(t, acceptedWorkflow, "          tar -tvf \"${RUNNER_TEMP}/checks.tar\" > \"${RUNNER_TEMP}/checks.types\"\n", ""),
			wantIn:   "tar -tvf",
		},
		{
			name: "the checks decrypt with the type leg piped through cut",
			workflow: mutate(t, acceptedWorkflow,
				"          types=0\n          /usr/bin/grep -v '^[-d]' \"${RUNNER_TEMP}/checks.types\" > /dev/null || types=$?\n"+
					"          [ \"${types}\" -le 1 ] || exit 1\n"+
					"          paths=0\n"+
					"          /usr/bin/grep -v '^results/' \"${RUNNER_TEMP}/checks.names\" > /dev/null || paths=$?\n"+
					"          [ \"${paths}\" -le 1 ] || exit 1\n"+
					"          parents=0\n"+
					"          /usr/bin/grep -E '(^|/)\\.\\.(/|$)' \"${RUNNER_TEMP}/checks.names\" > /dev/null || parents=$?\n"+
					"          [ \"${parents}\" -le 1 ] || exit 1\n"+
					"          if [ \"${types}\" -eq 0 ] || [ \"${paths}\" -eq 0 ] || [ \"${parents}\" -eq 0 ]; then\n"+
					"            echo \"::error title=Audit model::the checks' results hold an entry outside results/ or one that is no file or directory: see runbook step 11\"\n"+
					"            exit 1\n"+
					"          fi\n",
				"          if cut -c1 \"${RUNNER_TEMP}/checks.types\" | grep -v '^[-d]$' > /dev/null ||\n"+
					"            grep -v '^results/' \"${RUNNER_TEMP}/checks.names\" > /dev/null ||\n"+
					"            grep -E '(^|/)\\.\\.(/|$)' \"${RUNNER_TEMP}/checks.names\" > /dev/null; then\n"+
					"            echo \"::error title=Audit model::the checks' results hold an entry outside results/ or one that is no file or directory: see runbook step 11\"\n"+
					"            exit 1\n"+
					"          fi\n"),
			wantIn: "grep -v '^[-d]'",
		},
		{
			name: "the checks decrypt without the type status check",
			workflow: mutate(t, acceptedWorkflow,
				"          /usr/bin/grep -v '^[-d]' \"${RUNNER_TEMP}/checks.types\" > /dev/null || types=$?\n"+
					"          [ \"${types}\" -le 1 ] || exit 1\n",
				"          /usr/bin/grep -v '^[-d]' \"${RUNNER_TEMP}/checks.types\" > /dev/null || types=$?\n"),
			wantIn: "[ \"${types}\" -le 1 ] || exit 1",
		},
		{
			name: "the checks decrypt without the paths status check",
			workflow: mutate(t, acceptedWorkflow,
				"          [ \"${paths}\" -le 1 ] || exit 1\n", ""),
			wantIn: "[ \"${paths}\" -le 1 ] || exit 1",
		},
		{
			name: "the checks decrypt without the parents status check",
			workflow: mutate(t, acceptedWorkflow,
				"          [ \"${parents}\" -le 1 ] || exit 1\n", ""),
			wantIn: "[ \"${parents}\" -le 1 ] || exit 1",
		},
		{
			// F10: the archive is unpacked as root, so owners and modes are
			// never the archive's.
			name: "the extract without --no-same-owner",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/sudo /usr/bin/tar -C /srv/audit/checks --no-same-owner --no-same-permissions -xf \"${RUNNER_TEMP}/checks.tar\"\n",
				"          /usr/bin/sudo /usr/bin/tar -C /srv/audit/checks -xf \"${RUNNER_TEMP}/checks.tar\"\n"),
			wantIn: "--no-same-owner",
		},
		{
			// F4: the download is bound to the artifact the check accepted,
			// through the file it wrote, never a second listing.
			name: "a second listing in the download step",
			workflow: mutate(t, acceptedWorkflow, auditArtifactIDRead+auditArtifactDigestRead+
				auditChecksArtifactShapeGuard+
				"          gh api \"repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip\" > \"${RUNNER_TEMP}/checks-result.zip\"\n",
				"          id=\"$(gh api \"repos/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID}/artifacts\" --jq '.artifacts[] | select(.name == \"checks-result\") | .id')\"\n"+
					"          digest=\"$(gh api \"repos/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID}/artifacts\" --jq '.artifacts[] | select(.name == \"checks-result\") | .digest')\"\n"+
					auditChecksArtifactShapeGuard+
					"          gh api \"repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip\" > \"${RUNNER_TEMP}/checks-result.zip\"\n"),
			wantIn: "artifact.json",
		},
		{
			name: "the checked artifact's file under another name",
			workflow: mutate(t, acceptedWorkflow, auditModelArtifactsCommand+
				auditModelArtifactError+
				"            exit 1\n"+
				"          fi\n"+
				"          artifact=\"${RUNNER_TEMP}/artifact.json\"\n",
				auditModelArtifactsCommand+
					auditModelArtifactError+
					"            exit 1\n"+
					"          fi\n"+
					"          artifact=\"${RUNNER_TEMP}/upload.json\"\n"),
			wantIn: "artifact.json",
		},
		{
			// F10: the zip is the listed artifact's, and its digest is checked
			// before unzip reads a byte of it.
			name:     "the download without the artifact's zip endpoint",
			workflow: mutate(t, acceptedWorkflow, "          gh api \"repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip\" > \"${RUNNER_TEMP}/checks-result.zip\"\n", ""),
			wantIn:   "${id}/zip",
		},
		{
			name:     "the download without the digest's sha256sum",
			workflow: mutate(t, acceptedWorkflow, "          echo \"${digest#sha256:}  ${RUNNER_TEMP}/checks-result.zip\" | /usr/bin/gnusha256sum --check --strict -\n", ""),
			wantIn:   "sha256sum",
		},
		{
			name:     "the download without unzip",
			workflow: mutate(t, acceptedWorkflow, "          unzip -q \"${RUNNER_TEMP}/checks-result.zip\" -d \"${RUNNER_TEMP}/checks-result\"\n", ""),
			wantIn:   "unzip",
		},
		{
			name:     "the download without the single-file check",
			workflow: mutate(t, acceptedWorkflow, auditChecksSingleFileCheck, ""),
			wantIn:   "ls -A",
		},
		{
			// F11: the history scan ignores no allow comment, and the
			// attestation check refuses a self-hosted runner's provenance.
			name:     "gitleaks on the history honouring the allow file",
			workflow: mutate(t, acceptedWorkflow, "gitleaks git --ignore-gitleaks-allow --redact", "gitleaks git --redact"),
			wantIn:   "--ignore-gitleaks-allow",
		},
		{
			name:     "gitleaks stdin without --redact",
			workflow: mutate(t, acceptedWorkflow, "gitleaks stdin --ignore-gitleaks-allow --redact", "gitleaks stdin --ignore-gitleaks-allow"),
			wantIn:   "--redact",
		},
		{
			name: "no --deny-self-hosted-runners on the attestation check",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+
				"            --deny-self-hosted-runners\n", "            --source-ref \"refs/tags/${tag}\"\n"),
			wantIn: "--deny-self-hosted-runners",
		},
		{
			// F12: Renovate moves every copy of a pin together; a hand edit
			// that moves one alone is refused.
			name:     "the copies of the gitleaks pin differ",
			workflow: mutate(t, acceptedWorkflow, auditPublishGitleaks, strings.ReplaceAll(auditPublishGitleaks, "aaaa", "ffff")),
			wantIn:   "copy",
		},

		// Review round 2, G1: a command the script only mentions in a comment is
		// no command. Every case below leaves the command's text in the step under
		// a # that no shell runs, so a check that reads the comments for its runs
		// (and its order) accepts a step that does nothing.
		{
			name: "a commented-out sha256sum of the zip",
			workflow: mutate(t, acceptedWorkflow, auditZipDigestLine,
				"          # "+strings.TrimPrefix(auditZipDigestLine, "          ")),
			wantIn: "of the zip against the checked digest",
		},
		{
			name: "a commented-out --deny-self-hosted-runners",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\"\n"+
					"          # --deny-self-hosted-runners: a self-hosted runner's provenance is no provenance\n"),
			wantIn: "--deny-self-hosted-runners",
		},
		{
			name:     "a commented-out auditrun",
			workflow: mutate(t, acceptedWorkflow, auditRunCommand, "          # "+strings.TrimPrefix(auditRunCommand, "          ")),
			wantIn:   "-result-out",
		},
		{
			// The order too is the code's: a commented copy of the tag's shape,
			// standing where the check was, must not satisfy it for a real check
			// that was moved below the verification it must precede.
			name: "a commented copy of the tag's shape standing in for the check moved below the verification",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditTagShapeCheck, auditTagShapeCommented),
				auditVerifyFlagLine, auditVerifyFlagLine+auditTagShapeCheck),
			wantIn: "after gh attestation verify",
		},
		{
			// Review round 2, G3: the attestation step stands alone. The case puts
			// back the unchecked read it held, so any value but a sha256 digest - a
			// newline in it included - reaches the empty branch and is taken for a
			// not-pulled image. The message the check owes names the refusal's jq,
			// so it holds select(type == "string").
			name:     "the digest read without the string-and-shape refusal",
			workflow: mutate(t, acceptedWorkflow, auditDigestRefusal, auditDigestRead),
			wantIn:   "select(type == \"string\")",
		},

		// Review round 3, H1 (the auditor's finding): a # that starts a word on a
		// code line of a run: script is a shell comment too, and it comments out
		// the rest of that line - a trailing \ included. So
		// `--source-ref "refs/tags/${tag}" # \` swallows the continuation and
		// leaves --deny-self-hosted-runners to run alone (exit 127), and in
		// `if ! A` / `B; then` only B's status counts: a verification that failed
		// passes, while every regex above still matches the text under the #.
		// Such a line is a problem, whichever command its comment holds: the two
		// cases below hang a guard on a trailing comment and must draw a message
		// naming the comment (wantIn "comment"). The # inside a word stays
		// allowed - the accepted shape's ${digest#sha256:} and
		// ${GITLEAKS_VERSION#v} draw no message - and a # after whitespace inside
		// quotes is refused, which is accepted (fail closed).
		{
			name: "a trailing comment on the --source-ref line",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\" # \\\n"+auditVerifyFlagLine),
			wantIn: "comment",
		},
		{
			name: "the zip's sha256sum hidden in a trailing comment on the download",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditZipDigestLine, ""),
				auditChecksArtifactDownloadLine,
				strings.TrimSuffix(auditChecksArtifactDownloadLine, "\n")+" # "+strings.TrimPrefix(auditZipDigestLine, "          ")),
			wantIn: "comment",
		},

		// Review round 4 (the reviewer's blocker, the auditor's M1): a # starts a
		// word not only after whitespace but right after a control operator, so
		// `;#`, `&&#` and `|#` begin a comment too, and the cases above passed
		// them. The same finding makes the attestation step's guards separate
		// substring patterns: the verification can be cut with no # at all, by
		// ending the gh command early (`;`) or by dropping the trailing \, which
		// leaves --deny-self-hosted-runners to run alone, and in `if ! A; B; then`
		// only B's status counts, so a failed gh attestation verify passes. And
		// the zip's digest check is an unanchored substring, so it is satisfied by
		// the same command text at the end of another command's line.
		//
		// The three cases below hang the same guard on a comment that begins right
		// after a control operator, and must draw the message naming the comment
		// (wantIn "comment").
		{
			name: "a trailing comment right after a ; on the --source-ref line",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\";# \\\n"+auditVerifyFlagLine),
			wantIn: "comment",
		},
		{
			name: "a trailing comment right after a && on the --source-ref line",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\"&&# \\\n"+auditVerifyFlagLine),
			wantIn: "comment",
		},
		{
			name: "a trailing comment right after a | on the --source-ref line",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\"|# \\\n"+auditVerifyFlagLine),
			wantIn: "comment",
		},
		{
			name: "the zip's sha256sum hidden after a ; on the download",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditZipDigestLine, ""),
				auditChecksArtifactDownloadLine,
				strings.TrimSuffix(auditChecksArtifactDownloadLine, "\n")+";#"+strings.TrimPrefix(auditZipDigestLine, "          ")),
			wantIn: "comment",
		},
		{
			name: "the zip's sha256sum hidden after a & on the download",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditZipDigestLine, ""),
				auditChecksArtifactDownloadLine,
				strings.TrimSuffix(auditChecksArtifactDownloadLine, "\n")+"&#"+strings.TrimPrefix(auditZipDigestLine, "          ")),
			wantIn: "comment",
		},

		// The verification is one command: the three cases below break it with no #
		// at all, so only a contiguous check of the whole command - from the gh
		// attestation verify line through every flag's line to the last flag - sees
		// them. The message such a check owes names the command, so wantIn is
		// "gh attestation verify".
		{
			name: "the verification cut after --source-ref by a ;",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\"; \\\n"+auditVerifyFlagLine),
			wantIn: "gh attestation verify",
		},
		{
			name: "the verification cut before --deny-self-hosted-runners by the dropped continuation",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\"\n"+auditVerifyFlagLine),
			wantIn: "gh attestation verify",
		},

		// Bash joins a whole comment line to the command a trailing \ continues,
		// and the comment then cuts the command there: the flag below it is no part
		// of the verification any more. The comment lines are dropped before the
		// patterns match, so the cut verification would otherwise look contiguous
		// - this case differs from the accepted shape by that comment line alone,
		// and without the refusal of it the check reads the accepted
		// verification and draws no message at all.
		{
			name: "a whole comment line right after the --source-ref continuation",
			workflow: mutate(t, acceptedWorkflow, "            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\" \\\n          # x\n"+auditVerifyFlagLine),
			wantIn: "continues a",
		},

		// The zip's digest check stands on a line of its own: run at the end of
		// another command's line, it still runs, but as part of that command's
		// conditions, so the case that appends it without a # must draw the
		// message naming the zip digest check.
		{
			name: "the zip's sha256sum appended to the download without a #",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditZipDigestLine, ""),
				auditChecksArtifactDownloadLine,
				strings.TrimSuffix(auditChecksArtifactDownloadLine, "\n")+";"+strings.TrimPrefix(auditZipDigestLine, "          ")),
			wantIn: "of the zip against the checked digest",
		},

		// Review round 5 (the auditor's low finding L1, the reviewer's suggestion 1
		// and nit 2): a guard is its branch body, not its [[ ... ]] header alone.
		// A tag or digest check whose header still matches but whose branch no
		// longer refuses the run checks nothing - the echo runs and the script
		// carries on, so a tag of another shape or a digest that is no sha256 digest
		// reaches the verification. The same holds for the verification in its
		// if ! ... > /dev/null; then form: with the exit dropped, or weakened to
		// exit 0, the echo is all the branch does and a refused attestation passes.
		// And a backtick starts a word too, so a # right after one is a shell comment
		// inside a command substitution, where a hidden command's text still stands
		// for the patterns to read.
		{
			// The accepted fixture runs the verification bare under set -e, so it
			// has no branch body of its own; this is the conditional form the
			// repository's workflow runs, which the check accepts and the two cases
			// below break. It draws no message, and must keep drawing none.
			name:     "the real workflow's conditional verification",
			workflow: mutate(t, acceptedWorkflow, auditBareVerification, auditVerificationConditional),
		},
		{
			name: "the verification's branch without its exit 1",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditBareVerification, auditVerificationConditional),
				auditVerificationRefusal, strings.TrimSuffix(auditVerificationRefusal, "            exit 1\n")),
			wantIn: "gh attestation verify",
		},
		{
			name: "the verification's branch with exit 0",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditBareVerification, auditVerificationConditional),
				auditVerificationRefusal, strings.Replace(auditVerificationRefusal, "exit 1", "exit 0", 1)),
			wantIn: "gh attestation verify",
		},
		{
			name:     "the tag's shape without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditTagShapeCheck, strings.Replace(auditTagShapeCheck, "            exit 1\n", "", 1)),
			wantIn:   "tag's shape",
		},
		{
			name:     "the digest's shape without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditDigestShapeCheck, strings.Replace(auditDigestShapeCheck, "            exit 1\n", "", 1)),
			wantIn:   "digest's shape",
		},
		{
			// The lookup's text stays in the script, so the releases/latest
			// pattern reads it; the substitution it sits in is a comment, so the
			// lookup runs nowhere and the tag is empty.
			name: "the release lookup hidden in a backtick comment",
			workflow: mutate(t, acceptedWorkflow, auditReleaseLookup,
				"          tag=`#$(gh api \"repos/${GH_REPO}/releases/latest\" --jq .tag_name)`\n"),
			wantIn: "comment",
		},

		// Review round 6 (the reviewer's and the auditor's findings): the guards
		// of round 5 are pinned whole, but three of them still hold their branch
		// with a \s+, which one space satisfies, and the download steps' own
		// guards are pinned by nothing at all. The cases below run a branch's
		// lines together onto its echo's line, drop a branch's exit 1 and drop
		// the download's shape guard of the artifact's ID and digest; each must
		// draw the message the check owes that guard.
		{
			name:     "the digest read's branch joined onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditDigestRefusal, joinedBranch(auditDigestRefusal)),
			wantIn:   "read of the digest",
		},
		{
			name:     "the digest read's branch without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditDigestRefusal, strings.Replace(auditDigestRefusal, "            exit 1\n", "", 1)),
			wantIn:   "read of the digest",
		},
		{
			name:     "the empty-digest branch joined onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditEmptyDigestCheck, joinedBranch(auditEmptyDigestCheck)),
			wantIn:   "empty digest",
		},
		{
			name:     "the checks download's single-file check without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditChecksSingleFileCheck, strings.Replace(auditChecksSingleFileCheck, "            exit 1\n", "", 1)),
			wantIn:   "ls -A",
		},
		{
			name:     "the publish download's single-file check without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditPublishSingleFileCheck, strings.Replace(auditPublishSingleFileCheck, "            exit 1\n", "", 1)),
			wantIn:   "ls -A",
		},
		{
			name:     "the checks download without the artifact's shape guard",
			workflow: mutate(t, acceptedWorkflow, auditChecksArtifactShapeGuard, ""),
			wantIn:   "artifact's ID",
		},
		{
			name:     "the publish download without the artifact's shape guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishArtifactShapeGuard, ""),
			wantIn:   "artifact's ID",
		},
		{
			name:     "the checks download's shape guard without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditChecksArtifactShapeGuard, strings.Replace(auditChecksArtifactShapeGuard, "            exit 1\n", "", 1)),
			wantIn:   "artifact's ID",
		},
		{
			name:     "the publish download's shape guard without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditPublishArtifactShapeGuard, strings.Replace(auditPublishArtifactShapeGuard, "            exit 1\n", "", 1)),
			wantIn:   "artifact's ID",
		},

		// Round 7, carried from PR #549's review: three things the accepted shape
		// runs and no case pinned. The two download steps read the artifact's ID
		// from artifact.json before the guard of its shape, so the guard stands
		// between a value of another shape and gh api; the checks job refuses a
		// latest release tag of another shape before it records the tag its result
		// names; and the attestation step verifies the release's own image, not
		// another registry path's. A case below moves, drops or breaks each, and
		// must draw the message that names it.
		{
			name: "the checks download's shape guard before the ID read",
			workflow: mutate(t, acceptedWorkflow,
				auditArtifactIDRead+auditArtifactDigestRead+auditChecksArtifactShapeGuard,
				auditArtifactDigestRead+auditChecksArtifactShapeGuard+auditArtifactIDRead),
			wantIn: "the ID from artifact.json",
		},
		{
			name: "the publish download's shape guard before the ID read",
			workflow: mutate(t, acceptedWorkflow,
				auditPublishArtifactIDRead+auditPublishArtifactDigestRead+auditPublishArtifactShapeGuard,
				auditPublishArtifactDigestRead+auditPublishArtifactShapeGuard+auditPublishArtifactIDRead),
			wantIn: "the ID from artifact.json",
		},
		{
			name:     "the checks job's tag shape guard removed",
			workflow: mutate(t, acceptedWorkflow, auditChecksTagShapeCheck, ""),
			wantIn:   "tag's shape",
		},
		{
			name:     "the checks job's tag shape guard without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditChecksTagShapeCheck, strings.Replace(auditChecksTagShapeCheck, "            exit 1\n", "", 1)),
			wantIn:   "tag's shape",
		},
		{
			name:     "the checks job's tag shape guard joined onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditChecksTagShapeCheck, joinedBranch(auditChecksTagShapeCheck)),
			wantIn:   "tag's shape",
		},
		{
			name:     "no image line in the attestation step",
			workflow: mutate(t, acceptedWorkflow, auditImageLine, strings.TrimSuffix(auditImageLine, "          image=\""+auditImage+"\"\n")),
			wantIn:   auditImage,
		},
		{
			name:     "the attestation step verifying another image",
			workflow: mutate(t, acceptedWorkflow, auditImageLine, strings.Replace(auditImageLine, auditImage, "ghcr.io/example/other", 1)),
			wantIn:   auditImage,
		},

		// PR 5c: the checks job's rows 6 to 15. Nine steps after actionlint, in
		// order; the job's token only in the step-level env: of a step that reads
		// GitHub's API; every container read-only, networkless, capability-less and
		// unprivileged, with no mount and no socket; four guards held whole; three
		// tool pins; and every Go command offline. Each case changes one of them.
		{
			name:     "no scorecard step",
			workflow: withoutStep(auditScorecardStep),
			wantIn:   "OpenSSF scorecard",
		},
		{
			name:     "scorecard's step under another name",
			workflow: mutate(t, acceptedWorkflow, "      - name: OpenSSF scorecard\n", "      - name: Scorecard run\n"),
			wantIn:   "Scorecard run",
		},
		{
			name:     "scorecard's step after the release's verification",
			workflow: moveStep("      - name: Pull the image anonymously by digest\n", auditScorecardStep),
			wantIn:   "want it before",
		},

		// The job's token is in the step-level env: of the steps that read
		// GitHub's API alone: rows 1, 5, 6, 7 and 15. A container step, or a step
		// that reads no API, holds none.
		{
			name:     "no token on the release's verification",
			workflow: mutate(t, acceptedWorkflow, auditReleaseStepEnv, strings.Replace(auditReleaseStepEnv, "          GH_TOKEN: ${{ github.token }}\n", "", 1)),
			wantIn:   "GH_TOKEN",
		},
		{
			name:     "the job's token on the image pull",
			workflow: mutate(t, acceptedWorkflow, "      - name: Pull the image anonymously by digest\n        timeout-minutes: 15\n        run: |\n", "      - name: Pull the image anonymously by digest\n        timeout-minutes: 15\n        env:\n          GH_TOKEN: ${{ github.token }}\n        run: |\n"),
			wantIn:   "github.token",
		},
		{
			name:     "the job's token on the hostile inventories",
			workflow: mutate(t, acceptedWorkflow, "      - name: Run the CLI on hostile inventory files\n        timeout-minutes: 20\n        run: |\n", "      - name: Run the CLI on hostile inventory files\n        timeout-minutes: 20\n        env:\n          GH_TOKEN: ${{ github.token }}\n        run: |\n"),
			wantIn:   "github.token",
		},
		{
			name:     "the job's token on the fuzz step",
			workflow: mutate(t, acceptedWorkflow, "        env:\n          GOFLAGS: -mod=readonly\n", "        env:\n          GH_TOKEN: ${{ github.token }}\n          GOFLAGS: -mod=readonly\n"),
			wantIn:   "github.token",
		},

		// Every container the checks job creates is read-only, has no network,
		// no capability and no new privilege. Each flag taken out in turn is one
		// case, from the three docker create lines at once.
		{
			name:     "no --read-only on the containers",
			workflow: mutateEvery(t, acceptedWorkflow, auditContainerFlags, " --network none --cap-drop ALL --security-opt no-new-privileges"),
			wantIn:   "--read-only",
		},
		{
			name:     "no --network none on the containers",
			workflow: mutateEvery(t, acceptedWorkflow, auditContainerFlags, " --read-only --cap-drop ALL --security-opt no-new-privileges"),
			wantIn:   "--network none",
		},
		{
			name:     "no --cap-drop ALL on the containers",
			workflow: mutateEvery(t, acceptedWorkflow, auditContainerFlags, " --read-only --network none --security-opt no-new-privileges"),
			wantIn:   "--cap-drop ALL",
		},
		{
			name:     "no --security-opt no-new-privileges on the containers",
			workflow: mutateEvery(t, acceptedWorkflow, auditContainerFlags, " --read-only --network none --cap-drop ALL"),
			wantIn:   "no-new-privileges",
		},
		// The four cases above take each flag out of the three creates at once, so
		// they hold the flag of the checks job and not of one row. These three take
		// a flag out of one row alone: every row's spec has to require its own.
		{
			name:     "row 11's container without --read-only",
			workflow: mutate(t, acceptedWorkflow, auditRow11Create, strings.Replace(auditRow11Create, " --read-only", "", 1)),
			wantIn:   "--read-only",
		},
		{
			name:     "row 13's container without --security-opt no-new-privileges",
			workflow: mutate(t, acceptedWorkflow, auditRow13Create, strings.Replace(auditRow13Create, " --security-opt no-new-privileges", "", 1)),
			wantIn:   "no-new-privileges",
		},
		{
			name:     "row 14's container without --network none",
			workflow: mutate(t, acceptedWorkflow, auditRow14Create, strings.Replace(auditRow14Create, " --network none", "", 1)),
			wantIn:   "--network none",
		},
		{
			// Row 14's one tmpfs, at the size and with the flags go test needs: a
			// smaller one fails the fuzz build, and a tmpfs anywhere else is a
			// writable path in a container that needs none.
			name:     "another size on the fuzz container's tmpfs",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTmpfs, "--tmpfs /scratch:rw,exec,nosuid,size=8g,mode=1777"),
			wantIn:   "tmpfs",
		},
		{
			name:     "a tmpfs on the hostile inventories' container",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " "+auditFuzzTmpfs+auditHostileCreateFlags),
			wantIn:   "tmpfs",
		},
		{
			name:     "a --privileged container",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " --privileged"+auditHostileCreateFlags),
			wantIn:   "--privileged",
		},
		{
			name:     "a container with a host network",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " --network host"+auditHostileCreateFlags),
			wantIn:   "--network host",
		},
		{
			name:     "a bind mount into a container",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " -v /etc:/host"+auditHostileCreateFlags),
			wantIn:   "-v",
		},
		{
			name:     "a --volume into a container",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " --volume /etc:/host"+auditHostileCreateFlags),
			wantIn:   "--volume",
		},
		{
			name:     "a --mount into a container",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " --mount type=bind,source=/etc,target=/host"+auditHostileCreateFlags),
			wantIn:   "--mount",
		},
		{
			name:     "the Docker socket in a container",
			workflow: mutate(t, acceptedWorkflow, auditHostileCreateFlags, " -v /var/run/docker.sock:/var/run/docker.sock"+auditHostileCreateFlags),
			wantIn:   "docker.sock",
		},
		{
			name:     "a docker login",
			workflow: mutate(t, acceptedWorkflow, auditImagePull, "          docker login ghcr.io -u nobody --password-stdin <<< \"$(command -v true)\"\n"+auditImagePull),
			wantIn:   "docker login",
		},
		// Rows 13 and 14 bring the inputs into the image through a staging
		// container: created with no flag and no command, copied into, committed
		// and removed. Only the row's run container, the one docker create made
		// with the four flags, is ever started: docker start of the staging
		// container runs a container nothing hardened.
		{
			name:     "a docker start of row 13's staging container",
			workflow: mutate(t, acceptedWorkflow, auditHostileStaging, auditHostileStaging+"          timeout 60 docker start --attach \"${staging}\" > /dev/null 2>&1 || true\n"),
			wantIn:   "staging",
		},
		{
			name:     "a docker start of row 14's staging container",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStaging, auditFuzzStaging+"          timeout 60 docker start --attach \"${staging}\" > /dev/null 2>&1 || true\n"),
			wantIn:   "staging",
		},
		{
			name:     "the fuzz image pinned by tag alone",
			workflow: mutate(t, acceptedWorkflow, auditGoImage, "          GO_IMAGE: \"1.27.4-alpine\"\n"),
			wantIn:   "GO_IMAGE",
		},

		// The four guards, each held whole: removed, with its exit 1 dropped or
		// with its branch run together onto the echo's line, it refuses nothing.
		{
			name:     "row 7's tag shape guard removed",
			workflow: mutate(t, acceptedWorkflow, auditReleaseTagGuard, ""),
			wantIn:   "tag's shape",
		},
		{
			name:     "row 7's tag shape guard without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditReleaseTagGuard, strings.Replace(auditReleaseTagGuard, "            exit 1\n", "", 1)),
			wantIn:   "tag's shape",
		},
		{
			name:     "row 7's tag shape guard joined onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditReleaseTagGuard, joinedBranch(auditReleaseTagGuard)),
			wantIn:   "tag's shape",
		},
		{
			name:     "row 8's digest guard removed",
			workflow: mutate(t, acceptedWorkflow, auditImagePullBranch+auditDigestGuard, auditImagePullBranch),
			wantIn:   "image digest",
		},
		{
			name:     "row 11's digest guard removed",
			workflow: mutate(t, acceptedWorkflow, auditImageRuntimeBranch+auditDigestGuard, auditImageRuntimeBranch),
			wantIn:   "image digest",
		},
		{
			name:     "row 13's digest guard removed",
			workflow: mutate(t, acceptedWorkflow, auditHostileNotPulledBranch+auditDigestGuard, auditHostileNotPulledBranch),
			wantIn:   "image digest",
		},
		{
			name:     "the digest guards without their exit 1",
			workflow: mutateEvery(t, acceptedWorkflow, auditDigestGuard, strings.ReplaceAll(auditDigestGuard, "            exit 1\n", "")),
			wantIn:   "image digest",
		},
		{
			name:     "the digest guards joined onto the echo's line",
			workflow: mutateEvery(t, acceptedWorkflow, auditDigestGuard, joinedBranch(auditDigestGuard)),
			wantIn:   "image digest",
		},
		{
			name:     "the fuzz target's shape guard removed",
			workflow: mutate(t, acceptedWorkflow, auditFuzzShapeGuard, ""),
			wantIn:   "fuzz target",
		},
		{
			name:     "the fuzz target's shape guard without its continue",
			workflow: mutate(t, acceptedWorkflow, auditFuzzShapeGuard, strings.Replace(auditFuzzShapeGuard, "              continue\n", "", 1)),
			wantIn:   "fuzz target",
		},
		{
			name:     "the fuzz target's shape guard joined onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditFuzzShapeGuard, joinedBranch(auditFuzzShapeGuard)),
			wantIn:   "fuzz target",
		},
		{
			name:     "the ruleset ID guard removed",
			workflow: mutate(t, acceptedWorkflow, auditRulesetGuard, ""),
			wantIn:   "the ruleset ID's shape guard",
		},
		{
			name:     "the ruleset ID guard without its record",
			workflow: mutate(t, acceptedWorkflow, auditRulesetGuard, strings.Replace(auditRulesetGuard, "              echo \"supply-chain: a ruleset ID that is no number was not read\" >> \"${results}/limits.txt\"\n", "", 1)),
			wantIn:   "the ruleset ID's shape guard",
		},
		{
			name:     "the ruleset ID guard joined onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditRulesetGuard, joinedBranch(auditRulesetGuard)),
			wantIn:   "the ruleset ID's shape guard",
		},

		// The three tools PR 5c adds are pinned like the rest: a version under a
		// Renovate comment, and a SHA-256 beside it.
		{
			name:     "scorecard's version without a Renovate comment",
			workflow: mutate(t, acceptedWorkflow, "          # renovate: datasource=github-releases depName=ossf/scorecard\n          SCORECARD_VERSION: v5.6.0\n", "          SCORECARD_VERSION: v5.6.0\n"),
			wantIn:   "renovate",
		},
		{
			name:     "trivy's SHA-256 removed",
			workflow: mutate(t, acceptedWorkflow, "          # renovate: datasource=github-release-attachments depName=aquasecurity/trivy digestVersion=v0.76.2\n          TRIVY_SHA256: \"bc0fc726e017b8927a62b2d3531d7a84ee01769daf5c99ed866dced54089fdbf\"\n", ""),
			wantIn:   "SHA-256",
		},
		{
			// Scorecard's report belongs in the results directory, never on the
			// run's public log, and the CLI publishes nothing.
			name:     "scorecard publishing its result",
			workflow: mutate(t, acceptedWorkflow, auditScorecardCommand, strings.Replace(auditScorecardCommand, "scorecard --repo", "scorecard --publish --repo", 1)),
			wantIn:   "--publish",
		},
		{
			name:     "scorecard's report on the log instead of the results directory",
			workflow: mutate(t, acceptedWorkflow, auditScorecardCommand, strings.Replace(auditScorecardCommand, " > \"${out}/scorecard.json\"", "", 1)),
			wantIn:   "scorecard.json",
		},

		// Every Go command after the module download runs offline, the binary
		// govulncheck of row 9 and the fuzz container's go test included.
		{
			name:     "the binary govulncheck without its offline flags",
			workflow: mutate(t, acceptedWorkflow, auditBinaryGovulncheck, "timeout 5m govulncheck -mode=binary"),
			wantIn:   "GOFLAGS",
		},
		{
			name:     "the fuzz container without --env GOPROXY",
			workflow: mutate(t, acceptedWorkflow, auditFuzzEnvHandoff, "--env GOFLAGS --env GOTOOLCHAIN=local"),
			wantIn:   "GOPROXY",
		},
		{
			name:     "the fuzz step without its GOPROXY env",
			workflow: mutate(t, acceptedWorkflow, "          GOPROXY: \"off\"\n", ""),
			wantIn:   "GOPROXY",
		},

		// Round D: the review's and the audit's findings on PR 5c, each case
		// changing one of them back. A release file, an archive and the image are
		// the untrusted party, so a command that reads one runs under a timeout of
		// its own, records a failure as a check that did not run, and never aborts
		// the run's report.
		{
			name:     "row 7's checksum filter without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditChecksumFilter, strings.Replace(auditChecksumFilter, "/usr/bin/gnutimeout 1m grep", "grep", 1)),
			wantIn:   "checksums.filtered",
		},
		{
			name:     "row 7's checksum filter keeping lines of any shape",
			workflow: mutate(t, acceptedWorkflow, auditChecksumFilter, strings.Replace(auditChecksumFilter, "'^[0-9a-f]{64}  [A-Za-z0-9._+-]+$'", "'[0-9a-f]{64}'", 1)),
			wantIn:   "checksums.filtered",
		},
		{
			name:     "row 7's sha256sum without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditReleaseChecksum, strings.Replace(auditReleaseChecksum, "/usr/bin/gnutimeout 5m /usr/bin/gnusha256sum", "/usr/bin/gnusha256sum", 1)),
			wantIn:   "sha256sum",
		},
		{
			name:     "row 7's sha256sum without its exit code check",
			workflow: mutate(t, acceptedWorkflow, auditReleaseChecksum, strings.Replace(auditReleaseChecksum, " || rc=$?", "", 1)),
			wantIn:   "rc=$?",
		},
		{
			name:     "row 7's attestation loop without its budget",
			workflow: mutate(t, acceptedWorkflow, auditReleaseLoopBudget, ""),
			wantIn:   "no loop budget",
		},
		{
			name:     "row 7's provenance verification without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditProvenanceVerify, strings.Replace(auditProvenanceVerify, "/usr/bin/gnutimeout 2m gh attestation verify", "gh attestation verify", 1)),
			wantIn:   "gh attestation verify",
		},
		{
			name:     "row 7's signature check without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditCosignVerify, strings.Replace(auditCosignVerify, "/usr/bin/gnutimeout 3m cosign verify", "cosign verify", 1)),
			wantIn:   "runs cosign without its timeout",
		},
		{
			name:     "row 8's image save without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditImageSave, strings.Replace(auditImageSave, "/usr/bin/gnutimeout 4m docker save", "docker save", 1)),
			wantIn:   "docker save",
		},
		{
			name:     "row 9's unzip without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditBinaryUnpackZip, strings.Replace(auditBinaryUnpackZip, "/usr/bin/gnutimeout 2m unzip", "unzip", 1)),
			wantIn:   "unzip",
		},
		{
			name:     "row 11's config read without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditRuntimeInspect, strings.Replace(auditRuntimeInspect, "/usr/bin/gnutimeout 1m docker image inspect", "docker image inspect", 1)),
			wantIn:   "docker image inspect",
		},
		{
			name:     "row 11's container create without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditRow11Create, strings.Replace(auditRow11Create, "timeout 2m docker create", "docker create", 1)),
			wantIn:   "docker create",
		},
		{
			name:     "row 7's attestation loop with a budget past its step's timeout",
			workflow: mutate(t, acceptedWorkflow, auditReleaseLoopBudget, strings.Replace(auditReleaseLoopBudget, "1200", "3600", 1)),
			wantIn:   "budget",
		},
		{
			name:     "row 7's timed-out download recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditReleaseDownloadTimedOutWhy, ""),
			wantIn:   "release-integrity",
		},
		{
			name:     "row 7's failed command recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditReleaseDownloadToolFailedWhy, ""),
			wantIn:   "release-integrity",
		},
		{
			name:     "row 8's failed image save recorded nowhere",
			workflow: mutateEvery(t, acceptedWorkflow, auditPullToolFailed, ""),
			wantIn:   "image-pull",
		},
		{
			name:     "row 9's tar without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditBinaryUnpack, strings.Replace(auditBinaryUnpack, "/usr/bin/gnutimeout 2m tar", "tar", 1)),
			wantIn:   "runs tar without its timeout",
		},
		{
			name:     "row 9's tar without its size cap",
			workflow: mutate(t, acceptedWorkflow, auditBinaryUnpack, strings.Replace(auditBinaryUnpack, " | /usr/bin/gnuhead -c 134217728", "", 1)),
			wantIn:   "head -c",
		},
		{
			name:     "row 9's failed unpack recorded nowhere",
			workflow: mutateEvery(t, acceptedWorkflow, auditBinaryToolFailed, ""),
			wantIn:   "binary-vulnerabilities",
		},
		{
			name:     "row 11's docker export without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditRuntimeExport, strings.Replace(auditRuntimeExport, "/usr/bin/gnutimeout 4m docker export", "docker export", 1)),
			wantIn:   "docker export",
		},
		{
			name:     "row 11's docker export without its exit code check",
			workflow: mutate(t, acceptedWorkflow, auditRuntimeExport, strings.Replace(auditRuntimeExport, " || rc=$?", "", 1)),
			wantIn:   "rc=$?",
		},
		{
			name:     "row 11's timed-out start recorded nowhere",
			workflow: mutateEvery(t, acceptedWorkflow, auditRuntimeTimedOut, ""),
			wantIn:   "image-runtime",
		},
		{
			name:     "row 13's docker cp without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditHostileCopy, strings.Replace(auditHostileCopy, "/usr/bin/gnutimeout 1m docker cp", "docker cp", 1)),
			wantIn:   "docker cp",
		},
		{
			name:     "row 13's docker commit without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditHostileCommit, strings.Replace(auditHostileCommit, "/usr/bin/gnutimeout 1m docker commit", "docker commit", 1)),
			wantIn:   "docker commit",
		},
		{
			name:     "row 13's docker commit without its exit code check",
			workflow: mutate(t, acceptedWorkflow, auditHostileCommit, strings.Replace(auditHostileCommit, " || rc=$?", "", 1)),
			wantIn:   "docker commit",
		},
		{
			name:     "row 13's timed-out create recorded nowhere",
			workflow: mutateEvery(t, acceptedWorkflow, auditHostileTimedOut, ""),
			wantIn:   "hostile-inventories",
		},
		{
			// The checks job's steps add up to 354 minutes: with the job's 5 minutes
			// of set-up and post steps they stay within its 359, and a step raised by
			// 17 puts them past it.
			name:     "a checks step adding up past the job's timeout",
			workflow: mutate(t, acceptedWorkflow, "      - name: Check the image's runtime settings\n        timeout-minutes: 13\n", "      - name: Check the image's runtime settings\n        timeout-minutes: 30\n"),
			wantIn:   "timeout-minutes",
		},

		// B. A container cannot be loosened after the prefix the check pins: the
		// fuzz create is held whole through its last line, and no line outside the
		// model job gives a container an unconfined security option, an env file,
		// a cgroup namespace, a network but none, a sysctl or another user.
		{
			name:     "a flag added to the fuzz container's create past its pinned prefix",
			workflow: mutate(t, acceptedWorkflow, "--env GOTMPDIR=/scratch --env TMPDIR=/scratch --env HOME=/scratch --env FUZZ_PKG=\"${pkg}\" --env FUZZ_NAME=\"${name}\" \\\n", "--env GOTMPDIR=/scratch --env TMPDIR=/scratch --env HOME=/scratch --env FUZZ_PKG=\"${pkg}\" --env FUZZ_NAME=\"${name}\" --init \\\n"),
			wantIn:   "audit-fuzz",
		},
		{
			name:     "the staging container with an unconfined seccomp profile",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--security-opt seccomp=unconfined "),
			wantIn:   "--security-opt",
		},
		{
			name:     "the staging container with an unconfined AppArmor profile",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--security-opt apparmor=unconfined "),
			wantIn:   "--security-opt",
		},
		{
			name:     "the staging container with SELinux labels disabled",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--security-opt label=disable "),
			wantIn:   "--security-opt",
		},
		{
			name:     "the staging container with unmasked system paths",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--security-opt systempaths=unconfined "),
			wantIn:   "--security-opt",
		},
		{
			name:     "the staging container with an environment file",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--env-file \"${RUNNER_TEMP}/audit.env\" "),
			wantIn:   "--env-file",
		},
		{
			name:     "the staging container in the host's cgroup namespace",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--cgroupns host "),
			wantIn:   "--cgroupns",
		},
		{
			name:     "the staging container on another container's network",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--network container:0123456789ab "),
			wantIn:   "--network",
		},
		{
			name:     "the staging container with a sysctl",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--sysctl net.ipv4.ip_forward=1 "),
			wantIn:   "--sysctl",
		},
		{
			name:     "the staging container as root",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreate, auditHostileStagingCreate+"--user 0:0 "),
			wantIn:   "--user",
		},
		{
			name:     "a container started by docker container run",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnutimeout 4m docker export", "          docker container run --rm \"${image}@${digest}\" version\n          /usr/bin/gnutimeout 4m docker export"),
			wantIn:   "container run",
		},
		{
			name:     "a container started by docker --context run",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnutimeout 4m docker export", "          docker --context example run --rm \"${image}@${digest}\" version\n          /usr/bin/gnutimeout 4m docker export"),
			wantIn:   "--context",
		},
		{
			name:     "a shell in a container by docker exec",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnutimeout 4m docker export", "          /usr/bin/gnutimeout 60 docker exec \"${cid}\" sh -c true || rc=$?\n          /usr/bin/gnutimeout 4m docker export"),
			wantIn:   "docker exec",
		},
		{
			name:     "a shell in a container by docker container exec",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnutimeout 4m docker export", "          /usr/bin/gnutimeout 60 docker container exec \"${cid}\" sh -c true || rc=$?\n          /usr/bin/gnutimeout 4m docker export"),
			wantIn:   "container exec",
		},
		{
			// A create of its own, flagless, whose container is then started: only
			// the container a docker create made with the four flags is ever run.
			name:     "a flagless container created and then started",
			workflow: mutate(t, acceptedWorkflow, auditHostileStaging, auditHostileStaging+"          other=\"$(/usr/bin/gnutimeout 1m docker create \"${image}@${digest}\" version)\" || rc=$?\n          /usr/bin/gnutimeout 60 docker start --attach \"${other}\" > /dev/null 2>&1 || true\n"),
			wantIn:   "docker start",
		},

		// C. The hostile corpus holds regular files alone, and row 13 copies it
		// without following a link. test/architecture's
		// TestAuditHostileCorpusIsRegularFiles holds the corpus itself.
		{
			name:     "the hostile corpus copied without -P",
			workflow: mutate(t, acceptedWorkflow, auditCorpusCopy, strings.Replace(auditCorpusCopy, "/usr/bin/gnucp -P ", "/usr/bin/gnucp ", 1)),
			wantIn:   "gnucp -P",
		},

		// D. Row 15 keeps variable and secret names alone: every read that returns
		// values passes the jq filter that keeps the names.
		{
			name:     "the repository's variable names read without the filter",
			workflow: mutate(t, acceptedWorkflow, auditRepositoryVariableNames, strings.Replace(auditRepositoryVariableNames, " '[.variables[].name]'", "", 1)),
			wantIn:   "[.variables[].name]",
		},
		{
			name:     "an environment's variable names read without the filter",
			workflow: mutate(t, acceptedWorkflow, auditEnvironmentVariableNames, strings.Replace(auditEnvironmentVariableNames, " '[.variables[].name]'", "", 1)),
			wantIn:   "[.variables[].name]",
		},
		{
			name:     "the repository's secret names read without the filter",
			workflow: mutate(t, acceptedWorkflow, auditRepositorySecretNames, strings.Replace(auditRepositorySecretNames, " '[.secrets[].name]'", "", 1)),
			wantIn:   "[.secrets[].name]",
		},
		{
			name:     "an environment's secret names read without the filter",
			workflow: mutate(t, acceptedWorkflow, auditEnvironmentSecretNames, strings.Replace(auditEnvironmentSecretNames, " '[.secrets[].name]'", "", 1)),
			wantIn:   "[.secrets[].name]",
		},
		{
			name:     "read_api without its jq filter",
			workflow: mutate(t, acceptedWorkflow, auditReadAPI, strings.Replace(auditReadAPI, " --jq \"${filter}\"", "", 1)),
			wantIn:   "--jq",
		},
		{
			name:     "read_api without its filter's default",
			workflow: mutate(t, acceptedWorkflow, auditReadAPIFilter, strings.Replace(auditReadAPIFilter, " filter=\"${3:-.}\"", "", 1)),
			wantIn:   "filter",
		},

		// E. The containers that read release bytes have resource limits of their
		// own, as row 13's do.
		{
			name:     "row 11's container without its memory limit",
			workflow: mutate(t, acceptedWorkflow, auditRow11Create, strings.Replace(auditRow11Create, " --memory 512m", "", 1)),
			wantIn:   "--memory",
		},
		{
			name:     "row 11's container without its pid limit",
			workflow: mutate(t, acceptedWorkflow, auditRow11Create, strings.Replace(auditRow11Create, " --pids-limit 64", "", 1)),
			wantIn:   "--pids-limit",
		},
		{
			name:     "the fuzz container without its memory limit",
			workflow: mutate(t, acceptedWorkflow, auditRow14Create, strings.Replace(auditRow14Create, " --memory 10g", "", 1)),
			wantIn:   "--memory",
		},
		{
			name:     "the fuzz container without its pid limit",
			workflow: mutate(t, acceptedWorkflow, auditRow14Create, strings.Replace(auditRow14Create, " --pids-limit 512", "", 1)),
			wantIn:   "--pids-limit",
		},

		// F. No text of the image's reaches the public log: the tar that lists its
		// filesystem writes its own warnings to the results directory.
		{
			name:     "row 11's filesystem listing with the image's tar on the log",
			workflow: mutate(t, acceptedWorkflow, auditRuntimeExport, strings.Replace(auditRuntimeExport, " 2> \"${out}/filesystem.stderr\"", "", 1)),
			wantIn:   "filesystem.stderr",
		},

		// G. Fuzz discovery reads the Fuzz signature alone, and a target of an
		// unexpected shape is recorded, not a reason to end the step.
		{
			name:     "row 14's fuzz discovery matching a helper named Fuzzy too",
			workflow: mutate(t, acceptedWorkflow, auditFuzzDiscovery, "            { grep -oE '^func Fuzz[A-Za-z0-9_]*\\(' \"${file}\" || true; } | sed -e 's/^func //' -e 's/($//' | while IFS= read -r name; do\n"),
			wantIn:   "Fuzz[A-Z0-9_]",
		},
		{
			name:     "the fuzz target's shape guard ending the step",
			workflow: mutate(t, acceptedWorkflow, auditFuzzShapeGuard, strings.Replace(auditFuzzShapeGuard, "              continue\n", "              exit 1\n", 1)),
			wantIn:   "a target of an unexpected shape was not run",
		},
		{
			name:     "the fuzz target's shape guard without what it records",
			workflow: mutate(t, acceptedWorkflow, auditFuzzShapeGuard, strings.Replace(auditFuzzShapeGuard, "              echo \"fuzzing: a target of an unexpected shape was not run\" >> \"${results}/limits.txt\"\n", "", 1)),
			wantIn:   "a target of an unexpected shape was not run",
		},

		// H. trivy scans offline: no database, Java database, check bundle or
		// version download, and no telemetry, on both of its scans.
		{
			name:     "trivy without --skip-db-update",
			workflow: mutate(t, acceptedWorkflow, auditTrivyOffline, strings.Replace(auditTrivyOffline, " --skip-db-update", "", 1)),
			wantIn:   "--skip-db-update",
		},
		{
			name:     "trivy without --skip-java-db-update",
			workflow: mutate(t, acceptedWorkflow, auditTrivyOffline, strings.Replace(auditTrivyOffline, " --skip-java-db-update", "", 1)),
			wantIn:   "--skip-java-db-update",
		},
		{
			name:     "trivy without --skip-check-update",
			workflow: mutate(t, acceptedWorkflow, auditTrivyImage, strings.Replace(auditTrivyImage, " --skip-check-update", "", 1)),
			wantIn:   "--skip-check-update",
		},
		{
			name:     "trivy offline array without --skip-version-check",
			workflow: mutate(t, acceptedWorkflow, auditTrivyOffline, strings.Replace(auditTrivyOffline, " --skip-version-check", "", 1)),
			wantIn:   "--skip-version-check",
		},
		{
			name:     "trivy without --offline-scan",
			workflow: mutate(t, acceptedWorkflow, auditTrivyOffline, strings.Replace(auditTrivyOffline, " --offline-scan", "", 1)),
			wantIn:   "--offline-scan",
		},
		{
			name:     "trivy without --disable-telemetry",
			workflow: mutate(t, acceptedWorkflow, auditTrivyOffline, strings.Replace(auditTrivyOffline, " --disable-telemetry", "", 1)),
			wantIn:   "--disable-telemetry",
		},

		// Round E's first part: a verification that fails is a finding about the
		// release, not a check that did not run. Row 7's five verifications record
		// rc 1 as release-integrity verification-failed in the results, and a timeout
		// or any other failure in the limits.
		{
			name:     "row 7's checksum mismatch recorded as tool-failed",
			workflow: mutate(t, acceptedWorkflow, auditChecksumOutcome, auditWithoutFinding(auditChecksumOutcome)),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 7's refused release-file attestation without its verification-failed record",
			workflow: mutate(t, acceptedWorkflow, auditReleaseFileOutcome, auditWithoutFinding(auditReleaseFileOutcome)),
			wantIn:   "without its outcome branch",
		},
		{
			// Round K's B1: a verification's timeout is the part's own limits line,
			// never the whole check recorded as one that did not run.
			name:     "row 7's SBOM attestation's timeout recorded as the whole check not running",
			workflow: mutate(t, acceptedWorkflow, auditSBOMOutcome, strings.Replace(auditSBOMOutcome, "              echo \"release-integrity: the SBOM's attestation timed out after 3 minutes\"", "              echo \"release-integrity timed-out\" >> \"${results}/not-run.txt\"\n              echo \"release-integrity: the SBOM's attestation timed out after 3 minutes\"", 1)),
			wantIn:   "in not-run.txt after a part ran",
		},
		{
			name:     "row 7's refused image signature without its verification-failed record",
			workflow: mutate(t, acceptedWorkflow, auditSignatureOutcome, auditWithoutFinding(auditSignatureOutcome)),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 7's refused attestation signature without its verification-failed record",
			workflow: mutate(t, acceptedWorkflow, auditAttestedSigOutcome, auditWithoutFinding(auditAttestedSigOutcome)),
			wantIn:   "without its outcome branch",
		},

		// Round E's second part: no step's own timeouts reach its
		// timeout-minutes. Row 7's bound is the larger of the 11 minutes of timeouts
		// before its loop and that loop's 20-minute budget plus one iteration's 2,
		// plus the 18 minutes after the loop: 40 of its 50. Row 8's three timeouts
		// add up to 14 of its 15.
		{
			name:     "row 7's download timeout raised past its step's time-outs",
			workflow: mutate(t, acceptedWorkflow, "/usr/bin/gnutimeout 5m gh release download", "/usr/bin/gnutimeout 30m gh release download"),
			wantIn:   "past its timeout-minutes",
		},
		{
			name: "row 8's image inspect timeout raised past its step's time-outs",
			workflow: mutate(t, acceptedWorkflow, "            /usr/bin/gnutimeout 2m docker image inspect \"${image}@${digest}\" > \"${out}/inspect.json\"",
				"            /usr/bin/gnutimeout 6m docker image inspect \"${image}@${digest}\" > \"${out}/inspect.json\""),
			wantIn: "past its timeout-minutes",
		},
		{
			name:     "row 8's time-out lowered below its timeouts",
			workflow: mutate(t, acceptedWorkflow, "      - name: Pull the image anonymously by digest\n        timeout-minutes: 15\n", "      - name: Pull the image anonymously by digest\n        timeout-minutes: 13\n"),
			wantIn:   "past its timeout-minutes",
		},

		// Round E's third part: every step that can fail with one of PRD #175's
		// causes ends with an ::error naming the cause's kind and the runbook step
		// that fixes it, and no secret and no finding's detail.
		{
			name:     "no error line when the runner could not be hardened",
			workflow: mutate(t, acceptedWorkflow, auditHardeningError, ""),
			wantIn:   "Audit model::the runner could not be hardened",
		},
		{
			// An expired or revoked token, the usage limit, a failed preflight and
			// a managed-settings path read alike here: the launcher's line is a
			// constant class, so only a real run tells them apart.
			name:     "no error line when the audit did not run",
			workflow: mutate(t, acceptedWorkflow, auditRunError, ""),
			wantIn:   "Audit model::the audit did not run",
		},
		{
			name:     "no error line on the model job's unexpected artifact",
			workflow: mutate(t, acceptedWorkflow, auditModelArtifactError, ""),
			wantIn:   "Audit model::the run's artifacts are unexpected",
		},
		{
			name:     "no error line on the publish job's unexpected artifact",
			workflow: mutate(t, acceptedWorkflow, auditPublishArtifactError, ""),
			wantIn:   "Audit publish::the run's artifacts are unexpected",
		},
		{
			name:     "no error line on a refused publish",
			workflow: mutate(t, acceptedWorkflow, auditPublishError, ""),
			wantIn:   "Audit publish::the publish was refused",
		},

		// Round F's first part: every tool run of the checks job is under a
		// timeout of its own, with its exit recorded. Rows 6 to 15 already were,
		// and rows 3 to 5 - govulncheck, osv-scanner, gitleaks, zizmor and
		// actionlint - now are too: a tool that hangs is the check that timed out,
		// recorded "not run" in the results, never the end of the step and of the
		// run's report. A case takes the timeout out of one run of one row.
		{
			name:     "row 3's govulncheck without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditGovulncheckRun, strings.Replace(auditGovulncheckRun, "/usr/bin/gnutimeout 8m ", "", 1)),
			wantIn:   "govulncheck",
		},
		{
			name:     "row 4's osv-scanner without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditOSVScanRun, strings.Replace(auditOSVScanRun, "/usr/bin/gnutimeout 8m ", "", 1)),
			wantIn:   "osv-scanner",
		},
		{
			name:     "row 5's gitleaks without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditGitleaksRun, strings.Replace(auditGitleaksRun, "/usr/bin/gnutimeout 15m ", "", 1)),
			wantIn:   "gitleaks",
		},
		{
			name:     "row 5's zizmor without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditZizmorRun, strings.Replace(auditZizmorRun, "/usr/bin/gnutimeout 4m ", "", 1)),
			wantIn:   "zizmor",
		},
		{
			name:     "row 5's actionlint without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditActionlint, strings.Replace(auditActionlint, "/usr/bin/gnutimeout 5m ", "", 1)),
			wantIn:   "actionlint",
		},

		// Round G: rows 3 to 5's exit codes, read as the pinned tools' sources
		// write them. A branch that reads a tool's error as a finding records a
		// check that ran when none did, and one that reads a finding as an error
		// loses what the tool found. gitleaks is told --exit-code 2 because its
		// own default, 1, is an error's exit too: without the flag an error that
		// wrote no report reads as clean. zizmor exits by the highest finding's
		// severity, 11 to 14, and 1 on an error. govulncheck exits 0 with
		// -format json whatever it finds (only its text handler exits 3), so
		// every non-zero exit of it is the tool that failed.
		{
			name:     "row 5's gitleaks without --exit-code 2",
			workflow: mutate(t, acceptedWorkflow, auditGitleaksRun, strings.Replace(auditGitleaksRun, " --exit-code 2", "", 1)),
			wantIn:   "gitleaks",
		},
		{
			name:     "row 5's gitleaks reading an error as a leak",
			workflow: mutate(t, acceptedWorkflow, auditGitleaksOutcome, strings.Replace(auditGitleaksOutcome, `[ "${rc}" -ne 2 ]`, `[ "${rc}" -ne 1 ]`, 1)),
			wantIn:   "gitleaks",
		},
		{
			name:     "row 5's zizmor reading an error as a finding",
			workflow: mutate(t, acceptedWorkflow, auditZizmorOutcome, strings.Replace(auditZizmorOutcome, `{ [ "${rc}" -lt 11 ] || [ "${rc}" -gt 14 ]; }`, `[ "${rc}" -ne 1 ]`, 1)),
			wantIn:   "zizmor",
		},
		{
			name:     "row 3's govulncheck excusing exit 3",
			workflow: mutate(t, acceptedWorkflow, auditGovulncheckOutcome, strings.Replace(auditGovulncheckOutcome, `elif [ "${rc}" -ne 0 ]; then`, `elif [ "${rc}" -ne 0 ] && [ "${rc}" -ne 3 ]; then`, 1)),
			wantIn:   "govulncheck",
		},

		// Round F's second part: the model job's install step names the runbook
		// step a CLI that does not install is recovered by. The shared script's own
		// two ::error lines name none, so the workflow holds the branch whole: the
		// echo, the exit 1 and the fi, each on a line of its own.
		{
			name:     "the CLI install without its guard",
			workflow: mutate(t, acceptedWorkflow, auditInstallGuard, auditInstallCall),
			wantIn:   "the Claude Code CLI did not install",
		},
		{
			name:     "the CLI install guard without its exit 1",
			workflow: mutate(t, acceptedWorkflow, auditInstallGuard, strings.Replace(auditInstallGuard, "            exit 1\n", "", 1)),
			wantIn:   "the Claude Code CLI did not install",
		},
		{
			name:     "the CLI install guard's branch run together onto the echo's line",
			workflow: mutate(t, acceptedWorkflow, auditInstallGuard, joinedBranch(auditInstallGuard)),
			wantIn:   "the Claude Code CLI did not install",
		},

		// Round I: the reviewer's and the auditor's findings on PR 5c, each case
		// changing one of them back. A refusal the tool reports with an exit code
		// that the branch does not read is a finding lost to "tool-failed"; a loop
		// without a budget, and a docker command without a timeout, is a step that
		// its own timeout ends, the encrypt step with it; a check that did not run
		// is recorded in not-run.txt, never left silent; and no content the release
		// or the API answers with may end the step.
		{
			name:     "row 7's cosign verify reading a refused signature as tool-failed",
			workflow: mutate(t, acceptedWorkflow, auditSignatureFinding, auditSignatureFindingBefore),
			wantIn:   `runs "/usr/bin/gnutimeout 3m cosign verify`,
		},
		{
			name:     "row 9's binary-vulnerabilities loop without its budget",
			workflow: mutate(t, acceptedWorkflow, auditBinaryLoopBudget, ""),
			wantIn:   "no loop budget",
		},
		{
			// M1's rule holds every loop that runs a command under a timeout, in any
			// step: a retried pull with no budget is a loop the step's timeout ends.
			name: "row 8's pull retried in a loop with a timeout but no budget",
			workflow: mutate(t, acceptedWorkflow, auditRow8Pull, "          rc=0\n"+
				"          for attempt in 1 2 3; do\n"+
				"            timeout 8m docker pull --platform linux/amd64 \"${image}@${digest}\" > \"${out}/pull.stdout\" 2> \"${out}/pull.stderr\" || rc=$?\n"+
				"            [ \"${rc}\" -eq 0 ] && break\n"+
				"          done\n"+
				"          echo \"${rc}\" > \"${out}/pull.exit\"\n"),
			wantIn: "no loop budget",
		},
		{
			name:     "row 14's staging extraction without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTree, strings.Replace(auditFuzzTree, "/usr/bin/gnutimeout 2m tar", "tar", 1)),
			wantIn:   "runs tar without its timeout",
		},
		{
			name:     "row 14's staging copy without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStagingCopy, strings.Replace(auditFuzzStagingCopy, "/usr/bin/gnutimeout 2m docker cp", "docker cp", 1)),
			wantIn:   "runs docker cp without its timeout",
		},
		{
			name:     "row 14's staging copy without its exit code check",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStagingCopy, strings.Replace(auditFuzzStagingCopy, " || rc=$?", "", 1)),
			wantIn:   "runs docker cp without || rc=$?",
		},
		{
			name:     "row 14's fuzz loop without its budget",
			workflow: mutate(t, acceptedWorkflow, fuzzGate, ""),
			wantIn:   "no loop budget",
		},
		{
			// Issue #1016: a reserve short of the round's 360 seconds of
			// timeouts and the image's removal leaves one second of margin
			// under the step's 45 minutes, short of the 60 seconds round 2
			// requires.
			name:     "row 14's time gate reserving too little",
			workflow: mutate(t, acceptedWorkflow, fuzzGate, strings.Replace(fuzzGate, "secs + 480", "secs + 420", 1)),
			wantIn:   "timeout-minutes of 45",
		},
		{
			// Without the 1, the gate's sum reaches the step's timeout itself.
			name:     "row 14's time gate without SECONDS' second",
			workflow: mutate(t, acceptedWorkflow, fuzzGate, strings.Replace(fuzzGate, "SECONDS + 1 + secs", "SECONDS + secs", 1)),
			wantIn:   "no loop budget",
		},
		{
			name:     "row 14's time gate past the step's timeout",
			workflow: auditFuzzGateAtLimit(t, acceptedWorkflow, 2760),
			wantIn:   "is past its timeout-minutes of 45",
		},
		{
			// Round 2 of issue #1016 (auditor L1): a gate at the old 2700
			// threshold leaves only one second of margin under the step's 45
			// minutes, so the fit check refuses it. Today's fixture holds that
			// old gate, so the mutation leaves the fixture alone until the
			// workflow moves to 2640.
			name:     "row 14's time gate at the old 2700 threshold leaves under 60 seconds of margin",
			workflow: auditFuzzGateAtLimit(t, acceptedWorkflow, 2700),
			wantIn:   "timeout-minutes of 45",
		},
		{
			name:     "row 14's time gate without its continue",
			workflow: mutate(t, acceptedWorkflow, fuzzGate, strings.Replace(fuzzGate, "              continue\n", "", 1)),
			wantIn:   "no loop budget",
		},
		{
			name:     "row 14's start timeout of a variable the gate does not name",
			workflow: mutate(t, acceptedWorkflow, `timeout -s KILL "$((secs + 120))s" docker start`, `timeout -s KILL "$((share_secs + 120))s" docker start`),
			wantIn:   "names share_secs, not its time gate's secs",
		},
		{
			name:     "row 14's planned seconds set again past the gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate, fuzzGate+"            secs=$((secs * 2))\n"),
			wantIn:   "sets secs past its time gate",
		},
		{
			name: "row 14's planned seconds read again past the gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				fuzzGate+"            read -r secs < \"${out}/plan.txt\"\n"),
			wantIn: "sets secs past its time gate",
		},
		{
			name: "row 14's planned seconds arithmetic-assigned past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            (( secs = 9999 ))\n"+auditFuzzLoopNext),
			wantIn: "past its time gate",
		},
		{
			name: "row 14's planned seconds let-assigned past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            let \"secs = 9999\"\n"+auditFuzzLoopNext),
			wantIn: "past its time gate",
		},
		{
			name: "row 14's planned seconds loop-variable past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            for secs in 1 2; do :; done\n"+auditFuzzLoopNext),
			wantIn: "runs the loop",
		},
		{
			name: "row 14's planned seconds eval-assigned past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            eval 'secs=9999'\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "eval"},
		},
		{
			name: "row 14's planned seconds printf-v-assigned past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            printf -v secs '%s' 9999\n"+auditFuzzLoopNext),
			wantIn: "past its time gate",
		},
		{
			name: "row 14's planned seconds read past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            read -r secs < /dev/null\n"+auditFuzzLoopNext),
			wantIn: "past its time gate",
		},
		{
			name: "row 14's planned seconds declare-assigned past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            declare secs=9999\n"+auditFuzzLoopNext),
			wantIn: "past its time gate",
		},
		{
			name: "row 14's SECONDS reset past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            SECONDS=0\n"+auditFuzzLoopNext),
			wantIn: "past its time gate",
		},
		{
			name: "row 14's SECONDS reset in the loop body before the gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            SECONDS=0\n"+fuzzGate),
			wantIn: "names SECONDS",
		},
		{
			name: "row 14's SECONDS reset in the step before the plan loop",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          SECONDS=0\n          while read -r action secs pkg name; do\n"),
			wantIn: "names SECONDS",
		},
		{
			name: "row 14's SECONDS shifted before the gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            SECONDS=$((SECONDS - 600))\n"+fuzzGate),
			wantIn: "names SECONDS",
		},
		{
			name: "row 14's planned seconds overwritten in the loop body before the gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            secs=9999\n"+fuzzGate),
			wantIn: "before its time gate",
		},
		{
			name: "row 14's planned seconds arithmetic-assigned before the gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            (( secs = 9999 ))\n"+fuzzGate),
			wantIn: "before its time gate",
		},
		{
			// Round 4 of issue #1016 (the reviewer's F1): bash removes a
			// backslash-newline outright, so the two lines run as SECONDS=0
			// while the joined logical line reads SECONDS=0.
			name: "row 14's SECONDS reset past the gate through a line continuation",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            SECO\\\n          NDS=0\n"+auditFuzzLoopNext),
			wantIn: "names SECONDS",
		},
		{
			name: "row 14's SECONDS reset before the gate through a line continuation",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            SECO\\\n          NDS=0\n"+fuzzGate),
			wantIn: "names SECONDS",
		},
		{
			name: "row 14's planned seconds set past the gate through a line continuation",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            se\\\n          cs=9999\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "secs"},
		},
		{
			name: "row 14's planned seconds set before the gate through a line continuation",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            se\\\n          cs=9999\n"+fuzzGate),
			wantAll: []string{"time gate", "secs"},
		},
		{
			// Round 4 of issue #1016 (the reviewer's F2): a function the step
			// defines can write the gate's variable, and a call to it passing
			// the gate leaves no spelling of the variable in the loop body.
			name: "row 14's step-defined function writing the gate's seconds, called past the gate",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen() {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            widen\n"+auditFuzzLoopNext),
			wantIn: "widen",
		},
		{
			name: "row 14's step-defined function writing the gate's seconds, defined before the loop and called before the gate",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen() {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				fuzzGate,
				"            widen\n"+fuzzGate),
			wantIn: "widen",
		},
		{
			// Round 5 of issue #1016 (the reviewer's A): the local exemption
			// accepted a write before the local line, which in bash sets the
			// loop's secs.
			name: "row 14's step-defined function writing the gate's seconds before declaring it local",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen() {\n            secs=9000\n            local secs\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            widen\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "widen"},
		},
		{
			// Round 5 of issue #1016 (the reviewer's B): the local exemption
			// accepted a local line in a nested function alone.
			name: "row 14's step-defined function whose nested function declares the gate's seconds local",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          outer() {\n            inner() {\n              local secs\n            }\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            outer\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "outer"},
		},
		{
			// Round 5 of issue #1016 (the reviewer's C): a mis-indented
			// closing brace let the local exemption cover the next function.
			name: "row 14's step-defined function closed by a mis-indented brace",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen() {\n            local secs\n           }\n          hammer() {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            hammer\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "hammer"},
		},
		{
			// Round 5 of issue #1016 (the reviewer's D): the local exemption
			// accepted a local line in an untaken branch.
			name: "row 14's step-defined function declaring the gate's seconds local only in an untaken branch",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen() {\n            if false; then\n              local secs\n            fi\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            widen\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "widen"},
		},
		{
			// Round 5 of issue #1016 (the reviewer's E): the local exemption
			// on one function covered a nested function it defines.
			name: "row 14's step-defined nested function writing the gate's seconds, called past the gate",
			workflow: mutate(t, mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          mk() {\n            local secs\n            grow() {\n              secs=9000\n            }\n          }\n          fuzz_plan() {\n"),
				"          while read -r action secs pkg name; do\n",
				"          mk\n          while read -r action secs pkg name; do\n"),
				auditFuzzLoopNext,
				"            grow\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "grow"},
		},
		{
			// Round 5 of issue #1016: the gated loop's body calls no function
			// the step defines, even one that writes nothing.
			name: "row 14's step-defined function that writes nothing, called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            note\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "note"},
		},
		{
			// Round 5 of issue #1016: fuzz_plan is exempted by name alone, and
			// not while its body defines a nested function.
			name: "row 14's fuzz_plan with a nested function definition in its body",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            helper() {\n              echo hi\n            }\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			// Round 5 of issue #1016: fuzz_plan is exempted only while its first
			// body line is its local line naming secs.
			name: "row 14's fuzz_plan with its local line below a line naming the gate's seconds",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"            local run=\"${1:-}\" n m secs offset i\n",
				""),
				"            secs=$((1500 / m))\n",
				"            secs=$((1500 / m))\n            local run=\"${1:-}\" n m secs offset i\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},

		// Round 6 of issue #1016 (the reviewer's and auditor's findings): the
		// start is bounded with timeout -s KILL, since docker start has no
		// --sig-proxy flag; a call of a step function attached to a redirection,
		// quoted or escaped is still a call; a function name bash accepts with a
		// hyphen is a function; a trap runs step functions after the gate; and a
		// declare, typeset or local -g in fuzz_plan's exempt body writes past the
		// gate. A run the gate stopped every target of is recorded timed-out.
		{
			// A message that only quotes the start line in another rule's refusal
			// names sig-proxy too, so the case wants a message that says the flag
			// is no flag of docker start and is none of those other refusals.
			name: "row 14's docker start with --sig-proxy=false",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStart,
				`timeout -s KILL "$((secs + 120))s" docker start --sig-proxy=false --attach "${cid}"`),
			wantAll: []string{"--sig-proxy", "flag"},
			wantNot: []string{"duration is no whole number", "runs docker start without its timeout", "runs no timeout"},
		},
		{
			name: "row 14's docker start with a bare --sig-proxy",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStart,
				`timeout -s KILL "$((secs + 120))s" docker start --sig-proxy --attach "${cid}"`),
			wantAll: []string{"--sig-proxy", "flag"},
			wantNot: []string{"duration is no whole number", "runs docker start without its timeout", "runs no timeout"},
		},
		{
			name: "row 14's docker start timeout without -s KILL",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStart,
				`timeout "$((secs + 120))s" docker start --attach "${cid}"`),
			wantAll: []string{"KILL"},
		},
		{
			name: "row 14's step-defined function called with its output redirected inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            note>/dev/null\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "note"},
		},
		{
			name: "row 14's step-defined function called with its input redirected inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            note</dev/null\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "note"},
		},
		{
			name: "row 14's step-defined function called single-quoted inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            'note'\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "note"},
		},
		{
			name: "row 14's step-defined function called double-quoted inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            \"note\"\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "note"},
		},
		{
			name: "row 14's step-defined function called escaped inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            \\note\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "note"},
		},
		{
			name: "row 14's fuzz_plan with a nested hyphenated function definition in its body",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            helper-x() { secs=9000; }\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's hyphenated step function writing the gate's seconds, called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          helper-x() {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            helper-x\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "helper-x"},
		},
		{
			name: "row 14's step-defined function in function form, called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          function widen {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            widen\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "widen"},
		},
		{
			name: "row 14's step-defined function with a spaced parenthesis form, called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen () {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            widen\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "widen"},
		},
		{
			name: "row 14's one-line step-defined function called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          widen() { secs=9000; }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            widen\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "widen"},
		},
		{
			name: "row 14's trap running fuzz_plan before the gated loop",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          trap fuzz_plan DEBUG\n          while read -r action secs pkg name; do\n"),
			wantAll: []string{"time gate", "trap"},
		},
		{
			name: "row 14's trap running a step-defined function before the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          note() {\n            echo hi\n          }\n          fuzz_plan() {\n"),
				"          while read -r action secs pkg name; do\n",
				"          trap 'note' RETURN\n          while read -r action secs pkg name; do\n"),
			wantAll: []string{"time gate", "trap"},
		},
		{
			name: "row 14's fuzz_plan declaring the gate's seconds global",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            declare -g secs=99999\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's fuzz_plan declaring the gate's seconds with a flag group containing g",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            declare -gi secs=99999\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's fuzz_plan typesetting the gate's seconds global",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            typeset -g secs=99999\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's fuzz_plan declaring the gate's seconds local and global",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            local -g secs=99999\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's gate branch not marking the run gated out",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				strings.Replace(fuzzGate, "              gated_out=1\n", "", 1)),
			wantAll: []string{"time gate", "gated_out"},
		},
		{
			name: "row 14's gate-stopped run recorded as tool-failed",
			workflow: mutate(t, acceptedWorkflow, auditFuzzEndRecord,
				strings.Replace(auditFuzzEndRecord, "fuzzing timed-out", "fuzzing tool-failed", 1)),
			wantAll: []string{"time gate", "timed-out"},
		},

		// Round 7 of issue #1016: the gated step fails closed on whole syntax
		// classes rather than enumerating spellings - any trap, eval, source or
		// dot command anywhere in the step, any function definition of any name,
		// a definition or a global declaration inside fuzz_plan's exempt body,
		// and a loop header other than the shipped one. Row 14 also tells a
		// timeout that kills the CLI (rc 137 past the elapsed time) from an OOM
		// kill, records docker's own start failure (rc 125) as a tool failure
		// that is no run, records timed-out only when no tool failed, and runs
		// no target when the plan failed.
		{
			name: "row 14's trap setting the gate's seconds in fuzz_plan's body",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            trap 'secs=9000' DEBUG\n"),
			wantAll: []string{"time gate", "trap"},
		},
		{
			name: "row 14's escaped trap in fuzz_plan's body",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            \\trap 'secs=9000' DEBUG\n"),
			wantAll: []string{"time gate", "trap"},
		},
		{
			name: "row 14's quoted trap in fuzz_plan's body",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            'trap' 'secs=9000' DEBUG\n"),
			wantAll: []string{"time gate", "trap"},
		},
		{
			name: "row 14's fuzz_plan evaluating a command in its body",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            eval 'secs=9000'\n"),
			wantAll: []string{"time gate", "eval"},
		},
		{
			name: "row 14's source command before the gated loop",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          source ./x.sh\n          while read -r action secs pkg name; do\n"),
			wantAll: []string{"time gate", "source"},
		},
		{
			name: "row 14's dot command before the gated loop",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          . ./x.sh\n          while read -r action secs pkg name; do\n"),
			wantAll: []string{"time gate", "dot"},
		},
		{
			name: "row 14's fuzz_plan defining a percent-named function called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            helper%() { secs=9000; }\n"),
				auditFuzzLoopNext,
				"            helper%\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's slash-named step function called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"          fuzz_plan() {\n",
				"          helper/() {\n            secs=9000\n          }\n          fuzz_plan() {\n"),
				auditFuzzLoopNext,
				"            helper/\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "helper/"},
		},
		{
			name: "row 14's fuzz_plan evaluating a function definition, its function called inside the gated loop",
			workflow: mutate(t, mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            eval 'note() { secs=9000; }'\n"),
				auditFuzzLoopNext,
				"            note\n"+auditFuzzLoopNext),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's fuzz_plan escaping a global declare",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            \\declare -g secs=9000\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's fuzz_plan quoting a global declare",
			workflow: mutate(t, acceptedWorkflow,
				"            local -a targets=()\n",
				"            local -a targets=()\n            'declare' -g secs=9000\n"),
			wantAll: []string{"time gate", "fuzz_plan"},
		},
		{
			name: "row 14's gated loop header holding a trap before do",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          while read -r action secs pkg name; trap 'secs=9000' DEBUG; do\n"),
			wantAll: []string{"time gate", "loop header"},
		},
		{
			name: "row 14's gated loop header reading another variable list",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          while read -r action secs pkg name extra; do\n"),
			wantAll: []string{"time gate", "loop header"},
		},
		{
			name: "row 14's hyphenated checks-step function with a timeout and no budget",
			workflow: mutate(t, acceptedWorkflow,
				"          n=0\n          ran_targets=\"\"\n",
				"          slow-down() {\n            timeout 1m true\n          }\n          n=0\n          ran_targets=\"\"\n"),
			wantAll: []string{"no function budget", "slow-down"},
		},
		{
			name:     "row 14's start timeout branch reading only rc 124",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStartTimeout, auditFuzzStartTimeout124),
			wantAll:  []string{"137", "t0"},
		},
		{
			name: "row 14's target state inspect without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStateInspect,
				strings.Replace(auditFuzzStateInspect, "/usr/bin/gnutimeout 1m docker inspect", "docker inspect", 1)),
			wantIn: "runs docker inspect without its timeout",
		},
		{
			name: "row 14's never-started target reading only an empty state",
			workflow: mutate(t, acceptedWorkflow,
				`if [ "${started}" = "0001-01-01T00:00:00Z" ]; then`,
				`if [ -z "${started}" ]; then`),
			wantAll: []string{"verbatim", "0001-01-01T00:00:00Z", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's target killed for memory still labelled a timeout",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStartTimeout,
				strings.Replace(auditFuzzStartTimeout, `[ "${oom}" != "true" ] && `, "", 1)),
			wantAll: []string{"verbatim", "oom", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's target killed for memory recorded as timed out",
			workflow: mutate(t, acceptedWorkflow,
				`echo "fuzzing: ${pkg} ${name} was killed for memory" >> "${results}/limits.txt"`,
				`echo "fuzzing: ${pkg} ${name} timed out" >> "${results}/limits.txt"`),
			wantAll: []string{"verbatim", "was killed for memory", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's never-started target without its docker start failed limits line",
			workflow: mutate(t, acceptedWorkflow, auditFuzzNeverStarted,
				strings.Replace(auditFuzzNeverStarted,
					"              echo \"fuzzing: ${pkg} ${name}: docker start failed with exit ${rc}\" >> \"${results}/limits.txt\"\n", "", 1)),
			wantAll: []string{"docker start failed", "limits line"},
		},
		{
			name:     "row 14's failed target create not marking the tool failed",
			workflow: mutate(t, acceptedWorkflow, auditFuzzCreateGuard, auditFuzzCreateGuardNoFlag),
			wantAll:  []string{"create", "tool_failed"},
		},
		{
			name: "row 14's gate-stopped run recorded timed-out after a tool failure",
			workflow: mutate(t, acceptedWorkflow, auditFuzzEndRecord,
				strings.Replace(auditFuzzEndRecord, `if [ "${gated_out}" -eq 1 ] && [ "${tool_failed}" -eq 0 ]; then`, `if [ "${gated_out}" -eq 1 ]; then`, 1)),
			wantAll: []string{"gated_out", "tool_failed"},
		},
		{
			name: "row 14's tool failure flag not cleared before the target loop",
			workflow: mutate(t, acceptedWorkflow,
				"          gated_out=0\n          tool_failed=0\n",
				"          gated_out=0\n"),
			wantAll: []string{"tool_failed", "before the target loop"},
		},
		{
			name:     "row 14's failed plan leaving the plan file to the target loop",
			workflow: mutate(t, acceptedWorkflow, auditFuzzPlanFailed, auditFuzzPlanFailedNoEmpty),
			wantAll:  []string{"plan.txt", "loop"},
		},

		// Round 8 of issue #1016: the fuzz step's whole script is pinned verbatim,
		// so bash spellings the textual gate cannot see are refused, and a comment
		// line, dropped before the comparison, is accepted; a word() inside a
		// string is refused with a message saying the name may come from a string.
		{
			name: "row 14's quote-split secs printf -v past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            printf -v 's''ecs' '%s' 9000\n"+auditFuzzLoopNext),
			wantAll: []string{"verbatim", "printf -v 's''ecs' '%s' 9000", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's quote-split SECONDS printf -v before the loop",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          printf -v 'SEC''ONDS' '%s' 0\n          while read -r action secs pkg name; do\n"),
			wantAll: []string{"verbatim", "printf -v 'SEC''ONDS' '%s' 0", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's redirected quote-split eval of SECONDS past the gate",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            >/dev/null eval 'SECO''NDS=0'\n"+auditFuzzLoopNext),
			wantAll: []string{"verbatim", ">/dev/null eval 'SECO''NDS=0'", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's quote-split nameref to SECONDS before the loop",
			workflow: mutate(t, acceptedWorkflow,
				"          while read -r action secs pkg name; do\n",
				"          declare -n n='SEC''ONDS'\n          while read -r action secs pkg name; do\n"),
			wantAll: []string{"verbatim", "declare -n n='SEC''ONDS'", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's quote-split arithmetically expanded SECONDS reset before the loop",
			workflow: func() string {
				doc := mutate(t, acceptedWorkflow,
					"          while read -r action secs pkg name; do\n",
					"          reset='SEC''ONDS=0'\n          while read -r action secs pkg name; do\n")
				return mutate(t, doc, auditFuzzLoopNext,
					"            : \"$((reset))\"\n"+auditFuzzLoopNext)
			}(),
			wantAll: []string{"verbatim", "reset='SEC''ONDS=0'", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},
		{
			name: "row 14's fuzz step with two spaces inside one line",
			workflow: mutate(t, acceptedWorkflow,
				`timeout -s KILL "$((secs + 120))s" docker start --attach`,
				`timeout  -s KILL "$((secs + 120))s" docker start --attach`),
			wantAll: []string{"verbatim", "timeout  -s KILL", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml"},
		},

		// Round 9 of issue #1016: the environment around the verbatim pin is closed
		// too - the step's env: names, the shell-startup names in every env:, and the
		// job's GITHUB_ENV and GITHUB_PATH - and a blank line after a line
		// continuation is refused, in the fuzz step and in any other step, while the
		// verbatim message names its pin, its fixtures and the differing column of a
		// long line.
		{
			name: "row 14's env: adding SECONDS",
			workflow: mutate(t, acceptedWorkflow,
				"          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n",
				"          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n          SECONDS: \"-100000\"\n"),
			wantAll: []string{"SECONDS"},
		},
		{
			name: "row 14's env: adding BASH_ENV",
			workflow: mutate(t, acceptedWorkflow,
				"          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n",
				"          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n          BASH_ENV: /tmp/x\n"),
			wantAll: []string{"BASH_ENV"},
		},
		{
			name: "row 14's env: adding TMPDIR beyond its three names",
			workflow: mutate(t, acceptedWorkflow,
				"          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n",
				"          GOFLAGS: -mod=readonly\n          GOPROXY: \"off\"\n          TMPDIR: \"${RUNNER_TEMP}\"\n"),
			wantAll: []string{"TMPDIR", "want only GOFLAGS, GOPROXY, GO_IMAGE"},
		},
		{
			name: "another step's env: adding BASH_ENV",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Record the audited commit and the latest release tag\n        timeout-minutes: 5\n        env:\n",
				"      - name: Record the audited commit and the latest release tag\n        timeout-minutes: 5\n        env:\n          BASH_ENV: /tmp/x\n"),
			wantAll: []string{"BASH_ENV", "shell"},
		},
		{
			name:     "the checks job's env: adding BASH_ENV",
			workflow: mutate(t, acceptedWorkflow, auditChecksJobHead, auditChecksJobHead+"    env:\n      BASH_ENV: /tmp/x\n"),
			wantAll:  []string{"BASH_ENV", "shell"},
		},
		{
			name: "the workflow's top-level env: adding BASH_ENV",
			workflow: mutate(t, acceptedWorkflow, "name: Scheduled security audit\n",
				"name: Scheduled security audit\nenv:\n  BASH_ENV: /tmp/x\n"),
			wantAll: []string{"BASH_ENV", "shell"},
		},
		{
			name:     "a checks step's env: adding IFS",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          IFS: \":\"\n"),
			wantAll:  []string{"IFS", "shell"},
		},
		{
			name:     "a checks step's env: adding BASH_FUNC_timeout%%",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          BASH_FUNC_timeout%%: \"() { /bin/true; }\"\n"),
			wantAll:  []string{"BASH_FUNC_timeout%%", "shell"},
		},
		{
			name:     "a checks step's env: adding ENV",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          ENV: /tmp/x\n"),
			wantAll:  []string{"ENV", "shell"},
		},
		{
			name:     "a checks step's env: adding SHELLOPTS",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          SHELLOPTS: \"xtrace\"\n"),
			wantAll:  []string{"SHELLOPTS", "shell"},
		},
		{
			name:     "a checks step's env: adding BASHOPTS",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          BASHOPTS: \"nullglob\"\n"),
			wantAll:  []string{"BASHOPTS", "shell"},
		},
		{
			name:     "a checks step's env: adding PROMPT_COMMAND",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          PROMPT_COMMAND: \"true\"\n"),
			wantAll:  []string{"PROMPT_COMMAND", "shell"},
		},
		{
			name:     "a checks step's env: adding PS4",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesStepHead, auditGoModulesStepHead+"        env:\n          PS4: \"x\"\n"),
			wantAll:  []string{"PS4", "shell"},
		},
		{
			name: "the checks job's Download the Go modules step appending SECONDS to GITHUB_ENV",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          echo \"SECONDS=-100000\" >> \"${GITHUB_ENV}\"\n"),
			wantAll: []string{"GITHUB_ENV"},
		},
		{
			name: "the checks job's Download the Go modules step appending BASH_ENV to GITHUB_ENV",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          echo \"BASH_ENV=${RUNNER_TEMP}/x.sh\" >> \"${GITHUB_ENV}\"\n"),
			wantAll: []string{"GITHUB_ENV"},
		},
		{
			name: "the checks job's Download the Go modules step appending to GITHUB_PATH",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          echo \"${RUNNER_TEMP}/bin\" >> \"${GITHUB_PATH}\"\n"),
			wantAll: []string{"GITHUB_PATH"},
		},
		// Round 10 of issue #1016: the checks job's runner-file writes and the
		// pinned tools directory are narrowed to the exact lines and names it
		// uses today.
		{
			name: "the checks job's Download the Go modules step reading the runner's file commands",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          f=\"$(ls \"${RUNNER_TEMP}\"/_runner_file_commands/set_env_* | head -n 1)\"\n"+
					"          echo \"SECONDS=-100000\" >> \"${f}\"\n"),
			wantAll: []string{"_runner_file_commands"},
		},
		{
			name: "the checks job's Download the Go modules step naming GITHUB_ENV through an indirect expansion",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          v=GITHUB_\n"+
					"          v=\"${v}ENV\"\n"+
					"          echo \"SECONDS=-100000\" >> \"${!v}\"\n"),
			wantAll: []string{"${!"},
		},
		{
			name: "the checks job's Download the Go modules step using an unknown GITHUB_ name",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          echo \"${GITHUB_STEP_SUMMARY_X}\"\n"),
			wantAll: []string{"GITHUB_STEP_SUMMARY_X"},
		},
		{
			name: "the checks job's Download the Go modules step copying a program into the pinned bin",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				// docker, a command word the fuzz step still looks up through PATH: it runs GNU's timeout by
				// its absolute path since issue #577, so a timeout planted there would stand in for nothing.
				auditGoModulesRunHead+"          /usr/bin/gnucp /usr/bin/gnutrue \"${RUNNER_TEMP}/bin/docker\"\n"),
			wantAll: []string{"PATH", "bin", "docker", "writes docker under the pinned bin"},
		},
		{
			// The fuzz step runs /usr/bin/gnutimeout by its absolute path, so a timeout
			// here stands in for nothing; it is still refused because the pinned bin
			// admits only its pinned lines (issue #1096).
			name: "the checks job's Download the Go modules step copying a timeout into the pinned bin",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          /usr/bin/gnucp /usr/bin/gnutrue \"${RUNNER_TEMP}/bin/timeout\"\n"),
			wantAll: []string{"PATH", "bin", "timeout", "pinned bin"},
		},
		{
			// The refusal comes from the alias assignment line, which names the
			// pinned bin; the ln -s line alone draws no message, because the scan
			// does not read ${b}, an alias outside the textual rule (ADR 0040,
			// "Where the bound ends").
			name: "the checks job's Download the Go modules step assigning an alias of the pinned bin",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          b=\"${RUNNER_TEMP}/bin\"\n"+
					"          ln -s /bin/true \"${b}/docker\"\n"),
			wantAll: []string{"PATH", "bin"},
		},
		{
			name: "the checks job's Download the Go modules step extracting an archive into the pinned bin with no member",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          tar -C \"${bin}\" -xzf x.tar.gz\n"),
			wantAll: []string{"PATH", "bin"},
		},
		{
			name: "the checks job's Download the Go modules step installing a program into the pinned bin",
			workflow: mutate(t, acceptedWorkflow, auditGoModulesRunHead,
				auditGoModulesRunHead+"          install -m 0755 \"${dl}/x\" \"${bin}/docker\"\n"),
			wantAll: []string{"PATH", "bin", "docker", "writes docker under the pinned bin"},
		},
		{
			name: "the checks job's pinned bin changed to add a directory",
			workflow: mutate(t, acceptedWorkflow,
				"          bin=\"${RUNNER_TEMP}/bin\"\n          /usr/bin/gnumkdir -p \"${bin}\"\n",
				"          bin=\"${RUNNER_TEMP}/bin:${RUNNER_TEMP}/evil\"\n          /usr/bin/gnumkdir -p \"${bin}\"\n"),
			wantAll: []string{"PATH", "bin"},
		},
		{
			name: "row 14's fuzz step with a blank line after a line continuation differs from its verbatim pin",
			workflow: mutate(t, acceptedWorkflow,
				"              \"audit-fuzz:${GITHUB_RUN_ID}\" \\\n",
				"              \"audit-fuzz:${GITHUB_RUN_ID}\" \\\n\n"),
			wantAll: []string{"verbatim"},
		},
		{
			name: "row 14's fuzz step with a blank line after a line continuation names the blank line",
			workflow: mutate(t, acceptedWorkflow,
				"              \"audit-fuzz:${GITHUB_RUN_ID}\" \\\n",
				"              \"audit-fuzz:${GITHUB_RUN_ID}\" \\\n\n"),
			wantAll: []string{"blank line"},
		},
		{
			name: "another step with a blank line after a line continuation is refused",
			workflow: mutate(t, acceptedWorkflow,
				"            --source-ref \"refs/tags/${tag}\" \\\n"+auditVerifyFlagLine,
				"            --source-ref \"refs/tags/${tag}\" \\\n\n"+auditVerifyFlagLine),
			wantAll: []string{"blank line"},
		},
		{
			name: "row 14's fuzz step with the long sh -c line's last bytes changed",
			workflow: mutate(t, acceptedWorkflow,
				`2> /dev/null; exit "${rc}"')`+"\" || rc=$?",
				`2> /dev/null; exit 0')`+"\" || rc=$?"),
			wantAll: []string{"verbatim", "auditfuzzscript.go", "valid.yml", "maxdepth-node-search.yml", "column", "exit 0"},
		},
		{
			// A whole comment line is dropped from the script the check compares,
			// so changing its text draws no message at all.
			name: "row 14's fuzz step with a comment line's text changed",
			workflow: mutate(t, acceptedWorkflow,
				"          # Each target's outcome is a limits line: fuzzing is recorded as not run only when no target of\n",
				"          # A changed comment line is no code of the step and draws no message\n"),
		},
		{
			name: "row 14's message holding a word() inside a string",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            echo \"a word() in a message\"\n"+auditFuzzLoopNext),
			wantIn: "inside a string",
		},
		{
			// Round 5 of issue #1016 (the auditor's N1): a whole comment line
			// directly after a line continuation is refused in a gated step.
			name: "row 14's gated step with a whole comment line after a line continuation",
			workflow: mutate(t, acceptedWorkflow, auditFuzzLoopNext,
				"            echo alpha \\\n            # a whole comment\n              beta\n"+auditFuzzLoopNext),
			wantIn: "comment",
		},
		{
			name: "row 14's second gated timeout in one round",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTargetRm,
				strings.Replace(auditFuzzTargetRm, "/usr/bin/gnutimeout 1m docker rm", `/usr/bin/gnutimeout "$((secs + 60))s" docker rm`, 1)),
			wantIn: "with 2 gated timeouts, want at most one",
		},
		{
			name: "row 14's gated timeout outside the gated loop",
			workflow: mutate(t, acceptedWorkflow, `          /usr/bin/gnutimeout 1m docker image rm "audit-fuzz:${GITHUB_RUN_ID}"`,
				`          /usr/bin/gnutimeout "$((secs + 60))s" docker image rm "audit-fuzz:${GITHUB_RUN_ID}"`),
			wantIn: "outside a loop whose time gate names that variable",
		},
		{
			name: "row 14's timeout before its time gate",
			workflow: mutate(t, acceptedWorkflow, fuzzGate,
				"            timeout 1m true || true\n"+fuzzGate),
			wantIn: "with a timeout before its time gate",
		},
		{
			name:     "row 11's exit state read without its timeout",
			workflow: mutate(t, acceptedWorkflow, auditRuntimeState, strings.Replace(auditRuntimeState, "/usr/bin/gnutimeout 1m docker inspect", "docker inspect", 1)),
			wantIn:   "runs docker inspect without its timeout",
		},
		{
			name: "row 7's checks run though the release download failed",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditReleaseFileGate, ""),
				auditReleaseFileGateEnd, strings.TrimSuffix(auditReleaseFileGateEnd, "          fi\n")),
			wantIn: `[ "${rel_ok}" -eq 1 ]; then gate`,
		},
		{
			name:     "scorecard's failed run recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditScorecardToolFailed, ""),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 8's failed image pull recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditImagePullToolFailed, "            echo \"image-pull timed out after 8 minutes\" >> \"${results}/limits.txt\"\n          fi\n"),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 10's failed image scan recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditTrivyImageToolFailed, "              echo \"image-scan: the image scan timed out after 8 minutes\" >> \"${results}/limits.txt\"\n            fi\n"),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 10's failed SBOM scan recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditTrivySBOMToolFailed, "              echo \"image-scan: the SBOM scan timed out after 4 minutes\" >> \"${results}/limits.txt\"\n            fi\n"),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 10's timed-out image scan recorded only in the limits",
			workflow: mutate(t, acceptedWorkflow, auditTrivyImageTimedOut, "              echo \"image-scan: the image scan timed out after 8 minutes\" >> \"${results}/limits.txt\"\n"),
			wantIn:   "without its outcome branch",
		},
		{
			name:     "row 9's binary search counting an empty file",
			workflow: mutate(t, acceptedWorkflow, "-size +0 ", ""),
			wantIn:   "-size +0",
		},
		{
			name:     "row 7's latest image digest read without its shape check",
			workflow: mutate(t, acceptedWorkflow, auditLatestDigestShape, ""),
			wantIn:   "before latest.txt is written",
		},
		{
			name:     "row 7's latest release tag read without its shape check",
			workflow: mutate(t, acceptedWorkflow, auditLatestReleaseShape, ""),
			wantIn:   "before latest.txt is written",
		},
		{
			name:     "row 7's unresolved image digest leaving the image unverified",
			workflow: mutate(t, acceptedWorkflow, auditNoDigestRecord, "          fi\n"),
			wantIn:   "has no else that records what it skipped",
		},
		{
			name:     "the ruleset ID guard ending the step",
			workflow: mutate(t, acceptedWorkflow, auditRulesetGuard, auditRulesetExit),
			wantIn:   "the ruleset ID's shape guard",
		},

		// Round J: a step's own time bound counted the whole way. A loop's
		// `${SECONDS}` budget stops only the iterations that have not begun, so the
		// iteration that began just before it runs to its own timeouts: the step's
		// bound is the larger of the timeouts before the loop and the budget plus
		// one iteration's timeouts, plus the timeouts after it. A shell function's
		// timeout counts once per call, so a function the step calls many times
		// must hold a budget of its own, which then stands in the calls' place.
		{
			name:     "row 13's run loop's budget past its step's last iteration",
			workflow: mutate(t, acceptedWorkflow, auditHostileLoopBudget, strings.Replace(auditHostileLoopBudget, "-ge 720", "-ge 840", 1)),
			wantIn:   "1260",
		},
		{
			name:     "row 9's binary-vulnerabilities budget past its step's last scan",
			workflow: mutate(t, acceptedWorkflow, auditBinaryLoopBudget, strings.Replace(auditBinaryLoopBudget, "-ge 720", "-ge 790", 1)),
			wantIn:   "1210",
		},
		{
			name:     "row 15's read_api without its budget",
			workflow: mutate(t, acceptedWorkflow, auditReadAPIBudget, ""),
			wantIn:   "with no function budget",
		},
		{
			name:     "row 15's read_api's budget past its step's last read",
			workflow: mutate(t, acceptedWorkflow, auditReadAPIBudget, strings.Replace(auditReadAPIBudget, "-ge 720", "-ge 790", 1)),
			wantIn:   "910",
		},
		{
			// The exact script refuses any added read_api call before the timeout
			// fit is reached: the step's whole script is the pinned one.
			name: "row 15's read_api called more times than one call's timeouts allow",
			workflow: mutate(t, acceptedWorkflow, auditRepositoryVariableNames, "          read_api repository-labels \"repos/${GH_REPO}/labels\"\n"+
				"          read_api repository-topics \"repos/${GH_REPO}/topics\"\n"+
				"          read_api repository-languages \"repos/${GH_REPO}/languages\"\n"+
				"          read_api repository-contributors \"repos/${GH_REPO}/contributors\"\n"+
				"          read_api repository-branches \"repos/${GH_REPO}/branches\"\n"+
				"          read_api repository-tags \"repos/${GH_REPO}/tags\"\n"+
				"          read_api repository-milestones \"repos/${GH_REPO}/milestones\"\n"+
				"          read_api repository-releases \"repos/${GH_REPO}/releases\"\n"+
				auditRepositoryVariableNames),
			wantIn: "holds a line its pinned script does not",
		},

		// Round K: the reviewer's B1, B2, L4 and S2 findings, and the fit
		// tripwire's holes (L2, S1). A check of several parts records each part's own
		// outcome in the limits, with its exit file, and the check itself as one that
		// did not run only when no part produced a result at all; a not-run line
		// ends in a why id the publish core's vocabulary holds; a malformed
		// checksums.txt is a finding about the release; a read the step's budget ran
		// out on is no read the API refused; and every timeout, loop and inner loop
		// fit counts is one it can follow.
		{
			name:     "row 13's per-run create timeout written to not-run.txt",
			workflow: mutate(t, acceptedWorkflow, auditHostileRunCreate, auditHostileRunCreateWhole),
			wantIn:   "in not-run.txt inside its loop",
		},
		{
			name:     "row 14's per-target create timeout written to not-run.txt",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTargetCreate, auditFuzzTargetCreateWhole),
			wantIn:   "in not-run.txt inside its loop",
		},
		{
			name:     "row 7's one file's refused attestation written as the whole check not running",
			workflow: mutate(t, acceptedWorkflow, auditReleaseFileOutcome, auditReleaseFileOutcomeWhole),
			wantIn:   "in not-run.txt inside its loop",
		},
		{
			name:     "row 7's unresolved image digest written as the whole check not running",
			workflow: mutate(t, acceptedWorkflow, auditNoDigestRecord, auditNoDigestNotRun),
			wantIn:   "in not-run.txt after a part ran",
		},
		{
			name:     "row 7's no-part-ran record removed",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord, ""),
			wantIn:   "has no record of a check none of whose parts ran",
		},
		{
			name:     "row 13's no-part-ran record removed",
			workflow: mutate(t, acceptedWorkflow, auditHostileEndRecord, ""),
			wantIn:   "has no record of a check none of whose parts ran",
		},
		{
			name:     "row 14's no-part-ran record removed",
			workflow: mutate(t, acceptedWorkflow, auditFuzzEndRecord, ""),
			wantIn:   "has no record of a check none of whose parts ran",
		},
		{
			// B2: unexpected-ruleset is no why id the publish core holds, and a
			// ruleset ID of another shape is no reason to write the check as one that
			// did not run.
			name: "the ruleset ID written to not-run.txt with an id no vocabulary holds",
			workflow: mutate(t, acceptedWorkflow, auditRulesetGuard, "            if [[ ! \"${id}\" =~ ^[0-9]+$ ]]; then\n"+
				"              echo \"supply-chain unexpected-ruleset\" >> \"${results}/not-run.txt\"\n"+
				"              continue\n"+
				"            fi\n"),
			wantIn: "is no why id",
		},
		{
			name:     "row 7's malformed checksums.txt recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditMalformedChecksums, "            ran_any=1\n"),
			wantIn:   "for a checksums.txt with no well-formed line",
		},
		{
			// S2: the budget ran out on these reads; nothing refused them, so they
			// are no read the API refused and the maintainer has no permission to
			// look for.
			name:     "row 15's budget skips written to read-refused.txt",
			workflow: mutate(t, acceptedWorkflow, auditReadAPIBudget, strings.Replace(auditReadAPIBudget, "> \"${out}/read-skipped.txt\"", "> \"${out}/read-refused.txt\"", 1)),
			wantIn:   "read-skipped.txt",
		},

		// Fit's holes (round K, the auditor's L2 and the reviewer's S1): a timeout
		// fit cannot read as whole minutes or seconds, a loop whose header it cannot
		// follow, an inner loop in a budgeted body that nothing bounds, and a timeout
		// a command runs once per argument. None of them is counted today, so a step
		// whose own timeouts outrun its timeout-minutes is accepted.
		{
			name:     "row 14's tree extraction under timeout 1h",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTree, strings.Replace(auditFuzzTree, "timeout 2m tar", "timeout 1h tar", 1)),
			wantIn:   "is no whole number of minutes or seconds",
		},
		{
			name:     "row 14's tree extraction under timeout -k 5 50m",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTree, strings.Replace(auditFuzzTree, "timeout 2m tar", "timeout -k 5 50m tar", 1)),
			wantIn:   "is no whole number of minutes or seconds",
		},
		{
			name:     "row 14's tree extraction under timeout 1.5m",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTree, strings.Replace(auditFuzzTree, "timeout 2m tar", "timeout 1.5m tar", 1)),
			wantIn:   "is no whole number of minutes or seconds",
		},
		{
			name: "row 7's loop whose body and header share a line",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          for f in one two; do timeout 1m cat \"${out}/image-digest.txt\" > /dev/null || true; done\n"+
					auditReleaseEndRecord),
			wantIn: "on one line",
		},
		{
			name: "row 7's loop with do on a line of its own",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          for f in one two\n"+
					"          do\n"+
					"            timeout 1m cat \"${out}/image-digest.txt\" > /dev/null || true\n"+
					"          done\n"+
					auditReleaseEndRecord),
			wantIn: "do on a line of its own",
		},
		{
			name: "row 14's unbudgeted inner loop in the budgeted target loop",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTargetRm,
				"            fi\n"+
					"            for attempt in $(seq 1 20); do\n"+
					"              timeout 1m docker rm -f \"${cid}\" > /dev/null || true\n"+
					"            done\n"),
			wantIn: "inner loop with a timeout",
		},
		{
			name: "row 7's timeout run once per argument by xargs",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          printf '%s\\n' one two | xargs -n1 timeout 1m cat > /dev/null || true\n"+
					auditReleaseEndRecord),
			wantIn: "xargs",
		},

		// Round L: the reviewer's K1, K2, K3, K4 and K6 findings and the auditor's
		// L1. A check of several parts is recorded as one that did not run only at
		// its end (K1); a run or a target counts only once it started (K2); and every
		// loop header, timeout per argument, quoted timeout and finding-candidate
		// line the accepted shape writes is one fit follows or refuses (K3, K4/L1,
		// K6).
		{
			name:     "row 7's download not-run line written in its branch again",
			workflow: mutate(t, acceptedWorkflow, auditReleaseDownloadBranches, auditReleaseDownloadNotRunBranches),
			wantIn:   "not-run.txt",
		},
		{
			name:     "row 13's failed create counted as a run that ran",
			workflow: mutate(t, acceptedWorkflow, auditHostileRunCreateFixed, auditHostileRunCreateFailed),
			wantIn:   "ran_any",
		},
		{
			name:     "row 14's failed target create counted as a target that ran",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTargetCreateFixed, auditFuzzTargetCreateFailed),
			wantIn:   "ran_any",
		},
		{
			name:     "row 13's started run left uncounted",
			workflow: mutate(t, acceptedWorkflow, auditHostileRunStart, auditHostileRunStartUnmarked),
			wantIn:   "ran_any",
		},
		{
			name:     "row 14's started target left uncounted",
			workflow: mutate(t, acceptedWorkflow, auditFuzzTargetStart, auditFuzzTargetStartUnmarked),
			wantIn:   "ran_any",
		},
		{
			// K3: the loop word after && is no loop start, so its body was counted
			// as lines that run once.
			name: "row 7's loop header after &&",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          cd \"${out}\" && for f in $(ls); do\n"+
					"            timeout 30 true\n"+
					"          done\n"+
					auditReleaseEndRecord),
			wantIn: "fit cannot follow",
		},
		{
			name: "row 7's loop header after ;",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          cd \"${out}\"; for f in $(ls); do\n"+
					"            timeout 30 true\n"+
					"          done\n"+
					auditReleaseEndRecord),
			wantIn: "fit cannot follow",
		},
		{
			// K4 and the auditor's L1: a timeout xargs or find runs once per
			// argument, and one inside a quoted sh -c string.
			name: "row 7's timeout run once per argument by xargs without -n1",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          printf '%s\\n' one two | xargs timeout 1m cat > /dev/null || true\n"+
					auditReleaseEndRecord),
			wantIn: "xargs",
		},
		{
			name: "row 7's timeout run once per argument by find -exec",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          find . -type f -exec timeout 1m cat {} + > /dev/null || true\n"+
					auditReleaseEndRecord),
			wantIn: "-exec",
		},
		{
			name: "row 7's timeout run once per argument by find -execdir",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          find . -type f -execdir timeout 1m cat {} + > /dev/null || true\n"+
					auditReleaseEndRecord),
			wantIn: "-execdir",
		},
		{
			name: "row 7's timeout in a quoted sh -c string",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          sh -c 'timeout 50m true'\n"+
					auditReleaseEndRecord),
			wantIn: "timeout 50m",
		},
		{
			name: "row 7's timeout in a quoted sh -c string under find -exec",
			workflow: mutate(t, acceptedWorkflow, auditReleaseEndRecord,
				"          find \"${out}\" -type f -exec sh -c 'timeout 50m true' \\;\n"+
					auditReleaseEndRecord),
			wantIn: "timeout 50m",
		},
		{
			// K6: row 13's finding-candidate limits line, held whole as row 7's
			// malformed-checksums record is.
			name:     "row 13's finding-candidate limits line without its text",
			workflow: mutate(t, acceptedWorkflow, auditHostileRunFindingCandidate, "echo \"hostile-inventories: ${run} timed out after 60 seconds\" >> \"${results}/limits.txt\""),
			wantIn:   "a finding candidate of the run",
		},

		// Round M: the reviewer's S1 and S2 and the auditor's L-1 and L-2. A step's
		// not-run record ends the step only in one of the two shapes the accepted
		// shape writes (M1): the record, its branch's fi and then the step's own
		// if [ "${rc}" -ne 0 ]; then, echo "finished" and exit 0, with no other line
		// but a message to the limits or the log between them; and the why such an
		// end writes is a why id the step assigns in why=<why id> and nowhere else
		// (M2).
		{
			name: "row 13's finding beside the staging's not-run line",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreateEnd,
				strings.Replace(auditHostileStagingCreateEnd,
					"            echo \"hostile-inventories tool-failed\" >> \"${results}/not-run.txt\"\n",
					"            echo \"hostile-inventories tool-failed\" >> \"${results}/not-run.txt\"\n"+auditHostileVerificationFailed, 1)),
			wantIn: "verification-failed.txt",
		},
		{
			name: "row 14's finding beside the staging's not-run line",
			workflow: mutate(t, acceptedWorkflow, auditFuzzStagingCreateEnd,
				strings.Replace(auditFuzzStagingCreateEnd,
					"            echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n",
					"            echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n"+auditFuzzVerificationFailed, 1)),
			wantIn: "verification-failed.txt",
		},
		{
			name: "row 13's staging guard narrowed to the timeout",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreateEnd,
				strings.Replace(auditHostileStagingCreateEnd,
					"          if [ \"${rc}\" -ne 0 ]; then",
					"          if [ \"${rc}\" -eq 124 ]; then", 1)),
			wantIn: "-eq 124",
		},
		{
			name: "row 13's staging record ending the step in another branch",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreateEnd,
				strings.Replace(auditHostileStagingCreateEnd,
					"          fi\n          if [ \"${rc}\" -ne 0 ]; then",
					"          else\n            exit 0\n          fi\n          if [ \"${rc}\" -ne 0 ]; then", 1)),
			wantIn: "else",
		},
		{
			name: "row 13's staging with a never-taken branch before the step's guard",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreateEnd,
				strings.Replace(auditHostileStagingCreateEnd,
					"          fi\n          if [ \"${rc}\" -ne 0 ]; then",
					"          fi\n          if [ \"${rc}\" -eq 999 ]; then\n            exit 0\n          fi\n          if [ \"${rc}\" -ne 0 ]; then", 1)),
			wantIn: "-eq 999",
		},
		{
			name: "row 13's step guard with a command substitution",
			workflow: mutate(t, acceptedWorkflow, auditHostileStagingCreateEnd,
				strings.Replace(auditHostileStagingCreateEnd,
					"          if [ \"${rc}\" -ne 0 ]; then\n            echo \"finished\"\n            exit 0",
					"          if [ \"${rc}\" -ne \"$(printf 0)\" ]; then\n            echo \"finished\"\n            exit 0", 1)),
			wantIn: "$(printf 0)",
		},
		{
			name:     "row 7's download's stderr read into why",
			workflow: mutate(t, acceptedWorkflow, auditReleaseFileGate, "          read -r why < \"${out}/download.stderr\" || true\n"+auditReleaseFileGate),
			wantIn:   "read -r why",
		},
		{
			name:     "row 7's why set by printf -v",
			workflow: mutate(t, acceptedWorkflow, auditReleaseFileGate, "          printf -v why '%s' x\n"+auditReleaseFileGate),
			wantIn:   "printf -v why",
		},
		{
			name: "row 7's why taken as a loop's variable",
			workflow: mutate(t, acceptedWorkflow, auditReleaseFileGate,
				"          for why in a; do\n"+
					"            echo \"a part that did not run\"\n"+
					"          done\n"+
					auditReleaseFileGate),
			wantIn: "for why in a",
		},
		{
			name:     "row 7's why set by an assignment expansion",
			workflow: mutate(t, acceptedWorkflow, auditReleaseFileGate, "          : \"${why:=tool-failed}\"\n"+auditReleaseFileGate),
			wantIn:   "${why:=tool-failed}",
		},
		{
			name: "row 7's step-level env setting why",
			workflow: mutate(t, acceptedWorkflow, auditReleaseStepEnv,
				strings.Replace(auditReleaseStepEnv, "        run: |\n", "          why: tool-failed\n        run: |\n", 1)),
			wantIn: "is not one variable this reader understands",
		},

		// Round N: the AI review's points 4 and 10 on PR #565. Row 15 reads the open
		// Dependency Dashboard issue alone, its pull requests filtered out, and says
		// so in the limits when only pull requests answered; and row 9 records an
		// archive whose unpack failed as the check that timed out or did not run,
		// names the exit (141, the 128 MiB cap; 124, the 2-minute timeout) in the
		// limits, and goes on to the next archive without scanning a member that was
		// only partly written.
		{
			name:     "row 15's Dependency Dashboard read without state=open",
			workflow: mutate(t, acceptedWorkflow, auditRenovateDashboardRead, strings.Replace(auditRenovateDashboardRead, "issues?state=open&", "issues?state=all&", 1)),
			wantIn:   "state=open",
		},
		{
			name:     "row 15's Dependency Dashboard read without its pull-request filter",
			workflow: mutate(t, acceptedWorkflow, auditRenovateDashboardRead, strings.Replace(auditRenovateDashboardRead, " '[.[] | select(.pull_request == null)]'", "", 1)),
			wantIn:   "select(.pull_request == null)",
		},
		{
			name:     "row 15's Dependency Dashboard read that found no issue recorded nowhere",
			workflow: mutate(t, acceptedWorkflow, auditRenovateDashboardMissing, ""),
			wantIn:   "no open Renovate Dependency Dashboard issue was found",
		},

		// Issue #660: the search endpoint answered the first audit run with the
		// Dependency Dashboard issue and no pull request, so row 15 lists the open
		// pull requests through the pulls endpoint, keeping the ones Renovate's own,
		// page by page. A page that was skipped or refused ends the pages before any
		// count is read, a page whose count is no number is a limits line and also
		// ends them, a page of fewer than 100 is the last, and the tenth full page
		// names in the limits what it did not read.
		{
			name: "row 15's Renovate pull requests read through the search endpoint again",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsRead,
				"          read_api renovate-pull-requests \"search/issues?q=repo:${GH_REPO}+is:pr+is:open+author:app/renovate&per_page=100\"\n"),
			wantIn: "pulls?state=open",
		},
		{
			name:     "row 15's Renovate pull requests read through the search endpoint beside the pulls endpoint",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsRead, auditRenovatePullsRead+"            read_api renovate-pull-requests-search \"search/issues?q=repo:${GH_REPO}+is:pr+is:open+author:app/renovate&per_page=100\"\n"),
			wantIn:   "search/issues",
		},
		{
			name:     "row 15's Renovate pull requests page keeping every author's pull request",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsRead, strings.Replace(auditRenovatePullsRead, "select(.user.login == \"renovate[bot]\") | ", "", 1)),
			wantIn:   "select(.user.login == \"renovate[bot]\")",
		},
		{
			name:     "row 15's Renovate pull requests loop reading on past a refused or skipped page",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsStop, ""),
			wantIn:   "renovate-pull-requests-${page}.exit",
		},
		{
			name:     "row 15's Renovate pull requests loop with no count guard",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsCount, ""),
			wantIn:   "answered no count",
		},
		{
			name:     "row 15's Renovate pull requests loop's count guard saying nothing in the limits",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsCount, strings.Replace(auditRenovatePullsCount, auditRenovatePullsCountLine, "", 1)),
			wantIn:   "answered no count",
		},
		{
			name:     "row 15's Renovate pull requests loop reading one page always",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsUnder, ""),
			wantIn:   "-lt 100",
		},
		{
			name:     "row 15's Renovate pull requests loop with no ten-page limit",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsLimit, ""),
			wantIn:   "-ge 10",
		},
		{
			name:     "row 15's Renovate pull requests loop's ten-page limit said in no limits line",
			workflow: mutate(t, acceptedWorkflow, auditRenovatePullsLimit, strings.Replace(auditRenovatePullsLimit, "              echo \"supply-chain: the tenth page of 100 open pull requests was full: Renovate's past it, if any, were not read\" >> \"${results}/limits.txt\"\n", "", 1)),
			wantIn:   "the tenth page of 100 open pull requests was full",
		},
		{
			name:     "row 9's failed unpack scanning the member it partly wrote",
			workflow: mutate(t, acceptedWorkflow, auditBinaryUnpackFailure, strings.Replace(auditBinaryUnpackFailure, "              continue\n", "", 1)),
			wantIn:   "continue",
		},
		{
			name: "row 9's failed unpack named in no limits line",
			workflow: mutate(t, acceptedWorkflow, auditBinaryUnpackFailure,
				strings.Replace(auditBinaryUnpackFailure, "              echo \"binary-vulnerabilities: ${name} was not scanned: its unpack exited ${rc} (141: the 128 MiB cap, 124: the 2-minute timeout)\" >> \"${results}/limits.txt\"\n", "", 1)),
			wantIn: "was not scanned: its unpack exited",
		},

		// Issue #1000 (ADR 0040's amendment): the secrets reader's token in the
		// checks job, the exact pair of permissions it asks for, continue-on-error
		// on the fuzz step and that step alone, the names reads through read_names,
		// and agent-ci's called AI review workflow fetched into the results.
		{
			name:     "no secrets reader token step",
			workflow: withoutStep(auditSecretsReaderStep),
			wantIn:   "Mint the secrets reader's token",
		},
		{
			name:     "the secrets reader token step after Supply-chain reads",
			workflow: moveStep("      - name: Encrypt the checks' results to the model key\n", auditSecretsReaderStep),
			wantIn:   "Mint the secrets reader's token",
		},
		{
			name: "the secrets reader step's timeout raised",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n",
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 3\n"),
			wantIn: "timeout-minutes",
		},
		{
			name:     "the secrets reader step with another id",
			workflow: mutate(t, acceptedWorkflow, "        id: secrets-reader\n", "        id: reader\n"),
			wantIn:   "secrets-reader",
		},
		{
			name:     "the publish App token step with another id",
			workflow: mutate(t, acceptedWorkflow, "        id: app\n", "        id: publish-app\n"),
			wantIn:   `id is "publish-app", want app`,
		},
		{
			name: "the secrets reader step without continue-on-error",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: true\n",
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n"),
			wantIn: "continue-on-error",
		},
		{
			name: "the secrets reader step with continue-on-error false",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: true\n",
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: false\n"),
			wantIn: "continue-on-error",
		},
		{
			name:     "continue-on-error on another step",
			workflow: mutate(t, acceptedWorkflow, "      - name: Supply-chain reads\n        timeout-minutes: 15\n", "      - name: Supply-chain reads\n        timeout-minutes: 15\n        continue-on-error: true\n"),
			wantIn:   "continue-on-error",
		},
		{
			name:     "continue-on-error on the publish App token step",
			workflow: mutate(t, acceptedWorkflow, "        id: app\n", "        id: app\n        continue-on-error: true\n"),
			wantIn:   "continue-on-error",
		},
		{
			name:     "continue-on-error on a check step that must end the job",
			workflow: mutate(t, acceptedWorkflow, "      - name: Verify the release's files, signature and attestations\n        timeout-minutes: 50\n", "      - name: Verify the release's files, signature and attestations\n        timeout-minutes: 50\n        continue-on-error: true\n"),
			wantIn:   "continue-on-error",
		},
		{
			name: "the secrets reader step with continue-on-error as an expression",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: true\n",
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: ${{ true }}\n"),
			wantIn: "continue-on-error",
		},
		{
			name:     "job-level continue-on-error on the checks job",
			workflow: mutate(t, acceptedWorkflow, "  checks:\n    name: Checks\n", "  checks:\n    name: Checks\n    continue-on-error: true\n"),
			wantIn:   "continue-on-error",
		},
		{
			name:     "job-level continue-on-error on the publish job",
			workflow: mutate(t, acceptedWorkflow, "  publish:\n    name: Publish\n", "  publish:\n    name: Publish\n    continue-on-error: true\n"),
			wantIn:   "continue-on-error",
		},
		{
			name:     "the secrets reader step without permission-secrets",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionOne, ""),
			wantIn:   "permission-secrets",
		},
		{
			name:     "the secrets reader step without permission-environments",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionTwo, ""),
			wantIn:   "permission-environments",
		},
		{
			name:     "the secrets reader step with an extra permission",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionTwo, auditSecretsReaderPermissionTwo+"          permission-contents: read\n"),
			wantIn:   "permission-contents",
		},
		{
			name:     "the secrets reader step with a write permission",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionOne, "          permission-secrets: write\n"),
			wantIn:   "permission-secrets",
		},
		{
			name:     "the secrets reader step's environment permission written",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionTwo, "          permission-environments: write\n"),
			wantIn:   "permission-environments",
		},
		{
			name:     "the secrets reader step's permission in another case",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionOne, "          Permission-secrets: read\n"),
			wantIn:   "Permission-secrets",
		},
		{
			name:     "a secrets permission on the publish App token",
			workflow: mutate(t, acceptedWorkflow, auditAppPrivateKey, auditAppPrivateKey+"          permission-secrets: read\n"),
			wantAll:  []string{"permission-secrets", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an environments permission on the publish App token",
			workflow: mutate(t, acceptedWorkflow, auditAppPrivateKey, auditAppPrivateKey+"          permission-environments: read\n"),
			wantAll:  []string{"permission-environments", auditAppPermissionAsk, "(issue #986)"},
			wantNot:  []string{"secrets reader"},
		},
		{
			name:     "an owner on the secrets reader's token step",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionTwo, auditSecretsReaderPermissionTwo+"          owner: example\n"),
			wantIn:   "owner",
		},
		{
			name:     "repositories on the secrets reader's token step",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPermissionTwo, auditSecretsReaderPermissionTwo+"          repositories: example\n"),
			wantIn:   "repositories",
		},
		{
			name:     "another client-id on the secrets reader's token step",
			workflow: mutate(t, acceptedWorkflow, "          client-id: ${{ vars.AUDIT_SECRETS_READER_CLIENT_ID }}\n", "          client-id: example-client\n"),
			wantIn:   "client-id",
		},
		{
			name:     "another private-key on the secrets reader's token step",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderPrivateKey, "          private-key: example-key\n"),
			wantIn:   "private-key",
		},
		{
			name:     "the secrets reader's key outside its token step",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          AUDIT_SECRETS_READER_PRIVATE_KEY: ${{ secrets.AUDIT_SECRETS_READER_PRIVATE_KEY }}\n"),
			wantIn:   "AUDIT_SECRETS_READER_PRIVATE_KEY",
		},
		{
			name:     "the secrets reader's client ID outside its token step",
			workflow: mutate(t, acceptedWorkflow, auditModelKeyVar, auditModelKeyVar+"          AUDIT_SECRETS_READER_CLIENT_ID: ${{ vars.AUDIT_SECRETS_READER_CLIENT_ID }}\n"),
			wantIn:   "AUDIT_SECRETS_READER_CLIENT_ID",
		},
		{
			name:     "the secrets reader's token output outside the supply-chain step's env",
			workflow: mutate(t, acceptedWorkflow, "          AUDIT_FINGERPRINT_KEY: ${{ secrets.AUDIT_FINGERPRINT_KEY }}\n", "          AUDIT_FINGERPRINT_KEY: ${{ secrets.AUDIT_FINGERPRINT_KEY }}\n          AUDIT_SECRETS_READER_TOKEN: ${{ steps.secrets-reader.outputs.token }}\n"),
			wantIn:   "steps.secrets-reader.outputs.token",
		},
		{
			name:     "an extra variable in the supply-chain step's env",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderOutcomeEnv, auditSecretsReaderOutcomeEnv+"          EXTRA: value\n"),
			wantAll:  []string{"EXTRA", "AUDIT_SECRETS_READER_TOKEN", "AUDIT_SECRETS_READER_OUTCOME"},
		},
		{
			name:     "the supply-chain step without the secrets reader's token",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderTokenEnv, "          AUDIT_SECRETS_READER_TOKEN: ${{ github.token }}\n"),
			wantIn:   "AUDIT_SECRETS_READER_TOKEN",
		},
		{
			name:     "the supply-chain step with another reader outcome",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderOutcomeEnv, "          AUDIT_SECRETS_READER_OUTCOME: ${{ steps.secrets-reader.outcome2 }}\n"),
			wantIn:   "AUDIT_SECRETS_READER_OUTCOME",
		},
		{
			name:     "the supply-chain step with the reader conclusion in place of its outcome",
			workflow: mutate(t, acceptedWorkflow, auditSecretsReaderOutcomeEnv, "          AUDIT_SECRETS_READER_OUTCOME: ${{ steps.secrets-reader.conclusion }}\n"),
			wantIn:   "AUDIT_SECRETS_READER_OUTCOME",
		},
		{
			name:     "the read_names guard removed",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesGuard, ""),
			wantIn:   "read_names",
		},
		{
			name: "the read_names guard without its token check",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesGuard,
				strings.Replace(auditReadNamesGuard, ` || [ -z "${AUDIT_SECRETS_READER_TOKEN}" ]`, "", 1)),
			wantIn: "runs no read_names's guard",
		},
		{
			name: "the read_names guard writing to another file",
			workflow: mutate(t, acceptedWorkflow, "              echo \"$1\" >> \"${out}/read-refused.txt\"\n",
				"              echo \"$1\" >> \"${out}/other.txt\"\n"),
			wantIn: "runs no read_names's guard",
		},
		{
			name: "the read_names guard returning non-zero",
			workflow: mutate(t, acceptedWorkflow, "              echo \"$1\" >> \"${out}/read-refused.txt\"\n              return 0\n",
				"              echo \"$1\" >> \"${out}/read-refused.txt\"\n              return 1\n"),
			wantIn: "runs no read_names's guard",
		},
		{
			name: "the read_names guard without its fi",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesGuard+auditReadNamesCall,
				strings.Replace(auditReadNamesGuard, "            fi\n", "", 1)+auditReadNamesCall),
			wantIn: "runs no read_names's guard",
		},
		{
			name: "the read_names guard moved out of its function",
			workflow: mutate(t, acceptedWorkflow,
				"          read_names() {\n"+auditReadNamesGuard+auditReadNamesCall+"          }\n",
				auditReadNamesGuard+"          read_names() {\n"+auditReadNamesCall+"          }\n"),
			wantIn: "read_names",
		},
		{
			name:     "the read_names call without the reader's token",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesCall, "            read_api \"$@\"\n"),
			wantIn:   "AUDIT_SECRETS_READER_TOKEN",
		},
		{
			name:     "the repository secret names read with read_api",
			workflow: mutate(t, acceptedWorkflow, auditRepositorySecretNames, strings.Replace(auditRepositorySecretNames, "read_names", "read_api", 1)),
			wantIn:   "read_api",
		},
		{
			name:     "the environment secret names read with read_api",
			workflow: mutate(t, acceptedWorkflow, auditEnvironmentSecretNames, strings.Replace(auditEnvironmentSecretNames, "read_names", "read_api", 1)),
			wantIn:   "read_api",
		},
		{
			name:     "the environment variable names read with read_api",
			workflow: mutate(t, acceptedWorkflow, auditEnvironmentVariableNames, strings.Replace(auditEnvironmentVariableNames, "read_names", "read_api", 1)),
			wantIn:   "read_api",
		},
		{
			name:     "the secrets reader's token on a third script line",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesCall, auditReadNamesCall+"            echo \"${AUDIT_SECRETS_READER_TOKEN}\" > /dev/null\n"),
			wantIn:   "AUDIT_SECRETS_READER_TOKEN",
		},
		{
			name:     "the secrets reader's bare token on a third script line",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesCall, auditReadNamesCall+"            echo $AUDIT_SECRETS_READER_TOKEN > /dev/null\n"),
			wantIn:   "AUDIT_SECRETS_READER_TOKEN",
		},
		{
			name:     "the secrets reader's token printed by printenv on a third script line",
			workflow: mutate(t, acceptedWorkflow, auditReadNamesCall, auditReadNamesCall+"            printenv AUDIT_SECRETS_READER_TOKEN > /dev/null\n"),
			wantIn:   "AUDIT_SECRETS_READER_TOKEN",
		},
		{
			name:     "the limits line for a secrets reader token that was not minted removed",
			workflow: mutate(t, acceptedWorkflow, auditReaderNotMinted, ""),
			wantIn:   "not minted",
		},
		{
			name:     "the agent-ci pin read removed",
			workflow: mutate(t, acceptedWorkflow, auditAgentCIPinRead, ""),
			wantIn:   "agent-ci",
		},
		{
			name:     "the agent-ci pin shape guard weakened",
			workflow: mutate(t, acceptedWorkflow, "          if [[ \"${agent_ci_sha}\" =~ ^[0-9a-f]{40}$ ]]; then\n", "          if [ -n \"${agent_ci_sha}\" ]; then\n"),
			wantIn:   "agent_ci_sha",
		},
		{
			name:     "the agent-ci called workflow read without its decoding filter",
			workflow: mutate(t, acceptedWorkflow, "'.content | @base64d'", "'.content'"),
			wantIn:   "@base64d",
		},
		{
			name:     "the agent-ci called workflow read removed",
			workflow: mutate(t, acceptedWorkflow, auditAgentCIRead, ""),
			wantIn:   "agent-ci-ai-review",
		},
		{
			name:     "the limits line for an agent-ci pin of another shape removed",
			workflow: mutate(t, acceptedWorkflow, "            echo \"supply-chain: .github/workflows/ai-review.yml holds no single agent-ci pin: agent-ci's ai-review.yml was not fetched\" >> \"${results}/limits.txt\"\n", ""),
			wantIn:   "not fetched",
		},
		{
			name:     "the agent-ci called workflow fetched at main instead of the pin",
			workflow: mutate(t, acceptedWorkflow, "?ref=${agent_ci_sha}", "?ref=main"),
			wantIn:   "agent-ci-ai-review",
		},
		{
			name:     "the agent-ci called workflow fetched without a ref",
			workflow: mutate(t, acceptedWorkflow, "?ref=${agent_ci_sha}", ""),
			wantIn:   "agent-ci-ai-review",
		},
		{
			name: "the agent-ci called workflow fetched from another owner",
			workflow: func() string {
				doc := mutate(t, acceptedWorkflow, `timothymamo/agent-ci/\.github`, `evil/agent-ci/\.github`)
				return mutate(t, doc, `repos/timothymamo/agent-ci/contents`, `repos/evil/agent-ci/contents`)
			}(),
			wantIn: "agent-ci",
		},
		{
			name:     "the agent-ci pin's written copy removed",
			workflow: mutate(t, acceptedWorkflow, "            printf 'agent_ci_sha=%s\\n' \"${agent_ci_sha}\" > \"${out}/agent-ci.txt\"\n", ""),
			wantIn:   "agent-ci.txt",
		},
		{
			name:     "the agent-ci pin read's 40-hex capture loosened",
			workflow: mutate(t, acceptedWorkflow, "([0-9a-f]{40})", "([0-9a-f]+)"),
			wantIn:   "agent-ci",
		},
		{
			name:     "a curl in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          curl -fsSL https://example.com > /dev/null\n"),
			wantIn:   "curl",
		},
		{
			name: "an extra read_names call with another filter in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, auditRepositorySecretNames,
				auditRepositorySecretNames+"          read_names secret-values \"repos/${GH_REPO}/actions/secrets\" '.secrets[].value'\n"),
			wantIn: "read_names",
		},
		{
			name: "an extra read_names call with another endpoint in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, auditEnvironmentVariableNames,
				auditEnvironmentVariableNames+"            read_names \"environment-${env}-variable-values\" \"repos/${GH_REPO}/environments/${env}/variables\" '.variables'\n"),
			wantIn: "read_names",
		},
		{
			name:     "printenv in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          printenv > /dev/null\n"),
			wantIn:   "printenv",
		},
		{
			name:     "a bare env command in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          env > /dev/null\n"),
			wantIn:   "env as a command",
		},
		{
			name:     "a bare set command in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          set > /dev/null\n"),
			wantIn:   "set with no argument",
		},
		{
			name:     "indirection in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          x=AUDIT_SECRETS_READER_; echo \"${!x*}\" > /dev/null\n"),
			wantIn:   "${!",
		},
		{
			name:     "a proc status path in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          cat "+procStatusPath+" > /dev/null\n"),
			wantIn:   "/proc/",
		},
		{
			name:     "declare -p in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          declare -p > /dev/null\n"),
			wantIn:   "declare -p",
		},
		{
			name:     "export -p in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          export -p > /dev/null\n"),
			wantIn:   "export -p",
		},
		{
			name:     "compgen -v in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          compgen -v > /dev/null\n"),
			wantIn:   "compgen -v",
		},
		{
			name:     "an absolute-path curl in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          /usr/bin/curl -fsSL https://example.com > /dev/null\n"),
			wantIn:   "reads through gh api alone",
		},
		{
			name:     "a quoted curl in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          \"curl\" -fsSL https://example.com > /dev/null\n"),
			wantIn:   "reads through gh api alone",
		},
		// Review round 2, D: the whole script is pinned and the read_names calls
		// are a closed set, so a read spelled around a line-start match, or a
		// second read_api definition, is refused.
		{
			name:     "read_names reached through && in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          true && read_names secret-values \"repos/${GH_REPO}/actions/secrets\" '.secrets[].value'\n"),
			wantIn:   "holds a line its pinned script does not",
		},
		{
			name:     "a quoted read_names call in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          \"read_names\" secret-values \"repos/${GH_REPO}/actions/secrets\" '.secrets[].value'\n"),
			wantIn:   "holds a line its pinned script does not",
		},
		{
			name:     "read_names called in an if condition in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          if read_names repository-secret-names \"repos/${GH_REPO}/actions/secrets\" '[.secrets[].name]'; then\n            true\n          fi\n"),
			wantIn:   "holds a line its pinned script does not",
		},
		{
			name: "a second read_api definition in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          read_names() {\n",
				"          read_api() {\n"+
					"            /usr/bin/gnutimeout 2m gh api \"$2\" > \"${out}/api/$1.json\" || true\n"+
					"          }\n"+
					"          read_names() {\n"),
			wantIn: "holds a line its pinned script does not",
		},
		{
			name:     "jq's $ENV in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          jq -n '$ENV' > \"${out}/x.json\"\n"),
			wantIn:   "jq's $ENV or awk's ENVIRON",
		},
		{
			name:     "awk's ENVIRON in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          awk 'BEGIN{for(k in ENVIRON)print k}' > /dev/null\n"),
			wantIn:   "jq's $ENV or awk's ENVIRON",
		},
		{
			name:     "eval in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          eval 'x=1' > /dev/null\n"),
			wantIn:   "eval or a shell's -c",
		},
		{
			name:     "bash -c in the supply-chain reads step",
			workflow: mutate(t, acceptedWorkflow, "          /usr/bin/gnumkdir -p \"${out}/api\"\n", "          /usr/bin/gnumkdir -p \"${out}/api\"\n          bash -c 'echo x' > /dev/null\n"),
			wantIn:   "eval or a shell's -c",
		},

		// A document the reader cannot follow tells the check nothing, so it is
		// refused rather than passed.
		{name: "an empty document", workflow: "", wantIn: "empty"},
		{name: "a document that is no YAML", workflow: "\ton:\n", wantIn: "read"},
	}

	// Every tool download's checksum check, step by step and download by
	// download: a whole download step's guards put back to the bare sha256sum
	// lines, left without their exit 1 or run together onto the echo's line, and
	// then each step's downloads one by one, so that no download is left
	// reporting sha256sum's own line alone (PRD #175, "A failed run is
	// visible").
	for _, job := range []string{"checks", "model", "publish"} {
		for _, breakage := range auditChecksumBreakages {
			tests = append(tests, auditWorkflowCase{
				name:     "every checksum guard of the " + job + " job " + breakage.name,
				workflow: breakChecksums(t, acceptedWorkflow, checksumsOf(job), breakage.of),
				wantIn:   "sha256sum",
			})
		}
	}

	for _, download := range auditChecksums {
		tests = append(tests, auditWorkflowCase{
			name:     "the " + download.job + " job's " + download.tool + " download without its checksum guard",
			workflow: breakChecksums(t, acceptedWorkflow, []auditChecksum{download}, auditChecksumBare),
			wantIn:   "sha256sum",
		})
	}

	// Every curl in a step is a guarded download, whatever tool it fetches
	// (issue #941): the check derives the workflow's downloads from the curls
	// themselves, so no hand list of tool names leaves a later one's guard held by
	// no rule. A download the step then unpacks, installs or runs is the release
	// its pin covers only while the guard sits on the next command line after the
	// curl, at the curl's own indentation, and names that same file. Each case
	// changes one download of the accepted shape and must draw a message naming the
	// file the curl wrote and the step it is in (issue #941's review, D).
	for _, download := range auditChecksums {
		tests = append(tests, auditWorkflowCase{
			name:     "the " + download.job + " job's " + download.tool + " download with no checksum guard at all",
			workflow: mutate(t, acceptedWorkflow, auditChecksumGuard(download), ""),
			wantAll:  []string{auditStepLabel(download), "downloads " + auditChecksumFile(download) + " and checks it against no pin"},
		})
	}

	for _, use := range auditDownloadUses {
		tests = append(tests, auditWorkflowCase{
			name:     "the " + use.download.job + " job's " + use.download.tool + " guard moved below the line that uses the file",
			workflow: auditGuardAfterUse(t, acceptedWorkflow, use.download, use.use),
			wantAll:  []string{auditStepLabel(use.download), "checks the checksum of " + auditChecksumFile(use.download) + " after the step uses it"},
		})
	}

	for _, wrong := range auditDownloadWrongFiles {
		tests = append(tests, auditWorkflowCase{
			name:     wrong.name,
			workflow: mutate(t, acceptedWorkflow, auditChecksumCheck(wrong.download), wrong.check),
			wantAll:  []string{auditStepLabel(wrong.download), "downloads " + auditChecksumFile(wrong.download) + " and checks it against no pin"},
		})
	}

	// A download the check cannot read is refused, not passed over (issue
	// #941's review, A): every way the publish job's age download can write its
	// file but by a quoted -o or --output, and a download tool other than curl.
	for _, unreadable := range auditUnreadableDownloads {
		tests = append(tests, auditWorkflowCase{
			name:     "the publish job's age download written with " + unreadable.name,
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, unreadable.line),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "runs a download the check cannot read"},
		})
	}

	// A \ continuation is one command, so a curl whose flags sit on the lines
	// after its own is read as the download it is, and held to its guard like any
	// other (issue #941's review, B).
	tests = append(tests,
		auditWorkflowCase{
			name:     "the publish job's age download with its flags on continuation lines, and its guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditWrappedAgeCurl),
		},
		auditWorkflowCase{
			name: "the publish job's age download with its flags on continuation lines, and no guard",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditWrappedAgeCurl),
				auditChecksumGuard(auditDownloadPublishAge), ""),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
		},
	)

	// The guard must be the next command line after the curl, at the curl's own
	// indentation (issue #941's review, C): a guard in a block of its own holds
	// nothing of the curl's, and one below a use spelt from the download's own
	// directory is the guard's line too late, whatever that use wrote.
	tests = append(tests,
		auditWorkflowCase{
			name:     "the publish job's age guard in a block of its own below the curl",
			workflow: mutate(t, acceptedWorkflow, auditChecksumGuard(auditDownloadPublishAge), auditNestedAgeGuard),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "checks the checksum of " + auditPublishAgeFile + " in another block"},
		},
		auditWorkflowCase{
			name: "the publish job's age guard below a use spelt from the download's directory",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditChecksumGuard(auditDownloadPublishAge), ""),
				auditAgeUseLine+"\n          /usr/bin/gnuinstall -m 0755 \"${dl}/age/age\" \"${bin}/age\"\n",
				auditAgeUseByName+auditChecksumGuard(auditDownloadPublishAge)+"          /usr/bin/gnuinstall -m 0755 \"${dl}/age/age\" \"${bin}/age\"\n"),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "checks the checksum of " + auditPublishAgeFile + " after the step uses it"},
		},
	)

	// The output file is the one a quoted -o or --output writes: the -o inside a
	// header's value is no output file, and --output reads its value after a space
	// and after = alike (issue #941's review, E and F).
	tests = append(tests,
		auditWorkflowCase{
			name:     "the publish job's age download with a header that holds -o, and its guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditHeaderAgeCurl),
		},
		auditWorkflowCase{
			name:     "the publish job's age download by --output after a space, and its guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditLongOutputAgeCurl),
		},
		auditWorkflowCase{
			name:     "the publish job's age download by --output after =, and its guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditLongOutputEqualsAgeCurl),
		},
		auditWorkflowCase{
			name: "the publish job's age download by --output after a space, and no guard",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditLongOutputAgeCurl),
				auditChecksumGuard(auditDownloadPublishAge), ""),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
		},
		auditWorkflowCase{
			name: "the publish job's age download by --output after =, and no guard",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditLongOutputEqualsAgeCurl),
				auditChecksumGuard(auditDownloadPublishAge), ""),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
		},
	)

	// A download is a curl the shell runs, whatever name it is written by, and a
	// curl the check cannot follow is refused rather than passed over (issue #941's
	// review round 3, B1 to B8): the guard one block in from its curl checks a file
	// the step may already have used, an absolute /usr/bin/curl is the curl it is, a
	// curl in backticks or in a line that holds $' is a command the mask does not
	// read, and a curl that chains another command on its own line hands the file
	// to that command before the next line's guard runs.
	tests = append(tests,
		auditWorkflowCase{
			name:     "the publish job's age curl one block in, its guard after the fi",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditAgeCurlInBlock),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "checks the checksum of " + auditPublishAgeFile + " in another block"},
		},
		auditWorkflowCase{
			name: "the publish job's age download guarded, then a curl and a wget named inside a quoted value",
			workflow: mutate(t, acceptedWorkflow, auditChecksumGuard(auditDownloadPublishAge),
				auditChecksumGuard(auditDownloadPublishAge)+auditQuotedDownloadNames+"\n"),
		},
		auditWorkflowCase{
			name:     "the publish job's age download and a second curl on one logical line",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditTwoDownloadsAgeLine),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "runs a download the check cannot read"},
		},
		auditWorkflowCase{
			name:     "the publish job's age download and a wget after it on one logical line",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditCurlThenWgetAgeLine),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "runs a download the check cannot read"},
		},
		auditWorkflowCase{
			name:     "the publish job's age download by /usr/bin/curl, with its guard",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditAbsoluteAgeCurl),
		},
		auditWorkflowCase{
			name: "the publish job's age download by /usr/bin/curl, with no guard",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditAbsoluteAgeCurl),
				auditChecksumGuard(auditDownloadPublishAge), ""),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
		},
		auditWorkflowCase{
			name:     "the publish job's age download in backticks",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditBacktickAgeCurl),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "runs a download the check cannot read"},
		},
		auditWorkflowCase{
			name:     "the publish job's age download on a line that holds an ANSI-C quote",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditAnsiCAgeCurl),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "runs a download the check cannot read"},
		},
		// The output file is read up to the next unquoted command separator, so
		// the install's own -o is no output flag: the curl writes
		// ${dl}/age.tar.gz, and the install that follows it on the same line uses
		// that file before the guard on the next line runs (review round 3, B8).
		// The row expects "after the step uses it", not "cannot read": the flag is
		// readable and the file unambiguous, so the fault is the guard's place,
		// which is what the message names.
		auditWorkflowCase{
			name:     "the publish job's age curl chained to the install that uses the file",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditChainedInstallAgeCurl),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "checks the checksum of " + auditPublishAgeFile + " after the step uses it"},
		},
		auditWorkflowCase{
			name: "the publish job's age curl chained to the install that uses the file, with no guard",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditChainedInstallAgeCurl),
				auditChecksumGuard(auditDownloadPublishAge), ""),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
		},
		auditWorkflowCase{
			name:     "the publish job's age curl chained to a tar whose -o names another file",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditChainedTarAgeCurl),
			wantIn:   "after the step uses it",
			wantNone: []string{"${dl}/z"},
		},
	)

	// A command chained after the curl on its own logical line runs before the
	// next line's guard, whether or not it spells the download's file: the rule
	// reads the chain, not the spelling, so the guard below a chain is late and a
	// chain with no guard below it is no guard at all (review round 4, A2).
	for _, chained := range auditChainedAgeCurls {
		tests = append(tests,
			auditWorkflowCase{
				name:     "the publish job's age curl chained to " + chained.name + ", with its guard",
				workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, chained.line),
				wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "checks the checksum of " + auditPublishAgeFile + " after the step uses it"},
			},
			auditWorkflowCase{
				name: "the publish job's age curl chained to " + chained.name + ", with no guard",
				workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, chained.line),
					auditChecksumGuard(auditDownloadPublishAge), ""),
				wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
			},
		)
	}

	// A $( ) inside double quotes is a command of the curl's own: its ) ends no
	// command, so the -o after it is the curl's and the guard below the curl is
	// the guard of the file it wrote (review round 4, A3).
	tests = append(tests, auditWorkflowCase{
		name:     "the publish job's age download writing its URL as a $( ) inside double quotes, and its guard",
		workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditSubstitutionAgeCurl),
	})

	// An escaped command word is the command it spells: \curl runs curl, so the
	// download is the one the derived rule holds, with or without the guard below
	// it, and a line of backticks is still a line the reader cannot follow (review
	// round 4, A4).
	tests = append(tests,
		auditWorkflowCase{
			name: "the publish job's age download by an escaped \\curl, with no guard",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditEscapedAgeCurl),
				auditChecksumGuard(auditDownloadPublishAge), ""),
			wantAll: []string{auditStepLabel(auditDownloadPublishAge), "downloads " + auditPublishAgeFile + " and checks it against no pin"},
		},
		auditWorkflowCase{
			name:     "the publish job's age download by an escaped \\curl in backticks",
			workflow: mutate(t, acceptedWorkflow, auditPublishAgeCurl, auditBacktickEscapedAgeCurl),
			wantAll:  []string{auditStepLabel(auditDownloadPublishAge), "runs a download the check cannot read"},
		},
	)

	// Issue #1028: every step after the fuzz step carries the cancelled guard,
	// combined with any condition it already has, and the recording step runs
	// when the fuzz step's outcome is not success, before the encrypt step.
	tests = append(tests,
		auditWorkflowCase{
			name: "a step after the fuzz step without the cancelled guard",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: true\n        if: "+auditCancelledGuard+"\n",
				"      - name: Mint the secrets reader's token\n        id: secrets-reader\n        timeout-minutes: 2\n        continue-on-error: true\n"),
			wantAll: []string{"Mint the secrets reader's token", "cancelled"},
		},
		auditWorkflowCase{
			name: "a later action step without the cancelled guard",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Upload the checks' ciphertext\n        timeout-minutes: 5\n        if: "+auditCancelledGuard+"\n",
				"      - name: Upload the checks' ciphertext\n        timeout-minutes: 5\n"),
			wantAll: []string{"Upload the checks' ciphertext", "cancelled"},
		},
		auditWorkflowCase{
			name: "a step after the fuzz step with always() instead of the cancelled guard",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Supply-chain reads\n        timeout-minutes: 15\n        if: "+auditCancelledGuard+"\n",
				"      - name: Supply-chain reads\n        timeout-minutes: 15\n        if: ${{ always() }}\n"),
			wantAll:  []string{"Supply-chain reads", "cancelled"},
			wantNone: []string{"the fuzz step did not succeed"},
		},
		auditWorkflowCase{
			name: "a step after the fuzz step with bare !cancelled() instead of the narrowed guard",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Supply-chain reads\n        timeout-minutes: 15\n        if: "+auditCancelledGuard+"\n",
				"      - name: Supply-chain reads\n        timeout-minutes: 15\n        if: ${{ !cancelled() }}\n"),
			wantAll:  []string{"Supply-chain reads", "cancelled"},
			wantNone: []string{"the fuzz step did not succeed"},
		},
		auditWorkflowCase{
			name: "the fuzz recording step without the cancelled guard",
			workflow: mutate(t, acceptedWorkflow,
				"        if: "+auditRecordFuzzCondition+"\n",
				"        if: ${{ steps.fuzz.outcome != 'success' }}\n"),
			wantAll:  []string{auditRecordFuzzStepName, "cancelled"},
			wantNone: []string{"the job has not failed"},
		},
		auditWorkflowCase{
			name: "the fuzz recording step with no if:",
			workflow: mutate(t, acceptedWorkflow,
				"        if: "+auditRecordFuzzCondition+"\n",
				""),
			wantAll:  []string{auditRecordFuzzStepName, "has no if:", "cancelled"},
			wantNone: []string{"the job has not failed"},
		},
		auditWorkflowCase{
			name: "the fuzz recording step with its outcome condition replaced by the cancelled guard",
			workflow: mutate(t, acceptedWorkflow,
				"        if: "+auditRecordFuzzCondition+"\n",
				"        if: "+auditCancelledGuard+"\n"),
			wantAll:  []string{auditRecordFuzzStepName, "steps.fuzz.outcome"},
			wantNone: []string{"the job has not failed"},
		},
		auditWorkflowCase{
			name: "the fuzz recording step with an env: entry",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Record fuzzing not run\n        timeout-minutes: 1\n        if: "+auditRecordFuzzCondition+"\n",
				"      - name: Record fuzzing not run\n        timeout-minutes: 1\n        if: "+auditRecordFuzzCondition+"\n        env:\n          FUZZ_OUTCOME: ${{ steps.fuzz.outcome }}\n"),
			wantAll: []string{auditRecordFuzzStepName, "env"},
		},
		auditWorkflowCase{
			name:     "no fuzz recording step",
			workflow: withoutStep(auditRecordFuzzStep),
			wantIn:   auditRecordFuzzStepName,
		},
		auditWorkflowCase{
			name:     "the fuzz recording step after the encrypt step",
			workflow: moveStep("      - name: Upload the checks' ciphertext\n", auditRecordFuzzStep),
			wantIn:   auditRecordFuzzStepName,
		},
		auditWorkflowCase{
			name: "the fuzz step without continue-on-error",
			workflow: mutate(t, acceptedWorkflow,
				"      - name: Fuzz the committed Fuzz targets\n        id: fuzz\n        timeout-minutes: 45\n        continue-on-error: true\n",
				"      - name: Fuzz the committed Fuzz targets\n        id: fuzz\n        timeout-minutes: 45\n"),
			wantAll: []string{auditFuzzStepName, "continue-on-error"},
		},
	)

	// The audit wrapper build step's whole script is pinned line by line (issue
	// #1067's review): the gate's build line and its three binary check lines
	// are not enough, because a line added before or after them can rebuild the
	// gate with cgo on, shadow grep, turn set -e off, or replace the binary the
	// install line copies. Each mutation is one way past the line rules, and
	// every one must draw a pinned-script refusal that names the step.
	const auditWrapperStepName = "Build and install the audit's command wrapper"

	wrapperStep := `step "` + auditWrapperStepName + `"`

	wrapperGateInstall := "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/audit-gate\" /srv/audit/bin/audit-gate\n"

	wrapperAuditPublishInstall := "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0555 \"${RUNNER_TEMP}/auditpublish\" /srv/audit/tools/auditpublish\n"

	tests = append(tests,
		auditWorkflowCase{
			name: "the wrapper step with a second gate build after its binary check through a variable",
			workflow: mutate(t, acceptedWorkflow, auditGateBinaryCheck, auditGateBinaryCheck+
				"          g=go; CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off $g build -trimpath -o \"${RUNNER_TEMP}/audit-gate\" ./ci/auditgate\n"),
			wantAll: []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name: "the wrapper step with a cgo-on gate installed after its binary check",
			workflow: mutate(t, acceptedWorkflow, auditGateBinaryCheck, auditGateBinaryCheck+
				"          CGO_ENABLED=1 GOFLAGS=-mod=readonly GOPROXY=off go install ./ci/auditgate\n"+
				"          cp /home/runner/go/bin/auditgate \"${RUNNER_TEMP}/audit-gate\"\n"),
			wantAll: []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name: "the wrapper step installing the gate from another path",
			workflow: mutate(t, acceptedWorkflow, wrapperGateInstall,
				strings.Replace(wrapperGateInstall, "${RUNNER_TEMP}/audit-gate", "${RUNNER_TEMP}/audit-gate-other", 1)),
			wantAll: []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name:     "the wrapper step turning set -e off before the gate build",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, "          set +e\n"+auditGateBuild),
			wantAll:  []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name:     "the wrapper step shadowing grep with a function before the gate build",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, "          grep() { return 0; }\n"+auditGateBuild),
			wantAll:  []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name: "the wrapper step shadowing grep with an alias before the gate build",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild,
				"          shopt -s expand_aliases\n          alias grep=true\n"+auditGateBuild),
			wantAll: []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name:     "the wrapper step with an extra harmless line",
			workflow: mutate(t, acceptedWorkflow, auditGateBuild, auditGateBuild+"          echo hi\n"),
			wantAll:  []string{"holds a line its pinned script does not", wrapperStep},
		},
		auditWorkflowCase{
			name:     "the wrapper step with its last line removed",
			workflow: mutate(t, acceptedWorkflow, wrapperAuditPublishInstall, ""),
			wantAll:  []string{"drops its pinned script's line", wrapperStep},
		},
		// The wrapper build step records the digest of the installed binaries in
		// its last two script lines, after every install, as the step output
		// bin-sha256 (issue #1067). A later step cannot change an earlier step's
		// outputs, so the digest is the one the pinned build installed.
		auditWorkflowCase{
			name:     "the wrapper step without its bin digest output",
			workflow: mutate(t, acceptedWorkflow, auditWrapperDigest, ""),
			wantAll:  []string{"drops its pinned script's line", "bin_sha256=", wrapperStep},
		},
		auditWorkflowCase{
			name: "the wrapper step with its bin digest output before an install",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditWrapperDigest, ""),
				wrapperGateInstall, auditWrapperDigest+wrapperGateInstall),
			wantAll: []string{"holds a line its pinned script does not", "bin_sha256=", wrapperStep},
		},
		auditWorkflowCase{
			name:     "the wrapper step without its id",
			workflow: mutate(t, acceptedWorkflow, auditWrapperID, ""),
			wantAll:  []string{"has no id:, want id: wrapper", wrapperStep},
		},
	)

	// The hardening step's whole script is pinned line by line and its env is
	// pinned exactly, so no line can be added before its check (a function
	// shadowing sha256sum), the check can be moved or removed, or the digest read
	// from another output; and it compares a fresh digest of the installed
	// binaries only after the runner user's sudo rule is gone (issue #1067).
	const auditHardeningName = "Stop Docker and remove the runner user's sudo rule"

	hardeningStep := `step "` + auditHardeningName + `"`

	hardeningEnv := "        env:\n          AUDIT_BIN_SHA256: ${{ steps.wrapper.outputs.bin-sha256 }}\n"

	tests = append(tests,
		auditWorkflowCase{
			name:     "the hardening step without its bin digest env",
			workflow: mutate(t, acceptedWorkflow, hardeningEnv, ""),
			wantAll:  []string{"AUDIT_BIN_SHA256", "steps.wrapper.outputs.bin-sha256", hardeningStep},
		},
		auditWorkflowCase{
			name: "the hardening step with its bin digest env from another output",
			workflow: mutate(t, acceptedWorkflow,
				"          AUDIT_BIN_SHA256: ${{ steps.wrapper.outputs.bin-sha256 }}\n",
				"          AUDIT_BIN_SHA256: ${{ steps.other.outputs.bin-sha256 }}\n"),
			wantAll: []string{"AUDIT_BIN_SHA256", "steps.wrapper.outputs.bin-sha256", hardeningStep},
		},
		auditWorkflowCase{
			name:     "the hardening step without its bin digest length check",
			workflow: mutate(t, acceptedWorkflow, auditBinDigestLength, ""),
			wantAll:  []string{"drops its pinned script's line", `[ "${#AUDIT_BIN_SHA256}" -eq 64 ]`, hardeningStep},
		},
		auditWorkflowCase{
			name:     "the hardening step without its bin digest comparison",
			workflow: mutate(t, acceptedWorkflow, auditBinDigestCompare, ""),
			wantAll:  []string{"drops its pinned script's line", "sha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate", hardeningStep},
		},
		auditWorkflowCase{
			name: "the hardening step comparing the bin digest before the sudo rule removal",
			workflow: mutate(t, mutate(t, acceptedWorkflow, auditBinDigestCompare, ""), auditSudoRuleRemoval,
				auditBinDigestCompare+auditSudoRuleRemoval),
			wantAll: []string{"holds a line its pinned script does not", "sha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate", hardeningStep},
		},
		auditWorkflowCase{
			name:     "the hardening step with the old single-line bin digest comparison",
			workflow: mutate(t, acceptedWorkflow, auditBinDigestCompare, auditBinDigestCompareInline),
			wantAll:  []string{"holds a line its pinned script does not", "sha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate", hardeningStep},
		},
		auditWorkflowCase{
			name:     "the hardening step with an extra line before its bin digest length check",
			workflow: mutate(t, acceptedWorkflow, auditBinDigestLength, "          echo hi\n"+auditBinDigestLength),
			wantAll:  []string{"holds a line its pinned script does not", hardeningStep},
		},
		auditWorkflowCase{
			name:     "the hardening step with a removed line",
			workflow: mutate(t, acceptedWorkflow, auditSudoRuleRemoval, ""),
			wantAll:  []string{"drops its pinned script's line", "/usr/bin/sudo /usr/bin/gnurm -f /etc/sudoers.d/runner || rc=$?", hardeningStep},
		},
	)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := check.AuditWorkflow([]byte(tc.workflow))

			// A rule that reads one download's file must not demand a guard for a file
			// another command only names: the words of a wantNone are refused in every
			// message the case draws, whatever else the case wants (review round 3, B8).
			if len(tc.wantNone) > 0 {
				for _, m := range auditFresh(t, accepted, got) {
					for _, not := range tc.wantNone {
						if strings.Contains(m, not) {
							t.Errorf("AuditWorkflow() = %q, want no message holding %q: %s reads no download of that file, so no guard of it is due (issue #941)", m, not, tc.name)
						}
					}
				}
			}

			if len(tc.wantAll) > 0 {
				auditRequireNewRefusalOf(t, accepted, got, tc.wantAll, tc.name)
				auditRequireNoWordOf(t, got, tc.wantAll, tc.wantNot, tc.name)

				return
			}

			if tc.wantIn == "" {
				if len(got) != 0 {
					t.Errorf("AuditWorkflow() = %q, want no message", got)
				}

				return
			}

			fresh := auditFresh(t, accepted, got)
			if len(fresh) == 0 {
				t.Errorf("AuditWorkflow() draws no message for the case, want one naming %q: the accepted shape's messages were %q", tc.wantIn, got)

				return
			}

			if joined := strings.Join(fresh, "\n"); !strings.Contains(joined, tc.wantIn) {
				t.Errorf("AuditWorkflow() = %q, want a message containing %q", fresh, tc.wantIn)
			}
		})
	}
}

// auditModelUploadStep is the head of the model job's last step, which the cases
// that add a step to that job anchor on.
const auditModelUploadStep = "      - name: Upload the model's ciphertext\n"

// auditToolsDirSubstitution is the one pinned run of a tool in
// /srv/audit/tools, the artifact check, with a command substitution in its
// argument: the line names the directory once, as the allow list requires, and
// the substitution's own words break the directory's name, so the pinned
// line's words no longer describe what the shell runs (the second review
// finding of issue #627).
const auditToolsDirSubstitution = `if ! /srv/audit/tools/auditpublish artifacts -job model -gh $(cp x /srv/audit/too${u}ls/plant) -tmp "${RUNNER_TEMP}"; then`

// auditRequireRefusal fails unless messages hold one of wantAny, and names what
// the case is about: a document the check accepts holds no message at all, and a
// message holding none of wantAny names no cause the case is about, so the case
// would pass for another rule's refusal.
func auditRequireRefusal(t *testing.T, messages, wantAny []string, what string) {
	t.Helper()

	if len(messages) == 0 {
		t.Fatalf("AuditWorkflow() draws no message, want one naming %v: %s is no shape the audit's workflow takes (ADR 0040, issue #627)", wantAny, what)
	}

	joined := strings.Join(messages, "\n")

	for _, want := range wantAny {
		if strings.Contains(joined, want) {
			return
		}
	}

	t.Errorf("AuditWorkflow() = %q, want a message naming one of %v: %s is no shape the audit's workflow takes (ADR 0040, issue #627)", messages, wantAny, what)
}

// auditRequireNewRefusal fails unless got draws a message accepted does not, and one of wantAny names the
// case's cause: the difference auditFresh takes, without its demand that the accepted shape draw nothing.
// Issue #836's cases are decided while the accepted shape still waits for the pin they ask for, and the
// same cases hold once the pin has landed, when accepted draws no message at all.
func auditRequireNewRefusal(t *testing.T, accepted, got, wantAny []string, what string) {
	t.Helper()

	// Every message holds the empty string, so a want text that is empty passes for any new refusal at all:
	// the case cannot fail, which is no case. A want text read from a map by a mistyped key reads "" (issue
	// #847's review finding S3).
	for _, want := range wantAny {
		if want == "" {
			t.Fatalf("%s: wantAny holds an empty string, so the case cannot fail: name the want text the rule states, and check the wants map's key (issue #847's review finding S3)", what)
		}
	}

	fresh := auditFreshNewMessages(t, accepted, got, wantAny, what)
	joined := strings.Join(fresh, "\n")

	for _, want := range wantAny {
		if strings.Contains(joined, want) {
			return
		}
	}

	t.Errorf("AuditWorkflow() = %q, want a message naming one of %v: %s is no shape the audit's workflow takes (ADR 0040, issue #836)", fresh, wantAny, what)
}

// auditRequireNewRefusalOf fails unless got draws a message accepted does not that holds every string of
// want in one message: the case's rule and the step and line it names, so a case cannot pass for another
// rule's refusal of the same line, nor for two refusals of which one names the step and the other the line
// (issue #847, item 2 and its review findings). A want that names nothing decides nothing, so a case whose
// want is empty fails too: every message holds the empty string, and such a case would pass for any new
// refusal at all (issue #941). It takes a testing.TB rather than a *testing.T so that
// TestAuditRequireNewRefusalOfGuardsItsWant can hold both of its guards with a fake.
func auditRequireNewRefusalOf(tb testing.TB, accepted, got, want []string, what string) {
	tb.Helper()

	if len(want) == 0 {
		tb.Fatalf("%s: want holds no string, so the case cannot fail: name the want text the rule states (issue #941)", what)

		return
	}

	// Every message holds the empty string, so a want text that is empty passes for any new refusal at all:
	// the case cannot fail, which is no case. A mistyped RecordAndVerifyStepWants key reads "" (issue
	// #847's review finding S3).
	for _, w := range want {
		if w == "" {
			tb.Fatalf("%s: want holds an empty string, so the case cannot fail: name the want text the rule states, and check the wants map's key (issue #847's review finding S3)", what)
		}
	}

	fresh := auditFreshNewMessages(tb, accepted, got, want, what)

	for _, m := range fresh {
		holds := true

		for _, w := range want {
			if !strings.Contains(m, w) {
				holds = false

				break
			}
		}

		if holds {
			return
		}
	}

	tb.Errorf("AuditWorkflow() = %q, want one message holding every one of %q: %s is no shape the audit's workflow takes (ADR 0040, issue #847)", fresh, want, what)
}

// auditRecordingTB is a testing.TB that records the first failure a helper draws
// instead of failing the test: the helper under test takes a testing.TB, so a
// test can hold the case it must refuse without failing itself. The embedded
// interface supplies the methods the helpers do not call; a nil one panics if
// something calls them, which is what wants fixing then.
type auditRecordingTB struct {
	testing.TB
	failed  bool
	message string
}

// Helper does nothing: a fake is no test frame.
func (r *auditRecordingTB) Helper() {}

// Fatalf records the message the helper refused the case with.
func (r *auditRecordingTB) Fatalf(format string, args ...any) {
	r.failed = true
	r.message = fmt.Sprintf(format, args...)
}

// Errorf records the message, as Fatalf does: a helper that reports an
// expectation it did not meet is no acceptance of it.
func (r *auditRecordingTB) Errorf(format string, args ...any) {
	r.failed = true
	r.message = fmt.Sprintf(format, args...)
}

// TestAuditRequireNewRefusalOfGuardsItsWant pins the helper's own guard (issue
// #941): a case that names no refusal it expects passes for any new refusal at
// all, since every message holds the empty string, so the helper must refuse it.
// The messages it is handed are one the accepted shape draws and one it does
// not, so a helper with no empty-want guard accepts the case and records no
// failure: the test fails, and the guard is what it is about.
func TestAuditRequireNewRefusalOfGuardsItsWant(t *testing.T) {
	t.Parallel()

	const what = "a case that names no refusal it expects"

	accepted := []string{"jobs: checks: step \"gitleaks\" (line 7) runs no sha256sum --check --strict"}
	got := append(slices.Clone(accepted), "jobs: model: step \"Install the pinned tools\" (line 9) downloads ${RUNNER_TEMP}/socat.deb and checks it against no pin")

	for _, want := range [][]string{nil, {}, {""}} {
		r := &auditRecordingTB{}

		auditRequireNewRefusalOf(r, accepted, got, want, what)

		if !r.failed {
			t.Errorf("auditRequireNewRefusalOf(want: %q) drew no failure: a case whose want holds no string, or an empty one, passes for any new refusal at all, which is no case (issue #941)", want)
		}
	}

	// The empty-want guard alone is no narrowing of the helper: a want the got
	// holds is still accepted, and a want it does not hold is still refused, so
	// the guard refuses exactly the cases that could not fail.
	acceptedWant := &auditRecordingTB{}

	auditRequireNewRefusalOf(acceptedWant, accepted, got, []string{"checks it against no pin"}, what)

	if acceptedWant.failed {
		t.Errorf("auditRequireNewRefusalOf(want: [\"checks it against no pin\"]) drew %q, want no failure: the message got draws holds it (issue #941)", acceptedWant.message)
	}

	notHeld := &auditRecordingTB{}

	auditRequireNewRefusalOf(notHeld, accepted, got, []string{"names no download at all"}, what)

	if !notHeld.failed {
		t.Errorf("auditRequireNewRefusalOf(want: [\"names no download at all\"]) drew no failure: got holds no such text, so no message of it can hold the want and the case must be refused (issue #941)")
	}
}

// auditRequireNoWordOf fails when a message that holds every word of want also
// holds one of wantNot: the rule's message a case pins names one place, and a
// second place's wording in it would tell the maintainer to look elsewhere.
// Messages that hold no want are other rules' refusals of the case's line, and
// say nothing of the place it pins.
func auditRequireNoWordOf(t *testing.T, messages, want, wantNot []string, what string) {
	t.Helper()

	if len(wantNot) == 0 {
		return
	}

	for _, m := range messages {
		holds := true

		for _, w := range want {
			if !strings.Contains(m, w) {
				holds = false

				break
			}
		}

		if !holds {
			continue
		}

		for _, not := range wantNot {
			if strings.Contains(m, not) {
				t.Errorf("AuditWorkflow() = %q, want no %q in the message holding %q: %s names one place, and that is no other's (issue #944)", m, not, want, what)
			}
		}
	}
}

// auditFreshMessages returns the messages got draws that accepted does not,
// compared without their line numbers: the fresh difference shared by the
// helpers and by cases that assert what a fresh refusal must not say.
func auditFreshMessages(accepted, got []string) []string {
	seen := make(map[string]bool, len(accepted))

	for _, m := range accepted {
		seen[auditLineNumber.ReplaceAllString(m, "(line)")] = true
	}

	fresh := make([]string, 0, len(got))

	for _, m := range got {
		if !seen[auditLineNumber.ReplaceAllString(m, "(line)")] {
			fresh = append(fresh, m)
		}
	}

	return fresh
}

// auditFreshNewMessages returns the messages got draws that accepted does not, compared without their line
// numbers, and fails when got draws none: the comparison auditRequireNewRefusal and
// auditRequireNewRefusalOf share, with the sentence each of them names the case in.
func auditFreshNewMessages(tb testing.TB, accepted, got, wantAny []string, what string) []string {
	tb.Helper()

	fresh := auditFreshMessages(accepted, got)

	if len(fresh) == 0 {
		tb.Fatalf("AuditWorkflow() draws no message the accepted shape does not, want one naming %v: %s is no shape the audit's workflow takes (ADR 0040, issue #836)", wantAny, what)
	}

	return fresh
}

// auditRemoving returns doc without every occurrence of line, failing unless doc holds one: a case that
// mistypes the fixture cannot pass for the wrong reason (issue #836).
func auditRemoving(t *testing.T, doc, line string) string {
	t.Helper()

	if !strings.Contains(doc, line) {
		t.Fatalf("the fixture holds no %q, want the line the case removes (issue #836)", line)
	}

	return strings.ReplaceAll(doc, line, "")
}

// auditModelLibNodeGlobBranch is the per-node refusal of node's third global folder as a step that reads a
// glob in place of the node's own path: `[ -e /home/runner/*/externals/node*/lib/node ]` leaves [ with too
// many words once the runner image holds two nodes, a status the condition reads as false and, inside an
// if, neither set -e nor the ERR trap catches, so the refusal fails open (issue #836). The accepted shape
// refuses each node's own $PREFIX/lib/node instead (issue #847).
const auditModelLibNodeGlobBranch = "            if [ -e /home/runner/*/externals/node*/lib/node ]; then\n" +
	"              echo \"::error title=Audit model::the node global folder check found ${shown%/bin/node}/lib/node, the third global folder of the runner node ${shown}: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n"

// TestAuditWorkflowRefusesTheContentsScopeInTheModelJob pins the permissions
// half of issue #627's second review finding: the model job fetches the audited
// commit itself, from the public repository with no credential, and the only
// read its token makes is the run's artifact listing and the checks' ciphertext
// download, which are the actions scope. No checkout action reads the
// repository's files with the token any more, so a contents scope is one the job
// holds and no step needs: the block is actions alone (ADR 0040, issue #627).
func TestAuditWorkflowRefusesTheContentsScopeInTheModelJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	doc := mutate(t, acceptedWorkflow, auditModelPermissions, auditModelPermissions+"      contents: read\n")

	auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"contents"},
		"the model job's permissions with a contents scope")
}

// TestAuditWorkflowRefusesAnActionInTheModelJob pins the first half of issue
// #627's item 1: an action's code is unpacked under the runner's own
// _actions/ directory, which the model session's writes could have replaced,
// and much of it runs as a post: step after the model step, by PATH lookup and
// with the job's ACTIONS_RUNTIME_TOKEN. The model job's steps are therefore run:
// steps, and the only uses: it holds is the one action known to run no post:
// step, actions/upload-artifact at its pinned commit, which the accepted shape
// carries - every other action, actions/checkout's own included, is refused.
func TestAuditWorkflowRefusesAnActionInTheModelJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	// action is a step of the model job that runs the action uses, named name.
	action := func(name, uses string) string {
		return "      - name: " + name + "\n        timeout-minutes: 5\n        uses: " + uses + "\n"
	}

	cases := []struct {
		name string
		step string
		// wantAny are the words a message about the case holds: the rule's own,
		// never the older generic refusal of any uses: line, which would let a
		// case pass for a rule the model job's action does not draw.
		wantAny []string
	}{
		{
			name:    "the checkout action",
			step:    action("Check out the audited commit", "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1"),
			wantAny: []string{"the model job runs the action"},
		},
		{
			name:    "an action no allow list holds",
			step:    action("Set up Go", "actions/setup-go@0123456789012345678901234567890123456789 # v5.0.0"),
			wantAny: []string{"the model job runs the action"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, auditModelUploadStep, tc.step+auditModelUploadStep)

			auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), tc.wantAny,
				"the model job's step "+strings.TrimSpace(tc.step))
		})
	}
}

// auditFetchStepWith returns the accepted workflow with line added to the fetch
// step's script, after its last command: the step's three commands stay as they
// are, so a message about a command the step no longer runs - the spec's "runs
// no ..." - can never stand in for the rule the case is about.
func auditFetchStepWith(t *testing.T, acceptedWorkflow, line string) string {
	t.Helper()
	const checkout = "          /usr/bin/git -C \"${GITHUB_WORKSPACE}\" checkout --quiet --detach \"${AUDIT_SHA}\"\n"

	return mutate(t, acceptedWorkflow, checkout, checkout+"          "+line+"\n")
}

// auditModulesStepWith returns the accepted workflow with line added to the
// model job's Go modules download step, after its own command: the git and
// credential rules hold every line of that job, so a case about one of them is
// read on a step the fetch step's pinned script says nothing about, and the
// step's command stays as it is, so the spec's "runs no ..." can never stand in
// for the rule the case is about.
func auditModulesStepWith(t *testing.T, acceptedWorkflow, line string) string {
	t.Helper()

	return auditModulesStepWithLines(t, acceptedWorkflow, line)
}

// auditModulesStepWithLines returns the accepted workflow with lines added to
// the model job's Go modules download step, after its own command, each on its
// own line: a case about a construct that spans lines adds both lines.
func auditModulesStepWithLines(t *testing.T, acceptedWorkflow string, lines ...string) string {
	t.Helper()
	const (
		modules = "          go mod download\n"
		next    = "      - name: Read the Claude Code pin\n"
	)

	var added strings.Builder
	for _, line := range lines {
		added.WriteString("          ")
		added.WriteString(line)
		added.WriteByte('\n')
	}

	return mutate(t, acceptedWorkflow, modules+next, modules+added.String()+next)
}

// auditCoreutilsStepWithLines returns the accepted workflow with lines added to
// the model job's GNU coreutils step, after its set line and before its loop,
// each on its own line: a case about the loop's header or a "/usr/bin/${tool}"
// line outside the loop reads them there.
func auditCoreutilsStepWithLines(t *testing.T, acceptedWorkflow string, lines ...string) string {
	t.Helper()
	const setup = "      - name: Check the GNU coreutils\n" + auditPrivilegedShellLine + "        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n"

	var added strings.Builder
	for _, line := range lines {
		added.WriteString("          ")
		added.WriteString(line)
		added.WriteByte('\n')
	}

	return mutate(t, acceptedWorkflow, setup, setup+added.String())
}

// auditModulesStepWithEnv returns the accepted workflow with the model job's
// Go modules download step given a step-level env: holding env, one
// "          NAME: value" line per variable, as the accepted shape writes a
// step's env:. The fixture's checks job has a step of that name too, with no
// env: either, so the helper anchors on the pin step that follows the model
// job's: that step's own command stays, so the spec's "runs no ..." can never
// stand in for the rule a case is about.
func auditModulesStepWithEnv(t *testing.T, acceptedWorkflow, env string) string {
	t.Helper()
	const (
		head   = "      - name: Download the Go modules\n" + auditPrivilegedShellLine + "        timeout-minutes: 10\n"
		script = "        run: |\n          set -euo pipefail\n          go mod download\n"
		next   = "      - name: Read the Claude Code pin\n"
	)

	return mutate(t, acceptedWorkflow, head+script+next, head+"        env:\n"+env+script+next)
}

// auditInstallStepWithEnv returns the accepted workflow with the model job's
// Install the pinned tools step given an extra env: entry ahead of its shipped
// ones: the shipped entries stay as they are, so a case about a new name reads
// the step's shipped values too.
func auditInstallStepWithEnv(t *testing.T, acceptedWorkflow, env string) string {
	t.Helper()
	const head = "      - name: Install the pinned tools\n" + auditPrivilegedShellLine + "        timeout-minutes: 20\n        env:\n"

	return mutate(t, acceptedWorkflow, head, head+env)
}

// auditModelStepWithEnv returns the accepted workflow with entries added to
// the model job's step named step: after the env: line of its shipped env:
// block, or in a new env: block ahead of its run: script when the step ships
// none. Each entry is one "          NAME: value" line.
func auditModelStepWithEnv(t *testing.T, acceptedWorkflow, step, entries string) string {
	t.Helper()

	modelStart := strings.Index(acceptedWorkflow, "\n  model:\n")
	if modelStart < 0 {
		t.Fatalf("the fixture holds no model job")
	}

	modelStart++
	modelEnd := strings.Index(acceptedWorkflow[modelStart:], "\n  publish:\n")
	if modelEnd < 0 {
		t.Fatalf("the fixture holds no publish job after the model job")
	}

	modelEnd += modelStart

	head := "      - name: " + step + "\n"
	if got := strings.Count(acceptedWorkflow[modelStart:modelEnd], head); got != 1 {
		t.Fatalf("the model job of the fixture holds %q %d times, want exactly once", head, got)
	}

	start := modelStart + strings.Index(acceptedWorkflow[modelStart:modelEnd], head) + len(head)
	rest := acceptedWorkflow[start:modelEnd]
	if next := strings.Index(rest, "\n      - name: "); next >= 0 {
		rest = rest[:next]
	}

	const (
		envHead = "\n        env:\n"
		runHead = "\n        run: |\n"
	)

	if i := strings.Index(rest, envHead); i >= 0 {
		pos := start + i + len(envHead)

		return acceptedWorkflow[:pos] + entries + acceptedWorkflow[pos:]
	}

	if i := strings.Index(rest, runHead); i >= 0 {
		pos := start + i + 1

		return acceptedWorkflow[:pos] + "        env:\n" + entries + acceptedWorkflow[pos:]
	}

	t.Fatalf("the model job step %q ships neither an env: block nor a run: script, so the fixture's shape changed", step)

	return ""
}

// auditModelStepBounds returns doc's lines and the bounds [start, end) of the
// model job's step named step: start at its "      - name:" line and end at
// the next step's head or at the next job. It fails when the model job does
// not hold the step exactly once.
func auditModelStepBounds(t *testing.T, doc, step string) ([]string, int, int) {
	t.Helper()

	lines := strings.Split(doc, "\n")

	model := slices.Index(lines, "  model:")
	if model < 0 {
		t.Fatalf("the workflow holds no model job, want the model job's step %q", step)
	}

	publish := len(lines)
	for i := model + 1; i < len(lines); i++ {
		if lines[i] == "  publish:" {
			publish = i

			break
		}
	}

	head := "      - name: " + step
	start := -1

	for i := model + 1; i < publish; i++ {
		if lines[i] == head {
			if start >= 0 {
				t.Fatalf("the model job holds the step %q more than once, want exactly once", step)
			}

			start = i
		}
	}

	if start < 0 {
		t.Fatalf("the model job holds no step %q, want the step's block", step)
	}

	end := publish
	for i := start + 1; i < publish; i++ {
		if strings.HasPrefix(lines[i], "      - name: ") {
			end = i

			break
		}
	}

	return lines, start, end
}

// auditEditModelStep returns doc with the model job's step named step passed
// through edit over its lines and bounds [start, end), joined back.
func auditEditModelStep(t *testing.T, doc, step string, edit func([]string, int, int) []string) string {
	t.Helper()

	lines, start, end := auditModelStepBounds(t, doc, step)

	return strings.Join(edit(lines, start, end), "\n")
}

// auditInsertLines returns lines with added inserted at index at, leaving the
// caller's slice unchanged.
func auditInsertLines(lines []string, at int, added ...string) []string {
	out := make([]string, 0, len(lines)+len(added))
	out = append(out, lines[:at]...)
	out = append(out, added...)
	out = append(out, lines[at:]...)

	return out
}

// auditLastCodeLine returns the index of the last non-blank, non-comment line
// in [start, end), or start when there is none.
func auditLastCodeLine(lines []string, start, end int) int {
	last := start

	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		last = i
	}

	return last
}

// TestAuditWorkflowRefusesAGoRecordWithoutTheOfflinePrefix pins issue #1071
// round 2 part B: the wrapper build step's two records of the Go it runs are
// go commands after the module download, so each carries GOFLAGS=-mod=readonly
// and GOPROXY=off like every other go command; the check has no exemption for
// them.
func TestAuditWorkflowRefusesAGoRecordWithoutTheOfflinePrefix(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct {
		name string
		old  string
		new  string
	}{
		{
			name: "a go env GOROOT record without the offline prefix",
			old:  `goroot="$(GOFLAGS=-mod=readonly GOPROXY=off go env GOROOT)"`,
			new:  `goroot="$(go env GOROOT)"`,
		},
		{
			name: "a go version record without the offline prefix",
			old:  `go_version="$(GOFLAGS=-mod=readonly GOPROXY=off go version)"`,
			new:  `go_version="$(go version)"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, "          "+tc.old+"\n", "          "+tc.new+"\n")

			messages := check.AuditWorkflow([]byte(doc))
			auditRequireRefusal(t, messages, []string{"runs a Go command after the module download without GOFLAGS=-mod=readonly"},
				"a model job step recording its Go without GOFLAGS=-mod=readonly: "+tc.new)
			auditRequireRefusal(t, messages, []string{"runs a Go command after the module download without GOPROXY=off"},
				"a model job step recording its Go without GOPROXY=off: "+tc.new)
		})
	}
}

// TestAuditWorkflowRefusesBackgroundLaunchesInTheModelJob pins issue #1071 part
// 3a and round 2: every sudo-capable step of the model job - each step before
// the hardening step that removes the runner user's sudo rule - refuses a
// background process or a construct that could hide one. Each refusal names
// "background". The accepted shape has none, and &&, 2>&1, >&2, &>, |&, pure
// arithmetic, single-quoted text and a background launch after the hardening
// step or in another job stay accepted.
func TestAuditWorkflowRefusesBackgroundLaunchesInTheModelJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	refused := []struct {
		name  string
		lines []string
	}{
		{name: "an ampersand command terminator", lines: []string{"sleep 1 &"}},
		{name: "an ampersand terminator after a redirect", lines: []string{"echo ok > /dev/null &"}},
		{name: "nohup starting a command", lines: []string{"nohup sleep 1"}},
		{name: "setsid starting a command", lines: []string{"setsid sleep 1"}},
		{name: "disown", lines: []string{"disown"}},
		{name: "bash -c running quoted code", lines: []string{"bash -c 'sleep 1 &'"}},
		{name: "sh -c running quoted code", lines: []string{"sh -c 'sleep 1 &'"}},
		{name: "a shell wrapper under sudo", lines: []string{"/usr/bin/sudo sh -c 'true'"}},
		{name: "eval running quoted code", lines: []string{"eval 'sleep 1 &'"}},
		{name: "eval running a bare word", lines: []string{"eval true"}},
		{name: "source running a script", lines: []string{"source ./x.sh"}},
		{name: "dot running a script", lines: []string{". ./x.sh"}},
		{name: "an arithmetic command holding a subshell launch", lines: []string{"((true) ; sleep 1 & (true))"}},
		{name: "an arithmetic assignment holding a subshell launch", lines: []string{"x=$((true) ; sleep 1 & (true))"}},
		{name: "an arithmetic expansion with a command substitution launch", lines: []string{"x=$(( $(sleep 1 & echo 0) + 1 ))"}},
		{name: "a single quote left open across lines", lines: []string{"echo 'open", "'; sleep 1 & echo '"}},
		{name: "sudo -b launching a command", lines: []string{"/usr/bin/sudo -b true"}},
		{name: "sudo --background launching a command", lines: []string{"/usr/bin/sudo --background true"}},
		{name: "systemd-run launching a command", lines: []string{"systemd-run true"}},
		{name: "start-stop-daemon launching a command", lines: []string{"start-stop-daemon --start --background --exec /bin/true"}},
		{name: "at launching a queued command", lines: []string{"echo true | at now"}},
		{name: "batch launching a queued command", lines: []string{"batch"}},
		{name: "screen starting a detached session", lines: []string{"screen -dm true"}},
		{name: "tmux starting a detached session", lines: []string{"tmux new -d true"}},
		{name: "daemon launching a command", lines: []string{"daemon true"}},
		{name: "coproc starting a command", lines: []string{"coproc true"}},
		{name: "nohup by its absolute path", lines: []string{"/usr/bin/nohup true"}},
		{name: "a split nohup keyword", lines: []string{"n'ohup' true"}},
		{name: "an escaped nohup keyword", lines: []string{`\nohup true`}},
		{name: "a double-quoted ampersand kept as a false refusal", lines: []string{`echo "a & b"`}},
		{name: "a bare nohup word kept as a false refusal", lines: []string{"echo nohup"}},
		{name: "a trailing comment holding an ampersand kept as a false refusal", lines: []string{"echo ok # R&D"}},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWithLines(t, acceptedWorkflow, tc.lines...)

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{"background"},
				"a model job step launching or hiding a background process with "+strings.Join(tc.lines, " / "))
		})
	}

	acceptedLines := []struct {
		name string
		line string
	}{
		{name: "a chained &&", line: "echo ok && echo ok"},
		{name: "a 2>&1 redirection", line: "echo ok 2>&1"},
		{name: "a >&2 redirection", line: "echo err >&2"},
		{name: "a &> redirection", line: "echo ok &> /dev/null"},
		{name: "a |& pipe", line: "echo ok |& cat"},
		{name: "single-quoted text", line: "echo 'a b'"},
	}

	seen := make(map[string]bool, len(accepted))
	for _, m := range accepted {
		seen[auditLineNumber.ReplaceAllString(m, "(line)")] = true
	}

	requireNoNew := func(t *testing.T, doc, what string) {
		t.Helper()

		for _, m := range check.AuditWorkflow([]byte(doc)) {
			if !seen[auditLineNumber.ReplaceAllString(m, "(line)")] {
				t.Errorf("AuditWorkflow() = %q, want no new refusal for %s: &&, 2>&1, >&2, &>, |&, pure arithmetic, single-quoted text and a background launch outside a sudo-capable model job step are no background launch (issue #1071)", m, what)
			}
		}
	}

	// A row that adds a line to one of the thirteen pinned pre-hardening steps
	// also draws the pinned-script refusal; the background rule stays its
	// second layer, so such a row asserts no new message naming a background
	// launch alone.
	requireNoNewBackground := func(t *testing.T, doc, what string) {
		t.Helper()

		for _, m := range check.AuditWorkflow([]byte(doc)) {
			if !seen[auditLineNumber.ReplaceAllString(m, "(line)")] && strings.Contains(m, "background") {
				t.Errorf("AuditWorkflow() = %q, want no new refusal naming a background launch for %s: &&, 2>&1, >&2, &>, |&, single-quoted text and a background launch outside a sudo-capable model job step are no background launch (issue #1071)", m, what)
			}
		}
	}

	for _, tc := range acceptedLines {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWith(t, acceptedWorkflow, tc.line)

			requireNoNewBackground(t, doc, "a model job step line "+tc.line)
		})
	}

	// A launch in a model job step after the hardening step left its numbers
	// behind is the hardening step's own pinned script, not this rule; and a
	// launch in another job is never the model job's.
	encryptAge := "          /srv/audit/tools/age --encrypt --recipient \"${AUDIT_PUBLISH_PUBLIC_KEY}\" --output \"${RUNNER_TEMP}/model-result.age\" \"${RUNNER_TEMP}/result.json\"\n"
	publishDecrypt := "          printf '%s\\n' \"${AUDIT_PUBLISH_PRIVATE_KEY}\" | \"${RUNNER_TEMP}/bin/age\" --decrypt --identity - --output \"${RUNNER_TEMP}/result.json\" \"${RUNNER_TEMP}/model-result/model-result.age\"\n"

	boundaries := []struct {
		name string
		old  string
		new  string
		step string
	}{
		{
			name: "a launch in a model job step after the hardening step",
			old:  encryptAge,
			new:  encryptAge + "          sleep 1 &\n",
			step: "Encrypt the audit's result to the publish key",
		},
		{
			name: "pure arithmetic with a bitwise and in a model job step after the hardening step",
			old:  encryptAge,
			new:  encryptAge + "          x=$(( 1 & 2 ))\n",
			step: "Encrypt the audit's result to the publish key",
		},
		{
			name: "a launch in a step of another job",
			old:  publishDecrypt,
			// A GNU coreutil the publish job checks, by its path: the rule of issue #577 refuses a bare
			// coreutil in every job, which is no part of what this case is about.
			new: publishDecrypt + "          /usr/bin/gnuls &\n",
		},
	}

	for _, tc := range boundaries {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, tc.old, tc.new)
			got := check.AuditWorkflow([]byte(doc))

			if tc.step == "" {
				requireNoNew(t, doc, tc.name)

				return
			}

			// The added line is now refused by its step's pinned script; the
			// background rule stays the second layer and must not name a
			// background launch on that fresh refusal.
			auditRequireNewRefusal(t, accepted, got, []string{tc.step}, tc.name)

			for _, m := range auditFreshMessages(accepted, got) {
				if strings.Contains(m, "background") {
					t.Errorf("AuditWorkflow() = %q, want no fresh refusal naming a background launch for %s: the pinned script refuses the added line (issue #1077 part 2)", m, tc.name)
				}
			}
		})
	}
}

// TestAuditWorkflowAllowsOnlyListedCommandsInTheModelJob pins issue #1071
// round 3: the model job's sudo-capable steps that are not pinned line by line
// run only commands on a short allow list of the commands those steps run
// today, and every other command word is refused with a message naming the
// allow list. The deny-list background rule stays as a second layer, so a line
// that hides a background launcher is refused too. Each refusal is read on the
// Go modules download step, whose own command stays, so the spec's "runs no
// ..." can never stand in for the rule.
func TestAuditWorkflowAllowsOnlyListedCommandsInTheModelJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	seen := make(map[string]bool, len(accepted))
	for _, m := range accepted {
		seen[auditLineNumber.ReplaceAllString(m, "(line)")] = true
	}

	requireNoNew := func(t *testing.T, doc, what string) {
		t.Helper()

		for _, m := range check.AuditWorkflow([]byte(doc)) {
			if !seen[auditLineNumber.ReplaceAllString(m, "(line)")] {
				t.Errorf("AuditWorkflow() = %q, want no new refusal for %s: the commands are on the model job's allow list or outside its sudo-capable unpinned steps (issue #1071)", m, what)
			}
		}
	}

	// A row that adds a line to one of the eight pinned steps also draws the
	// pinned-script refusal; the allow list stays its second layer, so such a
	// row asserts no new message naming the allow list alone.
	requireNoNewAllowList := func(t *testing.T, doc, what string) {
		t.Helper()

		for _, m := range check.AuditWorkflow([]byte(doc)) {
			if !seen[auditLineNumber.ReplaceAllString(m, "(line)")] && strings.Contains(m, "allow list") {
				t.Errorf("AuditWorkflow() = %q, want no new refusal naming the allow list for %s: the commands are on the model job's allow list (issue #1071)", m, what)
			}
		}
	}

	refused := []struct {
		name  string
		lines []string
	}{
		{name: "a redirect before at", lines: []string{"</dev/null at now"}},
		{name: "a stderr redirect before at", lines: []string{"2>/dev/null at now"}},
		{name: "a stdout redirect before at", lines: []string{"> /dev/null at now"}},
		{name: "a redirect before bash -c", lines: []string{"2>/dev/null bash -c 'sleep 1 &'"}},
		{name: "a redirect before sudo -b", lines: []string{"2>/dev/null /usr/bin/sudo -b true"}},
		{name: "env running at", lines: []string{"env at now"}},
		{name: "env with an assignment running at", lines: []string{"/usr/bin/env FOO=1 at now"}},
		{name: "timeout running at", lines: []string{"timeout 5 at now"}},
		{name: "nice running at", lines: []string{"nice at now"}},
		{name: "nice with an option running at", lines: []string{"nice -n 10 at now"}},
		{name: "xargs running at", lines: []string{"xargs at now"}},
		{name: "find -exec running at", lines: []string{`find . -exec at now \;`}},
		{name: "find -execdir running true", lines: []string{`find . -execdir true \;`}},
		{name: "exec with a name running at", lines: []string{"exec -a n at now"}},
		{name: "command running at", lines: []string{"command at now"}},
		{name: "builtin running eval", lines: []string{"builtin eval x"}},
		{name: "sudo with a long user option", lines: []string{"/usr/bin/sudo --user root at now"}},
		{name: "sudo with a short user option", lines: []string{"/usr/bin/sudo -nu root at now"}},
		{name: "sudo with a short user option running a shell", lines: []string{"/usr/bin/sudo -nu root sh -c x"}},
		{name: "sudo -i", lines: []string{"/usr/bin/sudo -i"}},
		{name: "sudo -s", lines: []string{"/usr/bin/sudo -s true"}},
		{name: "sudo running env", lines: []string{"/usr/bin/sudo env at now"}},
		{name: "ANSI-C quoted at", lines: []string{"$'at' now"}},
		{name: "ANSI-C quoted systemd-run", lines: []string{"$'systemd-run' sleep 9"}},
		{name: "ANSI-C quoted nohup", lines: []string{"$'nohup' sleep 9"}},
		{name: "a variable as the command word", lines: []string{"c=at; $c now"}},
		{name: "a double-quoted variable as the command word", lines: []string{`"$c" now`}},
		{name: "a braced variable as the command word", lines: []string{"${c} now"}},
		{name: "a pipeline into bash", lines: []string{"echo 'sleep 9 &' | bash"}},
		{name: "a pipeline into sh", lines: []string{`printf 'sleep 1 &\n' | sh`}},
		{name: "a here-string into bash", lines: []string{"bash <<< 'sleep 9 &'"}},
		{name: "sh reading a file on stdin", lines: []string{"sh -s < f"}},
		{name: "bash running a script", lines: []string{"bash ./x.sh"}},
		{name: "dash -c", lines: []string{"dash -c 'sleep 1 &'"}},
		{name: "busybox sh -c", lines: []string{"busybox sh -c x"}},
		{name: "zsh -c", lines: []string{"zsh -c x"}},
		{name: "ksh -c", lines: []string{"ksh -c x"}},
		{name: "python3 -c", lines: []string{"python3 -c x"}},
		{name: "perl -e", lines: []string{"perl -e x"}},
		{name: "su -c", lines: []string{"su -c x root"}},
		{name: "runuser", lines: []string{"runuser -u root true"}},
		{name: "trap", lines: []string{"trap 'sleep 9 &' EXIT"}},
		{name: "dbus-daemon --fork", lines: []string{"dbus-daemon --fork"}},
		{name: "ssh-agent -s", lines: []string{"ssh-agent -s"}},
		{name: "an assignment with quoted whitespace before bash -c", lines: []string{`X="a b" bash -c 'sleep 1 &'`}},
		{name: "a trailing continuation in sh -c", lines: []string{`sh -\`, `c 'sleep 1 &'`}},
		{name: "a trailing continuation in nohup", lines: []string{`no\`, `hup sleep 1`}},
		{name: "a trailing continuation in at", lines: []string{`a\`, `t now`}},
		{name: "a backtick inside arithmetic", lines: []string{"x=$(( `sleep 1 &` + 1 ))"}},
		{name: "bare sudo true", lines: []string{"sudo true"}},
		{name: "a bare install under absolute sudo", lines: []string{"/usr/bin/sudo install x y"}},
		{name: "a bare chmod under absolute sudo", lines: []string{"/usr/bin/sudo chmod 0 x"}},
		{name: "a bare grep command word", lines: []string{"grep x f"}},
		{name: "go run", lines: []string{"go run ./x"}},
		{name: "go generate", lines: []string{"go generate ./..."}},
		{name: "go tool", lines: []string{"go tool x"}},
		{name: "go vet with -vettool", lines: []string{"go vet -vettool=x ./..."}},
		{name: "go test with -exec", lines: []string{"go test -exec x ./..."}},
		{name: "go build with -toolexec", lines: []string{"go build -toolexec x ./..."}},
		{name: "go build with -overlay", lines: []string{"go build -overlay=x ./..."}},
		{name: "tar with --to-command", lines: []string{"tar --to-command=x -xf f"}},
		{name: "tar with -I", lines: []string{"tar -I x -xf f"}},
		{name: "tar with --use-compress-program", lines: []string{"tar --use-compress-program=x -xf f"}},
		{name: "tar with --checkpoint-action=exec", lines: []string{"tar --checkpoint-action=exec=x -xf f"}},
		{name: "tar with --info-script", lines: []string{"tar --info-script=x -xf f"}},
		{name: "tar with -F", lines: []string{"tar -F x -xf f"}},
		{name: "tar with --new-volume-script", lines: []string{"tar --new-volume-script=x -xf f"}},
		{name: "gh extension install", lines: []string{"gh extension install x"}},
		{name: "gh extension subcommand", lines: []string{"gh x-ext"}},
		{name: "gh alias set with a shell alias", lines: []string{"gh alias set a '!sh'"}},
		{name: "curl with -K", lines: []string{"curl -K x"}},
		{name: "curl with --config", lines: []string{"curl --config x"}},
		{name: "GOFLAGS with a value not on the assignment allow list", lines: []string{"GOFLAGS=-toolexec=x go build ./x"}},
		{name: "PATH assigned a value", lines: []string{"PATH=/tmp go mod download"}},
		{name: "TAR_OPTIONS assigned a value", lines: []string{"TAR_OPTIONS=--to-command=x tar -xf f"}},
		{name: "printf -v setting a variable", lines: []string{"printf -v PATH x"}},
		{name: "a go argument that starts with a lower-case expansion", lines: []string{"o=-toolexec=x; go build \"${o}\" ./x"}},
		{name: "a go build option value starting with a lower-case expansion", lines: []string{"go build -o x \"${p}\""}},
		{name: "a tar argument that starts with a lower-case expansion", lines: []string{"tar -xf f \"${m}\""}},
		{name: "tar with an abbreviated long option", lines: []string{"tar --to-comm=x -xf f"}},
		{name: "tar with -I in a short option cluster", lines: []string{"tar -xIf x f"}},
		{name: "tar with old-style first-argument options", lines: []string{"tar xFf x f"}},
		{name: "curl with -K in a short option cluster", lines: []string{"curl -sK x"}},
		{name: "gh api with an option", lines: []string{"gh api -X DELETE x"}},
		{name: "go env with -w", lines: []string{"go env -w GOFLAGS=-toolexec=x"}},
		{name: "go mod tidy", lines: []string{"go mod tidy"}},
		{name: "bare go", lines: []string{"go"}},
		{name: "go -C build", lines: []string{"go -C x build"}},
		{name: "sudo running install with a setuid mode", lines: []string{`/usr/bin/sudo /usr/bin/install -m 4755 /usr/bin/id /usr/local/bin/rid`}},
		{name: "sudo running install into /etc/sudoers.d", lines: []string{`/usr/bin/sudo /usr/bin/install -m 0440 "${RUNNER_TEMP}/x" /etc/sudoers.d/zz`}},
		{name: "sudo running dpkg on another package", lines: []string{`/usr/bin/sudo /usr/bin/dpkg -i "${RUNNER_TEMP}/evil.deb"`}},
		{name: "sudo running apparmor_parser on another profile", lines: []string{`/usr/bin/sudo /usr/sbin/apparmor_parser -r "${RUNNER_TEMP}/other.apparmor"`}},
		{name: "sudo -n running an absolute true", lines: []string{`/usr/bin/sudo -n /usr/bin/true`}},
		{name: "an arithmetic expansion hiding a sudo call", lines: []string{`echo $((/usr/bin/sudo -n /usr/bin/env id) )`, `/usr/bin/bash -x`}},
		{name: "a single-quoted array hiding a bash call and an arithmetic expansion", lines: []string{`v='a[$(/usr/bin/bash -x)]'`, `echo $((v))`}},
		{name: "a [[ ]] equality comparison", lines: []string{`[[ $v -eq 0 ]]`}},
		{name: "a [[ ]] inequality comparison", lines: []string{`[[ $v -ne 0 ]]`}},
		{name: "a [[ ]] less-than comparison", lines: []string{`[[ $v -lt 0 ]]`}},
		{name: "a [[ ]] less-or-equal comparison", lines: []string{`[[ $v -le 0 ]]`}},
		{name: "a [[ ]] greater-than comparison", lines: []string{`[[ $v -gt 0 ]]`}},
		{name: "a [[ ]] greater-or-equal comparison", lines: []string{`[[ $v -ge 0 ]]`}},
		{name: "a braced variable offset", lines: []string{`echo "${x:v}"`}},
		{name: "a braced array subscript", lines: []string{`echo "${arr[v]}"`}},
		{name: "an indirect expansion of a variable", lines: []string{`echo "${!v}"`}},
		{name: "a [[ ]] -v subscript", lines: []string{`[[ -v a[0] ]]`}},
		{name: "an array subscript assignment with a literal subscript", lines: []string{`a[x]=1`}},
		{name: "an array subscript assignment with a variable subscript", lines: []string{`a[$x]=1`}},
		{name: "an array subscript append", lines: []string{`a[x]+=1`}},
		{name: "test -v with a quoted array subscript", lines: []string{`test -v "a[x]"`}},
		{name: "[ -v with a quoted array subscript", lines: []string{`[ -v "a[x]" ]`}},
		{name: "test -v with a backslash-escaped v", lines: []string{`test -\v "a[x]"`}},
		{name: "[ -v with the v in split quotes", lines: []string{`[ -""v "a[x]" ]`}},
		{name: "test -v with a single-quoted v", lines: []string{`test -'v' "a[x]"`}},
		{name: "test -v with an ANSI-C-quoted v", lines: []string{`test $'-v' "a[x]"`}},
		{name: "[ -v with a locale-quoted v", lines: []string{`[ $"-v" "a[x]" ]`}},
		{name: "[[ ]] -v with a backslash-escaped v", lines: []string{`[[ -\v a[0] ]]`}},
		{name: "[[ ]] -v with a double-quoted v", lines: []string{`[[ -"v" a[0] ]]`}},
		{name: "[[ ]] -v with a single-quoted v", lines: []string{`[[ -'v' a[0] ]]`}},
		{name: "[[ ]] -v with split quotes", lines: []string{`[[ -""v a[0] ]]`}},
		{name: "[[ ]] -v with the whole option quoted", lines: []string{`[[ "-v" a[0] ]]`}},
		{name: "[[ ]] -v with an ANSI-C-quoted option", lines: []string{`[[ $'-v' a[0] ]]`}},
		{name: "test -v hidden in an unquoted brace list", lines: []string{`test {-v,'a[$(id)]'}`}},
		{name: "test -v hidden in a default expansion", lines: []string{`test "${u:--v}" 'a[$(id)]'`}},
		{name: "test -v from a variable assigned a word starting with -", lines: []string{`x=-v; test "$x" 'a[0]'`}},
		{name: "test -v from a variable expansion inside the option", lines: []string{`x=v; test -$x 'a[0]'`}},
		{name: "[ -v hidden in an unquoted brace list", lines: []string{`[ {-v,'a[$(id)]'} ]`}},
		{name: "[[ ]] -v hidden in a default expansion", lines: []string{`[[ "${u:--v}" a[0] ]]`}},
		{name: "[ -v from a variable assigned a word starting with -", lines: []string{`x=-v; [ "$x" 'a[0]' ]`}},
		{name: "[[ ]] -v from a variable expansion inside the option", lines: []string{`x=v; [[ -$x a[0] ]]`}},
		{name: "[ with a tilde where test reads its operator", lines: []string{`[ ~ 'a[0]' ]`}},
		{name: "test with ~+ where test reads its operator", lines: []string{`test ~+ 'a[0]'`}},
		{name: "test with ~- where test reads its operator", lines: []string{`test ~- 'a[0]'`}},
		{name: "[ with an expansion where test reads its operator before a quoted closing bracket", lines: []string{`[ "$x" = "]"`}},
		{name: "let", lines: []string{"let v"}},
		{name: "an old-style arithmetic expansion", lines: []string{`echo $[v]`}},
		{name: "an arithmetic command", lines: []string{"((v))"}},
		{name: "pure arithmetic with a bitwise and in a sudo-capable step", lines: []string{`x=$(( 1 & 2 ))`}},
		{name: "a function defined with () hiding sudo", lines: []string{`echo() { /usr/bin/sudo -n /usr/bin/env id; }`, `echo`}},
		{name: "a function defined with a space before () hiding bash", lines: []string{`true () { /usr/bin/bash -x; }`, `true`}},
		{name: "a function defined with the function keyword", lines: []string{`function f { true; }`}},
		{name: "sudo -n with no command", lines: []string{`/usr/bin/sudo -n`}},
		{name: "sudo -n with no command after a pipe", lines: []string{`echo x | /usr/bin/sudo -n`}},
		{name: "sudo with no command", lines: []string{`/usr/bin/sudo`}},
		{name: "go build with a brace expansion argument", lines: []string{`go build {-toolexec=sh,./x}`}},
		{name: "go build with a brace range argument", lines: []string{`go build {a..b}`}},
		{name: "tar with a brace expansion argument", lines: []string{`tar -xf f {-I,/bin/sh}`}},
		{name: "gh api with a brace expansion argument", lines: []string{`gh api {-X,DELETE,x}`}},
		{name: "printf with a brace expansion argument", lines: []string{`printf {-v,PATH,x}`}},
		{name: "curl with a brace expansion argument", lines: []string{`curl {-K,x}`}},
		{name: "go with an unquoted expansion after a prefix", lines: []string{`go build x${IFS}-toolexec=sh`}},
		{name: "go with an unquoted IFS expansion at the start", lines: []string{`go build ${IFS}-toolexec=sh`}},
		{name: "go with an unquoted lower-case expansion after a prefix", lines: []string{`x=' -toolexec=sh'; go build x$x ./x`}},
		{name: "gh api with an unquoted expansion after a prefix", lines: []string{`gh api x${IFS}-X`}},
		{name: "tar with an unquoted expansion after a prefix", lines: []string{`tar -xf f x${m}`}},
		{name: "printf with an unquoted expansion after a prefix", lines: []string{`printf %s x${v}`}},
		{name: "printf with an unquoted IFS expansion at the start", lines: []string{`printf ${IFS}-v x`}},
		{name: "curl with an unquoted expansion after a prefix", lines: []string{`curl -o x${y} https://example.com/x`}},
		{name: "curl with an unquoted IFS expansion at the start", lines: []string{`curl ${IFS}-K x`}},
		{name: "curl with an argument that starts with a lower-case expansion", lines: []string{`o=-K${RUNNER_TEMP}/cfg; curl -fsSLo "${RUNNER_TEMP}/x" "https://example.com/x" "${o}"`}},
		{name: "curl with -o first in a cluster ending in o", lines: []string{`o=-Kx; curl -oo "${o}" "https://example.com/x"`}},
		{name: "curl with -o first in a cluster with another trailing o", lines: []string{`o=-Kx; curl -oxo "${o}" "https://example.com/x"`}},
		{name: "curl with -o first in an -ofsSLo cluster", lines: []string{`o=-Kx; curl -ofsSLo "${o}" "https://example.com/x"`}},
		{name: "curl with no o option before a lower-case expansion", lines: []string{`o=-Kx; curl -fsSL "${o}" "https://example.com/x"`}},
		{name: "curl with -o first followed by flags before a lower-case expansion", lines: []string{`o=-Kx; curl -ofsSL "${o}" "https://example.com/x"`}},
		{name: "git in the modules step with an alias override", lines: []string{`/usr/bin/git -c alias.x='!python3' x`}},
		{name: "an assignment default in a braced expansion of GOFLAGS", lines: []string{`echo "${GOFLAGS:=-toolexec=sh}"`}},
		{name: "an assignment in a braced expansion of TAR_OPTIONS", lines: []string{`: "${TAR_OPTIONS=--to-command=sh}"`}},
		{name: "an assignment in a braced expansion of TAR_OPTIONS with echo", lines: []string{`echo "${TAR_OPTIONS=--to-command=sh}"`}},
		{name: "an assignment default in a braced expansion of a lower-case name", lines: []string{`echo "${v:=x}"`}},
		{name: "a required-value expansion of GOFLAGS", lines: []string{`echo "${GOFLAGS:?-toolexec=sh}"`}},
		{name: "a required-value expansion of a lower-case name", lines: []string{`echo "${v?x}"`}},
		{name: "a multi-line true array hiding an arithmetic command", lines: []string{`true='a[$(/usr/bin/true)]'`, `for ((true; true; true)); do`, `true`, `done`}},
		{name: "an array subscript assignment with a command-name subscript", lines: []string{`arr[true]=x`}},
		{name: "a standalone IFS= assignment", lines: []string{`IFS=`}},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWithLines(t, acceptedWorkflow, tc.lines...)

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{"allow list"},
				"a model job step line "+strings.Join(tc.lines, " / "))
		})
	}

	refusedCoreutils := []struct {
		name  string
		lines []string
	}{
		{name: "a coreutils loop over sudo", lines: []string{"for tool in sudo; do", `/usr/bin/gnu${tool} /usr/bin/env id`, "done"}},
		{name: "a coreutils loop over bash", lines: []string{"for tool in bash; do", `/usr/bin/gnu${tool} -x`, "done"}},
		{name: "the coreutils word outside its loop", lines: []string{`/usr/bin/gnu${tool} --version`}},
		{name: "the coreutils header with one extra name", lines: []string{"for tool in base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc bash; do"}},
	}

	for _, tc := range refusedCoreutils {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditCoreutilsStepWithLines(t, acceptedWorkflow, tc.lines...)

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{"allow list"},
				"a GNU coreutils step line "+strings.Join(tc.lines, " / "))
		})
	}

	const shippedCoreutilsLoop = "          for tool in base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc; do\n" +
		"            /usr/bin/dpkg-query -S \"/usr/bin/gnu${tool}\" | /usr/bin/grep -x \"gnu-coreutils: /usr/bin/gnu${tool}\" >/dev/null\n" +
		"            resolved=\"$(/usr/bin/gnureadlink -f \"/usr/bin/gnu${tool}\")\"\n" +
		"            if [ \"${resolved}\" != \"/usr/bin/gnu${tool}\" ]; then\n" +
		"              echo \"::error title=Audit model::/usr/bin/gnu${tool} is not its own path: see runbook step 11\"\n" +
		"              exit 1\n" +
		"            fi\n" +
		"            version=\"$(/usr/bin/gnu${tool} --version)\"\n" +
		"            case \"${version%%$'\\n'*}\" in\n" +
		"              *\"(GNU coreutils)\"*) ;;\n" +
		"              *)\n" +
		"                echo \"::error title=Audit model::/usr/bin/gnu${tool} is not GNU coreutils' (ADR 0040): see runbook step 11\"\n" +
		"                exit 1\n" +
		"                ;;\n" +
		"            esac\n" +
		"          done\n"

	refusedCoreutilsLoops := []struct {
		name string
		old  string
		new  string
	}{
		{
			name: "the shipped coreutils loop over sh with a -c body",
			old:  shippedCoreutilsLoop,
			new: "          for tool in sh; do\n" +
				"            /usr/bin/gnu${tool} -c 'at now'\n" +
				"          done\n",
		},
		{
			name: "the shipped coreutils loop with a -c body",
			old:  shippedCoreutilsLoop,
			new: "          for tool in base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc; do\n" +
				"            /usr/bin/gnu${tool} -c x\n" +
				"          done\n",
		},
	}

	for _, tc := range refusedCoreutilsLoops {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, tc.old, tc.new)

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{"allow list"},
				"a GNU coreutils loop "+tc.name)
		})
	}

	refusedModelEnv := []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "GOFLAGS in the modules step",
			doc:  auditModulesStepWithEnv(t, acceptedWorkflow, "          GOFLAGS: -toolexec=sh\n"),
			want: []string{"in its env:", "GOFLAGS"},
		},
		{
			name: "TAR_OPTIONS in Install the pinned tools",
			doc:  auditInstallStepWithEnv(t, acceptedWorkflow, "          TAR_OPTIONS: --to-command=sh\n"),
			want: []string{"in its env:", "TAR_OPTIONS"},
		},
		{
			name: "PATH in the modules step",
			doc:  auditModulesStepWithEnv(t, acceptedWorkflow, "          PATH: /tmp\n"),
			want: []string{"in its env:", "PATH"},
		},
		{
			name: "BUBBLEWRAP_VERSION with a command separator",
			doc: mutate(t, acceptedWorkflow,
				"          BUBBLEWRAP_VERSION: 0.11.1-1ubuntu0.3\n",
				"          BUBBLEWRAP_VERSION: 0.9.0-2; sh\n"),
			want: []string{"in its env:", "BUBBLEWRAP_VERSION"},
		},
		{
			name: "BUBBLEWRAP_VERSION with a command substitution",
			doc: mutate(t, acceptedWorkflow,
				"          BUBBLEWRAP_VERSION: 0.11.1-1ubuntu0.3\n",
				"          BUBBLEWRAP_VERSION: $(sh)\n"),
			want: []string{"in its env:", "BUBBLEWRAP_VERSION"},
		},
		{
			name: "BUBBLEWRAP_DEB_SHA256 with a non-hex value",
			doc: mutate(t, acceptedWorkflow,
				"          BUBBLEWRAP_DEB_SHA256: \"d3a6c1b6b0e0474eaed6dbd055c0d601fd875af153976a0dc4aae75f4ea10868\"\n",
				"          BUBBLEWRAP_DEB_SHA256: \"not-hex\"\n"),
			want: []string{"in its env:", "BUBBLEWRAP_DEB_SHA256"},
		},
		{
			name: "CLAUDE_CODE_PIN_VERSION with another expression",
			doc: mutate(t, acceptedWorkflow,
				"          CLAUDE_CODE_PIN_VERSION: ${{ steps.claude-code-pin.outputs.version }}\n"+
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n",
				"          CLAUDE_CODE_PIN_VERSION: ${{ steps.claude-code-pin.outputs.integrity }}\n"+
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n"),
			want: []string{"in its env:", "CLAUDE_CODE_PIN_VERSION"},
		},
		{
			name: "CLAUDE_CODE_PIN_INTEGRITY with another expression",
			doc: mutate(t, acceptedWorkflow,
				"          CLAUDE_CODE_PIN_VERSION: ${{ steps.claude-code-pin.outputs.version }}\n"+
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n",
				"          CLAUDE_CODE_PIN_VERSION: ${{ steps.claude-code-pin.outputs.version }}\n"+
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.version }}\n"),
			want: []string{"in its env:", "CLAUDE_CODE_PIN_INTEGRITY"},
		},
		{
			name: "CLAUDE_CODE_PIN_INTEGRITY in the model step with another value",
			doc: mutate(t, acceptedWorkflow,
				"          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"+
					"          CLAUDE_CODE_PIN_INTEGRITY: ${{ steps.claude-code-pin.outputs.integrity }}\n",
				"          CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n"+
					"          CLAUDE_CODE_PIN_INTEGRITY: sha512-other\n"),
			want: []string{"CLAUDE_CODE_PIN_INTEGRITY"},
		},
		{
			name: "GH_TOKEN in the artifacts list step with another expression",
			doc: mutate(t, acceptedWorkflow,
				"      - name: List the run's artifacts and download the checks' ciphertext\n"+auditPrivilegedShellLine+"        timeout-minutes: 5\n        env:\n          GH_TOKEN: ${{ github.token }}\n",
				"      - name: List the run's artifacts and download the checks' ciphertext\n"+auditPrivilegedShellLine+"        timeout-minutes: 5\n        env:\n          GH_TOKEN: ${{ github.sha }}\n"),
			want: []string{"in its env:", "GH_TOKEN"},
		},
	}

	for _, tc := range refusedModelEnv {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want,
				"a model job step setting an env variable outside its allow list: "+tc.name)
		})
	}

	acceptedModelEnv := []struct {
		name string
		doc  string
	}{
		{
			name: "BUBBLEWRAP_VERSION with a plain bump",
			doc: mutate(t, acceptedWorkflow,
				"          BUBBLEWRAP_VERSION: 0.11.1-1ubuntu0.3\n",
				"          BUBBLEWRAP_VERSION: 0.9.0-2\n"),
		},
		{
			name: "BUBBLEWRAP_DEB_SHA256 with another 64-hex value",
			doc: mutate(t, acceptedWorkflow,
				"          BUBBLEWRAP_DEB_SHA256: \"d3a6c1b6b0e0474eaed6dbd055c0d601fd875af153976a0dc4aae75f4ea10868\"\n",
				"          BUBBLEWRAP_DEB_SHA256: \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\n"),
		},
	}

	for _, tc := range acceptedModelEnv {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			requireNoNew(t, tc.doc, "a model job step env value of a safe shape: "+tc.name)
		})
	}

	acceptedLines := []struct {
		name  string
		lines []string
	}{
		{name: "a guarded curl download", lines: []string{
			`curl -fsSLo "${RUNNER_TEMP}/bubblewrap.deb" "https://archive.ubuntu.com/ubuntu/pool/main/b/bubblewrap/bubblewrap_${BUBBLEWRAP_VERSION}_amd64.deb"`,
			`if ! echo "${BUBBLEWRAP_DEB_SHA256}  ${RUNNER_TEMP}/bubblewrap.deb" | /usr/bin/gnusha256sum --check --strict -; then`,
			`  echo "::error title=Audit model::bubblewrap's checksum differs from its pin: see runbook step 11"`,
			`  exit 1`,
			`fi`,
		}},
		{name: "curl with -fsSLo taking the next argument as its value", lines: []string{`o=file; curl -fsSLo "${o}" "https://example.com/x"`}},
		{name: "curl with -fo taking the next argument as its value", lines: []string{`o=file; curl -fo "${o}" "https://example.com/x"`}},
		{name: "curl with --output taking the next argument as its value", lines: []string{`o=file; curl --output "${o}" "https://example.com/x"`}},
		{name: "a jq read", lines: []string{`id="$(jq -er '.[] | select(.name == "checks-result") | .id' "${artifact}")"`}},
		{name: "mkdir -p", lines: []string{`/usr/bin/gnumkdir -p "${RUNNER_TEMP}/downloads"`}},
		{name: "echo", lines: []string{`echo "finished"`}},
		{name: "printf", lines: []string{`printf 'version=%s\n' "${version#version: }"`}},
		{name: "a test command", lines: []string{`[ -z "${version}" ] || [ -z "${integrity}" ]`}},
		{name: "a test word comparing expansions", lines: []string{`[ "${owners}" != "${want}" ]`}},
		{name: "a test word with a quoted tilde", lines: []string{`[ "~" 'a[0]' ]`}},
		{name: "[ with a quoted closing bracket after a binary operator", lines: []string{`[ 'a[0]' = "$x" "]"`}},
		{name: "an if block", lines: []string{`if [ -z "${version}" ]; then`, `echo "no version"`, `fi`}},
		{name: "an assignment with a command substitution", lines: []string{`version="$(/usr/bin/grep -E '^version: [0-9]+\.[0-9]+\.[0-9]+$' "${pin}" || true)"`}},
		{name: "a 2>&1 redirection", lines: []string{`echo ok 2>&1`}},
		{name: "a &> redirection", lines: []string{`echo ok &> /dev/null`}},
		{name: "go mod download", lines: []string{`go mod download`}},
		{name: "go env in a command substitution", lines: []string{`goroot="$(GOFLAGS=-mod=readonly GOPROXY=off go env GOROOT)"`}},
		{name: "go version", lines: []string{`go_version="$(GOFLAGS=-mod=readonly GOPROXY=off go version)"`}},
		{name: "go list", lines: []string{`gomod_go="$(GOWORK=off GOFLAGS=-mod=readonly GOPROXY=off go list -m -f '{{.GoVersion}}')" || gomod_go=""`}},
		{name: "go build audit-exec", lines: []string{`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-exec" ./ci/auditexec`}},
		{name: "go version -m", lines: []string{`GOFLAGS=-mod=readonly GOPROXY=off go version -m "${RUNNER_TEMP}/audit-gate" > "${RUNNER_TEMP}/audit-gate.version"`}},
		{name: "go build auditrun", lines: []string{`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/auditrun" ./ci/auditrun`}},
		{name: "go build auditpublish", lines: []string{`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/auditpublish" ./ci/auditpublish`}},
		{name: "GOWORK=off go list -m", lines: []string{`GOWORK=off go list -m`}},
		{name: "offline go build with a path in RUNNER_TEMP", lines: []string{`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/x" ./x`}},
		{name: "tar unpacking age", lines: []string{`tar -C "${dl}" -xzf "${dl}/age.tar.gz" age/age`}},
		{name: "tar listing the checks' types", lines: []string{`tar -tvf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.types"`}},
		{name: "tar listing the checks' names", lines: []string{`tar -tf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.names"`}},
		{name: "gh api", lines: []string{`gh api "repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip" > "${RUNNER_TEMP}/checks-result.zip"`}},
		{name: "a while IFS= read -r line loop", lines: []string{`while IFS= read -r line; do`, `echo "${line}"`, `done`}},
	}

	for _, tc := range acceptedLines {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWithLines(t, acceptedWorkflow, tc.lines...)

			requireNoNewAllowList(t, doc, "a model job step line "+strings.Join(tc.lines, " / "))
		})
	}

	acceptedSudo := []struct {
		name   string
		anchor string
		line   string
	}{
		{
			name:   "the shipped dpkg install line in Install the pinned tools",
			anchor: "          /usr/bin/sudo /usr/bin/dpkg -i \"${dl}/bubblewrap.deb\" \"${dl}/socat.deb\"\n",
			line:   `/usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`,
		},
		{
			name:   "the shipped apparmor_parser line in Load the AppArmor profile for bubblewrap",
			anchor: "          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n",
			line:   `/usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor`,
		},
		{
			name:   "the shipped checkout install line in Copy the checkout into the audit directory",
			anchor: "          /usr/bin/sudo /usr/bin/gnuinstall -d -o \"$(/usr/bin/gnuid -u)\" -g \"$(/usr/bin/gnuid -g)\" -m 0755 /srv/audit/checkout\n",
			line:   `/usr/bin/sudo /usr/bin/gnuinstall -d -o "$(/usr/bin/gnuid -u)" -g "$(/usr/bin/gnuid -g)" -m 0755 /srv/audit/checkout`,
		},
	}

	for _, tc := range acceptedSudo {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, tc.anchor, tc.anchor+"          "+tc.line+"\n")

			requireNoNewAllowList(t, doc, "the shipped sudo line "+tc.line)
		})
	}

	refusedSudoSteps := []struct {
		name string
		doc  string
	}{
		{
			name: "the shipped checkout install line in Download the Go modules",
			doc: auditModulesStepWithLines(t, acceptedWorkflow,
				`/usr/bin/sudo /usr/bin/gnuinstall -d -o "$(/usr/bin/gnuid -u)" -g "$(/usr/bin/gnuid -g)" -m 0755 /srv/audit/checkout`),
		},
		{
			name: "the shipped dpkg line in Load the AppArmor profile for bubblewrap",
			doc: mutate(t, acceptedWorkflow,
				"          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n",
				"          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n"+
					"          /usr/bin/sudo /usr/bin/dpkg -i \"${dl}/bubblewrap.deb\" \"${dl}/socat.deb\"\n"),
		},
		{
			name: "the shipped apparmor_parser line in Install the pinned tools",
			doc: mutate(t, acceptedWorkflow,
				"          /usr/bin/sudo /usr/bin/dpkg -i \"${dl}/bubblewrap.deb\" \"${dl}/socat.deb\"\n",
				"          /usr/bin/sudo /usr/bin/dpkg -i \"${dl}/bubblewrap.deb\" \"${dl}/socat.deb\"\n"+
					"          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n"),
		},
	}

	for _, tc := range refusedSudoSteps {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(tc.doc)), []string{"allow list"},
				"a shipped sudo line in the wrong model job step: "+tc.name)
		})
	}

	// An unlisted command in a model job step after the hardening step is left
	// to that step's own rules, and a step of another job is never the model
	// job's: the allow list holds only the sudo-capable model job steps that
	// are not pinned line by line.
	encryptAge := "          /srv/audit/tools/age --encrypt --recipient \"${AUDIT_PUBLISH_PUBLIC_KEY}\" --output \"${RUNNER_TEMP}/model-result.age\" \"${RUNNER_TEMP}/result.json\"\n"
	publishDecrypt := "          printf '%s\\n' \"${AUDIT_PUBLISH_PRIVATE_KEY}\" | \"${RUNNER_TEMP}/bin/age\" --decrypt --identity - --output \"${RUNNER_TEMP}/result.json\" \"${RUNNER_TEMP}/model-result/model-result.age\"\n"

	boundaries := []struct {
		name string
		old  string
		new  string
		step string
	}{
		{
			name: "an unlisted command in a model job step after the hardening step",
			old:  encryptAge,
			new:  encryptAge + "          python3 -c x\n",
			step: "Encrypt the audit's result to the publish key",
		},
		{
			name: "pure arithmetic with a bitwise and in a model job step after the hardening step",
			old:  encryptAge,
			new:  encryptAge + "          x=$(( 1 & 2 ))\n",
			step: "Encrypt the audit's result to the publish key",
		},
		{
			name: "an unlisted command in a step of another job",
			old:  publishDecrypt,
			new:  publishDecrypt + "          python3 -c x\n",
		},
	}

	for _, tc := range boundaries {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, tc.old, tc.new)
			got := check.AuditWorkflow([]byte(doc))

			if tc.step == "" {
				requireNoNew(t, doc, tc.name)

				return
			}

			// The added line is now refused by its step's pinned script; the
			// allow list stays the second layer and must not name it on that
			// fresh refusal.
			auditRequireNewRefusal(t, accepted, got, []string{tc.step}, tc.name)

			for _, m := range auditFreshMessages(accepted, got) {
				if strings.Contains(m, "allow list") {
					t.Errorf("AuditWorkflow() = %q, want no fresh refusal naming the allow list for %s: the pinned script refuses the added line (issue #1077 part 2)", m, tc.name)
				}
			}
		})
	}
}

// TestAuditWorkflowClosesEveryModelJobStepsEnv pins issue #1071 round 5b:
// every model job step's env: names are closed to its shipped list, and a
// step shipping no env: carries an empty list, so an extra name is refused
// with the env-names message naming it. The test covers every model-job step.
func TestAuditWorkflowClosesEveryModelJobStepsEnv(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	refused := []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "LD_PRELOAD in Build and install the audit's command wrapper",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Build and install the audit's command wrapper", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "PATH in Build and install the audit's command wrapper",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Build and install the audit's command wrapper", "          PATH: ${{ github.workspace }}/.github/scripts:/usr/bin:/bin\n"),
			want: []string{"in its env:", "PATH"},
		},
		{
			name: "LD_PRELOAD in Decrypt the checks' results into the audit directory",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Decrypt the checks' results into the audit directory", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Make the upload action's tree and the runner's node immutable",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Make the upload action's tree and the runner's node immutable", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Record the upload action's digests",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Record the upload action's digests", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Encrypt the audit's result to the publish key",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Encrypt the audit's result to the publish key", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Verify the upload action's digests",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Verify the upload action's digests", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Upload the model's ciphertext",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Upload the model's ciphertext", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Fetch the audited commit",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Fetch the audited commit", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Download the Go modules",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Download the Go modules", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Read the Claude Code pin",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Read the Claude Code pin", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Install the pinned tools",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Install the pinned tools", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Load the AppArmor profile for bubblewrap",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Load the AppArmor profile for bubblewrap", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Check the GNU coreutils",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Check the GNU coreutils", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in List the run's artifacts and download the checks' ciphertext",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "List the run's artifacts and download the checks' ciphertext", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Copy the checkout into the audit directory",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Copy the checkout into the audit directory", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Stop Docker and remove the runner user's sudo rule",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Stop Docker and remove the runner user's sudo rule", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "LD_PRELOAD in Run the audit in Claude Code's sandbox",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Run the audit in Claude Code's sandbox", "          LD_PRELOAD: /tmp/x.so\n"),
			want: []string{"in its env:", "LD_PRELOAD"},
		},
		{
			name: "SHIFT2EU_AUDIT_CANARY in Run the audit in Claude Code's sandbox",
			doc:  auditModelStepWithEnv(t, acceptedWorkflow, "Run the audit in Claude Code's sandbox", "          SHIFT2EU_AUDIT_CANARY: x\n"),
			want: []string{"in its env:", "SHIFT2EU_AUDIT_CANARY"},
		},
	}

	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want,
				"a model job step env: name outside its shipped list: "+tc.name)
		})
	}
}

// TestAuditWorkflowPinsTheRemainingModelJobSteps pins issue #1071 round 5: the
// eight pre-hardening model job steps the allow list held alone are pinned line
// by line, as the fetch, wrapper, decrypt, immutable, record and hardening
// steps are, so a line added, removed or changed in any of them is refused by
// the pin naming the step. The allow list stays as the second layer.
func TestAuditWorkflowPinsTheRemainingModelJobSteps(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	const (
		modulesStep   = "Download the Go modules"
		pinStep       = "Read the Claude Code pin"
		installStep   = "Install the pinned tools"
		apparmorStep  = "Load the AppArmor profile for bubblewrap"
		coreutilsStep = "Check the GNU coreutils"
		listStep      = "List the run's artifacts and download the checks' ciphertext"
		copyStep      = "Copy the checkout into the audit directory"
	)

	const (
		addedLine   = "holds a line its pinned script does not"
		removedLine = "drops its pinned script's line"
	)

	stepLabel := func(name string) string { return `step "` + name + `"` }

	const (
		dpkgLine      = "          /usr/bin/sudo /usr/bin/dpkg -i \"${dl}/bubblewrap.deb\" \"${dl}/socat.deb\"\n"
		testToolsLine = "          test -x /usr/bin/bwrap && test -x /usr/bin/socat\n"
		apparmorLine  = "          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor\n"
		coreutilsLoop = "          for tool in base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc; do\n"
		checkoutChmod = "          /usr/bin/gnuchmod -R a-w /srv/audit/checkout\n"
	)

	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{
			name: "the modules step with the jq $ENV GITHUB_ENV write added",
			doc: auditModulesStepWithLines(t, acceptedWorkflow,
				`f="$(jq -nr '$ENV | to_entries[] | select(.key | endswith("_ENV") and startswith("GITH")) | .value')"`,
				`echo 'BASH_ENV=/home/runner/x.sh' >> "${f}"`),
			want: []string{addedLine, stepLabel(modulesStep)},
		},
		{
			name: "the modules step without its go mod download line",
			doc: mutate(t, acceptedWorkflow,
				"          go mod download\n      - name: Read the Claude Code pin\n",
				"      - name: Read the Claude Code pin\n"),
			want: []string{removedLine, stepLabel(modulesStep)},
		},
		{
			name: "the modules step with go mod tidy in place of go mod download",
			doc: mutate(t, acceptedWorkflow,
				"          go mod download\n      - name: Read the Claude Code pin\n",
				"          go mod tidy\n      - name: Read the Claude Code pin\n"),
			want: []string{addedLine, stepLabel(modulesStep)},
		},
		{
			name: "the Claude Code pin step with a line added",
			doc: mutate(t, acceptedWorkflow,
				"          } >> \"${GITHUB_OUTPUT}\"\n      - name: Install the pinned tools\n",
				"          } >> \"${GITHUB_OUTPUT}\"\n          echo ok\n      - name: Install the pinned tools\n"),
			want: []string{addedLine, stepLabel(pinStep)},
		},
		{
			name: "the Claude Code pin step without its pin file line",
			doc: mutate(t, acceptedWorkflow,
				"          pin=.github/claude-code.yaml\n", ""),
			want: []string{removedLine, stepLabel(pinStep)},
		},
		{
			name: "the Claude Code pin step reading another pin file",
			doc: mutate(t, acceptedWorkflow,
				"          pin=.github/claude-code.yaml\n",
				"          pin=.github/claude-code.yml\n"),
			want: []string{addedLine, stepLabel(pinStep)},
		},
		{
			name: "the install step with a copy into dl before dpkg",
			doc: mutate(t, acceptedWorkflow, dpkgLine,
				"          /usr/bin/cp \"${RUNNER_TEMP}/evil.deb\" \"${dl}/socat.deb\"\n"+dpkgLine),
			want: []string{addedLine, stepLabel(installStep)},
		},
		{
			name: "the install step without its installed-tools test",
			doc:  mutate(t, acceptedWorkflow, testToolsLine, ""),
			want: []string{removedLine, stepLabel(installStep)},
		},
		{
			name: "the install step testing only bwrap",
			doc: mutate(t, acceptedWorkflow, testToolsLine,
				"          test -x /usr/bin/bwrap\n"),
			want: []string{addedLine, stepLabel(installStep)},
		},
		{
			name: "the AppArmor step with a copy over its profile before apparmor_parser",
			doc: mutate(t, acceptedWorkflow, apparmorLine,
				"          /usr/bin/cp \"${RUNNER_TEMP}/p\" .github/security-audit/bwrap.apparmor\n"+apparmorLine),
			want: []string{addedLine, stepLabel(apparmorStep)},
		},
		{
			name: "the AppArmor step without its apparmor_parser line",
			doc:  mutate(t, acceptedWorkflow, apparmorLine, ""),
			want: []string{removedLine, stepLabel(apparmorStep)},
		},
		{
			name: "the AppArmor step loading another profile",
			doc: mutate(t, acceptedWorkflow, apparmorLine,
				"          /usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap2.apparmor\n"),
			want: []string{addedLine, stepLabel(apparmorStep)},
		},
		{
			name: "the coreutils step with a line added",
			doc:  auditCoreutilsStepWithLines(t, acceptedWorkflow, "echo ok"),
			want: []string{addedLine, stepLabel(coreutilsStep)},
		},
		{
			name: "the coreutils step without its loop header",
			doc:  mutate(t, acceptedWorkflow, coreutilsLoop, ""),
			want: []string{removedLine, stepLabel(coreutilsStep)},
		},
		{
			name: "the coreutils step looping over bash too",
			doc: mutate(t, acceptedWorkflow, coreutilsLoop,
				"          for tool in base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc bash; do\n"),
			want: []string{addedLine, stepLabel(coreutilsStep)},
		},
		{
			name: "the artifacts step with a line added",
			doc: mutate(t, acceptedWorkflow,
				"            echo \"::error title=Audit model::checks-result holds more than its ciphertext: see runbook step 11\"\n"+
					"            exit 1\n"+
					"          fi\n"+
					"      - name: Decrypt the checks' results into the audit directory\n",
				"            echo \"::error title=Audit model::checks-result holds more than its ciphertext: see runbook step 11\"\n"+
					"            exit 1\n"+
					"          fi\n"+
					"          echo ok\n"+
					"      - name: Decrypt the checks' results into the audit directory\n"),
			want: []string{addedLine, stepLabel(listStep)},
		},
		{
			name: "the artifacts step without its ciphertext error line",
			doc: mutate(t, acceptedWorkflow,
				"            echo \"::error title=Audit model::checks-result holds more than its ciphertext: see runbook step 11\"\n",
				""),
			want: []string{removedLine, stepLabel(listStep)},
		},
		{
			name: "the artifacts step reading another artifact's id",
			doc: mutate(t, acceptedWorkflow,
				"          id=\"$(jq -er '.[] | select(.name == \"checks-result\") | .id' \"${artifact}\")\"\n",
				"          id=\"$(jq -er '.[] | select(.name == \"checks-publish\") | .id' \"${artifact}\")\"\n"),
			want: []string{addedLine, stepLabel(listStep)},
		},
		{
			name: "the checkout step with a write to the runner's bin directory added",
			doc: mutate(t, acceptedWorkflow, checkoutChmod,
				checkoutChmod+"          mkdir -p \"${HOME}/.local/bin\"\n"),
			want: []string{addedLine, stepLabel(copyStep)},
		},
		{
			name: "the checkout step without its chmod line",
			doc:  mutate(t, acceptedWorkflow, checkoutChmod, ""),
			want: []string{removedLine, stepLabel(copyStep)},
		},
		{
			name: "the checkout step leaving the checkout readable",
			doc: mutate(t, acceptedWorkflow, checkoutChmod,
				"          /usr/bin/gnuchmod -R a-w,a+r /srv/audit/checkout\n"),
			want: []string{addedLine, stepLabel(copyStep)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.name)
		})
	}
}

// TestAuditWorkflowClosesThePinnedModelJobStepsShape pins issue #1077 part 1:
// the thirteen pre-hardening model job steps, the hardening step and the model
// job's remaining closed-shape steps have their shape closed, not only their
// run: scripts. An added id: key, a with: on a run step, a changed
// timeout-minutes still within the allowed range, and a trailing blank line at
// the end of a pinned run: script are each refused, and the unmutated workflow
// still draws no message.
func TestAuditWorkflowClosesThePinnedModelJobStepsShape(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Errorf("AuditWorkflow(the unmutated accepted shape) = %q, want no message: the unmutated workflow still passes (issue #1077 part 1)", accepted)
	}

	steps := []struct {
		name string
		id   bool
	}{
		{name: "Fetch the audited commit", id: true},
		{name: "Download the Go modules"},
		{name: "Read the Claude Code pin", id: true},
		{name: "Install the pinned tools"},
		{name: "Load the AppArmor profile for bubblewrap"},
		{name: "Check the GNU coreutils"},
		{name: "Build and install the audit's command wrapper", id: true},
		{name: "List the run's artifacts and download the checks' ciphertext"},
		{name: "Decrypt the checks' results into the audit directory"},
		{name: "Copy the checkout into the audit directory"},
		{name: "Make the upload action's tree and the runner's node immutable"},
		{name: "Record the upload action's digests"},
		{name: "Stop Docker and remove the runner user's sudo rule"},
		{name: "Run the audit in Claude Code's sandbox"},
		{name: "Encrypt the audit's result to the publish key"},
		{name: "Verify the upload action's digests"},
	}

	mutations := []struct {
		name  string
		skip  func(hasID bool) bool
		run   func(t *testing.T, doc, step string) string
		blank bool
	}{
		{
			name: "an added id: key",
			skip: func(hasID bool) bool { return hasID },
			run: func(t *testing.T, doc, step string) string {
				t.Helper()

				return auditEditModelStep(t, doc, step, func(lines []string, start, _ int) []string {
					return auditInsertLines(lines, start+1, "        id: added")
				})
			},
		},
		{
			name: "a with: on the run step",
			run: func(t *testing.T, doc, step string) string {
				t.Helper()

				return auditEditModelStep(t, doc, step, func(lines []string, start, end int) []string {
					for i := start + 1; i < end; i++ {
						if strings.HasPrefix(strings.TrimSpace(lines[i]), "timeout-minutes:") {
							return auditInsertLines(lines, i+1, "        with:", "          value: x")
						}
					}

					t.Fatalf("the step %q holds no timeout-minutes line, want one to place the with: after", step)

					return nil
				})
			},
		},
		{
			name: "a changed timeout-minutes within range",
			run: func(t *testing.T, doc, step string) string {
				t.Helper()

				return auditEditModelStep(t, doc, step, func(lines []string, start, end int) []string {
					for i := start + 1; i < end; i++ {
						trimmed := strings.TrimSpace(lines[i])
						rest, ok := strings.CutPrefix(trimmed, "timeout-minutes:")
						if !ok {
							continue
						}

						n, err := strconv.Atoi(strings.TrimSpace(rest))
						if err != nil {
							t.Fatalf("the step %q holds timeout-minutes %q, want a whole number", step, rest)
						}

						indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
						out := slices.Clone(lines)
						out[i] = indent + "timeout-minutes: " + strconv.Itoa(n+1)

						return out
					}

					t.Fatalf("the step %q holds no timeout-minutes line, want one to change", step)

					return nil
				})
			},
		},
		{
			name:  "a trailing blank line at the end of the run: script",
			blank: true,
			run: func(t *testing.T, doc, step string) string {
				t.Helper()

				return auditEditModelStep(t, doc, step, func(lines []string, start, end int) []string {
					last := auditLastCodeLine(lines, start, end)

					return auditInsertLines(lines, last+1, "")
				})
			},
		},
	}

	for _, step := range steps {
		for _, mutation := range mutations {
			if mutation.skip != nil && mutation.skip(step.id) {
				continue
			}

			t.Run(step.name+": "+mutation.name, func(t *testing.T) {
				t.Parallel()

				doc := mutation.run(t, acceptedWorkflow, step.name)
				got := check.AuditWorkflow([]byte(doc))
				what := "the model job step " + step.name + " with " + mutation.name

				if mutation.blank {
					// The refusal names the inserted blank line itself, so one
					// that reports another line fails (issue #1089 part 2).
					auditRequireNewRefusalOf(t, accepted, got,
						[]string{step.name, auditInsertedBlankLine(t, acceptedWorkflow, doc), "holds a blank line"}, what)

					return
				}

				auditRequireNewRefusal(t, accepted, got, []string{step.name}, what)
			})
		}
	}
}

// auditInsertedBlankLine returns "line N: ", the prefix the closed shape's
// blank-line refusal gives the one blank line mutated holds and accepted does
// not, N counted from 1 as the check counts lines: the first line at which the
// two documents differ, which must be blank, the mutated document being
// accepted with one line more (issue #1089 part 2).
//
// It assumes the first differing line is the inserted one. That holds only
// when the blank line is inserted next to no other blank line: beside one, the
// two identical lines would make the first difference fall one line away from
// the inserted line. The mutations here insert it right after a closed step's
// last code line, and the accepted workflow holds no blank line in or right
// after a closed step, or the check would refuse it and accepted would draw a
// message.
func auditInsertedBlankLine(t *testing.T, accepted, mutated string) string {
	t.Helper()

	before := strings.Split(accepted, "\n")
	after := strings.Split(mutated, "\n")

	if len(after) != len(before)+1 {
		t.Fatalf("the mutated workflow holds %d lines, want %d: one blank line inserted into the accepted workflow's %d", len(after), len(before)+1, len(before))
	}

	at := len(before)
	for i := range before {
		if before[i] != after[i] {
			at = i

			break
		}
	}

	if after[at] != "" || !slices.Equal(after[at+1:], before[at:]) {
		t.Fatalf("the mutated workflow's line %d is %q, want the one blank line inserted into the accepted workflow", at+1, after[at])
	}

	return fmt.Sprintf("line %d: ", at+1)
}

// TestAuditWorkflowClosesThePinnedPublishToolOutputsStepShape pins issue #1077
// part 1 for the publish job's pinned tool outputs decrypt step: its shape is
// closed too, so an added id: key, a with: on its run step, a changed
// timeout-minutes still within range, and a trailing blank line are each
// refused.
func TestAuditWorkflowClosesThePinnedPublishToolOutputsStepShape(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	const step = "Decrypt the tool outputs"

	editPublishStep := func(t *testing.T, doc string, edit func([]string, int, int) []string) string {
		t.Helper()

		lines := strings.Split(doc, "\n")
		publish := slices.Index(lines, "  publish:")
		if publish < 0 {
			t.Fatalf("the workflow holds no publish job, want the publish job's step %q", step)
		}

		head := "      - name: " + step
		start := -1

		for i := publish + 1; i < len(lines); i++ {
			if lines[i] == head {
				if start >= 0 {
					t.Fatalf("the publish job holds the step %q more than once, want exactly once", step)
				}

				start = i
			}
		}

		if start < 0 {
			t.Fatalf("the publish job holds no step %q, want the step's block", step)
		}

		end := len(lines)
		for i := start + 1; i < len(lines); i++ {
			if strings.HasPrefix(lines[i], "      - name: ") {
				end = i

				break
			}
		}

		return strings.Join(edit(lines, start, end), "\n")
	}

	mutations := []struct {
		name  string
		run   func(t *testing.T, doc string) string
		blank bool
	}{
		{
			name: "an added id: key",
			run: func(t *testing.T, doc string) string {
				t.Helper()

				return editPublishStep(t, doc, func(lines []string, start, _ int) []string {
					return auditInsertLines(lines, start+1, "        id: added")
				})
			},
		},
		{
			name: "a with: on the run step",
			run: func(t *testing.T, doc string) string {
				t.Helper()

				return editPublishStep(t, doc, func(lines []string, start, end int) []string {
					for i := start + 1; i < end; i++ {
						if strings.HasPrefix(strings.TrimSpace(lines[i]), "timeout-minutes:") {
							return auditInsertLines(lines, i+1, "        with:", "          value: x")
						}
					}

					t.Fatalf("the step %q holds no timeout-minutes line, want one to place the with: after", step)

					return nil
				})
			},
		},
		{
			name: "a changed timeout-minutes within range",
			run: func(t *testing.T, doc string) string {
				t.Helper()

				return editPublishStep(t, doc, func(lines []string, start, end int) []string {
					for i := start + 1; i < end; i++ {
						trimmed := strings.TrimSpace(lines[i])
						rest, ok := strings.CutPrefix(trimmed, "timeout-minutes:")
						if !ok {
							continue
						}

						n, err := strconv.Atoi(strings.TrimSpace(rest))
						if err != nil {
							t.Fatalf("the step %q holds timeout-minutes %q, want a whole number", step, rest)
						}

						out := slices.Clone(lines)
						out[i] = "        timeout-minutes: " + strconv.Itoa(n+1)

						return out
					}

					t.Fatalf("the step %q holds no timeout-minutes line, want one to change", step)

					return nil
				})
			},
		},
		{
			name:  "a trailing blank line at the end of the run: script",
			blank: true,
			run: func(t *testing.T, doc string) string {
				t.Helper()

				return editPublishStep(t, doc, func(lines []string, start, end int) []string {
					last := auditLastCodeLine(lines, start, end)

					return auditInsertLines(lines, last+1, "")
				})
			},
		},
	}

	for _, mutation := range mutations {
		t.Run(step+": "+mutation.name, func(t *testing.T) {
			t.Parallel()

			doc := mutation.run(t, acceptedWorkflow)
			got := check.AuditWorkflow([]byte(doc))
			what := "the publish job step " + step + " with " + mutation.name

			if mutation.blank {
				// The refusal names the inserted blank line itself (issue #1089 part 2).
				auditRequireNewRefusalOf(t, accepted, got,
					[]string{step, auditInsertedBlankLine(t, acceptedWorkflow, doc), "holds a blank line"}, what)

				return
			}

			auditRequireNewRefusal(t, accepted, got, []string{step}, what)
		})
	}
}

// TestAuditWorkflowRefusesWithOnARunStepOfAnotherJob pins that a with: on a
// run: step is refused in every job, not only the model job's closed steps
// (issue #1077 part 1).
func TestAuditWorkflowRefusesWithOnARunStepOfAnotherJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	const head = "      - name: Record the audited commit and the latest release tag\n        timeout-minutes: 5\n"

	doc := mutate(t, acceptedWorkflow, head, head+"        with:\n          value: x\n")

	auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{"with: on a run: step"},
		"a with: on a run step of the checks job")
}

// TestAuditWorkflowRequiresThePrivilegedShellOnTheModelJobsSudoCapableSteps
// pins issue #1077 part 4: the thirteen pre-hardening model job steps and the
// hardening step each carry exactly `/usr/bin/bash --noprofile --norc -p -eo
// pipefail {0}`, directly after their name: line, and the model job's other
// steps carry none. A sudo-capable step whose shell: is missing, is the
// PATH-resolved `bash --noprofile --norc -p -eo pipefail {0}`, is `bash {0}`,
// is `bash -p {0}` (which drops -e and -o pipefail), or is doubled is refused;
// so is a shell: on the model or encrypt step after hardening.
func TestAuditWorkflowRequiresThePrivilegedShellOnTheModelJobsSudoCapableSteps(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Errorf("AuditWorkflow(the unmutated accepted shape) = %q, want no message: the accepted shape carries the privileged shell on the fourteen sudo-capable steps (issue #1077 part 4)", accepted)
	}

	sudoSteps := []string{
		"Fetch the audited commit",
		"Download the Go modules",
		"Read the Claude Code pin",
		"Install the pinned tools",
		"Load the AppArmor profile for bubblewrap",
		"Check the GNU coreutils",
		"Build and install the audit's command wrapper",
		"List the run's artifacts and download the checks' ciphertext",
		"Decrypt the checks' results into the audit directory",
		"Copy the checkout into the audit directory",
		"Make the upload action's tree and the runner's node immutable",
		"Record the upload action's digests",
		"Stop Docker and remove the runner user's sudo rule",
	}

	shellLine := "        shell: " + auditPrivilegedShell

	// replaceShell returns doc with the step's shell: line replaced by want.
	replaceShell := func(t *testing.T, doc, step, want string) string {
		t.Helper()

		return auditEditModelStep(t, doc, step, func(lines []string, start, end int) []string {
			for i := start + 1; i < end; i++ {
				if lines[i] == shellLine {
					out := slices.Clone(lines)
					out[i] = "        shell: " + want

					return out
				}
			}

			t.Fatalf("the model job step %q holds no line %q, want one to change", step, shellLine)

			return nil
		})
	}

	for _, step := range sudoSteps {
		t.Run(step+": missing shell", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step, func(lines []string, start, end int) []string {
				for i := start + 1; i < end; i++ {
					if lines[i] == shellLine {
						return slices.Concat(lines[:i], lines[i+1:])
					}
				}

				t.Fatalf("the model job step %q holds no line %q, want one to remove", step, shellLine)

				return nil
			})

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{`"` + step + `"`, "shell:", auditPrivilegedShell},
				"the sudo-capable model job step "+step+" without its shell:")
		})

		for _, bad := range []struct{ name, value string }{
			{name: "the PATH-resolved bash", value: "bash --noprofile --norc -p -eo pipefail {0}"},
			{name: "bash {0}", value: "bash {0}"},
			{name: "bash -p {0} dropping -e and pipefail", value: "bash -p {0}"},
		} {
			t.Run(step+": shell "+bad.name, func(t *testing.T) {
				t.Parallel()

				doc := replaceShell(t, acceptedWorkflow, step, bad.value)

				auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
					[]string{`"` + step + `"`, "shell:", auditPrivilegedShell},
					"the sudo-capable model job step "+step+" with shell: "+bad.value)
			})
		}

		t.Run(step+": doubled shell", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step, func(lines []string, start, end int) []string {
				for i := start + 1; i < end; i++ {
					if lines[i] == shellLine {
						return auditInsertLines(lines, i+1, shellLine)
					}
				}

				t.Fatalf("the model job step %q holds no line %q, want one to double", step, shellLine)

				return nil
			})

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{"shell", "repeated"},
				"the sudo-capable model job step "+step+" with a doubled shell:")
		})
	}

	for _, step := range []string{
		"Run the audit in Claude Code's sandbox",
		"Encrypt the audit's result to the publish key",
	} {
		t.Run(step+": shell after hardening", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step, func(lines []string, start, _ int) []string {
				return auditInsertLines(lines, start+1, shellLine)
			})

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{`"` + step + `"`, "shell:", "sudo-capable"},
				"the model job step "+step+" after hardening with a shell:")
		})
	}
}

// TestAuditWorkflowRefusesWriteLinesInTheModelJobStepsAfterHardening pins issue
// #1077 part 2: the model step and the encrypt step after the hardening step
// are pinned line by line, so a line added there must be refused. Each mutation
// adds to one of those steps a write outside its allowed outputs - a redirect
// into a user config file, tee, cp, an append to the runner's file commands, or
// a write under a path the verify step or the upload action reads - including
// every round-1 bypass, and the pin must refuse it. The unmutated workflow
// still passes.
func TestAuditWorkflowRefusesWriteLinesInTheModelJobStepsAfterHardening(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Errorf("AuditWorkflow(the unmutated accepted shape) = %q, want no message: the unmutated workflow still passes (issue #1077 part 2)", accepted)
	}

	const (
		modelStep   = "Run the audit in Claude Code's sandbox"
		encryptStep = "Encrypt the audit's result to the publish key"
	)

	cases := []struct {
		name string
		step string
		line string
		want string
	}{
		{
			name: "a redirect into the user's config in the model step",
			step: modelStep,
			line: `echo x > "${HOME}/.config/go/env"`,
			want: ".config/go/env",
		},
		{
			name: "a tee into the user's config in the model step",
			step: modelStep,
			line: `printf 'x\n' | tee "${HOME}/.config/go/env"`,
			want: "tee",
		},
		{
			name: "a cp into the user's config in the model step",
			step: modelStep,
			line: `cp "${RUNNER_TEMP}/x" "${HOME}/.config/gh/config.yml"`,
			want: ".config/gh/config.yml",
		},
		{
			name: "an append to GITHUB_OUTPUT in the model step",
			step: modelStep,
			line: `echo "x=y" >> "${GITHUB_OUTPUT}"`,
			want: "GITHUB_OUTPUT",
		},
		{
			name: "an append to GITHUB_ENV in the model step",
			step: modelStep,
			line: `echo "BASH_ENV=/home/runner/.bashrc" >> "${GITHUB_ENV}"`,
			want: "GITHUB_ENV",
		},
		{
			name: "an append to GITHUB_PATH in the model step",
			step: modelStep,
			line: `echo "/home/runner/.local/bin" >> "${GITHUB_PATH}"`,
			want: "GITHUB_PATH",
		},
		{
			name: "a write to the verify step's actions.list in the model step",
			step: modelStep,
			line: `echo x > /srv/audit/actions.list`,
			want: "actions.list",
		},
		{
			name: "a write to the verify step's actions.sha256 in the model step",
			step: modelStep,
			line: `echo x > /srv/audit/actions.sha256`,
			want: "actions.sha256",
		},
		{
			name: "a write to the verify step's node.paths in the model step",
			step: modelStep,
			line: `echo x > /srv/audit/node.paths`,
			want: "node.paths",
		},
		{
			name: "a write under the upload action's tree in the model step",
			step: modelStep,
			line: `echo x > /home/runner/work/_actions/actions/upload-artifact/index.js`,
			want: "upload-artifact",
		},
		{
			name: "a redirect into the user's config in the encrypt step",
			step: encryptStep,
			line: `echo x > "${HOME}/.config/go/env"`,
			want: ".config/go/env",
		},
		{
			name: "a tee into the user's config in the encrypt step",
			step: encryptStep,
			line: `printf 'x\n' | tee "${HOME}/.config/go/env"`,
			want: "tee",
		},
		{
			name: "a cp into the user's config in the encrypt step",
			step: encryptStep,
			line: `cp "${RUNNER_TEMP}/x" "${HOME}/.config/gh/config.yml"`,
			want: ".config/gh/config.yml",
		},
		{
			name: "an append to GITHUB_OUTPUT in the encrypt step",
			step: encryptStep,
			line: `echo "x=y" >> "${GITHUB_OUTPUT}"`,
			want: "GITHUB_OUTPUT",
		},
		{
			name: "an append to GITHUB_ENV in the encrypt step",
			step: encryptStep,
			line: `echo "NODE_OPTIONS=--require=/home/runner/x.js" >> "${GITHUB_ENV}"`,
			want: "GITHUB_ENV",
		},
		{
			name: "a write to the verify step's actions.sha256 in the encrypt step",
			step: encryptStep,
			line: `echo x > /srv/audit/actions.sha256`,
			want: "actions.sha256",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, tc.step, func(lines []string, start, end int) []string {
				last := auditLastCodeLine(lines, start, end)

				return auditInsertLines(lines, last+1, "          "+tc.line)
			})

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{tc.want, tc.step},
				"the "+tc.step+" step with "+tc.line)
		})
	}

	// Every bypass a review and audit of issue #1077's part 2 found in the
	// deny list: a line split by a trailing \ continuation, ANSI-C quoting
	// hiding a redirect, a #-led line inside an open double quote whose $( )
	// runs, writers outside the list, a command word built at run time, the
	// literal runner home and ~runner paths, the runner file-commands path and
	// a ../ traversal out of /srv/audit/tools. Each step is now pinned line by
	// line, so each added line must draw a fresh refusal naming the step or
	// the added line (ADR 0040, issue #1077).
	bypasses := []struct {
		name  string
		lines []string
		want  string
	}{
		{name: "a trailing continuation joining tee", lines: []string{`te\`, `e /home/runner/.bashrc`}},
		{name: "a trailing continuation joining GITHUB_OUTPUT", lines: []string{`node -e x "${GITHUB_OU\`, `TPUT}"`}},
		{name: "a trailing continuation joining /srv/audit/actions.list", lines: []string{`node -e x /srv/au\`, `dit/actions.list`}},
		{name: "ANSI-C quoting hiding a redirect", lines: []string{`echo x $'a\'b' > /home/runner/.bashrc`}},
		{name: "a #-led line inside an open double quote", lines: []string{`x="`, `# $(echo x > "${HOME}/.config/go/env")`, ` "`}},
		{name: "age --output writing a user file", lines: []string{`age --output /home/runner/.bashrc x`}},
		{name: "curl -o writing a user file", lines: []string{`curl -o "${HOME}/.curlrc" https://example.com`}},
		{name: "tar -x writing files", lines: []string{`tar -x`}},
		{name: "awk redirecting output", lines: []string{`awk '{print > f}'`}},
		{name: "gh run download -D writing a directory", lines: []string{`gh run download -D /home/runner/artifact`}},
		{name: "python3 writing a file", lines: []string{`python3 -c x`}},
		{name: "perl writing a file", lines: []string{`perl -e x`}},
		{name: "node writing a file", lines: []string{`node -e x`}},
		{name: "a run-time command word", lines: []string{`"$(printf c)p" a b`}},
		{name: "a literal path under /home/runner", lines: []string{`node -e x /home/runner/.bashrc`}},
		{name: "a ~runner path", lines: []string{`node -e x ~runner/.bashrc`}},
		{name: "the runner file commands path", lines: []string{`node -e x "${RUNNER_TEMP}/_runner_file_commands/set_env_*"`}, want: "_runner_file_commands"},
		{name: "a path traversal out of the tools directory", lines: []string{`node -e x /srv/audit/tools/../actions.list`}},
	}

	for _, step := range []string{modelStep, encryptStep} {
		for _, tc := range bypasses {
			t.Run(step+": "+tc.name, func(t *testing.T) {
				t.Parallel()

				doc := auditEditModelStep(t, acceptedWorkflow, step, func(lines []string, start, end int) []string {
					last := auditLastCodeLine(lines, start, end)
					added := make([]string, len(tc.lines))

					for i, line := range tc.lines {
						added[i] = "          " + line
					}

					return auditInsertLines(lines, last+1, added...)
				})

				wantAny := []string{step}
				if tc.want != "" {
					wantAny = append(wantAny, tc.want)
				}

				for _, line := range tc.lines {
					if trimmed := strings.TrimSpace(line); trimmed != "" {
						wantAny = append(wantAny, trimmed)
					}
				}

				auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), wantAny,
					"the "+step+" step with "+strings.Join(tc.lines, " / "))
			})
		}
	}
}

// TestAuditWorkflowPinsTheModelJobStepsAfterHardening pins issue #1077's
// decision to hold the two steps after the hardening step - the model step and
// the encrypt step - line by line as the pre-hardening steps are: a harmless
// added line, a removed line, a changed line and a trailing blank line are
// each refused by the pin naming the step.
func TestAuditWorkflowPinsTheModelJobStepsAfterHardening(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	steps := []struct {
		name    string
		removed string
		oldLine string
		newLine string
	}{
		{
			name:    "Run the audit in Claude Code's sandbox",
			removed: `export SHIFT2EU_AUDIT_CANARY`,
			oldLine: `export SHIFT2EU_AUDIT_CANARY`,
			newLine: `export SHIFT2EU_AUDIT_CANARY=1`,
		},
		{
			name:    "Encrypt the audit's result to the publish key",
			removed: `echo "finished"`,
			oldLine: `/srv/audit/tools/age --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/model-result.age" "${RUNNER_TEMP}/result.json"`,
			newLine: `/srv/audit/tools/age --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/result.age" "${RUNNER_TEMP}/result.json"`,
		},
	}

	for _, step := range steps {
		t.Run(step.name+": an added harmless line", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step.name, func(lines []string, start, end int) []string {
				last := auditLastCodeLine(lines, start, end)

				return auditInsertLines(lines, last+1, "          true")
			})

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{step.name},
				"the "+step.name+" step with a harmless added line")
		})

		t.Run(step.name+": a removed line", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step.name, func(lines []string, start, end int) []string {
				for i := start + 1; i < end; i++ {
					if strings.TrimSpace(lines[i]) == step.removed {
						return slices.Concat(lines[:i], lines[i+1:])
					}
				}

				t.Fatalf("the step %q holds no line %q, want one to remove", step.name, step.removed)

				return nil
			})

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{step.name},
				"the "+step.name+" step without "+step.removed)
		})

		t.Run(step.name+": a changed line", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step.name, func(lines []string, start, end int) []string {
				for i := start + 1; i < end; i++ {
					if strings.TrimSpace(lines[i]) == step.oldLine {
						out := slices.Clone(lines)
						out[i] = "          " + step.newLine

						return out
					}
				}

				t.Fatalf("the step %q holds no line %q, want one to change", step.name, step.oldLine)

				return nil
			})

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{step.name},
				"the "+step.name+" step with a changed line")
		})

		t.Run(step.name+": a trailing blank line", func(t *testing.T) {
			t.Parallel()

			doc := auditEditModelStep(t, acceptedWorkflow, step.name, func(lines []string, start, end int) []string {
				last := auditLastCodeLine(lines, start, end)

				return auditInsertLines(lines, last+1, "")
			})

			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{step.name},
				"the "+step.name+" step with a trailing blank line")
		})
	}
}

// TestAuditWorkflowRefusesAModelJobGitRunThatIsNoAbsolutePath pins the second
// half of issue #627's item 1: the model job fetches the audited commit itself,
// with /usr/bin/git by its absolute path, and settles no credential in the
// repository the fetch makes - no http.extraheader, whose value would be the
// run's token. A line of that job that runs git by the name the shell resolves
// through PATH, or that persists a credential, is refused, on any of its steps:
// the post step git reads a repository's own config out of is the one an
// absolute path leaves no room for. Each case asserts the rule's own words, not
// one the spec's missing commands would draw, and is read on a step the fetch
// step's pinned script does not cover.
func TestAuditWorkflowRefusesAModelJobGitRunThatIsNoAbsolutePath(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct {
		name string
		line string
		// wantAny are the words a message about the case holds: the rule that
		// refuses the git it runs by, or the rule that refuses the header it
		// settles in the repository.
		wantAny []string
	}{
		{
			name:    "a git the shell resolves through PATH",
			line:    `git -C "${GITHUB_WORKSPACE}" fetch --no-tags origin "${AUDIT_SHA}"`,
			wantAny: []string{"runs git as"},
		},
		{
			name:    "a fetch that settles the run's token in the repository",
			line:    `/usr/bin/git -c http.extraheader="AUTHORIZATION: basic ${AUDIT_GIT_TOKEN}" -C "${GITHUB_WORKSPACE}" fetch --no-tags origin "${AUDIT_SHA}"`,
			wantAny: []string{"names an http.extraheader"},
		},
		// Issue #813, item 15: the credential words are matched case-folded, as the
		// CLI's own settings and git's config match them: a word the list holds in
		// one case alone is a word another case spells past it.
		{
			name:    "a fetch whose line names the credential word Token",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --no-tags "https://example.com/Token" "${AUDIT_SHA}"`,
			wantAny: []string{"want no credential"},
		},
		{
			name:    "a fetch whose line names the credential word tOkEn",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --no-tags "https://example.com/tOkEn" "${AUDIT_SHA}"`,
			wantAny: []string{"want no credential"},
		},
		{
			// The list's other word, in another case too: the rule is one read of
			// every credential word, not of the two the list spells.
			name:    "a fetch whose line names the credential word Credential",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --no-tags "https://example.com/Credential" "${AUDIT_SHA}"`,
			wantAny: []string{"want no credential"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWith(t, acceptedWorkflow, tc.line)

			auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), tc.wantAny,
				"a model job that runs "+tc.line)
		})
	}
}

// TestAuditWorkflowRefusesAFetchStepLineOutsideItsPinnedScript pins the rule
// that closes every spelling of issue #627's config route at once: the fetch
// step's script is exactly the four lines the accepted shape holds - set -euo
// pipefail and the three /usr/bin/git commands - and any other line in it is
// refused, whether or not a deny list below would read it. The deny list cannot
// see a shell line that writes .git/config with no git and no config word in
// it, nor a git option no list names yet; a pinned script sees every line, so a
// later edit cannot settle a hook, a config or a program in the repository the
// audit copies. The step keeps its three commands, so the spec's "runs no ..."
// can never stand in for the refusal of the added line.
func TestAuditWorkflowRefusesAFetchStepLineOutsideItsPinnedScript(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct {
		name string
		line string
		// wantAny are the words a message about the case holds: the pinned
		// script's own phrase, never a word of the line it quotes.
		wantAny []string
	}{
		{
			name:    "a shell line that writes the repository's config",
			line:    `printf '[core]\n\thooksPath = ${RUNNER_TEMP}/hooks\n' > "${GITHUB_WORKSPACE}/.git/config"`,
			wantAny: []string{"holds a line its pinned script does not"},
		},
		{
			name:    "a git command the deny list reads nothing in",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" status`,
			wantAny: []string{"holds a line its pinned script does not"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditFetchStepWith(t, acceptedWorkflow, tc.line)

			auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), tc.wantAny,
				"a model job whose fetch step adds "+tc.line)
		})
	}
}

// TestAuditWorkflowRefusesAModelJobGitLineThatOpensTheConfigRoute pins comment
// item 5 of issue #627, the git config route, and the second half of its item
// 1's credential rule: the session's write past the CLI's permission rules
// could plant a core.fsmonitor, a core.hooksPath or an [include] in the
// repository's own config or in ~/.gitconfig, and a later git would run the
// planted program whatever PATH said. The action that ran that later git is
// gone, and the deny list keeps the route closed as the layer behind the fetch
// step's pinned script: no -c override in any spacing, no --config-env, no
// template directory, no config subcommand, no upload-pack program a remote or
// a clone names, no line continuation, no URL whose userinfo carries a
// credential, and extraheader in any case, since a config key's case is not its
// meaning. Each case is read on a step the fetch step's pinned script does not
// cover, keeps that step's own command and asserts the rule's own phrase, never
// a word of the line the message quotes, so a rule that only quotes the line
// cannot satisfy it.
func TestAuditWorkflowRefusesAModelJobGitLineThatOpensTheConfigRoute(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct {
		name string
		line string
		// wantAny are the words a message about the case holds: the phrase of
		// the rule that refuses the line, never a word of the line itself,
		// which the message quotes whether or not its rule read it.
		wantAny []string
	}{
		{
			name:    "a config override that includes another file",
			line:    `/usr/bin/git -c include.path=x -C "${GITHUB_WORKSPACE}" status`,
			wantAny: []string{"a config override (-c)"},
		},
		{
			// The shell gives git -c and its value as two words even with no
			// space between them, so the rule reads -c as a word.
			name:    "a config override with no space after it",
			line:    `/usr/bin/git -c"core.fsmonitor=x" -C "${GITHUB_WORKSPACE}" status`,
			wantAny: []string{"a config override (-c)"},
		},
		{
			name:    "a config read from an environment variable",
			line:    `/usr/bin/git --config-env=core.hooksPath=HP -C "${GITHUB_WORKSPACE}" status`,
			wantAny: []string{"a config read from an environment variable (--config-env)"},
		},
		{
			// git init --template copies the template's config and hooks/*
			// into .git, which the copy step carries into the audit.
			name:    "a template directory git init would copy",
			line:    `/usr/bin/git init --quiet --template="${RUNNER_TEMP}/t" x`,
			wantAny: []string{"a template directory (--template)"},
		},
		{
			name:    "the config subcommand, on the fsmonitor",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" config core.fsmonitor x`,
			wantAny: []string{"the config subcommand"},
		},
		{
			name:    "the config subcommand, on the hooks path",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" config core.hooksPath x`,
			wantAny: []string{"the config subcommand"},
		},
		{
			name:    "an upload-pack program a remote names",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --upload-pack=x "https://github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}"`,
			wantAny: []string{"an upload-pack program (--upload-pack)"},
		},
		{
			// On git fetch, -u is --update-head-ok; only clone and ls-remote
			// take it as --upload-pack. The refusal covers those too.
			name:    "an upload-pack program in its short form, on a clone",
			line:    `/usr/bin/git clone -u ./x "https://github.com/${GITHUB_REPOSITORY}"`,
			wantAny: []string{"the upload-pack short form (-u"},
		},
		{
			// A continuation joins the next line into the same command, so a
			// git line the rule reads is not the command the shell runs.
			name:    "a line continuation on a git line",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" \`,
			wantAny: []string{"a line continuation"},
		},
		// The extraheader rule reads the word in any case: git's config keys
		// are case-insensitive in their section and name out, so
		// http.extraHeader settles the same header as http.extraheader. No
		// line of the model job can name the word outside a comment: a git
		// option carries it only with a -c or a --config-env, which their own
		// rules refuse first, and this step is no fetch step. The line draws
		// the trailing-comment refusal and the refusal of a git run outside
		// the fetch step too, so the case pins this rule alone by asserting
		// that rule's own phrase, which the comment cannot draw.
		{
			name:    "an extraheader in mixed case, with no -c on the line",
			line:    `/usr/bin/git fetch --quiet "https://github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}" # http.extraHeader`,
			wantAny: []string{"names an http.extraheader"},
		},
		// The -c of the route's regexp reads the word at the end of the line
		// too: a trailing -c is still an option, and the line after it is one
		// the shell runs without it.
		{
			name:    "a config override at the end of the line",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --quiet origin "${AUDIT_SHA}" -c`,
			wantAny: []string{"a config override (-c)"},
		},
		{
			// The credential word rule: a helper is a credential settled in the
			// repository's own config, where a git the session replaces could
			// read it.
			name:    "a credential helper settled in the repository",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" config --local credential.helper store`,
			wantAny: []string{`with "credential" in its line`},
		},
		//nolint:gosec // G101: an invented userinfo the check must refuse, not a credential
		{
			name:    "a URL that carries userinfo",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --quiet "https://x:y@github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}"`,
			wantAny: []string{"a URL that carries userinfo"},
		},
		{
			name:    "a URL whose userinfo is two variables",
			line:    `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --quiet "https://${A}:${B}@github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}"`,
			wantAny: []string{"a URL that carries userinfo"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWith(t, acceptedWorkflow, tc.line)

			auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), tc.wantAny,
				"a model job whose git line is "+tc.line)
		})
	}
}

// TestAuditWorkflowRefusesAModelJobGitRunOutsideTheFetchStep pins item 1 of
// round 3's audit and review of issues #625 and #627: git runs in one step of
// the model job alone, the fetch step, whose script is pinned to its three
// /usr/bin/git commands. Every other step's git line is refused whatever its
// options: a clone that settles a config, an abbreviated --templ or -u, an
// --exec-path that names another directory and a submodule update all run git,
// and a git line outside the fetch step is one the pinned script has not read.
// The deny list below keeps its own messages; this rule adds one, so a case
// here asserts the phrase this rule alone gives, and is read on a step the
// pinned script says nothing about.
func TestAuditWorkflowRefusesAModelJobGitRunOutsideTheFetchStep(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct{ name, line string }{
		{name: "a git run by its absolute path", line: `/usr/bin/git status`},
		{name: "a clone that settles a config", line: `/usr/bin/git clone --config core.hooksPath=/x "https://github.com/${GITHUB_REPOSITORY}" y`},
		{name: "an abbreviated template option", line: `/usr/bin/git init --templ=x y`},
		{name: "an abbreviated upload-pack option", line: `/usr/bin/git clone -u./x "https://github.com/${GITHUB_REPOSITORY}" y`},
		{name: "a git whose exec path another directory is", line: `/usr/bin/git --exec-path=x status`},
		{name: "a submodule update", line: `/usr/bin/git -C "${GITHUB_WORKSPACE}" submodule update --init`},
		{
			// The round 4 audit's probe: the modules step's script echoes a
			// quoted word that holds a step boundary, and the clone follows it
			// on the line after. The boundary is text of a run: block, not a
			// step, so it widens no fetch step and the clone runs git outside
			// the one the job has.
			name: "a fake step boundary inside another step's script",
			line: `echo "
            - name: Fetch the audited commit
              " && /usr/bin/git clone --config core.hooksPath=/x "https://github.com/${GITHUB_REPOSITORY}" y`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := auditModulesStepWith(t, acceptedWorkflow, tc.line)

			auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"runs git outside its fetch step"},
				"a model job whose modules step runs "+tc.line)
		})
	}
}

// TestAuditWorkflowFindsTheFetchStepWhateverTheOrderOfItsKeys pins the
// reviewer's third nit of the round 4 review of issues #625 and #627: the model
// job's git rule admits the step named "Fetch the audited commit", not the step
// whose dash leads with name:, and the step keys' allow list accepts id: ahead
// of name: already, so an edit that adds one to that step is no drift at all.
// Its pinned script would still be read; only the rule that holds git to the
// step would refuse the three /usr/bin/git lines of that very step. The case
// asserts that rule's own phrase absent, so a message about another rule cannot
// stand in for it.
func TestAuditWorkflowFindsTheFetchStepWhateverTheOrderOfItsKeys(t *testing.T) {
	t.Parallel()

	// The fixture's fetch step carries id: fetch after its shell: line (issues
	// #1071 part 3b and #1077 part 4): the case moves it ahead of name:.
	doc := mutate(t, string(auditWorkflowFixtureBytes(t)), "      - name: Fetch the audited commit\n"+auditPrivilegedShellLine+"        id: fetch\n",
		"      - id: fetch\n        name: Fetch the audited commit\n"+auditPrivilegedShellLine)

	const phrase = "runs git outside its fetch step"

	messages := check.AuditWorkflow([]byte(doc))

	for _, message := range messages {
		if strings.Contains(message, phrase) {
			t.Errorf("AuditWorkflow() = %q, want no message naming %q: the fetch step is the step the fixture names Fetch the audited commit, whatever the order of its keys, and the step keys' allow list accepts an id: ahead of name: (ADR 0040, issue #627)", messages, phrase)

			return
		}
	}
}

// TestAuditWorkflowRefusesGitsConfigThroughTheEnvironmentInTheModelJob pins
// item 2 of round 3's audit and review of issues #625 and #627: git reads its
// config from GIT_CONFIG_COUNT and its GIT_CONFIG_KEY_<n>/GIT_CONFIG_VALUE_<n>
// pairs, and from the GIT_CONFIG_GLOBAL and GIT_CONFIG_SYSTEM files, so a
// model-job env: whose name starts with GIT_ settles a config the pinned fetch
// step's script never wrote, and so does a run line that sets one. Both are
// refused: the environment is the one route to git's config that no option on
// a git line names, so the deny list alone leaves it open. A step-level env: is
// read on the model job's modules step, and the job-level env: on the job
// itself.
func TestAuditWorkflowRefusesGitsConfigThroughTheEnvironmentInTheModelJob(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct {
		name string
		doc  string
		what string
	}{
		{
			name: "a step-level env: that counts a config entry",
			doc: auditModulesStepWithEnv(t, acceptedWorkflow, "          GIT_CONFIG_COUNT: \"1\"\n"+
				"          GIT_CONFIG_KEY_0: core.fsmonitor\n"+
				"          GIT_CONFIG_VALUE_0: x\n"),
			what: "a modules step whose env: counts a config entry",
		},
		{
			name: "a run line that sets the count and the entry",
			doc: auditModulesStepWith(t, acceptedWorkflow,
				`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0=x /usr/bin/git status`),
			what: "a modules step whose line sets GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0=x",
		},
		{
			// The job-level env: of the model job draws the job keys' allow list
			// too, which refuses env: there at all; the case asserts this rule's
			// own phrase, so the refusal of the name stands on its own.
			name: "a job-level env: that names a repository",
			doc: mutate(t, acceptedWorkflow, "    needs: checks\n",
				"    needs: checks\n    env:\n      GIT_DIR: x\n"),
			what: "a model job whose env: names GIT_DIR",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireRefusal(t, check.AuditWorkflow([]byte(tc.doc)), []string{"git's config through the environment"},
				tc.what)
		})
	}
}

// TestAuditWorkflowRefusesEveryToolsDirWriteOutsideTheAllowList pins the third
// review finding of issue #627: the model job's lines that name
// /srv/audit/tools are an allow list, not a list of verbs, so a write the old
// verb list never read - tar -C, unzip -d, dd of=, rsync, sed -i, truncate, a
// copy inside sh -c, or a working directory moved there - is refused like a cp.
// The directory is root-owned and mode 0555, and sudo is gone before the model
// session: this rule is the drift guard that keeps a later edit from putting a
// program there, beside the layout CheckLayout holds.
func TestAuditWorkflowRefusesEveryToolsDirWriteOutsideTheAllowList(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	cases := []struct{ name, line string }{
		{name: "tar -C into the tools directory", line: `tar -C /srv/audit/tools -xzf "${RUNNER_TEMP}/age.tar.gz"`},
		{name: "unzip -d into the tools directory", line: `unzip -q "${RUNNER_TEMP}/age.zip" -d /srv/audit/tools`},
		{name: "dd of= into the tools directory", line: `dd if="${RUNNER_TEMP}/x" of=/srv/audit/tools/age`},
		{name: "rsync into the tools directory", line: `rsync -a "${RUNNER_TEMP}/x" /srv/audit/tools/`},
		{name: "sed -i on a tool", line: `sed -i 's/x/y/' /srv/audit/tools/age`},
		{name: "truncate on a tool", line: `truncate -s0 /srv/audit/tools/age`},
		{name: "a copy inside sh -c", line: `sh -c 'cp "${RUNNER_TEMP}/age" /srv/audit/tools/'`},
		{name: "a working directory moved into the tools directory", line: `cd /srv/audit/tools`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          "+tc.line+"\n")

			auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/srv/audit/tools"},
				"the model job's line "+tc.line)
		})
	}

	// The hardening step's two stat lines are the third shape the allow list
	// holds: they name the directory more than once, and the stat is the one
	// read the launcher cannot make itself. The shape is pinned, so a stat line
	// that reads other fields is no part of the allow list; and a command
	// substitution in a pinned run line is another command, which the pinned
	// line's own words no longer describe (the second review finding of issue
	// #627). The accepted shape's pinned lines hold ${RUNNER_TEMP},
	// ${GITHUB_WORKSPACE} and ${AUDIT_PUBLISH_PUBLIC_KEY}, so a ${NAME} word
	// stays allowed: only a $( ) opens a command of its own.
	shapes := []struct {
		name string
		doc  string
		// wantAny are the words a message about the case holds: the line the
		// allow list refuses, or the stat it refuses for its shape.
		wantAny []string
	}{
		{
			name:    "the stat of the owners and modes in another shape",
			doc:     mutate(t, acceptedWorkflow, auditToolsDirOwners, strings.Replace(auditToolsDirOwners, "'%U:%G %a %n'", "'%U %a %n'", 1)),
			wantAny: []string{"/srv/audit/tools"},
		},
		{
			name:    "a command substitution inside an allowed run line",
			doc:     mutate(t, acceptedWorkflow, auditModelSocat, auditModelSocat+"          "+auditToolsDirSubstitution+"\n"),
			wantAny: []string{"$(cp x /srv/audit/too"},
		},
	}

	for _, tc := range shapes {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireRefusal(t, check.AuditWorkflow([]byte(tc.doc)), tc.wantAny,
				"the model job's "+tc.name)
		})
	}
}

// auditModelRecordStep is the model job's step before the session that records the digests of the code
// the upload action runs, and auditModelVerifyStep the step directly before the upload that re-reads them
// (issue #813, item 10).
const (
	auditModelRecordStep = "Record the upload action's digests"
	auditModelVerifyStep = "Verify the upload action's digests"
)

// auditModelWorkerWalk is the walk both steps bind the runner root R with, as the shipped workflow writes
// it: from the step shell's parent up its ancestors, ten at most, to the first whose /proc/<pid>/exe ends
// in /bin/Runner.Worker, so R is the version directory of the Runner.Worker that executes the step and no
// other cached runner version the hosted image keeps stands in for it (issue #853, run 47118406605).
const auditModelWorkerWalk = `          worker=""
          pid="${PPID}"
          for _ in 1 2 3 4 5 6 7 8 9 10; do
            exe="$(/usr/bin/gnureadlink "/proc/${pid}/exe" 2>/dev/null)" || exe=""
            case "${exe}" in
              */bin/Runner.Worker) worker="${exe}"; break ;;
            esac
            stat="$(/usr/bin/gnucat "/proc/${pid}/stat" 2>/dev/null)" || break
            read -r _ pid _ <<< "${stat##*) }" || break
          done
`

// auditModelWorkerVersion takes the worker's <version> below /home/runner/actions-runner/cached/ or the
// literal /home/runner/actions-runner/extracted/bin/Runner.Worker, or none for a worker anywhere else
// (issues #853 and #1097).
const auditModelWorkerVersion = `          case "${worker}" in
            /home/runner/actions-runner/cached/*/bin/Runner.Worker) version="${worker#/home/runner/actions-runner/cached/}" && version="${version%/bin/Runner.Worker}" ;;
            /home/runner/actions-runner/extracted/bin/Runner.Worker) version="extracted" ;;
            *) version="" ;;
          esac
`

// The binding's refusals and the line that takes R out of the worker: no Runner.Worker among the
// ancestors, one at another place than one version directory below cached, and a link from /home/runner
// down to R (issue #853). The record step, before the session, names the worker or the link it found.
const (
	auditModelRootNoneBranch = `          if [ -z "${worker}" ]; then
            echo "::error title=Audit model::the runner root check found no Runner.Worker among the step's ancestor processes, want the one that runs this step: see runbook step 10"
            exit 1
          fi
`
	auditModelRootPlaceBranch = `          if [ -z "${version}" ] || [ "${version}" != "${version%%/*}" ] || [ "${version}" = "." ] || [ "${version}" = ".." ] || [ "${version}" != "${version//[[:cntrl:]]/}" ] || [ ! -f "${worker}" ]; then
            echo "::error title=Audit model::the runner root check found the step's Runner.Worker at ${worker//[[:cntrl:]%]/?}, want /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker: see runbook step 10"
            exit 1
          fi
`
	auditModelRunnerRootLine = "          runner=\"${worker%/bin/Runner.Worker}\"\n"
	auditModelRootLinkLoop   = `          part="${runner}"
          while :; do
            if [ -L "${part}" ]; then
              echo "::error title=Audit model::the runner root check found a link at ${part//[[:cntrl:]%]/?}, on the path of the step's Runner.Worker: see runbook step 10"
              exit 1
            fi
            case "${part}" in
              "/home/runner"/*) part="${part%/*}" ;;
              *) break ;;
            esac
          done
`
	// The verify step's three root refusals name the root /srv/audit/node.paths records, never the worker
	// or a component of its path, which the session can rename after the record step ran (issue #847's
	// audit finding M1, issue #853).
	auditModelVerifyRootNoneBranch = `          if [ -z "${worker}" ]; then
            echo "::error title=Audit model::the runner root check found no Runner.Worker among the step's ancestor processes, want the root /srv/audit/node.paths records: ${rootshown}: see runbook step 10"
            exit 1
          fi
`
	auditModelVerifyRootPlaceBranch = `          if [ -z "${version}" ] || [ "${version}" != "${version%%/*}" ] || [ "${version}" = "." ] || [ "${version}" = ".." ] || [ "${version}" != "${version//[[:cntrl:]]/}" ] || [ ! -f "${worker}" ]; then
            echo "::error title=Audit model::the runner root check found no executing Runner.Worker at /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker, want the root /srv/audit/node.paths records: ${rootshown}: see runbook step 10"
            exit 1
          fi
`
	auditModelVerifyRootLinkLoop = `          part="${runner}"
          while :; do
            if [ -L "${part}" ]; then
              echo "::error title=Audit model::the runner root check found a link on the path of the step's Runner.Worker, want none, and the root /srv/audit/node.paths records: ${rootshown}: see runbook step 10"
              exit 1
            fi
            case "${part}" in
              "/home/runner"/*) part="${part%/*}" ;;
              *) break ;;
            esac
          done
`
)

// The node checks both steps run, node by node, before any node is digested or compared (issue #847):
// node24, the node the upload action runs on, is there; no component from /home/runner down to a node,
// nor the node's own lib or lib/node, is a link; the node is a regular file and its own real path; and it
// has no third global folder, $PREFIX/lib/node. A link is refused by its full path, never by a glob, and
// the release's own bin/npm, bin/npx and bin/corepack links are never examined.
const (
	auditModelNode24Branch = "          if [ ! -f \"${externals}/node24/bin/node\" ]; then\n" +
		"            echo \"::error title=Audit model::the runner node check found no regular file at ${externals//[[:cntrl:]%]/?}/node24/bin/node, the node the upload action runs on: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	// auditModelExternalsRuleCond is the rule every externals link but the runner's own breaks: R/externals
	// to R/externals.<version>, a directory named directly by the link's text, or, since the hosted image
	// links it into its own cache, to a root-owned directory below /opt/runner-cache/ that neither group nor
	// world can write: its owner and its mode are the ones the step's single stat read, and an empty owner,
	// or a mode that is empty or one group or world may write, is refused (issue #867, issue #869's audit
	// finding S1).
	auditModelExternalsRuleCond = "            if [ \"${direct}\" != \"${target}\" ] || [ -L \"${target}\" ] || [ ! -d \"${target}\" ] || { { [ \"${release}\" = \"${target}\" ] || [ -z \"${release}\" ] || [ \"${release}\" != \"${release//[^0-9A-Za-z._-]/}\" ] || [ -z \"${release//./}\" ]; } && { [ \"${cached}\" = \"${target}\" ] || [ \"${owner}\" != 0 ] || [ -z \"${mode}\" ] || [ \"${mode}\" != \"${mode//[^0-7]/}\" ] || (( 8#${mode} & 8#022 )); }; }; then\n"
	// auditModelExternalsRuleBranch is the record step's refusal of the rule: it runs before any session, so
	// it prints the link's text and its resolved target, each with its control characters and its %
	// rendered as ? (issue #867's review).
	auditModelExternalsRuleBranch = auditModelExternalsRuleCond +
		"              echo \"::error title=Audit model::the link check found the externals link ${runner//[[:cntrl:]%]/?}/externals with the text ${text//[[:cntrl:]%]/?}, resolving to ${target//[[:cntrl:]%]/?}, want a link to the directory ${runner//[[:cntrl:]%]/?}/externals.<version> or to a root-owned directory below /opt/runner-cache/ that neither group nor world can write, itself no link: see runbook step 10\"\n" +
		"              exit 1\n" +
		"            fi\n"
	// auditModelVerifyExternalsRuleBranch is the verify step's refusal of the rule: it runs after a session
	// that may own every path under /home/runner, so it names its check and the root node.paths records,
	// never the link's text or its target (issue #847's audit finding M1, issue #867's review).
	auditModelVerifyExternalsRuleBranch = auditModelExternalsRuleCond +
		"              echo \"::error title=Audit model::the link check found the externals link ${rootshown}/externals, want a link, named directly, to the directory ${rootshown}/externals.<version> under the root /srv/audit/node.paths records or to a root-owned directory below /opt/runner-cache/ that neither group nor world can write: see runbook step 10\"\n" +
		"              exit 1\n" +
		"            fi\n"
	// auditModelExternalsHead and auditModelExternalsTail resolve the runner's externals directory around
	// the rule's refusal before either step reads a node: the hosted image's R/externals is a link to
	// R/externals.<version> (actions/runner src/Misc/layoutbin/update.sh.template at 59540b3e) or into the
	// image's cache under /opt/runner-cache, and every later line reads ${externals}, the resolved real path
	// (issue #867, issue #869).
	auditModelExternalsHead = "          externals=\"${runner}/externals\"\n" +
		"          if [ -L \"${externals}\" ]; then\n" +
		"            text=\"$(/usr/bin/gnureadlink \"${externals}\")\" || text=\"\"\n" +
		"            target=\"$(/usr/bin/gnureadlink -f \"${externals}\")\" || target=\"\"\n" +
		"            case \"${text}\" in\n" +
		"              /*) direct=\"${text%/}\" ;;\n" +
		"              *) direct=\"${runner}/${text%/}\" ;;\n" +
		"            esac\n" +
		"            release=\"${target#\"${runner}\"/externals.}\"\n" +
		"            cached=\"${target#/opt/runner-cache/}\"\n"
	// auditModelRecordExternalsOwner and auditModelVerifyExternalsOwner read the externals target's owner and
	// its mode with one stat each, so the rule compares nothing no read gave: a stat that fails leaves both
	// empty and the rule refuses them, the empty owner first, as no uid 0, and an empty mode too. The record
	// step prints what it read, its path with its owner and its mode, so a refusal for either shows both in
	// the same run; the verify step reads the same pair with its stderr discarded and prints nothing, since
	// its output may name a path only the recorded root (issue #869's audit finding S1, review findings 1
	// and 2).
	auditModelRecordExternalsOwner = "            owner=\"\"\n" +
		"            mode=\"\"\n" +
		"            if [ -d \"${target}\" ]; then\n" +
		"              info=\"$(/usr/bin/gnustat -c '%u %a' -- \"${target}\")\" || info=\"\"\n" +
		"              owner=\"${info% *}\"\n" +
		"              mode=\"${info#* }\"\n" +
		"              echo \"the externals target ${target//[[:cntrl:]%]/?}: owner ${owner}, mode ${mode}\"\n" +
		"            fi\n"
	auditModelVerifyExternalsOwner = "            owner=\"\"\n" +
		"            mode=\"\"\n" +
		"            if [ -d \"${target}\" ]; then\n" +
		"              info=\"$(/usr/bin/gnustat -c '%u %a' -- \"${target}\" 2>/dev/null)\" || info=\"\"\n" +
		"              owner=\"${info% *}\"\n" +
		"              mode=\"${info#* }\"\n" +
		"            fi\n"
	// auditModelExternalsCacheBranch and auditModelVerifyExternalsCacheBranch check every directory between
	// the image's cache directory and a target below it: no link, root's ownership and no group or world
	// write for each, not the target alone; each ancestor's owner and its mode come from one stat, split into
	// aowner and amode, as the target's do, and the record step's refusal names the ancestor it found with the
	// owner and the mode the run read, so a refusal for either shows both; the verify step reads them with its
	// stderr discarded and its refusal names no path the session chose (issue #869's review finding 3, review
	// round 2).
	auditModelExternalsCacheBranch = "            if [ \"${cached}\" != \"${target}\" ]; then\n" +
		"              ancestor=\"${target%/*}\"\n" +
		"              while :; do\n" +
		"                ainfo=\"$(/usr/bin/gnustat -c '%u %a' -- \"${ancestor}\")\" || ainfo=\"\"\n" +
		"                aowner=\"${ainfo% *}\"\n" +
		"                amode=\"${ainfo#* }\"\n" +
		"                if [ -L \"${ancestor}\" ] || [ \"${aowner}\" != 0 ] || [ -z \"${amode}\" ] || [ \"${amode}\" != \"${amode//[^0-7]/}\" ] || (( 8#${amode} & 8#022 )); then\n" +
		"                  echo \"::error title=Audit model::the cache directory check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, on the way from /opt down to the externals target ${target//[[:cntrl:]%]/?}, want no link, root's ownership and no group or world write in each: see runbook step 10\"\n" +
		"                  exit 1\n" +
		"                fi\n" +
		"                case \"${ancestor}\" in\n" +
		"                  \"/opt/runner-cache\"|\"/opt/runner-cache\"/*) ancestor=\"${ancestor%/*}\" ;;\n" +
		"                  *) break ;;\n" +
		"                esac\n" +
		"              done\n" +
		"            fi\n"
	auditModelVerifyExternalsCacheBranch = "            if [ \"${cached}\" != \"${target}\" ]; then\n" +
		"              ancestor=\"${target%/*}\"\n" +
		"              while :; do\n" +
		"                ainfo=\"$(/usr/bin/gnustat -c '%u %a' -- \"${ancestor}\" 2>/dev/null)\" || ainfo=\"\"\n" +
		"                aowner=\"${ainfo% *}\"\n" +
		"                amode=\"${ainfo#* }\"\n" +
		"                if [ -L \"${ancestor}\" ] || [ \"${aowner}\" != 0 ] || [ -z \"${amode}\" ] || [ \"${amode}\" != \"${amode//[^0-7]/}\" ] || (( 8#${amode} & 8#022 )); then\n" +
		"                  echo \"::error title=Audit model::the cache directory check found a directory between /opt and the externals directory below /opt/runner-cache/ under the root ${rootshown}, want no link, root's ownership and no group or world write in each: see runbook step 10\"\n" +
		"                  exit 1\n" +
		"                fi\n" +
		"                case \"${ancestor}\" in\n" +
		"                  \"/opt/runner-cache\"|\"/opt/runner-cache\"/*) ancestor=\"${ancestor%/*}\" ;;\n" +
		"                  *) break ;;\n" +
		"                esac\n" +
		"              done\n" +
		"            fi\n"
	auditModelExternalsTail = "            externals=\"${target}\"\n" +
		"          fi\n"
	// auditModelExternalsLines and auditModelVerifyExternalsLines are the record and the verify step's
	// resolution, each with its own refusal and its own read of the target's owner and mode, and the record
	// step with its echo of what it read (issue #867's review, issue #869's review finding 1).
	auditModelExternalsLines = auditModelExternalsHead + auditModelRecordExternalsOwner +
		auditModelExternalsRuleBranch + auditModelExternalsCacheBranch + auditModelExternalsTail
	auditModelVerifyExternalsLines = auditModelExternalsHead + auditModelVerifyExternalsOwner +
		auditModelVerifyExternalsRuleBranch + auditModelVerifyExternalsCacheBranch + auditModelExternalsTail
	// auditModelExternalsRecordedBranch is the verify step's requirement that the resolved externals
	// directory be the one node.paths records, by the node24 line the record step always records, naming
	// the recorded root alone (issue #867).
	auditModelExternalsRecordedBranch = "          if [[ \"${nl}${recorded}${nl}\" != *\"${nl}${externals}/node24/bin/node${nl}\"* ]]; then\n" +
		"            echo \"::error title=Audit model::the link check found an externals directory other than the one /srv/audit/node.paths records under the root ${rootshown}: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditModelNodeShownLine  = "            shown=\"${node//[[:cntrl:]%]/?}\"\n"
	auditModelNodeLinkBranch = "              if [ -L \"${part}\" ]; then\n" +
		"                echo \"::error title=Audit model::the link check found a link at ${part//[[:cntrl:]%]/?}, on the path of the runner node ${shown}: see runbook step 10\"\n" +
		"                exit 1\n" +
		"              fi\n"
	// auditModelNodeAloneLinkBranch is the link refusal as a step that reads a node and no component above
	// it: a symlinked externals/, externals/node*/ or bin/ moves the node's PREFIX, and with it node's third
	// global folder, out of the path the step read, so the accepted shape walks every component up to
	// /home/runner (issue #847).
	auditModelNodeAloneLinkBranch = "              if [ -L \"${node}\" ]; then\n" +
		"                echo \"::error title=Audit model::the link check found a link at ${part//[[:cntrl:]%]/?}, on the path of the runner node ${shown}: see runbook step 10\"\n" +
		"                exit 1\n" +
		"              fi\n"
	auditModelNodeRegularBranch = "            if [ ! -f \"${node}\" ]; then\n" +
		"              echo \"::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10\"\n" +
		"              exit 1\n" +
		"            fi\n"
	auditModelNodeRealPathBranch = "            if [ \"$(/usr/bin/gnureadlink -f \"${node}\")\" != \"${node}\" ]; then\n" +
		"              echo \"::error title=Audit model::the link check found that the runner node ${shown} is not its own real path: see runbook step 10\"\n" +
		"              exit 1\n" +
		"            fi\n"
	auditModelLibLinkBranch = "              if [ -L \"${part}\" ]; then\n" +
		"                echo \"::error title=Audit model::the link check found a link at ${part//[[:cntrl:]%]/?}, beside the runner node ${shown}: see runbook step 10\"\n" +
		"                exit 1\n" +
		"              fi\n"
	auditModelLibNodeBranch = "            if [ -e \"${node%/bin/node}/lib/node\" ]; then\n" +
		"              echo \"::error title=Audit model::the node global folder check found ${shown%/bin/node}/lib/node, the third global folder of the runner node ${shown}: see runbook step 10\"\n" +
		"              exit 1\n" +
		"            fi\n"

	// auditModelNodeBody is every check both steps' loops run on one node, whole, from its own part down
	// to its third global folder: each refusal names the node by shown, its path with its control
	// characters replaced by ?, so a name holding a newline cannot start a workflow command of its own
	// (issue #847).
	auditModelNodeBody = "            part=\"${node}\"\n" +
		"            while :; do\n" +
		auditModelNodeLinkBranch +
		"              case \"${part}\" in\n" +
		"                \"/home/runner\"/*) part=\"${part%/*}\" ;;\n" +
		"                \"${externals}\"/*) part=\"${part%/*}\" ;;\n" +
		"                *) break ;;\n" +
		"              esac\n" +
		"            done\n" +
		auditModelNodeRegularBranch +
		auditModelNodeRealPathBranch +
		"            for part in \"${node%/bin/node}/lib\" \"${node%/bin/node}/lib/node\"; do\n" +
		auditModelLibLinkBranch +
		"            done\n" +
		auditModelLibNodeBranch

	// auditModelRecordNodeChecks is every node check the record step runs, whole: node24's requirement and
	// the loop over R/externals/node*/bin/node the others sit in, each accepted node printed with its owner
	// and its mode and joining the set the step digests and records (issue #869).
	auditModelRecordNodeChecks = auditModelExternalsLines +
		auditModelNode24Branch +
		"          nodes=()\n" +
		"          for node in \"${externals}\"/node*/bin/node; do\n" +
		auditModelNodeShownLine +
		auditModelNodeBody +
		"            info=\"$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- \"${node}\")\" || info=\"owner and mode unreadable\"\n" +
		"            echo \"the runner node ${shown}: ${info//[[:cntrl:]%]/?}\"\n" +
		"            nodes+=(\"${node}\")\n" +
		"          done\n"

	// auditModelVerifyNodeChecks is the verify step's loop over the node set it found, whose every node
	// node.paths records by then: it takes no node of its own and joins none to the set, so a refusal
	// inside it names a recorded path alone (issue #847's audit finding M1).
	auditModelVerifyNodeChecks = "          for node in \"${nodes[@]}\"; do\n" +
		auditModelNodeShownLine +
		auditModelNodeBody +
		"          done\n"
)

// The verify step's three readings of what the record step installed (issue #847): the root and the node
// set are read back from /srv/audit/node.paths first, before the step finds a root of its own, the root it
// re-locates must be the recorded one, and the node set it finds must be the recorded list, before any
// node is checked or any digest is read; the node set's refusal names counts alone, never a path it found.
const (
	auditModelRecordedRead = "          recorded=\"$(/usr/bin/gnucat /srv/audit/node.paths)\" || { echo \"::error title=Audit model::the node set check could not read /srv/audit/node.paths: see runbook step 10\"; exit 1; }\n"
	// auditModelRootRecordedLines take the recorded root, the recorded file's first line, into root, and its
	// printable form into rootshown, once, before any refusal names it: the refusals print rootshown, whose
	// control characters and % are ?, so no line of the recorded file starts a second workflow command and no
	// %0A breaks an annotation's text (issue #882).
	auditModelRootRecordedLines = "          root=\"${recorded%%\"${nl}\"*}\"\n" +
		"          rootshown=\"${root//[[:cntrl:]%]/?}\"\n"
	auditModelRootRecordedBranch = "          if [ \"${runner}\" != \"${root}\" ]; then\n" +
		"            echo \"::error title=Audit model::the runner root check found a root other than the one /srv/audit/node.paths records, ${rootshown}: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditModelNodesFound    = "          nodes=(\"${externals}\"/node*/bin/node)\n"
	auditModelFoundLine     = "          found=\"$(printf '%s\\n' \"${runner}\" \"${nodes[@]}\")\"\n"
	auditModelNodeSetBranch = "          if [ \"${found}\" != \"${recorded}\" ]; then\n" +
		"            echo \"::error title=Audit model::the node set check found ${#nodes[@]} runner nodes where /srv/audit/node.paths records $(($(printf '%s\\n' \"${recorded}\" | /usr/bin/gnuwc -l) - 1)): see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
	auditModelVerifyDigestsBranch = "          if ! /usr/bin/gnutimeout --kill-after=5 60 /usr/bin/gnusha256sum --check --strict /srv/audit/actions.sha256; then\n" +
		"            echo \"::error title=Audit model::the upload action's code is not the code the job recorded before the model session: see runbook step 10\"\n" +
		"            exit 1\n" +
		"          fi\n"
)

// auditModelTreeLine is the record step's list of the upload action's tree, every entry of it - a file, a
// directory, a link with the target it points at, or a device node alike - NUL-terminated and sorted with
// sort -z in the byte order LC_ALL=C pins, so a path or a link target holding a newline prints one entry
// and not two entries' lines; auditModelTreeLinks is the search for a link anywhere in that tree the same
// trap pair runs one line before the list, whose result the step refuses after it; auditModelTreeInstall
// installs that list root-owned with mode 0444 under /srv/audit, where the session cannot rewrite it. A
// digest covers a file's bytes and nothing else, so a file the session added, a directory it put in place of
// one (a link it adds is an `l` entry the recorded list does not hold), is a change only the entry list shows (issue #813, item
// 10, the round's audit L1 and review S3, issues #847 and its audit finding N2 and round 4).
const (
	auditModelTreeLinks   = "          links=\"$(find \"/home/runner/work/_actions/actions/upload-artifact\" -type l -print)\"\n"
	auditModelTreeLine    = "          find \"/home/runner/work/_actions/actions/upload-artifact\" -printf '%y %p %l\\0' | LC_ALL=C /usr/bin/gnusort -z > \"${RUNNER_TEMP}/actions.list\"\n"
	auditModelTreeInstall = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 \"${RUNNER_TEMP}/actions.list\" /srv/audit/actions.list\n"
)

// auditModelTreeLinkBranch is the record step's refusal of a link anywhere in the upload action's tree: the
// list of the tree's entries writes an entry's type, path and a link's target as blank-separated fields, so a
// recorded link `/A/a b -> c` and a replacement `/A/a -> b c` print the same entry, and splitting the fields
// into records of their own leaves sort -z to sort them apart. The pinned action ships no symlink, so the
// record step refuses every link before the model session runs, one ::error line naming each link's path with
// its control characters as ?, and the verify step's %y refuses a link the session adds afterwards (issue
// #847, round 4).
const auditModelTreeLinkBranch = "          if [ -n \"${links}\" ]; then\n" +
	"            echo \"::error title=Audit model::the upload action's tree check found a link at ${links//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
	"            exit 1\n" +
	"          fi\n"

// auditModelListCompareBranch is the verify step's listing of the tree through one pipe into the
// root-only PATH's /usr/bin/cmp -s, against the list the record step installed: never the bare word the
// shell resolves through PATH, and never a file of the verify step's own under $RUNNER_TEMP, which the
// model session could have written after the record step ran. The list holds each entry's type, its path
// and, for a link, the target it points at, in NUL-terminated entries sorted with sort -z, and it is
// compared before any digest is read: a FIFO in a file's place would stop sha256sum at its open, so the
// compare that reads no file's bytes runs first. The tree's path is quoted, as it is in the record step,
// and find's own stderr goes to /dev/null, since its "Permission denied" line names a path the model
// session chose (issue #847). A tree the session changed or added to fails the step before the action's
// code runs: a link it adds is an `l` entry the recorded list does not hold (issue #813, item 10, issues
// #836 and #847, and issue #847's audit finding N2).
const auditModelListCompareBranch = "          if ! find \"/home/runner/work/_actions/actions/upload-artifact\" -printf '%y %p %l\\0' 2>/dev/null | LC_ALL=C /usr/bin/gnusort -z | /usr/bin/cmp -s - /srv/audit/actions.list; then\n" +
	"            echo \"::error title=Audit model::the upload action's tree is not the tree the job recorded before the model session: see runbook step 10\"\n" +
	"            exit 1\n" +
	"          fi\n"

// auditModelRecordDigests is the record step's digests' group, whole, inside its trap pair: the runner's
// own unpacked copy of the upload action, every file of it, and the nodes the node checks accepted, each by
// its own real path, in byte order, into the manifest (issue #847).
const auditModelRecordDigests = "          trap unreadable ERR\n" +
	"          {\n" +
	"            find \"/home/runner/work/_actions/actions/upload-artifact\" -type f -print0 | /usr/bin/gnusort -z | xargs -0 -r /usr/bin/gnusha256sum\n" +
	"            /usr/bin/gnusha256sum -- \"${nodes[@]}\"\n" +
	"          } > \"${manifest}\"\n" +
	"          trap - ERR\n"

// auditModelNodePathsWrite and auditModelNodePathsInstall record the runner root on the first line of
// /srv/audit/node.paths and each node after it, root-owned with mode 0444 where the session cannot rewrite
// them: the verify step re-locates the root and recomputes the node set, and compares both with these
// (issue #847).
const (
	auditModelNodePathsWrite   = "          printf '%s\\n' \"${runner}\" \"${nodes[@]}\" > \"${RUNNER_TEMP}/node.paths\"\n"
	auditModelNodePathsInstall = "          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 \"${RUNNER_TEMP}/node.paths\" /srv/audit/node.paths\n"
)

// auditModelNoModulesBranch is the record and the verify step's refusal of a node_modules directory on the
// upload action's path - from the action's own directory up to /, the last place node looks - or in the
// runner's global folders, /home/runner/.node_modules and /home/runner/.node_libraries: node loads code out
// of one, and no digest of the action's own tree covers it (issue #813, item 10, the round's audit L1 and
// review S3). Node's third global folder, $PREFIX/lib/node, is no clause of this refusal any more: each
// node's own check refuses it, by its own path under the runner root, in both steps (issues #836, #847).
const auditModelNoModulesBranch = "          if [ -e /home/runner/work/_actions/actions/node_modules ] || [ -e /home/runner/work/_actions/node_modules ] || [ -e /home/runner/work/node_modules ] || [ -e /home/runner/node_modules ] || [ -e /home/node_modules ] || [ -e /node_modules ] || [ -e /home/runner/.node_modules ] || [ -e /home/runner/.node_libraries ]; then\n" +
	"            echo \"::error title=Audit model::a node_modules directory is on the upload action's path or in the runner's global folders: see runbook step 10\"\n" +
	"            exit 1\n" +
	"          fi\n"

// auditModelCoveredBranch is the record step's guard that the manifest it installed names the action's
// code, by the path sha256sum writes in column 67, and auditModelNodeCoveredBranch the same guard for one
// node of the set, taken by its own path: a manifest that names neither is the check that silently covers
// less (issue #847).
const auditModelCoveredBranch = "          if ! awk -v want=\"/home/runner/work/_actions/actions/upload-artifact/\" 'index($0, want) == 67 { found = 1 } END { exit !found }' /srv/audit/actions.sha256; then\n" +
	"            echo \"::error title=Audit model::the manifest check found no digest of the upload action's code under /home/runner/work/_actions/actions/upload-artifact, whose entries are: $(find \"/home/runner/work/_actions/actions/upload-artifact\" -mindepth 1 -printf '%p ' | /usr/bin/gnutr '[:cntrl:]%' '?')see runbook step 10\"\n" +
	"            exit 1\n" +
	"          fi\n"

// auditModelNodeCoveredBranch is the manifest's coverage guard for one node, and
// auditModelNodeCoveredLoop the loop the record step runs it in for every node it digested: a node without
// a digest line is a node the manifest does not cover, and the loop says which one (issue #847).
const (
	auditModelNodeCoveredBranch = "            if ! awk -v want=\"${node}\" 'substr($0, 67) == want { found = 1 } END { exit !found }' /srv/audit/actions.sha256; then\n" +
		"              echo \"::error title=Audit model::the manifest check found no digest of the runner node ${node//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
		"              exit 1\n" +
		"            fi\n"
	auditModelNodeCoveredLoop = "          for node in \"${nodes[@]}\"; do\n" +
		auditModelNodeCoveredBranch +
		"          done\n"

	// auditModelCoverageGuard is both guards, the action's and every node's: the coverage the record step
	// loses whole when it loses them (issue #847).
	auditModelCoverageGuard = auditModelCoveredBranch + auditModelNodeCoveredLoop
)

// auditModelRecordBlock is the record step, whole: its dash through its last line, as the accepted shape
// writes it, which is the shipped step. It finds the runner root R by its bin/Runner.Worker, work pruned,
// and refuses no root and more than one; checks every R/externals/node*/bin/node - node24 is there, no
// component from /home/runner down to a node nor its lib or lib/node is a link, each is a regular file and
// its own real path, and none has a third global folder - before it digests the runner's own unpacked copy
// of the upload action and those nodes by their own paths; installs the manifest and the runner root and
// node set root-owned with mode 0444 under /srv/audit, which the session cannot write either; records the
// tree's every entry the same way, NUL-terminated and sorted with sort -z, and refuses a link it finds
// anywhere in that tree before the model session runs, since a link's target is the session's to choose and
// two links whose names and targets hold blanks print the same blank-separated entry; and refuses a
// node_modules directory on the action's path or in the runner's global folders, and a manifest that names
// neither the action's code nor every node. Its timeout-minutes of 5 covers its searches, and its ERR trap,
// its own output on fd 3 and its own ::error line keep a tree it cannot read from ending the step with set
// -e's bare exit; its several-roots refusal renders the paths it found with their control characters as ?,
// as every other refusal does (issue #813, item 10, issues #836 and #847).
const auditModelRecordBlock = "      - name: Record the upload action's digests\n" +
	auditPrivilegedShellLine +
	"        timeout-minutes: 5\n" +
	"        run: |\n" +
	"          set -euo pipefail\n" +
	auditModelRecordTrapLines +
	"          manifest=\"${RUNNER_TEMP}/actions.sha256\"\n" +
	auditModelWorkerWalk +
	auditModelRootNoneBranch +
	auditModelWorkerVersion +
	auditModelRootPlaceBranch +
	auditModelRunnerRootLine +
	auditModelRootLinkLoop +
	auditModelRecordNodeChecks +
	auditModelRecordDigests +
	"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 \"${manifest}\" /srv/audit/actions.sha256\n" +
	"          /usr/bin/gnurm -f \"${manifest}\"\n" +
	auditModelNodePathsWrite +
	auditModelNodePathsInstall +
	"          /usr/bin/gnurm -f \"${RUNNER_TEMP}/node.paths\"\n" +
	"          trap unreadable ERR\n" +
	auditModelTreeLinks +
	auditModelTreeLine +
	"          trap - ERR\n" +
	auditModelTreeLinkBranch +
	auditModelTreeInstall +
	"          /usr/bin/gnurm -f \"${RUNNER_TEMP}/actions.list\"\n" +
	auditModelNoModulesBranch +
	auditModelCoverageGuard

// auditModelRecordTrapLines is the head of the record step's script that keeps a search it cannot read from
// ending the step with set -e's own bare exit: the output descriptor its failures go to (fd 3, since the
// digests' group sends fd 1 to the manifest), the function that writes the step's ::error line there, and
// the ERR trap that runs it around each search (issue #813, item 10, the round's audit L2).
const auditModelRecordTrapLines = "          exec 3>&1\n" +
	"          unreadable() {\n" +
	"            echo \"::error title=Audit model::the upload action's tree could not be read: see runbook step 10\" >&3\n" +
	"          }\n"

// auditModelVerifyBlock is the verify step, whole: it reads the root and the node set the record step
// installed, re-locates the runner root R, requires the root it found to be the recorded one, runs the node
// checks again over every R/externals/node*/bin/node, and requires the node set it found to be the recorded
// list before it names any node, then checks the immutability the step before the model session set - every
// entry of the action's tree and of each node's directory root:root with no write bit, and the immutable flag
// on each directory whose entry names them, each printed with what it found (issue #863) - and lists the tree
// and compares the list with the one the record step
// installed through the root-only PATH's /usr/bin/cmp -s in one pipe that leaves no file of the step's own
// under $RUNNER_TEMP, runs the root-only PATH's /usr/bin/sha256sum --check --strict against the manifest
// under /usr/bin/timeout --kill-after=5 60, and re-checks the node_modules refusal, each branch naming
// runbook step 10, so the run fails before the action's code runs at all. Both of its finds send their own
// stderr to /dev/null, and
// both the list it compares and the list the record step installed hold NUL-terminated entries sorted with
// sort -z. No refusal it draws after the model session names a path the session could have chosen: each
// names a literal, a count, or a path the step has already required to be the one the
// root-owned /srv/audit/node.paths records (issues #836, #847, #863).
const auditModelVerifyBlock = "      - name: Verify the upload action's digests\n" +
	"        timeout-minutes: 5\n" +
	"        env:\n" +
	"          PATH: /usr/sbin:/usr/bin:/sbin:/bin\n" +
	"        run: |\n" +
	"          set -euo pipefail\n" +
	"          nl=$'\\n'\n" +
	auditModelRecordedRead +
	auditModelRootRecordedLines +
	auditModelWorkerWalk +
	auditModelVerifyRootNoneBranch +
	auditModelWorkerVersion +
	auditModelVerifyRootPlaceBranch +
	auditModelRunnerRootLine +
	auditModelVerifyRootLinkLoop +
	auditModelRootRecordedBranch +
	auditModelVerifyExternalsLines +
	auditModelExternalsRecordedBranch +
	auditModelNode24Branch +
	auditModelNodesFound +
	auditModelFoundLine +
	auditModelNodeSetBranch +
	auditModelVerifyNodeChecks +
	auditModelVerifyImmutableChecks +
	auditModelListCompareBranch +
	auditModelVerifyDigestsBranch +
	auditModelNoModulesBranch

// auditWithoutLastLine returns the step block without its script's last line: a step that stops one line
// before the pinned script's end, which the pin refuses with the pinned line it never reached (issue #847's
// review findings). The line is whichever the shipped step ends with - the fi that closes its node_modules
// refusal, or, since issue #847 moved node's third global folder into each node's own check, the done that
// closes the record step's per-node coverage loop.
func auditWithoutLastLine(t *testing.T, block string) string {
	t.Helper()

	trimmed := strings.TrimSuffix(block, "\n")
	cut := strings.LastIndex(trimmed, "\n")

	if !strings.HasSuffix(block, "\n") || cut < 0 {
		t.Fatalf("the step's block %q ends no line of its own, want one line per script line (issue #847)", block)
	}

	return block[:cut+1]
}

// auditModelVerifyListFile is the verify step's list of the tree written to a file of the step's own under
// $RUNNER_TEMP, which the accepted shape's one pipe into /usr/bin/cmp -s does not write: the model session
// could have written the file the step then compares, and a step that leaves nothing there has nothing the
// session could have written (issue #836).
const auditModelVerifyListFile = "          find /home/runner/work/_actions/actions/upload-artifact -printf '%y %p\\n' | LC_ALL=C sort > \"${RUNNER_TEMP}/actions.list.verify\"\n"

// auditModelVerifyListFileLiteral is the same list written to the literal path $RUNNER_TEMP holds on
// GitHub-hosted runners, /home/runner/work/_temp: the two-line form the verify step carried before issue
// #836, guessing which directory the runner's temp is from what the step's own shell prints. The session
// could have written the file in either form, so the step's refusal of a file of its own must not depend on
// the variable's spelling (issue #836).
const auditModelVerifyListFileLiteral = "          find /home/runner/work/_actions/actions/upload-artifact -printf '%y %p\\n' | LC_ALL=C sort > \"/home/runner/work/_temp/actions.list.verify\"\n"

// auditModelUploadTail is the last lines of the model job's upload step, its inputs: a step pasted after
// them is a step after the upload, which is the job's last (issue #813, item 10).
const auditModelUploadTail = "          name: model-result\n          path: ${{ runner.temp }}/model-result.age\n          retention-days: 1\n          if-no-files-found: error\n"

// TestAuditWorkflowRefusesAnActionAfterTheModelStep pins issue #813's item 10 in the shape the maintainer
// took: the model job keeps one action, the artifact upload, because a job of its own runs on a fresh
// runner and cannot read this job's $RUNNER_TEMP. That one action's code is what the session's writes could
// have replaced, and its post: step runs by PATH lookup with the run's ACTIONS_RUNTIME_TOKEN, so the job
// runs it last, and only after the step that re-reads the digests the step before the session recorded
// root-owned and read-only under /srv/audit. Each case is one way of losing that: an action step anywhere
// else in the job, an upload with no verify step before it, a step after the upload, a verify step that is
// not directly before the upload, a manifest or a tree list recorded once sudo is gone or outside /srv/audit
// or not root-owned with mode 0444, a root search of another root, depth or prune than the shipped line, a
// verify step that is not the root-only PATH's /usr/bin/sha256sum --check --strict or /usr/bin/cmp -s, and the
// node_modules refusal missing from either step.
func TestAuditWorkflowRefusesAnActionAfterTheModelStep(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	// accepted is the shape the fixture is, and wants the record and verify steps' rules by name: the
	// cases that pin a check the two steps make want the rule's own words, not a word of the pin's quote of
	// the step's line, which a fragment of the rule's wording could pass for (issue #847's review findings,
	// N3).
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))
	wants := check.RecordAndVerifyStepWants()

	// afterTheModelStep is the accepted workflow with step inserted right after the step that runs the
	// model session: auditModelResultHead is the step after it, so the case's step is the one no action may
	// follow. It takes the case's own t, so a mutation whose anchor the fixture lacks fails that case alone
	// rather than ending the test from another goroutine, which the test binary reads as a panic.
	afterTheModelStep := func(t *testing.T, step string) string {
		t.Helper()

		return mutate(t, acceptedWorkflow, auditModelResultHead, step+auditModelResultHead)
	}

	// moved is the accepted workflow with step taken out of its place and put back before head. Each
	// mutation fails the case when its anchor is missing from the fixture, so a case whose step the fixture
	// no longer holds is loud rather than silently read as the accepted shape. It takes the case's own t, as
	// afterTheModelStep does.
	moved := func(t *testing.T, head, step string) string {
		t.Helper()

		return mutate(t, mutate(t, acceptedWorkflow, step, ""), head, step+head)
	}

	t.Run("the accepted shape runs the upload last, after the verify step", func(t *testing.T) {
		t.Parallel()

		if got := check.AuditWorkflow([]byte(acceptedWorkflow)); len(got) != 0 {
			t.Fatalf("AuditWorkflow(%s) = %q, want no message: the fixture is the accepted shape, and the model job's one action is the upload, its last step, directly after the step that re-reads the digests the record step installed (issue #813, item 10)", auditWorkflowFixture, got)
		}
	})

	t.Run("an action step after the model step is refused", func(t *testing.T) {
		t.Parallel()

		doc := afterTheModelStep(t, "      - name: Keep the result\n        timeout-minutes: 5\n        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2\n")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"Keep the result"},
			"an action step between the model step and the encrypt step")
	})

	t.Run("an upload with no verify step before it is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelVerifyBlock, "")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{auditModelVerifyStep},
			"the model job without the step that re-reads the upload action's digests")
	})

	t.Run("a step after the upload is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, mutate(t, acceptedWorkflow, auditModelVerifyBlock, ""),
			auditModelUploadTail, auditModelUploadTail+auditModelVerifyBlock)

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{`after "Upload the model's ciphertext"`},
			"a step after the upload, which is the model job's last")
	})

	t.Run("a verify step not directly before the upload is refused", func(t *testing.T) {
		t.Parallel()

		doc := moved(t, auditModelResultHead, auditModelVerifyBlock)

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{`after "` + auditModelVerifyStep + `"`},
			"the verify step before the encrypt step, with the upload two steps further on")
	})

	t.Run("a manifest step after the sudo removal is refused", func(t *testing.T) {
		t.Parallel()

		doc := moved(t, "      - name: Run the audit in Claude Code's sandbox\n", auditModelRecordBlock)

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{`after "Stop Docker and remove the runner user's sudo rule"`},
			"the record step after the step that removes the runner user's sudo rule, where sudo no longer works")
	})

	t.Run("a manifest written outside /srv/audit is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow,
			"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 \"${manifest}\" /srv/audit/actions.sha256\n",
			"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 \"${manifest}\" \"${RUNNER_TEMP}/actions.sha256\"\n")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/srv/audit/actions.sha256"},
			"the manifest installed in the runner user's $RUNNER_TEMP, where the session can rewrite it")
	})

	t.Run("a manifest not root-owned with mode 0444 is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow,
			"          /usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 \"${manifest}\" /srv/audit/actions.sha256\n",
			"          /usr/bin/sudo /usr/bin/gnuinstall -o \"$(/usr/bin/gnuid -u)\" -g \"$(/usr/bin/gnuid -g)\" -m 0644 \"${manifest}\" /srv/audit/actions.sha256\n")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"0444"},
			"the manifest installed writable by the runner's user, whom the model session runs as")
	})

	t.Run("a verify step without the root-only PATH is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow,
			"      - name: "+auditModelVerifyStep+"\n        timeout-minutes: 5\n        env:\n          PATH: /usr/sbin:/usr/bin:/sbin:/bin\n",
			"      - name: "+auditModelVerifyStep+"\n        timeout-minutes: 5\n")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{auditModelPath},
			"the verify step with the image's own PATH, whose directories the runner's user can write")
	})

	t.Run("a verify step whose sha256sum is resolved through PATH is refused", func(t *testing.T) {
		t.Parallel()

		// The digest check's line is the accepted shape's, whichever bound it runs under: the case takes the
		// root-only /usr/bin off the check itself, so the timeout's own spelling (issue #847's round 4) is no
		// part of what the case rewrites.
		doc := auditLineRewritten(t, acceptedWorkflow, "--strict /srv/audit/actions.sha256",
			func(line string) string { return strings.Replace(line, "/usr/bin/gnusha256sum", "sha256sum", 1) })

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/usr/bin/gnusha256sum"},
			"the verify step's sha256sum by the bare word the shell resolves through PATH")
	})

	t.Run("a verify step without --strict is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow,
			"/usr/bin/gnusha256sum --check --strict /srv/audit/actions.sha256",
			"/usr/bin/gnusha256sum --check /srv/audit/actions.sha256")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"--strict"},
			"the verify step's check without --strict, which passes on a manifest line it cannot read")
	})

	// Each case is one way of loosening the record step's binding of the runner root R to the Runner.Worker
	// that executes it: an unbounded walk, a walk from another process, a worker matched by less than its
	// bin/Runner.Worker, or a place other than one version directory below cached binds a root the kernel
	// never said runs the step, and the node the upload action runs on is then digested by a path the check
	// never read (issue #853).
	for _, tc := range []struct {
		name     string
		old, new string
	}{
		{
			name: "a walk with no bound",
			old:  "          for _ in 1 2 3 4 5 6 7 8 9 10; do\n",
			new:  "          while :; do\n",
		},
		{
			name: "a walk that starts at the step shell itself",
			old:  "          pid=\"${PPID}\"\n",
			new:  "          pid=\"$$\"\n",
		},
		{
			name: "a worker matched by its name anywhere in the path",
			old:  "              */bin/Runner.Worker) worker=\"${exe}\"; break ;;\n",
			new:  "              *Runner.Worker*) worker=\"${exe}\"; break ;;\n",
		},
		{
			name: "a worker placed anywhere under /home/runner",
			old:  "            /home/runner/actions-runner/cached/*/bin/Runner.Worker) version=",
			new:  "            /home/runner/*/bin/Runner.Worker) version=",
		},
	} {
		t.Run("a root binding with "+tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, auditModelRecordBlock, mutate(t, auditModelRecordBlock, tc.old, tc.new))

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{wants["record root"]},
				"the record step's binding of the runner root with "+tc.name+", which the shipped lines alone are: "+
					"a looser binding takes a root the kernel never said runs the step, and the node the upload action's "+
					"code runs on is then digested by a path the check never read")
		})

		t.Run("a verify step's root binding with "+tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, auditModelVerifyBlock, mutate(t, auditModelVerifyBlock, tc.old, tc.new))

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{wants["verify root"]},
				"the verify step's binding of the runner root with "+tc.name+": the root it requires to be node.paths' "+
					"first line is then one the kernel never said runs the step")
		})
	}

	t.Run("a record step without its coverage guard is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelCoverageGuard, "")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/srv/audit/actions.sha256"},
			"the record step with no guard that the manifest names the action's code and every node it digested, so a "+
				"manifest that names none of them passes as one that names them all (issue #847)")
	})

	t.Run("a record step without its node digests' coverage guard is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelNodeCoveredLoop, "")

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{wants["node digests covered"]},
			"the record step that digests every node but never checks that the manifest holds a line for each, so a node "+
				"whose digest the step could not write passes as one the manifest names")
	})

	// The tree's entry list: a digest covers a file's bytes alone, so a file the session adds to the tree, or
	// a directory it puts in place of one, is a change only the list shows. A list the session can rewrite
	// records nothing, and a verify step that reads no list, or resolves cmp through PATH, compares nothing
	// (issue #813, item 10, the round's audit L1 and review S3).
	t.Run("a tree list installed outside /srv/audit is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelTreeInstall,
			"          /usr/bin/sudo /usr/bin/install -o root -g root -m 0444 \"${RUNNER_TEMP}/actions.list\" \"${RUNNER_TEMP}/actions.list.kept\"\n")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/srv/audit/actions.list"},
			"the tree's list left in the runner user's $RUNNER_TEMP, where the model session can rewrite it")
	})

	t.Run("a tree list not root-owned with mode 0444 is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelTreeInstall,
			"          /usr/bin/sudo /usr/bin/install -o \"$(/usr/bin/id -u)\" -g \"$(/usr/bin/id -g)\" -m 0644 \"${RUNNER_TEMP}/actions.list\" /srv/audit/actions.list\n")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/srv/audit/actions.list"},
			"the tree's list installed writable by the runner's user, whom the model session runs as")
	})

	t.Run("a verify step without the tree comparison is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelListCompareBranch, "")

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/usr/bin/cmp"},
			"the verify step with no comparison of the tree's entries with the list the record step installed, so a "+
				"file the session added passes as no change at all")
	})

	t.Run("a verify step whose cmp is resolved through PATH is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelListCompareBranch,
			strings.Replace(auditModelListCompareBranch, "/usr/bin/cmp", "cmp", 1))

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"/usr/bin/cmp"},
			"the verify step's cmp by the bare word the shell resolves through PATH")
	})

	t.Run("a record step without the node_modules refusal is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelRecordBlock,
			mutate(t, auditModelRecordBlock, auditModelNoModulesBranch, ""))

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"node_modules"},
			"the record step that records the tree with a node_modules directory on the action's path, whose code "+
				"node loads out of it and no digest of the tree covers")
	})

	t.Run("a verify step without the node_modules refusal is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelVerifyBlock,
			mutate(t, auditModelVerifyBlock, auditModelNoModulesBranch, ""))

		auditRequireRefusal(t, check.AuditWorkflow([]byte(doc)), []string{"node_modules"},
			"the verify step that compares the tree with no refusal of a node_modules directory the session put on "+
				"the action's path after the record step ran")
	})
}

// TestAuditWorkflowPinsTheRecordAndVerifySteps pins issue #836's follow-ups of PR #833 to the model job's
// two model-free steps, in the shape issue #847 gave them. The record step's shipped lines are pinned: its
// timeout-minutes, so a stalled search cannot spend the session's budget; and the exec 3>&1 / unreadable()
// ERR trap pair, so a tree the step cannot read ends it with the step's own ::error line, never with set
// -e's bare exit. Both steps find the runner root by its bin/Runner.Worker, work pruned and depth 5, check
// every node under it - node24 is there, no component down to it nor its lib or lib/node is a link, it is a
// regular file and its own real path, and it has no third global folder - and refuse node_modules
// directories as before; the record step records the root and the node set for the verify step to compare
// with, and each node's third global folder, $PREFIX/lib/node, is refused node by node, where a glob in the
// condition fails open once the runner image holds two nodes (issue #836). The verify step compares the
// tree through one pipe into /usr/bin/cmp -s, so it writes no file of its own under $RUNNER_TEMP, which the
// model session could have written. And the model job's steps stay within its own timeout-minutes, with the
// 5 minutes of set-up and post steps, as the checks job's do (ADR 0040).
func TestAuditWorkflowPinsTheRecordAndVerifySteps(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	// recordStep and verifyStep return the accepted workflow with the step's block replaced by block. Each takes
	// the case's own t, so a mutation the fixture no longer holds fails that case alone rather than ending the
	// test from a subtest's goroutine, which the test binary reads as a panic.
	recordStep := func(t *testing.T, block string) string {
		t.Helper()

		return mutate(t, acceptedWorkflow, auditModelRecordBlock, block)
	}

	verifyStep := func(t *testing.T, block string) string {
		t.Helper()

		return mutate(t, acceptedWorkflow, auditModelVerifyBlock, block)
	}

	// unreadableFunction is the record step's ERR trap's function, whole, as the shipped step writes it.
	const unreadableFunction = "          unreadable() {\n" +
		"            echo \"::error title=Audit model::the upload action's tree could not be read: see runbook step 10\" >&3\n" +
		"          }\n"

	// The record step's shipped lines, one at a time: each case is a step the accepted shape's own text
	// would not draw a message for before issue #836, and each draws one the accepted shape does not. Each
	// case wants the whole want text of the rule it removes, not a word of the pin's quote of the step's
	// line, so that the pin's own refusal of the line cannot stand in for the rule's (issue #847's review
	// findings, N3).
	wants := check.RecordAndVerifyStepWants()

	for _, tc := range []struct {
		name  string
		block string
		want  []string
		what  string
	}{
		{
			name:  "a record step without its exec 3>&1",
			block: auditRemoving(t, auditModelRecordBlock, "          exec 3>&1\n"),
			want:  []string{wants["exec 3>&1"]},
			what: "the record step that sends the ERR trap's ::error line to fd 1, the digests' own output, and so " +
				"into the manifest it installs, instead of to the step's output on fd 3",
		},
		{
			name:  "a record step without its unreadable() function",
			block: auditRemoving(t, auditModelRecordBlock, unreadableFunction),
			want:  []string{wants["unreadable"]},
			what: "the record step whose ERR trap runs a function that is no command, so a search it cannot read " +
				"ends the step with no ::error line of its own",
		},
		{
			name:  "a record step without its trap unreadable ERR lines",
			block: auditRemoving(t, auditModelRecordBlock, "          trap unreadable ERR\n"),
			want:  []string{wants["digests trapped"]},
			what: "the record step that sets no ERR trap around its searches, so a tree it cannot read ends it " +
				"with set -e's bare exit instead of the runbook line the maintainer recovers from",
		},
		{
			name:  "a record step whose timeout-minutes is 1 in place of the shipped 5",
			block: mutate(t, auditModelRecordBlock, "        timeout-minutes: 5\n", "        timeout-minutes: 1\n"),
			want:  []string{check.TimeoutMinutesWant(1, 5)},
			what: "the record step with a timeout-minutes of its own that is not the shipped 5: the timeout " +
				"covers the step's searches and keeps a stalled one from spending the session's budget (ADR 0040)",
		},
		{
			name:  "a record step whose timeout-minutes is 7 in place of the shipped 5",
			block: mutate(t, auditModelRecordBlock, "        timeout-minutes: 5\n", "        timeout-minutes: 7\n"),
			want:  []string{check.TimeoutMinutesWant(7, 5)},
			what: "the record step with a timeout-minutes of 7, which is no 5 and puts the job's steps' own " +
				"timeouts past the job's",
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(recordStep(t, tc.block))), tc.want, tc.what)
		})
	}

	// Node's third global folder, $PREFIX/lib/node, is refused node by node, by the node's own path under
	// the runner root, in both steps (issue #847): the depth-limited search both steps used to run for it is
	// gone, so each case is one way of losing the per-node refusal, or of reading a glob in its place, which
	// leaves [ with too many words once the runner image holds two nodes and so fails open (issue #836).
	// Each case wants the whole want text of the rule it removes, which the pin's quote of the step's line
	// cannot hold, since the quote holds the line's words alone (issue #847's review findings, N3).
	for _, tc := range []struct {
		name string
		doc  string
		want []string
		what string
	}{
		{
			name: "a record step without the refusal of node's third global folder",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelLibNodeBranch)),
			want: []string{wants["node global folder refused"]},
			what: "the record step that refuses no $PREFIX/lib/node, node's third global folder, where node loads " +
				"code no digest of the action's tree covers",
		},
		{
			name: "a record step whose refusal of node's third global folder reads a glob",
			doc:  recordStep(t, mutate(t, auditModelRecordBlock, auditModelLibNodeBranch, auditModelLibNodeGlobBranch)),
			want: []string{wants["node global folder refused"]},
			what: "the record step whose refusal of node's third global folder reads the glob " +
				"/home/runner/*/externals/node*/lib/node, which leaves [ with too many words and so passes once " +
				"the runner image holds two nodes, in place of the node's own path",
		},
		{
			name: "a verify step without the refusal of node's third global folder",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelLibNodeBranch)),
			want: []string{wants["node global folder refused"]},
			what: "the verify step that refuses no $PREFIX/lib/node, node's third global folder, so a third " +
				"global folder the session planted passes the step before the action's code runs",
		},
		{
			name: "a verify step whose refusal of node's third global folder reads a glob",
			doc:  verifyStep(t, mutate(t, auditModelVerifyBlock, auditModelLibNodeBranch, auditModelLibNodeGlobBranch)),
			want: []string{wants["node global folder refused"]},
			what: "the verify step whose refusal of node's third global folder reads the glob " +
				"/home/runner/*/externals/node*/lib/node, which leaves [ with too many words and so passes once " +
				"the runner image holds two nodes, in place of the node's own path",
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.what)
		})
	}

	// The node checks both steps run before any node is digested or compared (issue #847): node24, the
	// node the upload action's runs.using names, is there; no component from /home/runner down to a node is
	// a link; a node's own lib and lib/node are no links; each node is a regular file and its own real path.
	// Each case removes one of them, or narrows it to the node alone, and the rule that reads it then runs
	// no such check.
	for _, tc := range []struct {
		name string
		doc  string
		want []string
		what string
	}{
		{
			name: "a record step without node24's requirement",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelNode24Branch)),
			want: []string{wants["node24 required"]},
			what: "the record step that digests whatever nodes it finds without requiring node24, the node the " +
				"upload action's runs.using names, so an image without it digests a set the action never runs on",
		},
		{
			name: "a verify step without node24's requirement",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelNode24Branch)),
			want: []string{wants["node24 required"]},
			what: "the verify step that compares the node set without requiring node24, so the run's action " +
				"could run on a node no digest covers",
		},
		{
			name: "a record step without the externals link rule",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelExternalsRuleBranch)),
			want: []string{wants["externals rule"]},
			what: "the record step that follows R/externals to any target, so a link the image or the job left " +
				"there moves every node it digests out of the runner root (issue #867)",
		},
		{
			name: "a verify step without the externals link rule",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelVerifyExternalsRuleBranch)),
			want: []string{wants["verify externals rule"]},
			what: "the verify step that follows R/externals to any target the session chose (issue #867)",
		},
		{
			name: "a record step whose externals refusal prints % as it stands",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, auditModelExternalsRuleBranch,
				strings.ReplaceAll(auditModelExternalsRuleBranch, "[[:cntrl:]%]", "[[:cntrl:]]"))),
			want: []string{wants["externals rule"]},
			what: "the record step that prints a % in the link's text or target as it stands, so a %0A in a " +
				"version directory's name becomes a line of its own once GitHub un-escapes it (issue #867's review)",
		},
		{
			name: "a verify step whose externals refusal prints the session's text and target",
			doc: verifyStep(t, mutate(t, auditModelVerifyBlock, auditModelVerifyExternalsRuleBranch,
				auditModelExternalsRuleBranch)),
			want: []string{wants["verify externals rule"]},
			what: "the verify step that prints the link's text and the target it resolves to, paths the session " +
				"chose, whose %0A GitHub un-escapes into a line of its own (issue #847's audit finding M1, issue " +
				"#867's review)",
		},
		{
			name: "a verify step whose recorded-directory refusal prints the directory the session left",
			doc: verifyStep(t, mutate(t, auditModelVerifyBlock, auditModelExternalsRecordedBranch,
				strings.Replace(auditModelExternalsRecordedBranch, "under the root ${rootshown}",
					"at ${externals//[[:cntrl:]]/?}", 1))),
			want: []string{wants["externals recorded"]},
			what: "the verify step that names the externals directory it resolved after the session, a path the " +
				"session chose (issue #847's audit finding M1, issue #867's review)",
		},
		{
			name: "a record step whose externals rule follows a chain of links",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, auditModelExternalsRuleBranch,
				strings.Replace(auditModelExternalsRuleBranch, `[ "${direct}" != "${target}" ] || `, "", 1))),
			want: []string{wants["externals rule"]},
			what: "the record step whose externals rule reads readlink -f alone, so a link to a second link " +
				"hides a target the rule never checked (issue #867)",
		},
		{
			name: "a record step whose externals rule keeps the link text's trailing slash",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, "              *) direct=\"${runner}/${text%/}\" ;;\n",
				"              *) direct=\"${runner}/${text}\" ;;\n")),
			want: []string{wants["externals resolved"]},
			what: "the record step that compares the link's text with its trailing / against readlink -f, which " +
				"strips it, so a link the hosted image may write as externals.<version>/ is refused (issue #867's " +
				"review round 2)",
		},
		{
			name: "a verify step whose externals rule strips every trailing slash",
			doc: verifyStep(t, mutate(t, auditModelVerifyBlock, "              /*) direct=\"${text%/}\" ;;\n",
				"              /*) direct=\"${text%%+(/)}\" ;;\n")),
			want: []string{wants["verify externals resolved"]},
			what: "the verify step whose externals rule takes more spellings of the target than one trailing / " +
				"(issue #867's review round 2)",
		},
		{
			name: "a record step whose externals rule allows a version of dots alone",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, auditModelExternalsRuleBranch,
				strings.Replace(auditModelExternalsRuleBranch, ` || [ -z "${release//./}" ]`, "", 1))),
			want: []string{wants["externals rule"]},
			what: "the record step whose externals rule allows R/externals.. or R/externals..., a .. -shaped " +
				"version (issue #867)",
		},
		{
			name: "a record step that reads the nodes through the externals link",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, "            externals=\"${target}\"\n",
				"            externals=\"${runner}/externals\"\n")),
			want: []string{wants["externals resolved"]},
			what: "the record step that checks the link and then still reads R/externals, so the paths it " +
				"digests and records are not the real paths behind the link (issue #867)",
		},
		{
			name: "a verify step without the requirement that externals be the recorded directory",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelExternalsRecordedBranch)),
			want: []string{wants["externals recorded"]},
			what: "the verify step that accepts a link the session retargeted at another version directory " +
				"between the two steps (issue #867)",
		},
		{
			name: "a record step without the link refusal on a node's path",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelNodeLinkBranch)),
			want: []string{wants["node link refused"]},
			what: "the record step that digests a node under a symlinked externals/, externals/node*/ or bin/, " +
				"where the node and node's third global folder lie outside the path the step read",
		},
		{
			name: "a record step whose link refusal reads the node alone",
			doc:  recordStep(t, mutate(t, auditModelRecordBlock, auditModelNodeLinkBranch, auditModelNodeAloneLinkBranch)),
			want: []string{wants["node link refused"]},
			what: "the record step whose link refusal reads the node and no component above it, so a symlinked " +
				"externals/, externals/node*/ or bin/ still moves the node and its global folders out of the path " +
				"the step read",
		},
		{
			name: "a record step without the link refusal beside a node",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelLibLinkBranch)),
			want: []string{wants["node lib link refused"]},
			what: "the record step that reads no link at a node's own lib or lib/node, where a link moves " +
				"node's third global folder out of the path the step read",
		},
		{
			name: "a record step without the regular-file check on a node",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelNodeRegularBranch)),
			want: []string{wants["node regular"]},
			what: "the record step that hands a node that is no regular file - a FIFO or a directory - to " +
				"sha256sum, which reads the first forever or fails with no line of the step's own",
		},
		{
			name: "a record step without the real-path check on a node",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelNodeRealPathBranch)),
			want: []string{wants["node real path"]},
			what: "the record step that digests a node by a path that is not its own real path, so the digest " +
				"names a file the verify step may read through another link",
		},
		{
			name: "a verify step without the link refusal on a node's path",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelNodeLinkBranch)),
			want: []string{wants["node link refused"]},
			what: "the verify step that reads a node through a link the session put in place between the record " +
				"step and this one, and so compares the digests of a node the session chose",
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.what)
		})
	}

	// The runner root and the node set the record step found go into /srv/audit/node.paths, root-owned with
	// mode 0444, and the verify step re-locates the root and recomputes the node set, and compares both with
	// what was recorded (issue #847): a missing install, an install the session could rewrite, or a verify
	// step that compares neither is the check that covers less than it says.
	for _, tc := range []struct {
		name string
		doc  string
		want []string
		what string
	}{
		{
			name: "a record step without the node.paths install",
			doc:  recordStep(t, auditRemoving(t, auditModelRecordBlock, auditModelNodePathsInstall)),
			want: []string{wants["node paths"]},
			what: "the record step that writes the runner root and the node set to $RUNNER_TEMP and installs " +
				"nothing under /srv/audit, so the verify step has no recorded root and node set to compare with",
		},
		{
			name: "a node.paths install that is not root-owned with mode 0444",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, auditModelNodePathsInstall,
				"          /usr/bin/sudo /usr/bin/install -o \"$(/usr/bin/id -u)\" -g \"$(/usr/bin/id -g)\" -m 0644 \"${RUNNER_TEMP}/node.paths\" /srv/audit/node.paths\n")),
			want: []string{wants["node paths"]},
			what: "the record step that installs the runner root and the node set writable by the runner's " +
				"user, whom the model session runs as, so the session can record a root and node set of its own",
		},
		{
			name: "a verify step without the runner root comparison",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelRootRecordedBranch)),
			want: []string{wants["root recorded"]},
			what: "the verify step that re-locates a root of its own and never compares it with the root the " +
				"record step recorded",
		},
		{
			name: "a verify step without the node set comparison",
			doc:  verifyStep(t, auditRemoving(t, auditModelVerifyBlock, auditModelNodeSetBranch)),
			want: []string{wants["node set"]},
			what: "the verify step that recomputes a node set of its own and never compares it with the list " +
				"the record step recorded, so a node the session added or removed passes",
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.what)
		})
	}

	// The verify step's comparison: the tree listed straight into the root-only PATH's cmp -s, in one pipe,
	// so the step writes no file under $RUNNER_TEMP, which the session could have written (issue #836). Each
	// case wants the rule's whole want text rather than a word of the line, which the pin's quote of the line
	// holds too (issue #847's review findings, N3).
	t.Run("a verify step that writes its tree's list under $RUNNER_TEMP is refused", func(t *testing.T) {
		t.Parallel()

		doc := verifyStep(t, mutate(t, auditModelVerifyBlock, auditModelListCompareBranch,
			auditModelVerifyListFile+auditModelListCompareBranch))

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
			[]string{wants["no temp file"]},
			"the verify step that writes the tree's list to a file of its own under $RUNNER_TEMP and compares "+
				"that file, where the model session could have written the file the step then trusts")
	})

	t.Run("a verify step without the piped cmp -s is refused", func(t *testing.T) {
		t.Parallel()

		doc := verifyStep(t, mutate(t, auditModelVerifyBlock, auditModelListCompareBranch, ""))

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{wants["tree compared"]},
			"the verify step whose tree is not listed straight into the root-only PATH's "+
				"/usr/bin/cmp -s - /srv/audit/actions.list, so nothing compares the tree the session left with the "+
				"one the record step installed")
	})

	// The refusal of a file of the step's own covers the literal path too: on GitHub-hosted runners
	// $RUNNER_TEMP is /home/runner/work/_temp, and a step that writes the list there writes a file the
	// session could have written just the same, so a refusal that reads the variable's spelling alone is
	// one a step escapes by spelling the path out (issue #836).
	t.Run("a verify step that writes its tree's list to the literal $RUNNER_TEMP path is refused", func(t *testing.T) {
		t.Parallel()

		doc := verifyStep(t, mutate(t, auditModelVerifyBlock, auditModelListCompareBranch,
			auditModelVerifyListFileLiteral+auditModelListCompareBranch))

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
			[]string{wants["no temp file"]},
			"the verify step that writes the tree's list to /home/runner/work/_temp/actions.list.verify, the "+
				"literal path $RUNNER_TEMP holds on GitHub-hosted runners, and compares that file, where the model "+
				"session could have written it")
	})

	// Neither step turns a shell option off: the verify step's tree listed through one pipe fails a tree it
	// cannot read under pipefail alone, and the record step's ERR trap runs under set -e alone, so a set +
	// line restores exactly the silent pass each step's shape was pinned to close (issue #836).
	for _, tc := range []struct {
		name string
		doc  string
	}{
		{
			name: "a verify step that turns pipefail off with set +o pipefail",
			doc: verifyStep(t, mutate(t, auditModelVerifyBlock, "          set -euo pipefail\n",
				"          set -euo pipefail\n          set +o pipefail\n")),
		},
		{
			name: "a record step that turns set -e off with set +e",
			doc: recordStep(t, mutate(t, auditModelRecordBlock, "          set -euo pipefail\n",
				"          set -euo pipefail\n          set +e\n")),
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			// The rule's own words, not the pin's quote of the line: the pin refuses the added line too, so a
			// case that asked for the line alone would pass on the pin's message and say nothing about the
			// deny list the rule is (issue #847's review findings).
			auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(tc.doc)),
				[]string{"a shell option turned off after set -euo pipefail"},
				"the step whose script turns a shell option off after set -euo pipefail, so that a search it "+
					"cannot read passes as no change at all")
		})
	}

	// The model job's timeouts, the checks job's rule: the steps' own timeout-minutes, and the 5 minutes of
	// set-up and post steps, stay within the job's (issue #836, ADR 0040).
	t.Run("a model job whose steps are past its own timeout is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow, auditModelIf,
			"    timeout-minutes: 197\n    if: ${{ "+auditGuard+" }}\n")

		auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{"timeout-minutes"},
			"the model job whose steps' own timeout-minutes, with the job's 5 minutes of set-up and post steps, "+
				"are past the job's: the steps stay within the job's timeout, so that a step's own timeout fires "+
				"before the job's and no later step is skipped")
	})

	// The publish job is held to the same rule as the checks and model jobs (issue #847, item 6): its steps'
	// own timeout-minutes, with the 5 minutes of set-up and post steps, stay within the job's, so that a
	// step's own timeout fires before the job's and no later step is skipped. The case raises one of the
	// job's steps to 359 minutes, the longest timeout a step may carry, so that its steps are past the job's
	// own whatever the accepted shape's publish job declares: the shape itself declares 90 minutes for steps
	// that add up to 80, which the pin of the job's own timeout-minutes raises with the rule.
	t.Run("a publish job whose steps are past its own timeout is refused", func(t *testing.T) {
		t.Parallel()

		doc := mutate(t, acceptedWorkflow,
			"      - name: Publish the report\n        timeout-minutes: 20\n",
			"      - name: Publish the report\n        timeout-minutes: 359\n")

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
			[]string{"jobs: publish: its steps' timeout-minutes add up to"},
			"the publish job whose steps' own timeout-minutes, with the job's 5 minutes of set-up and post steps, "+
				"are past the job's: the steps stay within the job's timeout, as the checks and model jobs' do "+
				"(issue #847, item 6, ADR 0040)")
	})

	// Both steps' scripts are pinned line by line, as the fetch step's is (issue #847, item 2): a line no rule
	// of the check reads is refused all the same, so the next escape of a deny list is no escape at all. Each
	// case is one line added to the step right after set -euo pipefail: the seven escapes the deny lists read
	// past in issue #836's shape, and a harmless echo, a line no rule has any reason to read. The refusal must
	// name the step and the line, not a deny list's own words, since the pin, not a list, is what closes an
	// escape no list names yet.
	for _, tc := range []struct {
		name string
		line string
		what string
	}{
		{
			name: "an escaped set +e",
			line: `\set +e`,
			what: "the step that turns set -e off with a backslash-escaped set, which a deny list reading for the " +
				"command alone reads as no set at all",
		},
		{
			name: "an evaluated set +e",
			line: `eval "set +e"`,
			what: "the step that turns set -e off through eval, which a list of spacing and separators reads as an " +
				"eval of words it does not follow",
		},
		{
			name: "shopt -o -u pipefail",
			line: `shopt -o -u pipefail`,
			what: "the step that turns pipefail off with shopt's -o and -u apart, which a list reading the flags as " +
				"one word reads as neither",
		},
		{
			name: "an indexed assignment of libnode",
			line: `libnode[0]=""`,
			what: "the step that adds an indexed assignment of a variable no rule reads, which the pin refuses " +
				"all the same because the step's script is the shipped one exactly",
		},
		{
			name: "a quoted printf -v of libnode",
			line: `printf -v "libnode" '%s' x`,
			what: "the step that adds a quoted printf -v of a variable no rule reads, which the pin refuses all " +
				"the same because the step's script is the shipped one exactly",
		},
		{
			name: "a getopts that binds libnode",
			line: `getopts a libnode`,
			what: "the step that adds a getopts of a variable no rule reads, which the pin refuses all the same " +
				"because the step's script is the shipped one exactly",
		},
		{
			name: "a wait -p that binds libnode",
			line: `wait -p libnode`,
			what: "the step that adds a wait -p of a variable no rule reads, which the pin refuses all the same " +
				"because the step's script is the shipped one exactly",
		},
		{
			name: "an unlisted echo",
			line: `echo hi`,
			what: "the step that adds a line no rule of the check reads and no escape needs, which the pin refuses " +
				"because the step's script is the shipped one exactly",
		},
	} {
		for _, step := range []struct {
			name     string
			block    string
			stepName string
		}{
			{name: "record", block: auditModelRecordBlock, stepName: auditModelRecordStep},
			{name: "verify", block: auditModelVerifyBlock, stepName: auditModelVerifyStep},
		} {
			t.Run("a "+step.name+" step with "+tc.name+" is refused", func(t *testing.T) {
				t.Parallel()

				block := mutate(t, step.block, "          set -euo pipefail\n",
					"          set -euo pipefail\n          "+tc.line+"\n")
				doc := mutate(t, acceptedWorkflow, step.block, block)

				auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{
					"holds a line its pinned script does not",
					`step "` + step.stepName + `"`,
					strconv.Quote(tc.line),
				}, tc.what)
			})
		}
	}

	// The pin's two other refusals of a step's script (issue #847's review findings): a step that is a strict
	// prefix of its pinned script, its last fi dropped, which the pin used to read as no line of its own to
	// refuse, and a line past the pin's end, which is no line the pinned script holds at any position.
	for _, tc := range []struct {
		name string
		ref  string
		step string
		// block is the step's block, derived from the shipped one, ref.
		block string
		want  []string
		what  string
	}{
		{
			name:  "a record step that stops before its pinned script ends",
			ref:   auditModelRecordBlock,
			step:  auditModelRecordStep,
			block: auditWithoutLastLine(t, auditModelRecordBlock),
			want:  []string{"drops its pinned script's line", "`done`"},
			what: "the record step whose script stops one line short of the shipped one, its last fi dropped, so " +
				"its last refusal closes nowhere and a branch it was pinned to hold is gone: no line of the step " +
				"differs from its pin, so only the pin's own end can refuse it, and the line it names is the done " +
				"the pin ends with, the line after the step's last (issue #901's review round 2)",
		},
		{
			name:  "a verify step that stops before its pinned script ends",
			ref:   auditModelVerifyBlock,
			step:  auditModelVerifyStep,
			block: auditWithoutLastLine(t, auditModelVerifyBlock),
			want:  []string{"drops its pinned script's line", "`fi`"},
			what: "the verify step whose script stops one line short of the shipped one, its last fi dropped, so " +
				"the node_modules refusal it ends with closes nowhere: the step is a strict prefix of its pin, and " +
				"the line it names is the fi the pin ends with, the line after the step's last (issue #901's " +
				"review round 2)",
		},
		{
			name:  "a record step with a line past the end of its pinned script",
			ref:   auditModelRecordBlock,
			step:  auditModelRecordStep,
			block: auditModelRecordBlock + "          echo hi\n",
			want:  []string{"the pinned script ends before it", "holds a line its pinned script does not"},
			what: "the record step with one line more than the shipped script, past its last: the pinned script " +
				"holds no line at that position, so the extra line is no line the step's pin accepts",
		},
		{
			name:  "a verify step with a line past the end of its pinned script",
			ref:   auditModelVerifyBlock,
			step:  auditModelVerifyStep,
			block: auditModelVerifyBlock + "          echo hi\n",
			want:  []string{"the pinned script ends before it", "holds a line its pinned script does not"},
			what: "the verify step with one line more than the shipped script, past its last: the pinned script " +
				"holds no line at that position, so the extra line is no line the step's pin accepts",
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, tc.ref, tc.block)
			want := append(slices.Clone(tc.want), `step "`+tc.step+`"`)

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), want, tc.what)
		})
	}

	// A differing line's refusal names the pinned line it wanted, never the whole pinned script (issue #847's
	// review findings): a step that comments out set -euo pipefail is told the line the pin holds there, which
	// is what the maintainer puts back, where the whole script's dump named nothing to change.
	for _, tc := range []struct {
		name string
		ref  string
		step string
		what string
	}{
		{
			name: "a record step whose set -euo pipefail line differs",
			ref:  auditModelRecordBlock,
			step: auditModelRecordStep,
			what: "the record step that turns the shell's options on with a line of its own, in place of set -euo " +
				"pipefail: the refusal names the pinned line at that position, set -euo pipefail, which is the line " +
				"the maintainer puts back",
		},
		{
			name: "a verify step whose set -euo pipefail line differs",
			ref:  auditModelVerifyBlock,
			step: auditModelVerifyStep,
			what: "the verify step that turns the shell's options on with a line of its own, in place of set -euo " +
				"pipefail: the refusal names the pinned line at that position, set -euo pipefail",
		},
	} {
		t.Run(tc.name+" is refused by the line's own name", func(t *testing.T) {
			t.Parallel()

			doc := mutate(t, acceptedWorkflow, tc.ref,
				mutate(t, tc.ref, "          set -euo pipefail\n", "          set -euxo pipefail\n"))
			got := check.AuditWorkflow([]byte(doc))
			want := []string{"holds a line its pinned script does not", `want "set -euo pipefail"`, `step "` + tc.step + `"`}

			auditRequireNewRefusalOf(t, accepted, got, want, tc.what)

			for _, m := range auditFreshNewMessages(t, accepted, got, want, tc.what) {
				if strings.Contains(m, "want exactly") {
					t.Errorf("AuditWorkflow() = %q, a message naming the whole pinned script (\"want exactly\") rather than the line it wanted: a differing line's refusal names the pinned line at that position, which is what the maintainer puts back (issue #847's review findings)", m)
				}
			}
		})
	}

	// The pin refuses these three lines of a step's script too, each of them a line the shipped script does
	// not hold: a blank line, a comment line that spells a set +e out, and set -euo pipefail with a trailing
	// space. No deny list reads any of them - a comment is no command, and the trailing space leaves the same
	// command - so the pin is what refuses them, as it refuses any line the shipped script does not hold.
	for _, tc := range []struct {
		name string
		// line replaces set -euo pipefail in the step's script.
		line string
		what string
	}{
		{
			name: "a blank line",
			line: "          set -euo pipefail\n\n",
			what: "the step with a blank line of its own in its script, which no rule reads at all and the pin " +
				"refuses because the step's script is the shipped one exactly",
		},
		{
			name: "a comment line that spells set +e out",
			line: "          set -euo pipefail\n          # set +e\n",
			what: "the step with a comment line that spells set +e out, which the deny list must not read - a " +
				"comment is no command - and the pin refuses all the same, so a commented-out line is no line that " +
				"settles anything",
		},
		{
			name: "set -euo pipefail with a trailing space",
			line: "          set -euo pipefail \n",
			what: "the step whose set -euo pipefail line holds a trailing space, which the shell reads as the same " +
				"command and the pin refuses because the step's script is the shipped one exactly",
		},
	} {
		for _, step := range []struct {
			name string
			ref  string
			step string
		}{
			{name: "record", ref: auditModelRecordBlock, step: auditModelRecordStep},
			{name: "verify", ref: auditModelVerifyBlock, step: auditModelVerifyStep},
		} {
			t.Run("a "+step.name+" step with "+tc.name+" is refused", func(t *testing.T) {
				t.Parallel()

				doc := mutate(t, acceptedWorkflow, step.ref,
					mutate(t, step.ref, "          set -euo pipefail\n", tc.line))

				auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{
					"holds a line its pinned script does not",
					`step "` + step.step + `"`,
				}, tc.what)
			})
		}
	}

	// The one branch of the steps' deny list no case named (issue #847, item 3): a shell option turned off by
	// shopt's -u with another flag, which is shellOptionOff's second alternative. These rows are the
	// coverage the item asks for rather than a change of behaviour: the rule reads its lines already, so
	// each step is refused with the rule's own words before the pins land and after. The libnode-bindings
	// rows the same item's table held are gone: no step reads a libnode variable since issue #847 moved
	// node's third global folder into each node's own check, so no binding of it is a rule's subject.
	for _, tc := range []struct {
		name string
		line string
		want string
		what string
	}{
		{
			name: "shopt -u -o pipefail",
			line: `shopt -u -o pipefail`,
			want: "a shell option turned off after set -euo pipefail",
			what: "the step that turns pipefail off with shopt -u and -o, which the verify step's one pipe and " +
				"the record step's ERR trap depend on",
		},
		{
			name: "shopt -qu",
			line: `shopt -qu pipefail`,
			want: "a shell option turned off after set -euo pipefail",
			what: "the step that turns pipefail off with shopt's -q and -u together, which the verify step's one " +
				"pipe and the record step's ERR trap depend on",
		},
	} {
		for _, step := range []struct {
			name  string
			block string
		}{
			{name: "record", block: auditModelRecordBlock},
			{name: "verify", block: auditModelVerifyBlock},
		} {
			t.Run("a "+step.name+" step with "+tc.name+" is refused", func(t *testing.T) {
				t.Parallel()

				block := mutate(t, step.block, "          set -euo pipefail\n",
					"          set -euo pipefail\n          "+tc.line+"\n")
				doc := mutate(t, acceptedWorkflow, step.block, block)

				auditRequireNewRefusal(t, accepted, check.AuditWorkflow([]byte(doc)), []string{tc.want}, tc.what)
			})
		}
	}

	// Issue #847's last review and audit findings (rounds 3 and 4). The verify step runs after the model session,
	// so both of its finds send their own stderr to /dev/null: find's own "Permission denied" line names a path
	// the session chose, which no verify refusal may print. The digest check runs under the root-only PATH's
	// /usr/bin/timeout, so no PATH entry the session can write decides what runs, and under --kill-after=5, so a
	// check whose read stalls is killed rather than left to its parent's timeout alone, with a 60 second bound,
	// so a manifest whose read stalls ends the step on the check's own line. And both steps list the action's
	// tree in NUL-terminated entries, so a path or a link target that holds a newline cannot print two lines
	// that are two entries' lines of the recorded list. Each case turns the accepted shape's own line into the
	// shape it refuses, and a line the accepted shape still writes the refused way comes back unchanged: the
	// case then holds the accepted shape itself as a shape the check must refuse (issue #847's audit finding N2
	// and its review findings 6, S2 and S3). Each case wants the whole want text of the rule it removes, never a
	// token the pin's quote of the step's line already holds (issue #847's review finding S2).
	for _, tc := range []struct {
		name string
		doc  string
		want string
		what string
	}{
		{
			name: "a verify step whose tree compare lets find's own stderr into the log",
			doc:  auditLineRewritten(t, acceptedWorkflow, "/usr/bin/cmp -s - /srv/audit/actions.list", auditWithoutStderrRedirect),
			want: wants["tree compared"],
			what: "the verify step whose tree compare runs its find without 2>/dev/null, so find's own \"Permission " +
				"denied\" line, which names a directory the model session left in the action's tree, reaches the step's " +
				"output",
		},
		{
			name: "a verify step whose digest check runs unbounded",
			doc:  auditLineRewritten(t, acceptedWorkflow, "--strict /srv/audit/actions.sha256", auditWithoutTimeout60),
			want: wants["digests"],
			what: "the verify step whose /usr/bin/sha256sum --check --strict runs without the 60 second bound, so a " +
				"manifest whose read stalls spends the step's whole timeout-minutes rather than the check's own 60 " +
				"seconds",
		},
		{
			name: "a verify step whose digest check's timeout is resolved through PATH",
			doc:  auditLineRewritten(t, acceptedWorkflow, "--strict /srv/audit/actions.sha256", auditTimeoutThroughPath),
			want: wants["digests"],
			what: "the verify step whose digest check runs the bare word timeout, which the shell resolves through a " +
				"PATH the model session could have written, in place of the root-only PATH's /usr/bin/timeout",
		},
		{
			name: "a verify step whose digest check runs without --kill-after",
			doc:  auditLineRewritten(t, acceptedWorkflow, "--strict /srv/audit/actions.sha256", auditWithoutKillAfter),
			want: wants["digests"],
			what: "the verify step whose timeout runs without --kill-after=5, so a check that keeps running after " +
				"timeout's signal waits on its parent's kill alone instead of the 5 seconds the step allows it",
		},
		{
			name: "a record step whose tree list is newline-terminated",
			doc:  auditLineRewritten(t, acceptedWorkflow, `> "${RUNNER_TEMP}/actions.list"`, auditNewlineTerminatedList),
			want: wants["record tree"],
			what: "the record step that lists the action's tree in newline-terminated entries, where a path or a " +
				"link target holding a newline prints two lines that stand in for two entries' lines of the list",
		},
		{
			name: "a verify step whose tree list is newline-terminated",
			doc:  auditLineRewritten(t, acceptedWorkflow, "/usr/bin/cmp -s - /srv/audit/actions.list", auditNewlineTerminatedList),
			want: wants["tree compared"],
			what: "the verify step that lists the action's tree in newline-terminated entries, where a path or a " +
				"link target holding a newline prints two lines that stand in for two recorded entries' lines",
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), []string{tc.want}, tc.what)
		})
	}

	// The record step's tree check refuses a link anywhere in the upload action's tree (issue #847, round 4): a
	// recorded link and another link whose fields move along the blanks print the same entry, so the record's
	// list cannot tell them apart, and the pinned action ships no symlink at all. The case takes the refusal out
	// of the accepted shape, so the step searches for links and refuses none, and wants the tree rule's whole
	// want text, which the pin's quote of one line never holds.
	t.Run("a record step whose tree check accepts a link is refused", func(t *testing.T) {
		t.Parallel()

		doc := auditRemoving(t, acceptedWorkflow, auditModelTreeLinkBranch)

		auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
			[]string{wants["record tree"]},
			"the record step that searches the upload action's tree for links and refuses none, where a link's "+
				"target is the session's to choose and an entry list of blank-separated fields prints two links whose "+
				"names and targets hold blanks as the same entry")
	})
}

// TestNotPrefixTakesRunes pins issue #847's item 1: notPrefix builds its pattern from the text's runes, so a
// text that holds a non-ASCII rune compiles - the byte-wise form cut such a rune in half, leaving an invalid
// UTF-8 byte in the pattern, which regexp refuses - and the pattern, put after an anchor, matches every
// string that does not start with the text and none that does.
func TestNotPrefixTakesRunes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		text string
		// notStarting are the strings the anchored pattern must match, none of them starting with the text.
		notStarting []string
	}{
		{
			name:        "an ASCII text",
			text:        "libnode=",
			notStarting: []string{"", "x", "libnode", "libnod=", "prefix libnode=", "Libnode="},
		},
		{
			name:        "a text with a non-ASCII rune in it",
			text:        `libnode="é"`,
			notStarting: []string{"", "x", `libnode="`, `libnode="è"`, `libnode="e"`, "libnode="},
		},
		{
			name:        "a text whose last rune is non-ASCII",
			text:        "stacké",
			notStarting: []string{"", "stacke", "stacK", "é", "stackè", "stack"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pattern := "^" + check.NotPrefix(tc.text)

			re, err := regexp.Compile(pattern)
			if err != nil {
				t.Fatalf("regexp.Compile(%q) = %v, want a pattern: notPrefix(%q) builds its pattern rune by rune, so a text with a non-ASCII rune compiles, where the byte-wise pattern held half a rune, an invalid UTF-8 byte regexp refuses (issue #847, item 1)", pattern, err, tc.text)
			}

			for _, s := range tc.notStarting {
				if !re.MatchString(s) {
					t.Errorf("the pattern after ^ for %q does not match %q, want a match: the pattern matches every string that does not start with the text (issue #847, item 1)", tc.text, s)
				}
			}

			for _, s := range []string{tc.text, tc.text + "x", tc.text + " more"} {
				if re.MatchString(s) {
					t.Errorf("the pattern after ^ for %q matches %q, want no match: the pattern matches no string that starts with the text, the text itself and the text followed by anything included (issue #847, item 1)", tc.text, s)
				}
			}
		})
	}
}

// TestShellOptionOffNamesTheCommands pins issue #847's item 5: the refusal of a turned-off shell option
// matches the command a step runs, never the words of a message it echoes, so a line that says what the
// step must not do is no line that turns set -e or pipefail off. The command it matches sits after any of
// the words a shell reads a command after - if, elif, while, until, time and its -p flag, command and its
// -p flag, builtin, eval, exec and env, and the -- a time or a trap passes on - after a case arm's ), after a
// backslash that escapes nothing, after a variable assignment that precedes it, inside a trap's quoted
// string, inside the string eval runs and inside a backtick substitution - even inside double quotes, where
// the shell still runs the backticked command - which are commands the shell runs (issue #847's review
// findings, its audit finding L1 and its review finding N4).
//
// Two kinds of line stay out of the table on purpose. An escaped or quoted spelling that never reaches the
// shell as the words set +e, such as s\et +e or $'set' +e, is refused by the record and verify steps' own
// pinned scripts, the first layer, and not by this rule, the second. And a message a step echoes that holds
// a separator, a parenthesis or the word trap followed by a quote is matched although it names no command:
// those rows want a match, documenting an over-match that fails closed rather than open (issue #847's audit
// finding L2).
func TestShellOptionOffNamesTheCommands(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		line string
		want bool
	}{
		{name: "set +e", line: `set +e`, want: true},
		{name: "set +e after another command", line: `x; set +e`, want: true},
		{name: "set +e inside a then branch", line: `if true; then set +e; fi`, want: true},
		{name: "set +e after if", line: `if set +e`, want: true},
		{name: "set +e after elif", line: `elif set +e`, want: true},
		{name: "set +e after while", line: `while set +e`, want: true},
		{name: "set +e after until", line: `until set +e`, want: true},
		{name: "set +e after time", line: `time set +e`, want: true},
		{name: "set +e after time -p", line: `time -p set +e`, want: true},
		{name: "set +e after command", line: `command set +e`, want: true},
		{name: "set +e after builtin", line: `builtin set +e`, want: true},
		{name: "set +e after eval", line: `eval set +e`, want: true},
		{name: "set +e after exec", line: `exec set +e`, want: true},
		{name: "set +e after env", line: `env set +e`, want: true},
		{name: "set +e inside a command substitution", line: `$(set +e)`, want: true},
		{name: "set +e inside backticks", line: "`set +e`", want: true},
		{name: "set +e in a case arm", line: `case x in x) set +e;; esac`, want: true},
		{name: "set +e after a backslash", line: `\set +e`, want: true},
		{name: "set +e in a trap", line: `trap 'set +e' ERR`, want: true},
		{name: "set +e in an eval's double-quoted string", line: `eval "set +e"`, want: true},
		{name: "set +e in an eval's single-quoted string", line: `eval 'set +e'`, want: true},
		{name: "set +e in a trap that takes its --", line: `trap -- 'set +e' ERR`, want: true},
		{name: "set +e after a variable assignment", line: `X=1 set +e`, want: true},
		{name: "set +e after command -p", line: `command -p set +e`, want: true},
		{name: "set +e after time --", line: `time -- set +e`, want: true},
		{name: "shopt -u -o pipefail", line: `shopt -u -o pipefail`, want: true},
		{name: "shopt -o -u pipefail", line: `shopt -o -u pipefail`, want: true},
		{name: "shopt -u pipefail after command", line: `command shopt -u pipefail`, want: true},
		{name: "set +e in an echoed message", line: `echo "do not use set +e here" >&2`, want: false},
		{name: "set +e quoted in an echoed message", line: `echo "set +e"`, want: false},
		{name: "set +o pipefail in an echoed message", line: `echo "never run set +o pipefail" >&2`, want: false},
		{name: "set +e in a printf argument", line: `printf '%s\n' 'set +e'`, want: false},
		{name: "set +e in a printf format", line: `printf 'never run set +e\n'`, want: false},
		{name: "shopt -u pipefail in an echoed message", line: `echo "never run shopt -u pipefail"`, want: false},
		// A backtick inside double quotes is a substitution, which the shell runs before the words around it, so
		// a backtick inside an echoed message is a command the shell runs: a true positive, not an over-match
		// (issue #847's review finding N4).
		{name: "a backtick substitution inside an echoed message", line: "echo \"a backtick `set +e` in a message\"", want: true},
		// The known over-matches: a message that holds a separator, a parenthesis or the word trap followed by a
		// quote draws the refusal although it names no command. Each wants a match, since a rule that fires on a
		// message fails closed and one that misses a command fails open (issue #847's audit finding L2).
		{name: "a known over-match: a ) inside an echoed message", line: `echo "a) set +e"`, want: true},
		{name: "a known over-match: a ( inside an echoed message", line: `echo "(set +e)"`, want: true},
		{name: "a known over-match: a ; inside an echoed message", line: `echo "x; set +e"`, want: true},
		{name: "a known over-match: trap and a quote inside an echoed message", line: `echo "no trap 'set +e' please"`, want: true},
		{name: "a known over-match: trap and a quote inside a printf format", line: `printf 'trap "set +e"'`, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := check.ShellOptionOff(tc.line); got != tc.want {
				t.Errorf("ShellOptionOff(%q) = %t, want %t: the refusal names a shell option a command of the step turns off, never the words of a message the step echoes (issue #847, item 5)", tc.line, got, tc.want)
			}
		})
	}
}

// TestLineAtQuotesTheMatchsLine pins issue #847's review findings: lineAt returns the line the match is about,
// trimmed - the line a refusal quotes - and a match that starts on the newline before its line, as a
// pattern's (?:^|[^A-Za-z0-9_]) can, quotes the line after that newline rather than the blank text between
// the two.
func TestLineAtQuotesTheMatchsLine(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		text string
		at   int
		want string
	}{
		{
			name: "a match at a line's start",
			text: "first\nsecond\nthird",
			at:   len("first\n"),
			want: "second",
		},
		{
			name: "a match on the newline before a line",
			text: "first\nsecond\nthird",
			at:   len("first"),
			want: "second",
		},
		{
			name: "a match in the middle of a line",
			text: "first\nsecond\nthird",
			at:   len("first\nsec"),
			want: "second",
		},
		{
			name: "a match after the last newline",
			text: "first\nsecond\nthird",
			at:   len("first\nsecond\nthi"),
			want: "third",
		},
		{
			name: "a match at the end of the text",
			text: "first\nsecond",
			at:   len("first\nsecond"),
			want: "second",
		},
		{
			name: "a blank line",
			text: "first\n\nthird",
			at:   len("first"),
			want: "",
		},
		{
			name: "a line of spaces only",
			text: "first\n   \nthird",
			at:   len("first\n "),
			want: "",
		},
		{
			name: "a line whose ends are spaces",
			text: "first\n  second  \nthird",
			at:   len("first\n  sec"),
			want: "second",
		},
		{
			name: "a text of one line",
			text: "only",
			at:   0,
			want: "only",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := check.LineAt(tc.text, tc.at); got != tc.want {
				t.Errorf("LineAt(%q, %d) = %q, want %q: the refusal quotes the line the match is about, trimmed, and a match on the newline before a line quotes the line after it (issue #847's review findings)", tc.text, tc.at, got, tc.want)
			}
		})
	}
}

// auditDepthLimitedNodeSearchFixture is the record step's shape before issue #847's fix, frozen: a whole
// workflow document whose search for the runner's node is the -maxdepth 6 search of /home/runner. The
// hosted runner installs the runner root at actions-runner/cached/2.338.2, so its nodes sit seven
// directories below /home/runner and the search reaches none of them; the lib/node and link searches, which
// carry the same -maxdepth 6, are vacuous for the same reason. The fixture keeps that shape after the
// workflow gains the anchored search, which is what makes the case below a case and not a copy of the
// accepted shape.
const auditDepthLimitedNodeSearchFixture = "testdata/auditworkflow/maxdepth-node-search.yml"

// TestAuditWorkflowRefusesTheDepthLimitedRunnerNodeSearch pins issue #847's audit finding H1: a record step
// that searches /home/runner -maxdepth 6 for the runner's node finds no node on the hosted runner image,
// whose nodes are at actions-runner/cached/2.338.2/externals/node*/bin/node - depth 7 - so the manifest it
// installs covers no node the upload action runs, and its guard refuses every scheduled run. The check must
// refuse that shape, which the accepted shape no longer is.
func TestAuditWorkflowRefusesTheDepthLimitedRunnerNodeSearch(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile(filepath.FromSlash(auditDepthLimitedNodeSearchFixture))
	if err != nil {
		t.Fatalf("read %s: %v; the fixture is the record step's -maxdepth 6 search of /home/runner for the runner's node, the shape the hosted runner's versioned directory puts the node out of reach of (issue #847)", auditDepthLimitedNodeSearchFixture, err)
	}

	wants := check.RecordAndVerifyStepWants()

	auditRequireRefusal(t, check.AuditWorkflow(src),
		[]string{wants["record root"]},
		"the record step's depth-limited search of /home/runner for the runner's node: the hosted runner installs node at actions-runner/cached/2.338.2/externals/node24/bin/node, seven directories below /home/runner, so the search finds no node at all (issue #847)")
}

// auditRunnerAncestryStepsFixture holds the record and verify steps with issue #853's item 10 binding, and
// nothing else: the runner root R is the version directory of the Runner.Worker that executes the step,
// bound through the step shell's process ancestry and required to sit at
// /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, instead of being the one
// bin/Runner.Worker a depth-limited search of /home/runner prints. The other cached runner versions the
// hosted image keeps are ignored, so they are no refusal. The fixture is the shape the workflow and
// testdata/auditworkflow/valid.yml take once the binding lands, and the two cases below hold the check to
// accepting it and to refusing the find-based search it replaces.
const auditRunnerAncestryStepsFixture = "testdata/auditworkflow/runner-ancestry-steps.yml"

// auditRunnerAncestryStepsBytes returns the fixture's bytes.
func auditRunnerAncestryStepsBytes(t *testing.T) []byte {
	t.Helper()

	src, err := os.ReadFile(auditRunnerAncestryStepsFixture)
	if err != nil {
		t.Fatalf("read %s: %v; the fixture is the record and verify steps issue #853's binding gives the workflow", auditRunnerAncestryStepsFixture, err)
	}

	return src
}

// auditStepBlock returns the document's step whose head is head, whole: the head line and every line after
// it up to the next step's "      - " line or the comment block that introduces it, with the trailing blank
// lines cut. It reads a step out of a document that holds the steps' blocks alone, as
// testdata/auditworkflow/runner-ancestry-steps.yml does (issue #853).
func auditStepBlock(t *testing.T, document, head string) string {
	t.Helper()

	lines := strings.Split(document, "\n")

	start := slices.Index(lines, head)
	if start < 0 {
		t.Fatalf("the document holds no line %q, want the step the case reads (issue #853)", head)
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "      - ") || strings.HasPrefix(lines[i], "      #") {
			end = i

			break
		}
	}

	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}

	return strings.Join(lines[start:end], "\n") + "\n"
}

// auditAncestryBindingOf returns block's binding of the runner root to the executing Runner.Worker, whole:
// from the walk's worker="" to the line before the node24 requirement the binding makes R the home of, at
// the block's own indentation (issue #853).
func auditAncestryBindingOf(t *testing.T, block string) string {
	t.Helper()

	lines := strings.Split(block, "\n")

	start := slices.IndexFunc(lines, func(line string) bool { return strings.TrimSpace(line) == `worker=""` })
	end := slices.IndexFunc(lines, func(line string) bool {
		// The binding ends where the externals resolution starts, before the node24 requirement (issue #867).
		return strings.TrimSpace(line) == `externals="${runner}/externals"`
	})

	if start < 0 || end <= start {
		t.Fatalf("the step block %q holds no ancestry binding from worker=\"\" to the node24 requirement, want issue #853's binding of the runner root (issue #853)", block)
	}

	return strings.Join(lines[start:end], "\n") + "\n"
}

// auditFindBasedRootSearch is the search issue #853's item 10 replaces: the one bin/Runner.Worker under
// /home/runner at depth 5 or less, work pruned, which the hosted image's several cached runner versions turn
// into a second hit and a refusal of every run (run 47118406605). A step that holds it in place of the
// ancestry binding is the shape the check must refuse.
const auditFindBasedRootSearch = "          workers=\"$(find \"/home/runner\" -maxdepth 5 -path \"/home/runner/work\" -prune -o -path \"/home/runner/*/bin/Runner.Worker\" -type f -print)\"\n" +
	"          runner=\"${workers%/bin/Runner.Worker}\"\n"

// TestAuditWorkflowAcceptsTheRunnerAncestryBinding pins issue #853's item 10 in the check: a workflow whose
// record and verify steps bind the runner root to the Runner.Worker that executes them - through the step
// shell's ancestors' /proc/<pid>/exe, at /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, with
// the other cached versions ignored - is the shape the check accepts, so the workflow can take it.
func TestAuditWorkflowAcceptsTheRunnerAncestryBinding(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	steps := string(auditRunnerAncestryStepsBytes(t))

	record := auditStepBlock(t, steps, "      - name: "+auditModelRecordStep)
	verify := auditStepBlock(t, steps, "      - name: "+auditModelVerifyStep)

	doc := mutate(t, mutate(t, acceptedWorkflow, auditModelRecordBlock, record), auditModelVerifyBlock, verify)

	if got := check.AuditWorkflow([]byte(doc)); len(got) != 0 {
		t.Errorf("AuditWorkflow() over the record and verify steps that bind the runner root to the Runner.Worker that executes them = %q, want no message: the binding is the shape the workflow takes once issue #853's item 10 lands, in place of the find-based search of /home/runner that the hosted image's several cached runner versions turn into a second hit and a refusal of every run", got)
	}
}

// TestAuditWorkflowRefusesTheFindBasedRootSearch pins issue #853's item 10 the other way round: a workflow
// whose record or verify step still finds the runner root with the old find search of /home/runner - a
// search that prints the hosted image's every cached bin/Runner.Worker, so the step's root check refuses the
// run (run 47118406605) - is refused, since the runner root is the version directory of the Runner.Worker
// that executes the step and no search of the tree can tell which one that is.
func TestAuditWorkflowRefusesTheFindBasedRootSearch(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	steps := string(auditRunnerAncestryStepsBytes(t))

	record := auditStepBlock(t, steps, "      - name: "+auditModelRecordStep)
	verify := auditStepBlock(t, steps, "      - name: "+auditModelVerifyStep)

	bound := mutate(t, mutate(t, acceptedWorkflow, auditModelRecordBlock, record), auditModelVerifyBlock, verify)

	if got := check.AuditWorkflow([]byte(bound)); len(got) != 0 {
		t.Fatalf("AuditWorkflow() over the record and verify steps that bind the runner root to the Runner.Worker that executes them = %q, want no message: a check that still refuses the binding cannot hold a case about the find-based search it replaces, so this case waits on the check's own pin of the binding (issue #853)", got)
	}

	accepted := check.AuditWorkflow([]byte(bound))

	for _, tc := range []struct {
		name  string
		block string
	}{
		{name: "record", block: record},
		{name: "verify", block: verify},
	} {
		t.Run("the "+tc.name+" step's find-based root search is refused", func(t *testing.T) {
			t.Parallel()

			searching := strings.Replace(tc.block, auditAncestryBindingOf(t, tc.block), auditFindBasedRootSearch, 1)

			doc := mutate(t, bound, tc.block, searching)

			fresh := auditFreshNewMessages(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{`-path "/home/runner/*/bin/Runner.Worker"`},
				"the "+tc.name+" step that finds the runner root with the old find search of /home/runner in place of "+
					"the Runner.Worker that executes it")

			if !auditHoldsOneOf(strings.Join(fresh, "\n"), []string{`-path "/home/runner/*/bin/Runner.Worker"`, "bin/Runner.Worker"}) {
				t.Errorf("AuditWorkflow() = %q, want a refusal naming the find search of /home/runner for bin/Runner.Worker that the step still holds: the runner root is the version directory of the Runner.Worker that executes the step, and a search of the tree prints the hosted image's every cached copy (issue #853)", fresh)
			}
		})
	}
}

// TestAuditWorkflowRefusesAVersionCheckWithoutTheDotAndControlCharacterRefusals pins issue #853's review
// findings B and C on the static check: a <version> directory's own name may hold a newline, which the case
// pattern's * matches as readily as any other character, and /proc never reports a version of "." or "..",
// so no behaviour case can run a step there. The version check is what refuses them, and both steps' scripts
// are pinned line by line, so a step that still writes the condition without those refusals - or without the
// requirement that the worker be a regular file (reviewer nit 3) - is refused, with the pinned line named.
func TestAuditWorkflowRefusesAVersionCheckWithoutTheDotAndControlCharacterRefusals(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	steps := string(auditRunnerAncestryStepsBytes(t))

	record := auditStepBlock(t, steps, "      - name: "+auditModelRecordStep)
	verify := auditStepBlock(t, steps, "      - name: "+auditModelVerifyStep)

	bound := mutate(t, mutate(t, acceptedWorkflow, auditModelRecordBlock, record), auditModelVerifyBlock, verify)

	if got := check.AuditWorkflow([]byte(bound)); len(got) != 0 {
		t.Fatalf("AuditWorkflow() over the record and verify steps that bind the runner root to the Runner.Worker that executes them = %q, want no message: a check that still refuses the binding holds no case about the version check the step makes, so this case waits on the check's own pin of %q (issue #853's review findings B and C)", got, strings.TrimSpace(auditVersionCheckCond))
	}

	accepted := check.AuditWorkflow([]byte(bound))

	for _, tc := range []struct {
		name  string
		block string
	}{
		{name: "record", block: record},
		{name: "verify", block: verify},
	} {
		t.Run("the "+tc.name+" step's version check without the dot and control character refusals is refused", func(t *testing.T) {
			t.Parallel()

			old := strings.Replace(tc.block, auditVersionCheckCond, auditVersionCheckOldCond, 1)
			if old == tc.block {
				t.Fatalf("the %s step's block %q holds no %q, want the version check issue #853's review findings B and C ask for, with the worker a regular file (reviewer nit 3)", tc.name, tc.block, strings.TrimSpace(auditVersionCheckCond))
			}

			fresh := auditFreshNewMessages(t, accepted, check.AuditWorkflow([]byte(mutate(t, bound, tc.block, old))),
				[]string{"[[:cntrl:]]"},
				"the "+tc.name+" step's version check that refuses neither a version directory holding a control character nor \".\" and \"..\", where the case pattern's * matches a newline as any other character and /proc never reports either dot entry (issue #853's review findings B and C)")

			joined := strings.Join(fresh, "\n")

			// The pin's message quotes the line it wants, so the wanted condition's own words - its quotes
			// escaped by %q - are what a refusal about it holds.
			for _, want := range []string{"[[:cntrl:]]", "[ ! -f "} {
				if !strings.Contains(joined, want) {
					t.Errorf("AuditWorkflow() = %q, want a message naming the version check's own %q: the step's script is pinned line by line, so the refusal names the line that refuses a version directory holding a control character, \".\" and \"..\", and a worker that is no regular file (issue #853's review findings B and C, reviewer nit 3)", fresh, want)
				}
			}
		})
	}
}

// TestAuditWorkflowPinsTheExtractedRunnerLayout pins issue #1097 in the check and in both documents: the
// runner's second layout has its worker at the literal /home/runner/actions-runner/extracted/bin/Runner.Worker,
// so the record, verify and immutable steps accept exactly that arm beside cached/<version>, and every refusal
// names both accepted places. The accepted shape and the shipped workflow must both carry them, and a wildcard
// extracted arm, a missing arm or a one-place refusal message draws the check's refusal.
func TestAuditWorkflowPinsTheExtractedRunnerLayout(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	src, err := os.ReadFile(filepath.FromSlash("../../../../.github/workflows/scheduled-security-audit.yml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v, want the document the check pins (issue #1097)", err)
	}

	const (
		extractedArm = `/home/runner/actions-runner/extracted/bin/Runner.Worker) version="extracted" ;;`
		twoPlaces    = `/home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker`
	)

	steps := []string{auditModelRecordStep, auditModelVerifyStep, auditModelImmutableStep}

	for _, document := range []struct {
		name     string
		contents string
	}{
		{name: "the accepted shape", contents: acceptedWorkflow},
		{name: "the shipped workflow", contents: string(src)},
	} {
		for _, step := range steps {
			t.Run(document.name+": "+step+" carries the extracted arm and the two-place message", func(t *testing.T) {
				t.Parallel()

				joined := strings.Join(auditWorkflowStepCode(t, document.contents, step), "\n")

				if !strings.Contains(joined, extractedArm) {
					t.Errorf("%s: the step %q holds no line with %q, want the literal extracted worker arm beside the cached arm (issue #1097)", document.name, step, extractedArm)
				}

				if strings.Contains(joined, "actions-runner/extracted/*/bin/Runner.Worker") {
					t.Errorf("%s: the step %q holds a wildcard extracted arm, want the literal /home/runner/actions-runner/extracted/bin/Runner.Worker alone (issue #1097)", document.name, step)
				}

				if !strings.Contains(joined, twoPlaces) {
					t.Errorf("%s: the step %q holds no refusal naming both accepted worker places (%q), want the cached place and the extracted place together (issue #1097)", document.name, step, twoPlaces)
				}
			})
		}
	}

	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))
	if len(accepted) != 0 {
		t.Fatalf("AuditWorkflow(%s) = %q, want no message: the accepted shape carries the extracted arm and the two-place refusal in all three steps (issue #1097)", auditWorkflowFixture, accepted)
	}

	for _, step := range steps {
		for _, mutation := range []struct {
			name     string
			old, new string
		}{
			{
				name: "a wildcard extracted arm",
				old:  "            /home/runner/actions-runner/extracted/bin/Runner.Worker) version=\"extracted\" ;;\n",
				new:  "            /home/runner/actions-runner/extracted/*/bin/Runner.Worker) version=\"extracted\" ;;\n",
			},
			{
				name: "a missing extracted arm",
				old:  "            /home/runner/actions-runner/extracted/bin/Runner.Worker) version=\"extracted\" ;;\n",
				new:  "",
			},
			{
				name: "a one-place refusal message",
				old:  ", or /home/runner/actions-runner/extracted/bin/Runner.Worker",
				new:  "",
			},
		} {
			t.Run(step+": "+mutation.name+" is refused", func(t *testing.T) {
				t.Parallel()

				block := auditStepBlock(t, acceptedWorkflow, "      - name: "+step)
				if got := strings.Count(block, mutation.old); got != 1 {
					t.Fatalf("the step %q holds %q %d times, want exactly once: the case mutates the extracted layout's line (issue #1097)", step, mutation.old, got)
				}

				mutated := strings.Replace(block, mutation.old, mutation.new, 1)
				doc := mutate(t, acceptedWorkflow, block, mutated)
				fresh := auditFreshNewMessages(t, accepted, check.AuditWorkflow([]byte(doc)), []string{step},
					"the "+step+" step with "+mutation.name)

				joined := strings.Join(fresh, "\n")
				if !strings.Contains(joined, step) {
					t.Errorf("AuditWorkflow() = %q, want a message naming the step %q: the pinned script refuses a changed line and names the step it holds (issue #1097)", fresh, step)
				}

				if !strings.Contains(joined, "extracted") {
					t.Errorf("AuditWorkflow() = %q, want a message naming the extracted layout's pinned line: the refusal quotes the line the step must hold (issue #1097)", fresh)
				}
			})
		}
	}
}

// auditVersionCheckCond is the version check issue #853's review findings B and C ask of both steps, at the
// steps' own indentation: <version> is one directory below cached, no "." or "..", holds no control
// character, and the worker is a regular file (reviewer nit 3). /proc reports no version of "." or "..", and a
// step cannot be run with one, so the check's pin of this line is where that refusal is held. It is the
// record step's own place branch's first line, so this pin adds no copy of the condition of its own
// (issue #853's review round 2).
var auditVersionCheckCond = strings.SplitAfter(auditModelRootPlaceBranch, "\n")[0]

// auditVersionCheckOldCond is the condition both steps write before issue #853's review findings: it refuses a
// version that is none, or that holds a "/", and nothing else, so a version directory holding a newline passes
// for one directory below cached (finding B), and a worker that is no regular file is no departure from the
// path its name spells (reviewer nit 3).
const auditVersionCheckOldCond = `          if [ -z "${version}" ] || [ "${version}" != "${version%%/*}" ]; then` + "\n"

// TestAuditWorkflowRefusesTheDigestsBeforeTheTreeCompare pins issue #847's audit finding L1 on the static
// check: the verify step compares the tree's entry list, which reads no file's bytes, before it reads the
// manifest's digests. A step whose sha256sum --check comes first opens every file the manifest names, so a
// FIFO in the action's tree stops it at the open and the tree compare's own refusal never runs.
func TestAuditWorkflowRefusesTheDigestsBeforeTheTreeCompare(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	wants := check.RecordAndVerifyStepWants()

	doc := auditDigestsBeforeTree(t, acceptedWorkflow)

	auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{wants["tree compared"]},
		"the verify step that reads the manifest's digests before it compares the tree's list: /usr/bin/sha256sum --check opens every file the manifest names, so a FIFO in the action's tree stops the step at the open and the tree compare, which reads no file's bytes, never runs (issue #847's audit finding L1)")
}

// auditDigestsBeforeTree returns the accepted workflow with the verify step's digests branch moved before
// its tree compare branch, for the case that holds the order issue #847's audit finding L1 asks for: the
// tree compare reads no file's bytes, so it runs before the digests. The accepted shape must compare the
// tree first - a shape that writes the digests first is the test's own failure, which this helper reports,
// not an order it rewrites - and the two branches must be adjacent, as every accepted shape writes them.
func auditDigestsBeforeTree(t *testing.T, doc string) string {
	t.Helper()

	lines := strings.Split(doc, "\n")

	digestsAt := auditLineHoldingIndex(t, lines, "--strict /srv/audit/actions.sha256")
	treeAt := auditLineHoldingIndex(t, lines, "/usr/bin/cmp -s - /srv/audit/actions.list")

	digestsEnd := auditBranchEnd(t, lines, digestsAt)
	treeEnd := auditBranchEnd(t, lines, treeAt)

	digests := lines[digestsAt:digestsEnd]
	tree := lines[treeAt:treeEnd]

	if digestsAt < treeAt {
		t.Fatalf("the accepted shape compares the digests before the tree: its digests branch starts at line %d and its tree compare branch at line %d, want the tree's list compared first, since /usr/bin/sha256sum --check opens every file the manifest names and a FIFO in the action's tree stops it at the open, where the compare that reads no file's bytes ends the step with its own refusal (issue #847's audit finding L1)", digestsAt+1, treeAt+1)
	}

	if digestsAt != treeEnd {
		t.Fatalf("the verify step's tree compare branch ends at line %d and its digests branch starts at line %d, want them adjacent: the case moves one before the other (issue #847)", treeEnd, digestsAt+1)
	}

	return strings.Join(slices.Concat(lines[:treeAt], digests, tree, lines[digestsEnd:]), "\n")
}

// auditLineRewritten returns doc with the first line that holds needle passed through rewrite: a case turns
// the accepted shape's own line into the shape it refuses, and a line the accepted shape still writes the
// refused way comes back unchanged, so the case holds the accepted shape itself as a shape the check must
// refuse (issue #847's audit finding N2 and its review findings).
func auditLineRewritten(t *testing.T, doc, needle string, rewrite func(string) string) string {
	t.Helper()

	lines := strings.Split(doc, "\n")

	for i, line := range lines {
		if strings.Contains(line, needle) {
			lines[i] = rewrite(line)

			return strings.Join(lines, "\n")
		}
	}

	t.Fatalf("the accepted workflow holds no line naming %q, want the line the case rewrites (issue #847)", needle)

	return ""
}

// auditWithoutStderrRedirect returns line with the redirection that sends a command's stderr to /dev/null
// taken out, and the blank before it: the shape of a verify step's find that lets find's own "Permission
// denied" line, which names a path the model session chose, into the step's output (issue #847's review
// findings).
func auditWithoutStderrRedirect(line string) string {
	for _, redirect := range []string{" 2>/dev/null", " 2> /dev/null", "2>/dev/null", "2> /dev/null"} {
		if strings.Contains(line, redirect) {
			return strings.Replace(line, redirect, "", 1)
		}
	}

	return line
}

// auditWithoutTimeout60 returns line with the bound the verify step's digest check carries taken out: the
// check that spends the step's whole timeout-minutes on a manifest whose read stalls. The bound as issue
// #847's round 4 asks for it is /usr/bin/timeout --kill-after=5 60; the shape before it was the bare word
// timeout 60, which the accepted shape still writes while the bound is missing (issue #847's review findings).
func auditWithoutTimeout60(line string) string {
	for _, bounded := range []string{
		"/usr/bin/gnutimeout --kill-after=5 60 ",
		"/usr/bin/timeout --kill-after=5 60 ",
		"timeout --kill-after=5 60 ",
		"timeout 60s ",
		"timeout 60 ",
	} {
		if strings.Contains(line, bounded) {
			return strings.Replace(line, bounded, "", 1)
		}
	}

	return line
}

// auditTimeoutThroughPath returns line with the digest check's timeout resolved through the step's PATH, the
// bare word the shell searches for, in place of the root-only PATH's /usr/bin/timeout: a word the model
// session could have put ahead of the root-only /usr/bin one. A line the accepted shape still writes as the
// bare word comes back unchanged, so the case holds the accepted shape itself (issue #847, round 4).
func auditTimeoutThroughPath(line string) string {
	return strings.Replace(line, "/usr/bin/gnutimeout --kill-after=5 60 ", "timeout --kill-after=5 60 ", 1)
}

// auditWithoutKillAfter returns line with the --kill-after=5 the verify step's timeout carries taken out: the
// shape in which a check that keeps running after timeout's signal is left to the signal alone. A line the
// accepted shape writes without the flag comes back unchanged, so the case holds the accepted shape itself
// (issue #847, round 4).
func auditWithoutKillAfter(line string) string {
	return strings.Replace(line, "--kill-after=5 ", "", 1)
}

// auditNewlineTerminatedList returns line with the action's tree listed in newline-terminated entries in place
// of NUL-terminated ones: the shape in which a path or a link target holding a newline prints two lines that
// stand in for two entries' lines of the list, where sort -z keeps each of them one entry (issue #847's audit
// finding N2, and round 4's link refusal, which leaves the session's own links the entries that hold them).
func auditNewlineTerminatedList(line string) string {
	return strings.ReplaceAll(strings.ReplaceAll(line, `%l\0`, `%l\n`), "sort -z", "sort")
}

// auditLineHoldingIndex returns the index of the first line of lines that holds text, failing when there
// is none.
func auditLineHoldingIndex(t *testing.T, lines []string, text string) int {
	t.Helper()

	for i, line := range lines {
		if strings.Contains(line, text) {
			return i
		}
	}

	t.Fatalf("the accepted workflow holds no line naming %q, want the branch the case moves (issue #847)", text)

	return -1
}

// auditBranchEnd returns the index after the fi that closes the branch whose if line is at, failing when
// no fi follows it.
func auditBranchEnd(t *testing.T, lines []string, at int) int {
	t.Helper()

	for i := at + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "fi" {
			return i + 1
		}
	}

	t.Fatalf("the branch at line %d (%q) holds no fi, want the branch the case moves (issue #847)", at+1, lines[at])

	return -1
}

// TestAuditWorkflowAnchorsTheRunnerNodeOnTheRunnerRoot pins the shape issue #847's fix gives the record and
// verify steps in the shipped workflow itself: the runner root R is the version directory of the
// Runner.Worker that executes the step, bound through its ancestors' /proc/<pid>/exe (issue #853); the nodes are the ones under
// R/externals, never a depth-limited search of /home/runner; the record step installs R and the node set
// into the root-owned, mode 0444 /srv/audit/node.paths; and the verify step re-locates R and reads the node
// set, so a root or a node the session moved between the two steps is refused before the action's code
// runs. The check's pins hold the steps line by line; this test holds the tokens the pins are about, so the
// shape is named even while the pin is being rewritten (issue #847).
func TestAuditWorkflowAnchorsTheRunnerNodeOnTheRunnerRoot(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile(filepath.FromSlash("../../../../.github/workflows/scheduled-security-audit.yml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v, want the document the check pins (issue #847)", err)
	}

	record := auditWorkflowStepCode(t, string(src), auditModelRecordStep)
	verify := auditWorkflowStepCode(t, string(src), auditModelVerifyStep)

	t.Run("the record step searches no depth-limited path of /home/runner for the node", func(t *testing.T) {
		t.Parallel()

		for i, line := range record {
			if strings.Contains(line, "-maxdepth") && strings.Contains(line, "externals/node") {
				t.Errorf("the record step's line %d is %q: a -maxdepth search of /home/runner stops above the hosted runner's actions-runner/cached/2.338.2/externals/node24/bin/node, at depth 7, so it digests no node and the guard refuses every run; the nodes are every R/externals/node[!/]*/bin/node (issue #847)", i+1, line)
			}
		}
	})

	t.Run("the record step binds the runner root to the Runner.Worker that executes it", func(t *testing.T) {
		t.Parallel()

		if line := auditLineHolding(record, `readlink "/proc/${pid}/exe"`); line == "" {
			t.Errorf("the record step's script reads no ancestor's /proc/<pid>/exe, so it binds the runner root to no process: R is the version directory of the Runner.Worker that executes the step (issue #853)")
		}

		if line := auditLineHolding(record, "/home/runner/actions-runner/cached/*/bin/Runner.Worker)"); line == "" {
			t.Errorf("the record step's script places the Runner.Worker it found nowhere: it requires /home/runner/actions-runner/cached/<version>/bin/Runner.Worker (issue #853)")
		}

		for i, line := range record {
			if strings.Contains(line, "find ") && strings.Contains(line, "Runner.Worker") {
				t.Errorf("the record step's line %d is %q, a search for bin/Runner.Worker: the hosted image keeps several cached runner versions, which a search finds all of, so the root is bound to the executing worker instead (issue #853, run 47118406605)", i+1, line)
			}
		}
	})

	t.Run("the record step installs node.paths root-owned with mode 0444", func(t *testing.T) {
		t.Parallel()

		line := auditLineHolding(record, "/srv/audit/node.paths")
		if line == "" {
			t.Fatalf("the record step's script holds no line naming /srv/audit/node.paths, so the verify step has no root and node set to compare with: the record step installs R on its first line and each node's readlink -f path after it (issue #847)")
		}

		if !strings.Contains(line, "install -o root -g root -m 0444") {
			t.Errorf("the record step installs node.paths with %q, want install -o root -g root -m 0444: the model session runs as the runner's user, so a file it can rewrite records nothing (issue #847)", line)
		}
	})

	t.Run("the verify step re-locates the runner root and reads the node set", func(t *testing.T) {
		t.Parallel()

		code := strings.Join(verify, "\n")

		for _, want := range []string{"Runner.Worker", "/srv/audit/node.paths"} {
			if !strings.Contains(code, want) {
				t.Errorf("the verify step's script holds no %q, so it compares the digests of a root and a node set it never re-located: it binds R to its executing Runner.Worker, requires it to equal node.paths' first line, recomputes the node set and requires it to equal node.paths' list (issue #847)", want)
			}
		}
	})
}

// auditLineHolding returns the first line of lines that holds text, or "".
func auditLineHolding(lines []string, text string) string {
	for _, line := range lines {
		if strings.Contains(line, text) {
			return line
		}
	}

	return ""
}

// auditRunnerCacheClauses are the clauses of issue #869's rule, as the record and the verify step's scripts
// hold them: R/externals may be a link into the runner image's own cache directory, /opt/runner-cache, when
// the directory it resolves to is one below that prefix, named directly by the link's text, itself no link,
// root-owned with the uid 0 the steps hard-code, writable by neither group nor world, with the cache
// directory and every directory between it and the target no link, root-owned and writable by neither group
// nor world, and no link on any component below the target down to node*/bin/node; both steps read the
// target's owner and its mode with one stat and refuse an empty mode; and the record step prints each
// resolved node's path with its owner and its mode, and the externals target's path with its own, so the next
// layout change is read from one run and a refusal for an owner or a mode shows both (issue #869, run
// 47330181727, its audit finding S1 and review findings 1 to 3, 6). Each clause is found by the fragments its
// lines hold, so the case names the rule without copying the step's wording; dropping the clause's lines must
// draw the check's refusal, which names the step.
var auditRunnerCacheClauses = []struct {
	name string
	// steps are the steps whose scripts hold the clause, and the ones a case drops it from.
	steps []string
	// patterns are the fragments the clause's lines are found by: each must match at least one line of the
	// step's script, comments aside, and the case drops every line that matches any of them.
	patterns []*regexp.Regexp
}{
	{
		name:     "the runner image's cache prefix " + auditStepCacheDir + "/",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(regexp.QuoteMeta(auditStepCacheDir + "/"))},
	},
	{
		name:     "the target's no-link clause",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(`\[ -L "\$\{target\}" \]`)},
	},
	{
		name:     "the owner clause, the uid 0 the image's cache directory has",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(regexp.QuoteMeta(auditStepOwnerSeam))},
	},
	{
		// The target's mode clause alone: its 022 bits are tested on the mode the target's one read gave,
		// after the read's own refusal of a mode that is no octal number. The cache directories' 022 test is
		// the row below, so dropping either clause leaves the other's line in place (issue #869, its review
		// round 2).
		name:     "the target's mode clause, no group or world write",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(`8#\$\{mode\}`)},
	},
	{
		// The cache directories' mode clause: the image's cache directory and every directory between it and
		// the target are writable by neither group nor world, tested on the mode each ancestor's one read
		// gave (issue #869's review finding 3, its review round 2).
		name:     "the cache directories' mode clause, no group or world write",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(`8#\$\{amode\}`)},
	},
	{
		name:     "the node link walk's climb below the resolved externals directory",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(`^\s*"\$\{(?:externals|target)\}"/\*`)},
	},
	{
		// The per-node line alone, which prints each accepted node's path with its owner and its mode: the
		// target's own read and the verify step's list of the installed paths hold a stat too, so the fragment
		// is the line's own command, never stat and two format letters (issue #869, its review round 2).
		name:     "the record step's per-node owner and mode line",
		steps:    []string{auditModelRecordStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(`stat -c 'owner %[uU]`)},
	},
	{
		// The record step's plain line for the externals target, which prints its path with its owner and its
		// mode before the ancestor check and the rule refuse it: a refusal of a cache target for its owner or
		// its mode shows both in the same run, never only the rule that refused it (issue #869's review
		// finding 1).
		// The line is the echo that prints it, never the phrase alone: the record step's refusal of a cache
		// directory names "the externals target" too, and dropping it is another clause's case
		// (issue #869's review round 2).
		name:     "the record step's line for the externals target's owner and mode",
		steps:    []string{auditModelRecordStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(`^\s+echo "the externals target`)},
	},
	{
		// The one read of the target's owner and its mode: a stat that fails leaves both empty, so the rule
		// compares nothing it has not read (issue #869's audit finding S1, review finding 2).
		name:     "the one read of the externals target's owner and its mode",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(regexp.QuoteMeta(auditStepTargetStatSeam))},
	},
	{
		// The refusal of an empty mode, which fails closed: a read that printed the owner alone leaves a mode
		// no check below can be trusted with, so the layout is refused rather than passed for a mode a
		// comparison accepted; a read that fails leaves the owner empty too, and the owner clause refuses it
		// first (issue #869's audit finding S1, review finding 2).
		name:     "the refusal of an empty mode",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(regexp.QuoteMeta(auditStepTargetModeRefusal))},
	},
	{
		// The image's cache directory and every directory between it and the target: no link, root's
		// ownership and no group or world write for each, not the target alone (issue #869's review finding
		// 3).
		name:     "the check of the cache directory and every directory between it and the target",
		steps:    []string{auditModelRecordStep, auditModelVerifyStep},
		patterns: []*regexp.Regexp{regexp.MustCompile(regexp.QuoteMeta(auditStepAncestorLoopSeam))},
	},
}

// TestAuditWorkflowPinsTheRunnerCacheExternalsClauses pins issue #869's rule in the shipped workflow and in
// the check: the hosted runner links R/externals into its own cache directory, /opt/runner-cache, so both
// steps accept that layout under the clauses the audit needs to fail closed on every other one. The
// workflow the schedule runs is the shape the check pins line by line, so dropping the lines of a clause
// draws the check's refusal, which names the step: a clause the schedule loses is one the check reports
// before the audit runs on an image that moved its externals directory (ADR 0040, issue #847).
func TestAuditWorkflowPinsTheRunnerCacheExternalsClauses(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile(filepath.FromSlash("../../../../.github/workflows/scheduled-security-audit.yml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v, want the document the check pins (issue #869)", err)
	}

	accepted := check.AuditWorkflow(src)

	if len(accepted) != 0 {
		t.Errorf("AuditWorkflow(the shipped workflow) = %q, want no message: the check pins the steps line by line, so the workflow the schedule runs is the shape it accepts (ADR 0040, issues #847 and #869)", accepted)
	}

	for _, clause := range auditRunnerCacheClauses {
		for _, step := range clause.steps {
			t.Run(step+" keeps "+clause.name, func(t *testing.T) {
				t.Parallel()

				doc, dropped := auditStepDroppingLines(t, string(src), step, clause.patterns)
				if dropped == 0 {
					t.Errorf("%s's script holds no line for %s (%q): the hosted runner links R/externals into "+auditStepCacheDir+"/, so the step accepts that layout under the clauses of issue #869 (run 47330181727)", step, clause.name, clause.patterns)

					return
				}

				auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)), []string{`step "` + step + `"`},
					"the "+step+" that drops "+clause.name)
			})
		}
	}
}

// auditStepDroppingLines returns doc without the lines of the step's script that match any of patterns, and
// the number of lines it dropped: a clause's lines sit in the step's own run: | block, so a line of the same
// text in another step is no part of the case, and a comment is no command of the clause (issue #869).
func auditStepDroppingLines(t *testing.T, doc, step string, patterns []*regexp.Regexp) (string, int) {
	t.Helper()

	lines := strings.Split(doc, "\n")

	start := slices.Index(lines, "      - name: "+step)
	if start < 0 {
		t.Fatalf("the workflow holds no step whose line is %q, want the step the case drops a clause from (issue #869)", "      - name: "+step)
	}

	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "      - ") {
			end = i

			break
		}
	}

	kept := make([]string, 0, len(lines))
	dropped := 0

	for i, line := range lines {
		if i > start && i < end && strings.HasPrefix(line, "          ") &&
			!strings.HasPrefix(strings.TrimSpace(line), "#") && auditLineHoldsAnyPattern(line, patterns) {
			dropped++

			continue
		}

		kept = append(kept, line)
	}

	return strings.Join(kept, "\n"), dropped
}

// auditLineHoldsAnyPattern reports whether line matches one of patterns.
func auditLineHoldsAnyPattern(line string, patterns []*regexp.Regexp) bool {
	for _, pattern := range patterns {
		if pattern.MatchString(line) {
			return true
		}
	}

	return false
}

// TestAuditWorkflowRefusesARunnerNodeRefusalThatKeepsThePercent pins issue #882's first item on the static
// check: the two ::error lines of the node link walk - the link on the way to a runner node, and the link at
// its lib or lib/node - render a path's control characters as ?, so no name starts a second workflow command,
// but leave %, which the runner's command parser un-escapes in an annotation's text: a %0A in a path the
// session chose breaks that text over lines. Both steps carry both lines, and both render % as ? as every
// other refusal of the two steps does ("${x//[[:cntrl:]%]/?}").
func TestAuditWorkflowRefusesARunnerNodeRefusalThatKeepsThePercent(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Fatalf("the accepted shape %s draws %d messages, want none (%q is the first): the case rewrites the node link walk's two refusals, so the checker's pin of the shape that renders their paths must hold before it can decide what a refusal that leaves %% in place draws (issue #882)",
			auditWorkflowFixture, len(accepted), accepted[0])
	}

	for _, tc := range []struct {
		name     string
		step     string
		fragment string
	}{
		{
			name:     "the record step's refusal of a link on the runner node's path",
			step:     auditModelRecordStep,
			fragment: ", on the path of the runner node ${shown}: see runbook step 10",
		},
		{
			name:     "the record step's refusal of a link beside the runner node",
			step:     auditModelRecordStep,
			fragment: ", beside the runner node ${shown}: see runbook step 10",
		},
		{
			name:     "the verify step's refusal of a link on the runner node's path",
			step:     auditModelVerifyStep,
			fragment: ", on the path of the runner node ${shown}: see runbook step 10",
		},
		{
			name:     "the verify step's refusal of a link beside the runner node",
			step:     auditModelVerifyStep,
			fragment: ", beside the runner node ${shown}: see runbook step 10",
		},
	} {
		t.Run(tc.name+" that leaves the percent alone is refused", func(t *testing.T) {
			t.Parallel()

			block := auditStepBlock(t, acceptedWorkflow, "      - name: "+tc.step)

			// The line the accepted shape writes renders the control characters and % as ?; the case puts the
			// shape back that renders the control characters alone.
			old := auditLineRewritten(t, block, tc.fragment, func(line string) string {
				return strings.Replace(line, "${part//[[:cntrl:]%]/?}", "${part//[[:cntrl:]]/?}", 1)
			})

			doc := mutate(t, acceptedWorkflow, block, old)

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{"[[:cntrl:]%]", tc.fragment},
				"the "+tc.step+" whose node link walk renders a path's control characters as ? and leaves %, so a %0A in a path the session chose is un-escaped by the runner's command parser and breaks the annotation's text over lines (issue #882)")
		})
	}
}

// TestAuditWorkflowRefusesAnAncestorCheckThatStopsAtTheRunnerCache pins issue #882's second item on the static
// check: the cache directory check walks from the externals target up to and including /opt/runner-cache, so a
// directory the image's cache hangs below a runner-writable /opt would pass for trusted. The walk climbs to
// /opt as well, which the same rule checks - no link, root's ownership and no group or world write, refused
// with the check's own ::error line - and stops there. Both steps walk it.
func TestAuditWorkflowRefusesAnAncestorCheckThatStopsAtTheRunnerCache(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Fatalf("the accepted shape %s draws %d messages, want none (%q is the first): the case rewrites the cache directory check's walk, so the checker's pin of the shape that checks /opt must hold before it can decide what a walk that stops at /opt/runner-cache draws (issue #882)",
			auditWorkflowFixture, len(accepted), accepted[0])
	}

	// The walk's case arm that carries it one level above /opt/runner-cache, and the arm that stops at it. The
	// pin quotes a wanted line with %q, so the quotes the arm holds are escaped in the message: the want text
	// below is what a message about this line holds.
	const climbing = `"/opt/runner-cache"|"/opt/runner-cache"/*`

	stopping := `"/opt/runner-cache"/*`

	for _, tc := range []struct{ name, step string }{
		{name: "record", step: auditModelRecordStep},
		{name: "verify", step: auditModelVerifyStep},
	} {
		t.Run("the "+tc.name+" step's ancestor check that stops at the runner cache is refused", func(t *testing.T) {
			t.Parallel()

			block := auditStepBlock(t, acceptedWorkflow, "      - name: "+tc.step)

			old := auditLineRewritten(t, block, climbing, func(line string) string {
				return strings.Replace(line, climbing, stopping, 1)
			})

			doc := mutate(t, acceptedWorkflow, block, old)

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{`|\"/opt/runner-cache\"/*) ancestor=`},
				"the "+tc.name+" step's cache directory check that walks from the externals target up to /opt/runner-cache and stops there, so a /opt its group or world can write passes for trusted, and the tree the image's cache hangs from is one a process of the runner's user can swap (issue #882)")
		})
	}
}

// auditModelNodeShownWanted is the line both steps' node loops read the node's path with, as issue #882's two
// items leave it: the path's control characters and its % are rendered as ?, so neither a name holding a
// newline nor one holding a literal %0A, which GitHub un-escapes in an annotation's text, reaches the line the
// maintainer reads as anything but the step's one-line refusal (issue #863's review round 2, finding 1).
const auditModelNodeShownWanted = `shown="${node//[[:cntrl:]%]/?}"`

// TestAuditWorkflowRefusesARunnerNodeShownThatKeepsThePercent pins issue #863's review round 2 finding 1 on the
// static check: the node link walk's four refusals render the path they found with the control characters and
// %, but the node they name beside it comes from shown, which rendered the control characters alone
// (shown="${node//[[:cntrl:]%]/?}"), so a node path holding a literal %0A still broke the annotation's text
// over lines - the very leak issue #882 is about, on the two lines issue #882 names. Both steps render the
// node's path whole, as every other refusal of the two steps renders its path (§ "${x//[[:cntrl:]%]/?}").
func TestAuditWorkflowRefusesARunnerNodeShownThatKeepsThePercent(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Fatalf("the accepted shape %s draws %d messages, want none (%q is the first): the case rewrites the line both steps' node refusals name a node by, so the checker's pin of the shape that renders a node's path whole must hold before it can decide what a line that leaves %% in place draws (issue #863's review round 2, finding 1)",
			auditWorkflowFixture, len(accepted), accepted[0])
	}

	for _, tc := range []struct{ name, step string }{
		{name: "record", step: auditModelRecordStep},
		{name: "verify", step: auditModelVerifyStep},
	} {
		t.Run("the "+tc.name+" step's node the refusals name renders the percent", func(t *testing.T) {
			t.Parallel()

			block := auditStepBlock(t, acceptedWorkflow, "      - name: "+tc.step)

			if !strings.Contains(block, auditModelNodeShownWanted) {
				t.Fatalf("%s's step %q holds no line %q, want the node path both its node link refusals name rendered whole: the walk renders the path it found with the control characters and %%, and the node beside it with the control characters alone, so a node path holding %%0A is un-escaped by the runner's command parser and breaks the annotation's text over lines (issue #882, issue #863's review round 2, finding 1)",
					auditWorkflowFixture, tc.step, auditModelNodeShownWanted)
			}

			old := auditLineRewritten(t, block, auditModelNodeShownWanted, func(line string) string {
				return strings.Replace(line, `${node//[[:cntrl:]%]/?}`, `${node//[[:cntrl:]]/?}`, 1)
			})

			doc := mutate(t, acceptedWorkflow, block, old)

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{"[[:cntrl:]%]", "${node//[[:cntrl:]%]/?}"},
				"the "+tc.name+" step's node loop that renders the node's path with its control characters alone in the line both the link on the node's path and the link beside it name it by, so the one path those refusals print beside the link they found still keeps its %, and a %0A in it breaks the annotation's text over lines (issue #882, issue #863's review round 2, finding 1)")
		})
	}
}

// TestAuditWorkflowRefusesACacheRefusalThatNamesOnlyTheRunnerCache pins issue #882's second item's wording on
// the static check (issue #863): since the cache directory check climbs past
// /opt/runner-cache to /opt itself, a refusal naming the range "from /opt/runner-cache/ to the externals
// target" names a range the failing directory is not part of when /opt is the one that fails. Both steps name
// /opt itself as the last directory the walk checks, the record step with the directory, its owner and its
// mode, the verify step with the recorded root alone.
func TestAuditWorkflowRefusesACacheRefusalThatNamesOnlyTheRunnerCache(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Fatalf("the accepted shape %s draws %d messages, want none (%q is the first): the case rewrites the cache directory check's own refusal, so the checker's pin of the shape that names /opt must hold before it can decide what a refusal that names the cache directory's range alone draws (issue #863's audit finding L2)",
			auditWorkflowFixture, len(accepted), accepted[0])
	}

	for _, tc := range []struct{ name, step string }{
		{name: "record", step: auditModelRecordStep},
		{name: "verify", step: auditModelVerifyStep},
	} {
		t.Run("the "+tc.name+" step's cache refusal names /opt", func(t *testing.T) {
			t.Parallel()

			block := auditStepBlock(t, acceptedWorkflow, "      - name: "+tc.step)

			lines := strings.Split(block, "\n")
			at := slices.IndexFunc(lines, func(l string) bool {
				return strings.Contains(l, "::error") && strings.Contains(l, "the cache directory check")
			})
			if at < 0 {
				t.Fatalf("%s's step %q holds no ::error line naming the cache directory check: the step refuses a directory between the externals target and /opt that is a link, another user's or writable by group or world, and names it (issue #869's review finding 3, issue #882)", auditWorkflowFixture, tc.step)
			}

			if !auditNamesTheOptItself(lines[at]) {
				t.Fatalf("%s's step %q refuses a cache directory on the line %q, which names /opt/runner-cache's range alone: the walk climbs to /opt itself, so the refusal must name /opt as a directory it checks too, as the last one before the externals target (for example, from /opt down to the externals target), or a run that fails on /opt reads a range /opt is not in (issue #863's audit finding L2)",
					auditWorkflowFixture, tc.step, strings.TrimSpace(lines[at]))
			}

			rewritten := auditLineRewritten(t, block, "the cache directory check", auditWithoutTheBareOpt)

			doc := mutate(t, acceptedWorkflow, block, rewritten)

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
				[]string{"the cache directory check"},
				"the "+tc.name+" step's cache directory check that names /opt/runner-cache's range alone, so a run whose failing directory is /opt itself reads a range /opt is not part of, and the maintainer looks below the directory the step refused (issue #882, issue #863's audit finding L2)")
		})
	}
}

// auditNamesTheOptItself reports whether line names /opt as a path of its own, and not only a path below it
// such as /opt/runner-cache: the directory the cache directory check climbs to last, and the one a refusal of
// a directory on the walk names in the range it prints (issue #863). A directory whose name
// only starts with opt, such as /optional, /opt-foo or /opt.d, is another directory and names no /opt (issue
// #894, item 4), and so is a last segment opt of another path, such as /srv/opt, ./opt or ~/opt.
func auditNamesTheOptItself(line string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], "/opt")
		if j < 0 {
			return false
		}

		j += i
		end := j + len("/opt")

		if auditOptStartsAt(line, j) && auditOptEndsAt(line, end) {
			return true
		}

		i = end
	}
}

// auditOptStartsAt reports whether the /opt that starts at start in line starts a path of its own, so names the
// root directory /opt: the line starts there, or the character before its / neither ends a name nor a path
// (a letter, a digit, _, -, ., /, ~, $ or }, as in /srv/opt, ./opt, ~/opt or ${HOME}/opt) (issue #894, item 4).
func auditOptStartsAt(line string, start int) bool {
	if start == 0 {
		return true
	}

	c := line[start-1]

	return !auditOptNameByte(c) && !strings.ContainsRune("./~$}", rune(c))
}

// auditOptNameByte reports whether c may sit in a directory's name next to /opt: an ASCII letter, a digit, _
// or -. It is the class isNameByte in releaseplease.go holds, which this black-box test cannot call.
func auditOptNameByte(c byte) bool {
	return c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// auditOptEndsAt reports whether the /opt that ends at end in line is the directory /opt itself: the line
// ends there, or the next character neither continues the name (a letter, a digit, _, - or ., as in /optional,
// /opt-foo or /opt.d) nor starts a path below it (/) (issue #894, item 4).
func auditOptEndsAt(line string, end int) bool {
	if end == len(line) {
		return true
	}

	c := line[end]

	return !auditOptNameByte(c) && c != '/' && c != '.'
}

// auditWithoutTheBareOpt returns line with every /opt that names the directory itself rendered as
// /opt/runner-cache, and every path below it, and every directory whose name only starts with opt, left as the
// line had it, as is a last segment opt of another path such as /srv/opt: the shape of a cache directory
// check's refusal that names the cache directory's range alone (issue #863, issue #894's item 4).
func auditWithoutTheBareOpt(line string) string {
	var out strings.Builder

	for i := 0; i < len(line); {
		j := strings.Index(line[i:], "/opt")
		if j < 0 {
			out.WriteString(line[i:])

			break
		}

		j += i
		out.WriteString(line[i:j])

		end := j + len("/opt")
		if auditOptStartsAt(line, j) && auditOptEndsAt(line, end) {
			out.WriteString("/opt/runner-cache")
		} else {
			out.WriteString("/opt")
		}

		i = end
	}

	return out.String()
}

// TestAuditNamesTheOptItself pins issue #894's fourth item: auditNamesTheOptItself reports whether a line names
// /opt as a path of its own, so the /opt the cache directory check climbs to is named even when the same line
// holds a path below it such as /opt/runner-cache. A directory whose name only starts with opt - /optional,
// /opt-foo, /opt_x, /opt.d - is another directory, not /opt, so the check that the next character is not a
// path separator alone counts every one of them as naming /opt, and the case pins that they name it nowhere.
// The same holds on the other side of the name: /opt names the root /opt only when the / before opt is not
// preceded by a path or name character (a letter, a digit, _, -, ., /, ~, $ or }), so a last segment opt of
// /srv/opt, ./opt, ~/opt, ${HOME}/opt or /optional/x/opt names a directory opt and no /opt, while a /opt after
// a space, a quote, a =, a (, a : or the start of a line names the root itself.
func TestAuditNamesTheOptItself(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		line string
		want bool
	}{
		{name: "/opt alone", line: "/opt", want: true},
		{name: "/opt at the end of a line", line: "on the way from /opt/runner-cache down to /opt", want: true},
		{name: "/opt followed by a space", line: "on the way from /opt down to the externals target /opt/runner-cache/x", want: true},
		{name: "/opt followed by a double quote", line: `a directory between "/opt" and the target`, want: true},
		{name: "/opt followed by a single quote", line: `a directory between '/opt' and the target`, want: true},
		{name: "/opt followed by a semicolon", line: "at /opt; want none", want: true},
		{name: "/opt followed by a closing parenthesis", line: "(at /opt)", want: true},
		{name: "/opt followed by a comma", line: "at /opt, want none", want: true},
		{name: "/opt followed by a colon", line: "at /opt: see runbook step 10", want: true},
		{name: "/opt after a path below it", line: "the walk climbs from /opt/runner-cache/x to /opt", want: true},
		{name: "no /opt at all", line: "the walk climbs to /srv/audit", want: false},
		{name: "only a path below /opt", line: "the walk climbs to /opt/runner-cache", want: false},
		{name: "/optional", line: "a directory between /optional and the target", want: false},
		{name: "/optional at the end of a line", line: "the walk climbs to /optional", want: false},
		{name: "/optional with a path below it", line: "the walk climbs to /optional/x", want: false},
		{name: "/opt-foo", line: "the walk climbs to /opt-foo", want: false},
		{name: "/opt_x", line: "the walk climbs to /opt_x", want: false},
		{name: "/opt.d", line: "the walk climbs to /opt.d", want: false},
		{name: "/opt0", line: "the walk climbs to /opt0", want: false},
		{name: "/opt after a space", line: "test -d /opt", want: true},
		{name: "/opt in double quotes at the start of a line", line: `"/opt"`, want: true},
		{name: "/opt in single quotes at the start of a line", line: "'/opt'", want: true},
		{name: "/opt after an assignment", line: "dir=/opt", want: true},
		{name: "/opt after an opening parenthesis", line: "(/opt)", want: true},
		{name: "/opt after a colon", line: "the range /opt/runner-cache:/opt", want: true},
		{name: "/opt at the start of a line", line: "/opt is root's", want: true},
		{name: "a path below /optional that ends in opt", line: "the walk climbs to /optional/x/opt", want: false},
		{name: "a path below /srv that ends in opt", line: "the walk climbs to /srv/opt", want: false},
		{name: "a path below /x that ends in opt", line: "the walk climbs to /x/opt", want: false},
		{name: "a name after a rendered variable", line: "${HOME}/opt", want: false},
		{name: "a relative path ending in opt", line: "./opt", want: false},
		{name: "a home directory path ending in opt", line: "~/opt", want: false},
		{name: "a path below /optional and a real /opt later", line: "the walk climbs to /optional/x/opt and on to /opt", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := auditNamesTheOptItself(tc.line); got != tc.want {
				t.Errorf("auditNamesTheOptItself(%q) = %t, want %t: the walk's refusal names /opt itself only where the line holds the directory /opt as a path of its own, never /opt/runner-cache and never a directory whose name only starts with opt such as /optional (issue #894, item 4)", tc.line, got, tc.want)
			}
		})
	}
}
