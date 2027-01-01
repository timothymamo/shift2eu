# PRD #1106: Documentation restructured along Diátaxis, concise and without information loss

**Status:** Complete (milestones 1 to 6 done: PRs #1109 to #1113 and the milestone 6 PR). The in-scope
pages total 102,742 words after milestone 6, below the 103,024 of milestone 1's audit.
**Issue:** #1106

## Problem

shift2eu's documentation for people has grown to about 70,000 words in about 20 pages. The largest are:

| Page | Words |
|---|---|
| `docs/dev-environment.md` | 37,500 |
| `docs/guide/inventory.md` | 19,400 |
| `docs/architecture.md` | 13,800 |
| `docs/site-runbook.md` | 13,700 |

Pages mix kinds of text. Step-by-step instructions sit beside reference tables, the reasoning behind decisions
and dated history ("Done 2026-11-22", "Why: issue #…", run ids). So a reader who wants one thing has to read
through the others. Users, contributors and the maintainer lose time, and facts are hard to find and easy to
get wrong.

## Outcome

Every in-scope page has exactly one Diátaxis type: tutorial, how-to guide, reference or explanation
(https://diataxis.fr/). The `docs/README.md` index groups the pages by that type.

Pages are concise and **lose no information**:
- every fact, step, command, warning and guarded sentence of today's pages is still in the documentation, in
  the page whose type fits it;
- history and reasoning move to explanation pages or to the ADR that already records them, linked from the
  step that needs them.

New sections or pages are created where a type is missing, for example a reference page that collects facts
now spread across how-to steps.

## Scope

| | In scope | Out of scope |
|---|---|---|
| Documentation for people | `README.md`, `SECURITY.md`, `docs/README.md`, `docs/guide/*.md`, `docs/contributing/*.md`, `docs/architecture.md`, `docs/dev-environment.md`, `docs/site-runbook.md`, `docs/security/README.md`, `docs/research/README.md` (the index), `examples/README.md` and `examples/{aws,azure,gcp}/README.md`, `infra/site/README.md`, `testdata/README.md`, `prds/README.md` (the index) | |
| Dated records | Links to them, and content moved into them only where an ADR already records the matter | ADRs, PRDs, audit reports, research notes and `CHANGELOG.md`: not rewritten |
| Agent instructions | Updating the paths, section names and step numbers they cite, if a page moves | `CLAUDE.md`, `.claude/skills/**`, the role prompts in `.dot-agent-deck.toml`: not restructured |
| Site | | **The site's text is not touched** (maintainer, 2026-12-30): `site/**` stays as it is, and so do the pages `make site` renders, the inventory scripts included (constraint 4) |
| Generated or test-only files | | `bin/**`, test fixtures' READMEs under `test/**` and `.github/security-audit/testdata/**` |

No source provider, target provider or taxonomy category is in scope: this PRD changes documentation only.

## Constraints

These come from how the repository uses the docs today.

1. **Step numbers are cited from code.** The scheduled audit's workflow cites runbook steps in its error
   messages more than 700 times ("see runbook step 10", "step 11", and steps 7 and 9 elsewhere). Other skills
   and docs cite other steps.
   - Either keep `docs/dev-environment.md`'s step numbers and anchors, or update every citation in the same
     PR: workflows, Go, tests, skills, CLAUDE.md.
   - Milestone 1 decides which.
2. **Tests pin doc text.** `test/docs` and `test/site` pin sentences: the guarded rules, the verify guide, the
   site runbook, the README and the links.
   - A pinned sentence may move to its new page, and the test follows it in the same PR.
   - It is never dropped or weakened just to make a test pass.
3. **The inventory guide is a source file.**
   - `make inventory-scripts` (`ci/inventoryscripts`, `ci/internal/inventoryguide`) generates
     `docs/guide/inventory/shift2eu-inventory-<source>.sh` from `docs/guide/inventory.md`'s bash blocks.
   - `ci/sitebuild` puts them on the site.
   - Its commands must produce byte-identical scripts unless a change is intended and stated.
4. **The site's text is not touched.**
   - No file under `site/` changes.
   - The pages `make site` renders stay byte-identical, apart from what a release stamps into them.
   - The site uses the docs in three ways:
     - it renders `docs/guide/inventory.md`'s commands into its inventory page, reading sections by name
       through `ci/internal/inventoryguide`;
     - it ships the inventory scripts that `make inventory-scripts` generates;
     - it links to `docs/guide/inventory.md`, `docs/guide/inventory/{aws,azure,gcp}.jq` and
       `docs/guide/verify-releases.md`.
   - **So:**
     - those four paths keep their names;
     - the inventory guide's sections the site reads keep their names and commands;
     - the generated scripts stay byte-identical.
   - **Prose around those commands:** the inventory guide's other prose may still be rewritten, if the
     rendered page and scripts don't change.
   - **Moved pages:** milestone 1 also decides how links from outside the repository are kept for any other
     page that moves. For example, a short stub page at the old path could point to the new one.
5. **No information lost, shown in the PR.** Every rewriting PR carries a table, in its body or a file it
   adds and removes, that maps each section of the old page to its new location.
   - It also gives each page's word count before and after.
   - A reviewer can then check that nothing was dropped.
6. Rule 4 still holds: the work is done in worktrees and PRs, never on main, and `make check` passes.

## Acceptance criteria

- [x] Given `docs/README.md`, when a reader opens it, then every in-scope page is listed once, under its
  Diátaxis type, with a one-line description.
- [x] Given any in-scope page, when it is read, then it states its type in its opening lines. Its content is
  of that type only, and it links to pages of other types instead of repeating them.
- [x] Given each rewriting PR, when it is reviewed, then its mapping table accounts for every section of
  every page it changes. No fact, command or warning is missing from the new pages.
- [x] Given the step numbers and anchors cited from code, when the PRD is complete, then every citation still
  names the step or section that holds what it refers to.
- [x] Given `make check`, `make test-e2e`, `make inventory-scripts` and `make site`, when each milestone's PR
  is merged, then each passes. The generated scripts are unchanged.
- [x] Given `make site` run on `main` before and after each PR, with the same version stamp, when the two
  bundles are compared, then every file is byte-identical, and nothing under `site/` changed.
- [x] Given the in-scope pages as a whole, when the PRD is complete, then their total word count is lower
  than today's. Each page's before and after count is listed in its PR.

## Milestones

Each milestone ships as one PR, in this order.

1. [x] **Audit and target structure (docs only; it rewrites nothing).**
   - **Audit:** classify every in-scope page and section by Diátaxis type. Mark mixed types, duplicates
     across pages and history.
   - **Target structure, which the PR proposes:**
     - the target page list and layout: move pages into type folders or keep their paths, with the link and
       stub plan for constraint 4;
     - the step-number policy for constraint 1;
     - a short template per type.
   - **Approval:** the maintainer approves the structure in that PR; it is recorded in this PRD's decisions.
     If the choice is architectural, an ADR records it too.
2. [x] **User guide.**
   - Pages: `README.md`, `docs/guide/*`, the `examples/` READMEs.
   - Constraints 3 and 4 apply: the inventory guide and the site.
3. [x] **Contributor guide and architecture.**
   - Pages: `docs/contributing/*`, `docs/architecture.md`, `testdata/README.md`, `prds/README.md`.
4. [x] **Development environment.** `docs/dev-environment.md`; constraint 1 applies.
5. [x] **Site and security runbooks.** `docs/site-runbook.md`, `infra/site/README.md`,
   `docs/security/README.md`, `SECURITY.md`.
6. [x] **Index and consistency pass.**
   - `docs/README.md` in its final form, plus the cross-links between the types.
   - A last check of every link, and of every step and section citation.
   - The PR moves this PRD to `prds/done/`.

## Decisions and open questions

**Decided by the maintainer, 2026-12-30:**
- **Scope:** documentation for people. Dated records and agent instructions are out of scope.
- **Shape:** a PRD with one PR per area.
- **Layout:** whether pages move into type folders is decided in milestone 1, with the maintainer's approval.
- **Site:** the site's text is not touched (constraint 4).
- **History:** dated notes, "Why: issue #…" lines and run ids move to explanation pages, or to the ADR that
  already holds them. How-to and reference pages keep only the steps and the facts.

**Open, for milestone 1 to propose:** the layout, the step-number policy, the stub policy for moved pages, and
the per-type templates. Milestone 1 proposed them, and the maintainer approved them (below).

**Approved by the maintainer, 2026-12-30 (milestone 1, PR #1109):**
- **Layout:** pages keep their current paths, and a new page sits beside the page it is split from.
  `docs/README.md` groups the pages by type (milestone 6).
  See [Moved pages](../../docs/contributing/documentation.md#moved-pages).
- **Step numbers:** audit steps 1-11 and site runbook steps R0-R15 stay fixed. A new step takes the next
  number. A retired or moved step keeps its heading, with a pointer.
  See [Step numbers and anchors](../../docs/contributing/documentation.md#step-numbers-and-anchors).
- **Stubs:** a page that has to move after all leaves a stub at its old path, holding its title and one link.
  See [Moved pages](../../docs/contributing/documentation.md#moved-pages).
- **Templates:** each page's summary opens by naming its type, and its sections follow the template for that
  type. See [Templates](../../docs/contributing/documentation.md#templates).
- **Target new pages:** the split in the "Target pages" table is approved. Each milestone's PR settles the
  names. The table is in `docs/contributing/documentation.md` as PR #1109 merged it.
- **History in `docs/dev-environment.md`:** the completed switch-over runbook and audit steps 1-7 move to an
  explanation page wherever no ADR or `prds/done/` PRD holds them, and their step headings stay as pointers.
  If milestone 4 finds a step still needed as a live how-to, for example a rebuild from scratch, its PR flags
  that step to the maintainer. See "Sections of the development environment (milestone 4)" in
  `docs/contributing/documentation.md` as PR #1109 merged it.
- **Pages the PRD missed:** they stay out of scope: `internal/adapter/target/{ovhcloud,scaleway,upcloud}/SOURCES.md`,
  `.github/pull_request_template.md`, `.github/ISSUE_TEMPLATE/feature.md`, `docs/security/audits/TEMPLATE.md`
  and `docs/research/actionlint-alternatives.md`.
  See [The four types](../../docs/contributing/documentation.md#the-four-types).
- **Audit file:** the audit stays in `docs/contributing/documentation.md` under its heading, and milestone 6
  removes it. Milestone 6 removed it; PR #1109 holds it.

**Word count, decided by the maintainer:**
- 2027-01-01: PR #1110 merged at +837 words; each later milestone lowers its pages' total, and
  milestone 6 brings the whole below 103,024 words.
