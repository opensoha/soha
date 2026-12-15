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
    value: 'summarize',
    label: '梳理与总结',
    icon: <FileSearchOutlined />,
    description: '提炼会议纪要、整理要点与待办清单',
    prompt: '请帮我梳理下面内容的核心要点、结论与下一步待办清单，保持简洁清晰。内容是：',
  },
  {
    value: 'write',
    label: '起草文档与邮件',
    icon: <AppstoreOutlined />,
    description: '撰写通知、汇报提纲、制度说明或沟通文案',
    prompt: '请帮我起草一份结构清晰、表达得体的文档或邮件，先确认受众与目标。主题是：',
  },
  {
    value: 'knowledge',
    label: '检索知识库文档',
    icon: <BookOutlined />,
    description: '查找公司制度、业务规范、参考资料与历史经验',
    prompt: '请基于可用知识库和文档解答下面的问题，并标注参考来源；资料不足时请直接说明。问题是：',
  },
  {
    value: 'plan',
    label: '拆解问题与方案',
    icon: <NodeIndexOutlined />,
    description: '分析复杂问题、制定执行步骤与风险评估',
    prompt:
      '请帮我拆解问题并制定一份实施方案，包含关键步骤、影响面、风险点与验证方式，先不要执行写操作。目标是：',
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
