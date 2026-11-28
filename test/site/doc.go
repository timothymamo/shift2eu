// Package site holds the static checks of the site's bundle (PRD #297): the
// bundle ci/sitebuild assembles from site/, the pages it emits, and the rules
// the PRD's three trust layers put on them (the Content Security Policy,
// Subresource Integrity, the scripts per page, the module script's template,
// wasm_exec.js, the markers, the links, the contrast, the archive and its
// reproducibility, the banned-API scan of the page script, the glue's allow list
// and the names it calls, and the page script's catch clause, which shows one
// constant message).
//
// The checks are test files: they build the bundle with `go run ./ci/sitebuild`
// into temporary directories, never run make, never start a browser and never
// touch the network. This file is the package's only non-test file and
// imports nothing; the depguard rule test-docs-are-pure holds it.
// internal/jsscan, the page-script scan, is a helper only this tree imports.
//
// The package also holds the inventory guide's checks, the read-only one among
// them: every cloud CLI command docs/guide/inventory.md and the programs it ships
// tell a visitor to run must only read (issue #716, CLAUDE.md rule 1), so the
// package refuses a guide or a program that would have a visitor write to their
// own account. It refuses the flags and variables that point a CLI elsewhere,
// feed it input of the caller's choosing, turn its checks off or run it as
// credentials the visitor did not choose (issue #736: aws's keys, credentials
// file, role and credentials endpoints and AWS_DATA_PATH's service models,
// gcloud's credential file and account, az's AZURE_CLOUD_NAME), and leaves open
// on purpose the proxy variables, CLOUDSDK_CORE_PROJECT, AWS_STS_REGIONAL_ENDPOINTS
// and AWS_ROLE_SESSION_NAME, which change no credential and no endpoint a read
// trusts; inventory_readonly_test.go names the reasons.
package site
