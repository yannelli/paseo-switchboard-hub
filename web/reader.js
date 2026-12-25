import {button, dialog, el, field, form, icon, input, modal, notify, select, stamp} from './ui.js'
import {destinations, stale, threads, writable} from './model.js'

export function address({alias, peer}) {
  return alias === 'owner' ? peer.name : `${alias}@${peer.name}`
}
export function symbol({root, latest, section, peer}) {
  if (root.kind === 'observe') return {name:'Bot', label:'Read only'}
  if (latest.kind === 'error') return {name:'Warning', label:'Error'}
  if (latest.kind === 'result') return {name:'Done', label:'Result'}
  if (latest.kind === 'action') return {name:'Clock', label:'Pending'}
  if (latest.from !== peer.id) return {name:'Clock', label:'Sent'}
  if (section === 'Decisions' || latest.kind === 'ask') return {name:'Decisions', label:'Question'}
  if (section === 'Work') {
    if (['working','doing'].includes(root.body.status)) return {name:'Bot', label:'Working'}
    if (root.body.status === 'watching') return {name:'Clock', label:'Watching'}
    return {name:'Work', label:root.body.status === 'inbox' ? 'Review' : 'Task'}
  }
  if (latest.kind === 'reply') return {name:'Reply', label:'Reply'}
  if (latest.kind === 'delegate') return {name:'Bot', label:'Delegation'}
  return {name:'Threads', label:'Message'}
}
export function canReply(app, group) {
  return !app.offline && group && group.root.kind !== 'observe' && !group.snapshot && writable(app.cache.state,group.root.project) &&
    group.latest.from !== app.cache.state.self.id && !['error','result'].includes(group.latest.kind)
}
export function compose(app, initial, reply) {
  if (app.offline) return notify('Reconnect to send messages.')
  const choices = destinations(app.cache.state)
  if (!choices.length && !reply) return notify('No writable host projects.')
  const project = select('Project', [...new Set(choices.map(c => c.project))].map(p => [p,p]), initial?.project)
  const recipient = select('Recipient', [])
  const kind = select('Send as', [['message','Message'],['ask','Ask'],['delegate','Delegate']])
  const hint = el('p','muted')
  function explain() {
    const {peer, endpoint} = choices[recipient.value]
    const capabilities = endpoint.capabilities?.length ? `Supports: ${endpoint.capabilities.join(', ')}` : ''
    hint.textContent = [stale(peer) ? 'Host offline or stale' : '', capabilities].filter(Boolean).join(' · ')
  }
  function routes() {
    recipient.replaceChildren()
    choices.forEach(({project: scope, endpoint, peer}, index) => {
      if (scope !== project.value) return
      const label = `${endpoint.address}@${peer.name}`
      recipient.add(new Option(endpoint.title ? `${endpoint.title} · ${label}` : label, index, false,
        initial?.peer?.id === peer.id && initial.endpoint.address === endpoint.address))
    })
    explain()
  }
  recipient.onchange = explain
  project.onchange = routes
  if (!reply) routes()
  const title = input({required: true, maxLength: 160, pattern: '.*\\S.*'})
  const text = Object.assign(el('textarea'), {rows: 5, required: true, maxLength: 16000})
  const editor = form(() => app.run(async () => {
    if (!text.value.trim()) return notify('Enter a message.')
    if (reply && !canReply(app, threads(app.cache,app.marks).find(group => group.key === reply.key))) {
      return notify('This thread no longer accepts replies.')
    }
    const route = reply ? {to: reply.peer.id, project: reply.root.project, target: reply.alias,
      thread: reply.root.thread, kind: 'reply'} : {to: choices[recipient.value].peer.id,
      project: project.value, target: choices[recipient.value].endpoint.address, kind: kind.value}
    const body = {title: reply ? reply.root.body.title : title.value.trim(), text: text.value.trim()}
    if (new Blob([JSON.stringify(body)]).size > 24576) return notify('Message exceeds 24 KB.')
    await app.send({...route, body})
    dialog.close()
    notify('Sent to hub.')
  }, 'Could not send. Check access and connection.'),
  ...(reply ? [el('p', 'muted', `${address(reply)} · ${reply.root.project}`)] : [
    el('div', 'pair', field('Project', project), field('Send as', kind)), field('Recipient', recipient), hint,
    field('Subject', title)]), field('Message', text), button('Send', null, 'primary','Send'))
  modal(reply ? 'Reply' : 'Compose', editor)
}

function dispatchActions(app, group) {
  const {root, latest, peer} = group
  const {revision, itemId} = root.body
  if (latest.kind === 'action' && latest.body.revision === revision) {
    return el('p', 'pending', `Waiting for ${peer.name} to confirm.`)
  }
  if (peer.projects[root.project] !== 'full' || root.body.actions !== true) {
    return el('p', 'muted', 'Source is read-only.')
  }
  function request(action) {
    const answer = action === 'answer'
    const title = answer ? 'Answer' : 'Mark done'
    const note = input({required: true, maxLength: 240, pattern: '.*\\S.*'})
    modal(title, form(() => app.run(async () => {
      const current = threads(app.cache,app.marks).find(item => item.key === group.key)
      if (current?.root.id !== root.id || current.latest.id !== latest.id) {
        dialog.close()
        return notify('Item changed. Review it before retrying.')
      }
      const body = {title, text: '', itemId, revision, action}
      if (answer) body.note = note.value.trim()
      await app.send({to: root.from, target: 'owner', project: root.project, thread: root.thread, kind: 'action', body})
      dialog.close()
      notify('Request sent to source.')
    }, 'Could not send request.'), el('p', '', root.body.title), answer && field('Decision', note),
    el('p', 'muted', answer ? 'Records your answer and returns this to To do.' : `Request completion on ${peer.name}.`),
    button(answer ? 'Record answer' : title, null, 'primary')))
  }
  return el('div', 'line', group.section === 'Decisions' && button('Answer', () => request('answer'), 'primary','Reply'),
    button('Mark done', () => request('done'), group.section === 'Decisions' ? '' : 'primary', 'Handled'))
}
function snapshotDetails(group) {
  const {body} = group.root
  const metadata = el('dl')
  for (const [key, value] of [['Status', body.status], ['Reference', body.ref], ['Revision', body.revision]]) {
    if (value != null && value !== '') metadata.append(el('dt','',key), el('dd','',value))
  }
  const details = el('section', 'stack', el('div','question',
    el('strong','line',icon('Bot'),body.owner || address(group)), el('p', 'body', body.text)))
  if (body.url && URL.canParse(body.url)) {
    const url = new URL(body.url)
    if (url.protocol === 'https:' && !url.username && !url.password) {
      details.append(Object.assign(el('a','',`Open ${url.hostname}`), {href:url.href, target:'_blank', rel:'noopener noreferrer'}))
    }
  }
  details.append(el('details', '', el('summary','','Dispatch details'), metadata,
    body.history?.length > 0 && el('h3','','History'),
    body.history?.length > 0 && el('ul', '', ...body.history.map(entry => el('li', '', entry)))))
  if (group.latest.kind === 'error') details.append(el('p','warning',group.latest.body.text || group.latest.body.title))
  return details
}
function agentReader(group) {
  const {root, messages, destination} = group
  const content = el('article','stack',el('div','title',el('h2','',root.body.title),
    el('div','metadata',el('span','line Bot',icon('Bot'),'Read only'),el('span','','Agent threads'))))
  for (const message of messages) {
    const [author, recipient] = message.from === group.peer.id ? [group, destination] : [destination, group]
    content.append(el('section','message',
      el('div','bar',el('strong','',address(author)),el('time','muted',stamp(message.created))),
      el('p','muted',`To ${address(recipient)} · ${message.body.status}`),
      message.body.title !== root.body.title && el('h3','',message.body.title),
      el('p','body',message.body.text)))
  }
  return content
}
export function reader(app, group, update) {
  const {root, peer, snapshot, messages} = group
  if (root.kind === 'observe') return agentReader(group)
  const {name,label} = symbol(group)
  const content = el('article', 'stack', el('div','title',el('h2', '', root.body.title),
    el('div','metadata',el('span',`line ${name}`,icon(name),label),
      snapshot && root.body.owner && el('span','',address(group)),el('time','',stamp(group.latest.created))),
    stale(peer) && el('p','warning',`Last seen: ${peer.seen ? stamp(peer.seen) : 'unknown'}`)))
  if (snapshot) content.append(snapshotDetails(group))
  else for (const message of messages) {
    const outbound = message.from === app.cache.state.self.id
    content.append(el('section', 'message',
      el('div','bar', el('strong','',outbound ? 'You' : address(group)),
        messages.length > 1 && el('span','muted',`${message.kind} · ${stamp(message.created)}`)),
      message !== root && message.body.title !== root.body.title && el('h3','',message.body.title),
      el('p', message.kind === 'error' ? 'body warning' : 'body', message.body.text)))
  }
  const canWrite = writable(app.cache.state, root.project)
  const actions = el('footer', 'line')
  if (app.offline || !canWrite) actions.append(el('p','muted',app.offline ? 'Offline' : 'Read only'))
  else if (snapshot) actions.append(dispatchActions(app,group))
  else if (canReply(app,group)) actions.append(button('Reply', () => compose(app,null,group), 'primary','Reply'))
  else if (group.latest.from === app.cache.state.self.id) actions.append(el('p','muted','Waiting for reply'))
  if (!snapshot && !group.handled) actions.append(button('Mark handled', () => app.run(async () => {
    await app.mark(group, 'handled')
    update()
  }), '', 'Handled'))
  if (actions.childNodes.length) content.append(actions)
  return content
}
