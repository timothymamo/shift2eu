//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/internal/testutil"
)

// This file pins the jq programs docs/guide/inventory.md documents (issue #178):
// each program turns the recorded output of the guide's read-only CLI calls into
// a schema version 2 inventory the binary accepts, with the `size` of every
// resource a recorded call gives it (PRD #190, docs/adr/0025). The programs are
// part of what the guide promises, so they are run as the guide runs them,
// against the recorded fixtures, not just read.

const (
	// inventoryGuideDir holds the recorded, sanitised CLI output of the guide,
	// one directory per source.
	inventoryGuideDir = "testdata/inventory-guide"
	// jqProgramDir holds the programs the guide runs.
	jqProgramDir = "../../docs/guide/inventory"
	// inventoryGuideGoldenDir holds the inventories the programs write. It is a
	// directory of its own because the gcp and azure programs read every
	// <source>/*.json file: a golden beside them would be an input too.
	inventoryGuideGoldenDir = "inventory-guide/golden"
	// schemaVersion is the version the programs write: version 2 adds the size
	// (docs/adr/0025), which the guide's programs fill from the recorded calls.
	schemaVersion = 2
)

// inventoryGuideCase is one source the guide covers: the recorded CLI output its
// program reads, and the inventory the program writes for it.
type inventoryGuideCase struct {
	// source is the inventory's source and the program's name without .jq.
	source string
	// pattern is the glob, relative to this package, of the recorded CLI output.
	// The AWS calls are per region, so its pattern has one more level.
	pattern string
	// golden is the inventory the program writes for the recorded output. It is
	// named .golden rather than .json because .gitignore excludes
	// *.inventory.json: a real inventory describes someone's infrastructure,
	// while this one is a sanitised fixture and has to be committed.
	golden string
	// bareMetal are the recorded bare-metal servers of this source: the
	// resources the program has to classify compute.baremetal, never compute.vm
	// (ADR 0023). One source spells it in more than one way, so a source may
	// record several.
	bareMetal []bareMetalServer
	// present are resources the inventory has to hold, by ID, with this category
	// and rawType.
	present []resourceFact
	// sized are the sizes the inventory has to give, by ID: the numbers the
	// recorded read-only calls give to a resource, which the program fills its
	// `size` from (PRD #190).
	sized []sizeFact
	// unsized are resources the inventory has to give no size at all, by ID: a
	// recorded call gives the resource a number that is not its size, and the
	// program has to write none rather than that number.
	unsized []string
	// absent are resource IDs the program has to leave out altogether: another
	// recorded resource stands for them, or they are no infrastructure to move (an
	// instance AWS terminated, a domain AWS is deleting).
	absent []string
	// absentRawTypes are raw types no resource of this source may carry.
	absentRawTypes []string
}

// bareMetalServer is one bare-metal server a source's recorded output holds.
// Every provider spells it differently, so the case names the ID and the raw
// type the guide's program writes for it.
type bareMetalServer struct {
	// id is the short ID the program writes for the server.
	id string
	// rawType is the source's own type for it.
	rawType string
}

// resourceFact is what the inventory has to say about one resource, by ID. The
// assertions on a resourceFact are separate from the golden file on purpose: a
// careless -update rewrites the golden alone, so it must not be able to accept
// a mapping away.
type resourceFact struct {
	id       string
	rawType  string
	category string
	// region is the region the inventory has to give the resource; "" does not
	// check it. A recorded call names a resource's region in more than one way
	// (an ARN, an availability zone, or the instances a cluster is made of), so
	// the sources whose calls disagree pin it here rather than in the golden
	// file, which a careless -update could accept away.
	region string
	// noRegion says the inventory has to give the resource no region at all: a
	// global resource is served from nowhere the user picks, so a region on it
	// would claim the move keeps the resource where it is (PRD #581). A golden
	// file would show the absence too, but an -update could accept one away.
	noRegion bool
	// capabilities is the exact capability set the inventory has to give the
	// resource, sorted or not. A nil slice does not check it; an empty, non-nil
	// slice says the resource has none, so a capability the program over-claims
	// fails as well as one it loses.
	capabilities []string
}

// sizeFact is the size the inventory has to give one resource, by ID. A zero
// field is not checked, so a source pins only the numbers its recorded calls
// give it; no* pins a field the recorded calls do not give, so a size written
// from a number that is not the resource's fails too.
type sizeFact struct {
	// id is the resource's ID in the inventory, short IDs only.
	id string
	// vcpus and memoryGiB are per instance, node or server: the numbers an
	// instance type, a machine type or a VM size records.
	vcpus     float64
	memoryGiB float64
	// storageGiB is the GiB of a volume, a disk or a database.
	storageGiB float64
	// count is the number of instances, nodes or volumes.
	count int
	// noVCPUs, noMemoryGiB and noStorageGiB say the resource gives no vcpus, no
	// memoryGiB and no storageGiB: a Cloud SQL tier other than
	// db-custom-<vcpu>-<memory MiB> names no size the other calls report, so a
	// number taken from it would be a guess, and a DocumentDB cluster's
	// AllocatedStorage describes the volume of nothing.
	noVCPUs      bool
	noMemoryGiB  bool
	noStorageGiB bool
	// noCount says the resource gives no count: a database instance of high
	// availability gets none, because what its standby adds to the count
	// depends on how the target prices high availability, and the guide fills
	// count for a single-node instance only.
	noCount bool
}

// inventoryGuides returns the sources the guide covers. A source added to the
// guide gets a row here, its fixtures and a golden file.
func inventoryGuides() []inventoryGuideCase {
	return []inventoryGuideCase{
		{
			source:  "aws",
			pattern: inventoryGuideDir + "/aws/*/*.json",
			golden:  "aws.inventory.golden",
			bareMetal: []bareMetalServer{
				// An instance type ending in .metal is a dedicated physical
				// server, and so is a metal type with a size suffix.
				{id: "i-0123456789abcdef6", rawType: "AWS::EC2::Instance"},
				{id: "i-0123456789abcdef7", rawType: "AWS::EC2::Instance"},
			},
			present: []resourceFact{
				// An Aurora cluster is covered by its instances, which
				// rds describe-db-instances lists.
				{id: "shop-aurora-1", rawType: "AWS::RDS::DBInstance", category: "database.postgresql"},
				// So is an RDS Multi-AZ DB cluster: its instances are resources
				// of their own, classified by their engine.
				{id: "shop-db-cluster-writer", rawType: "AWS::RDS::DBInstance", category: "database.postgresql"},
				// A volume that outlives its node is a persistent volume and
				// stays: only the node's own root volume is left out.
				{id: "vol-0123456789abcdef6", rawType: "AWS::EC2::Volume", category: "storage.block"},
				// No target runs MariaDB: an instance of it carries no
				// capability, whatever its settings say.
				{
					id: "shop-reports-mariadb", rawType: "AWS::RDS::DBInstance", category: "unclassified",
					capabilities: []string{},
				},
				// A replication group is one cache, its member clusters are
				// not: the group stands for them. Failover with a replica in
				// every shard is node high availability and Multi-AZ is zone
				// high availability, while failover alone is not (a cluster-mode
				// group must enable it with no replica at all); cluster mode is
				// sharding; the effective encryption state is
				// StorageEncryptionType, not the at-rest flag; the count is the
				// group's member clusters, its nodes. Both shards list a primary
				// and a replica in their NodeGroupMembers, so the loss of either
				// shard's primary is survived.
				{
					id: "shop-orders-redis", rawType: "AWS::ElastiCache::ReplicationGroup", category: "cache.redis",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"},
				},
				// One shard of this cluster-mode group lists a primary only: losing
				// that shard's node breaks the cache, so failover on and more
				// member clusters than shards is not node high availability. Only
				// cluster mode is left: MultiAZ is off, there is no snapshot and
				// StorageEncryptionType is none.
				{
					id: "shop-search-redis", rawType: "AWS::ElastiCache::ReplicationGroup", category: "cache.redis",
					region:       "eu-central-1",
					capabilities: []string{"sharding"},
				},
				// A non-cluster-mode group with a replica in its one shard has node
				// high availability, but no sharding, no snapshot and no zone high
				// availability: MultiAZ is off. StorageEncryptionType is null here,
				// so the at-rest flag is what says the cache encrypts.
				{
					id: "shop-cart-redis", rawType: "AWS::ElastiCache::ReplicationGroup", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability"},
				},
				// Failover on with no replica to promote keeps serving through
				// no node loss, so only cluster mode is left.
				{
					id: "shop-sessions-valkey", rawType: "AWS::ElastiCache::ReplicationGroup", category: "cache.redis",
					capabilities: []string{"sharding"},
				},
				// A cache cluster outside a group is a resource of its own, one
				// node, with neither failover nor sharding nor a snapshot. It
				// encrypts at rest: a standalone cluster has no
				// StorageEncryptionType, so its AtRestEncryptionEnabled is the
				// effective state.
				{
					id: "shop-analytics-redis", rawType: "AWS::ElastiCache::CacheCluster", category: "cache.redis",
					capabilities: []string{"encryption-at-rest"},
				},
				// The same standalone cluster unencrypted, and with no snapshot: the
				// other branch of the at-rest rule, where the flag is false and the
				// cluster carries no capability at all.
				{
					id: "shop-preview-redis", rawType: "AWS::ElastiCache::CacheCluster", category: "cache.redis",
					capabilities: []string{},
				},
				// Memcached is not the Redis protocol, so no target runs it. Its
				// NumCacheNodes is the nodes of a cache no category takes, not a
				// size: the program writes none.
				{
					id: "shop-reports-memcached", rawType: "AWS::ElastiCache::CacheCluster", category: "unclassified",
					capabilities: []string{},
				},
				// ElastiCache Serverless always replicates over three zones,
				// always encrypts and runs cluster mode only, so those four hold
				// always; snapshots follow the retention.
				{
					id: "shop-edge-valkey", rawType: "AWS::ElastiCache::ServerlessCache", category: "cache.redis",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"},
				},
				{
					id: "shop-edge-memcached", rawType: "AWS::ElastiCache::ServerlessCache", category: "unclassified",
					capabilities: []string{},
				},
				// A DocumentDB cluster is one document database, not one
				// resource per instance: every target sells MongoDB as a replica
				// set, so per instance the cluster would be counted three times.
				{
					id: "shop-docs", rawType: "AWS::DocDB::DBCluster", category: "database.mongodb",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "point-in-time-restore", "read-replicas", "zone-high-availability"},
				},
				// The cluster settings are per instance in the only call the guide
				// makes, so a capability holds only when every instance reports it:
				// one instance without backups or encryption loses both for the
				// cluster, and two instances in one zone are no zone high
				// availability. Two instances still replicate and survive a node.
				{
					id: "shop-docs-dev", rawType: "AWS::DocDB::DBCluster", category: "database.mongodb",
					capabilities: []string{"node-high-availability", "read-replicas"},
				},
				// An ALB whose target group is IPv6 reaches clients and backends
				// over IPv6; two zones are zone high availability. Issue #707 leaves
				// node high availability off every AWS load balancer: no page in its
				// scope says the ALB or the NLB is highly available by design, so
				// neither is claimed to keep serving through the loss of a node.
				{
					id: "shop-alb", rawType: "AWS::ElasticLoadBalancingV2::LoadBalancer", category: "network.loadbalancer",
					region:       "eu-central-1",
					capabilities: []string{"ipv6", "zone-high-availability"},
				},
				// A Gateway Load Balancer inspects traffic for appliances through
				// a gateway endpoint: no target sells one, so it carries no
				// capability, whatever its zones and listeners say.
				{
					id: "shop-inspection-gwlb", rawType: "AWS::ElasticLoadBalancingV2::LoadBalancer", category: "unclassified",
					capabilities: []string{},
				},
				// A dualstack NLB whose only target group is IPv4 is not reached
				// over IPv6 at both ends; its UDP listener is the udp capability.
				{
					id: "shop-nlb", rawType: "AWS::ElasticLoadBalancingV2::LoadBalancer", category: "network.loadbalancer",
					capabilities: []string{"udp", "zone-high-availability"},
				},
				// QUIC runs over UDP, so a TCP_QUIC listener carries UDP too: the
				// NLB is only one zone and IPv4, so udp is all it has.
				{
					id: "shop-quic-nlb", rawType: "AWS::ElasticLoadBalancingV2::LoadBalancer", category: "network.loadbalancer",
					capabilities: []string{"udp"},
				},
				// The same NLB with a TCP listener instead: TCP is not UDP, so a
				// TCP-only listener gives no udp, whatever else the load balancer is.
				{
					id: "shop-tcp-nlb", rawType: "AWS::ElasticLoadBalancingV2::LoadBalancer", category: "network.loadbalancer",
					capabilities: []string{},
				},
				// A Classic Load Balancer is a load balancer as well, with no
				// IPv6 address type and no UDP listener to read. It has no ARN, so
				// its region comes from its zones. Issue #707 cites no page for any
				// AWS load balancer, this legacy product least of all, so it keeps
				// zone high availability alone.
				{
					id: "shop-classic", rawType: "AWS::ElasticLoadBalancing::LoadBalancer", category: "network.loadbalancer",
					region:       "eu-central-1",
					capabilities: []string{"zone-high-availability"},
				},
				// An SNS topic is a topic, never a queue: its dead-letter queue
				// is per subscription, which no topic attribute says.
				{
					id: "shop-alerts", rawType: "AWS::SNS::Topic", category: "messaging.topic",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest"},
				},
				{
					id: "shop-events", rawType: "AWS::SNS::Topic", category: "messaging.topic",
					capabilities: []string{},
				},
				// A Regional EFS file system stores data across zones; a One
				// Zone one stays in a single zone.
				{
					id: "fs-shop-regional", rawType: "AWS::EFS::FileSystem", category: "storage.file",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "zone-high-availability"},
				},
				{
					id: "fs-shop-onezone", rawType: "AWS::EFS::FileSystem", category: "storage.file",
					capabilities: []string{},
				},
				// App Runner and ECR are in AWS Config alone: App Runner's
				// category carries no capability, and ECR always encrypts.
				{
					id: "shop-api", rawType: "AWS::AppRunner::Service", category: "serverless.container",
					capabilities: []string{},
				},
				{
					id: "shop-images", rawType: "AWS::ECR::Repository", category: "registry.container",
					capabilities: []string{"encryption-at-rest"},
				},
				// A public gallery is not a private registry a workload pulls
				// from, and no category covers it: it keeps its type and no
				// capability, unlike the private repository beside it.
				{
					id: "shop-public-gallery", rawType: "AWS::ECR::PublicRepository", category: "unclassified",
					capabilities: []string{},
				},
				// No target runs a key-value table.
				{
					id: "shop-carts", rawType: "AWS::DynamoDB::Table", category: "unclassified",
					capabilities: []string{},
				},
				// An OpenSearch Service domain on OpenSearch 2.x: three data nodes,
				// zone awareness, EBS storage and encryption at rest. OpenSearch
				// Service takes automated snapshots of every domain, so snapshots
				// holds whatever the settings say (PRD #571). Its region is the
				// region of its ARN, as every other AWS resource's is.
				{
					id: "shop-search", rawType: "AWS::OpenSearchService::Domain", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "snapshots", "zone-high-availability"},
				},
				// OpenSearch is a fork of Elasticsearch 7.10.2 and keeps its REST
				// API, so a domain on Elasticsearch_7.* is search.opensearch too.
				// One node in one zone, unencrypted, keeps only the snapshots every
				// domain takes.
				{
					id: "shop-logs", rawType: "AWS::OpenSearchService::Domain", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"snapshots"},
				},
				// An OpenSearch-optimized instance type (or1, or2, om2, oi2) has no EC2
				// twin, so ec2 describe-instance-types sizes no such domain: it keeps
				// the count and the EBS volume its own call gives it and no vcpus or
				// memoryGiB (review finding S2).
				{
					id: "shop-metrics", rawType: "AWS::OpenSearchService::Domain", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "snapshots", "zone-high-availability"},
				},
				// A domain on instance storage (EBSEnabled false) has no EBS volume per
				// data node, so it gets no storageGiB: the VolumeSize recorded beside
				// the flag describes nothing (review finding S2).
				{
					id: "shop-cold-logs", rawType: "AWS::OpenSearchService::Domain", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "snapshots"},
				},
				// 7.0 removed mapping types, so a client written against the 6.x API
				// needs a change before it runs on OpenSearch: a domain before 7.0
				// stays unclassified, with its own rawType and no capability (PRD
				// #571, *What counts, and what does not*).
				{
					id: "shop-legacy-search", rawType: "AWS::OpenSearchService::Domain", category: "unclassified",
					region:       "eu-central-1",
					capabilities: []string{},
				},
				// Two domains of the same name in two regions are two resources, not
				// one: each is named after the ARN's region, and the two differ by
				// nothing else in the recorded output. Without the region the program
				// would list one of them twice, or once, and a workload of either
				// region would be assessed against the other's domain (PRD #571).
				{
					id: "shop-mirror (AWS::OpenSearchService::Domain, eu-central-1)", rawType: "AWS::OpenSearchService::Domain",
					category:     "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "snapshots", "zone-high-availability"},
				},
				{
					id: "shop-mirror (AWS::OpenSearchService::Domain, eu-west-1)", rawType: "AWS::OpenSearchService::Domain",
					category:     "search.opensearch",
					region:       "eu-west-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "snapshots", "zone-high-availability"},
				},
				// An OpenSearch Serverless collection speaks the OpenSearch API. A
				// collection always encrypts, and standby replicas are the node and
				// zone high availability of a collection with no node the guide can
				// read. Serverless takes a snapshot every hour and the snapshot is
				// restorable, so every collection has snapshots too (PRD #571).
				{
					id: "shop-vectors", rawType: "AWS::OpenSearchServerless::Collection", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "snapshots", "zone-high-availability"},
				},
				{
					id: "shop-thumbnails", rawType: "AWS::OpenSearchServerless::Collection", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "snapshots"},
				},
				// A collection the second page of list-collections names is a resource
				// like any other: the call has no CLI paginator, so the guide's loop
				// writes either page to the collections file and batch-get-collection
				// describes what both listed (review finding B1).
				{
					id: "shop-archive", rawType: "AWS::OpenSearchServerless::Collection", category: "search.opensearch",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "snapshots"},
				},
				// A provisioned MSK cluster is Apache Kafka: three brokers in three
				// client subnets (one subnet per zone), encrypted at rest. Kafka has
				// no snapshot the capability means, so it carries none. Its region is
				// the region of its ARN.
				{
					id: "shop-events-kafka", rawType: "AWS::MSK::Cluster", category: "messaging.kafka",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				// An MSK Serverless cluster speaks the Kafka protocol with no broker
				// the guide can size; it always replicates across zones and always
				// encrypts.
				{
					id: "shop-events-kafka-serverless", rawType: "AWS::MSK::ServerlessCluster", category: "messaging.kafka",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				// An MSK Express cluster's brokers (express.m7g.large) have no EC2 twin
				// and no EBS volume, which MSK manages itself: the cluster keeps the
				// count of its brokers and none of vcpus, memoryGiB or storageGiB
				// (review finding S2).
				{
					id: "shop-streams-kafka", rawType: "AWS::MSK::Cluster", category: "messaging.kafka",
					region:       "eu-central-1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				// A Kafka Connect connector is an integration runtime, not a cluster
				// (PRD #571, *Left out*).
				{
					id: "shop-events-connect", rawType: "AWS::KafkaConnect::Connector", category: "unclassified",
					capabilities: []string{},
				},
				// Route 53 public hosted zones are public authoritative DNS zones:
				// one resource per zone, network.dns, with no region, since Route 53
				// serves a zone from its own name servers, not from a region the user
				// picks (PRD #581, milestone 2). A zone whose name no other zone of
				// the account has keeps that name as its ID, which the AWS Config row
				// of the same zone gave it before this milestone: the report's
				// resource keeps its ID when it gains its category.
				//
				// A public and a private zone of the same name, the usual
				// split-horizon setup, would collide: Route 53 lets both exist, one
				// answering the internet and one the VPCs it is attached to. So two
				// zones of one name get their own zone ID appended, as two resources
				// of another name get their type and region, and neither keeps the
				// bare name: shop.example.com. (Z0123456789ABCDEFGHIJ) answers the
				// internet and shop.example.com. (Z0000000000000000PRIV) the VPCs
				// (PRD #581, the ID of a zone).
				{
					id: "shop.example.com. (Z0123456789ABCDEFGHIJ)", rawType: "AWS::Route53::HostedZone", category: "network.dns",
					noRegion: true, capabilities: []string{},
				},
				// A zone Route 53 signs with DNSSEC: ServeSignature is SIGNING. It has
				// no routed record set, so it carries dnssec alone.
				{
					id: "example.com.", rawType: "AWS::Route53::HostedZone", category: "network.dns",
					noRegion: true, capabilities: []string{"dnssec"},
				},
				// A zone whose routed record sets (weighted, failover, geolocation,
				// multivalue answer or health-checked) number above 0 answers by
				// client or by health, which is dns-routing. It is not signed, so it
				// carries dns-routing alone.
				{
					id: "shop-api.example.com.", rawType: "AWS::Route53::HostedZone", category: "network.dns",
					noRegion: true, capabilities: []string{"dns-routing"},
				},
				// A public zone the per-zone calls gave no answer for is a zone all the
				// same: list-hosted-zones lists it, so it reaches the inventory as
				// network.dns, with no region and no capability, rather than
				// disappearing because the calls that say whether it is signed and
				// routes by client or health failed for it (review finding S2).
				{
					id: "blog.example.com.", rawType: "AWS::Route53::HostedZone", category: "network.dns",
					noRegion: true, capabilities: []string{},
				},
				// A private zone answers only inside the VPCs it is attached to and
				// moves with the network design, so it stays unclassified with its
				// rawType (PRD #581, *What does not, and why*). It is written from
				// list-hosted-zones, which lists private zones too, as its Config row
				// is dropped with the public zones'.
				{
					id: "internal.example.com.", rawType: "AWS::Route53::HostedZone", category: "unclassified",
					capabilities: []string{},
				},
				// The private half of the split-horizon pair above: the same name as a
				// public zone, told apart by its zone ID, and unclassified as every
				// private zone is.
				{
					id: "shop.example.com. (Z0000000000000000PRIV)", rawType: "AWS::Route53::HostedZone", category: "unclassified",
					capabilities: []string{},
				},
				// A health check and a Resolver endpoint are no zone: the first is what
				// a record set's routing depends on, the second is resolution inside a
				// network, and no target sells either (PRD #581, *What does not, and
				// why*). Both stay unclassified, as AWS Config records them.
				{
					id: "shop-api-health", rawType: "AWS::Route53::HealthCheck", category: "unclassified",
					noRegion: true, capabilities: []string{},
				},
				{
					id: "rslvr-in-0123456789abcdef0", rawType: "AWS::Route53Resolver::ResolverEndpoint",
					category: "unclassified", region: "eu-central-1", capabilities: []string{},
				},
			},
			// The storage of an Aurora instance belongs to its cluster, so
			// rds describe-db-instances gives every Aurora instance
			// AllocatedStorage 1 (and, in one fixture, a stale 100): neither is
			// the instance's size. An RDS Multi-AZ DB cluster's instances get
			// none either, for the same reason, and so does an engine the
			// program cannot classify.
			unsized: []string{
				"shop-aurora-1",
				"shop-aurora-2",
				"shop-db-cluster-writer",
				"shop-reports-mariadb",
				// ElastiCache Serverless names no node type and no memory: its
				// DataStorage limit is not a size.
				"shop-edge-valkey",
				"shop-edge-memcached",
				// The NumCacheNodes of a Memcached cluster is the nodes of a cache
				// the program cannot classify, not a size.
				"shop-reports-memcached",
				// A domain before 7.0 stays unclassified, as an instance of an
				// engine no category serves: the numbers of describe-domains are the
				// settings of a domain no target serves, not its size.
				"shop-legacy-search",
				// An OpenSearch Serverless collection and an MSK Serverless cluster
				// name no node and no broker: they are billed by usage (OCUs,
				// partitions and throughput), and a plan-priced category has no
				// usage path (PRD #571, decided question 3).
				"shop-vectors",
				"shop-thumbnails",
				"shop-archive",
				"shop-events-kafka-serverless",
				// A Kafka Connect connector is no cluster, so no call sizes it.
				"shop-events-connect",
				// network.dns takes no size field: a zone is billed by the zone, not
				// by a node or a GiB, and no recorded call gives one (PRD #581).
				"shop.example.com. (Z0123456789ABCDEFGHIJ)",
				"example.com.",
				"shop-api.example.com.",
				"blog.example.com.",
			},
			sized: []sizeFact{
				// An m5.large is 2 vCPU and 8 GiB, from ec2 describe-instance-types.
				{id: "i-0123456789abcdef0", vcpus: 2, memoryGiB: 8},
				// An m5.metal is 96 vCPU and 384 GiB, from the same call.
				{id: "i-0123456789abcdef6", vcpus: 96, memoryGiB: 384},
				// The GiB of an EBS volume, from ec2 describe-volumes.
				{id: "vol-0123456789abcdef6", storageGiB: 100},
				// The AllocatedStorage of an RDS instance, with the one instance a
				// single-node instance is. A Multi-AZ instance gets no count: what
				// its standby adds depends on how the target prices high
				// availability, so the program writes none.
				{id: "shop-db", storageGiB: 50, noCount: true},
				{id: "shop-db-replica", storageGiB: 50, count: 1},
				{id: "shop-legacy-mysql", storageGiB: 20, count: 1},
				// The nodes a managed node group wants, from eks describe-nodegroup.
				{id: "shop-eks (AWS::EKS::Cluster, eu-central-1)", count: 3},
				// The nodes of a cache: a replication group's member clusters,
				// both shards of shop-orders-redis included (1 primary and 1
				// replica each), and a standalone cluster's NumCacheNodes. No
				// recorded call gives a node's memory, so the guide has the user
				// add memoryGiB by hand.
				{id: "shop-orders-redis", count: 4, noMemoryGiB: true},
				{id: "shop-search-redis", count: 3, noMemoryGiB: true},
				{id: "shop-sessions-valkey", count: 1, noMemoryGiB: true},
				{id: "shop-cart-redis", count: 2, noMemoryGiB: true},
				{id: "shop-analytics-redis", count: 1, noMemoryGiB: true},
				{id: "shop-preview-redis", count: 1, noMemoryGiB: true},
				// A DocumentDB cluster's instances are its nodes. Its
				// AllocatedStorage describes nothing: the storage is the
				// cluster's volume, so the cluster gets no storageGiB.
				{id: "shop-docs", count: 3, noStorageGiB: true},
				{id: "shop-docs-dev", count: 2, noStorageGiB: true},
				// The metered size of an EFS file system, in GiB: 5 GiB for the
				// Regional one and 1 GiB for the One Zone one.
				{id: "fs-shop-regional", storageGiB: 5},
				{id: "fs-shop-onezone", storageGiB: 1},
				// A search domain's data nodes: AWS names an instance type, not a
				// size, so the guide asks ec2 describe-instance-types for the EC2
				// type the search type is built on (r6g.large.search -> r6g.large,
				// 2 vCPU and 16 GiB), and takes count and storage per node from
				// describe-domains (InstanceCount, EBSOptions.VolumeSize).
				{id: "shop-search", vcpus: 2, memoryGiB: 16, storageGiB: 100, count: 3},
				{id: "shop-logs", vcpus: 2, memoryGiB: 16, storageGiB: 50, count: 1},
				// The two domains of one name are sized alike, and the eu-west-1 one is
				// sized from the type ec2 describe-instance-types recorded in
				// eu-central-1: the program reads the instance types of every recorded
				// region as one lookup, so a type no region of its own recorded still
				// sizes the domain (review finding N3).
				{
					id:    "shop-mirror (AWS::OpenSearchService::Domain, eu-central-1)",
					vcpus: 2, memoryGiB: 16, storageGiB: 50, count: 2,
				},
				{
					id:    "shop-mirror (AWS::OpenSearchService::Domain, eu-west-1)",
					vcpus: 2, memoryGiB: 16, storageGiB: 50, count: 2,
				},
				// An OpenSearch-optimized type has no EC2 twin to look up: the domain's
				// count and per-node volume are its size, and vcpus and memoryGiB stay
				// out rather than being guessed (review finding S2).
				{id: "shop-metrics", storageGiB: 100, count: 2, noVCPUs: true, noMemoryGiB: true},
				// A domain on instance storage keeps its data nodes and their type, and
				// gets no storageGiB although EBSOptions.VolumeSize is recorded: the
				// volume is the one the instance type has, which no call gives
				// (review finding S2).
				{id: "shop-cold-logs", vcpus: 2, memoryGiB: 16, count: 1, noStorageGiB: true},
				// A provisioned MSK cluster's brokers: kafka.m5.large is the EC2
				// type m5.large (2 vCPU and 8 GiB), NumberOfBrokerNodes brokers and
				// the per-broker EBS volume.
				{id: "shop-events-kafka", vcpus: 2, memoryGiB: 8, storageGiB: 100, count: 3},
				// An Express cluster's brokers are express.m7g.large: no EC2 type of
				// that name and no volume of its own, so the cluster's count of brokers
				// is its whole size (review finding S2).
				{
					id:    "shop-streams-kafka",
					count: 3, noVCPUs: true, noMemoryGiB: true, noStorageGiB: true,
				},
			},
			// The EKS nodes, the Auto Scaling groups that run them and their
			// root volumes, and the root volume of an Auto Scaling group's
			// instance: the group stands for its instances.
			absent: []string{
				"i-0123456789abcdef4",
				"i-0123456789abcdef5",
				"vol-0123456789abcdef2",
				"vol-0123456789abcdef4",
				"vol-0123456789abcdef5",
				"eks-shop-eks-default-00000000-0000-0000-0000-000000000000",
				"shop-eks-self-managed",
				// A replication group's member clusters: the group stands for
				// them, as it does for the nodes they run.
				"shop-orders-redis-001",
				"shop-orders-redis-002",
				"shop-orders-redis-003",
				"shop-orders-redis-004",
				"shop-search-redis-001",
				"shop-search-redis-002",
				"shop-search-redis-003",
				"shop-sessions-valkey-001",
				"shop-cart-redis-001",
				"shop-cart-redis-002",
				// A DocumentDB cluster's member instances: the cluster stands
				// for them.
				"shop-docs-1",
				"shop-docs-2",
				"shop-docs-3",
				"shop-docs-dev-1",
				"shop-docs-dev-2",
				// A load balancer a Kubernetes cluster created: it goes with
				// the cluster, as its nodes do.
				"k8s-shop-ingress",
				// The AWS Config row of the MSK cluster is no second resource: the
				// kafka list-clusters-v2 call lists the cluster, and the program drops
				// the Config row by the type, region and either name or ID the two
				// share. This row names no resource, so only the ID can drop it: it is
				// the cluster's ARN, whose last segment is the cluster's UUID, and the
				// last segment is the ID a row left in would be listed under (review
				// finding on PR #639: a row with a name is dropped by the name, and
				// this ID would assert nothing).
				"00000000-0000-0000-0000-000000000000-1",
				// A Config row that names no resource, identified by its ID or its ARN
				// alone, is the same one resource: the rows below are the serverless
				// cluster's ARN and the vectors collection's ID, and each has to be
				// dropped as the row matched by name is (review finding S1). One left in
				// would be an unclassified resource listed a second time.
				"00000000-0000-0000-0000-000000000001-1",
				"0123456789abcdef0123456789abcdef",
				// Resources on their way out or never made are no infrastructure to
				// move, as an instance whose state is terminated is none: a domain AWS
				// reports deleted, a collection whose deletion is in progress or whose
				// creation failed, and a cluster AWS is deleting or that failed
				// (review findings N2 and N-c: each of the two statuses of each of
				// the two services is recorded).
				"shop-old-search",
				"shop-purge",
				"shop-draining",
				"shop-retired-kafka",
				"shop-broken-kafka",
			},
			absentRawTypes: []string{
				"AWS::RDS::DBCluster",
				// The parts of a load balancer AWS Config records: the load
				// balancer stands for them, so they are not resources of their
				// own.
				"AWS::ElasticLoadBalancingV2::Listener",
				"AWS::ElasticLoadBalancingV2::ListenerRule",
				"AWS::ElasticLoadBalancingV2::TargetGroup",
				// So are a file system's access points and a registry's settings:
				// parts and settings of the resource that stands for them.
				"AWS::EFS::AccessPoint",
				"AWS::ECR::RegistryPolicy",
				"AWS::ECR::ReplicationConfiguration",
				"AWS::ECR::PullThroughCacheRule",
				"AWS::ECR::RepositoryCreationTemplate",
				// AWS Config records a search domain under its own types
				// (AWS::OpenSearch::Domain and the legacy AWS::Elasticsearch::Domain),
				// not under the CloudFormation type the service call gives it: the
				// call classifies the domain, so the Config row is no second
				// resource (PRD #571, milestone 2).
				"AWS::OpenSearch::Domain",
				"AWS::Elasticsearch::Domain",
				// The parts of a Kafka cluster and of an OpenSearch Serverless
				// collection are no resources of their own: a configuration is a
				// setting of a cluster, and a security policy a setting of a
				// collection (PRD #571, *Left out on the source side*).
				"AWS::MSK::Configuration",
				"AWS::OpenSearchServerless::SecurityPolicy",
				// AWS Config records a hosted zone's DNSSEC configuration as a type of
				// its own. get-dnssec already reads a zone's signed state into dnssec,
				// so the config row is no second resource and is dropped (PRD #581,
				// milestone 2). The zone itself keeps its Config type: a private zone
				// stays unclassified with rawType AWS::Route53::HostedZone.
				"AWS::Route53::DNSSEC",
			},
		},
		{
			source:    "gcp",
			pattern:   inventoryGuideDir + "/gcp/*.json",
			golden:    "gcp.inventory.golden",
			bareMetal: []bareMetalServer{{id: "shop-baremetal-1", rawType: "baremetalsolution.googleapis.com/Instance"}},
			present: []resourceFact{
				// A persistent volume is a disk no Kubernetes node label covers:
				// it holds data and stays, only a node's boot disk goes.
				{id: "pvc-00000000-0000-0000-0000-000000000001", rawType: "compute.googleapis.com/Disk", category: "storage.block"},
				// So does a disk a standalone instance keeps after it goes: only a
				// managed instance group's members and their disks are left out.
				{id: "shop-web-1-data", rawType: "compute.googleapis.com/Disk", category: "storage.block"},
				// A Pub/Sub topic is where publishers write, which a queue is not,
				// and Google Cloud encrypts it at rest. A dead-letter policy is set
				// on a subscription, not on a topic, so no topic carries
				// dead-letter-queue: the subscription below carries it.
				{
					id: "shop-orders", rawType: "pubsub.googleapis.com/Topic", category: "messaging.topic",
					capabilities: []string{"encryption-at-rest"},
				},
				{
					id: "shop-orders-dlq", rawType: "pubsub.googleapis.com/Topic", category: "messaging.topic",
					capabilities: []string{"encryption-at-rest"},
				},
				{
					id: "shop-orders-worker", rawType: "pubsub.googleapis.com/Subscription", category: "messaging.queue",
					capabilities: []string{"dead-letter-queue"},
				},
				// A Cloud Run service no Cloud Function runs is a container the
				// provider runs and scales, and the category carries no capability.
				{
					id: "shop-storefront", rawType: "run.googleapis.com/Service", category: "serverless.container",
					capabilities: []string{},
				},
				// The function stands for the Cloud Run service it deployed to, so
				// the service is not in the inventory and the function keeps its
				// own rawType.
				{id: "shop-resize-images", rawType: "cloudfunctions.googleapis.com/Function", category: "serverless.function"},
				// A Memorystore instance: an at-rest-encrypted cache, with snapshots
				// when it writes RDB files, and high availability per node (a
				// replica, STANDARD_HA) and per zone (its nodes in two zones).
				{
					id: "cache-ha", rawType: "redis.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "snapshots", "zone-high-availability"},
				},
				{
					id: "cache-basic", rawType: "redis.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest"},
				},
				// An instance that lists no nodes of its own is zone redundant when
				// its alternative location is another zone: the replica it takes over
				// with lives there.
				{
					id: "cache-alt", rawType: "redis.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				// A cluster is sharded by definition, and a shard's replica is what
				// makes it highly available per node and per zone.
				{
					id: "sessions", rawType: "redis.googleapis.com/Cluster", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "zone-high-availability"},
				},
				// A Valkey instance is the same kind of cache: sharded unless its mode
				// is CLUSTER_DISABLED (or STANDALONE).
				{
					id: "valkey-1", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "snapshots"},
				},
				{
					id: "valkey-sessions", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"},
				},
				// A Valkey instance created without a mode runs with Cluster Mode
				// Enabled: only CLUSTER_DISABLED turns sharding off, so an absent
				// mode is sharding. It is valkey-sessions without its mode, so it
				// carries the same capabilities.
				{
					id: "valkey-default", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"},
				},
				// STANDALONE is the deprecated spelling of CLUSTER_DISABLED, so this
				// instance is valkey-1's: no sharding, and the same capabilities.
				{
					id: "valkey-legacy", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "snapshots"},
				},
				// An instance the assets listing holds and the instances list does
				// not is no instance the program has read: no call gives its mode,
				// so it is not sharded, and it has no size either (unsized).
				{
					id: "valkey-archive", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest"},
				},
				// Every node of a single-zone Valkey instance is in one zone, so the
				// replica in each shard survives a node's loss but not a zone's.
				{
					id: "valkey-single", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability"},
				},
				// MODE_UNSPECIFIED is a mode the instance carries without naming one:
				// the API documents the default as Cluster Mode Enabled, so only
				// CLUSTER_DISABLED and STANDALONE turn sharding off. It is
				// valkey-default with the mode spelled out, so it carries the same
				// capabilities.
				{
					id: "valkey-unspecified", rawType: "memorystore.googleapis.com/Instance", category: "cache.redis",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"},
				},
				// A Memcached instance speaks another protocol, so no cache
				// category serves it and it stays unclassified with its rawType.
				{
					id: "shop-cache", rawType: "memcache.googleapis.com/Instance", category: "unclassified",
					capabilities: []string{},
				},
				// One load balancer per URL map, per backend service no URL map
				// names and per target pool. A global URL map is zone redundant
				// within its regions, and every one of them is highly available by
				// design too: Cloud Load Balancing is, in Google's words, "a fully
				// distributed, software-defined, managed service for all your
				// traffic", "not an instance-based or device-based solution", so no
				// single node is the load balancer and it keeps serving through the
				// loss of one (issue #707). It gets ipv6 only when an IPv6 forwarding
				// rule reaches it and a backend service it names sends to IPv6
				// backends.
				{
					id: "shop-web-map", rawType: "compute.googleapis.com/UrlMap", category: "network.loadbalancer",
					capabilities: []string{"ipv6", "node-high-availability", "zone-high-availability"},
				},
				{
					id: "shop-int-map", rawType: "compute.googleapis.com/UrlMap", category: "network.loadbalancer",
					capabilities: []string{"node-high-availability", "zone-high-availability"},
				},
				// An IPv6 frontend over IPv4-only backends is not ipv6: the
				// capability is the whole path, not the frontend alone.
				{
					id: "shop-legacy-map", rawType: "compute.googleapis.com/UrlMap", category: "network.loadbalancer",
					capabilities: []string{"node-high-availability", "zone-high-availability"},
				},
				// A frontend is not only an HTTPS proxy: an IPv6 forwarding rule
				// reaches this URL map through a target HTTP proxy, and its
				// backends select IPv6 addresses, so the load balancer is ipv6.
				{
					id: "shop-edge-map", rawType: "compute.googleapis.com/UrlMap", category: "network.loadbalancer",
					capabilities: []string{"ipv6", "node-high-availability", "zone-high-availability"},
				},
				// One IPv6 backend service is enough, wherever a URL map names it:
				// this one sends its default path, and its path matcher's, to an
				// IPv4-only service and only a /v6/* path rule to the IPv6-only
				// one, and the load balancer is ipv6 all the same (the maintainer
				// kept "any" rather than "all", issue #600). The IPv6 service is
				// deliberately not the default service: a program that read only
				// that one would lose the capability.
				{
					id: "shop-mixed-map", rawType: "compute.googleapis.com/UrlMap", category: "network.loadbalancer",
					capabilities: []string{"ipv6", "node-high-availability", "zone-high-availability"},
				},
				// A backend service no URL map names is a load balancer of its own,
				// and a UDP forwarding rule reaching it gives it udp. A target pool
				// names no protocol, so its UDP comes from its forwarding rule. The
				// forwarding rule in front of this passthrough service is IPv4, so
				// the load balancer serves no IPv6.
				{
					id: "shop-dns-be", rawType: "compute.googleapis.com/BackendService", category: "network.loadbalancer",
					capabilities: []string{"node-high-availability", "udp", "zone-high-availability"},
				},
				// A passthrough Network Load Balancer serves IPv6 through its
				// IPv6 forwarding rule alone: ipAddressSelectionPolicy is a proxy
				// feature, and Google documents it only for proxy-based load
				// balancers, so a passthrough backend service carries none and is
				// still ipv6. The rule reaches the service directly, with no URL
				// map or proxy between them.
				{
					id: "shop-ntp-be", rawType: "compute.googleapis.com/BackendService", category: "network.loadbalancer",
					region:       "europe-west1",
					capabilities: []string{"ipv6", "node-high-availability", "udp", "zone-high-availability"},
				},
				{
					id: "shop-syslog-pool", rawType: "compute.googleapis.com/TargetPool", category: "network.loadbalancer",
					capabilities: []string{"node-high-availability", "udp", "zone-high-availability"},
				},
				// A backend service no URL map names and no forwarding rule reaches
				// is a load balancer too, and its own UDP protocol is what proves it
				// forwards UDP: there is no frontend to read it from.
				{
					id: "shop-metrics-be", rawType: "compute.googleapis.com/BackendService", category: "network.loadbalancer",
					capabilities: []string{"node-high-availability", "udp", "zone-high-availability"},
				},
				// A Docker repository is a registry, and Artifact Registry
				// encrypts it at rest; another format holds another kind of image.
				{
					id: "images", rawType: "artifactregistry.googleapis.com/Repository", category: "registry.container",
					capabilities: []string{"encryption-at-rest"},
				},
				{
					id: "jars", rawType: "artifactregistry.googleapis.com/Repository", category: "unclassified",
					capabilities: []string{},
				},
				// Filestore is NFS file storage, regional when its tier says so,
				// and snapshotted when a snapshot of it exists.
				{
					id: "shared", rawType: "file.googleapis.com/Instance", category: "storage.file",
					capabilities: []string{"encryption-at-rest", "snapshots", "zone-high-availability"},
				},
				{
					id: "scratch", rawType: "file.googleapis.com/Instance", category: "storage.file",
					capabilities: []string{"encryption-at-rest"},
				},
				// A Managed Service for Apache Kafka cluster is Kafka, and Google
				// provisions every cluster in three zones with its replicas spread
				// across them and encrypts it at rest by default, so the three
				// capabilities hold of every cluster, whatever its settings say
				// (PRD #571). The region is the one its asset names, so the
				// clusters of the two regions are several resources and not one.
				{
					id: "shop-events", rawType: "managedkafka.googleapis.com/Cluster", category: "messaging.kafka",
					region:       "europe-west1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				{
					id: "shop-audit", rawType: "managedkafka.googleapis.com/Cluster", category: "messaging.kafka",
					region:       "europe-west4",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				{
					id: "shop-analytics", rawType: "managedkafka.googleapis.com/Cluster", category: "messaging.kafka",
					region:       "europe-west4",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				{
					id: "shop-invoices", rawType: "managedkafka.googleapis.com/Cluster", category: "messaging.kafka",
					region:       "europe-west1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				{
					id: "shop-ledger", rawType: "managedkafka.googleapis.com/Cluster", category: "messaging.kafka",
					region:       "europe-west1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				// A cluster the asset listing holds and the capacity call does not:
				// the program lists it all the same, with no size, rather than
				// dropping it or sizing it from a default (PRD #571, *Estimates*).
				{
					id: "shop-legacy-events", rawType: "managedkafka.googleapis.com/Cluster", category: "messaging.kafka",
					region:       "europe-west1",
					capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"},
				},
				// A Kafka Connect cluster is the integration around a Kafka cluster,
				// not a cluster to move, so it stays unclassified under its own name,
				// as Kafka Connect does on AWS (PRD #571, *Left out*).
				{
					id: "shop-events-connect", rawType: "managedkafka.googleapis.com/ConnectCluster", category: "unclassified",
					capabilities: []string{},
				},
				// Cloud DNS public zones are public authoritative DNS zones: one
				// resource per zone, network.dns, with no region, since Google serves a
				// zone from name servers it picks, not from a region the user chooses
				// (PRD #581, milestone 3). The resource is the asset search's
				// dns.googleapis.com/ManagedZone row, as every GCP resource is, and the
				// managed-zones list joins it on the project and the zone's number, the
				// `id` the asset row names the zone by: that list adds the visibility,
				// the signed state and the zone's name, which is the ID the inventory
				// gives it, and the record-set count below adds dns-routing.
				//
				// A zone Google signs with DNSSEC: dnssecConfig.state is on. It also has
				// routed record sets (3 above 0), so it carries dns-routing beside
				// dnssec.
				{
					id: "shop-zone", rawType: "dns.googleapis.com/ManagedZone", category: "network.dns",
					noRegion: true, capabilities: []string{"dns-routing", "dnssec"},
				},
				// A public zone whose DNSSEC state is off and whose routed record sets
				// number 0: network.dns with no capability at all. A program that read
				// the state as "not off" or the count as "not 0" gives it a capability
				// the zone does not have.
				{
					id: "blog-zone", rawType: "dns.googleapis.com/ManagedZone", category: "network.dns",
					noRegion: true, capabilities: []string{},
				},
				// A private zone answers only inside the VPC networks it is attached to
				// and moves with the network design, so it stays unclassified with its
				// rawType (PRD #581, *What does not, and why*). It is written from the
				// asset row, as every zone is.
				{
					id: "internal-zone", rawType: "dns.googleapis.com/ManagedZone", category: "unclassified",
					capabilities: []string{},
				},
				// A zone the asset listing holds and the managed-zones list does not
				// (a failed list, a missing role, or a project collected from its
				// assets alone) is a zone all the same: no call gives its visibility
				// or its signed state, so it stays unclassified rather than
				// disappearing or being presumed public (PRD #581, milestone 3). Its
				// ID is the number the asset row names it by, the only name the
				// calls gave it: a zone the list joins gets its managed zone's name.
				{
					id: "4567890123456789012", rawType: "dns.googleapis.com/ManagedZone", category: "unclassified",
					capabilities: []string{},
				},
			},
			sized: []sizeFact{
				// An e2-standard-2 is 2 vCPU and 8192 MB, from compute machine-types list.
				{id: "shop-web-1 (compute.googleapis.com/Instance, europe-west1)", vcpus: 2, memoryGiB: 8},
				// The sizeGb of a disk, from compute disks list.
				{id: "shop-web-1-data", storageGiB: 100},
				{id: "pvc-00000000-0000-0000-0000-000000000001", storageGiB: 50},
				// The dataDiskSizeGb of a Cloud SQL instance, which gcloud writes
				// as a string. Its tier is db-n1-standard-2, which names no vCPU
				// and memory the calls report, and its availabilityType is
				// REGIONAL, so it gets no count: what its standby adds depends on
				// how the target prices high availability.
				{id: "shop-db", storageGiB: 100, noVCPUs: true, noMemoryGiB: true, noCount: true},
				// A db-custom-<vCPU>-<memory MiB> tier gives both numbers:
				// db-custom-2-7680 is 2 vCPU and 7680 MiB. A zonal instance is one
				// instance.
				{id: "shop-catalog-mysql", vcpus: 2, memoryGiB: 7.5, storageGiB: 20, count: 1},
				// A Memorystore instance's memorySizeGb is the memory of each node,
				// which holds the whole data set, and nodes are the instance's.
				{id: "cache-ha", memoryGiB: 5, count: 2},
				{id: "cache-basic", memoryGiB: 1, count: 1},
				// An instance that lists no nodes names them through its replica
				// count: one replica next to the primary is two nodes.
				{id: "cache-alt", memoryGiB: 5, count: 2},
				// A cluster's sizeGb is the whole cluster, and no page read says
				// whether it counts replicas, so the program writes no memoryGiB
				// rather than a number divided on a guess. Its nodes are its shards
				// and their replicas.
				{id: "sessions", count: 6, noMemoryGiB: true},
				// A Valkey node's sizeGb is its own node's memory, and its shards
				// times one plus their replicas are its nodes.
				{id: "valkey-1", memoryGiB: 6.5, count: 1},
				{id: "valkey-sessions", memoryGiB: 6.5, count: 4},
				{id: "valkey-default", memoryGiB: 6.5, count: 4},
				{id: "valkey-legacy", memoryGiB: 6.5, count: 1},
				{id: "valkey-single", memoryGiB: 6.5, count: 2},
				{id: "valkey-unspecified", memoryGiB: 6.5, count: 4},
				// A Filestore instance's capacityGb is a string in the API's JSON.
				{id: "shared", storageGiB: 1024},
				{id: "scratch", storageGiB: 1024},
				// A Managed Kafka cluster's capacityConfig is the cluster's total
				// vCPU and memory over the brokers Google provisions for it, so the
				// program takes the broker count from Google's formula, max(3,
				// ceiling(vCPU / 15)), and divides both totals by it: 3 vCPU over 3
				// brokers is 1 vCPU and 4 GiB each, 9 over 3 is 3 and 24, and 48 over
				// 4 is 12 and 12. A cluster of no more than 45 vCPU has the three
				// brokers a cluster always has, so a program that wrote the total as
				// one broker's size fails on the first two.
				// A share that is no whole number stays a fraction: 16 vCPU over 3
				// brokers is 16/3 vCPU and 32/3 GiB, which a program that rounded or
				// floored the division does not write. 46 vCPU is the boundary of
				// the ceiling: 46 / 15 is 3.07, so the cluster has 4 brokers and
				// each gets 11.5 vCPU and 11.5 GiB, while a program that floored the
				// division writes 3 brokers and one that took the count as vCPU / 15
				// without the ceiling writes 3.07 brokers and a 15 vCPU share.
				// <https://cloud.google.com/managed-service-for-apache-kafka/docs/brokers>
				// The cluster gives no storageGiB: its capacityConfig holds only
				// vcpuCount and memoryBytes, so the list call reports no broker disk
				// size, and the program writes none rather than a guess (PRD #571,
				// *Estimates*).
				{id: "shop-events", vcpus: 1, memoryGiB: 4, count: 3, noStorageGiB: true},
				{id: "shop-audit", vcpus: 3, memoryGiB: 24, count: 3, noStorageGiB: true},
				{id: "shop-analytics", vcpus: 12, memoryGiB: 12, count: 4, noStorageGiB: true},
				{id: "shop-invoices", vcpus: 16.0 / 3.0, memoryGiB: 32.0 / 3.0, count: 3, noStorageGiB: true},
				{id: "shop-ledger", vcpus: 11.5, memoryGiB: 11.5, count: 4, noStorageGiB: true},
			},
			// An engine the program cannot classify gets no size at all, even
			// though the sql instances list records the instance's disk and
			// tier. So does a Valkey instance the instances list does not hold: no
			// call gives its shards, its replicas or its node's memory. And so
			// does a Managed Kafka cluster the capacity call does not list: no call
			// gives its vCPU or memory, so the program writes no size rather than
			// one from a default, and the report says "not estimated: size
			// unknown" for it (PRD #571, *Estimates*).
			unsized: []string{
				"shop-reports-sqlserver", "valkey-archive", "shop-legacy-events",
				// The second region the script's Memorystore row fails in asks for, so
				// the row's control is a call the loop makes after the failed one: the
				// asset listing holds its instance and no recorded instances list
				// answers for it, so it has no size (PRD #828, milestone 2).
				"cache-sessions",
				// network.dns takes no size field: a zone is billed by the zone, not by
				// a node or a GiB, and no recorded call gives one (PRD #581).
				"shop-zone", "blog-zone", "internal-zone", "4567890123456789012",
			},
			// A node pool's managed instance group, a node with its disk,
			// labelled goog-gke-node, and the boot and data disks of the group's
			// member: the group stands for its instances.
			absent: []string{
				"gke-shop-gke-default-pool-0a1b2c3d-grp",
				"gke-shop-gke-default-pool-0a1b2c3d-x1y2",
				"shop-web-mig-0abc",
				"shop-web-mig-0abc-data",
				// The backend services its URL maps name, and the service mesh's
				// own: a mesh has no load balancer in front of its backends, so it
				// is not one.
				"shop-web-be",
				"shop-api-be",
				"shop-canary-be",
				"shop-int-be",
				"shop-legacy-be",
				"shop-edge-be",
				"shop-mesh-be",
				// The error service a URL map links as its custom error page, at the
				// URL map and at one of its path matchers: the URL map stands for it,
				// as it does for the backends in its routes.
				"shop-errors-be",
				// A URL map that names only that mesh's services fronts no load
				// balancer either: the mesh's backends are reached directly.
				"shop-mesh-map",
				// A load balancer's frontends, the forwarding rules and the target
				// proxies they reach: the URL map, backend service or target pool
				// behind them stands for the load balancer.
				"shop-web-fr6",
				"shop-legacy-fr6",
				// A frontend of its own kind: the IPv6 forwarding rule and the
				// target HTTP proxy it reaches.
				"shop-edge-fr6",
				"shop-dns-fr",
				"shop-ntp-fr6",
				"shop-syslog-fr",
				"shop-web-proxy",
				"shop-legacy-proxy",
				"shop-edge-proxy",
				// A repository that only pulls through from an upstream, and one
				// that only aggregates others: neither stores an image of its own.
				"upstream",
				"mirror",
				// A Filestore snapshot is a capability of its instance, as a
				// compute snapshot is of its disk.
				"daily",
				// So is a Filestore backup: it belongs to its instance, which is
				// the resource to move.
				"shared-backup",
			},
		},
		{
			source:  "azure",
			pattern: inventoryGuideDir + "/azure/*.json",
			golden:  "azure.inventory.golden",
			bareMetal: []bareMetalServer{
				{id: "shop-baremetal-1", rawType: "Microsoft.BareMetalInfrastructure/bareMetalInstances"},
				// A SAP HANA Large Instance is a dedicated physical server too.
				{id: "shop-hana-1", rawType: "Microsoft.AzureLargeInstance/azureLargeInstances"},
			},
			present: []resourceFact{
				// A storage queue is a queue, and so is a topic subscription, which
				// has a dead-letter subqueue of its own. A topic publishes and
				// subscribes, and Azure encrypts every Service Bus namespace at rest.
				{id: "shop-thumbnail-jobs", rawType: "Microsoft.Storage/storageAccounts/queueServices/queues", category: "messaging.queue"},
				{id: "sb-shop-order-events", rawType: "Microsoft.ServiceBus/namespaces/topics", category: "messaging.topic", capabilities: []string{"encryption-at-rest"}},
				{id: "sb-shop-order-events/billing", rawType: "Microsoft.ServiceBus/namespaces/topics/subscriptions", category: "messaging.queue", capabilities: []string{"dead-letter-queue"}},
				{id: "sb-shop-order-events/shipping", rawType: "Microsoft.ServiceBus/namespaces/topics/subscriptions", category: "messaging.queue", capabilities: []string{"dead-letter-queue"}},
				// A Premium cache is a cluster of shards with a replica each, spread
				// over zones, snapshotting its data with RDB persistence, and encrypted
				// at rest. A Basic C0 cache is one node, in no zone, and one of the two
				// SKUs Azure does not encrypt its disks for.
				{id: "redis-shop-cart", rawType: "Microsoft.Cache/redis", category: "cache.redis", capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"}},
				{id: "redis-shop-dev", rawType: "Microsoft.Cache/redis", category: "cache.redis", capabilities: []string{}},
				// A Standard cache is a primary and a replica, in no zone, and one of the
				// SKUs Azure encrypts the disks of. So is a Premium cache that names
				// neither shards nor replicas: two nodes, not four.
				{id: "redis-shop-sessions", rawType: "Microsoft.Cache/redis", category: "cache.redis", capabilities: []string{"encryption-at-rest", "node-high-availability"}},
				{id: "redis-shop-catalog", rawType: "Microsoft.Cache/redis", category: "cache.redis", capabilities: []string{"encryption-at-rest", "node-high-availability"}},
				// A legacy Redis Enterprise cluster spread over three zones keeps serving
				// through the loss of a zone, and the nodes that needs: one per zone is a
				// primary and its failover replicas. It names no redundancy mode, so only
				// its zones make it zone redundant. Without a database row it claims
				// neither clustering nor persistence.
				{id: "redis-shop-enterprise", rawType: "Microsoft.Cache/redisEnterprise", category: "cache.redis", capabilities: []string{"encryption-at-rest", "node-high-availability", "zone-high-availability"}},
				// A legacy Enterprise cluster in no zone is node redundant all the same:
				// an Enterprise-tier cache always runs on a cluster of three nodes by
				// default (always an odd number), and every partition's primary has a
				// replica on another data node, so only the zones it does not name
				// cost it zone-high-availability.
				{id: "redis-shop-enterprise-nozone", rawType: "Microsoft.Cache/redisEnterprise", category: "cache.redis", capabilities: []string{"encryption-at-rest", "node-high-availability"}},
				// Azure Managed Redis: a primary and a replica, zone redundant, and
				// clustered and persisted as its database says.
				{id: "amr-shop-session", rawType: "Microsoft.Cache/redisEnterprise", category: "cache.redis", capabilities: []string{"encryption-at-rest", "node-high-availability", "sharding", "snapshots", "zone-high-availability"}},
				// An Azure Managed Redis cluster in three zones with its high availability
				// disabled is one node: its own highAvailability setting is what makes it
				// redundant, and the zones it is deployed in do not stand in for it.
				{id: "amr-shop-scratch", rawType: "Microsoft.Cache/redisEnterprise", category: "cache.redis", capabilities: []string{"encryption-at-rest"}},
				// A Cosmos DB account for MongoDB: replicas within a region, zone
				// redundancy and continuous backup; one region serves no read replica.
				// An account of any other kind stays unclassified.
				{id: "cosmos-shop-catalog", rawType: "Microsoft.DocumentDB/databaseAccounts", category: "database.mongodb", capabilities: []string{"encryption-at-rest", "node-high-availability", "point-in-time-restore", "zone-high-availability"}},
				{id: "cosmos-shop-events", rawType: "Microsoft.DocumentDB/databaseAccounts", category: "unclassified", capabilities: []string{}},
				// An account served from two regions serves reads from both.
				{id: "cosmos-shop-history", rawType: "Microsoft.DocumentDB/databaseAccounts", category: "database.mongodb", capabilities: []string{"encryption-at-rest", "node-high-availability", "read-replicas"}},
				// Azure DocumentDB: two shards, each with a standby, 128 GiB each.
				{id: "docdb-shop-orders", rawType: "Microsoft.DocumentDB/mongoClusters", category: "database.mongodb", capabilities: []string{"encryption-at-rest", "node-high-availability", "point-in-time-restore", "zone-high-availability"}},
				// A cluster in the same zone keeps a standby per shard against a node
				// failure, not against the loss of an availability zone: Microsoft,
				// "Same-zone HA protects against node failures but doesn't protect against
				// an availability zone outage"
				// (https://learn.microsoft.com/en-us/azure/documentdb/high-availability), so
				// it is not zone redundant.
				{id: "docdb-shop-samezone", rawType: "Microsoft.DocumentDB/mongoClusters", category: "database.mongodb", capabilities: []string{"encryption-at-rest", "node-high-availability", "point-in-time-restore"}},
				// A cluster another cluster replicates from serves read replicas.
				{id: "docdb-shop-events", rawType: "Microsoft.DocumentDB/mongoClusters", category: "database.mongodb", capabilities: []string{"encryption-at-rest", "node-high-availability", "point-in-time-restore", "read-replicas", "zone-high-availability"}},
				// A Standard load balancer with a UDP rule from an IPv6 frontend to an
				// IPv6 backend pool is IPv6 end to end. One with an IPv6 frontend over
				// IPv4-only backends is not IPv6 at all, and one in no zone is not zone
				// redundant. Issue #707 gives a Standard load balancer node high
				// availability where, and only where, it is zone redundant too:
				// Microsoft's reliability page says a zone-redundant frontend keeps
				// serving through zone failures ("zone failures don't affect the load
				// balancer's ability to receive and distribute traffic") and that a
				// nonzonal one, in a region without zones, "might experience downtime"
				// during an outage of that region
				// (https://learn.microsoft.com/en-us/azure/reliability/reliability-load-balancer).
				// A Basic load balancer claims none of them.
				{id: "lb-shop-dns", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{"ipv6", "node-high-availability", "udp", "zone-high-availability"}},
				{id: "lb-shop-web-v6front", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{}},
				{id: "lb-shop-legacy", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{}},
				// An IPv6 frontend is IPv6 end to end with an IPv6 member of its pool,
				// whether the member is a scale set's IPv6 IP configuration or an IPv6
				// address the pool names itself. A rule of protocol All or Quic carries UDP.
				// A Gateway load balancer inserts a firewall appliance into a flow, and is
				// no load balancer to move. None of these has a zone-redundant frontend,
				// so none of them carries node high availability either.
				{id: "lb-shop-api", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{"ipv6"}},
				{id: "lb-shop-mesh", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{"ipv6"}},
				{id: "lb-shop-quic", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{"udp"}},
				{id: "lb-shop-all", rawType: "Microsoft.Network/loadBalancers", category: "network.loadbalancer", capabilities: []string{"udp"}},
				{id: "lb-shop-gateway", rawType: "Microsoft.Network/loadBalancers", category: "unclassified", capabilities: []string{}},
				// An Application Gateway in three zones is zone redundant, and is
				// neither an IPv6 nor a UDP load balancer. Issue #707's rule is about
				// the load balancer product Azure calls Standard, and about the
				// zone-redundant frontend Azure's reliability page speaks of, so the
				// gateway keeps the zone redundancy alone.
				{id: "agw-shop", rawType: "Microsoft.Network/applicationGateways", category: "network.loadbalancer", capabilities: []string{"zone-high-availability"}},
				// A container app scales with requests. Of kind functionapp it is a
				// function, of kind workflowapp a Logic App, which stays unclassified.
				{id: "ca-shop-api", rawType: "Microsoft.App/containerApps", category: "serverless.container", capabilities: []string{}},
				{id: "ca-shop-fn", rawType: "Microsoft.App/containerApps", category: "serverless.function", capabilities: []string{}},
				{id: "ca-shop-flows", rawType: "Microsoft.App/containerApps", category: "unclassified", capabilities: []string{}},
				// A registry encrypts every image it holds at rest.
				{id: "acrshop", rawType: "Microsoft.ContainerRegistry/registries", category: "registry.container", capabilities: []string{"encryption-at-rest"}},
				// An NFS share of a zone-redundant FileStorage account has a snapshot
				// and keeps serving through the loss of a zone; its SMB sibling stays
				// unclassified, as an SMB share has no target equivalent.
				{id: "shop-media", rawType: "Microsoft.Storage/storageAccounts/fileServices/shares", category: "storage.file", capabilities: []string{"encryption-at-rest", "snapshots", "zone-high-availability"}},
				{id: "shop-reports", rawType: "Microsoft.Storage/storageAccounts/fileServices/shares", category: "unclassified", capabilities: []string{}},
				// A Microsoft.FileShares share is NFS only; one deployed across zones
				// keeps serving through the loss of a zone, a local one cannot.
				{id: "fs-shop-build", rawType: "Microsoft.FileShares/fileShares", category: "storage.file", capabilities: []string{"encryption-at-rest", "zone-high-availability"}},
				{id: "fs-shop-archive", rawType: "Microsoft.FileShares/fileShares", category: "storage.file", capabilities: []string{"encryption-at-rest"}},
				// No target runs MariaDB as a public cloud managed database.
				{id: "mariadb-shop-legacy", rawType: "Microsoft.DBforMariaDB/servers", category: "unclassified", capabilities: []string{}},
				// A persistent volume in the node resource group holds data and
				// stays: only what AKS manages for the cluster is left out.
				{id: "pvc-00000000-0000-0000-0000-000000000000", rawType: "Microsoft.Compute/disks", category: "storage.block"},
				// The OS disk of a standalone virtual machine goes with it, and is
				// still a disk to move: only a scale set member's does not.
				{id: "vm-shop-web-1_OsDisk_1", rawType: "Microsoft.Compute/disks", category: "storage.block"},
				// A scale set member's data disk that outlives the member holds
				// data and stays: only one its member deletes with it goes.
				{id: "vmss-shop-web_0abc_DataDisk_1", rawType: "Microsoft.Compute/disks", category: "storage.block"},
				// An HDInsight cluster of kind KAFKA is Apache Kafka on virtual
				// machines Azure runs, so it is messaging.kafka (PRD #571). Three worker
				// nodes keep serving through the loss of a node, and Azure encrypts its
				// managed disks at rest. HDInsight's availability-zone support is zonal:
				// the cluster is pinned to the one zone it names (zones ["1"], which the
				// fixture records), so it does not survive the loss of that zone and is
				// no zone-high-availability. The fixture keeps its zones so the test pins
				// that zones alone do not give the capability.
				{
					id: "kafka-shop-streams", rawType: "Microsoft.HDInsight/clusters", category: "messaging.kafka",
					region:       "westeurope",
					capabilities: []string{"encryption-at-rest", "node-high-availability"},
				},
				// A cluster of three worker nodes in no zone keeps serving through the
				// loss of a node, and not through the loss of a zone: only the
				// encryption at rest and the node redundancy are left. Its kind is
				// recorded as `Kafka` rather than `KAFKA`, the casing an ARM template
				// writes and Azure returns as stored, so a program that compared the kind
				// as it comes would leave this cluster unclassified.
				{
					id: "kafka-shop-audit", rawType: "Microsoft.HDInsight/clusters", category: "messaging.kafka",
					capabilities: []string{"encryption-at-rest", "node-high-availability"},
				},
				// A hand-edited export: the cluster's targetInstanceCount is the string
				// "3", which no Azure call returns, and jq compares a string greater than
				// any number. The count is the number of worker nodes the cluster is sized
				// and estimated from, so a count no call wrote as a number is no count: the
				// cluster keeps its category and the encryption at rest of its managed
				// disks, and no node redundancy and no count (review nit on PR #685).
				{
					id: "kafka-shop-handedit", rawType: "Microsoft.HDInsight/clusters", category: "messaging.kafka",
					capabilities: []string{"encryption-at-rest"},
				},
				// An HDInsight cluster of another kind runs no Kafka broker a target
				// serves, so it stays unclassified under its own type.
				{
					id: "spark-shop-batch", rawType: "Microsoft.HDInsight/clusters", category: "unclassified",
					capabilities: []string{},
				},
				// A cluster the service is resizing (clusterState ResizeQueued) is a
				// cluster like any other: the queued operation is no reason to leave it
				// out, so it keeps the category and the size its three worker nodes of
				// Standard_D2s_v3 give a running cluster in no zone (PRD #571,
				// milestone 4).
				{
					id: "kafka-shop-resizing", rawType: "Microsoft.HDInsight/clusters", category: "messaging.kafka",
					capabilities: []string{"encryption-at-rest", "node-high-availability"},
				},
				// An Event Hubs namespace speaks the Event Hubs protocol, and PRD #571
				// counts a namespace as messaging.kafka only when every client of it
				// uses the Kafka endpoint, which is the guide's step to take by hand. So
				// does an Azure AI Search service, which no target runs: both stay
				// unclassified under their own type.
				{
					id: "eh-shop-orders", rawType: "Microsoft.EventHub/namespaces", category: "unclassified",
					capabilities: []string{},
				},
				{
					id: "srch-shop-catalog", rawType: "Microsoft.Search/searchServices", category: "unclassified",
					capabilities: []string{},
				},
				// A public DNS zone is a public authoritative DNS zone: one resource per
				// zone, network.dns, with no region, since Azure serves a zone from name
				// servers it picks and not from a region the user chooses (PRD #581,
				// milestone 4). Resource Graph writes a zone's location as `global`, which
				// the program turns into no region.
				//
				// A zone Azure signs with DNSSEC is dnssec: its DNSSEC configuration's
				// provisioningState is Succeeded, and the config ID writes the type as
				// `dnszones` while Resource Graph writes the zone as `dnsZones`, so the two
				// only join when the casing is ignored.
				{
					id: "shop.example.com", rawType: "Microsoft.Network/dnsZones", category: "network.dns",
					noRegion: true, capabilities: []string{"dnssec"},
				},
				// A public zone whose zoneType is missing: `Public` is the API's default for
				// a zone, so the program has to treat a missing type as public rather than
				// leave the zone unclassified.
				{
					id: "legacy.example.com", rawType: "Microsoft.Network/dnsZones", category: "network.dns",
					noRegion: true, capabilities: []string{},
				},
				// A public zone with no DNSSEC configuration at all (the guide's per-zone
				// read answers (NotFound) for it, and nothing joins it): network.dns with no
				// capability. A program that presumed a zone signed, or that joined the
				// Deleting configuration of another zone to it, gives it dnssec.
				{
					id: "blog.example.com", rawType: "Microsoft.Network/dnsZones", category: "network.dns",
					noRegion: true, capabilities: []string{},
				},
				// A legacy private zone of the dnszones type answers only inside the
				// virtual networks it is attached to and moves with the network design, so
				// it stays unclassified with its rawType, as a privateDnsZones zone does
				// (PRD #581, *What does not, and why*).
				{
					id: "old-internal.example.com", rawType: "Microsoft.Network/dnsZones", category: "unclassified",
					noRegion: true, capabilities: []string{},
				},
				{
					id: "internal.example.com", rawType: "Microsoft.Network/privateDnsZones", category: "unclassified",
					noRegion: true, capabilities: []string{},
				},
				// A DNS Private Resolver resolves inside a network rather than hosting a
				// zone, and a Traffic Manager profile is the separate resource a zone's
				// records may depend on: both stay unclassified under their own type.
				{
					id: "dnsr-shop", rawType: "Microsoft.Network/dnsResolvers", category: "unclassified",
					region: "westeurope", capabilities: []string{},
				},
				{
					id: "tm-shop", rawType: "Microsoft.Network/trafficManagerProfiles", category: "unclassified",
					noRegion: true, capabilities: []string{},
				},
			},
			sized: []sizeFact{
				// A Standard_D2s_v3 is 2 cores and 8192 MB, from az vm list-sizes.
				{id: "vm-shop-web-1", vcpus: 2, memoryGiB: 8},
				// The diskSizeGB of a managed disk, from the Resource Graph query.
				{id: "disk-shop-web-1-data", storageGiB: 64},
				{id: "vm-shop-web-1_OsDisk_1", storageGiB: 128},
				// The storageSizeGB of a flexible server. ZoneRedundant and SameZone
				// get no count: what a standby adds depends on how the target prices
				// high availability, so the program writes none; a server with high
				// availability disabled or unset is one server.
				{id: "psql-shop", storageGiB: 128, noCount: true},
				{id: "mysql-shop-catalog", storageGiB: 64, noCount: true},
				{id: "psql-shop-replica", storageGiB: 128, count: 1},
				{id: "mysql-shop-reports", storageGiB: 32, count: 1},
				// A cache's nodes: one per shard, a replica on each for a Premium
				// cache (two shards are four nodes), one for a Basic cache, and the
				// primary and replica of an Azure Managed Redis cluster.
				{id: "redis-shop-cart", count: 4},
				{id: "redis-shop-dev", count: 1},
				// A Standard or Premium cache that names no shard and no replica.
				{id: "redis-shop-sessions", count: 2},
				{id: "redis-shop-catalog", count: 2},
				{id: "amr-shop-session", count: 2},
				// The nodes of the legacy Enterprise cluster spread over three zones, one
				// per zone, and the one node of an Azure Managed Redis cluster whose high
				// availability is disabled however many zones it names.
				{id: "redis-shop-enterprise", count: 2},
				// A legacy Enterprise cluster in no zone is the same two nodes: the
				// zones it names decide only whether it survives the loss of a zone.
				{id: "redis-shop-enterprise-nozone", count: 2},
				{id: "amr-shop-scratch", count: 1},
				// Azure DocumentDB: a primary and a standby per shard, 128 GiB each.
				{id: "docdb-shop-orders", count: 4, storageGiB: 256},
				// A cluster in the same zone runs the same standby per shard.
				{id: "docdb-shop-samezone", count: 2},
				// A cluster and the replica another cluster replicates from it.
				{id: "docdb-shop-events", count: 4},
				{id: "docdb-shop-events-replica", count: 4},
				// The quota of an NFS share, from the shares list, and the
				// provisioned GiB of a Microsoft.FileShares share.
				{id: "shop-media", storageGiB: 1024},
				{id: "fs-shop-build", storageGiB: 256},
				{id: "fs-shop-archive", storageGiB: 512},
				// An HDInsight cluster is sized by its worker role: its targetInstanceCount
				// is the count, its hardwareProfile.vmSize a size az vm list-sizes knows
				// (Standard_D4s_v3 is 4 cores and 16384 MB, Standard_D2s_v3 2 and 8192),
				// and its dataDisksGroups the GiB of each worker, disksPerNode times
				// diskSizeGB. The 1023 GiB disks the fixtures record follow the Azure
				// CLI's example size, and no page states one size: the program multiplies
				// whatever diskSizeGB Azure returns by the disksPerNode it is given, so
				// two of them are 2046 GiB and one is 1023 (PRD #571, *Estimates*). A
				// Kafka cluster needs at least three worker nodes.
				{id: "kafka-shop-streams", vcpus: 4, memoryGiB: 16, storageGiB: 2046, count: 3},
				{id: "kafka-shop-audit", vcpus: 2, memoryGiB: 8, storageGiB: 1023, count: 3},
				// The string count of a hand-edited export is no count, and the rest of the
				// worker role is sized the same: a vCPU and memory number of the VM size, and
				// the disks of one worker.
				{id: "kafka-shop-handedit", vcpus: 2, memoryGiB: 8, storageGiB: 1023, noCount: true},
				// A cluster being resized is sized like the same cluster at rest: its
				// worker role is the one the recorded query packs either way.
				{id: "kafka-shop-resizing", vcpus: 2, memoryGiB: 8, storageGiB: 1023, count: 3},
			},
			// network.dns takes no size field: a zone is billed by the zone, not by a
			// node or a GiB, and no recorded call gives one (PRD #581).
			unsized: []string{
				"shop.example.com", "legacy.example.com", "blog.example.com",
				"old-internal.example.com", "internal.example.com",
			},
			// The cluster's node scale set and its load balancer, the OS disk
			// of a scale set member, and a member's data disk its member deletes
			// with it: the member's scale set stands for all of them. So does a
			// FileStorage account for its shares, and a Redis Enterprise cluster for
			// its database.
			//
			// An HDInsight cluster Azure is deleting or has failed on is left out, as
			// an MSK cluster whose state is DELETING or FAILED is (PRD #571,
			// milestone 2's review finding N2): a cluster on its way out is no
			// resource to move, and one the service gave up on keeps nothing. Microsoft
			// lists the states a cluster passes through
			// (<https://learn.microsoft.com/en-us/azure/hdinsight/hdinsight-administer-use-portal-linux>),
			// and every one of its eight that ends or fails the cluster is left out,
			// in any casing: deleting, deleted, deletequeued, deletetimeout,
			// deleteerror, error, aborted and timeout. A cluster the service is still
			// provisioning, patching or resizing stays, its queued operation being no
			// reason to move it.
			absent: []string{
				"aks-system-12345678-vmss",
				"kubernetes",
				"vmss-shop-web_0abc_OsDisk_1",
				"vmss-shop-web_0abc_DataDisk_0",
				"examplefiles",
				"default",
				"amr-shop-session/default",
				// One cluster per state, in the casing the fixture records it: Deleting,
				// DeleteError, Aborted, Deleted, DeleteTimeout and Timeout as the portal
				// names them, and `deletequeued` and ERROR in the case a caller wrote
				// the state in, which is the casing a program that compared a state as
				// it comes would miss. Deleted is the state a cluster reaches last,
				// which the Resource Graph query still lists for a while. A program
				// that matched one of the eight states less writes the cluster that
				// carries it.
				"kafka-shop-old",
				"kafka-shop-delerr",
				"kafka-shop-aborted",
				"kafka-shop-queued",
				"kafka-shop-deleted",
				"kafka-shop-deltimeout",
				"kafka-shop-error",
				"kafka-shop-timeout",
			},
			absentRawTypes: []string{
				// Azure writes a zone's DNSSEC configuration as a child of the zone, and
				// the guide's per-zone read keeps its provisioning state alone: the config
				// is no resource of its own (PRD #581, milestone 4).
				"Microsoft.Network/dnszones/dnssecConfigs",
			},
		},
	}
}

// taxonomyCategories returns the taxonomy categories the recorded fixtures of
// source cover, unclassified aside, and nil for a source it does not know. Each
// source has a list of its own, so a change to one source's guide adds only
// that source's entries (PRD #552: GCP, for one, has no database.mongodb). They
// are written out because this package is black box and imports no domain
// package (the e2e-is-black-box depguard rule), and because a -update that
// dropped a mapping must not be able to hide itself: the inventory is checked
// against this list, not against the golden file it was written from.
func taxonomyCategories(source string) []string {
	switch source {
	case "aws":
		return []string{
			"compute.baremetal",
			"compute.vm",
			"storage.block",
			"storage.object",
			"database.postgresql",
			"database.mysql",
			"kubernetes.managed",
			"serverless.function",
			"messaging.queue",
			// PRD #552's AWS classification: the caches, the MongoDB-compatible
			// cluster, the load balancers, the topic, the serverless container,
			// the registry and the file system its fixtures record.
			"cache.redis",
			"database.mongodb",
			"network.loadbalancer",
			"messaging.topic",
			"serverless.container",
			"registry.container",
			"storage.file",
			// PRD #571's AWS classification: the search domain and collection,
			// and the Kafka cluster its fixtures record.
			"search.opensearch",
			"messaging.kafka",
			// PRD #581's AWS classification: the public hosted zones its
			// fixtures record, which Route 53 serves from no region.
			"network.dns",
		}
	case "gcp":
		return []string{
			"cache.redis",
			"compute.baremetal",
			"compute.vm",
			"database.mysql",
			"database.postgresql",
			"kubernetes.managed",
			// PRD #571's GCP classification: GCP runs no managed OpenSearch, so
			// only the Kafka cluster its fixtures record is new here.
			"messaging.kafka",
			"messaging.queue",
			"messaging.topic",
			"network.loadbalancer",
			// PRD #581's GCP classification: the public Cloud DNS zones its
			// fixtures record, which Google serves from no region.
			"network.dns",
			"registry.container",
			"serverless.container",
			"serverless.function",
			"storage.block",
			"storage.file",
			"storage.object",
		}
	case "azure":
		return []string{
			"compute.baremetal",
			"compute.vm",
			"storage.block",
			"storage.object",
			"storage.file",
			"database.postgresql",
			"database.mysql",
			"database.mongodb",
			"cache.redis",
			"kubernetes.managed",
			"serverless.function",
			"serverless.container",
			"messaging.queue",
			"messaging.topic",
			"network.loadbalancer",
			"registry.container",
			// PRD #571's Azure classification: HDInsight runs Kafka, and Azure runs
			// no managed OpenSearch.
			"messaging.kafka",
			// PRD #581's Azure classification: the public DNS zones its fixtures
			// record, which Azure serves from no region the user picks.
			"network.dns",
		}
	default:
		return nil
	}
}

// inventoryDoc is the part of a schema version 2 inventory this file checks.
type inventoryDoc struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Source        string              `json:"source"`
	Resources     []inventoryResource `json:"resources"`
}

// inventoryResource is the part of one resource this file checks: the fields the
// programs write, and the version 2 fields the guide tells the user to add by
// hand, which a program must not write.
type inventoryResource struct {
	ID           string   `json:"id"`
	RawType      string   `json:"rawType"`
	Category     string   `json:"category"`
	Region       string   `json:"region"`
	Capabilities []string `json:"capabilities"`
	// Size is the resource's size, filled from the recorded read-only calls.
	Size *sizeSpec `json:"size"`
	// Workload, Relations and MonthlyCost are added by hand: no recorded call
	// gives them.
	Workload    string            `json:"workload"`
	Relations   []json.RawMessage `json:"relations"`
	MonthlyCost *json.RawMessage  `json:"monthlyCost"`
}

// sizeSpec is a resource's `size` object as this file checks it. Every field is
// optional and nil when the program does not write it.
type sizeSpec struct {
	VCPUs      *float64 `json:"vcpus"`
	MemoryGiB  *float64 `json:"memoryGiB"`
	StorageGiB *float64 `json:"storageGiB"`
	Count      *int     `json:"count"`
}

// findResource returns the resource with id, and whether the inventory holds it.
func findResource(doc inventoryDoc, id string) (inventoryResource, bool) {
	for _, resource := range doc.Resources {
		if resource.ID == id {
			return resource, true
		}
	}

	return inventoryResource{}, false
}

// jqPath returns the path of the jq every release target has installed. A test
// that cannot run the programs fails instead of skipping: the guide's promise
// would otherwise go unchecked wherever jq is missing.
func jqPath(t *testing.T) string {
	t.Helper()

	path, err := exec.LookPath("jq")
	if err != nil {
		t.Fatalf("jq is not on PATH; the inventory guide's programs need it (install jq): %v", err)
	}

	return path
}

// TestInventoryGuidePrograms pins docs/guide/inventory/<source>.jq end to end:
// the program, run as the guide runs it on the recorded CLI output, writes the
// golden inventory, and the built binary assesses that inventory against every
// target without an error. The assertions beyond the golden file are the
// guide's promises that a careless -update must not be able to accept away: the
// document's schema version and source, every taxonomy category the fixtures
// cover, the bare-metal servers of each source (ADR 0023), the resources the
// program has to leave out or classify a particular way, an unclassified
// resource that keeps its rawType, and short IDs only.
func TestInventoryGuidePrograms(t *testing.T) {
	t.Parallel()

	jq := jqPath(t)

	for _, tc := range inventoryGuides() {
		t.Run(tc.source, func(t *testing.T) {
			t.Parallel()

			inputs, err := filepath.Glob(tc.pattern)
			if err != nil {
				t.Fatalf("glob %s: %v", tc.pattern, err)
			}

			if len(inputs) == 0 {
				t.Fatalf("%s matched no recorded CLI output; the fixtures are missing", tc.pattern)
			}

			slices.Sort(inputs)

			stdout := runJQ(t, jq, tc.source, inputs)

			testutil.Golden(t, filepath.Join("testdata", inventoryGuideGoldenDir, tc.golden), stdout)

			doc := decodeInventory(t, stdout)

			if doc.SchemaVersion != schemaVersion {
				t.Errorf("schemaVersion = %d, want %d", doc.SchemaVersion, schemaVersion)
			}

			if doc.Source != tc.source {
				t.Errorf("source = %q, want %q", doc.Source, tc.source)
			}

			if len(doc.Resources) == 0 {
				t.Fatalf("the inventory holds no resource; the program classified nothing\n%s", stdout)
			}

			// A resource's ID comes from what the program reads, not from the order
			// in which the guide's `"$out"/*.json` glob hands the recorded output
			// over, which a reader's shell may order differently: both runs have to
			// write the same inventory (PRD #581, the ID of a zone).
			reversed := slices.Clone(inputs)
			slices.Reverse(reversed)

			if again := runJQ(t, jq, tc.source, reversed); !bytes.Equal(again, stdout) {
				t.Errorf("%s: the program writes another inventory when the recorded CLI output arrives in the reverse order, want the same one: no resource's ID may depend on the order of the input files (PRD #581)\n%s",
					tc.source, cmp.Diff(doc.Resources, decodeInventory(t, again).Resources))
			}

			assertCategories(t, tc.source, doc)
			assertBareMetal(t, tc.source, doc, tc.bareMetal)
			assertPresent(t, tc.source, doc, tc.present)
			assertSized(t, tc.source, doc, tc.sized)
			assertUnsized(t, tc.source, doc, tc.unsized)
			assertNoUserFields(t, tc.source, doc)
			assertAbsent(t, tc.source, doc, tc.absent)
			assertNoRawTypes(t, tc.source, doc, tc.absentRawTypes)
			assertUnclassifiedKeepsRawType(t, tc.source, doc)
			assertShortIDs(t, tc.source, doc)
			assertUniqueIDs(t, tc.source, doc)

			assertAssessAccepts(t, tc, stdout)
		})
	}
}

// TestInventoryGuideLoadBalancersKeepServingThroughNodeLoss pins issue #707's
// first item end to end, for each source whose cited page makes a load balancer
// highly available by design, one that keeps serving through the loss of a node
// without manual failover. A source whose page does not make one is pinned as
// such, so the decision is written down rather than merely absent. The rows are
// one per provider so that a provider whose cited page is dropped takes only its
// own row with it:
//
//   - GCP cites Google's overview: "Cloud Load Balancing is a fully distributed,
//     software-defined, managed service for all your traffic" and "It is not an
//     instance-based or device-based solution"
//     (https://docs.cloud.google.com/load-balancing/docs/load-balancing-overview),
//     so every Cloud Load Balancing type gets the capability, proxy and
//     passthrough alike.
//   - Azure cites Microsoft's reliability page, where a zone-redundant frontend
//     keeps serving through a zone failure while a nonzonal one, in a region
//     without zones, "might experience downtime" during an outage of that region
//     (https://learn.microsoft.com/en-us/azure/reliability/reliability-load-balancer):
//     only a Standard load balancer with a zone-redundant frontend, the same
//     condition under which the guide's program already gives that resource
//     zone-high-availability, gets it. A Standard one without such a frontend,
//     the Basic SKU and the Application Gateway, another product, do not.
//   - AWS cites no page, because none in the issue's scope says an ALB or an NLB
//     is highly available by design. The source gets no rule, so every AWS load
//     balancer sits in `without`, where a later page can move one row.
//
// Every load balancer a program classifies network.loadbalancer has to appear in
// exactly one of its source's two lists: an ID neither list names fails, so a new
// recorded load balancer has to be decided on rather than slipping through.
func TestInventoryGuideLoadBalancersKeepServingThroughNodeLoss(t *testing.T) {
	t.Parallel()

	jq := jqPath(t)

	guides := make(map[string]inventoryGuideCase, len(inventoryGuides()))

	for _, guide := range inventoryGuides() {
		guides[guide.source] = guide
	}

	tests := []struct {
		source string
		// serving are the load balancers the source's program classifies
		// network.loadbalancer that the cited page makes highly available: every one
		// has to carry node-high-availability. Empty where the source cites no such
		// page.
		serving []string
		// without are the load balancers the same program classifies
		// network.loadbalancer that must not carry it.
		without []string
	}{
		{
			source: "aws",
			// No page in the issue's scope says an AWS load balancer is highly
			// available by design, so none of them carries the capability: not the
			// ALB, not the NLBs and not the legacy Classic Load Balancer.
			without: []string{"shop-alb", "shop-nlb", "shop-quic-nlb", "shop-tcp-nlb", "shop-classic"},
		},
		{
			source: "azure",
			// Only the Standard load balancer with a zone-redundant frontend: it is
			// the one the program already gives zone-high-availability, and the only
			// one Microsoft's reliability page promises keeps serving through the
			// loss of a zone.
			serving: []string{"lb-shop-dns"},
			// The Standard load balancers in no zone keep serving only while their
			// zone does; the Basic SKU is no highly available product; and the
			// Application Gateway is another product than the Azure Load Balancer
			// the issue names.
			without: []string{"lb-shop-web-v6front", "lb-shop-api", "lb-shop-mesh", "lb-shop-quic", "lb-shop-all", "lb-shop-legacy", "agw-shop"},
		},
		{
			source: "gcp",
			// Every Google Cloud load balancer the program writes, whatever its
			// frontend, protocol and scope: all Cloud Load Balancing types are a
			// fully distributed, managed service, not an instance or a device.
			serving: []string{
				"shop-web-map", "shop-int-map", "shop-legacy-map", "shop-edge-map", "shop-mixed-map",
				"shop-dns-be", "shop-ntp-be", "shop-syslog-pool", "shop-metrics-be",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.source, func(t *testing.T) {
			t.Parallel()

			guide, ok := guides[tc.source]
			if !ok {
				t.Fatalf("%s: inventoryGuides() has no case for this source", tc.source)
			}

			inputs, err := filepath.Glob(guide.pattern)
			if err != nil {
				t.Fatalf("glob %s: %v", guide.pattern, err)
			}

			if len(inputs) == 0 {
				t.Fatalf("%s matched no recorded CLI output; the fixtures are missing", guide.pattern)
			}

			slices.Sort(inputs)

			doc := decodeInventory(t, runJQ(t, jq, tc.source, inputs))

			var got []string

			for _, resource := range doc.Resources {
				if resource.Category == "network.loadbalancer" {
					got = append(got, resource.ID)
				}
			}

			want := append(slices.Clone(tc.serving), tc.without...)
			slices.Sort(want)
			slices.Sort(got)

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("%s: the program's load balancers differ from the ones this test decides on (-want +got), want every one of them listed as serving or without node-high-availability:\n%s",
					tc.source, diff)
			}

			for _, id := range tc.serving {
				resource, ok := findResource(doc, id)
				if !ok {
					t.Errorf("%s: the inventory holds no load balancer %q", tc.source, id)

					continue
				}

				if !slices.Contains(resource.Capabilities, "node-high-availability") {
					t.Errorf("%s: load balancer %q has capabilities %v, want node-high-availability: the page issue #707 cites for %s makes this product highly available by design, so it keeps serving through the loss of a node",
						tc.source, id, resource.Capabilities, tc.source)
				}
			}

			for _, id := range tc.without {
				resource, ok := findResource(doc, id)
				if !ok {
					t.Errorf("%s: the inventory holds no load balancer %q", tc.source, id)

					continue
				}

				if slices.Contains(resource.Capabilities, "node-high-availability") {
					t.Errorf("%s: load balancer %q has capabilities %v, want none of node-high-availability: no page in issue #707's scope makes this product highly available by design",
						tc.source, id, resource.Capabilities)
				}
			}
		})
	}
}

// TestInventoryGuideAWSRoute53PrivateZoneKeepsNoCapability pins the gate the
// recorded fixtures cannot (PRD #581, *What does not, and why*): the guide's
// per-zone loops ask about public zones only (`select(.PrivateZone == false)`),
// so no recorded fixture names a private zone in get-dnssec's or the record-set
// call's output, and a program that dropped its own `if $public` gate would give
// a private zone dnssec or dns-routing while every fixture-driven assertion still
// passed. The inputs below are built here rather than recorded: they stand for a
// collect run that named a private zone anyway (a merged or hand-edited file, or
// a guide whose loop lost its filter), which the program has to survive with the
// zone unclassified and bare.
func TestInventoryGuideAWSRoute53PrivateZoneKeepsNoCapability(t *testing.T) {
	t.Parallel()

	// One private and one public zone, both signed and both holding routed record
	// sets, so the public gate is the only thing that can tell them apart: the
	// public zone gains both capabilities, the private one neither.
	inputs := map[string]string{
		"route53-hosted-zones.json": `[
  {"Id": "/hostedzone/Z0000000000000000PRIV", "Name": "corp.example.com.", "PrivateZone": true},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIK", "Name": "example.com.", "PrivateZone": false}
]`,
		"route53-dnssec.json": `[
  {"Id": "/hostedzone/Z0000000000000000PRIV", "ServeSignature": "SIGNING"},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIK", "ServeSignature": "SIGNING"}
]`,
		"route53-routed-record-sets.json": `[
  {"Id": "/hostedzone/Z0000000000000000PRIV", "RoutedRecordSets": 3},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIK", "RoutedRecordSets": 3}
]`,
	}

	dir := t.TempDir()

	var recorded []string

	for _, name := range slices.Sorted(maps.Keys(inputs)) {
		path := filepath.Join(dir, name)

		if err := os.WriteFile(path, []byte(inputs[name]), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}

		recorded = append(recorded, path)
	}

	doc := decodeInventory(t, runJQ(t, jqPath(t), "aws", recorded))

	// The public zone is the control: the capabilities of the inputs are read, so a
	// private zone that holds none holds none because of the gate and not because
	// the program read no signed state and no count at all.
	assertPresent(t, "aws", doc, []resourceFact{
		{
			id: "corp.example.com.", rawType: "AWS::Route53::HostedZone",
			category: "unclassified", capabilities: []string{},
		},
		{
			id: "example.com.", rawType: "AWS::Route53::HostedZone",
			category: "network.dns", capabilities: []string{"dnssec", "dns-routing"},
		},
	})
}

// TestInventoryGuideAWSRoute53UnprojectedHostedZones pins the promise the AWS
// program's header makes about every call the guide makes with a --query
// projection: the full, unprojected output of a call is read the same way
// (review finding S1). A reader who drops the projection from `route53
// list-hosted-zones` records the whole response, `{"HostedZones": [...],
// "IsTruncated": ..., "MaxItems": ...}`, and every zone of it has to reach the
// inventory as the projected array's zones do, with the zone's Config holding
// its visibility.
//
// The fixtures cannot show it: they record the projected form the guide's
// command writes, and the program has to go on reading that one. So the inputs
// are built here, in a directory of their own per form, and the two runs have to
// write the same zones. The full response also carries a CallerReference and a
// Config comment of its own, neither of which is part of the zone: the
// inventory has to hold neither.
func TestInventoryGuideAWSRoute53UnprojectedHostedZones(t *testing.T) {
	t.Parallel()

	// The per-zone calls the guide makes are the same beside either form: their
	// output is what a reader records next to the zone list, and what says a zone
	// is signed or routes by client or health.
	dnssec := `[
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIK", "ServeSignature": "SIGNING"},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIL", "ServeSignature": "NOT_SIGNING"}
]`
	routed := `[
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIK", "RoutedRecordSets": 0},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIL", "RoutedRecordSets": 3}
]`

	// The guide's own projection: one array of zones, each with the three fields
	// the program reads.
	projected := `[
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIK", "Name": "example.com.", "PrivateZone": false},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIL", "Name": "shop-api.example.com.", "PrivateZone": false},
  {"Id": "/hostedzone/Z0123456789ABCDEFGHIM", "Name": "internal.example.com.", "PrivateZone": true}
]`

	// The full response list-hosted-zones writes without the projection: the
	// zones sit under HostedZones, with their own ID, their name, the caller's
	// reference, a Config holding the visibility and a comment, and the count of
	// every record set the zone holds.
	unprojected := `{
  "HostedZones": [
    {
      "Id": "/hostedzone/Z0123456789ABCDEFGHIK",
      "Name": "example.com.",
      "CallerReference": "caller-reference-must-not-reach-the-inventory",
      "Config": {"PrivateZone": false, "Comment": "comment-must-not-reach-the-inventory"},
      "ResourceRecordSetCount": 3
    },
    {
      "Id": "/hostedzone/Z0123456789ABCDEFGHIL",
      "Name": "shop-api.example.com.",
      "CallerReference": "caller-reference-must-not-reach-the-inventory",
      "Config": {"PrivateZone": false, "Comment": "comment-must-not-reach-the-inventory"},
      "ResourceRecordSetCount": 7
    },
    {
      "Id": "/hostedzone/Z0123456789ABCDEFGHIM",
      "Name": "internal.example.com.",
      "CallerReference": "caller-reference-must-not-reach-the-inventory",
      "Config": {"PrivateZone": true, "Comment": "comment-must-not-reach-the-inventory"},
      "ResourceRecordSetCount": 1
    }
  ],
  "IsTruncated": false,
  "MaxItems": "100"
}`

	projectedOutput := runInventoryGuideRoute53(t, projected, dnssec, routed)
	unprojectedOutput := runInventoryGuideRoute53(t, unprojected, dnssec, routed)

	// The projected form is the control: without it a program that read neither
	// form would write two empty inventories and pass for the same reason.
	assertPresent(t, "aws", decodeInventory(t, projectedOutput), []resourceFact{
		{
			id: "example.com.", rawType: "AWS::Route53::HostedZone",
			category: "network.dns", noRegion: true, capabilities: []string{"dnssec"},
		},
		{
			id: "shop-api.example.com.", rawType: "AWS::Route53::HostedZone",
			category: "network.dns", noRegion: true, capabilities: []string{"dns-routing"},
		},
		{
			id: "internal.example.com.", rawType: "AWS::Route53::HostedZone",
			category: "unclassified", capabilities: []string{},
		},
	})

	// A zone's CallerReference is the caller's own token and its Config comment is
	// text someone wrote, neither of which describes infrastructure to move.
	for _, marker := range []string{
		"caller-reference-must-not-reach-the-inventory",
		"comment-must-not-reach-the-inventory",
	} {
		if bytes.Contains(unprojectedOutput, []byte(marker)) {
			t.Errorf("the program's output holds %q, want a zone's ID, name, category and capabilities only: a zone's CallerReference and its comment are no infrastructure to move\n%s",
				marker, unprojectedOutput)
		}
	}

	projectedZones := decodeInventory(t, projectedOutput).Resources
	unprojectedZones := decodeInventory(t, unprojectedOutput).Resources

	if diff := cmp.Diff(projectedZones, unprojectedZones); diff != "" {
		t.Errorf("the unprojected list-hosted-zones response and the guide's projection write different inventories (-projected +unprojected), want the same zones: the program reads the full output of a call as it reads the projected one (docs/guide/inventory/aws.jq)\n%s",
			diff)
	}
}

// runInventoryGuideOnBuiltInputs runs one source's program on inputs a test
// builds, written into a directory of their own, and returns what the program
// wrote. The files are written rather than recorded: the guide's fixtures hold
// the form the guide's own commands write, and a test that pins what the
// program has to survive needs an input no recorded call produces.
func runInventoryGuideOnBuiltInputs(t *testing.T, source string, inputs map[string]string) []byte {
	t.Helper()

	dir := t.TempDir()

	var recorded []string

	for _, name := range slices.Sorted(maps.Keys(inputs)) {
		path := filepath.Join(dir, name)

		if err := os.WriteFile(path, []byte(inputs[name]), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}

		recorded = append(recorded, path)
	}

	return runJQ(t, jqPath(t), source, recorded)
}

// runInventoryGuideRoute53 runs the AWS program on one form of the
// list-hosted-zones output and the per-zone calls' recorded output, written to a
// directory of their own, and returns what the program wrote. The files are
// written here rather than recorded: the guide's fixtures hold the projected
// form, which a reader's own run must keep matching, and the program's promise
// about the full form needs an input the fixtures do not hold.
func runInventoryGuideRoute53(t *testing.T, zones, dnssec, routed string) []byte {
	t.Helper()

	return runInventoryGuideOnBuiltInputs(t, "aws", map[string]string{
		"route53-hosted-zones.json":       zones,
		"route53-dnssec.json":             dnssec,
		"route53-routed-record-sets.json": routed,
	})
}

// TestInventoryGuideGCPCloudDNSClassifiesTheJoinedZone pins what the recorded
// fixtures cannot about the GCP half of PRD #581's milestone 3, with inputs
// built here:
//
//   - the visibility gate (PRD #581, *What does not, and why*): the guide's
//     per-zone loop asks about public zones only, so no recorded fixture names a
//     private zone in the record-set call's output, and a program that dropped
//     its own gate would give a private zone dnssec or dns-routing while every
//     fixture-driven assertion still passed;
//   - dnssecConfig.state `transfer`: a zone whose DNSSEC signing Google is
//     transferring is signed too, and no recorded zone carries that state;
//   - both halves of the join, the project and the zone's number, which is the
//     `id` the asset row names the zone by and the managed-zones list repeats
//     (review finding S2): an entry under another project, or without one, is no
//     entry for that row, and the zone stays unclassified under its number;
//   - an empty managed-zones file, which the guide writes when its list call
//     fails: the program reads it as no zone at all rather than failing.
//
// The inputs stand for a collect run that wrote any of these (a merged or
// hand-edited file, a loop that lost its filter, a call that failed), which the
// program has to survive with each zone classified by what it read.
func TestInventoryGuideGCPCloudDNSClassifiesTheJoinedZone(t *testing.T) {
	t.Parallel()

	t.Run("a private zone keeps no capability", func(t *testing.T) {
		t.Parallel()

		// One private and one public zone of one project, both with DNSSEC on and
		// both holding routed record sets, so the visibility gate is the only thing
		// that can tell them apart: the public zone gains both capabilities, the
		// private one neither. The asset search is the list of resources, so both
		// zones are written from their dns.googleapis.com/ManagedZone row, which
		// names each of them by its number.
		doc := decodeInventory(t, runInventoryGuideOnBuiltInputs(t, "gcp", map[string]string{
			"assets.json": `[
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/1234567890123456789", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"},
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/3456789012345678901", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"}
]`,
			"dns-managed-zones.json": `[
  {"kind": "dns#managedZone", "id": "1234567890123456789", "name": "shop-zone", "visibility": "public", "dnssecConfig": {"state": "on"}, "project": "example-project"},
  {"kind": "dns#managedZone", "id": "3456789012345678901", "name": "internal-zone", "visibility": "private", "dnssecConfig": {"state": "on"}, "project": "example-project"}
]`,
			"dns-routed-record-sets.json": `[
  {"project": "example-project", "id": "1234567890123456789", "routedRecordSets": 3},
  {"project": "example-project", "id": "3456789012345678901", "routedRecordSets": 3}
]`,
		}))

		// The public zone is the control: the capabilities of the inputs are read, so
		// a private zone that holds none holds none because of the gate and not
		// because the program read no signed state and no count at all.
		assertPresent(t, "gcp", doc, []resourceFact{
			{
				id: "internal-zone", rawType: "dns.googleapis.com/ManagedZone",
				category: "unclassified", capabilities: []string{},
			},
			{
				id: "shop-zone", rawType: "dns.googleapis.com/ManagedZone",
				category: "network.dns", capabilities: []string{"dnssec", "dns-routing"},
			},
		})
	})

	t.Run("a transferred zone is signed", func(t *testing.T) {
		t.Parallel()

		// DNSSEC signing Google is transferring to another provider is signing all
		// the same: dnssecConfig.state `transfer` is signed, and a program that read
		// only `on` loses dnssec. The zone holds no routed record set, so dns-routing
		// stays off and a program that wrote it from the state fails too.
		doc := decodeInventory(t, runInventoryGuideOnBuiltInputs(t, "gcp", map[string]string{
			"assets.json": `[
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/1234567890123456789", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"}
]`,
			"dns-managed-zones.json": `[
  {"kind": "dns#managedZone", "id": "1234567890123456789", "name": "shop-zone", "visibility": "public", "dnssecConfig": {"state": "transfer"}, "project": "example-project"}
]`,
			"dns-routed-record-sets.json": `[]`,
		}))

		assertPresent(t, "gcp", doc, []resourceFact{
			{
				id: "shop-zone", rawType: "dns.googleapis.com/ManagedZone",
				category: "network.dns", capabilities: []string{"dnssec"},
			},
		})
	})

	t.Run("another project's entry joins nothing", func(t *testing.T) {
		t.Parallel()

		// The list's entries are one project's zones, and the project is added to
		// each of them for the join: another project's zone holds a number of its
		// own, and a number Google happens to assign twice would be another zone.
		// The other project's entry comes last, where a program that joined on the
		// number alone would take it and read its private visibility and different
		// name for this project's zone.
		doc := decodeInventory(t, runInventoryGuideOnBuiltInputs(t, "gcp", map[string]string{
			"assets.json": `[
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/1234567890123456789", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"}
]`,
			"dns-managed-zones.json": `[
  {"kind": "dns#managedZone", "id": "1234567890123456789", "name": "shop-zone", "visibility": "public", "dnssecConfig": {"state": "on"}, "project": "example-project"},
  {"kind": "dns#managedZone", "id": "1234567890123456789", "name": "other-zone", "visibility": "private", "dnssecConfig": {"state": "off"}, "project": "other-project"}
]`,
			"dns-routed-record-sets.json": `[
  {"project": "example-project", "id": "1234567890123456789", "routedRecordSets": 3}
]`,
		}))

		assertPresent(t, "gcp", doc, []resourceFact{
			{
				id: "shop-zone", rawType: "dns.googleapis.com/ManagedZone",
				category: "network.dns", capabilities: []string{"dns-routing", "dnssec"},
			},
		})
		assertAbsent(t, "gcp", doc, []string{"other-zone"})
	})

	t.Run("an entry without a project joins nothing", func(t *testing.T) {
		t.Parallel()

		// The list output carries no project of its own; the guide's jq filter adds
		// it. An entry that lost it names no zone of any project, so it joins no
		// asset row: the zone keeps the number the asset row names it by and stays
		// unclassified rather than taking a name and a visibility from a project
		// nobody read.
		doc := decodeInventory(t, runInventoryGuideOnBuiltInputs(t, "gcp", map[string]string{
			"assets.json": `[
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/1234567890123456789", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"}
]`,
			"dns-managed-zones.json": `[
  {"kind": "dns#managedZone", "id": "1234567890123456789", "name": "shop-zone", "visibility": "public", "dnssecConfig": {"state": "on"}}
]`,
			"dns-routed-record-sets.json": `[]`,
		}))

		assertPresent(t, "gcp", doc, []resourceFact{
			{
				id: "1234567890123456789", rawType: "dns.googleapis.com/ManagedZone",
				category: "unclassified", capabilities: []string{},
			},
		})
		assertAbsent(t, "gcp", doc, []string{"shop-zone"})
	})

	t.Run("an empty zone list leaves every zone unclassified", func(t *testing.T) {
		t.Parallel()

		// The guide writes an empty list when its managed-zones call fails, and a
		// zero-byte file is no JSON value at all: the program has to read it as no
		// zone rather than fail on it, and every asset row then stays unclassified
		// under its number, as a zone no call described does.
		doc := decodeInventory(t, runInventoryGuideOnBuiltInputs(t, "gcp", map[string]string{
			"assets.json": `[
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/1234567890123456789", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"},
  {"name": "//dns.googleapis.com/projects/example-project/managedZones/2345678901234567890", "assetType": "dns.googleapis.com/ManagedZone", "location": "global"}
]`,
			"dns-managed-zones.json":      ``,
			"dns-routed-record-sets.json": `[]`,
		}))

		assertPresent(t, "gcp", doc, []resourceFact{
			{
				id: "1234567890123456789", rawType: "dns.googleapis.com/ManagedZone",
				category: "unclassified", capabilities: []string{},
			},
			{
				id: "2345678901234567890", rawType: "dns.googleapis.com/ManagedZone",
				category: "unclassified", capabilities: []string{},
			},
		})
		assertAbsent(t, "gcp", doc, []string{"shop-zone", "blog-zone"})
	})
}

// TestInventoryGuideGCPInstanceWithoutAMachineTypeIsUnsized pins what the
// recorded fixtures cannot about gcp.jq's instance sizing (PRD #828 milestone 2):
// an instance the asset listing names is sized from its machine type, and the
// guide's own instructions say a failed `gcloud compute instances list` stops
// nothing else - so an instance that call did not describe, or whose machine type
// `gcloud compute machine-types list` did not answer, has no size at all. The
// program used to index the machine types with the null machine type of an
// undescribed instance (`$machinetypes[$d.machineType | key]`), which jq refuses
// with "Cannot index object with null": the whole build failed, and the
// inventory held nothing, not even the resources the other calls collected.
//
// The inputs stand for what the guide's commands leave when the instance list
// fails (an empty file, and a machine-types file it writes as an empty list) and
// when the machine-types answer names no type of that instance, which the
// recorded output never shows.
func TestInventoryGuideGCPInstanceWithoutAMachineTypeIsUnsized(t *testing.T) {
	t.Parallel()

	// One instance of the asset listing, in the shape the guide's --format keeps:
	// the asset row is the resource, and the instance list only gives it its
	// machine type.
	const assets = `[
  {"name": "//compute.googleapis.com/projects/example-project/zones/europe-west1-b/instances/shop-vm", "assetType": "compute.googleapis.com/Instance", "location": "europe-west1-b"}
]`

	tests := []struct {
		name      string
		instances string
		types     string
	}{
		{
			name: "the instance list is empty after a failed call",
			// The failed call's redirect leaves the file empty, and the guide then
			// writes an empty machine-type list: neither file describes the
			// instance the asset listing names.
			instances: ``,
			types:     `[]`,
		},
		{
			name: "the instance list gives no machine type the machine-type list names",
			instances: `[
  {"kind": "compute#instance", "selfLink": "https://www.googleapis.com/compute/v1/projects/example-project/zones/europe-west1-b/instances/shop-vm", "machineType": "https://www.googleapis.com/compute/v1/projects/example-project/zones/europe-west1-b/machineTypes/n1-standard-4", "metadata": {"items": []}, "networkInterfaces": []}
]`,
			types: `[]`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := decodeInventory(t, runInventoryGuideOnBuiltInputs(t, "gcp", map[string]string{
				"assets.json":                assets,
				"compute-instances.json":     tc.instances,
				"compute-machine-types.json": tc.types,
			}))

			// The instance is still an inventory resource - a failed list loses the
			// details, never the resource - and it is unsized rather than sized from
			// a machine type no call gave.
			assertPresent(t, "gcp", doc, []resourceFact{{
				id: "shop-vm", rawType: "compute.googleapis.com/Instance",
				category: "compute.vm", region: "europe-west1", capabilities: []string{},
			}})
			assertUnsized(t, "gcp", doc, []string{"shop-vm"})
		})
	}
}

// TestInventoryGuideDomainNamesListEveryDomainOnRecord pins what the guide's two
// OpenSearch calls promise about each other (review finding N1): the guide asks
// opensearch describe-domains for the names list-domain-names returned, so a
// region's recorded describe output holds exactly the domains the recorded list
// names. A domain the describe output holds and the list does not is output the
// guide's command never produced, and a name the list holds and the describe
// output does not is a domain the program never reads: either way the two files
// describe different regions, and a fixture cannot show a call the guide makes.
//
// The describe file holds one JSON value per batch of names the guide asked for
// (`xargs -r -n 5`), so a region of more than five domains holds several, and
// every one of them is read here (review finding on PR #639).
func TestInventoryGuideDomainNamesListEveryDomainOnRecord(t *testing.T) {
	t.Parallel()

	recorded, err := filepath.Glob(inventoryGuideDir + "/aws/*/opensearch-domains.json")
	if err != nil {
		t.Fatalf("glob the recorded describe-domains output: %v", err)
	}

	if len(recorded) == 0 {
		t.Fatalf("%s/aws/*/opensearch-domains.json matched no recorded output; the fixtures are missing", inventoryGuideDir)
	}

	slices.Sort(recorded)

	for _, domainsPath := range recorded {
		region := filepath.Base(filepath.Dir(domainsPath))

		t.Run(region, func(t *testing.T) {
			t.Parallel()

			var pages []describeDomainsPage

			decodeFixtureValues(t, domainsPath, func(value []byte) error {
				var page describeDomainsPage

				if err := json.Unmarshal(value, &page); err != nil {
					return err
				}

				pages = append(pages, page)

				return nil
			})

			var described []string

			for _, page := range pages {
				for _, domain := range page.DomainStatusList {
					described = append(described, domain.DomainName)
				}
			}

			namesPath := filepath.Join(filepath.Dir(domainsPath), "opensearch-domain-names.json")

			var namePages []listDomainNamesPage

			decodeFixtureValues(t, namesPath, func(value []byte) error {
				var page listDomainNamesPage

				if err := json.Unmarshal(value, &page); err != nil {
					return err
				}

				namePages = append(namePages, page)

				return nil
			})

			var listed []string

			for _, page := range namePages {
				for _, name := range page.DomainNames {
					listed = append(listed, name.DomainName)
				}
			}

			slices.Sort(described)
			slices.Sort(listed)

			if diff := cmp.Diff(described, listed); diff != "" {
				t.Errorf("%s and %s name different domains (-described +listed): the guide asks describe-domains for the names list-domain-names returned, so a region's two files hold the same domains\n%s",
					domainsPath, namesPath, diff)
			}
		})
	}
}

// TestInventoryGuideCollectionPagesAreAllDescribed pins the fixtures' half of
// review finding B1: `opensearchserverless list-collections` has no AWS CLI
// paginator, so its command writes one JSON value per page into the collections
// file and asks batch-get-collection for the IDs of every page. A collection a
// later page names without an entry in the batch-get-collection output is a
// collection the program never lists: the inventory then holds fewer search
// collections than the region does, and nothing in it says so.
func TestInventoryGuideCollectionPagesAreAllDescribed(t *testing.T) {
	t.Parallel()

	recorded, err := filepath.Glob(inventoryGuideDir + "/aws/*/opensearchserverless-collections.json")
	if err != nil {
		t.Fatalf("glob the recorded list-collections output: %v", err)
	}

	if len(recorded) == 0 {
		t.Fatalf("%s/aws/*/opensearchserverless-collections.json matched no recorded output; the fixtures are missing", inventoryGuideDir)
	}

	slices.Sort(recorded)

	for _, collectionsPath := range recorded {
		region := filepath.Base(filepath.Dir(collectionsPath))

		t.Run(region, func(t *testing.T) {
			t.Parallel()

			// Every page the call's loop wrote, one JSON value after another.
			listed := map[string]string{}

			for _, page := range decodeJSONValues(t, collectionsPath) {
				var summaries struct {
					CollectionSummaries []struct {
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"collectionSummaries"`
				}

				if err := json.Unmarshal(page, &summaries); err != nil {
					t.Fatalf("%s holds a page that is not a list-collections response: %v", collectionsPath, err)
				}

				for _, summary := range summaries.CollectionSummaries {
					listed[summary.ID] = summary.Name
				}
			}

			if len(listed) == 0 {
				t.Fatalf("%s names no collection, so this check read nothing", collectionsPath)
			}

			batchPath := filepath.Join(filepath.Dir(collectionsPath), "opensearchserverless-batch-collections.json")

			described := map[string]string{}

			for _, page := range decodeJSONValues(t, batchPath) {
				var details struct {
					CollectionDetails []struct {
						Name string `json:"name"`
						Arn  string `json:"arn"`
					} `json:"collectionDetails"`
				}

				if err := json.Unmarshal(page, &details); err != nil {
					t.Fatalf("%s holds a page that is not a batch-get-collection response: %v", batchPath, err)
				}

				for _, detail := range details.CollectionDetails {
					described[detail.Arn[strings.LastIndex(detail.Arn, "/")+1:]] = detail.Name
				}
			}

			for _, id := range slices.Sorted(maps.Keys(listed)) {
				name, ok := described[id]
				if !ok {
					t.Errorf("%s lists the collection %q (%s) but %s holds no entry for it: batch-get-collection is asked for the IDs of every page the loop wrote, and a collection without an entry is one the program never lists\n",
						collectionsPath, name, id, batchPath)

					continue
				}

				if name != listed[id] {
					t.Errorf("%s names the collection %s %q and %s names it %q: the two read the same collection\n",
						collectionsPath, id, listed[id], batchPath, name)
				}
			}
		})
	}
}

// decodeJSONValues decodes every JSON value a recorded fixture holds: the guide
// appends one value per page to the files of a call the AWS CLI does not page
// itself.
func decodeJSONValues(t *testing.T, path string) []json.RawMessage {
	t.Helper()

	document, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	decoder := json.NewDecoder(bytes.NewReader(document))

	var values []json.RawMessage

	for {
		var value json.RawMessage

		err := decoder.Decode(&value)
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatalf("%s is not a file of JSON values: %v", path, err)
		}

		values = append(values, value)
	}

	if len(values) == 0 {
		t.Fatalf("%s holds no JSON value, so this check read nothing", path)
	}

	return values
}

// describeDomainsPage is one JSON value of a recorded opensearch
// describe-domains output. The guide asks the call for 5 domain names at a time
// (`xargs -r -n 5`) and redirects every batch to the same file, so a region of
// more than 5 domains holds several values (review finding on PR #639).
type describeDomainsPage struct {
	DomainStatusList []struct {
		DomainName string `json:"DomainName"`
	} `json:"DomainStatusList"`
}

// listDomainNamesPage is one JSON value of a recorded opensearch
// list-domain-names output.
type listDomainNamesPage struct {
	DomainNames []struct {
		DomainName string `json:"DomainName"`
	} `json:"DomainNames"`
}

// decodeFixtureValues decodes every JSON value a recorded fixture holds, calling
// decode on each value's bytes in the file's order: the guide redirects a call it
// runs once per batch (`opensearch describe-domains` under `xargs -r -n 5`) to one
// file, which then holds as many values as batches. Decoding only the first would
// leave the later batches out of every check built on it.
func decodeFixtureValues(t *testing.T, path string, decode func(value []byte) error) {
	t.Helper()

	for _, value := range decodeJSONValues(t, path) {
		if err := decode(value); err != nil {
			t.Fatalf("%s holds a value that is not the response of the call it records: %v", path, err)
		}
	}
}

// runJQ runs jq -n -f the source's program on the recorded CLI output, as the
// guide does, and returns what it wrote to stdout. The program must exit 0 with
// nothing on stderr, so a warning a reader would not notice fails the test.
func runJQ(t *testing.T, jq, source string, inputs []string) []byte {
	t.Helper()

	args := append([]string{"-n", "-f", filepath.Join(jqProgramDir, source+".jq")}, inputs...)

	cmd := exec.Command(jq, args...)

	var stdout, stderr strings.Builder

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// The program needs no environment: it reads the files the arguments name.
	cmd.Env = []string{}

	err := cmd.Run()

	var exitErr *exec.ExitError

	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		t.Fatalf("jq -n -f %s %v exited %d, want 0; stderr = %q",
			source+".jq", inputs, exitErr.ExitCode(), stderr.String())
	default:
		t.Fatalf("running jq on %s's recorded CLI output: %v", source, err)
	}

	if stderr.Len() != 0 {
		t.Errorf("jq wrote to stderr, want nothing: %q", stderr.String())
	}

	return []byte(stdout.String())
}

// decodeInventory decodes the document the program wrote. The binary has to
// decode it too, so a document that does not decode fails here first.
func decodeInventory(t *testing.T, document []byte) inventoryDoc {
	t.Helper()

	var doc inventoryDoc
	if err := json.Unmarshal(document, &doc); err != nil {
		t.Fatalf("the program's output is not a JSON inventory: %v\n%s", err, document)
	}

	return doc
}

// assertCategories fails unless the inventory's categories are exactly the ones
// the source's fixtures cover (taxonomyCategories) and unclassified. A category
// that no longer appears is a mapping the program lost, or a fixture it no
// longer reads.
func assertCategories(t *testing.T, source string, doc inventoryDoc) {
	t.Helper()

	categories := taxonomyCategories(source)
	if categories == nil {
		t.Fatalf("%s: no category list for this source in taxonomyCategories", source)
	}

	got := make([]string, 0, len(doc.Resources))
	for _, resource := range doc.Resources {
		got = append(got, resource.Category)
	}

	slices.Sort(got)
	got = slices.Compact(got)

	want := append(slices.Clone(categories), "unclassified")
	slices.Sort(want)
	want = slices.Compact(want)

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s: the inventory's categories do not cover the fixture (-want +got):\n%s", source, diff)
	}
}

// assertBareMetal fails unless the inventory holds each recorded bare-metal
// server, by ID, as compute.baremetal with the source's raw type. A bare-metal
// server is not a virtual machine (ADR 0023): moving to it changes how the
// resource is provisioned, sized, snapshotted and billed, so classifying it
// compute.vm assesses it against hosts that cannot replace it.
func assertBareMetal(t *testing.T, source string, doc inventoryDoc, wants []bareMetalServer) {
	t.Helper()

	for _, want := range wants {
		resource, ok := findResource(doc, want.id)
		if !ok {
			t.Errorf("%s: the inventory holds no resource %q; the recorded bare-metal server is missing",
				source, want.id)

			continue
		}

		if resource.Category != "compute.baremetal" {
			t.Errorf("%s: bare-metal server %q has category %q, want %q",
				source, want.id, resource.Category, "compute.baremetal")
		}

		if resource.RawType != want.rawType {
			t.Errorf("%s: bare-metal server %q has rawType %q, want %q",
				source, want.id, resource.RawType, want.rawType)
		}
	}
}

// assertPresent fails unless the inventory holds each fact's resource, by ID,
// with its category, raw type and (when the fact names one) region.
func assertPresent(t *testing.T, source string, doc inventoryDoc, wants []resourceFact) {
	t.Helper()

	for _, want := range wants {
		resource, ok := findResource(doc, want.id)
		if !ok {
			t.Errorf("%s: the inventory holds no resource %q", source, want.id)

			continue
		}

		if resource.Category != want.category {
			t.Errorf("%s: resource %q has category %q, want %q",
				source, want.id, resource.Category, want.category)
		}

		if resource.RawType != want.rawType {
			t.Errorf("%s: resource %q has rawType %q, want %q",
				source, want.id, resource.RawType, want.rawType)
		}

		if want.region != "" && resource.Region != want.region {
			t.Errorf("%s: resource %q has region %q, want %q",
				source, want.id, resource.Region, want.region)
		}

		if want.noRegion && resource.Region != "" {
			t.Errorf("%s: resource %q has region %q, want none: a global resource is served from no region the user picks (PRD #581)",
				source, want.id, resource.Region)
		}

		if want.capabilities == nil {
			continue
		}

		got := slices.Clone(resource.Capabilities)
		slices.Sort(got)

		wantCaps := slices.Clone(want.capabilities)
		slices.Sort(wantCaps)

		// slices.Equal holds a nil capability list and an empty one equal: a
		// resource with no capability writes no key at all.
		if !slices.Equal(wantCaps, got) {
			t.Errorf("%s: resource %q has capabilities %v, want exactly %v",
				source, want.id, got, wantCaps)
		}
	}
}

// assertSized fails unless the inventory gives each fact's resource the size its
// recorded calls give it: the vCPU and memory of an instance type, a machine
// type or a VM size, the GiB of a volume, a disk or a database, and the nodes a
// node group wants. A size the program dropped, or wrote for the wrong resource,
// shows up here; the golden file alone cannot catch it after an -update.
func assertSized(t *testing.T, source string, doc inventoryDoc, wants []sizeFact) {
	t.Helper()

	for _, want := range wants {
		resource, ok := findResource(doc, want.id)
		if !ok {
			t.Errorf("%s: the inventory holds no resource %q, so its size cannot be checked", source, want.id)

			continue
		}

		if resource.Size == nil {
			t.Errorf("%s: resource %q has no size, want the one its recorded calls give (%s)",
				source, want.id, want.describe())

			continue
		}

		assertSizeNumber(t, source, want.id, "vcpus", want.vcpus, resource.Size.VCPUs)
		assertSizeNumber(t, source, want.id, "memoryGiB", want.memoryGiB, resource.Size.MemoryGiB)
		assertSizeNumber(t, source, want.id, "storageGiB", want.storageGiB, resource.Size.StorageGiB)
		assertNoSizeNumber(t, source, want.id, "vcpus", want.noVCPUs, resource.Size.VCPUs)
		assertNoSizeNumber(t, source, want.id, "memoryGiB", want.noMemoryGiB, resource.Size.MemoryGiB)
		assertNoSizeNumber(t, source, want.id, "storageGiB", want.noStorageGiB, resource.Size.StorageGiB)
		assertNoSizeCount(t, source, want.id, want.noCount, resource.Size.Count)

		if want.count != 0 && (resource.Size.Count == nil || *resource.Size.Count != want.count) {
			t.Errorf("%s: resource %q has size.count %s, want %d", source, want.id,
				derefCount(resource.Size.Count), want.count)
		}
	}
}

// describe says which numbers the fact checks, for an error message.
func (f sizeFact) describe() string {
	var fields []string

	if f.vcpus != 0 {
		fields = append(fields, "vcpus")
	}

	if f.memoryGiB != 0 {
		fields = append(fields, "memoryGiB")
	}

	if f.storageGiB != 0 {
		fields = append(fields, "storageGiB")
	}

	if f.count != 0 {
		fields = append(fields, "count")
	}

	if f.noVCPUs {
		fields = append(fields, "no vcpus")
	}

	if f.noMemoryGiB {
		fields = append(fields, "no memoryGiB")
	}

	if f.noStorageGiB {
		fields = append(fields, "no storageGiB")
	}

	if f.noCount {
		fields = append(fields, "no count")
	}

	if len(fields) == 0 {
		return "no field"
	}

	return strings.Join(fields, ", ")
}

// assertSizeNumber fails unless got is want, which is 0 when the fact does not
// check the field.
func assertSizeNumber(t *testing.T, source, id, field string, want float64, got *float64) {
	t.Helper()

	if want == 0 {
		return
	}

	if got == nil {
		t.Errorf("%s: resource %q gives no size.%s, want %v", source, id, field, want)

		return
	}

	if *got != want {
		t.Errorf("%s: resource %q has size.%s = %v, want %v", source, id, field, *got, want)
	}
}

// assertNoSizeNumber fails when got is set, which the fact says no recorded
// call gives: a number the program guessed is worse than none, because the
// assessment prices it instead of saying the size is unknown.
func assertNoSizeNumber(t *testing.T, source, id, field string, wantNone bool, got *float64) {
	t.Helper()

	if wantNone && got != nil {
		t.Errorf("%s: resource %q gives size.%s = %v, want none: no recorded call gives it",
			source, id, field, *got)
	}
}

// assertNoSizeCount fails when the resource gives a count, which the fact says
// it has none of.
func assertNoSizeCount(t *testing.T, source, id string, wantNone bool, got *int) {
	t.Helper()

	if wantNone && got != nil {
		t.Errorf("%s: resource %q gives size.count = %d, want none", source, id, *got)
	}
}

// derefCount returns the count as text, and "none" when the resource gives none.
func derefCount(count *int) string {
	if count == nil {
		return "none"
	}

	return fmt.Sprint(*count)
}

// assertUnsized fails when the inventory gives a resource a size. The recorded
// call exists for the resource but the number it gives is not the resource's
// size, so the program has to write none: a size written from it is worse than
// no size, because the assessment prices a wrong number instead of saying the
// size is unknown.
func assertUnsized(t *testing.T, source string, doc inventoryDoc, ids []string) {
	t.Helper()

	for _, id := range ids {
		resource, ok := findResource(doc, id)
		if !ok {
			t.Errorf("%s: the inventory holds no resource %q, so its size cannot be checked", source, id)

			continue
		}

		if resource.Size != nil {
			t.Errorf("%s: resource %q has a size (%s), want none: no recorded call gives its size",
				source, id, resource.Size.describe())
		}
	}
}

// describe says which numbers a size holds, for an error message.
func (s sizeSpec) describe() string {
	var fields []string

	if s.VCPUs != nil {
		fields = append(fields, fmt.Sprintf("vcpus: %v", *s.VCPUs))
	}

	if s.MemoryGiB != nil {
		fields = append(fields, fmt.Sprintf("memoryGiB: %v", *s.MemoryGiB))
	}

	if s.StorageGiB != nil {
		fields = append(fields, fmt.Sprintf("storageGiB: %v", *s.StorageGiB))
	}

	if s.Count != nil {
		fields = append(fields, fmt.Sprintf("count: %d", *s.Count))
	}

	if len(fields) == 0 {
		return "no field"
	}

	return strings.Join(fields, ", ")
}

// assertNoUserFields fails when the inventory gives a resource a workload, a
// relation or a monthly cost: the guide tells the user to add those by hand, and
// no recorded read-only call gives them.
func assertNoUserFields(t *testing.T, source string, doc inventoryDoc) {
	t.Helper()

	for _, resource := range doc.Resources {
		if resource.Workload != "" {
			t.Errorf("%s: resource %q has workload %q; the programs write no workload",
				source, resource.ID, resource.Workload)
		}

		if len(resource.Relations) != 0 {
			t.Errorf("%s: resource %q has %d relation(s); the programs write no relations",
				source, resource.ID, len(resource.Relations))
		}

		if resource.MonthlyCost != nil {
			t.Errorf("%s: resource %q has a monthlyCost; the programs write none", source, resource.ID)
		}
	}
}

// assertAbsent fails when the inventory holds any of the IDs. The nodes of a
// managed Kubernetes cluster are left out, the cluster stands for them, and so
// is what the cluster or a group manages for them: an inventory that lists them
// assesses every node as a machine of its own. A resource on its way out is left
// out too: an instance AWS terminated, a domain it is deleting, a collection
// whose deletion is in progress or whose creation failed, and a cluster AWS is
// deleting are no infrastructure anyone moves.
func assertAbsent(t *testing.T, source string, doc inventoryDoc, ids []string) {
	t.Helper()

	for _, id := range ids {
		resource, ok := findResource(doc, id)
		if !ok {
			continue
		}

		t.Errorf("%s: the inventory holds %q (%s, %s), want it left out: another recorded resource stands for it, or it is no resource to move",
			source, id, resource.RawType, resource.Category)
	}
}

// assertNoRawTypes fails when a resource carries one of the raw types. The
// entries name a resource that another, listed resource covers: a cluster is
// assessed per instance, so listing it too would count it twice.
func assertNoRawTypes(t *testing.T, source string, doc inventoryDoc, rawTypes []string) {
	t.Helper()

	for _, resource := range doc.Resources {
		if slices.Contains(rawTypes, resource.RawType) {
			t.Errorf("%s: resource %q has rawType %q, want none: another resource covers it",
				source, resource.ID, resource.RawType)
		}
	}
}

// assertUnclassifiedKeepsRawType fails unless the inventory holds an
// unclassified resource with a rawType. An unclassified resource without one
// tells a reader what blocks the move even less than the category already does.
func assertUnclassifiedKeepsRawType(t *testing.T, source string, doc inventoryDoc) {
	t.Helper()

	var unclassified []string

	for _, resource := range doc.Resources {
		if resource.Category != "unclassified" {
			continue
		}

		if resource.RawType == "" {
			t.Errorf("%s: unclassified resource %q has no rawType", source, resource.ID)

			continue
		}

		unclassified = append(unclassified, resource.ID)
	}

	if len(unclassified) == 0 {
		t.Errorf("%s: the inventory holds no unclassified resource with a rawType, want at least one", source)
	}
}

// assertShortIDs fails when a resource ID still carries an ARN, an Azure
// resource ID or a GCP resource name: those hold the account, subscription or
// project, which must not reach an inventory or a report.
func assertShortIDs(t *testing.T, source string, doc inventoryDoc) {
	t.Helper()

	long := []string{"arn:", "/subscriptions/", "projects/"}

	for _, resource := range doc.Resources {
		for _, marker := range long {
			if strings.Contains(resource.ID, marker) {
				t.Errorf("%s: resource id %q holds %q; the guide's programs write short ids only",
					source, resource.ID, marker)
			}
		}
	}
}

// assertUniqueIDs fails when two resources of the inventory share an ID. A
// program gives a colliding ID what tells the two resources apart, their type
// and region or, for two hosted zones of one name, their own zone ID, so every
// resource is listed once under an ID of its own (PRD #581, the ID of a zone).
func assertUniqueIDs(t *testing.T, source string, doc inventoryDoc) {
	t.Helper()

	seen := make(map[string]bool, len(doc.Resources))

	for _, resource := range doc.Resources {
		if seen[resource.ID] {
			t.Errorf("%s: the inventory holds %q more than once, want every resource under an ID of its own: a resource whose name another resource has gets what tells them apart appended (PRD #581)",
				source, resource.ID)
		}

		seen[resource.ID] = true
	}
}

// assertAssessAccepts runs the built binary on the inventory the program wrote,
// against every target, and fails unless it exits 0 with nothing on stderr. The
// output goes to a temporary directory, so no fixture is written by a test.
func assertAssessAccepts(t *testing.T, tc inventoryGuideCase, document []byte) {
	t.Helper()

	inventory := filepath.Join(t.TempDir(), tc.golden)
	if err := os.WriteFile(inventory, document, 0o600); err != nil {
		t.Fatalf("write %s: %v", inventory, err)
	}

	got := assess(t, allKey, inventory)

	if got.code != 0 {
		t.Fatalf("shift2eu assess --target %s on the %s inventory exited %d, want 0; stderr = %q",
			allKey, tc.source, got.code, got.stderr)
	}

	if got.stderr != "" {
		t.Errorf("assess wrote to stderr, want nothing: %q", got.stderr)
	}

	// The report names the source the program wrote, so a document that
	// decodes but says nothing usable still fails here.
	want := "- Source: `" + tc.source + "`"

	if !strings.Contains(got.stdout, want) {
		t.Errorf("the report does not hold %q:\n%s", want, got.stdout)
	}
}
