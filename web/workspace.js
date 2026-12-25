import {badge, button, dialog, el, field, icon, input, main, mobile, modal, select, stamp, tool} from './ui.js'
import {agentThreads, threads, stale} from './model.js'
import {canReply, compose, reader} from './reader.js'
import {participants, queueLabel, queueList} from './queue.js'
import {hosts} from './settings.js'
import {navigation} from './navigation.js'
import {agents} from './agents.js'

const sections = ['Decisions','Work','Threads']

export function workspace(app) {
  let view = 'Inbox', tab = '', project = '', host = '', status = '', selected, visible = [], current, groups
  let sheet, previousDetail, previousInbox, lastScroll = 0
  const observing = () => view === 'Threads'
  const browsing = () => view === 'Inbox' || observing()
  const pane = el('div','pane')
  const rows = el('div','rows')
  const detail = el('div','detail')
  const summary = el('div','summary')
  const queue = queueList(rows, summary, open, filterDialog, () => { status = 'Handled'; reset() })
  const list = el('div','list',summary,rows)
  const split = el('div','split',list,detail)
  const tabs = el('div','tabs')
  const filters = tool('Filters', filterDialog)
  const projects = el('div','projects', tabs, filters)
  const connectivity = el('div','connection')
  const search = input({type:'search', placeholder:'Search Switchboard', ariaLabel:'Search inbox', autocomplete:'off'})
  const searchBox = el('div','search',icon('Search'),search,el('kbd','','/'),tool('Close', closeSearch))
  search.oninput = reset
  search.onblur = event => {
    if (!search.value && !searchBox.contains(event.relatedTarget)) header.classList.remove('searching')
  }
  const add = () => compose(app, project && view !== 'Hosts' ? {project} : null)
  const bar = navigation(app,searchBox,openSearch,add,navigate,back)
  const {header, count} = bar
  if (history.state?.settings || history.state?.reader) history.replaceState(null,'','/')
  main.className = 'workspace'
  main.replaceChildren(connectivity,header,projects,pane)

  function openSearch() {
    if (view === 'Agents') return sheet.querySelector('input').focus()
    if (mobile.matches && selected) {
      if (history.state?.reader) history.replaceState(null,'','/')
      close()
    }
    header.classList.add('searching')
    search.focus()
  }
  function closeSearch() {
    search.value = ''
    search.blur()
    header.classList.remove('searching')
    reset()
  }
  function navigate(name) {
    document.querySelector('#notice').textContent = ''
    if (bar.inSettings) bar.hideSettings()
    if (history.state?.settings || history.state?.reader) history.replaceState(null,'','/')
    if (name !== view) {
      sheet = null
      lastScroll = rows.scrollTop = 0
      search.value = ''
      rows.replaceChildren()
      detail.replaceChildren()
      previousDetail = undefined
    }
    view = name
    selected = null
    update()
    if (observing() && app.cache.observeSeq && !app.offline) app.refresh()
  }
  function reset() {
    selected = null
    lastScroll = rows.scrollTop = 0
    update()
  }
  function filterDialog() {
    const {peers,self} = app.cache.state
    const device = select('Host', [['','All hosts'],...peers.map(peer => [peer.id,peer.name])], host)
    const scope = select('Project', [['','All projects'],...Object.keys(self.projects).map(p => [p,p])],project)
    const state = select('View', [['','Open'],['Unread','Unread'],['Handled','Handled']], status)
    const section = select('Queue', [['','All'],...sections.map(name => [name,queueLabel(name)])],tab)
    const apply = clear => {
      host = clear ? '' : device.value
      project = clear ? '' : scope.value
      if (!observing()) {
        status = clear ? '' : state.value
        tab = clear ? '' : section.value
      }
      dialog.close()
      reset()
      tabs.querySelector('[aria-pressed=true]')?.scrollIntoView({block:'nearest',inline:'nearest'})
    }
    modal('Filters',el('div','stack',field('Host',device),field('Project',scope),
      !observing() && el('div','pair',field('Queue',section),field('View',state)),
      el('div','bar',button('Reset', () => apply(true),'quiet'),button('Apply', () => apply(false),'primary'))))
  }
  function open(group) {
    if (!group) return
    if (!selected && mobile.matches) {
      lastScroll = rows.scrollTop
      history.pushState({reader:true}, '', '/')
    }
    selected = group.key
    if (group.unread) app.run(async () => { await app.mark(group,'read'); update() })
    draw()
    if (mobile.matches) detail.querySelector('button')?.focus({preventScroll:true})
    else {
      queue.focus(selected)
      rows.querySelector('[aria-current=true]')?.scrollIntoView({block:'nearest'})
    }
  }
  function close() {
    const key = selected
    selected = null
    draw()
    queue.focus(key)
    rows.scrollTop = lastScroll
  }
  function back() {
    if (history.state?.reader || history.state?.settings) history.back()
    else close()
  }
  function move(offset) {
    const index = visible.indexOf(current)
    open(visible[index < 0 ? 0 : index + offset])
  }
  function drawProjects(matches) {
    const keys = ['', ...Object.keys(app.cache.state.self.projects)]
    if (keys.length !== tabs.children.length || keys.some((key,i) => tabs.children[i].value !== key)) {
      tabs.replaceChildren(...keys.map(key => {
        const node = button('', () => { project = key; reset() }, '', key ? 'Project' : 'All')
        node.append(el('span','truncate', key || 'All'),el('strong'))
        node.value = key
        node.lastChild.ariaHidden = 'true'
        node.title = key || 'All projects'
        return node
      }))
    }
    const decisions = new Map()
    for (const group of matches) {
      if (group.section !== 'Decisions' || group.handled) continue
      const key = group.root.project
      decisions.set(key,(decisions.get(key) || 0) + 1)
    }
    for (const node of tabs.children) {
      node.ariaPressed = String(node.value === project)
      node.lastChild.textContent = decisions.get(node.value) || ''
    }
  }
  function draw() {
    const query = search.value.trim().toLowerCase()
    const scope = app.cache.state.peers.find(p => p.id === host)?.name
    const filter = [scope,!observing() && queueLabel(tab),!observing() && status].filter(Boolean).join(' · ')
    filters.classList.toggle('active',Boolean(filter))
    const matches = groups.filter(group => {
      if (host && group.peer.id !== host && group.destination?.peer.id !== host) return false
      if (!observing() && tab && group.section !== tab) return false
      if (!observing() && status === 'Unread' && !group.unread && group.key !== selected) return false
      return !query || [participants(group),group.root.project,...group.messages.flatMap(({body}) =>
        [body.title,body.text,body.owner,body.status,body.ref,...(body.history || [])])].join(' ').toLowerCase().includes(query)
    })
    drawProjects(matches)
    const scoped = matches.filter(group => !project || group.root.project === project)
    const handled = scoped.filter(group => group.handled).length
    if (!observing()) unreadCount(scoped)
    const queues = observing() ? [scoped] : sections.map(name => scoped.filter(group => group.section === name && group.handled === (status === 'Handled')))
    visible = queues.flat()
    current = visible.find(group => group.key === selected) || (!mobile.matches && visible[0])
    if (!current) selected = null
    split.classList.toggle('reading',Boolean(selected))
    header.classList.toggle('searching', !(mobile.matches && selected) && Boolean(search.value || document.activeElement === search))
    const empty = observing() ? (app.offline ? 'Reconnect to view agent threads.' : 'No shared agent threads.') : 'No activity yet.'
    queue.render(queues,current,filter || (query && 'Search results'),status !== 'Handled' && handled,
      groups.length ? 'No matching activity.' : empty)
    if (!current) {
      if (previousDetail !== null) detail.replaceChildren(el('div','empty',icon('Inbox'),el('p','','No conversation selected.')))
      previousDetail = null
      return
    }
    const index = visible.indexOf(current)
    const position = `${index+1} of ${visible.length}`
    if (previousDetail?.position !== position || previousDetail?.project !== current.root.project) {
      const prev = tool('Back', () => move(-1))
      prev.ariaLabel = prev.title = 'Previous item'
      prev.disabled = !index
      const next = tool('Next', () => move(1))
      next.disabled = index === visible.length - 1
      const returnToList = tool('Previous', back,'return')
      returnToList.ariaLabel = returnToList.title = observing() ? 'Back to agent threads' : 'Back to inbox'
      const bar = el('header','bar',el('div','line',returnToList,icon('Project'),el('span','truncate',current.root.project)),
        el('div','line muted',position,prev,next))
      if (previousDetail) detail.firstChild.replaceWith(bar)
      else detail.replaceChildren(bar)
    }
    const {root, peer} = current
    const key = JSON.stringify([current.key,root.id,current.messages.map(event => event.id),participants(current),
      stale(peer) && peer.seen,peer.projects[root.project],app.offline,app.cache.state.self.projects[root.project],current.handled])
    if (key !== previousDetail?.key) {
      const old = detail.querySelector('article')
      const content = reader(app,current,update)
      const same = previousDetail?.thread === current.key
      const scroll = same ? old.scrollTop : 0
      if (same && old.querySelector('details[open]')) content.querySelector('details')?.setAttribute('open','')
      if (old) old.replaceWith(content)
      else detail.append(content)
      content.scrollTop = scroll
    }
    previousDetail = {key, position, thread:current.key, project:root.project}
  }
  function unreadCount(items) {
    const unread = items.filter(group => group.unread).length
    count.textContent = unread || ''
    count.title = `${unread} unread`
    return unread
  }
  function tick() {
    if (browsing()) queue.tick()
  }
  function update(live = false) {
    const {state, synced, events} = app.cache
    if (browsing()) {
      const key = JSON.stringify([view, app.offline, state.self.projects,
        state.peers.map(peer => [peer.id, peer.name, peer.projects, stale(peer) && peer.seen]),
        events.map(event => event.id)])
      if (live && !bar.inSettings && previousInbox === key) return tick()
      previousInbox = key
    }
    if (host && !state.peers.some(peer => peer.id === host)) host = ''
    if (!Object.hasOwn(state.self.projects, project)) project = ''
    const inbox = threads(app.cache,app.marks)
    badge(unreadCount(inbox))
    groups = observing() ? agentThreads(app.cache) : inbox
    connectivity.replaceChildren()
    if (app.offline) connectivity.append(el('span','',`Offline · Last synced ${stamp(synced)}`),button('Retry',app.refresh,'quiet'))
    bar.update(view, view === 'Hosts' ? '' : project)
    main.classList.toggle('observing',observing())
    search.ariaLabel = observing() ? 'Search agent threads' : 'Search inbox'
    projects.hidden = view === 'Hosts'
    filters.hidden = !browsing()
    if (browsing()) {
      if (!pane.contains(split)) pane.replaceChildren(split)
      draw()
    } else {
      header.classList.remove('searching')
      if (view === 'Agents') drawProjects([])
      if (!sheet) {
        sheet = view === 'Agents' ? agents(app,project) : hosts(app)
        pane.replaceChildren(sheet)
      } else {
        const scroll = sheet.scrollTop
        sheet.update(project)
        sheet.scrollTop = scroll
      }
    }
  }
  window.onpopstate = () => {
    if (!main.contains(header)) return
    if (history.state?.settings) bar.showSettings()
    else if (bar.inSettings) bar.hideSettings()
    else if (browsing()) close()
  }
  mobile.onchange = () => { if (main.contains(header)) update() }
  window.onkeydown = event => {
    if (event.isComposing || !main.contains(header) || dialog.open || event.ctrlKey || event.metaKey || event.altKey) return
    if (bar.inSettings) {
      if (event.key === 'Escape') back()
      return
    }
    if (event.target.matches('input,textarea,select')) {
      if (event.key === 'Escape') event.target === search ? closeSearch() : event.target.blur()
      return
    }
    if (event.key === 'c' && !observing()) return bar.compose.click()
    if (view === 'Agents' && event.key === '/') {
      event.preventDefault()
      return openSearch()
    }
    if (!browsing()) return
    switch (event.key) {
      case '/': openSearch(); break
      case 'j': case 'ArrowDown': move(1); break
      case 'k': case 'ArrowUp': move(-1); break
      case 'Escape': back(); break
      case 'r': if (current && canReply(app,current)) compose(app,null,current); break
      default: return
    }
    event.preventDefault()
  }
  return {update, tick, observing, inbox: () => navigate('Inbox')}
}
