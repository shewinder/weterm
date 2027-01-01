import { Terminal } from '@xterm/xterm'
import { startTranscript } from './transcript'
import { WeTermBridge as bridge, type Screen } from './adapter'
import { addRecent, currentProfile, defaults, loadLibrary, parseTarget, profile, rememberedLogin, restoreWorkspace, serialize } from './profiles'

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
  const field = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(selector)!
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value')!.set!.call(field,value)
  field.dispatchEvent(new Event('input', {bubbles:true}))
}

function choose(selector: string, value: string) {
  const field = document.querySelector<HTMLSelectElement>(selector)
  if (!field) throw new Error(`Missing select: ${selector}`)
  field.value = value
  check(field.value === value, 'Missing option: '+value)
  field.dispatchEvent(new Event('change', {bubbles:true}))
}

const preset = 'select[aria-label="终端方案"]'
const terminalGrid = '.connection-form .terminal-parameter-grid'
async function customize() {
  await wait('terminal selector enabled', () => !!document.querySelector(preset+':enabled'))
  if (document.querySelector<HTMLSelectElement>(preset)!.value !== ':custom') choose(preset, ':custom')
  else if (!document.querySelector(terminalGrid)) click('.toggle-custom')
  await wait('custom terminal fields', () => !!document.querySelector(terminalGrid))
}

async function presetSmoke() {
  const exists = (selector:string) => !!document.querySelector(selector)
  const edit = '.preset-editor '
  click('[aria-label="设置"]')
  await wait('settings', () => exists('.settings button'))
  const auto = document.querySelector<HTMLInputElement>('[aria-label="自动记录会话"]')!
  check(auto.checked && loadLibrary(null).prefs.autoLog,'Logging default off')
  auto.click()
  await wait('disable logging', () => !auto.checked)
  const lib = loadLibrary(null)
  lib.prefs.autoLog = false
  check(!loadLibrary(serialize(lib)).prefs.autoLog,'Logging preference lost')
  auto.click()
  await wait('restore logging', () => auto.checked)
  click('.settings button')
  await wait('terminal presets', () => exists('.preset-list > button'))
  click('.preset-list > button')
  await wait('new preset', () => exists('[name=presetName]'))
  input('[name=presetName]','Edge')
  choose(edit+'[name=encoding]','GBK')
  choose(edit+'[name=backspace]','BS')
  choose(edit+'[name=enter]','LF')
  input(edit+'[name=userPrompts]', 'Account:\nAccount ID:')
  input(edit+'[name=passwordPrompts]', 'PIN:')
  click(edit+'.primary')
  await wait('saved preset', () => exists('[aria-label="复制 Edge"]'))
  click('[aria-label="复制 Edge"]')
  await wait('copy preset', () => exists('[name=presetName]'))
  input('[name=presetName]', 'Shared')
  choose(edit+'[name=scope]','any')
  await wait('shared settings', () => exists(edit+'[name=terminalType]'))
  choose(edit+'[name=terminalType]','vt220')
  click(edit+'.primary')
  await wait('saved copy', () => exists('[aria-label="编辑 Shared"]'))
  click('[aria-label="编辑 默认"]')
  await wait('edit default preset', () => exists('.preset-editor'))
  choose(edit+'[name=enter]','CR')
  click(edit+'.primary')
  await wait('saved default preset', () => exists('[aria-label="编辑 默认"]') && document.querySelector('.preset-list')?.textContent?.includes('Telnet / SSH · UTF-8 · CR · DEL') === true)
  click('dialog h3 button')
  await wait('return to form', () => !exists('dialog[open]'))
  const options = document.querySelector<HTMLSelectElement>(preset)!.options
  check([...options].some(o => o.text === '默认') && [...options].some(o => o.text === 'Edge'), 'Missing Telnet templates')
  choose(preset, [...options].find(o => o.text === 'Shared')!.value)
  click('.protocol button:last-child')
  await wait('SSH template filter', () => options.length === 3 && options[1].text === 'Shared' && options[2].text === '自定义')
  check(!exists(terminalGrid), 'Named preset exposed terminal fields')
  await customize()
  await wait('SSH template applied', () => document.querySelector<HTMLSelectElement>('[name=terminalType]')?.value === 'vt220')
  choose(preset, 'default')
  await wait('default hides terminal fields', () => !exists(terminalGrid))
  await customize()
  await wait('editable SSH default', () => document.querySelector<HTMLSelectElement>('[name=enter]')?.value === 'CR')
  click('.add')
  await wait('reset after template test', () => exists('.advanced[aria-expanded=false]') && exists('.protocol button:first-child[aria-pressed=true]'))
}

async function workspaceSmoke() {
  await wait('start page', () => !!document.querySelector('.connection-form'))
  check(document.title === 'WinderShell' && document.querySelector('.brand')?.textContent === document.title, 'App name mismatch')
  await wait('header icon', () => !!document.querySelector<HTMLImageElement>('.brand img')?.naturalWidth)
  check((await bridge.tabs()).length === 0, 'Unexpected startup tabs')
  check(!document.querySelector('.control, article'), 'Terminal UI leaked into start page')
  await bridge.smokePreview('start')
  click('.advanced')
  await wait('advanced options', () => !!document.querySelector('[name=group]'))
  check(!document.querySelector('[name=backspace], .login-prompts'), 'Advanced options duplicated the preset fields')
  await customize()
  const backspace = document.querySelector<HTMLSelectElement>('[aria-label="退格方式"]')!
  check(backspace.value === 'DEL', 'Backspace default changed')
  backspace.value = 'BS'
  backspace.dispatchEvent(new Event('change', {bubbles:true}))
  await wait('backspace override', () => document.querySelector<HTMLSelectElement>('[aria-label="退格方式"]')?.value === 'BS')
  click('.toggle-custom')
  await wait('custom parameters collapsed', () => !document.querySelector(terminalGrid))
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
  const {copyTerminalText} = bridge
  let help = ''
  Object.assign(bridge,{copyTerminalText:async (value:string) => { help=value }})
  try {
    click('.copy-http-help')
    await wait('HTTP help copied', () => document.querySelector('.copy-http-help')?.textContent === '已复制')
    check(help.includes(`http://127.0.0.1:${access.port}/api/v1/help`) && !help.includes('Bearer') &&
      ['GET /sessions','/interact','expect','completed_actions','screen_pending','/release'].every(s => help.includes(s)), 'Wrong HTTP guide or unapplied port')
    check(!document.querySelector('.copy-with-token'), 'Local mode exposed token copy')
  } finally { Object.assign(bridge,{copyTerminalText}) }
  click('dialog h3 button')
  await wait('MCP panel closed', () => !document.querySelector('dialog[open]'))
  const {getAgentAccess,copyAgentGuideWithToken} = bridge
  const remote = {...access,remote:true,urls:['http://192.0.2.10:18765/mcp','http://192.0.2.11:18765/mcp']}
  let template = ''
  help = ''
  Object.assign(bridge, {
    getAgentAccess: async () => remote,
    copyTerminalText: async (value:string) => { help=value },
    copyAgentGuideWithToken: async (value:string) => { template=value },
  })
  try {
    click('.mcp-tool')
    await wait('remote address selector', () => !!document.querySelector('select[aria-label="HTTP API 地址"]'))
    check(!document.querySelector('.copy-with-token'), 'Loopback must not offer credential copy')
    click('.copy-http-help')
    await wait('remote mode local guide', () => document.querySelector('.copy-http-help')?.textContent === '已复制')
    check(help.includes('127.0.0.1:') && help.includes('无需认证') && !help.includes('Bearer') && !template, 'Loopback guide requested a token')
    choose('[aria-label="HTTP API 地址"]','http://192.0.2.11:18765/api/v1')
    await wait('remote HTTP guide', () => !!document.querySelector('.copy-with-token:enabled'))
    click('.copy-http-help')
    await wait('remote guide without secret', () => document.querySelector('.copy-http-help')?.textContent === '已复制' && !!document.querySelector('.copy-with-token:enabled'))
    check(!template && help.includes('Authorization: Bearer <token>') && help.includes('从安全配置读取令牌'), 'Unexpected credential copy')
    click('.copy-with-token')
    await wait('explicit token copy', () => document.querySelector('.copy-with-token')?.textContent === '已复制（含令牌）')
    check(template.includes('http://192.0.2.11:18765/api/v1/help') && template.split('Authorization: Bearer <token>').length===2, 'Wrong token template')
    click('dialog h3 button')
    await wait('close remote fixture', () => !document.querySelector('dialog[open]'))
  } finally { Object.assign(bridge,{getAgentAccess,copyTerminalText,copyAgentGuideWithToken}) }
  const main = document.querySelector('main')!
  main.style.width = '764px'
  const form = document.querySelector('.connection-form')!
  check(form.scrollWidth <= form.clientWidth && main.scrollWidth <= main.clientWidth, 'Compact workspace overflow')
  main.style.width = ''
  click('.protocol button:last-child')
  await wait('SSH fields', () => document.querySelector<HTMLInputElement>('[name=port]')?.value === '22')
  input('[name=host]', 'edge.example.test')
  input('[name=username]', 'fixture')
  check(document.querySelector<HTMLInputElement>('.save-password input')?.checked === true, 'SSH should remember passwords by default')
  click('.save-password input') // Explicitly opt out; do not touch the Windows credential store.
  input('[name=password]', 'smoke-not-a-real-password')
  click('.advanced')
  await wait('profile settings', () => !!document.querySelector('[name=group]'))
  await customize()
  choose('[aria-label="退格方式"]','BS')
  await wait('profile backspace edit', () => document.querySelector<HTMLSelectElement>('[aria-label="退格方式"]')?.value === 'BS')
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
  check(!document.querySelector(terminalGrid), 'Saved custom settings expanded on load')
  await customize()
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
  const remembered = rememberedLogin({...ssh,id:''},[ssh])
  check(!!remembered.desktopOnly && remembered.id !== ssh.id && rememberedLogin({...ssh,id:''},[remembered]).id === remembered.id, 'Desktop account separation')
  for (const patch of [{host:'other.test'}, {username:'other'}, {port:2222}, {protocol:'telnet'}]) {
    check(rememberedLogin({...remembered,...patch},[remembered]).id !== remembered.id,'Password crossed accounts')
  }
  check(loadLibrary(serialize({...loadLibrary(null),saved:[remembered]})).saved[0].desktopOnly === true, 'Desktop scope lost on reload')
  const encoded = serialize({commands:[],saved:[secret,ssh],recent:addRecent([],historyEntry),prefs:defaults,groups:['Empty'],collapsed:['Empty'],terminalProfiles:[]})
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
  await presetSmoke()
  await telnetFormSmoke()
  await groupSmoke()
}

async function hostKeyUpdateSmoke() {
  const original = bridge.connectManual
  let attempts = 0
  Object.assign(bridge, {connectManual: async (options: Parameters<typeof original>[0]) => {
    attempts++
    if (attempts === 1) throw Error('SSH 主机密钥已变化: address=edge.example.test:22 old=SHA256:oldfingerprint new=SHA256:newfingerprint')
    check(options.trustHostKey === true && options.fingerprint === '', 'Update did not trust the displayed replacement key')
    return 'host-key-fixture'
  }})
  try {
    click('.add')
    await wait('host key fixture form', () => document.querySelector<HTMLInputElement>('[name=host]')?.value === '')
    click('.protocol button:last-child')
    input('[name=host]','edge.example.test')
    input('[name=username]','fixture')
    click('[value=connect]')
    await wait('host key replacement prompt', () => !!document.querySelector<HTMLDialogElement>('.host-key-dialog')?.matches(':modal'))
    check(!!document.querySelector('.host-key-dialog')?.textContent?.includes('SHA256:newfingerprint'), 'Replacement prompt omitted new fingerprint')
    click('.host-key-dialog .primary')
    await wait('host key replacement retry', () => attempts === 2 && !document.querySelector('.host-key-dialog') && document.querySelector('[role=alert]') === null)
  } finally { Object.assign(bridge, {connectManual:original}) }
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
        && o.encoding === 'GBK' && o.enter === 'LF' && o.backspace === 'BS'
        && o.userPrompts?.join('|') === 'Account:|Account ID:' && o.passwordPrompts?.[0] === 'PIN:'
      return 'net-form-test'
    }
  })
  try {
    input('[name=host]', 'telnet.example.test')
    input('[name=username]', 'fixture')
    input('[name=password]', 'test-only')
    check(document.querySelector<HTMLInputElement>('.save-password input')?.checked === true, 'Telnet remember default')
    choose(preset,[...document.querySelector<HTMLSelectElement>(preset)!.options].find(o => o.text === 'Edge')!.value)
    click('[value=connect]')
    await wait('automatically saved Telnet password', () => connected && vault.size === 1 && !!document.querySelector('.row-main[title*="telnet.example.test"]') && !!document.querySelector('[value=connect]:enabled'))
    connected = false
    await wait('open preset management', () => !!document.querySelector('.manage-presets:enabled'))
    click('.manage-presets')
    await wait('edit template', () => !!document.querySelector('[aria-label="编辑 Edge"]'))
    click('[aria-label="编辑 Edge"]')
    await wait('edit template form', () => !!document.querySelector('.preset-editor'))
    choose('.preset-editor [name=encoding]','UTF-8')
    click('.preset-editor .primary')
    await wait('edited template', () => !!document.querySelector('[aria-label="删除 Edge"]'))
    click('[aria-label="删除 Edge"]')
    await wait('delete template', () => !!document.querySelector('dialog .danger'))
    click('dialog .danger')
    await wait('deleted template', () => !!document.querySelector('.preset-list') && !document.querySelector('[aria-label="编辑 Edge"]'))
    click('dialog h3 button')
    await wait('preset management closed', () => !document.querySelector('dialog[open]'))
    await customize()
    await wait('snapshot unchanged', () => document.querySelector<HTMLSelectElement>('.connection-form [name=encoding]')?.value === 'GBK')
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
    for (const key of ['k','b','n','f','d']) ctrl(term,key)
    check(sent.join('') === '\x0b\x02\x0e\x06\x04', 'Device control letters intercepted')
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

async function quickSmoke(id:string, term:Terminal) {
  const exists = (selector:string) => !!document.querySelector(selector)
  const name = '.quick-editor input[aria-label="命令名称"]'
  async function create(label:string,body:string,js=false) {
    click('.quick-add')
    await wait('quick editor', () => exists(name))
    input(name,label)
    if (js) choose('.quick-editor select[aria-label="命令类型"]','js')
    input('.quick-editor textarea',body)
    if (!js) click('.quick-editor [name=quickConfirm]')
    click('.quick-editor .primary')
    await wait('saved '+label, () => !exists('dialog[open]') && document.querySelector('.quick-item:last-child')?.textContent === label)
  }
  await create('问候','test-{{input:编号}}-{{host}}')
  click('.quick-item')
  await wait('quick confirmation', () => exists('.quick-prompt .primary') && !exists('.quick-prompt input'))
  click('.quick-prompt .primary')
  await wait('quick input', () => exists('.quick-prompt input'))
  input('.quick-prompt input','456')
  click('.quick-prompt .primary')
  await wait('expanded command',async () => (await bridge.smokeScreen(id)).screen.includes('test-456-127.0.0.1') && exists('.quick-buttons:not([hidden]) .quick-add'))
  await create('解析',`term.sendLine("item=123"); const r=term.expect(["missing","123"],2000); if (r.timedOut || r.index!==1 || r.matched!=="123") throw Error("expect"); const out=r.output; term.log("测试输出", {count:2}); term.warn([1,2]); term.error("仅打印"); term.sleep(300); if (!term.screen().includes("item=123") || typeof term.currentLine() !== "string") throw Error("screen"); term.sendLine("parsed-"+out.split("=")[1]);`,true)
  click('.quick-item:last-child')
  await wait('JS returned output',async () => (await bridge.smokeScreen(id)).screen.includes('parsed-123') && !term.options.disableStdin && exists('.quick-buttons:not([hidden]) .quick-add'))
  await wait('nonblocking script output',()=>exists('.script-row[data-level=error]') && exists('.script-row[data-level=warn]') && !!document.querySelector('.script-lines')?.textContent?.includes('测试输出 {"count":2}'))
  check(!(await bridge.smokeScreen(id)).screen.includes('测试输出'),'Script output entered terminal')
  const originalCopy=bridge.copyTerminalText
  let copied=''
  try {
    Object.assign(bridge,{copyTerminalText:async (value:string)=>{copied=value}})
    click('.script-copy')
    await wait('output copied',()=>copied.includes('[error] 仅打印') && copied.includes('[warn] [1,2]'))
  } finally { Object.assign(bridge,{copyTerminalText:originalCopy}) }
  click('.script-toggle')
  await wait('script output collapsed',()=>!exists('.script-lines'))
  click('.script-toggle')
  await wait('script output reopened',()=>exists('.script-lines'))
  click('.script-clear')
  await wait('script output cleared',()=>exists('.script-clear:disabled'))
  click('.script-toggle')
  await create('等待','term.log(1); term.sleep(400); term.log(2); term.sleep(9000)',true)
  click('.quick-item:last-child')
  await wait('quick exclusive', () => exists('.quick-stop') && !!term.options.disableStdin && exists('[data-action=offer]:disabled'))
  await wait('auto expand on next run',()=>exists('.script-lines .script-row'))
  click('.script-toggle')
  await wait('still collapsed after second batch',()=>!exists('.script-lines') && document.querySelector('.script-toolbar small')?.textContent==='2 条')
  click('.script-clear')
  click('.quick-stop')
  await wait('quick stopped', () => exists('.quick-buttons:not([hidden]) .quick-add') && !term.options.disableStdin && term.textarea===document.activeElement)
  document.querySelector('.quick-item:last-child')!.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true}))
  await wait('quick menu',()=>exists('.quick-menu'))
  click('.quick-menu button:last-child')
  await wait('delete command',()=>exists('dialog .danger'))
  click('dialog .danger')
  await wait('deleted command',()=>document.querySelectorAll('.quick-item').length===2)
  click('footer button[aria-pressed=true]')
  await wait('hidden commands',()=>!exists('.quick-buttons:not([hidden]) .quick-add'))
  click('footer button[aria-pressed=false]')
  await wait('visible commands',()=>exists('.quick-buttons:not([hidden]) .quick-add'))
  term.focus()
}

// Disconnect a duplicate: the first connection keeps the fixture listener open.
async function reconnectSmoke(id:string, terminals:Map<string,Terminal>) {
  const term = terminals.get(id)!
  const order = async () => (await bridge.tabs()).map(t => t.id).join('|')
  const before = await order()
  const label = () => document.querySelector(`[data-tab="${id}"]`)?.textContent
  const original = label()
  const enter = (repeat=false) => term.textarea!.dispatchEvent(new KeyboardEvent('keydown', {
    key:'Enter',code:'Enter',repeat,bubbles:true,cancelable:true,
  }))
  for (const action of ['enter','button']) {
    const marker = 'old-stream-'+action
    term.input(marker+'\r')
    await wait('old stream visible', async () => (await bridge.smokeScreen(id)).screen.includes(marker))
    await bridge.smokeDisconnect(id)
    await wait('device disconnected', () => !!document.querySelector('footer .reconnect') && !!term.options.disableStdin)
    check(term.textarea===document.activeElement,'Disconnected terminal lost focus')
    if (action==='enter') {
      check(!enter(),'Enter was not intercepted')
      enter(true)
    } else click('footer .reconnect')
    await wait('same tab resumed', async () => !term.options.disableStdin && term.textarea===document.activeElement &&
      (await bridge.smokeScreen(id)).screen.includes('Loopback terminal'))
    check(terminals.get(id)===term && label()===original && await order()===before,'Reconnect replaced or moved a tab')
    const buffer = term.buffer.normal
    check(Array.from({length:buffer.baseY},(_,i)=>buffer.getLine(i)?.translateToString(true)).some(line=>line?.includes(marker)), 'Lost scrollback')
    term.input('resumed-'+action+'\r')
    await wait('reconnected terminal echo', async () => (await bridge.smokeScreen(id)).screen.includes('Loopback terminal\nresumed-'+action))
    check(!(await bridge.smokeScreen(id)).screen.includes(marker),'Old output leaked into new screen')
  }
}

async function transcriptSmoke() {
  const term = new Terminal({allowProposedApi:true, cols:18, rows:5, scrollback:3000})
  const transcript = startTranscript(term)
  let history = ''
  async function write(text:string) {
    await new Promise<void>(done => term.write(text,done))
    const frame = transcript.take()
    history += frame.completed
    return history + frame.screen
  }
  try {
    check(await write('\x1b[32m交换机>\x1b[0m sho') === '交换机> sho','Transcript color/prompt')
    const first = '交换机> show\r\n' + '12345678901234567 visible long line\r\n'
    check(await write('w\r\n12345678901234567 visible long line\r\n') === first,'Transcript wrapped lines')
    check(await write('progress 50%\r\x1b[2Kdone') === first+'done','Transcript overwrite')
    const many = 'same\r\n'.repeat(3400)
    const expected = first+'done\r\n'+many+'end'
    check(await write('\r\n'+many+'end') === expected,'Lost repeated lines beyond scrollback')
    check(await write('\x1b[2J\x1b[Hnext') === expected+'\r\nnext','Clear erased previous output')
    const final = expected+'\r\nnext\r\n'
    check(await write('\r\n\x1b[?1049h\x1b[Hfull screen\x1b[?1049lreturn') === final+'full screen\r\nreturn', 'Alternate screen lost transcript')
    const end = transcript.take(true)
    check(history+end.completed===final+'full screen\r\nreturn\r\n' && !end.screen, 'Transcript not finalized')
  } finally { transcript.dispose(); term.dispose() }
}

export async function runSmoke(terminals: Map<string, Terminal>) {
  await transcriptSmoke()
  await workspaceSmoke()
  await hostKeyUpdateSmoke()
  const tab = (id: string) => `[data-tab="${id}"]`
  const close = (id: string) => `[data-close="${id}"]`
  const active = (id: string) => !!document.querySelector(`[data-pane="${id}"]:not([inert])`)
  const focused = (id: string) => terminals.get(id)?.textarea === document.activeElement
  async function screen(id: string, label: string, condition: (v: Screen) => boolean) {
    await wait(label, async () => {
      const v = await bridge.smokeScreen(id)
      return v.rows > 0 && condition(v)
    })
  }
  async function openTerminal() {
    const id = await bridge.smokeTerminal()
    await wait('new Telnet tab', () => !!document.querySelector(tab(id) + ':enabled'))
    click(tab(id))
    await screen(id, 'first screen', v => active(id) && focused(id) && v.screen.includes('Loopback terminal'))
    return id
  }
  // Isolate the shell and filesystem; exercise the actual tab menu and renderer.
  const {tabs,openSessionLog,saveSessionLog} = bridge
  let logOpened = '', rendered = ''
  Object.assign(bridge, {
    tabs: async () => (await tabs()).map(tab => ({...tab,logging:true})),
    openSessionLog: async (id:string) => { logOpened=id },
    saveSessionLog: async (_id:string,completed:string,screen:string) => { rendered=completed+screen },
  })
  const a = await openTerminal()
  const first = terminals.get(a)!
  document.querySelector(tab(a))!.dispatchEvent(new MouseEvent('contextmenu', {bubbles:true, cancelable:true}))
  await wait('tab menu', () => !!document.querySelector('.tab-context-menu'))
  const items = [...document.querySelectorAll('.tab-context-menu [role=menuitem]')]
  check(items.map(item => item.textContent).join('|') === '复制标签|复制设备 IP|打开会话日志|关闭其他标签|关闭右侧标签', 'Unexpected tab menu actions')
  const {copyTerminalText} = bridge
  let copiedIP = ''
  Object.assign(bridge, {copyTerminalText: async (value:string) => { copiedIP = value }})
  try {
    click('.tab-context-menu .copy-device-ip')
    await wait('copy only the connected device IP', () => copiedIP === '127.0.0.1' && !document.querySelector('.tab-context-menu'))
  } finally { Object.assign(bridge,{copyTerminalText}) }
  document.querySelector(tab(a))!.dispatchEvent(new MouseEvent('contextmenu', {bubbles:true, cancelable:true}))
  await wait('reopen tab menu', () => !!document.querySelector('.tab-context-menu'))
  click('.tab-context-menu .open-log')
  await wait('open the tab text directly', () => logOpened===a && !document.querySelector('.tab-context-menu,dialog[open]'))
  check(rendered.includes('Loopback terminal'), 'Tab did not save rendered output')
  Object.assign(bridge,{openSessionLog})
  const originalName = document.querySelector(tab(a))!.textContent
  async function duplicate(byShortcut: boolean) {
    const existing = new Set(terminals.keys())
    if (byShortcut) ctrl(first, 'd', true)
    else click('.duplicate-tab')
    await wait('duplicate terminal in the same window', () => terminals.size === existing.size + 1)
    const id = [...terminals.keys()].find(id => !existing.has(id))!
    await screen(id, 'independent duplicate tab', v => active(id) && focused(id) && v.screen.includes('Loopback terminal') && !v.screen.includes('中文'))
    check((await bridge.tabs()).length === existing.size + 1, 'Duplicate did not create exactly one new connection')
    const name = `${originalName} (${existing.size + 1})`
    check(document.querySelector(tab(id))?.textContent === name && document.querySelector('.live-row[aria-current=true]')?.getAttribute('title') === name, 'Incorrect duplicate label')
    return id
  }
  click('.row-main')
  await wait('sidebar selection without leaving terminal', () => active(a) && !!document.querySelector('.entry[data-selected=true]'))
  check(!document.querySelector('article'), 'Diagnostics enabled by default')
  click('.collapse')
  await wait('collapse sidebar', () => !document.querySelector('.side-panel'))
  click('.collapse')
  await wait('restore sidebar', () => !!document.querySelector('.side-panel'))
  await quickSmoke(a,first)
  await shortcutSmoke(first)
  ctrl(first,'f',true)
  await wait('terminal search', () => !!document.querySelector('.term-search input'))
  input('.term-search input','Loopback')
  await wait('match in xterm buffer', () => first.getSelection() === 'Loopback')
  click('.term-search button:last-child')
  await wait('focus after search', () => focused(a))
  for (const [key, expected] of [['+',16],['0',15]] as const) {
    first.textarea!.dispatchEvent(new KeyboardEvent('keydown', {key, ctrlKey:true, bubbles:true}))
    await wait('font resize', () => first.options.fontSize === expected)
  }
  check(terminals.get(a) === first, 'Appearance changes remounted the terminal')
  await bridge.smokePreview('session')
  first.input('中文\r')
  await screen(a, 'Chinese echo', v => v.screen.includes('中文'))
  const b = await duplicate(true)
  await reconnectSmoke(b,terminals)
  check(rendered.includes('resumed-button') && !rendered.includes('old-stream-button'), 'Reconnect logged the scrollback twice')
  Object.assign(bridge,{saveSessionLog})
  // Exercise two real workers, each waiting indefinitely on its own loopback tab.
  const runQuick=bridge.runQuick
  Object.assign(bridge,{runQuick:(id:string,token:string,q:Parameters<typeof runQuick>[2])=>
    runQuick(id,token,{...q,kind:'js',confirm:false,body:`term.expect(['__never__'], Infinity)`})})
  try {
    click('.quick-item:last-child')
    await wait('first parallel run',()=>!!document.querySelector('.quick-stop') && !!terminals.get(b)?.options.disableStdin)
    click(tab(a))
    await wait('independent command bar',()=>active(a) && !document.querySelector('.quick-stop') && !!document.querySelector('.quick-item:last-child'))
    click('.quick-item:last-child')
    await wait('both parallel runs',()=>!!document.querySelector('.quick-stop') && !!first.options.disableStdin && !!terminals.get(b)?.options.disableStdin)
    click('.quick-stop')
    await wait('only foreground stopped',()=>!document.querySelector('.quick-stop') && !first.options.disableStdin && !!terminals.get(b)?.options.disableStdin)
    click(tab(b))
    await wait('background run still active',()=>active(b) && !!document.querySelector('.quick-stop'))
    click('.quick-stop')
    await wait('stop background run',()=>!document.querySelector('.quick-stop') && !terminals.get(b)?.options.disableStdin)
  } finally { Object.assign(bridge,{runQuick}) }
  terminals.get(b)!.input('isolated\r')
  await screen(b, 'independent input', v => v.screen.includes('isolated'))
  click('.quick-item:last-child')
  await screen(b, 'script started on duplicate', v => v.screen.includes('item=123') && !!document.querySelector('.quick-stop'))
  click(tab(a))
  await screen(b, 'script stayed on duplicate', v => active(a) && focused(a) && v.screen.includes('parsed-123') && !terminals.get(b)?.options.disableStdin && !document.querySelector('.quick-stop'))
  check(!!document.querySelector('.script-clear:disabled') && !document.querySelector('.script-lines'), 'Output leaked across tabs')
  const collapsedRows=terminals.get(b)!.rows
  click(tab(b))
  await wait('return after script', () => active(b) && focused(b))
  await wait('background log stayed on duplicate',()=>!!document.querySelector('.script-lines')?.textContent?.includes('仅打印'))
  await wait('expanded pane layout',()=>terminals.get(b)!.rows<collapsedRows)
  const expandedRows=terminals.get(b)!.rows
  click('.script-clear')
  click('.script-toggle')
  // The panel changes the PTY size. Compare background activity only after
  // xterm has fit the restored area and the new screen has been published.
  await screen(b,'terminal refit after collapsing output',v=>v.rows>expandedRows && v.rows===terminals.get(b)!.rows)
  const before = await bridge.smokeScreen(b)
  const c = await duplicate(false)
  click(tab(b))
  await wait('return to first duplicate', () => active(b) && focused(b))
  await bridge.exchange(a, 'background\r', 0)
  await screen(a, 'background output', v => v.screen.includes('background') && !v.screen.includes('isolated'))
  const after = await bridge.smokeScreen(b)
  check(active(b) && focused(b) && before.screen === after.screen && before.revision === after.revision, 'Background session interfered')
  await wait('unread indicator', () => !!document.querySelector(tab(a) + ' .dot'))
  const {readClipboardText} = bridge
  let finishRead!: (value: string) => void
  const background = new Promise<string>(resolve => { finishRead = resolve })
  const sent: string[] = []
  const listener = terminals.get(b)!.onData(s => sent.push(s))
  Object.assign(bridge, {readClipboardText: () => background})
  try {
    ctrl(terminals.get(b)!,'v',true)
    click(tab(a))
    await wait('restore first tab', () => active(a) && !document.querySelector(tab(a) + ' .dot'))
    finishRead('wrong tab')
    await background
    check(!sent.length, 'Paste crossed a tab switch')
  } finally {
    listener.dispose()
    Object.assign(bridge, {readClipboardText})
  }
  check(terminals.get(a) === first, 'Tab remounted on activation')
  click(close(b))
  await wait('close background tab', () => active(a) && !terminals.has(b))
  check(document.querySelector(tab(c))?.textContent === `${originalName} (3)` && document.querySelector(tab(a))?.textContent === originalName, 'Closing a tab renumbered siblings')
  click(tab(c))
  await wait('activate remaining duplicate', () => active(c) && focused(c))
  click(close(c))
  await wait('focus neighbor', () => active(a) && focused(a) && !terminals.has(c))

  click('.ftp-toggle')
  await wait('loopback option', () => !!document.querySelector('.ftp select:enabled option[value="127.0.0.1"]'))
  check(!!document.querySelector('.ftp select option[value="0.0.0.0"]'), 'FTP wildcard bind option missing')
  await bridge.smokePreview('ftp')
  const ftpUser = '[aria-label="FTP 用户名"]', ftpPass = '[aria-label="FTP 密码"]'
  input(ftpUser,'smoke-user')
  input(ftpPass,'smoke-password')
  choose('.ftp select','0.0.0.0')
  const autoStart = document.querySelector<HTMLInputElement>('.ftp [name=ftpAutoStart]')!
  check(!autoStart.checked && document.querySelectorAll('.ftp input[type=checkbox]').length === 1, 'FTP auto-start must be opt-in')
  autoStart.click()
  click('#ftp-directory + button')
  await wait('FTP fixture folder', () => !!document.querySelector('.ftp .connect:enabled'))
  check(autoStart.checked, 'Selecting a directory reset auto-start')
  click('.ftp-actions button[type=button]')
  await wait('save without listening', () => document.querySelector('.ftp [role=status]')?.textContent === 'FTP 设置已保存')
  check(!(await bridge.ftpStatus()).running, 'Saving FTP settings started the server')
  check(document.querySelector<HTMLSelectElement>('.ftp select')?.value === '0.0.0.0', 'Wildcard lost on refresh')
  choose('.ftp select','127.0.0.1')
  click('.ftp .connect')
  await wait('FTP start', () => !!document.querySelector('.ftp-stop:enabled'))
  const ftp = await bridge.ftpStatus()
  check(ftp.running && ftp.config.ip === '127.0.0.1' && ftp.user === 'smoke-user', 'Wrong FTP configuration')
  check(!document.querySelector('.ftp .ftp-row input') && !!document.querySelector('.ftp-switch button[aria-pressed=true]'), 'Unexpected FTP file controls')
  check(await bridge.ftpPassword() === 'smoke-password', 'FTP preset credentials lost')
  check(!JSON.stringify(ftp).includes('smoke-password'), 'FTP status exposed password')
  click('.ftp-heading button')
  await wait('FTP background indicator', () => !!document.querySelector('.ftp-toggle[data-running="true"][aria-expanded="false"]'))
  click('.ftp-toggle')
  await wait('FTP reopened', () => !!document.querySelector('.ftp-stop:enabled'))
  click('.ftp-stop')
  await wait('FTP shutdown', () => !!document.querySelector('.ftp-toggle[data-running="false"]'))
  check(!(await bridge.ftpPassword()), 'FTP password not cleared')
  check(document.querySelector<HTMLInputElement>(ftpPass)?.value === 'smoke-password', 'Preset lost on stop')
  input(ftpPass,'')
  click('.ftp .connect')
  await wait('FTP random password start', () => !!document.querySelector('.ftp-stop:enabled'))
  const generated = await bridge.ftpPassword()
  check(!!generated && generated !== 'smoke-password', 'Expected generated password')
  click('.ftp-stop')
  await wait('FTP random password stop', () => document.querySelector<HTMLInputElement>(ftpPass)?.value === '')
  click('.ftp-heading button')
  click('.entry-tools [aria-label="删除会话配置"]')
  await wait('delete confirmation', () => !!document.querySelector('dialog[open] .danger'))
  click('dialog .danger')
  await wait('profile deleted without closing terminal', () => !document.querySelector('.entry') && active(a))
  click(close(a))
  await wait('close last tab', () => terminals.size === 0 && !!document.querySelector('.connection-form'))
  Object.assign(bridge,{tabs})
  check((await bridge.tabs()).length === 0, 'Go sessions leaked')

  const action = (name: string) => `[data-action="${name}"]`
  const enabled = (name: string) => !!document.querySelector(action(name) + ':enabled')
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
