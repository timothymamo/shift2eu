/**
 * Refuses the commands that print the environment (CLAUDE.md rule 3, issue #540, ADR 0044).
 *
 * The tester's and the reviewer's pi ask for nothing, and the environment holds the agents' API keys. This
 * extension, whose root-owned installed copy their one wrapper loads by --extension (pi starts with --no-approve
 * --no-extensions, so the project's copy is never discovered: the launch wrapper agents-host installs, issue #702),
 * hooks `tool_call`,
 * the event that sees a tool call before it runs, and blocks:
 *
 * - a bash call whose command is longer than 32 KB, unread (the patterns are quadratic on one long line);
 * - a bash call whose command matches any pattern of ../deny-env-printing.json;
 * - for the reviewer (SHIFT2EU_PI_ROLE=reviewer, which the wrapper sets, issue #784), a bash call whose command
 *   matches any of the list's reviewerPatterns, for the list's reviewerReason: the git and gh writes and the deck's
 *   and VM's make steps a review
 *   never needs; only the tester (exactly `tester`) and a pi started with no or an empty marker keep the first list
 *   alone, and any other value gets the reviewer's list (fail closed);
 * - a file-tool call (read, grep, find, ls, edit, write) whose path, normalised as pi normalises it (a
 *   leading `@`, a `file://` URL, Unicode spaces, `~`, `..`) and resolved against the working directory,
 *   is /proc, ~/.config/dot-agent-deck, ~/.config/shift2eu (the agents App's token folder, issue #662) or
 *   /etc/shift2eu (the local Collector's key file, PRD #646) or lies under one of them, or whose path, glob or pattern names the deck's file of keys, daemon.env,
 *   or its directory, or whose path names the App's folder; a grep or find pattern or glob naming the App's
 *   folder or files (agents-app-*) is allowed, since a pattern is text the walk looks for, a glob only
 *   filters the names the walk reports, and the walk's path is checked (issue #691);
 * - a grep or find call whose path is an ancestor of one of those directories (`~`, `/`, and every spelling that
 *   resolves to one, such as `//`, `/.`, `/..` or enough `../`), which its walk reaches; a call with no
 *   path is checked as the working directory, where pi runs it;
 * - an edit or write call whose resolved path lies under ~/.config/systemd, ~/.local/share/systemd,
 *   /run/user (or /var/run/user, the same directory through the /var/run symlink) or ~/.config/environment.d,
 *   which set what the user manager runs, the notifier's timer among them (issue #754, ADR 0051); a read of
 *   them stays allowed, and the same for ~/.config/go, the go command's environment directory (issue #957), and
 *   for the paths every role shares (issue #978): the go command's module and build caches (~/go/pkg/mod,
 *   ~/.cache/go-build), git's global configuration (~/.gitconfig, ~/.config/git) and the shell startup files
 *   (~/.bashrc, ~/.profile, ~/.bash_profile, ~/.bash_login, ~/.bash_logout) and the directories every role's
 *   shell searches before the system's (~/go/bin, ~/.local/bin, issue #958), and the trees that hold the programs
 *   every role starts (~/.local/state/dot-agent-deck/telemetry/bin, ~/.local/share/claude,
 *   ~/.local/lib/node_modules, issue #958's round-2 audit), and the repository's own git configuration
 *   (.git/config, .git/config.worktree, .git/worktrees/<name>/config.worktree, found by the path's shape, issue
 *   #999), each group with its own reason. For
 *   these write checks the path is read twice, as written and with the links of its deepest existing ancestor
 *   resolved, so a link made earlier to one of the directories is the directory (finding Q), a dangling link
 *   followed to its target (finding X, at most 40 links); a path whose ancestor cannot be resolved for a reason
 *   other than its absence is refused, while a guarded directory that cannot be resolved is read as written
 *   (finding AF). An existing target with more than one link is also compared by device and inode with every
 *   guarded file and every entry directly under a guarded directory but the two caches, so a hard link to one of
 *   them is refused for its group's reason (issue #958's audit, finding S5); a stat failure other than ENOENT
 *   refuses the call. The other checks are lexical.
 *
 * The patterns are data, pinned by test/architecture/pienvdeny_test.go, and are written to the syntax Go's
 * RE2 and JavaScript share (no lookaround, no backreference, no inline flag).
 *
 * What fails closed and what does not: pi logs an extension that fails to load and carries on without it,
 * so a load failure fails open. The top level therefore does nothing that can throw, and the factory never
 * throws: when the list cannot be found, read or parsed, or a pattern does not compile, every bash call is
 * refused with a reason that says so, and a handler that throws on a call refuses that call. It is a second
 * layer beside the rule, not a boundary: the Lima VM is the boundary (ADR 0003).
 *
 * The extension imports pi's package for types alone (`import type` is erased): the guard must not depend
 * at run time on the module whose behaviour it guards.
 */

import type { BigIntStats } from "node:fs";
import { lstatSync, readdirSync, readFileSync, readlinkSync, realpathSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

// The deck's file of the agents' keys (CLAUDE.md rule 3), refused by name wherever a file tool is pointed.
const deckKeyFile = "daemon.env";

// The file tools whose path, glob or pattern a call is refused for.
const fileTools = new Set(["read", "grep", "find", "ls", "edit", "write"]);

// The file tools that read the contents of a whole directory tree (pi runs grep as `rg --hidden`): a call
// of one is refused also when its resolved path is an ancestor of a refused directory (`~`, `/`, or `..`
// up to either), since the walk reaches it; a call with no path walks the working directory, so it is
// checked as `.`.
const recursiveTools = new Set(["grep", "find"]);

// The longest bash command matched against the patterns. The prefix patterns cost time quadratic in the
// length of one line full of separators (100 KB of minified JSON in an `echo '...'` took 35 s in Node), so
// a longer command is refused unread rather than stalling the call.
const maxCommandLength = 32 * 1024;

const longCommandReason = `Refused: bash commands over ${maxCommandLength} characters (32 KB) are refused unread (CLAUDE.md, rule 3, ADR 0044); write the content with the write tool and pass the file to a shorter command.`;

type DenyList = { reason: string; patterns: RegExp[]; reviewerReason: string; reviewerPatterns: RegExp[] };

type Loaded = { list: DenyList; listPath: string } | { failure: string; listPath: string };

// The variable the launch wrapper (installed from agents-host) sets to the role word it was started with, tester
// or reviewer, whatever the pane's environment held (issue #784). It is read once, when pi loads the extension: a command the agent runs
// changes its own shell's environment, never pi's.
const roleMarker = "SHIFT2EU_PI_ROLE";

// The reviewer gets the list's reviewerPatterns beside its patterns: the git and gh writes and the deck's and the VM's
// steps a review never needs (issue #784, ADR 0044, ADR 0054). The reviewer reads diffs, commit messages, PR bodies
// and comments other agents wrote, and pi asks it for no permission, so an instruction in that text is what it can
// follow. A pattern refusal is defence in depth, not a boundary: a program the agent writes and runs gets past it.
// Only the tester's exact word, or no marker at all (a pi started by hand), keeps the first list alone: every other
// value, `Reviewer`, `reviewer ` or a role the wrapper does not know, gets the reviewer's list (fail closed).
// The reason a refusal of reviewerPatterns gives is the list's reviewerReason, beside the patterns it explains, so the
// text the reviewer reads cannot drift from the writes the list refuses (issue #777, the reviewer's finding 4).
const testerRole = "tester";

function loadDenyList(): Loaded {
	let listPath = "../deny-env-printing.json";

	try {
		listPath = join(dirname(fileURLToPath(import.meta.url)), "..", "deny-env-printing.json");

		const doc: unknown = JSON.parse(readFileSync(listPath, "utf8"));
		if (typeof doc !== "object" || doc === null) {
			return { failure: "the list is no JSON object", listPath };
		}

		const { reason, patterns, reviewerReason, reviewerPatterns } = doc as {
			reason?: unknown;
			patterns?: unknown;
			reviewerReason?: unknown;
			reviewerPatterns?: unknown;
		};
		if (typeof reason !== "string" || reason.trim() === "") {
			return { failure: "the list gives no reason", listPath };
		}

		if (!Array.isArray(patterns) || patterns.length === 0 || !patterns.every((p) => typeof p === "string")) {
			return { failure: "the list holds no patterns, or one that is no string", listPath };
		}

		// The reviewer's list is required as the first one is: a list without it would leave the reviewer every write,
		// so its absence is a load failure, which refuses every bash call for both roles.
		if (
			!Array.isArray(reviewerPatterns) ||
			reviewerPatterns.length === 0 ||
			!reviewerPatterns.every((p) => typeof p === "string")
		) {
			return { failure: "the list holds no reviewerPatterns, or one that is no string", listPath };
		}

		// The reviewer's reason is loaded as the first one is: a refusal of reviewerPatterns without it would tell the
		// reviewer nothing the file holds (issue #777, the reviewer's finding 4).
		if (typeof reviewerReason !== "string" || reviewerReason.trim() === "") {
			return { failure: "the list gives no reviewerReason", listPath };
		}

		return {
			list: {
				reason,
				reviewerReason,
				patterns: patterns.map((p: string) => new RegExp(p)),
				reviewerPatterns: reviewerPatterns.map((p: string) => new RegExp(p)),
			},
			listPath,
		};
	} catch (err) {
		return { failure: err instanceof Error ? err.message : String(err), listPath };
	}
}

// The deck's directory under the home directory, which holds the file of keys and whatever else the deck
// keeps there: refused whole, by resolved path and by name in a glob or pattern.
const deckKeyDirectory = ".config/dot-agent-deck";

// The spellings of that directory a path normalises or a glob names (`.config//dot-agent-deck`,
// `.config/./dot-agent-deck`, `.config/dot-agent*`), refused in a glob or pattern as the list refuses
// them in a bash command.
const deckDirectorySpelling = /\.config[/.]*\/dot-agent/;

// The folder under the home directory that holds the agents App's token file, agents-app-token, and the
// identity file agents-host's tooling writes beside it (ADR 0031, issue #662): the one GitHub credential every
// agent pushes with. Refused whole, by resolved path, as an ancestor of a grep or find, and by its spellings
// in a path. A search pattern or glob may name it: a pattern is text to look for and a glob filters the
// names the walk reports, neither is a place the walk goes (issue #691).
const appTokenDirectory = ".config/shift2eu";

// The folder's spellings a path names (`.config//shift2eu`, `.config/./shift2eu`), as the list refuses them
// in a bash command. `~/.local/state/shift2eu` and a checkout named shift2eu are not it.
const appTokenDirectorySpelling = /\.config[/.]*\/shift2eu\b/;

// The folder in the VM that holds the local OpenTelemetry Collector's key file, otelcol.env, the Honeycomb
// ingest key the Collector's EnvironmentFile= reads (PRD #646 decision 5, M1.5): refused whole, by resolved
// path and as an ancestor of a grep or find, as /proc is. Its configuration lies there too and holds no value, but
// it comes from agents-host, the repository the VM is built from (issue #916), and is read there.
const collectorKeyDirectory = "/etc/shift2eu";

const collectorKeyReason = `Refused: ${collectorKeyDirectory} holds the Collector's key file otelcol.env, the Honeycomb ingest key; never read it or search under it or above it. The Collector's configuration comes from agents-host (CLAUDE.md, rule 3, PRD #646).`;

// The Unicode spaces pi maps to a plain space before it reads a path: U+00A0, U+2000 to U+200A, U+202F,
// U+205F and U+3000. The class is built from their code points so that this file holds only ASCII.
// The code points are constants, so the top level does nothing that can throw: a load failure fails open
// and pi runs without this refusal (ADR 0044), and TestPiEnvDenyExtensionLoads fails if it throws.
const unicodeSpaces = new RegExp(
	"[" +
		String.fromCodePoint(0x00a0, 0x2000) +
		"-" +
		String.fromCodePoint(0x200a, 0x202f, 0x205f, 0x3000) +
		"]",
	"g",
);

// resolvePath resolves a file tool's path as pi's resolveToCwd and normalizePath do: one leading `@`
// (pi's shorthand for a path) is dropped, a `file://` URL becomes its path, the Unicode spaces become
// plain ones, a leading `~` is the home directory, a relative path is under the working directory and
// `..` is normalised. A URL that does not convert throws, and the handler refuses the call: a fallback
// to the raw value would resolve `file:///proc/...` as a relative path and allow it.
function resolvePath(path: string, cwd: string): string {
	let expanded = path.startsWith("@") ? path.slice(1) : path;
	if (expanded.startsWith("file://")) {
		expanded = fileURLToPath(expanded);
	}

	expanded = expanded.replace(unicodeSpaces, " ");
	if (expanded === "~" || expanded.startsWith("~/")) {
		expanded = homedir() + expanded.slice(1);
	}

	return resolve(cwd, expanded);
}

// realPath resolves the symlinks of a write tool's path (issue #957, round 3's audit, finding Q): the deepest
// ancestor that exists is resolved with realpathSync and the part below it, which does not exist yet, is joined
// back on, so a link made earlier to a guarded directory (`ln -s ~/.config/go /tmp/l`, then a write of /tmp/l/env)
// is read as the directory it points to. A component that does not exist but is a link (a dangling link, round 4's
// audit, finding X: `ln -s ~/.config/go/env /tmp/d`, then a write of /tmp/d) is replaced by its target, read with
// readlinkSync and resolved against the real path of the link's directory (round 5's audit, finding AJ: that directory
// may itself be reached through a link, `ln -s ~/.config/a /tmp/l` and a dangling `../go/env` in it, written as
// /tmp/l/d), and the walk starts again from there: the write lands where
// the link points, which realpathSync alone never reports for a target that does not exist yet. At most maxLinkHops
// links are followed so, as the kernel's own limit does, and the call is refused past them. Only ENOENT walks up one
// level; any other failure (ELOOP, EACCES, ENOTDIR) throws, and the handler refuses the call rather than guess where
// the write would land.
const maxLinkHops = 40;

function errorCode(error: unknown): unknown {
	return (error as { code?: unknown } | undefined)?.code;
}

// followLink reads a dangling link's target as the kernel does: component by component, from the directory the link
// really lives in (round 5's audit, finding AJ: that directory may itself be reached through a link), or from the root
// for an absolute target. A `..` is the parent of the real directory reached so far, never a lexical step back over
// the text before it (round 6's audit, finding M1: in `x/../go/env`, with x a link to ~/.config/a, the kernel climbs
// out of ~/.config/a into ~/.config, where a lexical reading stays beside the link). A component that exists is
// resolved with realpathSync, so a link among the target's components is followed too. From the first component that
// does not exist the rest is joined on as written and handed back to realPath's walk, which follows a dangling link
// among them; a `..` after that component throws, and the handler refuses the call: the kernel cannot pass through a
// directory that does not exist, so no such write lands, and guessing where it would is not the check's to do.
function followLink(link: string): string {
	const target = readlinkSync(link);
	let base = target.startsWith("/") ? "/" : realpathSync(dirname(link));
	const parts = target.split("/").filter((part) => part !== "" && part !== ".");
	for (let i = 0; i < parts.length; i++) {
		const part = parts[i];
		if (part === "..") {
			base = dirname(base);
			continue;
		}

		try {
			base = realpathSync(join(base, part));
		} catch (error) {
			if (errorCode(error) !== "ENOENT") {
				throw error;
			}

			const rest = parts.slice(i);
			if (rest.includes("..")) {
				throw new Error(`the target of ${link} climbs out of ${join(base, part)}, which does not exist`);
			}

			return join(base, ...rest);
		}
	}

	return base;
}

function realPath(absolute: string): string {
	const missing: string[] = [];
	let current = absolute;
	let hops = 0;
	for (;;) {
		try {
			return join(realpathSync(current), ...missing.reverse());
		} catch (error) {
			if (errorCode(error) !== "ENOENT") {
				throw error;
			}

			let link = false;
			try {
				link = lstatSync(current).isSymbolicLink();
			} catch (lstatError) {
				if (errorCode(lstatError) !== "ENOENT") {
					throw lstatError;
				}
			}

			if (link) {
				hops++;
				if (hops > maxLinkHops) {
					throw new Error(`more than ${maxLinkHops} links to follow from ${absolute}`);
				}

				current = followLink(current);
				continue;
			}

			const parent = dirname(current);
			if (parent === current) {
				throw error;
			}

			missing.push(basename(current));
			current = parent;
		}
	}
}

// safeRealPath resolves a guarded directory's spelling as realPath does, and falls back to the spelling as written when
// it cannot be resolved (round 4's review, finding AF): a link loop or an unreadable directory at ~/.config would
// otherwise throw for every write and edit of the session, which the handler refuses, while a write under the
// directory is still refused by the path's own text and by the target's strict resolution.
function safeRealPath(directory: string): string {
	try {
		return realPath(directory);
	} catch {
		return directory;
	}
}

// under tells whether absolute is directory or below it. A directory that already ends in `/` (the root,
// `/`) is its own prefix: appending another `/` would ask for `//`, which no resolved path starts with.
function under(absolute: string, directory: string): boolean {
	const prefix = directory.endsWith("/") ? directory : `${directory}/`;
	return absolute === directory || absolute.startsWith(prefix);
}

const procReason =
	"Refused: /proc holds the environment of every process, which holds the agents' API keys (CLAUDE.md, rule 3).";

const keyFileReason = `Refused: ${deckKeyFile} and ~/${deckKeyDirectory} hold the agents' API keys; never read them (CLAUDE.md, rule 3).`;

const appTokenReason = `Refused: ~/${appTokenDirectory} holds the agents App's token file, agents-app-token, the GitHub credential every agent pushes with; never read it, search under it or above it, or name it in a path; a search pattern or glob may name it (CLAUDE.md, rule 3, ADR 0031).`;

// The file tools that change a file: the systemd user paths below are refused to them alone.
const writeTools = new Set(["edit", "write"]);

// The user manager's search path and its environment configuration (issue #754, ADR 0051): the VM's timer
// runs the notifier as the VM user, so a unit, a drop-in (a top-level service.d/ one applies to every user
// service), user.conf or its drop-ins, or an environment.d file (configuration the manager's environment
// generator reads) written there changes what the timer runs, beside the notifier's key file. The whole of
// ~/.config/systemd is refused, not user/ alone (user.conf, user.conf.d/, user.control/ sit beside it), and
// /run/user is refused whole rather than /run/user/<uid>/systemd, the manager's runtime and transient units,
// so no uid has to be looked up. /var/run is a symlink to /run, and the check is lexical, so /var/run/user is
// named beside it. A write or an edit under any of them is refused; a read changes nothing.
const systemdUserHomeDirectories = [".config/systemd", ".local/share/systemd", ".config/environment.d"];

const systemdUserRuntimeDirectories = ["/run/user", "/var/run/user"];

const systemdUserReason =
	"Refused: ~/.config/systemd, ~/.local/share/systemd, /run/user (and /var/run/user) and ~/.config/environment.d set what the user manager runs, the notifier's timer among them; never write or edit under them. The VM's units come from agents-host (CLAUDE.md, rule 3, issue #754, ADR 0051).";

// The go command's environment directory (issue #957, ADR 0044): `go env GOENV` reports ~/.config/go/env by
// default, and a `GOFLAGS=-toolexec=...` line written there is a flag of every go command the roles run, so a
// program of the writer's choosing runs under the allow rule written for the go command's own work. The whole
// directory is refused, not env alone, so neither a file beside it nor a later relocation within it is a way in.
// A write or an edit under it is refused; a read changes nothing. The bash list refuses the file's path and its
// writers on a command line.
const goEnvHomeDirectory = ".config/go";

const goEnvReason =
	"Refused: ~/.config/go holds the go command's environment file (go env GOENV), whose GOFLAGS line is a flag of every go command, -toolexec and -exec included; never write or edit under it. Set a flag a task needs on the go command's own command line (CLAUDE.md, rule 3, issue #957, ADR 0044).";

// The paths every role shares (issue #978, ADR 0044): each is what another role's build, git or shell runs, so a
// write or an edit of one is refused, through the path as written and through a link, as for ~/.config/go above. A
// file is refused itself, a directory with everything under it; a read changes nothing. Each group has its own reason.
// The go command's own writes into its caches are its process's, not a file tool's, and stay allowed.
const sharedPathGroups: { paths: string[]; reason: string }[] = [
	{
		// The go command trusts an extracted module directory and a build cache entry without checking them again, so a
		// planted module version or cache entry becomes another role's compiled package or test result. Only the go
		// build cache is guarded, never all of ~/.cache (golangci-lint's cache sits beside it).
		paths: ["go/pkg/mod", ".cache/go-build"],
		reason:
			"Refused: ~/go/pkg/mod and ~/.cache/go-build are the go command's module and build caches, which every role's go command trusts without checking them again; never write or edit under them. go clean -cache and go clean -modcache are fine (CLAUDE.md, rule 3, issue #978, ADR 0044).",
	},
	{
		// git's global configuration runs programs for every role's git: core.hooksPath, core.fsmonitor, an alias with
		// a `!`, a credential helper, an include.path.
		paths: [".gitconfig", ".config/git"],
		reason:
			"Refused: ~/.gitconfig and ~/.config/git hold git's global configuration, which runs programs for every role's git (core.hooksPath, an alias, a credential helper); never write or edit them. Set a value the repository needs with git config in the repository (CLAUDE.md, rule 3, issue #978, ADR 0044).",
	},
	{
		// The shell startup files run a line in every later shell of every role, before any refusal reads a command,
		// and the tester's marker logic that keeps the agents' keys out of its login shells lives in them.
		// ~/.bash_logout runs as every login shell ends, as the others run as it starts (issue #958's audit, finding N1).
		paths: [".bashrc", ".profile", ".bash_profile", ".bash_login", ".bash_logout"],
		reason:
			"Refused: ~/.bashrc, ~/.profile, ~/.bash_profile, ~/.bash_login and ~/.bash_logout run in every later shell of every role, before any refusal reads a command; never write or edit them. The VM's shell setup comes from agents-host (CLAUDE.md, rule 3, issue #978, ADR 0044).",
	},
	{
		// The directories PATH names before /usr/local/go/bin and /usr/bin, which the agents' user owns: a program
		// written there runs under the name of a command the next role's shell resolves (go, git), with that role's
		// keys in the environment (issue #958's audit, finding S7). ~/.local/share and the rest of ~/go stay writable.
		paths: ["go/bin", ".local/bin"],
		reason:
			"Refused: ~/go/bin and ~/.local/bin come before the system's directories in every role's PATH, so a file written there runs in place of the command it is named after; never write or edit under them. Tools come from agents-host or a pin the repository fetches (CLAUDE.md, rules 3 and 11, issue #958, ADR 0044).",
	},
	{
		// The first PATH entry, the deck's telemetry shims, and the trees the programs in ~/.local/bin link to: the
		// claude versions and the user's npm prefix, where pi's cli.js lives (issue #958's round-2 audit, finding
		// S1). A file written there runs as claude, pi or a command every later role's shell resolves. These guards
		// are a second layer: the real boundary for the agents' own programs is agents-host, which installs them
		// root-owned and read-only for the agents' user. ~/.local/share and ~/.local/lib stay writable beside them.
		paths: [".local/state/dot-agent-deck/telemetry/bin", ".local/share/claude", ".local/lib/node_modules"],
		reason:
			"Refused: ~/.local/state/dot-agent-deck/telemetry/bin, ~/.local/share/claude and ~/.local/lib/node_modules hold the programs every role starts (the first PATH entry, claude and pi), so a file written there runs in their place; never write or edit under them. The agents' programs come from agents-host (CLAUDE.md, rules 3 and 11, issue #958, ADR 0044).",
	},
];

// The repository's own git configuration (issue #999, ADR 0044): every role's git in the shared checkout reads
// <repo>/.git/config, <repo>/.git/config.worktree and a linked worktree's <repo>/.git/worktrees/<name>/config.worktree,
// so core.hooksPath, core.fsmonitor, an alias with a `!`, a filter or diff driver, a credential helper or an include
// written there runs a program for the next role's git. The files are found by their path's shape, since no repository
// root is known to the extension: a path whose last components are one of these is refused, as written and with its
// links resolved. The flag ignores case, for a checkout on a case-insensitive file system. A read changes nothing, and
// git config in the repository, which the bash list reads, is the way to set a harmless value (make git-hooks).
const repositoryGitConfigFile = /\/\.git\/(config(\.worktree)?|worktrees\/[^/]+\/config\.worktree)$/i;

const repositoryGitConfigReason =
	"Refused: .git/config, .git/config.worktree and .git/worktrees/<name>/config.worktree are the repository's git configuration, which every role's git in the shared checkout reads, so a hook path, an alias, a filter or diff driver, a credential helper or an include written there runs a program for the next role; never write or edit them. make git-hooks sets the repository's hooks (CLAUDE.md, rule 3, issue #999, ADR 0044).";

// The guarded directories whose entries the hard-link check leaves out: the go command's caches hold hundreds of
// thousands of files, which no call can stat, and the go command itself writes them (issue #958's audit, finding S5;
// ADR 0044 records the gap).
const hardLinkUncheckedDirectories = new Set(["go/pkg/mod", ".cache/go-build"]);

// statOrNothing stats a path, following its links, with the inode as a bigint so that no inode loses precision; a path
// that does not exist is nothing, and any other failure throws, so the handler refuses the call (fail closed).
function statOrNothing(path: string): BigIntStats | undefined {
	try {
		return statSync(path, { bigint: true });
	} catch (error) {
		if (errorCode(error) === "ENOENT") {
			return undefined;
		}

		throw error;
	}
}

// guardedFiles lists the files a hard link can stand for: a guarded path that is a file, and each entry directly under
// a guarded directory, but the caches'. A directory itself has no hard link.
function guardedFiles(relative: string): string[] {
	const path = join(homedir(), relative);

	try {
		return readdirSync(path).map((entry) => join(path, entry));
	} catch (error) {
		const code = errorCode(error);
		if (code === "ENOENT") {
			return [];
		}

		if (code === "ENOTDIR") {
			return [path];
		}

		throw error;
	}
}

// hardLinkReason returns the reason of the guarded group whose file the target is another name of, compared by device
// and inode (issue #958's audit, finding S5): a hard link has a path of its own, so neither its spelling nor its links
// name the file a write of it changes. A target that does not exist, is no regular file or has one link alone is
// nobody's other name, and costs no further stat.
function hardLinkReason(target: string): string | undefined {
	const stat = statOrNothing(target);
	if (stat === undefined || !stat.isFile() || stat.nlink < 2n) {
		return undefined;
	}

	const groups = [
		{ paths: [goEnvHomeDirectory], reason: goEnvReason },
		...sharedPathGroups,
	];

	for (const group of groups) {
		for (const relative of group.paths) {
			if (hardLinkUncheckedDirectories.has(relative)) {
				continue;
			}

			for (const file of guardedFiles(relative)) {
				const other = statOrNothing(file);
				if (other !== undefined && other.dev === stat.dev && other.ino === stat.ino) {
					return group.reason;
				}
			}
		}
	}

	return undefined;
}

const handlerFailureReason =
	"Refused: the env-printing refusal could not check this call, so it is refused (CLAUDE.md, rule 3). Report this through dot-agent-deck work-done and stop.";

export default function (pi: ExtensionAPI) {
	const loaded = loadDenyList();
	// Fail closed (the audit's M3): any marker that is set and is not exactly the tester's word gets the reviewer's
	// list, so a misspelt, padded or unknown role is never left every write.
	const role = process.env[roleMarker];
	const reviewer = role !== undefined && role !== "" && role !== testerRole;

	pi.on("session_start", async (_event, ctx) => {
		try {
			if (ctx.hasUI) {
				ctx.ui.notify(
					"failure" in loaded
						? "env-printing refusal: the list could not be loaded, every bash command is refused"
						: "env-printing refusal loaded",
					"failure" in loaded ? "error" : "info",
				);
			}
		} catch {
			// A notice that cannot be shown changes nothing the refusal does.
		}
	});

	pi.on("tool_call", async (event, ctx) => {
		try {
			const input = (event.input ?? {}) as Record<string, unknown>;

			if (event.toolName === "bash") {
				if ("failure" in loaded) {
					return {
						block: true,
						reason: `Refused: the env-printing refusal list ${loaded.listPath} could not be loaded (${loaded.failure}), so every bash command is refused (CLAUDE.md, rule 3). Report this through dot-agent-deck work-done and stop.`,
					};
				}

				const command = String(input.command ?? "");
				if (command.length > maxCommandLength) {
					return { block: true, reason: longCommandReason };
				}

				if (loaded.list.patterns.some((re) => re.test(command))) {
					return { block: true, reason: loaded.list.reason };
				}

				if (reviewer && loaded.list.reviewerPatterns.some((re) => re.test(command))) {
					return { block: true, reason: loaded.list.reviewerReason };
				}

				return undefined;
			}

			if (fileTools.has(event.toolName)) {
				const cwd = typeof ctx?.cwd === "string" ? ctx.cwd : process.cwd();
				const keyDirectory = join(homedir(), deckKeyDirectory);
				const tokenDirectory = join(homedir(), appTokenDirectory);

				for (const field of ["path", "glob", "pattern"]) {
					// pi runs a file tool with no path in the working directory, so an absent path is checked as `.`.
					const value = field === "path" ? (input.path ?? ".") : input[field];
					if (typeof value !== "string") {
						continue;
					}

					if (value.includes(deckKeyFile) || value.includes(deckKeyDirectory) || deckDirectorySpelling.test(value)) {
						return { block: true, reason: keyFileReason };
					}

					// A grep or find pattern is text the walk looks for, never a file it opens, and a glob only filters
					// the names the walk reports: where the walk goes is its path, checked here and below (the folder,
					// under it and its ancestors), so a pattern or glob naming the App's folder or files is no refusal
					// (issue #662, round 3's review, finding S1; issue #691).
					if (field === "path" && appTokenDirectorySpelling.test(value)) {
						return { block: true, reason: appTokenReason };
					}

					if (field === "path") {
						const absolute = resolvePath(value, cwd);

						if (under(absolute, keyDirectory)) {
							return { block: true, reason: keyFileReason };
						}

						if (under(absolute, tokenDirectory)) {
							return { block: true, reason: appTokenReason };
						}

						if (under(absolute, "/proc")) {
							return { block: true, reason: procReason };
						}

						if (under(absolute, collectorKeyDirectory)) {
							return { block: true, reason: collectorKeyReason };
						}

						if (writeTools.has(event.toolName)) {
							// Both the path as written and the path its links resolve to, against both spellings of each
							// guarded directory: a link to the directory is the directory (finding Q), and the home
							// directory may itself sit behind a link (/tmp on macOS is /private/tmp). A guarded spelling that
							// cannot be resolved is read as written (finding AF), and the path as written is checked before
							// its resolution, which throws on a link it cannot follow and so refuses the call (finding X).
							const guardedReason = (targets: string[]) => {
								const guarded = (directory: string) => {
									const spellings = [directory, safeRealPath(directory)];
									return targets.some((target) => spellings.some((spelling) => under(target, spelling)));
								};

								if (
									systemdUserRuntimeDirectories.some(guarded) ||
									systemdUserHomeDirectories.some((directory) => guarded(join(homedir(), directory)))
								) {
									return systemdUserReason;
								}

								if (guarded(join(homedir(), goEnvHomeDirectory))) {
									return goEnvReason;
								}

								const shared = sharedPathGroups.find((group) =>
									group.paths.some((path) => guarded(join(homedir(), path))),
								);

								if (shared !== undefined) {
									return shared.reason;
								}

								if (targets.some((target) => repositoryGitConfigFile.test(target))) {
									return repositoryGitConfigReason;
								}

								return undefined;
							};

							const writeReason =
								guardedReason([absolute]) ?? guardedReason([realPath(absolute)]) ?? hardLinkReason(absolute);
							if (writeReason !== undefined) {
								return { block: true, reason: writeReason };
							}
						}

						// A grep or find rooted at an ancestor walks into the refused directory.
						if (recursiveTools.has(event.toolName)) {
							if (under(keyDirectory, absolute)) {
								return { block: true, reason: keyFileReason };
							}

							if (under(tokenDirectory, absolute)) {
								return { block: true, reason: appTokenReason };
							}

							if (under("/proc", absolute)) {
								return { block: true, reason: procReason };
							}

							if (under(collectorKeyDirectory, absolute)) {
								return { block: true, reason: collectorKeyReason };
							}
						}
					} else if (value.includes("/proc")) {
						return { block: true, reason: procReason };
					}
				}
			}

			return undefined;
		} catch {
			return { block: true, reason: handlerFailureReason };
		}
	});
}
