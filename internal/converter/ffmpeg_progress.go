package converter

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// durationRegex and progressRegex are TRANSCRIBED VERBATIM from
// ConversionJob_FFMPEG.cs:17-18 (docs/01 §3.4). Do not "fix" them:
//   - the Duration regex REQUIRES the trailing ",...bitrate: N kb/s" tail; a Duration line without
//     a bitrate part never initializes the duration (legacy finding docs/01 §6 item 9 — kept).
//   - the progress regex contains an UNESCAPED '.' between the seconds and centiseconds groups
//     (matches any single character) — reproduced literally per docs/01 §3.4.
//   - C# Match.Groups.Count includes group 0, so the ">= 6" / ">= 7" guards in
//     ParseFFMPEGOutput (lines 497, 511) are satisfied by any successful match; Go's submatch
//     count is the same numbers minus the implicit 0, so the checks below compare 6→len(m)==6 and
//     7→len(m)==7 which is the identical acceptance set.
var (
	durationRegex = regexp.MustCompile(`Duration:\s*([0-9][0-9]):([0-9][0-9]):([0-9][0-9])\.([0-9][0-9]),.*bitrate:\s*([0-9]+) kb\/s`)
	progressRegex = regexp.MustCompile(`size=\s*([0-9]+).*time=([0-9][0-9]):([0-9][0-9]):([0-9][0-9]).([0-9][0-9])\s+bitrate=\s*([0-9]+.[0-9])`)
)

// ffmpegOutputParser is the per-run state machine of ParseFFMPEGOutput
// (ConversionJob_FFMPEG.cs:494-543). A single instance lives for one ffmpeg CONVERT invocation
// (not per pass — each pass re-initializes fileDuration from its own stderr exactly like the
// legacy instance field, docs/01 §3.4 note 2).
// Concurrency contract (data race fix R2): a single parser instance is fed by RunHidden's TWO
// scan goroutines — parseStderrLine runs on the stderr scanner (runner.go:86), parseStdoutLine
// and the currentProgress() read inside the same sink run on the stdout scanner (runner.go:85).
// The mutex serializes every access to the mutable state below; inputPath/outputPath are fixed
// at construction and need no lock.
type ffmpegOutputParser struct {
	mu sync.Mutex

	fileDurationTicks int64 // TimeSpan.Ticks semantics: 100 ns units
	inputPath         string
	outputPath        string

	// failureLine records the FIRST raw stderr line that satisfied the legacy failure sniffing
	// (the job fails with the RAW line, ConversionFailed(input), line 540 — not the stripped one).
	failureLine string
	failed      bool

	progress        float64 // stderr-driven ratio (legacy Progress field)
	progressSeenSec float64 // stdout out_time fallback, normalized to seconds
	haveStderrDur   bool
}

// parseStderrLine consumes one stderr line and updates duration/progress/failure state.
func (p *ffmpegOutputParser) parseStderrLine(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m := durationRegex.FindStringSubmatch(line); len(m) == 6 {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		s, _ := strconv.Atoi(m[3])
		cc, _ := strconv.Atoi(m[4])
		// new TimeSpan(0, HH, MM, SS, cc*10) — centiseconds → ms (docs/01 §3.4 item 1).
		// Group 5 (bitrate) is parsed but unused, exactly like the legacy `float bitrate`.
		p.fileDurationTicks = spanTicks(h, mi, s, cc*10)
		p.haveStderrDur = p.fileDurationTicks > 0
		return
	}

	if p.fileDurationTicks > 0 {
		if m := progressRegex.FindStringSubmatch(line); len(m) == 7 {
			h, _ := strconv.Atoi(m[2])
			mi, _ := strconv.Atoi(m[3])
			s, _ := strconv.Atoi(m[4])
			cc, _ := strconv.Atoi(m[5])
			converted := spanTicks(h, mi, s, cc*10)
			// Groups 1 (size) and 6 (bitrate) are parsed but unused — legacy parity.
			p.progress = float64(converted) / float64(p.fileDurationTicks)
			return
		}
	}

	// Failure sniffing (docs/01 §3.4 item 3): strip BOTH file names from the line first (GitHub
	// issue #247), then look for the four markers; exempt the allowed broken-first-frame
	// transport-stream pair (trac ticket 1622).
	stripped := strings.ReplaceAll(line, p.inputPath, "")
	stripped = strings.ReplaceAll(stripped, p.outputPath, "")

	if strings.Contains(stripped, "Exiting.") ||
		strings.Contains(stripped, "Error") ||
		strings.Contains(stripped, "Unsupported dimensions") ||
		strings.Contains(stripped, "No such file or directory") {
		if strings.HasPrefix(stripped, "Error while decoding stream") &&
			strings.HasSuffix(stripped, "Invalid data found when processing input") {
			// It is normal for a transport stream to start with a broken frame — allowed.
			return
		}
		if !p.failed {
			p.failed = true
			p.failureLine = line // the RAW line becomes the user-facing error message
		}
	}
}

// parseStdoutLine implements the docs/00 §11 fallback: ffmpeg's -progress pipe:1 emits
// out_time_us / out_time_ms key=value lines on stdout. They are used ONLY when stderr never
// produced a Duration line (docs/01 §6 item 9 improvement, explicitly ordered by the blueprint).
func (p *ffmpegOutputParser) parseStdoutLine(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.haveStderrDur {
		return
	}
	rest, ok := strings.CutPrefix(line, "out_time_us=")
	if !ok {
		rest, ok = strings.CutPrefix(line, "out_time_ms=")
		if !ok {
			return
		}
	}
	// Both keys print HH:MM:SS.microseconds (the legacy _ms key name is an ffmpeg quirk; the
	// VALUE is microseconds in both cases — irrelevant here since we only use the h:m:s part).
	h, mi, s, frac, ok := splitClock(rest)
	if !ok {
		return
	}
	converted := float64(h*3600+mi*60+s) + float64(frac)/1_000_000.0
	p.progressSeenSec = converted
}

// setStdoutDuration feeds the probe fallback used when estimating progress from stdout alone:
// callers that know the duration (probed via a separate short ffmpeg run) can enable
// stdout-driven progress by calling this first.
func (p *ffmpegOutputParser) setStdoutDuration(seconds float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if seconds > 0 {
		p.fileDurationTicks = int64(seconds * 10_000_000)
	}
}

// currentProgress returns the current normalized-ish progress. Clamping to [0,1] happens at the
// engine boundary (domain.Job.Progress contract, docs/00 §4); the parser itself keeps the legacy
// unclamped ratio.
func (p *ffmpegOutputParser) currentProgress() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.haveStderrDur && p.fileDurationTicks > 0 && p.progressSeenSec > 0 {
		return p.progressSeenSec / (float64(p.fileDurationTicks) / 10_000_000.0)
	}
	return p.progress
}

// failure returns the sniffed failure flag with the raw stderr line, under the parser lock (the
// two scan goroutines own the writes — see the struct comment).
func (p *ffmpegOutputParser) failure() (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failed, p.failureLine
}

// spanTicks converts h/m/s/ms into TimeSpan tick units (100 ns), matching
// new TimeSpan(0, h, m, s, ms).Ticks arithmetic of the legacy code.
func spanTicks(h, m, s, ms int) int64 {
	return ((int64(h)*3600+int64(m)*60+int64(s))*1000 + int64(ms)) * 10_000
}

// splitClock parses "HH:MM:SS.microseconds" (tolerant of trailing junk and N/A).
func splitClock(v string) (h, m, s, frac int, ok bool) {
	v = strings.TrimSpace(v)
	if v == "" || v == "N/A" {
		return 0, 0, 0, 0, false
	}
	main, fracStr, _ := strings.Cut(v, ".")
	parts := strings.Split(main, ":")
	if len(parts) != 3 {
		return 0, 0, 0, 0, false
	}
	for i, dst := range []*int{&h, &m, &s} {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return 0, 0, 0, 0, false
		}
		*dst = n
	}
	if fracStr != "" {
		fracStr = fracStr + "000000"
		n, err := strconv.Atoi(fracStr[:6])
		if err == nil {
			frac = n
		}
	}
	return h, m, s, frac, true
}

// ---- B3: batch-fan progress mapping -------------------------------------------------------
//
// A batch chunk offers NO usable realtime per-file signal to the classic stream parser:
// measured against the bundled ffmpeg 8.0.1 with the exact golden batch command (N inputs,
// N still-image outputs, explicit -map), the -progress pipe:1 blocks report frame=0 /
// total_size=0 / out_time=N/A for the WHOLE run (they track only output #0's counters, and
// a still-image encoder emits its single packet at flush), and the WEBP/AVIF muxers write
// every chunk output within a ~100 ms window right before the process exits. Parsing
// time=/size= against durationRegex — what the per-file video path (docs/01 §3.4) relies on
// — therefore carries nothing per-file here, and no flag would change that without altering
// the batch arguments (byte-parity of the OUTPUTS pipeline is a hard B1 gate).
//
// batchProgressMapper interpolates instead, for the shared value shown to EVERY unfinished
// item of the batch (N items, k chunk outputs verified, chunk of size c, done finalized):
//
//	ramp  φ_r = (done + gt·c) / total,  gt = Δt_chunk / (Δt_chunk + E),  E = max(c·τ, 0.35 s)
//	step  φ_s = (done + k + min(0.9, Δt_last / τ)) / total
//	value v   = max(prev, lo + max(φ_r, φ_s)·(hi − lo))
//
// done = items finalized in earlier chunks, total = staged items, lo = 0.10 (the staging
// floor ConvertBatch already reports), hi = 0.99. gt < 1 strictly and φ < 1 while anything
// is in flight, so an unfinished batch NEVER reads 100%: the final jump to exactly 1.0
// stays owned by the engine's terminal transition (onConversionSucceed). The hyperbolic gt
// is strictly increasing in time and the max-against-previous clamp makes every emitted
// value monotonic per item. τ (seconds per file) is an EMA learned from real chunk
// durations, seeded per output codec, so the glide adapts after the first chunk.
//
// k comes from the poller in native_batch.go observing chunk outputs (non-empty + size
// stable across two polls + batchOutputVerified — the SAME gate as the terminal check), so
// early flushes and multi-chunk runs lift the remaining items' floor as events happen.
//
// Ownership contract: the mapper is driven by ONE goroutine between startChunk and
// finishChunk (the chunk poller; the caller joins it before touching it again), so it needs
// no internal lock — the same discipline R2 established for ffmpegOutputParser, race-gate
// green.

const (
	// batchProgressFloor is where staged items sit while the shared process runs; it equals
	// the value ConvertBatch reports after staging (0.10) so the two stages join seamlessly.
	batchProgressFloor = 0.10
	// batchProgressCeil caps every in-flight value: strictly below 1 so nothing reads as
	// complete until the engine's verified terminal transition.
	batchProgressCeil = 0.99
	// batchProgressMinChunkSeconds floors the ramp expectation for a tiny chunk, so even a
	// sub-second chunk keeps visible 80 ms ticks instead of an instant plateau.
	batchProgressMinChunkSeconds = 0.35
)

// batchTauSeed is the per-file seconds estimate before the first chunk teaches the truth:
// libwebp stills encode in tens–hundreds of ms, libaom AVIF stills in seconds.
func batchTauSeed(avif bool) float64 {
	if avif {
		return 5.0
	}
	return 0.15
}

type batchProgressMapper struct {
	total  int
	lo, hi float64

	// learned pace
	tau     float64
	learned bool

	// current chunk (zeroed between chunks)
	chunk   int
	chunkGo time.Time
	k       int       // chunk outputs verified stable inside the current chunk
	lastEvt time.Time // last chunk start or completion event

	done int     // items finalized in previous chunks
	last float64 // last emitted value (monotonic clamp)
}

func newBatchProgressMapper(total int, tauSeed float64) *batchProgressMapper {
	if total < 1 {
		total = 1
	}
	if tauSeed <= 0 {
		tauSeed = batchTauSeed(false)
	}
	return &batchProgressMapper{total: total, lo: batchProgressFloor, hi: batchProgressCeil, tau: tauSeed}
}

// startChunk begins the in-process phase of one chunk of n items at time now.
func (m *batchProgressMapper) startChunk(n int, now time.Time) {
	m.chunk = n
	m.chunkGo = now
	m.lastEvt = now
	m.k = 0
}

// noteCompletion records one chunk output observed verified + size-stable during the run.
// Each event lifts the step floor by one item share (the in-flight creep f resets to 0,
// which is why 0.9 < 1 caps keep the transition non-decreasing).
func (m *batchProgressMapper) noteCompletion(now time.Time) {
	m.k++
	if iv := now.Sub(m.lastEvt).Seconds(); iv > 0 && m.k > 1 {
		m.emaTau(iv)
	}
	m.lastEvt = now
}

// value returns the current shared progress for every unfinished item: monotonic (never
// below a previously returned value) and strictly below 1 while any item is unfinished.
func (m *batchProgressMapper) value(now time.Time) float64 {
	phi := m.phi(now)
	v := m.lo + phi*(m.hi-m.lo)
	if v < m.last {
		v = m.last
	}
	m.last = v
	return v
}

// finishChunk finalizes n items of the current chunk (whatever their verdict — same
// accounting as the classic per-chunk delta), learns the per-file pace from the real chunk
// duration and returns the new floor. Because gt < 1 always held during the run, the
// chunk-end lift to (done+n)/total is strictly positive for every normal chunk.
func (m *batchProgressMapper) finishChunk(n int, now time.Time) float64 {
	if dur := now.Sub(m.chunkGo).Seconds(); n > 0 && dur > 0 {
		m.emaTau(dur / float64(n))
	}
	if n > m.chunk {
		n = m.chunk
	}
	m.done += n
	m.chunk = 0
	m.k = 0
	return m.value(now)
}

// phi composes the ramp and step models into a fraction of finished work in [0, 1).
func (m *batchProgressMapper) phi(now time.Time) float64 {
	if m.total <= 0 {
		return 0
	}
	ramp := float64(m.done)
	step := float64(m.done + m.k)
	if m.chunk > 0 {
		// Time glide over the whole chunk — never reaches chunk/total (gt < 1 strictly).
		et := now.Sub(m.chunkGo).Seconds()
		if et < 0 {
			et = 0
		}
		e := math.Max(float64(m.chunk)*m.tau, batchProgressMinChunkSeconds)
		gt := et / (et + e)
		ramp += gt * float64(m.chunk)
		// Per-file step floor: the in-flight file creeps to 90% of its slot, then the next
		// observed completion lifts the whole remaining floor by the leftover 10%.
		dt := now.Sub(m.lastEvt).Seconds()
		if dt < 0 {
			dt = 0
		}
		f := math.Min(0.9, dt/m.tau)
		if m.done+m.k < m.total {
			step += f
		}
	}
	phi := math.Max(ramp, step) / float64(m.total)
	if phi >= 1 {
		return 0.9999999 // an unfinished batch must never read 100%
	}
	if phi < 0 {
		return 0
	}
	return phi
}

// emaTau folds one observed per-file duration into the pace estimate (clamped to sane
// bounds so one pathological chunk cannot freeze the bar for the whole batch).
func (m *batchProgressMapper) emaTau(perFile float64) {
	if perFile < 0.05 {
		perFile = 0.05
	} else if perFile > 15 {
		perFile = 15
	}
	if !m.learned {
		m.tau = perFile
		m.learned = true
		return
	}
	m.tau += 0.5 * (perFile - m.tau)
}
