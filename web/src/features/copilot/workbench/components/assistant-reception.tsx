import { SplitInspector } from '@/components/split-card-drawer'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { api } from '@/services/api-client'
import { ApiError, claimApiErrorPresentation } from '@/services/api-error'
import { queryAccessDenied, readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { AnimatedIcon } from '@/components/animated-icon'
import type {
  AssistantMeshDiscoveredAssistant,
  AssistantMeshInquiry,
  AssistantMeshInquiryEnvelope,
  AssistantMeshInquiryInput,
  AssistantMeshInquiryListEnvelope,
  AssistantMeshQuestionPreview,
  AssistantMeshQuestionPreviewEnvelope,
  AssistantMeshReceptionProfileEnvelope,
  AssistantMeshSkillReference,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Button,
  Empty,
  Flex,
  Input,
  Space,
  Spin,
  Switch,
  Tabs,
  Tag,
  Tooltip,
  Typography,
} from 'antd'
import { useEffect, useId, useMemo, useRef, useState } from 'react'

import { AssistantDelegations } from './assistant-delegations'
import { readReceptionInquiry } from './assistant-reception-inquiry'
import { InquiryReuseFeedback } from './inquiry-reuse-feedback'
import { InquiryShareComposer } from './inquiry-share'

const { Paragraph, Text, Title } = Typography

const MESH_BASE = '/copilot/assistant-mesh'

type ReceptionTab = 'find' | 'sent' | 'inbox' | 'profile' | 'delegations'

const STATUS_LABEL: Record<AssistantMeshInquiry['status'], string> = {
  answered: '已自动答复',
  processing: '正在查找可见资料',
  pending: '已转交本人',
  replied: '同事已回复',
  expired: '已过期',
  invalidated: '已失效',
}

function receptionBaseKey(owner: string) {
  return ['assistant-mesh', owner, 'reception'] as const
}

function errorText(error: unknown) {
  return error instanceof Error ? error.message : '请求失败，请稍后重试'
}

function observedAt(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN')
}

function includeLinkedInquiry(
  items: AssistantMeshInquiry[],
  linkedId?: string,
  linkedInquiry?: AssistantMeshInquiry,
) {
  const history = items.filter((item) => item.id !== linkedId)
  return linkedInquiry ? [linkedInquiry, ...history] : history
}

export function useReceptionProfile(owner: string) {
  const queryClient = useQueryClient()
  const queryKey = useMemo(() => [...receptionBaseKey(owner), 'profile'], [owner])
  const query = useQuery({
    queryKey,
    queryFn: async () =>
      (await api.getEnvelope<AssistantMeshReceptionProfileEnvelope>(`${MESH_BASE}/profile`)).data,
    enabled: Boolean(owner),
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
  })
  const denied = queryAccessDenied(query)
  const forbidden = query.error instanceof ApiError && query.error.status === 403
  useEffect(() => {
    if (!forbidden) return
    return claimApiErrorPresentation(query.error)
  }, [forbidden, query.error])
  useEffect(() => {
    if (denied) queryClient.setQueryData(queryKey, undefined)
  }, [denied, queryClient, queryKey])
  return denied ? { ...query, data: undefined } : query
}

export function AssistantReception({
  owner,
  mention,
  inquiryId,
  onInquiryDismiss,
  onOpenSuggestedSkill,
  dismissSignal = 0,
  onOpenChange,
}: {
  owner: string
  mention?: { request: number; query: string; question: string }
  inquiryId?: string
  onInquiryDismiss?: () => void
  onOpenSuggestedSkill?: (skill: AssistantMeshSkillReference) => void
  dismissSignal?: number
  onOpenChange?: (open: boolean) => void
}) {
  const queryClient = useQueryClient()
  const profile = useReceptionProfile(owner)
  const [open, setOpen] = useState(false)
  const lastMention = useRef(0)
  const [tab, setTab] = useState<ReceptionTab>('find')
  const [search, setSearch] = useState('')
  const [searchTerm, setSearchTerm] = useState('')
  const [selected, setSelected] = useState<AssistantMeshDiscoveredAssistant>()
  const [seedQuestion, setSeedQuestion] = useState('')
  const [question, setQuestion] = useState('')
  const [preview, setPreview] = useState<AssistantMeshQuestionPreview>()
  const [previewFor, setPreviewFor] = useState('')
  const [sentReceiptId, setSentReceiptId] = useState('')
  const [profileOpen, setProfileOpen] = useState(false)
  const [profileAway, setProfileAway] = useState(false)
  const [profileIntro, setProfileIntro] = useState('')
  const [profileSaved, setProfileSaved] = useState(false)
  const [replyTarget, setReplyTarget] = useState('')
  const [replyText, setReplyText] = useState('')
  const [shareTarget, setShareTarget] = useState('')
  const [resolvedInquiryId, setResolvedInquiryId] = useState('')
  const [linkedVisit, setLinkedVisit] = useState<{ id: string; generation: number }>()
  const visitGeneration = useRef(0)
  const receptionInstance = useId()
  const activeLink = linkedVisit?.id === inquiryId ? linkedVisit : undefined
  const appliedInquiryId = useRef('')
  const lastDismissSignal = useRef(dismissSignal)
  const wasOpen = useRef(false)
  const onOpenChangeRef = useRef(onOpenChange)
  onOpenChangeRef.current = onOpenChange

  const baseKey = useMemo(() => receptionBaseKey(owner), [owner])
  const searchKey = useMemo(() => [...baseKey, 'search', searchTerm], [baseKey, searchTerm])
  const sentKey = useMemo(() => [...baseKey, 'sent'], [baseKey])
  const inboxKey = useMemo(() => [...baseKey, 'inbox'], [baseKey])
  const linkedKey = [...baseKey, 'inquiry', inquiryId, receptionInstance, activeLink?.generation]
  const available = profile.isSuccess && Boolean(profile.data)

  const searchQuery = useQuery({
    queryKey: searchKey,
    queryFn: async () => {
      const body = searchTerm.trim() ? { query: searchTerm.trim() } : {}
      // api.post normalizes an `items` envelope to `data`.
      const response = await api.post<{ data?: AssistantMeshDiscoveredAssistant[] }>(
        `${MESH_BASE}/assistants/search`,
        body,
      )
      return response.data ?? []
    },
    enabled: Boolean(owner) && open && available && tab === 'find',
    retry: false,
    staleTime: 30_000,
  })
  const sentQuery = useQuery({
    queryKey: sentKey,
    queryFn: async () =>
      (
        await api.getEnvelope<AssistantMeshInquiryListEnvelope>(
          `${MESH_BASE}/inquiries?direction=sent`,
        )
      ).items,
    enabled: Boolean(owner) && open && available && (tab === 'sent' || Boolean(sentReceiptId)),
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
    refetchInterval: 5_000,
  })
  const inboxQuery = useQuery({
    queryKey: inboxKey,
    queryFn: async () =>
      (
        await api.getEnvelope<AssistantMeshInquiryListEnvelope>(
          `${MESH_BASE}/inquiries?direction=inbox`,
        )
      ).items,
    enabled: Boolean(owner) && open && available && tab === 'inbox',
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: true,
    refetchInterval: tab === 'inbox' ? 10_000 : false,
  })

  const linkedQuery = useQuery({
    queryKey: linkedKey,
    queryFn: () => readReceptionInquiry(activeLink!.id),
    enabled: Boolean(owner && open && available && activeLink),
    retry: false,
    refetchInterval: resolvedInquiryId === inquiryId ? 5_000 : false,
  })

  const linked = linkedQuery.data
  const portalInquiry =
    activeLink &&
    linkedQuery.isSuccess &&
    (!linkedQuery.isFetching || resolvedInquiryId === inquiryId) &&
    linked &&
    linked.id === inquiryId &&
    (linked.ownerId === owner || linked.callerId === owner) &&
    !['expired', 'invalidated'].includes(linked.status)
      ? linked
      : undefined
  const portalDirection = portalInquiry?.ownerId === owner ? 'inbox' : 'sent'
  const searched = readableQueryData(searchQuery) ?? []
  const sent = includeLinkedInquiry(
    (readableQueryData(sentQuery) ?? []).filter((item) => item.callerId === owner),
    inquiryId,
    portalDirection === 'sent' ? portalInquiry : undefined,
  )
  const inbox = includeLinkedInquiry(
    (readableQueryData(inboxQuery) ?? []).filter((item) => item.ownerId === owner),
    inquiryId,
    portalDirection === 'inbox' ? portalInquiry : undefined,
  )
  const sentResult =
    sentQuery.isError && portalInquiry?.id !== sentReceiptId
      ? undefined
      : sent.find((item) => item.id === sentReceiptId)

  useEffect(() => {
    if (!profile.data) return
    setProfileOpen(profile.data.open)
    setProfileAway(profile.data.away ?? false)
    setProfileIntro(profile.data.intro ?? '')
  }, [profile.data?.open, profile.data?.away, profile.data?.intro])

  useEffect(() => {
    if (!mention || !available || mention.request <= lastMention.current) return
    lastMention.current = mention.request
    setOpen(true)
    setTab('find')
    setSearch(mention.query)
    setSearchTerm(mention.query)
    setSelected(undefined)
    setSeedQuestion(mention.question)
    setQuestion('')
    setPreview(undefined)
    setPreviewFor('')
    setSentReceiptId('')
  }, [available, mention?.request])

  useEffect(() => {
    if (!available) setOpen(false)
  }, [available])

  useEffect(() => {
    if (dismissSignal === lastDismissSignal.current) return
    lastDismissSignal.current = dismissSignal
    setOpen(false)
  }, [dismissSignal])

  useEffect(() => {
    if (open === wasOpen.current) return
    wasOpen.current = open
    onOpenChangeRef.current?.(open)
  }, [open])

  useEffect(() => {
    if (!inquiryId) {
      appliedInquiryId.current = ''
      setLinkedVisit(undefined)
      setResolvedInquiryId('')
      return
    }
    if (!available || appliedInquiryId.current === inquiryId) return
    appliedInquiryId.current = inquiryId
    setLinkedVisit({ id: inquiryId, generation: ++visitGeneration.current })
    setOpen(true)
    setTab('inbox')
    setReplyTarget('')
    setReplyText('')
    setShareTarget('')
  }, [available, inquiryId])

  useEffect(() => {
    if (!portalInquiry || resolvedInquiryId === portalInquiry.id) return
    setTab(portalDirection)
    if (portalDirection === 'inbox' && portalInquiry.status === 'pending') {
      setReplyTarget(portalInquiry.id)
    }
    setResolvedInquiryId(portalInquiry.id)
  }, [portalDirection, portalInquiry, resolvedInquiryId])

  useEffect(() => {
    if (!inquiryId || !linkedQuery.isError) return
    return claimApiErrorPresentation(linkedQuery.error)
  }, [inquiryId, linkedQuery.error, linkedQuery.isError])

  useEffect(() => {
    const redact = (key: readonly unknown[], query: { error: Error | null }) => {
      if (queryAccessDenied(query)) queryClient.setQueryData(key, undefined)
    }
    redact(searchKey, searchQuery)
    redact(sentKey, sentQuery)
    redact(inboxKey, inboxQuery)
  }, [inboxKey, inboxQuery, queryClient, searchKey, searchQuery, sentKey, sentQuery])

  const invalidateInquiries = () => {
    void queryClient.invalidateQueries({ queryKey: sentKey })
    void queryClient.invalidateQueries({ queryKey: inboxKey })
    if (activeLink) void queryClient.invalidateQueries({ queryKey: linkedKey })
  }

  const refreshInbox = () => queryClient.invalidateQueries({ queryKey: inboxKey })
  const recordInquiry = async (item: AssistantMeshInquiry) => {
    if (item.ownerId !== owner && item.callerId !== owner) return
    const key = item.ownerId === owner ? inboxKey : sentKey
    await queryClient.cancelQueries({ queryKey: key })
    if (queryClient.getQueryState(key)?.status === 'success') {
      queryClient.setQueryData<AssistantMeshInquiry[]>(key, (items) =>
        items?.map((entry) => (entry.id === item.id ? item : entry)),
      )
    }
    if (activeLink && item.id === activeLink.id) {
      await queryClient.cancelQueries({ queryKey: linkedKey })
      queryClient.setQueryData(linkedKey, item)
    }
  }
  const visibleSent = sentQuery.isError
    ? sent.filter((item) => item.id === portalInquiry?.id)
    : sent
  const visibleInbox = inboxQuery.isError
    ? inbox.filter((item) => item.id === portalInquiry?.id || item.id === shareTarget)
    : inbox

  const previewMutation = useMutation({
    mutationFn: async (value: string) =>
      (
        await api.post<AssistantMeshQuestionPreviewEnvelope>(`${MESH_BASE}/inquiries/preview`, {
          question: value,
        })
      ).data,
    onSuccess: (item, value) => {
      setPreview(item)
      setPreviewFor(value)
    },
  })

  // Submission is idempotent. A lost response can be retried with the same frozen tuple.
  const send = useMutation({
    mutationFn: async (input: AssistantMeshInquiryInput) =>
      (await api.post<AssistantMeshInquiryEnvelope>(`${MESH_BASE}/inquiries`, input)).data,
    onSuccess: (item) => {
      setSentReceiptId(item.id)
      setPreview(undefined)
      setPreviewFor('')
      setQuestion('')
      invalidateInquiries()
    },
  })

  const reply = useOperationMutation(
    {
      mutationFn: async (input: { id: string; answer: string }) =>
        (
          await api.post<AssistantMeshInquiryEnvelope>(
            `${MESH_BASE}/inquiries/${encodeURIComponent(input.id)}/reply`,
            { answer: input.answer },
          )
        ).data,
      onSuccess: () => {
        setReplyTarget('')
        setReplyText('')
        invalidateInquiries()
      },
      onError: refreshInbox,
    },
    {
      label: ['仅回复该同事', 'Reply privately'],
      target: () => inbox.find((item) => item.id === replyTarget)?.callerName ?? '提问同事',
    },
  )

  const saveProfile = useOperationMutation(
    {
      mutationFn: async () =>
        (
          await api.put<AssistantMeshReceptionProfileEnvelope>(`${MESH_BASE}/profile`, {
            open: profileOpen,
            away: profileAway,
            intro: profileIntro,
          })
        ).data,
      onSuccess: (item) => {
        queryClient.setQueryData([...baseKey, 'profile'], item)
        setProfileSaved(true)
      },
    },
    {
      label: ['保存助手名片', 'Save assistant card'],
      target: () => owner,
    },
  )

  const close = () => {
    setOpen(false)
    setTab('find')
    setSearch('')
    setSearchTerm('')
    setSelected(undefined)
    setSeedQuestion('')
    setQuestion('')
    setPreview(undefined)
    setPreviewFor('')
    setSentReceiptId('')
    setReplyTarget('')
    setReplyText('')
    setShareTarget('')
    if (inquiryId) onInquiryDismiss?.()
  }

  const choose = (assistant: AssistantMeshDiscoveredAssistant) => {
    setSelected(assistant)
    setQuestion(seedQuestion)
    setSeedQuestion('')
    setPreview(undefined)
    setPreviewFor('')
    setSentReceiptId('')
  }

  const editQuestion = (value: string) => {
    setQuestion(value)
    setPreview(undefined)
    setPreviewFor('')
    setSentReceiptId('')
  }

  const runPreview = () => {
    const value = question.trim()
    if (!selected || !value || previewMutation.isPending) return
    previewMutation.mutate(value)
  }

  const confirmSend = () => {
    if (!selected || !preview || preview.blocked || previewFor !== question.trim()) return
    if (send.isPending || send.isError) return
    send.mutate({
      ownerId: selected.ownerId,
      requestId: crypto.randomUUID(),
      question: preview.question,
    })
  }

  if (!available) return null

  const findPane = (
    <Space orientation="vertical" size={14} style={{ width: '100%' }}>
      <Input.Search
        aria-label="按姓名或公开主题查找助手"
        value={search}
        allowClear
        placeholder="按姓名或公开主题查找助手"
        enterButton="查找"
        loading={searchQuery.isFetching}
        onChange={(event) => setSearch(event.target.value)}
        onSearch={(value) => setSearchTerm(value)}
      />
      <ReadFeedback query={searchQuery} label="可问询助手" />
      {searchQuery.isPending ? (
        <Spin />
      ) : searchQuery.isError && !queryAccessDenied(searchQuery) ? (
        <ContextFeedback
          type="error"
          title="助手列表读取失败"
          description={errorText(searchQuery.error)}
        />
      ) : queryAccessDenied(searchQuery) ? (
        <ContextFeedback type="warning" title="没有查找同事助手的权限" />
      ) : searched.length === 0 ? (
        <Empty description="没有匹配的同事助手" />
      ) : (
        <ul className="soha-ai-reception-list is-compact">
          {searched.map((assistant) => (
            <li key={assistant.ownerId} className="soha-ai-reception-list__item">
              <Button
                type="text"
                block
                aria-pressed={selected?.ownerId === assistant.ownerId}
                style={{ height: 'auto', padding: 12, textAlign: 'left', whiteSpace: 'normal' }}
                onClick={() => choose(assistant)}
              >
                <Flex vertical gap={6} style={{ width: '100%' }}>
                  <Flex align="center" gap={8} wrap="wrap">
                    <Text strong>{assistant.name}</Text>
                    {assistant.away ? <Tag color="gold">可能延迟回复</Tag> : null}
                  </Flex>
                  {assistant.intro ? <Text type="secondary">{assistant.intro}</Text> : null}
                  <Space size={[4, 4]} wrap>
                    {assistant.topics.map((topic) => (
                      <Tag key={topic}>{topic}</Tag>
                    ))}
                  </Space>
                </Flex>
              </Button>
            </li>
          ))}
        </ul>
      )}

      {selected ? (
        <Space orientation="vertical" size={10} style={{ width: '100%' }}>
          <Title level={5} style={{ margin: 0 }}>
            向 {selected.name} 提问
          </Title>
          <Text type="secondary">
            问询内容可能被审计，关闭后保留 {profile.data?.retentionDays ?? 0} 天。
          </Text>
          <Input.TextArea
            aria-label="问题内容"
            value={question}
            autoSize={{ minRows: 4, maxRows: 8 }}
            maxLength={2000}
            placeholder="写下要问询的问题"
            onChange={(event) => editQuestion(event.target.value)}
          />
          <Flex gap={8} wrap="wrap">
            <Button
              onClick={runPreview}
              loading={previewMutation.isPending}
              disabled={!question.trim() || send.isPending}
            >
              预览发送内容
            </Button>
            <Button
              type="primary"
              onClick={confirmSend}
              disabled={
                !preview ||
                preview.blocked ||
                previewFor !== question.trim() ||
                send.isPending ||
                send.isError
              }
            >
              确认发送
            </Button>
          </Flex>
          {previewMutation.isError ? (
            <ContextFeedback
              type="error"
              title="预览失败"
              description={errorText(previewMutation.error)}
            />
          ) : null}
          {preview ? (
            <ContextFeedback
              type={preview.blocked ? 'error' : 'info'}
              title={preview.blocked ? '内容包含敏感信息，暂不能发送' : '即将发送的问题'}
              description={
                preview.blocked ? '请修改问题并重新预览。' : '请核对以下纯文本，确认后才会发送。'
              }
            />
          ) : null}
          {preview && !preview.blocked ? (
            <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>{preview.question}</Paragraph>
          ) : null}
        </Space>
      ) : null}
      {sentResult ? (
        <InquiryResult
          inquiry={sentResult}
          onOpenSkill={onOpenSuggestedSkill}
          onFeedbackSaved={recordInquiry}
        />
      ) : null}
    </Space>
  )

  const inquiryList = (
    query: typeof sentQuery,
    items: AssistantMeshInquiry[],
    direction: 'sent' | 'inbox',
  ) => (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Flex justify="flex-end">
        <Button
          icon={<AnimatedIcon name="refresh-cw" />}
          loading={query.isFetching || (Boolean(inquiryId) && linkedQuery.isFetching)}
          onClick={() => {
            void query.refetch()
            if (activeLink) void linkedQuery.refetch()
          }}
        >
          刷新
        </Button>
      </Flex>
      <ReadFeedback query={query} label={direction === 'sent' ? '已发出问询' : '待办收件箱'} />
      {items.length === 0 ? (
        queryAccessDenied(query) ? (
          <ContextFeedback type="warning" title="没有读取问询的权限" />
        ) : query.isPending ? (
          <Spin />
        ) : query.isError ? (
          <ContextFeedback type="error" title="问询读取失败" description={errorText(query.error)} />
        ) : (
          <Empty description={direction === 'sent' ? '还没有发出问询' : '暂无待办问询'} />
        )
      ) : (
        <ul className="soha-ai-reception-list">
          {items.map((inquiry) => (
            <li key={inquiry.id} className="soha-ai-reception-list__item">
              <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                <Flex gap={8} align="center" wrap="wrap">
                  <Tag color={inquiry.status === 'pending' ? 'gold' : 'blue'}>
                    {STATUS_LABEL[inquiry.status]}
                  </Tag>
                  <Text strong>
                    {direction === 'sent' ? inquiry.ownerName : inquiry.callerName}
                  </Text>
                  <Text type="secondary">{observedAt(inquiry.createdAt)}</Text>
                </Flex>
                <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>
                  {inquiry.question}
                </Paragraph>
                {inquiry.status === 'pending' && direction === 'inbox' ? (
                  replyTarget === inquiry.id ? (
                    <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                      <Input.TextArea
                        aria-label="仅回复该同事的内容"
                        value={replyText}
                        autoSize={{ minRows: 3, maxRows: 8 }}
                        maxLength={4000}
                        placeholder="写下只回复给这位同事的内容"
                        onChange={(event) => setReplyText(event.target.value)}
                      />
                      <Flex gap={8} wrap="wrap">
                        <Button
                          type="primary"
                          loading={reply.isPending}
                          disabled={!replyText.trim() || reply.blocked}
                          onClick={() => reply.mutate({ id: inquiry.id, answer: replyText.trim() })}
                        >
                          仅回复该同事
                        </Button>
                        <Button
                          onClick={() => {
                            setReplyTarget('')
                            setReplyText('')
                            setShareTarget('')
                          }}
                        >
                          取消
                        </Button>
                        <Button
                          disabled={reply.isPending}
                          onClick={() => {
                            setReplyTarget('')
                            setReplyText('')
                            setShareTarget(inquiry.id)
                          }}
                        >
                          结案并沉淀
                        </Button>
                      </Flex>
                    </Space>
                  ) : shareTarget !== inquiry.id ? (
                    <Space wrap>
                      <Button
                        onClick={() => {
                          setReplyTarget(inquiry.id)
                          setReplyText('')
                          setShareTarget('')
                        }}
                      >
                        回复该同事
                      </Button>
                      <Button
                        onClick={() => {
                          setReplyTarget('')
                          setReplyText('')
                          setShareTarget(inquiry.id)
                        }}
                      >
                        结案并沉淀
                      </Button>
                    </Space>
                  ) : null
                ) : (
                  <InquiryResult
                    inquiry={inquiry}
                    onOpenSkill={onOpenSuggestedSkill}
                    onFeedbackSaved={direction === 'sent' ? recordInquiry : undefined}
                  />
                )}
                {direction === 'inbox' &&
                shareTarget === inquiry.id &&
                inquiry.status === 'pending' ? (
                  <InquiryShareComposer
                    key={`${inquiry.id}:${owner}`}
                    owner={owner}
                    inquiry={inquiry}
                    onCancel={() => setShareTarget('')}
                    onReconciled={recordInquiry}
                  />
                ) : null}
                {direction === 'inbox' && inquiry.sharedExperienceCard ? (
                  <ContextFeedback
                    type="success"
                    title="已结案并沉淀"
                    description="私密答复已发送，团队经验卡已发布。"
                  />
                ) : direction === 'inbox' &&
                  inquiry.status !== 'pending' &&
                  (shareTarget === inquiry.id || replyTarget === inquiry.id) ? (
                  <ContextFeedback
                    type="info"
                    title="该问询已关闭"
                    description={
                      shareTarget === inquiry.id && inquiry.status === 'replied'
                        ? '该问询已私下结案，未发布团队经验卡。'
                        : undefined
                    }
                  />
                ) : null}
                {replyTarget === inquiry.id && inquiry.status === 'pending' ? reply.feedback : null}
              </Space>
            </li>
          ))}
        </ul>
      )}
    </Space>
  )

  const profilePane = (
    <Space orientation="vertical" size={14} style={{ width: '100%' }}>
      <ReadFeedback query={profile} label="助手名片" />
      <ContextFeedback
        type="info"
        title="同事只会在你开放助手名片后看到可问询入口，并可看到当前是否暂离。"
      />
      <Flex justify="space-between" align="center" gap={12} wrap="wrap">
        <Text strong>开放同事问询</Text>
        <Switch
          aria-label="开放同事问询"
          checked={profileOpen}
          onChange={(value) => {
            setProfileOpen(value)
            setProfileSaved(false)
          }}
        />
      </Flex>
      <Flex justify="space-between" align="center" gap={12} wrap="wrap">
        <Text strong>暂离，可能延迟回复</Text>
        <Switch
          aria-label="暂离"
          checked={profileAway}
          onChange={(value) => {
            setProfileAway(value)
            setProfileSaved(false)
          }}
        />
      </Flex>
      <Input.TextArea
        aria-label="助手简介"
        value={profileIntro}
        autoSize={{ minRows: 3, maxRows: 6 }}
        maxLength={280}
        placeholder="介绍你可以被同事问询的范围"
        onChange={(event) => {
          setProfileIntro(event.target.value)
          setProfileSaved(false)
        }}
      />
      <Text type="secondary">问询关闭后保留 {profile.data?.retentionDays ?? 0} 天。</Text>
      <Flex gap={8} align="center" wrap="wrap">
        <Button
          type="primary"
          loading={saveProfile.isPending}
          disabled={saveProfile.blocked}
          onClick={() => saveProfile.mutate()}
        >
          保存名片设置
        </Button>
        {profileSaved ? <Text type="success">已保存</Text> : null}
      </Flex>
      {saveProfile.feedback}
    </Space>
  )

  return (
    <>
      <Tooltip title="助手问询">
        <Button
          aria-label="助手问询"
          className="soha-ai-rail-action soha-icon-trigger"
          icon={<AnimatedIcon name="chat" />}
          onClick={() => setOpen(true)}
        />
      </Tooltip>
      <SplitInspector
        destroyOnHidden
        width={400}
        defaultWide
        dataTestId="copilot-assistant-reception-inspector"
        ariaLabel="助手问询"
        open={open}
        onClose={close}
        title="助手问询"
      >
        {send.isError && send.variables ? (
          <ContextFeedback
            type="error"
            title="问询提交失败"
            description={errorText(send.error)}
            action={
              <Space>
                <Button onClick={() => send.mutate(send.variables!)}>重试原问询</Button>
                {!writeOutcomeUnknown(send.error) ? (
                  <Button onClick={() => send.reset()}>关闭提示</Button>
                ) : null}
              </Space>
            }
          />
        ) : null}
        {inquiryId && !portalInquiry ? (
          linkedQuery.isFetching || linkedQuery.isPending ? (
            <Spin />
          ) : (
            <ContextFeedback
              type="warning"
              title="该问询当前不可查看"
              description="问询可能已过期、已失效，或当前账号无权查看。"
            />
          )
        ) : null}
        <Tabs
          activeKey={tab}
          onChange={(key) => setTab(key as ReceptionTab)}
          items={[
            { key: 'find', label: '查找', children: findPane },
            { key: 'sent', label: '已发出', children: inquiryList(sentQuery, visibleSent, 'sent') },
            {
              key: 'inbox',
              label: '收件箱',
              children: inquiryList(inboxQuery, visibleInbox, 'inbox'),
            },
            { key: 'profile', label: '我的名片', children: profilePane },
            {
              key: 'delegations',
              label: '本机委托',
              children:
                open && available && tab === 'delegations' ? (
                  <AssistantDelegations owner={owner} />
                ) : null,
            },
          ]}
        />
      </SplitInspector>
    </>
  )
}

function InquiryResult({
  inquiry,
  onOpenSkill,
  onFeedbackSaved,
}: {
  inquiry: AssistantMeshInquiry
  onOpenSkill?: (skill: AssistantMeshSkillReference) => void
  onFeedbackSaved?: (inquiry: AssistantMeshInquiry) => Promise<void>
}) {
  if (['processing', 'pending', 'expired', 'invalidated'].includes(inquiry.status)) {
    return <Text type="secondary">{STATUS_LABEL[inquiry.status]}</Text>
  }
  const suggestedSkill = inquiry.suggestedSkill
  return (
    <Space orientation="vertical" size={6} style={{ width: '100%' }}>
      <Text strong>{inquiry.status === 'answered' ? '自动答复' : '同事回复'}</Text>
      <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>{inquiry.answer}</Paragraph>
      {suggestedSkill && onOpenSkill ? (
        <Button onClick={() => onOpenSkill(suggestedSkill)}>打开诊断 Skill</Button>
      ) : null}
      {inquiry.citations?.length ? (
        <Space orientation="vertical" size={2}>
          <Text type="secondary">引用来源</Text>
          {inquiry.citations.map((citation) => (
            <Text key={`${citation.assetId}:${citation.version}`} type="secondary">
              {citation.title} · v{citation.version} · {observedAt(citation.observedAt)}
            </Text>
          ))}
        </Space>
      ) : null}
      {onFeedbackSaved ? (
        <InquiryReuseFeedback inquiry={inquiry} onSaved={onFeedbackSaved} />
      ) : null}
    </Space>
  )
}
