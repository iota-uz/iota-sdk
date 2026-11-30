import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import solid from 'vite-plugin-solid'

const web = path.dirname(fileURLToPath(import.meta.url))
const repo = path.resolve(web, '../../../..')
const solidRoot = path.join(web, 'node_modules/solid-js')

// The MCP control-plane screens are a standalone bundle: they register the <iota-mcp-app> element and
// talk to the module's JSON/SSE endpoints directly, so they need no client host or generated RPC. The
// Go side (../assets.go) embeds ../dist and serves it under /assets/mcp/.
export default defineConfig({
  root: web,
  base: '/assets/mcp/',
  plugins: [solid()],
  resolve: {
    alias: [
      { find: '@iota-uz/sdk/solid-ui', replacement: path.join(repo, 'web/solid-ui/src/index.ts') },
      { find: 'solid-js/web', replacement: path.join(solidRoot, 'web/dist/web.js') },
      { find: 'solid-js/store', replacement: path.join(solidRoot, 'store/dist/store.js') },
      { find: /^solid-js$/, replacement: path.join(solidRoot, 'dist/solid.js') },
    ],
  },
  build: {
    manifest: true,
    sourcemap: false,
    target: 'es2022',
    rollupOptions: { input: { mcp: path.join(web, 'bundle/entry.ts') } },
  },
  logLevel: 'warn',
})
