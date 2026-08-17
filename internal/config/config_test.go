package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_MergesDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.json")
	content := `{"manifest_path":"m.csv","images_dir":"img","retry_count":5,"min_width":800}`
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ManifestPath != "m.csv" || cfg.ImagesDir != "img" || cfg.RetryCount != 5 || cfg.MinWidth != 800 {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if cfg.MinHeight != 1080 {
		t.Errorf("MinHeight should keep default 1080, got %d", cfg.MinHeight)
	}
	if len(cfg.AllowedFormats) == 0 {
		t.Error("AllowedFormats should default")
	}
	if cfg.ExceptionDir == "" || cfg.StateDir == "" {
		t.Error("derived dirs should be populated")
	}
}

func TestLoad_MissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("expected error for missing config")
	}
}

func TestValidate_RequiresManifest(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error without manifest_path")
	}
	cfg.ManifestPath = "m.csv"
	cfg.ImagesDir = "img"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
