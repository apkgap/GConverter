package engine

import (
	"context"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// batcher is the ONLY place that rate-limits progress (docs/00 §5.3: nobody debounces twice):
// it merges converter snapshots and flushes a BatchProgressDTO of CHANGED jobs + a full
// QueueSummaryDTO every domain.BatchFlushInterval (80 ms ≈ 12.5 Hz), with forced immediate
// flushes on terminal transitions (Ready→InProgress via the pump, *→Done/Failed), so a 500-job
// batch never loses a terminal update.
func (e *Engine) batcher(ctx context.Context) {
	ticker := time.NewTicker(domain.BatchFlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.flushNow()
		case <-e.flushReq:
			e.flushNow()
		}
	}
}

// flushNow emits jobs:batch-updated (deltas) + queue:summary (always complete). Concurrent
// calls collapse: the dirty flag is cleared under the lock while the payload is built, so each
// snapshot change reaches the wire exactly once.
func (e *Engine) flushNow() {
	e.syncProgress()

	e.mu.Lock()
	summary := e.summaryLocked()
	var deltas []domain.JobDTO
	for _, job := range e.jobs {
		dto := e.dtoLocked(job)
		if old, ok := e.lastSent[job.ID]; ok && sameSnapshot(old, dto) {
			continue
		}
		e.lastSent[job.ID] = dto
		deltas = append(deltas, dto)
	}
	e.dirty = false
	batchID := ""
	if len(deltas) > 0 {
		batchID = deltas[len(deltas)-1].BatchID
	}
	e.mu.Unlock()

	payload := domain.BatchProgressDTO{
		BatchID:     batchID,
		GeneratedAt: e.nowTime(),
		Jobs:        deltas,
		Totals:      summary,
	}
	e.emit(domain.EventJobsBatchUpdated, payload)
	e.emit(domain.EventQueueSummary, summary)
}

// sameSnapshot compares the wire-visible fields that a delta consumer cares about.
func sameSnapshot(a, b domain.JobDTO) bool {
	return a.State == b.State &&
		a.UserState == b.UserState &&
		a.Progress == b.Progress &&
		a.ErrorMessage == b.ErrorMessage &&
		a.OutputPath == b.OutputPath &&
		a.EtaText == b.EtaText &&
		a.Cancelable == b.Cancelable &&
		len(a.OutputPaths) == len(b.OutputPaths) &&
		a.StartTime.Equal(b.StartTime)
}
