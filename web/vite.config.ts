import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// The build goes straight into the Go embed folder (internal/webui/ui/dist).
// For development, run the resident process (`tsumiki serve`) with
// TSUMIKI_DEV_ORIGINS=http://localhost:5173 and use `npm run dev`; the dev
// server proxies /ws and /api to it (set TSUMIKI_PORT if it is not 47300).
const daemon = `http://127.0.0.1:${process.env.TSUMIKI_PORT ?? '47300'}`;

export default defineConfig({
  plugins: [svelte()],
  base: '/',
  build: {
    outDir: '../internal/webui/ui/dist',
    emptyOutDir: true,
    target: 'es2022',
    chunkSizeWarningLimit: 2000,
  },
  server: {
    proxy: {
      '/ws': { target: daemon.replace('http', 'ws'), ws: true },
      '/api': { target: daemon },
    },
  },
  test: {
    environment: 'node',
    include: ['src/**/*.test.ts'],
  },
});
