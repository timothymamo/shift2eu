# Inventory sources

Reference: for AWS, GCP and Azure, what the inventory guide's commands keep of the providers' output,
which sizes the programs (`docs/guide/inventory/aws.jq`, `gcp.jq` and `azure.jq`) fill in, and how they
classify each resource type into a taxonomy category and derive its capabilities. The commands and the
steps: [Build an inventory from your cloud](inventory.md); the fields, categories and capabilities:
[The inventory format](inventory-format.md); why the programs work this way:
[How shift2eu works](how-it-works.md#the-inventory-programs).

## What every program does

- It recognises each input by its shape, not by its file name, and a file may hold several JSON
  documents one after the other; the program's header lists the shapes it reads.
- It writes short IDs (an instance ID, a bucket, database or queue name), never an ARN, a full GCP
  resource name or an Azure resource ID. Two resources with the same short name, such as a function and
  a queue both called `orders`, get their type and region appended (`orders (AWS::SQS::Queue,
  eu-central-1)`). Two Route 53 hosted zones with the same name, such as a public and a private zone both
  called `shop.example.com.`, each get their zone ID appended instead (`shop.example.com.
  (Z0123456789ABCDEFGHIJ)`); a zone whose name no other zone shares keeps its plain name.
- It fills in the sizes the read-only calls give and leaves out any they do not, never guessing; the
  *Not filled in* lists below are yours to add.
- Categories per program: every program classifies into the seven categories ADR 0046 adds where the
  source has such a service: AWS and Azure into all seven, GCP into all but `database.mongodb` (no GCP
  service is classified as one; Firestore stays `unclassified`, PRD #552). Of the two categories ADR 0047
  adds (PRD #571), the AWS program classifies into both, the GCP and Azure programs into
  `messaging.kafka` (neither source runs a managed OpenSearch): a search service on Azure, or an Event
  Hubs namespace, is listed as `unclassified`. Every program classifies a public DNS zone (a Route 53
  hosted zone, a Cloud DNS managed zone, an Azure DNS zone) into `network.dns` (ADR 0048, PRD #581).
- Some target tiers have a minimum billed size or a fixed node count, which the estimate applies
  ([ADR 0055](../adr/0055-bill-node-counts-and-minimum-sizes-and-price-registries-by-stored-gib.md)): a
  share smaller than a target's smallest file share is priced at that minimum, a 1-node cache on a 2-node
  tier at 2 nodes, and a 3-node cache on a tier of at most 2 nodes at 2; the estimate says so
  ([The report](report.md#estimates)). Each target's `SOURCES.md` names its minimums and node counts.

## AWS

### What the AWS calls keep

- The search and Kafka calls keep only how each domain, collection or cluster is set up: never a
  domain's access policy, security or Cognito options or endpoints, a collection's endpoints, or a
  cluster's broker addresses or ZooKeeper connection strings. A region where OpenSearch Serverless or MSK
  does not run answers with an error on stderr and an empty file, which the program reads as no
  resources.
- `sns get-topic-attributes` keeps only the topic's ARN and its KMS key: the attributes it leaves out
  include the owner's account ID and the topic's access policy.
- Route 53 is global: `list-hosted-zones` returns every hosted zone of the account from any region, so
  each region's directory holds the same three `route53-*.json` files, and the program lists each zone
  once. `get-dnssec` and `list-resource-record-sets` run only for public zones: Route 53 signs only
  public zones ("DNSSEC signing is supported only for public hosted zones"), and a private zone is not
  classified. Each call asks for one zone by its ID with the `/hostedzone/` prefix removed: AWS's
  reference describes the ID as "A unique string used to identify a hosted zone" of at most 32
  characters, and the API's request path, `/2013-04-01/hostedzone/{Id}/dnssec`, already holds the
  prefix. Each loop writes one JSON list with an entry per zone, `Id` as the list wrote it. A call that
  fails prints its error on stderr and leaves its zone out of the list, so that zone gets neither
  `dnssec` nor `dns-routing`. `get-dnssec` keeps only `Status.ServeSignature` (`SIGNING`,
  `NOT_SIGNING`, `DELETING`, `ACTION_NEEDED` or `INTERNAL_FAILURE`), never the key-signing keys, and
  `list-resource-record-sets` keeps only the number of routed record sets, never a record's name,
  values, set identifier, health check, traffic policy instance or routing settings.
- S3 is global: `list-buckets` returns every bucket from any region, and the program lists each bucket
  once. A bucket's region comes from the `BucketRegion` field, which recent versions of the AWS CLI
  version 2 print; with an older CLI, buckets have no region.
- A search domain, a collection and a Kafka cluster get the region of their ARN, as every other AWS
  resource; the ARN itself, which carries the account ID, stays out of the inventory. Two of the same
  name in two regions are two entries, each with its region.

### AWS sizes

| Resource | Size | From |
|---|---|---|
| EC2 instance | `vcpus`, `memoryGiB` | its `InstanceType`, looked up in `ec2 describe-instance-types` (`VCpuInfo.DefaultVCpus`, `MemoryInfo.SizeInMiB` / 1024) |
| EBS volume | `storageGiB` | `ec2 describe-volumes`, `Volumes[].Size` |
| RDS DB instance (not in a DB cluster) | `storageGiB` | `rds describe-db-instances`, `DBInstances[].AllocatedStorage` |
| RDS DB instance (not in a DB cluster), single-node | `count`: 1 | `rds describe-db-instances`, `DBInstances[].MultiAZ` not true |
| EKS cluster | `count` | the sum of its managed node groups' `scalingConfig.desiredSize` (`eks describe-nodegroup`) |
| ElastiCache replication group | `count` | its nodes, primary and replicas of every shard: `elasticache describe-replication-groups`, the number of `MemberClusters` |
| ElastiCache cluster outside a group | `count` | `elasticache describe-cache-clusters`, `NumCacheNodes` |
| DocumentDB cluster | `count` | its instances: the `rds describe-db-instances` entries of engine `docdb` with its `DBClusterIdentifier` |
| EFS file system | `storageGiB` | `efs describe-file-systems`, `SizeInBytes.Value` / 1073741824 |
| OpenSearch Service domain (OpenSearch or Elasticsearch 7.x) | `vcpus`, `memoryGiB` per data node | its `ClusterConfig.InstanceType` without `.search` (`r6g.large.search` is `r6g.large`), looked up in `ec2 describe-instance-types` |
| OpenSearch Service domain | `count` | `opensearch describe-domains`, `ClusterConfig.InstanceCount` (the data nodes; dedicated master and warm nodes are not counted) |
| OpenSearch Service domain on EBS | `storageGiB` per data node | `opensearch describe-domains`, `EBSOptions.VolumeSize` when `EBSOptions.EBSEnabled` is true |
| MSK provisioned cluster | `vcpus`, `memoryGiB` per broker | its `BrokerNodeGroupInfo.InstanceType` without `kafka.` (`kafka.m5.large` is `m5.large`), looked up in `ec2 describe-instance-types` |
| MSK provisioned cluster | `count`, `storageGiB` per broker | `kafka list-clusters-v2`, `Provisioned.NumberOfBrokerNodes` and `BrokerNodeGroupInfo.StorageInfo.EbsStorageInfo.VolumeSize` |

A search data node's or a Kafka broker's size is that of the EC2 type of the same name: AWS's API
references call a broker type "the type of Amazon EC2 instances to use for brokers", and its MSK
broker-size page points to the EC2 instance types for their sizes. A type with no EC2 twin is not looked
up, and its resource gets no `vcpus` or `memoryGiB`: the OpenSearch-optimized families (`or1`, `or2`,
`om2`, `oi2`) and MSK Express brokers (`express.m7g.large`, which also have no volume to size, since MSK
manages their storage).

Not filled in (add them by hand where you want an estimate):

- an RDS instance's vCPU and memory (from its `DBInstanceClass`, such as `db.m5.large`);
- the storage of an instance in a DB cluster (Aurora, or an RDS Multi-AZ DB cluster), whose storage
  belongs to the cluster (`AllocatedStorage` does not describe an instance with a
  `DBClusterIdentifier`);
- the `count` of a Multi-AZ instance: it has a standby, and how many nodes a standby counts as depends on
  how a target prices high availability, so the estimate says "(count assumed 1)" until you set it
  ([Sizes](inventory-format.md#sizes));
- an EKS cluster's per-node vCPU and memory (from its node groups' `instanceTypes`);
- an Auto Scaling group's instance size and count;
- an S3 bucket's stored GiB (the `BucketSizeBytes` metric in CloudWatch);
- an ElastiCache cache's memory per node (from its `CacheNodeType`, such as `cache.m6g.large`; the
  ElastiCache queries project `CacheNodeType` for this alone, `aws.jq` does not read it);
- a DocumentDB cluster's vCPU and memory per instance (from its `DBInstanceClass`, such as
  `db.r6g.large`), as for an RDS instance. A DocumentDB cluster gets no `storageGiB`: its storage is the
  cluster volume, which `AllocatedStorage` does not describe, as for Aurora;
- the vCPU and memory of a search domain or Kafka cluster on a type with no EC2 twin (above), from AWS's
  pricing pages, and the storage of a domain on instance storage (such as `i3` or `r6gd`, `EBSEnabled`
  false);
- an ECR repository's stored GiB of images ([Sizes](inventory-format.md#sizes)).

No size at all: an ElastiCache Serverless cache (it names no node type, and its data storage setting is
a limit, not a size), an OpenSearch Serverless collection and an MSK Serverless cluster (they name no
node or broker, and are billed by usage: OCUs, partitions and throughput), so the estimate says "not
estimated: size unknown". EFS has no provisioned size: `SizeInBytes` is the metered size of the data
stored (AWS says it is exact only when the file system has not changed for a couple of hours), and the
targets bill provisioned space, so set `storageGiB` to the size you will provision if it differs.

### AWS classification

The `rawType` is the resource's AWS CloudFormation type.

| `rawType` | Category | Read from |
|---|---|---|
| `AWS::EC2::Instance`, a `*.metal` or `*.metal-*` instance type (such as `m5.metal`, `c7i.metal-24xl`) | `compute.baremetal` | `ec2 describe-instances` |
| `AWS::EC2::Instance`, any other instance type | `compute.vm` | `ec2 describe-instances` |
| `AWS::AutoScaling::AutoScalingGroup` | `compute.vm` | `autoscaling describe-auto-scaling-groups` |
| `AWS::EC2::Volume` | `storage.block` | `ec2 describe-volumes` |
| `AWS::S3::Bucket` | `storage.object` | `s3api list-buckets` |
| `AWS::RDS::DBInstance`, engine `postgres` or `aurora-postgresql` | `database.postgresql` | `rds describe-db-instances` |
| `AWS::RDS::DBInstance`, engine `mysql` or `aurora-mysql` | `database.mysql` | `rds describe-db-instances` |
| `AWS::RDS::DBInstance`, any other engine but `docdb` (MariaDB, Oracle, SQL Server, Neptune) | `unclassified` | `rds describe-db-instances` |
| `AWS::DocDB::DBCluster`: one per DocumentDB cluster, from the instances of engine `docdb`, grouped by `DBClusterIdentifier` | `database.mongodb` | `rds describe-db-instances` |
| `AWS::RDS::DBCluster` (Aurora or DocumentDB) | none: its instances stand for it | `configservice select-resource-config` |
| `AWS::ElastiCache::ReplicationGroup`, engine `redis` or `valkey` | `cache.redis` | `elasticache describe-replication-groups` |
| `AWS::ElastiCache::CacheCluster` not in a replication group, engine `redis` or `valkey` | `cache.redis` | `elasticache describe-cache-clusters` |
| `AWS::ElastiCache::ServerlessCache`, engine `redis` or `valkey` | `cache.redis` | `elasticache describe-serverless-caches` |
| `AWS::ElastiCache::*` of engine `memcached` | `unclassified` | the same calls |
| `AWS::ElasticLoadBalancingV2::LoadBalancer`, type `application` or `network` | `network.loadbalancer` | `elbv2 describe-load-balancers` |
| `AWS::ElasticLoadBalancingV2::LoadBalancer`, type `gateway` | `unclassified` | `elbv2 describe-load-balancers` |
| `AWS::ElasticLoadBalancing::LoadBalancer` (Classic) | `network.loadbalancer` | `elb describe-load-balancers` |
| `AWS::EFS::FileSystem` | `storage.file` | `efs describe-file-systems` |
| `AWS::EKS::Cluster` | `kubernetes.managed` | `eks describe-cluster` |
| `AWS::Lambda::Function` | `serverless.function` | `lambda list-functions` |
| `AWS::SQS::Queue` | `messaging.queue` | `sqs get-queue-attributes` |
| `AWS::SNS::Topic` | `messaging.topic` | `sns get-topic-attributes` |
| `AWS::OpenSearchService::Domain`, engine `OpenSearch_*` or `Elasticsearch_7.*` | `search.opensearch` | `opensearch describe-domains` |
| `AWS::OpenSearchService::Domain`, engine `Elasticsearch_1.5` to `Elasticsearch_6.8` | `unclassified` | `opensearch describe-domains` |
| `AWS::OpenSearchServerless::Collection` | `search.opensearch` | `opensearchserverless batch-get-collection` |
| `AWS::MSK::Cluster` (provisioned) | `messaging.kafka` | `kafka list-clusters-v2` |
| `AWS::MSK::ServerlessCluster` | `messaging.kafka` | `kafka list-clusters-v2` |
| `AWS::Route53::HostedZone`, a public zone (`PrivateZone` false) | `network.dns`, with no region | `route53 list-hosted-zones` |
| `AWS::Route53::HostedZone`, a private zone (`PrivateZone` true) | `unclassified` | `route53 list-hosted-zones` |
| `AWS::Route53::HostedZone`, `AWS::Route53::DNSSEC` | none: AWS Config's rows of a zone and its DNSSEC configuration, which `list-hosted-zones` and `get-dnssec` read | `configservice select-resource-config` |
| `AWS::Route53::HealthCheck`, `AWS::Route53Resolver::*`, `AWS::Route53Profiles::*` | `unclassified`: a record's health check, and DNS resolution inside your networks, which no target sells | `configservice select-resource-config` |
| `AWS::OpenSearch::Domain`, `AWS::Elasticsearch::Domain` | none: AWS Config's types for a domain, which `describe-domains` lists | `configservice select-resource-config` |
| `AWS::MSK::Cluster`, `AWS::MSK::ServerlessCluster` or `AWS::OpenSearchServerless::Collection` that the service call lists by the same name or ID in the same region | none: the call lists it | `configservice select-resource-config` |
| `AWS::MSK::Configuration`, `::ClusterPolicy`, `::BatchScramSecret`, `::VpcConnection`, `AWS::OpenSearchServerless::AccessPolicy`, `::SecurityPolicy`, `::SecurityConfig`, `::LifecyclePolicy`, `::VpcEndpoint` | none: settings and parts of a cluster or collection, which stands for them | `configservice select-resource-config` |
| `AWS::KafkaConnect::Connector`, `AWS::KafkaConnect::CustomPlugin`, `AWS::OSIS::Pipeline` | `unclassified`: MSK Connect and OpenSearch Ingestion are integration runtimes, not clusters | `configservice select-resource-config` |
| `AWS::AppRunner::Service` | `serverless.container` | `configservice select-resource-config` |
| `AWS::ECR::Repository` | `registry.container` | `configservice select-resource-config` |
| `AWS::ElasticLoadBalancingV2::Listener`, `::ListenerRule`, `::TargetGroup`, `AWS::EFS::AccessPoint`, `AWS::ECR::RegistryPolicy`, `::ReplicationConfiguration`, `::PullThroughCacheRule`, `::RepositoryCreationTemplate` | none: parts or settings of a load balancer, file system or registry, which stands for them | `configservice select-resource-config` |
| any other type AWS Config records (such as `AWS::DynamoDB::Table` or `AWS::ECR::PublicRepository`) | `unclassified` | `configservice select-resource-config` |

Notes on the table:

- App Runner services and ECR repositories come from AWS Config alone: the type is enough, since
  `serverless.container` carries no capability and every ECR repository is encrypted at rest. Without
  `config.json` they are not in the inventory.
- MemoryDB is not collected and stays out of the inventory, or `unclassified` if AWS Config records it:
  it is a durable primary database with a Multi-AZ transaction log, not a cache, and no capability
  expresses that durability. A node-based Valkey 9.0 or later cache with durability turned on
  (`Durability` in `describe-replication-groups`) also keeps a Multi-AZ transaction log and may serve as
  a primary database: the program still classifies it as `cache.redis`, and a target cache that
  snapshots from time to time would lose that durability, so check such a cache by hand. Memcached is
  not the Redis protocol and stays `unclassified`.
- A domain on `Elasticsearch_7.*` is `search.opensearch` because OpenSearch is a fork of Elasticsearch
  7.10.2 and keeps its REST API: a client of the typeless 7.x API speaks to OpenSearch unchanged. Check
  two things by hand before you rely on its `direct` fit: a 7.x client that still uses typed endpoints
  or `include_type_name` (deprecated in 7.x, removed in OpenSearch 2.x and 3.x) needs a change for
  OpenSearch 2.x and 3.x; and the official Elastic clients from 7.14 on refuse to talk to a server that
  is not Elasticsearch, so an application on such a client changes its client library (to an OpenSearch
  client, or an earlier Elastic one) to move.
- A domain before 7.0 stays `unclassified`: 7.0 removed mapping types, so a client written against the
  6.x API needs a change before it runs on OpenSearch. Beyond that boundary the engine version is not
  assessed. OpenSearch Serverless speaks a subset of the OpenSearch API, and its clients must be
  compatible with OpenSearch 3.x, so they work against a provisioned OpenSearch cluster too.
- MSK Serverless accepts IAM authentication only, which a move replaces with the target's own; check
  each client's authentication before you rely on the fit.
- An Auto Scaling group is always `compute.vm`: the guide does not read its launch template, so a group
  of `*.metal` instances is classified as a group of virtual machines. Change its category to
  `compute.baremetal` by hand if it runs bare-metal instances.
- An EKS cluster's node groups are matched to it by name and region, so a cluster of the same name in
  another region gets none of their capabilities.

Left out:

- instances that are terminated or shutting down, and instances an Auto Scaling group launched (tag
  `aws:autoscaling:groupName`): the group stands for them. Their volumes that are deleted with them
  (`DeleteOnTermination`), such as their root volumes, go with them;
- the nodes of an EKS cluster, which the cluster stands for: the Auto Scaling group of a managed node
  group (`describe-nodegroup` names it), instances and Auto Scaling groups tagged `eks:cluster-name`
  or `kubernetes.io/cluster/<name>`, and a node's volumes that are deleted with it
  (`DeleteOnTermination`). A volume that outlives its node, such as a persistent volume, stays;
- a load balancer a Kubernetes cluster created, tagged `elbv2.k8s.aws/cluster` (the AWS Load Balancer
  Controller's tag, read with `elbv2 describe-tags`): it goes with its cluster, as the nodes do. The
  in-tree Kubernetes cloud provider's `kubernetes.io/cluster/<name>` tag is not used on load balancers,
  because AWS documents it on subnets only: a load balancer that provider created is listed, and you
  can delete it from the inventory by hand;
- the member clusters of an ElastiCache replication group (those with a `ReplicationGroupId`): the
  group stands for them, and counts them as its nodes;
- the instances of a DocumentDB cluster: the cluster is one `database.mongodb` resource, since every
  target sells MongoDB as one replica-set service, and one resource per instance would count the
  cluster several times. A cluster with no instances has no entry in `describe-db-instances` and is not
  listed;
- an Aurora cluster (`AWS::RDS::DBCluster`, which AWS Config lists): Aurora is assessed per instance,
  and each instance of the cluster is a `database.postgresql` or `database.mysql` resource. Its
  capabilities come from the instance's settings, and Aurora keeps replicas and zone redundancy at the
  cluster level, as more instances in other zones, which the instance does not report: add
  `read-replicas` or `zone-high-availability` by hand when the cluster has them;
- the AWS Config rows of what the search and Kafka calls list: a domain's `AWS::OpenSearch::Domain` and
  `AWS::Elasticsearch::Domain` rows, which name it under AWS Config's own types rather than its
  CloudFormation type, and the rows of an MSK cluster or an OpenSearch Serverless collection the call
  lists by the same name or ID (AWS Config may record a collection by its ID alone, and a cluster by
  its ARN, whose last segment is the cluster's ID);
- search domains, collections and Kafka clusters being deleted or that failed, as terminated
  instances are: a domain whose `Deleted` is true, a collection whose `status` is `DELETING` or
  `FAILED`, and a cluster whose `State` is `DELETING` or `FAILED`;
- the parts and settings of a Kafka cluster or a collection, which AWS Config records as types of
  their own: an MSK cluster's configurations, cluster policy, SCRAM secrets and VPC connections, and a
  collection's access, security (encryption and network) and lifecycle policies, security
  configurations and VPC endpoints. The cluster or collection stands for them.

### AWS capabilities

| Category | Capability | When |
|---|---|---|
| `compute.vm` or `compute.baremetal` (instance) | `ipv6` | a network interface has an IPv6 address |
| `compute.vm` or `compute.baremetal` (instance) | `snapshots` | one of its volumes has a snapshot you own |
| `compute.vm` (Auto Scaling group) | `autoscaling` | `MaxSize` is greater than `MinSize` |
| `compute.vm` (Auto Scaling group) | `zone-high-availability` | it spans two or more availability zones |
| `storage.block` | `encryption-at-rest` | `Encrypted` is true |
| `storage.block` | `snapshots` | the volume has a snapshot you own |
| `storage.object` | `encryption-at-rest` | always: S3 encrypts every bucket at rest |
| `storage.object` | `object-versioning` | versioning status is `Enabled` |
| `database.postgresql`, `database.mysql` | `point-in-time-restore` | `BackupRetentionPeriod` is above 0 |
| `database.postgresql`, `database.mysql` | `read-replicas` | it has read replicas |
| `database.postgresql`, `database.mysql` | `zone-high-availability` | `MultiAZ` is true |
| `database.postgresql`, `database.mysql` | `encryption-at-rest` | `StorageEncrypted` is true |
| `database.mongodb` (DocumentDB) | `point-in-time-restore` | every instance's `BackupRetentionPeriod` is above 0 |
| `database.mongodb` (DocumentDB) | `encryption-at-rest` | every instance's `StorageEncrypted` is true |
| `database.mongodb` (DocumentDB) | `read-replicas`, `node-high-availability` | it has two or more instances |
| `database.mongodb` (DocumentDB) | `zone-high-availability` | its instances are in two or more `AvailabilityZone`s |
| `cache.redis` (replication group) | `node-high-availability` | `AutomaticFailover` is `enabled` and every one of its `NodeGroups` (shards) has two or more `NodeGroupMembers` (a replica to fail over to in every shard: a cluster-mode group must turn failover on even with none, and a shard with a primary only loses its data with its node) |
| `cache.redis` (replication group) | `zone-high-availability` | `MultiAZ` is `enabled` |
| `cache.redis` (replication group) | `sharding` | `ClusterEnabled` is true (cluster mode) |
| `cache.redis` (replication group or cluster) | `snapshots` | `SnapshotRetentionLimit` is above 0 |
| `cache.redis` (replication group) | `encryption-at-rest` | `StorageEncryptionType` is `sse-elasticache` or `sse-kms` (the effective state; `AtRestEncryptionEnabled` can be false while it is on) |
| `cache.redis` (cluster outside a group) | `encryption-at-rest` | `AtRestEncryptionEnabled` is true |
| `cache.redis` (serverless) | `node-high-availability`, `zone-high-availability`, `sharding`, `encryption-at-rest` | always: ElastiCache Serverless stores data across three zones, always encrypts it and runs cluster mode only |
| `cache.redis` (serverless) | `snapshots` | `SnapshotRetentionLimit` is above 0 |
| `network.loadbalancer` (ALB, NLB or Classic) | `zone-high-availability` | it is in two or more availability zones |
| `network.loadbalancer` (NLB) | `udp` | a listener of protocol `UDP`, `TCP_UDP`, `QUIC` or `TCP_QUIC` (QUIC runs over UDP) |
| `network.loadbalancer` (ALB or NLB) | `ipv6` | `IpAddressType` is `dualstack` or `dualstack-without-public-ipv4` **and** one of its target groups has `IpAddressType` `ipv6`: clients and backends both over IPv6. An IPv6 frontend over IPv4 target groups gets none |
| `network.loadbalancer` (any) | `node-high-availability` | never ([why](how-it-works.md#load-balancers-and-node-high-availability)); add it by hand when you want a target's highly available load balancer tier priced |
| `storage.file` | `encryption-at-rest` | `Encrypted` is true |
| `storage.file` | `zone-high-availability` | a Regional file system (no `AvailabilityZoneName`), not One Zone |
| `kubernetes.managed` | `autoscaling` | a managed node group's `maxSize` is above its `minSize` |
| `kubernetes.managed` | `node-high-availability` | its managed node groups want two or more nodes in all |
| `messaging.queue` | `dead-letter-queue` | it has a `RedrivePolicy` |
| `messaging.queue` | `encryption-at-rest` | SQS-managed or KMS server-side encryption is on |
| `messaging.topic` | `encryption-at-rest` | it has a `KmsMasterKeyId` |
| `messaging.topic` | `dead-letter-queue` | never: SNS sets a dead-letter queue per subscription, which no topic attribute says; add it by hand if every subscription has one |
| `registry.container` | `encryption-at-rest` | always: ECR encrypts every repository at rest |
| `search.opensearch` (domain) | `node-high-availability` | `ClusterConfig.InstanceCount` is 2 or more |
| `search.opensearch` (domain) | `zone-high-availability` | `ClusterConfig.ZoneAwarenessEnabled` or `MultiAZWithStandbyEnabled` is true |
| `search.opensearch` (domain) | `encryption-at-rest` | `EncryptionAtRestOptions.Enabled` is true |
| `search.opensearch` (domain) | `snapshots` | always: OpenSearch Service takes automated snapshots of every domain (hourly from Elasticsearch 5.3 on) |
| `search.opensearch` (serverless collection) | `node-high-availability`, `zone-high-availability` | `standbyReplicas` is `ENABLED` |
| `search.opensearch` (serverless collection) | `encryption-at-rest` | always: OpenSearch Serverless requires encryption at rest for every collection |
| `search.opensearch` (serverless collection) | `snapshots` | always: OpenSearch Serverless takes an automated snapshot of every collection every hour, and a snapshot can be restored |
| `messaging.kafka` (provisioned) | `node-high-availability` | `NumberOfBrokerNodes` is 2 or more |
| `messaging.kafka` (provisioned) | `zone-high-availability` | two or more `ClientSubnets`: MSK spreads the brokers evenly over the subnets' zones, one subnet per zone |
| `messaging.kafka` (provisioned or serverless) | `encryption-at-rest` | always: MSK always encrypts data at rest |
| `messaging.kafka` (serverless) | `node-high-availability`, `zone-high-availability` | always: MSK manages a serverless cluster's partitions itself, and asks for at least two subnets per VPC "to help client applications switch over to another Availability Zone in the event of an outage" |
| `network.dns` (public hosted zone) | `dnssec` | `get-dnssec`'s `ServeSignature` is `SIGNING` |
| `network.dns` (public hosted zone) | `dns-routing` | it holds a routed record set: one with a `SetIdentifier` (weighted, latency, failover, geolocation, geoproximity, IP-based or multivalue answer routing, all of which need one), a `HealthCheckId`, `MultiValueAnswer`, or a `TrafficPolicyInstanceId` (a record a Route 53 traffic policy created, whose routing lives in the policy) (optional call: see [AWS permissions](inventory.md#aws-permissions)) |

Notes on the capabilities:

- A hosted zone's ID in the inventory is its name, with the trailing dot (`example.com.`). Its other
  `ServeSignature` states, `DELETING`, `ACTION_NEEDED` and `INTERNAL_FAILURE`, give no `dnssec`: check
  such a zone by hand. A zone whose answers come from a traffic policy is counted: the records the
  policy creates carry its `TrafficPolicyInstanceId`. One record the count does not catch: a simple
  alias with `EvaluateTargetHealth` true, which carries no set identifier and has no other record to
  answer with. An alias record to a resource of AWS (a load balancer, a CloudFront distribution) becomes
  a plain record or a CNAME on any target: that is a change the move makes, not a capability.
- A search domain's or a Kafka cluster's high availability holds only for data that is replicated, and
  no read-only call says how indexes or topics are: change it by hand when it is not.
  - **Search domain:** two or more data nodes keep serving through the loss of one only for indexes
    with at least one replica, and zone awareness keeps a copy in another zone only for those too (AWS:
    "Without replicas, OpenSearch Service can't distribute copies of your data to other Availability
    Zones"). The default is one replica per index; remove `node-high-availability` and
    `zone-high-availability` when your indexes have none.
  - **Kafka cluster:** a topic survives the loss of a broker only with a replication factor of 2 or
    more, and of a zone only with its replicas in several zones. MSK's default replication factor for
    topics created automatically is 3 in three zones and 2 in two; AWS recommends at least 3. Remove
    `node-high-availability` and `zone-high-availability` when your topics have a replication factor of
    1.
  - **Kafka zones:** MSK takes two or three client subnets in distinct zones (exactly two in US West
    (N. California)), so a provisioned cluster always spans two or more zones and always gets
    `zone-high-availability`. It then maps `partial` to a target's single-zone Kafka plan, missing
    `zone-high-availability`, which is the intended reading: the source keeps serving through the loss
    of a zone and that plan does not.
  - **Serverless collection:** AWS offers standby replicas "for high availability" and does not say in
    which zone they run; the program reads them as both capabilities, and a collection without them
    gets neither. Remove `zone-high-availability` by hand if you know your collection's replicas share a
    zone.
- Not capabilities, and so never derived: shards and partitions (what both categories are), UltraWarm
  and cold storage, dedicated master nodes, fine-grained access control, Kafka tiered storage, MSK
  Connect and the schema registry. No source or target offers `point-in-time-restore` for either
  category. A Kafka cluster gets no `snapshots`: MSK takes no backup of a topic's data.
- A Classic Load Balancer never gets `udp` or `ipv6`: its listeners are HTTP, HTTPS, TCP or SSL, and it
  has no IP address type.
- DocumentDB keeps backups and encryption per cluster, and AWS does not say that an instance reports its
  cluster's values, so a cluster gets either capability only when every instance reports it.

### Everything else on AWS

The service calls above, with AWS Config's App Runner and ECR types, cover what the taxonomy
classifies. What they list but no target can take stays `unclassified`: an RDS instance on any engine
but PostgreSQL, MySQL or DocumentDB (MariaDB, SQL Server, Oracle, Neptune), an ElastiCache Memcached
cluster, a Gateway Load Balancer, an OpenSearch Service domain on Elasticsearch before 7.0 and a Route 53
private zone. Everything else AWS Config records (DynamoDB tables, ECS clusters and services, Kinesis
streams, CloudFront distributions, Route 53 health checks and Resolver, and also networking and IAM
resources) shows up as `unclassified` too, so the report shows what has no place to go. No call lists
a MemoryDB cluster, a durable database rather than a cache: it is `unclassified` wherever Config records
it. Without `config.json`, the inventory holds only the resources the service calls list.

Two AWS services list everything:

- **AWS Config** (`configservice select-resource-config`, an SQL-like read-only query). Its
  `resourceType` is the CloudFormation type, the same convention as the table above, so the program
  reads it: App Runner services and ECR repositories are classified from it, the types the service
  calls cover and the parts of a resource listed in the table are dropped, as the calls already list
  them, and every other type becomes `unclassified`. Config only knows what its recorder records, per
  region, and the recorder must be switched on by your administrator. With a Config aggregator,
  `select-aggregate-resource-config` queries every account and region at once; its output has the same
  shape.
- **Resource Explorer** (`resource-explorer-2 search` or `list-resources`) lists the resources of every
  region from one aggregator index, but names types its own way (`cloudfront:distribution`), not as
  CloudFormation types, so the program does not read it. It is still a quick way to see what an account
  holds; its index must be created by your administrator.

## GCP

### What the GCP calls keep

- The Cloud Asset Inventory listing is the list of resources, but for load balancers, which come from
  the compute lists; the other calls add the settings the capabilities and sizes need. A resource the
  other calls do not cover still appears, as `unclassified` or without capabilities.
- The `--format` projections keep only what the program reads: an instance's metadata keys, for
  example, but not their values, which hold startup scripts and SSH keys, and of its disks only the
  source, whether it boots and whether it is deleted with the instance (`autoDelete`). Of the asset
  labels, `jq` keeps only `goog-gke-node`, the one the program reads; the Cloud Run service behind each
  function comes from `functions list`, not from a label. Of a URL map, only the links to its backend
  services are kept (its default, path and route services, the weighted and mirrored backends of its
  route actions, and the error services of its custom error response policies), not its route actions'
  header values. Of a Managed Kafka cluster, only its name and its capacity (`capacityConfig`) are kept,
  never its bootstrap address, TLS settings or the networks allowed to reach it.
- `dns managed-zones list` lists the project's zones of the global Cloud DNS service, public and
  private, and its output names no project, so `jq` adds it to each entry: the program joins an entry to
  the zone's asset row on the project and the zone's number, its `id`, as the asset row names a zone by
  that number and never by its name
  (`//dns.googleapis.com/projects/PROJECT_ID/managedZones/ZONE_NUMBER`, Google's
  [resource name format](https://cloud.google.com/asset-inventory/docs/resource-name-format)). The
  `--format` keeps only the zone's number, its name, its `visibility` (`public` or `private`; forwarding
  and peering zones are private) and its `dnssecConfig.state` (`off`, `on` or `transfer`), never its DNS
  name, description or name servers.
- The record-set loop runs only for public zones, as a private zone is not classified, reads each zone's
  number and name from one line, separated by a space (a number is digits, and a zone's name only
  lowercase letters, digits and dashes, so neither holds one), and asks for one zone by its name with
  `--zone="$zone"`. `--filter='routingPolicy:*'` keeps the record sets that carry a routing policy
  (weighted round robin, geolocation or failover, with or without health checks), and
  `--format='value(type)'` writes one record type per such record set, which `jq` reduces to a count:
  the file holds an entry per public zone with its project, its number and `routedRecordSets`, never a
  record's name, values, TTL or routing policy. The record types stay in a shell variable and are never
  written to a file. A call that fails prints its error on stderr and leaves its zone out of the file,
  so that zone gets no `dns-routing`.
- The load balancer lists read only the HTTP and HTTPS target proxies, the frontends of an Application
  Load Balancer; a TCP, SSL or gRPC proxy is not listed, so a load balancer behind one gets no `ipv6`.
- The Memorystore and Managed Kafka lists run once per region the asset listing names: the gcloud
  pages document no "all regions" value for them.

### GCP sizes

| Resource | Size | From |
|---|---|---|
| Compute Engine instance | `vcpus`, `memoryGiB` | its `machineType`, looked up in `compute machine-types list` for its zone (`guestCpus`, `memoryMb` / 1024) |
| Persistent disk | `storageGiB` | `compute disks list`, `sizeGb` (a string in the API's JSON) |
| Cloud SQL instance (PostgreSQL or MySQL) | `storageGiB` | `sql instances list`, `settings.dataDiskSizeGb` (a string in the API's JSON) |
| Cloud SQL instance, custom tier | `vcpus`, `memoryGiB` | `sql instances list`, `settings.tier` `db-custom-<vCPU>-<memory MiB>` (`db-custom-2-7680`: 2 vCPU, 7.5 GiB) |
| Cloud SQL instance, single-node | `count`: 1 | `sql instances list`, `settings.availabilityType` `ZONAL` |
| Memorystore for Redis instance | `memoryGiB` (per node), `count` | `redis instances list`, `memorySizeGb` (each node holds the whole data set) and the number of `nodes` (for an instance that lists none, 1 for `BASIC` and `replicaCount` + 1 for `STANDARD_HA`) |
| Memorystore for Redis Cluster | `count` | `redis clusters list`, `shardCount` × (`replicaCount` + 1) |
| Memorystore for Valkey instance | `memoryGiB` (per node), `count` | `memorystore instances list`, `nodeConfig.sizeGb` and `shardCount` × (`replicaCount` + 1) |
| Filestore instance | `storageGiB` | `filestore instances list`, the sum of `fileShares[].capacityGb` (a string in the API's JSON) |
| Managed Service for Apache Kafka cluster | `count`, `vcpus` and `memoryGiB` per broker | `managed-kafka clusters list`, `capacityConfig`: `count` is max(3, ceiling(`vcpuCount` / 15)), and `vcpus` and `memoryGiB` are `vcpuCount` and `memoryBytes` / 1024³ divided by `count` (both strings in the API's JSON) |

- The Memorystore and Filestore APIs write GB; Filestore defines a GB as 1024³ bytes, and the program
  takes every one of these GB as GiB.
- A Managed Kafka cluster names its total vCPU and memory, not its brokers. Google's
  [broker provisioning](https://cloud.google.com/managed-service-for-apache-kafka/docs/brokers) page
  says "number of brokers = max(3, ceiling(vCPUs / 15))" and that "all brokers have the same number of
  vCPUs, which might be a fractional value", so the program writes that count and each broker's equal
  share of the vCPU, which may be fractional. The memory split is inferred, not stated: memory is
  provisioned per cluster at a fixed vCPU:GiB ratio between 1:1 and 1:8
  ([`CapacityConfig`](https://cloud.google.com/managed-service-for-apache-kafka/docs/reference/rest/v1/CapacityConfig)),
  and all brokers have the same vCPUs, so the program gives each broker an equal share of the memory
  too. A cluster the list does not hold gets no size.
- A custom machine type (`custom-4-16384`) is not in `machine-types list`; its vCPU and memory are in its
  name.

Not filled in (add them by hand where you want an estimate):

- the vCPU and memory of a Cloud SQL instance whose tier is not a custom one (such as
  `db-n1-standard-2` or `db-f1-micro`);
- the `count` of a `REGIONAL` Cloud SQL instance: it has a standby, and how many nodes a standby counts
  as depends on how a target prices high availability, so the estimate says "(count assumed 1)" until
  you set it ([Sizes](inventory-format.md#sizes));
- a GKE cluster's node count and machine type, a managed instance group's size and instance template,
  and a bucket's stored GiB;
- a Memorystore for Redis Cluster's memory per node: the cluster names only the memory of the whole
  cluster (`sizeGb`), and no page says whether it counts the replicas, so add the memory of one node
  (its `nodeType`, from Google's node specification);
- a Managed Kafka broker's disk: Google provisions one, but the list call gives no disk size
  (`capacityConfig` holds only `vcpuCount` and `memoryBytes`);
- an Artifact Registry repository's stored GiB of images ([Sizes](inventory-format.md#sizes)).

### GCP classification

The `rawType` is the resource's Cloud Asset Inventory asset type.

| `rawType` | Category |
|---|---|
| `compute.googleapis.com/Instance` | `compute.vm` |
| `compute.googleapis.com/InstanceGroupManager` | `compute.vm` |
| `baremetalsolution.googleapis.com/Instance` (Bare Metal Solution) | `compute.baremetal` |
| `compute.googleapis.com/Disk` | `storage.block` |
| `storage.googleapis.com/Bucket` | `storage.object` |
| `sqladmin.googleapis.com/Instance`, `databaseVersion` `POSTGRES_*` | `database.postgresql` |
| `sqladmin.googleapis.com/Instance`, `databaseVersion` `MYSQL_*` | `database.mysql` |
| `sqladmin.googleapis.com/Instance`, any other engine, or not in `sql instances list` | `unclassified` |
| `container.googleapis.com/Cluster` | `kubernetes.managed` |
| `cloudfunctions.googleapis.com/Function`, `cloudfunctions.googleapis.com/CloudFunction` | `serverless.function` |
| `pubsub.googleapis.com/Topic` | `messaging.topic` |
| `pubsub.googleapis.com/Subscription` | `messaging.queue` |
| `run.googleapis.com/Service` that no 2nd gen Cloud Function runs on | `serverless.container` |
| `redis.googleapis.com/Instance`, `redis.googleapis.com/Cluster` (Memorystore for Redis) | `cache.redis` |
| `memorystore.googleapis.com/Instance` (Memorystore for Valkey) | `cache.redis` |
| `compute.googleapis.com/UrlMap`, from `compute url-maps list` | `network.loadbalancer` |
| `compute.googleapis.com/BackendService` that no URL map names, from `compute backend-services list` | `network.loadbalancer` |
| `compute.googleapis.com/TargetPool`, from `compute target-pools list` | `network.loadbalancer` |
| `artifactregistry.googleapis.com/Repository`, `format` `DOCKER` | `registry.container` |
| `artifactregistry.googleapis.com/Repository`, any other format, or not in `artifacts repositories list` | `unclassified` |
| `file.googleapis.com/Instance` (Filestore) | `storage.file` |
| `managedkafka.googleapis.com/Cluster` (Managed Service for Apache Kafka) | `messaging.kafka` |
| `managedkafka.googleapis.com/ConnectCluster` (Kafka Connect) | `unclassified` |
| `memcache.googleapis.com/Instance` (Memorystore for Memcached) | `unclassified` |
| `dns.googleapis.com/ManagedZone`, a public zone (`visibility` `public`) | `network.dns`, with no region |
| `dns.googleapis.com/ManagedZone`, a private zone (`visibility` `private`, forwarding and peering zones included), or not in `dns managed-zones list` | `unclassified` |
| `dns.googleapis.com/Policy`, `dns.googleapis.com/ResponsePolicy` (Cloud DNS server and response policies) | `unclassified` |
| any other asset type | `unclassified` |

Notes on the table:

- A Pub/Sub topic (where publishers write, and every subscription gets its own copy of each message)
  and a subscription (where consumers read) are both listed, as both have to move. Memcached speaks
  another protocol than Redis, so it stays `unclassified`. A Kafka Connect cluster is an integration
  runtime around a Kafka cluster, not a cluster to move, so it stays `unclassified` too.
- Cloud DNS public zones are classified; everything else of Cloud DNS still shows up as
  `unclassified`, so the report shows what has no place to go: private zones, which answer only inside
  the VPC networks they are attached to and move with the network design, and server and response
  policies, which resolve inside a network rather than host a zone. A zone's ID in the inventory is its
  managed zone's name (`shop-zone`), not its DNS name, when the asset row joins an entry of
  `dns-managed-zones.json`; a zone that joins none keeps the number the asset row names it by
  (`4567890123456789012`) and stays `unclassified`.
- A load balancer is one URL map (an Application Load Balancer), one backend service no URL map names
  (a passthrough Network Load Balancer, or a proxy Network Load Balancer) or one target pool. These come
  from the compute lists, not from the asset listing, which may not hold a regional URL map: the asset
  rows of URL maps, backend services and target pools are left out, so none is listed twice. A backend
  service of scheme `INTERNAL_SELF_MANAGED` belongs to a service mesh (no load balancer runs in front of
  its backends) and is left out, as is a URL map that names only such services. A load balancer a GKE
  cluster created is kept: URL maps and backend services carry no labels, and no documented rule tells
  them apart, so delete it from the inventory by hand if the cluster's move recreates it.

Left out: instances a managed instance group created (metadata `created-by`; the group stands for
them) and the disks they delete with them (`disks[].autoDelete`, boot disk or not), the nodes of a GKE
cluster (the managed instance groups its node pools name in `instanceGroupUrls`, and instances and
disks labelled `goog-gke-node`; the cluster stands for them, while a persistent volume's disk stays),
the Cloud Run service behind a 2nd gen Cloud Function (the one its `serviceConfig.service` names in
`functions list`; the function stands for it), a load balancer's forwarding rules and target proxies
(its frontends, read for its protocol and IP version; the URL map, backend service or target pool
stands for the load balancer), the backend services a URL map names, target instances (the asset rows
of `TargetInstance`, a forwarding rule's target that is no load balancer), Artifact Registry
repositories of mode `REMOTE_REPOSITORY` or `VIRTUAL_REPOSITORY` (they pull through from an upstream or
aggregate other repositories, and store no image of their own), compute and Filestore snapshots and
autoscalers, which become capabilities of their disk, file share or group, and Filestore backups, which
belong to their instance.

### GCP capabilities

| Category | Capability | When |
|---|---|---|
| `compute.vm` (instance) | `ipv6` | a network interface has stack type `IPV4_IPV6` or an IPv6 access config |
| `compute.vm` (managed instance group) | `autoscaling` | an autoscaler is attached (`status.autoscaler`) |
| `compute.vm` (managed instance group) | `zone-high-availability` | the group is regional |
| `storage.block` | `encryption-at-rest` | always: Google Cloud encrypts all data at rest |
| `storage.block` | `snapshots` | a snapshot's `sourceDisk` is the disk |
| `storage.object` | `encryption-at-rest` | always |
| `storage.object` | `object-versioning` | `versioning.enabled` is true |
| `database.*` | `encryption-at-rest` | always |
| `database.*` | `point-in-time-restore` | `pointInTimeRecoveryEnabled` is true, or for MySQL `binaryLogEnabled` |
| `database.*` | `zone-high-availability` | `availabilityType` is `REGIONAL` |
| `database.*` | `read-replicas` | `replicaNames` is not empty |
| `kubernetes.managed` | `zone-high-availability` | the cluster is regional |
| `kubernetes.managed` | `node-high-availability` | it runs two or more nodes |
| `kubernetes.managed` | `autoscaling` | Autopilot, or a node pool with autoscaling |
| `messaging.queue` (subscription) | `dead-letter-queue` | it has a dead-letter topic |
| `messaging.topic` | `encryption-at-rest` | always: Pub/Sub encrypts messages at rest. A dead-letter topic is set on a subscription, never on a topic, so a topic gets no `dead-letter-queue` |
| `cache.redis` | `encryption-at-rest` | always |
| `cache.redis` (Redis instance) | `node-high-availability` | tier `STANDARD_HA` |
| `cache.redis` (Redis instance) | `zone-high-availability` | tier `STANDARD_HA`, and either its `nodes` are in two or more zones or its `alternativeLocationId` is another zone than its `locationId`: either one is enough |
| `cache.redis` (Redis instance) | `snapshots` | `persistenceConfig.persistenceMode` is `RDB` |
| `cache.redis` (Redis cluster, Valkey) | `node-high-availability` | `replicaCount` is 1 or more |
| `cache.redis` (Redis cluster, Valkey) | `zone-high-availability` | `replicaCount` is 1 or more and `zoneDistributionConfig.mode` is not `SINGLE_ZONE` (absent means `MULTI_ZONE`) |
| `cache.redis` (Redis cluster, Valkey) | `sharding` | always for a Redis cluster; a listed Valkey instance unless its `mode` is `CLUSTER_DISABLED` or its deprecated spelling `STANDALONE` (absent or `MODE_UNSPECIFIED` means `CLUSTER`) |
| `cache.redis` (Redis cluster, Valkey) | `snapshots` | `persistenceConfig.mode` is `RDB` (an AOF log is not a snapshot) |
| `network.loadbalancer` | `zone-high-availability` | always: every GCP load balancer is regional or global, and a global one counts only for its zone redundancy within a region |
| `network.loadbalancer` | `node-high-availability` | always: Cloud Load Balancing is a distributed, managed service, not an instance or a device ([why](how-it-works.md#load-balancers-and-node-high-availability)); remove it by hand when you do not want a target's highly available load balancer tier, for example for a test or staging load balancer that a single-node target load balancer serves well enough: it then maps to the target's cheaper tier |
| `network.loadbalancer` | `udp` | one of its backend services has `protocol` `UDP`, or a forwarding rule of `IPProtocol` `UDP` reaches it |
| `network.loadbalancer` | `ipv6` | a passthrough load balancer when a forwarding rule of `ipVersion` `IPV6` names its backend service directly in `backendService` (not through a target proxy) and that backend service has `loadBalancingScheme` `EXTERNAL` or `INTERNAL`: it delivers IPv6 to dual-stack or IPv6-only backends and has no IP selection policy. A scheme alone is not enough, as a classic Application Load Balancer and a proxy Network Load Balancer are `EXTERNAL` too. A proxy-based load balancer (a URL map, a target proxy, or a backend service of scheme `EXTERNAL_MANAGED` or `INTERNAL_MANAGED`) when a forwarding rule of `ipVersion` `IPV6` reaches it **and** at least one backend service it names has `ipAddressSelectionPolicy` `IPV6_ONLY` or `PREFER_IPV6`: one IPv6 backend service is enough (say, one path of a URL map), the others may stay IPv4, so a load balancer whose main paths are IPv6 is not under-reported. An IPv6 frontend over IPv4 backends only gets none. A target pool takes IPv4 only and gets none |
| `registry.container` | `encryption-at-rest` | always |
| `storage.file` | `encryption-at-rest` | always |
| `storage.file` | `zone-high-availability` | tier `REGIONAL` or `ENTERPRISE` |
| `storage.file` | `snapshots` | a Filestore snapshot of the instance is in the asset listing |
| `messaging.kafka` | `encryption-at-rest` | always: Google Cloud encrypts all data at rest |
| `messaging.kafka` | `node-high-availability`, `zone-high-availability` | always: Google runs every cluster's brokers in three zones of its region, with the replicas spread across them |
| `network.dns` (public managed zone) | `dnssec` | `dnssecConfig.state` is `on` or `transfer` (Google's API reference says DNSSEC is enabled in both, `transfer` being "a \"transfer\" mode"; `off` is "the zone is not signed") |
| `network.dns` (public managed zone) | `dns-routing` | it holds a record set with a `routingPolicy` (weighted round robin, geolocation or failover, any of them with health checks) (optional call: see [GCP permissions](inventory.md#gcp-permissions)) |

Notes on the capabilities:

- A Kafka cluster's high availability holds only for topics with a replication factor of 2 or more,
  which no read-only call gives: remove `node-high-availability` and `zone-high-availability` by hand
  when your topics have a replication factor of 1. It then maps `partial` to a target's single-zone
  Kafka plan, missing `zone-high-availability`, which is the intended reading.
- A forwarding rule of `IPProtocol` `L3_DEFAULT` forwards every protocol, but no page read says so in
  as many words, so it does not count as UDP: add `udp` by hand for such a load balancer that carries
  UDP.

## Azure

### What the Azure calls keep

- Resource Graph holds most settings; Service Bus queues, topics and topic subscriptions, storage
  queues, a storage account's blob versioning, file shares, the databases of an Azure Managed Redis
  cluster and the VM sizes are not in it, hence the loops. Storage queues, file shares and Redis
  Enterprise databases are listed through the Resource Manager API (`az rest --method get`, a read), not
  the data plane, so `Reader` is enough and no account key is needed. Their loops put each resource ID
  into the call's URL only when it is one, starting with `/subscriptions/` and holding no `?`, `#`, `@`,
  `%`, `\`, white space or control character: any other ID is skipped with a `skipped an id that is no
  resource ID` line on stderr, which names no ID, so a line break or a terminal escape in one never
  reaches your terminal. The shares call lists each share snapshot as one more element with its share's
  ID and a `snapshotTime`; the program counts it as a snapshot of the share, not as a share.
- The query keeps no admin user names, SSH keys, server logins or host names. Of a cache's
  `redisConfiguration` it keeps only `rdb-backup-enabled`: the whole object can hold a storage
  connection string (`rdb-storage-connection-string`), a secret. No query or call keeps an access key, a
  connection string or a cache's host name.
- It keeps whole arrays where the program reads one field of each element (a virtual machine's data
  disks and network interfaces, a network interface's IP configurations with their private IP
  addresses, a scale set's network interface configurations, a load balancer's frontend IP
  configurations, backend pools with their members' IP addresses and load-balancing rules, a Cosmos DB
  account's locations, an AKS cluster's node pools with their labels, tags (keys and values), taints,
  subnet IDs and node image versions), as Resource Graph cannot trim inside an array. So a Cosmos DB
  account's locations keep each region's endpoint host name (`documentEndpoint`), and a scale set's
  network interface configurations keep a public IP address's DNS label
  (`dnsSettings.domainNameLabel`), where one is set.
- An HDInsight cluster's roles are the exception: each role carries the cluster's admin user and SSH key
  (`osProfile`), its script actions and its virtual network, so the query expands the roles
  (`mv-expand`), keeps the worker role and packs back only its name, count, VM size and first data disk
  group, with the cluster's kind. Its gateway host names (`connectivityEndpoints`) are not kept either. A
  cluster without a role named `workernode` drops out of the listing; add it by hand.
- Of a DNS zone, the query keeps only its `zoneType` (`Public` or `Private`; a zone without one is
  public, the API's default), never its name servers, its record set counts or its signing keys, which
  the zone resource carries. Resource Graph does not list a zone's DNSSEC configuration, hence the
  DNSSEC loop: it runs only for the public zones of the Resource Graph pages, as only a public zone can
  be signed, reads each zone's resource group (from its resource ID) and name from one line, separated
  by a tab (neither holds one), and asks for that zone's configuration in the subscription the Resource
  Graph query read. It passes both values in the attached form (`--resource-group="$rg"`), as a resource
  group's name may start with `-`, which the CLI would read as an option if it came as a separate word.
  The `--query` keeps its ID, its type and its `provisioningState` (the program reads `Succeeded` as
  signed), never a key or the delegation signer data. No command reads a zone's record sets.

### Azure sizes

| Resource | Size | From |
|---|---|---|
| Virtual machine | `vcpus`, `memoryGiB` | `properties.hardwareProfile.vmSize`, looked up in `az vm list-sizes` (`numberOfCores`, `memoryInMb` / 1024) |
| Scale set | `vcpus`, `memoryGiB`, `count` | its `sku.name`, looked up the same way, and `sku.capacity` |
| Managed disk | `storageGiB` | `properties.diskSizeGB` |
| PostgreSQL or MySQL flexible server | `storageGiB` | `properties.storage.storageSizeGB` |
| PostgreSQL or MySQL flexible server, single-node | `count`: 1 | `properties.highAvailability.mode` `Disabled` or not set |
| AKS cluster | `count` | the sum of its agent pools' `count` |
| Azure Cache for Redis | `count` | Basic 1; Standard 2; Premium (1 + `properties.replicasPerPrimary`, or `replicasPerMaster`, 1 when neither is set) × `properties.shardCount` (at least 1) |
| Azure Managed Redis (Redis Enterprise) | `count` | 2 (a primary and a replica) with high availability (a legacy Enterprise or Enterprise Flash cluster always has it), else 1 |
| Azure DocumentDB (`mongoClusters`) | `count` | `properties.sharding.shardCount` (at least 1), × 2 with high availability (a standby per shard) |
| Azure DocumentDB (`mongoClusters`) | `storageGiB` | `properties.storage.sizeGb` (per shard) × the shard count |
| NFS file share of a FileStorage account | `storageGiB` | `properties.shareQuota` |
| `Microsoft.FileShares` file share | `storageGiB` | `properties.provisionedStorageGiB` |
| HDInsight Kafka cluster | `count` | the worker role's `targetInstanceCount` |
| HDInsight Kafka cluster | `vcpus`, `memoryGiB` | the worker role's `hardwareProfile.vmSize`, looked up in `az vm list-sizes` |
| HDInsight Kafka cluster | `storageGiB` | the worker role's `dataDisksGroups[0]`: `disksPerNode` × `diskSizeGB` (per worker) |

A DocumentDB cluster's standbys are counted as nodes: the targets sell managed MongoDB per node, and the
source lists and runs each standby as a node of its own.

Not filled in (add them by hand where you want an estimate):

- a flexible server's vCPU and memory (its `sku.name`, such as `Standard_D2ds_v4`);
- the `count` of a flexible server with high availability (`ZoneRedundant` or `SameZone`): it has a
  standby, and how many nodes a standby counts as depends on how a target prices high availability, so
  the estimate says "(count assumed 1)" until you set it ([Sizes](inventory-format.md#sizes));
- an AKS cluster's per-node vCPU and memory (its pools' `vmSize`);
- a storage account's stored GiB;
- a cache's memory. An Azure Cache for Redis node's memory follows its `properties.sku` family and
  capacity (per shard for a clustered Premium cache):

  | SKU | C0 | C1 | C2 | C3 | C4 | C5 | C6 | P1 | P2 | P3 | P4 | P5 |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|
  | Memory | 250 MB | 1 GB | 2.5 GB | 6 GB | 13 GB | 26 GB | 53 GB | 6 GB | 13 GB | 26 GB | 53 GB | 120 GB |

  An Azure Managed Redis cluster's memory is its `sku.name`'s size, which the program does not look up.
  A legacy Enterprise or Enterprise Flash cluster (`sku.name` such as `Enterprise_E10`) runs
  `sku.capacity` nodes (its scale), which the program does not read either: its count of 2 may
  understate it, so set the `count` by hand from `sku.capacity`;
- an Azure DocumentDB cluster's vCPU and memory per shard, which follow its `properties.compute.tier`:

  | Tier | M10 | M20 | M25 | M30 | M40 | M50 | M60 | M80 | M200 |
  |---|---|---|---|---|---|---|---|---|---|
  | vCores | 1 (burstable) | 2 (burstable) | 2 (burstable) | 2 | 4 | 8 | 16 | 32 | 64 |
  | Memory (GiB) | 2 | 4 | 8 | 8 | 16 | 32 | 64 | 128 | 256 |

- a Cosmos DB account's size (it is billed in request units, not nodes);
- a container registry's stored GiB of images ([Sizes](inventory-format.md#sizes)).

### Azure classification

The `rawType` is the resource's Azure Resource Manager type, taken from its resource ID (Resource Graph
writes types in lower case).

| `rawType` | Category |
|---|---|
| `Microsoft.Compute/virtualMachines` | `compute.vm` |
| `Microsoft.Compute/virtualMachineScaleSets` | `compute.vm` |
| `Microsoft.BareMetalInfrastructure/bareMetalInstances` (BareMetal Infrastructure) | `compute.baremetal` |
| `Microsoft.AzureLargeInstance/azureLargeInstances` (SAP HANA Large Instances) | `compute.baremetal` |
| `Microsoft.Compute/disks` | `storage.block` |
| `Microsoft.Storage/storageAccounts` (not kind `FileStorage`) | `storage.object` |
| `Microsoft.Storage/storageAccounts`, kind `FileStorage`, with no share listed | `unclassified` |
| `Microsoft.Storage/storageAccounts/fileServices/shares`, protocol `NFS` | `storage.file` |
| `Microsoft.Storage/storageAccounts/fileServices/shares`, protocol `SMB` (or none given) | `unclassified` |
| `Microsoft.FileShares/fileShares`, protocol `NFS` | `storage.file` |
| `Microsoft.DBforPostgreSQL/flexibleServers` | `database.postgresql` |
| `Microsoft.DBforMySQL/flexibleServers` | `database.mysql` |
| `Microsoft.DocumentDB/databaseAccounts`, kind `MongoDB` (Azure Cosmos DB for MongoDB, RU) | `database.mongodb` |
| `Microsoft.DocumentDB/databaseAccounts`, any other kind | `unclassified` |
| `Microsoft.DocumentDB/mongoClusters` (Azure DocumentDB, vCore) | `database.mongodb` |
| `Microsoft.DBforMariaDB/servers` | `unclassified` |
| `Microsoft.Cache/redis` (Azure Cache for Redis) | `cache.redis` |
| `Microsoft.Cache/redisEnterprise` (Azure Managed Redis) | `cache.redis` |
| `Microsoft.ContainerService/managedClusters` | `kubernetes.managed` |
| `Microsoft.Web/sites`, kind `functionapp` | `serverless.function` |
| `Microsoft.Web/sites`, any other kind (web app, Logic App) | `unclassified` |
| `Microsoft.App/containerApps`, kind `functionapp` | `serverless.function` |
| `Microsoft.App/containerApps`, kind `workflowapp` (Logic App) | `unclassified` |
| `Microsoft.App/containerApps`, any other kind | `serverless.container` |
| `Microsoft.ContainerRegistry/registries` | `registry.container` |
| `Microsoft.Network/loadBalancers`, SKU `Standard` or `Basic` | `network.loadbalancer` |
| `Microsoft.Network/loadBalancers`, SKU `Gateway` | `unclassified` |
| `Microsoft.Network/applicationGateways` | `network.loadbalancer` |
| `Microsoft.ServiceBus/namespaces/queues` | `messaging.queue` |
| `Microsoft.ServiceBus/namespaces/topics` | `messaging.topic` |
| `Microsoft.ServiceBus/namespaces/topics/subscriptions` | `messaging.queue` |
| `Microsoft.Storage/storageAccounts/queueServices/queues` | `messaging.queue` |
| `Microsoft.HDInsight/clusters`, `clusterDefinition.kind` `KAFKA` (any casing) | `messaging.kafka` |
| `Microsoft.HDInsight/clusters`, any other kind (Spark, Hadoop, HBase, ...) | `unclassified` |
| `Microsoft.EventHub/namespaces` (Event Hubs) | `unclassified` |
| `Microsoft.Search/searchServices` (Azure AI Search) | `unclassified` |
| `Microsoft.Network/dnszones` (Azure DNS), zone type `Public` or none | `network.dns`, with no region |
| `Microsoft.Network/dnszones`, zone type `Private` (a legacy private zone) | `unclassified` |
| `Microsoft.Network/privateDnsZones`, `Microsoft.Network/dnsResolvers` (and their children) | `unclassified` |
| `Microsoft.Network/trafficManagerProfiles` (Traffic Manager) | `unclassified` |
| any other type | `unclassified` |

Notes on the table:

- An Event Hubs namespace stays `unclassified` even when its Kafka endpoint is on: most Event Hubs
  clients use AMQP or the Event Hubs SDKs, and no read-only call says which protocol they use, so
  listing it as Kafka could hide a client rewrite. Only a Standard, Premium or Dedicated namespace has a
  Kafka endpoint; a Basic namespace has none and stays `unclassified`. Azure AI Search is no OpenSearch
  service, so it stays `unclassified`. [Set a category by hand](inventory.md#set-what-the-programs-cannot-read)
  says when to change them.
- Azure DNS public zones are classified; private DNS zones (and legacy private `dnszones` zones), which
  answer only inside the virtual networks linked to them and move with the network design, DNS Private
  Resolvers and Traffic Manager profiles stay `unclassified`, so the report shows them as blockers. A
  zone's ID in the inventory is its name, the domain. Azure DNS has no routing policies of its own; a
  record set that is an alias to, or linked to, a Traffic Manager profile answers by that profile's
  routing method and endpoint health. The program does not read record sets, so add `dns-routing` by
  hand to a zone with a record set that is an alias to, or linked to, a Traffic Manager profile.
- An HDInsight Kafka cluster's virtual machines and disks are not separate resources in the listing:
  the cluster stands for them, and its size is its worker nodes'. An HDInsight cluster being deleted,
  deleted or that failed (`clusterState` `Deleting`, `Deleted`, `DeleteQueued`, `DeleteTimeout`,
  `DeleteError`, `Error`, `Aborted` or `Timeout`, in any casing) is left out, as it is nothing to move;
  a cluster in any other state (being provisioned, running, or queued for a patch, a resize or a
  certificate rollover) is kept.
- A Service Bus topic (where publishers write) and each of its subscriptions (where consumers read, a
  queue of their own with a dead-letter subqueue) are both listed, as both have to move. A subscription
  is named `<topic>/<subscription>`, as the same subscription name often recurs across topics.
- An SMB share, a Cosmos DB account of another kind than `MongoDB`, a Logic App and a MariaDB server stay
  `unclassified`, so the report shows them as blockers. Azure Database for MariaDB was retired on 19
  September 2025, and Basic Load Balancer on 30 September 2025; a Basic load balancer still running is
  classified, with no capability. Azure Cache for Redis Basic, Standard and Premium retire on 30
  September 2028, its Enterprise and Enterprise Flash tiers on 31 March 2027 (Microsoft Learn,
  *Frequently asked questions on the retirement of Azure Cache for Redis*).
- A cluster in the legacy Enterprise and Enterprise Flash tiers (an `Enterprise_*` or
  `EnterpriseFlash_*` SKU) is always `node-high-availability`, with or without `zones`: it runs on a
  Redis Enterprise cluster of three nodes by default (always an odd number) that never puts a
  partition's primary and replica on the same node (Microsoft Learn, *High availability for Azure Cache
  for Redis*, Enterprise and Enterprise Flash tiers); two or more `zones` decide only its
  `zone-high-availability`. The `zones` rule holds only for those legacy tiers: an Azure Managed Redis
  cluster reads its `highAvailability` and `redundancyMode`, whatever its `zones`. Redis modules of an
  Azure Managed Redis cluster are no capability.

Left out: virtual machines of a scale set, their OS disks (`storageProfile.osDisk`) and their data disks
created with `deleteOption: Delete` (the scale set stands for them), snapshots and autoscale settings,
which become capabilities of their disk or scale set, a Service Bus namespace whose queues, topics or
subscriptions are listed (they stand for it; a namespace with none stays `unclassified`), a FileStorage
account whose shares are listed (they stand for it), share snapshots, which become a capability of their
share, the databases of an Azure Managed Redis cluster (the cluster stands for them), and everything in
an AKS cluster's node resource group (`properties.nodeResourceGroup`, usually
`MC_<group>_<cluster>_<region>`): the node pools' scale sets, load balancers, public IP addresses and
network interfaces, which AKS manages and the cluster stands for, and the FileStorage accounts the Azure
Files CSI driver creates there. A managed disk in that group is a persistent volume that holds data, and
stays; so does a share of such a FileStorage account, a persistent volume too.

### Azure capabilities

| Category | Capability | When |
|---|---|---|
| `compute.vm` (virtual machine) | `ipv6` | a network interface has an IPv6 IP configuration |
| `compute.vm` (virtual machine) | `snapshots` | one of its managed disks has a snapshot |
| `compute.vm` (scale set) | `autoscaling` | an enabled autoscale setting targets it |
| `compute.vm` (scale set) | `zone-high-availability` | it spans two or more zones |
| `storage.block` | `encryption-at-rest` | always: Azure encrypts every managed disk |
| `storage.block` | `snapshots` | a snapshot was taken from the disk |
| `storage.object` | `encryption-at-rest` | always: Azure encrypts every storage account |
| `storage.object` | `object-versioning` | blob versioning is enabled |
| `database.*` | `encryption-at-rest` | always |
| `database.*` | `point-in-time-restore` | `backupRetentionDays` is above 0 |
| `database.*` | `zone-high-availability` | high availability mode `ZoneRedundant` |
| `database.*` | `node-high-availability` | high availability mode `SameZone` |
| `database.*` | `read-replicas` | another server names it as its source |
| `kubernetes.managed` | `autoscaling` | a node pool has autoscaling on |
| `kubernetes.managed` | `zone-high-availability` | a node pool spans two or more zones |
| `kubernetes.managed` | `node-high-availability` | its node pools run two or more nodes in all |
| `messaging.queue` (Service Bus) | `dead-letter-queue` | always: every Service Bus queue has a dead-letter subqueue |
| `messaging.queue` (topic subscription) | `dead-letter-queue` | always: every subscription has a dead-letter subqueue |
| `messaging.queue` (storage queue) | `encryption-at-rest` | always: Azure encrypts every storage account |
| `messaging.topic` | `encryption-at-rest` | always: topics exist only in the Standard and Premium tiers, which encrypt all data at rest |
| `cache.redis` (Azure Cache for Redis) | `node-high-availability` | tier Standard or Premium (a primary and a replica) |
| `cache.redis` (Azure Cache for Redis) | `zone-high-availability` | tier Standard or Premium, and two or more `zones` or `zonalAllocationPolicy` `Automatic` |
| `cache.redis` (Azure Cache for Redis) | `sharding` | tier Premium with `shardCount` 1 or more (OSS clustering) |
| `cache.redis` (Azure Cache for Redis) | `snapshots` | tier Premium with `rdb-backup-enabled` `true` (RDB persistence; AOF alone is no snapshot) |
| `cache.redis` (Azure Cache for Redis) | `encryption-at-rest` | any SKU but C0 and C1, whose disks Azure does not encrypt |
| `cache.redis` (Azure Managed Redis) | `encryption-at-rest` | always |
| `cache.redis` (Azure Managed Redis) | `node-high-availability` | `highAvailability` `Enabled`, `redundancyMode` `LR` or `ZR`, or a legacy Enterprise or Enterprise Flash cluster (always, `zones` or not) |
| `cache.redis` (Azure Managed Redis) | `zone-high-availability` | `redundancyMode` `ZR`, or two or more `zones` (a legacy Enterprise or Enterprise Flash cluster only) |
| `cache.redis` (Azure Managed Redis) | `sharding` | a database's `clusteringPolicy` is `OSSCluster` |
| `cache.redis` (Azure Managed Redis) | `snapshots` | a database has RDB persistence (`persistence.rdbEnabled`) |
| `database.mongodb` (Cosmos DB) | `encryption-at-rest` | always |
| `database.mongodb` (Cosmos DB) | `node-high-availability` | always: each region keeps a quorum of replicas |
| `database.mongodb` (Cosmos DB) | `point-in-time-restore` | `backupPolicy.type` `Continuous` |
| `database.mongodb` (Cosmos DB) | `zone-high-availability` | a location has `isZoneRedundant` true |
| `database.mongodb` (Cosmos DB) | `read-replicas` | two or more locations |
| `database.mongodb` (DocumentDB) | `encryption-at-rest`, `point-in-time-restore` | always |
| `database.mongodb` (DocumentDB) | `node-high-availability` | `highAvailability.targetMode` is not `Disabled` (`SameZone` or `ZoneRedundantPreferred`) |
| `database.mongodb` (DocumentDB) | `zone-high-availability` | `highAvailability.targetMode` is `ZoneRedundantPreferred` (a `SameZone` standby shares its primary's zone) |
| `database.mongodb` (DocumentDB) | `read-replicas` | another cluster names it in `replicaParameters.sourceResourceId` |
| `network.loadbalancer` (load balancer) | `zone-high-availability` | SKU `Standard`, and a frontend IP configuration, or its public IP address, in two or more zones |
| `network.loadbalancer` (load balancer) | `node-high-availability` | the same condition: SKU `Standard` with a zone-redundant frontend ([why](how-it-works.md#load-balancers-and-node-high-availability)); never a Basic load balancer or an Application Gateway. The program credits the load balancer when any one frontend is zone redundant: remove `node-high-availability` (and `zone-high-availability`) by hand when the frontend that serves your workload is not that one, or when you do not want a target's highly available load balancer tier |
| `network.loadbalancer` (load balancer) | `udp` | a load-balancing rule's protocol is `Udp`, `All` (HA ports) or `Quic` (carried over UDP) |
| `network.loadbalancer` (load balancer) | `ipv6` | a load-balancing rule leads from an IPv6 frontend to a backend pool with an IPv6 member |
| `network.loadbalancer` (Application Gateway) | `zone-high-availability` | it spans two or more zones |
| `registry.container` | `encryption-at-rest` | always: Azure encrypts every image in a registry |
| `storage.file` | `encryption-at-rest` | always: Azure Files encrypts every share |
| `storage.file` (share of a FileStorage account) | `zone-high-availability` | the account's SKU is zone redundant (`_ZRS`) |
| `storage.file` (share of a FileStorage account) | `snapshots` | the share has a snapshot |
| `storage.file` (`Microsoft.FileShares`) | `zone-high-availability` | `redundancy` `Zone` |
| `messaging.kafka` (HDInsight) | `encryption-at-rest` | always: Azure encrypts the cluster's managed disks |
| `messaging.kafka` (HDInsight) | `node-high-availability` | the worker role's `targetInstanceCount` is 3 or more |
| `network.dns` (public zone) | `dnssec` | its DNSSEC configuration's `provisioningState` is `Succeeded` (any casing): the zone is signed, whether or not the parent zone holds its DS record yet (`Succeeded` means signed, not delegated); a zone with no configuration, or one in another state (such as `Creating` or `Deleting`), gets none |
| `messaging.kafka` (HDInsight) | `zone-high-availability` | never: a cluster with `zones` set is zonal, every node in the one zone chosen, not zone redundant, and does not survive that zone's loss (Microsoft Learn, *Create an Azure HDInsight cluster that uses Availability Zones*) |

Notes on the capabilities:

- A frontend is IPv6 when its `privateIPAddressVersion` or its public IP address's
  `publicIPAddressVersion` is `IPv6`. A backend pool member is IPv6 when the IP configuration it names
  (of a network interface, or of a scale set's network profile) is `IPv6`, or its address is an IPv6
  address. An IPv6 frontend over IPv4 backends is no `ipv6`: the backends would have to move to IPv6
  too. An Application Gateway is never `ipv6` (it supports no IPv6 backends) and never `udp` (it
  balances HTTP).
- A frontend's public IP address without `zones` is not counted as zone redundant, although Azure now
  makes a Standard one zone redundant in a region with zones: the program cannot see whether a region
  has zones, so it understates rather than overstates. A `ZoneRedundantPreferred` DocumentDB cluster in
  a region without zones falls back to the same zone, and is still credited `zone-high-availability` it
  does not have, for the same reason: remove it by hand there. A DocumentDB cluster with `SameZone` high
  availability gets `node-high-availability` but no `zone-high-availability`: its standby protects
  against a node failure, not a zone outage (Microsoft Learn, *High availability in Azure DocumentDB*).
- No cluster setting gives an HDInsight Kafka topic's replication factor, which decides whether a topic
  survives the loss of a broker: three or more workers are counted as `node-high-availability`, so check
  the topics' replication factor (2 or more) and remove the capability by hand where it is lower.
- A `Microsoft.FileShares` share's snapshots are not listed.
