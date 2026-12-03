// Package inventoryguide reads the commands of the inventory guide,
// docs/guide/inventory.md, the one source of truth for the commands that
// collect a source's output and build its inventory (issue #373, PRD #828
// decision 3).
//
// Two programs split the guide the same way through it: ci/sitebuild, which
// writes each source's commands into the site's inventory page, and
// ci/inventoryscripts, which generates the per-source inventory scripts from
// the same commands (ADR 0056). Sources names the three sources and the two
// headings of each, SectionCommands returns the commands of the ```bash
// blocks under one heading, SplitCommands splits one block into the commands
// a visitor copies one by one, HeadingText reads a Markdown heading line and
// Lines splits the guide's bytes into the lines the others take.
//
// It is CI tooling, no part of the product: under ci/internal, so Go's
// internal rule keeps cmd/ and internal/ from it. It reads no file and no
// environment variable, starts no process and constructs no adapter: its
// callers read the guide and hand it the bytes. The strict depguard rule
// inventory-guide-library holds it to named standard packages, the rule
// inventory-guide-importers names ci/sitebuild and ci/inventoryscripts as its
// only importers, and the forbidigo group inventory-scripts-env refuses every
// read of the environment.
package inventoryguide
