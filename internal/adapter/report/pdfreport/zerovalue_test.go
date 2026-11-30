package pdfreport_test

// A zero-value Reporter, &pdfreport.Reporter{}, must still write the report.
// The struct is exported and its fields are not, so a caller outside the package
// can build one without New; before the writer became a field of the reporter
// such a caller rendered the report with an empty version line, and nothing of
// that changed: only the writer field New sets is new. The zero value's file is
// therefore the one New("") writes for the same input, byte for byte.

import (
	"bytes"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
)

// TestZeroValueReporterWritesTheReport pins that both of the reporter's public
// render entries, the one a single-target run calls and the one a comparison
// calls, write the whole report from a zero-value Reporter: no error, and the
// same bytes pdfreport.New("") writes for the same input, the version line of a
// reporter New was given no line for.
func TestZeroValueReporterWritesTheReport(t *testing.T) {
	t.Parallel()

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	tests := []struct {
		name string
		// render writes the case's report with r and returns the bytes it wrote.
		render func(tb testing.TB, r *pdfreport.Reporter) ([]byte, error)
	}{
		{
			name: "a single-target report",
			render: func(tb testing.TB, r *pdfreport.Reporter) ([]byte, error) {
				tb.Helper()

				var out bytes.Buffer
				err := r.Report(tb.Context(), &out, estimateAssessment(tb, "", true), meta)

				return out.Bytes(), err
			},
		},
		{
			name: "a comparison report",
			render: func(tb testing.TB, r *pdfreport.Reporter) ([]byte, error) {
				tb.Helper()

				c := assessment.Compare(assessTargets(tb, newInventory(tb, sourceName, comparisonResources()), threeTargetKeys()))

				var out bytes.Buffer
				err := r.ReportComparison(tb.Context(), &out, c, meta)

				return out.Bytes(), err
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			want, err := tc.render(t, pdfreport.New(""))
			if err != nil {
				t.Fatalf("rendering %s with pdfreport.New(\"\") returned unexpected error: %v", tc.name, err)
			}

			if len(want) == 0 {
				t.Fatalf("pdfreport.New(\"\") wrote no bytes for %s, so there is nothing to compare a zero-value reporter against", tc.name)
			}

			got, err := tc.render(t, &pdfreport.Reporter{})
			if err != nil {
				t.Fatalf("rendering %s with (&pdfreport.Reporter{}) returned the error %v, want no error and the file pdfreport.New(\"\") writes: the zero value is buildable outside the package and renders the report with an empty version line",
					tc.name, err)
			}

			if !bytes.Equal(want, got) {
				t.Errorf("a zero-value reporter wrote %d bytes for %s, want the %d bytes pdfreport.New(\"\") writes for it: the zero value renders the report with an empty version line",
					len(got), tc.name, len(want))
			}
		})
	}
}
