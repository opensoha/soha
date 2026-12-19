import { ContactShadows, OrbitControls } from '@react-three/drei'
import { Canvas, useFrame } from '@react-three/fiber'
import { useMutation } from '@tanstack/react-query'
import { Button, Input, Segmented, Space, Tabs, Tag, Typography } from 'antd'
import { useRef, useState } from 'react'
import { ACESFilmicToneMapping } from 'three'
import type { Group } from 'three'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { localeText, useI18n } from '@/i18n'
import { ApiError } from '@/services/api-client'
import { spaceMapApi } from './api'
import { SpaceCharacter3D } from './avatar-3d'
import {
  AVATAR_HAIR_COLORS,
  AVATAR_OUTFIT_COLORS,
  AVATAR_PANTS_COLORS,
  AVATAR_SKIN_COLORS,
  randomAvatarSpec,
  resolveUserAvatar,
  useSpaceAvatarStore,
} from './avatar-spec'
import type {
  AvatarAccessory,
  AvatarExpression,
  AvatarHairStyle,
  AvatarStyle,
  SpaceAvatarSpec,
} from './avatar-spec'
import { SpaceStudioRig, WebGLCanvasBoundary } from './r3f-studio'
import { useSpaceTheme } from './r3f-theme'

const { Text } = Typography

function TurntableCharacter({
  spec,
  walking,
  turntable,
}: {
  spec: SpaceAvatarSpec
  walking: boolean
  turntable: boolean
}) {
  const ref = useRef<Group>(null)
  useFrame((_, delta) => {
    if (ref.current && turntable) {
      ref.current.rotation.y += delta * 0.55
    }
  })
  return (
    <group ref={ref} position={[0, -0.72, 0]}>
      <SpaceCharacter3D spec={spec} scale={1.38} moving={walking} motion active />
    </group>
  )
}

export function AvatarCustomizerModal({
  open,
  userId,
  displayName,
  canUseAI = false,
  onClose,
}: {
  open: boolean
  userId: string
  displayName?: string
  canUseAI?: boolean
  onClose: () => void
}) {
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => localeText(localeCode, zh, en)
  const theme = useSpaceTheme()
  const customAvatars = useSpaceAvatarStore((s) => s.avatars)
  const setAvatar = useSpaceAvatarStore((s) => s.setAvatar)

  const [draft, setDraft] = useState<SpaceAvatarSpec>(() =>
    resolveUserAvatar(userId, customAvatars),
  )
  const [walkingPreview, setWalkingPreview] = useState(false)
  const [aiPrompt, setAiPrompt] = useState('')
  const [aiPreferredStyle, setAiPreferredStyle] = useState<'auto' | AvatarStyle>('auto')
  const [aiModelUsed, setAiModelUsed] = useState<string>()

  const generateMutation = useMutation({
    mutationFn: () =>
      spaceMapApi.generateAvatar({
        prompt: aiPrompt.trim(),
        preferredStyle: aiPreferredStyle,
      }),
    onSuccess: (res) => {
      setDraft({
        style: res.avatar.style,
        hairStyle: res.avatar.hairStyle,
        hairColor: res.avatar.hairColor,
        skinColor: res.avatar.skinColor,
        outfitColor: res.avatar.outfitColor,
        pantsColor: res.avatar.pantsColor,
        accentColor: res.avatar.accentColor,
        accessory: res.avatar.accessory,
        expression: res.avatar.expression,
        statusText: res.avatar.statusText,
      })
      setAiModelUsed(res.model)
    },
  })

  const isAIUnavailable =
    generateMutation.isError &&
    generateMutation.error instanceof ApiError &&
    generateMutation.error.status === 503

  const hairOptions: Array<{ value: AvatarHairStyle; label: string }> = [
    { value: 'short', label: text('利落短发', 'Short') },
    { value: 'long', label: text('长直发', 'Long') },
    { value: 'ponytail', label: text('高马尾', 'Ponytail') },
    { value: 'twintails', label: text('双马尾', 'Twintails') },
    { value: 'curly', label: text('蓬松卷', 'Curly') },
    { value: 'cyber', label: text('赛博刘海', 'Cyber') },
  ]

  const accessoryOptions: Array<{ value: AvatarAccessory; label: string }> = [
    { value: 'none', label: text('无', 'None') },
    { value: 'glasses', label: text('黑框眼镜', 'Glasses') },
    { value: 'headphones', label: text('头戴耳机', 'Headphones') },
    { value: 'cap', label: text('棒球帽', 'Cap') },
    { value: 'cat_ears', label: text('猫耳发箍', 'Cat Ears') },
    { value: 'halo', label: text('悬浮光环', 'Halo') },
  ]

  const expressionOptions: Array<{ value: AvatarExpression; label: string }> = [
    { value: 'happy', label: text('元气微笑', 'Happy') },
    { value: 'focused', label: text('专注认真', 'Focused') },
    { value: 'wink', label: text('俏皮眨眼', 'Wink') },
    { value: 'cool', label: text('酷炫墨镜', 'Cool') },
    { value: 'sleepy', label: text('摸鱼微醺', 'Sleepy') },
  ]

  const inspirationPrompts = [
    text(
      '银发猫耳赛博动漫少女，穿靛蓝卫衣戴头戴耳机，表情俏皮',
      'Silver-hair anime girl with cat ears, indigo hoodie, headphones',
    ),
    text(
      '戴黑框眼镜的像素极客，棕色卷发穿青绿色卫衣，专注写代码',
      'Pixel geek with glasses, brown curly hair, teal hoodie',
    ),
    text(
      '蓝色赛博短发加悬浮光环，深灰机能外套，酷炫墨镜',
      'Cyber blue hair with floating halo, dark jacket, cool shades',
    ),
  ]

  const patch = (partial: Partial<SpaceAvatarSpec>) => setDraft((prev) => ({ ...prev, ...partial }))

  const inspectorTitle = `${text('定制 3D 虚拟形象', 'Customize 3D Character')}${displayName ? ` · ${displayName}` : ''}`

  return (
    <SplitInspector
      ariaLabel={inspectorTitle}
      dataTestId="avatar-customizer-inspector"
      defaultWide
      destroyOnHidden
      open={open}
      title={inspectorTitle}
      width={440}
      onClose={onClose}
      footer={
        <div className="soha-avatar-modal__footer">
          <Space>
            <Button
              icon={<AnimatedIcon name="rotate-cw" />}
              onClick={() => setDraft(randomAvatarSpec(draft.style))}
            >
              {text('随机灵感', 'Randomize')}
            </Button>
            <Button
              onClick={() =>
                patch({
                  outfitColor: theme.primary,
                  accentColor: theme.accentSecondary,
                })
              }
            >
              {text('跟随当前系统主题色', 'Match System Theme')}
            </Button>
          </Space>
          <Space>
            <Button onClick={onClose}>{text('取消', 'Cancel')}</Button>
            <Button
              type="primary"
              onClick={() => {
                setAvatar(userId, draft)
                onClose()
              }}
            >
              {text('应用到空间工作台', 'Apply Character')}
            </Button>
          </Space>
        </div>
      }
    >
      <div className="soha-avatar-modal__body">
        <div className="soha-avatar-modal__stage">
          <WebGLCanvasBoundary
            fallback={
              <div className="soha-avatar-modal__fallback">
                {text('3D 预览不可用', '3D preview unavailable')}
              </div>
            }
          >
            <Canvas
              shadows
              dpr={[1, 2]}
              style={{ width: '100%', height: '100%' }}
              camera={{ position: [0, 0.32, 3.6], fov: 36 }}
              gl={{
                antialias: true,
                alpha: true,
                toneMapping: ACESFilmicToneMapping,
                toneMappingExposure: 1.08,
              }}
            >
              <SpaceStudioRig theme={theme} center={[0, 0, 0]} radius={4} />
              <ContactShadows
                position={[0, -0.73, 0]}
                opacity={0.35}
                width={3}
                height={3}
                blur={2}
                far={2.5}
              />
              <mesh position={[0, -0.77, 0]} receiveShadow>
                <cylinderGeometry args={[0.92, 1.0, 0.08, 40]} />
                <meshStandardMaterial
                  color={theme.isDark ? '#1e293b' : '#e2e8f0'}
                  roughness={0.45}
                  metalness={0.3}
                />
              </mesh>
              <TurntableCharacter
                spec={draft}
                walking={walkingPreview}
                turntable={!walkingPreview}
              />
              <OrbitControls
                enablePan={false}
                enableZoom={false}
                minPolarAngle={0.7}
                maxPolarAngle={1.65}
              />
            </Canvas>
          </WebGLCanvasBoundary>
          <div className="soha-avatar-modal__stage-bar">
            <Tag color="blue">
              {draft.style === 'pixel'
                ? text('像素方块风', 'Pixel Voxel')
                : text('动漫 Q 版', 'Chibi Anime')}
            </Tag>
            <Button
              size="small"
              type={walkingPreview ? 'primary' : 'default'}
              onClick={() => setWalkingPreview((v) => !v)}
            >
              {walkingPreview ? text('暂停行走', 'Pause Walk') : text('预览行走', 'Walk Preview')}
            </Button>
          </div>
        </div>

        <div className="soha-avatar-modal__controls">
          <Tabs
            size="small"
            items={[
              {
                key: 'manual',
                label: (
                  <Space size={6}>
                    <AnimatedIcon name="palette" />
                    <span>{text('手工定制', 'Customize')}</span>
                  </Space>
                ),
                children: (
                  <div className="soha-avatar-form">
                    <div className="soha-avatar-field">
                      <span>{text('形态风格', 'Style')}</span>
                      <Segmented<AvatarStyle>
                        block
                        value={draft.style}
                        options={[
                          { value: 'anime', label: text('动漫 Q 版 (Anime)', 'Chibi Anime') },
                          { value: 'pixel', label: text('像素方块 (Pixel)', 'Pixel Voxel') },
                        ]}
                        onChange={(style) => patch({ style })}
                      />
                    </div>

                    <div className="soha-avatar-field">
                      <span>{text('发型', 'Hair')}</span>
                      <div className="soha-avatar-chip-grid">
                        {hairOptions.map((opt) => (
                          <button
                            key={opt.value}
                            type="button"
                            className={`soha-avatar-chip${draft.hairStyle === opt.value ? ' is-active' : ''}`}
                            onClick={() => patch({ hairStyle: opt.value })}
                          >
                            {opt.label}
                          </button>
                        ))}
                      </div>
                    </div>

                    <div className="soha-avatar-field">
                      <span>{text('配饰', 'Accessory')}</span>
                      <div className="soha-avatar-chip-grid">
                        {accessoryOptions.map((opt) => (
                          <button
                            key={opt.value}
                            type="button"
                            className={`soha-avatar-chip${draft.accessory === opt.value ? ' is-active' : ''}`}
                            onClick={() => patch({ accessory: opt.value })}
                          >
                            {opt.label}
                          </button>
                        ))}
                      </div>
                    </div>

                    <div className="soha-avatar-field">
                      <span>{text('表情', 'Expression')}</span>
                      <div className="soha-avatar-chip-grid">
                        {expressionOptions.map((opt) => (
                          <button
                            key={opt.value}
                            type="button"
                            className={`soha-avatar-chip${draft.expression === opt.value ? ' is-active' : ''}`}
                            onClick={() => patch({ expression: opt.value })}
                          >
                            {opt.label}
                          </button>
                        ))}
                      </div>
                    </div>

                    <div className="soha-avatar-swatches-row">
                      <div className="soha-avatar-field">
                        <span>{text('发色', 'Hair Color')}</span>
                        <div className="soha-avatar-swatches">
                          {AVATAR_HAIR_COLORS.map((c) => (
                            <button
                              key={c}
                              type="button"
                              aria-label={c}
                              className={`soha-avatar-swatch${draft.hairColor === c ? ' is-active' : ''}`}
                              style={{ background: c }}
                              onClick={() => patch({ hairColor: c })}
                            />
                          ))}
                        </div>
                      </div>

                      <div className="soha-avatar-field">
                        <span>{text('服装主色', 'Outfit')}</span>
                        <div className="soha-avatar-swatches">
                          {AVATAR_OUTFIT_COLORS.map((c) => (
                            <button
                              key={c}
                              type="button"
                              aria-label={c}
                              className={`soha-avatar-swatch${draft.outfitColor === c ? ' is-active' : ''}`}
                              style={{ background: c }}
                              onClick={() => patch({ outfitColor: c })}
                            />
                          ))}
                        </div>
                      </div>
                    </div>

                    <div className="soha-avatar-swatches-row">
                      <div className="soha-avatar-field">
                        <span>{text('肤色', 'Skin')}</span>
                        <div className="soha-avatar-swatches">
                          {AVATAR_SKIN_COLORS.map((c) => (
                            <button
                              key={c}
                              type="button"
                              aria-label={c}
                              className={`soha-avatar-swatch${draft.skinColor === c ? ' is-active' : ''}`}
                              style={{ background: c }}
                              onClick={() => patch({ skinColor: c })}
                            />
                          ))}
                        </div>
                      </div>

                      <div className="soha-avatar-field">
                        <span>{text('下装配色', 'Pants')}</span>
                        <div className="soha-avatar-swatches">
                          {AVATAR_PANTS_COLORS.map((c) => (
                            <button
                              key={c}
                              type="button"
                              aria-label={c}
                              className={`soha-avatar-swatch${draft.pantsColor === c ? ' is-active' : ''}`}
                              style={{ background: c }}
                              onClick={() => patch({ pantsColor: c })}
                            />
                          ))}
                        </div>
                      </div>
                    </div>

                    <div className="soha-avatar-field">
                      <span>{text('头顶状态气泡（可选）', 'Status bubble (optional)')}</span>
                      <Input
                        maxLength={24}
                        value={draft.statusText ?? ''}
                        placeholder={text(
                          '例如：写代码中 / 喝咖啡 / 欢迎来聊',
                          'e.g. Coding / Coffee break',
                        )}
                        onChange={(e) => patch({ statusText: e.target.value })}
                      />
                    </div>
                  </div>
                ),
              },
              ...(canUseAI
                ? [
                    {
                      key: 'ai',
                      label: (
                        <Space size={6}>
                          <AnimatedIcon name="bot" />
                          <span>{text('AI 生成形象', 'AI Generate')}</span>
                        </Space>
                      ),
                      children: (
                        <div className="soha-avatar-form">
                          <ContextFeedback
                            type="info"
                            showIcon
                            title={text(
                              '由 AI 工作台配置的模型驱动',
                              'Powered by AI Workbench Model',
                            )}
                            description={text(
                              '用自然语言描述你想要的像素或动漫人物形象（发型、配色、配饰、性格气质），AI 将自动生成 3D 角色并在左侧实时预览。',
                              'Describe your desired pixel or anime character and the configured AI Workbench model will synthesize a live 3D avatar.',
                            )}
                          />

                          <div className="soha-avatar-field">
                            <span>{text('偏好风格', 'Preferred style')}</span>
                            <Segmented<'auto' | AvatarStyle>
                              block
                              value={aiPreferredStyle}
                              options={[
                                { value: 'auto', label: text('AI 自动决定', 'Auto') },
                                { value: 'anime', label: text('动漫 Q 版', 'Anime') },
                                { value: 'pixel', label: text('像素方块', 'Pixel') },
                              ]}
                              onChange={setAiPreferredStyle}
                            />
                          </div>

                          <div className="soha-avatar-field">
                            <span>{text('描述你的专属形态', 'Describe your character')}</span>
                            <Input.TextArea
                              rows={3}
                              maxLength={400}
                              value={aiPrompt}
                              placeholder={text(
                                '例如：银色双马尾动漫风，戴粉色猫耳和头戴耳机，穿紫色卫衣，表情俏皮眨眼，状态“灵感爆发”',
                                'e.g. Silver twintails anime style, cat ears and headphones, purple hoodie, winking expression',
                              )}
                              onChange={(e) => setAiPrompt(e.target.value)}
                            />
                          </div>

                          <div className="soha-avatar-field">
                            <span>{text('一键灵感提示词', 'Quick prompts')}</span>
                            <div className="soha-avatar-prompts">
                              {inspirationPrompts.map((p) => (
                                <button
                                  key={p}
                                  type="button"
                                  className="soha-avatar-prompt-pill"
                                  onClick={() => setAiPrompt(p)}
                                >
                                  {p}
                                </button>
                              ))}
                            </div>
                          </div>

                          <Button
                            type="primary"
                            icon={<AnimatedIcon name="bot" />}
                            disabled={!aiPrompt.trim()}
                            loading={generateMutation.isPending}
                            onClick={() => generateMutation.mutate()}
                          >
                            {text('AI 生成我的 3D 形象', 'Generate My 3D Avatar')}
                          </Button>

                          {aiModelUsed && (
                            <Text type="secondary" style={{ fontSize: 12 }}>
                              {text(
                                `已由模型 ${aiModelUsed} 生成，左侧可直接旋转预览或切回手工微调。`,
                                `Generated by ${aiModelUsed}. Rotate preview on the left or fine-tune manually.`,
                              )}
                            </Text>
                          )}

                          {generateMutation.isError && (
                            <ContextFeedback
                              type={isAIUnavailable ? 'warning' : 'error'}
                              showIcon
                              title={
                                isAIUnavailable
                                  ? text('AI 工作台模型暂未配置', 'AI Workbench model unavailable')
                                  : text('AI 形象生成失败', 'AI generation failed')
                              }
                              description={generateMutation.error.message}
                            />
                          )}
                        </div>
                      ),
                    },
                  ]
                : []),
            ]}
          />
        </div>
      </div>
    </SplitInspector>
  )
}
