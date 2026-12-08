import { stringify } from 'yaml'
import type { IdentityProvider, IdentityProviderSetup } from './types'
import { proxyHeaderNamesFor } from './provider-form-model.ts'

export const proxySetupTargets = [
  'nginx-ingress',
  'nginx-proxy-manager',
  'nginx-standalone',
  'traefik-ingress',
  'traefik-compose',
  'traefik-standalone',
  'caddy-standalone',
] as const
export type ProxySetupTarget = (typeof proxySetupTargets)[number]
const tokenPlaceholder = 'REPLACE_WITH_AGENT_HTTP_TOKEN'

export interface ProxySetupContext {
  providerId: string
  providerSlug: string
  authURL: string
  loginURL: string
  appAuthOrigin: string
  host: string
  hosts: string[]
  pathPrefix: string
  proxyMode: 'forward_auth_single_app' | 'forward_auth_domain'
  websocketEnabled: boolean
  upstreamURL: string
  requiresOutpostToken: boolean
  identityHeaders: string[]
}

function sanitizeSlug(value: string) {
  const cleaned = value
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
  return cleaned || 'default'
}

function normalizePathPrefix(raw: unknown): string {
  if (typeof raw !== 'string') return '/'
  const trimmed = raw.trim()
  if (!trimmed || trimmed === '/') return '/'
  if (!trimmed.startsWith('/') || trimmed.includes('..') || trimmed.includes(';')) return '/'
  return trimmed.replace(/\/+$/, '') || '/'
}

export function proxySetupContext(
  provider: IdentityProvider,
  setup: IdentityProviderSetup,
): ProxySetupContext | undefined {
  if (
    setup.providerId !== provider.id ||
    setup.configurationStatus !== 'complete' ||
    !setup.endpoints.forwardAuthUrl ||
    !setup.endpoints.loginUrl
  )
    return undefined
  const rawHosts = provider.config?.externalHosts ?? provider.config?.external_hosts
  const hosts = Array.isArray(rawHosts)
    ? rawHosts
        .filter((value): value is string => typeof value === 'string')
        .map((v) => v.trim())
        .filter((v) => Boolean(v) && /^[a-zA-Z0-9.*:_[\]-]+$/.test(v))
    : []
  if (hosts.length === 0) return undefined
  const upstream = provider.config?.upstreamUrl ?? provider.config?.upstream_url
  const identityHeaders = proxyHeaderNamesFor(provider)
  if (identityHeaders.some((header) => !/^[a-zA-Z0-9_-]+$/.test(header))) return undefined
  const rawMode = String(provider.config?.mode ?? '').trim()
  const cookieDomain = String(
    provider.config?.cookieDomain ?? provider.config?.cookie_domain ?? '',
  ).trim()
  const proxyMode: 'forward_auth_single_app' | 'forward_auth_domain' =
    rawMode === 'forward_auth_domain' ||
    (rawMode !== 'forward_auth_single_app' && Boolean(cookieDomain))
      ? 'forward_auth_domain'
      : 'forward_auth_single_app'
  const pathPrefix = normalizePathPrefix(
    provider.config?.pathPrefix ??
      provider.config?.path_prefix ??
      provider.config?.protectedPathPrefix,
  )
  const websocketEnabled =
    typeof provider.config?.websocketEnabled === 'boolean'
      ? provider.config.websocketEnabled
      : typeof provider.config?.websocket_enabled === 'boolean'
        ? provider.config.websocket_enabled
        : true
  let appAuthOrigin: string
  try {
    appAuthOrigin = new URL(setup.endpoints.loginUrl).origin
  } catch {
    return undefined
  }
  return {
    providerId: provider.id,
    providerSlug: sanitizeSlug(provider.id),
    identityHeaders,
    authURL: setup.endpoints.forwardAuthUrl,
    loginURL: setup.endpoints.loginUrl,
    appAuthOrigin,
    host: hosts[0],
    hosts,
    pathPrefix,
    proxyMode,
    websocketEnabled,
    upstreamURL: typeof upstream === 'string' && upstream ? upstream : 'http://upstream:8080',
    requiresOutpostToken: setup.requiresOutpostToken,
  }
}

function authURL(context: ProxySetupContext, nginx: boolean) {
  const url = new URL(context.authURL)
  if (nginx && context.requiresOutpostToken) url.searchParams.set('mode', 'nginx')
  if (!nginx && !context.requiresOutpostToken) url.searchParams.set('redirect', 'true')
  return url.toString()
}

function nginxQuote(value: string) {
  return JSON.stringify(value).replace(/\$/g, '\\$')
}

function appAuthBackend(appAuthOrigin: string) {
  const url = new URL(appAuthOrigin)
  return {
    externalName: url.hostname,
    port: Number(url.port || (url.protocol === 'https:' ? 443 : 80)),
    protocol: url.protocol === 'https:' ? 'HTTPS' : 'HTTP',
  }
}

function nginxLocations(context: ProxySetupContext) {
  const identity = context.identityHeaders
    .map(
      (
        header,
        index,
      ) => `    auth_request_set $soha_identity_${index} $upstream_http_${header.toLowerCase().replace(/-/g, '_')};
    proxy_set_header ${header} $soha_identity_${index};`,
    )
    .join('\n')
  const wsBlock = context.websocketEnabled
    ? `    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_buffering off;
`
    : ''
  const appAuthBlock =
    context.proxyMode === 'forward_auth_single_app'
      ? `  location ^~ /_soha/auth/ {
    proxy_pass ${nginxQuote(`${context.appAuthOrigin}/api/v1/provider/proxy/app/`)};
    proxy_ssl_server_name on;
    proxy_set_header Host $proxy_host;
    proxy_set_header X-Forwarded-Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header Cookie $http_cookie;
    proxy_set_header Authorization "";
  }
`
      : ''
  return `${appAuthBlock}  location ${context.pathPrefix} {
    auth_request /_soha_auth;
    auth_request_set $soha_login $upstream_http_x_soha_login_url;
    error_page 401 = @soha_signin;
${identity}
    proxy_set_header X-Soha-Outpost-Token "";
    proxy_set_header X-Soha-Session-Token "";
    proxy_set_header X-Soha-Proxy-Session "";
    proxy_set_header Host $http_host;
    proxy_ssl_server_name on;
${wsBlock}    proxy_pass ${nginxQuote(context.upstreamURL)};
  }
  location = /_soha_auth {
    internal;
    proxy_pass ${nginxQuote(authURL(context, true))};
    proxy_ssl_server_name on;
    proxy_pass_request_body off;
    proxy_set_header Content-Length "";
    proxy_set_header Cookie $http_cookie;
    proxy_set_header Authorization "";
    proxy_set_header X-Forwarded-Host $http_host;
    proxy_set_header X-Forwarded-Uri $request_uri;
    proxy_set_header X-Original-URL $scheme://$http_host$request_uri;
    proxy_set_header X-Forwarded-Method $request_method;
    proxy_set_header X-Original-Method $request_method;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header X-Soha-Session-Token "";
    proxy_set_header X-Soha-Proxy-Session "";
    proxy_set_header X-Soha-Outpost-Token ${context.requiresOutpostToken ? nginxQuote(tokenPlaceholder) : '""'};
  }
  location @soha_signin {
    if ($soha_login = "") {
      return 401;
    }
    return 302 $soha_login;
  }`
}

function traefikHeaders(context: ProxySetupContext) {
  return Object.fromEntries([
    ...context.identityHeaders.map((header) => [header, '']),
    ['X-Soha-Session-Token', ''],
    ['X-Soha-Proxy-Session', ''],
    ['X-Soha-Outpost-Token', context.requiresOutpostToken ? tokenPlaceholder : ''],
  ])
}

function traefikForwardAuth(context: ProxySetupContext) {
  return {
    address: authURL(context, false),
    trustForwardHeader: false,
    authRequestHeaders: [
      'Cookie',
      'Accept',
      'Sec-Fetch-Mode',
      'X-Requested-With',
      'Origin',
      'Access-Control-Request-Method',
      'X-Forwarded-Host',
      'X-Forwarded-Uri',
      'X-Forwarded-Method',
      'X-Forwarded-Proto',
      'X-Forwarded-For',
      'X-Soha-Outpost-Token',
    ],
    authResponseHeaders: context.identityHeaders,
  }
}

function traefikHostRule(hosts: string[], pathPrefix: string) {
  const hostExpr = hosts.map((h) => `Host(\`${h}\`)`).join(' || ')
  const grouped = hosts.length > 1 ? `(${hostExpr})` : hostExpr
  if (pathPrefix !== '/') {
    return `${grouped} && PathPrefix(\`${pathPrefix}\`)`
  }
  return grouped
}

export function proxySetupSnippet(target: ProxySetupTarget, context: ProxySetupContext) {
  const { hosts, pathPrefix, upstreamURL, identityHeaders, providerSlug, appAuthOrigin } = context
  const forwardAuth = traefikForwardAuth(context)
  const clearToken = {
    'X-Soha-Outpost-Token': '',
    'X-Soha-Session-Token': '',
    'X-Soha-Proxy-Session': '',
  }
  const hostRule = traefikHostRule(hosts, pathPrefix)
  const appAuthRule = traefikHostRule(hosts, '/_soha/auth')
  const configMapName = `soha-outpost-auth-${providerSlug}`

  switch (target) {
    case 'nginx-ingress': {
      const documents: unknown[] = [
        {
          apiVersion: 'v1',
          kind: 'ConfigMap',
          metadata: { name: configMapName, namespace: 'default' },
          data: {
            'X-Soha-Outpost-Token': context.requiresOutpostToken ? tokenPlaceholder : '',
            'X-Soha-Session-Token': '',
            'X-Soha-Proxy-Session': '',
            Authorization: '',
          },
        },
        {
          apiVersion: 'networking.k8s.io/v1',
          kind: 'Ingress',
          metadata: {
            name: `protected-${providerSlug}`,
            namespace: 'default',
            annotations: {
              'nginx.ingress.kubernetes.io/auth-url': authURL(context, true),
              'nginx.ingress.kubernetes.io/auth-signin':
                context.proxyMode === 'forward_auth_single_app'
                  ? `$scheme://$host/_soha/auth/start?provider_id=${encodeURIComponent(context.providerId)}&return_to=$scheme://$host$escaped_request_uri`
                  : `${context.loginURL}&return_to=$scheme://$host$escaped_request_uri`,
              'nginx.ingress.kubernetes.io/auth-response-headers': [
                ...identityHeaders,
                'X-Soha-Outpost-Token',
                'X-Soha-Session-Token',
                'X-Soha-Proxy-Session',
              ].join(','),
              'nginx.ingress.kubernetes.io/auth-proxy-set-headers': `default/${configMapName}`,
            },
          },
          spec: {
            rules: hosts.map((h) => ({
              host: h,
              http: {
                paths: [
                  {
                    path: pathPrefix,
                    pathType: 'Prefix',
                    backend: {
                      service: { name: 'protected-application', port: { number: 80 } },
                    },
                  },
                ],
              },
            })),
          },
        },
      ]
      if (context.proxyMode === 'forward_auth_single_app') {
        const backend = appAuthBackend(appAuthOrigin)
        documents.push(
          {
            apiVersion: 'v1',
            kind: 'Service',
            metadata: { name: `soha-core-auth-${providerSlug}`, namespace: 'default' },
            spec: {
              type: 'ExternalName',
              externalName: backend.externalName,
              ports: [{ name: 'https', port: backend.port, protocol: 'TCP' }],
            },
          },
          {
            apiVersion: 'networking.k8s.io/v1',
            kind: 'Ingress',
            metadata: {
              name: `soha-app-auth-${providerSlug}`,
              namespace: 'default',
              annotations: {
                'nginx.ingress.kubernetes.io/backend-protocol': backend.protocol,
                'nginx.ingress.kubernetes.io/upstream-vhost': backend.externalName,
                'nginx.ingress.kubernetes.io/rewrite-target': '/api/v1/provider/proxy/app/$2',
                'nginx.ingress.kubernetes.io/use-regex': 'true',
              },
            },
            spec: {
              rules: hosts.map((h) => ({
                host: h,
                http: {
                  paths: [
                    {
                      path: '/_soha/auth(/|$)(.*)',
                      pathType: 'ImplementationSpecific',
                      backend: {
                        service: {
                          name: `soha-core-auth-${providerSlug}`,
                          port: { number: backend.port },
                        },
                      },
                    },
                  ],
                },
              })),
            },
          },
        )
      }
      return documents.map((document) => stringify(document)).join('---\n')
    }
    case 'nginx-proxy-manager':
      return `# Paste into Proxy Host > Advanced ONLY when using Custom Location override (avoid duplicating NPM's default location /).
# For single-app / cross-domain mode, /_soha/auth/ proxies the app-domain callback directly to Soha Core.
${nginxLocations(context)}`
    case 'nginx-standalone':
      return `# Add your deployment's TLS listener/certificate settings (listen 443 ssl;).
server {
  listen 80;
  server_name ${hosts.join(' ')};
${nginxLocations(context)}
}`
    case 'traefik-ingress': {
      const documents: unknown[] = [
        {
          name: `soha-auth-input-${providerSlug}`,
          spec: { headers: { customRequestHeaders: traefikHeaders(context) } },
        },
        { name: `soha-forward-auth-${providerSlug}`, spec: { forwardAuth } },
        {
          name: `soha-auth-cleanup-${providerSlug}`,
          spec: { headers: { customRequestHeaders: clearToken } },
        },
      ].map(({ name, spec }) => ({
        apiVersion: 'traefik.io/v1alpha1',
        kind: 'Middleware',
        metadata: { name, namespace: 'default' },
        spec,
      }))
      let appAuthNote = ''
      if (context.proxyMode === 'forward_auth_single_app') {
        const middlewareName = `soha-app-auth-rewrite-${providerSlug}`
        const serviceName = `soha-core-auth-${providerSlug}`
        const backend = appAuthBackend(appAuthOrigin)
        documents.push(
          {
            apiVersion: 'traefik.io/v1alpha1',
            kind: 'Middleware',
            metadata: { name: middlewareName, namespace: 'default' },
            spec: {
              replacePathRegex: {
                regex: '^/_soha/auth/(.*)',
                replacement: '/api/v1/provider/proxy/app/$1',
              },
            },
          },
          {
            apiVersion: 'v1',
            kind: 'Service',
            metadata: {
              name: serviceName,
              namespace: 'default',
              annotations: {
                'traefik.ingress.kubernetes.io/service.passhostheader': 'false',
              },
            },
            spec: {
              type: 'ExternalName',
              externalName: backend.externalName,
              ports: [{ name: 'https', port: backend.port, protocol: 'TCP' }],
            },
          },
          {
            apiVersion: 'networking.k8s.io/v1',
            kind: 'Ingress',
            metadata: {
              name: `soha-app-auth-${providerSlug}`,
              namespace: 'default',
              annotations: {
                'traefik.ingress.kubernetes.io/router.middlewares': `default-${middlewareName}@kubernetescrd`,
                'traefik.ingress.kubernetes.io/router.priority': '1000',
              },
            },
            spec: {
              rules: hosts.map((h) => ({
                host: h,
                http: {
                  paths: [
                    {
                      path: '/_soha/auth',
                      pathType: 'Prefix',
                      backend: { service: { name: serviceName, port: { number: backend.port } } },
                    },
                  ],
                },
              })),
            },
          },
        )
        appAuthNote = `\n# Companion Ingress for the app-domain auth callback; this route intentionally has no forwardAuth middleware.`
      }
      return (
        documents.map((document) => stringify(document)).join('---\n') +
        `# Protected Ingress annotation:\n# traefik.ingress.kubernetes.io/router.middlewares: default-soha-auth-input-${providerSlug}@kubernetescrd,default-soha-forward-auth-${providerSlug}@kubernetescrd,default-soha-auth-cleanup-${providerSlug}@kubernetescrd${appAuthNote}`
      )
    }
    case 'traefik-compose': {
      const labels: Record<string, string> = {
        'traefik.enable': 'true',
        'traefik.http.routers.protected.rule': hostRule,
        'traefik.http.routers.protected.middlewares': 'soha-auth-input,soha-auth,soha-auth-cleanup',
        ...Object.fromEntries(
          Object.entries(traefikHeaders(context)).map(([key, value]) => [
            `traefik.http.middlewares.soha-auth-input.headers.customrequestheaders.${key}`,
            value,
          ]),
        ),
        ...Object.fromEntries(
          Object.entries(forwardAuth).map(([key, value]) => [
            `traefik.http.middlewares.soha-auth.forwardauth.${key}`,
            Array.isArray(value) ? value.join(',') : String(value),
          ]),
        ),
        ...Object.fromEntries(
          Object.entries(clearToken).map(([key, value]) => [
            `traefik.http.middlewares.soha-auth-cleanup.headers.customrequestheaders.${key}`,
            value,
          ]),
        ),
      }
      if (context.proxyMode === 'forward_auth_single_app') {
        Object.assign(labels, {
          'traefik.http.middlewares.soha-app-auth-rewrite.replacepathregex.regex':
            '^/_soha/auth/(.*)',
          'traefik.http.middlewares.soha-app-auth-rewrite.replacepathregex.replacement':
            '/api/v1/provider/proxy/app/$1',
          'traefik.http.routers.soha-app-auth.rule': appAuthRule,
          'traefik.http.routers.soha-app-auth.priority': '1000',
          'traefik.http.routers.soha-app-auth.middlewares': 'soha-app-auth-rewrite',
          'traefik.http.routers.soha-app-auth.service': 'soha-core-auth',
          'traefik.http.services.soha-core-auth.loadbalancer.passhostheader': 'false',
          'traefik.http.services.soha-core-auth.loadbalancer.server.url': appAuthOrigin,
        })
      }
      return (
        '# Merge into the protected service; configure its image, port and network.\n' +
        stringify({ services: { 'protected-application': { labels } } })
      )
    }
    case 'traefik-standalone': {
      const middlewares: Record<string, unknown> = {
        'soha-auth-input': { headers: { customRequestHeaders: traefikHeaders(context) } },
        'soha-auth': { forwardAuth },
        'soha-auth-cleanup': { headers: { customRequestHeaders: clearToken } },
      }
      const routers: Record<string, unknown> = {
        protected: {
          rule: hostRule,
          middlewares: ['soha-auth-input', 'soha-auth', 'soha-auth-cleanup'],
          service: 'protected',
        },
      }
      const services: Record<string, unknown> = {
        protected: { loadBalancer: { servers: [{ url: upstreamURL }] } },
      }
      if (context.proxyMode === 'forward_auth_single_app') {
        middlewares['soha-app-auth-rewrite'] = {
          replacePathRegex: {
            regex: '^/_soha/auth/(.*)',
            replacement: '/api/v1/provider/proxy/app/$1',
          },
        }
        routers['soha-app-auth'] = {
          rule: appAuthRule,
          priority: 1000,
          middlewares: ['soha-app-auth-rewrite'],
          service: 'soha-core-auth',
        }
        services['soha-core-auth'] = {
          loadBalancer: { passHostHeader: false, servers: [{ url: appAuthOrigin }] },
        }
      }
      return stringify({ http: { middlewares, routers, services } })
    }
    case 'caddy-standalone': {
      const url = new URL(authURL(context, false))
      const appAuthHandle =
        context.proxyMode === 'forward_auth_single_app'
          ? `  handle /_soha/auth/* {
    uri strip_prefix /_soha/auth
    rewrite * /api/v1/provider/proxy/app{uri}
    reverse_proxy ${appAuthOrigin} {
      header_up Host {upstream_hostport}
      header_up X-Forwarded-Host {http.request.hostport}
      header_up X-Forwarded-Proto {http.request.scheme}
      header_up -Authorization
    }
  }
`
          : ''
      const protectedMatch = pathPrefix !== '/' ? ` ${pathPrefix}*` : ''
      return `${hosts.join(', ')} {
${appAuthHandle}  route${protectedMatch} {
${[...identityHeaders, 'X-Soha-Outpost-Token', 'X-Soha-Session-Token', 'X-Soha-Proxy-Session'].map((header) => `    request_header -${header}`).join('\n')}
    forward_auth ${url.origin} {
      uri ${url.pathname}${url.search}
      header_up Host {upstream_hostport}
      header_up -Authorization
      header_up -X-Soha-Proxy-Session
      header_up X-Forwarded-Host {http.request.hostport}
      header_up X-Forwarded-Uri {http.request.uri}
      header_up X-Original-URL {http.request.scheme}://{http.request.hostport}{http.request.uri}
      header_up X-Forwarded-Method {http.request.method}
      header_up X-Original-Method {http.request.method}
      header_up Cookie {http.request.header.Cookie}${context.requiresOutpostToken ? `\n      header_up X-Soha-Outpost-Token ${tokenPlaceholder}` : ''}
      copy_headers ${identityHeaders.join(' ')}
    }
    reverse_proxy ${upstreamURL} {
      header_up Host {upstream_hostport}
      header_up -X-Soha-Outpost-Token
      header_up -X-Soha-Session-Token
      header_up -X-Soha-Proxy-Session
    }
  }
}`
    }
  }
}
