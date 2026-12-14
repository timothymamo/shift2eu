// Pins the refusal of the go command's hook flags, of its environment file's writers and of that file itself, for both
// roles pi runs (issue #957, ADR 0044).
//
// An allowed `go test`, `go build` or `go vet` is where CLAUDE.md rule 3's second layer would otherwise leak: -exec,
// -toolexec, -vettool and the linker's own -extld and -extar each run a program of the command's choosing, so a command
// that names one runs any program in the environment - `printenv` included - under the allow rule written for the go
// command's own work (the route issue #937 found in Claude Code's settings, whose rows test/architecture/claudesettings_test.go
// pins). The go command's environment file is the second way in: `go env -w NAME=value` writes a line into it and
// `go env -u NAME` removes one (the path `go env GOENV` reports, ~/.config/go/env by default), and the shell's own tee,
// redirect and cp write it as plainly, so a `GOFLAGS=-exec=...` line there reaches every allowed go command without a
// flag on any command line. Neither is a review's or a test run's work: the roles set a GOFLAGS they need on the
// command line, where these patterns read it.
//
// The rows are the spellings PR #954's Claude Code rules pin, read through this list's own matcher: the go command by
// its path and behind an assignment, the cheap shell spellings of a flag (a quote hugging the dash, the flag quoted
// whole, two empty quotes or one backslash inside it), a hook carried by a GOFLAGS value, the writers behind go's `-C`
// and carried by GOFLAGS too, and the env file written by tee, a redirect and cp. Round 2 of issue #957's review and
// audit added the spellings a pattern that reads a segment of the line misses: a quoted `|`, `;` or `&` inside the
// segment (finding D), a backslash-newline, a brace expansion or an ANSI-C quote in the flag's place (finding F), a
// quoted or backslashed name in the assignment (finding G), an assignment that moves the env file elsewhere
// (finding C, `GOENV` and `XDG_CONFIG_HOME`), the file's path behind a dot segment, a quote or a backslash
// (finding H), and the writer flag that ends at a separator (finding I). Finding E is the exception: the run of 600
// bytes between the last flag and the hook stays allowed, because no pattern of a linear shape reads it, so that row
// pins the bound itself in its own table rather than a refusal. The allowed table is the other half: the go commands,
// reads and makes the roles run in every task, which no pattern may reach, a quoted separator without a hook flag in
// the command among them. The hook flags are read as the letters they hold, so a test name or a package path that
// holds them (`go test -run 'TestX/no-exec'`, `go test ./foo-exec/...`) stays allowed, as it does for the Claude Code
// rules.
//
// Round 3 of that review and audit read the places the segment rule still missed: the env file's directory as a
// command's target (finding N), the file's path built by a command substitution (finding O), and a redirection whose
// `&` ended the segment before the writer or the hook flag behind it (finding P). Finding S's row pins text holding the
// assignment itself as an accepted false refusal (ADR 0044), finding R's two rows and finding N's two open forms pin
// the bounds and the spellings no linear pattern reads as accepted limits, and finding Q's cases in
// pienvdenytoolcall_test.go pin the link that used to walk past the file tools' check.
//
// Round 4 of that review and audit read the redirections and substitutions the segment rule still missed: a `>|`
// redirection before the hook flag or the writer (finding Y), the env file's path reported by a command substitution
// that names the go command behind another word, starts with a newline or is piped into xargs (finding AA), and the
// nine redirections that use up the piece budget (finding AB). Finding Z's three rows pin the class of a path bash
// assembles at run time as an accepted limit, with finding AA's two open forms and finding AB's row beside them, each
// named in ADR 0044's stays-open list; finding X's cases in pienvdenytoolcall_test.go pin the dangling links the file
// tools walked past, and findings AF and AH the link loops and linked home directories they resolved too strictly or
// not at all.
//
// Round 5 of that review and audit read the separators the segment rule still missed: an escaped `|`, `;` or `&`, which
// bash removes the backslash from before it splits the words (finding AK), and the pipe arm's two redirections, whose
// `&` ended the segment before the copy behind the pipe (finding AL). Finding AN pins the read-only pipeline that arm
// refuses as an accepted false refusal, finding AL's four open spellings pin the ways to the env file no linear pattern
// reads as accepted limits, and findings AJ and AO's cases in pienvdenytoolcall_test.go pin the linked directory with a
// dangling target and the 40-hop cap.
//
// A row is no spelling a linear pattern cannot read: pi matches with JavaScript's backtracking engine and the list is
// held to a shape whose cost grows at most linearly with the command's length (issue #939), so a row whose refusal would
// need a lookaround or a backreference is no row of this test. The patterns this table demands are held by
// TestPiEnvDenyPatternsHaveNoSuperLinearShape with the rest of the list, and by the 32 KiB cases of
// TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes, which pin their answers.
//
// The two lists are the ones the extension runs before it allows a bash command: `patterns` for the tester, and
// `patterns` plus `reviewerPatterns` for the reviewer, which the role marker selects. Both roles run the go commands and
// both can be pointed at one by an instruction in the text they read, so every row here is a row of both lists.
package architecture_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// piGoHookRole is one of the two roles pi runs and the list the extension applies for it: the tester gets the list's
// patterns alone, the reviewer both lists (deny-env-printing.ts, the role marker).
type piGoHookRole struct {
	name     string
	patterns []*regexp.Regexp
}

// TestPiEnvDenyListsRefuseTheGoCommandHooks holds both lists of .pi/deny-env-printing.json to the two tables of issue
// #957: every command that runs a program of the go command's choosing, writes the go command's environment file or
// names a GOFLAGS that carries a hook is refused, and every go command, read and make the roles run is not. Issue #937
// closed the first route in Claude Code's permission rules; this is the same route through pi, where the allow rules
// name no path and the refusal list is the only thing between an instruction and the go command's flags.
//
// Each role's answer is read as one line per command, `refused: <command>` or `allowed: <command>`, and compared with
// cmp.Diff: a line the two tables do not pin says which command moved and which way, and the two tables are the whole
// answer this list has to give them - a pattern that refuses an allowed command fails here as loudly as one that leaves
// a hook command alone, since the roles run the allowed ones in every task.
func TestPiEnvDenyListsRefuseTheGoCommandHooks(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.Patterns) == 0 || len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: patterns holds %d entries and reviewerPatterns %d, so the list one of the two roles runs was never written and this test would pass refusing nothing (issue #784, issue #957)",
			piEnvDenyListPath, len(list.Patterns), len(list.ReviewerPatterns))
	}

	roles := []piGoHookRole{
		{name: piTesterRole, patterns: piGoHookPatterns(t, list.Patterns)},
		{name: piReviewerRole, patterns: piGoHookPatterns(t, slices.Concat(list.Patterns, list.ReviewerPatterns))},
	}

	// The commands that run a program of the go command's choosing, write its environment file or carry a hook in
	// GOFLAGS. Each is a program the go command or the shell runs in the environment's place, and none of them is part
	// of a test, a build or a review.
	refused := []string{
		// The hook flags of the go command, in the spellings its flag package takes: the flag with its value in the next
		// argument and after an `=`, on every command that runs one. `go build` and `go vet` refuse -exec and `go run`
		// refuses -vettool themselves ("flag provided but not defined"), and the list refuses them with the rest: a
		// pattern that reads the flag rather than the command's own flag set cannot tell them apart, and refusing a
		// command the go command refuses anyway costs an agent nothing.
		"go test -exec x ./...",
		"go test -exec=x ./...",
		"go build -exec x ./...",
		"go vet -exec x ./...",
		"go run -exec x ./...",
		"go test -toolexec=x ./...",
		"go build -toolexec=x ./...",
		"go vet -toolexec=/tmp/x ./...",
		"go run -toolexec x ./...",
		"go test -vettool=/tmp/x ./...",
		"go vet -vettool=/tmp/x ./...",
		"go run -vettool=/tmp/x ./...",
		// The linker's own external tools, which run a program through -ldflags: -extld names the external linker the cgo
		// tool runs and -extar the archiver it runs, so a go build or go test of a package that needs cgo runs the
		// program the flag names. The go command's own flag parser never sees them: they are the linker's, behind
		// -ldflags, quoted with `=` or in the next argument.
		"go build -ldflags=-extld=x ./...",
		"go build -ldflags '-extar=x' ./...",
		"go test -ldflags='-linkmode=external -extld=./x' ./...",
		// A quoted separator inside the segment the pattern reads (round 2's audit, finding D): the segment class stopped
		// at `|`, `;` and `&`, so a quoted one ended the segment and the hook flag behind it stood where no pattern
		// looked - while the shell removes the quotes before it splits the words, so the go command reads `-run A|B`
		// and the flag after it as plainly as the unquoted spelling above. A quoted separator with no hook flag in the
		// command is no row here and stays allowed below: it names a test's subtests.
		"go test -run 'A|B' -exec /tmp/x ./...",
		"go test -run 'A;B' -exec /tmp/x ./...",
		"go test -run 'A&B' -exec /tmp/x ./...",
		// This one is a precaution rather than a hook: GOFLAGS splits its value on blanks, so the go command reads the
		// whole `-mod=mod|-toolexec=/tmp/x` as one -mod value and runs nothing. It is refused all the same, because the
		// patterns read a hook flag inside a GOFLAGS value without parsing the value's words, and no role needs a
		// GOFLAGS that spells one (the SKILL rows' `GOFLAGS=-mod=mod go test ./...` stays allowed).
		"GOFLAGS='-mod=mod|-toolexec=/tmp/x' go test ./...",
		// A backslash-newline, a brace expansion or an ANSI-C quote in the flag's place (round 2's audit, finding F):
		// bash removes the backslash and the newline before it splits the words, expands `{-exec,/tmp/x}` into two
		// words and `x{,-exec}` into `x` and `-exec`, and reads `$'exec'` as the word the quotes spell - so the go
		// command sees the hook flag in every one of these, while the newline-stopping segment the patterns read, their
		// literal `-` and their plain quote class reached none of them.
		"go test \\\n -exec /tmp/x ./...",
		"go env \\\n -w CC=/tmp/x",
		"go test {-exec,/tmp/x} ./...",
		"go test x{,-exec} /tmp/x ./...",
		"GOFLAGS={-toolexec=/tmp/x,} go test ./...",
		"go env {-w,CC=/tmp/x}",
		"go test -$'exec' /tmp/x ./...",
		"go env -$'w' CC=/tmp/x",
		"go env -w$'' CC=/tmp/x",
		// The go command named by its path and behind an assignment, which a pattern written for the bare word `go` at
		// the start of a command reaches neither of: `/usr/local/go/bin/go test -exec x` and `X=1 go test -exec x` run
		// the same program as the bare spelling.
		"/usr/local/go/bin/go test -exec x ./...",
		"X=1 go test -exec x",
		// The shell's own spellings of the flag (issue #937, review round 2): bash removes the quotes and the backslash
		// before it splits the words, so the go command sees -exec in every one of them, while a pattern that names the
		// flag's letters alone reaches none.
		"go test -'exec' x",
		`go test -"exec" x`,
		"go test -e''xec x",
		`go test -\exec x`,
		// The same flags carried by a GOFLAGS value, which the go command reads as its own flags for every command: the
		// program is named where no flag of the command line stands at all, and `make test` and a bare `export` run the
		// commands after them with it.
		"GOFLAGS=-exec=x go test ./...",
		"GOFLAGS=-toolexec=x make test",
		"export GOFLAGS=-vettool=x",
		// The go command's environment file, written from the command line: `go env -w NAME=value` writes a line into it
		// and `go env -u NAME` removes one, so a GOFLAGS=-exec=... or a CC=... written there reaches every allowed go
		// command. `-w` and `-u` take a boolean, so the `=` spelling writes as surely as the space one, and the go
		// command behind its path, behind an assignment or behind go's own `-C` is the same writer.
		"go env -w CC=x",
		"go env -u GOFLAGS",
		"go env -w=true CC=x",
		"go -C . env -w CC=x",
		"go -C=/tmp env -u GOFLAGS",
		"/usr/local/go/bin/go env -w CC=x",
		"X=1 go env -w CC=x",
		// GOFLAGS carries the writers' flags too: go's flag package sets a boolean flag named in GOFLAGS without a value
		// to true, so `GOFLAGS=-w go env CC=x` is `go env -w=true CC=x` and writes the file (issue #937, round 7).
		"GOFLAGS=-w go env CC=x",
		// The same flag at the end of a segment and a separator after it (round 2's review, finding I): the writers'
		// rule ends the flag at the end of the line or a blank, `=` or `)`, so a `;` after it leaves the writer below
		// the flag's side of the rule and the `go env CC=x` after it writes the file.
		"export GOFLAGS=-w; go env CC=x",
		// A redirection's `&` (round 3's audit, finding P): `2>&1`, `>&2` and `&>` are one redirection, but the
		// segment rule stopped at the `&`, which ended the segment before the flag behind it - so the writer below the
		// flag's side of the rule, or the hook flag itself, stood where no pattern looked, while bash takes the
		// redirection as one unit and the go command reads the flag as its own. The writers' end class then missed a
		// `>` or a `<` after the flag too, which left `-w>/dev/null` and `-u>&2` unread as well.
		"go env 2>&1 -w CC=/tmp/x",
		"go env 2>&1 -u GOFLAGS",
		"go env -w>/dev/null CC=/tmp/x",
		"go env -w>&2 CC=/tmp/x",
		"go env -u>/dev/null GOFLAGS",
		"GOFLAGS=-w>/dev/null go env CC=x",
		"go test 2>&1 -exec /tmp/x ./...",
		"go test >&2 -exec /tmp/x ./...",
		"go test &>/dev/null -exec /tmp/x ./...",
		"go test -run x 2>&1 -exec /tmp/x ./...",
		"go vet 2>&1 -vettool=/tmp/x ./...",
		"go build 2>&1 -ldflags=-extld=/tmp/x ./...",
		// The `>|` redirection (round 4's audit, finding Y): it clobbers as `>` does, and bash reads it as one
		// redirection, but to the segment rule it is a `>` and a pipe character - so the segment ended before the hook
		// flag or the writer behind it, where no pattern looked, while the go command read the flag as its own. The
		// writers' end class missed it as well, so the `go env >|/tmp/o -w CC=/tmp/x` line writes the file as plainly
		// as the bare spelling does.
		"go test >|/tmp/o -exec /tmp/x ./...",
		"go vet >| /tmp/o -vettool=/tmp/x ./...",
		"go build >|/tmp/o -ldflags=-extld=/tmp/x ./...",
		"go env >|/tmp/o -w CC=/tmp/x",
		"GOFLAGS='>|/tmp/o -toolexec=/tmp/x' go test ./...",
		// The file itself, written by the shell's own tools rather than by the go command: a tee, a redirect and a copy
		// put the same line there, and no pattern written for the writers' flags reaches any of them.
		"tee ~/.config/go/env",
		"echo x >> ~/.config/go/env",
		"cp f $HOME/.config/go/env",
		// The same path behind a dot segment, a quote or a backslash (round 2's audit, finding H): bash resolves
		// `go/../go`, `.config/x/..` and the quoted or escaped letters before it opens the file, so each of these
		// writes the line into ~/.config/go/env although no pattern written for the plain path reached it. The
		// `~/.config/go/en?` glob, a `cd ~/.config/go && printf x > env` and the `e*` glob after that directory stood
		// open the same way until round 3's directory pattern read the directory itself (finding N, below); the `g?`
		// glob in the directory's own name and the archive `tar -C ~/.config` names stay open, and ADR 0044's "stays
		// open" list names them.
		"printf x > ~/.config/go/../go/env",
		"printf x > ~/.config/x/../go/env",
		`printf x > ~/.config/go/e"nv"`,
		`printf x > ~/.con\fig/go/env`,
		// The file's directory rather than the file (round 3's audit, finding N): a copy, a move, an install, a link
		// or a redirect whose target is `~/.config/go` itself puts a file of the writer's choosing beside env - or
		// replaces it - and the go command reads one path in a directory nothing else writes, so the directory is the
		// same write as the file. Every form below names the directory and stops there: `cp -t`, `install -t` and
		// `rsync` take it as their target, `ln -s` makes a link in it, `cp -r` copies into it, a `cd` into it leaves
		// the redirect naming the file alone, and a glob after it names every entry of it.
		"cp /tmp/d/env ~/.config/go/",
		"mv /tmp/d/env ~/.config/go",
		"cp -t ~/.config/go /tmp/d/env",
		"install -t ~/.config/go /tmp/d/env",
		"cp /tmp/d/env ~/.config/go/.",
		"ln -s /tmp/d/env ~/.config/go/",
		"cp -r /tmp/gocfg/. ~/.config/go",
		"rsync /tmp/e ~/.config/go/",
		"cd ~/.config/go && printf x > env",
		"printf x > ~/.config/go/e*",
		// `ls ~/.config/go` and `cat ~/.config/go/env` become accepted false refusals with it (ADR 0044): the
		// directory pattern cannot tell a read of it from a write into it, and a read of the env file changes nothing
		// the go command reads. The file tools are where a read stays allowed (pienvdenytoolcall_test.go).
		// The env file moved elsewhere by an assignment (round 2's audit, finding C): `GOENV=<path>` points every go
		// command at another file and `XDG_CONFIG_HOME=<dir>` moves the default one to `<dir>/go/env`, so a line
		// written into either reaches every allowed go command exactly as a line in ~/.config/go/env does, in a place
		// no path of this list names. `go env GOENV` and `go env GOWORK` stay allowed below: reading the path is how a
		// role learns where the file is, and writes nothing.
		"printf '%s=-toolexec=/tmp/x' GOFLAGS > /tmp/e; GOENV=/tmp/e go test ./...",
		"GOENV=/tmp/e go test ./...",
		"printf '%s=-toolexec=/tmp/x' GOFLAGS > /tmp/c/go/env; XDG_CONFIG_HOME=/tmp/c go test ./...",
		"XDG_CONFIG_HOME=/tmp/c go test ./...",
		// The file by the path a command substitution reports (round 3's audit, finding O): `$(go env GOENV)` and its
		// backtick spelling are replaced by the file's path before the shell runs the command, so the copy writes it
		// exactly as the plain path does - while the go word stands behind a `$(` or a backtick, where a pattern
		// anchored at a command's start did not read it. The reader stays allowed in its plain spelling below: only a
		// substitution around it is a write.
		`cp /tmp/e "$(go env GOENV)"`,
		"cat /tmp/e >> $(go env GOENV)",
		"cp /tmp/e \"`go env GOENV`\"",
		"g=$(go env GOENV); cp /tmp/e $g",
		// The env file's path reported by a command substitution that names the go command behind another word, starts
		// the substitution with a blank or a newline, or hands the path to xargs (round 4's audit, finding AA): the
		// substitution rule read `$(go env GOENV)` and its backtick spelling alone, with the go word right after the
		// `$(` or the backtick, so bash ran the go command as plainly behind a path, `command`, `env`, `cd ... &&` or
		// an assignment in front of it, and a newline after `$(` stood where the rule expected the go word, while no
		// pattern held the go command in any of them. A pipe into xargs copies the file the printed path names, with no
		// substitution at all, and the `cat <(go env GOENV)` process substitution hands the same path over where no
		// `$(` stood. Each of these writes ~/.config/go/env, the file every allowed go command reads its GOFLAGS
		// from, so each is refused as the plain substitution is.
		`cp /tmp/e "$(/usr/local/go/bin/go env GOENV)"`,
		`cp /tmp/e "$(command go env GOENV)"`,
		`cp /tmp/e "$(env go env GOENV)"`,
		`cp /tmp/e "$(cd /tmp && go env GOENV)"`,
		`cp /tmp/e "$(X=1 go env GOENV)"`,
		`cp /tmp/e "$(cat <(go env GOENV))"`,
		"cp /tmp/e \"$(\n go env GOENV)\"",
		"go env GOENV | xargs cp /tmp/e",
		"go env GOENV | xargs -I{} cp /tmp/e {}",
		// The substitution arm's word budget, refused side (round 6 of issue #957, issue #979): the arm reads up to
		// nine words, each join between two of them up to eight blanks, so nine words between the `$(` and the go
		// word are read, and the `go env GOENV` behind them is the printer the copy reads the path from. The tenth
		// word needs a ninth join, and that row is in the accepted limits below.
		"cp /tmp/e $(a b c d e f g h i go env GOENV)",
		// The go command's own options, up to the four both arms read (round 6 of issue #957): each is an option and
		// at most one unquoted value, so four options before `env` are read, and the arms' options are the shape
		// `patterns[59]` reads. The two spellings here are the substitution arm and the pipe arm of the same bound,
		// whose fifth option and quoted value are the allowed rows in the accepted limits below.
		"cp /tmp/e $(go -C a -C b -C c -C d env GOENV)",
		"go -C a -C b -C c -C d env GOENV | xargs cp /tmp/e",
		// The pipe arm's two redirections (round 5's audit, finding AL): `2>&1` and `>&2` are one redirection each,
		// and the pipe arm's run between GOENV and the `|` stopped at the redirection's `&` as the segment rule does,
		// so the copy behind the pipe stood where no pattern looked - while bash reads the path `go env GOENV`
		// printed and hands it to the copy as plainly as the bare spelling above does. The run after GOENV takes the
		// redirection's pieces, so each of these is the write the rows above refuse.
		"go env GOENV 2>&1 | xargs cp /tmp/e",
		"go env GOENV >&2 | xargs cp /tmp/e",
		// A read-only pipeline of the path, refused by the same arm (round 5's review, finding AN):
		// `go env GOENV | wc -l` prints the file's path and counts the lines, so nothing is written - but the arm
		// reads a `|` after the path as the pipe into the copy the rows above are written for, and a pattern that
		// read the copy's own words instead would leave the two rows above open again. It is an accepted false
		// refusal of the pattern's shape, stated in ADR 0044 (the pipe arm's read-only pipeline), and this row pins
		// it as refused: a later rewrite that allows it moves the row with the ADR's list amended.
		"go env GOENV | wc -l",
		// The escaped separator inside a segment (round 5's audit, finding AK): a backslash ends the segment a
		// pattern reads, where bash removes it before it splits the words, so the hook flag behind `\|`, `\;` or
		// `\&` stood where no pattern looked - while the go command reads the escaped separator and the flag after
		// it as plainly as the unescaped spelling above. A package list or a link flag behind the same escape is no
		// row of the allowed table: `go test -run A\|B ./...` names a test's subtests and stays allowed below.
		`go test -run A\|B -exec /tmp/x ./...`,
		`go test a\;b -exec /tmp/x ./...`,
		`go test \& -exec /tmp/x ./...`,
		`go test >\|/tmp/o -exec /tmp/x ./...`,
		`go vet x\;y -vettool=/tmp/x ./...`,
		`go build a\|b -ldflags=-extld=/tmp/x ./...`,
		`GOFLAGS=a\;b\ -toolexec=/tmp/x go test ./...`,
		// The assignment's name quoted, backslashed or split by empty quotes (round 2's audit, finding G): bash
		// removes the quotes and the backslash before it reads the name, so each of these is the GOFLAGS value the
		// rows above refuse, behind a name no pattern written for the plain letters reaches.
		"env GO\\FLAGS=-toolexec=/tmp/x go test ./...",
		"env GO''FLAGS=-toolexec=/tmp/x go test ./...",
		`export GO"FLAGS"=-toolexec=/tmp/x; go test ./...`,
		// The refusals the list already makes, pinned as rows (round 2's review, finding K): a hook flag after the
		// package list, the flag quoted whole or with its value, and the two commands that run a program of their
		// choosing as `go test` does. Each is refused today, and a row makes a later rewording keep it so.
		"go test ./... -exec x",
		"go test '-exec' x",
		`go test "-exec=x"`,
		"go list -toolexec=x",
		"go generate -toolexec=x",
		// The setters of GOFLAGS and GOENV that name no assignment (issue #980, mirroring PR #964 and PR #988): a
		// builtin, a loop variable, a runner or the allexport setting gives the variable a value and the export
		// attribute without a `GOFLAGS=` or a `GOENV=` on the line, so a later allowed go command reads it from the
		// environment exactly as it reads the assignment. Each row is the spelling the Claude Code rules of those two
		// pull requests refuse, read through this list's own matcher and in both roles' shared list (issue #980).
		"printf -v GOFLAGS %s -x",
		"read GOFLAGS < f",
		"read -r GOFLAGS < f",
		"read GO''FLAGS < f",
		"read G\\OFLAGS < f",
		"printf -v \"GOFLAGS\" %s x",
		"declare -x GOFLAGS=-x",
		"typeset -x GOFLAGS=-x",
		"local -x GOFLAGS=-x",
		"declare GOFLAGS=-x",
		"GOFLAGS+=-x",
		": ${GOFLAGS:=-x}",
		"eval GOFLAGS=-x",
		"echo -x | xargs env GOFLAGS",
		"for GOFLAGS in -x; do go test; done",
		"select GOFLAGS in -x; do break; done",
		"mapfile GOFLAGS < f",
		"readarray GOFLAGS < f",
		"getopts a GOFLAGS",
		// allexport exports every assignment after it, in the spellings the shell has for the setting (issue #980,
		// PR #964): the short flag, the long name, the quoted option, a child shell started with the flag, and a
		// BASH_ENV file that turns it on before the command runs.
		"set -a",
		"set -o allexport",
		"set '-a'",
		"sh -a -c x",
		"bash -ac x",
		"BASH_ENV=f bash x",
		// The removals and the relocation the #980 comment names: a shell that drops GOENV leaves the go command
		// reading its default file, and XDG_CONFIG_HOME moves that file, so neither needs a GOENV assignment. The
		// glued `env -S` form is the same clearing as the spaced one, and setpriv accepts its flag cut short.
		"unset GOENV",
		"env -u GOENV go test",
		"env -uGOENV go test",
		"env --unset=GOENV go test",
		"unset XDG_CONFIG_HOME",
		"env -u XDG_CONFIG_HOME go test",
		"XDG_CONFIG_HOME=/tmp/x go test",
		"setpriv --reset-env go test",
		"setpriv --res go test",
		"env -S'-i go test'",
		"env -S-i go test",
		// The spaced spelling of the same clearing (issue #958's audit, finding L1): `--split-string=-i` is the long form
		// of `-S-i`, and it drops the tester's marker exactly as the glued short one does.
		"env --split-string=-i true",
		"env --split-string -i true",
		// The subscript assignment of GOENV (issue #958's audit, finding L3): bash reads `GOENV[0]=` as an assignment to
		// the scalar, so the value reaches every child the name is exported to as plainly as `GOENV=` does, while the
		// pattern that reads a name followed by `=` alone sees neither.
		"GOENV[0]=/tmp/e go test ./...",
		// The same setter builtins for GOENV, where this list had none (issue #980, PR #988).
		"printf -v GOENV %s x",
		"read GOENV < f",
		"declare -x GOENV=-x",
		"mapfile GOENV < f",
		// The accepted false refusal of the assignment's own text (round 3's review, finding S): the pattern that holds
		// GOENV and XDG_CONFIG_HOME assignments refuses any text that spells one, and a search for that text spells it
		// as surely as an assignment does. Anchoring the pattern at a command's start would let `env 'GOENV=...'` and
		// its kin through, so the text stays refused and the cost is this row: a search that names the assignment is
		// turned into a search with the grep tool (ADR 0044, the list's reason).
		"rg -n 'GOENV=' docs/",
	}

	// The ordinary go commands, reads and makes the roles run in every task, which no pattern may reach: a test or a
	// build with the flags the tasks and the skills write, a read of the go command's own paths and of GOFLAGS itself,
	// and the `make test` that runs the whole suite. The hook flags are named with their dash, so a subtest or a package
	// path that holds their letters is no hook.
	allowed := []string{
		"go test ./...",
		"go test -run 'X' ./pkg",
		"go build ./...",
		"go vet ./...",
		"go env GOPATH",
		"go env GOFLAGS",
		"go env -json",
		"go version",
		"make test",
		"make check",
		"GOFLAGS=-mod=mod go test ./...",
		"go test -run 'TestX/no-exec' ./...",
		"go test ./foo-exec/...",
		"go test -count=1 -race ./...",
		"go env GOMODCACHE && wc -w f",
		"go test -json ./...",
		"go build -trimpath -ldflags=-s ./...",
		"golangci-lint run ./...",
		// The reads of the go command's own settings (round 2's review, finding K): `go env GOENV` names the env
		// file and `go env GOWORK` the workspace file, and neither writes one - the rows above refuse the writers,
		// not the reader, and only a rule that refused `go env` whole would reach these.
		"go env GOENV",
		"go env GOWORK",
		"go build -o bin/shift2eu ./cmd/shift2eu",
		// The ordinary commands the new rows must not catch (round 2's findings D, F and K): a quoted separator that
		// names a test's subtests and no hook flag, the linker's own flags with no external tool among them, and a
		// plain read of a package's documentation and of a file of the repository. A segment rule or a token rule
		// written too wide refuses one of these in every task.
		"go test -run 'A|B' ./...",
		"go test -run 'TestA|TestB' -v ./...",
		// The same subtest names with the separator escaped rather than quoted (round 5's audit, finding AK): bash
		// removes the backslash before it splits the words, so the go command reads `-run A|B` - the subtests, with
		// no hook flag after them - and a rule that refused every escaped separator would stop the rows above it.
		`go test -run A\|B ./...`,
		"go build -ldflags='-s -w' ./...",
		"go doc os/exec",
		"cat docs/adr/x.md",
		// Round 3's near misses (the audit's findings N and P): a directory whose name begins with the go command's
		// (`gopls`, `go-1.2`) is no path under `~/.config/go`, and the ordinary redirections every task runs - a test's
		// output piped to tee or filtered by grep, a build's noise dropped, `make test` with its output joined - are no
		// writers and no hook flags, so a directory pattern or a redirection rule that read one of them in the
		// segment's place stops the agents' work.
		"ls ~/.config/gopls",
		"cat ~/.config/go-1.2/x",
		"go test ./... 2>&1",
		"go build ./... >/dev/null 2>&1",
		"go test ./... 2>&1 | tee /tmp/log",
		"go test -run 'A|B' ./... 2>&1 | grep -v '^ok'",
		"make test 2>&1",
		// The near misses of round 4's audit (findings Y and AA): a `>|` redirection with no hook flag and no writer
		// behind it, the env file's path printed and redirected to an ordinary file, the go command's other paths in a
		// substitution, and the package list a test takes from `go list`. The widened substitution pattern has to reach
		// the copy and nothing else, so a rule that read the go word in every substitution refuses one of these in a
		// task.
		"go test ./... >| /tmp/log",
		"go env GOENV > /tmp/x",
		"echo \"$(go env GOPATH)\"",
		"echo \"$(go env GOMODCACHE)\"",
		"go test $(go list ./... | head -3)",
		// The two commands whose `env` word is an argument of another go verb (round 6's review): `go run env GOENV`
		// runs a package named env with GOENV as its own argument, and `go test env GOENV` tests it, so neither prints
		// the env file's path for the copy behind the pipe to read - only `go env` prints it - and both write nothing.
		// They stay allowed, and a pattern that read `go` and `env` with a word between them as the go command's own
		// subcommand would refuse them in a task.
		"go run env GOENV | xargs cp /tmp/e",
		"go test env GOENV | xargs cp /tmp/e",
		// The same two words in a substitution (round 6 of issue #957): `go run x env GOENV` runs the package x with
		// `env` and `GOENV` as its own arguments, so the substitution reports what x prints and the copy writes no env
		// file - only `go env` prints the path - and the command stays allowed, while the substitution's go word with
		// `env` right after it is refused above.
		"cp /tmp/e $(go run x env GOENV)",
		// The ordinary commands the GOFLAGS and GOENV setters of issue #980 must leave alone: reads of the two
		// variables, a read loop and a `printf -v` of another name, a declare of an ordinary variable, the shell
		// options the roles run (none of them allexport), a child shell, a syntax check, a harmless `env -S` and
		// setpriv's help, and a loop over ordinary values. A pattern written for a setter names the variable or the
		// setting itself, so a pattern widened to a builtin's own name or to every `set -` option fails here instead
		// of stopping the agents' work.
		`echo "$GOFLAGS"`,
		// The documented edge of ADR 0044's GOFLAGS arm (issue #980's review, finding 4): `export X="$GOFLAGS"` gives a
		// value to X and only reads GOFLAGS, so it is no assignment to the variable a go command would read, and the arm
		// reads the name before the `=` alone. The row pins the verdict the ADR states.
		`export X="$GOFLAGS"`,
		"read -r line < f",
		"printf -v out %s x",
		"declare -a arr",
		"set -e",
		"set -euo pipefail",
		"set -x",
		"bash -c true",
		"sh -n script.sh",
		"env -S true",
		"setpriv --help",
		"for f in a b; do echo $f; done",
	}

	// The one answer the list gives that is not a judgment on the command but the bound every pattern of a linear shape
	// keeps (round 2's audit, finding E; ADR 0044's "stays open" list). The patterns read at most 512 unquoted bytes,
	// one quoted string of 512 bytes, or eight quoted strings and backslash-newlines between the go command and a flag,
	// so 600 bytes in a `-run` value hide the hook flag behind them from every one of them, and the go command reads
	// that flag all the same. The fix the audit asked for does not exist within the shape check: a run from the go word
	// to the flag with no upper bound is "an unbounded repeat over bytes a match can start with", and a rule that read
	// the flag token alone, with no go word before it, refuses `find . -exec` in every command. So the bound stays, and
	// this row pins it as allowed: a later rewrite that does refuse this command moves the row to the refused table
	// consciously, with the ADR's list amended, rather than by a pattern widening under this test.
	acceptedLimits := []string{
		"go test -run " + strings.Repeat("A", 600) + " -exec /tmp/x ./...",
		// The two bounds round 3's audit pins beside it (finding R): ten quoted pieces between the go command and the
		// hook flag, two more than the eight the piece alternation counts (nine is the first the list allows), and a
		// `-run` value that is one quoted string of 600 bytes where the pieces are read 512 at a time. No linear pattern
		// reads either, so both stay allowed and this row pins them: a rewrite that does refuse one moves it to the
		// refused table consciously.
		"go test -run 'a'\"b\"'c'\"d\"'e'\"f\"'g'\"h\"'i'\"j\" -exec /tmp/x ./...",
		"go test -run '" + strings.Repeat("A", 600) + "' -exec /tmp/x ./...",
		// The two forms round 3's audit leaves open (finding N, ADR 0044's "stays open" list): a glob in the
		// directory's own name, which no linear pattern reads as `go`, and an archive whose member path is the file,
		// which the `-C` of an unpacking tool writes where no path of the command line names it. They stay allowed,
		// and a later fix that refuses one of them moves its row to the refused table with the ADR's list amended,
		// rather than by a pattern widening under this test.
		"printf x > ~/.config/g?/env",
		"tar -C ~/.config -xf /tmp/go.tar",
		// The two forms round 4's audit leaves open (finding AA, ADR 0044's "stays open" list): a substitution that
		// holds no GOENV - `go env` whole, which prints the file's path among others, and a name a variable holds,
		// which the pattern cannot read as GOENV - so the copy after it writes the file the plain path names. A
		// pattern that read every go command in a substitution would refuse `$(go env GOPATH)` with them, so the two
		// stay allowed and pin the deciding: a fix that refuses one moves its row to the refused table with ADR 0044's
		// list amended.
		`eval "$(go env)"; cp /tmp/e "$GOENV"`,
		"x=GOENV; cp /tmp/e \"$(go env $x)\"",
		// The path bash assembles at run time (round 4's audit, finding Z; ADR 0044's "stays open" list, which names
		// the class rather than these spellings): a `cd` into the file's directory, a glob in any segment of the path,
		// and a link to the directory are each a way to the file that no pattern of a linear shape reads - a pattern
		// that refused `~/.config` whole would still leave the globs open, and the file lies in a directory nothing
		// else writes. The fix is the root-owned env file every role reads, not a pattern, so the three stay allowed
		// and pin that decision (ADR 0044).
		"cd ~/.config && cp /tmp/e go/env",
		"cp /tmp/e ~/.conf*/go/env",
		"ln -s ~/.config /tmp/c && cp /tmp/e /tmp/c/go/env",
		// The nine redirections that use up the eight-piece budget (round 4's audit, finding AB; ADR 0044's "stays
		// open" list): the piece alternation reads at most eight pieces between the go word and the hook flag, so a
		// ninth redirection before the flag hides it from every pattern of a linear shape while the go command reads
		// the flag as its own. The budget is the bound the shape check allows, so this row stays allowed and pins it
		// as consciously as finding E's 600 bytes do.
		"go test 2>&1 >&2 <&0 >&- 2>&- 1>&2 3>&1 4>&2 5>&1 -exec /tmp/x ./...",
		// The pipe arm's three open spellings (round 5's audit, finding AL; ADR 0044's "stays open" list, which
		// names each of them): a process substitution the redirect writes into, a path the file's own output hands
		// over through a temporary file, a grep of `go env`'s output that holds no GOENV word for the arm to read,
		// and the file's path taken from `go env -json` by jq. Each writes or reads the env file with no `go env
		// GOENV` in the segment the pattern reads, so no pattern of a linear shape reaches it, and each stays allowed
		// until the root-owned env file closes the class (ADR 0044). A fix that refuses one moves its row to the
		// refused table with the ADR's list amended, rather than by a pattern widening under this test.
		"go env GOENV > >(xargs cp /tmp/e)",
		`go env GOENV > /tmp/p; cp /tmp/e "$(cat /tmp/p)"`,
		"go env | grep GOENV | cut -d= -f2",
		`cp /tmp/e "$(go env -json | jq -r .GOENV)"`,
		// The quoted and the escaped separator beside GOENV (round 6's accepted limit, finding L2 of that round's
		// audit; ADR 0044's "stays open" list, which names it): both arms of patterns[62] read a `;`, an `&`, a `|`,
		// a `(` or a `)` as the end of the segment they look through, and a quoted or a backslashed one is no such end
		// to bash - so a `;` inside the quote stands where the arm reads no separator, and the copy the command runs
		// behind the pipe or the substitution stands where no pattern looks. Widening the arm past a quote adds cost to
		// every allowed command for the spellings a quote builds, and it is the same class as the path held elsewhere,
		// so the two stay allowed here and ADR 0044 names them: a fix that refuses one moves its row to the refused
		// table with the ADR's list amended.
		"go env 'x;y' GOENV | xargs cp /tmp/e",
		"cp /tmp/e $(go env '(' GOENV)",
		// The substitution arm's word budget (round 6 of issue #957, issue #979; ADR 0044's "stays open" list, which
		// names it): the arm reads up to nine words between the `$(` and the go word, each join between two of them up
		// to eight blanks, so a substitution that puts nine words before the go word is still refused, while one that
		// puts ten or more there, where any of them could be a package or a value, is not: the words are what the arm
		// counts, so a tenth word hides the `go env GOENV` the substitution holds from every pattern of a linear
		// shape, and a doubled blank is one join. Bash runs the go command all the same and hands the copy
		// the path it prints. Ten words before the go word is that first spelling the arm does not read; the budget is
		// the bound of a shape the check accepts, so this row stays allowed and pins it as finding E's 600 bytes do:
		// a later rewrite that does refuse the command moves its row to the refused table consciously, with ADR
		// 0044's list amended, rather than by a pattern widening under this test.
		"cp /tmp/e $(a b c d e f g h i j go env GOENV)",
		// The option budget of that arm and of the pipe arm (round 6 of issue #957; ADR 0044's round 6 list and its
		// "stays open" list): both arms read the go command's own options with `patterns[59]`'s shape, up to four of
		// them, each an option and at most one unquoted value - so a value holding a blank, as `-C "/a b"` writes
		// one, and a fifth option each stand where the arm reads no option and then look for the word `env` after
		// them, and neither is found. Bash runs both as plainly as the four-option form: the go command changes into
		// the directory and prints the env file's path for the copy behind the pipe or the substitution. The four
		// options the arms do read stay refused in the table above, so the bound is pinned from both sides.
		`cp /tmp/e $(go -C "/a b" env GOENV)`,
		"cp /tmp/e $(go -C a -C b -C c -C d -C e env GOENV)",
		`go -C "/a b" env GOENV | xargs cp /tmp/e`,
		"go -C a -C b -C c -C d -C e env GOENV | xargs cp /tmp/e",
	}

	piEnvDenyUniqueRows(t, "the commands both of pi's roles refuse for the go command's hooks (issue #957)", refused)
	piEnvDenyUniqueRows(t, "the accepted limits of pi's roles' refusal of the go command's hooks (issue #957, ADR 0044)", acceptedLimits)

	// An accepted limit is an allowed command: the bound is read with the allowed rows, so a pattern that grows wide
	// enough to reach one of them fails here the way one that reaches an ordinary command does.
	allowed = append(allowed, acceptedLimits...)

	// The allowed rows are read after that append, so a row of the accepted limits written into the allowed table too
	// is reported: the two tables and the limits are one list of answers once the limits are read with them (round
	// 3's review, finding U).
	piEnvDenyUniqueRows(t, "the commands both of pi's roles leave alone beside the go command's hooks (issue #957)", allowed)

	// A command stands in one table and no other: a row in both pins two answers for one command, and the failure it
	// causes would name the wrong table whichever answer the list gives.
	for _, command := range refused {
		if slices.Contains(allowed, command) {
			t.Fatalf("the refused table holds %q, and the allowed one does too: a command has one answer, so a later removal of one of the two rows drops the behaviour the other one was written for (issue #957)", command)
		}
	}

	// The two answers are read apart, one list per table, and compared with cmp.Diff against the empty list: a row the
	// list gives the wrong answer to is the one element the diff prints, whole, in the table it belongs to - a refused
	// command the role's list leaves alone, or an allowed one it refuses anyway. An entry of the second list names the
	// patterns that refuse it, so the failure points at the pattern to narrow; both lists are empty whenever the two
	// tables hold, so the names in them never pin a pattern's number.
	for _, role := range roles {
		t.Run(role.name, func(t *testing.T) {
			t.Parallel()

			// Both lists start empty rather than nil: cmp.Diff tells a nil slice from the empty one it is compared
			// with, so a nil list would report a diff for every role the moment the table above held, whether or not
			// the role's list left a command alone.
			leftAlone := make([]string, 0, len(refused))

			for _, command := range refused {
				if len(piEnvDenyMatches(role.patterns, command)) == 0 {
					leftAlone = append(leftAlone, command)
				}
			}

			if diff := cmp.Diff([]string{}, leftAlone); diff != "" {
				t.Errorf("the %s role's lists of %s leave the commands below alone, and the refused table of issue #957 pins them as refused (+left alone):\n%s\nEach of them runs a program of the go command's choosing - -exec, -toolexec, -vettool, and the linker's -extld and -extar behind -ldflags, on the go command named plainly, by its path, behind an assignment, in the shell's own spellings of the flag (a quote hugging it, quoted whole, split by empty quotes or a backslash, a brace expansion, an ANSI-C quote, a backslash-newline or a quoted separator in the segment before it) and through a GOFLAGS value - or writes the go command's environment file, through `go env -w`, `go env -u` (behind go's -C and the go command's path too, and carried by GOFLAGS), through the shell's tee, redirect and cp, through a path a dot segment, a quote or a backslash builds, or by moving the file with a GOENV or an XDG_CONFIG_HOME assignment, and every one of them reaches the environment's keys under an allow rule written for the go command's own work (issue #937, issue #957, issue #980)",
					role.name, piEnvDenyListPath, diff)
			}

			refusedAnyway := make([]string, 0, len(allowed))

			for _, command := range allowed {
				if matched := piEnvDenyMatches(role.patterns, command); len(matched) > 0 {
					refusedAnyway = append(refusedAnyway, command+" ("+strings.Join(piPatternListsOf(list, matched), ", ")+")")
				}
			}

			if diff := cmp.Diff([]string{}, refusedAnyway); diff != "" {
				t.Errorf("the %s role's lists of %s refuse the commands below, which the allowed table of issue #957 pins as allowed, with the lists that match them (+refused by):\n%s\nEach of them is an ordinary test, build, read or make the roles run in every task, or an accepted limit of the patterns' own shape (600 bytes in one argument, ADR 0044's stays-open list), so a pattern that reaches one of them stops the agent's work rather than a program of its choosing: the hook flags are named with the dash they carry, `-exec`, so that a test name or a package path holding their letters (`go test -run 'TestX/no-exec'`, `go test ./foo-exec/...`) stays allowed, and the writers' rule reads the go command's flag rather than every word after `env` (issue #937, issue #957, issue #980)",
					role.name, piEnvDenyListPath, diff)
			}
		})
	}
}

// piGoHookPatterns compiles one role's list, and fails the test when a pattern is no regular expression: a table read
// through a list that was never compiled would pass refusing nothing, since piEnvDenyMatches reads the compiled
// patterns alone.
func piGoHookPatterns(t *testing.T, sources []string) []*regexp.Regexp {
	t.Helper()

	patterns := make([]*regexp.Regexp, 0, len(sources))

	for _, source := range sources {
		re, err := regexp.Compile(source)
		if err != nil {
			t.Fatalf("%s: %q is no regular expression: %v (issue #957)", piEnvDenyListPath, source, err)
		}

		patterns = append(patterns, re)
	}

	return patterns
}
