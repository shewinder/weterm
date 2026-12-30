import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ArrowRight, Bookmark, Check, ChevronDown, History, KeyRound, LoaderCircle, Server, Settings2, SlidersHorizontal, Terminal, Trash2 } from 'lucide-react'
import { defaultTerminalPreset, endpoint, label, profile, promptError, sameLogin, terminalSettings, type Profile, type TerminalPreset } from './profiles'
import { TerminalFields } from './TerminalPresets'
import { NetworkArt } from './NetworkArt'
import { WeTermBridge as bridge } from './adapter'

type Props = {
  initial: Profile
  recent: Profile[]
  groups: string[]
  terminalProfiles: TerminalPreset[]
  managePresets: () => void
  busy: boolean
  connect: (item: Profile, password: string, trustHostKey?: boolean, remember?: boolean) => Promise<void>
  save: (item: Profile) => Promise<boolean>
  pick: (item: Profile) => void
  quick: (item: Profile) => void
  clear: () => void
}

export function Connect({ initial, recent, groups, terminalProfiles, managePresets, busy, connect, save, pick, quick, clear }: Props) {
  const [draft, setDraft] = useState(() => {
    if (initial.host) return initial
    const preset = terminalProfiles.find(p => p.id === 'default') ?? defaultTerminalPreset()
    return profile({...initial, ...terminalSettings(initial.protocol, preset)})
  })
  const [port, setPort] = useState(String(initial.port))
  const [details, setDetails] = useState(!!initial.id || !!initial.group)
  const [terminalEditing, setTerminalEditing] = useState(false)
  const [saved, setSaved] = useState(false)
  const [error, setError] = useState('')
  const [password, setPassword] = useState('')
  const [savePassword, setSavePassword] = useState(true)
  const [hasSavedPassword, setHasSavedPassword] = useState(false)
  // Picking a different entry remounts the form. Saving this form must not
  // start a second credential read while its new password is being written.
  const [credentialID] = useState(initial.id)
  const [loading, setLoading] = useState(!!credentialID)
  const [saving, setSaving] = useState(false)
  const [hostKeyChange, setHostKeyChange] = useState<{old:string; next:string; item:Profile} | null>(null)
  const hostKeyDialog = useRef<HTMLDialogElement>(null)
  const ssh = draft.protocol === 'ssh'
  const presets = terminalProfiles.filter(p => p.protocol === 'any' || p.protocol === draft.protocol)
  // The selection is local to this form. Replacing a template never updates a draft.
  const [chosen,setChosen] = useState<TerminalPreset>()
  const current = JSON.stringify(terminalSettings(draft.protocol, draft))
  const matches = (p: TerminalPreset) => JSON.stringify(terminalSettings(draft.protocol, p)) === current
  const selected = terminalEditing ? undefined : chosen && presets.includes(chosen) && matches(chosen) ? chosen : presets.find(matches)
  useEffect(() => {
    const dialog = hostKeyDialog.current
    if (!dialog) return
    dialog.showModal()
    return () => dialog.close()
  }, [hostKeyChange])
  useEffect(() => {
    setDraft(p => ({...p, name:initial.name}))
  }, [initial.name])
  useEffect(() => {
    setDraft(p => ({...p, group:initial.group}))
  }, [initial.group])
  useEffect(() => {
    let live = true
    if (credentialID) {
      void bridge.loadCredential(credentialID).then(value => {
        if (live && value) { setPassword(value); setSavePassword(true); setHasSavedPassword(true) }
      }).catch(() => {
        if (live) setError('无法读取已保存的密码，请手动输入。')
      }).finally(() => { if (live) setLoading(false) })
    }
    return () => { live = false }
  }, [credentialID])
  function change(patch: Partial<Profile>) {
    if ('protocol' in patch || (hasSavedPassword && ('host' in patch || 'port' in patch || 'username' in patch))) {
      setPassword(''); setHasSavedPassword(false)
    }
    setDraft(old => ({ ...old, ...patch })); setSaved(false); setError('')
  }
  function protocol(next: 'telnet' | 'ssh') {
    if (next === draft.protocol) return
    const defaults = profile({ protocol: next })
    const shared = selected?.protocol === 'any' ? selected : undefined
    const settings = terminalSettings(next, selected ? shared : {encoding:draft.encoding, backspace:draft.backspace})
    setChosen(shared)
    setTerminalEditing(false)
    change({ ...settings, protocol: next, port:defaults.port, username: '', fingerprint: '', keyPath: '', keyPassword: '' })
    setPort(String(defaults.port))
  }
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (busy || loading || saving) return
    const form = e.currentTarget
    const item = profile({ ...draft, port: Number(port) })
    const invalid = promptError(item)
    if (invalid) { setTerminalEditing(true); setError(invalid); return }
    if (!item.host || /[\s@\/\\\[\]]/.test(item.host) || item.host.split(':').length === 2) {
      setError('请输入有效的主机名或 IP 地址，端口请单独填写。')
      return
    }
    const saveOnly = (e.nativeEvent as SubmitEvent).submitter?.getAttribute('value') === 'save'
    if (!saveOnly && ssh && !item.username) {
      setError('请输入 SSH 用户名。'); return
    }
    // Connecting to an edited target must not overwrite the original account.
    if (!saveOnly && !sameLogin(item, initial)) item.id = ''
    const passField = form.elements.namedItem('keyPassword') as HTMLInputElement | null
    const keyPassword = passField?.value ?? ''
    const remember = savePassword && !!password
    const attempt = {...item, keyPassword}
    setError('')
    setSaving(true)
    try {
      if (saveOnly) {
        item.id ||= crypto.randomUUID()
        if (!await save(item)) return
        setDraft(item)
        if (remember) await bridge.saveCredential(item.id, password)
        else if (draft.id) await bridge.deleteCredential(item.id)
        setHasSavedPassword(remember)
        setSaved(true)
        return
      }
      if (passField) passField.value = ''
      await connect(attempt, password, false, remember)
      setPassword('')
    } catch (e) {
      const message = String(e)
      const match = /SSH 主机密钥已变化:\s*address=.*?\s+old=(\S+)\s+new=(\S+)/.exec(message)
      if (match) {
        setHostKeyChange({old:match[1], next:match[2], item:attempt})
        setError('')
      } else setError(message)
    } finally { setSaving(false) }
  }
  async function replaceHostKey() {
    if (!hostKeyChange || saving) return
    const updated = {...hostKeyChange.item, fingerprint:''}
    setSaving(true); setHostKeyChange(null); setError('')
    try {
      await connect(updated, password, true, savePassword && !!password)
      if (updated.id) await save(profile(updated))
      setPassword('')
    } catch (e) {
      setError(String(e))
    } finally { setSaving(false) }
  }
  return <div className="start-page">
    {hostKeyChange && <dialog ref={hostKeyDialog} className="host-key-dialog">
      <h3>SSH 主机密钥已变化</h3>
      <p>这台设备返回了新的主机密钥。确认设备身份后再更新记录。</p>
      <dl><dt>旧指纹</dt><dd>{hostKeyChange.old}</dd><dt>新指纹</dt><dd>{hostKeyChange.next}</dd></dl>
      <div className="paste-actions"><button className="secondary" disabled={saving} onClick={() => setHostKeyChange(null)}>取消</button><button className="primary" disabled={saving} onClick={() => void replaceHostKey()}>更新并重连</button></div>
    </dialog>}
    <div className="start-content">
      <div className="intro">
        <NetworkArt/>
        <h1>{draft.id ? '编辑会话' : '快速连接'}</h1>
        <p>{draft.id ? label(draft) : '输入设备地址，开启终端会话'}</p>
      </div>
      <form className="connection-form" autoComplete="off" onSubmit={submit}>
        <fieldset disabled={busy || loading || saving || !!hostKeyChange}>
          <div className="protocol" role="group" aria-label="连接协议">
            <button type="button" aria-pressed={!ssh} onClick={() => protocol('telnet')}><Terminal/>Telnet</button>
            <button type="button" aria-pressed={ssh} onClick={() => protocol('ssh')}><KeyRound/>SSH</button>
          </div>
          <div className="host-fields">
            <label>主机地址<div className="host-input"><Server/><input name="host" placeholder={ssh ? 'IP 地址、主机名或 SSH 别名' : 'IP 地址或主机名'} required autoFocus spellCheck={false}
              value={draft.host} onChange={e => change({ host: e.target.value })}/></div></label>
            <label>端口<input name="port" type="number" min={1} max={65535} required value={port}
              onChange={e => { setPort(e.target.value); change({port:Number(e.target.value)}) }}/></label>
          </div>
          <div className="field-pair">
            <label>用户名<input name="username" value={draft.username} placeholder={ssh ? undefined : '可选'} onChange={e => change({username:e.target.value})}/></label>
            <label>密码<input type="password" name="password" value={password} placeholder={ssh ? '私钥认证时留空' : '可选'} autoComplete="new-password"
              onChange={e => { setPassword(e.target.value); setHasSavedPassword(false); setSaved(false) }}/></label>
          </div>
          <label className="save-password"><input type="checkbox" checked={savePassword} onChange={e => { setSavePassword(e.target.checked); setSaved(false) }}/>记住密码{hasSavedPassword && savePassword && <span>已保存</span>}</label>
          <div className="terminal-options">
            <button type="button" className="advanced" aria-expanded={details} onClick={() => setDetails(!details)}>
              <SlidersHorizontal/>更多设置<ChevronDown/>
            </button>
            <div className="preset-picker">
              <label>终端方案<select aria-label="终端方案" value={selected?.id ?? ':custom'} onChange={e => {
                const preset = presets.find(p => p.id === e.target.value)
                setTerminalEditing(!preset)
                if (!preset) return
                setChosen(preset)
                change(terminalSettings(draft.protocol, preset))
              }}>
                {presets.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
                <option value=":custom">自定义</option>
              </select></label>
              {!selected && <button type="button" className="toggle-custom" aria-expanded={terminalEditing}
                aria-label="自定义终端参数" title={terminalEditing ? '收起终端参数' : '展开终端参数'}
                onClick={() => setTerminalEditing(!terminalEditing)}><ChevronDown/></button>}
              <button type="button" className="manage-presets" aria-label="管理终端方案" title="管理终端方案" onClick={managePresets}><Settings2/></button>
            </div>
          </div>
          {terminalEditing && <div className="field-pair terminal-parameter-grid">
            <TerminalFields value={draft} change={patch => { setChosen(undefined); change(patch) }}/>
          </div>}
          {details && <div className="field-pair">
            <label>会话名称<input name="name" value={draft.name} placeholder="默认使用主机地址" maxLength={64} onChange={e => change({name:e.target.value})}/></label>
            <label>分组<input name="group" value={draft.group} list="groups" placeholder="未分组" maxLength={40} onChange={e => change({group:e.target.value})}/></label>
            {ssh && <><label>私钥文件<input name="keyPath" value={draft.keyPath} placeholder="默认私钥" spellCheck={false} onChange={e => change({keyPath:e.target.value})}/></label>
              <label>私钥口令<input type="password" name="keyPassword" placeholder="可选" autoComplete="new-password"/></label></>}
            <datalist id="groups">{groups.map(g => <option key={g} value={g}/>)}</datalist>
          </div>}
          {error && <div role="alert">{error}</div>}
          <div className="form-actions">
            <button className="primary" value="connect">{busy ? <><LoaderCircle className="spin"/>连接中…</> : <>连接<ArrowRight/></>}</button>
            <button className="secondary" value="save">{saved ? <><Check/>已保存</> : <><Bookmark/>{draft.id ? '保存更改' : '保存会话'}</>}</button>
          </div>
        </fieldset>
      </form>
      <div className="recent-title"><History/>最近连接{recent.length > 0 && <button title="清空最近连接" aria-label="清空最近连接" onClick={clear}><Trash2/></button>}</div>
      {recent.length === 0 ? <p className="recent-empty">暂无连接记录</p> : recent.slice(0, 5).map(p =>
        <button key={p.protocol + endpoint(p)} className="recent-link" onClick={() => pick(p)} onDoubleClick={() => quick(p)} title="单击载入，双击连接"><Terminal/>{label(p)}<span>{p.protocol.toUpperCase()} · {endpoint(p)}</span><ArrowRight/></button>)}
    </div>
  </div>
}
