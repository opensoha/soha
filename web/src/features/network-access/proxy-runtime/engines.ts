import type { NetworkProxyEngine } from '@opensoha/contracts/gen/ts/sohaapi'

export function isRetiredEngine(engine?: NetworkProxyEngine) {
  return engine === 'sing-box' || engine === 'v2ray'
}
