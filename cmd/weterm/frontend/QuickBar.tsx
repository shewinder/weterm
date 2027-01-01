import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Code2, Copy, Pencil, Plus, Square, Trash2, Zap } from 'lucide-react'
import { events, WeTermBridge as bridge, type QuickCommand, type QuickPrompt } from './adapter'
import { Dialog } from './Tools'
import './quick.css'

type Save = (edit: (items: QuickCommand[]) => QuickCommand[]) => Promise<boolean>
type Props = {
  active: string; targetName: string; locked: boolean; hidden: boolean; commands: QuickCommand[]
  running: (started: boolean) => void; report: (msg: string) => void; save: Save
}
type Run = { id: string; token: string; title: string }
const colors = [['default','默认'], ['blue','蓝'], ['green','绿'], ['orange','橙'], ['red','红']]
const variables = [
  ['local_ip','本机源 IP','localIP'], ['host','设备地址','host'], ['port','设备端口','port'],
  ['username','登录用户','username'], ['ftp_ip','FTP 地址','ftpIP'], ['ftp_port','FTP 端口','ftpPort'],
  ['ftp_user','FTP 用户','ftpUser'], ['input:接口名','输入参数','input("接口名")'],
]
const example = String.raw`const out = term.exec("display startup");
const files = [...out.matchAll(/^\s*Startup saved-configuration file:[ \t]*(flash:\/[\w.-]+)[ \t]*$/gm)];
if (files.length === 1) term.exec("dir " + files[0][1]);
else term.message("未找到唯一的配置文件");`

function Editor({initial,close,save}: {initial:QuickCommand; close:()=>void; save:Save}) {
  const [q,set] = useState(initial)
  const [saving,setSaving] = useState(false)
  const [error,setError] = useState('')
  const field = useRef<HTMLTextAreaElement>(null)
  const js = q.kind === 'js'
  function insert(value: string) {
    const el = field.current!
    const start = el.selectionStart
    set({...q,body:q.body.slice(0,start)+value+q.body.slice(el.selectionEnd)})
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(start+value.length,start+value.length) })
  }
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!q.name.trim() || !q.body.trim()) { setError('请填写名称和内容'); return }
    if (new TextEncoder().encode(q.body).length>65536) { setError('内容不能超过 64 KiB'); return }
    if (saving) return
    const item = {...q,name:q.name.trim()}
    setSaving(true)
    if (await save(items => items.some(i => i.id === q.id) ? items.map(i => i.id === q.id ? item : i) : [...items,item])) close()
    else { setSaving(false); setError('未能保存，请检查工作区') }
  }
  return <Dialog title={initial.name ? '编辑快捷命令' : '新增快捷命令'} close={close}>
    <form className="quick-editor session-edit" onSubmit={submit}>
      <div className="quick-fields">
        <input aria-label="命令名称" placeholder="命令名称" required maxLength={64} value={q.name} onChange={e => set({...q,name:e.target.value})}/>
        <select aria-label="命令类型" value={q.kind} onChange={e => set({...q,kind:e.target.value})}>
          <option value="text">简单命令</option><option value="js">JavaScript</option>
        </select>
      </div>
      <textarea aria-label="命令内容" ref={field} required spellCheck={false} value={q.body} onChange={e => set({...q,body:e.target.value})}
        placeholder={js ? example : '每行一条命令，例如：\ndisplay interface brief'}/>
      <div className="quick-row">
        <select aria-label="插入变量" value="" onChange={e => insert(e.target.value)}>
          <option disabled value="">插入变量</option>
          {variables.map(([key,name,prop]) => {
            const value = js ? 'term.'+prop : `{{${key}}}`
            return <option key={key} value={value}>{name} · {value}</option>
          })}
        </select>
        {js && <button type="button" className="secondary" onClick={() => insert(example)}>插入回显示例</button>}
        <div className="spacer"/>
        {colors.map(([color,label]) => <button key={color} type="button" className="quick-color" data-color={color} title={label}
          aria-label={`按钮颜色：${label}`} aria-pressed={q.color === color} onClick={() => set({...q,color})}/>)}
      </div>
      <div className="quick-row">
        {!js && <label><input type="checkbox" checked={q.enter} onChange={e => set({...q,enter:e.target.checked})}/>自动回车</label>}
        <label><input type="checkbox" name="quickConfirm" checked={q.confirm} onChange={e => set({...q,confirm:e.target.checked})}/>执行前确认</label>
        {!js && <label>行间延时 <input type="number" min={0} max={10000} value={q.delay} onChange={e => set({...q,delay:Number(e.target.value)})}/> ms</label>}
      </div>
      {js && <details><summary>终端 API · 同步执行</summary>
        <p>term.log("当前视图", term.currentLine()) 非阻塞打印；term.warn() 警告，term.error() 错误。支持多个参数、对象和数组，不会中止脚本。</p>
        <p>term.screen() 读取当前屏幕，term.currentLine() 读取光标所在行。用 <code>import * as hw from './huawei.js'</code> 引用可信脚本（设置 → 打开 JS 脚本目录）。</p>
        <p>term.exec(命令, 超时毫秒, 结束文本) 返回新回显，默认等常见提示符，超时默认 10 秒。交互命令请用 sendLine 配合 wait。</p>
        <p>脚本不限时，每个标签独立运行。等待参数可传 Infinity，点击当前标签的「停止」中断。</p>
        <p>term.expect(["---- More ----", "&lt;SW1&gt;"], 5000) 等待任一字面串，返回 index、matched、output、timedOut。超时 index 为 -1，不中止脚本。避开命令自身的回显。</p>
        <p>term.sendKey("Space") 发送特殊键：Enter、Space、Tab、Backspace、Escape、Ctrl+C、Up、Down、Left、Right。</p>
        <code>term.send(text) · term.sendLine(text) · term.wait(text, ms) · term.sleep(ms) · term.input(title) · term.confirm(text) · term.message(text)</code>
      </details>}
      {error && <div role="alert">{error}</div>}
      <div className="paste-actions"><button type="button" onClick={close}>取消</button><button className="primary" disabled={saving}>保存</button></div>
    </form>
  </Dialog>
}

function Prompt({run,prompt,reply,stop}: {run:Run; prompt:QuickPrompt; reply:(ok:boolean,value:string)=>void; stop:()=>void}) {
  const [value,set] = useState('')
  const input = prompt.kind === 'input'
  return <Dialog title={input ? '输入参数' : prompt.kind === 'confirm' ? '执行确认' : '脚本消息'} close={stop}>
    <small>{run.title}</small>
    <form className="quick-prompt session-edit" onSubmit={e => { e.preventDefault(); reply(true,value) }}>
      <p>{prompt.text}</p>
      {input && <input aria-label={prompt.text} maxLength={1024} required value={value} onChange={e => set(e.target.value)}/>}
      <div className="paste-actions">
        <button type="button" onClick={stop}>停止执行</button>
        {prompt.kind === 'confirm' && <button type="button" className="secondary" onClick={() => reply(false,'')}>否</button>}
        <button className="primary" type="submit">{prompt.kind === 'confirm' ? '是' : '确定'}</button>
      </div>
    </form>
  </Dialog>
}

export function QuickBar({active,targetName,locked,hidden,commands,running,report,save}:Props) {
  const [edit,setEdit] = useState<QuickCommand>()
  const [remove,setRemove] = useState<QuickCommand>()
  const [menu,setMenu] = useState<{q:QuickCommand;x:number;y:number}>()
  const [run,setRun] = useState<Run>()
  const [prompt,setPrompt] = useState<QuickPrompt>()
  const pending = useRef<Run | undefined>(undefined)
  const drag = useRef('')
  useEffect(() => events.quickPrompt.on(p => {
    if (p.token === pending.current?.token) setPrompt(p)
  }),[])
  useEffect(() => {setMenu(undefined)},[active,hidden])
  useEffect(() => {
    if (!menu) return
    function dismiss(e:PointerEvent) { if (!(e.target instanceof Element && e.target.closest('.quick-menu'))) setMenu(undefined) }
    function escape(e:KeyboardEvent) { if (e.key==='Escape') setMenu(undefined) }
    window.addEventListener('pointerdown',dismiss,true)
    window.addEventListener('keydown',escape,true)
    return () => { window.removeEventListener('pointerdown',dismiss,true); window.removeEventListener('keydown',escape,true) }
  },[menu])
  async function execute(q:QuickCommand) {
    if (locked || pending.current || drag.current) return
    const task = {id:active,token:crypto.randomUUID(),title:`${q.name} · ${targetName}`}
    pending.current = task
    setMenu(undefined); setRun(task); running(true); report('')
    try { await bridge.runQuick(active,task.token,q) }
    catch (e) { report(`${task.title}：${String(e).slice(0,500)}`) }
    finally {
      pending.current = undefined
      running(false); setRun(undefined); setPrompt(undefined)
    }
  }
  function stop() {
    if (run) void bridge.stopQuick(run.id,run.token).catch(e => report(String(e)))
  }
  function reply(ok:boolean,value:string) {
    if (!run || !prompt) return
    setPrompt(undefined)
    void bridge.answerQuick(run.id,run.token,prompt.seq,value,ok).catch(e => { report(String(e)); stop() })
  }
  function move(to:string) {
    const from = drag.current
    drag.current = ''
    if (!from || from === to) return
    void save(items => {
      const next = [...items], start = next.findIndex(q => q.id === from), end = next.findIndex(q => q.id === to)
      if (start<0 || end<0) return items
      next.splice(end,0,...next.splice(start,1))
      return next
    })
  }
  // Keep background prompts pending until this tab is selected again.
  if (!active || (hidden && !run)) return null
  return <div className="quick-bar" role="group" aria-label="快捷命令">
    {run && <><Zap/><span role="status">执行中：{run.title}</span><button className="quick-stop" onClick={stop}><Square/>停止</button></>}
    <div className="quick-buttons" hidden={!!run}>
      <div className="quick-list" onWheel={e => { if (!e.deltaX) e.currentTarget.scrollLeft+=e.deltaY }}>
        {commands.map(q => <button key={q.id} className="quick-item" data-color={q.color} title={q.body}
          aria-disabled={locked} draggable onDragStart={e => {drag.current=q.id; e.dataTransfer.setData('application/x-weterm-command',q.id); e.dataTransfer.effectAllowed='move'}}
          onDragEnd={() => {drag.current=''}} onDragOver={e => {if (drag.current) e.preventDefault()}}
          onDrop={e => { e.preventDefault(); if (drag.current === e.dataTransfer.getData('application/x-weterm-command')) move(q.id) }} onClick={() => execute(q)} onContextMenu={e => {
            e.preventDefault(); setMenu({q,x:Math.min(e.clientX,innerWidth-170),y:Math.max(8,e.clientY-136)})
          }}>{q.kind==='js' && <Code2/>}<span>{q.name}</span></button>)}
      </div>
      <button className="quick-add" title="新增快捷命令" aria-label="新增快捷命令" onClick={() => setEdit({id:crypto.randomUUID(),name:'',kind:'text',body:'',color:'default',enter:true,confirm:false,delay:0})}>
        <Plus/>{!commands.length && '新增快捷命令'}
      </button>
    </div>
    {menu && <div className="tab-context-menu quick-menu" style={{left:menu.x,top:menu.y}} role="menu">
      <button role="menuitem" onClick={() => {setEdit(menu.q);setMenu(undefined)}}><Pencil/>编辑</button>
      <button role="menuitem" onClick={() => {setEdit({...menu.q,id:crypto.randomUUID(),name:menu.q.name.slice(0,59)+' 副本'});setMenu(undefined)}}><Copy/>复制</button>
      <button role="menuitem" onClick={() => {setRemove(menu.q);setMenu(undefined)}}><Trash2/>删除</button>
    </div>}
    {edit && <Editor initial={edit} close={() => setEdit(undefined)} save={save}/>}
    {remove && <Dialog title="删除快捷命令" close={() => setRemove(undefined)}>
      <p>从全部标签的命令栏移除「{remove.name}」？</p>
      <div className="paste-actions"><button onClick={() => setRemove(undefined)}>取消</button>
        <button className="danger" onClick={() => {void save(items => items.filter(q => q.id!==remove.id));setRemove(undefined)}}>删除</button></div>
    </Dialog>}
    {run && prompt && <Prompt key={prompt.seq} run={run} prompt={prompt} stop={stop} reply={reply}/>}
  </div>
}
