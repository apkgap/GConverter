package converter

// cdmath.go — the pure, platform-independent math of the CD-DA reader (docs/00 §7.2 native
// replacement for Ripper.CDDrive, docs/01 §4.5 PCM contract 44100 Hz / 16 bit / stereo):
// Red-Book TOC parsing, sector/frame arithmetic, and the hand-written RIFF/WAVE header.
// Everything here is unit-testable without a CD drive.

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// CD geometry constants.
const (
	sectorsPerSecond   = 75   // Red-Book: 75 sectors (frames) per second
	leadInSectors      = 150  // 2 s lead-in: LBA = MSF frame count - 150
	rawSectorSize      = 2352 // bytes in a RAW sector (full audio frame payload)
	cdromSectorSize    = 2048 // logical sector size used by RAW_READ_INFO.DiskOffset units
	audioSamplesPerSec = 44100
	audioBitsPerSample = 16
	audioChannels      = 2
	audioBytesPerSec   = audioSamplesPerSec * audioChannels * audioBitsPerSample / 8 // 176400
)

// ErrBadTOC marks a malformed TOC buffer.
var ErrBadTOC = errors.New("malformed CD TOC")

// TrackDescriptor is one TOC track entry (audio-only tracks are what we care about).
type TrackDescriptor struct {
	Number     uint8 // 1..99; 170 (0xAA) is the lead-out
	Index0LBA  int64 // first frame of the track (Index 0)
	FrameCount int64 // frames occupied by the track (0 for lead-out)
	IsAudio    bool
}

// TOC is the parsed IOCTL_CDROM_READ_TOC structure.
type TOC struct {
	FirstTrack uint8
	LastTrack  uint8
	Tracks     []TrackDescriptor // in TOC order, lead-out (0xAA) included last when present
}

// ParseTOC decodes the TOC byte buffer returned by IOCTL_CDROM_READ_TOC:
//
//	4-byte header {tocLength u16, firstTrack u8, lastTrack u8, reserved u8}
//	followed by 8-byte track records {reserved u8, bits u8(addr/ctrl), trackNo u8,
//	                                  reserved u8, indexMSF [3]u8, reserved u8}
//
// (the standard CD-ROM READ TOC layout, identical to what the legacy Ripper library wrapped).
func ParseTOC(data []byte) (*TOC, error) {
	if len(data) < 4 {
		return nil, ErrBadTOC
	}
	tocLen := int(binary.LittleEndian.Uint16(data[0:2]))
	toc := &TOC{FirstTrack: data[2], LastTrack: data[3]}
	// MMC: tocLength counts the bytes FOLLOWING the two length bytes themselves, i.e. the
	// two header bytes firstTrack/lastTrack + all 8-byte descriptors → last record ends at
	// offset 2+tocLength.
	end := 2 + tocLen
	if end > len(data) {
		end = len(data)
	}
	for off := 4; off+8 <= end; off += 8 {
		adr := data[off+1] & 0x0F
		ctrl := (data[off+1] >> 4) & 0x07
		track := data[off+2]
		m, s, f := int(data[off+4]), int(data[off+5]), int(data[off+6])
		frames := (int64(m)*60+int64(s))*sectorsPerSecond + int64(f) - leadInSectors
		toc.Tracks = append(toc.Tracks, TrackDescriptor{
			Number:    track,
			Index0LBA: frames,
			IsAudio:   adr == 1 && ctrl&0x04 == 0, // ADR=1 current-TOC; control 0-3 = audio
			// variants, control bit 2 set (4,5,6,7) = DATA (ATAPI MMC Q-control).
		})
	}
	if len(toc.Tracks) == 0 {
		return nil, ErrBadTOC
	}
	// Fill per-track frame counts from the next entry (the standard boundary rule).
	for i := 0; i+1 < len(toc.Tracks); i++ {
		toc.Tracks[i].FrameCount = toc.Tracks[i+1].Index0LBA - toc.Tracks[i].Index0LBA
		if toc.Tracks[i].FrameCount < 0 {
			toc.Tracks[i].FrameCount = 0
		}
	}
	return toc, nil
}

// FindTrack returns the descriptor for a 1-based audio track number.
func (t *TOC) FindTrack(number int) (*TrackDescriptor, error) {
	for i := range t.Tracks {
		if int(t.Tracks[i].Number) == number {
			if !t.Tracks[i].IsAudio {
				return nil, fmt.Errorf("track %d is not an audio track", number)
			}
			if t.Tracks[i].FrameCount <= 0 {
				return nil, fmt.Errorf("track %d has no measurable length", number)
			}
			return &t.Tracks[i], nil
		}
	}
	return nil, fmt.Errorf("track %d not found on the disc", number)
}

// TrackByteSize is Ripper's TrackSize(track): the raw-PCM payload length of the track —
// frames × 2352 bytes (audio sectors carry no header/ECC gaps in the RAW stream).
func TrackByteSize(trk *TrackDescriptor) int64 { return trk.FrameCount * rawSectorSize }

// TrackSeconds converts a frame count to whole seconds (ceil, so the WAV header covers any
// partial trailing frame).
func TrackSeconds(trk *TrackDescriptor) int64 {
	return (trk.FrameCount + sectorsPerSecond - 1) / sectorsPerSecond
}

// DiskOffsetForTrack yields the RAW_READ_INFO.DiskOffset value: the track's first LBA expressed
// in CDROM_SECTOR_SIZE (2048-byte) units, exactly as Microsoft's raw-read contract requires.
func DiskOffsetForTrack(trk *TrackDescriptor) int64 {
	return trk.Index0LBA * cdromSectorSize
}

// ---- RIFF/WAVE ----

// WaveHeader builds the 44-byte canonical PCM WAV header for the legacy hard-wired format
// WaveFormat(44100, 16, 2) (docs/01 §4.5 line 148), with the given data chunk size.
func WaveHeader(dataBytes int64) []byte {
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+dataBytes))
	copy(h[8:], "WAVE")
	copy(h[12:], "fmt ")
	binary.LittleEndian.PutUint32(h[16:], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(h[20:], 1)  // WAVE_FORMAT_PCM
	binary.LittleEndian.PutUint16(h[22:], audioChannels)
	binary.LittleEndian.PutUint32(h[24:], audioSamplesPerSec)
	binary.LittleEndian.PutUint32(h[28:], audioBytesPerSec)
	binary.LittleEndian.PutUint16(h[32:], audioChannels*audioBitsPerSample/8)
	binary.LittleEndian.PutUint16(h[34:], audioBitsPerSample)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(dataBytes))
	return h
}
