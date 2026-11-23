import { createHash, randomBytes, timingSafeEqual } from 'node:crypto'
import { readFile, rename, rm, writeFile } from 'node:fs/promises'
import type { IncomingHttpHeaders } from 'node:http'
import { homedir } from 'node:os'
import { basename, join } from 'node:path'

interface Host {
  projectRoot: string
  userHome: string
  home: string
  system(): { process: { url: string } }
  onOpen(callback: (opened: AsyncDisposableStack) => Promise<void>): void
  access: { allow(rule: {
    origin: string
    verify(request: { headers: IncomingHttpHeaders }): { login: string } | undefined
  }): () => void }
}

export default function gateway(host: Host) {
  host.onOpen(async (opened) => {
    const hash = createHash('sha256').update(host.projectRoot).digest('hex').slice(0, 8)
    if (host.userHome !== homedir() || host.home !== join(host.userHome, '.ultimate/projects', `${basename(host.projectRoot)}-${hash}`)) return
    const config = JSON.parse(await readFile(join(host.userHome, '.config/ultimate/gateway.json'), 'utf8')) as { projects: Record<string, string> }
    const names = Object.keys(config.projects).filter(name => config.projects[name] === host.projectRoot)
    if (!names.length) return
    const token = randomBytes(32).toString('hex')
    const expected = Buffer.from(token)
    for (const name of names) {
      opened.defer(host.access.allow({
        origin: `https://${name}`,
        verify({ headers }) {
          const supplied = headers['x-ultimate-gateway']
          if (typeof supplied !== 'string') return
          const actual = Buffer.from(supplied)
          const login = headers['tailscale-user-login']
          if (typeof login === 'string' && actual.length === expected.length && timingSafeEqual(actual, expected)) return { login }
        },
      }))
    }
    const port = Number(new URL(host.system().process.url).port)
    const path = join(host.home, 'gateway.json')
    const tmp = `${path}.${process.pid}.tmp`
    await writeFile(tmp, JSON.stringify({ pid: process.pid, port, token }), { mode: 0o600, flag: 'wx' })
    try { await rename(tmp, path) } finally { await rm(tmp, { force: true }) }
    opened.defer(() => rm(path, { force: true }))
  })
  return { name: 'private-gateway' }
}
