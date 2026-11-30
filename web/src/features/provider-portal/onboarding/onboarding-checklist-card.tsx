import { ReadFeedback } from '@/components/request-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { localeText, useI18n } from '@/i18n'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import {
  ArrowRightOutlined,
  CheckCircleFilled,
  CheckOutlined,
  RocketOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons'
import type {
  PortalOnboardingChecklist,
  PortalOnboardingStep,
  PortalOnboardingStepKey,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Card, Progress, Skeleton, Tag, Typography } from 'antd'
import { useNavigate } from 'react-router-dom'
import { portalOnboardingQueries } from './queries'
import { portalOnboardingMutations } from './mutations'
import './onboarding-checklist-card.css'

const { Text, Title } = Typography

const STEP_TEXT: Record<
  PortalOnboardingStepKey,
  { title: [string, string]; description: [string, string]; action: [string, string] }
> = {
  account_mfa: {
    title: ['开启多因素认证', 'Enable multi-factor authentication'],
    description: [
      '为账户启用 MFA 或通行密钥，保护企业应用与个人助手。',
      'Protect company apps and your assistant with MFA or passkeys.',
    ],
    action: ['配置安全认证', 'Configure security'],
  },
  desktop_client: {
    title: ['安装并登录 Soha App 桌面端入网', 'Install and sign in to the Soha desktop app'],
    description: [
      '安装桌面客户端并登录，让工作区设备获得统一入网能力。',
      'Install the desktop client and sign in to enroll your workspace device.',
    ],
    action: ['获取桌面端', 'Get desktop app'],
  },
  launch_first_app: {
    title: ['访问首个企业应用或同事作品', "Open a company app or a colleague's work"],
    description: [
      '从门户打开一个企业应用，或体验同事分享的工作区作品。',
      'Open a company app, or try a workspace project shared by a colleague.',
    ],
    action: ['浏览应用', 'Browse apps'],
  },
  meet_heya: {
    title: ['唤醒个人助手 Heya 协作空间', 'Awaken your Heya collaboration space'],
    description: [
      '与 Heya 开始一次协作，探索个人助手带来的工作方式。',
      'Start a collaboration with Heya and explore your personal assistant.',
    ],
    action: ['打开 Heya', 'Open Heya'],
  },
  workspace_hosting: {
    title: ['体验工作区应用托管或统一收件箱', 'Try workspace hosting or the unified inbox'],
    description: [
      '发布或浏览一个托管应用，并体验统一收件箱的协作入口。',
      'Publish or browse a hosted app and try the unified collaboration inbox.',
    ],
    action: ['查看我的作品', 'View my projects'],
  },
}

function stepText(step: PortalOnboardingStep, localeCode: 'zh_CN' | 'en_US') {
  const text = STEP_TEXT[step.key]
  if (!text) return { title: step.title, description: step.description, action: step.actionLabel }
  return {
    title: localeText(localeCode, ...text.title),
    description: localeText(localeCode, ...text.description),
    action: localeText(localeCode, ...text.action),
  }
}

function verificationLabel(step: PortalOnboardingStep, localeCode: 'zh_CN' | 'en_US') {
  if (step.verificationSource === 'system') {
    return localeText(localeCode, '系统已验证', 'System verified')
  }
  return localeText(localeCode, '手动标记', 'Manually marked')
}

export function PortalOnboardingChecklistCard() {
  const { localeCode } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const query = useQuery(portalOnboardingQueries.checklist())
  const mutation = useOperationMutation(portalOnboardingMutations.updateState(queryClient), {
    label: ['新员工入职向导', 'Onboarding guide'],
    target: () => localeText(localeCode, '门户入职向导', 'portal onboarding guide'),
  })
  const checklist = readableQueryData(query)
  const label = localeText(localeCode, '新员工入职向导', 'Onboarding Guide')

  if (queryAccessDenied(query)) return null
  if (query.isError) return <ReadFeedback query={query} label={label} />

  if (!Array.isArray(checklist?.steps)) {
    if (query.isPending || query.isFetching) {
      return (
        <div
          className="soha-onboarding-skeleton"
          role="status"
          aria-label={localeText(localeCode, '入职向导加载中', 'Loading onboarding guide')}
        >
          <Skeleton active title={false} paragraph={{ rows: 2 }} />
        </div>
      )
    }
    return null
  }

  if (checklist.dismissed && checklist.allCompleted) return null
  if (checklist.dismissed) {
    return (
      <>
        <Button
          className="soha-onboarding-pill"
          data-testid="portal-onboarding-pill"
          shape="round"
          icon={<RocketOutlined />}
          disabled={mutation.isPending}
          onClick={() => mutation.mutate({ resetDismissed: true })}
        >
          {localeText(
            localeCode,
            `${label} · 已完成 ${checklist.completedCount}/${checklist.totalCount}`,
            `${label} · ${checklist.completedCount}/${checklist.totalCount}`,
          )}
        </Button>
        {mutation.feedback}
      </>
    )
  }

  return (
    <Card className="soha-onboarding-card" data-testid="portal-onboarding-card">
      <div className="soha-onboarding-card__header">
        <div className="soha-onboarding-card__heading">
          <Text className="soha-onboarding-card__eyebrow">
            {localeText(localeCode, '欢迎加入工作区', 'Welcome to the workspace')}
          </Text>
          <Title level={4}>{label}</Title>
          <Text type="secondary">
            {localeText(
              localeCode,
              '按自己的节奏完成基础配置。系统会验证关键步骤，其余步骤可手动标记。',
              'Complete the basics at your own pace. Key steps are verified automatically, and the rest can be marked manually.',
            )}
          </Text>
        </div>
        <Button
          className="soha-onboarding-dismiss"
          disabled={mutation.isPending}
          onClick={() => mutation.mutate({ dismissed: true })}
        >
          {localeText(localeCode, '暂不显示', 'Dismiss')}
        </Button>
      </div>

      <div className="soha-onboarding-progress">
        <div className="soha-onboarding-progress__meta">
          <span>
            {localeText(
              localeCode,
              `已完成 ${checklist.completedCount}/${checklist.totalCount}`,
              `${checklist.completedCount}/${checklist.totalCount} completed`,
            )}
          </span>
          {checklist.allCompleted ? (
            <Tag color="success" icon={<CheckCircleFilled />}>
              {localeText(localeCode, '全部完成', 'All done')}
            </Tag>
          ) : null}
        </div>
        <Progress
          percent={Math.round((checklist.completedCount / Math.max(checklist.totalCount, 1)) * 100)}
          showInfo={false}
          aria-label={localeText(localeCode, '入职进度', 'Onboarding progress')}
        />
      </div>

      <div className="soha-onboarding-steps">
        {checklist.steps.map((step, index) => {
          const text = stepText(step, localeCode)
          const systemVerified = step.verificationSource === 'system'
          return (
            <div
              key={step.key}
              className={`soha-onboarding-step${step.completed ? ' is-complete' : ''}`}
              data-testid={`portal-onboarding-step-${step.key}`}
            >
              <div className="soha-onboarding-step__marker" aria-hidden="true">
                {step.completed ? <CheckOutlined /> : index + 1}
              </div>
              <div className="soha-onboarding-step__body">
                <div className="soha-onboarding-step__title-row">
                  <strong>{text.title}</strong>
                  {step.optional ? <Tag>{localeText(localeCode, '可选', 'Optional')}</Tag> : null}
                  {step.completed ? (
                    <Tag
                      color={systemVerified ? 'success' : 'processing'}
                      icon={systemVerified ? <SafetyCertificateOutlined /> : <CheckOutlined />}
                    >
                      {verificationLabel(step, localeCode)}
                    </Tag>
                  ) : null}
                </div>
                <Text type="secondary">{text.description}</Text>
                <div className="soha-onboarding-step__actions">
                  <Button type="link" onClick={() => navigate(step.actionPath)}>
                    {text.action}
                    <ArrowRightOutlined />
                  </Button>
                  {!step.completed && step.key !== 'account_mfa' ? (
                    <Button
                      className="soha-onboarding-manual"
                      disabled={mutation.isPending}
                      onClick={() => mutation.mutate({ markStepCompleted: step.key })}
                    >
                      {localeText(localeCode, '标记已体验', 'Mark as explored')}
                    </Button>
                  ) : null}
                </div>
              </div>
            </div>
          )
        })}
      </div>
      {mutation.feedback}
    </Card>
  )
}

export type { PortalOnboardingChecklist }
