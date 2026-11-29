// Input-format matrix (docs/03 § 4.3 right column): TreeView of categories filtered by the
// preset's OutputType; category checkbox IsThreeState (true iff all members checked, false iff
// none, indeterminate otherwise); leaf pills toggle preset.inputTypes entries (lowercase, as the
// legacy InputExtension binding does). Categories lacking a server matrix fall back to the frozen
// § 2.4 tables in domainMath. Office-missing extensions render in the error brush #FF4100 with the
// legacy tooltip (ExtensionDTO.error from GetExtensionMatrix).

import { useEffect, useMemo, useState } from 'react';
import { Check } from 'lucide-react';
import type { ExtensionCategoryDTO, OutputType } from '../types/domain';
import { CompatibleInputExtensions } from '../types/domain';
import { api } from '../lib/wails';
import { categoryOf, isCategoryCompatibleWithOutputType } from '../lib/domainMath';
import { enumDisplayName, t } from '../i18n/translate';
import { useSettingsStore } from '../stores/settingsStore';

const CATEGORY_ORDER: readonly string[] = ['Audio', 'Video', 'Image', 'Animated Image', 'Document', 'Misc'];

function localMatrix(outputType: OutputType): ExtensionCategoryDTO[] {
  const byCat = new Map<string, ExtensionCategoryDTO>();
  for (const ext of CompatibleInputExtensions) {
    const cat = categoryOf(ext);
    if (!isCategoryCompatibleWithOutputType(outputType, cat)) {
      continue;
    }
    let entry = byCat.get(cat);
    if (entry === undefined) {
      entry = { name: cat, extensions: [], checked: false };
      byCat.set(cat, entry);
    }
    entry.extensions.push({ name: ext, checked: false, officeApp: '', error: '' });
  }
  return CATEGORY_ORDER.filter((c) => byCat.has(c)).map((c) => byCat.get(c)!);
}

interface ExtensionMatrixProps {
  outputType: OutputType;
  checkedExtensions: ReadonlySet<string>;
  onToggle: (extension: string, on: boolean) => void;
  onToggleCategory: (category: string, on: boolean) => void;
}

export function ExtensionMatrix(props: ExtensionMatrixProps): JSX.Element {
  const { outputType, checkedExtensions, onToggle, onToggleCategory } = props;
  const setMatrix = useSettingsStore((s) => s.setMatrix);
  const cached = useSettingsStore((s) => s.matrixCache[outputType]);
  const [fallback, setFallback] = useState<ExtensionCategoryDTO[] | null>(null);

  // Server matrix (categories filtered by § 2.4 + Office availability probe) with local fallback.
  useEffect(() => {
    let alive = true;
    api
      .getExtensionMatrix(outputType)
      .then((matrix) => {
        if (alive) {
          setMatrix(outputType, matrix);
        }
      })
      .catch(() => {
        if (alive) {
          setFallback(localMatrix(outputType));
        }
      });
    return () => {
      alive = false;
    };
  }, [outputType, setMatrix]);

  const categories = useMemo(() => {
    const source = cached ?? fallback;
    if (source === undefined || source === null) {
      return localMatrix(outputType);
    }
    return source;
  }, [cached, fallback, outputType]);

  return (
    <div className="divide-y divide-fc-controlBorder">
      {categories.map((cat) => {
        const members = cat.extensions.map((e) => e.name);
        const checkedCount = members.filter((m) => checkedExtensions.has(m)).length;
        const all = members.length > 0 && checkedCount === members.length;
        const none = checkedCount === 0;
        return (
          <div key={cat.name} className="py-3 first:pt-0 last:pb-0">
            <label className="flex cursor-pointer items-center gap-2 text-sm font-medium text-fc-text">
              <input
                type="checkbox"
                ref={(el) => {
                  if (el !== null) {
                    el.indeterminate = !all && !none;
                  }
                }}
                checked={all}
                className="h-4 w-4 shrink-0 accent-fc-main"
                onChange={() => onToggleCategory(cat.name, !all)}
              />
              <span className="min-w-0 break-words">{enumDisplayName('String', cat.name)}</span>
              <span className="ml-auto shrink-0 rounded bg-fc-tileHover px-1.5 py-0.5 text-xs tabular-nums text-fc-secondary">
                {checkedCount}/{members.length}
              </span>
            </label>
            <div className="mt-2 flex flex-wrap gap-1.5">
              {cat.extensions.map((ext) => {
                const checked = checkedExtensions.has(ext.name);
                const officeError = ext.error !== '' ? ext.error : '';
                return (
                  <button
                    key={ext.name}
                    type="button"
                    aria-pressed={checked}
                    title={
                      officeError !== ''
                        ? officeError
                        : ext.officeApp !== ''
                          ? `Microsoft ${ext.officeApp}`
                          : t('InputFormats')
                    }
                    onClick={() => onToggle(ext.name, !checked)}
                    className={`inline-flex min-h-7 items-center gap-1 rounded-md border px-2 font-mono text-xs transition-colors ${
                      checked
                        ? 'border-blue-300 bg-fc-mainLighter text-blue-800 dark:border-blue-500/60 dark:text-blue-200'
                        : 'border-fc-controlBorder bg-fc-button text-fc-secondary hover:bg-fc-buttonHover hover:text-fc-text'
                    }`}
                    style={officeError !== '' && !checked ? { color: '#FF4100', borderColor: '#FF4100' } : undefined}
                  >
                    <span className="grid w-3 place-items-center" aria-hidden="true">{checked && <Check size={11} />}</span>
                    .{ext.name}
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}
