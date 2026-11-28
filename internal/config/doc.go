// Package config implements the settings persistence layer of GConverter (the Go port of
// File Converter 2.2.0): the XML v4 settings engine (domain.StoreAPI), the legacy merge/migration
// semantics, the Registry.xml key/value store and the HKCU\Software\GConverter access. The
// settings FILE topology (below) stays %LOCALAPPDATA%\FileConverter for XML-v4 data compatibility
// with legacy presets — a docs/00 contract deliberately kept across the rebrand.
//
// Wire-format ground truth (read-only legacy):
//   - Application/FileConverter/Settings.cs (root <Settings SerializationVersion="4">)
//   - Application/FileConverter/ConversionPreset/ConversionPreset.cs (<ConversionPreset> grammar)
//   - Application/FileConverterExtension/XmlHelpers.cs (root override, 4-space indent, utf-8 decl)
//   - Application/FileConverter/Services/SettingsService.cs + SettingsService.Migration.cs
//     (load/save/migrate/post-install semantics, docs/02 § 1.4, § 3.4, § 4)
//   - Application/FileConverter/Registry.cs (%LOCALAPPDATA%\FileConverter\Registry.xml)
//
// Per PROGRESS.md open issue #3 the frozen domain tags (map[string]string with xml:"Settings",
// struct name Preset) cannot express the legacy attribute-pair children or the ConversionPreset
// element name through encoding/xml alone, so this package carries internal wire types and does
// all custom (un)marshalling here. internal/domain is never modified.
package config
