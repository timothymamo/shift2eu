//go:build browser && !js

package browser_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	cdpbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
)

// This file holds the download parity criterion (PRD #297, Assessment in the
// browser, as PRD #584 milestone 2 words it for the PDF): the page's one
// download, `Download PDF`, is byte-identical to what `shift2eu assess --format
// pdf` writes for the same inventory and options, for one target and for a
// comparison of every target. The page's own download function makes the bytes;
// the test reads them from the blob it creates, and compares them with the CLI's
// stdout. The browser still refuses to write the file.

// downloaded is one file the page's download function produced: the blob's
// bytes, the file name it offered and its type.
type downloaded struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Bytes []byte `json:"bytes"`
	URL   string `json:"url"`
}

// recordDownloads makes the page's own download function observable: the test
// keeps the blob and the name its anchor carried, then lets the page's code
// run unchanged. It is how the bytes are read without a file system: the blob
// is the download.
const recordDownloads = `(() => {
	globalThis.__downloads = [];
	const createObjectURL = URL.createObjectURL;
	URL.createObjectURL = function (blob) {
		const url = createObjectURL.call(URL, blob);
		globalThis.__downloads.push({blob: blob, url: url, type: blob.type, name: ""});
		return url;
	};
	const click = HTMLAnchorElement.prototype.click;
	HTMLAnchorElement.prototype.click = function () {
		if (this.download) {
			const last = globalThis.__downloads[globalThis.__downloads.length - 1];
			if (last !== undefined) {
				last.name = this.download;
				last.href = this.href;
			}
		}
		return click.call(this);
	};
	return true;
})()`

// readDownloads returns the files the page's download function produced, with
// their bytes: the PDF is a file format, not text, so the blob is read as an
// array of byte values and never as a string.
const readDownloads = `Promise.all(globalThis.__downloads.map(function (download) {
	return download.blob.arrayBuffer().then(function (buffer) {
		return {name: download.name, type: download.type, bytes: Array.from(new Uint8Array(buffer)), url: download.url};
	});
}))`

// denyDownloads tells the browser to refuse the file the page offers, so nothing
// is written to a disk: the blob is the download, and the page's code is
// unchanged.
func denyDownloads(t *testing.T, ctx context.Context) {
	t.Helper()

	run(t, ctx, chromedp.Func(func(ctx context.Context, _ *chromedp.Target) error {
		_, err := chromedp.CallBrowser(ctx, cdpbrowser.SetDownloadBehavior, cdpbrowser.SetDownloadBehaviorParams{
			Behavior: cdpbrowser.SetDownloadBehaviorBehaviorDeny,
		})

		return err
	}))
}

// TestPDFDownloadParity pins the download parity criterion (PRD #297, Assessment
// in the browser, PRD #584 milestone 2): the page's `Download PDF` offers one
// file, named shift2eu-report.pdf, of the type application/pdf, from a blob: URL,
// and its bytes are exactly what a shift2eu of the same build writes for the same
// inventory and options with --format pdf.
//
// That CLI is the checkout's for a bundle this run built: it is a plain
// `go build` with no -ldflags, and such a bundle is untagged, so both sides print
// the development version line and the bytes match with no stamping. For a
// release's bundle, whose module ci/sitebuild stamped with the release's version,
// commit and date, it is instead the released CLI the run is given in
// referenceEnv (SHIFT2EU_REFERENCE_CLI, as the release's site-browser job passes
// it), so both sides print that release's version line.
func TestPDFDownloadParity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// targets are the page's checked targets, which the CLI is given as its
		// --target value: one is a single-target report, all three a comparison.
		targets []string
	}{
		{name: "one target", targets: []string{"ovhcloud"}},
		{name: "a comparison of every target", targets: []string{"ovhcloud", "scaleway", "upcloud"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := newSite(t)
			ctx := openAssessment(t, s)

			loadExample(t, ctx, "aws")
			setTargets(t, ctx, tc.targets...)
			inventory := eval[string](t, ctx, `document.getElementById("inventory").value`)

			// The blob is the download, so the browser is told to refuse the file
			// itself: nothing is written to a disk and the page's code is unchanged.
			denyDownloads(t, ctx)

			if !eval[bool](t, ctx, recordDownloads) {
				t.Fatal("the download function could not be made observable")
			}

			runAssessment(t, ctx)

			if message := alertOf(t, ctx).Text; message != "" {
				t.Fatalf("the page shows the error %q for the aws example, want the report", message)
			}

			// Estimates are on in the page, so the CLI is given none of its flags.
			waitFor(t, ctx, "the download-pdf button to be enabled",
				`!document.getElementById("download-pdf").disabled`)

			do(t, ctx, chromedp.Click(chromedp.ID("download-pdf")))

			files := evalAsync[[]downloaded](t, ctx, readDownloads)

			if len(files) != 1 {
				t.Fatalf("the page's download function produced %d files, want the one PDF: %v", len(files), files)
			}

			got := files[0]

			if got.Name != "shift2eu-report.pdf" {
				t.Errorf("the download is offered as %q, want %q", got.Name, "shift2eu-report.pdf")
			}

			if got.Type != "application/pdf" {
				t.Errorf("the download (%s) is a %q blob, want %q", got.Name, got.Type, "application/pdf")
			}

			if !strings.HasPrefix(got.URL, "blob:") {
				t.Errorf("the download (%s) is offered from %q, want a blob: URL, which is same-document and sends nothing",
					got.Name, got.URL)
			}

			args := []string{"--target", strings.Join(tc.targets, ","), "--format", "pdf"}
			expected := cliReport(t, cliBinary(t), inventory, args...)

			if diff := pdfDifference(expected, got.Bytes); diff != "" {
				t.Errorf("the page's PDF download is not byte-identical to `shift2eu assess %s` over the same inventory and options: %s",
					strings.Join(args, " "), diff)
			}

			// The bytes are the PDF's own, so the check reads a file format and not
			// a string that survived the page's encoding.
			if len(expected) < len(pdfMagic) || string(expected[:len(pdfMagic)]) != pdfMagic {
				t.Fatalf("the CLI's --format pdf output starts with %q, want %q: the comparison would hold no file format",
					string(expected[:min(len(expected), len(pdfMagic))]), pdfMagic)
			}
		})
	}
}

// pdfMagic is the first bytes of every PDF file.
const pdfMagic = "%PDF-"

// prefix returns the download's first n bytes as a string, so a file format is
// checked on the bytes themselves rather than on a string the page wrote.
func (d downloaded) prefix(n int) string {
	return string(d.Bytes[:min(len(d.Bytes), n)])
}

// pdfDifference reports where the CLI's file and the page's bytes differ, and
// how long each is, so a byte-identity failure names one place. It returns ""
// when the two are the same bytes.
func pdfDifference(want []byte, got []byte) string {
	at := 0
	for at < len(want) && at < len(got) && want[at] == got[at] {
		at++
	}

	if at == len(want) && at == len(got) {
		return ""
	}

	if at < len(want) && at < len(got) {
		return fmt.Sprintf("the first difference is at byte %d, line %d: the CLI wrote the byte value %d, the page's download has %d",
			at, lineOf(want, at), want[at], got[at])
	}

	return fmt.Sprintf("the two files agree on their first %d bytes and then differ in length: the CLI's report is %d bytes, the page's download %d",
		at, len(want), len(got))
}

// lineOf returns the line of the file that byte at sits on, counting from one.
func lineOf(file []byte, at int) int {
	line := 1

	for _, b := range file[:at] {
		if b == '\n' {
			line++
		}
	}

	return line
}
