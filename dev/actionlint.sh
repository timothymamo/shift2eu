#!/usr/bin/env bash
# Runs actionlint on .github/workflows, for make lint-core and CI (issue #164,
# docs/adr/0022-lint-shell-scripts-and-workflows-with-shellcheck-and-actionlint.md).
#
# actionlint is kjanat/actionlint, the maintained fork of rhysd/actionlint whose release knows the
# ubuntu-26.04 runner label the scheduled audit runs on (issue #576, docs/adr/0057's amendment), with no
# config file: the refusal below stays. It is the release pinned below: on first use the script downloads its archive for this platform,
# checks it against the pinned SHA-256 and caches the binary under .cache/actionlint/<version>/ (git-ignored),
# so nothing builds it and nothing is installed outside the repository (docs/adr/0057, which replaces the
# tools/go.mod pin of ADR 0022). A digest that does not match stops the run and caches nothing. Renovate bumps
# the version and the four digests in one PR (the "# renovate:" comments, CLAUDE.md rule 7,
# .github/renovate.json5).
#
# actionlint hands every run: script to the shellcheck binary, and runs it with --norc (rule_shellcheck.go in
# kjanat/actionlint v1.17.1, runShellcheck), so no .shellcheckrc changes what it reports; the shellcheck it starts inherits this
# environment, and --norc does not stop SHELLCHECK_OPTS, whose words shellcheck puts before its own
# arguments, so the script unsets it. Given a shellcheck it cannot run, actionlint disables that check and
# still passes, so this script resolves the shellcheck first, fails loudly without it, and hands actionlint
# the path it found: the pinned one the VM's template in ~/agents-host installs, or ci.yml's in CI.
#
# actionlint reads .github/actionlint.yaml or .github/actionlint.yml whenever one exists, tracked or not,
# and such a file can ignore whole rules, so an untracked one would make a native run report less than
# CI's. test/lint refuses a tracked one; this script refuses one that merely exists. Passing actionlint a
# -config-file of our own instead would not do: v1.17.1 still parses the repository's file when it finds
# the project (project.go's findProject, config.go's loadRepoConfig), and a refusal says why the run stopped where an override would hide the file.
#
# Usage: dev/actionlint.sh   (from the repository root, where make runs it)
set -euo pipefail

# renovate: datasource=github-releases depName=kjanat/actionlint
version="v1.17.1"
# SHA-256 of actionlint_<version>_<os>_<arch>.tar.gz, from the release's checksums file.
# renovate: datasource=github-release-attachments depName=kjanat/actionlint digestVersion=v1.17.1
sha256_linux_amd64="6bfe0f49f0e108b9b23732baf7de63bfa4d89174fa40f9cb98feb9676df3318f"
# renovate: datasource=github-release-attachments depName=kjanat/actionlint digestVersion=v1.17.1
sha256_linux_arm64="81fa498f30f5dfadcc87fff0ff073281703fc56e9b50bc523b415c69aef0cccc"
# renovate: datasource=github-release-attachments depName=kjanat/actionlint digestVersion=v1.17.1
sha256_darwin_amd64="5f7c36a84ba0a1dabfa3f7c50e784db610dba459c9ed4a84d388aa8fc74263c7"
# renovate: datasource=github-release-attachments depName=kjanat/actionlint digestVersion=v1.17.1
sha256_darwin_arm64="c19eed4942963cf37dd058dd5ad3871ad2c655062234de539cabc8405ad27342"

die() {
  echo >&2 "actionlint: $*"
  exit 1
}

unset SHELLCHECK_OPTS

for config in .github/actionlint.yaml .github/actionlint.yml; do
  if [ -e "${config}" ] || [ -L "${config}" ]; then
    die "${config} exists: it can silence actionlint's checks, so make lint-core does not run with it; remove it"
  fi
done

if ! shellcheck_path="$(command -v shellcheck)" || [ ! -x "${shellcheck_path}" ]; then
  die "shellcheck is not installed: report it to the maintainer (docs/dev-environment.md, docs/contributing/development.md)"
fi

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) die "no pinned release for $(uname -s)" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "no pinned release for $(uname -m)" ;;
esac
case "${os}_${arch}" in
linux_amd64) want="${sha256_linux_amd64}" ;;
linux_arm64) want="${sha256_linux_arm64}" ;;
darwin_amd64) want="${sha256_darwin_amd64}" ;;
darwin_arm64) want="${sha256_darwin_arm64}" ;;
esac

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

cache=".cache/actionlint/${version}"
bin="${cache}/actionlint"
if [ ! -x "${bin}" ]; then
  asset="actionlint_${version#v}_${os}_${arch}.tar.gz"
  mkdir -p "${cache}"
  # Downloaded and unpacked in a directory of its own beside the cache, moved into place only once checked,
  # so an interrupted or failed run never leaves a binary another run would trust.
  work="$(mktemp -d "${cache}/.download.XXXXXX")"
  trap 'rm -rf "${work}"' EXIT
  echo >&2 "actionlint: downloading ${asset} (${version}) into ${cache}"
  curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 20 --max-time 120 --retry 3 --retry-max-time 120 -o "${work}/${asset}" \
    "https://github.com/kjanat/actionlint/releases/download/${version}/${asset}" ||
    die "could not download ${asset}"
  got="$(sha256 "${work}/${asset}")"
  [ "${got}" = "${want}" ] ||
    die "${asset}: SHA-256 ${got} does not match the pinned ${want}; nothing cached"
  tar -xzf "${work}/${asset}" -C "${work}" actionlint
  chmod 0755 "${work}/actionlint"
  mv -f "${work}/actionlint" "${bin}"
  rm -rf "${work}"
  trap - EXIT
fi

exec "${bin}" -shellcheck="${shellcheck_path}"
