import { useEffect, useRef, useState, type DragEvent } from 'react'
import { ArrowDownToLine } from 'lucide-react'
import { onFileDrop } from 'mygo-runtime'
import { events, WeTermBridge as bridge } from './adapter'
import { Dialog } from './Tools'

type Policy = 'replace' | 'skip' | 'cancel'
type Decision = { policy: Policy; all: boolean }
type Conflict = { name: string; resolve: (choice: Decision) => void }
type Props = {
  folder: string
  enabled: boolean
  setDirectory: (path: string) => void
  run: (action: () => Promise<void>) => Promise<void>
  finish: (message: string, error: string) => void
}

function ConflictDialog({conflict}: {conflict: Conflict}) {
  const [all,setAll] = useState(false)
  const decide = (policy: Policy) => conflict.resolve({policy, all})
  return <Dialog title="文件已存在" close={() => decide('cancel')}>
    <p>共享目录中已有「{conflict.name}」，要覆盖吗？</p>
    <label><input type="checkbox" checked={all} onChange={e => setAll(e.target.checked)}/> 应用于本批次后续同名文件</label>
    <div className="paste-actions">
      <button onClick={() => decide('cancel')}>取消剩余</button>
      <button className="secondary" onClick={() => decide('skip')}>跳过</button>
      <button className="danger" onClick={() => decide('replace')}>覆盖</button>
    </div>
  </Dialog>
}

export function useFtpDrop({folder,enabled,setDirectory,run,finish}: Props) {
  const [rect,setRect] = useState<DOMRect>()
  const [progress,setProgress] = useState<{name:string; index:number; count:number; percent:number}>()
  const [conflict,setConflict] = useState<Conflict>()
  const importing = useRef(false)

  async function addFiles(paths: string[]) {
    const dir = folder || await bridge.chooseFTPDirectory()
    if (!dir) return
    if (!folder) setDirectory(dir)
    let copied = 0, skipped = 0, failed = 0, failure = ''
    let policy = 'ask'
    for (const [index,path] of paths.entries()) {
      const name = path.split(/[\\/]/).pop() || path
      const update = (percent:number) => setProgress({name,index:index+1,count:paths.length,percent})
      update(0)
      const off = events.ftpImportProgress.on(({bytes,total}) => update(total ? Math.floor(100*bytes/total) : 100))
      try {
        let result = await bridge.importFTPFile(dir, path, policy)
        if (result === 'exists') {
          const decision = await new Promise<Decision>(resolve => setConflict({name,resolve}))
          setConflict(undefined)
          if (decision.policy === 'cancel') { skipped += paths.length - index; break }
          if (decision.all) policy = decision.policy
          if (decision.policy === 'skip') { skipped++; continue }
          result = await bridge.importFTPFile(dir, path, 'replace')
        }
        if (result === 'copied') copied++
        else if (result === 'skipped') skipped++
        else throw Error('目标文件已变化，请重新拖入')
      } catch (e) {
        failed++
        failure ||= `${name}：${String(e)}`
      } finally { off() }
    }
    finish([`已添加 ${copied} 个文件`, skipped && `跳过 ${skipped} 个`, failed && `失败 ${failed} 个`].filter(Boolean).join(' · '), failure)
  }

  useEffect(() => {
    if (!enabled) { setRect(undefined); return }
    // MyGo supplies native paths and viewport coordinates. A DOM drop alone
    // is not a source of filesystem paths and must not trigger a second copy.
    return onFileDrop(({paths,x,y}) => {
      setRect(undefined)
      if (importing.current || !paths.length || !document.elementFromPoint(x,y)?.closest('.ftp')) return
      importing.current = true
      void run(() => addFiles(paths)).finally(() => {
        importing.current = false
        setProgress(undefined)
      })
    })
  }, [enabled, folder])

  function drag(e: DragEvent<HTMLDivElement>) {
    if (!e.dataTransfer.types.includes('Files')) return
    e.preventDefault()
    e.dataTransfer.dropEffect = enabled ? 'copy' : 'none'
    if (enabled && !rect) setRect(e.currentTarget.getBoundingClientRect())
  }
  return {
    handlers: {
      onDragEnter:drag, onDragOver:drag,
      onDragLeave(e: DragEvent<HTMLDivElement>) {
        if (!(e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget))) setRect(undefined)
      },
      onDrop(e: DragEvent<HTMLDivElement>) {
        if (e.dataTransfer.types.includes('Files')) e.preventDefault()
        setRect(undefined)
      },
    },
    overlay: rect && <div className="ftp-drop" style={{left:rect.left,top:rect.top,width:rect.width,height:rect.height}}>
      <ArrowDownToLine/><strong>松开以添加文件</strong><small>{folder || '选择共享目录'}</small>
    </div>,
    feedback: <>
      {conflict && <ConflictDialog key={progress?.index} conflict={conflict}/>}
      {progress && <div className="ftp-import" role="status">
        <div>{progress.index}/{progress.count} · {progress.name} · {progress.percent}%</div>
        <progress max={100} value={progress.percent}/>
      </div>}
    </>,
  }
}
