import { useLayoutEffect, useRef, useState, type FormEvent, type MouseEvent } from 'react'
import { ChevronDown, FolderClosed, FolderOpen, FolderPlus, History, Monitor, MoreHorizontal, Pencil, Plus, Search, Star, Terminal, Trash2, X } from 'lucide-react'
import { endpoint, label, matches, profile, type Library, type Profile } from './profiles'
import { WeTermBridge as bridge, type Tab } from './adapter'
import { Dialog } from './Tools'

export type Side = 'sessions' | 'favorites' | 'history'
export type TabMeta = { profile?: Profile; offline?: 'disconnected' | 'reconnecting'; copy?: {base:string; number:number} }
const tabBase = (id: string, meta?: TabMeta) => meta?.copy?.base ?? (meta?.profile ? label(meta.profile) : id)
const tabName = (id: string, meta?: TabMeta) => meta?.copy ? `${meta.copy.base} (${meta.copy.number})` : tabBase(id,meta)

// Assign once, not from tab order: closing a neighbor must not rename an open terminal.
export function copyTabMeta(id: string, source: TabMeta | undefined, tabs: Record<string, TabMeta>): TabMeta {
  const base = tabBase(id, source)
  const used = new Set(Object.entries(tabs).map(([key, value]) => tabName(key, value)))
  let number = 2
  while (used.has(`${base} (${number})`)) number++
  return {profile:source?.profile, copy:{base, number}}
}

export function TabLabel({id, meta}: {id:string; meta?:TabMeta}) {
  return <><span>{tabBase(id,meta)}</span>{meta?.copy && <b className="tab-number"> ({meta.copy.number})</b>}</>
}

const titles = { sessions:'会话管理', favorites:'我的收藏', history:'最近连接' }
const editTitles = {rename:'重命名会话', move:'移动到分组', create:'新建分组', group:'重命名分组', dissolve:'删除分组'}
type Edit = {kind:'rename'|'move'; item:Profile} | {kind:'create'|'group'|'dissolve'; group:string}
type Menu = {x:number; y:number} & ({item:Profile} | {group:string})
type Props = {
  side: Side
  tabs: Tab[]
  active: string
  meta: Record<string, TabMeta>
  unread: Set<string>
  library: Library
  select: (id: string) => void
  pick: (item?: Profile) => void
  quick: (item: Profile) => void
  save: (item: Profile) => Promise<boolean>
  remove: (item: Profile) => void
  groupChange: (from:string, to:string) => Promise<boolean>
  toggleGroup: (group:string) => void
  clear: () => void
  report: (message:string) => void
}

export function Sidebar({ side, tabs, active, meta, unread, library, select, pick, quick, save, remove, groupChange, toggleGroup, clear, report }: Props) {
  const {saved,recent,groups,collapsed} = library
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState('')
  const [menu, setMenu] = useState<Menu>()
  const popup = useRef<HTMLDialogElement>(null)
  const [edit, setEdit] = useState<Edit>()
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const [dragging, setDragging] = useState('')
  const [over, setOver] = useState<string>()
  const q = search.trim().toLowerCase()
  const items = (side === 'history' ? recent : saved).filter(p => matches(p, q) && (side !== 'favorites' || p.favorite))
  const live = tabs.filter(({ id }) => {
    const p = meta[id]?.profile
    return tabName(id,meta[id]).toLowerCase().includes(q) || (p && matches(p, q))
  })
  const folders = new Map<string,Profile[]>()
  for (const g of [...groups,'']) folders.set(g,[])
  for (const item of items) folders.get(item.group)?.push(item)

  useLayoutEffect(() => {
    const el = popup.current
    if (!el || !menu) return
    el.showModal()
    el.style.left = Math.max(4,Math.min(menu.x,innerWidth-el.offsetWidth-4))+'px'
    el.style.top = Math.max(4,Math.min(menu.y,innerHeight-el.offsetHeight-4))+'px'
    return () => el.close()
  },[menu])

  function openMenu(e: MouseEvent, target: {item:Profile}|{group:string}) {
    e.preventDefault(); e.stopPropagation()
    const rect = e.currentTarget.getBoundingClientRect()
    setMenu({...target, x:e.clientX || rect.left, y:e.clientY || rect.bottom})
  }
  function startEdit(action:Edit) {
    setValue('item' in action ? action.kind === 'rename' ? label(action.item) : action.item.group : action.group)
    setEdit(action)
  }
  const name = value.trim()
  const invalidGroup = edit && 'group' in edit && edit.kind !== 'dissolve' && name !== edit.group && (name==='未分组' || groups.includes(name))
  async function submitEdit(e: FormEvent) {
    e.preventDefault()
    if (!edit || saving || invalidGroup || (!name && edit.kind !== 'move')) return
    setSaving(true)
    const ok = 'item' in edit
      ? await save(edit.kind === 'rename' ? {...edit.item,name} : {...edit.item,group:name})
      : await groupChange(edit.group,edit.kind === 'dissolve' ? '' : name)
    setSaving(false)
    if (ok) {
      setEdit(undefined)
      setSearch('')
    }
  }
  async function duplicate(p:Profile) {
    const base = label(p).slice(0,52)+' 副本'
    let name = base
    for (let n=2; saved.some(s => s.name === name); n++) name = base+' '+n
    const copy = profile({...p, id:crypto.randomUUID(), name, favorite:false})
    if (await save(copy)) {
      setSearch('')
      setSelected(copy.id)
      if (side !== 'sessions') pick(copy)
    }
  }
  function menuItems(target:Menu) {
    if ('group' in target) {
      const {group} = target
      return <>
        <button onClick={() => pick(profile({group}))}>新建会话</button>
        <button onClick={() => startEdit({kind:'create',group:''})}>新建分组</button>
        {group && <>
          <button onClick={() => startEdit({kind:'group',group})}>重命名分组</button>
          <button className="danger-item" onClick={() => startEdit({kind:'dissolve',group})}>删除分组</button>
        </>}
      </>
    }
    const p = target.item
    return <>
      <button onClick={() => quick(p)}>连接<kbd>Enter</kbd></button>
      <button onClick={() => pick(p)}>{side==='history' ? '载入配置' : '编辑'}</button>
      <button onClick={() => duplicate(p)}>复制会话<kbd>Ctrl+D</kbd></button>
      {side !== 'history' && <>
        <button onClick={() => startEdit({kind:'rename',item:p})}>重命名<kbd>F2</kbd></button>
        <button onClick={() => startEdit({kind:'move',item:p})}>移动到分组</button>
        <button onClick={() => save({...p,favorite:!p.favorite})}>{p.favorite ? '取消收藏' : '添加收藏'}</button>
      </>}
      <button onClick={() => bridge.copyTerminalText(p.host).catch(() => report('复制地址失败'))}>复制主机地址</button>
      {side !== 'history' && <button className="danger-item" onClick={() => remove(p)}>删除<kbd>Delete</kbd></button>}
    </>
  }
  function entry(p: Profile) {
    const editable = side !== 'history'
    const row = editable ? p.id : p.protocol+endpoint(p)
    return <div className="entry" key={row} data-selected={selected===row} onContextMenu={e => openMenu(e,{item:p})}>
      <button className="row-main" draggable={editable} onDragStart={e => {
        e.dataTransfer.setData('application/x-weterm-session',p.id)
        e.dataTransfer.effectAllowed='move'; setDragging(p.id)
      }} onDragEnd={() => { setDragging(''); setOver(undefined) }}
        onClick={() => { setSelected(row); if (!active) pick(p) }} onDoubleClick={() => quick(p)}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing || e.altKey || e.metaKey) return
          if (e.key==='Enter') quick(p)
          else if (e.ctrlKey && !e.shiftKey && e.key.toLowerCase()==='d') void duplicate(p)
          else if (editable && e.key==='F2') startEdit({kind:'rename',item:p})
          else if (editable && e.key==='Delete') remove(p)
          else return
          e.preventDefault(); e.stopPropagation()
        }} title={`双击连接 · ${label(p)} · ${endpoint(p)}`}>
        <Terminal/><span>{label(p)}<small>{p.protocol.toUpperCase()} · {endpoint(p)}</small></span>
      </button>
      {editable && <div className="entry-tools">
        <button title={p.favorite ? '取消收藏' : '收藏'} aria-label={p.favorite ? '取消收藏' : '收藏'} aria-pressed={p.favorite} onClick={() => save({...p,favorite:!p.favorite})}><Star/></button>
        <button title="编辑" aria-label="编辑" onClick={() => pick(p)}><Pencil/></button>
        <button title="删除会话配置" aria-label="删除会话配置" onClick={() => remove(p)}><Trash2/></button>
        <button title="会话操作" aria-label={'会话操作：'+label(p)} onClick={e => openMenu(e,{item:p})}><MoreHorizontal/></button>
      </div>}
    </div>
  }
  function folder(group:string, entries:Profile[]) {
    if (!entries.length && (side==='favorites' || (q && !group.toLowerCase().includes(q)) || (!group && !dragging))) return null
    const expanded = !!q || !collapsed.includes(group)
    return <details key={group} className="folder" data-group={group} open={expanded} data-over={group===over}
      onDragOver={e => {
        if (!dragging) return
        e.preventDefault(); e.dataTransfer.dropEffect='move'; setOver(group)
      }} onDragLeave={e => { if (!(e.relatedTarget instanceof Node) || !e.currentTarget.contains(e.relatedTarget)) setOver(undefined) }}
      onDrop={e => {
        e.preventDefault(); setDragging(''); setOver(undefined)
        if (!dragging || dragging !== e.dataTransfer.getData('application/x-weterm-session')) return
        const p = saved.find(s => s.id === dragging)
        if (p && p.group!==group) void save({...p,group})
      }}>
      <summary onClick={e => { e.preventDefault(); if (!q) toggleGroup(group) }} onContextMenu={e => openMenu(e,{group})}>
        <ChevronDown/><FolderClosed/><b>{group || '未分组'}</b><span>{entries.length}</span>
        <button className="group-menu" aria-label={'分组操作：'+(group||'未分组')} onClick={e => openMenu(e,{group})}><MoreHorizontal/></button>
      </summary>{entries.map(entry)}
    </details>
  }
  return <aside className="side-panel">
    <h2>{titles[side]}<div>
      {side==='history' && <button title="打开日志目录" aria-label="打开日志目录"
        onClick={() => void bridge.openSessionLogDirectory().catch(e => report(String(e)))}><FolderOpen/></button>}
      {side==='sessions' && <button onClick={() => startEdit({kind:'create',group:''})} title="新建分组" aria-label="新建分组"><FolderPlus/></button>}
      <button onClick={() => pick()} title="新建连接 (Ctrl+Shift+N)" aria-label="新建连接"><Plus/></button>
    </div></h2>
    <div className="filter"><Search/><input type="search" placeholder="搜索名称、地址或分组" aria-label="筛选会话" value={search} onChange={e => setSearch(e.target.value)}/>
      {search && <button aria-label="清空搜索" onClick={() => setSearch('')}><X/></button>}
    </div>
    <div className="side-scroll">
      {side === 'sessions' && <details open className="tree">
        <summary><ChevronDown/><Monitor/>当前会话<span>{live.length}</span></summary>
        {!live.length && <p>{q ? '无匹配会话' : '暂无活动会话'}</p>}
        {live.map(({id,managed}) => <button key={id} className="live-row" aria-current={id === active} title={tabName(id,meta[id])} onClick={() => select(id)}>
          <i className={`led ${meta[id]?.offline ? 'offline' : managed ? 'agent' : ''}`}/><TabLabel id={id} meta={meta[id]}/>
          {unread.has(id) ? <i className="dot"/> : <small>{meta[id]?.profile?.protocol.toUpperCase() || (managed ? 'MCP' : '')}</small>}
        </button>)}
      </details>}
      {side === 'history' ? <>
        {items.map(entry)}
        {!items.length && <p className="no-items">{q ? '无匹配记录' : '暂无连接记录'}</p>}
        {!!recent.length && <button className="clear-history" onClick={clear}><History/>清空记录</button>}
      </> : <details open className="tree">
        <summary><ChevronDown/>{side === 'favorites' ? <Star/> : <FolderClosed/>}{side === 'favorites' ? '收藏会话' : '已保存'}<span>{items.length}</span></summary>
        {!items.length && <p>{q ? '无匹配会话' : side === 'favorites' ? '点击会话旁的星标即可收藏' : '暂无已保存的会话'}</p>}
        {[...folders].map(([group,entries]) => folder(group,entries))}
      </details>}
    </div>
    {menu && <dialog className="session-menu" ref={popup} aria-label="会话管理菜单" onCancel={() => setMenu(undefined)}
      onContextMenu={e => e.preventDefault()} onClick={() => setMenu(undefined)}>{menuItems(menu)}</dialog>}
    {edit && <Dialog title={editTitles[edit.kind]} close={() => setEdit(undefined)}>
      <form className="session-edit" onSubmit={submitEdit}>
        {edit.kind==='dissolve' ? <p>删除「{edit.group}」分组？其中的会话将移到「未分组」。</p> : <>
          <label>{edit.kind==='move' ? '目标分组' : '名称'}<input value={value} list={edit.kind==='move' ? 'session-groups' : undefined}
            maxLength={edit.kind==='rename' ? 64 : 40} placeholder={edit.kind==='move' ? '留空表示未分组' : undefined} onChange={e => setValue(e.target.value)}/></label>
          {edit.kind==='move' && <datalist id="session-groups">{groups.map(g => <option key={g} value={g}/>)}</datalist>}
          {invalidGroup && <small>分组名称已存在</small>}
        </>}
        <div className="paste-actions"><button type="button" className="secondary" onClick={() => setEdit(undefined)}>取消</button>
          <button className="primary" disabled={saving || !!invalidGroup || (!name && edit.kind!=='move')}>{edit.kind==='dissolve' ? '删除分组' : '保存'}</button></div>
      </form>
    </Dialog>}
  </aside>
}
