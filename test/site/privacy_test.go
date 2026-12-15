package site_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// outsideTheManifests is the sentence the privacy page must carry about paths
// the site does not own (PRD #297, Layer 3; milestone 3's privacy statement):
// the site is only the files a release's manifest names, and any other path on
// the host is not part of it, even when it answers, so the live checks that
// compare a page with its manifest cannot vouch for it.
const outsideTheManifests = "The site is only the files named in a release's manifest: any other path on the host, even one that answers, is not part of the site."

// TestPrivacyPageNamesThePathsOutsideTheManifests pins that statement on the
// built privacy page, as one sentence of its text: the page says what the live
// checks do and do not compare, so a reader knows a look-alike page uploaded at a
// new path with a leaked key is outside what a release attests.
func TestPrivacyPageNamesThePathsOutsideTheManifests(t *testing.T) {
	t.Parallel()

	page := theBundle(t).html(t, privacyPageName)

	if text := collapseSpace(page.body(t).textContent()); !strings.Contains(text, outsideTheManifests) {
		t.Errorf("the privacy page does not read %q, want it to say that the site is only the files a release's manifest names and that any other path on the host, even one that answers, is not part of the site: the live checks compare the manifests, / and the service-worker paths only, and the page must say so (PRD #297, Layer 3)",
			outsideTheManifests)
	}
}

// thePDFDownloadStatements are the claims the privacy page makes about the site's
// one report download (PRD #584 milestone 2, Trust and privacy, and PRD #891
// milestone 3, the embedded fonts and PDF/UA-1), each a key phrase of the page's
// own text and why the page must say it: the download is a PDF made in the
// browser, it sends nothing, the file holds no link, action, script or form, its
// only embedded content is the three subset fonts and it has no other embedded
// file, it is tagged for screen readers and conforms to PDF/UA-1, some viewers
// make URL-shaped text clickable and only a click follows it, and the PDF names
// the inventory's file name so a passed-on report says what it was made from.
var thePDFDownloadStatements = []struct{ name, phrase, reason string }{
	{
		name:   "the download is a PDF made in the browser",
		phrase: "The report you download is a PDF made in your browser",
		reason: "the site offers one report format, a PDF the module builds in the page from the inventory already there (PRD #584 milestone 2, ADR 0035)",
	},
	{
		name:   "nothing is sent to make it",
		phrase: "Nothing is sent to make it",
		reason: "the PDF is built from the inventory already in the page, so the promise that nothing leaves the browser holds unchanged (PRD #584 milestone 2, Trust and privacy)",
	},
	{
		name:   "the PDF holds no active content",
		phrase: "The PDF holds no link, action, script or form",
		reason: "the writer emits no /Annots, /URI, /Launch, /JavaScript or /AcroForm, so the page may promise the file carries nothing that runs or follows (PRD #584, ADR 0049)",
	},
	{
		name:   "the PDF embeds only three subset fonts",
		phrase: "and no embedded file: its only embedded content is three subset fonts, Arimo, Arimo Bold and Cousine",
		reason: "the writer embeds only the three subset TrueType fonts Arimo, Arimo Bold and Cousine (PRD #891 milestone 3) and carries no /EmbeddedFile, so the page says what its only embedded content is",
	},
	{
		name:   "the PDF is tagged for screen readers",
		phrase: "It is tagged for screen readers",
		reason: "the writer emits a tagged PDF with a structure tree, marked content and language (PRD #891 milestone 2), so the page may promise screen-reader support",
	},
	{
		name:   "the PDF conforms to PDF/UA-1",
		phrase: "conforms to PDF/UA-1",
		reason: "the writer's tagged PDF is held to PDF/UA-1 by the veraPDF check (PRD #891, ADR 0058), so the page may promise the conformance",
	},
	{
		name:   "some viewers make URL-shaped text clickable",
		phrase: "Some viewers make URL-shaped text clickable on their own",
		reason: "the catalog snapshots' source URLs are printed as text, and a viewer may still link such text on its own, so the page names the one thing the PDF cannot control (PRD #584, ADR 0036)",
	},
	{
		name:   "only a click follows such text",
		phrase: "only a click on such text follows it",
		reason: "the click is what makes a viewer's own link follow, so the page says nothing is followed by itself (PRD #584, ADR 0036)",
	},
	{
		name:   "the PDF names the inventory's file name",
		phrase: "The PDF names your inventory's file name",
		reason: "the report is a document meant to be passed on, so it names the input it ties to (PRD #584 milestone 2, Trust and privacy, decided item 12)",
	},
}

// TestPrivacyPageStatesThePDFDownload pins those statements on the built privacy
// page, each as a key phrase of its text rather than a whole paragraph, so a
// rewording of the prose around them keeps the check while a page that stops
// saying one of them fails. White space is collapsed first, so the page may wrap
// a sentence as it likes.
func TestPrivacyPageStatesThePDFDownload(t *testing.T) {
	t.Parallel()

	text := collapseSpace(theBundle(t).html(t, privacyPageName).body(t).textContent())

	for _, tc := range thePDFDownloadStatements {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if !strings.Contains(text, collapseSpace(tc.phrase)) {
				t.Errorf("the privacy page does not read %q, want it to say that %s: %s",
					tc.phrase, tc.name, tc.reason)
			}
		})
	}
}

// aggregateRequestCounts is the sentence the privacy page must carry about what
// the maintainer learns from the hosting provider (PRD #297 milestone 4, ADR
// 0045): the site moves behind a Serverless Container whose configuration turns
// no access log on, so the one thing the maintainer reads is the provider's
// aggregate request counts, and the page says which facts are not in them and
// for how long they are kept.
const aggregateRequestCounts = "To see how much the site is used, the maintainer reads the hosting provider's aggregate request counts (no IP address, no user agent, no cookie, kept 31 days)."

// TestPrivacyPageNamesTheAggregateRequestCounts pins that sentence on the built
// privacy page: the maintainer reads the hosting provider's aggregate request
// counts, and the page says what they hold none of and for how long they are
// kept.
func TestPrivacyPageNamesTheAggregateRequestCounts(t *testing.T) {
	t.Parallel()

	page := theBundle(t).html(t, privacyPageName)
	text := collapseSpace(page.body(t).textContent())

	if !strings.Contains(text, aggregateRequestCounts) {
		t.Errorf("the privacy page does not read %q, want it to say that the maintainer reads the hosting provider's aggregate request counts, with no IP address, no user agent and no cookie in them, kept 31 days (PRD #297 milestone 4, ADR 0045)",
			aggregateRequestCounts)
	}
}

// TestPrivacyPageClaimsNoPathCountsAndNoAccessLog pins the other side of that
// sentence: the maintainer reads aggregate counts only, so the page may not say
// the site counts requests per path or keeps an access log. Both the container's
// configuration, which turns no log directive on, and the sentence above
// promise it, so a page that claimed either would be wrong about the site.
//
// The assertion is on the words alone, both ways: an occurrence of "per path"
// or "access log" passes only when the word right before it is a negation, so
// the page may add "no access log" but never state one, and a page that mentions
// neither passes too. Nothing has to be present, so a rewrite of the prose
// around the sentences cannot silently stop this from checking anything, and the
// negation-aware form leaves the page free to name what it does not do.
func TestPrivacyPageClaimsNoPathCountsAndNoAccessLog(t *testing.T) {
	t.Parallel()

	page := theBundle(t).html(t, privacyPageName)
	text := collapseSpace(page.body(t).textContent())

	for _, phrase := range []string{"per path", "per-path", "access log", "access-log"} {
		for _, claim := range unnegatedClaims(text, phrase) {
			t.Errorf("the privacy page says %q, want the words %q only in a negation, if at all: the site keeps no access log and counts requests in aggregate, never per path (PRD #297 milestone 4, ADR 0045)",
				claim, phrase)
		}
	}
}

// unnegatedClaims returns each occurrence of phrase in text that no negation is
// the word right before, with the three words before it, so "no access log" is
// no claim and "keeps an access log" is.
func unnegatedClaims(text, phrase string) []string {
	var claims []string

	lower := strings.ToLower(text)

	for rest := lower; ; {
		i := strings.Index(rest, phrase)
		if i < 0 {
			return claims
		}

		words := strings.Fields(rest[:i])
		if len(words) == 0 || !isNegation(words[len(words)-1]) {
			before := words
			if len(before) > 3 {
				before = before[len(before)-3:]
			}

			claims = append(claims, strings.Join(append(append([]string(nil), before...), phrase), " "))
		}

		rest = rest[i+len(phrase):]
	}
}

// isNegation reports whether word, with the punctuation around it trimmed, is
// the negation that turns a claim into its absence in English prose.
func isNegation(word string) bool {
	switch strings.Trim(word, `,.;:()"'`) {
	case "no", "not", "nor", "never", "without":
		return true
	}

	return false
}

// TestUnnegatedClaims pins the helper the privacy page's negative assertion
// rests on, so a bug in it cannot leave that assertion checking nothing: a claim
// must be caught, a negated one let through, and a phrase the page does not hold
// is no claim at all.
func TestUnnegatedClaims(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		text   string
		phrase string
		want   []string
	}{
		{
			name:   "a claim",
			text:   "The maintainer keeps an access log of every visit.",
			phrase: "access log",
			want:   []string{"maintainer keeps an access log"},
		},
		{
			name:   "a negated claim",
			text:   "The maintainer keeps no access log.",
			phrase: "access log",
		},
		{
			name:   "a claim after a negation about something else",
			text:   "No cookie is set, and the provider counts requests per path.",
			phrase: "per path",
			want:   []string{"provider counts requests per path"},
		},
		{
			name:   "a phrase the text does not hold",
			text:   "The maintainer reads aggregate request counts.",
			phrase: "access log",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := unnegatedClaims(tc.text, tc.phrase); !slices.Equal(got, tc.want) {
				t.Errorf("unnegatedClaims(%q, %q) = %q, want %q", tc.text, tc.phrase, got, tc.want)
			}
		})
	}
}

// clearSiteDataSentence is the privacy page's sentence about Clear-Site-Data
// (issue #567, item 1): the site does not send the header, so a page served from
// a poisoned cache stays in the browser's cache until its max-age runs out, and
// the page says what holds rather than what it cannot do.
const clearSiteDataSentence = "since the site does not send Clear-Site-Data."

// coopSentence is the privacy page's Technical note on Cross-Origin-Opener-Policy
// (issue #567, item 2): the site does not send it, so a page that opened this one
// keeps its handle, and it says that rather than that it cannot.
const coopSentence = "One gap remains: the site does not send Cross-Origin-Opener-Policy, so"

// apexRedirectSentence is the downgrade risk's account of the apex redirect (issue
// #567, item 3; issue #601): the site's own front answers http://shift2eu.com with
// a plain-HTTP 308 that carries no HSTS, not the apex redirect's provider, whose
// HSTS the site cannot promise. The scheme is named because only that redirect
// lacks HSTS: the apex's HTTPS answer carries it (apexHSTSSentence). The
// paragraph keeps the downgrade-risk marker the live check reads.
const apexRedirectSentence = "(answered by the site's own front, the same server as www.shift2eu.com, with a plain-HTTP 308 redirect that carries no HSTS)"

// apexHSTSSentence is the downgrade risk's account of where HSTS already
// protects a visit (issue #601): https://shift2eu.com answers with its 308 to
// www.shift2eu.com and carries Strict-Transport-Security: max-age=31536000 for
// shift2eu.com alone, with no includeSubDomains, so a browser that has already
// been to the apex over HTTPS is protected there too. A page that left that out
// would understate the site's protection, and one that said the apex's redirect
// carried no HSTS would be false of the HTTPS one.
const apexHSTSSentence = "at www.shift2eu.com or at https://shift2eu.com, whose 308 redirect to www.shift2eu.com carries HSTS for shift2eu.com alone"

// frameAncestorsSentence is the privacy page's framing guard (issue #567, item
// 4): the Content-Security-Policy header every HTTPS response carries refuses
// the framing, and the page script's own guard travels with the bundle. The
// header rides only on the TLS answers, which is why the sentence names HTTPS
// rather than every response: the scheme's plain redirect carries no headers.
const frameAncestorsSentence = "Every HTTPS response from www.shift2eu.com carries frame-ancestors 'none' in its Content-Security-Policy header, so a browser refuses to show the site inside another page. A meta Content Security Policy cannot carry frame-ancestors, so the page script also stops, and says why, when another page frames it: that guard travels with the bundle to any other origin."

// logsSentence is the privacy page's paragraph on what is logged (issue #567,
// item 5; PRD #297 milestone 4): the front keeps no access log and passes
// neither the visitor's address nor their cookies on, while Scaleway's platform
// - the layer that ends the encrypted connection and so receives every request
// before the front - can log the visitor's address, path and country, which
// Scaleway keeps 1 day, the shortest it allows. The page names the platform,
// not the front, as the layer that answers first, since the front sees only what
// the platform forwards (ADR 0045, What the server answers). It states the
// provider's own retention, not a step the maintainer still has to take: the
// hosting holds the logs at that retention, so the page no longer describes a
// default of 7 days the maintainer would shorten later.
const logsSentence = "The site's front keeps no access log and passes neither your IP address nor your cookies on to the rest of the hosting. Scaleway's platform, which ends the encrypted connection and receives your request before the front does, can log your IP address, the path you request and your country. Scaleway keeps those logs 1 day, the shortest it allows."

// oldPrivacyClaims are the claims the page made before issue #567 and must not
// make again, each with why it is gone: the site cannot send Clear-Site-Data and
// cannot send Cross-Origin-Opener-Policy were both false of the hosting after
// ADR 0045 (the site does not send either header, which is a decision, not a
// gap), the apex redirect's provider was the wrong server once the container
// answered the apex itself, the front answered no request first once Scaleway's
// Serverless Containers platform ended the TLS connection ahead of it and kept
// the logs that can name a visitor, and the page no longer says HSTS protects
// only a browser that visited www.shift2eu.com over HTTPS, since the apex's own
// HTTPS redirect carries it too (issue #601).
var oldPrivacyClaims = []struct{ claim, reason string }{
	{
		claim:  "cannot send Clear-Site-Data",
		reason: "the hosting sends no such header, which is a decision rather than a gap (issue #567, item 1)",
	},
	{
		claim:  "cannot send Cross-Origin-Opener-Policy",
		reason: "the hosting sends no such header either, which is a decision rather than a gap (issue #567, item 2)",
	},
	{
		claim:  "apex redirect's provider",
		reason: "the container holds both hostnames and answers the apex itself (issue #567, item 3)",
	},
	{
		claim:  "the server that answers every request first",
		reason: "Scaleway's platform ends the TLS connection ahead of the front and keeps the logs that can name a visitor (issue #567, item 5)",
	},
	{
		claim:  "no embedded file or font",
		reason: "the PDF embeds three subset fonts (PRD #891 milestone 3), so the page says its only embedded content is those fonts and neither embeds a font nor promises that none is embedded",
	},
	{
		claim:  "HSTS on www.shift2eu.com protects only a browser",
		reason: "the apex's HTTPS 308 to www.shift2eu.com carries Strict-Transport-Security: max-age=31536000 for shift2eu.com alone, so a browser that has been to https://shift2eu.com is protected at the apex too; only the plain-HTTP redirect carries no HSTS (issue #601)",
	},
}

// TestPrivacyPageStatesWhatTheFrontAndTheLogsDo pins the five statements issue
// #567 corrects or adds to the built privacy page and the one issue #601 adds:
// what the site does not send (Clear-Site-Data, Cross-Origin-Opener-Policy), who
// answers the apex and which of its redirects carries HSTS, the framing guard the
// policy header carries, and what the front and Scaleway's logs hold. The
// statements are matched after collapsing white space, as the rest of this file
// does, so the page may wrap them as it likes.
func TestPrivacyPageStatesWhatTheFrontAndTheLogsDo(t *testing.T) {
	t.Parallel()

	text := collapseSpace(theBundle(t).html(t, privacyPageName).body(t).textContent())

	tests := []struct {
		name     string
		sentence string
		expected string
	}{
		{
			name:     "Clear-Site-Data is not sent",
			sentence: clearSiteDataSentence,
			expected: "the page must say that the site does not send Clear-Site-Data: the hosting sends no such header, so the words describe the site rather than a gap it cannot close (issue #567, item 1)",
		},
		{
			name:     "Cross-Origin-Opener-Policy is not sent",
			sentence: coopSentence,
			expected: "the page must say that the site does not send Cross-Origin-Opener-Policy: the hosting sends no such header, so a page that opened this one keeps its handle because the site chose not to send it (issue #567, item 2)",
		},
		{
			name:     "the apex redirect is the site's own front",
			sentence: apexRedirectSentence,
			expected: "the downgrade-risk statement must say that the site's own front answers http://shift2eu.com with a plain-HTTP 308 that carries no HSTS, not the apex redirect's provider: the container holds both hostnames and answers the apex itself, and only the plain-HTTP 308 lacks HSTS (issue #567, item 3; issue #601)",
		},
		{
			name:     "the apex's HTTPS redirect carries HSTS",
			sentence: apexHSTSSentence,
			expected: "the downgrade-risk statement must say that https://shift2eu.com's 308 redirect to www.shift2eu.com carries HSTS for shift2eu.com alone, so a browser that has been to the apex over HTTPS is protected there too: the apex's HTTPS answer sends Strict-Transport-Security: max-age=31536000 without includeSubDomains (issue #601)",
		},
		{
			name:     "frame-ancestors is in the header",
			sentence: frameAncestorsSentence,
			expected: "the Technical note must say that every HTTPS response's Content-Security-Policy header carries frame-ancestors 'none', so a browser refuses to frame the site, and that the page script's guard travels with the bundle (issue #567, item 4)",
		},
		{
			name:     "the front and Scaleway's logs",
			sentence: logsSentence,
			expected: "the \"What the site cannot promise\" list must say, after the hosting-provider paragraph, that the front keeps no access log and passes no IP address and no cookie on, that Scaleway's platform, which ends the connection before the front, can log the IP address, the path and the country, and that Scaleway keeps those logs 1 day, the shortest it allows (issue #567, item 5; PRD #297 milestone 4)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if !strings.Contains(text, collapseSpace(tc.sentence)) {
				t.Errorf("the privacy page does not read %q: %s", tc.sentence, tc.expected)
			}
		})
	}
}

// TestPrivacyPageDropsTheOldClaims pins the other side of issues #567 and #601:
// the claims the page used to make are gone, so a rewrite that keeps one beside
// the corrected sentence cannot leave the page saying both that the site cannot
// send a header and that it does not, or that HSTS protects only a browser that
// has visited www.shift2eu.com over HTTPS.
func TestPrivacyPageDropsTheOldClaims(t *testing.T) {
	t.Parallel()

	text := theBundle(t).html(t, privacyPageName).body(t).textContent()

	for _, tc := range oldPrivacyClaims {
		t.Run(tc.claim, func(t *testing.T) {
			t.Parallel()

			if strings.Contains(collapseSpace(text), tc.claim) {
				t.Errorf("the privacy page still says %q, want it gone: %s", tc.claim, tc.reason)
			}
		})
	}
}

// TestPrivacyPageDropsTheLogRetentionDefault pins that the page no longer
// describes a retention it does not keep: it states the 1 day Scaleway keeps
// the logs, the shortest it allows, and neither the provider's default of 7
// days nor a step the maintainer would still have to take to shorten it. The
// page's source is what is read, so the stale words cannot survive in a
// sentence the bundle test's white-space collapse would match (PRD #297
// milestone 4).
func TestPrivacyPageDropsTheLogRetentionDefault(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile(filepath.Join(theRepositoryRoot(t), "site", "privacy.html"))
	if err != nil {
		t.Fatalf("read site/privacy.html: %v", err)
	}

	for _, stale := range []string{"7 days", "until that is done"} {
		if strings.Contains(string(source), stale) {
			t.Errorf("site/privacy.html still says %q, want it gone: the page states that Scaleway keeps the logs 1 day, the shortest it allows, and says nothing of a default it would shorten later (PRD #297 milestone 4)", stale)
		}
	}
}

// namedFile is one file of the site's bundle that a page's running text names,
// with the sentence the page names it in: the check reads that sentence, so the
// words of the page after it cannot satisfy the check.
type namedFile struct {
	name     string
	sentence string
}

// TestPagesThatListTheBundlesFilesNameTheScripts pins the wording PRD #828
// milestone 3 asks of the two pages that say what the site's bundle holds: each
// names the three inventory scripts where it lists the bundle's files, so a
// reader of the privacy statement and of the verification steps knows the
// scripts are part of the release the manifest covers, not an extra the host
// serves. The prose around the names is the pages' own; the check reads each
// script's name, which is what a reader looks for, and the maintainer's site
// review of PR #857 asks that the page marks it as code there, as it marks the
// commands of its own steps (issue #864): a file name in the running text is no
// prose either. The same holds of the rest of the bundle's files the verification
// page names as it sends a reader through the manifest, and of the archive the
// release publishes: a reader copies those names from the page too.
func TestPagesThatListTheBundlesFilesNameTheScripts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		page string
		// sentence is a key phrase of the paragraph that lists the bundle's files, which the check reads.
		sentence string
		// reason says why the page must name them.
		reason string
		// files are the bundle's other files the page's running text names, each with the sentence it names it in (issue #864).
		files []namedFile
	}{
		{
			name:     "the privacy page",
			page:     privacyPageName,
			sentence: "the three inventory scripts the inventory page offers for download",
			reason:   "the privacy statement says what the site's bundle is and what the live checks compare, so a visitor learns there that the downloadable scripts are part of the attested release",
		},
		{
			name:     "the verification page",
			page:     "verify.html",
			sentence: "the bundle holds the three inventory scripts the inventory page offers",
			reason:   "the verification steps send a reader through manifest.json file by file, so the page says the bundle holds the three scripts a visitor of the inventory page may have downloaded",
			files: []namedFile{
				{
					name:     "shift2eu-site_<version>.tar.gz",
					sentence: "download that release's site bundle",
				},
				{
					name:     "manifest.json",
					sentence: "Read manifest.json in the bundle",
				},
				{
					name:     "LICENSE",
					sentence: "Besides the pages, the stylesheet, the page scripts and the module",
				},
				{
					name:     "NOTICE",
					sentence: "Besides the pages, the stylesheet, the page scripts and the module",
				},
				{
					name:     "Arimo-OFL.txt",
					sentence: "Besides the pages, the stylesheet, the page scripts and the module",
				},
				{
					name:     "Cousine-OFL.txt",
					sentence: "Besides the pages, the stylesheet, the page scripts and the module",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := theBundle(t).html(t, tc.page)
			text := collapseSpace(doc.body(t).textContent())

			for _, script := range inventoryScripts {
				name := inventoryScriptBundleName(script)

				if !strings.Contains(text, name) {
					t.Errorf("%s does not name %s, want it to say the bundle holds the three inventory scripts (PRD #828 milestone 3): %s",
						tc.page, name, tc.reason)
				}
			}

			paragraph := paragraphHolding(t, doc, doc.body(t), tc.sentence)

			for _, script := range inventoryScripts {
				name := inventoryScriptBundleName(script)

				if !markedAsCode(doc, paragraph, name) {
					t.Errorf("%s names %s in its running text without marking it as code, want a <code> element holding it: the name is a file of the bundle, and a page sets a file name or a command apart from its prose (issue #864)",
						tc.page, name)
				}
			}

			for _, mono := range monoMarked(doc, paragraph) {
				t.Errorf("%s marks %q with <span class=\"mono\">, want <code>: the monospaced face alone leaves a file name reading as prose, and the maintainer's review of PR #857 asks for code (issue #864)",
					tc.page, collapseSpace(mono.textContent()))
			}

			for _, file := range tc.files {
				fileParagraph := paragraphHolding(t, doc, doc.body(t), file.sentence)

				if !markedAsCode(doc, fileParagraph, file.name) {
					t.Errorf("%s names %s in its running text without marking it as code, want a <code> element holding it: it is a file of the bundle, which a reader copies from the page as a visitor copies a command, and the maintainer's review of PR #857 asks for code (issue #864)",
						tc.page, file.name)
				}

				for _, mono := range monoMarked(doc, fileParagraph) {
					t.Errorf("%s marks %q with <span class=\"mono\">, want <code>: the monospaced face alone leaves a file name reading as prose, and the maintainer's review of PR #857 asks for code (issue #864)",
						tc.page, collapseSpace(mono.textContent()))
				}
			}
		})
	}
}
