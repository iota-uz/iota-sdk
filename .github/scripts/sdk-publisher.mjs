import { createHash } from 'node:crypto'
import { RetryableRegistryError } from './npm-release-registry.mjs'

export class PublicationVerificationError extends Error {
  constructor(code, version, expectedIntegrity, actualIntegrity, cause) {
    super(`${code}: npm ${version}; expected integrity ${expectedIntegrity}; observed ${actualIntegrity ?? 'not visible'}`, { cause })
    this.name = 'PublicationVerificationError'
    this.code = code
    this.version = version
  }
}

// npm has taken 4-6 minutes to expose a fresh version with provenance. The
// pauses grow from 5 to 30 s, so a fast registry is noticed early, and add up
// to at least 10 minutes.
export const VISIBILITY_WAIT_MS = 10 * 60_000
export const VISIBILITY_PAUSES_MS = []
for (let pause = 5_000, waited = 0; waited < VISIBILITY_WAIT_MS; pause = Math.min(pause + 1_000, 30_000)) {
  VISIBILITY_PAUSES_MS.push(pause)
  waited += pause
}

export async function publishSDK({ sha, version, manifest, bytes, api, registry, publish, verifyGo, pause, pauses = VISIBILITY_PAUSES_MS }) {
  if (!/^[a-f0-9]{40}$/.test(sha ?? '') || !/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version ?? '')) {
    throw new Error('Invalid release identity')
  }
  if (manifest.sdkCommit !== sha || manifest.sdkReleaseVersion !== version || manifest.packageVersion !== version || manifest.package !== '@iota-uz/sdk' || !/^[\w.-]+\.tgz$/.test(manifest.file)) {
    throw new Error('Verified artifact does not match the release candidate')
  }
  if (createHash('sha256').update(bytes).digest('hex') !== manifest.sha256) throw new Error('Artifact checksum mismatch')
  const integrity = `sha512-${createHash('sha512').update(bytes).digest('base64')}`
  const tag = `v${version}`
  // Nested Go modules are released by a path-prefixed tag on the same commit.
  for (const name of [tag, `mcpgateway/${tag}`]) {
    const existingTag = await api('GET', `git/ref/tags/${name}`, undefined, true)
    if (existingTag) {
      if (existingTag.object.type !== 'commit' || existingTag.object.sha !== sha) throw new Error('Tag is already bound to another commit')
    } else {
      await api('POST', 'git/refs', { ref: `refs/tags/${name}`, sha })
    }
  }
  let published = await registry(version)
  const checkConflict = metadata => {
    const actualIntegrity = metadata?.dist?.integrity
    if (actualIntegrity && actualIntegrity !== integrity) {
      throw new PublicationVerificationError('npm_integrity_mismatch', version, integrity, actualIntegrity)
    }
    const predicate = metadata?.dist?.attestations?.provenance?.predicateType
    if (predicate && predicate !== 'https://slsa.dev/provenance/v1') {
      throw new PublicationVerificationError('npm_provenance_mismatch', version, integrity, actualIntegrity)
    }
  }
  checkConflict(published)
  if (!published) await publish(manifest.file)
  let registryFailure
  for (let attempt = 0; attempt <= pauses.length; attempt++) {
    try {
      published = await registry(version)
      registryFailure = undefined
    } catch (error) {
      if (!(error instanceof RetryableRegistryError)) throw error
      registryFailure = error
      if (attempt < pauses.length) await pause(pauses[attempt])
      continue
    }
    const actualIntegrity = published?.dist?.integrity
    checkConflict(published)
    const predicate = published?.dist?.attestations?.provenance?.predicateType
    if (actualIntegrity && predicate) break
    if (attempt < pauses.length) await pause(pauses[attempt])
  }
  if (registryFailure) throw new PublicationVerificationError('npm_registry_timeout', version, integrity, published?.dist?.integrity, registryFailure)
  if (published?.dist?.integrity !== integrity || published?.dist?.attestations?.provenance?.predicateType !== 'https://slsa.dev/provenance/v1') {
    throw new PublicationVerificationError(published?.dist?.integrity ? 'npm_provenance_timeout' : 'npm_visibility_timeout', version, integrity, published?.dist?.integrity)
  }
  await verifyGo(version)
  return tag
}
