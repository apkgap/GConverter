// Input-format matrix (docs/03 § 4.3 right column): TreeView of categories filtered by the
// preset's OutputType; category checkbox IsThreeState (true iff all members checked, false iff
// none, indeterminate otherwise); leaf pills toggle preset.inputTypes entries (lowercase, as the
// legacy InputExtension binding does). Categories lacking a server matrix fall back to the frozen
// § 2.4 tables in domainMath. Office-missing extensions render in the error brush #FF4100 with the
// legacy tooltip (ExtensionDTO.error from GetExtensionMatrix).

import { useEffect, useMemo, useState } from 'react';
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
    <div className="space-y-3">
      {categories.map((cat) => {
        const members = cat.extensions.map((e) => e.name);
        const checkedCount = members.filter((m) => checkedExtensions.has(m)).length;
        const all = members.length > 0 && checkedCount === members.length;
        const none = checkedCount === 0;
        return (
          <div key={cat.name}>
            <label className="flex items-center gap-2 text-sm font-semibold text-fc-text">
              <input
                type="checkbox"
                ref={(el) => {
                  if (el !== null) {
                    el.indeterminate = !all && !none;
                  }
                }}
                checked={all}
                onChange={() => onToggleCategory(cat.name, !all)}
              />
              {enumDisplayName('String', cat.name)}
              <span className="text-xs font-normal text-fc-secondary">
                ({checkedCount}/{members.length})
              </span>
            </label>
            <div className="mt-1 flex flex-wrap gap-1">
              {cat.extensions.map((ext) => {
                const checked = checkedExtensions.has(ext.name);
                const officeError = ext.error !== '' ? ext.error : '';
                return (
                  <button
                    key={ext.name}
                    type="button"
                    title={
                      officeError !== ''
                        ? officeError
                        : ext.officeApp !== ''
                          ? `Microsoft ${ext.officeApp}`
                          : t('InputFormats')
                    }
                    onClick={() => onToggle(ext.name, !checked)}
                    className={`rounded-full border px-2 py-0.5 text-xs transition-colors ${
                      checked
                        ? 'border-fc-main bg-fc-mainLighter text-fc-mainDarker'
                        : 'border-fc-controlBorder bg-fc-button text-fc-secondary hover:bg-fc-buttonHover'
                    }`}
                    style={officeError !== '' && !checked ? { color: '#FF4100', borderColor: '#FF4100' } : undefined}
                  >
                    .{ext.name}
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}
      <div className="text-[11px] italic text-fc-secondary">{t('InputFormats')}</div>
    </div>
  );
}
