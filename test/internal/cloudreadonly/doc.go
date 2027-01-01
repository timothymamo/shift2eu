// Package cloudreadonly holds the one list of cloud CLI commands the inventory
// guide's commands and the inventory scripts may run (PRD #828 decision 8).
//
// Two checks read it: test/site's read-only scan, which holds every `aws`, `az`
// and `gcloud` command of docs/guide/inventory.md and of the programs and
// scripts it ships to its CLI's read command paths (issue #716, CLAUDE.md rule
// 1), and test/e2e's fake-CLI test, whose fakes refuse every call the script
// makes that is not on the list. One list, so a command the guide may name is
// the only command the script may run, and a command added here is a deliberate
// edit of both checks at once.
//
// A path is a command path, not a verb: `aws ec2 describe-instances` reads and
// `aws ec2 create-tags` does not. The words after the path are the command's
// positional arguments, so a path that starts with one of the listed paths is a
// read. The lists mirror forbidigo's cloud-read-only rule and
// docs/architecture-rules.md's Cloud read-only rule; only test code imports this
// package, and Go's internal rule keeps it out of reach of cmd/ and internal/.
package cloudreadonly
