import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  collectBackendLogs,
  defaultWebRoot,
  isBlockedLocalLiveMutation,
  loadBaselineResponse,
  parseProbeArgs,
  parseStepSpec,
  redactSecrets,
  renderProbeSummary,
  resolveProbePlan,
  runLocalStackPreflight,
  validateLoopbackOrigin,
} from './probe-browser.mjs'
import { buildFeatureMap } from './feature-map.mjs'

describe('probe-browser inner-loop interactive & live-backend probe', () => {
  it('enforces strict loopback http origins and rejects external hosts, credentials, and privileged ports', () => {
    expect(validateLoopbackOrigin('http://127.0.0.1:5173/clusters')).toBe('http://127.0.0.1:5173')
    expect(validateLoopbackOrigin('http://localhost:8080')).toBe('http://localhost:8080')
    expect(() => validateLoopbackOrigin('https://example.com:8443')).toThrow(/BLOCKED/)
    expect(() => validateLoopbackOrigin('http://0.0.0.0:5173')).toThrow(/BLOCKED/)
    expect(() => validateLoopbackOrigin('http://admin:secret@127.0.0.1:8080')).toThrow(/BLOCKED/)
    expect(() => validateLoopbackOrigin('http://127.0.0.1:80')).toThrow(/BLOCKED/)
  })

  it('redacts Bearer tokens, JWTs, cookies, query secrets, and JSON credential fields', () => {
    const raw = [
      'Authorization: Bearer super-secret-access-token-123',
      'Cookie: soha_session=xyz; Path=/',
      'url=/api/v1/login?token=abc12345&password=myPassword99',
      'jwt=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlMTIzNDU2',
      'body={"accessToken":"tok_live_999","password":"pw1"}',
    ].join('\n')

    const sanitized = redactSecrets(raw)
    expect(sanitized).not.toContain('super-secret-access-token-123')
    expect(sanitized).not.toContain('soha_session=xyz')
    expect(sanitized).not.toContain('abc12345')
    expect(sanitized).not.toContain('myPassword99')
    expect(sanitized).not.toContain('eyJhbGciOiJIUzI1NiJ9')
    expect(sanitized).not.toContain('tok_live_999')
    expect(sanitized).not.toContain('pw1')
    expect(sanitized).toContain('[REDACTED]')
  })

  it('parses interactive step specs and resolves Feature Playbook flows deterministically', () => {
    expect(parseStepSpec('goto:/clusters')).toEqual({ type: 'goto', value: '/clusters' })
    expect(parseStepSpec('clickRole:button:Collapse sidebar')).toEqual({
      type: 'clickRole',
      role: 'button',
      name: 'Collapse sidebar',
      value: 'button:Collapse sidebar',
    })
    expect(parseStepSpec('fillSelector:input[name="q"]=api')).toEqual({
      type: 'fillSelector',
      selector: 'input[name="q"]',
      fillValue: 'api',
      value: 'input[name="q"]=api',
    })
    expect(() => parseStepSpec('goto:https://evil.example')).toThrow(/relative app path/)

    const flowArgs = parseProbeArgs([
      '--flow',
      'platform.cluster-to-deployment-inspect',
      '--probe-id',
      'unit-flow-1',
    ])
    expect(flowArgs.mode).toBe('preview-mock')
    expect(flowArgs.screenshot).toBe(true)

    const plan = resolveProbePlan(flowArgs, { webRoot: defaultWebRoot })
    expect(plan.flowId).toBe('platform.cluster-to-deployment-inspect')
    expect(plan.entryPath).toBe('/clusters')
    expect(plan.steps.map((s) => s.type)).toEqual(['expectText', 'goto', 'expectText'])
    expect(plan.artifacts.summary).toBe('.tmp/probes/unit-flow-1/probe-summary.md')

    // Composing --flow with extra ad-hoc --step appends rather than dropping the playbook steps
    const composedPlan = resolveProbePlan(
      parseProbeArgs([
        '--flow',
        'platform.cluster-to-deployment-inspect',
        '--step',
        'clickSelector:.soha-header-sider-toggle',
      ]),
      { webRoot: defaultWebRoot },
    )
    expect(composedPlan.steps.map((s) => s.type)).toEqual([
      'expectText',
      'goto',
      'expectText',
      'clickSelector',
    ])

    // local-live mode disables screenshots and blocks business mutations while allowing auth session refresh
    const liveArgs = parseProbeArgs(['--base-url', 'http://127.0.0.1:5173', '--url', '/clusters'])
    expect(liveArgs.mode).toBe('local-live')
    expect(liveArgs.screenshot).toBe(false)
    expect(liveArgs.allowMutations).toBe(false)
    expect(isBlockedLocalLiveMutation('POST', '/api/v1/auth/refresh', false)).toBe(false)
    expect(isBlockedLocalLiveMutation('POST', '/api/v1/clusters', false)).toBe(true)
    expect(isBlockedLocalLiveMutation('DELETE', '/api/v1/clusters/cluster-a', false)).toBe(true)
    expect(isBlockedLocalLiveMutation('POST', '/api/v1/clusters', true)).toBe(false)
  })

  it('passes valid CLI flags to smoke-local-cli.py, re-runs with --allow-commit-mismatch to enforce auth, and builds valid log CLI args', () => {
    const repoRoot = resolve(defaultWebRoot, '..')
    const smokeScript = resolve(repoRoot, 'cli/scripts/smoke-local-cli.py')
    const livePlan = resolveProbePlan(
      parseProbeArgs([
        '--base-url',
        'http://127.0.0.1:5173',
        '--api-server',
        'http://127.0.0.1:8080',
        '--profile',
        'local',
        '--collect-logs',
      ]),
      { webRoot: defaultWebRoot },
    )

    const recordedCalls = []
    expect(() =>
      runLocalStackPreflight(livePlan, {
        repoRoot,
        runner: (cmd, args) => {
          recordedCalls.push([cmd, args])
          return {
            status: 1,
            stdout: JSON.stringify({
              status: 'failed',
              failureStage: 'readyz',
              reason: 'server_unreachable',
              hint: 'Start local Soha Core server first.',
            }),
            stderr: '',
          }
        },
      }),
    ).toThrow(/BLOCKED: local-live backend preflight failed at stage 'readyz'/)
    expect(recordedCalls).toEqual([
      [
        'python3',
        [
          smokeScript,
          '--repo-root',
          repoRoot,
          '--server',
          'http://127.0.0.1:8080',
          '--profile',
          'local',
        ],
      ],
    ])

    // On cli_commit_mismatch, re-runs with --allow-commit-mismatch so 401 auth errors still block!
    const mismatchCalls = []
    expect(() =>
      runLocalStackPreflight(livePlan, {
        repoRoot,
        runner: (_cmd, args) => {
          mismatchCalls.push(args)
          if (!args.includes('--allow-commit-mismatch')) {
            return {
              status: 1,
              stdout: JSON.stringify({
                status: 'failed',
                failureStage: 'version',
                reason: 'cli_commit_mismatch',
              }),
              stderr: '',
            }
          }
          return {
            status: 1,
            stdout: JSON.stringify({
              status: 'failed',
              failureStage: 'diagnose',
              reason: 'auth_required_or_expired',
              hint: 'Run soha login --profile local',
            }),
            stderr: '',
          }
        },
      }),
    ).toThrow(
      /BLOCKED: local-live backend preflight failed at stage 'diagnose' \(auth_required_or_expired\)/,
    )
    expect(mismatchCalls).toHaveLength(2)
    expect(mismatchCalls[1]).toContain('--allow-commit-mismatch')

    // When retry passes, returns WARN_COMMIT_MISMATCH
    const warnOutcome = runLocalStackPreflight(livePlan, {
      repoRoot,
      runner: (_cmd, args) =>
        args.includes('--allow-commit-mismatch')
          ? {
              status: 0,
              stdout: JSON.stringify({ status: 'passed', cliPath: '/bin/echo' }),
              stderr: '',
            }
          : {
              status: 1,
              stdout: JSON.stringify({
                status: 'failed',
                failureStage: 'version',
                reason: 'cli_commit_mismatch',
                hint: 'Run make -C soha/cli install-local',
              }),
              stderr: '',
            },
    })
    expect(warnOutcome.status).toBe('WARN_COMMIT_MISMATCH')

    // Verify collectBackendLogs builds valid CLI flags without --server (audit list vs cluster logs)
    const logCalls = []
    const auditLogText = collectBackendLogs(livePlan, process.execPath, (bin, args) => {
      logCalls.push([bin, args])
      return { status: 0, stdout: 'audit line Bearer secret999', stderr: '' }
    })
    expect(auditLogText).toBe('audit line Bearer [REDACTED]')
    expect(logCalls[0][1]).toEqual(['audit', 'list', '--limit', '15', '--profile', 'local'])

    const clusterPlan = resolveProbePlan(
      parseProbeArgs([
        '--base-url',
        'http://127.0.0.1:5173',
        '--collect-logs',
        '--cluster-id',
        'cluster-a',
      ]),
      { webRoot: defaultWebRoot },
    )
    collectBackendLogs(clusterPlan, process.execPath, (bin, args) => {
      logCalls.push([bin, args])
      return { status: 0, stdout: 'cluster log ok', stderr: '' }
    })
    expect(logCalls[1][1]).toEqual([
      'logs',
      'query',
      '--source',
      'cluster',
      '--cluster-id',
      'cluster-a',
      '--limit',
      '15',
      '--profile',
      'local',
    ])
  })

  it('loads baselineResponse without TS loader drift and renders 3-arg verifyPage Playwright spec scaffold', () => {
    const baselineResponse = loadBaselineResponse(defaultWebRoot)
    expect(baselineResponse('/api/v1/clusters')?.data?.[0]?.name).toBe('prod-cluster')

    const featureMap = buildFeatureMap(defaultWebRoot)
    const md = renderProbeSummary(
      {
        result: 'PASS',
        elapsedMs: 1420,
        probeId: 'probe-demo',
        mode: 'preview-mock',
        targetOrigin: 'http://127.0.0.1:41999',
        flowId: 'platform.cluster-to-deployment-inspect',
        flowTitle: '从集群列表核对健康度并下钻命名空间 Deployment 详情',
        entryPath: '/clusters',
        attestation: 'ATTESTED_DIST_PREVIEW',
        allowMutations: false,
        syntheticFallback: false,
        executedSteps: [
          { type: 'goto', value: '/clusters', status: 'PASS', elapsedMs: 600 },
          { type: 'expectText', value: 'prod-cluster', status: 'PASS', elapsedMs: 40 },
          {
            type: 'goto',
            value: '/workloads/deployments/api?clusterId=cluster-a&namespace=monitoring',
            status: 'PASS',
            elapsedMs: 520,
          },
          { type: 'expectText', value: '副本与发布', status: 'PASS', elapsedMs: 35 },
        ],
        navigations: [
          '/clusters',
          '/workloads/deployments/api?clusterId=cluster-a&namespace=monitoring',
        ],
        apiTrace: [{ method: 'GET', path: '/api/v1/clusters', status: 200 }],
        fatal: [],
        networkFailures: [],
        missingMocks: [],
        blockedMutations: [],
        externalBlocked: [],
        screenshots: ['final-viewport.png'],
      },
      featureMap,
    )
    expect(md).toContain('`platform.cluster-to-deployment-inspect`')
    expect(md).toContain('flowchart LR')
    expect(md).toContain('## 6. Reusable Playwright Spec Scaffold')
    expect(md).toContain("await verifyPage(page, '/clusters', [])")
    expect(md).toContain(
      "await verifyPage(page, '/workloads/deployments/api?clusterId=cluster-a&namespace=monitoring', [])",
    )
    expect(md).toContain("await expect(page.locator('#root')).toContainText('副本与发布')")
  })
})
