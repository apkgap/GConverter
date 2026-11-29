// Preset tree (docs/03 § 4.3 Tab 1): folders + presets derived from hierarchical FullNames,
// expand/collapse, selection, and HTML5 drag-drop with the exact legacy drop-zone math:
//   folder expanded : upper half → Before, lower half → In
//   folder collapsed: thirds → Before | In | After
//   preset          : upper half → Before, lower half → After
// CheckDropTarget refuses dropping a folder into its own descendant (no self-nesting).
// MoveItem semantics: Before → target's index in target's parent, In → FIRST child of the folder,
// After → index+1. Folder drags re-parent by re-prefixing every descendant FullName (draft only —
// persisted by SaveSettings, mirroring the legacy "nothing applies until Save").

import { useMemo, useState } from 'react';
import { ChevronDown, ChevronRight, FileText, Folder, FolderOpen } from 'lucide-react';
import type { PresetDTO } from '../types/domain';
import { fullNameParts, joinFullName } from '../lib/validation';
import { useSettingsStore } from '../stores/settingsStore';
import { t } from '../i18n/translate';

export type DropZone = 'before' | 'in' | 'after';

interface VisibleNode {
  kind: 'folder' | 'preset';
  path: string; // folder path or preset FullName
  depth: number;
  parentPath: string;
  preset?: PresetDTO;
}

interface DragSource {
  kind: 'folder' | 'preset';
  path: string;
}

function ancestorPaths(nodePath: string): string[] {
  const out: string[] = [];
  let acc = '';
  const segments = nodePath.split('/');
  for (let i = 0; i < segments.length - 1; i++) {
    acc = acc === '' ? segments[i] : `${acc}/${segments[i]}`;
    out.push(acc);
  }
  return out;
}

/** True when any folder ancestor of `path` is collapsed (ancestors never include the node itself). */
export function hiddenByCollapse(path: string, expanded: Record<string, boolean>): boolean {
  return ancestorPaths(path).some((a) => expanded[a] === false);
}

/** Flatten the hierarchical FullNames into renderable rows in document order. */
export function buildVisibleNodes(
  presets: readonly PresetDTO[],
  expanded: Record<string, boolean>,
): VisibleNode[] {
  const out: VisibleNode[] = [];
  const emittedFolders = new Set<string>();
  const emittedPresets = new Set<string>();

  for (const p of presets) {
    for (const folderPath of ancestorPaths(p.fullName)) {
      if (!emittedFolders.has(folderPath)) {
        emittedFolders.add(folderPath);
        out.push({
          kind: 'folder',
          path: folderPath,
          depth: folderPath.split('/').length - 1,
          parentPath: fullNameParts(folderPath).parent,
        });
      }
    }
    if (!emittedPresets.has(p.fullName)) {
      emittedPresets.add(p.fullName);
      out.push({
        kind: 'preset',
        path: p.fullName,
        depth: p.parentFoldersNames.length,
        parentPath: fullNameParts(p.fullName).parent,
        preset: p,
      });
    }
  }
  return out.filter((n) => !hiddenByCollapse(n.path, expanded));
}

/** Drop-zone math relative to the hovered item (legacy TryComputeDropTarget). */
export function computeDropTarget(
  kind: 'folder' | 'preset',
  nodeExpanded: boolean,
  relativeY: number,
  height: number,
): DropZone {
  const ratio = relativeY / height;
  if (kind === 'preset') {
    return ratio < 0.5 ? 'before' : 'after';
  }
  if (nodeExpanded) {
    return ratio < 0.5 ? 'before' : 'in';
  }
  if (ratio < 1 / 3) {
    return 'before';
  }
  if (ratio < 2 / 3) {
    return 'in';
  }
  return 'after';
}

/** CheckDropTarget: dragging a folder onto its own descendant is refused (§ 4.3). */
export function dropAllowed(source: DragSource, targetPath: string): boolean {
  if (source.kind !== 'folder') {
    return true;
  }
  return !(targetPath === source.path || targetPath.startsWith(`${source.path}/`));
}

function resync(preset: PresetDTO, fullName: string): PresetDTO {
  const { parent, shortName } = fullNameParts(fullName);
  return {
    ...preset,
    fullName,
    shortName,
    parentFoldersNames: parent === '' ? [] : parent.split('/'),
  };
}

/** Apply a preset move to the flat document (Before/After relative to anchor; In = first child). */
export function applyPresetMove(
  presets: readonly PresetDTO[],
  dragFullName: string,
  target: VisibleNode,
  zone: DropZone,
): PresetDTO[] {
  const dragged = presets.find((p) => p.fullName === dragFullName);
  if (dragged === undefined) {
    return [...presets];
  }
  const rest = presets.filter((p) => p.fullName !== dragFullName);
  const targetParent = target.kind === 'folder' ? target.path : fullNameParts(target.path).parent;
  const folderForInsert = zone === 'in' ? target.path : targetParent;
  const moved = resync(dragged, joinFullName(folderForInsert, dragged.shortName));
  const anchorIdx = rest.findIndex((p) => p.fullName === target.path);
  let insertAt: number;
  if (zone === 'before') {
    insertAt = anchorIdx < 0 ? rest.length : anchorIdx;
  } else if (zone === 'after') {
    insertAt = anchorIdx < 0 ? rest.length : anchorIdx + 1;
  } else {
    // In → FIRST child: flat position of the folder's first existing descendant (§ 4.3 MoveItem:
    // Children.Insert(0, node)); if the folder has no children yet, append at document end.
    const firstChild = rest.findIndex((p) => p.fullName.startsWith(`${target.path}/`));
    insertAt = firstChild < 0 ? rest.length : firstChild;
  }
  return [...rest.slice(0, insertAt), moved, ...rest.slice(insertAt)];
}

/** Folder move: re-prefix every descendant FullName (position follows content order). */
export function applyFolderMove(
  presets: readonly PresetDTO[],
  dragFolder: string,
  target: VisibleNode,
): PresetDTO[] {
  const targetParent = target.kind === 'folder' ? target.path : fullNameParts(target.path).parent;
  const newFolder = joinFullName(targetParent, fullNameParts(dragFolder).shortName);
  return presets.map((p) =>
    p.fullName === dragFolder || p.fullName.startsWith(`${dragFolder}/`)
      ? resync(p, newFolder + p.fullName.slice(dragFolder.length))
      : p,
  );
}

/** Folder rename: re-prefix the subtree (legacy folder-name TextBox). */
export function applyFolderRename(
  presets: readonly PresetDTO[],
  folderPath: string,
  newShortName: string,
): PresetDTO[] {
  const parent = fullNameParts(folderPath).parent;
  const newFolder = joinFullName(parent, newShortName);
  return presets.map((p) =>
    p.fullName === folderPath || p.fullName.startsWith(`${folderPath}/`)
      ? resync(p, newFolder + p.fullName.slice(folderPath.length))
      : p,
  );
}

export { ancestorPaths };

interface PresetTreeProps {
  presets: readonly PresetDTO[];
}

export function PresetTree({ presets }: PresetTreeProps): JSX.Element {
  const selection = useSettingsStore((s) => s.selection);
  const select = useSettingsStore((s) => s.select);
  const expanded = useSettingsStore((s) => s.expandedFolders);
  const toggleFolder = useSettingsStore((s) => s.toggleFolder);
  const applyPresets = useSettingsStore((s) => s.applyPresets);
  const [drag, setDrag] = useState<DragSource | null>(null);
  const [hover, setHover] = useState<{ path: string; zone: DropZone } | null>(null);

  const nodes = useMemo(() => buildVisibleNodes(presets, expanded), [presets, expanded]);

  const borderClass = (node: VisibleNode): string => {
    if (hover === null || hover.path !== node.path) {
      return 'border-transparent';
    }
    if (hover.zone === 'before') {
      return 'border-t-2 border-t-fc-main';
    }
    if (hover.zone === 'after') {
      return 'border-b-2 border-b-fc-main';
    }
    return 'border-2 border-fc-main';
  };

  const nodeDrop = (node: VisibleNode, e: React.DragEvent<HTMLDivElement>): void => {
    e.preventDefault();
    if (drag === null || !dropAllowed(drag, node.path)) {
      setDrag(null);
      setHover(null);
      return;
    }
    const rect = e.currentTarget.getBoundingClientRect();
    const zone =
      hover !== null && hover.path === node.path
        ? hover.zone
        : computeDropTarget(node.kind, !(expanded[node.path] ?? true), e.clientY - rect.top, rect.height);
    if (drag.kind === 'preset') {
      applyPresets(applyPresetMove(presets, drag.path, node, zone));
    } else {
      applyPresets(applyFolderMove(presets, drag.path, node));
    }
    setDrag(null);
    setHover(null);
  };

  return (
    <div className="fc-tree text-sm" role="tree" aria-label={t('ConversionPresets')}>
      {nodes.map((node) => {
        const isFolder = node.kind === 'folder';
        const isExpanded = !isFolder || (expanded[node.path] ?? true);
        const selected =
          selection !== null && selection.path === node.path && selection.kind === node.kind;
        return (
          <div
            key={`${node.kind}:${node.path}`}
            role="treeitem"
            aria-selected={selected}
            aria-expanded={isFolder ? isExpanded : undefined}
            draggable
            onDragStart={(e) => {
              setDrag({ kind: node.kind, path: node.path });
              e.dataTransfer.effectAllowed = 'move';
            }}
            onDragEnd={() => {
              setDrag(null);
              setHover(null);
            }}
            onDragOver={(e) => {
              if (drag === null || !dropAllowed(drag, node.path)) {
                return;
              }
              e.preventDefault();
              e.dataTransfer.dropEffect = 'move';
              const rect = e.currentTarget.getBoundingClientRect();
              setHover({
                path: node.path,
                zone: computeDropTarget(node.kind, isExpanded, e.clientY - rect.top, rect.height),
              });
            }}
            onDragLeave={() => setHover((h) => (h !== null && h.path === node.path ? null : h))}
            onDrop={(e) => nodeDrop(node, e)}
            onClick={() => select({ kind: node.kind, path: node.path })}
            className={`flex min-h-8 cursor-pointer select-none items-center gap-1.5 rounded-md border px-1.5 py-1 text-[13px] hover:bg-fc-tileHover ${borderClass(node)} ${
              selected ? 'bg-fc-mainLighter font-medium text-blue-800 hover:bg-fc-mainLighter dark:text-blue-200' : ''
            }`}
            style={{ paddingInlineStart: 6 + node.depth * 14 }}
            title={node.path}
          >
            {isFolder ? (
              <>
                <button
                  type="button"
                  className="text-fc-secondary"
                  aria-label={t(isExpanded ? 'CollapseFolder' : 'ExpandFolder')}
                  onClick={(e) => {
                    e.stopPropagation();
                    toggleFolder(node.path);
                  }}
                >
                  {isExpanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                </button>
                {isExpanded ? (
                  <FolderOpen size={16} className="shrink-0 text-fc-mainDark" />
                ) : (
                  <Folder size={16} className="shrink-0 text-fc-mainDark" />
                )}
                <span className="truncate font-semibold">{fullNameParts(node.path).shortName}</span>
              </>
            ) : (
              <>
                <span className="w-3.5 shrink-0" aria-hidden="true" />
                <FileText size={14} className="shrink-0 text-fc-secondary" />
                <span className="truncate">{node.preset?.shortName ?? node.path}</span>
                {node.preset?.isDefaultSettings === true && (
                  <span className="ml-auto shrink-0 rounded bg-fc-tileHover px-1.5 text-[10px] font-normal text-fc-secondary">{t('DefaultPresetTag')}</span>
                )}
              </>
            )}
          </div>
        );
      })}
      {nodes.length === 0 && (
        <div className="px-2 py-4 text-sm italic text-fc-secondary">{t('NoPresetSelected')}</div>
      )}
    </div>
  );
}
