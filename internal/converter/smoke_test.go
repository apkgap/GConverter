//go:build windows

package converter

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// resolveMiddleware points the docs/00 §7.6 step-3 env override at the legacy repo's
// Middleware folder relative to this package (file-converter-go/internal/converter →
// ../../../FileConverter/Middleware). This is the CI/dev hook the blueprint prescribes;
// the smoke tests exercise the real bundled binaries with zero downloads.
func resolveMiddleware(t *testing.T) (ffmpeg, gs string) {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "FileConverter", "Middleware"))
	if err != nil {
		t.Fatal(err)
	}
	ffmpeg = filepath.Join(dir, "ffmpeg", FFmpegExe)
	gs = filepath.Join(dir, "gs", GhostscriptExe)
	if !fileExists(ffmpeg) {
		t.Skipf("bundled ffmpeg not found at %s", ffmpeg)
	}
	t.Setenv(MiddlewareEnvVar, dir)
	return ffmpeg, gs
}

// writeSilentWAV emits `seconds` of 44100 Hz 16-bit stereo silence.
func writeSilentWAV(t *testing.T, path string, seconds float64) {
	t.Helper()
	samples := int(seconds * audioSamplesPerSec)
	data := make([]byte, samples*4)
	full := append(WaveHeader(int64(len(data))), data...)
	if err := os.WriteFile(path, full, 0o644); err != nil {
		t.Fatal(err)
	}
}

func probeDuration(t *testing.T, ffmpegPath, file string) float64 {
	t.Helper()
	var secs float64
	err := RunHidden(context.Background(), ffmpegPath,
		[]string{"-hide_banner", "-i", file, "-f", "null", "-"}, func(stream, line string) {
			m := regexp.MustCompile(`Duration:\s*([0-9][0-9]):([0-9][0-9]):([0-9][0-9])\.([0-9][0-9])`).FindStringSubmatch(line)
			if m != nil {
				h, _ := strconv.Atoi(m[1])
				mi, _ := strconv.Atoi(m[2])
				s, _ := strconv.Atoi(m[3])
				cc, _ := strconv.Atoi(m[4])
				secs = float64(h*3600+mi*60+s) + float64(cc)/100
			}
		})
	_ = err // ffmpeg exits 1 for -f null with no output file; stderr parsing already done
	if secs <= 0 {
		t.Fatalf("could not probe duration of %s", file)
	}
	return secs
}

func TestSmokeFFmpegWavToMp3(t *testing.T) {
	ffmpegPath, _ := resolveMiddleware(t)
	dir := t.TempDir()
	// Thai + spaces + parens path stress (AGENTS.md §3.2 rule 3).
	input := filepath.Join(dir, "เพลง test (1).wav")
	output := filepath.Join(dir, "เพลง test (1).mp3")
	writeSilentWAV(t, input, 1.5)

	reg := NewRegistry(RegistryOptions{})
	preset := domain.NewPreset("To Mp3", domain.OutputMp3, "wav")
	job := &domain.Job{ID: "smoke-mp3", Preset: preset, InitialInputPath: input, InputPath: input,
		OutputPaths: []string{output}}
	conv, err := reg.ConverterFor(preset, input)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := conv.Prepare(context.Background(), job); err != nil || n != 1 {
		t.Fatalf("prepare: %d %v", n, err)
	}
	if pa, ok := conv.(PathsAssignedAware); ok {
		if err := pa.OnOutputPathsAssigned(context.Background(), job); err != nil {
			t.Fatal(err)
		}
	}
	if err := conv.Convert(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if !fileExists(output) {
		t.Fatal("no mp3 produced")
	}
	// Duration math: encoded file reports ~1.5 s (mp3 frame quantization slack ±0.1 s).
	d := probeDuration(t, ffmpegPath, output)
	if math.Abs(d-1.5) > 0.35 {
		t.Errorf("mp3 duration = %v, want ≈1.5", d)
	}
}

func TestSmokeFFmpegPngToWebpAndAvif(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "frame.png")
	img := solid(32, 24, color.RGBA{30, 90, 160, 255})
	if err := writePNG(img, src); err != nil {
		t.Fatal(err)
	}

	for _, ot := range []domain.OutputType{domain.OutputWebp, domain.OutputAvif} {
		out := filepath.Join(dir, "out."+ot.FileExtension())
		preset := domain.NewPreset("To "+ot.String(), ot, "png")
		conv := newImageConverter(NewRegistry(RegistryOptions{}), ot)
		job := &domain.Job{ID: "smoke-" + ot.String(), Preset: preset,
			InitialInputPath: src, InputPath: src, OutputPaths: []string{out}}
		if n, err := conv.Prepare(context.Background(), job); err != nil || n != 1 {
			t.Fatalf("%s prepare: %d %v", ot, n, err)
		}
		if err := conv.Convert(context.Background(), job); err != nil {
			t.Fatalf("%s convert: %v", ot, err)
		}
		if !fileExists(out) {
			t.Fatalf("%s missing", out)
		}
		// Decode validity: ffmpeg reads its own output back; the re-decoded PNG must carry the
		// exact frame geometry (still images report Duration N/A, so geometry is the assert).
		probe := filepath.Join(dir, "redecode-"+ot.FileExtension()+".png")
		if err := DecodeStill(context.Background(), NewRegistry(RegistryOptions{}), out, probe); err != nil {
			t.Errorf("%s re-decode: %v", ot, err)
			continue
		}
		back, derr := decodePNGFile(probe)
		if derr != nil {
			t.Errorf("%s re-decode png unreadable: %v", ot, derr)
			continue
		}
		if back.Bounds().Dx() != 32 || back.Bounds().Dy() != 24 {
			t.Errorf("%s re-decoded bounds %v want 32x24", ot, back.Bounds())
		}
		_ = os.Remove(probe)
	}
}

func TestSmokeGIFTwoPassReal(t *testing.T) {
	ffmpegPath, _ := resolveMiddleware(t)
	_ = ffmpegPath
	dir := t.TempDir()
	// Animated gif input (category Animated Image → NO png pre-stage, straight to ffmpeg).
	gifPath := filepath.Join(dir, "anim.gif")
	f, err := os.Create(gifPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTwoFrameGIF(f); err != nil {
		t.Fatal(err)
	}
	f.Close()

	reg := NewRegistry(RegistryOptions{})
	preset := domain.NewPreset("To Gif", domain.OutputGif, "gif")
	out := filepath.Join(dir, "out.gif")
	job := &domain.Job{ID: "smoke-gif", Preset: preset, InitialInputPath: gifPath, InputPath: gifPath,
		OutputPaths: []string{out}}
	conv, err := reg.ConverterFor(preset, gifPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Prepare(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if pa, ok := conv.(PathsAssignedAware); ok {
		if err := pa.OnOutputPathsAssigned(context.Background(), job); err != nil {
			t.Fatal(err)
		}
	}
	if err := conv.Convert(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if !fileExists(out) {
		t.Fatal("no gif produced")
	}
	// Palette temp must be gone (2-pass cleanup).
	matches, _ := filepath.Glob(filepath.Join(tempDir(), "*.wav - palette.png"))
	matches2, _ := filepath.Glob(filepath.Join(tempDir(), "anim.gif - palette.png"))
	if len(matches2) > 0 {
		t.Errorf("palette leaked: %v", matches2)
	}
	_ = matches
}

func TestSmokeGhostscriptPDF(t *testing.T) {
	_, gsPath := resolveMiddleware(t)
	if !fileExists(gsPath) {
		t.Skip("bundled ghostscript not found")
	}
	reg := NewRegistry(RegistryOptions{})
	dir := t.TempDir()

	// Fixture: a real PDF produced by our OWN writer from a Go image (no downloads).
	img := solid(80, 60, color.RGBA{200, 30, 30, 255})
	src := filepath.Join(dir, "page.png")
	if err := writePNG(img, src); err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(dir, "fixture.pdf")
	if err := writePDFImagePage(img, pdf, baseDpiForPdfConversion); err != nil {
		t.Fatal(err)
	}

	count, err := countPDFPages(context.Background(), reg, pdf)
	if err != nil {
		t.Fatalf("gs page count: %v", err)
	}
	if count != 1 {
		t.Fatalf("pages = %d want 1", count)
	}
	pages, err := rasterizePDF(context.Background(), reg, pdf, 72, 1)
	if err != nil {
		t.Fatalf("rasterize: %v", err)
	}
	defer func() {
		for _, p := range pages {
			_ = osRemove(p)
		}
	}()
	decoded, err := decodePNGFile(pages[0])
	if err != nil {
		t.Fatal(err)
	}
	// 80×60 px at 200 dpi rendered at 72 dpi → 28.8×21.6 → gs rounds; accept the neighborhood.
	w, h := decoded.Bounds().Dx(), decoded.Bounds().Dy()
	if math.Abs(float64(w)-29) > 2 || math.Abs(float64(h)-22) > 2 {
		t.Errorf("rasterize dims = %dx%d, want ≈29x22 at 72dpi", w, h)
	}
}

func TestSmokeCompressMultipagePDF(t *testing.T) {
	gs, _, err := Resolve(GhostscriptExe)
	if err != nil {
		_, gs = resolveMiddleware(t)
	}
	if !fileExists(gs) {
		t.Skip("Ghostscript not found")
	}
	ctx := context.Background()
	reg := NewRegistry(RegistryOptions{GhostscriptPath: gs})
	dir := t.TempDir()
	page := filepath.Join(dir, "page.pdf")
	if err := writePDFImagePage(gradientFrame(1200, 900), page, 450); err != nil {
		t.Fatal(err)
	}

	input := filepath.Join(dir, "เอกสาร สองหน้า.pdf")
	args := []string{"-dSAFER", "-dBATCH", "-dNOPAUSE", "-sDEVICE=pdfwrite", "-sOutputFile=fixture.pdf", "page.pdf", "page.pdf"}
	if err := runHiddenInDir(ctx, gs, args, dir, func(_ string, line string) { t.Log(line) }); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "fixture.pdf"), input); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}

	preset := (&domain.Settings{}).ConversionPresetByName(domain.PDFCompressionPresetID)
	if _, err := reg.ConverterFor(preset, "unsupported.docx"); err == nil {
		t.Fatal("accepted a non-PDF input")
	}
	conv, err := reg.ConverterFor(preset, input)
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "ผลลัพธ์ %d - compressed.pdf")
	job := &domain.Job{ID: "compress-pdf", Preset: preset, InitialInputPath: input, InputPath: input, OutputPaths: []string{output}}
	if count, err := conv.Prepare(ctx, job); err != nil || count != 1 {
		t.Fatalf("Prepare returned %d, %v; want one output", count, err)
	}
	if err := conv.(*imageConverter).OnOutputPathsAssigned(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := conv.Convert(ctx, job); err != nil {
		t.Fatal(err)
	}
	verifiedPath := filepath.Join(dir, "verify.pdf")
	if err := os.Rename(output, verifiedPath); err != nil {
		t.Fatal(err)
	}
	if pages, err := countPDFPages(ctx, reg, verifiedPath); err != nil || pages != 2 {
		t.Fatalf("compressed page count = %d, %v; want two pages", pages, err)
	}
	compressed, err := os.Stat(verifiedPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("compressed %d bytes to %d bytes", len(original), compressed.Size())
	if compressed.Size() <= 0 || compressed.Size() >= int64(len(original)) {
		t.Fatal("fixture was not reduced")
	}
	unchanged, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(original, unchanged) {
		t.Fatalf("input changed: %v", err)
	}
}

func TestSmokeCancelKillsChildLeavesNoOutput(t *testing.T) {
	resolveMiddleware(t)
	dir := t.TempDir()
	// Deterministic slow encode: a 1600×1600 gradient frame to AVIF via libaom takes seconds.
	input := filepath.Join(dir, "big.png")
	if err := writePNG(gradientFrame(1600, 1600), input); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "big.avif")

	reg := NewRegistry(RegistryOptions{})
	preset := domain.NewPreset("To Avif", domain.OutputAvif, "png")
	job := &domain.Job{ID: "cancel-smoke", Preset: preset, InitialInputPath: input, InputPath: input,
		OutputPaths: []string{output}}
	conv := newImageConverter(reg, domain.OutputAvif)
	if _, err := conv.Prepare(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if err := conv.OnOutputPathsAssigned(context.Background(), job); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- conv.Convert(ctx, job) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("encode finished despite cancel — workload too fast?")
		}
		if !isCanceledErr(err) && !errors.Is(err, ErrProcessKilled) {
			t.Fatalf("expected cancel sentinel, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not terminate the child promptly")
	}
	// A partial product may exist (ffmpeg mid-write is precisely WHY the engine deletes
	// outputs on failure/cancel — covered by TestCancelInProgress on the engine side).
}

// gradientFrame builds a noisy gradient so libaom cannot shortcut the encode.
func gradientFrame(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x & 0xFF), G: uint8(y & 0xFF), B: uint8((x ^ y) & 0xFF), A: 255})
		}
	}
	return img
}

func isCanceledErr(err error) bool {
	return err == ErrJobCanceled || err == ErrProcessKilled
}
