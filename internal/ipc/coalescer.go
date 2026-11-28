package ipc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// PipeName is the auxiliary control channel shared by the primary instance (server) and every
// short-lived forwarder: second instances that skip the Wails channel, and cmd/shell-launcher
// (docs/00 § 6, docs/03 § 6.1, AGENTS.md § 3.2.2). The normative second-instance route stays the
// Wails SingleInstanceLock; the pipe is supplementary and never the only path — callers must
// handle ErrPrimaryNotRunning / ErrPrimaryBusy by falling back to a direct process launch.
const PipeName = `\\.\pipe\GConverterIPC`

// ClaimIngestionEndpoint result codes (Phase-3 D-6: the named pipe, claimed in main() BEFORE
// wails.Run, is the authoritative single-instance gate under launcher burst storms).
const (
	// ClaimWon — this process now owns the pipe endpoint.
	ClaimWon = iota
	// ClaimBusy — a live primary owns it; forward the batch and exit.
	ClaimBusy
	// ClaimError — transport unavailable; proceed as a plain Wails-single-instance app.
	ClaimError
)

// Protocol errors.
var (
	// ErrPrimaryNotRunning means no instance owns the pipe (ERROR_FILE_NOT_FOUND on CreateFile).
	ErrPrimaryNotRunning = errors.New("no GConverter primary instance is listening on the IPC pipe")
	// ErrPrimaryBusy means the pipe existed but every instance was busy until the deadline
	// (ERROR_PIPE_BUSY + WaitNamedPipe retry pattern).
	ErrPrimaryBusy = errors.New("GConverter IPC pipe is busy")
	// ErrUnsupportedPlatform guards the Windows-only named-pipe transport.
	ErrUnsupportedPlatform = errors.New("named-pipe transport requires windows")
	// ErrPrimaryAlreadyRunning is returned by PipeServer.Start when another process already owns
	// the first pipe instance (FILE_FLAG_FIRST_PIPE_INSTANCE → ERROR_ACCESS_DENIED).
	ErrPrimaryAlreadyRunning = errors.New("another GConverter instance already owns the IPC pipe")
	// ErrPayloadTooLarge rejects messages above the read buffer.
	ErrPayloadTooLarge = errors.New("IPC message exceeds the 1 MiB payload limit")
)

// Message schema (newline-delimited JSON over the byte pipe — one request line, one response
// line, then the server disconnects the instance). The request body embeds domain.CLIOptions
// verbatim (its frozen JSON tags, docs/00 § 2.8) — the Wails single-instance channel carries raw
// argv instead; both converge on ParseCommandLine/IngestSecondInstance in the primary.
const (
	// MsgCLI forwards parsed CLI options for coalesced enqueuing.
	MsgCLI = "cli"
	// MsgPing is the supplementary health probe (docs/03 § 6.1: pipe = health/query).
	MsgPing = "ping"
)

// Request is one client message.
type Request struct {
	Type             string             `json:"type"`
	Options          *domain.CLIOptions `json:"options,omitempty"`
	WorkingDirectory string             `json:"workingDirectory,omitempty"`
}

// Response is the server's single reply line.
type Response struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// maxMessageBytes caps a single protocol message (≈10k long paths is generous for the 8000-char
// launcher budget; oversized senders must fall back to --input-files lists).
const maxMessageBytes = 1 << 20

// RegistryWriteMarker lets an installer (internal/shell) flag errors that correspond to the
// legacy coded 0x05 regasm-failure site (Helpers.cs:136/168) without ipc importing shell.
// Precondition failures (not elevated, missing path) must NOT implement it — legacy logged those
// uncoded, so 0x0C/0x0E remain the exit code.
type RegistryWriteMarker interface{ IsRegistryWrite() bool }

// IsRegistryWriteError reports whether err carries the registry-write marker.
func IsRegistryWriteError(err error) bool {
	var m RegistryWriteMarker
	return errors.As(err, &m) && m.IsRegistryWrite()
}

// auditIPCClient forwards the connecting client's SID string (captured under named-pipe
// impersonation on Windows) to the host's diagnostics sink; app.go wires the real logger, tests
// observe deliveries. Default no-op keeps ipc free of a Worker A import.
var auditIPCClient = func(sid string) { _ = sid }

// SetClientAudit installs the primary-side audit hook.
func SetClientAudit(fn func(sid string)) {
	if fn != nil {
		auditIPCClient = fn
	}
}

// ---------------------------------------------------------------------------
// Primary-side pipe server
// ---------------------------------------------------------------------------

// PipeServer listens on PipeName and dispatches one decoded Request per connection. The message
// handler runs on a per-connection goroutine; it must not block long — the response is written
// after it returns.
type PipeServer struct {
	path      string
	onMessage func(Request) Response

	closeCh chan struct{}
	doneCh  chan struct{}
	closed  sync.Once
	started sync.Once
	startMu sync.Mutex
	startEr error
}

// NewPipeServer creates (without starting) the primary-side listener.
func NewPipeServer(onMessage func(Request) Response) *PipeServer {
	return &PipeServer{path: PipeName, onMessage: onMessage,
		closeCh: make(chan struct{}), doneCh: make(chan struct{})}
}

// Start spawns the accept loop. It returns after the FIRST pipe instance has been created, so
// ErrPrimaryAlreadyRunning surfaces synchronously.
func (s *PipeServer) Start() error {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.started.Do(func() {
		firstErr := make(chan error, 1)
		go s.loop(firstErr)
		select {
		case err := <-firstErr:
			s.startEr = err
		case <-time.After(5 * time.Second):
			s.startEr = errors.New("IPC pipe startup timed out")
		}
	})
	return s.startEr
}

// Close stops accepting and releases the pipe resource. In-flight connections drain naturally.
func (s *PipeServer) Close() error {
	s.closed.Do(func() { close(s.closeCh) })
	<-s.doneCh
	return nil
}

func (s *PipeServer) loop(firstErr chan<- error) {
	defer close(s.doneCh)
	err := pipeAcceptLoop(s.path, s.closeCh, func(msg []byte) []byte {
		var req Request
		if err := json.Unmarshal(msg, &req); err != nil {
			return mustJSON(Response{OK: false, Error: "malformed request: " + err.Error()})
		}
		resp := s.dispatch(req)
		return mustJSON(resp)
	}, firstErr)
	if err != nil && firstErr != nil {
		select {
		case firstErr <- err:
		default:
		}
	}
}

func (s *PipeServer) dispatch(req Request) Response {
	switch req.Type {
	case MsgPing:
		return Response{OK: true}
	case MsgCLI:
		if req.Options == nil {
			return Response{OK: false, Error: "cli message without options"}
		}
		if s.onMessage != nil {
			s.onMessage(req)
		}
		return Response{OK: true}
	default:
		return Response{OK: false, Error: fmt.Sprintf("unknown message type %q", req.Type)}
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte(`{"ok":false,"error":"response encode failure"}`)
	}
	return append(b, '\n')
}

// ---------------------------------------------------------------------------
// Second-instance forwarder (implements domain.Forwarder)
// ---------------------------------------------------------------------------

// LocalForwarder couples the primary-side PipeServer with the client dialer, so one object
// satisfies domain.Forwarder for app wiring: Send() is what a SHORT-LIVED second instance (or the
// shell launcher) calls; OnForwarded() registers the primary-side sink that feeds the Coalescer.
type LocalForwarder struct {
	server *PipeServer

	mu          sync.Mutex
	onForwarded func(domain.CLIOptions)
	dialTimeout time.Duration
	waitBudget  time.Duration
}

// NewLocalForwarder builds the transport with dial timing: an open pipe is attempted for up to
// dialBudget total, retrying through ERROR_PIPE_BUSY via WaitNamedPipe (reconnect-on-busy).
func NewLocalForwarder() *LocalForwarder {
	f := &LocalForwarder{dialTimeout: 5000 * time.Millisecond, waitBudget: 450 * time.Millisecond}
	f.server = NewPipeServer(f.handle)
	return f
}

// Start launches the primary-side listener (call once, from OnStartup).
func (f *LocalForwarder) Start() error { return f.server.Start() }

// OnForwarded registers the primary-side callback (domain.Forwarder).
func (f *LocalForwarder) OnForwarded(cb func(domain.CLIOptions)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onForwarded = cb
}

func (f *LocalForwarder) handle(req Request) Response {
	if req.Type != MsgCLI || req.Options == nil {
		return f.server.dispatch(req)
	}
	f.mu.Lock()
	cb := f.onForwarded
	f.mu.Unlock()
	if cb == nil {
		return Response{OK: false, Error: "primary handler not registered yet"}
	}
	opts := *req.Options
	go cb(opts) // never block the pipe instance
	return Response{OK: true}
}

// Send hands a second instance's CLIOptions to the running primary (domain.Forwarder). It is a
// pure client call — safe from any process, including the primary itself (loop-back enqueue).
func (f *LocalForwarder) Send(ctx context.Context, opts domain.CLIOptions) error {
	payload := mustJSON(Request{Type: MsgCLI, Options: &opts, WorkingDirectory: cwdQuiet()})
	return pipeDialSend(PipeName, payload, f.dialTimeout, func() bool {
		select {
		case <-ctx.Done():
			return true
		default:
			return false
		}
	})
}

// Ping probes whether a primary instance answers on the pipe (supplementary health check; the
// shell launcher uses Send's error classes instead).
func (f *LocalForwarder) Ping(ctx context.Context) error {
	payload := mustJSON(Request{Type: MsgPing})
	return pipeDialSend(PipeName, payload, f.dialTimeout, func() bool {
		select {
		case <-ctx.Done():
			return true
		default:
			return false
		}
	})
}

// Close stops the server side (domain.Forwarder).
func (f *LocalForwarder) Close() error { return f.server.Close() }

func cwdQuiet() string {
	d, err := osGetwd()
	if err != nil {
		return ""
	}
	return d
}

// ---------------------------------------------------------------------------
// 150 ms sliding-window batch coalescer
// ---------------------------------------------------------------------------

// Coalescer merges burst second-instance arrivals into ONE enqueue per preset per window
// (docs/03 § 6.1 "batch window of ~150–300 ms to merge bursts before starting the queue drain",
// domain.CoalesceWindow = 150 ms). Every Add slides the flush deadline; the absolute cap
// maxWait guarantees progress under continuous bursts (a 500-file selection split into dozens of
// Explorer launches must not wait forever — flush fires at most maxWait after the FIRST arrival).
type Coalescer struct {
	window  time.Duration
	maxWait time.Duration
	emit    func(domain.EnqueueBatchRequest)
	newID   func() string

	mu      sync.Mutex
	batches map[string]*coalescedBatch // key: preset FullName, case-SENSITIVE (PresetByName parity)
	order   []string                   // preset arrival order (stable enqueue order)
	timer   *time.Timer
	closed  bool
}

type coalescedBatch struct {
	firstSeen time.Time
	paths     []string
}

// NewCoalescer wires the sink; emit is called once per preset per window, from a timer goroutine.
func NewCoalescer(window, maxWait time.Duration, emit func(domain.EnqueueBatchRequest)) *Coalescer {
	if window <= 0 {
		window = domain.CoalesceWindow
	}
	if maxWait <= window {
		maxWait = window * 13 // 150 ms window -> ~1.95 s absolute cap
	}
	return &Coalescer{
		window:  window,
		maxWait: maxWait,
		emit:    emit,
		newID:   randomBatchID,
		batches: map[string]*coalescedBatch{},
	}
}

// Add merges paths into the pending batch for a preset. Empty preset names are legacy
// "files without --conversion-preset" arrivals (docs/03 § 2.5 matrix row "no window") and are
// reported as ignored (false) — the app still raises the window. An empty path list is a no-op.
func (c *Coalescer) Add(presetName string, paths []string) bool {
	if presetName == "" || len(paths) == 0 {
		return false
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	b, exists := c.batches[presetName]
	if !exists {
		b = &coalescedBatch{firstSeen: time.Now()}
		c.batches[presetName] = b
		c.order = append(c.order, presetName)
	}
	b.paths = append(b.paths, paths...)
	overCap := time.Since(b.firstSeen) >= c.maxWait
	c.scheduleLocked(overCap)
	c.mu.Unlock()
	return true
}

// scheduleLocked (re)arms the flush timer: normal arrivals slide the deadline to now+window,
// but an arrival that pushed a batch past the absolute cap forces an immediate flush.
func (c *Coalescer) scheduleLocked(force bool) {
	if force {
		if c.timer != nil {
			c.timer.Stop()
			c.timer = nil
		}
		go c.FlushNow()
		return
	}
	remaining := c.window
	for _, name := range c.order {
		if wait := c.maxWait - time.Since(c.batches[name].firstSeen); wait < remaining {
			remaining = wait
			if remaining <= 0 {
				remaining = time.Millisecond
			}
		}
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(remaining, c.FlushNow)
}

// FlushNow drains every pending batch into one EnqueueBatchRequest each (fresh batch ids,
// arrival order preserved). Safe to call concurrently with Add; emit runs outside the lock.
func (c *Coalescer) FlushNow() {
	c.mu.Lock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	names := c.order
	reqs := make([]domain.EnqueueBatchRequest, 0, len(names))
	for _, name := range names {
		if b, ok := c.batches[name]; ok {
			reqs = append(reqs, domain.EnqueueBatchRequest{
				BatchID:    c.newID(),
				PresetName: name,
				FilePaths:  b.paths,
			})
		}
	}
	c.batches = map[string]*coalescedBatch{}
	c.order = nil
	emit := c.emit
	c.mu.Unlock()

	if emit == nil {
		return
	}
	for _, req := range reqs {
		emit(req)
	}
}

// Close stops accepting new additions and flushes what is pending (shutdown path — nothing may
// be lost when the window exits).
func (c *Coalescer) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	c.FlushNow()
}

func randomBatchID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("b-%d", time.Now().UnixNano())
	}
	return "b-" + hex.EncodeToString(raw[:])
}

// NewBatchID exposes the coalescer's id scheme for direct enqueues (the EnqueueFiles binding in
// app.go creates its own batches outside the 150 ms window).
func NewBatchID() string { return randomBatchID() }
