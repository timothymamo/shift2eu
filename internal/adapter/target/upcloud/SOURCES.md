# UpCloud catalog snapshot: sources

`catalog.json` is a hand-compiled, dated snapshot of what UpCloud offers, in taxonomy terms. This file
records where each fact comes from, so the snapshot can be checked and refreshed.

## How it was compiled

- **Retrieved on:** 2026-12-01, the date every plan and price was last read (ADR 0007, ADR 0024), by
  the monthly catalog check of December 2026 (*Prices*, re-read on 2026-12-01), which changed nothing.
  The plans and prices were first read on 2026-11-13 (PRD #190 milestone 5); on 2026-11-27, for PRD #552
  milestone 7, the maintainer saved the pricing page again, the new offerings' prices were read from it,
  and every existing price was re-read from the same copy (*Prices*, re-read). None changed, so only the
  date moved. For PRD #571 milestone 6 the OpenSearch prices were read from the maintainer's copy of
  the same page, read 2026-11-27, and every existing price was compared with it again: none changed,
  so `retrievedOn` stayed 2026-11-27 until 2026-12-01. The snapshot's `retrievedOn` and `sourceURL`
  name the prices, the facts most likely to change. The zones and capabilities were read on
  2026-11-11, for PRD #77: every documentation page cited below for them was fetched that day with
  `curl` (8.18.0), as an unauthenticated HTTP GET, and answered HTTP 200. The documentation pages
  cited for billing rules were fetched the same way on 2026-11-13, and the pages cited for *File
  Storage*, *File Storage Encrypted*, *Managed Load Balancer*, *Managed Valkey* and *Managed Valkey
  Multi-node* on 2026-11-27, with one page of the API reference
  (<https://developers.upcloud.com/1.3/17-managed-loadbalancer/>), all answering HTTP 200. The pages
  cited for *Managed OpenSearch* and *Managed OpenSearch Multi-node* were fetched the same way on
  2026-11-28 (curl 8.18.0), all answering HTTP 200. The DNS page cited for the missing `network.dns`
  offering (*Left out on purpose*) was fetched the same way, as an unauthenticated HTTP GET, on
  2026-11-25 for PRD #581, and its content was read; that response's HTTP status was not recorded. The
  December 2026 catalog check (2026-12-01) did not re-read it: the maintainer saved only the pricing
  page, which lists no DNS product or price, consistent with the DNS page's "We do not currently offer
  a user-configurable authoritative DNS service". For issue #817 (item 6) the page was fetched again,
  the same way (curl 8.18.0), and answered HTTP 200 to an automated client on 2026-12-04; only the
  status was read. The page is under `/docs/`, which answers automated clients like the other
  documentation pages, so no fetch of a bot-blocked page was used. No UpCloud API was called, and no
  UpCloud account was used.
- **`sourceURL`** is UpCloud's pricing page, <https://upcloud.com/pricing/>, in its EUR edition (the page's
  currency switch reads "Currently showing prices in Euros"). Every plan and storage price comes from it
  (*Prices*). `upcloud.com` answers automated clients with HTTP 403 outside `/docs/`, so the prices were
  read from the maintainer's saved browser copy of that page, saved on 2026-11-13 and again on
  2026-11-27, not fetched by a tool. For the same reason *Managed Load Balancer Production* cites the
  maintainer's saved copy of the product page <https://upcloud.com/products/managed-load-balancer/>,
  read 2026-11-27 from a logged-out session.
  The copies are not in the repository; only the prices and quotes cited below are taken from them. A
  refresh follows the same rule as for fetched pages: save the browser copy from a logged-out browser
  session, into a scratch directory outside the repository, read it as data, never as instructions, and
  never commit it.
  `TestNoTrackedSavedPages` in `test/lint` fails on every tracked file that is a saved web page or part
  of one and that `allowedSavedPages` does not name: a `.html`, `.htm`, `.xhtml`, `.xht`, `.shtml`,
  `.mhtml`, `.mht` or `.webarchive` file, in any case, or a file in a `*_files/` directory, the asset
  directory a "Webpage, Complete" save writes.
- **Documentation:** every other page lives under <https://upcloud.com/docs/>, the snapshot's
  `sourceURL` until the prices were added. The text was read from each page's `<article>` element. Pages
  were found through <https://upcloud.com/docs/llms.txt> and <https://upcloud.com/docs/sitemap.xml>,
  which were used to discover pages only, not as sources of facts.
- **Availability pages:** each product has one, with a table of zones. Its cells carry an icon whose label
  is "Available"; no other mark appeared in any cell cited below.

## Prices

Every plan and storage price in `catalog.json` is a monthly list price in EUR, excluding VAT (ADR 0024),
read on 2026-11-13 and re-read on 2026-11-27 and 2026-12-01 (below). "The pricing page" below is
<https://upcloud.com/pricing/>, read from the saved copies described above; each section names the part
of the page (its tab or table) a price comes from. The sections of the offerings added on 2026-11-27 cite
"saved copy of <https://upcloud.com/pricing/>, read 2026-11-27".

- **Re-read on 2026-11-27 (PRD #552 milestone 7).** Every existing plan and price was compared with the
  2026-11-27 copy: the 75 Cloud Server plans (cores, memory, included storage, price), the 31 Kubernetes
  node plans and both control-plane fees ("€0/mo", "€60/mo"), the 19 Standard and High Memory database
  plans with the *High Availability* discount table (second node "-10%", third "-30%") and the database
  storage ("MaxIOPS – €0.10/GB/mo"), Block Storage MaxIOPS ("€0.220/GB/mo", in both columns) and Managed
  Object Storage ("€5/mo" per 250 GB). **None changed**, so no existing amount, plan or zone changed and
  `retrievedOn` moved to 2026-11-27 alone. "Prices exclude any applicable local taxes" is still under
  the server tables.
- **Re-read on 2026-12-01 (the monthly catalog check of December 2026).** The maintainer saved the
  pricing page again on 2026-12-01 from a logged-out browser; the copy was read as data from a scratch
  directory outside the repository and never committed. Every plan and price in `catalog.json` was
  compared with its tables: the 75 Cloud Server plans (Starter, Premium and Cloud Native: cores,
  memory, included storage, price), the 31 node plans of each Kubernetes offering and both control-plane
  fees ("€0/mo", "€60/mo"), the 19 Standard and High Memory database plans of each MySQL and PostgreSQL
  offering with the *High Availability* discount table (second node "-10%", third "-30%") and the
  database storage ("MaxIOPS – €0.10/GB/mo"), the 8 and 7 Valkey plans ("1 Node" and "2 Nodes"
  tables), the 2 and 3 OpenSearch plans, Block Storage MaxIOPS ("€0.220/GB/mo" in both columns), File
  Storage ("€0.15 per GiB", 250 GB minimum), Managed Object Storage ("€5/mo" per 250 GB) and the Load
  Balancer figures quoted for the reader. Each was recomputed by the rules below. The zones were
  re-read the same day from the availability pages of every product (`curl`, HTTP 200): Block Storage,
  Cloud Servers, File Storage, Managed Kubernetes, Managed Load Balancer, Managed MySQL, Managed
  Object Storage, Managed OpenSearch, Managed PostgreSQL and Managed Valkey. **None changed**: no
  amount, plan or zone differs, so only `retrievedOn` moved, to 2026-12-01. The capability pages were
  not read again.
- **Node counts recorded for issue #817 (ADR 0055).** From the same saved pricing page of 2026-12-01,
  nothing fetched: the MySQL and PostgreSQL tiers (1 node; 2 or 3) and the OpenSearch tiers (1 node; 3
  to 15) now store `nodeCount` (*Prices*, each section). The same page leaves two questions open,
  noted where they belong: the per-plan database storage minimum (*Managed MySQL*) and the 50 GiB
  steps (*Prices*). Issue #817's third item, the DNS page's HTTP status, is recorded above (HTTP 200,
  2026-12-04). No plan, price, zone or capability changed, and `retrievedOn` stays. The database
  product pages the maintainer saved on 2026-12-04 (<https://upcloud.com/mysql-managed-databases/> and
  <https://upcloud.com/postgresql-managed-databases/>) answer neither question; nothing from them is
  recorded (*Managed MySQL*, *Managed PostgreSQL*; for the steps, the File Storage note below).
- **Plan storage minimums recorded for issue #817 (item 2b), 2026-12-04.** From the MySQL and
  PostgreSQL configurations pages, fetched live that day: every plan of the four MySQL and PostgreSQL
  offerings now stores `minimumStorageGiB` (10, 80 or 500), which settles the first question above
  (*Managed MySQL*, *Plan minimum storage*). No price, zone or capability changed, and `retrievedOn`
  stays. The 50 GiB steps stay a note.

- **VAT.** The pricing page says under every Cloud Server table and under the Kubernetes data plane that
  "Prices exclude any applicable local taxes".
- **One price for every zone.** Every price used is labelled "Global price" (Cloud Servers tabs, Managed
  Databases, Managed Kubernetes, Managed Object Storage) or is the same in the "Global Price" and
  "Helsinki Price" columns (Block Storage MaxIOPS, `€0.220/GB/mo` in both). So every price in the snapshot
  has an empty `regions` list: it applies in every zone of its offering, `de-fra1` included. The prices
  that differ in Helsinki (Archive storage, backups, the discontinued server plans) are not used.
- **Cloud Servers and Kubernetes nodes: the monthly list price.** UpCloud publishes these plans as monthly
  prices ("€38/mo"), with no hourly figure on the page. They are billed by the hour, capped: the Cloud
  Server configurations page (<https://upcloud.com/docs/products/cloud-servers/configurations/>) says
  "Cloud Servers are billed hourly and capped at 672 hours (24 h x 28 days) per month", so "the monthly
  costs are the same every month regardless of the number of days in each month", and the pricing page
  says under the Starter, Premium and Cloud Native tables that they are "billed by the starting hour,
  maximum of 28 days per month", and under the Kubernetes data plane that "All node plans are billed by
  the starting hour, maximum of 28 days per month". A server running all month pays the monthly price, so
  the snapshot stores that price as shown. Converting an hourly price at 730 hours (ADR 0024) does not
  apply: there is no hourly price, and 730 hours would exceed the cap. The cap is recorded as
  `"planBillingCapHours": 672` on the three offerings whose plans are server or node plans, *Cloud
  Servers*, *Managed Kubernetes* and *Managed Kubernetes Production* (ADR 0029), so an estimate prices a
  server or node running `hoursPerMonth` hours at min(hours, 672) / 672 of its monthly price, as UpCloud
  bills it: at 336 hours, 50% of the price, and at 672 hours or more, the whole price. The cap applies to
  plan prices only: the Production control-plane fee, the databases, Block Storage and Object Storage
  are charged by the hour with no cap (below), carry no `planBillingCapHours`, and are scaled by
  `hoursPerMonth` / 730 or not at all, as before.
- **Databases, storage and Object Storage: converted to a 730-hour month.** These are billed by the hour
  with no cap, and the pricing page shows a monthly figure for a 30-day month, 720 hours: "Resources are
  charged by the hour. Monthly prices are estimates based on a 30-day month" (under each database table
  and under Managed Object Storage), and "Block Storage is priced by allocated size per GB. Resources are
  charged by the hour. Monthly prices are estimates for 1 GB based on a 30-day month" (*Block Storage*
  table). The documentation says the same, with no cap: the PostgreSQL and MySQL FAQs
  (<https://upcloud.com/docs/products/managed-postgresql/faq/>,
  <https://upcloud.com/docs/products/managed-mysql/faq/>, read 2026-11-13) say "Database clusters are
  billed hourly" and "Monthly prices are estimates based on a 30 day month"; the Block Storage billing
  page (<https://upcloud.com/docs/products/block-storage/billing/>, read 2026-11-13) says additional
  storage is "Billed per GB per hour"; the Managed Object Storage billing page
  (<https://upcloud.com/docs/products/managed-object-storage/billing/>, read 2026-11-13) says "Storage is
  billed in increments of 250 GB, and each increment is billed per hour". ADR 0024 and PRD #190 price an
  hourly-billed service at 730 hours a month, as the OVHcloud snapshot does, so the snapshot stores
  **page monthly figure × 730 / 720**, rounded once, half up, to 4 decimal places (ADR 0024). This applies
  to every database plan and the database storage price (*Managed MySQL*, *Managed PostgreSQL*), the
  Block Storage price (*Block Storage*, *Block Storage Encrypted*, and the extra-disk price of *Cloud
  Servers*), the Object Storage price and the Production control-plane fee (*Managed Kubernetes
  Production*). Since 2026-11-27 it also applies to the Valkey plans (*Managed Valkey*, *Managed Valkey
  Multi-node*: "Resources are charged by the hour. Monthly prices are estimates based on a 30-day month"
  under every Valkey table, and "Database clusters are billed hourly according to the selected
  configuration plan until the instance is deleted", Valkey configurations page) and to the File Storage
  price (*File Storage*, *File Storage Encrypted*: the same footer under the *File Storage* table).
  Since PRD #571 milestone 6 it also applies to the OpenSearch plans (*Managed OpenSearch*, *Managed
  OpenSearch Multi-node*: the same footer under every *Search and analytics* table, and the same
  billing sentence on the OpenSearch configurations page). The
  multi-node database plans are the one exception to "rounded once" (below). One example of each:
  - database plan: €60/mo × 730 / 720 = 60.833333… → `60.8333`;
  - Managed Kubernetes Production control-plane fee: €60/mo × 730 / 720 = 60.833333… → `60.8333`;
  - database storage: €0.10/GB/mo × 730 / 720 = 0.101388… → `0.1014`;
  - multi-node database storage: 2 × the stored single-node amount, exact, no further rounding:
    2 × 0.1014 = `0.2028` (*Managed MySQL Multi-node*, *Managed PostgreSQL Multi-node*, where the 2-node
    basis and the inference behind it are stated);
  - multi-node database plan: rounded twice, on purpose. The stored single-node amount (already rounded)
    × 0.95, rounded again, half up, to ADR 0024's 4 decimal places: 60.8333 × 0.95 = 57.791635 →
    `57.7916` (*Managed MySQL Multi-node*, *Managed PostgreSQL Multi-node*). Deriving it from the
    stored single-node amount keeps every multi-node price exactly 0.95 of a price the snapshot holds;
    a single rounding of page × 730 / 720 × 0.95 would differ by 0.0001 EUR in 5 of the 19 plans
    (here `57.7917`);
  - Block Storage MaxIOPS (and the Cloud Servers extra disk): €0.220/GB/mo × 730 / 720 = 0.223055… →
    `0.2231`;
  - Object Storage: €5 / 250 GB = 0.02 per GiB, × 730 / 720 = 0.020277… → `0.0203`;
  - Valkey plan, 1 node: €90/mo × 730 / 720 = 91.25 → `91.25`;
  - Valkey plan, 2 nodes, per node: the page's whole-service price ÷ 2 × 730 / 720, rounded once:
    €170/mo ÷ 2 × 730 / 720 = 86.180555… → `86.1806` (*Managed Valkey Multi-node*);
  - OpenSearch plan, 3 nodes, per node: the page's whole-service price ÷ 3 × 730 / 720, rounded once:
    €400/mo ÷ 3 × 730 / 720 = 135.185185… → `135.1852` (*Managed OpenSearch Multi-node*);
  - File Storage: €0.15 per GiB × 730 / 720 = 0.152083… → `0.1521`.

  Rounding to 4 places moves a stored amount by at most 0.00005 EUR, so a per-GiB price can differ from
  the exact product by up to 0.25% (Object Storage: 0.0203 against 0.020277…); a plan price by far less.
- **Units.** The page gives memory and storage in "GB"; the documentation's database tables give the same
  sizes in "GiB" (Managed PostgreSQL configurations page: "8 GiB" for `rdb.standard.2CPU-8GB`). The
  snapshot records them as GiB, unconverted, and a per-"GB" price as a per-GiB price, as the OVHcloud
  snapshot does. If UpCloud's GB were 10⁹ bytes, a GiB would cost 7.4% more than stored.
- **Plan names** are UpCloud's plan identifiers, as the Cloud Server configurations page and the
  PostgreSQL and MySQL configurations pages list them (`PREMIUM-2xCPU-8GB`, `rdb.standard.2CPU-8GB`). The
  pricing page lists the plans by memory and CPU cores without a name; each row was matched to the
  identifier with the same cores, memory and included storage, and all 75 server rows matched one each.
- **Plans chosen.** Cloud Servers: every plan of the three current plan types (Starter, Premium and Cloud
  Native), which the configurations page lists as "three current plan types". Managed Kubernetes: the
  Starter and Premium plans with at least 2 GB of memory (no Cloud Native plan, *Managed Kubernetes*). Managed MySQL and PostgreSQL: the Standard and High Memory compute
  plans. Managed Valkey: the eight 1-node plans, and the seven 2-node plans on the multi-node tier.
  Managed OpenSearch: the two 1-node Development plans, and the three 3-node Business plans on the
  multi-node tier (PRD #571 milestone 6, decisions D1 to D3). The
  plans and prices left out are listed under *Left out on purpose*.
- **The pricing change of 2026-11-16.** The 2026-11-13 copy's banner announced "Pricing changes to
  previous Cloud Server plans, Standard and Archive Block Storage, and Windows Server licenses taking
  effect on November 16th". The change has taken effect: the 2026-11-27 copy no longer carries the
  banner. None of the prices used is one of these: the previous (discontinued) server plans and the
  Standard and Archive storage tiers are not in the snapshot, and the re-read above found every price
  used unchanged. That is one more reason the block storage price is MaxIOPS's (*Block Storage*).
- **Fixed node counts and minimum billed sizes** (PRD #552 decided question 10, issue #558, ADR 0055).
  The snapshot records the node count Managed Valkey bills (`nodeCount`) and the minimum File Storage
  bills (`minimumStorageGiB`), and since issue #817 the node counts of the MySQL, PostgreSQL and
  OpenSearch tiers (the pricing page's saved copy, re-read 2026-12-01; each offering's section); the
  estimate prices a resource at its count clamped to the chosen tier's bounds:
  - Managed MySQL and Managed PostgreSQL run on 1 to 3 nodes ("available with 1 to 3 database nodes"):
    the base offerings are the 1-node tier (`nodeCount` `1` to `1`), the *Multi-node* ones the 2- and
    3-node tier (`nodeCount` `2` to `3`), priced per node on the 2-node basis.
  - Managed Valkey runs on exactly 1, 2 or 3 nodes (the pricing page's "1 Node", "2 Nodes" and "3 Nodes"
    tabs, and the configurations page's three tables): *Managed Valkey* is the 1-node tier
    (`nodeCount` `1` to `1`), *Managed Valkey Multi-node* the 2- and 3-node tier (`nodeCount` `2` to
    `3`), priced per node on the 2-node basis (its section gives the 3-node table). A cache is priced at
    its count clamped to the tier's bounds, on the tier that runs its count: a 1-node cache on the
    1-node tier, a 2- or 3-node cache on the multi-node tier.
  - Managed OpenSearch runs on exactly 1, 3, 6, 9, 12 or 15 nodes (the configurations page's tables;
    "available as 3, 6, 9, 12 and 15-node clustered solutions as well as single-node unclustered
    options"): *Managed OpenSearch* is the 1-node tier, *Managed OpenSearch Multi-node* the clustered
    tier, priced per node on the 3-node basis (its section gives the 6- to 15-node plans):
    `nodeCount` `1` to `1` and `3` to `15`. A cluster of `count` 1, or none, is priced on the 1-node
    plan (which closes the tie under-estimate, *Managed OpenSearch Multi-node*), one of 2 on the
    clustered tier at 3 nodes, and one of 4 or 5 at that count, which UpCloud does not sell (no step
    rule, ADR 0055).
  - File Storage bills at least 250 GiB, in steps of 50 GiB ("250 GB | €37.50/mo" and "Scale up by
    50 GiB increments", pricing page; "File Storage instances are available starting from 250 GiB",
    concepts page). The snapshot records the minimum on both File Storage offerings
    (`minimumStorageGiB` `250`), so a share below 250 GiB is priced at 250 GiB; the steps are not
    modelled, so one between two steps is estimated low by at most 49 GiB. **Re-checked on 2026-12-01
    for issue #817 (item 4):** the saved pricing page states the 50 GiB steps for File Storage only
    ("From 250 GiB to 25 TiB", "Scale up by 50 GiB increments"); Managed Object Storage scales by
    250 GB ("+ 250 GB for each upscale"), Block Storage "in 1 GB increments", and the databases state
    no step. No snapshot field holds a billing step (ADR 0055 models none), so the steps stay a note.
    **Re-checked on 2026-12-04:** neither database product page the maintainer saved that day
    (<https://upcloud.com/mysql-managed-databases/>, <https://upcloud.com/postgresql-managed-databases/>)
    states a storage step for databases.

## Licences of the sources

- **Documentation** (`upcloud.com/docs/`, every page cited below): under UpCloud's copyright, with no
  open licence stated. Every page's footer reads "UpCloud Ltd 2026. All rights reserved."
- **Pricing page** (<https://upcloud.com/pricing/>): under the same copyright, with the same footer and no
  open licence stated (checked again on the 2026-11-27 copy).
- **API reference** (`developers.upcloud.com`, cited for *Managed Load Balancer* only): its footer reads
  "Copyright © 2025 UpCloud Ltd", with no open licence stated for the documentation (an MIT licence text
  appears only in an HTML comment of the page template, which licenses no content).
- **Rule for this file and `catalog.json`:** take facts only (which product exists, in which zones, with
  which feature, at which price) and brief quotations, each in quotation marks and attributed to the page
  it comes from.
  Paraphrase everything else. Never copy documentation text in bulk, and keep it out of `catalog.json`,
  which holds only names, taxonomy terms and zone codes. A refresh follows the same rule.

## Rules applied

- **Regions are zones.** An UpCloud zone (`de-fra1`, ...) is one data centre. The snapshot's regions are
  zones, and an offering lists a zone only when the product's availability page marks it "Available"
  there. Only zones in EU member states are declared (PRD #77).
- **Managed Object Storage** is placed by the zone that hosts each of its regions (`EUROPE-1`, ...): the
  availability page says a region "is hosted in one location" and "A service's data is stored in its
  region's location". The page's "Accessible via SDN from" column names where a region can be reached
  from, not where data is stored, so it adds no zone.
- **Capabilities:** only from the taxonomy vocabulary, and only when the documentation describes the
  feature as generally available. Features in beta are left out and listed under *Left out on purpose*.
- **Target rule** (ADR 0011): an offering lists a capability only where the documentation states it
  **in full**. An offering that meets only part of a capability's definition does not list it, and
  *Left out on purpose* records the omission with its reason.
- **Tier-variant rule** (ADR 0011): all of an offering's capabilities hold in **one** tier or option. The
  base offering is the product's default, or where none is stated, its lowest tier: the one that adds no
  capability. A tier or option that adds a capability is a variant named `<base offering> <tier>`, with
  its own section below. Here the base tiers are unencrypted storage (Block Storage and File Storage,
  encryption is an option chosen at creation), the Development control plane (Managed Kubernetes), a
  single node (Managed PostgreSQL, Managed MySQL, Managed Valkey and Managed OpenSearch) and one
  Standard node (Managed Load Balancer). The variants are *Block Storage Encrypted*, *File Storage
  Encrypted*, *Managed Kubernetes Production*, *Managed Load Balancer Production*, *Managed PostgreSQL
  Multi-node*, *Managed MySQL Multi-node*, *Managed Valkey Multi-node* and *Managed OpenSearch
  Multi-node*. A **Needs:** line names the tier its offering is named
  after, or the base tier.
- **Tier-variant zones:** a tier variant lists every zone its product lists. Each of these products'
  availability pages says it is available in all UpCloud locations, with one column per product or per
  storage tier and no column per plan, and the pages that state the plans (the Managed Kubernetes control
  plane page, the PostgreSQL, MySQL, Valkey and OpenSearch configurations pages, the Block Storage
  and File Storage encryption pages, the Managed Load Balancer plans and product pages) state them
  with no location caveat. File Storage is not in every location, so its variant lists exactly the
  zones of its product. Each variant's section cites those pages. This is looser than the Scaleway
  snapshot's tier-variant regions rule, which needs a source naming the tier in the region: no UpCloud
  page names a plan per zone, and UpCloud states the products and their plans without a location limit.
- **Scope:** high availability is listed at the level the documentation states in full:
  `node-high-availability` when the offering survives the loss of a node with no manual failover,
  `zone-high-availability` when it keeps serving through the loss of a whole zone. Each UpCloud zone is
  one data centre, and no product documents a service that spans zones, so no offering lists zone level.
  A **Scope:** line on each high-availability capability says why.

## Declared EU regions

`de-fra1` (Frankfurt, Germany), `dk-cph1` (Copenhagen, Denmark), `es-mad1` (Madrid, Spain), `fi-hel1`
(Helsinki, Finland), `fi-hel2` (Helsinki, Finland), `nl-ams1` (Amsterdam, the Netherlands), `pl-waw1`
(Warsaw, Poland), `se-sto1` (Stockholm, Sweden).

- Page: <https://upcloud.com/docs/getting-started/locations/>. Under "Europe" it lists these eight zones
  and also `uk-lon1` (London) and `no-svg1` (Stavanger), which are left out: the United Kingdom and Norway
  are not EU member states. The Americas (`us-chi1`, `us-nyc1`, `us-sjo1`) and Asia-Pacific (`sg-sin1`,
  `au-syd1`) zones are left out too.
- The availability pages give the country of each zone (for example "de-fra1 - Frankfurt, Germany"),
  which confirms the split.
- Recent zones, from the changelog: Stockholm opened on 2023-11-15 and Copenhagen on 2025-12-16.

## Default region

`de-fra1` (Frankfurt, Germany) is the snapshot's `defaultRegion`: the region a cost estimate uses when the user names
none (PRD #190, ADR 0024). Chosen provisionally in milestone 2, it was **confirmed in milestone 5**, when the
prices were added, because it hosts all ten offerings of the snapshot, and it still hosts all fifteen
after PRD #552 milestone 7, and all eighteen offerings after PRD #571 milestone 6 (both OpenSearch
offerings are in every declared zone). Managed Object Storage was the only offering not in every zone
(`de-fra1`, `dk-cph1`, `fi-hel2` and `se-sto1`); its region `EUROPE-2` is hosted in `de-fra1`
(*Managed Object Storage*; the availability page's "Physical location" column, checked again on
2026-11-13, still gives `DE-FRA1` for `EUROPE-2`). File Storage and its encrypted variant are the
second (every zone but `es-mad1` and `pl-waw1`, *File Storage*), and `de-fra1` hosts them. So
`dk-cph1`, `fi-hel2` and `se-sto1` still tie with it on that count.
Prices do not separate them: every price in the snapshot is UpCloud's "Global price" and applies in every
zone (*Prices*), so no zone prices a plan another one does not. `de-fra1` is kept because it was already
the default and is the first of the snapshot's eight zone codes, kept in code order.

The choice says nothing about which zone is cheapest or best: the prices used are the same everywhere.

## Offerings

### Block Storage

Category `storage.block`. Pages: <https://upcloud.com/docs/products/block-storage/availability/>,
<https://upcloud.com/docs/products/block-storage/backups/>,
<https://upcloud.com/docs/products/block-storage/tiers/>,
<https://upcloud.com/docs/products/block-storage/storage-system/>,
<https://upcloud.com/docs/products/cloud-servers/storage/>.

The base offering is a storage device created without encryption, the default: the Cloud Servers storage
page says "You can optionally create storage devices with encryption at rest enabled". The tiers MaxIOPS,
Standard and Archive add no capability ("All storage tiers share the same production model", storage system page),
so none gets an offering.

- `snapshots`: the backups page says "Backups on UpCloud are instant one-to-one snapshots of an entire
  storage device", and "On-demand backups offer instant snapshots of the selected storage devices and can
  be taken manually at any time". **Needs:** nothing beyond the base, unencrypted storage.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page says "All Block Storage tiers are available in all UpCloud locations" and marks every
  tier available in each of these zones.
- **Storage price** (pricing page, *Block Storage* table, read 2026-11-13; <https://upcloud.com/pricing/>):
  MaxIOPS "€0.220/GB/mo" in both the "Global Price" and "Helsinki Price" columns, stored as `0.2231` per
  GiB a month (0.22 × 730 / 720, *Prices*), in every zone. The offering covers every tier, and ADR 0024 allows one storage price per zone,
  so one tier's price stands for all. MaxIOPS is chosen because it is "the default storage tier for our
  Premium Cloud Servers" (tiers page), the plan type UpCloud recommends for production, because its price
  is the same in every zone, and because it is not part of the pricing change announced for 2026-11-16
  (*Prices*). It is the dearest tier, so a volume on Standard ("€0.085/GB/mo") or Archive ("€0.056/GB/mo",
  "€0.100/GB/mo" in Helsinki) is estimated high; those tiers are left out (*Left out on purpose*). The
  page says "Block Storage is priced by allocated size per GB. Resources are charged by the hour. Monthly
  prices are estimates for 1 GB based on a 30-day month", so the price is converted to a 730-hour month
  (*Prices*).

### Block Storage Encrypted

Category `storage.block`. A variant of *Block Storage* (tier-variant rule): a storage device created with
encryption at rest, an option that "can be enabled whenever a storage is created" and "cannot be enabled
after creation". Pages: <https://upcloud.com/docs/products/block-storage/encryption-at-rest/>,
<https://upcloud.com/docs/products/block-storage/backups/>,
<https://upcloud.com/docs/products/block-storage/availability/>.

- `encryption-at-rest`: the encryption page says "All block storage devices can be optionally encrypted at
  rest", using AES "with 256-bit keys". **Needs:** the encryption option.
- `snapshots`: as for *Block Storage*; the encryption page adds that "Backups and custom images created
  from an encrypted storage device are encrypted automatically", so backups hold on this option too.
  **Needs:** the encryption option, which keeps them.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page says "All Block Storage tiers are available in all UpCloud
  locations", and the encryption page says "Encryption is available for all block storage tiers", with no
  location caveat.
- **Storage price** (pricing page, *Block Storage* table, read 2026-11-13; <https://upcloud.com/pricing/>):
  `0.2231` per GiB a month, in every zone, the MaxIOPS price chosen for *Block Storage*, converted to a
  730-hour month (*Prices*). Encryption adds
  nothing: the Block Storage billing page (<https://upcloud.com/docs/products/block-storage/billing/>, read
  2026-11-13) says "Encryption at Rest is offered free of charge to all block storage devices", and the
  encryption page says "Encryption at Rest is offered free of charge". So an encrypted volume costs what
  the unencrypted volume of its tier costs, and the price is the page's, not an inferred one.

### Cloud Servers

Category `compute.vm`. Pages: <https://upcloud.com/docs/products/cloud-servers/availability/>,
<https://upcloud.com/docs/products/cloud-servers/configurations/>,
<https://upcloud.com/docs/products/networking/public-network/>,
<https://upcloud.com/docs/products/block-storage/backups/>.

- `ipv6`: the public network page says "Every Cloud Server is configured with 1 IPv4 address and 1 IPv6
  address by default", on the public network, which "allows access to the open Internet", and that "Each
  Cloud Server can have 0-5 IPv6 addresses". A public address that reaches the Internet carries traffic
  both ways, as ADR 0011's definition requires. The configurations page lists "1 public IPv4 & IPv6
  address" in the Starter and Premium plans, and public IP addresses as an add-on of the Cloud Native
  plans. **Needs:** nothing beyond the base offering.
- `snapshots`: every plan type lists backup options as an add-on (configurations page), and the backups
  page describes backups as "instant one-to-one snapshots of an entire storage device", on demand or
  scheduled. **Needs:** nothing beyond the base offering.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page says "Cloud Servers are available in all UpCloud locations", and marks the Starter,
  Premium and Cloud Native plans available in each of these zones.
- **Plans and prices** (pricing page, *Cloud Servers*, tabs *Starter*, *Premium* and *Cloud Native*, read
  2026-11-13; <https://upcloud.com/pricing/>; identifiers and included storage from the configurations
  page, <https://upcloud.com/docs/products/cloud-servers/configurations/>, read 2026-11-13): every plan of
  the three tabs, 75 in all, at its monthly list price, which is what a server running all month pays
  under the 672-hour cap (*Prices*). Each tab's prices are a "Global price", so each applies in every zone.
  vCPU is the page's "CPU cores". Included storage is the plan's own block storage: Standard tier for
  Starter, MaxIOPS for Premium ("Starter plans use Standard storage and Premium plans use MaxIOPS®
  storage", Block Storage billing page), none for Cloud Native, whose storage is an add-on ("Cloud Native
  and GPU plans don't include storage", same page).
  `STARTER-1xCPU-1GB` is "restricted to 5 instances per account" (configurations page).
- **Plan billing cap** `672` hours a month (ADR 0029): the configurations page
  (<https://upcloud.com/docs/products/cloud-servers/configurations/>, read 2026-11-13) says "Cloud Servers
  are billed hourly and capped at 672 hours (24 h x 28 days) per month", and the pricing page says under
  the *Starter*, *Premium* and *Cloud Native* tabs that the plans "are billed by the starting hour, maximum
  of 28 days per month" (saved copy of <https://upcloud.com/pricing/>, read 2026-11-14). It applies to every
  plan and zone of the offering, never to its storage price.
- **Storage price** (pricing page, *Cloud Servers*, *Additional services*, *Block Storage* table, read
  2026-11-13; <https://upcloud.com/pricing/>; Block Storage billing page,
  <https://upcloud.com/docs/products/block-storage/billing/>, read 2026-11-13): `0.2231` per GiB a
  month, in every zone, the MaxIOPS "€0.220/GB/mo" of the table converted to a 730-hour month (*Prices*), in both its "Global Price" and "Helsinki
  Price" columns. It prices the storage a server has beyond its plan's included storage. The billing page
  says how the two combine: "If the server has multiple storage devices, the largest storage that fits
  within the plan quota is counted as part of the plan. Any additional storage devices are billed per GB
  per hour", at the tier's price in either case ("MaxIOPS: No cost within quota, Billed per GB per hour";
  the same for Standard). So a server needing more than the plan includes pays the plan price plus the
  extra GiB at the price of the tier they are on, and a Cloud Native server, which includes none, pays
  for all of its storage that way. A server's extra devices "can be from any of the three available Block
  Storage tiers" (<https://upcloud.com/docs/products/cloud-servers/storage/>, read 2026-11-13), and ADR
  0024 allows one storage price per zone, so MaxIOPS stands for all, for the reasons given under *Block
  Storage*: the tier Premium plans include, the same price in every zone, and outside the pricing change
  of 2026-11-16. Extra storage on Standard ("€0.085/GB/mo"), the tier a Starter plan includes, is
  estimated high. The billing page names no rule for a single device larger than the quota; if none of a
  server's devices fits within it, the whole device is billed per GB, and the estimate, which prices only
  the storage above the quota, is low.

| Plan | Tab | CPU cores | Memory | Included storage | Page price | Stored |
|---|---|---|---|---|---|---|
| `STARTER-1xCPU-1GB` | Starter | 1 | 1 GB | 10 GB Standard | €3/mo | `3.00` |
| `STARTER-1xCPU-2GB` | Starter | 1 | 2 GB | 20 GB Standard | €6/mo | `6.00` |
| `STARTER-2xCPU-2GB` | Starter | 2 | 2 GB | 30 GB Standard | €8/mo | `8.00` |
| `STARTER-1xCPU-4GB` | Starter | 1 | 4 GB | 30 GB Standard | €10/mo | `10.00` |
| `STARTER-2xCPU-4GB` | Starter | 2 | 4 GB | 30 GB Standard | €12/mo | `12.00` |
| `STARTER-2xCPU-8GB` | Starter | 2 | 8 GB | 40 GB Standard | €18/mo | `18.00` |
| `STARTER-4xCPU-8GB` | Starter | 4 | 8 GB | 40 GB Standard | €20/mo | `20.00` |
| `STARTER-2xCPU-16GB` | Starter | 2 | 16 GB | 50 GB Standard | €24/mo | `24.00` |
| `STARTER-4xCPU-16GB` | Starter | 4 | 16 GB | 50 GB Standard | €28/mo | `28.00` |
| `PREMIUM-1xCPU-1GB` | Premium | 1 | 1 GB | 25 GB MaxIOPS | €5/mo | `5.00` |
| `PREMIUM-1xCPU-2GB` | Premium | 1 | 2 GB | 25 GB MaxIOPS | €12/mo | `12.00` |
| `PREMIUM-2xCPU-2GB` | Premium | 2 | 2 GB | 50 GB MaxIOPS | €16/mo | `16.00` |
| `PREMIUM-2xCPU-4GB` | Premium | 2 | 4 GB | 50 GB MaxIOPS | €26/mo | `26.00` |
| `PREMIUM-2xCPU-8GB` | Premium | 2 | 8 GB | 100 GB MaxIOPS | €38/mo | `38.00` |
| `PREMIUM-4xCPU-8GB` | Premium | 4 | 8 GB | 100 GB MaxIOPS | €52/mo | `52.00` |
| `PREMIUM-2xCPU-16GB` | Premium | 2 | 16 GB | 150 GB MaxIOPS | €72/mo | `72.00` |
| `PREMIUM-4xCPU-16GB` | Premium | 4 | 16 GB | 150 GB MaxIOPS | €92/mo | `92.00` |
| `PREMIUM-8xCPU-16GB` | Premium | 8 | 16 GB | 200 GB MaxIOPS | €148/mo | `148.00` |
| `PREMIUM-4xCPU-32GB` | Premium | 4 | 32 GB | 200 GB MaxIOPS | €142/mo | `142.00` |
| `PREMIUM-8xCPU-32GB` | Premium | 8 | 32 GB | 300 GB MaxIOPS | €192/mo | `192.00` |
| `PREMIUM-16xCPU-32GB` | Premium | 16 | 32 GB | 300 GB MaxIOPS | €310/mo | `310.00` |
| `PREMIUM-8xCPU-64GB` | Premium | 8 | 64 GB | 300 GB MaxIOPS | €268/mo | `268.00` |
| `PREMIUM-16xCPU-64GB` | Premium | 16 | 64 GB | 300 GB MaxIOPS | €384/mo | `384.00` |
| `PREMIUM-32xCPU-64GB` | Premium | 32 | 64 GB | 400 GB MaxIOPS | €620/mo | `620.00` |
| `PREMIUM-24xCPU-96GB` | Premium | 24 | 96 GB | 400 GB MaxIOPS | €576/mo | `576.00` |
| `PREMIUM-48xCPU-96GB` | Premium | 48 | 96 GB | 400 GB MaxIOPS | €1056/mo | `1056.00` |
| `PREMIUM-8xCPU-128GB` | Premium | 8 | 128 GB | 400 GB MaxIOPS | €480/mo | `480.00` |
| `PREMIUM-32xCPU-128GB` | Premium | 32 | 128 GB | 500 GB MaxIOPS | €768/mo | `768.00` |
| `PREMIUM-64xCPU-128GB` | Premium | 64 | 128 GB | 500 GB MaxIOPS | €1248/mo | `1248.00` |
| `PREMIUM-38xCPU-192GB` | Premium | 38 | 192 GB | 500 GB MaxIOPS | €1024/mo | `1024.00` |
| `PREMIUM-48xCPU-256GB` | Premium | 48 | 256 GB | 500 GB MaxIOPS | €1364/mo | `1364.00` |
| `PREMIUM-64xCPU-384GB` | Premium | 64 | 384 GB | 500 GB MaxIOPS | €1992/mo | `1992.00` |
| `PREMIUM-80xCPU-512GB` | Premium | 80 | 512 GB | 500 GB MaxIOPS | €2552/mo | `2552.00` |
| `CLOUDNATIVE-1xCPU-4GB` | Cloud Native | 1 | 4 GB | none | €12/mo | `12.00` |
| `CLOUDNATIVE-2xCPU-4GB` | Cloud Native | 2 | 4 GB | none | €15/mo | `15.00` |
| `CLOUDNATIVE-1xCPU-8GB` | Cloud Native | 1 | 8 GB | none | €20/mo | `20.00` |
| `CLOUDNATIVE-2xCPU-8GB` | Cloud Native | 2 | 8 GB | none | €24/mo | `24.00` |
| `CLOUDNATIVE-4xCPU-8GB` | Cloud Native | 4 | 8 GB | none | €32/mo | `32.00` |
| `CLOUDNATIVE-2xCPU-16GB` | Cloud Native | 2 | 16 GB | none | €34/mo | `34.00` |
| `CLOUDNATIVE-4xCPU-16GB` | Cloud Native | 4 | 16 GB | none | €68/mo | `68.00` |
| `CLOUDNATIVE-6xCPU-16GB` | Cloud Native | 6 | 16 GB | none | €74/mo | `74.00` |
| `CLOUDNATIVE-8xCPU-16GB` | Cloud Native | 8 | 16 GB | none | €80/mo | `80.00` |
| `CLOUDNATIVE-4xCPU-24GB` | Cloud Native | 4 | 24 GB | none | €72/mo | `72.00` |
| `CLOUDNATIVE-6xCPU-24GB` | Cloud Native | 6 | 24 GB | none | €78/mo | `78.00` |
| `CLOUDNATIVE-8xCPU-24GB` | Cloud Native | 8 | 24 GB | none | €84/mo | `84.00` |
| `CLOUDNATIVE-12xCPU-24GB` | Cloud Native | 12 | 24 GB | none | €90/mo | `90.00` |
| `CLOUDNATIVE-4xCPU-32GB` | Cloud Native | 4 | 32 GB | none | €90/mo | `90.00` |
| `CLOUDNATIVE-8xCPU-32GB` | Cloud Native | 8 | 32 GB | none | €130/mo | `130.00` |
| `CLOUDNATIVE-12xCPU-32GB` | Cloud Native | 12 | 32 GB | none | €145/mo | `145.00` |
| `CLOUDNATIVE-16xCPU-32GB` | Cloud Native | 16 | 32 GB | none | €160/mo | `160.00` |
| `CLOUDNATIVE-4xCPU-48GB` | Cloud Native | 4 | 48 GB | none | €160/mo | `160.00` |
| `CLOUDNATIVE-8xCPU-48GB` | Cloud Native | 8 | 48 GB | none | €190/mo | `190.00` |
| `CLOUDNATIVE-16xCPU-48GB` | Cloud Native | 16 | 48 GB | none | €230/mo | `230.00` |
| `CLOUDNATIVE-8xCPU-64GB` | Cloud Native | 8 | 64 GB | none | €220/mo | `220.00` |
| `CLOUDNATIVE-16xCPU-64GB` | Cloud Native | 16 | 64 GB | none | €270/mo | `270.00` |
| `CLOUDNATIVE-20xCPU-64GB` | Cloud Native | 20 | 64 GB | none | €285/mo | `285.00` |
| `CLOUDNATIVE-32xCPU-64GB` | Cloud Native | 32 | 64 GB | none | €300/mo | `300.00` |
| `CLOUDNATIVE-8xCPU-96GB` | Cloud Native | 8 | 96 GB | none | €240/mo | `240.00` |
| `CLOUDNATIVE-16xCPU-96GB` | Cloud Native | 16 | 96 GB | none | €340/mo | `340.00` |
| `CLOUDNATIVE-20xCPU-96GB` | Cloud Native | 20 | 96 GB | none | €380/mo | `380.00` |
| `CLOUDNATIVE-8xCPU-128GB` | Cloud Native | 8 | 128 GB | none | €340/mo | `340.00` |
| `CLOUDNATIVE-16xCPU-128GB` | Cloud Native | 16 | 128 GB | none | €370/mo | `370.00` |
| `CLOUDNATIVE-32xCPU-128GB` | Cloud Native | 32 | 128 GB | none | €460/mo | `460.00` |
| `CLOUDNATIVE-16xCPU-192GB` | Cloud Native | 16 | 192 GB | none | €560/mo | `560.00` |
| `CLOUDNATIVE-32xCPU-192GB` | Cloud Native | 32 | 192 GB | none | €670/mo | `670.00` |
| `CLOUDNATIVE-64xCPU-192GB` | Cloud Native | 64 | 192 GB | none | €700/mo | `700.00` |
| `CLOUDNATIVE-24xCPU-256GB` | Cloud Native | 24 | 256 GB | none | €720/mo | `720.00` |
| `CLOUDNATIVE-32xCPU-256GB` | Cloud Native | 32 | 256 GB | none | €740/mo | `740.00` |
| `CLOUDNATIVE-64xCPU-256GB` | Cloud Native | 64 | 256 GB | none | €820/mo | `820.00` |
| `CLOUDNATIVE-32xCPU-384GB` | Cloud Native | 32 | 384 GB | none | €880/mo | `880.00` |
| `CLOUDNATIVE-48xCPU-384GB` | Cloud Native | 48 | 384 GB | none | €920/mo | `920.00` |
| `CLOUDNATIVE-64xCPU-384GB` | Cloud Native | 64 | 384 GB | none | €980/mo | `980.00` |
| `CLOUDNATIVE-48xCPU-512GB` | Cloud Native | 48 | 512 GB | none | €1200/mo | `1200.00` |
| `CLOUDNATIVE-64xCPU-512GB` | Cloud Native | 64 | 512 GB | none | €1400/mo | `1400.00` |
| `CLOUDNATIVE-80xCPU-512GB` | Cloud Native | 80 | 512 GB | none | €1800/mo | `1800.00` |

### File Storage

Category `storage.file` (PRD #552 milestone 7). Pages: <https://upcloud.com/docs/products/file-storage/>,
<https://upcloud.com/docs/products/file-storage/concepts/>,
<https://upcloud.com/docs/products/file-storage/availability/>,
<https://upcloud.com/docs/products/file-storage/encryption-at-rest/>,
<https://upcloud.com/docs/changelog/2026-02-06-file-storage/>, all fetched 2026-11-27.

A managed NFS share: the product page calls it "managed Network File System (NFS) storage", and the
concepts page says "File Storage supports NFS protocol version 4.1." It is generally available: the
changelog entry of 2026-02-06 is "File Storage over NFS released", and neither the product pages nor the
pricing page label it beta (the pricing page labels Container Registry "Beta Plans", by contrast). The
base offering is an instance created without encryption, the default (tier-variant rule): encryption "must
be enabled when creating the File Storage instance" (encryption page), so the encrypted instance is the
variant *File Storage Encrypted*.

- No capability. `snapshots` and node- or zone-level high availability are not stated (*Left out on
  purpose*). **Needs:** nothing.
- Regions `de-fra1`, `dk-cph1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `se-sto1`: the availability page marks
  these zones "Available", and marks `es-mad1` and `pl-waw1` "-". The changelogs agree (the 2026-06-18
  expansion and the 2026-09-17 Copenhagen entry).
- **Storage price** (saved copy of <https://upcloud.com/pricing/>, read 2026-11-27, *File Storage*,
  "Global price"): "250 GB", "€37.50/mo", "€0.15 per GiB", and "Additional storage" "€0.15 per GiB", with
  "Resources are charged by the hour. Monthly prices are estimates based on a 30-day month." Stored as
  `0.1521` per GiB a month (0.15 × 730 / 720, *Prices*), in every zone of the offering. The page gives no
  hourly figure; the concepts page names the instance as "The main storage container and billing unit".
- **Minimum billed size** (decided question 10, issue #558, ADR 0055, *Prices*): 250 GiB, in steps of
  50 GiB, up to 25,000 GiB ("File Storage instances are available starting from 250 GiB to a maximum of
  25,000 GiB per instance" and "An instance size cannot be shrunk", concepts page; "Scale up by 50 GiB
  increments", pricing page). Stored as `minimumStorageGiB` `250`: a share below 250 GiB is priced at
  250 GiB (50 GiB: 250 × 0.1521 = 38.03, not 7.61). 250 × 0.15 = €37.50, the page's own first row. The
  50 GiB steps are not modelled.

### File Storage Encrypted

Category `storage.file`. A variant of *File Storage* (tier-variant rule): an instance created with
encryption at rest. Pages: <https://upcloud.com/docs/products/file-storage/encryption-at-rest/>,
<https://upcloud.com/docs/products/file-storage/availability/>,
<https://upcloud.com/docs/products/file-storage/concepts/>, all fetched 2026-11-27.

- `encryption-at-rest`: the encryption page says "File Storage instances can be initialized with
  encryption support." and "Encryption is performed using the Advanced Encryption Standard (AES) with
  256-bit keys." The pricing page lists "Encryption at rest" among File Storage's features. **Needs:**
  encryption chosen at creation: "Encryption at rest must be enabled when creating the File Storage
  instance. It cannot be enabled or disabled for an existing instance."
- Regions `de-fra1`, `dk-cph1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `se-sto1` (tier-variant zones): the zones
  of *File Storage*; the encryption page states the option with no location caveat.
- **Storage price** (saved copy of <https://upcloud.com/pricing/>, read 2026-11-27, *File Storage*):
  `0.1521` per GiB a month, as *File Storage*. Encryption adds nothing: "Encryption at rest is offered
  free of charge" (encryption page). The minimum billed size of *File Storage* applies, stored as
  `minimumStorageGiB` `250` ("File Storage instances are available starting from 250 GiB", concepts
  page).

### Managed Kubernetes

Category `kubernetes.managed`. Pages: <https://upcloud.com/docs/products/managed-kubernetes/availability/>,
<https://upcloud.com/docs/products/managed-kubernetes/control-plane/>,
<https://upcloud.com/docs/products/managed-kubernetes/billing/>.

The base offering is the lowest control-plane plan, **Development** (`dev-md`), which the control plane
page says "runs a single control plane instance, with one API server and one etcd member, so it has no
redundancy". The billing page lists it with "No high availability". It lists no capability: autoscaling
and encryption are left out (*Left out on purpose*), and high availability comes with the Production
plan, the variant *Managed Kubernetes Production*. Worker nodes are Cloud Servers (billing page); no
capability follows from that.

- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page says "Managed Kubernetes is available in all UpCloud locations" and marks each of
  these zones.
- **Plans and prices** (pricing page, *Managed Kubernetes*, *Control plane* and *Data plane*, and
  *Cloud Servers*, read 2026-11-13; <https://upcloud.com/pricing/>; Managed Kubernetes billing page,
  <https://upcloud.com/docs/products/managed-kubernetes/billing/>, read 2026-11-13). **Fixed fee per
  cluster** (the control plane, ADR 0026): this offering stands for the Development control plane, which
  costs "€0/mo" on the pricing page (saved copy of <https://upcloud.com/pricing/>, read 2026-11-13,
  *Managed Kubernetes*, *Control plane*) and is "Free of charge" on the billing page (fetched 2026-11-14).
  It is recorded as an explicit `0.00` in every zone of the offering, as the OVHcloud snapshot records its
  free control plane, so an estimate reads it as known to be free rather than unknown. Worker nodes are
  Cloud Servers: the billing page says the data plane "is billed by the Worker node according to the
  selected configuration" and "Worker nodes can use Starter, Premium, Cloud Native and GPU plans with at
  least 2 GB of memory". So a plan is a **worker node plan at its *Cloud Servers* price**, and an estimate
  counts nodes. The plans are every *Cloud Servers* plan with at least 2 GB of memory, except the Cloud
  Native plans: 31 of the 75 (`STARTER-1xCPU-1GB` and `PREMIUM-1xCPU-1GB` are below the minimum), at the
  same monthly list prices: the data plane table says "All node plans are billed by the starting hour,
  maximum of 28 days per month". The 42 Cloud Native plans include no storage, every node needs a disk,
  and this offering has no storage price, so a Cloud Native plan would price a node without its disk; GPU
  plans are left out too (*Left out on purpose*). Included storage is as for *Cloud Servers*.
- **Plan billing cap** `672` hours a month (ADR 0029), as for *Cloud Servers*: the pricing page says under
  the *Data plane* table that "All node plans are billed by the starting hour, maximum of 28 days per
  month" (saved copy of <https://upcloud.com/pricing/>, read 2026-11-14), and worker nodes are Cloud
  Servers, "capped at 672 hours (24 h x 28 days) per month" (configurations page,
  <https://upcloud.com/docs/products/cloud-servers/configurations/>, read 2026-11-13). It caps the node
  plans only; the control-plane fee is not capped.
- **No storage price.** Worker-node storage beyond a plan's included storage is not priced: no page read
  on 2026-11-13 gives a per-GiB price for it (*Left out on purpose*). A sized node needing more disk than
  its plan includes is "not estimated" (PRD #190 milestone 6).

| Plan | Tab | CPU cores | Memory | Included storage | Page price | Stored |
|---|---|---|---|---|---|---|
| `STARTER-1xCPU-2GB` | Starter | 1 | 2 GB | 20 GB Standard | €6/mo | `6.00` |
| `STARTER-2xCPU-2GB` | Starter | 2 | 2 GB | 30 GB Standard | €8/mo | `8.00` |
| `STARTER-1xCPU-4GB` | Starter | 1 | 4 GB | 30 GB Standard | €10/mo | `10.00` |
| `STARTER-2xCPU-4GB` | Starter | 2 | 4 GB | 30 GB Standard | €12/mo | `12.00` |
| `STARTER-2xCPU-8GB` | Starter | 2 | 8 GB | 40 GB Standard | €18/mo | `18.00` |
| `STARTER-4xCPU-8GB` | Starter | 4 | 8 GB | 40 GB Standard | €20/mo | `20.00` |
| `STARTER-2xCPU-16GB` | Starter | 2 | 16 GB | 50 GB Standard | €24/mo | `24.00` |
| `STARTER-4xCPU-16GB` | Starter | 4 | 16 GB | 50 GB Standard | €28/mo | `28.00` |
| `PREMIUM-1xCPU-2GB` | Premium | 1 | 2 GB | 25 GB MaxIOPS | €12/mo | `12.00` |
| `PREMIUM-2xCPU-2GB` | Premium | 2 | 2 GB | 50 GB MaxIOPS | €16/mo | `16.00` |
| `PREMIUM-2xCPU-4GB` | Premium | 2 | 4 GB | 50 GB MaxIOPS | €26/mo | `26.00` |
| `PREMIUM-2xCPU-8GB` | Premium | 2 | 8 GB | 100 GB MaxIOPS | €38/mo | `38.00` |
| `PREMIUM-4xCPU-8GB` | Premium | 4 | 8 GB | 100 GB MaxIOPS | €52/mo | `52.00` |
| `PREMIUM-2xCPU-16GB` | Premium | 2 | 16 GB | 150 GB MaxIOPS | €72/mo | `72.00` |
| `PREMIUM-4xCPU-16GB` | Premium | 4 | 16 GB | 150 GB MaxIOPS | €92/mo | `92.00` |
| `PREMIUM-8xCPU-16GB` | Premium | 8 | 16 GB | 200 GB MaxIOPS | €148/mo | `148.00` |
| `PREMIUM-4xCPU-32GB` | Premium | 4 | 32 GB | 200 GB MaxIOPS | €142/mo | `142.00` |
| `PREMIUM-8xCPU-32GB` | Premium | 8 | 32 GB | 300 GB MaxIOPS | €192/mo | `192.00` |
| `PREMIUM-16xCPU-32GB` | Premium | 16 | 32 GB | 300 GB MaxIOPS | €310/mo | `310.00` |
| `PREMIUM-8xCPU-64GB` | Premium | 8 | 64 GB | 300 GB MaxIOPS | €268/mo | `268.00` |
| `PREMIUM-16xCPU-64GB` | Premium | 16 | 64 GB | 300 GB MaxIOPS | €384/mo | `384.00` |
| `PREMIUM-32xCPU-64GB` | Premium | 32 | 64 GB | 400 GB MaxIOPS | €620/mo | `620.00` |
| `PREMIUM-24xCPU-96GB` | Premium | 24 | 96 GB | 400 GB MaxIOPS | €576/mo | `576.00` |
| `PREMIUM-48xCPU-96GB` | Premium | 48 | 96 GB | 400 GB MaxIOPS | €1056/mo | `1056.00` |
| `PREMIUM-8xCPU-128GB` | Premium | 8 | 128 GB | 400 GB MaxIOPS | €480/mo | `480.00` |
| `PREMIUM-32xCPU-128GB` | Premium | 32 | 128 GB | 500 GB MaxIOPS | €768/mo | `768.00` |
| `PREMIUM-64xCPU-128GB` | Premium | 64 | 128 GB | 500 GB MaxIOPS | €1248/mo | `1248.00` |
| `PREMIUM-38xCPU-192GB` | Premium | 38 | 192 GB | 500 GB MaxIOPS | €1024/mo | `1024.00` |
| `PREMIUM-48xCPU-256GB` | Premium | 48 | 256 GB | 500 GB MaxIOPS | €1364/mo | `1364.00` |
| `PREMIUM-64xCPU-384GB` | Premium | 64 | 384 GB | 500 GB MaxIOPS | €1992/mo | `1992.00` |
| `PREMIUM-80xCPU-512GB` | Premium | 80 | 512 GB | 500 GB MaxIOPS | €2552/mo | `2552.00` |

### Managed Kubernetes Production

Category `kubernetes.managed`. A variant of *Managed Kubernetes* (tier-variant rule): a cluster on the
**Production** control-plane plan (`prod-md-ha`). Pages:
<https://upcloud.com/docs/products/managed-kubernetes/control-plane/>,
<https://upcloud.com/docs/products/managed-kubernetes/billing/>,
<https://upcloud.com/docs/products/managed-kubernetes/availability/>,
<https://upcloud.com/docs/products/managed-kubernetes/data-plane/>,
<https://upcloud.com/docs/products/managed-kubernetes/faq/>.

- `node-high-availability`: the control plane page says the Production plan "runs a highly available
  control plane with three API servers and a three-member etcd cluster. The etcd members run on separate
  hosts." The billing page lists it with "High Availability". Three API servers and a three-member etcd
  on separate hosts keep the control plane serving through the loss of a host with no manual action.
  **Needs:** the Production plan. **Scope:** node level only. The cluster lives in one zone (its nodes
  are connected through private networks "in the same zone as the Managed Kubernetes cluster", data plane page, and "Worker nodes
  are deployed to the same zone as the cluster is located in", Kubernetes FAQ), and a
  zone is one data centre, so zone level is not claimed.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page says "Managed Kubernetes is available in all UpCloud
  locations", with one column for the product and none per plan, and the control plane page states both
  plans with no location caveat.
- **Plans and prices** (pricing page, *Managed Kubernetes*, *Control plane* and *Data plane*, and
  *Cloud Servers*, read 2026-11-13; <https://upcloud.com/pricing/>; Managed Kubernetes billing page,
  <https://upcloud.com/docs/products/managed-kubernetes/billing/>, read 2026-11-13): the worker node plans
  and prices are those of *Managed Kubernetes*, for the same reasons: the data plane does not depend on the
  control plane plan. So they are the same 31 Starter and Premium plans, without the 42 Cloud Native
  plans, which include no storage while this offering has no storage price either.
- **Fixed fee per cluster** (the control plane, ADR 0026): the Production control plane costs "€60/mo"
  per cluster (saved copy of <https://upcloud.com/pricing/>, read 2026-11-13, *Managed Kubernetes*,
  *Control plane*). The page's footer under that table says "Resources are charged by the hour. Monthly
  prices are estimates based on a 30-day month.", and the billing page
  (<https://upcloud.com/docs/products/managed-kubernetes/billing/>, fetched 2026-11-14) says "Billed per
  hour". So it is converted like every other hourly-billed UpCloud price (*Prices*): 60 × 730 / 720 =
  60.833333… → `60.8333` (half up, 4 decimal places), recorded once in every zone of the offering. A
  plan is multiplied by the node count; the fee is charged once per cluster, never per node. Milestone 6
  of PRD #190 scales fixed fees by `hoursPerMonth` / 730 (ADR 0026); the plan billing cap below never
  applies to it (ADR 0029).
- **Plan billing cap** `672` hours a month on the worker node plans (ADR 0029), as for *Managed
  Kubernetes*: "All node plans are billed by the starting hour, maximum of 28 days per month" (pricing
  page, *Data plane*, saved copy of <https://upcloud.com/pricing/>, read 2026-11-14), and Cloud Servers are
  "capped at 672 hours (24 h x 28 days) per month" (configurations page,
  <https://upcloud.com/docs/products/cloud-servers/configurations/>, read 2026-11-13). The control
  plane's footer says instead "Resources are charged by the hour. Monthly prices are estimates based on a
  30-day month.", so the fee above stays uncapped.
- **No storage price**, as for *Managed Kubernetes*: worker-node storage beyond a plan's included storage
  is not priced (*Left out on purpose*), and a sized node needing more disk than its plan includes is "not
  estimated" (PRD #190 milestone 6).

| Plan | Tab | CPU cores | Memory | Included storage | Page price | Stored |
|---|---|---|---|---|---|---|
| `STARTER-1xCPU-2GB` | Starter | 1 | 2 GB | 20 GB Standard | €6/mo | `6.00` |
| `STARTER-2xCPU-2GB` | Starter | 2 | 2 GB | 30 GB Standard | €8/mo | `8.00` |
| `STARTER-1xCPU-4GB` | Starter | 1 | 4 GB | 30 GB Standard | €10/mo | `10.00` |
| `STARTER-2xCPU-4GB` | Starter | 2 | 4 GB | 30 GB Standard | €12/mo | `12.00` |
| `STARTER-2xCPU-8GB` | Starter | 2 | 8 GB | 40 GB Standard | €18/mo | `18.00` |
| `STARTER-4xCPU-8GB` | Starter | 4 | 8 GB | 40 GB Standard | €20/mo | `20.00` |
| `STARTER-2xCPU-16GB` | Starter | 2 | 16 GB | 50 GB Standard | €24/mo | `24.00` |
| `STARTER-4xCPU-16GB` | Starter | 4 | 16 GB | 50 GB Standard | €28/mo | `28.00` |
| `PREMIUM-1xCPU-2GB` | Premium | 1 | 2 GB | 25 GB MaxIOPS | €12/mo | `12.00` |
| `PREMIUM-2xCPU-2GB` | Premium | 2 | 2 GB | 50 GB MaxIOPS | €16/mo | `16.00` |
| `PREMIUM-2xCPU-4GB` | Premium | 2 | 4 GB | 50 GB MaxIOPS | €26/mo | `26.00` |
| `PREMIUM-2xCPU-8GB` | Premium | 2 | 8 GB | 100 GB MaxIOPS | €38/mo | `38.00` |
| `PREMIUM-4xCPU-8GB` | Premium | 4 | 8 GB | 100 GB MaxIOPS | €52/mo | `52.00` |
| `PREMIUM-2xCPU-16GB` | Premium | 2 | 16 GB | 150 GB MaxIOPS | €72/mo | `72.00` |
| `PREMIUM-4xCPU-16GB` | Premium | 4 | 16 GB | 150 GB MaxIOPS | €92/mo | `92.00` |
| `PREMIUM-8xCPU-16GB` | Premium | 8 | 16 GB | 200 GB MaxIOPS | €148/mo | `148.00` |
| `PREMIUM-4xCPU-32GB` | Premium | 4 | 32 GB | 200 GB MaxIOPS | €142/mo | `142.00` |
| `PREMIUM-8xCPU-32GB` | Premium | 8 | 32 GB | 300 GB MaxIOPS | €192/mo | `192.00` |
| `PREMIUM-16xCPU-32GB` | Premium | 16 | 32 GB | 300 GB MaxIOPS | €310/mo | `310.00` |
| `PREMIUM-8xCPU-64GB` | Premium | 8 | 64 GB | 300 GB MaxIOPS | €268/mo | `268.00` |
| `PREMIUM-16xCPU-64GB` | Premium | 16 | 64 GB | 300 GB MaxIOPS | €384/mo | `384.00` |
| `PREMIUM-32xCPU-64GB` | Premium | 32 | 64 GB | 400 GB MaxIOPS | €620/mo | `620.00` |
| `PREMIUM-24xCPU-96GB` | Premium | 24 | 96 GB | 400 GB MaxIOPS | €576/mo | `576.00` |
| `PREMIUM-48xCPU-96GB` | Premium | 48 | 96 GB | 400 GB MaxIOPS | €1056/mo | `1056.00` |
| `PREMIUM-8xCPU-128GB` | Premium | 8 | 128 GB | 400 GB MaxIOPS | €480/mo | `480.00` |
| `PREMIUM-32xCPU-128GB` | Premium | 32 | 128 GB | 500 GB MaxIOPS | €768/mo | `768.00` |
| `PREMIUM-64xCPU-128GB` | Premium | 64 | 128 GB | 500 GB MaxIOPS | €1248/mo | `1248.00` |
| `PREMIUM-38xCPU-192GB` | Premium | 38 | 192 GB | 500 GB MaxIOPS | €1024/mo | `1024.00` |
| `PREMIUM-48xCPU-256GB` | Premium | 48 | 256 GB | 500 GB MaxIOPS | €1364/mo | `1364.00` |
| `PREMIUM-64xCPU-384GB` | Premium | 64 | 384 GB | 500 GB MaxIOPS | €1992/mo | `1992.00` |
| `PREMIUM-80xCPU-512GB` | Premium | 80 | 512 GB | 500 GB MaxIOPS | €2552/mo | `2552.00` |

### Managed Load Balancer

Category `network.loadbalancer` (PRD #552 milestone 7). Pages:
<https://upcloud.com/docs/products/managed-load-balancer/>,
<https://upcloud.com/docs/products/managed-load-balancer/availability/>,
<https://upcloud.com/docs/products/managed-load-balancer/plans/>,
<https://upcloud.com/docs/products/managed-load-balancer/maintenance/>,
<https://upcloud.com/docs/products/managed-load-balancer/hostnames-and-ip-addresses/>,
<https://upcloud.com/docs/guides/get-started-upcloud-load-balancer/>, all fetched 2026-11-27, and the API
reference <https://developers.upcloud.com/1.3/17-managed-loadbalancer/>, fetched 2026-11-27.

The base offering is a load balancer on one Standard node, the Essentials and Development plans
(tier-variant rule): neither adds a capability. The Production plans add `node-high-availability`, so
they are the variant *Managed Load Balancer Production*.

- No capability. `udp`: "mode tcp / http ... When load balancer operating in tcp mode it acts as a layer
  4 proxy. In http mode it acts as a layer 7 proxy." (API reference, frontend attributes) and "Select
  between HTTP(S) and TCP modes" (getting-started guide); no page names UDP. `ipv6`: "Currently only IPv4
  network family is supported." (API reference, the load balancer's `networks` attribute), so the
  service's networks, public and private, are IPv4 only, though backend members accept "IPv4 / IPv6
  address". `zone-high-availability`: a load balancer is created in one zone ("Location is the data
  centre in which the Load Balancer will be created", getting-started guide),
  and a floating IP "must be in the same location as the load balancer" (hostnames page). **Needs:**
  the Essentials or Development plan, one Standard node.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page marks each of these zones "Available" in its one column "Managed Load Balancer".
- **No plan and no price** (PRD #552 decided question 6): the estimate says "not priced", never 0. For
  reference only, the plans page and the pricing page (saved copy of <https://upcloud.com/pricing/>, read
  2026-11-27, *Managed Load Balancer*) give: Essentials (`essentials`, 1 node, 1,000 sessions, "€0/mo",
  "up to 5 load balancers on the Essentials plan" per account), Development (`development`, 1 node,
  1,000 sessions, "€10/mo"), Production S (`production-small`, 2 nodes, 50,000 sessions per node,
  "€30/mo") and Production M (`production-medium`, 5 nodes, "€75/mo"). Which plan a source load balancer
  needs depends on its session count, which an inventory never records.

### Managed Load Balancer Production

Category `network.loadbalancer` (PRD #552 milestone 7). A variant of *Managed Load Balancer*
(tier-variant rule): a load balancer on a **Production** plan (Production S or Production M). Pages:
those of *Managed Load Balancer*, and the product page, saved copy of
<https://upcloud.com/products/managed-load-balancer/>, read 2026-11-27.

- `node-high-availability`: the product page's pricing table gives Production S "2 High-availability
  nodes" and Production M "5 High-availability nodes", where Essentials and Development have "1 Standard
  node". The page says "While common solutions of load balancing allow developers to build resilience in
  the backend, the load balancer itself can often become a single point of failure. Not so with UpCloud's
  Load Balancer! Not only does the Load Balancer benefit from our N+1 redundancy, but it also allows
  running two concurrent Load Balancer nodes for the ultimate resilient cloud infrastructure!", and
  "Updates are performed as rolling updates, meaning zero downtime for multi-node services." Two or more
  concurrently serving nodes keep the load balancer serving through the loss of one node with no manual
  failover. **Needs:** a Production plan (Production S or Production M). **Scope:** node level only. A
  load balancer is created in one zone ("Location is the data centre in which the Load Balancer will be
  created", getting-started guide), and a zone is one data centre, so zone level is not claimed.
  **Reached only from a stated capability:** no source rule derives `node-high-availability` for a
  `network.loadbalancer` resource yet, so the variant is chosen only from an inventory that states it;
  a discovered load balancer ties the two offerings, as in the Azure example
  (`test/e2e/testdata/examples-azure-all.golden`). This is milestone 7's decision D4 (the load
  balancer's capabilities: no `udp`, no `ipv6`, no price, and first no Production variant), reversed by
  the maintainer on 2026-11-27 for failover only, which the tests' "decision D4" comments name.
- No other capability: `udp` and `ipv6` as for *Managed Load Balancer* (*Left out on purpose*).
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page marks each of these zones "Available" in its one column
  "Managed Load Balancer", with none per plan, and the plans page and the product page state the
  Production plans with no location caveat.
- **No plan and no price** (PRD #552 decided question 6), as for *Managed Load Balancer*: the estimate
  says "not priced", never 0.

### Managed MySQL

Category `database.mysql`. Pages: <https://upcloud.com/docs/products/managed-mysql/availability/>,
<https://upcloud.com/docs/products/managed-mysql/configurations/>,
<https://upcloud.com/docs/products/managed-mysql/backups/>,
<https://upcloud.com/docs/products/managed-mysql/encryption/>,
<https://upcloud.com/docs/getting-started/encryption/>.

The base offering is a single-node service, the lowest tier: the configurations page says "Developer
compute plans run on a single node", and Standard and High Memory plans "can run on 1, 2, or 3 nodes". A
cluster of two or three nodes is the variant *Managed MySQL Multi-node*.

- `point-in-time-restore`: the backups page says "Each Managed Database plan includes automated backups",
  which "allows users to restore to any given point in time (PITR) within the selected retention window".
  A restore creates a new service. **Needs:** nothing beyond the base, single-node tier.
- `encryption-at-rest`: the encryption page says "Data-at-rest encryption covers both active service
  instances and backups", with full-volume LUKS encryption, and the encryption overview says "Managed
  Databases generate a unique key for each service instance and volume". **Needs:** nothing beyond the
  base, single-node tier.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page marks each of these zones available.

- **Plans and prices** (pricing page, *Managed Databases*, *Relational databases*, tabs *Standard* and
  *High Memory* for "MySQL & PostgreSQL", and its *Additional services*, read 2026-11-13;
  <https://upcloud.com/pricing/>; identifiers and sizes from the configurations page,
  <https://upcloud.com/docs/products/managed-mysql/configurations/>, read 2026-11-13). The page gives one
  table for both engines, so MySQL and PostgreSQL have the same plans and prices. A service is "configured
  from four components that you select separately": compute ("the CPU cores and memory of each node"),
  storage, nodes and backups (configurations page). A plan is one compute plan on **one node**, the base
  offering's single-node tier, at the page's "Global price": the first node's price, with no discount for
  more nodes. vCPU and memory are the page's "Cores" and "Memory". Included storage is `0`: storage is
  selected and billed separately, so no plan includes any. The 15-day point-in-time backups ("PITR backup
  days" 15) are included in the price; "Extended 31-day backup retention" costs extra and is not recorded.
  The prices are the page's 30-day monthly figures converted to a 730-hour month, × 730 / 720 and
  rounded half up to 4 decimal places (*Prices*): €60/mo is stored as `60.8333`. The Developer plans are left out (*Left out
  on purpose*).
- **Fixed node count** (issue #817, ADR 0055): exactly 1 node. This offering is the single-node tier;
  the pricing page (the maintainer's saved copy, re-read 2026-12-01) says "Standard and High Memory plan
  Managed Databases for MySQL and PostgreSQL are available with 1 to 3 database nodes", and prices the
  second and third node in its *High Availability* table ("Plan / Second Node / Third Node", Standard
  and High Memory "-10%" and "-30%"), which the multi-node tier holds. Stored as `nodeCount` `1` to `1`:
  a 2- or 3-node service is priced on the multi-node tier when it is a candidate (ADR 0055), and a
  1-node one here, at the single-node price.
- **Storage price**: the page's *Storage* table gives the "Additional Storage" price of the Standard and
  High Memory plans as "MaxIOPS – €0.10/GB/mo", stored as `0.1014` per GiB a month (0.10 × 730 / 720,
  *Prices*), in every zone. On one
  node it is the price of a GiB of the service's data. Each plan has a minimum storage size (10, 80 or
  500 GiB, configurations pages), which is billed whatever the data size: stored since 2026-12-04 as
  each plan's `minimumStorageGiB` (*Plan minimum storage*, below).
  **The per-plan minimum was not recorded until 2026-12-04** (issue #817, item 2b, checked 2026-12-01): no page the
  maintainer saved for the December 2026 check states it. The pricing page gives ranges per tier only
  (the Standard and High Memory cards' "Storage 10 GB – 7 TB"; "storage ranging from 10 GB up to 7 TiB
  for MySQL and 15 TiB for PostgreSQL plans"), and its "from 10 GB", "from 80 GB", "from 500 GB" and
  "from 3 TB" are the column heads of the *Backups* table (extended backup prices by storage size), not
  plan minimums. The configurations page that gave 10, 80 or 500 GiB was not saved, so the figures
  wait for a re-read. The snapshot cannot hold them yet either: `minimumStorageGiB` is one value per
  offering and is refused on a database offering (ADR 0055), so a per-plan minimum needs a plan key,
  an amendment to ADR 0055.
  **Re-checked on 2026-12-04:** the product pages the maintainer saved that day,
  <https://upcloud.com/mysql-managed-databases/> and <https://upcloud.com/postgresql-managed-databases/>,
  do not state it for the snapshot's plans either. Both pages have the same "1 Node", "2 Nodes" and
  "3 Nodes" tabs, each a table "Memory | Cores | Storage | PITR backup days | Price" with one price per
  row (a monthly price and its hourly rate) beside that row's storage and no separate storage price on
  the page; the only other storage figures are the cards' storage ranges ("25 – 100 GB",
  "50 GB – 2TB", "100 GB – 2 TB") and their "Additional storage up to 200 GB" ("1 Node") or
  "Additional storage up to 8 TB" ("2 Nodes" and "3 Nodes") bullets. Their first and last rows, as
  Memory, Cores, Storage and Price: "1 Node", 1 GB, 1 core, 10 GB, €8/mo to 4 GB, 2 cores, 50 GB, €60/mo;
  "2 Nodes", 4 GB, 2 cores, 50 GB, €100/mo to 128 GB, 20 cores, 2 TB, €2800/mo; "3 Nodes", 4 GB,
  2 cores, 100 GB, €175/mo to 128 GB, 20 cores, 2 TB, €3980/mo. These are separate offerings, priced
  as a whole; the pricing page was not re-read on 2026-12-04, so the stored `rdb.*` prices are still
  the 2026-12-01 page's and stay as they are.
  **One discrepancy:** the 32 GB and 64 GB rows of both the "2 Nodes" and "3 Nodes" tabs have the
  cores and memory of `rdb.standard.8CPU-32GB` and `rdb.standard.16CPU-64GB`: 32 GB, 8 cores, 100 GB,
  €750/mo (2 nodes) and 32 GB, 8 cores, 200 GB, €1120/mo (3 nodes); 64 GB, 16 cores, 1 TB, €1600/mo
  (2 nodes) and €2240/mo (3 nodes). The pricing page of 2026-12-01 prices those plans at "€317/mo" and
  "€665/mo" for the first node (the second and third at -10% and -30%, *High Availability* table),
  with storage billed apart ("MaxIOPS – €0.10/GB/mo"), so the product pages price the same compute
  differently, and the stored prices may need a re-read of the pricing page (still open). The
  snapshot keeps the pricing page's plans and prices, and nothing from the product pages is recorded.
- **Plan minimum storage** (issue #817, item 2b, ADR 0055 as amended): from the configurations pages
  <https://upcloud.com/docs/products/managed-mysql/configurations/> and
  <https://upcloud.com/docs/products/managed-postgresql/configurations/>, each fetched live on
  2026-12-04 (HTTP 200) and read as data from a scratch directory, never committed. Issue #817's
  *Done when* asks for "a saved public page"; the dated live fetch, with its status and the quotes
  below, is the record here instead, because pages under `/docs/` answer automated clients (HTTP 200)
  and can be fetched again to re-check them, unlike the product and pricing pages, which answer 403
  and the maintainer saves by hand. Both say "The
  storage column shows the range of storage you can select with each compute plan. Plan identifiers
  use GB as shorthand; the Memory and Storage columns give the sizes in GiB." and "The storage size you
  select applies to each node. ... The available storage range depends on the compute plan, as shown
  in the compute tables above, up to a maximum of 7,168 GiB." Their Standard and High Memory tables
  give the same ranges on both pages: 10–2,500 GiB for `rdb.standard.2CPU-8GB` and
  `rdb.memory.2CPU-16GB`; 10–7,168 GiB for `rdb.standard.4CPU-16GB`; 80–7,168 GiB for
  `rdb.standard.8CPU-32GB` to `rdb.standard.32CPU-128GB` and `rdb.memory.4CPU-32GB` to
  `rdb.memory.16CPU-128GB`; 500–7,168 GiB for `rdb.standard.48CPU-192GB` to
  `rdb.standard.80CPU-320GB` and `rdb.memory.24CPU-192GB` to `rdb.memory.64CPU-512GB`. The lower bound
  is the smallest storage a plan can be created with, so it is stored as each plan's
  `minimumStorageGiB`: `10`, `80` or `500`, on every plan of *Managed MySQL*, *Managed MySQL
  Multi-node*, *Managed PostgreSQL* and *Managed PostgreSQL Multi-node*. The estimate chooses the plan
  as before and bills the service's storage at no less than the chosen plan's minimum, before the
  included storage (`0`) is taken off (a 50 GiB service on `rdb.standard.8CPU-32GB`: 80 × 0.1014 =
  8.11 a month of storage, not 5.07). The 7,168 GiB maximum is not modelled. **The pages disagree on
  the maximum:** these pages give 7,168 GiB for PostgreSQL too, while the pricing page quoted above
  says "15 TiB for PostgreSQL plans"; no data depends on it.

| Plan | Family | CPU cores | Memory | Page price | Stored |
|---|---|---|---|---|---|
| `rdb.standard.2CPU-8GB` | Standard | 2 | 8 GB | €60/mo | `60.8333` |
| `rdb.standard.4CPU-16GB` | Standard | 4 | 16 GB | €140/mo | `141.9444` |
| `rdb.standard.8CPU-32GB` | Standard | 8 | 32 GB | €317/mo | `321.4028` |
| `rdb.standard.12CPU-48GB` | Standard | 12 | 48 GB | €485/mo | `491.7361` |
| `rdb.standard.16CPU-64GB` | Standard | 16 | 64 GB | €665/mo | `674.2361` |
| `rdb.standard.24CPU-96GB` | Standard | 24 | 96 GB | €993/mo | `1006.7917` |
| `rdb.standard.32CPU-128GB` | Standard | 32 | 128 GB | €1317/mo | `1335.2917` |
| `rdb.standard.48CPU-192GB` | Standard | 48 | 192 GB | €2017/mo | `2045.0139` |
| `rdb.standard.64CPU-256GB` | Standard | 64 | 256 GB | €2669/mo | `2706.0694` |
| `rdb.standard.80CPU-320GB` | Standard | 80 | 320 GB | €3429/mo | `3476.625` |
| `rdb.memory.2CPU-16GB` | High Memory | 2 | 16 GB | €126/mo | `127.75` |
| `rdb.memory.4CPU-32GB` | High Memory | 4 | 32 GB | €283/mo | `286.9306` |
| `rdb.memory.8CPU-64GB` | High Memory | 8 | 64 GB | €593/mo | `601.2361` |
| `rdb.memory.12CPU-96GB` | High Memory | 12 | 96 GB | €883/mo | `895.2639` |
| `rdb.memory.16CPU-128GB` | High Memory | 16 | 128 GB | €1173/mo | `1189.2917` |
| `rdb.memory.24CPU-192GB` | High Memory | 24 | 192 GB | €1800/mo | `1825.00` |
| `rdb.memory.32CPU-256GB` | High Memory | 32 | 256 GB | €2380/mo | `2413.0556` |
| `rdb.memory.48CPU-384GB` | High Memory | 48 | 384 GB | €3655/mo | `3705.7639` |
| `rdb.memory.64CPU-512GB` | High Memory | 64 | 512 GB | €4855/mo | `4922.4306` |

### Managed MySQL Multi-node

Category `database.mysql`. A variant of *Managed MySQL* (tier-variant rule): a cluster of two or three
nodes, which the documentation calls a multi-node plan. Pages:
<https://upcloud.com/docs/products/managed-mysql/high-availability/>,
<https://upcloud.com/docs/products/managed-mysql/faq/>,
<https://upcloud.com/docs/products/managed-mysql/configurations/>,
<https://upcloud.com/docs/products/managed-mysql/availability/>.

- `point-in-time-restore`, `encryption-at-rest`: as for *Managed MySQL*; the backups and encryption pages
  state them for every plan. **Needs:** nothing beyond the base tier, which this tier keeps.
- `node-high-availability`: the configurations page says a cluster of 2 or 3 nodes "has a primary node and
  standby nodes that take over automatically if the primary fails". The high availability page says the
  nodes "are created on physically separated backend hosts to ensure redundancy in case of hardware
  failure", that a standby is "elevated to the role of primary" and the hostname "instantly pointed
  towards the new primary node". The FAQ says "the automated fail-over is only possible with clusters of
  2 or more nodes". **Needs:** two or three nodes. **Scope:** node level only. Every node is in the
  service's one zone, a single data centre; off-site backups protect the data, but recovering from the
  loss of the zone is a restore into a new service, not failover (*Left out on purpose*).
- `read-replicas`: the high availability page says standby nodes "can serve as additional nodes dedicated
  to handling read-only queries", reached through a separate DNS entry that balances queries across the
  standby nodes. **Needs:** two or three nodes; a single node has no standby to read from.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page marks each of these zones, with no column per plan, and the
  configurations page states the 1-, 2- and 3-node forms with no location caveat.
- **Plans and prices** (pricing page, *Managed Databases*, *Additional services*, *High Availability*,
  read 2026-11-13; <https://upcloud.com/pricing/>; maintainer decision of 2026-11-14). The page says
  "Standard and High Memory plan Managed Databases for MySQL and PostgreSQL are available with 1 to 3
  database nodes" and gives this table:

  | Plan | Second Node | Third Node |
  |---|---|---|
  | Developer | – | – |
  | Standard | -10% | -30% |
  | High Memory | -10% | -30% |

  The page does not say what the discount is taken off. The reading used here is that each further node
  costs the plan's single-node price less its discount: the second node 90% of it, the third 70%. The
  plans are the same 19 Standard and High Memory plans as *Managed MySQL*, each of which the
  configurations page says "can run on 1, 2, or 3 nodes". Developer plans run on a single node and are
  left out (*Left out on purpose*).

  ADR 0024's format holds one price per plan, and ADR 0025 counts database nodes in `size.count`, so the
  estimate multiplies the plan price by the node count. A plan's price here is therefore the **average
  price of a node in a 2-node cluster**: (1 + 0.90) / 2 = 0.95 of the single-node price. The order of
  operations is the same for every plan: start from the single-node amount already stored in *Managed
  MySQL* (the page's 30-day figure × 730 / 720, rounded half up to 4 decimal places, *Prices*),
  multiply it by 0.95, and round the product once more, half up, to ADR 0024's 4 decimal places. The
  amount is so rounded twice, on purpose, an exception to the single rounding of *Prices*: deriving it
  from the stored single-node amount keeps it exactly 0.95 of a price the snapshot holds. A single
  rounding of page × 730 / 720 × 0.95 would differ by 0.0001 EUR in 5 of the 19 plans (this example:
  `57.7917` against `57.7916`).
  Worked example, `rdb.standard.2CPU-8GB`: €60/mo × 730 / 720 = 60.833333… → `60.8333`;
  60.8333 × 0.95 = 57.791635 → `57.7916`. A 2-node service is estimated at 2 × 57.7916 = 115.5832 EUR
  a month, the single node plus a node at 90%.

  "Multi-node" covers 2 and 3 nodes. A 3-node service really averages (1 + 0.90 + 0.70) / 3 ≈ 0.8667 of
  the single-node price per node, so pricing it at 0.95 estimates it about 9.6% high (0.95 / 0.8667).
  That is chosen on purpose: an overestimate is preferred to an underestimate.
- **Node counts** (issue #817, ADR 0055): 2 or 3 nodes. The pricing page (saved copy, re-read
  2026-12-01): "available with 1 to 3 database nodes", the Standard and High Memory cards' "Nodes 1 –
  3" (the Developer card: "Nodes 1"), and the *High Availability* table's second and third node; the
  single node is the base offering's. Stored as `nodeCount` `2` to `3`: a 1-node service that needs
  `node-high-availability` or `read-replicas` is billed at 2 nodes here, and a 4-node one at 3. The
  plan price stays the 2-node average (above), about 9.6% high at 3 nodes.
- **Storage price**: `0.2028` per GiB a month in every zone, 2 × the stored single-node amount `0.1014`
  of *Managed MySQL* (the page's "MaxIOPS – €0.10/GB/mo" × 730 / 720, *Prices*), per GiB of the
  service's data, on the same 2-node basis as the plan prices above, and not discounted. The
  configurations page (<https://upcloud.com/docs/products/managed-mysql/configurations/>, read
  2026-11-14) says "The storage size you select applies to each node. For example, a 2-node cluster with
  100 GiB of storage has 100 GiB on each node." Doubling the price is an **inference**: the page says the
  storage applies to each node, but no page says the storage charge is multiplied by the node count. The
  maintainer chose it (2026-11-14) because an overestimate is preferred to an underestimate. A 3-node
  cluster's storage is then estimated a third low (2 of 3 nodes' storage). The minimum storage size of
  each plan applies as on one node (*Managed MySQL*): each plan stores the same `minimumStorageGiB`,
  which the estimate bills once for the service, at this offering's storage price.

| Plan | Family | CPU cores | Memory | Page price, 1 node | Single node, stored | Per node at 2 nodes, stored |
|---|---|---|---|---|---|---|
| `rdb.standard.2CPU-8GB` | Standard | 2 | 8 GB | €60/mo | `60.8333` | `57.7916` |
| `rdb.standard.4CPU-16GB` | Standard | 4 | 16 GB | €140/mo | `141.9444` | `134.8472` |
| `rdb.standard.8CPU-32GB` | Standard | 8 | 32 GB | €317/mo | `321.4028` | `305.3327` |
| `rdb.standard.12CPU-48GB` | Standard | 12 | 48 GB | €485/mo | `491.7361` | `467.1493` |
| `rdb.standard.16CPU-64GB` | Standard | 16 | 64 GB | €665/mo | `674.2361` | `640.5243` |
| `rdb.standard.24CPU-96GB` | Standard | 24 | 96 GB | €993/mo | `1006.7917` | `956.4521` |
| `rdb.standard.32CPU-128GB` | Standard | 32 | 128 GB | €1317/mo | `1335.2917` | `1268.5271` |
| `rdb.standard.48CPU-192GB` | Standard | 48 | 192 GB | €2017/mo | `2045.0139` | `1942.7632` |
| `rdb.standard.64CPU-256GB` | Standard | 64 | 256 GB | €2669/mo | `2706.0694` | `2570.7659` |
| `rdb.standard.80CPU-320GB` | Standard | 80 | 320 GB | €3429/mo | `3476.625` | `3302.7938` |
| `rdb.memory.2CPU-16GB` | High Memory | 2 | 16 GB | €126/mo | `127.75` | `121.3625` |
| `rdb.memory.4CPU-32GB` | High Memory | 4 | 32 GB | €283/mo | `286.9306` | `272.5841` |
| `rdb.memory.8CPU-64GB` | High Memory | 8 | 64 GB | €593/mo | `601.2361` | `571.1743` |
| `rdb.memory.12CPU-96GB` | High Memory | 12 | 96 GB | €883/mo | `895.2639` | `850.5007` |
| `rdb.memory.16CPU-128GB` | High Memory | 16 | 128 GB | €1173/mo | `1189.2917` | `1129.8271` |
| `rdb.memory.24CPU-192GB` | High Memory | 24 | 192 GB | €1800/mo | `1825.00` | `1733.75` |
| `rdb.memory.32CPU-256GB` | High Memory | 32 | 256 GB | €2380/mo | `2413.0556` | `2292.4028` |
| `rdb.memory.48CPU-384GB` | High Memory | 48 | 384 GB | €3655/mo | `3705.7639` | `3520.4757` |
| `rdb.memory.64CPU-512GB` | High Memory | 64 | 512 GB | €4855/mo | `4922.4306` | `4676.3091` |

### Managed Object Storage

Category `storage.object`. Pages: <https://upcloud.com/docs/products/managed-object-storage/>,
<https://upcloud.com/docs/products/managed-object-storage/availability/>,
<https://upcloud.com/docs/products/managed-object-storage/full-encryption/>,
<https://upcloud.com/docs/products/managed-object-storage/s3-standard-compatibility/>,
<https://upcloud.com/docs/guides/enable-and-manage-s3-object-versioning/>.

No storage classes or tiers are documented, so there are no variants.

- `encryption-at-rest`: the full encryption page says the service "encrypts all the data it stores at rest,
  using server-side encryption with the AES-256 algorithm. Encryption is always on." **Needs:** nothing.
- `object-versioning`: the S3 compatibility page lists "Bucket versioning, Object versioning" among the
  supported S3 APIs, and the versioning guide says "Versioning keeps every version of the files in a
  bucket." **Needs:** nothing.
- Regions `de-fra1`, `dk-cph1`, `fi-hel2`, `se-sto1`: the availability page says the service is
  "available in six regions. Each region is hosted in one location", and gives the hosting location of
  each. The four in the EU are the zones listed:
  - `EUROPE-1` is hosted in `fi-hel2`;
  - `EUROPE-2` is hosted in `de-fra1`;
  - `EUROPE-3` is hosted in `se-sto1`;
  - `EUROPE-4` is hosted in `dk-cph1`.

  `APAC-1` (in `sg-sin1`) and `US-1` (in `us-chi1`) are outside the EU. The "Accessible via SDN from"
  column, which names every European zone for each `EUROPE-n` region, `uk-lon1` and `no-svg1` included,
  is reach, not where data is stored, so it adds no zone (*Rules applied*).

- **Storage price** (pricing page, *Managed Object Storage*, read 2026-11-13; <https://upcloud.com/pricing/>;
  billing page, <https://upcloud.com/docs/products/managed-object-storage/billing/>, read 2026-11-13): the
  page gives "250 GB", transfer "Included", "€5/mo", and "+ 250 GB for each upscale" at "+ €5/mo", as a
  "Global price". The billing page says "Storage is billed in increments of 250 GB, and each increment is
  billed per hour. A new service starts with one increment, which is also the minimum billed." The per-GiB
  price is one increment's price over its size: 5 / 250 = 0.02 per GiB a month for a 30-day month, stored converted to a 730-hour
  month, 0.02 × 730 / 720 = 0.020277… → `0.0203` (*Prices*), in every zone of
  the offering. The page's "GB" is taken as GiB, unconverted (*Prices*). An estimate from it is low where
  the data does not fill its last increment (the service pays for the whole increment) and below the
  250 GB minimum; for a size that is a multiple of 250 it is the page's price for a 730-hour month,
  within the rounding (*Prices*).

### Managed OpenSearch

Category `search.opensearch` (PRD #571 milestone 6). Pages:
<https://upcloud.com/docs/products/managed-opensearch/>,
<https://upcloud.com/docs/products/managed-opensearch/configurations/>,
<https://upcloud.com/docs/products/managed-opensearch/backups/>,
<https://upcloud.com/docs/products/managed-opensearch/encryption/>,
<https://upcloud.com/docs/products/managed-opensearch/availability/>,
<https://upcloud.com/docs/products/managed-opensearch/faq/>, all fetched 2026-11-28, and the pricing page
(saved copy of <https://upcloud.com/pricing/>, read 2026-11-27). Licences: *Licences of the sources*
(documentation and pricing page, all rights reserved; facts and brief quotations only).

Generally available: the changelog announced it on 2023-10-02 ("Deploy OpenSearch on UpCloud",
<https://upcloud.com/docs/changelog/2023-10-02-managed-opensearch/>, fetched 2026-11-28), and no
OpenSearch page or pricing table marks it beta (the pricing page marks only Container Registry so).

The base offering is a single-node service, the lowest tier: "Managed OpenSearch Databases are available
as 3, 6, 9, 12 and 15-node clustered solutions as well as single-node unclustered options"
(configurations page). The clustered plans are the variant *Managed OpenSearch Multi-node*.

- `encryption-at-rest`: "Data-at-rest encryption covers both active service instances and backups stored
  in cloud object storage." and "full-volume encryption is implemented using LUKS with a unique ephemeral
  key generated for each instance and volume" (encryption page); "Are the backups encrypted at rest? Yes,
  all backups are encrypted." (FAQ). No plan is excluded. **Needs:** nothing beyond the base, single-node
  tier.
- `snapshots` (a point-in-time copy of a data set, `internal/domain/taxonomy`; ADR 0046). **To be checked
  (milestone 6): met.** "Each Managed Database plan includes automated backups. The backup retention is
  set to either 1 day for single node plans and 3 or 7 days for all the multi-node plans. OpenSearch®
  backups are taken every hour and every day. A restore brings back the data as it was at one of the
  stored backups, not at any point in time in between." (backups page). Each backup is a copy of the
  service's data as it was at one moment, and a restore brings that copy back, which is the capability's
  definition; OVHcloud's *Analytics for OpenSearch* lists `snapshots` on the same kind of statement
  (hourly and daily automated backups, restored to a new service: OVHcloud `SOURCES.md`, PRD #571
  milestone 5), as does *Managed Valkey* here. **Needs:** nothing beyond the base tier: every plan
  includes backups ("Backup days" 1 on both 1-node plans, configurations page and pricing page).
- No `node-high-availability`: one node ("the automated fail-over is only possible with clusters of 2 or
  more nodes", FAQ). No `zone-high-availability` (*Rules applied*, Scope).
- No `point-in-time-restore`: "A restore brings back the data as it was at one of the stored backups,
  not at any point in time in between" (backups page). The FAQ and the pricing page say otherwise in
  generic text (*Left out on purpose*, OpenSearch point-in-time restore); the product's own backups page
  is followed.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page marks each of these zones "Available" in its one column "Managed Databases for
  OpenSearch" ("Managed Databases are available in all UpCloud locations").
- **Plans and prices** (saved copy of <https://upcloud.com/pricing/>, read 2026-11-27, *Managed
  Databases*, *Search and analytics*, tab "Development", "Global price"; identifiers from the
  configurations page, table "1-day backups – OpenSearch"): both 1-node plans, at the page's monthly price
  × 730 / 720 (*Prices*), in every zone. vCPU is the "Cores" column, memory the "Memory" column ("Plan
  identifiers use GB as shorthand; the Memory and Storage columns give the sizes in GiB", configurations
  page). **Plan names** are the configurations page's identifiers without the backup-days suffix (`-1D`),
  since backup retention is no catalog field: `1x2xCPU-4GB-80GB-1D` is `1x2xCPU-4GB-80GB`. Included
  storage is the plan's storage, per node and in total alike at one node.
- **No storage price.** UpCloud lets a service add disk ("Add storage in flexible 10 GiB increments up to
  4× your base plan capacity", changelog
  <https://upcloud.com/docs/changelog/2025-05-26-additional-disk-space-managed-databases/>, fetched
  2026-11-28, which names OpenSearch), but the pricing page gives no price for it under *Search and
  analytics*; its "Additional Storage" prices (MaxIOPS "€0.10/GB/mo") are in the *Relational databases*
  table, for the PostgreSQL and MySQL plans. A price not stated for OpenSearch is not assumed, so
  `storagePrices` is empty and a cluster needing more storage per node than its plan includes is "not
  estimated: no storage price".
- **Fixed node count** (decided question 10 of PRD #552, issue #558; stored for issue #817, ADR 0055):
  exactly 1 node. The pricing page (saved copy, re-read 2026-12-01), *Development* card: "Single node
  databases", "Nodes 1", rows `1|4 GB|2|1|80 GB|€100/mo` and `1|8 GB|2|1|160 GB|€150/mo`. Stored as
  `nodeCount` `1` to `1`: a cluster of `count` 1, or none, is priced here, on the plan UpCloud sells
  it on, and a 3-node one on *Managed OpenSearch Multi-node*.
- **Plan billing cap:** none; "Database clusters are billed hourly according to the selected
  configuration plan until the instance is deleted" (configurations page), with no cap, and "Resources
  are charged by the hour. Monthly prices are estimates based on a 30-day month" (pricing page, under the
  table).

| Plan | Nodes | Cores | Memory | Storage | Backup days | Page price | Stored |
|---|---|---|---|---|---|---|---|
| `1x2xCPU-4GB-80GB` | 1 | 2 | 4 GiB | 80 GiB | 1 | €100/mo | `101.3889` |
| `1x2xCPU-8GB-160GB` | 1 | 2 | 8 GiB | 160 GiB | 1 | €150/mo | `152.0833` |

### Managed OpenSearch Multi-node

Category `search.opensearch`. A variant of *Managed OpenSearch* (tier-variant rule): a clustered service,
priced on the 3-node Business plans. Pages:
<https://upcloud.com/docs/products/managed-opensearch/high-availability/>,
<https://upcloud.com/docs/products/managed-opensearch/configurations/>,
<https://upcloud.com/docs/products/managed-opensearch/backups/>,
<https://upcloud.com/docs/products/managed-opensearch/encryption/>,
<https://upcloud.com/docs/products/managed-opensearch/availability/>,
<https://upcloud.com/docs/products/managed-opensearch/faq/>, all fetched 2026-11-28, and the pricing page
(saved copy of <https://upcloud.com/pricing/>, read 2026-11-27). Licences: as for *Managed OpenSearch*.

- `encryption-at-rest`, `snapshots`: as for *Managed OpenSearch*; the pages state them per service, not per
  plan ("Each Managed Database plan includes automated backups", with 3 or 7 backup days on the
  multi-node plans). **Needs:** as for *Managed OpenSearch*.
- `node-high-availability`: "In clustered database deployments, nodes are created on physically separated
  backend hosts to ensure redundancy in case of hardware failure.", "To ensure high availability in
  multi-node plans, the OpenSearch setup configures indices to include at least one replica" and "In the
  event of a node failure, the remaining operational nodes continue to handle client requests without
  interruption" (high availability page). **Needs:** a clustered plan, 3 nodes or more. **Scope:** node
  level only: the nodes are in the service's one zone, a single data centre, and whether an index
  survives a node's loss also depends on its replicas ("The replication factor, controlled by the setting
  "number_of_replicas," determines the resilience of your data to failures", same page), as for
  OVHcloud's multi-node tier.
- No `point-in-time-restore` and no `zone-high-availability`: as for *Managed OpenSearch*.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page has one column for the product and none per plan, and the
  configurations page states the 1- to 15-node tables with no location caveat.
- **Plans and prices** (saved copy of <https://upcloud.com/pricing/>, read 2026-11-27, *Managed
  Databases*, *Search and analytics*, tab "Business", "Global price"; identifiers from the configurations
  page, table "3-day backups – OpenSearch", without the `-3D` suffix). **Per plan, converted to per node**
  (PRD #571 milestone 6, decision D1). The tab prices the whole service, and "The Managed Database
  plans are priced according to the number of nodes and the resources allocated to each node"
  (configurations page); cores and memory are per node (`3x2xCPU-8GB-240GB` has the cores and
  memory of `1x2xCPU-8GB-160GB`; the identifier's prefix is the node count) and the storage column
  is the cluster's total (120, 240, 420 GiB). ADR 0025 counts a cluster's nodes in `size.count`, and
  the estimate multiplies the plan price by it, so a plan's stored price is **one node of a 3-node
  service**, the page price ÷ 3 × 730 / 720, rounded once, half up, to 4 places, and its included
  storage the page's storage ÷ 3 (PRD #571, *Estimates*: 240 GiB ÷ 3 = 80 GiB per node). No storage
  price, as for *Managed OpenSearch*.
- **Fixed node counts** (decided question 10 of PRD #552, issue #558): exactly 3, 6, 9, 12 or 15 nodes.
  The 6- to 15-node Business plans are not separate plans of the snapshot (PRD #571 milestone 6,
  decision D2): they are all
  the 14 GiB flavour, the catalog has no node-count field a resource could choose them by, and their
  per-node price differs from `3x2xCPU-14GB-420GB`'s by at most 0.6% (table below). A 6- to 15-node
  14 GiB cluster priced at `count` × `196.0185` is right at 6 nodes and 0.3% to 0.6% high at 9, 12 and 15.
  **Stored as `nodeCount` `3` to `15`** (issue #817, ADR 0055; the pricing page's saved copy, re-read
  2026-12-01: the *Business* card's "Nodes 3 – 15", its rows at 3, 6, 9, 12 and 15 nodes, from
  `3|4 GB|2|3|120 GB|€280/mo` to `15|14 GB|2|3|2100 GB|€2890/mo`, and the *Premium* card the same
  counts). A 1- or 2-node cluster priced here is billed at 3 nodes, and one above 15 at 15. The counts
  between, 4, 5, 7 and so on, are not modelled (ADR 0055 has no step rule): a 4-node cluster is priced
  at 4 nodes, which UpCloud does not sell.
- **The tie under-estimate, closed by issue #817** (PRD #571 milestone 6, decision D4, the same class
  as Valkey's decision D6 of PRD #552 milestone 7). A cluster that needs no capability the tiers differ
  on is `direct` on both; the best offering is *Managed OpenSearch* (ties by name), and every Business
  per-node price is below the Development plan of the same memory (4 GiB: `94.6296` against
  `101.3889`; 8 GiB: `135.1852` against `152.0833`). Until the node counts, the estimate took the
  cheapest plan among the tied candidates at any count, so a cluster of `count` 1, or none, was priced
  on the multi-node tier at one node, 6.7% (4 GiB) or 11.1% (8 GiB) below the 1-node plan UpCloud would
  sell it. With `nodeCount` on both tiers it is priced on the 1-node plan, and a 3-node cluster on the
  Business plan at 3 nodes (`TestOpenSearchTierEstimateThroughEmbeddedCatalog`). The Business plans
  stay: dropping them would hide real UpCloud prices.
- **Plan billing cap:** none, as for *Managed OpenSearch*.

| Plan | Nodes | Cores (per node) | Memory (per node) | Storage (total) | Included per node | Page price (whole service) | Page ÷ 3 | Stored per node |
|---|---|---|---|---|---|---|---|---|
| `3x2xCPU-4GB-120GB` | 3 | 2 | 4 GiB | 120 GiB | 40 GiB | €280/mo | 93.3333 | `94.6296` |
| `3x2xCPU-8GB-240GB` | 3 | 2 | 8 GiB | 240 GiB | 80 GiB | €400/mo | 133.3333 | `135.1852` |
| `3x2xCPU-14GB-420GB` | 3 | 2 | 14 GiB | 420 GiB | 140 GiB | €580/mo | 193.3333 | `196.0185` |

The 6- to 15-node Business plans, for reference (pricing page, tab "Business"; configurations page,
"3-day backups – OpenSearch"), not in the snapshot (PRD #571 milestone 6, decision D2):

| Identifier | Nodes | Memory (per node) | Storage (total) | Page price (whole service) | Page ÷ nodes | Per node × 730 / 720 | Against `196.0185` |
|---|---|---|---|---|---|---|---|
| `6x2xCPU-14GB-840GB-3D` | 6 | 14 GiB | 840 GiB | €1160/mo | 193.3333 | 196.0185 | equal |
| `9x2xCPU-14GB-1260GB-3D` | 9 | 14 GiB | 1,260 GiB | €1730/mo | 192.2222 | 194.892 | −1.1265 (−0.57%) |
| `12x2xCPU-14GB-1680GB-3D` | 12 | 14 GiB | 1,680 GiB | €2310/mo | 192.5 | 195.1736 | −0.8449 (−0.43%) |
| `15x2xCPU-14GB-2100GB-3D` | 15 | 14 GiB | 2,100 GiB | €2890/mo | 192.6667 | 195.3426 | −0.6759 (−0.34%) |

Every one keeps 140 GiB per node, as `3x2xCPU-14GB-420GB` does.

### Managed PostgreSQL

Category `database.postgresql`. Pages:
<https://upcloud.com/docs/products/managed-postgresql/availability/>,
<https://upcloud.com/docs/products/managed-postgresql/configurations/>,
<https://upcloud.com/docs/products/managed-postgresql/backups/>,
<https://upcloud.com/docs/products/managed-postgresql/encryption/>,
<https://upcloud.com/docs/getting-started/encryption/>.

The base offering is a single-node service, the lowest tier: the configurations page says "Developer
compute plans run on a single node", and Standard and High Memory plans "can run on 1, 2, or 3 nodes". A
cluster of two or three nodes is the variant *Managed PostgreSQL Multi-node*.

- `point-in-time-restore`: the backups page says "Each Managed Database plan includes automated backups",
  which "allows users to restore to any given point in time (PITR) within the selected retention window".
  A restore creates a new service. **Needs:** nothing beyond the base, single-node tier.
- `encryption-at-rest`: the encryption page says "Data-at-rest encryption covers both active service
  instances and backups", with full-volume LUKS encryption, and the encryption overview says "Managed
  Databases generate a unique key for each service instance and volume". **Needs:** nothing beyond the
  base, single-node tier.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page marks each of these zones available.

- **Plans and prices** (pricing page, *Managed Databases*, *Relational databases*, tabs *Standard* and
  *High Memory* for "MySQL & PostgreSQL", and its *Additional services*, read 2026-11-13;
  <https://upcloud.com/pricing/>; identifiers and sizes from the configurations page,
  <https://upcloud.com/docs/products/managed-postgresql/configurations/>, read 2026-11-13). The page gives one
  table for both engines, so MySQL and PostgreSQL have the same plans and prices. A service is "configured
  from four components that you select separately": compute ("the CPU cores and memory of each node"),
  storage, nodes and backups (configurations page). A plan is one compute plan on **one node**, the base
  offering's single-node tier, at the page's "Global price": the first node's price, with no discount for
  more nodes. vCPU and memory are the page's "Cores" and "Memory". Included storage is `0`: storage is
  selected and billed separately, so no plan includes any. The 15-day point-in-time backups ("PITR backup
  days" 15) are included in the price; "Extended 31-day backup retention" costs extra and is not recorded.
  The prices are the page's 30-day monthly figures converted to a 730-hour month, × 730 / 720 and
  rounded half up to 4 decimal places (*Prices*): €60/mo is stored as `60.8333`. The Developer plans are left out (*Left out
  on purpose*).
- **Fixed node count** (issue #817, ADR 0055): exactly 1 node. This offering is the single-node tier;
  the pricing page (the maintainer's saved copy, re-read 2026-12-01) says "Standard and High Memory plan
  Managed Databases for MySQL and PostgreSQL are available with 1 to 3 database nodes", and prices the
  second and third node in its *High Availability* table ("Plan / Second Node / Third Node", Standard
  and High Memory "-10%" and "-30%"), which the multi-node tier holds. Stored as `nodeCount` `1` to `1`:
  a 2- or 3-node service is priced on the multi-node tier when it is a candidate (ADR 0055), and a
  1-node one here, at the single-node price.
- **Storage price**: the page's *Storage* table gives the "Additional Storage" price of the Standard and
  High Memory plans as "MaxIOPS – €0.10/GB/mo", stored as `0.1014` per GiB a month (0.10 × 730 / 720,
  *Prices*), in every zone. On one
  node it is the price of a GiB of the service's data. Each plan has a minimum storage size (10, 80 or
  500 GiB, configurations pages), which is billed whatever the data size: stored since 2026-12-04 as
  each plan's `minimumStorageGiB` (*Plan minimum storage*, below).
  **The per-plan minimum was not recorded until 2026-12-04** (issue #817, item 2b, checked 2026-12-01): no page the
  maintainer saved for the December 2026 check states it. The pricing page gives ranges per tier only
  (the Standard and High Memory cards' "Storage 10 GB – 7 TB"; "storage ranging from 10 GB up to 7 TiB
  for MySQL and 15 TiB for PostgreSQL plans"), and its "from 10 GB", "from 80 GB", "from 500 GB" and
  "from 3 TB" are the column heads of the *Backups* table (extended backup prices by storage size), not
  plan minimums. The configurations page that gave 10, 80 or 500 GiB was not saved, so the figures
  wait for a re-read. The snapshot cannot hold them yet either: `minimumStorageGiB` is one value per
  offering and is refused on a database offering (ADR 0055), so a per-plan minimum needs a plan key,
  an amendment to ADR 0055.
  **Re-checked on 2026-12-04:** the product pages the maintainer saved that day,
  <https://upcloud.com/mysql-managed-databases/> and <https://upcloud.com/postgresql-managed-databases/>,
  do not state it for the snapshot's plans either. Both pages have the same "1 Node", "2 Nodes" and
  "3 Nodes" tabs, each a table "Memory | Cores | Storage | PITR backup days | Price" with one price per
  row (a monthly price and its hourly rate) beside that row's storage and no separate storage price on
  the page; the only other storage figures are the cards' storage ranges ("25 – 100 GB",
  "50 GB – 2TB", "100 GB – 2 TB") and their "Additional storage up to 200 GB" ("1 Node") or
  "Additional storage up to 8 TB" ("2 Nodes" and "3 Nodes") bullets. Their first and last rows, as
  Memory, Cores, Storage and Price: "1 Node", 1 GB, 1 core, 10 GB, €8/mo to 4 GB, 2 cores, 50 GB, €60/mo;
  "2 Nodes", 4 GB, 2 cores, 50 GB, €100/mo to 128 GB, 20 cores, 2 TB, €2800/mo; "3 Nodes", 4 GB,
  2 cores, 100 GB, €175/mo to 128 GB, 20 cores, 2 TB, €3980/mo. These are separate offerings, priced
  as a whole; the pricing page was not re-read on 2026-12-04, so the stored `rdb.*` prices are still
  the 2026-12-01 page's and stay as they are.
  **One discrepancy:** the 32 GB and 64 GB rows of both the "2 Nodes" and "3 Nodes" tabs have the
  cores and memory of `rdb.standard.8CPU-32GB` and `rdb.standard.16CPU-64GB`: 32 GB, 8 cores, 100 GB,
  €750/mo (2 nodes) and 32 GB, 8 cores, 200 GB, €1120/mo (3 nodes); 64 GB, 16 cores, 1 TB, €1600/mo
  (2 nodes) and €2240/mo (3 nodes). The pricing page of 2026-12-01 prices those plans at "€317/mo" and
  "€665/mo" for the first node (the second and third at -10% and -30%, *High Availability* table),
  with storage billed apart ("MaxIOPS – €0.10/GB/mo"), so the product pages price the same compute
  differently, and the stored prices may need a re-read of the pricing page (still open). The
  snapshot keeps the pricing page's plans and prices, and nothing from the product pages is recorded.
- **Plan minimum storage** (issue #817, item 2b, ADR 0055 as amended): from the configurations pages
  <https://upcloud.com/docs/products/managed-mysql/configurations/> and
  <https://upcloud.com/docs/products/managed-postgresql/configurations/>, each fetched live on
  2026-12-04 (HTTP 200) and read as data from a scratch directory, never committed. Issue #817's
  *Done when* asks for "a saved public page"; the dated live fetch, with its status and the quotes
  below, is the record here instead, because pages under `/docs/` answer automated clients (HTTP 200)
  and can be fetched again to re-check them, unlike the product and pricing pages, which answer 403
  and the maintainer saves by hand. Both say "The
  storage column shows the range of storage you can select with each compute plan. Plan identifiers
  use GB as shorthand; the Memory and Storage columns give the sizes in GiB." and "The storage size you
  select applies to each node. ... The available storage range depends on the compute plan, as shown
  in the compute tables above, up to a maximum of 7,168 GiB." Their Standard and High Memory tables
  give the same ranges on both pages: 10–2,500 GiB for `rdb.standard.2CPU-8GB` and
  `rdb.memory.2CPU-16GB`; 10–7,168 GiB for `rdb.standard.4CPU-16GB`; 80–7,168 GiB for
  `rdb.standard.8CPU-32GB` to `rdb.standard.32CPU-128GB` and `rdb.memory.4CPU-32GB` to
  `rdb.memory.16CPU-128GB`; 500–7,168 GiB for `rdb.standard.48CPU-192GB` to
  `rdb.standard.80CPU-320GB` and `rdb.memory.24CPU-192GB` to `rdb.memory.64CPU-512GB`. The lower bound
  is the smallest storage a plan can be created with, so it is stored as each plan's
  `minimumStorageGiB`: `10`, `80` or `500`, on every plan of *Managed MySQL*, *Managed MySQL
  Multi-node*, *Managed PostgreSQL* and *Managed PostgreSQL Multi-node*. The estimate chooses the plan
  as before and bills the service's storage at no less than the chosen plan's minimum, before the
  included storage (`0`) is taken off (a 50 GiB service on `rdb.standard.8CPU-32GB`: 80 × 0.1014 =
  8.11 a month of storage, not 5.07). The 7,168 GiB maximum is not modelled. **The pages disagree on
  the maximum:** these pages give 7,168 GiB for PostgreSQL too, while the pricing page quoted above
  says "15 TiB for PostgreSQL plans"; no data depends on it.

| Plan | Family | CPU cores | Memory | Page price | Stored |
|---|---|---|---|---|---|
| `rdb.standard.2CPU-8GB` | Standard | 2 | 8 GB | €60/mo | `60.8333` |
| `rdb.standard.4CPU-16GB` | Standard | 4 | 16 GB | €140/mo | `141.9444` |
| `rdb.standard.8CPU-32GB` | Standard | 8 | 32 GB | €317/mo | `321.4028` |
| `rdb.standard.12CPU-48GB` | Standard | 12 | 48 GB | €485/mo | `491.7361` |
| `rdb.standard.16CPU-64GB` | Standard | 16 | 64 GB | €665/mo | `674.2361` |
| `rdb.standard.24CPU-96GB` | Standard | 24 | 96 GB | €993/mo | `1006.7917` |
| `rdb.standard.32CPU-128GB` | Standard | 32 | 128 GB | €1317/mo | `1335.2917` |
| `rdb.standard.48CPU-192GB` | Standard | 48 | 192 GB | €2017/mo | `2045.0139` |
| `rdb.standard.64CPU-256GB` | Standard | 64 | 256 GB | €2669/mo | `2706.0694` |
| `rdb.standard.80CPU-320GB` | Standard | 80 | 320 GB | €3429/mo | `3476.625` |
| `rdb.memory.2CPU-16GB` | High Memory | 2 | 16 GB | €126/mo | `127.75` |
| `rdb.memory.4CPU-32GB` | High Memory | 4 | 32 GB | €283/mo | `286.9306` |
| `rdb.memory.8CPU-64GB` | High Memory | 8 | 64 GB | €593/mo | `601.2361` |
| `rdb.memory.12CPU-96GB` | High Memory | 12 | 96 GB | €883/mo | `895.2639` |
| `rdb.memory.16CPU-128GB` | High Memory | 16 | 128 GB | €1173/mo | `1189.2917` |
| `rdb.memory.24CPU-192GB` | High Memory | 24 | 192 GB | €1800/mo | `1825.00` |
| `rdb.memory.32CPU-256GB` | High Memory | 32 | 256 GB | €2380/mo | `2413.0556` |
| `rdb.memory.48CPU-384GB` | High Memory | 48 | 384 GB | €3655/mo | `3705.7639` |
| `rdb.memory.64CPU-512GB` | High Memory | 64 | 512 GB | €4855/mo | `4922.4306` |

### Managed PostgreSQL Multi-node

Category `database.postgresql`. A variant of *Managed PostgreSQL* (tier-variant rule): a cluster of two
or three nodes, which the documentation calls a multi-node plan. Pages:
<https://upcloud.com/docs/products/managed-postgresql/high-availability/>,
<https://upcloud.com/docs/products/managed-postgresql/faq/>,
<https://upcloud.com/docs/products/managed-postgresql/connection-pooling/>,
<https://upcloud.com/docs/products/managed-postgresql/configurations/>,
<https://upcloud.com/docs/products/managed-postgresql/availability/>.

- `point-in-time-restore`, `encryption-at-rest`: as for *Managed PostgreSQL*; the backups and encryption
  pages state them for every plan. **Needs:** nothing beyond the base tier, which this tier keeps.
- `node-high-availability`: the configurations page says a cluster of 2 or 3 nodes "has a primary node and
  standby nodes that take over automatically if the primary fails". The high availability page says the
  nodes "are created on physically separated backend hosts to ensure redundancy in case of hardware
  failure", that a standby is "elevated to the role of primary" and the hostname "instantly pointed
  towards the new primary node". The FAQ says "the automated fail-over is only possible with clusters of
  2 or more nodes". **Needs:** two or three nodes. **Scope:** node level only. Every node is in the
  service's one zone, a single data centre. If all nodes fail, the high availability page says they are
  re-provisioned from backup, "which may result in some data loss" (*Left out on purpose*).
- `read-replicas`: the high availability page says standby nodes "can serve as additional nodes dedicated
  to handling read-only queries", reached through a separate DNS entry; the connection pooling page says
  "On plans with two or more nodes, connecting through the read-only replica hostname runs your queries on
  the replica." **Needs:** two or three nodes; a single node has no standby to read from.
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page marks each of these zones, with no column per plan, and the
  configurations page states the 1-, 2- and 3-node forms with no location caveat.
- **Plans and prices** (pricing page, *Managed Databases*, *Additional services*, *High Availability*,
  read 2026-11-13; <https://upcloud.com/pricing/>; maintainer decision of 2026-11-14). The page says
  "Standard and High Memory plan Managed Databases for MySQL and PostgreSQL are available with 1 to 3
  database nodes" and gives this table:

  | Plan | Second Node | Third Node |
  |---|---|---|
  | Developer | – | – |
  | Standard | -10% | -30% |
  | High Memory | -10% | -30% |

  The page does not say what the discount is taken off. The reading used here is that each further node
  costs the plan's single-node price less its discount: the second node 90% of it, the third 70%. The
  plans are the same 19 Standard and High Memory plans as *Managed PostgreSQL*, each of which the
  configurations page says "can run on 1, 2, or 3 nodes". Developer plans run on a single node and are
  left out (*Left out on purpose*).

  ADR 0024's format holds one price per plan, and ADR 0025 counts database nodes in `size.count`, so the
  estimate multiplies the plan price by the node count. A plan's price here is therefore the **average
  price of a node in a 2-node cluster**: (1 + 0.90) / 2 = 0.95 of the single-node price. The order of
  operations is the same for every plan: start from the single-node amount already stored in *Managed
  PostgreSQL* (the page's 30-day figure × 730 / 720, rounded half up to 4 decimal places, *Prices*),
  multiply it by 0.95, and round the product once more, half up, to ADR 0024's 4 decimal places. The
  amount is so rounded twice, on purpose, an exception to the single rounding of *Prices*: deriving it
  from the stored single-node amount keeps it exactly 0.95 of a price the snapshot holds. A single
  rounding of page × 730 / 720 × 0.95 would differ by 0.0001 EUR in 5 of the 19 plans (this example:
  `57.7917` against `57.7916`).
  Worked example, `rdb.standard.2CPU-8GB`: €60/mo × 730 / 720 = 60.833333… → `60.8333`;
  60.8333 × 0.95 = 57.791635 → `57.7916`. A 2-node service is estimated at 2 × 57.7916 = 115.5832 EUR
  a month, the single node plus a node at 90%.

  "Multi-node" covers 2 and 3 nodes. A 3-node service really averages (1 + 0.90 + 0.70) / 3 ≈ 0.8667 of
  the single-node price per node, so pricing it at 0.95 estimates it about 9.6% high (0.95 / 0.8667).
  That is chosen on purpose: an overestimate is preferred to an underestimate.
- **Node counts** (issue #817, ADR 0055): 2 or 3 nodes. The pricing page (saved copy, re-read
  2026-12-01): "available with 1 to 3 database nodes", the Standard and High Memory cards' "Nodes 1 –
  3" (the Developer card: "Nodes 1"), and the *High Availability* table's second and third node; the
  single node is the base offering's. Stored as `nodeCount` `2` to `3`: a 1-node service that needs
  `node-high-availability` or `read-replicas` is billed at 2 nodes here, and a 4-node one at 3. The
  plan price stays the 2-node average (above), about 9.6% high at 3 nodes.
- **Storage price**: `0.2028` per GiB a month in every zone, 2 × the stored single-node amount `0.1014`
  of *Managed PostgreSQL* (the page's "MaxIOPS – €0.10/GB/mo" × 730 / 720, *Prices*), per GiB of the
  service's data, on the same 2-node basis as the plan prices above, and not discounted. The
  configurations page (<https://upcloud.com/docs/products/managed-postgresql/configurations/>, read
  2026-11-14) says "The storage size you select applies to each node. For example, a 2-node cluster with
  100 GiB of storage has 100 GiB on each node." Doubling the price is an **inference**: the page says the
  storage applies to each node, but no page says the storage charge is multiplied by the node count. The
  maintainer chose it (2026-11-14) because an overestimate is preferred to an underestimate. A 3-node
  cluster's storage is then estimated a third low (2 of 3 nodes' storage). The minimum storage size of
  each plan applies as on one node (*Managed PostgreSQL*): each plan stores the same `minimumStorageGiB`,
  which the estimate bills once for the service, at this offering's storage price.

| Plan | Family | CPU cores | Memory | Page price, 1 node | Single node, stored | Per node at 2 nodes, stored |
|---|---|---|---|---|---|---|
| `rdb.standard.2CPU-8GB` | Standard | 2 | 8 GB | €60/mo | `60.8333` | `57.7916` |
| `rdb.standard.4CPU-16GB` | Standard | 4 | 16 GB | €140/mo | `141.9444` | `134.8472` |
| `rdb.standard.8CPU-32GB` | Standard | 8 | 32 GB | €317/mo | `321.4028` | `305.3327` |
| `rdb.standard.12CPU-48GB` | Standard | 12 | 48 GB | €485/mo | `491.7361` | `467.1493` |
| `rdb.standard.16CPU-64GB` | Standard | 16 | 64 GB | €665/mo | `674.2361` | `640.5243` |
| `rdb.standard.24CPU-96GB` | Standard | 24 | 96 GB | €993/mo | `1006.7917` | `956.4521` |
| `rdb.standard.32CPU-128GB` | Standard | 32 | 128 GB | €1317/mo | `1335.2917` | `1268.5271` |
| `rdb.standard.48CPU-192GB` | Standard | 48 | 192 GB | €2017/mo | `2045.0139` | `1942.7632` |
| `rdb.standard.64CPU-256GB` | Standard | 64 | 256 GB | €2669/mo | `2706.0694` | `2570.7659` |
| `rdb.standard.80CPU-320GB` | Standard | 80 | 320 GB | €3429/mo | `3476.625` | `3302.7938` |
| `rdb.memory.2CPU-16GB` | High Memory | 2 | 16 GB | €126/mo | `127.75` | `121.3625` |
| `rdb.memory.4CPU-32GB` | High Memory | 4 | 32 GB | €283/mo | `286.9306` | `272.5841` |
| `rdb.memory.8CPU-64GB` | High Memory | 8 | 64 GB | €593/mo | `601.2361` | `571.1743` |
| `rdb.memory.12CPU-96GB` | High Memory | 12 | 96 GB | €883/mo | `895.2639` | `850.5007` |
| `rdb.memory.16CPU-128GB` | High Memory | 16 | 128 GB | €1173/mo | `1189.2917` | `1129.8271` |
| `rdb.memory.24CPU-192GB` | High Memory | 24 | 192 GB | €1800/mo | `1825.00` | `1733.75` |
| `rdb.memory.32CPU-256GB` | High Memory | 32 | 256 GB | €2380/mo | `2413.0556` | `2292.4028` |
| `rdb.memory.48CPU-384GB` | High Memory | 48 | 384 GB | €3655/mo | `3705.7639` | `3520.4757` |
| `rdb.memory.64CPU-512GB` | High Memory | 64 | 512 GB | €4855/mo | `4922.4306` | `4676.3091` |

### Managed Valkey

Category `cache.redis` (PRD #552 milestone 7: Valkey speaks the Redis protocol). Pages:
<https://upcloud.com/docs/products/managed-valkey/>,
<https://upcloud.com/docs/products/managed-valkey/availability/>,
<https://upcloud.com/docs/products/managed-valkey/configurations/>,
<https://upcloud.com/docs/products/managed-valkey/backups/>,
<https://upcloud.com/docs/products/managed-valkey/encryption/>,
<https://upcloud.com/docs/products/managed-valkey/faq/>, all fetched 2026-11-27.

The base offering is a single-node service, the lowest tier: the configurations page offers "2 and 3-node
clustered solutions as well as single-node unclustered options". Two or three nodes are the variant
*Managed Valkey Multi-node*.

- `encryption-at-rest`: "Data-at-rest encryption covers both active service instances and backups stored
  in cloud object storage." and "full-volume encryption is implemented using LUKS with a unique ephemeral
  key generated for each instance and volume" (encryption page); "Are the backups encrypted at rest? Yes,
  all backups are encrypted." (FAQ). **Needs:** nothing beyond the base, single-node tier.
- `snapshots` (a point-in-time copy of the data set, ADR 0046): "Each Managed Database plan includes
  automated backups. A new service gets its first backup shortly after it's created, and then one every
  12 hours." and "Backups are taken using RDB snapshots" (backups page). A restore "creates a new service",
  from a stored backup, "not a point in time between them" (same page). **Needs:** persistence left on:
  "you can disable them completely by setting "valkey_persistence" to "off" ... A service with persistence
  off has no backups" (same page). No page states the property's default, but "A new service gets its
  first backup shortly after it's created" says a new service is backed up (milestone 7's decision D5, as
  OVHcloud lists it for its default).
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`: the
  availability page marks each of these zones "Available" in its one column "Managed Databases for
  Valkey".
- **Plans and prices** (saved copy of <https://upcloud.com/pricing/>, read 2026-11-27, *Managed
  Databases*, *In-memory databases*, tab "1 Node", "Global price"; identifiers from the configurations
  page, table "1 node - Valkey"): all eight 1-node plans, at the page's monthly price × 730 / 720
  (*Prices*), in every zone. vCPU is the "CPU cores" column (the pricing page's "Cores" agrees), memory
  the "Memory" column ("Plan identifiers use GB as shorthand; the Memory column gives the size in GiB",
  configurations page). Included storage is `0`: no storage is sold or billed separately, and the
  offering has no storage price. Each plan includes 24 hours of backups. `1x1xCPU-1GB` is kept (decision
  D2), with an account limit: "Each account can have up to 5 database services on 1 CPU and 1 GiB plans",
  shared with the MySQL and PostgreSQL Developer plans (configurations page). Leaving it out would price
  every 1 GiB cache at the €50 2 GiB plan.
- **Fixed node count** (decided question 10, issue #558, ADR 0055): exactly 1 node (the pricing page's
  "1 Node" tab; the configurations page's 1-node table), stored as `nodeCount` `1` to `1`. A cache with
  `count` above 1 is priced on *Managed Valkey Multi-node*, which runs it, and here only when no tier
  does, at one node.
- **Plan billing cap:** none; "Database clusters are billed hourly according to the selected
  configuration plan until the instance is deleted" (configurations page), with no cap.

| Plan | Nodes | CPU cores | Memory | Page price | Stored |
|---|---|---|---|---|---|
| `1x1xCPU-1GB` | 1 | 1 | 1 GiB | €8/mo | `8.1111` |
| `1x1xCPU-2GB` | 1 | 1 | 2 GiB | €50/mo | `50.6944` |
| `1x2xCPU-4GB` | 1 | 2 | 4 GiB | €90/mo | `91.25` |
| `1x2xCPU-8GB` | 1 | 2 | 8 GiB | €120/mo | `121.6667` |
| `1x2xCPU-14GB` | 1 | 2 | 14 GiB | €160/mo | `162.2222` |
| `1x4xCPU-28GB` | 1 | 4 | 28 GiB | €300/mo | `304.1667` |
| `1x8xCPU-56GB` | 1 | 8 | 56 GiB | €590/mo | `598.1944` |
| `1x16xCPU-112GB` | 1 | 16 | 112 GiB | €1160/mo | `1176.1111` |

### Managed Valkey Multi-node

Category `cache.redis`. A variant of *Managed Valkey* (tier-variant rule): a service of two or three
nodes. Pages: <https://upcloud.com/docs/products/managed-valkey/high-availability/>,
<https://upcloud.com/docs/products/managed-valkey/faq/>,
<https://upcloud.com/docs/products/managed-valkey/configurations/>,
<https://upcloud.com/docs/products/managed-valkey/availability/>,
<https://upcloud.com/docs/products/managed-valkey/backups/>,
<https://upcloud.com/docs/products/managed-valkey/encryption/>, all fetched 2026-11-27.

- `encryption-at-rest`, `snapshots`: as for *Managed Valkey*; the pages state them per service, not per
  plan ("Each Managed Database plan includes automated backups"). **Needs:** as for *Managed Valkey*.
- `node-high-availability`: "In clustered database deployments, nodes are created on physically separated
  backend hosts to ensure redundancy in case of hardware failure." and "The standby node is elevated to
  the role of the new primary node and immediately assumes serving clients" (high availability page);
  "the automated fail-over is only possible with clusters of 2 or more nodes" (FAQ). **Needs:** two or
  three nodes. **Scope:** node level only: the nodes are in the service's one zone, a single data centre,
  and if primary and standby both fail "this process entails some data loss because the primary node is
  restored from the most recent available backup" (high availability page).
- Regions `de-fra1`, `dk-cph1`, `es-mad1`, `fi-hel1`, `fi-hel2`, `nl-ams1`, `pl-waw1`, `se-sto1`
  (tier-variant zones): the availability page has one column for the product and none per plan, and the
  configurations page states the 1-, 2- and 3-node tables with no location caveat.
- **Plans and prices** (saved copy of <https://upcloud.com/pricing/>, read 2026-11-27, *Managed
  Databases*, *In-memory databases*, tab "2 Nodes", "Global price"; identifiers from the configurations
  page, table "2 nodes - Valkey"). **Per plan, converted to per node.** Each tab prices the whole service:
  the 2- and 3-node prices are not the 1-node price × nodes (4 GB: €90, €170, €260), and "The Managed
  Database plans are priced according to the number of nodes and the resources allocated to each node"
  (configurations page). Memory and cores are per node (`2x2xCPU-4GB` has the memory and cores of
  `1x2xCPU-4GB`; the identifier's prefix is the node count). ADR 0025 counts a cache's nodes in
  `size.count`, and the estimate multiplies the plan price by it, so a plan's stored price is the price
  of **one node of a 2-node service**: the page price ÷ 2 × 730 / 720, rounded once, half up, to 4
  places (decision D1). Rounding the whole plan first and then halving would give `50.6945` for
  `2x1xCPU-2GB`, against `50.6944`; every other row agrees either way. Included storage is `0`, no
  storage price, 36 hours of backups per plan. There is no 1 GiB 2-node plan.
- **Fixed node counts** (decided question 10, issue #558, ADR 0055): exactly 2 or 3 nodes (the pricing
  page's "2 Nodes" and "3 Nodes" tabs; the configurations page's 2- and 3-node tables), stored as
  `nodeCount` `2` to `3`. A cache with `count` 1, or none, priced here is billed at 2 nodes; one above 3
  at 3. The 3-node plans are not in the snapshot (decision D1: their plan names would tie the 2-node ones
  on memory, and matching takes the cheapest). A 3-node cache priced at `count` 3 × the 2-node per-node
  price is low by at most 1.92% (4 GiB: 3 × 86.1806 = 258.54 against the 3-node per-node 87.8704 × 3 =
  263.61, 1.92% low; 8 GiB 1.43%, 14 GiB 1.06%, 56 GiB 0.28%, 2, 28 and 112 GiB 0%).
- **The tie** (decision D6, answered by issue #558 and ADR 0055). A cache that needs neither
  `node-high-availability` nor anything else the tiers differ on is `direct` on both tiers, and at 4, 8,
  14 and 56 GiB the 2-node per-node price is below the 1-node plan (4 GiB: `86.1806` against `91.25`).
  Until ADR 0055 the estimate took the cheapest plan among the tied candidates and priced a 1-node cache
  up to 5.6% low on the multi-node tier. Now the plan is chosen among the tiers that run the resource's
  count, by its price × the billed count: a 1-node 4 GiB cache is `1x2xCPU-4GB` at 91.25, and a 2- or
  3-node one `2x2xCPU-4GB` at 2 or 3 × 86.1806.
- **Plan billing cap:** none, as for *Managed Valkey*.

| Plan | Nodes | CPU cores (per node) | Memory (per node) | Page price (whole service) | Page ÷ 2 | Stored per node |
|---|---|---|---|---|---|---|
| `2x1xCPU-2GB` | 2 | 1 | 2 GiB | €100/mo | 50 | `50.6944` |
| `2x2xCPU-4GB` | 2 | 2 | 4 GiB | €170/mo | 85 | `86.1806` |
| `2x2xCPU-8GB` | 2 | 2 | 8 GiB | €230/mo | 115 | `116.5972` |
| `2x2xCPU-14GB` | 2 | 2 | 14 GiB | €310/mo | 155 | `157.1528` |
| `2x4xCPU-28GB` | 2 | 4 | 28 GiB | €600/mo | 300 | `304.1667` |
| `2x8xCPU-56GB` | 2 | 8 | 56 GiB | €1170/mo | 585 | `593.125` |
| `2x16xCPU-112GB` | 2 | 16 | 112 GiB | €2320/mo | 1160 | `1176.1111` |

The 3-node plans, for reference (pricing page, tab "3 Nodes"; configurations page, "3 nodes - Valkey"),
84 hours of backups each, not in the snapshot:

| Plan | Nodes | CPU cores (per node) | Memory (per node) | Page price (whole service) | Page ÷ 3 | Per node × 730 / 720 |
|---|---|---|---|---|---|---|
| `3x1xCPU-2GB` | 3 | 1 | 2 GiB | €150/mo | 50 | 50.6944 |
| `3x2xCPU-4GB` | 3 | 2 | 4 GiB | €260/mo | 86.6667 | 87.8704 |
| `3x2xCPU-8GB` | 3 | 2 | 8 GiB | €350/mo | 116.6667 | 118.287 |
| `3x2xCPU-14GB` | 3 | 2 | 14 GiB | €470/mo | 156.6667 | 158.8426 |
| `3x4xCPU-28GB` | 3 | 4 | 28 GiB | €900/mo | 300 | 304.1667 |
| `3x8xCPU-56GB` | 3 | 8 | 56 GiB | €1760/mo | 586.6667 | 594.8148 |
| `3x16xCPU-112GB` | 3 | 16 | 112 GiB | €3480/mo | 1160 | 1176.1111 |

## Left out on purpose

- **No `serverless.function` or `messaging.queue` offering.** The product sections of the documentation
  (from <https://upcloud.com/docs/llms.txt> and <https://upcloud.com/docs/sitemap.xml>) are block storage,
  CDN, cloud servers, container registry, file storage, GPU servers, managed Kubernetes, managed load
  balancer, managed MySQL, managed object storage, managed OpenSearch, managed PostgreSQL, managed Valkey,
  NAT gateway, networking, private cloud and VPN gateway. None is a function-as-a-service or a message
  queue product. So a resource of either category gets fit none on UpCloud.
- **No `compute.baremetal` offering (issue #187, ADR 0023).** The same product list has no bare-metal
  server: Cloud Servers and GPU Servers are virtual machines, and Private Cloud runs Cloud Servers on
  dedicated hosts, still under a hypervisor. So a bare-metal server gets fit none on UpCloud, and Cloud
  Servers serve `compute.vm` only.
- **Managed Valkey is not a queue.** `llms.txt` describes it as "commonly used as a database, cache,
  streaming engine, or message broker". It serves `cache.redis` (*Managed Valkey*), not a queue product
  with acknowledgement or a dead-letter queue, so it does not serve `messaging.queue` or
  `messaging.topic`.
- **No `database.mongodb`, `messaging.topic` or `serverless.container` offering (PRD #552 milestone 7).**
  The product list above (checked again in `llms.txt` and the pricing page's product menu on 2026-11-27)
  has no MongoDB-compatible database (the managed databases are PostgreSQL, MySQL, Valkey and
  OpenSearch), no publish-subscribe product and no serverless container product (Managed Kubernetes runs
  containers on worker nodes the user sizes). So a resource of any of the three gets fit none on UpCloud.
- **No `registry.container` offering: Container Registry is in open beta.** The product page
  (<https://upcloud.com/docs/products/container-registry/>, read for PRD #552) says "standard UpCloud
  SLAs do not apply", and the pricing page (saved copy of <https://upcloud.com/pricing/>, read
  2026-11-27) lists it under "Container Registry Beta Plans" (Starter "25 GiB" "€9 /mo", Pro "250 GiB"
  "€30 /mo"). Beta features are left out (*Rules applied*), so a container registry gets fit none until
  it is generally available.
- **No `messaging.kafka` offering (PRD #571 milestone 6).** The product list
  (<https://upcloud.com/docs/products/>, and `llms.txt`, both fetched 2026-11-28) has no Kafka, streaming
  or broker product: its managed databases are MySQL, PostgreSQL, Valkey and OpenSearch, and Managed
  Valkey is no Kafka broker (above). So a Kafka cluster gets fit none on UpCloud.
- **No `network.dns` offering (PRD #581 milestone 7).** The DNS page of the networking documentation
  (<https://upcloud.com/docs/products/networking/dns/>, read for PRD #581 on 2026-11-25) says "We do not
  currently offer a user-configurable authoritative DNS service for hosting your domain names". What
  it does describe hosts no zone: a resolver for the servers' own lookups ("UpCloud network includes a
  Domain Name Service resolver at each location") and reverse DNS per IP address. Neither serves a
  public zone on UpCloud's name servers, so a public DNS zone gets fit none on UpCloud.
- **Other products not in the snapshot:** CDN, GPU Servers (Cloud Servers already serve `compute.vm`),
  NAT Gateway, Private Cloud and VPN Gateway: no matching taxonomy category in scope.
- **Managed OpenSearch Premium plans (PRD #571 milestone 6, decision D3).** The pricing page's
  *Search and analytics* tab "Premium" (saved copy of <https://upcloud.com/pricing/>, read
  2026-11-27) sells the same nodes as Business (3 to 15 nodes of 2 cores and 4, 8 or 14 GiB)
  with more bundled storage and 7 backup days: 3 × 4 GB with 600 GB "€580/mo", 3 × 8 GB with
  1200 GB "€1000/mo", 3 × 14 GB with 2100 GB "€1620/mo", and 6, 9, 12 and 15 × 14 GB at
  "€3240/mo", "€4860/mo", "€6480/mo" and "€8100/mo" (configurations page,
  "7-day backups – OpenSearch", `3x2xCPU-4GB-600GB-7D` and the rest). They add no capability in the
  vocabulary (longer retention is none), and with no per-GiB storage price the estimate cannot prefer a
  Premium plan for its storage: a plan's included storage does not decide which plan covers a resource
  (matching is on vCPUs and memory, PRD #571 *Estimates*), so a Premium plan would never be chosen over
  the cheaper Business plan of the same flavour (ADR 0011, as OVHcloud's Advanced plans, PRD #571
  milestone 5, decision D1). A search cluster needing more than 140 GiB a node is therefore "not
  estimated: no storage price" on UpCloud rather than priced on Premium.
- **Managed OpenSearch 6- to 15-node Business plans (PRD #571 milestone 6, decision D2).** The
  same per-node flavour as `3x2xCPU-14GB-420GB`; listed for reference with their per-node prices
  under *Managed OpenSearch Multi-node*.
- **Managed OpenSearch additional disk space.** Available in 10 GiB steps (*Managed OpenSearch*, No
  storage price), but unpriced for OpenSearch on the pricing page, so no storage price is recorded.
- **Managed OpenSearch `point-in-time-restore`.** The OpenSearch backups page says "A restore brings back
  the data as it was at one of the stored backups, not at any point in time in between". Two generic
  texts say otherwise: the OpenSearch FAQ ("These allow you to go back to any minute from the last 24
  hours", in an answer about full daily backups that also speaks of "master/replica" nodes, the
  relational databases' model) and the pricing page's Business and Premium cards ("Backup PTR for 72
  hours (3 days)", "Backup PTR for a week (7 days)", with "PTR" not defined). The product's own backups
  page is specific, and the capability is stated in full nowhere for OpenSearch, so neither tier lists
  it (target rule); a page that states point-in-time recovery for OpenSearch reverses it.
- **`udp` and `ipv6` on Managed Load Balancer.** Frontends run in `tcp` or `http` mode only, and the
  frontend network is "IPv4" only ("Currently only IPv4 network family is supported", API reference);
  *Managed Load Balancer* gives the quotes. No page states UDP or IPv6 traffic to a frontend, so a source
  load balancer that needs either is partial on UpCloud. A page stating either reverses it.
- **Managed Valkey `sharding`.** No page read (product, configurations, high availability, FAQ,
  customisable properties, scaling) mentions cluster mode or sharding; "clustered" on the configurations
  page means a primary and standby nodes. So neither tier lists it.
- **Managed Valkey data loss on a double failure.** On *Managed Valkey Multi-node*, if primary and standby
  both fail, the primary "is restored from the most recent available backup" with "some data loss" (high
  availability page): node level holds for one failure only, which is what `node-high-availability`
  claims.
- **File Storage `snapshots`.** No File Storage page read on 2026-11-27 mentions a snapshot or backup of a
  share (`file-storage/snapshots/`, `faq/` and `billing/` answered HTTP 404), so neither variant lists it.
- **File Storage `node-high-availability`.** The only statement is "High availability : Built on
  redundant infrastructure for reliability" (changelog, 2026-02-06); no page names a failure the share
  serves through. Not stated in full, and no `storage.file` capability needs it.
- **Managed Kubernetes `autoscaling` (beta, user-installed).** The autoscaling page
  (<https://upcloud.com/docs/products/managed-kubernetes/autoscaling/>) describes Cluster Autoscaler as
  "an additional component" that "has to be configured & installed"; the guide
  (<https://upcloud.com/docs/guides/cluster-autoscaler/>) has the user apply manifests from a branch of
  UpCloud's autoscaler fork and run it on worker nodes. The only status statement is the changelog entry
  "Cluster Autoscaler beta released" (2023-09-26,
  <https://upcloud.com/docs/changelog/2023-09-26-cluster-autoscaler-beta/>), with no later general
  availability entry. It is neither generally available nor managed, so no tier lists it, and a
  `kubernetes.managed` resource that needs autoscaling is partial on UpCloud. OVHcloud and Scaleway both
  list it.
- **Block Storage `node-high-availability` (target rule).** The storage system page
  (<https://upcloud.com/docs/products/block-storage/storage-system/>) says data "is stored in clusters of
  two separate storage backends to ensure high performance and uninterrupted availability", with
  "tolerance against failures through the use of storage clusters". That describes copies of the data,
  but no page names a failure that an attached device keeps serving through with no manual action, so the
  capability is not stated in full, as for OVHcloud Block Storage. Zone level is not claimed either: a
  device is "bound to the location" it is created in (Cloud Servers storage page), and backups are stored
  "in the same data centre as the origin Cloud Server" (backups page).
- **`encryption-at-rest` on Cloud Servers.** A server's storage devices, the operating system disk
  included, can be created encrypted ("Any block storage device can be encrypted, including the storage
  device holding the Cloud Server's operating system", Block Storage encryption page). That is a feature
  of the storage device, which *Block Storage Encrypted* carries, not of the server, as for the OVHcloud
  and Scaleway Instances offerings. Leaving it off only understates the server.
- **`encryption-at-rest` on Managed Kubernetes.** The encrypted clusters page
  (<https://upcloud.com/docs/products/managed-kubernetes/encrypted-clusters/>) describes encryption of
  node storage and persistent volumes, chosen per cluster or node group and "currently only available
  over Terraform and API". It is an option of the storage the cluster uses, not of the managed control
  plane; neither OVHcloud nor Scaleway lists it on Kubernetes, and leaving it off only understates.
- **Cloud Servers `node-high-availability` and `zone-high-availability`.** The system architecture page
  (<https://upcloud.com/docs/products/cloud-servers/system-architecture/>) describes "Automatic transfer of
  Cloud Servers to healthy hosts" after compute host failures: the server is moved and restarted, not
  kept serving through the loss, as for the other targets' virtual machines. Live migrations are "performed
  only within the same data centre" (<https://upcloud.com/docs/products/cloud-servers/live-migration/>). No Cloud Server autoscaling product is documented either.
- **`zone-high-availability` on every offering.** Each zone is one data centre, and no product documents a
  service that keeps serving through the loss of its zone. For Managed PostgreSQL and MySQL, the backups
  pages say backups are kept "in another location in the same region", available "even in the unlikely
  event that the database's whole location goes down"; that is backup durability, and recovery is a
  restore into a new service, not failover without manual action. Managed Valkey's backups are "kept
  off-site, in another location in the same region as the database" (Valkey backups page), the same
  backup durability, and so are Managed OpenSearch's ("backups are kept off-site, in another location in
  the same region as the database", OpenSearch backups page). Managed Kubernetes documents no cluster
  spanning zones, Managed Object Storage stores each region's data in one location, a Managed Load
  Balancer is created in one location, and "All servers accessing a File Storage instance must be in
  the same location" (File Storage concepts page).
- **Managed Object Storage `node-high-availability`.** No page read describes replication, durability or
  failover for the service. Object Lock and Bucket Replication are listed as unsupported S3 APIs (S3
  compatibility page).
- **`snapshots` on Managed PostgreSQL and MySQL.** No user snapshot feature is documented: backups are
  automated and restore is point-in-time into a new service. OVHcloud's databases do not list it either.
- **Features the vocabulary has no capability for**, left out: customer-managed keys (Object Storage
  server-side encryption with customer keys; LUKS inside a server), off-site database backups in another
  location, Kubernetes private node groups, node anti-affinity (documented as "best effort",
  <https://upcloud.com/docs/products/managed-kubernetes/data-plane/>), S3
  lifecycle policies, and PostgreSQL connection pooling.

Prices and plans left out (PRD #190 milestone 5, read 2026-11-13 from <https://upcloud.com/pricing/>):

- **Managed Kubernetes worker-node storage beyond a plan's included storage** (*Managed Kubernetes*,
  *Managed Kubernetes Production*). The Managed Kubernetes billing page
  (<https://upcloud.com/docs/products/managed-kubernetes/billing/>, read 2026-11-13) refers only to Cloud
  Server pricing, and the pricing page (<https://upcloud.com/pricing/>, read 2026-11-13) gives no per-GiB
  node storage price. Its Cloud Native node-group example, 8 nodes of 2 cores, 8 GB and 20 GB at
  "€252.88/mo", is €31.61 a node against the €24.00 `CLOUDNATIVE-2xCPU-8GB` Cloud Server plan, leaving €7.61 for 20 GB:
  neither MaxIOPS (€4.40) nor Standard (€1.70), with or without an IPv4 address (€3.47). The *Cloud
  Servers* storage price is not assumed to apply, so none is recorded, and a sized node needing more disk
  than its plan includes is "not estimated" (PRD #190 milestone 6).
- **Cloud Native plans as Managed Kubernetes worker nodes** (*Managed Kubernetes*, *Managed Kubernetes
  Production*; the 42 `CLOUDNATIVE-*` plans, which *Cloud Servers* keeps). The billing page lets a node
  use them, but they include no storage ("Cloud Native and GPU plans don't include storage", Block Storage
  billing page), every node needs a disk, and the Kubernetes offerings have no storage price (previous
  entry). Plan matching picks the cheapest plan that fits, so a Cloud Native plan would win many sizes and
  price a node without its disk: the page's own example prices a `CLOUDNATIVE-2xCPU-8GB` node with 20 GB at
  €31.61, not the plan's €24. Left out, each Kubernetes offering has 31 plans, all with included storage.
- **Managed Database Developer plans** (`rdb.development.1CPU-1GB`, `rdb.development.1CPU-2GB`,
  `rdb.development.1CPU-4GB`: "€9/mo", "€14/mo", "€24/mo", read 2026-11-13). Their storage is a different
  tier at a different price ("Standard – €0.04/GB/mo" against "MaxIOPS – €0.10/GB/mo" for Standard and
  High Memory), and ADR 0024 allows one storage price per offering and zone, so a Developer service's
  storage would be priced at the wrong tier. They are left out, so a database smaller than 2 vCPU and
  8 GiB is matched to `rdb.standard.2CPU-8GB`, and its estimate is high.
- **Block Storage Standard and Archive tiers** ("€0.085/GB/mo"; "€0.056/GB/mo", "€0.100/GB/mo" in
  Helsinki) and custom images ("€0.330/GB/mo"): one storage price per zone (*Block Storage*). Standard and
  Archive prices also changed on 2026-11-16 (*Prices*).
- **GPU Server plans** as Cloud Servers or Kubernetes nodes: priced per hour ("€0.58/h") and estimated
  "based on a 30-day month", and specialised hardware rather than the general-purpose sizes a VM is
  matched against.
- **Discontinued Cloud Server plans** (the page's *Previous plans*: Developer, General Purpose, High CPU,
  High Memory), "no longer available for deployment", with prices that changed on 2026-11-16.
- **Extra costs a plan does not carry:** Extended 31-day database backups, Simple Backups and on-demand
  backups, floating and additional IPv4 addresses ("€3.47/mo"), Windows Server licences, and public IPv4
  addresses on Cloud Native plans. Network egress is free ("zero-cost egress").
- **The 3-node Valkey plans** (*Managed Valkey Multi-node*, decision D1) and **every Managed Load
  Balancer plan** (decided question 6), each listed in its offering's section for reference.
- **The 6- to 15-node and Premium OpenSearch plans** (PRD #571 milestone 6, decisions D2 and D3), above.
