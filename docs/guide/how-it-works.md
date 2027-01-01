# How shift2eu works

An explanation: why `shift2eu` assesses a move the way it does, why the inventory is built by hand with
read-only commands, why an estimate is no quote, why the container runs with the flags it does, and what
a release's checks guarantee. To do it: [Try it](try-it.md), [Build an inventory from your
cloud](inventory.md), [Run with Docker](docker.md), [Verify a release](verify-releases.md); the facts:
[The report](report.md), [The inventory format](inventory-format.md), [Inventory
sources](inventory-sources.md), [Assess an inventory](assess.md).

## The problem it solves

`shift2eu` reads your current infrastructure **read-only** from a source hyperscaler, compares it with
the service catalogs of EU providers, and reports per resource and per workload whether it can move as
is, with changes, or not at all, and why. For each resource with a size it picks the cheapest plan that
covers it and estimates the monthly list price on the target, next to what the source costs today where
the inventory says so.

| Source (analysed, read-only) | Target (compared) |
|---|---|
| Amazon Web Services | OVHcloud |
| Microsoft Azure | Scaleway |
| Google Cloud | UpCloud |

```
  AWS / Azure / GCP                                   OVHcloud / Scaleway / UpCloud
          │                                                       │
          ▼                                                       ▼
   ┌─────────────┐   classify into    ┌──────────┐   declare    ┌─────────┐
   │  Inventory  │ ─────────────────▶ │ Taxonomy │ ◀─────────── │ Catalog │
   └─────────────┘   categories       └──────────┘   categories └─────────┘
          │                                 │                         │
          └──────────────────────┐          │          ┌──────────────┘
                                 ▼          ▼          ▼
                              ┌──────────────────────────┐
                              │ Mapping (direct/partial/ │
                              │ none) → Assessment       │
                              └────────────┬─────────────┘
                                           ▼
                                Report (Markdown, JSON, PDF)
```

Sources and targets never reference each other directly. Both speak a provider-neutral **taxonomy**
(`compute.vm`, `kubernetes.managed`, `storage.object`, `database.postgresql`, ...), so adding a provider
on either side does not mean writing a mapping for every pair. The inventory programs state only how a
source's resources map to the taxonomy; which target offers what is the catalog's business, decided by
`assess`. [Architecture](../architecture.md) has the layers.

A capability changes the verdict: an offering that serves the category but lacks a capability the
resource lists is a partial fit. A capability left out can therefore make a move look easier than it is,
which is why the programs derive capabilities from the resources' settings rather than leaving them out,
and why a failed read (`AccessDenied`, `AuthorizationFailed`, `PERMISSION_DENIED`) matters: the resource
is still listed, but without the capability that setting would have added. A resource that fits no
category stays in the inventory as `unclassified`, so the report shows it as a blocker instead of losing
it.

## The inventory programs

Live discovery does not exist yet: a `shift2eu discover` that would read a source from inside the tool
is planned, and until then an inventory comes from the provider's own CLI and one `jq` program per
source. That keeps every cloud call in a command you can read before you run it, and the per-source
scripts are generated from the guide's command blocks (`make inventory-scripts`,
[ADR 0056](../adr/0056-generate-per-source-inventory-scripts-from-the-inventory-guide.md)), so they
cannot drift from it.

Every command reads: it lists, describes, gets, searches or queries, and never creates, updates, deletes
or tags anything (project rule 1). The programs never guess a size a read-only call does not give: a
missing size shows as "not estimated: size unknown", never €0, and a high-availability database's
standby is not counted, because how many nodes a standby counts as depends on how a target prices high
availability. No read-only call says what a resource is for, so the workload, relations, monthly cost
and usage are yours to add.

The loops go on when one call fails, so one missing permission does not lose the whole collection; the
error on stderr is the only sign, which is why the guide asks you to read it.

## What an inventory reveals

An inventory holds the names and IDs of resources in a real account. The programs keep it as small as
they can (short IDs, no account, project or subscription field), but names can still say a lot about a
business. DNS zones are named after your domains: a Route 53 hosted zone's name is a domain you run,
public or private, and it is both the zone's ID in the inventory and a value in the collected directory.
A Cloud DNS managed zone's name is chosen by you and often spells the domain (`example-com`); it too is
the zone's ID and a value in the collected directory. An Azure DNS zone's name, public or private, is
your domain, the zone's ID in the inventory and a value in the collected directory, with its resource
group in the resource ID.

The collected directory under `inventories/<source>/` says far more. It is the providers' raw output.
The commands keep only the fields the programs read (`--query` for `aws` and `az`, a `--format`
projection and a `jq` filter for `gcloud`), so it holds no environment variables, startup scripts,
admin user names or SSH keys, and no tag or label values beyond the few the programs read, except inside
an AKS cluster's node pools, which the Azure query keeps whole. It still holds full ARNs and resource
IDs, which carry the account, project or subscription, and can hold IP addresses, tag keys, labels and
settings, and an AKS node pool's labels, tags (keys and values), taints, subnet ID and node image
version. It holds the names of your Route 53 hosted zones and their zone IDs, of your Cloud DNS managed
zones and of your Azure DNS zones, public and private, with their resource groups. Of a zone's records
it holds only a count of routed record sets per zone (on AWS and GCP; no Azure command reads a record),
never a record's name or value, and of its DNSSEC configuration only whether it is signed, never a key.
If you drop a `--query` or `--format` projection, it can hold secrets such as function environment
variables or startup scripts. [Inventory sources](inventory-sources.md) lists what each source's calls
keep.

`shift2eu assess` runs offline: it reads the file and writes a report, and sends nothing anywhere.

## Load balancers and node-high-availability

Whether a load balancer keeps serving through the loss of a node decides whether a target's highly
available load balancer tier is the one to price, so each program gives `node-high-availability` to a
load balancer only where a provider page says so by design (issue #707, decided 2026-11-30, pages read
that day):

- **AWS: never.** No AWS page read says an Application, Network or Classic Load Balancer keeps serving
  through the loss of a node by design. An Application Load Balancer needs two or more zones, and a
  Network Load Balancer in several zones is optional; both are already what `zone-high-availability`
  reads.
- **GCP: always.** Google's *Cloud Load Balancing overview*
  (<https://docs.cloud.google.com/load-balancing/docs/load-balancing-overview>): "Cloud Load Balancing
  is a fully distributed, software-defined, managed service for all your traffic." and "It is not an
  instance-based or device-based solution, so you won't be locked into a physical load-balancing
  infrastructure or face the high availability, scale, and management challenges inherent in
  instance-based load balancers."
- **Azure: a Standard load balancer with a zone-redundant frontend.** Microsoft Learn, *Reliability in
  Azure Load Balancer*
  (<https://learn.microsoft.com/en-us/azure/reliability/reliability-load-balancer>): "A zone-redundant
  front-end IP configuration uses independent infrastructure in multiple zones to serve traffic
  simultaneously. This configuration ensures that zone failures don't affect the load balancer's ability
  to receive and distribute traffic." The page's opening sentence, "Load Balancer provides high
  availability and ultra-low-latency network performance.", is not taken as the rule: it describes
  spreading traffic over healthy backends, not the frontend's own redundancy, and the same page says "If
  the region experiences an outage, your nonzonal load balancers might experience downtime." No page
  read says the same of a frontend in one zone or in none, of the Basic SKU, or of an Application
  Gateway, so none of them gets it.

[Inventory sources](inventory-sources.md) gives each rule and when to change it by hand.

## Estimates and comparisons

An estimate is labelled as one: list prices on the catalog snapshot's date, excluding VAT and discounts,
never a quote. It leaves out network traffic, support and what it could not price, and counts rather
than prices at €0 a resource it cannot estimate, so a total never looks complete when it is not. Compare
it with the source's cost only for the resources both cover; the source's cost is your own figure, never
converted, because the tool reads no billing data and knows no hyperscaler price.

A comparison of several targets puts their totals side by side and does not rank them: each total covers
the resources that target can price, and a lower total over different resources says little. Read
across a row to see where a resource moves most easily, and down a column to see what one target means
for the whole estate. A blocker on every target, such as an unclassified CDN, needs a plan whichever
target you choose.

## Running in a container

The image runs `assess`, which is offline, so the container gets no network (`--network none`) and only
the inventory, mounted read-only. The image's own user is the non-root `nonroot` (uid 65532), which
cannot read a file only you may read, such as an inventory of mode `0600`; running the container as
yourself (`--user "$(id -u):$(id -g)"`), still not as root, lets it read your private files without
their mode being loosened, and write a report into a directory you own without that directory being
opened up. `--mount type=bind` fails if the file is missing, where `-v` would quietly create a
root-owned directory in its place. With a rootless runtime (rootless Docker, or nerdctl in the project's
Lima VM), container user 0 is you, not root, and `--user "$(id -u):$(id -g)"` maps to a subordinate UID
that cannot read your private files, hence `--user 0:0` there. The report describes your infrastructure,
hence `umask 077`, in a subshell so it does not apply to the rest of your session.

Live sources do not exist yet. When they do, cloud credentials will reach the container the way the
providers' SDKs read them, through their default credential chain, at `docker run` time. Under `--user`
the container has no home directory of its own (`HOME` is `/`), so `-e HOME=/home/nonroot` is needed
wherever the SDK looks for config under the home directory:

- Preferably, the provider's config directory mounted read-only, with short-lived credentials in it
  (AWS SSO, `aws sts`) rather than long-lived keys. Its files are usually mode `0600`, which `--user`
  lets the container read. The AWS SSO token cache must stay writable, and must still show the token
  you already have, so just that directory is bind-mounted writable on top of the read-only mount:

  ```bash
  docker run --rm --read-only --user "$(id -u):$(id -g)" -e HOME=/home/nonroot -e AWS_PROFILE \
    --mount type=bind,src="$HOME/.aws",dst=/home/nonroot/.aws,readonly \
    --mount type=bind,src="$HOME/.aws/sso/cache",dst=/home/nonroot/.aws/sso/cache \
    ghcr.io/timothymamo/shift2eu:v0.2.0 ...
  ```

  A `--tmpfs` there would hide the cached token and SSO would fail; `--tmpfs` suits cache paths the SDK
  creates from scratch.
- Or environment variables, passed by name (`-e AWS_PROFILE -e AWS_REGION`) or with `--env-file` (a
  file of mode `0600` kept outside the repository), never as `-e NAME=value`, whose value ends up in
  your shell history and the process list. Passing by name or by file avoids only that: any variable
  the container gets, however it was passed, is readable with `docker inspect` by anyone with access to
  the Docker daemon for as long as the container exists; `--rm` shortens that window but does not close
  it. Short-lived credentials, or the read-only config mount above, beat secrets in variables.

Credentials are never baked into an image (no `COPY` or `ENV` of them, no build args), and never printed
or logged.

## What a release's checks guarantee

A tag can be moved to another image; a digest cannot. That is why the verification resolves a tag to a
digest once and then verifies and runs that digest.

Each check answers a different question. An archive's digest in `checksums.txt` detects a download
corrupted in transit or on a mirror. The build provenance is a GitHub attestation the release workflow
makes for its tag before the release is published. It adds who built the file: `release.yml`, run on a push of exactly that
tag, from that commit, on GitHub's runners. Whoever could replace an archive and its `checksums.txt`
cannot make that attestation. An image's cosign signature, keyless, by the release workflow's GitHub
identity for that tag, does the same for the image, and its SBOM attestation lists what is in it.

The release workflow checks itself as well, but those checks detect a bad release rather than prevent
one, which is why you run them yourself before you trust a file:

- The release is published only if it holds exactly `checksums.txt` and the files it lists, each with
  the digest it records, and the release published is the draft that was checked.
- Its `verify` job runs the image checks, and its `verify-archives` job the archive checks on every
  asset, on a fresh GitHub-hosted runner with read-only permissions, after publishing, and fail the
  release when one fails.
- `verify-archives` also checks that GitHub's "Latest" release, the one `releases/latest/download/...`
  serves, is the highest version released, the release the image's `latest` tag names: a patch to an
  older line is published without becoming "Latest", and a pre-release never becomes it. The release
  decides that once per run, in its `latest` job, and both the image's `latest` tag and GitHub's
  "Latest" follow that one decision, so they cannot disagree within a run; `verify-archives`, like
  `verify` for the image, reads the highest release tag again on its own, as an independent check. A
  release tag on `main` whose release is never published (a failed run, or a queued run replaced by a
  newer one) holds both back on the previous release until it is published or the tag is deleted; the
  check then passes with a notice naming that tag.

For releases before attestations existed, `checksums.txt` comes from the same release as the archive,
so it cannot tell a compromised release from a sound one; the signed image is the stronger check there.

## History

- The project was called `eu-sov-cloud` until v0.2.0
  ([ADR 0020](../adr/0020-rename-the-project-to-shift2eu.md)); `shift2eu` images and binaries start
  at `v0.2.0`.
- The release archives carry build provenance from the first release after `v0.3.0` (issue #163).
- The HTTP API, `shift2eu-server`, was retired in 0.11.0
  ([ADR 0037](../adr/0037-retire-the-http-api-and-release-the-cli-alone.md)).
- The site bundle is published from the first release after `v0.12.0`.
