import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'path';

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: path.resolve(__dirname, '../core/ui/dist'),
    emptyOutDir: true,
    sourcemap: false,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:18765',
        changeOrigin: true,
        ws: true,
      },
      '/healthz': {
        target: 'http://127.0.0.1:18765',
        changeOrigin: true,
      },
    },
  },
});
