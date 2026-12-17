import path from 'node:path';
import { defineConfig } from 'vite';
import solidPlugin from 'vite-plugin-solid';
import tailwindcss from '@tailwindcss/vite';
import { buildInfoDefines } from './scripts/build-info.mjs';

export default defineConfig({
  define: buildInfoDefines(),
  plugins: [tailwindcss(), solidPlugin()],
  resolve: {
    alias: {
      '~': path.resolve(__dirname, './src'),
    },
  },
  server: {
    host: '0.0.0.0',
    port: 3000,
    proxy: {
      '/api': 'http://localhost:8080',
      '/auth': 'http://localhost:8080',
      '/health': 'http://localhost:8080',
    },
  },
  build: {
    target: 'esnext',
    sourcemap: 'hidden',
  },
});
