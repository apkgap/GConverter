# assets/i18n — shipped string catalogs

One flat JSON catalog per culture code: `{ "LegacyKey": "value" }` with the **legacy C# resource
key names verbatim** (the Go side looks strings up by the same names as `Properties.Resources.<Key>`
in C# — e.g. `translate("ApplicationWillTerminateInMultipleSeconds", n)`). `{0}`/`{1}` placeholders
are kept exactly as in the resx so a future re-extraction is diffable. UTF-8, no BOM.

Catalog size: the neutral `FileConverter/Application/FileConverter/Properties/Resources.resx`
holds 161 `<data>` keys; the 7 orphan/dead keys of docs/03 § 5.2 (`Close`, `MoveUpSelectedPreset`,
`MoveDownSelectedPreset`, `HardwareAccelerationModeD3D11Name`, `HardwareAccelerationModeDXVA2Name`,
`HardwareAccelerationModeOpenCLName`, `HardwareAccelerationModeVulkanName`) are pruned, leaving the
**154-key live catalog** in `en.json`. Every other culture ships exactly the keys its own resx
defines; the runtime falls back to `en` for absent keys (docs/00 § 9).

## Provenance

* 26 legacy cultures + `en` were **machine-extracted** from the read-only legacy resx tree by
  `_extract.py` in this directory (run `python assets/i18n/_extract.py` from `file-converter-go/`;
  it is idempotent and prints the per-culture key counts). Phase 3 owns the equivalent Go script
  (`scripts/i18n_extract.go`, docs/00 § 9) which must produce byte-identical output.
* `th.json` is a **new Thai translation authored for this port** (no `Resources.th-*.resx` exists
  in the legacy tree). `_extract.py` validates its key coverage against `en.json` instead of
  overwriting it.
* Culture-code canonicalization (docs/03 § 5.1, § 7 A4/A5):
  - `Resources.ja-jp.resx` → code **`ja-JP`** (legacy suffix was non-canonical lowercase).
  - `Resources.ru.resx` + `Resources.ru-RU.resx` fold into one **`ru`** catalog; the fuller ru-RU
    values win per key (docs/03 § 7 A5).
  - `FileConverter.ur.resx` (mis-named in legacy — its satellite was unreachable because the
    manifest base name was wrong) → code **`ur`**, values now actually functional for the first
    time. The frozen `domain.Locales()` contract lists the code `ur` (not `ur-PK`), so the file is
    `ur.json`; the mapping is recorded here honestly per docs/03 § 7 A4.
  - `Resources.en.resx` (147 keys, all a subset of the neutral file) is **not** shipped separately;
    the neutral resx is the canonical English source.
* Anomalies preserved/ignored by the extractor: legacy culture files define keys the neutral resx
  never had — de-DE `DiagnosticsButtonTitle`, `OuputFileNameTemplateSample`,
  `RecommendeBitrateRangeInBlue`, `SettingsButtonTitle` (legacy misspellings) and el-GR / he-IL
  `SayThanksButtonTitle`. They were unreachable in C# (the ResourceManager never resolves them) and
  are ignored here; the extractor prints them on every run so nothing is silently dropped.

## Catalog inventory (28 files — see report note on the docs' "27" count)

The frozen `domain.Locales()` returns 28 codes (`en`, `th` + 26 legacy cultures; docs/00 § 9's
"27" predates the corrected enumeration). One JSON per code, `en` and `th` complete at 154 keys.
