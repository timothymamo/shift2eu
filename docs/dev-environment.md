# Development environment

A how-to guide: set up and run the Lima VM the agents work in, its credentials, the gate, the AI reviewer
and the scheduled security audit. Why it works this way:
[Development environment explained](dev-environment-explained.md); every fact:
[Development environment reference](dev-environment-reference.md); the agents' deny rules:
[Agent permissions](agent-permissions.md). The VM and its host tooling live in agents-host (issue #916):
set up, update and rebuild the VM from agents-host and its own documentation; this page keeps what concerns
this repository. What leaves the VM, Telegram notifications, Observability and stronger isolation: the
[explanation](dev-environment-explained.md#what-leaves-the-vm).

## Before you start

The shell blocks on this page are made to be pasted into a terminal. In zsh, the Mac's default shell, first
turn on comments, once per terminal; without it each `# ...` line of a block runs as a command (bash needs
nothing):

```bash
setopt interactive_comments
```

Each block's first comment names the machine it runs on. **Mac (admin)** is the machine your browser saved a
downloaded private key to, where you use GitHub as yourself with your admin token; in account mode it is
usually not the Mac Mini. Commands that use GitHub as yourself need `gh` logged in with an admin token.

## First-time setup

agents-host and its documentation cover creating, starting, sizing and rebuilding the VM, copying the
credentials into it, the Claude Code settings and first-run setup of the agents, the deck's service, the
VM at boot, several VMs on one host, swap, the Ubuntu mirror and their troubleshooting. What this
repository asks of the setup:

- **Two clones.** The **workspace's checkout**, which the VM mounts and the agents work in, and the **host
  clone**, outside the workspace ([The host clone](#the-host-clone)).
- **The workspace** is a directory of its own, holding only the repository and its dispatch worktrees, and
  the VM mounts it ([ADR 0008](adr/0008-mount-a-workspace-directory-for-dispatcher-mode.md)).
- **The credentials** are a Claude token for your subscription (`claude setup-token`) and the DeepSeek
  key, kept in 1Password ([Credentials](#credentials)). The agents' GitHub credential is the agents App's
  installation token, which a job on the Mac mints and writes into the VM ([The agents App](#the-agents-app)).
- **The git hooks.** Run `make git-hooks` in the VM: it turns on the workspace checkout's `.githooks`,
  which refuse commits and pushes to `main` (`git config core.hooksPath .githooks`, kept in the
  workspace's `.git/config`).
- **The VM's size** must let all six roles run `make check` at once.

The maintainer runs the VM's commands from the project's host folder, `~/agents/shift2eu/host`, which stays
outside the workspace and the VM:

```bash
cd ~/agents/shift2eu/host
make vm-create    # create the VM and do the once-only setup
make vm-up        # start the VM, e.g. after a reboot
make deck         # open the deck; detach and the agents keep running in the VM
make vm-shell     # a shell in the VM
```

`make help` there lists the rest. Agents never run them: they run inside the VM and report a missing tool
(CLAUDE.md, rule 11). `~/agents-host`'s runbooks are the steps for everything that changes the environment:
setting up a new project, adding a tool to the VM, toggling Telegram or Honeycomb, rotating secrets, and
moving or retiring a project. Its README lists them.

## Dispatcher mode

A [dispatcher pane](https://agent-deck.devopstoolkit.ai/docs/dispatcher-mode.md) starts orchestrations
(or single agents) in the background, so several PRs can be worked on at once, each by its own
orchestrator. In the TUI press `Ctrl+n`, select the repository, set **Mode** to `dispatcher`, and ask it to
start work on an issue or PRD.

- **Where units run.** The deck creates each unit's worktree beside the repository, at
  `../shift2eu-dispatch-<name>` on branch `agent/dispatch-<name>`.
- **PRs still get their own worktree.** A dispatched orchestrator follows the `start-work` skill like any
  other ([ADR 0004](adr/0004-one-worktree-per-pull-request.md)). Run from the dispatch worktree,
  `make worktree` creates the PR's branch and worktree under the dispatch worktree's own `.worktrees/`,
  for example `../shift2eu-dispatch-<name>/.worktrees/feat-12-short-name`, so the unit's agents
  never leave their working directory and never stop at a permission prompt
  ([ADR 0010](adr/0010-create-pull-request-worktrees-inside-the-dispatch-worktree.md)). `.worktrees/` is
  git-ignored, so the dispatch worktree stays clean. Its `agent/dispatch-*` branch never gets commits or
  a PR.
- **Cleaning up, in this order.** First remove each PR worktree inside the unit, which the `pr-create`
  merge step does: `git -C <main checkout> worktree remove <path>`. Then close the unit, with
  `dot-agent-deck close <unit>` or by closing its card or tab in the deck (in the TUI `Ctrl+W`, the
  card's `[Close]` or the tab's `[×]`; in the desktop app **Close agent** or **Close all N roles**). All
  of them run the same removal: they remove the unit's worktree, or keep it when `git status` there
  shows uncommitted changes. That check does not see the git-ignored `.worktrees/`, so a unit closed
  with a PR worktree still inside it loses that worktree, uncommitted changes included, even when the
  worktree is locked. The branch and its commits survive. `make worktree` then names the commands that
  clear that worktree's stale entry, `git worktree remove <path>`, after `git worktree unlock <path>`
  when the entry is locked, and brings the worktree back once they have run. Do not use
  `git worktree prune`: it clears every stale entry in the repository, including those of healthy
  worktrees on a disk that is not mounted.
  `dot-agent-deck worktree list` shows what is left. The `agent/dispatch-*` branches stay. Deleting
  local branches is left to you: an agent writes the list to a file and hands you the command to run,
  `xargs git branch -D < <file>` (CLAUDE.md, rule 8), which you run in the VM (with `!` in a Claude Code
  pane, or in a shell in the VM), never in the workspace on the Mac ([The host clone](#the-host-clone)).

## Credentials

The variables, who reads them and where each secret lives:
[Credentials](dev-environment-reference.md#credentials).

- **Rotating a credential:** change its item in 1Password, on the admin machine with your own sign-in,
  then copy it into the VM again and restart the deck's service from agents-host. Restarting the service
  stops its running agents, so do it between tasks. Run `claude setup-token` again before the year is up.
- **Never give `ANTHROPIC_API_KEY` to the VM**: Claude Code would bill each call instead of using the
  subscription.
- **Keep the values outside the workspace.** The VM mounts it, so a `.envrc` or `.env` in the
  workspace, the workspace's checkout or a directory above them would be readable by every agent and by
  the model providers they send files to. Keep them in 1Password, read for one command on the Mac, where
  the VM cannot see them ([The host clone](#the-host-clone)).
- **No GitHub token in the VM's environment.** Never put a personal access token, or any token with
  `write:packages`, into `daemon.env`. A token found there must be revoked at GitHub, as every agent in
  the VM could read it.
- **Cloud accounts:** give the VM read-only identities only
  ([the roles](dev-environment-reference.md#the-vms-variables)). Do not copy your personal admin
  credentials in.

### Secrets from 1Password

**Every admin step runs on the admin machine, with your own sign-in**: creating the vault and its items,
creating the service account, rotating or revoking its token, and restoring the App's key. No agent ever
runs `op` or `security`, or reads the env file, the token file or `.envrc`. Never read 1Password from a
direnv hook, and never run the switch in a retry loop. A `<concealed by 1Password>` in a target's output
means a value was printed: treat it as a leak and rotate that secret. Where each secret lives:
[Secrets from 1Password](dev-environment-reference.md#secrets-from-1password).

**Rotation.** The token has no expiry. Rotate it in 1Password, on the admin machine, once a year, at the same
time as the yearly `claude setup-token` (which renews the Claude token, not this one), and at once on any
suspicion, with **Rotate Token** or **Revoke Token** on the service account; read its **View Item Usage
Report** at every rotation. Save the new token in the item `agents-host-crunch-1-shift2eu-token` of
`agents-host-admin`, replace the host's token file (mode 0600, never on a command line), and check it:

```bash
# Mac, host clone
OP_SERVICE_ACCOUNT_TOKEN="$(cat <the token file>)" op user get --me
# PASS: Type: SERVICE_ACCOUNT
```

A rotated secret (a new Claude token or DeepSeek key) is a changed item: update it on the admin machine, then
copy it into the VM again from agents-host.

**An outage** ([what it blocks](dev-environment-reference.md#secrets-from-1password)): the way out is a new secret from its source (`claude setup-token`, a new DeepSeek key), passed for one
command, and put into 1Password once it is back.

**Rate limits.** To see the limits and what remains:

```bash
# Mac, host clone
OP_SERVICE_ACCOUNT_TOKEN="$(cat <the token file>)" op service-account ratelimit
# PASS: the limits above, with reads remaining
```

**A new project** needs, from 1Password, all made with your own sign-in on the admin machine: a vault
holding only that project's items and a read-only service account on that vault alone, named like shift2eu's
(agents-host's `project-vault` and `new-project` make both). It also needs the token in a mode 0600 file in
the host's config directory for that repository; an env file of the project's references in the
host-config repository; and the items themselves (a Claude token from `claude setup-token` for that
project, a DeepSeek key of its own). A second host gets its own service account, revoked on its own.

### The agents App

The App's token is the agents' only GitHub credential: without a token file in the VM, `gh` and
`git push` fail ([The agents App's token](dev-environment-reference.md#the-agents-apps-token)).

**Creating the App** (switch-over step 1): install it on this repository only, with exactly the
permissions [The agents App](dev-environment-reference.md#the-agents-app) lists; never Administration.
Generate a private key and keep the `.pem` **outside the workspace**, a regular file (not a symlink),
readable only by you (`chmod 600`), where agents-host's token mint reads it (on the Mac Mini, under the
separate account: [The key under a separate account](#the-key-under-a-separate-account)). Copy it into
place, then delete the downloaded copy. The blocks below are for a key the browser saved on the Mac that
mints the tokens; carry a key saved on another machine as a file only you can read.

**The key's backup.** Before deleting the download, attach the `.pem` as a file to an item in a 1Password
vault **no service account is granted**, with your own sign-in on the machine the browser saved it to (PRD #730,
decision 5). Never put it in `agents-host-shift2eu`. The mint reads only the key file, never 1Password. A
restore is the download of that attachment on the admin machine, carried to the host as a file only you can
read, and the same checks after it; never an `op read` on the host. Replace the backup at every key
rotation, and delete the old one.

```bash
# Mac (admin): the Mac whose host clone mints the tokens, only when the browser saved the key here
# copy, not mv, so the rm below deletes the download
install -m 0600 ~/Downloads/<app>.<date>.private-key.pem <the key file's path>
# FAIL "install: ...: No such file or directory": use the file's real name (ls ~/Downloads | grep private-key), or, if the key is on another machine, carry it here as a file only you can read
ls -l <the key file's path>   # PASS: -rw------- owned by you, outside the workspace
```

```bash
# Mac (admin), then: the machine the browser saved the key to, once the key is in place
rm ~/Downloads/<app>.<date>.private-key.pem
# FAIL "rm: ...: No such file or directory": run it on the machine the browser saved the key to, with the file's real name
ls ~/Downloads/<app>.<date>.private-key.pem         # PASS: No such file or directory
ls ~/Downloads ~/.Trash | grep private-key   # PASS: nothing
# FAIL "ls: ...: Operation not permitted": the Trash was not read; give the terminal Full Disk Access or look in the Trash in the Finder
# FAIL any other private-key file: delete it too
tmutil listlocalsnapshots /                         # PASS: no snapshot taken since the download
# FAIL a snapshot since the download: sudo tmutil deletelocalsnapshots <date> for each, then sudo -k
tmutil destinationinfo   # PASS: "No destinations configured", or a destination listed
tmutil latestbackup   # PASS: a time before the download, or no backup destination
# FAIL an error or no output while a destination is listed: connect it and run it again, or read "Latest backup" in System Settings > General > Time Machine
# FAIL a Time Machine backup ran since the download: rotate the key (generate another, repeat this, delete this one on the App's page)
```

#### The host clone

Keep the host clone outside the workspace, where the VM never mounts it, for example `~/src/shift2eu-host`
([why](dev-environment-explained.md#the-host-clone)):

- Never run `make` or `git` in the workspace on the Mac, and keep shells with a git-aware prompt, and
  editors that run git or tasks, out of it. Read the agents' work on GitHub, or in the VM. Run the commands
  the agents hand you on the Mac (`gh run rerun`, `gh pr merge`, ...) from the host clone: `gh` runs `git`
  to find the repository it is in. Delete local branches (`xargs git branch -D < <file>`, CLAUDE.md
  rule 8) in the VM, never in the workspace on the Mac.
- Update the host clone only with `git -C ~/src/shift2eu-host pull --ff-only` (reviewed `main` from GitHub),
  never from the workspace, and never edit it.
- Keep no secret in a `.envrc` or `.env` in or above the workspace.

#### The token in the VM

The mint, its refresh and the gh wrapper come from agents-host
([the files](dev-environment-reference.md#the-agents-apps-token)). To check the identity, in the VM:
`git -C <repo> var GIT_AUTHOR_IDENT` in a workspace repository prints the bot's name and noreply address,
`<bot user id>+shift2eu-agents[bot]@users.noreply.github.com`, then a date.

#### The key under a separate account

On the unattended Mac Mini the App's key lives under a separate macOS account (the **account mode**): its
account, its job and how to set them up, update and roll them back live in agents-host (issue #916). Run
`sudo -k` after every `sudo` you type on the Mac, and never leave a terminal where you just used `sudo` to
code the agents wrote.

### The gate

`Protect main` and `.github/CODEOWNERS` hold the gate ([its rules](dev-environment-reference.md#the-gate)).
Never push to an agent's branch by hand: ask the agents for the change instead.

Run the gate check, `make gate-check`, from the host clone, logged in to gh as yourself with the token
`gh auth login` gives you; the `release-tag` skill asks you to run it in its step 2, and you can run it
whenever you like. Read the bypass list once by hand with that same token, as switch-over step 5 did
([its check](dev-environment-explained.md#the-switch-over-runbook)).

```bash
# Mac, host clone, logged in to gh as yourself with an admin token
git -C ~/src/shift2eu-host pull --ff-only
make gate-check                     # PASS: exits 0, no gap: and no unverified: line
# FAIL exit 3: the token is not a repository admin; gh auth login and run it again
# FAIL exit 1 or 2: read the lines (the reference's gate check)
```

#### Required checks

**Adding one.** `Protect main` requires the checks [Rulesets](dev-environment-reference.md#rulesets)
lists. To add one (as **Claude Code pin** was): Settings → Rules → Rulesets → Protect main → Require
status checks to pass → add the job's name, choose **GitHub Actions** as its expected source (not any
source) and save.

**Co-author trailers (base).** To confirm the ruleset still requires it from GitHub Actions
(`integration_id` 15368), run this read-only query (the same as step 3 of ADR 0050's Maintainer steps):

```bash
id=$(gh api repos/timothymamo/shift2eu/rulesets --jq '.[] | select(.name=="Protect main") | .id')
gh api "repos/timothymamo/shift2eu/rulesets/$id" \
  --jq '.rules[] | select(.type == "required_status_checks") | .parameters.required_status_checks[]
        | select(.context == "Co-author trailers (base)") | tojson'
# PASS: {"context":"Co-author trailers (base)","integration_id":15368}
# FAIL: no row, no integration_id, or another one
```

A pull request with no run of a required check waits on it until a new event starts one: a push,
**Update branch**, a title edit, or a close and reopen; re-running an old run replays its old event.

### The Actions event policy

Set it in **Settings > Actions > Policies** as [the reference's table](dev-environment-reference.md#the-actions-event-policy)
says. To recover a pull request after a `startup_failure` once the policy allows the event, give it a new
event: tick Renovate's rebase/retry box on a Renovate pull request, or close and reopen any other one. A
workflow that adds a trigger needs that event allowed; if the policy is ever narrowed, keep the events the
reference lists.

### The switch-over runbook

Done once (PRD #161): its seven steps, checks and rollbacks are kept as history in
[The switch-over runbook](dev-environment-explained.md#the-switch-over-runbook).

### The AI reviewer

[ADR 0033](adr/0033-review-pull-requests-with-an-ai-reviewer-that-only-comments-or-requests-changes.md)
(PRD #161 milestone 4); how it works: [The AI reviewer](dev-environment-explained.md#the-ai-reviewer); its
facts: [The AI reviewer](dev-environment-reference.md#the-ai-reviewer). **Never set `ANTHROPIC_API_KEY`**
for it, as a secret, a variable or anywhere else.

**The co-author trailers check** ([reference](contributing/checks.md#co-author-trailers-base)). To check a
branch's trailers by hand with `main`'s check, in a clean clone, with `<n>` the pull request's
number. Fetching does not move the working tree, so `git switch --detach origin/main` makes the
`test/lint` that runs `origin/main`'s, never a stale local `main`'s (with local changes, run the same
lines in `git worktree add --detach <tmp> origin/main` instead). `git rev-parse` must print the same SHA
twice (FAIL: two SHAs; stop). Then the test (PASS: `ok`, and the log line
`read <k> commits of origin/main..FETCH_HEAD` names the pull request's commit count,
`gh pr view <n> --json commits --jq '.commits | length'`; FAIL: `FAIL`, or another count):

```bash
git fetch origin main
git fetch origin "pull/<n>/head"
git switch --detach origin/main
git rev-parse HEAD origin/main
SHIFT2EU_COAUTHOR_RANGE=origin/main..FETCH_HEAD SHIFT2EU_COAUTHOR_CHECK=require \
  go test -count=1 -v -run '^TestBranchCoAuthorTrailers$' ./test/lint/
```

**Before every merge,** check that the passing **Co-author trailers (base)** came from
`main`'s workflow: the required check matches only the check run's name and the GitHub Actions app,
never the workflow file or the base branch ([the known limits](contributing/checks.md#known-limits)). With
`<head sha>` the pull request's head commit and `<n>` its number:

1. The check runs. `filter=all` lists every run of the name (the default, `latest`, hides earlier
   ones), `--paginate` every page (a page holds 30). `cancelled` rows are legitimate:
   `cancel-in-progress` cancels a run when a push or a title edit (`edited`) starts the next one.
   PASS: at least one row is `success`, every row is `success` or `cancelled`, and every row's app is
   `15368`. FAIL: no `success` row, any other conclusion, a row not yet `completed`, or another app id.
2. For every row, cancelled ones included, its run, `<run id>` the number after `/runs/` in its
   `details_url`. PASS:
   `["pull_request_target",".github/workflows/coauthor-trailers.yml","<head sha>",["main"]]`. The last
   list is the pull requests open with that head now, never the base the run had: it is `[]` for a
   fork's pull request, or one that is closed or merged, or whose head branch is gone, and the lists of
   items 3 and 4 then decide. FAIL: another event, path or head SHA, or any base other than `main`.
3. The pull requests with that head, once through search and once through the commit's pulls endpoint.
   Only search (`--state all`) catches a closed, unmerged side pull request into another branch: the
   pulls endpoint finds open and merged ones only. The pulls endpoint is not search, which is eventually
   consistent and can miss a new pull request. PASS: every pull request in both lists has base `main`.
   FAIL: any other base in either list, such as a second pull request with that head into another
   branch.
4. The pull request's own retargets, from its timeline (GitHub's record). PASS: no output. FAIL: any
   row: then treat every check run on the head as suspect, push a new head commit and rerun items 1 to 4
   on it. This catches what items 1 to 3 cannot: retargeted to a branch `x` whose
   `coauthor-trailers.yml` runs `exit 0` (a success row), back to `main`, and `x`'s run re-run so that
   `cancel-in-progress` cancels `main`'s, leaving success and cancelled rows and `main` as the only base
   anywhere.

```bash
gh api --paginate 'repos/timothymamo/shift2eu/commits/<head sha>/check-runs?check_name=Co-author%20trailers%20(base)&filter=all' \
  --jq '.check_runs[] | [.id,.app.id,.status,.conclusion,.completed_at,.details_url] | @tsv'
gh api repos/timothymamo/shift2eu/actions/runs/<run id> \
  --jq '[.event,.path,.head_sha,[.pull_requests[].base.ref]]'
gh pr list --search <head sha> --state all --json number,baseRefName
gh api --paginate repos/timothymamo/shift2eu/commits/<head sha>/pulls --jq '.[]|[.number,.base.ref]|@tsv'
gh api --paginate repos/timothymamo/shift2eu/issues/<n>/timeline --jq '.[]|select(.event=="base_ref_changed")'
```

**1. Create the reviewer App.** On GitHub, Settings → Developer settings → GitHub Apps → New GitHub App:

- Name: anything, for example `shift2eu-reviewer`; its slug makes the reviewer's login
  `<slug>[bot]`. Homepage URL: the repository's URL.
- Webhook: untick **Active**. The App receives no events; the workflow calls it.
- Repository permissions, exactly [the reference's three](dev-environment-reference.md#the-reviewer-app),
  everything else **No access**; no organization or account permission, no event subscription.
- Where can this GitHub App be installed: **Only on this account**.

Create it, then on its page **Generate a private key** (a `.pem` file downloads) and note its **Client
ID** (General, About). Install it (Install App) on **Only select repositories**: `shift2eu` alone.

```bash
# GitHub, the installation's settings page: by hand
# PASS: "Only select repositories" with only this one, and exactly the three permissions above
```

*Roll back:* uninstall and delete the App.

**2. Create the `ai-review` environment.** Settings → Environments → New environment, `ai-review`:

- Deployment branches and tags: **Selected branches and tags**, one rule, branch `main`. This is what
  keeps the keys from any workflow but `main`'s.
- Required reviewers: **none** ([why](dev-environment-explained.md#the-ai-reviewer)).

```bash
# Mac, as yourself with an admin token, only if you skip the page (instead of it):
gh api --method PUT repos/timothymamo/shift2eu/environments/ai-review \
  -F 'deployment_branch_policy[protected_branches]=false' \
  -F 'deployment_branch_policy[custom_branch_policies]=true'
gh api --method POST repos/timothymamo/shift2eu/environments/ai-review/deployment-branch-policies \
  -f name=main -f type=branch
```

```bash
# Mac, as yourself with an admin token
gh api repos/timothymamo/shift2eu/environments/ai-review/deployment-branch-policies --jq '.branch_policies[] | .type + " " + .name'
# PASS: only branch main
```

*Roll back:* delete the environment.

**3. Store its secrets and its variable**: the secrets in the environment only, never at repository level;
the variable `AI_REVIEW_REQUEST_CHANGES` at repository level
([the table](dev-environment-reference.md#the-ai-reviewer)).

Make the subscription token **on your own machine, never in the VM**: `claude setup-token`, signed in
with the Claude account whose subscription the reviews should use. Paste it straight into the prompt of
`gh secret set` (without `--body` it prompts, so the value stays out of your shell history); do not save
it in a file or a note. Set no `ANTHROPIC_API_KEY`, here or at repository level.

```bash
# your own machine, never the VM
gh secret set AI_REVIEWER_APP_CLIENT_ID --env ai-review --repo timothymamo/shift2eu
gh secret set AI_REVIEWER_APP_PRIVATE_KEY --env ai-review --repo timothymamo/shift2eu < ~/Downloads/<app>.<date>.private-key.pem
gh secret set CLAUDE_CODE_OAUTH_TOKEN --env ai-review --repo timothymamo/shift2eu
gh variable set AI_REVIEW_REQUEST_CHANGES --repo timothymamo/shift2eu --body false
gh api repos/timothymamo/shift2eu/environments/ai-review/secrets --jq '.secrets[].name'
# PASS: exactly AI_REVIEWER_APP_CLIENT_ID, AI_REVIEWER_APP_PRIVATE_KEY and CLAUDE_CODE_OAUTH_TOKEN
gh api repos/timothymamo/shift2eu/actions/secrets --jq '.secrets[].name'
# PASS: none of the three secrets' names and no ANTHROPIC_API_KEY (the release-tag skill checks the same before every release)
gh api repos/timothymamo/shift2eu/actions/variables --jq '.variables[] | "\(.name)=\(.value)"'
# PASS: AI_REVIEW_REQUEST_CHANGES is true or false (any letter case) or not set (unset means comments only); none of the three secrets' names and no ANTHROPIC_API_KEY among the names
```

GitHub now holds the only copy the workflow needs, and a new key can always be generated:

```bash
# Mac (admin), then: your own machine, the one the browser saved the key to, once the secrets are set
rm ~/Downloads/<app>.<date>.private-key.pem
# FAIL "rm: ...: No such file or directory": run it on the machine the browser saved the key to, with the file's real name
ls ~/Downloads/<app>.<date>.private-key.pem         # PASS: No such file or directory
ls ~/Downloads ~/.Trash | grep private-key   # PASS: nothing
# FAIL "ls: ...: Operation not permitted": the Trash was not read; give the terminal Full Disk Access or look in the Trash in the Finder
# FAIL any other private-key file: delete it too
tmutil listlocalsnapshots /                         # PASS: no snapshot taken since the download
# FAIL a snapshot since the download: sudo tmutil deletelocalsnapshots <date> for each, then sudo -k
tmutil destinationinfo   # PASS: "No destinations configured", or a destination listed
tmutil latestbackup   # PASS: a time before the download, or no backup destination
# FAIL an error or no output while a destination is listed: connect it and run it again, or read "Latest backup" in System Settings > General > Time Machine
# FAIL a Time Machine backup ran since the download: rotate the key (generate another on the App's page, set the secret again, delete the old key there)
```

*Roll back:* delete the secrets and the variable.

On the next pull request the `review / AI review` check runs; a skipped check means a draft or a fork; a
failed one prints its reason as an error annotation (`AI review failed`).

**Renewing the subscription token.** A `claude setup-token` token lasts about a year. When it expires
(or you revoke it), every `review / AI review` check fails with an authentication error in its `AI review failed`
annotation. Run `claude setup-token` again on your own machine and set the secret again with the same
`gh secret set CLAUDE_CODE_OAUTH_TOKEN --env ai-review --repo timothymamo/shift2eu`; the next push, or a
re-run of the failed check, reviews again. Note the renewal date in your calendar when you make one. When
the subscription's usage limit is reached, a later push, or a re-run of the check once the limit has
reset, reviews the pull request again.

**Turning change requests on.** After reading its first weeks of comments, set the variable to `true`:
`gh variable set AI_REVIEW_REQUEST_CHANGES --repo timothymamo/shift2eu --body true`. You can always dismiss
its change request yourself. Set the variable back to `false` to go back to comments.

**Rolling back.** Disable the workflow (Actions → AI review → Disable workflow, or
`gh workflow disable ai-review.yml --repo timothymamo/shift2eu`). It is never a required check, so
nothing waits for it. To remove it for good, delete the environment and uninstall the App too.

#### Switching to a narrower trigger

To review a pull request only when it is opened, reopened or marked ready, and again when you ask
([the trade-offs](dev-environment-explained.md#the-ai-reviewer)):

- In `.github/workflows/ai-review.yml`, set `types: [opened, reopened, ready_for_review, labeled]`
  (drop `synchronize`). The job's guard and steps are agent-ci's called workflow's:
  requiring the `ai-review` label for a `labeled` event, and removing the label after the run so adding
  it again asks for another review, take a change there (`timothymamo/agent-ci`), then a Renovate bump
  of the pin here.
- Create the label once: `gh label create ai-review --repo timothymamo/shift2eu --description "Ask the AI reviewer for a review"`.
- `test/lint/aireviewworkflow_test.go` pins the caller's triggers and keys: change it in the same pull request.

### The scheduled security audit

PRD #175 ([`prds/done/175-scheduled-security-audit.md`](../prds/done/175-scheduled-security-audit.md)),
[ADR 0040](adr/0040-audit-the-repository-and-the-latest-release-on-a-schedule.md); what it is and its
environment: [The scheduled audit's environment](dev-environment-reference.md#the-scheduled-audits-environment).
The steps below are yours alone: an agent cannot do them. Each is safe to stop at; the workflow is rolled
back by disabling it. The workflow's summary lines ("see runbook step 11", "see runbook step 10") point at
the steps of this section, by number, and each step links the lines it explains. Steps 5 and 7 were done
once and are history; the [set-up's record](dev-environment-explained.md#the-scheduled-security-audits-set-up)
holds their state.

All commands run on the admin machine, logged in to `gh` as yourself with an admin token, unless the block
says otherwise. Stop at the first `PASS` that does not hold. `<your login>` is your GitHub login
(`gh api user --jq .login`), so only your own dispatched runs are read.

The subscription token (step 2): created `<date>`, expires `<date>` (`claude setup-token` shows the term).
Fill both in when you make or renew it.

#### 1. Create the audit App

Create `shift2eu-audit`, install it on this repository only, with exactly the grants
[The audit App](dev-environment-reference.md#the-audit-app-and-the-secrets-reader-app) lists, no webhook,
and no other repository. Make its private key on the App's page and keep it for step 2. Grant the App
nothing more than the check below names; step 9 re-checks the grants and the installation's scope on every
run.

```bash
# GitHub, the installation's settings page: by hand
# PASS: "Only select repositories" with only this one
# GitHub, the App's settings page, Permissions & events: by hand
# PASS: Contents, Pull requests, Issues and Repository security advisories write, Metadata read, and nothing else
```

Then create **the secrets reader App** (issue #1000), with its grants as the same reference lists them,
installed on this repository only. Make its private key and keep it for step 2. Until you create it, every
run records the names it reads as "not run (read refused)".

```bash
# GitHub, the installation's settings page: by hand
# PASS: "Only select repositories" with only this one
# GitHub, the App's settings page, Permissions & events: by hand
# PASS: Secrets read, Environments read, Metadata read, and nothing else
```

#### 2. Create the `security-audit` environment

Deployment branches `main` only, no required reviewers. Make **two key pairs** with `age-keygen -pq=false`
on your own machine, the model key and the publish key, and a random **fingerprint key** of at least 32
bytes (for example `openssl rand -hex 32`). Add the variables and the secrets
[the environment's table](dev-environment-reference.md#the-scheduled-audits-environment) lists, the secrets
reader App's client ID and key among them (issue #1000): until both are there, the checks below list the
names without them. Record the token's dates above. Delete the three private key files (the model key, the
publish key and the secrets reader App's key) from the machine once stored, and keep no copy of the
fingerprint key.

```bash
# Mac (admin), as yourself
gh api repos/timothymamo/shift2eu/environments/security-audit/deployment-branch-policies --jq '.branch_policies[] | .type + " " + .name'
# PASS: only branch main
gh api repos/timothymamo/shift2eu/environments/security-audit --jq '.deployment_branch_policy | [.custom_branch_policies, .protected_branches] | tojson'
# PASS: [true,false]; FAIL: anything else ([null,null]: no policy, so any branch may deploy)
gh api repos/timothymamo/shift2eu/environments/security-audit --jq '.protection_rules | map(.type) | tojson'
# PASS: no required_reviewers entry
gh api repos/timothymamo/shift2eu/environments/security-audit/secrets --jq '[.secrets[].name] | sort | tojson'
# PASS: ["AUDIT_APP_PRIVATE_KEY","AUDIT_FINGERPRINT_KEY","AUDIT_MODEL_PRIVATE_KEY","AUDIT_PUBLISH_PRIVATE_KEY","AUDIT_SECRETS_READER_PRIVATE_KEY","CLAUDE_CODE_OAUTH_TOKEN"]
#   (before the secrets reader App's key is stored, the same list without AUDIT_SECRETS_READER_PRIVATE_KEY)
gh api repos/timothymamo/shift2eu/environments/security-audit/variables --jq '[.variables[].name] | sort | tojson'
# PASS: ["AUDIT_APP_CLIENT_ID","AUDIT_MODEL_PUBLIC_KEY","AUDIT_PUBLISH_PUBLIC_KEY","AUDIT_SECRETS_READER_CLIENT_ID"]
#   (before the secrets reader App's client ID is stored, the same list without AUDIT_SECRETS_READER_CLIENT_ID)
gh api --paginate repos/timothymamo/shift2eu/actions/secrets --jq '.secrets[].name' | grep -E '^AUDIT_|^CLAUDE_CODE_OAUTH_TOKEN$'
gh api --paginate repos/timothymamo/shift2eu/actions/variables --jq '.variables[].name' | grep -E '^AUDIT_|^CLAUDE_CODE_OAUTH_TOKEN$'
# PASS: no output (repository level holds none of the five secrets and three variables)
# FAIL: a name listed, or an error line from gh (a failed fetch prints its error, never a name)
ls <the model key's private file> <the publish key's private file> <the secrets reader App's private key file>
# PASS: No such file or directory (all three)
```

#### 3. Create the `security` label, and confirm advisory creation

Mint an installation token by hand: sign a short-lived JWT with the App's private key file (`openssl`) and
exchange it with `POST /app/installations/<id>/access_tokens` (a one-off workflow would itself have to be
merged to `main` to reach the environment). With that token,
`POST /repos/timothymamo/shift2eu/security-advisories` creates a draft advisory, a `PATCH` with
`state: draft` updates it, then close it. Then delete the App's private key file from the machine (it
lives only in the environment secret); the installation token expires within an hour. Steps 11's exit 5 and
exit 8 send you back to this check.

```bash
# Mac (admin), as yourself
gh label list --repo timothymamo/shift2eu --search security --json name --jq '.[].name'
# PASS: security
gh api 'repos/timothymamo/shift2eu/security-advisories?state=closed' --jq '.[] | [.ghsa_id, .state, .created_at, .updated_at, .summary] | @tsv'
# PASS: the test draft, closed, its updated_at later than its created_at
ls <the App's private key file>
# PASS: No such file or directory

# The listing's array fields, with the test draft present (open or closed, it stays listed): GitHub's
# REST schema declares these four nullable, and the publish program's listing fails closed (exit 8) on a
# null or missing one, which would stop every run once any advisory exists
gh api --paginate 'repos/timothymamo/shift2eu/security-advisories' --jq '.[] | [.credits, .credits_detailed, .collaborating_users, .collaborating_teams] | map(type)'
# PASS: only "array" entries
# FAIL "null": stop and file an issue before the schedule runs; whether the decoder changes is your decision
```

#### 4. Create the `security-audit/**` branch ruleset

`Audit report branches`, as [Rulesets](dev-environment-reference.md#rulesets) describes it. An admin who must
write there (a failed run's branch in step 11) first adds the **Repository admin** role (`RepositoryRole`,
actor_id 5, mode `always`) as a temporary bypass actor, removes it afterwards, and re-runs this step's
bypass check. The list endpoint returns no bypass actors, so the check reads the ruleset itself:

```bash
# Mac (admin), as yourself: the id of the Audit report branches ruleset, the <audit branches id>
gh api repos/timothymamo/shift2eu/rulesets --jq '.[] | [.id, .name, .target, .enforcement] | @tsv'
# PASS: a row Audit report branches  branch  active; FAIL: no such row, or not active

# Bypass check of this step: the audit App only, mode always
gh api repos/timothymamo/shift2eu/rulesets/<audit branches id> --jq '[.bypass_actors[] | [.actor_type, .actor_id, .bypass_mode]] | tojson'
# PASS: [["Integration",5875190,"always"]]
# FAIL: any other actor, or another mode (in pull_request mode the publish job
# could not push its report branch directly)
```

#### 5. Create the audit-paths ruleset on `main`, and the branch ruleset for every other branch

Done once: the rulesets are in [Rulesets](dev-environment-reference.md#rulesets), and the step, with its
checks and trial PRs, in [its record](dev-environment-explained.md#the-scheduled-security-audits-set-up).

#### 6. Check the other rulesets and the Apps

The audit App is in no bypass list of `Protect main`, the audit-paths ruleset or the tag rulesets, and
`Protect main` still requires the code owner's approval. No App installed on the repository other than the
release flow's holds Actions write; if one does, remove it from that App. Repeat the App check whenever an
App is installed or its permissions change.

```bash
# Mac (admin), as yourself: every ruleset's bypass actors (Protect main, audit-paths, tag rulesets)
gh api repos/timothymamo/shift2eu/rulesets --jq '.[] | [.id, .name] | @tsv'
gh api repos/timothymamo/shift2eu/rulesets/<each id> --jq '[.name, ([.bypass_actors[].actor_id] | tojson)] | @tsv'
# PASS: 5875190 (the audit App) appears only in Audit report branches
gh api repos/timothymamo/shift2eu/rulesets/<Protect main id> --jq '.rules[] | select(.type == "pull_request") | .parameters.require_code_owner_review'
# PASS: true
# GitHub, Settings, GitHub Apps: by hand, open each installed App's permissions
# PASS: Actions write for the release flow's App alone
```

#### 7. Merge milestone 2

Done once: the audit went live with milestone 2's last pull request; the step and its checks are in
[its record](dev-environment-explained.md#the-scheduled-security-audits-set-up).

#### 8. Start the first run

Start a `workflow_dispatch` run on `main`, read its report PR and advisories, then merge the report. On
the first run, and the first after a change such as a new runner image, read the report's Coverage and
Limits against ADR 0040's "To be checked on the first run" lists: every check but `scorecard-admin` should
read "run" or "findings". What each Limits line means: [Step 8: the Limits lines](dev-environment-reference.md#step-8-the-limits-lines).

```bash
# Mac (admin), as yourself: the newest dispatched run before the dispatch, the <previous id>, then the dispatch
gh run list --repo timothymamo/shift2eu --workflow scheduled-security-audit.yml --event workflow_dispatch --user <your login> --limit 1 --json databaseId --jq '.[].databaseId'
# PASS: one ID, the <previous id>, or no output (no dispatched run yet); FAIL: an error
gh workflow run scheduled-security-audit.yml --repo timothymamo/shift2eu --ref main
# PASS: the workflow_dispatch event created; FAIL: an error

# The run: the dispatch is asynchronous, so the newest run may still be the previous one
gh run list --repo timothymamo/shift2eu --workflow scheduled-security-audit.yml --event workflow_dispatch --user <your login> --limit 1 --json databaseId --jq '.[].databaseId'
# PASS: an ID other than the <previous id>: the <run_id>
# FAIL: the <previous id> or no output: the run is not listed yet; wait a few seconds and list again
gh run watch <run_id> --repo timothymamo/shift2eu --exit-status > /dev/null && echo succeeded
# PASS, once it finishes: succeeded; FAIL: no "succeeded" line (the run failed: step 11)
gh pr list --repo timothymamo/shift2eu --author app/shift2eu-audit --json number,headRefName --jq '.[] | select(.headRefName | endswith("-<run_id>")) | [.number, .headRefName] | @tsv'
# PASS: one row, head branch security-audit/<date>-<run_id> (other runs' report PRs may be open too)
# FAIL: no row (the run opened no report PR)
gh api repos/timothymamo/shift2eu/actions/runs/<run_id>/artifacts --jq '[.artifacts[].name] | sort | tojson'
# PASS: ["checks-publish","checks-result","model-result"]
# GitHub, the run's page: by hand
# PASS: the publish job's log and summary show only the public total and the private-findings flag,
#   the other jobs' only "finished"; the three artifacts are ciphertext (never download them to read);
#   the sandbox preflight's step reports the control and all seven probes held: probes 1 to 6 and
#   probe 7's three negative calls (ls, the compound wrapper call, plain git) refused, and probe 7's
#   positive wrapper call run, showing the nonce (it runs on every run; this step only reads its result)
```

To **run an audit outside the schedule**, start a `workflow_dispatch` run on `main` the same way, at any
time, with no inputs; its report PR opens like a scheduled run's. Never use Update branch or push to the
App's branch.

#### Handling the App's draft advisories

Every run. Close an advisory between scheduled runs, never while a run is in progress. Put notes in the
advisory's comments, never in its summary or description, which a run rewrites, or in its credits once it
is no longer the App's to update; a reworded summary makes the next run create a new draft. Keep pasted
example tokens out of a draft's description ([what happens](dev-environment-reference.md#the-publish-jobs-summary-line),
exit 4).

```bash
# Mac (admin), as yourself, before you close or edit a draft
gh run list --repo timothymamo/shift2eu --workflow scheduled-security-audit.yml --status in_progress --json databaseId --jq length
# PASS: 0 (no run in progress); FAIL: wait for it to finish
```

#### 9. Keep the schedule alive

From milestone 3. The `release-tag` and `dispatch` skills run the
staleness check, `go run ./ci/auditpublish staleness` (ADR 0040, amendment 2026-12-11), and send you its
one line when it fails: the workflow is not active, the read of its state was empty (named as an empty
read), main's file has no schedule trigger, the latest scheduled run that was not cancelled is more than
38 days old (with none, the commit that added the schedule is, and a shallow clone fails), such a date
is more than a day in the future (named beside the time the check ran at), or an input could not be read
(`audit schedule unknown`): one gh or git could not write, or a state that is no single API word. Run it
yourself the same way,
read-only, from a full clone on `main`:

```bash
# Mac (admin) or the VM, read-only
git fetch origin main
F=.github/workflows/scheduled-security-audit.yml
R=repos/timothymamo/shift2eu/actions/workflows/scheduled-security-audit.yml
go run ./ci/auditpublish staleness \
  -workflow <(git show origin/main:$F) \
  -state <(gh api $R --jq .state) \
  -runs <(gh api "$R/runs?event=schedule&per_page=100") \
  -added <(git log --format=%cI -S'schedule:' origin/main -- $F) \
  -shallow <(git rev-parse --is-shallow-repository)
# PASS: audit schedule alive (exit 0); FAIL: any other line (exit 1); a command line the program cannot use exits 9
```

When it fails, look at the workflow's state and runs; if GitHub disabled the schedule after 60 days
without repository activity, re-enable it and start one `workflow_dispatch` run.

```bash
# Mac (admin), as yourself: the action, only when the check below shows the workflow disabled
gh workflow enable scheduled-security-audit.yml --repo timothymamo/shift2eu
# PASS: no error
```

```bash
# Mac (admin), as yourself: the check, read-only
gh api repos/timothymamo/shift2eu/actions/workflows/scheduled-security-audit.yml --jq .state
# PASS: active; FAIL: disabled_inactivity or disabled_manually (run the action above)
# PASS, later: the next scheduled run appears at the next date the cron names (ADR 0040 records it)
```

On every run, also re-check the audit App's bound: the publish job's token asks for exactly the four write
permissions, and the App's installation grants stay the outer bound of what it can be given; a repository
added to the App's installation would still not reach it (the mint names this repository alone). Step 1
checked them once; these lines check them each time. A FAIL is a finding: stop the schedule
(`gh workflow disable scheduled-security-audit.yml --repo timothymamo/shift2eu`) until the App is back to
step 1's settings. The installation line compares the installation's permissions with the expected five,
which are exactly what the token inherits, so no check of the App itself is needed (the App's own page
answers 404 to your login, issue #636, as the `release-tag` skill records for the two release Apps).

```bash
# Mac (admin), as yourself, read-only
# The installation: its permissions and repository selection, the <installation id>
gh api /user/installations --paginate --jq '.installations[] | select(.app_slug == "shift2eu-audit") | [.id, .repository_selection, (.permissions == {"contents":"write","issues":"write","metadata":"read","pull_requests":"write","repository_advisories":"write"})] | @tsv'
# PASS: one row, <installation id>  selected  true
# FAIL: no row, more than one, "all" (every repository of the account), or false (the installation's
#   permissions differ from the App's: an update not yet accepted, or one changed)
# The installation's repositories
gh api /user/installations/<installation id>/repositories --paginate --jq '.repositories[].full_name'
# PASS: exactly one line, timothymamo/shift2eu; FAIL: any other or further line
```

The secrets reader App (step 1, issue #1000) gets the same check: its token asks for exactly Secrets read and
Environments read, but the App's installation is still what any leaked key could mint a full token of.

```bash
# Mac (admin), as yourself, read-only (the App's name as you created it in step 1)
gh api /user/installations --paginate --jq '.installations[] | select(.app_slug == "shift2eu-audit-secrets") | [.id, .repository_selection, (.permissions == {"environments":"read","metadata":"read","secrets":"read"})] | @tsv'
# PASS: one row, <reader installation id>  selected  true; or no row before you create it (step 1)
# FAIL: more than one row, "all", or false
gh api /user/installations/<reader installation id>/repositories --paginate --jq '.repositories[].full_name'
# PASS: exactly one line, timothymamo/shift2eu; FAIL: any other or further line
```

#### 10. Renew and rotate

The error lines that point here, each with what it means and what to do:
[Step 10: the error lines](dev-environment-reference.md#step-10-the-error-lines).

Renew the Claude token before it expires (PRD #175, The subscription token): run `claude setup-token`
again on your own machine, replace the environment secret, revoke the old token where the Claude account
allows it, update the dates above. Rotate the App's key, the model key or the publish key if any may have
leaked (the App's key: generate a new one on the App's page, set the secret, then delete every older key
there; a key pair: make it as step 2 does, both halves together), and rotate any secret a private finding
says is in the git history, once you have checked that it is real. Rotate the token at once if it may have
leaked.

```bash
# Mac (admin), as yourself: the action, one line per rotated secret. A value is read from the hidden
# prompt or from the file on stdin, never echoed and never on the command line
# The Claude token: paste it at the prompt
gh secret set CLAUDE_CODE_OAUTH_TOKEN --env security-audit --repo timothymamo/shift2eu
# The App's key: generate a new one on the App's page (shift2eu-audit), Private keys; the new key file on stdin
gh secret set AUDIT_APP_PRIVATE_KEY --env security-audit --repo timothymamo/shift2eu < <the App's new key file>
# The model key pair: both halves together
gh secret set AUDIT_MODEL_PRIVATE_KEY --env security-audit --repo timothymamo/shift2eu < <the model key's new private file>
gh variable set AUDIT_MODEL_PUBLIC_KEY --env security-audit --repo timothymamo/shift2eu < <the model key's new public file>
# The publish key pair: both halves together
gh secret set AUDIT_PUBLISH_PRIVATE_KEY --env security-audit --repo timothymamo/shift2eu < <the publish key's new private file>
gh variable set AUDIT_PUBLISH_PUBLIC_KEY --env security-audit --repo timothymamo/shift2eu < <the publish key's new public file>
# PASS: each line reports the secret or variable set; FAIL: an error
# The App's key, once its secret is set: delete every older key on the App's page; a leaked one keeps minting tokens
# GitHub, the App's page (shift2eu-audit), Private keys: by hand
# PASS: one key, the new one; FAIL: an older key still listed
# If the test run below fails on the App token, generate another key; never restore the deleted one
ls <the App's new key file> <the model key's new private file> <the publish key's new private file>
# PASS: No such file or directory (each one you stored, once you have deleted it)
```

The check, read-only, after any renewal or rotation: the environment's secret and variable names are
exactly step 2's lists, and a test run, started and watched as in step 8, succeeds (then step 8's
checks). If it fails, an authentication error in the model job means the token is wrong or revoked, and
a decryption error that a key pair's halves do not match.

#### 11. Recover a failed run

The error lines that point here, each with what it means and what to do first:
[Step 11: the error lines](dev-environment-reference.md#step-11-the-error-lines).

Start a **new `workflow_dispatch` run** on `main`: the workflow skips every job of a re-run of any run
("re-run failed jobs" included). If the publish job created `security-audit/<date>-<run_id>` but failed
before opening the PR, that branch blocks nothing; delete it to keep things tidy, through step 4's
temporary bypass (only the audit App may delete it otherwise):

```bash
# Mac (admin), in your own clone, as yourself: the temporary bypass is the admin role, and a DELETE with
# the agents App credentials is refused for another reason than the FAIL line below names
gh auth status
# PASS: your account is the active one; FAIL: the agents App or another account

# In Settings, Rules, Rulesets, Audit report branches: add the bypass actor Repository admin,
# mode Always allow, and save. Then re-run step 4 bypass check:
gh api repos/timothymamo/shift2eu/rulesets/<audit branches id> --jq '[.bypass_actors[] | [.actor_type, .actor_id, .bypass_mode]] | tojson'
# PASS: exactly ["Integration",5875190,"always"] and ["RepositoryRole",5,"always"], in any order
# FAIL: no RepositoryRole entry, any other actor, or a mode other than always

# Delete the failed run branch
gh api -X DELETE 'repos/timothymamo/shift2eu/git/refs/heads/security-audit/<date>-<run_id>'
# PASS: no output; FAIL: an error (the bypass actor is missing, or the name is wrong)
git ls-remote origin 'refs/heads/security-audit/<date>-<run_id>'
# PASS: no output; FAIL: the branch still exists

# Remove the Repository admin bypass actor from Audit report branches again, and save.
# Then re-run step 4 bypass check:
gh api repos/timothymamo/shift2eu/rulesets/<audit branches id> --jq '[.bypass_actors[] | [.actor_type, .actor_id, .bypass_mode]] | tojson'
# PASS: [["Integration",5875190,"always"]], the audit App only
# FAIL: any other actor, the admin role included, or another mode
```

Then start the new run and watch it as step 8 does (its `<previous id>` is the failed run's): PASS, it
succeeds and opens the report PR (step 8's checks); FAIL, read the publish job's summary line
([step 11's error lines](dev-environment-reference.md#the-publish-jobs-summary-line)).

## Agent permissions

The modes and rules: [Agent permissions](agent-permissions.md).

- **After merging a change to `.pi/extensions/deny-env-printing.ts` or `.pi/deny-env-printing.json`**,
  carry the merged files into agents-host's copies and run `make vm-pi-tester` in the project's host
  folder, `~/agents/shift2eu/host` (or rebuild the VM), so the tester starts with them. Agents never do
  either step.
- **After changing the tester, reviewer or releaser command** in `.dot-agent-deck.toml`, approve it in the
  deck (`dot-agent-deck trust approve`). To see a changed command work, dispatch one unit and check that
  its reviewer pane runs pi (its stderr has no `pi-tester:` refusal line and the pane shows pi's banner
  with `deepseek-flash`) and its releaser pane runs Claude Code on Haiku.
- **After a rebuild**, check that a tester or reviewer pane's start shows no `fd not found. Downloading...`
  line and that `~/.pi/agent/bin/fd` does not exist; remove a copy pi downloaded earlier by hand
  (`rm -f ~/.pi/agent/bin/fd ~/.pi/agent/bin/rg`).
- **Read the refusal log** `~/.local/state/claude-code/permission-denied.jsonl` in the VM after a few PRs:
  a routine command refused again and again needs an allow rule, and a destination refused again and
  again needs an `autoMode.environment` entry. Add either to agents-host's template, not only to the VM.
- **On a VM set up before #132**, remove the old `Bash(git -C ...)` rules from `~/.claude/settings.json`
  by hand: agents-host's merge only adds rules.
- **A pane that stops with `pi-tester: ... pi is not started`** has a broken or missing refusal, or no
  node: fix what it names, never start pi by hand around it.
- Never run the Claude Code workers with `--dangerously-skip-permissions` on the Mac, and never start the
  deck outside the VM.

## Containers and image verification

The VM verifies, runs and builds the shift2eu image as the VM user, with no root daemon
([the tools](dev-environment-reference.md#container-tools)). Check the rootless services, then run the
[Verify the image](guide/verify-releases.md#verify-the-image) commands in their VM form:

```bash
# VM
systemctl --user status containerd buildkit
nerdctl info                                  # answers from the VM user's own containerd
make image PLATFORMS=linux/amd64,linux/arm64  # builds both platforms with nerdctl
```

To let a container read your `0600` inventory, run it with `--user 0:0` rather than the
`--user "$(id -u):$(id -g)"` of [Run with Docker](guide/docker.md#mounts-users-and-reports). Do not run
`nerdctl login` in the VM. On `shellcheck is not installed: report it to the maintainer`, or any other
missing tool, report it: the maintainer adds it through agents-host.
