# Writing documentation

Reference for the documentation's own structure: the four Diátaxis types every page for people takes
(<https://diataxis.fr/>), one template per type, the rules that keep cited step numbers and anchors
stable, and the tests that pin page text. [Writing a page](../README.md#writing-a-page) has the format
rules (one title, relative links, CommonMark, the index), and [the index](../README.md) lists every page
under its type. The maintainer approved these rules on 2026-12-30; [PRD #1106](../../prds/done/1106-docs-diataxis.md)
restructured the pages along them, and its milestone 1 (PR #1109) holds the audit of the pages as they
were before.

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

Dated records, agent instructions (`CLAUDE.md`, `.claude/skills/**`), the targets' `SOURCES.md`, the pull
request and issue templates, `docs/security/audits/TEMPLATE.md` and the research notes keep their own shape.

The pages for people outside `docs/`, besides the root `README.md`, are `SECURITY.md`,
`examples/README.md`, `examples/{aws,azure,gcp}/README.md`, `infra/site/README.md`, `testdata/README.md`
and `prds/README.md`: the index lists each of them once, and `outsidePages` in
`test/docs/archive_test.go` holds the same list.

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

Where they are cited, so a change finds every citation with `git grep`:

- **"runbook step 9", "10" and "11"**: the scheduled audit's workflow, its fixtures under
  `test/architecture/internal/check/testdata/auditworkflow`, `ci/internal/audit`, `ci/auditpublish`,
  `test/architecture`, `test/docs/auditphrases_test.go` and the `dispatch` and `release-tag` skills. Steps
  10 and 11 keep their headings in `docs/dev-environment.md` and link the error lines on
  `docs/dev-environment-reference.md` ("Step 10: the error lines", "Step 11: the error lines").
- **R0 to R15**: `infra/site/*.tf`, its tests, `terraform.tfvars.example` and `README.md`,
  `dev/infra-rules.{sh,awk}`, `ci/sitedeploy` (R7), `.gitignore` (R2) and the `release-tag` skill (R12, by
  anchor). An R number in `ci/`, `test/` or ADRs 0040 and 0044 may name a review finding instead.
- **Section names in prose**: "Cloud read-only rule" and "How forbidigo renders a name"
  (`docs/architecture-rules.md`, from `CLAUDE.md`, `.golangci.yml` and `test/lint`); "The host clone"
  (`docs/dev-environment.md`, from `CLAUDE.md` rule 8); "The switch-over runbook"
  (`docs/dev-environment-explained.md`, from `test/docs/maintainertoken_test.go`); "Collect from …" and
  "Build the … inventory" (`docs/guide/inventory.md`, from the inventory tools).

## Moved pages

Pages keep their paths. A new page, made where content of one type moves out of a mixed page, sits
beside the page it came from, in the same folder, and the index lists it under its type. A page that
must move anyway leaves a stub at its old path: its `#` title, then one line linking the new page. The
stub stays listed in the index (`test/docs` fails on an unlisted page under `docs/`) while anything links
it. No page has moved so far, so there is no stub.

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

Rules on every page:

- `test/docs/links_test.go`: every relative link and anchor in `README.md`, `SECURITY.md`, `docs/` and
  `.claude/skills/` resolves; one `#` title per page.
- `TestIndexListsEveryPage` (`test/docs/archive_test.go`): every page under `docs/` is listed by the index
  or a sub-index one level down.
- `TestIndexListsEveryOutsidePage` (`test/docs/archive_test.go`): the index links each page for people
  outside `docs/` named under [The four types](#the-four-types) exactly once.
- `TestTheDocsNameNoPersonalTokenOfTheAgents` (`test/docs/maintainertoken_test.go`): every page under
  `docs/` but the ADRs and audit reports.

The paths `docs/dev-environment.md`,
`docs/site-runbook.md`, `docs/guide/inventory.md`, `docs/guide/verify-releases.md`,
`docs/guide/try-it.md` and `docs/contributing/agents.md` are constants in tests, and
`docs/security/README.md` in `ci/auditpublish` and `test/ci`.
