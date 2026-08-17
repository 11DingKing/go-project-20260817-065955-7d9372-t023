// Command archiver verifies a digital art museum's archive against its manifest.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"digitalmuseum/archiver/internal/config"
	"digitalmuseum/archiver/internal/runner"
	"digitalmuseum/archiver/internal/scan"
)

func main() {
	cfgPath := flag.String("config", "config.json", "path to JSON config file")
	batch := flag.String("batch", "", "process only this batch id")
	dryRun := flag.Bool("dry-run", false, "preview without writing changes")
	retry := flag.Int("retry", 0, "override retry count (0 = use config)")
	output := flag.String("output", "", "override output directory")
	minWidth := flag.Int("min-width", 0, "override minimum width (0 = use config)")
	minHeight := flag.Int("min-height", 0, "override minimum height (0 = use config)")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(2)
	}
	if *batch != "" {
		cfg.Batch = *batch
	}
	if *dryRun {
		cfg.DryRun = true
	}
	if *retry > 0 {
		cfg.RetryCount = *retry
	}
	if *output != "" {
		cfg.OutputDir = *output
		cfg.ExceptionDir = *output + "/exceptions"
		cfg.StateDir = *output + "/state"
	}
	if *minWidth > 0 {
		cfg.MinWidth = *minWidth
	}
	if *minHeight > 0 {
		cfg.MinHeight = *minHeight
	}

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "config invalid: %v\n", err)
		os.Exit(2)
	}

	sc := &scan.Scanner{Root: cfg.ImagesDir, Delay: time.Duration(cfg.ScanDelayMs) * time.Millisecond}
	r, err := runner.New(cfg, sc, log.Default())
	if err != nil {
		fmt.Fprintf(os.Stderr, "init: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sum, err := r.Run(ctx)
	fmt.Printf("run %s complete (mode=%s): total=%d passed=%d warned=%d failed=%d missing=%d skipped=%d\n",
		sum.RunID, sum.Mode, sum.Total, sum.Passed, sum.Warned, sum.Failed, sum.Missing, sum.Skipped)
	if err != nil {
		fmt.Fprintf(os.Stderr, "run error: %v\n", err)
		os.Exit(1)
	}
}
