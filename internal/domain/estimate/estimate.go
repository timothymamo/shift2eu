package estimate

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
)

// HoursPerMonth is the hours of an average month, 365 × 24 / 12: the hours a
// monthly list price stands for, and the hoursPerMonth a resource that gives
// none runs (ADR 0025).
const HoursPerMonth = 730

// Method is how a taxonomy category is priced.
type Method string

const (
	// ByPlan is a category priced by plan: compute.vm, compute.baremetal,
	// kubernetes.managed (its nodes), database.postgresql, database.mysql,
	// database.mongodb, search.opensearch (its data nodes) and messaging.kafka
	// (its brokers), matched on vCPUs and memory (ADR 0047), and cache.redis (its
	// nodes), matched on memory alone (catalog.MatchesOnMemory, ADR 0046).
	ByPlan Method = "plan"
	// ByStorage is a category priced by stored GiB: storage.block,
	// storage.object and storage.file (its provisioned GiB).
	ByStorage Method = "storage"
	// ByStoredGiB is a category priced by the GiB it stores, either per GiB or
	// by the cheapest plan whose included storage holds it
	// (catalog.MatchesOnStorage): registry.container, its stored images
	// (ADR 0055).
	ByStoredGiB Method = "stored-gib"
	// ByUsage is a category priced by requests, messages or seconds run, which
	// this tool does not estimate: serverless.function, serverless.container,
	// messaging.queue and messaging.topic.
	ByUsage Method = "usage"
	// NotPriced is a category that is never priced: network.loadbalancer
	// (ADR 0046), network.dns (PRD #581, ADR 0048: a zone is billed per zone
	// and per query, which no inventory field records), taxonomy.Unclassified,
	// and any category this package does not know.
	NotPriced Method = "not-priced"
)

// PricingOf returns how category c is priced.
func PricingOf(c taxonomy.Category) Method {
	switch c {
	case taxonomy.ComputeVM, taxonomy.ComputeBareMetal, taxonomy.KubernetesManaged,
		taxonomy.DatabasePostgreSQL, taxonomy.DatabaseMySQL, taxonomy.DatabaseMongoDB,
		taxonomy.CacheRedis, taxonomy.SearchOpenSearch, taxonomy.MessagingKafka:
		return ByPlan
	case taxonomy.StorageBlock, taxonomy.StorageObject, taxonomy.StorageFile:
		return ByStorage
	case taxonomy.RegistryContainer:
		return ByStoredGiB
	case taxonomy.ServerlessFunction, taxonomy.ServerlessContainer,
		taxonomy.MessagingQueue, taxonomy.MessagingTopic:
		return ByUsage
	default:
		return NotPriced
	}
}

// Reason says why a resource is not estimated.
type Reason string

// The reasons a resource is not estimated, checked in this order: the first
// that applies is the one an Estimate gives.
const (
	// NoFit is the reason for a resource with fit mapping.None, including one
	// that is unclassified or not offered in the chosen region.
	NoFit Reason = "no-fit"
	// UsagePriced is the reason for a resource with a fit whose category is
	// priced by usage (ByUsage).
	UsagePriced Reason = "usage-priced"
	// NeverPriced is the reason for a resource with a fit whose category is
	// never priced (NotPriced), such as a load balancer, which a target bills
	// per size but not per use (ADR 0046). It sits where UsagePriced sits in
	// the order. Its value is that of the Method NotPriced, a different type.
	NeverPriced Reason = "not-priced"
	// NoSize is the reason for a resource that does not give the size its
	// category is priced by: vcpus and memoryGiB for ByPlan (both needed),
	// memoryGiB alone for a category matched on memory alone (cache.redis),
	// storageGiB for ByStorage and ByStoredGiB. A size or usage that is NaN, infinite or
	// negative, which only a resource built without inventory.New can hold, is
	// no size either.
	NoSize Reason = "no-size"
	// NoPlan is the reason for a ByPlan resource whose best candidate offerings
	// list no plan at all.
	NoPlan Reason = "no-plan"
	// NoPlanLargeEnough is the reason for a ByPlan resource whose vCPUs or memory
	// no plan of the best candidate offerings covers, and for a ByStoredGiB
	// resource whose best candidate offerings all sell plans and none of whose
	// plans includes its stored GiB (ADR 0055). Estimate.Largest names the
	// largest plan.
	NoPlanLargeEnough Reason = "no-plan-large-enough"
	// NotOffered is the reason for a resource none of whose best candidate
	// offerings is offered in the estimate region (catalog.Offering.AvailableIn,
	// the availability mapping.MapIn scopes --region by): for ByStorage, none at
	// all; for ByPlan, none with a covering plan. So when the tied best
	// candidate offered in the region has only plans too small, and another,
	// not offered there, has a covering plan, the reason is NotOffered, not
	// NoPlanLargeEnough (ADR 0027, amended 2026-11-19). There is nothing to
	// price there, which is not a gap in the price data (issue #243). Only
	// Estimate.Region is set.
	NotOffered Reason = "not-offered"
	// NoPrice is the reason for a resource whose covering plans (ByPlan), or
	// whose best candidate offerings' storage (ByStorage), have no price in the
	// estimate region, although an offering of them is offered there. For
	// ByPlan, Estimate.Plan names the covering plan that would have been chosen.
	NoPrice Reason = "no-price"
	// NoStoragePrice is the reason for a ByPlan resource with storage above
	// what its chosen plan includes, whose offering has no per-GiB storage price
	// in the estimate region. Estimate.Plan names the chosen plan.
	NoStoragePrice Reason = "no-storage-price"
)

// Plan is the plan an estimate chose, or names in a reason, as the catalog
// lists it.
type Plan struct {
	// Name is the plan's name.
	Name string
	// VCPUs is the plan's vCPU count.
	VCPUs int64
	// MemoryMilliGiB is the plan's memory in thousandths of a GiB.
	MemoryMilliGiB int64
	// IncludedStorageGiB is the storage the plan includes, in GiB.
	IncludedStorageGiB int64
	// MinimumStorageGiB is the fewest GiB the target sells the plan's storage
	// at (catalog.Plan.MinimumStorageGiB), 0 when it states none (ADR 0055,
	// amended by issue #817).
	MinimumStorageGiB int64
	// Priced is true when the plan has a price in the estimate region. It is
	// false for the plan of Reason NoPrice, and may be false for Largest.
	Priced bool
	// Price is the plan's monthly price in the estimate region when Priced, and
	// zero otherwise. A price of 0 with Priced true is a free plan.
	Price Money
}

// Breakdown is what an estimate is made of. Its parts sum to Estimate.Monthly.
type Breakdown struct {
	// Plan is the plan price × count × hoursPerMonth / 730 on an uncapped
	// offering, and the plan price × count × min(hoursPerMonth, cap) / cap on an
	// offering whose PlanBillingCapHours is cap (ADR 0029); zero for ByStorage.
	// For ByStoredGiB it is the plan's monthly price, unscaled (ADR 0055).
	// The count is the billed count: the resource's count clamped to the
	// offering's catalog.NodeCount (ADR 0055). The plan is chosen by monthly
	// price × billed count, before the hours scaling (see cheapest).
	Plan Money
	// Storage is the storage the estimate prices × the per-GiB price, never
	// scaled by hours: for compute.vm, compute.baremetal, kubernetes.managed,
	// search.opensearch and messaging.kafka the GiB above what the plan
	// includes per instance or node, × the billed count; for
	// database.postgresql, database.mysql and database.mongodb the GiB of the
	// service's data above what the plan includes, once (not × count: the
	// snapshots' database storage prices and included storage are for the whole
	// service). A resource whose storageGiB is below the chosen plan's
	// catalog.Plan.MinimumStorageGiB is priced at that minimum, before the
	// included storage is taken off (ADR 0055, amended by issue #817); for
	// storage.block the volume's GiB × count; for storage.object
	// the stored GiB; for storage.file the provisioned GiB. A volume, bucket or
	// share below its offering's MinimumStorageGiB is priced at the minimum
	// (ADR 0055); for registry.container priced per GiB the stored GiB.
	Storage Money
	// FixedFee is the offering's fixed fee in the estimate region × hoursPerMonth
	// / 730, never capped by PlanBillingCapHours, once per resource and never ×
	// count (ADR 0026); zero when the
	// offering charges none.
	FixedFee Money
}

// Estimate is the plan and monthly list price of one resource at one target.
type Estimate struct {
	// Region is the target region the estimate is for, whether or not the
	// resource could be estimated.
	Region string
	// Estimated is true when Monthly holds the resource's estimate. When it is
	// false, Reason says why, and Monthly and Breakdown are zero: a resource that
	// is not estimated is never counted as 0 EUR.
	Estimated bool
	// Reason is why the resource is not estimated, and "" when it is.
	Reason Reason
	// Offering is the name of the offering the estimate is on: the chosen plan's
	// offering, Largest's offering for NoPlanLargeEnough, the offering whose
	// storage price was used for ByStorage, and "" otherwise.
	Offering string
	// Plan is the chosen plan: set when Estimated for ByPlan, and for a
	// ByStoredGiB resource priced by plan, and for NoPrice and NoStoragePrice on
	// ByPlan; nil otherwise.
	Plan *Plan
	// Largest is the largest plan of the best candidate offerings, set for
	// NoPlanLargeEnough only.
	Largest *Plan
	// Monthly is the estimated monthly list price, exact, excluding VAT and
	// discounts, set when Estimated.
	Monthly Money
	// Breakdown is what Monthly is made of, set when Estimated.
	Breakdown Breakdown
	// CountAssumed is true when the estimate priced a resource whose category
	// takes a count but that gives none, as one (ADR 0025). It is set only when
	// Estimated.
	CountAssumed bool
	// HoursAssumed is true when the estimate priced a ByPlan resource that gives
	// no hoursPerMonth as running 730 hours (ADR 0025). It is set only when
	// Estimated.
	HoursAssumed bool
	// BillingCapHours is the PlanBillingCapHours of the chosen plan's offering
	// when the resource is estimated ByPlan on an offering that caps the billed
	// hours of its plans (ADR 0029), so a report can state the cap. It is 0 for
	// an uncapped offering, for ByStorage and for a resource not estimated.
	BillingCapHours int64
	// StorageNotIncluded names the storage the estimate leaves out (ADR 0032):
	// BootVolume or DataStorage for a resource estimated ByPlan whose chosen
	// plan includes no storage, whose offering prices storage per GiB in the
	// estimate region, and which gives no storage size; "" otherwise. It is set
	// only when Estimated.
	StorageNotIncluded StorageNotIncluded
	// BilledCount is the node count the plan was priced at when it differs
	// from the resource's count (ADR 0055), and 0 otherwise. NodeCount is the
	// chosen offering's catalog.NodeCount, set with it. Both are set only when
	// Estimated.
	BilledCount int64
	NodeCount   catalog.NodeCount
	// BilledStorageGiB is the minimum the storage was priced at when the
	// resource's storageGiB is below its offering's MinimumStorageGiB, or,
	// for ByPlan, below the chosen plan's catalog.Plan.MinimumStorageGiB
	// (ADR 0055, amended by issue #817), and 0 otherwise. It is set only when
	// Estimated.
	BilledStorageGiB int64
}

// StorageNotIncluded names the storage an estimate by plan leaves out: the
// chosen plan includes none, its offering prices storage per GiB in the
// estimate region, and the resource gives no storage size (ADR 0032).
type StorageNotIncluded string

const (
	// BootVolume is left out of an estimate for compute.vm, compute.baremetal
	// and kubernetes.managed: each instance's or node's boot volume.
	BootVolume StorageNotIncluded = "boot-volume"
	// DataStorage is left out of an estimate for database.postgresql,
	// database.mysql, database.mongodb, search.opensearch and messaging.kafka:
	// the service's data storage (ADR 0047).
	DataStorage StorageNotIncluded = "data-storage"
)

// For estimates the resource of result, a mapping onto a target's catalog, in
// region, the estimate region (the region the user chose, or the snapshot's
// default region). See the package documentation and ADR 0027 for the rules.
//
// For only reads result. It expects result to come from mapping.Map or
// mapping.MapIn on a resource from an inventory.Inventory and a catalog from
// catalog.New.
func For(result mapping.Result, region string) Estimate {
	if result.Fit == mapping.None {
		return Estimate{Region: region, Reason: NoFit}
	}

	r := result.Resource
	offerings := bestOfferings(result.Candidates)

	switch PricingOf(r.Category) {
	case ByPlan:
		return byPlan(r, offerings, region)
	case ByStorage:
		return byStorage(r, offerings, region)
	case ByStoredGiB:
		return byStoredGiB(r, offerings, region)
	case ByUsage:
		return Estimate{Region: region, Reason: UsagePriced}
	default:
		return Estimate{Region: region, Reason: NeverPriced}
	}
}

// bestOfferings returns the offerings of the best candidates: the first one
// and every other with its fit and as many missing capabilities, in candidate
// order (assessment.Verdict.Ties names the same offerings).
func bestOfferings(candidates []mapping.Candidate) []catalog.Offering {
	if len(candidates) == 0 {
		return nil
	}

	first := candidates[0]

	var out []catalog.Offering

	for _, c := range candidates {
		if c.Fit == first.Fit && len(c.Missing) == len(first.Missing) {
			out = append(out, c.Offering)
		}
	}

	return out
}

// offeredIn returns the offerings available in region
// (catalog.Offering.AvailableIn, the availability mapping.MapIn scopes a
// region by), in their order. An offering elsewhere has no price in region, so
// leaving it out changes no price: every plan price and storage price of an
// offering is in one of the offering's regions, because catalog.New, the only
// constructor of a catalog.Catalog, refuses any other (catalog.ErrPriceRegion).
func offeredIn(offerings []catalog.Offering, region string) []catalog.Offering {
	var out []catalog.Offering

	for _, o := range offerings {
		if o.AvailableIn(region) {
			out = append(out, o)
		}
	}

	return out
}

// plansOfferedIn returns the plans of plans whose offering is available in
// region, in their order: offeredIn for plans.
func plansOfferedIn(plans []offeredPlan, region string) []offeredPlan {
	var out []offeredPlan

	for _, op := range plans {
		if op.offering.AvailableIn(region) {
			out = append(out, op)
		}
	}

	return out
}

// offeredPlan is one plan of one of the best candidate offerings.
type offeredPlan struct {
	offering catalog.Offering
	plan     catalog.Plan
}

// byPlan estimates a resource priced by plan. A resource of a category matched
// on memory alone (catalog.MatchesOnMemory, ADR 0046) needs only memoryGiB,
// is covered by memory alone, orders plans without their vCPUs and never adds
// storage.
func byPlan(r inventory.Resource, offerings []catalog.Offering, region string) Estimate {
	e := Estimate{Region: region}
	m := matcher{memoryOnly: catalog.MatchesOnMemory(r.Category)}

	if r.Size == nil || r.Size.MemoryGiB == nil || (!m.memoryOnly && r.Size.VCPUs == nil) {
		e.Reason = NoSize

		return e
	}

	vcpus, okVCPUs := new(big.Rat), true
	if !m.memoryOnly {
		vcpus, okVCPUs = exact(*r.Size.VCPUs)
	}

	memoryGiB, okMemory := exact(*r.Size.MemoryGiB)

	stored, okStored := (*big.Rat)(nil), true
	if !m.memoryOnly {
		stored, okStored = optionalExact(r.Size.StorageGiB)
	}

	count, countAssumed, okCount := countOf(r.Size)
	hours, hoursAssumed, okHours := hoursOf(r.Usage)

	if !okVCPUs || !okMemory || !okStored || !okCount || !okHours {
		e.Reason = NoSize

		return e
	}

	memory := new(big.Rat).Mul(memoryGiB, big.NewRat(1000, 1))

	var all []offeredPlan

	for _, o := range offerings {
		for _, p := range o.Plans {
			all = append(all, offeredPlan{offering: o, plan: p})
		}
	}

	if len(all) == 0 {
		e.Reason = NoPlan

		return e
	}

	var covering []offeredPlan

	for _, op := range all {
		if big.NewRat(op.plan.MemoryMilliGiB, 1).Cmp(memory) >= 0 &&
			(m.memoryOnly || big.NewRat(op.plan.VCPUs, 1).Cmp(vcpus) >= 0) {
			covering = append(covering, op)
		}
	}

	if len(covering) == 0 {
		largest := all[0]
		for _, op := range all[1:] {
			if m.larger(op, largest) {
				largest = op
			}
		}

		e.Reason = NoPlanLargeEnough
		e.Offering = largest.offering.Name
		e.Largest = planOf(largest, region)

		return e
	}

	covering = plansOfferedIn(covering, region)
	if len(covering) == 0 {
		e.Reason = NotOffered

		return e
	}

	nodes := count.Num().Int64()

	chosen, ok := m.cheapest(covering, region, nodes)
	if !ok {
		first := covering[0]
		for _, op := range covering[1:] {
			if m.smaller(op, first) {
				first = op
			}
		}

		e.Reason = NoPrice
		e.Offering = first.offering.Name
		e.Plan = planOf(first, region)

		return e
	}

	e.Offering = chosen.offering.Name
	e.Plan = planOf(chosen, region)

	// The plan, and storage that is per node, are priced at the node count the
	// offering bills (ADR 0055).
	billedNodes := chosen.offering.NodeCount.Billed(nodes)
	billed := big.NewRat(billedNodes, 1)

	storage := new(big.Rat)

	// The chosen plan's own minimum (ADR 0055, amended by issue #817) raises
	// the storage the offering bills, before what the plan includes is taken
	// off. The plan was chosen by its price alone, as before. A resource that
	// gives no storage size is billed no minimum: StorageNotIncluded says so.
	var billedStorageGiB int64

	if minimum := chosen.plan.MinimumStorageGiB; stored != nil && minimum > 0 &&
		stored.Cmp(big.NewRat(minimum, 1)) < 0 {
		stored = big.NewRat(minimum, 1)
		billedStorageGiB = minimum
	}

	if stored != nil {
		extra := new(big.Rat).Sub(stored, big.NewRat(chosen.plan.IncludedStorageGiB, 1))
		if extra.Sign() > 0 {
			perGiB, ok := chosen.offering.StoragePrice(region)
			if !ok {
				e.Reason = NoStoragePrice

				return e
			}

			storage.Mul(extra, amount(perGiB))

			if !storedOnce(r.Category) {
				storage.Mul(storage, billed)
			}
		}
	}

	planPrice := e.Plan.Price.rat()
	planPrice.Mul(planPrice, billed)
	planPrice.Mul(planPrice, planShare(hours, chosen.offering.PlanBillingCapHours))

	fee := new(big.Rat)
	if a, ok := chosen.offering.FixedFee(region); ok {
		fee.Mul(amount(a), monthShare(hours))
	}

	e.Estimated = true
	e.Breakdown = Breakdown{Plan: fromRat(planPrice), Storage: fromRat(storage), FixedFee: fromRat(fee)}
	e.Monthly = e.Breakdown.Plan.Add(e.Breakdown.Storage).Add(e.Breakdown.FixedFee)
	e.CountAssumed = countAssumed
	e.HoursAssumed = hoursAssumed
	e.BillingCapHours = chosen.offering.PlanBillingCapHours
	e.StorageNotIncluded = storageNotIncluded(r.Category, billed, stored, chosen, region)
	e.BilledStorageGiB = billedStorageGiB

	if billedNodes != nodes {
		e.BilledCount = billedNodes
		e.NodeCount = chosen.offering.NodeCount
	}

	return e
}

// storageNotIncluded returns the storage an estimate by plan leaves out
// (ADR 0032): none unless the resource gives no storage size, the chosen plan
// includes no storage and its offering prices storage in region; then the
// boot volume for compute.vm, compute.baremetal and kubernetes.managed, the
// data storage for database.postgresql, database.mysql, database.mongodb,
// search.opensearch and messaging.kafka (ADR 0047), and none for any other
// category. A count of 0 is estimated at 0 and leaves nothing out, so it gets
// none.
func storageNotIncluded(c taxonomy.Category, count, stored *big.Rat, chosen offeredPlan, region string) StorageNotIncluded {
	if count.Sign() == 0 || stored != nil || chosen.plan.IncludedStorageGiB != 0 {
		return ""
	}

	if _, ok := chosen.offering.StoragePrice(region); !ok {
		return ""
	}

	switch c {
	case taxonomy.ComputeVM, taxonomy.ComputeBareMetal, taxonomy.KubernetesManaged:
		return BootVolume
	case taxonomy.DatabasePostgreSQL, taxonomy.DatabaseMySQL, taxonomy.DatabaseMongoDB,
		taxonomy.SearchOpenSearch, taxonomy.MessagingKafka:
		return DataStorage
	default:
		return ""
	}
}

// byStorage estimates a resource priced by stored GiB, on the best candidate
// offering with the lowest per-GiB price in region, ties by offering name.
func byStorage(r inventory.Resource, offerings []catalog.Offering, region string) Estimate {
	e := Estimate{Region: region}

	if r.Size == nil || r.Size.StorageGiB == nil {
		e.Reason = NoSize

		return e
	}

	stored, okStored := exact(*r.Size.StorageGiB)
	count, countAssumed, okCount := countOf(r.Size)

	if !okStored || (r.Category == taxonomy.StorageBlock && !okCount) {
		e.Reason = NoSize

		return e
	}

	offerings = offeredIn(offerings, region)
	if len(offerings) == 0 {
		e.Reason = NotOffered

		return e
	}

	var (
		chosen catalog.Offering
		perGiB catalog.Amount
		found  bool
	)

	for _, o := range offerings {
		a, ok := o.StoragePrice(region)
		if !ok {
			continue
		}

		if !found || a < perGiB || (a == perGiB && o.Name < chosen.Name) {
			chosen, perGiB, found = o, a, true
		}
	}

	if !found {
		e.Reason = NoPrice

		return e
	}

	// A volume, share or bucket below the offering's minimum is billed at the
	// minimum (ADR 0055).
	if chosen.MinimumStorageGiB > 0 && stored.Cmp(big.NewRat(chosen.MinimumStorageGiB, 1)) < 0 {
		stored = big.NewRat(chosen.MinimumStorageGiB, 1)
		e.BilledStorageGiB = chosen.MinimumStorageGiB
	}

	storage := new(big.Rat).Mul(stored, amount(perGiB))

	if r.Category == taxonomy.StorageBlock {
		storage.Mul(storage, count)
		e.CountAssumed = countAssumed
	}

	e.Estimated = true
	e.Offering = chosen.Name
	e.Breakdown = Breakdown{Storage: fromRat(storage)}
	e.Monthly = e.Breakdown.Storage

	return e
}

// byStoredGiB estimates a resource priced by the GiB it stores (ADR 0055): on
// each best candidate offering, an offering with plans is covered by its plans
// whose included storage holds the stored GiB, and an offering without plans
// is always covered, at the stored GiB × its per-GiB price. When no plan
// covers and no offering that covers is offered in region (every best
// offering has plans, or the only per-GiB ones are sold elsewhere, issue
// #817), the reason is NoPlanLargeEnough with
// the plan that includes the most storage (then plan name, then offering
// name). Each covering offering offered in region gives one amount, its
// cheapest covering plan with a price (ties by less included storage, then
// plan name) or its per-GiB amount, and the lowest amount wins, ties by
// offering name. A plan is never scaled by hours or count: a registry takes
// neither.
func byStoredGiB(r inventory.Resource, offerings []catalog.Offering, region string) Estimate {
	e := Estimate{Region: region}

	if r.Size == nil || r.Size.StorageGiB == nil {
		e.Reason = NoSize

		return e
	}

	stored, ok := exact(*r.Size.StorageGiB)
	if !ok {
		e.Reason = NoSize

		return e
	}

	type option struct {
		offering catalog.Offering
		covering []offeredPlan // nil for an offering priced per GiB
	}

	var (
		options []option
		all     []offeredPlan
	)

	for _, o := range offerings {
		if len(o.Plans) == 0 {
			options = append(options, option{offering: o})

			continue
		}

		var covering []offeredPlan

		for _, p := range o.Plans {
			op := offeredPlan{offering: o, plan: p}
			all = append(all, op)

			if big.NewRat(p.IncludedStorageGiB, 1).Cmp(stored) >= 0 {
				covering = append(covering, op)
			}
		}

		if len(covering) > 0 {
			options = append(options, option{offering: o, covering: covering})
		}
	}

	var (
		offered       []option
		anyPlanCovers bool
	)

	for _, opt := range options {
		anyPlanCovers = anyPlanCovers || opt.covering != nil

		if opt.offering.AvailableIn(region) {
			offered = append(offered, opt)
		}
	}

	// The plans are too small when no plan covers the stored GiB and nothing
	// that would cover it is offered in region: a per-GiB offering sold only
	// elsewhere prices nothing here, so it does not turn the too-small reason
	// into NotOffered (issue #817).
	if !anyPlanCovers && len(offered) == 0 && len(all) > 0 {
		largest := all[0]
		for _, op := range all[1:] {
			if holdsMore(op, largest) {
				largest = op
			}
		}

		e.Reason = NoPlanLargeEnough
		e.Offering = largest.offering.Name
		e.Largest = planOf(largest, region)

		return e
	}

	if len(offered) == 0 {
		e.Reason = NotOffered

		return e
	}

	var (
		best      Estimate
		bestTotal Money
		found     bool
	)

	for _, opt := range offered {
		candidate, ok := storedGiBAmount(opt.offering, opt.covering, stored, region)
		if !ok {
			continue
		}

		if !found || candidate.Monthly.Cmp(bestTotal) < 0 ||
			(candidate.Monthly.Cmp(bestTotal) == 0 && candidate.Offering < best.Offering) {
			best, bestTotal, found = candidate, candidate.Monthly, true
		}
	}

	if !found {
		e.Reason = NoPrice

		return e
	}

	return best
}

// storedGiBAmount returns the estimate of stored GiB on offering o in region:
// its cheapest covering plan with a price there (ties by less included
// storage, then plan name) when covering is not nil, or stored × its per-GiB
// price. It returns false when o has no such price in region.
func storedGiBAmount(o catalog.Offering, covering []offeredPlan, stored *big.Rat, region string) (Estimate, bool) {
	e := Estimate{Region: region, Offering: o.Name, Estimated: true}

	if covering == nil {
		perGiB, ok := o.StoragePrice(region)
		if !ok {
			return Estimate{}, false
		}

		e.Breakdown = Breakdown{Storage: fromRat(new(big.Rat).Mul(stored, amount(perGiB)))}
		e.Monthly = e.Breakdown.Storage

		return e, true
	}

	var (
		chosen offeredPlan
		price  catalog.Amount
		found  bool
	)

	for _, op := range covering {
		a, ok := o.PlanPrice(op.plan.Name, region)
		if !ok {
			continue
		}

		if !found || a < price || (a == price && holdsLess(op, chosen)) {
			chosen, price, found = op, a, true
		}
	}

	if !found {
		return Estimate{}, false
	}

	e.Plan = planOf(chosen, region)
	e.Breakdown = Breakdown{Plan: FromAmount(price)}
	e.Monthly = e.Breakdown.Plan

	return e, true
}

// holdsMore reports whether plan a includes more storage than plan b, then
// comes first by plan name and offering name in byte order.
func holdsMore(a, b offeredPlan) bool {
	if a.plan.IncludedStorageGiB != b.plan.IncludedStorageGiB {
		return a.plan.IncludedStorageGiB > b.plan.IncludedStorageGiB
	}

	return compareNames(a, b) < 0
}

// holdsLess reports whether plan a includes less storage than plan b, then
// comes first by plan name and offering name in byte order.
func holdsLess(a, b offeredPlan) bool {
	if a.plan.IncludedStorageGiB != b.plan.IncludedStorageGiB {
		return a.plan.IncludedStorageGiB < b.plan.IncludedStorageGiB
	}

	return compareNames(a, b) < 0
}

// cheapest returns the covering plan priced in region whose bill for nodes
// nodes is cheapest, ties broken by smaller, and false when none is priced
// there (ADR 0055, amending ADR 0027). Among the priced plans, only those on an
// offering that runs nodes (catalog.NodeCount zero or Max at least nodes) are
// considered when there is any; then each plan's monthly price × the node
// count its offering bills is compared. When none runs nodes, the offering
// with the largest Max comes first, then the cheapest bill (billedBefore): the
// tier that runs the most nodes is the closest to what the target would bill,
// where the cheapest bill alone would pick the largest under-estimate. On
// offerings without a node count this
// is the monthly price × nodes for every plan, so the order is the monthly
// price's, as before. It compares monthly plan prices, not the hours-scaled
// Breakdown.Plan: that picks the cheapest estimate only while every covering
// offering bills the same share, which holds while the offerings of a category
// in one target share one PlanBillingCapHours (ADR 0029). A target mixing
// capped and uncapped offerings in one category could get a plan that is
// dearer at partial hours.
func (m matcher) cheapest(covering []offeredPlan, region string, nodes int64) (offeredPlan, bool) {
	type pricedPlan struct {
		op   offeredPlan
		bill int64
		runs bool
	}

	var (
		priced  []pricedPlan
		anyRuns bool
	)

	for _, op := range covering {
		a, ok := op.offering.PlanPrice(op.plan.Name, region)
		if !ok {
			continue
		}

		count := op.offering.NodeCount
		runs := count.IsZero() || count.Max >= nodes
		anyRuns = anyRuns || runs
		// At most MaxAmount × MaxNodeCount: far below the int64 range.
		priced = append(priced, pricedPlan{op: op, bill: int64(a) * count.Billed(nodes), runs: runs})
	}

	var (
		best  pricedPlan
		found bool
	)

	// Invariant shared with billedBefore: the plans compared here all run nodes
	// when anyRuns is true (the others are skipped), so billedBefore orders
	// them by bill alone; only when anyRuns is false, and every plan falls
	// short, does it put the largest Max first. Pass billedBefore this anyRuns,
	// never a per-plan runs.
	for _, p := range priced {
		if anyRuns && !p.runs {
			continue
		}

		if !found || m.billedBefore(p.op, best.op, p.bill, best.bill, anyRuns) {
			best, found = p, true
		}
	}

	return best.op, found
}

// billedBefore reports whether plan a, billed aBill on an offering with node
// count aCount, comes before plan b in cheapest's order. When no priced
// offering runs the resource's count (runsAny false), the offering that runs
// the most nodes (the largest Max) comes first, as the closest to what the
// target would bill (ADR 0055); then, and otherwise, the cheaper bill, then
// the smaller plan.
func (m matcher) billedBefore(a, b offeredPlan, aBill, bBill int64, runsAny bool) bool {
	if !runsAny && a.offering.NodeCount.Max != b.offering.NodeCount.Max {
		return a.offering.NodeCount.Max > b.offering.NodeCount.Max
	}

	if aBill != bBill {
		return aBill < bBill
	}

	return m.smaller(a, b)
}

// matcher holds how a resource's category is matched to plans: on vCPUs and
// memory, or, when memoryOnly, on memory alone (ADR 0046), in which case the
// plans' vCPUs take no part in the plan order either.
type matcher struct {
	memoryOnly bool
}

// smaller reports whether a comes before b in the plan order: fewer vCPUs
// (unless memoryOnly), less memory, then plan name and offering name in byte
// order.
func (m matcher) smaller(a, b offeredPlan) bool {
	return m.comparePlans(a, b) < 0
}

// larger reports whether a is a larger plan than b: more vCPUs (unless
// memoryOnly), more memory, then the smaller plan name and the smaller offering
// name in byte order.
func (m matcher) larger(a, b offeredPlan) bool {
	if !m.memoryOnly && a.plan.VCPUs != b.plan.VCPUs {
		return a.plan.VCPUs > b.plan.VCPUs
	}

	if a.plan.MemoryMilliGiB != b.plan.MemoryMilliGiB {
		return a.plan.MemoryMilliGiB > b.plan.MemoryMilliGiB
	}

	return compareNames(a, b) < 0
}

// comparePlans orders plans by vCPUs (unless memoryOnly), memory, plan name
// and offering name.
func (m matcher) comparePlans(a, b offeredPlan) int {
	switch {
	case !m.memoryOnly && a.plan.VCPUs != b.plan.VCPUs:
		return compareInt(a.plan.VCPUs, b.plan.VCPUs)
	case a.plan.MemoryMilliGiB != b.plan.MemoryMilliGiB:
		return compareInt(a.plan.MemoryMilliGiB, b.plan.MemoryMilliGiB)
	default:
		return compareNames(a, b)
	}
}

// compareNames orders plans by plan name, then offering name, in byte order.
func compareNames(a, b offeredPlan) int {
	if d := strings.Compare(a.plan.Name, b.plan.Name); d != 0 {
		return d
	}

	return strings.Compare(a.offering.Name, b.offering.Name)
}

// compareInt returns -1, 0 or +1 as a is less than, equal to or greater than b.
func compareInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// planOf returns op's plan as an estimate names it, with its price in region.
func planOf(op offeredPlan, region string) *Plan {
	p := &Plan{
		Name:               op.plan.Name,
		VCPUs:              op.plan.VCPUs,
		MemoryMilliGiB:     op.plan.MemoryMilliGiB,
		IncludedStorageGiB: op.plan.IncludedStorageGiB,
		MinimumStorageGiB:  op.plan.MinimumStorageGiB,
	}

	if a, ok := op.offering.PlanPrice(op.plan.Name, region); ok {
		p.Priced = true
		p.Price = FromAmount(a)
	}

	return p
}

// storedOnce reports whether the storage of category c is the whole service's
// data, counted once and not × count: the managed databases (ADR 0027). A
// search.opensearch or messaging.kafka cluster shards its data across its
// nodes, so its storage is per node, × count (ADR 0047).
func storedOnce(c taxonomy.Category) bool {
	return c == taxonomy.DatabasePostgreSQL || c == taxonomy.DatabaseMySQL || c == taxonomy.DatabaseMongoDB
}

// countOf returns the resource's count, or 1 and true when it gives none. The
// last result is false for a negative count, which no inventory holds
// (inventory.New refuses it) and which is no size at all.
func countOf(size *inventory.Size) (*big.Rat, bool, bool) {
	if size.Count == nil {
		return big.NewRat(1, 1), true, true
	}

	if *size.Count < 0 {
		return nil, false, false
	}

	return big.NewRat(int64(*size.Count), 1), false, true
}

// hoursOf returns the hours a month the resource runs, or HoursPerMonth and
// true when it gives none. The last result is false for a value exact refuses.
func hoursOf(usage *inventory.Usage) (*big.Rat, bool, bool) {
	if usage == nil || usage.HoursPerMonth == nil {
		return big.NewRat(HoursPerMonth, 1), true, true
	}

	hours, ok := exact(*usage.HoursPerMonth)

	return hours, false, ok
}

// monthShare returns hours / HoursPerMonth, the share of a monthly price that
// many hours cost when the price stands for HoursPerMonth hours.
func monthShare(hours *big.Rat) *big.Rat {
	return new(big.Rat).Quo(hours, big.NewRat(HoursPerMonth, 1))
}

// planShare returns the share of a plan's monthly price that hours cost on an
// offering whose plans are billed at most capHours a month: min(hours,
// capHours) / capHours, or monthShare(hours) when capHours is 0, uncapped
// (ADR 0029).
func planShare(hours *big.Rat, capHours int64) *big.Rat {
	if capHours <= 0 {
		return monthShare(hours)
	}

	limit := big.NewRat(capHours, 1)

	billed := hours
	if hours.Cmp(limit) > 0 {
		billed = limit
	}

	return new(big.Rat).Quo(billed, limit)
}

// amount returns the catalog amount a in euros, exactly.
func amount(a catalog.Amount) *big.Rat {
	return big.NewRat(int64(a), catalog.AmountScale)
}

// decimals is how many fractional digits of an inventory number are read
// (ADR 0027): 10^6 bounds every denominator of the arithmetic.
const decimals = 1_000_000

// exact returns v as an exact rational: the decimal of its shortest round-trip
// representation, so 0.1 is exactly 1/10, rounded to six fractional digits,
// half away from zero, so 5e-324 is 0 and 100.0000004 is 100 (ADR 0027). It
// returns false for NaN, ±Inf and a negative value: inventory.New refuses
// them, and a resource built without it that carries one has no size, never a
// size of 0 or a negative price.
func exact(v float64) (*big.Rat, bool) {
	r, ok := new(big.Rat).SetString(strconv.FormatFloat(v, 'g', -1, 64))
	if !ok || r.Sign() < 0 {
		return nil, false
	}

	scaled := r.Mul(r, big.NewRat(decimals, 1))
	whole, rest := new(big.Int).QuoRem(scaled.Num(), scaled.Denom(), new(big.Int))

	// The value is not negative, so half away from zero is half up.
	if rest.Lsh(rest, 1).Cmp(scaled.Denom()) >= 0 {
		whole.Add(whole, big.NewInt(1))
	}

	return new(big.Rat).SetFrac(whole, big.NewInt(decimals)), true
}

// optionalExact is exact for an optional value: nil and true when v is nil.
func optionalExact(v *float64) (*big.Rat, bool) {
	if v == nil {
		return nil, true
	}

	return exact(*v)
}

// Total sums the estimates of an assessment.
type Total struct {
	// Monthly is the exact sum of Monthly over the estimated resources only.
	Monthly Money
	// Estimated is how many resources were estimated.
	Estimated int
	// Resources is how many resources there are, estimated or not: a report
	// shows "Monthly for Estimated of Resources resources".
	Resources int
	// StorageNotIncluded is how many of the estimated resources carry a
	// non-empty Estimate.StorageNotIncluded (ADR 0032).
	StorageNotIncluded int
}

// Sum totals estimates: Monthly over those with Estimated true, how many those
// are, how many of those leave out storage, and len(estimates).
func Sum(estimates []Estimate) Total {
	t := Total{Resources: len(estimates)}

	for _, e := range estimates {
		if e.Estimated {
			t.Monthly = t.Monthly.Add(e.Monthly)
			t.Estimated++

			if e.StorageNotIncluded != "" {
				t.StorageNotIncluded++
			}
		}
	}

	return t
}
