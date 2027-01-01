# Run with Docker

A how-to guide: run `assess` from the `shift2eu` image with no network, as your own user, on an
inventory mounted read-only. Why each flag is there, and how credentials will reach the container once
live sources exist: [Running in a container](how-it-works.md#running-in-a-container); which image to
pull or how to build it: [Install](install.md#the-images); every flag of `assess`: [Assess an
inventory](assess.md).

## Before you start

The image's entrypoint is `shift2eu` and its working directory `/work`, so relative paths such as
`--inventory inventory.json` resolve there, and it works with `--read-only`. The image holds the binary and, under
`/usr/share/doc/shift2eu/`, the project's `LICENSE` and `NOTICE`, not the sample inventories: to try it
without an inventory of your own, mount one of the samples under `examples/`, from a release archive
([Install](install.md#the-release-archives)) or a clone of the repository, as [Try it](try-it.md) does.

## Run an assessment

Mount only the inventory file, read-only, and give the container no network:

```bash
docker run --rm --read-only --network none --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD/inventory.json",dst=/work/inventory.json,readonly \
  ghcr.io/timothymamo/shift2eu:v0.2.0 assess --inventory inventory.json --target scaleway

# The report describes your infrastructure: keep the file private.
(umask 077 && docker run --rm --read-only --network none --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD/inventory.json",dst=/work/inventory.json,readonly \
  ghcr.io/timothymamo/shift2eu:v0.2.0 assess --inventory inventory.json --target ovhcloud > report.md)
```

## Mounts, users and reports

`--user "$(id -u):$(id -g)"` runs the container as you, still not as root, so it reads a private
inventory (mode `0600`) without its mode being loosened; every example here passes it. With a rootless
runtime (rootless Docker, or nerdctl in the project's Lima VM), pass `--user 0:0` instead. Use
`--mount type=bind`, not `-v`, so a missing file fails the run.

To write the report with `--output` instead of redirecting standard output, mount a directory you own:

```bash
mkdir -p reports && chmod 700 reports
docker run --rm --read-only --network none --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD/inventory.json",dst=/work/inventory.json,readonly \
  --mount type=bind,src="$PWD/reports",dst=/out \
  ghcr.io/timothymamo/shift2eu:v0.2.0 assess --inventory inventory.json --target ovhcloud --output /out/report.md
```

Never make the report directory world-writable (`chmod 777`) to let the container's user in.

## Credentials

`assess` needs none. Never bake credentials into an image (no `COPY` or `ENV` of them, no build args),
and never print or log them; how live sources will receive them: [Running in a
container](how-it-works.md#running-in-a-container).
