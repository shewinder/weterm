import type {Terminal} from '@xterm/xterm'
import type {Screen} from './adapter'

// Use buffer cells instead of DOM text or screenshots. Keep blank rows and
// the cursor's padding, but do not serialize unused trailing cells elsewhere.
export function captureScreen(term:Terminal,revision:number):Screen {
  const buffer=term.buffer.active
  const lines=Array.from({length:term.rows},(_,row)=>{
    const line=buffer.getLine(buffer.baseY+row)
    if(!line)return ''
    const text=line.translateToString(true)
    if(row!==buffer.cursorY)return text
    const prefix=line.translateToString(false,0,buffer.cursorX)
    return prefix.length>text.length?prefix:text
  })
  return {revision,cols:term.cols,rows:term.rows,cursor_x:buffer.cursorX,
    cursor_y:buffer.cursorY,alternate:buffer.type==='alternate',screen:lines.join('\n')}
}
