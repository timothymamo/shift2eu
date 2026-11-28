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
// file, role and credentials endpoints, AWS_DATA_PATH's service models and its
// pager; gcloud's credential file override, account, token and auth hosts, login
// client, universe domain and interpreter; az's cloud definitions, managed
// identity endpoints and [extension] settings (AZURE_EXTENSION_*); the CA
// bundles, trust stores, pager and Python variables
// (path, home, user base, inspect, startup file) any of them may read, in one
// shared list; and, as defence in depth, the credentials the client libraries read
// in any program a line runs beside a CLI: GOOGLE_APPLICATION_CREDENTIALS and
// azure-identity's AZURE_CLIENT_ID, AZURE_CLIENT_SECRET,
// AZURE_CLIENT_CERTIFICATE_PATH, AZURE_TENANT_ID, AZURE_AUTHORITY_HOST,
// AZURE_FEDERATED_TOKEN_FILE, AZURE_USERNAME and AZURE_PASSWORD). It leaves open
// on purpose the proxy variables (gcloud's CLOUDSDK_PROXY_* too), whose traffic the
// denied CA trust keeps unreadable, the scoping variables CLOUDSDK_CORE_PROJECT and
// AZURE_SUBSCRIPTION_ID, the rest of az's AZURE_<SECTION>_<KEY> overrides
// ([core] output, [defaults] scope, [logging], and AZURE_STORAGE_*, which reach
// only data-plane commands the guide does not run), the variables that pick among AWS's own hosts
// (AWS_STS_REGIONAL_ENDPOINTS, AWS_USE_FIPS_ENDPOINT and others),
// AWS_ROLE_SESSION_NAME, a session's label, AZURE_CLIENT_CERTIFICATE_PASSWORD and
// AZURE_CLIENT_SEND_CERTIFICATE_CHAIN, which choose no principal without the
// denied certificate path, and PYTHONWARNINGS and PYTHONPLATLIBDIR, which load
// only code already on Python's path, which the denied PYTHONPATH, PYTHONHOME and
// PYTHONUSERBASE would have to move. Process-loader variables in general
// (LD_PRELOAD, DYLD_INSERT_LIBRARIES, BASH_ENV and the like) are outside the
// check, which reads the guide's cloud CLI lines. inventory_readonly_test.go
// names the reasons.
package site
