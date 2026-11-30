package updater

// livefeed_test.go — the LIVE feed smoke probe, OFF unless explicitly gated (FC-style convention
// of tests/stress). Run: GCONVERTER_LIVE_FEED=1 go test -count=1 -run TestLiveFeed ./internal/updater/
// It hits api.github.com with the shipped defaults and asserts the honest outcome: either a clean
// "no published release yet" state (today's reality: the repository has no release yet → HTTP 404)
// or a real release / clearly-classified network failure. No panic, no dialog path, no writes.

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLiveFeedGracefulWithoutRelease(t *testing.T) {
	if os.Getenv("GCONVERTER_LIVE_FEED") != "1" {
		t.Skip("live network probe — set GCONVERTER_LIVE_FEED=1 to run")
	}
	var logs []string
	m := New(Options{Log: func(f string, args ...any) { logs = append(logs, f) }})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rel, err := m.Check(ctx)
	st := m.Status()
	if err != nil {
		fe, ok := err.(*FeedError)
		if !ok {
			t.Fatalf("live probe must classify failures as FeedError, got %T: %v", err, err)
		}
		t.Logf("live feed classified: kind=%d reason=%s", fe.Kind, fe.Reason)
		if st.State != StateIdle || st.CheckError == "" {
			t.Fatalf("failed live check must leave idle cannot-check state: %+v", st)
		}
		if fe.Kind == FeedErrorNoRelease && !st.NoRelease {
			t.Fatalf("404 must surface as NoRelease for the UI: %+v", st)
		}
		return
	}
	t.Logf("live release: tag=%s version=%s asset=%s size=%d checksum=%q",
		rel.TagName, rel.Version, rel.AssetName, rel.AssetSize, rel.ChecksumSource)
	if st.CheckError != "" {
		t.Fatalf("successful live check must clear the cannot-check note: %+v", st)
	}
}
