// One ESLint config for the whole pnpm workspace (apps/* and packages/*).
// ESLint only lints files under its config's folder, so the config lives at web/.
import fs from 'node:fs'
import path from 'node:path'
import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import importPlugin from 'eslint-plugin-import'
import checkFile from 'eslint-plugin-check-file'
import tseslint from 'typescript-eslint'
import { defineConfig, globalIgnores } from 'eslint/config'

const root = import.meta.dirname
const autoSrc = path.join(root, 'apps/auto/src')

// Bulletproof React: a feature may import only from itself and from shared code.
// One zone per folder in src/features, so new features are covered automatically.
const features = fs
  .readdirSync(path.join(autoSrc, 'features'), { withFileTypes: true })
  .filter((entry) => entry.isDirectory())
  .map((entry) => entry.name)

const crossFeatureZones = features.map((feature) => ({
  target: `./features/${feature}`,
  from: './features',
  except: [`./${feature}`],
  message: 'Features must not import each other; compose them in src/app/routes.',
}))

// Shared code sits below features, features sit below app: shared → features → app.
const sharedFolders = ['./components', './config', './hooks', './lib', './types', './utils']

export default defineConfig([
  globalIgnores([
    '**/dist',
    '**/coverage',
    '**/playwright-report',
    '**/test-results',
    '**/blob-report',
  ]),

  // Base rules for every TypeScript file in the workspace.
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, tseslint.configs.recommended],
    languageOptions: {
      globals: globals.browser,
    },
  },

  // React code (apps and packages): Rules of React + React Compiler rules.
  {
    files: ['apps/*/src/**/*.{ts,tsx}', 'packages/*/src/**/*.{ts,tsx}'],
    extends: [reactHooks.configs.flat.recommended],
  },

  // Fast refresh only matters in the Vite app (packages/ui exports cva variant maps
  // next to components, as shadcn/ui does).
  {
    files: ['apps/*/src/**/*.tsx'],
    ignores: ['**/*.test.tsx', 'apps/*/src/testing/**'],
    extends: [reactRefresh.configs.vite],
  },

  // Config files and Playwright specs run in Node.
  {
    files: ['**/*.config.{js,ts}', 'apps/*/e2e/**/*.ts'],
    languageOptions: {
      globals: globals.node,
    },
  },

  // File and folder names: kebab-case, no index files (no barrel re-exports).
  {
    files: ['apps/*/src/**/*.{ts,tsx}', 'apps/*/e2e/**/*.ts', 'packages/*/src/**/*.{ts,tsx}'],
    plugins: { 'check-file': checkFile },
    rules: {
      'check-file/filename-naming-convention': [
        'error',
        { '**/*.{ts,tsx}': 'KEBAB_CASE' },
        // button.test.tsx, vite.config.ts: only the part before the first dot is checked.
        { ignoreMiddleExtensions: true },
      ],
      'check-file/folder-naming-convention': [
        'error',
        { 'apps/*/src/**/': 'KEBAB_CASE', 'packages/*/src/**/': 'KEBAB_CASE' },
      ],
      'check-file/no-index': 'error',
    },
  },

  // Import boundaries. The TypeScript resolver follows the @/ alias and the
  // workspace packages; without it, aliased imports would skip the check.
  {
    files: ['apps/*/src/**/*.{ts,tsx}', 'packages/*/src/**/*.{ts,tsx}'],
    plugins: { import: importPlugin },
    settings: {
      'import/resolver': {
        typescript: {
          project: [path.join(root, 'apps/*/tsconfig.app.json')],
        },
      },
    },
  },
  {
    files: ['apps/auto/src/**/*.{ts,tsx}'],
    rules: {
      'import/no-restricted-paths': [
        'error',
        {
          basePath: autoSrc,
          zones: [
            ...crossFeatureZones,
            {
              target: './features',
              from: './app',
              message: 'Features must not import from app/; app composes features.',
            },
            {
              target: sharedFolders,
              from: ['./features', './app'],
              message: 'Shared code must not import from features/ or app/.',
            },
          ],
        },
      ],
    },
  },
  {
    // packages/ui and packages/api are shared code: they never import from an app.
    files: ['packages/*/src/**/*.{ts,tsx}'],
    rules: {
      'import/no-restricted-paths': [
        'error',
        {
          basePath: root,
          zones: [
            {
              target: './packages',
              from: './apps',
              message: 'Packages are shared code and must not import from apps/.',
            },
          ],
        },
      ],
    },
  },
])
