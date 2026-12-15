#!/usr/bin/env bash
# pin-paths-changed.sh <pattern>... (issue #1011): the shared decision step of the pin checks that run on
# every pull request so they can be required (cosign-pin.yml, infra-tools.yml), but download release
# assets only when a pull request touches what they check. It is claude-code-pin.yml's step "Decide
# whether this change touches the Claude Code pin" with the paths as arguments.
#
# It writes exactly one line to the file GITHUB_OUTPUT names: pin=false when the change touches none of
# the paths matching a <pattern>, pin=true otherwise, and the workflow guards every later step with
# if: steps.changes.outputs.pin != 'false'. A pattern is a bash pattern, in which * crosses /, so infra/*
# matches infra/site/main.tf too, as a push filter's infra/** does. The step that runs it single-quotes
# every pattern argument, so the shell hands the pattern itself, not the files it matches in the checkout.
#
# actions/checkout checks a pull request out as its merge commit refs/pull/<n>/merge, two commits deep
# (fetch-depth: 2): its first parent is main before the merge and its second the pull request's head, so
# git diff HEAD^1 HEAD is exactly what merging the pull request changes on main. The script trusts neither
# the parent count nor their order alone: it reads the head's sha from the event file (jq on
# GITHUB_EVENT_PATH) and requires it to be HEAD's second parent, since parents the other way round would
# diff what main added instead. It diffs with git, not with the API's file list: no token scope, no
# pagination, no file cap, no network call, and the very tree the check then runs on.
#
# It fails closed. It writes pin=false only on GITHUB_EVENT_NAME exactly pull_request, a HEAD that is a
# merge commit with exactly two parents, the second the event's head, and a git diff that succeeded and
# listed no matching path. Every other case writes pin=true or exits non-zero: no pattern, an unset or
# empty GITHUB_OUTPUT, and on a pull request a missing event file or one naming no head sha, an empty one
# or one that is no 40- or 64-digit lower-case hex object name. A missing
# or garbled output then runs the check too (the guard is != 'false'), and a failing step fails the job.
#
# It never prints a path or a value of the event: a changed path could hold a newline and a workflow
# command (::), so its lines are fixed text.
set -euo pipefail

if [ "$#" -eq 0 ]; then
  echo "pin-paths-changed.sh: no path pattern given" >&2
  exit 2
fi
if [ -z "${GITHUB_OUTPUT:-}" ]; then
  echo "pin-paths-changed.sh: GITHUB_OUTPUT is unset or empty" >&2
  exit 2
fi

# decide <true|false> <message>: the one line of output, and the script's end.
decide() {
  echo "$2"
  echo "pin=$1" >> "$GITHUB_OUTPUT"
  exit 0
}

if [ "${GITHUB_EVENT_NAME:-}" != pull_request ]; then
  decide true "Not a pull_request event: checking the pin."
fi

# HEAD must be the pull request's merge commit: itself and exactly two parents.
read -r -a commits <<< "$(git rev-list --parents -n 1 HEAD)"
if [ "${#commits[@]}" -ne 3 ]; then
  decide true "HEAD is no merge commit with two parents: checking the pin."
fi

# The parents in the order the diff needs: the second must be the pull request's head, as the runner's
# event file names it, so HEAD^1 is main. A bare assignment, so a missing file or a failing jq (no sha,
# jq -e) fails the script.
head="$(jq -er .pull_request.head.sha "${GITHUB_EVENT_PATH:?GITHUB_EVENT_PATH is unset or empty}")"
# jq -e accepts an empty string: refuse anything but a full object name explicitly.
if ! [[ $head =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]; then
  echo "pin-paths-changed.sh: the event file names no valid pull request head sha" >&2
  exit 2
fi
if [ "${commits[2]}" != "$head" ]; then
  decide true "HEAD's second parent is not the pull request's head: checking the pin."
fi

# The diff goes to a file first, so a failing git diff fails the script (set -e) instead of handing the
# loop an empty list, as a process substitution would. The file lives in the checkout's git directory,
# which the runner discards with the checkout.
changed="$(git rev-parse --absolute-git-dir)/pin-paths-changes"
git diff --no-renames --name-only -z HEAD^1 HEAD > "$changed"

# NUL-separated names: no quote or newline in a name can hide a path, and --no-renames lists the old path
# of a rename too.
while IFS= read -r -d '' path || [ -n "$path" ]; do
  for pattern in "$@"; do
    # shellcheck disable=SC2053 # unquoted on the right on purpose: a pattern, in which * crosses /
    if [[ $path == $pattern ]]; then
      decide true "This change touches a pinned path: checking the pin."
    fi
  done
done < "$changed"

decide false "The pinned paths are unchanged: the check downloads nothing."
