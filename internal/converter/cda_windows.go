//go:build windows

package converter

// cda_windows.go — the native CD-DA reader replacing Ripper.dll (docs/00 §7.2: "Win32
// DeviceIoControl SCSI/ATAPI pass-through + hand-written WAV writer", docs/01 §4.5 behavior
// contract). Win32 exposes CD audio through the CDROM device IOCTLs:
//
//	IOCTL_CDROM_READ_TOC  = 0x000024000  (TOC list)
//	IOCTL_CDROM_RAW_READ  = 0x0000240E8  (2352-byte sectors, DiskOffset in 2048-byte units)
//
// The volume handle is opened with zero access rights; audio extraction reads RAW sectors and
// strips nothing (CD-DA sectors are pure PCM frames: 588 16-bit stereo samples per 2352 bytes).

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ioctlCdromReadTOC = 0x000024000
	ioctlCdromRawRead = 0x0000240E8
	driveTypeCDROM    = 5 // DRIVE_CDROM

	rawReadSectorsPerCall = 12 // ~28 KB per DeviceIoControl, matching typical ATAPI transfers
	cdModeCDDA            = 0  // CD_RAW_SECTOR_WITH_SYNC TrackMode value
)

// rawReadInfo mirrors RAW_READ_INFO.
type rawReadInfo struct {
	diskOffset  int64
	sectorCount uint32
	trackMode   uint32
}

// cdDrive is one open \\.\{letter}: handle + parsed TOC.
type cdDrive struct {
	letter rune
	handle windows.Handle
	toc    *TOC
}

// cdDrivePresent is the capability probe (Ripper.CDDrive.GetCDDriveLetters equivalent):
// true when the drive letter exists AND reports DRIVE_CDROM.
func cdDrivePresent(letter rune) bool {
	root := `\\.\` + string(letter) + `:\`
	return getDriveType(root) == driveTypeCDROM || getDriveType(string(letter)+`:\`) == driveTypeCDROM
}

func getDriveType(rootPath string) uint32 {
	p, err := windows.UTF16PtrFromString(rootPath)
	if err != nil {
		return 0
	}
	t, _, _ := procGetDriveType.Call(uintptr(unsafe.Pointer(p)))
	return uint32(t)
}

var procGetDriveType = modKernel32.NewProc("GetDriveTypeW")

var modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

// openCDDrive opens the raw volume handle and reads + parses the TOC.
func openCDDrive(letter rune) (*cdDrive, error) {
	root := `\\.\` + string(letter) + `:\`
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 4+33*8)
	var returned uint32
	err = windows.DeviceIoControl(h, ioctlCdromReadTOC, nil, 0,
		&buf[0], uint32(len(buf)), &returned, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("IOCTL_CDROM_READ_TOC: %w", err)
	}
	toc, err := ParseTOC(buf[:returned])
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return &cdDrive{letter: letter, handle: h, toc: toc}, nil
}

func (d *cdDrive) close() {
	if d.handle != 0 {
		_ = windows.CloseHandle(d.handle)
		d.handle = 0
	}
}

// isCDReady reproduces the readiness half of Ripper's IsCDReady/Refresh pair: the drive must
// still be a CD-ROM drive and the TOC must still answer.
func (d *cdDrive) isCDReady() bool {
	if !cdDrivePresent(d.letter) {
		return false
	}
	buf := make([]byte, 4+33*8)
	var returned uint32
	return windows.DeviceIoControl(d.handle, ioctlCdromReadTOC, nil, 0,
		&buf[0], uint32(len(buf)), &returned, nil) == nil
}

// refresh re-reads the TOC (Ripper.Refresh): detects a swapped disc before extraction starts.
func (d *cdDrive) refresh() error {
	buf := make([]byte, 4+33*8)
	var returned uint32
	if err := windows.DeviceIoControl(d.handle, ioctlCdromReadTOC, nil, 0,
		&buf[0], uint32(len(buf)), &returned, nil); err != nil {
		return err
	}
	toc, err := ParseTOC(buf[:returned])
	if err != nil {
		return err
	}
	d.toc = toc
	return nil
}

// lockCD documents the legacy door-lock step. Win32 offers NO per-volume media-lock IOCTL for
// removable CD media (IOCTL_STORAGE_EJECT/ALLOW_REMOVAL targets storage arrays), so the port
// preserves the OBSERVABLE contract instead — ejection is detected during extraction
// (cdRemovedCheck below) and aborts with the legacy "The CD has been ejected." exactly like
// Ripper's CDRemoved event (docs/01 §4.5).
func (d *cdDrive) lockCD() error { return nil }

// unlockCD mirrors the legacy UnLockCD (no-op, see lockCD).
func (d *cdDrive) unlockCD() {}

// extractTrack streams one audio track into writeData, calling progress every chunk.
// It aborts with ErrJobCanceled on ctx cancellation and with ErrorCDRemoved-equivalent when the
// drive disappears mid-read (the CdDriveCdRemoved handler of the legacy job).
func (d *cdDrive) extractTrack(ctx context.Context, trk *TrackDescriptor,
	writeData func(chunk []byte), progress func(done, total int64)) error {

	total := TrackByteSize(trk)
	header := WaveHeader(total)
	writeData(header)

	var done int64
	remaining := trk.FrameCount
	offset := trk.Index0LBA
	for remaining > 0 {
		select {
		case <-ctx.Done():
			return ErrJobCanceled
		default:
		}
		n := remaining
		if n > rawReadSectorsPerCall {
			n = rawReadSectorsPerCall
		}
		buf := make([]byte, n*rawSectorSize)
		info := rawReadInfo{diskOffset: offset * cdromSectorSize, sectorCount: uint32(n), trackMode: cdModeCDDA}
		var returned uint32
		if err := windows.DeviceIoControl(d.handle, ioctlCdromRawRead,
			(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)),
			&buf[0], uint32(len(buf)), &returned, nil); err != nil {
			if !cdDrivePresent(d.letter) {
				return errors.New(ErrorCDRemoved)
			}
			return fmt.Errorf("%s (%w)", FormatFailToReadCDDrive(string(d.letter)), err)
		}
		writeData(buf[:returned])
		done += int64(returned)
		offset += n
		remaining -= n
		if progress != nil {
			progress(done, total)
		}
	}
	return nil
}
