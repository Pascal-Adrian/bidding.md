/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import react, { reactCompilerPreset } from '@vitejs/plugin-react'
import babel from '@rolldown/plugin-babel'
import tailwindcss from '@tailwindcss/vite'
import { defineConfig } from 'vite'

// Go backend in dev (backend/internal/platform/config: HTTP_ADDR=":8080").
// docker-compose sets BACKEND_URL=http://backend:8080 for the web container.
const backend = process.env.BACKEND_URL ?? 'http://localhost:8080'

// https://vite.dev/config/
export default defineConfig({
  plugins: [
    react(),
    babel({ presets: [reactCompilerPreset()] }),
    tailwindcss(),
  ],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    proxy: {
      '/api': { target: backend, changeOrigin: true },
      // No changeOrigin: the backend accepts a socket only when Origin matches Host, so Host
      // must stay the page's (localhost:5173), not be rewritten to the backend's.
      '/ws': { target: backend, ws: true },
      '/media': { target: backend, changeOrigin: true }, // uploaded photos
    },
  },
  // Vitest reuses this file, so tests run through the same plugins as the app
  // (React Compiler, Tailwind) and resolve the same @/ alias.
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    setupFiles: ['./src/testing/setup-tests.ts'],
  },
})
