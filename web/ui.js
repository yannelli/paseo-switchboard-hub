export const main = document.querySelector('main')
export const dialog = document.querySelector('dialog')
export const mobile = matchMedia('(width < 1024px)')
export const el = (tag, className, ...children) => {
  const node = document.createElement(tag)
  if (className) node.className = className
  node.append(...children.filter(child => child !== null && child !== undefined && child !== false))
  return node
}

// Keep existing controls mounted so live roster changes don't reset drafts or focus.
export function keyedRows(parent, key, create) {
  const rows = new Map()
  return items => {
    const removed = new Set(rows.keys())
    for (const item of items) {
      const id = key(item)
      if (!rows.has(id)) {
        const row = create(item)
        rows.set(id,row)
        parent.append(row)
      }
      rows.get(id).update?.(item)
      removed.delete(id)
    }
    for (const id of removed) {
      rows.get(id).remove()
      rows.delete(id)
    }
  }
}

const paths = {
  Inbox: 'M2 12l4-8h12l4 8v6a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2zM2 12h6l2 3h4l2-3h6',
  All: 'M12 2 2 7l10 5 10-5zM2 12l10 5 10-5M2 17l10 5 10-5',
  Project: 'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2zM3 9h18M9 9v12',
  Plus: 'M5 12h14M12 5v14',
  Clock: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M12 6v6l4 2',
  Bot: 'M12 8V4H8M6 8h12a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2zM9 13v2m6-2v2M2 14h2m16 0h2',
  Warning: 'M10 4a2.3 2.3 0 0 1 4 0l8 14a2 2 0 0 1-2 3H4a2 2 0 0 1-2-3zM12 9v4m0 4v.1',
  Reply: 'M9 5 2 12l7 7m-7-7h12q7 0 7 7',
  Send: 'M22 2 9 15M22 2 15 22l-6-7-7-6z',
  Hosts: 'M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM12 8v4m-6 4v-4h12v4',
  Settings: 'M10 2h4l.7 2.7 2.1 1.2 2.7-.7 2 3.5-2 2V13l2 2-2 3.5-2.7-.7-2.1 1.2-.7 3h-4l-.7-3-2.1-1.2-2.7.7-2-3.5 2-2v-2.3l-2-2 2-3.5 2.7.7 2.1-1.2zM15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 1 1 7 0',
  Compose: 'M12 5H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-7M10 11l9-9 3 3-9 9-4 1z',
  Refresh: 'M20 10a8 8 0 1 0-1 7M20 4v6h-6',
  Search: 'M16 16l5 5M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0',
  Filters: 'M3 5h18M6 12h12M10 19h4',
  Close: 'M6 6l12 12M6 18L18 6', Back: 'M14 5l-7 7 7 7', Next: 'M10 5l7 7-7 7',
  Previous: 'M10 19l-7-7 7-7m-7 7h18',
  Decisions: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M9.3 9a2.8 2.8 0 1 1 4 3L12 13m0 4v.1',
  Threads: 'M5 4h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-9l-6 4v-4a2 2 0 0 1-1-2V6a2 2 0 0 1 2-2zM8 9h8m-8 4h5',
  Work: 'M3 6l2 2 4-4M3 16l2 2 4-4M13 6h8m-8 10h8',
  Handled: 'M4 12l5 5L20 6', Done: 'M2 12l5 5L18 6m-6 10 1 1 9-9',
}
export function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  svg.setAttribute('viewBox', '0 0 24 24')
  svg.setAttribute('aria-hidden', 'true')
  const path = document.createElementNS(svg.namespaceURI, 'path')
  path.setAttribute('d', paths[name])
  svg.append(path)
  return svg
}
export function logo() {
  return Object.assign(el('img', 'logo'), {alt: '', src: '/mark.svg', width: 32, height: 32})
}
export function button(label, click, className = '', symbol = null) {
  const node = el('button', className, symbol && icon(symbol), label)
  node.type = click ? 'button' : 'submit'
  if (click) node.onclick = click
  return node
}
export function tool(name, click, className = '') {
  const node = button('', click, `tool ${className}`, name)
  node.ariaLabel = node.title = name
  return node
}
export const input = (options = {}) => Object.assign(el('input'), options)
export const field = (label, control) => el('label', 'field', label, control)
export function select(label, options, current) {
  const node = el('select')
  node.ariaLabel = label
  for (const [value, title] of options) node.add(new Option(title, value, false, value === current))
  return node
}
export function form(submit, ...children) {
  const node = el('form', 'stack', ...children)
  node.onsubmit = async event => {
    event.preventDefault()
    const send = node.querySelector('[type=submit]')
    if (send.disabled || node.ariaBusy === 'true') return
    node.ariaBusy = 'true'
    send.disabled = true
    try { await submit() } finally {
      node.ariaBusy = 'false'
      send.disabled = false
      if (dialog.contains(node)) node.dispatchEvent(new Event('sync'))
    }
  }
  return node
}
export function modal(title, ...children) {
  const heading = el('h2', '', title)
  heading.id = 'dialog-title'
  const notice = document.querySelector('#notice')
  notice.textContent = ''
  if (dialog.contains(notice)) document.body.append(notice)
  dialog.replaceChildren(el('header', 'bar', heading, tool('Close', () => dialog.close())), ...children)
  dialog.showModal()
}
let timer
export function notify(text) {
  const notice = document.querySelector('#notice')
  ;(dialog.open ? dialog : document.body).append(notice)
  notice.textContent = text
  clearTimeout(timer)
  timer = setTimeout(() => { notice.textContent = '' }, 4500)
}
dialog.onclose = () => {
  if (dialog.open) return
  const notice = dialog.querySelector('#notice')
  if (notice) document.body.append(notice)
  dialog.replaceChildren()
}
export function age(time) {
  if (!time) return 'Never'
  const mins = Math.max(0, Math.floor((Date.now() - time) / 60000))
  if (mins < 1) return 'Now'
  if (mins < 60) return `${mins}m`
  if (mins < 1440) return `${Math.floor(mins / 60)}h`
  return new Date(time).toLocaleDateString(undefined, {month:'short', day:'numeric'})
}
export const stamp = time => new Date(time).toLocaleString(undefined, {dateStyle: 'medium', timeStyle: 'short'})
export function badge(count) {
  const update = count ? navigator.setAppBadge?.(count) : navigator.clearAppBadge?.()
  update?.catch(error => console.warn('Badge unavailable:', error.name))
}
