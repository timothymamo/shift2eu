# Working with agents

An explanation: why `shift2eu` is built by a team of AI agents in an isolated Lima VM, and where the one
human gate sits. To set up the VM and open the deck: [Development environment](../dev-environment.md); the
checks a pull request must pass: [Pull request checks](checks.md).

## The roles

The agents are orchestrated with [dot-agent-deck](https://github.com/vfarcic/dot-agent-deck): an
**orchestrator** that plans from PRDs and delegates to a **tester** (writes failing tests first), a
**coder**, a **reviewer**, a security **auditor** and a **releaser** that opens and verifies pull requests.

The tester runs [pi](https://pi.dev) on DeepSeek V4.1 Flash; every other role runs Claude Code. Tests and
the code they check come from different model families, so one model's blind spots are less likely to end
up in both ([ADR 0003](../adr/0003-pi-with-deepseek-for-the-tester-role.md)). The tester signs its commits
with one trailer, `Co-Authored-By: pi (DeepSeek V4.1 Flash)`, without an email address, so GitHub credits
no account for it (the `go-tdd` skill).

## The human gate and the AI reviewer

The only human gate is the maintainer's approval and merge: `Protect main` requires a code owner's
approval, and `.github/CODEOWNERS` names only the maintainer, so no agent, App or bot can land a change alone
(PRD #161). Nobody pushes to an agent's branch by hand: a push by the maintainer could not be approved (the
last push needs someone else's approval). Ask the agents for the change instead
([the gate](../dev-environment-reference.md#the-gate)).

The AI reviewer's comments and change requests are advice the maintainer weighs, never a substitute for
their review. A GitHub Actions workflow outside the VM, `.github/workflows/ai-review.yml`, calls agent-ci's
reusable workflow (`timothymamo/agent-ci`, at a pinned commit), which reviews every pull request into
`main` with `main`'s `review-change` and `security-audit` skills, as a reviewer App that comments or
requests changes and never approves. It asks Claude through the Claude Code CLI on the maintainer's
subscription with every tool off. Its check is `review / AI review`, never a required one
([ADR 0033](../adr/0033-review-pull-requests-with-an-ai-reviewer-that-only-comments-or-requests-changes.md),
[set-up](../dev-environment.md#the-ai-reviewer)).

## Where the agents run

The agents run inside a [Lima](https://lima-vm.io) VM that sees this repository's workspace (the directory
you clone it into, which holds only the repository and the worktrees dot-agent-deck's dispatcher creates
beside it) and nothing else on your Mac. The VM, the deck and the tooling that creates, provisions and
starts them live in their own repository, agents-host: `~/agents-host` builds the VM and holds the host-side
commands (`make vm-up`, `make deck`, the credentials, run from the project's host folder
`~/agents/shift2eu/host`), and its runbooks say how to set a project up; this repository holds none of it.
Claude Code runs on your Claude subscription, through a token from `claude setup-token`. The agents' GitHub
credential is the agents App's installation token, which a job on the Mac mints and writes into the VM
(PRD #161, ADR 0031). Credentials, and why Lima rather than devbox:
[Development environment](../dev-environment.md).
