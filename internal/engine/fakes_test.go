package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apkgap/gconverter/internal/converter"
	"github.com/apkgap/gconverter/internal/domain"
)

// ---- fake domain.TemplateAPI (Worker A seam; the engine must depend ONLY on the interface) ----

type fakeTemplate struct {
	mu sync.Mutex
	// renderTo overrides the generated path (e.g. == input to trigger the _TEMP dance).
	renderTo  string
	onCDFor   map[string]bool // input prefix → gate flag
	createErr bool            // simulate CreateFolders failure
	invalid   bool            // IsPathValid returns false
	calls     int
}

func (f *fakeTemplate) Render(inputPath string, ot domain.OutputType, template string, numberIndex, numberMax int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.invalid {
		return "not a valid path", nil
	}
	if f.renderTo != "" {
		return f.renderTo, nil
	}
	dir := filepath.Dir(inputPath)
	stem := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	return filepath.Join(dir, stem+"."+ot.FileExtension()), nil
}

func (f *fakeTemplate) UniquePath(path string, blacklist ...string) (string, error) {
	occupied := func(p string) bool {
		for _, b := range blacklist {
			if b == p {
				return true
			}
		}
		_, err := os.Stat(p)
		return err == nil
	}
	if !occupied(path) {
		return path, nil
	}
	dir := filepath.Dir(path)
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	ext := filepath.Ext(path)
	for i := 2; ; i++ {
		c := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if !occupied(c) {
			return c, nil
		}
	}
}

func (f *fakeTemplate) IsPathValid(path string) bool {
	return f != nil && !f.invalid && strings.ContainsAny(path, `:\`) && !strings.HasPrefix(path, "not ")
}
func (f *fakeTemplate) IsDrivePrefixValid(path string) bool { return f.IsPathValid(path) }
func (f *fakeTemplate) DrivePrefix(path string) string      { return filepath.VolumeName(path) }
func (f *fakeTemplate) FileName(path string) string         { return filepath.Base(path) }
func (f *fakeTemplate) Drive(path string) string            { return filepath.VolumeName(path) }
func (f *fakeTemplate) Folders(path string) []string {
	d := filepath.Dir(path)
	return strings.Split(d, string(os.PathSeparator))
}
func (f *fakeTemplate) CreateFolders(filePath string) error {
	if f.createErr {
		return fmt.Errorf("fake create folders failure")
	}
	return os.MkdirAll(filepath.Dir(filePath), 0o755)
}
func (f *fakeTemplate) OnCD(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for prefix, on := range f.onCDFor {
		if strings.HasPrefix(path, prefix) {
			return on
		}
	}
	return false
}
func (f *fakeTemplate) CDATrackNumber(path string) (int, error) { return 1, nil }

// ---- fake converters ----

type behavior struct {
	name       string // backend name
	outputFile bool   // create the output file(s) during Convert
	contents   []byte
	failWith   error         // returned from Convert (nil = success)
	prepareErr error         // returned from Prepare
	initErr    error         // returned from OnOutputPathsAssigned
	block      chan struct{} // when non-nil, Convert waits for it
	progress   []float64     // staged progress values reported during Convert
	userStates []string      // staged user states reported during Convert
	canceled   atomic.Bool
	started    atomic.Bool
	// slots > 1 makes Prepare report several output slots (multi-page PDF / ICO frame set
	// shape) so the grouping tests can assert every slot lands inside the run folder.
	slots int

	// B1 batch-fan seams (engine tests): when batchKey is non-empty the fake declares itself
	// batchable and the engine groups jobs sharing that key into one group.
	batchKey    string
	batchFunc   func(ctx context.Context, items []converter.BatchItem, onDone func(converter.BatchItem, error)) error
	batchCalls  atomic.Int32
	batchMaxRun atomic.Int32
}

type fakeConverter struct {
	b   *behavior
	reg *fakeSource
}

func (c *fakeConverter) Name() string { return c.b.name }

func (c *fakeConverter) Prepare(ctx context.Context, job *domain.Job) (int, error) {
	if c.b.prepareErr != nil {
		return 0, c.b.prepareErr
	}
	if c.b.slots > 1 {
		return c.b.slots, nil
	}
	return 1, nil
}

func (c *fakeConverter) OnOutputPathsAssigned(ctx context.Context, job *domain.Job) error {
	return c.b.initErr
}

func (c *fakeConverter) Convert(ctx context.Context, job *domain.Job) error {
	c.b.started.Store(true)
	for i, p := range c.b.progress {
		select {
		case <-ctx.Done():
			return converter.ErrJobCanceled
		default:
		}
		if c.reg != nil {
			c.reg.report(job.ID, p, nth(c.b.userStates, i))
		}
		time.Sleep(time.Millisecond)
	}
	if c.b.block != nil {
		if c.b.outputFile {
			// Partial output exists at the slot while the (killed) child would be mid-write.
			_ = os.WriteFile(job.OutputPath(), c.b.contents, 0o644)
		}
		select {
		case <-c.b.block:
		case <-ctx.Done():
			return converter.ErrJobCanceled
		}
	}
	if c.b.failWith != nil {
		if c.b.outputFile {
			_ = os.WriteFile(job.OutputPath(), c.b.contents, 0o644) // PARTIAL output
		}
		return c.b.failWith
	}
	if c.b.outputFile {
		if c.b.slots > 1 {
			// Multi-slot converters fill every assigned slot (like the PDF/ICO paths).
			for _, out := range job.OutputPaths {
				if err := os.WriteFile(out, c.b.contents, 0o644); err != nil {
					return err
				}
			}
			return nil
		}
		if err := os.WriteFile(job.OutputPath(), c.b.contents, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (c *fakeConverter) Cancel(job *domain.Job) { c.b.canceled.Store(true) }

// converter.BatchConverter declaration for the engine batch-fan tests. The engine only groups
// jobs when BatchKey is non-empty, so behaviours without a key keep the single path exactly.
func (c *fakeConverter) BatchKey(job *domain.Job) string { return c.b.batchKey }

func (c *fakeConverter) ConvertBatch(ctx context.Context, items []converter.BatchItem,
	onDone func(item converter.BatchItem, err error)) error {
	n := c.b.batchCalls.Add(1)
	if n > c.b.batchMaxRun.Load() {
		c.b.batchMaxRun.Store(n)
	}
	if c.b.batchFunc != nil {
		return c.b.batchFunc(ctx, items, onDone)
	}
	// Default: complete every item by writing the output file (same content as the single path).
	for _, it := range items {
		if c.b.outputFile {
			_ = os.WriteFile(it.OutputPath, c.b.contents, 0o644)
		}
		onDone(it, nil)
	}
	return nil
}

func nth(list []string, i int) string {
	if i < len(list) {
		return list[i]
	}
	if len(list) > 0 {
		return list[len(list)-1]
	}
	return ""
}

type fakeSource struct {
	mu       sync.Mutex
	byExt    map[string]*behavior
	byOT     map[domain.OutputType]*behavior
	defaultB *behavior
	store    map[string]converter.ProgressRecord
	created  []*behavior
}

func (s *fakeSource) ConverterFor(preset *domain.Preset, inputPath string) (domain.Converter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.defaultB
	if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(inputPath)), "."); ext != "" {
		if x, ok := s.byExt[ext]; ok {
			b = x
		}
	}
	if x, ok := s.byOT[preset.OutputType]; ok {
		b = x
	}
	if b == nil {
		return nil, fmt.Errorf("no fake behavior for %s", inputPath)
	}
	conv := &fakeConverter{b: b, reg: s}
	s.created = append(s.created, b)
	return conv, nil
}

func (s *fakeSource) Snapshot(jobID string) (converter.ProgressRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.store[jobID]
	return rec, ok
}

func (s *fakeSource) ClearProgress(jobID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.store, jobID)
}

func (s *fakeSource) report(jobID string, p float64, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.store[jobID]
	rec.Progress = p
	if state != "" {
		rec.UserState = state
	}
	rec.HasSlot = true
	rec.Slot = 0
	s.store[jobID] = rec
}

// ---- helpers to assemble an engine under test ----

type harness struct {
	t           testingT
	e           *Engine
	st          *domain.Settings
	tpl         *fakeTemplate
	src         *fakeSource
	emitted     *recorder
	clip        *recClip
	archiveName string
}

type testingT interface {
	Helper()
	Fatalf(format string, args ...any)
	TempDir() string
	Cleanup(func())
}

type recorder struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	Name    string
	Payload any
}

func (r *recorder) Emit(name string, payload any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, recordedEvent{Name: name, Payload: payload})
}

func (r *recorder) count(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.events {
		if e.Name == name {
			n++
		}
	}
	return n
}

func (r *recorder) take(name string) []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []any
	for _, e := range r.events {
		if e.Name == name {
			out = append(out, e.Payload)
		}
	}
	return out
}

type recClip struct {
	mu    sync.Mutex
	paths []string
	calls int
}

func (c *recClip) WriteFileDropList(paths []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.paths = append(c.paths, paths...)
	return nil
}

func newHarness(t testingT, s *domain.Settings) *harness {
	t.Helper()
	if s == nil {
		s = domain.DefaultSettingsDocument()
	}
	for _, p := range s.Presets {
		p.SplitFullName()
		p.LowercaseInputTypes()
	}
	h := &harness{t: t, st: s, tpl: &fakeTemplate{}, src: &fakeSource{
		byExt: map[string]*behavior{}, byOT: map[domain.OutputType]*behavior{},
		store: map[string]converter.ProgressRecord{},
	}, emitted: &recorder{}, clip: &recClip{}}
	h.archiveName = DefaultArchiveFolderName
	h.e = New(Options{
		Settings:          func() *domain.Settings { return h.st },
		Template:          h.tpl,
		Converters:        h.src,
		Emitter:           h.emitted,
		Clipboard:         h.clip,
		ArchiveFolderName: func() string { return h.archiveName },
		Clock:             fixedClock{},
	})
	return h
}

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }

func preset(ot domain.OutputType, action domain.InputPostConversionAction, inputs ...string) *domain.Preset {
	p := domain.NewPreset("To "+ot.String(), ot, inputs...)
	p.InputPostConversionAction = action
	return p
}

func waitFor(cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}
