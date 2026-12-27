// Run from this checkout with compatible plugin worktrees alongside it.
const assert = require('node:assert/strict')
const {spawn, execFileSync} = require('node:child_process')
const {once} = require('node:events')
const {mkdirSync, mkdtempSync, rmSync, writeFileSync} = require('node:fs')
const {createServer} = require('node:net')
const {tmpdir} = require('node:os')
const {join, resolve} = require('node:path')
const {setTimeout: wait} = require('node:timers/promises')
const {createHostClient} = require('@getpaseo/client/node')
const {chromium} = require('playwright')

async function port() {
  const listener = createServer().listen(0, '127.0.0.1')
  await once(listener, 'listening')
  const port = listener.address().port
  listener.close()
  return port
}

async function ready(url) {
  for (let n = 0; n < 100; n++) {
    try { await fetch(url, {redirect: 'manual'}); return }
    catch (error) { if (n === 99) throw error }
    await wait(100)
  }
}

function seed(home) {
  const dir = join(home, 'plugin-data', 'paseo-dispatch')
  mkdirSync(dir, {recursive:true, mode:0o700})
  const at = new Date().toISOString()
  const items = [
    ['Confirm release window','decision','Can we publish after the morning review?','Atlas'],
    ['Choose archive format','decision','Should exports include original images?','Studio'],
    ['Review import changes','inbox','Check the new date parser.','Atlas'],
    ['Correct preview spacing','inbox','The preview now follows the device width.','Studio'],
    ['Check export columns','working','Two columns are missing.','Studio'],
    ['Prepare release notes','todo','Collect approved changes.','Atlas'],
    ['Update test fixture','done','Added a second account.','Atlas'],
    ['Not shared','inbox','Never publish','Private'],
  ].map(([title,status,summary,projectId],i) => ({
    title,status,summary,projectId,id:'task-'+i,revision:1,kind:'todo',source:'agent',
    reason:i===0?'risk':i===1?'ambiguous':null,question:i<2?summary:undefined,
    ref:null,url:null,owner:'Reviewer',agentId:'synthetic-agent',createdAt:at,updatedAt:at,
    history:[{at,actor:'Reviewer',text:summary}],
  }))
  const projects = ['Atlas','Studio','Private'].map(id => ({id,name:id,roots:[join(home,id)]}))
  const patch = {lastRun:null,repos:0,error:null,stale:true,runs:[]}
  writeFileSync(join(dir,'board.json'), JSON.stringify({projects,items,patch,tokens:{}}), {mode:0o600})
}

async function exercise(browser,url,hub,rpc,hostFingerprint) {
  const page = await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true})
  const errors = []
  page.on('pageerror', error => { errors.push(error); console.error(error.message) })
  page.setDefaultTimeout(18000)
  const cdp = await page.context().newCDPSession(page)
  const editors = await require('./dispatch-editors.cjs')(page, cdp, rpc)
  await cdp.send('WebAuthn.enable')
  await cdp.send('WebAuthn.addVirtualAuthenticator',{options:{
    protocol:'ctap2',transport:'internal',hasResidentKey:true,hasUserVerification:true,
    isUserVerified:true,automaticPresenceSimulation:true,
  }})
  const button = name => page.getByRole('button',{name,exact:true})
  const shot = async name => {
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    if (process.argv[2]) await page.screenshot({path:join(process.argv[2], name+'.png')})
  }
  await page.goto(url+'/mark.svg')
  await page.evaluate(async () => {
    await caches.open('switchboard-shell-9')
    await caches.open('dispatch-shell-2')
  })
  await page.goto(url)
  await page.evaluate(async () => {await navigator.serviceWorker.ready})
  assert.deepEqual(await page.evaluate(() => caches.keys()),['dispatch-shell-2','switchboard-shell-10'])
  await page.goto(url+'/dispatch/')
  await page.evaluate(async code => {await (await import('/master.js')).masterProof(code)},hub('master-code'))
  await page.waitForFunction(async () => (await navigator.serviceWorker.getRegistration())?.active?.scriptURL.endsWith('/dispatch/sw.js') &&
    navigator.serviceWorker.controller?.scriptURL.endsWith('/dispatch/sw.js'))
  assert.deepEqual(await page.evaluate(() => caches.keys()),['switchboard-shell-10','dispatch-shell-3'])
  const install = await page.evaluate(async () => {
    const manifest = await (await fetch(document.querySelector('link[rel=manifest]').href)).json()
    const apple = document.querySelector('link[rel=apple-touch-icon]')
    const sizes = await Promise.all([...manifest.icons,{src:apple.href}].map(async icon => {
      const image = new Image()
      image.src = icon.src
      await image.decode()
      return image.width
    }))
    const registration = await navigator.serviceWorker.getRegistration()
    return {manifest,sizes,scope:registration.scope,worker:registration.active.scriptURL}
  })
  for (const field of ['id','scope','start_url']) assert.equal(install.manifest[field],'/dispatch/')
  assert.equal(install.manifest.display,'standalone')
  assert.equal(install.scope,url+'/dispatch/')
  assert.equal(install.worker,url+'/dispatch/sw.js')
  assert.deepEqual(install.sizes,[192,512,180])
  await shot('sign-in')
  hub('strict','on')
  await button('Sign in with passkey').click()
  const code = page.locator('#pairing code')
  await code.waitFor()
  const fingerprint = await code.innerText()
  assert.match(fingerprint,/^[A-F0-9]{20}$/)
  await page.getByText('Waiting for hub approval…').waitFor()
  const pending = JSON.parse(hub('status')).Devices.find(d => d.Status==='pending')
  assert.equal(pending.Fingerprint,fingerprint)
  hub('approve',pending.ID)
  await page.getByText('Waiting for an authorized host…').waitFor()
  console.log('Strict approval and phone fingerprint passed')
  hub('strict','off')
  const access = {fingerprint,projects:['Atlas','Studio'],assignments:false}
  const grant = (previous,set) => rpc('dispatch.phone',{previous,set})
  assert.equal((await rpc('dispatch.phone')).access,null)
  assert.equal(await page.evaluate(() => document.cookie),'')
  await grant(null,access)
  const connect = button('Connect to synthetic-host')
  await connect.waitFor()
  assert.equal(await code.innerText(),hostFingerprint)
  await connect.click()
  await button('Inbox 4').waitFor()
  assert(!(await page.locator('body').innerText()).includes('Not shared'))
  const wrong = await browser.newPage()
  await wrong.goto(url+'/dispatch/')
  assert.equal(await wrong.evaluate(async () => (await fetch('api/sync',{
    method:'POST',headers:{'Content-Type':'application/json'},body:'{}',
  })).status),401)
  await wrong.close()
  await shot('phone-inbox')
  await page.setViewportSize({width:1280,height:840})
  await shot('desktop-inbox')
  await editors.reconnect()
  await editors.search()
  await page.setViewportSize({width:768,height:900})
  await shot('tablet-inbox')
  await page.setViewportSize({width:320,height:750})
  await button('Studio 1').click()
  await button('Inbox 2').waitFor()
  await shot('compact-inbox')
  await button('All').click()
  await page.setViewportSize({width:390,height:844})
  await page.getByText('Confirm release window',{exact:true}).first().click()
  await shot('decision')
  await editors.composition()
  await page.getByPlaceholder('Your answer').fill('Wait until Friday.')
  await button('Answer').click()
  await button('Inbox 3').waitFor()
  const board = () => rpc('dispatch.board')
  const item = (await board()).items.find(i => i.id==='task-0')
  assert.equal(item.status,'todo')
  assert.equal(item.history[0].text,'Wait until Friday.')
  console.log('Master sign-in, isolation, install metadata and phone answer passed')
  await button('Add task').click()
  await page.getByPlaceholder('Task title').fill('Verify new release')
  await editors.preserve(page.getByPlaceholder('Task title'))
  assert(await page.locator('dialog').evaluate(n => n.open))
  console.log('New task dialog and keyboard selection survived a source change')
  await page.locator('dialog').getByText('Add task',{exact:true}).last().click()
  await page.getByText('Verify new release',{exact:true}).waitFor()
  const created = (await board()).items.find(i => i.title==='Verify new release')
  assert(created)
  await page.getByText('Verify new release',{exact:true}).click()
  await page.getByPlaceholder('Add a note').fill('Draft')
  const note = page.getByPlaceholder('Add a note')
  await editors.preserve(note)
  await editors.preserve(note, async () => {
    await rpc('dispatch.change',{action:'note',id:created.id,revision:created.revision,note:'Local update'})
    await page.getByText('Local update',{exact:true}).waitFor()
  })
  console.log('Note retained its node, focus and selection across unrelated and stale revisions')
  assert(await page.locator('.actions').evaluate(node => node.inert))
  await button('Item changed. Use latest revision').click()
  assert.equal(await page.getByPlaceholder('Add a note').inputValue(),'Draft')
  await button('Mark handled').click()
  await button('Activity').waitFor()
  await button('Activity').click()
  await page.getByText('Local update',{exact:true}).first().waitFor()
  await shot('activity')
  await page.context().grantPermissions(['notifications'],{origin:url})
  const worker = page.context().serviceWorkers().find(w => w.url().endsWith('/dispatch/sw.js'))
  // Headless Chromium has no OS notification center. Capture the native API call.
  await worker.evaluate(() => {
    self.registration.showNotification = async (title, options) => { self.shown = {title, ...options} }
  })
  const registered = new Promise(resolve => cdp.on('ServiceWorker.workerRegistrationUpdated',({registrations}) => {
    const worker = registrations.find(r => r.scopeURL === url+'/dispatch/')
    if (worker) resolve(worker.registrationId)
  }))
  await cdp.send('ServiceWorker.enable')
  await cdp.send('ServiceWorker.deliverPushMessage',{origin:url,registrationId:await registered,data:'{}'})
  for (let i=0; i<30 && !await worker.evaluate(() => self.shown); i++) await wait(100)
  assert.deepEqual(await worker.evaluate(() => self.shown), {
    title:'Dispatch',body:'New inbox activity',icon:'/dispatch/icon-192.png',tag:'dispatch',
  })
  console.log('Generic Dispatch worker notification passed')
  await button('Settings').click()
  await button('Lock').click()
  await button('Sign in with passkey').click()
  await button('Inbox 3').waitFor()
  assert(await page.evaluate(async () => {
    const names = await caches.keys()
    const entries = await (await caches.open(names.find(n => n.startsWith('dispatch-shell-')))).keys()
    return entries.length > 8 && entries.every(r => !r.url.includes('/api/')) && !localStorage.length
  }))
  await button('Add task').click()
  await page.getByPlaceholder('Task title').fill('Unsaved private draft')
  await grant(access,null)
  await page.getByText('Waiting for an authorized host…').waitFor()
  assert.equal(await page.locator('article').innerText(),'')
  assert.equal(await page.locator('dialog input').count(),0)
  await grant(null,access)
  await button('Inbox 3').waitFor()
  hub('master-remove')
  await page.getByText('Phone access revoked.').waitFor()
  assert.equal(await page.locator('article').innerText(),'')
  editors.verify()
  assert.deepEqual(errors,[])
  await require('./dispatch-editors.cjs').assignment(browser,url)
  await require('./dispatch-editors.cjs').fallback(browser,url)
  console.log('Two-way sync, history, lock, shell isolation and both revocations passed')
}

async function check(dir) {
  const addr = '127.0.0.1:' + await port()
  const env = {HOME:dir,PASEO_HOME:join(dir,'paseo'),SWITCHBOARD_DATA:join(dir,'hub'),TMPDIR:dir,
    PATH:process.env.PATH,PASEO_RELAY_ENABLED:'false',PASEO_SERVICE_PROXY_ENABLED:'false',PASEO_LISTEN:addr,
    PASEO_DICTATION_ENABLED:'false',PASEO_VOICE_MODE_ENABLED:'false',PASEO_PLUGIN_REGISTRY:'http://'+addr}
  const exe = join(dir,'switchboard')
  execFileSync('go',['build','-o',exe,'.'])
  const hub = (...args) => execFileSync(exe,args,{env,encoding:'utf8'}).trim()
  const hubPort = await port()
  const url = 'http://localhost:' + hubPort
  hub('setup','--url',url,'--listen','127.0.0.1:'+hubPort)
  seed(env.PASEO_HOME)
  writeFileSync(join(env.PASEO_HOME,'config.json'), JSON.stringify({pluginsEnabled:true}))
  const client = createHostClient(addr,{clientId:crypto.randomUUID(),clientType:'cli'})
  const children = [spawn(exe,['serve'],{env,stdio:['ignore','ignore','inherit']}),
    spawn('paseo',['daemon','run','--home',env.PASEO_HOME],{env,stdio:['ignore','ignore','inherit']})]
  let browser
  try {
    await Promise.all([ready(url+'/health'), ready('http://'+addr)])
    await client.connect()
    for (const plugin of ['paseo-dispatch','paseo-switchboard']) {
      await client.installDirectoryPlugin(resolve('..',plugin))
      for (let i = 0; i < 60; i++) {
        const row = (await client.listPlugins()).find(p => p.id === plugin)
        if (row?.status === 'running') break
        if (row?.status === 'failed' || i === 59) throw new Error(JSON.stringify(row))
        await wait(150)
      }
    }
    const rpc = (method, input = {}) => client.invokePluginRpc('paseo-'+method.split('.')[0],method,input)
    const {revision} = await rpc('switchboard.view')
    const paired = await rpc('switchboard.change',{revision,change:{action:'pair',url,name:'synthetic-host',code:hub('pair')}})
    assert.equal(paired.error,'')
    assert.equal((await rpc('dispatch.board')).items.length,8)
    console.log('Isolated plugin RPCs and host pairing passed')
    browser = await chromium.launch({executablePath:'/usr/bin/chromium',args:['--no-sandbox','--disable-background-networking']})
    await exercise(browser,url,hub,rpc,paired.view.device.fingerprint)
  } finally {
    await browser?.close()
    await client.close()
    await Promise.all(children.map(async child => {
      if (child.exitCode === null && !child.signalCode) {child.kill('SIGINT'); await once(child,'exit')}
    }))
  }
}

const dir = mkdtempSync(join(tmpdir(),'dispatch-'))
check(dir).catch(error => { console.error(error); process.exitCode = 1 })
  .finally(() => rmSync(dir,{recursive:true,force:true}))
