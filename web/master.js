async function request(op, data) {
  const response = await fetch('/api/master-' + op, {
    method: 'POST', mode: 'same-origin', credentials: 'omit', redirect: 'error', cache: 'no-store',
    headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data), signal: AbortSignal.timeout(12000)
  });
  if (!response.ok) {
    const message = response.headers.get('content-type')?.includes('application/json') && (await response.json()).error;
    throw Object.assign(new Error(message || 'Hub request failed.'), { status: response.status });
  }
  return response.json();
}

export async function masterProof(code) {
  const pk = globalThis.PublicKeyCredential;
  if (!pk?.parseCreationOptionsFromJSON || !pk.parseRequestOptionsFromJSON) {
    throw new Error('Update your browser to use passkeys.');
  }
  const { ceremony, publicKey } = code
    ? await request('register', { code: code.replace(/[-\s]/g, '') })
    : await request('login', {});
  const credential = code
    ? await navigator.credentials.create({ publicKey: pk.parseCreationOptionsFromJSON(publicKey) })
    : await navigator.credentials.get({ publicKey: pk.parseRequestOptionsFromJSON(publicKey) });
  if (!credential) throw new Error('Passkey cancelled.');
  const { proof } = await request(code ? 'enroll' : 'finish', { ceremony, credential: credential.toJSON() });
  if (!proof) throw new Error('Passkey verification failed.');
  return proof;
}
