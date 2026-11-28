//go:build !windows

package converter

// cda_other.go — declared platform gap (docs/00 §7.2/§7.5: CD-DA extraction is a Win32
// ATAPI-passthrough capability). Off Windows the job is STILL CREATED (the queue UI must show
// it), fails with the legacy-shaped read error, and never touches the input file.

import (
	"context"
	"errors"
)

type cdDrive struct {
	letter rune
	toc    *TOC // always nil off Windows (no drive can open)
}

func cdDrivePresent(_ rune) bool { return false }

func openCDDrive(letter rune) (*cdDrive, error) {
	return nil, errors.New(FormatFailToReadCDDrive(string(letter)))
}

func (d *cdDrive) close()          {}
func (d *cdDrive) isCDReady() bool { return false }
func (d *cdDrive) refresh() error  { return errors.New(ErrorCDDriveNotReady) }
func (d *cdDrive) lockCD() error   { return errors.New(ErrorCDDriveNotReady) }
func (d *cdDrive) unlockCD()       {}

func (d *cdDrive) extractTrack(_ context.Context, _ *TrackDescriptor,
	_ func([]byte), _ func(done, total int64)) error {
	return errors.New(FormatFailToReadCDDrive(string(d.letter)))
}
