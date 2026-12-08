import {
  AppstoreOutlined,
  BookOutlined,
  CommentOutlined,
  FileSearchOutlined,
  LinkOutlined,
  NodeIndexOutlined,
  SettingOutlined,
  ThunderboltOutlined,
  ToolOutlined,
} from '@ant-design/icons'
import type { WorkbenchSkill } from './types'

export const CHAT_STARTERS = [
  {
    value: 'troubleshoot',
    label: '排查集群异常',
    icon: <FileSearchOutlined />,
    description: '定位 Pod 崩溃、延迟飙升与告警根因',
    prompt:
      '我想排查一个线上或集群异常，请先帮我明确现象、影响范围和需要核查的指标/日志，再给出排查步骤。问题描述：',
  },
  {
    value: 'resources',
    label: '梳理应用与依赖',
    icon: <AppstoreOutlined />,
    description: '查看工作负载、服务拓扑与运行状态',
    prompt: '请帮我梳理目标集群或命名空间下应用与资源的当前状态和依赖关系，先确认需要查看的范围。',
  },
  {
    value: 'knowledge',
    label: '检索知识库文档',
    icon: <BookOutlined />,
    description: '查配置规范、操作手册与历史经验',
    prompt: '请基于可用知识库和文档解答下面的问题，并标注参考来源；资料不足时请直接说明。问题是：',
  },
  {
    value: 'plan',
    label: '制定变更方案',
    icon: <NodeIndexOutlined />,
    description: '评估实施步骤、影响面与回滚验证',
    prompt:
      '请帮我制定一份变更或实施方案，包含执行步骤、影响面、风险点、验证与回滚预案，先不要执行写操作。目标是：',
  },
] as const

export const CHAT_COMMANDS = [
  { value: 'tools', label: '工具与技能', icon: <ToolOutlined />, action: 'tools' },
  { value: 'context', label: '查看上下文', icon: <LinkOutlined />, action: 'context' },
  { value: 'settings', label: '会话设置', icon: <SettingOutlined />, action: 'settings' },
  { value: 'session', label: '引用其他会话', icon: <CommentOutlined />, action: 'session' },
  { value: 'analysis', label: '专业分析任务', icon: <FileSearchOutlined />, action: 'analysis' },
  ...CHAT_STARTERS,
] as const

export function slashToken(value: string) {
  const match = value.match(/(?:^|\s)\/([^\s/]*)$/)
  return match
    ? { start: value.length - match[1].length - 1, query: match[1].toLowerCase() }
    : undefined
}

export function matchingCommands(value: string) {
  const token = slashToken(value)
  return token
    ? CHAT_COMMANDS.filter(
        (item) => item.value.includes(token.query) || item.label.includes(token.query),
      )
    : []
}

export interface SkillSlashCommand {
  value: string
  skillId: string
  label: string
  description?: string
  icon: JSX.Element
  extra: string
  prompt: string
}

export function matchingSkillCommands(
  value: string,
  skills: readonly WorkbenchSkill[] = [],
  limit = 8,
): SkillSlashCommand[] {
  const token = slashToken(value)
  if (!token) return []
  return skills
    .filter((skill) => skill.enabled)
    .filter((skill) => {
      if (!token.query) return true
      return [skill.id, skill.name, skill.category, skill.description]
        .filter(Boolean)
        .some((field) => String(field).toLowerCase().includes(token.query))
    })
    .slice(0, limit)
    .map((skill) => ({
      value: `skill:${skill.id}`,
      skillId: skill.id,
      label: skill.name,
      description: skill.description,
      icon: <ThunderboltOutlined />,
      extra: `/${skill.id}`,
      prompt: `请使用「${skill.name}」技能协助处理：`,
    }))
}

export function replaceSlashToken(value: string, replacement: string) {
  const token = slashToken(value)
  return token ? value.slice(0, token.start) + replacement : value
}
