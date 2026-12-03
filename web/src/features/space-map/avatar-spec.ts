import { create } from 'zustand'
import { persist } from 'zustand/middleware'

export type AvatarStyle = 'pixel' | 'anime'
export type AvatarHairStyle = 'short' | 'long' | 'twintails' | 'ponytail' | 'curly' | 'cyber'
export type AvatarAccessory = 'none' | 'glasses' | 'headphones' | 'cap' | 'cat_ears' | 'halo'
export type AvatarExpression = 'happy' | 'focused' | 'wink' | 'cool' | 'sleepy'

export interface SpaceAvatarSpec {
  style: AvatarStyle
  hairStyle: AvatarHairStyle
  hairColor: string
  skinColor: string
  outfitColor: string
  pantsColor: string
  accentColor: string
  accessory: AvatarAccessory
  expression: AvatarExpression
  statusText?: string
}

export const AVATAR_HAIR_COLORS = [
  '#232838',
  '#4a3222',
  '#c48746',
  '#e2e8f0',
  '#7c3aed',
  '#e11d48',
  '#0284c7',
  '#10b981',
] as const

export const AVATAR_OUTFIT_COLORS = [
  '#364fc7',
  '#6366f1',
  '#0ea5e9',
  '#0f766e',
  '#ec4899',
  '#f59e0b',
  '#334155',
  '#e11d48',
] as const

export const AVATAR_SKIN_COLORS = ['#ffe4cf', '#f7cfa8', '#e5b285', '#c88c5c'] as const

export const AVATAR_PANTS_COLORS = ['#1e293b', '#334155', '#1e3a5f', '#3f3f46', '#4c1d95'] as const

const CURATED_PRESETS: SpaceAvatarSpec[] = [
  {
    style: 'anime',
    hairStyle: 'ponytail',
    hairColor: '#232838',
    skinColor: '#ffe4cf',
    outfitColor: '#4f46e5',
    pantsColor: '#1e293b',
    accentColor: '#38bdf8',
    accessory: 'headphones',
    expression: 'happy',
    statusText: '写代码中',
  },
  {
    style: 'pixel',
    hairStyle: 'short',
    hairColor: '#4a3222',
    skinColor: '#f7cfa8',
    outfitColor: '#0f766e',
    pantsColor: '#334155',
    accentColor: '#2dd4bf',
    accessory: 'glasses',
    expression: 'focused',
    statusText: '看监控中',
  },
  {
    style: 'anime',
    hairStyle: 'twintails',
    hairColor: '#e2e8f0',
    skinColor: '#ffe4cf',
    outfitColor: '#7c3aed',
    pantsColor: '#1e293b',
    accentColor: '#f472b6',
    accessory: 'cat_ears',
    expression: 'wink',
    statusText: '灵感爆发',
  },
  {
    style: 'pixel',
    hairStyle: 'curly',
    hairColor: '#c48746',
    skinColor: '#ffe4cf',
    outfitColor: '#f59e0b',
    pantsColor: '#1e3a5f',
    accentColor: '#38bdf8',
    accessory: 'cap',
    expression: 'happy',
    statusText: '喝咖啡中',
  },
  {
    style: 'anime',
    hairStyle: 'cyber',
    hairColor: '#0284c7',
    skinColor: '#ffe4cf',
    outfitColor: '#1e293b',
    pantsColor: '#0f172a',
    accentColor: '#38bdf8',
    accessory: 'halo',
    expression: 'cool',
    statusText: 'AI 编排中',
  },
  {
    style: 'pixel',
    hairStyle: 'long',
    hairColor: '#e11d48',
    skinColor: '#ffe4cf',
    outfitColor: '#ec4899',
    pantsColor: '#334155',
    accentColor: '#fbbf24',
    accessory: 'headphones',
    expression: 'happy',
    statusText: '调试中',
  },
  {
    style: 'anime',
    hairStyle: 'short',
    hairColor: '#232838',
    skinColor: '#f7cfa8',
    outfitColor: '#0ea5e9',
    pantsColor: '#1e293b',
    accentColor: '#a78bfa',
    accessory: 'glasses',
    expression: 'focused',
    statusText: '发版中',
  },
  {
    style: 'pixel',
    hairStyle: 'ponytail',
    hairColor: '#7c3aed',
    skinColor: '#ffe4cf',
    outfitColor: '#364fc7',
    pantsColor: '#1e293b',
    accentColor: '#34d399',
    accessory: 'cat_ears',
    expression: 'wink',
    statusText: '欢迎来聊',
  },
]

function hashString(input: string): number {
  let hash = 2166136261
  for (let i = 0; i < input.length; i++) {
    hash ^= input.charCodeAt(i)
    hash = Math.imul(hash, 16777619)
  }
  return Math.abs(hash)
}

export function defaultAvatarForUser(userId: string): SpaceAvatarSpec {
  const idx = hashString(userId || 'default') % CURATED_PRESETS.length
  return { ...CURATED_PRESETS[idx] }
}

export function randomAvatarSpec(preferredStyle?: AvatarStyle): SpaceAvatarSpec {
  const pick = <T,>(list: readonly T[]): T => list[Math.floor(Math.random() * list.length)]
  const styles: AvatarStyle[] = ['pixel', 'anime']
  const hairs: AvatarHairStyle[] = ['short', 'long', 'twintails', 'ponytail', 'curly', 'cyber']
  const accessories: AvatarAccessory[] = ['none', 'glasses', 'headphones', 'cap', 'cat_ears', 'halo']
  const expressions: AvatarExpression[] = ['happy', 'focused', 'wink', 'cool', 'sleepy']
  const statuses = ['写代码中', '喝咖啡中', '灵感爆发', '专注模式', '欢迎来聊', '探索中']
  return {
    style: preferredStyle ?? pick(styles),
    hairStyle: pick(hairs),
    hairColor: pick(AVATAR_HAIR_COLORS),
    skinColor: pick(AVATAR_SKIN_COLORS),
    outfitColor: pick(AVATAR_OUTFIT_COLORS),
    pantsColor: pick(AVATAR_PANTS_COLORS),
    accentColor: pick(AVATAR_OUTFIT_COLORS),
    accessory: pick(accessories),
    expression: pick(expressions),
    statusText: pick(statuses),
  }
}

interface AvatarStoreState {
  avatars: Record<string, SpaceAvatarSpec>
  setAvatar: (userId: string, spec: SpaceAvatarSpec) => void
  resetAvatar: (userId: string) => void
}

export const useSpaceAvatarStore = create<AvatarStoreState>()(
  persist(
    (set) => ({
      avatars: {},
      setAvatar: (userId, spec) =>
        set((state) => ({
          avatars: { ...state.avatars, [userId]: spec },
        })),
      resetAvatar: (userId) =>
        set((state) => {
          const next = { ...state.avatars }
          delete next[userId]
          return { avatars: next }
        }),
    }),
    {
      name: 'soha-space-avatars-v1',
    },
  ),
)

export function resolveUserAvatar(
  userId: string | undefined,
  customMap: Record<string, SpaceAvatarSpec>,
): SpaceAvatarSpec {
  if (!userId) return CURATED_PRESETS[0]
  return customMap[userId] ?? defaultAvatarForUser(userId)
}
