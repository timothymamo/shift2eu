package pdfreport_test

// The golden PDFs are the specification of the format the reporter writes
// (ADR 0049): testdata/*.golden.pdf hold the reporter's own reports and
// comparisons, and test/e2e/testdata/*.pdf.golden what the built binary writes
// end to end. Each golden test compares freshly rendered bytes with its golden
// and parses those bytes with the tests' reader (reader_test.go), so a golden
// file that no reader opens would only ever show up as a byte mismatch. This
// file reads every committed golden from disk through that same reader, so the
// files the repository ships are files a PDF reader opens.

import (
	"os"
	"path/filepath"
	"testing"
)

// e2eGoldenDir is where the built binary's PDF goldens live, relative to this
// package's directory: they are documents of the same format, written by this
// reporter through the CLI, so the same reader and the same invariants hold for
// them.
const e2eGoldenDir = "../../../../test/e2e/testdata"

// e2eGoldens are the PDF goldens test/e2e/pdf_test.go pins: one target's report,
// and the comparison of every target.
var e2eGoldens = []string{"assess-all.pdf.golden", "assess-ovhcloud.pdf.golden"}

// TestGoldenPDFsOpen parses every committed golden PDF through the tests'
// reader and checks the writer's structural invariants on it: the ten of the
// reporter's own tests (report_test.go, comparison_test.go and hostile_test.go)
// and the two the binary's end-to-end test writes.
func TestGoldenPDFsOpen(t *testing.T) {
	t.Parallel()

	goldens, err := filepath.Glob(filepath.Join("testdata", "*.golden.pdf"))
	if err != nil {
		t.Fatalf("glob testdata/*.golden.pdf: %v", err)
	}

	if len(goldens) == 0 {
		t.Fatal("no golden PDF matches testdata/*.golden.pdf: the reporter's goldens must be pinned")
	}

	for _, name := range e2eGoldens {
		goldens = append(goldens, filepath.Join(e2eGoldenDir, name))
	}

	for _, path := range goldens {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			if file := checkPDFStructure(t, data); len(file.pages) == 0 {
				t.Errorf("%s opens in the reader but holds no page", path)
			}
		})
	}
}
