#!/usr/bin/env bash
# Regenerates the PDF report's embedded subset fonts, for make pdf-fonts (PRD #891 milestone 3, decision 3):
# internal/adapter/report/pdfreport/fontdata_generated.go and the fonts' licences beside it,
# internal/adapter/report/pdfreport/fonts/{Arimo,Cousine}-OFL.txt. dev/pdf-fonts/generate.py's docstring says
# what the subset keeps and why.
#
# The pins: dev/pdf-fonts/pins.sh holds the source fonts', the licences' and the fonttools wheel's URLs and
# SHA-256s (it says why they live there and which Renovate bumps); mk/shift2eu.mk holds the Python image the
# generator runs in, by tag and digest, which make passes as PDF_FONTS_PYTHON_IMAGE.
#
# Every download goes into a fresh directory of its own (mktemp -d under .cache/pdf-fonts/, git-ignored),
# is checked against its SHA-256 there and only then moved into the cache, so an interrupted or failed run
# never leaves a file another run would trust. Cached files are checked again on every run. The generator
# is the repository's own; the fonttools wheel is downloaded code, put on the generator's sys.path as a
# library (zipimport), and it runs only inside the isolated container below, never on the host.
#
# The generator gets the pins too, the fonttools version and every input's name and SHA-256 from pins.sh,
# checks the files it reads against them and writes them into the generated file's header comment
# ("// fonttools <version>", then "// input <name> <sha256>" per font, licence and the wheel, in that
# order), so a test can hold the generated file to pins.sh.
#
# The generator runs in the pinned Python image with no network, a read-only root file system, every
# capability dropped, no-new-privileges and the caller's uid and gid; its three mounts (the generator, the
# fonts and the wheel, each in its own directory) are read-only, and it writes the Go file to standard
# output. python3 -I keeps the environment, the user site and the script's directory off sys.path. The
# output must be byte-reproducible: the script runs the generator twice and writes nothing unless both
# outputs are equal.
#
# DOCKER names the container CLI: docker, or nerdctl (the VM's, /usr/local/nerdctl/bin/nerdctl); make passes
# the one make test-pdfua uses.
#
# Usage: DOCKER=<docker|nerdctl> PDF_FONTS_PYTHON_IMAGE=<image> dev/pdf-fonts.sh
#        (from the repository root, where make pdf-fonts runs it)
set -euo pipefail

die() {
  echo >&2 "pdf-fonts: $*"
  exit 1
}

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
generator_dir="${here}/pdf-fonts"
# shellcheck source=dev/pdf-fonts/pins.sh
. "${generator_dir}/pins.sh"

out_dir="internal/adapter/report/pdfreport"
out_go="${out_dir}/fontdata_generated.go"
out_licences="${out_dir}/fonts"

[ -n "${DOCKER:-}" ] || die "DOCKER is not set: run make pdf-fonts"
[ -n "${PDF_FONTS_PYTHON_IMAGE:-}" ] || die "PDF_FONTS_PYTHON_IMAGE is not set: run make pdf-fonts"
command -v "${DOCKER}" >/dev/null 2>&1 || die "${DOCKER} is not installed: the generator runs in ${PDF_FONTS_PYTHON_IMAGE}"
[ -f "${out_dir}/doc.go" ] || die "run it from the repository root"

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

cache=".cache/pdf-fonts"
fonts_dir="${cache}/fonts"
licences_dir="${cache}/licences"
wheel_dir="${cache}/fonttools-${fonttools_version}"
mkdir -p "${fonts_dir}" "${licences_dir}" "${wheel_dir}"

work=
trap 'if [ -n "${work}" ]; then rm -rf "${work}"; fi' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
work="$(mktemp -d "${cache}/.work.XXXXXX")"

# fetch <directory> <name> <url> <sha256>: <directory>/<name> holds the pinned file afterwards.
fetch() {
  local dir="$1" name="$2" url="$3" want="$4" got download
  if [ -f "${dir}/${name}" ]; then
    got="$(sha256 "${dir}/${name}")"
    [ "${got}" = "${want}" ] ||
      die "${dir}/${name}: SHA-256 ${got} does not match the pinned ${want}; remove ${cache} and run again"
    return
  fi
  download="$(mktemp -d "${work}/download.XXXXXX")"
  echo >&2 "pdf-fonts: downloading ${name}"
  curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 20 --max-time 120 --retry 3 --retry-max-time 120 \
    -o "${download}/${name}" "${url}" || die "could not download ${url}"
  got="$(sha256 "${download}/${name}")"
  [ "${got}" = "${want}" ] || die "${url}: SHA-256 ${got} does not match the pinned ${want}; nothing cached"
  chmod 0644 "${download}/${name}"
  mv -f "${download}/${name}" "${dir}/${name}"
}

for entry in "${pin_fonts[@]}"; do
  read -r name url want <<<"${entry}"
  fetch "${fonts_dir}" "${name}" "${url}" "${want}"
done
for entry in "${pin_licences[@]}"; do
  read -r name url want <<<"${entry}"
  fetch "${licences_dir}" "${name}" "${url}" "${want}"
done
wheel="fonttools-${fonttools_version}-py3-none-any.whl"
fetch "${wheel_dir}" "${wheel}" "https://files.pythonhosted.org/packages/py3/f/fonttools/${wheel}" "${fonttools_sha256}"

abs() { (cd "$1" && pwd); }

# The generator's pin arguments: <name>=<sha256> for every font, every licence and the wheel.
pins=()
for entry in "${pin_fonts[@]}" "${pin_licences[@]}"; do
  read -r name _ want <<<"${entry}"
  pins+=("${name}=${want}")
done
pins+=("${wheel}=${fonttools_sha256}")

generate() {
  "${DOCKER}" run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
    --user "$(id -u):$(id -g)" \
    -v "${generator_dir}:/generator:ro" \
    -v "$(abs "${fonts_dir}"):/fonts:ro" \
    -v "$(abs "${wheel_dir}"):/fonttools:ro" \
    "${PDF_FONTS_PYTHON_IMAGE}" python3 -I /generator/generate.py "/fonttools/${wheel}" /fonts \
    "${fonttools_version}" "${pins[@]}" >"$1"
}

generate "${work}/first.go"
generate "${work}/second.go"
cmp -s "${work}/first.go" "${work}/second.go" ||
  die "two runs of the generator wrote different Go files: the output is not reproducible; nothing written"

mkdir -p "${out_licences}"
for entry in "${pin_licences[@]}"; do
  read -r name _ _ <<<"${entry}"
  cp "${licences_dir}/${name}" "${out_licences}/${name}"
done
mv -f "${work}/first.go" "${out_go}"
echo >&2 "pdf-fonts: wrote ${out_go} (SHA-256 $(sha256 "${out_go}")) and the licences under ${out_licences}"
