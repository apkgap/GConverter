// Settings draft store — the editable SettingsDTO mirror (docs/00 § 5.2 SaveSettings/GetSettings,
// docs/03 § 4.3 tree rules). Draft edits live locally (Save persists everything, mirroring the
// legacy Save button); discrete CRUD commands run through their bound methods and re-sync from the
// server; `settings:changed` events re-seed the draft (docs/00 § 5.3 — Go re-emits on save/revert,
// and the port fixes the legacy VM-singleton staleness by always rebuilding the draft).

import { create } from 'zustand';
import type { ExtensionCategoryDTO, OutputType, PresetDTO, SettingsDTO } from '../types/domain';
import { api, errorMessage } from '../lib/wails';
import { fullNameParts, joinFullName, uniqueSiblingName } from '../lib/validation';
import { defaultSettingsFor } from '../lib/domainMath';

export type SettingsTab = 'presets' | 'application' | 'about';

export interface TreeSelection {
  kind: 'folder' | 'preset';
  path: string;
}

interface SettingsState {
  settings: SettingsDTO | null;
  baseline: SettingsDTO | null;
  loading: boolean;
  lastError: string | null;
  activeTab: SettingsTab;
  selection: TreeSelection | null;
  expandedFolders: Record<string, boolean>;
  matrixCache: Partial<Record<OutputType, ExtensionCategoryDTO[]>>;

  load: () => Promise<void>;
  refreshPresets: () => Promise<void>;
  setActiveTab: (tab: SettingsTab) => void;
  select: (selection: TreeSelection | null) => void;
  toggleFolder: (path: string) => void;

  setGlobal: (patch: Partial<Omit<SettingsDTO, 'presets' | 'serializationVersion'>>) => void;
  updatePreset: (preset: PresetDTO) => void;
  applyPresets: (presets: PresetDTO[]) => void;
  movePreset: (fullName: string, newParent: string, insertIndex: number) => void;
  commitSave: () => Promise<boolean>;
  revert: () => Promise<void>;

  addFolder: (parentPath: string, baseName: string) => Promise<string | null>;
  addPreset: (parentPath: string, insertAfter: string | null) => Promise<string | null>;
  duplicatePreset: (fullName: string) => Promise<string | null>;
  deletePreset: (fullName: string) => Promise<void>;
  renamePreset: (oldFullName: string, newFullName: string) => Promise<void>;
  importPresets: (path: string) => Promise<number>;
  exportPresets: (path: string, fullNames: string[]) => Promise<number>;

  setMatrix: (outputType: OutputType, matrix: ExtensionCategoryDTO[]) => void;
  applyExternal: (dto: SettingsDTO) => void;
}

function clone<T>(value: T): T {
  return structuredClone(value);
}

/** All folders visible in the tree (derived from hierarchical FullNames, file order preserved). */
export function collectFolders(presets: readonly PresetDTO[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const p of presets) {
    const parts = p.fullName.split('/');
    let acc = '';
    for (let i = 0; i < parts.length - 1; i++) {
      acc = acc === '' ? parts[i] : `${acc}/${parts[i]}`;
      if (!seen.has(acc)) {
        seen.add(acc);
        out.push(acc);
      }
    }
  }
  return out;
}

export function directChildPresets(presets: readonly PresetDTO[], parentPath: string): PresetDTO[] {
  return presets.filter((p) => fullNameParts(p.fullName).parent === parentPath);
}

export function directChildFolders(presets: readonly PresetDTO[], parentPath: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const p of presets) {
    for (let i = 0; i < p.parentFoldersNames.length; i++) {
      const path = p.parentFoldersNames.slice(0, i + 1).join('/');
      const parent = i === 0 ? '' : p.parentFoldersNames.slice(0, i).join('/');
      if (parent === parentPath && !seen.has(path)) {
        seen.add(path);
        out.push(path);
      }
    }
  }
  return out;
}

/** Re-derive shortName/parentFoldersNames from FullName after a tree edit (docs/00 § 2.5). */
export function resyncPreset(preset: PresetDTO): PresetDTO {
  const { parent, shortName } = fullNameParts(preset.fullName);
  return {
    ...preset,
    shortName,
    parentFoldersNames: parent === '' ? [] : parent.split('/'),
  };
}

/** Flat index just after `afterFullName` (end of list when nothing selected / not found). */
function indexAfter(presets: readonly PresetDTO[], afterFullName: string | null): number {
  if (afterFullName === null) {
    return presets.length;
  }
  const idx = presets.findIndex((p) => p.fullName === afterFullName);
  return idx < 0 ? presets.length : idx + 1;
}

export const useSettingsStore = create<SettingsState>((set, get) => ({
  settings: null,
  baseline: null,
  loading: false,
  lastError: null,
  activeTab: 'presets',
  selection: null,
  expandedFolders: {},
  matrixCache: {},

  load: async () => {
    set({ loading: true, lastError: null });
    try {
      const dto = await api.getSettings();
      const expanded: Record<string, boolean> = {};
      for (const folder of collectFolders(dto.presets)) {
        expanded[folder] = true;
      }
      set((s) => ({
        settings: dto,
        baseline: clone(dto),
        expandedFolders: { ...expanded, ...s.expandedFolders },
        loading: false,
      }));
    } catch (e) {
      set({ loading: false, lastError: errorMessage(e) });
    }
  },

  refreshPresets: async () => {
    try {
      const presets = await api.getPresets();
      const current = get().settings;
      if (current === null) {
        return;
      }
      const next: SettingsDTO = { ...current, presets };
      set({ settings: next, baseline: clone(next) });
    } catch (e) {
      set({ lastError: errorMessage(e) });
    }
  },

  setActiveTab: (activeTab) => set({ activeTab }),
  select: (selection) => set({ selection }),
  toggleFolder: (path) =>
    set((s) => ({ expandedFolders: { ...s.expandedFolders, [path]: !(s.expandedFolders[path] ?? false) } })),

  setGlobal: (patch) => {
    const current = get().settings;
    if (current === null) {
      return;
    }
    set({ settings: { ...current, ...patch } });
  },

  updatePreset: (preset) => {
    const current = get().settings;
    if (current === null) {
      return;
    }
    const synced = resyncPreset(preset);
    const idx = current.presets.findIndex((p) => p.fullName === preset.fullName);
    const presets = [...current.presets];
    if (idx >= 0) {
      presets[idx] = synced;
    } else {
      presets.push(synced);
    }
    set({ settings: { ...current, presets } });
  },

  // Bulk replace (drag-drop re-parent / folder rename in the tree — many presets move at once).
  applyPresets: (presets) => {
    const current = get().settings;
    if (current === null) {
      return;
    }
    set({ settings: { ...current, presets: presets.map(resyncPreset) } });
  },

  // Programmatic single move used by non-drag UI paths (e.g. future move buttons).
  movePreset: (fullName, newParent, insertIndex) => {
    const current = get().settings;
    if (current === null) {
      return;
    }
    const moving = current.presets.find((p) => p.fullName === fullName);
    if (moving === undefined) {
      return;
    }
    const { shortName } = fullNameParts(fullName);
    const target = joinFullName(newParent, shortName);
    let presets = current.presets.filter((p) => p.fullName !== fullName);
    const moved = resyncPreset({ ...moving, fullName: target });
    const siblings: string[] = [];
    for (const p of presets) {
      if (fullNameParts(p.fullName).parent === newParent) {
        siblings.push(p.fullName);
      }
    }
    const anchor = siblings[Math.min(insertIndex, siblings.length)];
    const flatIdx = anchor === undefined ? presets.length : presets.findIndex((p) => p.fullName === anchor);
    presets = [...presets.slice(0, flatIdx), moved, ...presets.slice(flatIdx)];
    set({ settings: { ...current, presets } });
  },

  commitSave: async () => {
    const current = get().settings;
    if (current === null) {
      return false;
    }
    try {
      await api.saveSettings({ ...current, serializationVersion: 4 });
      set({ baseline: clone(current), lastError: null });
      return true;
    } catch (e) {
      set({ lastError: errorMessage(e) });
      return false;
    }
  },

  revert: async () => {
    try {
      const dto = await api.revertSettings();
      set({ settings: dto, baseline: clone(dto), lastError: null });
    } catch (e) {
      set({ lastError: errorMessage(e) });
    }
  },

  addFolder: async (parentPath, baseName) => {
    try {
      // CreatePresetFolder returns the unique name ("New folder", "New folder (2)", … — docs/00 § 5.2)
      const created = await api.createPresetFolder(baseName, parentPath);
      await get().refreshPresets();
      set((s) => ({
        expandedFolders: { ...s.expandedFolders, [created]: true },
        selection: { kind: 'folder', path: created },
      }));
      return created;
    } catch (e) {
      set({ lastError: errorMessage(e) });
      return null;
    }
  },

  // AddPreset per docs/03 § 4.3 AddNewPreset(false): parent = selected folder (or root), inserted
  // AFTER the selected sibling, name "New preset" uniquified among siblings, OutputType.Mkv and
  // no input extensions seeded (ConversionPreset.cs:576 defaults).
  addPreset: async (parentPath, insertAfter) => {
    const current = get().settings;
    if (current === null) {
      return null;
    }
    try {
      const siblings = directChildPresets(current.presets, parentPath).map((p) => p.shortName);
      const shortName = uniqueSiblingName('New preset', siblings);
      const fullName = joinFullName(parentPath, shortName);
      const dto: PresetDTO = {
        fullName,
        outputType: 'Mkv',
        isDefaultSettings: false,
        inputTypes: [],
        inputPostConversionAction: 'None',
        settings: defaultSettingsFor('Mkv'),
        outputFileNameTemplate: '(p)(f)',
        parentFoldersNames: parentPath === '' ? [] : parentPath.split('/'),
        shortName,
      };
      await api.savePreset(dto);
      const insertAt = indexAfter(current.presets, insertAfter);
      const presets = [...current.presets];
      presets.splice(insertAt, 0, dto);
      set({ settings: { ...current, presets }, selection: { kind: 'preset', path: fullName } });
      return fullName;
    } catch (e) {
      set({ lastError: errorMessage(e) });
      return null;
    }
  },

  // Duplicate per docs/03 § 4.3: inherits folder path, output type, settings dict, template and
  // input types (copy-ctor parity); name uniquified "X (2)". isDefaultSettings drops — a copy is
  // a regular user preset.
  duplicatePreset: async (fullName) => {
    const current = get().settings;
    const source = current?.presets.find((p) => p.fullName === fullName);
    if (current === null || source === undefined) {
      return null;
    }
    try {
      const { parent } = fullNameParts(source.fullName);
      const siblings = directChildPresets(current.presets, parent).map((p) => p.shortName);
      const shortName = uniqueSiblingName(source.shortName, siblings);
      const copy: PresetDTO = resyncPreset({
        ...clone(source),
        fullName: joinFullName(parent, shortName),
        isDefaultSettings: false,
      });
      await api.savePreset(copy);
      const insertAt = indexAfter(current.presets, fullName);
      const presets = [...current.presets];
      presets.splice(insertAt, 0, copy);
      set({ settings: { ...current, presets }, selection: { kind: 'preset', path: copy.fullName } });
      return copy.fullName;
    } catch (e) {
      set({ lastError: errorMessage(e) });
      return null;
    }
  },

  // Delete per docs/03 § 4.3 — NO IsDefaultSettings protection (v2.2.0 parity, audit-corrected):
  // defaults can be deleted/renamed exactly like custom presets.
  deletePreset: async (fullName) => {
    try {
      await api.deletePreset(fullName);
      const current = get().settings;
      if (current !== null) {
        const presets = current.presets.filter(
          (p) => p.fullName !== fullName && !p.fullName.startsWith(`${fullName}/`),
        );
        set({ settings: { ...current, presets } });
      }
      const selection = get().selection;
      if (
        selection !== null &&
        (selection.path === fullName || selection.path.startsWith(`${fullName}/`))
      ) {
        set({ selection: null });
      }
    } catch (e) {
      set({ lastError: errorMessage(e) });
    }
  },

  renamePreset: async (oldFullName, newFullName) => {
    try {
      await api.renamePreset(oldFullName, newFullName);
      await get().refreshPresets();
      const selection = get().selection;
      if (selection !== null && selection.path === oldFullName) {
        set({ selection: { kind: 'preset', path: newFullName } });
      }
    } catch (e) {
      set({ lastError: errorMessage(e) });
      throw new Error(errorMessage(e));
    }
  },

  importPresets: async (path) => {
    try {
      const count = await api.importPresets(path);
      await get().refreshPresets();
      return count;
    } catch (e) {
      set({ lastError: errorMessage(e) });
      return 0;
    }
  },

  exportPresets: async (path, fullNames) => {
    try {
      return await api.exportPresets(path, fullNames);
    } catch (e) {
      set({ lastError: errorMessage(e) });
      return 0;
    }
  },

  setMatrix: (outputType, matrix) =>
    set((s) => ({ matrixCache: { ...s.matrixCache, [outputType]: matrix } })),

  // settings:changed (SaveSettings / RevertSettings / PostInstallInit): authoritative re-seed.
  applyExternal: (dto) => set({ settings: dto, baseline: clone(dto) }),
}));

export function isDirty(settings: SettingsDTO | null, baseline: SettingsDTO | null): boolean {
  if (settings === null) {
    return false;
  }
  if (baseline === null) {
    return true;
  }
  return JSON.stringify(settings) !== JSON.stringify(baseline);
}
