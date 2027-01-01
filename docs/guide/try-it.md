# Try it

A tutorial: a migration report for a small web shop, against one EU target, against all three and as
JSON, in a region you choose and offline in a container, on the repository's sample AWS inventory, in
about 15 minutes. You need a clone of the repository and the tools
[Install](install.md#build-from-source) lists, or a release archive for your platform; for the last
step, Docker or another container runtime. No cloud account is needed.

## Get shift2eu and a sample

The samples are dummy inventories of a small web shop, one per source, in the repository's
[`examples/`](../../examples/) directory: [`examples/aws/inventory.json`](../../examples/aws/inventory.json),
[`examples/gcp/inventory.json`](../../examples/gcp/inventory.json) and
[`examples/azure/inventory.json`](../../examples/azure/inventory.json). This page uses the AWS one; every
command works with the others too.

Clone the repository and build the binary:

```bash
git clone https://github.com/timothymamo/shift2eu.git
cd shift2eu
make build   # ./bin/shift2eu
```

Or download the `shift2eu` archive of a release for your platform
([Install](install.md#the-release-archives)) and unpack it into a directory. The archive holds the
samples too, in `examples/` beside `docs/`, so the commands below work from that directory as from the
clone's root: run `./shift2eu` in place of `./bin/shift2eu` (`shift2eu.exe` from the Windows zip). The
archives do not hold the repository's tests, so the links below to golden files under `test/` work only
in a clone.

## Assess against one target

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target scaleway
```

`assess` compares every resource with the embedded snapshot of Scaleway's catalog and its list prices,
offline and without credentials, and prints a Markdown report. It starts with its inputs, the region its
prices are for, and the fits counted:

```markdown
# Migration assessment: `Scaleway`

- Inventory file: `inventory.json`
- Source: `aws`
- Catalog: `Scaleway` snapshot from `https://www.scaleway.com/en/pricing/`, retrieved 2026-12-01
- Region: `fr-par` (the target's default for estimates)

## Summary

| Fit | Resources |
|---|---|
| direct | 6 |
| partial | 11 |
| none | 2 |
| total | 19 |
```

Below the summary, every resource has a row with its fit, its plan and its monthly estimate:

```markdown
| `shop-web-2` | `AWS::EC2::Instance` | `compute.vm` | direct | `Instances` | `PLAY2-MICRO` (4 vCPU, 8 GiB) | €19.83 (count assumed 1) (boot volume not included) |  | `Instances` offers every capability the resource uses |
```

Then come the required changes, the blockers, the workloads and the cost estimate:

```markdown
## Cost estimate

- Total: €2,406.21 per month for 13 of 19 resources (storage not included in 5 estimates)
```

The excerpts on this page are quoted from golden files in the repository's
[`test/examples/testdata/`](../../test/examples/testdata/): the whole report is
[`aws-scaleway-estimates.md.golden`](../../test/examples/testdata/aws-scaleway-estimates.md.golden). A
test renders them from the sample through the same path as `assess`, so a change to a catalog snapshot
shows up as a change to those files; `go test ./test/examples -update` regenerates them. The output of
an older release can differ, since each release embeds the catalog snapshots of its day.

## Compare every target

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target all
```

`all` compares OVHcloud, Scaleway and UpCloud in one report. It starts with a comparison, then each
target's own report one heading level lower
([`aws-all-estimates.md.golden`](../../test/examples/testdata/aws-all-estimates.md.golden)). The
summary counts the fits and gives each target's estimated total:

```markdown
### Summary

| Fit | `OVHcloud` | `Scaleway` | `UpCloud` |
|---|---|---|---|
| direct | 10 | 6 | 7 |
| partial | 3 | 11 | 4 |
| none | 6 | 2 | 8 |
| total | 19 | 19 | 19 |
| `OVHcloud` estimate | €2,657.26 per month for 12 of 19 resources (storage not included in 4 estimates) |  |  |
| `Scaleway` estimate |  | €2,406.21 per month for 13 of 19 resources (storage not included in 5 estimates) |  |
| `UpCloud` estimate |  |  | €1,351.91 per month for 10 of 19 resources |

Estimates are list prices on each catalog's retrieval date, excluding VAT and discounts; each target's own section gives its basis.
```

## Get the report as JSON

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target scaleway --format json
```

`--format json` writes the same content as a versioned document for scripts and other tools. It writes
schema version 3 by default
([`aws-scaleway-estimates.v3.json.golden`](../../test/examples/testdata/aws-scaleway-estimates.v3.json.golden)).
`--schema-version 2` writes the older version; this sample's report is the same in both but for
`"schemaVersion": 2`
([`aws-scaleway-estimates.json.golden`](../../test/examples/testdata/aws-scaleway-estimates.json.golden)),
as every total in it estimated something ([`--schema-version`](assess.md#--schema-version) has the
differences).

```json
{
  "schemaVersion": 3,
  "kind": "assessment",
  "inventoryName": "inventory.json",
  "source": "aws",
  "target": {
    "name": "Scaleway",
    "snapshot": {
      "source": "https://www.scaleway.com/en/pricing/",
      "retrieved": "2026-12-01"
    }
  },
  "summary": {
    "direct": 6,
    "partial": 11,
    "none": 2,
    "total": 19
  },
  "estimate": {
    "region": "fr-par",
    "regionChosen": false,
    "priceDate": "2026-12-01",
    "currency": "EUR",
    "excluded": [
      "VAT",
      "discounts"
    ],
    "hoursBasis": 730,
    "total": {
      "amount": "2406.21",
      "estimated": 13,
      "resources": 19,
      "storageNotIncluded": 5
    }
  },
```

With `jq`, list the resources that cannot move as they are:

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target scaleway --format json |
  jq -r '.resources[] | select(.fit != "direct") | "\(.fit)\t\(.id)"'
```

## Choose a region, or turn the estimates off

Without `--region`, a target's fits are judged across all its regions, and its prices are those of its
default region (`fr-par` for Scaleway). Judge Scaleway in `nl-ams` alone
([`aws-scaleway-nl-ams.md.golden`](../../test/examples/testdata/aws-scaleway-nl-ams.md.golden)):

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target scaleway --region scaleway=nl-ams
```

```markdown
- Region: `nl-ams` (chosen with `--region`)
...
```

Only the offerings available in `nl-ams` count now, at that region's prices. Scaleway's MongoDB
offerings are in `fr-par` only, so the MongoDB database `shop-catalog-docs` is `none`, "not offered in
`nl-ams`"; every other Scaleway offering the sample needs is in `nl-ams`.

Now leave out the plan and estimate columns, the cost summary and the source's cost; fits, workloads and
relations stay the same
([`aws-scaleway-no-estimate.md.golden`](../../test/examples/testdata/aws-scaleway-no-estimate.md.golden)):

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target scaleway --no-estimate
```

```markdown
| ID | Raw type | Category | Fit | Best offering | Relations | Reasons |
|---|---|---|---|---|---|---|
...
```

## Run the container image

Run the same `assess` in the image, with no network, as your own user, with the sample mounted
read-only under the name the command gives it in the image's working directory, `/work`
([Run with Docker](docker.md) has each flag; [Install](install.md#the-images) which tag to pull):

```bash
docker run --rm --read-only --network none --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD/examples/aws/inventory.json",dst=/work/inventory.json,readonly \
  ghcr.io/timothymamo/shift2eu:v0.2.0 assess --inventory inventory.json --target scaleway
```

Add `--format json` or `--target all` as before. With a rootless runtime, pass `--user 0:0`
([Mounts, users and reports](docker.md#mounts-users-and-reports)). To build the image from the clone
instead, run `make image` and use `shift2eu` in place of `ghcr.io/timothymamo/shift2eu:v0.2.0`.

A tag can be moved to another image. To verify the image and run
`ghcr.io/timothymamo/shift2eu@<digest>` in place of the tag, see
[Verify the image](verify-releases.md#verify-the-image).

## What you did

You assessed a sample AWS estate against one target, compared all three, read the same report as JSON,
scoped a target to one region, turned the estimates off, and ran the assessment offline in a container.
[The report](report.md) explains every section and number you saw: fits, plans and estimates, required
changes, blockers, workloads, the cost estimate and the comparison.

## Next

- [Build an inventory from your cloud](inventory.md): an inventory of your own AWS, GCP or Azure
  estate, from the provider's read-only CLI and `jq`.
- [Assess an inventory](assess.md): every flag, the report formats and the exit codes.
- [The report](report.md): how to read it.
- [The inventory format](inventory-format.md): every field of the samples (sizes, usage, workloads,
  relations and the source's cost).
