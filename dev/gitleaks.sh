#!/usr/bin/env bash
# Scans the repository's git history for secrets with gitleaks, for make lint-core and the Security workflow.
#
# gitleaks is the release pinned below: on first use the script downloads its archive for this platform,
# checks it against the pinned SHA-256 and caches the binary under .cache/gitleaks/<version>/ (git-ignored),
# so nothing builds it and nothing is installed outside the repository (docs/adr/0057). A digest that
# does not match stops the run and caches nothing. Renovate bumps the version and the four digests in one PR
# (the "# renovate:" comments, CLAUDE.md rule 7, .github/renovate.json5).
#
# It runs gitleaks git, which reads every commit git can reach from this checkout (CI checks out the whole
# history for it), with --redact, so a finding names the file, the line, the commit and the rule but never
# prints the secret itself into a log. A known false positive goes into .gitleaksignore by its fingerprint,
# with a comment saying why it is not a secret.
#
# Usage: dev/gitleaks.sh   (from the repository root, where make runs it)
set -euo pipefail

# renovate: datasource=github-releases depName=gitleaks/gitleaks
version="v8.30.1"
# SHA-256 of gitleaks_<version>_<os>_<arch>.tar.gz, from the release's checksums file (x64 is amd64).
# renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.1
sha256_linux_amd64="551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb"
# renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.1
sha256_linux_arm64="e4a487ee7ccd7d3a7f7ec08657610aa3606637dab924210b3aee62570fb4b080"
# renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.1
sha256_darwin_amd64="dfe101a4db2255fc85120ac7f3d25e4342c3c20cf749f2c20a18081af1952709"
# renovate: datasource=github-release-attachments depName=gitleaks/gitleaks digestVersion=v8.30.1
sha256_darwin_arm64="b40ab0ae55c505963e365f271a8d3846efbc170aa17f2607f13df610a9aeb6a5"

die() {
  echo >&2 "gitleaks: $*"
  exit 1
}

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
asset_arch="${arch/amd64/x64}"

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

cache=".cache/gitleaks/${version}"
bin="${cache}/gitleaks"
if [ ! -x "${bin}" ]; then
  asset="gitleaks_${version#v}_${os}_${asset_arch}.tar.gz"
  mkdir -p "${cache}"
  # Downloaded and unpacked in a directory of its own beside the cache, moved into place only once checked,
  # so an interrupted or failed run never leaves a binary another run would trust.
  work="$(mktemp -d "${cache}/.download.XXXXXX")"
  trap 'rm -rf "${work}"' EXIT
  echo >&2 "gitleaks: downloading ${asset} (${version}) into ${cache}"
  curl -fsSL --retry 3 -o "${work}/${asset}" \
    "https://github.com/gitleaks/gitleaks/releases/download/${version}/${asset}" ||
    die "could not download ${asset}"
  got="$(sha256 "${work}/${asset}")"
  [ "${got}" = "${want}" ] ||
    die "${asset}: SHA-256 ${got} does not match the pinned ${want}; nothing cached"
  tar -xzf "${work}/${asset}" -C "${work}" gitleaks
  chmod 0755 "${work}/gitleaks"
  mv -f "${work}/gitleaks" "${bin}"
  rm -rf "${work}"
  trap - EXIT
fi

exec "${bin}" git --redact --no-banner .
