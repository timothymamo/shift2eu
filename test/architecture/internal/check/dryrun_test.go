package check_test

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// The dry-run fixtures, built from the repository's workflows: the cases below
// change one part of them. ciDryRun takes ci.yml's pins and releaseDryRun
// release.yml's, so a Renovate update that moves a pin in one workflow alone
// fails the cases that compare the two on purpose: the workflows have drifted
// apart, and TestDryRunMirrorsTheRepositoryWorkflows names the drift.
var (
	ciDryRun      = ciDryRunFrom(repoCI)
	releaseDryRun = releaseDryRunFrom(repoRelease)
)

// ciDryRunFrom returns ciDryRunTemplate with the pins of ci, a ci.yml.
func ciDryRunFrom(ci []byte) string {
	return pinsOf(ci).expand(ciDryRunTemplate)
}

// releaseDryRunFrom returns releaseDryRunTemplate with the pins of release, a
// release.yml.
func releaseDryRunFrom(release []byte) string {
	return pinsOf(release).expand(releaseDryRunTemplate)
}

// ciDryRunTemplate is the part of .github/workflows/ci.yml the dry-run checks
// read: the image job (the dry run of release.yml's image and sbom jobs, with
// the release's latest and tag rules run on sample tags in place of the pushed
// one, the release's build settings written to an OCI archive, and the SBOM of
// the built image), the test job's build of the site's bundle and of the
// release's archives, and the browser job's build, unpack and smoke test of the
// site's bundle, the release's own path to a real Chromium (PRD #297 milestone
// 3). Its pins are placeholders (workflowPins).
const ciDryRunTemplate = `name: CI

on:
  pull_request:

jobs:
  test-tools:
    name: Test tools and builds
    runs-on: ubuntu-latest
    steps:
      # The site's bundle, built the way the release's site job builds it: the
      # snapshot below lists it in checksums.txt only when it is there, and the
      # archive check runs after it (PRD #297 milestone 3, issue #147).
      - name: The site's bundle
        run: make site
      # The two programs the release's site-programs job builds, so every pull
      # request builds what the release builds (PRD #297 milestone 3).
      - name: The site's programs
        run: make site-programs
      - name: Each archive holds its own binary
        run: .github/scripts/verify-archives.sh
  browser:
    name: Browser smoke test
    runs-on: ubuntu-latest
    steps:
      - uses: {{pin actions/checkout}}
        with:
          persist-credentials: false
      - uses: {{pin actions/setup-go}}
        with:
          go-version-file: go.mod
          cache: false
      # The release's path to a real Chromium, on the bundle make site builds
      # here (PRD #297 milestone 3): release.yml's site-browser job builds the
      # bundle, unpacks its archive into bin/release-bundle and smoke-tests that
      # directory, so a pull request runs the release's own path rather than one
      # the recipe builds for itself.
      - name: Build the site's bundle
        run: make site
      # Release.yml's step without its digest check, which reads the site job's
      # output, a job CI does not have, and with the archive under the untagged
      # build's version: make site alone names it dev.
      - name: Unpack the site's bundle
        run: |
          set -euo pipefail
          mkdir bin/release-bundle
          tar -xzf "bin/shift2eu-site_dev.tar.gz" -C bin/release-bundle
      - name: Smoke test the site's bundle in a headless Chromium
        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle
  image:
    name: Container image
    runs-on: ubuntu-latest
    env:
      BUILDKIT_VERSION: {{image moby/buildkit}}
    steps:
      - uses: {{pin docker/setup-buildx-action}}
        with:
          driver-opts: image=moby/buildkit:${{ env.BUILDKIT_VERSION }}
      - name: Latest for sample tags, as release.yml decides it
        id: latest
        run: |
          # $1 is the pushed tag, the rest every tag merged into main.
          decide() {
            TAG="$1"
            shift
            highest="$(printf '%s\n' "$@" | sed -nE '/^v[0-9]+\.[0-9]+\.[0-9]+$/p' | sort -V | tail -n 1)"
            latest=false
            if [ "$TAG" = "$highest" ]; then latest=true; fi
            echo "$latest"
          }
          {
            echo "highest=$(decide v1.2.3 v1.1.0 v1.2.2 v1.2.3 v1.3.0-rc.1)"
          } >> "$GITHUB_OUTPUT"
      - name: Whether each sample tag is a release, as release.yml decides it
        id: release-flags
        run: |
          # A tag is a release, and gets X.Y, when it carries no '-', as
          # release.yml's enable= decides it.
          is_release() {
            case "$1" in
              *-*) echo false ;;
              *) echo true ;;
            esac
          }
          {
            echo "release=$(is_release v1.2.3)"
            echo "older=$(is_release v1.2.3)"
            echo "prerelease=$(is_release v1.2.3-rc.1)"
          } >> "$GITHUB_OUTPUT"
      - name: Image tags for a sample release tag, the highest
        uses: {{pin docker/metadata-action}}
        with:
          images: ghcr.io/timothymamo/shift2eu
          flavor: latest=${{ steps.latest.outputs.highest }}
          tags: |
            type=semver,pattern={{raw}},value=v1.2.3
            type=semver,pattern={{major}}.{{minor}},value=v1.2.3,enable=${{ steps.release-flags.outputs.release }}
      - name: Build linux/amd64 and linux/arm64
        uses: {{pin docker/build-push-action}}
        with:
          context: .
          platforms: linux/amd64,linux/arm64
          push: false
          outputs: type=oci,dest=${{ runner.temp }}/shift2eu.oci.tar
          annotations: index:org.opencontainers.image.source=https://github.com/timothymamo/shift2eu
          provenance: false
          sbom: false
      - name: Load linux/amd64 for the smoke test
        uses: {{pin docker/build-push-action}}
        with:
          context: .
          platforms: linux/amd64
          load: true
      - name: SBOM of the built image
        uses: {{pin anchore/sbom-action}}
        with:
          image: oci-archive:${{ runner.temp }}/shift2eu.oci.tar
          format: spdx-json
          output-file: ${{ runner.temp }}/shift2eu.spdx.json
          syft-version: {{release syft}}
      # release.yml's verify job runs the published image the same way, so the
      # dry run runs the image it built the same way, on the runner alone.
      - name: Smoke test the CLI image, read-only root filesystem, no network
        run: |
          docker run --rm --read-only --network none "$IMAGE" version | tee version.txt
`

// releaseDryRunTemplate is the latest, image, sbom, site-browser and verify
// jobs of .github/workflows/release.yml as far as the dry run checks them: the
// latest decision on the release tags on main, made once in a job of its own
// (issue #173) that the image jobs read, the BuildKit image by exact release and
// index digest, the pins, the tag rules on github.ref_name, the build settings,
// the SPDX SBOM with an exact syft, the smoke test of the release's own bundle
// (PRD #297 milestone 3), and the container run of each published image. Its
// pins are placeholders (workflowPins).
const releaseDryRunTemplate = `name: Release

on:
  push:
    tags: ["v*.*.*"]

jobs:
  latest:
    name: Latest
    needs: test
    runs-on: ubuntu-latest
    permissions:
      contents: read # check out the repository
    outputs:
      latest: ${{ steps.decide.outputs.latest }}
    steps:
      - uses: {{pin actions/checkout}}
        with:
          fetch-depth: 0
          persist-credentials: false
      - name: Decide whether the tag is the highest release tag on main
        id: decide
        env:
          TAG: ${{ github.ref_name }}
        run: |
          git rev-parse --verify --quiet refs/remotes/origin/main > /dev/null || {
            echo "origin/main is missing from the checkout" >&2
            exit 1
          }
          highest="$(git tag -l 'v*.*.*' --merged refs/remotes/origin/main | sed -nE '/^v[0-9]+\.[0-9]+\.[0-9]+$/p' | sort -V | tail -n 1)"
          latest=false
          if [ "$TAG" = "$highest" ]; then latest=true; fi
          echo "latest=$latest" >> "$GITHUB_OUTPUT"
  image:
    name: Container image
    needs: [test, goreleaser, latest]
    runs-on: ubuntu-latest
    steps:
      - name: Build arguments, as GoReleaser stamps them
        id: stamp
        env:
          TAG: ${{ github.ref_name }}
        run: |
          {
            echo "version=${TAG#v}"
            echo "commit=$(git rev-parse --short HEAD)"
            echo "date=$(TZ=UTC git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ)"
          } >> "$GITHUB_OUTPUT"
      - uses: {{pin docker/setup-buildx-action}}
        with:
          driver-opts: image=moby/buildkit:{{image moby/buildkit}}
      - name: Image tags
        uses: {{pin docker/metadata-action}}
        with:
          images: ghcr.io/timothymamo/shift2eu
          flavor: latest=${{ needs.latest.outputs.latest }}
          tags: |
            type=semver,pattern={{raw}}
            type=semver,pattern={{major}}.{{minor}},enable=${{ !contains(github.ref_name, '-') }}
      - name: Build and push linux/amd64 and linux/arm64
        uses: {{pin docker/build-push-action}}
        with:
          context: .
          platforms: linux/amd64,linux/arm64
          push: true
          annotations: index:org.opencontainers.image.source=https://github.com/timothymamo/shift2eu
          provenance: false
          sbom: false
  sbom:
    name: SBOM
    runs-on: ubuntu-latest
    steps:
      - uses: {{pin anchore/sbom-action}}
        with:
          image: registry:ghcr.io/timothymamo/shift2eu@${{ needs.image.outputs.digest }}
          format: spdx-json
          output-file: shift2eu.spdx.json
          syft-version: {{release syft}}
  # The smoke test of the release's bundle (PRD #297 milestone 3): the same
  # step CI's browser job runs, on the bundle make site built and that job
  # unpacked into bin/release-bundle, in that order.
  site-browser:
    name: Site browser smoke test
    runs-on: ubuntu-latest
    steps:
      - uses: {{pin actions/checkout}}
        with:
          persist-credentials: false
      - uses: {{pin actions/setup-go}}
        with:
          go-version-file: go.mod
          cache: false
      - name: Smoke test the release's bundle in a headless Chromium
        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle
  # The release's two site programs (PRD #297 milestone 3): the deploy program
  # and the live check, which the deploy and the live check run and CI builds
  # too, so a pull request builds what the release builds.
  site-programs:
    name: Site programs
    steps:
      - name: Build the site's programs
        run: make site-programs
  verify:
    name: Verify the published image
    runs-on: ubuntu-latest
    steps:
      - name: Verify the CLI image
        run: |
          DIGEST="$(docker buildx imagetools inspect "ghcr.io/timothymamo/shift2eu:$TAG" --format '{{.Manifest.Digest}}')"
          IMAGE="ghcr.io/timothymamo/shift2eu@$DIGEST"
          docker run --rm --read-only --network none "$IMAGE" version | tee version.txt
`

// mutate returns doc with old replaced by new, failing unless doc holds old
// exactly once, so that a case that mistypes the fixture cannot pass for the
// wrong reason.
func mutate(t *testing.T, doc, old, new string) string {
	t.Helper()

	if got := strings.Count(doc, old); got != 1 {
		t.Fatalf("the fixture holds %q %d times, want exactly once", old, got)
	}

	return strings.Replace(doc, old, new, 1)
}

// TestDryRunMirrorsRelease pins the review's finding of issue #72: ci.yml's
// image job is the dry run of release.yml's image and sbom jobs, the CLI
// image's, so it must
// fail the pull request when the release's build settings drift from it. What
// the two documents publish differ by design (push: true against an OCI
// archive, a real tag against a sample one, a registry image against an
// archive), so the check compares the fields the release's build and SBOM rest
// on: the latest decision too, whose step and whose highest-tag pipeline the
// dry run must have, on sample tags in place of the release's git tag -l. The
// release publishes the CLI's image alone, so a dry run that still builds,
// tags, reads or runs the HTTP API's image is refused (issue #393).
func TestDryRunMirrorsRelease(t *testing.T) {
	t.Parallel()

	// The pins the cases below drift, as the fixtures hold them, and the
	// values they drift to: each derived from the pin it replaces, so that a
	// Renovate update moves both and no case stops matching.
	syft := ciPins.expand("{{release syft}}")
	driftedSyft := nextRelease(t, syft)
	buildkit := ciPins.expand("{{image moby/buildkit}}")
	buildkitTag, buildkitDigest, _ := strings.Cut(buildkit, "@sha256:")
	driftedBuildkit := nextRelease(t, buildkitTag) + "@sha256:" + nextCommit(t, buildkitDigest)
	commit := func(action string) string { return ciPins.expand("{{commit " + action + "}}") }
	driftedCommit := func(action string) string { return action + "@" + nextCommit(t, ciPins.commitOf(action)) }

	tests := []struct {
		name    string
		ci      string
		release string
		// wantIn is a part of the message the check must return; "" means
		// none at all.
		wantIn string
		// wantAll are further parts of the message that must all appear
		// beside wantIn.
		wantAll []string
	}{
		{name: "the accepted pair", ci: ciDryRun, release: releaseDryRun},
		{
			// The same pair with CRLF line ends, which the reader tolerates.
			name:    "the accepted pair with CRLF line ends",
			ci:      strings.ReplaceAll(ciDryRun, "\n", "\r\n"),
			release: strings.ReplaceAll(releaseDryRun, "\n", "\r\n"),
		},

		// The build: the release's platforms, annotations and BuildKit's own
		// provenance and SBOM settings, compared on the step that builds what
		// the release publishes (not the ci's second, single-platform load for
		// the smoke test).
		{name: "a drifted platform", ci: mutate(t, ciDryRun, "          platforms: linux/amd64,linux/arm64\n", "          platforms: linux/amd64\n"), release: releaseDryRun, wantIn: `with: platforms is "linux/amd64", release.yml's`},
		{name: "a drifted annotation", ci: mutate(t, ciDryRun, "https://github.com/timothymamo/shift2eu", "https://example.com"), release: releaseDryRun, wantIn: "with: annotations is"},
		{name: "a drifted provenance", ci: mutate(t, ciDryRun, "          provenance: false\n", "          provenance: true\n"), release: releaseDryRun, wantIn: `with: provenance is "true"`},
		{name: "a drifted sbom setting", ci: mutate(t, ciDryRun, "          sbom: false\n", "          sbom: true\n"), release: releaseDryRun, wantIn: `with: sbom is "true"`},

		// The tags: the release's rules with a sample tag in place of
		// github.ref_name, and the same image name.
		{
			name:    "a drifted tag rule",
			ci:      mutate(t, ciDryRun, "type=semver,pattern={{major}}.{{minor}},value=v1.2.3", "type=semver,pattern={{major}},value=v1.2.3"),
			release: releaseDryRun,
			wantIn:  "with: tags are",
		},
		{
			name:    "a tag rule the release does not have",
			ci:      mutate(t, ciDryRun, "            type=semver,pattern={{raw}},value=v1.2.3\n", "            type=semver,pattern={{raw}},value=v1.2.3\n            type=ref,event=branch\n"),
			release: releaseDryRun,
			wantIn:  "with: tags are",
		},
		{name: "a drifted image name", ci: mutate(t, ciDryRun, "          images: ghcr.io/timothymamo/shift2eu\n", "          images: ghcr.io/example/shift2eu\n"), release: releaseDryRun, wantIn: `with: images is "ghcr.io/example/shift2eu"`},

		// The SBOM: the release's format and exact syft.
		{name: "a drifted syft version", ci: mutate(t, ciDryRun, "syft-version: "+syft, "syft-version: "+driftedSyft), release: releaseDryRun, wantIn: `with: syft-version is "` + driftedSyft + `"`},
		{name: "a drifted SBOM format", ci: mutate(t, ciDryRun, "          format: spdx-json\n", "          format: cyclonedx-json\n"), release: releaseDryRun, wantIn: `with: format is "cyclonedx-json"`},

		// The pins: the same commit for every action the two share, and the
		// same BuildKit image by tag and digest.
		{name: "a drifted metadata-action pin", ci: mutate(t, ciDryRun, commit("docker/metadata-action"), driftedCommit("docker/metadata-action")), release: releaseDryRun, wantIn: "docker/metadata-action runs at"},
		// The drifted pin's message names both commits, not the one ci.yml pins
		// alone: a check that named one of the two could not say which side of the
		// pair drifted (carry item 3).
		{
			name:    "a drifted build-push-action pin",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, commit("docker/build-push-action"), driftedCommit("docker/build-push-action")),
			wantIn:  " and at " + nextCommit(t, ciPins.commitOf("docker/build-push-action")),
		},
		{name: "a drifted sbom-action pin", ci: mutate(t, ciDryRun, commit("anchore/sbom-action"), driftedCommit("anchore/sbom-action")), release: releaseDryRun, wantIn: "anchore/sbom-action runs at"},
		{name: "a drifted setup-buildx-action pin", ci: ciDryRun, release: mutate(t, releaseDryRun, commit("docker/setup-buildx-action"), driftedCommit("docker/setup-buildx-action")), wantIn: "docker/setup-buildx-action runs at"},
		{name: "a drifted BuildKit image", ci: mutate(t, ciDryRun, buildkit, driftedBuildkit), release: releaseDryRun, wantIn: "the dry run must build with the release's moby/buildkit tag and digest"},

		// The one build the dry run compares is the one that does not load the
		// image: none left, or a second one, is refused rather than guessed at.
		{
			name:    "a multi-platform build that loads the image too",
			ci:      mutate(t, ciDryRun, "          outputs: type=oci,dest=${{ runner.temp }}/shift2eu.oci.tar\n", "          load: true\n          outputs: type=oci,dest=${{ runner.temp }}/shift2eu.oci.tar\n"),
			release: releaseDryRun,
			wantIn:  "load: true left out, for target: none, holds 0 docker/build-push-action steps, want exactly 1",
		},
		{
			name:    "a second build that does not load the image",
			ci:      mutate(t, ciDryRun, "      - name: Load linux/amd64 for the smoke test\n", "      - name: Build once more\n        uses: "+ciPins.expand("{{pin docker/build-push-action}}")+"\n        with:\n          context: .\n          platforms: linux/amd64,linux/arm64\n          push: false\n          outputs: type=oci,dest=${{ runner.temp }}/shift2eu-2.oci.tar\n      - name: Load linux/amd64 for the smoke test\n"),
			release: releaseDryRun,
			wantIn:  "load: true left out, for target: none, holds 2 docker/build-push-action steps, want exactly 1",
		},
		{
			// The load: true step is the dry run's own smoke test, not part of
			// what the release publishes: leaving it out leaves the one build.
			name:    "the dry run without its smoke-test load",
			ci:      mutate(t, ciDryRun, "      - name: Load linux/amd64 for the smoke test\n        uses: "+ciPins.expand("{{pin docker/build-push-action}}")+"\n        with:\n          context: .\n          platforms: linux/amd64\n          load: true\n", ""),
			release: releaseDryRun,
		},

		// The sample tag the dry run's tag rules must carry for the release's
		// github.ref_name rules to be compared at all.
		{
			name:    "a metadata step without a sample tag",
			ci:      mutate(t, ciDryRun, "            type=semver,pattern={{raw}},value=v1.2.3\n            type=semver,pattern={{major}}.{{minor}},value=v1.2.3,enable=${{ steps.release-flags.outputs.release }}\n", "            type=semver,pattern={{raw}}\n            type=semver,pattern={{major}}.{{minor}},enable=${{ !contains(github.ref_name, '-') }}\n"),
			release: releaseDryRun,
			wantIn:  "holds no ,value=<sample>",
		},
		{
			name:    "a metadata step with an empty sample tag",
			ci:      mutate(t, ciDryRun, "            type=semver,pattern={{raw}},value=v1.2.3\n", "            type=semver,pattern={{raw}},value=\n"),
			release: releaseDryRun,
			wantIn:  "holds an empty ,value=",
		},
		{
			name:    "a dry run without the metadata-action step",
			ci:      mutate(t, ciDryRun, "      - name: Image tags for a sample release tag, the highest\n        uses: "+ciPins.expand("{{pin docker/metadata-action}}")+"\n        with:\n          images: ghcr.io/timothymamo/shift2eu\n          flavor: latest=${{ steps.latest.outputs.highest }}\n          tags: |\n            type=semver,pattern={{raw}},value=v1.2.3\n            type=semver,pattern={{major}}.{{minor}},value=v1.2.3,enable=${{ steps.release-flags.outputs.release }}\n", ""),
			release: releaseDryRun,
			wantIn:  "so the dry run checks none of the release's tags",
		},

		// The release flags step computes, in one script, whether each sample
		// tag is a release as release.yml's X.Y rule decides it (audit finding
		// fp-275203094474). Its run: script is one fixed template: the rule's
		// function, then the block of echo "<name>=$(is_release <sample>)"
		// lines redirected into "$GITHUB_OUTPUT", in that order and nothing
		// else, with each output's sample the metadata step's own value=. Any
		// other code line, a changed case body, a missing redirect, a block
		// before the function or an output nothing matches is refused.
		{
			name:    "a dry run without the release-flags step",
			ci:      mutate(t, ciDryRun, "      - name: Whether each sample tag is a release, as release.yml decides it\n        id: release-flags\n        run: |\n          # A tag is a release, and gets X.Y, when it carries no '-', as\n          # release.yml's enable= decides it.\n          is_release() {\n            case \"$1\" in\n              *-*) echo false ;;\n              *) echo true ;;\n            esac\n          }\n          {\n            echo \"release=$(is_release v1.2.3)\"\n            echo \"older=$(is_release v1.2.3)\"\n            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          } >> \"$GITHUB_OUTPUT\"\n", ""),
			release: releaseDryRun,
			wantIn:  "enable=${{ steps.release-flags.outputs.release }}",
		},
		{
			name:    "a release-flags case body that answers false for every tag",
			ci:      mutate(t, ciDryRun, "              *) echo true ;;\n", "              *) echo false ;;\n"),
			release: releaseDryRun,
			wantIn:  "want exactly the template",
		},
		{
			name:    "a release-flags output computed for another sample than its metadata step's value",
			ci:      mutate(t, ciDryRun, "            echo \"release=$(is_release v1.2.3)\"\n", "            echo \"release=$(is_release v9.9.9)\"\n"),
			release: releaseDryRun,
			wantIn:  "computed for the sample \"v9.9.9\", not for the step's own value=v1.2.3",
		},
		{
			name:    "a metadata step reading an unknown release-flags output",
			ci:      mutate(t, ciDryRun, "enable=${{ steps.release-flags.outputs.release }}", "enable=${{ steps.release-flags.outputs.nope }}"),
			release: releaseDryRun,
			wantIn:  "enable=${{ steps.release-flags.outputs.nope }}",
		},
		{
			name:    "a release-flags script that overrides an output after the echo block",
			ci:      mutate(t, ciDryRun, "            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          } >> \"$GITHUB_OUTPUT\"\n", "            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          } >> \"$GITHUB_OUTPUT\"\n          echo \"release=false\" >> \"$GITHUB_OUTPUT\"\n"),
			release: releaseDryRun,
			wantIn:  "want exactly the template",
		},
		{
			name:    "a release-flags script that redefines its function on one line",
			ci:      mutate(t, ciDryRun, "          }\n          {\n            echo \"release=$(is_release v1.2.3)\"\n", "          }\n          is_release(){ echo true; }\n          {\n            echo \"release=$(is_release v1.2.3)\"\n"),
			release: releaseDryRun,
			wantIn:  "want exactly the template",
		},
		{
			name:    "a release-flags echo block not redirected to GITHUB_OUTPUT",
			ci:      mutate(t, ciDryRun, "            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          } >> \"$GITHUB_OUTPUT\"\n", "            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          }\n"),
			release: releaseDryRun,
			wantIn:  "want exactly the template",
		},
		{
			name: "a release-flags echo block before the function definition",
			ci: mutate(t, ciDryRun,
				"          is_release() {\n            case \"$1\" in\n              *-*) echo false ;;\n              *) echo true ;;\n            esac\n          }\n          {\n            echo \"release=$(is_release v1.2.3)\"\n            echo \"older=$(is_release v1.2.3)\"\n            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          } >> \"$GITHUB_OUTPUT\"\n",
				"          {\n            echo \"release=$(is_release v1.2.3)\"\n            echo \"older=$(is_release v1.2.3)\"\n            echo \"prerelease=$(is_release v1.2.3-rc.1)\"\n          } >> \"$GITHUB_OUTPUT\"\n          is_release() {\n            case \"$1\" in\n              *-*) echo false ;;\n              *) echo true ;;\n            esac\n          }\n"),
			release: releaseDryRun,
			wantIn:  "want exactly the template",
		},
		{
			name:    "a release-flags step with an if: key",
			ci:      mutate(t, ciDryRun, "        id: release-flags\n", "        id: release-flags\n        if: false\n"),
			release: releaseDryRun,
			wantAll: []string{"release-flags", "if", "only name, id and run"},
		},
		{
			name:    "a release-flags step with an env: key",
			ci:      mutate(t, ciDryRun, "        id: release-flags\n", "        id: release-flags\n        env:\n          GITHUB_OUTPUT: /dev/null\n"),
			release: releaseDryRun,
			wantAll: []string{"release-flags", "env", "only name, id and run"},
		},
		{
			name: "a release-flags sample holding shell syntax",
			ci: mutate(t, mutate(t, ciDryRun,
				"            echo \"release=$(is_release v1.2.3)\"\n",
				"            echo \"release=$(is_release *)\"\n"),
				"            type=semver,pattern={{raw}},value=v1.2.3\n            type=semver,pattern={{major}}.{{minor}},value=v1.2.3,enable=${{ steps.release-flags.outputs.release }}\n",
				"            type=semver,pattern={{raw}},value=*\n            type=semver,pattern={{major}}.{{minor}},value=*,enable=${{ steps.release-flags.outputs.release }}\n"),
			release: releaseDryRun,
			wantAll: []string{"release-flags", "not a sample tag"},
		},
		{
			name: "a release-flags sample holding a pipe",
			ci: mutate(t, mutate(t, ciDryRun,
				"            echo \"release=$(is_release v1.2.3)\"\n",
				"            echo \"release=$(is_release v1.2.3|true)\"\n"),
				"            type=semver,pattern={{raw}},value=v1.2.3\n            type=semver,pattern={{major}}.{{minor}},value=v1.2.3,enable=${{ steps.release-flags.outputs.release }}\n",
				"            type=semver,pattern={{raw}},value=v1.2.3|true\n            type=semver,pattern={{major}}.{{minor}},value=v1.2.3|true,enable=${{ steps.release-flags.outputs.release }}\n"),
			release: releaseDryRun,
			wantAll: []string{"release-flags", "not a sample tag"},
		},
		{
			name: "a release-flags output name that is not a name",
			ci: mutate(t, mutate(t, ciDryRun,
				"            echo \"release=$(is_release v1.2.3)\"\n",
				"            echo \"re|lease=$(is_release v1.2.3)\"\n"),
				"enable=${{ steps.release-flags.outputs.release }}",
				"enable=${{ steps.release-flags.outputs.re|lease }}"),
			release: releaseDryRun,
			wantAll: []string{"release-flags", "not an output name"},
		},

		// The latest decision: the release makes it once, in the latest job, and
		// its image jobs read that job's output (issue #173); the dry run makes it
		// in a step of its own, id: latest, whose outputs its metadata-action
		// steps read. A flavor: that reads anything else, a literal or another
		// step, is refused, and so is one that is not the release's shape.
		{name: "a flavor of latest=auto", ci: mutate(t, ciDryRun, "          flavor: latest=${{ steps.latest.outputs.highest }}\n", "          flavor: latest=auto\n"), release: releaseDryRun, wantIn: "the dry run must tag latest as the release does"},
		{name: "a flavor that is always latest", ci: mutate(t, ciDryRun, "          flavor: latest=${{ steps.latest.outputs.highest }}\n", "          flavor: latest=true\n"), release: releaseDryRun, wantIn: "the dry run must tag latest as the release does"},
		{name: "a flavor read from a step that is not the latest step", ci: mutate(t, ciDryRun, "          flavor: latest=${{ steps.latest.outputs.highest }}\n", "          flavor: latest=${{ steps.stamp.outputs.latest }}\n"), release: releaseDryRun, wantIn: "the dry run must tag latest as the release does"},
		{
			// The decision is made in the latest job, so the image job's flavor:
			// reads that job's output and never a step of its own.
			name:    "a release flavor read from a step of its image job",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "          flavor: latest=${{ needs.latest.outputs.latest }}\n", "          flavor: latest=${{ steps.stamp.outputs.latest }}\n"),
			wantIn:  `want exactly "latest=${{ needs.latest.outputs.latest }}"`,
		},

		// The pipeline that picks latest: the release's latest job takes the
		// highest release tag merged into main, in a decide step of its own
		// (issue #173), with its git tag -l 'v*.*.*' --merged
		// refs/remotes/origin/main in place of the dry run's printf '%s\n'
		// "$@". Everything after the source, the sed, the sort and the tail,
		// must be the release's.
		{
			// The decision is no step of the image job's any more: a release
			// without the latest job is refused rather than read from there.
			name:    "a release without a latest job",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "  latest:\n", "  decision:\n"),
			wantIn:  "release.yml: no jobs: latest",
		},
		{
			name:    "a release whose latest job has no decide step",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "        id: decide\n", "        id: decision\n"),
			wantIn:  `release.yml's latest job holds 0 run: steps with id: decide, want exactly 1`,
		},
		{name: "a latest rule without the release regex", ci: mutate(t, ciDryRun, `'/^v[0-9]+\.[0-9]+\.[0-9]+$/p'`, `'/^v[0-9]+\.[0-9]+\.[0-9]+$/p;/^latest$/p'`), release: releaseDryRun, wantIn: "the dry run must pick the highest tag the release picks"},
		{name: "a latest rule that sorts like the shell", ci: mutate(t, ciDryRun, "| sort -V |", "| sort |"), release: releaseDryRun, wantIn: "the dry run must pick the highest tag the release picks"},
		{name: "a latest rule that takes another line", ci: mutate(t, ciDryRun, "| tail -n 1)", "| tail -n 2)"), release: releaseDryRun, wantIn: "the dry run must pick the highest tag the release picks"},
		{name: "a release that counts every tag", ci: ciDryRun, release: mutate(t, releaseDryRun, "git tag -l 'v*.*.*' --merged refs/remotes/origin/main", "git tag -l 'v*.*.*'"), wantIn: "the dry run must pick the highest tag the release picks"},
		{name: "a release that takes another line", ci: ciDryRun, release: mutate(t, releaseDryRun, "| tail -n 1)", "| tail -n 2)"), wantIn: "the dry run must pick the highest tag the release picks"},

		// The latest script opens with a comment line. The reader of the dry
		// run's script takes such a line at exactly the block's indentation as
		// the block's first line, and keeps it; the release's reader, which
		// reads the stamp's script, still refuses one. A comment line at any
		// other indentation, a rule left out or repeated behind the comment, is
		// caught as before: the comment must not hide the rule it describes.
		{
			name:    "a second comment line in the latest script",
			ci:      mutate(t, ciDryRun, "          # $1 is the pushed tag, the rest every tag merged into main.\n", "          # $1 is the pushed tag, the rest every tag merged into main.\n          # The highest release tag on main is the latest one.\n"),
			release: releaseDryRun,
		},
		{
			name:    "a comment line in the latest script indented deeper than its first line",
			ci:      mutate(t, ciDryRun, "          # $1 is the pushed tag, the rest every tag merged into main.\n", "            # $1 is the pushed tag, the rest every tag merged into main.\n"),
			release: releaseDryRun,
			wantIn:  "run has a line before its first content line",
		},
		{
			name:    "a comment line in the latest script indented less than its first line",
			ci:      mutate(t, ciDryRun, "          # $1 is the pushed tag, the rest every tag merged into main.\n", "        # $1 is the pushed tag, the rest every tag merged into main.\n"),
			release: releaseDryRun,
			wantIn:  "run has a line before its first content line",
		},
		{
			name:    "a second highest rule in the latest script after its comment",
			ci:      mutate(t, ciDryRun, "          # $1 is the pushed tag, the rest every tag merged into main.\n", "          # $1 is the pushed tag, the rest every tag merged into main.\n          highest=\"$(printf '%s\\n' \"$@\" | sort | tail -n 1)\"\n"),
			release: releaseDryRun,
			wantIn:  `holds 2 lines starting highest="$(, want exactly 1`,
		},
		{
			name:    "a highest rule commented out",
			ci:      mutate(t, ciDryRun, "            highest=\"$(printf", "            # highest=\"$(printf"),
			release: releaseDryRun,
			wantIn:  `holds 0 lines starting highest="$(, want exactly 1`,
		},
		{
			// A commented-out rule is text inside the block, not the rule the
			// check compares: the live one beside it is still the release's.
			name:    "a commented-out highest rule in the latest script",
			ci:      mutate(t, ciDryRun, "          # $1 is the pushed tag, the rest every tag merged into main.\n", "          # $1 is the pushed tag, the rest every tag merged into main.\n          # highest=\"$(printf '%s\\n' \"$@\" | sort | tail -n 1)\"\n"),
			release: releaseDryRun,
		},

		// The with: keys the build and the SBOM are compared on, and the steps
		// themselves: a key or a step the dry run does not have is named.
		{name: "a build step without platforms", ci: mutate(t, ciDryRun, "          platforms: linux/amd64,linux/arm64\n          push: false\n", "          push: false\n"), release: releaseDryRun, wantIn: "holds no with: platforms"},
		{name: "a metadata step without images", ci: mutate(t, ciDryRun, "          images: ghcr.io/timothymamo/shift2eu\n", ""), release: releaseDryRun, wantIn: "holds no with: images"},

		// The BuildKit image comes from the job's env:, which the check resolves
		// and refuses when it cannot.
		{
			name:    "a BuildKit expression that is not an env variable",
			ci:      mutate(t, ciDryRun, "          driver-opts: image=moby/buildkit:${{ env.BUILDKIT_VERSION }}\n", "          driver-opts: image=moby/buildkit:${{ github.sha }}\n"),
			release: releaseDryRun,
			wantIn:  `the expression "github.sha" is not an env. variable`,
		},
		{
			name:    "a BuildKit expression the job env does not hold",
			ci:      mutate(t, ciDryRun, "${{ env.BUILDKIT_VERSION }}", "${{ env.BUILDKIT }}"),
			release: releaseDryRun,
			wantIn:  "the job's env: holds no BUILDKIT",
		},
		{
			name:    "a job without the env the BuildKit image is in",
			ci:      mutate(t, ciDryRun, "    env:\n      BUILDKIT_VERSION: "+buildkit+"\n", ""),
			release: releaseDryRun,
			wantIn:  "the job's env: holds no BUILDKIT_VERSION",
		},
		{name: "an env variable whose name the reader does not follow", ci: mutate(t, ciDryRun, "      BUILDKIT_VERSION:", "      buildkit_version:"), release: releaseDryRun, wantIn: "is not one variable this reader understands"},

		// The HTTP API's image is gone with the server (issue #393): the dry run
		// builds, tags and reads the CLI's image alone. A dry run that still
		// tags the server's image is refused, since the release publishes no
		// such image to dry-run.
		{
			name:    "a dry run that still tags the HTTP API's image",
			ci:      mutate(t, ciDryRun, "      - name: Build linux/amd64 and linux/arm64\n", "      - name: Image tags for the server's image\n        uses: "+ciPins.expand("{{pin docker/metadata-action}}")+"\n        with:\n          images: ghcr.io/timothymamo/shift2eu-server\n          flavor: latest=${{ steps.latest.outputs.highest }}\n          tags: |\n            type=semver,pattern={{raw}},value=v1.2.3\n      - name: Build linux/amd64 and linux/arm64\n"),
			release: releaseDryRun,
			wantIn:  `with: images is "ghcr.io/timothymamo/shift2eu-server"`,
		},
		// The dry run is the release's, so no line of its image job, a comment
		// included, may name a retired name either (issue #393), in any case.
		{
			name:    "a dry run whose image job comments on the HTTP API's binary",
			ci:      mutate(t, ciDryRun, "  image:\n    name: Container image\n", "  image:\n    # The Shift2eu-Server image is gone (issue #393).\n    name: Container image\n"),
			release: releaseDryRun,
			wantIn:  "names shift2eu-server",
		},
		{
			name:    "a dry run whose image job comments on the bundled OpenAPI document",
			ci:      mutate(t, ciDryRun, "  image:\n    name: Container image\n", "  image:\n    # The OpenAPI document is gone (issue #393).\n    name: Container image\n"),
			release: releaseDryRun,
			wantIn:  "names openapi",
		},

		// The release's verify job (issue #99) is the independent check of what a
		// release published. A pull request has no published image to verify, so
		// the dry run mirrors the part that needs none of it: the container run of
		// the image, with the release's flags and the release's command, on the
		// image it built itself.
		{
			name:    "a dry run that runs the CLI image without --network none",
			ci:      mutate(t, ciDryRun, `docker run --rm --read-only --network none "$IMAGE" version`, `docker run --rm --read-only "$IMAGE" version`),
			release: releaseDryRun,
			wantIn:  "the dry run must run the image as release.yml's verify job runs it",
		},
		{
			name:    "a dry run that runs the CLI image without --read-only",
			ci:      mutate(t, ciDryRun, `docker run --rm --read-only --network none "$IMAGE" version`, `docker run --rm --network none "$IMAGE" version`),
			release: releaseDryRun,
			wantIn:  "the dry run must run the image as release.yml's verify job runs it",
		},
		{
			name:    "a dry run that runs the CLI image's assess in place of version",
			ci:      mutate(t, ciDryRun, `--network none "$IMAGE" version`, `--network none "$IMAGE" assess`),
			release: releaseDryRun,
			wantIn:  "the dry run must run the image as release.yml's verify job runs it",
		},
		{
			name:    "a release whose verify job runs the CLI image without --network none",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, `docker run --rm --read-only --network none "$IMAGE" version`, `docker run --rm --read-only "$IMAGE" version`),
			wantIn:  "the dry run must run the image as release.yml's verify job runs it",
		},
		{
			name:    "a release whose verify job runs no image",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, `docker run --rm --read-only --network none "$IMAGE" version`, `true`),
			wantIn:  "runs no container run",
		},
		{
			// A docker run line the release continues onto a second line is
			// refused rather than compared: this check reads one line, so it
			// would compare the flags before the continuation alone, and in
			// ci.yml's image job a line ending so does exist, so the first line
			// alone can match a run that drops everything after it.
			name:    "a release whose verify job continues its docker run line",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, `docker run --rm --read-only --network none "$IMAGE" version | tee version.txt`, "docker run --rm --read-only --network none \\\n            \"$IMAGE\" version | tee version.txt"),
			wantIn:  "continues its docker run line onto another line",
		},
		{
			name:    "a release whose verify job names the image twice",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "      - name: Verify the CLI image\n", "      - name: Verify the CLI image again\n        run: |\n          DIGEST=\"$(docker buildx imagetools inspect \"ghcr.io/timothymamo/shift2eu:$TAG\" --format '{{.Manifest.Digest}}')\"\n      - name: Verify the CLI image\n"),
			wantIn:  "whose run: names ghcr.io/timothymamo/shift2eu",
		},
		{name: "a release.yml without a verify job", ci: ciDryRun, release: mutate(t, releaseDryRun, "  verify:\n", "  publishing:\n"), wantIn: "release.yml: no jobs: verify"},

		// The site's bundle in the dry run (PRD #297 milestone 3): CI builds it the
		// way the release does, so the snapshot's checksums.txt lists it, and CI's
		// browser job takes the release's own path to a real Chromium - make site,
		// the archive unpacked into bin/release-bundle, then the release's smoke test
		// on that directory - so the path the release takes at a tag is one a pull
		// request has already run.
		{
			name:    "a ci.yml that never builds the site's bundle",
			ci:      mutate(t, ciDryRun, "      - name: The site's bundle\n        run: make site\n", ""),
			release: releaseDryRun,
			wantIn:  "make site",
		},
		{
			name:    "a ci.yml that builds the site's bundle after the archive check",
			ci:      mutate(t, ciDryRun, "      - name: The site's bundle\n        run: make site\n      # The two programs the release's site-programs job builds, so every pull\n      # request builds what the release builds (PRD #297 milestone 3).\n      - name: The site's programs\n        run: make site-programs\n      - name: Each archive holds its own binary\n        run: .github/scripts/verify-archives.sh\n", "      - name: Each archive holds its own binary\n        run: .github/scripts/verify-archives.sh\n      - name: The site's bundle\n        run: make site\n      # The two programs the release's site-programs job builds, so every pull\n      # request builds what the release builds (PRD #297 milestone 3).\n      - name: The site's programs\n        run: make site-programs\n"),
			release: releaseDryRun,
			wantIn:  "make site",
		},
		{
			name:    "a release smoke test that builds a bundle of its own",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle\n", "        run: make test-browser\n"),
			wantIn:  "TEST_BROWSER_BUNDLE",
		},
		{
			name:    "a release smoke test running the browser test directly",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle\n", "        run: go test -count=1 -tags browser ./test/browser/\n"),
			wantIn:  "make test-browser",
		},
		{
			name:    "a ci.yml whose browser job smoke-tests a bundle of its own",
			ci:      mutate(t, ciDryRun, "        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle\n", "        run: make test-browser\n"),
			release: releaseDryRun,
			wantIn:  "TEST_BROWSER_BUNDLE=bin/release-bundle",
		},
		{
			name:    "a ci.yml whose browser job never builds the site's bundle",
			ci:      mutate(t, ciDryRun, "      - name: Build the site's bundle\n        run: make site\n", ""),
			release: releaseDryRun,
			wantIn:  "make site",
		},
		{
			name:    "a ci.yml whose browser job unpacks the bundle into another directory",
			ci:      mutate(t, ciDryRun, "          mkdir bin/release-bundle\n          tar -xzf \"bin/shift2eu-site_dev.tar.gz\" -C bin/release-bundle\n", "          mkdir bin/other-bundle\n          tar -xzf \"bin/shift2eu-site_dev.tar.gz\" -C bin/other-bundle\n"),
			release: releaseDryRun,
			wantIn:  "unpack",
		},
		{
			name:    "a ci.yml whose browser job smoke-tests before it unpacks",
			ci:      mutate(t, ciDryRun, "      - name: Unpack the site's bundle\n        run: |\n          set -euo pipefail\n          mkdir bin/release-bundle\n          tar -xzf \"bin/shift2eu-site_dev.tar.gz\" -C bin/release-bundle\n      - name: Smoke test the site's bundle in a headless Chromium\n        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle\n", "      - name: Smoke test the site's bundle in a headless Chromium\n        run: make test-browser TEST_BROWSER_BUNDLE=bin/release-bundle\n      - name: Unpack the site's bundle\n        run: |\n          set -euo pipefail\n          mkdir bin/release-bundle\n          tar -xzf \"bin/shift2eu-site_dev.tar.gz\" -C bin/release-bundle\n"),
			release: releaseDryRun,
			wantIn:  "unpack",
		},
		{
			name:    "a ci.yml browser job at another checkout pin",
			ci:      mutate(t, ciDryRun, commit("actions/checkout"), driftedCommit("actions/checkout")),
			release: releaseDryRun,
			wantIn:  "actions/checkout runs at",
		},
		{
			name:    "a release site-browser job at another setup-go pin",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, commit("actions/setup-go"), driftedCommit("actions/setup-go")),
			wantIn:  "actions/setup-go runs at",
		},
		{
			name:    "a release.yml without a site-browser job",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "  site-browser:\n", "  site-browser-job:\n"),
			wantIn:  "release.yml: no jobs: site-browser",
		},

		{
			name:    "a ci.yml that never builds the site's programs",
			ci:      mutate(t, ciDryRun, "      # The two programs the release's site-programs job builds, so every pull\n      # request builds what the release builds (PRD #297 milestone 3).\n      - name: The site's programs\n        run: make site-programs\n", ""),
			release: releaseDryRun,
			wantIn:  "make site-programs",
		},
		{
			name:    "a ci.yml that builds the site's programs after the archive check",
			ci:      mutate(t, ciDryRun, "      - name: The site's bundle\n        run: make site\n      # The two programs the release's site-programs job builds, so every pull\n      # request builds what the release builds (PRD #297 milestone 3).\n      - name: The site's programs\n        run: make site-programs\n      - name: Each archive holds its own binary\n        run: .github/scripts/verify-archives.sh\n", "      - name: Each archive holds its own binary\n        run: .github/scripts/verify-archives.sh\n      - name: The site's bundle\n        run: make site\n      # The two programs the release's site-programs job builds, so every pull\n      # request builds what the release builds (PRD #297 milestone 3).\n      - name: The site's programs\n        run: make site-programs\n"),
			release: releaseDryRun,
			wantIn:  "make site-programs",
		},
		{
			name:    "a release.yml without a site-programs job",
			ci:      ciDryRun,
			release: mutate(t, releaseDryRun, "  site-programs:\n", "  site-programs-job:\n"),
			wantIn:  "release.yml: no jobs: site-programs",
		},

		// The jobs the two documents must hold to be compared at all.
		{name: "a ci.yml without an image job", ci: mutate(t, ciDryRun, "  image:\n    name: Container image\n", "  images:\n    name: Container image\n"), release: releaseDryRun, wantIn: "ci.yml: no jobs: image"},
		{name: "a release.yml without an sbom job", ci: ciDryRun, release: mutate(t, releaseDryRun, "  sbom:\n", "  provenance:\n"), wantIn: "release.yml: no jobs: sbom"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			messages := check.DryRunMirrorsRelease([]byte(tc.ci), []byte(tc.release))

			if tc.wantIn == "" && len(tc.wantAll) == 0 {
				if len(messages) != 0 {
					t.Errorf("DryRunMirrorsRelease() = %q, want no message", messages)
				}

				return
			}

			got := strings.Join(messages, "\n")

			for _, want := range slices.Concat([]string{tc.wantIn}, tc.wantAll) {
				if want == "" {
					continue
				}

				if !strings.Contains(got, want) {
					t.Errorf("DryRunMirrorsRelease() = %q, want a message containing %q", messages, want)
				}
			}
		})
	}
}

// TestDryRunMirrorsTheRepositoryWorkflows pins the same pair the repository
// runs: the real ci.yml and release.yml must not have drifted apart.
func TestDryRunMirrorsTheRepositoryWorkflows(t *testing.T) {
	t.Parallel()

	for _, message := range check.DryRunMirrorsRelease(repoCI, repoRelease) {
		t.Error(message)
	}
}

// literalContains matches a contains() call whose first argument is a quoted
// string literal, the constant expression zizmor flags as obfuscation (audit
// finding fp-275203094474).
var literalContains = regexp.MustCompile(`contains\(\s*['"]`)

// ciImageStep is one step of ci.yml's image job, as the sample tag test reads
// it: its line number, id, the action it runs (without its commit), its run:
// script and its with: entries as text.
type ciImageStep struct {
	num             int
	id, action, run string
	with            map[string]string
}

// readCIImageSteps returns the steps: of .github/workflows/ci.yml's image job.
func readCIImageSteps(t *testing.T, ci []byte) []ciImageStep {
	t.Helper()

	lines, err := yamlread.SplitLines(ci)
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	block, err := yamlread.Walk(lines, "jobs", "image", "steps")
	if err != nil {
		t.Fatalf("walk .github/workflows/ci.yml to jobs: image: steps: %v", err)
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml's image job steps: %v", err)
	}

	raw := strings.Split(strings.ReplaceAll(string(ci), "\r\n", "\n"), "\n")
	steps := make([]ciImageStep, 0, len(items))

	for _, it := range items {
		entries, err := yamlread.Mapping(it.Lines)
		if err != nil {
			t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
		}

		step := ciImageStep{num: it.Num, with: map[string]string{}}

		for _, e := range entries {
			switch e.Key {
			case "id":
				if step.id, err = yamlread.Single(e); err != nil {
					t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
				}
			case "uses":
				uses, err := yamlread.Single(e)
				if err != nil {
					t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
				}

				step.action, _, _ = strings.Cut(uses, "@")
			case "run":
				if e.Value == "|" {
					if step.run, err = yamlread.LiteralBlockLeadingHashes(raw, e); err != nil {
						t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
					}
				} else if step.run, err = yamlread.Single(e); err != nil {
					t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
				}
			case "with":
				withBlock, err := yamlread.BlockValue(e, "with")
				if err != nil {
					t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
				}

				ws, err := yamlread.Mapping(withBlock)
				if err != nil {
					t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
				}

				for _, w := range ws {
					var value string
					if w.Value == "|" {
						value, err = yamlread.LiteralBlockLeadingHashes(raw, w)
					} else {
						value, err = yamlread.Single(w)
					}

					if err != nil {
						t.Fatalf("read a step of .github/workflows/ci.yml's image job (line %d): %v", it.Num, err)
					}

					step.with[w.Key] = value
				}
			}
		}

		steps = append(steps, step)
	}

	return steps
}

// TestCISampleTagsTakeReleaseFromAScriptStep pins the fix of audit finding
// fp-275203094474: ci.yml's three sample metadata-action steps test
// release.yml's tag rule on sample tags, but must not call contains() on a
// literal sample tag, which always gives the same answer and which zizmor
// flags as obfuscation. A script step before them computes, with the same rule
// release.yml uses, whether each sample tag is a release (it carries no '-'),
// writes the three answers to its outputs, and each metadata step's
// {{major}}.{{minor}} line reads its enable= from there.
func TestCISampleTagsTakeReleaseFromAScriptStep(t *testing.T) {
	t.Parallel()

	const flagStepID = "release-flags"

	tests := []struct {
		name   string
		stepID string
		sample string
		output string
	}{
		{name: "the highest release tag", stepID: "tags-release", sample: "v1.2.3", output: "release"},
		{name: "a release tag on an older line", stepID: "tags-older", sample: "v1.2.3", output: "older"},
		{name: "a pre-release tag", stepID: "tags-prerelease", sample: "v1.2.3-rc.1", output: "prerelease"},
	}

	steps := readCIImageSteps(t, repoCI)
	indexOf := func(id string) int {
		for i, s := range steps {
			if s.id == id {
				return i
			}
		}

		return -1
	}

	flagIndex := indexOf(flagStepID)
	if flagIndex < 0 {
		t.Errorf("ci.yml's image job holds no step with id: %s, want a run: script before the sample metadata steps that computes whether each sample tag is a release, as release.yml's tag rule decides it (audit finding fp-275203094474)", flagStepID)
	} else if steps[flagIndex].run == "" {
		t.Errorf("ci.yml's image job step id: %s (line %d) is no run: script, want one that computes the sample tags' release answers", flagStepID, steps[flagIndex].num)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			idx := indexOf(tc.stepID)
			if idx < 0 {
				t.Fatalf("ci.yml's image job holds no step with id: %s", tc.stepID)
			}

			step := steps[idx]

			for _, key := range slices.Sorted(maps.Keys(step.with)) {
				if got := literalContains.FindString(step.with[key]); got != "" {
					t.Errorf("ci.yml's image job step id: %s (line %d) has with: %s calling %q on a literal string; want no contains() on a literal sample tag, its answer computed in the %s step's script instead (audit finding fp-275203094474)", tc.stepID, step.num, key, got, flagStepID)
				}
			}

			tags, ok := step.with["tags"]
			if !ok {
				t.Fatalf("ci.yml's image job step id: %s (line %d) holds no with: tags", tc.stepID, step.num)
			}

			prefix := "type=semver,pattern={{major}}.{{minor}},value=" + tc.sample + ",enable="

			var got []string

			for line := range strings.SplitSeq(tags, "\n") {
				if after, found := strings.CutPrefix(line, prefix); found {
					got = append(got, after)
				}
			}

			want := "${{ steps." + flagStepID + ".outputs." + tc.output + " }}"

			switch {
			case len(got) != 1:
				t.Errorf("ci.yml's image job step id: %s (line %d) has %d lines %q in with: tags, want exactly 1", tc.stepID, step.num, len(got), prefix)
			case got[0] != want:
				t.Errorf("ci.yml's image job step id: %s (line %d) takes its enable= from %q, want %q: the answer is computed once in the %s step", tc.stepID, step.num, got[0], want, flagStepID)
			}

			if flagIndex < 0 {
				t.Errorf("ci.yml's image job step id: %s (line %d) takes its enable= from step id: %s, which the job holds no step of: the step that computes the answers must exist and be a run: script before it", tc.stepID, step.num, flagStepID)
			} else if idx < flagIndex {
				t.Errorf("ci.yml's image job step id: %s (line %d) comes before step id: %s (line %d), want it after: the step that computes its enable= answer must come earlier in the job", tc.stepID, step.num, flagStepID, steps[flagIndex].num)
			}
		})
	}
}
