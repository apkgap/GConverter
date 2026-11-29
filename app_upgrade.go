package main

// UpgradeService equivalent (docs/03 § 4.6, docs/00 § 13). The legacy chain shipped THREE dead
// code defects (download nulls the description → install-on-exit can never fire; a
// NullReferenceException race during OnExit; closing the upgrade page cancels a pending
// download — docs/03 § 7 A1–A3). The port deliberately keeps ONLY the useful half: the
// version-manifest probe and the "an update exists" UI that opens the release URL. No installer
// download, no install-on-exit.

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/apkgap/gconverter/internal/config"
	"github.com/apkgap/gconverter/internal/domain"
	"github.com/apkgap/gconverter/internal/ipc"
)

// parseRegistryCheckDate reads the Registry.xml LastUpdateCheckDate value the way the legacy
// does (Registry.cs:56-63 stores DateTime.Now.ToFileTime() TEXT and GetValue<long> crashes on
// anything else). Builds up to the GConverter rebrand mistakenly wrote RFC3339 here — which
// made the installed original File Converter fail with a modal "Can't convert registry value"
// error on every upgrade-gated start (A/B harness finding, docs/PERF_AB_REPORT.md). The writer
// is back to the legacy FILETIME format; the reader stays tolerant of the old bad values.
func parseRegistryCheckDate(value string) (time.Time, error) {
	if t, err := config.ParseFileTime(value); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, value)
}

// upgradeFeedBaseURL is the RELEASE manifest root (UpgradeService.cs:20-24 — the integration
// branch only applied to DEBUG builds). Best-effort by contract: network failures are logged as
// the legacy "Failed to check upgrade: {msg}." line and never surface to the UI.
const upgradeFeedBaseURL = "https://raw.githubusercontent.com/Tichau/FileConverter/master/"

const upgradeManifestTimeout = 5 * time.Second

// versionManifest mirrors <Version><Latest Major Minor/><URL> (docs/02 § 2.8).
type versionManifest struct {
	XMLName xml.Name `xml:"Version"`
	Latest  struct {
		Major int `xml:"Major,attr"`
		Minor int `xml:"Minor,attr"`
		Patch int `xml:"Patch,attr"`
	} `xml:"Latest"`
	URL string `xml:"URL"`
}

// checkForUpgradeOnce implements the § 4.6 gate + fetch + comparison exactly:
//   - file-Registry LastUpdateCheckDate within 1 day → skip (return cached finding, else nil);
//   - fetch {feed}version.xml (5 s budget);
//   - semantic compare Major→Minor→Patch against 2.2.0 (legacy Version operators);
//   - store the check timestamp; publish the DTO on a real upgrade.
func (a *App) checkForUpgradeOnce() *domain.UpgradeInfoDTO {
	a.mu.Lock()
	cached := a.upgrade
	a.mu.Unlock()

	ctx := a.contextOrBackground()
	if a.deps.Store != nil {
		if last, err := a.deps.Store.RegistryValue(ctx, domain.RegistryKeyLastUpdateCheckDate); err == nil && last != "" {
			if t, perr := parseRegistryCheckDate(last); perr == nil && time.Since(t) < 24*time.Hour {
				return cached // day gate; cached finding (nil = none known)
			}
		}
	}

	doc, err := fetchVersionManifest(ctx, upgradeFeedBaseURL+"version.xml")
	if err != nil {
		if a.log != nil {
			a.log.Log("Failed to check upgrade: %v.", err)
		}
		return cached
	}
	if a.deps.Store != nil {
		if serr := a.deps.Store.SetRegistryValue(ctx, domain.RegistryKeyLastUpdateCheckDate,
			config.FormatFileTime(time.Now())); serr != nil && a.log != nil {
			a.log.Log("Failed to store LastUpdateCheckDate: %v.", serr)
		}
	}

	// legacy: `if (versionDescription.LatestVersion <= Application.ApplicationVersion) return null;`
	if !versionNewer(doc.Latest.Major, doc.Latest.Minor, doc.Latest.Patch,
		ipc.VersionMajor, ipc.VersionMinor, ipc.VersionPatch) {
		return nil
	}
	info := &domain.UpgradeInfoDTO{
		Latest:    versionDisplay(doc.Latest.Major, doc.Latest.Minor, doc.Latest.Patch),
		Installed: ipc.FullVersionString(),
		Available: true,
		URL:       doc.URL,
	}
	a.mu.Lock()
	a.upgrade = info
	a.mu.Unlock()
	if a.log != nil {
		a.log.Log("A new version of file converter has been found: %s.", info.Latest)
	}
	return info
}

func fetchVersionManifest(ctx context.Context, url string) (*versionManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: upgradeManifestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var doc versionManifest
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	if strings.TrimSpace(doc.URL) == "" && doc.Latest.Major == 0 {
		return nil, fmt.Errorf("unparseable version manifest")
	}
	return &doc, nil
}

// versionNewer is the legacy Version operator chain (Version.cs:75-90): Major→Minor→Patch.
func versionNewer(aMajor, aMinor, aPatch, bMajor, bMinor, bPatch int) bool {
	if aMajor != bMajor {
		return aMajor > bMajor
	}
	if aMinor != bMinor {
		return aMinor > bMinor
	}
	return aPatch > bPatch
}

// versionDisplay applies the legacy ToString rule (omit a zero patch) to manifest values.
func versionDisplay(major, minor, patch int) string {
	if patch == 0 {
		return fmt.Sprintf("%d.%d", major, minor)
	}
	return fmt.Sprintf("%d.%d.%d", major, minor, patch)
}
