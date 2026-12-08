import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';

// The dashboard talks to the API on the same origin. In development Vite
// proxies /v1 and the health probes to the Go server, so no CORS is needed and
// the production build (served from the same origin as the API) behaves the
// same way. KURA_API_URL overrides the dev target when the API is not on 8080.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', 'KURA_');
  const target = env.KURA_API_URL || 'http://localhost:8080';

  return {
    plugins: [react()],
    server: {
      port: 5173,
      proxy: {
        '/v1': { target, changeOrigin: true },
        '/healthz': { target, changeOrigin: true },
        '/readyz': { target, changeOrigin: true },
      },
    },
    build: {
      outDir: 'dist',
      sourcemap: true,
    },
  };
});
