package converter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/apkgap/gconverter/internal/domain"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	xwebp "golang.org/x/image/webp"
)

// ImageMagick parity constants (docs/01 §4.1): BaseDpiForPdfConversion = 200f;
// PdfSuperSamplingRatio = 1 (int — the downscale branch is compiled but unreachable in the
// legacy, so the effective read density is 200 × scaleFactor × 1 with the scale FOLDED INTO
// the rasterization, never a second resample).
const (
	baseDpiForPdfConversion = 200.0
	pdfSuperSamplingRatio   = 1 // int, legacy: the downscale branch is compiled but unreachable
	imageScaleTolerance     = 0.005
	rotationZeroTolerance   = 0.05
)

// imageConverter is the pure-Go port of ConversionJob_ImageMagick — backend name "image".
// Transform order is the strict legacy order (scale → rotate → PO2 clamp → max clamp → per
// format write, docs/01 §4.1), each stage gated by setting RELEVANCE (key present in the
// preset dictionary), exactly like IsRelevantSetting guards.
type imageConverter struct {
	reg        *Registry
	outputType domain.OutputType

	mu            sync.Mutex
	cancelChild   context.CancelFunc
	abort         bool
	currentOutput string // the slot being written right now (used for the legacy failure text)
}

func newImageConverter(reg *Registry, outputType domain.OutputType) *imageConverter {
	return &imageConverter{reg: reg, outputType: outputType}
}

// Name is the stable backend id ("image", docs/00 §4).
func (c *imageConverter) Name() string { return "image" }

// Prepare resolves the output slot count: a .pdf input (case-insensitive, §4.1 Initialize)
// rasterizes one output per page via ghostscript; everything else yields one file.
//
// Deviation note (BUILDLOG_B deviation 7): docs/00 §4 words Prepare as "never spawning
// processes", but GetOutputFilesCount for PDFs (§4.1 lines 41-56) REQUIRES reading the
// document; the blueprint also says spec docs win for legacy behaviour. Ghostscript page
// counting is therefore performed here (a short read-only gs run, no conversion work).
func (c *imageConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if job.Preset == nil {
		return 0, domain.ErrNilPreset
	}
	if err := c.checkFormatSupport(job.InputPath); err != nil {
		return 0, err
	}
	if !c.outputFormatSupported() {
		return 0, &JobFailedError{Message: fmt.Sprintf(ErrorUnsupportedOutputFormat, c.outputType.String())}
	}
	if isPDFInput(job.InputPath) {
		if _, err := c.reg.ensureGhostscript(); err != nil {
			return 0, err
		}
		if job.Preset.CompressesPDF() {
			return 1, nil
		}
		count, err := countPDFPages(ctx, c.reg, job.InputPath)
		if err != nil {
			return 0, err
		}
		return count, nil
	}
	return 1, nil
}

// OnOutputPathsAssigned performs the legacy Initialize extras that need concrete paths
// (nothing heavy: the image pipeline resolves everything at Convert time). It re-validates the
// declared-gap formats so a hand-edited catalog fails like the blueprint demands.
func (c *imageConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	if err := c.checkFormatSupport(job.InputPath); err != nil {
		return err
	}
	if !c.outputFormatSupported() {
		return &JobFailedError{Message: fmt.Sprintf(ErrorUnsupportedOutputFormat, c.outputType.String())}
	}
	return nil
}

// outputFormatSupported mirrors the §4.1 write table: Avif/Png/Jpg/Webp/Pdf write; anything
// else fails with "Unsupported output format '{X}'." (legacy line 243-246).
func (c *imageConverter) outputFormatSupported() bool {
	switch c.outputType {
	case domain.OutputAvif, domain.OutputPng, domain.OutputJpg, domain.OutputWebp, domain.OutputPdf:
		return true
	}
	return false
}

// checkFormatSupport applies the docs/00 §7.5 declared-gap table: xcf, camera RAW (cr2 dng nef
// arw raf), heic and svg have NO decoder in the bundled tooling and must fail with the exact
// "Unsupported input format '<ext>' in this build" text instead of a silent success. Formats
// the Go decoders cannot read but ffmpeg CAN (psd dds exr tga avif webp tiff …) are wired
// through DecodeStill instead.
func (c *imageConverter) checkFormatSupport(inputPath string) error {
	ext := fileExtOf(inputPath)
	switch ext {
	case "xcf", "cr2", "dng", "nef", "arw", "raf", "heic", "svg":
		return UnsupportedInputFormatError(ext)
	}
	return nil
}

// Convert runs the whole image pipeline.
func (c *imageConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.reg.setUserState(job.ID, UserStateReadInputImage)

	if job.Preset.CompressesPDF() {
		return c.compressPDF(ctx, job)
	}
	if isPDFInput(job.InputPath) {
		return c.convertPDF(ctx, job)
	}

	c.reg.reportProgress(job.ID, 0, UserStateReadInputImage)
	img, err := c.loadStillImage(ctx, job.InputPath)
	if err != nil {
		return err
	}
	c.reg.setProgress(job.ID, 0.5)

	c.reg.setUserState(job.ID, UserStateConversion)
	out, owned := c.applyGeometryTracked(job.Preset, img, false /*ignoreScale*/)
	c.reg.setSlot(job.ID, 0)
	werr := c.writeImage(ctx, job, out, job.OutputPaths[0])
	if owned != nil {
		releaseRGBA(owned) // the encoder consumed every pixel
	}
	return werr
}

// convertPDF is ConvertPdf (docs/01 §4.1 lines 112-156): DPI = 200 folded with ImageScale when
// |scale−1| ≥ 0.005, one ghostscript rasterization pass emitting page-numbered PNGs, then the
// geometry pipeline per page with ignoreScale=true (the scale already happened in the
// rasterizer), writing one output file per page with the multi-page progress formula
// `pagesDone/pageCount + subProgress/(100*pageCount)`.
func (c *imageConverter) convertPDF(ctx context.Context, job *domain.Job) error {
	scaleFactor := settingFloat(job.Preset, domain.SettingImageScale)
	dpi := baseDpiForPdfConversion
	if math.Abs(float64(scaleFactor)-1) >= imageScaleTolerance {
		logf(c.reg.Logger(), "Apply scale factor: %s%%", formatScale(float64(scaleFactor)*100))
		dpi *= float64(scaleFactor)
	}
	dpi *= pdfSuperSamplingRatio // legacy multiplies by the int ratio (1)

	pageCount := len(job.OutputPaths)
	if pageCount < 1 {
		pageCount = 1
	}

	c.reg.setUserState(job.ID, UserStateReadDocument)
	pages, err := rasterizePDF(ctx, c.reg, job.InputPath, int(math.Round(dpi)), pageCount)
	if err != nil {
		return err
	}
	defer func() {
		for _, p := range pages {
			if fileExists(p) {
				_ = osRemove(p)
			}
		}
	}()

	c.reg.setUserState(job.ID, UserStateConversion)
	for index, pagePath := range pages {
		if index >= len(job.OutputPaths) {
			break
		}
		logf(c.reg.Logger(), "Write page %d/%d.", index+1, pageCount)
		c.reg.setSlot(job.ID, index)
		c.reg.reportProgress(job.ID, multiPageProgress(index, pageCount, 0), "")

		img, err := decodePNGFile(pagePath)
		if err != nil {
			return err
		}
		// ignoreScale: true — the scale factor was folded into the rasterization DPI.
		out, owned := c.applyGeometryTracked(job.Preset, img, true)
		werr := c.writeImage(ctx, job, out, job.OutputPaths[index])
		if owned != nil {
			releaseRGBA(owned)
		}
		if werr != nil {
			return werr
		}
		c.reg.reportProgress(job.ID, multiPageProgress(index+1, pageCount, 0), "")
	}
	return nil
}

// multiPageProgress is Image_Progress (docs/01 §4.1 tail):
// alreadyCompletedPages = index/pageCount; progress = index/pageCount + sub/(100*pageCount).
func multiPageProgress(index, pageCount int, subPercent float64) float64 {
	pd := float64(index) / float64(pageCount)
	return pd + subPercent/(100*float64(pageCount))
}

// applyGeometry runs §4.1 steps 1-4 in strict order. Every stage is gated on RELEVANCE (key
// present), exactly like the legacy IsRelevantSetting guards — an Avif preset without
// ImageRotation performs no rotation.
func (c *imageConverter) applyGeometry(preset *domain.Preset, img image.Image, ignoreScale bool) image.Image {
	out, _ := c.applyGeometryTracked(preset, img, ignoreScale)
	return out
}

// applyGeometryTracked additionally reports the FINAL pool-owned scratch buffer (B2): nil when
// the result is the decoder's own image or no stage allocated. Every stage output comes from
// acquireRGBA by construction, so adoption is structural — foreign images can never be
// double-freed. Intermediate frames are released the moment the next stage finished reading them.
func (c *imageConverter) applyGeometryTracked(preset *domain.Preset, img image.Image,
	ignoreScale bool) (image.Image, *image.RGBA) {
	owned := (*image.RGBA)(nil)
	stage := func(next image.Image) {
		if owned != nil {
			releaseRGBA(owned)
			owned = nil
		}
		if p, ok := next.(*image.RGBA); ok {
			owned = p
		}
		img = next
	}
	if _, ok := preset.Settings[domain.SettingImageScale]; ok && !ignoreScale {
		scale := settingFloat(preset, domain.SettingImageScale)
		if math.Abs(float64(scale)-1) >= imageScaleTolerance {
			img = scaleImage(img, float64(scale))
		}
	}
	if _, ok := preset.Settings[domain.SettingImageRotation]; ok {
		angle := settingFloat(preset, domain.SettingImageRotation)
		if math.Abs(float64(angle)) >= rotationZeroTolerance {
			// NEGATIVE for ImageMagick semantics (clockwise positive) because the app rotates
			// COUNTER-clockwise for positive angles (matches transpose=2 on the video path).
			stage(rotateImageCCW(img, float64(angle)))
		}
	}
	if boolFromLegacy(preset.Settings[domain.SettingImageClampSizePowerOf2]) {
		size := PowerOfTwoFrameSize(img.Bounds().Dx(), img.Bounds().Dy())
		stage(resizeSquare(img, size, size))
	}
	if _, ok := preset.Settings[domain.SettingImageMaximumSize]; ok {
		maxSize, _ := settingInt(preset, domain.SettingImageMaximumSize)
		if maxSize > 0 {
			b := img.Bounds()
			w, h := b.Dx(), b.Dy()
			if w > maxSize {
				w = maxSize
			}
			if h > maxSize {
				h = maxSize
			}
			if w != b.Dx() || h != b.Dy() {
				stage(resizeSquare(img, w, h))
			}
		}
	}
	return img, owned
}

// writeImage applies the §4.1 per-format write settings:
//
//	Avif → ffmpeg libaom-av1 (docs/00 §7.3: -b:v 0 -still-picture 1 -crf mapped)
//	Png  → image/png, BestCompression (Magick Quality=95 parity decision, docs/00 §7.2)
//	Jpg  → image/jpeg Quality=ImageQuality
//	Pdf  → hand-rolled single-image PDF page at 200 dpi (docs/00 §7.2)
//	Webp → ffmpeg libwebp -quality ImageQuality (x/image/webp is decode-only)
func (c *imageConverter) writeImage(ctx context.Context, job *domain.Job, img image.Image, outPath string) error {
	switch c.outputType {
	case domain.OutputPng:
		return writePNG(img, outPath)
	case domain.OutputJpg:
		quality := 0
		if _, ok := job.Preset.Settings[domain.SettingImageQuality]; ok {
			quality, _ = settingInt(job.Preset, domain.SettingImageQuality)
		}
		return writeJPEG(img, outPath, quality)
	case domain.OutputPdf:
		return writePDFImagePage(img, outPath, baseDpiForPdfConversion)
	case domain.OutputWebp, domain.OutputAvif:
		// B1: the encoder string comes from the SAME helper the batch chunk builder uses, so
		// the two execution shapes render byte-identical ffmpeg arguments per file.
		return c.encodeViaFFmpegStill(ctx, job, img, outPath,
			batchEncoderArgs(job.Preset, c.outputType))
	}
	return &JobFailedError{Message: fmt.Sprintf(ErrorUnsupportedOutputFormat, c.outputType.String())}
}

// encodeViaFFmpegStill writes the transformed frame as a temp PNG (unique, cleaned) and runs one
// ffmpeg process with the docs/00 §7.3 locked encoder arguments. The base prefix stays legacy
// ("-n -progress pipe:1") so the child behaves identically to every other ffmpeg path.
func (c *imageConverter) encodeViaFFmpegStill(ctx context.Context, job *domain.Job, img image.Image, outPath, encoderArgs string) error {
	ffmpegPath, err := c.reg.ensureFFmpeg()
	if err != nil {
		return err
	}
	tmpPNG := c.reg.uniquePath(joinTemp(trimPathToName(outPath) + ".intermediate.png"))
	// Staging intermediates are deleted after the encode and never observed: BestSpeed keeps
	// the pixels bit-identical while removing the pipeline's dominant per-frame CPU cost.
	if err := writePNGLevel(img, tmpPNG, png.BestSpeed); err != nil {
		return err
	}
	defer func() {
		logf(c.reg.Logger(), "Delete intermediate file %s.", tmpPNG)
		_ = osRemove(tmpPNG)
	}()
	return c.encodeStagedStill(ctx, job, tmpPNG, outPath, ffmpegPath, encoderArgs)
}

// encodeStagedStill runs the single-file encode over an ALREADY-STAGED intermediate PNG.
// Shared by the classic one-file path and the batch fallback (B1), so both produce identical
// ffmpeg commands for one input/output pair.
func (c *imageConverter) encodeStagedStill(ctx context.Context, job *domain.Job, tmpPNG, outPath, ffmpegPath, encoderArgs string) error {
	arguments := fmt.Sprintf(`%s -i "%s" %s "%s"`, baseArgs, tmpPNG, encoderArgs, outPath)
	argv, _ := Argv(arguments)
	logf(c.reg.Logger(), "Execute command: %s %s.", ffmpegPath, arguments)

	runCtx, cancel := c.childContext(ctx)
	defer cancel()
	parser := &ffmpegOutputParser{inputPath: tmpPNG, outputPath: outPath}
	runErr := RunHidden(runCtx, ffmpegPath, argv, func(stream, line string) {
		if stream == "stderr" {
			parser.parseStderrLine(line)
			logf(c.reg.Logger(), "ffmpeg output: %s", line)
		}
	})
	if c.isAborted(runCtx) {
		return ErrJobCanceled
	}
	if failed, rawLine := parser.failure(); failed {
		return errors.New(rawLine)
	}
	if runErr != nil {
		var es *ExitStatus
		if !errors.As(runErr, &es) {
			logf(c.reg.Logger(), "ffmpeg launch failure: %v", runErr)
			return errors.New(ErrorFailedToLaunchFFMPEG)
		}
	}
	if !fileExists(outPath) {
		if failed, rawLine := parser.failure(); failed {
			return errors.New(rawLine)
		}
		return errors.New(ErrorCantFindOutputFiles)
	}
	return nil
}

// childContext wires this converter's Cancel() to the running child's context.
func (c *imageConverter) childContext(ctx context.Context) (context.Context, func()) {
	runCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancelChild = cancel
	c.mu.Unlock()
	return runCtx, func() {
		cancel()
		c.mu.Lock()
		c.cancelChild = nil
		c.mu.Unlock()
	}
}

func (c *imageConverter) isAborted(runCtx context.Context) bool {
	c.mu.Lock()
	abort := c.abort
	c.mu.Unlock()
	return abort || runCtx.Err() != nil
}

// Cancel aborts the pipeline (the in-flight ffmpeg child is killed; the pure-Go decode stage
// checks the abort flag at the next page, docs/00 §4 "CancelRequested … image pipeline aborted at
// the next page").
func (c *imageConverter) Cancel(job *domain.Job) {
	c.mu.Lock()
	c.abort = true
	cancel := c.cancelChild
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// loadStillImage implements the §4.1 format-hint table plus the pure-Go/ffmpeg decode split:
//
//	.avif → explicit Avif read hint in legacy; the Go path decodes it via ffmpeg (no x/image
//	        support) — the hint's PURPOSE (proper reading instead of a misparse) is preserved
//	.cr2  → Cr2 hint (mis-parses as TIFF without it) — declared GAP (no decoder in this build)
//	.dng  → Dng hint — declared GAP
//	.gif  → FrameIndex = 0 (first frame only) — stdlib gif.Decode returns the first frame
//	default → format auto-detect
func (c *imageConverter) loadStillImage(ctx context.Context, inputPath string) (image.Image, error) {
	ext := fileExtOf(inputPath)
	switch ext {
	case "cr2", "dng", "xcf", "heic", "svg", "nef", "arw", "raf":
		// Unreachable in normal flow (Prepare gates these first) — kept as a hard guard.
		return nil, UnsupportedInputFormatError(ext)
	}

	if img, err := decodeNative(inputPath); err == nil {
		return img, nil
	}
	// Formats the Go decoders miss but the bundled ffmpeg build reads (psd dds exr tga avif …):
	// decode-to-PNG through the ffmpeg still path (docs/00 §7.5 last row).
	tmpPNG := c.reg.uniquePath(joinTemp(trimPathToName(inputPath) + ".decode.png"))
	defer func() { _ = osRemove(tmpPNG) }()
	if err := DecodeStill(ctx, c.reg, inputPath, tmpPNG); err != nil {
		return nil, err
	}
	img, err := decodePNGFile(tmpPNG)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// decodeNative tries the pure-Go decoders by file signature/extension:
// png, jpg/jpeg/jfif, bmp, gif (first frame), tiff/tif, webp, ico.
func decodeNative(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Sniff by content first — extension lies in the real world (and .jfif is JPEG content).
	var buf [16]byte
	n, _ := f.Read(buf[:])
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	head := buf[:n]

	switch {
	case bytes.HasPrefix(head, []byte{0x89, 'P', 'N', 'G'}):
		return png.Decode(f)
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8}):
		return jpeg.Decode(f)
	case bytes.HasPrefix(head, []byte("GIF8")):
		g, err := gif.Decode(f) // first frame only — legacy FrameIndex = 0 (docs/01 §4.1 hint row)
		return g, err
	case bytes.HasPrefix(head, []byte("BM")):
		return bmp.Decode(f)
	case bytes.HasPrefix(head, []byte("II*\x00")) || bytes.HasPrefix(head, []byte("MM\x00*")):
		return tiff.Decode(f)
	case len(head) >= 12 && bytes.Equal(head[0:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return xwebp.Decode(f)
	case bytes.HasPrefix(head, []byte{0, 0, 1, 0}):
		return decodeICO(f)
	}
	// Extension fallback for raw-ish containers the header probe cannot classify.
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ico":
		return decodeICO(f)
	case ".webp":
		return xwebp.Decode(f)
	}
	return nil, errors.New("no pure-Go decoder for " + filepath.Base(path))
}

// decodePNGFile reads back a rasterized or intermediate PNG.
func decodePNGFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// writePNG encodes with BestCompression — the locked PNG parity choice (docs/00 §7.2:
// Magick `image.Quality = 95` is the high-compression knob, not a loss dial; PNG is lossless).
func writePNG(img image.Image, path string) error {
	return writePNGLevel(img, path, png.BestCompression)
}

// writePNGLevel is the compression-level seam. USER-VISIBLE outputs (To Png) stay
// BestCompression; the ephemeral ffmpeg-staging intermediates use png.BestSpeed (B2 profile
// finding: the intermediate PNG is the single largest CPU cost of the ffmpeg-image path and
// its bytes are never observed — the decoded pixels, and therefore the encoded WebP/AVIF
// output, are bit-identical at any level).
func writePNGLevel(img image.Image, path string, level png.CompressionLevel) error {
	f, err := createOut(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := &png.Encoder{CompressionLevel: level}
	return enc.Encode(f, img)
}

// writeJPEG encodes at Quality = ImageQuality (0..100 slider, docs/01 §4.1 Avif/Jpg/Webp rows;
// image/jpeg clamps internally exactly like Magick).
func writeJPEG(img image.Image, path string, quality int) error {
	f, err := createOut(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if quality <= 0 || quality > 100 {
		quality = 75 // missing/0 key: image/jpeg would otherwise use its default 75 — explicit
	}
	return jpeg.Encode(f, img, &jpeg.Options{Quality: quality})
}

// createOut truncates-or-creates the output file (0644 like every media output here; the engine
// clones timestamps afterwards, docs/01 §5.4).
func createOut(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
}

// isPDFInput: `Path.GetExtension(InputFilePath).ToLowerInvariant() == ".pdf"` (§4.1 Initialize).
func isPDFInput(path string) bool {
	return strings.ToLower(filepath.Ext(path)) == ".pdf"
}

// ---- geometry primitives (pure Go; the Magick-equivalent resample semantics) ----

// B2 — scratch-buffer reuse for the geometry stage.
//
// Every scale/rotate/resample produces one *image.RGBA per file; on a 550-image queue that is
// the dominant garbage of the in-process path (QA G4 peak-RAM table). All four primitives write
// EVERY destination pixel, so pooled buffers need no zeroing — output equals the fresh-alloc
// behaviour by construction. Ownership rule: a pooled buffer is released by the chain that
// acquired it (applyGeometryTracked callers) AFTER the encoder consumed it; callers that never
// release simply lose the buffer to the GC, which is always safe.

const rgbaPoolMaxKeep = 32 << 20 // never hold recycled frames larger than 32 MB

var rgbaPool = sync.Pool{}

func acquireRGBA(w, h int) *image.RGBA {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	need := w * 4 * h
	img, _ := rgbaPool.Get().(*image.RGBA)
	if img == nil {
		img = &image.RGBA{}
	}
	if cap(img.Pix) < need {
		img.Pix = make([]byte, need)
	}
	img.Pix = img.Pix[:need]
	img.Stride = w * 4
	img.Rect = image.Rect(0, 0, w, h)
	return img
}

func releaseRGBA(img *image.RGBA) {
	if img == nil || cap(img.Pix) > rgbaPoolMaxKeep {
		return
	}
	rgbaPool.Put(img)
}

// scaleImage is image.Scale(new Percentage(ImageScale*100f)) — nearest-neighbour resample to
// the rounded target size, matching Magick's default (point) filter closely enough for the
// declared non-byte-parity of the image pipeline (docs/00 §7.2 QA note).
func scaleImage(src image.Image, factor float64) image.Image {
	b := src.Bounds()
	nw := int(math.Round(float64(b.Dx()) * factor))
	nh := int(math.Round(float64(b.Dy()) * factor))
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	return resizeSquare(src, nw, nh)
}

// resizeSquare resamples src to w×h with nearest-neighbour sampling, preserving alpha.
func resizeSquare(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	dst := acquireRGBA(w, h)
	if b.Dx() <= 0 || b.Dy() <= 0 || w <= 0 || h <= 0 {
		for i := range dst.Pix {
			dst.Pix[i] = 0
		}
		return dst
	}
	for y := 0; y < h; y++ {
		sy := b.Min.Y + y*b.Dy()/h
		for x := 0; x < w; x++ {
			sx := b.Min.X + x*b.Dx()/w
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// rotateImageCCW rotates the image counter-clockwise by angle degrees (positive = CCW, the app's
// semantics — ConversionJob_ImageMagick.cs:175-184 negates the value for Magick). Exact 90/180/
// 270 shortcuts; arbitrary angles use inverse-mapped nearest sampling onto a transparent canvas
// with the Magick bounding-box growth.
func rotateImageCCW(src image.Image, angle float64) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()

	// Normalize to [0,360).
	a := math.Mod(angle, 360)
	if a < 0 {
		a += 360
	}
	switch {
	case math.Abs(a-90) <= rotationZeroTolerance || math.Abs(a-90) < 0.001:
		return rotate90CCW(src)
	case math.Abs(a-180) <= rotationZeroTolerance || math.Abs(a-180) < 0.001:
		return rotate180(src)
	case math.Abs(a-270) <= rotationZeroTolerance || math.Abs(a-270) < 0.001:
		return rotate90CCW(rotate180(src))
	}

	rad := a * math.Pi / 180
	sin, cos := math.Abs(math.Sin(rad)), math.Abs(math.Cos(rad))
	nw := int(math.Round(float64(w)*cos + float64(h)*sin))
	nh := int(math.Round(float64(w)*sin + float64(h)*cos))
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := acquireRGBA(nw, nh)
	cx, cy := float64(w)/2, float64(h)/2
	// Inverse of the visual-CCW matrix in screen (y-down) coordinates:
	//   src.u = cos*dx - sin*dy ; src.v = sin*dx + cos*dy
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			dx, dy := float64(x)-float64(nw)/2, float64(y)-float64(nh)/2
			sxf := cos*dx - sin*dy + cx
			syf := sin*dx + cos*dy + cy
			sxi, syi := int(math.Round(sxf)), int(math.Round(syf))
			if sxi >= 0 && sxi < w && syi >= 0 && syi < h {
				dst.Set(x, y, src.At(b.Min.X+sxi, b.Min.Y+syi))
			} else {
				dst.Set(x, y, color.NRGBA{0, 0, 0, 0})
			}
		}
	}
	return dst
}

// rotate90CCW is the exact transpose (w,h)→(h,w), 90° counter-clockwise (visual): the source top
// row lands in the destination left column, so src(sx,sy) → dst(sy, w-1-sx).
func rotate90CCW(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := acquireRGBA(h, w)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// rotate180 flips both axes exactly.
func rotate180(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := acquireRGBA(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// PowerOfTwoFrameSize is the §4.1 step-3 clamp kept as an exported pure function:
// reference = min(w,h); size = 2; while size*2 <= reference { size *= 2 } → size×size square.
// (IcoFrameSize in icoenc.go is the same math with the 256 cap defaults — docs/00 §7.4.)
func PowerOfTwoFrameSize(w, h int) int {
	reference := w
	if h < reference {
		reference = h
	}
	size := 2
	for size*2 <= reference {
		size *= 2
	}
	return size
}
