import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Check, ChevronDown, ChevronUp, Copy, Eraser, SquareTerminal } from 'lucide-react'
import { events, WeTermBridge as bridge, type QuickOutput, type QuickLogLine } from './adapter'
import './scriptOutput.css'

type Row = QuickLogLine & {key:number; run?:string}
type Output = { height:number; token:string; rows:Row[]; size:number; expanded:boolean; dropped:boolean; next:number }

function append(previous:Output|undefined, batch:QuickOutput):Output {
  const rows = previous?.rows.slice() ?? []
  let size = previous?.size ?? 0, next = previous?.next ?? 0
  const newRun = previous?.token !== batch.token
  for (const [index,line] of batch.lines.entries()) {
    size += line.text.length
    rows.push({...line,key:next++,run:newRun && index===0 ? batch.name : undefined})
  }
  let start = 0
  while (rows.length-start>500 || size>256*1024) size -= rows[start++].text.length
  return {height:previous?.height ?? 172,token:batch.token,rows:rows.slice(start),size,next,
    expanded:newRun || !!previous?.expanded, dropped:start>0 || !!previous?.dropped}
}

// Even when another tab is active or the quick bar is hidden, route by session ID.
export function ScriptOutput({active,ids}:{active:string;ids:readonly string[]}) {
  const [tabs,setTabs] = useState<Map<string,Output>>(() => new Map())
  const live = useRef(ids)
  useLayoutEffect(() => {
    live.current=ids
    if ([...tabs.keys()].some(id => !ids.includes(id))) {
      setTabs(old => new Map([...old].filter(([id]) => ids.includes(id))))
    }
  },[ids,tabs])
  useEffect(() => events.quickOutput.on(batch => {
    if (!live.current.includes(batch.id) || !batch.lines.length) return
    setTabs(old => new Map(old).set(batch.id,append(old.get(batch.id),batch)))
  }),[])
  const output=tabs.get(active)
  if (!output) return null
  function update(change:Partial<Output>) {
    setTabs(old => {
      const current=old.get(active)
      return current ? new Map(old).set(active,{...current,...change}) : old
    })
  }
  return <OutputPanel key={active} output={output} update={update}/>
}

const levels:Record<string,string>={log:'信息',warn:'警告',error:'错误'}
function OutputPanel({output,update}:{output:Output;update:(change:Partial<Output>)=>void}) {
  const {rows,expanded,dropped,height}=output
  const [copy,setCopy]=useState('复制')
  const panel=useRef<HTMLDivElement>(null)
  const body=useRef<HTMLDivElement>(null)
  const follow=useRef(true)
  const drag=useRef<{y:number;height:number}|undefined>(undefined)
  useLayoutEffect(() => {
    const el=body.current
    if (el && follow.current) el.scrollTop=el.scrollHeight
  },[rows,expanded,height])
  useEffect(() => {
    if (copy==='复制') return
    const timer=window.setTimeout(()=>setCopy('复制'),1600)
    return ()=>window.clearTimeout(timer)
  },[copy])
  async function copyAll() {
    try {
      await bridge.copyTerminalText(rows.map(row=>`${row.run ? '── '+row.run+' ──\n' : ''}${row.time} [${row.level}] ${row.text}`).join('\n'))
      setCopy('已复制')
    } catch {setCopy('复制失败')}
  }
  function resize(px:number) {
    const max=(panel.current?.parentElement?.clientHeight ?? 600)*0.55
    update({height:Math.round(Math.max(88,Math.min(max,px)))})
  }
  return <div className="script-output" ref={panel} role="region" aria-label="脚本输出" style={{height:expanded?height:30}}>
    {expanded && <div className="script-resizer" role="separator" tabIndex={0} aria-label="调整脚本输出高度" aria-orientation="horizontal"
      onPointerDown={e=>{
        if(e.button!==0)return
        e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId)
        drag.current={y:e.clientY,height:panel.current!.offsetHeight}
      }}
      onPointerMove={e=>{if(drag.current) resize(drag.current.height+drag.current.y-e.clientY)}}
      onLostPointerCapture={()=>{drag.current=undefined}}
      onKeyDown={e=>{if(e.key==='ArrowUp'||e.key==='ArrowDown'){e.preventDefault();resize(height+(e.key==='ArrowUp'?16:-16))}}}/>}
    <div className="script-toolbar">
      <button className="script-toggle" aria-expanded={expanded} onClick={()=>{follow.current=true;update({expanded:!expanded})}} title={expanded?'折叠脚本输出':'展开脚本输出'}>
        <SquareTerminal/>脚本输出{expanded?<ChevronDown/>:<ChevronUp/>}
      </button>
      <small>{dropped?'仅显示最近 ':''}{rows.length} 条</small>
      <div className="spacer"/>
      <button className="script-copy" disabled={!rows.length} onClick={()=>void copyAll()}>{copy==='已复制'?<Check/>:<Copy/>}{copy}</button>
      <button className="script-clear" disabled={!rows.length} onClick={()=>{follow.current=true;update({rows:[],size:0,dropped:false})}}><Eraser/>清空</button>
    </div>
    {expanded && <div className="script-lines" ref={body} tabIndex={0} onScroll={e=>{
      const el=e.currentTarget;follow.current=el.scrollHeight-el.clientHeight-el.scrollTop<12
    }}>
      {!rows.length && <small>暂无输出</small>}
      {rows.map(row=><div key={row.key}>
        {row.run && <div className="script-run">{row.run}</div>}
        <div className="script-row" data-level={row.level}>
          <time>{row.time}</time><span>{levels[row.level]}</span><span>{row.text}</span>
        </div>
      </div>)}
    </div>}
  </div>
}
