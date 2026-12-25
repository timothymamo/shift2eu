package check

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// The GNU coreutils on ubuntu-26.04 (issue #577 sections 1 and 2, ADR 0040).
// Ubuntu 26.04 makes uutils' Rust coreutils the default /usr/bin/<tool>, and
// installs GNU's beside them as /usr/bin/gnu<tool> (the gnu-coreutils
// package). ci/auditexec's option analysis is GNU's, and so are the jobs'
// scripts, so every job calls a coreutil by its /usr/bin/gnu<tool> path alone,
// and its first step, after its checkout, checks that each such path is GNU
// coreutils' own: the package dpkg says owns it, no link to another path, and
// its --version's first line. The step checks /usr/bin/gnureadlink first, since
// it reads the other paths with it.

// The tools each job's "Check the GNU coreutils" step checks, its loop's list:
// every coreutil the job's run: scripts call (auditGNUPaths refuses one not on
// it), readlink for the step's own path check, and in the model job the
// wrapper's (auditWrapperGNUTools) and true, for its sudo check.
var (
	auditChecksGNUTools  = strings.Fields("basename cat chmod cp cut dirname head install ln mkdir readlink rm seq sha256sum sort tail timeout touch tr wc")
	auditModelGNUTools   = strings.Fields("base64 cat chmod chown cp cut head id install ln ls mkdir od readlink rm sha256sum sort stat tail timeout tr true uniq wc")
	auditPublishGNUTools = strings.Fields("install ls mkdir readlink rm sha256sum")
	// auditWrapperGNUTools are the coreutils ci/auditexec runs, by their
	// /usr/bin/gnu<tool> paths (its run.go table): the model job checks
	// them all, since the model session runs them through the wrapper.
	auditWrapperGNUTools = strings.Fields("sha256sum base64 od cat head tail wc sort uniq cut tr")
)

// auditCoreutils are GNU coreutils' programs. A run: script calls each by its
// /usr/bin/gnu<tool> path alone; auditShellBuiltins, run bare, are bash's own.
var (
	auditCoreutils = strings.Fields("arch b2sum base32 base64 basename basenc cat chcon chgrp chmod chown chroot cksum comm cp csplit cut " +
		"date dd df dir dircolors dirname du echo env expand expr factor false fmt fold groups head hostid id install join kill " +
		"link ln logname ls md5sum mkdir mkfifo mknod mktemp mv nice nl nohup nproc numfmt od paste pathchk pinky pr printenv " +
		"printf ptx pwd readlink realpath rm rmdir runcon seq sha1sum sha224sum sha256sum sha384sum sha512sum shred shuf sleep " +
		"sort split stat stdbuf stty sum sync tac tail tee test timeout touch tr true truncate tsort tty uname unexpand uniq " +
		"unlink users vdir wc who whoami yes")
	auditShellBuiltins = strings.Fields("echo printf test [ true false pwd kill")
)

// auditGNUPrefix is the path every coreutil is called by.
const auditGNUPrefix = "/usr/bin/gnu"

// gnuCheckScript is a job's GNU coreutils check, line by line: /usr/bin/gnureadlink
// first, then every tool of the list.
func gnuCheckScript(title string, tools []string) []string {
	return []string{
		`set -euo pipefail`,
		`/usr/bin/dpkg-query -S /usr/bin/gnureadlink | /usr/bin/grep -x 'gnu-coreutils: /usr/bin/gnureadlink' >/dev/null`,
		`version="$(/usr/bin/gnureadlink --version)"`,
		`case "${version%%$'\n'*}" in`,
		`  *"(GNU coreutils)"*) ;;`,
		`  *)`,
		`    echo "::error title=` + title + `::/usr/bin/gnureadlink is not GNU coreutils' (ADR 0040): see runbook step 11"`,
		`    exit 1`,
		`    ;;`,
		`esac`,
		gnuCheckLoop(tools),
		`  /usr/bin/dpkg-query -S "/usr/bin/gnu${tool}" | /usr/bin/grep -x "gnu-coreutils: /usr/bin/gnu${tool}" >/dev/null`,
		`  resolved="$(/usr/bin/gnureadlink -f "/usr/bin/gnu${tool}")"`,
		`  if [ "${resolved}" != "/usr/bin/gnu${tool}" ]; then`,
		`    echo "::error title=` + title + `::/usr/bin/gnu${tool} is not its own path: see runbook step 11"`,
		`    exit 1`,
		`  fi`,
		`  version="$(/usr/bin/gnu${tool} --version)"`,
		`  case "${version%%$'\n'*}" in`,
		`    *"(GNU coreutils)"*) ;;`,
		`    *)`,
		`      echo "::error title=` + title + `::/usr/bin/gnu${tool} is not GNU coreutils' (ADR 0040): see runbook step 11"`,
		`      exit 1`,
		`      ;;`,
		`  esac`,
		`done`,
	}
}

// gnuCheckLoop is the for header of a job's GNU coreutils check.
func gnuCheckLoop(tools []string) string {
	return "for tool in " + strings.Join(tools, " ") + "; do"
}

// auditGNULoopLine reports whether a trimmed line is the loop header of a
// job's GNU coreutils check, which names the tools it checks as words.
func auditGNULoopLine(trimmed string) bool {
	for _, tools := range [][]string{auditChecksGNUTools, auditModelGNUTools, auditPublishGNUTools} {
		if trimmed == gnuCheckLoop(tools) {
			return true
		}
	}

	return false
}

// gnuCheckStep is a job's "Check the GNU coreutils" step: closed, pinned
// line by line, /usr/bin/gnureadlink checked before the loop that reads the
// other paths with it. The model job's runs under the privileged shell.
func gnuCheckStep(title string, tools []string, privileged bool) auditStep {
	readlinkFirst := command(regexp.QuoteMeta(`version="$(/usr/bin/gnureadlink --version)"`),
		`the check of /usr/bin/gnureadlink itself, first: the loop reads every other /usr/bin/gnu<tool> path with gnureadlink -f, so it is checked before the loop (issue #577, ADR 0040)`)
	loop := command(regexp.QuoteMeta(gnuCheckLoop(tools)), `the loop over the job's /usr/bin/gnu<tool> paths (`+gnuCheckLoop(tools)+`)`)

	return auditStep{
		name:            auditCoreutilsStep,
		privilegedShell: privileged,
		closed:          true,
		minutes:         5,
		envNames:        []string{},
		envShaped:       true,
		runs:            []auditCommand{readlinkFirst, loop},
		order:           []auditCommand{readlinkFirst, loop},
		script:          gnuCheckScript(title, tools),
	}
}

// The bubblewrap AppArmor lines (issue #577 section 3, ADR 0040): Ubuntu's
// bwrap-userns-restrict profile, which 26.04 loads, confines /usr/bin/bwrap
// with its own child profile unpriv_bwrap; it is removed first and disabled
// (its link in /etc/apparmor.d/disable, so a later reload of the policy
// leaves it out), then ours is loaded unchanged. The guard holds by name and
// by behaviour, not by the profiles' attach files, which the 26.04 kernel
// (7.0) prints as <unknown>: the loaded profiles' list, read as root, names
// shift2eu-audit-bwrap exactly once and no bwrap or unpriv_bwrap, in the
// root policy or as any profile's child (parent//child), whole names only
// (a profile in another namespace, such as Ubuntu's always-loaded
// :glycin:bwrap, passes: the label check catches one that would confine
// bubblewrap);
// bubblewrap run as the runner user reports its own AppArmor label as
// shift2eu-audit-bwrap (unconfined), the mode our profile's
// flags=(unconfined) gives; and the kernel still restricts unprivileged user
// namespaces. The guard runs again, just before the hardening step, as its
// own step: a reload between them would bring Ubuntu's profile back.
const (
	auditBwrapRemove  = `/usr/bin/sudo /usr/sbin/apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict`
	auditBwrapDisable = `/usr/bin/sudo /usr/bin/gnuln -sf /etc/apparmor.d/bwrap-userns-restrict /etc/apparmor.d/disable/bwrap-userns-restrict`
	auditBwrapLoad    = `/usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor`
	// auditBwrapProfilesPath is the kernel's list of the loaded profiles,
	// one "name (mode)" line each, a child as parent//child.
	auditBwrapProfilesPath      = `/sys/kernel/security/apparmor/profiles`
	auditBwrapProfilesRead      = `if ! profiles="$(/usr/bin/sudo /usr/bin/gnucat ` + auditBwrapProfilesPath + `)"; then`
	auditBwrapRefusedNames      = `bwrap|unpriv_bwrap|*//unpriv_bwrap|*//bwrap)`
	auditBwrapNameCheck         = `if [ "${name}" = "shift2eu-audit-bwrap" ]; then`
	auditBwrapLabel             = `label="$(/usr/bin/bwrap --unshare-all --die-with-parent --ro-bind / / /usr/bin/gnucat /proc/self/attr/apparmor/current)"`
	auditBwrapLabelCheck        = `if [ "${label}" != "shift2eu-audit-bwrap (unconfined)" ]; then`
	auditBwrapSysctl            = `if [ "$(/usr/bin/sudo /usr/bin/gnucat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)" != "1" ]; then`
	auditBwrapReassertStep      = "Re-assert the bubblewrap AppArmor guard"
	auditBwrapLoadStep          = "Load the AppArmor profile for bubblewrap"
	auditBubblewrapVersionCheck = `[ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`
	auditSocatVersionCheck      = `[ "$(/usr/bin/dpkg-query -W -f='${Version}' socat)" = "${SOCAT_VERSION}" ]`
	// auditCheckoutDirLine creates the audit checkout's directory, the copy
	// step's one sudo line.
	auditCheckoutDirLine = auditSudo + `/usr/bin/gnuinstall -d -o "$(/usr/bin/gnuid -u)" -g "$(/usr/bin/gnuid -g)" -m 0755 /srv/audit/checkout`
)

// auditBwrapGuard is the guard, line by line, as both steps run it.
var auditBwrapGuard = []string{
	auditBwrapProfilesRead,
	`  echo "::error title=Audit model::the loaded AppArmor profiles could not be read: see runbook step 10"`,
	`  exit 1`,
	`fi`,
	`if [ -z "${profiles}" ]; then`,
	`  echo "::error title=Audit model::no AppArmor profile is loaded, want shift2eu-audit-bwrap alone: see runbook step 10"`,
	`  exit 1`,
	`fi`,
	`seen=""`,
	`while IFS= read -r line; do`,
	`  [ -n "${line}" ] || continue`,
	`  name="${line%% *}"`,
	`  case "${name}" in`,
	`    ` + auditBwrapRefusedNames,
	`      echo "::error title=Audit model::the AppArmor profile ${name} is still loaded: see runbook step 10"`,
	`      exit 1`,
	`      ;;`,
	`  esac`,
	`  ` + auditBwrapNameCheck,
	`    if [ -n "${seen}" ]; then`,
	`      echo "::error title=Audit model::more than one shift2eu-audit-bwrap profile is loaded: see runbook step 10"`,
	`      exit 1`,
	`    fi`,
	`    seen="${name}"`,
	`  fi`,
	`done <<< "${profiles}"`,
	`if [ -z "${seen}" ]; then`,
	`  echo "::error title=Audit model::no shift2eu-audit-bwrap profile is loaded, want exactly one: see runbook step 10"`,
	`  exit 1`,
	`fi`,
	auditBwrapLabel,
	auditBwrapLabelCheck,
	`  echo "::error title=Audit model::bubblewrap runs under AppArmor label ${label}, want shift2eu-audit-bwrap (unconfined): see runbook step 10"`,
	`  exit 1`,
	`fi`,
	auditBwrapSysctl,
	`  echo "::error title=Audit model::kernel.apparmor_restrict_unprivileged_userns is not 1: see runbook step 10"`,
	`  exit 1`,
	`fi`,
}

// The bwrap steps' commands: the removal and the disable link before the
// load, and the guard's parts, each named where a step lacks it.
var (
	auditBwrapRemoveCmd = command(wholeLine(auditBwrapRemove),
		`apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict, Ubuntu's bwrap profile removed before ours is loaded: its unpriv_bwrap child would otherwise confine bwrap past ours (issue #577 section 3)`)
	auditBwrapDisableCmd = command(wholeLine(auditBwrapDisable),
		auditBwrapDisable+`, Ubuntu's bwrap profile disabled before ours is loaded, so a later reload of the policy leaves it out (issue #577 section 3)`)
	auditBwrapLoadCmd = command(wholeLine(auditBwrapLoad),
		`apparmor_parser -r .github/security-audit/bwrap.apparmor, the audit's own profile, loaded after Ubuntu's is removed`)
	auditBwrapGuardCmds = []auditCommand{
		command(wholeLine(auditBwrapProfilesRead), `the bubblewrap AppArmor guard's read of the loaded profiles' names, as root (`+auditBwrapProfilesRead+`): exactly one profile named shift2eu-audit-bwrap, none named bwrap or unpriv_bwrap (issue #577 section 3)`),
		command(wholeLine(`seen=""`), `the guard's loop over the loaded profiles' names (seen="" and while IFS= read -r line; do ... done <<< "${profiles}")`),
		command(wholeLine(auditBwrapNameCheck), `the guard's whole-name check that exactly one loaded profile is shift2eu-audit-bwrap (`+auditBwrapNameCheck+`)`),
		command(wholeLine(auditBwrapRefusedNames), `the guard's refusal of a loaded bwrap or unpriv_bwrap, in the root policy or as a child (`+auditBwrapRefusedNames+`)`),
		command(wholeLine(auditBwrapLabel), `the guard's behavioural check, as the runner user: `+auditBwrapLabel),
		command(wholeLine(auditBwrapLabelCheck), `the guard's check that bubblewrap runs under the label shift2eu-audit-bwrap (unconfined) (`+auditBwrapLabelCheck+`)`),
		command(wholeLine(auditBwrapSysctl), `the guard's check that kernel.apparmor_restrict_unprivileged_userns is 1`),
	}
)

// auditBwrapLoadSpec and auditBwrapReassertSpec are the two bwrap steps.
func auditBwrapLoadSpec() auditStep {
	return auditStep{
		name:            auditBwrapLoadStep,
		privilegedShell: true,
		closed:          true,
		minutes:         5,
		runs:            append([]auditCommand{auditBwrapRemoveCmd, auditBwrapDisableCmd, auditBwrapLoadCmd}, auditBwrapGuardCmds...),
		order:           []auditCommand{auditBwrapRemoveCmd, auditBwrapDisableCmd, auditBwrapLoadCmd, auditBwrapGuardCmds[0]},
		envNames:        []string{},
		envShaped:       true,
		script:          appArmorScript,
	}
}

func auditBwrapReassertSpec() auditStep {
	return auditStep{
		name:            auditBwrapReassertStep,
		privilegedShell: true,
		closed:          true,
		minutes:         5,
		runs:            auditBwrapGuardCmds,
		envNames:        []string{},
		envShaped:       true,
		script:          bwrapReassertScript,
	}
}

// auditJobGNUTools returns the list a job's GNU check holds, by the job's key.
func auditJobGNUTools(key string) []string {
	switch key {
	case "checks":
		return auditChecksGNUTools
	case "model":
		return auditModelGNUTools
	case "publish":
		return auditPublishGNUTools
	}

	return nil
}

// gnuCoreutils holds a job's run: scripts to the GNU coreutils' paths: every
// coreutil a command position runs, under sudo, timeout, xargs or find -exec
// included, by its /usr/bin/gnu<tool> path, and each such tool one its "Check
// the GNU coreutils" step checks (issue #577 section 2, ADR 0040).
func (a *auditReader) gnuCoreutils(path string, steps []auditParsedStep, key string) {
	tools := auditJobGNUTools(key)
	if tools == nil {
		return
	}

	if key == "model" {
		for _, t := range auditWrapperGNUTools {
			if !slices.Contains(tools, t) {
				a.r.fail("%s: the step %q checks no /usr/bin/gnu%s, which the command wrapper runs (ci/auditexec): want every tool of its table in the model job's list (issue #577, ADR 0040)", path, auditCoreutilsStep, t)
			}
		}
	}

	reported := map[string]bool{}

	for _, s := range steps {
		run, ok := s.keys["run"]
		if !ok {
			continue
		}

		text := yamlBlockText(a, run)
		stepPath := fmt.Sprintf("%s: step %q (line %d)", path, s.name, s.num)

		words, refused := shellCommandWords(text)

		for _, opt := range refused {
			switch opt.kind {
			case refusedSudoDash:
				a.r.fail("%s runs %s, a dash word after sudo's -- or an assignment, where sudo-rs's grammar is unconfirmed, so it cannot tell whether it is an option or the command it runs: want no dash word after sudo's -- or an assignment in the audit's run: scripts, so every coreutil a job runs is read (issue #1096, ADR 0040)",
					stepPath, opt.word)

				continue
			case refusedSudoAssign:
				a.r.fail("%s runs %s, a word with = that is no NAME=value sudo takes as an assignment, so it cannot tell whether sudo reads it as an assignment or as the command it runs: want only NAME=value assignments before sudo's command in the audit's run: scripts, so every coreutil a job runs is read (issue #1096, ADR 0040)",
					stepPath, opt.word)

				continue
			case refusedUnknownOption:
				// Deliberately empty: it leaves the switch for the unknown-option
				// refusal below, which also fails closed on any kind not named here.
			}

			a.r.fail("%s runs %s, an option this check does not know, so it cannot tell whether the next word is the option's value or the command it runs: want only the options it reads past (shellCommandWords), so every coreutil a job runs is read (issue #577, ADR 0040)",
				stepPath, opt.word)
		}

		for _, word := range words {
			name := auditQuoteRemover.Replace(word)

			if tool, ok := strings.CutPrefix(name, auditGNUPrefix); ok {
				if strings.Contains(tool, "$") || slices.Contains(tools, tool) {
					continue
				}

				if !reported["list "+tool] {
					reported["list "+tool] = true
					a.r.fail("%s runs /usr/bin/gnu%s, which the job's step %q does not check: want %s in its loop, %q, so the job never runs a /usr/bin/gnu path that is no GNU coreutil (issue #577, ADR 0040)",
						stepPath, tool, auditCoreutilsStep, tool, gnuCheckLoop(tools))
				}

				continue
			}

			base := name
			for _, dir := range []string{"/usr/bin/", "/bin/"} {
				base = strings.TrimPrefix(base, dir)
			}

			if !slices.Contains(auditCoreutils, base) || (base == name && slices.Contains(auditShellBuiltins, base)) {
				continue
			}

			if key := stepPath + " " + name; !reported[key] {
				reported[key] = true
				a.r.fail("%s runs %s, which on ubuntu-26.04 is uutils' %s, not GNU's: want /usr/bin/gnu%s, the GNU coreutil its step %q checks, since ci/auditexec's option analysis and the scripts are GNU's (issue #577, ADR 0040)",
					stepPath, name, base, base, auditCoreutilsStep)
			}
		}
	}
}

// yamlBlockText returns a run: entry's script, or "" when the reader cannot
// follow it (step reports that).
func yamlBlockText(a *auditReader, run yamlread.Entry) string {
	text, err := yamlread.LiteralBlock(a.r.raw, run)
	if err != nil {
		return ""
	}

	return withoutComments(strings.Split(text, "\n"))
}

// auditWrapperOptions are the options of a wrapper the scanner reads past to
// the command it runs: the short ones that take a value (the rest of their
// cluster or the next word), those that take none, and the long ones that
// take a value (after = or as the next word) and that take none, by name. A
// short option with an optional value, which GNU xargs takes only attached
// (-e, -i, -l), is a flag here: the next word is the command. An option on
// none of the lists fails closed (shellCommandWords).
type auditWrapperOptions struct {
	shortValued, shortFlags string
	longValued, longFlags   []string
}

var (
	// auditSudoOptions are sudo's, sudo(8) 1.9.
	auditSudoOptions = auditWrapperOptions{
		// -h and --host are left out: -h alone is --help, -h host is
		// --host, so the scan cannot tell whether the next word is the
		// host or the command, and fails closed.
		shortValued: "ugpCTrtU",
		shortFlags:  "ABbEHiKknPSsVv",
		longValued:  []string{"user", "group", "prompt", "close-from", "command-timeout", "role", "type", "other-user"},
		longFlags: []string{
			"askpass", "bell", "background", "preserve-env", "set-home", "login", "remove-timestamp",
			"reset-timestamp", "non-interactive", "preserve-groups", "stdin", "shell", "version", "validate",
		},
	}
	// auditXargsOptions are GNU findutils xargs' 4.10.
	auditXargsOptions = auditWrapperOptions{
		shortValued: "adEILnPs",
		shortFlags:  "0eilprtxo",
		longValued:  []string{"arg-file", "delimiter", "max-args", "max-procs", "max-chars", "process-slot-var"},
		longFlags: []string{
			"null", "eof", "replace", "max-lines", "interactive", "no-run-if-empty", "verbose", "exit",
			"open-tty", "show-limits",
		},
	}
)

// wrapperOption reads one word of a wrapper's options: whether the next word
// is this option's value, and false in known when the scanner does not know
// the option.
func (o auditWrapperOptions) wrapperOption(w string) (takesNext, known bool) {
	if long, ok := strings.CutPrefix(w, "--"); ok {
		name, _, hasValue := strings.Cut(long, "=")

		switch {
		case slices.Contains(o.longValued, name):
			return !hasValue, true
		case slices.Contains(o.longFlags, name):
			return false, true
		}

		return false, false
	}

	cluster := w[1:]
	for i := 0; i < len(cluster); i++ {
		c := cluster[i]

		switch {
		case strings.IndexByte(o.shortValued, c) >= 0:
			return i == len(cluster)-1, true
		case strings.IndexByte(o.shortFlags, c) >= 0:
			continue
		}

		return false, false
	}

	return false, cluster != ""
}

// sudoAssignKind is how sudo reads a word before its command.
type sudoAssignKind int

const (
	// sudoNotAssign is no assignment: the word is the command.
	sudoNotAssign sudoAssignKind = iota
	// sudoAssigns is a VAR=value assignment the scanner reads past.
	sudoAssigns
	// sudoAssignUnknown is a word holding = that is no shell name's
	// assignment: sudo may take it as an assignment or as the command, so
	// the scan fails closed there.
	sudoAssignUnknown
)

// auditSudoAssignWord is the only environment assignment this check reads
// past before sudo's command: NAME=value, NAME a shell name. sudo has no
// shell's += or name[i]= forms (issue #1096).
var auditSudoAssignWord = mustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// sudoAssignment classifies a quote-removed word before sudo's command.
// Only NAME=value, NAME a shell name, is an assignment (auditSudoAssignWord):
// FOO+=bar and a[0]=x are none for sudo, so they are refused (issue #1096).
// Any word that holds = and is no such assignment is refused, even
// one starting with /: the classic sudo takes such a word as the command,
// but whether sudo-rs, Ubuntu 26.04's sudo, keeps that rule is unconfirmed,
// and no pinned script runs a command whose path holds =, so the scan fails
// closed rather than rest on one implementation's rule.
func sudoAssignment(word string) sudoAssignKind {
	switch {
	case auditSudoAssignWord.MatchString(word):
		return sudoAssigns
	case strings.Contains(word, "="):
		return sudoAssignUnknown
	}

	return sudoNotAssign
}

// shellRefusalKind is why shellCommandWords refused a word.
type shellRefusalKind int

const (
	// refusedUnknownOption is an option of sudo or xargs the scanner does
	// not know: the next word might be its value or the command.
	refusedUnknownOption shellRefusalKind = iota
	// refusedSudoDash is a dash word after sudo's -- or an assignment, where
	// sudo-rs's grammar is unconfirmed.
	refusedSudoDash
	// refusedSudoAssign is a word before sudo's command that holds = but is
	// no NAME=value (sudoAssignUnknown).
	refusedSudoAssign
)

// shellRefusal is a word shellCommandWords cannot read past. word is the
// wrapper's word and the refused word joined by a space (sudo -u, sudo
// FOO+=bar), and kind why it was refused.
type shellRefusal struct {
	word string
	kind shellRefusalKind
}

// shellCommandWords returns the words a script runs as commands: at a line's
// start, after ;, &, &&, ||, |, (, ), a newline, $( and a backtick, after the
// reserved words that start a command list (if, then, else, elif, do, while,
// until, !, {), past assignments and redirections, and the command that sudo,
// timeout, xargs and find -exec run.
//
// It reads past sudo's and xargs' options (auditSudoOptions,
// auditXargsOptions), and an option's value whether it is joined to it
// (-uroot, --user=root, -I{}) or the next word (-u root, --user root, -I {}),
// past -- that ends them, and past sudo's VAR=value assignments, quoted or
// not and before or after its --. It reads past timeout's options, -s, -k,
// --signal and --kill-after with their values, and its duration.
//
// It returns in refused, as the wrapper's word and the refused word, every
// word whose reading it cannot tell, and fails closed there: an option of
// sudo or xargs it does not know, since the word after it might be its
// value or the command (refusedUnknownOption); a dash word after sudo's --
// or an assignment (an option, or -- after an assignment), since sudo-rs's
// reading of it is unconfirmed (refusedSudoDash); and a word before sudo's
// command that holds = but is no NAME=value (FOO-1=x, /x=y, FOO+=bar,
// a[0]=x), which sudo may take as an assignment or as the command
// (refusedSudoAssign). Single-quoted text runs
// nothing, and double-quoted text only inside its $( ... ). It is no full
// shell parser: it reads the run: scripts of the audit's jobs, which the pins
// hold.
func shellCommandWords(src string) (words []string, refused []shellRefusal) {
	toks := shellTokens(src)

	const (
		plain = iota
		afterSudo
		afterTimeout
		afterTimeoutValue
		afterXargs
		afterOptionValue
		// afterEndOfOptions follows a wrapper's --: the next word is the
		// command.
		afterEndOfOptions
		// afterSudoEndOfOptions follows sudo's --: VAR=value assignments
		// may still come before the command.
		afterSudoEndOfOptions
	)

	atCmd, wrapper, find, redirect := true, plain, false, false
	// valueOf is the wrapper whose option's value the next word is, and
	// wrapperWord the wrapper's own word.
	valueOf, wrapperWord := plain, ""

	var stack []bool

	// sudoWord reads w, a word before sudo's command: it reports whether w
	// was an assignment, read past or refused, rather than the command.
	sudoWord := func(w string) bool {
		switch sudoAssignment(auditQuoteRemover.Replace(w)) {
		case sudoAssigns:
			return true
		case sudoAssignUnknown:
			refused = append(refused, shellRefusal{word: wrapperWord + " " + w, kind: refusedSudoAssign})
			atCmd, wrapper = false, plain

			return true
		case sudoNotAssign:
			// The command.
		}

		return false
	}

	for _, t := range toks {
		if t.op != "" {
			switch t.op {
			case "<", ">", ">>", "<<<", ">&", "<&", "&>", "&>>", ">|":
				redirect = true
			case "$(":
				stack = append(stack, atCmd)
				atCmd, wrapper, find = true, plain, false
			case "$)":
				if n := len(stack); n > 0 {
					atCmd, stack = stack[n-1], stack[:n-1]
				}
			default:
				atCmd, wrapper, find = true, plain, false
			}

			continue
		}

		w := t.word

		if redirect {
			redirect = false

			continue
		}

		if !atCmd {
			if find && (w == "-exec" || w == "-execdir") {
				atCmd, find = true, false
			}

			continue
		}

		switch wrapper {
		case afterOptionValue:
			wrapper = valueOf

			continue
		case afterSudoEndOfOptions:
			// Past sudo's -- or an assignment, sudo still reads VAR=value
			// assignments before the command. A dash word there fails
			// closed: classic sudo's getopt + ends its options at the
			// first word that is none, but whether sudo-rs, Ubuntu
			// 26.04's sudo, reads such a word as an option or as the
			// command is unconfirmed (issue #1096).
			if strings.HasPrefix(auditQuoteRemover.Replace(w), "-") {
				refused = append(refused, shellRefusal{word: wrapperWord + " " + w, kind: refusedSudoDash})
				atCmd, wrapper = false, plain

				continue
			}

			if sudoWord(w) {
				continue
			}
		case afterSudo, afterXargs:
			opt := auditQuoteRemover.Replace(w)
			if !strings.HasPrefix(opt, "-") {
				// sudo VAR=value sets the command's environment: the
				// command is the word after it. sudo's grammar is
				// [options] [VAR=value ...] command. Classic sudo's
				// options end at the first word that is no option, but
				// sudo-rs's parsing past an assignment is unconfirmed,
				// so past one only assignments and the command are read,
				// and a dash word there, -- included, is refused
				// (afterSudoEndOfOptions, issue #1096).
				if wrapper == afterSudo && sudoWord(w) {
					// sudoWord resets wrapper to plain when it refuses
					// the word (sudoAssignUnknown): only an assignment
					// it read past moves on to afterSudoEndOfOptions.
					if wrapper == afterSudo {
						wrapper = afterSudoEndOfOptions
					}

					continue
				}

				break
			}

			if opt == "--" {
				// xargs runs the word after its -- as the command; sudo
				// still reads assignments there.
				if wrapper == afterSudo {
					wrapper = afterSudoEndOfOptions
				} else {
					wrapper = afterEndOfOptions
				}

				continue
			}

			opts := auditSudoOptions
			if wrapper == afterXargs {
				opts = auditXargsOptions
			}

			takesNext, known := opts.wrapperOption(opt)
			if !known {
				refused = append(refused, shellRefusal{word: wrapperWord + " " + w, kind: refusedUnknownOption})
				atCmd, wrapper = false, plain

				continue
			}

			if takesNext {
				valueOf, wrapper = wrapper, afterOptionValue
			}

			continue
		case afterTimeout:
			switch {
			case w == "-s" || w == "-k" || w == "--signal" || w == "--kill-after":
				wrapper = afterTimeoutValue

				continue
			case strings.HasPrefix(w, "-"):
				continue
			}

			// The duration.
			wrapper = plain

			continue
		case afterTimeoutValue:
			wrapper = afterTimeout

			continue
		}

		if wrapper == plain && auditAssignWord.MatchString(w) {
			continue
		}

		if wrapper == plain && slices.Contains([]string{"if", "then", "else", "elif", "do", "while", "until", "!", "{", "time"}, w) {
			continue
		}

		wrapper, wrapperWord = plain, w

		words = append(words, w)

		name := auditQuoteRemover.Replace(w)
		base := name[strings.LastIndexByte(name, '/')+1:]

		switch {
		case name == auditModelSudo || name == "sudo":
			wrapper = afterSudo
		case base == "timeout" || base == "gnutimeout":
			wrapper = afterTimeout
		case name == "xargs" || name == "/usr/bin/xargs":
			wrapper = afterXargs
		case name == "find" || name == "/usr/bin/find":
			atCmd, find = false, true
		default:
			atCmd = false
		}
	}

	return words, refused
}

// scriptToken is a word or an operator of shellTokens.
type scriptToken struct {
	word, op string
}

// shellTokens splits a script into words and operators, quote-aware: a
// newline, ;, &, |, (, ) and the redirections are operators outside quotes;
// $( opens a command substitution, in or out of double quotes, whose ) is the
// operator "$)", and $(( an arithmetic expansion read as one, whose words name
// no coreutil; ${ } and single-quoted text are a word's part; # at a
// word's start outside quotes starts a comment; a backslash escapes the next
// byte, and before a newline joins the lines.
func shellTokens(src string) []scriptToken {
	var (
		toks []scriptToken
		cur  strings.Builder
		// in is a stack of the open double quotes and substitutions: '"' or
		// '('.
		in []byte
	)

	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, scriptToken{word: cur.String()})
			cur.Reset()
		}
	}

	inDouble := func() bool { return len(in) > 0 && in[len(in)-1] == '"' }

	for i := 0; i < len(src); i++ {
		c := src[i]

		switch {
		case c == '\\' && i+1 < len(src):
			if src[i+1] == '\n' {
				i++

				continue
			}

			cur.WriteByte(c)
			cur.WriteByte(src[i+1])
			i++
		case c == '\'' && !inDouble():
			end := strings.IndexByte(src[i+1:], '\'')
			if end < 0 {
				cur.WriteString(src[i:])
				i = len(src)

				continue
			}

			cur.WriteString(src[i : i+end+2])
			i += end + 1
		case c == '"':
			if inDouble() {
				in = in[:len(in)-1]
			} else {
				in = append(in, '"')
			}

			cur.WriteByte(c)
		case c == '$' && strings.HasPrefix(src[i:], "${"):
			end := strings.IndexByte(src[i:], '}')
			if end < 0 {
				end = len(src) - i - 1
			}

			cur.WriteString(src[i : i+end+1])
			i += end
		case c == '$' && strings.HasPrefix(src[i:], "$("):
			flush()
			toks = append(toks, scriptToken{op: "$("})
			in = append(in, '(')
			i++
		case inDouble():
			cur.WriteByte(c)
		case c == ')' && len(in) > 0 && in[len(in)-1] == '(':
			flush()
			toks = append(toks, scriptToken{op: "$)"})
			in = in[:len(in)-1]
		case c == '#' && cur.Len() == 0:
			for i < len(src) && src[i] != '\n' {
				i++
			}

			i--
		case c == ' ' || c == '\t':
			flush()
		case strings.IndexByte("\n;&|()<>`", c) >= 0:
			flush()

			op := string(c)
			for _, long := range []string{"<<<", "&>>", ";;&", "&&", "||", "|&", ";;", ";&", ">>", ">&", "<&", "&>", ">|"} {
				if strings.HasPrefix(src[i:], long) {
					op = long

					break
				}
			}

			toks = append(toks, scriptToken{op: op})
			i += len(op) - 1
		default:
			cur.WriteByte(c)
		}
	}

	flush()

	return toks
}
