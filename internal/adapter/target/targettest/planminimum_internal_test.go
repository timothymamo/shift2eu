package targettest

// This file is an internal test because the target contract's own pieces cannot
// be reached from a black-box test: equalPlan and describePlans are unexported,
// and a catalog.Catalog is built only by catalog.New, so the repeat check's
// comparison of a plan and the violation's dump of it are pinned over the values
// they take. Everything a fake target can return is pinned in
// targettest_test.go.

import (
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/domain/catalog"
)

// planWithMinimum is one plan stating minimum as its fewest GiB of storage and
// every other field the same, so two of them differ in that minimum alone.
func planWithMinimum(minimum int64) catalog.Plan {
	return catalog.Plan{
		Name:              "rdb.standard.2CPU-8GB",
		VCPUs:             2,
		MemoryMilliGiB:    8000,
		MinimumStorageGiB: minimum,
		Prices:            []catalog.Price{{Amount: 608333, Currency: catalog.EUR}},
	}
}

// TestEqualPlanCarriesMinimumStorage pins that a plan's own minimum billed
// storage is part of a plan (ADR 0055, amended by issue #817): the repeat check
// compares what an adapter answers between calls field by field, so an adapter
// that rewrites the minimum alone is not stable, and a comparison that dropped
// the field would let it through.
func TestEqualPlanCarriesMinimumStorage(t *testing.T) {
	t.Parallel()

	none, ten := planWithMinimum(0), planWithMinimum(10)

	if !equalPlan(none, none) || !equalPlan(ten, ten) {
		t.Error("equalPlan() reports a plan unequal to itself, want every field of a plan compared")
	}

	if equalPlan(none, ten) {
		t.Error("equalPlan() reports plans that differ only in MinimumStorageGiB as equal, want them unequal")
	}

	if equalPlan(ten, none) {
		t.Error("equalPlan() reports plans that differ only in MinimumStorageGiB as equal, want them unequal")
	}
}

// TestDescribePlansCarriesMinimumStorage pins that a violation shows a plan's
// own minimum billed storage, so an adapter author reading the repeat violation
// sees what differs (ADR 0055, amended by issue #817).
func TestDescribePlansCarriesMinimumStorage(t *testing.T) {
	t.Parallel()

	none, ten := describePlans([]catalog.Plan{planWithMinimum(0)}), describePlans([]catalog.Plan{planWithMinimum(10)})

	if none == ten {
		t.Fatalf("describePlans() of a plan with no minimum and one with 10 GiB is the same %s, want the MinimumStorageGiB field shown", none)
	}

	if !strings.Contains(ten, "MinimumStorageGiB: 10") {
		t.Errorf("describePlans() of a plan with a 10 GiB minimum = %q, want it to contain %q", ten, "MinimumStorageGiB: 10")
	}

	if !strings.Contains(none, "MinimumStorageGiB: 0") {
		t.Errorf("describePlans() of a plan with no minimum = %q, want it to contain %q", none, "MinimumStorageGiB: 0")
	}
}
