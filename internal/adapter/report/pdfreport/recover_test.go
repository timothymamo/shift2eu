package pdfreport_test

// A layout panic is recovered at the report's public render entry and returned
// as an error (PRD #584, Decided by the maintainer (2026-11-28), 10): a layout
// bug must fail the CLI's run (cmd/shift2eu --format pdf) and the page's
// download, never crash either. The panic a real layout makes is decimal's on a
// negative number; no report of today's data reaches one, so the layout's
// writer is made to panic instead (pdfreport.PanicInLayout) and the entries are
// entered with a complete report behind the panic.

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
)

// layoutPanic stands for the layout's own panic: decimal's, on a number below
// zero.
const layoutPanic = "pdfreport: decimal of a negative number -12: the layout drew below zero"

// TestReportRecoversALayoutPanic pins that both of the reporter's public render
// entries, the one a single-target run calls and the one a comparison calls,
// recover a panic of the layout and return it as an error, with nothing of the
// report written: the whole file is built before any of it is written.
//
// It is not parallel, unlike the rest of the package: pdfreport.PanicInLayout
// swaps the layout's writer for the whole package, which no other test may run
// beside.
func TestReportRecoversALayoutPanic(t *testing.T) {
	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	tests := []struct {
		name string
		// comparison is whether the case enters ReportComparison, the entry a
		// comparison of several targets runs through, rather than Report.
		comparison bool
	}{
		{name: "a single-target report"},
		{name: "a comparison report", comparison: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reporter := pdfreport.New(versionLine)
			a := estimateAssessment(t, "", true)
			c := assessment.Compare(assessTargets(t, newInventory(t, sourceName, comparisonResources()), threeTargetKeys()))

			pdfreport.PanicInLayout(t, layoutPanic)

			var out bytes.Buffer

			panicked, err := renderRecovering(t.Context(), &out, func(ctx context.Context, w io.Writer) error {
				if tc.comparison {
					return reporter.ReportComparison(ctx, w, c, meta)
				}

				return reporter.Report(ctx, w, a, meta)
			})

			if panicked != nil {
				t.Fatalf("%s let the layout's panic through as %v, want it recovered and returned as an error (PRD #584, decision 10): a layout bug must fail the CLI's run and the page's download, never crash them",
					tc.name, panicked)
			}

			if err == nil {
				t.Fatalf("%s returned no error though the layout panicked, want the panic as an error, so the CLI fails the run and the page reports a failed download",
					tc.name)
			}

			if !strings.Contains(err.Error(), layoutPanic) {
				t.Errorf("%s returned the error %q, want it to carry the layout panic's message %q: the error line is where the reason a report failed is read",
					tc.name, err.Error(), layoutPanic)
			}

			if out.Len() != 0 {
				t.Errorf("%s wrote %d bytes of an unfinished report, want nothing: the whole file is built before any of it is written",
					tc.name, out.Len())
			}
		})
	}
}

// renderRecovering runs render over w and returns the panic it made instead of
// returning, if it made one, and its error. The entries are expected to recover
// the layout's panic themselves, so a panic here is the case's failure;
// recovering it in the test reports that failure instead of crashing the run and
// hiding the other cases.
func renderRecovering(ctx context.Context, w io.Writer, render func(context.Context, io.Writer) error) (panicked any, err error) {
	defer func() { panicked = recover() }()

	return nil, render(ctx, w)
}
