export const $ = selector => document.querySelector(selector)

export function el(tag, text, className) {
  const node = document.createElement(tag)
  if (text != null) node.textContent = text
  if (className) node.className = className
  return node
}

export function button(text, click, className) {
  const node = el('button', text, className)
  node.type = 'button'
  node.onclick = click
  return node
}

const paths = {
  find: 'M18 10a8 8 0 1 1-16 0 8 8 0 1 1 16 0m-2 6 6 6',
  settings: 'M3 7h4m4 0h10M3 17h10m4 0h4M7 7a2 2 0 1 0 4 0 2 2 0 1 0-4 0m6 10a2 2 0 1 0 4 0 2 2 0 1 0-4 0',
  all: 'M2 7l10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5',
  project: 'M3 5h6l2 2h10v13H3z',
  inbox: 'M2 13l4-9h12l4 9v7H2zM2 13h6l2 3h4l2-3h6',
  todo: 'M3 6l2 2 4-5M3 16l2 2 4-5M12 6h9m-9 10h9',
  activity: 'M3 12a9 9 0 1 0 3-7L3 8m0-5v5h5m4 0v5l3 2',
  working: 'M4 7h16v13H4zM12 3v4m-4 6v2m8-2v2M2 12v4m20-4v4',
  watching: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 6v6l4 2',
  done: 'M3 12l6 6L21 5',
  decision: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M9 9a3 3 0 1 1 4 3l-1 2m0 3v.2',
  risk: 'M12 2 1 21h22zM12 9v5m0 3v.2',
  review: 'M5 7v10m-2 2a2 2 0 1 0 4 0 2 2 0 1 0-4 0M3 5a2 2 0 1 0 4 0 2 2 0 1 0-4 0m14 14a2 2 0 1 0 4 0 2 2 0 1 0-4 0M19 17v-7q0-5-5-5h-2l3-3m-3 3 3 3',
  add: 'M12 4v16M4 12h16',
  back: 'M20 12H4m8-8-8 8 8 8',
}
export function icon(name, mark) {
  if (mark?.png) {
    const img = el('img')
    img.alt = ''
    img.src = 'data:image/png;base64,' + mark.png
    return img
  }
  const ns = 'http://www.w3.org/2000/svg'
  const svg = document.createElementNS(ns, 'svg')
  svg.setAttribute('viewBox', '0 0 24 24')
  svg.setAttribute('aria-hidden', 'true')
  const path = document.createElementNS(ns, 'path')
  path.setAttribute('d', mark?.path || paths[name])
  path.setAttribute('stroke', mark?.color || 'currentColor')
  svg.append(path)
  return svg
}

export function modal(title, ...nodes) {
  const dialog = $('dialog')
  dialog.replaceChildren(el('h2', title), ...nodes, button('Cancel', () => dialog.close()))
  dialog.showModal()
}

export function notice(message = '') {
  const status = $('output')
  status.hidden = !message
  status.textContent = message
}
