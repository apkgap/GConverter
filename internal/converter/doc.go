// Package converter implements every domain.Converter backend of GConverter (the Go port of File Converter 2.2.0):
// the supervised ffmpeg engine, the pure-Go image pipeline (the ImageMagick-equivalent chain of
// docs/01 §4.1), the hand-rolled ICO container (docs/00 §7.4), the ghostscript PDF rasterizer,
// the minimal PDF writer for image→pdf, the chained Gif job (docs/01 §4.3), the Office COM chain
// (docs/01 §4.4, LibreOffice fallback per docs/00 §7.2) and the native CD-DA extractor
// (docs/01 §4.5, docs/00 §7.2).
//
// All external processes are spawned through HiddenProcessRunner (docs/00 §11):
// exec.CommandContext with CREATE_NO_WINDOW, streaming stdout/stderr drains, a Windows Job Object
// with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so no encoder can outlive the app, and immediate child
// termination on context cancellation. Binary discovery follows the locked resolution order of
// docs/00 §7.6 (exe-dir → dev checkout legacy middleware → FILE_CONVERTER_GO_MIDDLEWARE → PATH
// for gswin64c only).
//
// Converter selection reproduces the ConversionJobFactory decision tree of docs/01 §1.7 in source
// order through Registry.ConverterFor. Progress and per-stage user states are published through
// the registry's concurrent store, which the engine merges into domain.Job under its own lock so
// the 80 ms batcher (docs/00 §5.3) and pool workers stay race-clean.
//
// This package imports internal/domain only (plus stdlib, golang.org/x/sys and golang.org/x/image)
// — never another worker's package (docs/00 §1 dependency rule).
package converter
