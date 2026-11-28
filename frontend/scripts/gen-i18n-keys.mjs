// Worker D one-run generator (docs/03 § 5.2 is the normative English string table).
// Parses docs/03_QUEUE_AND_SYSTEM_CONTRACT.md § 5.2, prunes the 7 orphan/dead keys recorded in the
// § 5.2 key-count audit, and writes frontend/src/i18n/catalog.ts: the typed 154-key catalog plus the
// verbatim English fallback dictionary. Commit the generated file; re-run only when docs/03 changes.
//
// Run from frontend/:  node scripts/gen-i18n-keys.mjs

import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const frontendDir = join(here, '..');
const docPath = join(frontendDir, '..', 'docs', '03_QUEUE_AND_SYSTEM_CONTRACT.md');
const outPath = join(frontendDir, 'src', 'i18n', 'catalog.ts');

// Keys pruned from the shipped catalog (docs/03 § 5.2 audit + docs/00 § 9): 4 dead HardwareAccel
// labels + 3 unreferenced UI keys. 161 − 7 = 154.
const PRUNED = new Set([
  'Close',
  'MoveUpSelectedPreset',
  'MoveDownSelectedPreset',
  'HardwareAccelerationModeD3D11Name',
  'HardwareAccelerationModeDXVA2Name',
  'HardwareAccelerationModeOpenCLName',
  'HardwareAccelerationModeVulkanName',
]);

const doc = readFileSync(docPath, 'utf8').replace(/\r\n/g, '\n');
const lines = doc.split('\n');

const start = lines.findIndex((l) => l.startsWith('### 5.2 '));
const end = lines.findIndex((l) => l.startsWith('### 5.3 '));
if (start < 0 || end < 0 || end <= start) {
  throw new Error('Could not locate docs/03 § 5.2 region — aborting without writing output');
}

/** @type {{ key: string, value: string }[]} */
const entries = [];
const seen = new Set();

function push(key, value) {
  if (seen.has(key)) {
    throw new Error(`Duplicate key in § 5.2 parse: ${key}`);
  }
  seen.add(key);
  entries.push({ key, value });
}

const pairRe = /`([A-Za-z0-9_]+)`\s*=\s*"([^"]*)"/g;
let inFence = false;
let fenceKey = null;
let fenceLines = [];

for (let i = start; i < end; i++) {
  const line = lines[i];
  if (inFence) {
    if (line.trim() === '```') {
      inFence = false;
      push(fenceKey, fenceLines.join('\n'));
      fenceKey = null;
      fenceLines = [];
    } else {
      fenceLines.push(line);
    }
    continue;
  }
  const fenceHead = line.match(/^\*\*[^*]+\*\*: `([A-Za-z0-9_]+)` =\s*$/);
  if (fenceHead && lines[i + 1] && lines[i + 1].trim() === '```') {
    inFence = true;
    fenceKey = fenceHead[1];
    fenceLines = [];
    i++; // skip opening fence marker
    continue;
  }
  let m;
  pairRe.lastIndex = 0;
  while ((m = pairRe.exec(line)) !== null) {
    push(m[1], m[2]);
  }
}

const shipped = entries.filter((e) => !PRUNED.has(e.key));

if (entries.length !== 161) {
  throw new Error(`Expected 161 § 5.2 keys, parsed ${entries.length} — check the parse before shipping`);
}
if (shipped.length !== 154) {
  throw new Error(`Expected 154 shipped keys after pruning 7, got ${shipped.length}`);
}

const union = shipped.map((e) => `  | '${e.key}'`).join('\n');
const keyArray = shipped.map((e) => `  '${e.key}',`).join('\n');
const valueMap = shipped.map((e) => `  '${e.key}': ${JSON.stringify(e.value)},`).join('\n');

const out = `// GENERATED FILE — do not edit by hand.
// Source: docs/03_QUEUE_AND_SYSTEM_CONTRACT.md § 5.2 (normative English string table, 161 keys),
// pruned of the 7 orphan/dead keys from the § 5.2 audit (docs/00 § 9): Close, MoveUpSelectedPreset,
// MoveDownSelectedPreset, HardwareAccelerationModeD3D11Name, HardwareAccelerationModeDXVA2Name,
// HardwareAccelerationModeOpenCLName, HardwareAccelerationModeVulkanName. 161 − 7 = 154 keys.
// Regenerate with: node scripts/gen-i18n-keys.mjs   (frontend/scripts/gen-i18n-keys.mjs)

/** One of the 154 shipped resource keys — legacy resx names verbatim (docs/00 § 9). */
export type I18nKey =
${union};

/** The full shipped key list, in § 5.2 document order. */
export const I18N_KEYS: readonly I18nKey[] = [
${keyArray}
];

/**
 * Canonical English dictionary (values verbatim from docs/03 § 5.2). Doubles as the frontend
 * fallback when a locale JSON catalog from assets/i18n is missing or fails to load.
 */
export const EN_VALUES: Readonly<Record<I18nKey, string>> = {
${valueMap}
};
`;

mkdirSync(dirname(outPath), { recursive: true });
writeFileSync(outPath, out, 'utf8');
console.log(`Wrote ${outPath}: ${shipped.length} keys (parsed ${entries.length} before pruning).`);
