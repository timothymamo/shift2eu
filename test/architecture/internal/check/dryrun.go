package check

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// The actions the dry run and the release share, which must run at the same
// commit in both.
const (
	setupBuildxName = "docker/setup-buildx-action"
	metadataName    = "docker/metadata-action"
	buildPushName   = "docker/build-push-action"
	sbomActionName  = "anchore/sbom-action"
)

// sharedActions are the actions the dry run and the release share.
var sharedActions = []string{setupBuildxName, metadataName, buildPushName, sbomActionName}

// buildSettings are the with: keys of the multi-platform build that the
// release's image rests on, compared between the dry run and the release.
var buildSettings = []string{"platforms", "annotations", "provenance", "sbom"}

// sbomSettings are the with: keys of anchore/sbom-action compared between the
// dry run and the release.
var sbomSettings = []string{"format", "syft-version"}

// The latest decision: the release's job that makes it, the id of the step
// that makes it in each document, the flavor: through which metadata-action
// reads it, the line of its run: block that picks the highest release tag,
// and the source of the tags that line reads in each document.
const (
	releaseLatestJob = "latest"
	releaseLatestID  = "decide"
	ciLatestID       = "latest"
	releaseFlavor    = "latest=${{ needs." + releaseLatestJob + ".outputs.latest }}"
	ciFlavorPrefix   = "latest=${{ steps." + ciLatestID + ".outputs."
	flavorSuffix     = " }}"
	latestFlavor     = "latest=<the latest decision>"
	highestLine      = `highest="$(`
	releaseTagSource = `git tag -l 'v*.*.*' --merged refs/remotes/origin/main`
	ciTagSource      = `printf '%s\n' "$@"`
)

// workflowStep is one step of a job, as the dry run check reads it.
type workflowStep struct {
	num int
	// action is the action the step runs, without its commit; "" for a run:
	// step.
	action string
	// commit is what follows the @ of uses:.
	commit string
	// with are the step's with: entries by key.
	with map[string]yamlread.Entry
	// id is the step's id:, "" for none.
	id string
	// run is the step's run: entry, read only when hasRun.
	run    yamlread.Entry
	hasRun bool
	// keys are the step's keys, in the order it writes them.
	keys []string
}

// workflowJob is one job, as the dry run check reads it.
type workflowJob struct {
	// env is the job's env: mapping.
	env   map[string]string
	steps []workflowStep
}

// DryRunMirrorsRelease returns a message for every way the image job of
// ci.yml, the dry run, has drifted from the image and sbom jobs of
// release.yml, documents ci and release, for the one image the release
// publishes: the CLI's (jobs image and sbom; issue #393). What the two publish
// differs by design (an OCI
// archive against a push, a sample tag against the pushed one), so it compares
// the fields the release's builds and SBOMs rest on:
//
//   - no line of ci.yml's image job, a comment included, names shift2eu-server
//     or openapi in any case: the release publishes the CLI alone, so its dry
//     run may name neither either (issue #393);
//   - docker/setup-buildx-action, docker/metadata-action,
//     docker/build-push-action and anchore/sbom-action run at the same
//     commit in both;
//   - the BuildKit image of driver-opts is the same tag and digest as the
//     image job's, with each ${{ env.NAME }} of the dry run read from its
//     job's env:;
//   - the dry run's multi-platform build of the image (its
//     build-push-action step without load: true and without a target:, of which
//     there must be exactly one) has the release build's target, platforms,
//     annotations,
//     provenance and sbom, and writes an OCI archive (outputs:
//     type=oci,dest=<path>);
//   - the one anchore/sbom-action step of the dry run that
//     reads that archive (image: oci-archive:<path>) has the release's format
//     and syft-version;
//   - every metadata-action step of the dry run has the release's image name,
//     and its tags, once an enable= that reads an output of the step id:
//     release-flags (a step with only name, id and run, whose output names and
//     sample tags are plain words) is written back as the rule that step's
//     function applies
//     (exactly case "$1" in *-*) echo false ;; *) echo true ;; esac, the
//     shell form of !contains(<tag>, '-')) on the sample its echo line gives,
//     the sample tag of their ,value=<sample> is dropped and the sample,
//     quoted or not, is replaced by github.ref_name, are exactly the
//     release's tags;
//   - the release's metadata-action reads latest from its latest job's
//     output alone (flavor: latest=${{ needs.latest.outputs.latest }}), and
//     every one of the dry run's from an output of its own step id: latest;
//   - the line of the run: block of the latest job's step id: decide that
//     picks the highest tag, the one starting highest="$(, of which there
//     must be exactly one, is the dry run's line in its latest step once the
//     release's tag source, git tag -l 'v*.*.*' --merged
//     refs/remotes/origin/main, is replaced by the dry run's printf '%s\n'
//     "$@": the same filter, sort and pick, on sample tags;
//   - the verify job's step whose run: names <image>:$TAG
//     (exactly one) runs the image with at least one line starting docker
//     run, none continued onto the next line, and each such line, its image
//     argument "$IMAGE" set aside, is a line of a run: step of the dry run's
//     image job that runs that image's own dry-run build ("$IMAGE"): the same
//     flags and the same command, on the image the dry run built (issue #99).
func DryRunMirrorsRelease(ci, release []byte) []string {
	r := &schemaReader{}

	ciJob, ok := r.readJob(ci, "ci.yml", "image")
	if !ok {
		return r.messages
	}

	// The image job stands in for the release's, so no line of it, comments
	// and the job's trailing ones included, may name a retired name either
	// (issue #393).
	r.messages = append(r.messages, retiredNameMessagesInJob(ci, "image")...)

	// The release's image and sbom jobs, in releaseImages' order: the CLI's
	// alone.
	perImage := make([][]workflowStep, 0, len(releaseImages))

	for _, img := range releaseImages {
		imageJob, ok := r.readJob(release, "release.yml", img.imageJob)
		if !ok {
			return r.messages
		}

		sbomJob, ok := r.readJob(release, "release.yml", img.sbomJob)
		if !ok {
			return r.messages
		}

		perImage = append(perImage, slices.Concat(imageJob.steps, sbomJob.steps))
	}

	verify, ok := r.readJob(release, "release.yml", verifyJob)
	if !ok {
		return r.messages
	}

	// The job that decides, once per run, whether the tag is the latest
	// release: the image and GitHub's "Latest" release follow it.
	latest, ok := r.readJob(release, "release.yml", releaseLatestJob)
	if !ok {
		return r.messages
	}

	d := dryRun{r: r, ciRaw: rawLines(ci), releaseRaw: rawLines(release)}

	d.pins(ciJob.steps, slices.Concat(perImage...))

	for i, img := range releaseImages {
		d.buildkit(ciJob, perImage[i], img)

		if oci, ok := d.build(ciJob.steps, perImage[i], img); ok {
			d.sbom(ciJob.steps, perImage[i], img, oci)
		}
	}

	// The tag rules and the flavor are the image's.
	cli := perImage[0]
	d.tags(ciJob.steps, cli)
	d.flavor(ciJob.steps, cli)
	d.highest(ciJob.steps, latest.steps)

	for _, img := range releaseImages {
		d.containerRun(ciJob.steps, verify.steps, img)
	}

	d.site(ci, release)

	return r.messages
}

// The site's bundle and programs in the dry run (PRD #297 milestone 3): the
// ci.yml jobs that build them before the archive check and smoke-test the
// bundle, the step of the archive check, the release's smoke-test and
// programs jobs, and the actions the smoke-test job shares with ci.yml's
// browser job.
const (
	ciTestJob           = "test-tools"
	ciBrowserJob        = "browser"
	releaseSiteBrowser  = "site-browser"
	releaseSitePrograms = "site-programs"
	siteBuildRun        = "make site"
	siteProgramsRun     = "make site-programs"
	archiveCheckRun     = ".github/scripts/verify-archives.sh"
)

// ciSiteUnpackRun is the script of ci.yml's browser job that unpacks the
// bundle make site built: release.yml's site-browser check and unpack without
// its digest check, which reads the site job's output, a job CI does not have,
// and with the archive under the untagged build's version, dev, the one make
// site alone gives it.
var ciSiteUnpackRun = strings.Join([]string{
	strictShell,
	"mkdir " + siteUnpackedDir,
	`tar -xzf "bin/shift2eu-site_dev.tar.gz" -C ` + siteUnpackedDir,
}, "\n")

// siteBrowserActions are the actions ci.yml's browser job and release.yml's
// site-browser job share, which must run at the same commit in both.
var siteBrowserActions = []string{"actions/checkout", "actions/setup-go"}

// site checks the site's bundle in the dry run against the release: ci.yml's
// test job runs make site before the archive check, so the snapshot's
// checksums.txt lists the bundle as the release's does, and make
// site-programs before it too, the step release.yml's site-programs job must
// run, so a pull request builds the programs the deploy and the live check
// run; ci.yml's browser job
// takes the release's own path to a real Chromium, in this order: make site,
// the archive unpacked into bin/release-bundle (ciSiteUnpackRun), and make
// test-browser TEST_BROWSER_BUNDLE=bin/release-bundle, the very step
// release.yml's site-browser job runs on the bundle its site job built, with
// checkout and setup-go at the same commits.
func (d dryRun) site(ci, release []byte) {
	if test, ok := d.r.readJob(ci, "ci.yml", ciTestJob); ok {
		build, check := runIndex(d.ciRaw, test.steps, siteBuildRun), runIndex(d.ciRaw, test.steps, archiveCheckRun)

		switch {
		case build < 0:
			d.r.fail("ci.yml: jobs: %s holds no step that runs %s, want one before %s: the snapshot's checksums.txt lists the site's bundle, as the release's does, only when it is there (PRD #297 milestone 3)", ciTestJob, siteBuildRun, archiveCheckRun)
		case check >= 0 && build > check:
			d.r.fail("ci.yml: jobs: %s runs %s (line %d) after %s (line %d), want it before: the snapshot's checksums.txt lists the site's bundle only when it is there (PRD #297 milestone 3)", ciTestJob, siteBuildRun, test.steps[build].num, archiveCheckRun, test.steps[check].num)
		}

		programs := runIndex(d.ciRaw, test.steps, siteProgramsRun)

		switch {
		case programs < 0:
			d.r.fail("ci.yml: jobs: %s holds no step that runs exactly %s, want one before %s: every pull request builds the site's two programs as release.yml's %s job builds them (PRD #297 milestone 3)", ciTestJob, siteProgramsRun, archiveCheckRun, releaseSitePrograms)
		case check >= 0 && programs > check:
			d.r.fail("ci.yml: jobs: %s runs %s (line %d) after %s (line %d), want it before, beside make site (PRD #297 milestone 3)", ciTestJob, siteProgramsRun, test.steps[programs].num, archiveCheckRun, test.steps[check].num)
		}
	}

	if programs, ok := d.r.readJob(release, "release.yml", releaseSitePrograms); ok && runIndex(d.releaseRaw, programs.steps, siteProgramsRun) < 0 {
		d.r.fail("release.yml: jobs: %s holds no step that runs exactly %s, the step ci.yml's %s job runs too (PRD #297 milestone 3)", releaseSitePrograms, siteProgramsRun, ciTestJob)
	}

	browser, ok := d.r.readJob(ci, "ci.yml", ciBrowserJob)
	if !ok {
		return
	}

	siteBrowser, ok := d.r.readJob(release, "release.yml", releaseSiteBrowser)
	if !ok {
		return
	}

	d.browserPath(browser)

	if runIndex(d.releaseRaw, siteBrowser.steps, siteBrowserRun) < 0 {
		d.r.fail("release.yml: jobs: %s holds no step that runs exactly %s: the step ci.yml's %s job runs too, on the bundle the site job built and the release attests, never one the recipe builds itself (PRD #297 milestone 3)", releaseSiteBrowser, siteBrowserRun, ciBrowserJob)
	}

	for _, action := range siteBrowserActions {
		ciSteps, releaseSteps := stepsOf(browser.steps, action), stepsOf(siteBrowser.steps, action)
		if len(ciSteps) == 0 || len(releaseSteps) == 0 {
			d.r.fail("%s runs in %d steps of ci.yml's %s job and %d of release.yml's %s job, want both", action, len(ciSteps), ciBrowserJob, len(releaseSteps), releaseSiteBrowser)

			continue
		}

		want := releaseSteps[0].commit

		for _, s := range slices.Concat(ciSteps, releaseSteps) {
			if s.commit != want {
				d.r.fail("%s runs at %s (line %d) and at %s (line %d), want one commit in ci.yml's %s job and release.yml's %s job", action, s.commit, s.num, want, releaseSteps[0].num, ciBrowserJob, releaseSiteBrowser)
			}
		}
	}
}

// browserPath checks that ci.yml's browser job runs make site, then unpacks
// its archive into bin/release-bundle exactly as ciSiteUnpackRun does, then
// runs the release's smoke test on that directory, so the path the release
// takes to a real Chromium at a tag is one a pull request has already run.
func (d dryRun) browserPath(browser workflowJob) {
	build := runIndex(d.ciRaw, browser.steps, siteBuildRun)
	unpack := d.scriptIndex(d.ciRaw, browser.steps, ciSiteUnpackRun)
	smoke := runIndex(d.ciRaw, browser.steps, siteBrowserRun)

	if build < 0 {
		d.r.fail("ci.yml: jobs: %s holds no step that runs %s, want one before the unpack of its archive into %s: the release's site-browser job smoke-tests the bundle make site built (PRD #297 milestone 3)", ciBrowserJob, siteBuildRun, siteUnpackedDir)
	}

	if unpack < 0 {
		d.r.fail("ci.yml: jobs: %s holds no step whose script is exactly %q, the unpack of make site's archive into %s that release.yml's %s job runs, without its digest check and under the untagged version dev (PRD #297 milestone 3)", ciBrowserJob, ciSiteUnpackRun, siteUnpackedDir, releaseSiteBrowser)
	}

	if smoke < 0 {
		d.r.fail("ci.yml: jobs: %s holds no step that runs exactly %s, the step release.yml's %s job runs on the release's bundle: plain make test-browser smoke-tests a bundle the recipe builds itself (PRD #297 milestone 3)", ciBrowserJob, siteBrowserRun, releaseSiteBrowser)
	}

	if build >= 0 && unpack >= 0 && build > unpack {
		d.r.fail("ci.yml: jobs: %s runs %s (line %d) after the unpack of its archive (line %d), want it before (PRD #297 milestone 3)", ciBrowserJob, siteBuildRun, browser.steps[build].num, browser.steps[unpack].num)
	}

	if unpack >= 0 && smoke >= 0 && unpack > smoke {
		d.r.fail("ci.yml: jobs: %s runs %s (line %d) before the unpack of the bundle into %s (line %d), want it after (PRD #297 milestone 3)", ciBrowserJob, siteBrowserRun, browser.steps[smoke].num, siteUnpackedDir, browser.steps[unpack].num)
	}
}

// scriptIndex returns the index of the first of steps, of the document raw,
// whose run: script (script) is exactly script, or -1 for none.
func (d dryRun) scriptIndex(raw []string, steps []workflowStep, script string) int {
	for i, s := range steps {
		if s.hasRun && strings.TrimRight(d.script(raw, s), "\n") == script {
			return i
		}
	}

	return -1
}

// runIndex returns the index of the first of steps, of the document raw,
// whose run: is exactly command, or -1 for none.
func runIndex(raw []string, steps []workflowStep, command string) int {
	for i, s := range steps {
		if !s.hasRun {
			continue
		}

		if value, err := (&schemaReader{raw: raw}).value(s.run); err == nil && value == command {
			return i
		}
	}

	return -1
}

// dryRun compares the dry run with the release.
type dryRun struct {
	r                 *schemaReader
	ciRaw, releaseRaw []string
}

// rawLines returns the lines of doc with their line ends removed.
func rawLines(doc []byte) []string {
	raw := strings.Split(string(doc), "\n")
	for i := range raw {
		raw[i] = strings.TrimSuffix(raw[i], "\r")
	}

	return raw
}

// retiredNameMessagesInJob returns a message for every raw line of the job key
// of doc, from the job's key line to the last line of the job, that names a
// retired name (retiredNameMessages). The job runs to the line before the next
// job's key, or to the end of the document for the last job, so the comment
// lines the YAML reader drops are the job's own too. A document the reader
// cannot read yields no message here: readJob fails on it and reports why.
func retiredNameMessagesInJob(doc []byte, key string) []string {
	lines, err := yamlread.SplitLines(doc)
	if err != nil {
		return nil
	}

	jobs, err := yamlread.Walk(lines, "jobs")
	if err != nil {
		return nil
	}

	entries, err := yamlread.Mapping(jobs)
	if err != nil {
		return nil
	}

	raw := rawLines(doc)

	for i, e := range entries {
		if e.Key != key {
			continue
		}

		end := len(raw)
		if i+1 < len(entries) {
			end = entries[i+1].Num - 1
		}

		var messages []string

		for _, line := range raw[e.Num-1 : end] {
			messages = append(messages, retiredNameMessages(strings.TrimSpace(line))...)
		}

		return messages
	}

	return nil
}

// readJob reads the job key of the workflow doc, called file in a message.
func (r *schemaReader) readJob(doc []byte, file, key string) (workflowJob, bool) {
	lines, err := yamlread.SplitLines(doc)
	if err != nil {
		r.fail("%s: %v", file, err)

		return workflowJob{}, false
	}

	block, err := yamlread.Walk(lines, "jobs", key)
	if err != nil {
		r.fail("%s: %v", file, err)

		return workflowJob{}, false
	}

	entries, err := yamlread.Mapping(block)
	if err != nil {
		r.fail("%s: jobs: %s: %v", file, key, err)

		return workflowJob{}, false
	}

	job := workflowJob{env: map[string]string{}}
	path := file + ": jobs: " + key

	for _, e := range entries {
		switch e.Key {
		case "env":
			env, ok := r.jobEnv(e, path+": env")
			if !ok {
				return workflowJob{}, false
			}

			job.env = env
		case "steps":
			steps, ok := r.workflowSteps(e, path+": steps")
			if !ok {
				return workflowJob{}, false
			}

			job.steps = steps
		}
	}

	return job, true
}

// jobEnv reads e, a job's env:, as one line per variable: an upper-case name
// and a scalar.
func (r *schemaReader) jobEnv(e yamlread.Entry, path string) (map[string]string, bool) {
	lines := r.block(e, path)
	if lines == nil {
		return nil, false
	}

	env := map[string]string{}

	for _, l := range lines {
		name, rest, found := strings.Cut(l.Text, ": ")
		if l.Indent != lines[0].Indent || !found || name == "" || strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "" {
			r.fail("line %d: %s: %q is not one variable this reader understands", l.Num, path, l.Text)

			return nil, false
		}

		value, err := yamlread.Scalar(strings.TrimSpace(rest))
		if err != nil {
			r.fail("line %d: %s: %s: %v", l.Num, path, name, err)

			return nil, false
		}

		if _, repeated := env[name]; repeated {
			r.fail("line %d: %s: %s is repeated", l.Num, path, name)

			return nil, false
		}

		env[name] = value
	}

	return env, true
}

// workflowSteps reads e, a job's steps:, keeping each step's keys and its
// id:, uses:, with: and run:.
func (r *schemaReader) workflowSteps(e yamlread.Entry, path string) ([]workflowStep, bool) {
	block := r.block(e, path)
	if block == nil {
		return nil, false
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		r.fail("%s: %v", path, err)

		return nil, false
	}

	steps := make([]workflowStep, 0, len(items))

	for i, it := range items {
		stepPath := fmt.Sprintf("%s: step %d (line %d)", path, i+1, it.Num)

		entries, err := yamlread.Mapping(it.Lines)
		if err != nil {
			r.fail("%s: %v", stepPath, err)

			return nil, false
		}

		step := workflowStep{num: it.Num, with: map[string]yamlread.Entry{}}

		for _, se := range entries {
			step.keys = append(step.keys, se.Key)

			switch se.Key {
			case "id":
				id, err := yamlread.Single(se)
				if err != nil {
					r.fail("%s: %v", stepPath, err)

					return nil, false
				}

				step.id = id
			case "run":
				step.run, step.hasRun = se, true
			case "uses":
				uses, err := yamlread.Single(se)
				if err != nil {
					r.fail("%s: %v", stepPath, err)

					return nil, false
				}

				step.action, step.commit, _ = strings.Cut(uses, "@")
			case "with":
				with, err := yamlread.Mapping(r.block(se, stepPath+": with"))
				if err != nil {
					r.fail("%s: with: %v", stepPath, err)

					return nil, false
				}

				for _, w := range with {
					step.with[w.Key] = w
				}
			}
		}

		steps = append(steps, step)
	}

	return steps, true
}

// stepsOf returns the steps of steps that run action.
func stepsOf(steps []workflowStep, action string) []workflowStep {
	var out []workflowStep

	for _, s := range steps {
		if s.action == action {
			out = append(out, s)
		}
	}

	return out
}

// one returns the one step of steps that runs action in file's job.
func (d dryRun) one(steps []workflowStep, file, action string) (workflowStep, bool) {
	found := stepsOf(steps, action)
	if len(found) != 1 {
		d.r.fail("%s holds %d %s steps, want exactly 1", file, len(found), action)

		return workflowStep{}, false
	}

	return found[0], true
}

// withValue reads key of the with: of s, a step of the document raw, called
// path in a message.
func (d dryRun) withValue(raw []string, s workflowStep, path, key string) (string, bool) {
	e, found := s.with[key]
	if !found {
		d.r.fail("%s (line %d) holds no with: %s", path, s.num, key)

		return "", false
	}

	value, err := (&schemaReader{raw: raw}).value(e)
	if err != nil {
		d.r.fail("%s (line %d): with: %s: %v", path, s.num, key, err)

		return "", false
	}

	return value, true
}

// pins checks that every shared action runs at one commit in both documents.
func (d dryRun) pins(ci, release []workflowStep) {
	for _, action := range sharedActions {
		ciSteps, releaseSteps := stepsOf(ci, action), stepsOf(release, action)
		if len(ciSteps) == 0 || len(releaseSteps) == 0 {
			d.r.fail("%s runs in %d steps of ci.yml's image job and %d of release.yml's image and sbom jobs, want both", action, len(ciSteps), len(releaseSteps))

			continue
		}

		want := releaseSteps[0].commit

		for _, s := range slices.Concat(ciSteps, releaseSteps) {
			if s.commit != want {
				d.r.fail("%s runs at %s (line %d) and at %s (line %d), want one commit in ci.yml and release.yml", action, s.commit, s.num, want, releaseSteps[0].num)
			}
		}
	}
}

// buildkit checks that the dry run's BuildKit image, its env: read, is the
// one the image job of img runs.
func (d dryRun) buildkit(ci workflowJob, release []workflowStep, img releaseImage) {
	ciStep, ok := d.one(ci.steps, "ci.yml's image job", setupBuildxName)
	if !ok {
		return
	}

	releaseStep, ok := d.one(release, "release.yml's "+img.imageJob+" job", setupBuildxName)
	if !ok {
		return
	}

	got, ok := d.withValue(d.ciRaw, ciStep, "ci.yml: "+setupBuildxName, "driver-opts")
	if !ok {
		return
	}

	want, ok := d.withValue(d.releaseRaw, releaseStep, "release.yml: "+setupBuildxName, "driver-opts")
	if !ok {
		return
	}

	resolved, err := resolveEnv(got, ci.env)
	if err != nil {
		d.r.fail("ci.yml: %s (line %d): driver-opts: %v", setupBuildxName, ciStep.num, err)

		return
	}

	if resolved != want {
		d.r.fail("ci.yml runs BuildKit %q (line %d), release.yml %q (line %d): the dry run must build with the release's moby/buildkit tag and digest", resolved, ciStep.num, want, releaseStep.num)
	}
}

// resolveEnv returns value with every ${{ env.NAME }} replaced by NAME's value
// in env. It refuses any other expression and a name env does not hold.
func resolveEnv(value string, env map[string]string) (string, error) {
	var b strings.Builder

	for {
		start := strings.Index(value, "${{")
		if start < 0 {
			b.WriteString(value)

			return b.String(), nil
		}

		end := strings.Index(value[start:], "}}")
		if end < 0 {
			return "", fmt.Errorf("%q does not close its expression", value)
		}

		expr := strings.TrimSpace(value[start+3 : start+end])

		name, found := strings.CutPrefix(expr, "env.")
		if !found {
			return "", fmt.Errorf("the expression %q is not an env. variable", expr)
		}

		resolved, found := env[name]
		if !found {
			return "", fmt.Errorf("the job's env: holds no %s", name)
		}

		b.WriteString(value[:start])
		b.WriteString(resolved)
		value = value[start+end+2:]
	}
}

// build checks the dry run's multi-platform build of img, its build-push-action
// step without load: true whose target: is img's (none for the Dockerfile's
// last stage), of which there must be exactly one, against the release's
// build of it. It returns the OCI archive the dry run writes the build to, read
// from its outputs: type=oci,dest=<path>, for its SBOM step to be found by.
func (d dryRun) build(ci, release []workflowStep, img releaseImage) (string, bool) {
	var oci []workflowStep

	for _, s := range stepsOf(ci, buildPushName) {
		if d.withSingle(s, "load") == "true" {
			continue
		}

		if d.withSingle(s, "target") != img.target {
			continue
		}

		oci = append(oci, s)
	}

	ciFile := "ci.yml's image job, load: true left out, for target: " + targetName(img.target) + ","

	ciStep, ok := d.one(oci, ciFile, buildPushName)
	if !ok {
		return "", false
	}

	releaseStep, ok := d.one(release, "release.yml's "+img.imageJob+" job", buildPushName)
	if !ok {
		return "", false
	}

	if got := d.withSingle(releaseStep, "target"); got != img.target {
		d.r.fail("release.yml: %s (line %d): with: target is %q, want %q: the dry run must build the stage the release builds", buildPushName, releaseStep.num, got, img.target)
	}

	for _, key := range buildSettings {
		d.same(ciStep, releaseStep, buildPushName, key)
	}

	outputs, ok := d.withValue(d.ciRaw, ciStep, "ci.yml: "+buildPushName, "outputs")
	if !ok {
		return "", false
	}

	dest, found := strings.CutPrefix(outputs, ociOutputPrefix)
	if !found || dest == "" || strings.Contains(dest, ",") {
		d.r.fail("ci.yml: %s (line %d): with: outputs is %q, want %s<path>: the dry run writes the image to an OCI archive, which its SBOM step reads", buildPushName, ciStep.num, outputs, ociOutputPrefix)

		return "", false
	}

	return dest, true
}

// ociOutputPrefix starts the outputs: of the dry run's multi-platform build,
// which writes the image to an OCI archive at the path that follows.
const ociOutputPrefix = "type=oci,dest="

// targetName names a target: in a message, "none" for the last stage.
func targetName(target string) string {
	if target == "" {
		return "none"
	}

	return target
}

// withSingle returns the one-line value of key of the with: of s, "" when s has
// no such key or its value is not one scalar on its line.
func (d dryRun) withSingle(s workflowStep, key string) string {
	e, found := s.with[key]
	if !found {
		return ""
	}

	value, err := yamlread.Single(e)
	if err != nil {
		return ""
	}

	return value
}

// same checks that key of the with: of the two steps is the same.
func (d dryRun) same(ciStep, releaseStep workflowStep, action, key string) {
	got, ok := d.withValue(d.ciRaw, ciStep, "ci.yml: "+action, key)
	if !ok {
		return
	}

	want, ok := d.withValue(d.releaseRaw, releaseStep, "release.yml: "+action, key)
	if !ok {
		return
	}

	if got != want {
		d.r.fail("ci.yml: %s (line %d): with: %s is %q, release.yml's (line %d) %q: the dry run must build what the release builds", action, ciStep.num, key, got, releaseStep.num, want)
	}
}

// tags checks every metadata-action step of the dry run against the
// release's: the same images, and the same tags for its sample tag.
func (d dryRun) tags(ci, release []workflowStep) {
	releaseStep, ok := d.one(release, "release.yml's image job", metadataName)
	if !ok {
		return
	}

	want, ok := d.withValue(d.releaseRaw, releaseStep, "release.yml: "+metadataName, "tags")
	if !ok {
		return
	}

	ciSteps := stepsOf(ci, metadataName)
	if len(ciSteps) == 0 {
		d.r.fail("ci.yml's image job holds no %s step, so the dry run checks none of the release's tags", metadataName)
	}

	flags := d.releaseFlags(ci)

	for _, s := range ciSteps {
		d.same(s, releaseStep, metadataName, "images")

		got, ok := d.withValue(d.ciRaw, s, "ci.yml: "+metadataName, "tags")
		if !ok {
			continue
		}

		// A release flag the step reads must be computed for the step's own
		// sample, its value=: a flag for another tag answers another rule.
		stepSample := tagSample(got)

		for name, sample := range flags {
			if strings.Contains(got, releaseFlagPrefix+name+flavorSuffix) && sample != stepSample {
				d.r.fail("ci.yml: %s (line %d): with: tags read the output %s of step id: %s, computed for the sample %q, not for the step's own value=%s: each output must answer for the sample of the step that reads it", metadataName, s.num, name, ciReleaseFlagsID, sample, stepSample)
			}
		}

		// An enable= that reads a release flag stands for the rule its script
		// applies to its sample: written back as that rule on that sample,
		// it must then match the release's rule on github.ref_name, and a
		// flag computed for another sample than the step's does not.
		for name, sample := range flags {
			got = strings.ReplaceAll(got, releaseFlagPrefix+name+flavorSuffix, "${{ !contains('"+sample+"', '-') }}")
		}

		general, err := generalTags(got)
		if err != nil {
			d.r.fail("ci.yml: %s (line %d): with: tags: %v", metadataName, s.num, err)

			continue
		}

		if general != want {
			d.r.fail("ci.yml: %s (line %d): with: tags are %q for github.ref_name, release.yml's (line %d) %q: the dry run must check the release's tag rules", metadataName, s.num, general, releaseStep.num, want)
		}
	}
}

// The release flags: the dry run's run: step that answers, for each sample
// tag, release.yml's X.Y rule enable=${{ !contains(github.ref_name, '-') }}
// (audit finding fp-275203094474: contains() on a literal sample is a
// constant expression), the enable= through which a metadata step reads an
// answer, the shell function that computes it and the function's body, which
// is that rule: a tag is a release when it carries no '-'.
const (
	ciReleaseFlagsID  = "release-flags"
	releaseFlagPrefix = "${{ steps." + ciReleaseFlagsID + ".outputs."
	releaseFlagFunc   = "is_release"
	releaseFlagOpen   = releaseFlagFunc + "() {"
	releaseFlagClose  = "}"

	// The block of echo lines, redirected as one into the step's outputs.
	releaseFlagBlockOpen  = "{"
	releaseFlagBlockClose = `} >> "$GITHUB_OUTPUT"`
)

// releaseFlagRule is the body of the release flags' function, its lines
// trimmed: the shell form of release.yml's !contains(github.ref_name, '-').
var releaseFlagRule = []string{
	`case "$1" in`,
	`*-*) echo false ;;`,
	`*) echo true ;;`,
	`esac`,
}

// releaseFlagKeys are the only keys the release flags' step may have: no if:
// to skip it, no env: to point GITHUB_OUTPUT elsewhere, no shell: to run its
// script another way.
var releaseFlagKeys = []string{"name", "id", "run"}

// releaseFlagName is the shape of an output name of the release flags, and
// releaseFlagSample of a sample tag: one plain word each, so no echo line can
// hold a glob, a pipe, a substitution or a quote the shell would act on.
var (
	releaseFlagName   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	releaseFlagSample = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
)

// releaseFlags returns the outputs of the dry run's release flags step by
// name, each with the sample tag it answers for, read from its lines
// echo "<name>=$(is_release <sample>)". It returns none when the image job
// holds no such step, so an enable= that reads one then matches no release
// rule. It fails when the step is not one run: script, when it has a key
// besides name, id and run, or when that script,
// its lines trimmed and its blank and comment lines skipped, is not exactly
// the one template: the function is_release() { with the body
// releaseFlagRule, the one rule tags writes back in its place, and its }; then
// {, one or more echo lines, each output once, and } >> "$GITHUB_OUTPUT". No
// other line may stand anywhere, so no line can redefine the function or
// override an output, and none of the block may come before the function.
// Each <name> must match releaseFlagName and each <sample> releaseFlagSample,
// so neither can hold shell syntax.
func (d dryRun) releaseFlags(ci []workflowStep) map[string]string {
	var found []workflowStep

	for _, s := range ci {
		if s.id == ciReleaseFlagsID {
			found = append(found, s)
		}
	}

	if len(found) == 0 {
		return nil
	}

	if len(found) != 1 || !found[0].hasRun {
		d.r.fail("ci.yml's image job holds %d steps with id: %s, want exactly 1 run: step: the step that answers release.yml's X.Y rule for each sample tag", len(found), ciReleaseFlagsID)

		return nil
	}

	s := found[0]

	// Any other key changes what the script does or where its outputs go
	// (if: skips it, env: can point GITHUB_OUTPUT elsewhere), so the template
	// below would no longer be the rule the metadata steps read.
	for _, k := range s.keys {
		if !slices.Contains(releaseFlagKeys, k) {
			d.r.fail("ci.yml: step id: %s (line %d) has the key %s:, want only name, id and run: any other key can skip the step or redirect its outputs", ciReleaseFlagsID, s.num, k)

			return nil
		}
	}

	// The script's code lines, trimmed: blank and comment lines carry no code.
	var lines []string

	for l := range strings.SplitSeq(d.script(d.ciRaw, s), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}

		lines = append(lines, l)
	}

	head := slices.Concat([]string{releaseFlagOpen}, releaseFlagRule, []string{releaseFlagClose, releaseFlagBlockOpen})

	if len(lines) < len(head)+1 || !slices.Equal(lines[:len(head)], head) || lines[len(lines)-1] != releaseFlagBlockClose {
		d.r.fail("ci.yml: step id: %s (line %d): its run: script is %q, want exactly the template %q, then one or more lines echo \"<name>=$(%s <sample>)\", then %q, and no other line: the shell form of release.yml's X.Y rule, a tag is a release when it carries no '-', written for each sample tag",
			ciReleaseFlagsID, s.num, lines, head, releaseFlagFunc, releaseFlagBlockClose)

		return nil
	}

	flags := map[string]string{}

	for _, l := range lines[len(head) : len(lines)-1] {
		name, sample, ok := releaseFlagLine(l)

		if _, seen := flags[name]; !ok || seen {
			d.r.fail("ci.yml: step id: %s (line %d) holds %q in its echo block: want each output once, as echo \"<name>=$(%s <sample>)\" with one plain sample tag, and no other line", ciReleaseFlagsID, s.num, l, releaseFlagFunc)

			return nil
		}

		if !releaseFlagName.MatchString(name) {
			d.r.fail("ci.yml: step id: %s (line %d) holds %q in its echo block: %q is not an output name, want %s", ciReleaseFlagsID, s.num, l, name, releaseFlagName)

			return nil
		}

		if !releaseFlagSample.MatchString(sample) {
			d.r.fail("ci.yml: step id: %s (line %d) holds %q in its echo block: %q is not a sample tag, want %s, so the shell reads it as one plain word", ciReleaseFlagsID, s.num, l, sample, releaseFlagSample)

			return nil
		}

		flags[name] = sample
	}

	return flags
}

// releaseFlagLine returns the output name and the sample tag of one line
// echo "<name>=$(is_release <sample>)", and false for any other line; the
// caller holds name and sample to their shapes.
func releaseFlagLine(l string) (name, sample string, ok bool) {
	rest, found := strings.CutPrefix(l, `echo "`)
	if !found {
		return "", "", false
	}

	rest, found = strings.CutSuffix(rest, `)"`)
	if !found {
		return "", "", false
	}

	name, sample, found = strings.Cut(rest, "=$("+releaseFlagFunc+" ")
	if !found {
		return "", "", false
	}

	return name, sample, true
}

// tagSample returns the sample tag of a dry run's tag rules, the first
// ,value=<sample>, or "" when they hold none.
func tagSample(tags string) string {
	_, after, found := strings.Cut(tags, ",value=")
	if !found {
		return ""
	}

	sample, _, _ := strings.Cut(after, ",")
	sample, _, _ = strings.Cut(sample, "\n")

	return sample
}

// generalTags returns tags, the tag rules of a dry run for one sample tag,
// as the release writes them: ,value=<sample> dropped from every rule, then
// the sample, quoted or not, replaced by github.ref_name.
func generalTags(tags string) (string, error) {
	if !strings.Contains(tags, ",value=") {
		return "", fmt.Errorf("%q holds no ,value=<sample>", tags)
	}

	sample := tagSample(tags)
	if sample == "" {
		return "", fmt.Errorf("%q holds an empty ,value=", tags)
	}

	tags = strings.ReplaceAll(tags, ",value="+sample, "")
	tags = strings.ReplaceAll(tags, "'"+sample+"'", "github.ref_name")

	return strings.ReplaceAll(tags, sample, "github.ref_name"), nil
}

// sbom checks the dry run's SBOM of img against the release's: the one
// anchore/sbom-action step of the dry run that reads oci, the archive its build
// of img writes, has the release's SBOM settings.
func (d dryRun) sbom(ci, release []workflowStep, img releaseImage, oci string) {
	var found []workflowStep

	for _, s := range stepsOf(ci, sbomActionName) {
		if d.withSingle(s, "image") == "oci-archive:"+oci {
			found = append(found, s)
		}
	}

	ciStep, ok := d.one(found, "ci.yml's image job, reading oci-archive:"+oci+",", sbomActionName)
	if !ok {
		return
	}

	releaseStep, ok := d.one(release, "release.yml's "+img.sbomJob+" job", sbomActionName)
	if !ok {
		return
	}

	for _, key := range sbomSettings {
		d.same(ciStep, releaseStep, sbomActionName, key)
	}
}

// flavor checks that the release's metadata-action reads latest from its
// latest job's output and every one of the dry run's from an output of its
// latest step.
func (d dryRun) flavor(ci, release []workflowStep) {
	releaseStep, ok := d.one(release, "release.yml's image job", metadataName)
	if !ok {
		return
	}

	want, ok := d.withValue(d.releaseRaw, releaseStep, "release.yml: "+metadataName, "flavor")
	if !ok {
		return
	}

	if want != releaseFlavor {
		d.r.fail("release.yml: %s (line %d): with: flavor is %q, want exactly %q: the dry run must tag latest as the release does, so the release must read latest from its latest job", metadataName, releaseStep.num, want, releaseFlavor)

		return
	}

	for _, s := range stepsOf(ci, metadataName) {
		got, ok := d.withValue(d.ciRaw, s, "ci.yml: "+metadataName, "flavor")
		if !ok {
			continue
		}

		if normaliseCIFlavor(got) != latestFlavor {
			d.r.fail("ci.yml: %s (line %d): with: flavor is %q, want %s<name>%s: the dry run must tag latest as the release does, from its step id: %s", metadataName, s.num, got, ciFlavorPrefix, flavorSuffix, ciLatestID)
		}
	}
}

// normaliseCIFlavor returns latestFlavor for a flavor: that reads latest from
// a named output of the dry run's latest step, and flavor unchanged otherwise.
func normaliseCIFlavor(flavor string) string {
	name, found := strings.CutPrefix(flavor, ciFlavorPrefix)
	if !found {
		return flavor
	}

	name, found = strings.CutSuffix(name, flavorSuffix)
	if !found || name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
		return flavor
	}

	return latestFlavor
}

// highest checks that the dry run picks the highest tag with the pipeline of
// the release's latest job, on its sample tags in place of the release's tags
// on main.
func (d dryRun) highest(ci, latest []workflowStep) {
	want, wantNum, ok := d.highestLine(d.releaseRaw, latest, "release.yml's "+releaseLatestJob+" job", releaseLatestID)
	if !ok {
		return
	}

	got, gotNum, ok := d.highestLine(d.ciRaw, ci, "ci.yml's image job", ciLatestID)
	if !ok {
		return
	}

	if strings.ReplaceAll(want, releaseTagSource, ciTagSource) != got {
		d.r.fail("ci.yml (line %d) picks the highest tag with %q, release.yml (line %d) with %q: the dry run must pick the highest tag the release picks, with %s in place of %s", gotNum, got, wantNum, want, ciTagSource, releaseTagSource)
	}
}

// highestLine returns the line, trimmed, of the run: block (|) of the step id
// of steps, in the document raw, that starts highest="$(, and the step's line.
func (d dryRun) highestLine(raw []string, steps []workflowStep, file, id string) (string, int, bool) {
	var found []workflowStep

	for _, s := range steps {
		if s.id == id {
			found = append(found, s)
		}
	}

	if len(found) != 1 || !found[0].hasRun {
		d.r.fail("%s holds %d run: steps with id: %s, want exactly 1: the dry run must pick the highest tag the release picks", file, len(found), id)

		return "", 0, false
	}

	s := found[0]

	// The dry run's script opens with a comment line inside its block.
	script, err := yamlread.LiteralBlockLeadingHashes(raw, s.run)
	if err != nil {
		d.r.fail("%s: step id: %s (line %d): run: %v", file, id, s.num, err)

		return "", 0, false
	}

	var lines []string

	for l := range strings.SplitSeq(script, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, highestLine) {
			lines = append(lines, l)
		}
	}

	if len(lines) != 1 {
		d.r.fail("%s: step id: %s (line %d) holds %d lines starting %s, want exactly 1: the dry run must pick the highest tag the release picks", file, id, s.num, len(lines), highestLine)

		return "", 0, false
	}

	return lines[0], s.num, true
}

// releaseImageVar is the image argument of a docker run line in the
// release's verify step: the image it verifies, by digest.
const releaseImageVar = "IMAGE"

// containerRun checks that every docker run line of the release's verify step
// for img is a line of a run: step of the dry run, the release's "$IMAGE" and
// the dry run's image of img ("$<img.ciVar>") alike set aside: the dry run
// runs the image it built as the release runs the published one, each image's
// run on that image alone. A release line that continues onto the next (ends
// in \) is refused: one line is compared, so the rest would go unchecked.
func (d dryRun) containerRun(ci, verify []workflowStep, img releaseImage) {
	ref := img.name + ":$TAG"

	var found []workflowStep

	for _, s := range verify {
		if s.hasRun && strings.Contains(d.script(d.releaseRaw, s), ref) {
			found = append(found, s)
		}
	}

	if len(found) != 1 {
		d.r.fail("release.yml's verify job holds %d steps whose run: names %s, want exactly 1: the step that verifies the published image", len(found), ref)

		return
	}

	step := found[0]

	runs := dockerRuns(d.script(d.releaseRaw, step), releaseImageVar)
	if len(runs) == 0 {
		d.r.fail("release.yml: the verify job's step for %s (line %d) runs no container run (a line starting docker run): the release must run the image it verifies", ref, step.num)

		return
	}

	var ciRuns []string

	for _, s := range ci {
		if s.hasRun {
			ciRuns = append(ciRuns, dockerRuns(d.script(d.ciRaw, s), img.ciVar)...)
		}
	}

	for _, want := range runs {
		if strings.HasSuffix(want, `\`) {
			d.r.fail("release.yml: the verify job's step for %s (line %d) continues its docker run line onto another line (%q): write each docker run on one line, so the dry run's is compared whole", ref, step.num, want)

			continue
		}

		if !slices.Contains(ciRuns, want) {
			d.r.fail("release.yml: the verify job's step for %s (line %d) runs %q, which no run: step of ci.yml's image job runs on its own image (\"$%s\"): the dry run must run the image as release.yml's verify job runs it", ref, step.num, want, img.ciVar)
		}
	}
}

// script returns the command of s, a run: step of the document raw: a literal
// block's lines, comment lines first included, or its one line; "" when it
// is neither, which the schema checks report.
func (d dryRun) script(raw []string, s workflowStep) string {
	if s.run.Value == "|" {
		script, err := yamlread.LiteralBlockLeadingHashes(raw, s.run)
		if err != nil {
			return ""
		}

		return script
	}

	script, err := yamlread.Single(s.run)
	if err != nil {
		return ""
	}

	return script
}

// dockerRuns returns the lines of script, trimmed, that start docker run, each
// with its image argument "$<name>" replaced by <image>; any other image
// argument stays as written, so it matches no line of the other side.
func dockerRuns(script, name string) []string {
	var out []string

	arg := `"$` + name + `"`

	for l := range strings.SplitSeq(script, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "docker run ") {
			out = append(out, strings.ReplaceAll(l, arg, "<image>"))
		}
	}

	return out
}
