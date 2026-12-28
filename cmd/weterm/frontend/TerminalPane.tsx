import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { SearchAddon } from '@xterm/addon-search'
import { ArrowDown, ArrowUp, Search, X } from 'lucide-react'
import { captureScreen } from './screen'
import { TerminalSurface } from './TerminalSurface'
import { events, WeTermBridge as bridge } from './adapter'

type Props = {
  id: string
  active: boolean
  paused: boolean
  offered: boolean
  managed: boolean
  terminals: Map<string, Terminal>
  font: number
  debug: boolean
  rightClickMenu: boolean
  markOffline: (id: string) => void
  markUnread: (id: string) => void
}

// Keep the xterm instance, output cursor and pending input alive when hidden.
export default function TerminalPane({ id, active, managed, offered, paused, terminals, markUnread, markOffline, font, debug, rightClickMenu }: Props) {
  const live = id.startsWith('net-')
  const [offline,setOffline] = useState(false)
  const [warning, setWarning] = useState('')
  const resizeGrid = useRef<() => void>(() => {})
  const search = useRef<SearchAddon | null>(null)
  const findField = useRef<HTMLInputElement>(null)
  const [finding, setFinding] = useState(false)
  const [query, setQuery] = useState('')
  const [count, setCount] = useState('')
  const showDebug = useRef(debug)
  showDebug.current = debug
  const panel = useRef<HTMLDivElement>(null)
  const [status, setStatus] = useState('Connecting…')
  const [rev, setRev] = useState(0)
  const [grid, setGrid] = useState('')
  const [logLines, setLogLines] = useState<string[]>([])

  useLayoutEffect(() => {
    const el = panel.current!
    const term = new Terminal({
      // Search result highlighting uses xterm's marker/decoration API.
      allowProposedApi: true,
      fontFamily: 'Cascadia Mono, Consolas, monospace', fontSize: 15, cursorBlink: true, scrollback: 3000,
      theme: { background: '#101419', foreground: '#dfe8ee', cursor: '#6ee7c8', cyan: '#6ee7c8' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    const addon = new SearchAddon()
    term.loadAddon(addon)
    search.current = addon
    const results = addon.onDidChangeResults(({resultCount,resultIndex}) => {
      setCount(resultCount ? `${resultIndex + 1}/${resultCount}` : '无匹配')
    })
    term.open(el)
    fit.fit()
    terminals.set(id, term)
    let disposed = false, failed = false, busy = false, pending = '', since = 0
    let dirty = false, layoutChanged = true
    const log = (msg: string) => showDebug.current && setLogLines(prev => [new Date().toLocaleTimeString() + '   ' + msg, ...prev].slice(0, 40))

    // One exchange and one screen acknowledgement in flight per session.
    async function flush() {
      if (disposed || busy || failed) return
      dirty = false
      busy = true
      const input = pending
      pending = ''
      try {
        const frame = await bridge.exchange(id, input, since)
        if (disposed) return
        if (frame.offline) { markOffline(id); setOffline(true);setStatus('已断开');term.options.disableStdin=true }
        if (frame.truncated) { term.reset(); log('History truncated') }
        if (frame.new_output) {
          await new Promise<void>(done => term.write(frame.new_output, done))
          if (disposed) return
          if (!since) log(`${id} · Local session ready`)
          else if (el.closest('[inert]')) markUnread(id)
          if (input.includes('\r') || !input) log(`RX  ${Array.from(frame.new_output).length} chars  ·  rev ${frame.revision}`)
          since = frame.revision
        }
        if (frame.new_output || layoutChanged || frame.truncated) {
          const resizeRemote = live && layoutChanged && !frame.offline
          layoutChanged = false
          if (resizeRemote) await bridge.resizeManual(id,term.cols,term.rows)
          const ack = await bridge.publish(id, captureScreen(term, since))
          if (disposed) return
          if (ack !== since) throw new Error(`Unexpected screen revision: ${ack}`)
          setStatus(frame.offline ? '已断开' : live ? '已连接' : 'Go IPC online')
          setRev(ack)
          setGrid(`${term.cols} × ${term.rows}`)
        }
      } catch (e) {
        if (!disposed) {
          // The desktop and MCP may cross during a handoff. Drop rejected
          // keystrokes, never replay them or poison the read-only output loop.
          if (live && String(e).includes('GBK')) { setWarning(String(e)); return }
          if (live && String(e).includes('session closed')) {
            // A resize/output callback may finish between closing and unmount.
            if (!(await bridge.tabs()).some(tab => tab.id === id)) return
          }
          if (String(e).includes('session controlled by MCP')) {
            pending = ''; dirty = true; log('控制权已切换，未发送输入'); return
          }
          setWarning(String(e))
          if (live) { setOffline(true); markOffline(id) }
          failed = true
          setStatus('IPC error')
          log(String(e))
          void bridge.report(`${id}: ${e}`)
        }
      } finally {
        busy = false
        if ((dirty || pending) && !failed && !disposed) void flush()
      }
    }
    function request() { dirty = true; void flush() }
    resizeGrid.current = () => {
      if (disposed || !el.clientWidth || !el.clientHeight) return
      const oldCols = term.cols, oldRows = term.rows
      fit.fit()
      if (oldCols !== term.cols || oldRows !== term.rows) { layoutChanged = true; request() }
    }
    const resize = new ResizeObserver(resizeGrid.current)
    resize.observe(el)
    const sub = term.onData(text => {
      if (disposed || failed || term.options.disableStdin || el.closest('[inert]')) return
      pending += text
      request()
    })
    const off = events.outputReady.on(changed => { if (changed === id) request() })
    request()
    return () => {
      disposed = true
      terminals.delete(id)
      results.dispose()
      search.current = null
      off()
      sub.dispose()
      resize.disconnect()
      term.dispose()
    }
  }, [id, markUnread, terminals, markOffline])

  useLayoutEffect(() => {
    const term = terminals.get(id)
    if (term && term.options.fontSize !== font) {
      term.options.fontSize = font
      resizeGrid.current()
    }
  }, [id, font, terminals])

  useLayoutEffect(() => {
    const term = terminals.get(id)
    if (!term) return
    term.options.disableStdin = managed || offered || offline
    if (active) {
      if (finding) findField.current?.select()
      else term.focus()
    }
  }, [active, managed, offered, terminals, id, offline, finding])

  useEffect(() => {
    if (!active) return
    function handle(e: KeyboardEvent) {
      if (e.isComposing || e.altKey || e.metaKey || !e.ctrlKey || e.key.toLowerCase() !== 'f') return
      if (!e.shiftKey && e.target instanceof Node && panel.current?.contains(e.target)) return
      if (!document.querySelector('dialog[open]')) {
        e.preventDefault()
        e.stopPropagation()
        setFinding(true)
        findField.current?.select()
      }
    }
    window.addEventListener('keydown', handle, true)
    return () => window.removeEventListener('keydown', handle, true)
  }, [active])

  function find(text: string, back = false, incremental = false) {
    if (!text) { search.current?.clearDecorations(); setCount(''); return }
    const options = { incremental, decorations: {
      matchBackground: '#435646', matchOverviewRuler: '#60cdb0',
      activeMatchBackground: '#925d1d', activeMatchColorOverviewRuler: '#f3c583',
    } }
    if (back) search.current?.findPrevious(text, options)
    else search.current?.findNext(text, options)
  }

  function closeFind() {
    find('')
    setFinding(false)
    setQuery('')
  }

  function command(cmd: string) {
    const term = terminals.get(id)
    term?.focus()
    term?.input(cmd + '\r')
  }
  return <div className="pane" data-pane={id} inert={!active}>
    <TerminalSurface terminal={() => terminals.get(id)} active={active} locked={managed || offered || paused || offline}
      rightClickMenu={rightClickMenu} warn={setWarning}>
      <div className="terminal" ref={panel}/>
    </TerminalSurface>
    {finding && <div className="term-search" role="search">
      <Search/>
      <input ref={findField} value={query} aria-label="查找终端输出" placeholder="查找终端输出"
        onChange={e => { setQuery(e.target.value); find(e.target.value,false,true) }}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing) return
          if (e.key === 'Escape') closeFind()
          if (e.key === 'Enter') { e.preventDefault(); find(query, e.shiftKey) }
        }}/>
      <small aria-live="polite">{query && count}</small>
      <button title="上一个 (Shift+Enter)" onClick={() => find(query,true)}><ArrowUp/></button>
      <button title="下一个 (Enter)" onClick={() => find(query)}><ArrowDown/></button>
      <button title="关闭查找 (Esc)" onClick={closeFind}><X/></button>
    </div>}
    {warning && <div role="alert">{warning}<button onClick={() => setWarning('')}>关闭</button></div>}
    <nav>{live ? <small>{offline ? '已断开' : paused ? '已暂停' : offered ? '等待接管' : managed ? '完全托管' : '人工操作'}</small> :
      managed || offered ? <small>{offered ? '等待指定客户端接管 · 可取消委托' : paused ? '已暂停 Agent · 已开始的模拟输出仍可继续' : 'MCP 模拟会话 · 只读观察中'}</small> :
      ['help', 'status', 'progress', 'clear'].map(cmd => <button key={cmd} onClick={() => command(cmd)}>{cmd}</button>)}
      <span>{grid}</span>
      <button className="find-output" title="查找终端输出 (Ctrl+Shift+F)" onClick={() => { setFinding(true); findField.current?.select() }}><Search/>查找</button>
    </nav>
    {debug && <article><small>IPC 活动 · {id}　{status}　revision {rev}</small>{logLines.map((e, i) => <div key={i}>{e}</div>)}</article>}
  </div>
}
