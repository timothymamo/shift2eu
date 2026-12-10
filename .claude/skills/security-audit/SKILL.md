---
name: security-audit
description: Security audit of shift2eu changes - credential handling, secrets in diffs, input handling and injection, dependency and CI supply chain. Use when asked to audit a diff, branch, PR or the repository for security issues.
---

# Security audit

The agents that change this repository hold API keys and a GitHub token. The two worst outcomes are
**leaking a credential** and **letting untrusted input or a dependency run code** with that access. Audit
with that in mind.

## Run the tools

Work in the worktree named in the task: run every non-git command from it (`cd <path> && ...`). Run git
as `git -C <path> ...`, never `cd <path> && git ...`. Write the worktree path out in full; do not store it
in a shell variable. After `git -C <path> fetch origin`:

- `make vuln` (known vulnerabilities in code and dependencies, with the pack's scanner)
- `make lint-core` (gitleaks over the history, shellcheck, actionlint) and `make lint` (the pack's linters)
- `git -C <path> diff origin/main...HEAD` of the dependency manifests and lock files, for every new or
  bumped dependency

Signal only what you started (CLAUDE.md rule 10): stop a run of your own only through your agent's tool or by the pid and start time you noted; never a process found by name, never a group yourself.

## Checklist

shift2eu's own checklist items, read-only cloud access, data handling and shift2eu's additions to
Credentials (the provider SDK's credential chain, never written to reports), are in the `PROJECT.md`
beside this file and are part of this checklist.

**Credentials**
- Credentials come only from explicit env vars or a tool's standard credential chain; never from flags that
  end up in shell history; never written to disk, logs, errors or test fixtures.
- No secrets in committed files: check the diff range for keys, tokens and real account identifiers.
- Code, tests and scripts never dump the process environment (`env`, `printenv`, a language's environment API) into
  logs, errors or fixtures: the agents' API keys and tokens are in it.

**Secrets in diffs**
- The diff range adds no key, token, password or connection string, in code, config, fixtures or docs;
  `make lint-core`'s gitleaks run is the floor, not the ceiling.
- Fixtures are sanitised.

**Input handling**
- Untrusted input (config files, input files, API responses) is validated; no path traversal
  in output paths; no shell-outs built from input; HTML output escapes content.
- TLS verification is never disabled; every HTTP client has a timeout.

**Supply chain and CI**
- GitHub Actions are pinned by full commit SHA with a version comment; workflows declare least-privilege
  `permissions`; no `pull_request_target` that checks out PR code; checkouts use
  `persist-credentials: false`.
- New dependencies are maintained, compatibly licensed, and actually needed.
- Pinned versions Renovate cannot detect by itself (such as the versions in `dev/actionlint.sh` and `dev/gitleaks.sh`)
  keep their `# renovate:` comment, so Renovate can patch them. A pin without one silently goes stale.
- For a Renovate PR: read the release notes between the old and new version for security fixes,
  breaking changes and new maintainers or ownership changes, and confirm a changed action SHA
  matches the tag in its comment.

## Report

For each finding: **severity** (critical / high / medium / low), `path:line`, the concrete attack or
failure scenario, and the fix. Include the `make vuln` summary. Say explicitly when a category is clean.

If `.claude/skills/security-audit/PROJECT.md` exists, read it too before you start: it holds this project's own rules for this skill, and they apply with the ones above.
