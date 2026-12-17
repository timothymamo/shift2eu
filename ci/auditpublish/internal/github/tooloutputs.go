package github

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// MaxToolOutputBytes is the largest tool output LoadToolOutputs reads, per
// file (issue #1044, decision B7): a file over it refuses the whole load.
const MaxToolOutputBytes = 16 << 20

// maxToolArchives is the most binary-vulnerabilities files LoadToolOutputs
// reads: the release has a handful of archives, and a listing past the cap
// refuses the whole load.
const maxToolArchives = 64

// LoadToolOutputs reads the tool outputs the publish core binds tool rule ids
// to (issue #1044) from dir, the decrypted checks-publish archive: the fixed
// names of publish.ToolOutputNames, and every regular *.json directly under
// publish.BinaryVulnerabilitiesDir. Each is keyed by its slash-separated path
// relative to dir. An absent file, or an absent folder, contributes no key; a
// stray file in a folder is never read, and in the archives' folder a name
// that is not *.json or is a directory is skipped. It refuses, whole, with
// publish.CheckToolOutput (publish.ErrResultInvalid): a dir that is not
// absolute and clean or no directory, a fixed file or an archive that is a
// symbolic link, a directory or any other non-regular file, one over
// MaxToolOutputBytes, one that cannot be read, a folder that is a link or no
// directory, and more than maxToolArchives archives. No refusal names a path.
func LoadToolOutputs(dir string) (publish.ToolOutputs, error) {
	if !absClean(dir) {
		return nil, toolOutputRefusal()
	}

	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, toolOutputRefusal()
	}

	out := publish.ToolOutputs{}

	for _, name := range publish.ToolOutputNames {
		folder, _, _ := strings.Cut(name, "/")
		if err := checkFolder(dir, folder); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}

			return nil, toolOutputRefusal()
		}

		data, err := readToolOutput(filepath.Join(dir, filepath.FromSlash(name)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return nil, toolOutputRefusal()
		}

		out[name] = data
	}

	if err := loadArchives(dir, out); err != nil {
		return nil, err
	}

	return out, nil
}

// loadArchives adds every regular *.json directly under the archives' folder
// to out.
func loadArchives(dir string, out publish.ToolOutputs) error {
	folder := publish.BinaryVulnerabilitiesDir

	if err := checkFolder(dir, folder); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return toolOutputRefusal()
	}

	entries, err := os.ReadDir(filepath.Join(dir, folder))
	if err != nil || len(entries) > maxToolArchives {
		return toolOutputRefusal()
	}

	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") || e.IsDir() {
			continue
		}

		data, err := readToolOutput(filepath.Join(dir, folder, e.Name()))
		if err != nil {
			return toolOutputRefusal()
		}

		out[folder+"/"+e.Name()] = data
	}

	return nil
}

// checkFolder reports os.ErrNotExist for an absent folder under dir, nil for
// a directory, and an error for anything else, a link included.
func checkFolder(dir, folder string) error {
	info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(folder)))
	if errors.Is(err, os.ErrNotExist) {
		return os.ErrNotExist
	}

	if err != nil || !info.IsDir() {
		return errNotRegular
	}

	return nil
}

// readToolOutput reads one tool output through readRegular, with
// os.ErrNotExist for an absent file.
func readToolOutput(file string) ([]byte, error) {
	if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}

	return readRegular(file, MaxToolOutputBytes)
}

// CheckToolRules loads the tool outputs under dir (LoadToolOutputs) and
// binds result's tool rules to them (publish.CheckToolRules, issue #1044):
// the publish program's one read of the checks' outputs, no network.
func CheckToolRules(dir string, result publish.Result) error {
	outputs, err := LoadToolOutputs(dir)
	if err != nil {
		return err
	}

	return publish.CheckToolRules(result, outputs)
}

// toolOutputRefusal is LoadToolOutputs' one refusal, in fixed words.
func toolOutputRefusal() error {
	return refuse(publish.CheckToolOutput, "tool outputs: not one regular file under the cap", publish.ErrResultInvalid)
}
