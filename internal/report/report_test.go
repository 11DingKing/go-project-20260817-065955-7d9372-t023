package report

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"digitalmuseum/archiver/internal/checker"
	"digitalmuseum/archiver/internal/manifest"
	"digitalmuseum/archiver/internal/scan"
)

func TestWriteReport(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(filepath.Join(dir, "out"), filepath.Join(dir, "exc"))
	sum := Summary{RunID: "r1", Mode: "live", Total: 2, Passed: 1, Failed: 1, Batches: []BatchSummary{{Batch: "B01", Total: 2, Passed: 1, Failed: 1}}}
	path, err := w.WriteReport("r1", sum)
	if err != nil {
		t.Fatalf("WriteReport: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("report not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "report-latest.json")); err != nil {
		t.Errorf("latest report not written: %v", err)
	}
}

func TestWriteExceptions(t *testing.T) {
	dir := t.TempDir()
	w := NewWriter(filepath.Join(dir, "out"), filepath.Join(dir, "exc"))
	results := []checker.Result{
		{AssetID: "a1", Batch: "B", Entry: manifest.Entry{Filename: "a1.png"}, Status: checker.StatusFail, Issues: []checker.Issue{{Code: "file_corrupt", Severity: checker.SeverityError, Field: "content", Message: "bad decode"}}},
		{AssetID: "a2", Batch: "B", Entry: manifest.Entry{Filename: "a2.png"}, Status: checker.StatusPass},
	}
	path, err := w.WriteExceptions("r1", results)
	if err != nil {
		t.Fatalf("WriteExceptions: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Error("exceptions file empty")
	}
	if !strings.Contains(string(data), "file_corrupt") {
		t.Error("exceptions should contain file_corrupt")
	}
}

func TestIsolateExceptions_CopiesFailures(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "images", "B01")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(srcDir, "bad.png")
	if err := os.WriteFile(srcFile, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	excDir := filepath.Join(dir, "exc")
	w := NewWriter(filepath.Join(dir, "out"), excDir)
	results := []checker.Result{
		{AssetID: "a1", Batch: "B01", Entry: manifest.Entry{Filename: "bad.png"}, File: scan.FileInfo{Path: srcFile, Exists: true}, Status: checker.StatusFail},
		{AssetID: "a2", Batch: "B01", Entry: manifest.Entry{Filename: "ok.png"}, File: scan.FileInfo{Path: filepath.Join(srcDir, "ok.png"), Exists: true}, Status: checker.StatusPass},
		{AssetID: "a3", Batch: "B01", Entry: manifest.Entry{Filename: "absent.png"}, File: scan.FileInfo{Path: filepath.Join(srcDir, "absent.png")}, Status: checker.StatusMissing},
	}
	n, err := w.IsolateExceptions(context.Background(), dir, "B01", results)
	if err != nil {
		t.Fatalf("IsolateExceptions: %v", err)
	}
	if n != 1 {
		t.Fatalf("isolated %d, want 1", n)
	}
	dst := filepath.Join(excDir, "B01", "bad.png")
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("expected isolated file at %s: %v", dst, err)
	}
}
