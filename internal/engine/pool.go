package engine

import (
	"context"

	"github.com/apkgap/gconverter/internal/domain"
)

// pump is the ConvertFiles polling loop (docs/01 §5.5) re-expressed as an event-driven scheduler:
//
//  1. aggregate the CD flags over ALL running jobs (OR-aggregation, not a mutex),
//  2. start as many Ready jobs as free slots allow (slot reuse by completion via doneSlot —
//     legacy polled Thread.IsAlive every 50 ms, ConversionService.cs:104-114+136),
//  3. when nothing is Ready and nothing runs, the drain is complete: clipboard, summary,
//     jobs:completed, then park until the next EnqueueBatch wakes it (the legacy
//     "registered after prepare = never started" defect cannot exist here because EnqueueBatch
//     prepares immediately and wakePump() re-arms the loop, docs/00 §6).
//
// The legacy spin-wait `Thread.Sleep(20)` after starting a job (to avoid double-starting it) is
// inherent here: state is flipped to InProgress synchronously under e.mu before the goroutine
// starts, and slot bookkeeping is engine-local.
func (e *Engine) pump(ctx context.Context) {
	for {
		e.mu.Lock()
		aggregate := e.aggregateFlagsLocked()
		ready := e.nextStartableLocked(aggregate)
		running := e.runningLocked()

		if len(ready) == 0 && running == 0 {
			e.maybeRestoreGCLocked() // B2: queue emptied — revert the boost
			e.mu.Unlock()
			e.finishDrain()
			select {
			case <-ctx.Done():
				return
			case <-e.pumpWake:
			case <-e.doneSlot:
			}
			continue
		}

		if len(ready) == 0 || e.slotsUsedLocked() >= e.poolSize {
			e.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-e.doneSlot:
			case <-e.pumpWake:
			}
			continue
		}

		// Legacy parity (ConversionService.cs:104-132): pick the FIRST startable job in a free
		// slot, then `break` to RECOMPUTE the aggregated flags — a CD-extraction job that just
		// started must gate the rest of the Ready list on this very iteration. Batch-starting
		// several jobs before their flags exist would bypass the gate.
		job := ready[0]
		if e.terminated {
			e.mu.Unlock()
			e.resetDrain()
			e.mu.Lock()
			again := e.nextStartableLocked(e.aggregateFlagsLocked())
			if len(again) == 0 {
				continue
			}
			ready = again
			job = again[0]
		}

		// B1 batch fan: when the head job's converter declares itself batchable, group it with
		// same-key ready jobs and run the group as ONE slot (shared backend process per chunk).
		// Image jobs carry no state flags, so the CD-gate recompute parity is untouched.
		if !e.opts.BatchFanDisabled {
			if group := e.pickBatchLocked(job, ready); len(group) >= 2 {
				id := e.startBatchGroupLocked(group)
				e.mu.Unlock()
				go e.runBatchGroup(id, group)
				continue
			}
		}

		job.State = domain.StateInProgress
		job.StartTime = e.nowTime() // replaces the legacy Thread.Sleep(20) double-start guard
		e.mu.Unlock()

		go e.runJob(job)
	}
}

// aggregateFlagsLocked ORs StateFlags over InProgress jobs (ConversionService.cs:79-83).
func (e *Engine) aggregateFlagsLocked() domain.ConversionFlags {
	var flags domain.ConversionFlags
	for _, job := range e.jobs {
		if job.State == domain.StateInProgress {
			flags |= job.StateFlags
		}
	}
	return flags
}

// nextStartableLocked lists Ready jobs allowed to start under the aggregated flags, in
// registration order. Job.CanStart is the CD gate rule (docs/00 §2.8).
func (e *Engine) nextStartableLocked(aggregate domain.ConversionFlags) []*domain.Job {
	var out []*domain.Job
	for _, job := range e.jobs {
		if job.State != domain.StateReady {
			continue
		}
		if !job.CanStart(aggregate) {
			continue
		}
		// A job whose slots were never assigned can NEVER start (legacy Unknown-stall defect is
		// impossible because EnqueueBatch prepares eagerly — belt & braces kept for external
		// job injection, docs/01 §5.5).
		if !job.SlotsAssigned {
			continue
		}
		out = append(out, job)
	}
	return out
}

func (e *Engine) runningLocked() int {
	n := 0
	for _, job := range e.jobs {
		if job.State == domain.StateInProgress {
			n++
		}
	}
	return n
}

// finishDrain runs the end-of-queue sequence once per drain (idempotence guarded by
// e.terminated): clipboard handoff of the started-path collection (legacy spawns a dedicated
// STA thread — the clipboard package locks its own OS thread) and the two terminal events.
func (e *Engine) finishDrain() {
	e.mu.Lock()
	if e.terminated {
		e.mu.Unlock()
		return
	}
	if !e.sawWork {
		// Idle-start gate (see Engine.sawWork): a Start() with an empty queue — GUI launch with a
		// conversion intent whose files still arrive through the coalescer — must NOT announce a
		// drain. Legacy never ran the conversion thread, hence never fired Terminated, until work
		// existed (docs/01 §5.5, ConversionService.ConvertFiles entry condition).
		e.mu.Unlock()
		return
	}
	e.terminated = true
	sum := e.summaryLocked()
	started := append([]string(nil), e.startedPaths...)
	succeeded := append([]string(nil), e.succeededPaths...)
	collected := append([]string(nil), e.collectedPaths...)
	copyToClipboard := false
	if s := e.opts.Settings(); s != nil {
		copyToClipboard = s.CopyFilesInClipboardAfterConversion
	}
	termCB := append([]func(domain.ConversionJobsTerminated){}, e.termCB...)
	completedCB := append([]func(JobsCompletedEvent){}, e.completedCB...)
	e.mu.Unlock()

	if copyToClipboard && e.opts.Clipboard != nil && len(started) > 0 {
		// Legacy: fire-and-forget STA thread; failure is logged, never fatal
		// ("Can't copy files to the clipboard.", ConversionService.cs:185-199).
		go func() {
			if err := e.opts.Clipboard.WriteFileDropList(started); err != nil {
				if e.opts.Logger != nil {
					e.opts.Logger.Log("Can't copy files to the clipboard. (%v)", err)
				}
			}
		}()
	}

	e.emit(domain.EventQueueSummary, e.Summary())
	term := domain.ConversionJobsTerminated{AllConversionsSucceed: sum.AllSucceed}
	e.emit(domain.EventJobsCompleted, term)
	for _, cb := range termCB {
		cb(term)
	}
	event := JobsCompletedEvent{
		ConversionJobsTerminated: domain.ConversionJobsTerminated{AllConversionsSucceed: sum.AllSucceed},
		StartedPaths:             started,
		SucceededPaths:           succeeded,
		DoneCount:                sum.Done,
		FailedCount:              sum.Failed,
		TotalCount:               sum.Total,
	}
	for _, cb := range completedCB {
		cb(event)
	}
	_ = collected
	e.logf("Conversion jobs terminated: allSucceed=%v done=%d failed=%d", sum.AllSucceed, sum.Done, sum.Failed)
}

// resetDrain is called by the pump when new work arrives after a drain so the next
// finishDrain can fire again (once-per-drain semantics, docs/00 §5.3 jobs:completed).
func (e *Engine) resetDrain() {
	e.mu.Lock()
	e.terminated = false
	e.sawWork = true // resetDrain only runs when the pump has startable work in hand
	e.startedPaths = nil
	e.startedSeen = map[string]bool{}
	e.succeededPaths = nil
	e.collectedPaths = nil
	e.mu.Unlock()
}

func (e *Engine) emit(event string, payload any) {
	if e.opts.Emitter != nil {
		e.opts.Emitter.Emit(event, payload)
	}
}
