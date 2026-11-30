package updater

// feed_test.go — the GitHub Releases feed contract against an httptest fake API. Covers newer /
// equal / older tags, 404 (no published release), offline / non-200, malformed JSON, unusable
// tags, missing or ambiguous archives, the checksums.txt pin, the GitHub asset-digest fallback
// and the host/scheme gates. NO test touches the real network.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newFeedServer runs the given handler on a loopback TLS server and pins ONLY 127.0.0.1 in the
// updater allow-list (httptest's host), so every redirect/URL gate stays active in tests.
func newFeedServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return srv
}

var testAllowed = map[string]bool{"127.0.0.1": true}

func fetchFeed(t *testing.T, srv *httptest.Server) (*Release, error) {
	t.Helper()
	return FetchRelease(context.Background(), srv.Client(), srv.URL+"/latest", testAllowed, 3*time.Second)
}

func mustUA(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Header.Get("User-Agent") != UserAgent {
		t.Errorf("request must carry User-Agent %q, got %q", UserAgent, r.Header.Get("User-Agent"))
	}
}

// TestFeedHappyPathChecksums pins the full contract: tag parse, asset pick, checksums.txt digest,
// display rules and the versionNewer semantics.
func TestFeedHappyPathChecksums(t *testing.T) {
	zip := []byte("release-bytes")
	sum := sha256.Sum256(zip)
	hexSum := hex.EncodeToString(sum[:])
	var srv *httptest.Server
	srv = newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
		mustUA(t, r)
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":"v2.2.2","html_url":"https://github.com/apkgap/GConverter/releases/tag/v2.2.2","assets":[
				{"name":"GConverter-2.2.2-win64.zip","size":%d,"browser_download_url":"%s/zip"},
				{"name":"checksums.txt","size":80,"browser_download_url":"%s/sums"}]}`,
				len(zip), srv.URL, srv.URL)
		case "/zip":
			_, _ = w.Write(zip)
		case "/sums":
			fmt.Fprintf(w, "%s  GConverter-2.2.2-win64.zip\r\n", hexSum)
		default:
			http.NotFound(w, r)
		}
	})
	rel, err := fetchFeed(t, srv)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if rel.Major != 2 || rel.Minor != 2 || rel.Patch != 2 || rel.Version != "2.2.2" || rel.VersionFull != "2.2.2" {
		t.Fatalf("version parsed wrong: %+v", rel)
	}
	if rel.AssetName != "GConverter-2.2.2-win64.zip" || rel.AssetSize != int64(len(zip)) {
		t.Fatalf("asset selection wrong: %+v", rel)
	}
	if rel.HTMLURL == "" || !strings.HasPrefix(rel.HTMLURL, "https://github.com/") {
		t.Fatalf("release page URL missing: %+v", rel)
	}
	if rel.ArchiveSHA256 != hexSum || rel.ChecksumSource != ChecksumSourceFile {
		t.Fatalf("checksums.txt pin missing: %+v", rel)
	}
	if !rel.Newer(2, 2, 0) {
		t.Fatal("2.2.2 must be newer than 2.2.0 (Major→Minor→Patch)")
	}
	if rel.Newer(2, 2, 2) || rel.Newer(2, 2, 3) || rel.Newer(3, 0, 0) {
		t.Fatal("equal/older releases must not report newer")
	}
}

func TestFeedZeroPatchDisplay(t *testing.T) {
	var srv *httptest.Server
	srv = newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			fmt.Fprintf(w, `{"tag_name":"v2.3.0","assets":[{"name":"GConverter-2.3-win64.zip","size":2,"browser_download_url":"%s/zip"}]}`, srv.URL)
			return
		}
		if r.URL.Path == "/zip" {
			_, _ = w.Write([]byte("zz"))
			return
		}
		http.NotFound(w, r)
	})
	rel, err := fetchFeed(t, srv)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if rel.Version != "2.3" || rel.VersionFull != "2.3.0" {
		t.Fatalf("zero-patch display rule broken: %+v", rel)
	}
	// the historical 2-segment asset name is accepted via the display-version candidate
	if rel.AssetName != "GConverter-2.3-win64.zip" {
		t.Fatalf("fallback asset pick wrong: %+v", rel)
	}
	if rel.ArchiveSHA256 != "" || rel.ChecksumSource != "" {
		t.Fatal("no checksum assets must mean unverified")
	}
}

func TestFeedAssetDigestFallback(t *testing.T) {
	zip := []byte("release-bytes")
	sum := sha256.Sum256(zip)
	var srv *httptest.Server
	srv = newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			fmt.Fprintf(w, `{"tag_name":"v9.0.0","assets":[{"name":"GConverter-9.0.0-win64.zip","size":%d,"browser_download_url":"%s/zip","digest":"sha256:%s"}]}`,
				len(zip), srv.URL, hex.EncodeToString(sum[:]))
			return
		}
		if r.URL.Path == "/zip" {
			_, _ = w.Write(zip)
			return
		}
		http.NotFound(w, r)
	})
	rel, err := fetchFeed(t, srv)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if rel.ArchiveSHA256 != hex.EncodeToString(sum[:]) || rel.ChecksumSource != ChecksumSourceDigest {
		t.Fatalf("asset digest fallback missing: %+v", rel)
	}
}

func TestFeedChecksumsWinsOverDigest(t *testing.T) {
	zip := []byte("release-bytes")
	good := sha256.Sum256(zip)
	var srv *httptest.Server
	srv = newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.0.0","assets":[
				{"name":"GConverter-9.0.0-win64.zip","size":%d,"browser_download_url":"%s/zip","digest":"sha256:%s"},
				{"name":"checksums.txt","size":10,"browser_download_url":"%s/sums"}]}`,
				len(zip), srv.URL, strings.Repeat("0", 64), srv.URL)
		case "/sums":
			fmt.Fprintf(w, "%s GConverter-9.0.0-win64.zip\n", hex.EncodeToString(good[:]))
		case "/zip":
			_, _ = w.Write(zip)
		default:
			http.NotFound(w, r)
		}
	})
	rel, err := fetchFeed(t, srv)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if rel.ChecksumSource != ChecksumSourceFile || rel.ArchiveSHA256 != hex.EncodeToString(good[:]) {
		t.Fatalf("checksums.txt must win over the digest field: %+v", rel)
	}
}

func TestFeedNoRelease404(t *testing.T) {
	srv := newFeedServer(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	_, err := fetchFeed(t, srv)
	fe, ok := err.(*FeedError)
	if !ok || fe.Kind != FeedErrorNoRelease {
		t.Fatalf("want FeedErrorNoRelease, got %T %v", err, err)
	}
	if !strings.Contains(fe.Reason, "no published release") {
		t.Fatalf("404 reason must read as no-release, got %q", fe.Reason)
	}
}

func TestFeedNon200AndOffline(t *testing.T) {
	srv := newFeedServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	_, err := fetchFeed(t, srv)
	fe, ok := err.(*FeedError)
	if !ok || fe.Kind != FeedErrorNetwork {
		t.Fatalf("want FeedErrorNetwork for HTTP 500, got %T %v", err, err)
	}
	dead := httptest.NewTLSServer(http.NotFoundHandler())
	deadURL := dead.URL + "/latest"
	dead.Close()
	_, err = FetchRelease(context.Background(), NewClient(testAllowed), deadURL, testAllowed, 2*time.Second)
	if err == nil {
		t.Fatal("closed server must fail the probe cleanly")
	}
	if fe, ok := err.(*FeedError); !ok || fe.Kind != FeedErrorNetwork {
		t.Fatalf("want FeedErrorNetwork for offline, got %T %v", err, err)
	}
}

func TestFeedGarbageManifests(t *testing.T) {
	cases := []struct{ name, body, wantSub string }{
		{"not json", `<?xml version="1.0"?><Version/>`, "not valid JSON"},
		{"bad tag", `{"tag_name":"banana","assets":[]}`, "not a version"},
		{"no assets", `{"tag_name":"v9.9.9","assets":[]}`, "no GConverter-9.9.9-win64.zip asset"},
		{"two mismatched archives", `{"tag_name":"v9.9.9","assets":[
			{"name":"GConverter-1.0-win64.zip","size":1,"browser_download_url":"https://127.0.0.1:9/a.zip"},
			{"name":"GConverter-2.0-win64.zip","size":1,"browser_download_url":"https://127.0.0.1:9/b.zip"}]}`, "several *-win64.zip"},
		{"host-pinned asset outside allow-list", `{"tag_name":"v9.9.9","assets":[
			{"name":"GConverter-9.9.9-win64.zip","size":1,"browser_download_url":"https://evil.example.com/x.zip"}]}`, "asset URL rejected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/latest" {
					_, _ = w.Write([]byte(tc.body))
					return
				}
				http.NotFound(w, r)
			})
			_, err := fetchFeed(t, srv)
			fe, ok := err.(*FeedError)
			if !ok || fe.Kind != FeedErrorMalformed {
				t.Fatalf("want FeedErrorMalformed, got %T %v", err, err)
			}
			if !strings.Contains(fe.Reason, tc.wantSub) {
				t.Fatalf("reason %q must contain %q", fe.Reason, tc.wantSub)
			}
		})
	}
}

func TestFeedChecksumsFetchFailureIsCleanError(t *testing.T) {
	var srv *httptest.Server
	srv = newFeedServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			fmt.Fprintf(w, `{"tag_name":"v9.0.0","assets":[
				{"name":"GConverter-9.0.0-win64.zip","size":1,"browser_download_url":"%s/zip"},
				{"name":"checksums.txt","size":1,"browser_download_url":"%s/sums"}]}`, srv.URL, srv.URL)
			return
		}
		if r.URL.Path == "/sums" { // malformed list
			_, _ = w.Write([]byte("this is not a checksum list\n"))
			return
		}
		http.NotFound(w, r)
	})
	_, err := fetchFeed(t, srv)
	fe, ok := err.(*FeedError)
	if !ok || fe.Kind != FeedErrorMalformed || !strings.Contains(fe.Reason, "checksums.txt") {
		t.Fatalf("want checksums rejection, got %T %v", err, err)
	}
}

func TestEndpointGates(t *testing.T) {
	if err := checkEndpoint(map[string]bool{"api.github.com": true}, "http://api.github.com/x"); err == nil {
		t.Fatal("non-HTTPS must always be refused")
	}
	if err := checkEndpoint(map[string]bool{"api.github.com": true}, "https://notgithub.com/x"); err == nil {
		t.Fatal("unpinned host must be refused")
	}
	if err := checkEndpoint(nil, "https://anywhere.example/x"); err != nil {
		t.Fatalf("empty pin set (unit-test convention) must pass: %v", err)
	}
	for h := range AllowedHosts() {
		if err := checkEndpoint(AllowedHosts(), "https://"+h+"/x"); err != nil {
			t.Fatalf("shipped pin must accept %s: %v", h, err)
		}
	}
}

func TestParseTagRules(t *testing.T) {
	if maj, min, pat, ok := parseTag("v2.2"); !ok || maj != 2 || min != 2 || pat != 0 {
		t.Fatalf("two-segment tag: %d.%d.%d ok=%v", maj, min, pat, ok)
	}
	if _, _, _, ok := parseTag("2.2.2"); !ok {
		t.Fatal("plain semver tag must parse")
	}
	for _, bad := range []string{"", "release-7", "v1", "v1.2.3.4", "v2.x.1", "v-1.2.3"} {
		if _, _, _, ok := parseTag(bad); ok {
			t.Fatalf("tag %q must fail", bad)
		}
	}
}

func TestVersionNewerSemantics(t *testing.T) {
	triples := []struct {
		a, b [3]int
		want bool
	}{
		{[3]int{2, 2, 2}, [3]int{2, 2, 0}, true},
		{[3]int{2, 3, 0}, [3]int{2, 2, 9}, true},
		{[3]int{3, 0, 0}, [3]int{2, 9, 9}, true},
		{[3]int{2, 2, 0}, [3]int{2, 2, 0}, false},
		{[3]int{2, 1, 9}, [3]int{2, 2, 0}, false},
		{[3]int{1, 9, 9}, [3]int{2, 0, 0}, false},
	}
	for _, tc := range triples {
		if got := versionNewer(tc.a[0], tc.a[1], tc.a[2], tc.b[0], tc.b[1], tc.b[2]); got != tc.want {
			t.Fatalf("versionNewer(%v,%v)=%v want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestParseChecksums(t *testing.T) {
	sums, err := parseChecksums("a665a45920422f9d417e4867efdc4fb8a04a571aa3fbee15cf6b4ed9e9cad22f sub/dir/GConverter-2.2.2-win64.zip\r\nff00ff00ff00ff00ff00ff00ff00ff00ff00ff00ff00ff00ff00ff00ff00ff00 *dbg.zip\n")
	if err != nil {
		t.Fatal(err)
	}
	if sums["gconverter-2.2.2-win64.zip"] != "a665a45920422f9d417e4867efdc4fb8a04a571aa3fbee15cf6b4ed9e9cad22f" {
		t.Fatalf("basename keying wrong: %v", sums)
	}
	if _, ok := sums["dbg.zip"]; !ok {
		t.Fatalf("binary-mode marker not stripped: %v", sums)
	}
	if _, err := parseChecksums("nothex  file.zip\n"); err == nil {
		t.Fatal("non-hex digest must fail")
	}
	if _, err := parseChecksums("\n\n"); err == nil {
		t.Fatal("empty list must fail")
	}
}

func TestParseVersionFields(t *testing.T) {
	if maj, min, pat, ok := parseVersionFields("v2.2.2"); !ok || maj != 2 || min != 2 || pat != 2 {
		t.Fatalf("full form: %d.%d.%d ok=%v", maj, min, pat, ok)
	}
	if maj, min, pat, ok := parseVersionFields("2.2"); !ok || maj != 2 || min != 2 || pat != 0 {
		t.Fatalf("display form: %d.%d.%d ok=%v", maj, min, pat, ok)
	}
	if _, _, _, ok := parseVersionFields("banana"); ok {
		t.Fatal("garbage must fail")
	}
}
