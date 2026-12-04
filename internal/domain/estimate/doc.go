// Package estimate picks the plan a resource would run on at a target and
// estimates its monthly list price there (PRD #190 milestone 6, ADR 0027).
//
// For takes one resource's mapping onto a catalog and the region the estimate
// is for. It chooses the plan among the best candidate offerings (those tied
// with the best one on fit and missing capabilities): the cheapest plan in the
// region whose vCPUs and memory are each at least the resource's, ties broken
// by fewer vCPUs, less memory, plan name and offering name. The estimate is the
// plan price × count × hoursPerMonth / 730 (× min(hoursPerMonth, cap) / cap
// instead when the offering bills its plans at most cap hours a month,
// ADR 0029), plus the storage above what the plan includes × the offering's
// per-GiB price, plus the offering's fixed fee once per resource ×
// hoursPerMonth / 730, never capped (ADR 0026). The storage above what the
// plan includes is per node, × count, except for the managed databases
// (database.*), whose storage is the service's data, counted once (ADR 0027):
// search.opensearch and messaging.kafka store per node (ADR 0047). A
// cache.redis resource is matched on memory alone (catalog.MatchesOnMemory,
// ADR 0046): the cheapest plan whose memory covers it, ties broken by less
// memory, plan name and offering name, its per-node price × count, and no
// storage. Storage categories (storage.block, storage.object, storage.file)
// have no plan: their estimate is the stored GiB × the per-GiB price. A
// registry.container resource is priced by the GiB of images it stores
// (ByStoredGiB, "stored-gib", ADR 0055): on an offering without plans, the
// stored GiB × the per-GiB price; on an offering with plans
// (catalog.MatchesOnStorage), its cheapest plan whose included storage holds
// the images, ties by less included storage and plan name, never scaled by
// hours or count. The lowest amount across the best offerings wins, ties by
// offering name; when every best offering has plans and none holds the
// images, the reason is NoPlanLargeEnough with the plan that includes the
// most storage, and a registry without a size is NoSize.
// Categories priced by usage are not estimated, as usage-priced; categories
// never priced (network.loadbalancer, network.dns) are not estimated,
// as NeverPriced ("not-priced"). An estimate on a capped offering records the
// cap (Estimate.BillingCapHours), so a report can state it.
//
// Billed counts and minimum sizes (ADR 0055): on an offering that states the
// node count it bills (catalog.NodeCount), the plan and per-node storage are
// priced at the resource's count clamped to the offering's bounds, and the plan
// is chosen among the tied offerings that run the resource's count (when any
// covering plan is on one) by its price × that billed count; when none runs it,
// the offering with the largest maximum comes first, then the cheapest bill. A
// count above the maximum is priced at the maximum, never a worse fit. On an offering that
// states a minimum billed size (catalog.Offering.MinimumStorageGiB), storage is
// priced at the larger of the resource's size and the minimum, per volume for
// storage.block. A plan may state its own minimum (catalog.Plan.MinimumStorageGiB,
// ADR 0055 as amended by issue #817): the plan is chosen by its price as
// before, then the service's storage is priced at the larger of its size and
// the chosen plan's minimum, once for the service, before the plan's included
// storage is taken off; a resource that gives no storage size is billed no
// minimum. The estimate records the billed count (Estimate.BilledCount,
// Estimate.NodeCount) or size (Estimate.BilledStorageGiB) only when it differs
// from the resource's, so a report can say so; the plan an estimate names
// (Estimate.Plan, Estimate.Largest) carries its own minimum
// (Plan.MinimumStorageGiB, issue #870).
//
// An estimate by plan says which storage it leaves out
// (Estimate.StorageNotIncluded, ADR 0032) when the chosen plan includes no
// storage, its offering prices storage per GiB in the estimate region, and the
// resource gives no storage size: the boot volume for compute.vm,
// compute.baremetal and kubernetes.managed, the data storage for
// database.postgresql, database.mysql, database.mongodb, search.opensearch and
// messaging.kafka (ADR 0047). The note adds a statement, not a price: the
// amount is unchanged, and Sum counts the estimates that carry it.
//
// A resource that cannot be priced is never priced at 0: its Estimate says it
// is not estimated, and why (Reason). Sum totals only the estimated resources
// and counts how many there were; a report that estimates nothing reads the
// reasons from the estimates themselves.
//
// Only the best candidate offerings that are offered in the estimate region
// (catalog.Offering.AvailableIn, the availability mapping.MapIn scopes
// --region by) are priced. When none is (for a plan, none with a covering
// plan, checked after the plans' own reasons), the reason is NotOffered, never
// NoPrice: NoPrice is for an offering offered there whose covering plans or
// per-GiB storage have no price in the snapshot (issue #243). So a resource
// whose tied best candidate offered in the region has only plans too small,
// while another, not offered there, has a covering plan, is NotOffered, not
// NoPlanLargeEnough: a covering plan exists, only not in the region.
//
// Money is exact: an amount of euros held as a rational number (math/big), so
// no product of the inventory's and the catalog's capped numbers can wrap. It
// is rounded to the cent, half away from zero, only when it is formatted
// (ADR 0024). Each inventory number is read as the decimal it prints as,
// rounded to six fractional digits, so 0.1 is exactly 1/10 and the
// denominators stay bounded (ADR 0027).
//
// SumSourceCost sums what the source itself charges (the inventory's
// MonthlyCost) exactly, one sum per currency, never converted, and counts how
// many resources have a cost (ADR 0028). It reads each amount as an inventory
// number is read, and is a fact from the inventory, not an estimate.
//
// Domain layer: standard library and other domain packages only, no I/O, no
// clock.
package estimate
