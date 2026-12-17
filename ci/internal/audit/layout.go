package audit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/timothymamo/shift2eu/ci/internal/shellgate"
)

// The audit directory's paths, relative to the root that stands in for /
// (ADR 0040, "The audit directory"). workDir must agree with the work area
// shellgate.TokenAbsenceCommand writes out (/srv/audit/work/nonexistent/),
// which the leaf cannot derive from here without importing the library:
// TestShellGateLeafMatchesTheLayout holds the two equal.
const (
	auditDir    = "srv/audit"
	checkoutDir = auditDir + "/checkout"
	checksDir   = auditDir + "/checks"
	workDir     = auditDir + "/work"
	workTmpDir  = workDir + "/tmp"
	// preflightCwdDir and auditCwdDir are the working directories of the
	// preflight's session and of the audit's, siblings of the work area:
	// under the subprocess environment scrub, Claude Code 2.1.332 creates
	// empty placeholder files and directories in the directory it starts in
	// and leaves them there, so they stay out of the checked work area, and
	// the CLI reads its working directory at session start (a CLAUDE.md
	// there is loaded), so nothing the preflight's session leaves reaches
	// the audit's (issues #615, #614).
	preflightCwdDir = auditDir + "/cwd-preflight"
	auditCwdDir     = auditDir + "/cwd-audit"
	stateDir        = auditDir + "/state"
	homeDir         = stateDir + "/home"
	stateTmpDir     = stateDir + "/tmp"
	stateBinDir     = stateDir + "/bin"
	stateOutDir     = stateDir + "/out"
	binDir          = auditDir + "/bin"
	// wrapperPath is binDir + "/audit-exec", named once in shellgate, so the
	// layout, the plan and the shell gate read one path (issue #1047).
	wrapperPath = shellgate.WrapperPath
	// gatePath is the shell gate, the PreToolUse hook the audit's settings
	// run before every Bash call (issue #1047).
	gatePath = binDir + "/audit-gate"
	// toolsDir holds the model job's own programs, installed by the
	// model-free step root-owned with mode 0555 and run by their paths there
	// (ADR 0040, issues #614 and #627).
	toolsDir   = auditDir + "/tools"
	claudePath = stateBinDir + "/claude"
	resultPath = workDir + "/result.json"
)

// wrapperMode is the wrapper's one mode: runnable and readable by all,
// writable by nobody.
const wrapperMode fs.FileMode = 0o555

// writeBits are the permission bits that let anyone write.
const writeBits fs.FileMode = 0o222

// under returns rel, a slash-separated path of the layout, under root.
func under(root, rel string) string {
	return filepath.Join(root, filepath.FromSlash(rel))
}

// dirRule is what the layout holds of one directory.
type dirRule struct {
	path string
	// readOnly is a directory no one may write to.
	readOnly bool
	// entries, when non-nil, are the only names the directory may hold.
	entries []string
	// complete makes entries also the names the directory must hold, each a
	// regular file without a write bit.
	complete bool
}

// layoutDirs are the audit directory's directories, parents first. Each is
// checked as an entry (Lstat), so a symbolic link anywhere in the layout is
// refused rather than followed.
var layoutDirs = []dirRule{
	{path: "srv"},
	{path: auditDir},
	{path: checkoutDir, readOnly: true},
	{path: checksDir, readOnly: true},
	{path: workDir, entries: []string{"tmp"}},
	{path: workTmpDir, entries: []string{}},
	{path: preflightCwdDir, entries: []string{}},
	{path: auditCwdDir, entries: []string{}},
	{path: stateDir},
	{path: homeDir, entries: []string{}},
	{path: stateTmpDir, entries: []string{}},
	{path: stateBinDir},
	{path: stateOutDir},
	{path: binDir, readOnly: true, entries: []string{"audit-exec", "audit-gate"}},
	{path: toolsDir, readOnly: true, entries: []string{"age", "auditrun", "auditpublish"}, complete: true},
}

// CheckLayout checks that the audit directory under root is laid out as ADR
// 0040 gives it: every directory a directory and no symbolic link, the
// checkout copy and the checks' results without a write bit anywhere in them,
// without an entry other than a directory, a regular file or a link, and
// without a link that leaves its own tree, the checkout copy's .git a
// directory whose config and config.worktree, each if there, hold only the
// keys of their allow lists in lines of the forms git writes (checkGitConfig)
// and which holds no commondir or gitdir, the work area
// holding only its empty tmp/, the sessions' working directories
// cwd-preflight/ and cwd-audit/ empty, the state area's home/ and tmp/ empty,
// bin/
// without a write bit and holding the wrapper and the shell gate alone, each a
// regular file of mode 0555 (the gate when it is there), and tools/ without a write bit and holding
// exactly age, auditrun and auditpublish, each a regular file without a
// write bit (issue #627). It creates nothing: a missing path is
// the model-free step that did not run. The wrapper's owner (root) is the
// model-free step's `sudo install -o root`; this check holds its mode.
func CheckLayout(root string) error {
	for _, dir := range layoutDirs {
		if err := checkDir(under(root, dir.path), dir); err != nil {
			return err
		}
	}

	info, err := os.Lstat(under(root, wrapperPath))
	if err != nil {
		return fmt.Errorf("the audit directory: the wrapper %s: %w", wrapperPath, err)
	}

	if !info.Mode().IsRegular() || info.Mode().Perm() != wrapperMode {
		return fmt.Errorf("the audit directory: the wrapper %s is %s, want a regular file of mode %s", wrapperPath, info.Mode(), wrapperMode)
	}

	// The shell gate (issue #1047) is held to the wrapper's mode when it is
	// there. Its absence is not this check's: the hook's onFailure "block"
	// refuses every Bash call then, and the preflight's probe 7 fails on its
	// positive call.
	if info, err := os.Lstat(under(root, gatePath)); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != wrapperMode {
			return fmt.Errorf("the audit directory: the shell gate %s is %s, want a regular file of mode %s", gatePath, info.Mode(), wrapperMode)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the audit directory: the shell gate %s: %w", gatePath, err)
	}

	for _, tree := range []string{checkoutDir, checksDir} {
		if err := checkReadOnlyTree(under(root, tree)); err != nil {
			return fmt.Errorf("the audit directory: %s: %w", tree, err)
		}
	}

	return checkGitConfig(under(root, checkoutDir))
}

// checkReadOnlyTree walks the tree at top, no link followed (WalkDir's Lstat
// semantics), and refuses any entry with a write bit, any entry that is not a
// directory, a regular file or a symbolic link (a FIFO, a socket, a device),
// and any symbolic link that is absolute or does not resolve - every link of
// its chain followed - to a path inside the tree.
func checkReadOnlyTree(top string) error {
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return fmt.Errorf("resolve the tree: %w", err)
	}

	return filepath.WalkDir(top, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		if info.Mode()&fs.ModeSymlink != 0 {
			return checkTreeLink(realTop, path)
		}

		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("%s is %s, want a directory, a regular file or a link inside the tree: %w", path, info.Mode().Type(), errLayout)
		}

		if info.Mode().Perm()&writeBits != 0 {
			return fmt.Errorf("%s has a write bit (%s): %w", path, info.Mode().Perm(), errLayout)
		}

		return nil
	})
}

// checkTreeLink refuses the symbolic link at path unless it is relative and
// resolves to a path that exists inside realTop.
func checkTreeLink(realTop, path string) error {
	target, err := os.Readlink(path)
	if err != nil {
		return fmt.Errorf("read the link %s: %w", path, err)
	}

	if filepath.IsAbs(target) {
		return fmt.Errorf("%s is an absolute link: %w", path, errLayout)
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%s does not resolve: %w", path, errLayout)
	}

	rel, err := filepath.Rel(realTop, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s resolves outside its tree: %w", path, errLayout)
	}

	return nil
}

// errLayout is a path of the audit directory that is not as laid out.
var errLayout = errors.New("not as laid out")

// checkDir checks one directory of the layout at path.
func checkDir(path string, rule dirRule) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("the audit directory: %w", err)
	}

	if !info.IsDir() {
		return fmt.Errorf("the audit directory: %s is %s, want a directory: %w", rule.path, info.Mode().Type(), errLayout)
	}

	if rule.readOnly && info.Mode().Perm()&writeBits != 0 {
		return fmt.Errorf("the audit directory: %s has a write bit (%s): %w", rule.path, info.Mode().Perm(), errLayout)
	}

	if rule.entries == nil {
		return nil
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Errorf("the audit directory: %w", err)
	}

	for _, entry := range entries {
		if !slices.Contains(rule.entries, entry.Name()) {
			return fmt.Errorf("the audit directory: %s holds %q: %w", rule.path, entry.Name(), errLayout)
		}
	}

	if rule.complete {
		return checkRequiredFiles(path, rule)
	}

	return nil
}

// checkRequiredFiles refuses a directory at path that lacks one of rule's
// entries, or whose entry is not a regular file or has a write bit: each is a
// program the run reaches for by its path there.
func checkRequiredFiles(path string, rule dirRule) error {
	for _, name := range rule.entries {
		rel := rule.path + "/" + name

		info, err := os.Lstat(filepath.Join(path, name))
		if err != nil {
			return fmt.Errorf("the audit directory: %s: %w", rel, err)
		}

		if !info.Mode().IsRegular() || info.Mode().Perm()&writeBits != 0 {
			return fmt.Errorf("the audit directory: %s is %s, want a regular file without a write bit: %w", rel, info.Mode(), errLayout)
		}
	}

	return nil
}

// managedSettingsPaths are the paths the CLI loads a managed policy from, the
// directory itself in each case, relative to the root.
var managedSettingsPaths = []string{
	"etc/claude-code",
	"Library/Application Support/ClaudeCode",
}

// CheckManagedSettings refuses a root that holds a Claude Code managed-settings
// path: /etc/claude-code or, though the runner is Linux, /Library/Application
// Support/ClaudeCode, each checked with Lstat so a symbolic link counts whether
// or not its target exists. A path that cannot be checked is refused too.
func CheckManagedSettings(root string) error {
	for _, rel := range managedSettingsPaths {
		_, err := os.Lstat(under(root, rel))

		switch {
		case err == nil:
			return fmt.Errorf("managed settings: %s exists, and its policy would override the audit's settings (ADR 0040)", rel)
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("managed settings: %s cannot be checked: %w", rel, err)
		}
	}

	return nil
}
