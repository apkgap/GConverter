package updater

// feed.go — the GitHub Releases feed probe (docs/UPDATE_FLOW.md § Feed contract). The feed is OUR
// repository: https://api.github.com/repos/apkgap/GConverter/releases/latest. The legacy
// Tichau/FileConverter version.xml endpoint is gone for good — it advertises the abandoned
// upstream and was the reason the old Upgrade page always reported "up to date".
//
// Parsing rules (pinned, tested):
//   - tag_name is a semver-style release tag ("v2.2.2" or "2.2.2"); a leading "v" is stripped and
//     two-segment tags ("v2.2" == 2.2.0) are accepted (historical asset names use "2.2").
//   - the payload asset is "GConverter-<ver>-win64.zip" (exact tag match preferred, any single
//     GConverter-*-win64.zip accepted as fallback so a display-version naming drift never
//     bricks the feed);
//   - an optional "checksums.txt" asset (sha256 + name per line, coreutils style) pins the
//     archive digest; when absent, the asset's GitHub "digest" field ("sha256:<hex>") is used,
//     and only when BOTH are missing the archive ships unverified (UI must warn).
//   - 404 (no published release), non-200, offline, malformed JSON and unusable tags all return
//     clean errors the App layer turns into the "cannot check" state — never a dialog.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultFeedURL is the release-manifest endpoint of OUR repository.
const DefaultFeedURL = "https://api.github.com/repos/apkgap/GConverter/releases/latest"

// FeedTimeout is the per-request budget for every feed call (manifest + checksums.txt).
const FeedTimeout = 5 * time.Second

// UserAgent identifies the updater on the wire (docs/UPDATE_FLOW.md § Feed contract).
const UserAgent = "GConverter-updater"

// MaxChecksumsBytes caps the checksums.txt body (checksum lists are tiny; bigger is hostile).
const MaxChecksumsBytes = 256 << 10

// Checksum sources reported in Status.ChecksumSource.
const (
	ChecksumSourceFile   = "checksums.txt"
	ChecksumSourceDigest = "asset digest"
)

// Env seams for CI/QA (never needed in production): repoint the feed and extend the host pin,
// mirroring the GCONVERTER_MW_* convention of internal/mwmanager.
const (
	EnvFeedURL    = "GCONVERTER_UPDATE_API"
	EnvAllowHosts = "GCONVERTER_UPDATE_ALLOW_HOSTS"
)

// FeedErrorKind classifies a feed failure so the App/UI can render the honest state: no published
// release (GitHub 404) is NOT an outage and must read differently from a network failure.
type FeedErrorKind int

const (
	// FeedErrorNone marks a successful fetch.
	FeedErrorNone FeedErrorKind = iota
	// FeedErrorNoRelease — GitHub answered 404: the repository has no published release yet.
	FeedErrorNoRelease
	// FeedErrorNetwork — offline, DNS, TLS, timeout or non-404 HTTP failures.
	FeedErrorNetwork
	// FeedErrorMalformed — 200 but unparseable body, unusable tag or missing win64 asset.
	FeedErrorMalformed
)

// FeedError carries the classification plus the human-readable cause.
type FeedError struct {
	Kind   FeedErrorKind
	Reason string
}

func (e *FeedError) Error() string { return e.Reason }

// Release is the parsed view of releases/latest.
type Release struct {
	TagName             string
	Major, Minor, Patch int
	// Version is the display form under the legacy ToString rule (zero patch omitted): "2.2".
	Version string
	// VersionFull is always the three-segment form ("2.2.0") — used for asset-name candidates.
	VersionFull string
	// HTMLURL is the release page (the manual-download escape hatch).
	HTMLURL string

	// Archive asset (never nil on a successful fetch).
	AssetName string
	AssetURL  string
	AssetSize int64
	// ArchiveSHA256 is the lowercase hex digest pin ("" when the release carries no checksum).
	ArchiveSHA256 string
	// ChecksumSource records where the pin came from ("" when unverified).
	ChecksumSource string
}

// Newer reports whether this release is newer than (major, minor, patch) under the frozen
// versionNewer semantics (Major→Minor→Patch, app_upgrade.go / legacy Version.cs:75-90).
func (r *Release) Newer(major, minor, patch int) bool {
	return versionNewer(r.Major, r.Minor, r.Patch, major, minor, patch)
}

// versionNewer mirrors the legacy Version operator chain (the app package keeps its own frozen
// copy; this one keeps the updater self-contained for the download/apply/cleanup gates).
func versionNewer(aMajor, aMinor, aPatch, bMajor, bMinor, bPatch int) bool {
	if aMajor != bMajor {
		return aMajor > bMajor
	}
	if aMinor != bMinor {
		return aMinor > bMinor
	}
	return aPatch > bPatch
}

// displayVersion applies the legacy ToString rule (omit a zero patch).
func displayVersion(major, minor, patch int) string {
	if patch == 0 {
		return fmt.Sprintf("%d.%d", major, minor)
	}
	return fmt.Sprintf("%d.%d.%d", major, minor, patch)
}

var (
	archiveNamePattern  = regexp.MustCompile(`(?i)^GConverter-.*-win64\.zip$`)
	checksumHexPattern  = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	checksumsLineFields = regexp.MustCompile(`[\s]+`)
)

// FetchRelease runs the full feed probe: GET the manifest, parse + select the assets, then fetch
// and parse checksums.txt when present. budget bounds the WHOLE probe (manifest + checksums);
// the pinned checkEndpoint gate applies to every URL (also on redirect, via the client).
func FetchRelease(ctx context.Context, client *http.Client, feedURL string, allowed map[string]bool, budget time.Duration) (*Release, error) {
	if budget <= 0 {
		budget = FeedTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	if err := checkEndpoint(allowed, feedURL); err != nil {
		return nil, &FeedError{Kind: FeedErrorNetwork, Reason: err.Error()}
	}
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, &FeedError{Kind: FeedErrorNetwork, Reason: fmt.Sprintf("malformed feed URL: %v", err)}
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, &FeedError{Kind: FeedErrorNetwork, Reason: fmt.Sprintf("feed request failed: %v", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, &FeedError{Kind: FeedErrorNoRelease,
			Reason: "GitHub has no published release for this application yet"}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &FeedError{Kind: FeedErrorNetwork, Reason: fmt.Sprintf("feed returned HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, &FeedError{Kind: FeedErrorNetwork, Reason: fmt.Sprintf("feed body could not be read: %v", err)}
	}
	rel, doc, err := parseReleaseJSON(body)
	if err != nil {
		return nil, err
	}
	if err := checkEndpoint(allowed, rel.AssetURL); err != nil {
		return nil, &FeedError{Kind: FeedErrorMalformed, Reason: fmt.Sprintf("release asset URL rejected: %v", err)}
	}
	// checksums.txt (optional, same budget): its entry wins over the asset digest field.
	for _, a := range doc.Assets {
		if strings.EqualFold(a.Name, "checksums.txt") {
			if err := checkEndpoint(allowed, a.BrowserDownloadURL); err != nil {
				return nil, &FeedError{Kind: FeedErrorMalformed, Reason: fmt.Sprintf("checksums.txt URL rejected: %v", err)}
			}
			sums, cerr := fetchChecksums(cctx, client, a.BrowserDownloadURL)
			if cerr != nil {
				return nil, &FeedError{Kind: FeedErrorMalformed, Reason: fmt.Sprintf("checksums.txt unusable: %v", cerr)}
			}
			if hex, ok := sums[strings.ToLower(rel.AssetName)]; ok {
				rel.ArchiveSHA256 = hex
				rel.ChecksumSource = ChecksumSourceFile
			}
			break
		}
	}
	if rel.ArchiveSHA256 == "" {
		for _, a := range doc.Assets {
			if a.Name == rel.AssetName && strings.HasPrefix(strings.ToLower(a.Digest), "sha256:") {
				if hex := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(a.Digest), "sha256:"))); checksumHexPattern.MatchString(hex) {
					rel.ArchiveSHA256 = hex
					rel.ChecksumSource = ChecksumSourceDigest
				}
				break
			}
		}
	}
	return rel, nil
}

// feedAsset is one assets[] element of releases/latest (only the fields we consume).
type feedAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

// releaseDoc mirrors the JSON shape of releases/latest.
type releaseDoc struct {
	TagName string      `json:"tag_name"`
	HTMLURL string      `json:"html_url"`
	Assets  []feedAsset `json:"assets"`
}

// parseReleaseJSON turns the raw manifest body into a Release (asset selection + tag validation).
// The parsed doc is returned alongside so FetchRelease can consult checksums.txt / digest fields.
func parseReleaseJSON(body []byte) (*Release, *releaseDoc, error) {
	var doc releaseDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, nil, &FeedError{Kind: FeedErrorMalformed, Reason: fmt.Sprintf("release manifest is not valid JSON: %v", err)}
	}
	major, minor, patch, ok := parseTag(doc.TagName)
	if !ok {
		return nil, nil, &FeedError{Kind: FeedErrorMalformed,
			Reason: fmt.Sprintf("release tag %q is not a version (expected v2.2.2)", doc.TagName)}
	}
	rel := &Release{
		TagName:     strings.TrimSpace(doc.TagName),
		Major:       major,
		Minor:       minor,
		Patch:       patch,
		Version:     displayVersion(major, minor, patch),
		VersionFull: fmt.Sprintf("%d.%d.%d", major, minor, patch),
		HTMLURL:     doc.HTMLURL,
	}
	var fallback *feedAsset
	for i := range doc.Assets {
		a := &doc.Assets[i]
		if strings.EqualFold(a.Name, expectedAssetName(rel)) || strings.EqualFold(a.Name, expectedAssetNameDisplay(rel)) {
			rel.bindAsset(a)
			return rel, &doc, nil
		}
		if archiveNamePattern.MatchString(a.Name) {
			if fallback != nil {
				return nil, nil, &FeedError{Kind: FeedErrorMalformed,
					Reason: "the release carries several *-win64.zip archives and none matches the tag"}
			}
			fallback = a
		}
	}
	if fallback != nil {
		rel.bindAsset(fallback)
		return rel, &doc, nil
	}
	return nil, nil, &FeedError{Kind: FeedErrorMalformed,
		Reason: fmt.Sprintf("the release carries no %s asset", expectedAssetName(rel))}
}

// bindAsset copies one manifest asset into the Release. The raw asset list stays reachable
// (Release.rawAssets) so the digest fallback can look the chosen asset up by name.
func (r *Release) bindAsset(a *feedAsset) {
	r.AssetName = a.Name
	r.AssetURL = a.BrowserDownloadURL
	r.AssetSize = a.Size
}

func expectedAssetName(r *Release) string {
	return fmt.Sprintf("GConverter-%s-win64.zip", r.VersionFull)
}

func expectedAssetNameDisplay(r *Release) string {
	return fmt.Sprintf("GConverter-%s-win64.zip", r.Version)
}

// parseTag strips a leading "v" and reads Major.Minor[.Patch] (two-segment tags mean patch 0,
// matching the legacy display rule; more segments are rejected to stay honest about semver).
func parseTag(tag string) (major, minor, patch int, ok bool) {
	t := strings.TrimSpace(tag)
	t = strings.TrimPrefix(t, "v")
	t = strings.TrimPrefix(t, "V")
	parts := strings.Split(t, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	nums := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return 0, 0, 0, false
		}
		nums[i] = n
	}
	return nums[0], nums[1], nums[2], true
}

// fetchChecksums downloads + parses a checksums.txt body:
//
//	<64-hex>  GConverter-2.2.2-win64.zip
//	<64-hex> *GConverter-2.2.2-win64.
//
// (coreutils text mode and binary mode, CRLF tolerated, blank lines skipped). Keys are the
// lowercased BASENAMES so paths inside the file never matter.
func fetchChecksums(ctx context.Context, client *http.Client, url string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxChecksumsBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxChecksumsBytes {
		return nil, fmt.Errorf("checksums.txt exceeds %d bytes", MaxChecksumsBytes)
	}
	return parseChecksums(string(body))
}

func parseChecksums(body string) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := checksumsLineFields.Split(line, 2)
		if len(fields) != 2 || !checksumHexPattern.MatchString(fields[0]) {
			return nil, fmt.Errorf("malformed line %q", line)
		}
		name := strings.TrimSpace(fields[1])
		name = strings.TrimPrefix(name, "*") // binary-mode marker
		if name == "" {
			return nil, fmt.Errorf("checksum line without a file name: %q", line)
		}
		out[strings.ToLower(baseName(name))] = strings.ToLower(fields[0])
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("checksums.txt lists no entries")
	}
	return out, nil
}

// baseName accepts both slash styles (the file may be produced on Linux or Windows).
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// feedURLOrEnv resolves the effective feed endpoint (GCONVERTER_UPDATE_API override).
func feedURLOrEnv() string {
	if u := strings.TrimSpace(os.Getenv(EnvFeedURL)); u != "" {
		return u
	}
	return DefaultFeedURL
}

// allowedHostsFor builds the pin set (+ GCONVERTER_UPDATE_ALLOW_HOSTS extension, test/CI only).
func allowedHostsFor(extra []string) map[string]bool {
	hosts := AllowedHosts()
	for _, h := range extra {
		if h = strings.TrimSpace(strings.ToLower(h)); h != "" {
			hosts[h] = true
		}
	}
	return hosts
}

// AllowedHosts is the redirect-safe GitHub host set: the API host plus every documented release
// asset redirect target. HTTPS is mandatory on every hop (checkEndpoint).
func AllowedHosts() map[string]bool {
	return map[string]bool{
		"api.github.com":                       true,
		"github.com":                           true,
		"codeload.github.com":                  true,
		"objects.githubusercontent.com":        true,
		"release-assets.githubusercontent.com": true,
	}
}

func hostsFromEnv() []string {
	raw := os.Getenv(EnvAllowHosts)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return strings.Split(raw, ",")
}
