export type Theme = 'meridian' | 'jupiter';

export const THEME_STORAGE_KEY = 'hosting-native.theme.v1';
export const DEFAULT_THEME: Theme = 'meridian';

export function normalizeTheme(value: unknown): Theme {
  return value === 'jupiter' ? 'jupiter' : DEFAULT_THEME;
}

export function readTheme(): Theme {
  try {
    return typeof window === 'undefined' ? DEFAULT_THEME : normalizeTheme(window.localStorage.getItem(THEME_STORAGE_KEY));
  } catch {
    return DEFAULT_THEME;
  }
}

export function applyTheme(value: unknown): Theme {
  const theme = normalizeTheme(value);
  if (typeof document !== 'undefined') document.documentElement.dataset.theme = theme;
  return theme;
}

export function saveTheme(value: unknown): Theme {
  const theme = applyTheme(value);
  try {
    if (typeof window !== 'undefined') window.localStorage.setItem(THEME_STORAGE_KEY, theme);
  } catch {
    // The current selection still works when browser storage is unavailable.
  }
  return theme;
}

export function initializeTheme(): Theme {
  return applyTheme(readTheme());
}
