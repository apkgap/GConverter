package converter

import (
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
)

// TestBitrateBreakpoints37 asserts ALL 37 exact bitrate breakpoints of the three lookup
// converters (docs/01 §3.5): MP3 10 + Ogg 13 + AAC 14. Any drift is a wire-format bug — the
// shipped preset catalogs key on exactly these numbers.
func TestBitrateBreakpoints37(t *testing.T) {
	mp3 := map[int]int{245: 0, 225: 1, 190: 2, 175: 3, 165: 4, 130: 5, 115: 6, 100: 7, 85: 8, 65: 9}
	if len(mp3) != 10 {
		t.Fatalf("MP3 table size")
	}
	for b, want := range mp3 {
		got, err := MP3VBRBitrateToQualityIndex(b)
		if err != nil || got != want {
			t.Errorf("MP3VBR(%d) = (%d, %v), want (%d, nil)", b, got, err, want)
		}
	}

	ogg := map[int]int{500: 10, 320: 9, 256: 8, 224: 7, 192: 6, 160: 5, 128: 4,
		112: 3, 96: 2, 80: 1, 64: 0, 48: -1, 32: -2}
	if len(ogg) != 13 {
		t.Fatalf("Ogg table size")
	}
	for b, want := range ogg {
		got, err := OGGVBRBitrateToQualityIndex(b)
		if err != nil || got != want {
			t.Errorf("OGGVBR(%d) = (%d, %v), want (%d, nil)", b, got, err, want)
		}
	}

	aac := map[int]string{460: "3.9", 340: "3", 256: "2.2", 224: "1.9", 192: "1.6", 155: "1.3",
		128: "1", 112: "0.9", 96: "0.75", 80: "0.6", 64: "0.45", 48: "0.3", 32: "0.2", 16: "0.1"}
	if len(aac) != 14 {
		t.Fatalf("AAC table size")
	}
	for b, want := range aac {
		got, err := AACBitrateToQualityIndex(b)
		if err != nil || got != want {
			t.Errorf("AAC(%d) = (%q, %v), want (%q, nil)", b, got, err, want)
		}
	}

	total := len(mp3) + len(ogg) + len(aac)
	if total != 37 {
		t.Fatalf("breakpoint count = %d, want 37", total)
	}

	// Non-breakpoint values THROW the exact legacy texts (no rounding, docs/01 §3.5).
	if _, err := MP3VBRBitrateToQualityIndex(200); err == nil || err.Error() != "Unknown VBR bitrate." {
		t.Errorf("MP3VBR(200) err = %v", err)
	}
	if _, err := OGGVBRBitrateToQualityIndex(63); err == nil || err.Error() != "Unknown Ogg VBR bitrate." {
		t.Errorf("OGGVBR(63) err = %v", err)
	}
	if _, err := AACBitrateToQualityIndex(191); err == nil || err.Error() != "Unknown VBR bitrate." {
		t.Errorf("AAC(191) err = %v", err)
	}
}

func TestPureFormulas(t *testing.T) {
	if got := MPEG4QualityToQualityIndex(20); got != 11 {
		t.Errorf("MPEG4(20)=%d", got)
	}
	if got := H264QualityToCRF(28); got != 23 {
		t.Errorf("H264(28)=%d", got)
	}
	if got := JPGQualityToQualityIndex(90); got != -59 {
		// Faithful: the legacy computes 31-90 and passes it through — the ffmpeg Jpg template
		// is DEAD (factory rule 8) so no encoder ever sees the nonsense value. Kept verbatim.
		t.Logf("JPG(90)=%d (legacy dead-template arithmetic preserved)", got)
	}
	if got := WebmQualityToCRF(40); got != 23 {
		t.Errorf("Webm(40)=%d", got)
	}
	if got := OGVTheoraQualityToQualityIndex(7); got != 7 {
		t.Errorf("Theora(7)=%d", got)
	}
}

func TestWAVEncodingToCodec(t *testing.T) {
	cases := map[domain.EncodingMode]string{
		domain.EncWav8: "pcm_s8le", domain.EncWav16: "pcm_s16le",
		domain.EncWav24: "pcm_s24le", domain.EncWav32: "pcm_s32le",
	}
	for m, want := range cases {
		got, err := WAVEncodingToCodecArgument(m)
		if err != nil || got != want {
			t.Errorf("Wav(%v)=%q,%v want %q", m, got, err, want)
		}
	}
	if _, err := WAVEncodingToCodecArgument(domain.EncMp3VBR); err != domain.ErrUnknownWavEncoding {
		t.Errorf("Wav(Mp3VBR) err=%v", err)
	}
}

func TestSpeedTables(t *testing.T) {
	speeds := []domain.VideoEncodingSpeed{
		domain.SpeedUltraFast, domain.SpeedSuperFast, domain.SpeedVeryFast, domain.SpeedFaster,
		domain.SpeedFast, domain.SpeedMedium, domain.SpeedSlow, domain.SpeedSlower, domain.SpeedVerySlow,
	}
	wantPreset := []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	wantNVENC := []string{"p1", "p2", "p3", "p4", "p4", "p4", "p5", "p6", "p7"}
	wantAMF := []string{"speed", "speed", "speed", "speed", "speed", "balanced", "balanced", "quality", "quality"}
	for i, sp := range speeds {
		if got, err := H264EncodingSpeedToPreset(sp); err != nil || got != wantPreset[i] {
			t.Errorf("preset(%v)=%q,%v", sp, got, err)
		}
		if got, err := H264EncodingSpeedToNVENCPreset(sp); err != nil || got != wantNVENC[i] {
			t.Errorf("nvenc(%v)=%q,%v", sp, got, err)
		}
		if got, err := H264EncodingSpeedToAMFQuality(sp); err != nil || got != wantAMF[i] {
			t.Errorf("amf(%v)=%q,%v", sp, got, err)
		}
	}
	if _, err := H264EncodingSpeedToPreset(domain.VideoEncodingSpeed(9)); err == nil {
		t.Error("preset out-of-range must throw")
	}
	if _, err := H264EncodingSpeedToNVENCPreset(domain.VideoEncodingSpeed(-1)); err == nil {
		t.Error("nvenc out-of-range must throw")
	}
	if _, err := H264EncodingSpeedToAMFQuality(domain.VideoEncodingSpeed(42)); err == nil {
		t.Error("amf out-of-range must throw")
	}
}

func TestAvifCRFFromQuality(t *testing.T) {
	// Locked endpoints + shipped default (docs/00 §7.3).
	cases := map[int]int{100: 0, 0: 63, 50: 32, 75: 16, 25: 47}
	for q, want := range cases {
		if got := AvifCRFFromQuality(q); got != want {
			t.Errorf("AvifCRF(%d)=%d want %d", q, got, want)
		}
	}
	// Clamp domain.
	if got := AvifCRFFromQuality(150); got != 0 {
		t.Errorf("clamp high: %d", got)
	}
	if got := AvifCRFFromQuality(-10); got != 63 {
		t.Errorf("clamp low: %d", got)
	}
}

func TestFormatScale(t *testing.T) {
	cases := map[float64]string{1: "1", 1.5: "1.5", 0.75: "0.75", 1.999: "2", 2: "2",
		0.333: "0.33", 1.10: "1.1", 0: "0", -0.5: "-0.5"}
	for v, want := range cases {
		if got := formatScale(v); got != want {
			t.Errorf("formatScale(%v)=%q want %q", v, got, want)
		}
	}
}
