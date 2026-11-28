// Package engine is the domain.ServiceAPI implementation: the bounded conversion pool, the job
// lifecycle state machine, path-safe PrepareConversion, timestamp cloning, post-conversion
// actions, cancellation and the 80 ms batched progress emitter.
//
// Queue model (docs/01 §5.5): N = Settings.MaximumNumberOfSimultaneousConversions, N<=0 →
// max(1, NumCPU/2) (ConversionService.cs:35-42); slots are reused by completion, not by polling;
// while ANY running job carries FlagCdDriveExtraction no other job starts (flag OR-aggregation,
// NOT a kernel mutex). The legacy "registered after the prepare loop finished = silently never
// converted" defect is structurally fixed: every job is prepared inside EnqueueBatch, so a batch
// arriving mid-drain is Ready and picked up by the live pool (docs/00 §6 flow).
//
// Termination semantics (docs/01 §5.5 item 4): OnTerminated fires once per drain with ONLY the
// AllConversionsSucceed boolean (the frozen domain payload — the legacy event carries no output
// path list either). This package additionally exposes its OWN richer payload type
// JobsCompletedEvent (paths, counts) through OnCompleted and CollectedOutputPaths so Worker C
// can wire clipboard/auto-exit/notifications without editing internal/domain (PROGRESS.md open
// issue 2 stays contained at the App boundary).
package engine
