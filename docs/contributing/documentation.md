# Writing documentation

Reference for the documentation's own structure: the four Diátaxis types every page for people takes
(<https://diataxis.fr/>), one template per type, the rules that keep cited step numbers and anchors
stable, and the tests that pin page text. [Writing a page](../README.md#writing-a-page) has the format
rules (one title, relative links, CommonMark, the index). PRD #1106 restructures the pages along these
rules, one milestone per area; the audit at the end of this page is its milestone 1 and goes in
milestone 6. The maintainer approved the rules on this page on 2026-12-30, as the PRD's Decisions section
records.

## The four types

| Type | Answers | Holds | Never holds |
|---|---|---|---|
| Tutorial | "Can you show me?" | One guided path, on sample data, that always works | Options, alternatives, reasons beyond one clause |
| How-to guide | "How do I …?" | Numbered steps toward one goal, the checks that say a step worked, what to do when it fails | Background, history, full option lists |
| Reference | "What exactly is …?" | Facts, laid out like the thing they describe: tables, lists, flags, error lines | Steps, opinions, history |
| Explanation | "Why is it so?" | Reasons, trade-offs, alternatives, limits, and the history worth keeping | Steps to follow |

A page has exactly one type and states it in the first sentence of its summary. It links to pages of
the other types instead of repeating them. Dated notes ("Done 2026-11-22", run ids, "until PR #N",
"used to") go to the ADR that already records the matter, or to an explanation page; how-to and
reference pages keep only the steps and the facts.

## Templates

Each template gives the summary's opening line, which names the type, and the section order. Headings
in brackets are optional.

**Tutorial**

```markdown
# <What the reader does>

A tutorial: <what you will have at the end>, on <sample data>, in about <time>. You need <prerequisites>.

## <Step 1, as an action>
## <Step 2, as an action>
## What you did
## Next
```

**How-to guide**

```markdown
# <Verb> <object>

A how-to guide: <the goal>. Why it works this way: [<explanation page>]; every option: [<reference page>].

## Before you start
## <Step 1> … ## <Step n>    (numbered when other files cite them; each ends with its PASS/FAIL check)
[## If it fails]
[## Undo]
```

**Reference**

```markdown
# <The thing described>

Reference: <what it lists, and where it comes from (the code, a schema, a pinned file)>.

## <One section per part of the thing, in the thing's own order: table first, then notes>
```

**Explanation**

```markdown
# <Topic>

An explanation: why <topic> is the way it is. To do it: [<how-to>]; the facts: [<reference>].

## <The problem it solves>
## <How it works>
## <Trade-offs and limits>
[## Alternatives considered]    (link the ADR instead when it holds them)
[## History]                    (dated notes that no ADR holds)
```

## Step numbers and anchors

Step numbers, step headings and section anchors that other files cite are stable identifiers.

- The numbers of `docs/dev-environment.md`'s audit runbook (steps 1 to 11) and of
  `docs/site-runbook.md` (R0 to R15) never change. A new step gets the next free number.
- A step whose content moves to another page keeps its numbered heading, with one line naming the page
  and anchor that now hold the content. That page's heading repeats the step's label ("Step 10: the
  error lines"), so a citation still leads to it.
- A step that is retired keeps its number and heading, with one line saying so and where its record is;
  the number is not reused.
- A heading that other files cite as an anchor or by name keeps its text. When it must change, the same
  PR updates every citation: workflows, Go, tests, skills, CLAUDE.md, other pages.
- Dated records (ADRs, PRDs in `prds/done/`, audit reports, research notes, `CHANGELOG.md`) are never
  rewritten, so a citation in one of them can only be kept working, never updated.

## Moved pages

Pages keep their paths. A new page, made where content of one type moves out of a mixed page, sits
beside the page it came from, in the same folder, and the index lists it under its type. A page that
must move anyway leaves a stub at its old path: its `#` title, then one line linking the new page. The
stub stays listed in the index (`test/docs` fails on an unlisted page under `docs/`) until milestone 6
checks that nothing links it.

These paths never move: `docs/guide/inventory.md`, `docs/guide/inventory/{aws,azure,gcp}.jq` and
`docs/guide/verify-releases.md` (the site links them), `docs/guide/inventory/` and its generated
scripts (the release archives and the site ship them), `README.md` and `SECURITY.md` (GitHub and the
archives read them), `docs/security/README.md` (the audit's reports link it), `docs/dev-environment.md`
and `docs/site-runbook.md` (code and dated records cite them). In `docs/guide/inventory.md` the
headings "Collect from AWS/GCP/Azure", "Build the AWS/GCP/Azure inventory" and "AWS/GCP/Azure
permissions" and their bash blocks stay as they are (`ci/internal/inventoryguide`, `ci/inventoryscripts`,
`ci/sitebuild`, `test/site`).

## Tests that pin page text

A pinned sentence may move to its new page, and its test follows it in the same PR; it is never dropped
or weakened to make a test pass.

| Page | Test | What it pins |
|---|---|---|
| `README.md` | `test/docs/readme_test.go` | A link to `https://www.shift2eu.com`; "first visit" and "strip https"; no `http://` site URL |
| `README.md`, `SECURITY.md` | `test/docs/archive_test.go` (`TestRootPagesLinksStayInTheArchive`) | Every relative link reaches a file the release archives ship |
| `docs/guide/verify-releases.md` | `test/docs/verifyguide_test.go` | Heading "## Verify the site"; site/verify.html's commands and its words ("that is the release to check", "one point in time from one vantage point", "python3 -m http.server" and others); the first-visit advice |
| `docs/guide/verify-releases.md`, `docs/guide/inventory.md` | `test/site/links_test.go` | The paths the site links |
| `docs/guide/inventory.md` | `test/site/inventory_test.go`, `inventory_readonly_test.go`, `inventory_scripts_test.go`; `ci/internal/inventoryguide`, `ci/sitebuild`, `ci/inventoryscripts` tests; `test/e2e/inventory_guide_commands_test.go`; `test/examples/inventoryguidekeys_test.go` | The section headings above, every bash block (read-only, equal to the site page and the generated scripts), the pagination and "optional" paragraphs, single command lines such as `xargs -r -n <n> aws opensearch describe-domains` |
| `docs/guide/try-it.md`, `docs/guide/report.md` | `test/examples/walkthrough_test.go` | Every report excerpt equals a golden file |
| `docs/guide/*.md` | `test/docs/runbookscwjson_test.go`; `test/examples/fixtures_check_test.go` | `scw … -o json` reads through `(.APIKey // .)`; sanitised values only |
| `docs/contributing/agents.md` | `test/lint/aireviewcheckname_test.go` | "review / AI review", never a bare "AI review" |
| `docs/dev-environment-reference.md` | `test/docs/auditphrases_test.go` | Step 11's "`GitHub call failed` (exit 8)" item and its list of calls |
| `docs/dev-environment.md` | `test/docs/keydeletion_test.go` | "### The agents App" and "### The AI reviewer", two key downloads each, each followed by its delete-and-check block |
| `docs/dev-environment.md`, `docs/dev-environment-explained.md`, `docs/dev-environment-reference.md`, `docs/agent-permissions.md` | `test/docs/maintainertoken_test.go` | The maintainer's token named only in the explanation's "The switch-over runbook"; "make gate-check" in the how-to; no transition mode in any of the four |
| the same four pages | `test/devenv/zshhistory_test.go` | No `!` that zsh expands in a shell fence |
| `docs/dev-environment.md`, `docs/dev-environment-reference.md` | `test/architecture/internal/check/auditlinkednode_test.go` | One retired step 10 sentence absent |
| `docs/site-runbook.md` | `test/docs/siterunbook_test.go`, `siterunbookrollback_test.go`, `tlsstage_test.go`, `runbookprojectwait_test.go`, `runbookscwflags_test.go`, `runbookscwjson_test.go` | Headings "## R4. Create the hosting", "## R5. The read rule and the origins", "## R7. The deploy key's limits", "## R8. Namecheap", "## R12. Recovery"; their command lines, order and PASS/FAIL lines |
| `examples/README.md`, `examples/{aws,azure,gcp}/README.md` | `test/examples/samples_test.go`, `sanitised_test.go` | Read by the sanitisation scan; sanitised text |

Rules on every page: `test/docs/links_test.go` (every relative link and anchor in `README.md`,
`SECURITY.md`, `docs/` and `.claude/skills/` resolves; one `#` title per page), `test/docs/archive_test.go`
(`TestIndexListsEveryPage`: every page under `docs/` is listed by the index or a sub-index one level
down), and `TestTheDocsNameNoPersonalTokenOfTheAgents` (`test/docs/maintainertoken_test.go`, every page
under `docs/` but the ADRs and audit reports). The paths `docs/dev-environment.md`,
`docs/site-runbook.md`, `docs/guide/inventory.md`, `docs/guide/verify-releases.md`,
`docs/guide/try-it.md` and `docs/contributing/agents.md` are constants in tests, and
`docs/security/README.md` in `ci/auditpublish` and `test/ci`.

## Audit and target structure (PRD #1106 milestone 1)

Milestone 6 removes this section: it holds the state of the pages on 2026-12-30 and the plan for
milestones 2 to 5. Types: T tutorial, H how-to, R reference, E explanation, — index or pointer.
"Mixed" names the types a section mixes; "History" gives an example line.

### Pages and word counts

Counted with `wc -w`, code blocks included. The in-scope pages total **103,024** words (the PRD's
estimate was about 70,000).

| Page | Words | Type now | Mixed | Target type | Milestone |
|---|---|---|---|---|---|
| `README.md` | 896 | E (overview) | E, H (Quick start), index, R (License) | E | 2 |
| `docs/guide/try-it.md` | 2,713 | T | T, R and E ("Read the report") | T | 2 |
| `docs/guide/install.md` | 497 | R | R, H (Build from source), history | H | 2 |
| `docs/guide/inventory.md` | 19,394 | H | H, R (format, sizes, classification), E (how the programs work, privacy) | H | 2 |
| `docs/guide/assess.md` | 3,348 | R | R, E (Read the estimate) | R | 2 |
| `docs/guide/docker.md` | 698 | H | H, E (why each flag; future credentials) | H | 2 |
| `docs/guide/verify-releases.md` | 2,381 | H | H, E (what a release guarantees), R (archive contents), history | H | 2 |
| `examples/README.md` | 622 | R | R, H (assess one) | R | 2 |
| `examples/aws/README.md` | 514 | R | no | R | 2 |
| `examples/azure/README.md` | 412 | R | no | R | 2 |
| `examples/gcp/README.md` | 497 | R | no | R | 2 |
| `docs/contributing/development.md` | 779 | H | H, R (requirements, lint tools) | H | 3 |
| `docs/contributing/repository-layout.md` | 466 | R | no | R | 3 |
| `docs/contributing/agents.md` | 842 | E | E, R (the co-author check, its limits) | E | 3 |
| `docs/architecture.md` | 13,805 | R | R, E, H (allowing a read verb), heavy history | E | 3 |
| `testdata/README.md` | 70 | R | no | R | 3 |
| `prds/README.md` | 112 | — | no | R | 3 |
| `docs/dev-environment.md` | 37,536 | H | H, R (error catalogues, deny rules), E, heavy history | H | 4 |
| `docs/site-runbook.md` | 13,737 | H | H, E, R (placeholders), history | H | 5 |
| `infra/site/README.md` | 989 | R | R, E, H (lock refresh), history | R | 5 |
| `docs/security/README.md` | 803 | E | E, R (disclosure table, report names), history | E | 5 |
| `SECURITY.md` | 252 | R | R, H (reporting) | R | 5 |
| `docs/README.md` | 1,596 | — | index, R (Writing a page) | — | 6 |
| `docs/research/README.md` | 65 | — | no | — | 6 |
| This page | (new) | R | no | R | 6 |

Pages the PRD's Scope table does not name: `internal/adapter/target/{ovhcloud,scaleway,upcloud}/SOURCES.md`
(reference for people; `README.md` links them), `.github/pull_request_template.md`,
`.github/ISSUE_TEMPLATE/feature.md`, `docs/security/audits/TEMPLATE.md` and
`docs/research/actionlint-alternatives.md`. The first three are source records and templates, the last two
belong to dated records: all of them stay out of scope.

### Sections of the user guide (milestone 2)

| Page: section | Type | Mixed | History |
|---|---|---|---|
| README: intro and Status | E | E, R (feature list) | — |
| README: What it will do | E | no | — |
| README: Quick start | H | H, pointer | — |
| README: Documentation | index | duplicates `docs/README.md` | — |
| README: Contributing, License | — / R | no | — |
| try-it: Get shift2eu and a sample … Run the container image | T | no | — |
| try-it: Read the report | E | E, R (fits, plans, estimate rules) | — |
| try-it: Next | — | no | — |
| install: intro | R | R, history | HTTP API "retired in 0.11.0" (11) |
| install: The release archives, The images | R | R, E | "from the first release after `v0.3.0`" (30) |
| install: Build from source | H | no | — |
| inventory: Before you start | H | H, R (script download) | — |
| inventory: The inventory format in brief (Sizes, What you add by hand) | R | R, E, H | ADR and PRD provenance (113–119) |
| inventory: How the programs work | E | E, H (steps 1–3) | — |
| inventory: AWS/GCP/Azure permissions | R | R, H, E | — (pinned) |
| inventory: Collect from AWS/GCP/Azure | H | H, E (pagination, batching) | — (pinned) |
| inventory: Build the AWS/GCP/Azure inventory | H | no | — (pinned) |
| inventory: AWS/GCP/Azure sizes | R | no | — |
| inventory: AWS/GCP/Azure classification | R | R, E, H (bullets after the tables) | "issue #707, decided 2026-11-30" (887, 1360, 1885) |
| inventory: Everything else on AWS | E | E, H | — |
| inventory: Trim what you do not want assessed | H | no | — |
| inventory: Privacy | E | E, H (checklist) | — |
| inventory: Validate the result | H | H, R (error lines, limits) | — |
| assess: Usage | R | R, E | "issue #307" (68) |
| assess: Regions and estimates (`--region`, Global offerings, `--no-estimate`) | R | no | — |
| assess: Read the estimate, Workloads, relations and the source's cost | E | E, R | — |
| assess: Exit codes | R | no | — |
| docker: intro, Mounts, users and reports | H | H, E (live-source credentials, a future feature) | — |
| verify-releases: Verify the image | H | H, E, R | — |
| verify-releases: Verify an archive | H | H, E (67–86), R (134–142) | issue #163 (70); "after v0.12.0" (115) |
| verify-releases: Verify the site | H | H, E (HSTS threat, limits of the check) | — (pinned) |
| verify-releases: Releases before the rename | H | history by nature | "called `eu-sov-cloud` until v0.2.0" (255) |
| examples: README and the three samples | R | R, H (assess one) | — |

### Sections of the contributor guide and architecture (milestone 3)

| Page: section | Type | Mixed | History |
|---|---|---|---|
| development: intro and requirements | R | R, H | — |
| development: Contributing | H | no | — |
| development: Shell scripts and workflows | R | R, H (install shellcheck) | issue #975 (69) |
| repository-layout (one block) | R | no | — (stale, see Facts) |
| agents: roles, gate, AI reviewer | E | no | — |
| agents: What the check refuses, Where it runs, Known limits | R | R, E | issues #653, #663, #672, #689 (27–45) |
| agents: the Lima VM and agents-host | E | no | "since issue #916" (64) |
| architecture: intro | E | no | — |
| architecture: Layers and the dependency rule (6–494, 6,692 words) | R | R, E (diagram), CI tooling inventory (146–420), enforcement (428–494) | "since issue #949" (148); "A merge conflict resolution once dropped …" (451) |
| architecture: Cloud read-only rule (and How the rule is pinned, How forbidigo renders a name) | R | R, E | "Probed on golangci-lint v2.15.0" (556); issue #1009 (550) |
| architecture: Allowing a new read verb | H | H, E | — |
| architecture: Gaps that remain | E | E, R | issues #79, #206 (608, 626) |
| architecture: Composition-root process and environment rule (The driving adapters, Every package a root reaches is held, Tests change no process state) | R | R, E | "It used to allow `$gostd`" (756); "An earlier version of this section said" (751); "The first version of the group" (919) |
| architecture: Domain-is-pure rule (Why each entry is listed, How the domain rule is pinned, Gaps) | R / E | R, E, H (adding an entry, 1013) | — |
| architecture: Domain model | R | R, E (why a taxonomy) | — |
| architecture: Ports | R | R, E | "PRD #89, milestone 2" (1057) |
| architecture: Testing strategy | R | R, E | — |
| testdata/README, prds/README | R / index | no | — |

### Sections of the development environment (milestone 4)

About 22,000 of the page's 37,500 words are audit steps 10 and 11 (about 11,400, mostly an error line →
meaning → fix catalogue) and Agent permissions (about 8,900, mostly the deny-rule catalogue).

| Section (lines) | Words | Type | Mixed | History |
|---|---|---|---|---|
| intro (1–14) | 139 | E | no | "this repository used to carry" (6) |
| Why Lima instead of devbox (15–28) | 143 | E | no | — |
| First-time setup (29–80) | 502 | H | H, R, E | issues #916, #999 |
| Dispatcher mode (81–116) | 423 | H | H, E | — |
| Credentials (117–167) | 639 | R | R, H (rotation), E (pi's environment) | "Since 2026-12-14 pi also runs in a sandbox" (155) |
| Secrets from 1Password (168–259) | 1,068 | R | R, H, E | rate-limit counters "over three runs of the switch" (236) |
| The agents App, The host clone, The token in the VM, The key under a separate account (260–377) | 1,440 | H | H, R (permissions), E | "PRD #161 moved the agents from your personal GitHub token" (262) |
| The gate (378–434) | 778 | R | R, E, H (gate-check) | "held as `dev/protect-main-check.sh` until issue #918" (397) |
| The Actions event policy (435–466) | 291 | R | R, E, H | "set the policy on 2026-12-03" (438) |
| The switch-over runbook (467–612) | 1,237 | H (done once) | H | all of it: "Agreed … and done" (469) |
| The AI reviewer (613–940) | 3,572 | H | H, R (secrets), E (usage, costs), the co-author pre-merge check | "since 2026-11-30 … Opus 5.5 before" (903); "143 merges from 2026-11-09 to 2026-11-18" (916) |
| Scheduled security audit, intro (941–965) | 226 | R | R (step-state table) | "done, checked 2026-11-22" (957) |
| Audit steps 1–7 (966–1248) | 2,953 | H (done once) | H, E | "*Done 2026-11-22.*" on steps 1–4 and 6; the PR 5a/5b/5c narrative (1225) |
| Audit step 8 (1249–1301) | 752 | H | H, R (Limits lines) | "review rounds I, K and L of PR 5c" (1254) |
| Handling the App's draft advisories (1302–1318) | 219 | H | H, R | — |
| Audit step 9 (1319–1417) | 981 | H | H, R, E | "amendment 2026-12-11" (1320) |
| Audit step 10 (1418–1838) | 6,142 | R | small H, then the error catalogue, E | about 29 dated or issue lines: "The old line … was issue #590" (1498) |
| Audit step 11, The cosign pin check, the exit-code catalogue (1839–2186) | 5,501 | R | H, R, E | "run 45780739586, 2026-11-26, issue #632" (1872); runs and issue #640 (2118) |
| Agent permissions (2187–2786) | 8,918 | R | R (deny rules, pi refusal), E (limits), H (remove old rules, fd check) | "The coder used to start in `acceptEdits` (#16)" (2209); "on a VM set up before #132" (2490) |
| The pi roles' sandbox (2787–2830) | 510 | E | no | "Since 2026-12-14 … (issue #946)" (2789) |
| Containers and image verification (2831–2879) | 480 | R | R, E, H | issue #916 (2836) |
| What leaves the VM, Telegram, Observability, Stronger isolation (2880–2932) | 622 | E | E, R (deny rules) | issues #644, #763, #916 |

### Sections of the runbooks and security pages (milestone 5)

| Page: section | Words | Type | Mixed | History |
|---|---|---|---|---|
| site-runbook: intro (1–30) | 332 | R | R, E (the front's stages) | "Written in milestone 3, followed in milestone 4" (9) |
| site-runbook: R0 The admin machine | 1,163 | H | H, E | "Not yet run in this form" (66) |
| site-runbook: R1, R2, R3, R6, R11, R13 | 704 | H | R2 with R (tfvars load order) | R3's dated price (139) |
| site-runbook: R4 Create the hosting | 2,335 | H | H, E (TLS-stage order), R | issues #541, #595; "observed 2026-11-25, issue #596" (175) |
| site-runbook: R5 The read rule and the origins | 657 | H (one-time probe) | H, E | results recorded in the ADR (278) |
| site-runbook: R7 The deploy key's limits | 1,853 | H | H, E | "answered 403 on 2026-11-26" (397) |
| site-runbook: R8 Namecheap | 2,051 | H | H, E | issue #601 (477); "as milestone 3 had it" (526) |
| site-runbook: R9 The GitHub site environment | 469 | H | H, R | — |
| site-runbook: R10 Turn the deploy on | 338 | H (done once) | H, E (HSTS order) | "until milestone 4 sets them" (594) |
| site-runbook: R12 Recovery | 3,123 | H | H, E | "from issue #528 on", "before PRD #828 milestone 3" (652); "milestone 4 adds it" (852) |
| site-runbook: R14 Log retention, R15 The scheduled live check | 712 | H | H, E, R | — |
| infra/site/README (one block) | 989 | R | R, E, H (lock refresh) | "PRD #297 milestone 3, issue #422" (3); issue #434 (33) |
| security/README: The scheduled audit | 280 | E | E, R (cadence) | "started the first runs by hand …" (30) |
| security/README: How findings are disclosed | 282 | R | R, E | — |
| security/README: Verify a release yourself, The reports | 190 | — / R | no | "Once the audit runs, each run will check" (61) |
| SECURITY.md: all four sections | 252 | R | R, H (Reporting) | — |

### Duplicates

| Content | Location A | Location B |
|---|---|---|
| The user-guide page list | `README.md` (Documentation) | `docs/README.md` (User guide) |
| Status and feature summary | `README.md` (intro) | `CLAUDE.md` (Status) |
| The `docker run` command and its flags | `README.md` (Quick start), `docs/guide/try-it.md` (Run the container image) | `docs/guide/docker.md` |
| What a fit, a plan and an estimate mean | `docs/guide/try-it.md` (Read the report) | `docs/guide/assess.md` (Read the estimate) |
| The estimate formula, `count` and `hoursPerMonth` defaults | `docs/guide/inventory.md` (Sizes, 147–168) | `docs/guide/assess.md` (249–258) |
| What `workload`, `relations` and `monthlyCost` do | `docs/guide/inventory.md` (187–194) | `docs/guide/assess.md` (304–306), `examples/README.md` |
| The raw directory and its privacy risk | `docs/guide/inventory.md` (How the programs work, 236–249) | the same page (Privacy) |
| The taxonomy categories and the ADR that added each | `docs/guide/inventory.md` (91–119) | `CLAUDE.md` (Status), `docs/architecture.md` (Domain model) |
| Archive contents | `docs/guide/verify-releases.md` (134–142) | `docs/guide/install.md` (The release archives) |
| Layer rules, CI tooling packages and their rule names | `docs/architecture.md` (6–494) | `CLAUDE.md` (Architecture table, almost paragraph for paragraph) |
| Package list | `docs/architecture.md` (Domain model) | `docs/contributing/repository-layout.md` |
| Testing levels and tags | `docs/architecture.md` (Testing strategy) | `CLAUDE.md` (Testing), `docs/contributing/development.md` |
| The co-author trailers check and its known limits | `docs/contributing/agents.md` (27–58) | `docs/dev-environment.md` (681–764), ADR 0050 |
| The gate: one human approval, no push to an agent's branch | `docs/dev-environment.md` (The gate) | `docs/contributing/agents.md`, `CLAUDE.md` |
| The AI reviewer only comments, its check never required | `docs/dev-environment.md` (613–646) | `docs/contributing/agents.md`, `CLAUDE.md`, ADR 0033 |
| Roles and models | `docs/dev-environment.md` (Agent permissions, 2189–2211) | `CLAUDE.md` (Multi-agent workflow), ADR 0054 |
| The pi wrapper, sandbox and refusal | `docs/dev-environment.md` (150–163, 2504–2830; also twice inside the page) | `CLAUDE.md`, ADR 0044 |
| The Lima VM sees only the workspace | `docs/dev-environment.md` (15–28, 2926–2932) | `docs/contributing/agents.md` (61–73) |
| The key download, delete and Time Machine check | `docs/dev-environment.md` (300–321) | the same page (862–876) |
| What the audit does | `docs/dev-environment.md` (941–950) | `docs/security/README.md` (8–33), ADR 0040 |
| tfvars load order | `docs/site-runbook.md` (130–131) | `infra/site/README.md` (71–76), ADR 0039 |
| The static infra rules | `infra/site/README.md` (37–69) | `dev/infra-rules.sh`, ADR 0039 |
| Recovery routes, TLS-stage order, log retention, live-check schedule | `docs/site-runbook.md` (R4, R12, R14, R15) | ADRs 0039, 0042, 0043, 0045 |

### Facts that are stale today

Each is fixed by its area's milestone; none is changed here.

| Location | Stale fact | Current fact |
|---|---|---|
| `examples/README.md:20-23` | No target's snapshot serves the ten newer categories, so every target shows them as `none` | Targets serve several (the AWS golden shows `shop-sessions` as partial on OVHcloud) |
| `docs/contributing/repository-layout.md` | Lists five domain packages and six test folders | Also `estimate` and `text`; `ci/`, `site/`, `infra/`; `test/{browser,ci,devenv,pdfua,site,sitefront}` |
| `infra/site/README.md:11` | "R0 to R14" | R0 to R15 |
| `docs/security/README.md:61` | "Once the audit runs, each run will check …" | The audit runs |
| `docs/site-runbook.md:852` | "milestone 4 adds it" | Milestone 4 is done |
| ADR 0038 (82, 125) | Cites "The VM at boot as a LaunchDaemon" in `docs/dev-environment.md` | That section moved to agents-host; the ADR is a dated record and stays |

### Step and anchor citations

Counted with `git grep` on 2026-12-30.

**"runbook step N"** (the audit runbook in `docs/dev-environment.md`): 923 citations.

| Step | Citations | Cited from |
|---|---|---|
| 10 | 581 | `.github/workflows/scheduled-security-audit.yml`; `ci/internal/audit`; `test/architecture`, its `internal/check` and that package's YAML test data; ADR 0040; `prds/done/175`; `docs/dev-environment.md`; this PRD |
| 11 | 262 | the workflow; `ci/auditpublish`; `test/architecture`, `internal/check` and its test data; `test/docs/auditphrases_test.go`; ADR 0040; `prds/done/175`; `docs/dev-environment.md` |
| 9 | 35 | the workflow; `ci/auditpublish`; `test/architecture/auditgap_test.go`; the `dispatch` and `release-tag` skills' `PROJECT.md`; ADR 0040; `prds/done/175` |
| 1–8 | 45 | mostly ADRs 0031 and 0040, `prds/done/161` and `prds/done/175`; `docs/dev-environment.md` (steps 1, 5, 7); the `release-tag` skill's `PROJECT.md` (step 7) |

By area: Go 464, YAML test data 204, workflows 136, ADRs 50, `prds/done/` 36, `docs/dev-environment.md` 29,
skills 3, this PRD 1. The 86 in ADRs and `prds/done/` cannot be updated (dated records).

**Site runbook R0–R15** (`docs/site-runbook.md`): R4, R5, R7, R8 and R12 are cited from tests (their
headings are pinned, above), from `infra/site/*.tf`, `infra/site/terraform.tfvars.example` and
`infra/site/README.md` (R5, R8, R14), `dev/infra-rules.{sh,awk}` and `test/devenv/infrarules_test.go`
(R8), `ci/sitedeploy` (R7, three files), the `release-tag` skill's `PROJECT.md` (R12, by anchor) and
`.gitignore` (R2); and from ADRs 0039, 0042, 0043 and 0045, `prds/done/297` and `CHANGELOG.md`. (R1, R2,
R3, R11 and R14 in `ci/`, `test/` and ADRs 0040 and 0044 also name review findings, not runbook steps.)

**Anchors** into in-scope pages: `install.md#the-release-archives` (4), `#the-images` (3);
`dev-environment.md#the-scheduled-security-audit` (3), `#the-ai-reviewer` (2), `#the-gate` (1),
`#containers-and-image-verification` (1); `assess.md#read-the-estimate` (3); `inventory.md#aws-permissions`,
`#gcp-permissions`, `#azure-permissions` (2 each, one of them inside each generated script), `#before-you-start` (1);
`verify-releases.md#verify-the-site` (2) and its other three sections (1 each); `docker.md#mounts-users-and-reports` (2);
`site-runbook.md#r12-recovery` (2), `#r9-the-github-site-environment` (1); and one each for `try-it.md#read-the-report`,
`assess.md#usage`, `assess.md#regions-and-estimates`, `development.md#contributing`,
`README.md#architecture-decision-records`, `README.md#the-reports`.

**Section names cited in prose**: "Cloud read-only rule" (`docs/architecture.md`, from `CLAUDE.md`);
"The host clone" (`docs/dev-environment.md`, from `CLAUDE.md` rule 8); "The switch-over runbook"
(`test/docs/maintainertoken_test.go`); "Collect from …", "Build the … inventory" (the inventory tools).

### Target pages

Existing pages keep their paths and take the target type in the page table above. Content of another type
moves to the pages below, created beside the page it comes from. Each milestone's PR settles the names.

| Milestone | New page | Type | Takes |
|---|---|---|---|
| 2 | `docs/guide/report.md` | R | try-it's "Read the report" rules, assess's "Read the estimate" facts, merged once |
| 2 | `docs/guide/how-it-works.md` | E | README's "What it will do"; the reasons in try-it, assess, docker (live-source credentials), verify-releases (what a release guarantees); inventory's "How the programs work" and "Privacy", merged |
| 2 | `docs/guide/inventory-format.md` | R | inventory's format, categories, capabilities and size tables (one place for the estimate inputs) |
| 2 | `docs/guide/inventory-sources.md` | R | inventory's sizes, classification and "Everything else" per source; the issue #707 notes go to the ADR or the explanation page |
| 3 | `docs/architecture-rules.md` | R | architecture's rule groups, allow lists, CI tooling table and how each rule is pinned; `docs/architecture.md` keeps the explanation (layers, taxonomy, ports, gaps); `CLAUDE.md`'s "Cloud read-only rule" citation is updated in the same PR |
| 3 | `docs/contributing/checks.md` | R | the co-author trailers check from agents.md and dev-environment.md, merged |
| 4 | `docs/dev-environment-reference.md` | R | variables and secret locations, App permissions, the gate's rules, the event policy, container tools; steps 10 and 11's error catalogues under headings "Step 10: …" and "Step 11: …" |
| 4 | `docs/agent-permissions.md` | R | Agent permissions' deny rules and the pi refusal |
| 4 | `docs/dev-environment-explained.md` | E | Why Lima, the host clone, the token's wrapper, the sandbox, What leaves the VM, isolation; the switch-over runbook and audit steps 1–7 as history, where no ADR or `prds/done/` already holds them |
| 5 | (none) | | the runbook's placeholders join `infra/site/README.md` (R); the runbook's reasons move to ADRs 0039, 0042, 0043 and 0045, which already hold most of them |
