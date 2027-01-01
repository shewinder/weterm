import { lazy, Suspense, useCallback, useEffect, useRef, useState, type MouseEvent } from 'react'
import { createRoot } from 'react-dom/client'
import type { Terminal } from '@xterm/xterm'
import {
  Bot, CircleAlert, Copy, CopyPlus, FileText, FolderSync, History, House, Keyboard, LoaderCircle, Monitor,
  PanelLeft, Plus, Zap, Search, Settings2, Star, TerminalSquare, X,
} from 'lucide-react'
import '@xterm/xterm/css/xterm.css'
import './style.css'
import { events, WeTermBridge as bridge, type Tab } from './adapter'
import { FtpPanel } from './FtpPanel'
import { QuickBar } from './QuickBar'
import { ScriptOutput } from './ScriptOutput'
import { Connect } from './Connect'
import { Sidebar, TabLabel, copyTabMeta, type Side, type TabMeta } from './Sidebar'
import { AgentPanel, Dialog, Finder, Settings, shortcuts, type Tool } from './Tools'
import { TerminalPresets } from './TerminalPresets'
import { addRecent, changeGroup, currentProfile, defaults, endpoint, label, loadLibrary, profile, putProfile, rememberedLogin, restoreWorkspace, serialize, storageKey, type Library, type Profile, type TerminalPreset } from './profiles'

const TerminalPane = lazy(() => import('./TerminalPane'))
const rail = [ ['sessions','会话管理',Monitor], ['favorites','我的收藏',Star], ['history','最近连接',History] ] as const
const titles = { settings:'工作区设置', presets:'终端方案', shortcuts:'键盘快捷键', mcp:'MCP / HTTP API', search:'搜索或快速连接', delete:'删除已保存的会话' }

function App() {
  const [peers, setPeers] = useState<string[]>([])
  const [target, setTarget] = useState('')
  const [meta, setMeta] = useState<Record<string, TabMeta>>({})
  const [tabs, setTabs] = useState<Tab[]>([])
  const [selected, setActive] = useState('')
  const [mcpReady, setMcpReady] = useState(false)
  const [ftpOpen, setFtpOpen] = useState(false)
  const [ftpRunning, setFtpRunning] = useState(false)
  const [panel, setPanel] = useState<Side>('sessions')
  const [collapsed, setCollapsed] = useState(false)
  const [tool, setTool] = useState<Tool>()
  const [deleting, setDeleting] = useState<Profile>()
  const [library, setLibrary] = useState<Library>(() => loadLibrary(null))
  const latest = useRef(library)
  const [formKey, setFormKey] = useState(0)
  const [draft, setDraft] = useState(() => profile())
  const [unread, setUnread] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(true)
  const [connecting, setConnecting] = useState(false)
  const [quickRuns, setQuickRuns] = useState<Set<string>>(() => new Set())
  function setQuickRunning(id:string, running:boolean) {
    setQuickRuns(old => {
      const next = new Set(old)
      if (running) next.add(id)
      else next.delete(id)
      return next
    })
  }
  const [duplicating, setDuplicating] = useState(false)
  const [tabMenu, setTabMenu] = useState<{id:string; x:number; y:number} | null>(null)
  const [error, setError] = useState('')
  const [ready, setReady] = useState(false)
  const writable = useRef(false)
  const workspaceWrites = useRef(Promise.resolve())
  const terminals = useRef(new Map<string, Terminal>()).current
  const activeTab = useRef<HTMLButtonElement>(null)
  const generation = useRef(0)
  const ids = tabs.map(tab => tab.id)
  const active = selected === 'home' ? '' : ids.includes(selected) ? selected : ids[0] ?? ''
  const current = tabs.find(t => t.id === active)
  const peer = peers.includes(target) ? target : ''
  const { saved, recent, prefs, terminalProfiles } = library

  const refresh = useCallback(async () => {
    const request = ++generation.current
    const [next, clients] = await Promise.all([bridge.tabs(), bridge.peers()])
    if (generation.current !== request) return
    setTabs(next)
    setPeers(clients)
    setTarget(old => clients.includes(old) ? old : '')
    const live = new Set(next.map(tab => tab.id))
    setMeta(old => {
      const updated: Record<string, TabMeta> = {}
      for (const {id,host,protocol,port,encoding,enter,backspace,terminalType} of next) {
        if (old[id]) updated[id] = old[id]
        if (host && !updated[id]?.profile) updated[id] = {...updated[id], profile:profile({host,protocol,port,encoding,enter,backspace,terminalType})}
      }
      return updated
    })
    setUnread(old => new Set([...old].filter(id => live.has(id))))
  }, [])

  useEffect(() => {
    const off = events.tabsChanged.on(() => { void refresh().catch(e => setError(String(e))) })
    async function init() {
      const test = await bridge.testWindow()
      if (test) writable.current = true
      else {
        try {
          latest.current = await restoreWorkspace(await bridge.loadWorkspace(),
            () => localStorage.getItem(storageKey), bridge.saveWorkspace, () => localStorage.removeItem(storageKey))
          setLibrary(latest.current)
          writable.current = true
        } catch (e) { setError(`无法加载或迁移会话库，已保留原数据：${String(e)}`) }
      }
      await refresh()
      setMcpReady(await bridge.mcpReady())
      const ftpError = await bridge.ftpStartupError()
      if (ftpError) setError(previous => previous ? `${previous}；${ftpError}` : ftpError)
      setBusy(false)
      setReady(true)
      if (await bridge.smokeMode()) {
        const { runSmoke } = await import('./smoke')
        await runSmoke(terminals)
        await bridge.report('PASS')
      }
    }
    void init().catch(e => { setError(String(e)); void bridge.report(String(e)) })
    return off
  }, [refresh, terminals])

  useEffect(() => {
    activeTab.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    setTarget('')
    setUnread(old => {
      if (!old.has(active)) return old
      const next = new Set(old); next.delete(active); return next
    })
  }, [active])

  const markUnread = useCallback((id: string) => {
    setUnread(old => old.has(id) ? old : new Set(old).add(id))
  }, [])
  const markOffline = useCallback((id: string, offline: TabMeta['offline']) => {
    setMeta(old => ({...old, [id]: {...old[id], offline}}))
  }, [])

  // Apply each edit to the last successful write, not a stale render snapshot.
  function store(edit: (lib:Library) => Library): Promise<boolean> {
    const write = workspaceWrites.current.then(async () => {
      if (!writable.current) throw new Error('会话库不可写，请检查本地文件')
      const previous = latest.current
      const next = edit(previous)
      await bridge.saveWorkspace(serialize(next))
      latest.current = next
      setLibrary(next)
      if (next.saved !== previous.saved) setDraft(old => {
        const item = old.id && next.saved.find(p => p.id === old.id)
        return item ? {...old, name:item.name,group:item.group} : old
      })
    })
    workspaceWrites.current = write.catch(() => {})
    return write.then(() => true, e => { setError(`无法保存会话库：${String(e)}`); return false })
  }
  async function saveForm(p: Profile) {
    if (!await store(lib => putProfile(lib,{...p,favorite:lib.saved.find(s => s.id === p.id)?.favorite ?? false}))) return false
    setDraft(p)
    return true
  }
  async function saveTerminalPreset(preset: TerminalPreset) {
    return store(lib => ({...lib, terminalProfiles: lib.terminalProfiles.some(p => p.id === preset.id)
      ? lib.terminalProfiles.map(p => p.id === preset.id ? preset : p) : [...lib.terminalProfiles, preset]}))
  }
  async function deleteSaved(p: Profile) {
    if (!await store(lib => ({...lib, saved:lib.saved.filter(s => s.id !== p.id),
      recent:lib.recent.map(r => r.id === p.id ? {...r,id:''} : r)}))) return
    if (draft.id === p.id) {
      setDraft(profile())
      setFormKey(k => k+1)
    }
    try { await bridge.deleteCredential(p.id) }
    catch (e) { setError(`会话已删除，但未能移除密码：${String(e)}`) }
  }
  function select(id: string) {
    setActive(id || 'home')
    if (id === active) terminals.get(id)?.focus()
  }
  function pick(p?: Profile) {
    if (connecting) return
    setFormKey(n => n+1); setDraft(currentProfile(profile(p), latest.current.saved)); setTool(undefined); select(''); setError('')
  }
  function togglePanel(side: Side) {
    if (ftpOpen && window.innerWidth <= 1080) {
      setFtpOpen(false)
      setCollapsed(false)
    } else setCollapsed(side === panel && !collapsed)
    setPanel(side)
  }
  async function connect(item: Profile, password: string, trustHostKey = false, remember = false) {
    if (connecting) return
    setConnecting(true); setError('')
    try {
      const {host,port,protocol,enter,backspace,encoding,username,fingerprint,keyPath,keyPassword,terminalType,userPrompts,passwordPrompts} = item
      const id = await bridge.connectManual({host,port,protocol,enter,backspace,encoding,username,fingerprint:trustHostKey ? '' : fingerprint,keyPath,keyPassword,password,terminalType,userPrompts,passwordPrompts,trustHostKey})
      // Only the desktop form opts in, after the transport has connected.
      // Keep the working tab even when the credential store is unavailable.
      let snapshot = profile(item)
      let created = false
      if (remember && password) {
        try {
          const account = rememberedLogin(snapshot, latest.current.saved)
          await bridge.saveCredential(account.id, password)
          snapshot = account
          created = !latest.current.saved.some(p => p.id === account.id)
        } catch {
          setError('已连接，但密码保存失败。')
        }
      }
      setMeta(old => ({...old, [id]:{profile:snapshot}}))
      await refresh(); select(id)
      const stored = await store(lib => {
        const next = created ? putProfile(lib,snapshot) : lib
        return {...next, recent:addRecent(next.recent,snapshot)}
      })
      if (!stored && created) {
        try { await bridge.deleteCredential(snapshot.id) }
        catch { setError('已连接，但保存会话和清理密码失败。') }
      }
    } catch (e) {
      setError(String(e))
      throw e
    } finally { setConnecting(false) }
  }
  async function quick(p: Profile) {
    if (connecting) return
    p = currentProfile(p, latest.current.saved)
    if (p.protocol === 'ssh' && !p.username) { pick(p); return }
    setTool(undefined)
    let password = ''
    if (p.id) {
      try { password = await bridge.loadCredential(p.id) }
      catch { pick(p); setError('无法读取已保存的密码，请手动输入。'); return }
    }
    try { await connect(p, password) } catch (e) { pick(p); setError(String(e)) }
  }
  async function control(op: string) {
    if (!current || busy) return
    setBusy(true); setError('')
    try {
      const offering = op === 'offer'
      await bridge.control(current.id, op, offering ? peer : current.peer)
      if (offering) setTarget('')
      await refresh()
      terminals.get(current.id)?.focus()
    } catch (e) { setError(String(e)) }
    finally { setBusy(false) }
  }
  async function duplicateTab() {
    if (!active || busy || connecting || duplicating) return
    setDuplicating(true); setError('')
    const source = meta[active]
    try {
      const id = await bridge.duplicateTab(active)
      setMeta(old => ({...old, [id]:copyTabMeta(active, source, old)}))
      await refresh()
      select(id)
    } catch (e) {
      setError(`复制标签失败：${String(e)}`)
      terminals.get(active)?.focus()
    } finally { setDuplicating(false) }
  }
  async function closeTab(closeId: string) {
    if (busy) return
    setBusy(true); setError(''); setTool(undefined)
    try {
      await bridge.closeSession(closeId)
      const remaining = ids.filter(id => id !== closeId)
      await refresh()
      const neighbor = remaining[Math.min(ids.indexOf(closeId), remaining.length - 1)]
      if (active === closeId) select(neighbor ?? '')
    } catch (e) { setError(String(e)) }
    finally { setBusy(false) }
  }
  async function closeTabs(closeIDs: string[]) {
    const targets = [...new Set(closeIDs)].filter(id => ids.includes(id))
    if (!targets.length || busy) return
    const managed = tabs.filter(tab => targets.includes(tab.id) && (tab.managed || tab.offered))
    if (managed.length && !window.confirm(`将关闭 ${targets.length} 个标签，其中 ${managed.length} 个已委托给 Agent，连接也会断开。继续吗？`)) return
    setBusy(true); setError(''); setTabMenu(null)
    try {
      for (const id of targets) await bridge.closeSession(id)
      await refresh()
      if (targets.includes(active)) {
        const next = ids.find(id => !targets.includes(id))
        select(next ?? '')
      }
    } catch (e) { setError(String(e)); await refresh() }
    finally { setBusy(false) }
  }
  function openTabMenu(e: MouseEvent, id: string) {
    e.preventDefault()
    select(id)
    setTabMenu({id, x:Math.max(8,Math.min(e.clientX, window.innerWidth - 210)), y:Math.max(8,Math.min(e.clientY, window.innerHeight - 225))})
  }
  function runTabMenu(action: 'duplicate' | 'copyIP' | 'log' | 'others' | 'right') {
    if (!tabMenu) return
    const index = ids.indexOf(tabMenu.id)
    const id = tabMenu.id
    setTabMenu(null)
    if (index < 0) return
    if (action === 'duplicate') { void duplicateTab(); return }
    if (action === 'copyIP') {
      void bridge.remoteIP(id).then(ip => bridge.copyTerminalText(ip)).catch(() => setError('复制设备 IP 失败'))
      return
    }
    if (action === 'log') { void bridge.openSessionLog(id).catch(e => setError(String(e))); return }
    void closeTabs(action === 'others' ? ids.filter(tabID => tabID !== id) : ids.slice(index + 1))
  }
  useEffect(() => {
    if (!tabMenu) return
    const dismiss = (e: PointerEvent) => {
      if (!(e.target instanceof Element) || !e.target.closest('.tab-context-menu')) setTabMenu(null)
    }
    const escape = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setTabMenu(null) } }
    window.addEventListener('pointerdown', dismiss, true)
    window.addEventListener('keydown', escape, true)
    return () => {
      window.removeEventListener('pointerdown', dismiss, true)
      window.removeEventListener('keydown', escape, true)
    }
  }, [tabMenu])

  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if (!e.ctrlKey || e.altKey || e.metaKey || e.isComposing || tool || !ready || connecting || document.querySelector('dialog[open]')) return
      // Unshifted control letters belong to the foreground device CLI.
      if (!e.shiftKey && e.target instanceof Element && e.target.closest('.terminal') && /^[a-z]$/i.test(e.key)) return
      switch (e.key.toLowerCase()) {
        case 'k': setTool('search'); break
        case 'n': pick(); break
        case 'd':
          if (!e.shiftKey || !active) return
          if (!e.repeat) void duplicateTab()
          break
        case 'b': togglePanel(panel); break
        case 'tab': {
          const order = ['', ...ids]
          select(order[(order.indexOf(active) + (e.shiftKey ? -1 : 1) + order.length) % order.length]); break
        }
        case '0': case '+': case '=': case '-': {
          store(lib => {
            const font = e.key === '0' ? defaults.font : Math.min(24, Math.max(11, lib.prefs.font + (e.key === '-' ? -1 : 1)))
            return {...lib, prefs:{...lib.prefs,font}}
          }); break
        }
        default: return
      }
      e.preventDefault(); e.stopPropagation()
    }
    window.addEventListener('keydown',shortcut,true)
    return () => window.removeEventListener('keydown',shortcut,true)
  })

  const clearHistory = () => store(lib => ({...lib,recent:[]}))
  const selectedProfile = meta[active]?.profile
  return <main className={`${ftpOpen ? 'with-ftp' : ''} ${collapsed ? 'compact' : ''}`}>
    <header>
      <div className="brand"><img className="logo" src="/windershell.svg" alt="" draggable={false}/>WinderShell</div>
      <button className="finder-button" disabled={!ready || connecting} onClick={() => setTool('search')}>
        <Search/>搜索会话或输入地址快速连接<kbd>{active ? 'Ctrl Shift K' : 'Ctrl K'}</kbd>
      </button>
      <div className="tools">
        <button className="ftp-toggle" aria-expanded={ftpOpen} data-running={ftpRunning} onClick={() => setFtpOpen(!ftpOpen)}>
          <FolderSync/>{ftpRunning ? 'FTP 运行中' : 'FTP 服务'}{ftpRunning && <i className="led"/>}
        </button>
        <button className="mcp-tool" title="MCP / HTTP API" onClick={() => setTool('mcp')}>
          <Bot/>MCP / API<i className={`led ${mcpReady ? '' : 'offline'}`}/>{peers.length || ''}
        </button>
      </div>
    </header>
    <div className="rail">
      {rail.map(([id,name,Icon]) => <button key={id} title={name} aria-label={name} aria-pressed={panel === id && !collapsed}
        onClick={() => togglePanel(id)}><Icon/></button>)}
      <div className="spacer"/>
      <button title="键盘快捷键" aria-label="键盘快捷键" onClick={() => setTool('shortcuts')}><Keyboard/></button>
      <button title="设置" aria-label="设置" onClick={() => setTool('settings')}><Settings2/></button>
    </div>
    {!collapsed && <Sidebar key={panel} side={panel} tabs={tabs} active={active} meta={meta} unread={unread}
      library={library} select={select} pick={pick} quick={quick} clear={clearHistory} report={setError}
      save={p => store(lib => putProfile(lib,p))}
      groupChange={(from,to) => store(lib => changeGroup(lib,from,to))}
      toggleGroup={name => store(lib => ({...lib,collapsed:lib.collapsed.includes(name)
        ? lib.collapsed.filter(g => g!==name) : [...lib.collapsed,name]}))}
      remove={p => { setDeleting(p); setTool('delete') }}/>}
    <section>
      <div className="tabs">
        <div className="strip">
          <div className="tab" data-active={!active}><button ref={!active ? activeTab : null} className="home-tab" onClick={() => select('')}><House/>开始</button></div>
          {tabs.map(({id,managed}) => <div key={id} className="tab" data-active={active === id} onContextMenu={e => openTabMenu(e,id)}>
            <button ref={active === id ? activeTab : null} disabled={busy} title={meta[id]?.profile ? endpoint(meta[id].profile!) : id} data-tab={id}
              onClick={() => select(id)}>{quickRuns.has(id) ? <span title="快捷命令运行中"><Zap/></span> : managed ? <Bot/> : <TerminalSquare/>}<TabLabel id={id} meta={meta[id]}/>{unread.has(id) && <i className="dot"/>}</button>
            <button className="close" aria-label={`关闭 ${id}`} disabled={busy} data-close={id} onClick={() => closeTab(id)}><X/></button>
          </div>)}
        </div>
        <button className="add" title="新建连接 (Ctrl+Shift+N)" aria-label="新建连接" disabled={busy || connecting} onClick={() => pick()}><Plus/></button>
        {active && <button className="duplicate-tab" title="复制标签 (Ctrl+Shift+D)" aria-label="复制标签"
          disabled={busy || connecting || duplicating} onClick={duplicateTab}>
          {duplicating ? <LoaderCircle className="spin"/> : <CopyPlus/>}
        </button>}
        <button className="collapse" title="切换侧栏 (Ctrl+Shift+B)" aria-label="切换侧栏" onClick={() => togglePanel(panel)}><PanelLeft/></button>
      </div>
      {tabMenu && <div className="tab-context-menu" role="menu" aria-label="标签操作" style={{left:tabMenu.x,top:tabMenu.y}} onContextMenu={e => e.preventDefault()}>
        <button role="menuitem" disabled={busy || connecting || duplicating} onClick={() => runTabMenu('duplicate')}><CopyPlus/>复制标签</button>
        <button role="menuitem" className="copy-device-ip" onClick={() => runTabMenu('copyIP')}><Copy/>复制设备 IP</button>
        <button role="menuitem" className="open-log" disabled={!tabs.find(t => t.id === tabMenu.id)?.logging} onClick={() => runTabMenu('log')}><FileText/>打开会话日志</button>
        <hr/>
        <button role="menuitem" disabled={busy || ids.length < 2} onClick={() => runTabMenu('others')}>关闭其他标签</button>
        <button role="menuitem" disabled={busy || ids.indexOf(tabMenu.id) === ids.length - 1} onClick={() => runTabMenu('right')}>关闭右侧标签</button>
      </div>}
      {current && !meta[active]?.offline &&
        <div className="control" role="group" aria-label="会话控制">
        <strong>MCP</strong>
        {current.offered || current.managed ? <>
          <span aria-live="polite">{current.peer && current.peer + ' · '}完全托管 · {current.paused ? '已暂停' : current.offered ? '等待接管' : '正在控制'}</span>
          {(current.managed || current.paused) && <button disabled={busy} data-action={current.paused ? 'resume' : 'pause'}
            onClick={() => control(current.paused ? 'resume' : 'pause')}>{current.paused ? '恢复' : '暂停'}</button>}
          <button disabled={busy} data-action="recall" onClick={() => control('recall')}>{current.offered ? '取消委托' : '收回控制'}</button>
        </> : <>
          {peers.length > 0 && <select aria-label="选择客户端" value={peer} disabled={busy} onChange={e => setTarget(e.target.value)}>
            <option value="">任意客户端</option>
            {peers.map(name => <option key={name} value={name}>{name}</option>)}
          </select>}
          <button disabled={busy || quickRuns.has(active)} data-action="offer" title="共享当前屏幕和后续输出，允许接管的客户端直接输入" onClick={() => control('offer')}>完全托管</button>
        </>}
      </div>}
      {error && <div role="alert"><CircleAlert/>{error}<button title="关闭提示" onClick={() => setError('')}><X/></button></div>}
      <div className="workspace">
        {!active && ready && <Connect initial={draft} key={formKey} recent={recent} clear={clearHistory} busy={connecting}
          groups={library.groups} terminalProfiles={terminalProfiles} managePresets={() => setTool('presets')}
          pick={pick} quick={quick} connect={connect} save={saveForm}/>}
        <Suspense fallback={<small>正在加载终端…</small>}>
          {tabs.map(({id, managed, paused, offered, logging}) => <TerminalPane logging={logging} running={quickRuns.has(id)} paused={paused} offered={offered} key={id} id={id} active={id === active} managed={managed}
            terminals={terminals} markUnread={markUnread} debug={prefs.debug} font={prefs.font} rightClickMenu={prefs.rightClickMenu} markOffline={markOffline} offline={meta[id]?.offline}/>)}
        </Suspense>
      </div>
      <ScriptOutput active={active} ids={ids}/>
      {/* Keep each running bar mounted so it retains its own stop token and prompts. */}
      {tabs.map(tab => (tab.id === active || quickRuns.has(tab.id)) &&
        <QuickBar key={tab.id} active={tab.id === active ? tab.id : ''} hidden={prefs.hideCommands} commands={library.commands}
          locked={busy || !!meta[tab.id]?.offline || tab.managed || tab.offered || tab.paused}
          targetName={meta[tab.id]?.profile ? endpoint(meta[tab.id].profile!) : tab.id}
          running={running => setQuickRunning(tab.id, running)} report={setError}
          save={edit => store(lib => ({...lib,commands:edit(lib.commands)}))}/>)}
    </section>
    <FtpPanel active={active} visible={ftpOpen} onRunning={setFtpRunning} hide={() => { setFtpOpen(false); terminals.get(active)?.focus() }}/>
    <footer>
      <i className={`led ${!ready || meta[active]?.offline ? 'offline' : ''}`}/>
      <span>{!ready ? '启动中' : !active ? '就绪' : meta[active]?.offline === 'reconnecting' ? '正在重连…' : meta[active]?.offline ? '已断开' : '已连接'}</span>
      <span className="divider"/><Monitor/>{ids.length} 个会话
      {selectedProfile && <><span className="divider"/><span className="endpoint">{selectedProfile.protocol.toUpperCase()} · {endpoint(selectedProfile)}</span></>}
      {meta[active]?.offline === 'disconnected' && <button className="reconnect" onClick={() => markOffline(active,'reconnecting')}>重新连接</button>}
      <div className="spacer"/>
      {selectedProfile && <span>{selectedProfile.encoding}　{selectedProfile.enter}</span>}
      {active && <button disabled={quickRuns.has(active)} aria-pressed={!prefs.hideCommands} title={prefs.hideCommands ? '显示快捷命令栏' : '隐藏快捷命令栏'}
        onClick={() => store(lib => ({...lib,prefs:{...lib.prefs,hideCommands:!lib.prefs.hideCommands}}))}><Zap/>快捷命令</button>}
      <button onClick={() => setTool('shortcuts')}><Keyboard/>快捷键</button>
    </footer>
    {tool && <Dialog title={titles[tool]} close={() => setTool(undefined)}>
      {tool === 'search' && <Finder items={[...saved,...recent]} pick={pick} quick={quick}/>}
      {tool === 'settings' && <Settings prefs={prefs} update={p => store(lib => ({...lib,prefs:p}))} manage={() => setTool('presets')}/>}
      {tool === 'presets' && <TerminalPresets items={terminalProfiles} save={saveTerminalPreset}
        remove={id => store(lib => ({...lib,terminalProfiles:lib.terminalProfiles.filter(p => p.id !== id)}))}/>}
      {tool === 'shortcuts' && shortcuts.map(([name,key]) => <div className="shortcut" key={name}>{name}<kbd>{key}</kbd></div>)}
      {tool === 'mcp' && <AgentPanel onReady={setMcpReady} ready={mcpReady} peers={peers}/>}
      {tool === 'delete' && deleting && <><p>删除「{label(deleting)}」的本地配置？已打开的终端不受影响。</p>
        <button className="danger" onClick={() => {
          setTool(undefined)
          void deleteSaved(deleting)
        }}>确认删除</button></>}
    </Dialog>}
  </main>
}

createRoot(document.getElementById('root')!).render(<App/>)
