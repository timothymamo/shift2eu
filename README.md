# shift2eu

Analyse what you run on a hyperscaler today, and find out what can move to a European cloud provider.
An explanation, as an overview: what `shift2eu` is, what it does today and where to start.

> **Status: walking skeleton.** `shift2eu assess` assesses an inventory file against an embedded snapshot
> of the OVHcloud, the Scaleway or the UpCloud catalog, offline, or compares several of them in one
> report. With resource sizes in the inventory, it names the plan each resource would run on and
> estimates its monthly list price per resource, per workload and in total (`--no-estimate` turns this
> off), groups resources by workload, notes blockers on related resources, and can judge a target in
> one region (`--region scaleway=nl-ams`). Its taxonomy has 19 categories: besides servers,
> Kubernetes, storage, PostgreSQL, MySQL, functions and queues, it assesses caches, MongoDB, load
> balancers, topics, serverless containers, container registries, file shares, OpenSearch, Kafka and
> public DNS zones, which a target serves with a global offering, bound to no region. Live discovery
> from AWS, Azure and GCP is not implemented yet.

The same assessment runs in your browser at [https://www.shift2eu.com](https://www.shift2eu.com): the
inventory never leaves your browser. The site offers the report as one download, a PDF made in the browser,
byte for byte what `shift2eu assess --format pdf` writes for the same inventory and options; it offers no
Markdown or JSON download, which the CLI keeps (`--format markdown`, `--format json`). Type https://www.shift2eu.com yourself rather than following an
http:// link: on a first visit a network attacker can strip HTTPS and serve a look-alike page. To check
the page you were served, see [Verify the site](docs/guide/verify-releases.md#verify-the-site).

## What it does

`shift2eu` reads your current infrastructure **read-only** from a source hyperscaler (Amazon Web
Services, Microsoft Azure, Google Cloud), compares it with the service catalogs of EU providers
(OVHcloud, Scaleway, UpCloud), and reports per resource and per workload whether it can move as is,
with changes, or not at all, and why, with a monthly list-price estimate that is never a quote. Sources
and targets meet only through a provider-neutral taxonomy. [How shift2eu works](docs/guide/how-it-works.md)
explains the approach, with a diagram.

## Quick start

To see a report without an inventory of your own, follow [Try it](docs/guide/try-it.md): it uses the
dummy sample inventories of the repository's `examples/` directory.

Build from a clone with `make build`, or download a release for your platform
([Install](docs/guide/install.md)) and run its `shift2eu` in place of `./bin/shift2eu`. Then assess an
inventory file ([The inventory format](docs/guide/inventory-format.md)) against a target, or `all` of
them. [Build an inventory from your cloud](docs/guide/inventory.md)
makes one from your AWS, GCP or Azure estate with the provider's read-only CLI and `jq`:

```bash
./bin/shift2eu assess --inventory inventory.json --target all --output comparison.md
./bin/shift2eu assess --inventory inventory.json --target scaleway --region scaleway=nl-ams
./bin/shift2eu assess --inventory inventory.json --target all --no-estimate
```

Or run the image, with no network and the inventory mounted read-only
([Run with Docker](docs/guide/docker.md) explains each flag):

```bash
docker run --rm --read-only --network none --user "$(id -u):$(id -g)" \
  --mount type=bind,src="$PWD/inventory.json",dst=/work/inventory.json,readonly \
  ghcr.io/timothymamo/shift2eu:v0.2.0 assess --inventory inventory.json --target scaleway
```

## Documentation

The [documentation's index](docs/README.md) lists every page: the user guide (a tutorial, how-to
guides, reference and explanation), security, the contributor guide, the architecture and the
architecture decision records. Start with [Try it](docs/guide/try-it.md); to work on `shift2eu`, with
[Development](docs/contributing/development.md).

## Contributing

Start from a PRD (`prds/`) or an issue, work in its own worktree, test first and keep `make check`
green: [Development](docs/contributing/development.md#contributing) has the steps.

## License

`shift2eu` is licensed under the [Apache License 2.0](LICENSE) (ADR 0041); releases published before
the switch stay under the licence they shipped with. The root `NOTICE` file holds the project's
attribution, which every redistribution of `shift2eu` or of a work based on it must carry (Apache-2.0,
section 4(d)).

The sources cited in `internal/adapter/target/*/SOURCES.md` keep their own licences, which each
`SOURCES.md` states. The embedded catalog snapshots hold only facts taken from them (names, taxonomy
terms, region codes) and brief attributed quotations, so they are not relicensed by this project.
