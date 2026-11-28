package engine

// cancel.go — the cancellation surface (docs/01 §5.5): CancelJob/CancelAllRequests live in
// queue.go (they are ServiceAPI methods); this file holds the mechanics they share:
// context-based child kill + the engine-wide shutdown, so a killed ffmpeg never lingers and
// no partial outputs survive.

// notifyFlush asks the batcher for an immediate flush (used by the cancel paths, which mark
// terminal states outside the pump loop). The 1-slot channel collapses bursts; the batcher
// performs the actual emission, so cancel handlers never emit inline.
func (e *Engine) notifyFlush() {
	select {
	case e.flushReq <- struct{}{}:
	default:
	}
}
