# Assess an inventory

Reference: the `shift2eu assess` command (`internal/cli`), its flags, report formats, regions, global
offerings and exit codes. It reads an inventory file and reports, per resource, what each EU target
offers for it, for one target or as a comparison of several, offline and without credentials. What the
report holds and how its estimates are worked out: [The report](report.md); the inventory file:
[The inventory format](inventory-format.md); a first run: [Try it](try-it.md); why an estimate is no
quote: [How shift2eu works](how-it-works.md#estimates-and-comparisons).

## Usage

```text
shift2eu assess --inventory <file> --target <targets> [--format <format>] [--output <file>]
               [--region <target>=<region>,...] [--no-estimate] [--schema-version <version>]
```

For example:

```bash
make build
./bin/shift2eu assess --inventory inventory.json --target ovhcloud
./bin/shift2eu assess --inventory inventory.json --target scaleway --output report.md
./bin/shift2eu assess --inventory inventory.json --target upcloud
./bin/shift2eu assess --inventory inventory.json --target ovhcloud,upcloud
./bin/shift2eu assess --inventory inventory.json --target all --output comparison.md
./bin/shift2eu assess --inventory inventory.json --target scaleway --format json --output report.json
./bin/shift2eu assess --inventory inventory.json --target scaleway --format json --schema-version 2
./bin/shift2eu assess --inventory inventory.json --target scaleway --region scaleway=nl-ams
./bin/shift2eu assess --inventory inventory.json --target all --region scaleway=fr-par,ovhcloud=GRA
./bin/shift2eu assess --inventory inventory.json --target all --no-estimate
./bin/shift2eu assess --inventory inventory.json --target all --format pdf --output comparison.pdf
```

`shift2eu version` prints the version, `shift2eu help` the usage.

### `--inventory`

The inventory file, versioned JSON, version 1
([ADR 0006](../adr/0006-json-inventory-file-format-v1.md)) or version 2
([ADR 0025](../adr/0025-json-inventory-file-format-v2.md)); [Build an inventory from your
cloud](inventory.md) makes one from AWS, GCP or Azure. It takes a path; standard input is not supported.

### `--target`

One of `ovhcloud` (OVHcloud Public Cloud), `scaleway` or `upcloud`, a comma-separated list of them, or
`all` for every target; `shift2eu help` lists them. Each target is served from a dated snapshot of the
provider's EU regions (for UpCloud, its zones in EU member states), embedded in the binary, so `assess`
runs offline and needs no credentials.

With two or more targets, `assess` reads the inventory once and writes one comparison report
([Comparison](report.md#comparison)). The targets are compared in sorted key order, whatever order they
are given in. Its header names each catalog and each target's region:

```markdown
# Migration assessment: `OVHcloud`, `Scaleway`, `UpCloud`

- Inventory file: `inventory.json`
- Source: `aws`
- Catalog: `OVHcloud` snapshot from `https://www.ovhcloud.com/en-ie/public-cloud/prices/`, retrieved 2026-12-01
- Catalog: `Scaleway` snapshot from `https://www.scaleway.com/en/pricing/`, retrieved 2026-12-01
- Catalog: `UpCloud` snapshot from `https://upcloud.com/pricing/`, retrieved 2026-12-01
- Region: `OVHcloud`: `GRA` (the target's default for estimates)
- Region: `Scaleway`: `fr-par` (the target's default for estimates)
- Region: `UpCloud`: `de-fra1` (the target's default for estimates)
```

A target named twice, an unknown target, an empty element (`ovhcloud,,scaleway`) or `all` together
with another target is a usage error. If any selected target's catalog fails, the run fails with exit
code 1 and writes no report.

### `--output`

Without `--output` the report goes to standard output. With it, the report is written to the file with
mode 0600, and an existing regular file is replaced atomically, only once the whole report is rendered;
a failed or cancelled run leaves it as it was. A symbolic link to a regular file, or a dangling link, at
that path is replaced, not followed. `--output` naming anything else (a directory, a named pipe, a
socket, a device, or a symbolic link to one of them, such as `/dev/stdout`) or the inventory file itself
(the same path, a hard link or a symbolic link to it) is refused with exit code 1 before the inventory
is read; leave out `--output` to write to standard output.

### `--format`

`markdown` (the default), `json` or `pdf`. All three hold the same content
([The report](report.md#sections)).

**JSON** is a versioned document (`"schemaVersion": 3`, `"kind": "assessment"`, or `"comparison"` for
several targets) for scripts and other tools: per resource its fit, best offering, reasons with a stable
`code`, required changes, relations, plan and estimate, then the workloads, the estimate's basis
(region, price date, currency, what it excludes) and total, and the source's cost. Its format, its JSON
Schemas (`internal/adapter/report/jsonreport/schema/`) and its versioning rules are in
[ADR 0018](../adr/0018-version-the-json-report-format-for-the-cli-and-the-api.md); version 2 is
[ADR 0030](../adr/0030-serve-the-version-2-report-on-v1.md). A whole-number quantity, such as a plan's
`vcpus` or `includedStorageGiB`, is a JSON number; an amount of money, such as `"587.58"`, and a
quantity that can be fractional, such as a plan's `memoryGiB` (`"0.5"`, `"1.875"`), are exact decimal
strings, so a script never reads a rounded float. Parse them as decimals, not as floating point.

**PDF** is for people to keep and pass on
([ADR 0049](../adr/0049-write-the-pdf-report-with-a-standard-library-writer.md), PRD #584). It holds the
Markdown report's content, in the same order and words: the header facts, the summary, the resources,
the required changes, the blockers, the workloads, the cost estimate, each resource's details, how the
report is worked out and what it is based on.

- Every page's header names the target (or the number of targets compared), and its footer names the
  build (the line `shift2eu version` prints) and the page number.
- It has the site's look: its colours, a badge for every fit with an icon beside the word (Direct,
  Partial, None, so a fit reads the same printed in greyscale), summary tiles, the required changes and
  blockers in boxes, and a card per workload; the boxes and cards group their resources by issue.
- The resource details start on a new page and list only the resources of a partial or a none fit,
  after one line counting the direct resources, which move as they are. A resource's estimate details
  say whether its hours were assumed (730 a month) or given by the inventory, and any billing cap, but
  do not print the hours the inventory gives. How the report is worked out always starts on a new page.
- After the cost estimate, after the resource details (per target in a comparison) and after what the
  report is based on, at the foot of the page, it carries the site's "Planning a migration?" banner
  with the project's contact address as plain text, not a link.
- It is A4 and embeds three subset fonts, Arimo, Arimo Bold and Cousine, under the SIL Open Font
  License, metric-compatible with Helvetica and Courier (values from the inventory and the catalogs in
  the monospace Cousine). It is tagged for screen readers and conforms to PDF/UA-1.
- It holds no creation date, link, script, form or other embedded file, so the same inventory and
  options give the same bytes on every run of the same build.
- With several targets it names every target in its title and header facts and then holds one section
  per target, each after the first on a new page, that target's own report one heading level lower, as
  the site's comparison does. Unlike the Markdown and JSON comparisons it has no combined section (no
  table with a column per target, no blockers on every target), and how the report is worked out and
  what it is based on come once, after the last target.
- It goes to standard output or, with `--output`, to the file, exactly as the other formats; use
  `--output` or a redirect to keep it as a file.

The site (see the [README](../../README.md)) offers this PDF as its one download, made in the browser and
byte for byte what `--format pdf` writes for the same inventory and options; it offers no Markdown or
JSON download, so use the CLI for those.

### `--schema-version`

The JSON report's version: `3`, the default, or `2`, the document earlier releases wrote, byte for byte.
The two differ in two rules:

- In version 3 a total that estimated nothing (`"estimated": 0`), the report's, a workload's or a
  compared target's, has no `amount` key at all, where version 2 writes `"0.00"`; its counts stay. Test
  for the key, or for `estimated` above 0, before you read an amount.
- Version 3 marks a [global offering](#global-offerings): a resource carries `"bestOfferingGlobal":
  true` after `bestOffering` when its best offering is global, and `globalTies`, the global ties' names
  in the order of `ties`, after `ties`; each key is absent when it would be false or empty. Version 2
  writes neither, so a residency check of a JSON report needs version 3.

Its schemas are `assessment-v3.schema.json` and `comparison-v3.schema.json` beside the version 2 ones
(ADR 0018). `--schema-version` with any format but `json` (`--format pdf` has no schema version), or a
version other than 2 or 3, is a usage error (exit code 2), and nothing is written.

## Regions and estimates

### `--region`

Without `--region`, a target's fits are judged across all its regions, as if every offering were
available everywhere, and its estimates use the target's default region, which its catalog snapshot
records (OVHcloud `GRA`, Scaleway `fr-par`, UpCloud `de-fra1`). The report header names the region per
target: "(the target's default for estimates)".

`--region` names one region per target, as comma-separated `<target>=<region>` pairs:
`--region scaleway=nl-ams` or `--region scaleway=fr-par,ovhcloud=GRA`. For a target with a region:

- only the offerings available in that region are candidates. A resource whose only offerings are
  elsewhere gets fit `none`, with the reason "not offered in `<region>`"; a resource with an offering
  there keeps the fit that offering's capabilities give it;
- its estimates use that region's prices;
- the report header says "(chosen with `--region`)".

So running one inventory against two regions of one target shows which resources each region can
serve. The tool never picks a region for you. A target without a pair is assessed as without
`--region`.

`--region` is checked before the inventory is read. A region the target does not list, a target that
`--target` does not select, a target named twice, or a malformed element is a usage error: exit code 2,
one line naming the bad element, and for an unknown region the target's regions, then the usage
text:

```text
shift2eu: --region: target "scaleway": region "xx" is not one of the target's regions: "fr-par", "it-mil", "nl-ams", "pl-waw"
```

### Global offerings

Some offerings, such as a public DNS zone (`network.dns`), are global: not bound to a region you
choose, including the one `--region` names; the provider serves them from its own locations, which
may be outside the EU and which the target's `SOURCES.md` names, or records as not stated. A
global offering is a candidate whatever `--region` says, and the reports mark it "(global)" after its
name wherever they name it as an offering: the best offering and each tie, a comparison's best-offering
cell, and a required change's "(not offered by X)". The Markdown and HTML reports say what the mark
means once, under the first table that shows one; the JSON report, version 3, carries
`bestOfferingGlobal` and `globalTies` instead
([ADR 0048](../adr/0048-record-global-offerings-in-target-snapshot-format-v2-and-add-network-dns.md)).
A report that shows no global offering has neither the mark nor the note. The report's region line is
unchanged.

### `--no-estimate`

Estimates are on by default. `--no-estimate` turns them off: the report has no plan or estimate
column, no cost summary and no estimate in the workloads, and says nothing about prices. The source's
`monthlyCost` is shown only with estimates on. Fits, required changes, blockers, workloads and
relations are the same with or without it, and `--region` still scopes availability. How estimates are
worked out: [Estimates](report.md#estimates).

## Exit codes

| Exit code | Meaning |
|---|---|
| 0 | The assessment ran. Blockers are a result, not a failure. |
| 1 | The inventory, the catalog, the report or the output failed, or the run was interrupted (SIGINT, SIGTERM, SIGHUP): one `shift2eu: ...` line on standard error. |
| 2 | Usage error: missing or unknown flag, command or target, a malformed target list, or a bad `--region` (an unknown region, an unselected target, a target named twice). Usage text on standard error. |

SIGQUIT is not part of the exit-code contract: it is the Go runtime's debugging signal, which dumps
every goroutine to standard error and exits with code 2.
