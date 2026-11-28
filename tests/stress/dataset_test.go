//go:build windows

package stress

import (
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/image/bmp"
	_ "golang.org/x/image/webp" // registers image.DecodeConfig for VP8/VP8L/VP8X
)

// Historical UTC timestamp every source file carries (timestamp-clone gate): 2023-05-15T10:30:00Z.
var historical = time.Date(2023, 5, 15, 10, 30, 0, 0, time.UTC)

// Dimensions deliberately include the odd pair 1023x769 (YUV/scale rounding probe).
var dims = [][2]int{{640, 480}, {1920, 1080}, {2560, 1440}, {1023, 769}}

// FileSpec is one generated source image.
type FileSpec struct {
	Path   string
	Width  int
	Height int
	Ext    string // without dot, lowercase
}

// Dataset is the generated tree plus its metadata for assertions.
type Dataset struct {
	Root  string
	Files []FileSpec
}

// GenerateImages builds count valid images below %TEMP% whose names carry Thai Unicode, spaces
// and "(Batch)" parentheses, exactly as prompts/04 § Gate 2 requires:
//
//	<Temp>\ทดสอบแปลงไฟล์ <count> รูป (Batch)\รูปที่_0001 (ต้นฉบับ).png
//
// Formats: png (alpha), jpg, bmp, gif and webp (ffmpeg-encoded — the pure-Go pipeline has no
// WebP encoder, docs/00 § 7.2). LastWriteTime is fixed to the historical UTC instant.
func GenerateImages(count int) (*Dataset, error) {
	tmp := os.TempDir()
	root := filepath.Join(tmp, fmt.Sprintf("ทดสอบแปลงไฟล์ %d รูป (Batch)", count))
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir dataset: %w", err)
	}
	ffmpeg, err := locateBundledFFmpeg()
	if err != nil {
		return nil, err
	}

	exts := formatPlan(count)
	ds := &Dataset{Root: root}
	for i := 0; i < count; i++ {
		ext := exts[i]
		d := dims[i%len(dims)]
		if (ext == "bmp" || ext == "gif") && d[0] > 1100 {
			d = dims[(i+len(dims)-2)%len(dims)] // keep GIF/BMP payloads small; still odd-sized variants
		}
		w, h := d[0], d[1]
		name := fmt.Sprintf("รูปที่_%04d (ต้นฉบับ).%s", i+1, ext)
		path := filepath.Join(root, name)
		img := synthetic(w, h, i)
		if err := writeImage(path, img, ext, ffmpeg); err != nil {
			return nil, fmt.Errorf("write %s: %w", name, err)
		}
		if err := os.Chtimes(path, historical, historical); err != nil {
			return nil, fmt.Errorf("chtimes %s: %w", name, err)
		}
		ds.Files = append(ds.Files, FileSpec{Path: path, Width: w, Height: h, Ext: ext})
	}
	return ds, nil
}

// locateBundledFFmpeg walks up from the test CWD to the workspace sibling layout
// <ancestor>\FileConverter\Middleware\ffmpeg\ffmpeg.exe (the same discovery the built exe uses
// via converter.Resolve step 2 — FC_QA_FFMPEG overrides for CI).
func locateBundledFFmpeg() (string, error) {
	if p := os.Getenv("FC_QA_FFMPEG"); p != "" {
		return p, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for i := 0; i < 6 && dir != ""; i++ {
		cand := filepath.Join(dir, "FileConverter", "Middleware", "ffmpeg", "ffmpeg.exe")
		if st, err := os.Stat(cand); err == nil && st.Size() > 0 {
			return cand, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("bundled ffmpeg.exe not found by ancestor walk (FC_QA_FFMPEG unset)")
}

// formatPlan distributes count files over the five formats: png 180, jpg 130, bmp 90, gif 80,
// webp 70 at count=550 (weights 18/13/9/8/7 of 55; png absorbs the rounding remainder).
func formatPlan(count int) []string {
	parts := []struct {
		ext string
		w   int
	}{
		{"png", 18}, {"jpg", 13}, {"bmp", 9}, {"gif", 8}, {"webp", 7},
	}
	const totalWeight = 55
	n := make([]int, len(parts))
	assigned := 0
	for i, p := range parts {
		n[i] = count * p.w / totalWeight
		assigned += n[i]
	}
	n[0] += count - assigned
	var out []string
	for i, p := range parts {
		for k := 0; k < n[i]; k++ {
			out = append(out, p.ext)
		}
	}
	// Interleave so consecutive files change format (pools hit mixed codepaths).
	buckets := map[string][]string{}
	for _, e := range out {
		buckets[e] = append(buckets[e], e)
	}
	order := []string{"png", "jpg", "webp", "gif", "bmp"}
	shuffled := make([]string, 0, len(out))
	for len(shuffled) < len(out) {
		for _, e := range order {
			if len(buckets[e]) > 0 {
				shuffled = append(shuffled, buckets[e][0])
				buckets[e] = buckets[e][1:]
			}
		}
	}
	return shuffled
}

// synthetic paints a deterministic gradient with an alpha ramp (PNG keeps alpha; JPEG/BMP flatten,
// GIF quantizes, WebP encodes RGBA).
func synthetic(w, h, seed int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	stride := img.Stride
	for y := 0; y < h; y++ {
		row := img.Pix[y*stride : y*stride+4*w]
		for x := 0; x < w; x++ {
			row[4*x+0] = uint8((x*7 + seed*11) & 0xFF)
			row[4*x+1] = uint8((y*13 + seed*3) & 0xFF)
			row[4*x+2] = uint8((x + y + seed) & 0xFF)
			row[4*x+3] = uint8(((x ^ y) + seed*17) | 0xC0)
		}
	}
	return img
}

func writeImage(path string, img image.Image, ext string, ffmpeg string) error {
	switch ext {
	case "webp":
		// The bundled ffmpeg is the only WebP encoder here (docs/00 § 7.2).
		tmpPng := path + ".gen.png"
		f, err := os.Create(tmpPng)
		if err != nil {
			return err
		}
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(f, img); err != nil {
			f.Close()
			os.Remove(tmpPng)
			return err
		}
		f.Close()
		defer os.Remove(tmpPng)
		cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
			"-i", tmpPng, "-c:v", "libwebp", "-quality", "70", path)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ffmpeg webp: %v: %s", err, firstLineOf(string(out)))
		}
		return nil
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	switch ext {
	case "png":
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		err = enc.Encode(f, img)
	case "jpg":
		err = jpeg.Encode(f, img, &jpeg.Options{Quality: 85})
	case "bmp":
		err = bmp.Encode(f, img)
	case "gif":
		err = gif.Encode(f, img, nil)
	default:
		f.Close()
		return fmt.Errorf("unsupported gen format %q", ext)
	}
	cerr := f.Close()
	if err != nil {
		return err
	}
	return cerr
}

// Paths returns the dataset input paths in generation order.
func (d *Dataset) Paths() []string {
	out := make([]string, len(d.Files))
	for i, f := range d.Files {
		out[i] = f.Path
	}
	return out
}
