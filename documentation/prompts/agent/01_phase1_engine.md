# 01 — Phase 1 analyst 1/3: conversion engine reverse-engineering

- Agent name: `andre-hugo-doc1-compression-engine` (write scope, 98 tool calls)
- Produced: `documentation/specifications/01_COMPRESSION_ENGINE.md` (final 1,399 lines after audit)

```text
You are AGENT 1 of a Phase-1 reverse-engineering swarm porting the legacy C# app
"File Converter" v2.2.0 to Go+Wails+React. Your job: read legacy source EXHAUSTIVELY
and write ONE specification document.

WORKSPACE: C:/Users/akega/OneDrive/เดสก์ท็อป/code/gap-img
- Legacy code (STRICTLY READ-ONLY — never write/edit/build anything there): FileConverter/
- Your output file (the ONLY file you create): file-converter-go/docs/01_COMPRESSION_ENGINE.md

TOOLING NOTES: Use the Read/Write/Grep/Glob tools (they handle the Unicode path). The bash
shell is mvdan/sh WITHOUT grep/sed/head; avoid shell text pipelines. If you must use bash,
quote paths and never modify FileConverter/.

ZERO-LAZINESS MANDATE (violations = failed build, rewrite required):
- No `TODO`, `FIXME`, `TBD`, `etc.`, `...`, "rest of code", "similar to above",
  "omitted for brevity" anywhere in your document.
- Every enum, every switch case, every formula, every regex, every CLI flag template,
  every default value must be extracted VERBATIM from the actual source, with `file:line`
  references (paths relative to FileConverter/, e.g.
  Application/FileConverter/ConversionJobs/ConversionJob_FFMPEG.cs:123) so a Go engineer
  never has to read the C# again.
- Completeness over brevity. Tables must have one row per actual entry, not examples.

READ IN FULL (FileConverter/Application/FileConverter/):
- OutputType.cs, InputPostConversionAction.cs, Helpers.cs, Version.cs
- ConversionPreset/ConversionPreset.cs, ConversionSettings.cs, ConversionSettingsOverride.cs,
  IConversionSettings.cs
- ConversionJobs/ConversionJob.cs, ConversionJobFactory.cs, ConversionState.cs,
  ConversionFlags.cs, VideoEncodingSpeed.cs
- ConversionJobs/ConversionJob_FFMPEG.cs AND ConversionJob_FFMPEG.Converters.cs
- ConversionJobs/ConversionJob_ImageMagick.cs, ConversionJob_Gif.cs, ConversionJob_Ico.cs,
  ConversionJob_ExtractCDA.cs
- ConversionJobs/ConversionJob_Office.cs, ConversionJob_Word.cs, ConversionJob_Excel.cs,
  ConversionJob_PowerPoint.cs
- Services/IConversionService.cs, Services/ConversionService.cs,
  Services/ConversionJobsTerminatedEventArgs.cs
- Controls/EncodingMode.cs
Also check FileConverter/Middleware/ contents (file listing only — never read binaries)
and note bundled binaries (ffmpeg.exe, gswin64c.exe, gsdll64.dll, Ripper.dll,
yeti.mmedia.dll, Magick.NET native deps via NuGet) and how ConversionJob code locates
them at runtime.

WRITE file-converter-go/docs/01_COMPRESSION_ENGINE.md with these sections (exact scope):

1. COMPLETE INPUT/OUTPUT COMPATIBILITY MATRIX
   - All OutputType enum values (17 + None) with file:line.
   - Helpers.cs category logic: every extension -> InputCategoryNames mapping (Audio/Video/
     Image/Animated Image/Document/Misc, incl. CDA and RAW variants) and the exact boolean
     logic of IsOutputTypeCompatibleWithCategory / IsInputExtensionCompatibleWithOutputType
     (or however named) with full truth conditions and line refs.
   - Exact decision tree of ConversionJobFactory.Create in SOURCE ORDER (note that input
     extension checks run BEFORE OutputType checks; cda, doc/docx/odt, xls/xlsx/ods,
     ppt/pptx/odp, then Ico, Gif, Pdf, Avif/Jpg/Png/Webp, else FFMPEG) and the consequence
     for combos like xlsx->png.

2. PRESET SETTINGS SCHEMA & PER-OUTPUTTYPE DEFAULTS
   - Every constant in ConversionPreset.ConversionSettingKeys with exact string value.
   - Full table of InitializeDefaultSettings(outputType): every default key/value for EVERY
     OutputType, plus legacy aliases (e.g. Bitrate->AudioBitrate, Encoding->AudioEncodingMode)
     and GetSettingsValue<T> behavior, settings relevance logic (which keys apply to which
     OutputType), and GenerateOutputFilePath / OutputFileNameTemplate interaction
     (cross-ref: token engine is detailed in docs/02 — just note where it is invoked here).

3. EXACT FFMPEG PIPELINES
   - Process launch setup (path resolution next to exe, CreateNoWindow, redirected
     stdout/stderr, -progress pipe:1), durationRegex and progressRegex VERBATIM, multi-pass
     model (FFMpegPass list), progress math per pass.
   - Full argument templates per output type: Aac, Avi, Flac, Gif (2-pass palettegen/
     paletteuse incl. temp palette path + cleanup), Jpg, Mp3 (VBR/CBR + id3v2_version 3 +
     write_id3v1 1), Mp4 (H.264 preset/speed mapping, even-dimension scale, transpose,
     CUDA NVENC + AMF hardware acceleration flag sets), Mkv, Ogg, Ogv, Wav (8/16/24/32-bit
     PCM), Webm, EnableFFMPEGCustomCommand override semantics (EnableFFMPEGCustomCommand
     parsing, how custom args merge/replace, error handling).
   - EVERY math converter in ConversionJob_FFMPEG.Converters.cs transcribed exactly:
     AACBitrateToQualityIndex, MP3VBRBitrateToQualityIndex, OGGVorbisBitrateToQualityIndex,
     MPEG4QualityToQualityIndex, JPGQualityToQualityIndex, ComputeTransformArgs (scale +
     rotation transpose table incl. rotation angle -> transpose filter mapping),
     ComputeAudioChannelArgs, VideoEncodingSpeed->ffmpeg -preset mapping (all 9 values),
     metadata flags (write_apetag etc.), bitrate<->quality lookups with exact breakpoints.

4. EXACT IMAGEMAGICK / ICO / GIF / OFFICE / CDA PIPELINES
   - ConversionJob_ImageMagick.cs: MagickNET.SetGhostscriptDirectory, PdfSuperSamplingRatio,
     BaseDpiForPdfConversion = 200f * scaleFactor, GetOutputFilesCount() multi-page PDF page
     counting, explicit format hints (.avif/.cr2/.dng/.gif frame 0), ImageScale threshold
     >= 0.005f, counter-clockwise rotation (-rotateAngleInDegrees, >= 0.05f),
     ImageClampSizePowerOf2 loop on min(w,h), ImageMaximumSize clamp, per-format quality
     (PNG 95, JPG/WebP/AVIF from ImageQuality), multi-page progress formula
     (alreadyCompletedPages + pageProgress/pageCount).
   - ConversionJob_Ico.cs: complete internal logic (size lists, quality, transparency,
     PNG-in-ICO behavior).
   - ConversionJob_Gif.cs: composition (image input pre-converted to PNG via ImageMagick,
     then delegates to ConversionJob_FFMPEG), video input direct to ffmpeg; intermediate
     file names/cleanup.
   - ConversionJob_Office.cs + Word/Excel/PowerPoint: NetOffice COM app attach + failure
     resource strings, PDF intermediate path generation, the "Pdf to image" intermediate
     ConversionPreset construction, chained pdf2ImageConversionJob =
     ConversionJobFactory.Create + PrepareConversion(OutputFilePaths) + StartConversion,
     progress forwarding, temp/intermediate file deletion, differences between Word (single
     output), Excel (per-worksheet?), PowerPoint (per-slide?) behavior.
   - ConversionJob_ExtractCDA.cs: Ripper/yeti.mmedia usage, CD drive detection, track ->
     wav/pcm path feeding ffmpeg, ConversionFlags.CdDriveExtraction interplay.

5. JOB LIFECYCLE, FILE SAFETY & QUEUE CONCURRENCY
   - ConversionJob state machine (Unknown -> Ready -> InProgress -> Done/Failed) with exact
     transitions, PrepareConversion full flow (GenerateOutputFilePath per index, IsPathValid,
     the output==input "_TEMP" rename trick when InputPostConversionAction is Delete/
     MoveInArchiveFolder, CreateFolders, GenerateUniquePath),
     ChangeOutputFileTimestampToMatchOriginal (UTC Creation/LastAccess/LastWrite clone),
     Execute/Cancel semantics (Keyboard.Escape? cancel via RelayCommand CanExecute
     condition), OnConversionFailed partial output cleanup, MoveInArchiveFolder
     "Conversion Archives" localized folder name source.
   - ConversionService.cs: queue thread + job thread pool (MaximumNumberOfSimultaneous-
     Conversions, <=0 fallback max(1, ProcessorCount/2)), slot reuse + Thread.Sleep(20)/
     Sleep(50) polling loops, RegisterConversionJob / dynamic append while running,
     ConversionJobsTerminated event payload (list of successful output file paths),
     CopyFilesToClipboard CF_HDROP on STA thread (Helpers.InstantiateThread +
     ApartmentState.STA), CD-drive mutex gate details, error code emission to
     Diagnostics.Debug.FirstErrorCode.

AFTER WRITING: re-open your document, verify zero forbidden lazy strings, verify all 17
OutputTypes appear in every per-type table (count rows), and confirm you created nothing
inside FileConverter/. Return: output file path, total line count, section list, count of
presets/formulas documented, and any ambiguities you could not resolve from source.
```
