package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// Job is a job of the audit workflow that downloads an artifact.
type Job int

// The two jobs that list the run's artifacts before downloading one.
const (
	// JobModel expects exactly checks-result and checks-publish, and
	// downloads checks-result.
	JobModel Job = iota + 1
	// JobPublish expects exactly checks-result, model-result and
	// checks-publish, and downloads model-result, then checks-publish.
	JobPublish
)

// The artifacts' names (PRD #175 milestone 2; checks-publish, the tool
// outputs encrypted to the publish key, issue #1044 decision B0a).
const (
	ArtifactChecksResult  = "checks-result"
	ArtifactModelResult   = "model-result"
	ArtifactChecksPublish = "checks-publish"
)

// expected returns the job's artifact names and the ones it downloads, in its
// download order, false for an unknown job.
func (j Job) expected() ([]string, []string, bool) {
	switch j {
	case JobModel:
		return []string{ArtifactChecksResult, ArtifactChecksPublish}, []string{ArtifactChecksResult}, true
	case JobPublish:
		return []string{ArtifactChecksResult, ArtifactModelResult, ArtifactChecksPublish},
			[]string{ArtifactModelResult, ArtifactChecksPublish}, true
	default:
		return nil, nil, false
	}
}

// Artifact is an artifact a job downloads, as the checked listing names it:
// its name, its positive ID and its digest, sha256: and 64 lowercase hex. The
// workflow's download step is bound to exactly these (ArtifactFile).
type Artifact struct {
	Name   string `json:"name"`
	ID     int64  `json:"id"`
	Digest string `json:"digest"`
}

// ArtifactFile is the fixed name, under the artifacts subcommand's -tmp
// directory, of the file WriteArtifact writes.
const ArtifactFile = "artifact.json"

// artifactFileMode is the mode of the file WriteArtifact writes.
const artifactFileMode os.FileMode = 0o600

// artifactListing is the part of the run's artifact listing the check reads.
// A pointer field the answer lacks is an answer that is not the listing.
type artifactListing struct {
	TotalCount *int `json:"total_count"`
	Artifacts  *[]struct {
		Name    *string `json:"name"`
		Expired *bool   `json:"expired"`
		ID      *int64  `json:"id"`
		Digest  *string `json:"digest"`
	} `json:"artifacts"`
}

// CheckArtifacts lists the run's artifacts with one call and refuses
// (ErrArtifacts) a list that is not exactly the job's names: a name outside
// them, a name twice, a name missing, a second page (total_count above the
// listed count) or an expired artifact. It returns the artifacts the job
// downloads, in its download order (checks-result for JobModel; model-result,
// then checks-publish for JobPublish), each with the listing's ID and digest,
// the values its download is bound to; such an entry without a positive ID or
// a sha256:<64 hex> digest is an answer that is not the listing. A failed
// call, a non-2xx status and an answer that is not the listing wrap
// publish.ErrGitHub; a job that is neither JobModel nor JobPublish, or no
// client, wraps publish.ErrConfig. No error names an artifact, a URL or any
// of the answer.
func CheckArtifacts(ctx context.Context, c *Client, job Job) ([]Artifact, error) {
	want, downloads, ok := job.expected()
	if !ok {
		return nil, refuse(publish.CheckJob, "artifact check: an unknown job", publish.ErrConfig)
	}

	if c == nil {
		return nil, refuse(publish.CheckNoClient, "artifact check: no client", publish.ErrConfig)
	}

	artifacts, err := checkListing(ctx, c, want, downloads)
	if err != nil {
		// GitHub's failure of the listing names the listing; any other class
		// names its own check.
		return nil, publish.Refuse(publish.CheckListArtifacts, err)
	}

	return artifacts, nil
}

// checkListing is CheckArtifacts' call and check, for the job's names and the
// ones it downloads, which it returns in that order.
func checkListing(ctx context.Context, c *Client, want, downloads []string) ([]Artifact, error) {
	resp, err := c.Call(ctx, Request{
		Method:   "GET",
		Endpoint: "repos/" + c.scope.Repository + "/actions/runs/" + c.scope.RunID + "/artifacts?per_page=100",
	})
	if err != nil {
		return nil, fmt.Errorf("artifact check: %w", err)
	}

	if resp.Status/100 != 2 {
		return nil, fmt.Errorf("artifact check: the listing's status is not 2xx: %w", publish.ErrGitHub)
	}

	var listing artifactListing

	dec := json.NewDecoder(bytes.NewReader(resp.Body))
	if err := dec.Decode(&listing); err != nil || listing.TotalCount == nil || listing.Artifacts == nil {
		return nil, fmt.Errorf("artifact check: the answer is not the artifact listing: %w", publish.ErrGitHub)
	}

	// One listing and nothing after it: trailing data is no listing either.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("artifact check: data after the artifact listing: %w", publish.ErrGitHub)
	}

	listed := *listing.Artifacts

	if *listing.TotalCount != len(listed) {
		return nil, fmt.Errorf("artifact check: the total is not the listed count: %w", ErrArtifacts)
	}

	downloaded := map[string]bool{}
	for _, name := range downloads {
		downloaded[name] = true
	}

	seen := map[string]bool{}
	found := map[string]Artifact{}

	for _, a := range listed {
		if a.Name == nil || a.Expired == nil {
			return nil, fmt.Errorf("artifact check: the answer is not the artifact listing: %w", publish.ErrGitHub)
		}

		if *a.Expired {
			return nil, fmt.Errorf("artifact check: an expired artifact: %w", ErrArtifacts)
		}

		if seen[*a.Name] {
			return nil, fmt.Errorf("artifact check: a name twice: %w", ErrArtifacts)
		}

		seen[*a.Name] = true

		if downloaded[*a.Name] {
			if a.ID == nil || *a.ID <= 0 || a.Digest == nil || !imageDigest.MatchString(*a.Digest) {
				return nil, fmt.Errorf("artifact check: a downloaded artifact has no ID or digest: %w", publish.ErrGitHub)
			}

			found[*a.Name] = Artifact{Name: *a.Name, ID: *a.ID, Digest: *a.Digest}
		}
	}

	for _, name := range want {
		if !seen[name] {
			return nil, fmt.Errorf("artifact check: an expected artifact missing: %w", ErrArtifacts)
		}
	}

	if len(seen) != len(want) {
		return nil, fmt.Errorf("artifact check: an artifact outside the job's: %w", ErrArtifacts)
	}

	// Every download is one of want, so each is found here.
	out := make([]Artifact, 0, len(downloads))
	for _, name := range downloads {
		out = append(out, found[name])
	}

	return out, nil
}

// WriteArtifact writes the checked artifacts to dir/ArtifactFile as one JSON
// line, an array of {"name":...,"id":...,"digest":...} in the order given (the
// job's download order), opened O_EXCL with mode 0600: a path that already
// exists is refused, never overwritten, and wraps publish.ErrConfig, as does a
// dir that is not absolute or a write or close that fails, which also removes
// the file, so a failed run writes none. The workflow's download step reads
// each ID and digest from that file, by name, instead of listing the run's
// artifacts again (review round 1 of PR 5b, finding A4).
func WriteArtifact(dir string, artifacts []Artifact) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return refuse(publish.CheckArtifactDir, "artifact file: the directory is not absolute", publish.ErrConfig)
	}

	body, err := json.Marshal(artifacts)
	if err != nil {
		return refuse(publish.CheckArtifactFile, "artifact file", publish.ErrConfig)
	}

	path := filepath.Join(dir, ArtifactFile)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, artifactFileMode) //nolint:gosec // G304: the fixed file name under the step's own -tmp directory
	if err != nil {
		return refuse(publish.CheckArtifactFile, "artifact file: cannot create it", publish.ErrConfig)
	}

	return writeArtifact(path, file, append(body, '\n'))
}

// writeArtifact writes body to file, the artifact file just created at path,
// and closes it. A write or a close that fails removes path, so a failed run
// leaves no partial artifact.json, and wraps publish.ErrConfig.
func writeArtifact(path string, file io.WriteCloser, body []byte) error {
	_, writeErr := file.Write(body)
	closeErr := file.Close()

	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)

		return refuse(publish.CheckArtifactFile, "artifact file: cannot write it", publish.ErrConfig)
	}

	return nil
}

// errUnclassified stands for an error of no class the artifact check's
// outcome knows, so that its line is the core's "publish failed".
var errUnclassified = errors.New("unclassified")

// ArtifactsOutcome returns the artifact check's one summary line and exit
// code, from the error's class alone: nil "artifacts: as expected" (0),
// ErrArtifacts "artifacts: unexpected: see runbook step 11" (3),
// publish.ErrGitHub and publish.ErrConfig the core's lines and codes ("GitHub
// call failed: see runbook", 8; "configuration invalid: see runbook", 9), any
// other the core's "publish failed: see runbook" (1).
func ArtifactsOutcome(err error) (string, int) {
	var o publish.Outcome

	switch {
	case err == nil:
		return "artifacts: as expected", 0
	case errors.Is(err, ErrArtifacts):
		return "artifacts: unexpected: see runbook step 11", 3
	case errors.Is(err, publish.ErrGitHub), errors.Is(err, publish.ErrConfig):
		o = publish.OutcomeOf(err)
	default:
		o = publish.OutcomeOf(errUnclassified)
	}

	return o.Summary(), o.Code()
}
