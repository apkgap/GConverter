package converter

// cda.go — ConversionJob_ExtractCDA port (docs/01 §4.5) — backend name "cda".
//
// The legacy job chains: CD-DA raw extraction to a temp WAV (WaveFormat 44100/16/2), then the
// FULL user preset re-applied to that wav through the same factory (rule 9 → ffmpeg for audio
// outputs; image/ico/gif/pdf presets cannot get here because the cda→video/image compatibility
// gate rejects them in PrepareConversion — the engine enforces that gate BEFORE any converter
// runs, so this job only ever chains audio targets).
//
// Capability contract (docs/00 §7.2): the Win32 side probes DRIVE_CDROM and reads the TOC via
// IOCTLs; machines without a CD drive fail the job with the exact legacy strings. The
// FlagCdDriveExtraction queue gate is the engine's (set via TemplateAPI.OnCD at prepare, cleared
// here when extraction completes — the flag-clear that releases the queue serialization,
// ConversionJob_ExtractCDA.cs:162).

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// Legacy PathHelpers regexes, verbatim (docs/01 §5.3), widened ONLY to accept forward-slash
// spellings that .NET's Path normalizes away on input (shell paths are backslash-native).
var (
	cdaDriveLetterRe = regexp.MustCompile(`([a-zA-Z]):[\\/]`)
	cdaTrackNumberRe = regexp.MustCompile(`(?i)[a-zA-Z]:[\\/]Track([0-9]+)\.cda`)
)

// CDADriveLetter extracts the drive letter from a path (GetPathDriveLetter); "" when absent.
func CDADriveLetter(path string) string {
	m := cdaDriveLetterRe.FindStringSubmatch(path)
	if m == nil {
		return ""
	}
	return m[1]
}

// CDATrackNumber parses the "TrackNN.cda" convention (GetCDATrackNumber).
func CDATrackNumber(path string) (int, error) {
	m := cdaTrackNumberRe.FindStringSubmatch(path)
	if m == nil {
		return 0, errors.New(ErrorFailToRetrieveTrackNumber)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, errors.New(ErrorFailToRetrieveTrackNumber)
	}
	return n, nil
}

type cdaConverter struct {
	reg *Registry

	mu       sync.Mutex
	drive    *cdDrive
	track    *TrackDescriptor
	trackNo  int
	intermed string
	subJob   *domain.Job
	subConv  domain.Converter
	opened   bool
}

func newCDAAudioConverter(reg *Registry) *cdaConverter {
	return &cdaConverter{reg: reg}
}

// Name is the stable backend id ("cda", docs/00 §4).
func (c *cdaConverter) Name() string { return "cda" }

// Prepare: CDA outputs one file (the compressed track). The legacy GetOutputFilesCount is the
// default 1; drive probing lives in Initialize (OnOutputPathsAssigned), reproduced there.
func (c *cdaConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if job.Preset == nil {
		return 0, domain.ErrNilPreset
	}
	return 1, nil
}

// OnOutputPathsAssigned is the legacy Initialize (lines 46-115): drive letter → CD presence →
// track number → open → TOC → track lookup → intermediate wav → chained sub-job. Every failure
// is a direct ConversionFailed (JobFailedError) with the legacy resource text.
func (c *cdaConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	letter := CDADriveLetter(job.InputPath)
	if letter == "" {
		return &JobFailedError{Message: ErrorFailToRetrieveInputPathDriveLetter}
	}
	if !cdDrivePresent(rune(letter[0])) {
		return &JobFailedError{Message: ErrorFailToRetrieveInputPathDriveLetter}
	}
	trackNo, err := CDATrackNumber(job.InputPath)
	if err != nil {
		return &JobFailedError{Message: ErrorFailToRetrieveTrackNumber}
	}
	if c.opened {
		return &JobFailedError{Message: ErrorFailToUseCDDriveOpen}
	}
	drive, err := openCDDrive(rune(letter[0]))
	if err != nil {
		return &JobFailedError{Message: FormatFailToReadCDDrive(letter)}
	}
	trk, terr := drive.toc.FindTrack(trackNo)
	if terr != nil {
		drive.close()
		return &JobFailedError{Message: FormatFailToReadCDDrive(letter)}
	}

	inter := c.reg.uniquePath(joinTemp(trimPathToName(job.OutputPath()) + ".wav"))

	// Sub-job: the FULL user preset applied to the real wav (factory rules 5-9 re-entry,
	// §4.5 item 7). Chained with the outer's explicit single output slot.
	subPreset := cdaSubPreset(job.Preset)
	subJob, subConv, err := c.reg.prepareInnerWithPaths(ctx, subPreset, job.ID+"/cdasub", inter,
		[]string{job.OutputPath()})
	if err != nil {
		drive.close()
		return err
	}

	c.mu.Lock()
	c.drive, c.track, c.trackNo = drive, trk, trackNo
	c.intermed = inter
	c.subJob, c.subConv = subJob, subConv
	c.opened = true
	c.mu.Unlock()
	return nil
}

// cdaSubPreset clones the user preset for the wav→target stage (the legacy passes
// this.ConversionPreset directly; the clone keeps values isolated like the gif stage preset).
func cdaSubPreset(user *domain.Preset) *domain.Preset {
	return gifStagePreset(user)
}

// Convert: extraction phase ("Extraction") then compression phase ("Conversion") with the
// 40 ms progress mirror (legacy busy-wait, consciously ticked — §4.5 item 5's port note).
func (c *cdaConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.mu.Lock()
	drive, trk, inter, subJob, subConv := c.drive, c.track, c.intermed, c.subJob, c.subConv
	c.mu.Unlock()
	if drive == nil || subConv == nil {
		return errors.New(ErrorDuringJobInitialization)
	}

	c.reg.reportProgress(job.ID, 0, UserStateExtraction)

	// Readiness trio (IsCDReady / Refresh / LockCD, lines 128-146): each failure is
	// "CD drive is not ready."
	if !drive.isCDReady() {
		c.cleanupDrive(inter)
		return &JobFailedError{Message: ErrorCDDriveNotReady}
	}
	if err := drive.refresh(); err != nil {
		c.cleanupDrive(inter)
		return &JobFailedError{Message: ErrorCDDriveNotReady}
	}
	if err := drive.lockCD(); err != nil {
		c.cleanupDrive(inter)
		return &JobFailedError{Message: ErrorCDDriveNotReady}
	}

	f, err := os.Create(inter)
	if err != nil {
		c.cleanupDrive(inter)
		return &JobFailedError{Message: FormatFailToReadCDDrive(string(drive.letter))}
	}
	extractErr := drive.extractTrack(ctx, trk,
		func(chunk []byte) { _, _ = f.Write(chunk) },
		func(done, total int64) {
			if total > 0 {
				c.reg.setProgress(job.ID, float64(done)/float64(total)*0.5) // extraction = first half
			}
		})
	_ = f.Close()
	drive.unlockCD()
	drive.close()
	c.mu.Lock()
	c.opened = false
	c.drive = nil
	c.mu.Unlock()

	if extractErr != nil {
		_ = osRemove(inter)
		if errors.Is(extractErr, ErrJobCanceled) {
			return ErrJobCanceled
		}
		return extractErr // carries the legacy "Fail to read cd drive '{L}'." / "The CD has been ejected."
	}
	if !fileExists(inter) {
		return &JobFailedError{Message: ErrorCDAExtractionFailed}
	}

	c.reg.reportProgress(job.ID, 0.5, UserStateConversion)
	// Chained-job state is shared with the mirror goroutine — mutex-guarded (data race fix R1).
	setChainedState(&c.mu, subJob, domain.StateInProgress)
	stopMirror := c.startMirrorLoop(ctx, job.ID, subJob)
	defer stopMirror()
	if err := subConv.Convert(ctx, subJob); err != nil {
		failChained(&c.mu, subJob, err.Error())
		_ = osRemove(inter) // deviation 4 (legacy leaked the wav)
		if errors.Is(err, ErrJobCanceled) {
			return ErrJobCanceled
		}
		return innerFailure(subJob, err)
	}
	setChainedState(&c.mu, subJob, domain.StateDone)
	logf(c.reg.Logger(), "Delete intermediate file %s.", inter)
	_ = osRemove(inter)
	c.reg.reportProgress(job.ID, 1, UserStateDone)
	return nil
}

// cleanupDrive closes the raw volume handle and drops the intermediate wav on readiness
// failures. The queue gate itself is released by the ENGINE after Convert returns
// (job.StateFlags reset — the ConversionJob.cs:349 post-run clear, which also covers the
// mid-Convert clear at ExtractCDA.cs:162 for scheduling purposes since no other job may start
// while a Ready CDA job still holds the flag).
func (c *cdaConverter) cleanupDrive(inter string) {
	c.mu.Lock()
	d := c.drive
	c.opened = false
	c.drive = nil
	c.mu.Unlock()
	if d != nil {
		d.close()
	}
	if inter != "" {
		_ = osRemove(inter)
	}
}

// startMirrorLoop copies the sub-job's progress into the outer job while compression runs —
// the legacy while-loop with Task.Delay(40) (port note: ticker instead of hot spin).
func (c *cdaConverter) startMirrorLoop(ctx context.Context, outerID string, sub *domain.Job) func() {
	done := make(chan struct{})
	var once sync.Once
	go func() {
		t := time.NewTicker(40 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if readChainedState(&c.mu, sub) == domain.StateInProgress {
					if rec, ok := c.reg.Snapshot(sub.ID); ok {
						// Compression covers the [0.5,1] window left by extraction.
						c.reg.reportProgress(outerID, 0.5+rec.Progress*0.5, UserStateConversion)
					}
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// Cancel forwards to the chained sub-job (ConversionJob_ExtractCDA.cs:39-44); the extraction
// loop itself aborts through the engine-owned context (docs/01 §5.5 CancelRead equivalence).
func (c *cdaConverter) Cancel(job *domain.Job) {
	c.mu.Lock()
	subJob, subConv := c.subJob, c.subConv
	c.mu.Unlock()
	if subConv != nil && subJob != nil {
		subConv.Cancel(subJob)
	}
}
