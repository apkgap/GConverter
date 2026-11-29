package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

func TestRunFolderNameLockedTemplate(t *testing.T) {
	got := runFolderName(domain.OutputWebp, time.Date(2026, 11, 29, 4, 31, 0, 0, time.Local))
	want := "GConverter - Webp - 2026-11-29 04-31"
	if got != want {
		t.Fatalf("runFolderName = %q want %q", got, want)
	}
	// Sanitizer guard: the rendered name must never carry ':' or '/' (engine date rules).
	if strings.ContainsAny(got, "/:") {
		t.Fatalf("folder name carries illegal characters: %q", got)
	}
}

func TestOutputStaysBesideInputSkipRule(t *testing.T) {
	in := `C:\media\album\song.wav`
	cases := []struct {
		name     string
		template string
		rendered string
		want     bool
	}{
		{"default catalog template adjacent", "(p)(f)", `C:\media\album\song.mp3`, true},
		{"default template case-drift", "(p)(f)", `C:\Media\Album\song.mp3`, true},
		{"filename-only customization", "(p)(f)-small", `C:\media\album\song-small.mp3`, true},
		{"page counter template (PDF shape)", "(p)(f) (n:i) of (n:c)", `C:\media\album\page1.pdf`, true},
		{"special videos token", "(p:v)DVD Extraction\\(f)", `C:\\videos\\DVD Extraction\\song.mp4`, false},
		{"special music token short form", "(p:m)CDA Extraction\\(f)", `C:\\music\\CDA Extraction\\t.mp3`, false},
		{"special pictures token", "(p:p)(f)", `C:\\pictures\\song.mp3`, false},
		{"literal sub-folder redirect", "(p)Exports\\(f)", `C:\media\album\Exports\song.mp3`, false},
		{"d-token redirect elsewhere", "(d1)\\(f)", `C:\media\song.mp3`, false},
		{"same dir with trailing separator", "(p)(f)", `C:\media\album\\song.mp3`, true},
		{"relative render result is left alone", "(f)", `song.mp3`, false},
	}
	for _, tc := range cases {
		if got := outputStaysBesideInput(tc.template, tc.rendered, in); got != tc.want {
			t.Errorf("%s: outputStaysBesideInput(%q, %q) = %v want %v", tc.name, tc.template, tc.rendered, got, tc.want)
		}
	}
}

// groupSettings = a settings document with grouping explicitly ON.
func groupSettings() *domain.Settings {
	st := domain.DefaultSettingsDocument()
	st.GroupOutputsIntoRunFolder = true
	return st
}

// TestGroupingWrapsEverySlotOfEveryJob is the end-to-end prepare+drain proof of the feature on
// the fake converter: three inputs across TWO source dirs, one being a 3-slot (multi-page)
// converter. Every output slot must live in "GConverter - <Type> - <stamp>" inside its OWN
// source dir, all jobs sharing the single run timestamp captured at the EnqueueBatch boundary.
func TestGroupingWrapsEverySlotOfEveryJob(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	inA1 := writeWav(t, dirA, "one.wav")
	inA2 := writeWav(t, dirA, "two.wav")
	inB := writeWav(t, dirB, "three.wav")

	st := groupSettings()
	p := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	st.Presets = []*domain.Preset{p}
	h := newHarness(t, st)
	// fixedClock = 2026-11-28 12:00 UTC → the harness stamp (format uses the clock's own zone).
	wantFolder := runFolderName(domain.OutputMp3, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	h.src.defaultB = &behavior{name: "image", outputFile: true, contents: []byte("MP3"), slots: 3}

	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: []string{inA1, inA2, inB}})
	if err != nil {
		t.Fatal(err)
	}

	slotLists := make([][]string, len(ids))
	for i, id := range ids {
		h.e.mu.Lock()
		slotLists[i] = append([]string(nil), h.e.byID[id].OutputPaths...)
		h.e.mu.Unlock()
		if len(slotLists[i]) != 3 {
			t.Fatalf("job %d slots = %d want 3", i, len(slotLists[i]))
		}
		wantDir := filepath.Join(filepath.Dir([]string{inA1, inA2, inB}[i]), wantFolder)
		for j, slot := range slotLists[i] {
			if filepath.Dir(slot) != wantDir {
				t.Errorf("job %d slot %d dir = %q want %q", i, j, filepath.Dir(slot), wantDir)
			}
		}
	}
	// Every slot of one job shares ONE folder, and the two dirs got separate folders.
	if filepath.Dir(slotLists[0][0]) == filepath.Dir(slotLists[2][0]) {
		t.Error("dir A and dir B jobs must not share one folder")
	}

	termFired := make(chan struct{}, 1)
	h.e.OnTerminated(func(domain.ConversionJobsTerminated) { termFired <- struct{}{} })
	h.e.Start(context.Background())
	select {
	case <-termFired:
	case <-time.After(5 * time.Second):
		t.Fatal("drain never announced")
	}

	// Files: BOTH dirA jobs share ONE run folder (3 slots each = 6 files — one group folder per
	// source dir, per spec), dirB's single job contributes 3; NOTHING next to the inputs.
	folderCounts := map[string]int{
		filepath.Join(dirA, wantFolder): 6,
		filepath.Join(dirB, wantFolder): 3,
	}
	for wantDir, wantN := range folderCounts {
		entries, err := os.ReadDir(wantDir)
		if err != nil {
			t.Fatalf("run folder missing: %v", err)
		}
		if len(entries) != wantN {
			t.Errorf("folder %s holds %d files, want %d", wantDir, len(entries), wantN)
		}
	}
	for _, srcDir := range []string{dirA, dirB} {
		entries, _ := os.ReadDir(srcDir)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".mp3") {
				t.Errorf("stray output next to inputs: %s", filepath.Join(srcDir, e.Name()))
			}
		}
	}
}

// TestGroupingEnvSeam verifies GCONVERTER_GROUP_OUTPUTS overrides the settings field in both
// directions (stress harness bootstrap sets 0; a grouping-ON scenario forces 1).
func TestGroupingEnvSeam(t *testing.T) {
	dir := t.TempDir()
	input := writeWav(t, dir, "x.wav")

	// env 0 beats settings true → legacy co-located output.
	t.Setenv(GroupOutputsEnvVar, "0")
	st := groupSettings()
	p := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	st.Presets = []*domain.Preset{p}
	h := newHarness(t, st)
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("M")}
	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: []string{input}})
	if err != nil {
		t.Fatal(err)
	}
	h.e.mu.Lock()
	off := append([]string(nil), h.e.byID[ids[0]].OutputPaths...)
	h.e.mu.Unlock()
	if filepath.Dir(off[0]) != dir {
		t.Fatalf("env=0 must disable wrapping, got %v", off)
	}

	// env 1 beats settings false (the zero value used by code-built harnesses).
	t.Setenv(GroupOutputsEnvVar, "1")
	st2 := domain.DefaultSettingsDocument() // GroupOutputsIntoRunFolder left at the false zero value
	st2.Presets = []*domain.Preset{preset(domain.OutputMp3, domain.PostActionNone, "wav")}
	h2 := newHarness(t, st2)
	h2.src.defaultB = &behavior{name: "ffmpeg", outputFile: true, contents: []byte("M")}
	ids2, err := h2.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: "To Mp3", FilePaths: []string{input}})
	if err != nil {
		t.Fatal(err)
	}
	h2.e.mu.Lock()
	on := append([]string(nil), h2.e.byID[ids2[0]].OutputPaths...)
	h2.e.mu.Unlock()
	wantDir := filepath.Join(dir, runFolderName(domain.OutputMp3, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))
	if filepath.Dir(on[0]) != wantDir {
		t.Fatalf("env=1 must force wrapping, got %v want dir %v", on, wantDir)
	}
}

// TestGroupingSkipsRedirectedTemplate pins the power-user escape: a preset whose template renders
// OUTSIDE the input directory keeps its destination untouched (and the folder token check fires
// even before the adjacency comparison).
func TestGroupingSkipsRedirectedTemplate(t *testing.T) {
	dir := t.TempDir()
	input := writeWav(t, dir, "x.wav")
	redirect := filepath.Join(dir, "Elsewhere", "x.mp3")

	st := groupSettings()
	p := preset(domain.OutputMp3, domain.PostActionNone, "wav")
	p.OutputFileNameTemplate = "(p)Elsewhere\\(f)" // customized + redirects
	st.Presets = []*domain.Preset{p}
	h := newHarness(t, st)
	h.tpl.renderTo = redirect // simulate the (p)… template landing elsewhere
	h.src.defaultB = &behavior{name: "ffmpeg", outputFile: false}

	ids, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
		PresetName: p.FullName, FilePaths: []string{input}})
	if err != nil {
		t.Fatal(err)
	}
	h.e.mu.Lock()
	paths := append([]string(nil), h.e.byID[ids[0]].OutputPaths...)
	h.e.mu.Unlock()
	if len(paths) != 1 || paths[0] != redirect {
		t.Fatalf("redirected template must NOT be wrapped: %v want %v", paths, redirect)
	}
}

// TestGroupingSuppressesTempDance documents the intended side effect: when the (p)(f) output
// would equal a jpg input (PostActionDelete needs the _TEMP rename in legacy mode), grouping ON
// makes output != input, so the rename never fires. The jobs FAIL on purpose: a failed
// PostActionDelete job leaves the prepare-time state observable (the _TEMP rename is not undone
// by cleanup, docs/01 §5.2 step 5), while grouping ON keeps the input under its original name.
func TestGroupingSuppressesTempDance(t *testing.T) {
	run := func(t *testing.T, env string) (tempSeen, inputKept bool) {
		t.Helper()
		t.Setenv(GroupOutputsEnvVar, env)
		dir := t.TempDir()
		input := filepath.Join(dir, "same.jpg")
		if err := os.WriteFile(input, []byte("J"), 0o644); err != nil {
			t.Fatal(err)
		}
		st := groupSettings()
		p := preset(domain.OutputJpg, domain.PostActionDelete, "jpg")
		st.Presets = []*domain.Preset{p}
		h := newHarness(t, st)
		h.tpl.renderTo = input // "(p)(f)" on jpg→jpg renders EXACTLY the input path
		h.src.defaultB = &behavior{name: "image", failWith: errGroupingProbe}
		h.e.Start(context.Background())
		if _, err := h.e.EnqueueBatch(context.Background(), domain.EnqueueBatchRequest{
			PresetName: p.FullName, FilePaths: []string{input}}); err != nil {
			t.Fatal(err)
		}
		waitFor(func() bool {
			s := h.e.Summary()
			return s.Done+s.Failed == 1
		}, 5*time.Second)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.Contains(e.Name(), "_TEMP") {
				tempSeen = true
			}
		}
		if _, err := os.Stat(input); err == nil {
			inputKept = true
		}
		return tempSeen, inputKept
	}
	// Grouping ON (settings true, env 1): the wrapped path differs from the input → no rename.
	if tempSeen, inputKept := run(t, "1"); tempSeen || !inputKept {
		t.Errorf("grouping ON must not trigger the _TEMP rename (tempSeen=%v inputKept=%v)", tempSeen, inputKept)
	}
	// Grouping OFF (env 0): legacy behavior returns — the input was renamed to *_TEMP at prepare.
	if tempSeen, _ := run(t, "0"); !tempSeen {
		t.Error("grouping OFF must keep the legacy _TEMP dance")
	}
}

var errGroupingProbe = errors.New("grouping probe failure")

func writeWav(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
