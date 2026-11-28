//go:build windows

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/apkgap/gconverter/internal/domain"
)

// These tests exercise the REAL named pipe \\.\pipe\GConverterIPC on this machine
// (docs/00 § 6 transport contract; the pipe name follows the GConverter rebrand).

func TestPipeRoundTripAndCoalescerFeed(t *testing.T) {
	var mu sync.Mutex
	var received []domain.CLIOptions

	f := NewLocalForwarder()
	f.OnForwarded(func(o domain.CLIOptions) {
		mu.Lock()
		received = append(received, o)
		mu.Unlock()
	})
	if err := f.Start(); err != nil {
		if errors.Is(err, ErrPrimaryAlreadyRunning) {
			t.Skip("a live GConverter primary owns the pipe on this machine")
		}
		t.Fatalf("start: %v", err)
	}
	defer f.Close()

	opts := domain.CLIOptions{
		ConversionPresetName: "Images/To Png",
		InputFiles:           []string{`D:\照片\ไทย (1).bmp`, `\\server\share\ok.jpg`},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.Send(ctx, opts); err != nil {
		t.Fatalf("send: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("forwarded options never reached the handler (n=%d)", n)
		}
		<-time.After(20 * time.Millisecond)
	}
	mu.Lock()
	got := received[0]
	mu.Unlock()
	if got.ConversionPresetName != opts.ConversionPresetName ||
		got.InputFiles[0] != opts.InputFiles[0] || got.InputFiles[1] != opts.InputFiles[1] {
		t.Fatalf("payload corrupted across the wire: %+v", got)
	}
}

func TestPipePing(t *testing.T) {
	f := NewLocalForwarder()
	if err := f.Start(); err != nil {
		if errors.Is(err, ErrPrimaryAlreadyRunning) {
			t.Skip("pipe owned by a live primary")
		}
		t.Fatal(err)
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.Ping(ctx); err != nil {
		t.Fatalf("ping failed: %v", err)
	}
}

func TestPipeSendWithoutServerReportsNoPrimary(t *testing.T) {
	f := NewLocalForwarder() // server NOT started
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := f.Send(ctx, domain.CLIOptions{ConversionPresetName: "X"})
	if err == nil {
		t.Skip("another process owns the pipe on this machine")
	}
	if !(errors.Is(err, ErrPrimaryNotRunning) || errors.Is(err, ErrPrimaryBusy) ||
		strings.Contains(err.Error(), "access denied")) {
		t.Fatalf("unexpected error class: %v", err)
	}
}

func TestPipeMalformedRequestRejected(t *testing.T) {
	f := NewLocalForwarder()
	if err := f.Start(); err != nil {
		if errors.Is(err, ErrPrimaryAlreadyRunning) {
			t.Skip("pipe owned by a live primary")
		}
		t.Fatal(err)
	}
	defer f.Close()

	// Raw client: send a non-JSON line and read the server's structured rejection.
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(PipeName),
		windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("open pipe: %v", err)
	}
	defer windows.CloseHandle(h)

	payload := []byte("this is not json\n")
	var done uint32
	if err := windows.WriteFile(h, payload, &done, nil); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := windows.FlushFileBuffers(h); err != nil {
		t.Fatalf("flush: %v", err)
	}
	buf := make([]byte, 4096)
	deadline := time.Now().Add(3 * time.Second)
	var read []byte
	for time.Now().Before(deadline) {
		var n uint32
		rerr := windows.ReadFile(h, buf, &n, nil)
		read = append(read, buf[:n]...)
		if n > 0 && strings.IndexByte(string(read), '\n') >= 0 {
			break
		}
		if rerr != nil {
			break
		}
	}
	var resp Response
	if jerr := json.Unmarshal([]byte(strings.TrimSpace(string(read))), &resp); jerr != nil {
		t.Fatalf("no structured response, raw=%q", string(read))
	}
	if resp.OK || !strings.Contains(resp.Error, "malformed") {
		t.Fatalf("malformed request must be rejected, got %+v", resp)
	}
}

func TestPipeConcurrentSenders(t *testing.T) {
	var mu sync.Mutex
	count := 0
	f := NewLocalForwarder()
	f.OnForwarded(func(o domain.CLIOptions) {
		mu.Lock()
		count++
		mu.Unlock()
	})
	if err := f.Start(); err != nil {
		if errors.Is(err, ErrPrimaryAlreadyRunning) {
			t.Skip("pipe owned by a live primary")
		}
		t.Fatal(err)
	}
	defer f.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.Send(ctx, domain.CLIOptions{ConversionPresetName: "To Mp3"}); err != nil {
				t.Errorf("send: %v", err)
			}
		}()
	}
	wg.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		c := count
		mu.Unlock()
		if c == 12 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d/12 deliveries", c)
		}
		<-time.After(25 * time.Millisecond)
	}
}

// compile-time proof the client/server pair satisfies the frozen domain.Forwarder contract.
var _ domain.Forwarder = (*LocalForwarder)(nil)

// keep unsafe import honest: the dummy-client unblock path uses StringToUTF16Ptr internally;
// this assertion documents that windows.Handle is the transport primitive type.
var _ = unsafe.Sizeof(windows.Handle(0))
