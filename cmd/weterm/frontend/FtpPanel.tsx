import { useEffect, useRef, useState } from 'react'
import { WeTermBridge as bridge, type Address, type Status, type Preferences as FTPPreferences, type File as SharedFile } from './adapter'
import { useFtpDrop } from './FtpDrop'
import './ftp.css'

type Props = {
  active: string
  visible: boolean
  hide: () => void
  onRunning: (running: boolean) => void
}

const simpleName = /^[a-zA-Z0-9_][a-zA-Z0-9._-]*$/

function size(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  const i = Math.min(4, Math.floor(Math.log(bytes) / Math.log(1024)))
  return `${(bytes / 1024 ** i).toFixed(1)} ${['B', 'KiB', 'MiB', 'GiB', 'TiB'][i]}`
}

export function FtpPanel({ active, visible, hide, onRunning }: Props) {
  const [status, setStatus] = useState<Status>()
  const [addresses, setAddresses] = useState<Address[]>([])
  const [ip, setIP] = useState('')
  const [local, setLocal] = useState('')
  const [directory, setDirectory] = useState('')
  const [port, setPort] = useState('21')
  const [autoStart, setAutoStart] = useState(false)
  const [user, setUser] = useState('')
  const [password, setPassword] = useState('')
  const [shownPassword, setShownPassword] = useState('')
  const [loaded, setLoaded] = useState(false)
  const [files, setFiles] = useState<SharedFile[]>([])
  const [view, setView] = useState('文件')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [reload, setReload] = useState(0)
  const epoch = useRef(0)
  const running = !!status?.running
  const folder = status?.running ? status.config.directory : directory
  const [listError,setListError] = useState('')
  const drop = useFtpDrop({folder, enabled:visible && loaded && !!status && !busy, setDirectory, run,
    finish: (message, failure) => {
      setView('文件'); setNotice(message); setError(failure)
    },
  })

  // Load once. Address refreshes and tab changes must not overwrite the draft.
  useEffect(() => {
    if (!visible || loaded) return
    let stale = false
    bridge.ftpSettings().then(saved => {
      if (stale) return
      setIP(saved.ip)
      setPort(String(saved.port))
      setDirectory(saved.directory)
      setAutoStart(saved.autoStart)
      setUser(saved.user)
      setPassword(saved.password)
    }).catch(e => { if (!stale) setError(String(e)) })
      .finally(() => { if (!stale) setLoaded(true) })
    return () => { stale = true }
  }, [visible, loaded])

  useEffect(() => {
    if (!visible) { setShownPassword(''); setNotice(''); return }
    let stale = false
    Promise.all([bridge.ftpAddresses(), bridge.localIP(active)]).then(([items, recommended]) => {
      if (stale) return
      setAddresses(items)
      setLocal(recommended)
    }).catch(e => { if (!stale) setError(String(e)) })
    return () => { stale = true }
  }, [visible, active, reload])

  // No periodic file scans. Refresh on demand or after a completed upload.
  useEffect(() => {
    setListError('')
    if (!visible || view !== '文件' || !folder || !status) { setFiles([]); return }
    let stale = false
    // A stopped server still has a workspace. Debounce edits to its path.
    const timer = window.setTimeout(() => {
      bridge.ftpFiles(folder).then(items => { if (!stale) setFiles(items) })
        .catch(e => { if (!stale) { setFiles([]); setListError(String(e)) } })
    }, running ? 0 : 250)
    return () => { stale = true; clearTimeout(timer) }
  }, [folder, running, visible, view, status?.uploads, reload, !!status])

  useEffect(() => {
    if (busy) return
    const request = ++epoch.current
    let timer: number
    const poll = async () => {
      try {
        const v = await bridge.ftpStatus()
        if (epoch.current !== request) return
        setStatus(v)
        onRunning(v.running)
        if (v.running) timer = window.setTimeout(poll, visible ? 450 : 2000)
        else setShownPassword('')
      } catch (e) {
        if (epoch.current === request) setError(String(e))
      }
    }
    void poll()
    return () => { ++epoch.current; clearTimeout(timer) }
  }, [visible, busy, onRunning, reload])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 2500)
    return () => clearTimeout(timer)
  }, [notice])

  async function run(action: () => Promise<void>) {
    setBusy(true); setError(''); setNotice('')
    try { await action() } catch (e) { setError(String(e)) }
    finally { setBusy(false); setReload(n => n + 1) }
  }
  async function copy(text: string) {
    try {
      if (text) await navigator.clipboard.writeText(text)
      else await bridge.copyFTPPassword()
      setNotice(text ? '已复制' : '密码已复制')
    } catch (e) { setError(String(e)) }
  }
  if (!visible) return null
  const available = ip === '0.0.0.0' || addresses.some(a => a.ip === ip)
  const settings: FTPPreferences = {ip, port:Number(port), directory, autoStart, user, password}
  const config = status?.config
  const shownIP = config?.ip === '0.0.0.0' ? (local || addresses.find(a => !a.ip.startsWith('127.'))?.ip || '0.0.0.0') : config?.ip
  const address = config && `${shownIP}:${config.port}`
  const command = config && `ftp ${shownIP}${config.port === 21 ? '' : ' ' + config.port}`
  return <div className="ftp" aria-label="FTP 文件服务" {...drop.handlers}>
    {drop.overlay}
    <div className="ftp-heading"><strong>FTP 文件服务</strong>
      <span>{running ? `${status.clients} 个连接` : '未启动'}</span>
      <button aria-label="收起 FTP 面板" title="收起 FTP 面板" onClick={hide}>×</button>
    </div>
    {drop.feedback}
    {running && config ? <>
      <div className="ftp-row"><code>{config.ip === '0.0.0.0' ? `所有 IPv4 网卡 · ${address}` : address}</code><button onClick={() => copy(shownIP!)}>复制 IP</button>
        <button title={command} onClick={() => copy(command!)}>复制连接命令</button></div>
      <div className="ftp-row">用户 <code>{status.user}</code><button onClick={() => copy(status.user)}>复制</button></div>
      <div className="ftp-row">密码 <code>{shownPassword || '••••••••••••'}</code>
        <button disabled={busy} onClick={() => run(async () => {
          setShownPassword(shownPassword ? '' : await bridge.ftpPassword())
        })}>{shownPassword ? '隐藏' : '显示'}</button>
        <button onClick={() => copy('')}>复制</button></div>
      <div className="ftp-row"><span>{config.directory}</span>
        <button onClick={() => run(bridge.openFTPDirectory)}>打开目录</button></div>
      <button className="ftp-stop" disabled={busy} onClick={() => run(async () => {
        await bridge.stopFTP(); setShownPassword(''); setFiles([]); setView('记录')
      })}>停止服务</button>
    </> : <form autoComplete="off" onSubmit={e => {
      e.preventDefault()
      if (busy || !loaded || !available || !directory) return
      void run(async () => {
        await bridge.startFTP(settings)
        setView('文件'); setFiles([])
      })
    }}>
      <fieldset disabled={busy || !loaded}>
        <div className="ftp-fields">
          <label>用户名<input aria-label="FTP 用户名" value={user} placeholder="留空随机生成" maxLength={64} onChange={e => setUser(e.target.value)}/></label>
          <label>密码<input aria-label="FTP 密码" type="password" autoComplete="new-password" value={password} placeholder="留空随机生成" maxLength={256} onChange={e => setPassword(e.target.value)}/></label>
        </div>
        <label htmlFor="ftp-ip">监听网卡</label>
        <div className="ftp-row">
          <select id="ftp-ip" required value={ip} onChange={e => setIP(e.target.value)} aria-label="FTP 监听网卡">
            <option value="">请选择本机 IPv4</option>
            <option value="0.0.0.0">所有 IPv4 网卡</option>
            {ip && !available && <option value={ip} disabled>{ip} · 不可用</option>}
            {addresses.map(a => <option key={`${a.ip}:${a.name}`} value={a.ip}>
              {a.ip === local ? '当前会话 · ' : ''}{a.ip} · {a.name}
            </option>)}
          </select>
          <button type="button" onClick={() => setReload(n => n + 1)}>刷新</button>
        </div>
        {local && addresses.some(a => a.ip === local) &&
          <button type="button" onClick={() => setIP(local)}>使用当前会话地址 {local}</button>}
        {ip.startsWith('127.') && <small>回环地址仅限本机测试，外部设备无法连接。</small>}
        <label>控制端口 <input type="number" min="1" max="65535" value={port} required onChange={e => setPort(e.target.value)}/></label>
        <label htmlFor="ftp-directory">专用共享目录</label>
        <div className="ftp-row">
          <input id="ftp-directory" aria-label="共享目录" placeholder="输入或选择本地文件夹" value={directory}
            onChange={e => setDirectory(e.target.value)}/>
          <button type="button" onClick={() => run(async () => {
            const dir = await bridge.chooseFTPDirectory()
            if (dir) setDirectory(dir)
          })}>浏览…</button>
        </div>
        <label><input type="checkbox" name="ftpAutoStart" checked={autoStart} onChange={e => setAutoStart(e.target.checked)}/> 打开 WinderShell 时启动 FTP</label>
        <div className="ftp-actions">
          <button type="button" onClick={() => run(async () => {
            await bridge.saveFTPSettings(settings)
            setNotice('FTP 设置已保存')
          })}>保存设置</button>
          <button className="connect" disabled={!available || !directory}>启动 FTP 服务</button>
        </div>
      </fieldset>
    </form>}
    {error && <div role="alert">{error}</div>}
    {notice && <small role="status">{notice}</small>}
    <div className="ftp-switch">
      {['文件','传输','记录'].map(v => <button key={v} aria-pressed={v === view} onClick={() => setView(v)}>{v}</button>)}
      {folder && view === '文件' && <button onClick={() => setReload(n => n + 1)}>刷新</button>}
    </div>
    {view === '文件' && (listError || !files.length ? <p>{listError || '可拖入文件到此面板'}</p> :
      files.map(f => <div key={f.name} className="ftp-row">
        <span>{f.name}<small>{size(f.size)}</small></span>
        <button onClick={() => copy(f.name)}>文件名</button>
        {simpleName.test(f.name) &&
          <button title={`get ${f.name}`} onClick={() => copy(`get ${f.name}`)}>复制 GET</button>}
      </div>))}
    {view === '传输' && (!status?.tasks.length ? <p>暂无传输</p> :
      [...status.tasks].reverse().map(t => <div className="ftp-task" key={t.id}>
        <div>{t.name} · {t.state}</div>
        <small>{t.remote} · {t.direction}</small>
        {t.state === '传输中' && <progress value={t.total > 0 ? t.bytes : undefined} max={Math.max(1,t.total)}/>}
        <code>{size(t.bytes)}{t.total >= 0 ? ` / ${size(t.total)}` : ''} · {size(t.speed)}/s</code>
      </div>))}
    {view === '记录' && (!status?.log.length ? <p>暂无记录</p> : status.log.map((l,i) => <div key={i} className="ftp-log">{l}</div>))}
  </div>
}
