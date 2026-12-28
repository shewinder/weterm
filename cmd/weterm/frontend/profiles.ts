import type { AgentSSHProfile, Options } from './adapter'

export type Profile = Omit<Options, 'password'> & {
  id: string
  name: string
  group: string
  favorite: boolean
}
export type Preferences = { font: number; debug: boolean; rightClickMenu: boolean }
export type Library = { saved: Profile[]; recent: Profile[]; prefs: Preferences }
export const storageKey = 'weterm:workspace:v1'
export const defaults: Preferences = { font: 15, debug: false, rightClickMenu: false }

// Only explicitly named, non-secret fields can enter saved profiles or history.
export function profile(raw: Partial<Profile> = {}): Profile {
  const str = (s: unknown) => typeof s === 'string' ? s.trim() : ''
  const ssh = raw.protocol === 'ssh'
  const port = Number(raw.port)
  return {
    id: str(raw.id), name: str(raw.name), group: str(raw.group), favorite: raw.favorite === true,
    host: str(raw.host), protocol: ssh ? 'ssh' : 'telnet',
    port: Number.isInteger(port) && port > 0 && port <= 65535 ? port : ssh ? 22 : 23,
    encoding: raw.encoding === 'GBK' ? 'GBK' : 'UTF-8',
    enter: raw.enter && ['CR','LF','CRLF'].includes(raw.enter) ? raw.enter : ssh ? 'CR' : 'CRLF',
    backspace: raw.backspace === 'BS' ? 'BS' : 'DEL',
    username: str(raw.username), fingerprint: ssh ? str(raw.fingerprint) : '',
    keyPath: ssh ? str(raw.keyPath) : '', keyPassword: '',
  }
}

export function parseTarget(query: string): Profile | null {
  const match = /^(?:(ssh|telnet):\/\/)?(\[[a-f0-9:.]+\]|[\w.-]+)(?::(\d{1,5}))?$/i.exec(query.trim())
  if (!match || (match[3] && (+match[3] < 1 || +match[3] > 65535))) return null
  return profile({ protocol: match[1]?.toLowerCase(), host: match[2].replace(/[\[\]]/g, ''), port: Number(match[3]) })
}

export const endpoint = (p: Profile) => `${p.host.includes(':') ? `[${p.host}]` : p.host}:${p.port}`
export const label = (p: Profile) => p.name || p.host
export const sameLogin = (a: Profile, b: Profile) =>
  a.protocol === b.protocol && a.host === b.host && a.port === b.port && a.username === b.username

// Recent entries and disconnected tabs may outlive edits to a saved account.
export function currentProfile(p: Profile, saved: Profile[]) {
  return p.id && !saved.some(s => s.id === p.id && sameLogin(s,p)) ? {...p, id:''} : p
}
export const matches = (p: Profile, q: string) =>
  `${p.name} ${endpoint(p)} ${p.group} ${p.protocol}`.toLowerCase().includes(q.trim().toLowerCase())

export function savedSSHProfiles(saved: Profile[]): AgentSSHProfile[] {
  return saved.filter(p => p.protocol === 'ssh' && p.id && p.host && p.username)
    .map(({id, host, port, username, fingerprint, keyPath, backspace}) => ({id, host, port, username, fingerprint, keyPath, backspace}))
}

export function addRecent(recent: Profile[], source: Profile) {
  const next = profile({ ...source, favorite: false, fingerprint: '' })
  return [next, ...recent.filter(p => p.protocol !== next.protocol || endpoint(p) !== endpoint(next))].slice(0, 20)
}

export function serialize(lib: Library) {
  const { font, rightClickMenu } = lib.prefs
  return JSON.stringify({ saved: lib.saved.map(profile), prefs: { font, rightClickMenu },
    recent: lib.recent.slice(0, 20).map(p => profile({ ...p, fingerprint: '' })) })
}

export function loadLibrary(raw: string | null): Library {
  const data = JSON.parse(raw || '{}')
  const { font } = data.prefs ?? {}
  return {
    saved: (data.saved ?? []).map(profile).filter((p: Profile) => p.id && p.host),
    recent: (data.recent ?? []).slice(0, 20).map(profile).map((p: Profile) => profile({ ...p, fingerprint: '' })),
    prefs: { ...defaults, rightClickMenu: data.prefs?.rightClickMenu === true,
      font: Number.isInteger(font) && font >= 11 && font <= 24 ? font : defaults.font },
  }
}
