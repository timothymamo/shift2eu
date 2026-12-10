---
name: release-tag
description: Review the release PR that release-please keeps open on main, and after it is merged verify the vX.Y.Z tag and what the release publishes. Use when asked to release, publish a version, review the release PR or check a release.
---

# Cut a release

Releases are proposed, not tagged by hand. On every push to `main`,
`.github/workflows/release-please.yml` keeps one **release PR** open, labelled `autorelease: pending`,
whose version and `CHANGELOG.md` entry release-please computes from the Conventional Commits since the
last release (`release-please-config.json`). Merging that PR is the decision to ship. With the release-tag App the same workflow
then creates the `vX.Y.Z` tag on the merge commit with the **release-tag App**'s token, in a job of its
own, and relabels the PR `autorelease: tagged` with the **release-please App**'s token, the App that
opened it (two Apps, so the token the third-party release-please action holds can create no release
tag). Without it (always on a private repository, which has no rulesets to make that split hold),
release-please itself creates the tag and its GitHub Release with the release App's token, and relabels the
PR. What the tag then starts depends on the language pack (step 7). This skill reviews the release PR
and reports on it, and after the merge verifies the tag and the release. It never chooses a version
itself, never edits the release PR, and never creates, moves or deletes a tag.

1. In the repository root, which always stays on `main` (check
   `git -C <repository root> branch --show-current`, and stop if it is not), run
   `git -C <repository root> pull --ff-only` and `git -C <repository root> fetch --tags`. The tree must
   be clean and CI on `main` green (`gh run list --branch main --limit 3`). This flow commits nothing,
   so it runs here: every git command in it is `git -C <repository root> ...`.
2. Confirm the `v*` tag rulesets and the release PR's branch ruleset before every release; stop if they
   fall short.
   The rulesets are what keep anyone else from publishing a release: a release run uses the tagged
   commit's workflow files.
   The two Apps are compared against the identifiers recorded here, never
   looked up: the agents' token cannot read them (`gh api user/installations` answers 403 to a PAT or
   `gh`'s OAuth token, `gh api apps/<slug>` answers 404 for these private Apps, and environment variables
   answer 403). They are public identifiers, not secrets:

   | App | App ID | Slug | Bot login |
   |---|---|---|---|
   | release-please App | `5729776` | `shift2eu-release` | `app/shift2eu-release` (`gh`), `shift2eu-release[bot]` (REST API) |
   | release-tag App | `5734263` | `shift2eu-release-tag` | `app/shift2eu-release-tag` (`gh`), `shift2eu-release-tag[bot]` (REST API) |

   **Fail closed:** if either App's ID above is not a number, report "the release Apps' IDs in the
   release-tag skill are not numbers: a maintainer must record them before any release" and stop. If the
   release-tag App's recorded ID or slug is the release-please App's ID or slug in the table above, report
   "the release-tag App recorded in the release-tag skill is the release-please App: a maintainer must record
   the release-tag App's own identifiers" and stop: the App that opens the release PR must never be the one
   that may bypass the tag ruleset.
   From the repository root, list the rulesets with `gh api repos/{owner}/{repo}/rulesets`, then read
   each one with `target` `tag` (`gh api repos/{owner}/{repo}/rulesets/<id>`). Take the **union of the
   active ones** (`enforcement` `active`) whose `conditions.ref_name.include` covers `v*` tags
   (`refs/tags/v*`, `refs/tags/v*.*.*` or `~ALL`) and that exclude no `v*` tag in
   `conditions.ref_name.exclude`:
   - creation, update and deletion (rules `creation`, `update`, `deletion`) must each be restricted
     by at least one of them;
   - a ruleset holding `update` or `deletion` may be bypassed by maintainers only (`bypass_actors`
     of `actor_type` `RepositoryRole` with the admin role, `actor_id` 5, or `OrganizationAdmin`);
   - a ruleset holding only `creation` may also be bypassed by the release-tag App, and by nothing
     else: its `bypass_actors` of `actor_type` `Integration` must be **exactly one**, whose `actor_id`
     is the release-tag App ID recorded above. The release-please App or any other App
     there, alone or beside the release-tag App, fails the check: while both Apps are bypass actors (the
     maintainer's switch is not finished), the check fails as intended and no release is cut.
   The expected split is `Release tag creation` (creation; Repository admin and the release-tag App) and
   `Release tags` (update, deletion, non_fast_forward; Repository admin only): a bypass list applies to
   every rule of its ruleset, so the App sits only in the one that restricts nothing but creation. Any
   other bypass actor, an App that may bypass update or deletion, or a missing rule fails the check: report
   what you found, that a maintainer must fix it (an agent must not), and stop.
   Then confirm the release PR's branch ruleset: the tag step trusts a merged PR
   from release-please's branch, so only the release-please App may write that branch. Read each ruleset
   of the list with `target` `branch`. There must be **exactly one** that is active (`enforcement`
   `active`) and whose `conditions.ref_name.include` lists `refs/heads/release-please--branches--*`, and
   it must hold all of this:
   - `conditions.ref_name.include` is exactly `["refs/heads/release-please--branches--*"]` and
     `conditions.ref_name.exclude` is empty: a wider pattern (`~ALL`, `refs/heads/*`) would let the
     release-please App bypass it on other branches too, and an exclude could leave its branch out;
   - its `rules` include `creation`, `update` and `deletion` (others, such as `non_fast_forward`, may be
     there too);
   - its `bypass_actors` are **exactly two**, both with `bypass_mode` `always`: Repository admin
     (`actor_type` `RepositoryRole`, `actor_id` 5) and the release-please App (`actor_type`
     `Integration`, `actor_id` the release-please App ID recorded above). The release-tag
     App, any other App, team, role or user, a missing actor, or an empty list (which is also what a
     token that may not read the bypass list sees) fails the check.
   No such ruleset, more than one, or any of these not held: report the rulesets you found (`id`, `name`,
   `enforcement`, `conditions`, `rules`, `bypass_actors`), that a maintainer must create or fix it (an agent
   must not), and stop.
   Then check both environments, `release-please` (the release-please App's key) and `release-tag` (the
   release-tag App's key): for each `<env>`, `gh api repos/{owner}/{repo}/environments/<env>` must show
   `deployment_branch_policy.custom_branch_policies` `true` (and `protected_branches` `false`), and
   `gh api repos/{owner}/{repo}/environments/<env>/deployment-branch-policies --jq '.branch_policies[] | .type + " " + .name'`
   must list exactly one policy, `branch main`. Anything else lets a workflow on another branch or tag
   read an App's key: report it and stop.
   Last, neither App's private key nor client ID may exist at repository level, only in its
   environment: `gh api repos/{owner}/{repo}/actions/secrets --jq '.secrets[].name'` and
   `gh api repos/{owner}/{repo}/actions/variables --jq '.variables[].name'` must list none of
   `RELEASE_APP_PRIVATE_KEY`, `RELEASE_TAG_APP_PRIVATE_KEY`, `RELEASE_APP_CLIENT_ID`,
   `RELEASE_TAG_APP_CLIENT_ID`, `RELEASE_APP_ID`. The agents' token may not be allowed to list them (a
   403): then say in the report that this is a maintainer check you could not make, and go on. If one of
   them is listed, report it and stop.
   **The AI reviewer's secrets**, where the project has the AI reviewer, are checked the same way. The
   `ai-review` environment holds the reviewer App's client ID and key and the model provider's key:
   `gh api repos/{owner}/{repo}/environments/ai-review` must show
   `deployment_branch_policy.custom_branch_policies` `true` (and `protected_branches` `false`), and
   `gh api repos/{owner}/{repo}/environments/ai-review/deployment-branch-policies --jq '.branch_policies[] | .type + " " + .name'`
   must list exactly one policy, `branch main`; anything else lets a workflow on another branch read
   those keys: report it and stop. `gh api repos/{owner}/{repo}/environments/ai-review/secrets --jq '.secrets[].name'`
   should list `AI_REVIEWER_APP_CLIENT_ID`, `AI_REVIEWER_APP_PRIVATE_KEY` and `CLAUDE_CODE_OAUTH_TOKEN`; a
   missing one only means the reviewer is not set up yet:
   say so in the report and go on. It must not list `ANTHROPIC_API_KEY`: Claude Code would bill the API
   instead of the maintainer's subscription, and the reviewer refuses to run beside one, so
   report it and stop. The repository-level listings above (`actions/secrets` and `actions/variables`)
   must list none of `AI_REVIEWER_APP_CLIENT_ID`, `AI_REVIEWER_APP_PRIVATE_KEY`,
   `CLAUDE_CODE_OAUTH_TOKEN`, `ANTHROPIC_API_KEY` or `AI_REVIEW_REQUEST_CHANGES`: if one is listed, report
   it and stop. A 403 on any
   of these reads is a maintainer check you could not make: say so in the report and go on. The
   `ai-review` environment not existing at all (404) means the reviewer is not set up yet: say so and go
   on; it gates no release.
   **The rulesets' bypass lists after the switch.** The agents App's token cannot read `bypass_actors`
   (it needs Administration write, which the App never gets): GitHub leaves the field out,
   or returns it empty. The checks above that hold a ruleset's `bypass_actors` are then a maintainer
   check you could not make: report the rulesets as you read them, ask the maintainer to confirm their
   bypass lists against this step with their own token, and do not go on to step 5's merge until they
   have. Never count a missing or empty list as passing.
   Then ask the maintainer to run `make gate-check` (the `Protect main` gate check, from agents-host) with
   their own token and to confirm it exits 0: it checks that `Protect main` requires the maintainer's
   approval and that CODEOWNERS on `main` names only the maintainer. The agents' token can neither run it
   nor read every part of it. Do not go on to step 5's merge until they have confirmed it.
3. Find the open release PR:
   `gh pr list --state open --label "autorelease: pending" --json number,title,headRefName,url`.
   There must be exactly one, from the branch `release-please--branches--main--components--shift2eu`
   (exactly: the tag step trusts only that branch), opened by the release-please App itself, not just any bot. Read the author
   with `gh pr view <n> --json author --jq '.author.is_bot, .author.login'`: it must print `true` and
   exactly `app/shift2eu-release` (`gh`'s form of the REST API's `shift2eu-release[bot]`, which a `gh`
   version may print instead and is equally accepted). Compare the login as a whole string against
   these two; never build a command from it. A human author, any other login, or another bot: report it
   and stop. If there is no open release PR, check for a merged one still waiting for its tag:
   `gh pr list --state merged --label "autorelease: pending" --json number,title,author,headRefName,mergeCommit`.
   Hold it to the same checks as an open one: exactly one, its `headRefName` exactly
   `release-please--branches--main--components--shift2eu`, its author the release-please App (`is_bot`
   `true`, login exactly `app/shift2eu-release` or `shift2eu-release[bot]`). If it passes, go to step 6
   for it; if it fails any check, or there is more than one, report it and stop. If there is neither an
   open nor a merged one, release-please found nothing to release since the last release (only docs,
   test, ci, chore, build, style or refactor commits): report that and stop.
4. Review the release PR against this skill's rules, and report:
   - the last release tag:
     `git -C <repository root> tag -l 'v*.*.*' --merged HEAD | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1`,
     and the commits since it: `git -C <repository root> log --oneline <last>..HEAD`;
   - the version the PR proposes, from its title and from `.release-please-manifest.json` in its diff
     (`gh pr diff <n>`); the two must agree;
   - the version these rules give: a breaking change (`!` or `BREAKING CHANGE`) means minor while on
     `v0.x` and major from `v1`; `feat` means minor; only `fix`, `perf` or `revert` means patch;
     commits that only touch docs, tests, CI or chores need no release. The two versions must agree;
   - the `CHANGELOG.md` entry in the diff: every `feat`, `fix`, `perf`, `revert` and breaking commit
     since the last release in it, and nothing else;
   - that the PR changes only `CHANGELOG.md` and `.release-please-manifest.json`
     (`gh pr diff <n> --name-only`), and that its checks pass (`gh pr checks <n>`);
   - the head commit you reviewed: `gh pr view <n> --json headRefOid --jq .headRefOid`.
   Any disagreement goes in the report with the commits behind it, and you stop: never edit, close or
   relabel the release PR yourself. A maintainer fixes a wrong version by landing a commit with a
   `Release-As: X.Y.Z` footer, or a commit type, on `main`, which release-please picks up.
5. State the version, the reasoning and the PR's URL in your report **and wait for explicit
   confirmation** before anything is merged. On a private repository you never merge it, whatever a task
   says: the maintainer merges it in GitHub's web UI, and you go on at step 6 once they say it is merged.
   Otherwise: merging the release PR tags a release, and the tag starts
   whatever the pack's release publishes. Merge it only when explicitly told to, and only after the approval check of the
   `pr-create` skill's merge step 9 passes for this PR, exactly as written there (never approve it
   yourself), and only the commit you reviewed:
   `gh pr merge <n> --squash --delete-branch --match-head-commit <head commit from step 4>` from the
   repository root, which refuses to merge if the branch moved since the review; if it refuses, review
   the PR again from step 4. Usually the maintainer merges it: tell them to confirm, before merging by
   hand, that the PR's head commit is still the one reviewed (the SHA in your report). Release one PR at
   a time: the guard refuses to tag while a `release.yml` run is requested, waiting, pending, queued or
   in progress, so a release PR merged during a release waits for the next run of the workflow.
6. Verify the tag. Find the release-please run on the merge commit
   (`gh pr view <n> --json mergeCommit --jq .mergeCommit.oid`):
   `gh run list --workflow release-please.yml --commit <merge commit> --json databaseId,status,conclusion`,
   and watch it (`gh run watch <id>`). It must succeed: its `Release please`, `Tag` and `Relabel` jobs
   (the last is skipped only when nothing was tagged). Without the release-tag App the workflow has one
   job, `Release please`, which creates the tag and its GitHub Release and relabels the PR itself; the `Tag` and
   `Relabel` steps below do not apply. If the `Tag` job's step "Wait for no release to be
   queued or in progress" failed because a release was in flight, wait for that `release.yml` run to finish, then
   ask the maintainer to re-run it, once, with the exact command `gh run rerun <id>`. If only the
   `Relabel` job failed after the tag was created, a re-run finds the tag on the merge commit, hands it on
   and finishes the relabelling: ask the maintainer for `gh run rerun <id>`, once. Never re-run a run
   yourself: the agents App has Actions read only, and re-runs are the maintainer's. Report,
   stop, and pick this step up again once the maintainer says the re-run finished. On any
   other failure, report the failed step's log
   (`gh run view <id> --log-failed`) and stop. Then `git -C <repository root> fetch --tags` and check
   that `vX.Y.Z` exists, is the version reviewed in step 4, and points at the merge commit
   (`git -C <repository root> rev-parse 'vX.Y.Z^{commit}'`), and that the PR is now labelled
   `autorelease: tagged` (`gh pr view <n> --json labels`). If not, report what you found and stop:
   never create, move or delete a tag yourself.

7. Watch the release run the tag started, `.github/workflows/release.yml`
   (`gh run list --workflow release.yml --branch vX.Y.Z --json databaseId,status,conclusion`,
   then `gh run watch <id>`), then report the release URL (`gh release view vX.Y.Z --json url`).
   If a pending run was cancelled, ask the maintainer to re-run it with the exact command
   `gh run rerun <id>` (never run it yourself), and watch it once they have. On failure, report the failed
   step's log (`gh run view <id> --log-failed`) and stop; never delete or move a pushed tag.
   The run builds the archives with GoReleaser (which writes nothing to GitHub), attests them on a public
   repository, and its `publish` job alone writes the Release: with the release-tag App it creates a draft,
   uploads the archives, checks them and publishes it; with the release App alone it uploads the archives to
   the Release release-please published and checks them. Check the result:
   `gh release view vX.Y.Z --json isDraft,isImmutable,isPrerelease,assets` must give `isDraft` `false`,
   `isPrerelease` `true` exactly when the tag has a pre-release suffix, and as assets exactly `checksums.txt`
   and the `shift2eu_*` archives it lists, one per platform. Report `isImmutable` too. With the release App
   alone, release immutability must be off: an immutable Release that release-please published refuses the
   upload, and `publish` fails. Tell the maintainer to turn immutability off or move to the release-tag App
   (a public repository), and stop. A release left a draft, or one whose assets are not exactly those, is a
   failed release: report it with the `publish` job's log and stop; never publish a draft or upload an asset
   by hand. The recovery is the maintainer's: within seven days of the run (the archives artifact's
   retention), "Re-run failed jobs" (`gh run rerun <id> --failed`) re-runs `attest-archives` or `publish` on
   the same archives; after that a full re-run (`gh run rerun <id>`) rebuilds them and replaces the draft. A
   `--failed` re-run reuses the first attempt's `latest` decision, and `publish` refuses a stale `true` when a
   higher release is already GitHub's "Latest" (`... the latest decision is stale, ...`): then tell the
   maintainer to re-run the whole run.
   Report the result of the run's `verify-archives` job, "Verify the published archives":
   `gh run view <id> --json jobs --jq '.jobs[] | select(.name == "Verify the published archives") | .conclusion'`.
   It must be `success`. It checks that the Release is published and holds exactly `checksums.txt` and the
   files it lists, with their digests, their build provenance on a public repository, and that GitHub's
   "Latest" release is the highest `vX.Y.Z` tag merged into `main` (never a pre-release, never an older
   line's patch). When the highest release tag has no published release yet it skips that check with the
   notice `the release of <higher tag> is not published yet, ...`. Read notices from the job's annotations,
   never by searching its log for `::notice::` (the log echoes the script, which holds that literal line):
   `gh api repos/timothymamo/shift2eu/check-runs/<job id>/annotations --jq '.[] | select(.annotation_level == "notice") | .message'`,
   the job id being
   `gh run view <id> --json jobs --jq '.jobs[] | select(.name == "Verify the published archives") | .databaseId'`.
   For each such notice, check that the higher tag has a release run queued or in progress
   (`gh run list --workflow release.yml --branch <higher tag> --json status,conclusion,databaseId`); if it
   has none, or only a failed or cancelled one, report the higher tag as stray or unpublished and stop: it
   holds back GitHub's "Latest" and the image's `latest` tag until the maintainer re-runs its release or
   deletes the stray tag. Never delete or move a tag, and never re-run a release yourself.
   On a **public** repository, report the run's `verify` job too, "Verify the published image", the
   independent check of the image on a fresh runner (its signature, build provenance and SBOM, its version
   line against the linux/amd64 archive's, and the tag rule: `vX.Y.Z` always, `X.Y` for every release,
   `latest` for the highest release tag alone, neither for a pre-release). It must be `success`; read its
   notices the same way and act on them as above. On a **private** repository `sbom`, `sign`, `verify` and
   `attest-archives` are skipped by design (no artifact attestations on GitHub Free, and a keyless signature
   would publish the image's name): report them as skipped, and that the image is neither signed nor attested.
   A failed `verify` or `verify-archives` job is a failed release: report it with the failed step's log and
   stop. Do not re-run it to get past the failure. Give the maintainer the recovery, which only they carry
   out: mark the GitHub release as bad, point `latest` (and `X.Y` if wrong) back at the last good release's
   digest or delete the bad image tag, and fix forward with a new patch release.
8. On a **public** repository, check the published image and one archive yourself; do not hand this to the
   user. The Lima VM has cosign, a `gh` with `gh attestation`, `crane` and rootless `nerdctl`. Run it from
   the repository root, with no registry login, and call each tool by its absolute path: `~/.local/bin` and
   `~/go/bin` come first on the `PATH` and the VM user can write there, while these binaries are root-owned:

   ```bash
   TAG=vX.Y.Z
   DIGEST="$(/usr/local/bin/crane digest "ghcr.io/timothymamo/shift2eu:$TAG")"
   IMAGE="ghcr.io/timothymamo/shift2eu@$DIGEST"
   /usr/local/bin/cosign verify "$IMAGE" \
     --certificate-identity "https://github.com/timothymamo/shift2eu/.github/workflows/release.yml@refs/tags/$TAG" \
     --certificate-oidc-issuer https://token.actions.githubusercontent.com \
     --certificate-github-workflow-trigger push
   /usr/local/bin/gh attestation verify "oci://$IMAGE" --repo timothymamo/shift2eu \
     --signer-workflow timothymamo/shift2eu/.github/workflows/release.yml \
     --source-ref "refs/tags/$TAG" --deny-self-hosted-runners
   /usr/local/bin/gh attestation verify "oci://$IMAGE" --repo timothymamo/shift2eu \
     --signer-workflow timothymamo/shift2eu/.github/workflows/release.yml \
     --source-ref "refs/tags/$TAG" --deny-self-hosted-runners \
     --predicate-type https://spdx.dev/Document/v2.3
   /usr/local/nerdctl/bin/nerdctl run --rm --read-only --network none "$IMAGE" version   # shift2eu X.Y.Z (...)
   ```

   Then one archive and its build provenance, in a new empty directory outside the repository (your
   scratchpad):

   ```bash
   ARCHIVE="shift2eu_${TAG#v}_linux_amd64.tar.gz"
   /usr/local/bin/gh release download "$TAG" --repo timothymamo/shift2eu --pattern "$ARCHIVE" --pattern checksums.txt
   awk -v a="$ARCHIVE" '$2 == a' checksums.txt | sha256sum --check -   # no line for the archive fails too
   /usr/local/bin/gh attestation verify "$ARCHIVE" --repo timothymamo/shift2eu \
     --signer-workflow timothymamo/shift2eu/.github/workflows/release.yml \
     --source-ref "refs/tags/$TAG" --deny-self-hosted-runners
   ```

   Report the digest and each command's outcome. Every command must exit 0 and `version` must print the
   tag without its `v`; if one fails, report its output and stop (never re-tag). After the very first push
   GHCR has created the package private, so `crane digest` and the pull fail anonymously: report that a
   maintainer must make `ghcr.io/timothymamo/shift2eu` public once in the package settings (an agent cannot), and
   run the checks after that. On a **private** repository there is nothing to verify this way: check the
   archive's digest against `checksums.txt` alone (the `gh release download` and `awk` lines above) and say so.

   This is a smoke test, not the trust anchor: every agent shares the VM user, which has passwordless
   `sudo`, so any of them could tamper with these binaries or their output. The independent checks are the
   release's `verify` and `verify-archives` jobs of step 7.

If `.claude/skills/release-tag/PROJECT.md` exists, read it too before you start: it holds this project's own rules for this skill, and they apply with the ones above.
