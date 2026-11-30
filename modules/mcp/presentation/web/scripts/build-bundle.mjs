// Builds the embedded MCP screens bundle into ../dist (bundle.json + assets/), which ../assets.go embeds.
// --check rebuilds into a temporary directory and fails when ../dist differs (CI: the committed bundle
// must be the one the sources build).
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdtempSync, readFileSync, readdirSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const web = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const dist = path.resolve(web, '../dist')
const check = process.argv.includes('--check')

function run(cmd, args) {
  const r = spawnSync(cmd, args, { cwd: web, stdio: 'inherit' })
  if (r.status !== 0) process.exit(r.status ?? 1)
}

// The bundle's utilities load after the application's stylesheet in the same cascade layer, so an
// unscoped `.hidden` would beat the layout's own utilities. They are nested under the element the
// screens mount in, together with the theme tokens they read, so nothing outside the screens changes.
const SCOPE = ':is(iota-mcp-app,iota-mcp-ref)'
function scopeUtilities(file) {
  const css = readFileSync(file, 'utf8')
  const open = '@layer utilities{'
  const start = css.indexOf(open)
  if (start < 0) throw new Error('no utilities layer in the bundle stylesheet')
  let depth = 1
  let i = start + open.length
  for (; i < css.length && depth > 0; i++) {
    if (css[i] === '{') depth++
    else if (css[i] === '}') depth--
  }
  const end = i - 1
  const body = css.slice(start + open.length, end)
  let scoped = css.slice(0, start) + open + SCOPE + '{' + body + '}' + css.slice(end)
  const root = '@layer theme{:root,:host{'
  if (!scoped.includes(root)) throw new Error('no theme layer in the bundle stylesheet')
  scoped = scoped.replace(root, '@layer theme{' + SCOPE + '{')
  if (/:root|:host/.test(scoped)) throw new Error('the bundle stylesheet still declares global selectors')
  writeFileSync(file, scoped)
}

function files(dir, base = dir) {
  return readdirSync(dir).flatMap((name) => {
    const p = path.join(dir, name)
    return statSync(p).isDirectory() ? files(p, base) : [path.relative(base, p)]
  }).sort()
}

const out = mkdtempSync(path.resolve(web, '../.dist-build-'))
process.on('exit', () => rmSync(out, { recursive: true, force: true }))

run(path.join(web, 'node_modules/.bin/tailwindcss'), ['--input', 'bundle/bundle.css', '--output', 'bundle/bundle.generated.css', '--minify'])
scopeUtilities(path.join(web, 'bundle/bundle.generated.css'))
run(path.join(web, 'node_modules/.bin/vite'), ['build', '--config', 'vite.bundle.config.ts', '--outDir', out, '--emptyOutDir'])

const manifest = JSON.parse(readFileSync(path.join(out, '.vite/manifest.json'), 'utf8'))
const entry = manifest['bundle/entry.ts']
if (!entry) throw new Error('bundle entry is missing from the Vite manifest')
rmSync(path.join(out, '.vite'), { recursive: true, force: true })

const hash = createHash('sha1')
for (const f of files(out)) hash.update(f).update(readFileSync(path.join(out, f)))
writeFileSync(path.join(out, 'bundle.json'), JSON.stringify({
  version: hash.digest('hex'),
  element: 'iota-mcp-app',
  entry: entry.file,
  styles: entry.css ?? [],
}, null, 2) + '\n')

if (check) {
  const now = files(out)
  const before = existsSync(dist) ? files(dist) : []
  const stale = JSON.stringify(now) !== JSON.stringify(before) ||
    now.some((f) => !readFileSync(path.join(out, f)).equals(readFileSync(path.join(dist, f))))
  if (stale) {
    console.error('modules/mcp/presentation/dist is stale: run `pnpm build:bundle` in modules/mcp/presentation/web and commit the result')
    process.exit(1)
  }
} else {
  const old = `${dist}.old`
  rmSync(old, { recursive: true, force: true })
  if (existsSync(dist)) renameSync(dist, old)
  renameSync(out, dist)
  rmSync(old, { recursive: true, force: true })
}
console.log(`mcp bundle: ${entry.file}`)
