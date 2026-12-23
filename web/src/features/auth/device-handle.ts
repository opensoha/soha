const storageKey = `soha-cli-device-request:${import.meta.env.BASE_URL}`
const ttl = 10 * 60 * 1000
export type DeviceClientID = 'soha-cli' | 'soha-work' | 'soha-connect'
export type DeviceFlowMode = 'device' | 'pkce'
export interface DeviceHandle {
  value: string
  expiresAt: number
  mode?: DeviceFlowMode
  clientId?: DeviceClientID
}

function parseClientID(value: string | null): DeviceClientID | undefined {
  if (value === 'soha-cli' || value === 'soha-work' || value === 'soha-connect') return value
  return undefined
}

// Only a short-lived, tab-local request locator survives the SSO redirect. Neither the
// six-digit code nor a client credential goes into URLs, auth persistence or query caches.
export function captureDeviceHandle(now = Date.now()): DeviceHandle | null {
  const params = new URLSearchParams(window.location.hash.slice(1))
  const incomingHandle = params.get('handle')
  const incomingConsent = params.get('consent')
  const isConsent = incomingConsent !== null && incomingHandle === null
  const incoming = isConsent ? incomingConsent : incomingHandle
  const mode: DeviceFlowMode = isConsent ? 'pkce' : 'device'
  const rawClient = params.get('client')
  const hasClient = params.has('client')
  const incomingClient = parseClientID(rawClient)
  const expectedKey = isConsent ? 'consent' : 'handle'
  const validParamSet =
    params.getAll(expectedKey).length === 1 &&
    (!hasClient || (params.getAll('client').length === 1 && incomingClient !== undefined)) &&
    params.size === (hasClient ? 2 : 1) &&
    (!isConsent ||
      incomingClient === 'soha-connect' ||
      incomingClient === 'soha-work' ||
      incomingClient === 'soha-cli')
  const hasFragment = Boolean(window.location.hash)
  if (hasFragment) {
    window.history.replaceState(
      window.history.state,
      '',
      window.location.pathname + window.location.search,
    )
  }
  try {
    if (hasFragment) {
      window.sessionStorage.removeItem(storageKey)
      if (incoming === null || !validParamSet || !/^[A-Za-z0-9_-]{43}$/.test(incoming))
        return null
      const handle: DeviceHandle = {
        value: incoming,
        expiresAt: now + ttl,
        ...(isConsent ? { mode } : {}),
        ...(incomingClient ? { clientId: incomingClient } : {}),
      }
      window.sessionStorage.setItem(storageKey, JSON.stringify(handle))
      return handle
    }
    const stored: unknown = JSON.parse(window.sessionStorage.getItem(storageKey) || 'null')
    if (
      stored &&
      typeof stored === 'object' &&
      'value' in stored &&
      'expiresAt' in stored &&
      typeof stored.value === 'string' &&
      /^[A-Za-z0-9_-]{43}$/.test(stored.value) &&
      typeof stored.expiresAt === 'number' &&
      stored.expiresAt > now &&
      stored.expiresAt <= now + ttl
    ) {
      const storedClient =
        'clientId' in stored && typeof stored.clientId === 'string'
          ? parseClientID(stored.clientId)
          : undefined
      const storedMode: DeviceFlowMode =
        'mode' in stored && stored.mode === 'pkce' ? 'pkce' : 'device'
      return {
        value: stored.value,
        expiresAt: stored.expiresAt,
        ...(storedMode === 'pkce' ? { mode: storedMode } : {}),
        ...(storedClient ? { clientId: storedClient } : {}),
      }
    }
    window.sessionStorage.removeItem(storageKey)
  } catch {
    // Blocked storage still permits this visit; the user must reopen the client link after SSO.
    if (incoming && /^[A-Za-z0-9_-]{43}$/.test(incoming) && validParamSet) {
      return {
        value: incoming,
        expiresAt: now + ttl,
        ...(isConsent ? { mode } : {}),
        ...(incomingClient ? { clientId: incomingClient } : {}),
      }
    }
  }
  return null
}

export function clearDeviceHandle() {
  try {
    window.sessionStorage.removeItem(storageKey)
  } catch {
    /* storage may be disabled */
  }
}
