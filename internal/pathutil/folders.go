package pathutil

import (
	"os"
	"path/filepath"
)

// resolveKnownFolder implements the Environment.GetFolderPath(SpecialFolder.MyDocuments/
// MyMusic/MyVideos/MyPictures) lookups of PathHelpers.cs:186-200. On Windows this asks the shell
// (SHGetKnownFolderPath), so OneDrive-moved folders resolve exactly like the legacy runtime
// behavior (docs/02 § 5.1 step 8 note); elsewhere — or when the API is unavailable — it falls
// back to $HOME/<Documents|Music|Videos|Pictures>.
func resolveKnownFolder(f Folder) (string, error) {
	if p, ok := knownFolderFromOS(f); ok {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var sub string
	switch f {
	case FolderDocuments:
		sub = "Documents"
	case FolderMusic:
		sub = "Music"
	case FolderVideos:
		sub = "Videos"
	case FolderPictures:
		sub = "Pictures"
	}
	return filepath.Join(home, sub), nil
}
