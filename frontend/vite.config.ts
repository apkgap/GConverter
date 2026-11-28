import { defineConfig, type Plugin, type ViteDevServer } from 'vite';
import react from '@vitejs/plugin-react';
import { existsSync, mkdirSync, readdirSync, copyFileSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

// Worker D configuration changes (logged in BUILDLOG_D.md):
//  • base:'./' — required for the Wails v2 asset server and go:embed (relative asset URLs).
//  • localesFromAssets() — implements docs/00 § 1 "src/i18n … imported from assets/i18n via Vite":
//    Worker C owns ../assets/i18n/*.json (27 locale catalogs). The plugin serves them at
//    /locales/<code>.json in `vite dev` and copies them into dist/locales/ at build time, so
//    src/i18n/translate.ts can fetch them with zero Go-bound dependency. Missing folder or files
//    simply yield an empty /locales/ and the EN static catalog fallback — the build never breaks.

const I18N_SRC = resolve(__dirname, '..', 'assets', 'i18n');

function localesFromAssets(): Plugin {
  return {
    name: 'fc-locales-from-assets',
    configureServer(server: ViteDevServer) {
      server.middlewares.use((req, res, next) => {
        const match = /^\/locales\/([A-Za-z-]+)\.json$/.exec(req.url ?? '');
        const file = match === null ? null : join(I18N_SRC, `${match[1]}.json`);
        if (file !== null && file !== undefined && existsSync(file)) {
          res.setHeader('Content-Type', 'application/json; charset=utf-8');
          res.end(readFileSync(file));
          return;
        }
        next();
      });
    },
    closeBundle() {
      if (!existsSync(I18N_SRC)) {
        return;
      }
      const outDir = resolve(__dirname, 'dist', 'locales');
      mkdirSync(outDir, { recursive: true });
      for (const entry of readdirSync(I18N_SRC)) {
        if (entry.endsWith('.json')) {
          copyFileSync(join(I18N_SRC, entry), join(outDir, entry));
        }
      }
    },
  };
}

export default defineConfig({
  base: './',
  plugins: [react(), localesFromAssets()],
  server: {
    port: 5173,
    strictPort: true,
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
});
