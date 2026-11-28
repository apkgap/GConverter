package converter

import (
	"strings"
	"testing"

	"github.com/apkgap/gconverter/internal/domain"
)

const (
	testIn  = `D:\Thai เพลง\song (1).wav`
	testOut = `D:\Thai เพลง\song (1).mp3`
)

func presetWith(t *testing.T, ot domain.OutputType, over map[string]string) *domain.Preset {
	t.Helper()
	p := domain.NewPreset("To "+ot.String(), ot, "wav")
	for k, v := range over {
		if _, ok := p.Settings[k]; !ok {
			t.Fatalf("setting %s not seeded for %s — SetSetting would silently drop it", k, ot)
		}
		p.Settings[k] = v
	}
	return p
}

func buildOne(t *testing.T, in FFMpegArgsInput) string {
	t.Helper()
	passes, err := BuildFFMpegPasses(in)
	if err != nil {
		t.Fatalf("BuildFFMpegPasses: %v", err)
	}
	if len(passes) != 1 {
		t.Fatalf("got %d passes, want 1", len(passes))
	}
	return passes[0].Arguments
}

// TestAudioTemplates asserts the VERBATIM legacy templates (docs/01 §3.6), including the
// byte-exact double spaces where optional segments are empty (the §3.6 preamble rule).
func TestAudioTemplates(t *testing.T) {
	cases := []struct {
		name   string
		preset *domain.Preset
		want   string
	}{
		{"Aac-default", presetWith(t, domain.OutputAac, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -c:a aac -q:a 1  -write_apetag 1 "` + testOut + `"`},
		{"Aac-155-ch2", presetWith(t, domain.OutputAac, map[string]string{
			domain.SettingAudioBitrate: "155", domain.SettingAudioChannelCount: "2"}),
			`-n -progress pipe:1 -i "` + testIn + `" -c:a aac -q:a 1.3 -ac 2 -write_apetag 1 "` + testOut + `"`},
		{"Flac-default", presetWith(t, domain.OutputFlac, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -compression_level 12  "` + testOut + `"`},
		{"Flac-ch1", presetWith(t, domain.OutputFlac, map[string]string{domain.SettingAudioChannelCount: "1"}),
			`-n -progress pipe:1 -i "` + testIn + `" -compression_level 12 -ac 1 "` + testOut + `"`},
		{"Ogg-default", presetWith(t, domain.OutputOgg, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -vn -codec:a libvorbis -qscale:a 5  "` + testOut + `"`},
		{"Ogg-32", presetWith(t, domain.OutputOgg, map[string]string{domain.SettingAudioBitrate: "32"}),
			`-n -progress pipe:1 -i "` + testIn + `" -vn -codec:a libvorbis -qscale:a -2  "` + testOut + `"`},
		{"Mp3-VBR190", presetWith(t, domain.OutputMp3, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -codec:a libmp3lame -q:a 2  -id3v2_version 3 -write_id3v1 1 "` + testOut + `"`},
		{"Mp3-VBR245-ch2", presetWith(t, domain.OutputMp3, map[string]string{
			domain.SettingAudioBitrate: "245", domain.SettingAudioChannelCount: "2"}),
			`-n -progress pipe:1 -i "` + testIn + `" -codec:a libmp3lame -q:a 0 -ac 2 -id3v2_version 3 -write_id3v1 1 "` + testOut + `"`},
		{"Mp3-CBR128", presetWith(t, domain.OutputMp3, map[string]string{
			domain.SettingAudioEncodingMode: "Mp3CBR", domain.SettingAudioBitrate: "128"}),
			`-n -progress pipe:1 -i "` + testIn + `" -codec:a libmp3lame -b:a 128k  -id3v2_version 3 -write_id3v1 1 "` + testOut + `"`},
		{"Mp3-othermode-empty-encoder", presetWith(t, domain.OutputMp3, map[string]string{domain.SettingAudioEncodingMode: "OggVBR"}),
			`-n -progress pipe:1 -i "` + testIn + `"  "` + testOut + `"`},
		{"Wav16-default", presetWith(t, domain.OutputWav, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -acodec pcm_s16le  "` + testOut + `"`},
		{"Wav8-ch1", presetWith(t, domain.OutputWav, map[string]string{
			domain.SettingAudioEncodingMode: "Wav8", domain.SettingAudioChannelCount: "1"}),
			`-n -progress pipe:1 -i "` + testIn + `" -acodec pcm_s8le -ac 1 "` + testOut + `"`},
		{"Wav24", presetWith(t, domain.OutputWav, map[string]string{domain.SettingAudioEncodingMode: "Wav24"}),
			`-n -progress pipe:1 -i "` + testIn + `" -acodec pcm_s24le  "` + testOut + `"`},
		{"Wav32", presetWith(t, domain.OutputWav, map[string]string{domain.SettingAudioEncodingMode: "Wav32"}),
			`-n -progress pipe:1 -i "` + testIn + `" -acodec pcm_s32le  "` + testOut + `"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildOne(t, FFMpegArgsInput{Preset: c.preset, InputFilePath: testIn, OutputFilePath: testOut})
			if got != c.want {
				t.Errorf("\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

func TestVideoTemplates(t *testing.T) {
	cases := []struct {
		name   string
		preset *domain.Preset
		hw     domain.HardwareAccelMode
		want   string
	}{
		{"Avi-default", presetWith(t, domain.OutputAvi, nil), domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -c:v mpeg4 -vtag xvid -qscale:v 11 -c:a libmp3lame -qscale:a 2  -id3v2_version 3 -write_id3v1 1 "` + testOut + `"`},
		{"Avi-no-audio-scale2-rot90", presetWith(t, domain.OutputAvi, map[string]string{
			domain.SettingEnableAudio: "False", domain.SettingVideoScale: "2", domain.SettingVideoRotation: "90"}),
			domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -c:v mpeg4 -vtag xvid -qscale:v 11 -an -vf "scale=iw*2:ih*2,transpose=2" -id3v2_version 3 -write_id3v1 1 "` + testOut + `"`},
		{"Mkv-default", presetWith(t, domain.OutputMkv, nil), domain.HwAccelOff,
			`-n -progress pipe:1  -i "` + testIn + `" -c:v libx264 -preset medium -crf 23 -c:a aac -qscale:a 1 -vf "scale=trunc(iw*1/2)*2:trunc(ih*1/2)*2,format=yuv420p" "` + testOut + `"`},
		{"Mp4-slow-rot180-audio-off", presetWith(t, domain.OutputMp4, map[string]string{
			domain.SettingVideoEncodingSpeed: "Slow", domain.SettingVideoRotation: "180",
			domain.SettingEnableAudio: "False"}), domain.HwAccelOff,
			`-n -progress pipe:1  -i "` + testIn + `" -c:v libx264 -preset slow -crf 23 -an -vf "scale=trunc(iw*1/2)*2:trunc(ih*1/2)*2,vflip,hflip,format=yuv420p" "` + testOut + `"`},
		{"Mp4-CUDA", presetWith(t, domain.OutputMp4, map[string]string{
			domain.SettingVideoScale: "0.75"}), domain.HwAccelCUDA,
			`-n -progress pipe:1 -hwaccel cuda -hwaccel_output_format cuda -i "` + testIn + `" -c:v h264_nvenc -preset p4 -rc constqp -qp 23 -c:a aac -qscale:a 1 -vf "scale_cuda=trunc(iw*0.75/2)*2:trunc(ih*0.75/2)*2:format=yuv420p" "` + testOut + `"`},
		{"Mkv-AMF", presetWith(t, domain.OutputMkv, map[string]string{
			domain.SettingVideoQuality: "28"}), domain.HwAccelAMF,
			`-n -progress pipe:1  -i "` + testIn + `" -c:v h264_amf -usage transcoding -quality balanced -qp_i 23 -qp_p 23 -qp_b 25 -c:a aac -qscale:a 1 -vf "scale=trunc(iw*1/2)*2:trunc(ih*1/2)*2,format=yuv420p" "` + testOut + `"`},
		{"Mkv-AMF-qp_b-clamped", presetWith(t, domain.OutputMkv, map[string]string{
			domain.SettingVideoQuality: "1"}), domain.HwAccelAMF,
			`-n -progress pipe:1  -i "` + testIn + `" -c:v h264_amf -usage transcoding -quality balanced -qp_i 50 -qp_p 50 -qp_b 51 -c:a aac -qscale:a 1 -vf "scale=trunc(iw*1/2)*2:trunc(ih*1/2)*2,format=yuv420p" "` + testOut + `"`},
		{"Ogv-default", presetWith(t, domain.OutputOgv, nil), domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -codec:v libtheora -qscale:v 7 -codec:a libvorbis -qscale:a 5  "` + testOut + `"`},
		{"Ogv-rot270", presetWith(t, domain.OutputOgv, map[string]string{domain.SettingVideoRotation: "270"}), domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -codec:v libtheora -qscale:v 7 -codec:a libvorbis -qscale:a 5 -vf "transpose=1" "` + testOut + `"`},
		{"Webm-default", presetWith(t, domain.OutputWebm, nil), domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -c:v libvpx-vp9 -crf 23 -b:v 0 -c:a libvorbis -qscale:a 5  "` + testOut + `"`},
		{"Webm-63-lossless", presetWith(t, domain.OutputWebm, map[string]string{domain.SettingVideoQuality: "63"}), domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -c:v libvpx-vp9 -lossless 1 -c:a libvorbis -qscale:a 5  "` + testOut + `"`},
		{"Webm-no-audio", presetWith(t, domain.OutputWebm, map[string]string{
			domain.SettingEnableAudio: "False", domain.SettingVideoScale: "0.5"}), domain.HwAccelOff,
			`-n -progress pipe:1 -i "` + testIn + `" -c:v libvpx-vp9 -crf 23 -b:v 0 -an -vf "scale=iw*0.5:ih*0.5" "` + testOut + `"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildOne(t, FFMpegArgsInput{Preset: c.preset, InputFilePath: testIn,
				OutputFilePath: testOut, HwAccel: c.hw})
			if got != c.want {
				t.Errorf("\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

func TestImageTemplates(t *testing.T) {
	// The legacy Jpg/Png/Ico ffmpeg templates (docs/01 §3.6 "effectively dead" rows kept per
	// docs/00 §7.3: the port keeps unreachable legacy paths reachable).
	cases := []struct {
		name   string
		preset *domain.Preset
		want   string
	}{
		{"Ico-empty-encoder-double-space", presetWith(t, domain.OutputIco, nil),
			`-n -progress pipe:1 -i "` + testIn + `"  "` + testOut + `"`},
		{"Jpg-dead-arithmetic", presetWith(t, domain.OutputJpg, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -q:v -59  "` + testOut + `"`},
		{"Jpg-scale1.5", presetWith(t, domain.OutputJpg, map[string]string{domain.SettingImageScale: "1.5"}),
			`-n -progress pipe:1 -i "` + testIn + `" -q:v -59 -vf scale=iw*1.5:ih*1.5 "` + testOut + `"`},
		{"Png-default", presetWith(t, domain.OutputPng, nil),
			`-n -progress pipe:1 -i "` + testIn + `" -compression_level 100  "` + testOut + `"`},
		{"Png-scale2", presetWith(t, domain.OutputPng, map[string]string{domain.SettingImageScale: "2"}),
			`-n -progress pipe:1 -i "` + testIn + `" -compression_level 100 -vf scale=iw*2:ih*2 "` + testOut + `"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildOne(t, FFMpegArgsInput{Preset: c.preset, InputFilePath: testIn, OutputFilePath: testOut})
			if got != c.want {
				t.Errorf("\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

func TestGifTwoPassTemplate(t *testing.T) {
	p := presetWith(t, domain.OutputGif, map[string]string{domain.SettingVideoScale: "2"})
	in := FFMpegArgsInput{Preset: p, InputFilePath: testIn, OutputFilePath: testOut,
		PaletteFilePath: `C:\Windows\Temp\song (1).wav - palette.png`}
	passes, err := BuildFFMpegPasses(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(passes) != 2 {
		t.Fatalf("got %d passes, want 2", len(passes))
	}
	want1 := `-n -progress pipe:1 -i "` + testIn + `" -vf "scale=iw*2:ih*2,fps=15,palettegen" "C:\Windows\Temp\song (1).wav - palette.png"`
	if passes[0].Arguments != want1 {
		t.Errorf("pass1:\n got %q\nwant %q", passes[0].Arguments, want1)
	}
	if passes[0].Name != "Indexing colors" {
		t.Errorf("pass1 name = %q", passes[0].Name)
	}
	if passes[0].FileToDelete != in.PaletteFilePath {
		t.Errorf("pass1 FileToDelete = %q", passes[0].FileToDelete)
	}
	want2 := `-n -progress pipe:1 -i "` + testIn + `" -i "` + in.PaletteFilePath + `" -lavfi "scale=iw*2:ih*2,fps=15,paletteuse" "` + testOut + `"`
	if passes[1].Arguments != want2 {
		t.Errorf("pass2:\n got %q\nwant %q", passes[1].Arguments, want2)
	}
	if passes[1].Name != "Conversion" || passes[1].FileToDelete != "" {
		t.Errorf("pass2 metadata: %+v", passes[1])
	}
}

func TestCustomCommandOverride(t *testing.T) {
	// EnableFFMPEGCustomCommand=true REPLACES the whole encoder-args segment (docs/01 §3.6).
	p := presetWith(t, domain.OutputMp3, map[string]string{
		domain.SettingEnableFFMPEGCustomCommand: "True",
		domain.SettingFFMPEGCustomCommand:       "-c:a libmp3lame -b:a 96k -af volume=2"})
	got := buildOne(t, FFMpegArgsInput{Preset: p, InputFilePath: testIn, OutputFilePath: testOut})
	want := `-n -progress pipe:1 -i "` + testIn + `" -c:a libmp3lame -b:a 96k -af volume=2 "` + testOut + `"`
	if got != want {
		t.Errorf("\n got: %q\nwant: %q", got, want)
	}

	// Enabled with EMPTY custom text: ffmpeg runs with base args only (legacy quirk, §3.6 note).
	p2 := presetWith(t, domain.OutputMp3, map[string]string{domain.SettingEnableFFMPEGCustomCommand: "True"})
	got2 := buildOne(t, FFMpegArgsInput{Preset: p2, InputFilePath: testIn, OutputFilePath: testOut})
	want2 := `-n -progress pipe:1 -i "` + testIn + `"  "` + testOut + `"`
	if got2 != want2 {
		t.Errorf("\n got: %q\nwant: %q", got2, want2)
	}
}

func TestNotImplementedOutputs(t *testing.T) {
	for _, ot := range []domain.OutputType{domain.OutputPdf, domain.OutputAvif, domain.OutputNone} {
		p := domain.NewPreset("X", ot)
		if ot == domain.OutputNone {
			p = &domain.Preset{FullName: "X", OutputType: ot} // NewPreset(None) seeds nil map, fine
		}
		_, err := BuildFFMpegPasses(FFMpegArgsInput{Preset: p, InputFilePath: testIn, OutputFilePath: testOut})
		if err == nil || !strings.Contains(err.Error(), "Converter not implemented for output file type") {
			t.Errorf("%s: err = %v", ot, err)
		}
	}
}

func TestBuildPassesErrors(t *testing.T) {
	if _, err := BuildFFMpegPasses(FFMpegArgsInput{}); err != domain.ErrNilPreset {
		t.Errorf("nil preset: %v", err)
	}
	// Unknown bitrate propagates the legacy throw.
	p := presetWith(t, domain.OutputAac, map[string]string{domain.SettingAudioBitrate: "129"})
	if _, err := BuildFFMpegPasses(FFMpegArgsInput{Preset: p, InputFilePath: testIn, OutputFilePath: testOut}); err == nil {
		t.Error("want Unknown VBR bitrate")
	}
}

func TestNewFFMpegPassConstructors(t *testing.T) {
	p := NewFFMpegPass("-x")
	if p.Name != UserStateConversion || p.FileToDelete != "" {
		t.Errorf("single-arg ctor: %+v", p)
	}
	q := NewFFMpegPassNamed("Indexing colors", "-y", "/tmp/pal.png")
	if q.Name != "Indexing colors" || q.FileToDelete != "/tmp/pal.png" {
		t.Errorf("three-arg ctor: %+v", q)
	}
}

func TestComputeTransformArgsBoundaryTolerances(t *testing.T) {
	// |scale-1| = 0.004 → no scale for non-mkv types; 0.005 → scale.
	p := presetWith(t, domain.OutputAvi, map[string]string{domain.SettingVideoScale: "1.004"})
	got := computeTransformArgs(FFMpegArgsInput{Preset: p}, domain.HwAccelOff)
	if got != "" {
		t.Errorf("1.004 should be below tolerance, got %q", got)
	}
	// float32 parity: 1.005f stores as 1.00499999..., so |s-1| < 0.005f and the LEGACY also
	// emits no scale there — reproduced, not "fixed".
	p2 := presetWith(t, domain.OutputAvi, map[string]string{domain.SettingVideoScale: "1.005"})
	if got2 := computeTransformArgs(FFMpegArgsInput{Preset: p2}, domain.HwAccelOff); got2 != "" {
		t.Errorf("1.005 (float32 1.00499999) must stay below tolerance, got %q", got2)
	}
	p3 := presetWith(t, domain.OutputAvi, map[string]string{domain.SettingVideoScale: "1.006"})
	if got3 := computeTransformArgs(FFMpegArgsInput{Preset: p3}, domain.HwAccelOff); got3 != "scale=iw*1.01:ih*1.01" {
		t.Errorf("1.006 -> %q", got3)
	}
	// Rotation tolerance edges: 90±0.05 accepted, 45 rejected-with-log, 0 ignored.
	for angle, want := range map[float32]string{90: "transpose=2", 180: "vflip,hflip", 270: "transpose=1", 0: ""} {
		p := presetWith(t, domain.OutputAvi, map[string]string{domain.SettingVideoRotation: formatScale(float64(angle))})
		if got := computeTransformArgs(FFMpegArgsInput{Preset: p}, domain.HwAccelOff); got != want {
			t.Errorf("angle %v -> %q want %q", angle, got, want)
		}
	}
}
