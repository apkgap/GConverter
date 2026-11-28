// Metronic 8/9 semantic status palette for conversion jobs and badges.

import type { ConversionState } from '../types/domain';

export interface StateColors {
  /** Foreground (text / progress bar fill / badge text). */
  fg: string;
  /** Soft badge tint background. */
  bg: string;
}

export const STATE_COLORS: Readonly<Record<ConversionState, StateColors>> = {
  Unknown: { fg: '#78829D', bg: '#F1F1F4' },
  Ready: { fg: '#4B5675', bg: '#F1F1F4' },
  InProgress: { fg: '#1B84FF', bg: '#E9F3FF' },
  Done: { fg: '#17C653', bg: '#DFFFEA' },
  Failed: { fg: '#F8285A', bg: '#FFEEF3' },
};

export const PALETTE = {
  mainLighter: '#E9F3FF',
  mainLight: '#60A5FA',
  main: '#1B84FF',
  mainDark: '#056EE9',
  mainDarker: '#071437',
  light: '#78829D',
  accent: '#F8285A',
  background: '#FFFFFF',
  window: '#F9F9F9',
  controlBorder: '#DBDFE9',
  button: '#FFFFFF',
  buttonHover: '#E9F3FF',
  tileHover: '#F1F1F4',
  tileBorder: '#F1F1F4',
  officeMissing: '#F8285A',
  rowHeader: '#071437',
  secondaryText: '#78829D',
} as const;
