// Pins that the VM's provisioning cannot hang on a stalled Ubuntu mirror (issue #498). On 2026-11-23 the first
// system step's `apt-get update` sat on a trickling archive.ubuntu.com for 14 minutes, nothing after it ran, and
// the only symptom was Lima's generic 600-second probe timeout. Two things fix that, and this file pins both:
//
//   - apt runs with a transfer timeout and a retry count, from ONE drop-in under /etc/apt/apt.conf.d/ that is
//     written before the first apt-get call, so a mirror that trickles or stops fails provisioning with apt's
//     own error in cloud-init-output.log instead of blocking for ever. No apt-get carries the options itself:
//     one drop-in covers update, install and remove in every step, and Lima runs them in this order.
//   - the template's ubuntuMirror param (default http://archive.ubuntu.com/ubuntu, today's behaviour) is read by
//     provisioning as PARAM_ubuntuMirror - Lima refuses a param no script names - and rewrites only the
//     archive.ubuntu.com URIs of /etc/apt/sources.list.d/ubuntu.sources before the first `apt-get update`.
//     make vm-up passes it to limactl from UBUNTU_MIRROR, validated like the VM_* values of issue #228.
//   - the template's ubuntuSecurityMirror param (default http://security.ubuntu.com/ubuntu, today's behaviour) is
//     its own, opt-in mirror for the security URIs (issue #790): a host whose network cannot reach
//     security.ubuntu.com has no way to provision the VM otherwise, and a mirror the maintainer picked for speed
//     alone must still not take the security updates with it. It is read as PARAM_ubuntuSecurityMirror by the same
//     step, and make vm-up passes it to limactl from UBUNTU_SECURITY_MIRROR, validated as UBUNTU_MIRROR is. With
//     both params at their defaults neither URI moves.
//   - the drop-in's values are the ones issue #794 measured on Ubuntu 26.04's apt 3.2 - a 15-second transfer
//     time-out for http and https and 2 retries. `apt-get update`'s index fetch is then bounded by about 4.5
//     minutes in the worst case, inside half of Lima's 600-second boot limit, and the step's `apt-get update`
//     carries `--error-on=any`, so an index it could not fetch fails the step with apt's own error instead of
//     leaving the VM up without, say, the security index. The base names that measured release's own Lima image
//     template (`template:_images/ubuntu-26.04`, issue #819 V3) instead of the floating `template:_images/ubuntu-lts`
//     it was created from before, so the release can no longer move unseen under these values:
//     TestLimaBaseNamesTheMeasuredUbuntuRelease fails instead, and the values are measured again against the apt the
//     new release brings (issue #794).
//   - the install's .deb downloads are bounded by the step itself (issue #819 V1): the drop-in's values bound the
//     index fetch only, while every .deb of an install pays them one after another, so a mirror that stalls
//     mid-download could outlast the boot. The step fetches them with
//     `timeout --kill-after=15 180 apt-get install --download-only`, whose kill-after also ends a download that
//     ignores SIGTERM, and then unpacks them with `apt-get install --no-download` and no time-out around it, so dpkg
//     is never killed mid-install. A download that runs out of either bound then fails the step with its own message,
//     naming the 180 seconds and the ubuntuMirror param, and timeout's status. apt's share of the boot is then the
//     index fetch's 273 seconds, the download bound's 180 and the kill-after's 15, and with an assumed 120 seconds for
//     the rest of the boot the boot's worst case is 588 seconds, inside Lima's 600.
//
// The rewrite's behaviour is pinned by running the step in limaaptstep_test.go, which needs the step to prefix the
// files it writes with SHIFT2EU_APT_ROOT, as the swap step of issue #294 does with SHIFT2EU_SWAP_ROOT: this file
// reads the template, that one runs the step against a fake guest and pins what it writes there.
package devenv_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

const (
	// ubuntuMirrorVar is the make variable that picks the mirror: make vm-up UBUNTU_MIRROR=<url> (issue #498).
	ubuntuMirrorVar = "UBUNTU_MIRROR"
	// ubuntuMirrorParam is the template's param that carries the mirror into provisioning, which Lima hands the
	// scripts as PARAM_ubuntuMirror.
	ubuntuMirrorParam = "ubuntuMirror"
	// ubuntuMirrorEnv is how Lima passes the param's value to a provision script.
	ubuntuMirrorEnv = "PARAM_" + ubuntuMirrorParam
	// ubuntuMirrorDefault is the param's value in dev/lima.yaml: the archive cloud-init already writes, so a VM
	// created without UBUNTU_MIRROR fetches from where it does today.
	ubuntuMirrorDefault = "http://archive.ubuntu.com/ubuntu"
	// ubuntuSecurityMirrorVar is the make variable that picks the security mirror (issue #790).
	ubuntuSecurityMirrorVar = "UBUNTU_SECURITY_MIRROR"
	// ubuntuSecurityMirrorParam is the template's param that carries the security mirror into provisioning, which
	// Lima hands the scripts as PARAM_ubuntuSecurityMirror. Lima refuses a param no script names.
	ubuntuSecurityMirrorParam = "ubuntuSecurityMirror"
	// ubuntuSecurityMirrorEnv is how Lima passes the security param's value to a provision script.
	ubuntuSecurityMirrorEnv = "PARAM_" + ubuntuSecurityMirrorParam
	// ubuntuSecurityMirrorDefault is the security param's value in dev/lima.yaml: where cloud-init points the
	// security URIs, so a VM created without UBUNTU_SECURITY_MIRROR fetches them from where it does today.
	ubuntuSecurityMirrorDefault = "http://security.ubuntu.com/ubuntu"
	// ubuntuSourcesPath is the file cloud-init fills with the Ubuntu archive: the rewrite's only target.
	ubuntuSourcesPath = "/etc/apt/sources.list.d/ubuntu.sources"
	// ubuntuArchiveHost is the host the rewrite changes to the mirror.
	ubuntuArchiveHost = "archive.ubuntu.com"
	// ubuntuSecurityHost is the host the rewrite must leave alone.
	ubuntuSecurityHost = "security.ubuntu.com"
	// aptTimeoutsDropin is the one apt drop-in that carries the timeouts and retries. apt.conf.d reads every
	// file whose name holds no period, in order: the same "80" slot the ecosystem uses for a site override, and
	// a name of this project's own (dev/lima.yaml's sysctl drop-in is 99-shift2eu-swap.conf, which sysctl orders
	// by prefix; apt has no such convention, so this is the whole name).
	aptTimeoutsDropin = "/etc/apt/apt.conf.d/80shift2eu-timeouts"
	// aptTimeoutSeconds is the transfer time-out the drop-in sets for http and https alike, in seconds (issue
	// #794): apt's time-out is an inactivity one, so a mirror that keeps moving never trips it however long a
	// transfer takes, and 15 seconds is what keeps a host that stops - or never answers - inside aptBudgetSeconds.
	aptTimeoutSeconds = 15
	// aptRetries is the retry count the drop-in sets (issue #794): the back-off B below is a sum of min(2^i, 30)
	// seconds over the retries, so 2 retries cost 3 seconds and issue #498's 5 cost 31.
	aptRetries = 2
	// aptBudgetSeconds is what a failed mirror's index fetch - the `apt-get update` of issue #794, not the install's
	// .deb downloads - may cost provisioning before the VM is expected to be up: half of Lima's 600-second boot limit
	// (issue #794), leaving the other half for everything else that boot does. Past it, make vm-create fails with
	// Lima's generic probe timeout and nothing says which mirror failed or why.
	aptBudgetSeconds = 300
	// aptTimeoutFloorSeconds is the shortest transfer time-out the drop-in may set (issue #794): a slow but moving
	// mirror never trips an inactivity time-out by itself, so a time-out this short breaks one on a stall that
	// would have recovered, and the budget is not to be met by lowering it.
	aptTimeoutFloorSeconds = 10
	// aptDeadHostAddresses is how many addresses the measured dead host resolved to (issue #794): apt dials them
	// 250 ms apart and waits the time-out once, so every address beyond the first costs another 250 ms.
	aptDeadHostAddresses = 11
	// aptArchiveIndexFiles is how many index files the archive host carries in `apt-get update` (issue #794): the
	// release, -updates and -backports InRelease files, which a stalled host pays one after another.
	aptArchiveIndexFiles = 3
	// aptSecurityIndexFiles is how many index files the security host carries in `apt-get update` (issue #794).
	aptSecurityIndexFiles = 1
	// aptUpdateErrorOnAny is the flag that makes `apt-get update` fail when any index does (issue #794): without
	// it apt exits 0 on an index it could not fetch, with one W: line and nothing else.
	aptUpdateErrorOnAny = "--error-on=any"
	// aptDialSpacing is how far apart apt dials the addresses of one host before it waits the time-out, as
	// measured against apt 3.2 (issue #794).
	aptDialSpacing = 250 * time.Millisecond
	// aptRetryBackoffCap is the wait apt's retry back-off stops growing at: retry i waits min(2^i, 30) seconds
	// (issue #794, measured against apt 3.2), so the exponential part ends after the fifth retry.
	aptRetryBackoffCap = 30 * time.Second
	// limaBootLimitSeconds is how long Lima waits for the VM to come up before it fails the boot with its generic
	// probe timeout (issue #498): the whole budget below is judged against it.
	limaBootLimitSeconds = 600
	// aptInstallDownloadTimeoutSeconds is N of issue #819 V1: the seconds the step's
	// `timeout --kill-after=<kill-after> N apt-get install --download-only` may spend fetching the packages' .deb files.
	// issue #794's drop-in bounds `apt-get update`'s index fetch, at 273 seconds in the worst case, but every .deb of an
	// install pays the same time-outs one after another, so a mirror that stalls mid-download is bounded by nothing.
	aptInstallDownloadTimeoutSeconds = 180
	// aptInstallDownloadKillAfterSeconds is the grace period that download's `timeout` grants after SIGTERM (issue
	// #819): without one, a curl or a mirror that ignores the signal keeps the download running past its 180 seconds,
	// which is no hard bound at all. It is one more second of the budget rather than part of the 180.
	aptInstallDownloadKillAfterSeconds = 15
	// aptBootMarginSeconds is what the boot is assumed to cost beside apt's worst cases, not what anything measured:
	// the steps after the install - the gh, pi and dot-agent-deck downloads, the tool builds, whose own curl calls
	// the provisioning bounds nowhere yet (a follow-up issue) - so that apt's share of the boot (the index fetch, the
	// download bound and its kill-after) plus this margin stays under limaBootLimitSeconds.
	aptBootMarginSeconds = 120
	// aptDownloadOnlyFlag and aptNoDownloadFlag are the two halves of a bounded install (issue #819 V1): the first
	// fetches every .deb under `timeout` with a kill-after, the second unpacks and configures them with no time-out
	// around it, so dpkg is never killed halfway through a package.
	aptDownloadOnlyFlag = "--download-only"
	aptNoDownloadFlag   = "--no-download"
	// measuredUbuntuRelease is the Ubuntu release the apt drop-in's values were measured on (issue #794: 15-second
	// transfer time-outs and 2 retries against apt 3.2). dev/lima.yaml's base names that release's own Lima image
	// template, so an offline test sees the release move under the budget instead of a floating `ubuntu-lts`
	// hiding it (issue #819 V3).
	measuredUbuntuRelease = "26.04"
	// limaBaseImagePrefix is what an entry of the template's base: list that pins a release begins with: Lima's
	// image template of a versioned Ubuntu, `template:_images/ubuntu-<release>`. The floating one is
	// `template:_images/ubuntu-lts`, which names no release this repository measured anything on.
	limaBaseImagePrefix = "template:_images/ubuntu-"
)

// aptAcquireOptions are the options the drop-in must set: a transfer timeout for each protocol apt fetches over,
// so a connection that trickles or stops fails instead of waiting for ever, and a retry count, so one bad mirror
// is retried rather than failing the whole provisioning at the first stall.
var aptAcquireOptions = []string{"http::Timeout", "https::Timeout", "Retries"}

// aptAcquireOption matches the value of the Acquire:: option name as an apt drop-in writes it, in either syntax:
// `Acquire::http::Timeout "30";` of apt.conf, or the `=30` apt-get takes with -o.
func aptAcquireOption(name string) *regexp.Regexp {
	return regexp.MustCompile(`Acquire::` + regexp.QuoteMeta(name) + `[ \t]*[=]?[ \t]*"?[ \t]*([0-9]+)`)
}

// provisionScript is one entry of dev/lima.yaml's provision: list: the mode of the entry and its script.
type provisionScript struct {
	mode   string   // the entry's mode line, empty for an entry that names none
	header int      // the script header's line number in the template, for a failure message
	script []string // the script, dedented as the YAML block scalar dedents it
}

// text is the script as one string, which is what the shell reads.
func (p provisionScript) text() string {
	return strings.Join(p.script, "\n")
}

// provisionScripts returns every provision script of dev/lima.yaml, in the order Lima runs them. The probe
// scripts that follow probes: are not provisioning, and the drop-ins and the mirror rewrite belong to a step that
// runs before the first apt-get call of the VM's life.
func provisionScripts(t *testing.T, template string) []provisionScript {
	t.Helper()

	lines := strings.Split(template, "\n")

	start := slices.Index(lines, "provision:")
	if start < 0 {
		t.Fatalf("%s has no top-level provision: block, so nothing is installed in the VM", limaTemplateRepoPath)
	}

	end := len(lines)

	if probes := slices.Index(lines, "probes:"); probes > start {
		end = probes
	}

	var scripts []provisionScript

	for i := start + 1; i < end; i++ {
		if !limaScriptHeader.MatchString(lines[i]) {
			continue
		}

		scripts = append(scripts, provisionScript{
			mode:   provisionModeOf(t, lines, start, i),
			header: i + 1,
			script: limaBlockContent(t, lines, i),
		})
	}

	if len(scripts) == 0 {
		t.Fatalf("%s's provision: block holds no `script: |` entry", limaTemplateRepoPath)
	}

	return scripts
}

// provisionModeOf returns the mode of the provision entry whose script header is lines[header]: the mode line of
// the nearest `- ` list item above it, empty for an entry that names none.
func provisionModeOf(t *testing.T, lines []string, provisionStart, header int) string {
	t.Helper()

	for i := header - 1; i > provisionStart; i-- {
		if !strings.HasPrefix(lines[i], "  - ") {
			continue
		}

		for j := i; j < header; j++ {
			if match := limaProvisionMode.FindStringSubmatch(lines[j]); match != nil {
				return match[1]
			}
		}

		return ""
	}

	t.Fatalf("%s line %d is a provision script that is not an item of the provision: list", limaTemplateRepoPath, header+1)

	return ""
}

// provisionLine is one line of dev/lima.yaml's provisioning, with its place in the order Lima runs the scripts:
// a step that runs earlier writes everything it writes before anything the later steps do.
type provisionLine struct {
	step int    // the index into provisionScripts
	line int    // the index into that script
	text string // the line, comments and all
}

// provisionLines returns every line of every provision script, in the order Lima runs them.
func provisionLines(scripts []provisionScript) []provisionLine {
	var lines []provisionLine

	for step, p := range scripts {
		for line, text := range p.script {
			lines = append(lines, provisionLine{step: step, line: line, text: text})
		}
	}

	return lines
}

// aptGetCall returns the words of the first apt-get command on a shell line - apt-get and its arguments - and nil
// for a line that runs none. Comments are dropped, so a comment naming apt-get is not a call.
func aptGetCall(line string) []string {
	for _, words := range commandWords(line) {
		if at := slices.Index(words, "apt-get"); at >= 0 {
			return words[at:]
		}
	}

	return nil
}

// aptGetCalls returns every apt-get command of the provisioning, in the order Lima runs them, with the line it is
// on.
func aptGetCalls(scripts []provisionScript) []provisionLine {
	var calls []provisionLine

	for _, line := range provisionLines(scripts) {
		if aptGetCall(line.text) != nil {
			calls = append(calls, line)
		}
	}

	return calls
}

// aptGetUpdates returns every `apt-get update` command of the provisioning, in the order Lima runs them, with the
// line it is on: the calls whose subcommand is update, whatever flags follow it or precede it. A call that
// installs or removes a package is none, and neither is one whose words this reader cannot see.
func aptGetUpdates(scripts []provisionScript) []provisionLine {
	var updates []provisionLine

	for _, call := range aptGetCalls(scripts) {
		if aptGetSubcommand(aptGetCall(call.text)) == "update" {
			updates = append(updates, call)
		}
	}

	return updates
}

// aptGetSubcommand returns the subcommand of an apt-get command - the first word after apt-get that is no option
// and no redirection, so `apt-get -y update` is an update too - and the empty string for a command whose words this
// reader cannot see.
func aptGetSubcommand(words []string) string {
	if len(words) < 2 {
		return ""
	}

	for _, word := range words[1:] {
		if strings.HasPrefix(word, "-") || strings.ContainsAny(word, "<>") {
			continue
		}

		return word
	}

	return ""
}

// firstLine returns the place of the first line of the provisioning, in the order Lima runs them, whose text
// holds substr on a line of code, and whether there is one. Comments are dropped, so a comment mentioning a path
// or a host never passes for the code that writes or rewrites it.
func firstLine(scripts []provisionScript, substr string) (provisionLine, bool) {
	for _, line := range provisionLines(scripts) {
		if hash := strings.Index(line.text, "#"); hash >= 0 {
			line.text = line.text[:hash]
		}

		if strings.Contains(line.text, substr) {
			return line, true
		}
	}

	return provisionLine{}, false
}

// before says whether a comes before b in the order Lima runs the provisioning's lines.
func before(a, b provisionLine) bool {
	if a.step != b.step {
		return a.step < b.step
	}

	return a.line < b.line
}

// describePlace renders one provisioning line for a failure message: its step, its line in that script, and the
// line itself.
func describePlace(scripts []provisionScript, place provisionLine) string {
	return "step " + strconv.Itoa(place.step+1) + ", line " + strconv.Itoa(place.line+1) + ": " + strings.TrimSpace(place.text) +
		" (dev/lima.yaml line " + strconv.Itoa(scripts[place.step].header+place.line+1) + ")"
}

// withoutComments returns a script with every shell comment removed, so a comment that says security.ubuntu.com
// stays does not read as code that names it. Only a # that starts a word begins a comment, as the shell reads it:
// the # of a parameter expansion such as ${PARAM_otelcolContribVersion#v} belongs to the word and stays.
func withoutComments(text string) string {
	lines := strings.Split(text, "\n")

	for i, line := range lines {
		if hash := shellCommentStart(line); hash >= 0 {
			lines[i] = line[:hash]
		}
	}

	return strings.Join(lines, "\n")
}

// shellCommentStart returns where the shell's comment on one line begins, or -1 when the line has none: the first #
// that starts a word and stands outside a quoted string, which is what makes the rest of the line a comment. A #
// inside a word - ${PARAM_x#v}, or a fragment of a URL - is part of the word and hides nothing; so is it after a
// character that ends the word without whitespace, `;`, `&`, `|`, `(` or `)`, where the shell starts one. A # inside
// single or double quotes is a character of the string the shell reads, so `echo "a #b"` is all code.
//
// A backslash escapes the character after it, which is then a character of the word: outside the quotes it also takes
// the shell's meaning from a quote or a space, so `echo \"a #b` starts no string and `echo \ #b` keeps the # in the
// word. Inside double quotes it escapes the same characters, and inside single quotes it escapes none, so `'a\'` is a
// string holding a backslash, closed by the quote after it.
//
// A quote that closes on another line is not tracked past the line's end: the caller hands one line at a time, as the
// provisioning's comments are cut per line too.
func shellCommentStart(line string) int {
	var quote byte

	// wordStart says whether the next character would begin a word, which is what makes a # a comment: the line's
	// start, and a space, tab, `;`, `&`, `|`, `(` or `)` that the shell reads outside the quotes and unescaped.
	wordStart := true

	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && quote != '\'':
			i++
			wordStart = false
		case quote != 0:
			if line[i] == quote {
				quote = 0
			}

			wordStart = false
		case line[i] == '\'' || line[i] == '"':
			quote = line[i]
			wordStart = false
		case line[i] == '#' && wordStart:
			return i
		case strings.ContainsRune(" \t;&|()", rune(line[i])):
			wordStart = true
		default:
			wordStart = false
		}
	}

	return -1
}

// TestShellCommentStart pins where withoutComments cuts a provisioning line: a # that starts a word begins the
// shell's comment, wherever the word starts, and a # inside a word stays part of it, so a parameter expansion such
// as ${PARAM_otelcolContribVersion#v} and a URL's fragment are code the checks must still read.
func TestShellCommentStart(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
		want int
		why  string
	}{
		{
			name: "no comment at all", line: `curl -fsSL -o "${tmp}/x.tar.gz" https://example.com/x`, want: -1,
			why: "a line without a # is all code",
		},
		{
			name: "the whole line is a comment", line: `# the pinned release's archive`, want: 0,
			why: "a # at the line's start begins the comment",
		},
		{
			name: "after a space", line: `curl -fsSL url # the release`, want: 15,
			why: "whitespace ends the word, so the # starts a comment",
		},
		{
			name: "after a tab", line: "curl\t# the release", want: 5,
			why: "a tab ends the word as a space does",
		},
		{
			name: "after an else branch's semicolon", line: `true;# the release`, want: 5,
			why: "a ; ends the word, so the # after it is no part of one",
		},
		{
			name: "after a background ampersand", line: `curl url&# the release`, want: 9,
			why: "an & ends the word",
		},
		{
			name: "after a pipe", line: `grep -q x|# the release`, want: 10,
			why: "a | ends the word",
		},
		{
			name: "after an opening parenthesis", line: `run(# the release`, want: 4,
			why: "a ( ends the word",
		},
		{
			name: "after a closing parenthesis", line: `run)# the release`, want: 4,
			why: "a ) ends the word",
		},
		{
			name: "a parameter expansion's #", line: `name="otelcol-contrib_${PARAM_otelcolContribVersion#v}_linux_amd64"`, want: -1,
			why: "the # of ${word#pattern} belongs to the word, so the line is all code",
		},
		{
			name: "a word holding a #", line: `curl https://example.com/x#fragment`, want: -1,
			why: "a URL's fragment is no comment",
		},
		{
			name: "a # inside a double-quoted string", line: `echo "a #b"`, want: -1,
			why: "the shell reads the # of a quoted string as one of its characters, so the line is all code",
		},
		{
			name: "a # inside a single-quoted string", line: `echo 'a #b'`, want: -1,
			why: "single quotes hold a # as double quotes do",
		},
		{
			name: "a # inside a quoted string that follows a word", line: `echo "a #b" #c`, want: 12,
			why: "the # of the string stays code, and the # after the closing quote and a space starts a comment",
		},
		{
			name: "a # after a closing double quote and a space", line: `echo "a" #b`, want: 9,
			why: "the string ends at its closing quote, so the # the space introduces is a comment",
		},
		{
			name: "a # after a closing single quote and a space", line: `echo 'a' #b`, want: 9,
			why: "single quotes close the way double quotes do, so the comment after them begins at its #",
		},
		{
			name: "a # a backslash escapes outside the quotes", line: `echo \#x`, want: -1,
			why: "the backslash takes the shell's meaning from the #, so the word is #x and the line holds no comment",
		},
		{
			name: "an escaped # followed by a comment", line: `echo \#x #y`, want: 9,
			why: "the escaped # stays part of the word, and the # the space introduces begins the comment",
		},
		{
			name: "a # the escaped space leaves part of the word", line: `echo \ #b`, want: -1,
			why: "the backslash-escaped space is a character of the word, so the # after it stays part of that word and begins no comment",
		},
		{
			name: "an escaped double quote inside a double-quoted string", line: `echo "a\"#b"`, want: -1,
			why: "the backslash-escaped quote does not close the string, so the # is a character of it and the line is all code",
		},
		{
			name: "a comment after a string holding an escaped double quote", line: `echo "a\"#b" #c`, want: 13,
			why: "the escaped quote keeps the first # in the string, and the quote after it closes the string, so the # the space introduces begins the comment",
		},
		{
			name: "an escaped backslash before the closing double quote", line: `echo "a\\" #b`, want: 11,
			why: "the escaped backslash leaves the next quote to close the string, so the # after the space begins the comment",
		},
		{
			name: "an escaped double quote outside the quotes", line: `echo \"a #b`, want: 9,
			why: "outside the quotes a backslash takes the shell's meaning from the quote too, so no string starts and the # after the space is a comment",
		},
		{
			name: "a backslash inside a single-quoted string", line: `echo 'a\' #b`, want: 10,
			why: "single quotes hold no escape, so the backslash is a character of the string and the quote after it closes it",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := shellCommentStart(tc.line); got != tc.want {
				t.Errorf("shellCommentStart(%q) = %d, want %d: %s", tc.line, got, tc.want, tc.why)
			}
		})
	}
}

// limaParam returns the value of the template's param name, without its quotes.
func limaParam(t *testing.T, template, name string) string {
	t.Helper()

	lines := strings.Split(template, "\n")

	start := slices.Index(lines, "param:")
	if start < 0 {
		t.Fatalf("%s has no top-level param: block, where the %s param belongs", limaTemplateRepoPath, name)
	}

	var values []string

	for _, line := range lines[start+1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}

		if !strings.HasPrefix(line, "  ") {
			break
		}

		match := limaParamValue.FindStringSubmatch(line)
		if match == nil || match[1] != name {
			continue
		}

		values = append(values, strings.TrimSpace(match[2]))
	}

	switch len(values) {
	case 0:
		t.Fatalf("%s's param: block has no %s: the VM's Ubuntu mirrors are params of the template, so make can set them without editing it (issues #498 and #790)",
			limaTemplateRepoPath, name)
	case 1:
		return values[0]
	default:
		t.Fatalf("%s's param: block has %d %s entries, want exactly one", limaTemplateRepoPath, len(values), name)
	}

	return ""
}

// TestLimaProvisioningRunsAPTWithTimeoutsAndRetries pins issue #498's first gap: apt has no stall timeout of its
// own, so one mirror that trickles or stops blocked the VM's provisioning for ever, and Lima's 600-second probe
// timeout was the only symptom. One drop-in under /etc/apt/apt.conf.d/ sets the timeouts and the retries for
// every apt-get call of every step, written by system provisioning because /etc/apt is root's.
func TestLimaProvisioningRunsAPTWithTimeoutsAndRetries(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	scripts := provisionScripts(t, template)
	calls := aptGetCalls(scripts)

	// The drop-in's step, and the line that writes it.
	var (
		writing    []provisionLine
		dropinStep = -1
	)

	for _, line := range provisionLines(scripts) {
		if hash := strings.Index(line.text, "#"); hash >= 0 {
			line.text = line.text[:hash]
		}

		if !strings.Contains(line.text, aptTimeoutsDropin) {
			continue
		}

		writing = append(writing, line)

		if dropinStep < 0 {
			dropinStep = line.step
		}
	}

	t.Run("one-system-step-writes-the-drop-in", func(t *testing.T) {
		t.Parallel()

		if len(calls) == 0 {
			t.Fatalf("%s's provisioning runs no apt-get at all, so this test pins nothing: the system step installs the VM's packages with apt-get (issue #498)", limaTemplateRepoPath)
		}

		if len(writing) == 0 {
			t.Fatalf("%s never names %s, so nothing sets apt's timeouts and retries: a mirror that trickles or stops keeps the first apt-get call blocked until Lima's 600-second probe timeout gives up, and the only symptom is the generic 'User probe' failure of issue #498",
				limaTemplateRepoPath, aptTimeoutsDropin)
		}

		steps := map[int]bool{}
		for _, line := range writing {
			steps[line.step] = true
		}

		if len(steps) != 1 {
			t.Fatalf("%s writes %s from %d provision steps, want exactly one: one drop-in is what covers update, install and remove in every step (issue #498)", limaTemplateRepoPath, aptTimeoutsDropin, len(steps))
		}

		if mode := scripts[dropinStep].mode; mode != "system" {
			t.Errorf("%s writes %s in a provision step whose mode is %q, want system: /etc/apt/apt.conf.d is root's, so a user step cannot write the drop-in at all (issue #498)",
				limaTemplateRepoPath, aptTimeoutsDropin, mode)
		}
	})

	t.Run("the-drop-in-sets-a-timeout-and-retries", func(t *testing.T) {
		t.Parallel()

		if dropinStep < 0 {
			t.Fatalf("%s never names %s, so there is no drop-in whose options this pins (issue #498)", limaTemplateRepoPath, aptTimeoutsDropin)
		}

		statement := aptDropinStatementOrFail(t, scripts[dropinStep].text())

		for _, name := range aptAcquireOptions {
			match := aptAcquireOption(name).FindStringSubmatch(statement)
			if match == nil {
				t.Errorf("%s's drop-in %s names no Acquire::%s: apt then waits on a mirror that trickles or stops for ever, and provisioning hangs until Lima's probe times out (issue #498)",
					limaTemplateRepoPath, aptTimeoutsDropin, name)

				continue
			}

			value, err := strconv.Atoi(match[1])
			if err != nil || value <= 0 {
				t.Errorf("%s's drop-in %s sets Acquire::%s to %q, want a positive whole number such as 15 seconds and 2 retries (issue #794)",
					limaTemplateRepoPath, aptTimeoutsDropin, name, match[1])
			}
		}
	})

	t.Run("no-apt-get-carries-the-options-itself", func(t *testing.T) {
		t.Parallel()

		for _, line := range calls {
			if strings.Contains(withoutComments(line.text), "Acquire::") {
				t.Errorf("%s runs %q with an Acquire:: option of its own: the timeouts and retries come from the one drop-in %s, which covers every apt-get call, update, install and remove alike (issue #498)",
					limaTemplateRepoPath, strings.TrimSpace(line.text), aptTimeoutsDropin)
			}
		}
	})
}

// TestLimaProvisioningWritesTheAPTTimeoutsBeforeAnyAPTGet pins issue #498's ordering: the drop-in is written
// before the first apt-get call of the VM's life, across the provision entries in the order Lima runs them, so no
// apt-get runs without it - and a later entry, or a later apt-get in the same step, is not enough.
func TestLimaProvisioningWritesTheAPTTimeoutsBeforeAnyAPTGet(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))

	dropin, ok := firstLine(scripts, aptTimeoutsDropin)
	if !ok {
		t.Fatalf("%s never names %s, so the VM's apt-get calls run without a timeout or retries: one stalled Ubuntu mirror blocks provisioning until Lima's 600-second probe timeout gives up (issue #498)",
			limaTemplateRepoPath, aptTimeoutsDropin)
	}

	calls := aptGetCalls(scripts)
	if len(calls) == 0 {
		t.Fatalf("%s's provisioning runs no apt-get at all, so this ordering pins nothing (issue #498)", limaTemplateRepoPath)
	}

	for _, call := range calls {
		if !before(dropin, call) {
			t.Errorf("%s's %s, at %s, comes before the drop-in of %s, at %s: that apt-get call runs with apt's own timeouts, which are none, so a mirror that trickles or stops blocks provisioning until Lima gives up (issue #498)",
				limaTemplateRepoPath, strings.Join(aptGetCall(call.text), " "), describePlace(scripts, call), aptTimeoutsDropin, describePlace(scripts, dropin))
		}
	}
}

// aptTimeouts is the drop-in's three values: the transfer time-out of each protocol, in seconds, and the retry
// count. The budget below is computed from what the template sets, never from a number copied into this file.
type aptTimeouts struct {
	http    int // Acquire::http::Timeout, in seconds
	https   int // Acquire::https::Timeout, in seconds
	retries int // Acquire::Retries: the fetches after the first, so a file is fetched at most retries+1 times
}

// timeout is the transfer time-out the budget uses: the longer of the two, so a drop-in that sets them differently
// is judged by the worse one. The template sets both to the same value, which the test below pins.
func (a aptTimeouts) timeout() int {
	return max(a.http, a.https)
}

// retryBackoff is B of the budget: retry i, counting from 0, waits min(2^i, 30) seconds, so B is the sum of those
// waits - 3 seconds at 2 retries and issue #498's 31 at 5 (issue #794, measured against apt 3.2).
func (a aptTimeouts) retryBackoff() time.Duration {
	var backoff time.Duration

	for i := range a.retries {
		wait := aptRetryBackoffCap
		if i < 5 {
			wait = time.Duration(1<<i) * time.Second
		}

		backoff += wait
	}

	return backoff
}

// attemptTimeout is the time-out and the retry back-off together: what every failure below pays once.
func (a aptTimeouts) attemptTimeout() time.Duration {
	return time.Duration(a.timeout())*time.Second + a.retryBackoff()
}

// deadHost is D of the budget: a host that never answers. apt dials all of its addresses aptDialSpacing apart and
// then waits the time-out once; the addresses that have timed out are skipped for the rest of the apt-get process,
// so D does not depend on how many files the host carries (issue #794, measured against apt 3.2).
func (a aptTimeouts) deadHost(addresses int) time.Duration {
	return aptDialSpacing*time.Duration(addresses-1) + a.attemptTimeout()
}

// stalledHost is S of the budget: a host that accepts the connection and then sends nothing. Every attempt costs
// two time-outs - apt drops the stalled connection and reconnects once inside an attempt - and every file of that
// host pays every attempt, because one host's files are fetched one after another (issue #794, measured against
// apt 3.2).
func (a aptTimeouts) stalledHost(files int) time.Duration {
	return time.Duration(files*(a.retries+1)*2*a.timeout())*time.Second + a.retryBackoff()
}

// aptHostFailure is one way a mirror fails apt and what it costs the provisioning, for the worst-case comparison
// and for a failure message.
type aptHostFailure struct {
	name string
	cost time.Duration
}

// aptFailures returns the three failures measured for issue #794, in the order the budget's comment names them.
func aptFailures(a aptTimeouts) []aptHostFailure {
	return []aptHostFailure{
		{name: "a dead host over " + strconv.Itoa(aptDeadHostAddresses) + " addresses", cost: a.deadHost(aptDeadHostAddresses)},
		{name: "a stalled archive host with " + strconv.Itoa(aptArchiveIndexFiles) + " index files", cost: a.stalledHost(aptArchiveIndexFiles)},
		{name: "a stalled security host with " + strconv.Itoa(aptSecurityIndexFiles) + " index file", cost: a.stalledHost(aptSecurityIndexFiles)},
	}
}

// aptWorstCase is the most expensive of a drop-in's failures: the wall clock a mirror that fails costs before
// apt-get gives up on it, and what aptBudgetSeconds is compared to.
func aptWorstCase(a aptTimeouts) aptHostFailure {
	failures := aptFailures(a)
	worst := failures[0]

	for _, failure := range failures[1:] {
		if failure.cost > worst.cost {
			worst = failure
		}
	}

	return worst
}

// describeFailures renders every failure with its cost, for a failure message.
func describeFailures(a aptTimeouts) string {
	var parts []string

	for _, failure := range aptFailures(a) {
		parts = append(parts, failure.name+" = "+aptSeconds(failure.cost)+" s")
	}

	return strings.Join(parts, ", ")
}

// aptSeconds renders a duration as seconds with the fewest digits that are exact: a whole number of seconds loses its
// trailing fraction (273), and the quarter seconds a dead host's dialling adds keep theirs (20.5, 2.75).
func aptSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64)
}

// aptDropinStatement returns the statement that writes the drop-in, with its comments dropped: the line whose
// redirect names aptTimeoutsDropin, back through the continuation lines above it that end in a backslash, which is
// the printf that writes the file. A step's other lines - and every comment, such as one that spells an option with
// a value of its own - are no part of it, so they can never pass for the values the step sets, which is what the
// budget below is computed from (issue #794).
func aptDropinStatement(text string) string {
	lines := strings.Split(text, "\n")

	writing := -1

	for i, line := range lines {
		code := shellCode(line)
		if strings.Contains(code, aptTimeoutsDropin) && strings.Contains(code, ">") {
			writing = i

			break
		}
	}

	if writing < 0 {
		return ""
	}

	start := writing

	for start > 0 && strings.HasSuffix(strings.TrimSpace(shellCode(lines[start-1])), "\\") {
		start--
	}

	var statement []string

	for _, line := range lines[start : writing+1] {
		if code := shellCode(line); strings.TrimSpace(code) != "" {
			statement = append(statement, code)
		}
	}

	return strings.Join(statement, "\n")
}

// aptDropinStatementOrFail returns the statement that writes the drop-in, and fails the test on the empty one
// instead: aptDropinStatement follows the line whose redirect names the file back through its continuation lines, so a
// printf whose redirect or name moved onto another line leaves nothing to read (issue #794). One helper keeps the
// message the same where a test reads the statement directly and where aptDropinValues reads it for its three values.
func aptDropinStatementOrFail(t *testing.T, text string) string {
	t.Helper()

	statement := aptDropinStatement(text)
	if statement == "" {
		t.Fatalf("%s's drop-in %s has no statement this test can read: aptDropinStatement follows the line whose redirect names the file back through its continuation lines, so a printf whose redirect or name moved onto another line leaves nothing to read (issue #794)",
			limaTemplateRepoPath, aptTimeoutsDropin)
	}

	return statement
}

// shellCode returns one line of a script without the shell's comment on it.
func shellCode(line string) string {
	if hash := shellCommentStart(line); hash >= 0 {
		return line[:hash]
	}

	return line
}

// aptDropinValues reads the drop-in's three values from the statement that writes it. It reports an option the step
// does not set, or sets to something that is no positive whole number - the budget below cannot be computed from it -
// and returns false. A step whose statement the reader cannot follow at all - aptDropinStatement finds no printf to
// read - fails the test once, on that, rather than once per option (issue #794).
func aptDropinValues(t *testing.T, text string) (aptTimeouts, bool) {
	t.Helper()

	statement := aptDropinStatementOrFail(t, text)

	var (
		values aptTimeouts
		ok     = true
	)

	for _, option := range []struct {
		name  string
		value *int
	}{
		{name: "http::Timeout", value: &values.http},
		{name: "https::Timeout", value: &values.https},
		{name: "Retries", value: &values.retries},
	} {
		match := aptAcquireOption(option.name).FindStringSubmatch(statement)
		if match == nil {
			t.Errorf("%s's drop-in %s names no Acquire::%s, so the budget of issue #794 cannot be computed and apt has no transfer time-out or retry count to fail a mirror with (issue #498)",
				limaTemplateRepoPath, aptTimeoutsDropin, option.name)
			ok = false

			continue
		}

		value, err := strconv.Atoi(match[1])
		if err != nil || value <= 0 {
			t.Errorf("%s's drop-in %s sets Acquire::%s to %q, want a positive whole number (issue #794)",
				limaTemplateRepoPath, aptTimeoutsDropin, option.name, match[1])
			ok = false

			continue
		}

		*option.value = value
	}

	return values, ok
}

// TestAPTDropinStatement pins what the budget's reader takes for the drop-in's values: the printf that writes the
// file and its continuation lines, and none of the step's comments - a comment that spells an option with a value of
// its own must never be read as the value the step sets (issue #794).
func TestAPTDropinStatement(t *testing.T) {
	t.Parallel()

	step := strings.Join([]string{
		`set -eux -o pipefail`,
		`# Measured against apt 3.2: Acquire::http::Timeout "30"; is what issue #498 shipped, and 5 retries.`,
		`root="${SHIFT2EU_APT_ROOT:-}"`,
		`mkdir -p "${root}/etc/apt/apt.conf.d"`,
		`printf '%s\n' 'Acquire::http::Timeout "15";'` + ` \`,
		`  'Acquire::https::Timeout "15";' 'Acquire::Retries "2";'` + ` \`,
		`  >"${root}` + aptTimeoutsDropin + `"`,
		`# A later comment that spells a fourth option: Acquire::ftp::Timeout "99";`,
	}, "\n")

	want := strings.Join([]string{
		`printf '%s\n' 'Acquire::http::Timeout "15";'` + ` \`,
		`  'Acquire::https::Timeout "15";' 'Acquire::Retries "2";'` + ` \`,
		`  >"${root}` + aptTimeoutsDropin + `"`,
	}, "\n")

	if got := aptDropinStatement(step); got != want {
		t.Errorf("aptDropinStatement(step) =\n%s\nwant only the printf that writes the drop-in and its continuation lines, comments dropped:\n%s", got, want)
	}

	if got := aptDropinStatement("set -e\n# nothing writes " + aptTimeoutsDropin + " here\n"); got != "" {
		t.Errorf("aptDropinStatement(step) = %q, want %q: a comment that names the drop-in writes no file, so the budget's reader must find nothing to read in that step (issue #794)", got, "")
	}
}

// TestAPTMirrorFailureBudget pins the arithmetic the boot-budget test judges the template by, so a formula taken
// from a wrong reading of apt is visible here rather than in a template that passes for the wrong reason: the three
// failures, the worst of them, and whether that worst fits aptBudgetSeconds.
//
// apt 3.2, from its source and in offline container runs:
//
//   - Timeout is an inactivity time-out: it applies to the connect and to every gap between bytes of a transfer, so
//     a mirror that keeps trickling never trips it while no single gap reaches it.
//   - A host that never answers costs D = 0.25 s*(n-1) + T + B: apt dials all n addresses 250 ms apart, waits the
//     time-out T, and the addresses that timed out are skipped for the rest of the apt-get process, so D does not
//     grow with the number of files.
//   - A host that accepts the connection and sends nothing costs S = k*(R+1)*2*T + B, k being the index files the
//     host carries: an attempt costs two time-outs, every file pays every attempt, and one host's files are fetched
//     one after another. In `apt-get update` the archive host carries three InRelease files (release, -updates,
//     -backports) and the security host one; the hosts run in parallel, so the worse of them is what a boot pays.
//   - B is the retry back-off: retry i, counting from 0, waits min(2^i, 30) seconds, so B = 1 + 2 = 3 s at 2 retries
//     and 1 + 2 + 4 + 8 + 16 = 31 s at issue #498's 5.
//
// The rows are the values issue #498 shipped, the ones issue #794 chose, and the ones a later change may be tempted
// by: the stalled archive host alone must fit the budget, and a time-out of 20 seconds or more cannot. Every number
// here comes from apt 3.2 on Ubuntu 26.04, the release dev/lima.yaml's base names (issue #819 V3
// pins that the base stays on it): a base on another release means measuring these formulas against the apt it
// brings, and TestLimaBaseNamesTheMeasuredUbuntuRelease fails until the constant in this file names that release.
func TestAPTMirrorFailureBudget(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		values       aptTimeouts
		wantDead     string // D, a host that never answers, in seconds
		wantArchive  string // S of a stalled archive host, its three index files, in seconds
		wantSecurity string // S of a stalled security host, its one index file, in seconds
		wantWithin   bool   // whether the worst of the three fits aptBudgetSeconds
	}{
		{
			name:         "the-values-of-issue-498",
			values:       aptTimeouts{http: 30, https: 30, retries: 5},
			wantDead:     "63.5",
			wantArchive:  "1111",
			wantSecurity: "391",
			wantWithin:   false,
		},
		{
			name:         "the-values-of-issue-794",
			values:       aptTimeouts{http: 15, https: 15, retries: 2},
			wantDead:     "20.5",
			wantArchive:  "273",
			wantSecurity: "93",
			wantWithin:   true,
		},
		{
			name:         "a-longer-time-out-than-the-budget-allows",
			values:       aptTimeouts{http: 20, https: 20, retries: 2},
			wantDead:     "25.5",
			wantArchive:  "363",
			wantSecurity: "123",
			wantWithin:   false,
		},
		{
			name:         "the-shortest-time-out-the-floor-allows",
			values:       aptTimeouts{http: 10, https: 10, retries: 2},
			wantDead:     "15.5",
			wantArchive:  "183",
			wantSecurity: "63",
			wantWithin:   true,
		},
		{
			name:         "the-longer-of-the-two-time-outs-is-the-one-that-counts",
			values:       aptTimeouts{http: 15, https: 30, retries: 2},
			wantDead:     "35.5",
			wantArchive:  "543",
			wantSecurity: "183",
			wantWithin:   false,
		},
		{
			name:         "one-retry",
			values:       aptTimeouts{http: 15, https: 15, retries: 1},
			wantDead:     "18.5",
			wantArchive:  "181",
			wantSecurity: "61",
			wantWithin:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			failures := aptFailures(tc.values)

			got := []string{aptSeconds(failures[0].cost), aptSeconds(failures[1].cost), aptSeconds(failures[2].cost)}
			want := []string{tc.wantDead, tc.wantArchive, tc.wantSecurity}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("the failures of %d-second time-outs and %d retries cost, in seconds, as -want +got:\n%s\nEach one is a formula from apt 3.2's own behaviour (issue #794): a row that changes means the budget the template is judged by changed with it",
					tc.values.timeout(), tc.values.retries, diff)
			}

			worst := aptWorstCase(tc.values)

			if within := worst.cost <= aptBudgetSeconds*time.Second; within != tc.wantWithin {
				t.Errorf("the worst failure of %d-second time-outs and %d retries is %s, at %s s, which fits %d s: %t, want %t (issue #794)",
					tc.values.timeout(), tc.values.retries, worst.name, aptSeconds(worst.cost), aptBudgetSeconds, within, tc.wantWithin)
			}
		})
	}
}

// TestLimaProvisioningRunsAPTWithinTheBootBudget pins the values issue #794 chose for the drop-in of issue #498, and
// the budget they keep. Issue #498's drop-in made a stalled mirror fail instead of hanging for ever, but at 30
// seconds and 5 retries that failure itself can cost more than the whole boot has: Lima gives the VM 600 seconds,
// and the stalled archive host the drop-in exists for costs 3 * 6 * 2 * 30 + 31 = 1111 s there, so the VM never
// comes up and the maintainer sees the generic probe timeout again.
//
// The three failures of a mirror, as apt 3.2 on Ubuntu 26.04 behaves (TestAPTMirrorFailureBudget holds the formulas
// and their measurements), are a dead host over 11 addresses, a stalled archive host with three index files and a
// stalled security host with one: 63.5 s, 1111 s and 391 s at issue #498's values, and 20.5 s, 273 s and 93 s at the
// values this test pins. The worst of them is what a failing `apt-get update` costs - the step's install, whose .deb
// downloads these values do not bound, is a follow-up - and it must fit half of the 600 seconds, the other half being
// what the rest of provisioning needs; the time-out must stay at 10 seconds or more, because a slow but moving mirror
// never trips an inactivity time-out by itself and a shorter one breaks it on a stall that would have recovered.
func TestLimaProvisioningRunsAPTWithinTheBootBudget(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))

	dropin, ok := firstLine(scripts, aptTimeoutsDropin)
	if !ok {
		t.Fatalf("%s never names %s, so this test has no drop-in to judge: the time-outs of issue #498, whose values issue #794 measured, are what keep a failed mirror inside Lima's 600-second boot limit",
			limaTemplateRepoPath, aptTimeoutsDropin)
	}

	values, valuesOK := aptDropinValues(t, scripts[dropin.step].text())

	t.Run("the-drop-in-sets-the-measured-values", func(t *testing.T) {
		t.Parallel()

		if !valuesOK {
			t.Fatalf("%s's drop-in %s sets no values this test can judge, which the parent reported (issue #794)", limaTemplateRepoPath, aptTimeoutsDropin)
		}

		if values.http != aptTimeoutSeconds || values.https != aptTimeoutSeconds || values.retries != aptRetries {
			t.Errorf("%s's drop-in %s sets http %d s, https %d s and %d retries, want %d s, %d s and %d: the budget below is computed from these values, so a different one is measured and argued here first (issue #794)",
				limaTemplateRepoPath, aptTimeoutsDropin, values.http, values.https, values.retries,
				aptTimeoutSeconds, aptTimeoutSeconds, aptRetries)
		}
	})

	t.Run("the-worst-failure-fits-the-boot-budget", func(t *testing.T) {
		t.Parallel()

		if !valuesOK {
			t.Fatalf("%s's drop-in %s sets no values this test can judge, which the parent reported (issue #794)", limaTemplateRepoPath, aptTimeoutsDropin)
		}

		if timeout := values.timeout(); timeout < aptTimeoutFloorSeconds {
			t.Errorf("%s's drop-in %s sets a %d-second transfer time-out, want at least %d: a slower but moving mirror never trips an inactivity time-out by itself, so a time-out this short breaks one on a stall it would have survived, and the budget is not to be met by lowering it (issue #794)",
				limaTemplateRepoPath, aptTimeoutsDropin, timeout, aptTimeoutFloorSeconds)
		}

		worst := aptWorstCase(values)

		if worst.cost > aptBudgetSeconds*time.Second {
			t.Errorf("%s's drop-in %s leaves a failed mirror costing up to %s s (%s) at %d-second time-outs and %d retries, want at most %d s: Lima gives the VM 600 seconds to boot, and past half of them a failed mirror fails make vm-create with the generic probe timeout of issue #498, saying neither which mirror failed nor why. The failures are: %s",
				limaTemplateRepoPath, aptTimeoutsDropin, aptSeconds(worst.cost), worst.name, values.timeout(), values.retries, aptBudgetSeconds, describeFailures(values))
		}
	})
}

// TestLimaProvisioningUpdateFailsOnAnyIndexError pins the other half of issue #794: `apt-get update` exits 0 when an
// index it could not fetch is only one W: line, so the step went on and the VM came up without that index - the
// security suite's, say - which then fails much later and somewhere else, in an install that has nothing to do with
// the mirror. apt 3.2's `--error-on=any` makes the update exit 100 with apt's own E: lines, so a mirror that does not
// answer fails the boot at the call that needed it, with the reason in /var/log/cloud-init-output.log. The flag is
// worth nothing if the step throws the update's status away again - a `||` or `&&` list, a pipe, a background `&`,
// an `if`/`while`/`until`/`elif`/`!`, a `set +e` on the same line or before it, or no errexit at all - which is the
// other half of this test.
func TestLimaProvisioningUpdateFailsOnAnyIndexError(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))

	updates := aptGetUpdates(scripts)
	if len(updates) == 0 {
		t.Fatalf("%s's provisioning runs no `apt-get update`, so this test pins nothing (issue #794)", limaTemplateRepoPath)
	}

	for _, update := range updates {
		if !slices.Contains(aptGetCall(update.text), aptUpdateErrorOnAny) {
			t.Errorf("%s's `%s`, at %s, carries no %s: apt then exits 0 when an index fails to download, with one W: line and nothing else, so provisioning goes on and the VM comes up without that index, failing much later and elsewhere; with %s apt exits 100 with its own E: lines and the boot fails at the call that needed the mirror (issue #794)",
				limaTemplateRepoPath, strings.Join(aptGetCall(update.text), " "), describePlace(scripts, update), aptUpdateErrorOnAny, aptUpdateErrorOnAny)

			continue
		}

		if discard := aptUpdateDiscardsFailure(update.text); discard != "" {
			t.Errorf("%s's `%s`, at %s, carries %s and then %s: apt's status is then no part of the step's, so the W: lines of a failed index pass as a boot that worked and the VM comes up without that index anyway (issue #794)",
				limaTemplateRepoPath, strings.Join(aptGetCall(update.text), " "), describePlace(scripts, update), aptUpdateErrorOnAny, discard)
		}

		if on, change := errexitAt(scripts[update.step].script, update.line); !on {
			reason := "no line of the step switches the shell's errexit on"
			if change != nil {
				reason = "its last `" + strings.Join(change, " ") + "` switches errexit off"
			}

			t.Errorf("%s's `apt-get update`, at %s, runs with errexit off in its step (%s): the shell then carries on past the update's failure whatever its status, so %s fails nothing and the VM comes up without an index the mirror did not serve (issue #794)",
				limaTemplateRepoPath, describePlace(scripts, update), reason, aptUpdateErrorOnAny)
		}
	}
}

// aptSwallowsFailure matches a `|| true` or `|| :` that turns the status of the command before it into success, which
// is how a step keeps going after a call it does not want to fail the boot.
var aptSwallowsFailure = regexp.MustCompile(`\|\|[ \t]*(?:true|:)(?:[ \t]*(?:$|[;&|)]))`)

// aptUpdateDiscardsFailure returns what on an `apt-get update` line makes the update's status no part of the step's -
// so that `--error-on=any` fails nothing - and the empty string for a line whose failure the step takes. Beyond the
// `|| true` and `|| :` that aptSwallowsFailure reads, it names the other spellings that throw the status away: a `||`
// of any kind (`|| /bin/true`, `|| exit 0`, `|| report`), an `&&` list (bash carries on past a failed command that is
// no list's last), a pipe `|` (the pipeline's status is its last command's unless the step sets `pipefail`, which this
// reader does not assume it does, so a pipe is reported either way), a single `&` that backgrounds the update (its
// status is nobody's), a leading `if`, `elif`, `while` or `until` that turns the update into a condition, a `!` that
// negates it, and a `set +e` - or any other `set` flag carrying the e - on the update's own line (issue #794).
//
// The operator checks are whole-line on purpose, so a line such as `apt-get update --error-on=any || { echo failed
// >&2; exit 1; }` keeps the failure and is reported all the same: the safe direction, as the test on the template
// then fails with the operator it found rather than passing a line whose status is nobody's.
func aptUpdateDiscardsFailure(text string) string {
	code := strings.TrimSpace(withoutComments(text))

	if swallow := aptSwallowsFailure.FindString(code); swallow != "" {
		return "`" + swallow + "`"
	}

	for _, operator := range []string{"||", "&&"} {
		if at := strings.Index(code, operator); at >= 0 {
			return "`" + strings.TrimSpace(code[at:]) + "`"
		}
	}

	for _, operator := range []byte{'|', '&'} {
		if at := aptLoneOperatorAt(code, operator); at >= 0 {
			return "`" + strings.TrimSpace(code[at:]) + "`"
		}
	}

	if words := strings.Fields(code); len(words) > 0 && (slices.Contains(aptConditionWords, words[0]) || strings.HasPrefix(words[0], "!")) {
		return "`" + words[0] + "`"
	}

	for _, words := range commandWords(code) {
		if liftsErrexit(words) {
			return "`" + strings.Join(words, " ") + "`"
		}
	}

	return ""
}

// aptConditionWords are the shell's words that turn the command after them into a condition, whose failure the shell
// carries on past under errexit: `if` and `elif` test it, `while` and `until` loop on it.
var aptConditionWords = []string{"if", "elif", "while", "until"}

// aptLoneOperatorAt returns where operator first appears in code as an operator of its own, or -1 when it does not:
// one with no other operator beside it, so that the `|` of `||` and the `&` of `&&` are none of its own. A redirection
// that carries the character is no operator either, as it only moves a descriptor rather than the status: `2>&1`, `>&2`
// and `&>log` for the `&`, whose `>` is on either side, `0<&1` and `<&-` for the `&` after a `<`, and bash's
// noclobber override `>|` for the `|` after a `>`.
func aptLoneOperatorAt(code string, operator byte) int {
	for i := 0; i < len(code); i++ {
		if code[i] != operator {
			continue
		}

		if (i > 0 && code[i-1] == operator) || (i+1 < len(code) && code[i+1] == operator) {
			continue
		}

		if i > 0 {
			switch {
			case operator == '|' && code[i-1] == '>':
				continue
			case operator == '&' && (code[i-1] == '>' || code[i-1] == '<'):
				continue
			}
		}

		if operator == '&' && i+1 < len(code) && code[i+1] == '>' {
			continue
		}

		return i
	}

	return -1
}

// liftsErrexit says whether a simple command switches the shell's fail-fast off, which makes the status of every
// later command irrelevant to the step: `set +e`, its long spelling `set +o errexit`, or a combined flag that carries
// the e (`set +eux`, `set +eu -o pipefail`). It reads the flags by the same rule setsErrexit does, so a step that
// lifts errexit with combined flags is no step that keeps it - and its long spelling, like setsErrexit's, names the
// option directly after its flag, so `set -o errexit +o pipefail` lifts nothing (issue #794).
func liftsErrexit(words []string) bool {
	if len(words) < 2 || words[0] != "set" {
		return false
	}

	for _, word := range words[1:] {
		if strings.HasPrefix(word, "+") && strings.Contains(strings.TrimPrefix(word, "+"), "e") {
			return true
		}
	}

	return setNamesOption(words, "+o", "errexit")
}

// setsErrexit says whether a simple command switches the shell's fail-fast on: a `set` with -e in its flags (`-e`,
// `-eu`, `-eux`), or its long spelling `set -o errexit`. It is the other half of liftsErrexit, so a step that lifts
// errexit and raises it again reads as the state its last `set` leaves (issue #794).
func setsErrexit(words []string) bool {
	if len(words) < 2 || words[0] != "set" {
		return false
	}

	for _, word := range words[1:] {
		if strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") && strings.Contains(strings.TrimPrefix(word, "-"), "e") {
			return true
		}
	}

	return setNamesOption(words, "-o", "errexit")
}

// setNamesOption says whether a `set` command carries the long spelling of a flag, `flag` with its option directly
// after it (`+o errexit`, `-o errexit`). The neighbour is what counts: `set -o errexit +o pipefail` sets errexit and
// lifts nothing, so a rule that found the two words anywhere in the line would read it the wrong way round.
func setNamesOption(words []string, flag, name string) bool {
	for i := 1; i+1 < len(words); i++ {
		if words[i] == flag && words[i+1] == name {
			return true
		}
	}

	return false
}

// errexitAt returns whether the shell's fail-fast is on when a step reaches the line at index line of its script, and
// the `set` command of an earlier line that left it that way, or nil when no earlier line touches it. The last switch
// before the line is the one that counts: a step that lifts errexit and raises it again still fails the line. A line
// at or after the one under test never counts, as the shell reaches it later (issue #794).
func errexitAt(script []string, line int) (on bool, change []string) {
	for _, text := range script[:line] {
		for _, words := range commandWords(text) {
			switch {
			case liftsErrexit(words):
				on, change = false, words
			case setsErrexit(words):
				on, change = true, words
			}
		}
	}

	return on, change
}

// TestAPTSwallowsFailure pins the two readers the update's check uses, so a `|| true`, a `|| exit 0`, an `if` or a
// `set +e` that makes the `--error-on=any` of issue #794 pointless is seen, and a line that does none of them is not
// reported: the `|| true` pattern alone, and the whole line's spellings on top of it (issue #794).
func TestAPTSwallowsFailure(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		line        string
		want        bool // whether aptSwallowsFailure reads the `|| true`/`|| :` of the line
		wantDiscard bool // whether aptUpdateDiscardsFailure reports the line, which catches every spelling
	}{
		{name: "a-bare-update", line: "apt-get update --error-on=any"},
		{name: "an-or-true", line: "apt-get update --error-on=any || true", want: true, wantDiscard: true},
		{name: "an-or-colon", line: "apt-get update --error-on=any || :", want: true, wantDiscard: true},
		{name: "an-or-true-before-another-command", line: "apt-get update --error-on=any || true; echo done", want: true, wantDiscard: true},
		{name: "an-or-false", line: "apt-get update --error-on=any || false", wantDiscard: true},
		{name: "a-word-that-only-starts-with-true", line: "apt-get update --error-on=any || truecall", wantDiscard: true},
		{name: "an-or-an-absolute-true", line: "apt-get update --error-on=any || /bin/true", wantDiscard: true},
		{name: "an-or-exit-zero", line: "apt-get update --error-on=any || exit 0", wantDiscard: true},
		{name: "a-set-plus-e-on-the-same-line", line: "set +e; apt-get update --error-on=any", wantDiscard: true},
		{name: "a-set-plus-o-errexit-on-the-same-line", line: "set +o errexit; apt-get update --error-on=any", wantDiscard: true},
		{name: "a-negation", line: "! apt-get update --error-on=any", wantDiscard: true},
		{name: "an-if-with-a-negation", line: "if ! apt-get update --error-on=any; then exit 0; fi", wantDiscard: true},
		{name: "an-if", line: "if apt-get update --error-on=any; then echo ok; fi", wantDiscard: true},
		{name: "an-elif-condition", line: "elif apt-get update --error-on=any; then echo ok; fi", wantDiscard: true},
		{name: "a-while-loop", line: "while apt-get update --error-on=any; do sleep 1; done", wantDiscard: true},
		{name: "an-until-loop", line: "until apt-get update --error-on=any; do sleep 1; done", wantDiscard: true},
		{name: "a-command-after-it", line: "apt-get update --error-on=any; echo done"},
		{name: "an-and-list", line: "apt-get update --error-on=any && echo ok", wantDiscard: true},
		{name: "an-and-list-that-installs", line: "apt-get update --error-on=any && apt-get install -y curl", wantDiscard: true},
		{name: "a-pipe", line: "apt-get update --error-on=any | tee /var/log/apt-update.log", wantDiscard: true},
		{name: "a-pipe-after-a-redirect", line: "apt-get update --error-on=any 2>&1 | tail -n 5", wantDiscard: true},
		{name: "a-backgrounded-update", line: "apt-get update --error-on=any &", wantDiscard: true},
		{name: "a-redirect-then-a-background", line: "apt-get update --error-on=any 2>&1 &", wantDiscard: true},
		{name: "a-backgrounded-update-and-another-command", line: "apt-get update --error-on=any & echo started", wantDiscard: true},
		{name: "a-redirect-alone", line: "apt-get update --error-on=any 2>&1"},
		{name: "a-redirect-onto-a-file", line: "apt-get update --error-on=any &>/var/log/apt-update.log"},
		{name: "a-noclobber-redirect", line: "apt-get update --error-on=any >| /var/log/apt-update.log"},
		{name: "a-descriptor-move-from-stdin", line: "apt-get update --error-on=any 3<&1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := aptSwallowsFailure.MatchString(tc.line); got != tc.want {
				t.Errorf("aptSwallowsFailure matches %q: %t, want %t: the check on `apt-get update --error-on=any` reads the line with this rule (issue #794)", tc.line, got, tc.want)
			}

			if got := aptUpdateDiscardsFailure(tc.line); (got != "") != tc.wantDiscard {
				t.Errorf("aptUpdateDiscardsFailure(%q) = %q, want it to report the line: %t: the check on `apt-get update --error-on=any` must see every spelling that throws the update's status away, not only the `|| true` of aptSwallowsFailure (issue #794)",
					tc.line, got, tc.wantDiscard)
			}
		})
	}
}

// TestLiftsErrexit pins what the update's check takes for a `set` line: the two spellings that switch the shell's
// fail-fast off, the ones that switch it on, and none of the lines that do neither (issue #794).
func TestLiftsErrexit(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		words []string
		want  bool // whether the line lifts errexit
		sets  bool // whether the line raises it
	}{
		{name: "set-plus-e", words: []string{"set", "+e"}, want: true},
		{name: "set-plus-eux", words: []string{"set", "+eux"}, want: true},
		{name: "set-plus-o-errexit", words: []string{"set", "+o", "errexit"}, want: true},
		{name: "set-plus-o-errexit-then-minus-o-pipefail", words: []string{"set", "+o", "errexit", "-o", "pipefail"}, want: true},
		{name: "set-minus-o-errexit-then-plus-o-pipefail", words: []string{"set", "-o", "errexit", "+o", "pipefail"}, sets: true},
		{name: "the-scripts-own-set", words: []string{"set", "-eux", "-o", "pipefail"}, sets: true},
		{name: "set-minus-e", words: []string{"set", "-e"}, sets: true},
		{name: "set-minus-u-only", words: []string{"set", "-u"}},
		{name: "set-minus-o-errexit", words: []string{"set", "-o", "errexit"}, sets: true},
		{name: "set-minus-o-pipefail", words: []string{"set", "-o", "pipefail"}},
		{name: "set-plus-o-pipefail", words: []string{"set", "+o", "pipefail"}},
		{name: "set-plus-a", words: []string{"set", "+a"}},
		{name: "set-alone", words: []string{"set"}},
		{name: "another-command", words: []string{"apt-get", "update", "--error-on=any"}},
		{name: "no-command", words: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := liftsErrexit(tc.words); got != tc.want {
				t.Errorf("liftsErrexit(%q) = %t, want %t: the check on a step that runs `apt-get update` reads its earlier lines with this rule (issue #794)", tc.words, got, tc.want)
			}

			if got := setsErrexit(tc.words); got != tc.sets {
				t.Errorf("setsErrexit(%q) = %t, want %t: a step whose errexit is off at the update fails nothing, so the check that it is on reads the step's `set` lines with this rule (issue #794)", tc.words, got, tc.sets)
			}
		})
	}
}

// TestErrexitAt pins the state the update's check reads for the shell's fail-fast at the update's line: the template's
// `set -eux -o pipefail` leaves it on, a step that never sets it has it off, and a `set +e` after the `set -e` switches
// it off again - a `set -e` after the update no longer counts (issue #794).
func TestErrexitAt(t *testing.T) {
	t.Parallel()

	update := "apt-get update --error-on=any"

	cases := []struct {
		name    string
		script  []string // the step's lines, the update's last
		want    bool     // whether errexit is on when the shell reaches the update
		wantSet string   // the set command that left it so, space-separated, empty when no line touches it
	}{
		{name: "the-templates-set", script: []string{"set -eux -o pipefail", update}, want: true, wantSet: "set -eux -o pipefail"},
		{name: "the-long-spelling", script: []string{"set -o errexit", update}, want: true, wantSet: "set -o errexit"},
		{name: "no-set-at-all", script: []string{"export DEBIAN_FRONTEND=noninteractive", update}},
		{name: "a-lift-before-the-update", script: []string{"set -e", "set +e", update}, wantSet: "set +e"},
		{name: "a-lift-of-combined-flags", script: []string{"set -eux -o pipefail", "set +eux", update}, wantSet: "set +eux"},
		{name: "a-lift-then-a-raise", script: []string{"set +e", "set -e", update}, want: true, wantSet: "set -e"},
		{name: "a-set-then-another-flag", script: []string{"set -o errexit +o pipefail", update}, want: true, wantSet: "set -o errexit +o pipefail"},
		{name: "a-set-after-the-update-does-not-count", script: []string{update, "set -e"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			on, change := errexitAt(tc.script, len(tc.script)-1)
			if got := strings.Join(change, " "); on != tc.want || got != tc.wantSet {
				t.Errorf("errexitAt(%q, %d) = %t, %q, want %t, %q: the check on `apt-get update --error-on=any` requires errexit on at the update's line, so a step that never sets it - or lifts it before the update - is what this rule must report (issue #794)",
					tc.script, len(tc.script)-1, on, got, tc.want, tc.wantSet)
			}
		})
	}
}

// TestLimaTemplateHasAUbuntuMirrorParam pins issue #498's second gap: the mirror was fixed, cloud-init wrote
// archive.ubuntu.com into ubuntu.sources, and the only way to pick another mirror was to edit that file inside
// the half-provisioned VM by hand. The template's ubuntuMirror param is that mirror, read raw as
// PARAM_ubuntuMirror - Lima refuses a param no script names - and the step that reads it rewrites the
// archive.ubuntu.com URIs. Issue #790 adds the security mirror as a second, opt-in param of that same step:
// ubuntuSecurityMirror, read as PARAM_ubuntuSecurityMirror, so a host whose network cannot reach
// security.ubuntu.com can provision the VM without reversing issue #498's decision for everyone else.
func TestLimaTemplateHasAUbuntuMirrorParam(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)
	scripts := provisionScripts(t, template)

	t.Run("the-param-defaults-to-todays-archive", func(t *testing.T) {
		t.Parallel()

		if got := limaParam(t, template, ubuntuMirrorParam); got != ubuntuMirrorDefault {
			t.Errorf("%s's %s param is %q, want %q: a VM created without UBUNTU_MIRROR must fetch from where cloud-init points it today, so the param changes nothing until a maintainer sets it (issue #498)",
				limaTemplateRepoPath, ubuntuMirrorParam, got, ubuntuMirrorDefault)
		}
	})

	t.Run("the-security-param-defaults-to-todays-security-host", func(t *testing.T) {
		t.Parallel()

		if got := limaParam(t, template, ubuntuSecurityMirrorParam); got != ubuntuSecurityMirrorDefault {
			t.Errorf("%s's %s param is %q, want %q: a VM created without UBUNTU_SECURITY_MIRROR must fetch its security updates from where cloud-init points them today, so the param changes nothing until a maintainer sets it (issue #790)",
				limaTemplateRepoPath, ubuntuSecurityMirrorParam, got, ubuntuSecurityMirrorDefault)
		}
	})

	// Lima refuses a param no script names, so exactly one step reads it: two would rewrite the sources twice.
	var reading []provisionScript

	for _, p := range scripts {
		if slices.ContainsFunc(p.script, func(line string) bool { return strings.Contains(line, ubuntuMirrorEnv) }) {
			reading = append(reading, p)
		}
	}

	if len(reading) != 1 {
		t.Fatalf("%s has %d provision scripts that name %s, want exactly one: Lima refuses a param no script names, and the mirror is rewritten once (issue #498)",
			limaTemplateRepoPath, len(reading), ubuntuMirrorEnv)
	}

	step := reading[0]
	code := withoutComments(step.text())

	// The security mirror is read by that same step, and by no other: a second step naming it would rewrite
	// ubuntu.sources twice, and a param no script names makes limactl refuse the template altogether (issue #790).
	var readingSecurity []provisionScript

	for _, p := range scripts {
		if slices.ContainsFunc(p.script, func(line string) bool { return strings.Contains(line, ubuntuSecurityMirrorEnv) }) {
			readingSecurity = append(readingSecurity, p)
		}
	}

	if len(readingSecurity) != 1 {
		t.Fatalf("%s has %d provision scripts that name %s, want exactly one: Lima refuses a param no script names, so UBUNTU_SECURITY_MIRROR would reach no script at all, and a second step would rewrite ubuntu.sources twice (issue #790)",
			limaTemplateRepoPath, len(readingSecurity), ubuntuSecurityMirrorEnv)
	}

	if readingSecurity[0].header != step.header {
		t.Errorf("%s reads %s in the provision step at line %d and %s in the one at line %d: one step rewrites ubuntu.sources, so both mirrors are read there (issues #498 and #790)",
			limaTemplateRepoPath, ubuntuMirrorEnv, step.header, ubuntuSecurityMirrorEnv, readingSecurity[0].header)
	}

	t.Run("the-step-rewrites-the-archive-uris-and-the-security-uris-only-when-asked", func(t *testing.T) {
		t.Parallel()

		if !strings.Contains(code, ubuntuSourcesPath) {
			t.Errorf("%s's step that reads %s never names %s: that is the file cloud-init fills with the Ubuntu archive, and the one the mirror rewrites (issue #498)",
				limaTemplateRepoPath, ubuntuMirrorEnv, ubuntuSourcesPath)
		}

		if !strings.Contains(code, ubuntuArchiveHost) {
			t.Errorf("%s's step that reads %s never names %s: it must rewrite the archive URIs to the mirror (issue #498)",
				limaTemplateRepoPath, ubuntuMirrorEnv, ubuntuArchiveHost)
		}

		// The security URIs are the security param's, not the archive mirror's: the step names the security host
		// to rewrite its URIs to that param, and only when a maintainer set it - which the cases of
		// limaaptstep_test.go pin by behaviour, as the default security mirror must leave the file alone.
		if !strings.Contains(code, ubuntuSecurityHost) {
			t.Errorf("%s's step that reads %s never names %s: a host whose network cannot reach security.ubuntu.com then cannot provision the VM, whatever UBUNTU_SECURITY_MIRROR says, because nothing rewrites the security URIs (issue #790)",
				limaTemplateRepoPath, ubuntuSecurityMirrorEnv, ubuntuSecurityHost)
		}
	})

	t.Run("the-mirror-is-what-the-archive-uris-become", func(t *testing.T) {
		t.Parallel()

		for _, line := range step.script {
			if hash := strings.Index(line, "#"); hash >= 0 {
				line = line[:hash]
			}

			if strings.Contains(line, ubuntuArchiveHost) && strings.Contains(line, ubuntuMirrorEnv) {
				return
			}
		}

		t.Errorf("%s's step that reads %s has no line of code that names both %s and %s, so nothing shows the archive URIs become the mirror: the rewrite replaced them with something else (issue #498)",
			limaTemplateRepoPath, ubuntuMirrorEnv, ubuntuArchiveHost, ubuntuMirrorEnv)
	})
}

// TestLimaProvisioningRewritesTheMirrorBeforeTheFirstAPTGetUpdate pins issue #498's ordering for the mirror: the
// rewrite comes before the first `apt-get update`, so that call already fetches from the mirror and a maintainer
// whose archive.ubuntu.com is slow does not have to stop the VM, edit ubuntu.sources and create it again.
func TestLimaProvisioningRewritesTheMirrorBeforeTheFirstAPTGetUpdate(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))

	mirror, ok := firstLine(scripts, ubuntuMirrorEnv)
	if !ok {
		t.Fatalf("%s never names %s, so make vm-create UBUNTU_MIRROR has nothing to change: the VM fetches from cloud-init's archive.ubuntu.com whatever the param says (issue #498)",
			limaTemplateRepoPath, ubuntuMirrorEnv)
	}

	updates := aptGetUpdates(scripts)

	if len(updates) == 0 {
		t.Fatalf("%s's provisioning has no `apt-get update`, so this ordering pins nothing (issue #498)", limaTemplateRepoPath)
	}

	if !before(mirror, updates[0]) {
		t.Errorf("%s's first `apt-get update`, at %s, comes before the mirror rewrite of %s, at %s: that update still fetches from cloud-init's archive.ubuntu.com, so UBUNTU_MIRROR changes nothing for the call that matters (issue #498)",
			limaTemplateRepoPath, describePlace(scripts, updates[0]), ubuntuMirrorEnv, describePlace(scripts, mirror))
	}
}

// withoutParamArg returns the creation argv without the one argument that carries the named param, and that
// argument: the flag's spelling is limactl's business, the mirror reaching limactl is this test's. The name is
// the template's param (ubuntuMirror, ubuntuSecurityMirror), and neither name is part of the other's argument.
func withoutParamArg(t *testing.T, argv []string, param, why string) ([]string, string) {
	t.Helper()

	var (
		rest  []string
		found []string
	)

	for _, arg := range argv {
		if strings.Contains(arg, param) {
			found = append(found, arg)

			continue
		}

		rest = append(rest, arg)
	}

	if len(found) != 1 {
		t.Fatalf("%s: the creation argv holds %d argument(s) naming the %s param, want exactly one, so limactl creates the VM from dev/lima.yaml's default mirror instead of the one the maintainer named (issues #498 and #790); the argv was:%s",
			why, len(found), param, describeCalls([][]string{argv}))
	}

	return rest, found[0]
}

// TestMakeVMUpPassesTheUbuntuMirrorsToLimactlStart pins issue #498's make half, and issue #790's: UBUNTU_MIRROR
// travels to the ubuntuMirror param of dev/lima.yaml and UBUNTU_SECURITY_MIRROR to its ubuntuSecurityMirror param,
// each read raw like the VM_* values of issue #228, and without them the creation command line is unchanged -
// both defaults are today's hosts, so a VM created without them fetches from where it does today.
func TestMakeVMUpPassesTheUbuntuMirrorsToLimactlStart(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		mirror         string            // UBUNTU_MIRROR on the make command line, empty when it is left unset
		securityMirror string            // UBUNTU_SECURITY_MIRROR on the make command line (issue #790)
		env            map[string]string // a mirror set in the environment instead of on the command line
	}{
		{name: "unset"},
		{
			// The workaround of issue #498, as a flag: the country mirror that answered when the primary did not.
			name:   "a country mirror",
			mirror: "http://nl.archive.ubuntu.com/ubuntu",
		},
		{name: "an https mirror", mirror: "https://mirrors.edge.kernel.org/ubuntu"},
		{name: "a mirrored release", mirror: "https://mirrors.edge.kernel.org/ubuntu-ports"},
		{name: "a mirror with a port", mirror: "https://mirror.example.com:8443/ubuntu"},
		{name: "a mirror whose path holds a dash and an underscore", mirror: "http://ftp.halifax.rwth-aachen.de/ubuntu_mirror"},
		{name: "a mirror whose path holds a tilde and dots", mirror: "https://mirror.example.com/~shift2eu/ubuntu.24.04"},
		{name: "a trailing slash", mirror: "http://nl.archive.ubuntu.com/ubuntu/"},
		{name: "in the environment", env: map[string]string{ubuntuMirrorVar: "http://de.archive.ubuntu.com/ubuntu"}},
		{
			// issue #790's acceptance: a host whose network cannot reach security.ubuntu.com sets the security
			// mirror alone, so the archive keeps cloud-init's host and only the security URIs move.
			name:           "a security mirror alone",
			securityMirror: "http://nl.archive.ubuntu.com/ubuntu",
		},
		{name: "a security mirror with a trailing slash", securityMirror: "https://mirrors.edge.kernel.org/ubuntu/"},
		{
			// issue #790's usage line: a country mirror carries the -security suite as it carries the archive's, so
			// one URL serves both, each in its own variable and its own param.
			name:           "both mirrors on one country mirror",
			mirror:         "http://nl.archive.ubuntu.com/ubuntu",
			securityMirror: "http://nl.archive.ubuntu.com/ubuntu",
		},
		{
			name:           "both mirrors, each its own",
			mirror:         "http://nl.archive.ubuntu.com/ubuntu",
			securityMirror: "https://mirrors.edge.kernel.org/ubuntu",
		},
		{name: "a security mirror in the environment", env: map[string]string{ubuntuSecurityMirrorVar: "http://de.archive.ubuntu.com/ubuntu"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newVMUpFixture(t, "", "")

			mirror, securityMirror := tc.mirror, tc.securityMirror
			args := []string{"vm-up"}

			var settings []string

			if mirror != "" {
				args = append(args, ubuntuMirrorVar+"="+mirror)
				settings = append(settings, ubuntuMirrorVar+"="+strconv.Quote(mirror)+" on the command line")
			}

			if securityMirror != "" {
				args = append(args, ubuntuSecurityMirrorVar+"="+securityMirror)
				settings = append(settings, ubuntuSecurityMirrorVar+"="+strconv.Quote(securityMirror)+" on the command line")
			}

			for name, value := range tc.env {
				f.env[name] = value
				settings = append(settings, name+"="+strconv.Quote(value)+" in the environment")

				switch name {
				case ubuntuMirrorVar:
					mirror = value
				case ubuntuSecurityMirrorVar:
					securityMirror = value
				}
			}

			setting := strings.Join(settings, ", ")
			if setting == "" {
				setting = "with neither mirror set"
			}

			stdout, stderr, err := f.run(t, args...)
			if err != nil {
				t.Fatalf("make vm-up %s: %v\nstdout: %s\nstderr: %s", setting, err, stdout, stderr)
			}

			rest := f.creating(t)

			for _, want := range []struct{ param, variable, value string }{
				{ubuntuMirrorParam, ubuntuMirrorVar, mirror},
				{ubuntuSecurityMirrorParam, ubuntuSecurityMirrorVar, securityMirror},
			} {
				if want.value == "" {
					continue
				}

				var arg string
				rest, arg = withoutParamArg(t, rest, want.param, "make vm-up "+setting)

				if !strings.Contains(arg, want.value) {
					t.Errorf("make vm-up %s hands limactl %q, which does not carry the %s mirror: limactl then creates the VM from dev/lima.yaml's default for the %s param, and the VM fetches where the maintainer did not ask (issues #498 and #790)",
						setting, arg, want.variable, want.param)
				}
			}

			if diff := cmp.Diff(f.creationArgs(), rest); diff != "" {
				t.Errorf("make vm-up %s changes the creation command line beyond the mirrors: only the %s and %s params are added - and only the ones set - while the VM_* flags of issue #228 and the template last stay as they are (-want +got):\n%s",
					setting, ubuntuMirrorParam, ubuntuSecurityMirrorParam, diff)
			}
		})
	}
}

// TestMakeVMCreatePassesTheUbuntuMirrorsToVMUp pins issue #498's one-command acceptance, and issue #790's:
// make vm-create UBUNTU_MIRROR=<mirror> UBUNTU_SECURITY_MIRROR=<mirror> hands each mirror to its make vm-up, so
// the VM is created with them rather than with the template's defaults.
func TestMakeVMCreatePassesTheUbuntuMirrorsToVMUp(t *testing.T) {
	t.Parallel()

	f := newVMUpFixture(t, "", "")

	mirror := "http://nl.archive.ubuntu.com/ubuntu"
	securityMirror := "https://mirrors.edge.kernel.org/ubuntu"

	stdout, stderr, err := f.run(t, "vm-create", ubuntuMirrorVar+"="+mirror, ubuntuSecurityMirrorVar+"="+securityMirror)
	if err != nil {
		t.Fatalf("make vm-create %s=%s %s=%s: %v\nstdout: %s\nstderr: %s",
			ubuntuMirrorVar, mirror, ubuntuSecurityMirrorVar, securityMirror, err, stdout, stderr)
	}

	why := "make vm-create " + ubuntuMirrorVar + "=" + mirror + " " + ubuntuSecurityMirrorVar + "=" + securityMirror

	rest, arg := withoutParamArg(t, f.creating(t), ubuntuMirrorParam, why)

	if !strings.Contains(arg, mirror) {
		t.Errorf("make vm-create %s=%s does not hand the archive mirror to its make vm-up: the VM is created from dev/lima.yaml's default mirror, %s, and a maintainer whose archive.ubuntu.com is slow still has to create it again (issue #498)",
			ubuntuMirrorVar, mirror, ubuntuMirrorDefault)
	}

	_, securityArg := withoutParamArg(t, rest, ubuntuSecurityMirrorParam, why)

	if !strings.Contains(securityArg, securityMirror) {
		t.Errorf("make vm-create %s=%s does not hand the security mirror to its make vm-up: the VM is created from dev/lima.yaml's default security mirror, %s, and a maintainer whose network cannot reach security.ubuntu.com cannot provision it at all (issue #790)",
			ubuntuSecurityMirrorVar, securityMirror, ubuntuSecurityMirrorDefault)
	}
}

// aptInstallCall is one `apt-get install` of dev/lima.yaml's provisioning: the command that wraps it, the words of
// the apt-get command itself, and where it stands in the order Lima runs the steps.
type aptInstallCall struct {
	place provisionLine
	wrap  []string // the words before apt-get on its simple command, such as {"timeout", "180"}
	words []string // apt-get and its arguments, the download flag of issue #819 V1 included
}

// aptInstallCalls returns every `apt-get install` of the provisioning, in the order Lima runs them: the calls whose
// subcommand is install, whatever wrapper and flags precede the apt-get word of their simple command.
func aptInstallCalls(scripts []provisionScript) []aptInstallCall {
	var calls []aptInstallCall

	for _, line := range provisionLines(scripts) {
		for _, words := range commandWords(line.text) {
			at := slices.Index(words, "apt-get")
			if at < 0 || aptGetSubcommand(words[at:]) != "install" {
				continue
			}

			calls = append(calls, aptInstallCall{place: line, wrap: words[:at], words: words[at:]})
		}
	}

	return calls
}

// firstInstallWith returns the first `apt-get install` of the calls whose download flag is flag, and whether there is
// one: a call that carries neither flag of issue #819 V1 is neither half.
func firstInstallWith(calls []aptInstallCall, flag string) (aptInstallCall, bool) {
	for _, call := range calls {
		if aptInstallDownloadFlag(call.words) == flag {
			return call, true
		}
	}

	return aptInstallCall{}, false
}

// aptInstallDownloadFlag returns the download flag an `apt-get install` call carries - aptDownloadOnlyFlag for the
// half that fetches the .deb files, aptNoDownloadFlag for the one that unpacks them - and the empty string for a call
// that carries neither, which is a call whose download nothing bounds (issue #819 V1).
func aptInstallDownloadFlag(words []string) string {
	switch {
	case slices.Contains(words, aptDownloadOnlyFlag):
		return aptDownloadOnlyFlag
	case slices.Contains(words, aptNoDownloadFlag):
		return aptNoDownloadFlag
	}

	return ""
}

// aptInstallRequest is what an `apt-get install` call asks apt for, with the download flag of issue #819 V1 dropped:
// the flags and the packages of the call, so the two halves of a bounded install can be compared as the one set of
// packages they install.
func aptInstallRequest(words []string) []string {
	var request []string

	for _, word := range words[1:] {
		if word == aptDownloadOnlyFlag || word == aptNoDownloadFlag {
			continue
		}

		request = append(request, word)
	}

	return request
}

// timeoutBound is what the `timeout` wrapping an `apt-get install` allows (issue #819 V1): the seconds it gives the
// command before SIGTERM, and the kill-after grace period it grants before SIGKILL.
type timeoutBound struct {
	seconds   int // the duration timeout gives its command, 0 for a timeout this reader cannot read
	killAfter int // the --kill-after the same timeout gives it, 0 when it carries none
}

// parseTimeoutBound returns what the `timeout` of wrap allows - {"timeout", "--kill-after=15", "180"} is 180 seconds
// with a 15-second kill-after, and {"timeout", "-k", "15", "180"} the same - and a zero timeoutBound for a call that
// no `timeout` wraps, or whose duration or kill-after is not whole seconds this reader can compare to the budget.
func parseTimeoutBound(wrap []string) timeoutBound {
	bound := timeoutBound{}

	if len(wrap) < 2 || wrap[0] != "timeout" {
		return bound
	}

	for i := 1; i < len(wrap); i++ {
		word := wrap[i]

		switch {
		case word == "-k" || word == "--kill-after":
			if i+1 == len(wrap) {
				return timeoutBound{}
			}

			bound.killAfter = timeoutOptionSeconds(wrap[i+1])
			i++
		case strings.HasPrefix(word, "--kill-after="):
			bound.killAfter = timeoutOptionSeconds(strings.TrimPrefix(word, "--kill-after="))
		case strings.HasPrefix(word, "-k") && len(word) > len("-k"):
			bound.killAfter = timeoutOptionSeconds(strings.TrimPrefix(word, "-k"))
		case strings.HasPrefix(word, "-"):
			// Another option, such as --preserve-status or --foreground: it takes no duration this budget counts.
		default:
			bound.seconds = timeoutOptionSeconds(word)
		}
	}

	return bound
}

// timeoutOptionSeconds reads a `timeout` duration as a whole number of seconds, and 0 for anything else: this
// reader compares the template's values to constants of whole seconds, so a suffix such as `3m` is no value it reads.
func timeoutOptionSeconds(word string) int {
	seconds, err := strconv.Atoi(word)
	if err != nil {
		return 0
	}

	return seconds
}

// timeoutSeconds returns the seconds the `timeout` of wrap gives its command - {"timeout", "--kill-after=15", "180"} is
// 180 - and 0 for a call that no `timeout` wraps, or one whose duration is not whole seconds this reader can compare
// to the budget. The grace period the same `timeout` grants is timeoutKillAfterSeconds.
func timeoutSeconds(wrap []string) int {
	return parseTimeoutBound(wrap).seconds
}

// timeoutKillAfterSeconds returns the grace period the `timeout` of wrap grants after SIGTERM - 15 for
// {"timeout", "--kill-after=15", "180"}, and for {"timeout", "-k", "15", "180"} - and 0 for a `timeout` that carries
// none, or whose value is not whole seconds.
func timeoutKillAfterSeconds(wrap []string) int {
	return parseTimeoutBound(wrap).killAfter
}

// aptDownloadFailureBranch returns the shell text of the `||` branch that follows an `apt-get install` on its line -
// what the step runs when that call fails - and the empty string for a line that holds no `||`. The branch is what a
// timed-out download says before the step stops (issue #819 V2).
func aptDownloadFailureBranch(line string) string {
	if hash := shellCommentStart(line); hash >= 0 {
		line = line[:hash]
	}

	at := strings.Index(line, "||")
	if at < 0 {
		return ""
	}

	return strings.TrimSpace(line[at+len("||"):])
}

// aptFailureStatusWord matches the one word that captures a failed command's status, the `rc=$?` of the shell, whose
// `$` and `?` are both literal characters of the word.
var aptFailureStatusWord = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=\$\?$`)

// aptFailureStatus returns the name of the variable a `||` branch captures the failed command's status in - the `rc` of
// `rc=$?` - and the empty string for a branch that captures none, whose exit can then only be a status it chose itself.
// The word is read on its own, as the shell reads it, because the `&` of a `>&2` on the same line is no separator it
// must cross.
func aptFailureStatus(branch string) string {
	for _, field := range strings.FieldsFunc(branch, func(r rune) bool { return strings.ContainsRune("; \t", r) }) {
		if match := aptFailureStatusWord.FindStringSubmatch(field); match != nil {
			return match[1]
		}
	}

	return ""
}

// aptFailureExitsWith reports whether the branch text ends the step with the status the branch captured in name: the
// `exit "${rc}"` of issue #819's download, in the spellings the shell accepts. A branch that captures no status -
// name is empty - exits with a status it chose, so no spelling of an empty variable (`exit ${}`, `exit $`) counts as
// one: those match unrelated text in a branch that never captured a status.
func aptFailureExitsWith(branch, name string) bool {
	if name == "" {
		return false
	}

	for _, word := range []string{`"${` + name + `}"`, `${` + name + `}`, `"$` + name + `"`, `$` + name} {
		if strings.Contains(branch, "exit "+word) {
			return true
		}
	}

	return false
}

// TestAPTDownloadWrapperAndFailureBranch pins what the checks of TestLimaProvisioningBoundsTheInstallDownload read from
// an `apt-get install` line: the words of the download stop at its `||`, the kill-after of the `timeout` in front of
// them, and the branch after it the message and the status a timed-out download leaves. The rows below are fixtures
// that hold the words the template now writes - both params, the sources file and the captured status - so they pin the
// readers against a form the template actually holds (issue #819 V1 and V2). The branch names both the ubuntuMirror and
// the ubuntuSecurityMirror params - the grep prints every `URIs:` line of the file, and those lines do not say which
// param each mirror came from - and the sources file itself, never ${PARAM_ubuntuMirror} or
// ${PARAM_ubuntuSecurityMirror}: only the mirror step may read those params, so the one-script rule of issue #498 keeps
// them out of the download's message.
func TestAPTDownloadWrapperAndFailureBranch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		line          string
		wantSeconds   int    // the duration the `timeout` gives the download, 0 for none this reader reads
		wantKillAfter int    // the kill-after that `timeout` grants, 0 for none
		wantBranch    bool   // whether the line holds a `||` branch at all
		wantStatus    string // the variable the branch captures the download's status in, empty for none
		wantExits     bool   // whether the branch exits with that status
	}{
		{
			name: "the-form-issue-819-asks-for",
			line: `timeout --kill-after=15 180 apt-get install -y --no-install-recommends --download-only ${pkgs} || { rc=$?; echo >&2 "issue #819: the 180-second download bound ran out (exit ${rc}); it fetched from the ubuntuMirror and ubuntuSecurityMirror params' mirrors, $(grep -h '^URIs:' /etc/apt/sources.list.d/ubuntu.sources | tr '\n' ' ')- pick a faster one with those params"; exit "${rc}"; }`,

			wantSeconds: aptInstallDownloadTimeoutSeconds, wantKillAfter: aptInstallDownloadKillAfterSeconds,
			wantBranch: true, wantStatus: "rc", wantExits: true,
		},
		{
			name: "the-k-spelling-of-the-kill-after",
			line: `timeout -k 15 180 apt-get install -y --download-only ${pkgs} || { rc=$?; echo >&2 "ran out on the ubuntuMirror and ubuntuSecurityMirror params' mirrors"; exit "${rc}"; }`,

			wantSeconds: aptInstallDownloadTimeoutSeconds, wantKillAfter: aptInstallDownloadKillAfterSeconds,
			wantBranch: true, wantStatus: "rc", wantExits: true,
		},
		{
			name: "a-download-with-no-kill-after-and-no-branch",
			line: `timeout 180 apt-get install -y --no-install-recommends --download-only ${pkgs}`,

			wantSeconds: aptInstallDownloadTimeoutSeconds, wantKillAfter: 0,
		},
		{
			name: "a-branch-that-exits-zero",
			line: `timeout --kill-after=15 180 apt-get install --download-only ${pkgs} || { rc=$?; echo >&2 "ran out"; exit 0; }`,

			wantSeconds: aptInstallDownloadTimeoutSeconds, wantKillAfter: aptInstallDownloadKillAfterSeconds,
			wantBranch: true, wantStatus: "rc", wantExits: false,
		},
		{
			name: "a-branch-that-captures-no-status",
			line: `timeout --kill-after=15 180 apt-get install --download-only ${pkgs} || { echo >&2 "ran out"; exit 1; }`,

			wantSeconds: aptInstallDownloadTimeoutSeconds, wantKillAfter: aptInstallDownloadKillAfterSeconds,
			wantBranch: true, wantStatus: "", wantExits: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := aptInstallCalls([]provisionScript{{script: []string{tc.line}}})
			if len(calls) != 1 {
				t.Fatalf("aptInstallCalls(%q) = %d calls, want 1: a line that runs one `apt-get install`, whatever follows it, is one call (issue #819 V1)", tc.line, len(calls))
			}

			call := calls[0]

			if seconds := timeoutSeconds(call.wrap); seconds != tc.wantSeconds {
				t.Errorf("timeoutSeconds(%q) = %d, want %d: the download's bound is read from the `timeout` in front of its apt-get (issue #819 V1)", call.wrap, seconds, tc.wantSeconds)
			}

			if killAfter := timeoutKillAfterSeconds(call.wrap); killAfter != tc.wantKillAfter {
				t.Errorf("timeoutKillAfterSeconds(%q) = %d, want %d: the kill-after is read from the same `timeout`, in the --kill-after=15 and the -k 15 spelling alike (issue #819 V1)", call.wrap, killAfter, tc.wantKillAfter)
			}

			// The download's own words stop at the `||`: the branch's commands are no part of them, so the packages and
			// the flags of the two halves of the install stay comparable.
			if len(call.words) == 0 || call.words[len(call.words)-1] != "${pkgs}" {
				t.Errorf("aptInstallCalls(%q) reads the download's words as %q, want them to end with %q: the words of the download are those before its `||` (issue #819 V1)", tc.line, call.words, "${pkgs}")
			}

			if slices.Contains(call.words, "echo") || slices.Contains(call.words, "exit") {
				t.Errorf("aptInstallCalls(%q) reads %q into the download's words: the `||` branch is the failure's message, not part of the command that is wrapped and compared (issue #819 V1)", tc.line, call.words)
			}

			branch := aptDownloadFailureBranch(tc.line)
			if hasBranch := branch != ""; hasBranch != tc.wantBranch {
				t.Errorf("aptDownloadFailureBranch(%q) = %q, want a branch: %t: only the `||` after the download is its failure branch (issue #819 V2)", tc.line, branch, tc.wantBranch)
			}

			if status := aptFailureStatus(branch); status != tc.wantStatus {
				t.Errorf("aptFailureStatus(%q) = %q, want %q: the branch's captured status is the `rc` of `rc=$?` (issue #819 V2)", branch, status, tc.wantStatus)
			}

			if exits := aptFailureExitsWith(branch, tc.wantStatus); exits != tc.wantExits {
				t.Errorf("aptFailureExitsWith(%q, %q) = %t, want %t: the branch exits with the status it captured, never with one it chose (issue #819 V2)", branch, tc.wantStatus, exits, tc.wantExits)
			}
		})
	}
}

// TestLimaProvisioningBoundsTheInstallDownload pins issue #819 V1: issue #794's drop-in bounds `apt-get update`'s index
// fetch, but not a mirror that stalls while `apt-get install` downloads its .deb files, where every .deb pays the
// same time-outs one after another, so a stalled mirror outlasts Lima's 600-second boot limit and the maintainer sees
// the generic probe timeout of issue #498 again. The step installs its packages in two calls: a
// `timeout --kill-after=15 180 apt-get install --download-only` that fetches every .deb under a bound of its own, and
// then an `apt-get install --no-download` that unpacks and configures them with no time-out around it, because a
// time-out around the unpack would kill dpkg halfway through a package. A download that runs out of its bound fails
// the step with its own message rather than timeout's bare status (issue #819 V2).
func TestLimaProvisioningBoundsTheInstallDownload(t *testing.T) {
	t.Parallel()

	scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))
	calls := aptInstallCalls(scripts)

	if len(calls) == 0 {
		t.Fatalf("%s's provisioning runs no `apt-get install`, so this test pins nothing: the system step installs the VM's packages with apt-get (issues #498 and #819 V1)", limaTemplateRepoPath)
	}

	download, hasDownload := firstInstallWith(calls, aptDownloadOnlyFlag)
	unpack, hasUnpack := firstInstallWith(calls, aptNoDownloadFlag)

	t.Run("no-install-downloads-unbounded", func(t *testing.T) {
		t.Parallel()

		for _, call := range calls {
			if aptInstallDownloadFlag(call.words) != "" {
				continue
			}

			t.Errorf("%s's `%s`, at %s, carries neither %s nor %s: that call fetches its .deb files with no bound of its own, so a mirror that stalls mid-download keeps it waiting until Lima's %d-second boot limit fails the boot with nothing in it saying which mirror stalled (issue #819 V1). Fetch the packages first with `timeout %d apt-get install %s ...` and then unpack them with `apt-get install %s ...`",
				limaTemplateRepoPath, strings.Join(call.words, " "), describePlace(scripts, call.place), aptDownloadOnlyFlag, aptNoDownloadFlag,
				limaBootLimitSeconds, aptInstallDownloadTimeoutSeconds, aptDownloadOnlyFlag, aptNoDownloadFlag)
		}
	})

	t.Run("the-download-runs-under-the-time-out", func(t *testing.T) {
		t.Parallel()

		if !hasDownload {
			t.Fatalf("%s's provisioning runs no `apt-get install %s`, so nothing bounds the .deb download: the drop-in's time-outs bound `apt-get update`'s index fetch, while every .deb of an install pays them one after another, and a mirror that stalls mid-install outlasts Lima's %d-second boot limit (issue #819 V1)",
				limaTemplateRepoPath, aptDownloadOnlyFlag, limaBootLimitSeconds)
		}

		seconds := timeoutSeconds(download.wrap)
		switch {
		case seconds == 0:
			t.Errorf("%s's `%s`, at %s, is wrapped in no `timeout`: without one the download's bound is the drop-in's time-outs alone, which a stalled mirror pays once per .deb, so the install of the step's packages is as unbounded as it was before issue #819 V1. Wrap it as `timeout %d apt-get install %s ...`",
				limaTemplateRepoPath, strings.Join(download.words, " "), describePlace(scripts, download.place), aptInstallDownloadTimeoutSeconds, aptDownloadOnlyFlag)
		case seconds != aptInstallDownloadTimeoutSeconds:
			t.Errorf("%s's `%s`, at %s, is wrapped in `timeout %d`, want `timeout %d`: the budget of TestAPTBootBudgetWithTheInstallDownload is computed from that N (%s = %s s, inside Lima's %d), so a different bound is argued there first (issue #819 V1)",
				limaTemplateRepoPath, strings.Join(download.words, " "), describePlace(scripts, download.place), seconds, aptInstallDownloadTimeoutSeconds,
				aptSolutionBudget().describe(), aptSeconds(aptSolutionBudget().total()), limaBootLimitSeconds)
		}
	})

	t.Run("the-download-is-killed-after-its-time-out", func(t *testing.T) {
		t.Parallel()

		if !hasDownload {
			t.Fatalf("%s's provisioning runs no `apt-get install %s`, so nothing bounds the .deb download and no kill-after has a bound to follow: the subtest above reports the missing bound (issue #819 V1)",
				limaTemplateRepoPath, aptDownloadOnlyFlag)
		}

		killAfter := timeoutKillAfterSeconds(download.wrap)
		switch {
		case killAfter == 0:
			t.Errorf("%s's `%s`, at %s, is wrapped in `timeout %d` with no --kill-after: a download that ignores SIGTERM keeps running past its bound, so the bound is no hard one and a stalled mirror still outlasts Lima's %d-second boot limit. Wrap it as `timeout --kill-after=%d %d apt-get install %s ...`, so timeout's SIGKILL ends the download %d seconds after its %d (issue #819 V1)",
				limaTemplateRepoPath, strings.Join(download.words, " "), describePlace(scripts, download.place), timeoutSeconds(download.wrap),
				limaBootLimitSeconds, aptInstallDownloadKillAfterSeconds, aptInstallDownloadTimeoutSeconds, aptDownloadOnlyFlag,
				aptInstallDownloadKillAfterSeconds, aptInstallDownloadTimeoutSeconds)
		case killAfter != aptInstallDownloadKillAfterSeconds:
			t.Errorf("%s's `%s`, at %s, grants a `--kill-after` of %d seconds, want %d: the budget of TestAPTBootBudgetWithTheInstallDownload adds the kill-after to the download's bound (%s = %s s, inside Lima's %d), so a different grace period is argued there first (issue #819 V1)",
				limaTemplateRepoPath, strings.Join(download.words, " "), describePlace(scripts, download.place), killAfter, aptInstallDownloadKillAfterSeconds,
				aptSolutionBudget().describe(), aptSeconds(aptSolutionBudget().total()), limaBootLimitSeconds)
		}
	})

	t.Run("a-failed-download-says-which-bound-and-mirror", func(t *testing.T) {
		t.Parallel()

		if !hasDownload {
			t.Fatalf("%s's provisioning runs no `apt-get install %s`, so no download fails and there is no failure message to pin (issue #819 V1)",
				limaTemplateRepoPath, aptDownloadOnlyFlag)
		}

		line := scripts[download.place.step].script[download.place.line]
		place := describePlace(scripts, download.place)
		branch := aptDownloadFailureBranch(line)

		if branch == "" {
			t.Errorf("%s's download, at %s, is followed by no `||` branch, so a download that runs out of its bound ends the step with timeout's status alone: cloud-init-output.log then says neither that it was the download, nor its %d-second bound, nor which mirror the %s and %s params named. Follow it with `|| { rc=$?; echo >&2 \"...the %d-second download bound of issue #819 (exit ${rc})...the %s and %s params' mirrors, $(grep -h '^URIs:' %s | tr '\\n' ' ')...\"; exit \"${rc}\"; }`: name both params, because that grep prints every `URIs:` line of the file and those lines do not say which param each mirror came from, and let the sources file, not ${%s} or ${%s}, say which mirror each holds, because the mirror step is the one script that may read those params - Lima refuses a param no script names, and a second reader would break the one-script rule of issue #498 - so this step has only that file to say which mirror it fetched from (issues #498 and #819 V2)",
				limaTemplateRepoPath, place, aptInstallDownloadTimeoutSeconds, ubuntuMirrorParam, ubuntuSecurityMirrorParam,
				aptInstallDownloadTimeoutSeconds, ubuntuMirrorParam, ubuntuSecurityMirrorParam, ubuntuSourcesPath,
				ubuntuMirrorEnv, ubuntuSecurityMirrorEnv)

			return
		}

		if !strings.Contains(branch, ">&2") {
			t.Errorf("%s's download failure branch, at %s, writes nothing to stderr (`%s`): the message a maintainer reads in cloud-init-output.log is the step's stderr, so a branch that prints only to stdout says nothing where the failure is looked for (issue #819 V2)",
				limaTemplateRepoPath, place, branch)
		}

		if !strings.Contains(branch, strconv.Itoa(aptInstallDownloadTimeoutSeconds)) {
			t.Errorf("%s's download failure branch, at %s, names no %d-second bound (`%s`): the branch is there to say which bound ran out, so it names the download's own %d seconds rather than leaving the maintainer to read timeout's status (issue #819 V2)",
				limaTemplateRepoPath, place, aptInstallDownloadTimeoutSeconds, branch, aptInstallDownloadTimeoutSeconds)
		}

		// The grep prints every `URIs:` line of the file, and those lines do not say which param each mirror came from,
		// so the message names both params - a maintainer picks one or the other mirror - and the sources file, this
		// step's only witness of which mirror it fetched from (the one-script rule of issue #498, reviewer #8).
		var missing []string

		for _, name := range []string{ubuntuMirrorParam, ubuntuSecurityMirrorParam, ubuntuSourcesPath} {
			if !strings.Contains(branch, name) {
				missing = append(missing, name)
			}
		}

		if len(missing) > 0 {
			t.Errorf("%s's download failure branch, at %s, does not name %s (`%s`): the maintainer's first question after a timed-out download is which mirror it fetched from, so the branch names both params the maintainer picks the mirrors with - %s and %s, since the grep prints every `URIs:` line of the file and none of them says which param its mirror came from - and the sources file, %s, whose URIs are this step's only witness of which mirror it fetched from. It cannot print ${%s} or ${%s} itself: the mirror step is the one script that may read those params (the one-script rule of issue #498) (issues #498 and #819 V2)",
				limaTemplateRepoPath, place, missing, branch, ubuntuMirrorParam, ubuntuSecurityMirrorParam, ubuntuSourcesPath, ubuntuMirrorEnv, ubuntuSecurityMirrorEnv)
		}

		status := aptFailureStatus(branch)
		if status == "" {
			t.Errorf("%s's download failure branch, at %s, captures no status (`%s`): a branch that exits a status of its own hides timeout's, so a killed download and a failed one look the same. Capture it first, as `rc=$?`, and exit it (issue #819 V2)",
				limaTemplateRepoPath, place, branch)

			return
		}

		if !aptFailureExitsWith(branch, status) {
			t.Errorf("%s's download failure branch, at %s, does not exit with the status it captured in %s (`%s`): the step must still fail when the download does, with timeout's status - 124 when SIGTERM ended it, 137 when the kill-after's SIGKILL did - and not with one the branch chose (issue #819 V2)",
				limaTemplateRepoPath, place, status, branch)
		}
	})

	t.Run("the-unpack-runs-under-no-time-out", func(t *testing.T) {
		t.Parallel()

		if !hasUnpack {
			t.Fatalf("%s's provisioning runs no `apt-get install %s`, so the download and the unpack are one call, which a time-out around it would kill mid-install: after `timeout %d apt-get install %s ...` the packages must be unpacked with `apt-get install %s ...` and no time-out around it, or a slow dpkg leaves them half configured (issue #819 V1)",
				limaTemplateRepoPath, aptNoDownloadFlag, aptInstallDownloadTimeoutSeconds, aptDownloadOnlyFlag, aptNoDownloadFlag)
		}

		if seconds := timeoutSeconds(unpack.wrap); seconds > 0 {
			t.Errorf("%s's `%s`, at %s, is wrapped in `timeout %d`: a time-out around the unpack kills dpkg with nothing to resume from - a package left half configured, and the VM's next boot runs the step again on a dpkg nobody asked to interrupt, while a killed download is simply fetched again. Only the download runs under `timeout` (issue #819 V1)",
				limaTemplateRepoPath, strings.Join(unpack.words, " "), describePlace(scripts, unpack.place), seconds)
		} else if len(unpack.wrap) > 0 {
			t.Errorf("%s's `%s`, at %s, is wrapped in `%s`: the unpack runs dpkg, which must run bare - a wrapper that ends it halfway through a package leaves that package half configured, and the step's next run finds a dpkg nobody asked to interrupt - so no word belongs in front of the unpack's apt-get, `timeout` included. Only the download runs wrapped (issue #819 V1)",
				limaTemplateRepoPath, strings.Join(unpack.words, " "), describePlace(scripts, unpack.place), strings.Join(unpack.wrap, " "))
		}
	})

	t.Run("the-download-comes-first-and-installs-the-same", func(t *testing.T) {
		t.Parallel()

		if !hasDownload || !hasUnpack {
			t.Fatalf("%s's provisioning does not run both `apt-get install %s` and `apt-get install %s`, which the subtests above report: this one pins their order and their packages (issue #819 V1)",
				limaTemplateRepoPath, aptDownloadOnlyFlag, aptNoDownloadFlag)
		}

		if !before(download.place, unpack.place) {
			t.Errorf("%s's `%s`, at %s, comes after its `%s`, at %s: the unpack runs before anything is downloaded, so apt fetches the .deb files itself with no bound of its own - the very call issue #819 V1 splits (issue #819 V1)",
				limaTemplateRepoPath, strings.Join(download.words, " "), describePlace(scripts, download.place), strings.Join(unpack.words, " "), describePlace(scripts, unpack.place))
		}

		if diff := cmp.Diff(aptInstallRequest(download.words), aptInstallRequest(unpack.words)); diff != "" {
			t.Errorf("%s's two halves of the install differ in the flags and the packages they name (-%s +%s): the download must fetch what the unpack installs, so the packages and their flags are the same on both calls (issue #819 V1):\n%s",
				limaTemplateRepoPath, aptDownloadOnlyFlag, aptNoDownloadFlag, diff)
		}
	})
}

// aptBootBudget is what the VM's boot costs in the worst case: issue #794's bound on `apt-get update`'s index fetch,
// issue #819 V1's bound on the install's download and its kill-after, and the margin the rest of the boot is assumed
// to get.
type aptBootBudget struct {
	values    aptTimeouts // the drop-in's values, whose worst failure is the index fetch's bound
	download  int         // N: the seconds `timeout` gives `apt-get install --download-only`
	killAfter int         // the grace period that `timeout` grants after SIGTERM before SIGKILL
	margin    int         // the seconds the rest of the boot is assumed to cost
}

// aptSolutionBudget is the budget the template is judged by: issue #794's measured values, issue #819 V1's download
// bound and kill-after, and the assumed margin for the rest of the boot. TestAPTBootBudgetWithTheInstallDownload judges
// the template's own values by the same arithmetic.
func aptSolutionBudget() aptBootBudget {
	return aptBootBudget{
		values:    aptTimeouts{http: aptTimeoutSeconds, https: aptTimeoutSeconds, retries: aptRetries},
		download:  aptInstallDownloadTimeoutSeconds,
		killAfter: aptInstallDownloadKillAfterSeconds,
		margin:    aptBootMarginSeconds,
	}
}

// total is the boot's worst case: the dearest failure of a failed index fetch - the stalled archive host's three
// index files, 273 s at issue #794's values - then the download's bound and its kill-after, then the rest of the
// boot's margin.
func (b aptBootBudget) total() time.Duration {
	return aptWorstCase(b.values).cost + time.Duration(b.download)*time.Second + time.Duration(b.killAfter)*time.Second +
		time.Duration(b.margin)*time.Second
}

// describe renders a budget for a failure message.
func (b aptBootBudget) describe() string {
	worst := aptWorstCase(b.values)

	return "the index fetch's " + aptSeconds(worst.cost) + " s (" + worst.name + " at " + strconv.Itoa(b.values.timeout()) +
		"-second time-outs and " + strconv.Itoa(b.values.retries) + " retries) + the download bound's " + strconv.Itoa(b.download) +
		" s + the kill-after's " + strconv.Itoa(b.killAfter) + " s + the rest of the boot's assumed " + strconv.Itoa(b.margin) + " s"
}

// TestAPTBootBudgetWithTheInstallDownload pins the arithmetic issue #819 V1 adds to issue #794's: the index fetch's
// bound, the install's download bound, its kill-after and an assumed margin for the rest of the boot, one after
// another, must stay under Lima's 600-second boot limit. At issue #794's values (15 seconds, 2 retries) the stalled
// archive host costs 273 seconds, the download's bound is 180 and its kill-after 15, and the margin is 120, so apt's
// share of the boot plus the margin is 588 seconds - 12 under the limit. The later curl downloads of the provisioning
// are not bounded at all, so the margin is an assumption, not a measurement (a follow-up issue). The table also pins
// where the boundary lies, so a later change of any of the four is argued here first, and the last subtest judges the
// template itself by the same arithmetic.
func TestAPTBootBudgetWithTheInstallDownload(t *testing.T) {
	t.Parallel()

	measured := aptTimeouts{http: aptTimeoutSeconds, https: aptTimeoutSeconds, retries: aptRetries}

	cases := []struct {
		name       string
		budget     aptBootBudget
		wantTotal  string // the sum, in seconds
		wantWithin bool   // whether the sum stays under limaBootLimitSeconds
	}{
		{
			name:       "the-values-of-issue-819",
			budget:     aptSolutionBudget(),
			wantTotal:  "588",
			wantWithin: true,
		},
		{
			name:       "the-largest-download-bound-that-fits",
			budget:     aptBootBudget{values: measured, download: 191, killAfter: aptInstallDownloadKillAfterSeconds, margin: aptBootMarginSeconds},
			wantTotal:  "599",
			wantWithin: true,
		},
		{
			name:       "one-second-more-does-not",
			budget:     aptBootBudget{values: measured, download: 192, killAfter: aptInstallDownloadKillAfterSeconds, margin: aptBootMarginSeconds},
			wantTotal:  "600",
			wantWithin: false,
		},
		{
			name:       "a-download-bound-a-minute-too-long",
			budget:     aptBootBudget{values: measured, download: aptInstallDownloadTimeoutSeconds + 60, killAfter: aptInstallDownloadKillAfterSeconds, margin: aptBootMarginSeconds},
			wantTotal:  "648",
			wantWithin: false,
		},
		{
			name:       "no-margin-for-the-rest-of-the-boot",
			budget:     aptBootBudget{values: measured, download: aptInstallDownloadTimeoutSeconds, killAfter: aptInstallDownloadKillAfterSeconds, margin: 0},
			wantTotal:  "468",
			wantWithin: true,
		},
		{
			name:       "the-shortest-time-out-the-floor-allows",
			budget:     aptBootBudget{values: aptTimeouts{http: aptTimeoutFloorSeconds, https: aptTimeoutFloorSeconds, retries: aptRetries}, download: aptInstallDownloadTimeoutSeconds, killAfter: aptInstallDownloadKillAfterSeconds, margin: aptBootMarginSeconds},
			wantTotal:  "498",
			wantWithin: true,
		},
		{
			name:       "the-values-of-issue-498",
			budget:     aptBootBudget{values: aptTimeouts{http: 30, https: 30, retries: 5}, download: aptInstallDownloadTimeoutSeconds, killAfter: aptInstallDownloadKillAfterSeconds, margin: aptBootMarginSeconds},
			wantTotal:  "1426",
			wantWithin: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			total := tc.budget.total()

			if got := aptSeconds(total); got != tc.wantTotal {
				t.Errorf("the boot's worst case for %s is %s s, want %s s: the sum is the index fetch's bound + the download's + the rest of the boot's, and a row that changes means the budget the template is judged by changed with it (issue #819 V1)",
					tc.budget.describe(), got, tc.wantTotal)
			}

			if within := total < limaBootLimitSeconds*time.Second; within != tc.wantWithin {
				t.Errorf("the boot's worst case for %s is %s s, which is under Lima's %d-second boot limit: %t, want %t. Past the limit make vm-create fails with the generic probe timeout of issue #498, saying neither which mirror stalled nor that the download was the reason (issue #819 V1)",
					tc.budget.describe(), aptSeconds(total), limaBootLimitSeconds, within, tc.wantWithin)
			}
		})
	}

	t.Run("the-template-fits-the-boot-budget", func(t *testing.T) {
		t.Parallel()

		scripts := provisionScripts(t, readRepoFile(t, limaTemplateRepoPath))

		dropin, ok := firstLine(scripts, aptTimeoutsDropin)
		if !ok {
			t.Fatalf("%s never names %s, so the budget has no index-fetch bound to add (issue #794)", limaTemplateRepoPath, aptTimeoutsDropin)
		}

		values, valuesOK := aptDropinValues(t, scripts[dropin.step].text())
		if !valuesOK {
			t.Fatalf("%s's drop-in %s sets no values this test can judge, which aptDropinValues reported (issue #794)", limaTemplateRepoPath, aptTimeoutsDropin)
		}

		download, killAfter := 0, 0

		for _, call := range aptInstallCalls(scripts) {
			if aptInstallDownloadFlag(call.words) == aptDownloadOnlyFlag && timeoutSeconds(call.wrap) > 0 {
				download, killAfter = timeoutSeconds(call.wrap), timeoutKillAfterSeconds(call.wrap)

				break
			}
		}

		if download == 0 {
			t.Fatalf("%s's `apt-get install` of the step's packages is wrapped in no `timeout <N> ... %s`, so the .deb download has no bound of its own and the boot's worst case has no N to add: the index fetch's bound plus however long a stalled mirror keeps the install waiting, which is unbounded (issue #819 V1)",
				limaTemplateRepoPath, aptDownloadOnlyFlag)
		}

		if killAfter == 0 {
			// No failure of its own: TestLimaProvisioningBoundsTheInstallDownload requires the kill-after, and the sum
			// below adds the grace period the template actually grants, which is none until that test is met.
			t.Logf("%s's `timeout <N> ... %s` grants no --kill-after, so the sum below adds none (issue #819 V1)", limaTemplateRepoPath, aptDownloadOnlyFlag)
		}

		budget := aptBootBudget{values: values, download: download, killAfter: killAfter, margin: aptBootMarginSeconds}

		if total := budget.total(); total >= limaBootLimitSeconds*time.Second {
			t.Errorf("%s's boot costs up to %s s in the worst case, want under %d s: %s. Lima fails the boot past %d seconds with the generic probe timeout of issue #498, so the values of issues #794 and #819 V1 do not fit together and one of them is measured again (issue #819 V1)",
				limaTemplateRepoPath, aptSeconds(total), limaBootLimitSeconds, budget.describe(), limaBootLimitSeconds)
		}
	})
}

// limaBaseTemplates returns the entries of dev/lima.yaml's top-level base: list, in the order the template names them:
// Lima's image templates, such as template:_images/ubuntu-26.04 (issue #819 V3).
func limaBaseTemplates(t *testing.T, template string) []string {
	t.Helper()

	lines := strings.Split(template, "\n")

	start := slices.Index(lines, "base:")
	if start < 0 {
		t.Fatalf("%s has no top-level base: list, so nothing says which Ubuntu release the VM runs and the apt budget cannot be pinned to one (issue #819 V3)", limaTemplateRepoPath)
	}

	var entries []string

	for _, line := range lines[start+1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if !strings.HasPrefix(line, "  - ") {
			break
		}

		entries = append(entries, strings.TrimSpace(strings.TrimPrefix(line, "  - ")))
	}

	if len(entries) == 0 {
		t.Fatalf("%s's base: block names no entry, so the VM has no Ubuntu image at all (issue #819 V3)", limaTemplateRepoPath)
	}

	return entries
}

// TestLimaBaseNamesTheMeasuredUbuntuRelease pins issue #819 V3: the drop-in's values and the install's download bound
// were measured on Ubuntu 26.04's apt 3.2 (issue #794), and the template's base was the floating
// `template:_images/ubuntu-lts`, which moves to another release without any offline test seeing it. The base names
// that release's own image template instead, and nothing else: Lima merges every base entry into the VM it boots, so a
// second, floating entry would put another Ubuntu beside the measured one. A move is then a test failure that says
// what to do about it: re-measure the budget on the release the base names and update measuredUbuntuRelease.
func TestLimaBaseNamesTheMeasuredUbuntuRelease(t *testing.T) {
	t.Parallel()

	entries := limaBaseTemplates(t, readRepoFile(t, limaTemplateRepoPath))
	want := []string{limaBaseImagePrefix + measuredUbuntuRelease}

	if slices.Equal(entries, want) {
		return
	}

	t.Errorf("%s's base list is [%s], want exactly [%s]: the VM must run the Ubuntu %s the apt budget was measured on and no other, since Lima merges every base entry into the one VM, so an extra floating template such as %s would put a release nothing was measured against beside the measured one. If the base moved off the measured release, re-measure the apt budget (issue #819 V3, issue #794) and update the measuredUbuntuRelease constant in this file to the release the base names: the drop-in's values (%d-second transfer time-outs and %d retries), the install's %d-second download bound and its %d-second kill-after are what issue #819 V1's budget adds up, and an apt that is not the one they were measured against can fail a stalled mirror for longer or for less",
		limaTemplateRepoPath, strings.Join(entries, ", "), strings.Join(want, ", "), measuredUbuntuRelease, limaBaseImagePrefix+"ubuntu-lts",
		aptTimeoutSeconds, aptRetries, aptInstallDownloadTimeoutSeconds, aptInstallDownloadKillAfterSeconds)
}
