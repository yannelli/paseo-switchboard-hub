// The socket is only a wakeup. The session cookies stay HttpOnly and the
// authorized sync endpoint is the only source of board data.
export function watch(refresh, endSession) {
  let socket, retry, watchdog, fallback
  let backoff = 1000
  let stopped = false

  function disconnected(current) {
    if (current !== socket || stopped) return
    socket = null
    clearTimeout(watchdog)
    current.close()
    retry = setTimeout(connect, backoff + Math.random() * 250)
    backoff = Math.min(backoff * 2, 30000)
    if (!fallback) {
      void refresh()
      fallback = setInterval(refresh, 8000)
    }
  }

  function connect() {
    if (stopped) return
    const url = new URL('./api/watch', location.href)
    url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
    const current = socket = new WebSocket(url)
    watchdog = setTimeout(() => disconnected(current), 8000)
    current.onmessage = ({data}) => {
      if (current !== socket || stopped || (data !== 'refresh' && data !== 'alive')) return
      clearTimeout(watchdog)
      watchdog = setTimeout(() => disconnected(current), 12000)
      clearInterval(fallback)
      fallback = null
      backoff = 1000
      if (data === 'refresh') void refresh()
    }
    current.onclose = ({code}) => {
      if (stopped || current !== socket) return
      if (code === 4001 || code === 1008) endSession(code === 4001)
      else disconnected(current)
    }
  }

  connect()
  return () => {
    stopped = true
    clearTimeout(retry)
    clearTimeout(watchdog)
    clearInterval(fallback)
    socket?.close()
  }
}
