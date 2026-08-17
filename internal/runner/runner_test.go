package runner

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"digitalmuseum/archiver/internal/config"
	"digitalmuseum/archiver/internal/manifest"
	"digitalmuseum/archiver/internal/scan"
	"digitalmuseum/archiver/internal/state"
)

type flakyScanner struct {
	failUntil int
	calls     int
	block     time.Duration
}

func (f *flakyScanner) ScanBatch(ctx context.Context, batch string, entries []manifest.Entry) (scan.BatchScan, error) {
	f.calls++
	if f.block > 0 {
		select {
		case <-time.After(f.block):
		case <-ctx.Done():
			return scan.BatchScan{}, ctx.Err()
		}
	}
	if f.calls <= f.failUntil {
		return scan.BatchScan{}, fmt.Errorf("simulated scan failure #%d", f.calls)
	}
	files := make(map[string]scan.FileInfo, len(entries))
	for _, e := range entries {
		files[e.AssetID] = scan.FileInfo{Path: filepath.Join("fake", e.Filename), Filename: e.Filename, Error: "no file (fake scanner)"}
	}
	return scan.BatchScan{Files: files}, nil
}

func writeFile(path, content string) {
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		panic(err)
	}
}

func writePNG(path string, w, h int, seed byte) {
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if seed != 0 && len(img.Pix) >= 4 {
		img.Pix[0] = seed
		img.Pix[3] = 255
	}
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}

func corruptFile(path string) {
	if err := os.WriteFile(path, []byte("not a png"), 0o644); err != nil {
		panic(err)
	}
}

func setupRealProject(t *testing.T) (config.Config, *scan.Scanner) {
	t.Helper()
	root := t.TempDir()
	imagesDir := filepath.Join(root, "images")
	batchDir := filepath.Join(imagesDir, "B01")
	if err := os.MkdirAll(batchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(filepath.Join(batchDir, "a00001.png"), 4, 4, 0)
	writePNG(filepath.Join(batchDir, "a00002.png"), 4, 4, 0)
	corruptFile(filepath.Join(batchDir, "a00002.png"))
	manifestCSV := "asset_id,filename,batch,artist_id,artist_name,work_title,year,exhibition_session,expected_width,expected_height,format,expected_checksum,member_id\n" +
		"a00001,a00001.png,B01,ART001,Zhang San,Spring,2020,2020 Autumn,4,4,png,,\n" +
		"a00002,a00002.png,B01,ART001,Zhang San,Summer,2020,2020 Autumn,4,4,png,,\n" +
		"a00003,a00003.png,B01,ART001,Zhang San,Fall,2020,2020 Autumn,4,4,png,,\n"
	writeFile(filepath.Join(root, "manifest.csv"), manifestCSV)
	writeFile(filepath.Join(root, "artists.csv"), "artist_id,name,birth_year,member,exhibition_sessions\nART001,Zhang San,1960,true,2020 Autumn\n")
	writeFile(filepath.Join(root, "members.csv"), "member_id,name,artist_id,title,year\nM001,Wu,ART001,Researcher,2020\n")
	cfg := config.Default()
	cfg.ManifestPath = filepath.Join(root, "manifest.csv")
	cfg.ImagesDir = imagesDir
	cfg.ArtistsPath = filepath.Join(root, "artists.csv")
	cfg.MembersPath = filepath.Join(root, "members.csv")
	cfg.OutputDir = filepath.Join(root, "output")
	cfg.ExceptionDir = filepath.Join(root, "output", "exceptions")
	cfg.StateDir = filepath.Join(root, "output", "state")
	cfg.MinWidth = 2
	cfg.MinHeight = 2
	cfg.RetryCount = 2
	return cfg, &scan.Scanner{Root: imagesDir}
}

func TestRunner_FullRun_Isolates(t *testing.T) {
	cfg, sc := setupRealProject(t)
	r, err := New(cfg, sc, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	sum, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if sum.Passed != 1 {
		t.Errorf("passed = %d, want 1", sum.Passed)
	}
	if sum.Failed != 1 {
		t.Errorf("failed = %d, want 1", sum.Failed)
	}
	if sum.Missing != 1 {
		t.Errorf("missing = %d, want 1", sum.Missing)
	}
	if sum.Isolated != 1 {
		t.Errorf("isolated = %d, want 1", sum.Isolated)
	}
	dst := filepath.Join(cfg.ExceptionDir, "B01", "a00002.png")
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("expected isolated file at %s: %v", dst, err)
	}
}

func TestRunner_DryRun_NoWrites(t *testing.T) {
	cfg, sc := setupRealProject(t)
	cfg.DryRun = true
	r, err := New(cfg, sc, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	sum, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if sum.Passed != 1 || sum.Failed != 1 || sum.Missing != 1 {
		t.Errorf("dry-run counts unexpected: %+v", sum)
	}
	if _, err := os.Stat(cfg.StateDir); !os.IsNotExist(err) {
		t.Errorf("dry-run should not create state dir, got %v", err)
	}
	if _, err := os.Stat(cfg.OutputDir); !os.IsNotExist(err) {
		t.Errorf("dry-run should not create output dir, got %v", err)
	}
}

func TestRunner_IncrementalSkip(t *testing.T) {
	cfg, sc := setupRealProject(t)
	r1, err := New(cfg, sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r1.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	// Second runner loads the persisted checkpoint and should skip B01.
	r2, err := New(cfg, sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := r2.Run(context.Background())
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if sum.Skipped != 1 {
		t.Errorf("expected 1 skipped batch, got %d", sum.Skipped)
	}
	if sum.Total != 0 {
		t.Errorf("re-processed %d entries, expected incremental skip", sum.Total)
	}
}

func TestRunner_RetryThenSucceed(t *testing.T) {
	cfg, _ := setupRealProject(t)
	cfg.DryRun = true
	cfg.RetryCount = 3
	fs := &flakyScanner{failUntil: 2}
	r, err := New(cfg, fs, nil)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if fs.calls != 3 {
		t.Errorf("scanner called %d times, want 3", fs.calls)
	}
	if len(sum.Batches) != 1 || sum.Batches[0].Status != string(state.BatchCompleted) {
		t.Errorf("batch not completed after retry: %+v", sum.Batches)
	}
}

func TestRunner_RetryExhausted(t *testing.T) {
	cfg, _ := setupRealProject(t)
	cfg.DryRun = true
	cfg.RetryCount = 2
	fs := &flakyScanner{failUntil: 100}
	r, err := New(cfg, fs, nil)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("Run returned error %v; partial runs should not hard-fail", err)
	}
	if len(sum.Batches) != 1 {
		t.Fatalf("expected 1 batch in summary, got %d", len(sum.Batches))
	}
	bs := sum.Batches[0]
	if bs.Status != string(state.BatchFailed) {
		t.Errorf("expected batch failed, got %s", bs.Status)
	}
	if bs.Attempts != 2 {
		t.Errorf("expected 2 attempts, got %d", bs.Attempts)
	}
}

func TestRunner_Cancellation(t *testing.T) {
	cfg, _ := setupRealProject(t)
	cfg.DryRun = true
	fs := &flakyScanner{block: 200 * time.Millisecond}
	r, err := New(cfg, fs, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = r.Run(ctx)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}

func TestRunner_LiveAuditTrail(t *testing.T) {
	cfg, sc := setupRealProject(t)
	r, err := New(cfg, sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	store := state.NewStore(cfg.StateDir)
	events, err := store.ReadAudit()
	if err != nil {
		t.Fatalf("ReadAudit: %v", err)
	}
	if len(events) < 3 {
		t.Fatalf("expected at least 3 audit events, got %d", len(events))
	}
	types := map[string]bool{}
	for _, ev := range events {
		types[ev.Type] = true
	}
	for _, want := range []string{"run_start", "batch_complete", "run_finish"} {
		if !types[want] {
			t.Errorf("audit missing %q event", want)
		}
	}
}
