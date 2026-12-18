import React, { useEffect } from 'react';
import { Monitor, Moon, Sun } from 'lucide-react';

export type ColorSchemePref = 'light dark' | 'dark' | 'light';

export function readStoredColorScheme(): ColorSchemePref {
  try {
    const raw = localStorage.getItem('color-scheme');
    if (raw === 'dark' || raw === 'light' || raw === 'light dark') {
      return raw;
    }
  } catch {
    // ignore storage access issues
  }
  return 'light dark';
}

export function applyColorSchemeToDocument(pref: ColorSchemePref) {
  const meta = document.querySelector('meta[name="color-scheme"]');
  if (meta) {
    meta.setAttribute('content', pref);
  }
  const resolved =
    pref === 'light dark'
      ? window.matchMedia('(prefers-color-scheme: dark)').matches
        ? 'dark'
        : 'light'
      : pref;
  document.documentElement.dataset.theme = resolved;
}

export function prefToAstryxMode(pref: ColorSchemePref): 'system' | 'dark' | 'light' {
  if (pref === 'dark') return 'dark';
  if (pref === 'light') return 'light';
  return 'system';
}

export function ThemeToggle({
  value,
  onChange,
}: {
  value: ColorSchemePref;
  onChange: (next: ColorSchemePref) => void;
}) {
  useEffect(() => {
    applyColorSchemeToDocument(value);
  }, [value]);

  useEffect(() => {
    const onStorage = (ev: StorageEvent) => {
      if (ev.key === 'color-scheme') {
        const next = readStoredColorScheme();
        applyColorSchemeToDocument(next);
        onChange(next);
      }
    };
    const mql = window.matchMedia('(prefers-color-scheme: dark)');
    const onSystemChange = () => {
      if (value === 'light dark') {
        applyColorSchemeToDocument('light dark');
      }
    };
    window.addEventListener('storage', onStorage);
    mql.addEventListener('change', onSystemChange);
    return () => {
      window.removeEventListener('storage', onStorage);
      mql.removeEventListener('change', onSystemChange);
    };
  }, [onChange, value]);

  const selectPref = (next: ColorSchemePref) => {
    try {
      localStorage.setItem('color-scheme', next);
    } catch {
      // ignore storage quota errors
    }
    applyColorSchemeToDocument(next);
    onChange(next);
  };

  const options: { id: ColorSchemePref; label: string; icon: React.ReactNode }[] = [
    { id: 'dark', label: 'Grey Dark', icon: <Moon size={13} /> },
    { id: 'light', label: 'Bright', icon: <Sun size={13} /> },
    { id: 'light dark', label: 'System', icon: <Monitor size={13} /> },
  ];

  return (
    <div
      role="group"
      aria-label="Theme mode"
      style={{
        display: 'inline-flex',
        alignItems: 'center',
        backgroundColor: 'var(--surface-2)',
        border: '1px solid var(--border)',
        borderRadius: '6px',
        padding: '2px',
        gap: '2px',
      }}
    >
      {options.map((opt) => {
        const active = value === opt.id;
        return (
          <button
            key={opt.id}
            type="button"
            aria-pressed={active}
            onClick={() => selectPref(opt.id)}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: '5px',
              padding: '4px 9px',
              fontSize: '12px',
              fontWeight: active ? 600 : 500,
              borderRadius: '4px',
              border: 'none',
              cursor: 'pointer',
              backgroundColor: active ? 'var(--accent)' : 'transparent',
              color: active ? 'var(--accent-fg)' : 'var(--text-muted)',
            }}
          >
            {opt.icon}
            <span>{opt.label}</span>
          </button>
        );
      })}
    </div>
  );
}
