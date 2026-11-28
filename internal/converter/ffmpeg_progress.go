package converter

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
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
