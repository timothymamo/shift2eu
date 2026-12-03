package cloudreadonly

import "strings"

// CLI is one of the cloud CLIs the inventory guide, its programs and its
// scripts tell a visitor to run: the program's name and the exact command
// paths its invocations may name, each of them a read.
type CLI struct {
	// Name is the program's name: the word an invocation starts with, or its
	// last path element.
	Name string
	// ReadCommands are the exact command paths the text may run, each of them a
	// read: a path that starts with one of them reads, and one that starts with
	// none is no read.
	ReadCommands []string
}

// CLIs are the three cloud CLIs, in the order the guide documents them, each
// with the command paths its invocations may name and the command reference
// those paths come from, the source of every read command the list holds
// (issue #716's review: a verb rule let a write whose last word was a read verb
// through). Every entry of the table in the guide's *The script's own reads*
// (PRD #828) is here too, since the scripts make those calls: the sign-in
// check, `--region all` and the default region.
var CLIs = []CLI{{
	Name: "aws",
	// AWS CLI version 2's command reference, service by service: the guide reads
	// only with the operations listed here, so `aws ec2 describe-instances` is a
	// read and `aws ec2 create-tags` is not, and neither is a read of a secret
	// (`secretsmanager get-secret-value`, `ecr get-login-password`).
	ReadCommands: []string{
		"autoscaling describe-auto-scaling-groups",
		"configservice select-resource-config",
		// The inventory script's own reads: the sign-in check (sts), the regions
		// enabled in the account for --region all (ec2 describe-regions) and the
		// default region from the CLI's configuration, a local read (configure).
		"configure get region",
		"ec2 describe-instance-types",
		"ec2 describe-instances",
		"ec2 describe-regions",
		"ec2 describe-snapshots",
		"ec2 describe-volumes",
		"efs describe-file-systems",
		"eks describe-cluster",
		"eks describe-nodegroup",
		"eks list-clusters",
		"eks list-nodegroups",
		"elb describe-load-balancers",
		"elasticache describe-cache-clusters",
		"elasticache describe-replication-groups",
		"elasticache describe-serverless-caches",
		"elbv2 describe-listeners",
		"elbv2 describe-load-balancers",
		"elbv2 describe-tags",
		"elbv2 describe-target-groups",
		"kafka list-clusters-v2",
		"lambda list-functions",
		"opensearch describe-domains",
		"opensearch list-domain-names",
		"opensearchserverless batch-get-collection",
		"opensearchserverless list-collections",
		"rds describe-db-instances",
		"route53 get-dnssec",
		"route53 list-hosted-zones",
		"route53 list-resource-record-sets",
		"s3api get-bucket-versioning",
		"s3api list-buckets",
		"sns get-topic-attributes",
		"sns list-topics",
		"sqs get-queue-attributes",
		"sqs list-queues",
		"sts get-caller-identity",
	},
}, {
	Name: "az",
	// The Azure CLI's reference index: `az rest` reads only with one GET method on
	// the management endpoint, and no command that returns an account's keys or a
	// vault's secret is a read (`storage account keys list`, `keyvault secret
	// show`).
	ReadCommands: []string{
		"account show",
		// The inventory script's own tool check: the resource-graph extension is a
		// local read of the extension the CLI has installed (PRD #828, The script's
		// own reads).
		"extension show",
		"graph query",
		"network dns dnssec-config show",
		"rest",
		"servicebus namespace list",
		"servicebus queue list",
		"servicebus topic list",
		"servicebus topic subscription list",
		"storage account blob-service-properties show",
		"storage account list",
		"vm list-sizes",
	},
}, {
	Name: "gcloud",
	// The gcloud reference: every command the guide runs is a `list`, and
	// `asset search-all-resources` is its Cloud Asset Inventory read. The
	// inventory script's own reads are here too (PRD #828, The script's own
	// reads): the CLI's current project, a local read of its configuration, and
	// the sign-in check, which also proves the project readable
	// (`resourcemanager.projects.get`).
	ReadCommands: []string{
		"artifacts repositories list",
		"asset search-all-resources",
		"compute backend-services list",
		"compute disks list",
		"compute forwarding-rules list",
		"compute instance-groups managed list",
		"compute instances list",
		"compute machine-types list",
		"compute snapshots list",
		"compute target-http-proxies list",
		"compute target-https-proxies list",
		"compute target-pools list",
		"compute url-maps list",
		"config get-value project",
		"container clusters list",
		"dns managed-zones list",
		"dns record-sets list",
		"filestore instances list",
		"functions list",
		"managed-kafka clusters list",
		"memorystore instances list",
		"projects describe",
		"pubsub subscriptions list",
		"redis clusters list",
		"redis instances list",
		"sql instances list",
		"storage buckets list",
	},
}}

// Commands returns the read command paths of the CLI called name, and nil for a
// name no CLI has. Each call returns a slice of its own.
func Commands(name string) []string {
	for _, cli := range CLIs {
		if cli.Name == name {
			return append([]string(nil), cli.ReadCommands...)
		}
	}

	return nil
}

// Allowed returns the read command path args, the words after the CLI's own
// name, starts with, and whether those words are an invocation on the list.
// The words up to the first flag are the command path, as the CLI's parser
// reads it, and a flag before the path makes the call no read on purpose: a
// parser that read the path past a flag could be run past one the list has no
// say over (test/site's read-only scan). The path returned is the longest one
// the words start with, so `configure get region` is held to its whole path and
// not to a shorter one a future list could hold. A configure path is held
// exactly: `configure get region aws_secret_access_key` is no read.
func Allowed(name string, args []string) (string, bool) {
	path := commandPath(args)
	longest := ""

	for _, command := range Commands(name) {
		prefix := strings.Fields(command)
		if len(prefix) > len(path) {
			continue
		}

		if !equalPrefix(path, prefix) {
			continue
		}

		// configure reads the CLI's local configuration, which holds credentials:
		// its path is held exactly, so no extra word (a key's name) rides along.
		if prefix[0] == "configure" && len(prefix) != len(path) {
			continue
		}

		if len(command) > len(longest) {
			longest = command
		}
	}

	return longest, longest != ""
}

// commandPath returns the words of an invocation before its first flag: a
// word that starts with `-` (and is no bare `-`) begins the flags.
func commandPath(args []string) []string {
	for i, word := range args {
		if len(word) > 1 && strings.HasPrefix(word, "-") {
			return args[:i]
		}
	}

	return args
}

// equalPrefix reports whether path starts with prefix, word for word.
func equalPrefix(path, prefix []string) bool {
	for i, word := range prefix {
		if path[i] != word {
			return false
		}
	}

	return true
}
