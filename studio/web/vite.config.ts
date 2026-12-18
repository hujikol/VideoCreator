import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import stylex from '@stylexjs/unplugin/vite';

export default defineConfig(({ mode }) => ({
  plugins: [
    stylex({
      useCSSLayers: true,
      dev: mode === 'development',
      runtimeInjection: false,
    }),
    react(),
  ],
  build: {
    outDir: '../internal/server/static',
    emptyOutDir: true,
    sourcemap: false,
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8787',
      '/media': 'http://127.0.0.1:8787',
    },
  },
}));
