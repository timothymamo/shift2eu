package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// This file holds the checks of the page's wiring to the guide (issue #373,
// item 15): sourcesData reads each source's commands out of
// docs/guide/inventory.md through ci/internal/inventoryguide, whose own tests
// pin every way the guide can break the extraction (PRD #828 decision 3). The
// checks here pin what the builder adds: every source's commands are the
// library's, and a broken guide fails the build with the library's error, which
// names the heading.

// TestSourcesDataReadsEverySourceFromTheGuide pins that the page's commands are
// the ones the library reads from the guide, for every source, under the
// source's key and name, and that each source's script link is the committed
// script's page on GitHub at the build's ref (issue #864). The ref here is a tag
// rather than main, so the check pins that the link follows the ref the build
// reads and not one baked into the guide.
func TestSourcesDataReadsEverySourceFromTheGuide(t *testing.T) {
	t.Parallel()

	const ref = "v9.9.9"

	guide := theGuide(t)

	got, err := extract(t, guide, ref)
	if err != nil {
		t.Fatalf("sourcesData failed on docs/guide/inventory.md: %v", err)
	}

	for _, s := range inventoryguide.Sources() {
		collect, err := inventoryguide.SectionCommands(guide, s.Collect)
		if err != nil {
			t.Fatalf("SectionCommands(%q): %v", s.Collect, err)
		}

		build, err := inventoryguide.SectionCommands(guide, s.Build)
		if err != nil {
			t.Fatalf("SectionCommands(%q): %v", s.Build, err)
		}

		data := got[s.Key]
		if data.Key != s.Key || data.Name != s.Name {
			t.Errorf("the %s source is keyed %q and named %q, want %q and %q (issue #373, item 15)", s.Key, data.Key, data.Name, s.Key, s.Name)
		}

		if !slices.Equal(data.CollectCommands, collect) || !slices.Equal(data.BuildCommands, build) {
			t.Errorf("the %s source's commands are %q and %q, want the guide's own %q and %q (issue #373, item 15)",
				s.Key, data.CollectCommands, data.BuildCommands, collect, build)
		}

		wantURL := "https://github.com/timothymamo/shift2eu/blob/" + ref + "/docs/guide/inventory/shift2eu-inventory-" + s.Key + ".sh"

		if data.ScriptURL != wantURL {
			t.Errorf("the %s source's script link is %q, want %q: \"View it\" opens the committed script on GitHub at the build's ref, in a new tab (issue #864)",
				s.Key, data.ScriptURL, wantURL)
		}
	}
}

// TestSourcesDataFailsNamingTheHeading pins that a guide the library cannot
// read fails the build with an error naming the heading: a source heading that
// is gone must never ship a page that silently lost that source's commands.
func TestSourcesDataFailsNamingTheHeading(t *testing.T) {
	t.Parallel()

	heading := inventoryguide.Sources()[1].Collect

	var edited []string

	for _, line := range theGuide(t) {
		if inventoryguide.HeadingText(line) != heading {
			edited = append(edited, line)
		}
	}

	_, err := extract(t, edited, "main")
	if err == nil {
		t.Fatalf("sourcesData returned no error for a guide without the heading %q, want an error naming it (issue #373, item 15)", heading)
	}

	if !strings.Contains(err.Error(), heading) {
		t.Errorf("sourcesData failed with %q, want an error that names the heading %q (issue #373, item 15)", err.Error(), heading)
	}
}

// theGuide reads docs/guide/inventory.md as the extractor reads it.
func theGuide(t *testing.T) []string {
	t.Helper()

	path := filepath.Join("..", "..", filepath.FromSlash(inventoryguide.File))

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return inventoryguide.Lines(data)
}

// extract writes guide into a root of its own, under the guide's own path, and
// returns what the builder reads back from it at ref: the ref a release build
// passes is the tag it shows, main when it is untagged.
func extract(t *testing.T, guide []string, ref string) (map[string]sourceData, error) {
	t.Helper()

	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(inventoryguide.File))

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("create the fixture guide's directory: %v", err)
	}

	if err := os.WriteFile(path, []byte(strings.Join(guide, "\n")), 0o600); err != nil {
		t.Fatalf("write the fixture guide: %v", err)
	}

	return sourcesData(root, ref)
}
