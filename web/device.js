// Shared by the browser and Node 24. Only routing metadata leaves the device in plaintext.
const encoder = new TextEncoder();
const decoder = new TextDecoder('utf-8', { fatal: true });
const curve = { name: 'ECDH', namedCurve: 'P-256' };
const encode = bytes => btoa(String.fromCharCode(...new Uint8Array(bytes)));
const decode = s => Uint8Array.from(atob(s), ch => ch.charCodeAt(0));
const hex = async bytes => Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)),
  n => n.toString(16).padStart(2, '0')).join('');

export async function fingerprint(key) {
  return (await hex(decode(key))).slice(0, 20).toUpperCase();
}

function origin(input) {
  const u = new URL(input);
  const loopback = ['localhost', '127.0.0.1', '[::1]'].includes(u.hostname);
  if ((u.protocol !== 'https:' && !(loopback && u.protocol === 'http:')) ||
      u.username || u.password || u.search || u.hash || u.pathname !== '/') {
    throw new Error('Use the hub HTTPS origin.');
  }
  return u.origin;
}

async function call(url, path, data, token, session) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers.Authorization = 'Bearer ' + token;
  if (session) headers['X-Unlock'] = session;
  const response = await fetch(origin(url) + '/api/' + path, {
    method: 'POST', headers, body: JSON.stringify(data ?? {}), credentials: 'omit',
    redirect: 'error', cache: 'no-store', signal: AbortSignal.timeout(12000)
  });
  if (!response.ok) {
    const error = await response.text();
    let message;
    if (response.headers.get('content-type')?.includes('application/json')) message = JSON.parse(error).error;
    throw Object.assign(new Error(message || 'Hub request failed.'), { status: response.status });
  }
  return response.json();
}

export async function pair(url, code, name, kind, proof) {
  const keys = await crypto.subtle.generateKey(curve, true, ['deriveBits']);
  const key = encode(await crypto.subtle.exportKey('raw', keys.publicKey));
  const privateKey = await crypto.subtle.exportKey('jwk', keys.privateKey);
  const { id, token, session } = await call(url, 'pair', { name, kind, proof, code: code.replace(/[-\s]/g,''), key });
  if (id !== await hex(encoder.encode(key))) throw new Error('Device identity mismatch.');
  return { url: origin(url), id, key, token, privateKey, name, kind, ...(session ? {session, master: true} : {}) };
}

async function channel(privateKey, peer, from, to) {
  if (!peer || peer.id !== await hex(encoder.encode(peer.key))) throw new Error('Verify the recipient.');
  const pub = await crypto.subtle.importKey('raw', decode(peer.key), curve, false, []);
  const shared = await crypto.subtle.deriveBits({ name: 'ECDH', public: pub }, privateKey, 256);
  const material = await crypto.subtle.importKey('raw', shared, 'HKDF', false, ['deriveKey']);
  return crypto.subtle.deriveKey({
    name: 'HKDF', hash: 'SHA-256', salt: encoder.encode('switchboard-v1'), info: encoder.encode(from + ':' + to)
  }, material, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
}

// Dispatch has its own authenticated domain. It never produces inbox packets.
export async function dispatchBox(privateKey, peerKey, version) {
  const id = await hex(encoder.encode(peerKey));
  const key = await channel(privateKey, {id, key: peerKey}, 'dispatch-v1', version);
  const params = (iv, kind) => ({name: 'AES-GCM', iv, additionalData: encoder.encode(kind)});
  return {
    id,
    async seal(kind, value) {
      const iv = crypto.getRandomValues(new Uint8Array(12));
      const bytes = encoder.encode(JSON.stringify(value));
      const cipher = await crypto.subtle.encrypt(params(iv, kind), key, bytes);
      const packet = new Uint8Array(12 + cipher.byteLength);
      packet.set(iv);
      packet.set(new Uint8Array(cipher), 12);
      let raw = '';
      for (let i = 0; i < packet.length; i += 32768) raw += String.fromCharCode(...packet.subarray(i, i + 32768));
      return btoa(raw);
    },
    async open(kind, value) {
      const packet = decode(value);
      const data = await crypto.subtle.decrypt(params(packet.slice(0, 12), kind), key, packet.slice(12));
      return JSON.parse(decoder.decode(data));
    }
  };
}

function params(p) {
  const header = [p.id, p.from, p.to, p.project, p.source, p.target, p.kind, p.thread, p.expires];
  return { name: 'AES-GCM', iv: decode(p.iv), additionalData: encoder.encode(JSON.stringify(header)) };
}

function check(body) {
  if (typeof body?.title !== 'string' || typeof body.text !== 'string' ||
      ['itemId','status','owner','url','action','note','ref'].some(k => body[k] != null && typeof body[k] !== 'string') ||
      (body.revision != null && !Number.isSafeInteger(body.revision)) ||
      (body.history != null && (!Array.isArray(body.history) || body.history.some(s => typeof s !== 'string')))) {
    throw new Error('Invalid message.');
  }
  return body;
}

export function connect(credentials, initialSession = '') {
  const {id, url, token} = credentials;
  let session = initialSession;
  const api = (path, data) => call(url, path, data, token, session);
  const state = projects => api('state', projects ? { projects } : {});
  const key = crypto.subtle.importKey('jwk', credentials.privateKey, curve, false, ['deriveBits']);
  const refresh = new Set();
  async function passkey(enroll) {
    const pk = globalThis.PublicKeyCredential;
    if (!pk?.parseCreationOptionsFromJSON || !pk.parseRequestOptionsFromJSON) {
      throw new Error('Update your browser to use passkeys.');
    }
    const { publicKey } = await api(enroll ? 'register' : 'login');
    const credential = enroll
      ? await navigator.credentials.create({publicKey: pk.parseCreationOptionsFromJSON(publicKey)})
      : await navigator.credentials.get({publicKey: pk.parseRequestOptionsFromJSON(publicKey)});
    if (!credential) throw new Error('Passkey cancelled.');
    session = (await api(enroll ? 'enroll' : 'unlock', credential.toJSON())).session;
    for (const reconnect of refresh) reconnect();
  }
  return {
    reportVersion: info => api('update-version', info),
    dispatch: input => api('dispatch', input),
    dispatchBox: async (peerKey, version) => dispatchBox(await key, peerKey, version),
    state, manage: command => api('manage', command), publish: profile => api('publish', profile),
    enroll: () => passkey(true), unlock: () => passkey(false),
    async unlockMaster(proof) {
      session = (await api('owner-unlock', {proof})).session;
      for (const reconnect of refresh) reconnect();
    },
    notifications: (sub, prefs) => api('notifications', {
      subscription: sub && { endpoint: sub.endpoint, keys: sub.keys }, prefs
    }),
    ack: ids => api('ack', { ids }),
    async send(input) {
      const {to, project, source, target, kind, body, ttl = 604800} = input;
      const other = (await state()).peers.find(p => p.id === to && Object.hasOwn(p.projects, project));
      if (!other) throw new Error('Recipient unavailable.');
      const messageId = input.id ?? crypto.randomUUID();
      const p = { id: messageId, from: id, to, project, source, target, kind,
        thread: input.thread ?? messageId, expires: Date.now() + ttl * 1000, iv: encode(crypto.getRandomValues(new Uint8Array(12))) };
      const data = encoder.encode(JSON.stringify(check(body)));
      if (data.length > 24576) throw new Error('Message too long.');
      const cipher = encode(await crypto.subtle.encrypt(params(p), await channel(await key, other, id, to), data));
      const {cipher: _cipher, iv: _iv, ...event} = await api('send', {...p, cipher});
      return {...event, body};
    },
    async inbox(after = 0, snapshot = null) {
      const packets = await api('inbox', { after });
      if (!packets.length) return [];
      const {peers} = snapshot ?? await state();
      const cache = new Map();
      return Promise.all(packets.map(async p => {
        const {cipher, iv, ...event} = p;
        const other = p.from === id ? p.to : p.from;
        const peer = peers.find(k => k.id === other && Object.hasOwn(k.projects, p.project));
        if (!peer) throw new Error('Access changed. Refresh the inbox.');
        const identity = p.from + ':' + p.to;
        if (!cache.has(identity)) cache.set(identity, key.then(priv => channel(priv, peer, p.from, p.to)));
        const secret = await cache.get(identity);
        try {
          const decrypted = await crypto.subtle.decrypt(params(p), secret, decode(cipher));
          return {...event, body: check(JSON.parse(decoder.decode(decrypted)))};
        } catch (error) {
          console.error('Message authentication failed', p.seq, error.name);
          // Never deliver a corrupt packet as a command or let it stall subsequent pages.
          return {...event, kind:['observe','remote','remote-result'].includes(p.kind) ? 'invalid' : 'error', target:'owner', body:{title:'Unreadable message',text:'Could not verify this message.'}};
        }
      }));
    },
    watch(onChange) {
      let socket, timer, stopped = false, backoff = 1000;
      function open() {
        if (stopped) return;
        clearTimeout(timer);
        const old = socket;
        socket = new WebSocket(origin(url).replace(/^http/, 'ws') + '/api/watch');
        const current = socket;
        old?.close();
        current.onopen = () => {
          if (stopped || current !== socket) return;
          current.send(JSON.stringify({token,session}));
          onChange();
        };
        current.onmessage = () => {
          if (stopped || current !== socket) return;
          backoff = 1000;
          onChange();
        };
        current.onclose = () => {
          if (stopped || current !== socket) return;
          timer = setTimeout(open,backoff + Math.random()*300);
          backoff = Math.min(backoff*2,30000);
        };
      }
      refresh.add(open);
      open();
      return () => { stopped = true; clearTimeout(timer); socket?.close(); refresh.delete(open); };
    }
  };
}
