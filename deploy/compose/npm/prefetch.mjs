// Only the operator runs this build. Never execute code from the checkout.
import { createHash } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync, unlinkSync } from 'node:fs'

const lock = JSON.parse(readFileSync(new URL('./package-lock.json', import.meta.url)))
if (![2, 3].includes(lock.lockfileVersion) || !lock.packages?.['']) {
  throw Error('Expected an npm v2 or v3 lockfile')
}

const entries = new Map()
for (const [path, pkg] of Object.entries(lock.packages)) {
  if (!path) continue
  // Accept only literal public registry tarball paths. No credentials, query,
  // alternate ports, Git, local file dependencies or workspace links.
  const match = /^https:\/\/registry\.npmjs\.org\/(?:@[\w.-]+\/)?[\w.-]+\/-\/[\w.+-]+\.tgz$/.exec(pkg.resolved)
  if (!match || new URL(match[0]).href !== pkg.resolved ||
      !/^sha512-[A-Za-z0-9+/]{86}==$/.test(pkg.integrity)) {
    throw Error('Expected a public registry.npmjs.org tarball with SHA-512 integrity')
  }
  entries.set(pkg.integrity, pkg.resolved)
}

const archive = '/tmp/seed.tgz'
for (const [integrity, url] of entries) {
  const response = await fetch(url, {redirect: 'error', signal: AbortSignal.timeout(60000)})
  if (!response.ok) throw Error('Tarball fetch failed: ' + response.status)
  const bytes = await response.bytes()
  if ('sha512-' + createHash('sha512').update(bytes).digest('base64') !== integrity) {
    throw Error('Tarball integrity mismatch')
  }
  writeFileSync(archive, bytes)
  execFileSync('npm', ['cache', 'add', '--offline', '--ignore-scripts', archive])
  unlinkSync(archive)
}
