package converter

import (
	"encoding/binary"
	"testing"
)

// tocRecord builds one 8-byte track entry (audio: adr=1, ctrl=4).
func tocRecord(track byte, m, s, f byte) []byte {
	return []byte{0, 0x01, track, 0, m, s, f, 0}
}

func TestParseTOCSynthetic(t *testing.T) {
	// Two 3-second audio tracks + lead-out at 02:03:75 → frames 9225-150 = 9075.
	recs := [][]byte{
		tocRecord(1, 0, 2, 0),    // track 1 at 00:02:00 → LBA 0
		tocRecord(2, 0, 5, 0),    // track 2 at 00:05:00 → LBA 225
		tocRecord(0xAA, 2, 3, 0), // lead-out 02:03:00 → frames 9225 → LBA 9075
	}
	body := make([]byte, 0)
	for _, r := range recs {
		body = append(body, r...)
	}
	hdr := make([]byte, 4)
	binary.LittleEndian.PutUint16(hdr[0:], uint16(len(body)+2))
	hdr[2] = 1
	hdr[3] = 2
	data := append(hdr, body...)

	toc, err := ParseTOC(data)
	if err != nil {
		t.Fatal(err)
	}
	if toc.FirstTrack != 1 || toc.LastTrack != 2 {
		t.Fatalf("header %+v", toc)
	}
	t1, err := toc.FindTrack(1)
	if err != nil {
		t.Fatal(err)
	}
	if t1.Index0LBA != 0 || t1.FrameCount != 225 {
		t.Errorf("track1 %+v", t1)
	}
	t2, _ := toc.FindTrack(2)
	if t2.Index0LBA != 225 || t2.FrameCount != 9075-225 {
		t.Errorf("track2 %+v", t2)
	}
	// Byte sizes per the RAW-sector contract (2352 bytes/frame).
	if got := TrackByteSize(t1); got != 225*rawSectorSize {
		t.Errorf("TrackSize(t1) = %d", got)
	}
	if got := DiskOffsetForTrack(t2); got != 225*cdromSectorSize {
		t.Errorf("DiskOffset(t2) = %d", got)
	}
	if got := TrackSeconds(t2); got != (9075-225+74)/75 {
		t.Errorf("seconds = %d", got)
	}
}

func TestParseTOCErrors(t *testing.T) {
	if _, err := ParseTOC([]byte{1, 2}); err != ErrBadTOC {
		t.Error("short buffer must fail")
	}
	if _, err := ParseTOC([]byte{}); err != ErrBadTOC {
		t.Error("empty must fail")
	}
	// Data track (ctrl=0) must not be extractable as audio.
	data := make([]byte, 4+8)
	binary.LittleEndian.PutUint16(data[0:], 10)
	data[2], data[3] = 1, 1
	data[5] = 0x41 // ADR=1, control=4 → DATA track
	toc, err := ParseTOC(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := toc.FindTrack(1); err == nil {
		t.Error("data track must be rejected")
	}
}

func TestWaveHeader(t *testing.T) {
	h := WaveHeader(352800) // exactly 2 seconds of 44100/16/2
	if string(h[0:4]) != "RIFF" || string(h[8:12]) != "WAVE" || string(h[12:16]) != "fmt " || string(h[36:40]) != "data" {
		t.Fatalf("chunk tags: %q", h[:44])
	}
	if binary.LittleEndian.Uint32(h[4:8]) != 36+352800 {
		t.Error("RIFF length")
	}
	if binary.LittleEndian.Uint16(h[20:22]) != 1 {
		t.Error("PCM format tag")
	}
	if binary.LittleEndian.Uint16(h[22:24]) != 2 || binary.LittleEndian.Uint16(h[34:36]) != 16 {
		t.Error("channels/bits — legacy WaveFormat(44100,16,2) contract")
	}
	if binary.LittleEndian.Uint32(h[24:28]) != 44100 || binary.LittleEndian.Uint32(h[28:32]) != 176400 {
		t.Error("sample rate/byte rate")
	}
	if binary.LittleEndian.Uint16(h[32:34]) != 4 {
		t.Error("block align")
	}
	if binary.LittleEndian.Uint32(h[40:44]) != 352800 {
		t.Error("data size")
	}
}

func TestCDAPathParsing(t *testing.T) {
	if got := CDADriveLetter(`E:\Track07.cda`); got != "E" {
		t.Errorf("letter = %q", got)
	}
	if got := CDADriveLetter(`E:/Track07.cda`); got != "E" {
		t.Errorf("slash letter = %q", got)
	}
	if got := CDADriveLetter(`D:\Music\song.wav`); got != "D" {
		t.Errorf("drive in normal path = %q", got)
	}
	if got := CDADriveLetter(`relative/x`); got != "" {
		t.Errorf("relative must be empty, got %q", got)
	}
	n, err := CDATrackNumber(`E:\Track07.cda`)
	if err != nil || n != 7 {
		t.Errorf("track = %d, %v", n, err)
	}
	if _, err := CDATrackNumber(`E:\Track7.cda`); err != nil {
		t.Errorf("Track7.cda should parse as 7: %v", err)
	}
	if _, err := CDATrackNumber(`E:\CUE01.cda`); err == nil {
		t.Error("non-Track name must fail with legacy text")
	} else if err.Error() != ErrorFailToRetrieveTrackNumber {
		t.Errorf("err = %q", err.Error())
	}
}
