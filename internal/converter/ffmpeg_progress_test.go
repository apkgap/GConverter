package converter

import (
	"math"
	"strings"
	"testing"
)

const durationLine = `  Duration: 00:03:27.08, start: 0.000000, bitrate: 192 kb/s`

func TestDurationRegexAndProgressMath(t *testing.T) {
	p := &ffmpegOutputParser{inputPath: `C:\in\a.wav`, outputPath: `C:\out\a.mp3`}
	p.parseStderrLine(durationLine)
	// 3m27.08s = 207.08s → ticks = 2070800000 (100ns units).
	if want := int64(2070800000); p.fileDurationTicks != want {
		t.Fatalf("ticks = %d, want %d", p.fileDurationTicks, want)
	}
	// Progress line at 00:01:03.54 → 63.54/207.08.
	p.parseStderrLine(`size=    1024KiB time=00:01:03.54 bitrate= 128.2kbits/s speed=1.2x`)
	want := 63.54 / 207.08
	if math.Abs(p.progress-want) > 1e-6 {
		t.Errorf("progress = %v want %v", p.progress, want)
	}
}

func TestDurationLineWithoutBitrateDoesNotInitialize(t *testing.T) {
	// docs/01 §3.4 item 1 + §6 item 9: the regex REQUIRES ",...bitrate: N kb/s".
	p := &ffmpegOutputParser{}
	p.parseStderrLine(`  Duration: 00:03:27.08, start: 0.000000`)
	if p.fileDurationTicks != 0 {
		t.Error("Duration line without bitrate must NOT initialize progress")
	}
	// Progress lines are ignored while duration is unknown (fileDuration.Ticks > 0 gate).
	p.parseStderrLine(`size=1 time=00:01:00.00 bitrate=128.0kbits/s`)
	if p.progress != 0 {
		t.Error("progress before duration init must stay 0")
	}
}

func TestProgressRegexUnescapedDotQuirk(t *testing.T) {
	// The legacy seconds/centiseconds separator is an UNESCAPED '.' (matches any char).
	// Reproduced literally (docs/01 §3.4): a ';' in that position still matches.
	p := &ffmpegOutputParser{}
	p.parseStderrLine(durationLine)
	p.parseStderrLine(`size=1 time=00:00:10;11 bitrate=128.0kbits/s`)
	if math.Abs(p.progress-10.11/207.08) > 1e-6 {
		t.Errorf("wildcard-dot quirk not reproduced: %v", p.progress)
	}
}

func TestFailureSniffingStripsFileNames(t *testing.T) {
	// GitHub issue #247: file names containing "Error" must not trip the sniffer.
	p := &ffmpegOutputParser{
		inputPath:  `D:\Error\Song - Exiting. and Error.wav`,
		outputPath: `D:\Error\out.mp3`,
	}
	p.parseStderrLine(`Input File: "D:\Error\Song - Exiting. and Error.wav"`)
	if p.failed {
		t.Error("file-name substrings must be stripped before sniffing")
	}
	p.parseStderrLine(`[out#0/mp3] Error opening output file D:\Error\out.mp3.`)
	if !p.failed || p.failureLine == "" {
		t.Fatal("generic Error line must flag failure with the RAW line")
	}
	if !strings.Contains(p.failureLine, "Error opening") {
		t.Errorf("failureLine = %q", p.failureLine)
	}
}

func TestFailureSniffingMarkers(t *testing.T) {
	for _, line := range []string{
		`Error while opening encoder.`,
		`Exiting with exit code -1. Exiting.`,
		`[ico @ 1234] Unsupported dimensions 500x320 (dimensions cannot exceed 256x256)`,
		`somefile: No such file or directory`,
	} {
		p := &ffmpegOutputParser{}
		p.parseStderrLine(line)
		if !p.failed {
			t.Errorf("marker missed: %q", line)
		}
	}
}

func TestTransportStreamExemption(t *testing.T) {
	// trac ticket 1622 exemption (docs/01 §3.4 item 3): starts with the decode-stream error
	// AND ends with the invalid-data text → allowed.
	p := &ffmpegOutputParser{}
	// Legacy StartsWith/EndsWith run on the FILE-STRIPPED line — the bare trac-1622 shape.
	p.parseStderrLine(`Error while decoding stream #0:1: Invalid data found when processing input`)
	if p.failed {
		t.Error("transport-stream exemption must NOT fail the job")
	}
	// Same line missing the tail half of the pair → fails.
	q := &ffmpegOutputParser{}
	q.parseStderrLine(`Error while decoding stream #0:1: some other text`)
	if !q.failed {
		t.Error("partial exemption pair must fail")
	}
	// A bracket-prefixed context line never satisfies StartsWith — legitimately fails.
	r := &ffmpegOutputParser{}
	r.parseStderrLine(`[mp2 @ 123] Error while decoding stream #0:1: Invalid data found when processing input`)
	if !r.failed {
		t.Error("prefixed variant must not be exempted")
	}
}

func TestStdoutFallbackOnlyWithoutStderrDuration(t *testing.T) {
	// docs/00 §11: stdout out_time_* lines drive progress ONLY when stderr produced no
	// Duration line.
	p := &ffmpegOutputParser{}
	p.setStdoutDuration(120) // caller-provided duration for the fallback mode
	p.parseStdoutLine("out_time_us=00:00:30.000000")
	if got := p.currentProgress(); math.Abs(got-0.25) > 1e-9 {
		t.Errorf("stdout fallback progress = %v want 0.25", got)
	}
	p.parseStderrLine(durationLine) // stderr duration arrives
	p.parseStdoutLine("out_time_us=00:01:00.000000")
	if got := p.currentProgress(); got != 0 { // stdout is now ignored; stderr ratio (0) wins
		t.Errorf("stdout must stop driving once stderr duration is known, got %v", got)
	}
}

func TestNAStdoutTimeIgnored(t *testing.T) {
	p := &ffmpegOutputParser{}
	p.setStdoutDuration(60)
	p.parseStdoutLine("out_time_ms=N/A")
	if p.currentProgress() != 0 {
		t.Error("N/A must not move progress")
	}
}
