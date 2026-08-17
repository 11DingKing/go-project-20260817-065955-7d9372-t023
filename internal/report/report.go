// Package report writes archive reports and exception lists and isolates failed assets.
package report

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"digitalmuseum/archiver/internal/checker"
)

// BatchSummary is the per-batch rollup in a run summary.
type BatchSummary struct {
	Batch      string `json:"batch"`
	Status     string `json:"status"`
	Attempts   int    `json:"attempts"`
	Total      int    `json:"total"`
	Passed     int    `json:"passed"`
	Warned     int    `json:"warned"`
	Failed     int    `json:"failed"`
	Missing    int    `json:"missing"`
	Isolated   int    `json:"isolated"`
	Unexpected int    `json:"unexpected"`
	DurationMs int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// Summary is the top-level result of one archiver run.
type Summary struct {
	RunID      string         `json:"run_id"`
	Mode       string         `json:"mode"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	Total      int            `json:"total"`
	Passed     int            `json:"passed"`
	Warned     int            `json:"warned"`
	Failed     int            `json:"failed"`
	Missing    int            `json:"missing"`
	Isolated   int            `json:"isolated"`
	Skipped    int            `json:"skipped"`
	Batches    []BatchSummary `json:"batches"`
}

// Writer writes reports and exception lists to disk and isolates failed files.
type Writer struct {
	OutputDir    string
	ExceptionDir string
}

// NewWriter constructs a Writer for the given output and exception directories.
func NewWriter(outputDir, exceptionDir string) *Writer {
	return &Writer{OutputDir: outputDir, ExceptionDir: exceptionDir}
}

func (w *Writer) ensureDirs() error {
	for _, d := range []string{w.OutputDir, w.ExceptionDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create dir %s: %w", d, err)
		}
	}
	return nil
}

// WriteReport writes the JSON run report and refreshes the "latest" copy.
func (w *Writer) WriteReport(runID string, sum Summary) (string, error) {
	if err := w.ensureDirs(); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(sum, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(w.OutputDir, fmt.Sprintf("report-%s.json", runID))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	_ = os.WriteFile(filepath.Join(w.OutputDir, "report-latest.json"), data, 0o644)
	return path, nil
}

// WriteExceptions writes a CSV exception list for all non-passing results.
func (w *Writer) WriteExceptions(runID string, results []checker.Result) (string, error) {
	if err := w.ensureDirs(); err != nil {
		return "", err
	}
	path := filepath.Join(w.ExceptionDir, fmt.Sprintf("exceptions-%s.csv", runID))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	wr := csv.NewWriter(f)
	defer wr.Flush()
	if err := wr.Write([]string{"asset_id", "batch", "filename", "status", "code", "severity", "field", "message"}); err != nil {
		return "", err
	}
	for _, r := range results {
		if r.Status == checker.StatusPass {
			continue
		}
		if len(r.Issues) == 0 {
			if err := wr.Write([]string{r.AssetID, r.Batch, r.Entry.Filename, string(r.Status), "", "", "", "no issues recorded"}); err != nil {
				return "", err
			}
			continue
		}
		for _, iss := range r.Issues {
			if err := wr.Write([]string{r.AssetID, r.Batch, r.Entry.Filename, string(r.Status), iss.Code, string(iss.Severity), iss.Field, iss.Message}); err != nil {
				return "", err
			}
		}
	}
	return path, nil
}

// IsolateExceptions copies failed assets into the exception directory.
func (w *Writer) IsolateExceptions(ctx context.Context, root, batch string, results []checker.Result) (int, error) {
	dst := filepath.Join(w.ExceptionDir, batch)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	count := 0
	for _, r := range results {
		if r.Status == checker.StatusPass || r.Status == checker.StatusWarn {
			continue
		}
		if !r.File.Exists {
			continue
		}
		if err := ctx.Err(); err != nil {
			return count, err
		}
		target := filepath.Join(dst, r.Entry.Filename)
		if err := copyFile(r.File.Path, target); err != nil {
			return count, fmt.Errorf("isolate %s: %w", r.Entry.Filename, err)
		}
		count++
	}
	return count, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
