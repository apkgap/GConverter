package converter

// B1 — batch-fan for ffmpeg image presets (WebP/AVIF).
//
// The pure-Go pipeline stages every still image to a unique intermediate PNG; the only
// process-bound work left is the ffmpeg encode (docs/00 §7.2/§7.3). Instead of one ffmpeg
// spawn per file (startup ≈ hundreds of ms each, QA G4 §7), a converter that implements
// BatchConverter lets the ENGINE group N≥2 queued jobs sharing the same preset signature and
// run them as ONE ffmpeg process per chunk: `-i t0 {enc} o0 -i t1 {enc} o1 ...` with explicit
// `-map i:v` per output. Chunks stay ≤25 files AND ≤7000 argument characters (the CreateProcess
// 8191 limit the legacy documented at 8000, AGENTS.md § FileConverter gotchas).
//
// The interface lives HERE (internal/converter), NOT in the frozen internal/domain — a
// converter that does not implement it behaves exactly as before (docs/00 §4 unchanged).

import (
	"context"
	"fmt"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// Batch limits — the engine caps group size at MaxBatchFiles and the chunker additionally
// splits whenever the rendered argument line would exceed MaxBatchArgChars.
const (
	MaxBatchFiles   = 25
	MaxBatchArgChars = 7000
)

// BatchItem is one queued job participating in a shared-process batch. The engine builds the
// items from fully prepared (Ready, single-slot) jobs; InputPath honours the _TEMP rename and
// OutputPath is the reserved unique slot (the converter must not assume a template shape).
type BatchItem struct {
	Job        *domain.Job
	InputPath  string
	OutputPath string
}

// BatchConverter is the optional "I can share one backend process across jobs" declaration.
// The engine only groups jobs when BOTH hold:
//
//   - job.Converter implements BatchConverter, and
//   - BatchKey(job) is non-empty (per-job opt-out: multi-slot jobs, unsupported formats).
//
// Jobs batch together iff their BatchKey strings are equal.
type BatchConverter interface {
	domain.Converter

	// BatchKey returns the grouping signature for this job ("" = never batch).
	BatchKey(job *domain.Job) string

	// ConvertBatch runs every item to terminal result, calling onDone exactly once per item
	// with nil (output exists and decodes) or the FINAL error (the batch path already fell
	// back per-file internally where it could). If the context is canceled mid-batch the
	// shared process is killed and every still-running item receives ErrJobCanceled —
	// completed items keep their outputs. onDone must not be called after return.
	ConvertBatch(ctx context.Context, items []BatchItem, onDone func(item BatchItem, err error)) error
}

// batchPair is one staged input→output slot inside a chunk command.
type batchPair struct {
	In  string // staged intermediate PNG (quoted into the argv string like the single path)
	Out string
}

// renderBatchPairSegment renders the per-file segment of the shared command:
//
//	-i "<in>" -map <i>:v <encoderArgs> "<out>"
//
// Identical shape to the single-file command (baseArgs + -i + encoder args + output,
// native.go encodeViaFFmpegStill), with the explicit input index because multiple inputs
// would otherwise let ffmpeg auto-pick the "best" stream ACROSS outputs (wrong mapping).
func renderBatchPairSegment(index int, p batchPair, encoderArgs string) string {
	return fmt.Sprintf(` -i "%s" -map %d:v %s "%s"`, p.In, index, encoderArgs, p.Out)
}

// BuildBatchStillArgs renders the full argument line for one chunk (golden-test surface).
func BuildBatchStillArgs(pairs []batchPair, encoderArgs string) string {
	var b strings.Builder
	b.WriteString(baseArgs)
	for i, p := range pairs {
		b.WriteString(renderBatchPairSegment(i, p, encoderArgs))
	}
	return b.String()
}

// ChunkBatchPairs splits staged pairs into chunks of ≤maxFiles entries whose rendered
// argument lines stay under maxChars (a single oversized pair still forms its own chunk —
// the single-file path then handles it naturally via the engine fallback).
func ChunkBatchPairs(pairs []batchPair, encoderArgs string, maxFiles, maxChars int) [][]batchPair {
	if maxFiles <= 0 {
		maxFiles = MaxBatchFiles
	}
	if maxChars <= 0 {
		maxChars = MaxBatchArgChars
	}
	var chunks [][]batchPair
	var cur []batchPair
	curLen := len(baseArgs)
	for _, p := range pairs {
		seg := renderBatchPairSegment(len(cur), p, encoderArgs)
		if len(cur) > 0 && (len(cur) >= maxFiles || curLen+len(seg) > maxChars) {
			chunks = append(chunks, cur)
			cur = nil
			curLen = len(baseArgs)
			seg = renderBatchPairSegment(0, p, encoderArgs)
		}
		cur = append(cur, p)
		curLen += len(seg)
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}
