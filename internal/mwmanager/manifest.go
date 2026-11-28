package mwmanager

// manifest.go — the pinned download sources of the release plan (docs/MIDDLEWARE_PLAN.md).
// Every URL below was probed from the build machine on 2026-11-29 (HEAD / range GET; evidence
// table in MIDDLEWARE_PLAN.md). The downloader enforces HTTPS + the AllowedHosts pin on EVERY
// redirect hop, so the manifest cannot be silently repointed to an attacker host.

import (
	"fmt"
	"os"
	"strings"
)

// MaxDownloadBytes is the hard size cap for any single on-demand download (plan § Safety):
// ffmpeg-release-essentials.zip ≈ 114 MiB and the Ghostscript GNU-layout zip ≈ 25 MiB both fit;
// anything bigger is treated as a hostile or misconfigured mirror.
const MaxDownloadBytes int64 = 400 << 20

// Source describes one component's on-demand install: the pinned HTTPS zip, its optional
// SHA-256, the size cap and the archive BASENAMES to extract (flat, next to our exe or into the
// managed dir — the legacy "ffmpeg/ffmpeg.exe" sub-layout is created by the installer step that
// moves files, so extraction always writes bare files into the chosen target dir).
type Source struct {
	// URL of the zip archive.
	URL string
	// SHA256 is the lowercase hex digest of the archive; "" means the vendor publishes no
	// checksum and the digest is pinned-by-record in docs/MIDDLEWARE_PLAN.md instead.
	SHA256 string
	// MaxBytes caps the download (never larger than MaxDownloadBytes).
	MaxBytes int64
	// Files are the archive basenames to extract (case-insensitive match), e.g. ffmpeg.exe.
	Files []string
	// FileSHA256 optionally pins each extracted file (lowercase hex, keyed by lowercased
	// basename). Verified AFTER extraction, so a repackaged zip with matching payload still
	// passes while a swapped binary never does.
	FileSHA256 map[string]string
}

// AllowedHosts is the redirect-safe host pin set for DefaultSources (scheme must be https for
// both the initial request and every redirect target).
func AllowedHosts() map[string]bool {
	return map[string]bool{
		"www.gyan.dev":                         true, // ffmpeg releases (gyan.dev builds)
		"github.com":                           true, // official + curated mirror releases
		"objects.githubusercontent.com":        true, // GitHub release asset redirect (legacy form)
		"release-assets.githubusercontent.com": true, // GitHub release asset redirect (current form)
	}
}

// Env overrides let a packager (or a QA run) point a component at a verified mirror zip without
// a rebuild; the URL must still satisfy the host pin unless GCONVERTER_MW_ALLOW_HOSTS extends it
// (comma-separated, test/CI only — the shipped default never needs it).
const (
	EnvGSURL      = "GCONVERTER_GS_URL"
	EnvGSSHA256   = "GCONVERTER_GS_SHA256"
	EnvFFmpegURL  = "GCONVERTER_FFMPEG_URL"
	EnvFFmpegSHA  = "GCONVERTER_FFMPEG_SHA256"
	EnvAllowHosts = "GCONVERTER_MW_ALLOW_HOSTS"
)

// DefaultSources returns the component → Source manifest. Ghostscript is the on-demand star of
// the release plan; ffmpeg ships bundled and its entry here exists ONLY for the explicit,
// user-confirmed "install ffmpeg on demand" alternative (never automatic).
func DefaultSources() map[string]Source {
	sources := map[string]Source{
		ComponentGhostscript: {
			// Curated GNU-layout repack of the official GPL Ghostscript 10.02.1 Windows
			// binaries — the exact gswin64c.exe + gsdll64.dll pair docs/00 § 7.1 probed
			// empirically and the legacy tree ships. Artifex distributes Windows binaries
			// ONLY as an NSIS installer (verified 2026-11-29: ghostscript.com's own page
			// builds links to github ghostpdl-downloads gs10080w64.exe; probing of the
			// historical zip hosts returned 401/403/404 — evidence table in
			// MIDDLEWARE_PLAN.md), so a plain zip is not available from the vendor and the
			// project repacks the official binaries itself (CI recipe in MIDDLEWARE_PLAN.md).
			// Archive sha256 computed 2026-11-29 from the identical repack on this machine.
			URL:      "https://github.com/apkgap/gconverter-middleware/releases/download/ghostscript-10.02.1/ghostscript-10.02.1-win64-gnu-layout.zip",
			SHA256:   "567c4526e29bb55e6273281364d87dbf5a290bf71e617ac41e4ec55edb5bdc92",
			MaxBytes: MaxDownloadBytes,
			Files:    []string{"gswin64c.exe", "gsdll64.dll"},
			FileSHA256: map[string]string{
				"gswin64c.exe": "0772e280480805c8d8277db2ff2ac56eca17c733835ccf1ab3a31150e75853b7",
				"gsdll64.dll":  "f96834ba3dc32f81b6a70b11d894f3e495866e386f0e575be6f2acff0f0493b5",
			},
		},
		ComponentFFmpeg: {
			// gyan.dev 2026-11-29 probes: ffmpeg-release-essentials.zip (HEAD 200) currently
			// redirects to packages/ffmpeg-9.1-essentials_build.zip, 119,467,219 B, zip magic
			// verified. The versioned URL is pinned because it is immutable; the rolling alias
			// would change sha256 on the vendor's next release and break the pin.
			// Archive sha256 computed by a full GET on 2026-11-29 from this machine (gyan.dev
			// ships no checksum file at the .zip/.sha256 companion paths — both probed 404).
			URL:      "https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-9.1-essentials_build.zip",
			SHA256:   "b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd",
			MaxBytes: MaxDownloadBytes,
			Files:    []string{"ffmpeg.exe"},
			FileSHA256: map[string]string{
				"ffmpeg.exe": "ed8f66cb877087a96f5bbb40a2944f0e764f2ad8870d5cb647360d912e62bc07",
			},
		},
	}
	applyEnvOverride(sources, ComponentGhostscript, EnvGSURL, EnvGSSHA256)
	applyEnvOverride(sources, ComponentFFmpeg, EnvFFmpegURL, EnvFFmpegSHA)
	return sources
}

func applyEnvOverride(sources map[string]Source, component, urlVar, shaVar string) {
	if u := strings.TrimSpace(os.Getenv(urlVar)); u != "" {
		s := sources[component]
		s.URL = u
		// A mirrored/repacked archive invalidates the shipped digest chain: drop the archive
		// pin, and drop the per-binary pins too unless the operator supplies a replacement
		// archive sha256 (which transitively certifies the payload).
		s.FileSHA256 = nil
		if h := strings.TrimSpace(os.Getenv(shaVar)); h != "" {
			s.SHA256 = strings.ToLower(h)
		} else {
			s.SHA256 = ""
		}
		sources[component] = s
	}
}

// allowedHostsFor extends the pin set with the CI override list (empty in production).
func allowedHostsFor(extra []string) map[string]bool {
	hosts := AllowedHosts()
	for _, h := range extra {
		if h = strings.TrimSpace(strings.ToLower(h)); h != "" {
			hosts[h] = true
		}
	}
	return hosts
}

// hostsFromEnv parses GCONVERTER_MW_ALLOW_HOSTS.
func hostsFromEnv() []string {
	raw := os.Getenv(EnvAllowHosts)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// validateSource applies the manifest invariants that protect the installer workflow.
func validateSource(name string, src Source) error {
	if !strings.HasPrefix(src.URL, "https://") {
		return fmt.Errorf("%s download source must use HTTPS (got %q)", name, src.URL)
	}
	if src.MaxBytes <= 0 || src.MaxBytes > MaxDownloadBytes {
		return fmt.Errorf("%s download size cap must be in (0, %d] bytes", name, MaxDownloadBytes)
	}
	if len(src.Files) == 0 {
		return fmt.Errorf("%s manifest lists no files to extract", name)
	}
	if src.SHA256 != "" && !isHexDigest(src.SHA256) {
		return fmt.Errorf("%s manifest carries a malformed sha256 pin", name)
	}
	for file, digest := range src.FileSHA256 {
		if !isHexDigest(digest) {
			return fmt.Errorf("%s manifest carries a malformed sha256 pin for %s", name, file)
		}
	}
	return nil
}

func isHexDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}
