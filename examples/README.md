# Sample inventories

Reference: the dummy inventories in this directory, to try `shift2eu` on, or to show it in a demo,
without a cloud account; the files are `<source>/inventory.json`, and `test/examples` holds them to
what this page says. Each describes the same small web shop as it might run on one source:

| Directory | Source | Resources |
|---|---|---|
| [`aws/`](aws/) | AWS | 19 |
| [`gcp/`](gcp/) | GCP | 16 |
| [`azure/`](azure/) | Azure | 13 |

## What the shop runs

Web VMs (one of them a scaling group), on GCP a bare-metal search server, a data volume, an object
storage bucket with versioning, a PostgreSQL database with point-in-time restore, read replicas and node
or zone high availability, a MySQL database, a managed Kubernetes cluster, a function, an order queue
with a dead-letter queue, and a CDN (and on AWS and Azure a DNS zone) that `shift2eu` does not classify
(`unclassified`, with its `rawType`). On AWS it also has a sharded Redis cache, a DocumentDB (MongoDB)
cluster, an SNS topic, a container registry and two OpenSearch domains (product search and log search);
on GCP a Cloud Run service, a Filestore file share and a public DNS zone with DNSSEC and routing policies
(`network.dns`, global: no region); on Azure a load balancer with UDP rules and an HDInsight Kafka
cluster for the shop's events. Together the samples use every taxonomy category and every capability,
and give every fit (direct, partial, none) on at least one target, so a report shows all its sections.

## Fits of the newer categories

The ten categories added after the first ones, by the fit the embedded catalog snapshots give them
(from the goldens under `test/examples/testdata/`):

| Category | Sample | OVHcloud | Scaleway | UpCloud |
|---|---|---|---|---|
| `cache.redis` | AWS | partial | partial | partial |
| `database.mongodb` | AWS | direct | partial | none |
| `messaging.topic` | AWS | none | partial | none |
| `registry.container` | AWS | partial | partial | none |
| `search.opensearch` (`shop-product-search`) | AWS | direct | partial | partial |
| `search.opensearch` (`shop-log-search`) | AWS | direct | partial | direct |
| `serverless.container` | GCP | none | direct | none |
| `storage.file` | GCP | partial | none | partial |
| `network.dns` | GCP | partial | partial | none |
| `network.loadbalancer` | Azure | direct | partial | partial |
| `messaging.kafka` | Azure | direct | partial | none |

A `none` fit reads "no offering in the `<target>` catalog". The reports are the reference; this table
follows them.

## Sizes, workloads, relations and costs

- Each resource that a target prices has a size (vCPU and memory, or stored GiB, and a count of
  instances or nodes), so the reports show a plan and a monthly estimate per resource and a cost
  summary.
- Every PostgreSQL and MySQL database gives its stored GiB too; where that is more than its plan
  includes, the estimate adds the target's price for the extra storage (OVHcloud's plans include some,
  Scaleway's and UpCloud's none). The AWS DocumentDB cluster gives none.
- Resources belong to named workloads (`shop`, and `media` or `catalog`), so the reports group them;
  the AWS sample leaves its legacy MySQL database in no workload.
- Relations of all four types link them: a volume `attached-to` its server, a dead-letter queue
  `dead-letter-queue-of` its queue, a read replica `replica-of` its database (GCP), and `depends-on`,
  which makes a blocker on the order queue show up under the web server.
- In the AWS and GCP samples one resource runs only part of the month (`hoursPerMonth` under `usage`),
  and some resources give a made-up `monthlyCost`, so the reports show the source's cost for part of the
  estate next to the estimate.

## Format

Each file is an inventory in format version 2 ([The inventory format](../docs/guide/inventory-format.md),
[ADR 0025](../docs/adr/0025-json-inventory-file-format-v2.md), which amends
[ADR 0006](../docs/adr/0006-json-inventory-file-format-v1.md)). Its `rawType` is the source's own
resource type name: AWS CloudFormation types (`AWS::EC2::Instance`), GCP Cloud Asset Inventory asset
types (`compute.googleapis.com/Instance`) and Azure Resource Manager types
(`Microsoft.Compute/virtualMachines`).

**Everything here is made up.** The names are invented; the only account ID, address range and
domain a sample may use are the documentation values `123456789012`, `192.0.2.0/24` and
`example.com` (or `.example`). `test/examples` holds the samples to that, checks that each one is a
valid inventory that assesses against every target, and pins the reports the walkthrough quotes as
golden files. The archives do not hold the repository's tests, so links to `test/` from these pages
work only in a clone.

To assess one, from a clone (`make build`, then `./bin/shift2eu`) or an unpacked release archive
(`./shift2eu`, with an `.exe` suffix on Windows):

```bash
./bin/shift2eu assess --inventory examples/aws/inventory.json --target all
```

[Try it](../docs/guide/try-it.md) walks through the CLI and the container image with these samples;
[The report](../docs/guide/report.md) says how to read the result.
