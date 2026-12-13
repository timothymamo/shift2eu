// Pins issue #981: a pin the digest audit reads is still never updated when .github/renovate.json5 disables
// the dependency it belongs to — a packageRules entry with enabled: false whose matchers all match it, or a
// top-level ignoreDeps entry naming it — so the audit also asks, for every pin it finds, whether the
// configuration disables that pin's dependency, and fails on one it does unless an explicit exception names
// the dependency with a reason. The exception list is checked as the pins are: an entry that holds no reason,
// and an entry naming no dependency the configuration disables, is a finding of its own, so the list cannot
// outlive what it was written for.
//
// The dependency is the pin's as the matching customManager match yields it: the depName and datasource its
// groups capture, and the file the pin sits in, which is what the configuration's matchers are read against.
// A .deb pin's dependency is the one its version's annotation names, which is the value the deb datasource
// bumps. A disabling rule is read the way Renovate reads one: the matchers it sets — matchDepNames,
// matchPackageNames, matchDatasources, matchFileNames, matchManagers — are ANDed, a key the rule does not set
// matches everything, and an array matches any of its entries. A customManagers entry is
// `customType: 'regex'`, which Renovate runs as the manager custom.regex, so a disabling rule that names
// matchManagers matches a pin exactly when it names custom.regex. A disabling rule that matches with a matcher
// key this test does not read — matchUpdateTypes or matchDepTypes, say, every matcher being a key whose name
// starts with match — is a finding rather than a rule silently ignored: a rule whose disabling this test
// cannot read is one whose disabling it cannot see. A key that is no matcher, description, groupName or
// prBodyNotes among them, selects nothing and so changes no verdict.
//
// An exception is only an exception when it holds a reason. A dependency the configuration disables whose
// exception holds an empty reason keeps its finding for the disabling and gets the one for the empty reason,
// so a list written once cannot go on letting a pin go stale with nothing saying why.
//
// The findings a case expects, by the words they carry:
//
//   - a dependency a packageRule disables: "the dependency <depName>", "is disabled by the packageRule" and
//     the rule's description; the same for one ignoreDeps names, with "is disabled by ignoreDeps".
//   - a disabling rule holding a matcher key this test does not read: the key's name and "no matcher this
//     test reads".
//   - an exception with no reason: "holds no reason" and the dependency's name.
//   - an exception naming no disabled dependency: "names no dependency the configuration disables" and the
//     name.
package lint_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// renovateDisabledDigestExceptions are the dependencies .github/renovate.json5 may disable while the digest
// audit still finds their pins, each with the reason it stays pinned and stale. It is empty: the
// configuration disables no dependency a pin belongs to, and an entry added here without a reason, or for a
// dependency the configuration no longer disables, is a finding of the test below (issue #981).
var renovateDisabledDigestExceptions = map[string]string{}

// TestNoPinnedDigestIsDisabledByTheRenovateConfiguration pins that every dependency the digest audit finds a
// pin of is one Renovate still updates: no packageRule with enabled: false and no ignoreDeps entry of
// .github/renovate.json5 disables it, and every exception the test holds names a dependency the
// configuration disables and says why it may stay stale (CLAUDE.md rule 7, issue #981). The second half
// proves the check reads the tree's dependencies rather than none: a rule that sets no matcher at all
// disables every one of them, so it must find every pin.
func TestNoPinnedDigestIsDisabledByTheRenovateConfiguration(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	managers := renovateCustomManagers(t, root)
	files := digestPinnedFiles(t, root, managers)

	for _, finding := range digestDisabledFindings(t, renovateDocument(t, root), renovateDisabledDigestExceptions, managers, files) {
		t.Error(finding)
	}

	// A rule with no matcher at all matches every dependency, so one disabling everything finds each pin the
	// audit reads: a check that derived no depName would report nothing here and pass the loop above for the
	// wrong reason.
	everything := disabledFixtureDocument(t, `{
	packageRules: [
		{
			description: 'fixture: every dependency is disabled',
			enabled: false,
		},
	],
}`)

	if findings := digestDisabledFindings(t, everything, nil, managers, files); len(findings) == 0 {
		t.Errorf("digestDisabledFindings reported no finding for a packageRule that disables every dependency, so it derived none of the tree's depNames: the audit's pins are the dependencies this check is about (CLAUDE.md rule 7, issue #981)")
	}
}

// disabledFixtureDocument reads a fixture's Renovate configuration as Renovate reads it: it writes the JSON5
// document at .github/renovate.json5 of a tree of its own, which is the path the repository's configuration
// sits at, and reads it back through renovateDocument, the package's one JSON5 reader.
func disabledFixtureDocument(t *testing.T, config string) map[string]any {
	t.Helper()

	root := t.TempDir()
	file := filepath.Join(root, filepath.FromSlash(renovateConfigPath))

	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatalf("create the directory of %s: %v", renovateConfigPath, err)
	}

	if err := os.WriteFile(file, []byte(config), 0o600); err != nil {
		t.Fatalf("write %s: %v", renovateConfigPath, err)
	}

	return renovateDocument(t, root)
}

// TestDigestDisabledFindings pins the audit's verdict on the ways .github/renovate.json5 can disable a
// dependency whose pin it finds: a packageRule with enabled: false whose matchers all match it, an
// ignoreDeps entry naming it, and the shapes that must not be taken for one — a rule for another dependency,
// another datasource, another file or another manager, and a rule that matches with enabled: true or no
// enabled at all. It pins the exception list too: an entry with a reason clears the finding, an entry with no
// reason leaves it and adds one of its own, and an entry naming no disabled dependency is a finding, so a
// stale exception fails rather than sitting in the file. The fixture file's pins are the audit's own, all
// read by the fixture managers, so each verdict is about the disabling and nothing else.
func TestDigestDisabledFindings(t *testing.T) {
	t.Parallel()

	// The fixture pins are no real digests: these checks read a pin's form, not its value.
	document := digestFixtureDocument(strings.Repeat("a", 64), dockerDigestPrefix+strings.Repeat("b", 64), strings.Repeat("c", 64))
	managers := digestFixtureManagers()
	files := map[string]string{digestFixtureFile: document}

	// disabledRule disables one dependency only: the datasource, the dep name and the file all have to match,
	// which pins that the matchers are ANDed.
	disabledRule := `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			matchFileNames: ['.github/workflows/*.yml'],
			enabled: false,
		},
	],
}`

	cases := []struct {
		name       string
		config     string
		exceptions map[string]string
		findings   int
		want       []string
	}{
		{
			name:     "a dependency a packageRule disables",
			config:   disabledRule,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the container image is disabled"},
		},
		{
			name:     "a dependency ignoreDeps disables",
			config:   "{ ignoreDeps: ['koalaman/shellcheck'] }",
			findings: 1,
			want:     []string{"the dependency koalaman/shellcheck", "is disabled by ignoreDeps"},
		},
		{
			name: "a disabling rule for another dependency",
			config: `{
	packageRules: [
		{
			description: 'fixture: another dependency is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule for another datasource",
			config: `{
	packageRules: [
		{
			description: 'fixture: the .deb datasource is disabled',
			matchDatasources: ['deb'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule for another file",
			config: `{
	packageRules: [
		{
			description: 'fixture: a pin of another file is disabled',
			matchDepNames: ['moby/buildkit'],
			matchFileNames: ['dev/actionlint.sh'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule for another manager",
			config: `{
	packageRules: [
		{
			description: 'fixture: the gomod manager is disabled',
			matchDepNames: ['moby/buildkit'],
			matchManagers: ['gomod'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a rule that matches with enabled true",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is grouped, not disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: true,
		},
	],
}`,
		},
		{
			name: "a rule that matches with no enabled",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is grouped',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			groupName: 'fixture',
		},
	],
}`,
		},
		{
			name:     "a dependency a packageRule disables by its package name",
			config:   strings.Replace(disabledRule, "matchDepNames", "matchPackageNames", 1),
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a dependency a packageRule disables through its manager",
			config: `{
	packageRules: [
		{
			description: 'fixture: every custom regex manager pin is disabled',
			matchDepNames: ['moby/buildkit'],
			matchManagers: ['custom.regex'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "the .deb dependency its datasource disables",
			config: `{
	packageRules: [
		{
			description: 'fixture: the .deb datasource is disabled',
			matchDatasources: ['deb'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency bubblewrap", "is disabled by the packageRule"},
		},
		{
			name:       "a disabled dependency the exception names with a reason",
			config:     disabledRule,
			exceptions: map[string]string{"moby/buildkit": "fixture: the image stays on v0.35.1 until the site's builder catches up"},
		},
		{
			name:       "a disabled dependency whose exception holds no reason",
			config:     disabledRule,
			exceptions: map[string]string{"moby/buildkit": ""},
			findings:   2,
			want: []string{
				"the dependency moby/buildkit", "is disabled by the packageRule",
				"the exception for moby/buildkit", "holds no reason",
			},
		},
		{
			name:       "an exception naming no disabled dependency",
			config:     "{ packageRules: [] }",
			exceptions: map[string]string{"koalaman/shellcheck": "fixture: no longer disabled"},
			findings:   1,
			want:       []string{"the exception for koalaman/shellcheck", "names no dependency the configuration disables"},
		},
		{
			name: "a disabling rule holding a matcher key this test does not read",
			config: `{
	packageRules: [
		{
			description: 'fixture: only digest updates of the container image are disabled',
			matchDepNames: ['moby/buildkit'],
			matchUpdateTypes: ['digest'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchUpdateTypes", "no matcher this test reads"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			findings := digestDisabledFindings(t, disabledFixtureDocument(t, tc.config), tc.exceptions, managers, files)

			if len(findings) != tc.findings {
				t.Errorf("digestDisabledFindings reported %d findings, want %d: %v", len(findings), tc.findings, findings)
			}

			for _, want := range tc.want {
				if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, want) }) {
					t.Errorf("no finding mentions %q: %v", want, findings)
				}
			}
		})
	}
}
