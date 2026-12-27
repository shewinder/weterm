import type { Options } from './adapter'

export type Profile = Omit<Options, 'password'> & {
  id: string
  name: string
  group: string
  favorite: boolean
}
export type Preferences = { font: number; keepHistory: boolean; debug: boolean }
export type Library = { saved: Profile[]; recent: Profile[]; prefs: Preferences }
export const storageKey = 'weterm:workspace:v1'
export const defaults: Preferences = { font: 15, keepHistory: false, debug: false }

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
    username: ssh ? str(raw.username) : '', fingerprint: ssh ? str(raw.fingerprint) : '',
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
export const matches = (p: Profile, q: string) =>
  `${p.name} ${endpoint(p)} ${p.group} ${p.protocol}`.toLowerCase().includes(q.trim().toLowerCase())

export function addRecent(recent: Profile[], source: Profile) {
  const next = profile({ ...source, id: '', favorite: false, username: '', fingerprint: '' })
  return [next, ...recent.filter(p => p.protocol !== next.protocol || endpoint(p) !== endpoint(next))].slice(0, 20)
}

export function serialize(lib: Library) {
  const { font, keepHistory } = lib.prefs
  return JSON.stringify({ saved: lib.saved.map(profile), prefs: { font, keepHistory },
    recent: keepHistory ? lib.recent.map(p => profile({ ...p, username: '', fingerprint: '' })) : [] })
}

export function loadLibrary(raw: string | null): Library {
  const data = JSON.parse(raw || '{}')
  const { font, keepHistory } = data.prefs ?? {}
  return {
    saved: (data.saved ?? []).map(profile).filter((p: Profile) => p.id && p.host),
    recent: keepHistory === true ? (data.recent ?? []).slice(0, 20).map(profile) : [],
    prefs: { ...defaults, keepHistory: keepHistory === true,
      font: Number.isInteger(font) && font >= 11 && font <= 24 ? font : defaults.font },
  }
}
