package config

import (
	"encoding/xml"
	"fmt"
	"time"

	"github.com/apkgap/gconverter/internal/domain"
)

// Registry.xml is the app-level key/value store of %LOCALAPPDATA%\FileConverter\Registry.xml
// (legacy Registry.cs:20-198, schema in docs/02 § 2.5). It is INDEPENDENT of Settings: it takes
// part in no settings merge and is never read by the shell extension.

// wireRegistry reproduces the legacy document shape:
//
//	<Registry xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
//	    <Entry Key="LastUpdateCheckDate">133581172000000000</Entry>
//	</Registry>
//
// Entry.Value is element TEXT ([XmlText] on Registry.Entry.Value, Registry.cs:192-197).
type wireRegistry struct {
	XMLName  xml.Name    `xml:"Registry"`
	XMLnsXSD string      `xml:"xmlns:xsd,attr"`
	XMLnsXSI string      `xml:"xmlns:xsi,attr"`
	Entries  []wireEntry `xml:"Entry"`
}

type wireEntry struct {
	Key   string `xml:"Key,attr"`
	Value string `xml:",chardata"`
}

// LoadRegistryFile reads Registry.xml with the legacy merge semantics: a missing file is NOT an
// error — it yields an empty store (Registry.cs:150-157). A parse error yields the error plus an
// empty store; the legacy Load catches, logs, and starts fresh WITHOUT auto-deleting the file
// (contrast with the settings corrupt path). Duplicate keys keep the FIRST occurrence in document
// order (Registry.cs:59-63). Entries whose Key attribute is missing are skipped (54-57).
func LoadRegistryFile(path string, onIgnoreDuplicate func(key string)) ([][2]string, error) {
	data, err := readFileIfExists(path)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return [][2]string{}, nil
	}
	var w wireRegistry
	if err := xml.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("fail to load registry: %w", err)
	}
	seen := make(map[string]bool, len(w.Entries))
	out := make([][2]string, 0, len(w.Entries))
	for _, e := range w.Entries {
		if e.Key == "" {
			continue // [XmlAttribute] absent => null key => skipped (Registry.cs:54-57)
		}
		if seen[e.Key] {
			if onIgnoreDuplicate != nil {
				onIgnoreDuplicate(e.Key)
			}
			continue // first occurrence wins (Registry.cs:59-63)
		}
		seen[e.Key] = true
		out = append(out, [2]string{e.Key, e.Value})
	}
	return out, nil
}

// EncodeRegistry renders the document. Entries whose stored value is nil are skipped on write,
// exactly like the SerializableEntries getter (Registry.cs:31-34); in Go a nil value is modeled
// by the sentinel empty-pointer state of the Store map — the Store drops it before calling here.
func EncodeRegistry(entries [][2]string) ([]byte, error) {
	w := wireRegistry{XMLnsXSD: xsdNamespace, XMLnsXSI: xsiNamespace}
	w.Entries = make([]wireEntry, 0, len(entries))
	for _, kv := range entries {
		w.Entries = append(w.Entries, wireEntry{Key: kv[0], Value: kv[1]})
	}
	return marshalLegacy(&w)
}

// --- FileTime conversion (UpgradeService.cs:56-63,83 stores DateTime.Now.ToFileTime() text) ----

// windowsEpochOffset100ns is the number of 100ns ticks between 1601-01-01 and 1970-01-01.
const windowsEpochOffset100ns = 116444736000000000

// ParseFileTime converts the legacy "ToFileTime()" decimal string into a time.Time.
func ParseFileTime(value string) (time.Time, error) {
	var ticks int64
	if _, err := fmt.Sscanf(value, "%d", &ticks); err != nil {
		return time.Time{}, fmt.Errorf("registry value %q is not a FILETIME: %w", value, err)
	}
	if ticks <= 0 {
		return time.Time{}, fmt.Errorf("registry value %q is not a valid FILETIME", value)
	}
	sec := ticks / 10_000_000
	nsec := (ticks % 10_000_000) * 100
	base := time.Unix(sec-windowsEpochOffset100ns/10_000_000, nsec).UTC()
	return base.Local(), nil
}

// FormatFileTime renders time.Time like C# DateTime.ToFileTime().ToString().
func FormatFileTime(t time.Time) string {
	ticks := (t.UTC().UnixNano()/100 + windowsEpochOffset100ns)
	return fmt.Sprintf("%d", ticks)
}

// RegistryKeys is the domain-level alias set so callers can reference the two keys in use without
// importing domain constants twice.
var (
	RegistryKeyLastUpdateCheckDate = domain.RegistryKeyLastUpdateCheckDate
	RegistryKeyImportInitialFolder = domain.RegistryKeyImportInitialFolder
)
