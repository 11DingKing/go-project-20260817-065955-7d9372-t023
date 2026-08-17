// Package state persists run checkpoints and the append-only audit log.
package state

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// BatchStatus is the persisted lifecycle state of a single batch.
type BatchStatus string

const (
	BatchPending   BatchStatus = "pending"
	BatchRunning   BatchStatus = "running"
	BatchCompleted BatchStatus = "completed"
	BatchFailed    BatchStatus = "failed"
	BatchSkipped   BatchStatus = "skipped"
)

// IsTerminal reports whether the status is a final state.
func (b BatchStatus) IsTerminal() bool {
	return b == BatchCompleted || b == BatchFailed || b == BatchSkipped
}

// BatchRecord is the persisted state of one batch.
type BatchRecord struct {
	Status     BatchStatus `json:"status"`
	Attempts   int         `json:"attempts"`
	UpdatedAt  time.Time   `json:"updated_at"`
	Processed  int         `json:"processed"`
	Exceptions int         `json:"exceptions"`
	Error      string      `json:"error,omitempty"`
}

// Checkpoint is the resumable state of an archiver run.
type Checkpoint struct {
	RunID   string                 `json:"run_id"`
	Batches map[string]BatchRecord `json:"batches"`
}

// AuditEvent is one entry in the append-only audit log.
type AuditEvent struct {
	Time    time.Time      `json:"time"`
	RunID   string         `json:"run_id"`
	Type    string         `json:"type"`
	Batch   string         `json:"batch,omitempty"`
	Message string         `json:"message,omitempty"`
	Details map[string]int `json:"details,omitempty"`
}

// Store persists checkpoints and audit events under a directory.
type Store struct {
	dir string
	mu  sync.Mutex
	cp  *Checkpoint
}

// NewStore creates a Store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) checkpointPath() string { return filepath.Join(s.dir, "checkpoint.json") }
func (s *Store) auditPath() string      { return filepath.Join(s.dir, "audit.jsonl") }

func (s *Store) ensureDir() error { return os.MkdirAll(s.dir, 0o755) }

// Load reads the checkpoint into memory; a missing file is treated as empty.
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := &Checkpoint{Batches: make(map[string]BatchRecord)}
	data, err := os.ReadFile(s.checkpointPath())
	if err != nil {
		if os.IsNotExist(err) {
			s.cp = cp
			return nil
		}
		return err
	}
	if err := json.Unmarshal(data, cp); err != nil {
		return fmt.Errorf("parse checkpoint: %w", err)
	}
	if cp.Batches == nil {
		cp.Batches = make(map[string]BatchRecord)
	}
	s.cp = cp
	return nil
}

// IsComplete reports whether a batch was previously completed.
func (s *Store) IsComplete(batch string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cp == nil {
		return false
	}
	rec, ok := s.cp.Batches[batch]
	return ok && rec.Status == BatchCompleted
}

// BatchRecord returns the persisted record for a batch (if any).
func (s *Store) BatchRecord(batch string) (BatchRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cp == nil {
		return BatchRecord{}, false
	}
	rec, ok := s.cp.Batches[batch]
	return rec, ok
}

// SetRunID records the active run identifier.
func (s *Store) SetRunID(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cp == nil {
		s.cp = &Checkpoint{Batches: make(map[string]BatchRecord)}
	}
	s.cp.RunID = id
	return s.saveLocked()
}

// MarkBatch updates a batch's record and persists the checkpoint atomically.
func (s *Store) MarkBatch(batch string, rec BatchRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cp == nil {
		s.cp = &Checkpoint{Batches: make(map[string]BatchRecord)}
	}
	rec.UpdatedAt = time.Now().UTC()
	s.cp.Batches[batch] = rec
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if err := s.ensureDir(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.cp, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.checkpointPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.checkpointPath())
}

// AppendAudit appends a JSON audit event to the audit log.
func (s *Store) AppendAudit(ev AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDir(); err != nil {
		return err
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now().UTC()
	}
	f, err := os.OpenFile(s.auditPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	return enc.Encode(ev)
}

// ReadAudit reads all audit events from the log.
func (s *Store) ReadAudit() ([]AuditEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.Open(s.auditPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var events []AuditEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev AuditEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("parse audit line: %w", err)
		}
		events = append(events, ev)
	}
	return events, sc.Err()
}
