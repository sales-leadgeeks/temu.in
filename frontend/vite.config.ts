import { fileURLToPath } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import type { Plugin } from 'vite';
import { defineConfig } from 'vitest/config';

/**
 * The texts are a file of their own, which the browser would only find after
 * running the app. Most visitors read Indonesian. The typeface is not here: on a
 * slow line it would hold up the script by 0.2 s, and until it arrives the lines
 * are set in Arial with the measures of Archivo.
 */
const preloadTexts: Plugin = {
  name: 'preload-texts',
  transformIndexHtml: {
    order: 'post',
    handler: (_, { bundle }) => {
      const texts = Object.values(bundle ?? {}).find((f) => f.type === 'chunk' && f.facadeModuleId?.endsWith('/locales/id.json'));
      return texts ? [{ tag: 'link', attrs: { rel: 'modulepreload', href: `/${texts.fileName}` }, injectTo: 'head' }] : [];
    }
  }
};

export default defineConfig({
  plugins: [react(), tailwindcss(), preloadTexts],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    port: 5173,
    host: true,
    proxy: { '/api': { target: process.env.VITE_API_PROXY ?? 'http://localhost:8080' } }
  },
  // Small files would otherwise be written into the CSS as data: addresses, which
  // the Content-Security-Policy does not allow.
  build: { assetsInlineLimit: 0 },
  test: {
    globals: true,
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    testTimeout: 40_000
  }
});
