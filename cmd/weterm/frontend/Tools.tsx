import { WeTermBridge as agentBridge, type AgentAccess } from './adapter'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ArrowRight, FlaskConical, Search, X } from 'lucide-react'
import { endpoint, label, matches, parseTarget, type Preferences, type Profile } from './profiles'

export type Tool = 'mcp' | 'settings' | 'shortcuts' | 'search' | 'delete'
export const shortcuts = [
  ['搜索或快速连接', 'Ctrl+K'], ['新建连接', 'Ctrl+N'], ['显示或隐藏侧栏', 'Ctrl+B'],
  ['切换标签', 'Ctrl+Tab'], ['查找终端输出', 'Ctrl+F'], ['调整终端字号', 'Ctrl++ / Ctrl+−'], ['重置字号', 'Ctrl+0'],
]

export function Dialog({ title, close, children }: {title: string; close: () => void; children: ReactNode}) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    dialog.querySelector<HTMLInputElement>('input[type=search]')?.focus()
    return () => dialog.close()
  }, [])
  return <dialog ref={ref} aria-label={title} onCancel={close}>
    <h3>{title}<button aria-label="关闭对话框" onClick={close}><X/></button></h3>
    {children}
  </dialog>
}

export function Settings({ prefs, update }: {prefs: Preferences; update: (p: Preferences) => void}) {
  return <div className="settings">
    <label>终端字号<select aria-label="终端字号" value={prefs.font} onChange={e => update({...prefs,font:Number(e.target.value)})}>
      {Array.from({length:14},(_,i) => <option key={i} value={i+11}>{i+11} px</option>)}
    </select></label>
    <label>开发模式 · 显示 IPC 调试信息<input type="checkbox" checked={prefs.debug} onChange={e => update({...prefs,debug:e.target.checked})}/></label>
    <p>只影响本次运行。模拟终端可在顶部 MCP 面板中打开。</p>
  </div>
}

export function AgentPanel({ ready, peers, create, onReady }: { ready: boolean; peers: string[]; create: () => void; onReady: (ready:boolean) => void }) {
  const [access,setAccess] = useState<AgentAccess>()
  const [busy,setBusy] = useState(false)
  const [token,setToken] = useState('')
  const [error,setError] = useState('')
  useEffect(() => {
    let active = true
    void agentBridge.getAgentAccess().then(a => {
      if (active) { setAccess(a); onReady(a.ready) }
    }).catch(e => { if (active) setError(String(e)) })
    return () => { active = false }
  }, [onReady])
  const [confirmReset,setConfirmReset] = useState(false)
  async function switchMode(remote:boolean, reset = false) {
    setConfirmReset(false)
    setBusy(true); setError(''); setToken('')
    try {
      if (reset) await agentBridge.resetAgentToken()
      else await agentBridge.setRemoteAccess(remote)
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
      <label>远程接入<input type="checkbox" disabled={busy || !access} checked={!!access?.remote} onChange={e => void switchMode(e.target.checked)}/></label>
      {!ready && <button className="secondary" disabled={busy} onClick={() => void switchMode(false)}>重试本机监听</button>}
      {access?.urls.map(url => <input aria-label="MCP 地址" key={url} readOnly value={url} onClick={e => e.currentTarget.select()}/>)}
      {access?.remote && <>
        <small>所有 IPv4 网卡 · 明文 HTTP，仅限可信网络或 VPN</small>
        <button disabled={busy} className="secondary" onClick={async () => {
          if (token) { setToken(''); return }
          try { setToken(await agentBridge.getAgentToken()) } catch (e) { setError(String(e)) }
        }}>{token ? '隐藏令牌' : '显示 Bearer 令牌'}</button>
        {confirmReset ? <div>
          <button disabled={busy} className="secondary" onClick={() => setConfirmReset(false)}>取消</button>
          <button disabled={busy} className="danger" onClick={() => void switchMode(true,true)}>确认重置并停用旧令牌</button>
        </div> : <button disabled={busy} onClick={() => setConfirmReset(true)}>重置令牌</button>}
        {token && <input aria-label="Bearer 令牌" readOnly value={token} onClick={e => e.currentTarget.select()}/>}
      </>}
      {error && <div role="alert">{error}</div>}
    </div>
    <div className="peer-list">{peers.length ? peers.join('　·　') : '暂无已连接客户端'}</div>
    <p>Agent 可直接新建 SSH / Telnet 连接。已有标签需要你委托后才能接管。</p>
    <button className="secondary new-simulation" onClick={create}><FlaskConical/>本地模拟器</button>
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
