package engine

// Group outputs into a per-run folder (GConverter feature, default ON).
//
// One conversion RUN == one Engine.EnqueueBatch call (one right-click invocation; the app-layer
// 150 ms pipe coalescer turns each burst launch into exactly one call, so coalesced launches of
// the SAME preset share one run folder — merged launches with DIFFERENT presets arrive as
// separate EnqueueBatch calls, each with its own timestamp). The run timestamp is captured ONCE
// per call and shared by every job of the batch (no per-file drift across a long drain).
//
// Folder name (locked template): "GConverter - <OutputType> - <yyyy-MM-dd HH-mm>", e.g.
// "GConverter - Webp - 2026-11-29 04-31". The literal format string already avoids ':' and '/',
// but the rendered text is still passed through the engine's existing date sanitizer rules
// (':'→"'", '/'→'-', pathutil/template.go sanitizeDate) so a future wider template cannot emit
// Windows-illegal characters.
//
// Placement: the folder is created NEXT TO EACH SOURCE FILE's directory — files from several
// source dirs therefore land in one group folder PER dir, each holding that dir's outputs. Every
// output slot of a job shares the folder: multi-page PDF pages and ICO frame sets included
// (the wrap happens on every rendered slot in prepareStaged, step 5).
//
// SKIP RULE (power-user templates win): a run folder is applied only when the preset's output
// file name template keeps its output BESIDE THE INPUT. Two signals mark a "folder-producing"
// customization that must not be wrapped:
//
//  1. token sniff — the template contains any special-folder token ((p:d)/(p:documents),
//     (p:m)/(p:music), (p:v)/(p:videos), (p:p)/(p:pictures)). These are the shipped
//     "DVD Extraction"/"CDA Extraction" style templates and their user edits; the output dir
//     is then an absolute well-known folder the run folder must not hijack.
//  2. post-render adjacency — after rendering, filepath.Dir(output) != filepath.Dir(input).
//     This catches every other redirect a template can produce, e.g. a literal sub-folder
//     ("(p)Exports\(f)"), (path)/(dN) chains that resolve elsewhere, or a template that was
//     rewritten to an absolute path. Filename-only customizations ((p)(f)-small,
//     (p)(f) (720p), (p)(f) (n:i) of (n:c) for PDF pages) STAY adjacent and DO get wrapped —
//     that is what "ALL outputs of the run land inside the folder" requires for the shipped
//     catalog, while any template that chooses a different DESTINATION keeps full control.
//
// Side effect (intended): with grouping active the output path can no longer equal the input
// path, so the legacy "_TEMP" rename dance (prepareStaged step 5) simply never triggers for
// wrapped presets; the code path stays intact for presets that skip wrapping (grouping OFF or
// power-user templates).
//
// Test seam: GCONVERTER_GROUP_OUTPUTS=0|1 overrides the Settings field for harnesses (the
// stress suite assumes co-located outputs). Precedence: env > Settings.GroupOutputsIntoRunFolder
// (which config.DecodeSettings defaults to ON for legacy documents without the element).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// GroupOutputsEnvVar is the harness override for the grouping setting ("0"/"false"/"off" force
// OFF, "1"/"true"/"on" force ON, anything else = not set). Mirrors the GCONVERTER_NO_BATCH_FAN
// escape-hatch pattern (docs/PERF_AB_REPORT.md).
const GroupOutputsEnvVar = "GCONVERTER_GROUP_OUTPUTS"

// runFolderTemplate is the LOCKED literal — do not redesign without updating README + tests.
const runFolderTemplate = "GConverter - %s - %s"

// runFolderTimeLayout renders "yyyy-MM-dd HH-mm" (Go reference layout).
const runFolderTimeLayout = "2006-01-02 15-04"

// specialFolderTokens are the template tokens whose replacement text is an absolute well-known
// folder — presence anywhere in the template disables wrapping (skip rule signal 1).
var specialFolderTokens = []string{
	"(p:d)", "(p:documents)",
	"(p:m)", "(p:music)",
	"(p:v)", "(p:videos)",
	"(p:p)", "(p:pictures)",
}

// groupOutputsOn reports whether wrapping is active for this run: env override first, then the
// live settings document (nil settings = OFF, which keeps hand-built test harnesses on the
// legacy co-located layout unless they opt in).
func (e *Engine) groupOutputsOn() bool {
	if v, ok := groupOutputsEnvOverride(); ok {
		return v
	}
	s := e.opts.Settings()
	return s != nil && s.GroupOutputsIntoRunFolder
}

func groupOutputsEnvOverride() (value bool, set bool) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(GroupOutputsEnvVar))) {
	case "1", "true", "on":
		return true, true
	case "0", "false", "off":
		return false, true
	}
	return false, false
}

// runFolderName renders the locked folder literal for one output type + run instant, then applies
// the engine's existing date-sanitizer rules (':'→"'", '/'→'-') on the finished name. The
// "yyyy-MM-dd HH-mm" layout already contains neither character — sanitizing is a cheap
// belt-and-braces guarantee, not a fix for a known hole.
func runFolderName(outputType domain.OutputType, runTime time.Time) string {
	typeName := strings.NewReplacer("/", "-", ":", "'").
		Replace(outputType.String())
	// Literal template — see the file header (locked user-specified format).
	return fmt.Sprintf(runFolderTemplate, typeName, runTime.Format(runFolderTimeLayout))
}

// wrapRunFolder decides the final per-slot output path: when grouping is ON and the rendered
// path keeps the output beside its input, the file is moved INTO the run folder next to the
// source directory. Returns the input path unchanged (no wrap) whenever the skip rule applies.
func (e *Engine) wrapRunFolder(job *domain.Job, rendered, runFolder string, slotWrapped *bool) string {
	if runFolder == "" {
		return rendered
	}
	if !outputStaysBesideInput(job.Preset.OutputFileNameTemplate, rendered, job.InitialInputPath) {
		return rendered
	}
	*slotWrapped = true
	return joinBeside(rendered, runFolder)
}

// joinBeside inserts one directory component ahead of the file name:
// C:\dir\file.webp + "GConverter - Webp - …" → C:\dir\<folder>\file.webp.
func joinBeside(rendered, folder string) string {
	dir := dirOf(rendered)
	if dir == "" {
		return filepath.Join(folder, baseOf(rendered))
	}
	return filepath.Join(dir, folder, baseOf(rendered))
}

// dirOf/baseOf split a rendered path on the platform separator (the engine hands paths that
// already went through the pathutil renderer / the Worker A fake — both produce native paths in
// tests and backslash paths from production renders).
func dirOf(path string) string { return filepath.Dir(path) }

func baseOf(path string) string { return filepath.Base(path) }

// outputStaysBesideInput implements the skip rule: signal 1 (special-folder token anywhere in
// the template) vetoes immediately; signal 2 compares the rendered DIRECTORY with the input's
// directory case-insensitively (Windows semantics) after normalizing separators and trailing
// separators. Equal directories mean the template only customized the NAME, so wrapping the run
// folder in place does not fight the user's chosen destination.
func outputStaysBesideInput(template, rendered, inputPath string) bool {
	for _, token := range specialFolderTokens {
		if strings.Contains(template, token) {
			return false
		}
	}
	outDir := normalizeDir(dirOf(rendered))
	inDir := normalizeDir(dirOf(inputPath))
	if outDir == "" || inDir == "" {
		return false
	}
	return strings.EqualFold(outDir, inDir)
}

func normalizeDir(dir string) string {
	d := filepath.Clean(filepath.FromSlash(dir))
	for len(d) > 1 && (d[len(d)-1] == '\\' || d[len(d)-1] == '/') {
		d = d[:len(d)-1]
	}
	return d
}
