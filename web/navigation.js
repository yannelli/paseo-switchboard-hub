import {button, el, logo, main, tool} from './ui.js'
import {settings} from './settings.js'
import {writable} from './model.js'

export function navigation(app, searchBox, openSearch, add, navigate, back) {
  let preferences, active
  const count = el('span','count')
  const destinations = ['Inbox','Agents','Threads','Hosts']
  const buttons = destinations.map(name => button(name, () => navigate(name), '', name === 'Agents' ? 'Bot' : name))
  buttons[0].ariaLabel = 'Inbox'
  buttons[0].append(count)
  const nav = el('nav','',...buttons)
  nav.ariaLabel = 'Switchboard'
  const refresh = tool('Refresh', async () => {
    refresh.disabled = true
    try { await app.refresh() } finally { refresh.disabled = false }
  })
  const gear = tool('Settings',() => {
    history.pushState({settings:true}, '', '/')
    showSettings()
  })
  const compose = button('Compose',add,'compose','Plus')
  const toggle = tool('Search',openSearch,'search-toggle')
  const header = el('header','masthead',el('div','brand',logo(),'Switchboard'),nav,refresh,toggle,searchBox,compose,gear)
  function showSettings() {
    const exit = button(`Back to ${active}`,back,'quiet','Previous')
    preferences = settings(app)
    preferences.prepend(exit)
    main.append(preferences)
    exit.focus()
  }
  function hideSettings() {
    preferences.remove()
    preferences = null
    gear.focus({preventScroll:true})
  }
  function update(view, project) {
    active = view
    const {state} = app.cache
    compose.disabled = app.offline || !state.peers.some(peer => peer.kind === 'host' &&
      Object.keys(peer.projects).some(name => (!project || project === name) && writable(state,name)))
    if (preferences) {
      const scroll = preferences.scrollTop
      preferences.update()
      preferences.scrollTop = scroll
    }
    buttons.forEach((node,i) => node.setAttribute('aria-current', String(destinations[i] === view)))
    toggle.hidden = searchBox.hidden = view !== 'Inbox' && view !== 'Threads'
    compose.hidden = view !== 'Inbox'
  }
  return {header, count, compose, update, showSettings, hideSettings, get inSettings() { return Boolean(preferences) }}
}
