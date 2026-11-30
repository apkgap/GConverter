package updater

// download.go — the stdlib-only HTTPS downloader for release archives (docs/UPDATE_FLOW.md
// § Safety). No resume: each attempt streams the object into the staging file and validates the
// whole-body SHA-256 (when the release pins one) before anything is kept. On ANY failure the
// partial file is deleted.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// MaxDownloadBytes is the hard size cap for the release archive (300 MB per the update-flow
// contract): the current win64 zip is ~43 MB, so the cap tolerates a few generations of ffmpeg
// growth while rejecting anything hostile or misconfigured.
const MaxDownloadBytes int64 = 300 << 20

// dialTimeout is the connection-establishment budget for every feed/asset request.
const dialTimeout = 30 * time.Second

// NewClient builds the default pinned HTTP client: TLS 1.2 minimum, strict verification (no
// InsecureSkipVerify anywhere), and a CheckRedirect gate against the host pin set, so a redirect
// can never leave the GitHub host family. Manager.New wraps any injected client the same way.
func NewClient(allowed map[string]bool) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   dialTimeout,
			ExpectContinueTimeout: time.Second,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return checkEndpoint(allowed, req.URL.String())
		},
	}
}

// checkEndpoint rejects non-HTTPS endpoints and (when a non-empty pin set is supplied) any host
// outside it. An empty set means the caller — a unit test — pins nothing.
func checkEndpoint(allowed map[string]bool, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("malformed update URL: %w", err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("refusing non-HTTPS update endpoint %q", u.String())
	}
	if len(allowed) > 0 && !allowed[u.Hostname()] {
		return fmt.Errorf("host %q is not in the pinned update allow-list", u.Hostname())
	}
	return nil
}

// ProgressFunc reports download advancement: done of total bytes (total == 0 when the server
// withheld Content-Length — the UI then shows an indeterminate bar).
type ProgressFunc func(done, total int64)

// downloadArchive streams url into destinationPath under ctx's cancel/deadline, enforcing the
// 300 MB cap (from Content-Length AND while streaming) and the optional sha256 pin. It returns
// the verified byte count.
func downloadArchive(ctx context.Context, client *http.Client, allowed map[string]bool, url, destinationPath, wantSHA string, progress ProgressFunc) (int64, error) {
	if err := checkEndpoint(allowed, url); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("malformed download URL: %w", err)
	}
	req.Header.Set("User-Agent", UserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("download request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download failed: HTTP %d from the release host", resp.StatusCode)
	}
	if resp.ContentLength > MaxDownloadBytes {
		return 0, fmt.Errorf("archive exceeds the %d byte download cap", MaxDownloadBytes)
	}

	out, err := os.Create(destinationPath)
	if err != nil {
		return 0, fmt.Errorf("cannot create the download file: %w", err)
	}
	hasher := sha256.New()
	capped := &sizeCapReader{r: io.TeeReader(resp.Body, hasher), limit: MaxDownloadBytes, total: resp.ContentLength}
	buf := make([]byte, 256*1024)
	var done int64
	streamErr := func() error {
		for {
			nr, rerr := capped.Read(buf)
			if nr > 0 {
				if _, werr := out.Write(buf[:nr]); werr != nil {
					return fmt.Errorf("cannot write the download file: %w", werr)
				}
				done += int64(nr)
				if progress != nil {
					progress(done, capped.total)
				}
			}
			if rerr == io.EOF {
				return nil
			}
			if rerr != nil {
				return rerr
			}
		}
	}()
	cerr := out.Close()
	if streamErr != nil || cerr != nil {
		_ = os.Remove(destinationPath)
		if streamErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return 0, ctxErr // caller-visible context.Canceled / DeadlineExceeded
			}
			if capped.overLimit {
				return 0, fmt.Errorf("archive exceeds the %d byte download cap", MaxDownloadBytes)
			}
			return 0, fmt.Errorf("download stream failed: %w", streamErr)
		}
		return 0, fmt.Errorf("cannot flush the download file: %w", cerr)
	}
	if capped.overLimit {
		_ = os.Remove(destinationPath)
		return 0, fmt.Errorf("archive exceeds the %d byte download cap", MaxDownloadBytes)
	}
	if wantSHA != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(got), []byte(strings.ToLower(wantSHA))) != 1 {
			_ = os.Remove(destinationPath)
			return 0, fmt.Errorf("archive sha256 mismatch (want %s, got %s)", wantSHA, got)
		}
	}
	return done, nil
}

// sizeCapReader bounds the stream even when the server lies about (or omits) Content-Length.
type sizeCapReader struct {
	r         io.Reader
	limit     int64
	total     int64
	read      int64
	overLimit bool
}

func (c *sizeCapReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += int64(n)
	if c.read > c.limit {
		c.overLimit = true
		return n, fmt.Errorf("download exceeded the size cap")
	}
	return n, err
}
