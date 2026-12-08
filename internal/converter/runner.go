package converter

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// maxLineBytes is the per-line scanner cap mandated by docs/00 §11 ("1 MB cap per line to survive
// ffmpeg banner noise"). A line longer than the cap is delivered truncated instead of failing the
// whole stream.
const maxLineBytes = 1 << 20

// LineSink consumes one output line from a child process. stream is "stdout" or "stderr".
// The runner drains both pipes on dedicated goroutines (docs/00 §11: ffmpeg's -progress pipe:1
// writes to stdout while the legacy parser reads stderr; stdout is scanned for out_time_us /
// out_time_ms ONLY as a fallback when stderr never produced a Duration line).
type LineSink func(stream, line string)

// RunHidden spawns exe with args as a fully hidden child (CREATE_NO_WINDOW + HideWindow on
// Windows — AGENTS.md §3.2 rule 1: converting 500 images must never flash 500 console windows),
// attaches it to a kill-on-close Job Object on Windows (docs/00 §11: no orphaned encoder may
// survive app exit), streams both pipes into sink, and returns when the child exits.
//
// Cancellation contract (docs/01 §5.5 / worker brief): when ctx is canceled the child is killed
// IMMEDIATELY (exec.CommandContext default + the explicit kill below; the Job Object closes on
// return so any grandchild dies with it). The returned error is ErrProcessKilled when the process
// was killed due to ctx cancellation, so callers can distinguish cancel from genuine failure.
//
// Paths never pass through a shell (docs/00 §11): args are an argv vector built by Argv.
func RunHidden(ctx context.Context, exe string, args []string, sink LineSink) error {
	return runHiddenInDir(ctx, exe, args, "", sink)
}

func runHiddenInDir(ctx context.Context, exe string, args []string, dir string, sink LineSink) error {
	if sink == nil {
		sink = func(string, string) {}
	}

	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = hiddenSysProcAttr()
	// Belt and braces against the .NET quirk the legacy app inherited from cmd.exe semantics:
	// never let the child inherit our stdio either.
	cmd.Stdin = nil

	stdoutR, stdoutW := io.Pipe()
	stderrR, stderrW := io.Pipe()
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	if err := cmd.Start(); err != nil {
		_ = stdoutW.Close()
		_ = stderrW.Close()
		return err
	}

	// Windows Job Object (ASSIGN_LIMIT_KILL_ON_JOB_CLOSE): created around the started child;
	// closing the handle in the deferred teardown terminates the whole tree. On other platforms
	// this is a no-op seam.
	jobHandle := assignToKillOnCloseJob(cmd.Process)

	canceled := func() bool {
		select {
		case <-ctx.Done():
			return true
		default:
			return false
		}
	}

	// exec.CommandContext kills on ctx cancel, but ONLY after Wait returns for the pipes we hold
	// open via io.Pipe; kill explicitly now so the line readers see EOF at once.
	stopWatch := make(chan struct{})
	var killOnce sync.Once
	go func() {
		select {
		case <-ctx.Done():
			killOnce.Do(func() { _ = cmd.Process.Kill() })
		case <-stopWatch:
		}
	}()

	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); scanLines(stdoutR, "stdout", sink) }()
	go func() { defer readers.Done(); scanLines(stderrR, "stderr", sink) }()

	waitErr := cmd.Wait()
	close(stopWatch)
	_ = stdoutW.Close()
	_ = stderrW.Close()
	readers.Wait()
	closeJobHandle(jobHandle)

	if canceled() {
		return ErrProcessKilled
	}
	if waitErr != nil {
		// Legacy parity (docs/01 §3.3): the job NEVER inspects the exit code — failures are
		// decided by the stderr line parser (failure sniffing) and by output-file existence.
		// The runner therefore reports the exit error, but classifies it as *ExitStatus so the
		// caller can apply exactly that rule instead of guessing from the message text.
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			return &ExitStatus{Code: ee.ExitCode()}
		}
		return waitErr
	}
	return nil
}

// ExitStatus marks "the child ran and exited with Code". Per the legacy contract a non-zero code
// alone is NOT a conversion failure; the caller pairs it with sniffed stderr errors and the
// produced files (docs/01 §3.3, §3.4).
type ExitStatus struct {
	Code int
}

func (e *ExitStatus) Error() string { return "child exited with status " + itoa(e.Code) }

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// scanLines delivers a stream line by line with the 1 MB cap (docs/00 §11). On over-long lines
// bufio.Scanner would abort the stream; we raise the token limit to the cap and, if a single
// logical line still exceeds it, deliver the truncated head and continue, so banner noise can
// never deadlock the pipe.
func scanLines(r io.Reader, stream string, sink LineSink) {
	br := bufio.NewReader(r)
	buf := make([]byte, 0, 64*1024)
	for {
		line, err := readCappedLine(br, &buf)
		if len(line) > 0 {
			sink(stream, line)
		}
		if err != nil {
			return
		}
	}
}

// readCappedLine reads until '\n' (stripped; trailing '\r' stripped too — ffmpeg emits CRLF on
// Windows pipes) and never returns more than maxLineBytes.
func readCappedLine(br *bufio.Reader, scratch *[]byte) (string, error) {
	(*scratch) = (*scratch)[:0]
	for {
		chunk, isPrefix, err := br.ReadLine()
		(*scratch) = append(*scratch, chunk...)
		if len(*scratch) >= maxLineBytes {
			// Drop the remainder of this logical line up to the newline, keep the stream alive.
			if isPrefix {
				for {
					more, morePrefix, e2 := br.ReadLine()
					if e2 != nil {
						return trimCR(*scratch), e2
					}
					_ = more
					if !morePrefix {
						break
					}
				}
			}
			return trimCR((*scratch)[:maxLineBytes]), nil
		}
		if err != nil {
			return trimCR(*scratch), err
		}
		if !isPrefix {
			return trimCR(*scratch), nil
		}
	}
}

func trimCR(b []byte) string {
	s := string(b)
	return strings.TrimRight(s, "\r")
}
