package config

import (
	"strconv"
	"strings"

	"github.com/apkgap/gconverter/internal/domain"
)

// Migration rules R1–R10 (docs/02 § 4.2, legacy Services/SettingsService.Migration.cs:10-72 and
// Services/SettingsService.cs:79-104,153-160). R4/R5 (key renames), R6 (relevance pruning) and
// R7/R8 (lowercase+coerce, duration clamp) execute inside the decoder — see xml.go — because in
// legacy they live in the ConversionPreset/Settings deserializers themselves. What remains here
// is the version-gated migrator (R1–R3), the version stamp (R10) and the post-install structural
// refresh (R9, implemented on the Store).

// MigrateResult reports what the migrator did, so callers can emit the exact legacy log lines.
type MigrateResult struct {
	FromVersion int
	ToVersion   int
	// Migrated is false when the document was already at SettingsSchemaVersion.
	Migrated bool
}

// MigrateSettingsToCurrentVersion is SettingsService.MigrateSettingsToCurrentVersion
// (SettingsService.Migration.cs:10-22): capture the read version, run the per-preset rules with
// it, no app-level migration exists in v2.2.0, then stamp R10. The legacy migrator has no
// try/catch — any error returned here must abort Load/PostInstallInit at the caller, same as an
// unhandled C# exception would.
func MigrateSettingsToCurrentVersion(s *domain.Settings) (MigrateResult, error) {
	res := MigrateResult{FromVersion: s.SerializationVersion, ToVersion: domain.SettingsSchemaVersion}
	if s.SerializationVersion == domain.SettingsSchemaVersion {
		return res, nil
	}
	res.Migrated = true
	for _, p := range s.Presets {
		if p == nil {
			continue
		}
		if err := migratePreset(p, s.SerializationVersion); err != nil {
			return res, err
		}
	}
	// R10: version stamp (SettingsService.cs:86,158). Persistence (immediate save on the normal
	// load path, deferred save on the post-install path) is the Store's job.
	s.SerializationVersion = domain.SettingsSchemaVersion
	return res, nil
}

// migratePreset applies the version-gated rules to one preset.
func migratePreset(p *domain.Preset, settingsVersion int) error {
	if settingsVersion <= 2 {
		// R1 — VideoEncodingSpeed spaced legacy labels (SettingsService.Migration.cs:26-55).
		// Enum.TryParse is case-SENSITIVE (no StringComparison flag is passed), so a value that
		// already parses (e.g. "Medium", "Faster", or an old-but-valid "VeryFast") is left
		// untouched; unparseable values outside the four known labels ("Turbo") are silently kept.
		raw := p.Settings[domain.SettingVideoEncodingSpeed]
		if _, ok := p.Settings[domain.SettingVideoEncodingSpeed]; ok {
			if !parsesVideoSpeed(raw) {
				if fixed, known := domain.LegacyVideoSpeedLabels[raw]; known {
					if err := p.SetSetting(domain.SettingVideoEncodingSpeed, fixed.String()); err != nil {
						return err
					}
				}
			}
		}
	}

	if settingsVersion <= 3 {
		// R2/R3 — decimal-comma repair for ImageScale/VideoScale (GitHub issue #5,
		// SettingsService.Migration.cs:57-70). Only when the key is present on the preset.
		for _, key := range []string{domain.SettingImageScale, domain.SettingVideoScale} {
			scale, present := p.Settings[key]
			if !present {
				continue
			}
			if err := p.SetSetting(key, strings.ReplaceAll(scale, ",", ".")); err != nil {
				return err
			}
		}
	}
	return nil
}

// parsesVideoSpeed mirrors Enum.TryParse<VideoEncodingSpeed>(value) with default (case-sensitive,
// exact-name) semantics. Numeric underlying text is also accepted, exactly like Enum.TryParse, so
// values such as "12" are "parseable" and deliberately left untouched by R1.
func parsesVideoSpeed(value string) bool {
	if value == "" {
		return false // Enum.TryParse("") fails → the four-label switch in R1 just won't match
	}
	for _, name := range []string{"UltraFast", "SuperFast", "VeryFast", "Faster", "Fast",
		"Medium", "Slow", "Slower", "VerySlow"} {
		if name == value {
			return true
		}
	}
	_, err := strconv.Atoi(value)
	return err == nil
}
