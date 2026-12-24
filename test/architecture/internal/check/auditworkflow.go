package check

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// The scheduled security audit's workflow of PRD #175 milestone 2 (ADR 0040):
// what it is read for.
const (
	// auditGuardCondition is the one guard condition, verbatim in every job's
	// if: and inside the concurrency group: main only, a run's first attempt
	// only, the schedule or the repository's owner.
	auditGuardCondition = "github.ref == 'refs/heads/main' && github.run_attempt == 1 && " +
		"(github.event_name == 'schedule' || github.triggering_actor == github.repository_owner)"
	// auditGroup is the concurrency group of a run whose jobs run; a run the
	// guard skips takes a group of its own.
	auditGroup = "${{ " + auditGuardCondition + " && 'scheduled-security-audit' || format('skipped-{0}', github.run_id) }}"
	// auditIf is every job's if:.
	auditIf = "${{ " + auditGuardCondition + " }}"

	auditWorkflowName = "Scheduled security audit"
	auditEnvironment  = "security-audit"
	// auditRunner is the runner image ADR 0040 recorded (issue #577): its
	// GNU coreutils, at their /usr/bin/gnu<tool> paths beside uutils', and
	// the resolute bubblewrap the install step pins are what the wrapper's
	// option analysis and the sandbox assume.
	auditRunner = "ubuntu-26.04"
	// auditJobLimit is GitHub's limit on a job's timeout-minutes, which every
	// job stays below so that it ends on the workflow's own terms.
	auditJobLimit = 360

	auditCheckout = "actions/checkout"
	auditUpload   = "actions/upload-artifact"
	auditAppToken = "actions/create-github-app-token"

	auditChecksArtifact = "checks-result"
	auditModelArtifact  = "model-result"
	// auditToolsArtifact is the checks job's tool outputs, encrypted to the
	// publish key, which only the publish job downloads (issue #1044,
	// decision B0a).
	auditToolsArtifact = "checks-publish"

	// auditGitHubToken is the job's own token, which a step reads only in its
	// step-level env:, and only where its spec says it reads GitHub's API.
	auditGitHubToken = "github.token"
	// auditAppTokenOutput is the audit App's token, the App token step's
	// output, which only the publish step reads.
	auditAppTokenOutput = "steps.app.outputs.token" //nolint:gosec // an expression's name, no credential
	// auditSecretsReaderOutput is the secrets reader's token, its token step's
	// output, which only the supply-chain reads step reads (issue #1000).
	auditSecretsReaderOutput = "steps.secrets-reader.outputs.token"
	// auditSecretsReaderTokenVar is the supply-chain reads step's variable
	// that holds the secrets reader's token.
	auditSecretsReaderTokenVar = "AUDIT_SECRETS_READER_TOKEN" //nolint:gosec // a variable's name, no credential

	// auditFuzzID is the fuzz step's id:, the name the recording step reads its
	// outcome by (issue #1028).
	auditFuzzID = "fuzz"
	// auditNotCancelled is the if: of every step of the checks job after the
	// fuzz step but the recording step (issue #1028): it runs unless the run is
	// cancelled, and only while the job has not failed or the fuzz step's
	// outcome is failure, so a fuzz step that does not finish still lets the
	// job's results be encrypted and uploaded. A failure before the fuzz step
	// skips it and them (no token, no upload); once its outcome is failure they
	// run even if a later step fails, and the failed job then keeps the model
	// job from consuming the ciphertext. continue-on-error on the fuzz step is the
	// primary mechanism; the guard keeps the tail running should it be lost.
	// always() would run it on a cancelled run too.
	auditNotCancelled = "${{ !cancelled() && (success() || steps." + auditFuzzID + ".outcome == 'failure') }}"
	// auditFuzzRecordIf is the recording step's if: the cancelled guard,
	// combined with its own condition, a fuzz step that did not succeed.
	auditFuzzRecordIf = "${{ !cancelled() && steps." + auditFuzzID + ".outcome != 'success' }}"
)

// auditStep is one step of the workflow, as the check holds it: its name, the
// action it uses, the values it may read, and the commands its script must
// hold.
type auditStep struct {
	name string
	// uses is the action the step runs, without its commit; "" for a run: step.
	uses string
	// artifact is the name the step uploads, for an upload step.
	artifact string
	// id, when not "", is the step's id:, exactly: the name another step reads
	// its outputs by (issue #1000).
	id string
	// continueOnError marks the two steps that hold continue-on-error: true:
	// the secrets reader's token step, whose failed mint must not end the job
	// (issue #1000, ADR 0040's amendment), and the fuzz step, whose timeout
	// must not fail the checks job, so the model job still runs (issue #1028).
	// continueWhy says why, for the message when it is missing. Every other
	// step holds no continue-on-error.
	continueOnError bool
	continueWhy     string
	// cond, when not "", is the step's if:, exactly; a step whose cond is ""
	// holds no if:. Every step of the checks job after the fuzz step holds the
	// cancelled guard: the recording step combined with its own condition
	// (auditFuzzRecordIf), every later one the narrowed guard
	// (auditNotCancelled), never always() (issue #1028, ADR 0040's "Where the
	// bound ends"); every other step runs only while the job has not failed.
	cond string
	// appPermissions, for an App token step, are its permission-* inputs,
	// exactly: the four writes of the publish job's mint (ADR 0040's
	// amendment, issues #986 and #1014) and the exact read pair for the
	// secrets reader's (issue #1000).
	appPermissions []auditRead
	// appTokenRule is how the permission messages of an App token step name
	// its token and why it asks for exactly appPermissions.
	appTokenRule appTokenRule
	// tokenVar, when not "", is a shell variable holding a token, which the
	// step's script names on exactly two lines: read_names's guard and its
	// call (issue #1000).
	tokenVar string
	// onlyCalls, when not nil, are the only lines of the step's script that
	// call read_names: any other read_names line is refused (review round 2,
	// D).
	onlyCalls []string
	// env and with are the credentials and variables the step reads, each one
	// key whose value is exactly one expression.
	env, with []auditRead
	// envMatch are env: variables whose value a pattern holds, not one
	// expression: a pin Renovate moves, such as an image's digest.
	envMatch []auditEnvMatch
	// githubToken is a step that reads GitHub's API with the job's token, as
	// GH_TOKEN in its step-level env:.
	githubToken bool
	// envNames, when not nil, are the only names its env: may set; an empty
	// list refuses every name. Every model job step has one (issue #1071
	// round 5).
	envNames []string
	// envShaped is a model job step that runs while sudo still works and
	// whose env: no read of its spec pins: each env: value it sets is held to
	// its name's shape (modelEnvShape, issue #1071 round 4), since its pinned
	// script holds no value.
	envShaped bool
	// minutes, when not 0, is the step's timeout-minutes, exactly: a step
	// whose short timeout keeps a stalled command from spending the job's
	// budget (issue #836).
	minutes int
	// runs are the commands its script must hold.
	runs []auditCommand
	// refuses are the commands its script must not hold, comments aside.
	refuses []auditCommand
	// order are commands of runs its script must hold in this order.
	order []auditCommand
	// script, when not nil, is the step's whole script, line by line: any
	// other line, a comment included, is refused (issue #627, round 2's audit
	// and review), so no spelling a deny list misses settles anything in it.
	script []string
	// closed is a step whose shape is closed, not only its script (issue
	// #1077 part 1): its id: is exactly id, none when id is "", its
	// timeout-minutes exactly minutes, which it must name, and no blank line
	// stands in it or right after its last line, so no trailing blank line
	// follows its pinned run: script. The model job's pre-hardening steps,
	// its hardening step, the two steps after it and the verify step are
	// closed, and so is the publish job's tool outputs' decrypt step.
	closed bool
	// privilegedShell is a sudo-capable step of the model job, one before the
	// hardening step or the hardening step itself (issue #1077 part 4): its
	// shell: is exactly auditPrivilegedShell, so no BASH_ENV or ENV file and
	// no function from the environment runs while sudo still works.
	privilegedShell bool
	// verbatim, when not "", is the step's script as code, pinned verbatim:
	// its comment lines and blank lines aside, any other line, or any line
	// changed, missing or added, is refused (round 8 of issue #1016,
	// verbatimScript). Unlike script, its comments may change freely.
	verbatim string
	// check is the coverage ID of a step that reads the release's files or
	// its image (rows 7, 8, 9, 11 and 13, review round D of PR 5c): every
	// command of auditBounded it runs is under a timeout and records its
	// exit, and it records a failure as "<check> tool-failed" and a timeout as
	// "<check> timed-out" in not-run.txt, so that nothing the release holds
	// ends the step and the run's report.
	check string
	// budget is a step whose loop stops at an if [ "${SECONDS}" -ge <n> ]
	// below its own timeout-minutes, or at a time gate (auditGate, issue
	// #1016) whose limit is at most its timeout-minutes, so that the loop, not
	// the step's timeout, ends it.
	budget bool
	// guardsChecksums is a download step whose every checksum check is a
	// guard that names the tool and fails the step (PRD #175, "A failed run
	// is visible").
	guardsChecksums bool
	// downloads are the tools a download step fetches for the job's later
	// steps to run by the word PATH resolves (issue #918, item 1): each one's
	// release is fetched by curl into a file named for the tool and that file
	// is compared with the tool's <TOOL>_SHA256 pin under a guard, so a later
	// step runs the pinned release and no other.
	downloads []string
	// verifies is row 7's step (round E of PR 5c): each of its verifications
	// records its outcome in one branch, a failed verification as the finding
	// "<check> verification-failed", never as a check that did not run. Since
	// review round I its release file checks are gated on the download, and an
	// image digest it could not resolve records the verifications it skipped.
	verifies bool
	// outcomes are tool runs each followed by its outcome branch (review round
	// I of PR 5c, L3): a timeout recorded as "<check> timed-out" and any other
	// non-zero exit as "<check> tool-failed", both in not-run.txt.
	outcomes []auditOutcome
	// parts is a step whose check has several parts (rows 7, 13 and 14,
	// review round K of PR 5c, B1): it sets ran_any=0 before its first part and
	// ran_any=1 after each part's exit, records every part's outcome in the
	// limits, and records the check in not-run.txt only before any part ran or,
	// at its end, when ran_any is still 0.
	parts bool
}

// auditOutcome is a tool run, by its first line, and the check its outcome
// branch records.
type auditOutcome struct {
	run   auditCommand
	check string
}

// auditRead is one env: or with: key and the one expression it reads.
type auditRead struct {
	key, value string
}

// auditEnvMatch is one env: variable whose value re must match; want names
// the value in a message.
type auditEnvMatch struct {
	key  string
	re   *guardedRegexp
	want string
}

// auditCommand is a command a step's script must hold: re matches it, want
// names it in a message.
type auditCommand struct {
	re   *guardedRegexp
	want string
}

// command returns an auditCommand that matches pattern.
func command(pattern, want string) auditCommand {
	return auditCommand{re: mustCompile(pattern), want: want}
}

// auditJob is one job of the workflow, as the check holds it.
type auditJob struct {
	key, name string
	// needs is the job it needs, "" for none.
	needs string
	// permissions are its GITHUB_TOKEN scopes, each read.
	permissions []string
	steps       []auditStep
	// downloadsModules names a step that must run go mod download: every Go
	// command after it runs offline.
	downloadsModules string
	// stepsWithinJob is a job whose steps' timeout-minutes add up to no more
	// than its own.
	stepsWithinJob bool
	// boundsTools is a job each of whose tool runs (auditToolRun) is under a
	// timeout of its own with its exit recorded, in every step but the ones
	// that download and verify the tools (round F of PR 5c).
	boundsTools bool
	// gitStep, when not "", is the one step of the job that runs git (issue
	// #627, round 3's audit and review): no line of another step runs it, and
	// no env: name of the job or of any of its steps starts with GIT_, the
	// variables git reads a config, a directory or a program from.
	gitStep string
	// privilegedShells is the model job (issue #1077 part 4): its steps may
	// hold a shell: key, which privilegedShell holds to auditPrivilegedShell
	// on its sudo-capable steps and refuses on the others. Every other job's
	// step holds no shell:.
	privilegedShells bool
}

// auditFetchStep is the model job's one git step, whose script is pinned.
const auditFetchStep = "Fetch the audited commit"

// auditImmutableStep is the model job's step that makes the upload action's
// tree and the runner's node immutable before the model session (issue #863).
const auditImmutableStep = "Make the upload action's tree and the runner's node immutable"

// secretValue is the expression that reads the secret name.
func secretValue(name string) string { return "${{ secrets." + name + " }}" }

// varValue is the expression that reads the variable name.
func varValue(name string) string { return "${{ vars." + name + " }}" }

// The scripts' commands the steps must hold.
var (
	checksumCheck = command(`/usr/bin/gnusha256sum --check --strict`, "/usr/bin/gnusha256sum --check --strict")
	modDownload   = command(`(?m)(?:^|[\s;&|])go mod download(?:$|\s)`, "go mod download")
	// publishIdentity is the publish job's decrypt: age by the absolute path
	// that job's own install step put in place on its fresh runner, never the
	// bare word the step's shell resolves through PATH (issues #615, #614).
	publishIdentity = command(`"\$\{RUNNER_TEMP\}/bin/age" --decrypt --identity - `, `"${RUNNER_TEMP}/bin/age" --decrypt --identity - (the private key on stdin, the age the install step checked)`)
	// modelIdentity is the model job's decrypt: age by its path in the
	// root-owned /srv/audit/tools, as its encrypt step runs it (finding M1 of
	// issue #614's review).
	modelIdentity = command(`(?:^|[|\s])/srv/audit/tools/age --decrypt --identity - `, `/srv/audit/tools/age --decrypt --identity - (the private key on stdin, the age installed root-owned in /srv/audit/tools)`)
	// The model job's fetch of the audited commit (issue #627): /usr/bin/git
	// by its absolute path, the workspace made a repository, the commit the
	// run started on fetched with its whole history from the public
	// repository with no credential, and checked out detached.
	modelGitInit = command(`(?m)^[ \t]*/usr/bin/git init --quiet "\$\{GITHUB_WORKSPACE\}"$`,
		`/usr/bin/git init --quiet "${GITHUB_WORKSPACE}", on a line of its own`)
	modelGitFetch = command(`(?m)^[ \t]*/usr/bin/git -C "\$\{GITHUB_WORKSPACE\}" fetch --quiet --no-tags "https://github\.com/\$\{GITHUB_REPOSITORY\}" "\$\{AUDIT_SHA\}"$`,
		`/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --quiet --no-tags "https://github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}", the whole history with no credential, on a line of its own`)
	modelGitCheckout = command(`(?m)^[ \t]*/usr/bin/git -C "\$\{GITHUB_WORKSPACE\}" checkout --quiet --detach "\$\{AUDIT_SHA\}"$`,
		`/usr/bin/git -C "${GITHUB_WORKSPACE}" checkout --quiet --detach "${AUDIT_SHA}", on a line of its own`)

	artifactsModel  = command(`auditpublish"? artifacts -job model `, "auditpublish artifacts -job model")
	artifactsPublic = command(`auditpublish"? artifacts -job publish `, "auditpublish artifacts -job publish")

	// The download's binding to the checked artifact (review round 1 of PR
	// 5b, findings A4 and R3): the ID and digest the artifacts subcommand
	// wrote to artifact.json, the zip of exactly that ID, its digest checked
	// before unzip reads it, and one file in it.
	artifactFile = command(`artifact="\$\{RUNNER_TEMP\}/artifact\.json"`, `artifact="${RUNNER_TEMP}/artifact.json", the file the artifacts subcommand wrote`)
	// The model job downloads checks-result; the publish job model-result,
	// then checks-publish (issue #1044, decision B0a), each bound to its own
	// entry of artifact.json.
	modelDownload   = artifactDownload(auditChecksArtifact)
	publishDownload = slices.Concat(artifactDownload(auditModelArtifact), artifactDownload(auditToolsArtifact))
	// secondListing is a download step that lists the run's artifacts again,
	// so that what it downloads is no longer what the check accepted.
	secondListing = command(`actions/runs/`, "a second listing of the run's artifacts (actions/runs/...), want the ID and digest from ${RUNNER_TEMP}/artifact.json, the checked listing's")

	// The attestation step's order: the digest read as a string alone and
	// refused unless it is exactly "" or one sha256 digest (the step trusts no
	// earlier step's read, review round 2, G3), the tag's shape whatever the
	// digest, then an empty digest skipped with a fixed notice (the run pulled
	// no image), then the digest's shape, and only then the verification.
	digestRead = command(`(?m)^[ \t]*if ! digest="\$\(jq -er '\.image_digest \| select\(type == "string"\) \| select\(\. == "" or test\("\^sha256:\[0-9a-f\]\{64\}\\\\z"\)\)' "\$\{RUNNER_TEMP\}/result\.json"\)"`+refusalBranch,
		`string-and-shape read of the digest: if ! digest="$(jq -er '.image_digest | select(type == "string") | select(. == "" or test("^sha256:[0-9a-f]{64}\\z"))' ...)"; then, `+
			`echo "::error ...", exit 1 and fi, each on a line of its own`)
	// latestTag is the checks job's lookup of the latest release's tag.
	latestTag = command(`releases/latest`, "the latest release's tag (releases/latest)")
	// imageLine names the image the attestation step verifies: this
	// repository's own, on a line of its own.
	imageLine = command(`(?m)^[ \t]*image="ghcr\.io/\$\{GITHUB_REPOSITORY,,\}"$`,
		`image="ghcr.io/${GITHUB_REPOSITORY,,}", this repository's image, on a line of its own`)
	tagShape = command(`(?m)^[ \t]*if \[\[ ! "\$\{tag\}" =~ \^v\[0-9\]\+\\\.\[0-9\]\+\\\.\[0-9\]\+\$ \]\]`+refusalBranch,
		`the tag's shape check: if [[ ! "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then, echo "::error ...", exit 1 and fi, each on a line of its own`)
	emptyDigest = command(`(?m)^[ \t]*if \[ -z "\$\{digest\}" \]; then\n[ \t]+echo "image not pulled[^"\n]*"\n[ \t]+exit 0\n[ \t]*fi$`,
		`the empty digest's branch: if [ -z "${digest}" ]; then, echo "image not pulled: ...", exit 0 and fi, each on a line of its own`)
	digestShape = command(`(?m)^[ \t]*if \[\[ ! "\$\{digest\}" =~ \^sha256:\[0-9a-f\]\{64\}\$ \]\]`+refusalBranch,
		`the digest's shape check: if [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]; then, echo "::error ...", exit 1 and fi, each on a line of its own`)
	verify = command(verifyPattern(), `gh attestation verify "oci://${image}@${digest}" as one command, each line but the last ending in \: --repo "${GITHUB_REPOSITORY}", `+
		`--signer-workflow "${GITHUB_REPOSITORY}/.github/workflows/release.yml", --source-ref "refs/tags/${tag}" and --deny-self-hosted-runners last, `+
		`alone or as if ! ... --deny-self-hosted-runners > /dev/null; then, echo "::error ...", exit 1 and fi, each on a line of its own`)
)

// refusalBranch is the rest of a guard's if, from its condition's ; then:
// an echo "::error ..." line, an exit 1 line and a fi line, each whole (review
// round 5, L1). A branch whose exit 1 is dropped or turned into exit 0, or
// whose lines are run together, matches no more.
const refusalBranch = `; then\n[ \t]+echo "::error [^"\n]*"\n[ \t]+exit 1\n[ \t]*fi$`

// verifyPattern matches the attestation step's verification as one contiguous
// command (review round 4, M1): its first line through every flag's line, each
// ending in a \ continuation, to --deny-self-hosted-runners, which ends its
// line, either as the command alone (set -e fails the step) or as the
// condition of an if ! ... > /dev/null with its refusalBranch (review round 5,
// L1). A flag cut off by a ;, a dropped \ or a comment is then no part of it,
// and the command matches no more.
func verifyPattern() string {
	const next = ` \\\n[ \t]+`

	body := `gh attestation verify "oci://\$\{image\}@\$\{digest\}"` +
		next + `--repo "\$\{GITHUB_REPOSITORY\}"` +
		next + `--signer-workflow "\$\{GITHUB_REPOSITORY\}/\.github/workflows/release\.yml"` +
		next + `--source-ref "refs/tags/\$\{tag\}"` +
		next + `--deny-self-hosted-runners`

	return `(?m)^[ \t]*(?:if ! ` + body + ` > /dev/null` + refusalBranch + `|` + body + `$)`
}

// guard returns the pattern of a whole-line guard: the if whose condition is
// cond, verbatim, and its refusalBranch.
func guard(cond string) string {
	return `(?m)^[ \t]*` + regexp.QuoteMeta("if "+cond) + refusalBranch
}

// artifactDownload returns the commands of one artifact's download, in the
// order its step runs them (review round 1 of PR 5b, findings A4 and R3; issue
// #1044, decision B0a): the artifact's own ID and digest read by its name from
// the array the artifacts subcommand wrote to artifact.json, both before the
// shape guard (review round 6), so no value of another shape reaches gh api,
// sha256sum or unzip; the zip of exactly that ID; its digest checked on a
// line of its own (review round 4, M1: at the end of another command's line
// it would be part of that command's conditions) before unzip reads it; and
// one file in it. Each names the artifact, so a job that downloads two holds
// each download whole.
func artifactDownload(name string) []auditCommand {
	read := func(field, what string) auditCommand {
		text := `jq -er '.[] | select(.name == "` + name + `") | .` + field + `' "${artifact}"`

		return command(regexp.QuoteMeta(field+`="$(`+text+`)"`), field+`="$(`+text+`)", the `+what+` from artifact.json`)
	}

	zip := `${RUNNER_TEMP}/` + name + `.zip`
	dir := `${RUNNER_TEMP}/` + name

	return []auditCommand{
		read("id", "ID"),
		read("digest", "digest"),
		command(`(?m)^[ \t]*if \[\[ ! "\$\{id\}" =~ \^\[0-9\]\+\$ \]\] \|\| \[\[ ! "\$\{digest\}" =~ \^sha256:\[0-9a-f\]\{64\}\$ \]\]; then\n`+
			`[ \t]+echo "::error [^"\n]*::`+regexp.QuoteMeta(name)+` has no artifact ID and SHA-256 digest[^"\n]*"\n[ \t]+exit 1\n[ \t]*fi$`,
			`the shape guard of the artifact's ID and digest, `+name+`'s: if [[ ! "${id}" =~ ^[0-9]+$ ]] || [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]; then, `+
				`echo "::error ...::`+name+` has no artifact ID and SHA-256 digest...", exit 1 and fi, each on a line of its own`),
		command(regexp.QuoteMeta(`gh api "repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip" > "`+zip+`"`),
			`gh api "repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip" > "`+zip+`", the checked artifact's zip`),
		command(wholeLine(`echo "${digest#sha256:}  `+zip+`" | /usr/bin/gnusha256sum --check --strict -`),
			`/usr/bin/gnusha256sum --check --strict of the zip against the checked digest (`+zip+`), on a line of its own`),
		command(wholeLine(`/usr/bin/gnumkdir "`+dir+`"`), `/usr/bin/gnumkdir "`+dir+`", on a line of its own`),
		command(regexp.QuoteMeta(`unzip -q "`+zip+`" -d "`+dir+`"`), `unzip -q of the checked zip into "`+dir+`"`),
		command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "$(/usr/bin/gnuls -A "`+dir+`")" != `+name+`.age ]`)+refusalBranch,
			`the single-file check (ls -A) of the unzipped ciphertext: if [ "$(/usr/bin/gnuls -A "`+dir+`")" != `+name+`.age ]; then, echo "::error ...", exit 1 and fi, each on a line of its own`),
	}
}

// wholeLine returns the pattern of text, verbatim, as a line of its own.
func wholeLine(text string) string {
	return `(?m)^[ \t]*` + regexp.QuoteMeta(text) + `$`
}

// auditContainerFlags are the flags every container the checks job starts is
// created with (PR 5c): a read-only root filesystem, no network, no
// capability and no new privilege.
const auditContainerFlags = "docker create --read-only --network none --cap-drop ALL --security-opt no-new-privileges"

// auditFuzzTmpfs is the one tmpfs of the workflow, row 14's: the size, mode
// and flags its go test needs, and nothing else writable in its container.
const auditFuzzTmpfs = "--tmpfs /scratch:rw,exec,nosuid,size=4g,mode=1777"

// Rows 3 and 5's exit codes (round G of PR 5c), as the pinned tools' sources
// write them: a branch that reads a tool's error as a finding records a check
// that ran when none did, and one that reads a finding as an error loses what
// the tool found.
var (
	// govulncheck exits 0 with -format json whatever it finds (only its text
	// mode exits 3), so each of its branches reads every non-zero exit as the
	// tool that failed, and no branch excuses another exit.
	govulncheckFailed = command(wholeLine(`elif [ "${rc}" -ne 0 ]; then`),
		`elif [ "${rc}" -ne 0 ]; then, on a line of its own: govulncheck -format json exits 0 whatever it finds, so every non-zero exit is the tool that failed (PRD #175 milestone 2, ADR 0040)`)
	govulncheckExcuse = command(`(?m)^[ \t]*elif \[ "\$\{rc\}" -ne 0 \] &&`,
		`a govulncheck branch that excuses a non-zero exit: govulncheck -format json exits 0 whatever it finds (3 is its text mode's), so no exit but 0 is a finding (PRD #175 milestone 2, ADR 0040)`)

	// Issue #944: govulncheck loads the module with go/packages, whose x/tools
	// probes the go on PATH with a GO111MODULE=off go list that switches no
	// toolchain, so the runner image's older Go answered and go.mod's standard
	// library failed to type-check. The install step puts the toolchain go.mod's
	// go line fetched first on PATH, after the govulncheck install (a go install
	// pkg@version looks up its module's deprecation through the proxy), and
	// every later go command of the job switches nothing.
	govulncheckInstall = command(regexp.QuoteMeta(`go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}"`),
		`go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}": the pinned govulncheck, installed before the job's GOTOOLCHAIN=local and PATH hold (issue #944)`)
	goRootRead = command(wholeLine(`goroot="$(GOTOOLCHAIN="go${gomod_go}" go env GOROOT)"`),
		`goroot="$(GOTOOLCHAIN="go${gomod_go}" go env GOROOT)", on a line of its own: the GOROOT of go.mod's Go, never of the runner image's own Go nor of a version written out (issue #944)`)
	goRootGuard = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "$(GOTOOLCHAIN=local "${goroot}/bin/go" env GOVERSION)" != "go${gomod_go}" ]`),
		`if [ "$(GOTOOLCHAIN=local "${goroot}/bin/go" env GOVERSION)" != "go${gomod_go}" ]`,
		`::error title=Audit checks::the go on PATH is not go.mod's go${gomod_go}: see runbook step 11`)
	goRootPath = command(wholeLine(`echo "${goroot}/bin" >> "${GITHUB_PATH}"`),
		`echo "${goroot}/bin" >> "${GITHUB_PATH}", on a line of its own: go.mod's Go first on PATH for every later step, so go/packages' GO111MODULE=off probe reads it (issue #944)`)
	goToolchainLocal = command(wholeLine(`echo "GOTOOLCHAIN=local" >> "${GITHUB_ENV}"`),
		`echo "GOTOOLCHAIN=local" >> "${GITHUB_ENV}", on a line of its own: no later go command of the job switches to another Go (issue #944)`)

	// The self-test (issue #944): the source scan's exact command, run once in
	// the module-download step, so a govulncheck that cannot load the module
	// with go.mod's Go fails the run with a message of its own.
	selfTest = command(wholeLine(`GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 8m govulncheck -format json ./... > /dev/null 2> "${RUNNER_TEMP}/results/govulncheck/selftest.stderr" || rc=$?`),
		`GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 8m govulncheck -format json ./... > /dev/null 2> "${RUNNER_TEMP}/results/govulncheck/selftest.stderr" || rc=$?, on a line of its own: `+
			`the source scan's exact command and its own 8 minutes (row 3), no -scan package or -scan module, its findings to /dev/null and its stderr in the results directory (issue #944)`)
	selfTestScan = command(`(?m)^[^\n#]*govulncheck [^\n]*-scan[ =]`,
		`govulncheck with -scan in the module-download step: the self-test runs the source scan's exact command, which reads the module's symbols (issue #944)`)
	selfTestBranch = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "${rc}" -ne 0 ]`),
		`if [ "${rc}" -ne 0 ]`,
		`::error title=Audit checks::govulncheck could not load the checkout's packages with go.mod's Go: see runbook step 11`)
	goModMinor = command(wholeLine(`gomod_minor="$(printf '%s\n' "${gomod_go}" | /usr/bin/gnucut -d. -f1,2)"`),
		`gomod_minor="$(printf '%s\n' "${gomod_go}" | /usr/bin/gnucut -d. -f1,2)", on a line of its own: go.mod's language version, which the release tags end with (issue #944)`)
	releaseTagsProbe = command(wholeLine(`tags="$(GO111MODULE=off go list -e -f '{{context.ReleaseTags}}' -- unsafe)"`),
		`tags="$(GO111MODULE=off go list -e -f '{{context.ReleaseTags}}' -- unsafe)", on a line of its own: the probe go/packages makes, which switches no toolchain (issue #944)`)
	releaseTagsGuard = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "${tags##* }" != "go${gomod_minor}]" ]`),
		`if [ "${tags##* }" != "go${gomod_minor}]" ]`,
		`::error title=Audit checks::the GO111MODULE=off probe reports another Go than go.mod's go${gomod_minor}: see runbook step 11`)
	// gitleaks exits 1 both on a leak and on an error unless told otherwise, so
	// its run is told --exit-code 2 and only 2 is a finding.
	gitleaksExitCode = command(`(?m)^[ \t]*/usr/bin/gnutimeout \S+ gitleaks git [^\n]* --exit-code 2 [^\n]*$`,
		`gitleaks git ... --exit-code 2: its default leak exit, 1, is its error exit too, so an error that wrote no report would read as clean (PRD #175 milestone 2, ADR 0040)`)
	gitleaksFailed = command(wholeLine(`elif [ "${rc}" -ne 0 ] && [ "${rc}" -ne 2 ]; then`),
		`elif [ "${rc}" -ne 0 ] && [ "${rc}" -ne 2 ]; then, on a line of its own: run with --exit-code 2, gitleaks exits 2 on a leak and every other non-zero exit is the tool that failed (PRD #175 milestone 2, ADR 0040)`)
	// zizmor exits 11 to 14 by the highest finding's severity and 1 on an error.
	zizmorFailed = command(wholeLine(`elif [ "${rc}" -ne 0 ] && { [ "${rc}" -lt 11 ] || [ "${rc}" -gt 14 ]; }; then`),
		`elif [ "${rc}" -ne 0 ] && { [ "${rc}" -lt 11 ] || [ "${rc}" -gt 14 ]; }; then, on a line of its own: zizmor exits 11 to 14 by its highest finding's severity and 1 on an error, which is the tool that failed (PRD #175 milestone 2, ADR 0040)`)
)

// The checks job's rows 6 to 15 (PR 5c): the commands their steps must hold.
var (
	// Row 6: scorecard's report goes to the results directory alone, and the
	// CLI publishes nothing.
	scorecardOut = command(wholeLine(`out="${results}/scorecard"`), `out="${results}/scorecard", scorecard's folder of the results directory`)
	scorecardRun = command(`(?m)^[ \t]*/usr/bin/gnutimeout 15m scorecard --repo "github\.com/\$\{GH_REPO\}" [^\n]*> "\$\{out\}/scorecard\.json" 2> "\$\{out\}/scorecard\.stderr"`,
		`/usr/bin/gnutimeout 15m scorecard --repo "github.com/${GH_REPO}" ... > "${out}/scorecard.json" 2> "${out}/scorecard.stderr": its report in the results directory, never on the public log`)
	scorecardPublish = command(`(?:^|[\s;&|(])scorecard\s[^\n]*--publish`, "scorecard --publish, which sends the result where the run keeps nothing: the report stays in the results directory")

	// Row 7: the recorded tag, read and its shape refused before it reaches a
	// command line.
	tagRead = command(wholeLine(`tag="$(sed -n 's/^release_tag=//p' "${results}/target.txt")"`),
		`tag="$(sed -n 's/^release_tag=//p' "${results}/target.txt")", the tag row 1 recorded`)

	// Rows 8, 11 and 13: the image digest row 7 recorded, its shape refused
	// before it reaches a docker command.
	recordedDigest = command(wholeLine(`digest="$(/usr/bin/gnucat "${results}/release-integrity/image-digest.txt")"`),
		`digest="$(/usr/bin/gnucat "${results}/release-integrity/image-digest.txt")", the image digest the release's verification recorded`)
	imageDigestShape = command(guard(`[[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]`),
		`the recorded image digest's shape guard: if [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]; then, echo "::error ...", exit 1 and fi, each on a line of its own`)
	anonymousConfig = command(wholeLine(`export DOCKER_CONFIG="${RUNNER_TEMP}/docker-anonymous"`),
		`export DOCKER_CONFIG="${RUNNER_TEMP}/docker-anonymous", an empty Docker configuration: the image is pulled anonymously`)
	imagePull    = command(regexp.QuoteMeta(`docker pull --platform linux/amd64 "${image}@${digest}"`), `docker pull --platform linux/amd64 "${image}@${digest}", the image by its recorded digest`)
	imageInspect = command(regexp.QuoteMeta(`docker image inspect "${image}@${digest}"`), `docker image inspect "${image}@${digest}", the pulled image by its recorded digest`)

	// Row 9: govulncheck is no go command, so its offline settings are its own.
	binaryGovulncheck = command(regexp.QuoteMeta(`GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 5m govulncheck -mode=binary `),
		"GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 5m govulncheck -mode=binary: the binary scan runs offline")

	// Row 7 (review round D of PR 5c): checksums.txt is the release's, so
	// only its well-formed lines reach sha256sum.
	// The filtered list is the results directory's (round E), so neither the
	// release's own listing nor its attestation loop ever sees it.
	checksumFilter = command(wholeLine(`/usr/bin/gnutimeout 1m grep -E '^[0-9a-f]{64}  [A-Za-z0-9._+-]+$' "${rel}/checksums.txt" > "${out}/checksums.filtered" 2> "${out}/checksums-filter.stderr" || rc=$?`),
		`/usr/bin/gnutimeout 1m grep -E '^[0-9a-f]{64}  [A-Za-z0-9._+-]+$' "${rel}/checksums.txt" > "${out}/checksums.filtered" ... || rc=$?, on a line of its own: `+
			`only checksums.txt's well-formed lines reach sha256sum, never a /dev/zero it lists, and the filtered list is the results directory's, never the release's`)
	checksumFiltered = command(regexp.QuoteMeta(`/usr/bin/gnutimeout 5m /usr/bin/gnusha256sum --check --strict "${out}/checksums.filtered")`),
		`/usr/bin/gnutimeout 5m /usr/bin/gnusha256sum --check --strict "${out}/checksums.filtered": the release's files against checksums.txt's filtered lines alone`)

	// Row 9: each archive's member streamed through a size cap.
	unpackTar = command(wholeLine(`*.tar.gz) /usr/bin/gnutimeout 2m tar -xOzf "${archive}" shift2eu 2> "${out}/${name}.unpack.stderr" | /usr/bin/gnuhead -c 134217728 > "${dir}/shift2eu" || rc=$? ;;`),
		`*.tar.gz) /usr/bin/gnutimeout 2m tar -xOzf "${archive}" shift2eu ... | /usr/bin/gnuhead -c 134217728 > "${dir}/shift2eu" || rc=$? ;;: the member alone, through the 128 MiB size cap`)
	unpackZip = command(wholeLine(`*.zip) /usr/bin/gnutimeout 2m unzip -p "${archive}" shift2eu.exe 2> "${out}/${name}.unpack.stderr" | /usr/bin/gnuhead -c 134217728 > "${dir}/shift2eu.exe" || rc=$? ;;`),
		`*.zip) /usr/bin/gnutimeout 2m unzip -p "${archive}" shift2eu.exe ... | /usr/bin/gnuhead -c 134217728 > "${dir}/shift2eu.exe" || rc=$? ;;: the member alone, through the 128 MiB size cap`)

	// Row 10: trivy scans offline, from the database row 2 downloaded: no
	// database, Java database, check bundle or version download, no telemetry.
	// --skip-check-update is trivy image's alone: trivy sbom rejects it at the
	// pinned release, so the image scan passes it after the shared flags (issue
	// #658).
	trivyScans = append(trivyFlags("--skip-db-update", "--skip-java-db-update", "--offline-scan", "--skip-version-check", "--disable-telemetry"),
		command(regexp.QuoteMeta(`trivy image "${offline[@]}" --skip-check-update `), `trivy image "${offline[@]}" --skip-check-update, the image scan with the offline flags and no check bundle download`),
		command(regexp.QuoteMeta(`trivy sbom "${offline[@]}" `), `trivy sbom "${offline[@]}", the SBOM scan with the offline flags`))

	// Row 11: the version command, in a container with the four flags and
	// row 13's limits, created under a timeout; the image's filesystem listed
	// with tar's own warnings in the results directory, never on the log.
	runtimeCreate = command(wholeLine(`cid="$(/usr/bin/gnutimeout 2m `+auditContainerFlags+` --memory 512m --pids-limit 64 "${image}@${digest}" version)" || rc=$?`),
		`cid="$(/usr/bin/gnutimeout 2m `+auditContainerFlags+` --memory 512m --pids-limit 64 "${image}@${digest}" version)" || rc=$?, on a line of its own: `+
			`the image's container read-only, with no network, no capability, no new privilege, its memory (--memory) and pid (--pids-limit) limits, and a create that cannot hang`)
	runtimeListing = command(regexp.QuoteMeta(`| tar -tvf - > "${out}/filesystem.txt" 2> "${out}/filesystem.stderr" || rc=$?`),
		`| tar -tvf - > "${out}/filesystem.txt" 2> "${out}/filesystem.stderr": tar's warnings name the image's entries, so they go to filesystem.stderr, never to the public log`)

	// Row 13: the inputs reach the image by docker cp into a staging container
	// that is never started, which docker commit turns into the image each
	// run's container starts from (ADR 0040); each run's container has the
	// four flags and its limits.
	hostileCorpus = command(regexp.QuoteMeta(`/usr/bin/gnucp -P .github/security-audit/testdata/hostile-inventories/*.json "${stage}/"`),
		`/usr/bin/gnucp -P .github/security-audit/testdata/hostile-inventories/*.json "${stage}/": a link the corpus holds is copied as a link, never followed on the runner`)
	hostileCopy   = command(regexp.QuoteMeta(`docker cp "${stage}" "${staging}:/work/"`), `docker cp "${stage}" "${staging}:/work/", the inputs copied into the staging container`)
	hostileCommit = command(regexp.QuoteMeta(`docker commit "${staging}" "audit-hostile:${GITHUB_RUN_ID}"`), `docker commit "${staging}" "audit-hostile:${GITHUB_RUN_ID}", the image the runs start from`)
	hostileCreate = command(regexp.QuoteMeta(`cid="$(/usr/bin/gnutimeout 2m `+auditContainerFlags+` --memory 512m --pids-limit 64 "audit-hostile:${GITHUB_RUN_ID}" assess `),
		`cid="$(/usr/bin/gnutimeout 2m `+auditContainerFlags+` --memory 512m --pids-limit 64 "audit-hostile:${GITHUB_RUN_ID}" assess ...: each run read-only, with no network, no capability, no new privilege and its limits`)
	// hostileFormats is the loop every file of the corpus is run in, each format
	// the CLI reports: the PDF beside Markdown and JSON, over the whole corpus
	// and the files the step generates beside it (PRD #584 milestone 2, ADR 0040
	// row 13). The loop's budget and its limits lines are unchanged: a third
	// format is one more part of the check, not another step.
	hostileFormats = command(wholeLine(`for format in markdown json pdf; do`),
		`for format in markdown json pdf; do, on a line of its own: every hostile file is run in every format the CLI reports, the PDF included, and the run's budget and limits lines are the same for all three (PRD #584 milestone 2, ADR 0040)`)
	// hostileFindingCandidate is row 13's limits line for a run its own timeout
	// ended, held whole (review round L of PR 5c, K6): a run that hangs on a
	// hostile file is a finding candidate, never a run that merely did not finish.
	hostileFindingCandidate = command(wholeLine(`echo "hostile-inventories: ${run} timed out after 60 seconds, a finding candidate of the run" >> "${results}/limits.txt"`),
		`echo "hostile-inventories: ${run} timed out after 60 seconds, a finding candidate of the run" >> "${results}/limits.txt", on a line of its own: `+
			`a run its own timeout ended is a finding candidate of the run, which the skill weighs, never a part that merely did not finish (PRD #175 milestone 2, ADR 0040)`)

	// Row 14: the Go image by digest, each target's shape refused before it
	// reaches the container, and the container with the four flags, its one
	// tmpfs and the step's offline settings.
	goImage       = command(wholeLine(`image="golang:${GO_IMAGE}"`), `image="golang:${GO_IMAGE}", the Go image the step's env: pins by digest`)
	fuzzDiscovery = command(regexp.QuoteMeta(`grep -oE '^func Fuzz[A-Z0-9_][A-Za-z0-9_]*\(f \*testing\.F\)' "${file}"`),
		`grep -oE '^func Fuzz[A-Z0-9_][A-Za-z0-9_]*\(f \*testing\.F\)' "${file}": the Fuzz targets by their signature alone, never a helper such as Fuzzy`)
	// fuzzShape records a target of another shape and goes on (review round D
	// of PR 5c, G): its branch is held whole, continue included. Since round K
	// (B2) it records a limits line, never a not-run line: one target skipped is
	// a part of the check, and unexpected-target is no why id.
	fuzzShape = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [[ ! "${name}" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! "${pkg}" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ "${pkg}" == *..* ]]; then`)+
		`\n[ \t]+`+regexp.QuoteMeta(`echo "fuzzing: a target of an unexpected shape was not run" >> "${results}/limits.txt"`)+`\n[ \t]+continue\n[ \t]*fi$`,
		`the fuzz target's shape guard: if [[ ! "${name}" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! "${pkg}" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ "${pkg}" == *..* ]]; then, `+
			`echo "fuzzing: a target of an unexpected shape was not run" >> "${results}/limits.txt", continue and fi, each on a line of its own: a target of another shape is a limits line `+
			`of the check, never the check not run, and ends neither the step nor the run's report (PRD #175 milestone 2, ADR 0040)`)
	// fuzzCreate holds the fuzz container's create whole, through its last
	// line (review round D of PR 5c, B1): a flag added after the pinned ones
	// would override them.
	fuzzCreate = command(fuzzCreatePattern(),
		`the fuzz container's create, whole and each line exactly: cid="$(/usr/bin/gnutimeout 2m `+auditContainerFlags+` --memory 10g --pids-limit 512 --user 65534:65534 \, `+
			auditFuzzTmpfs+` \, its --env lines, "audit-fuzz:${GITHUB_RUN_ID}" \ and its sh -c command, closed by )" || rc=$?: read-only, with no network, no capability, no new privilege, `+
			`its memory (--memory) and pid (--pids-limit) limits, as nobody, no flag past the pinned ones, and a create that cannot hang`)
	fuzzTmpfs = command(`(?m)`+regexp.QuoteMeta(`--user 65534:65534 \`)+`\n[ \t]+`+regexp.QuoteMeta(auditFuzzTmpfs+` \`)+`$`,
		auditFuzzTmpfs+` \, exactly, on the line after --user 65534:65534 \: the fuzz container's one writable path`)
	fuzzEnv = command(`(?m)`+regexp.QuoteMeta(auditFuzzTmpfs+` \`)+`\n[ \t]+`+regexp.QuoteMeta(`--env GOFLAGS --env GOPROXY `),
		"--env GOFLAGS --env GOPROXY on the line after the tmpfs: the step's GOFLAGS=-mod=readonly and GOPROXY=off handed to go test in the container")
	// Row 14's shared budget (issue #1016): the inline planner, called with the
	// run number on the targets of the expected shape, the target loop reading
	// its plan, every target the rotation leaves out a limits line, the time
	// gate before each target, and the target's fuzzing and start timeout
	// taken from its planned seconds.
	fuzzTime = command(regexp.QuoteMeta(`-fuzztime "${FUZZ_TIME}" `),
		`-fuzztime "${FUZZ_TIME}", each target's planned share of the 25-minute budget (issue #1016)`)
	fuzzPlanDef = command(wholeLine(`fuzz_plan() {`),
		`fuzz_plan() {, on a line of its own: the planner of the shared budget, inline, since ADR 0040 runs no code from the audited tree on the runner (issue #1016)`)
	// The call passes the run number with :- (round 2): under set -u an unset
	// variable would end the step before fuzz_plan refuses it and the step
	// writes its limits line.
	fuzzPlanCall = command(wholeLine(`fuzz_plan "${GITHUB_RUN_NUMBER:-}" < "${out}/shaped.txt" > "${out}/plan.txt" 2> "${out}/plan.stderr" || rc=$?`),
		`fuzz_plan "${GITHUB_RUN_NUMBER:-}" < "${out}/shaped.txt" > "${out}/plan.txt" 2> "${out}/plan.stderr" || rc=$?, on a line of its own: the plan of the targets of the expected shape, rotated by the run number, `+
			`which :- passes empty when unset, for fuzz_plan to refuse rather than set -u to end the step (issue #1016)`)
	fuzzPlanLoop = command(wholeLine(`done < "${out}/plan.txt"`),
		`done < "${out}/plan.txt", on a line of its own: the target loop runs the plan, never the targets as discovered (issue #1016)`)
	// The plan loop's guard (round 2 of issue #1016, the auditor's L2): bash
	// arithmetic evaluates a variable's text as an expression, so each plan
	// line's words are checked where they are used, before the time gate adds
	// secs: an action other than run or skip, and a run line whose seconds are
	// not 1 to 5 digits with no leading zero or whose target fails the shape
	// guard, is a limits line and continue.
	fuzzPlanAction = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "${action}" != "run" ] && [ "${action}" != "skip" ]; then`)+
		`\n[ \t]+`+regexp.QuoteMeta(`echo "fuzzing: a plan line of an unexpected action was not run" >> "${results}/limits.txt"`)+`\n[ \t]+continue\n[ \t]*fi$`,
		`the plan loop's action guard: if [ "${action}" != "run" ] && [ "${action}" != "skip" ]; then, echo "fuzzing: a plan line of an unexpected action was not run" >> "${results}/limits.txt", continue and fi, `+
			`each on a line of its own, at the head of the loop: a plan line of another action is a limits line, never one that reaches the time gate (issue #1016)`)
	fuzzPlanSecs = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [[ ! "${secs}" =~ ^[0-9]{1,5}$ ]] || [[ "${secs}" == 0* ]] || [[ ! "${name}" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! "${pkg}" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ "${pkg}" == *..* ]]; then`)+
		`\n[ \t]+`+regexp.QuoteMeta(`echo "fuzzing: a plan line of an unexpected shape was not run" >> "${results}/limits.txt"`)+`\n[ \t]+continue\n[ \t]*fi$`,
		`the plan loop's seconds and shape guard: if [[ ! "${secs}" =~ ^[0-9]{1,5}$ ]] || [[ "${secs}" == 0* ]] || [[ ! "${name}" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! "${pkg}" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ "${pkg}" == *..* ]]; then, `+
			`echo "fuzzing: a plan line of an unexpected shape was not run" >> "${results}/limits.txt", continue and fi, each on a line of its own, before the time gate: `+
			`bash arithmetic evaluates a variable's text as an expression, so the seconds are a whole number before the gate adds them (issue #1016)`)
	fuzzRotation = command(wholeLine(`echo "fuzzing: ${pkg} ${name} not run this run, left out by the rotation of the shared budget across more than five targets" >> "${results}/limits.txt"`),
		`echo "fuzzing: ${pkg} ${name} not run this run, left out by the rotation of the shared budget across more than five targets" >> "${results}/limits.txt", on a line of its own: every target the rotation leaves out is named in the limits (issue #1016)`)
	// The gate's branch sets gated_out=1 (round 6, the auditor's L2), so that a
	// run whose every target the gate stopped is recorded timed-out. Its
	// reserve is 480 seconds since round 8: the create (120), the start's
	// overhead past its fuzzing (120), the state's inspect (60), the kill
	// (60), the rm (60) and the image's removal after the loop (60).
	fuzzGate = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "$((SECONDS + 1 + secs + 480))" -ge 2640 ]; then`)+
		`\n[ \t]+gated_out=1\n[ \t]+`+regexp.QuoteMeta(`echo "fuzzing: the step's 45 minutes ran out before ${pkg} ${name}" >> "${results}/limits.txt"`)+`\n[ \t]+continue\n[ \t]*fi$`,
		`the target loop's time gate: if [ "$((SECONDS + 1 + secs + 480))" -ge 2640 ]; then, gated_out=1, echo "fuzzing: the step's 45 minutes ran out before ${pkg} ${name}" >> "${results}/limits.txt", continue and fi, `+
			`each on a line of its own: a target starts only when its fuzzing and the 480 seconds of its create, start overhead, inspect, kill, rm and the image's removal end by 2639 seconds, `+
			`61 under the step's 45 minutes, a margin for what no timeout counts, and a run the gate stopped every target of is recorded timed-out (issue #1016)`)
	// timeout -s KILL (round 6, the reviewer's finding): docker start has no
	// --sig-proxy flag, and with --attach and no TTY the CLI forwards
	// timeout's SIGTERM to the container's sh, which ignores it, so the CLI may
	// not end; SIGKILL ends the CLI at the deadline and the docker kill stops
	// the container. GNU timeout exits 137, not 124, when its SIGKILL ends the
	// command (coreutils 8.26 and later, round 7), and an OOM kill under
	// --memory exits 137 too, so the start's clock, t0="${SECONDS}" on the
	// line right before it, and the elapsed time taken on the line right after
	// it (round 9, the auditor's F5: a slow inspect cannot add to it), tell
	// them apart (fuzzStartTimeout).
	fuzzStart = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`t0="${SECONDS}"`)+`\n[ \t]*`+regexp.QuoteMeta(`/usr/bin/gnutimeout -s KILL "$((secs + 120))s" docker start --attach "${cid}" `)+`[^\n]* \|\| rc=\$\?`+
		`\n[ \t]*`+regexp.QuoteMeta(auditFuzzElapsed)+`$`,
		`t0="${SECONDS}", then on the next line /usr/bin/gnutimeout -s KILL "$((secs + 120))s" docker start --attach "${cid}" ... || rc=$?, then on the next line `+auditFuzzElapsed+`: `+
			`the target's run ends 120 seconds past its planned fuzzing, SIGKILL ends the CLI, which would forward a SIGTERM to the container's sh, `+
			`and the elapsed time, taken right after the start so a slow inspect cannot add to it, tells a timeout's 137 from an OOM kill's (issue #1016)`)
	// fuzzStartTimeout is the start's timeout branch (rounds 7 and 8): no OOM
	// kill, and rc 124, or rc 137 at or past the start's deadline, since GNU
	// timeout -s KILL exits 137 when it kills.
	fuzzStartTimeout = command(wholeLine(auditFuzzStartTimeout),
		auditFuzzStartTimeout+`, on a line of its own: GNU timeout -s KILL exits 137, not 124, when its SIGKILL ends the start, and an OOM kill exits 137 too, `+
			`so a 137 is the timeout only when the container's state was read, it started, and the elapsed time since t0, taken right after the start, reached the start's deadline, an OOM kill the container's state records is never one, `+
			`and the timeout's docker kill and limits line follow (issue #1016)`)
	fuzzGatedOut = command(wholeLine(`gated_out=0`),
		`gated_out=0, on a line of its own, before the target loop: the flag the time gate sets when it stops a target, so that a run the gate stopped every target of is recorded timed-out (issue #1016)`)
	// fuzzToolFailed, fuzzCreateGuard and fuzzPlanFailed are round 7's
	// records: a create that failed or a container that never started (round
	// 8, from its state) sets tool_failed=1,
	// so that a run with no target that ran is timed-out only when the gate
	// alone stopped them, and a failed plan empties the plan file, so that the
	// target loop runs no target of it.
	fuzzToolFailed = command(wholeLine(`tool_failed=0`),
		`tool_failed=0, on a line of its own, before the target loop: the flag a failed create or a container that never started sets, so that a run with no target that ran is recorded tool-failed, not timed-out, when a tool failed (issue #1016)`)
	fuzzCreateGuard = command(`(?m)^[ \t]*`+regexp.QuoteMeta(auditRCGuard)+`\n`+wholeLines(`tool_failed=1`, `continue`, `fi`)+`$`,
		`the failed create's guard, each on a line of its own: if [ "${rc}" -ne 0 ]; then, tool_failed=1, continue and fi: a target whose create failed never ran, `+
			`and the tool's failure makes the step's end record tool-failed rather than timed-out (issue #1016)`)
	fuzzPlanFailed = command(`(?m)^[ \t]*`+regexp.QuoteMeta(auditRCGuard)+`\n`+
		wholeLines(`echo "fuzzing: the plan of the shared budget failed with exit ${rc}, so no target was run" >> "${results}/limits.txt"`, `: > "${out}/plan.txt"`, `fi`)+`$`,
		`the failed plan's branch, each on a line of its own: if [ "${rc}" -ne 0 ]; then, echo "fuzzing: the plan of the shared budget failed with exit ${rc}, so no target was run" >> "${results}/limits.txt", `+
			`: > "${out}/plan.txt" and fi: a plan that failed empties the plan file, so the target loop runs no line the plan wrote before it failed and the limits line is true (issue #1016)`)

	// Row 15: each ruleset ID's shape refused before it reaches a URL, and
	// recorded, never the end of the step (review round I of PR 5c, L6): an ID
	// the API answers in another shape is that read not run, and the step goes
	// on to its other reads. Since round K (B2) the record is a limits line: one
	// read skipped is no check that did not run, and unexpected-ruleset is no why
	// id.
	rulesetShape = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [[ ! "${id}" =~ ^[0-9]+$ ]]; then`)+
		`\n[ \t]+`+regexp.QuoteMeta(`echo "supply-chain: a ruleset ID that is no number was not read" >> "${results}/limits.txt"`)+`\n[ \t]+continue\n[ \t]*fi$`,
		`the ruleset ID's shape guard: if [[ ! "${id}" =~ ^[0-9]+$ ]]; then, echo "supply-chain: a ruleset ID that is no number was not read" >> "${results}/limits.txt", continue and fi, `+
			`each on a line of its own: an ID of another shape is a limits line and never reaches a URL, and it ends neither the step nor the run's report (PRD #175 milestone 2, ADR 0040)`)
	// S2 (round K): read_api's budget records the reads it did not reach in
	// read-skipped.txt, never in read-refused.txt, and the step's end names that
	// list in the limits by its own cause: a read the budget ran out on is no
	// permission for the maintainer to chase.
	readAPIBudget = command(`(?m)^[ \t]*if \[ "\$\{SECONDS\}" -ge [0-9]+ \]; then\n`+
		wholeLines(`echo "${name}" >> "${out}/read-skipped.txt"`, `return 0`, `fi`)+`$`,
		`read_api's budget, each on a line of its own: if [ "${SECONDS}" -ge <seconds> ]; then, echo "${name}" >> "${out}/read-skipped.txt", return 0 and fi: `+
			`a read the budget ran out on goes to read-skipped.txt, never to read-refused.txt, since the API refused nothing (PRD #175 milestone 2, ADR 0040)`)
	readSkippedLimits = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ -s "${out}/read-skipped.txt" ]; then`)+
		`\n[ \t]+echo "supply-chain: [^"\n]*supply-chain/read-skipped\.txt[^"\n]*" >> "\$\{results\}/limits\.txt"\n[ \t]*fi$`,
		`the step's end naming the skipped reads, each on a line of its own: if [ -s "${out}/read-skipped.txt" ]; then, `+
			`echo "supply-chain: ... supply-chain/read-skipped.txt" >> "${results}/limits.txt" and fi: the reads the budget ran out on are a limits line of their own, `+
			`never read refused (PRD #175 milestone 2, ADR 0040)`)
	rulesetRead = command(regexp.QuoteMeta(`read_api "ruleset-${id}" "repos/${GH_REPO}/rulesets/${id}"`), `read_api "ruleset-${id}" "repos/${GH_REPO}/rulesets/${id}", the ruleset's read`)
	// The variables endpoints return each variable's value, which no read
	// keeps (review round D of PR 5c, D): read_api passes its third argument to
	// gh api as the jq filter, and each names read passes the one that keeps
	// the names alone.
	readAPIFilter = command(regexp.QuoteMeta(`local name="$1" endpoint="$2" filter="${3:-.}" rc=0`),
		`local name="$1" endpoint="$2" filter="${3:-.}" rc=0 in read_api: its third argument is the jq filter, "." when none is given`)
	readAPIJq = command(regexp.QuoteMeta(`/usr/bin/gnutimeout 2m gh api "${endpoint}" --jq "${filter}" > "${out}/api/${name}.json"`),
		`/usr/bin/gnutimeout 2m gh api "${endpoint}" --jq "${filter}" > "${out}/api/${name}.json" in read_api: every read through its filter`)
	// The secret names and the environment variable names are read with the
	// secrets reader's token, through read_names, never with the job's token
	// (issue #1000); the repository variable names stay on the job's token,
	// since the secrets reader holds no Variables read.
	namesReads = []auditCommand{
		namesRead(`read_api repository-variable-names "repos/${GH_REPO}/actions/variables" '[.variables[].name]'`),
		namesRead(readNamesCalls[0]),
		namesRead(readNamesCalls[1]),
		namesRead(readNamesCalls[2]),
	}
	// readNamesCalls are the step's read_names calls, each whole on its line:
	// the closed set, so no other read goes out with the secrets reader's
	// token (review round 2, D).
	readNamesCalls = []string{
		`read_names "environment-${env}-variable-names" "repos/${GH_REPO}/environments/${env}/variables" '[.variables[].name]'`,
		`read_names repository-secret-names "repos/${GH_REPO}/actions/secrets" '[.secrets[].name]'`,
		`read_names "environment-${env}-secret-names" "repos/${GH_REPO}/environments/${env}/secrets" '[.secrets[].name]'`,
	}
	// namesReadsRefused are the same reads with the job's token, which would
	// send them where the job's token can hold no permission (issue #1000).
	namesReadsRefused = []auditCommand{
		command(`(?m)^[ \t]*read_api repository-secret-names\b`,
			`read_api repository-secret-names: the secret names are read through read_names with the secrets reader's token, never the job's (issue #1000)`),
		command(`(?m)^[ \t]*read_api "environment-\$\{env\}-secret-names"`,
			`read_api "environment-${env}-secret-names": the environment secret names are read through read_names with the secrets reader's token, never the job's (issue #1000)`),
		command(`(?m)^[ \t]*read_api "environment-\$\{env\}-variable-names"`,
			`read_api "environment-${env}-variable-names": the environment variable names are read through read_names with the secrets reader's token, never the job's (issue #1000)`),
	}
	// readNamesGuard is read_names's fail-closed branch, the first lines of the
	// function: with no token from the secrets reader the read is recorded
	// refused and nothing is sent.
	readNamesGuard = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`read_names() {`)+`\n`+
		wholeLines(`if [ "${AUDIT_SECRETS_READER_OUTCOME}" != success ] || [ -z "${`+auditSecretsReaderTokenVar+`}" ]; then`,
			`echo "$1" >> "${out}/read-refused.txt"`, `return 0`, `fi`)+`$`,
		`read_names's guard, the function's first lines, each on a line of its own: read_names() {, if [ "${AUDIT_SECRETS_READER_OUTCOME}" != success ] || [ -z "${AUDIT_SECRETS_READER_TOKEN}" ]; then, `+
			`echo "$1" >> "${out}/read-refused.txt", return 0 and fi: with no token from the secrets reader nothing is sent and the read is not run (read refused) (issue #1000)`)
	// readNamesCall is read_names's one read, right after its guard and last
	// in the function: read_api with the secrets reader's token for that call
	// alone.
	readNamesCall = command(`(?m)^[ \t]*fi\n`+wholeLines(`GH_TOKEN="${`+auditSecretsReaderTokenVar+`}" read_api "$@"`, `}`)+`$`,
		`GH_TOKEN="${AUDIT_SECRETS_READER_TOKEN}" read_api "$@" in read_names, whole on its line after the guard's fi and before the function's }: the names reads go out with the secrets reader's token alone (issue #1000)`)
	// readerNotMinted is the step's limits line for a token that was not
	// minted.
	readerNotMinted = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [ "${AUDIT_SECRETS_READER_OUTCOME}" != success ]; then`)+
		`\n[ \t]+echo "supply-chain: the secrets reader's token was not minted[^"\n]*not run \(read refused\)" >> "\$\{results\}/limits\.txt"\n[ \t]*fi$`,
		`the limits line for a secrets reader token that was not minted, each on a line of its own: if [ "${AUDIT_SECRETS_READER_OUTCOME}" != success ]; then, `+
			`echo "supply-chain: the secrets reader's token was not minted ...: not run (read refused)" >> "${results}/limits.txt" and fi (issue #1000)`)

	// agentCIPinRead reads the agent-ci commit ai-review.yml pins, by one
	// fixed shape (issue #1000).
	agentCIPinRead = command(wholeLine(`agent_ci_sha="$(sed -nE 's#^[[:space:]]*uses:[[:space:]]*timothymamo/agent-ci/\.github/workflows/ai-review\.yml@([0-9a-f]{40})[[:space:]]+\#[[:space:]]*v[0-9]+\.[0-9]+\.[0-9]+[[:space:]]*$#\1#p' .github/workflows/ai-review.yml)"`),
		`the agent-ci pin's read, whole on its line: agent_ci_sha="$(sed -nE '<the one pin shape>' .github/workflows/ai-review.yml)" (issue #1000)`)
	// agentCIRead fetches agent-ci's called workflow at that commit, decoded.
	agentCIRead = command(wholeLine(`read_api agent-ci-ai-review "repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${agent_ci_sha}" '.content | @base64d'`),
		`read_api agent-ci-ai-review "repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${agent_ci_sha}" '.content | @base64d', whole on its line: agent-ci's called workflow at the pinned commit, decoded through @base64d (issue #1000)`)
	// agentCIPinShape is the guard around that fetch: only a 40-hex commit
	// reaches the URL, and any other pin is a limits line.
	agentCIPinShape = command(`(?m)^[ \t]*`+regexp.QuoteMeta(`if [[ "${agent_ci_sha}" =~ ^[0-9a-f]{40}$ ]]; then`)+`\n`+
		wholeLines(`printf 'agent_ci_sha=%s\n' "${agent_ci_sha}" > "${out}/agent-ci.txt"`,
			`read_api agent-ci-ai-review "repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${agent_ci_sha}" '.content | @base64d'`,
			`else`)+
		`\n[ \t]+echo "supply-chain: [^"\n]*agent-ci's ai-review\.yml was not fetched" >> "\$\{results\}/limits\.txt"\n[ \t]*fi$`,
		`the agent-ci pin's shape guard, each on a line of its own: if [[ "${agent_ci_sha}" =~ ^[0-9a-f]{40}$ ]]; then, printf 'agent_ci_sha=%s\n' "${agent_ci_sha}" > "${out}/agent-ci.txt", `+
			`the read, else, echo "supply-chain: ... agent-ci's ai-review.yml was not fetched" >> "${results}/limits.txt" and fi: only a 40-hex commit reaches the URL (issue #1000)`)
	// anyCurl is a download in the supply-chain reads step, which reads
	// through gh api alone: a curl would need a checksum pin (issue #941).
	// It matches curl as a shell word, by a path or in quotes too (review
	// round 2, E).
	anyCurl = command(`(?m)(?:^|[\s;&|(/"'])curl(?:$|[\s;&|)"'])`, `curl: the supply-chain reads step reads through gh api alone, agent-ci's file included (issue #1000)`)
	// fuzzRecordScript is the recording step's whole script, line by line
	// (issue #1028): fuzzing tool-failed, with a limits line saying the fuzz
	// step did not finish, and nothing when the fuzz step already wrote a
	// fuzzing line, so not-run.txt names the check once. A step's outcome is
	// only success, failure, cancelled or skipped, so a timeout cannot be told
	// from a failure: the limits line names both, and the skip after an
	// earlier failure too. It creates the results directory, which an earlier
	// failure may have left unmade, and says that a target with an .exit file
	// ran, so a partial run's crash inputs still count.
	fuzzRecordScript = []string{
		`set -euo pipefail`,
		`results="${RUNNER_TEMP}/results"`,
		`/usr/bin/gnumkdir -p "${results}"`,
		`if grep -q '^fuzzing ' "${results}/not-run.txt" 2> /dev/null; then`,
		`  echo "finished"`,
		`  exit 0`,
		`fi`,
		`echo "fuzzing tool-failed" >> "${results}/not-run.txt"`,
		`echo "fuzzing: the fuzz step did not finish (it failed, ran past its 45 minutes or was skipped after an earlier step failed); a target with an .exit file under fuzzing/targets ran, and its crash inputs count" >> "${results}/limits.txt"`,
		`echo "finished"`,
	}
	// toolsEncryptScript is the checks job's tool outputs' encrypt step's whole
	// script, line by line (issue #1044, decision B0a): a tarball of exactly
	// the nine tool outputs the publish program binds a tool rule to, never
	// the rest of the results, encrypted to the publish key with the age the
	// install step checked, and the plaintext tarball removed. tar runs with
	// --ignore-failed-read: an output a run could not produce is a warning and
	// tar exits 0, so it refuses only the findings that need it (decision B7).
	// tar runs in a subshell inside ${results}, never with -C: bash expands
	// binary-vulnerabilities/*.json in its own working directory, so only
	// there does the glob name the binary scans (re-review B1).
	// toolsEncryptStep names that step; toolsArchiveInResults reads it again.
	toolsEncryptStep   = "Encrypt the tool outputs to the publish key"
	toolsEncryptScript = []string{
		`set -euo pipefail`,
		`results="${RUNNER_TEMP}/results"`,
		`(cd "${results}" && tar --ignore-failed-read -cf "${RUNNER_TEMP}/checks-publish.tar" \`,
		`  workflows/zizmor.json \`,
		`  workflows/actionlint.json \`,
		`  scorecard/scorecard.json \`,
		`  govulncheck/module.json \`,
		`  osv-scanner/scan.json \`,
		`  binary-vulnerabilities/*.json \`,
		`  image-scan/image.json \`,
		`  image-scan/sbom.json \`,
		`  gitleaks/history.json)`,
		`"${RUNNER_TEMP}/bin/age" --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/checks-publish.age" "${RUNNER_TEMP}/checks-publish.tar"`,
		`/usr/bin/gnurm -f "${RUNNER_TEMP}/checks-publish.tar"`,
	}
	// modelRunScript is the model step's whole script, line by line, its
	// comments included (issue #1077 part 2, ADR 0040): the run's own canary,
	// and the launcher by its root-owned path, which writes the result bytes
	// it checked to -result-out, and whose failure the step names in one
	// constant line.
	modelRunScript = []string{
		`set -euo pipefail`,
		`SHIFT2EU_AUDIT_CANARY="$(/usr/bin/gnuod -An -N32 -tx1 /dev/urandom | /usr/bin/gnutr -d ' \n')"`,
		`export SHIFT2EU_AUDIT_CANARY`,
		`# The launcher prints one line, a constant class: an expired or revoked token, the subscription's`,
		`# usage limit, a failed preflight or a managed-settings path read alike here, so the step names`,
		`# what the maintainer recovers from and names no secret and no finding.`,
		`if ! /srv/audit/tools/auditrun -claude-tarball "${RUNNER_TEMP}/claude-code/claude-code.tgz" -claude-integrity "${CLAUDE_CODE_PIN_INTEGRITY}" -result-out "${RUNNER_TEMP}/result.json"; then`,
		`  echo "::error title=Audit model::the audit did not run: see runbook step 10"`,
		`  exit 1`,
		`fi`,
	}
	// modelEncryptScript is the model job's encrypt step's whole script, line
	// by line (issue #1077 part 2, ADR 0040): the root-owned age encrypts the
	// launcher's checked bytes to the publish key, and nothing else runs.
	modelEncryptScript = []string{
		`set -euo pipefail`,
		`/srv/audit/tools/age --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/model-result.age" "${RUNNER_TEMP}/result.json"`,
		`echo "finished"`,
	}
	// toolsDecryptScript is the publish job's tool outputs' decrypt step's
	// whole script, line by line (issue #1044, decision B0a): the private key
	// on age's stdin; the archive's members listed and refused, before
	// anything is unpacked, when one is no regular file or names a path
	// outside the nine tool outputs and binary-vulnerabilities/<name>.json
	// (anchored, so no .. and no absolute path; auditor L2), each grep's
	// status kept so a grep error (2 or more) fails the step instead of
	// reading as no bad member (re-review N2), and the type leg a grep on the
	// listing itself, never piped through cut, whose error pipefail would
	// otherwise hand to the || as grep's "no bad member" (final review); the
	// tarball unpacked into ${RUNNER_TEMP}/tools, the directory -tools names,
	// with no owner or mode of the archive's kept; and the plaintext tarball
	// and both listings removed.
	toolsDecryptScript = []string{
		`set -euo pipefail`,
		`printf '%s\n' "${AUDIT_PUBLISH_PRIVATE_KEY}" | "${RUNNER_TEMP}/bin/age" --decrypt --identity - --output "${RUNNER_TEMP}/tools.tar" "${RUNNER_TEMP}/checks-publish/checks-publish.age"`,
		`tar -tvf "${RUNNER_TEMP}/tools.tar" > "${RUNNER_TEMP}/tools.types"`,
		`tar -tf "${RUNNER_TEMP}/tools.tar" > "${RUNNER_TEMP}/tools.names"`,
		`types=0`,
		`grep -v '^-' "${RUNNER_TEMP}/tools.types" > /dev/null || types=$?`,
		`[ "${types}" -le 1 ] || exit 1`,
		`names=0`,
		`grep -Ev '^(workflows/(zizmor|actionlint)\.json|scorecard/scorecard\.json|govulncheck/module\.json|osv-scanner/scan\.json|binary-vulnerabilities/[^/]+\.json|image-scan/(image|sbom)\.json|gitleaks/history\.json)$' "${RUNNER_TEMP}/tools.names" > /dev/null || names=$?`,
		`[ "${names}" -le 1 ] || exit 1`,
		`if [ "${types}" -eq 0 ] || [ "${names}" -eq 0 ]; then`,
		`  echo "::error title=Audit publish::the tool outputs hold an entry outside the nine tool outputs or one that is no regular file: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`/usr/bin/gnumkdir "${RUNNER_TEMP}/tools"`,
		`tar -C "${RUNNER_TEMP}/tools" --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/tools.tar"`,
		`/usr/bin/gnurm -f "${RUNNER_TEMP}/tools.tar" "${RUNNER_TEMP}/tools.types" "${RUNNER_TEMP}/tools.names"`,
	}
	// checksDecryptScript is the model job's checks' results decrypt step's
	// whole script, line by line (issue #1044's final review, ADR 0040): the
	// private key on age's stdin; the archive's members listed into files and
	// refused, before root unpacks anything, when one is no regular file or
	// directory, names a path outside results/ or holds a .. element, each
	// grep's status kept in its own variable so a grep error (2 or more) fails
	// the step instead of reading as no bad member, and no leg piped through
	// cut; the archive unpacked by root into /srv/audit/checks with no owner
	// or mode of its own and every write bit removed; and the plaintext
	// tarball and both listings removed.
	checksDecryptScript = []string{
		`set -euo pipefail`,
		`printf '%s\n' "${AUDIT_MODEL_PRIVATE_KEY}" | /srv/audit/tools/age --decrypt --identity - --output "${RUNNER_TEMP}/checks.tar" "${RUNNER_TEMP}/checks-result/checks-result.age"`,
		`# Listed into files first: a grep -q that stops reading early would end tar with SIGPIPE, which`,
		`# pipefail would read as no match.`,
		`tar -tvf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.types"`,
		`tar -tf "${RUNNER_TEMP}/checks.tar" > "${RUNNER_TEMP}/checks.names"`,
		`types=0`,
		`/usr/bin/grep -v '^[-d]' "${RUNNER_TEMP}/checks.types" > /dev/null || types=$?`,
		`[ "${types}" -le 1 ] || exit 1`,
		`paths=0`,
		`/usr/bin/grep -v '^results/' "${RUNNER_TEMP}/checks.names" > /dev/null || paths=$?`,
		`[ "${paths}" -le 1 ] || exit 1`,
		`parents=0`,
		`/usr/bin/grep -E '(^|/)\.\.(/|$)' "${RUNNER_TEMP}/checks.names" > /dev/null || parents=$?`,
		`[ "${parents}" -le 1 ] || exit 1`,
		`if [ "${types}" -eq 0 ] || [ "${paths}" -eq 0 ] || [ "${parents}" -eq 0 ]; then`,
		`  echo "::error title=Audit model::the checks' results hold an entry outside results/ or one that is no file or directory: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		auditRootInstallDir + `-m 0755 /srv/audit/checks`,
		auditSudo + `/usr/bin/tar -C /srv/audit/checks --no-same-owner --no-same-permissions -xf "${RUNNER_TEMP}/checks.tar"`,
		auditSudo + `/usr/bin/gnuchmod -R a-w,a+rX /srv/audit/checks`,
		`# The decrypted archive and its listings live in the audit directory alone.`,
		`/usr/bin/gnurm -f "${RUNNER_TEMP}/checks.tar" "${RUNNER_TEMP}/checks.types" "${RUNNER_TEMP}/checks.names"`,
		`echo "finished"`,
	}
	// wrapperBuildScript is the wrapper build step's whole script, line by line
	// (issue #1067's review, ADR 0040): the root-owned wrapper, the shell gate
	// and the job's tools are built and installed here, so no line the pin does
	// not hold may sit among them: a second gate build however spelt, a go
	// install or cp over the installed gate, another install source, a set +e,
	// or a function or alias shadowing grep before the gate binary's checks.
	// sudo, install, chmod, id and grep are called by their paths in /usr/bin,
	// never through the PATH the runner's tool cache is on; go stays
	// PATH-resolved, so its first lines record its GOROOT and version and fail
	// the step on a go that is not go.mod's go line, before any build (issue
	// #1071 part 1). The last lines record the tools' digest beside the bin
	// digest (issue #1071 part 2).
	wrapperBuildScript = []string{
		`set -euo pipefail`,
		auditGoRootRecord,
		auditGoVersionRecord,
		auditGoModRead,
		`echo "the Go that builds: ${go_version//[[:cntrl:]%]/?}, GOROOT ${goroot//[[:cntrl:]%]/?}"`,
		`if [ -z "${gomod_go}" ] || [ "${go_version}" != "go version go${gomod_go} linux/amd64" ]; then`,
		`  echo "::error title=Audit model::the Go that builds is not go.mod's go${gomod_go//[[:cntrl:]%]/?}: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-exec" ./ci/auditexec`,
		auditGateBuildExact,
		auditGateVersionExact,
		auditGateCGOExact,
		auditGatePathExact,
		`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/auditrun" ./ci/auditrun`,
		`GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/auditpublish" ./ci/auditpublish`,
		auditRootInstallDir + `-m 0755 /srv /srv/audit`,
		auditBinDirLines[0],
		auditBinDirLines[1],
		auditBinDirLines[2],
		auditBinDirLines[3],
		auditToolsDirLines[0],
		auditToolsDirLines[1],
		auditToolsDirLines[2],
		auditToolsDirLines[3],
		auditSudo + `/usr/bin/gnuinstall -d -o "$(/usr/bin/gnuid -u)" -g "$(/usr/bin/gnuid -g)" -m 0755 /srv/audit/work /srv/audit/work/tmp /srv/audit/cwd-preflight /srv/audit/cwd-audit /srv/audit/state`,
		auditSudo + `/usr/bin/gnuinstall -d -o "$(/usr/bin/gnuid -u)" -g "$(/usr/bin/gnuid -g)" -m 0700 /srv/audit/state/home /srv/audit/state/tmp /srv/audit/state/bin /srv/audit/state/out`,
		auditBinDigestAssign,
		auditBinDigestRecord,
		auditToolsDigestAssign,
		auditToolsDigestRecord,
	}
	// The eight other pre-hardening steps' whole scripts, line by line (issue
	// #1071 round 5, ADR 0040): with the five pins above and the hardening
	// step's, every step that runs while the runner's user can still sudo is
	// pinned, so no line its pin does not hold can sit in one, however it is
	// spelt (a glob or a quote-split name of the runner's file commands, a
	// write to a config file a later command reads, a copy over a file before
	// the line that installs or loads it). No line holds a version or a
	// digest: those reach the steps through env:, which Renovate bumps, so a
	// bump never touches a pin. The command allow list stays the second layer
	// on these eight (modelCommands); the GNU check's and the bubblewrap
	// steps' scripts are in auditgnucoreutils.go.
	modulesScript = []string{
		`set -euo pipefail`,
		`go mod download`,
	}
	claudeCodePinScript = []string{
		`set -euo pipefail`,
		`pin=.github/claude-code.yaml`,
		`version="$(/usr/bin/grep -E '^version: [0-9]+\.[0-9]+\.[0-9]+$' "${pin}" || true)"`,
		`integrity="$(/usr/bin/grep -E '^integrity: sha512-[A-Za-z0-9+/]{86}==$' "${pin}" || true)"`,
		`if [ "$(/usr/bin/grep -c '^version:' "${pin}")" != 1 ] || [ "$(/usr/bin/grep -c '^integrity:' "${pin}")" != 1 ] ||`,
		`  [ -z "${version}" ] || [ -z "${integrity}" ]; then`,
		`  echo "::error title=Claude Code pin::${pin} holds no single exact version: line and sha512 integrity: line"`,
		`  exit 1`,
		`fi`,
		`{`,
		`  printf 'version=%s\n' "${version#version: }"`,
		`  printf 'integrity=%s\n' "${integrity#integrity: }"`,
		`} >> "${GITHUB_OUTPUT}"`,
	}
	installToolsScript = []string{
		`set -euo pipefail`,
		`dl="${RUNNER_TEMP}/downloads"`,
		`/usr/bin/gnumkdir -p "${dl}"`,
		`curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 20 --max-time 120 -o "${dl}/bubblewrap.deb" "https://archive.ubuntu.com/ubuntu/pool/main/b/bubblewrap/bubblewrap_${BUBBLEWRAP_VERSION}_amd64.deb"`,
		`# Each download's checksum check names the tool whose pin it fails and the runbook step that`,
		`# puts it right, so a failed run says why: gnusha256sum's own line names no cause.`,
		`if ! echo "${BUBBLEWRAP_DEB_SHA256}  ${dl}/bubblewrap.deb" | /usr/bin/gnusha256sum --check --strict -; then`,
		`  echo "::error title=Audit model::bubblewrap's checksum differs from its pin: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 20 --max-time 120 -o "${dl}/socat.deb" "https://archive.ubuntu.com/ubuntu/pool/main/s/socat/socat_${SOCAT_VERSION}_amd64.deb"`,
		`if ! echo "${SOCAT_DEB_SHA256}  ${dl}/socat.deb" | /usr/bin/gnusha256sum --check --strict -; then`,
		`  echo "::error title=Audit model::socat's checksum differs from its pin: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`/usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`,
		auditBubblewrapVersionCheck,
		auditSocatVersionCheck,
		`test -x /usr/bin/bwrap && test -x /usr/bin/socat`,
		`curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 20 --max-time 120 -o "${dl}/age.tar.gz" "https://github.com/FiloSottile/age/releases/download/${AGE_VERSION}/age-${AGE_VERSION}-linux-amd64.tar.gz"`,
		`if ! echo "${AGE_SHA256}  ${dl}/age.tar.gz" | /usr/bin/gnusha256sum --check --strict -; then`,
		`  echo "::error title=Audit model::age's checksum differs from its pin: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`# Unpacked here and installed root-owned into /srv/audit/tools by the wrapper's step, once`,
		`# /srv/audit is made: every later step runs age from there, by its path.`,
		`tar -C "${dl}" -xzf "${dl}/age.tar.gz" age/age`,
		`# The script is generic (the AI reviewer ran it too until issue #949) and its own errors name no runbook step, so the`,
		`# workflow wraps it: a CLI that does not install is a pin the pin check holds to the registry's`,
		`# integrity, or a managed policy on the runner image (runbook step 11, the CLI's two lines).`,
		`if ! .github/scripts/install-claude-code.sh "${RUNNER_TEMP}/claude-code" "@anthropic-ai/claude-code-linux-x64@${CLAUDE_CODE_PIN_VERSION}" "${CLAUDE_CODE_PIN_INTEGRITY}"; then`,
		`  echo "::error title=Audit model::the Claude Code CLI did not install: see runbook step 11"`,
		`  exit 1`,
		`fi`,
	}
	// appArmorScript is the AppArmor step's whole script (issue #577 section
	// 3, ADR 0040): Ubuntu's bwrap-userns-restrict removed and disabled,
	// then ours loaded unchanged, then the guard (auditBwrapGuard).
	appArmorScript = slices.Concat([]string{
		`set -euo pipefail`,
		auditBwrapRemove,
		auditBwrapDisable,
		auditBwrapLoad,
	}, auditBwrapGuard)
	// bwrapReassertScript is the guard alone, re-asserted just before the
	// hardening step, since a later AppArmor reload would bring Ubuntu's
	// profile back (issue #577 section 3).
	bwrapReassertScript  = slices.Concat([]string{`set -euo pipefail`}, auditBwrapGuard)
	checksDownloadScript = []string{
		`set -euo pipefail`,
		`# The artifact check refuses an artifact the job does not expect, a name twice, one missing, one`,
		`# expired or a second page: the step names that kind and no artifact's name or content.`,
		`if ! /srv/audit/tools/auditpublish artifacts -job model -gh /usr/bin/gh -tmp "${RUNNER_TEMP}"; then`,
		`  echo "::error title=Audit model::the run's artifacts are unexpected: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`artifact="${RUNNER_TEMP}/artifact.json"`,
		`# artifact.json lists the downloads the check bound, by name: this job's is checks-result alone,`,
		`# and checks-publish, which the listing also holds, is the publish job's.`,
		`id="$(jq -er '.[] | select(.name == "checks-result") | .id' "${artifact}")"`,
		`digest="$(jq -er '.[] | select(.name == "checks-result") | .digest' "${artifact}")"`,
		`if [[ ! "${id}" =~ ^[0-9]+$ ]] || [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]; then`,
		`  echo "::error title=Audit model::checks-result has no artifact ID and SHA-256 digest: see runbook step 11"`,
		`  exit 1`,
		`fi`,
		`gh api "repos/${GITHUB_REPOSITORY}/actions/artifacts/${id}/zip" > "${RUNNER_TEMP}/checks-result.zip"`,
		`echo "${digest#sha256:}  ${RUNNER_TEMP}/checks-result.zip" | /usr/bin/gnusha256sum --check --strict -`,
		`/usr/bin/gnumkdir "${RUNNER_TEMP}/checks-result"`,
		`unzip -q "${RUNNER_TEMP}/checks-result.zip" -d "${RUNNER_TEMP}/checks-result"`,
		`if [ "$(/usr/bin/gnuls -A "${RUNNER_TEMP}/checks-result")" != checks-result.age ]; then`,
		`  echo "::error title=Audit model::checks-result holds more than its ciphertext: see runbook step 11"`,
		`  exit 1`,
		`fi`,
	}
	checkoutCopyScript = []string{
		`set -euo pipefail`,
		auditCheckoutDirLine,
		`/usr/bin/gnucp -a "${GITHUB_WORKSPACE}/." /srv/audit/checkout/`,
		`/usr/bin/gnuchmod -R a-w /srv/audit/checkout`,
	}
	// hardeningScript is the hardening step's whole script, line by line (issue
	// #1067, ADR 0040): it compares a fresh digest of the installed wrapper and
	// gate with the one the wrapper build step recorded, after the runner
	// user's sudo rule is gone, so no line may sit before that comparison (a
	// function shadowing a command it runs, a set +e) and the comparison can be
	// neither moved before the removal nor dropped. set -euo pipefail, its
	// first line, makes a failing [ fail the step. Before it trusts
	// /usr/bin/gnusha256sum and /usr/bin/gnucut for the bin and tools digests,
	// it compares their own digest with the one the fetch step recorded
	// before any step could run sudo, and it compares the tools' digest as it
	// compares the bin digest (issue #1071 parts 2 and 3b).
	hardeningScript = []string{
		`set -euo pipefail`,
		`rc=0`,
		auditSudo + `/usr/bin/systemctl stop docker.service docker.socket || rc=$?`,
		auditSudo + `/usr/bin/systemctl disable docker.service docker.socket || rc=$?`,
		auditSudo + `/usr/bin/gnurm -f /var/run/docker.sock || rc=$?`,
		`owners="$(/usr/bin/gnustat -c '%U:%G %a %n' /srv /srv/audit /srv/audit/bin /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate /srv/audit/checks /srv/audit/tools /srv/audit/tools/age /srv/audit/tools/auditrun /srv/audit/tools/auditpublish)"`,
		`want="$(printf '%s\n' 'root:root 755 /srv' 'root:root 755 /srv/audit' 'root:root 555 /srv/audit/bin' 'root:root 555 /srv/audit/bin/audit-exec' 'root:root 555 /srv/audit/bin/audit-gate' 'root:root 555 /srv/audit/checks' 'root:root 555 /srv/audit/tools' 'root:root 555 /srv/audit/tools/age' 'root:root 555 /srv/audit/tools/auditrun' 'root:root 555 /srv/audit/tools/auditpublish')"`,
		`if [ "${owners}" != "${want}" ]; then`,
		`  echo "::error title=Audit model::the audit directory's owners or modes are not as laid out: see runbook step 10"`,
		`  exit 1`,
		`fi`,
		auditSudo + `/usr/bin/gnurm -f /etc/sudoers.d/runner || rc=$?`,
		`if [ "${rc}" -ne 0 ]; then`,
		`  echo "::error title=Audit model::the runner could not be hardened: see runbook step 10"`,
		`  exit 1`,
		`fi`,
		`if ` + auditSudo + `-n /usr/bin/gnutrue 2> /dev/null; then`,
		`  echo "::error title=Audit model::sudo still works: see runbook step 10"`,
		`  exit 1`,
		`fi`,
		auditDigestToolsLength,
		auditDigestToolsAssign,
		auditDigestToolsCompare,
		auditBinDigestLength,
		auditBinDigestAssign,
		auditBinDigestCompare,
		auditToolsDigestLength,
		auditToolsDigestAssign,
		auditToolsDigestCompare,
		`if [ -e /var/run/docker.sock ]; then`,
		`  echo "::error title=Audit model::the Docker socket is still there: see runbook step 10"`,
		`  exit 1`,
		`fi`,
		`if /usr/bin/systemctl is-active --quiet docker.service docker.socket; then`,
		`  echo "::error title=Audit model::Docker is still running: see runbook step 10"`,
		`  exit 1`,
		`fi`,
	}
	// supplyChainScript is row 15's whole script, line by line (review round
	// 2, D'): the secrets reader's token is in the step's environment, so no
	// deny list closes the step; any line the pin does not hold (another
	// read_names call however spelt, a second read_api() or read_names()
	// definition, jq's $ENV, awk's ENVIRON, eval, bash -c) is refused.
	supplyChainScript = []string{
		`set -euo pipefail`,
		`results="${RUNNER_TEMP}/results"`,
		`out="${results}/supply-chain"`,
		`/usr/bin/gnumkdir -p "${out}/api"`,
		`grep -rnE '^[[:space:]]*(-[[:space:]]+)?uses:' .github/workflows > "${out}/uses.txt" || true`,
		`{ grep -rnE '^[[:space:]]*(-[[:space:]]+)?uses:' .github/workflows || true; } | { grep -vE '@[0-9a-f]{40}([[:space:]]|$)' || true; } > "${out}/uses-not-pinned.txt"`,
		`grep -rn -A12 -E '^[[:space:]]*permissions:' .github/workflows > "${out}/permissions.txt" || true`,
		`/usr/bin/gnutouch "${out}/read-refused.txt" "${out}/read-skipped.txt"`,
		`# read_api reads one endpoint into the results directory, never the log, and keeps its third`,
		`# argument as the jq filter: the reads that return values pass a filter that keeps the names`,
		`# alone, so no variable's value reaches the model.`,
		`read_api() {`,
		`  local name="$1" endpoint="$2" filter="${3:-.}" rc=0`,
		`  # The function's budget: the step's reads number more than 25, each of 2 minutes, far past`,
		`  # its 15, so no read starts after 12 minutes of it. The reads it did not reach are recorded in`,
		`  # read-skipped.txt, never in read-refused.txt: the budget ran out on them, the API refused`,
		`  # nothing, and the step's end names each list in the limits by its own cause.`,
		`  if [ "${SECONDS}" -ge 720 ]; then`,
		`    echo "${name}" >> "${out}/read-skipped.txt"`,
		`    return 0`,
		`  fi`,
		`  /usr/bin/gnutimeout 2m gh api "${endpoint}" --jq "${filter}" > "${out}/api/${name}.json" 2> "${out}/api/${name}.stderr" || rc=$?`,
		`  echo "${rc}" > "${out}/api/${name}.exit"`,
		`  if [ "${rc}" -ne 0 ]; then`,
		`    echo "${name}" >> "${out}/read-refused.txt"`,
		`  fi`,
		`}`,
		`# read_names reads a names endpoint with the secrets reader's token, never the job's: the job's`,
		`# token can hold no secrets or environments permission. With no token (the mint failed or was`,
		`# skipped) the read is recorded refused and nothing is sent: "not run (read refused)".`,
		`read_names() {`,
		`  if [ "${AUDIT_SECRETS_READER_OUTCOME}" != success ] || [ -z "${AUDIT_SECRETS_READER_TOKEN}" ]; then`,
		`    echo "$1" >> "${out}/read-refused.txt"`,
		`    return 0`,
		`  fi`,
		`  GH_TOKEN="${AUDIT_SECRETS_READER_TOKEN}" read_api "$@"`,
		`}`,
		`read_api rulesets "repos/${GH_REPO}/rulesets?includes_parents=true"`,
		`for id in $(jq -r '.[]?.id' "${out}/api/rulesets.json" 2> /dev/null || true); do`,
		`  if [[ ! "${id}" =~ ^[0-9]+$ ]]; then`,
		`    echo "supply-chain: a ruleset ID that is no number was not read" >> "${results}/limits.txt"`,
		`    continue`,
		`  fi`,
		`  read_api "ruleset-${id}" "repos/${GH_REPO}/rulesets/${id}"`,
		`done`,
		`for env in release-please release-tag ai-review site security-audit; do`,
		`  read_api "environment-${env}" "repos/${GH_REPO}/environments/${env}"`,
		`  read_api "environment-${env}-branch-policies" "repos/${GH_REPO}/environments/${env}/deployment-branch-policies"`,
		`  ` + readNamesCalls[2],
		`  ` + readNamesCalls[0],
		`done`,
		readNamesCalls[1],
		`read_api repository-variable-names "repos/${GH_REPO}/actions/variables" '[.variables[].name]'`,
		`# agent-ci's called AI review workflow at the commit .github/workflows/ai-review.yml pins (issue`,
		`# #1000), so the model can trace the caller's safety properties: raw YAML through the job's token,`,
		`# a public read. A pin of any other shape is a limits line and never reaches a URL.`,
		`agent_ci_sha="$(sed -nE 's#^[[:space:]]*uses:[[:space:]]*timothymamo/agent-ci/\.github/workflows/ai-review\.yml@([0-9a-f]{40})[[:space:]]+\#[[:space:]]*v[0-9]+\.[0-9]+\.[0-9]+[[:space:]]*$#\1#p' .github/workflows/ai-review.yml)"`,
		`if [[ "${agent_ci_sha}" =~ ^[0-9a-f]{40}$ ]]; then`,
		`  printf 'agent_ci_sha=%s\n' "${agent_ci_sha}" > "${out}/agent-ci.txt"`,
		`  read_api agent-ci-ai-review "repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${agent_ci_sha}" '.content | @base64d'`,
		`else`,
		`  echo "supply-chain: .github/workflows/ai-review.yml holds no single agent-ci pin: agent-ci's ai-review.yml was not fetched" >> "${results}/limits.txt"`,
		`fi`,
		`read_api renovate-dashboard "repos/${GH_REPO}/issues?state=open&creator=renovate%5Bbot%5D&per_page=100" '[.[] | select(.pull_request == null)]'`,
		`page=1`,
		`while :; do`,
		`  read_api "renovate-pull-requests-${page}" "repos/${GH_REPO}/pulls?state=open&per_page=100&page=${page}" '{count: length, renovate: [.[] | select(.user.login == "renovate[bot]") | {number, title, draft, created_at, updated_at, head: .head.ref, labels: [.labels[].name]}]}'`,
		`  if [ ! -f "${out}/api/renovate-pull-requests-${page}.exit" ] || [ "$(/usr/bin/gnucat "${out}/api/renovate-pull-requests-${page}.exit")" != 0 ]; then`,
		`    break`,
		`  fi`,
		`  count="$(jq '.count' "${out}/api/renovate-pull-requests-${page}.json" 2> /dev/null || true)"`,
		`  if [[ ! "${count}" =~ ^[0-9]+$ ]]; then`,
		`    echo "supply-chain: page ${page} of the open pull requests answered no count" >> "${results}/limits.txt"`,
		`    break`,
		`  fi`,
		`  if [ "${count}" -lt 100 ]; then`,
		`    break`,
		`  fi`,
		`  if [ "${page}" -ge 10 ]; then`,
		`    echo "supply-chain: the tenth page of 100 open pull requests was full: Renovate's past it, if any, were not read" >> "${results}/limits.txt"`,
		`    break`,
		`  fi`,
		`  page=$((page + 1))`,
		`done`,
		`if [ -f "${out}/api/renovate-dashboard.exit" ] && [ "$(/usr/bin/gnucat "${out}/api/renovate-dashboard.exit")" = 0 ] && [ "$(jq 'length' "${out}/api/renovate-dashboard.json")" = 0 ]; then`,
		`  echo "supply-chain: no open Renovate Dependency Dashboard issue was found" >> "${results}/limits.txt"`,
		`fi`,
		`last="$(git ls-files 'docs/security/audits/[0-9]*.md' | LC_ALL=C /usr/bin/gnusort | /usr/bin/gnutail -n 1)"`,
		`if [ -n "${last}" ]; then`,
		`  base="$(git log -1 --format=%H -- "${last}")"`,
		`  printf 'last_report=%s\nbase=%s\n' "${last}" "${base}" > "${out}/dependencies.txt"`,
		`  git diff "${base}" "${GITHUB_SHA}" -- go.mod go.sum dev/actionlint.sh dev/gitleaks.sh Dockerfile .github/workflows .github/claude-code.yaml infra/tofu.yaml > "${out}/dependencies.diff"`,
		`else`,
		`  echo "no earlier report" > "${out}/dependencies.txt"`,
		`fi`,
		`if [ "${AUDIT_SECRETS_READER_OUTCOME}" != success ]; then`,
		`  echo "supply-chain: the secrets reader's token was not minted (its client ID or key missing, or the mint refused): the secret and environment variable names were not read: not run (read refused)" >> "${results}/limits.txt"`,
		`fi`,
		`if [ -s "${out}/read-refused.txt" ]; then`,
		`  echo "supply-chain: reads refused to the job's token or the secrets reader's, listed in supply-chain/read-refused.txt: not run (read refused)" >> "${results}/limits.txt"`,
		`fi`,
		`if [ -s "${out}/read-skipped.txt" ]; then`,
		`  echo "supply-chain: the budget of 12 minutes ran out before these reads, listed in supply-chain/read-skipped.txt" >> "${results}/limits.txt"`,
		`fi`,
		`echo "finished"`,
	}
	// envDumps are what would print the secrets reader's token without naming
	// it: the environment listed, a variable read by indirection or the
	// process's environ (review round 2, D).
	envDumps = []auditCommand{
		command(`\bprintenv\b`, `printenv: the step holds the secrets reader's token in its environment, which nothing lists (issue #1000)`),
		command(`(?m)(?:^|[;&|(]|\bthen|\bdo|\belse)[ \t]*env(?:$|[ \t;&|<>)])`, `env as a command: the step holds the secrets reader's token in its environment, which nothing lists (issue #1000)`),
		command(`(?m)(?:^|[;&|(]|\bthen|\bdo|\belse)[ \t]*set[ \t]*(?:$|[;&|<>)])`, `set with no argument: the step holds the secrets reader's token in its environment, which nothing lists (issue #1000)`),
		command(`\$\{!`, `${! indirection: a variable named at run time could be the secrets reader's token (issue #1000)`),
		command(`/proc/|\benviron\b`, `/proc/ or environ: a process's environment holds the secrets reader's token (issue #1000)`),
		command(`\b(?:declare|typeset)[ \t]+-[A-Za-z]*p|(?m)(?:^|[;&|(])[ \t]*(?:declare|typeset)[ \t]*$`, `declare -p or a bare declare: the step holds the secrets reader's token in its environment, which nothing lists (issue #1000)`),
		command(`\bexport[ \t]+-p\b|(?m)(?:^|[;&|(])[ \t]*export[ \t]*$`, `export -p or a bare export: the step holds the secrets reader's token in its environment, which nothing lists (issue #1000)`),
		command(`\bcompgen\b`, `compgen -v: a listing of the variables names the secrets reader's token (issue #1000)`),
		command(`\$ENV\b|\bENVIRON\b`, `jq's $ENV or awk's ENVIRON: the step holds the secrets reader's token in its environment, which nothing lists (issue #1000)`),
		command(`\beval\b|\b(?:ba)?sh[ \t]+-c\b`, `eval or a shell's -c: a command built at run time could name the secrets reader's token (issue #1000)`),
	}

	// anyTmpfs is a tmpfs in a container that needs none.
	anyTmpfs = command(`--tmpfs`, "--tmpfs, a writable path in a container that needs none: row 14's is the workflow's one tmpfs")

	// goImageDigest is row 14's Go image pin: a tag and its @sha256: digest.
	goImageDigest = mustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]*@sha256:[0-9a-f]{64}$`)
)

// Review round I of PR 5c: the reviewer's and the auditor's findings, each a
// command the checks job's steps must hold.
var (
	// L2: row 7's release download records its outcome and clears rel_ok on a
	// timeout, a failure and a download with no checksums.txt, so that the
	// release's file checks, which the rel_ok gate holds, never read an absent
	// list as a mismatch. Review round L (K1): each branch sets the why and
	// writes a limits line, never a not-run line, since the image half still
	// runs; the step's end writes the why to not-run.txt when no part ran.
	releaseDownloadOutcome = command(`(?m)^[ \t]*`+auditTimeoutCmd+` \S+ gh release download "\$\{tag\}" [^\n]* \|\| rc=\$\?\n`+
		wholeLines(
			`echo "${rc}" > "${out}/download.exit"`,
			`rel_ok=1`,
			`if [ "${rc}" -eq 124 ]; then`,
			`why=timed-out`,
		)+`\n[ \t]+echo "release-integrity: [^"\n]+" >> "\$\{results\}/limits\.txt"\n`+
		wholeLines(
			`rel_ok=0`,
			`elif [ "${rc}" -ne 0 ]; then`,
			`why=tool-failed`,
		)+`\n[ \t]+echo "release-integrity: [^"\n]+" >> "\$\{results\}/limits\.txt"\n`+
		wholeLines(
			`rel_ok=0`,
			`elif [ ! -s "${rel}/checksums.txt" ]; then`,
			`why=results-missing`,
		)+`\n[ \t]+echo "release-integrity: [^"\n]+" >> "\$\{results\}/limits\.txt"\n`+
		wholeLines(`rel_ok=0`, `fi`)+`$`,
		`the release download's outcome right after it, each on a line of its own: echo "${rc}" > "${out}/download.exit", rel_ok=1, `+
			`if [ "${rc}" -eq 124 ]; then (why=timed-out, its limits line, rel_ok=0), elif [ "${rc}" -ne 0 ]; then (why=tool-failed, its limits line, rel_ok=0), `+
			`elif [ ! -s "${rel}/checksums.txt" ]; then (why=results-missing, its limits line, rel_ok=0) and fi: `+
			`a failed, partial or empty download is limits lines of release-integrity and the why the step's end records when no part ran, never a checksum finding, `+
			`and never a not-run line beside a finding of the image half (PRD #175 milestone 2, ADR 0040)`)
	// releaseFileGate is the if that holds the release's file checks to a
	// download that brought checksums.txt.
	releaseFileGate = command(wholeLine(`if [ "${rel_ok}" -eq 1 ]; then`), `if [ "${rel_ok}" -eq 1 ]; then, on a line of its own`)
	// releaseFileChecks are the commands the gate holds: the filter, the
	// checksum check, the listing's diff and each release file's attestation.
	releaseFileChecks = []auditCommand{
		checksumFilter, checksumFiltered,
		command(regexp.QuoteMeta(`diff "${out}/listed.txt" "${out}/assets.txt"`), `diff "${out}/listed.txt" "${out}/assets.txt", the listing's comparison`),
		command(regexp.QuoteMeta(`gh attestation verify "${file}"`), `gh attestation verify "${file}", each release file's attestation`),
	}

	// L4 (round K): a checksums.txt that is not empty but holds no well-formed
	// line names no file of the release, which is a finding about the release,
	// recorded verification-failed with the limits line that says why, never a
	// tool that failed and never a silent pass.
	malformedChecksums = command(`(?m)^[ \t]*`+wholeLines(
		`if [ -s "${rel}/checksums.txt" ] && [ ! -s "${out}/checksums.filtered" ]; then`,
		`echo "release-integrity verification-failed" >> "${results}/verification-failed.txt"`,
		`echo "release-integrity: checksums.txt holds no well-formed line" >> "${results}/limits.txt"`,
		`fi`)+`$`,
		`the record for a checksums.txt with no well-formed line, after the filter and before the checksum check, each on a line of its own: `+
			`if [ -s "${rel}/checksums.txt" ] && [ ! -s "${out}/checksums.filtered" ]; then, echo "release-integrity verification-failed" >> "${results}/verification-failed.txt", `+
			`echo "release-integrity: checksums.txt holds no well-formed line" >> "${results}/limits.txt" and fi: a malformed list is a finding about the release, `+
			`never a tool that failed (PRD #175 milestone 2, ADR 0040)`)

	// L5: the three values latest.txt holds beside the tag, each blanked unless
	// it is of its one shape, before latest.txt is written.
	tagDigestShape     = blankUnless("tag_digest", `^sha256:[0-9a-f]{64}$`)
	latestDigestShape  = blankUnless("latest_digest", `^sha256:[0-9a-f]{64}$`)
	latestReleaseShape = blankUnless("latest_release", `^v[0-9]+\.[0-9]+\.[0-9]+$`)
	latestRecord       = command(regexp.QuoteMeta(`"${tag}" "${latest_release}" "${tag_digest}" "${latest_digest}" > "${out}/latest.txt"`),
		`printf ... "${tag}" "${latest_release}" "${tag_digest}" "${latest_digest}" > "${out}/latest.txt", the release's latest record`)

	// S4: the if that verifies the image when its digest resolved; its else
	// records the verifications it skipped.
	tagDigestBranch = command(wholeLine(`if [ -n "${tag_digest}" ]; then`), `if [ -n "${tag_digest}" ]; then, on a line of its own`)

	// L4: row 9 counts an archive's member only when it holds bytes.
	binaryFind = command(wholeLine(`bin="$(find "${dir}" -maxdepth 1 -type f -size +0 \( -name shift2eu -o -name shift2eu.exe \) -print -quit)"`),
		`bin="$(find "${dir}" -maxdepth 1 -type f -size +0 \( -name shift2eu -o -name shift2eu.exe \) -print -quit)", on a line of its own: `+
			`the binary counts only when it holds bytes (-size +0), so an archive whose member is missing leaves head's empty file, which is results-missing, never a scan (PRD #175 milestone 2, ADR 0040)`)

	// Round N (the AI review of PR #565, point 10): row 9's branch for an
	// archive whose unpack failed. A 124 is the check timed out, any other exit
	// one that did not run; a limits line names the archive and its exit; and
	// continue goes on to the next archive, so the part of a member head -c
	// wrote before the 128 MiB cap (141) or the 2-minute timeout (124) is never
	// counted or scanned.
	unpackFailure = command(`(?m)^[ \t]*`+wholeLines(
		`if [ "${rc}" -ne 0 ]; then`,
		`if [ "${rc}" -eq 124 ]; then`,
		`echo "binary-vulnerabilities timed-out" >> "${results}/not-run.txt"`,
		`else`,
		`echo "binary-vulnerabilities tool-failed" >> "${results}/not-run.txt"`,
		`fi`,
		`echo "binary-vulnerabilities: ${name} was not scanned: its unpack exited ${rc} (141: the 128 MiB cap, 124: the 2-minute timeout)" >> "${results}/limits.txt"`,
		`continue`,
		`fi`)+`$`,
		`the failed unpack's branch, each on a line of its own: if [ "${rc}" -ne 0 ]; then, if [ "${rc}" -eq 124 ]; then, echo "binary-vulnerabilities timed-out" >> "${results}/not-run.txt", else, `+
			`echo "binary-vulnerabilities tool-failed" >> "${results}/not-run.txt", fi, `+
			`echo "binary-vulnerabilities: ${name} was not scanned: its unpack exited ${rc} (141: the 128 MiB cap, 124: the 2-minute timeout)" >> "${results}/limits.txt", continue and fi: `+
			`an archive whose unpack failed is named in the limits and never scanned, so the part of a member head wrote is no binary (PRD #175 milestone 2, ADR 0040)`)

	// Round N (the AI review of PR #565, point 4): row 15 reads Renovate's open
	// Dependency Dashboard issue alone, its pull requests filtered out on the
	// client after one page of 100 items, newest first, so the dashboard is
	// missed only past 99 open Renovate pull requests; and a read that answered
	// with no such issue is a limits line, never a clean answer.
	renovateDashboardRead = command(wholeLine(`read_api renovate-dashboard "repos/${GH_REPO}/issues?state=open&creator=renovate%5Bbot%5D&per_page=100" '[.[] | select(.pull_request == null)]'`),
		`read_api renovate-dashboard "repos/${GH_REPO}/issues?state=open&creator=renovate%5Bbot%5D&per_page=100" '[.[] | select(.pull_request == null)]', on a line of its own: `+
			`the open issues alone (state=open) with the pull requests filtered out (select(.pull_request == null)) on the one page of 100, so the dashboard is missed only past 99 open Renovate pull requests, and the limits line then says no dashboard was found (PRD #175 milestone 2, ADR 0040)`)
	renovateDashboardMissing = command(`(?m)^[ \t]*`+wholeLines(
		`if [ -f "${out}/api/renovate-dashboard.exit" ] && [ "$(/usr/bin/gnucat "${out}/api/renovate-dashboard.exit")" = 0 ] && [ "$(jq 'length' "${out}/api/renovate-dashboard.json")" = 0 ]; then`,
		`echo "supply-chain: no open Renovate Dependency Dashboard issue was found" >> "${results}/limits.txt"`,
		`fi`)+`$`,
		`the record for a dashboard read that found no issue, each on a line of its own: `+
			`if [ -f "${out}/api/renovate-dashboard.exit" ] && [ "$(/usr/bin/gnucat "${out}/api/renovate-dashboard.exit")" = 0 ] && [ "$(jq 'length' "${out}/api/renovate-dashboard.json")" = 0 ]; then, `+
			`echo "supply-chain: no open Renovate Dependency Dashboard issue was found" >> "${results}/limits.txt" and fi: an empty answer is said in the limits, never read as a clean one (PRD #175 milestone 2, ADR 0040)`)

	// Issue #660: row 15 lists the repository's open pull requests through the
	// pulls endpoint, one page of 100 at a time, and keeps Renovate's own
	// (renovate[bot]) with the named fields alone; the search endpoint it read
	// before answered the first audit run with the Dependency Dashboard issue
	// and no pull request, so it is refused. A page skipped or refused ends the
	// pages before any count is read; a page's unfiltered length, read once and
	// guarded so a count that is no number is a limits line, decides whether
	// another follows; and a full tenth page is a limits line saying what was
	// not read, never a clean answer.
	renovatePullsRead = command(wholeLine(`read_api "renovate-pull-requests-${page}" "repos/${GH_REPO}/pulls?state=open&per_page=100&page=${page}" '{count: length, renovate: [.[] | select(.user.login == "renovate[bot]") | {number, title, draft, created_at, updated_at, head: .head.ref, labels: [.labels[].name]}]}'`),
		`read_api "renovate-pull-requests-${page}" "repos/${GH_REPO}/pulls?state=open&per_page=100&page=${page}" '{count: length, renovate: [.[] | select(.user.login == "renovate[bot]") | {number, title, draft, created_at, updated_at, head: .head.ref, labels: [.labels[].name]}]}', on a line of its own: `+
			`the open pull requests through the pulls endpoint (pulls?state=open), never the search endpoint (search/issues), which answered with the Dependency Dashboard issue alone, each page's unfiltered count beside Renovate's own (select(.user.login == "renovate[bot]")) with the named fields alone (issue #660, ADR 0040)`)
	renovatePullsStop = command(`(?m)^[ \t]*`+wholeLines(
		`if [ ! -f "${out}/api/renovate-pull-requests-${page}.exit" ] || [ "$(/usr/bin/gnucat "${out}/api/renovate-pull-requests-${page}.exit")" != 0 ]; then`,
		`break`,
		`fi`)+`$`,
		`the pages' stop before any count is read, each on a line of its own: `+
			`if [ ! -f "${out}/api/renovate-pull-requests-${page}.exit" ] || [ "$(/usr/bin/gnucat "${out}/api/renovate-pull-requests-${page}.exit")" != 0 ]; then, break and fi: `+
			`a page the budget skipped and one the API refused end the pages (issue #660, ADR 0040)`)
	renovatePullsCount = command(`(?m)^[ \t]*`+wholeLines(
		`count="$(jq '.count' "${out}/api/renovate-pull-requests-${page}.json" 2> /dev/null || true)"`,
		`if [[ ! "${count}" =~ ^[0-9]+$ ]]; then`,
		`echo "supply-chain: page ${page} of the open pull requests answered no count" >> "${results}/limits.txt"`,
		`break`,
		`fi`)+`$`,
		`the page's count read once and its guard, each on a line of its own: `+
			`count="$(jq '.count' "${out}/api/renovate-pull-requests-${page}.json" 2> /dev/null || true)", `+
			`if [[ ! "${count}" =~ ^[0-9]+$ ]]; then, `+
			`echo "supply-chain: page ${page} of the open pull requests answered no count" >> "${results}/limits.txt", break and fi: `+
			`a page that answered no count is said in the limits and ends the pages, never compared as a word that is no number (issue #660, ADR 0040)`)
	renovatePullsUnder = command(`(?m)^[ \t]*`+wholeLines(
		`if [ "${count}" -lt 100 ]; then`,
		`break`,
		`fi`)+`$`,
		`the last page's test, each on a line of its own: if [ "${count}" -lt 100 ]; then, break and fi: `+
			`a page of fewer than 100 pull requests (-lt 100) ends the pages (issue #660, ADR 0040)`)
	renovatePullsLimit = command(`(?m)^[ \t]*`+wholeLines(
		`if [ "${page}" -ge 10 ]; then`,
		`echo "supply-chain: the tenth page of 100 open pull requests was full: Renovate's past it, if any, were not read" >> "${results}/limits.txt"`,
		`break`,
		`fi`)+`$`,
		`the ten-page limit, each on a line of its own: if [ "${page}" -ge 10 ]; then, `+
			`echo "supply-chain: the tenth page of 100 open pull requests was full: Renovate's past it, if any, were not read" >> "${results}/limits.txt", break and fi: `+
			`the pages stop at ten, and a full tenth page is said in the limits, never read as a clean answer (issue #660, ADR 0040)`)
	renovateSearchRead = command(`search/issues`,
		`a read of the search endpoint (search/issues): it answered the first audit run with the Dependency Dashboard issue and no pull request, so row 15 lists Renovate's open pull requests through the pulls endpoint (pulls?state=open) (issue #660, ADR 0040)`)

	// L3: rows 6, 8 and 10's tool runs, each followed by its outcome branch.
	scorecardOutcome = command(`^[ \t]*/usr/bin/gnutimeout \S+ scorecard `, "scorecard's run (/usr/bin/gnutimeout 15m scorecard ...)")
	pullOutcome      = command(`^[ \t]*/usr/bin/gnutimeout \S+ docker pull `, "the image's pull (/usr/bin/gnutimeout 8m docker pull ...)")
	trivyOutcomes    = []auditCommand{
		command(`^[ \t]*/usr/bin/gnutimeout \S+ trivy image `, `the image scan (/usr/bin/gnutimeout 8m trivy image ...)`),
		command(`^[ \t]*/usr/bin/gnutimeout \S+ trivy sbom `, `the SBOM scan (/usr/bin/gnutimeout 4m trivy sbom ...)`),
	}
)

// wholeLines returns the pattern of lines, each verbatim and whole, one after
// the other, each after any indent; the first has no line start of its own,
// so it follows the pattern before it.
func wholeLines(lines ...string) string {
	quoted := make([]string, 0, len(lines))
	for _, l := range lines {
		quoted = append(quoted, `[ \t]*`+regexp.QuoteMeta(l))
	}

	return strings.Join(quoted, `\n`)
}

// blankUnless returns the command of row 7's shape check of name: the value
// blanked unless it matches shape, each line whole (review round I of PR 5c,
// L5).
func blankUnless(name, shape string) auditCommand {
	cond := `if [[ ! "${` + name + `}" =~ ` + shape + ` ]]; then`

	return command(`(?m)^[ \t]*`+regexp.QuoteMeta(cond)+`\n[ \t]+`+regexp.QuoteMeta(name+`=""`)+`\n[ \t]*fi$`,
		cond+`, `+name+`="" and fi, each on a line of its own, before latest.txt is written: a registry's or the API's answer of another shape is recorded as no value, `+
			`never as one (PRD #175 milestone 2, ADR 0040)`)
}

// The ::error lines of PRD #175's "A failed run is visible" (round E of PR
// 5c): each step that can fail with one of the box's causes names the cause's
// kind and the runbook step that recovers from it, and no secret and no
// finding's detail.
var (
	// The hardening step's four commands record their own failure, so its
	// branch, not set -e's own line, ends the step. Stopping docker.socket
	// leaves the socket file on the runner image (systemd removes it on stop
	// only with RemoveOnStop=yes), so the step removes the stale file after
	// stopping and disabling Docker and before the runner user's sudo rule,
	// while sudo still works (issue #574, ADR 0040).
	hardeningCommands = []auditCommand{
		command(wholeLine(auditSudo+`/usr/bin/systemctl stop docker.service docker.socket || rc=$?`), auditSudo+`/usr/bin/systemctl stop docker.service docker.socket || rc=$?, on a line of its own`),
		command(wholeLine(auditSudo+`/usr/bin/systemctl disable docker.service docker.socket || rc=$?`), auditSudo+`/usr/bin/systemctl disable docker.service docker.socket || rc=$?, on a line of its own`),
		command(wholeLine(auditSudo+`/usr/bin/gnurm -f /var/run/docker.sock || rc=$?`),
			auditSudo+`/usr/bin/gnurm -f /var/run/docker.sock || rc=$?, on a line of its own, after Docker is stopped and disabled and before the runner user's sudo rule is removed: `+
				`stopping docker.socket leaves the stale socket file behind (issue #574)`),
		command(wholeLine(auditSudo+`/usr/bin/gnurm -f /etc/sudoers.d/runner || rc=$?`), auditSudo+`/usr/bin/gnurm -f /etc/sudoers.d/runner || rc=$?, on a line of its own`),
	}
	hardeningError = failureBranch(`(?m)^[ \t]*if \[ "\$\{rc\}" -ne 0 \]`, `if [ "${rc}" -ne 0 ]`,
		"::error title=Audit model::the runner could not be hardened: see runbook step 10")
	// The step's own refusals of the Docker daemon, after the removals: a socket
	// file still there, and, since the step removes the file itself and its
	// absence so no longer shows the daemon stopped, a docker.service or
	// docker.socket systemd still reports active (issue #574, ADR 0040).
	hardeningSocketCheck = failureBranch(`(?m)^[ \t]*if \[ -e /var/run/docker\.sock \]`, `if [ -e /var/run/docker.sock ]`,
		"::error title=Audit model::the Docker socket is still there: see runbook step 10")
	hardeningActiveCheck = failureBranch(`(?m)^[ \t]*if /usr/bin/systemctl is-active --quiet docker\.service docker\.socket`,
		`if /usr/bin/systemctl is-active --quiet docker.service docker.socket`,
		"::error title=Audit model::Docker is still running: see runbook step 10")
	// The upload is the model job's one action, so it runs last, from code
	// the runner unpacked under _actions/, which the runner's user owns, by
	// the runner's own node (issue #813, item 10, ADR 0040). The step before
	// the hardening step, while sudo still works, digests both into a
	// root-owned, read-only manifest under /srv/audit; it refuses a manifest
	// that misses either part, so a wrong path is loud instead of a check that
	// silently covers less. The step directly before the upload re-reads the
	// manifest with /usr/bin/sha256sum under the root-only PATH.
	recordActionTree = command(wholeLine(actionDigests),
		actionDigests+`, on a line of its own: the runner's unpacked copy of the upload action`)
	// The nodes are digested by the paths the node checks accepted, each its
	// own real path under the runner root: never a depth-limited search of
	// /home/runner, which stopped above the hosted runner's versioned
	// actions-runner/cached/<version>/externals (issue #847).
	recordNode = command(wholeLine(nodeDigests),
		nodeDigests+`, on a line of its own: the runner's node binaries, one of which runs the upload action, by the paths the node checks accepted (issue #847)`)
	recordInstall = command(wholeLine(auditRootInstall+`-m 0444 "${manifest}" /srv/audit/actions.sha256`),
		auditRootInstall+`-m 0444 "${manifest}" /srv/audit/actions.sha256, on a line of its own: the manifest root-owned with mode 0444 in /srv/audit, where the session cannot rewrite it`)
	// The runner root and the node set go into a second root-owned, read-only
	// file the verify step re-locates and compares them with (issue #847).
	recordNodePaths = command(`(?m)^`+wholeLines(nodePathsWrite, nodePathsInstall, `/usr/bin/gnurm -f "${RUNNER_TEMP}/node.paths"`)+`$`,
		nodePathsWrite+`, `+nodePathsInstall+` and /usr/bin/gnurm -f "${RUNNER_TEMP}/node.paths", each on a line of its own: the runner root on the first line and each node after it, root-owned with mode 0444 in /srv/audit, where the session cannot rewrite them (issue #847)`)
	// The runner root is the version directory of the Runner.Worker that
	// executes the step, bound through the step shell's process ancestry,
	// never searched for under /home/runner: the hosted image keeps several
	// cached runner versions, each with its own bin/Runner.Worker, and a
	// search finds them all (issue #853, run 47118406605). Both steps walk
	// the same bounded ancestry and place the worker the same way; each names
	// its own refusals.
	recordRoot = command(`(?m)^`+wholeLines(workerWalk...)+`\n(?:[^\n]*\n)*?`+wholeLines(workerVersion...)+`$`,
		`the walk up the step shell's ancestors, from $PPID, at most ten, to the first whose /proc/<pid>/exe ends in /bin/Runner.Worker, then its <version> below /home/runner/actions-runner/cached/, each line on a line of its own: the runner root R is the Runner.Worker that executes the step, never one a search of /home/runner finds, since the hosted image keeps several cached runner versions (issue #853)`)
	verifyRoot = because(recordRoot,
		`the verify step binds the root as the record step did, so the root it requires to be node.paths' first line is the one the kernel says runs it (issue #853)`)
	rootNone        = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(workerNoneCond), workerNoneCond, workerNoneMsg)
	rootPlace       = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(workerPlaceCond), workerPlaceCond, workerPlaceMsg)
	rootLink        = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(componentLinkCond), componentLinkCond, workerLinkMsg)
	verifyRootNone  = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(workerNoneCond), workerNoneCond, verifyWorkerNoneMsg)
	verifyRootPlace = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(workerPlaceCond), workerPlaceCond, verifyWorkerPlaceMsg)
	verifyRootLink  = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(componentLinkCond), componentLinkCond, verifyWorkerLinkMsg)
	// The find-based root search issue #853 replaced: a search of
	// /home/runner for bin/Runner.Worker prints every cached runner version
	// the hosted image keeps, and cannot tell which one runs the step.
	rootFindRefused = command(`(?m)^[ \t]*[^\n#]*\bfind[ \t][^\n]*Runner\.Worker`,
		`a find that searches for bin/Runner.Worker, such as `+oldRootSearch+`: the runner root is the Runner.Worker that executes the step, bound through its process ancestry, since a search prints the hosted image's every cached runner version (issue #853, run 47118406605)`)
	// Every node is checked before it is digested: node24, the one the
	// upload action runs on, is there; no component from /home/runner down
	// to a node, nor its lib or lib/node, is a link; each node is a regular
	// file and its own real path; and no node has a third global folder
	// (issue #847). A FIFO in a node's place never reaches sha256sum.
	// The runner's own externals link is the one link either step allows
	// (issue #867): R/externals to R/externals.<version>, resolved before any
	// node is read, so every later check reads the real paths behind it, and
	// the verify step requires the resolved directory to be the one node.paths
	// records. The rule's lines are held whole, so a step that drops a clause
	// or the resolution itself is refused by name. The record step's refusal
	// prints the link's text and target; the verify step's names the recorded
	// root alone, since after the session the link is the session's (issue
	// #847's audit finding M1, issue #867's review).
	externalsResolved = command(`(?m)^`+wholeLines(recordExternalsLines()...)+`$`,
		`the runner's externals directory resolved before any node is read: `+externalsStart+`, and when it is a link its readlink text and readlink -f target, the one read `+externalsTargetRead+` split by `+externalsOwner+` and `+externalsMode+`, the line `+externalsTargetLine+`, the refusal `+externalsCond+` naming both, the cache directory check from `+cacheAncestorStart+` up to and including /opt, each directory read once by `+cacheAncestorRead+` split by `+cacheAncestorOwner+` and `+cacheAncestorMode+`, with the refusal `+cacheAncestorCond+` naming the directory, its owner and its mode, and `+externalsResolve+`, each on a line of its own: R/externals may be a link to R/externals.<version> or into the hosted image's own /opt/runner-cache/, the one link either step allows (issues #867, #869 and #882)`)
	verifyExternalsResolved = command(`(?m)^`+wholeLines(verifyExternalsLines()...)+`$`,
		`the runner's externals directory resolved before any node is read: `+externalsStart+`, and when it is a link its readlink text and readlink -f target, the one read `+verifyTargetRead+` split by `+externalsOwner+` and `+externalsMode+`, the refusal `+externalsCond+` naming the root /srv/audit/node.paths records and no path the session chose, the cache directory check from `+cacheAncestorStart+` up to and including /opt, each directory read once by `+verifyCacheAncestorRead+` split by `+cacheAncestorOwner+` and `+cacheAncestorMode+`, with the refusal `+cacheAncestorCond+` naming no path the session chose, and `+externalsResolve+`, each on a line of its own (issue #847's audit finding M1, issues #867, #869 and #882)`)
	externalsRule           = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(externalsCond), externalsCond, externalsMsg)
	verifyExternalsRule     = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(externalsCond), externalsCond, verifyExternalsMsg)
	cacheAncestorRule       = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(cacheAncestorCond), cacheAncestorCond, cacheAncestorMsg)
	verifyCacheAncestorRule = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(cacheAncestorCond), cacheAncestorCond, verifyCacheAncestorMsg)
	externalsRecorded       = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(externalsRecordedCond), externalsRecordedCond, externalsRecordedMsg)
	node24Required          = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(node24Cond), node24Cond, node24Msg)
	nodeLinkRefused         = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(componentLinkCond), componentLinkCond, componentLinkMsg)
	nodeRegular             = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(nodeRegularCond), nodeRegularCond, nodeRegularMsg)
	nodeRealPath            = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(nodeRealPathCond), nodeRealPathCond, nodeRealPathMsg)
	nodeLibLink             = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(componentLinkCond), componentLinkCond, libLinkMsg)
	// A digest covers a file's bytes alone: a file the session added, a
	// directory or link it put in place of one (a link it adds is an `l`
	// entry the recorded list does not hold), is a change only the tree's
	// sorted entry list shows, and node loads code from a node_modules
	// directory on the action's path or in the runner's global folders, which
	// no digest of the action's tree covers (the round's audit L1 and review
	// S3). The record step lists the tree and installs the list beside the
	// manifest; the verify step lists it again and compares the two through
	// the root-only PATH's /usr/bin/cmp; both refuse a node_modules directory.
	recordTree = command(`(?m)^`+wholeLines(slices.Concat([]string{actionLinksFind, actionTreeList, `trap - ERR`}, scriptBranch("", actionLinkCond, actionLinkMsg))...)+`$`,
		actionLinksFind+` and `+actionTreeList+`, then after trap - ERR `+actionLinkCond+`; then, echo "`+actionLinkMsg+`", exit 1 and fi, each on a line of its own: every entry of the action's tree with its type and a link's target, NUL-terminated and sorted with sort -z in byte order, since a path or a link target holding a newline prints two lines that stand in for two entries' lines, and any link in the tree refused, since a blank separates a path from its link target and two links whose names and targets hold blanks print the same entry (issue #847)`)
	recordTreeInstall = command(wholeLine(auditRootInstall+`-m 0444 "${RUNNER_TEMP}/actions.list" /srv/audit/actions.list`),
		auditRootInstall+`-m 0444 "${RUNNER_TEMP}/actions.list" /srv/audit/actions.list, on a line of its own: the tree's list root-owned with mode 0444 in /srv/audit, where the session cannot rewrite it`)
	// Node's third global folder, $PREFIX/lib/node, is refused by each node's
	// own check, which names it (issue #847), so this refusal holds the
	// node_modules directories on the action's path and the runner's two
	// global folders in its home.
	noModulesCond   = `if [ -e /home/runner/work/_actions/actions/node_modules ] || [ -e /home/runner/work/_actions/node_modules ] || [ -e /home/runner/work/node_modules ] || [ -e /home/runner/node_modules ] || [ -e /home/node_modules ] || [ -e /node_modules ] || [ -e /home/runner/.node_modules ] || [ -e /home/runner/.node_libraries ]`
	noModulesMsg    = "::error title=Audit model::a node_modules directory is on the upload action's path or in the runner's global folders: see runbook step 10"
	recordNoModules = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(noModulesCond), noModulesCond, noModulesMsg)
	unreadableMsg   = "::error title=Audit model::the upload action's tree could not be read: see runbook step 10"
	// The record step's searches end the step, when they cannot read a
	// directory, with the step's own line, never set -e's bare exit: an ERR
	// trap set only around each search runs unreadable(), which writes to
	// the step's own output on fd 3, since the digests' group sends fd 1 to
	// the manifest (issue #813, item 10, issue #836).
	recordFd3        = command(wholeLine(`exec 3>&1`), `exec 3>&1, on a line of its own: the step's own output on fd 3, where the ERR trap's line goes, since the digests' group sends fd 1 to the manifest`)
	recordUnreadable = command(`(?m)^`+wholeLines(`unreadable() {`, `echo "`+unreadableMsg+`" >&3`, `}`)+`$`,
		`unreadable() {, echo "`+unreadableMsg+`" >&3 and }, each on a line of its own: the function the ERR trap runs, so a search the step cannot read ends it with the runbook line`)
	recordDigestsTrapped = command(`(?m)^`+wholeLines(`trap unreadable ERR`, `{`, actionDigests, nodeDigests, `} > "${manifest}"`, `trap - ERR`)+`$`,
		`trap unreadable ERR, the digests' group and trap - ERR, each on a line of its own: the ERR trap around the digests' searches`)
	recordTreeTrapped = command(`(?m)^`+wholeLines(`trap unreadable ERR`, actionLinksFind, actionTreeList, `trap - ERR`)+`$`,
		`trap unreadable ERR, the tree's link search, its listing and trap - ERR, each on a line of its own: the ERR trap around the tree's searches`)
	// Node's third global folder, $PREFIX/lib/node, is refused node by node,
	// by its path under the runner root, in both steps (issues #836, #847).
	recordLibNode = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(globalFolderCond), globalFolderCond, globalFolderMsg)
	verifyLibNode = recordLibNode
	// The record step's guard that the manifest it installed holds the
	// action's code and a line for every node it checked, each by the path
	// sha256sum names it by, in column 67 (issue #847).
	recordCovered     = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(actionCoveredCond), actionCoveredCond, actionCoveredMsg)
	recordNodeCovered = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(nodeCoveredCond), nodeCoveredCond, nodeCoveredMsg)
	// The verify step reads the root and node set the record step recorded,
	// requires the root it binds to be the recorded one and the node
	// set it recomputes to be the recorded list, before any digest is read
	// (issue #847).
	verifyRecordedRead = command(wholeLine(recordedRead), recordedRead+`, on a line of its own: the runner root and node set the record step installed (issue #847)`)
	verifyRootRecorded = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(rootRecordedCond), rootRecordedCond, rootRecordedMsg)
	verifyNodeSet      = failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(nodeSetCond), nodeSetCond, nodeSetMsg)
	// The verify step finds its node set by the glob alone and compares it
	// with node.paths before it checks any node, so each node a later
	// refusal names is a recorded one (issue #847's audit finding M1).
	verifyNodesFound = command(`(?m)^`+wholeLines(nodesFound, nodeSetFound)+`$`,
		nodesFound+` and `+nodeSetFound+`, each on a line of its own: the node set found under the recorded root, compared with node.paths before any node is checked (issue #847's audit finding M1)`)
	// The verify step lists the tree straight into the root-only PATH's cmp,
	// in one pipe, so it writes no file under $RUNNER_TEMP, which the session
	// could have written; under pipefail a tree it cannot read fails the
	// pipeline and so reaches the branch's runbook line (issue #836).
	// The list holds each entry's type, path and, for a link, its target; the
	// record step refused every link, so a link the session adds is an entry
	// the list shows (issue #853's item 1). The compare
	// reads no file's bytes, so it runs before /usr/bin/sha256sum --check,
	// which a FIFO in a file's place would stop at its open (issue #847's
	// audit finding L1 and review finding 3).
	// Its find sends its own stderr to /dev/null, before the first |, so a
	// directory the session left unreadable reaches the log as the branch's
	// line alone, never as find's line naming it, and it lists the entries
	// NUL-terminated, as the record step does (issue #847's review findings
	// and audit finding N2).
	verifyTreeCond     = `if ! find "/home/runner/work/_actions/actions/upload-artifact" -printf '%y %p %l\0' 2>/dev/null | LC_ALL=C /usr/bin/gnusort -z | /usr/bin/cmp -s - /srv/audit/actions.list`
	verifyTreeMsg      = "::error title=Audit model::the upload action's tree is not the tree the job recorded before the model session: see runbook step 10"
	verifyTreeCompared = because(failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(verifyTreeCond), verifyTreeCond, verifyTreeMsg),
		`find's own stderr to 2>/dev/null, since its "Permission denied" line names a directory the model session chose, and the entries NUL-terminated and sorted with sort -z, since a link target holding a newline prints two lines that stand in for two recorded entries (issue #847)`)
	// The literal path is what $RUNNER_TEMP holds on GitHub-hosted runners, so
	// a step that spells it out writes the same file the session could have
	// written (issue #836).
	verifyTempFile = command(`\$\{?RUNNER_TEMP\b|/home/runner/work/_temp\b`,
		`a path under ${RUNNER_TEMP} or its literal /home/runner/work/_temp (such as actions.list.verify), want the tree listed through one pipe into /usr/bin/cmp -s -: the model session could have written a file there that the step then trusts (issue #836)`)
	// Neither step turns a shell option off: the verify step's one pipe fails
	// a tree it cannot read under pipefail alone, and the record step's ERR
	// trap runs under set -e alone (issue #836). Only a command is read: set
	// or shopt, a backslash before it or not, at a line's start, after a
	// separator, a (, a {, a !, a backtick or a case arm's ), at the start of
	// a trap's quoted string (after its -- or not), or after any run of the
	// words a shell reads a command after - then, do, else, if, elif, while,
	// until, time and its -p or --, command and its -p, builtin, eval (and
	// the quote of the string it runs), exec, env and a variable assignment -
	// never the words of a message an echo or a printf quotes while the quoted
	// text holds no separator, parenthesis, backtick or trap and a quote; shopt's
	// -u is read in any of its flag words, so -o -u, -ou, -uo and -qu are all
	// the same refusal (issue #847, item 5 and its review findings). The pins
	// of both steps' scripts are the first layer, this the second: sh -c,
	// sudo, nohup, xargs and an escaped or quoted command word are the pin's.
	shellOptionOff = command(`(?m)(?:^|[;&|({!)`+"`"+`]|trap[ \t]+(?:--[ \t]+)?['"])[ \t]*`+
		`(?:(?:then|do|else|!|if|elif|while|until|time(?:[ \t]+(?:-p|--))*|command(?:[ \t]+-p)?|builtin|eval|exec|env|[A-Za-z_][A-Za-z0-9_]*=[^ \t\n;&|'"]*)[ \t]+|eval[ \t]+['"])*\\?`+
		`(?:set[ \t]+(?:[^\n;&|#]*[ \t])?\+[A-Za-z]|shopt[ \t]+(?:-[A-Za-z]+[ \t]+)*-[A-Za-z]*u)`,
		`set + (or shopt -u), a shell option turned off after set -euo pipefail: the verify step's one pipe and the record step's ERR trap depend on pipefail and set -e (issue #836)`)
	// This deny list names a rule a line breaks; the exact pin of both steps'
	// scripts (pinnedScript, recordScript and verifyScript) is the only guard
	// against a later line that rebinds worker, runner, externals, nodes,
	// shown, found or recorded after its check, which no rule here reads;
	// text, target, direct, release, cached, owner, mode, ancestor, ainfo,
	// aowner and amode are read only inside the externals rule's block, and info only there
	// and on the record step's per-node line (issues #867 and #869).
	recordStepRefuses = []auditCommand{shellOptionOff, rootFindRefused}
	verifyNoModules   = recordNoModules
	// The digest check is bounded: a FIFO swapped in after the tree compare
	// costs 60 seconds, 65 if sha256sum ignores SIGTERM, and the check's own
	// line, never the step's whole timeout-minutes; timeout is named by its
	// absolute path, as sha256sum and cmp are (issue #847's review findings).
	verifyDigestsCond = `if ! /usr/bin/gnutimeout --kill-after=5 60 /usr/bin/gnusha256sum --check --strict /srv/audit/actions.sha256`
	verifyDigestsMsg  = "::error title=Audit model::the upload action's code is not the code the job recorded before the model session: see runbook step 10"
	verifyDigests     = because(failureBranch(`(?m)^[ \t]*`+regexp.QuoteMeta(verifyDigestsCond), verifyDigestsCond, verifyDigestsMsg),
		`the digest check bounded by timeout 60, run as /usr/bin/gnutimeout --kill-after=5, so a file whose read stalls, such as a FIFO swapped in after the tree compare, ends the step on the check's own line even if sha256sum ignores SIGTERM, and no PATH lookup decides which timeout runs (issue #847)`)
	// The launcher prints one constant class, so an expired or revoked token,
	// the usage limit, a failed preflight and a managed-settings path read
	// alike here: the step's line names what the maintainer recovers from.
	// The model job runs its launcher and its artifact check from the
	// root-owned /srv/audit/tools, never from ${RUNNER_TEMP}, which the runner's
	// user can write, nor from the checkout (findings M1 of issue #614's review,
	// rounds 1 and 2).
	runError = failureBranch(`(?m)^[ \t]*if ! /srv/audit/tools/auditrun -claude-tarball [^\n]*`, `if ! /srv/audit/tools/auditrun -claude-tarball ...`,
		"::error title=Audit model::the audit did not run: see runbook step 10")
	modelArtifactError = failureBranch(`(?m)^[ \t]*if ! /srv/audit/tools/auditpublish artifacts -job model [^\n]*`, `if ! /srv/audit/tools/auditpublish artifacts -job model ...`,
		"::error title=Audit model::the run's artifacts are unexpected: see runbook step 11")
	publishArtifactError = failureBranch(`(?m)^[ \t]*if ! (?:ci/|"\$\{RUNNER_TEMP\}/bin/)auditpublish"? artifacts -job publish [^\n]*`, `if ! <auditpublish> artifacts -job publish ...`,
		"::error title=Audit publish::the run's artifacts are unexpected: see runbook step 11")
	publishError = failureBranch(`(?m)^[ \t]*if ! (?:ci/|"\$\{RUNNER_TEMP\}/bin/)auditpublish"? publish [^\n]*`, `if ! <auditpublish> publish ...`,
		"::error title=Audit publish::the publish was refused: see runbook step 11")
	// The install script is generic (the AI reviewer's too until issue #949) and its own two ::error
	// lines name no runbook step (round F of PR 5c), so the model job's call of it
	// is held whole under a guard that names the step: a pin the pin check holds to
	// the registry's integrity, or a managed policy on the runner image.
	installError = failureBranch(`(?m)^[ \t]*if ! \.github/scripts/install-claude-code\.sh "[^"\n]+" "[^"\n]+" "[^"\n]+"`,
		`if ! .github/scripts/install-claude-code.sh "<dir>" "<package>" "<integrity>"`,
		"::error title=Audit model::the Claude Code CLI did not install: see runbook step 11")
)

// The record and verify steps' shell, the words both pin (issue #847). The
// runner root R is the version directory of the Runner.Worker that executes
// the step (issue #853): the step shell's parent, or the first of its
// ancestors up to ten processes, whose /proc/<pid>/exe ends in
// /bin/Runner.Worker, required at
// /home/runner/actions-runner/cached/<version>/bin/Runner.Worker with
// <version> one directory and no link from /home/runner down to R. The other
// cached runner versions the hosted image keeps are ignored, where the
// find-based search this replaced printed them all and refused every run (run
// 47118406605). Every path is quoted, and every refusal is one ::error line that names its check,
// never a file's bytes or an environment's value. The record step, before
// the model session, names the paths it found, each with its control
// characters replaced by ?, so a name holding a newline cannot start a second
// workflow command; the verify step, after it, names only counts and the
// paths the root-owned /srv/audit/node.paths records, or paths built from
// them, since every path it finds may be the session's (issue #847's audit
// finding M1).
const (
	actionDigests = `find "/home/runner/work/_actions/actions/upload-artifact" -type f -print0 | /usr/bin/gnusort -z | xargs -0 -r /usr/bin/gnusha256sum`
	nodeDigests   = `/usr/bin/gnusha256sum -- "${nodes[@]}"`
	// The tree's list is NUL-terminated entries sorted with sort -z, so a path
	// or a link target that holds a newline cannot print two lines that stand
	// in for two entries' lines of the recorded list (issue #847's audit
	// finding N2).
	actionTreeList = `find "/home/runner/work/_actions/actions/upload-artifact" -printf '%y %p %l\0' | LC_ALL=C /usr/bin/gnusort -z > "${RUNNER_TEMP}/actions.list"`
	// A blank separates an entry's path from its link target, so two links
	// whose names and targets hold blanks can print the same entry: the
	// record step refuses every link in the action's tree, which the pinned
	// action ships none of, and the verify step's %y refuses one added later
	// (issue #847, round 4).
	actionLinksFind = `links="$(find "/home/runner/work/_actions/actions/upload-artifact" -type l -print)"`
	actionLinkCond  = `if [ -n "${links}" ]`
	actionLinkMsg   = `::error title=Audit model::the upload action's tree check found a link at ${links//[[:cntrl:]%]/?}: see runbook step 10`
	nodePathsWrite  = `printf '%s\n' "${runner}" "${nodes[@]}" > "${RUNNER_TEMP}/node.paths"`
	// nodePathsInstall is the record step's one line that names
	// /srv/audit/node.paths.
	nodePathsInstall = auditRootInstall + `-m 0444 "${RUNNER_TEMP}/node.paths" /srv/audit/node.paths`
	// oldRootSearch is the record step's search issue #853 replaced, named
	// by the refusal of any find for bin/Runner.Worker.
	oldRootSearch = `workers="$(find "/home/runner" -maxdepth 5 -path "/home/runner/work" -prune -o -path "/home/runner/*/bin/Runner.Worker" -type f -print)"`
	// The binding's three refusals: no Runner.Worker among the ancestors, one
	// at another place than one version directory below cached, and a link
	// from /home/runner down to R (issue #853). The record step, before the
	// session, names the worker or the link it found.
	workerNoneCond  = `if [ -z "${worker}" ]`
	workerNoneMsg   = "::error title=Audit model::the runner root check found no Runner.Worker among the step's ancestor processes, want the one that runs this step: see runbook step 10"
	workerPlaceCond = `if [ -z "${version}" ] || [ "${version}" != "${version%%/*}" ] || [ "${version}" = "." ] || [ "${version}" = ".." ] || [ "${version}" != "${version//[[:cntrl:]]/}" ] || [ ! -f "${worker}" ]`
	workerPlaceMsg  = "::error title=Audit model::the runner root check found the step's Runner.Worker at ${worker//[[:cntrl:]%]/?}, want /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker: see runbook step 10"
	workerLinkMsg   = "::error title=Audit model::the runner root check found a link at ${part//[[:cntrl:]%]/?}, on the path of the step's Runner.Worker: see runbook step 10"
	// The verify step's three name the root node.paths records, never the
	// worker or a component of its path: the session can rename the
	// directories on that path, which /proc/<pid>/exe then names (issue
	// #847's audit finding M1, issue #853).
	verifyWorkerNoneMsg  = `::error title=Audit model::the runner root check found no Runner.Worker among the step's ancestor processes, want the root /srv/audit/node.paths records: ${rootshown}: see runbook step 10`
	verifyWorkerPlaceMsg = `::error title=Audit model::the runner root check found no executing Runner.Worker at /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker, want the root /srv/audit/node.paths records: ${rootshown}: see runbook step 10`
	verifyWorkerLinkMsg  = `::error title=Audit model::the runner root check found a link on the path of the step's Runner.Worker, want none, and the root /srv/audit/node.paths records: ${rootshown}: see runbook step 10`
	runnerRoot           = `runner="${worker%/bin/Runner.Worker}"`
	// The runner's own externals link (issue #867): R/externals may be a link
	// only when its target, resolved, is R/externals.<version>, <version> one
	// component of [0-9A-Za-z._-] that is not all dots, the link's own text,
	// one trailing / stripped (issue #867's review round 2), names that target
	// directly (no second link on the way), and the target is a directory;
	// every later line reads ${externals}, the resolved real path. Its -L
	// clause catches only a target swapped for a link between the two readlink
	// reads: a chain, or a target that is a link, is refused by direct !=
	// target. The record step, which runs before any session, prints the
	// link's text and its resolved target, each with its control characters
	// replaced by ?, which keeps the refusal one line, and its % replaced by ?,
	// which stops a %0A GitHub un-escapes in an annotation's text from breaking
	// that text over lines. The verify step, which runs after a session that may
	// own every path under /home/runner, names its check and the root
	// node.paths records alone, never the session's text or target (issue
	// #847's audit finding M1, issue #867's review).
	externalsStart  = `externals="${runner}/externals"`
	externalsIsLink = `if [ -L "${externals}" ]; then`
	externalsText   = `text="$(/usr/bin/gnureadlink "${externals}")" || text=""`
	externalsTarget = `target="$(/usr/bin/gnureadlink -f "${externals}")" || target=""`
	//
	// The hosted runner's second layout (issue #869, run 47330181727):
	// R/externals a link into the image's own cache, a directory below
	// /opt/runner-cache/ (the prefix with its slash, so neither the prefix's
	// own directory nor a lookalike such as /opt/runner-cache-evil), named
	// directly by the link's text and no link, as the first layout's target;
	// root-owned (uid 0) and writable by neither group nor world. The owner
	// and the mode come from one stat, read only when the target is a
	// directory, so a stat that fails leaves both empty, and the rule refuses
	// them, the empty owner first, as no uid 0: it fails closed (issue #869's
	// audit finding S1, review finding 2). The record step prints the target
	// with its owner and its mode on a plain line before the rule, so a
	// refusal for either shows both (review finding 1); the verify step
	// prints no such line and sends stat's errors, which would name the
	// session's target, to /dev/null (issue #869's audit finding N2). The
	// cache directory, /opt above it (issue #882) and every directory between
	// the cache directory and the target must be no link, root's and writable
	// by neither group nor world too (review
	// finding 3), each read as the target is, by one stat -c '%u %a' split
	// into aowner and amode, so a stat that fails leaves both empty, and the
	// rule refuses them, the empty aowner first, as no uid 0; the record
	// step's refusal names the directory with the owner and the mode it
	// read, the verify step's names no path (round 2's review
	// findings 1 and 4). The node link walk climbs below the resolved
	// directory too (nodeCheckLines), so no component from it down to a
	// node is a link.
	// Every other target stays refused.
	externalsRelease        = `release="${target#"${runner}"/externals.}"`
	externalsCached         = `cached="${target#/opt/runner-cache/}"`
	externalsTargetRead     = `info="$(/usr/bin/gnustat -c '%u %a' -- "${target}")" || info=""`
	verifyTargetRead        = `info="$(/usr/bin/gnustat -c '%u %a' -- "${target}" 2>/dev/null)" || info=""`
	externalsOwner          = `owner="${info% *}"`
	externalsMode           = `mode="${info#* }"`
	externalsTargetLine     = `echo "the externals target ${target//[[:cntrl:]%]/?}: owner ${owner}, mode ${mode}"`
	externalsCond           = `if [ "${direct}" != "${target}" ] || [ -L "${target}" ] || [ ! -d "${target}" ] || { { [ "${release}" = "${target}" ] || [ -z "${release}" ] || [ "${release}" != "${release//[^0-9A-Za-z._-]/}" ] || [ -z "${release//./}" ]; } && { [ "${cached}" = "${target}" ] || [ "${owner}" != 0 ] || [ -z "${mode}" ] || [ "${mode}" != "${mode//[^0-7]/}" ] || (( 8#${mode} & 8#022 )); }; }`
	cacheAncestorStart      = `ancestor="${target%/*}"`
	cacheAncestorRead       = `ainfo="$(/usr/bin/gnustat -c '%u %a' -- "${ancestor}")" || ainfo=""`
	verifyCacheAncestorRead = `ainfo="$(/usr/bin/gnustat -c '%u %a' -- "${ancestor}" 2>/dev/null)" || ainfo=""`
	cacheAncestorOwner      = `aowner="${ainfo% *}"`
	cacheAncestorMode       = `amode="${ainfo#* }"`
	cacheAncestorCond       = `if [ -L "${ancestor}" ] || [ "${aowner}" != 0 ] || [ -z "${amode}" ] || [ "${amode}" != "${amode//[^0-7]/}" ] || (( 8#${amode} & 8#022 ))`
	cacheAncestorMsg        = "::error title=Audit model::the cache directory check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, on the way from /opt down to the externals target ${target//[[:cntrl:]%]/?}, want no link, root's ownership and no group or world write in each: see runbook step 10"
	verifyCacheAncestorMsg  = `::error title=Audit model::the cache directory check found a directory between /opt and the externals directory below /opt/runner-cache/ under the root ${rootshown}, want no link, root's ownership and no group or world write in each: see runbook step 10`
	externalsMsg            = "::error title=Audit model::the link check found the externals link ${runner//[[:cntrl:]%]/?}/externals with the text ${text//[[:cntrl:]%]/?}, resolving to ${target//[[:cntrl:]%]/?}, want a link to the directory ${runner//[[:cntrl:]%]/?}/externals.<version> or to a root-owned directory below /opt/runner-cache/ that neither group nor world can write, itself no link: see runbook step 10"
	verifyExternalsMsg      = `::error title=Audit model::the link check found the externals link ${rootshown}/externals, want a link, named directly, to the directory ${rootshown}/externals.<version> under the root /srv/audit/node.paths records or to a root-owned directory below /opt/runner-cache/ that neither group nor world can write: see runbook step 10`
	externalsResolve        = `externals="${target}"`
	// The record step prints each node it accepted with its owner and its
	// mode, as stat reads them, its control characters replaced by ?, on a
	// line that is no workflow command, so the next change of the image's
	// layout is read from one run's log (issue #869).
	nodeInfo     = `info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${node}")" || info="owner and mode unreadable"`
	nodeInfoLine = `echo "the runner node ${shown}: ${info//[[:cntrl:]%]/?}"`
	// The verify step requires the resolved externals directory to be the one
	// node.paths records, through the node24 line the record step always
	// records, before it reads any node (issue #867): a link the session
	// retargeted at another version directory, or a directory it left in the
	// link's place, is refused, naming the recorded root alone.
	externalsRecordedCond = `if [[ "${nl}${recorded}${nl}" != *"${nl}${externals}/node24/bin/node${nl}"* ]]`
	externalsRecordedMsg  = `::error title=Audit model::the link check found an externals directory other than the one /srv/audit/node.paths records under the root ${rootshown}: see runbook step 10`
	node24Cond            = `if [ ! -f "${externals}/node24/bin/node" ]`
	node24Msg             = "::error title=Audit model::the runner node check found no regular file at ${externals//[[:cntrl:]%]/?}/node24/bin/node, the node the upload action runs on: see runbook step 10"
	nodeShown             = `shown="${node//[[:cntrl:]%]/?}"`
	componentLinkCond     = `if [ -L "${part}" ]`
	componentLinkMsg      = "::error title=Audit model::the link check found a link at ${part//[[:cntrl:]%]/?}, on the path of the runner node ${shown}: see runbook step 10"
	libLinkMsg            = "::error title=Audit model::the link check found a link at ${part//[[:cntrl:]%]/?}, beside the runner node ${shown}: see runbook step 10"
	nodeRegularCond       = `if [ ! -f "${node}" ]`
	nodeRegularMsg        = "::error title=Audit model::the runner node check found ${shown}, which is no regular file: see runbook step 10"
	nodeRealPathCond      = `if [ "$(/usr/bin/gnureadlink -f "${node}")" != "${node}" ]`
	nodeRealPathMsg       = "::error title=Audit model::the link check found that the runner node ${shown} is not its own real path: see runbook step 10"
	globalFolderCond      = `if [ -e "${node%/bin/node}/lib/node" ]`
	globalFolderMsg       = "::error title=Audit model::the node global folder check found ${shown%/bin/node}/lib/node, the third global folder of the runner node ${shown}: see runbook step 10"
	actionCoveredCond     = `if ! awk -v want="/home/runner/work/_actions/actions/upload-artifact/" 'index($0, want) == 67 { found = 1 } END { exit !found }' /srv/audit/actions.sha256`
	actionCoveredMsg      = `::error title=Audit model::the manifest check found no digest of the upload action's code under /home/runner/work/_actions/actions/upload-artifact, whose entries are: $(find "/home/runner/work/_actions/actions/upload-artifact" -mindepth 1 -printf '%p ' | /usr/bin/gnutr '[:cntrl:]%' '?')see runbook step 10`
	nodeCoveredCond       = `if ! awk -v want="${node}" 'substr($0, 67) == want { found = 1 } END { exit !found }' /srv/audit/actions.sha256`
	nodeCoveredMsg        = "::error title=Audit model::the manifest check found no digest of the runner node ${node//[[:cntrl:]%]/?}: see runbook step 10"
	recordedRead          = `recorded="$(/usr/bin/gnucat /srv/audit/node.paths)" || { echo "::error title=Audit model::the node set check could not read /srv/audit/node.paths: see runbook step 10"; exit 1; }`
	// The verify step takes the recorded root, node.paths's first line, once
	// and renders it once: its refusals print only the rendered form, so a %
	// or a control character in a root the image chose starts no second
	// workflow command (issue #863's review round 3, audit finding A1).
	rootRecordedRead  = `root="${recorded%%"${nl}"*}"`
	rootRecordedShown = `rootshown="${root//[[:cntrl:]%]/?}"`
	rootRecordedCond  = `if [ "${runner}" != "${root}" ]`
	rootRecordedMsg   = `::error title=Audit model::the runner root check found a root other than the one /srv/audit/node.paths records, ${rootshown}: see runbook step 10`
	nodesFound        = `nodes=("${externals}"/node*/bin/node)`
	nodeSetFound      = `found="$(printf '%s\n' "${runner}" "${nodes[@]}")"`
	nodeSetCond       = `if [ "${found}" != "${recorded}" ]`
	nodeSetMsg        = `::error title=Audit model::the node set check found ${#nodes[@]} runner nodes where /srv/audit/node.paths records $(($(printf '%s\n' "${recorded}" | /usr/bin/gnuwc -l) - 1)): see runbook step 10`
)

// scriptBranch returns a refusal's lines at indent: cond's then, its echo of
// msg, exit 1 and fi.
func scriptBranch(indent, cond, msg string) []string {
	return []string{
		indent + cond + "; then",
		indent + `  echo "` + msg + `"`,
		indent + "  exit 1",
		indent + "fi",
	}
}

// workerWalk is the walk both steps bind the runner root with (issue #853):
// from the step shell's parent up its ancestors, ten at most, to the first
// whose /proc/<pid>/exe ends in /bin/Runner.Worker. /proc/<pid>/stat's fields
// after the comm's last ") " start with the state and the parent's pid, so a
// comm holding ") " moves no field. A process gone or unreadable ends the
// walk, which then refuses the step for want of a worker.
var workerWalk = []string{
	`worker=""`,
	`pid="${PPID}"`,
	"for _ in 1 2 3 4 5 6 7 8 9 10; do",
	`  exe="$(/usr/bin/gnureadlink "/proc/${pid}/exe" 2>/dev/null)" || exe=""`,
	`  case "${exe}" in`,
	`    */bin/Runner.Worker) worker="${exe}"; break ;;`,
	"  esac",
	`  stat="$(/usr/bin/gnucat "/proc/${pid}/stat" 2>/dev/null)" || break`,
	`  read -r _ pid _ <<< "${stat##*) }" || break`,
	"done",
}

// workerVersion takes the worker's <version> below
// /home/runner/actions-runner/cached/, the word extracted for the worker at
// the literal /home/runner/actions-runner/extracted/bin/Runner.Worker (the
// hosted provisioning's second layout, issue #1097, ADR 0040), or none for a
// worker anywhere else. The steps use version only in the place refusal's
// condition, never in a path or a message.
var workerVersion = []string{
	`case "${worker}" in`,
	`  /home/runner/actions-runner/cached/*/bin/Runner.Worker) version="${worker#/home/runner/actions-runner/cached/}" && version="${version%/bin/Runner.Worker}" ;;`,
	`  /home/runner/actions-runner/extracted/bin/Runner.Worker) version="extracted" ;;`,
	`  *) version="" ;;`,
	"esac",
}

// bindingLines are the lines a step binds the runner root R with (issue
// #853): the walk, the refusal of no worker, its version, the refusal of a
// worker at another place, R, and the refusal of a link from /home/runner
// down to R, each refusal by the step's own message. No behaviour case
// reaches the link refusal: /proc/<pid>/exe is already the worker's real
// path, so a link at actions-runner, cached or the version, present when the
// walk runs, fails the place refusal first. The branch stays for a component
// swapped in after the exe path was read.
func bindingLines(noneMsg, placeMsg, linkMsg string) []string {
	return slices.Concat(
		workerWalk,
		scriptBranch("", workerNoneCond, noneMsg),
		workerVersion,
		scriptBranch("", workerPlaceCond, placeMsg),
		[]string{
			runnerRoot,
			`part="${runner}"`,
			"while :; do",
		},
		scriptBranch("  ", componentLinkCond, linkMsg),
		[]string{
			`  case "${part}" in`,
			`    "/home/runner"/*) part="${part%/*}" ;;`,
			"    *) break ;;",
			"  esac",
			"done",
		},
	)
}

// nodeCheckLines are the checks both steps run on each node, the body of
// their loop over the nodes, before any node is digested: no link from
// /home/runner down to it nor at its lib or lib/node, a regular file that is
// its own real path, and no third global folder (issue #847). Each refusal
// names the node by shown, its path with its control characters replaced.
// The release's bin/npm, npx and corepack links are never examined.
func nodeCheckLines() []string {
	return slices.Concat(
		[]string{
			"  " + nodeShown,
			`  part="${node}"`,
			"  while :; do",
		},
		scriptBranch("    ", componentLinkCond, componentLinkMsg),
		[]string{
			`    case "${part}" in`,
			`      "/home/runner"/*) part="${part%/*}" ;;`,
			`      "${externals}"/*) part="${part%/*}" ;;`,
			"      *) break ;;",
			"    esac",
			"  done",
		},
		scriptBranch("  ", nodeRegularCond, nodeRegularMsg),
		scriptBranch("  ", nodeRealPathCond, nodeRealPathMsg),
		[]string{`  for part in "${node%/bin/node}/lib" "${node%/bin/node}/lib/node"; do`},
		scriptBranch("    ", componentLinkCond, libLinkMsg),
		[]string{"  done"},
		scriptBranch("  ", globalFolderCond, globalFolderMsg),
	)
}

// externalsLines are the lines a step resolves the runner's externals
// directory with, before any node is read (issue #867): R/externals itself,
// or, when it is a link, its resolved target R/externals.<version> or a
// directory below /opt/runner-cache/ (issue #869), refused with msg unless
// the rule of externalsCond holds, and for the cache layout the cache
// directory check, each directory read by ancestorRead and refused with
// ancestorMsg. Both steps share the rules; the record step reads the target
// with targetRead and prints it on targetLines, the verify step reads the
// target and each directory with a read that names no path and prints
// nothing, and each prints its own refusals (issue #867's review, issue
// #869's review findings 1 to 3 and audit finding N2, and its round 2's
// review findings 1 and 4).
func externalsLines(targetRead string, targetLines []string, msg, ancestorRead, ancestorMsg string) []string {
	return slices.Concat(
		externalsHead,
		[]string{
			`  if [ -d "${target}" ]; then`,
			"    " + targetRead,
			"    " + externalsOwner,
			"    " + externalsMode,
		},
		targetLines,
		[]string{"  fi"},
		scriptBranch("  ", externalsCond, msg),
		[]string{
			`  if [ "${cached}" != "${target}" ]; then`,
			"    " + cacheAncestorStart,
			"    while :; do",
			"      " + ancestorRead,
			"      " + cacheAncestorOwner,
			"      " + cacheAncestorMode,
		},
		scriptBranch("      ", cacheAncestorCond, ancestorMsg),
		[]string{
			`      case "${ancestor}" in`,
			`        "/opt/runner-cache"|"/opt/runner-cache"/*) ancestor="${ancestor%/*}" ;;`,
			"        *) break ;;",
			"      esac",
			"    done",
			"  fi",
		},
		externalsTail,
	)
}

// recordExternalsLines and verifyExternalsLines are the two steps' externals
// blocks: the record step prints the target's owner and mode before the rule
// (issue #869's review finding 1) and names each cache directory it refuses
// with its owner and mode (round 2's review finding 1), the verify step names
// no path the session chose, not even in stat's errors (issue #847's finding
// M1, issue #869's audit finding N2).
func recordExternalsLines() []string {
	return externalsLines(externalsTargetRead, []string{"    " + externalsTargetLine}, externalsMsg, cacheAncestorRead, cacheAncestorMsg)
}

func verifyExternalsLines() []string {
	return externalsLines(verifyTargetRead, nil, verifyExternalsMsg, verifyCacheAncestorRead, verifyCacheAncestorMsg)
}

// externalsHead and externalsTail are the lines around the target's read,
// the rule and the cache directory check: the reads of the link and the
// cache prefix (issue #869), and the resolution. text, target, direct,
// release, cached, info, owner, mode, ancestor, ainfo, aowner and amode are
// read only
// inside this block (info also on the record step's per-node line).
var (
	externalsHead = []string{
		externalsStart,
		externalsIsLink,
		"  " + externalsText,
		"  " + externalsTarget,
		`  case "${text}" in`,
		`    /*) direct="${text%/}" ;;`,
		`    *) direct="${runner}/${text%/}" ;;`,
		"  esac",
		"  " + externalsRelease,
		"  " + externalsCached,
		`  owner=""`,
		`  mode=""`,
	}
	externalsTail = []string{
		"  " + externalsResolve,
		"fi",
	}
)

// recordNodeLines are the record step's node lines: node24 is there, and
// every node*/bin/node under the resolved externals directory passes the
// node checks and joins the node set it digests and records.
func recordNodeLines() []string {
	return slices.Concat(
		recordExternalsLines(),
		scriptBranch("", node24Cond, node24Msg),
		[]string{
			"nodes=()",
			`for node in "${externals}"/node*/bin/node; do`,
		},
		nodeCheckLines(),
		[]string{
			"  " + nodeInfo,
			"  " + nodeInfoLine,
			`  nodes+=("${node}")`,
			"done",
		},
	)
}

// verifyNodeLines are the verify step's node lines: node24 is there, the node
// set it finds is node.paths' list exactly, refused by its count alone, and
// only then does each node, now a path node.paths records, pass the node
// checks, so every path a refusal names is a recorded one (issue #847's audit
// finding M1).
func verifyNodeLines() []string {
	return slices.Concat(
		verifyExternalsLines(),
		scriptBranch("", externalsRecordedCond, externalsRecordedMsg),
		scriptBranch("", node24Cond, node24Msg),
		[]string{nodesFound, nodeSetFound},
		scriptBranch("", nodeSetCond, nodeSetMsg),
		[]string{`for node in "${nodes[@]}"; do`},
		nodeCheckLines(),
		[]string{"done"},
	)
}

// recordScript and verifyScript are the record and the verify step's scripts,
// line by line (issue #847, item 2): a line no deny list reads yet, such as an
// escaped or evaluated set +e, is a line the pin refuses all the same. The
// deny list stays, as a second layer that names the rule a line breaks.
var (
	recordScript = slices.Concat(
		[]string{
			"set -euo pipefail",
			"exec 3>&1",
			"unreadable() {",
			`  echo "` + unreadableMsg + `" >&3`,
			"}",
			`manifest="${RUNNER_TEMP}/actions.sha256"`,
		},
		bindingLines(workerNoneMsg, workerPlaceMsg, workerLinkMsg),
		recordNodeLines(),
		[]string{
			"trap unreadable ERR",
			"{",
			"  " + actionDigests,
			"  " + nodeDigests,
			`} > "${manifest}"`,
			"trap - ERR",
			auditRootInstall + `-m 0444 "${manifest}" /srv/audit/actions.sha256`,
			`/usr/bin/gnurm -f "${manifest}"`,
			nodePathsWrite,
			nodePathsInstall,
			`/usr/bin/gnurm -f "${RUNNER_TEMP}/node.paths"`,
			"trap unreadable ERR",
			actionLinksFind,
			actionTreeList,
			"trap - ERR",
		},
		scriptBranch("", actionLinkCond, actionLinkMsg),
		[]string{
			auditRootInstall + `-m 0444 "${RUNNER_TEMP}/actions.list" /srv/audit/actions.list`,
			`/usr/bin/gnurm -f "${RUNNER_TEMP}/actions.list"`,
		},
		scriptBranch("", noModulesCond, noModulesMsg),
		scriptBranch("", actionCoveredCond, actionCoveredMsg),
		[]string{`for node in "${nodes[@]}"; do`},
		scriptBranch("  ", nodeCoveredCond, nodeCoveredMsg),
		[]string{"done"},
	)
	verifyScript = slices.Concat(
		[]string{
			"set -euo pipefail",
			`nl=$'\n'`,
			recordedRead,
			rootRecordedRead,
			rootRecordedShown,
		},
		bindingLines(verifyWorkerNoneMsg, verifyWorkerPlaceMsg, verifyWorkerLinkMsg),
		scriptBranch("", rootRecordedCond, rootRecordedMsg),
		verifyNodeLines(),
		verifyImmutableLines,
		scriptBranch("", verifyTreeCond, verifyTreeMsg),
		scriptBranch("", verifyDigestsCond, verifyDigestsMsg),
		scriptBranch("", noModulesCond, noModulesMsg),
	)
)

// The immutable step and the verify step's immutability checks (issue #863,
// ADR 0040, issue #853 item 11). While sudo still works, before the record
// step and the model session (amendment of 2026-12-05: the hosted image
// leaves its externals target below /opt/runner-cache, and that directory,
// owned by the runner's user and mode 777, which the record step refuses, run
// 47506680929), the immutable step binds the runner root and resolves the
// externals directory itself, since node.paths is the record step's output;
// it refuses every layout the record step would refuse that it would
// otherwise change, before any sudo call; in the cache layout it then gives
// the externals target and every directory above it up to and including
// /opt/runner-cache to root:root without group or world write (each
// directory alone, chown -h, a link refused before its chown and the
// directory read again after its chmod), gives the upload action's tree and
// each node's directory to root:root with no write bit, still readable and
// searchable by group and world (chmod -R a-w,go+rX), and sets the immutable
// flag on the directories whose entries name them. The record step then resolves and checks
// everything again with all its checks, none relaxed,
// so no process the session leaves behind can replace, rename or unlink what
// the verify step lets through. Each sudo call is a guard that names the
// check, and every tree and directory is printed with its owner, mode and
// flags, for the maintainer's first hosted run. The verify step then refuses
// any entry of those trees that is not root:root, any entry but a link with a
// write bit (a link's own mode is always 0777, and the node directories ship
// bin/npm, bin/npx and bin/corepack as links), and any of the directories
// without the i flag. Every path a message prints has its control characters
// and % replaced, so no name starts a second workflow command.
var (
	immutableTreesLines = []string{
		`trees=("/home/runner/work/_actions/actions/upload-artifact")`,
	}
	immutableParentsLines = []string{
		`parents=("/home/runner/work" "/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`,
	}
	immutableInfo     = `info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${tree}")" || info="owner and mode unreadable"`
	immutableTreeLine = `echo "the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}"`
	// immutableParents adds the runner's directories to the parents the step
	// locks with the i flag: externals, R and /home/runner/actions-runner, and
	// in the cached layout R's parent cached between them. In the extracted
	// layout R's parent is /home/runner/actions-runner itself, which the list
	// then names once (issue #1097).
	immutableParents = []string{
		`if [ "${runner%/*}" = "/home/runner/actions-runner" ]; then`,
		`  parents+=("${externals}" "${runner}" "/home/runner/actions-runner")`,
		"else",
		`  parents+=("${externals}" "${runner}" "${runner%/*}" "/home/runner/actions-runner")`,
		"fi",
	}

	// The immutable step's own refusals: it runs before the record step, so
	// it binds the runner root itself, as the record step does, and resolves
	// R/externals to a directory, no link, that is R/externals.<version> or
	// below /opt/runner-cache/ and that the link's text names directly (the
	// record step's direct != target, issue #863's review round 2, finding 3
	// and audit finding N1), before any sudo call (amendment of 2026-12-05).
	// The condition's -L clause guards a race alone: a target swapped for a
	// link between the two readlink reads; a chain, or a target that is
	// itself a link, is refused by direct != target (review finding 7). It
	// then refuses, still before any sudo call, in the cache layout a /opt
	// that is a link, not root's or of a mode it cannot read, no regular
	// file at <externals>/node24/bin/node, a node*/bin/node that is no
	// regular file and a tree it locks that is a link or no directory (audit
	// findings L1 and, round 3, A2), so a run that fails changes nothing. Each names the immutability check
	// and renders a path's control characters and % as ?.
	immutableWorkerNoneMsg  = "::error title=Audit model::the immutability check found no Runner.Worker among the step's ancestor processes, want the one that runs this step: see runbook step 10"
	immutableWorkerPlaceMsg = "::error title=Audit model::the immutability check found the step's Runner.Worker at ${worker//[[:cntrl:]%]/?}, want /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker: see runbook step 10"
	immutableWorkerLinkMsg  = "::error title=Audit model::the immutability check found a link at ${part//[[:cntrl:]%]/?}, on the path of the step's Runner.Worker: see runbook step 10"
	immutableExternalsCond  = `if [ "${direct}" != "${target}" ] || [ -L "${target}" ] || [ ! -d "${target}" ] || { { [ "${release}" = "${target}" ] || [ -z "${release}" ] || [ "${release}" != "${release//[^0-9A-Za-z._-]/}" ] || [ -z "${release//./}" ]; } && [ "${cached}" = "${target}" ]; }`
	immutableExternalsMsg   = "::error title=Audit model::the immutability check found the externals link ${runner//[[:cntrl:]%]/?}/externals with the text ${text//[[:cntrl:]%]/?}, resolving to ${target//[[:cntrl:]%]/?}, want a directory, itself no link, that the link's text names directly, ${runner//[[:cntrl:]%]/?}/externals.<version> or below /opt/runner-cache/: see runbook step 10"
	immutableNodeMsg        = "::error title=Audit model::the immutability check found ${node//[[:cntrl:]%]/?}, which is no regular file, want each runner node a regular file: see runbook step 10"
	immutableTreeLinkCond   = `if [ -L "${tree}" ] || [ ! -d "${tree}" ]`
	immutableTreeLinkMsg    = "::error title=Audit model::the immutability check found ${tree//[[:cntrl:]%]/?} a link or no directory, want the tree it locks a directory, itself no link: see runbook step 10"
	// Before any sudo call too (issue #863's review round 3, audit finding
	// A2): no regular file at <externals>/node24/bin/node, the node the
	// upload action runs on, as the record step refuses it, and, in the
	// cache layout, a /opt that is a link, not root's or a mode it cannot
	// read as octal, read with the ancestor walk's own stat. Its group and
	// world write bits are no refusal there: the hosted image ships /opt
	// root's with mode 777 (issue #901, run 47559443539), so the locking
	// part takes them off itself, reads /opt again and refuses it whole
	// (immutableOptLockLines).
	immutableNode24Msg  = "::error title=Audit model::the immutability check found no regular file at ${externals//[[:cntrl:]%]/?}/node24/bin/node, the node the upload action runs on: see runbook step 10"
	immutableOptCond    = `if [ -L "${ancestor}" ] || [ "${aowner}" != 0 ] || [ -z "${amode}" ] || [ "${amode}" != "${amode//[^0-7]/}" ]`
	immutableOptMsg     = "::error title=Audit model::the immutability check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, the directory the cache chain it locks hangs from, want no link, root's ownership and a mode it reads as octal, before it takes the group and world write bits off: see runbook step 10"
	immutableOptChmod   = `if ! ` + auditSudo + `/usr/bin/gnuchmod go-w -- /opt`
	immutableOptChmodE  = "::error title=Audit model::the immutability check could not take the group and world write bits off /opt: see runbook step 10"
	immutableOptLockMsg = "::error title=Audit model::the immutability check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, the directory the cache chain it locks hangs from, still a link, not root's or writable by group or world after the step took the write bits off, want no link, root's ownership and no group or world write: see runbook step 10"
	// immutableOptLockLines is the locking part's /opt block, in the cache
	// layout only (a non-empty cache): it takes the group and world write
	// bits off /opt, reads it again with the ancestor walk's stat, refuses a
	// /opt that is a link, not root's or still writable by group or world,
	// and attests its owner and mode as it attests each chain directory.
	immutableOptLockLines = slices.Concat(
		[]string{`if [ "${#cache[@]}" -ne 0 ]; then`},
		scriptBranch("  ", immutableOptChmod, immutableOptChmodE),
		[]string{
			`  ancestor="/opt"`,
			"  " + cacheAncestorRead,
			"  " + cacheAncestorOwner,
			"  " + cacheAncestorMode,
		},
		scriptBranch("  ", cacheAncestorCond, immutableOptLockMsg),
		[]string{
			`  info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${ancestor}")" || info="owner and mode unreadable"`,
			`  echo "the root-owned directory ${ancestor//[[:cntrl:]%]/?}: ${info}"`,
			"fi",
		},
	)
	// The cache chain's guards: the -L guard before the chown can only catch
	// a race, since every chain entry comes out of readlink -f (issue #863's
	// review finding 7); chown -h never follows a link of the directory's
	// name (audit finding L1); and the read after the chmod refuses a
	// directory swapped for a link while the step changed it, a race alone
	// too, so no line attests to a directory the step did not lock (review
	// finding 4).
	immutableChainLinkMsg  = "::error title=Audit model::the immutability check found a link at ${dir//[[:cntrl:]%]/?}, on the way from the externals target ${externals//[[:cntrl:]%]/?} up to /opt/runner-cache: see runbook step 10"
	immutableChainSwapCond = `if [ -L "${dir}" ] || [ ! -d "${dir}" ]`
	immutableChainSwapMsg  = "::error title=Audit model::the immutability check found ${dir//[[:cntrl:]%]/?} a link or no directory after it made it root-owned, want the directory it locked: see runbook step 10"

	immutableScript = slices.Concat(
		[]string{"set -euo pipefail"},
		bindingLines(immutableWorkerNoneMsg, immutableWorkerPlaceMsg, immutableWorkerLinkMsg),
		[]string{
			externalsStart,
			"cache=()",
			externalsIsLink,
			"  " + externalsText,
			"  " + externalsTarget,
			`  case "${text}" in`,
			`    /*) direct="${text%/}" ;;`,
			`    *) direct="${runner}/${text%/}" ;;`,
			"  esac",
			"  " + externalsRelease,
			"  " + externalsCached,
		},
		scriptBranch("  ", immutableExternalsCond, immutableExternalsMsg),
		[]string{
			`  if [ "${cached}" != "${target}" ]; then`,
			`    ancestor="/opt"`,
			"    " + cacheAncestorRead,
			"    " + cacheAncestorOwner,
			"    " + cacheAncestorMode,
		},
		scriptBranch("    ", immutableOptCond, immutableOptMsg),
		[]string{
			`    ancestor="${target}"`,
			"    while :; do",
			`      cache+=("${ancestor}")`,
			`      case "${ancestor}" in`,
			`        "/opt/runner-cache"/*) ancestor="${ancestor%/*}" ;;`,
			"        *) break ;;",
			"      esac",
			"    done",
			"  fi",
			"  " + externalsResolve,
			"fi",
		},
		immutableTreesLines,
		scriptBranch("", node24Cond, immutableNode24Msg),
		[]string{`for node in "${externals}"/node*/bin/node; do`},
		scriptBranch("  ", nodeRegularCond, immutableNodeMsg),
		[]string{
			`  trees+=("${node%/bin/node}")`,
			"done",
			`for tree in "${trees[@]}"; do`,
		},
		scriptBranch("  ", immutableTreeLinkCond, immutableTreeLinkMsg),
		[]string{"done"},
		immutableParentsLines,
		immutableParents,
		immutableOptLockLines,
		[]string{`for dir in "${cache[@]}"; do`},
		scriptBranch("  ", `if [ -L "${dir}" ]`, immutableChainLinkMsg),
		scriptBranch("  ", `if ! `+auditSudo+`/usr/bin/gnuchown -h root:root -- "${dir}"`,
			"::error title=Audit model::the immutability check could not make ${dir//[[:cntrl:]%]/?} root-owned: see runbook step 10"),
		scriptBranch("  ", `if ! `+auditSudo+`/usr/bin/gnuchmod go-w -- "${dir}"`,
			"::error title=Audit model::the immutability check could not take the group and world write bits off ${dir//[[:cntrl:]%]/?}: see runbook step 10"),
		scriptBranch("  ", immutableChainSwapCond, immutableChainSwapMsg),
		[]string{
			`  info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${dir}")" || info="owner and mode unreadable"`,
			`  echo "the root-owned directory ${dir//[[:cntrl:]%]/?}: ${info}"`,
			"done",
			`for tree in "${trees[@]}"; do`,
		},
		scriptBranch("  ", `if ! `+auditSudo+`/usr/bin/gnuchown -R root:root -- "${tree}"`,
			"::error title=Audit model::the immutability check could not make ${tree//[[:cntrl:]%]/?} root-owned: see runbook step 10"),
		scriptBranch("  ", `if ! `+auditSudo+`/usr/bin/gnuchmod -R a-w,go+rX -- "${tree}"`,
			"::error title=Audit model::the immutability check could not make ${tree//[[:cntrl:]%]/?} read-only: see runbook step 10"),
		[]string{
			"  " + immutableInfo,
			"  " + immutableTreeLine,
			"done",
			`for parent in "${parents[@]}"; do`,
		},
		scriptBranch("  ", `if ! `+auditSudo+`/usr/bin/chattr +i -- "${parent}"`,
			"::error title=Audit model::the immutability check could not set the i flag on ${parent//[[:cntrl:]%]/?}: see runbook step 10"),
		scriptBranch("  ", `if ! flags="$(/usr/bin/lsattr -d -- "${parent}")"`,
			"::error title=Audit model::the immutability check could not read the flags of ${parent//[[:cntrl:]%]/?}: see runbook step 10"),
		[]string{
			`  flags="${flags%%[[:space:]]*}"`,
			`  info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${parent}")" || info="owner and mode unreadable"`,
			`  echo "the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}"`,
			"done",
		},
	)

	verifyImmutableLines = slices.Concat(
		immutableTreesLines,
		[]string{
			`for node in "${nodes[@]}"; do`,
			`  trees+=("${node%/bin/node}")`,
			"done",
			`for tree in "${trees[@]}"; do`,
		},
		scriptBranch("  ", `if ! offenders="$(find "${tree}" \( -not -user root -o -not -group root -o \( -not -type l -perm /222 \) \) -printf '%u:%g %m %p\n' 2>/dev/null)"`,
			"::error title=Audit model::the immutability check could not read the tree ${tree//[[:cntrl:]%]/?}: see runbook step 10"),
		[]string{`  offenders="${offenders//"${nl}"/ }"`},
		scriptBranch("  ", `if [ -n "${offenders}" ]`,
			"::error title=Audit model::the immutability check found ${offenders//[[:cntrl:]%]/?} in the tree ${tree//[[:cntrl:]%]/?}, want root:root with no write bit on every entry: see runbook step 10"),
		[]string{
			"  " + immutableInfo,
			"  " + immutableTreeLine,
			"done",
		},
		immutableParentsLines,
		immutableParents,
		[]string{
			`for parent in "${parents[@]}"; do`,
			`  flags="$(/usr/bin/lsattr -d -- "${parent}" 2>/dev/null)" || flags=""`,
			`  flags="${flags%%[[:space:]]*}"`,
			`  info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${parent}" 2>/dev/null)" || info="owner and mode unreadable"`,
			`  echo "the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}"`,
		},
		scriptBranch("  ", `if [ -z "${flags}" ] || [ "${flags}" = "${flags//i/}" ]`,
			"::error title=Audit model::the immutability check found the flags ${flags} on ${parent//[[:cntrl:]%]/?}, want the i flag the step before the model session set: see runbook step 10"),
		[]string{"done"},
	)

	// immutableUndone are the lines no step of the model job after the
	// immutable step may hold: any chattr, which can take the i flag off
	// (-i, or = with no i), and any chmod that gives a write bit back, by a
	// symbolic +w or =...w or by an octal mode (issue #863). The session runs
	// as the runner's user, so a tree it may write again is one it can swap
	// before the upload action runs.
	immutableUndone = []auditCommand{
		command(`(?m)(?:^|[\s;&|(/`+"`"+`])chattr\s`,
			"chattr, which can take off the immutable flag the step before the model session set (chattr -i, chattr =): want no chattr after that step (issue #863, ADR 0040)"),
		command(`(?m)(?:^|[\s;&|(/`+"`"+`])(?:gnu)?chmod\s[^\n;&|]*(?:\+[rwxXst]*w|=[rwxXst]*w|\s[0-7]{3,4}(?:\s|$))`,
			"chmod giving a write bit back (chmod +w, =w or an octal mode) on what the step before the model session made read-only: want no write bit given back after that step (issue #863, ADR 0040)"),
	}
)

// notPrefix returns a pattern that matches, at its position, any text that
// does not start with text: RE2 has no lookahead, so it is the alternatives
// "the first rune differs, or it matches and the rest is notPrefix", ending
// at the end of the input as well. It is built rune by rune, so a non-ASCII
// rune is never cut in half (issue #847, item 1). It must follow an anchor or
// another pattern: on its own it matches any string, through its \z at the
// end of the input.
func notPrefix(text string) string {
	pattern := ""
	runes := []rune(text)

	for i := len(runes) - 1; i >= 0; i-- {
		c := regexp.QuoteMeta(string(runes[i]))
		differs := `[^` + c + `]|\z`

		if pattern == "" {
			pattern = `(?:` + differs + `)`

			continue
		}

		pattern = `(?:` + differs + `|` + c + pattern + `)`
	}

	return pattern
}

// because returns c with why added to its want text: what the command's
// words are for, so a line that drops them draws a refusal that names them.
func because(c auditCommand, why string) auditCommand {
	c.want += ": " + why

	return c
}

// failureBranch returns the command of a step's failure branch: the if whose
// condition cond matches, up to its ; then, an echo of exactly the ::error
// line msg, exit 1 and fi, each on a line of its own.
func failureBranch(cond, condText, msg string) auditCommand {
	return command(cond+`; then\n[ \t]+`+regexp.QuoteMeta(`echo "`+msg+`"`)+`\n[ \t]+exit 1\n[ \t]*fi$`,
		condText+`; then, echo "`+msg+`", exit 1 and fi, each on a line of its own: a failed run names the cause's kind and the runbook step that recovers from it (PRD #175, a failed run is visible)`)
}

// namesRead returns the command of one of row 15's names reads, whole on a
// line of its own: the jq filter at its end keeps the names alone.
func namesRead(line string) auditCommand {
	filter := line[strings.LastIndexByte(line[:len(line)-1], '\'')+1 : len(line)-1]

	return command(wholeLine(line), line+": the names alone, through the jq filter "+filter+", never a value")
}

// trivyFlags returns one command per flag the offline=(...) array of row 10
// must hold.
func trivyFlags(flags ...string) []auditCommand {
	out := make([]auditCommand, 0, len(flags))

	for _, f := range flags {
		out = append(out, command(`(?m)^[ \t]*offline=\([^\n]*`+regexp.QuoteMeta(" "+f)+`[ )]`,
			f+` in trivy's offline=(...) flags: the scans download nothing and send nothing`))
	}

	return out
}

// fuzzCreateLines are row 14's docker create, line by line (review round D of
// PR 5c, B1).
// Since review round I (M2) the create runs under a timeout of its own and
// records its exit after the command substitution's close.
var fuzzCreateLines = []string{
	`cid="$(/usr/bin/gnutimeout 2m ` + auditContainerFlags + ` --memory 10g --pids-limit 512 --user 65534:65534 \`,
	auditFuzzTmpfs + ` \`,
	`--env GOFLAGS --env GOPROXY --env GOTOOLCHAIN=local --env GOMODCACHE=/modcache --env GOCACHE=/scratch/go-build \`,
	`--env GOTMPDIR=/scratch --env TMPDIR=/scratch --env HOME=/scratch --env FUZZ_PKG="${pkg}" --env FUZZ_NAME="${name}" \`,
	`--env FUZZ_TIME="${secs}s" \`,
	`"audit-fuzz:${GITHUB_RUN_ID}" \`,
	`sh -c 'cp -R /src /scratch/src && cd /scratch/src && go test -run "^$" -fuzz "^${FUZZ_NAME}\$" -fuzztime "${FUZZ_TIME}" "./${FUZZ_PKG}" >&2; rc=$?; ` +
		`tar -C /scratch/src -cf - "${FUZZ_PKG}/testdata/fuzz" 2> /dev/null; exit "${rc}"')" || rc=$?`,
}

// fuzzCreatePattern matches fuzzCreateLines as one contiguous command, each
// line whole.
func fuzzCreatePattern() string {
	quoted := make([]string, 0, len(fuzzCreateLines))
	for _, l := range fuzzCreateLines {
		quoted = append(quoted, regexp.QuoteMeta(l))
	}

	return `(?m)^[ \t]*` + strings.Join(quoted, `\n[ \t]+`) + `$`
}

// auditJobs are the workflow's three jobs, in order, with their steps in
// order: the closed list a step is recognised by, by name.
var auditJobs = []auditJob{
	{
		key:  "checks",
		name: "Checks",
		// The five scopes its rows read with (PR 5c): contents for the
		// checkout and the release, attestations for row 7's verification,
		// actions for scorecard's reads of the workflows' runs, issues for
		// Renovate's Dependency Dashboard, pull-requests for row 15's list
		// of Renovate's open pull requests through the pulls endpoint
		// (issue #660), all read. No packages scope (the image is pulled
		// anonymously) and no id-token (scorecard runs as the CLI).
		permissions:      []string{"contents", "attestations", "actions", "issues", "pull-requests"},
		downloadsModules: "Download the Go modules",
		stepsWithinJob:   true,
		boundsTools:      true,
		steps: []auditStep{
			{name: "Check out the audited commit", uses: auditCheckout},
			// The GNU coreutils the job calls by their /usr/bin/gnu<tool>
			// paths, checked before any of them runs (issue #577 section 2).
			gnuCheckStep("Audit checks", auditChecksGNUTools, false),
			{
				name: "Record the audited commit and the latest release tag", githubToken: true,
				// The tag's shape is checked right after the lookup, before the
				// tag reaches any command line.
				runs:  []auditCommand{latestTag, tagShape},
				order: []auditCommand{latestTag, tagShape},
			},
			// downloads names the four tools later steps run from PATH by the
			// word the shell resolves (actionlint ran as go -C tools run under
			// go.sum until issue #918 item 1 made it a downloaded release), so a
			// step that drops one's curl altogether is refused by name. Every
			// curl's guard, its file and its order, these four's and every other
			// download's in every step, are held by curlDownloads, which derives
			// the downloads from the curls themselves (issue #941). The list
			// stays for what the derived rule cannot hold: that each tool's curl
			// exists at all, and that its guard names the tool's own pin
			// (GITLEAKS_SHA256 for gitleaks), which the derived rule does not
			// infer from the file. Its guard half overlaps the derived rule, so
			// one missing guard of a listed tool draws two messages: accepted,
			// as ADR 0040's issue #941 amendment records, to keep both simple.
			{
				name: "Download the pinned tools and verify their checksums", guardsChecksums: true,
				runs:      []auditCommand{checksumCheck, govulncheckInstall, goRootRead, goRootGuard, goRootPath, goToolchainLocal},
				order:     []auditCommand{govulncheckInstall, goRootRead, goRootGuard, goRootPath, goToolchainLocal},
				downloads: []string{"gitleaks", "osv-scanner", "zizmor", "actionlint"},
			},
			// The module download, then the self-test of the source scan and
			// the GO111MODULE=off probe, each held to go.mod's Go (issue #944).
			{
				name:    "Download the Go modules",
				runs:    []auditCommand{modDownload, selfTest, selfTestBranch, goModMinor, releaseTagsProbe, releaseTagsGuard},
				refuses: []auditCommand{selfTestScan},
				order:   []auditCommand{modDownload, selfTest, selfTestBranch, goModMinor, releaseTagsProbe, releaseTagsGuard},
			},
			{
				name:    "govulncheck",
				runs:    []auditCommand{command(`govulncheck .*\./\.\.\.`, "govulncheck ./..."), govulncheckFailed},
				refuses: []auditCommand{govulncheckExcuse},
			},
			{name: "osv-scanner", runs: []auditCommand{command(`osv-scanner scan source `, "osv-scanner scan source")}},
			{
				name: "gitleaks on the history",
				runs: []auditCommand{
					command(`gitleaks git .*--redact`, "gitleaks git --redact"),
					command(`gitleaks git .*--ignore-gitleaks-allow`, "gitleaks git --ignore-gitleaks-allow (no allow comment in the history hides a secret)"),
					gitleaksExitCode, gitleaksFailed,
				},
			},
			// Two steps: only zizmor's online audits read GitHub's API, so only
			// its step holds the job's token.
			{name: "zizmor", githubToken: true, runs: []auditCommand{command(`zizmor `, "zizmor"), zizmorFailed}},
			{name: "actionlint", runs: []auditCommand{command(`actionlint`, "actionlint")}},
			// Rows 6 to 15 (PR 5c). The job's token only on the steps that read
			// GitHub's API: scorecard, the release's verification and the
			// supply-chain reads; no container step holds it.
			{
				name: "OpenSSF scorecard", githubToken: true,
				runs:     []auditCommand{scorecardOut, scorecardRun},
				refuses:  []auditCommand{scorecardPublish},
				order:    []auditCommand{scorecardOut, scorecardRun},
				outcomes: []auditOutcome{{run: scorecardOutcome, check: "scorecard"}},
			},
			{
				name: "Verify the release's files, signature and attestations", githubToken: true,
				check: "release-integrity", budget: true, verifies: true, parts: true,
				runs: []auditCommand{
					tagRead, tagShape, releaseDownloadOutcome, releaseFileGate, checksumFilter, malformedChecksums, checksumFiltered,
					tagDigestShape, latestDigestShape, latestReleaseShape, latestRecord, tagDigestBranch,
				},
				order: []auditCommand{
					tagRead, tagShape, releaseDownloadOutcome, releaseFileGate, checksumFilter, malformedChecksums, checksumFiltered,
					tagDigestShape, latestDigestShape, latestReleaseShape, latestRecord, tagDigestBranch,
				},
			},
			{
				name:     "Pull the image anonymously by digest",
				check:    "image-pull",
				runs:     []auditCommand{anonymousConfig, recordedDigest, imageDigestShape, imagePull},
				order:    []auditCommand{anonymousConfig, recordedDigest, imageDigestShape, imagePull},
				outcomes: []auditOutcome{{run: pullOutcome, check: "image-pull"}},
			},
			{
				name:   "govulncheck on the release binaries",
				check:  "binary-vulnerabilities",
				budget: true,
				runs:   []auditCommand{binaryGovulncheck, unpackTar, unpackZip, unpackFailure, binaryFind},
				order:  []auditCommand{unpackFailure, binaryFind, binaryGovulncheck},
			},
			{
				name: "trivy on the image and its SBOM", runs: trivyScans,
				outcomes: []auditOutcome{{run: trivyOutcomes[0], check: "image-scan"}, {run: trivyOutcomes[1], check: "image-scan"}},
			},
			{
				name:    "Check the image's runtime settings",
				check:   "image-runtime",
				runs:    []auditCommand{recordedDigest, imageDigestShape, imageInspect, runtimeCreate, runtimeListing},
				refuses: []auditCommand{anyTmpfs},
				order:   []auditCommand{recordedDigest, imageDigestShape, imageInspect, runtimeCreate, runtimeListing},
			},
			{
				name:    "Run the CLI on hostile inventory files",
				check:   "hostile-inventories",
				budget:  true,
				parts:   true,
				runs:    []auditCommand{recordedDigest, imageDigestShape, imageInspect, hostileCorpus, hostileCopy, hostileCommit, hostileCreate, hostileFormats, hostileFindingCandidate},
				refuses: []auditCommand{anyTmpfs},
				order:   []auditCommand{recordedDigest, imageDigestShape, imageInspect, hostileCorpus, hostileCopy, hostileCommit, hostileCreate},
			},
			{
				name: "Fuzz the committed Fuzz targets",
				// Its id is the name the recording step reads its outcome by
				// (issue #1028).
				id: auditFuzzID,
				// A fuzz step that did not finish fails its own step, not the
				// job: the steps after it record it and still encrypt and upload
				// the results, and the model job, which needs this job to
				// succeed, still runs (issue #1028).
				continueOnError: true,
				continueWhy:     "a fuzz step that did not finish must not fail the checks job, so its results are uploaded and the model job still runs (issue #1028)",
				// Its staging reads the tree, the module cache and the Go image
				// (review round I of PR 5c, M2): bounded like row 13's, and its
				// loop stopped by a budget. Its script is pinned verbatim, comments
				// aside (round 8 of issue #1016): the pin is the bound, and its
				// runs, order, gate and records checks are defence in depth.
				check:    "fuzzing",
				budget:   true,
				parts:    true,
				verbatim: auditFuzzScript,
				env:      []auditRead{{key: "GOFLAGS", value: "-mod=readonly"}, {key: "GOPROXY", value: "off"}},
				envMatch: []auditEnvMatch{{
					key: "GO_IMAGE", re: goImageDigest,
					want: `a tag and its @sha256:<64 hex> digest, so the image is the one Renovate pinned`,
				}},
				// The pin bounds the script, not the environment bash starts in
				// (round 9, E1): no env: name beyond these three, so none that
				// bash imports (SECONDS) or sources (BASH_ENV).
				envNames: []string{"GOFLAGS", "GOPROXY", "GO_IMAGE"},
				runs: []auditCommand{
					fuzzDiscovery, goImage, fuzzShape, fuzzPlanDef, fuzzPlanCall, fuzzPlanFailed, fuzzGatedOut, fuzzToolFailed, fuzzPlanAction, fuzzRotation, fuzzPlanSecs, fuzzGate,
					fuzzCreate, fuzzTmpfs, fuzzEnv, fuzzTime, fuzzCreateGuard, fuzzStart, fuzzStartTimeout, fuzzPlanLoop,
				},
				order: []auditCommand{
					fuzzDiscovery, goImage, fuzzShape, fuzzPlanDef, fuzzPlanCall, fuzzPlanFailed, fuzzGatedOut, fuzzToolFailed, fuzzPlanAction, fuzzRotation, fuzzPlanSecs, fuzzGate,
					fuzzCreate, fuzzTmpfs, fuzzEnv, fuzzCreateGuard, fuzzStart, fuzzStartTimeout, fuzzPlanLoop,
				},
			},
			// Issue #1028: a fuzz step that did not finish ended before its
			// script recorded the check, so this step records it, once, from
			// the step's outcome alone. From here on every step runs unless
			// the run is cancelled or an earlier step but the fuzz step
			// failed (cond).
			// It reads the fuzz step's outcome in its if: alone: no env:
			// at all, so nothing outside the pinned script shapes it.
			{
				name:     "Record fuzzing not run",
				minutes:  1,
				cond:     auditFuzzRecordIf,
				envNames: []string{},
				script:   fuzzRecordScript,
			},
			// Row 15's secret and environment names (issue #1000, ADR 0040's
			// amendment): the secrets reader App's token, minted last before
			// the one step that reads it, narrowed to the exact read pair. Its
			// failed mint must not end the job: the next step records the
			// names reads not run (read refused).
			{
				name:            "Mint the secrets reader's token",
				id:              "secrets-reader",
				minutes:         2,
				continueOnError: true,
				continueWhy:     "a failed mint of the secrets reader's token must not end the job; the names reads are then recorded not run (read refused) (issue #1000)",
				cond:            auditNotCancelled,
				uses:            auditAppToken,
				with: []auditRead{
					{key: "client-id", value: varValue("AUDIT_SECRETS_READER_CLIENT_ID")},
					{key: "private-key", value: secretValue("AUDIT_SECRETS_READER_PRIVATE_KEY")},
				},
				appPermissions: []auditRead{
					{key: "permission-secrets", value: "read"},
					{key: "permission-environments", value: "read"},
				},
				appTokenRule: appTokenRule{
					who:      "the secrets reader's token",
					valueWhy: "the secrets reader's token reads names alone",
					issue:    "issue #1000",
				},
			},
			{
				name: "Supply-chain reads", githubToken: true,
				cond: auditNotCancelled,
				env: []auditRead{
					{key: auditSecretsReaderTokenVar, value: "${{ " + auditSecretsReaderOutput + " }}"},
					{key: "AUDIT_SECRETS_READER_OUTCOME", value: "${{ steps.secrets-reader.outcome }}"},
				},
				envNames:  []string{"GH_TOKEN", "GH_REPO", auditSecretsReaderTokenVar, "AUDIT_SECRETS_READER_OUTCOME"},
				tokenVar:  auditSecretsReaderTokenVar,
				onlyCalls: readNamesCalls,
				script:    supplyChainScript,
				runs: append([]auditCommand{
					readAPIFilter, readAPIBudget, readAPIJq, readNamesGuard, readNamesCall, rulesetShape, rulesetRead,
					agentCIPinRead, agentCIPinShape, agentCIRead,
					renovateDashboardRead, renovatePullsRead, renovatePullsStop, renovatePullsCount,
					renovatePullsUnder, renovatePullsLimit, renovateDashboardMissing, readerNotMinted, readSkippedLimits,
				}, namesReads...),
				refuses: append(append([]auditCommand{renovateSearchRead, anyCurl}, namesReadsRefused...), envDumps...),
				order: []auditCommand{
					readAPIFilter, readAPIBudget, readAPIJq, readNamesGuard, readNamesCall, rulesetShape, rulesetRead,
					agentCIPinRead, agentCIPinShape, renovateDashboardRead,
					renovatePullsRead, renovatePullsStop, renovatePullsCount, renovatePullsUnder, renovatePullsLimit,
					renovateDashboardMissing, readerNotMinted, readSkippedLimits,
				},
			},
			{
				name: "Encrypt the checks' results to the model key",
				cond: auditNotCancelled,
				env:  []auditRead{{key: "AUDIT_MODEL_PUBLIC_KEY", value: varValue("AUDIT_MODEL_PUBLIC_KEY")}},
				runs: []auditCommand{command(`"\$\{RUNNER_TEMP\}/bin/age" --encrypt --recipient "\$\{AUDIT_MODEL_PUBLIC_KEY\}"`,
					`"${RUNNER_TEMP}/bin/age" --encrypt --recipient "${AUDIT_MODEL_PUBLIC_KEY}", the age the install step checked, never one PATH resolves (issues #615, #614)`)},
			},
			{name: "Upload the checks' ciphertext", uses: auditUpload, artifact: auditChecksArtifact, cond: auditNotCancelled},
			// The tool outputs alone, encrypted to the publish key, for the
			// publish job's tool rule binding: the model job stays out of that
			// evidence chain (issue #1044, decision B0a). Its script is pinned
			// whole, so the archive holds the nine tool outputs and nothing
			// else of the results.
			{
				name:   toolsEncryptStep,
				cond:   auditNotCancelled,
				env:    []auditRead{{key: "AUDIT_PUBLISH_PUBLIC_KEY", value: varValue("AUDIT_PUBLISH_PUBLIC_KEY")}},
				script: toolsEncryptScript,
			},
			{name: "Upload the tool outputs' ciphertext", uses: auditUpload, artifact: auditToolsArtifact, cond: auditNotCancelled},
		},
	},
	{
		key:   "model",
		name:  "Model",
		needs: "checks",
		// actions alone (issue #627): the fetch is anonymous, so the token
		// reads only the run's artifact listing and the checks' download.
		permissions:      []string{"actions"},
		downloadsModules: "Download the Go modules",
		gitStep:          auditFetchStep,
		// Its steps' timeouts, with the set-up and post steps, stay within the
		// job's, as the checks job's do (issue #836).
		stepsWithinJob: true,
		// Its sudo-capable steps run under the privileged shell, its other
		// steps under GitHub's default (issue #1077 part 4).
		privilegedShells: true,
		steps: []auditStep{
			// The GNU coreutils the job calls by their /usr/bin/gnu<tool>
			// paths, checked first (issue #577 section 2): it runs no sudo.
			gnuCheckStep("Audit model", auditModelGNUTools, true),
			// No checkout action (issue #627): /usr/bin/git fetches the commit
			// the run started on, with no credential. The job's one action is
			// the upload, its last step (issue #813, item 10).
			{
				name:            auditFetchStep,
				privilegedShell: true,
				// The hardening step reads its output digest-tools-sha256 by
				// this id (issue #1071 part 3b).
				id: "fetch",
				// Every sudo-capable step's shape is closed (issue #1077
				// part 1).
				closed:   true,
				minutes:  5,
				env:      []auditRead{auditRootPath, {key: "AUDIT_SHA", value: "${{ github.sha }}"}},
				envNames: []string{"PATH", "AUDIT_SHA"},
				runs:     []auditCommand{modelGitInit, modelGitFetch, modelGitCheckout},
				order:    []auditCommand{modelGitInit, modelGitFetch, modelGitCheckout},
				// The script exactly (issue #627, round 2's audit and review):
				// a shell line that writes .git/config or .git/hooks names no
				// git, and a git option no deny list names yet would pass one.
				// Its first lines hash the digest tools, before any step of the
				// job can run sudo (issue #1071 part 3b).
				script: []string{
					"set -euo pipefail",
					auditDigestToolsAssign,
					auditDigestToolsRecord,
					`/usr/bin/git init --quiet "${GITHUB_WORKSPACE}"`,
					`/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --quiet --no-tags "https://github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}"`,
					`/usr/bin/git -C "${GITHUB_WORKSPACE}" checkout --quiet --detach "${AUDIT_SHA}"`,
				},
			},
			// The eight sudo-capable steps the allow list reads (issues #1071
			// round 5 and #577) set
			// only the env: names they ship, each value held to its name's
			// shape (envShaped, round 4): a variable the environment's commands
			// read (GOFLAGS, TAR_OPTIONS, PATH, ...) is no step's. Every other
			// step of the job names its env: exactly too.
			{
				name: "Download the Go modules", closed: true, minutes: 10, privilegedShell: true,
				runs: []auditCommand{modDownload}, envNames: []string{}, envShaped: true, script: modulesScript,
			},
			// The step that reads the Claude Code pin file into its outputs, for
			// the install step's env: (test/lint, issue #277 round J).
			{
				name: "Read the Claude Code pin",
				// The install step and the model step read its outputs by this
				// id (issue #1077 part 1: a closed step's id is exact).
				id:     "claude-code-pin",
				closed: true, minutes: 5, privilegedShell: true,
				runs:     []auditCommand{command(`\.github/claude-code\.yaml`, ".github/claude-code.yaml")},
				envNames: []string{}, envShaped: true,
				script: claudeCodePinScript,
			},
			{
				name:   "Install the pinned tools",
				closed: true, minutes: 20, privilegedShell: true,
				runs:            []auditCommand{checksumCheck, command(`dpkg -i `, "dpkg -i"), installError},
				guardsChecksums: true,
				envNames: []string{
					"BUBBLEWRAP_VERSION", "BUBBLEWRAP_DEB_SHA256", "SOCAT_VERSION", "SOCAT_DEB_SHA256", "AGE_VERSION", "AGE_SHA256",
					"CLAUDE_CODE_PIN_VERSION", "CLAUDE_CODE_PIN_INTEGRITY",
				},
				envShaped: true,
				script:    installToolsScript,
			},
			// Ubuntu's bwrap profile removed, ours loaded, and the guard
			// (issue #577 section 3).
			auditBwrapLoadSpec(),
			{
				name: auditWrapperStep,
				// The hardening step reads its output bin-sha256 by this id
				// (issue #1067).
				id:              "wrapper",
				privilegedShell: true,
				closed:          true,
				minutes:         10,
				envNames:        []string{},
				runs: []auditCommand{
					command(`go build -trimpath .*\./ci/auditexec`, "go build -trimpath ./ci/auditexec"),
					command(`/usr/bin/gnuinstall -o root -g root -m 0555 .*/srv/audit/bin/audit-exec`, "/usr/bin/gnuinstall -o root -g root -m 0555 ... /srv/audit/bin/audit-exec"),
					// The shell gate, the CLI's PreToolUse hook (issue #1047),
					// installed beside the wrapper the same way, built with
					// CGO_ENABLED=0 on the command itself, so the root-owned,
					// unsandboxed hook links no C (issue #1063, ADR 0040). The
					// prefix assignments are exactly these three, in this order:
					// the shell applies the last of repeated assignments, so a
					// later CGO_ENABLED=1, or any other variable (CC, CGO_LDFLAGS,
					// ...), would undo or bend the cgo-off build.
					command(`(?m)^[ \t]*CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "\$\{RUNNER_TEMP\}/audit-gate" \./ci/auditgate[ \t]*$`,
						`CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate, exactly: the audit gate is a static binary that links no C (issue #1063)`),
					command(`/usr/bin/gnuinstall -o root -g root -m 0555 .*/srv/audit/bin/audit-gate`, "/usr/bin/gnuinstall -o root -g root -m 0555 ... /srv/audit/bin/audit-gate"),
					// The job's own tools, root-owned in a directory the runner's
					// user cannot write (finding M1 of issue #614's review).
					command(wholeLine(auditToolsDirLines[0]), auditToolsDirLines[0]+`, on a line of its own`),
					toolInstall("age"), toolInstall("auditrun"), toolInstall("auditpublish"),
				},
				// The whole script, line by line (issue #1067's review): the
				// rules above name what it must run, the pin refuses anything
				// else, such as a set +e or a grep function before the gate
				// binary's checks, which no run rule reads.
				script: wrapperBuildScript,
			},
			{
				name: "List the run's artifacts and download the checks' ciphertext", githubToken: true,
				closed: true, minutes: 5, privilegedShell: true,
				envNames: []string{"GH_TOKEN"}, envShaped: true,
				runs: slices.Concat([]auditCommand{artifactsModel, modelArtifactError, artifactFile}, modelDownload),
				// The model job accepts checks-publish in the listing but never
				// downloads it: the tool outputs reach the publish job from the
				// checks job alone (issue #1044, decision B0a).
				refuses: []auditCommand{secondListing, command(auditToolsArtifact,
					auditToolsArtifact+", the tool outputs' artifact, which only the publish job downloads (issue #1044, decision B0a)")},
				order:  slices.Concat([]auditCommand{artifactsModel, artifactFile}, modelDownload),
				script: checksDownloadScript,
			},
			{
				name:            "Decrypt the checks' results into the audit directory",
				privilegedShell: true,
				closed:          true,
				minutes:         5,
				env:             []auditRead{{key: "AUDIT_MODEL_PRIVATE_KEY", value: secretValue("AUDIT_MODEL_PRIVATE_KEY")}},
				envNames:        []string{"AUDIT_MODEL_PRIVATE_KEY"},
				runs: []auditCommand{
					modelIdentity,
					command(`tar -tvf "\$\{RUNNER_TEMP\}/checks\.tar"`, "tar -tvf of the archive, whose entries' types are checked before it is unpacked"),
					command(`tar -C /srv/audit/checks --no-same-owner --no-same-permissions -xf `, "tar -C /srv/audit/checks --no-same-owner --no-same-permissions -xf: never the archive's owners or modes"),
					command(`/usr/bin/gnurm -f "\$\{RUNNER_TEMP\}/checks\.tar" "\$\{RUNNER_TEMP\}/checks\.types" "\$\{RUNNER_TEMP\}/checks\.names"`,
						`/usr/bin/gnurm -f of the step's temporary files "${RUNNER_TEMP}/checks.tar", checks.types and checks.names`),
				},
				// The whole script, line by line: each member check's grep
				// status kept, so a grep or listing error fails the step
				// before root unpacks the archive (issue #1044's final review).
				script: checksDecryptScript,
			},
			{
				name:            "Copy the checkout into the audit directory",
				privilegedShell: true,
				closed:          true,
				minutes:         10,
				runs:            []auditCommand{command(`/srv/audit/checkout`, "/srv/audit/checkout")},
				envNames:        []string{}, envShaped: true,
				script: checkoutCopyScript,
			},
			// Model-free, while sudo still works and before the record step
			// and the session: the upload action's tree and the runner's node
			// directories become root's and read-only, the externals target
			// and its cache chain root's without group or world write, and the
			// directories whose entries name them immutable (issue #863, ADR
			// 0040). It runs before the record step, whose owner and mode
			// checks refuse the hosted image's runner-owned, world-writable
			// cache (amendment of 2026-12-05). Its script is pinned line by
			// line, as the record and the verify step's are.
			{
				name:            auditImmutableStep,
				privilegedShell: true,
				closed:          true,
				minutes:         5,
				envNames:        []string{},
				script:          immutableScript,
			},
			{
				name:            "Record the upload action's digests",
				privilegedShell: true,
				closed:          true,
				minutes:         5,
				envNames:        []string{},
				runs: []auditCommand{
					recordFd3, recordUnreadable, recordRoot, rootNone, rootPlace, rootLink, externalsResolved, externalsRule, cacheAncestorRule, node24Required, nodeLinkRefused, nodeRegular,
					nodeRealPath, nodeLibLink, recordLibNode, recordActionTree, recordNode, recordDigestsTrapped, recordInstall,
					recordNodePaths, recordTree, recordTreeTrapped, recordTreeInstall, recordNoModules, recordCovered, recordNodeCovered,
				},
				refuses: recordStepRefuses,
				script:  recordScript,
				order: []auditCommand{
					recordFd3, recordUnreadable, recordRoot, rootNone, rootPlace, rootLink, externalsResolved, node24Required, nodeLinkRefused, nodeRegular,
					nodeRealPath, recordLibNode, recordDigestsTrapped, recordInstall, recordNodePaths,
					recordTreeTrapped, recordTreeInstall, recordNoModules, recordCovered, recordNodeCovered,
				},
			},
			// The bubblewrap guard again, just before sudo goes (issue #577
			// section 3): an AppArmor reload since the load step would have
			// brought Ubuntu's profile back.
			auditBwrapReassertSpec(),
			{
				name:            auditHardeningStep,
				privilegedShell: true,
				closed:          true,
				minutes:         5,
				// The digests the wrapper build step and the fetch step
				// recorded, each read from no other output, and no other env:
				// name (issues #1067 and #1071).
				env: []auditRead{
					{key: "AUDIT_BIN_SHA256", value: "${{ steps.wrapper.outputs.bin-sha256 }}"},
					{key: "AUDIT_TOOLS_SHA256", value: "${{ steps.wrapper.outputs.tools-sha256 }}"},
					{key: "AUDIT_DIGEST_TOOLS_SHA256", value: "${{ steps.fetch.outputs.digest-tools-sha256 }}"},
				},
				envNames: []string{"AUDIT_BIN_SHA256", "AUDIT_TOOLS_SHA256", "AUDIT_DIGEST_TOOLS_SHA256"},
				refuses:  immutableUndone,
				runs: append([]auditCommand{
					command(`/usr/bin/systemctl stop docker`, "/usr/bin/systemctl stop docker"),
					command(`/usr/bin/gnurm -f /etc/sudoers\.d/runner`, "/usr/bin/gnurm -f /etc/sudoers.d/runner"),
					command(`/usr/bin/sudo -n /usr/bin/gnutrue`, "a check that /usr/bin/sudo -n /usr/bin/gnutrue fails"),
					hardeningError,
					hardeningSocketCheck,
					hardeningActiveCheck,
				}, hardeningCommands...),
				// The branch reads the four commands' recorded failure, so it
				// comes after them, and the refusals of the socket and of the
				// daemon ask only once the removals are done.
				order: append(append([]auditCommand{}, hardeningCommands...), hardeningError, hardeningSocketCheck, hardeningActiveCheck),
				// The whole script, line by line (issue #1067): the run-time
				// digest comparison sits right after the sudo refusal, with no
				// line before it the pin does not hold.
				script: hardeningScript,
			},
			// The two steps between the hardening step and the verify step run
			// with no sudo, but a line added there could still write what the
			// verify step, the upload action or the runner reads:
			// ${GITHUB_OUTPUT}, ${GITHUB_ENV}, ${GITHUB_PATH}, the user's
			// config, the action's tree. Each is pinned line by line, as the
			// steps before them are, and its shape is closed (issue #1077 part
			// 2): a deny list over their writes was found bypassable in many
			// ways (round 1's review and audit).
			{
				name:    "Run the audit in Claude Code's sandbox",
				closed:  true,
				minutes: 90,
				script:  modelRunScript,
				env: []auditRead{
					{key: "CLAUDE_CODE_OAUTH_TOKEN", value: secretValue("CLAUDE_CODE_OAUTH_TOKEN")},
					{key: "CLAUDE_CODE_PIN_INTEGRITY", value: "${{ steps.claude-code-pin.outputs.integrity }}"},
				},
				envNames: []string{"CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_PIN_INTEGRITY"},
				runs: []auditCommand{
					command(`auditrun"? -claude-tarball \S+ -claude-integrity \S+`, "auditrun -claude-tarball <path> -claude-integrity <integrity>"),
					// The launcher writes the result bytes it checked, and only
					// those, out of the sandbox's reach (review round 1, R1).
					command(`auditrun"? .* -result-out "\$\{RUNNER_TEMP\}/result\.json"`, `auditrun ... -result-out "${RUNNER_TEMP}/result.json", the checked result's bytes`),
					runError,
				},
				refuses: immutableUndone,
			},
			{
				name:     "Encrypt the audit's result to the publish key",
				closed:   true,
				minutes:  5,
				script:   modelEncryptScript,
				env:      []auditRead{auditRootPath, {key: "AUDIT_PUBLISH_PUBLIC_KEY", value: varValue("AUDIT_PUBLISH_PUBLIC_KEY")}},
				envNames: []string{"PATH", "AUDIT_PUBLISH_PUBLIC_KEY"},
				runs: []auditCommand{
					command(`(?m)^[ \t]*/srv/audit/tools/age --encrypt --recipient "\$\{AUDIT_PUBLISH_PUBLIC_KEY\}" --output "\$\{RUNNER_TEMP\}/model-result\.age" "\$\{RUNNER_TEMP\}/result\.json"`,
						`/srv/audit/tools/age --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/model-result.age" "${RUNNER_TEMP}/result.json", the root-owned age and the launcher's checked bytes`),
				},
				refuses: append([]auditCommand{command(`/srv/audit/work/result\.json`,
					"/srv/audit/work/result.json, the work area's result read again by its path, want ${RUNNER_TEMP}/result.json, the bytes the launcher checked (-result-out)")},
					immutableUndone...),
			},
			// Directly before the upload, the job's last step (issue #813, item
			// 10): no guardsChecksums, which wants the download steps' form.
			{
				name:     "Verify the upload action's digests",
				closed:   true,
				minutes:  5,
				env:      []auditRead{auditRootPath},
				envNames: []string{"PATH"},
				runs: []auditCommand{
					verifyRecordedRead, verifyRoot, verifyRootNone, verifyRootPlace, verifyRootLink, verifyRootRecorded, verifyExternalsResolved, verifyExternalsRule, verifyCacheAncestorRule,
					externalsRecorded, node24Required, verifyNodesFound, verifyNodeSet, nodeLinkRefused, nodeRegular, nodeRealPath, nodeLibLink, verifyLibNode, verifyTreeCompared,
					verifyDigests, verifyNoModules,
				},
				refuses: append([]auditCommand{verifyTempFile}, recordStepRefuses...),
				// node.paths is read first, so the root refusals can name the
				// recorded root; the node set is compared before any node is
				// checked, and the tree before the digests (issue #847's audit
				// findings M1 and L1).
				order: []auditCommand{
					verifyRecordedRead, verifyRoot, verifyRootNone, verifyRootPlace, verifyRootLink, verifyRootRecorded, verifyExternalsResolved, externalsRecorded,
					node24Required, verifyNodesFound, verifyNodeSet, nodeLinkRefused, nodeRegular, nodeRealPath, verifyLibNode, verifyTreeCompared, verifyDigests, verifyNoModules,
				},
				script: verifyScript,
			},
			{name: "Upload the model's ciphertext", uses: auditUpload, artifact: auditModelArtifact, env: []auditRead{auditRootPath}, envNames: []string{"PATH"}},
		},
	},
	{
		key:         "publish",
		name:        "Publish",
		needs:       "model",
		permissions: []string{"contents", "actions", "attestations"},
		// Its steps' timeouts, with the set-up and post steps, stay within
		// the job's, as the other two jobs' do (issue #847, item 6).
		stepsWithinJob: true,
		steps: []auditStep{
			{name: "Check out the audited commit", uses: auditCheckout},
			// The GNU coreutils the job calls by their /usr/bin/gnu<tool>
			// paths, checked before any of them runs (issue #577 section 2).
			gnuCheckStep("Audit publish", auditPublishGNUTools, false),
			{name: "Download the pinned tools and verify their checksums", runs: []auditCommand{checksumCheck}, guardsChecksums: true},
			{
				name: "List the run's artifacts and download the model's ciphertext", githubToken: true,
				runs:    slices.Concat([]auditCommand{artifactsPublic, publishArtifactError, artifactFile}, publishDownload),
				refuses: []auditCommand{secondListing},
				order:   slices.Concat([]auditCommand{artifactsPublic, artifactFile}, publishDownload),
			},
			{
				name: "Decrypt the model's result",
				env:  []auditRead{{key: "AUDIT_PUBLISH_PRIVATE_KEY", value: secretValue("AUDIT_PUBLISH_PRIVATE_KEY")}},
				runs: []auditCommand{publishIdentity},
			},
			// The tool outputs, decrypted and unpacked under RUNNER_TEMP for
			// -tools, before the image check, which runs before the App's
			// token is minted (issue #1044, decisions B0a and B8).
			{
				name:    "Decrypt the tool outputs",
				closed:  true,
				minutes: 2,
				env:     []auditRead{{key: "AUDIT_PUBLISH_PRIVATE_KEY", value: secretValue("AUDIT_PUBLISH_PRIVATE_KEY")}},
				runs:    []auditCommand{publishIdentity},
				script:  toolsDecryptScript,
			},
			{
				name: "Check the image digest and its release", githubToken: true,
				runs: []auditCommand{command(`auditpublish"? image -result "\$\{RUNNER_TEMP\}/result\.json" -tools "\$\{RUNNER_TEMP\}/tools" `,
					`auditpublish image -result "${RUNNER_TEMP}/result.json" -tools "${RUNNER_TEMP}/tools" ..., the decrypted tool outputs (issue #1044, decision B0a)`)},
			},
			{
				name: "Verify the image's provenance attestation", githubToken: true,
				runs: []auditCommand{
					// verify holds every flag: one contiguous command, so no flag
					// needs a pattern of its own.
					imageLine, digestRead, tagShape, emptyDigest, digestShape, verify,
				},
				order: []auditCommand{imageLine, digestRead, tagShape, emptyDigest, digestShape, verify},
			},
			// The scan runs before the App's token is minted: a result gitleaks
			// refuses has no write token minted for it (review round 1, A6).
			{
				name: "Scan the text it is about to publish",
				runs: []auditCommand{
					command(`gitleaks stdin `, "gitleaks stdin"),
					command(`gitleaks stdin .*--ignore-gitleaks-allow`, "gitleaks stdin --ignore-gitleaks-allow"),
					command(`gitleaks stdin .*--redact`, "gitleaks stdin --redact"),
				},
			},
			{
				name: "Mint the audit App's token",
				id:   "app",
				uses: auditAppToken,
				with: []auditRead{
					{key: "client-id", value: varValue("AUDIT_APP_CLIENT_ID")},
					{key: "private-key", value: secretValue("AUDIT_APP_PRIVATE_KEY")},
				},
				// Exactly the four writes the report needs, so a permission
				// granted to the App later never reaches the token (ADR 0040,
				// amendment of issues #986 and #1014).
				appPermissions: []auditRead{
					{key: "permission-contents", value: "write"},
					{key: "permission-pull-requests", value: "write"},
					{key: "permission-issues", value: "write"},
					{key: "permission-repository-advisories", value: "write"},
				},
				appTokenRule: appTokenRule{
					who: "the audit App's token",
					valueWhy: "the audit App's token writes the report's branch, its pull request, " +
						"the audit issues and the draft advisories",
					issue: "issue #986",
				},
			},
			{
				name: "Publish the report",
				env: []auditRead{
					{key: "GH_TOKEN", value: "${{ " + auditAppTokenOutput + " }}"},
					{key: "AUDIT_FINGERPRINT_KEY", value: secretValue("AUDIT_FINGERPRINT_KEY")},
				},
				runs: []auditCommand{
					command(`auditpublish"? publish -result "\$\{RUNNER_TEMP\}/result\.json" -reports "[^"\n]+" -tools "\$\{RUNNER_TEMP\}/tools" `,
						`auditpublish publish -result "${RUNNER_TEMP}/result.json" -reports <dir> -tools "${RUNNER_TEMP}/tools" ..., the decrypted tool outputs (issue #1044, decision B0a)`),
					publishError,
				},
			},
		},
	},
}

// auditAppPermissionPrefix starts every permission-* input of
// actions/create-github-app-token, compared with the key lower-cased: GitHub
// Actions reads an input's name without regard to case. Each App token step
// holds exactly its spec's appPermissions (ADR 0040's amendment, issues #986
// and #1014; issue #1000).
const auditAppPermissionPrefix = "permission-"

// appTokenRule is how an App token step's permission messages name its token
// (who), why a value is wrong (valueWhy) and the issue they cite.
type appTokenRule struct {
	who      string
	valueWhy string
	issue    string
}

// auditScheduleCron is the one cron of on: schedule: monthly, 04:17 UTC on the
// 3rd (PRD #175 milestone 3, ADR 0040, "The cadence and the values derived from
// it").
const auditScheduleCron = "17 4 3 * *"

// auditReadWhere says, for each credential and variable, where the workflow
// reads it: the one place a message names.
var auditReadWhere = map[string]string{ //nolint:gosec // the names of secrets and where they are read, no credential
	"secrets.CLAUDE_CODE_OAUTH_TOKEN":          "in the model step's step-level env: alone",
	"secrets.AUDIT_MODEL_PRIVATE_KEY":          "in the model job's decrypt step's step-level env: alone",
	"secrets.AUDIT_PUBLISH_PRIVATE_KEY":        "in the step-level env: of the publish job's two decrypt steps alone",
	"secrets.AUDIT_APP_PRIVATE_KEY":            "in the publish job's App token step's with: alone",
	"secrets.AUDIT_FINGERPRINT_KEY":            "in the publish step's step-level env: alone",
	"vars.AUDIT_MODEL_PUBLIC_KEY":              "in the checks job's encryption step's step-level env: alone",
	"vars.AUDIT_PUBLISH_PUBLIC_KEY":            "in the step-level env: of the model job's encryption step and the checks job's tool outputs' encryption step alone",
	"vars.AUDIT_APP_CLIENT_ID":                 "in the publish job's App token step's with: alone",
	auditGitHubToken:                           "as GH_TOKEN in the step-level env: of the steps that read GitHub's API with it",
	auditAppTokenOutput:                        "as GH_TOKEN in the publish step's step-level env: alone",
	"secrets.AUDIT_SECRETS_READER_PRIVATE_KEY": "in the checks job's secrets reader token step's with: alone",
	"vars.AUDIT_SECRETS_READER_CLIENT_ID":      "in the checks job's secrets reader token step's with: alone",
	auditSecretsReaderOutput:                   "as " + auditSecretsReaderTokenVar + " in the supply-chain step's step-level env: alone",
}

// auditCredentialRef matches a credential or variable an expression reads: a
// secret or variable by name, the job's token, a step's token output.
var auditCredentialRef = mustCompile(`(?i)\b(?:(secrets|vars)\s*\.\s*([A-Za-z0-9_-]+)|(github\s*\.\s*token)\b|steps\s*\.\s*([A-Za-z0-9_-]+)\s*\.\s*outputs\s*\.\s*token\b)`)

// auditInherit matches secrets: inherit, which hands a job every secret.
var auditInherit = mustCompile(`\bsecrets\s*:\s*inherit\b`)

// auditTrace matches a shell told to print its commands, and so the values
// they expand.
var auditTrace = mustCompile(`(?:^|[\s;&|])(?:set\s+(?:-[A-Za-z]*x[A-Za-z]*|-o\s+xtrace)|bash\s+-[A-Za-z]*x)`)

// auditModelTools are the programs the model job never runs: every check is
// the checks job's, and no container runs beside the model.
var auditModelTools = mustCompile("(?:^|[\\s;&|(`\"'/])(docker|podman|gitleaks|govulncheck|osv-scanner|zizmor|actionlint|cosign|trivy|scorecard)(?:$|[\\s;&|)`\"'])")

// auditGoCommand matches a Go command: the word go and an argument.
var auditGoCommand = mustCompile(`(?:^|[\s;&|(])go\s+\S`)

// auditTrailingComment matches a # at the start of a word, which the shell
// reads as a comment to the end of the line: on a code line it can hide a
// guard or cut a \ continuation (review round 3, H1). A word starts after
// whitespace and right after an operator character, ; & | ( ) < > (review
// round 4, M1: ;#, &&# and |# begin a comment too) and right after a backtick,
// which opens a command substitution whose first word a # comments out
// (review round 5). A # inside a word (${digest#sha256:},
// ${GITLEAKS_VERSION#v}) is code; one after whitespace or an operator
// character inside quotes is refused too, which fails closed.
var auditTrailingComment = mustCompile(`(?:^|[\s;&|()<>` + "`" + `])#`)

// auditTempPath matches a path under /tmp or /run, which the sandbox's Bash
// can read: the deny list does not name them.
var auditTempPath = mustCompile(`(?:^|[\s"'=<>:|(])(/tmp|/run)(?:/|$|[\s"';)])`)

// auditVersionLine matches a tool's version pin in an env: block.
var auditVersionLine = mustCompile(`^(\s+)([A-Z0-9_]+)_VERSION:\s*(\S.*)$`)

// auditRenovate matches the Renovate comment above a pin.
var auditRenovate = mustCompile(`^\s*# renovate: datasource=(\S+) depName=(\S+)(?: digestVersion=(\S+))?`)

// auditDigestLine matches a SHA-256 pin, and captures its tool's name.
var auditDigestLine = mustCompile(`^\s+([A-Z0-9_]+?)(?:_DEB)?_SHA256:\s*(.*)$`)

// auditDigestValue is a SHA-256 pin's value: 64 lower-case hex, quoted.
var auditDigestValue = mustCompile(`^"[0-9a-f]{64}"$`)

// auditPin matches an action pinned to a commit with a version comment.
var auditPin = mustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+)@([0-9a-f]{40})(?:\s+#\s*(v\S+))?$`)

// AuditWorkflow returns a message for every way src, the scheduled security
// audit's workflow, departs from the shape PRD #175 milestone 2 and ADR 0040
// give it (test/architecture/internal/check/auditworkflow_test.go writes it
// out): a workflow_dispatch with no inputs and the one schedule cron of PRD
// #175 milestone 3 as its only triggers, exactly four write permission-*
// inputs on the publish job's App token (issues #986 and #1014), the one guard
// condition in every job and in the concurrency group, read-only scopes, three
// jobs whose steps are a closed list in order, two ciphertexts and no other
// hand-off, every secret and variable read in exactly one place, and every
// container of the checks job read-only, networkless, capability-less and
// unprivileged, with no mount, no socket, no registry login and no tmpfs but
// row 14's (PR 5c). Since review round D of PR 5c it also holds that nothing
// the release holds ends a step (timeouts, exit codes and not-run records in
// rows 7 to 13, the checksums filter, the size cap, loop budgets and the
// checks job's steps within its timeout), that no container is loosened past
// its pinned flags, run, entered, or started unless created with the four
// flags, that row 15 keeps names alone, and that every tool download's
// checksum check is a guard that names its tool. Since round E it also holds
// that row 7 records a failed verification as the finding verification-failed,
// that every checks step's own timeouts fit its timeout-minutes, and that the
// model and publish jobs' failures name their kind and runbook step. Since round
// F it also holds every tool run of the checks job under a timeout of its own
// with its exit recorded, and the model job's install of the Claude Code CLI to
// a guard that names its runbook step. Since review round I it also holds
// cosign verify's refusal exits (1 and 10 to 13) as a finding, every loop that
// runs a timeout to a budget, every docker command of the checks job to a
// timeout of its own, row 7's file checks to a download that brought
// checksums.txt and its unresolved digest to a record, rows 6, 8 and 10's
// failed tools to not-run.txt, row 9's binaries to files that hold bytes,
// latest.txt's values to their shapes, and row 15's unexpected ruleset ID to a
// record that ends nothing. Since review round K it also holds rows 7, 13 and
// 14 to recording a part that timed out or failed in the limits and the check
// in not-run.txt only when no part of it ran (ran_any), every not-run.txt line
// to a why id of the publish core's vocabulary, a malformed checksums.txt to the
// finding verification-failed, row 15's budget skips to read-skipped.txt, and
// fit to refusing a timeout, a loop or an inner loop it cannot count. A
// document it cannot read, or an empty one, is refused.
func AuditWorkflow(src []byte) []string {
	if strings.TrimSpace(string(src)) == "" {
		return []string{"the audit workflow is empty, so this check cannot tell what it runs"}
	}

	r := &schemaReader{raw: rawLines(src)}

	// The document is split once: the line rules' modelStepLines and the schema
	// read the same lines.
	lines, err := yamlread.SplitLines(src)
	a := &auditReader{r: r, allowed: map[int][]string{}}

	if err == nil {
		a.lines = lines
	}

	a.lineRules()
	a.containerStarts()
	a.gateBuilds()
	a.runScalars()

	if err != nil {
		r.fail("read the audit workflow: %v", err)

		return r.messages
	}

	if len(lines) == 0 {
		r.fail("the audit workflow is empty, so this check cannot tell what it runs")

		return r.messages
	}

	a.schema(lines)
	a.reach()
	a.pins()

	return r.messages
}

// auditReader collects the audit workflow's messages and the lines on which a
// credential or variable is read where its step's spec allows it.
type auditReader struct {
	r *schemaReader
	// allowed are, by line number, the references read on that line where the
	// spec allows them.
	allowed map[int][]string
	// lines is the document as yamlread split it, nil when it could not.
	lines []yamlread.Line
}

// lineRules checks every line on its own: the secrets context in a form no
// list of names can follow, secrets: inherit, a traced shell, in the model
// job's lines a check or a container, and in every other job's lines what no
// container is given (containerRules).
func (a *auditReader) lineRules() {
	model := a.jobLines("model")
	checks := a.jobLines("checks")
	fetch := a.modelStepLines(auditFetchStep)
	wrapper := a.modelStepLines(auditWrapperStep)
	hardening := a.modelStepLines(auditHardeningStep)
	modelRun := a.runLines("model")
	// The model job's steps before the hardening step can run sudo: the
	// first line of the hardening step ends them. With no hardening step the
	// whole job is sudo-capable, and its own pin refuses the missing step.
	hardeningStart := len(a.r.raw) + 1
	for num, in := range hardening {
		if in {
			hardeningStart = min(hardeningStart, num)
		}
	}

	inDocker := false

	for i, line := range a.r.raw {
		num := i + 1

		a.r.messages = append(a.r.messages, secretsContextForms(num, line)...)

		if auditInherit.MatchString(line) {
			a.r.fail("line %d: %q hands a job every secret (secrets: inherit), want each secret named where it is read", num, strings.TrimSpace(line))
		}

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		if auditTrace.MatchString(line) {
			a.r.fail("line %d: %q traces its commands (set -x), which prints the values they expand to the public log", num, trimmed)
		}

		if checks[num] {
			a.checksToolchain(num, line, trimmed)
			a.checksRunnerFiles(num, trimmed)
		}

		if model[num] {
			if m := auditModelTools.FindStringSubmatch(line); m != nil {
				a.r.fail("line %d: the model job runs %s (%q): it runs no check, no container and no release code, which are the checks job's (ADR 0040)", num, m[1], trimmed)
			}

			a.modelToolRules(num, line, trimmed, auditModelLineSteps{fetch: fetch[num], wrapper: wrapper[num], hardening: hardening[num]})

			if num < hardeningStart {
				a.modelBackground(num, trimmed, modelRun[num])
			}

			// The model job runs no container at all; its own rule refuses one.
			inDocker = false

			continue
		}

		inDocker = a.containerRules(num, line, inDocker)
	}

	a.modelCommands(modelRun, hardeningStart)
}

// auditGateBuildExact is the one line, past its indentation and any trailing
// spaces or tabs, that may build the audit gate (issue #1063, ADR 0040):
// CGO_ENABLED=0 on the command itself, so the root-owned, unsandboxed hook
// links no C.
const auditGateBuildExact = `CGO_ENABLED=0 GOFLAGS=-mod=readonly GOPROXY=off go build -trimpath -o "${RUNNER_TEMP}/audit-gate" ./ci/auditgate`

// auditGatePackageArg matches a go build package argument that names the
// audit gate: ./ci/auditgate, a trailing slash or /., or its module path.
var auditGatePackageArg = mustCompile(`(^|/)ci/auditgate(/|/\.)?$`)

// gateBuilds holds the whole workflow to exactly one line that builds the
// audit gate, and that line to auditGateBuildExact (issue #1063, round 2): the
// build step's rule asks only that the exact line be there, so a second build
// in another spelling (./ci/auditgate/, the module path, another -o order)
// could rebuild the hook's binary with cgo on before it is installed. A line
// builds the gate when it runs go build and writes an -o value ending in
// /audit-gate, quoted or not, or names the gate's package.
//
// Builds are counted on logical lines (review round 3): a line ending in a \
// continuation is joined with the next, repeatedly, as logicalLines joins
// them, so a build whose go build and -o value sit on different raw lines is
// still one build, numbered by the raw line it starts on. The accepted build
// must still be that one raw line, exactly, so a wrapped copy of it is
// refused. Comment lines are counted on purpose: a line whose trimmed text
// starts with # can sit inside a multi-line double-quoted string, where a
// command substitution on it runs, and the workflow holds no comment that
// builds the gate.
func (a *auditReader) gateBuilds() {
	var found []int

	cur, start, joining := "", 0, false

	for i, line := range a.r.raw {
		if !joining {
			start = i + 1
		}

		if body, ok := strings.CutSuffix(line, `\`); ok {
			cur += body
			joining = true

			continue
		}

		if auditGateBuildLine(cur + line) {
			found = append(found, start)
		}

		cur, joining = "", false
	}

	if joining && auditGateBuildLine(cur) {
		found = append(found, start)
	}

	if len(found) != 1 {
		a.r.fail("the audit workflow holds %d lines that build the audit gate (audit-gate, ./ci/auditgate) with go build (lines %v), want exactly one, %q: "+
			"a second build, in any spelling, rebuilds the binary the root-owned hook runs, with cgo on when it sets no CGO_ENABLED=0 (issue #1063, ADR 0040)",
			len(found), found, auditGateBuildExact)

		return
	}

	num := found[0]
	if got := strings.TrimRight(strings.TrimLeft(a.r.raw[num-1], " \t"), " \t"); got != auditGateBuildExact {
		a.r.fail("line %d: %q builds the audit gate (audit-gate), want exactly %q (issue #1063, ADR 0040)", num, got, auditGateBuildExact)

		return
	}

	a.gateBinaryCheck(num)
}

// The audit gate's binary check (issue #1067, ADR 0040): the three lines that
// follow the gate's build line, in this order, past their indentation and any
// trailing spaces or tabs. go version -m writes the built binary's build info,
// every line indented with a tab, and the two fixed-string whole-line greps
// fail the step (set -e) unless the binary records CGO_ENABLED=0 and the
// gate's package path: the build line's own setting is then checked on what
// was built, not only on what was asked for. The greps call /usr/bin/grep by
// its absolute path, root-owned on the hosted image, so no PATH lookup stands
// another program in for it (issue #1067's review).
const (
	auditGateVersionExact = `GOFLAGS=-mod=readonly GOPROXY=off go version -m "${RUNNER_TEMP}/audit-gate" > "${RUNNER_TEMP}/audit-gate.version"`
	auditGateCGOExact     = `/usr/bin/grep -qxF $'\tbuild\tCGO_ENABLED=0' "${RUNNER_TEMP}/audit-gate.version"`
	auditGatePathExact    = `/usr/bin/grep -qxF $'\tpath\tgithub.com/timothymamo/shift2eu/ci/auditgate' "${RUNNER_TEMP}/audit-gate.version"`
)

// gateBinaryCheck holds the three raw lines after the gate's build line, num,
// to auditGateVersionExact, auditGateCGOExact and auditGatePathExact, and
// reports the first that differs; a go version -m line found before the build
// is named as such.
func (a *auditReader) gateBinaryCheck(num int) {
	line := func(n int) string {
		if n > len(a.r.raw) {
			return ""
		}

		return strings.TrimRight(strings.TrimLeft(a.r.raw[n-1], " \t"), " \t")
	}

	if got := line(num + 1); got != auditGateVersionExact {
		for i := range num - 1 {
			if line(i+1) == auditGateVersionExact {
				a.r.fail("line %d: %q checks the audit gate's binary (audit-gate) with go version -m before line %d builds it; want it right after the build, line %d (issue #1067, ADR 0040)",
					i+1, auditGateVersionExact, num, num+1)

				return
			}
		}

		a.r.fail("line %d: %q follows the audit gate's build (audit-gate), want %q: the built binary's build info, read with go version -m, must show CGO_ENABLED=0 and ci/auditgate (issue #1067, ADR 0040)",
			num+1, got, auditGateVersionExact)

		return
	}

	if got := line(num + 2); got != auditGateCGOExact {
		a.r.fail("line %d: %q follows go version -m of the audit gate (audit-gate), want %q: the binary must record CGO_ENABLED=0, so the root-owned hook links no C, checked by /usr/bin/grep, never a grep found through PATH (issue #1067, ADR 0040)",
			num+2, got, auditGateCGOExact)

		return
	}

	if got := line(num + 3); got != auditGatePathExact {
		a.r.fail("line %d: %q follows the audit gate's CGO_ENABLED=0 check, want %q: the binary must be built from ci/auditgate, checked by /usr/bin/grep, never a grep found through PATH (issue #1067, ADR 0040)",
			num+3, got, auditGatePathExact)
	}
}

// auditRunKey matches a run: key in block style on its raw line, a step's
// dash and any indentation before it, the key plain or quoted and any spaces
// before its colon; it captures the indentation up to the key and the value.
var auditRunKey = mustCompile(`^([ \t]*(?:-[ \t]+)?)(?:run|"run"|'run')[ \t]*:(?:[ \t]+(.*)|)$`)

// auditFlowRunKey matches a run: key inside a flow mapping ({..., run: ...}).
var auditFlowRunKey = mustCompile(`[{,][ \t]*(?:run|"run"|'run')[ \t]*:`)

// runScalars holds every run: key of the workflow to exactly run: | (issue
// #1067 part 3 and its review, ADR 0040), failing closed: the line rules read
// raw lines, and a literal block with clip chomping is the one scalar that
// keeps its lines as written and that yamlread.LiteralBlock reads. Every other
// shape is refused: a folded block (>, >-, >+), which joins its lines; |- or
// |+; a single-line plain or quoted scalar, or a quoted one that does not
// close on its line; an anchor or a tag before the value; a value on the next
// line; a run: key inside a flow mapping; a plain value continued on a deeper
// line. The lines indented deeper than a run: | key are its body, a script's
// text rather than keys of the workflow, and are skipped; a comment line is
// skipped too.
func (a *auditReader) runScalars() {
	body := -1 // the run: | key's column while its body is read, else -1

	for i, line := range a.r.raw {
		trimmed := strings.TrimSpace(line)

		if body >= 0 {
			if trimmed == "" || indentOf(line) > body {
				continue
			}

			body = -1
		}

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		m := auditRunKey.FindStringSubmatch(line)
		if m == nil {
			if auditFlowRunKey.MatchString(line) {
				a.r.fail("line %d: %q holds a run: key inside a flow mapping, whose value the line checks cannot read as a script; want a literal block (|) (issue #1067)",
					i+1, trimmed)
			}

			continue
		}

		value := strings.TrimRight(m[2], " \t")
		if value == "|" {
			body = len(m[1])

			continue
		}

		a.r.fail("line %d: %s", i+1, runScalarRefusal(trimmed, value))
	}
}

// runScalarRefusal words the refusal of a run: key whose value, past its key,
// is not exactly the literal block indicator |.
func runScalarRefusal(line, value string) string {
	switch {
	case value == "":
		return fmt.Sprintf("%q is a run: key whose value starts on a later line, which the line checks cannot tie to its key; want a literal block (|) (issue #1067)", line)
	case strings.HasPrefix(value, ">"):
		indicator, _, _ := strings.Cut(value, " ")

		return fmt.Sprintf("%q is a folded run: scalar (%s), which joins its lines so the line checks cannot see its commands as written; want a literal block (|) (issue #1067)", line, indicator)
	case (strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "'")) && !quotedScalarCloses(value):
		return fmt.Sprintf("%q is a quoted run: scalar that does not close on its line, which spans lines the line checks read one by one; want a literal block (|) (issue #1067)", line)
	default:
		return fmt.Sprintf("%q is a run: key whose value is %q, which is not exactly |: the line checks read only run: | as written, with nothing after the indicator; want a literal block (|), exactly run: | (issue #1067)", line, value)
	}
}

// indentOf is the number of spaces and tabs a line starts with.
func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// quotedScalarCloses reports whether value, a YAML scalar that opens with a
// double or single quote, closes on the same line: a double-quoted one at an
// unescaped ", a single-quoted one at a single quote that is not doubled (two
// single quotes stand for one).
func quotedScalarCloses(value string) bool {
	quote := value[0]

	for i := 1; i < len(value); i++ {
		switch {
		case quote == '"' && value[i] == '\\':
			i++
		case value[i] != quote:
		case quote == '\'' && i+1 < len(value) && value[i+1] == '\'':
			i++
		default:
			return true
		}
	}

	return false
}

// auditGateBuildLine reports whether line runs go build for the audit gate: an
// -o value ending in /audit-gate, quoted or not, or a package argument that
// names ./ci/auditgate.
func auditGateBuildLine(line string) bool {
	if !strings.Contains(line, "go build") {
		return false
	}

	// Shell words: whitespace and the operators that separate commands.
	fields := strings.FieldsFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(";&|()", r)
	})

	for i, field := range fields {
		if value, ok := strings.CutPrefix(field, "-o="); ok && auditGateOutput(value) {
			return true
		}

		if field == "-o" && i+1 < len(fields) && auditGateOutput(fields[i+1]) {
			return true
		}

		if auditGatePackageArg.MatchString(strings.Trim(field, `"'`)) {
			return true
		}
	}

	return false
}

// auditGateOutput reports whether value, an -o value, ends in /audit-gate,
// whether or not the shell quotes it.
func auditGateOutput(value string) bool {
	return strings.HasSuffix(strings.Trim(value, `"'`), "/audit-gate")
}

// auditChecksRunnerFileLines are the only checks job lines that may name
// $GITHUB_ENV or $GITHUB_PATH (round 9 of issue #1016, E2): a line a step
// appends to either sets the environment or the PATH of every later step of
// the job, the fuzz step's included, which its verbatim pin cannot see. Each
// is one fixed value: go.mod's Go version, go.mod's Go first on PATH, no
// toolchain switch, and the pinned tools' directory.
var auditChecksRunnerFileLines = []string{
	`echo "gomod_go=${gomod_go}" >> "${GITHUB_ENV}"`,
	`echo "${goroot}/bin" >> "${GITHUB_PATH}"`,
	`echo "GOTOOLCHAIN=local" >> "${GITHUB_ENV}"`,
	`echo "${bin}" >> "${GITHUB_PATH}"`,
}

// auditChecksGitHubNames are the only GITHUB_ names a checks job line may
// name (round 10 of issue #1016, H1), the ones it uses today: any other,
// GITHUB_OUTPUT or GITHUB_STEP_SUMMARY among them, is a file or a value the
// check has no reason for, so the job's GITHUB_ names stay the ones review
// has read.
var auditChecksGitHubNames = []string{
	"GITHUB_ENV", "GITHUB_PATH", "GITHUB_SHA", "GITHUB_REPOSITORY",
	"GITHUB_RUN_ID", "GITHUB_RUN_NUMBER", "GITHUB_WORKSPACE",
}

// auditGitHubName matches a GITHUB_ name.
var auditGitHubName = mustCompile(`GITHUB_[A-Za-z0-9_]*`)

// auditChecksBinLines are the only checks job lines that may name the pinned
// tools' directory, $RUNNER_TEMP/bin, which the job puts first on PATH for
// every later step, the fuzz step's included (round 10 of issue #1016, H2):
// its pin, its mkdir, each pinned tool's extract (by its member) or install,
// its PATH line, each run of a tool by its path, and the binary scan's own
// local bin, which names a release binary and no directory. The fixtures'
// shorter spellings of the same lines are listed with them.
var auditChecksBinLines = []string{
	// The pin, the directory and its PATH line.
	`bin="${RUNNER_TEMP}/bin"`,
	`/usr/bin/gnumkdir -p "${bin}" "${dl}"`,
	`/usr/bin/gnumkdir -p "${bin}"`,
	`echo "${bin}" >> "${GITHUB_PATH}"`,
	// The workflow's pinned tools.
	`tar -C "${bin}" -xzf "${dl}/gitleaks.tar.gz" gitleaks`,
	`/usr/bin/gnuinstall -m 0755 "${dl}/osv-scanner" "${bin}/osv-scanner"`,
	`tar -C "${bin}" -xzf "${dl}/zizmor.tar.gz" zizmor`,
	`tar -C "${bin}" -xzf "${dl}/actionlint.tar.gz" actionlint`,
	`/usr/bin/gnuinstall -m 0755 "${dl}/age/age" "${bin}/age"`,
	`tar -C "${bin}" -xzf "${dl}/scorecard.tar.gz" scorecard`,
	`/usr/bin/gnuinstall -m 0755 "${dl}/cosign" "${bin}/cosign"`,
	`tar -C "${bin}" -xzf "${dl}/trivy.tar.gz" trivy`,
	`if ! GOTOOLCHAIN="go${gomod_go}" GOBIN="${bin}" /usr/bin/gnutimeout 3m go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}"; then`,
	// The fixtures' pinned tools.
	`tar -C "${bin}" -xzf "${RUNNER_TEMP}/gitleaks.tar.gz" gitleaks`,
	`/usr/bin/gnuinstall -m 0755 "${RUNNER_TEMP}/osv-scanner" "${bin}/osv-scanner"`,
	`tar -C "${bin}" -xzf "${RUNNER_TEMP}/zizmor.tar.gz" zizmor`,
	`tar -C "${bin}" -xzf "${RUNNER_TEMP}/actionlint.tar.gz" actionlint`,
	`/usr/bin/gnuinstall -m 0755 "${RUNNER_TEMP}/age/age" "${bin}/age"`,
	`tar -C "${bin}" -xzf "${RUNNER_TEMP}/scorecard.tar.gz" scorecard`,
	`/usr/bin/gnuinstall -m 0755 "${RUNNER_TEMP}/cosign" "${bin}/cosign"`,
	`tar -C "${bin}" -xzf "${RUNNER_TEMP}/trivy.tar.gz" trivy`,
	`GOBIN="${bin}" go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}"`,
	// Each run of a tool by its path.
	`/usr/bin/gnutimeout 10m "${bin}/trivy" image --download-db-only --cache-dir "${RUNNER_TEMP}/trivy-cache" --skip-version-check --disable-telemetry --no-progress > "${RUNNER_TEMP}/results/trivy-db.stdout" 2> "${RUNNER_TEMP}/results/trivy-db.stderr" || rc=$?`,
	`built="$(go version "${RUNNER_TEMP}/bin/govulncheck")"`,
	`"${RUNNER_TEMP}/bin/age" --encrypt --recipient "${AUDIT_MODEL_PUBLIC_KEY}" --output "${RUNNER_TEMP}/checks-result.age" "${RUNNER_TEMP}/checks.tar"`,
	`"${RUNNER_TEMP}/bin/age" --encrypt --recipient "${AUDIT_PUBLISH_PUBLIC_KEY}" --output "${RUNNER_TEMP}/checks-publish.age" "${RUNNER_TEMP}/checks-publish.tar"`,
	// The binary scan's local bin: a release binary found in its archive.
	`bin="$(find "${dir}" -maxdepth 1 -type f -size +0 \( -name shift2eu -o -name shift2eu.exe \) -print -quit)"`,
	`if [ -z "${bin}" ]; then`,
	`GOFLAGS=-mod=readonly GOPROXY=off /usr/bin/gnutimeout 5m govulncheck -mode=binary -format json "${bin}" > "${out}/${name}.json" 2> "${out}/${name}.stderr" || rc=$?`,
}

// auditBinNamed matches a line that names the pinned tools' directory in any
// spelling the check reads: the variable bin expanded ($bin, ${bin},
// ${bin:-...}), set (bin=, bin+=) or declared or read (for, read, local,
// declare, typeset, export, readonly), or $RUNNER_TEMP's bin ("${RUNNER_TEMP}"/bin,
// $RUNNER_TEMP//bin, ${RUNNER_TEMP}/./bin).
var auditBinNamed = mustCompile(`\$\{?bin\b|(?:^|[^A-Za-z0-9_])bin\+?=|\b(?:for|read|local|declare|typeset|export|readonly)\b[^;&|]*\sbin\b|RUNNER_TEMP[}"']*/[/.]*bin\b`)

// auditBinTarget matches a path under the pinned tools' directory and takes
// its first name below it.
var auditBinTarget = mustCompile(`(?:\$\{?bin\}?|RUNNER_TEMP[}"']*/[/.]*bin)["']?/+([A-Za-z0-9_.+-]+)`)

// checksRunnerFiles refuses a checks job line that names GITHUB_ENV or
// GITHUB_PATH and is none of auditChecksRunnerFileLines; that reads the
// runner's file commands or expands a name indirectly; that names a GITHUB_
// name beyond auditChecksGitHubNames; or that names the pinned tools'
// directory and is none of auditChecksBinLines, or writes a program there
// named like a command of the fuzz step (round 10 of issue #1016, H1 and H2:
// textual defence in depth, ADR 0040 states where the bound ends).
func (a *auditReader) checksRunnerFiles(num int, trimmed string) {
	if strings.Contains(trimmed, "_runner_file_commands") {
		a.r.fail("line %d: the checks job reads the runner's file commands, _runner_file_commands (%q): a line written to the runner file behind $GITHUB_ENV or $GITHUB_PATH "+
			"sets the environment or the PATH of every later step of the job, the fuzz step's included; want no line naming it (issue #1016, ADR 0040)", num, trimmed)
	}

	if strings.Contains(trimmed, "${!") {
		a.r.fail("line %d: the checks job expands a name indirectly, ${! (%q): the name it reads, $GITHUB_ENV or $GITHUB_PATH among them, is spelled on no line the check reads; "+
			"want every name spelled out (issue #1016, ADR 0040)", num, trimmed)
	}

	for _, name := range auditGitHubName.FindAllString(trimmed, -1) {
		if !slices.Contains(auditChecksGitHubNames, name) {
			a.r.fail("line %d: the checks job names %s (%q), want only %s: another GITHUB_ name could be the runner file behind $GITHUB_ENV or $GITHUB_PATH, "+
				"or a value review has not read (issue #1016, ADR 0040)", num, name, trimmed, strings.Join(auditChecksGitHubNames, ", "))
		}
	}

	a.checksBin(num, trimmed)

	if slices.Contains(auditChecksRunnerFileLines, trimmed) {
		return
	}

	for _, name := range []string{"GITHUB_ENV", "GITHUB_PATH"} {
		if strings.Contains(trimmed, name) {
			a.r.fail("line %d: the checks job names $%s (%q), want only the pinned lines %s: a line appended to it sets the environment or the PATH of every later step of the job, "+
				"so a SECONDS, a BASH_ENV or a program planted there would bound the fuzz step past its verbatim pin (issue #1016, ADR 0040)",
				num, name, trimmed, strings.Join(auditChecksRunnerFileLines, ", "))
		}
	}
}

// checksBin refuses a checks job line that names the pinned tools' directory
// and is none of auditChecksBinLines, and a line that writes there a program
// named like a command word of the fuzz step (round 10 of issue #1016, H2):
// the directory is first on PATH for every later step, so a program planted
// there runs in place of the one the fuzz step's verbatim script calls.
func (a *auditReader) checksBin(num int, trimmed string) {
	if !auditBinNamed.MatchString(trimmed) {
		return
	}

	for _, m := range auditBinTarget.FindAllStringSubmatch(trimmed, -1) {
		if slices.Contains(auditFuzzCommandWords(), m[1]) {
			a.r.fail("line %d: the checks job writes %s under the pinned bin, ${bin} (%q): the bin is first on PATH for every later step, so a program named %s there runs "+
				"in place of the one the fuzz step calls by that name; want no program there named like a command of the fuzz step (issue #1016, ADR 0040)",
				num, m[1], trimmed, m[1])
		}
	}

	if slices.Contains(auditChecksBinLines, trimmed) {
		return
	}

	a.r.fail("line %d: the checks job names the pinned bin, ${bin} or ${RUNNER_TEMP}/bin (%q), want only its pinned lines (the pin bin=\"${RUNNER_TEMP}/bin\", its mkdir, "+
		"each pinned tool's extract by its member or install, its PATH line and each run of a tool by its path): the bin is first on PATH for every later step, "+
		"so a program planted there runs in place of the one the fuzz step calls (issue #1016, ADR 0040)", num, trimmed)
}

// auditTimeoutWrapped matches a timeout command on a line unquoted and the
// command word it runs: past timeout's options (an -s or -k with its value
// as a separate word, or any other word opening with -) and its duration,
// an arithmetic expansion such as $((secs + 120))s read as one word. Only a
// bare command name is captured: a ${...} command word (timeout 10m
// "${bin}/trivy") yields an inert $, which is harmless because any line
// naming ${bin} is held by the pinned bin's allow list.
var auditTimeoutWrapped = mustCompile(`(?:/usr/bin/gnu|\b)timeout\s+(?:(?:-s|-k|--signal|--kill-after)\s+\S+\s+|-\S+\s+)*(?:\$\(\([^)]*\)\)\S*|\S+)\s+([^\s;&|(){}` + "`" + `!<>]+)`)

// auditFuzzCommandWords returns the command words of auditFuzzScript, each
// once, and the command each timeout runs (docker, run only as timeout ...
// docker <verb>): the names a program planted on PATH would run in place of.
func auditFuzzCommandWords() []string {
	var words []string

	add := func(w string) {
		if !slices.Contains(words, w) {
			words = append(words, w)
		}
	}

	for line := range strings.SplitSeq(auditFuzzScript, "\n") {
		for _, w := range commandWords(line) {
			add(w)
		}

		for _, m := range auditTimeoutWrapped.FindAllStringSubmatch(unquoted(line), -1) {
			add(m[1])
		}
	}

	return words
}

// auditToolchainSet matches a GOTOOLCHAIN= assignment and its value, quoted
// or not.
var auditToolchainSet = mustCompile(`GOTOOLCHAIN="?([^\s"';&|)]*)`)

// auditToolchains are the only GOTOOLCHAIN values of the checks job (issue
// #944): local, which switches no toolchain, and go.mod's Go as the install
// step read it, never auto, which lets go/packages' GO111MODULE=off probe read
// another Go, nor a version written out, which Renovate cannot move with
// go.mod's go line.
var auditToolchains = []string{"local", "go${gomod_go}"}

// auditToolchainEnvKey matches an env: entry that sets GOTOOLCHAIN, a step's
// or a job's, and its value, quoted or not.
var auditToolchainEnvKey = mustCompile(`^\s*["']?GOTOOLCHAIN["']?\s*:\s*["']?([^\s"'#]*)`)

// auditJobEnvEntryDepth is the indent of a job-level env: entry (jobs:, the
// job's key, env:, the entry, two spaces each); a step's env: entry sits
// deeper.
const auditJobEnvEntryDepth = 6

// checksToolchain refuses a GOTOOLCHAIN on a checks job line that is neither
// of auditToolchains, and an env: entry that sets GOTOOLCHAIN to anything but
// local: the entry sets it for every go command of its step, and an env:
// value is no shell, so go${gomod_go} there would be the literal text, never
// go.mod's Go. The refusal names the env: the entry stands in: the job's, an
// entry at auditJobEnvEntryDepth, or a step's, any entry deeper.
func (a *auditReader) checksToolchain(num int, line, trimmed string) {
	if m := auditToolchainEnvKey.FindStringSubmatch(line); m != nil {
		if m[1] != "local" {
			where := "the checks job's env:"
			if len(line)-len(strings.TrimLeft(line, " ")) > auditJobEnvEntryDepth {
				where = "a checks step's env:"
			}

			a.r.fail("line %d: %s sets GOTOOLCHAIN: %s (%q), want local: one Go in the job, go.mod's, never auto, which lets go/packages' GO111MODULE=off probe read another Go, "+
				"nor a version written out, which Renovate cannot move with go.mod's go line (issue #944)", num, where, m[1], trimmed)
		}

		return
	}

	for _, m := range auditToolchainSet.FindAllStringSubmatch(line, -1) {
		if !slices.Contains(auditToolchains, m[1]) {
			a.r.fail("line %d: the checks job sets GOTOOLCHAIN=%s (%q), want local or go${gomod_go}: one Go in the job, go.mod's, never auto, which lets go/packages' GO111MODULE=off probe read another Go, "+
				"nor a version written out, which Renovate cannot move with go.mod's go line (issue #944)", num, m[1], trimmed)
		}
	}
}

// auditToolsDir is the root-owned, mode 0555 directory the model job's own
// tools live in, beside /srv/audit/bin (finding M1 of issue #614's review, ADR
// 0040): ${RUNNER_TEMP} and its bin/ are the runner's user's, so a write past
// the sandbox during the model session could replace a tool there, or plant a
// program a later step resolves by PATH (actions/checkout's post step ran git
// that way until issue #627 removed the action from the model job).
const auditToolsDir = "/srv/audit/tools"

// auditToolsInstalled are the programs the model job installs into
// auditToolsDir and runs by that path alone.
var auditToolsInstalled = []string{"age", "auditrun", "auditpublish"}

// auditSudo is the one spelling of sudo in the model job, its absolute path
// with the space that follows it: a bare sudo is resolved through a PATH that
// holds directories the runner's user can write (issue #1071 part 1).
const auditSudo = "/usr/bin/sudo "

// auditRootInstall and auditRootInstallDir are the model job's root-owned
// installs of a file and of a directory, install called by its absolute path
// under sudo, each followed by its -m mode.
const (
	auditRootInstall    = auditSudo + "/usr/bin/gnuinstall -o root -g root "
	auditRootInstallDir = auditSudo + "/usr/bin/gnuinstall -d -o root -g root "
)

// auditToolInstallPrefix is the one form of a tool's installation.
const auditToolInstallPrefix = auditRootInstall + "-m 0555 "

// auditToolSources are the one file each tool is installed from, as the
// workflow writes it: age from the checksummed tarball's binary, the launcher
// and the artifact check from their go build -o outputs (round 2 of issue
// #614's review).
var auditToolSources = map[string]string{
	"age":          `"${RUNNER_TEMP}/downloads/age/age"`,
	"auditrun":     `"${RUNNER_TEMP}/auditrun"`,
	"auditpublish": `"${RUNNER_TEMP}/auditpublish"`,
}

// auditToolsDirLines are the only lines of the model job that write into
// auditToolsDir: its creation and the three installs.
var auditToolsDirLines = []string{
	auditRootInstallDir + "-m 0555 " + auditToolsDir,
	auditToolInstallPrefix + auditToolSources["age"] + " " + auditToolsDir + "/age",
	auditToolInstallPrefix + auditToolSources["auditrun"] + " " + auditToolsDir + "/auditrun",
	auditToolInstallPrefix + auditToolSources["auditpublish"] + " " + auditToolsDir + "/auditpublish",
}

// auditToolsDirUses are the model job's other lines that may name
// auditToolsDir, each naming it once (the third review finding of issue
// #627): the four runs of its tools by their pinned forms, and the hardening
// step's stat of the owners and modes and the list it compares them with.
// Every other line that names the directory is refused, whatever its verb:
// an allow list, not a list of the commands that write.
var auditToolsDirUses = []*guardedRegexp{
	mustCompile(`^if ! /srv/audit/tools/auditpublish artifacts -job model [^;&|<>` + "`" + `]*; then$`),
	mustCompile(`^printf '%s\\n' "\$\{AUDIT_MODEL_PRIVATE_KEY\}" \| /srv/audit/tools/age --decrypt --identity - [^;&|<>` + "`" + `]*$`),
	mustCompile(`^if ! /srv/audit/tools/auditrun -claude-tarball [^;&|<>` + "`" + `]*; then$`),
	mustCompile(`^/srv/audit/tools/age --encrypt --recipient "\$\{AUDIT_PUBLISH_PUBLIC_KEY\}" --output "\$\{RUNNER_TEMP\}/model-result\.age" "\$\{RUNNER_TEMP\}/result\.json"$`),
}

// auditToolsDirStat are the hardening step's two lines that name
// auditToolsDir and its tools more than once: the stat of their owners and
// modes, and the list of what they must be.
var auditToolsDirStat = []*guardedRegexp{
	mustCompile(`^owners="\$\(/usr/bin/gnustat -c '%U:%G %a %n'(?: /[a-z/-]+)+\)"$`),
	mustCompile(`^want="\$\(printf '%s\\n'(?: 'root:root [0-7]{3} /[a-z/-]+')+\)"$`),
}

// auditModelPath is the root-only PATH the model job's fetch step and every
// step after its model step carry: the hosted image's own PATH holds
// directories the runner's user can write (round 2 of issue #614's review).
const auditModelPath = "/usr/sbin:/usr/bin:/sbin:/bin"

// auditRootPath is that PATH as a step-level env: entry.
var auditRootPath = auditRead{key: "PATH", value: auditModelPath}

// auditGit is the one git the model job runs, by its absolute path (issue
// #627): no PATH lookup resolves it, so no file the model session could have
// planted stands in for it.
const auditGit = "/usr/bin/git"

// auditUsesLine matches a uses: line, a step's first key or not.
var auditUsesLine = mustCompile(`^(?:-\s+)?uses:\s*(\S+)`)

// auditGitCredential are the words a model-job git line must not hold: the
// header a clone settles in .git/config, a credential helper, and a token.
// Each is matched case-folded (issue #813, item 15): git's config keys and a
// variable's name are no safer in another case, so Token, tOkEn and
// Credential are refused like token.
var auditGitCredential = []string{"extraheader", "credential", "token"}

// auditBuildLine matches a whole go build line of the model job: an output
// under ${RUNNER_TEMP} and one package of ci/, nothing run.
var auditBuildLine = mustCompile(`^(?:[A-Z]+=[^\s;&|<>()$` + "`" + `]+ )*go build -trimpath -o "\$\{RUNNER_TEMP\}/[a-z-]+" \./ci/[a-z]+$`)

// shellWords splits a line on whitespace, quotes and the shell's command and
// assignment punctuation, so a tool after ;, &, |, a subshell's (, a redirect,
// a backtick or an = is a word of its own.
func shellWords(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"';&|()<>`=", r)
	})
}

// toolInstall returns the command that installs tool root-owned with mode 0555
// into auditToolsDir.
func toolInstall(tool string) auditCommand {
	return command(`(?m)^[ \t]*`+regexp.QuoteMeta(auditToolInstallPrefix)+`\S+ `+regexp.QuoteMeta(auditToolsDir+"/"+tool)+`$`,
		auditToolInstallPrefix+"<source> "+auditToolsDir+"/"+tool+", on a line of its own")
}

// auditInstallLine matches an install of a file, plain or under sudo, never
// install -d, which makes a directory: GNU's by its /usr/bin/gnuinstall path
// (issue #577) or, refused by the GNU path rule, by another spelling.
var auditInstallLine = mustCompile(`^(?:(?:/usr/bin/)?sudo\s+)?(?:/usr/bin/(?:gnu)?)?install\s`)

// modelToolRules holds one code line of the model job to its tools' rules
// (finding M1 of issue #614's review, ADR 0040): no $GITHUB_PATH entry in any
// form, each of age, auditrun and auditpublish installed only as
// "sudo install -o root -g root -m 0555 <source> /srv/audit/tools/<tool>", and
// each run by that absolute path, never by the word the shell resolves through
// PATH, by a path of the checkout's or by a path in a directory the runner's
// user can write. The line is read word by word through the shell's
// punctuation (shellWords), so a tool after a ;, in a $(...), between
// backticks or as an assignment's value is a word like any other. Only the
// directory's creation and the three installs write into /srv/audit/tools.
// in says which of the steps the rules scope hold the line.
func (a *auditReader) modelToolRules(num int, line, trimmed string, in auditModelLineSteps) {
	if strings.Contains(line, "GITHUB_PATH") {
		a.r.fail("line %d: the model job names $GITHUB_PATH (%q): want no PATH entry at all, every tool run by its path in %s, so no later step, the upload's included, resolves a program the model session could plant (ADR 0040, issue #614)", num, trimmed, auditToolsDir)
	}

	// A line appended to $GITHUB_ENV sets the environment of every later
	// step of the job, the wrapper build step's included: a PATH, GOENV or
	// GOFLAGS there would stand another program or build in for the pinned
	// ones. The model job has no use for it (issue #1067's review).
	if strings.Contains(line, "GITHUB_ENV") {
		a.r.fail("line %d: the model job names $GITHUB_ENV (%q): want no environment entry at all, which would set a PATH, GOENV or GOFLAGS for every later step of the model job, the wrapper build step's included (ADR 0040, issue #1067)", num, trimmed)
	}

	a.modelEnvChannels(num, line, trimmed)

	// GIT_CONFIG_COUNT with its GIT_CONFIG_KEY_n and GIT_CONFIG_VALUE_n, and
	// GIT_CONFIG_PARAMETERS, settle a config with no option on a git line, as
	// a prefix, an export or a $GITHUB_ENV entry alike (round 3's audit).
	if strings.Contains(line, "GIT_CONFIG") {
		a.r.fail("line %d: the model job names GIT_CONFIG (%q): want no git's config through the environment, which settles a config, hook or program for a git run whose line names none (ADR 0040, issue #627)", num, trimmed)
	}

	words := shellWords(line)

	a.toolsDirLine(num, trimmed, in)
	a.binDirLine(num, trimmed, in)
	a.modelAction(num, trimmed)
	a.modelGit(num, trimmed, words, in.fetch)

	if auditInstallLine.MatchString(trimmed) && !strings.Contains(trimmed, " -d ") {
		a.toolInstallLine(num, trimmed)

		return
	}

	// A tar line unpacks age/age, and a build line names a ci/ package and the
	// output a binary is made at: neither runs a tool.
	if strings.HasPrefix(trimmed, "tar ") || auditBuildLine.MatchString(trimmed) {
		return
	}

	for _, word := range words {
		for _, tool := range auditToolsInstalled {
			want := auditToolsDir + "/" + tool
			if word == want {
				continue
			}

			if word == tool || strings.HasSuffix(word, "/"+tool) {
				a.r.fail("line %d: the model job runs %s as %q (%q): want %s, the tool installed root-owned where the model session cannot write it (ADR 0040, issue #614)", num, tool, word, trimmed, want)
			}
		}
	}
}

// auditModelEnvChannels are the model job's refused channels that set a later
// step's environment, or read a name no line spells, without naming
// GITHUB_ENV or GITHUB_PATH (issue #1067's review), each with why: the line
// rules read every raw line of the job, a step's env: keys included. They read
// a substring, so a glob or a quote-split name gets past them: in a step whose
// script is pinned line by line (every pre-hardening step, the hardening step,
// the model and encrypt steps since issue #1077, and the verify step) no such
// line can be added at all, and this rule is a second layer behind those pins
// (issue #1071 round 5).
var auditModelEnvChannels = []struct{ token, why string }{
	{"_runner_file_commands", "the runner's file-command directory, which holds the files behind $GITHUB_ENV and $GITHUB_PATH"},
	{"ACTIONS_ALLOW_UNSECURE_COMMANDS", "the switch that turns the set-env and add-path workflow commands back on, in a script or as an env: key"},
	{"::set-env", "the workflow command that sets a later step's environment"},
	{"::add-path", "the workflow command that adds a PATH entry for later steps"},
	{"${!", "bash's indirect expansion, which reads a variable whose name, $GITHUB_ENV or $GITHUB_PATH among them, no line spells"},
}

// modelEnvChannels refuses a line of the model job that names one of
// auditModelEnvChannels.
func (a *auditReader) modelEnvChannels(num int, line, trimmed string) {
	for _, c := range auditModelEnvChannels {
		if strings.Contains(line, c.token) {
			a.r.fail("line %d: the model job names %s (%q), %s: want none, so no step sets the environment or PATH of a later step of the model job, the wrapper build step's and the hardening step's included (ADR 0040, issue #1067)",
				num, c.token, trimmed, c.why)
		}
	}
}

// auditBackgroundWords are the commands that start or keep a process past the
// command that runs them, matched as a word or a path ending in it, on the
// line as written and with its quotes and backslashes taken out: nohup and
// setsid detach it from the step's shell, disown drops it from the shell's
// jobs, coproc starts a command in the background (issue #1071 part 3a);
// systemd-run and start-stop-daemon hand it to systemd or start a daemon, at
// and batch queue it for atd, screen and tmux keep it in a detached session,
// and daemon runs it as one (round 2). sudo -b and sudo --background are
// read by backgroundCommand, since sudo alone is no launch.
//
// at, batch and daemon are English words the step's ::error messages use, so
// auditBackgroundCommands matches them as a command word alone
// (backgroundCommand), after a separator, a prefix or sudo; the others are
// matched as any word of the line, fail-closed.
var (
	auditBackgroundWords    = []string{"nohup", "setsid", "disown", "coproc", "systemd-run", "start-stop-daemon", "screen", "tmux"}
	auditBackgroundCommands = []string{"at", "batch", "daemon"}
)

// auditEvalWrappers and auditShellWrappers are the commands whose argument is
// a command this rule cannot read: eval, source and ., refused as a command
// whatever follows (. as itself alone, since a word ending in /. is a
// directory), and the shells sh and bash, refused with a -c option (issue
// #1071 round 2).
var (
	auditEvalWrappers  = []string{"eval", "source", "."}
	auditShellWrappers = []string{"sh", "bash"}
)

// auditSudoArgOptions are sudo's short options that take the next word as
// their value, so the command sudo runs starts after it.
var auditSudoArgOptions = []string{"-u", "-g", "-C", "-D", "-h", "-p", "-r", "-t", "-T", "-U", "-R"}

// modelBackground refuses a line of a sudo-capable model job step, one before
// the hardening step, that launches a background process or could hide one
// (issue #1071 parts 3a and round 2, ADR 0040). A process such a step starts
// as root would outlive the removal of the runner user's sudo rule and reach
// the model session's run; the steps need none. Every such step's script is
// pinned line by line (issue #1071 round 5), and this rule, like the command
// allow list, is a further layer behind the pins. It refuses:
//   - an & that ends a command;
//   - the words nohup, setsid, disown, coproc, systemd-run,
//     start-stop-daemon, screen and tmux anywhere on the line, or as a path
//     ending in them, read also with the line's quotes and backslashes taken
//     out (n'ohup', \nohup), so a launcher word in single quotes is refused
//     too, failing closed, as echo 'nohup' is;
//   - the command words at, batch, daemon, eval, source and ., and a shell's
//     -c (sh -c, bash -c), since their argument is a command this rule cannot
//     read;
//   - the sudo options -b and --background;
//   - a line that ends with a quote still open, since the command would go on
//     on a line read without that quote.
//
// Single-quoted text and $'...' hold no command, but for the launcher words
// above. Arithmetic, (( ... )) and
// $(( ... )), is skipped only when it is pure arithmetic, so its & is a
// bitwise and; &&, a redirection's >&, <& and &>, and |& are no background
// launch. Double-quoted text is read as code, so echo "a & b", echo nohup and
// a # R&D comment are refused: these false refusals are kept on purpose,
// because they fail closed. Do not "fix" them by stripping double-quoted
// text, which may hold a $( ... ) that runs a command.
//
// The hardening step's own lines before rm /etc/sudoers.d/runner are not
// checked by this rule: that step is pinned line by line.
func (a *auditReader) modelBackground(num int, trimmed string, script bool) {
	const why = "want no background process before the step %q, since one started while sudo works outlives the sudo rule's removal and reaches the model session (ADR 0040, issue #1071)"

	code := withoutArithmetic(withoutSingleQuoted(trimmed))

	// The words as written and as the shell runs them: n'ohup' and \nohup
	// run nohup.
	words := slices.Concat(shellWords(code), shellWords(unquoted(trimmed)))
	reported := map[string]bool{}

	for _, word := range words {
		for _, bg := range auditBackgroundWords {
			if (word == bg || strings.HasSuffix(word, "/"+bg)) && !reported[word] {
				reported[word] = true

				a.r.fail("line %d: a sudo-capable step of the model job runs %s (%q), a background launcher: "+why,
					num, word, trimmed, auditHardeningStep)
			}
		}
	}

	for _, fields := range commandFields(trimmed) {
		if what := backgroundCommand(fields); what != "" {
			a.r.fail("line %d: a sudo-capable step of the model job runs %s (%q), a background launcher or a command whose own commands this check cannot read: "+why,
				num, what, trimmed, auditHardeningStep)
		}
	}

	if backgroundAmpersand(code) {
		a.r.fail("line %d: a sudo-capable step of the model job runs a command in the background with an & terminator (%q): "+why,
			num, trimmed, auditHardeningStep)
	}

	if script && openQuote(trimmed) {
		a.r.fail("line %d: a sudo-capable step of the model job leaves a quote open at the end of a line (%q), so the command goes on on a line this check reads without it and could hide a background process: "+why,
			num, trimmed, auditHardeningStep)
	}
}

// commandFields returns the fields of each simple command of a line, unquoted,
// from its command word on: as commandWords reads them, past the prefixes of
// auditCommandPrefixes and any assignment.
func commandFields(line string) [][]string {
	var out [][]string

	separator := func(r rune) bool { return strings.ContainsRune(auditCommandSeparators, r) }

	for _, seg := range strings.FieldsFunc(unquoted(line), separator) {
		fields := strings.Fields(seg)
		for len(fields) > 0 && (slices.Contains(auditCommandPrefixes, fields[0]) || auditAssignWord.MatchString(fields[0])) {
			fields = fields[1:]
		}

		if len(fields) > 0 {
			out = append(out, fields)
		}
	}

	return out
}

// commandIs reports whether word runs name: the word itself or a path ending
// in it.
func commandIs(word, name string) bool {
	return word == name || strings.HasSuffix(word, "/"+name)
}

// backgroundCommand returns what a simple command's fields run that the
// background rule refuses as a command (issue #1071 round 2): a launcher of
// auditBackgroundCommands, a shell wrapper, eval, source or ., sh -c or bash
// -c, or sudo -b or sudo --background; and, for sudo, the same of the command
// it runs. It returns "" for any other command.
func backgroundCommand(fields []string) string {
	if len(fields) == 0 {
		return ""
	}

	cmd := fields[0]

	for _, w := range auditBackgroundCommands {
		if commandIs(cmd, w) {
			return w
		}
	}

	for _, w := range auditEvalWrappers {
		if cmd == w || (w != "." && commandIs(cmd, w)) {
			return w
		}
	}

	for _, sh := range auditShellWrappers {
		if commandIs(cmd, sh) && slices.ContainsFunc(fields[1:], shellCommandOption) {
			return sh + " -c"
		}
	}

	if !commandIs(cmd, "sudo") {
		return ""
	}

	i := 1
	for ; i < len(fields); i++ {
		opt := fields[i]
		if opt == "--" {
			i++

			break
		}

		if !strings.HasPrefix(opt, "-") {
			break
		}

		if opt == "--background" || (!strings.HasPrefix(opt, "--") && strings.ContainsRune(opt[1:], 'b')) {
			return "sudo " + opt
		}

		if slices.Contains(auditSudoArgOptions, opt) {
			i++
		}
	}

	for i < len(fields) && auditAssignWord.MatchString(fields[i]) {
		i++
	}

	if i >= len(fields) {
		return ""
	}

	if what := backgroundCommand(fields[i:]); what != "" {
		return "sudo " + what
	}

	return ""
}

// shellCommandOption reports whether a shell's argument is an option group
// that holds -c, so the shell runs its next argument as a command.
func shellCommandOption(arg string) bool {
	return strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsRune(arg[1:], 'c')
}

// openQuote reports whether a script line leaves a single or double quote
// open at its end: the shell then reads the next line as part of the quoted
// text, which this rule reads line by line. A backslash escapes the next
// character outside single quotes, a single quote between double quotes is
// literal, and a $'...' string ends at its first unescaped single quote.
func openQuote(line string) bool {
	var single, double, ansi bool

	for i := 0; i < len(line); i++ {
		c := line[i]

		switch {
		case single:
			if ansi && c == '\\' {
				i++
			} else if c == '\'' {
				single, ansi = false, false
			}
		case c == '\\':
			i++
		case c == '"':
			double = !double
		case c == '\'' && !double:
			single = true
			ansi = i > 0 && line[i-1] == '$'
		}
	}

	return single || double
}

// withoutSingleQuoted returns line with the text between single quotes, and
// of a $'...' string, dropped: the shell runs none of it. A single quote
// between double quotes is literal, so it opens nothing.
func withoutSingleQuoted(line string) string {
	var out strings.Builder

	inDouble := false

	for i := 0; i < len(line); i++ {
		c := line[i]

		switch {
		case c == '\\' && i+1 < len(line):
			out.WriteByte(c)
			out.WriteByte(line[i+1])
			i++
		case c == '"':
			inDouble = !inDouble

			out.WriteByte(c)
		case c == '\'' && !inDouble:
			ansi := i > 0 && line[i-1] == '$'

			for i++; i < len(line) && line[i] != '\''; i++ {
				if ansi && line[i] == '\\' {
					i++
				}
			}
		default:
			out.WriteByte(c)
		}
	}

	return out.String()
}

// withoutArithmetic returns line with each pure (( ... )) dropped, the
// $(( ... )) form's included: an & there is a bitwise and, no command
// terminator. One that is not pure arithmetic (pureArithmetic), such as
// ((true) ; sleep 1 & (true)), which the shell may read as two subshells, or
// one holding a $( ... ) command substitution, is kept, so its & is read as
// code; so is an opening (( with no closing )).
func withoutArithmetic(line string) string {
	from := 0

	for {
		start := strings.Index(line[from:], "((")
		if start < 0 {
			return line
		}

		start += from

		end := strings.Index(line[start+2:], "))")
		if end < 0 {
			return line
		}

		if !pureArithmetic(line[start+2 : start+2+end]) {
			from = start + 2

			continue
		}

		line = line[:start] + " " + line[start+2+end+2:]
		from = start
	}
}

// pureArithmetic reports whether the text between (( and )) is arithmetic
// alone: no ;, no $( or backtick command substitution and no two words in a
// row, as a command and its argument would be. A word is a field that starts
// with a letter, digit, _, $ or { and ends with a letter, digit, _ or }: 1, x,
// ${n} and 8#022 are words, &, + and (true) are not.
func pureArithmetic(expr string) bool {
	if strings.Contains(expr, ";") || strings.Contains(expr, "$(") || strings.Contains(expr, "`") {
		return false
	}

	isWord := func(f string) bool {
		first, last := rune(f[0]), rune(f[len(f)-1])

		return (unicode.IsLetter(first) || unicode.IsDigit(first) || strings.ContainsRune("_${", first)) &&
			(unicode.IsLetter(last) || unicode.IsDigit(last) || strings.ContainsRune("_}", last))
	}

	prev := false

	for _, f := range strings.Fields(expr) {
		word := isWord(f)
		if word && prev {
			return false
		}

		prev = word
	}

	return true
}

// backgroundAmpersand reports whether code holds an & that ends a command:
// one that is no half of &&, no part of a redirection (>&, <&, &>) and no |&.
func backgroundAmpersand(code string) bool {
	for i := 0; i < len(code); i++ {
		if code[i] != '&' {
			continue
		}

		if i+1 < len(code) && code[i+1] == '&' {
			i++

			continue
		}

		if i > 0 && strings.ContainsRune("><|", rune(code[i-1])) {
			continue
		}

		if i+1 < len(code) && code[i+1] == '>' {
			continue
		}

		return true
	}

	return false
}

// toolsDirLine refuses a line of the model job that names auditToolsDir unless
// it is the directory's creation, one of the three installs, one of the four
// pinned runs of its tools (each naming the directory once) or one of the
// hardening step's two stat lines (round 2 of issue #614's review; the third
// review finding of issue #627). It is an allow list: a write by tar -C,
// unzip -d, dd of=, rsync, sed -i, truncate, sh -c or a cd there is refused
// like a cp, without a list of the verbs that write. The tools' digest
// assignment, which only reads the three programs, is allowed in the wrapper
// build step and the hardening step alone (issue #1071 part 2).
func (a *auditReader) toolsDirLine(num int, trimmed string, in auditModelLineSteps) {
	if !strings.Contains(trimmed, auditToolsDir) || slices.Contains(auditToolsDirLines, trimmed) {
		return
	}

	if (in.wrapper || in.hardening) && trimmed == auditToolsDigestAssign {
		return
	}

	// A pinned run's arguments are words and ${NAME} expansions: a $( would
	// run a command, which could write a path built in pieces (the third
	// finding of issue #627's round 1 audit).
	if strings.Count(trimmed, auditToolsDir) == 1 && !strings.Contains(trimmed, "$(") && slices.ContainsFunc(auditToolsDirUses, func(re *guardedRegexp) bool { return re.MatchString(trimmed) }) {
		return
	}

	if slices.ContainsFunc(auditToolsDirStat, func(re *guardedRegexp) bool { return re.MatchString(trimmed) }) {
		return
	}

	a.r.fail("line %d: the model job writes into %s, or may, on a line that is none of the allowed ones that name it (%q): want only its creation and the three installs %s, the four pinned runs of its tools and the hardening step's stat of their owners and modes, so no later edit puts a program there the model session could reach (ADR 0040, issues #614 and #627)",
		num, auditToolsDir, trimmed, strings.Join(auditToolsDirLines, "; "))
}

// auditBinDir is the root-owned, mode 0555 directory of the audit's command
// wrapper (audit-exec) and shell gate (audit-gate), which the pinned wrapper
// build step alone builds and installs (issue #1067, ADR 0040).
const auditBinDir = "/srv/audit/bin"

// The run-time digest of the wrapper and the gate (issue #1067, ADR 0040):
// the wrapper build step's last two lines assign the digest of the two
// installed binaries to bin_sha256 and record it as the step output
// bin-sha256, and the hardening step, after the runner user's sudo rule is
// gone, checks that the digest it reads is 64 characters long, assigns a fresh
// one of the same two files to bin_sha256 and checks that they are equal. The
// digest is assigned before it is used, so a failing sha256sum fails the step
// under set -euo pipefail: inside an echo's or a ['s argument, set -e never
// sees it. A later step cannot change an earlier step's outputs, so what runs
// as the wrapper and the gate is what the pinned build installed, however a
// line spells the directory. Each tool is called by its absolute path.
const (
	auditBinDigest        = `$(/usr/bin/gnusha256sum ` + auditBinDir + `/audit-exec ` + auditBinDir + `/audit-gate | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)`
	auditBinDigestAssign  = `bin_sha256="` + auditBinDigest + `"`
	auditBinDigestRecord  = `echo "bin-sha256=${bin_sha256}" >> "${GITHUB_OUTPUT}"`
	auditBinDigestLength  = `[ "${#AUDIT_BIN_SHA256}" -eq 64 ]`
	auditBinDigestCompare = `[ "${bin_sha256}" = "${AUDIT_BIN_SHA256}" ]`
	// The tools' digest (issue #1071 part 2), the same shape over the three
	// programs in auditToolsDir: recorded as the wrapper build step's output
	// tools-sha256 after their installs, compared by the hardening step once
	// sudo is gone.
	auditToolsDigest        = `$(/usr/bin/gnusha256sum ` + auditToolsDir + `/age ` + auditToolsDir + `/auditrun ` + auditToolsDir + `/auditpublish | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)`
	auditToolsDigestAssign  = `tools_sha256="` + auditToolsDigest + `"`
	auditToolsDigestRecord  = `echo "tools-sha256=${tools_sha256}" >> "${GITHUB_OUTPUT}"`
	auditToolsDigestLength  = `[ "${#AUDIT_TOOLS_SHA256}" -eq 64 ]`
	auditToolsDigestCompare = `[ "${tools_sha256}" = "${AUDIT_TOOLS_SHA256}" ]`
	// The digest tools' own digest (issue #1071 part 3b): the fetch step, the
	// model job's first, runs before any step that can run sudo, and records
	// the digest of /usr/bin/gnusha256sum and /usr/bin/gnucut as its output
	// digest-tools-sha256; the hardening step compares a fresh one before it
	// uses the two tools for the bin and tools digests. It is a tripwire
	// against an accidental or naive replacement, such as a package's
	// postinst, not proof of integrity after a root compromise: the fresh
	// digest is computed by the tools it checks, which can read the recorded
	// value from the hardening step's environment, so a replacement made by
	// root before the hardening step can print the recorded digest; and root
	// has other ways to persist (a setuid binary, a systemd unit, cron). The
	// guarantee against those rests on these together: all thirteen
	// pre-hardening steps and the hardening step are pinned line by line
	// (issue #1071 round 5), every model job step's env: names are closed,
	// and the closed step list, the command allow list as the second layer,
	// the absolute-command rule, the background rule and review.
	auditDigestTools        = `$(/usr/bin/gnusha256sum /usr/bin/gnusha256sum /usr/bin/gnucut | /usr/bin/gnusha256sum | /usr/bin/gnucut -d ' ' -f 1)`
	auditDigestToolsAssign  = `digest_tools_sha256="` + auditDigestTools + `"`
	auditDigestToolsRecord  = `echo "digest-tools-sha256=${digest_tools_sha256}" >> "${GITHUB_OUTPUT}"`
	auditDigestToolsLength  = `[ "${#AUDIT_DIGEST_TOOLS_SHA256}" -eq 64 ]`
	auditDigestToolsCompare = `[ "${digest_tools_sha256}" = "${AUDIT_DIGEST_TOOLS_SHA256}" ]`
	// The wrapper build step's go records and version guard (issue #1071 part
	// 1): go is the tool cache's, found through PATH, so the step records
	// what it runs and checks its version against go.mod's go line.
	auditGoRootRecord    = `goroot="$(GOFLAGS=-mod=readonly GOPROXY=off go env GOROOT)"`
	auditGoVersionRecord = `go_version="$(GOFLAGS=-mod=readonly GOPROXY=off go version)"`
	auditGoModRead       = `gomod_go="$(GOWORK=off GOFLAGS=-mod=readonly GOPROXY=off go list -m -f '{{.GoVersion}}')" || gomod_go=""`
	// auditWrapperStep and auditHardeningStep are the two steps whose lines
	// may name auditBinDir (binDirLine).
	auditWrapperStep   = "Build and install the audit's command wrapper"
	auditHardeningStep = "Stop Docker and remove the runner user's sudo rule"
)

// auditBinDirLines are the only lines of the wrapper build step that may name
// auditBinDir: the directory's creation, its two installs, its chmod and the
// digest's assignment, each a line of wrapperBuildScript.
var auditBinDirLines = []string{
	auditRootInstallDir + "-m 0755 " + auditBinDir,
	auditToolInstallPrefix + `"${RUNNER_TEMP}/audit-exec" ` + auditBinDir + "/audit-exec",
	auditToolInstallPrefix + `"${RUNNER_TEMP}/audit-gate" ` + auditBinDir + "/audit-gate",
	auditSudo + "/usr/bin/gnuchmod 0555 " + auditBinDir,
	auditBinDigestAssign,
}

// auditModelLineSteps says which of the model job's steps that the line
// rules scope hold a line.
type auditModelLineSteps struct {
	// fetch is the fetch step, the one step that may run git.
	fetch bool
	// wrapper and hardening are the wrapper build step and the hardening step,
	// the two whose lines may name auditBinDir.
	wrapper, hardening bool
}

// binDirLine refuses a line of the model job that names auditBinDir unless it
// is, in the wrapper build step, one of auditBinDirLines or, in the hardening
// step, its stat of owners and modes or its digest assignment (issue #1067's
// review). It is defence in depth: the guarantee is the run-time digest the
// hardening step compares (auditBinDigest), since a line can spell the
// directory in a way no substring check reads ("/srv/audit/b"in, a variable,
// a cd). The allow list is scoped to its two steps, so the exact install line
// in any other step is refused.
func (a *auditReader) binDirLine(num int, trimmed string, in auditModelLineSteps) {
	if !strings.Contains(trimmed, auditBinDir) {
		return
	}

	if in.wrapper && slices.Contains(auditBinDirLines, trimmed) {
		return
	}

	if in.hardening && (trimmed == auditBinDigestAssign || slices.ContainsFunc(auditToolsDirStat, func(re *guardedRegexp) bool { return re.MatchString(trimmed) })) {
		return
	}

	a.r.fail("line %d: the model job names %s on a line that is none of the allowed ones (%q): want only the step %q's %s, and the step %q's stat of their owners and modes and its digest assignment, so no step outside the pinned build replaces the command wrapper or the shell gate (ADR 0040, issue #1067)",
		num, auditBinDir, trimmed, auditWrapperStep, strings.Join(auditBinDirLines, "; "), auditHardeningStep)
}

// modelAction refuses a uses: line of the model job that runs any action but
// actions/upload-artifact (issue #627, item 1): an action's code is unpacked
// under the runner's own _actions/ directory, which a write past the sandbox
// could have changed, and a post: step runs it after the model step with the
// job's ACTIONS_RUNTIME_TOKEN; actions/checkout's post step also ran git by
// PATH lookup in a repository whose config the session could reach.
func (a *auditReader) modelAction(num int, trimmed string) {
	m := auditUsesLine.FindStringSubmatch(trimmed)
	if m == nil {
		return
	}

	action, _, _ := strings.Cut(m[1], "@")
	if action == auditUpload {
		return
	}

	a.r.fail("line %d: the model job runs the action %s (%q): want only %s, the one action that runs no post: step; every other action's post step runs after the model step with the job's ACTIONS_RUNTIME_TOKEN, from code the model session could have reached, so the job fetches the audited commit with %s itself (ADR 0040, issue #627)",
		num, action, trimmed, auditUpload, auditGit)
}

// modelGit refuses a line of the model job that runs git by any word but its
// absolute path /usr/bin/git, and a git line, or any line, that settles a
// credential: an http.extraheader, a credential helper or a token (issue
// #627, item 1). The repository is public, so the fetch needs none, and none
// is left in .git/config for a git the session could have replaced to read.
// A /usr/bin/git line also holds no config override, config subcommand or
// upload-pack program, and no URL with userinfo, which the fetch would write
// into .git/FETCH_HEAD (round 1's audit and review of issue #627). Outside
// the fetch step (inFetch false) a line runs git by no word at all (round 3's
// audit and review): the fetch step's pinned script holds every git line the
// job needs, so a clone --config, an abbreviated --templ= or --upload=, an
// -u./x, an --exec-path or a submodule no deny list names is refused too.
func (a *auditReader) modelGit(num int, trimmed string, words []string, inFetch bool) {
	runsGit := false
	anyGit := false

	for _, word := range words {
		switch {
		case word == auditGit:
			runsGit = true
			anyGit = true
		case word == "git" || strings.HasSuffix(word, "/git"):
			anyGit = true

			a.r.fail("line %d: the model job runs git as %q (%q): want %s, its absolute path, which no PATH lookup and no directory the runner's user can write stands in for (ADR 0040, issue #627)", num, word, trimmed, auditGit)
		}
	}

	if anyGit && !inFetch {
		a.r.fail("line %d: the model job runs git outside its fetch step (%q): want git only in the step %q, whose script is pinned, so no option, variable or later edit settles a config, hook or program in the repository the audit copies (ADR 0040, issue #627)", num, trimmed, auditFetchStep)
	}

	// git's config keys are case-insensitive in their section and name, so
	// http.extraHeader settles the same header as http.extraheader.
	if strings.Contains(strings.ToLower(trimmed), "extraheader") {
		a.r.fail("line %d: the model job names an http.extraheader (%q): want no credential settled in the repository the job fetches; the repository is public (ADR 0040, issue #627)", num, trimmed)

		return
	}

	if !runsGit {
		return
	}

	folded := strings.ToLower(trimmed)

	for _, word := range auditGitCredential {
		if strings.Contains(folded, word) {
			a.r.fail("line %d: the model job runs %s with %q in its line (%q): want no credential, since the repository is public and nothing may be left in .git/config (ADR 0040, issue #627)", num, auditGit, word, trimmed)

			return
		}
	}

	for _, route := range auditGitConfigRoutes {
		if route.re.MatchString(trimmed) {
			a.r.fail("line %d: the model job runs %s with %s (%q): want only the pinned init, fetch and checkout, so no option settles a config, hook or program in the repository the audit copies, where a later git or the session would run it (ADR 0040, issue #627)", num, auditGit, route.what, trimmed)
		}
	}

	// The next line would be read as one without git, so its options would
	// pass every rule above (round 2's audit of issue #627).
	if strings.HasSuffix(trimmed, `\`) {
		a.r.fail("line %d: the model job runs %s with a line continuation (%q): want each git command on a line of its own, since the line a \\ continues names no git and no rule here reads its options (ADR 0040, issue #627)", num, auditGit, trimmed)
	}

	if auditURLUserinfo.MatchString(trimmed) {
		a.r.fail("line %d: the model job runs %s with a URL that carries userinfo (%q): want no credential in a URL either, since the fetch writes it into .git/FETCH_HEAD, which the copy step carries into the audit's checkout; the repository is public (ADR 0040, issue #627)", num, auditGit, trimmed)
	}
}

// auditGitConfigRoutes are the options a model-job git line must not hold:
// each settles, or names, a config, hook or program git runs (the second
// finding of issue #627's round 1 audit, and its round 2 audit and review:
// -c as a word in any spacing, --config-env and an init --template, whose
// directory's config and hooks git copies into .git). On git fetch -u is
// --update-head-ok, not the upload-pack: the refusal stays for the clone or
// ls-remote a later edit could add.
var auditGitConfigRoutes = []struct {
	re   *guardedRegexp
	what string
}{
	{mustCompile(`\s-c(?:\s|["']|$)`), "a config override (-c)"},
	{mustCompile(`--config-env`), "a config read from an environment variable (--config-env)"},
	{mustCompile(`--template`), "a template directory (--template)"},
	{mustCompile(` config `), "the config subcommand"},
	{mustCompile(`--upload-pack`), "an upload-pack program (--upload-pack)"},
	{mustCompile(` -u `), "the upload-pack short form (-u, as git clone and git ls-remote take it; on git fetch it is --update-head-ok)"},
}

// auditURLUserinfo matches a URL with userinfo: an @ in its authority.
var auditURLUserinfo = mustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s"']*@`)

// toolInstallLine refuses an installation of one of the model job's tools in
// any form but the root-owned one into auditToolsDir.
func (a *auditReader) toolInstallLine(num int, trimmed string) {
	fields := strings.Fields(trimmed)
	dest := strings.Trim(fields[len(fields)-1], `"'`)

	for _, tool := range auditToolsInstalled {
		if dest != tool && !strings.HasSuffix(dest, "/"+tool) {
			continue
		}

		want := auditToolsDir + "/" + tool
		if !strings.HasPrefix(trimmed, auditToolInstallPrefix) || dest != want || len(fields) != len(strings.Fields(auditToolInstallPrefix))+2 {
			a.r.fail("line %d: the model job installs %s as %q: want %q<source> %s, root-owned with mode 0555 where the model session cannot write it (ADR 0040, issue #614)", num, tool, trimmed, auditToolInstallPrefix, want)

			continue
		}

		if source := fields[len(fields)-2]; source != auditToolSources[tool] {
			a.r.fail("line %d: the model job installs %s from %q: want %s, the one file it is built or unpacked to (ADR 0040, issue #614)", num, tool, strings.Trim(source, `"'`), auditToolSources[tool])
		}
	}
}

// auditDockerWord matches a docker command on a line.
var auditDockerWord = mustCompile("(?:^|[\\s;&|(`\"'])docker\\s")

// auditDockerRefused are the docker subcommands the workflow never runs, read
// after docker's global flags and its container or image management word
// (review round D of PR 5c, B3): a registry login (the image is pulled
// anonymously), run, which starts a container in one step with whatever flags
// it is given, and exec, which runs a command in a container that is already
// running.
var auditDockerRefused = []string{"login", "run", "exec"}

// auditDockerGlobalValue are docker's global flags that take a value, which
// a subcommand is read after.
var auditDockerGlobalValue = []string{"--config", "-c", "--context", "-H", "--host", "-l", "--log-level", "--tlscacert", "--tlscert", "--tlskey"}

// The flags no container of the workflow is given with any value but its
// one (review round D of PR 5c, B2), and those it is given with none: an
// unconfined security profile, an environment file, a cgroup namespace,
// another network (container:<id> included), a sysctl or another user.
var (
	auditSecurityOpt = mustCompile(`(?:^|\s)--security-opt[ =]"?([^\s"]*)`)
	auditNetworkOpt  = mustCompile(`(?:^|\s)--(?:network|net)[ =]"?([^\s"]*)`)
	auditUserOpt     = mustCompile(`(?:^|\s)--user[ =]"?([^\s"]*)`)
	auditShortUser   = mustCompile(`(?:^|\s)-u[ ]+"?([^\s"]*)`)
	auditFlagRefused = mustCompile(`(?:^|\s)(--env-file|--cgroupns|--sysctl)(?:[ =]|$)`)
)

// auditContainerRisk matches what no container of the workflow is given, on
// any line: a volume or a mount, privileges, a host namespace, a capability or
// a device. auditShortVolume is -v, read on a docker command's lines alone,
// where it is a volume and not some other program's flag.
var (
	auditContainerRisk = mustCompile(`(?:^|[\s;&|("'])(--volume|--volumes-from|--mount|--privileged|--(?:network|net|pid|ipc|userns|uts)[ =]host|--cap-add|--device)(?:$|[\s=;&|)"'])`)
	auditShortVolume   = mustCompile(`(?:^|\s)(-v)(?:$|\s)`)
	auditTmpfsValue    = mustCompile(`(?:^|\s)--tmpfs[ =](\S+)`)
)

// containerRules refuses, on a line outside the model job, what no container
// of the workflow is given (PR 5c, ADR 0040): its inputs reach it by docker cp
// into a staging container, so it needs no mount, no volume and no socket, and
// it gets no privilege, no host network and no tmpfs but row 14's. inDocker
// says the line before was a docker command continued with \; it returns
// whether this line is one.
func (a *auditReader) containerRules(num int, line string, inDocker bool) bool {
	trimmed := strings.TrimSpace(line)
	docker := inDocker || auditDockerWord.MatchString(line)

	if strings.Contains(line, "docker.sock") {
		a.r.fail("line %d: %q names the Docker socket (docker.sock): no step hands a container, or anything else, the Docker daemon (ADR 0040)", num, trimmed)
	}

	for _, spelled := range dockerRefusedCommands(line) {
		if strings.HasSuffix(spelled, " login") {
			a.r.fail("line %d: %q runs %s: the image is pulled anonymously, with no registry credential (ADR 0040)", num, trimmed, spelled)
		} else {
			a.r.fail("line %d: %q runs %s, want docker create with --read-only --network none --cap-drop ALL --security-opt no-new-privileges and docker start: "+
				"no container is run or entered any other way (ADR 0040)", num, trimmed, spelled)
		}
	}

	if m := auditContainerRisk.FindStringSubmatch(line); m != nil {
		a.r.fail("line %d: %q gives a container %s: no container gets a mount, a volume, privileges, a host namespace, a capability or a device; its inputs reach it by docker cp (ADR 0040)", num, trimmed, m[1])
	}

	a.containerOptions(num, line, trimmed, docker)

	if docker {
		if auditShortVolume.MatchString(line) {
			a.r.fail("line %d: %q gives a container a volume (-v): no container gets a mount or a volume; its inputs reach it by docker cp (ADR 0040)", num, trimmed)
		}
	}

	for _, m := range auditTmpfsValue.FindAllStringSubmatch(line, -1) {
		if "--tmpfs "+m[1] != auditFuzzTmpfs {
			a.r.fail("line %d: %q mounts the tmpfs %s, want only row 14's %s", num, trimmed, m[1], auditFuzzTmpfs)
		}
	}

	return docker && strings.HasSuffix(line, `\`)
}

// containerOptions refuses, on a line outside the model job, a container
// option the workflow gives no container, or gives only one value (review
// round D of PR 5c, B2): a security option but no-new-privileges, a network
// but none, a user but 65534:65534, an environment file, a cgroup namespace
// or a sysctl. -u is read on a docker command's lines alone, where it is a
// user and not some other program's flag.
func (a *auditReader) containerOptions(num int, line, trimmed string, docker bool) {
	only := []struct {
		re          *guardedRegexp
		flag, value string
	}{
		{auditSecurityOpt, "--security-opt", "no-new-privileges"},
		{auditNetworkOpt, "--network", "none"},
		{auditUserOpt, "--user", "65534:65534"},
	}

	if docker {
		only = append(only, struct {
			re          *guardedRegexp
			flag, value string
		}{auditShortUser, "-u", "65534:65534"})
	}

	for _, o := range only {
		for _, m := range o.re.FindAllStringSubmatch(line, -1) {
			if m[1] != o.value {
				a.r.fail("line %d: %q gives a container %s %s: the one value of %s is %s (ADR 0040)", num, trimmed, o.flag, m[1], o.flag, o.value)
			}
		}
	}

	for _, m := range auditFlagRefused.FindAllStringSubmatch(line, -1) {
		a.r.fail("line %d: %q gives a container %s: no container gets an environment file, a cgroup namespace or a sysctl (ADR 0040)", num, trimmed, m[1])
	}
}

// dockerRefusedCommands returns, for every docker command on line whose
// subcommand is one of auditDockerRefused, the command as it is spelled from
// docker to the subcommand: docker's global flags and the container or image
// management word are read past, so that docker --context x run and docker
// container exec are what they are.
func dockerRefusedCommands(line string) []string {
	var out []string

	for _, loc := range auditDockerWord.FindAllStringIndex(line, -1) {
		words := strings.Fields(line[loc[1]:])
		spelled := []string{"docker"}

		i := 0
		for i < len(words) && strings.HasPrefix(words[i], "-") {
			spelled = append(spelled, words[i])

			if slices.Contains(auditDockerGlobalValue, words[i]) && i+1 < len(words) {
				i++
				spelled = append(spelled, words[i])
			}

			i++
		}

		if i < len(words) && (words[i] == "container" || words[i] == "image") {
			spelled = append(spelled, words[i])
			i++
		}

		if i < len(words) && slices.Contains(auditDockerRefused, words[i]) {
			out = append(out, strings.Join(append(spelled, words[i]), " "))
		}
	}

	return out
}

// auditCreateAssign matches a variable assigned the ID of a container a
// docker create makes, with or without a timeout, and what follows create.
var auditCreateAssign = mustCompile(`(?:^|[\s;&|])([A-Za-z_][A-Za-z0-9_]*)="\$\((?:` + auditTimeoutCmd + ` \S+ )?docker (?:container )?create( [^\n]*)?`)

// auditStart matches a docker start and its arguments.
var auditStart = mustCompile("(?:^|[\\s;&|(`\"'])docker (?:container )?start( [^\\n]*)?")

// auditSigProxy matches a --sig-proxy flag, bare or with a value, among a
// docker start's arguments.
var auditSigProxy = mustCompile(`(?:^|\s)--sig-proxy(?:[=\s]|$)`)

// auditStartVar matches a variable a docker start names.
var auditStartVar = mustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?`)

// containerStarts holds every docker start outside the model job to a
// container that a docker create made with the four flags (review round D of
// PR 5c, B4): a variable every create assigns with --read-only --network none
// --cap-drop ALL --security-opt no-new-privileges first. A staging container,
// created with no flag, only receives inputs by docker cp, and is never
// started.
func (a *auditReader) containerStarts() {
	model := a.jobLines("model")
	hardened := map[string]bool{}

	code := func(i int) bool {
		return !model[i+1] && !strings.HasPrefix(strings.TrimSpace(a.r.raw[i]), "#")
	}

	for i, line := range a.r.raw {
		if !code(i) {
			continue
		}

		for _, m := range auditCreateAssign.FindAllStringSubmatch(line, -1) {
			ok, seen := hardened[m[1]]
			flagged := strings.HasPrefix(m[2], strings.TrimPrefix(auditContainerFlags, "docker create")+" ")
			hardened[m[1]] = flagged && (ok || !seen)
		}
	}

	for i, line := range a.r.raw {
		// A message line that names docker start (row 14's limits line of a
		// start that failed, round 7 of issue #1016) runs none, unless a
		// command substitution in it does.
		if !code(i) || (auditMessageLine.MatchString(line) && !strings.Contains(line, "$(") && !strings.Contains(line, "`")) {
			continue
		}

		for _, m := range auditStart.FindAllStringSubmatch(line, -1) {
			v := auditStartVar.FindStringSubmatch(m[1])

			// docker start has no --sig-proxy flag (round 6 of issue #1016, the
			// reviewer's finding): only docker run and docker attach take it, so
			// the start fails at once with unknown flag, and a loop that counts
			// its exit as a part that ran reports work that never happened.
			if auditSigProxy.MatchString(m[1]) {
				a.r.fail("line %d: %q runs docker start with --sig-proxy: docker start has no --sig-proxy flag (only docker run and docker attach take it), so the start fails at once "+
					"with unknown flag; bound an attached start with timeout -s KILL instead, whose SIGKILL ends the CLI at the deadline (issue #1016)",
					i+1, strings.TrimSpace(line))
			}

			switch {
			case v == nil:
				a.r.fail("line %d: %q runs docker start of no container a variable names, want ${cid}, the container a docker create made with %s (ADR 0040)",
					i+1, strings.TrimSpace(line), strings.TrimPrefix(auditContainerFlags, "docker create "))
			case !hardened[v[1]]:
				a.r.fail("line %d: %q runs docker start of ${%s}, which no docker create made with %s first: only such a container is started, and a staging container never is (ADR 0040)",
					i+1, strings.TrimSpace(line), v[1], strings.TrimPrefix(auditContainerFlags, "docker create "))
			}
		}
	}
}

// auditSection is one job of the workflow as its raw lines hold it: its key
// and the indexes of its lines in raw, from its key's line to the line before
// the next job's key.
type auditSection struct {
	key        string
	start, end int
}

// sections returns the jobs as the raw lines hold them, so that a line the
// YAML reader cannot place is still its job's, and a job key that appears twice
// is two sections.
func (a *auditReader) sections() []auditSection {
	var out []auditSection

	inJobs := false

	for i, line := range a.r.raw {
		if line == "jobs:" || strings.HasPrefix(line, "jobs: ") {
			inJobs = true

			continue
		}

		if !inJobs || !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			continue
		}

		if k, _, ok := yamlread.KeyValue(strings.TrimSpace(line)); ok {
			if len(out) > 0 {
				out[len(out)-1].end = i
			}

			out = append(out, auditSection{key: k, start: i, end: len(a.r.raw)})
		}
	}

	return out
}

// jobLines returns the line numbers of every section of the job key.
func (a *auditReader) jobLines(key string) map[int]bool {
	lines := map[int]bool{}

	for _, s := range a.sections() {
		if s.key != key {
			continue
		}

		for i := s.start; i < s.end; i++ {
			lines[i+1] = true
		}
	}

	return lines
}

// modelStepLines returns the line numbers of the step named name in the model
// job, read from the parsed step list (round 4's audit of issues #625 and
// #627): the entry of jobs.model.steps that has a name: key equal to name, wherever
// that key stands among the entry's keys, from its dash line to its block's
// last line. A "- name:" line inside another step's run: literal block belongs
// to that step and opens no step of its own. It fails closed: when the
// document could not be split, or the job's steps or the entry cannot be
// read, or when no entry or more than one has that name, it returns no line,
// so a rule that admits only that step's lines refuses every line.
func (a *auditReader) modelStepLines(name string) map[int]bool {
	lines := map[int]bool{}

	if a.lines == nil {
		return lines
	}

	block, err := yamlread.Walk(a.lines, "jobs", "model", "steps")
	if err != nil {
		return lines
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		return lines
	}

	var found []yamlread.Item

	for _, it := range items {
		entries, err := yamlread.Mapping(it.Lines)
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.Key != "name" {
				continue
			}

			if value, err := yamlread.Single(e); err == nil && value == name {
				found = append(found, it)
			}
		}
	}

	if len(found) != 1 {
		return lines
	}

	last := found[0].Num
	for _, l := range found[0].Lines {
		last = max(last, l.Num)
	}

	for num := found[0].Num; num <= last; num++ {
		lines[num] = true
	}

	return lines
}

// runLines returns the line numbers of the run: scripts of the job key's
// steps, from the line below each run: key to its block's last line, so a
// step's name or another key, whose text is no shell, is none of them. It
// returns no line when the document or the job's steps cannot be read; the
// rules that read them refuse that document already.
func (a *auditReader) runLines(key string) map[int]bool {
	lines := map[int]bool{}

	if a.lines == nil {
		return lines
	}

	block, err := yamlread.Walk(a.lines, "jobs", key, "steps")
	if err != nil {
		return lines
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		return lines
	}

	for _, it := range items {
		entries, err := yamlread.Mapping(it.Lines)
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.Key != "run" || len(e.Block) == 0 {
				continue
			}

			last := e.Num
			for _, l := range e.Block {
				last = max(last, l.Num)
			}

			for num := e.Num + 1; num <= last; num++ {
				lines[num] = true
			}
		}
	}

	return lines
}

// keys reads lines as a block mapping and reports every key outside want and
// every key of required it lacks. It returns the entries it read, nil when it
// cannot read them.
func (a *auditReader) keys(lines []yamlread.Line, path string, want, required []string) map[string]yamlread.Entry {
	if lines == nil {
		return nil
	}

	entries, err := yamlread.Mapping(lines)
	if err != nil {
		a.r.fail("%s: %v", path, err)

		return nil
	}

	got := make(map[string]yamlread.Entry, len(entries))

	for _, e := range entries {
		got[e.Key] = e

		if !slices.Contains(want, e.Key) {
			a.r.fail("line %d: %s holds the key %q, want only %s", e.Num, path, e.Key, strings.Join(want, ", "))
		}
	}

	for _, key := range required {
		if _, found := got[key]; !found {
			a.r.fail("%s holds no %q, want %s", path, key, strings.Join(required, ", "))
		}
	}

	return got
}

// exact checks that e's value is the one scalar want.
func (a *auditReader) exact(e yamlread.Entry, path, want, why string) {
	value, err := yamlread.Single(e)
	if err != nil {
		a.r.fail("%s: %v", path, err)

		return
	}

	if value != want {
		a.r.fail("line %d: %s is %q, want %s%s", e.Num, path, value, want, why)
	}
}

// schema checks the workflow's frame and its jobs.
func (a *auditReader) schema(lines []yamlread.Line) {
	top := a.keys(lines, "the audit workflow", []string{"name", "on", "permissions", "concurrency", "jobs"},
		[]string{"name", "on", "permissions", "concurrency", "jobs"})
	if top == nil {
		return
	}

	if e, ok := top["name"]; ok {
		a.exact(e, "the audit workflow's name", auditWorkflowName, "")
	}

	if e, ok := top["env"]; ok {
		a.shellEnv(e, "the audit workflow")
	}

	if e, ok := top["on"]; ok {
		a.triggers(e)
	}

	if e, ok := top["permissions"]; ok {
		a.r.emptyMapping(e, "the audit workflow's top-level permissions")
	}

	if e, ok := top["concurrency"]; ok {
		c := a.keys(a.r.block(e, "concurrency"), "concurrency", []string{"group", "cancel-in-progress"}, []string{"group", "cancel-in-progress"})
		if g, ok := c["group"]; ok {
			a.exact(g, "concurrency: group", auditGroup, ": the guard condition, and a group of its own (skipped-<run ID>) for a run the guard skips")
		}

		if p, ok := c["cancel-in-progress"]; ok {
			a.exact(p, "concurrency: cancel-in-progress", "false", ": a run is never cancelled")
		}
	}

	e, ok := top["jobs"]
	if !ok {
		return
	}

	keys := make([]string, 0, len(auditJobs))
	for _, j := range auditJobs {
		keys = append(keys, j.key)
	}

	jobs := a.keys(a.r.block(e, "jobs"), "jobs", keys, keys)

	for _, spec := range auditJobs {
		if job, ok := jobs[spec.key]; ok {
			a.job(job, spec)
		}
	}
}

// triggers checks on:: workflow_dispatch, with nothing below it, and the one
// schedule entry (PRD #175 milestone 3, ADR 0040).
func (a *auditReader) triggers(e yamlread.Entry) {
	want := []string{"workflow_dispatch", "schedule"}
	on := a.keys(a.r.block(e, "on"), "on", want, want)

	if s, ok := on["schedule"]; ok {
		a.schedule(s)
	}

	dispatch, ok := on["workflow_dispatch"]
	if !ok {
		return
	}

	if dispatch.Value != "" {
		a.r.fail("line %d: on: workflow_dispatch is %q, want nothing: the dispatch takes no inputs", dispatch.Num, dispatch.Value)
	}

	if len(dispatch.Block) == 0 {
		return
	}

	entries, err := yamlread.Mapping(dispatch.Block)
	if err != nil {
		a.r.fail("on: workflow_dispatch: %v", err)

		return
	}

	for _, d := range entries {
		a.r.fail("line %d: on: workflow_dispatch holds %q, want nothing: the dispatch takes no inputs, so no caller chooses a value of the run", d.Num, d.Key)
	}
}

// schedule checks on: schedule: exactly one entry, whose only key is cron and
// whose value is auditScheduleCron: the one cadence the publish core's gap threshold
// accounts for (PRD #175 milestone 3, ADR 0040; test/architecture's
// TestAuditScheduleGapThreshold derives the threshold from it).
func (a *auditReader) schedule(e yamlread.Entry) {
	const path = "on: schedule"

	block := a.r.block(e, path)
	if block == nil {
		return
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		a.r.fail("%s: %v", path, err)

		return
	}

	if len(items) != 1 {
		a.r.fail("line %d: %s holds %d cron entries, want exactly one, cron: '%s': the one cadence the gap threshold accounts for", e.Num, path, len(items), auditScheduleCron)

		return
	}

	entry := a.r.exactKeys(items[0].Lines, path+": entry", "cron")
	if c, ok := entry["cron"]; ok {
		a.exact(c, path+": cron", auditScheduleCron, ": monthly, 04:17 UTC on the 3rd, the cadence the gap threshold accounts for")
	}
}

// job checks one job against its spec.
func (a *auditReader) job(e yamlread.Entry, spec auditJob) {
	path := "jobs: " + spec.key

	want := []string{"name", "runs-on", "timeout-minutes", "if", "environment", "permissions", "steps"}
	if spec.needs != "" {
		want = append(want, "needs")
	}

	keys := a.keys(a.r.block(e, path), path, want, want)
	if keys == nil {
		return
	}

	// The keys' allow list refuses a job-level env: already; its names are
	// still read, so a GIT_ one draws its own message too.
	if v, ok := keys["env"]; ok {
		if spec.gitStep != "" {
			a.gitEnv(v, path)
		}

		a.shellEnv(v, path)
	}

	if v, ok := keys["name"]; ok {
		a.exact(v, path+": name", spec.name, "")
	}

	if v, ok := keys["needs"]; ok {
		a.exact(v, path+": needs", spec.needs, ": the jobs run in order, each on the one before's ciphertext")
	}

	if v, ok := keys["runs-on"]; ok {
		a.exact(v, path+": runs-on", auditRunner, ", never a moving image: the jobs run GNU's coreutils by their /usr/bin/gnu<tool> paths, which ubuntu-26.04 installs beside uutils', and the wrapper's option analysis assumes them (issue #577, ADR 0040)")
	}

	if v, ok := keys["timeout-minutes"]; ok {
		a.timeout(v, path, auditJobLimit-1)
	}

	if v, ok := keys["if"]; ok {
		a.exact(v, path+": if", auditIf, ": the guard condition, verbatim")
	} else {
		a.r.fail("%s has no if:, want the guard condition %s", path, auditIf)
	}

	if v, ok := keys["environment"]; ok {
		a.exact(v, path+": environment", auditEnvironment, ": the environment limited to main")
	}

	if v, ok := keys["permissions"]; ok {
		a.permissions(v, path, spec.permissions)
	}

	if v, ok := keys["steps"]; ok {
		steps := a.steps(v, path, spec)

		if t, ok := keys["timeout-minutes"]; ok && spec.stepsWithinJob {
			a.stepsWithin(t, path, steps)
		}
	}
}

// gitEnv refuses every name of an env: that starts with GIT_ (issue #627,
// round 3's audit and review): GIT_CONFIG_COUNT with its GIT_CONFIG_KEY_n and
// GIT_CONFIG_VALUE_n settles a config for a git run with no option on its
// line, and GIT_DIR, GIT_EXEC_PATH and GIT_TEMPLATE_DIR name a repository, a
// program or a template the same way.
func (a *auditReader) gitEnv(e yamlread.Entry, path string) {
	for _, l := range a.r.block(e, path+": env") {
		name, _, _ := strings.Cut(l.Text, ":")
		name = strings.Trim(strings.TrimSpace(name), `"'`)

		if strings.HasPrefix(name, "GIT_") {
			a.r.fail("line %d: %s sets %s in its env:, want no GIT_ variable in the model job, since git's config through the environment settles a config, hook or program for a git run whose line names none (ADR 0040, issue #627)", l.Num, path, name)
		}
	}
}

// auditShellStartupNames are the variables bash reads when it starts (round 9
// of issue #1016, E1): it sources BASH_ENV (and ENV in POSIX mode), takes
// options from SHELLOPTS and BASHOPTS, runs PROMPT_COMMAND and expands PS4,
// splits words on IFS, imports SECONDS as its clock and imports a function
// from a BASH_FUNC_<name>%% variable. A run: step's script, pinned or not,
// is bounded only when no env: hands bash one of them.
var auditShellStartupNames = []string{"BASH_ENV", "ENV", "SHELLOPTS", "BASHOPTS", "PROMPT_COMMAND", "PS4", "SECONDS", "IFS"}

// auditShellFunctionPrefix starts the name of a variable bash imports as a
// function.
const auditShellFunctionPrefix = "BASH_FUNC_"

// shellStartup refuses name, set in an env: on line num, when bash reads it
// as it starts (auditShellStartupNames, auditShellFunctionPrefix).
func (a *auditReader) shellStartup(num int, path, name string) {
	if slices.Contains(auditShellStartupNames, name) || strings.HasPrefix(name, auditShellFunctionPrefix) {
		a.r.fail("line %d: %s sets %s in its env:, want none of %s or %s*: bash reads it as the shell starts, before any line of the script, "+
			"so it changes what every run: step's script does, a verbatim pinned one included (issue #1016, ADR 0040)",
			num, path, name, strings.Join(auditShellStartupNames, ", "), auditShellFunctionPrefix)
	}
}

// shellEnv refuses every shell-startup name (shellStartup) of a workflow's or
// a job's env:, which the keys' allow lists refuse already: its names are
// still read, so such a name draws its own message too.
func (a *auditReader) shellEnv(e yamlread.Entry, path string) {
	for _, l := range a.r.block(e, path+": env") {
		name, _, _ := strings.Cut(l.Text, ":")
		a.shellStartup(l.Num, path, strings.Trim(strings.TrimSpace(name), `"'`))
	}
}

// auditJobOverhead is the time a job's timeout counts beyond its steps: the
// runner's job set-up and the actions' post steps.
const auditJobOverhead = 5

// stepsWithin holds a job's steps' timeout-minutes, and auditJobOverhead, to
// the job's own (review round D of PR 5c, A4): when they add up to more, the
// job's timeout can fire while a step is still within its own, and then no
// later step runs at all.
func (a *auditReader) stepsWithin(t yamlread.Entry, path string, steps []auditParsedStep) {
	value, err := yamlread.Single(t)
	if err != nil {
		return
	}

	job, err := strconv.Atoi(value)
	if err != nil {
		return
	}

	sum := 0

	for _, s := range steps {
		e, ok := s.keys["timeout-minutes"]
		if !ok {
			continue
		}

		v, err := yamlread.Single(e)
		if err != nil {
			continue
		}

		n, err := strconv.Atoi(v)
		if err != nil {
			continue
		}

		sum += n
		if sum+auditJobOverhead > job {
			a.r.fail("line %d: %s: its steps' timeout-minutes add up to %d at the step %q, which with the job's %d minutes of set-up and post steps is past the job's timeout-minutes of %d: "+
				"the steps stay within the job's timeout, so that a step's own timeout fires before the job's (ADR 0040)", e.Num, path, sum, s.name, auditJobOverhead, job)

			return
		}
	}
}

// timeout checks a timeout-minutes: a whole number of minutes, 1 to most.
func (a *auditReader) timeout(e yamlread.Entry, path string, most int) {
	value, err := yamlread.Single(e)
	if err != nil {
		a.r.fail("%s: timeout-minutes: %v", path, err)

		return
	}

	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > most {
		a.r.fail("line %d: %s: timeout-minutes is %q, want a whole number from 1 to %d, below GitHub's limit of %d", e.Num, path, value, most, auditJobLimit)
	}
}

// permissions checks a job's scopes: exactly want, each read.
func (a *auditReader) permissions(e yamlread.Entry, path string, want []string) {
	path += ": permissions"

	got := a.keys(a.r.block(e, path), path, want, want)

	for _, scope := range want {
		v, ok := got[scope]
		if !ok {
			continue
		}

		value, err := yamlread.Single(v)
		if err != nil {
			a.r.fail("%s: %s: %v", path, scope, err)

			continue
		}

		if value != "read" {
			a.r.fail("line %d: %s: %s is %s, want read: no job of the audit writes through GITHUB_TOKEN", v.Num, path, scope, value)
		}
	}
}

// auditParsedStep is one step as read.
type auditParsedStep struct {
	name string
	num  int
	// last is the line number of the step's last content line.
	last int
	keys map[string]yamlread.Entry
}

// steps checks a job's steps: the closed list, in order, and each step. It
// returns the steps it read.
func (a *auditReader) steps(e yamlread.Entry, path string, spec auditJob) []auditParsedStep {
	block := a.r.block(e, path+": steps")
	if block == nil {
		return nil
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		a.r.fail("%s: steps: %v", path, err)

		return nil
	}

	parsed := make([]auditParsedStep, 0, len(items))

	// Only the model job's steps may name their shell: (issue #1077 part 4):
	// step holds its sudo-capable steps to the privileged shell and its other
	// steps to none. Every other job's step runs GitHub's default shell.
	stepKeys := []string{"name", "id", "if", "uses", "with", "env", "run", "timeout-minutes", "continue-on-error"}
	if spec.privilegedShells {
		stepKeys = append(stepKeys, "shell")
	}

	for i, it := range items {
		stepPath := fmt.Sprintf("%s: step %d (line %d)", path, i+1, it.Num)

		keys := a.keys(it.Lines, stepPath, stepKeys, []string{"name"})
		if keys == nil {
			continue
		}

		name := ""
		if n, ok := keys["name"]; ok {
			value, err := yamlread.Single(n)
			if err != nil {
				a.r.fail("%s: name: %v", stepPath, err)
			}

			name = value
		}

		last := it.Num
		if n := len(it.Lines); n > 0 {
			last = it.Lines[n-1].Num
		}

		parsed = append(parsed, auditParsedStep{name: name, num: it.Num, last: last, keys: keys})
	}

	a.stepOrder(path, parsed, spec)
	a.gnuCoreutils(path, parsed, spec.key)

	downloaded := false

	for _, s := range parsed {
		var want *auditStep

		for i := range spec.steps {
			if spec.steps[i].name == s.name {
				want = &spec.steps[i]
			}
		}

		a.step(s, fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num), want, downloaded)

		if spec.privilegedShells {
			a.privilegedShell(s, fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num), want)
		}

		if e, ok := s.keys["env"]; ok && spec.gitStep != "" {
			a.gitEnv(e, fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num))
		}

		// A script the reader cannot follow was reported by step already.
		if run, ok := s.keys["run"]; ok {
			text, err := yamlread.LiteralBlock(a.r.raw, run)
			if err == nil && modDownload.re.MatchString(text) {
				downloaded = true
			}

			if err == nil && spec.stepsWithinJob {
				a.fit(withoutComments(strings.Split(text, "\n")), fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num), stepMinutes(s))
			}

			// The download step installs the tools and runs none of them on the
			// repository; its one run, trivy's database download, has a timeout.
			if err == nil && spec.boundsTools && (want == nil || !want.guardsChecksums) {
				a.toolRuns(withoutComments(strings.Split(text, "\n")), fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num))
				a.dockerRuns(withoutComments(strings.Split(text, "\n")), fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num))
				a.whyIDs(withoutComments(strings.Split(text, "\n")), fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num))
			}
		}
	}

	return parsed
}

// stepMinutes returns a step's timeout-minutes, 0 when it has none the reader
// can follow (step reports that).
func stepMinutes(s auditParsedStep) int {
	t, ok := s.keys["timeout-minutes"]
	if !ok {
		return 0
	}

	v, err := yamlread.Single(t)
	if err != nil {
		return 0
	}

	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}

	return n
}

// stepOrder holds the job's steps to the closed list: every name on it, in its
// order, none twice, none missing.
func (a *auditReader) stepOrder(path string, got []auditParsedStep, spec auditJob) {
	index := map[string]int{}
	for i, s := range spec.steps {
		index[s.name] = i
	}

	seen := map[string]bool{}
	last, lastName := -1, ""

	for _, s := range got {
		i, known := index[s.name]
		if !known {
			a.r.fail("line %d: %s holds the step %q, which is no step of the %s job: its steps are a closed list (ADR 0040)", s.num, path, s.name, spec.key)

			continue
		}

		if seen[s.name] {
			a.r.fail("line %d: %s holds the step %q twice", s.num, path, s.name)

			continue
		}

		seen[s.name] = true

		if i < last {
			a.r.fail("line %d: %s runs the step %q after %q, want it before", s.num, path, s.name, lastName)

			continue
		}

		last, lastName = i, s.name
	}

	for _, s := range spec.steps {
		if !seen[s.name] {
			a.r.fail("%s holds no step %q", path, s.name)
		}
	}

	if spec.downloadsModules != "" && !seen[spec.downloadsModules] {
		a.r.fail("%s has no step %q that runs go mod download, after which every Go command runs offline", path, spec.downloadsModules)
	}
}

// step checks one step: its timeout, its action or script, and what its spec,
// when it has one, wants of it.
func (a *auditReader) step(s auditParsedStep, path string, want *auditStep, downloaded bool) {
	minutes := 0

	if t, ok := s.keys["timeout-minutes"]; ok {
		a.timeout(t, path, auditJobLimit-1)

		if v, err := yamlread.Single(t); err == nil {
			minutes, _ = strconv.Atoi(v)
		}
	} else {
		a.r.fail("%s has no timeout-minutes, want one on every step", path)
	}

	uses, hasUses := s.keys["uses"]
	run, hasRun := s.keys["run"]

	if hasUses == hasRun {
		a.r.fail("%s holds %s, want exactly one of uses: and run:", path, map[bool]string{true: "both uses: and run:", false: "neither uses: nor run:"}[hasUses])
	}

	// with: gives an action its inputs; on a run: step it sets nothing GitHub
	// reads, so it is no shape a step takes (issue #1077 part 1).
	if w, ok := s.keys["with"]; ok && hasRun {
		a.r.fail("line %d: %s holds with: on a run: step, which gives no action an input: want no with: on a run: step (ADR 0040, issue #1077)", w.Num, path)
	}

	env := a.env(s, path)

	a.stepID(s, path, want)
	a.closedShape(s, path, want, minutes)
	a.condition(s, path, want)
	a.continueOnError(s, path, want)

	if want != nil {
		a.reads(path, want, env)
	}

	if hasUses {
		a.action(s, uses, path, want)
	}

	if want != nil && want.minutes != 0 && minutes != want.minutes {
		a.r.fail("%s: timeout-minutes is %d, want exactly %d: the step's short timeout keeps a stalled command from spending the job's budget (ADR 0040, issue #836)", path, minutes, want.minutes)
	}

	if hasRun {
		a.run(run, path, want, env, downloaded, minutes)
	}
}

// closedShape holds a closed step (auditStep.closed, issue #1077 part 1) to
// its shape: an id: only where its spec names one, which stepID holds
// exactly, a timeout-minutes, which step holds to its spec's exactly, and no
// blank line in it or right after its last line, which would add a trailing
// blank line to its pinned run: script that the script's reader drops.
func (a *auditReader) closedShape(s auditParsedStep, path string, want *auditStep, minutes int) {
	if want == nil || !want.closed {
		return
	}

	if e, ok := s.keys["id"]; ok && want.id == "" {
		a.r.fail("line %d: %s holds an id:, want none: its shape is closed, and no step reads its outputs (ADR 0040, issue #1077)", e.Num, path)
	}

	if want.minutes == 0 || minutes == 0 {
		a.r.fail("%s: timeout-minutes is %d, want exactly %d: its shape is closed (ADR 0040, issue #1077)", path, minutes, want.minutes)
	}

	// Line n (1-based, as s.num and s.last are) is a.r.raw[n-1]. The element
	// after the file's final newline is no line, so lines stops before it.
	lines := len(a.r.raw)
	if lines > 0 && a.r.raw[lines-1] == "" {
		lines--
	}

	// The step's own lines, then the one line right after its last, where a
	// blank line would add a trailing blank line to its pinned run: script.
	for n := s.num; n <= s.last+1 && n <= lines; n++ {
		if strings.TrimSpace(a.r.raw[n-1]) == "" {
			a.r.fail("line %d: %s holds a blank line, want none in it or right after it: its shape is closed, and a trailing blank line its run: script's reader drops is still no line of its pin (ADR 0040, issue #1077)", n, path)
		}
	}
}

// auditPrivilegedShell is the shell: of each sudo-capable model job step
// (issue #1077 part 4, ADR 0040): bash by its absolute path, so no directory
// earlier on PATH picks the shell, with GitHub's default bash options, so set
// -e and pipefail still hold from the first line, and -p, so bash reads no
// BASH_ENV or ENV file and imports no function from the environment.
const auditPrivilegedShell = "/usr/bin/bash --noprofile --norc -p -eo pipefail {0}"

// privilegedShell holds a model job step's shell: (issue #1077 part 4): a
// sudo-capable step (auditStep.privilegedShell) names exactly
// auditPrivilegedShell, and every other step of the job names none.
func (a *auditReader) privilegedShell(s auditParsedStep, path string, want *auditStep) {
	e, ok := s.keys["shell"]

	if want == nil || !want.privilegedShell {
		if ok {
			a.r.fail("line %d: %s holds a shell:, want none: only the model job's sudo-capable steps name their shell, the privileged one (ADR 0040, issue #1077)", e.Num, path)
		}

		return
	}

	if !ok {
		a.r.fail("%s has no shell:, want shell: %s: a sudo-capable step runs under a bash that reads no BASH_ENV or ENV file and imports no function, with -e and pipefail kept (ADR 0040, issue #1077)", path, auditPrivilegedShell)

		return
	}

	a.exact(e, path+": shell:", auditPrivilegedShell, ": a sudo-capable step runs under a bash that reads no BASH_ENV or ENV file and imports no function, with -e and pipefail kept (ADR 0040, issue #1077)")
}

// stepID checks the id: of a step whose spec names one: exactly that id, the
// name the steps that read its outputs use (issue #1000).
func (a *auditReader) stepID(s auditParsedStep, path string, want *auditStep) {
	if want == nil || want.id == "" {
		return
	}

	e, ok := s.keys["id"]
	if !ok {
		a.r.fail("%s has no id:, want id: %s, the name its outputs or outcome are read by (issues #1000, #1028)", path, want.id)

		return
	}

	a.exact(e, path+": id", want.id, ": the name its outputs or outcome are read by (issues #1000, #1028)")
}

// condition checks a step's if: against its spec's cond: exactly that
// condition where the spec names one, and no if: anywhere else (issue #1028).
// The steps after the fuzz step hold the cancelled guard, so a fuzz step that
// does not finish still lets the results be recorded, encrypted and uploaded,
// and a cancelled run still stops them;
// always() in its place, or a guard dropped, is refused by the exact match, as
// is an if: that would skip any other step, a check among them.
func (a *auditReader) condition(s auditParsedStep, path string, want *auditStep) {
	e, ok := s.keys["if"]
	cond := ""

	if want != nil {
		cond = want.cond
	}

	// The reason follows the condition: the recording step runs after a
	// failure before the fuzz step too, the rest of the tail only under the
	// narrowed guard.
	reason := "every step after the recording step runs unless the run is cancelled, never on always(), and only while the job has not failed or the fuzz step's outcome is failure (issue #1028, ADR 0040)"
	if cond == auditFuzzRecordIf {
		reason = "the recording step runs unless the run is cancelled, never on always(), whenever the fuzz step did not succeed, also when a failure before it skipped it (issue #1028, ADR 0040)"
	}

	switch {
	case cond != "" && !ok:
		a.r.fail("%s has no if:, want if: %s: %s", path, cond, reason)
	case cond != "":
		a.exact(e, path+": if", cond, ": "+reason)
	case ok:
		a.r.fail("line %d: %s holds an if:, which only the steps after the fuzz step hold, each its pinned condition: any other step runs while the job has not failed (issue #1028, ADR 0040)", e.Num, path)
	}
}

// continueOnError refuses continue-on-error on every step but the two whose
// spec holds it, the secrets reader's token step and the fuzz step, which must
// each hold exactly continue-on-error: true: a failed mint or a fuzz step that
// did not finish must not end the job, and a failure anywhere else must
// (issues #1000 and #1028, ADR 0040's amendment).
func (a *auditReader) continueOnError(s auditParsedStep, path string, want *auditStep) {
	e, ok := s.keys["continue-on-error"]

	switch {
	case want != nil && want.continueOnError && !ok:
		a.r.fail("%s has no continue-on-error: true: %s", path, want.continueWhy)
	case want != nil && want.continueOnError:
		a.exact(e, path+": continue-on-error", "true", ": "+want.continueWhy)
	case ok:
		a.r.fail("line %d: %s holds continue-on-error, which only the secrets reader's token step and the fuzz step hold: a failure of any other step ends the job (issues #1000 and #1028)", e.Num, path)
	}
}

// auditVar is one variable of a step's env:.
type auditVar struct {
	name, value string
	num         int
}

// env reads a step's env:, one NAME: value line each.
func (a *auditReader) env(s auditParsedStep, path string) []auditVar {
	e, ok := s.keys["env"]
	if !ok {
		return nil
	}

	lines := a.r.block(e, path+": env")

	var vars []auditVar

	for _, l := range lines {
		name, rest, found := strings.Cut(l.Text, ": ")
		a.shellStartup(l.Num, path, strings.Trim(strings.TrimSpace(name), `"'`))

		if l.Indent != lines[0].Indent || !found || name == "" || strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "" {
			a.r.fail("line %d: %s: env: %q is not one variable this reader understands", l.Num, path, l.Text)

			continue
		}

		value, err := yamlread.Scalar(strings.TrimSpace(rest))
		if err != nil {
			a.r.fail("line %d: %s: env: %s: %v", l.Num, path, name, err)

			continue
		}

		if slices.ContainsFunc(vars, func(v auditVar) bool { return v.name == name }) {
			a.r.fail("line %d: %s: env: %s is repeated", l.Num, path, name)
		}

		vars = append(vars, auditVar{name: name, value: value, num: l.Num})
	}

	return vars
}

// reads checks the credentials and variables the step's spec reads, and
// allows each on its line.
func (a *auditReader) reads(path string, want *auditStep, env []auditVar) {
	for _, read := range want.env {
		found := false

		for _, v := range env {
			if v.name == read.key && v.value == read.value {
				a.allow(v.num, read.value)

				found = true
			}
		}

		if !found {
			a.r.fail("%s has no %s: %s in its step-level env:", path, read.key, read.value)
		}
	}

	if want.githubToken && !hasVar(env, "GH_TOKEN", "${{ "+auditGitHubToken+" }}") {
		a.r.fail("%s has no GH_TOKEN: ${{ %s }} in its step-level env:, want it: the step reads GitHub's API with the job's token", path, auditGitHubToken)
	}

	for _, m := range want.envMatch {
		i := slices.IndexFunc(env, func(v auditVar) bool { return v.name == m.key })
		if i < 0 {
			a.r.fail("%s has no %s in its step-level env:, want %s", path, m.key, m.want)

			continue
		}

		if !m.re.MatchString(env[i].value) {
			a.r.fail("line %d: %s: env: %s is %q, want %s", env[i].num, path, m.key, env[i].value, m.want)
		}
	}

	for _, v := range env {
		if want.githubToken && v.name == "GH_TOKEN" && v.value == "${{ "+auditGitHubToken+" }}" {
			a.allow(v.num, v.value)
		}

		switch {
		case want.envNames != nil && len(want.envNames) == 0:
			a.r.fail("line %d: %s sets %s in its env:, want no env: at all", v.num, path, v.name)
		case want.envNames != nil && !slices.Contains(want.envNames, v.name):
			a.r.fail("line %d: %s sets %s in its env:, want only %s", v.num, path, v.name, strings.Join(want.envNames, ", "))
		case want.envShaped:
			a.modelEnvShape(path, v)
		}
	}
}

// auditModelEnvExact are the env: values of the eight pinned sudo-capable
// steps whose env: values their pins do not hold that are one expression,
// each exactly that expression.
var auditModelEnvExact = map[string]string{
	"CLAUDE_CODE_PIN_VERSION":   "${{ steps.claude-code-pin.outputs.version }}",
	"CLAUDE_CODE_PIN_INTEGRITY": "${{ steps.claude-code-pin.outputs.integrity }}",
	"GH_TOKEN":                  "${{ " + auditGitHubToken + " }}",
}

// auditModelEnvVersionShape is the shape of a *_VERSION pin: a version a
// Renovate bump writes, with no blank, quote, $ or shell operator.
// auditModelEnvSHA256Shape is the shape of a *_SHA256 pin.
const (
	auditModelEnvVersionShape = `^v?[0-9][0-9A-Za-z.+~-]*$`
	auditModelEnvSHA256Shape  = `^[0-9a-f]{64}$`
)

var (
	auditModelEnvVersion = mustCompile(auditModelEnvVersionShape)
	auditModelEnvSHA256  = mustCompile(auditModelEnvSHA256Shape)
)

// modelEnvShape holds an env: value of one of the eight pinned sudo-capable
// steps whose env: values their pins do not hold to its name's shape
// (issue #1071 round 4): a *_VERSION to auditModelEnvVersion, a *_SHA256 to 64 hex, and
// auditModelEnvExact's names to their one expression. The values are shapes,
// not pins, so a Renovate bump of a version or a digest still passes; a value
// a script expands unquoted, or into a command, then holds nothing the shell
// reads as code.
func (a *auditReader) modelEnvShape(path string, v auditVar) {
	want, shape := "", ""

	switch exact, ok := auditModelEnvExact[v.name]; {
	case ok:
		if v.value == exact {
			return
		}

		want = exact
	case strings.HasSuffix(v.name, "_VERSION"):
		if auditModelEnvVersion.MatchString(v.value) {
			return
		}

		want, shape = auditModelEnvVersionShape, "a version"
	case strings.HasSuffix(v.name, "_SHA256"):
		if auditModelEnvSHA256.MatchString(v.value) {
			return
		}

		want, shape = auditModelEnvSHA256Shape, "64 lower-case hex"
	default:
		a.r.fail("line %d: %s sets %s in its env:, a name with no shape this check holds it to, want only names whose value is a version, a SHA-256 or one listed expression (ADR 0040, issue #1071)", v.num, path, v.name)

		return
	}

	if shape == "" {
		a.r.fail("line %d: %s sets %s in its env: to %q, want exactly %s: the step runs while sudo still works, and its script's pin holds no env: value (ADR 0040, issue #1071)", v.num, path, v.name, v.value, want)

		return
	}

	a.r.fail("line %d: %s sets %s in its env: to %q, want %s (%s): the step runs while sudo still works and its script's pin holds no env: value, so a value its script expands holds nothing the shell reads as code (ADR 0040, issue #1071)", v.num, path, v.name, v.value, shape, want)
}

// allow records that the references in value are read on line num where the
// spec allows them.
func (a *auditReader) allow(num int, value string) {
	for _, m := range auditCredentialRef.FindAllStringSubmatch(value, -1) {
		a.allowed[num] = append(a.allowed[num], credentialName(m))
	}
}

// credentialName names the reference auditCredentialRef matched.
func credentialName(m []string) string {
	switch {
	case m[1] != "":
		return strings.ToLower(m[1]) + "." + m[2]
	case m[3] != "":
		return auditGitHubToken
	default:
		return "steps." + m[4] + ".outputs.token"
	}
}

// reach refuses every reference to a secret, a variable, the job's token or a
// step's token output on a line the spec does not allow it on, comments
// included.
func (a *auditReader) reach() {
	for i, line := range a.r.raw {
		num := i + 1

		for _, m := range auditCredentialRef.FindAllStringSubmatch(line, -1) {
			name := credentialName(m)
			if slices.Contains(a.allowed[num], name) {
				continue
			}

			where, known := auditReadWhere[name]
			if !known {
				where = "nowhere"
			}

			a.r.fail("line %d: %q reads %s, which the audit workflow reads %s (ADR 0040)", num, strings.TrimSpace(line), name, where)
		}
	}
}

// action checks a uses: step: its pin, its action, and its with:.
func (a *auditReader) action(s auditParsedStep, uses yamlread.Entry, path string, want *auditStep) {
	fields := strings.Fields(uses.Value)
	if len(fields) == 0 {
		a.r.fail("line %d: %s has an empty uses:", uses.Num, path)

		return
	}

	m := auditPin.FindStringSubmatch(uses.Value)
	action, _, _ := strings.Cut(fields[0], "@")

	switch {
	case m == nil:
		a.r.fail("line %d: %s uses %s, which is not pinned to a 40-hex commit with a version comment", uses.Num, path, fields[0])
	case m[3] == "":
		a.r.fail("line %d: %s uses %s@%s pinned without a version comment (# vX.Y.Z)", uses.Num, path, m[1], m[2])
	}

	if action == "actions/cache" || strings.HasPrefix(action, "actions/cache/") {
		a.r.fail("line %d: %s uses actions/cache: no job restores or saves an Actions cache, which another run could have written (ADR 0040)", uses.Num, path)
	}

	if !slices.Contains([]string{auditCheckout, auditUpload, auditAppToken}, action) {
		a.r.fail("line %d: %s uses %s, want only %s, %s and %s", uses.Num, path, action, auditCheckout, auditUpload, auditAppToken)

		return
	}

	if want != nil && want.uses != action {
		a.r.fail("line %d: %s uses %s, want %s", uses.Num, path, action, want.uses)

		return
	}

	with := s.keys["with"]

	switch action {
	case auditCheckout:
		a.checkout(with, path)
	case auditUpload:
		artifact := ""
		if want != nil {
			artifact = want.artifact
		}

		a.upload(with, path, artifact)
	case auditAppToken:
		a.appToken(with, path, want)
	}
}

// withKeys reads a step's with:, holding only want and every key of required.
func (a *auditReader) withKeys(with yamlread.Entry, path string, want, required []string) map[string]yamlread.Entry {
	if with.Num == 0 {
		a.r.fail("%s has no with:, want %s", path, strings.Join(required, ", "))

		return map[string]yamlread.Entry{}
	}

	keys := a.keys(a.r.block(with, path+": with"), path+": with", want, nil)

	for _, key := range required {
		if _, ok := keys[key]; !ok {
			a.r.fail("%s: with: holds no %s", path, key)
		}
	}

	return keys
}

// checkout checks a checkout's with:: the run's commit, no credential kept,
// no sparse checkout.
func (a *auditReader) checkout(with yamlread.Entry, path string) {
	keys := a.withKeys(with, path, []string{"ref", "persist-credentials", "fetch-depth"}, nil)

	if e, ok := keys["ref"]; ok {
		a.exact(e, path+": with: ref", "${{ github.sha }}", ": the commit the run started on")
	} else {
		a.r.fail("%s checks out without ref: ${{ github.sha }}, the commit the run started on", path)
	}

	if e, ok := keys["persist-credentials"]; ok {
		a.exact(e, path+": with: persist-credentials", "false", ": no credential is left in .git/config")
	} else {
		a.r.fail("%s has no persist-credentials: false, so the token stays in .git/config", path)
	}
}

// upload checks an upload's with:: the artifact's name, its ciphertext, a
// one-day retention.
func (a *auditReader) upload(with yamlread.Entry, path, artifact string) {
	keys := a.withKeys(with, path, []string{"name", "path", "retention-days", "if-no-files-found"},
		[]string{"name", "path", "retention-days", "if-no-files-found"})

	if artifact == "" {
		a.r.fail("%s uploads an artifact, want only %s, %s and %s", path, auditChecksArtifact, auditToolsArtifact, auditModelArtifact)

		return
	}

	if e, ok := keys["name"]; ok {
		a.exact(e, path+": with: name", artifact, ": the artifact's one name")
	}

	if e, ok := keys["path"]; ok {
		a.exact(e, path+": with: path", "${{ runner.temp }}/"+artifact+".age", ": the ciphertext alone")
	}

	if e, ok := keys["retention-days"]; ok {
		a.exact(e, path+": with: retention-days", "1", ": the ciphertext is kept one day")
	}

	if e, ok := keys["if-no-files-found"]; ok {
		a.exact(e, path+": with: if-no-files-found", "error", "")
	}
}

// appToken checks an App token step's with:: the App's client ID and key, and
// its permission-* inputs exactly as its spec lists them: the four writes on
// the publish job's mint (ADR 0040's amendment, issues #986 and #1014), and
// the exact read pair on the secrets reader's (issue #1000).
func (a *auditReader) appToken(with yamlread.Entry, path string, want *auditStep) {
	if want == nil {
		return
	}

	inputs := []string{"client-id", "private-key"}
	allowed := append(slices.Clone(inputs), a.appPermissions(with, path, want.appPermissions, want.appTokenRule)...)
	keys := a.withKeys(with, path, allowed, inputs)

	for _, read := range want.with {
		e, ok := keys[read.key]
		if !ok {
			continue
		}

		a.exact(e, path+": with: "+read.key, read.value, "")
		a.allow(e.Num, e.Value)
	}
}

// appPermissions holds the permission-* inputs of an App token step's with:
// to want, exactly, and returns their keys, so that withKeys does not refuse
// them a second time as unknown keys. With want empty every permission-* input
// is refused; with want given, an input want does not list, a value other than
// its own, an input given twice and an input of want missing are each
// refused, in rule's words. The keys
// are read off the block's own lines, lower-cased before the prefix check,
// since the mapping reader refuses an upper-case key outright and GitHub
// Actions reads an input's name without regard to case: a case variant is
// refused by this rule, by name, and never stands in for want's key. A with:
// that is missing or no mapping is left to withKeys to report.
func (a *auditReader) appPermissions(with yamlread.Entry, path string, want []auditRead, rule appTokenRule) []string {
	if with.Num == 0 {
		return nil
	}

	lines, err := yamlread.BlockValue(with, path+": with")
	if err != nil || len(lines) == 0 {
		return nil
	}

	var found []string

	seen := map[string]bool{}

	for _, l := range lines {
		if l.Indent != lines[0].Indent {
			continue
		}

		key, rest, ok := strings.Cut(l.Text, ":")
		if !ok || !strings.HasPrefix(strings.ToLower(key), auditAppPermissionPrefix) {
			continue
		}

		found = append(found, key)

		if len(want) > 0 {
			a.wantedPermission(l.Num, path, key, strings.TrimSpace(rest), want, rule, seen)

			continue
		}

		a.r.fail("line %d: %s: with: holds %s: the step asks for no permission-* input", l.Num, path, key)
	}

	for _, p := range want {
		if !seen[p.key] {
			a.r.fail("%s: with: holds no %s: %s: %s asks for exactly %s, so a mint the App cannot serve fails closed (%s)", path, p.key, p.value, rule.who, permissionList(want), rule.issue)
		}
	}

	return found
}

// wantedPermission checks one permission-* input of an App token step whose
// spec lists its permissions: key must be one of want, by its exact
// lower-case name, given once, with want's value.
func (a *auditReader) wantedPermission(num int, path, key, value string, want []auditRead, rule appTokenRule, seen map[string]bool) {
	i := slices.IndexFunc(want, func(p auditRead) bool { return p.key == key })
	if i < 0 {
		a.r.fail("line %d: %s: with: holds %s: %s asks for exactly %s, by those lower-case names, and no other permission (%s)", num, path, key, rule.who, permissionList(want), rule.issue)

		return
	}

	if seen[key] {
		a.r.fail("line %d: %s: with: holds %s twice: %s asks for each of %s once (%s)", num, path, key, rule.who, permissionList(want), rule.issue)
	}

	seen[key] = true

	if value != want[i].value {
		a.r.fail("line %d: %s: with: %s is %q, want %s: %s (%s)", num, path, key, value, want[i].value, rule.valueWhy, rule.issue)
	}
}

// permissionList names an App token step's permission-* inputs as the
// messages give them.
func permissionList(want []auditRead) string {
	parts := make([]string, 0, len(want))
	for _, p := range want {
		parts = append(parts, p.key+": "+p.value)
	}

	return strings.Join(parts, " and ")
}

// run checks a run: step's script; minutes is the step's timeout-minutes, 0
// when it has none.
func (a *auditReader) run(e yamlread.Entry, path string, want *auditStep, env []auditVar, downloaded bool, minutes int) {
	text, err := yamlread.LiteralBlock(a.r.raw, e)
	if err != nil {
		a.r.fail("%s: run: %v", path, err)

		return
	}

	lines := strings.Split(text, "\n")

	if lines[0] != "set -euo pipefail" {
		a.r.fail("line %d: %s's script starts %q, want set -euo pipefail", e.Num+1, path, lines[0])
	}

	offline := hasVar(env, "GOFLAGS", "-mod=readonly") && hasVar(env, "GOPROXY", "off")

	for i, line := range lines {
		num := e.Num + 1 + i

		if strings.Contains(line, "${{") {
			a.r.fail("line %d: %s's script holds an expression (%q), ${{ in a run: body: a value reaches the shell through env: and files alone", num, path, strings.TrimSpace(line))
		}

		trimmed := strings.TrimSpace(line)

		// A blank line after a \ line ends the command there (round 9 of issue
		// #1016, E3): the lines after it are a command of their own, while a
		// check that drops blank lines would see one command.
		if trimmed == "" && i > 0 && strings.HasSuffix(lines[i-1], `\`) {
			a.r.fail("line %d: %s's script holds a blank line after a \\ line: the blank line ends the command the \\ continues, so the lines after it are no part of it; take the blank line out", num, path)
		}

		if strings.HasPrefix(trimmed, "#") {
			// A comment line a \ continues joins the command before it as a
			// trailing comment, which cuts the continuation; withoutComments drops
			// it, so the command would look contiguous to the patterns.
			if i > 0 && strings.HasSuffix(lines[i-1], `\`) {
				a.r.fail("line %d: %s's script continues a \\ line with a comment (%q): the comment cuts the command it continues, so the lines after it are no part of it; put a comment before the command", num, path, trimmed)
			}

			continue
		}

		if auditTrailingComment.MatchString(line) {
			a.r.fail("line %d: %s's script holds a trailing comment (%q): a # at the start of a word comments out the rest of the line, a trailing \\ included, so a guard after it is no command; put a comment on a line of its own", num, path, trimmed)
		}

		if m := auditTempPath.FindStringSubmatch(line); m != nil {
			a.r.fail("line %d: %s names a path under %s (%q): no file of the audit lives under /tmp or /run, which the sandbox's Bash can read (ADR 0040)", num, path, m[1], trimmed)
		}

		// The wrapper build step's two records of the go it runs carry
		// GOFLAGS and GOPROXY like every other go command (issue #1071 round
		// 2): no line is exempt.
		if downloaded && !offline && auditGoCommand.MatchString(line) {
			if !strings.Contains(line, "GOFLAGS=-mod=readonly") {
				a.r.fail("line %d: %s runs a Go command after the module download without GOFLAGS=-mod=readonly (%q)", num, path, trimmed)
			}

			if !strings.Contains(line, "GOPROXY=off") {
				a.r.fail("line %d: %s runs a Go command after the module download without GOPROXY=off (%q)", num, path, trimmed)
			}
		}
	}

	// Every curl of every step is a download its guard must hold, whatever tool
	// it fetches: the list comes from the curls themselves (issue #941).
	a.curlDownloads(withoutComments(lines), path)

	if want == nil {
		return
	}

	if want.script != nil {
		a.pinnedScript(e.Num+1, path, lines, want.script)
	}

	if want.name == toolsEncryptStep {
		a.toolsArchiveInResults(e.Num+1, path, lines)
	}

	if want.verbatim != "" {
		a.verbatimScript(e.Num+1, path, lines, want.verbatim)
	}

	// A comment line is no command: a guard commented out is a guard
	// missing, and a commented copy stands in for no command in order.
	code := withoutComments(lines)

	for _, c := range want.runs {
		if !c.re.MatchString(code) {
			a.r.fail("%s runs no %s", path, c.want)
		}
	}

	for _, c := range want.refuses {
		if loc := c.re.FindStringIndex(code); loc != nil {
			a.r.fail("%s runs %s (%q)", path, c.want, lineAt(code, loc[0]))
		}
	}

	a.order(code, path, want.order)

	if want.tokenVar != "" {
		a.tokenLines(code, path, want.tokenVar)
	}

	if want.onlyCalls != nil {
		a.closedCalls(code, path, want.onlyCalls)
	}

	if want.check != "" {
		a.bounded(code, path, want.check)
	}

	if want.budget {
		a.budget(code, path, want.check, minutes)
	}

	if want.guardsChecksums {
		a.checksumGuards(code, path)
	}

	for _, tool := range want.downloads {
		a.download(code, path, tool)
	}

	if want.verifies {
		a.verifications(code, path, want.check)
		a.releaseBlocks(code, path, want.check)
	}

	if want.parts {
		a.partRecords(code, path, want.check)
	}

	for _, o := range want.outcomes {
		a.toolOutcomes(code, path, o)
	}
}

// auditTokenLines is how many code lines name the secrets reader's token
// variable: read_names's guard and its call (issue #1000).
const auditTokenLines = 2

// tokenLines refuses a script whose code names name on any line but two,
// read_names's guard and its call, which the step's runs pin: a third line
// could print the token or send it elsewhere (issue #1000).
func (a *auditReader) tokenLines(code, path, name string) {
	var lines []string

	for l := range strings.SplitSeq(code, "\n") {
		if strings.Contains(l, name) {
			lines = append(lines, strings.TrimSpace(l))
		}
	}

	if len(lines) != auditTokenLines {
		a.r.fail("%s names %s on %d script lines (%q), want exactly %d, read_names's guard and its call: the secrets reader's token goes to its names reads alone (issue #1000)", path, name, len(lines), lines, auditTokenLines)
	}
}

// closedCalls refuses every read_names line of a step's code that is not one
// of calls, whole on its line: the secrets reader's token reads the pinned
// names alone, never another endpoint or a filter that keeps a value (review
// round 2, D).
func (a *auditReader) closedCalls(code, path string, calls []string) {
	for l := range strings.SplitSeq(code, "\n") {
		t := strings.TrimSpace(l)
		if (t == "read_names" || strings.HasPrefix(t, "read_names ")) && !slices.Contains(calls, t) {
			a.r.fail("%s runs read_names as %q, want one of the pinned calls %q: the secrets reader's token reads those names alone (issue #1000)", path, t, calls)
		}
	}
}

// toolsArchiveInResults refuses the tool outputs' tar run with -C
// "${results}" outside a subshell that changed into the results: bash
// expands binary-vulnerabilities/*.json in its own working directory, never
// in tar's -C, so the glob would stay literal and --ignore-failed-read would
// drop every binary scan with a warning (re-review B1, issue #1044).
func (a *auditReader) toolsArchiveInResults(first int, path string, lines []string) {
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.Contains(t, `-C "${results}"`) && !strings.HasPrefix(t, `(cd "${results}" && `) {
			a.r.fail(`line %d: %s tars the tool outputs with -C "${results}", want (cd "${results}" && tar ...): bash expands binary-vulnerabilities/*.json in the step's working directory, so only a subshell inside the results archives the binary scans (issue #1044)`, first+i, path)
		}
	}
}

// pinnedScript refuses every line of a step's script that is not the line its
// pinned script holds at the same place, and a step shorter than its pin,
// naming the pinned line it drops; first is the script's first line's number.
// Each refusal names the pinned line it wanted, never the whole script (issue
// #847's review findings), so no line a deny list cannot read, such as a shell
// write to .git/config or .git/hooks or a set +e the lists read past, settles
// anything the step's checks rely on (ADR 0040, issues #627, #847).
func (a *auditReader) pinnedScript(first int, path string, lines, script []string) {
	// The YAML reader's final newline leaves one empty last line.
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}

	for i, line := range lines {
		switch {
		case i >= len(script):
			a.r.fail("line %d: %s holds a line its pinned script does not (%q): the pinned script ends before it (ADR 0040, issue #847)", first+i, path, strings.TrimSpace(line))
		case line != script[i]:
			a.r.fail("line %d: %s holds a line its pinned script does not (%q): want %q (ADR 0040, issue #847)", first+i, path, strings.TrimSpace(line), strings.TrimSpace(script[i]))
		}
	}

	// A step shorter than its pin names one pinned line it lacks (issue
	// #901); the per-line loop above already carries the exact mismatches.
	// A step whose every line matches the pin's head is cut short at its
	// end, and the line named is the pinned line after its last. Otherwise
	// the line named is the first pinned line it lacks, counted from its
	// end: the lines it shares with the pin's tail are kept, so a block
	// dropped from the middle is named by its own first line, the last of
	// the places the dropped lines could equally have stood. The line
	// comes from the pin, never from the workflow, so the message prints
	// it as the pin holds it, unquoted, to be read and searched for as the
	// step's own text.
	if len(lines) < len(script) {
		head := 0
		for head < len(lines) && lines[head] == script[head] {
			head++
		}

		missing := len(lines)
		if head < len(lines) {
			kept := 0
			for kept < len(lines) && lines[len(lines)-1-kept] == script[len(script)-1-kept] {
				kept++
			}

			missing = len(lines) - kept

			// The tail match is greedy: a pin whose dropped block ends with
			// the same line as the one before it (two blocks that each end
			// in fi, issue #1097's parents block before the /opt lock) can
			// be read as dropped one line earlier. Of the equivalent
			// places, name the last, the block's own first line.
			drop := len(script) - len(lines)
			for missing < len(lines) && script[missing] == script[missing+drop] {
				missing++
			}
		}

		a.r.fail("line %d: %s drops its pinned script's line `%s`: a step that drops pinned lines drops the checks they hold (ADR 0040, issue #847)", first+missing, path, strings.TrimSpace(script[missing]))
	}
}

// toolOutcome returns the pattern of a tool run's outcome, from the line after
// its command to its fi (review round I of PR 5c, L3): its exit recorded, then
// rc 124 as the check timed out, in not-run.txt and with its limits line, and
// any other non-zero exit as the check's tool-failed, each on a line of its own.
func toolOutcome(check string) *guardedRegexp {
	q := regexp.QuoteMeta(check)

	return mustCompile(`\A[ \t]*echo "\$\{rc\}" > "\$\{out\}/[^"\n]+\.exit"\n` +
		`[ \t]*if \[ "\$\{rc\}" -eq 124 \]; then\n` +
		`[ \t]+echo "` + q + ` timed-out" >> "\$\{results\}/not-run\.txt"\n` +
		`[ \t]+echo "` + q + `[^"\n]*" >> "\$\{results\}/limits\.txt"\n` +
		`[ \t]*elif \[ "\$\{rc\}" -ne 0 \]; then\n` +
		`[ \t]+echo "` + q + ` tool-failed" >> "\$\{results\}/not-run\.txt"\n` +
		`[ \t]*fi(?:\n|\z)`)
}

// toolOutcomes holds every run of o.run to its outcome branch right after it
// (review round I of PR 5c, L3): scorecard, trivy and docker pull exit non-zero
// only on an error, so a run that failed is a check that did not run, recorded
// in not-run.txt, never left to read as clean.
func (a *auditReader) toolOutcomes(code, path string, o auditOutcome) {
	outcome := toolOutcome(o.check)
	lines := strings.Split(code, "\n")

	for i := 0; i < len(lines); i++ {
		if !o.run.re.MatchString(lines[i]) {
			continue
		}

		end := i
		for end < len(lines)-1 && strings.HasSuffix(lines[end], `\`) {
			end++
		}

		if !outcome.MatchString(strings.Join(lines[end+1:], "\n")) {
			a.r.fail(`%s runs %s (%q) without its outcome branch, want right after it, each on a line of its own: echo "${rc}" > "${out}/<name>.exit", `+
				`if [ "${rc}" -eq 124 ]; then, echo "%s timed-out" >> "${results}/not-run.txt", echo "%s...: ..." >> "${results}/limits.txt", `+
				`elif [ "${rc}" -ne 0 ]; then, echo "%s tool-failed" >> "${results}/not-run.txt" and fi: the tool exits non-zero only on an error, `+
				`so a run that timed out or failed is the check not run, never clean (PRD #175 milestone 2, ADR 0040)`,
				path, o.run.want, strings.TrimSpace(lines[i]), o.check, o.check, o.check)
		}

		i = end
	}
}

// releaseBlocks holds row 7's two branches that decide what it verifies
// (review round I of PR 5c): the release's file checks run only inside the
// rel_ok gate the download sets (L2), and the if that verifies the image when
// its digest resolved records, in its else, the verifications it skipped (S4).
func (a *auditReader) releaseBlocks(code, path, check string) {
	lines := strings.Split(code, "\n")

	if i := lineMatching(lines, releaseFileGate.re); i >= 0 {
		_, fi := ifBlock(lines, i)
		body := strings.Join(lines[i+1:max(fi, i+1)], "\n")

		for _, c := range releaseFileChecks {
			if c.re.MatchString(code) && !c.re.MatchString(body) {
				a.r.fail(`%s runs %s outside its if [ "${rel_ok}" -eq 1 ]; then gate: %s's file checks run only when the download brought the release's files and checksums.txt, `+
					`so that a failed download is a check that did not run, never a checksum finding (PRD #175 milestone 2, ADR 0040)`, path, c.want, check)
			}
		}
	} else {
		a.r.fail(`%s runs no if [ "${rel_ok}" -eq 1 ]; then gate, on a line of its own, around the release's file checks: %s's filter, checksum check, listing and attestations `+
			`run only when the download brought the files and checksums.txt, so that a failed download is a check that did not run, never a checksum finding (PRD #175 milestone 2, ADR 0040)`,
			path, check)
	}

	i := lineMatching(lines, tagDigestBranch.re)
	if i < 0 {
		return
	}

	els, fi := ifBlock(lines, i)

	limits := mustCompile(`^[ \t]+echo "` + regexp.QuoteMeta(check) + `: [^"\n]+" >> "\$\{results\}/limits\.txt"$`)

	// Since review round K (B1) the else is a limits line alone: the release's
	// file checks may have run, so an unresolved digest is a part of the check
	// that was skipped, never the whole check that did not run.
	if els < 0 || fi != els+2 || !limits.MatchString(lines[els+1]) {
		a.r.fail(`%s's if [ -n "${tag_digest}" ]; then has no else that records what it skipped, want, each on a line of its own: else, `+
			`echo "%s: ..." >> "${results}/limits.txt" naming the signature and attestations not verified, and fi: an image digest that did not resolve is a limits line of the check, `+
			`never left silent and never the whole check not run, since its other parts may have run (PRD #175 milestone 2, ADR 0040)`, path, check)
	}
}

// auditNotRunLine matches a line that writes to not-run.txt; auditNotRunRecord
// one in the shape the checks job writes: echo "<check id> <why id>", whole.
var (
	auditNotRunLine   = mustCompile(`>>? "\$\{results\}/not-run\.txt"`)
	auditNotRunRecord = mustCompile(`^[ \t]*echo "([a-z0-9-]+) ([^"\s]+)" >> "\$\{results\}/not-run\.txt"$`)
	// auditPartExit is a part's exit recorded, the line ran_any=1 follows;
	// auditCreateExit is a container's create recorded, which no ran_any=1
	// follows (review round L of PR 5c, K2): a run whose create failed never
	// started.
	auditPartExit   = mustCompile(`^[ \t]*echo "\$\{rc\}" > "[^"\n]+\.exit"$`)
	auditCreateExit = mustCompile(`^[ \t]*echo "\$\{rc\}" > "[^"\n]+\.create\.exit"$`)
	// auditStepEndMessage is a message that may stand between a step-level
	// not-run record and the exit 0 that ends the step (review round M of PR
	// 5c, M1): a line of the check's limits or an ::error annotation, never a
	// finding or any other file; endsStep refuses one with a command
	// substitution.
	auditStepEndMessage = mustCompile(`^[ \t]*echo "(?:::error [^"\n]*"|[^"\n]*" >> "\$\{results\}/limits\.txt")$`)
)

// The lines of a failure before any part ran (review round M of PR 5c, M1):
// the branches its records stand in, and the step's guard after their fi.
const (
	auditRCTimedOut = `if [ "${rc}" -eq 124 ]; then`
	auditRCFailed   = `elif [ "${rc}" -ne 0 ]; then`
	auditRCGuard    = `if [ "${rc}" -ne 0 ]; then`
)

// auditWhyIDs are the why ids a not-run.txt line may end in (review round K of
// PR 5c, B2): exactly the keys of whyNotRun in
// ci/auditpublish/internal/publish/vocabulary.go, which the publish core
// renders and outside which it refuses the result, so that the run would
// publish no report. The check's test pins the two lists equal.
var auditWhyIDs = []string{
	"needs-admin-read", "no-fuzz-targets", "timed-out", "tool-failed",
	"results-missing", "read-refused", "image-not-pulled", "declined",
}

// whyIDs holds every not-run.txt line of a checks step to the shape echo
// "<check id> <why id>" >> "${results}/not-run.txt" and its why id to
// auditWhyIDs (review round K of PR 5c, B2).
func (a *auditReader) whyIDs(code, path string) {
	for _, line := range strings.Split(code, "\n") {
		if !auditNotRunLine.MatchString(line) {
			continue
		}

		m := auditNotRunRecord.FindStringSubmatch(line)
		if m == nil {
			a.r.fail(`%s writes to not-run.txt in another shape (%q), want echo "<check id> <why id>" >> "${results}/not-run.txt" on a line of its own: `+
				`the publish core reads each line as a check id and a why id, and refuses a result it cannot read, which publishes no report (PRD #175 milestone 2, ADR 0040)`,
				path, strings.TrimSpace(line))

			continue
		}

		if v := auditWhyDefault.FindStringSubmatch(m[2]); v != nil {
			a.whyVariable(code, path, m[1], v[1])

			continue
		}

		if !slices.Contains(auditWhyIDs, m[2]) {
			a.r.fail(`%s records %s %s in ${results}/not-run.txt, and %q is no why id the publish core holds (%s): `+
				`the core refuses a result whose why it cannot render, so the run publishes no report; a part of a check that was skipped is a limits line (PRD #175 milestone 2, ADR 0040)`,
				path, m[1], m[2], m[2], strings.Join(auditWhyIDs, ", "))
		}
	}
}

// auditWhyDefault is a not-run.txt line's why read from the shell variable
// why, with its default (review round L of PR 5c, K1); auditWhyWord is any
// line that names why as a shell word (round M, M2), auditWhyID the one shape
// such a line may take.
var (
	auditWhyDefault = mustCompile(`^\$\{why:-([^}]*)\}$`)
	auditWhyWord    = mustCompile(`(?:^|[^A-Za-z0-9_])why(?:[^A-Za-z0-9_]|$)`)
	auditWhyID      = mustCompile(`^[ \t]*why=([a-z0-9-]+)$`)
)

// whyVariable holds a not-run.txt line whose why is ${why:-<default>} to why
// ids alone (review round L of PR 5c, K1): its default, and every line of the
// step that names why as a shell word, outside comments, messages and that
// record, is why=<why id> on a line of its own (round M, M2: no read,
// printf -v, for, mapfile or ${why:=...} sets it), with an id of auditWhyIDs,
// so that the line the step's end writes is one the publish core renders
// whichever branch set it.
func (a *auditReader) whyVariable(code, path, check, def string) {
	if !slices.Contains(auditWhyIDs, def) {
		a.r.fail(`%s records %s ${why:-%s} in ${results}/not-run.txt, and its default %q is no why id the publish core holds (%s): `+
			`the core refuses a result whose why it cannot render, so the run publishes no report (PRD #175 milestone 2, ADR 0040)`,
			path, check, def, def, strings.Join(auditWhyIDs, ", "))
	}

	for _, line := range strings.Split(code, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || auditMessageLine.MatchString(line) || !auditWhyWord.MatchString(line) {
			continue
		}

		if r := auditNotRunRecord.FindStringSubmatch(line); r != nil && r[1] == check && r[2] == "${why:-"+def+"}" {
			continue
		}

		m := auditWhyID.FindStringSubmatch(line)
		if m == nil {
			a.r.fail(`%s sets why in another shape (%q), want why=<why id> on a line of its own: the step's end writes why to not-run.txt, `+
				`and the publish core refuses a why it cannot render, so the run would publish no report (PRD #175 milestone 2, ADR 0040)`,
				path, strings.TrimSpace(line))

			continue
		}

		if !slices.Contains(auditWhyIDs, m[1]) {
			a.r.fail(`%s sets why=%s, and %q is no why id the publish core holds (%s): the step's end writes why to not-run.txt, `+
				`and the core refuses a result whose why it cannot render, so the run publishes no report (PRD #175 milestone 2, ADR 0040)`,
				path, m[1], m[1], strings.Join(auditWhyIDs, ", "))
		}
	}
}

// partRecords holds a step whose check has several parts (rows 7, 13 and 14,
// review round K of PR 5c, B1) to what not-run.txt means: the check did not
// run. A part that timed out or failed is a limits line of the check, with its
// exit file; the check goes to not-run.txt only right before the exit 0 of a
// failure before any part ran (a pull or a staging that failed first) or, at
// the step's end, when no part ran at all (review round L, K1: row 7's
// download, after which the image half still runs, sets why and writes a
// limits line instead). The step sets ran_any=0 before its first part,
// ran_any=1 right after the exit of each part that started inside its loops,
// never right after a create's exit (round L, K2), and ends with
// if [ "${ran_any}" -eq 0 ]; then, echo "<check> tool-failed" >>
// "${results}/not-run.txt" (or "<check> ${why:-tool-failed}") and fi, after
// its last ran_any=1.
func (a *auditReader) partRecords(code, path, check string) {
	lines := strings.Split(code, "\n")

	if lineMatching(lines, mustCompile(`^[ \t]*ran_any=0$`)) < 0 {
		a.r.fail(`%s sets no ran_any=0, on a line of its own, before its first part: %s has several parts, and is recorded as a check that did not run only when none of them ran, `+
			`which ran_any counts (PRD #175 milestone 2, ADR 0040)`, path, check)

		return
	}

	inLoop := make([]bool, len(lines))

	for i := range lines {
		if auditLoopStart.MatchString(lines[i]) {
			for j := i + 1; j < loopEnd(lines, i) && j < len(lines); j++ {
				inLoop[j] = true
			}
		}
	}

	firstRan, lastRan := -1, -1

	for i, l := range lines {
		if strings.TrimSpace(l) == "ran_any=1" {
			if firstRan < 0 {
				firstRan = i
			}

			lastRan = i
		}
	}

	// The end record's why is tool-failed, or the why a step-level part set
	// before it (row 7's download, review round L of PR 5c, K1), tool-failed
	// when none did.
	record := `echo "` + check + ` tool-failed" >> "${results}/not-run.txt"`
	whyRecord := `echo "` + check + ` ${why:-tool-failed}" >> "${results}/not-run.txt"`
	ends := a.partEndRecord(lines, inLoop, max(lastRan, 0), record, whyRecord, path, check)

	if len(ends) == 0 || lastRan < 0 {
		a.r.fail(`%s has no record of a check none of whose parts ran, want after its last ran_any=1, each on a line of its own: if [ "${ran_any}" -eq 0 ]; then, %s (or %s) and fi: `+
			`a step whose parts all failed has no result to report, and is the check that did not run (PRD #175 milestone 2, ADR 0040)`, path, record, whyRecord)
	}

	for i, l := range lines {
		a.ranAfterExit(lines, i, inLoop[i], path, check)

		if ends[i] || !auditNotRunLine.MatchString(l) {
			continue
		}

		what := strings.TrimSpace(l)
		if m := auditNotRunRecord.FindStringSubmatch(l); m != nil {
			what = m[1] + " " + m[2]
		}

		switch {
		case inLoop[i]:
			a.r.fail(`%s records %s in not-run.txt inside its loop, want a limits line of the part with its exit file: one run, target or file that timed out or failed `+
				`is a part of %s, never the whole check that did not run, which the publish core would read as a check with no finding (PRD #175 milestone 2, ADR 0040)`, path, what, check)
		case firstRan >= 0 && i > firstRan:
			a.r.fail(`%s records %s in not-run.txt after a part ran, want a limits line of that part: once a part of %s produced a result the check ran, `+
				`and only the step's end records it as not run, when ran_any is still 0 (PRD #175 milestone 2, ADR 0040)`, path, what, check)
		default:
			if bad, ok := endsStep(lines, i); !ok {
				a.r.fail(`%s records %s in not-run.txt and goes on (%q), want a limits line, and the why at the step's end: a step of %s records the check in not-run.txt `+
					`only at its end, when ran_any is still 0, or right before the exit 0 of a failure before any part ran: the record, limits lines or ::error messages, `+
					`echo "finished" and exit 0 in one branch, or records in the if [ "${rc}" -eq 124 ] and elif [ "${rc}" -ne 0 ] branches, their fi, then `+
					`if [ "${rc}" -ne 0 ]; then, echo "finished" and exit 0, with no command substitution between, `+
					`since a later part may still record a finding of the same check, which a not-run line beside it would contradict (PRD #175 milestone 2, ADR 0040)`, path, what, bad, check)
			}
		}
	}
}

// partEndRecord finds, from line from on and outside every loop, the end
// record of a step of several parts, and returns its not-run lines. Two shapes
// are taken, each on lines of their own: if [ "${ran_any}" -eq 0 ]; then,
// record (or whyRecord) and fi; or, in a step whose time gate sets gated_out=1
// when it stops a target (round 6 of issue #1016, the auditor's L2),
// if [ "${ran_any}" -eq 0 ]; then,
// if [ "${gated_out}" -eq 1 ] && [ "${tool_failed}" -eq 0 ]; then,
// echo "<check> timed-out" >> "${results}/not-run.txt", else, record, fi and
// fi: a run the gate stopped every target of ran out of time, it did not fail,
// unless a create or a start failed in the tool (round 7), which makes it
// tool-failed. The gated branch recording anything but timed-out is refused,
// and so is its condition without the tool_failed test.
func (a *auditReader) partEndRecord(lines []string, inLoop []bool, from int, record, whyRecord, path, check string) map[int]bool {
	trim := func(i int) string {
		if i >= len(lines) {
			return ""
		}

		return strings.TrimSpace(lines[i])
	}
	timedOut := `echo "` + check + ` timed-out" >> "${results}/not-run.txt"`

	for i := from; i+2 < len(lines); i++ {
		if inLoop[i] || trim(i) != `if [ "${ran_any}" -eq 0 ]; then` {
			continue
		}

		if r := trim(i + 1); (r == record || r == whyRecord) && trim(i+2) == "fi" {
			return map[int]bool{i + 1: true}
		}

		cond := trim(i + 1)
		if (cond == auditGatedOnly || cond == auditGatedNoToolFailure) && auditNotRunLine.MatchString(lines[min(i+2, len(lines)-1)]) &&
			trim(i+3) == "else" && trim(i+4) == record && trim(i+5) == "fi" && trim(i+6) == "fi" {
			if cond != auditGatedNoToolFailure {
				a.r.fail(`%s records a run its time gate stopped every target of under %q, want %s: gated_out is 1 when the gate stopped a target, `+
					`and tool_failed is 1 when a create failed or a container never started, so a run with no target that ran is timed-out only when no tool failed, `+
					`and tool-failed otherwise (issue #1016)`, path, cond, auditGatedNoToolFailure)
			}

			if trim(i+2) != timedOut {
				a.r.fail(`%s records a run its time gate stopped every target of as %q, want %s: the gate stopped those targets because the step's time ran out, `+
					`so the run is the check timed-out, and tool-failed only when no target ran for another reason (issue #1016)`, path, trim(i+2), timedOut)
			}

			return map[int]bool{i + 2: true, i + 4: true}
		}
	}

	return nil
}

// auditGatedNoToolFailure is the end record's condition of a step whose time
// gate sets gated_out=1 (round 7 of issue #1016); auditGatedOnly is round 6's,
// which the check reads to refuse it.
const (
	auditGatedNoToolFailure = `if [ "${gated_out}" -eq 1 ] && [ "${tool_failed}" -eq 0 ]; then`
	auditGatedOnly          = `if [ "${gated_out}" -eq 1 ]; then`
)

// ranAfterExit holds lines[i], inside a loop of a step of several parts, to
// how ran_any counts a part (review round L of PR 5c, K2): ran_any=1 right
// after the exit of a run or target that started (whatever its exit), and
// never after a container's create before the next part's exit, since a run
// whose create failed never started, and is no part of the check that ran.
// Round 8 of issue #1016 takes one more shape after a start's exit: the
// container's state read by docker inspect, and a target that never started
// branched on first (startOutcome).
func (a *auditReader) ranAfterExit(lines []string, i int, inLoop bool, path, check string) {
	if !inLoop || !auditPartExit.MatchString(lines[i]) {
		return
	}

	exit := strings.TrimSpace(lines[i])

	if auditCreateExit.MatchString(lines[i]) {
		for j := i + 1; j < len(lines) && !auditPartExit.MatchString(lines[j]) && !auditLoopEnd.MatchString(lines[j]); j++ {
			if strings.TrimSpace(lines[j]) == "ran_any=1" {
				a.r.fail(`%s sets ran_any=1 after a create's exit (%q) and before its start's: a run whose create failed never started, so it is no part of %s; `+
					`ran_any=1 follows the start's exit, after the create's continue guard, so that a step whose every create failed is the check that did not run, `+
					`never one that ran clean (PRD #175 milestone 2, ADR 0040)`, path, exit, check)

				return
			}
		}

		return
	}

	next := ""
	if i+1 < len(lines) {
		next = strings.TrimSpace(lines[i+1])
	}

	switch {
	case next == "ran_any=1":
	case auditStateInspect.MatchString(next):
		a.startOutcome(lines, i+1, path, exit, check)
	default:
		a.r.fail(`%s records a part's exit (%q) inside its loop without ran_any=1 on the line right after it: a part that ran, whatever its exit, is a result of %s, `+
			`so that the check is recorded as not run only when no part ran (PRD #175 milestone 2, ADR 0040)`, path, exit, check)
	}
}

// auditStateInspect is a docker inspect into a part's .state file, the line a
// start's outcome (startOutcome) opens with (round 8 of issue #1016); its
// timeout is dockerRuns'.
var auditStateInspect = mustCompile(`(?:^|\s)docker inspect .*> "[^"\n]*\.state"`)

// The lines of a start's outcome after its state's inspect (round 8 of issue
// #1016): the state read into started and oom, and the branch on a container
// that never started, whose StartedAt is Go's zero time. An empty state (the
// inspect failed or timed out) is no proof the container never ran (round 9,
// the auditor's F4): it is counted as ran, with a limits line of its own.
const (
	auditStateRead    = `read -r started oom < "${out}/targets/${n}-${name}.state" || true`
	auditNeverStarted = `if [ "${started}" = "0001-01-01T00:00:00Z" ]; then`
	auditStartFailed  = `docker start failed`
)

// startOutcome holds the start's outcome from lines[i], the inspect of the
// container's state right after a start's exit, to its one shape (round 8 of
// issue #1016), each on a line of its own: the inspect, started="", oom="",
// the state's read (auditStateRead), the never-started branch
// (auditNeverStarted) holding limits lines, one of them its "docker start
// failed" line, and tool_failed=1, else, ran_any=1 first, and fi. docker
// start exits 1, not 125, when docker cannot start the container, so its exit
// cannot tell that from a finding: a container that never started ran no
// fuzzing, a tool failure and no run, while every other one ran the target,
// whatever its exit.
func (a *auditReader) startOutcome(lines []string, i int, path, exit, check string) {
	trim := func(j int) string {
		if j < len(lines) {
			return strings.TrimSpace(lines[j])
		}

		return ""
	}

	at := i + 4
	ok := trim(i+1) == `started=""` && trim(i+2) == `oom=""` && trim(i+3) == auditStateRead && trim(at) == auditNeverStarted

	els := -1
	if ok {
		var fi int

		els, fi = ifBlock(lines, at)
		ok = els > at && fi > els+1 && trim(els+1) == "ran_any=1"
	}

	flagged, named := false, false

	for j := at + 1; ok && j < els; j++ {
		switch l := trim(j); {
		case l == "tool_failed=1":
			flagged = true
		case auditStepEndMessage.MatchString(l):
			named = named || strings.Contains(l, auditStartFailed)
		default:
			ok = false
		}
	}

	if !ok || !flagged || !named {
		a.r.fail(`%s records a start's exit (%q) and reads the container's state (%q) without the start outcome it decides, want, each on a line of its own: `+
			`started="", oom="", %s, %s, its "%s" limits line, tool_failed=1, else, ran_any=1 first, and fi: docker start exits 1, not 125, when docker cannot start the container, `+
			`so a container whose StartedAt is the zero time never started, ran no part of %s and is a tool failure with its "%s" limits line, `+
			`while any other ran the part, whatever its exit, so that the check is recorded as not run only when no part ran, and tool-failed when a tool failed (issue #1016)`,
			path, exit, trim(i), auditStateRead, auditNeverStarted, auditStartFailed, check, auditStartFailed)
	}
}

// endsStep reports whether the not-run record on lines[i] is followed by the
// step's exit 0 with nothing run between (review round L of PR 5c, K1, made
// exact in round M, M1), in one of two shapes: (i) the record, messages,
// echo "finished" and exit 0, all in one branch; (ii) the record in an
// if [ "${rc}" -eq 124 ] or elif [ "${rc}" -ne 0 ] branch, messages, records
// and that elif, the branches' fi, then exactly if [ "${rc}" -ne 0 ]; then,
// echo "finished" and exit 0. A message is a limits line or an ::error
// annotation without a command substitution. When it reports false, it
// returns the line that breaks the shape (trimmed), or a description of the
// end it lacks.
func endsStep(lines []string, i int) (string, bool) {
	// branchEnded: an elif has closed the record's branch, so its exit 0
	// can only be the step's guard after the fi.
	branchEnded := false

	for j := i + 1; j < len(lines); j++ {
		l := strings.TrimSpace(lines[j])

		switch {
		case l == "":
			continue
		case strings.Contains(l, "$(") || strings.Contains(l, "`"):
			return l, false
		case l == `echo "finished"` && !branchEnded:
			return stepExit(lines, j+1)
		case l == "fi":
			if !inRCBranch(lines, i) {
				return strings.TrimSpace(lines[i]), false
			}

			return stepGuard(lines, j+1)
		case l == auditRCFailed:
			branchEnded = true
		case auditStepEndMessage.MatchString(l), auditNotRunRecord.MatchString(l):
			continue
		default:
			return l, false
		}
	}

	return "the step's end, with no exit 0", false
}

// nextLine returns the index of the first non-blank line from j on, len(lines)
// for none.
func nextLine(lines []string, j int) int {
	for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
		j++
	}

	return j
}

// stepExit reports whether lines[j:] goes on with exit 0, the line that
// follows echo "finished" at the step's end.
func stepExit(lines []string, j int) (string, bool) {
	j = nextLine(lines, j)
	if j >= len(lines) {
		return "the step's end, with no exit 0", false
	}

	if l := strings.TrimSpace(lines[j]); l != "exit 0" {
		return l, false
	}

	return "", true
}

// stepGuard reports whether lines[j:], after the fi of a failure's branches,
// is exactly the step's guard: if [ "${rc}" -ne 0 ]; then, echo "finished",
// exit 0.
func stepGuard(lines []string, j int) (string, bool) {
	for _, want := range []string{auditRCGuard, `echo "finished"`} {
		j = nextLine(lines, j)
		if j >= len(lines) {
			return "the step's end, with no " + want, false
		}

		if l := strings.TrimSpace(lines[j]); l != want {
			return l, false
		}

		j++
	}

	return stepExit(lines, j)
}

// inRCBranch reports whether the record on lines[i] stands in an
// if [ "${rc}" -eq 124 ] or elif [ "${rc}" -ne 0 ] branch: the first line
// above it that is no message or record is that branch's own line.
func inRCBranch(lines []string, i int) bool {
	for j := i - 1; j >= 0; j-- {
		l := strings.TrimSpace(lines[j])

		switch {
		case l == "", auditStepEndMessage.MatchString(l), auditNotRunRecord.MatchString(l):
			continue
		default:
			return l == auditRCTimedOut || l == auditRCFailed
		}
	}

	return false
}

// lineMatching returns the index of the first of lines re matches, -1 for
// none.
func lineMatching(lines []string, re *guardedRegexp) int {
	for i, l := range lines {
		if re.MatchString(l) {
			return i
		}
	}

	return -1
}

// ifBlock returns, for the if on lines[i], the index of its else and of its
// fi, each the first such line at the if's own indent; -1 for one it lacks.
// The scripts the check reads indent every block, so a nested if is never at
// the outer one's indent.
func ifBlock(lines []string, i int) (els, fi int) {
	indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
	els = -1

	for j := i + 1; j < len(lines); j++ {
		text := strings.TrimLeft(lines[j], " \t")
		if len(lines[j])-len(text) != indent {
			continue
		}

		switch {
		case text == "fi":
			return els, j
		case text == "else" && els < 0:
			els = j
		}
	}

	return els, -1
}

// auditVerification matches the first line of one of row 7's verifications,
// under its timeout: the checksum check, gh attestation verify, cosign verify
// and cosign verify-attestation.
var auditVerification = mustCompile(`^[ \t]*(?:\(cd "\$\{rel\}" && )?` + auditTimeoutCmd + ` \S+ ((?:/usr/bin/gnu)?sha256sum --check|gh attestation verify|cosign verify-attestation|cosign verify)\s`)

// auditVerificationKinds are row 7's five verifications, each by its first
// line: every one of them must be there, each with its outcome branch.
var auditVerificationKinds = []auditCommand{
	command(`/usr/bin/gnusha256sum --check --strict "\$\{out\}/checksums\.filtered"`, `the checksum check (/usr/bin/gnusha256sum --check --strict "${out}/checksums.filtered")`),
	command(`gh attestation verify "\$\{file\}"`, `each release file's attestation (gh attestation verify "${file}")`),
	command(`cosign verify "\$\{ref\}"`, `the image's signature (cosign verify "${ref}")`),
	command(`cosign verify-attestation "\$\{ref\}"`, `the image's attestations' signatures (cosign verify-attestation "${ref}")`),
	command(`gh attestation verify "oci://\$\{ref\}"`, `the SBOM's attestation (gh attestation verify "oci://${ref}")`),
}

// The finding conditions of row 7's verifications (review round I of PR 5c),
// by the tool's own exits: each is the condition of the elif that records
// verification-failed.
const (
	// findingExit1 is the finding of gh attestation verify and cosign
	// verify-attestation, which exit 1 on a refusal.
	findingExit1 = `[ "${rc}" -eq 1 ]`
	// findingChecksum is sha256sum's mismatch (1), a finding only when the
	// filtered list held well-formed lines (L2): over an empty list it is no
	// verification at all.
	findingChecksum = `[ "${rc}" -eq 1 ] && [ -s "${out}/checksums.filtered" ]`
	// findingCosignVerify is cosign verify's refusal (B1): cosign v3.1.5 maps
	// ErrNoSignaturesFound, ErrImageTagNotFound, ErrNoMatchingSignatures and
	// ErrNoCertificateFoundOnSignature to 10 to 13
	// (cmd/cosign/errors/exit_code_lookup.go, exit_codes.go), and any other
	// refusal to 1.
	findingCosignVerify = `[ "${rc}" -eq 1 ] || { [ "${rc}" -ge 10 ] && [ "${rc}" -le 13 ]; }`
)

// findingCondition returns the finding condition of the verification tool
// auditVerification captured, and why it is that one.
func findingCondition(tool string) (cond, why string) {
	switch strings.TrimPrefix(tool, "/usr/bin/gnu") {
	case "sha256sum --check":
		return findingChecksum, "a mismatch over the filtered list's well-formed lines is a finding, and over an empty list no verification"
	case "cosign verify":
		return findingCosignVerify, "cosign v3.1.5 exits 1, or 10 to 13 (no signature, no such tag, no matching signature, no certificate on the signature), on a refused signature"
	default:
		return findingExit1, "the tool exits 1 on a refusal"
	}
}

// verificationOutcome returns the pattern of a verification's outcome, from
// the line after its command to its fi: its exit recorded, the part marked as
// one that ran (ran_any=1, review round K of PR 5c), then rc 124 as a limits
// line, the finding condition cond as the finding verification-failed, and any
// other failure as a limits line, each on a line of its own. A verification is
// one part of the check, so neither a timeout nor a failure of it is the whole
// check that did not run (B1).
func verificationOutcome(check, cond string) *guardedRegexp {
	q := regexp.QuoteMeta(check)

	return mustCompile(`\A[ \t]*echo "\$\{rc\}" > "\$\{out\}/[^"\n]+\.exit"\n` +
		`[ \t]*ran_any=1\n` +
		`[ \t]*if \[ "\$\{rc\}" -eq 124 \]; then\n` +
		`[ \t]+echo "` + q + `: [^"\n]+" >> "\$\{results\}/limits\.txt"\n` +
		`[ \t]*` + regexp.QuoteMeta(`elif `+cond+`; then`) + `\n` +
		`[ \t]+echo "` + q + ` verification-failed" >> "\$\{results\}/verification-failed\.txt"\n` +
		`[ \t]*elif \[ "\$\{rc\}" -ne 0 \]; then\n` +
		`[ \t]+echo "` + q + `: [^"\n]+" >> "\$\{results\}/limits\.txt"\n` +
		`[ \t]*fi(?:\n|\z)`)
}

// verifications holds row 7's verifications to one outcome each (round E of
// PR 5c): a checksum mismatch, a refused attestation or a refused signature
// (rc 1) is a finding about the release, recorded as verification-failed in
// the results, never as a check that did not run, and a timeout (rc 124) or
// any other failure is a limits line of that part (round K).
func (a *auditReader) verifications(code, path, check string) {
	lines := strings.Split(code, "\n")

	for _, k := range auditVerificationKinds {
		if !k.re.MatchString(code) {
			a.r.fail("%s runs no %s: each of the release's five verifications runs, and records its outcome", path, k.want)
		}
	}

	for i := 0; i < len(lines); i++ {
		m := auditVerification.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}

		first := strings.TrimSpace(lines[i])
		cond, why := findingCondition(m[1])

		end := i
		for end < len(lines)-1 && strings.HasSuffix(lines[end], `\`) {
			end++
		}

		if !verificationOutcome(check, cond).MatchString(strings.Join(lines[end+1:], "\n")) {
			a.r.fail(`%s runs %q without its outcome branch, want right after it, each on a line of its own: echo "${rc}" > "${out}/<name>.exit", ran_any=1, `+
				`if [ "${rc}" -eq 124 ]; then, echo "%s: ..." >> "${results}/limits.txt", `+
				`elif %s; then, echo "%s verification-failed" >> "${results}/verification-failed.txt", `+
				`elif [ "${rc}" -ne 0 ]; then, echo "%s: ..." >> "${results}/limits.txt" and fi: `+
				`a mismatch or a refusal is a finding about the release (verification-failed), and a timeout or a failure is a limits line of this part, never the whole check not run; `+
				`%s (PRD #175 milestone 2, ADR 0040)`,
				path, first, check, cond, check, check, why)
		}

		i = end
	}
}

// auditStepTimeout matches one timeout <duration> of a script: whole
// minutes (m), seconds (s) or a bare number of seconds.
var auditStepTimeout = mustCompile(`(?:^|[\s;&|(])` + auditTimeoutCmd + ` (?:` + auditTimeoutKill + `|-\S+ )*([0-9]+)([sm]?)(?:\s|$)`)

// auditTimeoutCmd is a timeout as the patterns read it: GNU's by its absolute
// path, /usr/bin/gnutimeout, the one spelling the audit's jobs use on
// ubuntu-26.04, whose own /usr/bin/timeout is uutils' (issue #577, ADR 0040),
// or the bare word, which the GNU path rule (auditGNUPaths) refuses on its own
// line; so a bare timeout is still counted, and its step's budget held.
const auditTimeoutCmd = `(?:/usr/bin/gnu)?timeout`

// auditTimeoutKill is the one option a timeout may take before its duration
// (round 6 of issue #1016): -s KILL, which changes the signal, not the
// duration, so fit counts the timeout as it counts one without it.
const auditTimeoutKill = `-s KILL `

// auditGatedSpelling is a gated timeout's duration (issue #1016): a shell
// variable's seconds plus a fixed number of seconds, timeout
// "$((<var> + <N>))s". Only a loop whose time gate (auditGate) names the same
// variable may run one, since the gate, not the duration, bounds the
// variable's seconds; fit counts its <N> alone and refuses it anywhere else.
const auditGatedSpelling = `"\$\(\([a-z_]+ \+ [0-9]+\)\)s"`

// auditGatedTimeout matches one gated timeout of a line: the variable in the
// first group, the fixed seconds in the second.
var auditGatedTimeout = mustCompile(`(?:^|[\s;&|(])` + auditTimeoutCmd + ` (?:` + auditTimeoutKill + `)?"\$\(\(([a-z_]+) \+ ([0-9]+)\)\)s"(?:\s|$)`)

// auditGate matches a loop's time gate whole (issue #1016): a round starts only
// while SECONDS + 1 + <var> + <reserve> stays below <limit>, else it records a
// limits line and continues. The variable is in the first group, the reserve
// in the second and the limit in the third. The 1 is SECONDS counting whole
// seconds: SECONDS + 1 bounds the time the step has spent.
var auditGate = mustCompile(`(?m)^[ \t]*if \[ "\$\(\(SECONDS \+ 1 \+ ([a-z_]+) \+ ([0-9]+)\)\)" -ge ([0-9]+) \]; then\n` +
	`(?:[ \t]+gated_out=1\n)?[ \t]+echo "[^"\n]*" >> "\$\{results\}/limits\.txt"\n[ \t]+continue\n[ \t]*fi$`)

// auditLoopStart and auditLoopEnd are a while, until or for loop's first and
// last lines; a loop may be the last command of a pipeline.
var (
	auditLoopStart = mustCompile(`^[ \t]*(?:[^\n]*\|[ \t]*)?(?:while|until|for)\s.*(?:;|\s)do$`)
	auditLoopEnd   = mustCompile(`^[ \t]*done(?:\s|;|$)`)
	// auditLiteralLoop is a for loop over a list of literal words, which
	// expands to nothing the release or the API holds: its words are how many
	// times it runs.
	auditLiteralLoop = mustCompile("^[ \\t]*for [A-Za-z_][A-Za-z0-9_]* in ([^;$*?\\[\\](){}\"'`\\\\]+); do$")
)

// auditCaseStart and auditCaseEnd are a case statement's first and last
// lines, auditCaseArmEnd the end of one of its arms (review round J of PR 5c;
// auditFunctionStart, a shell function's first line, stands with the other
// definition shapes, since round 7 of issue #1016 gives it their wide name).
var (
	auditCaseStart  = mustCompile(`^[ \t]*case\s.*\sin$`)
	auditCaseEnd    = mustCompile(`^[ \t]*esac(?:\s|;|$)`)
	auditCaseArmEnd = mustCompile(`;;[ \t]*$`)
	auditLocalLine  = mustCompile(`^[ \t]*local\s`)
)

// scriptTimeouts returns the seconds the timeouts of lines add up to, and each
// as it is spelled. The arms of a case statement are alternatives: only one of
// them runs, so the case counts its longest arm (review round J of PR 5c).
func scriptTimeouts(lines []string) (int, []string) {
	seconds := 0

	var parts []string

	for i := 0; i < len(lines); i++ {
		if auditCaseStart.MatchString(lines[i]) {
			end := caseEnd(lines, i)
			s, p := caseTimeouts(lines[i+1 : end])
			seconds += s
			parts = append(parts, p...)
			i = end

			continue
		}

		// A loop over literal words with no budget inside runs its body once
		// per word (review round K of PR 5c): inside a budgeted loop's body or a
		// function's, its timeouts count that many times.
		if words := auditLiteralLoop.FindStringSubmatch(lines[i]); words != nil {
			end := loopEnd(lines, i)
			body := lines[i+1 : min(end, len(lines))]

			if maxBudget(body) == 0 {
				s, p := scriptTimeouts(body)
				if n := len(strings.Fields(words[1])); len(p) > 0 {
					seconds += n * s
					parts = append(parts, fmt.Sprintf("%d runs of the loop %q (%s)", n, strings.TrimSpace(lines[i]), strings.Join(p, ", ")))
				}

				i = end

				continue
			}
		}

		s, p := lineTimeouts(lines[i])
		seconds += s
		parts = append(parts, p...)
	}

	return seconds, parts
}

// lineTimeouts returns the seconds the timeouts of one line add up to, and
// each as it is spelled.
func lineTimeouts(line string) (int, []string) {
	seconds := 0

	var parts []string

	for _, m := range auditStepTimeout.FindAllStringSubmatch(line, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}

		if m[2] == "m" {
			n *= 60
		}

		seconds += n
		parts = append(parts, "timeout "+m[1]+m[2])
	}

	for _, m := range auditGatedTimeout.FindAllStringSubmatch(line, -1) {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}

		seconds += n
		parts = append(parts, fmt.Sprintf(`timeout "$((%s + %s))s", %s seconds past its gate's %s`, m[1], m[2], m[2], m[1]))
	}

	return seconds, parts
}

// caseEnd returns the index of the esac that closes the case lines[i] starts,
// len(lines) when none does.
func caseEnd(lines []string, i int) int {
	depth := 0

	for j := i; j < len(lines); j++ {
		switch {
		case auditCaseStart.MatchString(lines[j]):
			depth++
		case auditCaseEnd.MatchString(lines[j]):
			depth--
			if depth == 0 {
				return j
			}
		}
	}

	return len(lines)
}

// caseTimeouts returns the timeouts of a case statement's longest arm, arms
// being the lines between its case and its esac.
func caseTimeouts(arms []string) (int, []string) {
	longest := 0

	var parts []string

	start := 0
	depth := 0

	for j, line := range arms {
		switch {
		case auditCaseStart.MatchString(line):
			depth++
		case auditCaseEnd.MatchString(line):
			depth--
		}

		if depth > 0 || (!auditCaseArmEnd.MatchString(line) && j < len(arms)-1) {
			continue
		}

		if s, p := scriptTimeouts(arms[start : j+1]); s > longest {
			longest, parts = s, p
		}

		start = j + 1
	}

	if len(parts) == 0 {
		return 0, nil
	}

	return longest, []string{"the longest arm of a case (" + strings.Join(parts, ", ") + ")"}
}

// functionEnd returns the index of the } that closes the shell function
// lines[i] starts, the first one indented as its first line, len(lines) when
// none does: fit then reads the body to the step's end, and gateOutside, in a
// step with a time gate, refuses it.
func functionEnd(lines []string, i int) int {
	indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]

	for j := i + 1; j < len(lines); j++ {
		if lines[j] == indent+"}" {
			return j
		}
	}

	return len(lines)
}

// headBudget returns the budget a shell function's body holds at its head:
// its first line past its local lines and blank lines, as auditBudget spells
// it.
func headBudget(body []string) (int, bool) {
	for _, line := range body {
		if strings.TrimSpace(line) == "" || auditLocalLine.MatchString(line) {
			continue
		}

		m := auditBudget.FindStringSubmatch(line)
		if m == nil {
			return 0, false
		}

		n, err := strconv.Atoi(m[1])

		return n, err == nil
	}

	return 0, false
}

// maxBudget returns the largest budget lines hold, 0 when they hold none.
func maxBudget(lines []string) int {
	budget := 0

	for _, m := range auditBudget.FindAllStringSubmatch(strings.Join(lines, "\n"), -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > budget {
			budget = n
		}
	}

	return budget
}

// stepBound is the running bound fit adds a step's timeouts to, in seconds,
// and the parts that make it up.
type stepBound struct {
	seconds int
	parts   []string
	// timeGated is set once a loop's time gate is counted: fit then wants the
	// bound auditGateMargin under the step's timeout.
	timeGated bool
}

// auditGateMargin is the seconds a step that holds a loop's time gate keeps
// between its bound and its timeout-minutes (round 2 of issue #1016, the
// auditor's L1): the bound counts the step's timeouts alone, never the
// commands outside one (the discovery, go env, the plan, the echoes) nor each
// timeout's latency in ending its command, and a gate run that close to its
// limit has no other slack.
const auditGateMargin = 60

// add adds timeouts that run once.
func (b *stepBound) add(seconds int, parts []string) {
	b.seconds += seconds
	b.parts = append(b.parts, parts...)
}

// budgeted counts what a budget stops (a loop, or a shell function called any
// number of times): nothing of it starts past its budget of budget seconds,
// so it ends by that budget and the timeouts of the one round, an iteration
// or a call, that began just before it. That bounds it together with every
// timeout before it, which ran before that round began, so the bound becomes
// the larger of the two; what follows adds to it.
func (b *stepBound) budgeted(what string, budget, round int, roundParts []string) {
	desc := fmt.Sprintf(`%s's budget of %d seconds (if [ "${SECONDS}" -ge %d ]) and the timeouts of its last round (%s)`,
		what, budget, budget, strings.Join(roundParts, ", "))

	if budget+round < b.seconds {
		b.parts = append(b.parts, desc+", which end within the timeouts before it")

		return
	}

	b.seconds = budget + round
	b.parts = []string{desc}
}

// timeGate is a loop's time gate (issue #1016): a round starts only while
// SECONDS + 1 + v + reserve < limit, v being the variable whose seconds the
// round's gated timeout adds to its fixed ones.
type timeGate struct {
	v       string
	reserve int
	limit   int
}

// gated counts a loop its time gate stops: a round starts only while
// SECONDS + 1 + v + reserve < limit, so, counting the start as SECONDS + 1 as
// a budget's is, its start plus v is at most limit - 1 - reserve, and the
// round, whose gated timeout is v plus its fixed seconds, ends by
// limit - 1 - reserve plus the round's fixed timeouts. It is budgeted with
// that budget, v folded into it; what follows adds to it.
func (b *stepBound) gated(header string, g timeGate, round int, roundParts []string) {
	budget := g.limit - 1 - g.reserve
	desc := fmt.Sprintf(`the loop %q's time gate (if [ "$((SECONDS + 1 + %s + %d))" -ge %d ]), which starts its last round with %s at most %d seconds in, and the timeouts of that round past %s (%s)`,
		header, g.v, g.reserve, g.limit, g.v, budget, g.v, strings.Join(roundParts, ", "))

	b.timeGated = true

	if budget+round < b.seconds {
		b.parts = append(b.parts, desc+", which end within the timeouts before it")

		return
	}

	b.seconds = budget + round
	b.parts = []string{desc}
}

// gate returns the time gate a loop's body holds, and whether it holds one
// (issue #1016). The gate holds the round whole only when nothing it does not
// see happens: the body holds one gate, before every timeout of the round, the
// round runs at most one gated timeout and it names the gate's variable, and
// nothing can change that variable anywhere in the body, nor SECONDS anywhere
// in the step (gateSeconds, which fit runs over the whole step). Each break of
// that is refused. The last is held fail-closed (round 2, the reviewer's
// finding 1; round 3, the auditor's L1): a line of the body other than the
// gate may name the gate's variable only as a plain read, ${<name>}, or in the
// round's gated timeout; any other mention is refused, before the gate or past
// it, whatever its spelling ((( v = 1 )), v=1, let, printf -v, read, declare,
// for v in). The scan is textual: it sees a name only where a line spells it,
// so an indirect spelling (a nameref, a dynamically built name) is outside it;
// eval, source and the dot command are gateClosed's (round 7). The loop's own
// header, pinned whole by fit (round 7), is not in the body and stays allowed.
// The start's timeout branch, auditFuzzStartTimeout, is taken in its one
// spelling. A call from the body to a function the
// step defines, and the rest of the step outside the body, its functions
// included, are gateOutside's (rounds 4 and 5): the body calls no step
// function, and only fuzz_plan, by name and shape, may write the variable.
func (a *auditReader) gate(body []string, path, header string) (timeGate, bool) {
	joined := strings.Join(body, "\n")

	found := auditGate.FindAllStringSubmatchIndex(joined, -1)
	if len(found) == 0 {
		return timeGate{}, false
	}

	m := found[0]
	g := timeGate{v: joined[m[2]:m[3]]}
	g.reserve, _ = strconv.Atoi(joined[m[4]:m[5]])
	g.limit, _ = strconv.Atoi(joined[m[6]:m[7]])
	at := strings.Count(joined[:m[0]], "\n")

	if len(found) > 1 {
		a.r.fail(`%s runs the loop %q with %d time gates, want one: a round's gated timeout is bounded by the one gate before it (issue #1016, ADR 0040)`, path, header, len(found))
	}

	gatedRuns := 0

	names := namesBeyondRead(g.v, true)
	shortens := shortensAt(body, at, g)

	for j, line := range body {
		// The start's timeout branch reads the gate's variable in the one
		// spelling it is pinned to (round 7), and sets nothing.
		if j > at && strings.TrimSpace(line) == auditFuzzStartTimeout {
			continue
		}

		// The shortening's one write (issue #1029), whole and right before the
		// gate, lowers the variable to what still passes the gate.
		if j == shortens {
			continue
		}

		if j > at && names(line) {
			a.r.fail(`%s runs the loop %q, which sets %s past its time gate, or names it other than by ${%s} or its gated timeout (%q): `+
				`the gate bounds the seconds it read when it ran, so a later value could outrun it (issue #1016, ADR 0040)`,
				path, header, g.v, g.v, strings.TrimSpace(line))
		}

		if j < at && names(line) {
			a.r.fail(`%s runs the loop %q, which sets %s before its time gate, or names it there other than by ${%s} (%q): `+
				`the time gate bounds the round by the seconds the plan line gave, which the line's guard checked, so a value set past the guard could outrun the step (issue #1016, ADR 0040)`,
				path, header, g.v, g.v, strings.TrimSpace(line))
		}

		if _, p := lineTimeouts(line); len(p) > 0 && j < at {
			a.r.fail(`%s runs the loop %q with a timeout before its time gate (%q): the gate bounds a round only from where it stands, so every timeout of the round follows it (issue #1016, ADR 0040)`,
				path, header, strings.TrimSpace(line))
		}

		for _, t := range auditGatedTimeout.FindAllStringSubmatch(line, -1) {
			gatedRuns++

			if t[1] != g.v {
				a.r.fail(`%s runs the loop %q, whose gated timeout (%q) names %s, not its time gate's %s: the gate bounds %s's seconds alone (issue #1016, ADR 0040)`,
					path, header, strings.TrimSpace(line), t[1], g.v, g.v)
			}
		}
	}

	if gatedRuns > 1 {
		a.r.fail(`%s runs the loop %q with %d gated timeouts, want at most one: its time gate reserves %s's seconds once (issue #1016, ADR 0040)`, path, header, gatedRuns, g.v)
	}

	return g, true
}

// auditShortenFloor is the fewest seconds the time gate's shortening gives a
// target (issue #1029): the shared budget's floor, below which the gate skips
// it.
const auditShortenFloor = 300

// shortenLines returns the shortening that may stand right before g, trimmed
// (issue #1029): a share that no longer fits is lowered to the whole seconds
// that still pass the gate with one second of margin, limit - 3 - reserve -
// SECONDS (the gate passes while SECONDS + 1 + v + reserve < limit, so
// limit - 2 - reserve - SECONDS is the largest; the margin keeps it passing
// should SECONDS tick between the two reads), only while that is at least
// the floor and the full share exceeds left, with a limits line naming
// both: a share that fits to the exact second is still cut by the one
// second of margin. Its number
// comes from the gate itself, so a gate that moves takes the shortening with
// it. Its fourth line, the one write to the variable, is the one the body may
// hold.
func shortenLines(g timeGate) []string {
	return []string{
		fmt.Sprintf(`left=$((%d - ${SECONDS}))`, g.limit-3-g.reserve),
		fmt.Sprintf(`if [ "${left}" -ge %d ] && [ "${%s}" -gt "${left}" ]; then`, auditShortenFloor, g.v),
		fmt.Sprintf(`echo "fuzzing: ${pkg} ${name} shortened to ${left} s of ${%s} s (time gate)" >> "${results}/limits.txt"`, g.v),
		fmt.Sprintf(`%s="${left}"`, g.v),
		`fi`,
	}
}

// shortensAt returns the index in body of the shortening's write, the line
// before its fi, when the shortening stands whole right before the gate at
// index at, and -1 when the lines before the gate are not it: then the write, like any
// other, is refused (issue #1029). Nothing stands between the shortening and
// the gate, so left holds what the shortening computed when the gate reads the
// variable.
func shortensAt(body []string, at int, g timeGate) int {
	want := shortenLines(g)

	from := at - len(want)
	if from < 0 {
		return -1
	}

	for i, w := range want {
		if strings.TrimSpace(body[from+i]) != w {
			return -1
		}
	}

	return from + len(want) - 2
}

// gatedLoop is a loop a time gate stops: its header's and its done's indexes
// in the step's logical lines, its header and its gate's variable.
type gatedLoop struct {
	start, end int
	header     string
	v          string
}

// auditFunctionWord is a shell function's name as the check reads it (round 7
// of issue #1016): any word, whatever its characters, up to the blanks and
// operators that end a shell word, read once the line's quotes and
// backslashes are taken out (unquoted), since bash takes names such as
// helper%, helper/ or 'note' that no variable could have. It errs wide,
// failing closed: a line that only looks like a definition makes the loop's
// calls checked against one more name.
const auditFunctionWord = `[^\s;&|(){}<>]+`

// auditFunctionNameChars are the characters a function name may hold after its
// first: a call is an occurrence of the name that no such character extends.
const auditFunctionNameChars = `A-Za-z0-9_.:@+-`

// The shapes the check reads as a function's definition (rounds 5 to 7 of
// issue #1016), on a line unquoted: a word followed by optional blanks and (),
// or the keyword function followed by a blank and a word, anywhere on the line
// (name() {, name () {, a one-line name() { ...; }, function name {,
// function name() {, nested ones, and one inside a quoted string such as
// eval 'note() { ...; }' included), and a definition that opens a multi-line
// body, whose name a refusal of a line inside it gives. An array assignment,
// name=(), defines nothing (auditAssignWord). auditFunctionStart is the same
// multi-line definition as fit reads it, in its name() { form.
var (
	auditFunctionDef      = mustCompile(`(?:^|[\s;&|(){}])(?:function[ \t]+(` + auditFunctionWord + `)|(` + auditFunctionWord + `)[ \t]*\([ \t]*\))`)
	auditFunctionDefStart = mustCompile(`^[ \t]*(?:function[ \t]+(` + auditFunctionWord + `)(?:[ \t]*\(\))?|(` + auditFunctionWord + `)[ \t]*\(\))[ \t]*\{$`)
	auditFunctionStart    = mustCompile(`^[ \t]*(` + auditFunctionWord + `)[ \t]*\(\)[ \t]*\{$`)
	// auditAssignWord is a word that assigns a variable, an array element or
	// an append (name=, name[i]=, name+=): before () it is an array
	// assignment, never a definition.
	auditAssignWord = mustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\[[^\]]*\])?\+?=`)
	// auditGlobalDeclare is a declare, typeset or local whose flags hold -g,
	// on a line unquoted: a variable it names is the shell's global, not the
	// function's local (round 6, the auditor's L1; round 7, \declare and
	// 'declare' included).
	auditGlobalDeclare = mustCompile(`(?:^|[\s;&|(!{])(?:declare|typeset|local)(?:[ \t]+[-+][A-Za-z]+)*[ \t]+-[A-Za-z]*g`)
)

// auditCommandSeparators end one simple command of a line and start the next
// (&& and || among them, as two of & and |): commandWords reads the first word
// after each.
const auditCommandSeparators = ";&|(){}`!\n"

// auditCommandPrefixes are the words commandWords passes over to reach a
// command's own word: the reserved words that open a command and the
// builtins that run the word after them as the command.
var auditCommandPrefixes = []string{"if", "then", "else", "elif", "do", "while", "until", "time", "-p", "command", "builtin", "exec", "nohup"}

// auditGatedLoopHeader is the one header a time-gated loop may have (round 7
// of issue #1016): it runs on every round, so a command it held before do
// would run past the time gate.
const auditGatedLoopHeader = "while read -r action secs pkg name; do"

// auditGatePlanner is the one shell function of a gated step that may write
// the gate's variable: fuzz_plan, which plans the seconds the loop's header
// reads (issue #1016).
const auditGatePlanner = "fuzz_plan"

// auditFuzzStartTimeout is row 14's start timeout branch whole (rounds 7 and 8
// of issue #1016): GNU timeout -s KILL exits 137 when its SIGKILL ends the
// start, as an OOM kill does, so 137 is the timeout only when the start's
// clock, t0, reached its deadline, and a target the container's state records
// as OOM-killed is never one. It reads the gate's variable and SECONDS and
// writes neither, so gate and gateSeconds take it, in this spelling alone.
const auditFuzzStartTimeout = `if [ "${oom}" != "true" ] && { [ "${rc}" -eq 124 ] || { [ "${started}" != "" ] && [ "${started}" != "0001-01-01T00:00:00Z" ] && [ "${rc}" -eq 137 ] && [ "${elapsed}" -ge "$((secs + 120))" ]; }; }; then`

// auditFuzzElapsed is row 14's elapsed time, taken on the line right after
// the start (round 9 of issue #1016, the auditor's F5), so a slow inspect
// cannot turn a 137 short of the deadline into a timeout. It reads SECONDS
// and writes elapsed, never SECONDS, so gateSeconds takes it, in this
// spelling alone.
const auditFuzzElapsed = `elapsed=$((SECONDS - t0))`

// unquoted returns line with its quotes and backslashes taken out (round 7 of
// issue #1016): \trap, 'trap' and "trap" all run trap, so the check compares
// a line's words as the shell runs them, not as they are spelled.
func unquoted(line string) string {
	return strings.NewReplacer(`'`, "", `"`, "", `\`, "").Replace(line)
}

// commandWords returns the command word of each simple command of a line,
// unquoted: the first word after the line's start or a separator, past the
// prefixes of auditCommandPrefixes and any assignment. It errs wide, failing
// closed: a word it takes from a line's argument (the text of ${name}, say)
// only makes one more word compared.
func commandWords(line string) []string {
	var words []string

	separator := func(r rune) bool { return strings.ContainsRune(auditCommandSeparators, r) }

	for _, seg := range strings.FieldsFunc(unquoted(line), separator) {
		fields := strings.Fields(seg)
		for len(fields) > 0 && (slices.Contains(auditCommandPrefixes, fields[0]) || auditAssignWord.MatchString(fields[0])) {
			fields = fields[1:]
		}

		if len(fields) > 0 {
			words = append(words, fields[0])
		}
	}

	return words
}

// definedName returns the name of the function a definition's word names,
// unquoted, and false for an array assignment, which defines none.
func definedName(m []string) (string, bool) {
	word := m[1] + m[2]
	if m[2] != "" && auditAssignWord.MatchString(word) {
		return "", false
	}

	return word, true
}

// stepFunctions returns the names of every shell function lines define, in
// any form auditFunctionDef reads on a line unquoted, in the order they are
// first defined.
func stepFunctions(lines []string) []string {
	var names []string

	for _, line := range lines {
		for _, m := range auditFunctionDef.FindAllStringSubmatch(unquoted(line), -1) {
			name, ok := definedName(m)
			if ok && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	return names
}

// gateClosed refuses, anywhere in a step that holds a loop's time gate, the
// commands whose effect the check cannot read from the step's lines (round 7
// of issue #1016, failing closed rather than enumerating spellings): trap,
// whose action runs on a signal, DEBUG, RETURN or ERR, past the time gate as
// well, and eval, source and the dot command, which run text no line of the
// step spells. Each is matched as a command word, unquoted.
func (a *auditReader) gateClosed(lines []string, l gatedLoop, path string) {
	for _, line := range lines {
		for _, w := range commandWords(line) {
			switch w {
			case "trap":
				a.r.fail(`%s holds the loop %q's time gate and runs trap (%q): a trap's action runs on a signal, DEBUG, RETURN or ERR, wherever it stands, `+
					`so it could set %s past the time gate; a step with a time gate sets no trap (issue #1016, ADR 0040)`,
					path, l.header, strings.TrimSpace(line), l.v)
			case "eval", "source", ".":
				what := w
				if w == "." {
					what = "the dot command (.)"
				}

				a.r.fail(`%s holds the loop %q's time gate and runs %s (%q): it runs text no line of the step spells, which the check cannot read, `+
					`so it could set %s past the time gate; a step with a time gate runs no eval, source or dot command (issue #1016, ADR 0040)`,
					path, l.header, what, strings.TrimSpace(line), l.v)
			}
		}
	}
}

// callsWord matches a line that may run name as a command (round 6 of issue
// #1016, the reviewer's finding): any occurrence of the name that no
// character of a function name extends on either side, so a call attached to a
// redirection (name>/dev/null, name</dev/null), quoted ('name', "name") or
// escaped (\name) is one. It errs wide, failing closed: the name in a message
// or an argument counts as a call too.
func callsWord(name string) *guardedRegexp {
	return mustCompile(`(?:^|[^` + auditFunctionNameChars + `])` + regexp.QuoteMeta(name) + `(?:[^` + auditFunctionNameChars + `]|$)`)
}

// gateOutside holds the gate's variable fixed through the loop's run (rounds 4
// and 5 of issue #1016, the reviewer's F2 and A to E): gate scans the body
// alone, and the loop's header, while read -r ... v ..., reads the variable
// afresh on every round, so only a write while the loop runs matters, and
// only a function the step defines could make one the body does not spell.
// The loop's body therefore calls no function the step defines, in any form
// stepFunctions reads, whatever it writes; a call is refused. Outside the
// loop, a line may name the variable only as a plain read, ${<name>}; any
// other mention is refused, with the name of the function it stands in when
// it stands in one. A trap, eval, source or dot command anywhere in the step
// is gateClosed's (round 7). The one exemption is the body of fuzz_plan
// (auditGatePlanner), by name and shape: its first body line is a local line
// that names the variable and its body defines no function, of any name, in
// any form stepFunctions reads, a quoted one included; one of another shape is
// refused, and inside the exempt body a declare, typeset or local whose flags
// hold -g, unquoted, is refused (rounds 6 and 7). A function whose body has no
// closing } at its own indentation is refused rather than read to the step's
// end. Like gate, the scan is textual: an indirect spelling (a nameref, a
// dynamically built name) is outside it.
func (a *auditReader) gateOutside(lines []string, l gatedLoop, path string) {
	for _, f := range stepFunctions(lines) {
		calls := callsWord(f)

		for _, line := range lines[l.start+1 : min(l.end, len(lines))] {
			if calls.MatchString(line) || calls.MatchString(unquoted(line)) {
				a.r.fail(`%s runs the loop %q, which calls the step's function %s inside its time-gated loop (%q): `+
					`a function the step defines could set %s past the time gate, which bounds the round by the seconds the plan line gave it, `+
					`so the loop calls none; the check reads definitions and calls wide, failing closed, so the name or the call may come from text inside a string, `+
					`such as a message holding a word() or a quoted ;, which is refused too: reword that text (issue #1016, ADR 0040)`,
					path, l.header, f, strings.TrimSpace(line), l.v)
			}
		}
	}

	names := namesBeyondRead(l.v, false)
	// within[i] is the innermost multi-line function lines[i] stands in.
	within := make([]string, len(lines))
	// exempt marks the body lines of a fuzz_plan of the expected shape.
	exempt := make([]bool, len(lines))

	for i, line := range lines {
		m := auditFunctionDefStart.FindStringSubmatch(unquoted(line))
		if m == nil {
			continue
		}

		name, ok := definedName(m)
		if !ok {
			continue
		}

		end := functionEnd(lines, i)
		if end >= len(lines) {
			a.r.fail(`%s holds the loop %q's time gate and defines the function %s with no closing } at its own indentation (%q): `+
				`the check reads a function's body to its }, so one it cannot close could hide a write to %s (issue #1016, ADR 0040)`,
				path, l.header, name, strings.TrimSpace(line), l.v)
		}

		body := lines[i+1 : min(end, len(lines))]
		for j := range body {
			within[i+1+j] = name
		}

		if name != auditGatePlanner {
			continue
		}

		if !plannerShape(body, l.v) {
			a.r.fail(`%s holds the loop %q's time gate and defines %s other than with its first body line a local line naming %s and no function in its body: `+
				`%s alone may write %s outside the loop, and only as its own local (issue #1016, ADR 0040)`,
				path, l.header, auditGatePlanner, l.v, auditGatePlanner, l.v)

			continue
		}

		for j, b := range body {
			exempt[i+1+j] = true

			// A declare, typeset or local -g writes the shell's global, not
			// fuzz_plan's local (round 6, the auditor's L1), so its exemption
			// does not cover one.
			if auditGlobalDeclare.MatchString(unquoted(b)) {
				a.r.fail(`%s holds the loop %q's time gate and %s declares a global with -g (%q): %s may write %s only as its own local, `+
					`and a global it declares would outlive the call (issue #1016, ADR 0040)`,
					path, l.header, auditGatePlanner, strings.TrimSpace(b), auditGatePlanner, l.v)
			}
		}
	}

	for i, line := range lines {
		if (i >= l.start && i <= l.end) || exempt[i] || !names(line) {
			continue
		}

		in := ""
		if within[i] != "" {
			in = fmt.Sprintf(" in the function %s", within[i])
		}

		a.r.fail(`%s runs the loop %q with a time gate on %s, and names %s outside that loop other than by ${%s}%s (%q): `+
			`a function the step defines could set %s, which the gate bounds as the plan line gave it; `+
			`only %s may name it, as its own local (issue #1016, ADR 0040)`,
			path, l.header, l.v, l.v, l.v, in, strings.TrimSpace(line), l.v, auditGatePlanner)
	}
}

// plannerShape reports whether fuzz_plan's body has the shape its exemption
// wants: its first line a local line naming v, and no function defined in it.
func plannerShape(body []string, v string) bool {
	if len(body) == 0 || !auditLocalLine.MatchString(body[0]) || len(stepFunctions(body)) > 0 {
		return false
	}

	for _, f := range strings.Fields(body[0])[1:] {
		if n, _, _ := strings.Cut(f, "="); n == v {
			return true
		}
	}

	return false
}

// auditGateHead matches a time gate's first line alone (auditGate matches the
// gate whole): the one line of a gated step that may name SECONDS other than
// by ${SECONDS}.
var auditGateHead = mustCompile(`^[ \t]*if \[ "\$\(\(SECONDS \+ 1 \+ [a-z_]+ \+ [0-9]+\)\)" -ge [0-9]+ \]; then$`)

// gateSeconds holds SECONDS fixed in a step that holds a loop's time gate
// (issue #1016, round 3, the auditor's L1): the gate measures the step's time
// by SECONDS, so a write to it anywhere in the step, before the loop, in its
// body before the gate or past it, would let the gate measure from the write
// and the targets run past the step's timeout-minutes. It fails closed: a line
// of the step may name SECONDS only as a plain read, ${SECONDS} (a budget's
// line is one), as a time gate's first line, or in row 14's start timeout
// branch, auditFuzzStartTimeout, whole (round 7); any other mention is refused,
// whatever its spelling (SECONDS=0, SECONDS=$((SECONDS - 600)), (( SECONDS = 0 )),
// let, printf -v, read, declare, unset). fit runs on the step's code without
// its whole comment lines (withoutComments), so a comment line naming SECONDS
// is not seen here; a trailing comment is refused by the run check on its own.
// The scan is textual: it sees SECONDS only where a logical line spells it,
// so an indirect spelling (a nameref, a dynamically built name) is outside it;
// eval, source and the dot command are gateClosed's (round 7).
func (a *auditReader) gateSeconds(lines []string, path string) {
	names := namesBeyondRead("SECONDS", false)

	for _, line := range lines {
		if t := strings.TrimSpace(line); auditGateHead.MatchString(line) || t == auditFuzzStartTimeout || t == auditFuzzElapsed || !names(line) {
			continue
		}

		a.r.fail(`%s holds a loop's time gate and names SECONDS other than by ${SECONDS} or in that gate (%q): `+
			`the gate reads the step's time from SECONDS, so a write to it anywhere in the step, before or past its time gate, `+
			`lets the gate measure from the write and the targets run past the step's timeout-minutes (issue #1016, ADR 0040)`,
			path, strings.TrimSpace(line))
	}
}

// namesBeyondRead returns the test gate and gateSeconds apply to the shell
// variable name: whether a line names it, textually, other than by a plain
// read, ${name}, or, when gated, in a gated timeout of it. What is left once
// those are taken out may assign it, under any spelling, so it is refused
// (rounds 2 and 3 of issue #1016).
func namesBeyondRead(name string, gated bool) func(line string) bool {
	q := regexp.QuoteMeta(name)
	read := mustCompile(`\$\{` + q + `\}`)
	timeout := mustCompile(auditTimeoutCmd + ` (?:` + auditTimeoutKill + `)?"\$\(\(` + q + ` \+ [0-9]+\)\)s"`)
	word := mustCompile(`(?:^|[^A-Za-z0-9_])` + q + `(?:[^A-Za-z0-9_]|$)`)

	return func(line string) bool {
		rest := read.ReplaceAllString(line, "")
		if gated {
			rest = timeout.ReplaceAllString(rest, "")
		}

		return word.MatchString(rest)
	}
}

// loopEnd returns the index of the done that closes the loop lines[i] starts,
// len(lines) when none does.
func loopEnd(lines []string, i int) int {
	depth := 0

	for j := i; j < len(lines); j++ {
		switch {
		case auditLoopStart.MatchString(lines[j]):
			depth++
		case auditLoopEnd.MatchString(lines[j]):
			depth--
			if depth == 0 {
				return j
			}
		}
	}

	return len(lines)
}

// fit holds a step of a job whose steps stay within its timeout to its own
// timeout-minutes (round E of PR 5c): its worst case adds up to less, because
// a step's timeout firing ends the job and every later step of it, the
// encrypt step included, is skipped. Since review round J the worst case is
// counted in the script's order, as one sum T of its timeouts: a timeout
// outside its loops and functions adds once, a case its longest arm; a loop
// with a budget B inside, whose body's timeouts are T_iter, sets T to
// max(T, B + T_iter), since no iteration begins past B but the last one begun
// runs to its timeouts; a shell function with a timeout holds a budget B at
// the head of its body and counts as max(T, B + one call's timeouts), never per
// call, or is refused; a loop over literal words with no budget inside counts
// its timeouts once per word, but only when the step holds a budget somewhere
// (a loop's or a function's, maxBudget over the whole script is above 0) and
// the loop's body starts no loop of its own. A loop that holds a timeout and is
// none of these is refused (review round I, M1): nothing bounds how often it
// runs, so nothing bounds the step. Only a budgeted loop's body is searched for
// inner loops (innerLoops); a function's body is not. A loop with a time gate
// (issue #1016), if [ "$((SECONDS + 1 + v + R))" -ge L ], sets T to
// max(T, L - 1 - R + T_iter), T_iter counting its one gated timeout
// timeout "$((v + N))s" as N (gate, stepBound.gated); a gated timeout anywhere
// else is refused, since nothing bounds its variable. A step with a time gate
// keeps its bound auditGateMargin seconds under its timeout-minutes (round 2).
func (a *auditReader) fit(code, path string, minutes int) {
	if minutes <= 0 {
		return
	}

	lines := logicalLines(code)
	stepBudget := maxBudget(lines)

	a.fitShapes(lines, path)

	var bound stepBound

	// gated are the lines whose gated timeouts a loop's time gate bounds: any
	// other gated timeout is refused below.
	gated := map[int]bool{}

	// loops are the loops a time gate stops, which gateOutside holds.
	var loops []gatedLoop

	for i := 0; i < len(lines); i++ {
		switch {
		case auditFunctionStart.MatchString(unquoted(lines[i])):
			name := auditFunctionStart.FindStringSubmatch(unquoted(lines[i]))[1]
			end := functionEnd(lines, i)
			body := lines[i+1 : min(end, len(lines))]
			i = end

			s, p := scriptTimeouts(body)
			if len(p) == 0 {
				continue
			}

			budget, ok := headBudget(body)
			if !ok {
				a.r.fail(`%s runs the shell function %q, which holds %s with no function budget (if [ "${SECONDS}" -ge <seconds> ]; then, on a line of its own, at the head of its body): `+
					`nothing bounds how often the step calls it, so its timeouts can outrun the step's timeout-minutes, which ends the job and skips every later step, the encrypt step included; `+
					`a function with a timeout stops at a budget and records the reads it did not make (PRD #175 milestone 2, ADR 0040)`, path, name, strings.Join(p, ", "))
				bound.add(s, p)

				continue
			}

			bound.budgeted(fmt.Sprintf("the shell function %q", name), budget, s, p)
		case auditCaseStart.MatchString(lines[i]):
			end := caseEnd(lines, i)
			bound.add(scriptTimeouts(lines[i:min(end+1, len(lines))]))
			i = end
		case auditLoopStart.MatchString(lines[i]):
			start := i
			end := loopEnd(lines, i)
			body := lines[i+1 : end]
			header := strings.TrimSpace(lines[i])
			i = end

			s, p := scriptTimeouts(body)
			if len(p) == 0 {
				continue
			}

			if g, ok := a.gate(body, path, header); ok {
				loops = append(loops, gatedLoop{start: start, end: end, header: header, v: g.v})

				// The header runs on every round, before the gate as well as
				// past it (round 7 of issue #1016): it is pinned whole.
				if header != auditGatedLoopHeader {
					a.r.fail(`%s runs a time gate in the loop %q, want the loop header exactly %q: the header runs on every round, past the time gate as well, `+
						`so a command or another variable on it could set %s after the gate read it (issue #1016, ADR 0040)`,
						path, header, auditGatedLoopHeader, g.v)
				}

				a.innerLoops(body, path, header)

				for j, line := range body {
					if auditGatedTimeout.MatchString(line) {
						gated[start+1+j] = true
					}
				}

				bound.gated(header, g, s, p)

				continue
			}

			if budget := maxBudget(body); budget > 0 {
				a.innerLoops(body, path, header)
				bound.budgeted(fmt.Sprintf("the loop %q", header), budget, s, p)

				continue
			}

			words := auditLiteralLoop.FindStringSubmatch(header)
			if stepBudget > 0 && words != nil && !slices.ContainsFunc(body, auditLoopStart.MatchString) {
				n := len(strings.Fields(words[1]))
				bound.add(n*s, []string{fmt.Sprintf("%d runs of the loop %q (%s)", n, header, strings.Join(p, ", "))})

				continue
			}

			a.r.fail(`%s runs the loop %q, which holds %s with no loop budget (if [ "${SECONDS}" -ge <seconds> ]; then, on a line of its own, at the head of its body): `+
				`nothing bounds how often it runs, so its timeouts can outrun the step's timeout-minutes, which ends the job and skips every later step, the encrypt step included; `+
				`a loop with a timeout stops at a budget and records what it did not reach (PRD #175 milestone 2, ADR 0040)`, path, header, strings.Join(p, ", "))
		default:
			bound.add(lineTimeouts(lines[i]))
		}
	}

	for j, line := range lines {
		if auditGatedTimeout.MatchString(line) && !gated[j] {
			a.r.fail(`%s runs %q, a timeout of a variable's seconds, outside a loop whose time gate names that variable `+
				`(if [ "$((SECONDS + 1 + <var> + <reserve>))" -ge <limit> ]; then, its limits line, continue and fi): nothing bounds the variable's seconds, `+
				`so the step's own timeouts could outrun its timeout-minutes, which ends the job before the encrypt step (issue #1016, ADR 0040)`,
				path, strings.TrimSpace(line))
		}
	}

	if bound.timeGated {
		a.gateSeconds(lines, path)
	}

	for _, l := range loops {
		a.gateClosed(lines, l, path)
		a.gateOutside(lines, l, path)
	}

	switch {
	case bound.seconds >= minutes*60:
		a.r.fail("%s's own timeouts and its budgets, counted in the script's order, add up to %d seconds (%s), not below and so past its timeout-minutes of %d, %d seconds: "+
			"a step's timeout firing ends the job and skips every later step, the encrypt step included, so each of its own timeouts fires first (ADR 0040)",
			path, bound.seconds, strings.Join(bound.parts, ", "), minutes, minutes*60)
	case bound.timeGated && minutes*60-bound.seconds < auditGateMargin:
		a.r.fail("%s holds a loop's time gate, and its own timeouts and its budgets, counted in the script's order, add up to %d seconds (%s), %d under its timeout-minutes of %d, %d seconds, "+
			"want at least %d: the bound counts no command outside a timeout (discovery, go env, the plan, the echoes) and no timeout's latency, so a time gate keeps that margin (issue #1016, ADR 0040)",
			path, bound.seconds, strings.Join(bound.parts, ", "), minutes*60-bound.seconds, minutes, minutes*60, auditGateMargin)
	}
}

// The shapes fit cannot count (review round K of PR 5c, the auditor's L2 and
// the reviewer's S1): a timeout word, its spelling after it, a line that
// starts a loop, a loop's body on its header's line, and a timeout a command
// runs once per argument. A loop word is one after a line start, a blank or
// an operator (review round L of PR 5c, K3), so a header after && or ; is one
// fit must follow or refuse; a timeout word may follow a quote (round L, K4 and
// the auditor's L1), so one inside a quoted sh -c string is seen, and refused.
var (
	auditTimeoutWord = mustCompile(`(?:^|[\s;&|('"])` + auditTimeoutCmd + `(?:[ \t]|$)`)
	// --kill-after=<N>, the verify step's (issue #847), is accepted too since
	// the timeout is GNU's by its path (issue #577): fit counts the duration,
	// and the few seconds of the kill fall within its margin.
	auditTimeoutSpelling = mustCompile(`^ (?:` + auditTimeoutKill + `|--kill-after=[0-9]+ )?(?:[0-9]+[sm]?|` + auditGatedSpelling + `) \S`)
	auditLoopWord        = mustCompile(`(?:^|[\s;&|(])(?:for|while|until)\s`)
	auditOneLineLoop     = mustCompile(`(?:^|[\s;&|(])(?:for|while|until)\s.*;\s*do\s+\S`)
	auditPerArgument     = mustCompile(`(?:^|[\s;&|(])(?:xargs|find\s[^\n]*-exec(?:dir)?)\s(?:[^\n]*[\s;&|('"])?` + auditTimeoutCmd + `(?:\s|$)`)
)

// fitShapes refuses, in a step fit holds, what its sum cannot follow (review
// round K of PR 5c): a timeout that is no timeout <N>, <N>s or <N>m before its
// command (timeout 1h, 1.5m or a flag such as -k 5, which fit would count as 0
// or as the flag's value); a loop whose header is no auditLoopStart (its body on
// the header's line, do on a line of its own, or a loop word after && or ;),
// which fit would count as lines run once; a timeout xargs or find -exec runs
// once per argument, whatever stands between the runner and the timeout; and a
// timeout inside a quoted string, which a shell the step starts runs (round L).
func (a *auditReader) fitShapes(lines []string, path string) {
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)

		// The GNU coreutils check's loop names timeout as a tool it checks,
		// and runs none (issue #577).
		if !auditMessageLine.MatchString(line) && !auditGNULoopLine(trimmed) {
			for _, loc := range auditTimeoutWord.FindAllStringIndex(line, -1) {
				at := loc[0] + strings.Index(line[loc[0]:loc[1]], "timeout") + len("timeout")
				if line[loc[0]] == '\'' || line[loc[0]] == '"' {
					a.r.fail(`%s runs a timeout inside a quoted string (%q), the script of a shell such as sh -c: fit counts the step's own timeouts, `+
						`not those of a shell the step starts, so this one could outrun the step's timeout-minutes, which ends the job before the encrypt step; `+
						`run the timeout in the step's own script (PRD #175 milestone 2, ADR 0040)`, path, trimmed)

					continue
				}

				if auditTimeoutSpelling.MatchString(line[at:]) {
					continue
				}

				spelled := "timeout" + strings.Join(append([]string{""}, firstWords(line[at:], 3)...), " ")
				a.r.fail(`%s runs %q, whose duration is no whole number of minutes or seconds (%q): fit counts a timeout <N>, <N>s or <N>m before its command, `+
					`so another spelling (hours, a fraction, a flag such as -k) would be counted short and the step's own timeouts could outrun its timeout-minutes, `+
					`which ends the job before the encrypt step (PRD #175 milestone 2, ADR 0040)`, path, trimmed, spelled)
			}
		}

		if m := auditPerArgument.FindStringSubmatch(line); m != nil {
			a.r.fail(`%s runs a timeout once per argument through xargs or find -exec (%q): fit counts a timeout once, and nothing bounds how many arguments the command reads, `+
				`so the step's own timeouts could outrun its timeout-minutes; run the timeout in a budgeted loop instead (PRD #175 milestone 2, ADR 0040)`, path, trimmed)
		}

		if auditMessageLine.MatchString(line) || auditLoopStart.MatchString(line) || (!auditLoopWord.MatchString(line) && !auditOneLineLoop.MatchString(line)) {
			continue
		}

		switch {
		case auditOneLineLoop.MatchString(line):
			a.r.fail(`%s runs the loop %q on one line, its body on its header's line: fit follows a loop whose header ends in do and whose body and done are lines of their own, `+
				`so a loop on one line would be counted as one run of its timeouts (PRD #175 milestone 2, ADR 0040)`, path, trimmed)
		case i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "do":
			a.r.fail(`%s runs the loop %q with do on a line of its own: fit follows a loop whose header ends in ; do on its own line, `+
				`so this one's body would be counted as lines run once (PRD #175 milestone 2, ADR 0040)`, path, trimmed)
		default:
			a.r.fail(`%s runs the loop %q, whose header fit cannot follow: a loop's header is one line ending in ; do, its body and done lines of their own, `+
				`so this one's body would be counted as lines run once (PRD #175 milestone 2, ADR 0040)`, path, trimmed)
		}
	}
}

// innerLoops refuses, inside the body of a budgeted loop, an inner loop that
// holds a timeout and is neither budgeted itself nor a loop over literal words
// (review round K of PR 5c): the outer budget bounds when an iteration begins,
// not how long an inner loop runs within it, so one iteration's timeouts, T_iter,
// would be counted short.
func (a *auditReader) innerLoops(body []string, path, outer string) {
	for j := 0; j < len(body); j++ {
		if !auditLoopStart.MatchString(body[j]) {
			continue
		}

		end := loopEnd(body, j)
		inner := body[j+1 : min(end, len(body))]
		header := strings.TrimSpace(body[j])

		if _, p := scriptTimeouts(inner); len(p) > 0 && maxBudget(inner) == 0 && !auditLiteralLoop.MatchString(body[j]) {
			a.r.fail(`%s runs, inside the budgeted loop %q, the inner loop with a timeout %q (%s) and no budget of its own: the outer budget bounds when an iteration begins, `+
				`not how often the inner loop runs, so nothing bounds one iteration's timeouts; budget the inner loop, or loop over literal words (PRD #175 milestone 2, ADR 0040)`,
				path, outer, header, strings.Join(p, ", "))
		}

		j = end
	}
}

// firstWords returns up to n of the words of s.
func firstWords(s string, n int) []string {
	words := strings.Fields(s)

	return words[:min(n, len(words))]
}

// auditBounded matches the commands that read the release's files or its
// image (review round D of PR 5c, A1): each one runs under a timeout of its
// own and records its exit with || rc=$?.
var auditBounded = mustCompile(`(?:^|[\s;&|(])((?:/usr/bin/gnu)?sha256sum|tar|unzip|docker (?:export|create|cp|commit|image inspect|save)|cosign|gh attestation verify)(?:\s|$)`)

// bounded holds a step that reads the release or its image (want.check) to
// what nothing the release holds can make it skip: every command of
// auditBounded under a timeout, its exit recorded with || rc=$?, and both a
// failure and a timeout recorded as the check not run.
func (a *auditReader) bounded(code, path, check string) {
	for _, line := range logicalLines(code) {
		for _, m := range auditBounded.FindAllStringSubmatchIndex(line, -1) {
			name := line[m[2]:m[3]]
			quoted := strings.TrimSpace(line)

			if !strings.Contains(line[:m[2]], "timeout ") {
				a.r.fail("%s runs %s without its timeout (%q): a command that reads the release's files or its image runs under timeout <duration> of its own, "+
					"so that one the release makes wait is recorded as %s timed-out, not ended by the step's timeout", path, name, quoted, check)
			}

			if !strings.Contains(line[m[2]:], " || rc=$?") {
				a.r.fail("%s runs %s without || rc=$? (%q): its exit is recorded, so that a failure is %s tool-failed, not the end of the step under set -e",
					path, name, quoted, check)
			}
		}
	}

	// Row 7's download records its why in a variable the step's end writes
	// (review round L of PR 5c, K1): why=<why> on a line of its own, with the
	// end's echo "<check> ${why:-<id>}" record, is that why recorded too.
	whyRecord := mustCompile(`(?m)^[ \t]*echo "` + regexp.QuoteMeta(check) + ` \$\{why:-[a-z0-9-]+\}" >> "\$\{results\}/not-run\.txt"$`)

	for _, why := range []string{"tool-failed", "timed-out"} {
		record := `echo "` + check + ` ` + why + `" >> "${results}/not-run.txt"`
		set := mustCompile(`(?m)^[ \t]*why=` + regexp.QuoteMeta(why) + `$`)

		if !strings.Contains(code, record) && (!set.MatchString(code) || !whyRecord.MatchString(code)) {
			a.r.fail("%s records no %s %s (%s, or why=%s with the step's end record echo \"%s ${why:-<why id>}\" >> \"${results}/not-run.txt\"): "+
				"a command of the check that fails or times out names the check as not run, never as clean", path, check, why, record, why, check)
		}
	}
}

// auditToolRun matches a run of one of the checks job's tools, by its command
// word; auditGoToolRun matches one the go command runs (go run <path>/<tool>,
// go tool <tool>), by the tool's last path element (round F of PR 5c).
var (
	auditToolRun   = mustCompile(`(?:^|[\s;&|(])(govulncheck|osv-scanner|gitleaks|zizmor|actionlint|scorecard|trivy|cosign|gh attestation verify|go test)(?:\s|$)`)
	auditGoToolRun = mustCompile(`(?:^|[\s;&|(])go\s+(?:-C\s+\S+\s+)?(?:run|tool)\s+(?:-\S+\s+)*(?:\S*/)?(govulncheck|osv-scanner|gitleaks|zizmor|actionlint|scorecard|trivy|cosign)(?:\s|$)`)
	// auditToolTimeout is the timeout a tool run is under: whole minutes or
	// seconds.
	auditToolTimeout = mustCompile(`(?:^|[\s;&|(])` + auditTimeoutCmd + ` [0-9]+[ms] `)
	// auditMessageLine is a line that only echoes a quoted text, to the log or
	// to a quoted file: a tool it names is no run of it.
	auditMessageLine = mustCompile(`^[ \t]*echo "[^"\n]*"(?: >>? "[^"\n]*")?$`)
	// auditContainerTest is the go test a container's sh -c runs (row 14), and
	// auditBoundedStart the docker start that bounds it: timeout and rc=$? are
	// that line's, not the container's script's.
	auditContainerTest = mustCompile(`docker create [^\n]*\ssh -c '[^'\n]*$`)
	auditBoundedStart  = mustCompile(`(?m)^[ \t]*` + auditTimeoutCmd + ` (?:` + auditTimeoutKill + `)?(?:[0-9]+[ms]|` + auditGatedSpelling + `) docker start [^\n]* \|\| rc=\$\?$`)
)

// toolRuns holds every tool run of a checks step to a timeout of its own and
// its exit recorded (round F of PR 5c): timeout <N>m or <N>s before the tool,
// || rc=$? after it, on its line. A tool that hangs is then the check that timed
// out, recorded not run, never the end of the step and of every later one, the
// encrypt step included; a tool that fails is recorded, never the end of the
// step under set -e. The go test a container runs is bounded by the docker start
// that runs the container.
func (a *auditReader) toolRuns(code, path string) {
	for _, line := range logicalLines(code) {
		if auditMessageLine.MatchString(line) {
			continue
		}

		seen := map[int]bool{}

		for _, re := range []*guardedRegexp{auditGoToolRun, auditToolRun} {
			for _, m := range re.FindAllStringSubmatchIndex(line, -1) {
				if seen[m[2]] {
					continue
				}

				seen[m[2]] = true
				a.toolRun(code, path, line, line[m[2]:m[3]], m[2])
			}
		}
	}
}

// toolRun holds one tool run, tool at pos of line, to its timeout and its
// recorded exit.
func (a *auditReader) toolRun(code, path, line, tool string, pos int) {
	quoted := strings.TrimSpace(line)

	if tool == "go test" && auditContainerTest.MatchString(line[:pos]) {
		if !auditBoundedStart.MatchString(code) {
			a.r.fail("%s runs go test in a container (%q) with no timeout <N>m docker start ... || rc=$? on a line of its own: the container's run is under a timeout of its own, "+
				"so that a target that hangs is recorded, not the end of the step", path, quoted)
		}

		return
	}

	if !auditToolTimeout.MatchString(line[:pos]) {
		a.r.fail("%s runs %s without its timeout (%q): every tool run of the checks job is under timeout <N>m or <N>s of its own, "+
			"so that a tool that hangs is recorded as the check that timed out, not the end of the step and of every later one, the encrypt step included (ADR 0040)",
			path, tool, quoted)
	}

	if !strings.Contains(line[pos:], " || rc=$?") {
		a.r.fail("%s runs %s without || rc=$? (%q): its exit is recorded, so that a failure is the check's tool-failed or its finding, not the end of the step under set -e",
			path, tool, quoted)
	}
}

// auditDockerTimeout is the timeout right before a docker command: whole
// minutes, seconds or a bare number of seconds.
var auditDockerTimeout = mustCompile(`(?:^|[\s;&|(])` + auditTimeoutCmd + ` (?:(?:` + auditTimeoutKill + `|-\S+ )*[0-9]+[sm]?|(?:` + auditTimeoutKill + `)?` + auditGatedSpelling + `) $`)

// dockerRuns holds every docker command of a checks step to a timeout of its
// own and its exit handled (review round I of PR 5c, L1): timeout <N> right
// before docker, and || rc=$? or, for a command that only cleans up, || true
// after it. The daemon, the registry and the release's image are no less able
// to make an inspect, a kill or a rm wait than a run, and a step whose own
// timeout fires ends the job before the encrypt step.
func (a *auditReader) dockerRuns(code, path string) {
	for _, line := range logicalLines(code) {
		if auditMessageLine.MatchString(line) {
			continue
		}

		for _, loc := range auditDockerWord.FindAllStringIndex(line, -1) {
			pos := loc[0] + strings.Index(line[loc[0]:loc[1]], "docker")
			spelled := dockerSpelled(line[pos:])

			if !auditDockerTimeout.MatchString(line[:pos]) {
				a.r.fail("%s runs %s without its timeout (%q): every docker command of the checks job runs right after timeout <N>m or <N> of its own, "+
					"so that one the daemon, the registry or the image makes wait ends in the check's record, not in the step's timeout, which ends the job before the encrypt step (PRD #175 milestone 2, ADR 0040)",
					path, spelled, strings.TrimSpace(line))
			}

			if rest := line[pos:]; !strings.Contains(rest, " || rc=$?") && !strings.Contains(rest, " || true") {
				a.r.fail("%s runs %s without || rc=$? or || true (%q): its exit is recorded, or for a command that only cleans up ignored, never the end of the step under set -e (PRD #175 milestone 2, ADR 0040)",
					path, spelled, strings.TrimSpace(line))
			}
		}
	}
}

// dockerSpelled returns a docker command as a message names it: docker, its
// subcommand past any global flag, and the subcommand's own word after a
// management word (docker image rm, docker buildx imagetools inspect).
func dockerSpelled(cmd string) string {
	words := strings.Fields(cmd)
	spelled := []string{"docker"}

	i := 1
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		i++
	}

	for n := 0; i < len(words) && n < 3; n++ {
		spelled = append(spelled, words[i])

		if !slices.Contains([]string{"image", "container", "buildx", "imagetools"}, words[i]) {
			break
		}

		i++
	}

	return strings.Join(spelled, " ")
}

// logicalLines returns the script's lines with every \ continuation joined
// onto the line it continues as bash joins it: the backslash-newline is
// removed outright and nothing takes its place (round 4 of issue #1016, the
// auditor's F1), so SECO\ and NDS=0 read SECONDS=0, as bash runs them. An
// ordinary continuation keeps its separator from the blank before the
// backslash or the next line's indentation. The join approximates bash's:
// bash leaves a backslash-newline inside single quotes, or after an escaped
// backslash, as it stands, and this joins every one, which only makes the
// checks see more (round 5).
func logicalLines(code string) []string {
	var out []string

	cur := ""

	for _, line := range strings.Split(code, "\n") {
		if body, ok := strings.CutSuffix(line, `\`); ok {
			cur += body

			continue
		}

		out = append(out, cur+line)
		cur = ""
	}

	if cur != "" {
		out = append(out, cur)
	}

	return out
}

// auditBudget matches a loop's budget: the seconds since the step began,
// against a number.
var auditBudget = mustCompile(`(?m)^[ \t]*if \[ "\$\{SECONDS\}" -ge ([0-9]+) \]; then$`)

// budget holds a step's loop to a budget below the step's own timeout
// (review round D of PR 5c, A3): the loop, not the step's timeout, ends it,
// and what it did not reach is recorded.
func (a *auditReader) budget(code, path, check string, minutes int) {
	// A loop's time gate (issue #1016) is its budget too: it starts no round
	// unless the round's own seconds and its reserve end below its limit, which
	// is at most the step's timeout-minutes; fit proves the reserve covers what
	// follows.
	for _, m := range auditGate.FindAllStringSubmatch(code, -1) {
		if n, err := strconv.Atoi(m[3]); err != nil || (minutes > 0 && n > minutes*60) {
			a.r.fail(`%s's time gate's limit of %s seconds (if [ "$((SECONDS + 1 + %s + %s))" -ge %s ]) is past its timeout-minutes of %d, %d seconds: the step's timeout would end the loop first`,
				path, m[3], m[1], m[2], m[3], minutes, minutes*60)
		}
	}

	found := auditBudget.FindAllStringSubmatch(code, -1)
	if len(found) == 0 && auditGate.MatchString(code) {
		return
	}

	if len(found) == 0 {
		a.r.fail(`%s has no loop budget (if [ "${SECONDS}" -ge <seconds> ]; then, on a line of its own): its loop stops below the step's timeout-minutes, so that what %s did not reach is recorded in the limits, `+
			`not lost to the step's timeout (PRD #175 milestone 2, ADR 0040)`, path, check)

		return
	}

	for _, m := range found {
		n, err := strconv.Atoi(m[1])
		if err != nil || (minutes > 0 && n >= minutes*60) {
			a.r.fail(`%s's loop budget of %s seconds (if [ "${SECONDS}" -ge %s ]) is not below its timeout-minutes of %d, %d seconds: the step's timeout would end the loop first`,
				path, m[1], m[1], minutes, minutes*60)
		}
	}
}

// auditChecksumGuard matches one download's checksum guard, whole: the pin
// compared by sha256sum under an if !, then its refusalBranch.
var auditChecksumGuard = mustCompile(`(?m)^[ \t]*if ! echo "\$\{[A-Z0-9_]+_SHA256\}  \$\{[A-Za-z_]+\}/[A-Za-z0-9._-]+" \| /usr/bin/gnusha256sum --check --strict -` + refusalBranch)

// checksumGuards holds every checksum check of a download step to a guard
// (round C of PR 5c, PRD #175 "A failed run is visible"): bare, the step
// fails with sha256sum's own line alone, which names no cause.
func (a *auditReader) checksumGuards(code, path string) {
	rest := auditChecksumGuard.ReplaceAllString(code, "")

	for _, line := range strings.Split(rest, "\n") {
		if strings.Contains(line, "sha256sum") {
			a.r.fail(`%s runs %q, a checksum check that is no guard: want if ! echo "${<TOOL>_SHA256}  <file>" | /usr/bin/gnusha256sum --check --strict -; then, `+
				`echo "::error ..." naming the tool and the runbook step, exit 1 and fi, each on a line of its own (PRD #175, a failed run is visible)`, path, strings.TrimSpace(line))
		}
	}
}

// download holds one tool's download in a download step (issue #918, item 1):
// a curl that writes the release to a file named for the tool, and the guard
// that compares that same file with the tool's <TOOL>_SHA256 pin. Without the
// curl a later step runs whatever the runner's PATH holds; without the guard,
// a release no pin covers.
func (a *auditReader) download(code, path, tool string) {
	file := `\$\{[A-Za-z_]+\}/` + regexp.QuoteMeta(tool) + `(?:\.tar\.gz)?`
	pin := strings.ToUpper(strings.ReplaceAll(tool, "-", "_")) + "_SHA256"

	curl := mustCompile(`(?m)^[ \t]*curl -[^\n]*o "` + file + `" "https://[^"\n]+"$`)
	if !curl.MatchString(code) {
		a.r.fail(`%s downloads no %s: want a curl that writes its pinned release to "${<dir>}/%s", which the later steps run from PATH (issue #918, item 1)`, path, tool, tool)
	}

	guard := mustCompile(`(?m)^[ \t]*if ! echo "\$\{` + pin + `\}  ` + file + `" \| /usr/bin/gnusha256sum --check --strict -` + refusalBranch)
	if !guard.MatchString(code) {
		a.r.fail(`%s does not guard %s's download with its pin: want if ! echo "${%s}  <file>" | /usr/bin/gnusha256sum --check --strict -; then, echo "::error ...", exit 1 and fi, each on a line of its own (issue #918, item 1)`, path, tool, pin)
	}
}

// auditDownloadWord matches a download tool, curl or wget, as a word a command
// can start with, bare, escaped (\curl, which the shell runs as curl) or by an
// absolute path (/usr/bin/curl): at the line's start or after a space, ;, &, |,
// (, a backtick or a backslash, so curl inside another word (libcurl) is none.
// Its first group is the tool's name. downloadFile also skips a match that sits
// inside a quoted value, such as the text of an echo (issue #941).
var auditDownloadWord = mustCompile("(?:^|[\\s;&|(`\\\\])(?:/[\\w./-]*/)?(curl|wget)(?:\\s|$)")

// auditShortOtherTransfer matches, at the start of a word, a short-flag group
// that holds -O or -:, which write a file the output flag does not name or
// start another transfer, or -K, which reads more options from a file the
// check cannot see (review rounds 3 and 5 of issue #941). curl also bundles
// -0 to -4 and -# into a short-flag group, so -0O or -#K is one too.
var auditShortOtherTransfer = mustCompile(`\A-[A-Za-z0-9#]*[O:K]`)

// auditLongOtherTransfers are the long curl options that write a file the
// output flag does not name, start another transfer or move where -o writes,
// each with the shortest prefix downloadFile refuses for it: curl accepts any
// unambiguous prefix of a long option, so a word that is a prefix of the name
// at least that long is refused. Three letters is shorter than curl needs to
// tell these from its other options (--rem is also --remote-time's), which
// refuses an ambiguous spelling curl would refuse too; --output-dir starts
// past --output, which is the output flag itself (review round 4 of issue
// #941). --config reads more options from a file the check cannot see, and
// --con is as short as it gets refused. The --expand- options are
// auditExpandPrefix's, not this list's.
var auditLongOtherTransfers = []struct {
	name string
	min  int
}{
	{"remote-name", len("rem")},
	{"remote-name-all", len("rem")},
	{"next", len("nex")},
	{"output-dir", len("output-")},
	{"config", len("con")},
}

// auditExpandPrefix and auditExpandMin are the --expand- rule: every --expand-
// option (--expand-output writes a second file) takes its value from curl's
// variables, so a long option is refused when it starts with the prefix,
// whatever option follows it, or is the prefix abbreviated to at least
// auditExpandMin letters, down to --expa (review rounds 5 and 6 of issue #941).
const (
	auditExpandPrefix = "expand-"
	auditExpandMin    = len("expa")
)

// otherTransfer reports whether word, a curl argument that starts with -,
// writes a file the output flag does not name, starts another transfer or
// reads options the check cannot see: -O, -: or -K in a short-flag group, a
// long option of auditLongOtherTransfers, whole or abbreviated, with or
// without =<value>, or any --expand- option.
func otherTransfer(word string) bool {
	if auditShortOtherTransfer.MatchString(word) {
		return true
	}

	opt, ok := strings.CutPrefix(word, "--")
	if !ok {
		return false
	}

	if i := strings.IndexAny(opt, " \t="); i >= 0 {
		opt = opt[:i]
	}

	if strings.HasPrefix(opt, auditExpandPrefix) ||
		(len(opt) >= auditExpandMin && strings.HasPrefix(auditExpandPrefix, opt)) {
		return true
	}

	for _, o := range auditLongOtherTransfers {
		if len(opt) >= o.min && strings.HasPrefix(o.name, opt) {
			return true
		}
	}

	return false
}

// auditOutputFlag matches curl's output flag at the start of a word: -o, a
// short-flag group that ends in o (-fsSLo) or --output. Its first group is the
// file when the value is double-quoted, after spaces (a joined \ continuation
// leaves several), after = or right after the flag; empty when the value is
// written any other way (issue #941).
var auditOutputFlag = mustCompile(`\A(?:-[A-Za-z]*o|--output)(?:(?:=|[ \t]*)"([^"\n]+)"|[\s='"]|\z)`)

// shellQuoted reports, byte by byte, whether line's byte sits inside a quoted
// value and which: 's' a single-quoted string, 'd' a double-quoted one, the
// quotes included, 0 none. A $( ) inside double quotes is a command again, so
// a curl there is not hidden by them. It does not model an ANSI-C quote,
// $'...', nor a locale quote, $"...", nor backticks: a byte wrongly marked
// quoted is the fail-open direction, a curl the check would not see, which is
// why downloadFile refuses a line that holds $' or a backtick and names curl or
// wget at all.
func shellQuoted(line string) []byte {
	quoted := make([]byte, len(line))

	var stack []byte // 's' single quotes, 'd' double quotes, 'c' a $( ) or a ( inside one

	for k := 0; k < len(line); k++ {
		top := byte('p')
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}

		c := line[k]
		if top == 's' || top == 'd' {
			quoted[k] = top
		}

		switch top {
		case 's':
			if c == '\'' {
				stack = stack[:len(stack)-1]
			}
		case 'd':
			switch {
			case c == '\\' && k+1 < len(line):
				k++
				quoted[k] = 'd'
			case c == '"':
				stack = stack[:len(stack)-1]
			case c == '$' && k+1 < len(line) && line[k+1] == '(':
				k++
				stack = append(stack, 'c')
			}
		default:
			switch c {
			case '\\':
				k++
			case '\'':
				stack = append(stack, 's')
				quoted[k] = 's'
			case '"':
				stack = append(stack, 'd')
				quoted[k] = 'd'
			case '(':
				if top == 'c' {
					stack = append(stack, 'c')
				}
			case ')':
				if top == 'c' {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}

	return quoted
}

// downloadFile reads one logical line of a step: download is whether the line
// runs curl or wget as a command, file the double-quoted value of the one
// output flag of that curl's own command that is no part of a quoted value
// (-H "X-y: -o" holds none) nor of a $( ) of the curl's own, and rest the line
// after the curl's command, from the first unquoted ;, &, |, ( or ) after
// curl's word that is outside a $( ): a later command's -o (tar -o) is not the
// curl's, and any command in rest runs before the next line's guard. file is
// empty for a download the check cannot read: wget; two downloads on one line;
// a line that holds a backtick or $', which shellQuoted does not model; a $(
// that never closes on the line; or a curl with no output flag, more than one,
// an output flag whose value is not double-quoted, -O, -:, -K, --remote-name,
// --remote-name-all, --next, --output-dir or --config, whole or abbreviated, or
// any --expand- option (issue #941 and its review rounds 3 to 5).
func downloadFile(line string) (file, rest string, download bool) {
	matches := auditDownloadWord.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return "", "", false
	}

	if strings.Contains(line, "`") || strings.Contains(line, "$'") {
		return "", "", true
	}

	quoted := shellQuoted(line)

	start, words := -1, 0

	for _, m := range matches {
		if quoted[m[2]] == 0 {
			words++

			if start < 0 {
				start = m[2]
			}
		}
	}

	switch {
	case words == 0:
		return "", "", false
	case words > 1 || line[start:start+len("wget")] == "wget":
		return "", "", true
	}

	end, sub := substitutionEnd(line, start+len("curl"), quoted)
	if end < 0 {
		return "", "", true
	}

	outputs := 0

	for k := start + len("curl"); k < end; k++ {
		if line[k] != '-' || quoted[k] != 0 || sub[k] || (line[k-1] != ' ' && line[k-1] != '\t') || quoted[k-1] != 0 {
			continue
		}

		if otherTransfer(line[k:end]) {
			return "", "", true
		}

		if m := auditOutputFlag.FindStringSubmatch(line[k:end]); m != nil {
			outputs++
			file = m[1]
		}
	}

	if outputs > 1 {
		return "", "", true
	}

	return file, line[end:], true
}

// substitutionEnd returns where the command that starts before from ends: the
// first ;, &, |, ( or ) at or after from that is neither quoted nor inside a
// $( ), or len(line). sub marks the bytes of each $( ) it passes, its $( and
// ) included: a $( opens wherever its $ is unquoted or inside double quotes,
// a ( inside one nests and the matching ) closes it, so the command goes on
// after it (review round 4 of issue #941). A \ that is not single-quoted
// escapes the byte after it, so \$( opens nothing and \; ends nothing. end is
// -1 when a $( never closes on the line: the reader cannot tell where the
// curl's command ends, and downloadFile refuses it (review round 5).
func substitutionEnd(line string, from int, quoted []byte) (end int, sub []bool) {
	sub = make([]bool, len(line))
	depth := 0

	for k := from; k < len(line); k++ {
		c := line[k]

		switch {
		case c == '\\' && quoted[k] != 's':
			if depth > 0 {
				sub[k] = true

				if k+1 < len(line) {
					sub[k+1] = true
				}
			}

			k++

			continue
		case c == '$' && quoted[k] != 's' && k+1 < len(line) && line[k+1] == '(':
			depth++
			sub[k], sub[k+1] = true, true
			k++

			continue
		case depth > 0 && quoted[k] == 0 && c == '(':
			depth++
		case depth > 0 && quoted[k] == 0 && c == ')':
			depth--
			sub[k] = true

			continue
		}

		if depth > 0 {
			sub[k] = true

			continue
		}

		if quoted[k] == 0 && strings.IndexByte(";&|()", c) >= 0 {
			return k, sub
		}
	}

	if depth > 0 {
		return -1, sub
	}

	return len(line), sub
}

// curlDownloads holds every download of a step to a checksum guard of the
// file it writes (issue #941): if ! echo "${<TOOL>_SHA256}  <file>" | sha256sum
// --check --strict -; then and its refusalBranch, on the next command line
// after the curl and at the curl's own indentation. The step is read as
// logical lines, so a curl split over \ continuations is one command. No hand
// list names the downloads, so a tool added later is held the day its curl is,
// and a download the check cannot read is refused, not passed over. A guard
// anywhere below the next line, or in a block of its own, refuses nothing the
// lines between it and the curl already did with the file. The pin's name is
// not derived from the file (bubblewrap.deb is BUBBLEWRAP_DEB_SHA256): the
// guard names the file, and pins() holds each pin to its tool.
func (a *auditReader) curlDownloads(code, path string) {
	lines := logicalLines(code)

	for i, line := range lines {
		file, rest, download := downloadFile(line)
		if !download {
			continue
		}

		if file == "" {
			a.r.fail(`%s runs a download the check cannot read (%q): write it curl ... -o "<file>" and guard it on the next line (issue #941)`, path, strings.TrimSpace(line))

			continue
		}

		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		guard := mustCompile(`(?m)\A([ \t]*)if ! echo "\$\{[A-Z0-9_]+_SHA256\}  ` + regexp.QuoteMeta(file) + `" \| /usr/bin/gnusha256sum --check --strict -` + refusalBranch)
		guardAt := func(j int) (string, bool) {
			if !strings.Contains(lines[j], "sha256sum") {
				return "", false
			}

			m := guard.FindStringSubmatch(strings.Join(lines[j:], "\n"))
			if m == nil {
				return "", false
			}

			return m[1], true
		}

		next := i + 1
		for next < len(lines) && strings.TrimSpace(lines[next]) == "" {
			next++
		}

		// Any command chained after the curl on its own line runs before the
		// next line's guard, whatever it spells, so that guard is late too.
		usedOnLine := strings.TrimSpace(rest) != ""

		if next < len(lines) && !usedOnLine {
			if at, ok := guardAt(next); ok && at == indent {
				continue
			}
		}

		// A guard at the curl's indentation further down, or on the next line
		// after a use on the curl's own, is a guard too late;
		// one at another indentation is in another block, which the curl's own
		// lines need not reach; none at all, or one naming another file, is no
		// guard of this download.
		late, nested := false, false

		for j := i + 1; j < len(lines) && !late; j++ {
			if at, ok := guardAt(j); ok {
				late = at == indent
				nested = nested || at != indent
			}
		}

		switch {
		case late:
			a.r.fail(`%s checks the checksum of %s after the step uses it: want the guard right after the curl and before the tar, dpkg, install or any other line that names the file (issue #941)`, path, file)
		case nested:
			a.r.fail(`%s checks the checksum of %s in another block: want the guard right after the curl, at the curl's own indentation, before any line that names the file (issue #941)`, path, file)
		default:
			a.r.fail(`%s downloads %s and checks it against no pin: want if ! echo "${<TOOL>_SHA256}  %s" | /usr/bin/gnusha256sum --check --strict -; then, echo "::error ...", exit 1 and fi, naming that same file, each on a line of its own (issue #941)`, path, file, file)
		}
	}
}

// lineAt returns the line of text that holds the byte at, trimmed: the text a
// refusal quotes. A match that starts on the newline before its line, as a
// pattern's (?:^|[^A-Za-z0-9_]) can, quotes the line after that newline, the
// one the match is about (issue #847, item 3).
func lineAt(text string, at int) string {
	if at < len(text) && text[at] == '\n' {
		at++
	}

	start := strings.LastIndexByte(text[:at], '\n') + 1

	end := strings.IndexByte(text[at:], '\n')
	if end < 0 {
		return strings.TrimSpace(text[start:])
	}

	return strings.TrimSpace(text[start : at+end])
}

// withoutComments returns the script's lines that are no comment, joined. Only
// whole comment lines go: a # inside a code line (${digest#sha256:}) stays, and
// a trailing comment is refused by run on its own.
func withoutComments(lines []string) string {
	kept := make([]string, 0, len(lines))

	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			kept = append(kept, line)
		}
	}

	return strings.Join(kept, "\n")
}

// order checks that the script holds the commands of order in that order. A
// command the script lacks is left to runs, which reports it.
// Every pair out of order is named, the command that must come first first, so
// that one command moved names each command it now follows.
func (a *auditReader) order(text, path string, order []auditCommand) {
	at := make([]int, len(order))

	for i, c := range order {
		at[i] = -1
		if loc := c.re.FindStringIndex(text); loc != nil {
			at[i] = loc[0]
		}
	}

	for i, first := range order {
		for j := i + 1; j < len(order); j++ {
			if at[i] >= 0 && at[j] >= 0 && at[i] > at[j] {
				a.r.fail("%s runs %s after %s, want it before", path, first.want, order[j].want)
			}
		}
	}
}

// hasVar reports whether env sets name to value.
func hasVar(env []auditVar, name, value string) bool {
	return slices.ContainsFunc(env, func(v auditVar) bool { return v.name == name && v.value == value })
}

// pins checks every tool pin of the workflow's env: blocks: a version under a
// Renovate comment, and, for a tool the workflow downloads, its SHA-256 beside
// it, 64 lower-case hex, under its own digestVersion when it has one.
func (a *auditReader) pins() {
	for i, line := range a.r.raw {
		m := auditVersionLine.FindStringSubmatch(line)
		if m == nil || strings.HasPrefix(m[3], "${{") {
			continue
		}

		num, tool, version := i+1, m[2], strings.Trim(m[3], `"`)

		var above []string
		if i > 0 {
			above = auditRenovate.FindStringSubmatch(a.r.raw[i-1])
		}

		if above == nil {
			a.r.fail("line %d: %s_VERSION has no # renovate: datasource=... depName=... comment on the line above, so nothing bumps it (CLAUDE.md rule 7)", num, tool)

			continue
		}

		if above[1] == "go" {
			// A Go module is verified by go.sum and the checksum database.
			continue
		}

		a.digest(i, len(m[1]), tool, version)
	}

	a.pinCopies()
	a.actionlintOwner()
}

// auditActionlintProject is the actionlint the workflow takes, the one
// dev/actionlint.sh pins: kjanat's maintained fork, which knows ubuntu-26.04
// (issue #576, ADR 0057). auditActionlintOwner matches a Renovate depName or a
// GitHub URL that names an actionlint project, its owner captured.
const auditActionlintProject = "kjanat/actionlint"

var auditActionlintOwner = mustCompile(`(?:depName=|github\.com/)([A-Za-z0-9_.-]+)/actionlint\b`)

// actionlintOwner holds every actionlint the workflow names, by its Renovate
// comments and its download URL, to kjanat's: rhysd/actionlint's last release
// refuses the ubuntu-26.04 label the jobs run on, and a bump that moved one
// line back to it would check the release against another project's digest.
func (a *auditReader) actionlintOwner() {
	for i, line := range a.r.raw {
		for _, m := range auditActionlintOwner.FindAllStringSubmatch(line, -1) {
			if m[1]+"/actionlint" != auditActionlintProject {
				a.r.fail("line %d: the workflow names %s/actionlint, want %s, the release dev/actionlint.sh pins, which knows the ubuntu-26.04 label the jobs run on (issue #576, ADR 0057)",
					i+1, m[1], auditActionlintProject)
			}
		}
	}
}

// auditPinCopy matches a version or SHA-256 pin of any env: block.
var auditPinCopy = mustCompile(`^\s+([A-Z0-9_]+_(?:VERSION|SHA256)):\s*(\S.*)$`)

// pinCopies holds every copy of a version or SHA-256 pin to the first one's
// value: Renovate moves every copy together, so copies that differ are a hand
// edit that moved one alone (review round 1 of PR 5b, R8). A value read from
// an expression is no pin.
func (a *auditReader) pinCopies() {
	type first struct {
		value string
		num   int
	}

	seen := map[string]first{}

	for i, line := range a.r.raw {
		m := auditPinCopy.FindStringSubmatch(line)
		if m == nil || strings.HasPrefix(m[2], "${{") {
			continue
		}

		name, value := m[1], strings.TrimSpace(m[2])

		f, ok := seen[name]
		if !ok {
			seen[name] = first{value: value, num: i + 1}

			continue
		}

		if f.value != value {
			a.r.fail("line %d: %s is %s, but its copy on line %d is %s: every copy of a pin holds the same value", i+1, name, value, f.num, f.value)
		}
	}
}

// digest finds the SHA-256 pin of tool below its version, the i-th raw line
// indented by indent, before the next version or the block's end.
func (a *auditReader) digest(i, indent int, tool, version string) {
	for j := i + 1; j < len(a.r.raw); j++ {
		line := a.r.raw[j]
		text := strings.TrimLeft(line, " ")

		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}

		if len(line)-len(text) != indent || auditVersionLine.MatchString(line) {
			break
		}

		m := auditDigestLine.FindStringSubmatch(line)
		if m == nil || m[1] != tool {
			continue
		}

		if !auditDigestValue.MatchString(strings.TrimSpace(m[2])) {
			a.r.fail("line %d: %s's SHA-256 is %s, want 64 lower-case hex in quotes", j+1, tool, strings.TrimSpace(m[2]))
		}

		if c := auditRenovate.FindStringSubmatch(a.r.raw[j-1]); c != nil && c[3] != version {
			a.r.fail("line %d: %s's SHA-256 is for digestVersion=%s, want %s, the version it pins", j+1, tool, c[3], version)
		}

		return
	}

	a.r.fail("line %d: %s_VERSION %s is a downloaded tool with no SHA-256 pin (%s_SHA256) beside it", i+1, tool, version, tool)
}
