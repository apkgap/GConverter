#!/usr/bin/env python3
"""Regenerate the shipped i18n JSON catalogs from the legacy C# .resx inventory.

Provenance (docs/00_MASTER_BLUEPRINT_GO_WAILS.md section 9, docs/03_QUEUE_AND_SYSTEM_CONTRACT.md
sections 5.1/5.2):

  Source tree (READ-ONLY):  ../../../FileConverter/Application/FileConverter/Properties/
    - Resources.resx              neutral English, 161 <data> keys  -> en.json (canonical source)
    - Resources.<culture>.resx    28 culture satellites
    - FileConverter.ur.resx       Urdu, mis-named in legacy (the satellite was unreachable there);
                                  it is a complete 161-key translation and ships here as ur.json
                                  under the frozen domain.Locales() code "ur" (docs/03 section 7 A4).

  Culture-code canonicalization (docs/03 section 5.1 / docs/00 section 9):
    - ja-jp  -> ja-JP     (legacy resx suffix is non-canonical lowercase)
    - ru + ru-RU fold into a single "ru": the ru-RU file is the fuller of the two, so its value wins
      wherever both files define the same key (docs/03 section 7 A5).
    - Resources.en.resx is NOT shipped as a separate catalog: the neutral Resources.resx is the
      canonical English source (docs/00 section 9). Keys that exist in Resources.en.resx but not in
      the neutral file would be reported by this script as anomalies; there are none.
    - ur stays "ur" (the frozen domain.Locales() contract lists "ur"; a ur-PK alias file is not
      generated because no frozen code references it).

  Pruned keys (never shipped, docs/03 section 5.2 audit): the 4 dead HardwareAccelerationMode
  satellite names (D3D11/DXVA2/OpenCL/Vulkan - no enum member exists) plus the 3 unreferenced UI
  keys Close / MoveUpSelectedPreset / MoveDownSelectedPreset => 161 - 7 = 154 live keys.

  Catalog content rule: each culture file contains EXACTLY the <data> keys that its own resx
  defines (minus the pruned set). Untranslated keys are absent by design; the Go/TS runtime falls
  back to en for missing keys (docs/00 section 9, frontend/src/i18n loader).

  th.json is a NEW native-grade Thai translation authored for this port (not resx-derived); this
  script never overwrites it - it only validates its key coverage.

Usage (from the file-converter-go directory):
    python assets/i18n/_extract.py
Exit code 0 and a printed per-culture key-count table on success.
"""

import json
import os
import sys
import xml.etree.ElementTree as ET

HERE = os.path.dirname(os.path.abspath(__file__))
PROPS = os.path.normpath(os.path.join(
    HERE, "..", "..", "..",
    "FileConverter", "Application", "FileConverter", "Properties"))

# The 7 orphan/dead keys of the docs/03 section 5.2 audit - pruned from every catalog.
DEAD_KEYS = {
    "Close",
    "MoveUpSelectedPreset",
    "MoveDownSelectedPreset",
    "HardwareAccelerationModeD3D11Name",
    "HardwareAccelerationModeDXVA2Name",
    "HardwareAccelerationModeOpenCLName",
    "HardwareAccelerationModeVulkanName",
}

# Frozen shipped codes (internal/domain/events.go Locales()).
SHIPPED = [
    "en", "th",
    "ar-EG", "cs-CZ", "de-DE", "el-GR", "es-ES", "fa-IR", "fr-FR", "hi-IN", "he-IL", "hu-HU",
    "id-ID", "it-IT", "ja-JP", "ko-KR", "pl-PL", "pt-BR", "pt-PT", "ru", "sr-Cyrl", "sr-Latn",
    "sv-SE", "tr-TR", "ur", "vi-VN", "zh-CN", "zh-TW",
]


def parse_resx(path):
    """Return an ordered dict of key -> value for every <data name=...> element in a resx file."""
    tree = ET.parse(path)
    out = {}
    for elem in tree.getroot():
        if elem.tag != "data":
            continue
        name = elem.get("name")
        if not name:
            continue
        value = ""
        for child in elem:
            if child.tag == "value":
                value = child.text if child.text is not None else ""
                break
        out[name] = value
    return out


def write_catalog(code, mapping):
    """Write one flat JSON catalog: legacy key names verbatim, {0}/{1} placeholders preserved."""
    path = os.path.join(HERE, code + ".json")
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        json.dump(mapping, fh, ensure_ascii=False, indent=2)
        fh.write("\n")
    return path


def main():
    if not os.path.isdir(PROPS):
        sys.stderr.write("legacy Properties directory not found: %s\n" % PROPS)
        return 1

    neutral = parse_resx(os.path.join(PROPS, "Resources.resx"))
    print("neutral Resources.resx raw keys: %d" % len(neutral))
    en = {k: v for k, v in neutral.items() if k not in DEAD_KEYS}
    print("en live keys after pruning %d dead: %d" % (len(DEAD_KEYS), len(en)))
    if len(en) != 154:
        sys.stderr.write("expected the 154-key live catalog, got %d\n" % len(en))
        return 1

    # Resources.en.resx cross-check only (docs/03 section 5.1 row 6: 147 <data> elements).
    en_sat = parse_resx(os.path.join(PROPS, "Resources.en.resx"))
    extra = [k for k in en_sat if k not in neutral]
    if extra:
        sys.stderr.write("Resources.en.resx defines keys absent from the neutral resx: %r\n" % extra)
        return 1
    print("Resources.en.resx raw keys: %d (all present in neutral; not shipped separately)" % len(en_sat))

    # resx suffix -> shipped culture code. ja-jp is canonicalized to ja-JP; the two Russian files
    # fold into "ru" with ru-RU values preferred; the mis-named FileConverter.ur.resx maps to "ur".
    sources = {
        "ar-EG": ["Resources.ar-EG.resx"],
        "cs-CZ": ["Resources.cs-CZ.resx"],
        "de-DE": ["Resources.de-DE.resx"],
        "el-GR": ["Resources.el-GR.resx"],
        "es-ES": ["Resources.es-ES.resx"],
        "fa-IR": ["Resources.fa-IR.resx"],
        "fr-FR": ["Resources.fr-FR.resx"],
        "he-IL": ["Resources.he-IL.resx"],
        "hi-IN": ["Resources.hi-IN.resx"],
        "hu-HU": ["Resources.hu-HU.resx"],
        "id-ID": ["Resources.id-ID.resx"],
        "it-IT": ["Resources.it-IT.resx"],
        "ja-JP": ["Resources.ja-jp.resx"],
        "ko-KR": ["Resources.ko-KR.resx"],
        "pl-PL": ["Resources.pl-PL.resx"],
        "pt-BR": ["Resources.pt-BR.resx"],
        "pt-PT": ["Resources.pt-PT.resx"],
        "ru": ["Resources.ru.resx", "Resources.ru-RU.resx"],  # later file wins per key
        "sr-Cyrl": ["Resources.sr-Cyrl.resx"],
        "sr-Latn": ["Resources.sr-Latn.resx"],
        "sv-SE": ["Resources.sv-SE.resx"],
        "tr-TR": ["Resources.tr-TR.resx"],
        "ur": ["FileConverter.ur.resx"],
        "vi-VN": ["Resources.vi-VN.resx"],
        "zh-CN": ["Resources.zh-CN.resx"],
        "zh-TW": ["Resources.zh-TW.resx"],
    }

    write_catalog("en", en)
    counts = {"en": len(en)}

    for code in sorted(sources):
        merged = {}
        for fname in sources[code]:
            raw = parse_resx(os.path.join(PROPS, fname))
            for k, v in raw.items():
                merged[k] = v
        catalog = {}
        # Preserve neutral-file key order for diffability; only keys the resx actually defines.
        for k in neutral:
            if k in merged and k not in DEAD_KEYS:
                catalog[k] = merged[k]
        unknown = [k for k in merged if k not in neutral and k not in DEAD_KEYS]
        if unknown:
            sys.stderr.write("%s: keys not in neutral catalog (ignored): %r\n" % (code, unknown))
        counts[code] = len(catalog)
        write_catalog(code, catalog)

    th_path = os.path.join(HERE, "th.json")
    if os.path.exists(th_path):
        with open(th_path, encoding="utf-8") as fh:
            th = json.load(fh)
        missing = [k for k in en if k not in th]
        extra_th = [k for k in th if k not in en]
        if missing or extra_th:
            sys.stderr.write("th.json coverage error missing=%r extra=%r\n" % (missing, extra_th))
            return 1
        counts["th"] = len(th)
    else:
        print("th.json not present yet (authored by hand, validated on re-run)")

    total = len([c for c in counts if counts[c]])
    print("catalogs on disk: %d" % len([f for f in os.listdir(HERE) if f.endswith(".json")]))
    for code in SHIPPED:
        if code == "th" and "th" not in counts:
            continue
        print("%-8s %d" % (code, counts[code]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
