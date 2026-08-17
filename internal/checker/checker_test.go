package checker

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"digitalmuseum/archiver/internal/manifest"
	"digitalmuseum/archiver/internal/scan"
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

func newCheckerWithArtists(minW, minH int) *Checker {
	artists := []manifest.Artist{
		{ArtistID: "ART001", Name: "Zhang San", ExhibitionSessions: []string{"2020 Autumn"}},
	}
	return New(artists, nil, minW, minH, []string{"png", "jpeg", "gif"})
}

func TestCheckEntry_Pass(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a00001.png")
	writePNG(t, p, 4, 4, 0)
	fi, _ := (&scan.Scanner{}).InspectFile(p)
	c := newCheckerWithArtists(2, 2)
	e := manifest.Entry{AssetID: "a00001", Filename: "a00001.png", Batch: "B01", ArtistID: "ART001", ArtistName: "Zhang San", WorkTitle: "Spring", Year: 2020, ExhibitionSession: "2020 Autumn", Format: "png"}
	r := c.CheckEntry(e, fi)
	if r.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %+v", r.Status, r.Issues)
	}
}

func TestCheckEntry_ResolutionLow(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a00001.png")
	writePNG(t, p, 4, 4, 0)
	fi, _ := (&scan.Scanner{}).InspectFile(p)
	c := newCheckerWithArtists(1920, 1080)
	e := manifest.Entry{AssetID: "a00001", Filename: "a00001.png", Batch: "B01", ArtistID: "ART001", ArtistName: "Zhang San", WorkTitle: "Spring", Year: 2020, ExhibitionSession: "2020 Autumn", Format: "png"}
	r := c.CheckEntry(e, fi)
	if r.Status != StatusFail {
		t.Fatalf("expected fail, got %s", r.Status)
	}
	found := false
	for _, iss := range r.Issues {
		if iss.Code == "resolution_low" {
			found = true
		}
	}
	if !found {
		t.Error("expected resolution_low issue")
	}
}

func TestCheckEntry_MissingFile(t *testing.T) {
	c := newCheckerWithArtists(0, 0)
	e := manifest.Entry{AssetID: "a00001", Filename: "a00001.png", Batch: "B01", ArtistID: "ART001", ArtistName: "Zhang San", WorkTitle: "Spring", Year: 2020, ExhibitionSession: "2020 Autumn"}
	r := c.CheckEntry(e, scan.FileInfo{Path: "/x/a00001.png", Filename: "a00001.png"})
	if r.Status != StatusMissing {
		t.Fatalf("expected missing, got %s", r.Status)
	}
	found := false
	for _, iss := range r.Issues {
		if iss.Code == "missing_file" {
			found = true
		}
	}
	if !found {
		t.Error("expected missing_file issue")
	}
}

func TestCheckEntry_FieldMissing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a00001.png")
	writePNG(t, p, 4, 4, 0)
	fi, _ := (&scan.Scanner{}).InspectFile(p)
	c := newCheckerWithArtists(0, 0)
	e := manifest.Entry{AssetID: "a00001", Filename: "a00001.png", Batch: "B01", ArtistID: "ART001"}
	r := c.CheckEntry(e, fi)
	found := false
	for _, iss := range r.Issues {
		if iss.Code == "field_missing" {
			found = true
		}
	}
	if !found {
		t.Error("expected field_missing issue")
	}
	if r.Status != StatusFail {
		t.Errorf("expected fail, got %s", r.Status)
	}
}

func TestCheckEntry_NamingNonstandard(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "UPPER.PNG")
	writePNG(t, p, 4, 4, 0)
	fi, _ := (&scan.Scanner{}).InspectFile(p)
	fi.Filename = "UPPER.PNG"
	c := newCheckerWithArtists(0, 0)
	e := manifest.Entry{AssetID: "a1", Filename: "UPPER.PNG", Batch: "B01", ArtistID: "ART001", ArtistName: "Zhang San", WorkTitle: "Spring", Year: 2020, ExhibitionSession: "2020 Autumn", Format: "png"}
	r := c.CheckEntry(e, fi)
	found := false
	for _, iss := range r.Issues {
		if iss.Code == "naming_nonstandard" {
			found = true
		}
	}
	if !found {
		t.Error("expected naming_nonstandard issue")
	}
	if r.Status != StatusWarn {
		t.Errorf("expected warn, got %s", r.Status)
	}
}

func TestCheckEntry_ArtistNotFound(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a00001.png")
	writePNG(t, p, 4, 4, 0)
	fi, _ := (&scan.Scanner{}).InspectFile(p)
	c := newCheckerWithArtists(0, 0)
	e := manifest.Entry{AssetID: "a00001", Filename: "a00001.png", Batch: "B01", ArtistID: "ART999", ArtistName: "Nobody", WorkTitle: "Spring", Year: 2020, ExhibitionSession: "2020 Autumn"}
	r := c.CheckEntry(e, fi)
	found := false
	for _, iss := range r.Issues {
		if iss.Code == "artist_not_found" {
			found = true
		}
	}
	if !found {
		t.Error("expected artist_not_found")
	}
	if r.Status != StatusFail {
		t.Errorf("expected fail, got %s", r.Status)
	}
}

func TestCrossCheck_DuplicateContent(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "a.png")
	p2 := filepath.Join(dir, "b.png")
	writePNG(t, p1, 3, 3, 5)
	writePNG(t, p2, 3, 3, 5)
	s := &scan.Scanner{}
	f1, _ := s.InspectFile(p1)
	f2, _ := s.InspectFile(p2)
	c := newCheckerWithArtists(0, 0)
	results := []Result{
		{AssetID: "a", Batch: "B", Entry: manifest.Entry{WorkTitle: "T1"}, File: f1, Status: StatusPass},
		{AssetID: "b", Batch: "B", Entry: manifest.Entry{WorkTitle: "T2"}, File: f2, Status: StatusPass},
	}
	c.CrossCheck(results)
	dup := 0
	for _, r := range results {
		for _, iss := range r.Issues {
			if iss.Code == "duplicate_content" {
				dup++
			}
		}
	}
	if dup != 2 {
		t.Errorf("expected 2 duplicate_content issues, got %d", dup)
	}
}

func TestCrossCheck_CrossSessionSameTitle(t *testing.T) {
	c := newCheckerWithArtists(0, 0)
	results := []Result{
		{Entry: manifest.Entry{WorkTitle: "Same", ExhibitionSession: "S1"}, Status: StatusPass},
		{Entry: manifest.Entry{WorkTitle: "Same", ExhibitionSession: "S2"}, Status: StatusPass},
	}
	c.CrossCheck(results)
	found := 0
	for _, r := range results {
		for _, iss := range r.Issues {
			if iss.Code == "cross_session_same_title" {
				found++
			}
		}
	}
	if found != 2 {
		t.Errorf("expected 2 cross_session issues, got %d", found)
	}
}

func TestCrossBatchCheck_TitleAcrossBatches(t *testing.T) {
	c := newCheckerWithArtists(0, 0)
	results := []Result{
		{Entry: manifest.Entry{WorkTitle: "Shared", ExhibitionSession: "S1", Batch: "B1"}, Status: StatusPass},
		{Entry: manifest.Entry{WorkTitle: "Shared", ExhibitionSession: "S1", Batch: "B2"}, Status: StatusPass},
	}
	c.CrossBatchCheck(results)
	found := 0
	for _, r := range results {
		for _, iss := range r.Issues {
			if iss.Code == "cross_session_same_title" {
				found++
			}
		}
	}
	if found != 2 {
		t.Errorf("expected 2 cross-batch issues, got %d", found)
	}
}
