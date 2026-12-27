// NODE_PATH=$(npm root -g) node web-tests/master.cjs [screenshots]
const {chromium} = require('playwright')
const {mkdtempSync, rmSync} = require('node:fs')
const {tmpdir} = require('node:os')
const {join} = require('node:path')
const {execFileSync} = require('node:child_process')
const {once} = require('node:events')
const {createServer} = require('node:net')
const assert = require('node:assert/strict')

async function test(browser, dir) {
  const exe = join(dir, 'switchboard')
  execFileSync('go', ['build', '-o', exe, '.'])
  const env = {...process.env, SWITCHBOARD_DATA: join(dir,'data')}
  const hub = (...args) => execFileSync(exe, args, {env, encoding:'utf8'}).trim()
  const listener = createServer().listen(0,'127.0.0.1')
  await once(listener,'listening')
  const port = listener.address().port
  listener.close()
  const url = 'http://localhost:' + port
  hub('setup','--url',url,'--listen','127.0.0.1:' + port)
  hub('start')
  try {
    let credential
    for (const width of [1280, 320, 390]) {
      const page = await browser.newPage({viewport:{width,height:800}})
      page.on('pageerror', console.error)
      page.setDefaultTimeout(5000)
      const cdp = await page.context().newCDPSession(page)
      await cdp.send('WebAuthn.enable')
      const {authenticatorId} = await cdp.send('WebAuthn.addVirtualAuthenticator', {options:{
        protocol:'ctap2',transport:'internal',hasResidentKey:true,hasUserVerification:true,
        isUserVerified:true,automaticPresenceSimulation:true,defaultBackupEligibility:true,defaultBackupState:true
      }})
      if (credential) await cdp.send('WebAuthn.addCredential',{authenticatorId,credential})
      await page.goto(url)
      const button = name => page.getByRole('button',{name,exact:true}).first()
      await button('Pair device').waitFor()
      if (process.argv[2]) await page.screenshot({path:join(process.argv[2],'login-'+width+'.png')})
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      if (width === 390) {
        await page.getByPlaceholder('0000-0000').fill(hub('pair'))
        await button('Pair device').click()
        await button('Settings').click()
        const original = JSON.parse(hub('status')).Devices.find(d => d.Name === 'browser')
        assert(original && !original.Passkey)
        await button('Use master passkey').click()
        await page.getByText('Passkey enabled',{exact:true}).waitFor()
        await button('Back to Inbox').click()
        assert(JSON.parse(hub('status')).Devices.some(d => d.ID === original.ID && d.Passkey))
      } else if (credential) await button('Sign in with passkey').click()
      else {
        await page.getByPlaceholder('0000-0000').fill(hub('master-code'))
        await button('Set up master passkey').click()
      }
      await button('Inbox').waitFor()
      await page.reload()
      await button('Use passkey').click()
      await button('Inbox').waitFor()
      const keys = await cdp.send('WebAuthn.getCredentials',{authenticatorId})
      assert.equal(keys.credentials.length,1)
      credential = keys.credentials[0]
      await require('./tokens.cjs')(page,hub,url,width)
      await page.close()
    }
    const state = JSON.parse(hub('status'))
    assert.equal(state.Master,true)
    const browsers = state.Devices.filter(d => !d.MCP)
    assert.equal(browsers.length,3)
    assert(browsers.every(d => d.Passkey && !d.Admin && d.Status === 'active'))
    hub('master-remove')
    const removed = JSON.parse(hub('status'))
    assert(!removed.Master && removed.Devices.every(d => d.Status === 'revoked'))
    console.log('Three browser profiles: enrollment, sign-in, unlock and revocation passed')
  } finally { hub('stop') }
}

async function main() {
  const dir = mkdtempSync(join(tmpdir(),'passkey-'))
  const browser = await chromium.launch({executablePath:'/usr/bin/chromium',args:['--no-sandbox']})
  try { await test(browser,dir) }
  finally { await browser.close(); rmSync(dir,{recursive:true,force:true}) }
}
main().catch(error => {console.error(error);process.exitCode=1})
