// NODE_PATH=$(npm root -g) node web-tests/live.cjs [--idle]
// Chromium, loopback Hub, 1440px. Counters: state/inbox requests and full rows/detail replacements.
//                         before (0ee96a0)   after
// Pair and start              2/2  2/2       1/1  0/1
// Incoming message            2/1  1/1       1/1  0/1
// Rename selected endpoint    2/1  2/1       1/1  0/0 (draft retained)
// --idle checks the 25s socket heartbeat and 60s fallback in real time.
const assert = require('node:assert/strict')
const {execFileSync} = require('node:child_process')
const {once} = require('node:events')
const {mkdtempSync, rmSync} = require('node:fs')
const {createServer} = require('node:net')
const {tmpdir} = require('node:os')
const {join} = require('node:path')
const {setTimeout: pause} = require('node:timers/promises')
const {chromium} = require('playwright')
const {connect, pair} = require('../web/device.js')

async function test(browser, url, host, width) {
  const page = await browser.newPage({viewport:{width,height:840}, isMobile:width < 500, hasTouch:width < 500})
  page.setDefaultTimeout(5000)
  const errors = []
  const cdp = await page.context().newCDPSession(page)
  const snapshot = field => field.evaluate(node => ({
    active:document.activeElement === node, value:node.value, start:node.selectionStart, end:node.selectionEnd,
    direction:node.selectionDirection, scroll:node.scrollTop, left:node.scrollLeft,
    parentScroll:node.closest('.sheet,dialog')?.scrollTop
  }))
  async function preserve(field, action) {
    const original = await field.elementHandle()
    const before = await snapshot(field)
    assert(before.active)
    await action()
    assert(await original.evaluate(node => node.isConnected && document.activeElement === node))
    assert.deepEqual(await snapshot(field),before)
  }
  async function composeText(field, action) {
    await field.focus()
    await cdp.send('Input.imeSetComposition',{text:'入力',selectionStart:1,selectionEnd:1})
    await preserve(field,action)
    await cdp.send('Input.insertText',{text:'確定'})
    assert.match(await field.inputValue(),/確定/)
    assert.doesNotMatch(await field.inputValue(),/入力/)
  }
  page.on('pageerror', error => errors.push(error.message))
  const button = name => page.getByRole('button',{name,exact:true}).first()
  const click = name => button(name).click()
  const see = text => page.getByText(text,{exact:true}).first().waitFor()
  const measure = label => page.evaluate(() => {
    const result = window.metrics
    window.metrics = {state:0,inbox:0,ack:0,rows:0,detail:0,pane:0}
    return result
  }).then(result => { console.log(width,label,result); return result })
  await page.addInitScript(() => {
    window.metrics = {state:0,inbox:0,ack:0,rows:0,detail:0,pane:0}
    window.WebSocket = class extends WebSocket {
      constructor(...args) { super(...args); window.socket = this }
    }
    const fetch = window.fetch, replace = Element.prototype.replaceChildren
    window.fetch = (url, ...args) => {
      const op = String(url).split('/').pop()
      if (['state','inbox','ack'].includes(op)) metrics[op]++
      return fetch(url,...args)
    }
    Element.prototype.replaceChildren = function(...args) {
      for (const name of ['rows','detail','pane']) if (this.classList.contains(name)) metrics[name]++
      return replace.apply(this,args)
    }
  })
  const manage = async (action, fields) => host.manage({action,revision:(await host.manage({action:'view'})).Revision,...fields})
  const publish = (title,description = 'Test host') => host.publish({description,platform:'Test',tags:[],
    endpoints:[{address:'sample',project:'general',title,capabilities:['ask']}]})
  await publish('Start')
  await page.goto(url)
  const name = 'test-' + width
  const device = page.getByLabel('Device name')
  await device.fill(name)
  await preserve(device,async () => {
    await page.evaluate(() => { dispatchEvent(new Event('online')); document.dispatchEvent(new Event('visibilitychange')) })
    await publish('Before pairing')
  })
  await page.getByLabel('Hub pairing code').fill((await manage('pair')).message)
  await click('Pair device')
  await see('No activity yet.')
  const {id} = (await host.state()).peers.find(p => p.name === name)
  const send = title => host.send({to:id,project:'general',source:'sample',target:'owner',kind:'ask',body:{title,text:'Example'}})
  await pause(400)
  const startup = await measure('startup')
  assert.deepEqual([startup.state,startup.inbox],[1,1])
  const shell = await page.evaluate(async () => {
    await navigator.serviceWorker.ready
    const names = await caches.keys()
    const cache = await caches.open(names[0])
    const modules = await Promise.all(['queue','agents','navigation','tokens'].map(async name => !!await cache.match('/'+name+'.js')))
    return {names,modules,api:!!await cache.match('/api/state')}
  })
  assert.deepEqual(shell,{names:['switchboard-shell-10'],modules:[true,true,true,true],api:false})
  console.log(width,'active shell',shell.names[0])
  await send('First')
  await see('First')
  await pause(250)
  const incoming = await measure('incoming')
  assert.deepEqual([incoming.state,incoming.inbox,incoming.ack],[1,1,1])
  if (width === 1440 && process.argv.includes('--idle')) {
    await pause(26500)
    const idle = await measure('26s idle')
    assert(Object.values(idle).every(value => !value))
    await page.waitForFunction(() => metrics.inbox === 1,null,{timeout:38000})
    await pause(300)
    const fallback = await measure('60s fallback')
    assert.deepEqual(fallback,{state:1,inbox:1,ack:0,rows:0,detail:0,pane:0})
  }
  await click('Compose')
  await page.getByLabel('Project',{exact:true}).selectOption('general')
  await page.getByLabel('Recipient').selectOption({index:1})
  const text = page.locator('dialog textarea')
  await text.fill('Keep this draft')
  await Promise.all([page.keyboard.type(' during updates',{delay:35}),publish('Changed')])
  await pause(250)
  const changed = await measure('title change')
  assert.deepEqual(changed,{state:1,inbox:1,ack:0,rows:0,detail:0,pane:0})
  assert.match(await page.getByLabel('Recipient').evaluate(node => node.selectedOptions[0].text),/^Changed/)
  assert(await text.isVisible())
  assert.equal(await text.inputValue(),'Keep this draft during updates')
  await text.fill('Long draft\n'.repeat(40))
  await text.evaluate(node => {node.setSelectionRange(160,184,'backward');node.scrollTop = 168})
  await preserve(text,async () => {
    await Promise.all(Array.from({length:8},(_,i) => publish('Burst ' + i)))
    await page.waitForFunction(() => document.querySelector('dialog [aria-label=Recipient] option:checked')?.text.startsWith('Burst'))
    await pause(200)
  })
  const burst = await measure('8 publishes')
  assert.deepEqual(burst,{state:1,inbox:1,ack:0,rows:0,detail:0,pane:0})
  const subject = page.getByLabel('Subject')
  await subject.fill('Example')
  await composeText(subject,async () => {
    await send('Second')
    await see('Second')
  })
  if (process.env.EVIDENCE) await page.screenshot({path:join(process.env.EVIDENCE,'compose-'+width+'.png')})
  await preserve(subject,async () => {
    await host.publish({endpoints:[]})
    await page.waitForFunction(() => document.querySelector('dialog [type=submit]').disabled)
    assert.equal(await page.getByLabel('Recipient').inputValue(),'')
    await publish('Restored')
    await page.waitForFunction(() => document.querySelector('dialog [aria-label=Recipient] option:last-child')?.text.includes('Restored'))
    assert(await button('Send').isDisabled())
  })
  await click('Close')
  await page.locator('.row').filter({hasText:'First'}).click()
  await click('Reply')
  await text.fill('Reply')
  await composeText(text,async () => {
    await publish('During reply')
    await send('Third')
    await page.waitForFunction(() => document.querySelector('.rows').textContent.includes('Third'))
  })
  await preserve(text,async () => {
    await page.context().setOffline(true)
    await page.locator('.connection').getByText(/Last synced/).waitFor()
    assert(await button('Send').isDisabled())
    await page.context().setOffline(false)
    await page.waitForFunction(() => !document.querySelector('dialog [type=submit]').disabled)
  })
  await click('Close')
  if (width === 390) await click('Back to inbox')
  if (width === 390) await click('Search')
  const search = page.getByRole('searchbox')
  await search.fill('Find')
  await preserve(search,async () => {
    await page.evaluate(() => new Promise(resolve => {
      socket.addEventListener('close',() => resolve(),{once:true})
      socket.close()
    }))
    await send('Find me')
    await see('Find me')
  })
  await click('Close')
  await click('Agents')
  const directory = page.getByRole('searchbox',{name:'Search agents'})
  await directory.fill('sample')
  await directory.evaluate(node => node.setSelectionRange(1,4,'backward'))
  await preserve(directory,async () => {
    await publish('Search update')
    await see('Search update')
  })
  await click('Message')
  await text.fill('From the directory')
  await composeText(text,async () => {
    await publish('Directory update')
    await see('Directory update')
    assert.match(await page.getByLabel('Recipient').evaluate(node => node.selectedOptions[0].text),/^Directory update/)
  })
  await click('Close')
  const agent = (status,readOnly) => host.publish({endpoints:[
    {address:'sample',project:'general',title:'Directory agent',capabilities:['message'],status,readOnly}
  ]})
  await agent('running',true)
  await see('Running')
  // A Read agent can receive mail, but its previous sends must match Hub inbox filtering.
  assert(await button('Message').isEnabled())
  await click('Inbox')
  assert.equal(await page.locator('.row').count(),0)
  await click('Agents')
  await agent('idle',true)
  await see('Idle')
  assert.equal(await page.getByText('Running',{exact:true}).count(),0)
  await agent(undefined,false)
  await page.locator('.agent .metadata').filter({hasText:/Running|Idle/}).waitFor({state:'detached'})
  await click('Message')
  await text.fill('Keep this unsent')
  await host.publish({endpoints:[]})
  await page.locator('.agent').waitFor({state:'detached'})
  assert(await button('Send').isDisabled())
  assert.equal(await text.inputValue(),'Keep this unsent')
  await click('Close')
  await agent('running',false)
  await see('Running')
  const grant = value => manage('grant',{id,project:'general',value})
  await grant('read')
  await page.locator('.agent').waitFor({state:'detached'})
  assert.equal(await button('Message').count(),0)
  await click('Inbox')
  await click('general')
  assert(await button('Compose').isDisabled())
  await grant('off')
  await page.locator('.tabs button[value=general]').waitFor({state:'detached'})
  await click('Agents')
  assert.equal(await page.locator('.agent').count(),0)
  await grant('inherit')
  await see('Running')
  console.log(width,'directory status, Read, Deny and restored access passed')
  await click('Hosts')
  const notes = page.getByLabel(/Personal notes/).first()
  await notes.fill('Private')
  await Promise.all([page.keyboard.type(' notes',{delay:65}),publish('Renamed','Updated host')])
  await see('Updated host')
  assert.equal(await notes.inputValue(),'Private notes')
  await composeText(notes,async () => {
    await publish('Live notes','Updated during composition')
    await see('Updated during composition')
  })
  await page.locator('.masthead').getByRole('button',{name:'Settings',exact:true}).click()
  await page.getByLabel('Digest').check()
  const quiet = page.getByLabel('Quiet from')
  await quiet.selectOption('19')
  await quiet.focus()
  await preserve(quiet,async () => {
    await manage('grant',{id,project:'extra',value:'read'})
    await see('Read only')
    assert(await page.getByLabel('Digest').isChecked())
    assert.equal(await quiet.inputValue(),'19')
  })
  const draft = await notes.inputValue()
  await click('Back to Hosts')
  assert.equal(await notes.inputValue(),draft)
  await notes.fill('Local note')
  await manage('revoke',{id})
  await see('Pair this device')
  assert.equal(await page.locator('textarea').count(),0)
  assert.equal(await page.evaluate(async () => !!await (await import('/store.js')).load('cache')),false)
  console.log(width,'typing, selection, IME, changes, offline, reconnect, settings and revocation passed')
  assert.deepEqual(errors,[])
  await page.close()
}

async function main() {
  const dir = mkdtempSync(join(tmpdir(),'live-'))
  const binary = process.env.SWITCHBOARD_BINARY || join(dir,'switchboard')
  const env = {...process.env, SWITCHBOARD_DATA:join(dir,'data')}
  const hub = (...args) => execFileSync(binary,args,{env,encoding:'utf8'}).trim()
  const browser = await chromium.launch({executablePath:'/usr/bin/chromium',args:['--no-sandbox']})
  try {
    if (!process.env.SWITCHBOARD_BINARY) execFileSync('go',['build','-o',binary,'.'])
    const listener = createServer().listen(0,'127.0.0.1')
    await once(listener,'listening')
    const address = '127.0.0.1:' + listener.address().port
    listener.close()
    const url = 'http://' + address
    const code = hub('setup','--url',url,'--listen',address).match(/(\d{8})$/)[1]
    hub('start')
    try {
      const host = connect(await pair(url,code,'desk','host'))
      for (const width of [1440,390]) await test(browser,url,host,width)
    } finally { hub('stop') }
  } finally { await browser.close(); rmSync(dir,{recursive:true,force:true}) }
}
main().catch(error => {console.error(error); process.exitCode=1})
