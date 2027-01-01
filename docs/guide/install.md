# Install

A how-to guide: get `shift2eu` as a release archive for Linux, macOS or Windows, as a container image
from `ghcr.io`, or built from source. What a release's checks guarantee:
[How shift2eu works](how-it-works.md#what-a-releases-checks-guarantee); how to check one: [Verify a
release](verify-releases.md); the command it installs: [Assess an inventory](assess.md).

`shift2eu` images and binaries start at `v0.2.0`; `v0.1.0` and `v0.1.0-rc.1` were published under the
project's old names ([Releases before the rename](verify-releases.md#releases-before-the-rename-v010-and-v010-rc1)).
The HTTP API, `shift2eu-server`, is retired
([ADR 0037](../adr/0037-retire-the-http-api-and-release-the-cli-alone.md);
[History](how-it-works.md#history)): releases ship no archive,
image or OpenAPI document of it, and its existing images, `ghcr.io/timothymamo/shift2eu-server`, stay
available but get no updates, security fixes included. Run assessments with the CLI, or in the browser on
the site.

## The release archives

1. Download the archive for your platform from the
   [releases](https://github.com/timothymamo/shift2eu/releases), with `checksums.txt`. Each release
   publishes one archive per platform, `shift2eu_<version>_<os>_<arch>`, for `linux`, `darwin` and
   `windows` on `amd64` and `arm64` (`.tar.gz`, or `.zip` for Windows), and one `checksums.txt` covering
   all of them. `<version>` is the tag without its `v` (`shift2eu_X.Y.Z_linux_amd64.tar.gz` for
   `vX.Y.Z`).
2. Check it against `checksums.txt`, which detects a corrupted download, and against its build
   provenance, which detects a tampered release:
   [Verify an archive](verify-releases.md#verify-an-archive).
3. Unpack it. It holds the static `shift2eu` binary (`shift2eu.exe` on Windows), which needs nothing
   else, with `README.md`, `LICENSE`, `NOTICE`, the security policy `SECURITY.md`, the Markdown pages
   under `docs/`, the jq programs [Build an inventory](inventory.md) runs, the three inventory scripts
   `docs/guide/inventory/shift2eu-inventory-{aws,gcp,azure}.sh` with mode 0755
   ([Before you start](inventory.md#before-you-start)), and the sample inventories under `examples/`
   that [Try it](try-it.md) runs on.
4. Run `./shift2eu version`: it prints the version without its `v`. [Assess an inventory](assess.md)
   shows how to run it.

## The images

Each release publishes a minimal image to `ghcr.io/timothymamo/shift2eu`: the static `shift2eu` binary on
[distroless static](https://github.com/GoogleContainerTools/distroless) (CA certificates and a
non-root user, no shell or package manager), with the project's `LICENSE` and `NOTICE` under
`/usr/share/doc/shift2eu/`, for `linux/amd64` and `linux/arm64`
([ADR 0013](../adr/0013-ship-shift2eu-as-a-distroless-container-image.md),
[ADR 0015](../adr/0015-publish-the-signed-image-to-ghcr-with-docker-buildx.md)). Its tags:

| Tag | Moves to |
|---|---|
| `vX.Y.Z` | that release |
| `X.Y` | the release of that line |
| `latest` | the highest release version that is not a pre-release: a patch to an older line does not move it |
| `vX.Y.Z-rc.N` (a pre-release) | only its own image; a pre-release on GitHub too, never the latest release |

1. Pull a release tag, or better its digest ([Verify the image](verify-releases.md#verify-the-image)).
   The commands in these pages use `v0.2.0`; put the release you want in its place:

   ```bash
   docker pull ghcr.io/timothymamo/shift2eu:v0.2.0
   ```

2. Check it: `docker run ghcr.io/timothymamo/shift2eu:v0.2.0 version` reports that version without its
   `v` (`0.2.0`).

[Run with Docker](docker.md) shows how to run it.

## Build from source

From a clone, with the tools [Development](../contributing/development.md) lists:

- `make build` builds `./bin/shift2eu`.
- `make image` builds the image, tagged `shift2eu:<version>`, `shift2eu:dev` and `shift2eu:latest`,
  stamped from git (`docker build -t shift2eu .` builds it without the version stamp); use `shift2eu` in
  place of `ghcr.io/timothymamo/shift2eu:v0.2.0` in the commands of [Run with Docker](docker.md).
  `make image PLATFORMS=linux/amd64,linux/arm64` builds both release platforms (with Docker, that needs
  the containerd image store). `make image` runs `docker`, or `nerdctl` where there is no `docker`, as
  in the project's Lima VM; set `DOCKER=` to choose.
