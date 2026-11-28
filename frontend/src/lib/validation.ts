// Settings-UI validation strings that are NOT in Resources.resx (docs/03 § 5.2 final paragraph:
// "hardcoded — must be carried verbatim"). Preset-name rules from ViewModels/PresetNode.cs:72-108,
// verbatim grammar of the legacy sentences included.

export function presetNameError(
  name: string,
  siblingShortNames: readonly string[],
): string {
  if (name.trim().length === 0) {
    return "The preset name can't be empty.";
  }
  if (name.includes(';')) {
    return "The preset name can't contains the character ';'.";
  }
  if (name.includes('/')) {
    return "The preset name can't contains the character '/'.";
  }
  if (siblingShortNames.includes(name)) {
    return 'The preset name is already used.';
  }
  return '';
}

/**
 * Legacy uniquifier (`SettingsViewModel.cs:559-566` / `:510-517`): base, base (2), base (3)…
 * compared against the sibling short names.
 */
export function uniqueSiblingName(base: string, taken: readonly string[]): string {
  if (!taken.includes(base)) {
    return base;
  }
  let n = 2;
  while (taken.includes(`${base} (${n})`)) {
    n += 1;
  }
  return `${base} (${n})`;
}

/** Split a hierarchical preset FullName (docs/00 § 2.5: last segment is the ShortName). */
export function fullNameParts(fullName: string): { parent: string; shortName: string } {
  const idx = fullName.lastIndexOf('/');
  if (idx < 0) {
    return { parent: '', shortName: fullName };
  }
  return { parent: fullName.slice(0, idx), shortName: fullName.slice(idx + 1) };
}

export function joinFullName(parent: string, shortName: string): string {
  return parent === '' ? shortName : `${parent}/${shortName}`;
}
