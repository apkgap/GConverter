package converter

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
	xbmp "golang.org/x/image/bmp"
	xtiff "golang.org/x/image/tiff"
)

// asymmetric marks four distinct colors so a rotation loses no ambiguity.
func asymmetric() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255}) // TL
	img.Set(1, 0, color.RGBA{0, 255, 0, 255}) // TR
	return img
}

func eq(img image.Image, x, y int, c color.RGBA) bool {
	r, g, b, a := img.At(x, y).RGBA()
	cr, cg, cb, ca := c.RGBA()
	return r == cr && g == cg && b == cb && a == ca
}

func TestRotate90CCWSign(t *testing.T) {
	// Positive app angles rotate COUNTER-CLOCKWISE (docs/01 §4.1 step 2: Magick gets the
	// NEGATED angle; app semantics == CCW, matching transpose=2 on the video path).
	out := rotateImageCCW(asymmetric(), 90)
	if out.Bounds().Dx() != 1 || out.Bounds().Dy() != 2 {
		t.Fatalf("90° swap failed: %v", out.Bounds())
	}
	// Source TL red → destination bottom-left; source TR green → destination top-left.
	if !eq(out, 0, 1, color.RGBA{255, 0, 0, 255}) {
		t.Error("red TL did not land bottom-left (rotation direction wrong)")
	}
	if !eq(out, 0, 0, color.RGBA{0, 255, 0, 255}) {
		t.Error("green TR did not land top-left")
	}
	// 270° CCW == 90° CW: the 2×1 source becomes 1×2; red (source TL) lands in the TOP cell,
	// green (source TR) in the BOTTOM cell.
	out2 := rotateImageCCW(asymmetric(), 270)
	if !eq(out2, 0, 0, color.RGBA{255, 0, 0, 255}) {
		t.Error("270 red should be top")
	}
	if !eq(out2, 0, 1, color.RGBA{0, 255, 0, 255}) {
		t.Error("270 green should be bottom")
	}
	// 180: both axes flip — green TR → TL, red TL → BR.
	out3 := rotateImageCCW(asymmetric(), 180)
	if !eq(out3, 0, 0, color.RGBA{0, 255, 0, 255}) {
		t.Error("180 green should be top-left")
	}
	if !eq(out3, 1, 0, color.RGBA{255, 0, 0, 255}) {
		t.Error("180 red should be bottom-right")
	}
	// 0 stays.
	out4 := rotateImageCCW(asymmetric(), 0)
	if !eq(out4, 0, 0, color.RGBA{255, 0, 0, 255}) || out4.Bounds().Dx() != 2 {
		t.Error("zero angle must not touch the image")
	}
}

func TestArbitraryAngleGrowsBounds(t *testing.T) {
	src := solid(10, 6, color.RGBA{9, 9, 9, 255})
	out := rotateImageCCW(src, 45)
	w, h := out.Bounds().Dx(), out.Bounds().Dy()
	if w <= 10 || h <= 6 {
		t.Errorf("45° should grow the canvas, got %dx%d", w, h)
	}
	// Corner transparency (Magick rotates onto a transparent background by default).
	if _, _, _, a := out.At(0, 0).RGBA(); a != 0 {
		t.Errorf("corner alpha = %d, want 0", a)
	}
}

func TestGeometryPipelineOrder(t *testing.T) {
	// scale (1.5 of 20×10 → 30×15) → PO2 clamp on min=15 → 8×8 square → max clamp (no-op).
	reg := NewRegistry(RegistryOptions{})
	conv := newImageConverter(reg, domain.OutputPng)
	preset := domain.NewPreset("chain", domain.OutputPng, "png")
	preset.Settings[domain.SettingImageScale] = "1.5"
	preset.Settings[domain.SettingImageClampSizePowerOf2] = "True"
	preset.Settings[domain.SettingImageMaximumSize] = "0"
	img := conv.applyGeometry(preset, solid(20, 10, color.RGBA{1, 2, 3, 255}), false)
	if img.Bounds().Dx() != 8 || img.Bounds().Dy() != 8 {
		t.Errorf("pipeline result %v want 8x8", img.Bounds())
	}
}

func TestGeometryMaxSizeClampIndependentAxes(t *testing.T) {
	reg := NewRegistry(RegistryOptions{})
	conv := newImageConverter(reg, domain.OutputPng)
	preset := domain.NewPreset("chain", domain.OutputPng, "png")
	preset.Settings[domain.SettingImageClampSizePowerOf2] = "False"
	preset.Settings[domain.SettingImageMaximumSize] = "50"
	img := conv.applyGeometry(preset, solid(100, 30, color.RGBA{1, 2, 3, 255}), true)
	// width clamped to 50, height untouched at 30 (per-axis min, §4.1 step 4).
	if img.Bounds().Dx() != 50 || img.Bounds().Dy() != 30 {
		t.Errorf("clamp result %v want 50x30", img.Bounds())
	}
}

func TestRelevanceGatingSkipsMissingKeys(t *testing.T) {
	// An Avif preset (seeds everything) vs a chain PNG preset: the §4.1 guards skip absent keys.
	reg := NewRegistry(RegistryOptions{})
	conv := newImageConverter(reg, domain.OutputJpg)
	preset := &domain.Preset{OutputType: domain.OutputJpg, Settings: domain.PresetSettings{}}
	img := conv.applyGeometry(preset, solid(10, 10, color.RGBA{4, 5, 6, 255}), false)
	if img.Bounds().Dx() != 10 {
		t.Error("empty settings dictionary must not transform")
	}
}

func TestScaleRounding(t *testing.T) {
	// Magick Percentage targets round half-up: 20×10 at 0.25 → 5×3 (10*0.25=2.5→3? rounding
	// of 2.5 goes to 3 via math.Round half-away-from-zero, documented choice).
	out := scaleImage(solid(20, 10, color.RGBA{1, 1, 1, 255}), 0.25)
	if out.Bounds().Dx() != 5 || out.Bounds().Dy() != 3 {
		t.Errorf("0.25 scale = %v", out.Bounds())
	}
}

func TestDecodeNativeRoundTrips(t *testing.T) {
	dir := t.TempDir()
	src := solid(6, 4, color.RGBA{40, 80, 160, 255})
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})

	write := func(name string, enc func(f *os.File) error) string {
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := enc(f); err != nil {
			t.Fatal(err)
		}
		f.Close()
		return p
	}

	cases := []struct {
		file string
		enc  func(f *os.File) error
	}{
		{"a.png", func(f *os.File) error { return png.Encode(f, src) }},
		{"a.bmp", func(f *os.File) error { return xbmp.Encode(f, src) }},
		{"a.tif", func(f *os.File) error {
			return xtiff.Encode(f, src, &xtiff.Options{})
		}},
	}
	for _, c := range cases {
		p := write(c.file, c.enc)
		img, err := decodeNative(p)
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
			continue
		}
		if img.Bounds().Dx() != 6 || img.Bounds().Dy() != 4 {
			t.Errorf("%s: bounds %v", c.file, img.Bounds())
		}
		if !eq(img, 0, 0, color.RGBA{255, 0, 0, 255}) {
			t.Errorf("%s: pixel lost", c.file)
		}
	}
}

func TestDecodeNativeJPEGAndGIF(t *testing.T) {
	dir := t.TempDir()
	src := solid(8, 8, color.RGBA{200, 30, 30, 255})

	jp := filepath.Join(dir, "x.jpg")
	f, _ := os.Create(jp)
	if err := jpeg.Encode(f, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	img, err := decodeNative(jp)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(4, 4).RGBA()
	if r>>8 < 190 || g>>8 > 60 || b>>8 > 60 {
		t.Errorf("jpeg decode drift: %d %d %d", r>>8, g>>8, b>>8)
	}

	// GIF first frame: frame 0 red, frame 1 blue — decodeNative must return frame 0 (§4.1 hint).
	gp := filepath.Join(dir, "x.gif")
	gf, _ := os.Create(gp)
	if err := writeTwoFrameGIF(gf); err != nil {
		t.Fatal(err)
	}
	gf.Close()
	img2, err := decodeNative(gp)
	if err != nil {
		t.Fatal(err)
	}
	if !eq(img2, 0, 0, color.RGBA{255, 0, 0, 255}) {
		t.Errorf("first frame expected red, got %v", img2.At(0, 0))
	}
}

// writeTwoFrameGIF emits a two-frame 2×2 gif (red frame, then blue frame).
func writeTwoFrameGIF(w interface{ Write([]byte) (int, error) }) error {
	pal := []color.Color{color.RGBA{0, 0, 0, 255}, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	frame0 := image.NewPaletted(image.Rect(0, 0, 2, 2), pal)
	for i := range frame0.Pix {
		frame0.Pix[i] = 1 // red
	}
	frame1 := image.NewPaletted(image.Rect(0, 0, 2, 2), pal)
	for i := range frame1.Pix {
		frame1.Pix[i] = 2 // blue
	}
	return gif.EncodeAll(w, &gif.GIF{
		Image: []*image.Paletted{frame0, frame1},
		Delay: []int{10, 10},
	})
}

func TestUnsupportedDeclaredGaps(t *testing.T) {
	reg := NewRegistry(RegistryOptions{})
	conv := newImageConverter(reg, domain.OutputPng)
	for _, ext := range []string{"xcf", "cr2", "dng", "heic", "svg", "nef", "arw", "raf"} {
		err := conv.checkFormatSupport("C:\\x\\file." + ext)
		if err == nil {
			t.Errorf("%s must fail with the declared gap", ext)
			continue
		}
		want := "Unsupported input format '" + ext + "' in this build"
		if err.Error() != want {
			t.Errorf("%s: err = %q want %q", ext, err.Error(), want)
		}
	}
}

func TestUnsupportedOutputFormatText(t *testing.T) {
	reg := NewRegistry(RegistryOptions{})
	conv := newImageConverter(reg, domain.OutputWav) // nonsense for the image backend
	if conv.outputFormatSupported() {
		t.Fatal("Wav must not be image-writable")
	}
	// Exact legacy text: "Unsupported output format 'Wav'."
	err := conv.OnOutputPathsAssigned(context.Background(), &domain.Job{Preset: domain.NewPreset("p", domain.OutputWav)})
	if err == nil || err.Error() != "Unsupported output format 'Wav'." {
		t.Errorf("err = %v", err)
	}
}

func TestConverterForDecisionTree(t *testing.T) {
	reg := NewRegistry(RegistryOptions{})
	cases := []struct {
		ot       domain.OutputType
		in       string
		wantBack string
	}{
		{domain.OutputMp3, `D:\a\b.cda`, "cda"},
		{domain.OutputPng, `D:\a\doc.docx`, "office"},
		{domain.OutputPng, `D:\a\sheet.xls`, "office"},
		{domain.OutputPdf, `D:\a\deck.ppt`, "office"},
		{domain.OutputIco, `D:\a\pic.png`, "ico"},
		{domain.OutputGif, `D:\a\pic.png`, "gif"},
		{domain.OutputPdf, `D:\a\pic.png`, "image"},
		{domain.OutputAvif, `D:\a\pic.png`, "image"},
		{domain.OutputJpg, `D:\a\pic.png`, "image"},
		{domain.OutputWebp, `D:\a\pic.png`, "image"},
		{domain.OutputPng, `D:\a\pic.png`, "image"},
		{domain.OutputMp4, `D:\a\clip.mkv`, "ffmpeg"},
		{domain.OutputAac, `D:\a\s.flac`, "ffmpeg"},
		// Extension beats output type (rules 1-4 first): even an Ico output on a doc goes office.
		{domain.OutputIco, `D:\a\doc.doc`, "office"},
		// OutputNone falls to ffmpeg (rules exhausted) — legacy parity.
		{domain.OutputNone, `D:\a\x.mp4`, "ffmpeg"},
		// Q1 fixed: no extension does NOT crash; falls through to ffmpeg.
		{domain.OutputMp3, `D:\a\noext`, "ffmpeg"},
	}
	for _, c := range cases {
		conv, err := reg.ConverterFor(domain.NewPreset("p", c.ot), c.in)
		if err != nil {
			t.Errorf("%v %s: %v", c.ot, c.in, err)
			continue
		}
		if conv.Name() != c.wantBack {
			t.Errorf("%v of %s: backend %s want %s", c.ot, c.in, conv.Name(), c.wantBack)
		}
	}
}

func TestDecodeStillFormats(t *testing.T) {
	// psd/dds/tga inputs take the ffmpeg decode path; verify dispatch table logic without a
	// real binary (Resolve may legitimately fail in the sandbox — only the routing is asserted).
	reg := NewRegistry(RegistryOptions{})
	conv := newImageConverter(reg, domain.OutputPng)
	// Unsupported-in-Go but ffmpeg-decodable formats must NOT hit the declared-gap error.
	for _, ext := range []string{"psd", "dds", "exr", "tga", "avif", "webp", "tif"} {
		if err := conv.checkFormatSupport("D:\\x\\y." + ext); err != nil {
			t.Errorf(".%s should route to ffmpeg decode, got %v", ext, err)
		}
	}
}

func TestMultiPageProgressFormula(t *testing.T) {
	// alreadyCompleted/pages + sub/(100*pages), §4.1 tail.
	if got := multiPageProgress(1, 4, 50); got != 0.25+0.125 {
		t.Errorf("got %v", got)
	}
	if got := multiPageProgress(0, 1, 0); got != 0 {
		t.Errorf("got %v", got)
	}
	if got := multiPageProgress(3, 4, 100); got != 1.0 {
		t.Errorf("got %v", got)
	}
}

func TestGenerateUniquePathSpec(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.png")
	if got := generateUniquePath(p); got != p {
		t.Errorf("free path must pass through, got %s", got)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := generateUniquePath(p); got != filepath.Join(dir, "out (2).png") {
		t.Errorf("collision → %s", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "out (2).png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := generateUniquePath(p); got != filepath.Join(dir, "out (3).png") {
		t.Errorf("double collision → %s", got)
	}
	// Blacklist counts even when nothing exists on disk.
	free := filepath.Join(dir, "z.png")
	if got := generateUniquePath(free, free); got != filepath.Join(dir, "z (2).png") {
		t.Errorf("blacklist → %s", got)
	}
}

func TestResolveEnvOverrideAndPathExclusion(t *testing.T) {
	dir := t.TempDir()
	// Plant a fake ffmpeg.exe in a PATH dir; step 4 must never pick up ffmpeg.exe (docs/00 §7.6),
	// and with the env override pointing at ANOTHER dir, env wins (step 3 precedes 4).
	pathDir := filepath.Join(dir, "path")
	envDir := filepath.Join(dir, "env")
	must := func(d string) {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must(pathDir)
	must(envDir)
	if err := os.WriteFile(filepath.Join(pathDir, FFmpegExe), []byte{}, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDir, FFmpegExe), []byte{}, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", pathDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(MiddlewareEnvVar, envDir)
	p, src, err := Resolve(FFmpegExe)
	if err != nil {
		t.Fatal(err)
	}
	if src != SourceEnv || p != filepath.Join(envDir, FFmpegExe) {
		t.Errorf("env step must win over PATH: %s %s", p, src)
	}

	// With no env dir, ffmpeg must NOT be found on PATH.
	t.Setenv(MiddlewareEnvVar, filepath.Join(dir, "missing"))
	if _, _, err := Resolve(FFmpegExe); err == nil {
		t.Error("ffmpeg.exe must never resolve from PATH")
	}
}
