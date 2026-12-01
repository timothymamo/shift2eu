// Pins that the VM gets `fd` from Ubuntu's apt packages, so pi finds it on the PATH and never downloads its own
// copy (issue #800). When pi finds no `fd`, it fetches fd-v<version>-<arch>-unknown-linux-musl.tar.gz from GitHub
// and extracts it into ~/.pi/agent/bin/. That binary is outside everything dev/lima.yaml pins and checks - no
// version, no SHA-256, no Renovate comment - and every later pi start of the tester and the reviewer (ADR 0054)
// runs it. On 2026-12-01 the tester's and the reviewer's pi started at the same moment, both downloaded it, and
// one pane printed "fd not found. Downloading..." and a failed extract. `ripgrep` has no such gap: the VM
// installs it with apt, so pi finds it on the PATH.
//
// The fix is apt's: Ubuntu's package is fd-find, and it installs the binary as fdfind (there is no /usr/bin/fd, as
// the Debian package's conflict with the unrelated `fd` tool of the 1990s left the name to the alternatives
// system), so the VM needs both - the package in the list its system step installs, and a /usr/local/bin/fd
// symlink to /usr/bin/fdfind, which is the name pi looks for on the PATH.
//
// This file reads dev/lima.yaml only: what a step does with the files it writes is limaaptstep_test.go's.
package devenv_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	// fdPackage is Ubuntu's package that provides fd, and the name apt installs it by. Its binary is not `fd`:
	// the package installs fdfind, which is why the VM needs the symlink below as well as the package.
	fdPackage = "fd-find"
	// fdPackageBinary is where fdPackage's own binary lands, and what the VM's `fd` must point at.
	fdPackageBinary = "/usr/bin/fdfind"
	// fdLinkPath is the `fd` on the PATH that pi looks up before it downloads its own unpinned copy: /usr/local/bin
	// comes before apt's /usr/bin on the VM's PATH, so the symlink there is the one pi finds (issue #800).
	fdLinkPath = "/usr/local/bin/fd"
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
		{name: "--s", args: []string{"-s", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "--sf", args: []string{"-sf", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
		{name: "--sfn", args: []string{"-sfn", "/usr/bin/fdfind", "/usr/local/bin/fd"}, wantOK: true, wantJust: "/usr/bin/fdfind /usr/local/bin/fd"},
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

// TestLimaTemplateInstallsFdFromAPT pins issue #800's fix in dev/lima.yaml: the package list its system step hands
// apt-get install names Ubuntu's fd-find, and a provision step at that list's place - or later - links
// /usr/local/bin/fd to the package's /usr/bin/fdfind. Together they put an fd of the template's own on the PATH
// before any pi starts, so pi never downloads an unpinned binary of its own and two pi starts never race on one.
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

			t.Fatalf("%s's provisioning never runs `ln -s %s %s`: Ubuntu's %s package installs its binary as %s and puts no fd on the PATH, so pi - which looks for a binary named fd - still finds none and downloads its own unpinned copy into ~/.pi/agent/bin/ (issue #800). The provisioning's symlinks are:\n  %s",
				limaTemplateRepoPath, fdPackageBinary, fdLinkPath, fdPackage, fdPackageBinary, strings.Join(found, "\n  "))
		}

		// The link is made after apt installs the package, or it points at a binary that is not there yet.
		if installing < 0 {
			t.Fatalf("%s links %s to %s but installs no %q package for it, so the link points at a binary the VM never gets (issue #800)", limaTemplateRepoPath, fdLinkPath, fdPackageBinary, fdPackage)
		}

		for _, link := range linking {
			if !before(lists[installing].place, link.place) {
				t.Errorf("%s's symlink %s, at %s, comes before the package list that installs %s, at %s: the link then points at a %s that does not exist yet, and only the second provisioning run - if apt ran before it - gives the VM its fd (issue #800)",
					limaTemplateRepoPath, fdLinkPath, describePlace(scripts, link.place), fdPackage, describePlace(scripts, lists[installing].place), fdPackageBinary)
			}
		}
	})
}
