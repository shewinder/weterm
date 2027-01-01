import { WeTermBridge as agentBridge, type AgentAccess } from './adapter'
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ArrowRight, Check, Copy, Search, X } from 'lucide-react'
import { httpBases, httpHelp, needsAgentToken } from './httpHelp'
import { endpoint, label, matches, parseTarget, type Preferences, type Profile } from './profiles'

export type Tool = 'mcp' | 'settings' | 'presets' | 'shortcuts' | 'search' | 'delete'
export const shortcuts = [
  ['搜索或快速连接', 'Ctrl+Shift+K'], ['新建连接', 'Ctrl+Shift+N'], ['显示或隐藏侧栏', 'Ctrl+Shift+B'],
  ['复制当前标签', 'Ctrl+Shift+D'], ['切换标签', 'Ctrl+Tab'], ['查找终端输出', 'Ctrl+Shift+F'],
  ['复制选区 / 无选区时中断', 'Ctrl+C'], ['仅复制选区', 'Ctrl+Shift+C'],
  ['粘贴', 'Ctrl+V / Ctrl+Shift+V'], ['终端菜单', 'Shift+右键'],
  ['侧栏连接 / 重命名', 'Enter / F2'], ['侧栏复制会话 / 删除', 'Ctrl+D / Delete'],
  ['调整终端字号', 'Ctrl++ / Ctrl+−'], ['重置字号', 'Ctrl+0'],
]

export function Dialog({ title, close, children }: {title: string; close: () => void; children: ReactNode}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    const input = dialog.querySelector<HTMLInputElement>('input[type=search], .session-edit input')
    input?.focus()
    input?.select()
    return () => dialog.close()
  }, [])
  return <dialog ref={ref} aria-label={title} onCancel={close}>
    <h3>{title}<button aria-label="关闭对话框" onClick={close}><X/></button></h3>
    {children}
  </dialog>
}

export function Settings({ prefs, update, manage }: {prefs: Preferences; update: (p: Preferences) => void; manage: () => void}) {
  const [logError, setLogError] = useState('')
  return <div className="settings">
    <button className="secondary" onClick={manage}>管理终端方案</button>
    <label>终端右键<select value={prefs.rightClickMenu ? 'menu' : 'quick'} onChange={e => update({...prefs,rightClickMenu:e.target.value === 'menu'})}>
      <option value="quick">有选区复制，否则粘贴</option><option value="menu">显示菜单</option>
    </select></label>
    <label>终端字号<select aria-label="终端字号" value={prefs.font} onChange={e => update({...prefs,font:Number(e.target.value)})}>
      {Array.from({length:14},(_,i) => <option key={i} value={i+11}>{i+11} px</option>)}
    </select></label>
    <label>自动记录会话<input aria-label="自动记录会话" type="checkbox" checked={prefs.autoLog} onChange={e => update({...prefs,autoLog:e.target.checked})}/></label>
    <button className="secondary" onClick={() => { setLogError(''); void agentBridge.openSessionLogDirectory().catch(e => setLogError(String(e))) }}>打开日志目录</button>
    <button className="secondary" onClick={() => { setLogError(''); void agentBridge.openScriptDir().catch(e => setLogError(String(e))) }}>打开 JS 脚本目录</button>
    {logError && <div role="alert">{logError}</div>}
    <label>开发模式 · 显示 IPC 调试信息<input type="checkbox" checked={prefs.debug} onChange={e => update({...prefs,debug:e.target.checked})}/></label>
  </div>
}

function HTTPHelp({access,disabled}: {access:AgentAccess; disabled:boolean}) {
  const bases = httpBases(access)
  const [base,setBase] = useState(bases[0])
  const needsToken = needsAgentToken(base)
  const [copying,setCopying] = useState(false)
  const [copied,setCopied] = useState<'plain' | 'token'>()
  const [error,setError] = useState('')
  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(undefined), 2000)
    return () => window.clearTimeout(timer)
  },[copied])
  async function copy(mode: 'plain' | 'token') {
    setCopying(true); setCopied(undefined); setError('')
    try {
      const guide = httpHelp(base,mode === 'token')
      if (mode === 'token') await agentBridge.copyAgentGuideWithToken(guide)
      else await agentBridge.copyTerminalText(guide)
      setCopied(mode)
    } catch { setError('复制失败，请检查服务状态后重试') }
    finally { setCopying(false) }
  }
  return <div className="http-help">
    <strong>HTTP API</strong>
    <div className="http-copy-actions" aria-live="polite">
      <button type="button" className="secondary copy-http-help" disabled={disabled || copying}
        onClick={() => copy('plain')} title="仅复制 HTTP API 地址和说明，不含令牌">
        {copied === 'plain' ? <><Check/>已复制</> : <><Copy/>复制给 AI</>}
      </button>
      {needsToken && <button type="button" className="secondary copy-with-token" disabled={disabled || copying}
        onClick={() => copy('token')} title="将真实 Bearer 令牌和说明一起复制，仅粘贴给可信工具">
        {copied === 'token' ? <><Check/>已复制（含令牌）</> : '复制（含令牌）'}
      </button>}
    </div>
    {bases.length > 1
      ? <select aria-label="HTTP API 地址" value={base} disabled={disabled || copying}
          onChange={e => { setBase(e.target.value); setCopied(undefined); setError('') }}>
          {bases.map(url => <option key={url} value={url}>{url}</option>)}
        </select>
      : <input aria-label="HTTP API 地址" readOnly value={base} onClick={e => e.currentTarget.select()}/>}
    {access.remote && <small>{needsToken ? '该地址需要令牌，仅将含令牌的说明粘贴给可信工具。' : '本机回环地址无需令牌。远程工具请选择网卡地址。'}</small>}
    {error && <div role="alert">{error}</div>}
  </div>
}

export function AgentPanel({ ready, peers, onReady }: { ready: boolean; peers: string[]; onReady: (ready:boolean) => void }) {
  const [access,setAccess] = useState<AgentAccess>()
  const [port,setPort] = useState('')
  const portNumber = Number(port)
  const validPort = /^\d+$/.test(port) && portNumber >= 1 && portNumber <= 65535
  const [busy,setBusy] = useState(false)
  const [token,setToken] = useState('')
  const [error,setError] = useState('')
  useEffect(() => {
    let active = true
    void agentBridge.getAgentAccess().then(a => {
      if (active) { setAccess(a); setPort(String(a.port)); onReady(a.ready) }
    }).catch(e => { if (active) setError(String(e)) })
    return () => { active = false }
  }, [onReady])
  const [confirmReset,setConfirmReset] = useState(false)
  async function apply(change: () => Promise<void>) {
    setConfirmReset(false)
    setBusy(true); setError(''); setToken('')
    try {
      await change()
    }
    catch (e) { setError(String(e)) }
    try {
      const state = await agentBridge.getAgentAccess()
      setAccess(state); onReady(state.ready)
    } catch (e) { setError(String(e)) }
    finally { setBusy(false) }
  }
  return <>
    <div className="agent-info"><i className={`led ${ready ? '' : 'offline'}`}/>{ready ? 'Streamable HTTP · SSH / Telnet' : 'MCP 服务不可用'}</div>
    <div className="agent-access">
      <form className="agent-port" onSubmit={e => {
        e.preventDefault()
        if (validPort && !busy) void apply(() => agentBridge.setAgentPort(portNumber))
      }}>
        <label htmlFor="mcp-port">监听端口</label>
        <input id="mcp-port" type="number" min="1" max="65535" required disabled={busy || !access}
          value={port} onChange={e => { setPort(e.target.value); setError('') }}/>
        <button className="secondary" disabled={busy || !validPort || (ready && portNumber === access?.port)}>
          {!ready && portNumber === access?.port ? '重试监听' : '应用端口'}
        </button>
      </form>
      {access && !validPort ? <small>请输入 1–65535 的整数</small> :
        <small>本机与远程共用端口。更改后请更新 Agent 地址并重新连接。</small>}
      <label>远程接入<input type="checkbox" disabled={busy || !access} checked={!!access?.remote} onChange={e => {
        const remote = e.target.checked
        void apply(() => agentBridge.setRemoteAccess(remote))
      }}/></label>
      {access?.urls.map(url => <input aria-label="MCP 地址" key={url} readOnly value={url} onClick={e => e.currentTarget.select()}/>)}
      {access?.ready && <HTTPHelp key={`${access.remote}:${access.port}:${access.urls.join()}`} access={access} disabled={busy}/>}
      {access?.ready && access.remote && <>
        <small>本机回环免认证，其他地址需令牌 · 仅限可信网络或 VPN（明文 HTTP）</small>
        <button disabled={busy} className="secondary" onClick={async () => {
          if (token) { setToken(''); return }
          try { setToken(await agentBridge.getAgentToken()) } catch (e) { setError(String(e)) }
        }}>{token ? '隐藏令牌' : '显示 Bearer 令牌'}</button>
        {confirmReset ? <div>
          <button disabled={busy} className="secondary" onClick={() => setConfirmReset(false)}>取消</button>
          <button disabled={busy} className="danger" onClick={() => void apply(() => agentBridge.resetAgentToken())}>确认重置并停用旧令牌</button>
        </div> : <button disabled={busy} onClick={() => setConfirmReset(true)}>重置令牌</button>}
        {token && <input aria-label="Bearer 令牌" readOnly value={token} onClick={e => e.currentTarget.select()}/>}
      </>}
      {(error || access?.error) && <div role="alert">{error || access?.error}</div>}
    </div>
    <div className="peer-list">{peers.length ? peers.join('　·　') : '暂无已连接客户端'}</div>
    <p>Agent 可直接新建 SSH / Telnet 连接。已有标签需要你委托后才能接管。</p>
  </>
}

type FinderProps = { items: Profile[]; pick: (p: Profile) => void; quick: (p: Profile) => void }
export function Finder({ items, pick, quick }: FinderProps) {
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const target = parseTarget(query)
  const found = items.filter(p => matches(p,query)).slice(0,7)
  const rows = target ? [...found, target] : found
  function run(p: Profile) {
    if (p === target && p.protocol === 'telnet') quick(p)
    else pick(p)
  }
  return <div className="finder">
    <div className="filter"><Search/><input type="search" aria-label="搜索或快速连接" placeholder="搜索已保存会话，或输入主机:端口" spellCheck={false}
      value={query} onChange={e => { setIndex(0); setQuery(e.target.value) }} onKeyDown={e => {
        if (e.nativeEvent.isComposing || !rows.length) return
        if (e.key === 'Enter') { e.preventDefault(); run(rows[index] ?? rows[0]) }
        if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
          e.preventDefault(); setIndex((index + (e.key === 'ArrowUp' ? -1 : 1) + rows.length) % rows.length)
        }
      }}/></div>
    {rows.map((p,i) => <button key={i} data-highlight={index === i} onClick={() => run(p)}>
      <span>{p === target ? p.protocol === 'telnet' ? '直接连接（明文）' : '填写 SSH 认证' : label(p)}</span>
      <small>{p.protocol.toUpperCase()} · {endpoint(p)}</small><ArrowRight/>
    </button>)}
    {!rows.length && <p>{query ? '没有匹配项。请检查地址和端口。' : '可输入 IP、主机名或 ssh://主机:端口。Telnet 为明文连接。'}</p>}
  </div>
}
