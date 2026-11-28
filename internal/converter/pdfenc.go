package converter

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"strconv"
	"strings"
)

// pdfenc.go — the hand-rolled minimal PDF writer for image→pdf (docs/00 §7.2 locked decision:
// "image→pdf wraps each page through a hand-rolled minimal PDF writer (internal/converter/
// pdfenc.go: 1 page, /XObject image, 200 dpi box)").
//
// The legacy wrote each page through Magick.NET with image.Density = 200 dpi
// (ConversionJob_ImageMagick.cs:234-237, docs/01 §4.1 write table) and Magick's pdf write embeds
// the raster as a JPEG-compressed /XObject (DCTDecode) at quality 90 by default; the Go writer
// reproduces that shape: catalog/pages/page/8-bit DeviceRGB image xobject/content stream, one
// page per document (pdf→pdf chains one DOCUMENT per source page, matching the legacy
// "one output file per page" behavior).

// writePDFImagePage writes a single-page PDF embedding img at the given DPI.
func writePDFImagePage(img image.Image, path string, dpi float64) error {
	if dpi <= 0 {
		dpi = baseDpiForPdfConversion
	}

	// Normalize to RGB (PDF DeviceRGB) and embed as DCTDecode — the Magick-era default.
	rgb := toRGBA(img)
	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, rgb, &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	imgBytes := jpegBuf.Bytes()

	b := img.Bounds()
	pxW, pxH := b.Dx(), b.Dy()
	if pxW <= 0 || pxH <= 0 {
		return fmt.Errorf("cannot write a PDF page for an empty image")
	}
	ptW := float64(pxW) * 72.0 / dpi
	ptH := float64(pxH) * 72.0 / dpi

	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := out.WriteString("%PDF-1.4\n%\xC3\xA4\xC3\xBC\xC3\xB6\xC3\x9F\n"); err != nil {
		return err
	}

	offsets := make([]int64, 6) // object numbers 1..5

	writeObj := func(num int, body string) error {
		offsets[num] = offsetOf(out)
		_, err := fmt.Fprintf(out, "%d 0 obj\n%s\nendobj\n", num, body)
		return err
	}

	// 1 — Catalog
	if err := writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>"); err != nil {
		return err
	}
	// 2 — Pages
	if err := writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"); err != nil {
		return err
	}
	// 3 — Page
	page := fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] "+
		"/Resources << /XObject << /Im0 4 0 R >> /ProcSet [/PDF /ImageC] >> /Contents 5 0 R >>",
		formatPDFFloat(ptW), formatPDFFloat(ptH))
	if err := writeObj(3, page); err != nil {
		return err
	}
	// 4 — Image XObject (stream)
	offsets[4] = offsetOf(out)
	streamDict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d "+
		"/ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>",
		pxW, pxH, len(imgBytes))
	if _, err := fmt.Fprintf(out, "4 0 obj\n%s\nstream\n", streamDict); err != nil {
		return err
	}
	if _, err := out.Write(imgBytes); err != nil {
		return err
	}
	if _, err := out.WriteString("\nendstream\nendobj\n"); err != nil {
		return err
	}
	// 5 — Content stream: draw the xobject filling the page box.
	content := fmt.Sprintf("q %s 0 0 %s 0 0 cm /Im0 Do Q", formatPDFFloat(ptW), formatPDFFloat(ptH))
	offsets[5] = offsetOf(out)
	if _, err := fmt.Fprintf(out, "5 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n",
		len(content), content); err != nil {
		return err
	}

	// xref
	xrefStart := offsetOf(out)
	if _, err := out.WriteString("xref\n0 6\n"); err != nil {
		return err
	}
	if _, err := out.WriteString("0000000000 65535 f \n"); err != nil {
		return err
	}
	for i := 1; i <= 5; i++ {
		if _, err := fmt.Fprintf(out, "%010d 00000 n \n", offsets[i]); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(out, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefStart); err != nil {
		return err
	}
	return nil
}

// toRGBA converts (or passes through) any image to *image.RGBA.
func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// formatPDFFloat prints a float the way PDF viewers expect: plain decimal, ≤3 fraction digits.
func formatPDFFloat(v float64) string {
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = trimTrailingZeros(s)
	return s
}

func trimTrailingZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	i := len(s)
	for i > 0 && s[i-1] == '0' {
		i--
	}
	if i > 0 && s[i-1] == '.' {
		i--
	}
	return s[:i]
}

// offsetOf reports the current write position of an *os.File.
func offsetOf(f *os.File) int64 {
	pos, err := f.Seek(0, 1)
	if err != nil {
		return 0
	}
	return pos
}
