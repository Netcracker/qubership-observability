// Report-fixture fills the report template with complete report documents, for the
// template's browser tests:
//
//	go run ./tools/report-fixture -o <directory> <report.json>...
//
// It validates each document against the report schema and writes <name>.html to the
// directory for each <name>.json, creating the directory if needed.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/fileoutput"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/render"
	"github.com/Netcracker/qubership-observability/fleet-manager/web"
)

func main() {
	out := flag.String("o", "", "Directory to write the HTML reports to")
	flag.Parse()
	if err := run(*out, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(out string, documents []string) error {
	if out == "" || len(documents) == 0 {
		return errors.New("usage: go run ./tools/report-fixture -o <directory> <report.json> [<report.json> ...]")
	}
	destinations := make([]string, 0, len(documents))
	for _, path := range documents {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + ".html"
		destinations = append(destinations, filepath.Join(out, name))
	}
	if err := fileoutput.CheckPaths(documents, destinations...); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for i, path := range documents {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		report, err := render.FromDocument(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := render.Write(destinations[i], web.Template(), report); err != nil {
			return err
		}
	}
	return nil
}
