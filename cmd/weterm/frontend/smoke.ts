import type { Terminal } from '@xterm/xterm'
import { WeTermBridge as bridge, type Screen } from './adapter'
import { addRecent, currentProfile, defaults, loadLibrary, parseTarget, profile, restoreWorkspace, serialize } from './profiles'

function check(ok: boolean, label: string) {
  if (!ok) throw new Error(label)
}

async function wait(label: string, test: () => boolean | Promise<boolean>) {
  const end = Date.now() + 5500
  while (!(await test())) {
    if (Date.now() > end) throw new Error(`Timed out: ${label}`)
    await new Promise(done => setTimeout(done, 35))
  }
}

function click(selector: string) {
  const button = document.querySelector<HTMLButtonElement>(selector)
  if (!button || button.disabled) throw new Error(`Button unavailable: ${selector}`)
  button.click()
}

function input(selector: string, value: string) {
  const field = document.querySelector<HTMLInputElement>(selector)!
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(field,value)
  field.dispatchEvent(new Event('input', {bubbles:true}))
}

async function openSimulation() {
  click('.mcp-tool')
  await wait('MCP menu', () => !!document.querySelector('dialog[open] .new-simulation'))
  click('.new-simulation')
}

async function workspaceSmoke() {
  await wait('start page', () => !!document.querySelector('.connection-form'))
  check((await bridge.tabs()).length === 0, 'Unexpected startup tabs')
  check(!document.querySelector('.control, article'), 'Lab UI leaked into start page')
  await bridge.smokePreview('start')
  click('.advanced')
  await wait('backspace setting', () => !!document.querySelector('[aria-label="退格方式"]'))
  const backspace = document.querySelector<HTMLSelectElement>('[aria-label="退格方式"]')!
  check(backspace.value === 'DEL', 'Backspace default changed')
  backspace.value = 'BS'
  backspace.dispatchEvent(new Event('change', {bubbles:true}))
  await wait('backspace override', () => document.querySelector<HTMLSelectElement>('[aria-label="退格方式"]')?.value === 'BS')
  click('.advanced')
  click('.mcp-tool')
  const access = await bridge.getAgentAccess()
  const portField = '#mcp-port'
  const canApply = () => !!document.querySelector('.agent-port button:enabled')
  await wait('MCP port loaded', () => document.querySelector<HTMLInputElement>(portField)?.value === String(access.port))
  check(!canApply(), 'Unchanged port should not rebind')
  input(portField, '65536')
  await wait('MCP port validation', () => !!document.querySelector('#mcp-port:invalid') && !canApply())
  input(portField, access.port === 18765 ? '18766' : '18765')
  await wait('MCP port editable', canApply)
  click('dialog h3 button')
  await wait('MCP panel closed', () => !document.querySelector('dialog[open]'))
  const main = document.querySelector('main')!
  main.style.width = '764px'
  const form = document.querySelector('.connection-form')!
  check(form.scrollWidth <= form.clientWidth && main.scrollWidth <= main.clientWidth, 'Compact workspace overflow')
  main.style.width = ''
  click('.protocol button:last-child')
  await wait('SSH fields', () => document.querySelector<HTMLInputElement>('[name=port]')?.value === '22')
  input('[name=host]', 'edge.example.test')
  input('[name=username]', 'fixture')
  input('[name=password]', 'smoke-not-a-real-password')
  click('.advanced')
  await wait('profile settings', () => !!document.querySelector('[name=group]'))
  input('[name=group]', 'Office')
  input('[name=name]', 'Test edge')
  await wait('profile entry', () => document.querySelector<HTMLInputElement>('[name=name]')?.value === 'Test edge')
  click('.advanced')
  await wait('collapsed profile settings', () => !document.querySelector('[name=group]'))
  click('[value=save]')
  await wait('saved group', () => document.querySelector('.folder')?.textContent?.includes('Office') === true)
  check(document.querySelector('.advanced')?.getAttribute('aria-expanded') === 'false', 'Saving a session expanded profile settings')
  click('.entry-tools button:first-child')
  await wait('favorite', () => !!document.querySelector('.entry-tools [aria-pressed=true]'))
  click('.add')
  await wait('reset host', () => document.querySelector<HTMLInputElement>('[name=host]')?.value === '')
  click('[aria-label="我的收藏"]')
  await wait('favorites panel', () => document.querySelector('h2')?.textContent === '我的收藏')
  click('.row-main')
  await wait('restore profile', () => document.querySelector<HTMLInputElement>('[name=host]')?.value === 'edge.example.test')
  check(document.querySelector<HTMLSelectElement>('[aria-label="退格方式"]')?.value === 'BS', 'Missing saved backspace setting')
  check(document.querySelector<HTMLInputElement>('[name=username]')?.value === 'fixture', 'Missing saved SSH username')
  check(document.querySelector<HTMLInputElement>('[name=password]')?.value === '', 'Restored a password')
  click('[aria-label="会话管理"]')
  click('.add')
  const target = parseTarget('ssh://[2001:db8::1]:2222')
  check(target?.protocol === 'ssh' && target.port === 2222 && target.host === '2001:db8::1', 'IPv6 target')
  check(!parseTarget('host:65536') && !parseTarget('user:pass@host'), 'Invalid target')
  const secret = { ...profile({ id:'fixture', host:'test.local', username:'operator' }), password:'never-store-me' }
  const historyEntry = profile({ protocol:'ssh', host:'nas.test', username:'private-user', fingerprint:'private-fingerprint' })
  const ssh = profile({id:'ssh-fixture', protocol:'ssh', host:'edge.example.test', username:'fixture'})
  const encoded = serialize({saved:[secret,ssh],recent:addRecent([],historyEntry),prefs:defaults,groups:['Empty'],collapsed:['Empty']})
  const restored = loadLibrary(encoded)
  check(restored.groups[0]==='Empty' && restored.collapsed[0]==='Empty', 'Group persistence')
  check(!encoded.includes('never-store-me') && restored.saved[0].host === 'test.local', 'Profile persistence')
  check(restored.saved[0].username === 'operator', 'Telnet username lost')
  check(!currentProfile({...secret,host:'other.local'},restored.saved).id, 'Credential followed a changed host')
  check(!currentProfile({...secret,protocol:'ssh'},restored.saved).id, 'Credential followed a changed protocol')
  const legacy = JSON.stringify({saved:[{...secret,group:'Office'}],recent:[historyEntry],prefs:{font:19}})
  let removed = false, migrated = ''
  const remove = () => { removed = true }
  const failed = await restoreWorkspace('', () => legacy, async () => { throw Error('write failed') }, remove)
    .then(() => false, () => true)
  check(failed && !removed, 'Failed migration removed the legacy library')
  await restoreWorkspace('', () => legacy, async value => { migrated = value }, remove)
  const after = await restoreWorkspace(migrated, () => { throw Error('reimported old data') },bridge.saveWorkspace,remove)
  check(removed && !migrated.includes('never-store-me') && after.groups[0] === 'Office' && after.saved[0].id === 'fixture'
    && after.recent[0].host === historyEntry.host && after.prefs.font === 19, 'Legacy migration failed')
  check(restored.recent[0]?.host === 'nas.test' && restored.recent[0]?.username === 'private-user' && !restored.recent[0]?.fingerprint, 'Recent connections persist without host fingerprints')
  document.querySelector('[name=host]')!.dispatchEvent(new KeyboardEvent('keydown', {key:'k', ctrlKey:true, bubbles:true}))
  await wait('finder', () => !!document.querySelector('dialog[open] .finder input'))
  input('.finder input','ssh://edge.example.test:3022')
  await wait('SSH quick target', () => document.querySelector('.finder button')?.textContent?.includes('3022') === true)
  click('.finder button')
  await wait('prefill SSH connection', () => document.querySelector<HTMLInputElement>('[name=port]')?.value === '3022')
  click('.add')
  await wait('new Telnet connection', () => document.querySelector<HTMLInputElement>('[name=port]')?.value === '23')
  await telnetFormSmoke()
  await groupSmoke()
}

async function groupSmoke() {
  const row = '.folder[data-group="Office"] .row-main'
  const exists = (selector:string) => !!document.querySelector(selector)
  async function menu(selector:string, name:string) {
    document.querySelector(selector)!.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true}))
    await wait('menu '+name, () => exists('dialog.session-menu[open]'))
    const buttons = Array.from(document.querySelectorAll<HTMLButtonElement>('.session-menu button'))
    const command = buttons.find(button => button.textContent?.startsWith(name))
    check(!!command, 'Menu item missing: '+name)
    command!.click()
    await wait('menu dismissed', () => !exists('.session-menu'))
  }
  async function edit(name?:string) {
    await wait('group dialog', () => exists('dialog[open] .session-edit'))
    if (name) input('.session-edit input', name)
    await wait('save edit', () => exists('.session-edit .primary:enabled'))
    click('.session-edit .primary')
    await wait('edit applied', () => !exists('.session-edit'))
  }
  click('[aria-label="新建分组"]')
  await edit('Lab')
  const lab = '.folder[data-group="Lab"]'
  check(exists(lab) && !exists(lab+' .entry'),'Missing empty group')
  await menu(row,'复制会话')
  await wait('duplicate session', () => document.querySelectorAll(row).length===2)
  const copy = '.row-main[title*="副本"]'
  document.querySelector(copy)!.dispatchEvent(new KeyboardEvent('keydown',{key:'F2',bubbles:true}))
  await edit('Spare')
  const spare = '.row-main[title*="Spare"]'
  await menu(spare,'移动到分组')
  await edit('Lab')
  check(exists(lab+' '+spare),'Move to group failed')
  click(lab+' summary')
  await wait('collapse group', () => exists(lab+':not([open])'))
  click(lab+' summary')
  await wait('expand group', () => exists(lab+'[open]'))
  await menu(lab+' summary','重命名分组')
  await edit('Rack')
  const rack = '.folder[data-group="Rack"]'
  check(exists(rack+' '+spare),'Group rename lost session')
  const dataTransfer = new DataTransfer()
  document.querySelector(spare)!.dispatchEvent(new DragEvent('dragstart',{bubbles:true,dataTransfer}))
  await wait('drag ungrouped target', () => exists('.folder[data-group=""]'))
  document.querySelector('.folder[data-group="Office"]')!.dispatchEvent(new DragEvent('drop',{bubbles:true,dataTransfer}))
  await wait('drag into Office', () => document.querySelectorAll(row).length===2)
  await menu(spare,'移动到分组')
  await edit('Rack')
  await menu(rack+' summary','删除分组')
  await edit()
  check(!exists(rack) && exists('.folder[data-group=""] '+spare),'Group delete removed a session')
  await menu(spare,'删除')
  await wait('delete duplicate', () => exists('dialog[open] .danger'))
  click('dialog .danger')
  await wait('original retained', () => !exists(spare) && document.querySelectorAll(row).length===1)
}

// Stub only the storage and dial boundaries in the isolated WebView. The
// real Windows store and Telnet transport are tested separately on loopback.
async function telnetFormSmoke() {
  const {saveCredential, loadCredential, deleteCredential, connectManual} = bridge
  const vault = new Map<string,string>()
  let connected = false
  Object.assign(bridge, {
    saveCredential: async (id:string, value:string) => { vault.set(id,value) },
    loadCredential: async (id:string) => vault.get(id) ?? '',
    deleteCredential: async (id:string) => { vault.delete(id) },
    connectManual: async (o: Parameters<typeof connectManual>[0]) => {
      connected = o.host === 'telnet.example.test' && o.protocol === 'telnet' && o.username === 'fixture' && o.password === 'test-only'
      return 'net-form-test'
    }
  })
  try {
    input('[name=host]', 'telnet.example.test')
    input('[name=username]', 'fixture')
    input('[name=password]', 'test-only')
    click('.save-password input')
    click('[value=save]')
    await wait('saved Telnet password', () => vault.size === 1 && !!document.querySelector('.save-password span'))
    click('.add')
    const entry = '.row-main[title*="telnet.example.test"]'
    await wait('saved Telnet entry', () => !!document.querySelector(entry))
    click(entry)
    await wait('Telnet password restored', () => document.querySelector<HTMLInputElement>('[name=password]')?.value === 'test-only')
    document.querySelector(entry)!.dispatchEvent(new MouseEvent('dblclick', {bubbles:true}))
    await wait('Telnet quick login', () => connected && !!document.querySelector('.connection-form fieldset:enabled'))
    click('.save-password input')
    click('[value=save]')
    await wait('forgotten Telnet password', () => vault.size === 0 && !!document.querySelector('[value=save]:enabled'))
    click('.entry:has(.row-main[title*="telnet.example.test"]) [aria-label="删除会话配置"]')
    await wait('delete Telnet entry', () => !!document.querySelector('dialog[open] .danger'))
    click('dialog .danger')
    await wait('Telnet entry removed', () => !document.querySelector(entry))
  } finally {
    Object.assign(bridge, {saveCredential,loadCredential,deleteCredential,connectManual})
  }
}

async function screen(id: string, label: string, condition: (v: Screen) => boolean) {
  await wait(`${id} ${label}`, async () => {
    const v = await bridge.smokeScreen(id)
    if (!v.rows) return false
    check(!v.alternate && !/[\x1b\r]/.test(v.screen), 'Unexpected grid or control character')
    const prompt = id + '> '
    return v.screen.split('\n')[v.cursor_y] === prompt && v.cursor_x === prompt.length && condition(v)
  })
}

function ctrl(term: Terminal, key: string, shiftKey = false, repeat = false) {
  const event = new KeyboardEvent('keydown', {key, ctrlKey:true, shiftKey, repeat, bubbles:true, cancelable:true})
  Object.defineProperty(event, 'keyCode', {value:key.toUpperCase().charCodeAt(0)})
  term.textarea!.dispatchEvent(event)
}

// Exercise the actual xterm keyboard and paste paths without reading or
// replacing anything on the user's Windows clipboard.
async function shortcutSmoke(term: Terminal) {
  const {readClipboardText, copyTerminalText} = bridge
  let clipboard = ''
  Object.assign(bridge, {
    readClipboardText: async () => clipboard,
    copyTerminalText: async (text: string) => { clipboard = text }
  })
  const sent: string[] = []
  const listener = term.onData(s => sent.push(s))
  const right = (shiftKey = false) => {
    const target = term.element!.querySelector('.xterm-screen')!
    for (const type of ['mousedown','mouseup','contextmenu']) {
      target.dispatchEvent(new MouseEvent(type, {button:2, bubbles:true, cancelable:true, shiftKey}))
    }
  }
  try {
    term.focus()
    for (const key of ['k','b','n','f']) ctrl(term,key)
    check(sent.join('') === '\x0b\x02\x0e\x06', 'Device control letters intercepted')
    ctrl(term,'k',true)
    await wait('shifted connection search', () => !!document.querySelector('dialog[open] .finder input'))
    click('dialog h3 button')
    await wait('terminal focus after search', () => document.activeElement === term.textarea)
    sent.length = 0
    for (const copy of [() => right(), () => ctrl(term,'c',true), () => ctrl(term,'c')]) {
      clipboard = ''
      term.select(0,0,6)
      const expected = term.getSelection()
      check(!!expected, 'No test selection')
      copy()
      await wait('terminal copy', () => clipboard === expected && !term.hasSelection())
    }
    ctrl(term,'c',false,true)
    ctrl(term,'c',true)
    check(!sent.length, 'Copy sent data')
    ctrl(term,'c')
    check(sent.join('') === '\x03', 'Missing terminal interrupt')
    sent.length = 0
    clipboard = 'echo '
    right()
    await wait('right click paste', () => sent.join('') === 'echo ')
    clipboard = 'one'
    ctrl(term,'v')
    await wait('Ctrl+V paste', () => sent.join('') === 'echo one')
    clipboard = '\r\necho two\n'
    ctrl(term,'v',true)
    await wait('multiline confirmation', () => !!document.querySelector('dialog[open] .paste-preview'))
    check(sent.join('') === 'echo one', 'Paste leaked before confirmation')
    click('.paste-actions .secondary')
    await wait('paste cancellation', () => !document.querySelector('dialog[open]') && document.activeElement === term.textarea)
    check(sent.join('') === 'echo one', 'Cancelled paste sent data')
    const data = new DataTransfer()
    data.setData('text/plain', clipboard)
    term.textarea!.dispatchEvent(new ClipboardEvent('paste', {clipboardData:data, bubbles:true, cancelable:true}))
    await wait('native paste confirmation', () => !!document.querySelector('.paste-actions .primary'))
    click('.paste-actions .primary')
    await wait('paste confirmed once', () => sent.join('') === 'echo one\recho two\r')
    right(true)
    await wait('terminal menu', () => !!document.querySelector('.term-menu[open]'))
    click('.term-menu button:last-child')
    await wait('select all from menu', () => term.hasSelection())
    term.clearSelection()
    clipboard = 'echo from-menu\n'
    right(true)
    await wait('menu paste available', () => !!document.querySelector('.term-menu[open] button:nth-child(2):enabled'))
    click('.term-menu button:nth-child(2)')
    await wait('trailing newline confirmation', () => !!document.querySelector('dialog[open] .paste-preview'))
    click('.paste-actions .secondary')
    await wait('menu paste cancelled', () => !document.querySelector('dialog[open]'))
  } finally {
    listener.dispose()
    Object.assign(bridge, {readClipboardText,copyTerminalText})
  }
}

// Drive xterm input and real tab buttons; assertions read Go's published copy.
export async function runSmoke(terminals: Map<string, Terminal>) {
  await workspaceSmoke()
  await openSimulation()
  const a = 'lab-01', b = 'lab-02'
  const active = (id: string) => !!document.querySelector(`[data-pane="${id}"]:not([inert])`)
  const focused = (id: string) => terminals.get(id)?.textarea === document.activeElement
  await screen(a, 'initial prompt', v => v.screen.includes('local simulator'))
  const first = terminals.get(a)!
  click('.row-main')
  await wait('sidebar selection without leaving terminal', () => active(a) && !!document.querySelector('.entry[data-selected=true]'))
  check(!document.querySelector('article'), 'Diagnostics enabled by default')
  click('.collapse')
  await wait('collapse sidebar', () => !document.querySelector('.side-panel'))
  click('.collapse')
  await wait('restore sidebar', () => !!document.querySelector('.side-panel'))
  await shortcutSmoke(first)
  ctrl(first,'f',true)
  await wait('terminal search', () => !!document.querySelector('.term-search input'))
  input('.term-search input','simulator')
  await wait('match in xterm buffer', () => first.getSelection() === 'simulator')
  click('.term-search button:last-child')
  await wait('focus after search', () => focused(a))
  for (const [key, expected] of [['+',16],['0',15]] as const) {
    first.textarea!.dispatchEvent(new KeyboardEvent('keydown', {key, ctrlKey:true, bubbles:true}))
    await wait('font resize', () => first.options.fontSize === expected)
  }
  check(terminals.get(a) === first, 'Appearance changes remounted the terminal')
  await bridge.smokePreview('session')
  const action = (name: string) => '[data-action="' + name + '"]'
  const enabled = (name: string) => !!document.querySelector(action(name) + ':enabled')
  first.input('echo handoff\r')
  await screen(a, 'prior manual input', v => v.screen.includes('\nhandoff\n'))
  await wait('simulated client', () => !!document.querySelector('.control select:enabled'))
  const choice = document.querySelector<HTMLSelectElement>('.control select')!
  choice.selectedIndex = 1
  choice.dispatchEvent(new Event('change', {bubbles:true}))
  await wait('offer enabled', () => enabled('offer'))
  const {readClipboardText} = bridge
  let resolvePaste!: (value:string) => void
  const delayed = new Promise<string>(resolve => { resolvePaste = resolve })
  let reads = 0
  const sent: string[] = []
  const listener = first.onData(s => sent.push(s))
  Object.assign(bridge, { readClipboardText: () => { ++reads; return delayed } })
  try {
    ctrl(first,'v')
    click(action('offer'))
    await wait('offered', () => enabled('recall') && !!first.options.disableStdin)
    ctrl(first,'v')
    resolvePaste('late input\n')
    await delayed
    check(reads === 1 && !sent.length && !document.querySelector('.paste-preview'), 'Paste crossed MCP handoff')
  } finally {
    Object.assign(bridge, { readClipboardText })
    listener.dispose()
  }
  await bridge.smokeClaim(a)
  // Trigger a desktop refresh using the same control path as the live event.
  await wait('client claimed', () => enabled('pause'))
  click(action('pause'))
  await wait('paused', () => enabled('resume'))
  click(action('resume'))
  await wait('resumed', () => enabled('pause'))
  click(action('recall'))
  await wait('manual control', () => !first.options.disableStdin && !!document.querySelector('.control select:enabled'))
  check(terminals.get(a) === first, 'Terminal remounted on recall')
  await screen(a, 'history after recall', v => v.screen.includes('\nhandoff\n'))
  first.input('clear\r')
  await screen(a, 'clear', v => v.cursor_y === 0 && v.screen.replace(/\n+$/, '') === 'lab-01> ')
  first.input('echo 你好x\x7f\r')
  await screen(a, 'backspace', v => v.cursor_y === 2 && v.screen.startsWith('lab-01> echo 你好\n你好\n'))
  first.input('status\r')
  await screen(a, 'ANSI', v => v.screen.includes('link  UP') && v.screen.includes('中文回显正常'))
  first.input('echo scroll\r'.repeat(first.rows + 1) + 'echo last\r')
  await screen(a, 'scroll', v => v.cursor_y === v.rows - 1 && v.screen.split('\n')[v.rows - 2] === 'last' && !v.screen.includes('中文回显正常'))
  first.input('progress\r')
  await openSimulation()
  await screen(b, 'second prompt', v => active(b) && v.screen.includes('local simulator'))
  terminals.get(b)!.input('echo isolated\r')
  await screen(b, 'independent input', v => v.screen.includes('\nisolated\n'))
  const before = await bridge.smokeScreen(b)
  await screen(a, 'background progress', v => v.screen.includes('Progress 100%\nDone\n') && v.screen.split('Progress ').length === 2 && !v.screen.includes('isolated'))
  const after = await bridge.smokeScreen(b)
  check(active(b) && focused(b) && before.screen === after.screen && before.revision === after.revision, 'Background session interfered')
  check(!!document.querySelector('[data-tab="lab-01"] .dot'), 'Missing unread indicator')
  let finishRead!: (value:string) => void
  const background = new Promise<string>(resolve => { finishRead = resolve })
  Object.assign(bridge, {readClipboardText: () => background})
  try {
    ctrl(terminals.get(b)!,'v',true)
    click('[data-tab="lab-01"]')
    await wait('restore first tab', () => active(a) && !document.querySelector('[data-tab="lab-01"] .dot'))
    finishRead('wrong tab')
    await background
    check((await bridge.smokeScreen(b)).revision === before.revision, 'Paste crossed a tab switch')
  } finally { Object.assign(bridge, {readClipboardText}) }
  check(terminals.get(a) === first, 'Tab remounted on activation')
  click('[data-close="lab-02"]')
  await wait('close background', () => active(a) && !terminals.has(b))
  await openSimulation()
  await screen('lab-03', 'third prompt', () => active('lab-03'))
  click('[data-close="lab-03"]')
  await wait('focus neighbor', () => active(a) && focused(a) && !terminals.has('lab-03'))
  click('[data-close="lab-01"]')
  await wait('close last tab', () => terminals.size === 0 && !!document.querySelector('.connection-form'))
  check((await bridge.listSessions()).length === 0, 'Go sessions leaked')
  await openSimulation()
  await screen('lab-04', 'fresh tab', v => active('lab-04') && !v.screen.includes('Done'))

  click('.ftp-toggle')
  await wait('loopback option', () => !!document.querySelector('.ftp select option[value="127.0.0.1"]'))
  check(!!document.querySelector('.ftp select option[value="0.0.0.0"]'), 'FTP wildcard bind option missing')
  await bridge.smokePreview('ftp')
  const ip = document.querySelector<HTMLSelectElement>('.ftp select')!
  ip.value = '127.0.0.1'
  ip.dispatchEvent(new Event('change', { bubbles: true }))
  check(!document.querySelector<HTMLInputElement>('.ftp input[type="checkbox"]')?.checked, 'FTP must default to read-only')
  click('.ftp input[readonly] + button')
  await wait('FTP fixture folder', () => !!document.querySelector('.ftp .connect:enabled'))
  click('.ftp .connect')
  await wait('FTP start', () => !!document.querySelector('.ftp-stop:enabled'))
  const ftp = await bridge.ftpStatus()
  check(ftp.running && ftp.config.ip === '127.0.0.1' && !ftp.config.upload, 'Wrong FTP configuration')
  click('.ftp-heading button')
  await wait('FTP background indicator', () => !!document.querySelector('.ftp-toggle[data-running="true"][aria-expanded="false"]'))
  click('.ftp-toggle')
  await wait('FTP reopened', () => !!document.querySelector('.ftp-stop:enabled'))
  click('.ftp-stop')
  await wait('FTP shutdown', () => !!document.querySelector('.ftp-toggle[data-running="false"]'))
  check(!(await bridge.ftpPassword()), 'FTP password not cleared')
  click('.ftp-heading button')
  click('.entry-tools [aria-label="删除会话配置"]')
  await wait('delete confirmation', () => !!document.querySelector('dialog[open] .danger'))
  click('dialog .danger')
  await wait('profile deleted without closing terminal', () => !document.querySelector('.entry') && active('lab-04'))

  const operator = async (targeted: boolean) => {
    await wait('loopback tab', () => !!document.querySelector('[data-tab="net-fixture"]'))
    click('[data-tab="net-fixture"]')
    if (targeted) {
      await wait('real transport recipient', () => !!document.querySelector('.control select option[value^="HTTP-"]'))
      const peer = document.querySelector<HTMLSelectElement>('.control select')!
      peer.selectedIndex = 1
      peer.dispatchEvent(new Event('change', {bubbles:true}))
    }
    await wait('offer live tab', () => enabled('offer'))
    click(action('offer'))
    await wait('automatic input mode', () => document.querySelector('[data-pane="net-fixture"] nav small')?.textContent === '完全托管')
    check(terminals.get('net-fixture')?.options.disableStdin === true, 'Manual input not held during full control')
  }
  for (const targeted of [true, false]) {
    await Promise.all([bridge.smokeDevice(targeted ? 'targeted' : 'pre-offer'), operator(targeted)])
    if (!targeted) {
      await wait('automatic offer restored', () => enabled('recall') && document.querySelector('.control [aria-live]')?.textContent === '完全托管 · 等待接管')
      click(action('recall'))
    }
    await wait('device released', () => terminals.get('net-fixture')?.options.disableStdin === false)
    click('[data-close="net-fixture"]')
    await wait('device cleanup', () => !terminals.has('net-fixture'))
  }
  const opened = bridge.smokeDevice('open')
  await wait('agent tab with device address', () => document.querySelector('[data-tab^="net-"] span')?.textContent === '127.0.0.1')
  await opened
  await wait('agent closed tab', () => !document.querySelector('[data-tab^="net-"]'))
}
