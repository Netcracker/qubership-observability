package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/scenario"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
	"github.com/Netcracker/qubership-observability/fleet-manager/rules"
)

func main() {
	capture := flag.String("capture", "", "Directory containing the raw capture variants")
	all := flag.Bool("all", false, "Regenerate all scenarios")
	name := flag.String("scenario", "", "Regenerate one scenario by directory name")
	flag.Parse()
	if err := run(*capture, *all, *name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(capture string, all bool, name string) error {
	if capture == "" || all == (name != "") || flag.NArg() != 0 {
		return errors.New("usage: go run ./tools/scenario -capture <dir> (-all | -scenario <name>)")
	}
	needs, err := snapshot.RuleNeeds(rules.Embedded())
	if err != nil {
		return err
	}
	issues, err := scenario.Regenerate("testdata/scenarios", capture, name, needs)
	for _, issue := range issues {
		fmt.Fprintln(os.Stderr, issue)
	}
	return err
}
