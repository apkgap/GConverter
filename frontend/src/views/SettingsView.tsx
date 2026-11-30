// SettingsView — docs/03 § 4.3 (three sections: Conversion Presets / Application / About).
// Left: preset tree (PresetTree) + toolbar bound to the preset CRUD methods (Add Preset, Add
// Folder, Duplicate, Delete, Import XML, Export XML) — CRUD rules per the audit-corrected § 4.3
// (defaults ARE editable/deletable exactly as the legacy UI allows; no remove-blockers exist in
// v2.2.0). Right: inspector — NoPresetSelected / FolderSelected / PresetSelected templates as in
// legacy, incl. the 17-entry OutputType combo WITH Avif (the fixed legacy ComboBox bug), the
// tri-state input-extension matrix, the dynamic per-OutputType control matrix, post-conversion
// action, and the filename template editor with token chips + live PreviewOutputPath sample.
// Footer: Save (SaveSettings → settings:changed) and Ok/Close (RevertSettings — the legacy
// "close without save", with the VM-staleness bug fixed by always rebuilding the draft).

import { Fragment, useEffect, useMemo, useState } from 'react';
import { ChevronDown, Copy, Download, FolderPlus, Plus, Save, Trash2, Upload } from 'lucide-react';
import {
  useSettingsStore,
  directChildFolders,
  directChildPresets,
  isDirty,
} from '../stores/settingsStore';
import { useUiStore } from '../stores/uiStore';
import { PresetTree, applyFolderRename } from '../components/PresetTree';
import { ExtensionMatrix } from '../components/ExtensionMatrix';
import { OutputTypeMatrix } from '../components/OutputTypeMatrix';
import { SkeletonBlock, SkeletonLine, SkeletonRegion, SkeletonTreeNode } from '../components/Skeleton';
import { presetNameError, fullNameParts, joinFullName } from '../lib/validation';
import {
  OUTPUT_CATEGORY_HEADERS,
  OUTPUT_SELECTOR_ORDER,
  POST_CONVERSION_ACTIONS,
  cleanPresetSettings,
  coerceInputTypes,
  categoryOf,
  isCategoryCompatibleWithOutputType,
} from '../lib/domainMath';
import { api, errorMessage, runtimeSurface } from '../lib/wails';
import { enumDisplayName, localeDisplayName, t } from '../i18n/translate';
import type {
  AppInfoDTO,
  HardwareAccelMode,
  InputPostConversionAction,
  OutputType,
  PresetDTO,
  UpgradeInfoDTO,
} from '../types/domain';
import { CompatibleInputExtensions, LOCALES, WindowMain } from '../types/domain';

const TEMPLATE_TOKENS = ['(p)', '(f)', '(o)', '(i)', '(d0)', '(d1)', '(n:i)', '(n:c)', '(p:d)', '(p:m)', '(p:v)', '(p:p)'];

// Category membership for tri-state bulk toggling (docs/00 § 2.4, 62-entry list bucketed).
const CATEGORY_MEMBERS: Readonly<Record<string, readonly string[]>> = (() => {
  const out: Record<string, string[]> = {};
  for (const ext of CompatibleInputExtensions) {
    const c = categoryOf(ext);
    const list = out[c] ?? [];
    list.push(ext);
    out[c] = list;
  }
  return out;
})();

export function SettingsView(): JSX.Element {
  const settings = useSettingsStore((s) => s.settings);
  const baseline = useSettingsStore((s) => s.baseline);
  const lastError = useSettingsStore((s) => s.lastError);
  const activeTab = useSettingsStore((s) => s.activeTab);
  const load = useSettingsStore((s) => s.load);
  const setActiveTab = useSettingsStore((s) => s.setActiveTab);
  const commitSave = useSettingsStore((s) => s.commitSave);
  const revert = useSettingsStore((s) => s.revert);
  const setPage = useUiStore((s) => s.setPage);

  useEffect(() => {
    void load();
  }, [load]);

  const dirty = isDirty(settings, baseline);

  const close = async (): Promise<void> => {
    await revert();
    api.showWindow(WindowMain).catch((e: unknown) => console.warn(errorMessage(e)));
    setPage(WindowMain);
  };

  return (
    <div className="flex h-full min-h-0 flex-col p-3 lg:p-5">
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-lg border border-fc-controlBorder bg-fc-background">
        <div className="flex shrink-0 flex-wrap items-center gap-x-5 border-b border-fc-controlBorder px-4">
          {(
            [
              ['presets', t('ConversionPresets')],
              ['application', t('Application')],
              ['about', t('About')],
            ] as const
          ).map(([tab, label]) => (
            <button
              key={tab}
              type="button"
              aria-pressed={activeTab === tab}
              onClick={() => setActiveTab(tab)}
              className={`border-b-2 py-3 text-[13px] font-semibold transition-colors ${
                activeTab === tab
                  ? 'border-fc-main text-blue-700 dark:text-blue-300'
                  : 'border-transparent text-fc-secondary hover:border-fc-controlBorder hover:text-fc-text'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        {lastError !== null && (
          <div className="mx-5 mt-3 rounded-lg border border-fc-error/30 bg-fc-errorBg px-3.5 py-2 text-xs font-medium text-fc-error">
            {lastError}
          </div>
        )}

        <div className={activeTab === 'presets' ? 'fc-presets-viewport min-h-0 flex-1' : 'fc-scroll min-h-0 flex-1 overflow-y-auto p-5'}>
          {activeTab === 'presets' && <PresetsTab />}
          {activeTab === 'application' && <ApplicationTab />}
          {activeTab === 'about' && <AboutTab />}
        </div>

        <div className="flex items-center justify-end gap-2.5 border-t border-fc-controlBorder bg-fc-background px-4 py-2.5">
          {settings !== null && dirty && (
            <span className="mr-auto inline-flex items-center gap-1.5 rounded-md bg-[#FFF8DD] px-2.5 py-1 text-xs font-semibold text-[#926000] dark:bg-[#F6C000]/15 dark:text-[#F6C000]">
              {t('UnsavedChanges')}
            </span>
          )}
          <button
            type="button"
            onClick={() => void close()}
            className="rounded-lg border border-fc-controlBorder bg-fc-button px-4 py-2 text-xs font-semibold text-fc-text transition-colors hover:bg-fc-tileHover"
          >
            {t('Ok')}
          </button>
          <button
            type="button"
            onClick={() => void commitSave()}
            disabled={!dirty}
            className="inline-flex items-center gap-1.5 rounded-lg bg-fc-main px-4 py-2 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-fc-mainDark disabled:cursor-not-allowed disabled:opacity-40"
          >
            <Save size={14} /> {t('Save')}
          </button>
        </div>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Tab 1 — presets tree + inspector
// ---------------------------------------------------------------------------

function PresetsTab(): JSX.Element {
  const settings = useSettingsStore((s) => s.settings);
  const lastError = useSettingsStore((s) => s.lastError);
  const selection = useSettingsStore((s) => s.selection);
  const addFolder = useSettingsStore((s) => s.addFolder);
  const addPreset = useSettingsStore((s) => s.addPreset);
  const duplicatePreset = useSettingsStore((s) => s.duplicatePreset);
  const deletePreset = useSettingsStore((s) => s.deletePreset);
  const importPresets = useSettingsStore((s) => s.importPresets);
  const exportPresets = useSettingsStore((s) => s.exportPresets);
  const [importPath, setImportPath] = useState('');
  const [exportPath, setExportPath] = useState('');
  const [feedback, setFeedback] = useState('');

  const presets = useMemo(() => settings?.presets ?? [], [settings]);
  // No draft in the store yet and the SettingsView load effect can still succeed → skeleton.
  // Never flashes once hydrated (App-boot applyExternal or load()), and a failed load falls
  // through to the real empty tree + the error banner instead of a permanent skeleton.
  const treeLoading = settings === null && lastError === null;
  const selectedPreset =
    selection !== null && selection.kind === 'preset'
      ? presets.find((p) => p.fullName === selection.path)
      : undefined;
  const selectedFolder = selection !== null && selection.kind === 'folder' ? selection.path : null;

  return (
    <div className="fc-presets-layout fc-scroll">
      <aside className="fc-preset-library flex min-w-0 flex-col bg-fc-window">
        <div className="flex items-center justify-between gap-2 border-b border-fc-controlBorder px-3 py-2.5">
          <h2 className="text-sm font-semibold">{t('ConversionPresets')}</h2>
          <span className="rounded bg-fc-tileHover px-1.5 py-0.5 text-xs tabular-nums text-fc-secondary">
            {treeLoading ? <SkeletonLine className="inline-block h-3 w-5 align-middle" /> : presets.length}
          </span>
        </div>
        <div className="flex flex-wrap gap-1 px-2 py-2">
          <ToolButton
            title={t('AddNewPreset')}
            label={t('AddNewPreset')}
            icon={<Plus size={15} />}
            primary
            onClick={() =>
              void addPreset(
                selectedFolder ?? fullNameParts(selectedPreset?.fullName ?? '').parent,
                selectedPreset?.fullName ?? null,
              )
            }
          />
          <ToolButton
            title={t('CreateANewFolder')}
            label={t('CreateANewFolder')}
            iconOnly
            icon={<FolderPlus size={14} />}
            onClick={() =>
              void addFolder(
                selectedFolder ?? fullNameParts(selectedPreset?.fullName ?? '').parent,
                t('DefaultFolderName'),
              )
            }
          />
          <ToolButton
            title={t('DuplicatePreset')}
            label={t('DuplicatePreset')}
            iconOnly
            icon={<Copy size={14} />}
            disabled={selectedPreset === undefined}
            onClick={() => selectedPreset !== undefined && void duplicatePreset(selectedPreset.fullName)}
          />
          <ToolButton
            title={t('RemoveSelectedPreset')}
            label={t('RemoveSelectedPreset')}
            iconOnly
            icon={<Trash2 size={14} />}
            disabled={selection === null}
            onClick={() => selection !== null && void deletePreset(selection.path)}
          />
        </div>
        <div className="fc-preset-list fc-scroll min-h-0 overflow-y-auto px-2 pb-2">
          {treeLoading ? (
            <SkeletonRegion labelKey="LoadingPresets" className="fc-tree space-y-0.5 py-1 text-sm">
              <SkeletonTreeNode depth={0} kind="folder" />
              <SkeletonTreeNode depth={1} hasTag />
              <SkeletonTreeNode depth={1} />
              <SkeletonTreeNode depth={0} kind="folder" />
              <SkeletonTreeNode depth={1} />
              <SkeletonTreeNode depth={0} />
            </SkeletonRegion>
          ) : (
            <PresetTree presets={presets} />
          )}
        </div>
        <details className="group shrink-0 border-t border-fc-controlBorder">
          <summary className="flex cursor-pointer list-none items-center gap-2 px-3 py-2.5 text-xs font-medium text-fc-text hover:bg-fc-tileHover">
            <ChevronDown size={14} className="-rotate-90 group-open:rotate-0" aria-hidden="true" />
            {t('ImportPresets')} / {t('ExportSelectedPresets')} XML
          </summary>
          <div className="space-y-2 px-3 pb-3">
            <div className="flex gap-1.5">
              <input
                aria-label={t('ImportXMLPath')}
                placeholder="presets.xml"
                value={importPath}
                onChange={(event) => setImportPath(event.target.value)}
                className="fc-input min-w-0 flex-1 rounded-md border border-fc-controlBorder bg-fc-button px-2 text-xs"
                dir="ltr"
              />
              <ToolButton
                title={t('ImportPresets')}
                label={t('ImportPresets')}
                icon={<Upload size={14} />}
                iconOnly
                disabled={importPath.trim() === ''}
                onClick={() => void importPresets(importPath).then((count) => setFeedback(`+${count}`))}
              />
            </div>
            <div className="flex gap-1.5">
              <input
                aria-label={t('ExportXMLPath')}
                placeholder="export.xml"
                value={exportPath}
                onChange={(event) => setExportPath(event.target.value)}
                className="fc-input min-w-0 flex-1 rounded-md border border-fc-controlBorder bg-fc-button px-2 text-xs"
                dir="ltr"
              />
              <ToolButton
                title={t('ExportSelectedPresets')}
                label={t('ExportSelectedPresets')}
                icon={<Download size={14} />}
                iconOnly
                disabled={selection === null || exportPath.trim() === ''}
                onClick={() => {
                  if (selection === null) return;
                  const names = selection.kind === 'preset'
                    ? [selection.path]
                    : presets.filter((item) => item.fullName.startsWith(`${selection.path}/`)).map((item) => item.fullName);
                  void exportPresets(exportPath, names).then((count) => setFeedback(`→ ${count}`));
                }}
              />
            </div>
            {feedback !== '' && <p role="status" className="text-xs tabular-nums text-fc-secondary">{feedback}</p>}
          </div>
        </details>
      </aside>

      <div className="fc-preset-editor fc-scroll min-w-0">
        {selection === null && (
          <div className="flex min-h-36 items-center justify-center text-sm text-fc-secondary">
            {t('NoPresetSelected')}
          </div>
        )}
        {selectedFolder !== null && <FolderInspector folderPath={selectedFolder} presets={presets} />}
        {selectedPreset !== undefined && <PresetInspector preset={selectedPreset} presets={presets} />}
      </div>
    </div>
  );
}

function ToolButton(props: {
  label: string;
  title: string;
  icon: JSX.Element;
  onClick: () => void;
  disabled?: boolean;
  iconOnly?: boolean;
  primary?: boolean;
}): JSX.Element {
  return (
    <button
      type="button"
      title={props.title}
      aria-label={props.label}
      onClick={props.onClick}
      disabled={props.disabled}
      className={`inline-flex min-h-8 shrink-0 items-center justify-center gap-1.5 rounded-md border text-xs font-medium disabled:cursor-not-allowed disabled:opacity-40 ${props.iconOnly ? 'w-7' : 'px-2'} ${
        props.primary
          ? 'border-transparent bg-fc-mainDark text-white hover:bg-blue-800'
          : 'border-fc-controlBorder bg-fc-button text-fc-text hover:bg-fc-buttonHover'
      }`}
    >
      <span aria-hidden="true">{props.icon}</span>
      {!props.iconOnly && <span>{props.label}</span>}
    </button>
  );
}

function FolderInspector({ folderPath, presets }: { folderPath: string; presets: readonly PresetDTO[] }): JSX.Element {
  const applyPresets = useSettingsStore((s) => s.applyPresets);
  const select = useSettingsStore((s) => s.select);
  const [name, setName] = useState(fullNameParts(folderPath).shortName);
  useEffect(() => {
    setName(fullNameParts(folderPath).shortName);
  }, [folderPath]);

  const parent = fullNameParts(folderPath).parent;
  const siblings = useMemo(
    () =>
      directChildFolders(presets, parent)
        .map((f) => fullNameParts(f).shortName)
        .filter((f) => f !== fullNameParts(folderPath).shortName),
    [presets, parent, folderPath],
  );
  const error = presetNameError(name, siblings);

  const commit = (): void => {
    if (error !== '' || name === fullNameParts(folderPath).shortName) {
      return;
    }
    applyPresets(applyFolderRename(presets, folderPath, name));
    select({ kind: 'folder', path: joinFullName(parent, name) });
  };

  return (
    <fieldset className="m-3 min-w-0 max-w-md rounded-lg border border-fc-controlBorder p-3">
      <legend className="px-1 text-sm font-bold">{t('PresetFolder')}</legend>
      <label className="block text-sm">
        {t('PresetFolderName')}
        <input
          value={name}
          onChange={(e) => setName(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => e.key === 'Enter' && commit()}
          className={`mt-1 w-full rounded border px-2 py-1 ${error !== '' ? 'border-fc-error bg-fc-errorBg' : 'border-fc-controlBorder bg-fc-button'}`}
        />
      </label>
      {error !== '' && <div className="mt-1 text-xs text-fc-error">{error}</div>}
    </fieldset>
  );
}

function PresetInspector({ preset, presets }: { preset: PresetDTO; presets: readonly PresetDTO[] }): JSX.Element {
  const updatePreset = useSettingsStore((s) => s.updatePreset);
  const renamePreset = useSettingsStore((s) => s.renamePreset);
  const setBootError = useUiStore((s) => s.setBootError);
  const [nameDraft, setNameDraft] = useState(preset.shortName);
  const [templateError, setTemplateError] = useState('');
  const [preview, setPreview] = useState('');

  useEffect(() => {
    setNameDraft(preset.shortName);
  }, [preset.fullName, preset.shortName]);

  const siblings = useMemo(
    () =>
      directChildPresets(presets, fullNameParts(preset.fullName).parent)
        .filter((p) => p.fullName !== preset.fullName)
        .map((p) => p.shortName),
    [presets, preset.fullName, preset.shortName],
  );
  const nameError = presetNameError(nameDraft, siblings);

  const patch = (partial: Partial<PresetDTO>): void => {
    updatePreset({ ...preset, ...partial });
  };

  const commitRename = (): void => {
    if (nameError !== '' || nameDraft === preset.shortName) {
      return;
    }
    const newFullName = joinFullName(fullNameParts(preset.fullName).parent, nameDraft);
    void renamePreset(preset.fullName, newFullName).catch((e: unknown) => setBootError(errorMessage(e)));
  };

  const checkedSet = useMemo(() => new Set(preset.inputTypes.map((x) => x.toLowerCase())), [preset.inputTypes]);

  const onOutputTypeChange = (outputType: OutputType): void => {
    // OutputType setter parity (ConversionPreset.cs): coerce input types to the new compatibility
    // set and prune settings keys that the new type does not seed (Clean / SetSettingsValue drop).
    patch({
      outputType,
      settings: cleanPresetSettings(outputType, preset.settings),
      inputTypes: coerceInputTypes(outputType, preset.inputTypes),
    });
  };

  const onToggleExtension = (ext: string, on: boolean): void => {
    const lower = ext.toLowerCase();
    const next = on
      ? [...new Set([...preset.inputTypes, lower])]
      : preset.inputTypes.filter((x) => x !== lower);
    patch({ inputTypes: next });
  };

  const onToggleCategory = (category: string, on: boolean): void => {
    // tri-state: true → add every compatible member; false/indeterminate → remove them all
    // (InputExtensionCategory.cs contract, docs/03 § 4.3).
    const members = isCategoryCompatibleWithOutputType(preset.outputType, category)
      ? CATEGORY_MEMBERS[category] ?? []
      : [];
    let next = [...preset.inputTypes];
    if (on) {
      for (const ext of members) {
        if (!next.includes(ext)) {
          next.push(ext);
        }
      }
    } else {
      next = next.filter((x) => !members.includes(x));
    }
    patch({ inputTypes: next });
  };

  // live sample + server-side template validation (docs/02 § 5.6 fixed sample input)
  useEffect(() => {
    let alive = true;
    const timer = setTimeout(() => {
      api
        .previewOutputPath('C:\\Music\\Artist\\Album\\Song.wav', preset.outputFileNameTemplate, preset.outputType)
        .then((v) => {
          if (alive) {
            setPreview(v);
          }
        })
        .catch((e: unknown) => {
          if (alive) {
            setPreview('');
            setBootError(errorMessage(e));
          }
        });
      api
        .validateTemplate(preset.outputFileNameTemplate, preset.outputType)
        .then((v) => alive && setTemplateError(v))
        .catch(() => alive && setTemplateError(''));
    }, 300);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [preset.outputFileNameTemplate, preset.outputType, setBootError]);

  const insertToken = (token: string): void => {
    patch({ outputFileNameTemplate: `${preset.outputFileNameTemplate}${token}` });
  };

  return (
    <div className="fc-preset-inspector grid gap-3 p-3 lg:p-4">
      <div className="fc-preset-identity grid min-w-0 gap-3 rounded-lg border border-fc-controlBorder bg-fc-window p-3">
        <label className="block min-w-0 text-xs font-semibold">
          {t('PresetName')}
          <input
            value={nameDraft}
            onChange={(e) => setNameDraft(e.target.value)}
            onBlur={commitRename}
            onKeyDown={(e) => e.key === 'Enter' && commitRename()}
            className={`fc-input mt-1 h-9 w-full min-w-0 rounded-md border px-2.5 text-sm font-normal ${
              nameError !== '' ? 'border-fc-error bg-fc-errorBg' : 'border-fc-controlBorder bg-fc-button'
            }`}
          />
          {nameError !== '' && <span className="mt-0.5 block text-xs text-fc-error">{nameError}</span>}
        </label>

        <label className="block min-w-0 text-xs font-semibold">
          {t('OutputFormat')}
          {/* 17 real output types incl. Avif — the fixed legacy ComboBox (docs/03 § 4.3). */}
          <select
            value={OUTPUT_SELECTOR_ORDER.includes(preset.outputType) ? preset.outputType : ''}
            onChange={(e) => onOutputTypeChange(e.target.value as OutputType)}
            className="fc-select mt-1 h-9 w-full min-w-0 rounded-md border border-fc-controlBorder bg-fc-button px-2.5 text-sm font-normal"
          >
            <option value="" disabled>
              {preset.outputType}
            </option>
            {OUTPUT_CATEGORY_HEADERS.map((group) => (
              <optgroup key={group.category} label={enumDisplayName('String', group.category)}>
                {group.types.map((ot) => (
                  <option key={ot} value={ot}>
                    {ot}
                  </option>
                ))}
              </optgroup>
            ))}
          </select>
        </label>
      </div>

      {preset.outputType !== 'None' && (
        <section className="fc-preset-encoding min-w-0 rounded-lg border border-fc-controlBorder p-3">
          <h2 className="mb-3 text-sm font-semibold">{t('EncodingSettings')}</h2>
          <OutputTypeMatrix preset={preset} onChange={patch} />
        </section>
      )}

      <section className="fc-preset-inputs min-w-0 rounded-lg border border-fc-controlBorder p-3">
        <h2 className="mb-3 text-sm font-semibold">{t('InputFormats')}</h2>
        <ExtensionMatrix
          outputType={preset.outputType}
          checkedExtensions={checkedSet}
          onToggle={onToggleExtension}
          onToggleCategory={onToggleCategory}
        />
      </section>

      <section className="fc-preset-output min-w-0 rounded-lg border border-fc-controlBorder p-3">
        <label className="block text-sm font-semibold">
          {t('FileNameTemplate')}
          <input
            value={preset.outputFileNameTemplate}
            onChange={(e) => patch({ outputFileNameTemplate: e.target.value })}
            title={t('OutputFilePathTemplateHelp')}
            className="fc-input mt-1 h-9 w-full min-w-0 rounded-md border border-fc-controlBorder bg-fc-button px-2.5 font-mono text-sm font-normal"
            dir="ltr"
          />
        </label>
        {templateError !== '' && <div className="mt-1 text-xs text-fc-error">{templateError}</div>}
        <div className="mt-2 flex flex-wrap gap-1">
          {TEMPLATE_TOKENS.map((tok) => (
            <button
              key={tok}
              type="button"
              onClick={() => insertToken(tok)}
              className="rounded border border-fc-controlBorder bg-fc-mainLighter px-1.5 py-0.5 font-mono text-[11px] text-blue-700 hover:bg-fc-buttonHover dark:text-blue-300"
              title={tok}
              dir="ltr"
            >
              {tok}
            </button>
          ))}
        </div>
        <div className="mt-3 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs text-fc-secondary">
          <span>{t('InputExample')}</span>
          <span className="break-all font-mono" dir="ltr">
            {t('OutputFileNameTemplateSample')}
          </span>
          <span>{t('OutputExample')}</span>
          <span className="break-all font-mono" dir="ltr">
            {preview}
          </span>
        </div>
        <label className="mt-4 block border-t border-fc-controlBorder pt-3 text-sm font-semibold">
          {t('ActionWhenConversionSucceedTitle')}
          <select
            title={t('ActionWhenConversionSucceedDescription')}
            value={preset.inputPostConversionAction}
            onChange={(e) => patch({ inputPostConversionAction: e.target.value as InputPostConversionAction })}
            className="fc-select mt-1 h-9 w-full min-w-0 rounded-md border border-fc-controlBorder bg-fc-button px-2.5 text-sm font-normal"
          >
            {POST_CONVERSION_ACTIONS.map((action) => (
              <option key={action} value={action}>
                {enumDisplayName('InputPostConversionAction', action)}
              </option>
            ))}
          </select>
        </label>
        <p className="mt-1 text-xs text-fc-secondary">{t('ActionWhenConversionSucceedDescription')}</p>
      </section>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Tab 2 — application (global settings, docs/03 § 4.3 Tab 2 + blueprint additions)
// ---------------------------------------------------------------------------

const DISPLAY_PRESET_ICONS_KEY = 'fc.displayPresetIcons';

function ApplicationTab(): JSX.Element {
  const settings = useSettingsStore((s) => s.settings);
  const lastError = useSettingsStore((s) => s.lastError);
  const setGlobal = useSettingsStore((s) => s.setGlobal);
  const setBootError = useUiStore((s) => s.setBootError);
  const [shellStatus, setShellStatus] = useState('');
  const [displayPresetIcons, setDisplayPresetIcons] = useState(() => {
    try {
      return window.localStorage.getItem(DISPLAY_PRESET_ICONS_KEY) === 'true';
    } catch {
      return false;
    }
  });

  if (settings === null) {
    if (lastError !== null) {
      return <div className="text-sm italic text-fc-secondary">…</div>;
    }
    // Structural load of the settings document: mirror the label+control stack of the loaded
    // form (text-sm labels h-3.5, selects/inputs h-9 in a max-w-2xl column).
    return (
      <SkeletonRegion labelKey="LoadingPresets" className="max-w-2xl space-y-4 text-sm">
        {['w-20', 'w-64', 'w-56', 'w-72', 'w-40'].map((width) => (
          <div key={width} className="space-y-1.5">
            <SkeletonLine className={`h-3.5 ${width}`} />
            <SkeletonBlock className="h-9 w-full max-w-md rounded-md" />
          </div>
        ))}
      </SkeletonRegion>
    );
  }

  const duration = settings.durationBetweenEndOfConversionsAndApplicationExit;

  return (
    <div className="max-w-2xl space-y-4 text-sm">
      <label className="block">
        {t('Language')}
        <select
          value={settings.applicationLanguageName === '' ? 'en' : settings.applicationLanguageName}
          onChange={(e) => {
            setGlobal({ applicationLanguageName: e.target.value });
            api.setLocale(e.target.value).catch((err: unknown) => setBootError(errorMessage(err)));
          }}
          className="fc-select mt-1 w-full rounded border border-fc-controlBorder bg-fc-button px-2 py-1"
        >
          {LOCALES.map((code) => (
            <option key={code} value={code}>
              {localeDisplayName(code)} ({code})
            </option>
          ))}
        </select>
      </label>

      <label className="block">
        {t('MaximumNumberOfSimultaneousConversions')}
        <input
          type="number"
          min={0}
          max={32}
          step={1}
          value={settings.maximumNumberOfSimultaneousConversions}
          onChange={(e) => {
            const v = Math.max(0, Math.min(32, Math.trunc(Number(e.target.value) || 0)));
            setGlobal({ maximumNumberOfSimultaneousConversions: v });
          }}
          className="fc-input mt-1 w-full rounded border border-fc-controlBorder bg-fc-button px-2 py-1"
        />
        <span className="text-xs text-fc-secondary">0 = auto → max(1, CPU/2) (ConversionService.cs:38-41)</span>
      </label>

      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={settings.exitApplicationWhenConversionsFinished}
          onChange={(e) => setGlobal({ exitApplicationWhenConversionsFinished: e.target.checked })}
        />
        {t('AutomaticallyExitWhenAllConversionsFinished')}
      </label>

      {settings.exitApplicationWhenConversionsFinished && (
        <label className="block">
          {t('ExitWaitingDuration')}
          <input
            type="range"
            min={0}
            max={10}
            step={0.1}
            value={duration}
            onChange={(e) => setGlobal({ durationBetweenEndOfConversionsAndApplicationExit: Number(e.target.value) })}
            className="fc-range w-full accent-fc-main"
          />
          {/* DoubleToTimeString parity: "{value:0.#} second(s)" (docs/03 § 4.2) */}
          <span className="text-xs text-fc-secondary">
            {duration % 1 === 0 ? duration : duration.toFixed(1)} second{duration >= 2 ? 's' : ''}
          </span>
        </label>
      )}

      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={settings.checkUpgradeAtStartup}
          onChange={(e) => setGlobal({ checkUpgradeAtStartup: e.target.checked })}
        />
        {t('AutomaticallyCheckForUpdates')}
      </label>

      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={settings.copyFilesInClipboardAfterConversion}
          onChange={(e) => setGlobal({ copyFilesInClipboardAfterConversion: e.target.checked })}
        />
        {t('CopyFilesInClipboardAfterConversion')}
      </label>

      {/* Grouping (internal/engine/grouping.go): one "GConverter - <OutputType> - <yyyy-MM-dd
          HH-mm>" folder per run, next to each source dir. Default ON; presets whose filename
          template already redirects the output are not wrapped. */}
      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={settings.groupOutputsIntoRunFolder}
          onChange={(e) => setGlobal({ groupOutputsIntoRunFolder: e.target.checked })}
        />
        {t('GroupOutputsIntoRunFolder')}
      </label>

      <label className="block">
        {t('HardwareAccelerationMode')}
        <select
          value={settings.hardwareAccelerationMode}
          onChange={(e) => setGlobal({ hardwareAccelerationMode: e.target.value as HardwareAccelMode })}
          className="fc-select mt-1 w-full rounded border border-fc-controlBorder bg-fc-button px-2 py-1"
        >
          {(['Off', 'CUDA', 'AMF'] as const).map((mode) => (
            <option key={mode} value={mode}>
              {enumDisplayName('HardwareAccelerationMode', mode)}
            </option>
          ))}
        </select>
      </label>

      <label className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={displayPresetIcons}
          onChange={(e) => {
            setDisplayPresetIcons(e.target.checked);
            try {
              window.localStorage.setItem(DISPLAY_PRESET_ICONS_KEY, String(e.target.checked));
            } catch {
              // session-only mirror — legacy DisplayPresetIcons is a registry value with no writer
              // (docs/03 § 1.3); no bound setter exists in docs/00 § 5.2 (see BUILDLOG_D).
            }
          }}
        />
        {t('DisplayPresetIcons')}
      </label>

      <fieldset className="rounded border border-fc-controlBorder p-3">
        <legend className="px-1 text-sm font-bold">{t('ContextMenu')}</legend>
        <div className="flex gap-2">
          <button
            type="button"
            onClick={() =>
              api
                .registerContextMenu()
                .then(() => setShellStatus('registered'))
                .catch((e: unknown) => setShellStatus(errorMessage(e)))
            }
            className="rounded border border-fc-controlBorder bg-fc-button px-3 py-1 hover:bg-fc-buttonHover"
          >
            {t('RegisterContextMenu')}
          </button>
          <button
            type="button"
            onClick={() =>
              api
                .unregisterContextMenu()
                .then(() => setShellStatus('unregistered'))
                .catch((e: unknown) => setShellStatus(errorMessage(e)))
            }
            className="rounded border border-fc-controlBorder bg-fc-button px-3 py-1 hover:bg-fc-buttonHover"
          >
            {t('UnregisterContextMenu')}
          </button>
        </div>
        <div className="mt-2 text-xs text-fc-secondary" role="status">
          {shellStatus === '' ? t('ContextMenuUnknown')
            : shellStatus === 'registered' ? t('ContextMenuRegistered')
              : shellStatus === 'unregistered' ? t('ContextMenuUnregistered')
                : shellStatus}
        </div>
      </fieldset>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Tab 3 — about (GetAppInfo + CheckForUpgrade, § 4.3 Tab 3 condensed)
// ---------------------------------------------------------------------------

function AboutTab(): JSX.Element {
  const [info, setInfo] = useState<AppInfoDTO | null>(null);
  const [upgrade, setUpgrade] = useState<UpgradeInfoDTO | null>(null);
  // Distinguishes "GetAppInfo still in flight" from "it failed / returned nothing" — the
  // skeleton only covers the flight; a settled failure falls back to the links/copyright block
  // (the error itself already surfaces through the boot-error banner).
  const [appInfoSettled, setAppInfoSettled] = useState(false);

  useEffect(() => {
    api
      .getAppInfo()
      .then(setInfo)
      .catch((e: unknown) => useUiStore.getState().setBootError(errorMessage(e)))
      .finally(() => setAppInfoSettled(true));
    api.checkForUpgrade().then(setUpgrade).catch(() => setUpgrade(null));
  }, []);

  return (
    <div className="max-w-2xl space-y-3 text-sm">
      {info === null ? (
        appInfoSettled ? null : (
          // Mirrors the loaded dl below: 9 label/value rows in the same grid
          // (grid-cols-[14rem_1fr] gap-x-4) — the ffmpeg/ghostscript/middleware rows included,
          // which is where the middleware discovery status surfaces. Neutral bars, no fake paths.
          <SkeletonRegion labelKey="LoadingAppInfo" className="grid grid-cols-[14rem_1fr] gap-x-4 gap-y-1.5">
            {Array.from({ length: 9 }, (_, index) => index).map((row) => (
              <Fragment key={row}>
                <SkeletonLine className="h-3.5 w-28" />
                <SkeletonLine className="h-3 w-full max-w-lg" />
              </Fragment>
            ))}
          </SkeletonRegion>
        )
      ) : (
        <dl className="grid grid-cols-[14rem_1fr] gap-x-4 gap-y-1">
          {(
            [
              ['version', info.version],
              ['go', info.goVersion],
              ['platform', info.platform],
              ['user settings', info.userSettingsPath],
              ['default settings', info.defaultSettingsPath],
              ['diagnostics', info.diagnosticsPath],
              ['ffmpeg', info.ffmpegPath],
              ['ghostscript', info.ghostscriptPath],
              ['middleware', info.middlewareSource],
            ] as const
          ).map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="font-semibold text-fc-secondary">{k}</dt>
              <dd className="break-all font-mono text-xs" dir="ltr">
                {v}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {upgrade !== null && upgrade.available && (
        <div className="rounded border border-fc-pending bg-fc-pendingBg p-2 text-fc-pending">
          {t('UpgradeAvailable')} → {upgrade.latest}
        </div>
      )}
      <div className="flex flex-wrap gap-2 pt-2">
        {(
          [
            ['GitHub', 'https://github.com/Tichau/FileConverter/?from=about', t('GitHubButtonDescription')],
            ['Issues', 'https://github.com/Tichau/FileConverter/issues?from=about', t('IssueButtonDescription')],
            ['Wiki', 'https://github.com/Tichau/FileConverter/wiki?from=about', t('DocumentationButtonDescription')],
            ['file-converter.io', 'https://file-converter.io?from=about', t('WebsiteButtonDescription')],
          ] as const
        ).map(([label, url, tip]) => (
          <a
            key={url}
            href={url}
            title={tip}
            onClick={(e) => {
              e.preventDefault();
              runtimeSurface.browserOpenURL(url);
            }}
            className="rounded border border-fc-tileBorder bg-fc-button px-3 py-1 text-xs hover:bg-fc-tileHover"
          >
            {label}
          </a>
        ))}
      </div>
      <p className="pt-2 text-xs text-fc-secondary">{t('CopyrightNotice')}</p>
    </div>
  );
}
