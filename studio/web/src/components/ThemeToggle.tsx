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
    { id: 'dark', label: 'Dark', icon: <Moon size={12} /> },
    { id: 'light', label: 'Light', icon: <Sun size={12} /> },
    { id: 'light dark', label: 'Auto', icon: <Monitor size={12} /> },
  ];

  return (
    <div
      role="group"
      aria-label="Theme mode"
      className="inline-flex items-center gap-0.5 rounded-lg border border-border bg-surface-2 p-0.5"
    >
      {options.map((opt) => {
        const active = value === opt.id;
        return (
          <button
            key={opt.id}
            type="button"
            aria-pressed={active}
            title={opt.label}
            onClick={() => selectPref(opt.id)}
            className={`inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-1 text-[11.5px] font-semibold transition-colors ${
              active
                ? 'bg-accent text-accent-fg'
                : 'text-ink-muted hover:text-ink'
            }`}
          >
            {opt.icon}
            <span className="hidden sm:inline">{opt.label}</span>
          </button>
        );
      })}
    </div>
  );
}
