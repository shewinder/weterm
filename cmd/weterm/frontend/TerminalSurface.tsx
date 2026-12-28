import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import type { Terminal } from '@xterm/xterm'
import { WeTermBridge as bridge } from './adapter'
import { Dialog } from './Tools'

type Props = {
  children: ReactNode
  terminal: () => Terminal | undefined
  active: boolean
  locked: boolean
  rightClickMenu: boolean
  warn: (message: string) => void
}

// Capture on the surface, before xterm handles clipboard and mouse events.
// Other inputs (search, FTP, etc.) retain their own native editing behavior.
export function TerminalSurface({children, terminal, active, locked, rightClickMenu, warn}: Props) {
  const [pending, setPending] = useState('')
  const [menu, setMenu] = useState<{x:number; y:number}>()
  const popup = useRef<HTMLDialogElement>(null)
  const generation = useRef(0)
  const copiedKey = useRef(false)
  useLayoutEffect(() => {
    setMenu(undefined)
    setPending('')
    return () => { ++generation.current }
  }, [active, locked])

  useLayoutEffect(() => {
    const el = popup.current
    if (!el || !menu) return
    el.showModal()
    el.style.left = `${Math.max(0, Math.min(menu.x, innerWidth - el.offsetWidth - 4))}px`
    el.style.top = `${Math.max(0, Math.min(menu.y, innerHeight - el.offsetHeight - 4))}px`
    return () => el.close()
  }, [menu])

  async function copy() {
    const term = terminal()
    const text = term?.getSelection()
    if (!active || !term || !text) return
    const token = ++generation.current
    try {
      await bridge.copyTerminalText(text)
      if (token === generation.current && term.getSelection() === text) term.clearSelection()
    } catch {
      if (token === generation.current) warn('复制失败，请重试')
    }
  }

  function send(text: string) {
    const term = terminal()
    if (!text || !active || locked || !term || term.options.disableStdin) return
    term.focus()
    term.paste(text)
  }

  async function paste(text?: string) {
    const term = terminal()
    if (!active || locked || !term || term.options.disableStdin || pending) return
    const token = ++generation.current
    try {
      const value = text ?? await bridge.readClipboardText()
      // A tab switch, handoff or newer request invalidates a delayed read.
      if (token !== generation.current || term.options.disableStdin || document.querySelector('dialog[open]')) return
      if (/[\r\n]/.test(value)) setPending(value)
      else send(value)
    } catch {
      if (token === generation.current) warn('无法读取剪贴板，请重试')
    }
  }

  function dismiss() {
    setPending('')
    setMenu(undefined)
    if (active) terminal()?.focus()
  }

  return <>
    <div className="surface"
      onMouseDownCapture={e => {
        if (e.button !== 2) return
        e.preventDefault()
        e.stopPropagation()
      }}
      onContextMenuCapture={e => {
        e.preventDefault()
        e.stopPropagation()
        if (!active) return
        const term = terminal()
        term?.focus()
        if (rightClickMenu || e.shiftKey || e.button !== 2) setMenu({x:e.clientX, y:e.clientY})
        else if (term?.hasSelection()) void copy()
        else void paste()
      }}
      onKeyDownCapture={e => {
        if (!e.ctrlKey || e.altKey || e.metaKey || e.nativeEvent.isComposing) return
        const key = e.key.toLowerCase()
        // Clearing the selection after copy must not turn key repeat into ETX.
        if (key === 'c' && !e.repeat) copiedKey.current = e.shiftKey || !!terminal()?.hasSelection()
        if (key !== 'v' && !(key === 'c' && (e.shiftKey || copiedKey.current))) return
        e.preventDefault()
        e.stopPropagation()
        if (e.repeat) return
        if (key === 'c') void copy()
        else void paste()
      }}
      onPasteCapture={e => {
        e.preventDefault()
        e.stopPropagation()
        void paste(e.clipboardData.getData('text/plain'))
      }}>
      {children}
    </div>
    {menu && active && <dialog className="term-menu" aria-label="终端菜单" ref={popup}
      onCancel={dismiss} onClick={e => { if (e.target === e.currentTarget) dismiss() }}>
      <button disabled={!terminal()?.hasSelection()} onClick={() => { dismiss(); void copy() }}>复制<kbd>Ctrl+Shift+C</kbd></button>
      <button disabled={locked} onClick={() => { dismiss(); void paste() }}>粘贴<kbd>Ctrl+Shift+V</kbd></button>
      <button onClick={() => { dismiss(); terminal()?.selectAll() }}>全选</button>
    </dialog>}
    {pending && active && !locked && <Dialog title="粘贴内容包含换行" close={dismiss}>
      <pre className="paste-preview">{pending}</pre>
      <div className="paste-actions">
        <button className="secondary" onClick={dismiss}>取消</button>
        <button className="primary" onClick={() => { dismiss(); send(pending) }}>确认粘贴</button>
      </div>
    </Dialog>}
  </>
}
