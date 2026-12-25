import {button, el, input, keyedRows, select} from './ui.js'
import {destinations, stale} from './model.js'
import {compose} from './reader.js'

function presence(route, offline) {
  if (!route.peer.online) return 'Host offline'
  if (offline) return ''
  if (stale(route.peer)) return 'Host stale'
  if (route.endpoint.status === 'running') return 'Running'
  if (route.endpoint.status === 'idle') return 'Idle'
  return ''
}

function agentRow(app) {
  const title = el('h2')
  const address = el('p','muted')
  const scope = el('span')
  const status = el('span')
  const message = button('Message', () => compose(app,row.route), '', 'Send')
  const row = el('li','agent',el('div','',title,address),el('div','metadata',scope,status),message)
  row.update = route => {
    const {peer, endpoint, project} = route
    row.route = route
    title.textContent = endpoint.title || endpoint.address
    address.textContent = `${endpoint.address}@${peer.name}`
    scope.textContent = project
    status.textContent = presence(route,app.offline)
    status.hidden = !status.textContent
    status.classList.toggle('warning',stale(peer))
    status.classList.toggle('Bot',status.textContent === 'Running')
    message.disabled = app.offline
    message.title = `Message ${address.textContent} · ${project}`
    row.search = [title.textContent,address.textContent,project,...(endpoint.capabilities || [])].join(' ').toLowerCase()
  }
  return row
}

export function agents(app, project = '') {
  const search = input({type:'search', ariaLabel:'Search agents', placeholder:'Search agents', autocomplete:'off'})
  const host = select('Host',[['','All hosts']])
  const list = el('ul')
  const empty = el('p','empty')
  const count = el('span','muted')
  count.setAttribute('role','status')
  const sheet = el('div','sheet directory',el('div','bar',el('h1','','Agents'),count),
    el('div','agent-filters',search,host),list,empty)
  const rows = keyedRows(list, route => JSON.stringify([route.peer.id,route.project,route.endpoint.address]), () => agentRow(app))
  function filter() {
    const query = search.value.trim().toLowerCase()
    let matches = 0
    for (const row of list.children) {
      const route = row.route
      row.hidden = Boolean((project && route.project !== project) || (host.value && route.peer.id !== host.value) ||
        !row.search.includes(query))
      if (!row.hidden) matches++
    }
    count.textContent = `${matches} ${matches === 1 ? 'agent' : 'agents'}`
    empty.hidden = matches > 0
    empty.textContent = list.childElementCount ? 'No matching agents.' : 'No agents available to message.'
  }
  search.oninput = host.onchange = filter
  sheet.update = scope => {
    project = scope
    const routes = destinations(app.cache.state).filter(route => route.endpoint.address !== 'owner')
    rows(routes)
    const hosts = new Map(routes.map(({peer}) => [peer.id,peer.name]))
    for (const option of [...host.options]) {
      if (!option.value) continue
      if (!hosts.has(option.value)) option.remove()
      else {
        option.text = hosts.get(option.value)
        hosts.delete(option.value)
      }
    }
    for (const [id,name] of hosts) host.add(new Option(name,id))
    filter()
  }
  sheet.update(project)
  return sheet
}
