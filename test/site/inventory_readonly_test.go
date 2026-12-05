package site_test

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/cloudreadonly"
)

// This file holds the guide-wide read-only check of the inventory guide (issue
// #716): every `aws`, `az` and `gcloud` command the guide tells a visitor to run
// must only read. CLAUDE.md rule 1 forbids writing to a cloud, and the guide's
// commands run against the visitor's own account with the visitor's own
// credentials, so a `create`, `delete` or `set` no check catches would be a write
// this project tells its readers to make.
//
// One mechanism decides it, and it trusts no Markdown and no shell reading: a field
// scan of every line of the guide and of every program it ships. The scan joins the
// lines a trailing `\` continues, splits every other line into fields on white
// space and shell punctuation, takes each field's last path element, and holds every
// field that is one of the three names to account. A name is either a bare mention
// (the next field is one of guideBareMentions' words), or it starts a field sequence
// that is a read: one of the exact command paths cloudCLIs lists for the CLI, with
// no denied flag, and `az rest` as one GET of the management endpoint. Every other
// field sequence fails the check, wherever it sits: in a shell fence, in a ```text
// or ```json sample, in prose, in a heading, in a blockquote, in an indented block,
// in an HTML block, in a code span over two lines, or in a heredoc body.
//
// A line that ends at its last field takes the next line's fields, whether or not
// the words so far read: the words after a command path are its positional
// arguments, so prose appended to a read changes nothing, while a denied flag or a
// second method the text wraps onto that line is read in the sequence it belongs to.
// A command the text wraps — after the CLI's name in a code span, a prose line, a
// fence body or a heredoc body, or in the middle of a program's comment table — is
// thus read whole. The one line that continues nothing is the next command's: a
// continuation whose first field, as its own line's scan sees it, names a CLI starts
// that CLI's own sequence, so the
// `az rest` reads the text gives a line each are reads of their own, not one
// invocation with two methods. The guard is the line's last character: the guide's
// JSON writes `"source": "aws",`, whose comma ends the mention, not the
// `"resources"` array that follows it, while a name that ends its line does take the
// next line's fields.
//
// A line break is a line break: `\r\n` and a lone `\r` alike, as CommonMark reads
// them, so a command the text wraps with either arrives as the two lines it is,
// rather than as two words run into one.
//
// An invocation's command path is held to the exact list of read commands its CLI
// has in cloudCLIs, not to a verb: a new command is a deliberate edit of that list.
// The words after the command path are the command's positional arguments, so
// `gcloud compute instances delete list` reads nothing and fails, and a read that
// returns a secret (`aws secretsmanager get-secret-value`) is no read the guide may
// run. A flag that points the CLI elsewhere, feeds it input of the caller's
// choosing or turns its checks off (`--endpoint-url`, `--no-verify-ssl`,
// `--ca-bundle`, `--cli-input-json`, `--impersonate-service-account`,
// `--flags-file`) fails even on a path that reads, and so does the flag's prefix,
// which the CLIs' parsers complete (`--endpoint`, `--impersonate`). A denied flag
// and a shell variable the CLIs read in its place (`AWS_ENDPOINT_URL`,
// `AWS_CA_BUNDLE`, `AWS_CONFIG_FILE`, `AZURE_CONFIG_DIR`, `CLOUDSDK_CONFIG`,
// `CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT`, `REQUESTS_CA_BUNDLE`, ...) fail
// wherever they stand: on the read's own line, on a line of their own (the guide's
// `export AWS_REGION=...` idiom), or on a line the argument before them wraps onto.
// A variable spells no flag, and several of them stand in for a setting a config
// file holds rather than for a flag (`the auth/disable_ssl_validation property`), so
// cloudCLIs says what each one stands in for and the refusal names that. The
// text-wide rule runs once per line, before any field sequence is read, so a line is
// reported once; it refuses a denied flag's truncation as the sequence does, and
// leaves the report to a sequence on the line that refuses it, so the message names
// the command. Where no sequence on the line refuses it — the line's only sequence
// is another CLI's read, as in `gcloud compute instances list --endpoint
// https://example.com` — the text-wide refusal stands and names the first CLI whose
// denied flag the field truncates (aws), and that read is still counted as
// accepted: the line fails closed, as it does for a flag's full name. `az rest`
// reads only as one GET of the management endpoint, with no resource, headers or
// body, and with its method flag spelt out.
//
// A single quote is no field separator, so a denied flag or an `az rest` flag that
// an invocation quotes arrives with the quote on it, at its ends or inside it
// (`-'u'https`, `--me'thod'`, `--end'point-url'`). Bash removes a single quote
// wherever it stands in a word, so the check removes every one before it reads a
// word, and reads and reports the words bash hands the CLI.
//
// A global flag before the command path (`aws --output json ec2 describe-instances`)
// is no read on purpose: the command path is the words up to the first flag, so the
// check fails closed rather than parse a path past a flag a future denied one could
// hide behind.
//
// Residuals, the escapes this check knowingly leaves, named here in one place:
//
//   - A name the field scan never sees as one field: `a""ws`, `\a\w\s` and
//     `$'\x61ws'` spell a CLI's name in bytes no field equals.
//   - A command run by something the guide does not ship: a downloaded script, an
//     alias an earlier command defined, a `make` target whose recipe lives in a
//     Makefile. The check reads the guide's text and its programs.
//   - A CLI's name a variable holds: `cli=aws` on one line and `"$cli" ec2
//     create-tags` on the next names no field the scan sees as a CLI. The same line
//     is caught, since the assignment's value is a field of it.
//   - An `az rest` that gives no address: the guide's prose names `az rest
//     --method get --url` with no value, so a `--url` whose next word is no address
//     (it starts with no scheme, and holds no `.` or `/`) and is followed by more
//     words counts as no address given, and the one method, get, is what decides.
//     The scan splits on `$`, so `--url $X` and `-u$X` followed by more words reach
//     the check as `--url X` and `-u X` and give no address either. A value-less URL
//     flag never clears an address the sequence has already read.
//   - A field separator inside a quoted `az rest` address: bash keeps `=`, `,` and
//     `"` literal inside single quotes, while the scan splits on them, so in
//     `--url 'https://management.azure.com=@example.com/x'` (also with `,@` or
//     `"@`) the address the check reads is the management host's and the one az
//     calls is example.com's. It is a GET only, from a deliberate disguise.
//   - A URL flag after a pipe: an `az rest` sequence runs to the end of its logical
//     line, pipes included, so the last URL flag with a value on the line gives the
//     address: `az rest --method get --url https://example.com/x | grep -u
//     https://management.azure.com/y` is accepted. It is a GET only, and contrived.
//   - A flag inside a parameter expansion's default: `${M:--mput}`,
//     `${U:--uhttps://example.com/x}` and `${H:---headers} a=b` reach the check as
//     the fields `M:--mput`, `U:--uhttps:` and `H:---headers`, which name no flag.
//     It is a deliberately disguised spelling, like `a""ws`, not a shape a mistake
//     takes, so the check leaves it.
//   - A second `az rest --method` written after the closing quote of an argument
//     that spans physical lines without a trailing `\`: the scan reads each logical
//     line, so the method belongs to no `az rest` sequence and a write it changes is
//     not seen. A denied flag or variable there is refused text-wide, and a flag on
//     the read's own line is refused by the sequence.
//   - The denied flags and variables are a deny list: the check refuses the flags
//     and variables cloudCLIs names, which are the ones that point a CLI elsewhere,
//     feed it input of the caller's choosing or turn its checks off. A flag or
//     variable the CLIs add, or one this list misses, is refused only once it is
//     listed. Besides those, it denies the variables that name the credentials a
//     read runs as (aws's keys, session token and its legacy alias, credentials
//     file, role, web identity token and credentials endpoints; gcloud's
//     credential file override, account, authorization token file, token and auth
//     hosts and login client; az's managed identity endpoints and secrets), the
//     variables that pick the endpoints every read addresses (az's
//     AZURE_CLOUD_NAME and ARM_CLOUD_METADATA_URL, gcloud's universe domain), the
//     CA trust a read checks its answer against (CURL_CA_BUNDLE, SSL_CERT_FILE,
//     SSL_CERT_DIR), the programs and code a line runs without showing them
//     (AWS_PAGER, PAGER, CLOUDSDK_PYTHON, PYTHONPATH, PYTHONHOME, PYTHONUSERBASE,
//     PYTHONINSPECT, PYTHONSTARTUP), aws's AWS_DATA_PATH, whose service models can
//     rename an operation, and, as defence in depth, the credentials the client
//     libraries read in any program a line runs beside a CLI:
//     GOOGLE_APPLICATION_CREDENTIALS, the Google client libraries' application
//     default credentials file, and azure-identity's AZURE_AUTHORITY_HOST,
//     AZURE_CLIENT_ID, AZURE_CLIENT_SECRET, AZURE_CLIENT_CERTIFICATE_PATH,
//     AZURE_FEDERATED_TOKEN_FILE, AZURE_TENANT_ID, AZURE_USERNAME and
//     AZURE_PASSWORD (issue #736). The variables any of the CLIs may read are in
//     deniedEverywhere, the rest in their CLI's cloudCLIs entry.
//   - Left open on purpose, AZURE_CLIENT_CERTIFICATE_PASSWORD and
//     AZURE_CLIENT_SEND_CERTIFICATE_CHAIN: they unlock and present a certificate,
//     and choose no principal without the denied AZURE_CLIENT_CERTIFICATE_PATH.
//   - Process-loader variables in general (LD_PRELOAD, DYLD_INSERT_LIBRARIES,
//     BASH_ENV and the like) are outside this check, which reads the guide's cloud
//     CLI lines, not how a shell or the dynamic loader starts a program.
//   - Left open on purpose, PYTHONWARNINGS (a warning filter's category imports a
//     module) and PYTHONPLATLIBDIR: they load only code already on Python's path,
//     which PYTHONPATH, PYTHONHOME and PYTHONUSERBASE, all denied, would have to
//     move.
//   - Left open on purpose, the proxies: HTTPS_PROXY and HTTP_PROXY, and gcloud's
//     CLOUDSDK_PROXY_* (proxy/address, proxy/type). A proxy cannot turn a read
//     into a write, the guide's visitors run behind corporate proxies, and the CA
//     trust a proxy would need to read the traffic is denied (REQUESTS_CA_BUNDLE,
//     CURL_CA_BUNDLE, AWS_CA_BUNDLE, SSL_CERT_FILE, SSL_CERT_DIR and gcloud's
//     custom CA file).
//   - Left open on purpose, CLOUDSDK_CORE_PROJECT and az's AZURE_SUBSCRIPTION_ID:
//     each scopes a read as AWS_REGION does and changes no credential or endpoint.
//   - Left open on purpose, the rest of az's AZURE_<SECTION>_<KEY> config
//     overrides. Those that change an endpoint, credentials or code are denied by
//     name (AZURE_CLOUD_NAME, AZURE_EXTENSION_*, AZURE_CONFIG_DIR,
//     AZURE_CLI_DISABLE_CONNECTION_VERIFICATION); [core] output and behaviour,
//     [defaults] group and location (scope, as AZURE_SUBSCRIPTION_ID) and
//     [logging] change no read, and AZURE_STORAGE_* reach only the data-plane
//     `az storage` commands, which the guide does not run (it runs
//     `az storage account ...`).
//   - Left open on purpose, the variables that pick among AWS's own hosts:
//     AWS_STS_REGIONAL_ENDPOINTS, AWS_USE_FIPS_ENDPOINT, AWS_USE_DUALSTACK_ENDPOINT,
//     AWS_S3_US_EAST_1_REGIONAL_ENDPOINT, AWS_ACCOUNT_ID and
//     AWS_ACCOUNT_ID_ENDPOINT_MODE; AWS_IGNORE_CONFIGURED_ENDPOINT_URLS only turns
//     custom endpoints off.
//   - Left open on purpose, AWS_ROLE_SESSION_NAME: it labels an assumed role's
//     session and names no principal of its own.
//   - A redirect target: `> "$out/x.json"` holds no CLI's name, and a target that
//     named one is read as a field like any other, not as the file shell writes.
//   - CommonMark's indentation and info strings, read by the fence label guard: a
//     fence opens with at most three spaces of indent and, when it is a backtick
//     fence, with no backtick in its info string. The scan reads every line of every
//     fence whatever its label, so the guard only makes a new language deliberate.
//   - The bare mentions are the words today's text uses after a name: a guide that
//     writes the CLI and then prose fails the check until its word is listed, which
//     is the point — an unlisted word could be a command's first word.
//
// The check is a function over text rather than over the file, so
// TestReadOnlyCheckFlagsPlantedWrites can plant a write into a copy of the guide
// in memory and see the check report it: a check that never bites would pass the
// guide today and catch nothing tomorrow.

// inventoryGuidePath is the guide this file's checks read, relative to the
// repository root.
const inventoryGuidePath = "docs/guide/inventory.md"

// azREST is `az rest`, the one command whose read depends on flags.
const azREST = "rest"

// methodFlag is the long form of `az rest`'s HTTP method flag.
const methodFlag = "--method"

// azManagementAPI is the host an `az rest` read addresses the Azure Resource
// Manager API through: every address the guide gives begins with it, and the ones
// that carry a resource id continue with a `$` substitution.
const azManagementAPI = "https://management.azure.com"

// cloudCLIs are the three cloud CLIs the guide tells a visitor to run, each with
// the exact command paths its invocations may name, the flags and variables no read
// may use, and the command reference those paths come from, the source of every
// read command the list holds (issue #716's review: a verb rule let a write whose
// last word was a read verb through).
var cloudCLIs = []cloudCLI{{
	name: "aws",
	// AWS CLI version 2's command reference, service by service: the guide reads
	// only with the operations listed here, so `aws ec2 describe-instances` is a
	// read and `aws ec2 create-tags` is not, and neither is a read of a secret
	// (`secretsmanager get-secret-value`, `ecr get-login-password`).
	reference:    "https://awscli.amazonaws.com/v2/documentation/api/latest/reference/index.html",
	readCommands: cloudreadonly.Commands("aws"),
	// --endpoint-url sends the request to a host of the caller's choosing,
	// --no-verify-ssl and --ca-bundle turn off the check that the answer comes from
	// AWS, and --cli-input-json and --cli-input-yaml read the call's parameters from
	// a file: a read that passes any of them reads something else's account. The
	// variables are what the CLI reads in their place, AWS_CONFIG_FILE's being the
	// endpoint_url and ca_bundle settings of the config file it names and its
	// credential settings too (role_arn and source_profile, credential_process,
	// which runs a command, the sso_* settings and web_identity_token_file). --profile
	// runs another named profile, as gcloud's --configuration runs another
	// configuration (issue #728): a profile can carry an endpoint_url, a ca_bundle
	// and other settings that point the CLI elsewhere. The CLI reads AWS_PROFILE
	// and AWS_DEFAULT_PROFILE (v1 documents it, v2 keeps it for compatibility) in
	// the flag's place, and the prefix match does not make one cover the other.
	// The inventory guide names neither the flag nor either variable (docker.md's
	// `-e AWS_PROFILE` is outside this check, which reads only the inventory
	// guide), and the visitor's own default profile is nothing a check of the
	// guide's text can see. The other variables have no flag (issue #736): the
	// keys, the session token and its legacy alias AWS_SECURITY_TOKEN, the
	// credentials file, the web identity token file and the role it assumes, and
	// the container and instance metadata endpoints the CLI fetches keys from,
	// name credentials the visitor did not choose, so the reads run as another
	// principal, in another account; AWS_DATA_PATH loads service models from a
	// folder the line names, and a model can rename an operation, so a read path
	// can make a call it does not show. AWS_PAGER names the program the CLI pipes
	// its output through, a program the line does not show; PAGER, which the CLI
	// reads where AWS_PAGER is unset, is in deniedEverywhere. The prefix
	// match covers AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE and
	// AWS_EC2_METADATA_SERVICE_ENDPOINT_MODE.
	deniedFlags: []string{"--ca-bundle", "--cli-input-json", "--cli-input-yaml", "--endpoint-url", "--no-verify-ssl", "--profile"},
	deniedEnv: []deniedEnv{
		{variable: "AWS_ACCESS_KEY_ID", standsFor: "the aws_access_key_id setting of the credentials file"},
		{variable: "AWS_CA_BUNDLE", standsFor: "the --ca-bundle flag"},
		{variable: "AWS_CONFIG_FILE", standsFor: "the endpoint_url, ca_bundle and credential settings (role_arn and source_profile, credential_process, which runs a command, sso_* and web_identity_token_file) of the config file it names"},
		{variable: "AWS_CONTAINER_AUTHORIZATION_TOKEN", standsFor: "the authorization the container credentials endpoint hands keys out on"},
		{variable: "AWS_CONTAINER_CREDENTIALS_FULL_URI", standsFor: "the container credentials endpoint the CLI fetches its keys from"},
		{variable: "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", standsFor: "the path of the container credentials endpoint the CLI fetches its keys from"},
		{variable: "AWS_DATA_PATH", standsFor: "the service models the CLI loads, which name every operation it calls"},
		{variable: "AWS_DEFAULT_PROFILE", standsFor: "the --profile flag"},
		{variable: "AWS_EC2_METADATA_SERVICE_ENDPOINT", standsFor: "the instance metadata endpoint the CLI fetches its role's keys from"},
		{variable: "AWS_ENDPOINT_URL", standsFor: "the --endpoint-url flag"},
		{variable: "AWS_PAGER", standsFor: "the cli_pager setting of a profile, the program the CLI pipes its output through"},
		{variable: "AWS_PROFILE", standsFor: "the --profile flag"},
		{variable: "AWS_ROLE_ARN", standsFor: "the role_arn the CLI assumes with the web identity token file"},
		{variable: "AWS_SECRET_ACCESS_KEY", standsFor: "the aws_secret_access_key setting of the credentials file"},
		{variable: "AWS_SECURITY_TOKEN", standsFor: "the aws_session_token setting of the credentials file, in its legacy spelling"},
		{variable: "AWS_SESSION_TOKEN", standsFor: "the aws_session_token setting of the credentials file"},
		{variable: "AWS_SHARED_CREDENTIALS_FILE", standsFor: "the keys of the credentials file it names"},
		{variable: "AWS_WEB_IDENTITY_TOKEN_FILE", standsFor: "the web_identity_token_file setting of a profile, the token the CLI assumes its role with"},
	},
}, {
	name: "az",
	// The Azure CLI's reference index: `az rest` reads only with one GET method on
	// the management endpoint, and no command that returns an account's keys or a
	// vault's secret is a read (`storage account keys list`, `keyvault secret
	// show`).
	reference:    "https://learn.microsoft.com/en-us/cli/azure/reference-index",
	readCommands: cloudreadonly.Commands("az"),
	// `az rest --resource` addresses Microsoft Graph with the visitor's
	// management token, and --headers and --body carry a request of the caller's
	// choosing: no read passes any of them. --body's short alias -b is refused
	// in azRestReads, in an az rest sequence only, since -b is a common short flag
	// of other commands. The sequence runs to the end of its logical line, pipes
	// included, so a `| jq -b .a`, a run-on `-u…` or a run-on `-m…` after an
	// az rest is refused as an az rest flag: the check fails closed there. The
	// variables make the CLI skip TLS
	// verification and trust another CA bundle where it has no flag to, and
	// AZURE_CONFIG_DIR's config directory holds the cloud's endpoints and the
	// caller's cached login. AZURE_CLOUD_NAME picks the cloud, and with it the
	// endpoint set every read addresses, the management host included (issue
	// #736); ARM_CLOUD_METADATA_URL, which azure-cli's core/cloud.py reads, is the
	// address the CLI loads its cloud definitions, and so those endpoints, from.
	// requests reads CURL_CA_BUNDLE where REQUESTS_CA_BUNDLE is unset: the same CA
	// bundle. IDENTITY_ENDPOINT and IDENTITY_HEADER, and their older spellings
	// MSI_ENDPOINT and MSI_SECRET, are the managed identity endpoint the CLI
	// fetches its tokens from and the secret it presents there, so the reads run as
	// that endpoint's principal. The AZURE_AUTHORITY_HOST, AZURE_CLIENT_ID,
	// AZURE_CLIENT_SECRET, AZURE_CLIENT_CERTIFICATE_PATH,
	// AZURE_FEDERATED_TOKEN_FILE, AZURE_TENANT_ID, AZURE_USERNAME and
	// AZURE_PASSWORD set is denied as defence in depth, with
	// GOOGLE_APPLICATION_CREDENTIALS's reasoning: az's own login does not read
	// it, but azure-identity's EnvironmentCredential does, and so any program a
	// line runs beside az. AZURE_CLIENT_CERTIFICATE_PASSWORD and
	// AZURE_CLIENT_SEND_CERTIFICATE_CHAIN stay open: they choose no principal
	// without the denied certificate path. The prefix match never makes
	// AZURE_CLI_* cover the AZURE_CLIENT_ names, since a denied name matches only
	// in full or followed by an underscore. AZURE_SUBSCRIPTION_ID stays open: it
	// scopes a read as CLOUDSDK_CORE_PROJECT does. AZURE_EXTENSION, by the prefix
	// match every AZURE_EXTENSION_<KEY>, is az's whole [extension] section: the
	// folders it loads extensions from (dir, dev_sources), the index it installs
	// them from (index_url) and whether it installs and runs a missing one on use
	// (use_dynamic_install, run_after_dynamic_install). The guide runs `az graph
	// query`, an extension, so a line that sets one makes az fetch or run code the
	// line chose before the read runs (issue #736's review). The rest of az's
	// AZURE_<SECTION>_<KEY> overrides stay open: those that change an endpoint,
	// credentials or code are denied by name, and [core] output and behaviour,
	// [defaults] group and location (scope, as AZURE_SUBSCRIPTION_ID) and
	// [logging] change no read; AZURE_STORAGE_* reach only the data-plane
	// `az storage` commands, which the guide does not run. The variables any of the CLIs
	// may read, the Python and OpenSSL ones, are in deniedEverywhere.
	deniedFlags: []string{"--body", "--headers", "--resource"},
	deniedEnv: []deniedEnv{
		{variable: "ARM_CLOUD_METADATA_URL", standsFor: "the cloud definitions the CLI loads, and with them the endpoints every read addresses"},
		{variable: "AZURE_AUTHORITY_HOST", standsFor: "the login host azure-identity, in any program a line runs beside az, fetches its tokens from"},
		{variable: "AZURE_CLIENT_CERTIFICATE_PATH", standsFor: "the certificate azure-identity, in any program a line runs beside az, signs in with"},
		{variable: "AZURE_CLIENT_ID", standsFor: "the application azure-identity, in any program a line runs beside az, signs in as"},
		{variable: "AZURE_CLIENT_SECRET", standsFor: "the secret azure-identity, in any program a line runs beside az, signs in with"},
		{variable: "AZURE_CLI_DISABLE_CONNECTION_VERIFICATION", standsFor: "the connection verification the CLI otherwise makes"},
		{variable: "AZURE_CLOUD_NAME", standsFor: "the active cloud, whose endpoints every read addresses"},
		{variable: "AZURE_CONFIG_DIR", standsFor: "the endpoints and cached login of the config directory it names"},
		{variable: "AZURE_EXTENSION", standsFor: "the [extension] settings: the folders az loads extensions from, the index it installs them from and whether it installs and runs them on use"},
		{variable: "AZURE_FEDERATED_TOKEN_FILE", standsFor: "the federated token azure-identity, in any program a line runs beside az, signs in with"},
		{variable: "AZURE_PASSWORD", standsFor: "the password azure-identity, in any program a line runs beside az, signs in with"},
		{variable: "AZURE_TENANT_ID", standsFor: "the tenant azure-identity, in any program a line runs beside az, signs in to"},
		{variable: "AZURE_USERNAME", standsFor: "the user azure-identity, in any program a line runs beside az, signs in as"},
		{variable: "CURL_CA_BUNDLE", standsFor: "the CA bundle the CLI otherwise trusts, where REQUESTS_CA_BUNDLE is unset"},
		{variable: "IDENTITY_ENDPOINT", standsFor: "the managed identity endpoint the CLI fetches its tokens from"},
		{variable: "IDENTITY_HEADER", standsFor: "the secret the CLI presents to the managed identity endpoint for its tokens"},
		{variable: "MSI_ENDPOINT", standsFor: "the managed identity endpoint the CLI fetches its tokens from, in its older spelling"},
		{variable: "MSI_SECRET", standsFor: "the secret the CLI presents to the managed identity endpoint for its tokens, in its older spelling"},
		{variable: "REQUESTS_CA_BUNDLE", standsFor: "the CA bundle the CLI otherwise trusts"},
	},
}, {
	name: "gcloud",
	// The gcloud reference: every command the guide runs is a `list`, and
	// `asset search-all-resources` is its Cloud Asset Inventory read.
	reference:    "https://cloud.google.com/sdk/gcloud/reference",
	readCommands: cloudreadonly.Commands("gcloud"),
	// --impersonate-service-account makes the call as a service account the
	// visitor may not own a read of, --flags-file reads the flags from a file the
	// check does not read, --access-token-file takes the token from a file, and
	// --configuration runs another named configuration's credentials. Some of the
	// variables stand in for those flags; the rest stand in for properties gcloud
	// sets in a configuration's config file — one override per service, a CA bundle
	// and TLS verification turned off — and CLOUDSDK_CONFIG names a directory of
	// such configurations. The credentials gcloud runs as are such properties too
	// (issue #736): auth/credential_file_override, the one that makes gcloud use a
	// key file, holds keys the visitor did not choose, core/account picks another
	// of gcloud's cached logins, and auth/authorization_token_file names a file of
	// tokens the reads run with. core/universe_domain is the domain every API host
	// is built from, auth/token_host and auth/auth_host are where gcloud sends its
	// refresh token and its login, and auth/client_id and auth/client_secret are
	// the OAuth client of that login: each one decides whose answer a read trusts.
	// CLOUDSDK_PYTHON is the interpreter gcloud runs, a program the line names;
	// the prefix match covers CLOUDSDK_PYTHON_ARGS and
	// CLOUDSDK_PYTHON_SITEPACKAGES. GOOGLE_APPLICATION_CREDENTIALS is denied as
	// defence in depth: gcloud's own commands do not run as application default
	// credentials, but the Google client libraries, and so any program a line
	// runs beside gcloud, read the file it names.
	deniedFlags: []string{"--access-token-file", "--configuration", "--flags-file", "--impersonate-service-account"},
	deniedEnv: []deniedEnv{
		{variable: "CLOUDSDK_ACTIVE_CONFIG_NAME", standsFor: "the --configuration flag"},
		{variable: "CLOUDSDK_API_ENDPOINT_OVERRIDES", standsFor: "the api_endpoint_overrides/* property"},
		{variable: "CLOUDSDK_AUTH_ACCESS_TOKEN_FILE", standsFor: "the --access-token-file flag"},
		{variable: "CLOUDSDK_AUTH_AUTHORIZATION_TOKEN_FILE", standsFor: "the auth/authorization_token_file property"},
		{variable: "CLOUDSDK_AUTH_AUTH_HOST", standsFor: "the auth/auth_host property"},
		{variable: "CLOUDSDK_AUTH_CLIENT_ID", standsFor: "the auth/client_id property"},
		{variable: "CLOUDSDK_AUTH_CLIENT_SECRET", standsFor: "the auth/client_secret property"},
		{variable: "CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE", standsFor: "the auth/credential_file_override property"},
		{variable: "CLOUDSDK_AUTH_DISABLE_SSL_VALIDATION", standsFor: "the auth/disable_ssl_validation property"},
		{variable: "CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT", standsFor: "the --impersonate-service-account flag"},
		{variable: "CLOUDSDK_AUTH_TOKEN_HOST", standsFor: "the auth/token_host property"},
		{variable: "CLOUDSDK_CONFIG", standsFor: "the api_endpoint_overrides/*, auth/disable_ssl_validation and core/custom_ca_certs_file properties of the configurations it holds"},
		{variable: "CLOUDSDK_CORE_ACCOUNT", standsFor: "the core/account property"},
		{variable: "CLOUDSDK_CORE_CUSTOM_CA_CERTS_FILE", standsFor: "the core/custom_ca_certs_file property"},
		{variable: "CLOUDSDK_CORE_UNIVERSE_DOMAIN", standsFor: "the core/universe_domain property"},
		{variable: "CLOUDSDK_PYTHON", standsFor: "the Python interpreter gcloud runs on"},
		{variable: "GOOGLE_APPLICATION_CREDENTIALS", standsFor: "the application default credentials file the Google client libraries, and so any program a line runs beside gcloud, read"},
	},
}}

// deniedEverywhere are the variables no one CLI owns: the cloud CLIs may each read
// them, and the matcher refuses a denied variable on every line whatever the CLI,
// so they stand in one list whose refusal names no single CLI. az and gcloud run on
// Python: PYTHONPATH, PYTHONHOME and PYTHONUSERBASE (whose site-packages' .pth
// files run at start-up) load code of the line's choosing before the read, and
// PYTHONINSPECT makes the run interactive, the one session where Python runs
// PYTHONSTARTUP. No CLI here reads PYTHONSTARTUP on its own; it is denied
// fail-closed, as the check cannot see from the text whether a session is
// interactive. SSL_CERT_FILE and SSL_CERT_DIR are OpenSSL's default CA trust
// store, and PAGER is the program aws, where AWS_PAGER and cli_pager are unset,
// pipes its output through. Each one's standsFor says what it sets; the prefix
// match holds here as in cloudCLIs.
var deniedEverywhere = []deniedEnv{
	{variable: "PAGER", standsFor: "the program a CLI pipes its output through when it names none of its own"},
	{variable: "PYTHONHOME", standsFor: "the standard library of the Python a CLI runs on, which loads before the read"},
	{variable: "PYTHONINSPECT", standsFor: "an interactive session after the Python a CLI runs on, the one session where Python runs PYTHONSTARTUP"},
	{variable: "PYTHONPATH", standsFor: "the module search path of the Python a CLI runs on, whose code loads before the read"},
	{variable: "PYTHONSTARTUP", standsFor: "the file Python runs at the start of an interactive session, denied fail-closed"},
	{variable: "PYTHONUSERBASE", standsFor: "the user site-packages of the Python a CLI runs on, whose .pth files run before the read"},
	{variable: "SSL_CERT_DIR", standsFor: "the directory of OpenSSL's default CA trust store"},
	{variable: "SSL_CERT_FILE", standsFor: "the file of OpenSSL's default CA trust store"},
}

// cloudCLI is one of the cloud CLIs the guide runs.
type cloudCLI struct {
	// name is the program's name: the word an invocation starts with, or its last
	// path element.
	name string
	// reference is the CLI's command reference, the source of readCommands.
	reference string
	// readCommands are the exact command paths the guide may run, each of them a
	// read: a path that starts with one of them reads, and one that starts with
	// none is no read.
	readCommands []string
	// deniedFlags are the flags no invocation of the CLI may pass, whatever its
	// command path: a read that points the CLI elsewhere, feeds it input of the
	// caller's choosing or turns its checks off is no read the guide may run. A
	// flag's prefix is one of them too, since the CLI's parser completes it.
	deniedFlags []string
	// deniedEnv are the environment variables the CLI reads in a denied flag's
	// place: a field that sets one, anywhere in the text, is no read either.
	deniedEnv []deniedEnv
}

// deniedEnv is an environment variable that does what a denied flag or setting
// does: the CLI reads it in that flag's or setting's place.
type deniedEnv struct {
	// variable is the variable's name; one of its per-service spellings, such as
	// AWS_ENDPOINT_URL_S3, starts with it and an underscore.
	variable string
	// standsFor is what the variable stands in for, as the CLI's own documentation
	// names it: a flag (`the --endpoint-url flag`) or, where the CLI has no flag of
	// its own, the property or setting a config file holds (`the
	// auth/disable_ssl_validation property`), so the refusal calls nothing a flag
	// the CLI has none of.
	standsFor string
}

// names reports whether a field's name is the variable or one of its per-service
// spellings: the name in full, or the name and an underscore before more.
func (d deniedEnv) names(name string) bool {
	return name == d.variable || strings.HasPrefix(name, d.variable+"_")
}

// cloudCLIByName returns the CLI the name stands for, and whether there is one. It
// is the only lookup: the failure messages run outside a test, and no caller can
// fail a test for a name that is not there.
func cloudCLIByName(name string) (cloudCLI, bool) {
	for _, cli := range cloudCLIs {
		if cli.name == name {
			return cli, true
		}
	}

	return cloudCLI{}, false
}

// reads returns the command path a field sequence names, as the guide writes it,
// and whether the sequence is a read: the path must start with one of the CLI's read
// commands, no word may name a flag the CLI denies (every single quote in a word is
// removed, as bash removes it, since the field scan keeps it on the word), and `az
// rest`, the one command whose read depends on flags, must be one GET of the
// management endpoint. The path it returns holds the word that made the sequence no
// read, so the message says where the check stopped.
func (c cloudCLI) reads(words []string) (string, bool) {
	trimmed := unquotedWords(words)

	commandPath := subcommandPath(trimmed)
	held := strings.Join(commandPath, " ")

	for _, word := range trimmed {
		name := flagName(word)
		if c.denies(name) {
			return strings.TrimSpace(held + " " + name), false
		}
	}

	command, ok := c.readPrefix(commandPath)
	if !ok {
		return held, false
	}

	if command == azREST {
		return azRestReads(trimmed)
	}

	return held, true
}

// unquoted returns a word as bash hands it to a program, every single quote in it
// removed: `-'u'https`, `--me'thod'` and `--end'point-url'` are `-uhttps`,
// `--method` and `--endpoint-url`.
func unquoted(word string) string {
	return strings.ReplaceAll(word, "'", "")
}

// unquotedWords returns a new slice of the words, each one unquoted.
func unquotedWords(words []string) []string {
	out := make([]string, len(words))
	for i, word := range words {
		out[i] = unquoted(word)
	}

	return out
}

// denies reports whether a flag's name is one of the CLI's denied flags, in full or
// as a truncation of one that the CLI's parser completes: --endpoint for
// --endpoint-url, --head for --headers. Nothing shorter than the two dashes and a
// letter is a truncation.
func (c cloudCLI) denies(flag string) bool {
	for _, denied := range c.deniedFlags {
		if flag == denied {
			return true
		}

		if strings.HasPrefix(flag, "--") && len(flag) > 2 && strings.HasPrefix(denied, flag) {
			return true
		}
	}

	return false
}

// deniedToken returns the problem a line gets for the first field that names a
// denied flag or a denied variable of any CLI, whether there is one, and whether the
// flag is a truncation. A denied flag is held as the field sequence holds it (denies):
// in full, or as a truncation the CLI's parser completes (`--endpoint`), so the
// whole-text rule and the in-command one refuse the same flags. A field that names a
// flag or variable in full wins over an earlier truncation. A denied flag and a
// denied variable fail wherever they stand, on a line of their own or on the line an
// argument before them wraps onto, and no CLI need be named on the line: the CLIs
// read the variable and take the flag in every invocation. It runs once per logical
// line, before the field loop; a line it refuses in full is reported once and not
// read further, while scanText reports a truncation's problem only when no field
// sequence on the line refuses it, so a truncation a read's own line gives keeps the
// sequence's message, which names the command it stopped at. A truncation no
// sequence refuses, such as one on another CLI's read line, keeps this message,
// which names the first CLI whose denied flag it truncates rather than the
// command on the line, and the read it stands on is still counted as accepted:
// the line fails either way, as it does for a full name. The name a field
// gives ends at the first of the `:` and the `-`, `+` and `?` a parameter expansion
// puts after it, whether or not a word follows the operator: a variable's name holds
// none of them, so `${AWS_ENDPOINT_URL:-https://example.com}` reaches it as
// `AWS_ENDPOINT_URL:` and `${AZURE_CONFIG_DIR+set}` as `AZURE_CONFIG_DIR+`. Every
// single quote a shell text puts in a field is removed first, as bash removes it:
// `--end'point-url'` is --endpoint-url.
func deniedToken(file string, line logicalLine) (problem string, denied, truncated bool) {
	var truncation string

	for _, field := range lineFields(line.text) {
		word := unquoted(field)
		if word == "" {
			continue
		}

		flag := flagName(word)
		name, _, _ := strings.Cut(word, "=")

		if at := strings.IndexAny(name, ":-+?"); at >= 0 {
			name = name[:at]
		}

		for _, cli := range cloudCLIs {
			if slices.Contains(cli.deniedFlags, flag) {
				return deniedFlagRefusal(file, line.number, flag, line.text, cli), true, false
			}

			if truncation == "" && cli.denies(flag) {
				truncation = deniedFlagRefusal(file, line.number, flag, line.text, cli)
			}

			for _, denied := range cli.deniedEnv {
				if denied.names(name) {
					return environmentRefusal(file, line.number, name, denied.standsFor, line.text, cli), true, false
				}
			}
		}

		for _, denied := range deniedEverywhere {
			if denied.names(name) {
				return sharedEnvironmentRefusal(file, line.number, name, denied.standsFor, line.text), true, false
			}
		}
	}

	return truncation, truncation != "", truncation != ""
}

// azRestReads returns what an `az rest` sequence is held to, and whether it reads:
// exactly one method, get, and, when it gives an address, one on the management
// endpoint. An invocation that abbreviates the method flag — `-mpost`, `-m=post`,
// `--meth put` — is refused rather than read, since the check would otherwise take
// it for one with no method at all and let the write through. Every single quote in
// a word is removed, as bash removes it, since the field scan keeps it on the word:
// `-'m'put` is `-mput`. A shortened URL flag — `--u`, `--ur`, also with an inline
// value — is refused too, never completed to `--url` or `--uri`: `--ur` is also a
// prefix of az rest's `--url-parameters` and `--uri-parameters`, so what az's
// parser makes of it is nothing the check can rely on, and a write it hid would
// skip the management-endpoint rule. A short URL flag
// with its value run on — `-uhttps://example.com/x`, which argparse reads as `-u
// https://example.com/x` — is refused as the method flag's run-on forms are, on the
// management endpoint too. `-b`, az rest's short alias of the denied --body, is
// refused here, with a value of its own or run on (`-bx`), and not in az's denied
// flags, since -b is a common short flag of other commands that the text-wide rule
// would then refuse everywhere. A URL flag with no value — the last word, or one
// that prose follows — never clears an address the sequence has already read:
// `az rest --method get --url https://example.com/x | sort -u` holds the address
// to the management endpoint, whatever `sort -u` gives. A URL flag with a value
// replaces the address, as az's parser keeps the last one, so the address the
// endpoint check holds is the last URL flag's on the logical line, pipes included.
// The inline `=` branches are a
// defence for reads called on unsplit words: the scan splits `=` into a
// separator, so `--method=post` reaches it as `--method` and `post`.
func azRestReads(words []string) (string, bool) {
	var (
		methods []string
		address string
		urlFlag string
	)

	for i := 0; i < len(words); i++ {
		word := unquoted(words[i])
		name, value, inline := strings.Cut(word, "=")

		switch {
		case word == methodFlag || word == "-m":
			if i+1 < len(words) {
				i++

				methods = append(methods, words[i])
			}
		case strings.HasPrefix(word, methodFlag+"="):
			methods = append(methods, value)
		case name == "--url" || name == "--uri" || name == "-u":
			switch {
			case inline:
				address, urlFlag = value, name
			case i+1 == len(words):
				// No value at all: the guide's prose ends a code span at `--url`.
				// It gives no address, and clears none already read.
			case looksLikeAddress(words[i+1]) || i+2 == len(words):
				// The value is the next word: an address, or a word the check
				// cannot tell from prose that ends the sequence, which the
				// endpoint check then refuses unless it is the management
				// endpoint's.
				i++

				address, urlFlag = words[i], name
			default:
				// The next word is prose and the sequence goes on after it: the
				// guide's sentence continues after a code span that ended at
				// `--url`, and no address is given. A write that gives none is
				// held to its method alone; an address already read stays.
			}
		case isURLFlagAbbreviation(name):
			return azREST + " " + name, false
		case strings.HasPrefix(name, "-u"):
			// A short URL flag with its value run on: `-u` alone took the case
			// above. Reported by its name, as -b is: the word unless its value
			// holds `=`.
			return azREST + " " + name, false
		case strings.HasPrefix(name, "-b"):
			// az rest's short alias of the denied --body, alone or with its value
			// run on.
			return azREST + " " + name, false
		case word == "-" || word == "--":
			// A bare dash or dash dash, as a pipe after the az rest gives it
			// (`| jq -`, `| cat --`): a prefix of --method that
			// isMethodAbbreviation would take, so this branch comes first. It
			// stays refused, as the sequence runs to the end of its logical line
			// (fail closed), but is named for the word it is rather than as an
			// abbreviated method flag.
			return azREST + " sequence: bare '" + word + "'", false
		case isMethodAbbreviation(word):
			// A run-on short form, `-mpost` or an unsplit `-m=post`.
			return azREST + " " + word, false
		case isMethodAbbreviation(name):
			// A truncation of --method with its value inline: `--meth=put`.
			return azREST + " " + name, false
		}
	}

	oneGet := len(methods) == 1 && strings.EqualFold(methods[0], "get")
	addressReads := address == "" || addressesManagement(address)

	if oneGet && addressReads {
		return azREST + " --method " + methods[0], true
	}

	held := azREST

	if len(methods) > 0 && !oneGet {
		held += " --method " + strings.Join(methods, " ")
	}

	if !addressReads {
		held += " " + urlFlag + " " + address
	}

	return held, false
}

// looksLikeAddress reports whether a word can be the address `az rest --url` is
// given: a scheme, a `$` substitution or a path, rather than the prose the guide's
// sentence puts after a code span that ends at `--url`. The `$` check is a defence
// for reads called on unsplit words: the scan splits `$` into a separator, so it
// never passes a word that starts with one.
func looksLikeAddress(word string) bool {
	return strings.HasPrefix(word, "http://") || strings.HasPrefix(word, "https://") ||
		strings.HasPrefix(word, "$") || strings.HasPrefix(word, "/") ||
		strings.ContainsAny(word, "./")
}

// isURLFlagAbbreviation reports whether a flag's name is a proper prefix of `--url`
// or `--uri` longer than the two dashes: `--u` and `--ur`. The full names are no
// abbreviations.
func isURLFlagAbbreviation(name string) bool {
	if len(name) <= len("--") {
		return false
	}

	for _, full := range []string{"--url", "--uri"} {
		if name != full && strings.HasPrefix(full, name) {
			return true
		}
	}

	return false
}

// isMethodAbbreviation reports whether a word spells the method flag in a shape az
// accepts and this check would not read: a short flag with its value run on
// (`-mpost`, `-m=post`) or a truncation of `--method` (`--meth`), which az's own
// parser takes for the flag. `-m`, `--method` and `--method=<value>` are no
// abbreviations. The `-m=` shape is a defence for reads called on unsplit words:
// the scan splits `=` into a separator, so it reads `-m=post` as `-m` and `post`.
// A bare `-` or `--` is a prefix of `--method` too, so this is true for it, but it is
// no abbreviation az's parser completes: azRestReads takes it first, in a branch of
// its own that refuses it and names it as the bare dash it is (issue #728).
func isMethodAbbreviation(word string) bool {
	if word == "" || word == "-m" || strings.HasPrefix(word, methodFlag) {
		return false
	}

	// A short flag with its value run on, or a truncation az's parser completes.
	return strings.HasPrefix(word, "-m") || len(word) < len(methodFlag) && methodFlag[:len(word)] == word
}

// flagName returns the name of a word, the value it may carry left out:
// `--endpoint-url=https://example.com` names the flag --endpoint-url.
func flagName(word string) string {
	name, _, _ := strings.Cut(word, "=")

	return name
}

// addressesManagement reports whether an address is one of the management
// endpoint's: the host, then a path, a substitution, a query or nothing at all. A
// host whose name merely begins with the endpoint's —
// `https://management.azure.com.example.com/x` — is no address of it.
func addressesManagement(address string) bool {
	rest, ok := strings.CutPrefix(address, azManagementAPI)
	if !ok {
		return false
	}

	return rest == "" || strings.ContainsRune("/$?", rune(rest[0]))
}

// readPrefix returns the longest read command the invocation's command path starts
// with, and whether there is one. The words after that command are the command's
// positional arguments, so a command whose path holds no read command of the CLI
// — `gcloud compute instances delete list`, `az vm delete show` — starts with none
// and reads nothing, whatever its last word is.
func (c cloudCLI) readPrefix(commandPath []string) (string, bool) {
	longest := ""

	for _, command := range c.readCommands {
		prefix := strings.Fields(command)
		if len(prefix) > len(commandPath) || len(command) <= len(longest) {
			continue
		}

		if slices.Equal(commandPath[:len(prefix)], prefix) {
			longest = command
		}
	}

	return longest, longest != ""
}

// TestInventoryGuideCommandsAreReadOnly holds every `aws`, `az` and `gcloud`
// command of the inventory guide, and of the programs it ships, to its CLI's read
// commands (issue #716, CLAUDE.md rule 1). The floors below are what keeps the
// check from passing over a scan that found nothing: each CLI's commands are in the
// guide today, and a splitter that quietly lost them fails here.
func TestInventoryGuideCommandsAreReadOnly(t *testing.T) {
	t.Parallel()

	guide := scanText(inventoryGuidePath, string(readRepositoryFile(t, inventoryGuidePath)))
	for _, problem := range guide.problems {
		t.Error(problem)
	}

	programs := shippedPrograms(t)

	// The guide's text holds 36 aws, 21 az and 25 gcloud field sequences that read
	// today, and the programs' comments add 13 az (azure.jq's header table and its
	// prose) and 1 gcloud (gcp.jq's first paragraph); aws.jq's comments name the
	// operations without the CLI's name, so they add none. The floors are below those
	// counts, so the guide may lose a command without failing here, while a splitter
	// that broke fails at once.
	guideFloors := []struct {
		cli     string
		atLeast int
	}{
		{cli: "aws", atLeast: 33},
		{cli: "az", atLeast: 19},
		{cli: "gcloud", atLeast: 23},
	}

	for _, floor := range guideFloors {
		if guide.accepted[floor.cli] < floor.atLeast {
			t.Errorf("%s holds %d %s reads, want at least %d, so this check read something: the field scan reads every line of the guide, and a splitter that finds nothing would pass every check over an empty list",
				inventoryGuidePath, guide.accepted[floor.cli], floor.cli, floor.atLeast)
		}
	}

	// A floor per program: aws.jq's comments name no whole command (their table
	// says `ec2 describe-instances`, without the CLI's name), so its floor is 0,
	// while azure.jq's and gcp.jq's commands must not vanish unnoticed.
	programFloors := []struct {
		program string
		atLeast int
	}{
		{program: guideProgramsDirectory + "aws.jq", atLeast: 0},
		{program: guideProgramsDirectory + "azure.jq", atLeast: 11},
		{program: guideProgramsDirectory + "gcp.jq", atLeast: 1},
	}

	for _, floor := range programFloors {
		found := -1

		for _, program := range programs {
			if program.path == floor.program {
				found = totalReads(program.scan.accepted)
			}
		}

		if found < 0 {
			t.Errorf("the programs hold no %s, want it read here: a program the guide ships names commands too", floor.program)

			continue
		}

		if found < floor.atLeast {
			t.Errorf("%s holds %d reads, want at least %d: a program the guide ships names commands too, and a scan that stopped reading them would pass every check over an empty list",
				floor.program, found, floor.atLeast)
		}
	}

	// A floor per inventory script (PRD #828 decision 8): a script runs the
	// guide's collect commands and the calls of the guide's *The script's own
	// reads* table, so a scan that read it as no command at all must fail. The
	// AWS script runs the guide's 28 collect calls and its three own reads today,
	// the GCP script the guide's 25 and its two, and the Azure script the guide's
	// 17 and its own (the sign-in and the resource-graph extension check), and each
	// floor is below its script's count, so a command may move without failing here
	// while a splitter that broke fails at once.
	scriptFloors := []struct {
		script  string
		atLeast int
	}{
		{script: guideProgramsDirectory + "shift2eu-inventory-aws.sh", atLeast: 24},
		{script: guideProgramsDirectory + "shift2eu-inventory-gcp.sh", atLeast: 20},
		{script: guideProgramsDirectory + "shift2eu-inventory-azure.sh", atLeast: 14},
	}

	for _, floor := range scriptFloors {
		found := -1

		for _, program := range programs {
			if program.path == floor.script {
				found = totalReads(program.scan.accepted)
			}
		}

		if found < 0 {
			t.Errorf("the guide ships no %s, want it read here: `make inventory-scripts` writes it, and test/site's read-only scan reads the scripts it ships as it reads their jq programs", floor.script)

			continue
		}

		if found < floor.atLeast {
			t.Errorf("%s holds %d reads, want at least %d: a script runs the guide's collect commands and the guide's script-only reads, and a scan that stopped reading them would pass every check over an empty list",
				floor.script, found, floor.atLeast)
		}
	}
}

// totalReads returns how many read sequences a field scan accepted, all CLIs
// together: the count a program's floor holds.
func totalReads(accepted map[string]int) int {
	total := 0

	for _, found := range accepted {
		total += found
	}

	return total
}

// TestReadOnlyCheckFlagsPlantedWrites shows the check bites (issue #716): a write
// planted into a copy of the guide, in memory, is reported and the rest of the
// guide is not. Each case plants its command in a shape the text can take — a
// fence of a shell language, a ```text or ```json sample, an inline code span, a
// prose line, a blockquote, an indented block, an HTML block, a heredoc body, a
// line the text wraps after the CLI's name, a flag or variable on a line of its
// own, a flag next to a single quote, a CRLF line break — and names the problem the
// field scan must report for it: the line, and the command or denied token it read
// there. The case of a variable that holds the CLI's name plants what the scan does
// see of that residual — the assignment's value on the same line — while a denied
// variable is refused on a line of its own too.
func TestReadOnlyCheckFlagsPlantedWrites(t *testing.T) {
	t.Parallel()

	guide := string(readRepositoryFile(t, inventoryGuidePath))

	const awsWrite = "aws ec2 create-tags --resources i-0123456789abcdef0 --tags Key=Name,Value=shop-web"

	fence := func(opening, closing, command string) string {
		return guide + "\n\n" + opening + "\n" + command + "\n" + closing + "\n"
	}

	// plantedLine is the line the text appended below starts on, and appended
	// returns the guide with lines of text of its own after it.
	plantedLine := len(strings.Split(guide, "\n")) + 2

	appended := func(lines ...string) string {
		return guide + "\n\n" + strings.Join(lines, "\n") + "\n"
	}

	// at names a problem by the file line it reports and a substring it must hold:
	// the command the scan read there.
	at := func(line int, holds string) string {
		return fmt.Sprintf(":%d: %s", line, holds)
	}

	// heldBy names a refused line by what its refusal states: the file line, the
	// command the scan read there, and the string the check held it to. A case
	// whose point is the held string wants the sentence between the command and
	// it too, which at alone cannot span.
	heldBy := func(line int, command, held string) string {
		return at(line, command+` is not a read the guide may name (CLAUDE.md rule 1): cloudCLIs holds it to "`+held+`"`)
	}

	tests := []struct {
		name string
		// mutated is the guide with the case's plant.
		mutated string
		// want are the substrings of the problems the scan must report, one per
		// problem.
		want []string
	}{{
		name:    "a planted aws write",
		mutated: fence("```bash", "```", awsWrite),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a planted az write",
		mutated: fence("```bash", "```", "az group delete --name shop-web --yes"),
		want:    []string{at(plantedLine+1, "az group delete")},
	}, {
		name:    "a planted gcloud write",
		mutated: fence("```bash", "```", "gcloud compute instances delete shop-web --zone=europe-west1-b --quiet"),
		want:    []string{at(plantedLine+1, "gcloud compute instances delete")},
	}, {
		// The GCP script's api_read names the API a call needs before the CLI and
		// runs the call it is given, so a write behind the wrapper is still the
		// write the scan reads (issue #871): the wrapper must not hide one.
		name:    "a planted gcloud write behind the script's api_read wrapper",
		mutated: fence("```bash", "```", "api_read compute.googleapis.com gcloud compute instances delete i-0123456789abcdef0"),
		want:    []string{at(plantedLine+1, "gcloud compute instances delete")},
	}, {
		name:    "a planted az rest that is no GET",
		mutated: fence("```bash", "```", "az rest --method post --url https://management.azure.com/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/shop-web"),
		want:    []string{at(plantedLine+1, "az rest --method")},
	}, {
		name:    "a planted az rest that passes two methods",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x --method post"),
		want:    []string{at(plantedLine+1, "az rest --method")},
	}, {
		name:    "a write under a duplicate heading",
		mutated: guide + "\n\n## Validate the result\n\n```bash\n" + awsWrite + "\n```\n",
		want:    []string{at(plantedLine+3, "aws ec2 create-tags")},
	}, {
		name:    "a write before the first heading",
		mutated: "```bash\n" + awsWrite + "\n```\n\n" + guide,
		want:    []string{at(2, "aws ec2 create-tags")},
	}, {
		name:    "a write in a sh fence",
		mutated: fence("```sh", "```", awsWrite),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a write in a tilde fence",
		mutated: fence("~~~bash", "~~~", awsWrite),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a write in an inline code span",
		mutated: appended("Tag the instance by hand: `" + awsWrite + "`."),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a prose line",
		mutated: appended(awsWrite),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a gcloud positional argument that ends in a read word",
		mutated: fence("```bash", "```", "gcloud compute instances delete list"),
		want:    []string{at(plantedLine+1, "gcloud compute instances delete list")},
	}, {
		name:    "an az positional argument that ends in a read word",
		mutated: fence("```bash", "```", "az vm delete show --name shop-web"),
		want:    []string{at(plantedLine+1, "az vm delete show")},
	}, {
		name:    "an aws read that returns a secret",
		mutated: fence("```bash", "```", "aws secretsmanager get-secret-value --secret-id shop-db"),
		want:    []string{at(plantedLine+1, "aws secretsmanager get-secret-value")},
	}, {
		// A CLI's name wherever it stands: a quoted argument, a heredoc body, an
		// indented or blockquoted line, an HTML block, a code span over two lines,
		// a sample in a fence of any language.
		name:    "a write in a bash -c argument",
		mutated: appended(`bash -c 'aws --region eu-west-1 ec2 create-tags --resources i-0123456789abcdef0'`),
		want:    []string{at(plantedLine, "aws --region eu-west-1 ec2 create-tags")},
	}, {
		name:    "a write in a bash -c argument a path names",
		mutated: appended(`bash -c '/usr/local/bin/aws ec2 create-tags --resources i-0123456789abcdef0'`),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a bash -c argument after two spaces",
		mutated: appended(`bash -c 'aws  ec2 create-tags --resources i-0123456789abcdef0'`),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a bash -c argument after a tab",
		mutated: appended("bash -c 'aws\tec2 create-tags --resources i-0123456789abcdef0'"),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a bash -c argument that quotes its command group",
		mutated: appended(`bash -c 'aws "ec2" create-tags --resources i-0123456789abcdef0'`),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in the body of a bash heredoc",
		mutated: appended("```bash", "bash <<'EOF'", awsWrite, "EOF", "```"),
		want:    []string{at(plantedLine+2, "aws ec2 create-tags")},
	}, {
		name:    "a write in the body of a heredoc piped to sh",
		mutated: appended("```bash", "cat <<EOF | sh", awsWrite, "EOF", "```"),
		want:    []string{at(plantedLine+2, "aws ec2 create-tags")},
	}, {
		name:    "a write in a blockquoted fence",
		mutated: appended("> ```bash", "> "+awsWrite, "> ```"),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a write in an indented block behind sudo",
		mutated: appended("    sudo " + awsWrite),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		// The assignment is the guide's own AWS_REGION idiom, which names no denied
		// variable: a denied one on this line is refused text-wide, before the
		// write's sequence is read, and the write is then no problem of the line's.
		name:    "a write in an indented block behind an environment assignment",
		mutated: appended("    AWS_REGION=eu-central-1 " + awsWrite),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in an HTML block",
		mutated: appended("<pre><code>" + awsWrite + "</code></pre>"),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a text fence",
		mutated: appended("```text", awsWrite, "```"),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a write in a json fence",
		mutated: appended("```json", awsWrite, "```"),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a write in a code span of two backticks",
		mutated: appended("Tag it by hand: ``" + awsWrite + "``."),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a code span that spans two lines",
		mutated: appended("Tag it by hand: `aws ec2 create-tags --resources", "  i-0123456789abcdef0`."),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write in a code span of a heading",
		mutated: appended("## Tag it with `" + awsWrite + "`"),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		// CommonMark: a fence opens with at most three spaces of indent, and a
		// backtick fence's info string holds no backtick, so neither line opens a
		// fence that could swallow the block of commands after it.
		name:    "a fence indented four spaces swallows no write",
		mutated: appended("    ```text", "```bash", awsWrite, "```"),
		want:    []string{at(plantedLine+2, "aws ec2 create-tags")},
	}, {
		name:    "a fence whose info string holds a backtick swallows no write",
		mutated: appended("```text `x`", "```bash", awsWrite, "```"),
		want:    []string{at(plantedLine+2, "aws ec2 create-tags")},
	}, {
		// A command the text wraps after the CLI's name: the name is the line's
		// last field, and the words that make it a write are on the next line.
		name:    "a write a code span wraps after the CLI's name",
		mutated: appended("Tag it by hand with `aws", "ec2 create-tags --resources i-0123456789abcdef0`."),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write prose wraps after the CLI's name",
		mutated: appended("Tag it by hand: aws", "ec2 create-tags --resources i-0123456789abcdef0"),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write a text fence wraps after the CLI's name",
		mutated: appended("```text", `aws \`, " ec2 create-tags --resources i-0123456789abcdef0", "```"),
		want:    []string{at(plantedLine+1, "aws ec2 create-tags")},
	}, {
		name:    "a write a heredoc wraps after the CLI's name",
		mutated: appended("```bash", "cat <<EOF | sh", `aws \`, " ec2 create-tags --resources i-0123456789abcdef0", "EOF", "```"),
		want:    []string{at(plantedLine+2, "aws ec2 create-tags")},
	}, {
		// A read and a write on one line: the read's words pay for no write.
		name:    "a write before a read on one line",
		mutated: appended(`bash -c 'aws ec2 create-tags --resources i-0123456789abcdef0' && aws ec2 describe-instances`),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		// An empty word a shell text puts after the CLI's name with `''` is no
		// bare mention: bash hands the CLI an empty argument, and the scan's
		// unquoting leaves a word whose last path element is `.`, one of the
		// guide's bare-mention words, so a write after it was accepted silently.
		name:    "a write after a quoted empty argument",
		mutated: fence("```bash", "```", "aws '' ec2 create-tags --resources i-0123456789abcdef0"),
		want:    []string{at(plantedLine+1, "aws")},
	}, {
		name:    "a write in an eval argument",
		mutated: appended(`eval "aws ec2 create-tags --resources i-0123456789abcdef0"`),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		name:    "a write an xargs argument runs",
		mutated: appended(`xargs -r sh -c 'aws ec2 create-tags --resources i-0123456789abcdef0'`),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		// A shell variable names what a denied flag names: the read passes no such
		// flag, but the CLI reads the variable in its place.
		name:    "a read whose endpoint a variable names",
		mutated: appended("AWS_ENDPOINT_URL=https://example.com aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_ENDPOINT_URL")},
	}, {
		name:    "a read whose certificate bundle a variable names",
		mutated: appended("AWS_CA_BUNDLE=./ca.pem aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CA_BUNDLE")},
	}, {
		// The aws profile is gcloud's configuration (issue #728): a profile can
		// carry an endpoint_url or a ca_bundle of its own, and the CLI reads the
		// variable in the --profile flag's place, so a read under another profile
		// reads another account's settings.
		name:    "a read whose profile a variable names",
		mutated: appended("AWS_PROFILE=shop aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_PROFILE")},
	}, {
		// AWS_DEFAULT_PROFILE names the profile of a read that names no profile at
		// all: the aws CLI reads it in the --profile flag's place, as it reads
		// AWS_PROFILE, so a read under it reads another account's settings too
		// (audit finding L1, issue #728).
		name:    "a read whose default profile a variable names",
		mutated: appended("AWS_DEFAULT_PROFILE=shop aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_DEFAULT_PROFILE")},
	}, {
		// AWS_SHARED_CREDENTIALS_FILE points the CLI at a credentials file the
		// visitor did not choose (issue #736's audit finding L2): the reads run
		// with another file's keys, and the CLI has no flag that names one.
		name:    "a read whose credentials file a variable names",
		mutated: appended("AWS_SHARED_CREDENTIALS_FILE=./creds aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_SHARED_CREDENTIALS_FILE")},
	}, {
		// AWS_DATA_PATH makes botocore load its service models from a folder the
		// line names (finding L3), and a model can rename an operation, so a read
		// can become a call the command path does not show.
		name:    "a read whose service models a variable names",
		mutated: appended("AWS_DATA_PATH=./botocore aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_DATA_PATH")},
	}, {
		// The keys a line sets are the principal the reads run as, as a profile's
		// are (issue #736's point 3).
		name:    "a read whose access key a variable names",
		mutated: appended("AWS_ACCESS_KEY_ID=AKIAEXAMPLE0EXAMPLE aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_ACCESS_KEY_ID")},
	}, {
		name:    "a read whose secret key a variable names",
		mutated: appended("AWS_SECRET_ACCESS_KEY=example-secret aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_SECRET_ACCESS_KEY")},
	}, {
		name:    "a read whose session token a variable names",
		mutated: appended("AWS_SESSION_TOKEN=example-token aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_SESSION_TOKEN")},
	}, {
		// A web identity token file is the credential the CLI assumes
		// AWS_ROLE_ARN's role from, and a role names the account the reads run
		// as.
		name:    "a read whose web identity token file a variable names",
		mutated: appended("AWS_WEB_IDENTITY_TOKEN_FILE=./token aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_WEB_IDENTITY_TOKEN_FILE")},
	}, {
		name:    "a read whose role a variable names",
		mutated: appended("AWS_ROLE_ARN=arn:aws:iam::123456789012:role/shop aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_ROLE_ARN")},
	}, {
		// The container credentials endpoint is an address the line names: the
		// CLI fetches its keys from there, as it fetches them from a file.
		name:    "a read whose container credentials endpoint a variable names",
		mutated: appended("AWS_CONTAINER_CREDENTIALS_FULL_URI=http://192.0.2.10/creds aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CONTAINER_CREDENTIALS_FULL_URI")},
	}, {
		// The relative URI names the same container credentials endpoint as the
		// full one, on the agent's own address: the CLI fetches its keys from
		// there, so the line reads with another principal's.
		name:    "a read whose container credentials path a variable names",
		mutated: appended("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI=/creds aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI")},
	}, {
		// The authorization token is what the container credentials endpoint hands
		// the keys out on: the CLI sends it to that endpoint, which answers with
		// the keys the reads run as.
		name:    "a read whose container authorization token a variable names",
		mutated: appended("AWS_CONTAINER_AUTHORIZATION_TOKEN=example-token aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CONTAINER_AUTHORIZATION_TOKEN")},
	}, {
		// The instance metadata endpoint is where the CLI reads its role's keys:
		// another address answers with another principal's.
		name:    "a read whose instance metadata endpoint a variable names",
		mutated: appended("AWS_EC2_METADATA_SERVICE_ENDPOINT=http://192.0.2.10 aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_EC2_METADATA_SERVICE_ENDPOINT")},
	}, {
		// GOOGLE_APPLICATION_CREDENTIALS is denied as defence in depth: gcloud's
		// own commands do not run as application default credentials, but the
		// Google client libraries, and so any program a line runs beside gcloud,
		// read the file it names.
		name:    "a read whose credentials file a gcloud variable names",
		mutated: appended("GOOGLE_APPLICATION_CREDENTIALS=./sa.json gcloud compute instances list"),
		want:    []string{at(plantedLine, "GOOGLE_APPLICATION_CREDENTIALS")},
	}, {
		name:    "a read whose credentials file a gcloud override names",
		mutated: appended("CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE=./sa.json gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE")},
	}, {
		// core/account picks which of gcloud's cached logins a command runs as:
		// it is the CLI's own name for what a profile is to aws.
		name:    "a read whose gcloud account a variable names",
		mutated: appended("CLOUDSDK_CORE_ACCOUNT=sa@example-project.iam.gserviceaccount.com gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_CORE_ACCOUNT")},
	}, {
		// A cloud's name picks the endpoints every az read addresses: a cloud that
		// is not the one the management endpoint rule knows holds another
		// management host.
		name:    "a read whose az cloud a variable names",
		mutated: appended("AZURE_CLOUD_NAME=AzureUSGovernment az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_CLOUD_NAME")},
	}, {
		// A per-service spelling of a denied variable is the variable itself: the
		// aws CLI reads AWS_ENDPOINT_URL_<SERVICE> for one service's endpoint, so
		// a case must pin the prefix and not only the bare name.
		name:    "a read whose per-service endpoint a variable names",
		mutated: appended("AWS_ENDPOINT_URL_S3=https://example.com aws s3api list-buckets"),
		want:    []string{at(plantedLine, "AWS_ENDPOINT_URL_S3")},
	}, {
		name:    "a read whose impersonation a variable names",
		mutated: appended("CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT=sa@example-project.iam.gserviceaccount.com gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT")},
	}, {
		name:    "a variable after the read it changes",
		mutated: appended("aws ec2 describe-instances AWS_ENDPOINT_URL=https://example.com"),
		want:    []string{at(plantedLine, "AWS_ENDPOINT_URL")},
	}, {
		// A denied variable set on a line of its own, the guide's own idiom for
		// the region: no line of the sequence names the CLI, and the read below it
		// still reads the variable's endpoint.
		name:    "an endpoint exported on a line of its own",
		mutated: appended("export AWS_ENDPOINT_URL=https://example.com", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_ENDPOINT_URL")},
	}, {
		// The parameter expansions the scan meets split on `=`, which leaves the
		// variable's name with the expansion's `:` on it.
		name:    "an endpoint defaulted through a parameter expansion",
		mutated: appended(`: "${AWS_ENDPOINT_URL:=https://example.com}"`, "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_ENDPOINT_URL")},
	}, {
		// An expansion operator with a word after it: the name the scan reads ends
		// at the first of `:-+?`, so the word the operator's branch writes is no
		// part of the name it compares.
		name:    "an endpoint defaulted through an expansion that gives a fallback",
		mutated: appended(`: "${AWS_ENDPOINT_URL:-https://example.com}"`, "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_ENDPOINT_URL")},
	}, {
		name:    "a certificate bundle expanded only when a word is set",
		mutated: appended(`echo ${AZURE_CONFIG_DIR+set}`),
		want:    []string{at(plantedLine, "AZURE_CONFIG_DIR")},
	}, {
		name:    "a certificate bundle exported on a line of its own",
		mutated: appended("export AWS_CA_BUNDLE=./corp.pem", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CA_BUNDLE")},
	}, {
		name:    "an impersonation exported on a line of its own",
		mutated: appended("export CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT=sa@example-project.iam.gserviceaccount.com", "gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT")},
	}, {
		name:    "an active gcloud configuration exported on a line of its own",
		mutated: appended("export CLOUDSDK_ACTIVE_CONFIG_NAME=shop", "gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_ACTIVE_CONFIG_NAME")},
	}, {
		// The aws profile is what gcloud's configuration is (issue #728): the
		// guide writes neither, and a profile's endpoint_url and ca_bundle are the
		// endpoint and the bundle the flags above name.
		name:    "an aws profile exported on a line of its own",
		mutated: appended("export AWS_PROFILE=shop", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_PROFILE")},
	}, {
		// AWS_DEFAULT_PROFILE is the same profile to the aws CLI as AWS_PROFILE, and
		// the guide exports neither (audit finding L1, issue #728).
		name:    "an aws default profile exported on a line of its own",
		mutated: appended("export AWS_DEFAULT_PROFILE=shop", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_DEFAULT_PROFILE")},
	}, {
		// The credentials file and the service model folder exported first, as the
		// guide exports its region (findings L2 and L3, issue #736): every read
		// below them runs with that file's keys and those models.
		name:    "a credentials file exported on a line of its own",
		mutated: appended("export AWS_SHARED_CREDENTIALS_FILE=./creds", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_SHARED_CREDENTIALS_FILE")},
	}, {
		name:    "a service model folder exported on a line of its own",
		mutated: appended("export AWS_DATA_PATH=./botocore", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_DATA_PATH")},
	}, {
		// The token's _FILE spelling is the same credential in a file, and the
		// deny list holds the shorter name, which this one starts with and an
		// underscore: exported first, as the guide exports its region, it is
		// refused on its own line (issue #736).
		name:    "a container authorization token file exported on a line of its own",
		mutated: appended("export AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE=./token", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE")},
	}, {
		// gcloud's per-service endpoint override is the variable the test denies,
		// in its per-service spelling, and no case pinned the prefix before
		// (issue #736's point 3).
		name:    "a gcloud per-service endpoint override exported on a line of its own",
		mutated: appended("export CLOUDSDK_API_ENDPOINT_OVERRIDES_COMPUTE=https://example.com", "gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_API_ENDPOINT_OVERRIDES_COMPUTE")},
	}, {
		// az's TLS trust comes from requests, so its CA bundle variable is the one
		// the test denies in the place of a --ca-bundle flag az has none of, and
		// no case pinned it before (issue #736's point 3).
		name:    "an az CA bundle exported on a line of its own",
		mutated: appended("export REQUESTS_CA_BUNDLE=./corp.pem", "az vm list-sizes"),
		want:    []string{at(plantedLine, "REQUESTS_CA_BUNDLE")},
	}, {
		name:    "an az connection verification disabled on a line of its own",
		mutated: appended("export AZURE_CLI_DISABLE_CONNECTION_VERIFICATION=true", "az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_CLI_DISABLE_CONNECTION_VERIFICATION")},
	}, {
		// A config file or a config directory names what a flag names too: the file
		// holds the endpoint, the endpoint overrides or the CA bundle the CLI reads.
		name:    "an aws config file exported on a line of its own",
		mutated: appended("export AWS_CONFIG_FILE=./aws-config", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_CONFIG_FILE")},
	}, {
		name:    "an az config directory exported on a line of its own",
		mutated: appended("export AZURE_CONFIG_DIR=./az-config", "az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_CONFIG_DIR")},
	}, {
		name:    "a gcloud config directory exported on a line of its own",
		mutated: appended("export CLOUDSDK_CONFIG=./gcloud-config", "gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_CONFIG")},
	}, {
		// requests reads CURL_CA_BUNDLE in REQUESTS_CA_BUNDLE's place, so az
		// trusts the bundle the line names whichever of the two it sets, and the
		// guide gives its region a line of its own (issue #736's review).
		name:    "a curl CA bundle exported on a line of its own",
		mutated: appended("export CURL_CA_BUNDLE=./corp.pem", "az vm list-sizes"),
		want:    []string{at(plantedLine, "CURL_CA_BUNDLE")},
	}, {
		// The address ARM_CLOUD_METADATA_URL names serves az's cloud definitions, and
		// their endpoints are the ones every read addresses (issue #736's review).
		name:    "a read whose az cloud definitions a variable names",
		mutated: appended("ARM_CLOUD_METADATA_URL=https://example.com az vm list-sizes"),
		want:    []string{at(plantedLine, "ARM_CLOUD_METADATA_URL")},
	}, {
		// The managed identity's token endpoint is where az fetches the token its
		// reads run with, and the header is what that endpoint hands it out on
		// (issue #736's review).
		name:    "a read whose managed identity endpoint a variable names",
		mutated: appended("IDENTITY_ENDPOINT=https://example.com/token az vm list-sizes"),
		want:    []string{at(plantedLine, "IDENTITY_ENDPOINT")},
	}, {
		name:    "a read whose managed identity header a variable names",
		mutated: appended("IDENTITY_HEADER=example-token az vm list-sizes"),
		want:    []string{at(plantedLine, "IDENTITY_HEADER")},
	}, {
		// The MSI spellings name the same token endpoint as the IDENTITY ones.
		name:    "a read whose MSI endpoint a variable names",
		mutated: appended("MSI_ENDPOINT=https://example.com/token az vm list-sizes"),
		want:    []string{at(plantedLine, "MSI_ENDPOINT")},
	}, {
		name:    "a read whose MSI secret a variable names",
		mutated: appended("MSI_SECRET=example-token az vm list-sizes"),
		want:    []string{at(plantedLine, "MSI_SECRET")},
	}, {
		// The universe domain is the host every gcloud API call is built from, so
		// one of another universe sends the reads to another cloud (issue #736's
		// review).
		name:    "a read whose gcloud universe domain a variable names",
		mutated: appended("CLOUDSDK_CORE_UNIVERSE_DOMAIN=example.com gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_CORE_UNIVERSE_DOMAIN")},
	}, {
		// The token and auth hosts are where gcloud sends its refresh token and
		// its login: another host's answer is another credential's (issue #736's
		// review).
		name:    "a read whose gcloud token host a variable names",
		mutated: appended("CLOUDSDK_AUTH_TOKEN_HOST=example.com gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_TOKEN_HOST")},
	}, {
		name:    "a read whose gcloud auth host a variable names",
		mutated: appended("CLOUDSDK_AUTH_AUTH_HOST=example.com gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_AUTH_HOST")},
	}, {
		// The client id and its secret are the OAuth client of gcloud's login
		// flow: they decide whose login the reads run as (issue #736's review).
		name:    "a read whose gcloud login client a variable names",
		mutated: appended("CLOUDSDK_AUTH_CLIENT_ID=example-client gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_CLIENT_ID")},
	}, {
		name:    "a read whose gcloud login client secret a variable names",
		mutated: appended("CLOUDSDK_AUTH_CLIENT_SECRET=example-token gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_CLIENT_SECRET")},
	}, {
		// This variable names a file of authorization tokens the reads run with
		// (issue #736's review): a credential the visitor did not choose.
		name:    "a read whose authorization token file a variable names",
		mutated: appended("CLOUDSDK_AUTH_AUTHORIZATION_TOKEN_FILE=./token gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_AUTH_AUTHORIZATION_TOKEN_FILE")},
	}, {
		// The prefix match holds a per-service spelling too: CLOUDSDK_PYTHON_ARGS
		// starts with the denied CLOUDSDK_PYTHON and an underscore, so the
		// interpreter's arguments are denied with the interpreter (issue #736's
		// review).
		name:    "a read whose gcloud interpreter arguments a variable names",
		mutated: appended("CLOUDSDK_PYTHON_ARGS='-c x' gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_PYTHON_ARGS")},
	}, {
		// CLOUDSDK_PYTHON is the interpreter gcloud runs, so the program the
		// line's reads run is the one the line names (issue #736's review).
		name:    "a read whose gcloud interpreter a variable names",
		mutated: appended("CLOUDSDK_PYTHON=./python3 gcloud compute instances list"),
		want:    []string{at(plantedLine, "CLOUDSDK_PYTHON")},
	}, {
		// AWS_SECURITY_TOKEN is the aws CLI's legacy alias of AWS_SESSION_TOKEN:
		// the reads run with the session the line names (issue #736's review).
		name:    "a read whose legacy session token a variable names",
		mutated: appended("AWS_SECURITY_TOKEN=example-token aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_SECURITY_TOKEN")},
	}, {
		// AWS_PAGER and PAGER name the program the CLI pipes its output through,
		// so the line runs a program it does not show (issue #736's review).
		name:    "a read whose pager a variable names",
		mutated: appended("AWS_PAGER='sh ./x' aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "AWS_PAGER")},
	}, {
		name:    "a pager exported on a line of its own",
		mutated: appended("export PAGER=less", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "PAGER")},
	}, {
		// az is a Python program, and PYTHONPATH loads the code it finds before
		// it runs a single read (issue #736's review).
		name:    "a read whose python path a variable names",
		mutated: appended("PYTHONPATH=./lib az vm list-sizes"),
		want:    []string{at(plantedLine, "PYTHONPATH")},
	}, {
		// gcloud is one too, and Python runs PYTHONSTARTUP only in an interactive
		// session, which the check cannot see from the text: it denies the file
		// fail-closed (issue #736's review).
		name:    "a read whose python startup file a variable names",
		mutated: appended("PYTHONSTARTUP=./startup.py gcloud compute instances list"),
		want:    []string{at(plantedLine, "PYTHONSTARTUP")},
	}, {
		// PYTHONHOME moves the standard library the CLI's Python loads, so the
		// modules its read runs are the ones the line names (issue #736's review).
		name:    "a read whose python home a variable names",
		mutated: appended("PYTHONHOME=./python-lib az vm list-sizes"),
		want:    []string{at(plantedLine, "PYTHONHOME")},
	}, {
		// PYTHONUSERBASE moves the user site-packages Python adds to its path, and
		// their .pth files run code at start-up, before the read (issue #736's
		// review).
		name:    "a python user base exported on a line of its own",
		mutated: appended("export PYTHONUSERBASE=./site-packages", "gcloud compute instances list"),
		want:    []string{at(plantedLine, "PYTHONUSERBASE")},
	}, {
		// PYTHONINSPECT leaves the CLI's Python interactive after its script, and an
		// interactive session is where Python runs PYTHONSTARTUP (issue #736's
		// review).
		name:    "a read that makes the python session interactive",
		mutated: appended("PYTHONINSPECT=1 gcloud compute instances list"),
		want:    []string{at(plantedLine, "PYTHONINSPECT")},
	}, {
		// azure-identity's EnvironmentCredential reads AZURE_CLIENT_ID and the rest
		// of its set, so any program a line runs beside az reads them, while az's
		// own login does not: they are denied as defence in depth, as
		// GOOGLE_APPLICATION_CREDENTIALS is (issue #736's review).
		name:    "a read whose azure client id a variable names",
		mutated: appended("AZURE_CLIENT_ID=00000000-0000-0000-0000-000000000000 az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_CLIENT_ID")},
	}, {
		name:    "an azure client secret exported on a line of its own",
		mutated: appended("export AZURE_CLIENT_SECRET=example-secret", "az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_CLIENT_SECRET")},
	}, {
		name:    "a read whose azure client certificate a variable names",
		mutated: appended("AZURE_CLIENT_CERTIFICATE_PATH=./client.pem az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_CLIENT_CERTIFICATE_PATH")},
	}, {
		name:    "a read whose azure tenant id a variable names",
		mutated: appended("AZURE_TENANT_ID=00000000-0000-0000-0000-000000000000 az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_TENANT_ID")},
	}, {
		name:    "a read whose azure federated token file a variable names",
		mutated: appended("AZURE_FEDERATED_TOKEN_FILE=./token az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_FEDERATED_TOKEN_FILE")},
	}, {
		name:    "a read whose azure authority host a variable names",
		mutated: appended("AZURE_AUTHORITY_HOST=https://example.com az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_AUTHORITY_HOST")},
	}, {
		name:    "a read whose azure username a variable names",
		mutated: appended("AZURE_USERNAME=shop@example.com az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_USERNAME")},
	}, {
		name:    "a read whose azure password a variable names",
		mutated: appended("AZURE_PASSWORD=example-password az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_PASSWORD")},
	}, {
		// AZURE_EXTENSION_DIR names the folder az loads its Python extensions
		// from, so a line can make az run code it chose before the read runs
		// (issue #736's review).
		name:    "a read whose az extension folder a variable names",
		mutated: appended("AZURE_EXTENSION_DIR=./ext az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_EXTENSION_DIR")},
	}, {
		name:    "an az extension folder exported on a line of its own",
		mutated: appended("export AZURE_EXTENSION_DIR=./ext", "az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_EXTENSION_DIR")},
	}, {
		// az reads AZURE_EXTENSION_INDEX_URL as its `[extension] index_url`
		// setting, the index it installs extensions from: a line chooses the code
		// a `graph query` read fetches and runs (issue #736's review).
		name:    "an az extension index a variable names",
		mutated: appended("AZURE_EXTENSION_INDEX_URL=https://example.com/index.json az graph query --graph-query 'Resources | limit 1' --output json"),
		want:    []string{at(plantedLine, "AZURE_EXTENSION_INDEX_URL")},
	}, {
		// The same setting's use_dynamic_install installs a missing extension when
		// a command needs it, so the read runs code the index holds.
		name:    "an az extension dynamic install exported on a line of its own",
		mutated: appended("export AZURE_EXTENSION_USE_DYNAMIC_INSTALL=yes_without_prompt", "az graph query --graph-query 'Resources | limit 1' --output json"),
		want:    []string{at(plantedLine, "AZURE_EXTENSION_USE_DYNAMIC_INSTALL")},
	}, {
		name:    "an az extension command after a dynamic install a variable names",
		mutated: appended("AZURE_EXTENSION_RUN_AFTER_DYNAMIC_INSTALL=true az graph query --graph-query 'Resources | limit 1' --output json"),
		want:    []string{at(plantedLine, "AZURE_EXTENSION_RUN_AFTER_DYNAMIC_INSTALL")},
	}, {
		name:    "an az extension dev folder a variable names",
		mutated: appended("AZURE_EXTENSION_DEV_SOURCES=./dev-ext az vm list-sizes"),
		want:    []string{at(plantedLine, "AZURE_EXTENSION_DEV_SOURCES")},
	}, {
		// The CA trust store the reads check their answer's certificate against:
		// another store trusts another host's answer (issue #736's review).
		name:    "a CA trust file exported on a line of its own",
		mutated: appended("export SSL_CERT_FILE=./corp.pem", "aws ec2 describe-instances"),
		want:    []string{at(plantedLine, "SSL_CERT_FILE")},
	}, {
		name:    "a read whose CA trust directory a variable names",
		mutated: appended("SSL_CERT_DIR=./certs az vm list-sizes"),
		want:    []string{at(plantedLine, "SSL_CERT_DIR")},
	}, {
		// A denied flag on a line of its own: the argument it follows spans
		// physical lines without a trailing `\`, so the flag belongs to no CLI
		// name's field sequence, and the text-wide rule is what refuses it.
		name: "a denied flag after a multi-line quote",
		mutated: appended("```bash",
			"aws ec2 describe-instances --query '",
			"  Reservations[].Instances[].InstanceId",
			"}' --no-verify-ssl > \"$out/x.json\"",
			"```"),
		want: []string{at(plantedLine+3, "--no-verify-ssl")},
	}, {
		// The whole-text rule holds a denied flag's truncation too: the CLI's
		// parser completes `--endpoint` to --endpoint-url, so the flag does what
		// the full name does wherever it stands, and this line names no CLI, so
		// no field sequence reads it.
		name: "a denied flag's truncation after a multi-line quote",
		mutated: appended("```bash",
			"aws ec2 describe-instances --query '",
			"  Reservations[].Instances[].InstanceId",
			"}' --endpoint https://example.com",
			"```"),
		want: []string{at(plantedLine+3, "--endpoint is a flag aws denies")},
	}, {
		// A full name wins over an earlier truncation on the same line, and no CLI
		// need be named: the line is reported once, for the flag it names in full.
		name:    "a denied flag's full name after its truncation with no CLI named",
		mutated: appended("echo --endpoint --endpoint-url https://example.com"),
		want:    []string{at(plantedLine, "--endpoint-url is a flag aws denies")},
	}, {
		// A truncation on another CLI's read line is still refused text-wide: the
		// gcloud read itself is accepted, and the flag it carries is aws's.
		name:    "a denied flag's truncation on another CLI's read line",
		mutated: appended("gcloud compute instances list --endpoint https://example.com"),
		want:    []string{at(plantedLine, "--endpoint is a flag aws denies")},
	}, {
		// A single quote is no field separator: the word a denied flag arrives
		// with must be trimmed before the flag is read.
		name:    "a denied flag in a bash -c argument that closes its quote",
		mutated: appended(`sh -c 'aws ec2 describe-instances --no-verify-ssl'`),
		want:    []string{at(plantedLine, "--no-verify-ssl")},
	}, {
		name:    "a denied flag the invocation quotes",
		mutated: appended(`aws ec2 describe-instances '--endpoint-url' https://example.com`),
		want:    []string{at(plantedLine, "--endpoint-url")},
	}, {
		name:    "an az rest whose url flag is quoted",
		mutated: fence("```bash", "```", "az rest --method get '--url' https://example.com/x"),
		want:    []string{at(plantedLine+1, "az rest")},
	}, {
		// A read that ends at its line's last field takes the next line's fields,
		// even though the words so far already read: the words that make it no
		// read may be on the line the text wraps onto.
		name:    "a read whose denying flag a code span wraps",
		mutated: appended("Point it at LocalStack: `aws ec2 describe-instances", "--endpoint-url http://localhost:4566`."),
		want: []string{
			at(plantedLine, "aws ec2 describe-instances --endpoint-url"),
			at(plantedLine+1, "--endpoint-url"),
		},
	}, {
		name:    "an az rest whose second method a code span wraps",
		mutated: appended("Or `az rest --method get --url https://management.azure.com/x", "--method post`."),
		want:    []string{at(plantedLine, "az rest")},
	}, {
		// The next line's own scan keeps a comment marker's `#aws` as one field,
		// which names no CLI, so the line is no command of its own: the two lines
		// are one sequence, and the second method the text wraps onto the line is
		// read where it belongs.
		name:    "an az rest whose second method a comment marker joins",
		mutated: appended("Or `az rest --method get --url https://management.azure.com/x", "#aws --method put`."),
		want:    []string{at(plantedLine, "az rest")},
	}, {
		name:    "an az rest whose address a code span wraps",
		mutated: appended("Or `az rest --method get --url", "https://example.com/x`."),
		want:    []string{at(plantedLine, "az rest")},
	}, {
		// A CRLF line break: the fields end at the name, and the write is on the
		// carriage return's next line.
		name:    "a crlf line break after the cli's name",
		mutated: appended("Tag it by hand with `aws\r", "ec2 create-tags --resources i-0123456789abcdef0`."),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		// Any line break ends a line, a lone carriage return among them, as
		// CommonMark reads it: the fields end at the name, and the write is on the
		// line the carriage return opens.
		name:    "a lone carriage return after the cli's name",
		mutated: appended("Tag it by hand with `aws\rec2 create-tags --resources i-0123456789abcdef0`."),
		want:    []string{at(plantedLine, "aws ec2 create-tags")},
	}, {
		// The field scan splits `=` apart, so the scan refuses an inline method
		// without azRestReads' inline branch; the branch is a defence for reads on
		// unsplit words.
		name:    "an az rest whose method is written with an equals sign",
		mutated: fence("```bash", "```", "az rest --method=post --url https://management.azure.com/x"),
		want:    []string{at(plantedLine+1, "az rest --method")},
	}, {
		// az rest: one GET is what decides, and an address, a resource, a body or a
		// method the check would not read hide a write in a read's clothes.
		name:    "an az rest that addresses another API",
		mutated: fence("```bash", "```", "az rest --method get --url https://example.com/x"),
		want:    []string{at(plantedLine+1, "az rest")},
	}, {
		name:    "an az rest that passes a resource",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x --resource https://graph.microsoft.com"),
		want:    []string{at(plantedLine+1, "--resource")},
	}, {
		name:    "an az rest whose method is written as a short flag with its value",
		mutated: fence("```bash", "```", "az rest -mpost --url https://management.azure.com/x"),
		want:    []string{at(plantedLine+1, "az rest -mpost")},
	}, {
		name:    "an az rest whose method flag is truncated",
		mutated: fence("```bash", "```", "az rest --meth put --url https://management.azure.com/x"),
		want:    []string{at(plantedLine+1, "az rest --meth")},
	}, {
		// A short URL flag with its value run on: argparse reads `-uVALUE` as `-u
		// VALUE`, so a check that skipped the run-on form would read the address the
		// sequence gives nowhere and pass an address off the management endpoint.
		name:    "an az rest whose url flag carries its value run on",
		mutated: fence("```bash", "```", "az rest --method get -uhttps://example.com/x"),
		want:    []string{at(plantedLine+1, "az rest --method get -uhttps://example.com/x")},
	}, {
		// A single quote is no field separator, and bash removes the quotes it
		// meets anywhere in a word, not only at a word's ends: `-'u'https` is
		// `-uhttps` to the CLI, so a check that trims a quote only at a word's ends
		// reads no URL flag here and passes an address off the management endpoint,
		// as it passes a run-on method and body flag. Each plant is refused as the
		// words bash hands the CLI read, with every quote off.
		name:    "an az rest whose url short flag quotes its letter",
		mutated: fence("```bash", "```", "az rest --method get -'u'https://example.com/x"),
		want:    []string{at(plantedLine+1, "az rest --method get -uhttps://example.com/x")},
	}, {
		name:    "an az rest whose url flag quotes its middle",
		mutated: fence("```bash", "```", "az rest --method get --u'rl' https://example.com/x"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://example.com/x")},
	}, {
		name:    "an az rest whose method short flag quotes its letter",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x -'m'put"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x -mput")},
	}, {
		name:    "an az rest whose method flag quotes its middle",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x --me'thod' put"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x --method put")},
	}, {
		name:    "an az rest whose body short alias quotes its letter",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x -'b'x"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x -bx")},
	}, {
		// A denied flag the text quotes in the middle is the denied flag it is:
		// the text-wide rule refuses it wherever its quote stands, as it refuses
		// the flag's truncation.
		name:    "an aws read whose endpoint flag quotes its middle",
		mutated: fence("```bash", "```", "aws ec2 describe-instances --end'point-url' https://example.com"),
		want:    []string{at(plantedLine+1, "--endpoint-url is a flag aws denies")},
	}, {
		// A URL flag that gives no value leaves the address already read alone:
		// the `-u` of `sort -u` after the pipe is no `az rest` flag, and the
		// sequence gives the management endpoint nowhere, so the address it did
		// give is the one the endpoint check holds.
		name:    "an az rest whose address a value-less url flag clears",
		mutated: fence("```bash", "```", "az rest --method get --url https://example.com/x | sort -u"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://example.com/x sort -u")},
	}, {
		// The value-less URL flag's place is no address either when more words
		// follow it: `foo bar` are positionals of the same sequence, and the
		// address read before them is the one the endpoint check holds.
		name:    "an az rest whose address a value-less url flag keeps",
		mutated: fence("```bash", "```", "az rest --method get --url https://example.com/x | sort -u foo bar"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://example.com/x")},
	}, {
		// -b is az rest's short alias of the denied --body, and az rest only, so it
		// is refused inside the sequence with its value run on, as -mpost is.
		name:    "an az rest whose body short alias carries its value run on",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x -bx"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x -bx")},
	}, {
		// A bare `-` after the pipe is jq's standard input, no abbreviation of the
		// method flag that az's parser would complete (isMethodAbbreviation is true
		// for `-` and `--`): the sequence still fails closed, refused as no read,
		// but the refusal names the bare dash word it really is rather than the
		// `rest -` an abbreviated method flag reads as (issue #728). The want pins
		// both of the refusal's statements: the line and the command it read there,
		// and the string it held the sequence to.
		name:    "an az rest piped to a bare dash",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x | jq -"),
		want: []string{heldBy(plantedLine+1,
			"az rest --method get --url https://management.azure.com/x jq -",
			"rest sequence: bare '-'")},
	}, {
		name:    "an az rest piped to a bare dash dash",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x | cat --"),
		want: []string{heldBy(plantedLine+1,
			"az rest --method get --url https://management.azure.com/x cat --",
			"rest sequence: bare '--'")},
	}, {
		// A read that points the CLI somewhere else, feeds it input of the
		// caller's choosing or turns its checks off writes to a cloud even where
		// its command path reads — in full or as the prefix the parser completes.
		name:    "an aws read that names another endpoint",
		mutated: fence("```bash", "```", "aws ec2 describe-instances --endpoint-url https://example.com"),
		want:    []string{at(plantedLine+1, "--endpoint-url")},
	}, {
		name:    "an aws read whose endpoint flag is truncated",
		mutated: fence("```bash", "```", "aws ec2 describe-instances --endpoint https://example.com"),
		want:    []string{at(plantedLine+1, "aws ec2 describe-instances --endpoint")},
	}, {
		name:    "an aws read that skips certificate verification",
		mutated: fence("```bash", "```", "aws ec2 describe-instances --no-verify-ssl"),
		want:    []string{at(plantedLine+1, "--no-verify-ssl")},
	}, {
		name:    "an aws read that trusts another certificate bundle",
		mutated: fence("```bash", "```", "aws ec2 describe-instances --ca-bundle ./ca.pem"),
		want:    []string{at(plantedLine+1, "--ca-bundle")},
	}, {
		name:    "a gcloud read that impersonates a service account",
		mutated: fence("```bash", "```", "gcloud compute instances list --impersonate-service-account sa@example-project.iam.gserviceaccount.com"),
		want:    []string{at(plantedLine+1, "--impersonate-service-account")},
	}, {
		name:    "a gcloud read whose impersonation flag is truncated",
		mutated: fence("```bash", "```", "gcloud compute instances list --impersonate sa@example-project.iam.gserviceaccount.com"),
		want:    []string{at(plantedLine+1, "gcloud compute instances list --impersonate")},
	}, {
		name:    "an az rest whose resource flag is truncated",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x --resou https://graph.microsoft.com"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x --resou")},
	}, {
		name:    "an az rest whose headers flag is truncated",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x --head x=y"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x --head")},
	}, {
		name:    "an az rest whose body flag is truncated",
		mutated: fence("```bash", "```", "az rest --method get --url https://management.azure.com/x --bod {}"),
		want:    []string{at(plantedLine+1, "az rest --method get --url https://management.azure.com/x --bod")},
	}, {
		// A variable that holds the CLI's name, the residual: the scan sees the
		// assignment's value on this line, and nothing on a line of its own.
		name:    "a CLI a variable names",
		mutated: fence("```bash", "```", `cli=aws; "$cli" ec2 create-tags --resources i-0123456789abcdef0`),
		want:    []string{at(plantedLine+1, "aws cli ec2 create-tags")},
	}, {
		name:    "a fence label the check does not know",
		mutated: fence("```powershell", "```", "Get-EC2Instance -Region eu-central-1"),
		want:    []string{fmt.Sprintf(":%d: the fence is labelled %q", plantedLine, "powershell")},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			scan := scanText(inventoryGuidePath, tc.mutated)

			if len(scan.problems) != len(tc.want) {
				t.Errorf("the field scan of the guide with %s reports %d problems, want %d: %v",
					tc.name, len(scan.problems), len(tc.want), scan.problems)
			}

			for _, want := range tc.want {
				if !slices.ContainsFunc(scan.problems, func(problem string) bool {
					return strings.Contains(problem, want)
				}) {
					t.Errorf("the scan of the guide with %s reports no problem that holds %q: %v",
						tc.name, want, scan.problems)
				}
			}
		})
	}
}

// TestReadOnlyCheckSeparatesConsecutiveCommands shows the scan reads commands the
// text gives one line each as the commands they are (issue #716's fifth review). A
// line that ends at its last field takes the next line's fields, but no sequence
// starts with another CLI's name: a line whose first field names a CLI is that CLI's
// own sequence, so two `az rest` reads whose words sit one above the other are two
// reads, not one invocation with two methods. The wrap cases of
// TestReadOnlyCheckFlagsPlantedWrites still fail: a sequence continues only while
// the next line's first field names no CLI.
func TestReadOnlyCheckSeparatesConsecutiveCommands(t *testing.T) {
	t.Parallel()

	guide := string(readRepositoryFile(t, inventoryGuidePath))

	tests := []struct {
		name string
		// lines are the commands, one per line of the bash fence the case plants.
		lines []string
		// want are the reads the case adds, per CLI name: the scan runs over the
		// guide too, so the counts are the difference the plant makes.
		want map[string]int
	}{{
		name: "two consecutive az rest reads",
		lines: []string{
			"az rest --method get --url https://management.azure.com/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/a/aResources",
			"az rest --method get --url https://management.azure.com/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/b/bResources",
		},
		want: map[string]int{"az": 2},
	}, {
		name: "three consecutive az rest reads",
		lines: []string{
			"az rest --method get --url https://management.azure.com/a",
			"az rest --method get --url https://management.azure.com/b",
			"az rest --method get --url https://management.azure.com/c",
		},
		want: map[string]int{"az": 3},
	}, {
		name: "an az rest read under an aws read",
		lines: []string{
			"aws ec2 describe-instances",
			"az rest --method get --url https://management.azure.com/x",
		},
		want: map[string]int{"aws": 1, "az": 1},
	}, {
		name: "a gcloud read under an az read",
		lines: []string{
			"az vm list-sizes --location westeurope",
			"gcloud compute instances list",
		},
		want: map[string]int{"az": 1, "gcloud": 1},
	}, {
		// The GCP script wraps a step's call in the script's own api_read, which
		// names the API the call needs and runs it, reporting a disabled API as none
		// collected instead of failing the step (issue #871): neither the wrapper's
		// name nor the service is a CLI, so the scan still reads the gcloud call
		// after them, as the same read.
		name: "a gcloud read behind the script's api_read wrapper",
		lines: []string{
			`api_read compute.googleapis.com gcloud compute instances list --project="$project" --quiet`,
		},
		want: map[string]int{"gcloud": 1},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			before := scanText(inventoryGuidePath, guide)
			after := scanText(inventoryGuidePath, guide+"\n\n```bash\n"+strings.Join(tc.lines, "\n")+"\n```\n")

			for _, problem := range after.problems {
				t.Errorf("the scan of the guide with %s reports a problem: %s", tc.name, problem)
			}

			for cli, want := range tc.want {
				if got := after.accepted[cli] - before.accepted[cli]; got != want {
					t.Errorf("the guide with %s accepts %d %s reads more than the guide alone, want %d: a command the text gives a line of its own starts a sequence of its own",
						tc.name, got, cli, want)
				}
			}
		})
	}
}

// TestDeniedVariablesNameWhatTheyStandFor pins the environment refusal's wording to
// what each denied variable really stands in for (issue #716's audit): only some of
// them have a flag of their own — gcloud's api_endpoint_overrides/*,
// auth/disable_ssl_validation and core/custom_ca_certs_file are properties, and az
// has neither a --ca-bundle nor a --connection-verify flag — so cloudCLIs tells what
// each one stands in for and the refusal repeats it. A standsFor that names a flag
// must name one the CLI really has, the flags cloudCLIs denies being the check's own
// list of them, and a message that stands for no flag calls nothing one.
func TestDeniedVariablesNameWhatTheyStandFor(t *testing.T) {
	t.Parallel()

	for _, cli := range cloudCLIs {
		for _, denied := range cli.deniedEnv {
			if denied.standsFor == "" {
				t.Errorf("%s's %s stands in for nothing, want the flag or setting the CLI reads in its place", cli.name, denied.variable)

				continue
			}

			message := environmentRefusal(inventoryGuidePath, 1, denied.variable, denied.standsFor, "export "+denied.variable+"=./x", cli)

			if !strings.Contains(message, "reads in the place of "+denied.standsFor) {
				t.Errorf("the refusal of %s %s is %q, want it to name what the variable stands in for", cli.name, denied.variable, message)
			}

			if !strings.Contains(denied.standsFor, "flag") && strings.Contains(message, "flag") {
				t.Errorf("the refusal of %s %s, which stands in for %q, is %q, want it to call that no flag: the CLI has none of its own",
					cli.name, denied.variable, denied.standsFor, message)
			}

			// A flag the refusal names is one the CLI accepts: gcloud has no
			// --disable-ssl-validation flag, and az has no --ca-bundle.
			if rest, named := strings.CutPrefix(denied.standsFor, "the --"); named {
				flag, _, _ := strings.Cut(rest, " ")

				if flag = "--" + flag; !slices.Contains(cli.deniedFlags, flag) {
					t.Errorf("%s's %s stands in for %s, which is no flag %s has: the flags it denies are %v", cli.name, denied.variable, denied.standsFor, cli.name, cli.deniedFlags)
				}
			}
		}
	}

	// The shared list names what each variable sets, calls nothing a flag, names no
	// single CLI's reference, and holds no variable a CLI's own list holds too, in
	// full or by the prefix match, so a variable has one refusal.
	for _, denied := range deniedEverywhere {
		if denied.standsFor == "" {
			t.Errorf("deniedEverywhere's %s sets nothing, want what it sets", denied.variable)

			continue
		}

		message := sharedEnvironmentRefusal(inventoryGuidePath, 1, denied.variable, denied.standsFor, "export "+denied.variable+"=./x")

		if !strings.Contains(message, "sets "+denied.standsFor) {
			t.Errorf("the refusal of %s is %q, want it to name what the variable sets", denied.variable, message)
		}

		if strings.Contains(message, "flag") {
			t.Errorf("the refusal of %s is %q, want it to call nothing a flag", denied.variable, message)
		}

		for _, cli := range cloudCLIs {
			if strings.Contains(message, cli.reference) {
				t.Errorf("the refusal of %s is %q, want no single CLI's reference: %s's is %s", denied.variable, message, cli.name, cli.reference)
			}

			for _, own := range cli.deniedEnv {
				if own.names(denied.variable) || denied.names(own.variable) {
					t.Errorf("deniedEverywhere's %s and %s's %s overlap, want each variable in one list", denied.variable, cli.name, own.variable)
				}
			}
		}
	}
}

// TestCloudReadDecisions pins the decision each CLI's read commands decide: the
// words the check holds a sequence to and whether it reads. The lists themselves
// are cloudCLIs, the one place a read command is written down, so a new guide
// command is a single edit there. The cases around a read are the ones the lists
// must refuse: a positional argument that ends in a read word, a read that returns
// a secret, a flag that points the CLI elsewhere, a flag spelt as the prefix the
// parser completes, `az rest` with one method, with GET, with two, with an
// abbreviated method flag and with an address beyond the management endpoint, and a
// global flag before the command path, which is no read on purpose.
func TestCloudReadDecisions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		cli   string
		words []string
		verb  string
		read  bool
	}{
		{cli: "aws", words: []string{"ec2", "describe-instances"}, verb: "ec2 describe-instances", read: true},
		{cli: "aws", words: []string{"opensearchserverless", "batch-get-collection", "--ids"}, verb: "opensearchserverless batch-get-collection", read: true},
		{cli: "aws", words: []string{"configservice", "select-resource-config", "--expression", "SELECT 1"}, verb: "configservice select-resource-config", read: true},
		{cli: "aws", words: []string{"ec2", "describe-instances", "--output", "json"}, verb: "ec2 describe-instances", read: true},
		{cli: "aws", words: []string{"ec2", "describe-instances", "--endpoint-url", "https://example.com"}, verb: "ec2 describe-instances --endpoint-url"},
		{cli: "aws", words: []string{"ec2", "describe-instances", "--no-verify-ssl"}, verb: "ec2 describe-instances --no-verify-ssl"},
		{cli: "aws", words: []string{"s3api", "list-buckets", "--ca-bundle=./ca.pem"}, verb: "s3api list-buckets --ca-bundle"},
		{cli: "aws", words: []string{"ec2", "create-tags", "--resources", "i-0123456789abcdef0"}, verb: "ec2 create-tags"},
		{cli: "aws", words: []string{"ec2", "delete-volume", "--volume-id", "vol-0123456789abcdef0"}, verb: "ec2 delete-volume"},
		{cli: "aws", words: []string{"ec2"}, verb: "ec2"},
		{cli: "aws", words: []string{"configservice", "select-aggregate-resource-config"}, verb: "configservice select-aggregate-resource-config"},
		{cli: "aws", words: []string{"secretsmanager", "get-secret-value", "--secret-id", "shop-db"}, verb: "secretsmanager get-secret-value"},
		{cli: "aws", words: []string{"ecr", "get-login-password"}, verb: "ecr get-login-password"},
		{cli: "az", words: []string{"account", "show", "--query", "id"}, verb: "account show", read: true},
		{cli: "az", words: []string{"servicebus", "topic", "subscription", "list", "--namespace-name", "x"}, verb: "servicebus topic subscription list", read: true},
		{cli: "az", words: []string{"graph", "query", "--graph-query", "Resources"}, verb: "graph query", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method=get", "--url=https://management.azure.com/x"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com.example.com/x"}, verb: "rest --url https://management.azure.com.example.com/x"},
		{cli: "az", words: []string{"rest", "--method", "GET", "--url", "https://management.azure.com/x"}, verb: "rest --method GET", read: true},
		{cli: "az", words: []string{"rest", "-m", "get", "--url", "https://management.azure.com/x"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "--uri", "https://management.azure.com/x"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "-u", "https://management.azure.com/x"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "--url"}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "as", "well."}, verb: "rest --method get", read: true},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "evil"}, verb: "rest --url evil"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://example.com/x"}, verb: "rest --url https://example.com/x"},
		{cli: "az", words: []string{"rest", "--method", "get", "--uri", "https://example.com/x"}, verb: "rest --uri https://example.com/x"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "--resource", "https://graph.microsoft.com"}, verb: "rest --resource"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "--headers", "x=y"}, verb: "rest --headers"},
		{cli: "az", words: []string{"rest", "--method", "post", "--body", "{}", "--url", "https://management.azure.com/x"}, verb: "rest --body"},
		{cli: "az", words: []string{"rest", "-mpost", "--url", "https://management.azure.com/x"}, verb: "rest -mpost"},
		{cli: "az", words: []string{"rest", "-m=post", "--url", "https://management.azure.com/x"}, verb: "rest -m=post"},
		{cli: "az", words: []string{"rest", "--meth", "put", "--url", "https://management.azure.com/x"}, verb: "rest --meth"},
		// A shortened URL flag is refused rather than read, as the method flag's
		// abbreviations are: `--ur` is a prefix of --url and of --url-parameters,
		// and `--u` of --uri and --uri-parameters, so what the Azure CLI completes
		// it to is nothing the check can rely on. A shortened flag is refused on
		// the management endpoint too.
		{cli: "az", words: []string{"rest", "--method", "get", "--ur", "https://example.com/x"}, verb: "rest --ur"},
		{cli: "az", words: []string{"rest", "--method", "get", "--ur", "https://management.azure.com/x"}, verb: "rest --ur"},
		{cli: "az", words: []string{"rest", "--method", "get", "--u", "https://example.com/x"}, verb: "rest --u"},
		{cli: "az", words: []string{"rest", "--method", "get", "--ur=https://example.com/x"}, verb: "rest --ur"},
		// A short URL flag with its value run on is refused as the method flag's
		// run-on forms are: `-uhttps://example.com/x` is no `-u` with a value the
		// check reads, so it is held to the endpoint rule nowhere. A run-on form is
		// refused on the management endpoint too, as `--ur` is.
		{cli: "az", words: []string{"rest", "--method", "get", "-uhttps://example.com/x"}, verb: "rest -uhttps://example.com/x"},
		{cli: "az", words: []string{"rest", "--method", "get", "-uhttps://management.azure.com/x"}, verb: "rest -uhttps://management.azure.com/x"},
		// `-b` is az rest's short alias of the denied --body, so it is refused
		// inside an az rest sequence — with a value of its own or run on, as the
		// method flag is — and nowhere else, since -b is a common short flag of
		// other commands.
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "-b", "x"}, verb: "rest -b"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "-bx"}, verb: "rest -bx"},
		// -b is refused inside an az rest sequence only: it is a common short flag
		// of other commands, and storage account list reads with it.
		{cli: "az", words: []string{"storage", "account", "list", "-b", "x"}, verb: "storage account list", read: true},
		// A truncation of --method that carries its value inline is refused as the
		// split truncation is: `--meth=put` is no --method=put the check reads.
		{cli: "az", words: []string{"rest", "--method", "get", "--meth=put", "--url", "https://management.azure.com/x"}, verb: "rest --meth"},
		{cli: "az", words: []string{"rest", "--method=post", "--url", "https://management.azure.com/x"}, verb: "rest --method post"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "--method", "post"}, verb: "rest --method get post"},
		{cli: "az", words: []string{"rest", "--url", "https://management.azure.com/x"}, verb: "rest"},
		{cli: "az", words: []string{"group", "delete", "--name", "shop-web"}, verb: "group delete"},
		{cli: "az", words: []string{"vm", "create", "--name", "shop-web"}, verb: "vm create"},
		{cli: "az", words: []string{"vm", "delete", "show"}, verb: "vm delete show"},
		{cli: "az", words: []string{"storage", "account", "keys", "list"}, verb: "storage account keys list"},
		{cli: "az", words: []string{"keyvault", "secret", "show"}, verb: "keyvault secret show"},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "--project=x"}, verb: "compute instances list", read: true},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "shop-web"}, verb: "compute instances list shop-web", read: true},
		{cli: "gcloud", words: []string{"asset", "search-all-resources", "--scope=projects/x"}, verb: "asset search-all-resources", read: true},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "--impersonate-service-account", "sa@example-project.iam.gserviceaccount.com"}, verb: "compute instances list --impersonate-service-account"},
		{cli: "gcloud", words: []string{"compute", "instances", "delete", "list"}, verb: "compute instances delete list"},
		{cli: "gcloud", words: []string{"compute", "instances", "delete", "shop-web"}, verb: "compute instances delete shop-web"},
		{cli: "gcloud", words: []string{"compute", "instances", "create", "shop-web"}, verb: "compute instances create shop-web"},
		// A denied flag spelt as a prefix the CLIs' parsers complete, and the flags
		// that point a CLI at input of the caller's choosing.
		{cli: "aws", words: []string{"ec2", "describe-instances", "--endpoint", "https://example.com"}, verb: "ec2 describe-instances --endpoint"},
		{cli: "aws", words: []string{"ec2", "describe-instances", "--cli-input-json", "./shop.json"}, verb: "ec2 describe-instances --cli-input-json"},
		{cli: "aws", words: []string{"ec2", "describe-instances", "--cli-input-yaml", "./shop.yaml"}, verb: "ec2 describe-instances --cli-input-yaml"},
		// A single quote is no field separator, so a denied flag or an az rest flag
		// reaches reads with the quote still on it, and reads trims it.
		{cli: "aws", words: []string{"ec2", "describe-instances", "--no-verify-ssl'"}, verb: "ec2 describe-instances --no-verify-ssl"},
		{cli: "aws", words: []string{"ec2", "describe-instances", "'--endpoint-url'", "https://example.com"}, verb: "ec2 describe-instances --endpoint-url"},
		{cli: "az", words: []string{"rest", "--method", "get", "'--url'", "https://example.com/x"}, verb: "rest --url https://example.com/x"},
		{cli: "az", words: []string{"rest", "'--method'", "post", "--url", "https://management.azure.com/x"}, verb: "rest --method post"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "--resou", "https://graph.microsoft.com"}, verb: "rest --resou"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "--head", "x=y"}, verb: "rest --head"},
		{cli: "az", words: []string{"rest", "--method", "get", "--url", "https://management.azure.com/x", "--bod", "{}"}, verb: "rest --bod"},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "--impersonate", "sa@example-project.iam.gserviceaccount.com"}, verb: "compute instances list --impersonate"},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "--flags-file", "./flags.yaml"}, verb: "compute instances list --flags-file"},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "--access-token-file", "./token"}, verb: "compute instances list --access-token-file"},
		{cli: "gcloud", words: []string{"compute", "instances", "list", "--configuration", "shop"}, verb: "compute instances list --configuration"},
		// The aws profile is gcloud's configuration (issue #728): a profile can
		// carry an endpoint_url or a ca_bundle, so a read that runs one is held to
		// the flag, in full or as the prefix aws's parser completes.
		{cli: "aws", words: []string{"ec2", "describe-instances", "--profile", "shop"}, verb: "ec2 describe-instances --profile"},
		{cli: "aws", words: []string{"ec2", "describe-instances", "--prof", "shop"}, verb: "ec2 describe-instances --prof"},
		// A global flag before the command path is no read on purpose: a parser
		// that reads the path past a flag could be run past a denied one.
		{cli: "aws", words: []string{"--output", "json", "ec2", "describe-instances"}, verb: ""},
	}

	for _, tc := range tests {
		t.Run(tc.cli+" "+strings.Join(tc.words, " "), func(t *testing.T) {
			t.Parallel()

			cli, ok := cloudCLIByName(tc.cli)
			if !ok {
				t.Fatalf("%q is no CLI this check knows, want one of the guide's: %v", tc.cli, cloudCLIs)
			}

			verb, read := cli.reads(tc.words)

			if verb != tc.verb || read != tc.read {
				t.Errorf("%s %s reads as (%q, %t), want (%q, %t)",
					tc.cli, strings.Join(tc.words, " "), verb, read, tc.verb, tc.read)
			}
		})
	}
}

// fieldScan is what one text's field scan found: how many CLI-name fields each
// CLI's read commands accepted, and a problem for every field sequence they
// refused. The counts are what the floors hold.
type fieldScan struct {
	// accepted counts the CLI-name fields reads accepted, per CLI name.
	accepted map[string]int
	// problems are the lines the scan refuses, in the text's order.
	problems []string
}

// scanText runs the read-only check over every line of a text: the guide's, or a
// program's. It is the check's one mechanism, and it trusts no Markdown and no
// shell reading: every line is split into fields wherever it sits. A denied flag or
// variable is refused on its line before any field sequence is read, so the line is
// reported once; a denied flag's truncation is refused text-wide only when no field
// sequence on its line refuses it. A line break is a line break: `\r\n` becomes
// `\n` and a lone `\r` too, as CommonMark reads them, so a command the text wraps
// with either arrives as the two lines it is.
func scanText(file, text string) fieldScan {
	physical := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")

	scan := fieldScan{accepted: make(map[string]int)}
	scan.problems = fenceLabelProblems(file, physical)

	lines := joinContinuations(physical)

	for at, line := range lines {
		problem, denied, truncated := deniedToken(file, line)
		if denied && !truncated {
			scan.problems = append(scan.problems, problem)

			continue
		}

		before := len(scan.problems)

		scanLine(&scan, file, lines, at, line)

		// A truncation no field sequence on the line refused, because the line
		// names no CLI or the flag stands outside every sequence, is refused
		// text-wide, as its full name is.
		if truncated && len(scan.problems) == before {
			scan.problems = append(scan.problems, problem)
		}
	}

	return scan
}

// scanLine reads every field sequence of one logical line that a CLI's name opens,
// counting the reads it accepts and adding a problem for every sequence it refuses.
func scanLine(scan *fieldScan, file string, lines []logicalLine, at int, line logicalLine) {
	fields := lineFields(line.text)

	for i, field := range fields {
		name := cliNameField(field)
		if name == "" {
			continue
		}

		cli, known := cloudCLIByName(name)
		if !known {
			continue
		}

		words := fields[i+1:]

		// A line that ends at its last field takes the next line's fields as
		// the sequence's continuation, whether or not the words so far read:
		// the words after a command path are positionals, so prose appended to
		// a read changes nothing, while a denied flag or a second method the
		// text wraps onto the line is read where it belongs. A next line whose
		// first field names a CLI is that CLI's own command, not this one's
		// continuation: the text wrote two commands, one per line.
		if next, ok := continuationOf(lines, at, line.text, fields); ok {
			words = append(slices.Clone(words), continuationFields(next.text)...)
		}

		// The words bash hands the CLI, every single quote removed: the check
		// reads them, and the refusal names them.
		words = unquotedWords(words)

		if len(words) == 0 {
			// A bare mention: the name stands alone on its line, as the
			// guide's JSON writes `"source": "aws",`, whose comma ends the
			// mention rather than the array below it.
			continue
		}

		// An empty first word is the empty argument a `''` after the name
		// unquotes to, no bare mention: path.Base gives `.` for it, one of
		// guideBareMentions, so it is read as the CLI's first argument and the
		// sequence is held to the command path that starts with it, which no
		// read has. The check fails closed: `aws '' ec2 describe-instances` is
		// refused too, rather than read with the empty word skipped.
		if words[0] != "" && slices.Contains(guideBareMentions, path.Base(words[0])) {
			continue
		}

		held, read := cli.reads(words)
		if read {
			scan.accepted[name]++

			continue
		}

		scan.problems = append(scan.problems, refusal(file, line.number, name, words, held))
	}
}

// refusal is the problem a CLI-name field and the fields after it get when they
// are no read: the file and the line, the command as the scan read it, what the
// check held it to, and the reference the CLI's read commands come from.
func refusal(file string, number int, name string, fields []string, held string) string {
	cli, _ := cloudCLIByName(name)

	return fmt.Sprintf("%s:%d: %s is not a read the guide may name (CLAUDE.md rule 1): cloudCLIs holds it to %q, and of %s the check reads only an exact command path, `az rest` as one GET of the management endpoint, and no denied flag; cloudCLIs lists the read commands of %s, and their reference, at %s",
		file, number, strings.TrimSpace(name+" "+strings.Join(fields, " ")), held, cli.name, cli.name, cli.reference)
}

// deniedFlagRefusal is the problem a line that names a denied flag gets: the flag
// does what it does wherever it stands, whether or not the line names the CLI.
func deniedFlagRefusal(file string, number int, flag, text string, cli cloudCLI) string {
	return fmt.Sprintf("%s:%d: %s is a flag %s denies wherever it stands, on a line of its own or on the line an argument before it wraps onto, so the line %q is no read the guide may name (CLAUDE.md rule 1); cloudCLIs lists the read commands of %s, the flags it denies and their reference at %s",
		file, number, flag, cli.name, text, cli.name, cli.reference)
}

// environmentRefusal is the problem a line that sets a denied variable gets: the
// variable does what the denied flag or setting it stands in for does, wherever the
// line stands and whether or not it names the CLI.
func environmentRefusal(file string, number int, variable, standsFor, text string, cli cloudCLI) string {
	return fmt.Sprintf("%s:%d: %s is a variable %s reads in the place of %s, and a denied variable is refused wherever it stands, whether or not its line names the CLI, so the line %q is no read the guide may name (CLAUDE.md rule 1); cloudCLIs lists the read commands of %s, the variables it denies and their reference at %s",
		file, number, variable, cli.name, standsFor, text, cli.name, cli.reference)
}

// sharedEnvironmentRefusal is the problem a line that sets a variable of
// deniedEverywhere gets: the cloud CLIs may each read it, so the refusal names no
// single CLI and no CLI's reference.
func sharedEnvironmentRefusal(file string, number int, variable, standsFor, text string) string {
	return fmt.Sprintf("%s:%d: %s is a variable the cloud CLIs may read, and it sets %s; a denied variable is refused wherever it stands, whether or not its line names a CLI, so the line %q is no read the guide may name (CLAUDE.md rule 1); deniedEverywhere lists the variables denied for every CLI and why",
		file, number, variable, standsFor, text)
}

// subcommandPath returns the words of a sequence that name its command groups and
// its command, up to its first flag: `az servicebus queue list --namespace-name x`
// has the path servicebus, queue, list.
func subcommandPath(words []string) []string {
	for i, word := range words {
		if strings.HasPrefix(word, "-") {
			return words[:i]
		}
	}

	return words
}

// logicalLine is one line of a text after the lines a trailing `\` continues have
// been joined onto it, with the 1-based number of the physical line it starts on.
type logicalLine struct {
	number int
	text   string
}

// joinContinuations joins every line a trailing `\` continues onto the line it
// continues: a denied flag or a second `az rest --method` on a continuation line
// then stands in the sequence it belongs to.
func joinContinuations(lines []string) []logicalLine {
	var joined []logicalLine

	for at := 0; at < len(lines); at++ {
		line := logicalLine{number: at + 1, text: lines[at]}

		for endsWithContinuation(line.text) {
			line.text = strings.TrimSuffix(strings.TrimRight(line.text, " \t"), "\\")
			at++

			if at == len(lines) {
				break
			}

			line.text += " " + lines[at]
		}

		joined = append(joined, line)
	}

	return joined
}

// endsWithContinuation reports whether a line ends with the backslash that
// continues it on the next one, white space aside.
func endsWithContinuation(line string) bool {
	return strings.HasSuffix(strings.TrimRight(line, " \t"), "\\")
}

// continuationFields returns the fields of a line that continues the one above it:
// its blockquote marker, its comment marker and its indentation are no part of the
// command the line goes on with.
func continuationFields(line string) []string {
	return lineFields(strings.TrimLeft(line, " \t>#"))
}

// endsWithLastField reports whether a line's text ends at its last field, rather
// than in punctuation or a closing quote: it is the guard a wrapped command needs,
// so the guide's `"source": "aws",` does not read the array below it as a command,
// while a line that ends at `az servicebus topic` reads `subscription list` as its
// continuation.
func endsWithLastField(text string, fields []string) bool {
	if len(fields) == 0 {
		return false
	}

	return strings.HasSuffix(strings.TrimRight(text, " \t\\"), fields[len(fields)-1])
}

// continuationOf returns the line that continues a line's field sequence, and
// whether there is one: the line after it, unless the first field that line's own
// scan sees names a CLI. A first field that names a CLI belongs to that CLI's own
// sequence, so the two `az rest` reads the text gives a line each stay apart, while
// `aws` on a line and `ec2 create-tags` on the next are one command the text wrapped.
// The cut is decided on the field the next line's own scan sees, not on the
// continuation fields: a comment or blockquote marker is no part of the command, but
// `#aws` is one field that names no CLI, so the line it opens is no command of its
// own and goes on with this one.
func continuationOf(lines []logicalLine, at int, text string, fields []string) (logicalLine, bool) {
	if at+1 >= len(lines) || !endsWithLastField(text, fields) {
		return logicalLine{}, false
	}

	next := lines[at+1]

	if nextFields := lineFields(next.text); len(nextFields) > 0 && cliNameField(nextFields[0]) != "" {
		return logicalLine{}, false
	}

	return next, true
}

// guideBareMentions are the words today's guide and programs write after a cloud
// CLI's name when they name the CLI and run no command. A bare mention is narrow on
// purpose: a CLI name followed by any other word fails the check rather than passing
// as prose, so a command the scan could not read cannot hide behind one. Each word
// is here for a line of today's text:
//
//   - ".", the full stop after the directory the guide empties: `rm -r inventories/aws`.
//   - "CLI", aws.jq's first line: "the read-only aws CLI calls".
//   - "a", the guide's note on the projections: "`--query` for `aws` and `az`, a `--format`".
//   - "and", the same sentence: "for `aws` and `az`".
//   - "call", its note on the quiet flag: "Every `gcloud` call above carries `--quiet`".
//   - "calls", azure.jq's and gcp.jq's first lines: "the read-only az calls".
//   - "gcp", the guide's source table: "`aws`, `gcp` or `azure` here".
//   - "or", the guide's requirements: "the provider's CLI (`aws` version 2, `gcloud`, or `az` …)".
//   - "pages", the note on the regions, which wraps after the name: "the gcloud
//     pages document no "all regions" value for them".
//   - "so", the note on the projections: "for `gcloud`), so it runs once".
//   - "version", the requirements line: "`aws` version 2".
//   - "with", the requirements line: "`az` with the `resource-graph` extension".
//   - "writes", gcp.jq's last comment: "as gcloud writes a string".
var guideBareMentions = []string{
	".", "CLI", "a", "and", "call", "calls", "gcp", "or", "pages", "so", "version", "with", "writes",
}

// lineFieldSeparators are the characters the field scan splits a line into fields
// on: white space, the double quote, the backtick, `$`, the shell's braces,
// parentheses and operators, `=` and `,`, and the backslash. A single quote is no
// separator: the guide's programs write a possessive through one — gcp.jq's
// "gcloud's" — so it splits no word, and cliNameField removes every single quote
// in the field, as bash does.
const lineFieldSeparators = " \t\r\f\v`\"$(){};|&<>=,\\"

// lineFields returns the fields of a line, in the line's order.
func lineFields(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool {
		return strings.ContainsRune(lineFieldSeparators, r)
	})
}

// cliNameField returns the cloud CLI's name a field names, and "" for a field that
// names none: the field without its single quotes, its last path element,
// so `/usr/local/bin/aws` and `bash -c 'aws …'` name aws, and no name for a field
// that ends in a path separator, which names a directory — the guide's
// `inventories/aws/` is no invocation.
func cliNameField(field string) string {
	field = unquoted(field)
	if field == "" || strings.HasSuffix(field, "/") {
		return ""
	}

	name := path.Base(field)
	if !isCloudCLIName(name) {
		return ""
	}

	return name
}

// isCloudCLIName reports whether the word is one of the three cloud CLIs' names.
func isCloudCLIName(word string) bool {
	return slices.ContainsFunc(cloudCLIs, func(cli cloudCLI) bool { return cli.name == word })
}

// guideFenceLanguages are the labels the guide's fences may carry: the shell
// languages its command blocks are written in, the prose languages of its samples,
// and no label at all. A label on neither list fails the check, so a block in a
// language the scan knows nothing of is a deliberate edit here — the scan reads
// every fence's lines whatever the label, but a new language is worth a look.
var guideFenceLanguages = []string{"", "bash", "console", "json", "sh", "shell", "text", "zsh"}

// fenceLabelProblems returns a problem for every fence opener whose label is on no
// list of the guide's fence languages.
func fenceLabelProblems(file string, lines []string) []string {
	var problems []string

	for at, line := range lines {
		label, opens := fenceLabel(line)
		if !opens || slices.Contains(guideFenceLanguages, label) {
			continue
		}

		problems = append(problems, fmt.Sprintf("%s:%d: the fence is labelled %q, which is on no list of the guide's fence languages (%s), so a block the scan knows no language of could hold commands: label it as the shell text it is, or add its language to guideFenceLanguages on purpose",
			file, at+1, label, strings.Join(guideFenceLanguages, ", ")))
	}

	return problems
}

// fenceLabel returns the first word of a fence's info string and whether the line
// opens a fence: a run of at least three backticks or tildes, indented by at most
// three spaces, and — for a backtick fence — an info string with no backtick, as
// CommonMark has it.
func fenceLabel(line string) (string, bool) {
	if len(line)-len(strings.TrimLeft(line, " ")) > 3 {
		return "", false
	}

	line = strings.TrimRight(line, " \t\r")

	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return "", false
	}

	run := 0

	for run < len(line) && line[run] == line[0] {
		run++
	}

	if run < 3 {
		return "", false
	}

	info := strings.TrimSpace(line[run:])
	if line[0] == '`' && strings.ContainsRune(info, '`') {
		return "", false
	}

	return leadingWord(info), true
}

// leadingWord returns the first word of a text, "" for a text with no word.
func leadingWord(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}

	return fields[0]
}

// shippedProgram is one program or script in the guide's programs directory,
// with its field scan and its path relative to the repository root.
type shippedProgram struct {
	path string
	scan fieldScan
}

// shippedPrograms returns the programs and scripts the guide ships, each
// scanned for cloud CLI names. The inventory scripts (PRD #828) run the guide's
// own commands, so they are read here as the programs are; the scan refuses no
// script whose commands are reads. It fails the test for any other file beside
// them: a script added there holds commands this check must read, so it has to
// be read here on purpose rather than skipped.
func shippedPrograms(t *testing.T) []shippedProgram {
	t.Helper()

	matches, err := filepath.Glob(filepath.Join(theRepositoryRoot(t), filepath.FromSlash(guideProgramsDirectory), "*"))
	if err != nil {
		t.Fatalf("glob %s: %v", guideProgramsDirectory, err)
	}

	var programs []shippedProgram

	for _, match := range matches {
		name := filepath.Base(match)

		switch filepath.Ext(name) {
		case ".jq", ".sh":
		default:
			t.Errorf("%s holds %s, which is neither a .jq program nor a .sh inventory script: a script beside the programs holds cloud CLI commands this check does not read, so extend shippedPrograms to read it", guideProgramsDirectory, name)

			continue
		}

		programPath := guideProgramsDirectory + name
		scan := scanText(programPath, string(readRepositoryFile(t, programPath)))

		for _, problem := range scan.problems {
			t.Error(problem)
		}

		programs = append(programs, shippedProgram{path: programPath, scan: scan})
	}

	return programs
}
