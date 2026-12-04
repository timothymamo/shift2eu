# 0055. Bill node counts and minimum sizes, and price container registries by stored GiB, in target snapshot format version 2

- Status: Accepted. Amends [0024](0024-add-plans-prices-and-a-default-region-in-target-snapshot-format-v2.md)
  and [0007](0007-shared-target-catalog-snapshot-format-v1.md): an offering may carry two more
  optional keys, `nodeCount` and `minimumStorageGiB`, and a plan's `memoryGiB` becomes optional on an
  offering matched on storage, all within schema version 2: further recorded exceptions to ADR 0007's
  version policy and "every key required" rule, after `fixedFees`
  ([0026](0026-add-an-optional-fixed-monthly-fee-per-offering-to-snapshot-format-v2.md)),
  `planBillingCapHours` ([0029](0029-cap-the-billed-hours-of-an-offerings-plans-in-target-snapshot-format-v2.md))
  and `global` ([0048](0048-record-global-offerings-in-target-snapshot-format-v2-and-add-network-dns.md)).
  Amends [0027](0027-match-plans-and-estimate-monthly-prices-in-a-domain-package.md): the plan is chosen
  by its price × the node count the target bills, and a tier that runs the resource's nodes is preferred.
  Amends [0046](0046-add-seven-taxonomy-categories-and-match-cache-plans-on-memory.md) and
  [0025](0025-json-inventory-file-format-v2.md): `registry.container` takes `storageGiB` and is priced
  by it, no longer `not-priced`. Adds three optional keys to the version 3 JSON report under
  [0018](0018-version-the-json-report-format-for-the-cli-and-the-api.md)'s rule for an optional key.
  Amended by issue #817 (2026-12-04): a plan may carry an optional `minimumStorageGiB` too, the fewest
  GiB of storage the plan is sold with, which the estimate bills at least (*A plan's minimum storage*,
  below); the Markdown and PDF reports name it "the plan's minimum".
- Date: 2026-12-02

## Context

Two follow-ups of PRD #552 ([prds/done/552-more-taxonomy-categories.md](../../prds/done/552-more-taxonomy-categories.md)),
both left open by [ADR 0046](0046-add-seven-taxonomy-categories-and-match-cache-plans-on-memory.md):

- **Issue #558, minimum billed sizes and fixed node counts** (PRD #552, decided question 10). An estimate
  prices a resource at its own size and `count`, but some offerings bill a minimum size or a fixed or
  bounded number of nodes. Every target's `SOURCES.md` records these facts, but snapshot format v2
  cannot hold them, so the estimate ignores them:
  - UpCloud *File Storage* bills at least 250 GiB, so a 50 GiB EFS file system priced per GiB is low.
  - OVHcloud's Production/Business Valkey tier (*Databases for Valkey Multi-node*) runs exactly 2 nodes:
    a 1-node cache pointed there is priced at half the bill, and a 3-node one at 1.5 times it.
  - Every OVHcloud MongoDB tier runs at least 3 nodes, so a 1-instance DocumentDB cluster moved there is
    priced at a third of the bill.
- **The tie under-estimate** (the comment on issue #557, recorded in Scaleway's `SOURCES.md`, *Estimate
  effect*). A cache without `sharding`, or a MongoDB without `node-high-availability`, fits a target's
  base offering and its multi-node tier equally, so both are best candidates (ADR 0027, *Choosing the
  plan*). The estimate takes the cheapest plan price across them, and a multi-node tier's per-node
  average is often below the single node's price. On Scaleway a 6 GiB cache with `count` 1 is priced at
  €73.24 (the Redis Cluster per-node average) against the €100.01 Standalone `RED1-XS` it can buy, and
  a 1-instance DocumentDB (2 vCPU, 8 GiB, 100 GiB) at €97.80 (Replica Set per node) against €137.75
  (the 1-node *Managed MongoDB*). UpCloud's Valkey does the same: a 4 GiB cache with `count` 1 is
  priced at the 2-node tier's €86.18 per node against the 1-node plan's €91.25. The cause is the same
  as #558's: the multi-node tier cannot be bought at the resource's count.
- **Issue #557, `registry.container` estimates** (PRD #552, decided question 6). ADR 0046 left registries
  `not-priced`. Their cost is driven by stored images: Scaleway Container Registry charges per GiB
  stored, and OVHcloud Managed Private Registry sells plans that include a fixed amount of storage. So
  one rule does not fit both, and a registry plan has no vCPUs or memory, which every plan must have
  today (ADR 0024 and ADR 0046: `memoryGiB` is required on every plan).

Forces: ADR 0007's strictness and version policy, as ADRs 0026, 0029 and 0048 weighed them, with the
hard requirement that **a snapshot without the new keys reads and estimates exactly as today**; one
spelling per fact (ADR 0026); never zero for unknown; exact money (ADR 0024, ADR 0027); no figure in a
snapshot that a cited source does not state (ADR 0011); and tests first, from another model family
(ADR 0003), so every key, field, sentinel, rule and wording is named here.

## Decision

1. An offering may state the **node count it bills**, `"nodeCount": {"min": m, "max": n}`, on a
   category whose `count` is the nodes of one service. The estimate prices the plan, and storage that
   is per node, at the **billed count**: the resource's count clamped to `[min, max]`.
2. The plan is chosen by its **price × billed count**, among the tied best offerings that **run the
   resource's count** (`count ≤ max`) when any covering plan is on one. This prices the tie case at the
   base tier: the answer to the issue's tie question is **yes**, by this rule and not by a separate one.
3. An offering priced per GiB may state the **minimum it bills**, `"minimumStorageGiB": g`. The estimate
   prices `max(storageGiB, g)`.
4. `registry.container` takes `storageGiB`, the stored GiB, and is priced by it: per GiB on an offering
   with a storage price (Scaleway), or by the cheapest plan whose included storage holds it on an
   offering with plans (OVHcloud). A registry plan records no vCPUs and no memory.
5. Every estimate whose billed count or billed size differs from the resource's says so in the report.
6. No format version changes: snapshot v2, inventory v2, JSON report `schemaVersion` 3.

### Node counts (issue #558)

#### The snapshot

```json
{
  "name": "Databases for Valkey Multi-node",
  "categories": ["cache.redis"],
  "capabilities": ["encryption-at-rest", "node-high-availability", "snapshots"],
  "regions": ["GRA", "LIM", "RBX", "SBG", "WAW"],
  "plans": [ ... ],
  "storagePrices": [],
  "nodeCount": { "min": 2, "max": 2 }
}
```

| Field | JSON type | Required | Meaning |
|---|---|---|---|
| `nodeCount` | object with exactly the keys `min` and `max`, both integers, both required | **no** | The number of nodes the target bills one service of the offering at: at least `min`, at most `max`. A fixed count has `min` equal to `max`. Applies to every plan and every region of the offering |

- **Absent**: the offering bills any count, as every offering before this ADR. Every existing snapshot
  reads unchanged and gives the same `catalog.Catalog` (`NodeCount` zero on every offering), and its
  parsed-catalog golden does not change.
- **Present**: `min` and `max` are integers as ADR 0024 writes integers (no fraction, no exponent, no
  `-0`). A missing, unknown or repeated key, `null`, or a non-object is refused by the reader with
  `snapshot.ErrDecode`, with the path (`offerings[3].nodeCount.max`). There is no "unbounded" spelling:
  a target that states only a minimum gets `max` = `catalog.MaxNodeCount`, and `SOURCES.md` says so.
- One count per offering, as one cap (ADR 0029): a tier is an offering (ADR 0011), and every tier the
  targets sell runs the same nodes for every plan.
- The reader passes the values to `catalog.New`, which checks them (below); the reader refuses only
  what the document alone shows.

#### The domain (`internal/domain/catalog`)

```go
// NodeCount is the number of nodes a target bills one service of an offering
// at (ADR 0055). The zero value means the offering bills any count.
type NodeCount struct {
	Min int64 // at least 1
	Max int64 // at least Min, at most MaxNodeCount
}

// MaxNodeCount is the largest NodeCount.Max: the inventory's largest count
// (ADR 0025).
const MaxNodeCount = 100_000

// CountsNodes reports whether a resource of category c counts the nodes of one
// service, so an offering of it may bill a NodeCount: cache.redis,
// database.postgresql, database.mysql, database.mongodb, search.opensearch and
// messaging.kafka.
func CountsNodes(c taxonomy.Category) bool

// ErrInvalidNodeCount is returned for an offering whose NodeCount has a Min
// below 1, a Max below Min or above MaxNodeCount, or that serves a category
// CountsNodes is false for.
ErrInvalidNodeCount = errors.New("invalid node count")
```

`Offering` gains `NodeCount NodeCount` after `PlanBillingCapHours`. `catalog.New` checks it after the
cap: a non-zero `NodeCount` on an offering any of whose categories `CountsNodes` is false for, or with
bounds out of range, is `ErrInvalidNodeCount`, one line naming the offering and `nodeCount`
(`offering "Instances": nodeCount: invalid node count: category compute.vm does not count nodes`;
`offering "Example": nodeCount: invalid node count: min 3, max 2, want 1 <= min <= max <= 100000`). The
exact text may vary. `kubernetes.managed` is not in the list: a cluster's node pools scale freely, and
a Kapsule node limit is a ceiling, not a billed count. `clone` copies the value; `targettest`'s
`equalOffering` compares it and `describe` shows it (`NodeCount: 2-2`).

#### The billed count

For a `ByPlan` resource with count `c` (1 when absent, as today) estimated on a plan of an offering
with `NodeCount{Min, Max}`:

```
billed(c) = Min   when c < Min
          = Max   when c > Max
          = c     otherwise              (and always c on an offering with a zero NodeCount)

Breakdown.Plan    = price × billed(c) × planShare        (ADR 0029's share, unchanged)
Breakdown.Storage = max(0, storageGiB − included) × per-GiB × billed(c)   per-node storage
                  = max(0, storageGiB − included) × per-GiB               storedOnce (database.*), unchanged
Breakdown.FixedFee  unchanged (once per resource)
```

**Above a fixed or maximum count the offering is priced at its maximum, not marked a worse fit.** A fit
is about capabilities (ADR 0027 keeps a fit unchanged when no plan is large enough), the target bills
the maximum, and a 3-node cache moved to OVHcloud's 2-node Production tier keeps its
`node-high-availability`. The report says the resource has more nodes than the offering runs, so the
reader sees the replica dropped. A worse fit would turn every 3-node OVHcloud cache from a priced
`direct` into a `partial` or an unpriced resource, for a fact about the bill.

#### Choosing the plan (amends ADR 0027)

ADR 0027 picks the cheapest covering plan by its monthly price alone. Among the covering plans with a
price in the estimate region (after the `not-offered` check, unchanged):

1. **Run the resource's count.** If any of them is on an offering whose `NodeCount` is zero or has
   `Max ≥ c`, only those are considered: an offering that must drop nodes is chosen only when no tied
   tier runs them all.
2. **When none runs it, the largest `Max` first.** If every one of them is on an offering with
   `Max < c`, the offering with the largest `Max` comes first: the target cannot run the resource's
   nodes on any of them, and the tier that runs the most nodes is the closest to what it would bill.
   Comparing bills alone would pick the largest under-estimate, the tier that drops the most nodes.
3. **Cheapest by billed plan cost**: the plan price × `billed(c)`, ties broken by ADR 0027's and ADR
   0046's order (fewer vCPUs unless memory-matched, less memory, plan name, offering name).

Where every tied offering has a zero `NodeCount`, `billed(c)` is `c` for all, so step 1 keeps every plan
and step 3 orders them exactly as today: **an estimate on offerings without the key does not change.**
`no-price`, `no-plan-large-enough`, `Largest` and `not-offered` are decided as today, before this step.
ADR 0029's caveat about mixed caps still holds; the comparison is of monthly prices × billed count.

This is how the tie case is priced at the base tier: Scaleway's Standalone Redis is `{1, 1}` and Redis
Cluster `{3, 6}`, so a 1-node cache compares €100.01 × 1 with €73.2433 × 3 and takes Standalone. No
"base tier" marker is added: the snapshot states the counts the pages state, and the order follows.

Step 2 decides a count no tier runs: a 4-node UpCloud Valkey cache of 4 GiB finds Managed Valkey
`{1, 1}` (`1x2xCPU-4GB`, €91.25 × 1) and Managed Valkey Multi-node `{2, 3}` (`2x2xCPU-4GB`, €86.1806 ×
3). Neither runs 4 nodes; Multi-node runs the most, so it is chosen and billed at 3 nodes, €258.54
`(billed at 3 nodes: the offering's maximum; the resource has 4)`, not €91.25 for a single node.

### Minimum billed size (issue #558)

```json
{ "name": "File Storage", "categories": ["storage.file"], "...": "...", "minimumStorageGiB": 250 }
```

| Field | JSON type | Required | Meaning |
|---|---|---|---|
| `minimumStorageGiB` | integer, 1 to `catalog.MaxIncludedStorageGiB` | **no** | The fewest GiB the target bills one instance of the offering for (one share, volume or bucket). Applies to its storage price in every region |

- **Absent**: no minimum; every existing snapshot reads unchanged. A written `0` is refused by the reader
  with `ErrDecode` (`... is 0, want at least 1 (leave the key out for no minimum)`), as a `0` cap is
  (ADR 0029); a negative value or one above the cap is read and refused by `catalog.New`.
- **Domain**: `Offering.MinimumStorageGiB int64`, 0 meaning none. It is allowed only on an offering whose
  every category is `storage.block`, `storage.object` or `storage.file` (the unexported `pricedByGiB(c)` in
  `internal/domain/catalog`):
  otherwise, and for a value below 0 or above the cap, `catalog.ErrInvalidMinimumStorage`
  (`errors.New("invalid minimum storage")`), naming the offering and `minimumStorageGiB`.
- **Estimate** (`ByStorage`): the billed GiB is `max(storageGiB, minimum)`, per volume for
  `storage.block` (then × count, as today), and for the share or bucket for `storage.file` and
  `storage.object`. The offering is chosen as today, by its per-GiB price (ADR 0027): all candidates
  of the targets that record a minimum share it, so the per-GiB order and the billed order agree. A
  plan's own minimum storage (UpCloud's database plans, 10, 80 or 500 GiB) is not this key: since
  issue #817 it is the plan key of *A plan's minimum storage*, below.
- Billing steps (UpCloud's 50 GiB increments) are not modelled: a share between two steps stays priced
  at its size, low by at most 49 GiB, as `SOURCES.md` says.

### A plan's minimum storage (issue #817, amendment)

```json
{ "name": "rdb.standard.8CPU-32GB", "vcpus": 8, "memoryGiB": 32, "storageGiB": 0, "minimumStorageGiB": 80, "prices": ["..."] }
```

| Field | JSON type | Required | Meaning |
|---|---|---|---|
| plan `minimumStorageGiB` | integer, 1 to `catalog.MaxIncludedStorageGiB` | **no** | The fewest GiB of storage the target sells the plan with, whatever the data size. Billed at the offering's storage price in every region |

- **Absent**: no minimum; every plan of every existing snapshot reads unchanged. The reader refuses a
  written `0`, and reads a negative value or one above the cap for `catalog.New` to refuse, exactly as
  for the offering key; each error names the plan, whatever the order of the plan's keys.
- **Domain**: `Plan.MinimumStorageGiB int64`, 0 meaning none. A non-zero value is allowed only on a
  plan of an offering that has a storage price (`StoragePrices` not nil) and serves no category priced
  by the GiB (`pricedByGiB`: those state their minimum once, on the offering), and that exceeds the
  storage the plan includes (`IncludedStorageGiB`): a minimum at or below it would bill nothing the
  plan does not already include. Otherwise, and for a value below 0 or above the cap,
  `catalog.ErrInvalidMinimumStorage`, naming the offering, the plan and `minimumStorageGiB`.
- **Estimate** (`ByPlan`): the plan is chosen as before, by its price × the billed count (*Choosing the
  plan*); the minimum does not take part. That holds because the snapshot's minima follow the size
  tiers: a standard and a memory plan of one size share a minimum, so no real offering offers the
  choice between a cheaper plan with a larger minimum and a dearer one with a smaller minimum that the
  estimate's test fixture builds. A catalog refresh that breaks that alignment must revisit this rule.
  The billed GiB is then `max(storageGiB, the chosen plan's minimum)`, and the plan's included storage
  is subtracted from it, as from `storageGiB` before. It is billed once for the service, a multi-node
  one included, because ADR 0032 counts the databases' storage once for the whole service; a per-node
  storage category (ADR 0047) would bill a plan minimum per node, as it bills `storageGiB`, and no
  snapshot states a plan minimum outside the databases. A database resource with no `storageGiB`
  keeps ADR 0032's `StorageNotIncluded` and is billed no minimum. `Estimate.BilledStorageGiB` is the
  minimum when it raised the size, as for the offering key.
- **Report**: an estimate with a plan (`Estimate.Plan` set) and `BilledStorageGiB` reads
  `(billed at 80 GiB: the plan's minimum)`; one without a plan keeps "the offering's minimum". A
  billed count and a billed size together give one parenthesis, the count note first, joined by `; `:
  `(billed at 2 nodes: the offering's minimum; billed at 80 GiB: the plan's minimum)`.
- **Data**: every plan of UpCloud's *Managed MySQL*, *Managed MySQL Multi-node*, *Managed PostgreSQL*
  and *Managed PostgreSQL Multi-node*: `10` for `rdb.standard.2CPU-8GB`, `rdb.standard.4CPU-16GB` and
  `rdb.memory.2CPU-16GB`, `80` for `rdb.standard.8CPU-32GB` to `rdb.standard.32CPU-128GB` and
  `rdb.memory.4CPU-32GB` to `rdb.memory.16CPU-128GB`, `500` for the larger plans, from the MySQL and
  PostgreSQL configurations pages (2026-12-04; `upcloud/SOURCES.md`, *Managed MySQL*).

### Container registries (issue #557)

#### The inventory (amends ADR 0025 and ADR 0046)

ADR 0025's table *Which fields each category takes* changes one row: `registry.container` takes
`storageGiB` (**yes, the GiB of images stored**), and still no `vcpus`, `memoryGiB`, `count` or
`usage.hoursPerMonth`. The existing field is reused: a registry's stored GiB is storage like a bucket's,
and a new field would be a second name for it. **The inventory stays at schema version 2**: a field that
was refused for one category is now accepted for it, so no valid file changes meaning; an older binary
refuses `storageGiB` on a registry with `inventory.ErrFieldNotForCategory`.

#### The snapshot and the catalog

A registry plan states only its included storage:

```json
{ "name": "S", "storageGiB": 200, "prices": [ ... ] }
```

- `catalog.MatchesOnStorage(c)` reports the categories matched on included storage alone:
  `registry.container` only. On an offering whose every category matches on storage, a plan has
  `VCPUs` 0, `MemoryMilliGiB` 0 and `IncludedStorageGiB` at least 1; anything else is
  `catalog.ErrInvalidPlan`. On any other offering `MemoryMilliGiB` 0 stays refused, as today.
- The snapshot reader makes a plan's `memoryGiB` key optional, as ADR 0046 made `vcpus` optional:
  absent, the plan's memory is 0 and the domain decides; a written `0` is refused with `ErrDecode`, so
  "not given" has one spelling.
- An offering that matches on storage records plans **or** a storage price, never both: both is
  `ErrInvalidPlan` (`offering "Managed Private Registry": a registry offering has plans and a storage
  price`). ADR 0024 reads a storage price beside plans as the price of a GiB beyond the plan; no
  registry page publishes one, so the case is refused, not given a meaning.

#### The estimate

`estimate.PricingOf(registry.container)` is a new method, **`ByStoredGiB`** (value `"stored-gib"`).
`NotPriced` keeps `network.loadbalancer` and `network.dns`. For a registry resource:

1. `no-fit` and the other reasons before it, as today.
2. `no-size`: the resource gives no `storageGiB` (or a NaN, infinite or negative one).
3. On each best candidate offering: with plans, the plans whose `IncludedStorageGiB ≥ storageGiB`
   **cover** it; with a storage price, it is always covered. When every best offering has plans and
   none covers: `no-plan-large-enough`, `Largest` the plan with most included storage (then plan name,
   then offering name). **Not priced at the largest plan**: a plan that cannot hold the images is not
   what the target bills for them, and `Largest` tells the reader how far off the resource is.
4. `not-offered`: no covering offering is offered in the estimate region (ADR 0027, amended).
   A per-GiB offering sold only outside the estimate region prices nothing there, so too-small plans
   beside it keep `no-plan-large-enough` rather than falling through to `not-offered` (issue #817).
5. Each offering's amount in the region: the cheapest covering plan with a price (ties by less
   included storage, then plan name), or `storageGiB × per-GiB`. `no-price` when no offering has one.
6. The lowest amount wins, ties by offering name. `Estimate.Plan` names the plan for a plan-priced
   registry (`Breakdown.Plan` the plan price, not scaled by hours or count: a registry takes neither);
   `Breakdown.Storage` holds the per-GiB amount. No fixed fee, no `StorageNotIncluded`.

"Cheapest covering plan" is ADR 0027's rule; on OVHcloud it is the smallest plan that holds the images,
as issue #557 asks, since the plan prices rise with size. **An unsized registry is `no-size`** ("not
estimated: size unknown"), not `not-priced`: the category is now priced, and the reason tells the user
what to add. The issue's "stays not priced" is read as "is not estimated, never 0".

UpCloud has no registry offering, so its registries stay fit `none` (`no-fit`).

### The report's reason

`estimate.Estimate` gains, set only when `Estimated`:

```go
// BilledCount is the node count the plan was priced at when it differs from
// the resource's count (ADR 0055), and 0 otherwise. NodeCount is the chosen
// offering's NodeCount, set with it.
BilledCount int64
NodeCount   catalog.NodeCount
// BilledStorageGiB is the minimum the storage was priced at when the
// resource's storageGiB is below its offering's MinimumStorageGiB, or,
// for ByPlan, below the chosen plan's MinimumStorageGiB (issue #817), and
// 0 otherwise.
BilledStorageGiB int64
```

The Markdown estimate cell appends, after "(count assumed 1)" and before the hours note:

| Case | Wording |
|---|---|
| lowered to `Max` (any offering) | `(billed at 2 nodes: the offering's maximum; the resource has 3)` |
| raised, `Min == Max` | `(billed at 2 nodes: the offering runs exactly 2)` |
| raised to `Min` | `(billed at 3 nodes: the offering's minimum)` |
| raised to the minimum size | `(billed at 250 GiB: the offering's minimum)` |
| raised to the chosen plan's minimum size (issue #817) | `(billed at 80 GiB: the plan's minimum)` |

"Lowered to `Max`" takes precedence over "runs exactly": a count lowered to the
maximum always takes the first wording, a fixed count included,
`(billed at 2 nodes: the offering's maximum; the resource has 3)` on a `{2, 2}`
offering, so the reader sees the nodes dropped. "Runs exactly" is for a count
raised to a fixed count. One node is singular: `(billed at 1 node: the
offering's maximum; the resource has 2)`. The PDF report
([0049](0049-write-the-pdf-report-with-a-standard-library-writer.md)) words
its Monthly estimate cell as the Markdown report does, so it shows the same words
in the same place. The HTML report shows the amount alone in its estimate cell
since issue #373, with no "count assumed" or hours note, so it gets no billed
wording either. A registry plan is shown by its name and
included storage, `S (200 GiB included)`; the JSON report writes it with `"vcpus": 0` and
`"memoryGiB": "0"`, which the v3 schema already allows.

**The estimate's offering.** Since the plan is chosen among the tied best offerings, the plan an
estimate names (or the largest plan, for `no-plan-large-enough`) may be a tied offering's rather than
the verdict's best offering's: OVHcloud's 8 GiB cache with `node-high-availability` has the best
offering *Databases for Valkey* and the plan `Production B3-8` of the tied *Databases for Valkey
Multi-node*. A plan cell that named only the plan would leave it beside an offering that does not sell
it, so when `Estimate.Offering` differs from `Verdict.BestOffering` the Markdown Plan cell ends with
", on" and the offering as a code span, as in "`Production B3-8` (2 vCPU, 8 GiB), on `Databases for
Valkey Multi-node`", for any plan the cell names, including one the target publishes no price for,
and for the largest plan of the "no plan large enough (largest: …)" cell, and the PDF report's Plan cell ends with the same words, the offering set as a value. A plan on the
best offering leaves the cell as it was. The HTML report's Plan cell shows the plan's name alone
since issue #373, without its size or any other detail, and gets no suffix either: its Best offering
and Plan columns stay one value each, and the PDF, the site's download, carries the full cell.

**JSON report**, `schemaVersion` 3: `$defs/resourceEstimate` gains three optional keys under ADR
0018's rule, as ADR 0048 added its keys: `billedCount` (integer, minimum 1) and `billedStorageGiB`
(integer, minimum 1), each present only when the estimate sets it, and `offering` (a non-empty
string), the offering the estimate is on, present whenever the document writes the estimate's plan
(estimated, `no-price`, `no-storage-price` or `no-plan-large-enough`) and that offering differs from
the resource's `bestOffering`; and, since issue #870 (2026-12-04), `$defs/plan` gains
`minimumStorageGiB` (integer, minimum 1), the fewest GiB the target sells the plan's storage at,
present only when the plan states one; version 2 does not write it (ADR 0018, Versioning: an additive
optional key keeps the version). `assessment-v3.schema.json` and `comparison-v3.schema.json` declare
them, describe `ByStoredGiB` registries in `$defs/plan`'s `vcpus` and `memoryGiB` descriptions ("0
for a registry plan matched on storage alone"), and their reason list drops nothing (`not-priced`
stays for load balancers and DNS). Version 2 writes none of the three keys; the frozen v1 and v2
files do not change (`TestFrozenSchemaFilesAreUnchanged`).

### Data, in the same change

Only facts `SOURCES.md` already records, each with its quoted source:

| Target | Offering | Key |
|---|---|---|
| OVHcloud | *Databases for Valkey* | `nodeCount` `{1, 1}` |
| OVHcloud | *Databases for Valkey Multi-node*, *… Multi-node 3-AZ* | `nodeCount` `{2, 2}` |
| OVHcloud | *Managed MongoDB*, *Managed MongoDB 3-AZ* | `nodeCount` `{3, 3}` |
| OVHcloud | *Managed MongoDB Advanced*, *… Advanced 3-AZ* | `nodeCount` `{3, 7}` |
| OVHcloud | *Managed Private Registry* | plans `S` (200 GiB), `M` (600 GiB), `L` (5120 GiB), priced 17.301, 39.274, 186.15 in `GRA` and `LIM`, and 19.053, 43.216, 208.78 in `MIL` and `PAR` |
| Scaleway | *Managed Database for Redis*, *Managed MongoDB* | `nodeCount` `{1, 1}` |
| Scaleway | *Managed Database for Redis Cluster* | `nodeCount` `{3, 6}` |
| Scaleway | *Managed MongoDB Replica Set* | `nodeCount` `{3, 3}` |
| Scaleway | *Container Registry* | `storagePrices` `0.027`, every region |
| UpCloud | *Managed Valkey* | `nodeCount` `{1, 1}` |
| UpCloud | *Managed Valkey Multi-node* | `nodeCount` `{2, 3}` |
| UpCloud | *File Storage*, *File Storage Encrypted* | `minimumStorageGiB` `250` |

The registry figures come from the OVHcloud prices page (the hourly price × 730, which the page's own
monthly figure equals) and Scaleway's container pricing page ("Private images | €0.027/GB/month",
recorded in GiB as Scaleway's other per-GB prices are). `snapshot/sources_test.go` requires, in each
offering's section, `nodeCount`'s bounds and `minimumStorageGiB` as code spans (`` `2` ``,
`` `250` ``), as it requires a cap. Each `SOURCES.md` paragraph that says "the snapshot cannot hold"
these facts is rewritten to say it does. OVHcloud's *Managed Private Registry* and Scaleway's *Container
Registry* sections move from *Not priced* to *Prices*.

### Left for a follow-up

The other tier counts the `SOURCES.md` files state are left as they are, to keep this change's golden
diffs to the cases above. One follow-up issue records them with this ADR's keys: OVHcloud PostgreSQL
and MySQL (1, 2, 3 by tier), OpenSearch (1, 3, 6) and Kafka (3, 6); Scaleway Kafka (1; 3 to 30);
UpCloud OpenSearch (1; 3 to 15), MySQL and PostgreSQL Multi-node (2 to 3). Counts in multiples of 3 are
billed within the bounds at the resource's count, with no step rule. UpCloud's per-plan database
minimum storage needs a plan key, which the same issue may add under this ADR's pattern, amending this
ADR (done on 2026-12-04, below).

OVHcloud File Storage's 150 GiB minimum (its `SOURCES.md`) is left for when the offering is added to
the snapshot, with `minimumStorageGiB` `150` (done on 2026-12-04, below).

**Done in issue #817 (2026-12-02),** from the pages saved for the December 2026 catalog check: every
count above is stored as `nodeCount` with this ADR's key and rule, except the OVHcloud OpenSearch and
Kafka Enterprise/Advanced counts (6), which have no offering in the snapshot. Item 7's reason is
decided as step 4 of *The estimate* now says (too-small plans beside a per-GiB offering sold only
outside the estimate region keep `no-plan-large-enough`), and item 8's `runsAny` invariant is a comment
in `cheapest`. Recorded since, on 2026-12-04: UpCloud's DNS page's HTTP status (item 6), HTTP 200, in
its `SOURCES.md`. **Done on 2026-12-04 (issue #817, items 2b and 3):** UpCloud's per-plan database
minimum, as the plan key of *A plan's minimum storage* (from the MySQL and PostgreSQL configurations
pages, fetched that day), and OVHcloud *File Storage*, added to the snapshot with `minimumStorageGiB`
`150` from the product page the maintainer saved that day (its `SOURCES.md`). Still open, noted in the
`SOURCES.md` files: billing steps (item 4, UpCloud's 50 GiB increments), still not modelled.

## Alternatives considered

- **Schema version 3 for the new keys.** Rejected for the reason ADRs 0026, 0029 and 0048 gave: every
  offering of every snapshot would be rewritten for data a few offerings have, the snapshots are
  embedded in the binary that reads them, and every snapshot without the keys keeps its meaning.
- **`minNodes` and `maxNodes` as two optional keys.** One key that requires both bounds keeps one
  spelling of "fixed" and no half-bounded offering by omission.
- **Node counts per plan.** No target sells different counts for plans of one tier; a tier is an offering
  (ADR 0011).
- **A count above the maximum makes the offering a worse fit, or not covering.** A fit is about
  capabilities, and OVHcloud's 3-node caches would lose their estimate for a billing fact.
- **An explicit "base tier" rule for ties** (the tied offering with the fewest capabilities the resource
  does not ask for). Fixes the tie, but repeats ADR 0027's rejected "best offering only" in another form
  and needs no fact from the pages; the billed count fixes the tie from the facts, and leaves every
  offering without counts as it is.
- **Choose the plan by the whole estimate** (plan, storage and fee). Rejected by ADR 0027 and still
  coupling the plan to storage prices; the plan × billed count is enough.
- **A new inventory size field for registries** (`storedGiB`). A second name for `storageGiB`.
- **Registry plans with an invented memory or vCPU.** Breaks the "no figure a source does not state"
  rule; a storage-matched category mirrors ADR 0046's memory-matched one.
- **Price a registry larger than every plan at the largest plan, with a reason.** A price for a plan
  that cannot hold the data is not the bill; `no-plan-large-enough` with `Largest` is ADR 0027's rule.
- **Keep an unsized registry `not-priced`.** It would say the category is never priced, which is no
  longer true, and hide the missing size the user can add.

## Consequences

- Snapshot keys: `fixedFees`, `planBillingCapHours`, `global`, `nodeCount`, `minimumStorageGiB` are
  optional, and a plan's `vcpus` and `memoryGiB` are optional on memory- and storage-matched offerings,
  and a plan's `minimumStorageGiB` on any plan of an offering with a storage price that is not priced
  by the GiB (issue #817).
  The next change follows ADR 0007's policy unless an ADR records another exception.
- Goldens change where a resource meets a recorded count or minimum, or is a registry with a size; every
  estimate on offerings without the keys is unchanged.
- Worked figures for the tests (estimate region the default; `count` 1 unless given):

  | Resource | Target, offering | Before | After |
  |---|---|---|---|
  | `storage.file`, 50 GiB | UpCloud *File Storage* | 7.61 (50 × 0.1521) | 38.03 (250 × 0.1521), billed at 250 GiB |
  | `storage.file`, 300 GiB | UpCloud *File Storage* | 45.63 | 45.63 |
  | `cache.redis` 8 GiB, `node-high-availability` | OVHcloud *Valkey Multi-node*, `Production B3-8` | 107.75 | 215.50, runs exactly 2 |
  | the same, `count` 3 | the same | 323.24 | 215.50, maximum; the resource has 3 |
  | `cache.redis` 8 GiB | OVHcloud *Databases for Valkey*, `Discovery B3-8` | 107.75 | 107.75 |
  | `database.mongodb` 2 vCPU, 8 GiB, 100 GiB | OVHcloud *Managed MongoDB*, `Production B3-8` | 120.74 (81.322 + 60 × 0.657) | 283.39 (3 × 81.322 + 39.42), runs exactly 3 |
  | the same | Scaleway *Managed MongoDB*, `MGDB-PRO2-XXS` | 97.80 (Replica Set, 87.8677 + 9.93) | 137.75 (127.823 + 9.93) |
  | the same, `count` 2, `node-high-availability` | Scaleway *Managed MongoDB Replica Set*, `MGDB-PRO2-XXS` | 185.67 | 273.53 (3 × 87.8677 + 9.93), runs exactly 3 |
  | `cache.redis` 6 GiB | Scaleway *Managed Database for Redis*, `RED1-XS` | 73.24 (Cluster) | 100.01 |
  | the same, `count` 2 | Scaleway *Managed Database for Redis Cluster*, `RED1-XS` | 146.49 | 219.73 (3 × 73.2433), minimum |
  | `cache.redis` 4 GiB | UpCloud *Managed Valkey*, `1x2xCPU-4GB` | 86.18 (Multi-node) | 91.25 |
  | `registry.container`, 150 GiB | OVHcloud, `S`, in `GRA` / `PAR` | not priced | 17.30 / 19.05 |
  | `registry.container`, 300 GiB | OVHcloud, `M`, in `GRA` | not priced | 39.27 |
  | `registry.container`, 6000 GiB | OVHcloud | not priced | not estimated: no plan large enough (`L`, 5120 GiB) |
  | `registry.container`, 150 GiB | Scaleway *Container Registry* | not priced | 4.05 (150 × 0.027) |
  | `registry.container`, no size | OVHcloud or Scaleway | not priced | not estimated: size unknown |

- The Markdown and PDF reports show the billed wording in their Monthly estimate cells, in the same
  words and place; the JSON report's v3 writes `billedCount` and `billedStorageGiB`; the HTML report
  shows the amount alone, as since issue #373.
- A plan from a tied offering is named with its offering: the Markdown and PDF Plan cells end with
  ", on" and the offering when the estimate's offering is not the best one, and the JSON report's v3
  writes the estimate's optional `offering` key then (never in v2); the HTML Plan cell keeps the plan's
  name alone. Goldens change only in those cells and keys.
- OVHcloud's MongoDB storage prices are for the tier's 3 nodes (`SOURCES.md`); an Advanced service
  billed above 3 nodes keeps that storage price, low for its extra nodes, as before.
- A source registry is still `partial` on both targets (no `encryption-at-rest`); its estimate is shown
  with that fit.
