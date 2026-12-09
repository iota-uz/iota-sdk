import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'
import solid from 'vite-plugin-solid'

const packageRoot = path.dirname(fileURLToPath(import.meta.url))
const repo = path.resolve(packageRoot, '../../../../..')
const solidRoot = path.join(packageRoot, 'node_modules/solid-js')

export default defineConfig({
  plugins: [solid()],
  test: {
    include: ['*.test.ts', '*.test.tsx'],
    environment: 'jsdom',
    server: { deps: { inline: [/solid-js/, /@solidjs\/testing-library/] } },
  },
  resolve: {
    conditions: ['development', 'browser'],
    alias: [
      { find: '@iota-uz/sdk/solid-ui', replacement: path.join(repo, 'web/solid-ui/src/index.ts') },
      { find: '@iota-uz/sdk/solid', replacement: path.join(repo, 'web/client-host/src/solid-index.ts') },
      { find: 'solid-js/web', replacement: path.join(solidRoot, 'web/dist/web.js') },
      { find: 'solid-js/store', replacement: path.join(solidRoot, 'store/dist/store.js') },
      { find: /^solid-js$/, replacement: path.join(solidRoot, 'dist/solid.js') },
    ],
  },
})
