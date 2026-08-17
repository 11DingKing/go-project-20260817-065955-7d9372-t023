package manifest

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadManifest_Valid(t *testing.T) {
	p := writeTemp(t, "manifest.csv", "asset_id,filename,batch,artist_id,artist_name,work_title,year,exhibition_session,expected_width,expected_height,format,expected_checksum,member_id\n"+
		"a00001,a00001.png,B01,ART001,Zhang San,Spring Mountain,2020,2020 Autumn,1920,1080,png,,M001\n"+
		"a00002,a00002.png,B01,ART002,Li Si,Autumn Water,2021,2021 Spring,3840,2160,png,,\n")
	entries, err := LoadManifest(p)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if entries[0].AssetID != "a00001" || entries[0].Year != 2020 || entries[0].WorkTitle != "Spring Mountain" {
		t.Fatalf("unexpected entry0: %+v", entries[0])
	}
	if entries[0].MemberID != "M001" {
		t.Errorf("entry0 member id want M001, got %q", entries[0].MemberID)
	}
	if entries[1].MemberID != "" {
		t.Errorf("entry1 member id want empty, got %q", entries[1].MemberID)
	}
}

func TestLoadManifest_MissingFile(t *testing.T) {
	if _, err := LoadManifest(filepath.Join(t.TempDir(), "nope.csv")); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoadManifest_MalformedInteger(t *testing.T) {
	p := writeTemp(t, "m.csv", "asset_id,filename,batch,artist_id,artist_name,work_title,year,exhibition_session,expected_width,expected_height,format,expected_checksum,member_id\n"+
		"a00001,a00001.png,B01,ART001,Zhang San,Spring,notayear,2020 Autumn,1920,1080,png,,\n")
	if _, err := LoadManifest(p); err == nil {
		t.Fatal("expected error for malformed year")
	}
}

func TestEntry_MissingFields(t *testing.T) {
	e := Entry{AssetID: "a1", Filename: "a1.png", Year: 2020, ExhibitionSession: "S"}
	missing := e.MissingFields()
	want := map[string]bool{"artist_id": true, "artist_name": true, "work_title": true}
	for _, m := range missing {
		delete(want, m)
	}
	if len(want) != 0 {
		t.Errorf("expected missing artist_id/artist_name/work_title, got %v", missing)
	}
	if e.RequiredFieldsComplete() {
		t.Error("RequiredFieldsComplete should be false")
	}
}

func TestGroupByBatch(t *testing.T) {
	entries := []Entry{{AssetID: "1", Batch: "B1"}, {AssetID: "2", Batch: "B2"}, {AssetID: "3", Batch: "B1"}}
	g := GroupByBatch(entries)
	if len(g["B1"]) != 2 || len(g["B2"]) != 1 {
		t.Fatalf("unexpected grouping: %+v", g)
	}
	names := SortedBatches(g)
	if len(names) != 2 || names[0] != "B1" || names[1] != "B2" {
		t.Fatalf("unexpected order: %v", names)
	}
}

func TestArtist_ParticipatedIn(t *testing.T) {
	a := Artist{ArtistID: "ART1", ExhibitionSessions: []string{"2020 Autumn", "2021 Spring"}}
	if !a.ParticipatedIn("2020 Autumn") {
		t.Error("should have participated")
	}
	if a.ParticipatedIn("2022 Winter") {
		t.Error("should not have participated")
	}
	if a.ParticipatedIn("") {
		t.Error("empty session should be false")
	}
}
