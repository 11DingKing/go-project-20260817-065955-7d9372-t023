package scan

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"digitalmuseum/archiver/internal/manifest"
)

func writePNG(t *testing.T, path string, w, h int, seed byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if seed != 0 && len(img.Pix) >= 4 {
		img.Pix[0] = seed
		img.Pix[3] = 255
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestInspectFile_PNG(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a00001.png")
	writePNG(t, p, 4, 4, 0)
	s := &Scanner{}
	fi, err := s.InspectFile(p)
	if err != nil {
		t.Fatalf("InspectFile: %v", err)
	}
	if !fi.Exists || !fi.Readable {
		t.Errorf("expected exists and readable, got %+v", fi)
	}
	if fi.Width != 4 || fi.Height != 4 {
		t.Errorf("dims got %dx%d", fi.Width, fi.Height)
	}
	if fi.Format != "png" {
		t.Errorf("format got %q", fi.Format)
	}
	if fi.Checksum == "" {
		t.Error("empty checksum")
	}
}

func TestInspectFile_Missing(t *testing.T) {
	s := &Scanner{}
	fi, err := s.InspectFile(filepath.Join(t.TempDir(), "nope.png"))
	if err == nil {
		t.Fatal("expected error")
	}
	if fi.Exists {
		t.Error("Exists should be false")
	}
}

func TestInspectFile_Corrupt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bad.png")
	if err := os.WriteFile(p, []byte("not really a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Scanner{}
	fi, err := s.InspectFile(p)
	if err == nil {
		t.Fatal("expected decode error")
	}
	if !fi.Exists {
		t.Error("Exists should be true")
	}
	if fi.Readable {
		t.Error("Readable should be false")
	}
}

func TestInspectFile_ChecksumIdentical(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "a.png")
	p2 := filepath.Join(dir, "b.png")
	writePNG(t, p1, 3, 3, 7)
	writePNG(t, p2, 3, 3, 7)
	s := &Scanner{}
	f1, _ := s.InspectFile(p1)
	f2, _ := s.InspectFile(p2)
	if f1.Checksum != f2.Checksum {
		t.Errorf("identical content should match: %s vs %s", f1.Checksum, f2.Checksum)
	}
	p3 := filepath.Join(dir, "c.png")
	writePNG(t, p3, 3, 3, 9)
	f3, _ := s.InspectFile(p3)
	if f1.Checksum == f3.Checksum {
		t.Error("different content should differ")
	}
}

func TestScanBatch_FoundMissingUnexpected(t *testing.T) {
	root := t.TempDir()
	batchDir := filepath.Join(root, "B01")
	if err := os.MkdirAll(batchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(batchDir, "a00001.png"), 2, 2, 0)
	if err := os.WriteFile(filepath.Join(batchDir, "extra.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []manifest.Entry{
		{AssetID: "a00001", Filename: "a00001.png", Batch: "B01"},
		{AssetID: "a00002", Filename: "a00002.png", Batch: "B01"},
	}
	s := &Scanner{Root: root}
	out, err := s.ScanBatch(context.Background(), "B01", entries)
	if err != nil {
		t.Fatalf("ScanBatch: %v", err)
	}
	if len(out.Missing) != 1 || out.Missing[0] != "a00002" {
		t.Errorf("missing = %v", out.Missing)
	}
	if len(out.Unexpected) != 1 || out.Unexpected[0] != "extra.txt" {
		t.Errorf("unexpected = %v", out.Unexpected)
	}
	fi := out.Files["a00001"]
	if !fi.Exists || !fi.Readable {
		t.Errorf("a00001 should be readable, got %+v", fi)
	}
	fi2 := out.Files["a00002"]
	if fi2.Exists {
		t.Error("a00002 should not exist")
	}
}

func TestScanBatch_Cancellation(t *testing.T) {
	root := t.TempDir()
	batchDir := filepath.Join(root, "B01")
	if err := os.MkdirAll(batchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	entries := make([]manifest.Entry, 10)
	for i := range entries {
		entries[i] = manifest.Entry{AssetID: "a", Filename: "a.png", Batch: "B01"}
	}
	s := &Scanner{Root: root, Delay: 50 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := s.ScanBatch(ctx, "B01", entries)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}
