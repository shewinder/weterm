import { useEffect, useRef, useState } from 'react'
import { WeTermBridge as bridge, type Address, type Status, type File as SharedFile } from './adapter'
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
  const [upload, setUpload] = useState(false)
  const [remoteFile, setRemoteFile] = useState('')
  const [password, setPassword] = useState('')
  const [files, setFiles] = useState<SharedFile[]>([])
  const [view, setView] = useState('文件')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [reload, setReload] = useState(0)
  const epoch = useRef(0)
  const running = !!status?.running

  useEffect(() => {
    if (!visible) { setPassword(''); setNotice(''); return }
    let stale = false
    Promise.all([bridge.ftpAddresses(), bridge.localIP(active)]).then(([items, recommended]) => {
      if (stale) return
      setAddresses(items)
      setLocal(recommended)
      setIP(prev => items.some(a => a.ip === prev) ? prev : '')
    }).catch(e => { if (!stale) setError(String(e)) })
    return () => { stale = true }
  }, [visible, active, reload])

  // No periodic file scans. Refresh on demand or after a completed upload.
  useEffect(() => {
    if (!running || !visible || view !== '文件') return
    let stale = false
    bridge.ftpFiles().then(items => { if (!stale) setFiles(items) })
      .catch(e => { if (!stale) setError(String(e)) })
    return () => { stale = true }
  }, [running, visible, view, status?.uploads, reload])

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
        else setPassword('')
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
      setNotice(text ? '已复制' : '临时密码已复制，请在使用后清空剪贴板')
    } catch (e) { setError(String(e)) }
  }
  if (!visible) return null
  const config = status?.config
  const shownIP = config?.ip === '0.0.0.0' ? (local || addresses.find(a => !a.ip.startsWith('127.'))?.ip || '0.0.0.0') : config?.ip
  const address = config && `${shownIP}:${config.port}`
  const command = config && `ftp ${shownIP}${config.port === 21 ? '' : ' ' + config.port}`
  return <div className="ftp" aria-label="FTP 文件服务">
    <div className="ftp-heading"><strong>FTP 文件服务</strong>
      <span>{running ? `${status.clients} 个连接` : '未启动'}</span>
      <button aria-label="收起 FTP 面板" title="收起面板，不停止服务" onClick={hide}>×</button>
    </div>
    {running && config ? <>
      <div className="ftp-row"><code>{config.ip === '0.0.0.0' ? `所有 IPv4 网卡 · ${address}` : address}</code><button onClick={() => copy(shownIP!)}>复制 IP</button>
        <button title={command} onClick={() => copy(command!)}>复制连接命令</button></div>
      <div className="ftp-row">用户 <code>{status.user}</code><button onClick={() => copy(status.user)}>复制</button></div>
      <div className="ftp-row">密码 <code>{password || '••••••••••••'}</code>
        <button disabled={busy} onClick={() => run(async () => setPassword(password ? '' : await bridge.ftpPassword()))}>{password ? '隐藏' : '显示'}</button>
        <button onClick={() => copy('')}>复制</button></div>
      <div className="ftp-row"><span>{config.upload ? '允许新增文件' : '只读'} · {config.directory}</span>
        <button onClick={() => run(bridge.openFTPDirectory)}>打开目录</button></div>
      <button className="ftp-stop" disabled={busy} onClick={() => run(async () => {
        await bridge.stopFTP(); setPassword(''); setFiles([]); setView('记录')
        setRemoteFile(''); setUpload(false)
      })}>停止服务并断开连接</button>
      <div className="ftp-note">收起面板不会停止服务。FTP 明文传输，用完请停止。</div>
    </> : <form onSubmit={e => {
      e.preventDefault()
      void run(async () => {
        await bridge.startFTP({ ip, port: Number(port), directory, upload })
        setView('文件'); setFiles([])
      })
    }}>
      <fieldset disabled={busy}>
        <label>监听网卡</label>
        <div className="ftp-row">
          <select required value={ip} onChange={e => setIP(e.target.value)} aria-label="FTP 监听网卡">
            <option value="">请选择本机 IPv4</option>
            <option value="0.0.0.0">所有 IPv4 网卡</option>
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
        <label>专用共享目录</label>
        <div className="ftp-row">
          <input aria-label="共享目录" placeholder="选择本地文件夹" value={directory} readOnly/>
          <button type="button" onClick={() => run(async () => {
            const dir = await bridge.chooseFTPDirectory()
            if (dir) { setDirectory(dir); setUpload(false) }
          })}>浏览…</button>
        </div>
        <label><input type="checkbox" checked={upload} onChange={e => setUpload(e.target.checked)}/> 允许设备上传新文件（不覆盖）</label>
        <div className="ftp-note">目录顶层的普通文件将可下载，不共享子目录。FTP 密码和内容均为明文，仅在可信网络使用。</div>
        <button className="connect" disabled={!ip || !directory}>启动临时 FTP 服务</button>
      </fieldset>
    </form>}
    {error && <div role="alert">{error}</div>}
    {notice && <small role="status">{notice}</small>}
    <div className="ftp-switch">
      {['文件','传输','记录'].map(v => <button key={v} aria-pressed={v === view} onClick={() => setView(v)}>{v}</button>)}
      {running && view === '文件' && <button onClick={() => setReload(n => n + 1)}>刷新</button>}
    </div>
    {running && config?.upload && view === '文件' && <div className="ftp-row">
      <input value={remoteFile} aria-label="设备上的文件名" placeholder="设备上的文件名，如 device.log"
        onChange={e => setRemoteFile(e.target.value)}/>
      <button disabled={!simpleName.test(remoteFile)} title="仅复制示例命令，不会发送至设备"
        onClick={() => copy(`put ${remoteFile}`)}>复制 PUT</button>
    </div>}
    {view === '文件' && (!running || !files.length ? <p>{running ? '暂无可共享文件' : '启动后显示文件列表'}</p> :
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
