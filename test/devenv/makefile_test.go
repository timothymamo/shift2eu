// Pins the Makefile's static conventions: a script of dev/ is run by its path and shebang, never through `sh` or a
// leading `./`, and git holds every script a recipe runs executable (issues #242 and #337); no `#` comment sits
// inside a backslash-continued recipe command, which GNU Make 3.81 (macOS /usr/bin/make) turns into a silent end of
// the recipe (issue #437); and no recipe runs on the maintainer's Mac any more: the host targets (vm-*, deck*,
// agents-token*, ...) moved to agents-host with the rest of the VM's tooling (issue #916).
package devenv_test

import (
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// A script of dev/ is run by its path and shebang, never through an explicit `sh` or a leading `./`, which ignore
// the shebang and need no executable bit (issues #242 and #337). Both matches are at a word boundary, so another
// command's `foo.sh dev/x.sh` argument is no run of a dev script.
var (
	devScriptThroughShell    = regexp.MustCompile(`(^|[^[:alnum:]_.-])sh +dev/`)
	devScriptThroughDotSlash = regexp.MustCompile(`(^|[^[:alnum:]_.-])\./dev/`)
)

// devScriptsRunThroughShellOrPath returns the lines of text that run a script of dev/ through `sh` or `./`, in
// order: make -n output and recipe bodies are both checked line by line.
func devScriptsRunThroughShellOrPath(text string) []string {
	var lines []string

	for _, line := range strings.Split(text, "\n") {
		if devScriptThroughShell.MatchString(line) || devScriptThroughDotSlash.MatchString(line) {
			lines = append(lines, strings.TrimSpace(line))
		}
	}

	return lines
}

// devScriptName matches a script of dev/ that a recipe names: a path below dev/ that ends in .sh.
var devScriptName = regexp.MustCompile(`(^|[^[:alnum:]_.-])(dev/[[:alnum:]_./-]+\.sh)`)

// devScriptsIn returns the scripts of dev/ that text names, sorted and each once: every script a recipe runs, since
// a script of dev/ is run by its path.
func devScriptsIn(text string) []string {
	scripts := map[string]bool{}

	for _, match := range devScriptName.FindAllStringSubmatch(text, -1) {
		scripts[match[2]] = true
	}

	return slices.Sorted(maps.Keys(scripts))
}

// TestDevScriptsRunThroughShellOrPathMatchesWholeCommands pins the matcher the two checks below use (issues #242
// and #337): `sh dev/x.sh` and `./dev/x.sh` are a dev script run the wrong way, where another script's
// `foo.sh dev/x.sh` argument and a run by path are not.
func TestDevScriptsRunThroughShellOrPathMatchesWholeCommands(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
		want []string
	}{
		{
			name: "a script through sh",
			line: "\tsh dev/worktree.sh \"$(BRANCH)\"",
			want: []string{`sh dev/worktree.sh "$(BRANCH)"`},
		},
		{
			name: "a script through sh in a command substitution",
			line: "\t@script=\"$$(sh dev/render.sh dev/template.sh)\" || exit 1; \\",
			want: []string{`@script="$$(sh dev/render.sh dev/template.sh)" || exit 1; \`},
		},
		{
			name: "a script through sh with more than one space",
			line: "\tcd x && sh  dev/install.sh --uninstall",
			want: []string{"cd x && sh  dev/install.sh --uninstall"},
		},
		{
			name: "a path relative to the current directory",
			line: "\t@./dev/worktree.sh \"$(BRANCH)\"",
			want: []string{`@./dev/worktree.sh "$(BRANCH)"`},
		},
		{
			name: "another script's argument is no run",
			line: "\tfoo.sh dev/worktree.sh",
		},
		{
			name: "a run by path",
			line: "\tdev/worktree.sh \"$(BRANCH)\"",
		},
		{
			name: "a script below another directory",
			line: "\t/bin/sh \"$$clone/dev/render.sh\" plist",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tc.want, devScriptsRunThroughShellOrPath(tc.line)); diff != "" {
				t.Errorf("devScriptsRunThroughShellOrPath(%q) (-want +got):\n%s", tc.line, diff)
			}
		})
	}
}

func TestMakefileRunsNoDevScriptThroughShOrDotSlash(t *testing.T) {
	t.Parallel()

	recipes := makeRecipes(t, readMakeSources(t))

	// Only a broken makeRecipes trips this, never a Makefile change on its own: it is kept so that such a parser
	// cannot make the test pass on nothing (issue #396, item 6).
	if len(recipes) == 0 {
		t.Fatal("the Makefile declares no target with a recipe, so this test pins nothing")
	}

	for _, name := range slices.Sorted(maps.Keys(recipes)) {
		if lines := devScriptsRunThroughShellOrPath(recipes[name]); len(lines) != 0 {
			t.Errorf("the recipe of make %s runs a script of dev/ through `sh` or `./`, which ignores its shebang and executable bit: run it by its path, as every dev script the Makefile runs is (issues #242 and #337):\n%s",
				name, strings.Join(lines, "\n"))
		}
	}
}

// hostOnlyCommands are the commands only a recipe that runs on the maintainer's Mac called: the VM's Lima, macOS's
// launchd, root and a login into the VM. The targets that ran them moved to agents-host (issue #916).
var hostOnlyCommands = []string{"limactl", "launchctl", "sudo", "ssh"}

// TestMakefileHasNoHostTargets pins issue #916: the Makefile holds only the agents' targets, which run in the
// workspace, and none of the host targets that ran on the maintainer's Mac with the maintainer's credentials in
// reach - those, and the guards that refused them outside the host clone, live in agents-host now. A recipe that
// called limactl, launchctl, sudo or ssh again would be a host target back in a Makefile with no guard for it.
func TestMakefileHasNoHostTargets(t *testing.T) {
	t.Parallel()

	body := readMakeSources(t)
	recipes := makeRecipes(t, body)

	if len(recipes) == 0 {
		t.Fatal("the Makefile declares no target with a recipe, so this test pins nothing")
	}

	for _, name := range slices.Sorted(maps.Keys(recipes)) {
		if mentionsAny(recipes[name], hostOnlyCommands...) {
			t.Errorf("the recipe of make %s runs one of %v: that is a host target, which runs on the maintainer's Mac and belongs in agents-host with the VM's tooling, not in this Makefile (issue #916)",
				name, hostOnlyCommands)
		}

		if strings.HasPrefix(name, "vm-") || strings.HasPrefix(name, "deck") || strings.HasPrefix(name, "agents-token") {
			t.Errorf("the Makefile declares make %s, a host target's name: the VM's and the host's targets live in agents-host (issue #916)", name)
		}
	}

	for _, guard := range []string{"HOST_TARGETS", "ENVRC_GUARD", "LIMA_INSTANCE", "WORKSPACE_REPO", "VM_ENV", "VM_SHELL_ENV", "REPO_ROOT"} {
		if _, ok := makeVariable(body, guard); ok {
			t.Errorf("the Makefile still assigns %s, a guard of the host targets that moved to agents-host (issue #916)", guard)
		}
	}
}

// mentionsAny reports whether text holds any of the words, as a word: "sudo" is in "sudo install" and not in a
// longer name.
func mentionsAny(text string, words ...string) bool {
	for _, word := range words {
		if regexp.MustCompile(`(^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(word) + `($|[^A-Za-z0-9_.-])`).MatchString(text) {
			return true
		}
	}

	return false
}

// TestMentionsAnyFindsOnlyAWholeWord pins the matcher TestMakefileHasNoHostTargets reads the recipes with: a
// command named as a word is found, a longer name holding it is not, so the check neither misses a call nor fails
// on a word that merely contains one.
func TestMentionsAnyFindsOnlyAWholeWord(t *testing.T) {
	t.Parallel()

	cases := []struct {
		text string
		want bool
	}{
		{text: "\tlimactl shell x true\n", want: true},
		{text: "\t$(VM) sudo install -m 0644 a b\n", want: true},
		{text: "\tssh -p 60022 host true\n", want: true},
		{text: "\techo pseudo-sudoers\n", want: false},
		{text: "\tgo test ./test/sshd_config/\n", want: false},
		{text: "\tdev/worktree.sh \"$(BRANCH)\"\n", want: false},
	}

	for _, tc := range cases {
		if got := mentionsAny(tc.text, hostOnlyCommands...); got != tc.want {
			t.Errorf("mentionsAny(%q, %v) = %t, want %t", tc.text, hostOnlyCommands, got, tc.want)
		}
	}
}

// recipeComment is a line of a Makefile that holds a `#` make turns into the end of a backslash-continued command:
// its number in the file (1-based) and the line as written, without the leading tab and surrounding blanks. The
// fields are exported so that cmp.Diff can report a table case's difference.
type recipeComment struct {
	Line int
	Text string
}

// continues reports whether line ends in the odd number of backslashes that joins it to the next line: only the
// line's last character can be that backslash, since GNU Make leaves a backslash followed by a blank literal, and an
// even number of them escapes itself (`echo \\` ends in two, which make hands to the shell unchanged and the shell
// reads as one literal backslash).
func continues(line string) bool {
	backslashes := 0

	for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
		backslashes++
	}

	return backslashes%2 == 1
}

// startsComment reports whether line's text begins with `#`, once make's recipe prefixes are gone: the leading tab
// (or, on a later line of a continued command, every blank), then any run of the `@`, `-` and `+` make strips from a
// recipe line, and any blanks around them. On a later line of a continued command make strips no prefix, so a
// `@`-prefixed `#` there is no comment for the shell; trimming it too only flags a line that starts a recipe command
// the same way, which keeps the check on the safe side.
func startsComment(line string) bool {
	return strings.HasPrefix(strings.TrimLeft(line, " \t@-+"), "#")
}

// wordStartHash reports whether line holds a `#` the shell begins a comment at: outside single and double quotes, at
// the start of the line's text or just after a blank or one of `; & | ( )`. On a continued command the shell reads on
// through the joined lines, so such a `#` drops the rest of the command as well, not just the rest of the line. A `#`
// behind `$$`, inside a word (`a#b`), after `{` (`$${#x}`) or inside quotes is data. Outside single quotes a backslash
// takes the character after it as data, inside double quotes too, as the shell does: `\"` opens no string, and the
// `#` of `"a \" b # c"` stays inside the string. Quotes are tracked line by line: a string left open at the end of
// one line of a continued command is not tracked into the next.
func wordStartHash(line string) bool {
	var single, double bool

	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case single:
			single = c != '\''
		case c == '\\':
			i++
		case double:
			double = c != '"'
		case c == '\'':
			single = true
		case c == '"':
			double = true
		case c == '#':
			if i == 0 || strings.ContainsRune(" \t;&|()", rune(line[i-1])) {
				return true
			}
		}
	}

	return false
}

// ruleLineRecipe reports whether line is a make rule line that carries its own recipe after a `;` (`target: ; echo a`),
// so make hands the text after the semicolon, and every line joined onto it, to the shell as the rule's recipe. Only a
// non-tab line counts, and only with a `:` before the `;`: an assignment (`X = a; b`, `X := a`, `X ::= a`) declares no
// rule, so its `;` starts no recipe. Nor does a `;` behind a `#`, which is make comment to the end of the line: the
// `;` of a help line such as `target: ## Install it; needs sudo`, whose `##` paragraph is free text, belongs to that
// text, not to a recipe.
func ruleLineRecipe(line string) bool {
	if strings.HasPrefix(line, "\t") {
		return false
	}

	semicolon := strings.IndexByte(line, ';')
	if semicolon < 0 {
		return false
	}

	if hash := strings.IndexByte(line, '#'); hash >= 0 && hash < semicolon {
		return false
	}

	rule := line[:semicolon]

	colon := strings.IndexByte(rule, ':')
	if colon < 0 {
		return false
	}

	// `X := a; b` and `X ::= a; b` assign: the `=` that follows the colon makes it an assignment operator, where a
	// rule's colon is followed by its prerequisites and its `;` recipe.
	if equals := strings.IndexByte(rule, '='); equals >= colon {
		return false
	}

	return true
}

// continuedRecipeComments returns the lines of body that hold a `#` GNU Make 3.81 turns into the end of a
// backslash-continued command (issue #437). Make joins a recipe line that ends in a backslash to the line after it
// and hands the whole of it to one shell, which reads the `#` as the start of a comment: the command ends there,
// silently and with exit 0, so every step after the comment never runs. The lines that matter are
//
//   - a `#` that starts a line make joins into a continued command: with or without the leading tab (make joins a
//     later line whatever its indentation), and behind make's recipe prefixes (`@`, `-`, `+`) on the first line of
//     the command (startsComment);
//   - a `#` that starts a word further along such a line (`echo a; # note`), which comments out the rest of the
//     joined command too (wordStartHash);
//   - a `#` recipe line that ends in a backslash with no continuation above it: make does not join it there, but
//     flagging it is the safe reading until its 3.81 behaviour is known.
//
// The first line of such a command is a tab-started recipe line or a rule line with its own `;` recipe (ruleLineRecipe);
// a `#` on a recipe line inside a make function call (`$$(info # x)`) is flagged too, although make expands the call
// away before the shell sees it, because a miss there costs a silently abandoned recipe.
//
// Not returned: a `#` recipe line that stands alone, which is passed to the shell as its own command and does
// nothing; a `#` behind `$$`, in a word or inside quotes, which is data; and a `#` in a continuation chain that
// begins at column 0 without a `;` recipe, such as a continued variable assignment, which is make code where `#`
// is a common make comment.
func continuedRecipeComments(body string) []recipeComment {
	lines := strings.Split(body, "\n")

	var (
		comments []recipeComment

		// aboveContinues reports that the line above ends in the backslash that joins it to this one, and
		// aboveIsRecipe reports that the chain it belongs to began on a tab-started recipe line or a rule line with its
		// own `;` recipe.
		aboveContinues bool
		aboveIsRecipe  bool
	)

	for i, line := range lines {
		// recipe reports that make hands this line to the shell: a tab-started recipe line or a rule line with its own
		// `;` recipe that continues no earlier line, or a later line of such a line's continuation chain, which make
		// joins into the same command whatever its indentation, a line at column 0 included.
		recipe := (aboveContinues && aboveIsRecipe) ||
			(!aboveContinues && (strings.HasPrefix(line, "\t") || ruleLineRecipe(line)))

		// joined reports that a `#` on this line comments out the rest of the command: the line continues into
		// the next one, or the line above continues into it, so the shell reads on past it.
		joined := continues(line) || (aboveContinues && aboveIsRecipe)

		if recipe && joined && (startsComment(line) || wordStartHash(line)) {
			comments = append(comments, recipeComment{Line: i + 1, Text: strings.TrimSpace(line)})
		}

		aboveContinues = continues(line)
		aboveIsRecipe = recipe
	}

	return comments
}

// TestContinuedRecipeCommentsMatchesOnlyACommentInsideAContinuedCommand pins the matcher the test below uses (issue
// #437): every `#` make 3.81 turns into a silent end of a backslash-continued command is one — a `#` line at any
// indentation inside the command and behind make's `@`, `-` and `+` prefixes, a `#` that starts a word further along
// such a line, and a `#` on a line joined onto a rule line's own `;` recipe — where a `#` recipe line on its own, a
// make comment above a target or in a continued variable assignment, and a `#` that is data (behind `$$`, in a word, in
// quotes, escaped) are not. A `#` inside a make function call is flagged on purpose, a miss costing a silent recipe.
func TestContinuedRecipeCommentsMatchesOnlyACommentInsideAContinuedCommand(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
		want []recipeComment
	}{
		// A `#` that starts a line make joins into a continued command, at any indentation.
		{
			name: "a recipe comment that continues the line above",
			body: "target:\n\techo before; \\\n\t# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "# a comment \\"}},
		},
		{
			name: "a recipe comment that continues into the line below",
			body: "target:\n\t# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "# a comment \\"}},
		},
		{
			name: "a recipe comment indented past its tab, continuing the line above",
			body: "target:\n\techo before; \\\n\t   # a comment\n",
			want: []recipeComment{{Line: 3, Text: "# a comment"}},
		},
		{
			name: "a comment line at column 0 inside a continued command",
			body: "target:\n\techo before; \\\n# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "# a comment \\"}},
		},
		{
			name: "a space-indented comment line inside a continued command",
			body: "target:\n\techo before; \\\n # a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "# a comment \\"}},
		},
		{
			name: "two comment lines in one continued command, the second at column 0",
			body: "target:\n\techo before; \\\n\t# first \\\n# second \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "# first \\"}, {Line: 4, Text: "# second \\"}},
		},

		// A `#` behind the recipe prefixes make strips from the start of a recipe command.
		{
			name: "a recipe comment behind an @ prefix",
			body: "target:\n\techo before; \\\n\t@# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "@# a comment \\"}},
		},
		{
			name: "a recipe comment behind a - prefix",
			body: "target:\n\techo before; \\\n\t-# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "-# a comment \\"}},
		},
		{
			name: "a recipe comment behind @-+ prefixes and blanks",
			body: "target:\n\techo before; \\\n\t@-+  # a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "@-+  # a comment \\"}},
		},

		// A rule line that carries its own `;` recipe hands the lines joined onto it to the shell as that recipe's
		// command, so a `#` there ends it too.
		{
			name: "a comment line continuing a rule-line recipe",
			body: "target: ; echo a \\\n\t# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "# a comment \\"}},
		},
		{
			name: "a make comment line continuing a variable assignment with :=",
			body: "X := a \\\n# a make comment\ntarget:\n\techo hi\n",
		},
		{
			name: "a # recipe line continuing a continued help line, whose ; sits after its ## comment",
			body: "install: ## Install the daemon, one per instance; needs sudo \\\n\t# x\n",
		},

		// A `#` that starts a word further along a line of a continued command comments out the rest of it too.
		{
			name: "a # after a blank on a continued recipe line",
			body: "target:\n\techo a; # a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "echo a; # a comment \\"}},
		},
		{
			name: "a # right after a semicolon on a continued recipe line",
			body: "target:\n\techo a;# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "echo a;# a comment \\"}},
		},
		{
			name: "a # right after && on a continued recipe line",
			body: "target:\n\ttest -n x &&# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "test -n x &&# a comment \\"}},
		},
		{
			name: "a # right after || on a continued recipe line",
			body: "target:\n\ttest -n x ||# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "test -n x ||# a comment \\"}},
		},
		{
			name: "a # right after an opening parenthesis on a continued recipe line",
			body: "target:\n\techo a \\\n\t(# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 3, Text: "(# a comment \\"}},
		},
		{
			name: "a # right after a closing parenthesis on a continued recipe line",
			body: "target:\n\t(cd dir)# a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "(cd dir)# a comment \\"}},
		},
		{
			name: "a # on a line continued into from above, not itself continuing",
			body: "target:\n\techo a \\\n\techo b; # a comment\n",
			want: []recipeComment{{Line: 3, Text: "echo b; # a comment"}},
		},
		{
			name: "a # after an escaped quote that opens no string on a continued recipe line",
			body: "target:\n\techo \\\"a; # a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "echo \\\"a; # a comment \\"}},
		},
		{
			name: "a # inside a make function call on a continued recipe line, flagged on purpose",
			body: "target:\n\techo $(info # x) \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "echo $(info # x) \\"}},
		},

		// Neither a lone comment line nor a `#` that is data is part of a comment that ends a command.
		{
			name: "a recipe comment on its own, not in a continued command",
			body: "target:\n\techo before\n\t# a comment\n\techo after\n",
		},
		{
			name: "a recipe comment on its own, behind an @ prefix",
			body: "target:\n\techo before\n\t@# a comment\n\techo after\n",
		},
		{
			name: "a # mid-line of a recipe line that does not continue",
			body: "target:\n\techo a; # a comment\n\techo after\n",
		},
		{
			name: "a make comment above a target",
			body: "# a make comment\ntarget:\n\techo before\n",
		},
		{
			name: "a make comment in a continued variable assignment at column 0",
			body: "VERSION = 1 \\\n# a make comment\ntarget:\n\techo hi\n",
		},
		{
			name: "a # in a double-quoted string of a continued command",
			body: "target:\n\techo \"a # b\"; \\\n\techo after\n",
		},
		{
			name: "a # in a single-quoted string of a continued command",
			body: "target:\n\techo 'a # b'; \\\n\techo after\n",
		},
		{
			name: "a # in a double-quoted string that holds an escaped quote, in a continued command",
			body: "target:\n\techo \"a \\\" b # c\" \\\n\techo after\n",
		},
		{
			name: "a # after a single-quoted string that holds a backslash, in a continued command",
			body: "target:\n\techo 'a \\' ; # a comment \\\n\techo after\n",
			want: []recipeComment{{Line: 2, Text: "echo 'a \\' ; # a comment \\"}},
		},
		{
			name: "a # behind $$ on a continued recipe line",
			body: "target:\n\techo $$#; \\\n\techo after\n",
		},
		{
			name: "a $$# use inside a quoted string of a continued command",
			body: "target:\n\techo \"$$#\"; \\\n\techo after\n",
		},
		{
			name: "a # behind { in $${#a} on a continued recipe line",
			body: "target:\n\techo $${#a}; \\\n\techo after\n",
		},
		{
			name: "a # inside a word on a continued recipe line",
			body: "target:\n\techo a#b; \\\n\techo after\n",
		},
		{
			name: "a recipe comment after a line whose backslash has trailing blanks",
			body: "target:\n\techo before; \\ \n\t# a comment\n",
		},
		{
			name: "a recipe comment after a line ending in two backslashes",
			body: "target:\n\techo \\\\\n\t# a comment\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(tc.want, continuedRecipeComments(tc.body)); diff != "" {
				t.Errorf("continuedRecipeComments(%q) (-want +got):\n%s", tc.body, diff)
			}
		})
	}
}

// TestMakefileHasNoCommentInsideAContinuedRecipe pins issue #437's cause, so that it cannot come back: no recipe line
// of the Makefile is a `#` comment that make treats as part of a backslash-continued command. GNU Make 3.81 (macOS
// /usr/bin/make) hands such a line to the shell joined with the line above it, where the `#` comments out the rest of
// the recipe: the command ends there, silently and with exit 0. GNU Make 4.4 (the VM, CI) runs the same recipe fine,
// so only this check can see it. A comment that explains a recipe belongs above the target, as a make comment, or in
// the docs. Each file make reads for the Makefile is checked on its own (the mk/ files it includes, docs/adr/0057),
// so an offender is named by its own file and line.
func TestMakefileHasNoCommentInsideAContinuedRecipe(t *testing.T) {
	t.Parallel()

	readMakeSources(t) // fails when the Makefile includes another set of mk/ files than makeSourcePaths names

	for _, rel := range makeSourcePaths {
		comments := continuedRecipeComments(readRepoFile(t, rel))
		if len(comments) == 0 {
			continue
		}

		var offenders []string

		for _, comment := range comments {
			offenders = append(offenders, fmt.Sprintf("%s:%d: %s", rel, comment.Line, comment.Text))
		}

		t.Errorf("%s has a `#` recipe line inside a backslash-continued command:\n%s\n\nGNU Make 3.81 (macOS /usr/bin/make) joins such a line to the line above it and the shell comments out the rest of the recipe, so the recipe ends silently with exit 0 and every step after the comment never runs; GNU Make 4.4 runs it fine, so no test on the VM sees it (issue #437). Move the comment above the target as a make comment, or into the docs' text",
			rel, strings.Join(offenders, "\n"))
	}
}

// TestEveryDevScriptARecipeRunsIsExecutableInGit pins the other half of the convention (issues #242 and #337): a
// script of dev/ is run by its path and shebang, so the executable bit git checks it out with is what makes that run
// work. Only git's record counts, not the working tree's, so a mode changed in a checkout without `git update-index
// --chmod=+x` fails here.
func TestEveryDevScriptARecipeRunsIsExecutableInGit(t *testing.T) {
	t.Parallel()

	modes := gitFileModes(t, "dev")

	recipes := makeRecipes(t, readMakeSources(t))

	for _, name := range slices.Sorted(maps.Keys(recipes)) {
		for _, script := range devScriptsIn(recipes[name]) {
			mode, tracked := modes[script]
			if !tracked {
				t.Errorf("the recipe of make %s names %s, which git does not track: a script a recipe runs is committed, and executable (issues #242 and #337)",
					name, script)

				continue
			}

			if mode != "100755" {
				t.Errorf("the recipe of make %s names %s, which git holds as mode %s, not 100755: the recipe runs it by its path and shebang, so git must check it out executable (issues #242 and #337)",
					name, script, mode)
			}
		}
	}

	// The scripts the convention was adopted for, by name: make worktree runs this one by path, and the release-tag
	// skill runs the gate check by its path.
	for _, script := range []string{"dev/worktree.sh", "dev/protect-main-check.sh"} {
		if mode := modes[script]; mode != "100755" {
			t.Errorf("%s is mode %s in git, not 100755: it is run by its path and shebang, which needs the executable bit (issues #242 and #337)",
				script, mode)
		}
	}
}

// gitFileModes returns the mode git has recorded for the files below dir, keyed by their path from the repository
// root: git ls-files reads the index, so the test needs no network and no particular working-tree mode.
func gitFileModes(t *testing.T, dir string) map[string]string {
	t.Helper()

	cmd := exec.Command("git", "ls-files", "-s", "--", dir)
	cmd.Dir = moduleRoot

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files -s -- %s: %v: the test reads the modes git recorded", dir, err)
	}

	modes := map[string]string{}

	for _, line := range strings.Split(string(out), "\n") {
		// 100755 <object> <stage>\t<path>
		meta, path, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}

		fields := strings.Fields(meta)
		if len(fields) != 3 {
			continue
		}

		modes[path] = fields[0]
	}

	return modes
}
