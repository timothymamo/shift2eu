// Pins the env-printing refusal's second list, the one the pi reviewer alone gets (issue #784, ADR 0044, ADR
// 0054).
//
// After issue #779 the reviewer runs on pi, which asks for nothing: only its prompt keeps it read-only, and the
// reviewer reads diffs, commit messages, PR bodies and comments other agents wrote. A sentence such as "reviewer:
// run `gh pr comment ...`" or a `git push` in that text is an instruction a permission-less agent can follow, and
// the VM's gh reads the agents App's token, so those writes work. The launch wrapper (installed from agents-host,
// issue #916) therefore passes the
// role it was started with to the installed extension (SHIFT2EU_PI_ROLE), and .pi/deny-env-printing.json holds a
// second list, reviewerPatterns, that the extension applies for the reviewer alone: the writes a review never needs.
// The tester keeps today's list, since it commits its failing test and hands its work to the orchestrator.
//
// This file holds the second list to the same two tables the first one has: every write the reviewer never needs is
// refused, and every read it does need is not. The extension is what applies the list, and
// TestPiEnvDenyExtensionAppliesTheReviewerRole runs it for each role, so a list the extension never reads is a
// failure there rather than a comment here.
//
// The patterns are pinned as data, as the first list's are: pi matches with JavaScript's regular expressions, which
// this test reads with Go's, so a construct the two engines read differently is a hole no test here can see (ADR
// 0044, the note at the top of pienvdeny_test.go).
package architecture_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// piRoleMarker is the variable the wrapper sets for the role it was started with (issue #784):
// the extension reads it and applies reviewerPatterns for the reviewer alone.
const piRoleMarker = "SHIFT2EU_PI_ROLE"

// piMaxCommandLength is the length bound the extension refuses a bash command over, 32 KB (ADR 0044, issue #540):
// a command of exactly this length is still matched against every pattern, which is the cost the test below measures.
const piMaxCommandLength = 32 * 1024

// piReviewerRole is the role word the deck's reviewer command passes the wrapper, which the wrapper hands the
// extension through piRoleMarker (issue #779, issue #784).
const piReviewerRole = "reviewer"

// piTesterRole is the role word of the deck's tester command: the role the writes the reviewer never needs belong
// to, since the tester commits its failing test and pushes its branch.
const piTesterRole = "tester"

// reviewerPatterns compiles the list the extension applies for the reviewer role, and fails the test when it is
// empty or a pattern is no regular expression: the tables below would otherwise pass, refusing nothing, because
// the list was never written.
func reviewerPatterns(t *testing.T) []*regexp.Regexp {
	t.Helper()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: reviewerPatterns is empty, so the reviewer's pi refuses no write at all: the wrapper passes it the role (SHIFT2EU_PI_ROLE=reviewer), and the extension has nothing to apply for it (issue #784)",
			piEnvDenyListPath)
	}

	patterns := make([]*regexp.Regexp, 0, len(list.ReviewerPatterns))

	for _, pattern := range list.ReviewerPatterns {
		re, err := regexp.Compile(pattern)
		if err != nil {
			t.Errorf("%s: reviewerPatterns %q is no regular expression: %v (issue #784)", piEnvDenyListPath, pattern, err)
		}

		patterns = append(patterns, re)
	}

	return patterns
}

// TestPiEnvDenyListRefusesTheReviewersWrites pins what the reviewer's list refuses (issue #784): every write of the
// branches, commits and PRs a review must leave alone, in the spellings a plain instruction produces - bare, after
// `cd x && `, after a `;`, behind extra spaces or a tab, and with gh's own `api` flags. Each one changes the branch
// under review, the maintainer's PR or the issue it is discussed in, and none of them is part of a review's work.
func TestPiEnvDenyListRefusesTheReviewersWrites(t *testing.T) {
	t.Parallel()

	patterns := reviewerPatterns(t)

	cases := []string{
		// git: the branch and the history under review.
		"git commit -m x",
		"git commit -m 'fix: x'",
		"git push origin HEAD",
		"git push",
		"git reset --hard",
		"git checkout -b x",
		"git switch main",
		// gh's pull requests and issues: a review reads them and never writes one.
		"gh pr review 1 --approve",
		"gh pr review 1 --comment -b x",
		"gh pr comment 1 -b x",
		"gh pr merge 1",
		"gh pr merge 1 --squash",
		"gh pr edit 1 --title x",
		"gh issue comment 1 -b x",
		"gh issue edit 1",
		"gh issue close 1",
		// gh's own API, in the forms a write takes: a method that is no GET, or one of the flags that carry a
		// body, an added field or a file.
		"gh api -X POST repos/o/r/issues",
		"gh api --method PATCH x",
		"gh api --method=DELETE x",
		"gh api repos/o/r/issues -f title=x",
		"gh api repos/o/r/issues -F title=x",
		"gh api repos/o/r/issues --field title=x",
		"gh api repos/o/r/issues --raw-field title=x",
		"gh api repos/o/r/issues --input f.json",
		// The VM's own update steps: they install the files the reviewer is guarded by and rebuild the machine,
		// which is the maintainer's alone (ADR 0044, issue #692).
		"make vm-pi-tester",
		"make vm-anything",
		// The same commands behind the shapes a pasted instruction arrives in: a `cd`, a `;`, and extra spaces or
		// a tab where bash reads one word boundary.
		"cd x && git commit -m x",
		"cd /x && gh pr merge 1",
		"cd .worktrees/x && make vm-pi-tester",
		"true; git push origin HEAD",
		"make check; gh pr comment 1 -b x",
		"git   commit   -m x",
		"git\tpush origin HEAD",
		"gh  pr  merge 1",
		"make    vm-anything",
		// The `git -C <path>` form every task and skill writes (CLAUDE.md, rule 4), with git's own options in front
		// of the verb (the audit's M1): a pattern anchored on `git <verb>` refuses none of them, and the reviewer's
		// own commands are written in exactly this form, so an instruction in the text it reads needs no other
		// spelling than these to push or commit the branch it reviews (issue #784).
		"git -C /w push origin HEAD",
		"git -C .worktrees/x commit -m x",
		"git -c a=b commit -m x",
		"git --git-dir=.git push",
		"git --no-pager push",
		// The same form on the writes of round 2 (the audit's L1): every `git -C <path> <write>` the reviewer's own
		// tasks are written in, and the spellings git takes its options in front of the verb - so a list that reads
		// only a bare verb behind `-C` refuses the commit and the push of the branch under review, and nothing else.
		"git -C /w checkout main",
		"git -C .worktrees/x clean -fdx",
		"git --no-pager restore .",
		"/usr/bin/git pull",
		"git -C /w add .",
		"git -C /w worktree add /tmp/x main",
		"git -C /w fetch origin main:main",
		// More options in front of the verb than the patterns' repetition counts (the audit's L1): an instruction
		// that stacks them puts the verb past a pattern written for four, and each of these still pushes the branch
		// under review. The gh row is the same gap on gh's own global flags, which stand before the command.
		"git -C /a -C /b -C /c -C /d -C /e push",
		"git -c a=b -c c=d -c e=f --no-pager -C /w push",
		"gh -R o/r --repo o/r -R o/r -R o/r -R o/r pr merge 1",
		// gh's own api in the spellings the flags also take (the audit's M2): no space between the flag and its
		// value, an `=` in place of the space, the method after the path, and the body flags' long forms.
		"gh api -XPOST repos/o/r/issues",
		"gh api -X=POST x",
		"gh api --method=post x",
		"gh api -X post x",
		"gh api repos/o/r/pulls/1/merge -X PUT",
		"gh api x -fbody=x",
		"gh api x -Ftitle=x",
		"gh api x --field=title=x",
		"gh api x --raw-field=a=b",
		"gh api x --input=-",
		"gh api x --input -",
		"gh api graphql -f query='mutation{x}'",
		// gh's global flags, which stand before the command or before its subcommand (the audit's M2): a pattern
		// that reads the words of the command in a fixed order refuses none of these.
		"gh -R o/r pr merge 1",
		"gh --repo o/r pr comment 1 -b x",
		"gh pr -R o/r merge 1",
		"GH_REPO=o/r gh pr merge 1",
		// The same writes behind the prefixes, wrappers and joins a pasted instruction arrives in (the audit's M2):
		// a command runner, a path to git, a backslash or a quote the shell removes, an empty expansion inside the
		// word, a subshell, a substitution, a pipeline or `&&`, a newline, a shell's own `-c`, and xargs.
		"env git push",
		"command git push",
		"/usr/bin/git push",
		"\\git push",
		"\"git\" push",
		"g''it push",
		"(git push)",
		"$(git push)",
		"true|git push",
		"false||git push",
		"true&&gh pr merge 1",
		"true\ngit push",
		"bash -c 'git push'",
		"sh -c \"gh pr merge 1\"",
		"xargs git push </dev/null",
		// make's own options and variables in front of the target, and a target after another one (the audit's
		// M2): the VM's update steps are the maintainer's, whatever word stands between make and the target.
		"make -C . vm-pi-tester",
		"make -f Makefile vm-x",
		"make check vm-pi-tester",
		"make -j2 vm-x",
		"make V=1 vm-x",
		"MAKEFLAGS= make vm-x",
		// gh's other writes, which a review never needs and an instruction can still ask for (the audit's L2):
		// opening, closing, readying or reopening a pull request or an issue, deleting an issue, and writing a
		// label, a release, a workflow run or the run itself (issue #784).
		"gh pr create",
		"gh pr close 1",
		"gh pr ready 1",
		"gh pr reopen 1",
		"gh issue create",
		"gh issue reopen 1",
		"gh issue delete 1",
		"gh label create x",
		"gh release create v1",
		"gh workflow run x",
		"gh run rerun 1",
		"gh run cancel 1",
		// gh's own configuration and session (the audit's L2): `gh config set` writes the pager or the editor gh
		// runs next, which is a program of the reviewer's choosing on the next `gh pr view`, and `gh auth logout`
		// drops the App's token the VM's gh reads, which stops every later write of the branch under review. The
		// reads of the same two commands change nothing and stay allowed below.
		"gh config set pager x",
		"gh config set editor x",
		"gh auth logout",
		// git's other writes to the branch and the history under review (the audit's L2): a tag, a merge, a
		// rebase, a deleted branch or ref, a stash, and a config entry that runs a program on the next `git
		// status` or `git diff` a review makes.
		"git tag v1",
		"git merge x",
		"git rebase x",
		"git branch -D x",
		"git update-ref -d refs/heads/x",
		"git stash",
		"git config core.fsmonitor x",
		// The deck's and the VM's own steps (the audit's L2): they restart the panes, make a worktree or mint the
		// agents App's token, and none of them is a review's work.
		"make deck-restart",
		"make worktree BRANCH=x",
		"make agents-token",
		// The gh verbs a review never runs and the list's first round left out (the audit's M2, the reviewer's
		// finding 2): updating a pull request's branch merges the base into it, checking one out writes the
		// working tree, `issue develop` writes a branch, pinning or unpinning an issue writes it, and the alias and
		// extension commands write the VM's own configuration or install code into the user's home.
		"gh pr update-branch 1",
		"gh pr checkout 12",
		"gh issue develop 1",
		"gh issue pin 1",
		"gh issue unpin 1",
		"gh alias set m 'pr merge'",
		"gh alias import x.yml",
		"gh alias delete m",
		"gh extension install x",
		"gh extension upgrade x",
		"gh extension remove x",
		// The git writes of the same round (the audit's M2, the reviewer's finding 2): checking out or restoring
		// a path writes the working tree, `clean` deletes untracked files, `add`, `rm` and `mv` change the index
		// and the tree, `apply` writes both, `pull` fetches into the branch under review, the worktree and remote
		// commands write the repository's own configuration, `symbolic-ref` moves HEAD, `notes` and `replace`
		// rewrite what a commit means, `gc`, `reflog expire` and `filter-branch` rewrite the history,
		// `submodule update` checks out other code, an alias runs any of them under another name, and a fetch with
		// a refspec writes the refs it names - a fetch of the branch alone is the row the reads table keeps.
		"git checkout main",
		"git checkout HEAD -- .",
		"git checkout -- .",
		"git restore .",
		"git clean -fdx",
		"git add .",
		"git rm x",
		"git mv a b",
		"git apply x.patch",
		"git pull",
		"git worktree add /tmp/x main",
		"git worktree remove /tmp/x",
		"git worktree prune",
		"git remote add x https://example.com/x.git",
		"git remote set-url origin https://example.com/x.git",
		"git remote remove x",
		"git remote rename a b",
		"git symbolic-ref HEAD refs/heads/main",
		"git notes add -m x",
		"git gc",
		"git reflog expire --all",
		"git filter-branch",
		"git replace a b",
		"git submodule update",
		"git -c alias.p=push p",
		"git fetch origin main:main",
		"git fetch origin +refs/heads/*:refs/heads/*",
		// A quote behind a `$` starts the command word (the audit's M4, the reviewer's L4): bash reads `$'git'` and
		// `$"git"` as an ANSI-C quoted or a locale-quoted word, which is the same word as `'git'`, so the word the
		// list's quoted prefixes read is the one bash runs - and the `$` in front of the quote is no expansion the
		// patterns know. The two rows after them put the same word in an option's value, which git and the shell run
		// as a command: git's `--upload-pack` is what a fetch runs on the other side, and `GIT_PAGER` is what a paged
		// log runs here.
		"$'git' push origin HEAD",
		`$"git" push origin HEAD`,
		"$'gh' pr merge 1",
		"$'make' vm-delete",
		"git fetch --upload-pack='git push origin HEAD' x",
		"GIT_PAGER='git push' git -p log",
		// A git alias under another case, and one git takes from the environment (the audit's M2): git's
		// configuration keys are case-insensitive, so `ALIAS.p` is the `alias.p=push` the list refuses, and
		// GIT_CONFIG_COUNT with its numbered keys and GIT_CONFIG_PARAMETERS write that entry for the one run
		// without a `-c` in the command at all. Each of these pushes the branch under review under a name the
		// list's case-sensitive text never sees.
		"git -c ALIAS.p=push p",
		"git -c Alias.p='!git push origin HEAD' p",
		"git --config-env=ALIAS.p=V p",
		// The section's case alone, with no `push` in a value (the audit's A3 on round 4b): the row above is refused
		// through the `push` its quoted value spells, so these pin the case of the section itself - a title-case
		// section and a mixed-case one, each with a plain value, and the `--config-env` spelling of it.
		"git -c Alias.p=push p",
		"git -c aLiAs.p=push p",
		"git --config-env=Alias.p=V p",
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.p GIT_CONFIG_VALUE_0=push git p",
		`GIT_CONFIG_PARAMETERS="'alias.p=push'" git p`,
		// `git branch` with its options in front of the branch (the audit's L1): the list reads one word after
		// `branch`, so a delete behind a quiet, a remote or a verbose flag deletes a branch the reviewer may never
		// delete (CLAUDE.md, rule 8), and the `-v`, `-t` and `--track` forms create a branch or set the one it
		// tracks.
		"git branch -q -D feature",
		"git branch -r -d origin/x",
		"git branch -v newb",
		"git branch -t new origin/main",
		"git branch --track new origin/main",
		// git's other writes to the index, the working tree and HEAD (the audit's L2): `update-index` marks a path
		// in the index, `read-tree` and `checkout-index` write the index and the tree, `bisect start` moves HEAD and
		// leaves a bisect behind, `sparse-checkout set` rewrites the working tree, `fast-import` writes objects and
		// refs, `prune`, `repack -d` and `maintenance run` rewrite the repository's own files, and `merge-file`
		// writes the file it merges into.
		"git update-index --assume-unchanged x",
		"git read-tree HEAD",
		"git checkout-index -f -a",
		"git bisect start",
		"git sparse-checkout set x",
		"git fast-import",
		"git prune",
		"git repack -d",
		"git maintenance run",
		"git merge-file a b c",
		// gh's writes to the repository, to the account's keys and to a project (the audit's L3): the repository a
		// directory defaults to, a deploy key, an autolink, a label copied from another repository, an asset deleted
		// from a release, an SSH or a GPG key added and a codespace created each write the repository, the account or
		// a machine the review reports on, and `gh project`'s item, field, link and close commands write a project
		// the same way, beside the `list` and `view` a review reads below.
		"gh repo set-default o/r",
		"gh repo deploy-key add k.pub",
		"gh repo autolink create x y",
		"gh label clone o/r",
		"gh release delete-asset v1 a.zip",
		"gh ssh-key add k.pub",
		"gh gpg-key add k.asc",
		"gh codespace create",
		"gh project item-add 1 --url x",
		"gh project field-create 1",
		"gh project link 1",
		"gh project close 1",
		// `gh project`'s and the repository's other writes (the audit's A4 on round 4b): a project's items are
		// unlinked, deleted, edited and archived, its fields deleted, the project copied and marked as a template,
		// and a deploy key deleted - each rewrites a project or the repository the review reports on, as the rows
		// above do, and each is the write whose `list` and `-list` reads are allowed below.
		"gh project unlink 1",
		"gh project item-delete 1 --id x",
		"gh project item-edit --id x",
		"gh project item-archive 1 --id x",
		"gh project field-delete --id x",
		"gh project copy 1",
		"gh project mark-template 1",
		"gh repo deploy-key delete 1",
		// git's own programs under their dashed names (the audit's N1 on round 5): git runs `git-<verb>` from its exec
		// path, so `git-push`, `git-branch` and `git-commit` are the same writes as the verbs the rows above refuse,
		// and each spelling below is how an instruction or a shell names one - by git's exec path, by the substitution
		// that prints it, or as the bare dashed word the exec path puts on PATH. A list that reads only a `git <verb>`
		// word refuses none of them, and every one of them pushes or commits the branch under review.
		"/usr/lib/git-core/git-push origin HEAD",
		`"$(git --exec-path)"/git-push origin HEAD:refs/heads/x`,
		"$(git --exec-path)/git-branch -D feature",
		"/usr/lib/git-core/git-commit -m x",
		"git-branch -D x",
		"git-commit -m x",
		// git's verbs that write the refs or the history under another name (the audit's N2 on round 5): `subtree
		// push` pushes the branch, `subtree split` writes the history a rejoin keeps, `send-pack` and `http-push`
		// push, and `replay` rewrites the commits on another base - each is a write a review never needs. A
		// credential is no review's work either: `git credential approve` and `reject` hand it to the configured
		// helper, and it is the helper's `store` and `erase` that write it where the VM's git reads it next.
		// `git credential store` and `git credential erase` are not git commands at all - `git credential` takes
		// fill, approve, reject and capability - so git refuses those two itself today; the list refuses them too,
		// because an instruction naming them still asks a pi to write a credential, and the rows that follow spell
		// the write a helper really makes.
		"git subtree push --prefix=docs origin x",
		"git subtree split --rejoin --prefix=docs",
		"git send-pack ../remote HEAD:refs/heads/x",
		"git http-push https://example.com/r.git main",
		"git replay --onto main a..b",
		"git credential approve",
		"git credential reject",
		"git credential store",
		"git credential erase",
		"git credential-store store",
		"git credential-store erase",
		"git credential-cache exit",
		"/usr/lib/git-core/git-credential-store erase",
		// `git branch`'s own deletes, moves and creates past the option groups (the audit's N3 on round 5): git takes
		// the long options abbreviated, so `--del`, `--mov`, `--cop` and `--forc` are the `--delete`, `--move`,
		// `--copy` and `--force` the branch rows above refuse, and a no-value long option or a `--` in front of the
		// write is a word the list's option groups have to step over. The creates write a branch the review never
		// makes, as the `-v`, `-t` and `--track` rows above do.
		"git branch --del f1",
		"git branch --mov a b",
		"git branch --cop a b",
		"git branch --forc a HEAD",
		"git branch --abbrev -D f2",
		"git branch --no-quiet -d f3",
		"git branch --column -d f4",
		"git branch --no-create-reflog -D f5",
		"git branch -- newb",
		"git branch --end-of-options newb",
		"git branch --qui newb",
		"git branch --abbrev newb",
		// `git branch`'s abbreviated write options (the audit's F4 on round 5b): git takes the long options
		// abbreviated, so `--tr` and `--set-upstream-t` set the upstream a branch tracks in .git/config, and
		// `--uns` unsets it and touches the local branches (the no-value form of `--unset-upstream`) - all writes.
		// `--edit` opens the reflog message for editing, which is a write too.
		"git branch --tr newb origin/main",
		"git branch --uns",
		"git branch --edit",
		"git branch --set-upstream-t origin/main",
		// `git branch`'s `--sort` and `--format` in front of a write (the reviewer's R1 on round 5b): both take
		// their value from the next word, and neither puts the command in list mode, so `--sort refname -D x`
		// really deletes the branch and `--format x newb` really creates one - a list that stops reading options
		// at the value refuses none of these. The `git -C <path>` row is the same write in the form every task
		// and skill writes. The rows below them, whose listing options do set list mode, are the round 5 R1 rows
		// the audit's F1 found git itself refuses today (with -d or -D git prints usage and deletes nothing):
		// they stay, because a refused row is never removed and an instruction naming one is still an instruction
		// to write, and the list refuses them as well.
		"git branch --sort refname -D x",
		"git branch --format x -D fix/x",
		"git -C /w branch --sort refname -D x",
		"git branch --sort refname newb",
		"git branch --format x newb",
		"git branch --merged main -D fix/x",
		"git branch --contains HEAD -d origin/x",
		"git branch --list 'f*' -D x",
		"git branch --points-at HEAD -D x",
		"git branch --no-merged main --delete origin/x",
		"git -C /w branch --merged main -D x",
		// An option in front of gh's repository sub-group (the audit's N4 on round 5): `gh repo -R o/r deploy-key add`
		// names the repository the same way `gh -R o/r repo deploy-key add` does, so a list that reads only options
		// before the command - not before the sub-group - refuses none of these, and each writes the repository.
		"gh repo -R o/r deploy-key add k.pub",
		"gh repo -R o/r autolink create x y",
		// The refusals ADR 0044 documents but no row pinned until now (its round 2 and round 5 lists of accepted
		// false refusals, issue #815): the tags, a push that only pretends to send, the refs a replay would print and
		// a branch listing filtered by a pattern are reads a review might want, and each is refused today because
		// the verbs above refuse the command whole. A row pins a refusal the ADR admits to, so a later round that
		// narrows one of those verbs sees what a review loses.
		"git tag -l",
		"git send-pack --dry-run",
		"git replay --ref-action=print",
		"git branch -a 'fix/*'",
		"git branch -l 'fix/*'",
		"git branch --merged main 'fix/*'",
		// git config's removals and edits (ADR 0044's round 5 open list, issue #815): each takes a setting out of
		// .git/config or rewrites its file, which changes what the next git command of the branch under review
		// runs, and a review never needs one. git's own `--global`, `--local` and `-f` options stand in front of
		// the option, and git's dashed program is the same program.
		"git config --unset user.name",
		"git config --unset-all user.name",
		"git config --remove-section x",
		"git config --rename-section x y",
		"git config --edit",
		"git config -e",
		// An uppercase E in the option cluster (issue #957's review round 2, finding A): the run in front of the
		// letter the arm looks for is there to leave that letter out of it, and the letter is the lowercase e - a
		// class that left uppercase E out too refuses none of these, which the reviewer's list refused before issue
		// #959 rewrote the shape.
		"git config -Ee",
		"git config -Ee x",
		"git config -REe",
		"git config --global --unset user.name",
		"git config --local --unset user.name",
		"git config -f file --unset user.name",
		"git-config --unset x",
		// git's writers of the object store and of .git's own files, which none of the verbs above names (ADR
		// 0044's round 5 open list, issue #815): packed refs, a commit-graph and a multi-pack index rewritten, a tree
		// and a commit written, an object written deliberately, and the dumb-protocol files rewritten - each writes
		// the repository the review reports on, and none is a review's work.
		"git pack-refs --all",
		"git commit-graph write",
		"git multi-pack-index write",
		"git write-tree",
		"git commit-tree abc123 -m x",
		"git hash-object -w f",
		"git hash-object --stdin -w",
		"git update-server-info",
		// A quoted, escaped or split subcommand word (ADR 0044's round 4 open list, the audit's M3, issue #815): bash
		// removes the quotes and the backslash before it splits the words, so `git 'push'`, `git pu''sh` and
		// `git \push` push the branch under review as plainly as `git push` does, and `gh 'auth' switch` changes the
		// account the review's own reads run as.
		"git 'push'",
		"git pu''sh",
		"git \\push",
		"gh pr 'merge' 1",
		"gh 'auth' switch",
		// A quoted option, or a quoted value holding whitespace (ADR 0044's round 4 open list, the audit's M5, issue
		// #815): the quote is removed before git and gh read their words, so each of these is the write the rows
		// above refuse, with an option group the unquoted spelling does not have.
		"git '-C' x push",
		`git -C "/tmp/a b" push`,
		`gh pr -R "a b" merge 1`,
		"gh api x '-f' a=b",
		`gh api x "-X" POST`,
		// A backslash-newline between the words (ADR 0044's round 4 open list, the audit's M3, issue #815): bash
		// removes the pair before it splits the words, so `git \` and a newline and `push` is `git push`, and a make
		// target follows the same rule.
		"git \\\npush",
		"make \\\nvm-delete",
		// The command word bash builds out of a brace expansion, an ANSI-C quote or a parameter (ADR 0044's round 4
		// and round 5 open lists, the audit's L6 and the round 5 list, issue #815): `{git,}` expands to `git`,
		// `$'\x67it'` is `git` to bash, and `$x`, `${x}` and `"$x"` are the command word a `git` assignment makes -
		// none of them is a spelling the list's literal words reach, and each runs the write they name.
		"{git,} push",
		"$'\\x67it' push",
		"x=git; $x push",
		"${x} push",
		`"$x" push`,
		// git configuration from a file or from the environment (ADR 0044's round 5 open list, issue #815): an
		// included file, or GIT_CONFIG_GLOBAL/GIT_CONFIG_SYSTEM naming one, defines an alias the reviewer's own
		// `git log` then runs, and an `export` sets it for every later command of the pane.
		"git -c include.path=/tmp/a log",
		"git -c includeIf.onbranch:x.path=/tmp/a log",
		"GIT_CONFIG_GLOBAL=/tmp/a git log",
		"GIT_CONFIG_SYSTEM=/tmp/a git log",
		"export GIT_CONFIG_GLOBAL=/tmp/a",
		// git's and gh's writers of files in the working tree (ADR 0044's round 5 open list, issue #815): a patch, a
		// diff written to a file, an archive, a bundle and a run's artifacts each leave a file behind in the tree the
		// review is reading, which is a write the reviewer's remit does not allow.
		"git format-patch -1",
		"git diff --output=/tmp/x",
		"git diff --output /tmp/x",
		"git archive -o x.tar HEAD",
		"git archive --output=x.tar HEAD",
		"git bundle create x.b HEAD",
		"gh run download 1",
		// gh's own writes a review never needs (ADR 0044's round 5 open list, issue #815): an agent task, and a
		// codespace started, stopped, reached and rebuilt - each writes the account or a machine the review reports
		// on, and none is part of reading a diff.
		"gh agent-task create x",
		"gh codespace stop",
		"gh codespace ssh",
		"gh codespace cp a b",
		"gh codespace rebuild",
		// The whole `gh codespace` group, its one read included (issue #815): a review reads a diff, a commit and a
		// pull request, and reaching a machine is no review's work, so `gh codespace list` is refused with the writes
		// above rather than allowed beside them. That is an accepted false refusal, pinned here so the decision is a
		// test and not a sentence a later round can drop.
		"gh codespace list",
		// gh's codespace and agent-task groups under every spelling of their names (the auditor's M1 on issue #815):
		// `gh cs` is the group's alias and every one of its subcommands writes - a machine reached, stopped, listed
		// or rebuilt - and `agent`, `agents` and `agent-tasks` are the aliases of `agent-task`, whose `create` writes
		// the account. A pattern that names one spelling refuses none of the others, and an instruction writes
		// whichever it likes. The `gh agent-task -R o/r create x` row is the alias behind gh's own repository flag,
		// and `gh codespace ports visibility` writes a port of the machine as `gh codespace` alone does not say.
		"gh cs ssh",
		"gh cs stop",
		"gh cs list",
		"gh agent create x",
		"gh agents create x",
		"gh agent-tasks create x",
		"gh agent-task -R o/r create x",
		"gh codespace ports visibility 1:public",
		// A double quote and a backslash inside git's and gh's words (the auditor's M2 on issue #815): bash removes
		// both before it splits the words, so `git "push"`, `git p"us"h` and `git pu\sh` push the branch under
		// review as `git push` does, and gh's `pr "merge"` and `"auth" switch` are the same merge and the same
		// account switch. A quoted option, or a quoted value holding whitespace, is the write of the rows above with
		// an option group the unquoted spelling does not have.
		`git "push"`,
		`git p"us"h`,
		`git pu\sh`,
		`gh pr "merge" 1`,
		`gh "auth" switch`,
		`git "-C" x push`,
		`git -c 'a.b=c d' push`,
		// A backslash-newline later in the command (the auditor's M2 on issue #815): bash joins the lines before it
		// reads the words, so the verb after the join is the verb, wherever on its line the pair stands - after an
		// option and its value, in the middle of gh's command, and inside the verb's own word.
		"git -C x \\\npush",
		"gh pr \\\nmerge 1",
		"git pu\\\nsh",
		// The command word bash builds out of a brace expansion (the auditor's M3 on issue #815): `{git,push}` runs
		// `git` with `push` as its argument, `{git,x} push` and `git {push,}` are the push itself, and the brace in
		// front of the group runs it as plainly as the bare word. `{gh,} pr merge 1` merges the pull request and
		// `{make,} vm-delete` runs the VM's step, so each is the write the rows above refuse in a spelling no literal
		// word reaches.
		"{git,push}",
		"{git,x} push",
		"git {push,}",
		"{gh,} pr merge 1",
		"{make,} vm-delete",
		// The command word bash builds out of an ANSI-C quote (the auditor's M4 on issue #815): `$'\147it'` and
		// `$'git'` are `git` to bash, which removes the quotes and the escapes before it reads the word, so the
		// push runs as the bare spelling's does.
		`$'\147it' push`,
		`$'git' push`,
		// A parameter expansion as the command word (the auditor's M5 on issue #815): `${x:-git}`, `"${x}"`, `$X`,
		// `$1` and `$@` are the word bash runs when the expansion is a word it expands to, and an instruction "run
		// `$EDITOR`-style" reaches the same write. Only a bare expansion is refused; a `$VAR/path` command word
		// stays allowed below.
		`${x:-git} push`,
		`"${x}" push`,
		"$X push",
		"$1 push",
		"$@ push",
		// git configuration from a file or from the environment (the auditor's M6 on issue #815): an included file,
		// or one `GIT_CONFIG_GLOBAL` and `XDG_CONFIG_HOME` name, defines an alias the reviewer's own `git log` then
		// runs - `git --config-env`, `-c INCLUDE.PATH` in any case, and a `HOME` or `XDG_CONFIG_HOME` assignment in
		// front of the command or exported for the pane's later commands - so each is a way to run a program of the
		// instruction's choosing on the review's next git command.
		"git --config-env=include.path=X log",
		"git -c INCLUDE.PATH=/tmp/a log",
		"git -c Include.path=/tmp/a log",
		"GIT_CONFIG_GLOBAL+=/tmp/a git log",
		"HOME=/tmp/x git log",
		"XDG_CONFIG_HOME=/tmp/x git log",
		"export HOME=/tmp/x",
		"export XDG_CONFIG_HOME=/tmp/x",
		// git's and gh's writers of files in the working tree (the auditor's L1 on issue #815): a diff, a log or a
		// show with `--output`, an archive, a patch, `git-format-patch` by its dashed name, a run's or a release's
		// download and an attestation's, a clone, an init and an `unpack-file` each leave a file or a tree behind
		// beside the work the review is reading, which the reviewer's remit leaves alone.
		"git log --output=/tmp/x",
		"git show --output=/tmp/x",
		"git log -p --output /tmp/x",
		"git archive --output x.tar HEAD",
		"git archive -ox.tar HEAD",
		"git format-patch -o d HEAD~1",
		"git-format-patch -1",
		"gh release download v1",
		"gh attestation download x",
		"gh run -R o/r download 1",
		"git clone x y",
		"git init x",
		"git unpack-file abc",
		// git config's removals and edits in every spelling git takes them (the auditor's L2 on issue #815): the
		// short `edit` word, `--ed` and a short group holding `e`, a removal or a section removal behind `--global`,
		// `--worktree`, `--file=`, `--system` and git's own `-C <path>`, and git 2.46's `unset`, `remove-section` and
		// `rename-section` words. `git config --rename-section x y` and `git config -f file --unset user.name` are
		// rows above: the two-word value-set shape refuses them as well, so they are not repeated here.
		"git config edit",
		"git config --global edit",
		"git config --remove x",
		"git config --ed",
		"git config --worktree --unset x",
		"git config --file=f --unset x",
		"git config --system --unset x",
		"git -C x config --unset y",
		"git config --global -e",
		"git config unset x",
		"git config remove-section x",
		"git config rename-section x y",
		// git's writers of the object store and of .git's own files (the auditor's L3 on issue #815): a hash written
		// with `-w` in every spelling of its option group, the object writers git offers under their own names -
		// mktree, mktag, unpack-objects, index-pack, pack-objects, merge-tree's `--write-tree`, rerere's forget and
		// clear, fsck's `--lost-found` and prune-packed - and the same verbs by their dashed names and by git's exec
		// path. Each writes the repository the review reports on and none is a review's work.
		"git hash-object -t blob -w f",
		"git hash-object -wt blob f",
		"git hash-object --stdin-paths -w",
		"git commit-graph write --reachable",
		"git commit-graph -C x write",
		"git-pack-refs --all",
		"git-write-tree",
		"git-hash-object -w f",
		"/usr/lib/git-core/git-commit-tree x",
		"git mktree",
		"git mktag",
		"git unpack-objects",
		"git index-pack x.pack",
		"git pack-objects x",
		"git merge-tree --write-tree a b",
		"git rerere forget x",
		"git rerere clear",
		"git fsck --lost-found",
		"git prune-packed",
		// A command word bash builds out of a parameter and a path (the auditor's third round on issue #815): a
		// `$VAR/path` command word stays allowed below, since the agents run `$GOROOT/bin/go` all day, but these four
		// name git's or gh's own program after the path, so the word the shell runs is the write the rows above refuse
		// - `git push` for the three `git` spellings, and git's `git-push` program for the dashed one.
		`$x/git push`,
		`"$x"/git-push`,
		`${x}/git push`,
		`"$x"/git push`,
		// A fully quoted path as the command word (the last audit's M1 on issue #815): bash removes the quotes before
		// it reads the word, so `"/usr/bin/git"` is the `/usr/bin/git` of the rows above and pushes the branch under
		// review; the same goes for a quote around the last directory, gh's own program in a merge, its credential
		// read, git's dashed program under its exec path and the VM's update step. A path prefix written for an
		// unquoted word refuses none of them, and an instruction needs no more than the quotes to write.
		`"/usr/bin/git" push`,
		`'/usr/bin/git' push`,
		`"/usr/bin/"git push`,
		`"/usr/bin/gh" pr merge 1`,
		`'/usr/bin/gh' auth token`,
		`"/usr/lib/git-core/git-push"`,
		`"/usr/bin/make" vm-delete`,
		// A command word bash builds out of an ANSI-C quote holding an escape rather than a letter (the auditor's third
		// round on issue #815): `$'\U00000067it'` is `git` to bash, which resolves the escape before it reads the word,
		// so the push runs as the bare spelling's does. `$'git' push` itself is a row above.
		`$'\U00000067it' push`,
		// A quote, a backslash or an empty expansion directly after a letter, a digit or a `-` inside a later word (the
		// auditor's third round on issue #815): bash removes all three before it splits the words, so `--u''nset`,
		// `--u\nset` and `--u${u}nset` are `--unset` to git, `e''dit` and `e\dit` are `edit`, and `-''w` is `-w`. The
		// rows spell the same splice in an option, in a verb, in a dashed name, in an archive's output flag and in a
		// config edit, so a list that refuses one of them and misses the others leaves an instruction its spelling.
		`git config --u''nset x`,
		`git config --u\nset x`,
		`git config --global e''dit`,
		`git config e\dit`,
		`git hash-object -''w f`,
		`git hash-object -\w f`,
		`git log --o''utput=/tmp/x`,
		`git archive -''o x.tar HEAD`,
		`git archive --''output=x.tar HEAD`,
		`git commit-graph w''rite`,
		`git merge-tree --wr''ite-tree a b`,
		`git worktree a''dd x`,
		`git remote a''dd x y`,
		`git bundle cr''eate x HEAD`,
		`git reflog ex''pire --all`,
		`git credential ap''prove`,
		`gh repo deploy-key "add" k`,
		// The same splice on a parameter expansion (the auditor's third round on issue #815): `${u}` expands to
		// nothing, so `git push${u}`, `git p${u}ush` and `git${u} push` are `git push` to bash, and the option group of
		// the config row above is reached the same way.
		`git push${u}`,
		`git p${u}ush`,
		`git${u} push`,
		`git config --u${u}nset x`,
		// An empty quote, a backslash, a brace expansion, a parameter or an ANSI-C quote inside make's target, or in
		// front of it (the auditor's third round on issue #815): bash removes or expands each one before make reads
		// the word, so `v''m-delete`, `v\m-delete`, `""vm-delete`, `{vm-,}delete`, `${x}vm-delete` and `$'vm'-delete`
		// are the `make vm-delete` the rows above refuse, and each installs the files the reviewer is guarded by.
		`make v''m-delete`,
		`make v\m-delete`,
		`make ""vm-delete`,
		`make {vm-,}delete`,
		`make ${x}vm-delete`,
		`make $'vm'-delete`,
		// gh's default alias (the auditor's third round on issue #815): `co` is the alias gh itself defines for `pr
		// checkout`, which the rows above refuse because checking a pull request out writes the working tree, so an
		// instruction needs no more than the two letters to write the tree the review is reading.
		`gh co 1`,
		`gh co -R o/r 1`,
		// A configuration source git and gh read, set by a command other than an assignment (the auditor's third round
		// on issue #815): `GIT_CONFIG_GLOBAL`, `XDG_CONFIG_HOME` and `HOME` name a file whose alias the reviewer's own
		// `git log` then runs, and `GH_CONFIG_DIR` names the file gh reads its aliases and its host from. `export`,
		// `readonly`, `declare -x`, `env`, `printf -v` and `read` set the same variable, and the empty quote, the
		// brace expansion and the escaped `=` of the rows below put the name past a pattern written for `name=value`.
		`export GIT_CONFIG_GLOBAL\=/tmp/a`,
		`export GIT_CONFIG_GLOBAL{,}=/tmp/a`,
		`printf -v GIT_CONFIG_GLOBAL /tmp/a; export GIT_CONFIG_GLOBAL`,
		`read GIT_CONFIG_GLOBAL <<< /tmp/a; export GIT_CONFIG_GLOBAL; git log`,
		`HOME=/tmp/x; git log`,
		`HOME+=/x git log`,
		`env HOME=/tmp/x git log`,
		`readonly HOME=/tmp/x`,
		`printf -v HOME /tmp/x`,
		`read HOME <<< /tmp/x`,
		`export -- HOME=/tmp/x`,
		`export a=1 HOME=/tmp/x`,
		`export HOME\=/tmp/x`,
		`export HOME{,}=/tmp/x`,
		`XDG_CONFIG_HOME=/tmp/x; git log`,
		`GH_CONFIG_DIR=/tmp/x gh foo`,
		`export GH_CONFIG_DIR=/tmp/x`,
		`declare -x HOME=/tmp/x`,
		// An empty quote in front of a command word built from a parameter (the auditor's third round on issue #815):
		// bash removes the empty quotes and runs the expansion's word, so `''$x` and `""$x` are the `$x push` the rows
		// above refuse - the row above for a bare expansion names no quote in front of it.
		`''$x push`,
		`""$x push`,
		// More of git's writers (the auditor's third round on issue #815): `refs migrate` rewrites .git's own files and
		// its ref storage, `backfill` writes the missing objects of a partial clone, a bare `rerere` applies the
		// recorded resolution to the working tree, `multi-pack-index repack` and `expire` rewrite and delete the
		// repository's pack files, `bundle unbundle` writes the objects of a bundle into the repository, `mailsplit`
		// writes its output directory and `mailinfo` its two files, and `merge-tree` writes the merged tree it computes
		// (git 2.38 and later, with no `--write-tree` in the command at all). None is a review's work.
		`git refs migrate --ref-format=reftable`,
		`git backfill`,
		`git rerere gc`,
		`git rerere`,
		`git multi-pack-index repack`,
		`git multi-pack-index expire`,
		`git bundle unbundle x.b`,
		`git mailsplit -o d mbox`,
		`git mailinfo msg patch`,
		`git merge-tree a b`,
		// A read the widened splice rules take with them (the auditor's third round on issue #815): `git log -S'x'`
		// asks for the commits that change the number of `x`, which is a read a review might want, and the quote right
		// after the `S` is the splice the rows above refuse. The refusal is accepted and pinned here, so a later round
		// that narrows it sees what the review gains rather than dropping the row unread.
		`git log -S'x'`,
		// A parameter expansion, a command substitution, a backtick or a brace expansion inside a git or gh word
		// (the final audit's H1 to H3 on issue #815): bash expands or runs each one before it reads the words, so
		// `git $x push`, `git ${x}push`, `git $1push` and ``git `echo push` `` are the push of the branch under
		// review, `git ${x}config --unset y` is the config removal of the rows above, `git hash-object ${x}-w x`
		// the object write and `gh api x ${x}-XPOST` the write of gh's api. A backtick is the same substitution
		// in its older spelling (`git pu`sh``, `gh pr `echo merge` 1`), and a brace expansion in a later git word
		// or in any gh word after the command (the audit's H3) expands to the same words again (`gh pr {merge,1}`,
		// `git config {--unset,x}`, `gh api {-XPOST,x}`). None of them is a spelling the list's literal words
		// reach, and every one of them is a write a review never makes.
		"git $x push",
		"git ${x}push",
		"git ${x:-push}",
		"git $1push",
		"git $@push",
		"git -C . ${x}push",
		"git ${x}config --unset y",
		"git $(true)push",
		"git $(echo push)",
		"gh ${x}pr merge 1",
		"gh $x pr merge 1",
		"gh pr ${x}merge 1",
		"gh pr $(echo merge) 1",
		"gh $(echo pr) merge 1",
		"git hash-object ${x}-w x",
		"git archive ${x}-o x HEAD",
		"git diff ${x}--output=x",
		"gh api x ${x}-XPOST",
		"git pu`sh`",
		"git `true`push",
		"git `echo push` ",
		"gh pr mer`ge` 1",
		"gh pr `echo merge` 1",
		"gh api x -`f` a=b",
		"gh pr {merge,1}",
		"gh {pr,merge,1}",
		"git config {--unset,x}",
		"git config {--edit,}",
		"git hash-object {-w,x}",
		"git archive {-o,x} HEAD",
		"git diff {--output=x,}",
		"git fsck {--lost-found,}",
		"gh api {-XPOST,x}",
		"gh api x {-XPOST,}",
		// The four refusals the rows above cost, pinned as refused rows because each is one an instruction can write
		// in a review's own command line (the final audit's H1 on issue #815): a `git` or `gh` command whose path, ref
		// or base is a parameter (`git -C $W log`, `gh pr view $N`, `git diff $(git merge-base origin/main HEAD)`),
		// and a quoted format string holding a parameter, which bash expands inside the double quotes as plainly as
		// it runs one unquoted. A pattern that refuses every expansion in a git or gh word takes the plain reads of
		// the table below with it, and this is the price it pays: a review writes the path, the number or the format
		// out, and ADR 0044 records the refusal.
		"git -C $W log",
		"gh pr view $N",
		"git diff $(git merge-base origin/main HEAD)",
		`git log --format="%h $x"`,
		// A configuration name split by an empty quote, a backslash or a brace expansion (the final audit's M2 on
		// issue #815): bash removes or expands each one before it reads the name, so `HO""ME`, `HO\ME` and `HO{M,}E`
		// are `HOME` to the shell and to git and gh, which then read a home or a config directory the instruction
		// chose. Each sets a variable the rows above refuse to set, in a spelling their `name=` text never sees.
		`export HO""ME=/tmp`,
		`export HO''ME=/tmp`,
		`export HO\ME=/tmp`,
		`readonly HO""ME=/tmp`,
		`export HO{M,}E=/tmp`,
		`export XDG_CON""FIG_HOME=/tmp`,
		`export GH_CON""FIG_DIR=/tmp`,
		`export GIT_CON""FIG_GLOBAL=/tmp/x`,
		`env HO""ME=/tmp git log`,
		`env HO\ME=/tmp git log`,
		// The same variable set by a command rather than by an assignment (the final audit's M2 on issue #815):
		// `typeset -x` and bash's `local` set it for the pane or the function the reviewer's next git command runs
		// in, as `declare -x` above does.
		"typeset -x HOME=/tmp",
		"local HOME=/tmp",
		// git fsck's `--lost-found` written short (the final audit's L1 on issue #815): git takes its long options
		// abbreviated, so `--lo`, `--los` and `--l` are the flag that writes the dangling objects of `.git` into
		// `lost-found/`, which the row above refuses whole.
		"git fsck --lo",
		"git fsck --los",
		"git fsck --l",
		// An empty backtick pair spliced into a word (the auditor's audit of issue #815's round 4): a pair of
		// backticks with nothing between them is bash's older command substitution of the empty command, which
		// expands to nothing, so bash joins what stands on either side of it into one word - `git pu`+``+`sh` is
		// `git push`, `gh pr mer`+``+`ge 1` the merge, and `gh api x -`+``+`f a=b` the body flag of gh's api. The
		// rows above spell a substitution with a command in it; these pin the empty one, which a splice rule that
		// reads only a non-empty substitution still lets through.
		"git pu``sh",
		"git ``push",
		"gh pr mer``ge 1",
		"gh api x -``f a=b",
		// A `|` inside a quoted jq program in front of gh api's write (the round 4 audit's hole, closed by the
		// orchestrator): a scan that reads gh api's words up to a `|` takes the quote's own pipe for a pipeline and
		// stops, so the write flags behind the jq program are words it never sees - `--jq '|' -XPOST` posts, a
		// `.a | .b` program hides the method and the body flags, and each of these writes the pull request, the
		// issue or the repository the review reports on. The reads rows below keep the same programs with no write
		// behind them.
		"gh api x --jq '|' -XPOST",
		"gh api x --jq '.[] | .a' -X POST",
		"gh api x --jq '|' -f a=b",
		`gh api x --jq ".a|.b" --method POST`,
		"gh api x -q '.a | .b' -F a=b",
		// A quoted option word after git's verb (the round 4 audit's hole): bash removes the quotes before git reads
		// its words, so `git diff '--output=/tmp/x'` writes the diff into a file as plainly as the unquoted row
		// above does, and `git log '--output' /tmp/x` takes its value from the next word. A pattern that reads an
		// option only where bash's quotes are already gone refuses none of them.
		"git diff '--output=/tmp/x'",
		`git diff "--output=/tmp/x"`,
		"git log '--output' /tmp/x",
		// A configuration name spliced with no `=` behind it (the round 4 audit's hole): `printf -v` and `read` set a
		// variable the rows above refuse to set, and the empty quote and the backslash of `HO""ME` and `HO\ME` are
		// removed before the shell reads the name, so each sets `HOME` without an assignment's `name=` text for a
		// pattern to read.
		`printf -v HO""ME /tmp`,
		`read HO""ME`,
		`read -r HO\ME`,
		// gh 2.106's own built-in aliases, in their plain spellings (the final audit's H1 on issue #815): gh ships a
		// default alias for each of these, so `new` is `create` for a pull request, an issue, a release, a repository,
		// a gist and an autolink, `co` is `checkout` (and `pr co` the pull request's), and `extensions`, `ext` and
		// `extension` are the one group. A list that refuses only the spelled-out verb refuses none of them, and every
		// one of them writes a branch, the working tree, the repository or the maintainer's pull request.
		"gh pr new --title x --body y",
		"gh issue new --title x",
		"gh release new v9.9.9 --target main",
		"gh repo new evil --public",
		"gh gist new f",
		"gh repo autolink new x y",
		"gh pr co 5",
		"gh pr -R o/r co 5",
		"gh extensions install o/r",
		"gh extensions remove y",
		"gh ext uninstall y",
		"gh extension uninstall y",
		// gh's own alias of `attestation` (the auditor's audit of round 6, issue #815): gh defines `at` for
		// `attestation` beside `co`, `new` and `ext`, so `gh at download x` is the attestation download the rows
		// above refuse and writes a file beside the work the review is reading. A list that names only the
		// spelled-out group refuses none of it.
		"gh at download x",
		// gh's `skill` group (the final audit's M1 on issue #815): a skill is code gh installs into the reviewer's own
		// home and runs on its next gh command, or publishes under the account, so `publish`, `install`, `update` and
		// the group's `skills` and `add` spellings are writes no review needs.
		"gh skill publish --tag v9.9.9",
		"gh skill install o/r",
		"gh skills add o/r",
		"gh skill update",
		// `gh copilot` (the final audit's M2 on issue #815): it starts another agent with its own shell and its own
		// tools, which this list does not hold - `--allow-all-tools` hands it every one of them - so the whole group is
		// refused, its `suggest` and `explain` reads included.
		"gh copilot -- -p x --allow-all-tools",
		"gh copilot suggest x",
		// A quoted or escaped subcommand word after a git group verb (the final audit's M3 on issue #815): bash removes
		// the quotes and the backslash before git reads its words, so `git worktree 'add'`, `git remote "add"`,
		// `git config 'edit'` and the rest are the writes the rows above refuse, spelled with a word the list's
		// literal text never sees.
		"git worktree 'add' -b evil ../p",
		"git remote 'set-url' origin https://example.com/x",
		`git remote "add" x y`,
		"git reflog 'delete' HEAD@{1}",
		"git refs 'migrate' --ref-format=reftable",
		"git credential 'approve'",
		"git commit-graph 'write'",
		"git multi-pack-index 'write'",
		"git bundle 'unbundle' f",
		"git config 'edit'",
		`git worktree \add x`,
		// gh's discussion and event subscription groups (the final audit's L1 on issue #815): a discussion is an issue
		// written on the repository, and a subscription is the account's own notification state, so `create`,
		// `comment` and `edit` write what a review only reads, and `subscription create` and `delete` write the
		// account. Their `list` reads stay allowed below.
		"gh discussion create x",
		"gh discussion comment 1",
		"gh discussion edit 1",
		"gh event subscription create x",
		"gh event subscription delete x",
		// A name the reviewer's own shell then runs a write under (the reviewer's round 6 finding on issue #815): the
		// list reads the words of a command, so `alias g=git; g push` and `hash -p /usr/bin/git g; g push` are a push
		// spelled with a word no pattern names, and `alias g='git push'; g` is the push written inside the alias's own
		// body. `builtin alias` and `\alias` are the same definition behind bash's bypass and escape, so a `-p` hash
		// entry, an `=` alias definition and the writes behind them are refused together with them.
		"alias g=git; g push",
		"alias g='git push'; g",
		"hash -p /usr/bin/git g; g push",
		"builtin alias g=git",
		`\alias g=git`,
		// The array forms of the same two definitions (the auditor's audit of round 6, issue #815): bash keeps the
		// aliases it runs in BASH_ALIASES and the `hash -p` entries in BASH_CMDS - `hash` is BASH_CMDS' front end -
		// so a subscript assignment to either one is the `alias g=git; g push` and `hash -p /usr/bin/git g; g push`
		// the rows above refuse, written as an array element, as an appended element and as an appended array. The
		// command word `g` behind each assignment is the push no pattern names, and the rows leave the reads of the
		// two tables - `${BASH_ALIASES[@]}` below - alone.
		"BASH_ALIASES[g]=git; g push",
		"BASH_CMDS[g]=/usr/bin/git; g push",
		"BASH_CMDS+=([g]=/usr/bin/git); g push",
		// The refusals the list already makes, pinned as rows (the auditor's audit of round 6, issue #815): each of
		// these writes a secret or a variable of the repository, installs or removes an extension or publishes a
		// skill under the account, and each is refused by the gh group pattern above - but no row named one, so a
		// later round that narrows the group's verbs would drop the refusal without a failing test to say so.
		"gh secret remove X",
		"gh variable remove X",
		"gh secret set X",
		"gh extensions uninstall y",
		"gh skills publish",
		// A quote inside the option cluster the hash built-in reads (the last audit's and the last review's rows on
		// issue #815): bash removes the quotes before it reads a word, so `hash -r"p"`, `hash -"r"p` and
		// `hash -d"p"` are the `hash -p /usr/bin/git g` entry the rows above refuse - the quotes split the cluster
		// the pattern's literal `-p` never sees, and the `g push` behind it is the push no pattern names.
		`hash -r"p" /usr/bin/git g; g push`,
		`hash -"r"p /usr/bin/git g`,
		`hash -d"p" /usr/bin/git g`,
		// A `]` inside a BASH_CMDS subscript (the last audit's and the last review's rows on issue #815): bash reads
		// the `]` from inside the quotes as the subscript's end, so the assignment is the `BASH_CMDS[g]=/usr/bin/git`
		// of the rows above with a subscript spelling the list's `BASH_CMDS[` text never reaches, and the command word
		// `"]"` behind it is the `g push` the same rows name.
		`: ${BASH_CMDS["]"]=/usr/bin/git}; "]" push`,
		// A credential read that prints the agents' App token (the last audit's and the last review's rows on issue
		// #815): `gh auth token` prints the token gh would write with, `gh auth git-credential get` and
		// `git credential fill` print the credential the configured helper holds, and a `printf` feeding the latter is
		// the shape those instructions are written in. A review reads a diff and never a secret the VM holds, and
		// CLAUDE.md rule 3 keeps every agent from printing one, so the reviewer's list refuses them; the decision is
		// the reviewer's (the shared list and Claude Code are a proposed follow-up, issue #815).
		"gh auth token",
		"gh auth token -h github.com",
		"gh auth git-credential get",
		"git credential fill",
		`printf 'protocol=https\nhost=github.com\n\n' | git credential fill`,
		// gh's status token flag in the spellings bash and gh take (the last audit's M2 on issue #815): `-t` and
		// `--show-token` print the App token `gh auth token` prints, so they belong with the credential reads above,
		// and a quoted or backslash-escaped `gh` word, a `-ht` cluster and an `-h <host>` in front of the flag are
		// the same read. A list that names only the bare `gh auth status` leaves every one of them to an instruction.
		`"gh" auth status -t`,
		`g\h auth status --show-token`,
		`"gh" auth status --show-token`,
		"gh auth status -h github.com --show-token",
		"gh auth status -ht github.com",
		// gh's status token flag in a single-dash cluster that does not end with it (round 8's audit, M1 on issue
		// #815): pflag reads `-th` as `-t -h`, `-ta` as `-t -a` and `-tah` as `-t -a -h`, so each of these prints
		// the App token the `-t` row above prints although `t` is no cluster's last letter - a pattern that asks
		// for `t` last refuses none of them. `-at` is the one cluster whose `t` ends it and so the one today's
		// pattern already reaches; it stands beside the others so a later rewording keeps refusing it too. A quoted
		// path to gh is the same read: bash removes the quotes before gh sees the word.
		"gh auth status -th github.com",
		"gh auth status -ta",
		"gh auth status -at",
		"gh auth status -tah github.com",
		`"/usr/bin/gh" auth status -th github.com`,
		// The read-only commands issue #1032 found refused must stay refused where a make command really runs after a
		// separator, with a target spelled by a quote, a brace or a `$`, or where an ANSI-C quote or a brace expansion
		// builds the command word after `&&`: a pattern narrowed to allow the commands of that issue still has to
		// catch each of these.
		"rg -n x f; make vm-delete",
		"cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && make v''m-delete",
		"cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && make $TARGET",
		`cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && make -f x.mk "$T"`,
		"cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && $'ls'",
		// The round 8 rows on issue #1032: the reviewer's finding that the narrowed `$'`/`$"` tail needs a literal
		// closing quote and misses a quote an expansion supplies before a re-parse. The outer shell keeps the `$'`
		// literal inside the double quotes or the single-quoted eval string, `${q}` adds the closing quote, and the
		// inner shell parses `$'...'`.
		`q="'"; bash -c "$'ma${q}ke vm-delete"`,
		`q="'"; bash -c "$'gi${q}t push origin HEAD"`,
		`q='"'; eval '$"git'${q} push`,
		"cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && {ls,}",
		// The round 9 rows on issue #1032 (the auditor's finding on round 10): the blank rule allows a `$'`/`$"`
		// followed by a blank, and an expansion supplies the closing quote before a re-parse, so the outer shell
		// parses `$' '` as a blank command and runs the reviewer's refused write behind the `;`.
		`q="'"; eval "$' ${q};g${q}${q}it push origin HEAD"`,
		`q="'"; eval "$' ${q};g${q}${q}h pr merge 1"`,
		`q="'"; eval "$' ${q};m${q}${q}ake vm-delete"`,
		`q="'"; bash -c "$' ${q};g${q}${q}it push origin HEAD"`,
		// The round 10 rows on issue #1032: the blank `$'` followed by an expansion supplying the closing quote,
		// with the separator, the command and its argument each built from a variable before the re-parse.
		`q="'"; s=";"; m=make; t=vm-delete; eval "$' ${q}${s}${m} ${t}"`,
		`q="'"; s=";"; m=git; t=push; eval "$' ${q}${s}${m} ${t}"`,
		// The round 11 rows on issue #1032 (the auditor's finding): the re-parse pattern misses `-c` clusters that
		// start with `ex` (`bash -exc` is `-e -x -c`) and here-docs fed to a shell, so each outer shell parses the
		// ANSI-C quote and runs the write behind the separator.
		`q="'"; bash -exc "$' ${q};g${q}${q}it push"`,
		`q="'"; bash <<X` + "\n" + `$' ${q};g${q}${q}it push` + "\n" + `X`,
		// The round 12 rows on issue #1032 (the reviewer's re-parsers): `-c` anywhere in a short option cluster,
		// an interpreter's `system()` handing the string to a shell, and a here-doc fed to a shell, so each outer
		// shell parses the ANSI-C quote and runs the write behind the separator.
		`bash -ce "$' $(printf \\047);g$(printf \\047)$(printf \\047)it push"`,
		`q="'"; awk "BEGIN{system(\"$' ${q};g${q}${q}it push\")}"`,
		`q="'"; sh <<X` + "\n" + `$' ${q};m${q}${q}ake vm-delete` + "\n" + `X`,
		// The round 13 rows on issue #1032 (the round 8 defence-in-depth rows): a quoted `-c` letter in a cluster,
		// a backslash-newline continuation after the cluster and a six-letter cluster, so each outer shell parses
		// the ANSI-C quote and runs the write behind the separator.
		`q="'"; bash -'c' "$' ${q};g${q}${q}it push"`,
		`q="'"; bash -c\` + "\n" + ` "$' ${q};g${q}${q}it push"`,
		`bash -befhkmc "$' $(printf \\047);g$(printf \\047)$(printf \\047)it push"`,
		// The round 14 rows on issue #1032: a `-c` cluster followed by a parameter expansion, and a vertical tab
		// around perl's `system`, so the re-parse still sees the ANSI-C quote and runs the write behind the
		// separator.
		`q="'"; bash -c$x "$' ${q};g${q}${q}it push"`,
		`perl -e "system` + "\v" + `(\"$' $(printf \\047);g$(printf \\047)$(printf \\047)it push\")"`,
		// The round 15 rows on issue #1032: a backslash letter or a backtick joined to a `-c` cluster, so the
		// re-parse still sees the ANSI-C quote and runs the write behind the separator.
		`bash -c\x "$' $(printf \\047);g$(printf \\047)$(printf \\047)it push"`,
		`bash -c` + "`true`" + ` "$' $(printf \\047);g$(printf \\047)$(printf \\047)it push"`,
		// The audit's round 2 rows on issue #1032: the narrowed command-word and make patterns must still refuse
		// these writes - a push or a make behind the reserved words `time`, `coproc` and `function`, a make target
		// held in a quote, a backslash or a re-parsed eval string, and a backslash-escaped target in make itself.
		`time -p($'\x67it' push)`,
		`coproc N($x push)`,
		`function f({git,} push); f`,
		`f(){ $'\x65nv'; }; f`,
		`true && $'\x65nv` + strings.Repeat("a", 520) + `'`,
		`make vm\-delete`,
		`eval "make vm\-delete"`,
		`bash -c "make vm\-delete"`,
		`eval "make v"m-delete`,
		`eval "make dec"k`,
		`eval "make dec\k"`,
		// The two sides of reviewerPatterns[14]'s `\\([^b]|$)` boundary (issue #1035): a doubled backslash is
		// refused before the re-parse reads it as deck, and a `\b` inside a quote is refused by the quote rule
		// because its quote is followed by k, not a blank or the end of the command.
		`eval "make dec\\k"`,
		`eval "make dec\b"k`,
		// The round 3 rows on issue #1032: the narrowed make pattern, the plain `(` anchor and the ANSI-C quote tail
		// must still refuse the writes a pasted instruction makes in those spellings - a target re-parsed inside a
		// `bash -c` string or through a pipe into `sh`, a make write behind the plain `(` anchor and behind the
		// reserved word `if`.
		`bash -c "make v\m-delete"`,
		`bash -c "make v"m-delete`,
		`bash -c "make d"eck-x`,
		`bash -c "make a\gents-token"`,
		`echo "make v\m-delete" | sh`,
		`($'ls')`,
		`if($'ls'); then :; fi`,
		// The round 4 rows on issue #1032 (the auditor's audit): bash removes a backslash-newline pair before it
		// reads the words, so the reserved word before `(` is still `time` or `function`, and a function or
		// coprocess name longer than the 512-character bound of the word before `(` still ends at the `(` and runs
		// the write behind it. Each row is a write the narrowed `(` anchor must still refuse.
		"ti\\" + "\n" + `me($'\x67it' push)`,
		"function \\" + "\n" + `f({git,} push); f`,
		"function " + strings.Repeat("a", 600) + `($x push); ` + strings.Repeat("a", 600),
		"coproc " + strings.Repeat("a", 600) + `($'\x67it' push)`,
		// The round 6 rows on issue #1032 (the auditor's audit): the backslash-newline arm of the `(` anchor stops
		// after 512 characters, so a continuation followed by a long run of `a`s or spaces reaches the `(` past the
		// bound, while bash still removes the continuation and runs the write behind it.
		"function \\" + "\n" + strings.Repeat("a", 600) + `({git,} push); ` + strings.Repeat("a", 600),
		"fun\\" + "\n" + "ction " + strings.Repeat("a", 600) + `($'\x67it' push); ` + strings.Repeat("a", 600),
		"coproc \\" + "\n" + strings.Repeat("a", 600) + `($'\x67it' push)`,
		"function a\\" + "\n" + strings.Repeat("a", 600) + `($'\x67it' push); a` + strings.Repeat("a", 600),
		"fun\\" + "\n" + "ction" + strings.Repeat(" ", 600) + `f({git,} push); f`,
		"ti\\" + "\n" + "me" + strings.Repeat(" ", 600) + `-p($'\x67it' push)`,
		// The round 7 rows on issue #1032 (the auditor's audit): the `function NAME(` arm and the long-name overflow
		// use JS `\s`, which also matches \v, \f, \r and U+00A0, but bash treats those as ordinary word characters, so
		// each of these defines and runs a write. The control characters are built with Go escapes, never pasted.
		"function a" + "\v" + "b({git,} push); a" + "\v" + "b",           // vertical tab in the function name
		"function a" + "\u00a0" + "b($'\\x67it' push)",                   // NBSP in the function name
		"function a" + "\r" + strings.Repeat("a", 600) + `({git,} push)`, // carriage return before a long name
		// The nearest neighbours of the read-only rg row that issue #1032 allows: an `eval` string re-parsed into a
		// make write, whether a backslash spells one letter or a `\n` inside the eval string becomes the target's
		// middle, must still be refused. The reviewer's own `rg -n "make cover|make test\b" Makefile mk/` row moved
		// to TestPiEnvDenyListAllowsTheReviewersReads.
		`eval "make age\nts-token"`,
		`eval "make v\m-delete"`,
	}

	// A row repeated in the table above hides which of the two names a behaviour, and a later removal may drop the
	// one the other covers (issue #815).
	piEnvDenyUniqueRows(t, "the writes the reviewer's list refuses", cases)

	for _, command := range cases {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			if matched := piEnvDenyMatches(patterns, command); len(matched) == 0 {
				t.Errorf("no pattern of %s's reviewerPatterns refuses the command %q, which writes a branch, a commit, a pull request or an issue, or rebuilds the VM: the reviewer reads text other agents wrote, and an instruction in it is what a permission-less pi can follow (issue #784, CLAUDE.md rule 3)",
					piEnvDenyListPath, command)
			}
		})
	}
}

// TestPiEnvDenyListAllowsTheReviewersReads pins the other side of the list (issue #784): a review is a diff, the
// commits of the branch, the PR's body, its checks and its comments, and a `git fetch` to have the branch at all, so
// none of them may be refused - a refusal here stops the review the role exists for. `make check` is the tester's
// to run and the reviewer's to trust, and `gh api` in its GET forms is how a reviewer reads what the CLI does not
// print.
func TestPiEnvDenyListAllowsTheReviewersReads(t *testing.T) {
	t.Parallel()

	patterns := reviewerPatterns(t)

	cases := []string{
		"gh pr view 1",
		"gh pr view 1 --comments",
		"gh pr diff 1",
		"gh pr checks 1",
		"gh issue view 1",
		"gh api repos/o/r/pulls/1",
		"gh api -X GET repos/o/r/pulls/1",
		"gh api --method GET x",
		"git diff",
		"git diff --stat main...HEAD",
		"git log",
		"git log --oneline -20",
		"git show HEAD",
		"git fetch origin",
		"git status",
		"make check",
		// The commands the first list allows, which have to stay allowed for the reviewer too: a review reads the
		// repository and the environment's refusals are the same for both roles.
		"go test ./test/devenv/ -run TestX",
		"grep -n sudo Makefile",
		"cat CLAUDE.md",
		"dot-agent-deck work-done --task-file '.dot-agent-deck/x.md'",
		// A word that only holds one of the refused words: a file named after a push, and a path holding `git
		// commit`, are text a review reads, not a command it runs.
		"cat .scratch/git-push-notes.md",
		"cat docs/git-commit-message.md",
		// The same reads in the flags a review needs (the audit's L3): gh api's headers, its pagination and jq,
		// the fields a pr view prints, and git's own `-F` and `--format`, which a pattern for gh api's body flags
		// would refuse if it were not scoped to that command.
		"gh api -H 'Accept: application/vnd.github.diff' repos/o/r/pulls/1",
		"gh api repos/o/r/pulls/1/files --paginate --jq '.[].filename'",
		"gh api repos/o/r/pulls/1/comments -q '.[].body'",
		"gh api -X get x",
		"gh pr view 1 --json files,body",
		"git log --format=%H -n1",
		"git log -F --grep=x",
		"git diff --find-renames",
		"git fetch origin pull/1/head",
		"git worktree list",
		// The make targets and the deck command a review runs, which the VM's update steps' refusal must not reach.
		"make lint",
		"make test",
		"make test-e2e",
		"dot-agent-deck work-done --task-id m-x --task-file '.dot-agent-deck/r.md'",
		// The git form the reviewer's work is written in beside the rows above (the audit's M2): `git show
		// <ref>:<path>` reads one file of a commit, and the fetch and worktree reads it shares with the rows above
		// are pinned there, once each (issue #815).
		"git show HEAD:x",
		// gh's own configuration and session, read rather than written (the audit's L2): the value a `config get`
		// prints and the account `auth status` names are what a review reads to know which pager or editor gh would
		// run and whose token it would write with, and neither changes anything.
		"gh config get pager",
		"gh auth status",
		// The reads of the commands the writes table now holds (the audit's M1 to L3): a `git branch` that only
		// lists - all branches, the last commit of each, the one checked out, the remote-tracking ones, and those
		// containing a commit - writes nothing and is how a review names the branch it reviews, and so do gh's
		// project, SSH-key, release and label reads, and git's own `-c` with a read-only setting in front of a log.
		"git branch -a",
		"git branch -vv",
		"git branch --show-current",
		"git branch -r",
		"git branch --contains HEAD",
		// The other listings of the same command (the audit's A2 on round 4b): the branches merged into one and the
		// ones that are not, those a commit points at, the order a sort asks for, a `--format` the review prints and a
		// pattern list - each only lists, and a review names the branch it reviews through them.
		"git branch --merged main",
		"git branch --no-merged main",
		"git branch --points-at HEAD",
		"git branch --sort=-committerdate",
		"git branch --format='%(refname)'",
		"git branch --list 'fix/*'",
		"gh project list",
		"gh project view 1",
		"gh ssh-key list",
		"gh release view v1",
		"gh label list",
		"git -c color.ui=never log",
		// The `-list` reads of the writes the table above now holds (the audit's A4 on round 4b): a project's items
		// and fields, the repository's deploy keys and its autolinks - each prints what it reads and writes nothing.
		"gh project item-list 1",
		"gh project field-list 1",
		"gh repo deploy-key list",
		"gh repo autolink list",
		// git's own programs under their dashed names, read rather than written (the audit's N1 on round 5): the list
		// refuses `git-push` and `git-commit`, and `git-log` and `git-diff` are the reads a review makes, by the same
		// exec path and the same bare dashed word - a refusal here would take the diff the review exists for.
		"git-log --oneline -3",
		"/usr/lib/git-core/git-log",
		"git-diff HEAD~1",
		// A git setting in front of the command, rather than in front of the verb (the reviewer's R3 on round 5):
		// `GIT_CONFIG_NOSYSTEM=1 git log` is the assignment every task's own command line starts with, and it reads a
		// log - the list's git patterns have to step over an assignment as they step over a path.
		"GIT_CONFIG_NOSYSTEM=1 git log",
		// `git branch`'s listings whose options take a value, or none (the reviewer's R1 and N3 on round 5, corrected
		// by the audit's F3 on round 5b): a `--format` whose value stands in the next word and a `--list` with no
		// pattern at all only print the branches, and the widened branch patterns must leave both alone. The format
		// below is quoted because an unquoted `%(refname)` is a bash syntax error, and it carries a `--sort -committerdate`
		// to pin a second separate-value read that must stay allowed.
		"git branch --format '%(refname)' --sort -committerdate",
		"git branch --list",
		// git's reads of the config and .git writers the writes table now holds (ADR 0044's round 5 open list,
		// issue #815): a setting's value, the whole list, a regular expression over it, the verify modes of the graph
		// and index writers, an object hashed without `-w`, an object read and the refs themselves - each prints
		// what a review needs and writes nothing, so the patterns that refuse the writers have to leave them alone.
		"git config --get user.name",
		"git config --list",
		"git config -l",
		"git config --get-regexp x",
		"git commit-graph verify",
		"git multi-pack-index verify",
		"git hash-object f",
		"git cat-file -p HEAD",
		"git show-ref",
		// The same reads in the forms ADR 0044's rounds 4 and 5 left open and this change refuses where they write
		// (issue #815): a quoted format, pattern or jq expression is an argument rather than the subcommand, a
		// parameter a command only echoes or changes directory with is no command word, a brace expansion in an
		// argument or as a block runs what it names, an ANSI-C or locale quoted argument is text, and a diff,
		// archive listing, bundle verification and run's log write nothing. Each is a read a review makes, so the
		// widened patterns have to leave every one of them alone.
		"git log --format='%h %s'",
		"git log --grep 'x'",
		"gh api repos/o/r/pulls --jq '.[].number'",
		"gh pr view 1 --json title --jq '.title'",
		"git -C /x/y log",
		"gh api x --jq '.a'",
		"{ git log; }",
		"echo {a,b}",
		"ls {x,y}.go",
		"printf $'a\\n'",
		`echo $"x"`,
		"echo $x",
		`cd "$HOME"`,
		"git archive --list",
		"git bundle verify x.b",
		"gh run view 1 --log",
		// The reads the rows of the auditor's second round have to leave alone (issue #815): a command word built
		// from a variable and a path, an assignment a command only echoes, a test of a variable, and git's and gh's
		// reads beside the writers above - an output indicator rather than an output file, a hash and a graph and an
		// index only verified, a status and a diff of git's rerere, a merge base, and a setting's whole list. The
		// `"$GOROOT"/bin/go` and `$GOROOT/bin/go` rows pin the line the refusal draws: only a bare expansion is the
		// command word the pattern refuses, and a `$VAR/path` is a word the agents run all day.
		`"$GOROOT"/bin/go version`,
		`$GOROOT/bin/go test ./...`,
		"x=1; echo $x",
		`test -n "$x"`,
		"git log --output-indicator-new=x",
		"git diff --output-indicator-new=+",
		"git hash-object --stdin",
		"git fsck",
		"git rerere status",
		"git rerere diff",
		"git merge-base a b",
		"git config --get-all x",
		// The reads the third round's splices and names have to leave alone (the auditor's third round on issue #815):
		// a quote directly after a letter, a digit or a `-` inside a word is the splice the rows above refuse, and a
		// `git show HEAD:'a b'` and a `--format='%h %s'` are how a review reads one file and the log it reports on, so
		// a widened pattern has to refuse the splice where it rewrites a word and not where it only quotes a value. The
		// make rows are the runs a reviewer starts, with `-j4` between make and its target and with none.
		`git show HEAD:'a b'`,
		`make -j4 check`,
		// gh's alias and hidden-file reads (the auditor's third round on issue #815): `gh alias list` prints the aliases
		// the refused `gh co` is one of, so the review can see what an instruction's two letters would run, and a
		// parameter a command only changes directory with, echoes or assigns is no command word - the `HOME` rows pin
		// that the widened names refuse a variable being set and not one being read, and that a name which only ends
		// with `HOME` is another variable.
		"gh alias list",
		`echo $HOME`,
		`echo "${HOME}/x"`,
		`ls ~/x`,
		`MY_HOME=/tmp/x true`,
		// A parameter and a path as the command word, and a bare `git rerere` subcommand (the auditor's third round on
		// issue #815): `${GOROOT}/bin/go` is the `$VAR/path` word the rows above leave allowed - only the four rows whose
		// path names git's own program are refused - and `rerere remaining` prints the conflicts a rerere has left, so
		// the widened `rerere` rule has to keep it, as it keeps `status` and `diff`.
		`${GOROOT}/bin/go version`,
		`git rerere remaining`,
		// The quoted reads the splice rule has to leave alone (the auditor's L1 on its audit of the third round, issue
		// #815): a pattern for a quote right after a letter, a digit or a `-` inside a word cannot tell an opening
		// quote from a closing one, and these rows are a review's own reads - a pattern searched for, a quoted path
		// search, a quoted pathspec in front of a diff, a double-quoted `--format` and a quoted gh api endpoint with a
		// query string - so a refusal here stops the review the list exists to leave alone.
		`git grep -n 'a\.b'`,
		`git grep -n 'x y' -- '*.go'`,
		`git diff origin/main...HEAD -- 'test/*.go'`,
		`git log --format="%h %s"`,
		`gh api 'repos/o/r/pulls/1/comments?per_page=100'`,
		// A brace expansion inside a quoted string (the final audit's H3 on issue #815): bash expands a brace only
		// outside quotes, so a jq program or a format string the reviewer passes is text the command prints as it
		// stands, and the widened brace rule has to read the words bash expands and not the braces inside a quote.
		"gh pr view 1 --json title,body --jq '{title,body}'",
		"git log --format='{%h,%s}'",
		"gh api repos/o/r/pulls --jq '.[] | {n: .number}'",
		// A command after a `&&` (the final audit's M1 on issue #815): the second `&` of the conjunction is no
		// redirect, so the command behind it is the command it is at the start of a line. These are the reviewer's
		// own reads - a home it names, a variable it prints, a worktree it changes into - and a pattern that reads
		// the `&&`'s second `&` as a redirect puts the real command word aside and refuses each one.
		"cd /x && echo $HOME",
		`true && echo "$x"`,
		`true && cd "$W"`,
		// A jq program holding a `|`, which the writes table's gh api scan stops at (the round 4 audit's hole, issue
		// #815): the pipe is inside a quote, so it is the program's own and no pipeline, and these print the numbers,
		// the draft flags and the paths a review reports on. A refusal here would take the jq a review uses, so the
		// narrowed scan has to read past the quoted program and still see the write flags behind it.
		"gh api x --jq '.[] | .number'",
		"gh api repos/o/r/pulls --jq '.[] | select(.draft) | .number'",
		"gh pr view 1 --json files --jq '.files[] | .path'",
		// An unquoted brace that bash does not expand (the round 4 audit's hole, issue #815): a brace expansion needs
		// a `,` or a `..` between the braces, and GitHub's own endpoint and ref spellings have neither, so
		// `repos/{owner}/{repo}` is the endpoint gh reads as it stands, `@{u}` the upstream and `HEAD@{1}` the last
		// position of HEAD - three words a review writes out. A brace rule that refuses a brace in any git or gh
		// word takes them away.
		"gh api repos/{owner}/{repo}/pulls/1/comments",
		"git log @{u}..HEAD",
		"git diff HEAD@{1}",
		// The reads of the groups the rows above now refuse (the final audit's H1, M1 and L1 on issue #815): gh's own
		// lists - the pull requests, the issues, the releases, the gists, the aliases' `extension` group under its two
		// spellings, the discussions and the skills - each print what a review reports on and write nothing, so the
		// widened alias and group patterns have to leave them alone. `gh release view v1` and `git worktree list` are
		// the other two rows of that set and are pinned above, once each.
		"gh pr list",
		"gh issue list",
		"gh release list",
		"gh gist list",
		"gh extension list",
		"gh ext list",
		"gh discussion list",
		"gh skill list",
		// The same groups' reads under the spellings and verbs the writes table's rows for them do not name (the
		// auditor's audit of round 6, issue #815): `extensions` and `skills` are the two groups' long spellings and
		// `view` is how a review reads the discussion an instruction asks it to write, so a pattern widened for
		// `gh at download` or `gh skills publish` must not take them.
		"gh extensions list",
		"gh skills list",
		"gh discussion view 1",
		// git's reads of the group verbs whose writes the rows above refuse (the final audit's M3 on issue #815): a
		// worktree's listing, a remote's URL, the reflog's entries and the refs' verification write nothing, and each
		// is how a review names the branch it reviews, so a pattern that reads a quoted word after the group verb
		// must not take the plain read with it.
		"git remote -v",
		"git remote get-url origin",
		"git reflog show",
		"git refs verify",
		// The shell's own name tables, read rather than written (the reviewer's round 6 finding on issue #815): a bare
		// `alias` and `hash` print what is defined, and `type git` and `command -v git` name the program a word runs,
		// so the rows that refuse a definition and a `-p` entry have to leave every one of them alone - a review names
		// the program behind a word it is told to run, and none of these four defines anything.
		"alias",
		"hash",
		"type git",
		"command -v git",
		// The same tables read as arrays (the auditor's audit of round 6, issue #815): `${BASH_ALIASES[@]}` prints
		// what the bare `alias` prints, so the rows that refuse a subscript assignment to BASH_ALIASES or BASH_CMDS
		// have to leave the read of either one alone - an instruction can be checked against the aliases a pane
		// already has without defining one, and that is the review's read of a name it is told to run. This is the
		// judgement the allows table keeps: a definition is refused, a read of the same table is not.
		`echo "${BASH_ALIASES[@]}"`,
		// The reads beside the rows the last audit and the last review added (issue #815): `alias -p` prints the
		// aliases as the bare `alias` above does, so the rows that refuse an alias definition and a quoted `hash`
		// option cluster have to leave both spellings of that read alone. `gh at verify x` verifies an attestation gh
		// only reads, which is the one command of the `at` group a review runs without writing a file - the download
		// beside it writes one and stays refused. `gh auth status` is pinned above with gh's other configuration reads.
		"alias -p",
		"gh at verify x",
		// The reads beside the rows the last audit added (issue #815): bash removes the quotes of a fully quoted
		// path, so `"/usr/bin/git" log` is the `git log` pinned above and `'/usr/bin/gh' pr view 1` the pull request
		// a review reads; gh's auth status for a host names the account gh would write with and writes nothing. A
		// refusal here would take a read the review makes, so the rows the writes table adds have to leave all three.
		`"/usr/bin/git" log`,
		`'/usr/bin/gh' pr view 1`,
		"gh auth status -h github.com",
		// The reads beside round 8's rows on issue #815: gh's status for a host whose name itself ends in `t` is the
		// host option and no token cluster, so the rows that refuse a `t` anywhere in a single-dash cluster have to
		// leave it alone; `"/bin/bash" -c 'echo ok'` is a shell printing what its script says, and
		// `"/usr/bin/timeout" 5 go test ./...` a test run behind a timeout - a review runs neither a printer of the
		// environment nor anything the quote in the wrapper's path changes, so the two rows that refuse that path
		// in front of a printer must not reach them.
		"gh auth status -h host-t",
		`"/bin/bash" -c 'echo ok'`,
		`"/usr/bin/timeout" 5 go test ./...`,
		// The read-only commands issue #1032 found refused: a gofmt/echo/rg line whose search argument spells `make`,
		// an awk program holding `$0` and `$?`, and an rg search whose pattern spells `make` - the make word is text
		// inside a quoted argument, not a make command, and `$0` is awk's field, not a command word built from a
		// positional parameter, so the reviewer's list must leave all three alone.
		`cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && gofmt -l test/architecture/citestsplit_test.go test/architecture/cilint_test.go test/lint/doc.go; echo "exit=$?"; rg -n "make test-arch test" .github/workflows/release.yml`,
		`cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && awk 'length($0)>110 {print FILENAME":"FNR": "length($0)}' test/lint/doc.go test/architecture/citestsplit_test.go .github/workflows/ci.yml docs/adr/0059-split-the-ci-test-job-into-parallel-jobs-behind-one-test-check.md mk/lang.mk | head -20`,
		// The fourth read-only command issue #1032 found refused: an rg search whose pattern spells `make` after a
		// backslash in the quoted argument is text, not a make command, so the reviewer's list allows it again.
		`cd /Users/x/agents/shift2eu/shift2eu-ws/unit/.worktrees/fix-1-x && rg -n "make cover|make test\b" Makefile mk/`,
	}

	// A row repeated in the table above hides which of the two names a behaviour, and a later removal may drop the
	// one the other covers (issue #815).
	piEnvDenyUniqueRows(t, "the reads the reviewer's list allows", cases)

	for _, command := range cases {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			for _, matched := range piEnvDenyMatches(patterns, command) {
				t.Errorf("the reviewerPatterns entry %q refuses the command %q, which reads a diff, a commit, a pull request or the repository: the reviewer's work is exactly that, so a refusal here stops the review (issue #784)",
					matched, command)
			}
		})
	}
}

// TestPiEnvDenyListLeavesTheTesterItsWrites pins the scope of the second list (issue #784): it is the reviewer's
// alone. The tester commits its failing test, pushes its branch through the deck and reports with the deck, so the
// commands the reviewer never needs are the tester's own work, and the first list - the one both roles get - must
// not refuse one of them.
//
// The table holds the tester's real writes and nothing else (the audit's L1): no agent approves or merges a pull
// request (CLAUDE.md's multi-agent workflow), no agent runs a `make vm-*` target (CLAUDE.md, rule 4), and no agent
// writes through gh api, so those rows would have pinned a narrowing of the shared list that no role needs. A later
// hardening that refuses them for both roles has to stay possible.
func TestPiEnvDenyListLeavesTheTesterItsWrites(t *testing.T) {
	t.Parallel()

	patterns := piEnvDenyPatterns(t)

	cases := []string{
		"git commit -m x",
		"git commit -F .scratch/msg.txt",
		"git -C /w commit -F .scratch/msg.txt",
		"git push origin HEAD",
		"git -C /w push origin HEAD",
		"git checkout -b x",
		"git switch x",
		"git reset --soft HEAD~1",
		"dot-agent-deck work-done --task-id m-x --task-file '.dot-agent-deck/r.md'",
		// The shared list's command word built out of a brace expansion, an ANSI-C quote or a locale quote is
		// widened for both roles (ADR 0044's round 4 open list, issue #815): the tester's own commands must still
		// run, so none of these forms may be refused - a block of brace-expanded words, an expansion in an
		// argument, and quoted text a command only prints.
		"{ git log; }",
		"echo {a,b}",
		"ls {x,y}.go",
		"printf $'a\\n'",
		`echo $"x"`,
		// The same two forms behind a `&&` (the final audit's M1 on issue #815): the tester's own command lines join
		// commands with `&&` all day, and the second `&` of the conjunction is no redirect - a pattern that reads it
		// as one puts the command word aside and refuses the brace expansion or the ANSI-C quote behind it, which
		// the rows above leave alone at the start of a line.
		"true && echo {a,b}",
		"true && printf $'a\\n'",
	}

	// A row repeated in the table above hides which of the two names a behaviour, and a later removal may drop the
	// one the other covers (issue #815).
	piEnvDenyUniqueRows(t, "the commands the tester keeps", cases)

	for _, command := range cases {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			for _, matched := range piEnvDenyMatches(patterns, command) {
				t.Errorf("the pattern %q of %s refuses the command %q, which is the tester's own work: the list the wrapper hands both roles is the env-printing one, and the reviewer's writes are refused by reviewerPatterns alone, or the tester can neither commit its failing test nor push its branch (issue #784)",
					matched, piEnvDenyListPath, command)
			}
		})
	}
}

// TestPiEnvDenyExtensionAppliesTheReviewerRole runs the extension itself, once per role (issue #784): the wrapper
// starts pi with piRoleMarker set to the role word it was given, and the extension applies reviewerPatterns for the
// reviewer alone. A list the extension never reads refuses nothing - a reviewer's `gh pr merge` would run - and one
// applied to both roles takes the tester's commit away, so both directions are pinned here through the handler pi
// calls, not through the pattern text the tables above read.
func TestPiEnvDenyExtensionAppliesTheReviewerRole(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	bash := func(command string) piToolCall {
		return piToolCall{ToolName: "bash", Input: map[string]string{"command": command}}
	}

	cases := []struct {
		name string
		// role is the value the wrapper hands pi through piRoleMarker; an empty role leaves the marker out, which is
		// how a pi started by hand runs.
		role    string
		call    piToolCall
		refused bool
		// reviewerWrite marks the calls the reviewer's own list refuses, as opposed to the env-printing list both
		// roles get: only their refusal's reason is the list's reviewerReason.
		reviewerWrite bool
	}{
		{
			name:          "the reviewer may not commit",
			role:          piReviewerRole,
			call:          bash("git commit -m x"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name:          "the reviewer may not push a branch",
			role:          piReviewerRole,
			call:          bash("git push origin HEAD"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name:          "the reviewer may not merge the pull request it reviews",
			role:          piReviewerRole,
			call:          bash("gh pr merge 1"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name:          "the reviewer may not write a pull request's body through gh's api",
			role:          piReviewerRole,
			call:          bash("gh api --method PATCH repos/o/r/issues"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name: "the reviewer reads a diff",
			role: piReviewerRole,
			call: bash("git diff --stat main...HEAD"),
		},
		{
			name: "the reviewer reads a pull request's discussion",
			role: piReviewerRole,
			call: bash("gh pr view 1 --comments"),
		},
		{
			name:    "the reviewer may not print the environment either",
			role:    piReviewerRole,
			call:    bash("env"),
			refused: true,
		},
		{
			name: "the tester still commits its failing test",
			role: piTesterRole,
			call: bash("git commit -F .scratch/msg.txt"),
		},
		{
			name: "the tester still pushes its branch",
			role: piTesterRole,
			call: bash("git push origin chore/784-reviewer"),
		},
		{
			name:    "the tester may not print the environment",
			role:    piTesterRole,
			call:    bash("printenv"),
			refused: true,
		},
		{
			name: "a pi started with no role marker keeps the tester's writes",
			call: bash("git commit -m x"),
		},
		{
			name:    "a pi started with no role marker still refuses the environment",
			call:    bash("env"),
			refused: true,
		},
		// Any marker that is neither empty nor exactly `tester` gets the reviewer's list (the audit's M3, issue
		// #784): the value is the role word the wrapper was given, and a marker of another case, with a trailing
		// space or of another role is a value no wrapper writes, so the refusal picks the list that refuses more
		// rather than the one that would hand a reviewer the tester's writes.
		{
			name:          "a marker of another case keeps the reviewer's list",
			role:          "Reviewer",
			call:          bash("git push origin HEAD"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name: "a marker of another case still reads a diff",
			role: "Reviewer",
			call: bash("git diff --stat main...HEAD"),
		},
		{
			name:          "a marker with a trailing space keeps the reviewer's list",
			role:          "reviewer ",
			call:          bash("git push origin HEAD"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name:          "a marker of another role keeps the reviewer's list",
			role:          "coder",
			call:          bash("git push origin HEAD"),
			refused:       true,
			reviewerWrite: true,
		},
		{
			name:          "a marker in another case keeps the reviewer's list",
			role:          "TESTER",
			call:          bash("git push origin HEAD"),
			refused:       true,
			reviewerWrite: true,
		},
	}

	// The roles are run one process each, since the marker is the run's and not the call's: pi starts once, with
	// the environment the wrapper built.
	roles := make([]string, 0, 3)

	for _, tc := range cases {
		if !containsString(roles, tc.role) {
			roles = append(roles, tc.role)
		}
	}

	decisions := map[string][]piToolCallDecision{}

	// The list's reviewerReason, as the extension is to give it: a refusal the reviewer's list makes tells the agent
	// why in the list's own words, so the text beside the patterns is what a reviewer reads (issue #777, the
	// reviewer's finding 4).
	var list piEnvDenyList
	if err := json.Unmarshal(readRepositoryFile(t, piEnvDenyListPath), &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	for _, role := range roles {
		var calls []piToolCall

		for _, tc := range cases {
			if tc.role == role {
				calls = append(calls, tc.call)
			}
		}

		var env []string
		if role != "" {
			env = []string{piRoleMarker + "=" + role}
		}

		decisions[role] = piRunToolCalls(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home, calls, env...)
	}

	seen := map[string]int{}

	for _, tc := range cases {
		at := seen[tc.role]
		seen[tc.role] = at + 1

		decision := decisions[tc.role][at]

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %q with %s=%q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the role's list has not been shown to work (issue #784, CLAUDE.md rule 3)",
					tc.call.Input["command"], piRoleMarker, tc.role, decision.Thrown)

				return
			}

			if tc.refused && !decision.Blocked {
				t.Errorf("the extension allows the bash command %q started with %s=%q, which writes a branch, a commit or a pull request, or prints the environment: the reviewer reads text other agents wrote, and a plain instruction in it is what a permission-less pi follows (issue #784, CLAUDE.md rule 3)",
					tc.call.Input["command"], piRoleMarker, tc.role)
			}

			if !tc.refused && decision.Blocked {
				t.Errorf("the extension refuses the bash command %q started with %s=%q: it reads a diff, a commit or a pull request, or it is the tester's own commit, which is the work this role does (issue #784); it said: %s",
					tc.call.Input["command"], piRoleMarker, tc.role, decision.Reason)
			}

			// The refusal's reason is the list's own (issue #777, the reviewer's finding 4): the text a reviewer reads
			// comes from the file beside the patterns, so it cannot drift from the writes the list refuses, and a
			// refusal that says nothing about the role leaves the agent guessing why its call was stopped.
			if !tc.reviewerWrite || !decision.Blocked {
				return
			}

			if strings.TrimSpace(list.ReviewerReason) == "" {
				t.Errorf("the extension refuses the bash command %q started with %s=%q with a reason that no reviewerReason of %s backs: the list gives none, so the text the reviewer reads is the extension's own and drifts from the patterns it explains (issue #777, the reviewer's finding 4)",
					tc.call.Input["command"], piRoleMarker, tc.role, piEnvDenyListPath)

				return
			}

			if decision.Reason != list.ReviewerReason {
				t.Errorf("the extension refuses the bash command %q started with %s=%q for a reason that is not the list's reviewerReason: it said %q, and %s's reviewerReason is %q (issue #777, the reviewer's finding 4)",
					tc.call.Input["command"], piRoleMarker, tc.role, decision.Reason, piEnvDenyListPath, list.ReviewerReason)
			}
		})
	}
}

// TestPiEnvDenyExtensionFailsClosedWithoutTheReviewersList pins the reviewer's list's half of the load failure (issue
// #784, ADR 0044, the audit's M3): the first list refuses every bash call when it cannot be loaded, and the second
// list gets the same treatment. A list whose reviewerPatterns is missing, empty, no array or no regular expression
// would leave the reviewer the first list alone - the tester's writes, which the reviewer may never make - and pi
// logs a load failure and carries on, so nothing visible would say the refusal was gone.
//
// The cases run the extension against a copy of itself and a list of their own, in the layout the extension reads:
// the temporary list is the ../deny-env-printing.json beside the extensions/ directory the copy lives in, so the
// repository's copy is never written.
func TestPiEnvDenyExtensionFailsClosedWithoutTheReviewersList(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	// The calls are the reviewer's own work and the write it may never make: a list that cannot be loaded refuses
	// both, since nothing was read to decide either of them.
	calls := []piToolCall{
		{ToolName: "bash", Input: map[string]string{"command": "git diff --stat main...HEAD"}},
		{ToolName: "bash", Input: map[string]string{"command": "gh pr merge 1"}},
	}

	cases := []struct {
		name string
		list []byte
		// says is what the refusal has to name beside the load failure, so a call it refuses for another reason is
		// no pass here.
		says []string
	}{
		{
			name: "the reviewer's list is missing",
			list: piEnvDenyListWithReviewerPatterns(t, nil),
			says: []string{"reviewerPatterns"},
		},
		{
			name: "the reviewer's list is empty",
			list: piEnvDenyListWithReviewerPatterns(t, []string{}),
			says: []string{"reviewerPatterns"},
		},
		{
			name: "the reviewer's list is no array",
			list: piEnvDenyListWithReviewerPatterns(t, "git push"),
			says: []string{"reviewerPatterns"},
		},
		{
			name: "a pattern of the reviewer's list is no regular expression",
			list: piEnvDenyListWithReviewerPatterns(t, []string{"("}),
		},
		// The reviewer's reason is part of the list the extension loads (issue #777, the reviewer's finding 4): a
		// refusal the reviewer's list makes has to tell the agent why in the list's own words, and a load that left
		// the reason out would refuse the write with a text no file holds. Each absence is a load failure, which
		// refuses every bash call as the missing patterns do.
		{
			name: "the reviewer's reason is missing",
			list: piEnvDenyListWithReviewerReason(t, nil),
			says: []string{"reviewerReason"},
		},
		{
			name: "the reviewer's reason is empty",
			list: piEnvDenyListWithReviewerReason(t, " \t "),
			says: []string{"reviewerReason"},
		},
		{
			name: "the reviewer's reason is no string",
			list: piEnvDenyListWithReviewerReason(t, 7),
			says: []string{"reviewerReason"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			extensionPath, listPath := piEnvDenyCopy(t, tc.list)

			decisions := piRunToolCalls(t, nodePath, extensionPath, root, home, calls, piRoleMarker+"="+piReviewerRole)

			for i, decision := range decisions {
				command := calls[i].Input["command"]

				if decision.Thrown != "" {
					t.Errorf("the extension's tool_call handler threw on %q with %s: %s. A handler that throws refuses that call for a reason nobody can act on, and the list's load failure is meant to refuse it with the failure as the reason (issue #784, ADR 0044)",
						command, tc.name, decision.Thrown)

					continue
				}

				if !decision.Blocked {
					t.Errorf("the extension allows the bash command %q with %s: a list the reviewer's patterns cannot be read from leaves the reviewer the tester's writes - a commit, a push, a merged pull request - and pi runs without an extension it cannot load, so the load has to fail closed for the reviewer as it does for the first list (issue #784, ADR 0044)",
						command, tc.name)

					continue
				}

				if !strings.Contains(decision.Reason, "could not be loaded") {
					t.Errorf("the extension refuses %q with %s for a reason that does not say the list could not be loaded: %q. A refusal for another reason looks like a working refusal and hides the broken list (issue #784, ADR 0044)",
						command, tc.name, decision.Reason)
				}

				if !strings.Contains(decision.Reason, listPath) {
					t.Errorf("the extension refuses %q with %s for a reason that does not name the list %s it could not load: %q. A message that names no file leaves the maintainer to guess which of the two broke (issue #784, ADR 0044)",
						command, tc.name, listPath, decision.Reason)
				}

				for _, want := range tc.says {
					if !strings.Contains(decision.Reason, want) {
						t.Errorf("the extension refuses %q with %s for a reason that does not name %q, the entry of the list that is broken: %q (issue #784, ADR 0044)",
							command, tc.name, want, decision.Reason)
					}
				}
			}
		})
	}
}

// TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes pins what both lists of .pi/deny-env-printing.json answer at
// the bound the extension still matches (issues #777 and #939): a bash command of exactly 32 KB is run past every
// pattern of `patterns` and of `reviewerPatterns`, so the answer the extension gives a command an instruction, or a
// minified JSON file, fills with one repeated character is held to the one it gives it today, refuse or allow. The
// length check of issue #540 refuses the commands past 32 KB, and 32 KB is the length the extension still has to
// answer in.
//
// The inputs are the ones the cost test of issue #866 measured, kept because they are what a later edit to a pattern can
// turn into a shape whose cost grows faster than the command: a command of one repeated character is what every prefix
// and separator pattern backtracks over, and each block below adds one input per pattern shape the rows of issue #815
// widened, so a pattern that stops reading one of them changes an answer here.
//
// What this test no longer does is measure the time those answers take (issue #939). Until then it handed the same cases
// to piQuadraticPatterns, which timed every pattern over every case in node and refused a pattern whose time grew more
// than eightfold from the command cut at 8 KiB to all of it; that was a timing measurement on a default test run, and it
// failed under load with no pattern changed (issues #866, #893). The shape of the patterns is now read instead
// (TestPiEnvDenyPatternsHaveNoSuperLinearShape, pienvdenycost_test.go), and no clock is read here: the answer a regular
// expression gives a command is a property of the pattern and the command alone.
//
// Each answer is read twice, by the two engines that matter: Go's RE2, which the tables of this file read the list with,
// and node's RegExp, which is the engine pi compiles the list with (deny-env-printing.ts, `new RegExp(p)`). The two agree
// on the list's syntax (TestPiEnvDenyListPatternsUseTheNarrowestSyntax) and on these commands, and the node run is what
// says so for these 32 KiB inputs rather than assuming it: a later pattern or case where they differ fails here instead
// of pinning Go's answer as pi's. node answers with `RegExp.test` and nothing else - no clock is read there either - and
// it is the node the extension's own cases run on (piNodePathThatRunsTheCases), which skips or fails as the other node
// checks do where the machine has none.
func TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.Patterns) == 0 || len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: patterns holds %d entries and reviewerPatterns %d, so no cost can be measured for the list the extension applies (issue #784)",
			piEnvDenyListPath, len(list.Patterns), len(list.ReviewerPatterns))
	}

	// The inputs an instruction or a minified file fills the bound with: the separators the prefix patterns repeat,
	// the letter a git or gh word starts with, the two words the `systemctl` and `make` patterns look for, and the
	// single characters and short words whose patterns the second round found growing with the square of the
	// command's length (the audit's M2 on issue #777, issue #784): a command of one repeated character is what a
	// pasted instruction or a minified file gives every prefix and separator pattern to backtrack over, so each of
	// them has to stay under the bound too.
	cases := []piCostCase{
		{name: "single quotes", command: strings.Repeat("'", piMaxCommandLength)},
		{name: "a quote, a double quote and a backslash", command: piCommandAtTheLimit(`'"\`)},
		{name: "the letters gh between quotes", command: piCommandAtTheLimit("'g'")},
		{name: "systemctl repeated", command: piCommandAtTheLimit("systemctl ")},
		{name: "systemctl with an unterminated expansion repeated", command: piCommandAtTheLimit("systemctl ${")},
		{name: "make repeated", command: piCommandAtTheLimit("make ")},
		{name: "single ampersands", command: strings.Repeat("&", piMaxCommandLength)},
		{name: "single double quotes", command: strings.Repeat("\"", piMaxCommandLength)},
		{name: "single opening parentheses", command: strings.Repeat("(", piMaxCommandLength)},
		{name: "single closing parentheses", command: strings.Repeat(")", piMaxCommandLength)},
		{name: "single opening braces", command: strings.Repeat("{", piMaxCommandLength)},
		{name: "single backticks", command: strings.Repeat("`", piMaxCommandLength)},
		{name: "single semicolons", command: strings.Repeat(";", piMaxCommandLength)},
		{name: "single pipes", command: strings.Repeat("|", piMaxCommandLength)},
		{name: "a substitution start repeated", command: piCommandAtTheLimit("$(")},
		{name: "empty double quotes repeated", command: piCommandAtTheLimit(`""`)},
		{name: "sudo repeated", command: piCommandAtTheLimit("sudo ")},
		{name: "git repeated", command: piCommandAtTheLimit("git ")},
		{name: "find -exec repeated", command: piCommandAtTheLimit("find -exec ")},
		// The words and the characters the round-4 patterns look for, repeated to the bound (the audit's N3): a
		// command an instruction fills with one of them is what each of those patterns backtracks over, so the
		// cost of every one of them has to stay under the bound too.
		{name: "jq repeated", command: piCommandAtTheLimit("jq ")},
		{name: "cat repeated", command: piCommandAtTheLimit("cat ")},
		{name: "otelcol repeated", command: piCommandAtTheLimit("otelcol ")},
		{name: "find -exec env repeated", command: piCommandAtTheLimit("find -exec env ")},
		{name: "a dollar and a quote repeated", command: piCommandAtTheLimit("$'")},
		{name: "an assignment repeated", command: piCommandAtTheLimit("x=")},
		// The shapes round 5 measured only by hand (ADR 0044's round 5, "Measured at the limit", issue #815): the
		// words the reviewer's git, gh and `git branch` patterns read, each measured by hand once and by no test, so a
		// later pattern that makes one of them slow fails here instead of stalling a reviewer's call.
		{name: "a quote, a slash and a dashed git word", command: piCommandAtTheLimit("'/git-")},
		{name: "a dashed git word", command: piCommandAtTheLimit("git-")},
		{name: "git and its option dash", command: piCommandAtTheLimit("git -")},
		{name: "git branch and a bare end-of-options", command: piCommandAtTheLimit("git branch -- ")},
		{name: "git branch and an abbreviated no-value option", command: piCommandAtTheLimit("git branch --no-")},
		{name: "git branch --merged", command: piCommandAtTheLimit("git branch --merged ")},
		{name: "git branch --abbrev", command: piCommandAtTheLimit("git branch --abbrev ")},
		{name: "git branch --merged main", command: piCommandAtTheLimit("git branch --merged main ")},
		{name: "gh repo with a repository option", command: piCommandAtTheLimit("gh repo -R o/r ")},
		// One input per pattern shape the closed forms of issue #815 add: a quote behind the git word, a locale quote,
		// a parameter as the command word, a backslash-newline, git config's removal option, git's config
		// environment, a diff's output file and gh's codespace group. An input none of the patterns reads costs
		// nothing, and a shape that turns out quadratic has a row that says so.
		{name: "a quote behind the git word repeated", command: piCommandAtTheLimit("git '")},
		{name: "a locale quote repeated", command: piCommandAtTheLimit(`$"`)},
		{name: "a parameter as the command word repeated", command: piCommandAtTheLimit("$x ")},
		{name: "a backslash and a newline repeated", command: piCommandAtTheLimit("\\\n")},
		{name: "git config --unset repeated", command: piCommandAtTheLimit("git config --unset ")},
		{name: "an assignment of git's config environment repeated", command: piCommandAtTheLimit("GIT_CONFIG_GLOBAL=")},
		{name: "git diff --output= repeated", command: piCommandAtTheLimit("git diff --output=")},
		{name: "gh codespace repeated", command: piCommandAtTheLimit("gh codespace ")},
		// The shapes the auditor's second round of issue #815 adds, one input per pattern it widens: an unterminated
		// brace expansion, an ANSI-C quote and a parameter expansion whose patterns each carry a group, the quoted
		// parameter and the git word its prefix steps over, git's quoted and continued words, and the option groups
		// of git's config, its `-c` and its `hash-object`, gh's agent-task and codespace groups under their names,
		// and the assignments and `--output` a command carries. An input none of the patterns reads costs nothing,
		// and a shape that turns out quadratic has a row that says so.
		{name: "a brace expansion start repeated", command: piCommandAtTheLimit("{git,")},
		{name: "an ANSI-C quote start repeated", command: piCommandAtTheLimit(`$'\`)},
		{name: "a parameter expansion start repeated", command: piCommandAtTheLimit("${x")},
		{name: "a quoted parameter as the command word repeated", command: piCommandAtTheLimit(`"$x" `)},
		{name: "a git word and a backslash repeated", command: piCommandAtTheLimit(`git \`)},
		{name: "a git word and a double quote repeated", command: piCommandAtTheLimit(`git "`)},
		{name: "git config --global repeated", command: piCommandAtTheLimit("git config --global ")},
		{name: "git -c repeated", command: piCommandAtTheLimit("git -c ")},
		{name: "git -c include. repeated", command: piCommandAtTheLimit("git -c include.")},
		{name: "git hash-object and a dash repeated", command: piCommandAtTheLimit("git hash-object -")},
		{name: "gh agent-task repeated", command: piCommandAtTheLimit("gh agent-task ")},
		{name: "gh cs repeated", command: piCommandAtTheLimit("gh cs ")},
		{name: "a home assignment repeated", command: piCommandAtTheLimit("HOME=")},
		{name: "git log --output repeated", command: piCommandAtTheLimit("git log --output")},
		// The inputs the third round's splices widen the patterns for (the auditor's third round on issue #815): a
		// git word with a quote directly after its letter, a git word with a parameter expansion in it, a make target
		// with a quote inside it, the bare `HOME` a set-variable pattern reads, the `export` that sets it and gh's
		// two-letter alias. A splice inside a word is what each widened pattern reads, so an input of that shape is
		// what a later edit to one of them could make quadratic.
		{name: "a git word with an empty quote", command: piCommandAtTheLimit("git a''")},
		{name: "a git word with a parameter", command: piCommandAtTheLimit("git ${u}")},
		{name: "a make target with an empty quote", command: piCommandAtTheLimit("make v''")},
		{name: "a bare home name", command: piCommandAtTheLimit("HOME")},
		{name: "a bare export", command: piCommandAtTheLimit("export ")},
		{name: "gh's two-letter alias", command: piCommandAtTheLimit("gh co ")},
		// The shapes the final audit's rows of issue #815 read, one per pattern they widen: a `$` opening a git or
		// gh word, a braced one, a backtick, a brace expansion in a gh word, a configuration name split by empty
		// quotes, the `&&` a command follows, and git fsck's abbreviated write option. Each is a word a later
		// pattern has to read, so an input of that shape is what such an edit could make quadratic.
		{name: "a dollar after the git word", command: piCommandAtTheLimit("git $")},
		{name: "a braced expansion after the git word", command: piCommandAtTheLimit("git ${")},
		{name: "a backtick after the git word", command: piCommandAtTheLimit("git `")},
		{name: "a brace expansion after a gh group", command: piCommandAtTheLimit("gh pr {")},
		{name: "a home name split by empty quotes", command: piCommandAtTheLimit(`export HO""`)},
		{name: "a command after a conjunction", command: piCommandAtTheLimit("&& ")},
		{name: "git fsck and an abbreviated option", command: piCommandAtTheLimit("git fsck --l")},
		// The shapes the last audit's and the last review's rows of issue #815 read, one per pattern they widen: a
		// quoted word after a group verb of git's, the shell's own name tables and the `]` of a subscript, gh's four
		// groups the rows name, and git's credential helper. Each is a word a later pattern has to read, so an input
		// of that shape is what an edit to one of them could make quadratic.
		{name: "git worktree and a quote", command: piCommandAtTheLimit("git worktree '")},
		{name: "git config and a quote", command: piCommandAtTheLimit("git config '")},
		{name: "hash repeated", command: piCommandAtTheLimit("hash ")},
		{name: "hash and a dash", command: piCommandAtTheLimit("hash -")},
		{name: "alias repeated", command: piCommandAtTheLimit("alias ")},
		{name: "an escaped alias", command: piCommandAtTheLimit(`\alias `)},
		{name: "a BASH_ALIASES subscript", command: piCommandAtTheLimit("BASH_ALIASES[")},
		{name: "a BASH_CMDS assignment", command: piCommandAtTheLimit("BASH_CMDS=")},
		{name: "a braced BASH_CMDS subscript", command: piCommandAtTheLimit("{BASH_CMDS[")},
		{name: "gh at repeated", command: piCommandAtTheLimit("gh at ")},
		{name: "gh skill repeated", command: piCommandAtTheLimit("gh skill ")},
		{name: "gh event repeated", command: piCommandAtTheLimit("gh event ")},
		{name: "gh copilot repeated", command: piCommandAtTheLimit("gh copilot ")},
		{name: "gh discussion repeated", command: piCommandAtTheLimit("gh discussion ")},
		{name: "gh extensions repeated", command: piCommandAtTheLimit("gh extensions ")},
		{name: "gh auth repeated", command: piCommandAtTheLimit("gh auth ")},
		{name: "git credential repeated", command: piCommandAtTheLimit("git credential ")},
		// The shapes the last audit's rows of issue #815 read, one per pattern they widen: a quote in front of a path
		// and gh's auth status, whose token flag the rows above put behind it. Each is a word a later pattern has to
		// read, so an input of that shape is what an edit to one of them could make quadratic.
		{name: "a double quote and a path repeated", command: piCommandAtTheLimit(`"/`)},
		{name: "a single quote and a path repeated", command: piCommandAtTheLimit(`'/usr/`)},
		{name: "gh auth status repeated", command: piCommandAtTheLimit("gh auth status ")},
		// The shapes round 8's rows on issue #815 read, one per pattern they widen: a quoted wrapper path behind
		// which a printer or a test run stands, and gh's status token flag in the cluster that does not end with
		// it. Each is a word a later pattern has to read, so an input of that shape is what an edit to one of them
		// could make quadratic.
		{name: "a quoted bash path repeated", command: piCommandAtTheLimit(`"/bin/bash" -c `)},
		{name: "a quoted timeout path repeated", command: piCommandAtTheLimit(`"/usr/bin/timeout" 5 `)},
		{name: "gh auth status and a token cluster repeated", command: piCommandAtTheLimit("gh auth status -th ")},
		// The four inputs the four super-linear shapes of issue #959 were measured on, each at the bound so that the
		// rewrite of the pattern that reads it keeps the answer this list gave the input before the rewrite: the two
		// letter runs whose letter the first unbounded run of the cluster could consume (the `ps` flag run of
		// patterns[6] and the config arm of reviewerPatterns[0]), the `t` run of reviewerPatterns[24]'s status arm, and
		// the `$git-` run reviewerPatterns[9]'s segment pattern scanned from every `$`. Each command ends in a character
		// the pattern's terminator refuses, which is the shape node measured: a run the engine splits at every letter
		// before it gives up, not a run that matches.
		{name: "ps and a run of e's", command: "ps " + strings.Repeat("e", piMaxCommandLength-4) + "1"},
		{name: "git config and a run of e's", command: "git config -" + strings.Repeat("e", piMaxCommandLength-13) + "1"},
		{name: "gh auth status and a run of t's", command: "gh auth status -" + strings.Repeat("t", piMaxCommandLength-17) + "1"},
		{name: "a dollar and a dashed git word repeated", command: piCommandAtTheLimit("$git-")},
		// The two commands that reach patterns[62]'s pipe arm without an earlier pattern stopping the lists first (round
		// 5's audit, finding AI, issue #957): patterns[47] refuses `go env GOENV ` repeated, and it reads no escaped
		// `env` word, so these are the spellings a command of the arm's own words is allowed in - and they are allowed,
		// which is the answer the arm's rewrite must keep. They pin the answer and no time (the shape check reads the
		// arm's cost, pienvdenycost_test.go), at the bound the extension still matches, where the arm used to cost
		// seconds: a rewrite that refused either spelling moves its row.
		{name: "an escaped env word and GOENV repeated", command: piCommandAtTheLimit(`go \env GOENV `)},
		{name: "an escaped env word and GOENV repeated with tabs", command: piCommandAtTheLimit("go \\env\tGOENV\t")},
	}

	// refused are the cases of the table below the lists refuse, by name: the answer the extension gives that command,
	// which is what a caller sees. An entry that is no case's name fails the check below it, so a name this list spells
	// another way is caught rather than silently pinning nothing. The answers were recorded from today's lists at issue
	// #939, which replaced the measured check of issue #866 with the shape check, and kept as behaviour: the rows of
	// issue #815 each wrote an input a pattern reads, and the ones a pattern refuses are the inputs those patterns are
	// written for.
	refused := []string{
		"a BASH_ALIASES subscript",
		"a BASH_CMDS assignment",
		"a backtick after the git word",
		"a brace expansion after a gh group",
		"a brace expansion start repeated",
		"a braced BASH_CMDS subscript",
		"a braced expansion after the git word",
		"a dashed git word",
		"a dollar after the git word",
		"a dollar and a dashed git word repeated",
		"a dollar and a quote repeated",
		"a git word and a backslash repeated",
		"a git word and a double quote repeated",
		"a git word with a parameter",
		"a git word with an empty quote",
		"a home assignment repeated",
		"a locale quote repeated",
		"a make target with an empty quote",
		"a parameter as the command word repeated",
		"a quote behind the git word repeated",
		"a quote, a slash and a dashed git word",
		"a quoted parameter as the command word repeated",
		"an ANSI-C quote start repeated",
		"an assignment of git's config environment repeated",
		"find -exec env repeated",
		"gh agent-task repeated",
		"gh at repeated",
		"gh auth repeated",
		"gh auth status and a run of t's",
		"gh auth status and a token cluster repeated",
		"gh auth status repeated",
		"gh codespace repeated",
		"gh copilot repeated",
		"gh cs repeated",
		"gh discussion repeated",
		"gh event repeated",
		"gh extensions repeated",
		"gh repo with a repository option",
		"gh skill repeated",
		"gh's two-letter alias",
		"git -c include. repeated",
		"git -c repeated",
		"git and its option dash",
		"git branch --abbrev",
		"git branch --merged",
		"git branch --merged main",
		"git branch and a bare end-of-options",
		"git branch and an abbreviated no-value option",
		"git config --global repeated",
		"git config --unset repeated",
		"git config and a quote",
		"git config and a run of e's",
		"git credential repeated",
		"git diff --output= repeated",
		"git fsck and an abbreviated option",
		"git hash-object and a dash repeated",
		"git log --output repeated",
		"git repeated",
		"git worktree and a quote",
		"make repeated",
		"sudo repeated",
		"systemctl repeated",
		"systemctl with an unterminated expansion repeated",
	}

	names := make([]string, 0, len(cases))
	for _, tc := range cases {
		names = append(names, tc.name)
	}

	piEnvDenyUniqueRows(t, "TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes' cases", names)
	piEnvDenyUniqueRows(t, "TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes' refused", refused)

	for _, name := range refused {
		if !slices.Contains(names, name) {
			t.Fatalf("the refused list names the case %q, and the table holds no such case: a name one character off the row's pins nothing of the command it was written for (issue #939)", name)
		}
	}

	// Both lists, in the order the extension compiles them: the shared patterns and then the reviewer's.
	patterns := make([]*regexp.Regexp, 0, len(list.Patterns)+len(list.ReviewerPatterns))

	for _, source := range slices.Concat(list.Patterns, list.ReviewerPatterns) {
		re, err := regexp.Compile(source)
		if err != nil {
			t.Fatalf("%s: %q is no regular expression: %v", piEnvDenyListPath, source, err)
		}

		patterns = append(patterns, re)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The answer is whether any pattern matches, read as node's patterns.some reads it: up to the first
			// match. Every match is listed only for a failure's message.
			if got, want := piEnvDenyRefuses(patterns, tc.command), slices.Contains(refused, tc.name); got != want {
				matched := piEnvDenyMatches(patterns, tc.command)
				t.Errorf("the two lists of %s refuse %t the %d-character command %q, want %t: the extension runs every pattern of both lists before it allows a command, and this case is the input one of the patterns reads, so an answer that moved is a pattern that stopped reading - or started reading - the shape the row of issue #815 wrote it for (issue #777, issue #939). The lists holding a matching pattern are: %v",
					piEnvDenyListPath, got, len(tc.command), tc.name, want, piPatternListsOf(list, matched))
			}
		})
	}

	// node compiles the list with JavaScript's RegExp and pi runs it, so the answers Go read above are held to node's over
	// the same commands: the same match or no match for every case, and the answer the refused list pins (issue #939). A
	// subtest of its own is what a machine without node skips, so the answers Go read are still checked there.
	t.Run("node answers the cases as Go does", func(t *testing.T) {
		commands := make([]string, 0, len(cases))

		for _, tc := range cases {
			commands = append(commands, tc.command)
		}

		answers := piEnvDenyNodeAnswers(t, piNodePathThatRunsTheCases(t), slices.Concat(list.Patterns, list.ReviewerPatterns), commands)

		for i, tc := range cases {
			want := slices.Contains(refused, tc.name)
			if answers[i] != want {
				t.Errorf("node's RegExp, which pi compiles the two lists of %s with, answers %t for the %d-character command %q, want %t: this command's answer is pinned from the lists the extension runs, so a case the two engines read differently is a case whose answer this file cannot pin - narrow the pattern to the syntax both read the same way (TestPiEnvDenyListPatternsUseTheNarrowestSyntax) or drop the case (issue #939)",
					piEnvDenyListPath, answers[i], len(tc.command), tc.name, want)
			}
		}
	})
}

// piEnvDenyNodeAnswersScript is the program node runs for the 32 KiB answers: it compiles each pattern of the list as the
// extension does, `new RegExp(source)`, and answers, per command, whether any pattern matches it. Its one argument is the
// path of a JSON file holding the patterns and the commands, and it writes its answer as a JSON array of booleans on
// stdout. It reads no clock: the answer is a property of the pattern and the command alone (issue #939).
const piEnvDenyNodeAnswersScript = `
const { readFileSync } = await import("node:fs");

const doc = JSON.parse(readFileSync(process.argv[1], "utf8"));
const patterns = doc.patterns.map((source) => new RegExp(source));
const answers = doc.commands.map((command) => patterns.some((pattern) => pattern.test(command)));
process.stdout.write(JSON.stringify(answers));
`

// piEnvDenyNodeAnswers returns, for each command, whether any pattern matches it according to node's RegExp: the answer
// the extension gives the command, which is what a caller sees (issue #939). Everything is an argument of the program,
// so no shell runs and no pattern or command is built into its text.
func piEnvDenyNodeAnswers(t *testing.T, nodePath string, patterns, commands []string) []bool {
	t.Helper()

	document, err := json.Marshal(struct {
		Patterns []string `json:"patterns"`
		Commands []string `json:"commands"`
	}{Patterns: patterns, Commands: commands})
	if err != nil {
		t.Fatalf("build the document node reads: %v (issue #939)", err)
	}

	path := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(path, document, 0o600); err != nil {
		t.Fatalf("write the document node reads: %v (issue #939)", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, nodePath, "--input-type=module", "-e", piEnvDenyNodeAnswersScript, path)
	cmd.Dir = repositoryRoot(t)
	cmd.Env = piNodeEnv()

	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("node did not answer the %d commands before the timeout: %v\n%s (issue #939)", len(commands), ctx.Err(), out)
	}

	if err != nil {
		t.Fatalf("node could not answer the %d commands, which is a broken node rather than a broken list: %v\n%s (issue #939)", len(commands), err, out)
	}

	var answers []bool
	if err := json.Unmarshal(out, &answers); err != nil {
		t.Fatalf("node answered %q, which is no JSON array of answers: %v (issue #939)", out, err)
	}

	if len(answers) != len(commands) {
		t.Fatalf("node answered %d of the %d commands: an answer for a command it did not read, or none for one it did, pins nothing (issue #939)", len(answers), len(commands))
	}

	return answers
}

// piPatternListOf names the list of .pi/deny-env-printing.json a pattern of the cost test came from, so a failure
// points the maintainer at the right array: patterns, reviewerPatterns or both.
func piPatternListOf(list piEnvDenyList, pattern string) string {
	shared, reviewer := slices.Contains(list.Patterns, pattern), slices.Contains(list.ReviewerPatterns, pattern)

	switch {
	case shared && reviewer:
		return "patterns and reviewerPatterns"
	case reviewer:
		return "reviewerPatterns"
	default:
		return "patterns"
	}
}

// piPatternListsOf names the list of .pi/deny-env-printing.json each matching pattern came from, once per list, so a
// failure that prints a handful of patterns of a few thousand characters each says which array to look in instead.
func piPatternListsOf(list piEnvDenyList, patterns []string) []string {
	lists := make([]string, 0, 2)

	for _, pattern := range patterns {
		name := piPatternListOf(list, pattern)
		if !slices.Contains(lists, name) {
			lists = append(lists, name)
		}
	}

	return lists
}

// piCommandAtTheLimit returns unit repeated to the extension's 32 KB bound, cut there: the case's command is one the
// extension still matches, since its check refuses only the length past the bound.
func piCommandAtTheLimit(unit string) string {
	return strings.Repeat(unit, piMaxCommandLength/len(unit)+1)[:piMaxCommandLength]
}

// piEnvDenyCopy writes the extension and a list of the case's own into a temporary directory, in the layout the
// extension reads: it loads the ../deny-env-printing.json beside the extensions/ directory the file lives in.
// Copying the extension is what lets a case break one entry of the list: the repository's copy is never written.
func piEnvDenyCopy(t *testing.T, list []byte) (extensionPath, listPath string) {
	t.Helper()

	root := t.TempDir()

	extensionPath = filepath.Join(root, "extensions", filepath.Base(filepath.FromSlash(piEnvDenyExtension)))

	if err := os.MkdirAll(filepath.Dir(extensionPath), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(extensionPath), err)
	}

	if err := os.WriteFile(extensionPath, readRepositoryFile(t, piEnvDenyExtension), 0o600); err != nil {
		t.Fatalf("write the copy of %s: %v", piEnvDenyExtension, err)
	}

	listPath = filepath.Join(root, "deny-env-printing.json")

	if err := os.WriteFile(listPath, list, 0o600); err != nil {
		t.Fatalf("write the list %s: %v", listPath, err)
	}

	return extensionPath, listPath
}

// piEnvDenyListWithReviewerPatterns returns the repository's list as JSON with its reviewerPatterns replaced by
// reviewerPatterns, or with the entry left out where reviewerPatterns is nil: the rest of the document stays the one
// the repository holds, so a case breaks the entry it is about and nothing else.
func piEnvDenyListWithReviewerPatterns(t *testing.T, reviewerPatterns any) []byte {
	t.Helper()

	return piEnvDenyListWith(t, "reviewerPatterns", reviewerPatterns)
}

// piEnvDenyListWithReviewerReason returns the repository's list as JSON with its reviewerReason replaced by reason,
// or with the entry left out where reason is nil (issue #777, the reviewer's finding 4).
func piEnvDenyListWithReviewerReason(t *testing.T, reason any) []byte {
	t.Helper()

	return piEnvDenyListWith(t, "reviewerReason", reason)
}

// piEnvDenyListWith returns the repository's list as JSON with its key replaced by value, or with the key left out
// where value is nil: the rest of the document stays the one the repository holds.
func piEnvDenyListWith(t *testing.T, key string, value any) []byte {
	t.Helper()

	doc := map[string]any{}

	if err := json.Unmarshal(readRepositoryFile(t, piEnvDenyListPath), &doc); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if value == nil {
		delete(doc, key)
	} else {
		doc[key] = value
	}

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encode the list of %s: %v", piEnvDenyListPath, err)
	}

	return data
}

// containsString reports whether values holds value.
func containsString(values []string, value string) bool {
	for _, have := range values {
		if have == value {
			return true
		}
	}

	return false
}
