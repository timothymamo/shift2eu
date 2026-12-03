package check_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// TestLinkedNodeSearchAcceptsTheRunnerRelease runs the record and verify steps' linked-node search, not only
// its text (issue #847's audit finding H1): the GitHub runner release
// (actions-runner-linux-x64-2.338.2) ships externals/node20/bin/{npm,npx,corepack} and
// externals/node24/bin/{npm,npx,corepack} as symlinks, and the search's first alternative, -type l under
// any externals directory, prints the first of them and quits, so both steps would refuse every scheduled
// run. No pin of the line can see that; a tree built under a temporary root can.
//
// The same tree holds the pin to the links the search must still find, one case at a time: a node, or a
// directory on its path, that is a link or no regular file (bin/node, bin/, lib/, lib/node, node24/,
// externals/, a dangling bin/node) moves node's PREFIX, and with it $PREFIX/lib/node - node's third global
// folder, which the node_modules refusal reads - out of the path the step searched.
//
// The search's expression is run as it ships, by /usr/bin/find, its /home/runner root replaced by the
// temporary tree's; only a machine without /usr/bin/find skips the test.
func TestLinkedNodeSearchAcceptsTheRunnerRelease(t *testing.T) {
	t.Parallel()

	const findBinary = "/usr/bin/find"

	if _, err := os.Stat(findBinary); err != nil {
		t.Skipf("%s is not there, so the pinned search cannot run: %v", findBinary, err)
	}

	words := linkedNodeSearchWords(t)
	rootAt := slices.Index(words, "/home/runner")
	if rootAt < 0 {
		t.Fatalf("the pinned search %q holds no /home/runner, want the root the test puts a temporary tree in place of (issue #847's audit finding H1)", strings.Join(words, " "))
	}

	// Both layouts the runner image installs its node in: externals/ directly under the runner's home, and
	// cached/externals/ one directory deeper, where node*/bin/node sits at the search's last depth, 6.
	for _, layout := range []struct {
		name string
		dir  string
	}{
		{name: "the runner's externals layout", dir: ""},
		{name: "the runner's cached externals layout", dir: "cached"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			t.Parallel()

			for _, tc := range []struct {
				name string
				// tree builds the case's tree under root and returns the one path the search must print,
				// or "" for a tree whose links the search must leave alone.
				tree func(t *testing.T, root, externals string) string
			}{
				{name: "the release the runner ships, its npm, npx and corepack links under externals", tree: linkedNodeReleaseTree},
				{name: "a bin/node that is a symlink to a regular file elsewhere", tree: linkedNodeSymlinkedNode},
				{name: "a bin/node that is a dangling link", tree: linkedNodeDanglingNode},
				{name: "a bin/node that is a directory", tree: linkedNodeDirectoryNode},
				{name: "a bin/node that is a FIFO", tree: linkedNodeFIFONode},
				{name: "a bin directory that is a symlink", tree: linkedNodeSymlinkedBin},
				{name: "a lib directory that is a symlink", tree: linkedNodeSymlinkedLib},
				{name: "a lib/node that is a symlink", tree: linkedNodeSymlinkedLibNode},
				{name: "a node24 directory that is a symlink", tree: linkedNodeSymlinkedNode24},
				{name: "an externals directory that is a symlink", tree: linkedNodeSymlinkedExternals},
				{name: "a lib/bin that is a symlink, one level below the bin the search names", tree: linkedNodeSymlinkedLibBin},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()

					root := t.TempDir()
					externals := filepath.Join(root, "actions-runner", layout.dir, "externals")
					want := tc.tree(t, root, externals)

					args := slices.Clone(words[1:])
					args[rootAt-1] = root

					out, err := exec.CommandContext(t.Context(), findBinary, args...).Output()
					if err != nil {
						var exitErr *exec.ExitError
						if errors.As(err, &exitErr) {
							t.Fatalf("%s %s: %v, stderr %q, want the search to run over the temporary tree (issue #847's audit finding H1)", findBinary, strings.Join(args, " "), err, exitErr.Stderr)
						}

						t.Fatalf("%s %s: %v, want the search to run over the temporary tree (issue #847's audit finding H1)", findBinary, strings.Join(args, " "), err)
					}

					wantOut := ""
					if want != "" {
						wantOut = want + "\n"
					}

					if got := string(out); got != wantOut {
						t.Errorf("the pinned search over the tree of %q printed %q, want %q: it prints nothing for the links the runner release ships in externals/node*/bin/, and exactly the path of a link at one of the named components of an externals directory, or of a node there that is no regular file, which moves node's PREFIX and so $PREFIX/lib/node out of the path the step searched (issue #847's audit finding H1)", tc.name, got, wantOut)
					}
				})
			}
		})
	}
}

// linkedNodeReleaseTree builds the tree the runner release ships: node20 and node24, each with a regular
// bin/node, its npm CLI below lib/node_modules, and the release's three links in bin/ - npm, npx and
// corepack - which point at that CLI through a relative target. None of those links is one the search may
// print.
func linkedNodeReleaseTree(t *testing.T, _, externals string) string {
	t.Helper()

	for _, node := range []string{"node20", "node24"} {
		dir := filepath.Join(externals, node)
		linkedNodeFile(t, filepath.Join(dir, "bin", "node"), "node")
		linkedNodeFile(t, filepath.Join(dir, "lib", "node_modules", "npm", "bin", "npm-cli.js"), "npm")

		for _, bin := range []string{"npm", "npx", "corepack"} {
			linkedNodeLink(t, filepath.Join(dir, "bin", bin), filepath.Join("..", "lib", "node_modules", "npm", "bin", "npm-cli.js"))
		}
	}

	return ""
}

// linkedNodeSymlinkedNode builds a bin/node that is a symlink to a regular file elsewhere: node derives its
// PREFIX from the node's real path, so its global folders lie outside the searched tree.
func linkedNodeSymlinkedNode(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "node")
	linkedNodeFile(t, real, "node")
	node := filepath.Join(externals, "node20", "bin", "node")
	linkedNodeLink(t, node, real)

	return node
}

// linkedNodeDanglingNode builds a bin/node that is a link to nothing.
func linkedNodeDanglingNode(t *testing.T, root, externals string) string {
	t.Helper()

	node := filepath.Join(externals, "node20", "bin", "node")
	linkedNodeLink(t, node, filepath.Join(root, "removed", "node"))

	return node
}

// linkedNodeDirectoryNode builds a bin/node that is a directory: node is no regular file, which is the
// branch the search's ! -type f alternative reads on its own, since a link is no way to reach it and
// -type l would catch one.
func linkedNodeDirectoryNode(t *testing.T, _, externals string) string {
	t.Helper()

	node := filepath.Join(externals, "node20", "bin", "node")
	linkedNodeDir(t, node)

	return node
}

// linkedNodeFIFONode builds a bin/node that is a FIFO: the search's ! -type f alternative reads it like
// the directory, and the case is skipped on a machine that makes no FIFO.
func linkedNodeFIFONode(t *testing.T, _, externals string) string {
	t.Helper()

	node := filepath.Join(externals, "node20", "bin", "node")
	linkedNodeFIFO(t, node)

	return node
}

// linkedNodeSymlinkedLibBin builds externals/node20/lib/bin - a bin one level below the bin the search
// names - as a symlink to a real one elsewhere: the -path tests are not anchored level by level, so the
// search prints it although it moves no PREFIX, an over-match that fails closed (issue #847's review
// finding N3).
func linkedNodeSymlinkedLibBin(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "bin")
	linkedNodeFile(t, filepath.Join(real, "node"), "node")
	libBin := filepath.Join(externals, "node20", "lib", "bin")
	linkedNodeLink(t, libBin, real)

	return libBin
}

// linkedNodeSymlinkedBin builds a bin directory that is a symlink to a real one elsewhere, which holds the
// node itself.
func linkedNodeSymlinkedBin(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "bin")
	linkedNodeFile(t, filepath.Join(real, "node"), "node")
	bin := filepath.Join(externals, "node20", "bin")
	linkedNodeLink(t, bin, real)

	return bin
}

// linkedNodeSymlinkedLib builds a lib directory that is a symlink to a real one elsewhere, which holds the
// npm CLI the released links point at.
func linkedNodeSymlinkedLib(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "lib")
	linkedNodeFile(t, filepath.Join(real, "node_modules", "npm", "bin", "npm-cli.js"), "npm")
	lib := filepath.Join(externals, "node20", "lib")
	linkedNodeLink(t, lib, real)

	return lib
}

// linkedNodeSymlinkedLibNode builds $PREFIX/lib/node, node's third global folder, as a symlink to a
// directory elsewhere.
func linkedNodeSymlinkedLibNode(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "node")
	linkedNodeDir(t, real)
	libNode := filepath.Join(externals, "node20", "lib", "node")
	linkedNodeLink(t, libNode, real)

	return libNode
}

// linkedNodeSymlinkedNode24 builds a second node, node24, as a symlink to a directory elsewhere: the image
// ships two nodes, and either one decides the PREFIX its links run under.
func linkedNodeSymlinkedNode24(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "node24")
	linkedNodeFile(t, filepath.Join(real, "bin", "node"), "node")
	node24 := filepath.Join(externals, "node24")
	linkedNodeLink(t, node24, real)

	return node24
}

// linkedNodeSymlinkedExternals builds the externals directory itself as a symlink to a directory elsewhere:
// the whole tree, node and its global folders included, then lies outside the searched path.
func linkedNodeSymlinkedExternals(t *testing.T, _, externals string) string {
	t.Helper()

	real := filepath.Join(t.TempDir(), "externals")
	linkedNodeFile(t, filepath.Join(real, "node20", "bin", "node"), "node")
	linkedNodeLink(t, externals, real)

	return externals
}

// linkedNodeFile writes a regular file at path, with the directories above it.
func linkedNodeFile(t *testing.T, path, content string) {
	t.Helper()

	linkedNodeDir(t, filepath.Dir(path))

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) = %v, want a regular file the tree holds", path, err)
	}
}

// linkedNodeDir makes path a directory, with the directories above it.
func linkedNodeDir(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatalf("os.MkdirAll(%q) = %v, want a directory the tree holds", path, err)
	}
}

// linkedNodeFIFO makes path a FIFO, skipping the case on a machine that has no mkfifo and failing when it
// runs and makes none: find reads a FIFO as a node that is no regular file, like a directory, and the
// temporary tree takes it away with the rest.
func linkedNodeFIFO(t *testing.T, path string) {
	t.Helper()

	linkedNodeDir(t, filepath.Dir(path))

	mkfifo, err := exec.LookPath("mkfifo")
	if err != nil {
		t.Skipf("no mkfifo on this machine, so the tree holds no FIFO (issue #847's audit finding N1): %v", err)
	}

	if out, err := exec.CommandContext(t.Context(), mkfifo, path).CombinedOutput(); err != nil {
		t.Fatalf("%s %q = %v, %q, want a FIFO the tree holds (issue #847's audit finding N1)", mkfifo, path, err, out)
	}
}

// linkedNodeLink makes path a symbolic link to target, with the directories above it.
func linkedNodeLink(t *testing.T, path, target string) {
	t.Helper()

	linkedNodeDir(t, filepath.Dir(path))

	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("os.Symlink(%q, %q) = %v, want a link the tree holds", target, path, err)
	}
}

// linkedNodeSearchWords returns the search the record and verify steps run as the words of its command: the
// pin's linkednode="$(...)" assignment stripped, the command's quoting read, and its /home/runner root left
// in place, for the test that puts a temporary tree in the root's place.
func linkedNodeSearchWords(t *testing.T) []string {
	t.Helper()

	pinned := check.LinkedNodeSearch()

	const open, close = `"$(`, `)"`

	start := strings.Index(pinned, open)
	if start < 0 {
		t.Fatalf("the pinned search %q holds no %s, want the command its assignment runs (issue #847's audit finding H1)", pinned, open)
	}

	rest := pinned[start+len(open):]

	end := strings.LastIndex(rest, close)
	if end < 0 {
		t.Fatalf("the pinned search %q holds no %s, want the command its assignment runs (issue #847's audit finding H1)", pinned, close)
	}

	words := shellWords(t, rest[:end])
	if len(words) == 0 || words[0] != "find" {
		t.Fatalf("the pinned search's command %q reads as the words %q, want a command that starts with find: the test runs the search itself (issue #847's audit finding H1)", rest[:end], words)
	}

	return words
}

// shellWords splits a shell command into the words the shell reads: blanks split words, single quotes keep
// every character after them literal, and a backslash escapes the character after it, which is the quoting
// the pinned search holds - its patterns in single quotes and its group's parentheses escaped. A character
// the splitter does not read fails the test rather than reaching find in a word of its own, so a change to
// the pin's quoting has to be read here too.
func shellWords(t *testing.T, command string) []string {
	t.Helper()

	if bad := strings.IndexAny(command, "\"$`\n"); bad >= 0 {
		t.Fatalf("the command %q holds %q at %d, which this splitter does not read, want only blanks, single quotes and backslashes: read the pin's new quoting here too (issue #847's audit finding H1)", command, command[bad], bad)
	}

	var (
		words  []string
		word   strings.Builder
		inWord bool
	)

	flush := func() {
		if inWord {
			words = append(words, word.String())
			word.Reset()
			inWord = false
		}
	}

	for i := 0; i < len(command); i++ {
		switch c := command[i]; c {
		case ' ', '\t':
			flush()
		case '\'':
			inWord = true

			end := strings.IndexByte(command[i+1:], '\'')
			if end < 0 {
				t.Fatalf("the command %q has an unterminated single quote at %d, want a command a shell reads (issue #847's audit finding H1)", command, i)
			}

			word.WriteString(command[i+1 : i+1+end])
			i += end + 1
		case '\\':
			if i+1 >= len(command) {
				t.Fatalf("the command %q ends on a backslash, want a command a shell reads (issue #847's audit finding H1)", command)
			}

			inWord = true
			word.WriteByte(command[i+1])
			i++
		default:
			inWord = true
			word.WriteByte(c)
		}
	}

	flush()

	return words
}
