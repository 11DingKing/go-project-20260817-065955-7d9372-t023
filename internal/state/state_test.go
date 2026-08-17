package state

import (
	"testing"
	"time"
)

func TestStore_LoadEmpty(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := s.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.IsComplete("B01") {
		t.Error("empty store should not be complete")
	}
}

func TestStore_MarkBatch_CompleteAndPersisted(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkBatch("B01", BatchRecord{Status: BatchCompleted, Attempts: 1, Processed: 5}); err != nil {
		t.Fatal(err)
	}
	if !s.IsComplete("B01") {
		t.Error("B01 should be complete")
	}
	s2 := NewStore(dir)
	if err := s2.Load(); err != nil {
		t.Fatal(err)
	}
	if !s2.IsComplete("B01") {
		t.Error("B01 should persist as complete across stores")
	}
	rec, ok := s2.BatchRecord("B01")
	if !ok || rec.Status != BatchCompleted || rec.Attempts != 1 {
		t.Errorf("unexpected record: %+v", rec)
	}
}

func TestStore_FailedNotSkipped(t *testing.T) {
	s := NewStore(t.TempDir())
	s.Load()
	if err := s.MarkBatch("B02", BatchRecord{Status: BatchFailed, Attempts: 3, Error: "boom"}); err != nil {
		t.Fatal(err)
	}
	if s.IsComplete("B02") {
		t.Error("failed batch must not be treated as complete")
	}
	rec, ok := s.BatchRecord("B02")
	if !ok || rec.Status != BatchFailed || rec.Error != "boom" {
		t.Errorf("unexpected record: %+v ok=%v", rec, ok)
	}
}

func TestStore_AtomicOverwrite(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	s.Load()
	if err := s.MarkBatch("B01", BatchRecord{Status: BatchCompleted}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkBatch("B02", BatchRecord{Status: BatchCompleted}); err != nil {
		t.Fatal(err)
	}
	s2 := NewStore(dir)
	s2.Load()
	if !s2.IsComplete("B01") || !s2.IsComplete("B02") {
		t.Error("both batches should persist after atomic overwrite")
	}
}

func TestStore_AuditAppendRead(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	for i := 0; i < 3; i++ {
		if err := s.AppendAudit(AuditEvent{RunID: "r", Type: "batch_complete", Batch: "B", Time: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.ReadAudit()
	if err != nil {
		t.Fatalf("ReadAudit: %v", err)
	}
	if len(events) != 3 {
		t.Errorf("expected 3 events, got %d", len(events))
	}
}

func TestBatchStatus_IsTerminal(t *testing.T) {
	if !BatchCompleted.IsTerminal() || !BatchFailed.IsTerminal() || !BatchSkipped.IsTerminal() {
		t.Error("completed/failed/skipped should be terminal")
	}
	if BatchRunning.IsTerminal() || BatchPending.IsTerminal() {
		t.Error("running/pending should not be terminal")
	}
}
