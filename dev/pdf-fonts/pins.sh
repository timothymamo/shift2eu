# shellcheck shell=bash
# shellcheck disable=SC2034 # every variable here is read by dev/pdf-fonts.sh, which sources this file
#
# The pins of make pdf-fonts' downloads (PRD #891 milestone 3, decision 3), which dev/pdf-fonts.sh sources;
# the Python image the generator runs in is pinned in mk/shift2eu.mk (PDF_FONTS_PYTHON_IMAGE), beside the
# other container images.
#
# - The source fonts, Arimo Regular and Bold and Cousine Regular, and their SIL OFL 1.1 texts (no Reserved
#   Font Name), from the googlefonts repositories at a fixed commit, each by URL and SHA-256. They carry no
#   Renovate comment on purpose: a new font release changes the advance widths the writer's width tables
#   must equal, so it is a deliberate change made here by hand and checked against fonts.go, never a bot's
#   bump.
# - The fonttools wheel, pure Python (py3-none-any), from PyPI by version and SHA-256. Renovate bumps the
#   version; the same PR must update fonttools_sha256 from PyPI's page for the new wheel, and until it does
#   make pdf-fonts refuses the download.
#
# This file sits outside dev/*.sh on purpose: the digest audit (test/lint's
# TestEveryPinnedDigestIsReadByOneRenovateManager) wants every SHA-256 there to be one Renovate updates, and
# these are not.

arimo_base="https://raw.githubusercontent.com/googlefonts/Arimo/22e482e2ce0ebb2e6f88ba49d029d60f558d5d67"
cousine_base="https://raw.githubusercontent.com/googlefonts/Cousine/c0fbdb438443968c884a5c13f5f9bee916a7f89b"

# The fonts: local name, URL, SHA-256.
pin_fonts=(
  "Arimo-Regular.ttf ${arimo_base}/fonts/ttf/Arimo-Regular.ttf 41b22bc8f0b51f932825d37bc55b5eb6ba67dfe599a626e4aff2b43b624f9f8c"
  "Arimo-Bold.ttf ${arimo_base}/fonts/ttf/Arimo-Bold.ttf d7a8b187cf8444d4cfee102e8eae9e3043682fd5106d5d33ed677fe268a0e2ba"
  "Cousine-Regular.ttf ${cousine_base}/fonts/ttf/Cousine-Regular.ttf 5a57f0184000371cb22fe3fcea4c500354cab1a69efaf7beaf3e6eca6ecfefea"
)

# The licences: the name they get beside the generated file, URL, SHA-256.
pin_licences=(
  "Arimo-OFL.txt ${arimo_base}/OFL.txt c46fda6859efb80c0a3c1faa868908a3d2fcb26eb7fd9602d73bebeec21bca3a"
  "Cousine-OFL.txt ${cousine_base}/OFL.txt b81c4d4dc0a9f72c9155e78187316e016e2012a8102468804173dc61468b906d"
)

# renovate: datasource=pypi depName=fonttools
fonttools_version="4.69.1"
# SHA-256 of fonttools-<version>-py3-none-any.whl, from PyPI.
fonttools_sha256="20e9dfac71694d9eeae48bb53c877bdf43b914794d69a769940728a1929cc835"
