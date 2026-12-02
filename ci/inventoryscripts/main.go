package main

import (
	"flag"
	"fmt"
	"os"
)

// main is the generator's skeleton (PRD #828 milestone 1): it takes the
// interface the tests run it with, -root, and fails; the generation itself
// comes with the failing tests that pin it.
func main() {
	flags := flag.NewFlagSet("inventoryscripts", flag.ContinueOnError)
	flags.String("root", ".", "the module root, holding docs/guide/inventory.md and docs/guide/inventory/<source>.jq")

	if err := flags.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	fmt.Fprintln(os.Stderr, "inventoryscripts: not implemented")
	os.Exit(1)
}
