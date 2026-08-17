// Package manifest loads the archive manifest and reference materials.
package manifest

import (
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Entry describes a single expected archive asset.
type Entry struct {
	AssetID           string
	Filename          string
	Batch             string
	ArtistID          string
	ArtistName        string
	WorkTitle         string
	Year              int
	ExhibitionSession string
	ExpectedWidth     int
	ExpectedHeight    int
	Format            string
	ExpectedChecksum  string
	MemberID          string
}

// RequiredFieldsComplete reports whether all mandatory metadata fields are set.
func (e Entry) RequiredFieldsComplete() bool {
	return e.AssetID != "" && e.ArtistID != "" && e.ArtistName != "" &&
		e.WorkTitle != "" && e.Year > 0 && e.ExhibitionSession != ""
}

// MissingFields returns the names of mandatory fields that are empty or invalid.
func (e Entry) MissingFields() []string {
	var missing []string
	if e.AssetID == "" {
		missing = append(missing, "asset_id")
	}
	if e.Filename == "" {
		missing = append(missing, "filename")
	}
	if e.ArtistID == "" {
		missing = append(missing, "artist_id")
	}
	if e.ArtistName == "" {
		missing = append(missing, "artist_name")
	}
	if e.WorkTitle == "" {
		missing = append(missing, "work_title")
	}
	if e.Year <= 0 {
		missing = append(missing, "year")
	}
	if e.ExhibitionSession == "" {
		missing = append(missing, "exhibition_session")
	}
	return missing
}

// Artist is a reference record for an exhibiting artist.
type Artist struct {
	ArtistID           string
	Name               string
	BirthYear          int
	Member             bool
	ExhibitionSessions []string
}

// ParticipatedIn reports whether the artist exhibited in the given session.
func (a Artist) ParticipatedIn(session string) bool {
	if session == "" {
		return false
	}
	for _, s := range a.ExhibitionSessions {
		if s == session {
			return true
		}
	}
	return false
}

// Member is a reference record for a member's academic material.
type Member struct {
	MemberID string
	Name     string
	ArtistID string
	Title    string
	Year     int
}

func readCSV(path string) ([][]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse csv %q: %w", path, err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty csv %q", path)
	}
	return rows, nil
}

func indexHeader(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		m[strings.ToLower(strings.TrimSpace(h))] = i
	}
	return m
}

func field(row []string, idx map[string]int, name string) string {
	i, ok := idx[name]
	if !ok || i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func parseInt(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q", s)
	}
	return v, nil
}

func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "y":
		return true
	default:
		return false
	}
}

// LoadManifest reads the archive manifest CSV.
func LoadManifest(path string) ([]Entry, error) {
	rows, err := readCSV(path)
	if err != nil {
		return nil, err
	}
	idx := indexHeader(rows[0])
	entries := make([]Entry, 0, len(rows)-1)
	for r, row := range rows[1:] {
		if len(row) == 0 || (len(row) == 1 && strings.TrimSpace(row[0]) == "") {
			continue
		}
		var e Entry
		e.AssetID = field(row, idx, "asset_id")
		e.Filename = field(row, idx, "filename")
		e.Batch = field(row, idx, "batch")
		e.ArtistID = field(row, idx, "artist_id")
		e.ArtistName = field(row, idx, "artist_name")
		e.WorkTitle = field(row, idx, "work_title")
		year, err := parseInt(field(row, idx, "year"))
		if err != nil {
			return nil, fmt.Errorf("manifest row %d: %w", r+2, err)
		}
		e.Year = year
		e.ExhibitionSession = field(row, idx, "exhibition_session")
		ew, err := parseInt(field(row, idx, "expected_width"))
		if err != nil {
			return nil, fmt.Errorf("manifest row %d: %w", r+2, err)
		}
		e.ExpectedWidth = ew
		eh, err := parseInt(field(row, idx, "expected_height"))
		if err != nil {
			return nil, fmt.Errorf("manifest row %d: %w", r+2, err)
		}
		e.ExpectedHeight = eh
		e.Format = field(row, idx, "format")
		e.ExpectedChecksum = field(row, idx, "expected_checksum")
		e.MemberID = field(row, idx, "member_id")
		if e.AssetID == "" && e.Filename == "" {
			continue
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// LoadArtists reads the artist reference CSV.
func LoadArtists(path string) ([]Artist, error) {
	rows, err := readCSV(path)
	if err != nil {
		return nil, err
	}
	idx := indexHeader(rows[0])
	artists := make([]Artist, 0, len(rows)-1)
	for r, row := range rows[1:] {
		if len(row) == 0 || (len(row) == 1 && strings.TrimSpace(row[0]) == "") {
			continue
		}
		var a Artist
		a.ArtistID = field(row, idx, "artist_id")
		a.Name = field(row, idx, "name")
		by, err := parseInt(field(row, idx, "birth_year"))
		if err != nil {
			return nil, fmt.Errorf("artists row %d: %w", r+2, err)
		}
		a.BirthYear = by
		a.Member = parseBool(field(row, idx, "member"))
		sessions := field(row, idx, "exhibition_sessions")
		if sessions != "" {
			for _, s := range strings.Split(sessions, "|") {
				if s = strings.TrimSpace(s); s != "" {
					a.ExhibitionSessions = append(a.ExhibitionSessions, s)
				}
			}
		}
		if a.ArtistID == "" {
			continue
		}
		artists = append(artists, a)
	}
	return artists, nil
}

// LoadMembers reads the member reference CSV.
func LoadMembers(path string) ([]Member, error) {
	rows, err := readCSV(path)
	if err != nil {
		return nil, err
	}
	idx := indexHeader(rows[0])
	members := make([]Member, 0, len(rows)-1)
	for r, row := range rows[1:] {
		if len(row) == 0 || (len(row) == 1 && strings.TrimSpace(row[0]) == "") {
			continue
		}
		var m Member
		m.MemberID = field(row, idx, "member_id")
		m.Name = field(row, idx, "name")
		m.ArtistID = field(row, idx, "artist_id")
		m.Title = field(row, idx, "title")
		y, err := parseInt(field(row, idx, "year"))
		if err != nil {
			return nil, fmt.Errorf("members row %d: %w", r+2, err)
		}
		m.Year = y
		if m.MemberID == "" {
			continue
		}
		members = append(members, m)
	}
	return members, nil
}

// GroupByBatch partitions entries by their batch identifier.
func GroupByBatch(entries []Entry) map[string][]Entry {
	groups := make(map[string][]Entry)
	for _, e := range entries {
		b := e.Batch
		if b == "" {
			b = "default"
		}
		groups[b] = append(groups[b], e)
	}
	return groups
}

// SortedBatches returns the batch keys of groups in sorted order.
func SortedBatches(groups map[string][]Entry) []string {
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
