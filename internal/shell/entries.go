package shell

import (
	"path/filepath"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// MenuEntries reproduces the legacy extension's preset-reference algorithm VERBATIM
// (FileConverterExtension.cs:189-239, docs/03 § 1.5/§ 1.6):
//
//  1. extensionCache = distinct Path.GetExtension(path) without the leading dot, lower-cased,
//     insertion order from the selection (:189-205; empty extensions skipped);
//  2. nested loop extension-outer × preset-inner (:214-232): every preset whose InputTypes
//     contains the extension becomes (or increments) an entry keyed by FullName — presets that
//     matched ZERO selected extensions are never added (hidden, not disabled);
//  3. MULTI-FILE INTERSECTION ENABLE RULE (:234-238): Enabled = ExtensionRefCount == number of
//     distinct selected extensions.
//
// The legacy menu's U+200B collision suffix (:148-151) is a WinForms display artefact and is
// intentionally absent here; consumers displaying FullName-derived labels never need it.
func (i *Installer) MenuEntries(presets []*domain.Preset, selectedFiles []string) []domain.MenuEntry {
	// Step 1: ordered distinct extension cache.
	var exts []string
	extSeen := map[string]bool{}
	for _, p := range selectedFiles {
		ext := filepath.Ext(p)
		if ext == "" {
			continue
		}
		e := strings.ToLower(ext[1:])
		if e == "" || extSeen[e] {
			continue
		}
		extSeen[e] = true
		exts = append(exts, e)
	}
	if len(exts) == 0 {
		return nil
	}

	// Step 2: entries in extension-outer × preset-inner insertion order.
	type refCount struct {
		entry domain.MenuEntry
		count int
	}
	var order []string
	byName := map[string]*refCount{}
	for _, e := range exts {
		for _, preset := range presets {
			if preset == nil || preset.FullName == "" {
				continue
			}
			if !containsFold(preset.InputTypes, e) {
				continue
			}
			rc, ok := byName[preset.FullName]
			if !ok {
				shortName := preset.ShortName
				folders := preset.ParentFoldersNames
				if shortName == "" && len(folders) == 0 {
					// Caller may hand raw presets (FullName set, derived fields not split yet).
					segments := strings.Split(preset.FullName, "/")
					shortName = segments[len(segments)-1]
					folders = segments[:len(segments)-1]
				}
				rc = &refCount{entry: domain.MenuEntry{
					FullName:   preset.FullName,
					ShortName:  shortName,
					Folders:    append([]string(nil), folders...),
					InputTypes: append([]string(nil), preset.InputTypes...),
				}}
				byName[preset.FullName] = rc
				order = append(order, preset.FullName)
			}
			rc.count++
		}
	}

	// Step 3: enable rule.
	out := make([]domain.MenuEntry, 0, len(order))
	for _, name := range order {
		rc := byName[name]
		entries := rc.entry
		entries.Enabled = rc.count == len(exts)
		out = append(out, entries)
	}
	return out
}

// containsFold mirrors List<string>.Contains for the already-lower-cased InputTypes lists of a
// loaded settings document (extension caches lowercase input, presets lowercase on load —
// docs/03 § 1.6 :201, docs/02 § 4.2 R7). The fold is defensive for hand-built presets.
func containsFold(list []string, lower string) bool {
	for _, v := range list {
		if strings.ToLower(v) == lower {
			return true
		}
	}
	return false
}
