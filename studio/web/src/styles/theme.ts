import { defineTheme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';

export const studioGreyTheme = defineTheme({
  name: 'studio-grey',
  extends: neutralTheme,
  tokens: {
    '--color-background-body': ['#f4f4f6', '#111113'],
    '--color-background-surface': ['#ffffff', '#19191c'],
    '--color-background-card': ['#ffffff', '#19191c'],
    '--color-background-muted': ['#ececef', '#222226'],
    '--color-border': ['#d4d4d8', '#323238'],
    '--color-border-emphasized': ['#a1a1aa', '#4a4a52'],
    '--color-text-primary': ['#141416', '#f4f4f5'],
    '--color-text-secondary': ['#52525b', '#b4b4bc'],
    '--color-accent': ['#18181b', '#f4f4f5'],
    '--color-on-accent': ['#ffffff', '#09090b'],
  },
});
