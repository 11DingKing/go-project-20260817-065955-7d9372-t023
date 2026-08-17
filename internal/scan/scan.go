// Package scan inspects image directories and reports per-file metadata.
package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"digitalmuseum/archiver/internal/manifest"
)

// FileInfo holds the inspected metadata for a single image file.
type FileInfo struct {
	Path     string
	Filename string
	Size     int64
	Width    int
	Height   int
	Format   string
	Checksum string
	Exists   bool
	Readable bool
	Error    string
}

// BatchScan is the result of scanning one batch directory.
type BatchScan struct {
	Files      map[string]FileInfo
	Unexpected []string
	Missing    []string
}

// Scanner walks batch directories under Root and inspects each file.
type Scanner struct {
	Root  string
	Delay time.Duration
}

// InspectFile opens, hashes, and decodes a single image file.
func (s *Scanner) InspectFile(path string) (FileInfo, error) {
	fi := FileInfo{Path: path, Filename: filepath.Base(path)}
	st, err := os.Stat(path)
	if err != nil {
		fi.Error = err.Error()
		return fi, err
	}
	fi.Exists = true
	fi.Size = st.Size()
	if fi.Size == 0 {
		fi.Error = "empty file"
		return fi, fmt.Errorf("empty file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		fi.Error = err.Error()
		return fi, err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		fi.Error = err.Error()
		return fi, err
	}
	fi.Checksum = hex.EncodeToString(hash.Sum(nil))
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		fi.Error = err.Error()
		return fi, err
	}
	img, format, err := image.Decode(f)
	if err != nil {
		fi.Error = err.Error()
		return fi, fmt.Errorf("decode %s: %w", path, err)
	}
	fi.Readable = true
	fi.Format = format
	bounds := img.Bounds()
	fi.Width = bounds.Dx()
	fi.Height = bounds.Dy()
	return fi, nil
}

// ScanBatch scans the directory Root/batch for the expected files in entries.
func (s *Scanner) ScanBatch(ctx context.Context, batch string, entries []manifest.Entry) (BatchScan, error) {
	dir := filepath.Join(s.Root, batch)
	out := BatchScan{Files: make(map[string]FileInfo, len(entries))}
	expected := make(map[string]bool, len(entries))
	for _, e := range entries {
		expected[e.Filename] = true
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return out, fmt.Errorf("scan batch %s: %w", batch, err)
	}
	present := make(map[string]string, len(dirEntries))
	for _, de := range dirEntries {
		if de.IsDir() {
			continue
		}
		present[de.Name()] = filepath.Join(dir, de.Name())
	}
	for _, e := range entries {
		if s.Delay > 0 {
			select {
			case <-time.After(s.Delay):
			case <-ctx.Done():
				return out, ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return out, err
		}
		full, ok := present[e.Filename]
		if !ok {
			out.Missing = append(out.Missing, e.AssetID)
			out.Files[e.AssetID] = FileInfo{Path: filepath.Join(dir, e.Filename), Filename: e.Filename, Error: "file not found"}
			continue
		}
		fi, _ := s.InspectFile(full)
		fi.Filename = e.Filename
		out.Files[e.AssetID] = fi
	}
	for name := range present {
		if !expected[name] {
			out.Unexpected = append(out.Unexpected, name)
		}
	}
	sort.Strings(out.Unexpected)
	return out, nil
}
