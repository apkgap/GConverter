package engine

import (
	"os"
	"time"
)

// timestampSource is the UTC trio read from the (possibly _TEMP-renamed) input file —
// ChangeOutputFileTimestampToMatchOriginal (ConversionJob.cs:479-506, docs/01 §5.4 item 1):
// GetCreationTimeUtc / GetLastAccessTimeUtc / GetLastWriteTimeUtc.
type timestampSource struct {
	created  time.Time
	accessed time.Time
	modified time.Time
}

// cloneTimestamps copies the input's UTC timestamps onto every output file, per-file
// try/catch with the legacy log line ("Can't change timestamp from file '{path}')." +
// "An exception as been thrown: {exception}." — the legacy typo "as been" is verbatim, so it
// matches diagnostics samples). The OS-specific half performs the actual SetFileTime/chtimes.
func cloneTimestamps(inputPath string, outputs []string, logf func(format string, args ...any)) {
	src, err := readTimestamps(inputPath)
	if err != nil {
		logf("Can't change timestamp from file '%s'", inputPath)
		logf("An exception as been thrown: %v.", err)
		return
	}
	for _, out := range outputs {
		if out == "" {
			continue
		}
		if _, serr := os.Stat(out); serr != nil {
			continue
		}
		if werr := writeTimestamps(out, src); werr != nil {
			logf("Can't change timestamp from file '%s'", out)
			logf("An exception as been thrown: %v.", werr)
		} else {
			logf("  output file '%s' timestamp changed", out)
		}
	}
}
