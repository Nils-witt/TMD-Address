import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

// Proxies the server's paths to the local Go server during `npm run dev`, so
// the UI gets live reload without rebuilding the Go binary. The list follows
// the routes the server registers (internal/delivery/http, tmd-kit's health
// and token routes); everything else, /ui/ included, is the dev server's.
const backendTarget = 'http://localhost:8080';
const proxiedPaths = ['/api', '/ui-config', '/docs', '/health', '/ready'];

// `ws` forwards WebSocket handshakes too (/api/collector-events).
const targetConfig = { target: backendTarget, changeOrigin: true, ws: true };

export default defineConfig({
  // The Go server serves the app under /ui/ (see internal/delivery/http/ui.go).
  base: '/ui/',
  plugins: [react()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    rolldownOptions: {
      output: {
        // Stable, named vendor chunks: they change only when the dependency
        // does, so a redeploy of the app code leaves them cached in browsers.
        codeSplitting: {
          groups: [
            {
              name: 'react-vendor',
              test: /node_modules[\\/](react|react-dom|react-router|react-router-dom|scheduler)[\\/]/,
            },
            {
              name: 'mui-vendor',
              test: /node_modules[\\/](@mui[\\/](material|system|utils|styled-engine|private-theming|types)|@emotion)[\\/]/,
            },
            { name: 'query-vendor', test: /node_modules[\\/]@tanstack[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    proxy: Object.fromEntries(proxiedPaths.map((path) => [path, targetConfig])),
  },
});
