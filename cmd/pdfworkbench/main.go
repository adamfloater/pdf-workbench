// Command pdfworkbench is the PDF Workbench launcher.
//
// With --self-check it resolves the bundled engines, verifies both run,
// prints their status as JSON and exits 0 on success or 1 on failure - the
// seam CI and the Windows packager use. With no flags it starts the loopback
// server, opens the session URL in the default browser, and serves until
// /api/quit, SIGINT or SIGTERM.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pdfworkbench/internal/dialog"
	"pdfworkbench/internal/engine"
	"pdfworkbench/internal/server"
)

const version = "0.1.0"

func main() {
	selfCheck := flag.Bool("self-check", false, "check the bundled qpdf and Ghostscript engines, print their status as JSON, and exit 0 on success or 1 on failure")
	addr := flag.String("addr", "127.0.0.1:0", "address for the loopback server to listen on")
	noBrowser := flag.Bool("no-browser", false, "do not open the default browser automatically")
	flag.Parse()

	if *selfCheck {
		if err := runSelfCheck(); err != nil {
			fmt.Fprintf(os.Stderr, "PDF Workbench self-check failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	os.Exit(runApp(*addr, *noBrowser))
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

// runApp is the normal desktop lifecycle. It returns the process exit code.
func runApp(addr string, noBrowser bool) int {
	runner, err := engine.Locate()
	if err != nil {
		showEnginesNotFound(err)
		return 1
	}

	srv := server.New(runner, dialog.NewNativePicker(), version)
	url, err := srv.Start(addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "PDF Workbench could not start its local server: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "PDF Workbench is running at %s\n", url)

	if !noBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(os.Stderr, "The browser could not be opened automatically. Please open this address yourself: %s\n", url)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-ctx.Done():
	case <-srv.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(os.Stderr, "PDF Workbench closed with an error: %v\n", err)
		return 1
	}
	return 0
}
