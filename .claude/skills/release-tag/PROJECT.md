# shift2eu's own rules for the release-tag skill

The `release-tag` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own. Each
numbered item below adds shift2eu's own checks to the skill's step of the same number; where an item says
more than the skill's step, the item holds for shift2eu.

shift2eu proposes its releases with release-please (issue #142, ADR 0021), with two Apps (issue #157), so
the token the third-party release-please action holds can create no release tag. shift2eu's repository is
public, and it has both Apps. Its tag starts `.github/workflows/release.yml`: GoReleaser publishes the
binaries, then the image, sbom and sign jobs the signed image `ghcr.io/timothymamo/shift2eu`, and the
`verify` job checks it (ADR 0015). The release ships the CLI and the site's bundle: the HTTP API's image
and the OpenAPI document are no longer published (ADR 0037). After the merge the skill verifies the tag,
the GoReleaser release run, the signed image and the site's deploy.

1. Nothing more.
2. The rulesets are the ones ADR 0015 and ADR 0021 describe. The ancestry guard in `release.yml` only
   catches mistakes: the run uses the tagged commit's workflow file, so the rulesets are what keep anyone
   else from publishing a signed image.
   The two Apps' identifiers are recorded in the skill's table and in ADR 0021 (amendment), by hand: no
   tool created them. `check.ReleaseAppIdentifiers` (`test/architecture`) holds the two records to each
   other and to the skill's fail-closed rules in CI. The release-tag App's ID may still read
   `<RELEASE_TAG_APP_ID: ...>`, the maintainer's placeholder: that is no number, so the skill's fail-closed
   rule stops there too ("the release Apps' IDs in the release-tag skill are not numbers: a maintainer must
   record them before any release"). A maintainer records the ID in both places, the skill's table and
   ADR 0021 (amendment), and one of the Apps recorded as the other in either record stops it the same
   way. The release-please App is `5729776`: it may never be a bypass actor of a tag ruleset, and it is
   the `Integration` bypass actor of the release PR's branch ruleset (issue #158, ADR 0021). The branch
   `release-please--branches--main--components--shift2eu` is the one ADR 0021 trusts; a maintainer creates
   or fixes a ruleset as ADR 0021 describes (an agent must not).
   The AI reviewer's secrets are PRD #161 milestone 4's (ADR 0033): a missing one means the reviewer is not
   set up yet, runbook step 7 in `docs/dev-environment.md`, and the reviewer refuses to run beside
   `ANTHROPIC_API_KEY` (ADR 0033). The agents App never gets Administration write (ADR 0031, d).
   **The site's deploy** (PRD #297 milestone 3, ADR 0042). `release.yml`'s `site-deploy` job, "Deploy the
   site", runs behind the `site` environment, which holds the site's Scaleway key; it and the live check
   run only while the repository variable `SITE_DEPLOY_ENABLED` is `true`. First read the switch:
   `gh api repos/{owner}/{repo}/actions/variables/SITE_DEPLOY_ENABLED --jq .value`; a 404 means it is
   unset. Then check the environment:
   - `gh api repos/{owner}/{repo}/environments/site` must show
     `deployment_branch_policy.custom_branch_policies` `true` and `protected_branches` `false`;
   - `gh api repos/{owner}/{repo}/environments/site/deployment-branch-policies --jq '.branch_policies[] | .type + " " + .name'`
     must list exactly one policy, `tag v*.*.*` (type `tag`, so a branch named like a tag is not admitted);
   - `gh api repos/{owner}/{repo}/environments/site/secrets --jq '.secrets[].name'` must list
     `SCW_ACCESS_KEY` and `SCW_SECRET_KEY`;
   - `gh api repos/{owner}/{repo}/environments/site/variables --jq '.variables[].name'` must list
     `SITE_BUCKET` and `SITE_REGION`, the bucket and region the deploy writes to (not secrets);
   - the repository-level listings of the skill's step 2 (`actions/secrets` and `actions/variables`) must
     list neither `SCW_ACCESS_KEY` nor `SCW_SECRET_KEY`: a key at repository level would reach every
     workflow.
   Act on what you found:
   - **while `SITE_DEPLOY_ENABLED` is unset or not `true`**: a missing `site` environment (404), or a
     missing secret or variable, only means the site is not set up yet (milestone 4): say so in the
     report and go on, since the release skips the deploy and its live check;
   - **once it is `true`**: any gap stops the release: report it, that a maintainer must fix it (an agent
     must not), and stop;
   - **whatever its value**: a policy other than exactly `tag v*.*.*`, a `protected_branches` policy, or
     either key at repository level stops the release: report it and stop.
   A 403 on any of these reads is a maintainer check you could not make: say so in the report and go on.
   **The scheduled audit's secrets** (PRD #175, ADR 0040) are checked the same way. The `security-audit`
   environment holds the audit App's key and client ID, the model and publish steps' age key pairs, the
   fingerprint key, the Claude Code token the model step runs on, and the secrets reader App's key and
   client ID (issue #1000):
   - `gh api repos/{owner}/{repo}/environments/security-audit` must show
     `deployment_branch_policy.custom_branch_policies` `true` and `protected_branches` `false`, and
     `protection_rules` with no `required_reviewers`, since the audit runs unattended;
   - `gh api repos/{owner}/{repo}/environments/security-audit/deployment-branch-policies --jq '.branch_policies[] | .type + " " + .name'`
     must print exactly `branch main`, since a wider branch policy would let any branch's workflow read
     the audit's keys;
   - `gh api repos/{owner}/{repo}/environments/security-audit/secrets --jq '.secrets[].name'` must list
     `AUDIT_APP_PRIVATE_KEY`, `AUDIT_MODEL_PRIVATE_KEY`, `AUDIT_PUBLISH_PRIVATE_KEY`,
     `AUDIT_FINGERPRINT_KEY`, `AUDIT_SECRETS_READER_PRIVATE_KEY` and `CLAUDE_CODE_OAUTH_TOKEN`;
   - `gh api repos/{owner}/{repo}/environments/security-audit/variables --jq '.variables[].name'` must
     list `AUDIT_APP_CLIENT_ID`, `AUDIT_MODEL_PUBLIC_KEY`, `AUDIT_PUBLISH_PUBLIC_KEY` and
     `AUDIT_SECRETS_READER_CLIENT_ID`, the age public halves and the two Apps' client IDs (not secrets);
   - the repository-level listings of the skill's step 2 (`actions/secrets` and `actions/variables`) must
     list none of `AUDIT_APP_PRIVATE_KEY`, `AUDIT_MODEL_PRIVATE_KEY`, `AUDIT_PUBLISH_PRIVATE_KEY`,
     `AUDIT_FINGERPRINT_KEY`, `AUDIT_SECRETS_READER_PRIVATE_KEY`, `AUDIT_SECRETS_READER_CLIENT_ID` or
     `CLAUDE_CODE_OAUTH_TOKEN`: a key at repository level would reach every workflow.
   On a mismatch, report it and stop. A 403 on any of these reads is a maintainer check you could not
   make: say so in the report and go on.
   **The audit schedule's staleness check** (PRD #175 milestone 3, ADR 0040). GitHub disables a public
   repository's scheduled workflows after 60 days without activity, and a skipped schedule fails nothing,
   so every release checks that the monthly audit still runs. Run it read-only from your worktree:
   ```bash
   git fetch origin main
   F=.github/workflows/scheduled-security-audit.yml
   R=repos/timothymamo/shift2eu/actions/workflows/scheduled-security-audit.yml
   go run ./ci/auditpublish staleness \
     -workflow <(git show origin/main:$F) \
     -state <(gh api $R --jq .state) \
     -runs <(gh api "$R/runs?event=schedule&per_page=100") \
     -added <(git log --format=%cI -S'schedule:' origin/main -- $F) \
     -shallow <(git rev-parse --is-shallow-repository)
   ```
   The staleness check fails (exit 1) when the workflow is not active, main's file has no schedule trigger, the latest scheduled run that was not cancelled is more than 38 days old, or, with no such run, the commit that added the schedule is.
   It also fails on a run or commit date more than a day in the future, on a shallow clone with no such
   run, and on an empty read of the workflow's state (named as an empty read), and fails closed
   (`audit schedule unknown`) on an input it cannot read: one gh or git could not write, or a state that
   is no single API word. A command line it cannot use exits 9; that is the command's mistake, not the
   schedule's: fix the command and run it again, and notify no one. A failure does not stop the release: report its one line to the maintainer as something to act
   on, with runbook step 9 in `docs/dev-environment.md` ("9. Keep the schedule alive"), whose re-enable
   and run are the maintainer's alone. Never enable, disable or start the workflow yourself.
   **The gate check** (PRD #161) is `make gate-check` (`mk/gate-check.mk`), which runs agents-host's
   `protect-main-check.sh` rendered for shift2eu; until issue #918 this repository held that check as
   `dev/protect-main-check.sh`, which an agent could run with the App's token. Ask the maintainer to
   confirm that it held every check below: it reads the repository, `Protect main`, `main`'s
   `.github/CODEOWNERS` and GitHub's CODEOWNERS errors, and a gap is `Protect main` not enforced, not
   targeting branches, not including `main` or excluding it, without a `pull_request` rule, fewer than 1
   required approval, `require_code_owner_review`, `dismiss_stale_reviews_on_push` or
   `require_last_push_approval` not `true`, a bypass actor, a token that may bypass `Protect main`, or a
   CODEOWNERS file without rules, without a `*` rule, with an ownerless rule, with an owner other than the
   maintainer or with errors GitHub reports. Any gap fails it: the check has no mode that lets a gap
   through, and the skill goes on to step 5's merge only after it exits 0 on the maintainer's token.
3. Nothing more.
4. Nothing more.
5. Merging the release PR publishes binaries, signed container images and the site's bundle.
6. Re-runs are the maintainer's: the agents App has Actions read only (ADR 0031, d).
7. GoReleaser uploads to a draft and the run's `publish` job publishes it last, after the archives are
   attested (issues #156 and #163, ADR 0015). `isImmutable` is `true` once the maintainer has turned
   release immutability on, and `false` means it is off. `publish` refuses a tag that already has a
   published release, and a draft whose assets are not exactly `checksums.txt` and the files it lists,
   with the digests it records; its log says which check failed. It publishes the draft it checked by that
   draft's id, never by the tag. The recovery is the one ADR 0015 states, which only the maintainer starts:
   a full re-run (`gh run rerun <id>`) rebuilds the draft (`replace_existing_draft`) with new archives and a
   new attestation, and rebuilds and re-pushes the image under the same tags; it is also the recovery when
   the draft itself is wrong. A `--failed` re-run does not re-run the successful `latest` job, so it reuses
   the first attempt's `latest` decision (issue #173); `publish` then stops with `GitHub's latest release is
   <tag>, higher than <this tag>: the latest decision is stale, ...` and leaves the draft. When that
   "Latest" is a pre-release tag (`vX.Y.Z-rc.N`, which `sort -V` ranks above `vX.Y.Z`), someone un-flagged
   its release by hand: tell the maintainer to mark it a pre-release again (or set the correct "Latest")
   and re-run the release run. The image's `latest` tag has no such guard. So when a higher release tag
   has been merged into `main` since the first attempt, always tell the maintainer to re-run the whole run
   (`gh run rerun <id>`, without `--failed`), which runs `latest` again. Until it is published, the image
   of the draft release is public already (ADR 0015). Then check the release again from the top of this
   step.
   The run's `latest` job decides "Latest" once, and both the image and `publish` follow that one output;
   `verify-archives` reads the highest release tag again on its own, as an independent check, and fails a
   pre-release that is GitHub's "Latest" without any condition (issue #173, ADR 0015). Confirm GitHub's
   "Latest" yourself too: `gh api repos/timothymamo/shift2eu/releases/latest --jq '.tag_name'` must be the
   highest `vX.Y.Z` tag merged into `main` once its release is published, never an older line's patch.
   The `verify` job, "Verify the published image" (issue #99, ADR 0015), is found by that name, which
   `check.ReleaseWorkflow` pins; its job id is
   `gh run view <id> --json jobs --jq '.jobs[] | select(.name == "Verify the published image") | .databaseId'`,
   and empty annotations output means it raised no notice. Its notice reads
   `<image>:<higher tag> is not published yet`; a notice must be acted on, not only reported. While a higher
   tag stays unpublished, `verify` checks `latest` for no older release, and the `latest` job decides
   `latest=false` for every later release (an accepted consequence, ADR 0015). Give the maintainer the two
   recoveries and let them decide which: re-run the higher tag's failed release run (`gh run rerun <its run
   id>`, or, for a run that was replaced in the concurrency group and never ran, re-run the release for that
   tag), so its release is published and becomes "Latest"; or delete the stray tag
   (`git push origin --delete <higher tag>`, then the local copy), so the next release is the highest
   again. `verify` runs after the image is published, so it detects a bad release, it does not prevent one;
   do not count the VM check of step 8 as a substitute for it.
   The release publishes the CLI and the site's bundle alone (ADR 0037, PRD #297 milestone 3): no asset may
   be named `shift2eu-server_*`, and none may be an OpenAPI document:
   `gh release view vX.Y.Z --json assets --jq '.assets[].name'` lists only `shift2eu_*` archives,
   `checksums.txt` and `shift2eu-site_vX.Y.Z.tar.gz`, the site's bundle, which `checksums.txt` lists too.
   For the skill's `gh release view` assets check ("exactly `checksums.txt` and the `shift2eu_*` archives
   it lists"), the release also carries `shift2eu-site_vX.Y.Z.tar.gz`, which does not fail it; for its
   "Verify the published archives" job ("exactly `checksums.txt` and the files it lists"), the bundle is
   one of the files `checksums.txt` lists. Any other asset is a failed release, and so is a missing
   bundle: report it and stop, as for a failed `verify` job.
   Report the conclusions of the run's two site jobs, `Site bundle` (it builds the bundle at the tag) and
   `Site browser smoke test` (it smoke-tests that exact bundle in the pinned headless Chromium):
   `gh run view <id> --json jobs --jq '.jobs[] | select(.name == "Site bundle" or .name == "Site browser smoke test") | .name + " " + .conclusion'`.
   Each must be `success`; `publish` needs the smoke test, so a failed one leaves the release a draft, a
   failed release handled as above. Once the release is published, never re-run `Site bundle`, nor ask the
   maintainer to: a re-run of it cascades into `goreleaser` and `publish`, which then try to upload to and
   publish a release that is already published and immutable.
   Then report the site's deploy (PRD #297 milestone 3, ADR 0042), its four jobs by name:
   `gh run view <id> --json jobs --jq '.jobs[] | select(.name == "Site programs" or .name == "Deploy the site" or .name == "Check the live site" or .name == "Site deploy skipped") | .name + " " + .conclusion'`.
   `Site programs` (it builds the deploy program and the live check) must be `success`. Which of the
   other three run depends on the switch read in step 2 and on the run's `latest` decision:
   - **while `SITE_DEPLOY_ENABLED` is unset or not `true`, or the tag is not the highest release tag on
     `main` (a pre-release included)**: `Deploy the site` and `Check the live site` are expected
     `skipped`, and `Site deploy skipped` must be `success`. Read its notice from its annotations, as for
     `verify` (its job id by the name "Site deploy skipped"); it says why the deploy was skipped.
     Report the skip as expected: it is no failure, and the release is not held for it;
   - **when both hold**: `Deploy the site` and `Check the live site` must be `success`, and `Site deploy
     skipped` `skipped`. Report the deploy step's summary note or warning (`> [!NOTE]` or
     `> [!WARNING]`, in the run's summary); report a WARNING to the maintainer verbatim, as something to
     look at.
   Any other conclusion is a failed deploy: report it with the failed step's log
   (`gh run view <id> --log-failed`). The release itself is published; give the maintainer the
   recovery, which only they start. GitHub re-runs a run's jobs only within 30 days of the initial run,
   and the programs' artifacts are kept exactly that long: within the 30-day re-run window, the
   maintainer re-runs `Deploy the site` (`gh run rerun <id> --job <its job id>`), which re-runs
   `Check the live site` after it; after the window, either the maintainer restores the last good
   version of each page from the bucket's object versions with their own key
   ([R12](../../../docs/site-runbook.md#r12-recovery)), or the maintainer cuts a new release with a
   `Release-As:` footer. You run none of these: you never re-run a job, never hold, read or use any
   Scaleway key (the deploy's key or the maintainer's), and never act on the bucket or a GitHub
   setting; report the failure and the recovery, and stop. The bundle comes from the published
   release, so the re-run never needs `Site bundle`, which must never be re-run after publication
   (above).
8. shift2eu's repository is public, so step 8 always runs. The Lima VM's tools are ADR 0017's; the check is
   "Verify the image" and then "Verify an archive" in `docs/guide/verify-releases.md`, in their VM form,
   for the new tag. It is a smoke test because of ADR 0017: the independent check of the image is the
   release's `verify` job of step 7.
