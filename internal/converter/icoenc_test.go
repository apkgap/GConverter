package converter

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestIcoFrameSizeBreakpoints(t *testing.T) {
	// docs/00 §7.4: PO2 on min(w,h) via `size=2; while(size*2<=ref) size*=2`, then per-axis
	// maximumSize clamp. (500,320) → 256×256 — the exact case that keeps the legacy ffmpeg
	// muxer under its 256 ceiling.
	cases := []struct {
		w, h         int
		po2          bool
		max          int
		wantW, wantH int
	}{
		{500, 320, true, 256, 256, 256},
		{320, 500, true, 256, 256, 256},
		{255, 255, true, 256, 128, 128},
		{256, 256, true, 256, 256, 256}, // 512 would break: size*2<=256 stops at 256
		{33, 17, true, 256, 16, 16},
		{1, 1, true, 256, 2, 2},       // loop never enters: floor power stays 2 (legacy starts at 2)
		{640, 480, true, 0, 256, 256}, // no max: PO2 of 480 is 256
		{600, 400, false, 256, 256, 256},
		{300, 200, false, 128, 128, 128},
		{300, 200, false, 0, 300, 200}, // clamp disabled with 0
		{100, 100, true, 64, 64, 64},   // PO2 64 then clamped 64 → 64
		{1000, 1000, true, 256, 256, 256},
	}
	for _, c := range cases {
		w, h := IcoFrameSize(c.w, c.h, c.po2, c.max)
		if w != c.wantW || h != c.wantH {
			t.Errorf("IcoFrameSize(%d,%d,%v,%d) = (%d,%d) want (%d,%d)",
				c.w, c.h, c.po2, c.max, w, h, c.wantW, c.wantH)
		}
	}
}

func TestPowerOfTwoFrameSizeMatchesIco(t *testing.T) {
	for _, v := range []int{1, 2, 3, 16, 17, 33, 63, 64, 65, 129, 255, 256, 257, 511, 512} {
		a := PowerOfTwoFrameSize(v, v)
		bw, _ := IcoFrameSize(v, v, true, 0)
		if a != bw {
			t.Errorf("v=%d: pipeline=%d ico=%d", v, a, bw)
		}
	}
}

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestICOEncodeDecodeRoundTrip(t *testing.T) {
	frame := solid(64, 64, color.RGBA{R: 10, G: 120, B: 200, A: 255})
	frame.Set(0, 0, color.RGBA{0, 0, 0, 0}) // alpha pixel must survive
	pngBytes, err := pngEncodeRGBA(frame)
	if err != nil {
		t.Fatal(err)
	}
	ico := IcoEncode(frame, pngBytes)

	// Header contract (docs/00 §7.4).
	if got := binary.LittleEndian.Uint16(ico[0:2]); got != 0 {
		t.Errorf("reserved = %d", got)
	}
	if got := binary.LittleEndian.Uint16(ico[2:4]); got != 1 {
		t.Errorf("type = %d", got)
	}
	if got := binary.LittleEndian.Uint16(ico[4:6]); got != 1 {
		t.Errorf("count = %d", got)
	}
	if ico[6] != 64 || ico[7] != 64 {
		t.Errorf("size bytes = %d,%d", ico[6], ico[7])
	}
	// ICONDIRENTRY occupies file bytes 6..21: planes at +4/6, bitCount at +6/8,
	// bytesInRes at +8/12, imageOffset at +12/16.
	if got := binary.LittleEndian.Uint16(ico[10:12]); got != 1 {
		t.Errorf("planes = %d", got)
	}
	if got := binary.LittleEndian.Uint16(ico[12:14]); got != 32 {
		t.Errorf("bitCount = %d", got)
	}
	if got := binary.LittleEndian.Uint32(ico[14:18]); got != uint32(len(pngBytes)) {
		t.Errorf("bytesInRes = %d want %d", got, len(pngBytes))
	}
	if got := binary.LittleEndian.Uint32(ico[18:22]); got != 22 {
		t.Errorf("imageOffset = %d", got)
	}
	if !bytes.Equal(ico[22:], pngBytes) {
		t.Error("payload mismatch")
	}

	// Decode validity (mandatory gate per the worker brief).
	img, err := decodeICO(bytes.NewReader(ico))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("decoded bounds %v", img.Bounds())
	}
	_, _, _, a0 := img.At(0, 0).RGBA()
	if a0 != 0 {
		t.Errorf("alpha pixel lost: a=%d", a0)
	}
	r, g, b, _ := img.At(32, 32).RGBA()
	if r>>8 != 10 || g>>8 != 120 || b>>8 != 200 {
		t.Errorf("color drift: %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

func TestICOEncode256MapsToZeroByte(t *testing.T) {
	frame := solid(256, 256, color.RGBA{1, 2, 3, 255})
	p, _ := pngEncodeRGBA(frame)
	ico := IcoEncode(frame, p)
	if ico[6] != 0 || ico[7] != 0 {
		t.Errorf("256 must encode as 0, got %d,%d", ico[6], ico[7])
	}
	img, err := decodeICO(bytes.NewReader(ico))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 256 {
		t.Errorf("decoded width %d", img.Bounds().Dx())
	}
}

func TestICODecodeBIRGBDIB(t *testing.T) {
	// Synthetic legacy-style ICO: single 4×2 24bpp BI_RGB DIB with biHeight = 2*2 (XOR + AND
	// mask), exactly the layout docs/01 §4.2 measured from the bundled muxer.
	w, h := 4, 2
	xorStride := ((w * 3) + 3) &^ 3
	maskStride := ((w + 7) / 8) * 4
	size := 40 + xorStride*h + maskStride*h
	dib := make([]byte, size)
	binary.LittleEndian.PutUint32(dib[0:], 40)
	binary.LittleEndian.PutUint32(dib[4:], uint32(w))
	binary.LittleEndian.PutUint32(dib[8:], uint32(2*h)) // XOR + AND
	binary.LittleEndian.PutUint16(dib[12:], 1)          // planes
	binary.LittleEndian.PutUint16(dib[14:], 24)
	binary.LittleEndian.PutUint32(dib[20:], uint32(len(dib)-40))
	// Bottom-up rows: fill with a gradient in BGR.
	for y := 0; y < h; y++ {
		row := 40 + (h-1-y)*xorStride
		for x := 0; x < w; x++ {
			dib[row+x*3+0] = byte(200 - x*10) // B
			dib[row+x*3+1] = byte(100 - y*10) // G
			dib[row+x*3+2] = byte(50 + x*5)   // R
		}
	}
	ico := make([]byte, 22)
	binary.LittleEndian.PutUint16(ico[2:4], 1)   // type
	binary.LittleEndian.PutUint16(ico[4:6], 1)   // count
	ico[6], ico[7] = byte(w), byte(h)            // entry width/height
	binary.LittleEndian.PutUint16(ico[10:12], 1) // planes
	binary.LittleEndian.PutUint16(ico[12:14], 24)
	binary.LittleEndian.PutUint32(ico[14:18], uint32(len(dib)))
	binary.LittleEndian.PutUint32(ico[18:22], 22)
	ico = append(ico, dib...)

	img, err := decodeICO(bytes.NewReader(ico))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		t.Fatalf("DIB size %v", img.Bounds())
	}
	r, g, b, a := img.At(1, 1).RGBA()
	// Bottom-up: logical y=1 lives in physical row h-1-1 = 0, written during the y=1 fill
	// iteration → B=200-1*10=190, G=100-1*10=90, R=50+1*5=55.
	if r>>8 != 55 || g>>8 != 90 || b>>8 != 190 || a>>8 != 255 {
		t.Errorf("pixel = %d,%d,%d,%d want 55,90,190,255", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestICODecodeRejectsGarbage(t *testing.T) {
	if _, err := decodeICO(bytes.NewReader([]byte("not an icon"))); err == nil {
		t.Error("garbage must be rejected")
	}
	if _, err := decodeICO(bytes.NewReader([]byte{})); err == nil {
		t.Error("empty must be rejected")
	}
}

func TestPNGRoundTripPreservesAlpha(t *testing.T) {
	frame := solid(8, 8, color.RGBA{255, 0, 0, 128})
	var buf bytes.Buffer
	if err := png.Encode(&buf, frame); err != nil {
		t.Fatal(err)
	}
	out, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	// png.Decode returns image.NRGBA; RGBA() is PREMULTIPLIED, so the lossless proof is the
	// alpha byte plus zero green/blue.
	_, g, b, a := out.At(0, 0).RGBA()
	if a>>8 != 128 || g != 0 || b != 0 {
		t.Errorf("alpha lost: g=%d b=%d a=%d", g, b, a)
	}
}
