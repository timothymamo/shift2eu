# The inventory format

Reference: the inventory file `shift2eu assess` reads, its fields, taxonomy categories, capabilities and
sizes, and the limits the reader enforces. [ADR 0006](../adr/0006-json-inventory-file-format-v1.md)
records version 1 in full and [ADR 0025](../adr/0025-json-inventory-file-format-v2.md) version 2; the
reader is `internal/adapter/source/inventoryfile`. To build one: [Build an inventory from your
cloud](inventory.md); what each source's program fills in: [Inventory sources](inventory-sources.md); why
it is built this way: [How shift2eu works](how-it-works.md#the-inventory-programs).

## The document

An inventory is a JSON object with a version, the source and a list of resources. The reader is strict:
a misspelt key or an unknown value is an error, never ignored. `shift2eu assess` reads versions 1 and 2;
version 2 is version 1 plus a resource's size, usage, workload, relations and monthly cost, all
optional, and is what the inventory guide builds.

```json
{
  "schemaVersion": 2,
  "source": "aws",
  "resources": [
    {
      "id": "shop-db",
      "rawType": "AWS::RDS::DBInstance",
      "category": "database.postgresql",
      "region": "eu-central-1",
      "capabilities": ["point-in-time-restore", "zone-high-availability"],
      "size": { "vcpus": 2, "memoryGiB": 8, "storageGiB": 50 },
      "workload": "shop",
      "monthlyCost": { "amount": 383.25, "currency": "USD" }
    },
    {
      "id": "shop-db-replica",
      "rawType": "AWS::RDS::DBInstance",
      "category": "database.postgresql",
      "region": "eu-central-1",
      "size": { "vcpus": 2, "memoryGiB": 8, "storageGiB": 50 },
      "workload": "shop",
      "relations": [{ "type": "replica-of", "target": "shop-db" }]
    },
    { "id": "shop-cdn", "rawType": "AWS::CloudFront::Distribution", "category": "unclassified" }
  ]
}
```

The [samples](../../examples/) show every field in use.

## Fields

| Field | Required | Meaning |
|---|---|---|
| `schemaVersion` | yes | `2` (or `1`, without the fields below `capabilities`) |
| `source` | yes | The source's name, free text that is not blank; the inventory programs write `aws`, `gcp` or `azure` |
| `resources[].id` | yes, unique | A short name for the resource |
| `resources[].category` | yes | A [taxonomy category](#taxonomy-categories) |
| `resources[].rawType` | no | The source's own type name |
| `resources[].region` | no | The source region; absent for a global resource |
| `resources[].capabilities` | no | [Capabilities](#capabilities) the resource depends on |
| `resources[].size` | no | `vcpus`, `memoryGiB`, `storageGiB` and `count` (instances, nodes or volumes), each optional; see [Sizes](#sizes) |
| `resources[].usage` | no | `hoursPerMonth`, the hours a month the resource runs: 730 when absent, at most 744. Only for compute (`compute.vm`, `compute.baremetal`), Kubernetes (`kubernetes.managed`), database (`database.postgresql`, `database.mysql`, `database.mongodb`), `cache.redis`, `search.opensearch` and `messaging.kafka`; on any other category the inventory is refused |
| `resources[].workload` | no | A free-text name of the application the resource belongs to, such as `shop`. The report groups resources by it, with fits, blockers and an estimate per workload; resources without one are under "No workload" |
| `resources[].relations` | no | A list of `{"type", "target"}`: `type` is `replica-of` (a replica), `dead-letter-queue-of` (a dead-letter queue), `attached-to` (a volume on its server) or `depends-on` (a dependency), and `target` is another resource's `id`. A blocker on a resource is also listed under each resource that `depends-on` it or is a `replica-of` it |
| `resources[].monthlyCost` | no | `{"amount", "currency"}`: what the source charges for the resource a month, from your own bill or cost export; `currency` is an ISO 4217 code such as `USD` or `EUR`. `shift2eu` never reads billing APIs and knows no hyperscaler price; the report shows this cost next to the estimate, per currency, without converting it |

No read-only call says what a resource is for, so the inventory programs never write `workload`,
`relations`, `monthlyCost` or `usage`: you add them.

## Taxonomy categories

The categories (`internal/domain/taxonomy`) are the only bridge between a source and a target.

| Category | What it is |
|---|---|
| `compute.vm` | A virtual machine |
| `compute.baremetal` | A dedicated physical server, with no hypervisor ([ADR 0023](../adr/0023-separate-bare-metal-servers-from-virtual-machines-in-the-taxonomy.md)) |
| `kubernetes.managed` | A managed Kubernetes cluster |
| `storage.object`, `storage.block` | Object storage; a block volume |
| `storage.file` | An NFS file share |
| `database.postgresql`, `database.mysql` | A PostgreSQL or MySQL database |
| `database.mongodb` | A database that speaks the MongoDB wire protocol |
| `cache.redis` | A Redis or Valkey cache |
| `network.loadbalancer` | A load balancer |
| `serverless.function` | A function |
| `serverless.container` | A container image run and scaled with requests |
| `registry.container` | A private OCI image registry |
| `messaging.queue` | A queue |
| `messaging.topic` | A publish-subscribe topic, every subscription getting its own copy of each message |
| `search.opensearch` | A search engine that speaks the OpenSearch REST API: OpenSearch, or Elasticsearch up to 7.10 |
| `messaging.kafka` | A cluster of brokers that speaks the Apache Kafka protocol |
| `network.dns` | A public DNS zone the provider's authoritative name servers serve on the internet: the records of one domain or subdomain, delegated to the provider by NS records at the parent. Private zones, resolvers, health checks and domain registrations are not one. A global resource: write it with no `region` ([ADR 0048](../adr/0048-record-global-offerings-in-target-snapshot-format-v2-and-add-network-dns.md)) |
| `unclassified` | A resource that fits none of the above; it keeps its `rawType` and shows up in the report as a blocker on every target instead of disappearing from the assessment |

[ADR 0046](../adr/0046-add-seven-taxonomy-categories-and-match-cache-plans-on-memory.md) added
`storage.file`, `database.mongodb`, `cache.redis`, `network.loadbalancer`, `serverless.container`,
`registry.container` and `messaging.topic`;
[ADR 0047](../adr/0047-add-search-opensearch-and-messaging-kafka-and-price-their-storage-per-node.md)
`search.opensearch` and `messaging.kafka`.

## Capabilities

| Capability | Meaning |
|---|---|
| `ipv6` | Reachable over IPv6 and can reach IPv6 destinations |
| `point-in-time-restore` | Data can be restored to any moment in a retention window |
| `object-versioning` | Earlier versions of overwritten or deleted objects are kept |
| `node-high-availability` | Keeps serving through the loss of one node, without manual failover |
| `zone-high-availability` | Keeps serving through the loss of a zone; implies `node-high-availability` |
| `read-replicas` | Reads are served from replicas of a primary database |
| `autoscaling` | Capacity is added and removed with load |
| `encryption-at-rest` | Stored data is encrypted |
| `snapshots` | Point-in-time copies of a volume, machine, file share or data set (such as a cache's) are taken |
| `dead-letter-queue` | Messages that keep failing are set aside |
| `sharding` | Data is partitioned across several primary nodes that clients address (a Redis Cluster) |
| `udp` | UDP datagrams are forwarded (a layer 4 load balancer) |
| `dnssec` | The provider signs the DNS zone with DNSSEC and publishes the keys the parent's DS record points at |
| `dns-routing` | The DNS zone's answers depend on the client's location, on weights or on the health of the endpoints |

An offering that serves the category but lacks a capability the resource lists is a partial fit, not a
direct one, and the report names the missing capability.

## Sizes

The size is what `assess` matches a target's plans against and prices
([The report](report.md#estimates)). Which fields a category takes:

| Category | `vcpus`, `memoryGiB` | `storageGiB` | `count` | Priced by |
|---|---|---|---|---|
| `compute.vm`, `compute.baremetal` | per instance or server | yes | instances | plan |
| `kubernetes.managed` | per node | per node | nodes | plan per node, plus the control-plane fee |
| `database.postgresql`, `database.mysql`, `database.mongodb` | yes | yes | nodes | plan, plus storage above what it includes |
| `cache.redis` | `memoryGiB` only, per node | no | nodes | plan per node, matched on memory alone |
| `search.opensearch`, `messaging.kafka` | per data node or broker | per node | data nodes or brokers | plan per node, plus storage above what it includes, per node |
| `storage.block` | no | yes | volumes | GiB |
| `storage.object` | no | stored GiB | no | GiB |
| `storage.file` | no | provisioned GiB | no | GiB |
| `registry.container` | no | stored GiB of images | no | GiB, or the cheapest plan that holds them |
| `serverless.function` | `memoryGiB` only | no | no | not estimated (priced by usage) |
| `messaging.queue`, `messaging.topic`, `serverless.container` | no | no | no | not estimated (priced by usage) |
| `network.loadbalancer`, `network.dns` | no | no | no | not estimated (not priced) |
| `unclassified` | no | no | no | not estimated |

- A field a category does not take is an error that names it. A resource without the fields its
  category is priced by shows "not estimated: size unknown", never €0.
- A container registry's size is the GiB of images it stores, as `storageGiB`: the sum of its
  repositories' image sizes, from the storage the source's console shows for the repository or registry
  ([ADR 0055](../adr/0055-bill-node-counts-and-minimum-sizes-and-price-registries-by-stored-gib.md)).
- A high-availability database (an RDS Multi-AZ instance, a `REGIONAL` Cloud SQL instance, an Azure
  flexible server with `ZoneRedundant` or `SameZone` high availability) gets no `count` from the
  programs, and its estimate says "(count assumed 1)" until you set one. Before you count its standby as
  a second node, check whether the target's plan already includes the standby (for example a
  "Multi-node" plan): if it does, a `count` of 2 doubles the estimate.

## Limits

`assess` refuses, with exit code 1 and one line on standard error:

- a file it cannot read exactly (an unknown key, an unknown category, a duplicate `id`, a relation
  whose `target` is no resource of the inventory): the line names the file and the field by its path
  ([Validate the result](inventory.md#validate-the-result) shows examples);
- a file over 10 MiB, more than 50,000 resources, more than 32 capabilities on one resource, or more
  than 32 relations on one resource. Split a larger estate into several inventories, by region or
  project.

`--inventory` takes a path; standard input is not supported.
