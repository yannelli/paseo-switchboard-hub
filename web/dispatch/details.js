import {button, el, icon, modal} from './ui.js'

function field(label, limit) {
  const input = el('input')
  input.placeholder = label
  input.setAttribute('aria-label', label)
  input.maxLength = limit
  return input
}

function options(label, choices) {
  const node = el('select')
  node.setAttribute('aria-label', label)
  for (const {name, id} of choices) node.add(new Option(name, id))
  return node
}

export function capture(projects, selected, save) {
  const title = field('Task title', 100)
  const summary = field('Next step (optional)', 240)
  const project = options('Project', projects)
  if (selected) project.value = selected
  const priority = options('Priority', ['normal', 'high', 'low'].map(id => ({id, name: id + ' priority'})))
  modal('Add task', title, summary, project, priority, button('Add task', () => {
    if (!title.value.trim()) return title.focus()
    save({action: 'create', title: title.value.trim(), summary: summary.value.trim() || undefined,
      priority: priority.value, projectId: project.value})
  }, 'primary'))
}

function assignment(item, project, note, save) {
  const working = item.status === 'working'
  const agents = project.agents.filter(a => !working || a.id !== item.agentId)
  const picker = options('Agent', agents.map(a => ({...a, name: a.name + ' · ' + a.id.slice(0, 8)})))
  picker.dataset.item = item.id
  picker.dataset.revision = item.revision
  modal(working ? 'Reassign task' : 'Assign task', el('strong', item.title),
    el('p', working ? 'Replace ' + item.owner + '? Their current turn will not stop.' :
      'The selected project agent will receive the task ID and can read its history.'), picker,
    button('Confirm assignment', () => save({action: 'assign', agentId: picker.value,
      replaceAgentId: working ? item.agentId : undefined, note}), 'primary'))
}

export function details(panel, item, project, back, save, same, changed) {
  // Keep the input attached: moving it or writing .value ends native IME composition.
  const existing = same && panel.querySelector('input')
  const reviewing = same && panel.querySelector('#review-change')
  const top = el('div')
  const bottom = el('div')
  if (existing) {
    panel.firstElementChild.replaceWith(top)
    panel.lastElementChild.replaceWith(bottom)
  } else {
    panel.replaceChildren(top, bottom)
    panel.scrollTop = 0
  }
  const heading = el('div', null, 'bar')
  const close = button('', back, 'back')
  close.setAttribute('aria-label', 'Back to list')
  close.append(icon('back'))
  heading.append(close, icon('project', project.icon), el('span', project.name), el('small', item.ref))
  top.append(heading, el('h2', item.title))
  const meta = [item.status, item.owner, item.category, item.priority].filter(Boolean)
  top.append(el('small', meta.join(' · ')))
  if (item.question) {
    const question = el('section', null, 'question')
    question.append(el('strong', item.owner || 'Question'), el('p', item.question))
    top.append(question)
  }
  if (item.summary && item.summary !== item.question) top.append(el('p', item.summary))
  if (item.review) {
    top.append(el('small', [item.review.author, item.review.head].filter(Boolean).join(' · ')),
      el('p', item.review.change), ...item.review.risks.map(risk => el('p', risk, 'risk')))
  }
  const controls = el('div', null, 'actions')
  if (item.url && /^https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/\w+\/\d+$/.test(item.url)) {
    const link = el('a', 'Open GitHub')
    link.href = item.url
    link.rel = 'noopener noreferrer'
    link.target = '_blank'
    controls.append(link)
  }
  const label = item.question ? 'Your answer' : 'Add a note'
  const note = existing || field(label, 240)
  if (existing && existing.placeholder !== label) {
    existing.placeholder = label
    existing.setAttribute('aria-label', label)
  }
  const text = () => note.value.trim() || undefined
  const send = change => save({id: item.id, projectId: item.projectId, revision: item.revision, ...change})
  const move = (label, status) => button(label, () => send({action: 'move', status, note: text()}))
  if (existing && (item.stale || item.status === 'done')) existing.remove()
  if (item.stale) top.append(el('p', 'Refresh Patch before editing.', 'risk'))
  else if (item.status === 'done') controls.append(move('Reopen', item.kind === 'todo' ? 'todo' : 'inbox'))
  else {
    if (!existing) bottom.before(note)
    if (reviewing || (changed && (note.value || document.activeElement === note))) {
      controls.inert = true
      const review = button('Item changed. Use latest revision', () => {
        controls.inert = false
        review.remove()
        note.focus()
      })
      review.id = 'review-change'
      bottom.append(review)
    }
    if (item.question) controls.append(button('Answer', () => {
      if (!text()) return note.focus()
      send({action: 'answer', note: text()})
    }, 'primary'))
    if (project.agents.some(a => item.status !== 'working' || a.id !== item.agentId)) {
      controls.append(button(item.status === 'working' ? 'Reassign' : item.question ? 'Reply & assign' : 'Assign',
        () => assignment(item, project, text(), send), item.question ? '' : 'primary'))
    }
    controls.append(move('Mark handled', 'done'), button('Save note', () => {
      if (!text()) return note.focus()
      send({action: 'note', note: text()})
    }))
    if (item.status !== 'watching') controls.append(move('Watch', 'watching'))
    if (item.status !== 'todo') controls.append(move('Move to tasks', 'todo'))
  }
  bottom.append(controls, el('h3', 'History'))
  for (const event of item.history) {
    const row = el('section', null, 'record')
    row.append(el('strong', event.actor), el('small', new Date(event.at).toLocaleString()), el('p', event.text))
    bottom.append(row)
  }
}
