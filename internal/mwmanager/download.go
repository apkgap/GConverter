package mwmanager

// download.go — the stdlib-only HTTPS downloader shared by every on-demand install
// (docs/MIDDLEWARE_PLAN.md § Download workflow). No resume: each attempt streams the object into
// a temp file and validates the whole-body SHA-256 before anything is kept.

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
	"time"
)

// dialTimeout is the connection-establishment budget for every on-demand request (plan § Safety).
const dialTimeout = 30 * time.Second

// NewClient builds the default pinned HTTP client: TLS 1.2 minimum, 30 s dial + 30 s TLS-handshake
// timeouts, and a CheckRedirect gate against the manifest host pin set. Manager.New wraps any
// injected client with the same gate, so redirects can never escape the allow-list.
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
			return checkEndpoint(allowed, req.URL)
		},
	}
}

// ProgressFunc reports download advancement: done of total bytes (total == 0 when the server
// withheld Content-Length, in which case percent-based UIs should show an indeterminate bar).
type ProgressFunc func(done, total int64)

// download streams src.URL into destinationPath under ctx's cancel/deadline, enforcing the size
// cap (from Content-Length AND while streaming) and the archive SHA-256 pin when set. On ANY
// failure the partial file is deleted (plan § Safety: delete partial on failure). Returns the
// verified byte count.
func (m *Manager) download(ctx context.Context, src Source, destinationPath string, progress ProgressFunc) (int64, error) {
	if err := checkEndpointFunc(m.allowed, src.URL); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return 0, fmt.Errorf("malformed download URL: %w", err)
	}
	req.Header.Set("User-Agent", "GConverter middleware installer")

	resp, err := m.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("download request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download failed: HTTP %d from the mirror", resp.StatusCode)
	}
	if resp.ContentLength > src.MaxBytes {
		return 0, fmt.Errorf("archive exceeds the %d byte download cap", src.MaxBytes)
	}

	out, err := os.Create(destinationPath)
	if err != nil {
		return 0, fmt.Errorf("cannot create the download file: %w", err)
	}
	hasher := sha256.New()
	capped := &sizeCapReader{r: io.TeeReader(resp.Body, hasher), limit: src.MaxBytes, total: resp.ContentLength}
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
				return 0, fmt.Errorf("archive exceeds the %d byte download cap", src.MaxBytes)
			}
			return 0, fmt.Errorf("download stream failed: %w", streamErr)
		}
		return 0, fmt.Errorf("cannot flush the download file: %w", cerr)
	}
	if capped.overLimit {
		_ = os.Remove(destinationPath)
		return 0, fmt.Errorf("archive exceeds the %d byte download cap", src.MaxBytes)
	}
	if src.SHA256 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if subtle.ConstantTimeCompare([]byte(got), []byte(src.SHA256)) != 1 {
			_ = os.Remove(destinationPath)
			return 0, fmt.Errorf("archive sha256 mismatch (want %s, got %s)", src.SHA256, got)
		}
	}
	return done, nil
}

// checkEndpointFunc is the standalone gate applied to raw URL strings: scheme https always, and
// the host pin whenever a non-empty allow-list is supplied (an empty list means the caller — a
// unit test — pins nothing). Used for the initial URL and wrapped into the client's
// CheckRedirect for every hop.
func checkEndpointFunc(allowed map[string]bool, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("malformed download URL: %w", err)
	}
	return checkEndpoint(allowed, u)
}

func checkEndpoint(allowed map[string]bool, u *url.URL) error {
	if u.Scheme != "https" {
		return fmt.Errorf("refusing non-HTTPS endpoint %q", u.String())
	}
	if len(allowed) > 0 && !allowed[u.Hostname()] {
		return fmt.Errorf("host %q is not in the pinned download allow-list", u.Hostname())
	}
	return nil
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
