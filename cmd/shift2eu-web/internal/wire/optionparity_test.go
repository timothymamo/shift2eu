package wire_test

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/web"
)

// The inventory both driving adapters assess in the option table: a sanitised
// fixture, read by the CLI from a file and by the page from the same bytes.
const optionInventoryPath = "../../../../test/e2e/testdata/inventory.json"

// optionCase is one set of choices both driving adapters must agree on: accepted
// as it is, or refused with the same message.
type optionCase struct {
	name string
	// targets are the page's chosen target keys, in order; the CLI is given them
	// as its one --target value, joined by commas. A nil slice is an empty
	// --target value, which both refuse.
	targets []string
	// regions are the chosen regions, in order; the CLI is given them as its
	// --region value.
	regions []web.Region
	// estimate is the page's estimate switch; false adds --no-estimate.
	estimate bool
}

// TestThePageAndTheCLIRefuseTheSameOptions pins that the option rules are the
// CLI's: one table of option sets runs through the CLI and through the page's
// adapter over the same wire Deps, and each set is accepted by both or refused
// by both with the same message, the CLI's exit code 2 matching the page's
// KindUsage. For an accepted set the PDF the page downloads is the CLI's report,
// byte for byte (PRD #297, PRD #584).
//
// The table holds no schema version: the page's options have none since the JSON
// download left it (ADR 0035), so a --schema-version set is the CLI's own.
func TestThePageAndTheCLIRefuseTheSameOptions(t *testing.T) {
	t.Parallel()

	document := readInventory(t, optionInventoryPath)
	inventoryPath := writeInventory(t, inventoryFileName, document)
	assessor := newAssessor(t)

	tests := []optionCase{
		{name: "the OVHcloud target", targets: []string{"ovhcloud"}, estimate: true},
		{name: "the Scaleway target", targets: []string{"scaleway"}, estimate: true},
		{name: "the UpCloud target", targets: []string{"upcloud"}, estimate: true},
		{name: "every target", targets: []string{"all"}, estimate: true},
		{name: "several targets", targets: []string{"ovhcloud", "upcloud"}, estimate: true},
		{
			name:     "a region for the selected target",
			targets:  []string{"scaleway"},
			regions:  []web.Region{{Target: "scaleway", Region: "nl-ams"}},
			estimate: true,
		},
		{
			name:     "a region for one of several targets",
			targets:  []string{"ovhcloud", "scaleway"},
			regions:  []web.Region{{Target: "scaleway", Region: "fr-par"}},
			estimate: true,
		},
		{name: "estimates on", targets: []string{"scaleway"}, estimate: true},
		{name: "estimates off", targets: []string{"scaleway"}, estimate: false},
		{name: "no target chosen", estimate: true},
		{name: "an unknown target", targets: []string{"nowhere"}, estimate: true},
		{name: "an empty target key", targets: []string{"scaleway", ""}, estimate: true},
		{name: "every target beside another", targets: []string{"all", "scaleway"}, estimate: true},
		{name: "a target given more than once", targets: []string{"scaleway", "scaleway"}, estimate: true},
		{
			name:     "a region for a target not selected",
			targets:  []string{"scaleway"},
			regions:  []web.Region{{Target: "upcloud", Region: "de-fra1"}},
			estimate: true,
		},
		{
			name:    "a region given for one target more than once",
			targets: []string{"ovhcloud", "scaleway"},
			regions: []web.Region{
				{Target: "scaleway", Region: "fr-par"},
				{Target: "scaleway", Region: "nl-ams"},
			},
			estimate: true,
		},
		{
			name:     "an unknown region",
			targets:  []string{"scaleway"},
			regions:  []web.Region{{Target: "scaleway", Region: "xx-nope"}},
			estimate: true,
		},
		{
			// The comparison branch names the target in the message, so both
			// driving adapters must refuse with that same line.
			name:     "an unknown region for one of several targets",
			targets:  []string{"ovhcloud", "scaleway"},
			regions:  []web.Region{{Target: "scaleway", Region: "xx-nope"}},
			estimate: true,
		},
		{
			name:     "an empty region",
			targets:  []string{"scaleway"},
			regions:  []web.Region{{Target: "scaleway"}},
			estimate: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			args := assessArgs(inventoryPath, tc)
			outcome := runCLI(t, args...)

			result, err := assessor.Assess(t.Context(), document, web.Options{
				Targets:       tc.targets,
				Regions:       tc.regions,
				Estimate:      tc.estimate,
				InventoryName: inventoryFileName,
			})

			if outcome.exit == 0 {
				if err != nil {
					t.Fatalf("shift2eu %s succeeded and the page refused the same options: %v",
						strings.Join(args, " "), err)
				}

				compareReport(t, result, outcome.stdout)

				return
			}

			if outcome.exit != 2 {
				t.Fatalf("shift2eu %s = exit %d, want 2 or 0; message: %q",
					strings.Join(args, " "), outcome.exit, outcome.message)
			}

			if err == nil {
				t.Fatalf("shift2eu %s was refused with %q and the page accepted the same options; report: %+v",
					strings.Join(args, " "), outcome.message, result)
			}

			var usage *web.Error
			if !errors.As(err, &usage) || usage.Kind != web.KindUsage {
				t.Fatalf("the page refused the options the CLI refused with %q, but returned %v (%T), want a KindUsage *web.Error",
					outcome.message, err, err)
			}

			if usage.Error() != outcome.message {
				t.Errorf("the CLI was refused with %q and the page with %q, want the same message",
					outcome.message, usage.Error())
			}

			if len(result.PDF) != 0 || len(result.HTML) != 0 {
				t.Errorf("the page refused the options and still answered a report: %+v", result)
			}
		})
	}
}

// assessArgs returns the CLI's argument list for tc, the options the page is
// given as the same option set on the command line. --format pdf is always
// there: the PDF is the report both driving adapters render, so it is the one
// the two answers are compared over.
func assessArgs(inventoryPath string, tc optionCase) []string {
	args := []string{
		"assess",
		"--inventory", inventoryPath,
		"--target", strings.Join(tc.targets, ","),
		"--format", pdfFormat,
	}

	if len(tc.regions) > 0 {
		pairs := make([]string, 0, len(tc.regions))
		for _, region := range tc.regions {
			pairs = append(pairs, region.Target+"="+region.Region)
		}

		args = append(args, "--region", strings.Join(pairs, ","))
	}

	if !tc.estimate {
		args = append(args, "--no-estimate")
	}

	return args
}

// compareReport fails when the page's PDF differs from the CLI's report for the
// same options.
func compareReport(t *testing.T, result web.Result, cliReport []byte) {
	t.Helper()

	if !bytes.Equal(cliReport, result.PDF) {
		t.Errorf("the page's PDF download differs from `shift2eu assess --format pdf` for the same options (-CLI +page):\n%s",
			cmpDiff(cliReport, result.PDF))
	}
}

// cmpDiff renders the first line two reports differ on, with both versions
// quoted, so a parity failure names one change.
func cmpDiff(want, got []byte) string {
	wantLines := strings.Split(string(want), "\n")
	gotLines := strings.Split(string(got), "\n")

	for i := 0; i < max(len(wantLines), len(gotLines)); i++ {
		var wantLine, gotLine string
		if i < len(wantLines) {
			wantLine = wantLines[i]
		}

		if i < len(gotLines) {
			gotLine = gotLines[i]
		}

		if wantLine != gotLine {
			return "line " + strconv.Itoa(i+1) + ":\n  CLI:  " + strconv.Quote(wantLine) +
				"\n  page: " + strconv.Quote(gotLine)
		}
	}

	return "the two reports hold the same lines but differ in their bytes"
}
