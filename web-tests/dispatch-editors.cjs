const assert = require('node:assert/strict')
const {setTimeout: wait} = require('node:timers/promises')

module.exports = async function editors(page, cdp, rpc) {
  const messages = []
  let reads = 0, writes = 0
  page.on('request', request => {
    if (request.url().endsWith('/dispatch/api/sync')) {
      if (request.postDataJSON().edit) writes++
      else reads++
    }
  })
  page.on('websocket', socket => {
    assert.equal(new URL(socket.url()).pathname, '/dispatch/api/watch')
    socket.on('framereceived', ({payload}) => messages.push(payload))
  })
  await page.addInitScript(() => {
    window.WebSocket = class extends WebSocket {
      constructor(...args) {
        super(...args)
        window.watchSocket = this
      }
    }
  })

  async function unrelated() {
    const original = await page.locator('#queues').textContent()
    const before = messages.length
    await rpc('dispatch.change', {action:'create',title:'Check draft continuity',projectId:'Atlas'})
    await page.waitForFunction(text => document.querySelector('#queues').textContent !== text, original)
    assert(messages.slice(before).includes('refresh'))
  }

  async function preserve(field, change = unrelated) {
    await field.focus()
    const element = await field.elementHandle()
    const initial = await field.evaluate(node => {
      node.setSelectionRange(1, 4, 'backward')
      node.addEventListener('blur', () => {node.blurred = true})
      return node.value
    })
    await change()
    assert(await element.evaluate(node => node.isConnected && !node.blurred && document.activeElement === node))
    assert.deepEqual(await field.evaluate(node => [node.value,node.selectionStart,node.selectionEnd,node.selectionDirection]),
      [initial,1,4,'backward'])
    await page.keyboard.type('x')
    assert.equal(await field.inputValue(), initial.slice(0,1)+'x'+initial.slice(4))
    await field.fill(initial)
  }

  async function composition() {
    const field = page.getByPlaceholder('Your answer')
    await field.fill('Before After')
    const node = await field.elementHandle()
    await node.evaluate(input => {
      input.setSelectionRange(6,6)
      input.addEventListener('blur', () => { input.blurred = true })
      input.addEventListener('compositionstart', () => { input.composing = true })
      input.addEventListener('compositionend', () => { input.composing = false })
    })
    await cdp.send('Input.imeSetComposition',{text:'かな',selectionStart:1,selectionEnd:1})
    const check = () => node.evaluate(input => [
      input.isConnected, input === document.activeElement, !!input.blurred, input.composing,
      input.value, input.selectionStart, input.selectionEnd,
    ])
    const expected = [true,true,false,true,'Beforeかな After',7,7]
    assert.deepEqual(await check(),expected)
    await unrelated()
    assert.deepEqual(await check(),expected)
    await cdp.send('Input.insertText',{text:'仮名'})
    assert.equal(await field.inputValue(),'Before仮名 After')
    console.log('Live source edit during native IME: identical node, uninterrupted composition and caret')
  }

  async function reconnect() {
    const count = reads
    await wait(6100)
    assert.equal(reads,count,'idle foreground should not poll')
    assert(messages.includes('alive'))
    const next = page.waitForEvent('websocket')
    await page.evaluate(() => window.watchSocket.close())
    await next
    await page.waitForFunction(() => window.watchSocket.readyState === WebSocket.OPEN)
    await wait(250)
    assert(reads>count && reads<=count+2)
    assert(messages.every(m => m==='refresh'||m==='alive'))
    console.log('Idle socket: zero reads over 6.1s; disconnect reconciled and reconnected')
  }

  async function search() {
    const field = page.getByPlaceholder('Search Dispatch')
    await field.fill('release')
    await preserve(field)
    await field.fill('')
    console.log('Desktop search: focus, backward selection and continued keyboard input passed')
  }

  return {preserve, composition, reconnect, search, verify() {
    assert(messages.every(m => m==='refresh'||m==='alive'))
    assert.equal(writes,3,'answer, create and mark handled must each be sent exactly once')
    console.log('Three edits sent exactly once; socket frames contained only refresh/alive')
  }}
}

// Advance the browser clock with upgrades unavailable. No requests leave the page.
module.exports.fallback = async function(browser,url) {
  const page = await browser.newPage()
  try {
    await page.clock.install()
    await page.goto(url+'/dispatch/')
    await page.evaluate(async () => {
      const {watch} = await import('./watch.js')
      window.attempts = []
      window.reads = 0
      window.WebSocket = class {
        constructor() {
          attempts.push(Date.now())
          setTimeout(() => this.onclose({code:1006}), 1)
        }
        close() {}
      }
      window.stopTest = watch(() => {reads++}, () => {throw new Error('Unexpected logout')})
    })
    await page.clock.runFor(25000)
    const result = await page.evaluate(() => {
      stopTest()
      return {attempts,reads}
    })
    assert.equal(result.reads,4)
    assert.equal(result.attempts.length,5)
    for (let n=1;n<result.attempts.length;n++) {
      assert(result.attempts[n]-result.attempts[n-1] >= 1000 * 2**(n-1))
    }
    await page.clock.runFor(60000)
    assert.deepEqual(await page.evaluate(() => ({attempts,reads})),result)
    console.log('Unavailable socket: exponential retry, bounded read fallback and session cleanup passed')
  } finally {await page.close()}
}

// Exercise assignment UI without launching or prompting an actual agent.
module.exports.assignment = async function(browser,url) {
  const page = await browser.newPage({viewport:{width:1280,height:840}})
  try {
    await page.goto(url+'/dispatch/')
    await page.evaluate(async () => {
      const {update} = await import('./board.js')
      const projects = [{id:'a',name:'Atlas',agents:[{id:'agent1',name:'One'},{id:'agent2',name:'Two'}]}]
      const item = {id:'task',projectId:'a',title:'Test assignment',revision:1,status:'inbox',history:[],updatedAt:new Date().toISOString()}
      window.paint = (revision, extra) => update({projects,items:[{...item,revision},...extra]}, () => {
        throw new Error('Unexpected assignment')
      })
      document.querySelector('#gate').hidden = true
      document.querySelector('main').hidden = false
      window.paint(1,[])
    })
    await page.getByRole('button',{name:'Assign',exact:true}).click()
    const picker = page.getByLabel('Agent',{exact:true})
    await picker.selectOption('agent2')
    await picker.focus()
    const node = await picker.elementHandle()
    await page.evaluate(() => window.paint(1,[{id:'other',projectId:'a',title:'Other',status:'todo',history:[]}]))
    assert(await node.evaluate(n => n.isConnected && document.activeElement===n && n.value==='agent2' && n.closest('dialog').open))
    await page.evaluate(() => window.paint(2,[]))
    assert(!await picker.isVisible())
    await page.getByText('Assignment changed. Review before assigning.').waitFor()
    console.log('Assignment picker preserved selection and focus; stale confirmation closed')
  } finally {await page.close()}
}
