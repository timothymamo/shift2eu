# The report

Reference: what each section of the report `shift2eu assess` writes holds, and the rules behind its fits,
plans and monthly estimates, from the assessment in `internal/domain/assessment` and
`internal/domain/estimate`. The excerpts are quoted from golden files in
[`test/examples/testdata/`](../../test/examples/testdata/), rendered from the AWS sample
(`examples/aws/inventory.json`) against Scaleway, or every target; a test holds them to the goldens. The
command, its flags and formats: [Assess an inventory](assess.md); why estimates and comparisons read as
they do: [How shift2eu works](how-it-works.md#estimates-and-comparisons); a report made step by step:
[Try it](try-it.md).

## Sections

A report for one target holds, in order: the header (inputs, catalog snapshot, region), the
**Summary** (fits counted), **Resources**, **Required changes**, **Blockers**, **Workloads** and the
**Cost estimate**. A comparison of several targets starts with a **Comparison** and then holds each
target's own report one heading level lower. With `--no-estimate` the report has no plan or estimate
column, no cost summary, no estimate in the workloads and no source cost, and says nothing about prices;
everything else is the same. The PDF holds the same content in the same order
([Assess an inventory](assess.md#usage)).

## Fits

Every resource gets a **fit** for its taxonomy category on the target:

- **direct**: the best offering offers every capability the resource uses. It moves as it is.
- **partial**: the target has an offering in the resource's category, but not with every capability the
  resource uses. It moves with changes.
- **none**: the target has no offering in the category, the resource is `unclassified` ("not
  classified"), or, with `--region`, its only offerings are elsewhere ("not offered in `<region>`"). It
  does not move without a different design.

Without `--region`, regions are not compared: a fit says what the target offers, not where. A resource's
size never changes its fit.

## Resources

One row per resource: its ID, raw type, taxonomy category, fit, best offering, plan, monthly estimate,
relations and the reasons for the fit. A direct row, a direct row with a plan, and an unclassified row:

```markdown
| ID | Raw type | Category | Fit | Best offering | Plan | Monthly estimate | Relations | Reasons |
|---|---|---|---|---|---|---|---|---|
| `shop-assets` | `AWS::S3::Bucket` | `storage.object` | direct | `Object Storage` |  | €4.03 |  | `Object Storage` offers every capability the resource uses |
| `shop-cdn` | `AWS::CloudFront::Distribution` | `unclassified` | none |  |  | not estimated: no fit | depends-on `shop-assets` | not classified |
| `shop-web-2` | `AWS::EC2::Instance` | `compute.vm` | direct | `Instances` | `PLAY2-MICRO` (4 vCPU, 8 GiB) | €19.83 (count assumed 1) (boot volume not included) |  | `Instances` offers every capability the resource uses |
```

`shop-web-2` asks for 2 vCPU and 8 GiB, and the cheapest plan that covers both has 4 vCPU. It runs 360
hours a month, so it costs about half its plan's €40.21; its count is not given and is taken as 1. A
Scaleway Instance's plan includes no disk and `shop-web-2` gives no disk size, so the estimate is the
plan alone.

**Ties.** Offerings tie when they have the same fit and lack as many of the resource's capabilities;
among them, the best offering is the first by name, and the plan and the estimate are that offering's.
The others are named as a tie:

```markdown
| `shop-eks` | `AWS::EKS::Cluster` | `kubernetes.managed` | direct | `Kubernetes Kapsule` (tie: `Kubernetes Kapsule Dedicated`) | `PRO2-XS` (4 vCPU, 16 GiB) | €245.72 (730 hours assumed) (boot volume not included) | depends-on `shop-db` | `Kubernetes Kapsule` offers every capability the resource uses |
```

Tied offerings lack the same number of capabilities, not always the same ones, and their prices differ,
so check a tie's own capabilities and prices before you pick it.

**Global offerings** are marked "(global)" after their name
([Global offerings](assess.md#global-offerings)).

## Estimates

An estimate is the target's monthly list price in EUR, excluding VAT and discounts, on the retrieval date
of the catalog snapshot, which the report shows next to every total; a newer release can embed newer
prices. Network traffic, IP addresses, load balancers and support are not priced. The rules are in
[ADR 0027](../adr/0027-match-plans-and-estimate-monthly-prices-in-a-domain-package.md).

- **Plan.** For a resource with a size and a fit other than `none`, the plan is the cheapest plan of
  its best offering whose vCPU and memory are each at least the resource's; ties go to fewer vCPU, then
  less memory, then the name. A `cache.redis` resource is matched on its memory alone, and a cache plan
  whose target gives no vCPU count is shown by its memory, "8 GiB"
  ([ADR 0046](../adr/0046-add-seven-taxonomy-categories-and-match-cache-plans-on-memory.md)). A size no
  plan covers shows "no plan large enough" with the largest plan's size.
- **Container registries.** A `registry.container` resource is priced by the GiB of images it stores
  (`storageGiB`): stored GiB × the per-GiB price where the target prices a GiB (Scaleway), or the
  cheapest plan whose included storage holds the images where it sells plans (OVHcloud), shown as
  "`S` (200 GiB included)". More than the largest plan holds shows "no plan large enough" with that
  plan, never its price; a registry without `storageGiB` shows "size unknown"
  ([ADR 0055](../adr/0055-bill-node-counts-and-minimum-sizes-and-price-registries-by-stored-gib.md)).
- **Billed counts and minimum sizes.** Some tiers run a fixed number of nodes, or bill a minimum size,
  and a plan can bill a minimum storage of its own (UpCloud's database plans). The estimate prices
  what the target bills and says so in the cell: "(billed at 2 nodes: the offering runs exactly 2)",
  "(billed at 3 nodes: the offering's minimum)", "(billed at 2 nodes: the offering's maximum; the
  resource has 3)", "(billed at 250 GiB: the offering's minimum)" or "(billed at 80 GiB: the plan's
  minimum)". A billed count and a billed size share one parenthesis, the count first: "(billed at
  2 nodes: the offering's minimum; billed at 80 GiB: the plan's minimum)". Among tied offerings, one
  that runs the resource's node count is preferred, and when the plan is that tied offering's rather
  than the best offering's the Plan cell names it: "`Production B3-8` (2 vCPU, 8 GiB), on `Databases for
  Valkey Multi-node`". The version 3 JSON report carries `billedCount`, `billedStorageGiB`, the
  estimate's `offering` and, when the plan states one, its `minimumStorageGiB` (ADR 0055).
- **Monthly estimate** = plan price × `count` × `hoursPerMonth` / 730, plus storage above what the plan
  includes × the offering's per-GiB price. That storage is per node, × `count`, for compute
  (`compute.vm`, `compute.baremetal`), Kubernetes nodes (`kubernetes.managed`), search
  (`search.opensearch`) and Kafka (`messaging.kafka`); a managed database's (`database.*`) is the
  service's data, counted once
  ([ADR 0047](../adr/0047-add-search-opensearch-and-messaging-kafka-and-price-their-storage-per-node.md)).
  A cache (`cache.redis`) has no storage. Block, object and file storage are priced per GiB alone. A
  `count` that is not given is taken as 1, and an `hoursPerMonth` that is not given as 730; the cell
  says "(count assumed 1)" or "(730 hours assumed)". Amounts are rounded to the cent only when shown.
- **Storage not included.** Some plans include no disk: their storage is sold per GiB apart from the
  plan (OVHcloud Gen 3 Instances, Managed Kubernetes nodes and the 3-node OpenSearch Gen 3 Production
  plans, Scaleway Instances, Kubernetes Kapsule nodes and Managed Databases, UpCloud Cloud Native
  servers and Managed MySQL and PostgreSQL). For a resource that gives no `storageGiB` on such a plan,
  the estimate is the plan alone and the cell says so: "(boot volume not included)" for a server or
  Kubernetes node (`compute.vm`, `compute.baremetal`, `kubernetes.managed`), "(data storage not
  included)" for a managed database (`database.*`), a search cluster (`search.opensearch`) or a Kafka
  cluster (`messaging.kafka`). No size is guessed: give `storageGiB` and the storage is priced, and the
  note goes; `storageGiB: 0` says the resource needs none. A total counts the estimates that carry the
  note, for instance "€587.58 per month for 8 of 11 resources (storage not included in 4 estimates)"
  (an illustration, not the sample's figure). In the JSON report the estimate carries
  `"storageNotIncluded": "boot-volume"` or `"data-storage"` (accept any other value too), and the total
  `"storageNotIncluded"` with the count; both are left out when there is nothing to say
  ([ADR 0032](../adr/0032-say-when-an-estimate-leaves-out-storage-its-plan-does-not-include.md)).
- **Hourly prices.** A target that publishes hourly prices has them converted at 730 hours a month in
  its snapshot. UpCloud bills a server at most 672 hours a month, so its plans are priced at no more
  than 672 hours however long they run
  ([ADR 0029](../adr/0029-cap-the-billed-hours-of-an-offerings-plans-in-target-snapshot-format-v2.md)).
- **Fixed fees.** An offering's fixed monthly fee, such as a paid Kubernetes control plane, is added
  once per resource (one cluster), scaled by hours / 730 and never multiplied by `count` (its nodes)
  ([ADR 0026](../adr/0026-add-an-optional-fixed-monthly-fee-per-offering-to-snapshot-format-v2.md)). A
  fee alone never makes an estimate.
- **Not estimated.** A resource that cannot be priced says "not estimated" and why: `no fit`,
  `usage-priced` (`serverless.function`, `serverless.container`, `messaging.queue`,
  `messaging.topic`), `not priced` (`network.loadbalancer`: billed per size, and `network.dns`: billed
  per zone and per query, neither of which an inventory field records;
  `not-priced` in the JSON report), `size unknown` (a version 1 inventory, or a resource without the
  size its category is priced by), `no plan` (the offering lists none), `no plan large enough`,
  `not offered in <region>` (the offering is not sold in that region), or `no price in <region>` /
  `no storage price in <region>` (the offering is sold there but the snapshot has no price for it). It
  is never priced at €0. For example, `shop-log-search` asks for 80 GiB a node, resized from 100 GiB to
  fit the storage UpCloud's OpenSearch plans include; above it UpCloud reports "not estimated: no
  storage price" in the region.
- **Totals** add only the estimated resources and say how many they cover, for instance "€587.58 per
  month for 8 of 11 resources". A total that covers none of its resources gives no amount, only why:
  "none of 2 resources could be estimated (usage-priced, not offered in `GRA`)", each reason once, in
  the order above.

## Required changes

Every partial resource, with the capabilities its best offering lacks: what you would have to replace,
rebuild or do without on that target.

```markdown
## Required changes

- `shop-db`: `point-in-time-restore` (not offered by `Managed Database for PostgreSQL and MySQL High Availability`)
- `shop-legacy-mysql`: `point-in-time-restore` (not offered by `Managed Database for PostgreSQL and MySQL High Availability`)
- `shop-orders`: `encryption-at-rest` (not offered by `Queues`)
...
```

## Blockers

Every resource whose fit is none, with the reason. Blockers are a result, not a failure: `assess` still
exits 0. A blocker on a resource is also listed under every resource that `depends-on` it or is a
`replica-of` it, as "affected by a blocker on `<id>`" (direct relations only, never transitively); their
own fit does not change. On OVHcloud, for the AWS sample:

```markdown
### Blockers

- `shop-cdn`: not classified
- `shop-order-events`: no offering in the `OVHcloud` catalog for `messaging.topic`
- `shop-orders`: no offering in the `OVHcloud` catalog for `messaging.queue`
- `shop-orders-dlq`: no offering in the `OVHcloud` catalog for `messaging.queue`
- `shop-thumbnailer`: no offering in the `OVHcloud` catalog for `serverless.function`
- `shop.example.com`: not classified
- `shop-order-events`: affected by a blocker on `shop-orders`
- `shop-web-1`: affected by a blocker on `shop-orders`
```

## Workloads

The resources grouped by the `workload` the inventory names
([ADR 0028](../adr/0028-group-workloads-note-blocked-relations-and-sum-the-source-cost-in-the-assessment.md)),
each with its fits, its estimate, the source's cost and its blockers. Resources that name none are under
"No workload"; an inventory that names no workload at all has no Workloads section.

```markdown
## Workloads

### `media`

- Fit: 2 direct, 0 partial, 1 none
- Monthly estimate: €4.03 per month for 1 of 3 resources, list prices on 2026-12-01, excluding VAT and discounts
- Source cost: none in the inventory
- Blockers:
  - `shop-cdn`: not classified

### `shop`

- Fit: 4 direct, 10 partial, 1 none
- Monthly estimate: €2,335.79 per month for 11 of 15 resources (storage not included in 5 estimates), list prices on 2026-12-01, excluding VAT and discounts
- Source cost: `USD` $518.92 for 4 of 15 resources
- Blockers:
  - `shop.example.com`: not classified

### No workload

- Fit: 0 direct, 1 partial, 0 none
- Monthly estimate: €66.39 per month for 1 of 1 resource, list prices on 2026-12-01, excluding VAT and discounts
```

## Cost estimate

The report ends with the total of the estimated resources, how many of them there are, the basis of the
prices and the region they are for. Where resources give a `monthlyCost`, each workload and the total
show the source's cost per currency, never converted, and how many resources it covers. It is the
user's own figure, from their bill; the tool never reads billing data. The source's cost is shown only
with estimates on.

```markdown
## Cost estimate

- Total: €2,406.21 per month for 13 of 19 resources (storage not included in 5 estimates)
- Estimate: list prices on 2026-12-01, excluding VAT and discounts; a fixed fee is the offering's listed fee
- Prices in `fr-par`
- Hours: plan price × count × hours / 730, 730 hours for a resource that gives none
- Source cost: `USD` $518.92 for 4 of 19 resources
```

## Comparison

With `--target all` or a list, the report starts with the targets side by side: the fits counted and
the estimated total per target, one row per resource with its fit, best offering and estimate on each
target, and the resources that are blockers on every target (**Blockers on every target**). It states
facts per target; it does not rank the targets or recommend one. The totals are side by side, not
ranked: each covers the resources that target can price, and a lower total over different resources
says little.

```markdown
| ID | Category | `OVHcloud` fit | `OVHcloud` best offering | `OVHcloud` monthly estimate | `Scaleway` fit | `Scaleway` best offering | `Scaleway` monthly estimate | `UpCloud` fit | `UpCloud` best offering | `UpCloud` monthly estimate |
|---|---|---|---|---|---|---|---|---|---|---|
| `shop-db` | `database.postgresql` | direct | `Managed PostgreSQL Multi-node Advanced` | €587.80 (count assumed 1) (billed at 3 nodes: the offering runs exactly 3) (730 hours assumed) | partial | `Managed Database for PostgreSQL and MySQL High Availability` | €81.29 (count assumed 1) (730 hours assumed) | direct | `Managed PostgreSQL Multi-node` | €156.14 (count assumed 1) (billed at 2 nodes: the offering's minimum) (730 hours assumed) |
| `shop-thumbnailer` | `serverless.function` | none |  | not estimated: no fit | direct | `Serverless Functions` | not estimated: usage-priced | none |  | not estimated: no fit |
```
