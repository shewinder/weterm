import { useState } from 'react'
import { Copy, Pencil, Plus, Trash2 } from 'lucide-react'
import { defaultTerminalPreset, promptError, terminalPreset, type TerminalPreset, type TerminalSettings } from './profiles'

type Fields = {
  value: TerminalSettings & {protocol: string}
  change: (patch: Partial<TerminalSettings>) => void
}

// Keep empty lines and spaces while typing. Normalization happens on save.
export function TerminalFields({value, change}: Fields) {
  return <>
    <label>字符编码<select name="encoding" value={value.encoding} onChange={e => change({encoding:e.target.value})}>
      <option>UTF-8</option><option>GBK</option>
    </select></label>
    <label>回车方式<select name="enter" value={value.enter} onChange={e => change({enter:e.target.value})}>
      <option>CRLF</option><option>CR</option><option>LF</option>
    </select></label>
    <label>退格方式<select aria-label="退格方式" name="backspace" value={value.backspace} onChange={e => change({backspace:e.target.value})}>
      <option>DEL</option><option>BS</option>
    </select></label>
    {value.protocol !== 'telnet' && <label>SSH 终端类型<select name="terminalType" value={value.terminalType} onChange={e => change({terminalType:e.target.value})}>
      <option>vt100</option><option>xterm</option><option>vt220</option>
    </select></label>}
    {value.protocol !== 'ssh' && <div className="field-pair login-prompts">
      <label>附加用户名提示<textarea name="userPrompts" rows={2} spellCheck={false} placeholder="每行一条，如 Account:"
        value={value.userPrompts.join('\n')} onChange={e => change({userPrompts:e.target.value.split('\n')})}/></label>
      <label>附加密码提示<textarea name="passwordPrompts" rows={2} spellCheck={false} placeholder="每行一条，如 Passcode:"
        value={value.passwordPrompts.join('\n')} onChange={e => change({passwordPrompts:e.target.value.split('\n')})}/></label>
    </div>}
  </>
}

const scope = {any:'Telnet / SSH', telnet:'Telnet', ssh:'SSH'}
type Props = {
  items: TerminalPreset[]
  save: (preset: TerminalPreset) => Promise<boolean>
  remove: (id: string) => Promise<boolean>
}

export function TerminalPresets({items, save, remove}: Props) {
  const [draft,setDraft] = useState<TerminalPreset>()
  const [deleting,setDeleting] = useState<TerminalPreset>()
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  const standard = items.find(p => p.id === 'default') ?? defaultTerminalPreset()
  function edit(item?: TerminalPreset, copy = false) {
    setError('')
    if (!item) setDraft(terminalPreset({protocol:'telnet'}))
    else if (copy) setDraft({...item, id:'', name:item.name.slice(0,60)+' 副本'})
    else setDraft(item)
  }
  async function commit(write: () => Promise<boolean>) {
    setBusy(true)
    try {
      if (!await write()) { setError('写入失败，请检查会话库'); return }
      setDraft(undefined); setDeleting(undefined); setError('')
    } finally { setBusy(false) }
  }
  const alert = error && <div role="alert">{error}</div>
  if (deleting) return <>
    <p>删除终端方案「{deleting.name}」？</p>
    {alert}
    <div className="paste-actions">
      <button className="secondary" disabled={busy} onClick={() => {setDeleting(undefined); setError('')}}>取消</button>
      <button className="danger" disabled={busy} onClick={() => commit(() => remove(deleting.id))}>确认删除</button>
    </div>
  </>
  if (!draft) return <div className="preset-list">
    <div><span>默认<small>Telnet / SSH · {standard.encoding} · {standard.enter} · {standard.backspace}</small></span>
      <button aria-label="编辑 默认" title="编辑默认方案" onClick={() => edit(standard)}><Pencil/></button></div>
    {items.filter(p => p.id !== 'default').map(p => <div key={p.id}>
      <span title={p.name}>{p.name}<small>{scope[p.protocol]} · {p.encoding} · {p.enter} · {p.backspace}</small></span>
      <button aria-label={`编辑 ${p.name}`} title="编辑" onClick={() => edit(p)}><Pencil/></button>
      <button aria-label={`复制 ${p.name}`} title="复制" onClick={() => edit(p,true)}><Copy/></button>
      <button aria-label={`删除 ${p.name}`} title="删除" onClick={() => setDeleting(p)}><Trash2/></button>
    </div>)}
    <button className="secondary" onClick={() => edit()}><Plus/>新建方案</button>
  </div>
  const patch = (values: Partial<TerminalPreset>) => {
    setDraft({...draft, ...values}); setError('')
  }
  return <form className="preset-editor" autoComplete="off" onSubmit={e => {
    e.preventDefault()
    if (busy) return
    const p = terminalPreset(draft)
    if (!p.name) { setError('请输入方案名称'); return }
    if ((p.id !== 'default' && ['默认','自定义'].includes(p.name)) || items.some(x => x.id !== p.id && x.name.toLowerCase() === p.name.toLowerCase())) {
      setError('方案名称已占用'); return
    }
    const invalid = promptError(p)
    if (invalid) { setError(invalid); return }
    p.id ||= crypto.randomUUID()
    void commit(() => save(p))
  }}>
    <fieldset disabled={busy} className="preset-form-fields">
      {draft.id !== 'default' && <div className="preset-section">
        <div className="field-pair">
          <label>方案名称<input name="presetName" autoFocus required maxLength={64} value={draft.name} onChange={e => patch({name:e.target.value})}/></label>
          <label>适用协议<select name="scope" value={draft.protocol} onChange={e => {
            const protocol = e.target.value as TerminalPreset['protocol']
            patch({protocol})
          }}>
            <option value="telnet">Telnet</option><option value="ssh">SSH</option><option value="any">Telnet / SSH</option>
          </select></label>
        </div>
      </div>}
      <div className="preset-section">
        <h4>{draft.id === 'default' ? '默认方案' : '终端参数'}</h4>
        <div className="field-pair"><TerminalFields value={draft} change={patch}/></div>
      </div>
    </fieldset>
    {alert}
    <div className="paste-actions">
      <button type="button" className="secondary" disabled={busy} onClick={() => {setDraft(undefined); setError('')}}>取消</button>
      <button className="primary" disabled={busy}>保存方案</button>
    </div>
  </form>
}
