package engine

// B2 — GC tuning for large batches.
//
// A 550-file queue is a burst of short-lived frame buffers (decode + geometry + DTO clones);
// with the default GCPercent=100 the runtime spends measurable CPU recycling them just to keep
// the heap target small. While GCBoostThreshold non-terminal jobs are queued we raise the
// percentage (debug.SetGCPercent(GCBoostPercent)); the boost is reverted when the queue drains
// (pump completion branch), so an idle GUI never sits on a bloated heap. The process exits
// anyway after a CLI conversion run — the boost only lives inside the drain window.
//
// Options.GCBoostDisabled turns it off (tests); GCBoosted exposes the live state.

import (
	"runtime/debug"

	"github.com/apkgap/gconverter/internal/domain"
)

const (
	gcBoostThreshold = 100
	gcBoostPercent   = 400
	gcDefaultPercent = 100 // Go's documented default (debug.SetGCPercent(100))
)

// maybeBoostGCLocked raises the GC headroom for a large active queue. Called under e.mu from
// EnqueueBatch (the only place queue depth jumps in one step).
func (e *Engine) maybeBoostGCLocked() {
	if e.opts.GCBoostDisabled || e.gcRaised {
		return
	}
	n := 0
	for _, j := range e.jobs {
		// Pending = still to be worked: Unknown (registered, prepare pending), Ready or
		// InProgress. Note domain's Terminal() treats Unknown as terminal (legacy
		// allJobAreFinished semantics, docs/01 §5.5) — that is NOT the right predicate here.
		if j.State == domain.StateReady || j.State == domain.StateInProgress ||
			j.State == domain.StateUnknown {
			n++
		}
	}
	if n < gcBoostThreshold {
		return
	}
	debug.SetGCPercent(gcBoostPercent)
	e.gcRaised = true
	e.logf("GC boost: SetGCPercent(%d) for %d active jobs.", gcBoostPercent, n)
}

// maybeRestoreGCLocked reverts the boost (queue drained). Safe to call repeatedly.
func (e *Engine) maybeRestoreGCLocked() {
	if !e.gcRaised {
		return
	}
	e.gcRaised = false
	debug.SetGCPercent(gcDefaultPercent)
	e.logf("GC boost reverted: SetGCPercent(%d).", gcDefaultPercent)
}

// GCBoosted reports whether the boost is currently applied (test seam).
func (e *Engine) GCBoosted() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.gcRaised
}
