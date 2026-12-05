// Command inventoryscripts generates the per-source inventory scripts (PRD
// #828 decision 3, ADR 0056): docs/guide/inventory/shift2eu-inventory-<source>.sh,
// mode 0755, from the bash blocks of the inventory guide,
// docs/guide/inventory.md, and the source's jq program,
// docs/guide/inventory/<source>.jq, which each script embeds byte for byte as a
// quoted heredoc (decision 2).
//
//	go run ./ci/inventoryscripts [-root <module root, default .>]
//
// Each collect command after the section's setup command becomes one or more
// steps, each a function step_<n> named by the command's comment or by the
// first file under $out it writes, its top-level statements one after the
// other and called as `run_step step_<n> <name>`, which runs it in a subshell
// with pipefail and an ERR trap, so a failed step is reported and the run
// goes on (issue #848): a loop that stands as a statement runs in a subshell
// of its own, so it goes on after a failed call, and a command substitution
// assigned to a variable opens with in_assignment, so the trap sees its
// failure only through the assignment's status, under bash 3.2 as under
// bash 5. run_step shows a step's captured stderr through show_err, which
// replaces its control characters and its bidi controls (U+061C,
// U+200E-U+200F, U+202A-U+202E, U+2066-U+2069) and line format characters
// (U+2028-U+2029) with ? (issue #884), so a CLI's error text forges no line
// and reorders none; the invisible format characters, which reorder nothing,
// are kept. The calls outside a step, the sign-in checks, AWS's --region all
// regions read and its jq, and the build's jq, run through show_call, which
// captures their stderr and shows it through show_err the same way
// (issue #887). A statement that starts with the source's CLI, after a
// command's first, starts a step of its own. A command that only assigns a
// variable, or that reads one an earlier command assigned, runs in that
// earlier command's step, chained after it, since a step's subshell keeps no
// variable for the next; a command that only defines functions makes no step
// and is defined once at the script's top level. A command whose comment
// starts `# Optional` runs only with --with-optional. In the GCP script every
// gcloud call of a step in command position but the Cloud Asset listing runs
// behind the script's api_read (issue #871), written as api_read <service>
// gcloud <group> ...: the service is the API the call needs, from its command
// group through the GCP table (gcpGroupServices). api_read reports a JSON
// call whose API is not enabled in the project, when the answer names that
// same service and this project and the run's asset listing holds none of
// that API's resources, as none collected, in one line run_step shows at
// once, instead of failing the step; the generator refuses a step that runs
// the CLI outside command position, a wrapped call whose group the table
// names no API for, and a helper function that calls the CLI, which the
// wrapper could not cover. That refusal reads the CLI's plain word: it does
// not see a spelling that names the CLI in other bytes, such as 'gcloud'
// quoted, a variable holding the name ("$VAR"), or a call inside sh -c '...',
// some of which test/site's read-only scan also names for itself (its
// "Residuals" list). The setup command is held by its exact text and the
// Build command by its shape, and the generator fails, naming the heading,
// when either changes, when a command holds shell it cannot split or no
// statement, or, naming the program, when a jq program holds the heredoc's
// delimiter line. It writes nothing unless every script generates. It writes
// the AWS, GCP and Azure scripts (milestones 1 and 2) from one template
// (template.go), each source's file holding only what its source does
// differently: its help, the option naming what is collected, its tool check,
// its sign-in and its collect loop.
//
// make inventory-scripts runs it. The scripts are committed, and a test fails
// when one is not what the generator writes from the current guide and
// programs. It splits the guide through ci/internal/inventoryguide, the library
// ci/sitebuild shares, so the site's inventory page and the scripts read the
// same commands.
//
// It is CI tooling, no part of the product: a main package, which nothing
// imports, held by the strict depguard rule inventory-scripts-main to named
// standard packages and the guide library, and by the forbidigo group
// inventory-scripts-env, which refuses every read of the environment. It reads
// the guide and the programs and writes the scripts under -root; it constructs
// no adapter, runs no process and opens no connection.
package main
