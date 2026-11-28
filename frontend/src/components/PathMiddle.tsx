// Middle-ellipsis path display. CSS-only approach: the directory part is rendered with an
// RTL-ellipsized span (ellipsis eats the LEFT edge → the tail of the folder chain survives), the
// file name is rendered normally with its own ellipsis fallback. Matches the blueprint row anatomy
// (docs/03 § 4.2) where paths must not push the layout when the window narrows.

interface PathMiddleProps {
  path: string;
  className?: string;
}

function splitPath(path: string): { dir: string; file: string } {
  const idx = Math.max(path.lastIndexOf('\\'), path.lastIndexOf('/'));
  if (idx < 0) {
    return { dir: '', file: path };
  }
  return { dir: path.slice(0, idx + 1), file: path.slice(idx + 1) };
}

export function PathMiddle({ path, className }: PathMiddleProps): JSX.Element {
  const { dir, file } = splitPath(path);
  return (
    <span className={className ?? 'block min-w-0'} title={path} dir="ltr">
      {dir !== '' && (
        <span className="fc-middle-ellipsis text-fc-secondary">{dir}</span>
      )}
      <span className="whitespace-nowrap">{file}</span>
    </span>
  );
}
