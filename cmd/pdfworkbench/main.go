// Command pdfworkbench is the PDF Workbench launcher.
//
// With no arguments it prints the version line. With --self-check it resolves
// the bundled engines, verifies both run, prints their status as JSON and exits
// 0 on success or 1 on failure - the seam CI and the Windows packager use.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"pdfworkbench/internal/engine"
)

const version = "0.1.0"

func main() {
	selfCheck := flag.Bool("self-check", false, "check the bundled qpdf and Ghostscript engines, print their status as JSON, and exit 0 on success or 1 on failure")
	flag.Parse()

	if *selfCheck {
		if err := runSelfCheck(); err != nil {
			fmt.Fprintf(os.Stderr, "PDF Workbench self-check failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	fmt.Println("PDF Workbench", version)
}

// runSelfCheck resolves the engines, verifies them and writes EngineStatus as
// JSON to stdout. Every failure is returned so main can report it on stderr
// and exit non-zero.
func runSelfCheck() error {
	runner, err := engine.Locate()
	if err != nil {
		return err
	}
	status, err := runner.SelfCheck(context.Background())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(status)
}
