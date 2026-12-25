import { createContext, useContext, type ReactNode } from 'react'
import type { ChatHostAdapter, ChatLocale, ChatStrings } from './types'

export type { ChatStrings }

const zhStrings: ChatStrings = {
  topicsTitle: '话题与会话',
  closeDrawer: '关闭',
  filterTopicsPlaceholder: '筛选话题或会话...',
  noMatchingTopics: '没有匹配的话题',
  newChat: '新建对话',
  newSideChat: '新增旁聊',
  newThreadPlaceholder: '输入话题名称（例如：发布方案）',
  cancel: '取消',
  create: '创建',
  mainChat: '主要聊天',
  sideChats: '旁聊',
  historyChats: '历史对话',
  emptyHistoryChats: '暂无历史对话',
  archiveChat: '归档',
  modeTagChat: 'Chat',
  toggleTopics: '展开/收起会话列表',
  shortcutTopics: '会话抽屉 (⌘\\)',
  inspectorTasks: '任务',
  inspectorResults: '成果',
  inspectorMesh: '助手互联',
  inspectorMe: '我的',
  meshButtonAria: '助手互联',
  closeInspector: '关闭检查器',
  scrollToBottom: '回到底部',
  streamingJumpHint: '有新输出',
  messagesLoadError: '消息加载失败，请重试',
  retry: '重试',
  emptyChat: '提问、梳理思路、查阅资料或起草方案，输入 `/` 调起快捷指令',
  welcomeTitleChat: '今天，想一起完成什么？',
  welcomeTitleHeya: '有什么可以帮你？',
  replying: '正在回复…',
  you: '你',
  copyCode: '复制',
  copyMessage: '复制',
  copied: '已复制',
  quoteReply: '引用回复',
  refineAsset: '整理为资产',
  saveMemory: '存入记忆',
  expandCode: '展开完整代码',
  collapseCode: '收起代码',
  mentionHeading: '向同事助手提问',
  mentionAskAction: '对话中提问',
  mentionChipPrefix: '提问',
  removeMention: '取消 @ 同事',
  slashHeading: '快捷指令',
  composerAria: '给助手发消息',
  composerPlaceholder: '问点什么…（/ 指令 · @ 同事助手 · 拖拽图片或文件）',
  composerPlaceholderChat: '输入消息…（/ 指令 · 拖拽或粘贴图片/文件）',
  addContentAria: '添加内容',
  addImage: '上传图片',
  addImageDesc: 'PNG / JPG / GIF / WebP，支持粘贴或拖拽',
  addImageAria: '选择聊天图片',
  addFile: '上传文件',
  addFileDesc: '代码、文档、日志或配置（≤ 64 KiB）',
  addFileAria: '选择文本或代码文件',
  addFolder: '上传文件夹',
  addFolderDesc: '自动筛选目录中的文本与代码文件',
  addFolderAria: '选择文件夹',
  dropImageHint: '松手即可附带图片',
  dropFilesHint: '松手即可附带图片或文件',
  emoji: '表情',
  send: '发送',
  stop: '停止接收',
  stopCancelTitle: '中断当前接收，并在后台请求停止运行',
  stopRetryTitle: '重试请求停止',
  searchModelsPlaceholder: '搜索可用模型...',
  noMatchingModels: '没有匹配的模型',
  executionSteps: '执行过程',
  toolsExecuted: '个工具调用',
  showRawPayload: '查看已保存参数',
  actualOutputResult: '实际执行结果',
  contextUsageTitle: '上下文用量',
  nextSendLabel: '下次发送',
  recentUsedLabel: '最近实际使用',
  backgroundAndSources: '背景与来源',
  noBackgroundSnapshot: '尚无背景快照。没有额外资料不代表没有系统提示与历史消息。',
  runtimeProfileAria: '运行配置',
  runtimeProfileManage: '管理配置',
  starterSummarize: '帮我梳理重点内容并生成待办清单',
  starterDebug: '帮我起草一份清晰的汇报提纲或说明文档',
  starterScript: '帮我分析一个复杂问题并给出可执行方案',
  starterPulse: '汇总我最近的任务、成果与待跟进事项',
  starterTasks: '检查当前个人环境与执行任务状态',
  starterAsset: '梳理一个可以沉淀共享的能力资产',
}

const enStrings: ChatStrings = {
  topicsTitle: 'Topics',
  closeDrawer: 'Close',
  filterTopicsPlaceholder: 'Filter topics...',
  noMatchingTopics: 'No matching topics',
  newChat: 'New Chat',
  newSideChat: 'New Side Chat',
  newThreadPlaceholder: 'Topic name (e.g. Release Plan)',
  cancel: 'Cancel',
  create: 'Create',
  mainChat: 'Main chat',
  sideChats: 'Side chats',
  historyChats: 'History',
  emptyHistoryChats: 'No conversation history yet',
  archiveChat: 'Archive',
  modeTagChat: 'Chat',
  toggleTopics: 'Toggle topics',
  shortcutTopics: 'Topics (⌘\\)',
  inspectorTasks: 'Tasks',
  inspectorResults: 'Results',
  inspectorMesh: 'Mesh',
  inspectorMe: 'Me',
  meshButtonAria: 'Mesh',
  closeInspector: 'Close inspector',
  scrollToBottom: 'Jump to bottom',
  streamingJumpHint: 'New output',
  messagesLoadError: 'Failed to load messages',
  retry: 'Retry',
  emptyChat: 'Ask questions, organize ideas, search docs, or type `/` for commands',
  welcomeTitleChat: 'What can we work on?',
  welcomeTitleHeya: 'How can I help?',
  replying: 'Replying…',
  you: 'You',
  copyCode: 'Copy',
  copyMessage: 'Copy',
  copied: 'Copied',
  quoteReply: 'Quote',
  refineAsset: 'Save as asset',
  saveMemory: 'Save memory',
  expandCode: 'Expand code',
  collapseCode: 'Collapse code',
  mentionHeading: 'Ask a colleague assistant',
  mentionAskAction: 'Ask in chat',
  mentionChipPrefix: 'Ask',
  removeMention: 'Remove colleague mention',
  slashHeading: 'Quick commands',
  composerAria: 'Message the assistant',
  composerPlaceholder: 'Ask anything… (/ commands · @ colleague · drop image or files)',
  composerPlaceholderChat: 'Type a message… (/ commands · drop or paste image/files)',
  addContentAria: 'Add content',
  addImage: 'Upload image',
  addImageDesc: 'PNG, JPG, GIF, WebP · paste or drop',
  addImageAria: 'Choose chat image',
  addFile: 'Upload file',
  addFileDesc: 'Code, docs, logs or configs (≤ 64 KiB)',
  addFileAria: 'Choose text or code files',
  addFolder: 'Upload folder',
  addFolderDesc: 'Select text & code files from a folder',
  addFolderAria: 'Choose folder',
  dropImageHint: 'Drop image to attach',
  dropFilesHint: 'Drop image or files to attach',
  emoji: 'Emoji',
  send: 'Send',
  stop: 'Stop',
  stopCancelTitle: 'Abort stream and request backend cancellation',
  stopRetryTitle: 'Retry cancellation request',
  searchModelsPlaceholder: 'Search models...',
  noMatchingModels: 'No matching models',
  executionSteps: 'Execution steps',
  toolsExecuted: 'tool calls',
  showRawPayload: 'View saved payload',
  actualOutputResult: 'Execution result',
  contextUsageTitle: 'Context usage',
  nextSendLabel: 'Next send',
  recentUsedLabel: 'Recently used',
  backgroundAndSources: 'Context & Sources',
  noBackgroundSnapshot: 'No context snapshot yet. Absence of extra sources does not mean absence of system prompt or history.',
  runtimeProfileAria: '运行配置',
  runtimeProfileManage: 'Manage profiles',
  starterSummarize: 'Summarize key points and next action items',
  starterDebug: 'Help draft a clear report outline or document',
  starterScript: 'Analyze a complex problem and propose an action plan',
  starterPulse: 'Summarize recent tasks, results, and follow-ups',
  starterTasks: 'Check personal environment and active tasks',
  starterAsset: 'Draft a reusable capability asset',
}

export function getChatStrings(locale: ChatLocale): ChatStrings {
  return locale === 'en_US' ? enStrings : zhStrings
}

const defaultAdapter: ChatHostAdapter = {
  locale: 'zh_CN',
  openExternalUrl: (url) => {
    if (typeof window !== 'undefined' && typeof window.open === 'function') {
      window.open(url, '_blank', 'noopener,noreferrer')
    }
  },
  copyText: async (text) => {
    await navigator.clipboard.writeText(text)
  },
}

const ChatHostContext = createContext<ChatHostAdapter>(defaultAdapter)

export function ChatHostProvider({
  adapter,
  children,
}: {
  adapter: ChatHostAdapter
  children: ReactNode
}) {
  return <ChatHostContext.Provider value={adapter}>{children}</ChatHostContext.Provider>
}

export function useChatHost(): ChatHostAdapter {
  return useContext(ChatHostContext)
}

export function useChatStrings(): ChatStrings {
  const { locale, strings } = useChatHost()
  const base = getChatStrings(locale)
  return strings ? { ...base, ...strings } : base
}
