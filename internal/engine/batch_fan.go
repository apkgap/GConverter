package engine

// B1 — engine-side batch fan.
//
// The pump already mirrors the legacy scheduler (docs/01 §5.5), so grouping lives here:
// when the head of the startable list is served by a converter that declares itself batchable
// (converter.BatchConverter with a non-empty BatchKey), the pump pulls up to BatchMaxFiles
// ready jobs with the SAME key into one group and runs it as ONE slot (one shared backend
// process per chunk inside the converter). Jobs that never batch keep the exact single-file
// path, so every existing gate/semantic (timestamps, cleanup, cancel texts) is unchanged.
//
// Slot accounting: a live group occupies ONE pool slot regardless of member count — the
// setting's semantics ("simultaneous conversions") map to simultaneous conversion PROCESSES,
// which is precisely what the spawn-bound benchmark improves (docs/PERF_AB_REPORT.md).
//
// Cancel contract (group): cancelling any member kills the shared process; members whose
// outputs already completed keep their success, the rest land on the legacy
// Failed("Canceled.") + existing partial-output cleanup path.

import (
	"context"
	"errors"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

// errBatchNotReported guards against a buggy BatchConverter that forgets to report an item:
// the job fails loudly instead of being silently treated as done.
var errBatchNotReported = errors.New("batch converter did not report an outcome for this job")

// pickBatchLocked collects the group for the head job from the ready list (registration
// order). Returns nil when batching is off, the head is not batchable, or no sibling shares
// its key. Group size is BALANCED across the free slots (ready / freeSlots, capped at
// BatchMaxFiles): greedy full-size groups would starve idle lanes — measured at pool=2 a
// single 24-file group left the second slot empty and lost 20% vs the classic path.
func (e *Engine) pickBatchLocked(head *domain.Job, ready []*domain.Job) []*domain.Job {
	if e.opts.BatchFanDisabled || e.opts.BatchMaxFiles == 1 || len(ready) < 2 {
		return nil
	}
	limit := e.opts.BatchMaxFiles
	if limit <= 0 {
		limit = converter.MaxBatchFiles
	}
	if free := e.poolSize - e.slotsUsedLocked(); free > 1 {
		if balanced := (len(ready) + free - 1) / free; balanced < limit {
			limit = balanced
		}
	}
	if limit < 2 {
		return nil // one job per free lane beats batching: single path spawns no shared process
	}
	bc, ok := head.Converter.(converter.BatchConverter)
	if !ok {
		return nil
	}
	key := bc.BatchKey(head)
	if key == "" {
		return nil
	}
	group := []*domain.Job{head}
	for _, j := range ready {
		if j == head {
			continue
		}
		if len(group) >= limit {
			break
		}
		jbc, jok := j.Converter.(converter.BatchConverter)
		if !jok {
			continue
		}
		if jbc.BatchKey(j) != key {
			continue
		}
		group = append(group, j)
	}
	if len(group) < 2 {
		return nil // N>=2 jobs or not worth touching the single path at all
	}
	return group
}

// slotsUsedLocked counts pool usage: every standalone InProgress job takes one slot; all
// members of one live group together take one.
func (e *Engine) slotsUsedLocked() int {
	slots := 0
	seen := map[int64]bool{}
	for _, job := range e.jobs {
		if job.State != domain.StateInProgress {
			continue
		}
		if id, ok := e.batchOf[job.ID]; ok {
			if !seen[id] {
				seen[id] = true
				slots++
			}
			continue
		}
		slots++
	}
	return slots
}

// startBatchGroupLocked reserves the group (state flips + bookkeeping) under the engine lock;
// the caller launches the goroutine after unlocking.
func (e *Engine) startBatchGroupLocked(group []*domain.Job) int64 {
	id := e.nextBatchID
	e.nextBatchID++
	for _, j := range group {
		j.State = domain.StateInProgress
		j.StartTime = e.nowTime()
		e.batchOf[j.ID] = id
	}
	return id
}

// runBatchGroup is ExecuteConversionJob for a whole group.
func (e *Engine) runBatchGroup(id int64, group []*domain.Job) {
	defer func() {
		select {
		case e.doneSlot <- struct{}{}:
		default:
		}
	}()

	e.mu.Lock()
	leader, ok := group[0].Converter.(converter.BatchConverter)
	if !ok {
		// Defensive: the key came from this instance at pick time; if it vanished, degrade
		// every member to the plain single-file path (each with its own slot).
		for _, j := range group {
			delete(e.batchOf, j.ID)
		}
		e.mu.Unlock()
		for _, j := range group {
			go e.runJob(j)
		}
		return
	}
	ctx, cancel := context.WithCancel(e.baseCtx)
	items := make([]converter.BatchItem, 0, len(group))
	results := make([]error, len(group))
	pos := make(map[string]int, len(group))
	for i, j := range group {
		results[i] = errBatchNotReported
		e.recordStartedSlotsLocked(j)
		e.cancelFn[j.ID] = cancel
		pos[j.ID] = i
		items = append(items, converter.BatchItem{Job: j, InputPath: j.InputPath,
			OutputPath: j.OutputPaths[0]})
	}
	e.mu.Unlock()

	func() {
		defer func() {
			if rec := recover(); rec != nil {
				pe := errAsPanic(rec)
				e.mu.Lock()
				for i := range results {
					results[i] = pe
				}
				e.mu.Unlock()
			}
		}()
		_ = leader.ConvertBatch(ctx, items, func(it converter.BatchItem, err error) {
			e.mu.Lock()
			if i, known := pos[it.Job.ID]; known {
				results[i] = err
			}
			e.mu.Unlock()
		})
	}()
	cancel()

	e.mu.Lock()
	for _, j := range group {
		delete(e.cancelFn, j.ID)
		delete(e.batchOf, j.ID)
	}
	e.mu.Unlock()

	for i, j := range group {
		e.finalizeConvertedJob(j, results[i])
	}
	e.flushNow()
	e.wakePump()
}
