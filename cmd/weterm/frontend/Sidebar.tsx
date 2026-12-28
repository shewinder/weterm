import { useState } from 'react'
import { ChevronDown, FolderClosed, History, Monitor, Pencil, Plus, Search, Star, Terminal, Trash2, X } from 'lucide-react'
import { endpoint, label, matches, type Profile } from './profiles'
import type { Tab } from './adapter'

export type Side = 'sessions' | 'favorites' | 'history'
export type TabMeta = { profile?: Profile; offline?: boolean }
export const tabName = (id: string, meta?: TabMeta) => meta?.profile ? label(meta.profile) : id

type Props = {
  side: Side
  tabs: Tab[]
  active: string
  meta: Record<string, TabMeta>
  unread: Set<string>
  saved: Profile[]
  recent: Profile[]
  select: (id: string) => void
  pick: (item?: Profile) => void
  quick: (item: Profile) => void
  save: (item: Profile) => boolean
  remove: (item: Profile) => void
  clear: () => void
}
export function Sidebar({ side, tabs, active, meta, unread, saved, recent, select, pick, quick, save, remove, clear }: Props) {
  const [search, setSearch] = useState('')
  const q = search.trim().toLowerCase()
  const items = (side === 'history' ? recent : saved).filter(p => matches(p, q) && (side !== 'favorites' || p.favorite))
  const live = tabs.filter(({ id }) => {
    const p = meta[id]?.profile
    return p ? matches(p, q) : id.includes(q)
  })
  const groups = new Map<string, Profile[]>()
  for (const item of items) {
    const key = item.group || '未分组'
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key)!.push(item)
  }
  const titles = { sessions: '会话管理', favorites: '我的收藏', history: '最近连接' }
  function entry(p: Profile) {
    return <div className="entry" key={p.id || p.protocol + endpoint(p)}>
      <button className="row-main" onClick={() => pick(p)} onDoubleClick={() => quick(p)} title={`单击载入，双击连接 · ${label(p)} · ${endpoint(p)}`}>
        <Terminal/><span>{label(p)}<small>{p.protocol.toUpperCase()} · {endpoint(p)}</small></span>
      </button>
      {p.id && side !== 'history' && <div className="entry-tools">
        <button title={p.favorite ? '取消收藏' : '收藏'} aria-label={p.favorite ? '取消收藏' : '收藏'} aria-pressed={p.favorite} onClick={() => save({...p,favorite:!p.favorite})}><Star/></button>
        <button title="编辑" aria-label="编辑" onClick={() => pick(p)}><Pencil/></button>
        <button title="删除会话配置" aria-label="删除会话配置" onClick={() => remove(p)}><Trash2/></button>
      </div>}
    </div>
  }
  return <aside className="side-panel">
    <h2>{titles[side]}<button onClick={() => pick()} title="新建连接 (Ctrl+Shift+N)" aria-label="新建连接"><Plus/></button></h2>
    <div className="filter"><Search/><input type="search" placeholder="搜索名称、地址或分组" aria-label="筛选会话" value={search} onChange={e => setSearch(e.target.value)}/>
      {search && <button aria-label="清空搜索" onClick={() => setSearch('')}><X/></button>}
    </div>
    <div className="side-scroll">
      {side === 'sessions' && <details open className="tree">
        <summary><ChevronDown/><Monitor/>当前会话<span>{live.length}</span></summary>
        {!live.length && <p>{q ? '无匹配会话' : '暂无活动会话'}</p>}
        {live.map(({id,managed}) => <button key={id} className="live-row" aria-current={id === active} title={tabName(id,meta[id])} onClick={() => select(id)}>
          <i className={`led ${meta[id]?.offline ? 'offline' : managed ? 'agent' : ''}`}/><span>{tabName(id,meta[id])}</span>
          {unread.has(id) ? <i className="dot"/> : <small>{meta[id]?.profile?.protocol.toUpperCase() || (managed ? 'MCP' : '模拟')}</small>}
        </button>)}
      </details>}
      {side === 'history' ? <>
        {items.map(entry)}
        {!items.length && <p className="no-items">{q ? '无匹配记录' : '暂无连接记录'}</p>}
        {!!recent.length && <button className="clear-history" onClick={clear}><History/>清空记录</button>}
      </> : <details open className="tree">
        <summary><ChevronDown/>{side === 'favorites' ? <Star/> : <FolderClosed/>}{side === 'favorites' ? '收藏会话' : '已保存'}<span>{items.length}</span></summary>
        {!items.length && <p>{q ? '无匹配会话' : side === 'favorites' ? '点击会话旁的星标即可收藏' : '暂无已保存的会话'}</p>}
        {[...groups].map(([group, entries]) => <details open className="folder" key={group}>
          <summary><ChevronDown/><FolderClosed/>{group}</summary>{entries.map(entry)}
        </details>)}
      </details>}
    </div>
  </aside>
}
