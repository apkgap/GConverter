package converter

// B1 — the imageConverter side of the batch fan (WebP/AVIF stills).
//
// Every job was already staged exactly like the single-file path (pure-Go decode → legacy
// geometry order → unique intermediate PNG); only the ffmpeg ENCODE is grouped. A chunk runs
// ONE hidden ffmpeg process over ≤25 pairs; per-file completion is verified on the output
// (exists + non-empty + decodable/header-valid). Anything that fails verification is retried
// through the EXACT single-file encode (encodeStagedStill) so one bad file never poisons the
// chunk and the user-facing error texts stay legacy-verbatim. Cancel: the engine cancels the
// group context → RunHidden kills the process → every still-running item reports
// ErrJobCanceled (the engine then deletes partial outputs via its existing cleanup path).

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
	_ "golang.org/x/image/webp" // registers webp in image.DecodeConfig for the verify step
)

// batchEncoderArgs renders the docs/00 §7.3 locked encoder arguments for one image preset.
// It is the SINGLE source of truth: writeImage and the batch chunks derive the identical
// string from it (parity between the two execution shapes is a hard requirement).
func batchEncoderArgs(preset *domain.Preset, ot domain.OutputType) string {
	quality := 0
	if _, ok := preset.Settings[domain.SettingImageQuality]; ok {
		quality, _ = settingInt(preset, domain.SettingImageQuality)
	}
	switch ot {
	case domain.OutputWebp:
		return fmt.Sprintf(`-c:v libwebp -quality %d`, quality)
	case domain.OutputAvif:
		return fmt.Sprintf(`-c:v libaom-av1 -b:v 0 -still-picture 1 -crf %d`, AvifCRFFromQuality(quality))
	}
	return ""
}

// BatchKey implements converter.BatchConverter: only single-slot WebP/AVIF still jobs with a
// supported input format join a batch; the key is output type + exact encoder arguments, so
// jobs grouped together render identical per-file segments.
func (c *imageConverter) BatchKey(job *domain.Job) string {
	if c.outputType != domain.OutputWebp && c.outputType != domain.OutputAvif {
		return ""
	}
	if job == nil || job.Preset == nil {
		return ""
	}
	if len(job.OutputPaths) != 1 || job.OutputPaths[0] == "" {
		return "" // multi-slot (PDF pages) and unprepared jobs stay on the single path
	}
	if isPDFInput(job.InputPath) {
		return ""
	}
	if err := c.checkFormatSupport(job.InputPath); err != nil {
		return "" // declared-gap formats fail identically on either path; keep the simple one
	}
	enc := batchEncoderArgs(job.Preset, c.outputType)
	if enc == "" {
		return ""
	}
	return fmt.Sprintf("image|%s|%s", c.outputType.String(), enc)
}

// ConvertBatch implements converter.BatchConverter.
func (c *imageConverter) ConvertBatch(ctx context.Context, items []BatchItem,
	onDone func(item BatchItem, err error)) error {
	if len(items) == 0 {
		return nil
	}
	report := func(it BatchItem, err error) {
		if onDone != nil {
			onDone(it, err)
		}
	}
	ffmpegPath, err := c.reg.ensureFFmpeg()
	if err != nil {
		for _, it := range items {
			report(it, err)
		}
		return err
	}
	enc := batchEncoderArgs(items[0].Job.Preset, c.outputType)

	type stagedItem struct {
		item BatchItem
		tmp  string
	}
	var staged []stagedItem
	tmpFiles := map[string]bool{}
	defer func() {
		for tmp := range tmpFiles {
			logf(c.reg.Logger(), "Delete intermediate file %s.", tmp)
			_ = osRemove(tmp)
		}
	}()

	// Stage every item exactly like the single-file path (per-item failures are final:
	// the classic path would fail the same way with the same text).
	for _, it := range items {
		if ctx.Err() != nil {
			report(it, ErrJobCanceled)
			continue
		}
		c.reg.reportProgress(it.Job.ID, 0, UserStateReadInputImage)
		img, derr := c.loadStillImage(ctx, it.InputPath)
		if derr != nil {
			report(it, derr)
			continue
		}
		c.reg.setProgress(it.Job.ID, batchProgressFloor)
		out, owned := c.applyGeometryTracked(it.Job.Preset, img, false)
		tmpPNG := c.reg.uniquePath(joinTemp(trimPathToName(it.OutputPath) + ".intermediate.png"))
		// BestSpeed staging — identical-pixel guarantee as the single path (writePNGLevel doc).
		werr := writePNGLevel(out, tmpPNG, png.BestSpeed)
		if owned != nil {
			releaseRGBA(owned)
		}
		if werr != nil {
			_ = osRemove(tmpPNG)
			report(it, werr)
			continue
		}
		tmpFiles[tmpPNG] = true
		staged = append(staged, stagedItem{item: it, tmp: tmpPNG})
	}
	if len(staged) == 0 {
		return ctx.Err()
	}

	pairs := make([]batchPair, 0, len(staged))
	byPair := make([]stagedItem, 0, len(staged))
	for _, s := range staged {
		pairs = append(pairs, batchPair{In: s.tmp, Out: s.item.OutputPath})
		byPair = append(byPair, s)
	}
	chunks := ChunkBatchPairs(pairs, enc, MaxBatchFiles, MaxBatchArgChars)

	total := len(staged)
	done := 0
	// B3: shared in-flight progress for every unfinished item while the chunk processes run
	// (mapping model + rationale in ffmpeg_progress.go). Reporting-only: the ffmpeg arguments
	// and the per-item verdicts below are untouched, so output parity and cancel semantics
	// stay byte-exact.
	mapper := newBatchProgressMapper(total, batchTauSeed(c.outputType == domain.OutputAvif))
	for _, chunk := range chunks {
		// Map the chunk back to its staged items (chunk pairs keep unique In paths).
		index := make(map[string]int, len(chunk))
		for pi, p := range chunk {
			index[p.In] = pi
		}
		var chunkItems []stagedItem
		for _, s := range byPair {
			if _, ok := index[s.tmp]; ok {
				chunkItems = append(chunkItems, s)
			}
		}

		if ctx.Err() != nil || c.isAbortedAll() {
			for _, s := range chunkItems {
				report(s.item, ErrJobCanceled)
			}
			done += len(chunkItems)
			continue
		}

		c.reg.setUserState(chunkItems[0].item.Job.ID, UserStateConversion)
		arguments := BuildBatchStillArgs(chunk, enc)
		argv, argvErr := Argv(arguments)
		if argvErr != nil {
			logf(c.reg.Logger(), "unbalanced quote while tokenizing ffmpeg batch arguments: %v", argvErr)
		}
		logf(c.reg.Logger(), "Execute command: %s %s. (batch of %d files)", ffmpegPath, arguments, len(chunk))
		// Poll the chunk outputs on the engine's 80 ms flush cadence and glide every
		// unfinished item between the staging floor and the chunk-end share. The poller owns
		// the mapper between its start (here) and its synchronous stop (right after the run).
		chunkOuts := make([]string, len(chunkItems))
		targetIDs := make([]string, len(byPair[done:]))
		for i, s := range chunkItems {
			chunkOuts[i] = s.item.OutputPath
		}
		for i, s := range byPair[done:] {
			targetIDs[i] = s.item.Job.ID
		}
		mapper.startChunk(len(chunkItems), time.Now())
		base := mapper.value(time.Now())
		for _, id := range targetIDs {
			c.reg.setProgress(id, base)
		}
		runErr := func() error {
			defer c.watchBatchChunk(ctx, mapper, chunkOuts, targetIDs)()
			return RunHidden(ctx, ffmpegPath, argv, func(stream, line string) {
				if stream == "stderr" {
					logf(c.reg.Logger(), "ffmpeg output: %s", line)
				}
			})
		}()
		_ = runErr // per-file verdicts come from output verification below

		killed := ctx.Err() != nil
		for _, s := range chunkItems {
			switch {
			case batchOutputVerified(s.item.OutputPath, c.outputType):
				done++
				report(s.item, nil)
			case killed || c.isAbortedAll():
				done++
				report(s.item, ErrJobCanceled)
			default:
				// Fallback: the exact single-file encode over the SAME staged PNG. One bad
				// file never poisons the chunk; the classic error texts stay intact.
				_ = osRemove(s.item.OutputPath) // drop a partial output so -n can rewrite
				ferr := c.encodeStagedStill(ctx, s.item.Job, s.tmp, s.item.OutputPath, ffmpegPath, enc)
				done++
				report(s.item, ferr)
			}
		}
		// Per-chunk floor for the items still in flight (later chunks): the mapper folds the
		// exact (done/total) share in, monotonic and still < 1. On a killed/aborted chunk no
		// floor is pushed — canceled items keep their last emitted value (and the engine has
		// already moved them out of InProgress, so the snapshot is invisible anyway).
		if !killed && !c.isAbortedAll() {
			v := mapper.finishChunk(len(chunkItems), time.Now())
			for _, rest := range byPair[done:] {
				c.reg.setProgress(rest.item.Job.ID, v)
			}
		} else {
			mapper.finishChunk(len(chunkItems), time.Now()) // keep internal accounting, no emit
		}
	}
	return nil
}

// watchBatchChunk starts the chunk poller: every domain.BatchFlushInterval (80 ms — the
// engine's own emission cadence, so nothing debounces twice) it counts newly finished
// outputs (non-empty + size stable + batchOutputVerified, the same gate as the final
// verdict) and writes the mapper's shared value to every unfinished item. It returns the
// stop function, which JOINS the goroutine: the caller must run it before touching the
// mapper again (single-owner contract, ffmpeg_progress.go). When ctx is canceled the
// poller exits silently — canceled items keep their last floor, unchanged from before.
func (c *imageConverter) watchBatchChunk(ctx context.Context, mapper *batchProgressMapper,
	chunkOutputs []string, targetJobIDs []string) func() {
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		obs := newBatchOutputObserver(chunkOutputs, c.outputType)
		tick := time.NewTicker(domain.BatchFlushInterval)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return // cancel: freeze every unfinished item at its last emitted floor
			case t := <-tick.C:
				for i, n := 0, obs.poll(); i < n; i++ {
					mapper.noteCompletion(t)
				}
				v := mapper.value(t)
				for _, id := range targetJobIDs {
					c.reg.setProgress(id, v)
				}
			}
		}
	}()
	return func() {
		close(stop)
		<-stopped
	}
}

// batchOutputObserver watches the chunk outputs while the shared process runs and counts
// files that look finished: non-empty, size UNCHANGED between two consecutive polls (the
// still-image muxers write in one burst, so stability across a tick means the data landed)
// and accepted by the existing batchOutputVerified gate. Purely a progress signal — a
// false positive would only lift the in-flight floor slightly; the final verdict always
// re-verifies after the process exits, unchanged.
type batchOutputObserver struct {
	pending map[string]int64
	verify  func(string) bool
}

func newBatchOutputObserver(outputs []string, ot domain.OutputType) *batchOutputObserver {
	pending := make(map[string]int64, len(outputs))
	for _, o := range outputs {
		pending[o] = -1 // first observation only records the size
	}
	return &batchOutputObserver{pending: pending,
		verify: func(path string) bool { return batchOutputVerified(path, ot) }}
}

// poll returns how many outputs newly qualified as finished since the previous call
// (each counted exactly once; qualifying paths leave the pending set).
func (o *batchOutputObserver) poll() int {
	newly := 0
	for path, prev := range o.pending {
		st, err := os.Stat(path)
		if err != nil {
			continue // not created yet (or transient sharing error): retry next tick
		}
		size := st.Size()
		if size == 0 {
			o.pending[path] = 0
			continue
		}
		if prev == size && o.verify(path) {
			delete(o.pending, path)
			newly++
			continue
		}
		o.pending[path] = size
	}
	return newly
}

// isAbortedAll reports the instance abort flag without a live child context (batch path).
func (c *imageConverter) isAbortedAll() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.abort
}

// batchOutputVerified is the per-file completion gate: exists, non-empty, and the produced
// container decodes (WebP via the registered x/image/webp config reader — the same decoder
// the QA stress integrity gate uses; AVIF has no Go decoder, so its RIFF/ftyp header and the
// avif/avis brand are verified byte-for-byte instead).
func batchOutputVerified(path string, ot domain.OutputType) bool {
	st, err := os.Stat(path)
	if err != nil || st.Size() == 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	switch ot {
	case domain.OutputWebp:
		if _, _, derr := image.DecodeConfig(f); derr != nil {
			return false
		}
		head := make([]byte, 12)
		if _, rerr := f.ReadAt(head, 0); rerr != nil {
			return false
		}
		return string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP"
	case domain.OutputAvif:
		head := make([]byte, 12)
		if _, rerr := f.ReadAt(head, 0); rerr != nil {
			return false
		}
		if string(head[0:4]) != "RIFF" || string(head[4:8]) != "ftyp" {
			// ffmpeg's avif muxer may also emit plain ISO-BMFF (no RIFF wrapper): ftyp at 4.
			return string(head[4:8]) == "ftyp" &&
				(string(head[8:12]) == "avif" || string(head[8:12]) == "avis")
		}
		return true
	}
	return false
}

// compile-time proof the image backend declares itself batchable.
var _ BatchConverter = (*imageConverter)(nil)
