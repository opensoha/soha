import { ContextFeedback } from '@/components/context-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { providerPortalKeys } from '@/features/provider-portal'
import { api, ApiError } from '@/services/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { writeOutcomeUnknown } from '@/utils/query-feedback'
import type {
  AssistantMeshInquiry,
  AssistantMeshInquiryEnvelope,
  AssistantMeshInquiryShareReplyInput,
  AssistantMeshSkillReference,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQueryClient } from '@tanstack/react-query'
import { Button, Flex, Input, InputNumber, Select, Space, Tag, Typography } from 'antd'
import { useEffect, useState } from 'react'

import { readReceptionInquiry, receptionInquiryPath } from './assistant-reception-inquiry'
import { SkillRefSelect, usePublishedSkillOptions } from './skill-ref-select'

const { Paragraph, Text, Title } = Typography

type LifetimeMode = 'default' | '30' | '90' | 'custom'

type SharePreview = {
  input: AssistantMeshInquiryShareReplyInput
  problem: string
  evidence: string
  applicability: string
  audienceLabel: string
  lifetimeLabel: string
  skillLabel: string
}

function shareSummary(problem: string, evidence: string, applicability: string) {
  return [`问题：${problem}`, `证据：${evidence}`, `适用范围：${applicability}`].join('\n\n')
}

export function InquiryShareComposer({
  owner,
  inquiry,
  onCancel,
  onReconciled,
}: {
  owner: string
  inquiry: AssistantMeshInquiry
  onCancel: () => void
  onReconciled: (inquiry: AssistantMeshInquiry) => Promise<void>
}) {
  const user = useAuthStore((state) => state.user)
  const queryClient = useQueryClient()
  const [privateAnswer, setPrivateAnswer] = useState('')
  const [title, setTitle] = useState('')
  const [problem, setProblem] = useState('')
  const [evidence, setEvidence] = useState('')
  const [applicability, setApplicability] = useState('')
  const [teams, setTeams] = useState<string[]>([])
  const [lifetimeMode, setLifetimeMode] = useState<LifetimeMode>('default')
  const [customLifetime, setCustomLifetime] = useState(90)
  const [skillRef, setSkillRef] = useState<AssistantMeshSkillReference>()
  const [draftPreview, setPreview] = useState<SharePreview>()
  const [checkedInput, setCheckedInput] = useState<AssistantMeshInquiryShareReplyInput>()
  const [checking, setChecking] = useState(false)
  const [dlpRejection, setDlpRejection] = useState<{
    content: string
    message: string
  }>()

  const skills = usePublishedSkillOptions(owner)
  const defaults = skills.defaults
  const defaultLifetimeDays = defaults?.lifetimeDays ?? 90
  const lifetimeDays =
    lifetimeMode === 'custom'
      ? customLifetime
      : lifetimeMode === 'default'
        ? defaultLifetimeDays
        : Number(lifetimeMode)
  const teamIds = user?.userId === owner ? (user.teams ?? []) : []
  const selectedTeams = teams.filter((id) => teamIds.includes(id))
  const preview = draftPreview?.input.audience.teams?.every((id) => teamIds.includes(id))
    ? draftPreview
    : undefined
  const content = JSON.stringify([
    privateAnswer.trim(),
    title.trim(),
    shareSummary(problem.trim(), evidence.trim(), applicability.trim()),
  ])
  const flagged = dlpRejection?.content === content ? dlpRejection.message : undefined
  const complete =
    Boolean(privateAnswer.trim()) &&
    Boolean(title.trim()) &&
    Boolean(problem.trim()) &&
    Boolean(evidence.trim()) &&
    Boolean(applicability.trim()) &&
    selectedTeams.length > 0 &&
    Number.isInteger(lifetimeDays) &&
    lifetimeDays >= 7 &&
    lifetimeDays <= 365

  const clearPreview = () => setPreview(undefined)

  const reconcile = async (input: AssistantMeshInquiryShareReplyInput, uncertain: boolean) => {
    setChecking(true)
    try {
      const current = await readReceptionInquiry(inquiry.id)
      if (current?.id !== inquiry.id || current.ownerId !== owner) return
      await onReconciled(current)
      if (current.status === 'pending' && uncertain) setCheckedInput(input)
      if (current.status !== 'pending') {
        void queryClient.invalidateQueries({ queryKey: providerPortalKeys.inboxAll() })
      }
    } catch {
      // A failed read leaves the submission fenced.
    } finally {
      setChecking(false)
    }
  }

  const share = useOperationMutation(
    {
      mutationFn: async (input: AssistantMeshInquiryShareReplyInput) =>
        (
          await api.post<AssistantMeshInquiryEnvelope>(
            `${receptionInquiryPath(inquiry.id)}/reply-and-publish`,
            input,
          )
        ).data,
      onSuccess: async (result) => {
        await onReconciled(result)
        void queryClient.invalidateQueries({ queryKey: providerPortalKeys.inboxAll() })
      },
      onError: async (error, input) => {
        if (error instanceof ApiError && error.code === 'assistant_mesh_sensitive_content') {
          setDlpRejection({
            content: JSON.stringify([input.answer, input.title, input.summary]),
            message: error.message,
          })
        } else if (writeOutcomeUnknown(error)) {
          await reconcile(input, true)
        } else if (error instanceof ApiError && error.status === 409) {
          await reconcile(input, false)
        }
      },
    },
    {
      label: ['结案并沉淀', 'Resolve and share'],
      target: () => inquiry.callerName || '提问同事',
    },
  )

  const { outcomeUnknown, resolveUnknown } = share
  useEffect(() => {
    if (!checkedInput || !outcomeUnknown) return
    // Core accepts only one close from pending; retry the same preview after re-reading it.
    resolveUnknown(checkedInput)
    setCheckedInput(undefined)
  }, [checkedInput, outcomeUnknown, resolveUnknown])

  const showPreview = () => {
    if (!complete || flagged || share.blocked) return
    const cleanProblem = problem.trim()
    const cleanEvidence = evidence.trim()
    const cleanApplicability = applicability.trim()
    const selectedSkill = skillRef
      ? skills.options.find(
          (option) =>
            option.assetId === skillRef.assetId &&
            option.version === skillRef.version &&
            option.digest === skillRef.digest,
        )
      : undefined
    setPreview({
      input: {
        answer: privateAnswer.trim(),
        title: title.trim(),
        summary: shareSummary(cleanProblem, cleanEvidence, cleanApplicability),
        kind: 'experience_card',
        mode: 'team_experience_card',
        audience: { visibility: 'teams', teams: selectedTeams },
        lifetimeDays,
        ...(skillRef ? { skillRef } : {}),
      },
      problem: cleanProblem,
      evidence: cleanEvidence,
      applicability: cleanApplicability,
      audienceLabel: `指定团队 · ${selectedTeams.join('、')}`,
      lifetimeLabel: `${lifetimeDays} 天`,
      skillLabel: skillRef
        ? selectedSkill
          ? `${selectedSkill.title} · v${selectedSkill.version}`
          : `已关联 Skill · v${skillRef.version}`
        : '不关联 Skill',
    })
  }

  const submit = () => {
    if (!preview || flagged || share.blocked) return
    share.mutate(preview.input)
  }

  const sensitivityFeedback = flagged ? (
    <ContextFeedback type="error" title="检测到敏感内容" description={flagged} />
  ) : null

  if (preview) {
    return (
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <Title level={5} style={{ margin: 0 }}>
          确认结案与共享内容
        </Title>
        <ContextFeedback
          type="info"
          title="私密答复与团队经验卡将分别写入"
          description="团队内容不会自动带入问询问题或私密答复。"
        />
        <div>
          <Tag color="blue">仅提问同事可见</Tag>
          <Paragraph style={{ margin: '8px 0 0', whiteSpace: 'pre-wrap' }}>
            {preview.input.answer}
          </Paragraph>
        </div>
        <div>
          <Tag color="gold">团队经验卡</Tag>
          <Title level={5} style={{ margin: '8px 0 4px' }}>
            {preview.input.title}
          </Title>
          <Space orientation="vertical" size={4} style={{ width: '100%' }}>
            <Text strong>问题</Text>
            <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>{preview.problem}</Paragraph>
            <Text strong>证据</Text>
            <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>{preview.evidence}</Paragraph>
            <Text strong>适用范围</Text>
            <Paragraph style={{ margin: 0, whiteSpace: 'pre-wrap' }}>
              {preview.applicability}
            </Paragraph>
          </Space>
        </div>
        <Flex gap={8} wrap="wrap">
          <Tag>可见范围：{preview.audienceLabel}</Tag>
          <Tag>有效期：{preview.lifetimeLabel}</Tag>
          <Tag>关联 Skill：{preview.skillLabel}</Tag>
        </Flex>
        {sensitivityFeedback}
        {share.outcomeUnknown && share.variables ? (
          <ContextFeedback
            type="warning"
            title="结案结果待确认"
            action={
              <Button
                loading={checking}
                onClick={() => share.variables && void reconcile(share.variables, true)}
              >
                核对结案回执
              </Button>
            }
          />
        ) : null}
        {share.feedback}
        <Flex gap={8} wrap="wrap">
          <Button
            type="primary"
            loading={share.isPending}
            disabled={share.blocked || Boolean(flagged)}
            onClick={submit}
          >
            确认并发送
          </Button>
          <Button disabled={share.blocked} onClick={() => setPreview(undefined)}>
            返回修改
          </Button>
          <Button disabled={share.blocked} onClick={onCancel}>
            取消
          </Button>
        </Flex>
      </Space>
    )
  }

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Title level={5} style={{ margin: 0 }}>
        结案并沉淀
      </Title>
      <ContextFeedback
        type="info"
        title="私密答复与团队经验卡分别填写"
        description="私密内容只回复给提问同事；团队卡不会自动带入问询问题或私密答复。"
      />
      <Input.TextArea
        aria-label="私密答复内容"
        value={privateAnswer}
        autoSize={{ minRows: 3, maxRows: 8 }}
        maxLength={4000}
        placeholder="只回复给提问同事的结案答复"
        onChange={(event) => {
          setPrivateAnswer(event.target.value)
          clearPreview()
        }}
      />
      <Input
        aria-label="团队经验卡标题"
        value={title}
        maxLength={256}
        placeholder="团队经验卡标题"
        onChange={(event) => {
          setTitle(event.target.value)
          clearPreview()
        }}
      />
      <Input.TextArea
        aria-label="团队经验卡问题"
        value={problem}
        autoSize={{ minRows: 2, maxRows: 6 }}
        maxLength={4000}
        placeholder="问题：可复用的故障或需求现象"
        onChange={(event) => {
          setProblem(event.target.value)
          clearPreview()
        }}
      />
      <Input.TextArea
        aria-label="团队经验卡证据"
        value={evidence}
        autoSize={{ minRows: 2, maxRows: 8 }}
        maxLength={4000}
        placeholder="证据：诊断依据、关键日志或验证结果"
        onChange={(event) => {
          setEvidence(event.target.value)
          clearPreview()
        }}
      />
      <Input.TextArea
        aria-label="团队经验卡适用范围"
        value={applicability}
        autoSize={{ minRows: 2, maxRows: 6 }}
        maxLength={4000}
        placeholder="适用范围：环境、版本或前置条件"
        onChange={(event) => {
          setApplicability(event.target.value)
          clearPreview()
        }}
      />
      <SkillRefSelect
        owner={owner}
        value={skillRef}
        onChange={(value) => {
          setSkillRef(value ?? undefined)
          clearPreview()
        }}
        ariaLabel="关联诊断 Skill（可选）"
      />
      {skills.isError ? (
        <ContextFeedback
          type="warning"
          title="发布默认值或 Skill 列表读取失败"
          description="仍可使用默认有效期提交；Skill 可暂不关联。"
        />
      ) : null}
      <Select
        mode="multiple"
        aria-label="经验卡可见团队"
        options={teamIds.map((id) => ({ value: id, label: id }))}
        value={selectedTeams}
        disabled={teamIds.length === 0}
        placeholder="选择经验卡可见团队"
        onChange={(value) => {
          setTeams(value)
          clearPreview()
        }}
        style={{ width: '100%' }}
      />
      {teamIds.length === 0 ? (
        <Text type="secondary">当前没有可共享的团队，可以仅回复该同事。</Text>
      ) : null}
      <Flex gap={8} align="center" wrap="wrap">
        <Text>有效期</Text>
        <Select
          aria-label="经验卡有效期"
          value={lifetimeMode}
          onChange={(value) => {
            setLifetimeMode(value)
            clearPreview()
          }}
          options={[
            {
              value: 'default',
              label: `组织默认 · ${defaultLifetimeDays} 天`,
            },
            { value: '30', label: '30 天' },
            { value: '90', label: '90 天' },
            { value: 'custom', label: '自定义' },
          ]}
          style={{ width: 160 }}
        />
        {lifetimeMode === 'custom' ? (
          <InputNumber
            aria-label="自定义经验卡有效期"
            min={7}
            max={365}
            value={customLifetime}
            suffix="天"
            onChange={(value) => {
              setCustomLifetime(value ?? 90)
              clearPreview()
            }}
          />
        ) : null}
      </Flex>
      {sensitivityFeedback}
      {share.feedback}
      <Flex gap={8} wrap="wrap">
        <Button
          type="primary"
          disabled={!complete || share.blocked || Boolean(flagged)}
          onClick={showPreview}
        >
          预览结案与共享
        </Button>
        <Button disabled={share.blocked} onClick={onCancel}>
          取消
        </Button>
      </Flex>
    </Space>
  )
}
