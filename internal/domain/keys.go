package domain

// Setting keys, verbatim from ConversionPreset.ConversionSettingKeys
// (ConversionPreset/ConversionPreset.cs:603-623, table in docs/01 §2.3). The XML files on disk use
// these exact strings, so they are wire-format-critical.
const (
	SettingAudioEncodingMode         = "AudioEncodingMode"         // 605
	SettingAudioBitrate              = "AudioBitrate"              // 606
	SettingAudioChannelCount         = "AudioChannelCount"         // 607
	SettingImageQuality              = "ImageQuality"              // 608
	SettingImageScale                = "ImageScale"                // 609
	SettingImageRotation             = "ImageRotation"             // 610
	SettingImageClampSizePowerOf2    = "ImageClampSizePowerOf2"    // 611
	SettingImageMaximumSize          = "ImageMaximumSize"          // 612
	SettingVideoQuality              = "VideoQuality"              // 613
	SettingVideoEncodingSpeed        = "VideoEncodingSpeed"        // 614
	SettingVideoScale                = "VideoScale"                // 615
	SettingVideoRotation             = "VideoRotation"             // 616
	SettingVideoFramesPerSecond      = "VideoFramesPerSecond"      // 617
	SettingFFMPEGCustomCommand       = "FFMPEGCustomCommand"       // 618
	SettingEnableAudio               = "EnableAudio"               // 620
	SettingEnableVideo               = "EnableVideo"               // 621 — dead: seeded nowhere, read nowhere
	SettingEnableFFMPEGCustomCommand = "EnableFFMPEGCustomCommand" // 622
)

// Legacy aliases renamed at XML load before the key reaches the dictionary
// (ConversionPreset.cs:201-212, migration rules R4/R5 in docs/02 §4.2).
const (
	LegacySettingBitrate  = "Bitrate"  // -> SettingAudioBitrate
	LegacySettingEncoding = "Encoding" // -> SettingAudioEncodingMode
)

// SettingKeysInOutputTypeOrder is the documentation/UI order used to render a preset inspector;
// it is the exact declaration order of ConversionSettingKeys.
var SettingKeysInOutputTypeOrder = []string{
	SettingAudioEncodingMode, SettingAudioBitrate, SettingAudioChannelCount, SettingImageQuality,
	SettingImageScale, SettingImageRotation, SettingImageClampSizePowerOf2, SettingImageMaximumSize,
	SettingVideoQuality, SettingVideoEncodingSpeed, SettingVideoScale, SettingVideoRotation,
	SettingVideoFramesPerSecond, SettingFFMPEGCustomCommand, SettingEnableAudio,
	SettingEnableVideo, SettingEnableFFMPEGCustomCommand,
}

// Category name constants, verbatim from Helpers.InputCategoryNames (Helpers.cs:344-353).
const (
	CategoryAudio         = "Audio"          // 346
	CategoryVideo         = "Video"          // 347
	CategoryImage         = "Image"          // 348
	CategoryAnimatedImage = "Animated Image" // 349
	CategoryDocument      = "Document"       // 350
	CategoryMisc          = "Misc"           // 352
)

// DefaultOutputFileNameTemplate is the value the code-built presets use
// (ConversionPreset.cs:39). XML presets carry their own <OutputFileNameTemplate>.
const DefaultOutputFileNameTemplate = "(p)(f)"

// IntermediatePresetNameGifIco / IntermediatePresetNameOffice are the literal ShortName values the
// legacy chained presets are built with ("To compatible image", ConversionJob_Gif.cs:50 and
// ConversionJob_Ico.cs:41; "Pdf to image", ConversionJob_Word.cs:76, _Excel.cs:84,
// _PowerPoint.cs:75). Go reproduces them because they appear in diagnostics output.
const (
	IntermediatePresetNameImage = "To compatible image"
	IntermediatePresetNamePDF   = "Pdf to image"
)

// categoryCompatTable is a verbatim transcription of
// Helpers.IsOutputTypeCompatibleWithCategory (Helpers.cs:192-232). The "Misc" pre-rule is handled by
// IsCategoryCompatibleWithOutputType and returns true for every OutputType including OutputNone
// (Helpers.cs:194-198).
var categoryCompatTable = map[OutputType][]string{
	OutputAac:  {CategoryAudio, CategoryVideo},
	OutputFlac: {CategoryAudio, CategoryVideo},
	OutputMp3:  {CategoryAudio, CategoryVideo},
	OutputOgg:  {CategoryAudio, CategoryVideo},
	OutputWav:  {CategoryAudio, CategoryVideo},
	OutputAvi:  {CategoryVideo, CategoryAnimatedImage},
	OutputMkv:  {CategoryVideo, CategoryAnimatedImage},
	OutputMp4:  {CategoryVideo, CategoryAnimatedImage},
	OutputOgv:  {CategoryVideo, CategoryAnimatedImage},
	OutputWebm: {CategoryVideo, CategoryAnimatedImage},
	OutputAvif: {CategoryImage, CategoryDocument, CategoryAnimatedImage},
	OutputIco:  {CategoryImage, CategoryDocument, CategoryAnimatedImage},
	OutputJpg:  {CategoryImage, CategoryDocument, CategoryAnimatedImage},
	OutputPng:  {CategoryImage, CategoryDocument, CategoryAnimatedImage},
	OutputWebp: {CategoryImage, CategoryDocument, CategoryAnimatedImage},
	OutputGif:  {CategoryImage, CategoryVideo, CategoryAnimatedImage},
	OutputPdf:  {CategoryImage, CategoryDocument},
}

// CategoryOf maps one extension WITHOUT the leading dot and WITHOUT lowercasing, exactly like
// Helpers.GetExtensionCategory (Helpers.cs:29-108). 63 entries: Audio 13, Video 17, Image 22,
// AnimatedImage 1, Document 10; anything else is Misc (Helpers.cs:107).
func CategoryOf(extension string) string {
	if c, ok := extensionCategories[extension]; ok {
		return c
	}
	return CategoryMisc
}

// IsCategoryCompatibleWithOutputType is the runtime gate called from PrepareConversion
// (ConversionJob.cs:223-230) and the preset coercion (ConversionPreset.cs:392-409).
func IsCategoryCompatibleWithOutputType(o OutputType, category string) bool {
	if category == CategoryMisc {
		return true // Helpers.cs:194-198 — tolerant fall-through, also covers OutputNone
	}
	for _, c := range categoryCompatTable[o] {
		if c == category {
			return true
		}
	}
	return false
}

// CompatibleInputExtensions is the literal Helpers.CompatibleInputExtensions array
// (Helpers.cs:22-27): 62 entries, no duplicates, and — deliberately — NO "xcf", although
// CategoryOf("xcf") == CategoryImage (docs/01 §1.4/§1.5). It drives the Settings UI matrix only.
var CompatibleInputExtensions = []string{
	"3gp", "3gpp", "aac", "aiff", "ape", "arw", "avi", "avif", "bik", "bmp", "cda", "cr2", "dds",
	"dng", "doc", "docx", "exr", "flac", "flv", "gif", "heic", "ico", "jfif", "jpg", "jpeg", "m4a",
	"m4b", "m4v", "mkv", "mov", "mp3", "mp4", "mpg", "mpeg", "nef", "odp", "ods", "odt", "oga",
	"ogg", "ogv", "opus", "pdf", "png", "ppt", "pptx", "psd", "raf", "rm", "svg", "tga", "tif",
	"tiff", "ts", "vob", "wav", "webm", "webp", "wma", "wmv", "xls", "xlsx",
}

// extensionCategories is GetExtensionCategory's switch as data. Key count: 63 (verified against
// Helpers.cs:31-105 line by line). The one asymmetry against CompatibleInputExtensions is "xcf".
var extensionCategories = map[string]string{
	// Audio — Helpers.cs:33-46
	"aac": CategoryAudio, "aiff": CategoryAudio, "ape": CategoryAudio, "cda": CategoryAudio,
	"flac": CategoryAudio, "mp3": CategoryAudio, "m4a": CategoryAudio, "m4b": CategoryAudio,
	"oga": CategoryAudio, "ogg": CategoryAudio, "opus": CategoryAudio, "wav": CategoryAudio,
	"wma": CategoryAudio,
	// Video — Helpers.cs:48-65
	"3gp": CategoryVideo, "3gpp": CategoryVideo, "avi": CategoryVideo, "bik": CategoryVideo,
	"flv": CategoryVideo, "m4v": CategoryVideo, "mp4": CategoryVideo, "mpg": CategoryVideo,
	"mpeg": CategoryVideo, "mov": CategoryVideo, "mkv": CategoryVideo, "ogv": CategoryVideo,
	"rm": CategoryVideo, "ts": CategoryVideo, "vob": CategoryVideo, "webm": CategoryVideo,
	"wmv": CategoryVideo,
	// Image — Helpers.cs:67-89
	"arw": CategoryImage, "avif": CategoryImage, "bmp": CategoryImage, "cr2": CategoryImage,
	"dds": CategoryImage, "dng": CategoryImage, "exr": CategoryImage, "heic": CategoryImage,
	"ico": CategoryImage, "jfif": CategoryImage, "jpg": CategoryImage, "jpeg": CategoryImage,
	"nef": CategoryImage, "png": CategoryImage, "psd": CategoryImage, "raf": CategoryImage,
	"tga": CategoryImage, "tif": CategoryImage, "tiff": CategoryImage, "svg": CategoryImage,
	"xcf": CategoryImage, "webp": CategoryImage,
	// Animated Image — Helpers.cs:91-92
	"gif": CategoryAnimatedImage,
	// Document — Helpers.cs:94-104
	"pdf": CategoryDocument, "doc": CategoryDocument, "docx": CategoryDocument,
	"ppt": CategoryDocument, "pptx": CategoryDocument, "odp": CategoryDocument,
	"ods": CategoryDocument, "odt": CategoryDocument, "xls": CategoryDocument,
	"xlsx": CategoryDocument,
}

// OfficeApplication mirrors ConversionJob_Office.ApplicationName (ConversionJob_Office.cs:15-22).
type OfficeApplication int

const (
	OfficeNone       OfficeApplication = iota // 17
	OfficeWord                                // 19
	OfficeExcel                               // 20
	OfficePowerPoint                          // 21
)

// OfficeApplicationForExtension is Helpers.GetOfficeApplicationCompatibleWithExtension
// (Helpers.cs:321-342).
func OfficeApplicationForExtension(extension string) OfficeApplication {
	switch extension {
	case "doc", "docx", "odt":
		return OfficeWord
	case "ppt", "pptx", "odp":
		return OfficePowerPoint
	case "ods", "xls", "xlsx":
		return OfficeExcel
	}
	return OfficeNone
}
