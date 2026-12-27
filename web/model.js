export const writable = (state, project) => state.self.projects[project] === 'full'
export const stale = peer => !peer.online || !peer.seen || Date.now() - peer.seen > 120000
export const markerKey = event => JSON.stringify([event.project, event.thread])
const isMarker = event => ['read', 'handled'].includes(event.kind)
const isSnapshot = event => ['decision', 'dispatch'].includes(event.kind)
const peerId = (state, event) => event.from === state.self.id ? event.to : event.from
const route = (state, event) => JSON.stringify([peerId(state, event), event.project, event.thread])

// Titles, capabilities and display order do not change which packets can be read.
export function accessKey({self, peers}) {
  return JSON.stringify([self.projects, peers.map(peer => [
    peer.id, peer.projects, peer.endpoints.map(e => [e.project,e.address,!!e.readOnly]).sort()
  ]).sort()])
}

export function displayKey({state, events}, offline) {
  const {self, peers, passkey, masterAvailable, vapid} = state
  return JSON.stringify([offline, state.tokenManager, self.name, self.projects, passkey, masterAvailable, vapid,
    peers.map(({seen, ...peer}) => [peer, stale({...peer, seen}) ? seen : null]),
    events.map(event => event.id)])
}

function visibleObservation(self, peers, peer, event) {
  const {from, to, source, target, project, body} = event
  const destination = peers.get(body.ref)
  return self.kind === 'browser' && to === self.id && target === 'owner' && peer.kind === 'host' &&
    source !== 'owner' && destination?.kind === 'host' && destination.id !== from && body.owner !== 'owner' &&
    Object.hasOwn(destination.projects, project) && destination.endpoints.some(endpoint =>
      endpoint.project === project && endpoint.address === body.owner) && body.itemId &&
    ['message','ask','delegate','reply','result','error'].includes(body.status)
}

export function merge(state, history, batch) {
  const peers = new Map(state.peers.map(peer => [peer.id, peer]))
  const events = new Map()
  for (const event of [...history, ...batch]) {
    const peer = peers.get(peerId(state, event))
    if (!peer || event.expires <= Date.now() || !Object.hasOwn(state.self.projects, event.project) ||
        !Object.hasOwn(peer.projects, event.project)) continue
    const outbound = event.from === state.self.id
    const alias = outbound ? event.target : event.source
    if ((outbound ? state.self : peer).projects[event.project] !== 'full') continue
    const endpoint = peer.endpoints.find(e => e.project === event.project && e.address === alias)
    if (alias !== 'owner' && !endpoint) continue
    // Read endpoints can receive mail but cannot originate packets or accept controls.
    if (endpoint?.readOnly && (!outbound || event.kind === 'action')) continue
    if (event.kind === 'invalid' || (event.kind === 'observe' && !visibleObservation(state.self, peers, peer, event))) continue
    if (isMarker(event) && peer.kind !== 'browser') continue
    if (isSnapshot(event) && (peer.kind !== 'host' || event.from !== peer.id || event.source !== 'owner' ||
        event.target !== 'owner' || !event.body.itemId || !Number.isSafeInteger(event.body.revision))) continue
    events.set(event.id, event)
  }
  return [...events.values()].sort((a, b) => a.seq - b.seq)
}

export function threads({state, events}, marks) {
  const peers = new Map(state.peers.map(peer => [peer.id, peer]))
  const snapshots = new Map()
  const markers = new Map(marks)
  for (const event of events) {
    if (isSnapshot(event)) {
      const key = JSON.stringify([event.from, event.project, event.body.itemId])
      const previous = snapshots.get(key)
      if (!previous || event.body.revision >= previous.body.revision) snapshots.set(key, event)
    } else if (isMarker(event)) {
      const key = markerKey(event)
      const current = markers.get(key) || {}
      markers.set(key, {...current, [event.kind]: Math.max(current[event.kind] || 0, event.created)})
    }
  }
  const groups = new Map()
  const dispatch = new Map([...snapshots.values()].map(event => [route(state, event), event]))
  const snapshotRoutes = new Set(events.filter(isSnapshot).map(event => route(state, event)))
  for (const event of events) {
    if (isMarker(event) || event.kind === 'observe') continue
    const key = route(state, event)
    const snapshot = dispatch.get(key)
    if (snapshot?.body.status === 'done' || (isSnapshot(event) && snapshot !== event)) continue
    if (!snapshot && (event.kind === 'action' || snapshotRoutes.has(key))) continue
    if (snapshot && event !== snapshot && event.kind !== 'error' && event.kind !== 'action') continue
    const peer = peers.get(peerId(state, event))
    const outbound = state.self.id === event.from
    const alias = outbound ? event.target : event.source
    const groupKey = snapshot ? key : JSON.stringify([key, alias])
    const group = groups.get(groupKey) || {key: groupKey, peer, alias, snapshot, messages: []}
    group.messages.push(event)
    groups.set(groupKey, group)
  }
  const result = []
  for (const group of groups.values()) {
    const {messages, snapshot} = group
    const latest = messages.at(-1)
    const root = snapshot || messages[0]
    const mark = markers.get(markerKey(root)) || {}
    const incoming = messages.findLast(event => event.from !== state.self.id)
    const handled = Boolean(mark.handled && mark.handled >= latest.created)
    const unread = Boolean(!handled && incoming && incoming.created > (mark.read || 0))
    const section = !snapshot ? 'Threads' : snapshot.body.status === 'decision' ? 'Decisions' : 'Work'
    result.push({...group, latest, root, handled, unread, section})
  }
  return result.sort((a, b) => b.latest.seq - a.latest.seq)
}

export function agentThreads({state, events}) {
  const peers = new Map(state.peers.map(peer => [peer.id, peer]))
  const groups = new Map()
  for (const event of events) {
    if (event.kind !== 'observe') continue
    const {from, source, project, thread, body} = event
    const pair = [[from, source], [body.ref, body.owner]].sort(([a], [b]) => a < b ? -1 : 1)
    const key = JSON.stringify(['observe', project, thread, pair])
    const group = groups.get(key) || {key, section:'Agent threads', root:event, messages:[],
      peer:peers.get(from), alias:source, destination:{peer:peers.get(body.ref), alias:body.owner}}
    group.messages.push(event)
    group.latest = event
    groups.set(key, group)
  }
  return [...groups.values()].sort((a, b) => b.latest.seq - a.latest.seq)
}

export function destinations(state) {
  const result = []
  for (const peer of state.peers.filter(peer => peer.kind === 'host')) {
    for (const project of Object.keys(peer.projects)) {
      if (!writable(state, project)) continue
      const endpoints = peer.endpoints.filter(endpoint => endpoint.project === project)
      if (!endpoints.some(endpoint => endpoint.address === 'owner')) {
        endpoints.unshift({address: 'owner', title: 'Owner', capabilities: []})
      }
      for (const endpoint of endpoints) result.push({peer, project, endpoint})
    }
  }
  return result
}
