// Package config loads and validates the archiver configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Config holds all runtime parameters for an archiver run.
type Config struct {
	ManifestPath      string   `json:"manifest_path"`
	ImagesDir         string   `json:"images_dir"`
	ArtistsPath       string   `json:"artists_path"`
	MembersPath       string   `json:"members_path"`
	OutputDir         string   `json:"output_dir"`
	ExceptionDir      string   `json:"exception_dir"`
	StateDir          string   `json:"state_dir"`
	Batch             string   `json:"batch"`
	MinWidth          int      `json:"min_width"`
	MinHeight         int      `json:"min_height"`
	AllowedFormats    []string `json:"allowed_formats"`
	RetryCount        int      `json:"retry_count"`
	MaxExceptionRatio float64  `json:"max_exception_ratio"`
	DryRun            bool     `json:"dry_run"`
	ScanDelayMs       int      `json:"scan_delay_ms"`
}

// Default returns a Config populated with sensible production defaults.
func Default() Config {
	return Config{
		OutputDir:         "output",
		MinWidth:          1920,
		MinHeight:         1080,
		AllowedFormats:    []string{"png", "jpeg", "gif"},
		RetryCount:        3,
		MaxExceptionRatio: 1.0,
	}
}

// Load reads a JSON config file and merges it over the defaults.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %q: %w", path, err)
	}
	cfg.applyDefaults()
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if c.MinWidth < 0 {
		c.MinWidth = 0
	}
	if c.MinHeight < 0 {
		c.MinHeight = 0
	}
	if len(c.AllowedFormats) == 0 {
		c.AllowedFormats = []string{"png", "jpeg", "gif"}
	}
	if c.RetryCount < 1 {
		c.RetryCount = 3
	}
	if c.MaxExceptionRatio <= 0 || c.MaxExceptionRatio > 1 {
		c.MaxExceptionRatio = 1.0
	}
	if c.OutputDir == "" {
		c.OutputDir = "output"
	}
	if c.ExceptionDir == "" {
		c.ExceptionDir = filepath.Join(c.OutputDir, "exceptions")
	}
	if c.StateDir == "" {
		c.StateDir = filepath.Join(c.OutputDir, "state")
	}
}

// Validate ensures required fields are present and values are sane.
func (c Config) Validate() error {
	if c.ManifestPath == "" {
		return errors.New("manifest_path is required")
	}
	if c.ImagesDir == "" {
		return errors.New("images_dir is required")
	}
	if c.OutputDir == "" {
		return errors.New("output_dir is required")
	}
	if c.RetryCount < 1 {
		return errors.New("retry_count must be >= 1")
	}
	if c.MinWidth < 0 || c.MinHeight < 0 {
		return errors.New("min_width and min_height must be non-negative")
	}
	if c.MaxExceptionRatio < 0 || c.MaxExceptionRatio > 1 {
		return errors.New("max_exception_ratio must be in [0,1]")
	}
	return nil
}
