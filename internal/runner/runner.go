// Package runner orchestrates batch scanning, checking, reporting, and state.
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"time"

	"digitalmuseum/archiver/internal/checker"
	"digitalmuseum/archiver/internal/config"
	"digitalmuseum/archiver/internal/manifest"
	"digitalmuseum/archiver/internal/report"
	"digitalmuseum/archiver/internal/scan"
	"digitalmuseum/archiver/internal/state"
)

// BatchScanner scans a single batch directory.
type BatchScanner interface {
	ScanBatch(ctx context.Context, batch string, entries []manifest.Entry) (scan.BatchScan, error)
}

// Runner executes one archiver run.
type Runner struct {
	cfg     config.Config
	entries []manifest.Entry
	artists []manifest.Artist
	members []manifest.Member
	scanner BatchScanner
	checker *checker.Checker
	writer  *report.Writer
	store   *state.Store
	logger  *log.Logger
}

// New builds a Runner from config, loading manifest and reference data.
func New(cfg config.Config, sc BatchScanner, logger *log.Logger) (*Runner, error) {
	entries, err := manifest.LoadManifest(cfg.ManifestPath)
	if err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}
	var artists []manifest.Artist
	if cfg.ArtistsPath != "" {
		artists, err = manifest.LoadArtists(cfg.ArtistsPath)
		if err != nil {
			return nil, fmt.Errorf("load artists: %w", err)
		}
	}
	var members []manifest.Member
	if cfg.MembersPath != "" {
		members, err = manifest.LoadMembers(cfg.MembersPath)
		if err != nil {
			return nil, fmt.Errorf("load members: %w", err)
		}
	}
	ck := checker.New(artists, members, cfg.MinWidth, cfg.MinHeight, cfg.AllowedFormats)
	w := report.NewWriter(cfg.OutputDir, cfg.ExceptionDir)
	st := state.NewStore(cfg.StateDir)
	if err := st.Load(); err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Runner{
		cfg:     cfg,
		entries: entries,
		artists: artists,
		members: members,
		scanner: sc,
		checker: ck,
		writer:  w,
		store:   st,
		logger:  logger,
	}, nil
}

func (r *Runner) mode() string {
	if r.cfg.DryRun {
		return "dry-run"
	}
	return "live"
}

func (r *Runner) logf(format string, args ...any) {
	r.logger.Printf(format, args...)
}

func (r *Runner) audit(ev state.AuditEvent) {
	if r.cfg.DryRun {
		return
	}
	if err := r.store.AppendAudit(ev); err != nil {
		r.logf("audit write failed: %v", err)
	}
}

func newRunID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b)
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt*attempt) * 50 * time.Millisecond
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func tally(results []checker.Result) (passed, warned, failed, missing int) {
	for _, res := range results {
		switch res.Status {
		case checker.StatusPass:
			passed++
		case checker.StatusWarn:
			warned++
		case checker.StatusFail:
			failed++
		case checker.StatusMissing:
			missing++
		}
	}
	return
}

// Run executes the configured archiver run and returns a summary.
func (r *Runner) Run(ctx context.Context) (report.Summary, error) {
	runID := newRunID()
	start := time.Now()
	sum := report.Summary{RunID: runID, Mode: r.mode(), StartedAt: start}
	r.logf("run %s started (mode=%s, entries=%d)", runID, sum.Mode, len(r.entries))
	if !r.cfg.DryRun {
		_ = r.store.SetRunID(runID)
	}
	r.audit(state.AuditEvent{RunID: runID, Type: "run_start", Time: start, Message: fmt.Sprintf("mode=%s batch=%q entries=%d", sum.Mode, r.cfg.Batch, len(r.entries))})

	groups := manifest.GroupByBatch(r.entries)
	batchNames := manifest.SortedBatches(groups)

	allResults := make([]checker.Result, 0)
	interrupted := false

	for _, batch := range batchNames {
		if r.cfg.Batch != "" && batch != r.cfg.Batch {
			continue
		}
		if err := ctx.Err(); err != nil {
			interrupted = true
			break
		}
		entries := groups[batch]
		if !r.cfg.DryRun && r.store.IsComplete(batch) {
			sum.Skipped++
			sum.Batches = append(sum.Batches, report.BatchSummary{Batch: batch, Status: string(state.BatchSkipped)})
			r.audit(state.AuditEvent{RunID: runID, Type: "batch_skip", Batch: batch, Message: "incremental skip (already completed)"})
			r.logf("batch %s: skipped (already completed)", batch)
			continue
		}
		bs, results, err := r.processBatchWithRetry(ctx, runID, batch, entries)
		sum.Batches = append(sum.Batches, bs)
		if err != nil {
			if ctx.Err() != nil {
				interrupted = true
				r.logf("run interrupted at batch %s: %v", batch, err)
				break
			}
			r.logf("batch %s permanently failed: %v", batch, err)
			continue
		}
		allResults = append(allResults, results...)
	}

	if len(allResults) > 0 {
		r.checker.CrossBatchCheck(allResults)
	}
	r.recompute(&sum, allResults)
	sum.FinishedAt = time.Now()
	r.audit(state.AuditEvent{RunID: runID, Type: "run_finish", Time: sum.FinishedAt, Message: fmt.Sprintf("total=%d passed=%d warned=%d failed=%d missing=%d skipped=%d", sum.Total, sum.Passed, sum.Warned, sum.Failed, sum.Missing, sum.Skipped), Details: map[string]int{"total": sum.Total, "passed": sum.Passed, "warned": sum.Warned, "failed": sum.Failed, "missing": sum.Missing, "skipped": sum.Skipped}})
	if !r.cfg.DryRun {
		if _, err := r.writer.WriteExceptions(runID, allResults); err != nil {
			r.logf("write exceptions failed: %v", err)
		}
		if _, err := r.writer.WriteReport(runID, sum); err != nil {
			r.logf("write report failed: %v", err)
		}
	}
	r.logf("run %s finished: total=%d passed=%d warned=%d failed=%d missing=%d skipped=%d", runID, sum.Total, sum.Passed, sum.Warned, sum.Failed, sum.Missing, sum.Skipped)
	if interrupted {
		return sum, ctx.Err()
	}
	return sum, nil
}

func (r *Runner) recompute(sum *report.Summary, allResults []checker.Result) {
	byBatch := make(map[string][]checker.Result)
	for _, res := range allResults {
		byBatch[res.Batch] = append(byBatch[res.Batch], res)
	}
	for i := range sum.Batches {
		bs := &sum.Batches[i]
		if bs.Status != string(state.BatchCompleted) {
			continue
		}
		p, w, f, m := tally(byBatch[bs.Batch])
		bs.Passed = p
		bs.Warned = w
		bs.Failed = f
		bs.Missing = m
		bs.Total = p + w + f + m
	}
	sum.Total = 0
	sum.Passed = 0
	sum.Warned = 0
	sum.Failed = 0
	sum.Missing = 0
	sum.Isolated = 0
	for _, bs := range sum.Batches {
		sum.Total += bs.Total
		sum.Passed += bs.Passed
		sum.Warned += bs.Warned
		sum.Failed += bs.Failed
		sum.Missing += bs.Missing
		sum.Isolated += bs.Isolated
	}
}

func (r *Runner) processBatchWithRetry(ctx context.Context, runID, batch string, entries []manifest.Entry) (report.BatchSummary, []checker.Result, error) {
	maxAttempts := r.cfg.RetryCount
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return report.BatchSummary{Batch: batch, Status: string(state.BatchFailed), Attempts: attempt - 1}, nil, err
		}
		r.logf("batch %s: attempt %d/%d", batch, attempt, maxAttempts)
		if !r.cfg.DryRun {
			_ = r.store.MarkBatch(batch, state.BatchRecord{Status: state.BatchRunning, Attempts: attempt, Processed: len(entries)})
			r.audit(state.AuditEvent{RunID: runID, Type: "batch_start", Batch: batch, Message: fmt.Sprintf("attempt %d/%d", attempt, maxAttempts), Details: map[string]int{"attempt": attempt, "entries": len(entries)}})
		}
		start := time.Now()
		bs, results, perr := r.processBatch(ctx, runID, batch, entries)
		if perr == nil {
			bs.Attempts = attempt
			bs.DurationMs = time.Since(start).Milliseconds()
			if !r.cfg.DryRun {
				_ = r.store.MarkBatch(batch, state.BatchRecord{Status: state.BatchCompleted, Attempts: attempt, Processed: bs.Passed + bs.Warned, Exceptions: bs.Failed + bs.Missing})
				r.audit(state.AuditEvent{RunID: runID, Type: "batch_complete", Batch: batch, Details: map[string]int{"passed": bs.Passed, "warned": bs.Warned, "failed": bs.Failed, "missing": bs.Missing, "isolated": bs.Isolated}})
			}
			return bs, results, nil
		}
		lastErr = perr
		if err := ctx.Err(); err != nil {
			if !r.cfg.DryRun {
				_ = r.store.MarkBatch(batch, state.BatchRecord{Status: state.BatchFailed, Attempts: attempt, Error: err.Error()})
				r.audit(state.AuditEvent{RunID: runID, Type: "batch_fail", Batch: batch, Message: "cancelled: " + err.Error()})
			}
			return report.BatchSummary{Batch: batch, Status: string(state.BatchFailed), Attempts: attempt, Error: err.Error()}, nil, err
		}
		if attempt < maxAttempts {
			r.logf("batch %s: attempt %d failed (%v), retrying", batch, attempt, perr)
			select {
			case <-time.After(backoff(attempt)):
			case <-ctx.Done():
				return report.BatchSummary{Batch: batch, Status: string(state.BatchFailed), Attempts: attempt}, nil, ctx.Err()
			}
		}
	}
	if !r.cfg.DryRun {
		_ = r.store.MarkBatch(batch, state.BatchRecord{Status: state.BatchFailed, Attempts: maxAttempts, Error: lastErr.Error()})
		r.audit(state.AuditEvent{RunID: runID, Type: "batch_fail", Batch: batch, Message: "retries exhausted: " + lastErr.Error(), Details: map[string]int{"attempts": maxAttempts}})
	}
	return report.BatchSummary{Batch: batch, Status: string(state.BatchFailed), Attempts: maxAttempts, Error: lastErr.Error()}, nil, fmt.Errorf("batch %s failed after %d attempts: %w", batch, maxAttempts, lastErr)
}

func (r *Runner) processBatch(ctx context.Context, runID, batch string, entries []manifest.Entry) (report.BatchSummary, []checker.Result, error) {
	bscan, err := r.scanner.ScanBatch(ctx, batch, entries)
	if err != nil {
		return report.BatchSummary{Batch: batch, Status: string(state.BatchFailed)}, nil, err
	}
	results := r.checker.CheckBatch(entries, bscan.Files)
	isolated := 0
	if !r.cfg.DryRun {
		n, ierr := r.writer.IsolateExceptions(ctx, r.cfg.ImagesDir, batch, results)
		if ierr != nil && ctx.Err() == nil {
			r.logf("batch %s: isolation error: %v", batch, ierr)
		}
		isolated = n
	}
	p, w, f, m := tally(results)
	bs := report.BatchSummary{
		Batch:      batch,
		Status:     string(state.BatchCompleted),
		Total:      p + w + f + m,
		Passed:     p,
		Warned:     w,
		Failed:     f,
		Missing:    m,
		Unexpected: len(bscan.Unexpected),
		Isolated:   isolated,
	}
	return bs, results, nil
}
