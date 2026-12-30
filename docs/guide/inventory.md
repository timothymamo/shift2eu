# Build an inventory from your cloud

A how-to guide: turn your AWS, GCP or Azure estate into an inventory file that `shift2eu assess` reads,
with only the provider's own command-line tool, read-only credentials and `jq`. You run the source's list
and describe calls into one directory, run the source's `jq` program over it, add what no call can read,
and check the result. Why it works this way: [How shift2eu works](how-it-works.md#the-inventory-programs);
the file's fields: [The inventory format](inventory-format.md); what each program keeps, sizes and
classifies: [Inventory sources](inventory-sources.md).

## Before you start

You need:

- the provider's CLI (`aws` version 2, `gcloud`, or `az` with the `resource-graph` extension),
  signed in the way you normally sign in. Every command below uses the CLI's default credential
  chain; nothing here asks you to print, paste or store a credential;
- `jq` (the programs are tested with jq 1.8);
- `shift2eu` ([Install](install.md)), or a clone with `make build`;
- the programs from this repository, `docs/guide/inventory/aws.jq`, `gcp.jq` and `azure.jq`. A
  release archive ships them under `docs/guide/inventory/` too.

The shorter path is one script per source, `shift2eu-inventory-aws.sh`,
`shift2eu-inventory-gcp.sh` and `shift2eu-inventory-azure.sh`: each runs exactly this page's commands
for its source and its program, which it embeds, and writes `inventories/<source>.inventory.json`;
`--help` prints its options. It needs bash, the CLI and `jq`, no clone and no `.jq` file. Download
it from the site's inventory page (its *Inventory guide*), where the release's manifest lists it
with its SHA-256 ([Verify a release](verify-releases.md#verify-the-site)), or take it from a release
archive, which holds the three scripts under `docs/guide/inventory/` with mode 0755, covered by the
archive's attestation and `checksums.txt`. The scripts are generated from this page's command
blocks (`make inventory-scripts`), so they cannot drift from it; read one before you run it.

The easy route is your provider's own browser shell: AWS CloudShell, Google Cloud Shell and Azure
Cloud Shell (Bash) have the CLI signed in and `jq` installed, so the commands and the scripts run there
as they are, for GCP and Azure especially.

Every command on this page reads: it lists, describes, gets, searches or queries, and never creates,
updates, deletes or tags anything. Where a provider's inventory service must be switched on first
(AWS Config, the GCP Cloud Asset API), this page says so and leaves that to your cloud administrator.

Run the commands, written for a POSIX shell (sh, dash, bash, zsh), from the directory you want the files
in, such as a clone of this repository: `inventories/` and `*.inventory.json` are in its `.gitignore`,
so neither the raw output nor an inventory can be committed by accident. For each source you:

1. run the source's commands below, which write their JSON output into one directory
   (`inventories/aws/<region>/`, `inventories/gcp/` or `inventories/azure/`);
2. run the source's program once, with `jq -n`, over every file in that directory, and redirect the
   result to `inventories/<source>.inventory.json`;
3. review the inventory, and delete the collected directory.

The source's script does steps 1 and 2 with the same commands and program, and deletes the collected
directory unless you give it `--keep-raw`; step 3, the review, stays yours.

The loops below go on when one call fails, so read what they print on stderr. A failed call
(`AccessDenied`, `AuthorizationFailed`, `PERMISSION_DENIED`) means the setting it reads is missing
from the inventory: fix the permission and collect again, or add the capability by hand.

## AWS

### AWS permissions

The AWS managed policy `ReadOnlyAccess` covers every call. It also lets its holder read your data
(objects in buckets, for example), so prefer a policy, created by your administrator, that allows
only the calls this page makes:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "ec2:DescribeInstances",
        "ec2:DescribeInstanceTypes",
        "ec2:DescribeVolumes",
        "ec2:DescribeSnapshots",
        "ec2:DescribeRegions",
        "autoscaling:DescribeAutoScalingGroups",
        "s3:ListAllMyBuckets",
        "s3:GetBucketVersioning",
        "rds:DescribeDBInstances",
        "eks:ListClusters",
        "eks:DescribeCluster",
        "eks:ListNodegroups",
        "eks:DescribeNodegroup",
        "lambda:ListFunctions",
        "sqs:ListQueues",
        "sqs:GetQueueAttributes",
        "sns:ListTopics",
        "sns:GetTopicAttributes",
        "elasticache:DescribeReplicationGroups",
        "elasticache:DescribeCacheClusters",
        "elasticache:DescribeServerlessCaches",
        "elasticloadbalancing:DescribeLoadBalancers",
        "elasticloadbalancing:DescribeListeners",
        "elasticloadbalancing:DescribeTargetGroups",
        "elasticloadbalancing:DescribeTags",
        "elasticfilesystem:DescribeFileSystems",
        "es:ListDomainNames",
        "es:DescribeDomains",
        "aoss:ListCollections",
        "aoss:BatchGetCollection",
        "kafka:ListClustersV2",
        "route53:ListHostedZones",
        "route53:GetDNSSEC",
        "config:SelectResourceConfig"
      ],
      "Resource": "*"
    }
  ]
}
```

`ec2:DescribeRegions` lists the regions enabled in the account: the AWS inventory script's
`--region all` uses it, and the commands below do not.

The search and Kafka actions read only how a domain, collection or cluster is set up. The policy
grants no data-plane action (no `es:ESHttp*`, `aoss:APIAccessAll` or `kafka-cluster:*`, which would
read or write the documents and topics) and no connection or credentials call (no
`kafka:GetBootstrapBrokers` or `kafka:ListScramSecrets`).

`route53:ListHostedZones` lists your hosted zones, public and private, by ID and name, and
`route53:GetDNSSEC` reads whether a public zone is signed. The policy leaves out one more Route 53
action on purpose: `route53:ListResourceRecordSets` is optional, needed only for the `dns-routing`
capability, which the record-set loop below counts. Add it to the policy only if you want that
capability. It lets its holder read every record of every zone (every name and every value): the
loop's `--query` keeps a count per zone, but it filters on your machine, after the records were read.
To run without it, leave the action out of the policy and skip the record-set loop under
[Collect from AWS](#collect-from-aws); no zone then gets `dns-routing`, so check by hand which zones use
weighted, latency, failover, geolocation, geoproximity, IP-based, multivalue answer, health-checked
or traffic-policy records, and add `dns-routing` to them.

`ViewOnlyAccess` is narrower than `ReadOnlyAccess`: it lists and describes resources and grants no
reads of your data. It may lack some of the actions above, though, so check it against this list with
the IAM policy simulator before you rely on it. The custom policy above is the minimal option.

### Collect from AWS

Run these once per region you use, with the region in `AWS_REGION`. Each region's output goes to a
directory of its own:

```bash
export AWS_REGION=eu-central-1
out="inventories/aws/$AWS_REGION"
mkdir -p "$out"

aws ec2 describe-instances --output json --query '{Reservations: Reservations[].{Instances: Instances[].{
  InstanceId: InstanceId, InstanceType: InstanceType, State: {Name: State.Name},
  Placement: {AvailabilityZone: Placement.AvailabilityZone},
  BlockDeviceMappings: BlockDeviceMappings[].{Ebs: {VolumeId: Ebs.VolumeId}},
  NetworkInterfaces: NetworkInterfaces[].{Ipv6AddressCount: length(Ipv6Addresses || `[]`)},
  Tags: Tags[].{Key: Key}}}}' > "$out/ec2-instances.json"

aws opensearch list-domain-names --output json \
  --query '{DomainNames: DomainNames[].{DomainName: DomainName}}' > "$out/opensearch-domain-names.json"
jq -r '.DomainNames[].DomainName' "$out/opensearch-domain-names.json" |
  xargs -r -n 5 aws opensearch describe-domains --output json --query '{DomainStatusList: DomainStatusList[].{
    DomainName: DomainName, ARN: ARN, EngineVersion: EngineVersion, Deleted: Deleted,
    ClusterConfig: {InstanceType: ClusterConfig.InstanceType, InstanceCount: ClusterConfig.InstanceCount,
    ZoneAwarenessEnabled: ClusterConfig.ZoneAwarenessEnabled,
    MultiAZWithStandbyEnabled: ClusterConfig.MultiAZWithStandbyEnabled},
    EBSOptions: {EBSEnabled: EBSOptions.EBSEnabled, VolumeSize: EBSOptions.VolumeSize},
    EncryptionAtRestOptions: {Enabled: EncryptionAtRestOptions.Enabled}}}' --domain-names \
  > "$out/opensearch-domains.json"

f="$out/opensearchserverless-collections.json"
: > "$f"
token=
while :; do
  if ! page=$(aws opensearchserverless list-collections --output json --max-results 100 \
      ${token:+--next-token} ${token:+"$token"} \
      --query '{collectionSummaries: collectionSummaries[].{id: id, name: name}, nextToken: nextToken}'); then
    if [ -n "$token" ]; then
      echo "list-collections failed: $f is incomplete; collect $out again" >&2
    else
      echo "list-collections failed on its first page: $f is empty;" \
        "if the region runs OpenSearch Serverless, collect $out again" >&2
    fi
    break
  fi
  printf '%s\n' "$page" >> "$f"
  last=$token
  token=$(printf '%s' "$page" | jq -r '.nextToken // empty')
  if [ -z "$token" ]; then
    break
  fi
  if [ "$token" = "$last" ]; then
    echo "list-collections repeated its nextToken: $f may be incomplete; collect $out again" >&2
    break
  fi
done
jq -r '.collectionSummaries[]?.id' "$f" |
  xargs -r -n 100 aws opensearchserverless batch-get-collection --output json --query '{collectionDetails:
    collectionDetails[].{name: name, arn: arn, type: type, standbyReplicas: standbyReplicas,
    status: status}}' --ids \
  > "$out/opensearchserverless-batch-collections.json"

aws kafka list-clusters-v2 --output json --query '{ClusterInfoList: ClusterInfoList[].{
  ClusterName: ClusterName, ClusterType: ClusterType, ClusterArn: ClusterArn, State: State,
  Provisioned: Provisioned.{NumberOfBrokerNodes: NumberOfBrokerNodes,
  BrokerNodeGroupInfo: BrokerNodeGroupInfo.{InstanceType: InstanceType, ClientSubnets: ClientSubnets,
  StorageInfo: {EbsStorageInfo: {VolumeSize: StorageInfo.EbsStorageInfo.VolumeSize}}}}}}' \
  > "$out/kafka-clusters-v2.json"

# The vCPU and memory of the instance types in use.
# A search domain's and a Kafka broker's instance type is built on an EC2 type
# (r6g.large.search and kafka.m5.large are r6g.large and m5.large), asked for one
# at a time: a type with no EC2 twin fails alone and its resource stays unsized.
{ jq -r '[.Reservations[].Instances[].InstanceType] | unique[]' "$out/ec2-instances.json" |
    xargs -r -n 100 aws ec2 describe-instance-types --output json --query '{InstanceTypes: InstanceTypes[].{
      InstanceType: InstanceType, VCpuInfo: {DefaultVCpus: VCpuInfo.DefaultVCpus},
      MemoryInfo: {SizeInMiB: MemoryInfo.SizeInMiB}}}' --instance-types
  jq -rn '[inputs | (.DomainStatusList[]?.ClusterConfig.InstanceType // empty | select(endswith(".search"))
      | sub("\\.search$"; "")), (.ClusterInfoList[]?.Provisioned.BrokerNodeGroupInfo.InstanceType // empty
      | select(startswith("kafka.")) | sub("^kafka\\."; ""))] | unique[] | select(test("^o[a-z][0-9]") | not)' \
    "$out/opensearch-domains.json" "$out/kafka-clusters-v2.json" |
    xargs -r -n 1 aws ec2 describe-instance-types --output json --query '{InstanceTypes: InstanceTypes[].{
      InstanceType: InstanceType, VCpuInfo: {DefaultVCpus: VCpuInfo.DefaultVCpus},
      MemoryInfo: {SizeInMiB: MemoryInfo.SizeInMiB}}}' --instance-types
} > "$out/ec2-instance-types.json"

aws ec2 describe-volumes --output json --query '{Volumes: Volumes[].{
  VolumeId: VolumeId, AvailabilityZone: AvailabilityZone, Encrypted: Encrypted, Size: Size,
  Attachments: Attachments[].{InstanceId: InstanceId, DeleteOnTermination: DeleteOnTermination}}}' \
  > "$out/ec2-volumes.json"
aws ec2 describe-snapshots --owner-ids self --output json \
  --query '{Snapshots: Snapshots[].{VolumeId: VolumeId}}' > "$out/ec2-snapshots.json"
aws autoscaling describe-auto-scaling-groups --output json --query '{AutoScalingGroups: AutoScalingGroups[].{
  AutoScalingGroupName: AutoScalingGroupName, AutoScalingGroupARN: AutoScalingGroupARN,
  MinSize: MinSize, MaxSize: MaxSize, AvailabilityZones: AvailabilityZones,
  Tags: Tags[].{Key: Key}}}' > "$out/autoscaling-groups.json"

aws s3api list-buckets --output json \
  --query '{Buckets: Buckets[].{Name: Name, BucketRegion: BucketRegion}}' > "$out/s3-buckets.json"
jq -r '.Buckets[].Name' "$out/s3-buckets.json" | while read -r bucket; do
  aws s3api get-bucket-versioning --bucket "$bucket" --output json --query '{Status: Status}' |
    jq --arg bucket "$bucket" '{Bucket: $bucket, Versioning: .}'
done > "$out/s3-versioning.json"

aws rds describe-db-instances --output json --query '{DBInstances: DBInstances[].{
  DBInstanceIdentifier: DBInstanceIdentifier, DBInstanceArn: DBInstanceArn,
  DBClusterIdentifier: DBClusterIdentifier, Engine: Engine, AllocatedStorage: AllocatedStorage,
  AvailabilityZone: AvailabilityZone, BackupRetentionPeriod: BackupRetentionPeriod, MultiAZ: MultiAZ,
  StorageEncrypted: StorageEncrypted,
  ReadReplicaDBInstanceIdentifiers: ReadReplicaDBInstanceIdentifiers}}' > "$out/rds-instances.json"

aws elasticache describe-replication-groups --output json --query '{ReplicationGroups: ReplicationGroups[].{
  ReplicationGroupId: ReplicationGroupId, ARN: ARN, Engine: Engine, AutomaticFailover: AutomaticFailover,
  MultiAZ: MultiAZ, ClusterEnabled: ClusterEnabled, SnapshotRetentionLimit: SnapshotRetentionLimit,
  AtRestEncryptionEnabled: AtRestEncryptionEnabled, StorageEncryptionType: StorageEncryptionType,
  MemberClusters: MemberClusters, NodeGroups: NodeGroups[].{
  NodeGroupMembers: NodeGroupMembers[].{CacheClusterId: CacheClusterId}},
  CacheNodeType: CacheNodeType}}' > "$out/elasticache-replication-groups.json"
aws elasticache describe-cache-clusters --output json --query '{CacheClusters: CacheClusters[].{
  CacheClusterId: CacheClusterId, ARN: ARN, ReplicationGroupId: ReplicationGroupId, Engine: Engine,
  NumCacheNodes: NumCacheNodes, SnapshotRetentionLimit: SnapshotRetentionLimit,
  AtRestEncryptionEnabled: AtRestEncryptionEnabled,
  CacheNodeType: CacheNodeType}}' > "$out/elasticache-cache-clusters.json"
aws elasticache describe-serverless-caches --output json --query '{ServerlessCaches: ServerlessCaches[].{
  ServerlessCacheName: ServerlessCacheName, ARN: ARN, Engine: Engine,
  SnapshotRetentionLimit: SnapshotRetentionLimit}}' \
  > "$out/elasticache-serverless-caches.json"

aws elbv2 describe-load-balancers --output json --query '{LoadBalancers: LoadBalancers[].{
  LoadBalancerName: LoadBalancerName, LoadBalancerArn: LoadBalancerArn, Type: Type,
  IpAddressType: IpAddressType, AvailabilityZones: AvailabilityZones[].{ZoneName: ZoneName}}}' \
  > "$out/elbv2-load-balancers.json"
jq -r '.LoadBalancers[].LoadBalancerArn' "$out/elbv2-load-balancers.json" | while read -r lb; do
  aws elbv2 describe-listeners --load-balancer-arn "$lb" --output json --query '{Listeners: Listeners[].{
    ListenerArn: ListenerArn, LoadBalancerArn: LoadBalancerArn, Protocol: Protocol, Port: Port}}'
done > "$out/elbv2-listeners.json"
aws elbv2 describe-target-groups --output json --query '{TargetGroups: TargetGroups[].{
  TargetGroupArn: TargetGroupArn, IpAddressType: IpAddressType, LoadBalancerArns: LoadBalancerArns}}' \
  > "$out/elbv2-target-groups.json"
# The tag keys of the load balancers, to leave out those a Kubernetes cluster created.
jq -r '.LoadBalancers[].LoadBalancerArn' "$out/elbv2-load-balancers.json" |
  xargs -r -n 20 aws elbv2 describe-tags --output json --query '{TagDescriptions: TagDescriptions[].{
    ResourceArn: ResourceArn, Tags: Tags[].{Key: Key}}}' --resource-arns > "$out/elbv2-tags.json"
aws elb describe-load-balancers --output json --query '{LoadBalancerDescriptions: LoadBalancerDescriptions[].{
  LoadBalancerName: LoadBalancerName, AvailabilityZones: AvailabilityZones}}' \
  > "$out/elb-load-balancers.json"

aws efs describe-file-systems --output json --query '{FileSystems: FileSystems[].{
  FileSystemId: FileSystemId, FileSystemArn: FileSystemArn, Encrypted: Encrypted,
  AvailabilityZoneName: AvailabilityZoneName, SizeInBytes: {Value: SizeInBytes.Value}}}' \
  > "$out/efs-file-systems.json"

aws eks list-clusters --output json | jq -r '.clusters[]' | while read -r cluster; do
  aws eks describe-cluster --name "$cluster" --output json \
    --query '{cluster: {name: cluster.name, arn: cluster.arn}}'
  aws eks list-nodegroups --cluster-name "$cluster" --output json | jq -r '.nodegroups[]' |
    while read -r nodegroup; do
      aws eks describe-nodegroup --cluster-name "$cluster" --nodegroup-name "$nodegroup" \
        --output json --query '{nodegroup: {clusterName: nodegroup.clusterName,
          nodegroupArn: nodegroup.nodegroupArn, scalingConfig: nodegroup.scalingConfig,
          resources: {autoScalingGroups: nodegroup.resources.autoScalingGroups}}}'
    done
done > "$out/eks.json"

aws lambda list-functions --output json \
  --query '{Functions: Functions[].{FunctionName: FunctionName, FunctionArn: FunctionArn}}' \
  > "$out/lambda-functions.json"

aws sqs list-queues --output json | jq -r '.QueueUrls[]?' | while read -r queue; do
  aws sqs get-queue-attributes --queue-url "$queue" --output json \
    --attribute-names QueueArn RedrivePolicy SqsManagedSseEnabled KmsMasterKeyId
done > "$out/sqs-queues.json"

aws sns list-topics --output json | jq -r '.Topics[]?.TopicArn' | while read -r topic; do
  aws sns get-topic-attributes --topic-arn "$topic" --output json --query '{Attributes: {
    TopicArn: Attributes.TopicArn, KmsMasterKeyId: Attributes.KmsMasterKeyId}}'
done > "$out/sns-topics.json"

# Route 53 hosted zones: each zone's ID, name and whether it is private.
aws route53 list-hosted-zones --output json \
  --query 'HostedZones[].{Id: Id, Name: Name, PrivateZone: Config.PrivateZone}' \
  > "$out/route53-hosted-zones.json"
# Whether each public zone is signed with DNSSEC: its signed state alone, never its keys.
# The zone's ID is passed without the /hostedzone/ prefix the list writes.
jq -r '.[] | select(.PrivateZone == false) | .Id | ltrimstr("/hostedzone/")' \
    "$out/route53-hosted-zones.json" |
  while IFS= read -r id; do
    aws route53 get-dnssec --hosted-zone-id "$id" --output json --query 'Status.ServeSignature' |
      jq --arg hz "$id" '{Id: ("/hostedzone/" + $hz), ServeSignature: .}'
  done | jq -s . > "$out/route53-dnssec.json"
# Optional, for dns-routing only (needs route53:ListResourceRecordSets, see "AWS permissions"):
# how many record sets of each public zone route by client or by health, a count and no record.
jq -r '.[] | select(.PrivateZone == false) | .Id | ltrimstr("/hostedzone/")' \
    "$out/route53-hosted-zones.json" |
  while IFS= read -r id; do
    aws route53 list-resource-record-sets --hosted-zone-id "$id" --output json \
      --query 'length(ResourceRecordSets[?SetIdentifier || HealthCheckId || MultiValueAnswer || TrafficPolicyInstanceId])' |
      jq --arg hz "$id" '{Id: ("/hostedzone/" + $hz), RoutedRecordSets: .}'
  done | jq -s . > "$out/route53-routed-record-sets.json"

# Optional: everything else, from AWS Config (see "Everything else on AWS").
aws configservice select-resource-config \
  --expression "SELECT resourceId, resourceName, resourceType, awsRegion" \
  --output json > "$out/config.json"
```

Every list and describe call above, `select-resource-config` included, is paginated by AWS, and the
AWS CLI version 2 fetches every page and merges them before it applies `--query`, so each file holds
the whole region. Do not pass `--no-paginate` or `--max-items`. The one exception is
`opensearchserverless list-collections`: the AWS CLI has no paginator for it and answers with one page
(20 collections by default), so the guide pages it by hand. Its loop asks for 100 collections a page,
the documented maximum, passes each page's `nextToken` back as `--next-token` until a page returns
none, and appends every page to `opensearchserverless-collections.json` as a JSON value of its own;
the `batch-get-collection` call reads the IDs of every page. A page that fails leaves the file
incomplete: the loop stops, says so on stderr, and the region must be collected again. It also stops,
with a message, if AWS hands back the token it was just given, rather than ask for the same page
forever.

`describe-instance-types` takes at most 100 instance types per call; `xargs -n 100` splits a longer list
into several calls, and the program reads each. `elbv2 describe-tags` takes at most 20 load balancers per
call, so `xargs -n 20` splits the same way. `opensearch describe-domains` is asked for 5 domains at a
time and `opensearchserverless batch-get-collection` for 100 collections, its documented maximum.

What each call keeps, and why a region where a service does not run gives an empty file:
[What the AWS calls keep](inventory-sources.md#what-the-aws-calls-keep).

### Build the AWS inventory

```bash
jq -n -f docs/guide/inventory/aws.jq inventories/aws/*/*.json > inventories/aws.inventory.json
```

Review `inventories/aws.inventory.json`, then delete the raw output: `rm -r inventories/aws`. AWS Config
must be recording for App Runner services, ECR repositories and everything the service calls do not
list to appear ([Everything else on AWS](inventory-sources.md#everything-else-on-aws)).

## GCP

### GCP permissions

Prefer these roles on the project, each of which reads configuration only:

- `roles/cloudasset.viewer` (Cloud Asset Inventory, which also lists Bare Metal Solution servers:
  no Bare Metal Solution role is needed, as the program reads nothing more about them);
- `roles/compute.viewer` (instances, managed instance groups, snapshots, and the URL maps, backend
  services, forwarding rules, target pools and target HTTP and HTTPS proxies of load balancers);
- `roles/cloudsql.viewer` (Cloud SQL instances);
- `roles/container.clusterViewer` (GKE clusters);
- `roles/pubsub.viewer` (Pub/Sub subscriptions);
- `roles/storage.bucketViewer` (bucket metadata, with no access to the objects in them);
- `roles/redis.viewer` (Memorystore for Redis instances and clusters);
- `roles/memorystore.viewer` (Memorystore for Valkey instances);
- `roles/file.viewer` (Filestore instances);
- `roles/cloudfunctions.viewer` (Cloud Functions, for the Cloud Run service each one runs on);
- `roles/managedkafka.viewer` (Managed Service for Apache Kafka clusters). It is read-only and lacks
  `managedkafka.clusters.connect`, so it reaches no broker and no message, but it can also read the
  topics, the consumer groups and their offsets, the ACLs, the schemas and the connector
  configurations, which can hold credentials in plain text; the listing needs none of them. If that
  is too much, grant a custom role with only `managedkafka.clusters.list` instead;
- `roles/artifactregistry.reader` (Artifact Registry repositories). It is read-only, but it can also
  download the artifacts in the repositories (`artifactregistry.repositories.downloadArtifacts`), which
  the listing does not need; no predefined Artifact Registry role lists repositories without it. If
  that is too much, grant a custom role with only `artifactregistry.repositories.list` and
  `artifactregistry.repositories.get` instead;
- `roles/dns.reader` (Cloud DNS managed zones: each zone's visibility and whether it is signed). It is
  read-only, but it reads far more than the calls keep: beside `dns.resourceRecordSets.list`, see
  below, it holds, among others, `dns.changes.list` and `dns.changes.get` (each zone's change history: every record
  ever added or deleted, with its values), `dns.responsePolicies.list` and
  `dns.responsePolicyRules.list` (the response policy rules, with their local records),
  `dns.policies.list` (the server policies), `dns.dnsKeys.list` (the zones' DNSSEC keys) and
  `dns.managedZones.get` (each zone's full configuration), and it also lists the projects its holder
  can see (`resourcemanager.projects.list`) and reads networks (`compute.networks.get`) (the role's
  full list: [Cloud DNS access control](https://cloud.google.com/dns/docs/access-control)); no predefined
  Cloud DNS role lists zones without them.

`dns.resourceRecordSets.list` is optional, needed only for the `dns-routing` capability, which the
record-set loop under [Collect from GCP](#collect-from-gcp) counts. It lets its holder read
every record of every zone (every name and every value): the loop's `--filter` and `--format` keep a
count per zone, but the permission returns every record to whoever holds it. To run without it,
grant a custom role with only `dns.managedZones.list` instead of `roles/dns.reader`, and skip the
record-set loop; no zone then gets `dns-routing`, so check by hand which zones hold weighted round
robin, geolocation or failover records, and add `dns-routing` to them. That role also reads no change
history, response policy rule or server policy. It still returns each zone's whole configuration (its
DNS name, name servers, attached networks and forwarding targets) to the caller, of which the
`--format` keeps only the listed fields on disk.

The simpler fallback is `roles/cloudasset.viewer` and the basic role `roles/viewer`, which covers
every call too but is broad: it reads the configuration of every service in the project, far more
than this page needs. The Cloud Asset API (`cloudasset.googleapis.com`) must be enabled on the project;
if it is not, ask your administrator to enable it.

The GCP inventory script makes two reads of its own, which the commands below do not:
`gcloud config get-value project`, the project the CLI is set to, a local read that needs no
permission, and `gcloud projects describe`, its sign-in check, which needs
`resourcemanager.projects.get`, held by `roles/compute.viewer` and by `roles/viewer`.

### Collect from GCP

```bash
project=example-project   # your project ID
out=inventories/gcp
mkdir -p "$out"

# Keep only the one label gcp.jq reads, not the values of any other label.
gcloud asset search-all-resources --scope="projects/$project" --quiet \
  --format='json(name,assetType,location,labels)' |
  jq '[.[] | if .labels then .labels |= with_entries(select(.key == "goog-gke-node")) else . end]' \
  > "$out/assets.json"

# Whether the asset listing holds an asset type, in a region when one is given:
# the Memorystore, Filestore and Artifact Registry lists below run only then.
has() { jq -e --arg t "$1" --arg r "${2:-}" \
  'any(.[]; .assetType == $t and ($r == "" or (.name | contains("/locations/" + $r + "/"))))' \
  "$out/assets.json" > /dev/null; }

gcloud compute instances list --project="$project" --quiet \
  --format='json(kind,selfLink,machineType,metadata.items[].key,disks[].source,disks[].boot,disks[].autoDelete,networkInterfaces[].stackType,networkInterfaces[].ipv6AccessConfigs[].type)' \
  > "$out/compute-instances.json"
# The vCPU and memory of the machine types in use, and every disk's size.
types="$(jq -r '[.[].machineType // empty | split("/") | last] | unique | join(" ")' "$out/compute-instances.json")"
# With no instances there are no types to ask for: write an empty list instead.
if [ -n "$types" ]; then
  gcloud compute machine-types list --project="$project" --filter="name:($types)" --quiet \
    --format='json(kind,selfLink,name,zone,guestCpus,memoryMb)' > "$out/compute-machine-types.json"
else
  echo '[]' > "$out/compute-machine-types.json"
fi

gcloud compute disks list --project="$project" --quiet \
  --format='json(kind,name,zone,region,sizeGb)' > "$out/compute-disks.json"
gcloud compute instance-groups managed list --project="$project" --quiet \
  --format='json(kind,selfLink,status.autoscaler)' > "$out/compute-instance-groups.json"
gcloud compute snapshots list --project="$project" --quiet \
  --format='json(kind,sourceDisk)' > "$out/compute-snapshots.json"
gcloud sql instances list --project="$project" --quiet \
  --format='json(kind,selfLink,region,databaseVersion,replicaNames,settings.availabilityType,settings.tier,settings.dataDiskSizeGb,settings.backupConfiguration.pointInTimeRecoveryEnabled,settings.backupConfiguration.binaryLogEnabled)' \
  > "$out/sql-instances.json"
gcloud storage buckets list --project="$project" --raw --quiet \
  --format='json(kind,name,versioning)' > "$out/storage-buckets.json"
gcloud container clusters list --project="$project" --quiet \
  --format='json(selfLink,location,currentNodeCount,autopilot.enabled,nodePools[].autoscaling.enabled,nodePools[].instanceGroupUrls)' \
  > "$out/container-clusters.json"
gcloud pubsub subscriptions list --project="$project" --quiet \
  --format='json(name,deadLetterPolicy.deadLetterTopic)' > "$out/pubsub-subscriptions.json"

# Load balancers: global and every region's, each list by default.
gcloud compute url-maps list --project="$project" --quiet \
  --format='json(selfLink,region,defaultService,defaultRouteAction.weightedBackendServices[].backendService,defaultRouteAction.requestMirrorPolicy.backendService,defaultCustomErrorResponsePolicy.errorService,pathMatchers[].defaultService,pathMatchers[].defaultRouteAction.weightedBackendServices[].backendService,pathMatchers[].defaultRouteAction.requestMirrorPolicy.backendService,pathMatchers[].defaultCustomErrorResponsePolicy.errorService,pathMatchers[].pathRules[].service,pathMatchers[].pathRules[].routeAction.weightedBackendServices[].backendService,pathMatchers[].pathRules[].routeAction.requestMirrorPolicy.backendService,pathMatchers[].pathRules[].customErrorResponsePolicy.errorService,pathMatchers[].routeRules[].service,pathMatchers[].routeRules[].routeAction.weightedBackendServices[].backendService,pathMatchers[].routeRules[].routeAction.requestMirrorPolicy.backendService,pathMatchers[].routeRules[].customErrorResponsePolicy.errorService)' \
  > "$out/compute-url-maps.json"
gcloud compute backend-services list --project="$project" --quiet \
  --format='json(kind,selfLink,region,protocol,loadBalancingScheme,ipAddressSelectionPolicy)' \
  > "$out/compute-backend-services.json"
gcloud compute forwarding-rules list --project="$project" --quiet \
  --format='json(kind,selfLink,region,IPProtocol,ipVersion,target,backendService)' \
  > "$out/compute-forwarding-rules.json"
gcloud compute target-pools list --project="$project" --quiet \
  --format='json(kind,selfLink,region)' > "$out/compute-target-pools.json"
gcloud compute target-https-proxies list --project="$project" --quiet \
  --format='json(kind,selfLink,urlMap)' > "$out/compute-target-https-proxies.json"
gcloud compute target-http-proxies list --project="$project" --quiet \
  --format='json(kind,selfLink,urlMap)' > "$out/compute-target-http-proxies.json"

# Cloud DNS managed zones.
# The list gives each zone's number, name, visibility and whether it is signed.
# It writes no project, so jq adds it, for the join with the asset
# listing, which names a zone by its number.
gcloud dns managed-zones list --project="$project" --quiet \
  --format='json(kind,id,name,visibility,dnssecConfig.state)' |
  jq --arg p "$project" '[.[] | .project = $p]' > "$out/dns-managed-zones.json"
# Optional, for dns-routing only (needs dns.resourceRecordSets.list, see "GCP permissions"):
# how many record sets of each public zone route by a policy, a count and no record.
jq -r '.[] | select(.visibility == "public") | "\(.id) \(.name)"' "$out/dns-managed-zones.json" |
  while read -r id zone; do
    if routed_types=$(gcloud dns record-sets list --project="$project" --zone="$zone" --quiet \
        --filter='routingPolicy:*' --format='value(type)'); then
      printf '%s' "$routed_types" | jq -R -s --arg p "$project" --arg i "$id" \
        '{project: $p, id: $i, routedRecordSets: (split("\n") | map(select(. != "")) | length)}'
    fi
  done | jq -s . > "$out/dns-routed-record-sets.json"

# Memorystore, per region: the regions come from the asset listing, and each
# list runs only in a region that holds its asset type.
for region in $(jq -r '[.[] | select(.assetType | test("^(redis|memorystore)\\.googleapis\\.com/")) | .name | capture("/locations/(?<r>[^/]+)/").r] | unique | .[]' "$out/assets.json"); do
  if has redis.googleapis.com/Instance "$region"; then
    gcloud redis instances list --project="$project" --region="$region" --quiet \
      --format='json(name,tier,memorySizeGb,replicaCount,locationId,alternativeLocationId,nodes[].zone,persistenceConfig.persistenceMode)'
  fi
  if has redis.googleapis.com/Cluster "$region"; then
    gcloud redis clusters list --project="$project" --region="$region" --quiet \
      --format='json(name,shardCount,replicaCount,nodeType,sizeGb,zoneDistributionConfig.mode,persistenceConfig.mode)'
  fi
  if has memorystore.googleapis.com/Instance "$region"; then
    gcloud memorystore instances list --project="$project" --location="$region" --quiet \
      --format='json(name,mode,shardCount,replicaCount,nodeType,nodeConfig.sizeGb,zoneDistributionConfig.mode,persistenceConfig.mode)'
  fi
done > "$out/memorystore.json"

# Filestore and Artifact Registry, when the asset listing holds one of theirs.
if has file.googleapis.com/Instance; then
  gcloud filestore instances list --project="$project" --quiet \
    --format='json(name,tier,fileShares[].capacityGb,protocol)' > "$out/filestore-instances.json"
else
  echo '[]' > "$out/filestore-instances.json"
fi
if has artifactregistry.googleapis.com/Repository; then
  gcloud artifacts repositories list --project="$project" --location=all --quiet \
    --format='json(name,format,mode)' > "$out/artifacts-repositories.json"
else
  echo '[]' > "$out/artifacts-repositories.json"
fi

# Managed Service for Apache Kafka, per region the asset listing names a cluster in,
# merged into one list (an empty one when there is none): only each cluster's name
# and capacity, never its bootstrap address or network access.
for region in $(jq -r '[.[] | select(.assetType == "managedkafka.googleapis.com/Cluster") | .name | capture("/locations/(?<r>[^/]+)/").r] | unique | .[]' "$out/assets.json"); do
  gcloud managed-kafka clusters list --project="$project" --location="$region" --quiet \
    --format='json(name,capacityConfig)'
done | jq -s 'add // []' > "$out/managed-kafka-clusters.json"

# The Cloud Run service each 2nd gen function runs on, per region with functions.
for region in $(jq -r '[.[] | select(.assetType == "cloudfunctions.googleapis.com/Function") | .name | capture("/locations/(?<r>[^/]+)/").r] | unique | .[]' "$out/assets.json"); do
  gcloud functions list --project="$project" --v2 --regions="$region" --quiet \
    --format='json(name,serviceConfig.service)'
done > "$out/functions.json"
```

The Memorystore, Filestore, Artifact Registry, Managed Kafka and Cloud Functions lists run only
when the asset listing holds a resource of theirs, so a project that does not use a service never
calls its API, which may not be enabled. Every `gcloud` call above carries `--quiet`, which makes
it take the default answer, No, when it offers to enable an API, as it does on a project with that
API disabled; if any call still asks to enable one, answer N: enabling an API writes to the project.

A call whose API is not enabled in the project fails with the reason `SERVICE_DISABLED` ("... API
has not been used in project ... before or it is disabled"). That answer alone proves nothing
missing: it also comes back for an API disabled after use, whose resources remain. Run by hand, check
the asset listing (`assets.json`): if it holds none of that service's resources (asset types that
start with the service name, such as `sqladmin.googleapis.com/`), the call leaves its file empty,
which the program reads as none, so carry on; if it does hold some, enable the API (or ask your
administrator to) and run the call again. The inventory script reports a call as not enabled, in one
line, `<step>: the <service> API is not enabled in <project>: none collected`, without counting its
step as failed, only when the call asks for JSON, the answer names the API the call itself needs
(the script writes that service before each call, from its command group: `sqladmin.googleapis.com`
for the Cloud SQL list, say) and this project, and its asset listing holds none of that service's
resources; otherwise, and for an answer that names no service or another API than the call's, and
for any other error (a permission denied, for one), the step fails. The Cloud Asset listing can lag
recent changes: a resource created just before the run may not be listed yet, so after changes to the
project, run the script again a little later. The
Cloud Asset API is the exception: without the asset listing there is no inventory, so a disabled
`cloudasset.googleapis.com` still fails its step; ask your administrator to enable it (see
[GCP permissions](#gcp-permissions)).

Check that a list is not empty when the asset listing holds its resources: a failed list (a
missing role or an interrupted run) stops nothing, and its error on stderr is the only sign. With
Cloud Functions, check `functions.json`: without it each function's Cloud Run service is counted a
second time, as a `serverless.container` (`roles/cloudfunctions.viewer`). With load balancers, check
the compute lists (`roles/compute.viewer`). A failed `compute-target-pools.json` leaves every target
pool out, with nothing in its place. A failed `compute-url-maps.json` puts, in place of each URL
map, one load balancer per backend service it names. A failed `compute-backend-services.json`
leaves out every load balancer that is a backend service alone, gives the URL maps no `udp` or
`ipv6` from their backend services, and keeps a service mesh's URL map as a load balancer. A failed
`compute-forwarding-rules.json`, `compute-target-https-proxies.json` or
`compute-target-http-proxies.json` leaves the load balancers in, but without the `ipv6` or `udp`
their forwarding rules prove. A failed Valkey list in `memorystore.json`
leaves every Valkey instance without `sharding` and without its size (`roles/memorystore.viewer`).
A failed Managed Kafka list in a region leaves that region's clusters without their size
(`roles/managedkafka.viewer`); check that `managed-kafka-clusters.json` holds every cluster the
asset listing names. A zone in the asset listing that `dns-managed-zones.json` does not hold stays
`unclassified`: check that the file holds every zone when the asset listing names some
(`roles/dns.reader`). A failed record-set call leaves its zone without `dns-routing`.

For several projects, collect each into a directory of its own and build one inventory per project.
What each call keeps: [What the GCP calls keep](inventory-sources.md#what-the-gcp-calls-keep).

### Build the GCP inventory

```bash
jq -n -f docs/guide/inventory/gcp.jq inventories/gcp/*.json > inventories/gcp.inventory.json
```

Review `inventories/gcp.inventory.json`, then delete the raw output: `rm -r inventories/gcp`.

## Azure

### Azure permissions

The built-in `Reader` role on the subscription. Its one action, `*/read`, covers Resource Graph and
the management-plane reads below (Service Bus queues, topics and topic subscriptions, storage queues,
blob service properties, file shares and Redis Enterprise databases); none of the commands reads a
storage account key, an access key or any data. The three reads added for file shares, topic
subscriptions and Azure Managed Redis are the actions
`Microsoft.Storage/storageAccounts/fileServices/shares/read`,
`Microsoft.ServiceBus/namespaces/topics/subscriptions/read` and
`Microsoft.Cache/redisEnterprise/databases/read`, all within `*/read`. An HDInsight cluster is read
only through what the Resource Graph query below projects, which `*/read` covers: no HDInsight
command, and no action that reads a cluster's configuration or credentials, is needed or granted.
The DNS zones come from Resource Graph, and the DNSSEC loop reads
`Microsoft.Network/dnszones/dnssecConfigs/default/read` (beside `Microsoft.Network/dnszones/read`),
both within `*/read`. `*/read` also covers every record read of a zone
(`Microsoft.Network/dnszones/recordsets/read`, `Microsoft.Network/dnszones/all/read` and one per
record type, such as `Microsoft.Network/dnszones/A/read`), so its holder can read every record of
every zone; no command here reads one.

The Azure inventory script makes two reads of its own: `az extension show --name resource-graph`,
which reads the CLI's local extensions and needs no role, and `az account show`, its sign-in
check, which reads the CLI's own account and needs none beyond being signed in.

### Collect from Azure

Resource Graph returns at most 1,000 rows per call, so the loop below fetches page after page until
no skip token is left. It reads the subscription the CLI is set to (`az account show`), and every
call below names it: `--subscription "$subscription"`, `--subscriptions` for Resource Graph, and the
resource ID in the URL of each REST call. To collect another subscription, set `subscription` to its ID
instead; nothing changes the subscription the CLI is set to:

```bash
subscription="$(az account show --query id --output tsv)"
out=inventories/azure
mkdir -p "$out"

# Keep only the properties azure.jq reads, and only for the types it reads them from.
# An HDInsight cluster has a branch of its own: its roles array is expanded and
# only its kind, its state and the worker role's count, VM size and disks are
# packed back, as each role
# also carries its admin user, SSH key, script actions and network.
query="Resources
| where type =~ 'microsoft.hdinsight/clusters'
| mv-expand role = properties.computeProfile.roles
| where role.name =~ 'workernode'
| extend properties = bag_pack(
    'clusterDefinition', bag_pack('kind', properties.clusterDefinition.kind),
    'clusterState', properties.clusterState,
    'computeProfile', bag_pack('roles', pack_array(bag_pack(
      'name', role.name,
      'targetInstanceCount', role.targetInstanceCount,
      'hardwareProfile', bag_pack('vmSize', role.hardwareProfile.vmSize),
      'dataDisksGroups', pack_array(bag_pack(
        'disksPerNode', role.dataDisksGroups[0].disksPerNode,
        'diskSizeGB', role.dataDisksGroups[0].diskSizeGB))))))
| union (Resources
  | where type !~ 'microsoft.hdinsight/clusters'
  | extend properties = case(
    type =~ 'microsoft.compute/virtualmachines', bag_pack(
      'virtualMachineScaleSet', bag_pack('id', properties.virtualMachineScaleSet.id),
      'storageProfile', bag_pack(
        'osDisk', bag_pack('managedDisk', bag_pack('id', properties.storageProfile.osDisk.managedDisk.id)),
        'dataDisks', properties.storageProfile.dataDisks),
      'networkProfile', bag_pack('networkInterfaces', properties.networkProfile.networkInterfaces),
      'hardwareProfile', bag_pack('vmSize', properties.hardwareProfile.vmSize)),
    type =~ 'microsoft.compute/disks',
      bag_pack('diskSizeGB', properties.diskSizeGB),
    type =~ 'microsoft.network/networkinterfaces',
      bag_pack('ipConfigurations', properties.ipConfigurations),
    type =~ 'microsoft.compute/snapshots',
      bag_pack('creationData', bag_pack('sourceResourceId', properties.creationData.sourceResourceId)),
    type =~ 'microsoft.insights/autoscalesettings',
      bag_pack('enabled', properties.enabled, 'targetResourceUri', properties.targetResourceUri),
    type in~ ('microsoft.dbforpostgresql/flexibleservers', 'microsoft.dbformysql/flexibleservers'),
      bag_pack('backup', bag_pack('backupRetentionDays', properties.backup.backupRetentionDays),
        'highAvailability', bag_pack('mode', properties.highAvailability.mode),
        'sourceServerResourceId', properties.sourceServerResourceId,
        'storage', bag_pack('storageSizeGB', properties.storage.storageSizeGB)),
    type =~ 'microsoft.containerservice/managedclusters',
      bag_pack('nodeResourceGroup', properties.nodeResourceGroup,
        'agentPoolProfiles', properties.agentPoolProfiles),
    type =~ 'microsoft.compute/virtualmachinescalesets',
      bag_pack('virtualMachineProfile', bag_pack('networkProfile',
        bag_pack('networkInterfaceConfigurations',
          properties.virtualMachineProfile.networkProfile.networkInterfaceConfigurations))),
    type =~ 'microsoft.cache/redis',
      bag_pack('sku', properties.sku,
        'shardCount', properties.shardCount,
        'replicasPerMaster', properties.replicasPerMaster,
        'replicasPerPrimary', properties.replicasPerPrimary,
        'zonalAllocationPolicy', properties.zonalAllocationPolicy,
        'redisConfiguration', bag_pack('rdb-backup-enabled', properties.redisConfiguration['rdb-backup-enabled'])),
    type =~ 'microsoft.cache/redisenterprise',
      bag_pack('highAvailability', properties.highAvailability,
        'redundancyMode', properties.redundancyMode),
    type =~ 'microsoft.documentdb/databaseaccounts',
      bag_pack('backupPolicy', bag_pack('type', properties.backupPolicy.type),
        'locations', properties.locations),
    type =~ 'microsoft.documentdb/mongoclusters',
      bag_pack('highAvailability', bag_pack('targetMode', properties.highAvailability.targetMode),
        'sharding', bag_pack('shardCount', properties.sharding.shardCount),
        'storage', bag_pack('sizeGb', properties.storage.sizeGb),
        'compute', bag_pack('tier', properties.compute.tier),
        'replicaParameters', bag_pack('sourceResourceId', properties.replicaParameters.sourceResourceId)),
    type =~ 'microsoft.network/loadbalancers',
      bag_pack('frontendIPConfigurations', properties.frontendIPConfigurations,
        'backendAddressPools', properties.backendAddressPools,
        'loadBalancingRules', properties.loadBalancingRules),
    type =~ 'microsoft.network/publicipaddresses',
      bag_pack('publicIPAddressVersion', properties.publicIPAddressVersion),
    type =~ 'microsoft.fileshares/fileshares',
      bag_pack('protocol', properties.protocol,
        'provisionedStorageGiB', properties.provisionedStorageGiB,
        'redundancy', properties.redundancy),
    type =~ 'microsoft.network/dnszones',
      bag_pack('zoneType', properties.zoneType),
    dynamic(null)))
| project id, name, type, kind, location, zones, sku, properties"
page=1
token=""
while :; do
  if [ -z "$token" ]; then
    az graph query --graph-query "$query" --subscriptions "$subscription" --first 1000 \
      --output json > "$out/graph-$page.json"
  else
    az graph query --graph-query "$query" --subscriptions "$subscription" --first 1000 \
      --skip-token "$token" --output json > "$out/graph-$page.json"
  fi
  token="$(jq -r '.skip_token // empty' "$out/graph-$page.json")"
  [ -n "$token" ] || break
  page=$((page + 1))
done

az servicebus namespace list --subscription "$subscription" \
  --query "[].[name, resourceGroup]" --output tsv |
  while read -r name group; do
    az servicebus queue list --subscription "$subscription" --namespace-name "$name" \
      --resource-group "$group" --query "[].{id: id, name: name, type: type}" --output json
    az servicebus topic list --subscription "$subscription" --namespace-name "$name" \
      --resource-group "$group" --query "[].{id: id, name: name, type: type}" --output json
    az servicebus topic list --subscription "$subscription" --namespace-name "$name" \
      --resource-group "$group" --query "[].name" --output tsv |
      while read -r topic; do
        az servicebus topic subscription list --subscription "$subscription" \
          --namespace-name "$name" --resource-group "$group" --topic-name "$topic" \
          --query "[].{id: id, name: name, type: type}" --output json
      done
  done > "$out/servicebus.json"

az storage account list --subscription "$subscription" \
  --query "[?kind=='StorageV2' || kind=='Storage'].id" --output tsv |
  while read -r id; do
    case "$id" in
      *[?#@%\\[:space:][:cntrl:]]*) echo "skipped an id that is no resource ID" >&2; continue ;;
      /subscriptions/*) ;;
      *) echo "skipped an id that is no resource ID" >&2; continue ;;
    esac
    az rest --method get \
      --url "https://management.azure.com${id}/queueServices/default/queues?api-version=2023-05-01" \
      --query "value[].{id: id, name: name, type: type}" --output json
  done > "$out/storage-queues.json"

az storage account list --subscription "$subscription" \
  --query "[].[name, resourceGroup]" --output tsv |
  while read -r name group; do
    az storage account blob-service-properties show --subscription "$subscription" \
      --account-name "$name" --resource-group "$group" \
      --query "{id: id, type: type, isVersioningEnabled: isVersioningEnabled}" --output json
  done > "$out/blob-services.json"

# The file shares of FileStorage accounts, the only ones with NFS shares, and their snapshots.
az storage account list --subscription "$subscription" \
  --query "[?kind=='FileStorage'].id" --output tsv |
  while read -r id; do
    case "$id" in
      *[?#@%\\[:space:][:cntrl:]]*) echo "skipped an id that is no resource ID" >&2; continue ;;
      /subscriptions/*) ;;
      *) echo "skipped an id that is no resource ID" >&2; continue ;;
    esac
    az rest --method get \
      --url "https://management.azure.com${id}/fileServices/default/shares?api-version=2023-05-01&\$expand=snapshots" \
      --query "value[].{id: id, name: name, type: type, properties: {enabledProtocols: properties.enabledProtocols, shareQuota: properties.shareQuota, snapshotTime: properties.snapshotTime}}" \
      --output json
  done > "$out/file-shares.json"

# The databases of every Azure Managed Redis (Redis Enterprise) cluster: clustering and persistence.
jq -r '.data[] | select(.type == "microsoft.cache/redisenterprise") | .id' "$out"/graph-*.json |
  while read -r id; do
    case "$id" in
      *[?#@%\\[:space:][:cntrl:]]*) echo "skipped an id that is no resource ID" >&2; continue ;;
      /subscriptions/*) ;;
      *) echo "skipped an id that is no resource ID" >&2; continue ;;
    esac
    az rest --method get --url "https://management.azure.com${id}/databases?api-version=2026-09-01" \
      --query "value[].{id: id, name: name, type: type, properties: {clusteringPolicy: properties.clusteringPolicy, persistence: properties.persistence}}" \
      --output json
  done > "$out/redis-databases.json"

# The vCPU and memory of every VM size, in each region with virtual machines, scale sets
# or HDInsight clusters.
jq -r '[.data[] | select(.type == "microsoft.compute/virtualmachines"
    or .type == "microsoft.compute/virtualmachinescalesets"
    or .type == "microsoft.hdinsight/clusters") | .location] | unique[]' "$out"/graph-*.json |
  while read -r location; do
    az vm list-sizes --subscription "$subscription" --location "$location" --output json
  done > "$out/vm-sizes.json"

# Whether each public DNS zone is signed with DNSSEC: its provisioning state alone, never its keys.
# An unsigned zone answers "(NotFound) DNSSEC is not enabled for DNS zone ...": that error is expected,
# as is the warning that the dnssec-config command group is experimental.
jq -r '.data[] | select(.type == "microsoft.network/dnszones"
    and ((.properties.zoneType // "Public") | ascii_downcase) != "private")
  | [(.id | split("/")[4]), .name] | @tsv' "$out"/graph-*.json |
  while read -r rg zone; do
    az network dns dnssec-config show --subscription "$subscription" \
      --resource-group="$rg" --zone-name="$zone" \
      --query "{id: id, type: type, provisioningState: provisioningState || properties.provisioningState}" \
      --output json || :
  done > "$out/dns-dnssec.json"
```

Expected errors on stderr: a Basic tier Service Bus namespace has no topics, and its `topic list`
fails; an unsigned DNS zone has no DNSSEC configuration, so its call prints `(NotFound) DNSSEC is not
enabled for DNS zone ...` and writes nothing, and `|| :` lets the loop go on and end with status 0
whatever the last zone is (a shell running with `set -e` would stop there otherwise); and the CLI warns
that the `dnssec-config` command group is experimental. Any other error in the DNSSEC loop (such as
`AuthorizationFailed`, throttling or a network error) means that zone's signed state was not read, as
`|| :` hides every failure: run the loop again, or add `dnssec` to that zone by hand. A `skipped an id
that is no resource ID` line means a loop met an ID it would not put into a URL.

An account with more queues or shares, or a Redis Enterprise cluster with more databases, than one
response returns adds a `nextLink` to the response; run that call without `--query` and fetch the
`nextLink` URL with `az rest --method get --url` as well. An HDInsight cluster without a role named
`workernode` drops out of the listing; add it by hand. What the query and each loop keep:
[What the Azure calls keep](inventory-sources.md#what-the-azure-calls-keep).

### Build the Azure inventory

```bash
jq -n -f docs/guide/inventory/azure.jq inventories/azure/*.json > inventories/azure.inventory.json
```

Review `inventories/azure.inventory.json`, then delete the raw output: `rm -r inventories/azure`.

## Set what the programs cannot read

No read-only call says what a resource is for, and some sizes and settings no call gives. Add them to
the inventory yourself, with an editor or `jq` ([The inventory format](inventory-format.md#fields) has
each field):

- **`workload`**, **`relations`**, **`monthlyCost`** (from your own bill or cost export) and
  **`usage.hoursPerMonth`** (for a resource that does not run all month, such as a server stopped at
  night; only compute, Kubernetes, database, cache, search and Kafka resources take it, and any other
  category is refused).
- **Sizes the calls do not give**, where you want an estimate: each source's *Not filled in* list in
  [Inventory sources](inventory-sources.md) names them, such as an RDS instance's vCPU and memory (its
  instance class), an ElastiCache cache's memory per node (its node type), a DocumentDB cluster's vCPU
  and memory per instance, a Cloud SQL instance's unless its tier is `db-custom-*`, an Auto Scaling
  group's instance count, and a container registry's stored GiB of images. Set the `count` of a
  high-availability database (Multi-AZ, `REGIONAL`, `ZoneRedundant` or `SameZone`) only after checking
  whether the target's plan already includes the standby ([Sizes](inventory-format.md#sizes)).
- **Categories the programs leave `unclassified`.** Change an Azure Event Hubs namespace's category to
  `messaging.kafka` by hand only when it is a Standard, Premium or Dedicated namespace and every client
  of the namespace uses its Kafka endpoint; set a search service on Azure that speaks the
  OpenSearch REST API to `search.opensearch` (Azure AI Search is none). Change an AWS Auto Scaling group of bare-metal instances to `compute.baremetal`.
- **Capabilities the programs cannot see**: the *Notes on the capabilities* of each source in
  [Inventory sources](inventory-sources.md) say when to add or remove one, such as `node-high-availability`
  on a load balancer, or the high availability of a search or Kafka cluster whose indexes or topics are
  not replicated.

For example, with `jq`:

```bash
jq '(.resources[] | select(.id == "shop-db")) += {workload: "shop",
      monthlyCost: {amount: 383.25, currency: "USD"}}' \
  inventories/aws.inventory.json > inventories/aws.edited.inventory.json
```

The [samples](../../examples/) show every field in use.

## Trim what you do not want assessed

The full listings include supporting resources, such as networks, network interfaces, security
groups and IAM roles, and each becomes an `unclassified` blocker. To drop the unclassified resources
of a type, filter the inventory with `jq`; for example, every Azure networking resource:

```bash
jq 'del(.resources[] | select(.category == "unclassified" and (.rawType | startswith("Microsoft.Network/"))))' \
  inventories/azure.inventory.json > inventories/azure-trimmed.inventory.json
```

Edit the file by hand as well: it is plain JSON. Leave out only what really has nothing to move.

## Keep it private

The collected directory is the providers' raw output, with full ARNs and resource IDs, and the inventory
names your resources and domains ([What an inventory reveals](how-it-works.md#what-an-inventory-reveals)):

- Share only the reviewed inventory file, never the collected directory.
- Rename a DNS zone in the inventory if its domain should not leave your organisation: a zone's ID is
  its name, which is or often spells the domain.
- Delete the collected directory right after the build (`rm -r inventories/<source>`).
- Keep short IDs. Do not replace them with ARNs, full GCP resource names or Azure resource IDs, which
  carry the account, project or subscription ID.
- Review the file before you share it, and rename anything that should not leave your organisation.
- `shift2eu assess` runs offline: it reads the file and writes a report, and sends nothing anywhere.
- Never commit an inventory or the raw CLI output from a real account to a repository. In a clone of
  this one, `inventories/` and `*.inventory.json` are git-ignored; its fixtures are sanitised by rule.

## Validate the result

Assess the inventory against every target:

```bash
shift2eu assess --inventory inventories/aws.inventory.json --target all
```

`assess` refuses a file it cannot read exactly, with exit code 1 and one line that names the file
and the field by its path, for example:

```text
shift2eu: load inventory: inventory file "inventories/aws.inventory.json": not a valid inventory document: unknown key "regoin" at "resources[0].regoin", line 1, column 82
shift2eu: load inventory: inventory file "inventories/aws.inventory.json": resource "i-0123456789abcdef0": unknown taxonomy category "compute.mv"
shift2eu: load inventory: inventory file "inventories/aws.inventory.json": resources[1]: duplicate resource ID "a"
shift2eu: load inventory: inventory file "inventories/aws.inventory.json": "resources[3].relations[0].target": relation target is no resource of the inventory: "shop-web-9"
```

Fix the field it names. After a hand edit, check the category and capability names against
[The inventory format](inventory-format.md), and that every relation's `target` is the `id` of another
resource in the file. A file over the reader's [limits](inventory-format.md#limits) is refused too:
split a larger estate into several inventories, by region or project. [The report](report.md) says how
to read the result.
