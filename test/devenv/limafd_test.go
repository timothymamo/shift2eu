// Pins that the VM gets `fd` from Ubuntu's apt packages, so pi finds it on the PATH and never downloads its own
// copy (issue #800). pi 1.7.0 looks for `fd` and then `fdfind` on the PATH - its systemBinaryNames list is
// ["fd", "fdfind"] - and only when it finds neither does it fetch
// fd-v<version>-<arch>-unknown-linux-musl.tar.gz from GitHub and extract it into ~/.pi/agent/bin/. That binary is
// outside everything dev/lima.yaml pins and checks - no version, no SHA-256, no Renovate comment - and every later
// pi start of the tester and the reviewer (ADR 0054) runs it. On 2026-12-01 the tester's and the reviewer's pi
// started at the same moment, both downloaded it, and one pane printed "fd not found. Downloading..." and a
// failed extract. `ripgrep` has no such gap: the VM installs it with apt, so pi finds it on the PATH.
//
// The fix is apt's: Ubuntu's package is fd-find, and it installs the binary as fdfind (there is no /usr/bin/fd, as
// the Debian package's conflict with the unrelated `fd` tool of the 1990s left the name to the alternatives
// system), so the VM needs both - the package in the list its system step installs, and a /usr/local/bin/fd
// symlink to /usr/bin/fdfind. The package alone already stops today's download, because pi's second name, fdfind,
// is on the PATH; the symlink is what keeps it stopped the day pi drops fdfind from that list and gives humans the
// `fd` they type, and it points at nothing when the package is missing, so both are required.
//
// A binary pi has already downloaded is a second copy apt cannot reach: pi checks ~/.pi/agent/bin before the PATH,
// so a leftover keeps shadowing apt's fd-find and ripgrep for ever. A user-mode provisioning step that removes both
// is the other half of the fix, and the last test here pins it: Lima runs that step at every boot of a VM created
// from this template, so no such VM keeps a copy, while a VM created before the step keeps its own until it is
// rebuilt or the files are removed by hand - Lima copies the template only when it creates the instance
// (issue #800).
//
// This file reads dev/lima.yaml only: what a step does with the files it writes is limaaptstep_test.go's.
package devenv_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	// fdPackage is Ubuntu's package that provides fd, and the name apt installs it by. Its binary is not `fd`:
	// the package installs fdfind, which is why the VM needs the symlink below as well as the package.
	fdPackage = "fd-find"
	// fdPackageBinary is where fdPackage's own binary lands, and what the VM's `fd` must point at.
	fdPackageBinary = "/usr/bin/fdfind"
	// fdLinkPath is the `fd` the VM puts on the PATH: /usr/local/bin comes before apt's /usr/bin on the VM's PATH, so
	// the symlink there is what pi's first name, fd, resolves to, and what humans type (issue #800).
	fdLinkPath = "/usr/local/bin/fd"
	// piAgentBinDir is where pi 1.7.0 keeps the binaries it downloaded itself, and which it checks before the PATH:
	// a copy left there once wins over apt's for ever, until a step removes it - the template's user step does, at
	// every boot of a VM created from it (issue #800).
	piAgentBinDir = ".pi/agent/bin/"
)

// limaPackageList matches the package list the apt step hands apt-get install, `pkgs="curl jq ..."`: the words
// between its double quotes are the packages that step installs, in one apt-get call.
var limaPackageList = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])pkgs="([^"]*)"`)

// aptPackageList is one `pkgs="..."` list of the provisioning, with its place in the order Lima runs the lines.
type aptPackageList struct {
	packages []string      // the words between the quotes: what apt-get install gets
	place    provisionLine // the line that assigns the list, for a failure message and the ordering below
}

// aptPackageLists returns every package list the provisioning assigns, in the order Lima runs them. Comments are
// dropped, so a comment that names a list is not one.
func aptPackageLists(scripts []provisionScript) []aptPackageList {
	var lists []aptPackageList

	for _, line := range provisionLines(scripts) {
		for _, match := range limaPackageList.FindAllStringSubmatch(withoutComments(line.text), -1) {
			lists = append(lists, aptPackageList{
				packages: strings.Fields(match[1]),
				place:    line,
			})
		}
	}

	return lists
}

// aptInstallOfList returns the `apt-get install` call that installs a package list the provisioning assigns: the
// first install call of that list's own step that comes after the assignment, and whether there is one. The list
// reaches apt through a shell variable - `apt-get install -y --no-install-recommends ${pkgs}` - so the call's own
// words name no package at all: the step and the order are what tie the two together.
func aptInstallOfList(scripts []provisionScript, list aptPackageList) (provisionLine, bool) {
	for _, call := range aptGetCalls(scripts) {
		if call.step != list.place.step || aptGetSubcommand(aptGetCall(call.text)) != "install" {
			continue
		}

		if !before(list.place, call) {
			continue
		}

		return call, true
	}

	return provisionLine{}, false
}

// symbolicLink is one `ln -s` call of the provisioning: the word it points at and the path it creates.
type symbolicLink struct {
	target string        // the operand the link points at, as the template spells it
	link   string        // the path the link is created at, as the template spells it
	place  provisionLine // the line the command is on, in the order Lima runs the lines
}

// symbolicLinks returns every `ln` call of the provisioning that asks for a symbolic link and names exactly two
// operands - the target and the link, in that order - in the order Lima runs them. A call that creates a hard
// link, or whose operands this reader cannot see, is no symbolic link: the reader fails safe, so a step that only
// looks like it links `fd` fails the test below rather than passing it by accident.
func symbolicLinks(scripts []provisionScript) []symbolicLink {
	var links []symbolicLink

	for _, line := range provisionLines(scripts) {
		for _, words := range commandWords(line.text) {
			at := slices.Index(words, "ln")
			if at < 0 {
				continue
			}

			target, link, ok := symbolicLinkOperands(words[at+1:])
			if !ok {
				continue
			}

			links = append(links, symbolicLink{target: target, link: link, place: line})
		}
	}

	return links
}

// symbolicLinkOperands returns the target and the link of a `ln` call's arguments - everything after the command
// word - and false for arguments that ask for no symbolic link or name no two operands this reader can see. The
// symbolic flag is `--symbolic` or a short option word that holds an `s` (`-s`, `-sf`, `-sn`, `-sfn`), as ln
// takes its flags in any bundle; the other short options (-f, -n, -v, ...) are flags without operands, and a
// redirection ends the operands, so `ln -sf a b 2>/dev/null` holds the two.
func symbolicLinkOperands(args []string) (target, link string, ok bool) {
	var (
		symbolic bool
		operands []string
	)

	for _, arg := range args {
		switch {
		case arg == "--symbolic",
			strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "s"):
			symbolic = true
		case strings.HasPrefix(arg, "-"), strings.ContainsAny(arg, "<>"):
			// A flag of ln's that carries no operand, or the target of a redirection such as 2>/dev/null.
		default:
			operands = append(operands, arg)
		}
	}

	if !symbolic || len(operands) != 2 {
		return "", "", false
	}

	return operands[0], operands[1], true
}

// piShadowedBinaries are the two files under pi's own agent directory that shadow the PATH's, spelled relative to
// the home directory: pi 1.7.0 prefers them to anything apt installs, so a copy left there once keeps winning
// (issue #800).
var piShadowedBinaries = []string{"~/" + piAgentBinDir + "fd", "~/" + piAgentBinDir + "rg"}

// piAgentBinPath returns the file a path operand names under pi's agent directory, spelled relative to the home
// directory as "~/.pi/agent/bin/<name>", and whether it names one. The home directory is spelled $HOME, ${HOME} or
// ~, the three the provisioning writes; an operand that spells the path through any other variable, with a glob,
// or as anything but a file directly in that directory is none, so a step that only looks like it removes pi's
// copies fails the test below rather than passing it by accident.
func piAgentBinPath(operand string) (string, bool) {
	operand = strings.Trim(operand, `"'`)

	for _, home := range []string{"$HOME/", "${HOME}/", "~/"} {
		rest, ok := strings.CutPrefix(operand, home)
		if !ok {
			continue
		}

		if !strings.HasPrefix(rest, piAgentBinDir) || strings.ContainsAny(rest, `$*?[]{}~`+"`") {
			return "", false
		}

		name := strings.TrimPrefix(rest, piAgentBinDir)
		if name == "" || strings.Contains(name, "/") {
			return "", false
		}

		return "~/" + rest, true
	}

	return "", false
}

// removeCall is one `rm` call of the provisioning: the files it removes under pi's agent directory, the flags it
// carries, and where it is in the order Lima runs the lines.
type removeCall struct {
	binaries  []string      // the operands that name pi's copies, as ~/.pi/agent/bin/<name>
	recursive bool          // whether the call carries -r, -R or --recursive
	force     bool          // whether the call carries -f or --force
	place     provisionLine // the line the call is on, in the order Lima runs the lines
}

// removeCalls returns every `rm` call of the provisioning, in the order Lima runs them. The call carries the files
// of pi's agent directory it names, which is none for a call that removes something else.
func removeCalls(scripts []provisionScript) []removeCall {
	var calls []removeCall

	for _, line := range provisionLines(scripts) {
		for _, words := range commandWords(line.text) {
			at := slices.Index(words, "rm")
			if at < 0 {
				continue
			}

			call := removeCall{place: line}

			for _, arg := range words[at+1:] {
				switch {
				case arg == "--recursive":
					call.recursive = true
				case arg == "--force":
					call.force = true
				case strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--"):
					// rm takes its flags bundled, so -rf is -r and -f both.
					call.recursive = call.recursive || strings.ContainsAny(arg, "rR")
					call.force = call.force || strings.Contains(arg, "f")
				case strings.HasPrefix(arg, "--"), strings.ContainsAny(arg, "<>"):
					// An option of rm's that carries no operand, or the target of a redirection such as 2>/dev/null.
				default:
					if path, ok := piAgentBinPath(arg); ok {
						call.binaries = append(call.binaries, path)
					}
				}
			}

			calls = append(calls, call)
		}
	}

	return calls
}

// TestRemoveCalls pins how this file reads an `rm` line of the template, so the check below accepts every spelling
// the provisioning may remove pi's copies in - one call or two, $HOME, ${HOME} or ~, with or without quotes - and
// none that leaves them in place or removes far more than they are: a recursive call, a path through another
// variable, or a glob (issue #800).
func TestRemoveCalls(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		script    []string // the lines of a user-mode provision script
		wantFiles []string // the files it removes under pi's agent directory, as ~/.pi/agent/bin/<name>
		wantCalls int      // the number of `rm` calls the line holds, so a row whose files are none is no free pass
		wantForce bool     // whether every call it finds carries -f
		wantRec   bool     // whether every call it finds carries -r
	}{
		{
			name:      "one-call-two-files",
			script:    []string{`rm -f "${HOME}/.pi/agent/bin/fd" "${HOME}/.pi/agent/bin/rg"`},
			wantFiles: []string{"~/.pi/agent/bin/fd", "~/.pi/agent/bin/rg"},
			wantCalls: 1,
			wantForce: true,
		},
		{
			name:      "two-calls",
			script:    []string{`rm -f $HOME/.pi/agent/bin/fd`, `rm -f ~/.pi/agent/bin/rg`},
			wantFiles: []string{"~/.pi/agent/bin/fd", "~/.pi/agent/bin/rg"},
			wantCalls: 2,
			wantForce: true,
		},
		{
			name:      "a-redirection-after-the-operands",
			script:    []string{`rm -f ~/.pi/agent/bin/fd 2>/dev/null`},
			wantFiles: []string{"~/.pi/agent/bin/fd"},
			wantCalls: 1,
			wantForce: true,
		},
		{
			name:      "no-force",
			script:    []string{`rm ~/.pi/agent/bin/fd`},
			wantFiles: []string{"~/.pi/agent/bin/fd"},
			wantCalls: 1,
		},
		{
			name:      "a-recursive-call",
			script:    []string{`rm -rf ~/.pi/agent/bin`},
			wantCalls: 1,
			wantForce: true,
			wantRec:   true,
		},
		{
			name:      "another-variable",
			script:    []string{`rm -f "${PI_BIN}/fd"`},
			wantCalls: 1,
			wantForce: true,
		},
		{
			name:      "a-glob",
			script:    []string{`rm -f ${HOME}/.pi/agent/bin/*`},
			wantCalls: 1,
			wantForce: true,
		},
		{
			name:   "a-comment",
			script: []string{`# rm -f ~/.pi/agent/bin/fd`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			template := "provision:\n  - mode: user\n    script: |\n"
			for _, line := range tc.script {
				template += "      " + line + "\n"
			}

			calls := removeCalls(provisionScripts(t, template))

			if len(calls) != tc.wantCalls {
				t.Fatalf("removeCalls(%s) reads %d `rm` calls, want %d: the flags and files this test pins are read off the calls it finds, so one it misses is a row that passes without looking at what the line does (issue #800)",
					strings.Join(tc.script, "; "), len(calls), tc.wantCalls)
			}

			var got []string

			for _, call := range calls {
				got = append(got, call.binaries...)

				if call.force != tc.wantForce {
					t.Errorf("removeCalls(%s) reports force %t, want %t: the check below only accepts a call that force-removes pi's copies (issue #800)", strings.Join(tc.script, "; "), call.force, tc.wantForce)
				}

				if call.recursive != tc.wantRec {
					t.Errorf("removeCalls(%s) reports recursive %t, want %t: a recursive call removes far more than pi's two copies, which the check below must never accept (issue #800)", strings.Join(tc.script, "; "), call.recursive, tc.wantRec)
				}
			}

			if diff := cmp.Diff(tc.wantFiles, got); diff != "" {
				t.Errorf("removeCalls(%s) removes, as -want +got:\n%s", strings.Join(tc.script, "; "), diff)
			}
		})
	}
}

// TestSymbolicLinkOperands pins how this file reads an `ln` line of the template, so the check below accepts every
// spelling a step may write the symlink in and none that creates no symbolic link at all: a hard link, a call
// without its operands, or a symlink to another target is no fd on the PATH.
func TestSymbolicLinkOperands(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		args     []string // the call's words after `ln`
		wantOK   bool
		wantJust string // the target and the link, space-separated, when the call is a symbolic link
	}{
		{name: "-s", args: []string{"-s", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "-sf", args: []string{"-sf", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "-sfn", args: []string{"-sfn", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "--symbolic", args: []string{"--symbolic", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "--force-before-the-flag", args: []string{"-f", "-s", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "a-redirection-after-the-operands", args: []string{"-sf", "/usr/bin/fdfind", "/usr/local/bin/fd", "2>/dev/null"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "a-hard-link", args: []string{"/usr/bin/fdfind", "/usr/local/bin/fd"}},
		{name: "a-force-flag-alone", args: []string{"-f", "/usr/bin/fdfind", "/usr/local/bin/fd"}},
		{name: "one-operand", args: []string{"-sf", "/usr/local/bin/fd"}},
		{name: "three-operands", args: []string{"-sf", "/usr/bin/fdfind", "/usr/local/bin/fd", "/usr/local/bin/another"}},
		{name: "no-operand", args: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			target, link, ok := symbolicLinkOperands(tc.args)
			if ok != tc.wantOK {
				t.Fatalf("symbolicLinkOperands(%q) reported a symbolic link: %t, want %t: the check below reads a step's `ln` line with this rule, so a spelling it misreads pins nothing about the VM's fd (issue #800)", tc.args, ok, tc.wantOK)
			}

			if got := target + " " + link; ok && got != tc.wantJust {
				t.Errorf("symbolicLinkOperands(%q) = %q, want %q: the target is the command's first operand and the link its second (issue #800)", tc.args, got, tc.wantJust)
			}
		})
	}
}

// TestLimaTemplateInstallsFdFromAPT pins issue #800's first half in dev/lima.yaml: the package list its system step
// hands apt-get install names Ubuntu's fd-find, and a system provision step at the place of the `apt-get install`
// that installs that list - or later - links /usr/local/bin/fd to the package's /usr/bin/fdfind. Together they put
// an fd of the template's own on the PATH before any pi starts, so pi neither downloads an unpinned binary of its
// own nor finds a stale one of its own (the removal test below).
func TestLimaTemplateInstallsFdFromAPT(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))
	lists := aptPackageLists(scripts)

	// The list that installs the package: the one whose words hold fd-find as a package name of its own, so a
	// name that only spells it inside another one (fd-find-db) is no install of it.
	installing := slices.IndexFunc(lists, func(l aptPackageList) bool {
		return slices.Contains(l.packages, fdPackage)
	})

	t.Run("the-apt-package-list-names-fd-find", func(t *testing.T) {
		t.Parallel()

		if len(lists) == 0 {
			t.Fatalf("%s's provisioning assigns no pkgs=\"...\" list, so nothing shows which packages apt installs and this test pins nothing (issue #800)", limaTemplateRepoPath)
		}

		if installing >= 0 {
			return
		}

		var found []string
		for _, l := range lists {
			found = append(found, "pkgs=\""+strings.Join(l.packages, " ")+"\" at "+describePlace(scripts, l.place))
		}

		t.Fatalf("%s's apt package lists never name %q as a package: pi then finds no fd on the PATH at its start, downloads fd-v<version>-<arch>-unknown-linux-musl.tar.gz from GitHub into ~/.pi/agent/bin/ itself - a binary outside everything this template pins and checks, with no version, no SHA-256 and no Renovate comment - and the tester's and the reviewer's pi race on that one directory (issue #800). The lists are:\n  %s",
			limaTemplateRepoPath, fdPackage, strings.Join(found, "\n  "))
	})

	t.Run("a-step-links-fd-to-the-packages-binary", func(t *testing.T) {
		t.Parallel()

		var linking []symbolicLink

		for _, link := range symbolicLinks(scripts) {
			if link.target == fdPackageBinary && link.link == fdLinkPath {
				linking = append(linking, link)
			}
		}

		if len(linking) == 0 {
			var found []string
			for _, link := range symbolicLinks(scripts) {
				found = append(found, "ln -s "+link.target+" "+link.link+" at "+describePlace(scripts, link.place))
			}

			if len(found) == 0 {
				found = append(found, "the provisioning runs no `ln -s` at all")
			}

			t.Fatalf("%s's provisioning never runs `ln -s %s %s`: Ubuntu's %s package installs its binary as %s and puts no fd on the PATH, so a pi that looks for a binary named fd alone - 1.7.0 is not one today, but fd is its first candidate name, and a later pi may drop fdfind - finds none there and may download its own unpinned copy into ~/.pi/agent/bin/ (issue #800). The provisioning's symlinks are:\n  %s",
				limaTemplateRepoPath, fdPackageBinary, fdLinkPath, fdPackage, fdPackageBinary, strings.Join(found, "\n  "))
		}

		// The link is made by a system step, after the `apt-get install` that installs the package: a user step can
		// write nothing under /usr/local/bin, and a link made before the install points at a file that is not there.
		for _, link := range linking {
			if mode := scripts[link.place.step].mode; mode != "system" {
				t.Errorf("%s's symlink %s is made in a provision step whose mode is %q, at %s, want system: /usr/local/bin is root's, so a user step cannot create the link and the VM's fd stays absent (issue #800)",
					limaTemplateRepoPath, fdLinkPath, mode, describePlace(scripts, link.place))
			}
		}

		if installing < 0 {
			t.Fatalf("%s links %s to %s but installs no %q package for it, so the link points at a binary the VM never gets (issue #800)", limaTemplateRepoPath, fdLinkPath, fdPackageBinary, fdPackage)
		}

		install, ok := aptInstallOfList(scripts, lists[installing])
		if !ok {
			t.Fatalf("%s assigns pkgs=\"%s\" at %s but runs no `apt-get install` in that step after it, so nothing installs %s: the link then points at a %s that never appears (issue #800)",
				limaTemplateRepoPath, strings.Join(lists[installing].packages, " "), describePlace(scripts, lists[installing].place), fdPackage, fdPackageBinary)
		}

		for _, link := range linking {
			if !before(install, link.place) {
				t.Errorf("%s's symlink %s, at %s, comes before the `%s` that installs %s, at %s: the link then points at a %s that does not exist yet, and only the second provisioning run - if apt ran before it - gives the VM its fd (issue #800)",
					limaTemplateRepoPath, fdLinkPath, describePlace(scripts, link.place), strings.Join(aptGetCall(install.text), " "), fdPackage, describePlace(scripts, install), fdPackageBinary)
			}
		}
	})
}

// TestPiAgentBinPath pins how this file reads the path of an `rm` operand, so the check below fails a step that only
// looks like it removes pi's copies: through a variable other than the home directory, a glob that may match
// anything, or a path outside the directory pi checks before the PATH.
func TestPiAgentBinPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		operand string
		want    string // the file the operand names, as ~/.pi/agent/bin/<name>, empty when it names none
	}{
		{name: "the-home-variable", operand: "$HOME/.pi/agent/bin/fd", want: "~/.pi/agent/bin/fd"},
		{name: "the-braced-home-variable", operand: "${HOME}/.pi/agent/bin/fd", want: "~/.pi/agent/bin/fd"},
		{name: "a-tilde", operand: "~/.pi/agent/bin/rg", want: "~/.pi/agent/bin/rg"},
		{name: "a-double-quoted-braced-home-variable", operand: `"${HOME}/.pi/agent/bin/rg"`, want: "~/.pi/agent/bin/rg"},
		{name: "another-binary-in-that-directory", operand: "${HOME}/.pi/agent/bin/other", want: "~/.pi/agent/bin/other"},
		{name: "another-variable", operand: "${PI_BIN}/fd"},
		{name: "an-absolute-path", operand: "/home/agent/.pi/agent/bin/fd"},
		{name: "a-glob-in-the-directory", operand: "${HOME}/.pi/agent/bin/*"},
		{name: "a-glob-for-the-name", operand: "~/.pi/agent/bin/f?"},
		{name: "the-directory-itself", operand: "${HOME}/.pi/agent/bin/"},
		{name: "a-file-beside-the-directory", operand: "${HOME}/.pi/agent/settings.json"},
		{name: "a-file-below-the-directory", operand: "${HOME}/.pi/agent/bin/sub/fd"},
		{name: "no-operand", operand: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := piAgentBinPath(tc.operand)
			if got != tc.want || ok != (tc.want != "") {
				t.Errorf("piAgentBinPath(%q) = %q, %t, want %q, %t: the check below reads a step's `rm` operands with this rule, so a spelling it misreads pins nothing about the VM's pi directories (issue #800)",
					tc.operand, got, ok, tc.want, tc.want != "")
			}
		})
	}
}

// TestLimaTemplateRemovesPisDownloadedBinaries pins issue #800's second half in dev/lima.yaml: pi 1.7.0 checks
// ~/.pi/agent/bin before the PATH, so a binary it once downloaded unpinned keeps shadowing apt's fd-find and
// ripgrep - the template's later fd-find and the symlink change nothing for it. A user-mode provisioning step
// force-removes both, and Lima runs that step at every boot of a VM created from this template, so no such VM keeps
// a copy. A VM created before the step keeps its own until it is rebuilt (make vm-delete vm-create) or the files are
// removed by hand, because Lima copies the template into the instance only when it creates it.
func TestLimaTemplateRemovesPisDownloadedBinaries(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))

	removed := map[string]bool{} // the file, and whether a user-mode step force-removes it
	var nearMisses []string

	for _, call := range removeCalls(scripts) {
		if len(call.binaries) == 0 {
			continue
		}

		mode := scripts[call.place.step].mode

		switch {
		case mode != "user":
			nearMisses = append(nearMisses, "an `rm` in a step of mode "+strconv.Quote(mode)+", at "+describePlace(scripts, call.place))
		case call.recursive:
			nearMisses = append(nearMisses, "a recursive `rm`, at "+describePlace(scripts, call.place))
		case !call.force:
			nearMisses = append(nearMisses, "an `rm` without -f, at "+describePlace(scripts, call.place))
		default:
			for _, binary := range call.binaries {
				removed[binary] = true
			}
		}
	}

	for _, want := range piShadowedBinaries {
		if removed[want] {
			continue
		}

		found := "the provisioning runs no `rm` that names a file of ~/.pi/agent/bin at all"
		if len(nearMisses) > 0 {
			found = strings.Join(nearMisses, "\n  ")
		}

		t.Errorf("%s removes no %s in a user-mode provision step that runs `rm -f`: pi checks ~/.pi/agent/bin before the PATH, so a binary it once downloaded unpinned there keeps winning over apt's fd-find and ripgrep at every later boot of a VM created from this template, however the package list changes (issue #800). The calls that come close are:\n  %s",
			limaTemplateRepoPath, want, found)
	}
}
