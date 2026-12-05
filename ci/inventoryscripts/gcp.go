package main

// This file holds what the GCP script adds around the guide's commands and the
// shared text (template.go; PRD #828, The scripts and Behaviour, decision 12):
// the setup command it replaces, held by its exact text, and the script's own
// parts: --project, defaulting to the project the gcloud CLI is set to, and the
// sign-in check that also proves the project readable.
//
// The read-only scan (test/site) reads every literal gcloud in the script,
// comments and help included, as an invocation: the text names the CLI only as
// "the gcloud CLI" or before a read the scan allows.

// gcpSetup is the first command of the guide's Collect from GCP section, the one
// that sets the variables the others read; the script sets them from its
// options (decision 3).
const gcpSetup = `project=example-project   # your project ID
out=inventories/gcp
mkdir -p "$out"`

// gcpBuildInput is the part of the guide's Build command after its input
// directory, inventories/gcp/.
const gcpBuildInput = "*.json"

// gcpTemplate is the GCP script around the parts the generator fills (as
// awsTemplate says), its steps run once, for one project.
func gcpTemplate() string {
	return composeTemplate("gcp", scriptParts{
		head:         gcpHead,
		validate:     gcpValidate,
		callHelpers:  gcpCallHelpers,
		stepsComment: gcpStepsComment,
		optionVars:   "project=\n",
		optionCases:  gcpOptionCases,
		tools:        gcpTools,
		rawVars:      singleDirectoryRawVars,
		collect:      gcpCollect,
	})
}

// gcpWrapper is the GCP script's api_read, which the generator writes in front
// of every gcloud call of a collect step (issue #871) but the Cloud Asset
// listing, with the API the call needs, api_read <service> gcloud <group> ...:
// the inventory is built on that listing, so a project that never enabled
// that API cannot be inventoried, and its step fails as any failed call does.
func gcpWrapper() *callWrapper {
	return &callWrapper{
		cli:      "gcloud",
		name:     "api_read",
		bare:     []string{"asset search-all-resources"},
		services: gcpGroupServices(),
	}
}

// gcpGroupServices maps each gcloud command group a collect step calls to the
// service name of the API its calls need (issue #871). The generator refuses a
// wrapped call of a group not here, so a step that adds a group adds its API
// here too.
//
// Each entry serves two roles, so it must be both: the service: value of the
// not-enabled answer that api_read compares, and the Cloud Asset asset-type
// prefix api_unlisted checks the listing by (file.googleapis.com,
// sqladmin.googleapis.com, never the group's own name). Only
// sqladmin.googleapis.com and container.googleapis.com are backed by a captured
// answer (issue #871); the rest follow the API's name. A wrong entry fails
// safe, writing no note, as long as it names the call's own API.
func gcpGroupServices() map[string]string {
	return map[string]string{
		"artifacts":     "artifactregistry.googleapis.com",
		"compute":       "compute.googleapis.com",
		"container":     "container.googleapis.com",
		"dns":           "dns.googleapis.com",
		"filestore":     "file.googleapis.com",
		"functions":     "cloudfunctions.googleapis.com",
		"managed-kafka": "managedkafka.googleapis.com",
		"memorystore":   "memorystore.googleapis.com",
		"pubsub":        "pubsub.googleapis.com",
		"redis":         "redis.googleapis.com",
		"sql":           "sqladmin.googleapis.com",
		"storage":       "storage.googleapis.com",
	}
}

// gcpCallHelpers are api_names_only, api_disabled_service, api_unlisted and
// api_read (issue #871). The wrapper's body runs the call it is given, never a
// literal CLI word, so the read-only scan reads each wrapped call as the read
// it is.
const gcpCallHelpers = `# api_names_only reports whether every place in the text $1 that $2 stands at
# is followed by exactly $3, up to the next white space, and adds each such
# place to api_refs.
api_names_only() {
  api_rest=$1
  while :; do
    case $api_rest in
      *"$2"*) ;;
      *) return 0 ;;
    esac
    api_rest=${api_rest#*"$2"}
    if [ "${api_rest%%[[:space:]]*}" != "$3" ]; then
      return 1
    fi
    api_refs=$((api_refs + 1))
  done
}

# api_disabled_service reports whether the error text $1 of a failed call of
# the gcloud CLI says that the call's API is not enabled in the project the run
# collects and nothing else, and sets api_service to the API's service name.
# Such an answer, SERVICE_DISABLED, comes back for an API never enabled and for
# one disabled after use, whose resources remain, so it proves nothing missing
# by itself: api_read also asks api_unlisted. It holds when the text carries the
# reason SERVICE_DISABLED or the message that the API "has not been used in
# project ... or it is disabled", carries no other reason (a permission denied
# answer is a failure), holds exactly one ERROR: line, names the project only by
# its number, project_number, which the sign-in check read (consumer:
# projects/<n>, containerInfo: '<n>', "in project <n>", ?project=<n>, at least
# one of them: an answer about another project, a quota project's, says nothing
# of this one, and without the number no answer is proven), and names the
# service in a service: line, the first line too, or an activation URL
# (/apis/api/<service>/), every one naming the same, a plain service name,
# <name>.googleapis.com, of lower-case letters, digits, dots and hyphens. An
# answer naming no service is a failure. The text is the network's, so nothing
# else of it is ever printed in the note or run. Anything else is a failure.
api_disabled_service() {
  case $1 in
    *'reason: SERVICE_DISABLED'* | *'has not been used in project '*' or it is disabled'*) ;;
    *) return 1 ;;
  esac
  case ${1//"reason: SERVICE_DISABLED"/} in
    *reason:*) return 1 ;;
  esac
  case $'\n'$1 in
    *$'\n''ERROR:'*$'\n''ERROR:'*) return 1 ;;
    *$'\n''ERROR:'*) ;;
    *) return 1 ;;
  esac
  case $project_number in
    '' | *[!0-9]*) return 1 ;;
  esac
  api_refs=0
  if ! api_names_only "$1" 'consumer: ' "projects/$project_number" ||
    ! api_names_only "$1" 'containerInfo: ' "'$project_number'" ||
    ! api_names_only "$1" 'has not been used in project ' "$project_number" ||
    ! api_names_only "$1" '?project=' "$project_number" ||
    [ "$api_refs" = 0 ]; then
    return 1
  fi
  api_service=
  api_rest=" $1"
  while :; do
    case $api_rest in
      *[[:space:]]'service: '*) ;;
      *) break ;;
    esac
    api_rest=${api_rest#*[[:space:]]service: }
    api_found=${api_rest%%[[:space:]]*}
    if [ -z "$api_found" ] || { [ -n "$api_service" ] && [ "$api_found" != "$api_service" ]; }; then
      return 1
    fi
    api_service=$api_found
  done
  api_rest=$1
  while :; do
    case $api_rest in
      */apis/api/*) ;;
      *) break ;;
    esac
    api_rest=${api_rest#*/apis/api/}
    api_found=${api_rest%%/*}
    if [ -z "$api_found" ] || { [ -n "$api_service" ] && [ "$api_found" != "$api_service" ]; }; then
      return 1
    fi
    api_service=$api_found
  done
  case $api_service in
    '' | [.-]* | *[!a-z0-9.-]*) return 1 ;;
    ?*.googleapis.com) return 0 ;;
  esac
  return 1
}

# api_unlisted reports whether the run's Cloud Asset listing, assets.json in
# raw, which the first step wrote, is a regular file and no link holding a JSON
# array of which no asset's type starts with the service $1 and a /: the project
# holds none of that API's resources. A listing that is missing, unreadable or
# no such array proves nothing, so the answer is no.
api_unlisted() {
  if [ ! -f "$raw/assets.json" ] || [ -L "$raw/assets.json" ]; then
    return 1
  fi
  jq -e --arg s "$1/" 'type == "array" and all(.[]; (.assetType | type) == "string" and (.assetType | startswith($s) | not))' "$raw/assets.json" > /dev/null 2>&1
}

# api_read runs a collect step's call of the gcloud CLI, "$2" on, whose API's
# service name, which the generator wrote from the call's command group, is
# $1. A call that asks for JSON (--format=json(...)) has its stdout passed
# straight on, never held, so a long list streams to its file as the bare
# call's does, and its stderr held. A call that succeeds shows that stderr, as
# a warning. A call that fails because its API is not enabled
# (api_disabled_service), that API being $1, the call's own (an answer about a
# dependency API says nothing of the call's resources), in a project whose
# asset listing holds none of $1's resources (api_unlisted) collected none: it
# is noted in one line, answers [] and succeeds, so the step neither fails nor
# warns. Such a call has written nothing to its stdout: the API refuses its
# first request, before the CLI has any of the list to print, so [] is the
# whole of what it gives.
# Any other failure shows the call's stderr and returns its status, as the bare
# call would. A call that asks for anything but JSON, a value for one, runs as
# the bare call: no empty answer stands for a failed one there. The
# substitution opens with in_assignment, so bash 3.2's ERR trap marks nothing
# inside it (issue #848).
# The loop steps, Memorystore, Managed Kafka and Cloud Functions, write one
# JSON stream to one file for all their calls, so a note's [] could not stand
# for one of them: no note reaches them, since each call runs only for a region
# where the listing holds its service's assets (Memorystore's has guards, the
# other two's region loops), which api_unlisted then refuses, so their
# disabled answer fails the step as any failure does.
api_read() {
  api_want=$1
  shift
  api_json=
  for api_arg in "$@"; do
    case $api_arg in
      --format=json\(*)
        api_json=1
        break
        ;;
    esac
  done
  api_status=0
  if [ -z "$api_json" ]; then
    "$@" || api_status=$?
    return "$api_status"
  fi
  { api_err=$(in_assignment; "$@" 2>&1 1>&5 5>&-) || api_status=$?; } 5>&1
  if [ "$api_status" = 0 ]; then
    if [ -n "$api_err" ]; then
      printf '%s\n' "$api_err" >&2
    fi
    return 0
  fi
  if api_disabled_service "$api_err" && [ "$api_service" = "$api_want" ] && api_unlisted "$api_want"; then
    step_note "the $api_service API is not enabled in $project: none collected"
    printf '[]\n'
    return 0
  fi
  printf '%s\n' "$api_err" >&2
  return "$api_status"
}

`

const gcpHead = `#!/usr/bin/env bash
# shift2eu-inventory-gcp.sh builds a shift2eu inventory of a GCP project.
#
# Generated by ci/inventoryscripts (make inventory-scripts) from the inventory
# guide, docs/guide/inventory.md (its sections "Collect from GCP" and "Build
# the GCP inventory"), with the program docs/guide/inventory/gcp.jq embedded
# below. Do not edit it by hand: change the guide or the program and generate
# it again (PRD #828, ADR 0056).
#
# Every command it runs with the gcloud CLI only lists, describes, gets or
# queries. It reads no credential: the gcloud CLI signs in through its own
# credentials. It writes only under --out and in one temporary directory for
# the program, which it removes on exit, and what it writes is readable by you
# alone (umask 077). Run it with --help.
set -eu
set -o pipefail
umask 077

script=shift2eu-inventory-gcp.sh
guide=https://github.com/timothymamo/shift2eu/blob/main/docs/guide/inventory.md

usage() {
  cat <<'USAGE'
Usage: shift2eu-inventory-gcp.sh [--project <id>] [--out <dir>] [--keep-raw] [--with-optional]

Builds a shift2eu inventory of a GCP project. It runs the read-only commands
of the inventory guide's "Collect from GCP" section, builds
<out>/gcp.inventory.json with the guide's program gcp.jq, embedded in this
script, and deletes the raw output unless --keep-raw is given. Every command
it runs with the gcloud CLI only lists, describes, gets or queries: it
creates, changes, deletes or tags nothing in your project.

Options:
  --project <id>    The project to collect. Default: the project your CLI is
                    set to, which it prints.
  --out <dir>       Where the raw output and the inventory go; default
                    inventories. The raw output goes to <dir>/gcp/.
  --keep-raw        Keep the raw output, <dir>/gcp/, after the build.
  --with-optional   Also run the command the guide marks optional: the Cloud
                    DNS routed record sets (dns-routing).
  --help            Print this help.

It needs the gcloud CLI, signed in as you normally sign in, and jq. Google
Cloud Shell has both, signed in: the easy route. On Windows, run it in WSL.
The permissions its commands need are in the guide:
  https://github.com/timothymamo/shift2eu/blob/main/docs/guide/inventory.md#gcp-permissions

Exit status: 0 built; 1 built, but a step failed (stderr names it); 2 usage,
or no project; 3 a tool is missing; 4 the CLI's reads failed (the sign-in);
5 the build or the inventory's write failed (the raw output is then kept).
What it writes is readable by you alone.
USAGE
}

`

const gcpValidate = `# project_name reports whether its argument can be a project's ID: never
# empty, never an option, and only the characters an ID holds (a
# domain-scoped ID holds a . and a :).
project_name() {
  case $1 in
    '' | -* | *[!a-z0-9.:-]*) return 1 ;;
  esac
}

`

const gcpStepsComment = `# The collect steps: the commands of the guide's "Collect from GCP" section,
# in its order, one function each, run with project and out set, each by
# run_step. A step's statements are not chained with &&: run_step's ERR trap
# ends the step at its first failed statement, so a later statement runs only
# after the earlier ones succeeded. A loop runs in a subshell whose status is
# ignored, so a failed call in it marks the step, and the loop and the step go
# on. The guide's
# helper function follows them, defined once, so every step has it.
`

const gcpOptionCases = `    --project)
      if [ "$#" -lt 2 ]; then
        usage_error "--project needs a value"
      fi
      if has_control "$2"; then
        usage_error "--project holds a control character: pass the project ID alone"
      fi
      if ! project_name "$2"; then
        usage_error "--project $2 is no project ID"
      fi
      project=$2
      shift 2
      ;;
`

const gcpTools = `# Tools.
say "checking the tools: the gcloud CLI and jq"
if ! command -v jq > /dev/null 2>&1; then
  say "jq is not on PATH: install it, as the guide's Before you start asks ($guide#before-you-start)"
  exit 3
fi
cli="gcloud"
if ! command -v "$cli" > /dev/null 2>&1; then
  say "the gcloud CLI is not on PATH: install the Google Cloud CLI, as the guide's Before you start asks ($guide#before-you-start)"
  exit 3
fi

`

const gcpCollect = `# The project: --project, or the one the CLI is set to, a local read.
if [ -z "$project" ]; then
  say "reading the project your CLI is set to with gcloud config get-value project"
  project=$(gcloud config get-value project 2> /dev/null) || project=
  if [ -z "$project" ]; then
    usage_error "no project: your CLI is set to none, so pass --project <id>"
  fi
  if has_control "$project"; then
    usage_error "the project gcloud config get-value project named holds a control character: pass --project <id>"
  fi
  if ! project_name "$project"; then
    usage_error "your CLI is set to the project $project, which is no project ID: pass --project <id>"
  fi
fi
say "the project: $project"

# Sign-in, which also proves the project readable.
#
# Of its answer the run keeps the project's number alone, digits only, never
# printed: api_read proves with it that an API's not enabled answer is about
# this project (issue #871). A sign-in answer without one fails nothing, but no
# not enabled answer is then proven, so each fails its step.
say "checking the sign-in with gcloud projects describe $project, its answer discarded but for the project's number"
if ! project_answer=$(show_call gcloud projects describe "$project" --quiet --format=json); then
  say "gcloud projects describe $project failed: the CLI is not signed in, or may not read the project; sign in as you normally do; the permissions are at $guide#gcp-permissions"
  exit 4
fi
project_number=$(printf '%s\n' "$project_answer" | jq -r '.projectNumber? | select(type == "string" or type == "number") | tostring' 2> /dev/null) || project_number=
project_answer=
case $project_number in
  '' | *[!0-9]*) project_number= ;;
esac

# Collect.
if [ "$with_optional" = 0 ]; then
{{SKIPPED}}fi

collect_steps() {
{{CALLS}}}

out="$raw"
say "collecting the project $project into $raw"
collect_steps

`
