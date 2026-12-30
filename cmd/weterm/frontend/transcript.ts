import type { IBuffer, IMarker, Terminal } from '@xterm/xterm'

// A physical row ending in a soft wrap is part of the same logical line.
function rows(buffer:IBuffer, start:number, end:number) {
  const parts:string[] = []
  for (let i=start; i<end; i++) {
    const wrapped = buffer.getLine(i+1)?.isWrapped
    parts.push(buffer.getLine(i)?.translateToString(!wrapped) ?? '')
    if (!wrapped) parts.push('\r\n')
  }
  return parts.join('')
}

// Use xterm's rendered cells, never raw input or a diff based on matching text:
// a test can legitimately print thousands of identical lines. Markers move with
// reflow and circular buffer trims. Only the live viewport remains editable.
export function startTranscript(term:Terminal) {
  let marker:IMarker | undefined
  let completed = ''
  function mark(row:number) {
    marker?.dispose()
    const b = term.buffer.normal
    marker = term.registerMarker(row - b.baseY - b.cursorY)
  }
  mark(term.buffer.normal.baseY)

  function drain(batch=false) {
    const b = term.buffer.active
    if (b.type !== 'normal') return
    const first = marker?.line ?? -1
    if (first < 0) { mark(b.baseY); return }
    if (first >= b.baseY || (batch && b.baseY-first < 128)) return
    completed += rows(b,first,b.baseY)
    mark(b.baseY)
  }
  function viewport() {
    const b = term.buffer.active
    const first = b.type === 'normal' ? Math.max(b.baseY,marker?.line ?? 0) : 0
    // Avoid filling short logs with empty rows below the cursor.
    let end = b.length
    while (end > first && !b.getLine(end-1)?.translateToString(true)) end--
    const text = rows(b,first,end)
    return end > b.baseY+b.cursorY ? text.replace(/\r\n$/, '') : text
  }
  function checkpoint() {
    drain()
    const text = viewport()
    if (text) completed += text.endsWith('\r\n') ? text : text+'\r\n'
    return false // allow xterm to handle the escape sequence normally
  }
  const handlers = [
    // A single write can exceed the entire scrollback capacity.
    term.onScroll(() => drain(true)),
    term.parser.registerCsiHandler({final:'J'}, ([mode]) => {
      const b = term.buffer.active
      if (mode === 3) drain()
      if (mode === 2 || (mode === 0 && !b.cursorX && !b.cursorY)) {
        checkpoint()
        if (b.type === 'normal') mark(b.baseY)
      }
      return false
    }),
    term.parser.registerEscHandler({final:'c'}, checkpoint),
    // Freeze normal output before a full-screen program replaces it; retain
    // the final alternate screen before xterm discards its cells.
    term.parser.registerCsiHandler({prefix:'?',final:'h'}, params => {
      const b = term.buffer.active
      if (b.type === 'normal' && params.some(p => p===47 || p===1047 || p===1049)) {
        checkpoint()
        mark(b.baseY+b.cursorY)
      }
      return false
    }),
    term.parser.registerCsiHandler({prefix:'?',final:'l'}, params => {
      if (term.buffer.active.type === 'alternate' && params.some(p => p===47 || p===1047 || p===1049)) checkpoint()
      return false
    }),
  ]
  return {
    take(finish=false) {
      if (finish) checkpoint()
      else drain()
      const frame = {completed, screen:finish ? '' : viewport()}
      completed = ''
      return frame
    },
    dispose() {
      for (const handler of handlers) handler.dispose()
      marker?.dispose()
    },
  }
}
