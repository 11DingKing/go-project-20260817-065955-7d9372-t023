// Package checker validates manifest entries against scanned files and reference data.
package checker

import (
	"fmt"
	"regexp"
	"strings"

	"digitalmuseum/archiver/internal/manifest"
	"digitalmuseum/archiver/internal/scan"
)

// Status is the verification status of a single asset.
type Status string

const (
	StatusPass    Status = "pass"
	StatusWarn    Status = "warn"
	StatusFail    Status = "fail"
	StatusMissing Status = "missing"
)

// Severity classifies an issue as an error or a warning.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Issue describes a single verification problem for an asset.
type Issue struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Field    string   `json:"field"`
	Message  string   `json:"message"`
}

// Result is the verification outcome for one manifest entry.
type Result struct {
	AssetID string         `json:"asset_id"`
	Batch   string         `json:"batch"`
	Entry   manifest.Entry `json:"entry"`
	File    scan.FileInfo  `json:"file"`
	Status  Status         `json:"status"`
	Issues  []Issue        `json:"issues"`
}

// HasError reports whether any issue is an error.
func (r Result) HasError() bool {
	for _, iss := range r.Issues {
		if iss.Severity == SeverityError {
			return true
		}
	}
	return false
}

var namingPattern = regexp.MustCompile(`^[a-z0-9_]+\.(png|jpeg|jpg|gif)$`)

// Checker holds reference data and thresholds for cross-validation.
type Checker struct {
	artists map[string]manifest.Artist
	members map[string]manifest.Member
	minW    int
	minH    int
	formats map[string]bool
}

// New constructs a Checker from reference data and resolution/format thresholds.
func New(artists []manifest.Artist, members []manifest.Member, minWidth, minHeight int, formats []string) *Checker {
	c := &Checker{
		artists: make(map[string]manifest.Artist),
		members: make(map[string]manifest.Member),
		minW:    minWidth,
		minH:    minHeight,
		formats: make(map[string]bool),
	}
	for _, a := range artists {
		c.artists[a.ArtistID] = a
	}
	for _, m := range members {
		c.members[m.MemberID] = m
	}
	for _, f := range formats {
		c.formats[strings.ToLower(f)] = true
	}
	return c
}

// CheckEntry validates a single entry against its scanned file.
func (c *Checker) CheckEntry(entry manifest.Entry, file scan.FileInfo) Result {
	r := Result{AssetID: entry.AssetID, Batch: entry.Batch, Entry: entry, File: file, Status: StatusPass}

	if missing := entry.MissingFields(); len(missing) > 0 {
		r.Issues = append(r.Issues, Issue{
			Code:     "field_missing",
			Severity: SeverityError,
			Field:    strings.Join(missing, ","),
			Message:  "missing required fields: " + strings.Join(missing, ", "),
		})
	}

	if !file.Exists {
		r.Issues = append(r.Issues, Issue{
			Code:     "missing_file",
			Severity: SeverityError,
			Field:    "filename",
			Message:  fmt.Sprintf("file %q not found in batch directory", entry.Filename),
		})
		r.Status = computeStatus(r.Issues, StatusMissing)
		return r
	}

	if file.Size == 0 {
		r.Issues = append(r.Issues, Issue{Code: "size_zero", Severity: SeverityError, Field: "size", Message: "file has zero size"})
	}
	if !file.Readable {
		r.Issues = append(r.Issues, Issue{
			Code:     "file_corrupt",
			Severity: SeverityError,
			Field:    "content",
			Message:  "image could not be decoded: " + file.Error,
		})
	} else {
		if c.minW > 0 && file.Width < c.minW {
			r.Issues = append(r.Issues, Issue{Code: "resolution_low", Severity: SeverityError, Field: "width", Message: fmt.Sprintf("width %d below threshold %d", file.Width, c.minW)})
		}
		if c.minH > 0 && file.Height < c.minH {
			r.Issues = append(r.Issues, Issue{Code: "resolution_low", Severity: SeverityError, Field: "height", Message: fmt.Sprintf("height %d below threshold %d", file.Height, c.minH)})
		}
		actualFmt := strings.ToLower(file.Format)
		if len(c.formats) > 0 && !c.formats[actualFmt] {
			r.Issues = append(r.Issues, Issue{Code: "format_mismatch", Severity: SeverityError, Field: "format", Message: fmt.Sprintf("format %q not in allowed list", file.Format)})
		}
		if entry.Format != "" && strings.ToLower(entry.Format) != actualFmt {
			r.Issues = append(r.Issues, Issue{Code: "format_mismatch", Severity: SeverityWarning, Field: "format", Message: fmt.Sprintf("actual format %q differs from expected %q", file.Format, entry.Format)})
		}
		if entry.ExpectedChecksum != "" && file.Checksum != entry.ExpectedChecksum {
			r.Issues = append(r.Issues, Issue{Code: "checksum_mismatch", Severity: SeverityError, Field: "checksum", Message: "computed checksum does not match expected"})
		}
	}

	if !namingPattern.MatchString(entry.Filename) {
		r.Issues = append(r.Issues, Issue{Code: "naming_nonstandard", Severity: SeverityWarning, Field: "filename", Message: fmt.Sprintf("filename %q does not follow naming convention", entry.Filename)})
	}

	if entry.ArtistID != "" {
		artist, ok := c.artists[entry.ArtistID]
		if !ok {
			r.Issues = append(r.Issues, Issue{Code: "artist_not_found", Severity: SeverityError, Field: "artist_id", Message: fmt.Sprintf("artist %q not present in reference materials", entry.ArtistID)})
		} else {
			if entry.ArtistName != "" && artist.Name != entry.ArtistName {
				r.Issues = append(r.Issues, Issue{Code: "artist_name_mismatch", Severity: SeverityWarning, Field: "artist_name", Message: fmt.Sprintf("manifest name %q differs from reference %q", entry.ArtistName, artist.Name)})
			}
			if entry.ExhibitionSession != "" && !artist.ParticipatedIn(entry.ExhibitionSession) {
				r.Issues = append(r.Issues, Issue{Code: "session_not_participated", Severity: SeverityWarning, Field: "exhibition_session", Message: fmt.Sprintf("artist %q has no record of session %q", entry.ArtistID, entry.ExhibitionSession)})
			}
		}
	}

	if entry.MemberID != "" {
		if _, ok := c.members[entry.MemberID]; !ok {
			r.Issues = append(r.Issues, Issue{Code: "member_missing", Severity: SeverityWarning, Field: "member_id", Message: fmt.Sprintf("member %q not present in reference materials", entry.MemberID)})
		}
	}

	r.Status = computeStatus(r.Issues, r.Status)
	return r
}

func computeStatus(issues []Issue, current Status) Status {
	if current == StatusMissing {
		return StatusMissing
	}
	hasError := false
	for _, iss := range issues {
		if iss.Severity == SeverityError {
			hasError = true
		}
	}
	switch {
	case hasError:
		return StatusFail
	case len(issues) > 0:
		return StatusWarn
	default:
		return StatusPass
	}
}

// CrossCheck applies within-batch cross-entry checks: duplicate content and
// work titles shared across exhibition sessions within the same batch.
func (c *Checker) CrossCheck(results []Result) {
	byChecksum := make(map[string][]int)
	byTitle := make(map[string][]int)
	for i, r := range results {
		if r.File.Exists && r.File.Readable && r.File.Checksum != "" {
			byChecksum[r.File.Checksum] = append(byChecksum[r.File.Checksum], i)
		}
		if r.Entry.WorkTitle != "" {
			byTitle[r.Entry.WorkTitle] = append(byTitle[r.Entry.WorkTitle], i)
		}
	}
	for _, idxs := range byChecksum {
		if len(idxs) <= 1 {
			continue
		}
		for _, i := range idxs {
			results[i].Issues = append(results[i].Issues, Issue{Code: "duplicate_content", Severity: SeverityWarning, Field: "checksum", Message: fmt.Sprintf("identical content shared with %d other asset(s)", len(idxs)-1)})
		}
	}
	for _, idxs := range byTitle {
		if len(idxs) <= 1 {
			continue
		}
		sessions := make(map[string]struct{})
		for _, i := range idxs {
			sessions[results[i].Entry.ExhibitionSession] = struct{}{}
		}
		if len(sessions) > 1 {
			for _, i := range idxs {
				results[i].Issues = append(results[i].Issues, Issue{Code: "cross_session_same_title", Severity: SeverityWarning, Field: "work_title", Message: fmt.Sprintf("title %q appears across %d session(s) in this batch", results[i].Entry.WorkTitle, len(sessions))})
			}
		}
	}
	for i := range results {
		results[i].Status = computeStatus(results[i].Issues, results[i].Status)
	}
}

// CrossBatchCheck applies cross-batch checks for titles shared across batches
// or sessions. It mutates the supplied results slice in place.
func (c *Checker) CrossBatchCheck(results []Result) {
	byTitle := make(map[string][]int)
	for i, r := range results {
		if r.Entry.WorkTitle != "" {
			byTitle[r.Entry.WorkTitle] = append(byTitle[r.Entry.WorkTitle], i)
		}
	}
	for _, idxs := range byTitle {
		if len(idxs) <= 1 {
			continue
		}
		sessions := make(map[string]struct{})
		batches := make(map[string]struct{})
		for _, i := range idxs {
			sessions[results[i].Entry.ExhibitionSession] = struct{}{}
			batches[results[i].Entry.Batch] = struct{}{}
		}
		if len(sessions) > 1 || len(batches) > 1 {
			for _, i := range idxs {
				results[i].Issues = append(results[i].Issues, Issue{Code: "cross_session_same_title", Severity: SeverityWarning, Field: "work_title", Message: fmt.Sprintf("title %q shared across %d session(s) and %d batch(es)", results[i].Entry.WorkTitle, len(sessions), len(batches))})
			}
		}
	}
	for i := range results {
		results[i].Status = computeStatus(results[i].Issues, results[i].Status)
	}
}

// CheckBatch runs CheckEntry for every entry and then CrossCheck on the batch.
func (c *Checker) CheckBatch(entries []manifest.Entry, files map[string]scan.FileInfo) []Result {
	results := make([]Result, 0, len(entries))
	for _, e := range entries {
		results = append(results, c.CheckEntry(e, files[e.AssetID]))
	}
	c.CrossCheck(results)
	return results
}
