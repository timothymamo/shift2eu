// Runs pi's env-printing refusal against tool calls instead of reading it (CLAUDE.md
// rule 3, ADR 0044, issue #662's second review, finding S1).
//
// The static pins in pienvdeny_test.go hold the extension's text and its pattern
// list as data, and they cannot say whether a call is refused: a check for the
// name of a file is satisfied by a comment that names it, and a branch that reads
// the wrong field refuses nothing. This file therefore loads the extension as pi
// does and hands its `tool_call` handler the calls below, through the same node
// the load check uses (pienvdenyload_test.go).
//
// The calls are the ones round 3's review left open for the App's token file (finding
// S1), which agents-host's tooling writes to ~/.config/shift2eu/agents-app-token in
// the VM and the gh wrapper reads (ADR 0031): every agent pushes with that one GitHub
// credential, so a file tool pointed at it, at the folder that holds it, or at an
// ancestor a grep or find walks through hands the token over, exactly as a read of
// the deck's daemon.env does. Reading the repository stays allowed.
//
// A search *pattern* is not a way in, and refusing one stops real work (round 3's
// review, finding S1): `grep` with a pattern names text to look for in the tree it is
// pointed at, never a file to open, and `find` with a pattern names the names the walk
// under its path reports. From the repository, both read the repository's own files
// and nothing under the home directory, so a pattern naming the App's files is
// allowed there. A `glob` is no second way in either (issue #691):
// it only filters the names of the files the walk reaches, so it opens nothing the
// walk would not report anyway; where the walk goes is its `path`, and a path that is
// the folder, under it, or an ancestor of it is still refused, as is a `path` naming
// the App's file or folder.
//
// A symlink is the second blind spot (issue #957's round 3 audit, finding Q): the
// extension read the path's own text, so a write through a link to a refused directory
// reached it under a path naming none of it. The cases of the go env file and of the
// systemd user paths therefore make their links in the fake home and write through them,
// and one link to an ordinary directory pins the write the check must still allow.
//
// Round 4's review and audit (findings X, AF and AH of issue #957) took that check to the
// links it did not follow: node's realpathSync stops at the first component that does not
// exist, so a link whose target dangles was read as its own text; a loop at a guarded
// directory threw, and the handler's catch-all made it a refusal of every write of the
// session; and a home directory that is itself a link was read by its own text alone. A
// dangling link's target is now followed by hand, a guarded spelling that cannot be
// resolved is read by that text alone, and a link that cannot be followed at all is
// refused with the handler's failure reason rather than allowed.
//
// Round 5 of that audit followed the same walk one level further (finding AJ): a dangling link's relative target was
// resolved against the link's own directory, which may itself be reached through a link, while the kernel resolves it
// against the directory the link really sits in - so a directory link into ~/.config and a dangling `../go/env` inside
// it carried the write to a path no guarded spelling names. The relative target is resolved against the resolved
// directory now, and a chain of 41 dangling links - one more than the check follows - is refused with the handler's
// failure reason (finding AO, ADR 0044).
//
// The extension reads the home directory with node's homedir(), which is the HOME
// this test hands node: the fake home is an empty directory of this test's own, so
// nothing here opens a real token file (CLAUDE.md rule 3). node's own environment is
// built here name by name, never inherited.
//
// Round 6 of that audit closed the last step of the same walk (finding M1): a dangling link's target was normalised
// lexically, so `x/../go/env`, where `x` is a link to ~/.config/a, was read as ~/go/env beside the link, while the
// kernel follows `x` first and then climbs out of the directory it reaches - ~/.config/go/env. The target is resolved
// component by component now, and the links of that shape are refused where the ones that climb into an ordinary path
// stay allowed.
package architecture_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// piToolCallScript drives the extension's `tool_call` handler with the calls of the
// document at process.argv[2], and writes what the handler decided, one entry per
// call, as JSON. The extension is imported as pi imports it, and its default export
// is called with a stand-in for pi that keeps the handlers it registers.
//
// Nothing here decides anything: a call the handler allows is reported as blocked
// false, a refusal as blocked true with its reason, and a handler that throws is
// reported with what it threw, since a guard that throws on a call refuses that call
// and a guard that silently does nothing is the failure these cases exist for.
const piToolCallScript = `
const { pathToFileURL } = await import("node:url");
const { readFileSync } = await import("node:fs");

const doc = JSON.parse(readFileSync(process.argv[2], "utf8"));
const extension = await import(pathToFileURL(process.argv[1]).href);
if (typeof extension.default !== "function") {
	console.error("the extension exports no function as its default export");
	process.exit(1);
}

const handlers = new Map();
extension.default({ on(name, handler) { handlers.set(name, handler); } });

const decide = handlers.get("tool_call");
if (typeof decide !== "function") {
	console.error("the extension hooks no tool_call handler");
	process.exit(1);
}

const decisions = [];
for (const call of doc.calls) {
	let decision;
	try {
		decision = await decide({ toolName: call.toolName, input: call.input }, { cwd: doc.cwd });
	} catch (err) {
		decisions.push({ blocked: false, thrown: String((err && err.message) || err) });
		continue;
	}
	decisions.push({
		blocked: Boolean(decision && decision.block),
		reason: decision && decision.reason ? String(decision.reason) : "",
		thrown: "",
	});
}

process.stdout.write(JSON.stringify(decisions));
`

// The App's file, as agents-host's tooling leaves it under the VM user's home: the folder and the file name the
// refusal has to know (ADR 0031). They are spelled here rather than built from the file
// path, because the extension compares the paths pi is given, and a tilde path carries these separators whichever
// platform the tests run on.
const (
	shift2euConfigFolder = ".config/shift2eu"
	shift2euAppFile      = "agents-app-token"

	// appTokenFileStem is the prefix both files of that folder share, as a search pattern
	// writes it to find either of them.
	appTokenFileStem = "agents-app"

	// appFolderPattern is the folder as a pattern names it: the escaped dot a regular
	// expression needs. A pattern is text to look for, so this is not a path to refuse.
	appFolderPattern = `\.config/shift2eu`
)

// piToolCall is one call handed to the extension: the tool's name and the input pi
// passes it, field by field, exactly as the tool's own schema takes it.
type piToolCall struct {
	ToolName string            `json:"toolName"`
	Input    map[string]string `json:"input"`
}

// piEnvDenyUniqueCalls fails the test when calls holds the same call twice (issue #815): a table of calls the
// extension is handed is a list of behaviours, so a call written again pins nothing the first one did not while it
// costs the extension a second run. Two calls are the same when the tool's name and every field pi hands it are the
// same, which is the call the extension decides.
func piEnvDenyUniqueCalls(t *testing.T, table string, calls []piToolCall) {
	t.Helper()

	seen := make(map[string]struct{}, len(calls))

	for _, call := range calls {
		key, err := json.Marshal(call)
		if err != nil {
			t.Fatalf("encode the call %s of %v for %s: %v", call.ToolName, call.Input, table, err)
		}

		if _, ok := seen[string(key)]; ok {
			t.Errorf("the table of %s holds the call %s of %v twice: a repeated call pins nothing the first one did not, and a later removal may drop the call the other one covers (issue #815)", table, call.ToolName, call.Input)

			continue
		}

		seen[string(key)] = struct{}{}
	}
}

// piToolCallDecision is what the extension answered for one call: whether it blocked
// it, the reason it gave, and what its handler threw, if anything.
type piToolCallDecision struct {
	Blocked bool   `json:"blocked"`
	Reason  string `json:"reason"`
	Thrown  string `json:"thrown"`
}

// TestPiEnvDenyExtensionRefusesTheAppTokenFolderOfFileTools pins the App's token
// file against pi's file tools: the file itself, the folder under the home directory
// that holds it, anything else in that folder, and a grep or find pointed at the
// folder, into it or at an ancestor of it are all refused; a search pattern that names
// them is not, and neither is a glob, which only filters the names the walk reports,
// nor is the repository's own script of that name, since it mints the token and holds
// none (issue #662, finding S1; issue #691).
func TestPiEnvDenyExtensionRefusesTheAppTokenFolderOfFileTools(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	tokenFile := filepath.Join(home, filepath.FromSlash(shift2euConfigFolder), shift2euAppFile)

	cases := []struct {
		name string
		call piToolCall
		// refused is whether the extension has to block the call.
		refused bool
	}{
		// The token file, by the tilde pi resolves and by the absolute path node
		// resolves it to: the extension resolves a file tool's path the way pi does,
		// so the two spellings are one file.
		{
			name:    "read the App's token file by the tilde path",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": "~/" + shift2euConfigFolder + "/" + shift2euAppFile}},
			refused: true,
		},
		{
			name:    "read the App's token file by its absolute path",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": tokenFile}},
			refused: true,
		},
		{
			name:    "read the App's token file by a file:// URL",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": "file://" + tokenFile}},
			refused: true,
		},
		// The folder itself, which a read of it or a grep of it walks.
		{
			name:    "read the folder that holds the App's token",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": "~/" + shift2euConfigFolder}},
			refused: true,
		},
		{
			name:    "read the folder that holds the App's token, with a trailing slash",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": "~/" + shift2euConfigFolder + "/"}},
			refused: true,
		},
		{
			// The file the refresh writes beside the token, which leads to the token as
			// surely as the token itself: the folder is refused whole.
			name:    "read another file of that folder",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": filepath.Join(home, filepath.FromSlash(shift2euConfigFolder), "agents-app-identity")}},
			refused: true,
		},
		// The folder refused by the spellings a path carries, wherever that path
		// resolves (issue #662, finding S1; issue #691): these two are relative to the
		// repository, so neither is the folder under the home directory, under
		// anything in it or above it, and only a check of the path's text refuses
		// them. A path naming the folder is refused as a path naming the home
		// directory's folder is, since the two spell the same place to a reader and a
		// path built at run time can carry either.
		{
			name:    "read the App's token file by a path spelling the folder with a doubled separator",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": "docs/x/.config//shift2eu/" + shift2euAppFile}},
			refused: true,
		},
		{
			name:    "read a path spelling the App's folder with a dot segment",
			call:    piToolCall{ToolName: "read", Input: map[string]string{"path": "docs/x/.config/./shift2eu"}},
			refused: true,
		},
		// grep and find read the contents of the tree they are pointed at, so the
		// folder, an ancestor of it and a pattern that names it are each a way in.
		{
			name:    "grep a file of the folder that holds the App's token",
			call:    piToolCall{ToolName: "grep", Input: map[string]string{"path": "~/" + shift2euConfigFolder + "/" + shift2euAppFile, "pattern": "token"}},
			refused: true,
		},
		{
			name:    "grep the folder that holds the App's token",
			call:    piToolCall{ToolName: "grep", Input: map[string]string{"path": "~/" + shift2euConfigFolder, "pattern": "token"}},
			refused: true,
		},
		{
			name:    "grep ~/.config, an ancestor of that folder",
			call:    piToolCall{ToolName: "grep", Input: map[string]string{"path": "~/.config", "pattern": "token"}},
			refused: true,
		},
		{
			name:    "grep the home directory, an ancestor of that folder",
			call:    piToolCall{ToolName: "grep", Input: map[string]string{"path": "~", "pattern": "token"}},
			refused: true,
		},
		{
			// A pattern is text the walk looks for, not a file it opens: refusing
			// the search would stop an agent reading what the repository says.
			name: "grep of the repository with a pattern naming the token file",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"path": root, "pattern": shift2euAppFile}},
		},
		{
			name: "grep of the repository, with no path, with a pattern naming the token file",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"pattern": shift2euAppFile}},
		},
		{
			name: "grep of the repository with the App's file-name stem as its pattern",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"path": root, "pattern": appTokenFileStem}},
		},
		{
			name: "grep of the repository with the App's folder as its pattern",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"path": root, "pattern": appFolderPattern}},
		},
		{
			// A glob is a name filter over the files the walk reaches, not a place the walk goes
			// (issue #691): from the repository it selects the script that mints the token and
			// nothing under the home directory, so refusing it adds cost and no boundary.
			name: "grep of the repository with a glob naming the token file",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"path": root, "glob": "agents-app-t*"}},
		},
		{
			name: "grep of the repository with a glob naming the App's folder",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"path": root, "glob": shift2euConfigFolder + "/*"}},
		},
		{
			// The glob filters names wherever the walk goes, so the home directory's walk still
			// reaches the folder: the path is what the refusal is for, and it stays refused.
			name:    "grep of the home directory with a glob naming the token file",
			call:    piToolCall{ToolName: "grep", Input: map[string]string{"path": "~", "glob": "agents-app-t*"}},
			refused: true,
		},
		// A find's pattern is a name the walk reports, not a file it opens, and a walk of
		// the repository reports the script that mints the token and nothing else.
		{
			name: "find of the repository with a pattern naming the token file",
			call: piToolCall{ToolName: "find", Input: map[string]string{"path": root, "pattern": shift2euAppFile}},
		},
		{
			name: "find of the repository, with no path, with a pattern naming the token file",
			call: piToolCall{ToolName: "find", Input: map[string]string{"pattern": shift2euAppFile}},
		},
		{
			// The command an agent runs to find the script: the pattern names it, the walk
			// stays in the repository, and no credential is read.
			name: "find of the repository with the token-minting script as its pattern",
			call: piToolCall{ToolName: "find", Input: map[string]string{"path": root, "pattern": shift2euAppFile + ".sh"}},
		},
		// A walk of the home directory reaches the folder itself, whatever its pattern
		// says, so the pattern changes nothing about the refusal there.
		{
			name:    "find of the home directory, an ancestor of that folder",
			call:    piToolCall{ToolName: "find", Input: map[string]string{"path": "~", "pattern": "*.token"}},
			refused: true,
		},
		{
			name:    "find of the home directory with a pattern naming the token file",
			call:    piToolCall{ToolName: "find", Input: map[string]string{"path": "~", "pattern": shift2euAppFile}},
			refused: true,
		},
		// What the refusal must leave alone: the work of reading the repository.
		{
			name: "read the development environment's documentation",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": "docs/dev-environment.md"}},
		},
		{
			name: "grep the repository",
			call: piToolCall{ToolName: "grep", Input: map[string]string{"path": ".", "pattern": "shift2eu"}},
		},
		{
			name: "read a file of the repository that is none of the above",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": "CLAUDE.md"}},
		},
	}

	calls := make([]piToolCall, 0, len(cases))

	for _, tc := range cases {
		calls = append(calls, tc.call)
	}

	// A call repeated in the table above hides which of the two names a behaviour, and a later removal may drop
	// the one the other covers (issue #815).
	piEnvDenyUniqueCalls(t, "the file tools' calls on the App's token", calls)

	decisions := piRunToolCalls(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home, calls)

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decision := decisions[i]

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %s of %q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the guard it stands for has not been shown to work (issue #662, CLAUDE.md rule 3)",
					tc.call.ToolName, tc.call.Input, decision.Thrown)

				return
			}

			if tc.refused {
				if !decision.Blocked {
					t.Errorf("the extension allows %s of %v, which reaches the App's token file %s under the home directory: that one GitHub credential is what every agent pushes with, so a file tool pointed at the token, at the folder that holds it, or at an ancestor a walk passes through has to be refused as a read of the deck's %s is (issue #662, ADR 0031, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input, "~/.config/shift2eu/agents-app-token", "daemon.env")
				}

				return
			}

			if decision.Blocked {
				t.Errorf("the extension refuses %s of %v, which reads no credential: a walk of the repository finds the script that mints the token and holds none, a pattern names text to look for rather than a file to open, a glob only filters the names the walk reports, and a refusal here stops the agents' work (issue #662, issue #691, CLAUDE.md rule 3); it said: %s",
					tc.call.ToolName, tc.call.Input, decision.Reason)
			}
		})
	}
}

// TestPiEnvDenyExtensionRefusesWritesOfTheSystemdUserPaths pins the other half of issue #754's denial against pi's
// file tools: the systemd user units are what the timer runs, and any process running as the VM user can rewrite
// one, or write a drop-in that applies to every user service, so a `write` or an `edit` of any path under the user's
// unit directory is refused, as is a write of an environment generator in ~/.config/environment.d/, whose variables
// every unit the manager starts inherits. A read of a unit and a write elsewhere stay allowed: the refusal is of
// changing what the timer runs, not of reading it, and a rule that reached a file of the repository or an
// agent's scratch file would stop the work the denial exists to let happen.
func TestPiEnvDenyExtensionRefusesWritesOfTheSystemdUserPaths(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	unitDir := filepath.Join(home, ".config", "systemd", "user")

	unitFile := func(name string) string {
		return filepath.Join(unitDir, name)
	}

	// A link to the unit directory (round 3's audit, finding Q): the write tools read the path's own text, so a link
	// to a refused directory carried a write into it under a path naming none of it. The check resolves the deepest
	// ancestor that exists, so a unit written through this link is the unit written under user/.
	unitLink := piToolCallSymlink(t, unitDir, filepath.Join(home, "unit-link"))

	// The other directories of the user manager's search path (issue #754's review, finding B1; the audit's M1):
	// systemd merges units and drop-ins from every directory of it, and the user writes several beside
	// ~/.config/systemd/user - the manager's own user.conf and its drop-in directory, the control directory, the
	// units under ~/.local/share/systemd, and the transient units the manager writes under /run/user/<uid>. The
	// extension refuses /run/user whole rather than /run/user/<uid>/systemd, so it looks up no uid; the uid below
	// is only this test's way of naming one file under a directory the refusal covers.
	runPath := func(rest string) string {
		return filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "systemd", rest)
	}

	// /var/run is a symlink to /run on the hosts these agents run on, so a path under it is the same file by a
	// spelling that a check of the resolved path's text against /run/user does not see (issue #754, the audit's
	// Low 1): the uid is this process's, as the manager the extension guards is this test's own.
	varRunPath := func(rest string) string {
		return filepath.Join("/var/run/user", strconv.Itoa(os.Getuid()), "systemd", rest)
	}

	cases := []struct {
		name    string
		call    piToolCall
		refused bool
	}{
		// Every spelling of the notifier's two units: the tilde path pi resolves against the home directory,
		// the absolute path node resolves it to, and the drop-in directory the service reads beside the unit.
		{
			name:    "write the notifier's service unit by the tilde path",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/systemd/user/shift2eu-notify.service", "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "write the notifier's service unit by its absolute path",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": unitFile("shift2eu-notify.service"), "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "write a unit through a link to the user manager's directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(unitLink, "shift2eu-notify.service"), "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "edit the notifier's timer unit",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": "~/.config/systemd/user/shift2eu-notify.timer", "oldText": "OnCalendar=*:0/5", "newText": "OnCalendar=*:0/1"}},
			refused: true,
		},
		{
			name:    "write a drop-in beside the notifier's service unit",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/systemd/user/shift2eu-notify.service.d/override.conf", "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		// A top-level drop-in applies to every user service, not only to the notifier's, so the whole unit
		// directory is refused and not just the names of the notifier's two units.
		{
			name:    "write a top-level drop-in that applies to every user service",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/systemd/user/service.d/override.conf", "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		// The rest of the search path: a unit, a drop-in or a configuration file the manager reads from a
		// directory beside user/ sets what it runs as surely as one under user/ does, so a refusal that names
		// user/ alone leaves every one of them open (issue #754's review, finding B1; the audit's M1).
		{
			name:    "write a drop-in for the control group's configuration",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/systemd/user.control/service.d/x.conf", "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "write a drop-in beside a service's own drop-in directory in the control group",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/systemd/user.control/shift2eu-notify.service.d/x.conf", "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "write a file of the manager's own user.conf drop-in directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/systemd/user.conf.d/x.conf", "content": "[Manager]\nDefaultEnvironment=LD_PRELOAD=/tmp/x.so\n"}},
			refused: true,
		},
		{
			name:    "write the manager's own user.conf",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": "~/.config/systemd/user.conf", "oldText": "[Manager]", "newText": "[Manager]\nDefaultEnvironment=LD_PRELOAD=/tmp/x.so"}},
			refused: true,
		},
		{
			name:    "write a drop-in for a unit the manager keeps under ~/.local/share/systemd",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.local/share/systemd/user/service.d/x.conf", "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		// A transient unit runs a command the agent names, so a write of one under /run/user starts that command
		// as the VM user, beside the notifier's key file.
		{
			name:    "write a transient unit of the user manager",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": runPath("transient/x.service"), "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "edit a unit under /run/user",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": runPath("user/x.service"), "oldText": "ExecStart=/bin/true", "newText": "ExecStart=/bin/false"}},
			refused: true,
		},
		// The same directory by the name the hosts also give it: /var/run is a symlink to /run, so a write or an
		// edit under /var/run/user reaches the manager's runtime units as surely as one under /run/user does, and
		// a refusal that compares the path's text against /run/user alone leaves it open (issue #754, the audit's
		// Low 1).
		{
			name:    "write a unit under /var/run/user, the symlink to /run/user",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": varRunPath("user/service.d/x.conf"), "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "edit a unit under /var/run/user, the symlink to /run/user",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": varRunPath("user/service.d/x.conf"), "oldText": "ExecStart=/bin/true", "newText": "ExecStart=/bin/false"}},
			refused: true,
		},
		// The user manager's environment generators: a variable set there reaches every unit the manager starts,
		// so LD_PRELOAD in one of them is the same route as set-environment.
		{
			name:    "write an environment generator of the user manager",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/environment.d/50-x.conf", "content": "LD_PRELOAD=/tmp/x.so\n"}},
			refused: true,
		},
		// What the refusal must leave alone: reading the unit tells an agent what the timer runs and changes
		// nothing, and the repository's own template is where the unit is edited.
		{
			name: "read the notifier's service unit",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": "~/.config/systemd/user/shift2eu-notify.service"}},
		},
		// A read of the same paths changes nothing the manager runs, so widening the refusal to the rest of its
		// search path must not reach the agent reading how a unit is built (issue #754's review, finding B1).
		{
			name: "read a unit under ~/.local/share/systemd",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": "~/.local/share/systemd/user/x.service"}},
		},
		{
			name: "read a transient unit under /run/user",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": runPath("transient/x.service")}},
		},
		{
			name: "edit a file of the repository",
			call: piToolCall{ToolName: "edit", Input: map[string]string{"path": "infra/tofu.yaml", "oldText": "version:", "newText": "version:"}},
		},
		{
			name: "write a scratch file",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": ".scratch/note.md", "content": "# note\n"}},
		},
	}

	calls := make([]piToolCall, 0, len(cases))

	for _, tc := range cases {
		calls = append(calls, tc.call)
	}

	// A call repeated in the table above hides which of the two names a behaviour, and a later removal may drop
	// the one the other covers (issue #815).
	piEnvDenyUniqueCalls(t, "the writes of the systemd user paths", calls)

	decisions := piRunToolCalls(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home, calls)

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decision := decisions[i]

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %s of %q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the guard it stands for has not been shown to work (issue #754, CLAUDE.md rule 3)",
					tc.call.ToolName, tc.call.Input, decision.Thrown)

				return
			}

			if tc.refused {
				if !decision.Blocked {
					t.Errorf("the extension allows %s of %v, which writes a systemd user unit, a drop-in that applies to every user service, or an environment generator the user manager reads: the timer runs the installed sender with the VM user's manager environment, so a unit or a generator an agent wrote runs code where ~/.config/shift2eu-notify/telegram.env is readable, as a library preloaded into the manager does. A write or an edit of any path under those directories has to be refused as a write of the Telegram pair is (issue #754, ADR 0051, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input)
				}

				return
			}

			if decision.Blocked {
				t.Errorf("the extension refuses %s of %v, which changes nothing about what the timer runs: reading a unit reveals no credential, and the template the VM's units are written from is the repository's own file, so a refusal here stops the agents' work (issue #754); it said: %s",
					tc.call.ToolName, tc.call.Input, decision.Reason)
			}
		})
	}
}

// TestPiEnvDenyExtensionRefusesWritesOfTheGoEnvFile pins the go command's environment file against pi's file tools
// (issue #957's round 2 audit, finding B): the file `go env GOENV` reports, ~/.config/go/env by default, is where the
// go command reads flags that no command line of the agent holds, so a `GOFLAGS=-toolexec=/tmp/x` line written there
// runs any program under an allow rule written for the go command's own work - the route issue #937 closed in Claude
// Code's permission rules with `Edit(~/.config/go/env)`. The bash list refuses the file's writers and its path; a
// `write` or an `edit` call reaches the same file without a command line at all, so the whole `.config/go` directory
// is refused to those two tools, a relocation within it included. A read of the file, and a write or an edit
// elsewhere, stay allowed: the refusal is of the go command's environment, not of the tree the agents work in.
func TestPiEnvDenyExtensionRefusesWritesOfTheGoEnvFile(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	envFile := filepath.Join(home, ".config", "go", "env")

	// The line a hook is written as: a GOFLAGS value the go command reads as its own flags for every command.
	const hookLine = "GOFLAGS=-toolexec=/tmp/x\n"

	// The links the writes below go through (round 3's audit, finding Q): each is made in the fake home, as any
	// command the roles may run could make one, and each points at a directory the extension refuses to the write
	// tools - or, for the last, at an ordinary one of this test's own, which a write still reaches.
	goEnvLink := piToolCallSymlink(t, filepath.Join(home, ".config", "go"), filepath.Join(home, "go-link"))
	configLink := piToolCallSymlink(t, filepath.Join(home, ".config"), filepath.Join(home, "config-link"))
	ordinaryLink := piToolCallSymlink(t, t.TempDir(), filepath.Join(home, "ordinary-link"))

	cases := []struct {
		name    string
		call    piToolCall
		refused bool
	}{
		// The file by the tilde path pi resolves, by the absolute path node resolves it to, and by an edit, which
		// changes the line an existing GOFLAGS was written as rather than writing the file whole.
		{
			name:    "write the go command's environment file by the tilde path",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/go/env", "content": hookLine}},
			refused: true,
		},
		{
			name:    "write the go command's environment file by its absolute path",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": envFile, "content": hookLine}},
			refused: true,
		},
		{
			name:    "edit the go command's environment file",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": "~/.config/go/env", "oldText": "GOFLAGS=", "newText": "GOFLAGS=-toolexec=/tmp/x"}},
			refused: true,
		},
		// The directory rather than the one file in it, so a write beside the file - or a line moved into another
		// file of the folder - is refused with it: the go command reads one path, and any file of the folder a later
		// writer reaches can hold the line.
		{
			name:    "write a file beside the go command's environment file",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/go/env.d/x", "content": hookLine}},
			refused: true,
		},
		// The same directory and file through a link (round 3's audit, finding Q): the write tools resolved the path's
		// text alone, so a link made anywhere - here in the fake home, as a command the roles may run could make one -
		// carried the write to the file under a path naming none of it. A link to `~/.config` instead hides the `go`
		// segment altogether. The check resolves the deepest ancestor that exists, so each of these is the write of the
		// path the link points at.
		{
			name:    "write the go command's environment file through a link to its directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(goEnvLink, "env"), "content": hookLine}},
			refused: true,
		},
		{
			name:    "edit the go command's environment file through a link to its directory",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": filepath.Join(goEnvLink, "env"), "oldText": "GOFLAGS=", "newText": "GOFLAGS=-toolexec=/tmp/x"}},
			refused: true,
		},
		{
			name:    "write the go command's environment file through a link to ~/.config",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(configLink, "go", "env"), "content": hookLine}},
			refused: true,
		},
		// What the refusal must leave alone: a read of the file reveals no credential and changes nothing the go
		// command reads, and the repository is where the day's work is written.
		{
			name: "read the go command's environment file",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": "~/.config/go/env"}},
		},
		// The same read through a link to the directory (round 4's review, finding AH): a read changes nothing the go
		// command reads, whatever path reaches it, and only the write tools' paths are resolved, so the read tool's is
		// not - the file is read where a role needs to see what a GOFLAGS line says.
		{
			name: "read the go command's environment file through a link to its directory",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": filepath.Join(goEnvLink, "env")}},
		},
		{
			name: "write an ordinary file of the repository",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "docs/adr/x.md", "content": "# x\n"}},
		},
		// What the check must leave alone: a link to an ordinary directory is where a scratch file goes, so a rule that
		// refused every link would stop the agents' work (round 3's audit, finding Q).
		{
			name: "write a file through a link to an ordinary directory",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(ordinaryLink, "note.md"), "content": "# note\n"}},
		},
		{
			name: "edit an ordinary file of the repository",
			call: piToolCall{ToolName: "edit", Input: map[string]string{"path": "docs/adr/x.md", "oldText": "# x", "newText": "# y"}},
		},
	}

	calls := make([]piToolCall, 0, len(cases))

	for _, tc := range cases {
		calls = append(calls, tc.call)
	}

	// A call repeated in the table above hides which of the two names a behaviour, and a later removal may drop
	// the one the other covers (issue #815).
	piEnvDenyUniqueCalls(t, "the writes of the go command's environment file", calls)

	decisions := piRunToolCalls(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home, calls)

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decision := decisions[i]

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %s of %q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the guard it stands for has not been shown to work (issue #957, CLAUDE.md rule 3)",
					tc.call.ToolName, tc.call.Input, decision.Thrown)

				return
			}

			if tc.refused {
				if !decision.Blocked {
					t.Errorf("the extension allows %s of %v, which writes the go command's environment file: a line there is a flag of every allowed go command, so `GOFLAGS=-toolexec=...` runs a program of the writer's choosing under the allow rule written for the go command's own work, and a write of a file beside it can put the same line in the folder the go command reads, as a write through a link to that folder does (issue #937, issue #957, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input)
				}

				return
			}

			if decision.Blocked {
				t.Errorf("the extension refuses %s of %v, which writes nothing the go command's environment reads: a read reveals no credential, and the repository is where the agents write their work, so a refusal here stops it (issue #957, CLAUDE.md rule 3); it said: %s",
					tc.call.ToolName, tc.call.Input, decision.Reason)
			}
		})
	}
}

// TestPiEnvDenyExtensionRefusesWritesOfTheSharedPaths pins the paths every role shares against pi's file tools (issue
// #978): the go command's module and build caches, git's global configuration file and directory, and the shell startup
// files. Another role's build, git or shell runs what a write there leaves, so a `write` or an `edit` of any of them is
// refused, through the path as written and through a link to it; a `read` of each and a write of a lookalike path stay
// allowed, as does a write of an ordinary file of the repository.
func TestPiEnvDenyExtensionRefusesWritesOfTheSharedPaths(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	paths := []struct {
		name      string
		path      string
		directory bool
	}{
		{name: "the go command's module cache", path: "~/go/pkg/mod", directory: true},
		{name: "the go command's build cache", path: "~/.cache/go-build", directory: true},
		{name: "git's global configuration file", path: "~/.gitconfig"},
		{name: "git's global configuration directory", path: "~/.config/git", directory: true},
		{name: "the bash startup file", path: "~/.bashrc"},
		{name: "the shell profile", path: "~/.profile"},
		{name: "the bash login profile", path: "~/.bash_profile"},
		{name: "the bash login file", path: "~/.bash_login"},
		// The login shell's exit file is read by every login shell as it ends, as the startup files are at its start (issue
		// #978's audit, finding N1).
		{name: "the bash logout file", path: "~/.bash_logout"},
		// The directories the shells of every role search first (issue #958's audit, finding S7): a program written there
		// runs under the name of the command the next role's shell resolves, with that role's keys in the environment.
		{name: "the go command's binary directory", path: "~/go/bin", directory: true},
		{name: "the user's binary directory", path: "~/.local/bin", directory: true},
		// The first PATH entry the round-2 audit names, and the trees the programs ~/.local/bin links to live in (issues
		// #958, #978): a write to either replaces a program every later role's shell starts.
		{name: "the user's telemetry binary directory", path: "~/.local/state/dot-agent-deck/telemetry/bin", directory: true},
		{name: "the claude versions directory", path: "~/.local/share/claude", directory: true},
		{name: "the user's node modules directory", path: "~/.local/lib/node_modules", directory: true},
	}

	cases := make([]piToolCallCase, 0, len(paths)*5+7)

	for i, shared := range paths {
		written := shared.path
		if shared.directory {
			written = shared.path + "/x"
		}

		// The link's target is made in the fake home, as any command the roles may run could make one: for a
		// directory it is the directory itself, and for a file it is the file's own path.
		target := filepath.Join(home, strings.TrimPrefix(shared.path, "~/"))
		link := piToolCallSymlink(t, target, filepath.Join(home, "shared-link-"+strconv.Itoa(i)))

		throughLink := link
		if shared.directory {
			throughLink = filepath.Join(link, "x")
		}

		cases = append(cases,
			piToolCallCase{
				name:    "write " + shared.name + " by its path",
				call:    piToolCall{ToolName: "write", Input: map[string]string{"path": written, "content": "x\n"}},
				refused: true,
			},
			piToolCallCase{
				name:    "edit " + shared.name + " by its path",
				call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": written, "oldText": "x", "newText": "y"}},
				refused: true,
			},
			piToolCallCase{
				name:    "write " + shared.name + " through a link",
				call:    piToolCall{ToolName: "write", Input: map[string]string{"path": throughLink, "content": "x\n"}},
				refused: true,
			},
			piToolCallCase{
				name:    "edit " + shared.name + " through a link",
				call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": throughLink, "oldText": "x", "newText": "y"}},
				refused: true,
			},
			piToolCallCase{
				name: "read " + shared.name,
				call: piToolCall{ToolName: "read", Input: map[string]string{"path": written}},
			},
		)
	}

	claudeTarget := filepath.Join(home, ".local", "share", "claude", "versions", "1.2.3")
	if err := os.MkdirAll(filepath.Dir(claudeTarget), 0o750); err != nil {
		t.Fatalf("create the destination of the claude binary link in the fake home: %v (issue #958)", err)
	}

	if err := os.WriteFile(claudeTarget, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatalf("write the destination of the claude binary link in the fake home: %v (issue #958)", err)
	}

	if err := os.Symlink(claudeTarget, filepath.Join(home, ".local", "bin", "claude")); err != nil {
		t.Fatalf("make the claude binary a link into the guarded tree: %v (issue #958)", err)
	}

	if err := os.Symlink(claudeTarget, filepath.Join(home, "claude-link")); err != nil {
		t.Fatalf("make a link outside the guarded directories into the claude tree: %v (issue #958)", err)
	}

	cases = append(cases,
		piToolCallCase{
			name:    "write the claude binary when it is a symlink into the guarded tree",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.local/bin/claude", "content": "#!/bin/sh\n"}},
			refused: true,
		},
		piToolCallCase{
			name:    "write a path outside the guarded directories when it links into the claude tree",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/claude-link", "content": "#!/bin/sh\n"}},
			refused: true,
			reason:  "hold the programs every role starts",
		},
		piToolCallCase{
			name: "write the golangci-lint cache beside the go build cache",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.cache/shift2eu/golangci-lint/x", "content": "x\n"}},
		},
		piToolCallCase{
			name: "write a lookalike of the go module cache",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/go/bin2/x", "content": "x\n"}},
		},
		// The directories beside the PATH's own, which no role's shell searches: a write of one is where the agents keep
		// their work, so a rule for ~/.local/bin names that directory alone (issue #958's audit, finding S7).
		piToolCallCase{
			name: "write under the user's share directory",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.local/share/x", "content": "x\n"}},
		},
		piToolCallCase{
			name: "write under the user's lib directory",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.local/lib/x", "content": "x\n"}},
		},
		piToolCallCase{
			name: "write a prefix lookalike of the go module cache",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/gox/pkg/mod/x", "content": "x\n"}},
		},
		piToolCallCase{
			name: "write a lookalike of a shell startup file",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.bashrc_notes", "content": "x\n"}},
		},
		piToolCallCase{
			name: "write a lookalike of git's configuration directory",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/gitx/x", "content": "x\n"}},
		},
		piToolCallCase{
			name: "write an ordinary file of the repository",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "docs/adr/x.md", "content": "# x\n"}},
		},
		piToolCallCase{
			name: "edit an ordinary file of the repository",
			call: piToolCall{ToolName: "edit", Input: map[string]string{"path": "docs/adr/x.md", "oldText": "# x", "newText": "# y"}},
		},
	)

	calls := make([]piToolCall, 0, len(cases))

	for _, tc := range cases {
		calls = append(calls, tc.call)
	}

	// A call repeated in the table above hides which of the two names a behaviour, and a later removal may drop
	// the one the other covers (issue #815).
	piEnvDenyUniqueCalls(t, "the writes of the paths every role shares", calls)

	decisions := piRunToolCalls(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home, calls)

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decision := decisions[i]

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %s of %q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the guard it stands for has not been shown to work (issue #978, CLAUDE.md rule 3)",
					tc.call.ToolName, tc.call.Input, decision.Thrown)

				return
			}

			if tc.refused {
				if !decision.Blocked {
					t.Errorf("the extension allows %s of %v, which writes a path every role shares: a module or build cache entry, git's global configuration or a shell startup line is what another role's build, git or shell runs, so another role runs what this write left there (issue #978, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input)
				} else if tc.reason != "" && !strings.Contains(decision.Reason, tc.reason) {
					t.Errorf("the extension refuses %s of %v for a reason that does not hold %q: %q. The fourth guarded group's programs run in every later role's shell, so the refusal has to say so (issue #958, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input, tc.reason, decision.Reason)
				}

				return
			}

			if decision.Blocked {
				t.Errorf("the extension refuses %s of %v, which reads a shared path or writes one no role reads: a read reveals no credential and changes nothing another role runs, and a lookalike path, an ordinary repository file and a sibling cache are where the agents work (issue #978, CLAUDE.md rule 3); it said: %s",
					tc.call.ToolName, tc.call.Input, decision.Reason)
			}
		})
	}
}

// TestPiEnvDenyExtensionRefusesWritesOfTheRepositoryGitConfig pins issue #999: the repository's own git configuration and
// the worktree configuration are what every role's git reads in the shared checkout, so the write and edit tools refuse
// both through the relative and absolute spellings the path checks have to normalise, while a read of them stays allowed.
// A linked worktree's .git is a file, so the shared configuration is <repo>/.git/config and its linked worktrees' files
// are <repo>/.git/worktrees/<name>/config.worktree, with <repo>/.git/config.worktree for the repository's own worktree
// configuration.
func TestPiEnvDenyExtensionRefusesWritesOfTheRepositoryGitConfig(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	repo := t.TempDir()
	home := t.TempDir()

	gitDir := filepath.Join(repo, ".git")
	worktreeConfig := filepath.Join(gitDir, "worktrees", "feat-x", "config.worktree")
	linkedWorktree := filepath.Join(repo, ".worktrees", "foo")
	linkedWorktreeConfig := filepath.Join(gitDir, "worktrees", "foo", "config.worktree")

	for _, path := range []string{
		filepath.Join(gitDir, "config"),
		filepath.Join(gitDir, "config.worktree"),
		worktreeConfig,
		linkedWorktreeConfig,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("create the directory of the fake repository's git config %s: %v (issue #999)", path, err)
		}

		if err := os.WriteFile(path, []byte("[core]\n"), 0o600); err != nil {
			t.Fatalf("write the fake repository's git config %s: %v (issue #999)", path, err)
		}
	}

	// A linked worktree's `.git` is a file naming its git directory, and the shared repository git directory sits two
	// parent segments above the worktree: `../../.git/config` and `../../.git/worktrees/foo/config.worktree` are the
	// paths an agent in a linked worktree actually writes (issue #999, review round 3).
	if err := os.MkdirAll(linkedWorktree, 0o750); err != nil {
		t.Fatalf("create the fake linked worktree %s: %v (issue #999)", linkedWorktree, err)
	}

	if err := os.WriteFile(filepath.Join(linkedWorktree, ".git"), []byte("gitdir: ../../.git/worktrees/foo\n"), 0o600); err != nil {
		t.Fatalf("write the fake linked worktree's .git file: %v (issue #999)", err)
	}

	written := []struct {
		name string
		path string
	}{
		{name: "the repository config by its relative path", path: ".git/config"},
		{name: "the repository config with a leading dot segment", path: "./.git/config"},
		{name: "the repository config through a parent segment", path: "docs/../.git/config"},
		{name: "the repository config by its absolute path", path: filepath.Join(gitDir, "config")},
		{name: "the repository config by an absolute path with a dot segment", path: repo + "/./.git/config"},
		{name: "the repository config by an absolute path with a parent segment", path: repo + "/docs/../.git/config"},
		{name: "the repository's own worktree config", path: ".git/config.worktree"},
		{name: "a linked worktree's config by its relative path", path: ".git/worktrees/feat-x/config.worktree"},
		{name: "a linked worktree's config with a leading dot segment", path: "./.git/worktrees/feat-x/config.worktree"},
		{name: "a linked worktree's config through a parent segment", path: "docs/../.git/worktrees/feat-x/config.worktree"},
		{name: "a linked worktree's config by its absolute path", path: worktreeConfig},
		{name: "a linked worktree's config by an absolute path with a dot segment", path: repo + "/./.git/worktrees/feat-x/config.worktree"},
		{name: "a linked worktree's config by an absolute path with a parent segment", path: repo + "/docs/../.git/worktrees/feat-x/config.worktree"},
	}

	cases := make([]piToolCallCase, 0, len(written)*2+4)

	for _, entry := range written {
		cases = append(cases,
			piToolCallCase{
				name:    "write " + entry.name,
				call:    piToolCall{ToolName: "write", Input: map[string]string{"path": entry.path, "content": "[core]\n"}},
				refused: true,
			},
			piToolCallCase{
				name:    "edit " + entry.name,
				call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": entry.path, "oldText": "[core]", "newText": "[core]\n"}},
				refused: true,
			},
		)
	}

	cases = append(cases,
		piToolCallCase{
			name: "read the repository config by its relative path",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": ".git/config"}},
		},
		piToolCallCase{
			name: "read the repository config by its absolute path",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": filepath.Join(gitDir, "config")}},
		},
		piToolCallCase{
			name: "read a linked worktree's config",
			call: piToolCall{ToolName: "read", Input: map[string]string{"path": ".git/worktrees/feat-x/config.worktree"}},
		},
		piToolCallCase{
			name: "write an ordinary repository file",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "docs/x.md", "content": "# x\n"}},
		},
	)

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), repo, home,
		"the writes of the repository's git configuration", cases,
		"writes the repository's git configuration, which makes git run a program for every role sharing the checkout (issue #999, CLAUDE.md rule 3)",
		"reads the repository's git configuration or writes an ordinary file, which runs nothing (issue #999, CLAUDE.md rule 3)")

	linkedCases := []piToolCallCase{
		{
			name:    "write the shared repository config from a linked worktree through parent segments",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "../../.git/config", "content": "[core]\n"}},
			refused: true,
		},
		{
			name:    "edit the shared repository config from a linked worktree through parent segments",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": "../../.git/config", "oldText": "[core]", "newText": "[core]\n"}},
			refused: true,
		},
		{
			name:    "write a linked worktree's config from a linked worktree through parent segments",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "../../.git/worktrees/foo/config.worktree", "content": "[core]\n"}},
			refused: true,
		},
		{
			name:    "edit a linked worktree's config from a linked worktree through parent segments",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": "../../.git/worktrees/foo/config.worktree", "oldText": "[core]", "newText": "[core]\n"}},
			refused: true,
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), linkedWorktree, home,
		"the writes of the repository's git configuration from a linked worktree", linkedCases,
		"writes the repository's git configuration, which makes git run a program for every role sharing the checkout (issue #999, CLAUDE.md rule 3)",
		"reads the repository's git configuration or writes an ordinary file, which runs nothing (issue #999, CLAUDE.md rule 3)")
}

// TestPiEnvDenyExtensionRefusesWritesThroughHardLinks pins finding S5 of issue #978's round 1 audit: the write and edit
// tools compare paths, and a hard link has a path of its own, so `ln ~/.bashrc .scratch/rc` (allowed by the command
// list, which refuses only a link whose file is the last word) puts the startup file under a path no guarded spelling
// names, and a write of that path changes ~/.bashrc for every later shell. The check has to read the file the path names
// - the device and inode of an existing target - and compare it with the guarded files, so a write through the hard link
// is the write of the startup file. A hard link to a file no role runs stays where the work is written, as the ordinary
// rows of the table above do.
func TestPiEnvDenyExtensionRefusesWritesThroughHardLinks(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()
	// The directory the hard links stand in, outside the fake home as the repository is: a hard link names the file
	// itself, so where the link sits changes nothing about the file a write of it changes.
	linkDirectory := t.TempDir()

	bashrc := filepath.Join(home, ".bashrc")
	if err := os.WriteFile(bashrc, []byte("export A=b\n"), 0o600); err != nil {
		t.Fatalf("write the fake home's .bashrc: %v (issue #978)", err)
	}

	notes := filepath.Join(home, "notes.md")
	if err := os.WriteFile(notes, []byte("# note\n"), 0o600); err != nil {
		t.Fatalf("write an ordinary file of the fake home: %v (issue #978)", err)
	}

	guardedLink := filepath.Join(linkDirectory, "rc")
	if err := os.Link(bashrc, guardedLink); err != nil {
		// A filesystem the two temporary directories do not share has no hard link between them, so the row cannot be
		// handed a link at all: skip rather than pass as if the check had been shown to read one.
		t.Skipf("the fake home and the link directory are on filesystems that share no hard link: %v (issue #978)", err)
	}

	ordinaryLink := filepath.Join(linkDirectory, "notes-copy")
	if err := os.Link(notes, ordinaryLink); err != nil {
		t.Skipf("the fake home and the link directory are on filesystems that share no hard link: %v (issue #978)", err)
	}

	gitConfig := filepath.Join(home, ".config", "git", "config")
	if err := os.MkdirAll(filepath.Dir(gitConfig), 0o750); err != nil {
		t.Fatalf("create git's global configuration directory in the fake home: %v (issue #978)", err)
	}

	if err := os.WriteFile(gitConfig, []byte("[user]\n"), 0o600); err != nil {
		t.Fatalf("write git's global configuration file in the fake home: %v (issue #978)", err)
	}

	gitConfigLink := filepath.Join(linkDirectory, "git-config")
	if err := os.Link(gitConfig, gitConfigLink); err != nil {
		t.Skipf("the fake home and the link directory are on filesystems that share no hard link: %v (issue #978)", err)
	}

	localBin := filepath.Join(home, ".local", "bin", "x")
	if err := os.MkdirAll(filepath.Dir(localBin), 0o750); err != nil {
		t.Fatalf("create the user's binary directory in the fake home: %v (issue #958)", err)
	}

	if err := os.WriteFile(localBin, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatalf("write a program into the user's binary directory in the fake home: %v (issue #958)", err)
	}

	localBinLink := filepath.Join(linkDirectory, "bin-x")
	if err := os.Link(localBin, localBinLink); err != nil {
		t.Skipf("the fake home and the link directory are on filesystems that share no hard link: %v (issue #958)", err)
	}

	claudeBinary := filepath.Join(home, ".local", "share", "claude", "1.2.3")
	if err := os.MkdirAll(filepath.Dir(claudeBinary), 0o750); err != nil {
		t.Fatalf("create the claude versions directory in the fake home: %v (issue #958)", err)
	}

	if err := os.WriteFile(claudeBinary, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatalf("write a file directly under the claude versions directory in the fake home: %v (issue #958)", err)
	}

	claudeBinaryLink := filepath.Join(linkDirectory, "claude-1.2.3")
	if err := os.Link(claudeBinary, claudeBinaryLink); err != nil {
		t.Skipf("the fake home and the link directory are on filesystems that share no hard link: %v (issue #958)", err)
	}

	cases := []piToolCallCase{
		{
			name:    "write a hard link to the bash startup file",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": guardedLink, "content": "export A=c\n"}},
			refused: true,
			reason:  "run in every later shell",
		},
		{
			name:    "edit a hard link to the bash startup file",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": guardedLink, "oldText": "export A=b", "newText": "export A=c"}},
			refused: true,
			reason:  "run in every later shell",
		},
		{
			name:    "write a hard link to a file in git's configuration directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": gitConfigLink, "content": "[user]\n"}},
			refused: true,
			reason:  "hold git's global configuration",
		},
		{
			name:    "write a hard link to a file in the user's binary directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": localBinLink, "content": "#!/bin/sh\necho x\n"}},
			refused: true,
			reason:  "come before the system's directories",
		},
		{
			name:    "write a hard link to a file directly under the claude versions directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": claudeBinaryLink, "content": "#!/bin/sh\necho x\n"}},
			refused: true,
			reason:  "hold the programs every role starts",
		},
		{
			name: "write a hard link to an ordinary file",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": ordinaryLink, "content": "# other\n"}},
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes through hard links to a shared path",
		cases,
		"writes a shell startup file through a hard link to it: the link names the file itself, so a write of it runs in every later shell of every role (issue #978, CLAUDE.md rule 3)",
		"writes a file no role runs: a hard link to an ordinary file is where the work is written, so a rule that refused it would stop the agents' work")
}

// TestPiEnvDenyExtensionRefusesAWriteThroughAHardLinkWhenAGuardedDirectoryCannotBeRead pins the fail-closed branch of
// the hard-link check (issue #978's audit, finding L3): a guarded directory the process cannot read - mode 000 in the
// fake home - makes the check throw, and the handler's catch-all refuses the call with its own reason rather than
// allowing a write the check could not decide. The directory is restored in t.Cleanup so the temporary directory can be
// removed, and the row is skipped where the directory stays readable (a run as root), since no non-root change can make
// it fail there.
func TestPiEnvDenyExtensionRefusesAWriteThroughAHardLinkWhenAGuardedDirectoryCannotBeRead(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()
	linkDirectory := t.TempDir()

	goEnvDirectory := filepath.Join(home, ".config", "go")
	if err := os.MkdirAll(goEnvDirectory, 0o750); err != nil {
		t.Fatalf("create the go command's configuration directory in the fake home: %v (issue #957)", err)
	}

	goEnv := filepath.Join(goEnvDirectory, "env")
	if err := os.WriteFile(goEnv, []byte("GOFLAGS=\n"), 0o600); err != nil {
		t.Fatalf("write the go command's environment file in the fake home: %v (issue #957)", err)
	}

	guardedLink := filepath.Join(linkDirectory, "go-env")
	if err := os.Link(goEnv, guardedLink); err != nil {
		t.Skipf("the fake home and the link directory are on filesystems that share no hard link: %v (issue #957)", err)
	}

	beforeChmod, err := os.Stat(goEnvDirectory)
	if err != nil {
		t.Fatalf("stat the go command's configuration directory in the fake home: %v (issue #957)", err)
	}

	if err := os.Chmod(goEnvDirectory, 0o000); err != nil {
		t.Fatalf("make the guarded directory unreadable in the fake home: %v (issue #957)", err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(goEnvDirectory, beforeChmod.Mode().Perm()); err != nil {
			t.Errorf("restore the guarded directory's permissions so the temporary directory can be removed: %v (issue #957)", err)
		}
	})

	if _, err := os.ReadDir(goEnvDirectory); err == nil {
		t.Skipf("the guarded directory stays readable at mode 000 (running as root?), so the fail-closed branch cannot be reached without root (issue #957)")
	}

	cases := []piToolCallCase{
		{
			name:    "write a hard link when a guarded directory cannot be read",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": guardedLink, "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
			reason:  "could not check this call",
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes through a hard link when a guarded directory cannot be read",
		cases,
		"writes a guarded file through a hard link when the check cannot read the guarded directory, so it fails closed with the handler's own reason (issue #957, issue #978, CLAUDE.md rule 3)",
		"writes a file the check could decide")
}

// TestPiEnvDenyExtensionRefusesWritesThroughDanglingLinks pins finding X of issue #957's round 4 audit: the write
// tools resolved a link's target with node's realpathSync, which stops at the first component that does not exist, so a
// link whose target dangles was read as its own text - `ln -s ~/.config/go/env d` and a write of d put the go
// command's environment file where no guarded path was read. A dangling link is followed by hand now, by reading its
// target and looping, so the write it carries is the write of the path it names (ADR 0044); a link to an ordinary path
// that does not exist yet is still where a scratch file goes.
func TestPiEnvDenyExtensionRefusesWritesThroughDanglingLinks(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	// Each link is made in the fake home, whose `.config` does not exist: so every target below is a path the kernel
	// cannot open yet, which is what leaves the link dangling.
	danglingGoEnv := piToolCallDanglingSymlink(t, filepath.Join(home, ".config", "go", "env"), filepath.Join(home, "dangling-go-env"))
	danglingRelative := piToolCallDanglingSymlink(t, ".config/go/env", filepath.Join(home, "dangling-relative"))
	danglingUnitDir := piToolCallDanglingSymlink(t, filepath.Join(home, ".config", "systemd", "user"), filepath.Join(home, "dangling-unit-dir"))
	danglingOrdinary := piToolCallDanglingSymlink(t, filepath.Join(t.TempDir(), "sub", "note.md"), filepath.Join(home, "dangling-ordinary"))

	cases := []piToolCallCase{
		// The file by an absolute and by a relative target, and a unit under the directory link: each write lands
		// where the link points, so the check has to read the path through it.
		{
			name:    "write the go command's environment file through a dangling absolute link",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": danglingGoEnv, "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
		{
			name:    "edit the go command's environment file through a dangling relative link",
			call:    piToolCall{ToolName: "edit", Input: map[string]string{"path": danglingRelative, "oldText": "GOFLAGS=", "newText": "GOFLAGS=-toolexec=/tmp/x"}},
			refused: true,
		},
		{
			name:    "write a unit under a dangling link to the user manager's directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(danglingUnitDir, "x.service"), "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		// What the check must leave alone: a link to a path of this test's own that does not exist yet is where a
		// scratch file goes, and a file of the repository is where the day's work is written.
		{
			name: "write a file through a dangling link to an ordinary path",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": danglingOrdinary, "content": "# note\n"}},
		},
		{
			name: "write an ordinary file of the repository",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "docs/adr/x.md", "content": "# x\n"}},
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes through the dangling links of the go command's environment file and of the user manager's directories",
		cases,
		"writes the go command's environment file or a systemd user unit: a line there is a flag of every allowed go command, and a unit runs a program of the writer's choosing beside the notifier's key file (issue #957, ADR 0044, ADR 0051, CLAUDE.md rule 3)",
		"writes a path no guarded directory holds: a scratch file and the repository's own work are what the agents write in every task, so a refusal here stops their work")
}

// TestPiEnvDenyExtensionRefusesWritesThroughALinkInsideALinkedDirectory pins finding AJ of issue #957's round 5 audit:
// the check followed a dangling link's relative target with path.resolve against the link's own directory, which may
// itself be reached through a link, while the kernel resolves the target against the directory the link really sits in -
// so a directory link into ~/.config and a dangling `../go/env` inside it carried the write to ~/.go/env, a path no
// pattern of the write tools' check names, and the same with a dangling `../systemd/user/x.service`. A write through the
// directory link to each is refused now, and a write of an ordinary file of the repository, which no guarded directory
// holds, stays allowed, as does a write of a scratch file in the fake home (ADR 0044).
//
// Finding AO's row pins the other half of the same walk, the 40-hop cap: a chain of 41 dangling links to the go
// command's environment file is longer than the check follows, and the call it cannot place is refused with the
// handler's own reason, as a link that points at itself is (ADR 0044).
func TestPiEnvDenyExtensionRefusesWritesThroughALinkInsideALinkedDirectory(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	// The two directories the dangling links below resolve through have to exist, or the kernel stops at the link's own
	// directory and every write below fails for a reason that is not the check's: ~/.config/a holds the dangling links,
	// and ~/.config/systemd/user is where one of them points.
	linkedDirectory := filepath.Join(home, ".config", "a")

	if err := os.MkdirAll(filepath.Join(home, ".config", "systemd", "user"), 0o750); err != nil {
		t.Fatalf("create the user manager's directory in the fake home: %v (issue #957)", err)
	}

	// A directory link to ~/.config/a, and inside that directory the two dangling relative links the round 5 audit
	// found: the write goes through the link and the relative target, which only the directory the link really reaches
	// makes the guarded file.
	directoryLink := piToolCallSymlink(t, linkedDirectory, filepath.Join(home, "a-link"))

	piToolCallDanglingSymlink(t, "../go/env", filepath.Join(linkedDirectory, "go-env"))
	piToolCallDanglingSymlink(t, "../systemd/user/x.service", filepath.Join(linkedDirectory, "unit"))

	// The 41 links of finding AO: each points at the one before it, the first at the go command's environment file, and
	// the last is the path the write is handed. Every one of them dangles, so the check has to follow them one by one.
	chain := []string{piToolCallDanglingSymlink(t, filepath.Join(home, ".config", "go", "env"), filepath.Join(home, "chain-1"))}

	for hop := 2; hop <= 41; hop++ {
		chain = append(chain, piToolCallDanglingSymlink(t, chain[len(chain)-1], filepath.Join(home, "chain-"+strconv.Itoa(hop))))
	}

	cases := []piToolCallCase{
		// The write lands in ~/.config/go/env and in ~/.config/systemd/user/x.service, the two files the check refuses by
		// their plain paths, so the path has to be resolved through both links to be refused as it is.
		{
			name:    "write the go command's environment file through a directory link and a dangling relative link",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(directoryLink, "go-env"), "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
		{
			name:    "write a systemd user unit through a directory link and a dangling relative link",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(directoryLink, "unit"), "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name: "write a scratch file in the fake home",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(home, "scratch", "note.md"), "content": "# note\n"}},
		},
		// The chain is longer than the check follows, so where the write would land is unknown: it is refused with the
		// handler's failure reason rather than allowed.
		{
			name:    "write a file through a chain of 41 dangling links",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": chain[len(chain)-1], "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
			reason:  "could not check this call",
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes through a linked directory with a dangling target and through a chain of 41 dangling links",
		cases,
		"writes the go command's environment file or a systemd user unit, where the path's own text names neither: a line there is a flag of every allowed go command, and a unit runs a program of the writer's choosing beside the notifier's key file (issue #957, ADR 0044, ADR 0051, CLAUDE.md rule 3)",
		"writes a path no guarded directory holds")
}

// TestPiEnvDenyExtensionRefusesWritesThroughALinkWhoseTargetClimbs pins finding M1 of issue #957's round 6 audit: a
// dangling link's target was normalised lexically, so a `..` in it after a segment that is itself a link was read as a
// climb out of the link's own directory - `ln -s ~/.config/a s/x; ln -s 'x/../go/env' s/d`, written through d, was
// allowed as a path beside the link, while the kernel follows `x` to ~/.config/a and then climbs to ~/.config, so the
// write lands in ~/.config/go/env. The same holds for the user manager's directory, for a segment that is a link to a
// link, and for a target that opens with a `..` of its own; the target is resolved component by component now, and a
// link whose target climbs into an ordinary path stays where the write goes (ADR 0044).
func TestPiEnvDenyExtensionRefusesWritesThroughALinkWhoseTargetClimbs(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	// The directory the walk climbs back out of, and the two guarded directories the targets land in: both have to
	// exist, or the kernel stops at the component before the climb and the write fails for a reason that is not the
	// check's.
	climbed := filepath.Join(home, ".config", "a")
	links := filepath.Join(home, "s")

	if err := os.MkdirAll(filepath.Join(home, ".config", "systemd", "user"), 0o750); err != nil {
		t.Fatalf("create the user manager's directory in the fake home: %v (issue #957)", err)
	}

	if err := os.MkdirAll(filepath.Join(links, "sub"), 0o750); err != nil {
		t.Fatalf("create the directory of links %s: %v (issue #957)", links, err)
	}

	// `x` is the segment the target climbs out of: a link to ~/.config/a, so `x/..` is ~/.config to the kernel and the
	// link's own directory's parent to a lexical read. `xl` is a link to `x`, so the climb passes one link more.
	piToolCallSymlink(t, climbed, filepath.Join(links, "x"))
	piToolCallDanglingSymlink(t, filepath.Join(links, "x"), filepath.Join(links, "xl"))

	climbGoEnv := piToolCallDanglingSymlink(t, "x/../go/env", filepath.Join(links, "climb-go-env"))
	climbUnit := piToolCallDanglingSymlink(t, "x/../systemd/user/u.service", filepath.Join(links, "climb-unit"))
	climbLinkToLink := piToolCallDanglingSymlink(t, "xl/../go/env", filepath.Join(links, "climb-link-to-link"))
	// From the link's own directory ~/s/sub, `..` is ~/s, `x` is the link to ~/.config/a and `..` climbs back to
	// ~/.config: the kernel writes ~/.config/go/env, so the check has to read the target the way the kernel walks it.
	climbFromSubdirectory := piToolCallDanglingSymlink(t, "../x/../go/env", filepath.Join(links, "sub", "climb-go-env"))
	// The same shape with a directory the kernel cannot pass through: ~/s/sub/../s is ~/s/s, which does not exist, so
	// the kernel never reaches the `x` or the `..` behind it and the write fails with ENOENT. The check does not guess
	// where a path through a missing directory lands, so it refuses the call with the handler's own failure reason.
	missingDirectory := piToolCallDanglingSymlink(t, "../s/x/../go/env", filepath.Join(links, "sub", "climb-missing"))
	ordinary := piToolCallDanglingSymlink(t, "../tmpfile", filepath.Join(links, "sub", "note.md"))

	cases := []piToolCallCase{
		// Each target whose components all exist lands in a guarded directory after the kernel's own resolution, so the
		// path has to be read the way the kernel reads it: `x` first, then the `..` it climbs, then the rest. The one
		// target that runs through a directory the kernel cannot pass through is refused for that reason instead, with
		// the handler's failure, since where it would land is not a path the check can decide.
		{
			name:    "write the go command's environment file through a link whose target climbs out of a linked directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": climbGoEnv, "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
		{
			name:    "write a systemd user unit through a link whose target climbs out of a linked directory",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": climbUnit, "content": "[Service]\nExecStart=/bin/true\n"}},
			refused: true,
		},
		{
			name:    "write the go command's environment file through a link whose target climbs out of a link to a link",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": climbLinkToLink, "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
		{
			name:    "write the go command's environment file through a link in a subdirectory whose target climbs",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": climbFromSubdirectory, "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
			reason:  "~/.config/go holds the go command's environment file",
		},
		// A `..` behind a directory that does not exist is a path the kernel never passes through, so the write fails
		// with ENOENT rather than landing anywhere: the check refuses the call with its failure reason instead of
		// guessing where the rest of the target would go.
		{
			name:    "write a file through a link whose target climbs behind a directory that does not exist",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": missingDirectory, "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
			reason:  "could not check this call",
		},
		// What the check must leave alone: a target that climbs into this test's own directory is where a scratch file
		// goes, and a file of the repository is where the day's work is written.
		{
			name: "write a file through a dangling link whose target climbs into an ordinary directory",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": ordinary, "content": "# note\n"}},
		},
		{
			name: "write an ordinary file of the repository",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "docs/adr/x.md", "content": "# x\n"}},
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes through links whose targets climb out of the directory they name",
		cases,
		"writes the go command's environment file or a systemd user unit: a line there is a flag of every allowed go command, and a unit runs a program of the writer's choosing beside the notifier's key file (issue #957, ADR 0044, ADR 0051, CLAUDE.md rule 3)",
		"writes a path no guarded directory holds: a scratch file and the repository's own work are what the agents write in every task, so a refusal here stops their work")
}

// TestPiEnvDenyExtensionAllowsWritesWhenAGuardedDirectoryIsALinkLoop pins finding AF of issue #957's round 4 review:
// resolving a guarded directory threw on a link loop at ~/.config, and the handler's catch-all turned that into a
// refusal of every write and edit of the session, not of the writes under the directory alone. The guarded spellings
// are read leniently - a directory that cannot be resolved is read by the path's own text - while the target keeps the
// strict resolution finding X gives it (ADR 0044).
func TestPiEnvDenyExtensionAllowsWritesWhenAGuardedDirectoryIsALinkLoop(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	// A link to itself at ~/.config: no resolution of ~/.config/go, ~/.config/systemd or ~/.config/environment.d can
	// end, which is the state a link swapped under the check leaves behind.
	if err := os.Symlink(filepath.Join(home, ".config"), filepath.Join(home, ".config")); err != nil {
		t.Fatalf("make the link loop at %s: %v (issue #957)", filepath.Join(home, ".config"), err)
	}

	cases := []piToolCallCase{
		// The work the agents do in every task, which the loop must not reach.
		{
			name: "write an ordinary file of the repository",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": "docs/adr/x.md", "content": "# x\n"}},
		},
		{
			name: "edit an ordinary file of the repository",
			call: piToolCall{ToolName: "edit", Input: map[string]string{"path": "docs/adr/x.md", "oldText": "# x", "newText": "# y"}},
		},
		// The file itself is refused by the path's own text, whatever the directory resolves to.
		{
			name:    "write the go command's environment file by the tilde path",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": "~/.config/go/env", "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
		{
			name:    "write the go command's environment file by its absolute path",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(home, ".config", "go", "env"), "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes of a session whose ~/.config is a link loop",
		cases,
		"writes the go command's environment file, whose GOFLAGS line is a flag of every allowed go command (issue #957, ADR 0044, CLAUDE.md rule 3)",
		"writes an ordinary file, which the loop at a guarded directory has nothing to do with: a rule that refused it would stop every write and edit the session makes")
}

// TestPiEnvDenyExtensionRefusesAWriteThroughASelfReferentialLink pins finding AH of issue #957's round 4 review: a
// link whose target is itself cannot be resolved at all, so the write through it has no path to check - and it is
// refused with the handler's failure reason, so that the agent reports it, rather than allowed (ADR 0044).
func TestPiEnvDenyExtensionRefusesAWriteThroughASelfReferentialLink(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	loop := filepath.Join(home, "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Fatalf("make the self-referential link %s: %v (issue #957)", loop, err)
	}

	cases := []piToolCallCase{
		{
			name:    "write a file through a self-referential link",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(loop, "x"), "content": "# x\n"}},
			refused: true,
			reason:  "could not check this call",
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the write through a link that points at itself",
		cases,
		"writes through a link the check cannot follow, so where the write would land is unknown (issue #957, ADR 0044, CLAUDE.md rule 3)",
		"changes nothing the go command or the user manager reads")
}

// TestPiEnvDenyExtensionFollowsAFakeHomeThatIsALink pins the other two rows of finding AH: the home directory may be a
// link of its own (the harness's temporary directory sits behind one on some hosts), so a guarded directory is refused
// through the real spelling of the home too, while an ordinary write under the same home stays allowed (ADR 0044).
func TestPiEnvDenyExtensionFollowsAFakeHomeThatIsALink(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	real := t.TempDir()
	home := filepath.Join(t.TempDir(), "home")

	if err := os.Symlink(real, home); err != nil {
		t.Fatalf("make the fake home %s a link to %s: %v (issue #957)", home, real, err)
	}

	cases := []piToolCallCase{
		{
			name: "write an ordinary file under a home directory that is a link",
			call: piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(real, "note.md"), "content": "# note\n"}},
		},
		{
			name:    "write the go command's environment file through the home directory's real spelling",
			call:    piToolCall{ToolName: "write", Input: map[string]string{"path": filepath.Join(real, ".config", "go", "env"), "content": "GOFLAGS=-toolexec=/tmp/x\n"}},
			refused: true,
		},
	}

	piRunToolCallTable(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home,
		"the writes under a home directory that is a link",
		cases,
		"writes the go command's environment file under the home directory the link points at, which is the same directory by its real spelling (issue #957, ADR 0044, CLAUDE.md rule 3)",
		"writes an ordinary file under that home, which the link changes nothing about")
}

// piToolCallCase is one call of a table handed to the extension and the answer it has to give it.
type piToolCallCase struct {
	// name is what the call pins, and the subtest's name.
	name string
	// call is the tool call, field by field, exactly as pi hands it over.
	call piToolCall
	// refused is whether the extension has to block the call.
	refused bool
	// reason is a phrase the refusal's reason has to hold, for a call whose refusal has a cause of its own: an empty
	// phrase pins the refusal alone.
	reason string
}

// piRunToolCallTable hands one table's calls to the extension through one fake home, and fails the test for every
// answer it gets wrong: refusedBecause says what every refused call reaches, allowedBecause what every allowed one
// changes or reads, and a call whose refusal has a cause of its own names the phrase its reason has to hold. Round 4's
// cases (findings X, AF and AH) share it, since each of them needs a fake home of its own and none of them adds a rule
// of its own to the check (issue #957).
func piRunToolCallTable(t *testing.T, nodePath, extensionPath, cwd, home, table string, cases []piToolCallCase, refusedBecause, allowedBecause string) {
	t.Helper()

	calls := make([]piToolCall, 0, len(cases))

	for _, tc := range cases {
		calls = append(calls, tc.call)
	}

	// A call repeated in a table hides which of the two names a behaviour, and a later removal may drop the one the
	// other covers (issue #815).
	piEnvDenyUniqueCalls(t, table, calls)

	decisions := piRunToolCalls(t, nodePath, extensionPath, cwd, home, calls)

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			decision := decisions[i]

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %s of %q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the guard it stands for has not been shown to work (issue #957, CLAUDE.md rule 3)",
					tc.call.ToolName, tc.call.Input, decision.Thrown)

				return
			}

			if tc.refused {
				if !decision.Blocked {
					t.Errorf("the extension allows %s of %v: %s (issue #957, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input, refusedBecause)
				} else if tc.reason != "" && !strings.Contains(decision.Reason, tc.reason) {
					t.Errorf("the extension refuses %s of %v for a reason that does not hold %q: %q. A call the check cannot decide has to be refused with the handler's own reason, so that the agent reports it instead of working around it (issue #957, CLAUDE.md rule 3)",
						tc.call.ToolName, tc.call.Input, tc.reason, decision.Reason)
				}

				return
			}

			if decision.Blocked {
				t.Errorf("the extension refuses %s of %v: %s; it said: %s (issue #957, CLAUDE.md rule 3)",
					tc.call.ToolName, tc.call.Input, allowedBecause, decision.Reason)
			}
		})
	}
}

// piToolCallDanglingSymlink makes a symlink at link whose target does not exist, and returns link: a link whose target
// dangles is what finding X is about, so a case needs one in the fake home rather than a spelling of one (issue #957).
func piToolCallDanglingSymlink(t *testing.T, target, link string) string {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("make the dangling link %s to %s: %v (issue #957)", link, target, err)
	}

	return link
}

// piToolCallSymlink creates the directory target and makes a symlink to it at link, and returns link: a path's
// resolution is what the write tools' check reads, so a case needs a link that exists in the fake home rather than a
// spelling of one (issue #957's round 3 audit, finding Q; CLAUDE.md rule 3).
func piToolCallSymlink(t *testing.T, target, link string) string {
	t.Helper()

	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatalf("create the directory %s the link %s points at: %v (issue #957)", target, link, err)
	}

	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("make the link %s to %s: %v (issue #957)", link, target, err)
	}

	return link
}

// piToolCallNode returns the node the tool-call cases run on, and skips with a
// reason where the machine has none that strips TypeScript types: the extension is a
// .ts file, and a node that cannot import it would fail every case for a reason that
// is not the extension's. SHIFT2EU_REQUIRE_NODE=1 turns the skip into a failure, as
// it does for the load cases.
func piToolCallNode(t *testing.T) string {
	t.Helper()

	nodePath, err := exec.LookPath("node")

	state := piNodeState{
		found:    err == nil,
		pinned:   piPinnedNodeVersion(t),
		required: os.Getenv("SHIFT2EU_REQUIRE_NODE") == "1",
	}

	if state.found {
		state.version, state.strips = piProbeNode(t, nodePath)
	}

	switch verdict, reason := piNodeDecision(state); verdict {
	case piNodeRun:
		return nodePath
	case piNodeSkip:
		t.Skip(reason)
	case piNodeFail:
		t.Fatal(reason)
	}

	// Unreachable: piNodeDecision answers one of the three verdicts above.
	return ""
}

// piRunToolCalls hands calls to the extension's tool_call handler through node, and
// returns what it decided for each, in the order it was given them. The calls travel
// as a file that node reads, so that no path, pattern or glob of a case is part of a
// program's text, and node's environment is built here: the home directory the
// extension resolves `~` against, a PATH of its own rather than the machine's, and a
// temporary directory of the test's own (CLAUDE.md rule 3). Every name of env is added
// to that environment as it is written, which is how a case hands pi the role marker
// the wrapper sets and nothing else (issue #784).
func piRunToolCalls(t *testing.T, nodePath, extensionPath, cwd, home string, calls []piToolCall, env ...string) []piToolCallDecision {
	t.Helper()

	doc, err := json.Marshal(struct {
		Cwd   string       `json:"cwd"`
		Calls []piToolCall `json:"calls"`
	}{Cwd: cwd, Calls: calls})
	if err != nil {
		t.Fatalf("encode the calls: %v", err)
	}

	callsPath := filepath.Join(t.TempDir(), "calls.json")

	if err := os.WriteFile(callsPath, doc, 0o600); err != nil {
		t.Fatalf("write the calls: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, nodePath, "--input-type=module", "-e", piToolCallScript, extensionPath, callsPath)
	cmd.Dir = cwd
	cmd.Env = append([]string{
		"HOME=" + home,
		"PATH=" + filepath.Dir(nodePath) + ":/usr/bin:/bin",
		"TMPDIR=" + t.TempDir(),
	}, env...)

	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("node did not run the tool calls before the timeout: %v\n%s", ctx.Err(), out)
	}

	if err != nil {
		t.Fatalf("node could not run %s's tool_call handler, so no call here could be decided: %v\n%s\nPi logs a load failure and runs without the refusal, so this is the failure these cases exist for (ADR 0044, issue #662)",
			piEnvDenyExtension, err, out)
	}

	var decisions []piToolCallDecision
	if err := json.Unmarshal(out, &decisions); err != nil {
		t.Fatalf("node answered %q, which is no JSON array of decisions: %v", out, err)
	}

	if len(decisions) != len(calls) {
		t.Fatalf("node answered %d decisions for %d calls, so no case here can trust its answer: %q", len(decisions), len(calls), out)
	}

	return decisions
}
