package converter

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
)

// ---- golden argument builder (B1) ----------------------------------------------------------

func TestBuildBatchStillArgsGolden3Files(t *testing.T) {
	pairs := []batchPair{
		{In: `C:\Tem\รูปที่_0001 (ต้นฉบับ).intermediate.png`, Out: `C:\Out\รูปที่_0001 (ต้นฉบับ).webp`},
		{In: `C:\Tem\b.png`, Out: `C:\Out\b.webp`},
		{In: `C:\Tem\c.png`, Out: `C:\Out\c.webp`},
	}
	enc := `-c:v libwebp -quality 40`
	got := BuildBatchStillArgs(pairs, enc)
	want := `-n -progress pipe:1` +
		` -i "C:\Tem\รูปที่_0001 (ต้นฉบับ).intermediate.png" -map 0:v -c:v libwebp -quality 40 "C:\Out\รูปที่_0001 (ต้นฉบับ).webp"` +
		` -i "C:\Tem\b.png" -map 1:v -c:v libwebp -quality 40 "C:\Out\b.webp"` +
		` -i "C:\Tem\c.png" -map 2:v -c:v libwebp -quality 40 "C:\Out\c.webp"`
	if got != want {
		t.Fatalf("golden mismatch:\ngot  %s\nwant %s", got, want)
	}
	// The tokenizer must round-trip it into the exact argv ffmpeg needs (quoted paths with
	// spaces/parens/Thai survive as single tokens).
	argv, err := Argv(got)
	if err != nil {
		t.Fatalf("Argv: %v", err)
	}
	wantArgv := []string{"-n", "-progress", "pipe:1",
		"-i", `C:\Tem\รูปที่_0001 (ต้นฉบับ).intermediate.png`, "-map", "0:v",
		"-c:v", "libwebp", "-quality", "40", `C:\Out\รูปที่_0001 (ต้นฉบับ).webp`,
		"-i", `C:\Tem\b.png`, "-map", "1:v", "-c:v", "libwebp", "-quality", "40", `C:\Out\b.webp`,
		"-i", `C:\Tem\c.png`, "-map", "2:v", "-c:v", "libwebp", "-quality", "40", `C:\Out\c.webp`}
	if len(argv) != len(wantArgv) {
		t.Fatalf("argv len %d want %d: %v", len(argv), len(wantArgv), argv)
	}
	for i := range argv {
		if argv[i] != wantArgv[i] {
			t.Fatalf("argv[%d] = %q want %q", i, argv[i], wantArgv[i])
		}
	}
}

func TestBuildBatchStillArgsAvif(t *testing.T) {
	enc := batchEncoderArgs(&domain.Preset{Settings: map[string]string{domain.SettingImageQuality: "50"}},
		domain.OutputAvif)
	if enc != `-c:v libaom-av1 -b:v 0 -still-picture 1 -crf 32` {
		t.Fatalf("avif encoder args drifted: %s", enc)
	}
	line := BuildBatchStillArgs([]batchPair{{In: "a.png", Out: "a.avif"}}, enc)
	if !strings.HasPrefix(line, baseArgs+" ") || !strings.Contains(line, "-map 0:v "+enc) {
		t.Fatalf("unexpected line: %s", line)
	}
}

// ---- chunker limits (B1) --------------------------------------------------------------------

func TestChunkBatchPairsMaxFiles(t *testing.T) {
	pairs := make([]batchPair, 0, 30)
	for i := 0; i < 30; i++ {
		pairs = append(pairs, batchPair{In: "in.png", Out: "out.webp"})
	}
	chunks := ChunkBatchPairs(pairs, `-c:v libwebp -quality 40`, 25, 7000)
	if len(chunks) != 2 || len(chunks[0]) != 25 || len(chunks[1]) != 5 {
		t.Fatalf("file-count chunking broken: %d chunks sizes %d/%d",
			len(chunks), len(chunks[0]), len(chunks[1]))
	}
	// map indices restart per chunk (each chunk is its own process)
	if strings.Contains(BuildBatchStillArgs(chunks[1], `-c:v libwebp -quality 40`), "-map 5:v") {
		t.Fatal("chunk map indices must restart at 0")
	}
}

func TestChunkBatchPairsCharBudget(t *testing.T) {
	long := strings.Repeat("路", 1400) // 4200 bytes, two long names per pair segment
	pairs := []batchPair{
		{In: long + ".png", Out: long + ".webp"},
		{In: long + "b.png", Out: long + "b.webp"},
		{In: long + "c.png", Out: long + "c.webp"},
	}
	chunks := ChunkBatchPairs(pairs, `-c:v libwebp -quality 40`, 25, 7000)
	if len(chunks) != 3 {
		t.Fatalf("char budget must split every oversized pair: %d chunks", len(chunks))
	}
	for _, ch := range chunks[1:] {
		if len(BuildBatchStillArgs(ch, `-c:v libwebp -quality 40`)) > 7000 && len(ch) > 1 {
			t.Fatalf("multi-pair chunk exceeds the char budget")
		}
	}
}

func TestChunkBatchPairsMixedBudgetKeepsOrder(t *testing.T) {
	pairs := make([]batchPair, 0, 60)
	for i := 0; i < 60; i++ {
		pairs = append(pairs, batchPair{In: strings.Repeat("p", 120) + ".png", Out: "o.webp"})
	}
	chunks := ChunkBatchPairs(pairs, `-c:v libwebp -quality 40`, 25, 7000)
	flat := make([]batchPair, 0, 60)
	var total int
	for _, ch := range chunks {
		if len(ch) > 25 {
			t.Fatalf("chunk over the file cap: %d", len(ch))
		}
		if len(ch) > 1 && len(BuildBatchStillArgs(ch, `-c:v libwebp -quality 40`)) > 7000 {
			t.Fatalf("multi-pair chunk over the char cap")
		}
		flat = append(flat, ch...)
		total += len(ch)
	}
	if total != 60 {
		t.Fatalf("pairs lost: %d", total)
	}
	for i := range pairs {
		if flat[i] != pairs[i] {
			t.Fatalf("order broken at %d", i)
		}
	}
}

// ---- batch key rules (B1) --------------------------------------------------------------------

func TestImageBatchKeyRules(t *testing.T) {
	reg := NewRegistry(RegistryOptions{})
	webp, _ := reg.ConverterFor(&domain.Preset{OutputType: domain.OutputWebp}, "a.png")
	conv, ok := webp.(BatchConverter)
	if !ok {
		t.Fatal("imageConverter must declare BatchConverter")
	}
	mk := func(ot domain.OutputType, quality string, input string, slots int) *domain.Job {
		paths := make([]string, slots)
		for i := range paths {
			paths[i] = "out.bin"
		}
		return &domain.Job{
			Preset:      &domain.Preset{FullName: "To X", Settings: map[string]string{domain.SettingImageQuality: quality}},
			InputPath:   input,
			OutputPaths: paths,
		}
	}
	if k := conv.BatchKey(mk(domain.OutputWebp, "40", "a.png", 1)); k == "" {
		t.Fatal("single-slot webp job must be batchable")
	}
	k1 := conv.BatchKey(mk(domain.OutputWebp, "40", "a.png", 1))
	k2 := conv.BatchKey(mk(domain.OutputWebp, "40", "b.jpg", 1))
	if k1 != k2 {
		t.Fatalf("same-quality webp jobs must share a key: %q vs %q", k1, k2)
	}
	k3 := conv.BatchKey(mk(domain.OutputWebp, "70", "a.png", 1))
	if k1 == k3 {
		t.Fatal("different quality ⇒ different encoder args ⇒ different key")
	}
	if k := conv.BatchKey(mk(domain.OutputWebp, "40", "a.pdf", 1)); k != "" {
		t.Fatalf("PDF input must stay on the classic multi-page path, got %q", k)
	}
	if k := conv.BatchKey(mk(domain.OutputWebp, "40", "a.png", 2)); k != "" {
		t.Fatalf("multi-slot jobs must not batch, got %q", k)
	}
	if k := conv.BatchKey(mk(domain.OutputWebp, "40", "a.xcf", 1)); k != "" {
		t.Fatalf("declared-gap formats must not batch, got %q", k)
	}

	jpg, _ := reg.ConverterFor(&domain.Preset{OutputType: domain.OutputJpg}, "a.png")
	if bc, isBatch := jpg.(BatchConverter); isBatch && bc.BatchKey(mk(domain.OutputJpg, "90", "a.png", 1)) != "" {
		t.Fatal("Jpg (pure-Go encode, no ffmpeg) must never batch")
	}
	av, _ := reg.ConverterFor(&domain.Preset{OutputType: domain.OutputAvif}, "a.png")
	if ac, ok := av.(BatchConverter); !ok || ac.BatchKey(mk(domain.OutputAvif, "50", "a.png", 1)) == "" {
		t.Fatal("Avif must batch like Webp")
	}
}

func TestBatchEncoderArgsParity(t *testing.T) {
	// The webp/avif strings must be EXACTLY what the single-file writeImage renders (docs/00 §7.3).
	webp := batchEncoderArgs(&domain.Preset{Settings: map[string]string{domain.SettingImageQuality: "40"}},
		domain.OutputWebp)
	if webp != `-c:v libwebp -quality 40` {
		t.Fatalf("webp args drifted: %s", webp)
	}
	if got := batchEncoderArgs(&domain.Preset{Settings: map[string]string{}}, domain.OutputPng); got != "" {
		t.Fatalf("non-ffmpeg outputs must yield no batch args: %s", got)
	}
}

// ---- B2 geometry scratch pool ----------------------------------------------------------------

func TestApplyGeometryTrackedPoolOwnership(t *testing.T) {
	c := &imageConverter{reg: NewRegistry(RegistryOptions{}), outputType: domain.OutputPng}
	src := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 9, A: 255})
		}
	}
	plain := c.applyGeometry(&domain.Preset{Settings: map[string]string{
		domain.SettingImageScale: "0.5", domain.SettingImageRotation: "90",
	}}, src, false)
	tracked, owned := c.applyGeometryTracked(&domain.Preset{Settings: map[string]string{
		domain.SettingImageScale: "0.5", domain.SettingImageRotation: "90",
	}}, src, false)
	if owned == nil {
		t.Fatal("scaled+rotated result must be pool-owned")
	}
	if !sameImage(tracked, plain) {
		t.Fatal("tracked chain drifted from the plain chain")
	}
	if bounds := tracked.Bounds(); bounds.Dx() != 24 || bounds.Dy() != 32 {
		t.Fatalf("geometry result %v", bounds)
	}
	releaseRGBA(owned)
	// Re-acquire must serve a reused buffer (same backing array capacity class) and a fresh
	// full write must still produce identical pixels (no stale-data hazard).
	again, owned2 := c.applyGeometryTracked(&domain.Preset{Settings: map[string]string{
		domain.SettingImageScale: "0.5", domain.SettingImageRotation: "90",
	}}, src, false)
	if !sameImage(again, plain) {
		t.Fatal("recycled buffer produced different pixels (stale data hazard)")
	}
	if owned2 != nil {
		releaseRGBA(owned2)
	}
	// No-geometry preset keeps the caller's image unowned.
	out, unowned := c.applyGeometryTracked(&domain.Preset{}, src, false)
	if unowned != nil {
		t.Fatal("decoder-owned image must never be adopted")
	}
	if out != image.Image(src) {
		t.Fatal("no-op chain must return the input image unchanged")
	}
}

// sameImage is a local pixel-compare (image.Equal is stdlib only since Go 1.23; the module
// pins the go 1.22.0 toolchain semantics so the helper stays explicit).
func sameImage(a, b image.Image) bool {
	if !a.Bounds().Eq(b.Bounds()) {
		return false
	}
	r := a.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			ar, ag, ab, aa := a.At(x, y).RGBA()
			br, bg, bb, ba := b.At(x, y).RGBA()
			if ar != br || ag != bg || ab != bb || aa != ba {
				return false
			}
		}
	}
	return true
}
