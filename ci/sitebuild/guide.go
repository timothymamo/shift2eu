package main

import (
	"fmt"
	"path/filepath"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// This file reads the inventory page's commands from the inventory guide
// (issue #373, item 15): docs/guide/inventory.md is their one source of truth,
// so the page carries no copy of them that could drift from it. The guide is
// split by ci/internal/inventoryguide, the library the inventory scripts'
// generator shares (PRD #828 decision 3), so the page and the scripts read the
// same commands.

// sourceData is one source as the inventory page shows it: the commands of its
// two guide sections, each one command a visitor copies on its own, and the
// name of its inventory script, a file of the bundle the page links, and the
// script's page on GitHub at the build's ref, which "View it" opens in a new tab
// (issue #864): a same-origin link to a script makes the browser save it.
type sourceData struct {
	Key             string
	Name            string
	Script          string
	ScriptURL       string
	CollectCommands []string
	BuildCommands   []string
}

// withScriptURLs sets each source's ScriptURL: the committed script under
// scriptsDir on GitHub at ref, the tag of a release build or main.
func withScriptURLs(sources map[string]sourceData, ref string) {
	for key, source := range sources {
		source.ScriptURL = repositoryBlobURL + ref + "/" + scriptsDir + "/" + source.Script
		sources[key] = source
	}
}

// sourcesData reads each source's commands from the guide under root, by the
// source's key, failing on a section that holds no command: a page without
// them would tell a visitor nothing. The page writes each source's section by
// hand, so its buttons name sections the source page holds, and takes the
// commands with {{with index .Sources "<key>"}}.
func sourcesData(root string) (map[string]sourceData, error) {
	data, err := readIn(root, filepath.FromSlash(inventoryguide.File))
	if err != nil {
		return nil, fmt.Errorf("read the inventory guide: %w", err)
	}

	guide := inventoryguide.Lines(data)
	sources := inventoryguide.Sources()
	out := make(map[string]sourceData, len(sources))

	for _, s := range sources {
		collect, err := inventoryguide.SectionCommands(guide, s.Collect)
		if err != nil {
			return nil, err
		}

		build, err := inventoryguide.SectionCommands(guide, s.Build)
		if err != nil {
			return nil, err
		}

		out[s.Key] = sourceData{Key: s.Key, Name: s.Name, Script: scriptName(s.Key), CollectCommands: collect, BuildCommands: build}
	}

	return out, nil
}
