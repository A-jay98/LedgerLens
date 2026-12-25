import { useCallback, useSyncExternalStore } from 'react'

export type ThemePref = 'light' | 'dark' | 'system'
const KEY = 'll-theme'

export function readPref(): ThemePref {
  try {
    const v = localStorage.getItem(KEY)
    return v === 'light' || v === 'dark' ? v : 'system'
  } catch {
    return 'system'
  }
}

export function resolve(pref: ThemePref): 'light' | 'dark' {
  if (pref !== 'system') return pref
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function applyTheme(pref: ThemePref) {
  const theme = resolve(pref)
  document.documentElement.dataset.theme = theme
  // Browser chrome follows the chosen theme, not just the OS scheme.
  const color = theme === 'dark' ? '#121413' : '#e8f2ed'
  for (const m of document.querySelectorAll('meta[name="theme-color"]')) {
    m.setAttribute('content', color)
    m.removeAttribute('media')
  }
}

const listeners = new Set<() => void>()
const emit = () => {
  for (const l of listeners) l()
}

export function setPref(pref: ThemePref) {
  try {
    if (pref === 'system') localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, pref)
  } catch {
    // storage unavailable: still apply for this page view
  }
  applyTheme(pref)
  emit()
}

/** Apply the stored preference and follow OS changes while on "system". */
export function initTheme() {
  applyTheme(readPref())
  window
    .matchMedia('(prefers-color-scheme: dark)')
    .addEventListener('change', () => applyTheme(readPref()))
}

export function useTheme() {
  const pref = useSyncExternalStore(
    (cb) => {
      listeners.add(cb)
      return () => listeners.delete(cb)
    },
    readPref,
    () => 'system' as ThemePref,
  )
  return { pref, setPref: useCallback(setPref, []) }
}
