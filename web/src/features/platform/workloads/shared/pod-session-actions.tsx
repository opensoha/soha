import { AnimatedIcon } from '@/components/animated-icon'
import { hasAllowedAction, hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useClusterCapabilityForCluster } from '@/features/platform/cluster-capabilities'
import { useRealtimeSessionDock, type RealtimeSessionKind } from '@/features/platform/session-dock'
import { useI18n } from '@/i18n'
import type { Pod, WorkloadContainer } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { Button, Dropdown, Tooltip } from 'antd'
import { podContainerTerminated } from '../pods/container-status'

type SessionPod = Pick<Pod, 'name' | 'namespace' | 'uid' | 'allowedActions'> &
  Partial<Pick<Pod, 'phase'>>

export function useWorkloadPodSessions(clusterId: string | null) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const permissions = readableQueryData(usePermissionSnapshot())?.data
  const logs = useClusterCapabilityForCluster('pod.logs', localeCode, clusterId)
  const exec = useClusterCapabilityForCluster('pod.exec', localeCode, clusterId)
  const { openSession } = useRealtimeSessionDock()
  const canLogs = hasPermission(permissions, 'platform.pods.logs')
  const canExec = hasPermission(permissions, 'platform.pods.exec')

  function disabledReason(
    kind: RealtimeSessionKind,
    pod?: SessionPod,
    container?: WorkloadContainer,
  ) {
    const terminal = kind === 'terminal'
    const capability = terminal ? exec : logs
    if (capability.isLoading) return zh ? '正在读取集群能力' : 'Reading cluster capability'
    if (capability.disabled || (terminal && capability.status === 'partial'))
      return (
        capability.reason ||
        (zh ? '当前集群不支持此操作' : 'Operation unavailable for this cluster')
      )
    if (!clusterId || !pod?.uid || !pod.namespace) return zh ? '暂无可用 Pod' : 'No available Pod'
    if (
      !(terminal ? canExec : canLogs) ||
      !hasAllowedAction(pod.allowedActions, terminal ? 'exec' : 'logs')
    )
      return terminal
        ? zh
          ? '当前资源不允许打开 Pod 终端'
          : 'Pod terminal access is not allowed'
        : zh
          ? '当前资源不允许查看 Pod 日志'
          : 'Pod logs are not allowed'
    if (terminal && (pod.phase === 'Succeeded' || pod.phase === 'Failed'))
      return zh
        ? '当前 Pod 已结束，无法连接终端'
        : 'This Pod has finished. The terminal cannot connect.'
    if (terminal && podContainerTerminated(container))
      return zh
        ? '当前容器已结束，无法连接终端'
        : 'This container has terminated. The terminal cannot connect.'
    return undefined
  }

  function launch(kind: RealtimeSessionKind, pod?: SessionPod, container?: WorkloadContainer) {
    if (!clusterId || !pod?.uid || disabledReason(kind, pod, container)) return
    openSession({
      clusterId,
      namespace: pod.namespace,
      podName: pod.name,
      podUid: pod.uid,
      container: container?.name,
      kind,
      ...(kind === 'terminal'
        ? { shell: '/bin/sh' }
        : { streamingDisabledReason: logs.status === 'partial' ? logs.reason : undefined }),
    })
  }

  return { canLogs, canExec, disabledReason, launch }
}

export function WorkloadPodSessionButtons({
  actions,
  pods,
  container,
}: {
  actions: ReturnType<typeof useWorkloadPodSessions>
  pods: readonly SessionPod[]
  container?: WorkloadContainer
}) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  return (['logs', 'terminal'] as const).map((kind) => {
    const terminal = kind === 'terminal'
    if (!(terminal ? actions.canExec : actions.canLogs)) return null
    const label = terminal ? (zh ? '终端' : 'Terminal') : zh ? '日志' : 'Logs'
    const targets = pods.filter((pod) => !actions.disabledReason(kind, pod, container))
    const reason =
      targets.length === 0 ? actions.disabledReason(kind, pods[0], container) : undefined
    const button = (
      <Button
        autoInsertSpace={false}
        disabled={targets.length === 0}
        icon={<AnimatedIcon name={terminal ? 'code' : 'results'} />}
        onClick={
          targets.length === 1 ? () => actions.launch(kind, targets[0], container) : undefined
        }
      >
        {label}
      </Button>
    )
    return targets.length > 1 ? (
      <Dropdown
        key={kind}
        trigger={['click']}
        menu={{
          items: targets.map((pod, index) => ({ key: String(index), label: pod.name })),
          onClick: ({ key }) => actions.launch(kind, targets[Number(key)], container),
        }}
      >
        {button}
      </Dropdown>
    ) : (
      <Tooltip key={kind} title={reason}>
        {button}
      </Tooltip>
    )
  })
}
