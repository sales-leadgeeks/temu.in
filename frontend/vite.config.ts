import { fileURLToPath } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import type { Plugin } from 'vite';
import { defineConfig } from 'vitest/config';

/**
 * Files every page needs and the browser would find late: the texts, which the
 * app asks for once it runs, and the typeface, which the styles ask for. Most
 * visitors read Indonesian.
 */
const preload: Plugin = {
  name: 'preload',
  transformIndexHtml: {
    order: 'post',
    handler: (_, { bundle }) => {
      const files = Object.values(bundle ?? {});
      const texts = files.find((f) => f.type === 'chunk' && f.facadeModuleId?.endsWith('/locales/id.json'));
      const font = files.find((f) => f.type === 'asset' && f.names.includes('archivo.woff2'));
      return [
        ...(font ? [{ tag: 'link', attrs: { rel: 'preload', as: 'font', type: 'font/woff2', crossorigin: '', href: `/${font.fileName}` }, injectTo: 'head' as const }] : []),
        ...(texts ? [{ tag: 'link', attrs: { rel: 'modulepreload', href: `/${texts.fileName}` }, injectTo: 'head' as const }] : [])
      ];
    }
  }
};

export default defineConfig({
  plugins: [react(), tailwindcss(), preload],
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
