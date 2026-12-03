package pdfreport

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
)

// ReportComparison writes the PDF comparison report of c and meta to w, laid
// out as the package documentation describes: the title block naming every
// target, one section per target holding that target's single-target sections
// one heading level lower, the contact banner, then How this report is worked
// out, on a new page, and About this report once. Nothing combines the
// targets: the report has no comparison section of its own, as the site's
// comparison has none (PRD #584 milestone 1b, decision 12).
//
// The comparison must hold at least one target, and every target must assess
// the same resources in the same order (assessment.Comparison.Validate).
// Otherwise ReportComparison writes nothing and returns an error. When ctx is
// already done it writes nothing and returns ctx.Err().
func (r *Reporter) ReportComparison(ctx context.Context, w io.Writer, c assessment.Comparison, meta analysis.ReportMeta) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if len(c.Targets) == 0 {
		// The package may not import errors (depguard reporters-stay-offline).
		return fmt.Errorf("render pdf comparison: the comparison holds no target")
	}

	if err := c.Validate(); err != nil {
		return fmt.Errorf("render pdf comparison: %w", err)
	}

	assessments := make([]assessment.Assessment, 0, len(c.Targets))
	for _, t := range c.Targets {
		assessments = append(assessments, t.Assessment)
	}

	source := assessments[0].Source
	subject := []seg{words(helvetica, furnitureSize, "comparison of "+strconv.Itoa(len(c.Targets))+" targets")}

	file, err := r.render(subject, func(d *document) {
		title := []seg{words(helveticaBold, titleSize, "Migration assessment: ")}

		for i, a := range assessments {
			if i > 0 {
				title = append(title, words(helveticaBold, titleSize, nameSeparator))
			}

			title = append(title, value(titleSize, a.Target))
		}

		writeTitle(d, title...)
		writeFacts(d, meta, source, assessments, true)

		noted := new(bool)
		for i, a := range assessments {
			// Each target after the first starts a new page (PRD #584
			// milestone 3, 5).
			if i > 0 {
				d.freshPage()
			}

			d.styledSection(headingStyle{ink: inkColour, goldLeft: true}, 1, value(sectionSize, a.Target))
			writeBody(d, a, 2, noted)
			writeDetails(d, a, 2)
			d.banner()
		}

		d.freshPage()
		writeHow(d, slices.ContainsFunc(assessments, hasEstimates))
		writeAbout(d, r.versionLine, meta, source, assessments)
		d.banner()
	})
	if err != nil {
		return fmt.Errorf("render pdf comparison: %w", err)
	}

	if _, err := io.WriteString(w, file); err != nil {
		return fmt.Errorf("write pdf comparison report: %w", err)
	}

	return nil
}
