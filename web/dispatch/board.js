import {$, button, el, icon, notice} from './ui.js'
import {capture, details} from './details.js'

const labels = {inbox: 'Inbox', todo: 'Tasks', activity: 'Activity', working: 'Working', done: 'Handled', watching: 'Watching'}
const wide = matchMedia('(min-width: 1024px)')
let data, selected, project, save, currentItem, currentProject
let queue = 'inbox'
const query = $('#query')

function age(at) {
  const minutes = Math.floor((Date.now() - Date.parse(at)) / 60000)
  if (minutes < 1) return 'now'
  if (minutes < 60) return minutes + 'm'
  if (minutes < 1440) return Math.floor(minutes / 60) + 'h'
  return Math.floor(minutes / 1440) + 'd'
}

function rank(item) {
  const group = item.status === 'decision' ? item.reason === 'risk' ? 0 : 1 : 2
  return group * 3 + ({high: 0, normal: 1, low: 2}[item.priority || 'normal'])
}

function tab(label, active, click, mark) {
  const node = button(label, click)
  node.setAttribute('aria-pressed', active)
  node.prepend(mark)
  return node
}

function go(next) {
  queue = next
  query.value = ''
  $('header').classList.remove('search')
  reset()
}

function reset() {
  selected = null
  $('#list').scrollTop = 0
  render()
}

function open(item) {
  if (!wide.matches && !history.state?.detail) history.pushState({detail: true}, '')
  selected = item.id
  render()
}

function row({item, event}, current, name) {
  const node = button('', () => open(item), 'entry')
  const type = event ? 'activity' : item.status === 'inbox' ? 'review' : item.reason === 'risk' ? 'risk' : item.status
  node.classList.add(type)
  node.setAttribute('aria-pressed', current)
  const copy = el('span')
  copy.append(el('strong', item.title))
  const summary = event?.text || item.question || (item.status === 'inbox' && item.summary)
  if (summary && summary !== item.title) copy.append(el('span', summary))
  const meta = [event?.actor || (item.question ? type === 'risk' ? 'Risk' : 'Question' : item.owner), name,
    item.ref, item.category, item.priority === 'high' && 'High'].filter(Boolean)
  copy.append(el('small', meta.join(' · ')))
  node.append(icon(type, type === 'todo' && item.icon), copy, el('small', age(event?.at ?? item.updatedAt)))
  return node
}

function render(live = false) {
  if (!data) return
  const {items, projects} = data
  const names = new Map(projects.map(p => [p.id, p]))
  if (!names.has(project)) project = null
  const tabs = $('#projects')
  tabs.replaceChildren(tab('All', !project, () => { project = null; reset() }, icon('all')))
  for (const p of projects) {
    const count = items.filter(i => i.projectId === p.id && i.status === 'decision').length
    tabs.append(tab(p.name + (count ? ' ' + count : ''), project === p.id,
      () => { project = p.id; reset() }, icon('project', p.icon)))
  }
  const scope = items.filter(i => !project || i.projectId === project)
  const matches = (item, key) => item.status === key || key === 'inbox' && item.status === 'decision'
  const count = key => scope.filter(i => matches(i, key)).length
  const terms = query.value.toLowerCase().trim().split(/\s+/).filter(Boolean)
  const entries = terms.length ? scope.filter(item => {
    const text = (names.get(item.projectId).name + ' ' + JSON.stringify(item)).toLowerCase()
    return terms.every(word => text.includes(word))
  }).map(item => ({item})) : queue === 'activity' ?
    scope.flatMap(item => item.history.map(event => ({item, event}))) :
    scope.filter(i => matches(i, queue)).map(item => ({item}))
  entries.sort((a,b) => a.event ? Date.parse(b.event.at) - Date.parse(a.event.at) :
    rank(a.item) - rank(b.item) || Date.parse(b.item.updatedAt) - Date.parse(a.item.updatedAt))
  const active = scope.find(i => i.id === selected) || (wide.matches && entries[0]?.item)
  $('main').classList.toggle('detail', !!active)
  const add = button('', create, 'primary')
  add.append(icon('add'))
  add.setAttribute('aria-label', 'Add task')
  $('#queues').replaceChildren(...['inbox', 'todo', 'activity'].map(key =>
    tab(labels[key] + (count(key) ? ' ' + count(key) : ''), key === queue && !terms.length,
      () => go(key), icon(key))), add)
  const list = $('#list')
  const offset = list.scrollTop
  list.replaceChildren()
  let prior
  for (const entry of entries) {
    const {item,event} = entry
    const title = terms.length ? 'Results' : event ? new Date(event.at).toLocaleDateString() :
      queue !== 'inbox' ? labels[queue] : item.status === 'decision' ? 'Decisions' : 'Reviews'
    if (prior !== title) {
      const heading = el('h2', title)
      if (queue === 'inbox' && !terms.length) heading.append(el('small', title === 'Decisions' ?
        count('decision') : count('inbox') - count('decision')))
      list.append(heading)
    }
    prior = title
    list.append(row(entry, item === active, names.get(item.projectId).name))
  }
  if (!entries.length) list.append(el('h2', terms.length ? 'No matches' : labels[queue]),
    el('p', terms.length ? 'Try another search.' : 'No items here yet.'))
  if (!terms.length && queue === 'inbox') {
    for (const key of ['working', 'watching', 'done']) {
      if (!count(key)) continue
      const link = button(labels[key], () => go(key), 'link')
      link.prepend(icon(key))
      link.append(el('small', count(key) + '  ›'))
      list.append(link)
    }
  }
  list.scrollTop = offset
  const source = names.get(active?.projectId)
  const same = live === true && active && active.id === currentItem?.id && active.projectId === currentItem.projectId
  const changed = same && (currentItem.revision !== active.revision || currentItem.stale !== active.stale)
  const unchanged = same && !changed && JSON.stringify(currentProject) === JSON.stringify(source)
  currentItem = active
  currentProject = source
  if (unchanged) return
  if (!active) $('article').replaceChildren(el('h2', 'Select a task or decision'))
  else details($('article'), active, source, () => history.state?.detail ? history.back() : reset(),
    save, same, changed)
}

function create() {
  capture(data.projects, project, save)
}

export function update(board, submit, applied) {
  const field = $('article input')
  const dialog = $('dialog')
  const editing = field && (field.value || field === document.activeElement)
  if (!applied && currentItem && (editing || dialog.open)) selected = currentItem.id
  if (dialog.open && data) {
    const scopeChanged = data.projects.some(p => !board.projects.some(next => next.id === p.id))
    const picker = dialog.querySelector('select[aria-label="Agent"]')
    if (scopeChanged) {
      dialog.close()
      dialog.replaceChildren()
    } else if (picker) {
      const item = board.items.find(i => i.id === picker.dataset.item)
      const agents = board.projects.find(p => p.id === item?.projectId)?.agents
      if (!item || item.stale || String(item.revision) !== picker.dataset.revision ||
          !agents?.some(a => a.id === picker.value)) {
        dialog.close()
        notice('Assignment changed. Review before assigning.')
      }
    }
  }
  data = board
  save = submit
  if (applied) {
    selected = null
    if (applied.action === 'create') {
      project = applied.projectId
      go('todo')
      return
    }
  }
  render(!applied)
}

export function clear() {
  data = project = selected = save = currentItem = currentProject = null
  queue = 'inbox'
  query.value = ''
  for (const path of ['#projects', '#queues', '#list', 'article', 'dialog']) $(path).replaceChildren()
  $('dialog').close()
}
export function inbox() {
  if ($('dialog').open || $('article input')?.value || query.value || document.activeElement?.tagName === 'INPUT') return
  project = null
  go('inbox')
}
$('#add').onclick = create
$('#find').append(icon('find'))
$('#settings').append(icon('settings'))
$('#find').onclick = () => {
  if ($('header').classList.toggle('search')) query.focus()
  else { query.value = ''; reset() }
}
query.oninput = reset
wide.onchange = () => render(true)
window.onpopstate = reset
