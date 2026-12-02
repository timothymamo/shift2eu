package markdown

import "github.com/timothymamo/shift2eu/internal/domain/assessment"

// The report's own words about a reason and the order it names them in are
// unexported: only renderNotEstimated and notEstimatedReasons use them, and the
// wording stays in this adapter (CLAUDE.md, ubiquitous language: the domain
// gives reasons, not sentences). The black-box test reaches them through these
// aliases, which exist in test builds alone (issue #308).

// ReasonOrder is reasonOrder, for the tests: the order a total names the
// reasons its resources are not estimated in.
var ReasonOrder = reasonOrder

// RenderNotEstimated is renderNotEstimated, for the tests: the phrase a report
// gives an estimate that is not estimated.
var RenderNotEstimated = renderNotEstimated

// EscapeText is escapeText, for the tests: what renderNotEstimated's default
// branch shows an unknown reason as, so the phrase guard compares a phrase with
// the real fallback and not with the raw code (issue #308).
var EscapeText = escapeText

// PlanCell is renderPlan, for the tests: the text of a verdict's Plan cell, so a
// test can pin how a plan from a tied offering is named (ADR 0055) without
// rendering a whole report. renderPlan reads the verdict, because it compares the
// estimate's offering with the verdict's best offering.
func PlanCell(v assessment.Verdict) string {
	return renderPlan(v.Estimate)
}
