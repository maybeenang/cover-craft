import fs from 'node:fs';
import path from 'node:path';
import type { Plugin } from 'vite';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

function preserveDistGitkeep(): Plugin {
  return {
    name: 'preserve-dist-gitkeep',
    closeBundle() {
      const distDir = path.resolve(import.meta.dirname, 'dist');
      if (fs.existsSync(distDir)) {
        fs.writeFileSync(path.join(distDir, '.gitkeep'), '');
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), preserveDistGitkeep()],
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    css: false,
  },
});
