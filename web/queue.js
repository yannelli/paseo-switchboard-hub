import {age, button, el, icon, stamp} from './ui.js'
import {stale} from './model.js'
import {address, symbol} from './reader.js'

export const queueLabel = name => name === 'Threads' ? 'Messages' : name

export function participants(group) {
  return group.destination ? `${address(group)} ↔ ${address(group.destination)}` : address(group)
}

function queueRow(group, open) {
  const {root, latest, section, unread, peer} = group
  const {name, label} = symbol(group)
  const node = button('', open, `row ${section}`)
  if (unread) node.classList.add('unread')
  const subject = root.body.title
  const preview = section === 'Decisions' ? root.body.text : null
  const metadata = group.destination ? el('span','metadata',el('span','truncate',`${root.project} · ${participants(group)}`)) :
    el('span','metadata',el('strong',name,label),el('span','truncate', [root.project,address(group)].join(' · ')),
      stale(peer) && el('span','warning','Stale'))
  const title = el('span','line', el('span','subject',subject),el('time','',age(latest.created)))
  node.append(el('span', `symbol ${name}`,icon(name)),el('span','row-content',title,
    preview && preview !== subject && el('span','preview',preview),metadata))
  node.title = [unread && 'Unread', queueLabel(section), stamp(latest.created)].filter(Boolean).join(' · ')
  return node
}

export function queueList(rows, summary, open, filterDialog, showHandled) {
  let previous = new Map(), lastSummary
  function tick() {
    for (const {group, node} of previous.values()) {
      if (!group) continue
      const time = node.querySelector('time')
      const value = age(group.latest.created)
      if (time.textContent !== value) time.textContent = value
    }
  }
  function focus(id) {
    previous.get(id)?.node.focus({preventScroll:true})
  }
  function render(queues, current, filter, handled, empty) {
    const focused = rows.contains(document.activeElement) && document.activeElement
    const position = rows.scrollTop
    let focusId
    const items = new Map()
    const total = queues.reduce((count, queue) => count + queue.length, 0)
    const label = `${total} ${total === 1 ? 'item' : 'items'}`
    const summaryKey = filter && filter + label
    if (lastSummary !== summaryKey) {
      summary.replaceChildren()
      if (filter) summary.append(button(filter,filterDialog,'quiet'), el('span','',label))
      lastSummary = summaryKey
    }
    function item(id, key, create) {
      const old = previous.get(id)
      if (old?.node === focused) focusId = id
      const entry = old?.key === key ? old : {key, node:create()}
      items.set(id, entry)
      return entry
    }
    for (const queue of queues) {
      if (!queue.length) continue
      const section = queue[0].section
      const tag = items.size ? 'h2' : 'h1'
      item(section, tag + queue.length, () => el(tag,'section-title',queueLabel(section),el('span','muted',queue.length)))
      for (const group of queue) {
        const key = JSON.stringify([group.root.id,group.latest.id,group.unread,participants(group),stale(group.peer)])
        const entry = item(group.key, key, () => queueRow(group, () => open(entry.group)))
        entry.group = group
        const active = String(group === current)
        if (entry.node.getAttribute('aria-current') !== active) entry.node.setAttribute('aria-current',active)
      }
    }
    if (!total) item('empty', empty, () => el('h1','empty',empty))
    if (handled) item('handled', handled, () => button(`Handled · ${handled}`,showHandled,'handled','Done'))
    if (!filter) item('total', label, () => el('div','totals',el('span','',label)))

    for (const [id, entry] of previous) if (items.get(id) !== entry) entry.node.remove()
    let next = rows.firstChild
    for (const {node} of items.values()) {
      if (next !== node) rows.insertBefore(node,next)
      next = node.nextSibling
    }
    previous = items
    tick()
    rows.scrollTop = position
    if (focused && !rows.contains(document.activeElement)) focus(focusId ?? current?.key)
  }
  return {render, tick, focus}
}
