import type { Options, QuickCommand } from './adapter'

export type TerminalSettings = Required<Pick<Options, 'encoding' | 'enter' | 'backspace' | 'terminalType' | 'userPrompts' | 'passwordPrompts'>>
export type Profile = Omit<Options, 'password'> & TerminalSettings & {
  id: string
  name: string
  group: string
  favorite: boolean
  desktopOnly?: boolean
}
export type TerminalPreset = TerminalSettings & {
  id: string
  name: string
  protocol: 'any' | 'ssh' | 'telnet'
}
export type Preferences = { autoLog: boolean; hideCommands: boolean; font: number; debug: boolean; rightClickMenu: boolean }
export type Library = { commands: QuickCommand[]; saved: Profile[]; recent: Profile[]; groups: string[]; collapsed: string[]; terminalProfiles: TerminalPreset[]; prefs: Preferences }
export const storageKey = 'weterm:workspace:v1'
export const defaults: Preferences = { autoLog:true, hideCommands: false, font: 15, debug: false, rightClickMenu: false }

export const defaultTerminalPreset = (): TerminalPreset => terminalPreset({
  id: 'default', name: '默认', protocol: 'any', encoding: 'UTF-8', enter: 'CRLF',
  backspace: 'DEL', terminalType: 'vt100',
})

function prompts(items: unknown): string[] {
  if (!Array.isArray(items)) return []
  return [...new Set(items.filter((s): s is string => typeof s === 'string').map(s => s.trim()).filter(Boolean))]
}

// Return only terminal behaviour. Applying a template must never replace account fields.
export function terminalSettings(protocol: string, raw: Partial<TerminalSettings> = {}): TerminalSettings {
  return {
    encoding: raw.encoding === 'GBK' ? 'GBK' : 'UTF-8',
    enter: raw.enter && ['CR','LF','CRLF'].includes(raw.enter) ? raw.enter : protocol === 'ssh' ? 'CR' : 'CRLF',
    backspace: raw.backspace === 'BS' ? 'BS' : 'DEL',
    terminalType: protocol !== 'telnet' && (raw.terminalType === 'xterm' || raw.terminalType === 'vt220') ? raw.terminalType : 'vt100',
    userPrompts: protocol === 'ssh' ? [] : prompts(raw.userPrompts),
    passwordPrompts: protocol === 'ssh' ? [] : prompts(raw.passwordPrompts),
  }
}

export function promptError(settings: TerminalSettings) {
  const {userPrompts, passwordPrompts} = settings
  if (userPrompts.length > 12 || passwordPrompts.length > 12) return '每种登录提示最多 12 条'
  const encoder = new TextEncoder()
  if ([...userPrompts, ...passwordPrompts].some(s => encoder.encode(s).length > 80 || /\p{Cc}/u.test(s)))
    return '每条登录提示最多 80 字节，不能包含控制字符'
  if (userPrompts.some(u => passwordPrompts.some(p => u.toLowerCase() === p.toLowerCase())))
    return '用户名和密码提示不能相同'
  return ''
}

// Only explicitly named, non-secret fields can enter saved profiles or history.
export function profile(raw: Partial<Profile> = {}): Profile {
  const str = (s: unknown) => typeof s === 'string' ? s.trim() : ''
  const ssh = raw.protocol === 'ssh'
  const port = Number(raw.port)
  return {
    id: str(raw.id), name: str(raw.name), group: str(raw.group) === '未分组' ? '' : str(raw.group), favorite: raw.favorite === true,
    desktopOnly: raw.desktopOnly === true || undefined,
    host: str(raw.host), protocol: ssh ? 'ssh' : 'telnet',
    port: Number.isInteger(port) && port > 0 && port <= 65535 ? port : ssh ? 22 : 23,
    ...terminalSettings(ssh ? 'ssh' : 'telnet', raw),
    username: str(raw.username), fingerprint: ssh ? str(raw.fingerprint) : '',
    keyPath: ssh ? str(raw.keyPath) : '', keyPassword: '',
  }
}

export function terminalPreset(raw: Partial<TerminalPreset>): TerminalPreset {
  const protocol = raw.protocol === 'ssh' || raw.protocol === 'telnet' ? raw.protocol : 'any'
  return {
    id: typeof raw.id === 'string' ? raw.id : '', name: typeof raw.name === 'string' ? raw.name.trim() : '',
    protocol, ...terminalSettings(protocol, raw),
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
// Only reuse a credential slot for the same account. A fresh connection
// must not silently update an Agent-visible saved login.
export function rememberedLogin(item: Profile, saved: Profile[]): Profile {
  const current = currentProfile(item, saved)
  if (current.id) return profile(current)
  const previous = saved.find(p => p.desktopOnly && sameLogin(p, item))
  return profile({...item, id:previous?.id || crypto.randomUUID(), desktopOnly:true})
}

export const matches = (p: Profile, q: string) =>
  `${p.name} ${endpoint(p)} ${p.group} ${p.protocol}`.toLowerCase().includes(q.trim().toLowerCase())

export function putProfile(lib: Library, raw: Profile): Library {
  const p = profile(raw)
  const saved = lib.saved.some(s => s.id === p.id)
    ? lib.saved.map(s => s.id === p.id ? p : s) : [p,...lib.saved]
  const groups = p.group && !lib.groups.includes(p.group) ? [...lib.groups,p.group] : lib.groups
  const recent = lib.recent.map(r => r.id === p.id && sameLogin(r,p) ? {...r,name:p.name,group:p.group} : r)
  return {...lib, saved, groups, recent}
}

// Empty string denotes the virtual ungrouped section, never a stored folder.
export function changeGroup(lib: Library, from: string, to: string): Library {
  if (from === to) return lib
  if (from && !lib.groups.includes(from)) throw new Error('分组不存在')
  if (to && (to === '未分组' || lib.groups.includes(to))) throw new Error('分组名称已存在')
  if (!from) return {...lib,groups:[...lib.groups,to]}
  const rename = (p: Profile) => p.group === from ? {...p,group:to} : p
  return {...lib, groups:lib.groups.map(g => g === from ? to : g).filter(Boolean),
    collapsed:lib.collapsed.flatMap(g => g !== from ? [g] : to ? [to] : []),
    saved:lib.saved.map(rename), recent:lib.recent.map(rename)}
}

export function addRecent(recent: Profile[], source: Profile) {
  const next = profile({ ...source, favorite: false, fingerprint: '' })
  return [next, ...recent.filter(p => p.protocol !== next.protocol || endpoint(p) !== endpoint(next))].slice(0, 20)
}

export function serialize(lib: Library) {
  const { font, rightClickMenu, hideCommands, autoLog } = lib.prefs
  return JSON.stringify({ version:2, groups:lib.groups, collapsed:lib.collapsed,
    terminalProfiles: lib.terminalProfiles.map(terminalPreset),
    saved: lib.saved.map(profile), commands:lib.commands, prefs: { font, rightClickMenu, hideCommands, autoLog },
    recent: lib.recent.slice(0, 20).map(p => profile({ ...p, fingerprint: '' })) })
}

export function loadLibrary(raw: string | null): Library {
  const data = raw === null ? {saved:[],recent:[],terminalProfiles:[]} : JSON.parse(raw)
  if (!Array.isArray(data?.saved) || !Array.isArray(data.recent)) throw new Error('会话库格式错误')
  const saved: Profile[] = data.saved.map(profile)
  if (saved.some(p => !p.id || !p.host)) throw new Error('保存的会话缺少地址或标识')
  const groups: string[] = [...new Set<string>([...(data.groups ?? []), ...saved.map(p => p.group)].filter(Boolean))]
  const { font } = data.prefs ?? {}
  return {
    commands: data.commands ?? [],
    saved, groups, collapsed: (data.collapsed ?? []).filter((g:string) => !g || groups.includes(g)),
    terminalProfiles: (() => {
      const stored = Array.isArray(data.terminalProfiles) ? data.terminalProfiles.map(terminalPreset) : []
      return [stored.find((p: TerminalPreset) => p.id === 'default') ?? defaultTerminalPreset(),
        ...stored.filter((p: TerminalPreset) => p.id && p.id !== 'default' && p.name)]
    })(),
    recent: (data.recent ?? []).slice(0, 20).map(profile).map((p: Profile) => profile({ ...p, fingerprint: '' })),
    prefs: { ...defaults, autoLog:data.prefs?.autoLog !== false, hideCommands:data.prefs?.hideCommands === true, rightClickMenu: data.prefs?.rightClickMenu === true,
      font: Number.isInteger(font) && font >= 11 && font <= 24 ? font : defaults.font },
  }
}

export async function restoreWorkspace(
  stored: string, readLegacy: () => string|null, save: (raw:string) => Promise<void>, removeLegacy: () => void
) {
  if (stored) return loadLibrary(stored)
  const legacy = readLegacy()
  const lib = loadLibrary(legacy)
  if (legacy !== null) {
    await save(serialize(lib))
    removeLegacy()
  }
  return lib
}
