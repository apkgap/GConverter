// Package assets carries the embedded static assets of GConverter (the Go port of File Converter 2.2.0).
//
// Embed conventions (docs/00 § 1, § 8, § 10):
//   - Settings.default.xml is a byte-identical copy of the legacy catalog (76 presets,
//     SerializationVersion="4") and is embedded here for reuse by internal/config, and again in
//     root main.go, because //go:embed paths are relative to the containing file.
//   - The frontend embed (//go:embed all:frontend/dist) MUST live in root main.go, NOT here:
//     frontend/dist is not reachable from this directory (docs/00 § 8).
//   - assets/i18n/*.json (27 locale catalogs, docs/00 § 9) will be embedded in root main.go via
//     localeFS once the JSON files land; no glob embed here because the pattern would not match
//     until then.
package assets

import _ "embed"

// SettingsDefaultXML is the byte-identical legacy default catalog
// (FileConverter/Application/FileConverter/Settings.default.xml, 2,117 lines, 76
// <ConversionPreset> elements, SerializationVersion="4").
//
//go:embed Settings.default.xml
var SettingsDefaultXML []byte
