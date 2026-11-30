import path from 'node:path'
import { fileURLToPath } from 'node:url'
import solid from 'vite-plugin-solid'
import { defineConfig } from 'vitest/config'

const web = path.dirname(fileURLToPath(import.meta.url))
const repo = path.resolve(web, '../../../..')
const solidRoot = path.join(web, 'node_modules/solid-js')

export default defineConfig({
  plugins: [solid({ hot: false })],
  test: {
    include: ['src/**/*.test.{ts,tsx}'],
    environment: 'jsdom',
    server: { deps: { inline: [/solid-js/, /@solidjs/] } },
  },
  resolve: {
    conditions: ['browser', 'development'],
    alias: [
      { find: '@iota-uz/sdk/solid-ui', replacement: path.join(repo, 'web/solid-ui/src/index.ts') },
      { find: 'solid-js/web', replacement: path.join(solidRoot, 'web/dist/web.js') },
      { find: 'solid-js/store', replacement: path.join(solidRoot, 'store/dist/store.js') },
      { find: /^solid-js$/, replacement: path.join(solidRoot, 'dist/solid.js') },
    ],
  },
})
