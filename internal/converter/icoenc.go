package converter

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
)

// ---- geometry (docs/00 §7.4, identical to docs/01 §4.1 steps 3-4) ----

// IcoFrameSize reproduces ConversionJob_ImageMagick.cs:186-216 in order:
//  1. referenceSize = min(width, height); size = 2; while (size*2 <= referenceSize) size *= 2;
//     → square size × size (only when clampPowerOf2)
//  2. then clamp each axis to maximumSize independently.
//
// min(500,320)=320 → PO2 256 → min(256,256) = 256×256. The ≤256 cap is LOAD-BEARING: legacy's
// ffmpeg ico muxer hard-rejects anything larger (docs/01 §4.2 probe table), which is exactly why
// the ICO chain sets ImageClampSizePowerOf2=True + ImageMaximumSize=256
// (domain.IcoChainedOverrides).
func IcoFrameSize(width, height int, clampPowerOf2 bool, maximumSize int) (w, h int) {
	w, h = width, height
	if clampPowerOf2 {
		reference := w
		if h < reference {
			reference = h
		}
		size := 2
		for size*2 <= reference {
			size *= 2
		}
		w, h = size, size
	}
	if maximumSize > 0 {
		if w > maximumSize {
			w = maximumSize
		}
		if h > maximumSize {
			h = maximumSize
		}
	}
	return w, h
}

// ---- container (docs/00 §7.4, locked contract) ----

// IcoEncode writes a valid .ico file:
//
//	ICONDIR       : u16 reserved=0, u16 type=1, u16 count=1
//	ICONDIRENTRY  : u8 width (0 == 256), u8 height (0 == 256), u8 colorCount=0, u8 reserved=0,
//	                u16 planes=1, u16 bitCount=32, u32 bytesInRes, u32 imageOffset=22
//	payload       : the PNG bytes produced by image/png from the clamped RGBA frame.
//
// Deviation note (auditors, docs/01 §4.2): File Converter 2.2.0's ffmpeg 8.0.1 writes a BI_RGB
// DIB here. PNG-in-ICO is the modern, Explorer-supported encoding (identical 32-bit + alpha
// semantics, ~5-10x smaller file), and the Go port has no ImageMagick to reproduce the Magick-era
// byte layout. QA gate: the produced icon must thumbnail correctly in Explorer and
// `ffprobe -show_streams out.ico` must report one 32-bit frame of the clamped size.
//
// rgba is kept in the signature per the frozen §7.4 snippet (the frame header values derive from
// its dimensions); pngBytes is the encoded payload.
//
// Exported as IcoEncode rather than the snippet's bare `Encode`: `Encode` is not in the
// docs/00 §16 frozen identifier index and a package-level `converter.Encode` would be a
// namespace collision risk (BUILDLOG_B deviation 3).
func IcoEncode(rgba *image.RGBA, pngBytes []byte) []byte {
	w, h := 0, 0
	if rgba != nil {
		b := rgba.Bounds()
		w, h = b.Dx(), b.Dy()
	}
	buf := make([]byte, 0, 22+len(pngBytes))

	// ICONDIR
	var dir [6]byte
	binary.LittleEndian.PutUint16(dir[2:4], 1) // type = icon
	binary.LittleEndian.PutUint16(dir[4:6], 1) // count = 1 (single entry, legacy parity §4.2)
	buf = append(buf, dir[:]...)

	// ICONDIRENTRY
	var e [16]byte
	e[0] = icoSizeByte(w)
	e[1] = icoSizeByte(h)
	e[2] = 0                                  // color count
	e[3] = 0                                  // reserved
	binary.LittleEndian.PutUint16(e[4:6], 1)  // planes = 1 (as measured in the probe table)
	binary.LittleEndian.PutUint16(e[6:8], 32) // bitCount = 32 (RGBA semantics)
	binary.LittleEndian.PutUint32(e[8:12], uint32(len(pngBytes)))
	binary.LittleEndian.PutUint32(e[12:16], 22) // imageOffset = sizeof(ICONDIR)+sizeof(ICONDIRENTRY)
	buf = append(buf, e[:]...)

	return append(buf, pngBytes...)
}

// icoSizeByte encodes 256 as 0 and sizes > 256 as the max byte (the container cannot express
// them — the frame size pipeline keeps us at ≤256 anyway, docs/01 §4.2).
func icoSizeByte(v int) byte {
	if v >= 256 {
		return 0
	}
	return byte(v)
}

// ---- ICO input decoding (ICO is a legal Image-category input: docs/01 §1.4 line 75) ----

// ErrInvalidICO marks a byte stream that is not a parseable .ico file.
var ErrInvalidICO = errors.New("invalid ICO file")

// decodeICO reads the best (largest) frame from an ICO stream. PNG-compressed entries decode via
// the stdlib; BI_RGB DIB entries (what the legacy ffmpeg muxer actually writes, docs/01 §4.2)
// decode through the minimal header-aware reader below.
func decodeICO(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(data) < 6 {
		return nil, ErrInvalidICO
	}
	if binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
		return nil, ErrInvalidICO
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 || 6+count*16 > len(data) {
		return nil, ErrInvalidICO
	}

	best := -1
	var bestImg image.Image
	var bestPixels int
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		imgOff := int(binary.LittleEndian.Uint32(data[off+12:]))
		size := int(binary.LittleEndian.Uint32(data[off+8:]))
		if imgOff < 0 || imgOff+size > len(data) || size == 0 {
			continue
		}
		payload := data[imgOff : imgOff+size]

		var img image.Image
		var derr error
		if bytes.HasPrefix(payload, []byte{0x89, 'P', 'N', 'G'}) {
			img, derr = png.Decode(bytes.NewReader(payload))
		} else {
			img, derr = decodeDIB(payload, w, h)
		}
		if derr != nil {
			// Skip a broken entry, but fail the file if NOTHING decodes (checked at the end).
			continue
		}
		if pixels := w * h; img != nil && pixels > bestPixels {
			bestPixels = pixels
			best = i
			bestImg = img
		}
	}
	if best < 0 || bestImg == nil {
		return nil, ErrInvalidICO
	}
	return bestImg, nil
}

// decodeDIB reads a BITMAPINFOHEADER-based DIB payload (BI_RGB only — the compression the
// legacy muxer writes; everything else is rejected). biHeight equals 2×height (XOR + AND mask)
// in icon payloads (§4.2 probe), or the plain height in plain BMPs; both forms are handled.
func decodeDIB(payload []byte, declaredW, declaredH int) (image.Image, error) {
	if len(payload) < 40 {
		return nil, ErrInvalidICO
	}
	if binary.LittleEndian.Uint32(payload[0:4]) != 40 {
		return nil, ErrInvalidICO // only the 40-byte BITMAPINFOHEADER of the audited layout
	}
	w := int(int32(binary.LittleEndian.Uint32(payload[4:8])))
	hField := int(int32(binary.LittleEndian.Uint32(payload[8:12])))
	bpp := binary.LittleEndian.Uint16(payload[14:16])
	compression := binary.LittleEndian.Uint32(payload[16:20])
	if compression != 0 {
		return nil, ErrInvalidICO // BI_RGB only (docs/01 §4.2 audited reality)
	}
	if bpp != 24 && bpp != 32 {
		return nil, ErrInvalidICO
	}
	bottomUp := hField > 0
	h := hField
	if bottomUp {
		// The XOR image occupies half the field when the AND mask follows (h == 2*height).
		h = hField
		if 40+xorStride(w, bpp)*h > len(payload) {
			h = hField / 2
		}
	} else {
		h = -hField
	}
	if w <= 0 || h <= 0 {
		return nil, ErrInvalidICO
	}
	stride := xorStride(w, bpp)
	need := 40 + stride*h
	if declaredH > 0 && h > declaredH {
		h = declaredH
		need = 40 + stride*h
	}
	if len(payload) < need {
		return nil, ErrInvalidICO
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		// BMP rows are bottom-up unless the header says otherwise.
		row := 40 + (h-1-y)*stride
		if !bottomUp {
			row = 40 + y*stride
		}
		for x := 0; x < w; x++ {
			i := row + x*int(bpp/8)
			b, g, r := payload[i], payload[i+1], payload[i+2]
			a := uint8(255)
			if bpp == 32 {
				a = payload[i+3]
			}
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: a})
		}
	}
	return img, nil
}

// xorStride is the 4-byte-aligned BMP row length.
func xorStride(w int, bpp uint16) int {
	row := w * int(bpp) / 8
	return (row + 3) & ^3
}

// pngEncodeRGBA is the shared PNG encode used by the ICO writer path (BestCompression — the
// locked PNG parity knob, docs/00 §7.2).
func pngEncodeRGBA(rgba *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	enc := &png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, rgba); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
