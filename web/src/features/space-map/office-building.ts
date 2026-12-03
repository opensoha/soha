import type { ObstacleAABB } from './office-navigation'
import type { ScenePlacement } from './scene-models'

export type OfficeZoneKind =
  | 'elevator'
  | 'reception'
  | 'meeting'
  | 'boss'
  | 'leader'
  | 'department_open'
  | 'department_room'
  | 'server_room'
  | 'warehouse'
  | 'lounge'
  | 'wc_male'
  | 'wc_female'

export interface OfficeZoneBlueprint {
  id: string
  label: string
  sublabel?: string
  kind: OfficeZoneKind
  x: number
  z: number
  w: number
  d: number
  color: string
  darkColor: string
}

export interface OfficeWallSegment {
  x1: number
  z1: number
  x2: number
  z2: number
  height: number
  glass?: boolean
  thickness?: number
}

export interface OfficeFurnitureItem {
  id: string
  kind:
    | 'elevator_core'
    | 'reception_desk'
    | 'conference_table'
    | 'boss_desk'
    | 'sofa_set'
    | 'server_rack'
    | 'warehouse_shelf'
    | 'cafe_bar'
    | 'bistro_table'
    | 'wc_block_male'
    | 'wc_block_female'
    | 'plant'
  x: number
  z: number
  w: number
  d: number
  rotY?: number
  collidable?: boolean
}

export interface OfficeFloorBlueprint {
  floorKey: '1f' | '2f' | '3f' | '12f'
  floorNumber: 1 | 2 | 3 | 12
  title: string
  subtitle: string
  width: number
  depth: number
  /** Optional sculpted polygonal curtain-wall floorplate perimeter [x, z][] */
  perimeter?: Array<[number, number]>
  zones: OfficeZoneBlueprint[]
  walls: OfficeWallSegment[]
  pillars: Array<{ x: number; z: number; circular?: boolean }>
  furniture: OfficeFurnitureItem[]
}

export interface HQFloorDataset {
  id: string
  name: string
  floorKey: '1f' | '2f' | '3f' | '12f'
  floorNumber: 1 | 2 | 3 | 12
  kind: 'office'
  version: number
  width: number
  depth: number
  placements: ScenePlacement[]
  people: Array<{
    userId: string
    displayName: string
    activity: 'active' | 'inactive' | 'unknown'
  }>
}

export const HQ_WIDTH = 36
export const HQ_DEPTH = 24
export const HQ12_WIDTH = 56
export const HQ12_DEPTH = 42

const SHARED_PILLARS: Array<{ x: number; z: number }> = [
  { x: 8.3, z: 7.4 },
  { x: 14.3, z: 7.4 },
  { x: 21.7, z: 7.4 },
  { x: 27.7, z: 7.4 },
  { x: 8.3, z: 16.6 },
  { x: 14.3, z: 16.6 },
  { x: 21.7, z: 16.6 },
  { x: 27.7, z: 16.6 },
]

/** Build an enclosed room perimeter with a clean door gap along one wall */
function roomWalls(
  x: number,
  z: number,
  w: number,
  d: number,
  doorSide: 'north' | 'south' | 'east' | 'west',
  doorOffset = 0.5,
  doorWidth = 1.4,
  options: { glassFront?: boolean; allGlass?: boolean; height?: number } = {},
): OfficeWallSegment[] {
  const h = options.height ?? 2.35
  const segs: OfficeWallSegment[] = []

  const addEdge = (
    side: 'north' | 'south' | 'east' | 'west',
    x1: number,
    z1: number,
    x2: number,
    z2: number,
  ) => {
    const isGlass = Boolean(options.allGlass || (options.glassFront && side === doorSide))
    if (side !== doorSide) {
      segs.push({ x1, z1, x2, z2, height: h, glass: isGlass })
      return
    }
    const len = Math.hypot(x2 - x1, z2 - z1)
    const center = len * doorOffset
    const d0 = Math.max(0.2, center - doorWidth / 2)
    const d1 = Math.min(len - 0.2, center + doorWidth / 2)
    const ux = (x2 - x1) / len
    const uz = (z2 - z1) / len
    if (d0 > 0.25) {
      segs.push({ x1, z1, x2: x1 + ux * d0, z2: z1 + uz * d0, height: h, glass: isGlass })
    }
    if (len - d1 > 0.25) {
      segs.push({ x1: x1 + ux * d1, z1: z1 + uz * d1, x2, z2, height: h, glass: isGlass })
    }
  }

  addEdge('north', x, z, x + w, z)
  addEdge('south', x, z + d, x + w, z + d)
  addEdge('west', x, z, x, z + d)
  addEdge('east', x + w, z, x + w, z + d)
  return segs
}

function sharedCoreWallsAndFurniture(prefix: string): {
  zones: OfficeZoneBlueprint[]
  walls: OfficeWallSegment[]
  furniture: OfficeFurnitureItem[]
} {
  const zones: OfficeZoneBlueprint[] = [
    {
      id: `${prefix}-elevator`,
      label: '中央电梯厅',
      sublabel: '4部客梯 · 核心筒',
      kind: 'elevator',
      x: 15.6,
      z: 9.6,
      w: 4.8,
      d: 4.8,
      color: '#e2e8f0',
      darkColor: '#1e293b',
    },
    {
      id: `${prefix}-wc-m`,
      label: '男卫生间 ♂',
      sublabel: 'MALE WC',
      kind: 'wc_male',
      x: 14.8,
      z: 0.6,
      w: 3.1,
      d: 4.4,
      color: '#dbeafe',
      darkColor: '#172554',
    },
    {
      id: `${prefix}-wc-f`,
      label: '女卫生间 ♀',
      sublabel: 'FEMALE WC',
      kind: 'wc_female',
      x: 18.1,
      z: 0.6,
      w: 3.1,
      d: 4.4,
      color: '#fce7f3',
      darkColor: '#4a1230',
    },
  ]

  const walls: OfficeWallSegment[] = [
    // Male & Female WC walls (doors on south wall facing corridor)
    ...roomWalls(14.8, 0.6, 3.1, 4.4, 'south', 0.5, 1.1, { height: 2.35 }),
    ...roomWalls(18.1, 0.6, 3.1, 4.4, 'south', 0.5, 1.1, { height: 2.35 }),
  ]

  const furniture: OfficeFurnitureItem[] = [
    {
      id: `${prefix}-elevator-core`,
      kind: 'elevator_core',
      x: 18.0,
      z: 12.0,
      w: 4.4,
      d: 4.2,
      collidable: true,
    },
    {
      id: `${prefix}-wc-male-fix`,
      kind: 'wc_block_male',
      x: 16.35,
      z: 2.1,
      w: 2.6,
      d: 2.2,
      collidable: true,
    },
    {
      id: `${prefix}-wc-female-fix`,
      kind: 'wc_block_female',
      x: 19.65,
      z: 2.1,
      w: 2.6,
      d: 2.2,
      collidable: true,
    },
  ]

  return { zones, walls, furniture }
}

function buildFloor1Blueprint(): OfficeFloorBlueprint {
  const core = sharedCoreWallsAndFurniture('1f')
  return {
    floorKey: '1f',
    floorNumber: 1,
    title: '1F · 大堂前台与基础运营层',
    subtitle: '前台 · IDC机房 · 仓库 · 会议室 · 财务法务室 · 休闲咖啡区',
    width: HQ_WIDTH,
    depth: HQ_DEPTH,
    pillars: SHARED_PILLARS,
    zones: [
      ...core.zones,
      {
        id: '1f-idc',
        label: '核心机房 (IDC)',
        sublabel: '6×42U · 恒温冷通道',
        kind: 'server_room',
        x: 0.6,
        z: 0.6,
        w: 7.4,
        d: 5.8,
        color: '#cffafe',
        darkColor: '#0c2d3e',
      },
      {
        id: '1f-meet-a',
        label: '会议室 1A · 青云厅',
        sublabel: '8人视频会议',
        kind: 'meeting',
        x: 8.4,
        z: 0.6,
        w: 5.8,
        d: 5.2,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '1f-meet-b',
        label: '会议室 1B · 星河厅',
        sublabel: '8人讨论室',
        kind: 'meeting',
        x: 21.8,
        z: 0.6,
        w: 5.8,
        d: 5.2,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '1f-warehouse',
        label: '物资仓库',
        sublabel: '设备与行政库房',
        kind: 'warehouse',
        x: 28.0,
        z: 0.6,
        w: 7.4,
        d: 5.8,
        color: '#fef3c7',
        darkColor: '#3b2b10',
      },
      {
        id: '1f-dept-finance',
        label: '财务与法务室',
        sublabel: '封闭房间 · 12人',
        kind: 'department_room',
        x: 0.6,
        z: 8.2,
        w: 7.2,
        d: 7.8,
        color: '#e0e7ff',
        darkColor: '#1c2444',
      },
      {
        id: '1f-dept-ops',
        label: '行政与运营部',
        sublabel: '开放办公区 · 16人',
        kind: 'department_open',
        x: 8.6,
        z: 8.2,
        w: 6.2,
        d: 7.8,
        color: '#dbeafe',
        darkColor: '#13243f',
      },
      {
        id: '1f-dept-cs',
        label: '客户成功与交付部',
        sublabel: '开放办公区 · 32人',
        kind: 'department_open',
        x: 21.6,
        z: 8.2,
        w: 13.8,
        d: 7.8,
        color: '#dcfce7',
        darkColor: '#102c24',
      },
      {
        id: '1f-leader-1',
        label: '运营总监室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 0.6,
        z: 17.6,
        w: 4.5,
        d: 5.8,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '1f-leader-2',
        label: '客服总监室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 5.4,
        z: 17.6,
        w: 4.5,
        d: 5.8,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '1f-reception',
        label: '企业前台大堂',
        sublabel: '访客接待与形象墙',
        kind: 'reception',
        x: 11.4,
        z: 17.6,
        w: 11.4,
        d: 5.8,
        color: '#f1f5f9',
        darkColor: '#1b2434',
      },
      {
        id: '1f-lounge',
        label: '休闲咖啡区',
        sublabel: 'Coffee & Lounge',
        kind: 'lounge',
        x: 23.6,
        z: 17.6,
        w: 11.8,
        d: 5.8,
        color: '#ffedd5',
        darkColor: '#362115',
      },
    ],
    walls: [
      ...core.walls,
      ...roomWalls(0.6, 0.6, 7.4, 5.8, 'south', 0.82, 1.5, { glassFront: true }),
      ...roomWalls(8.4, 0.6, 5.8, 5.2, 'south', 0.5, 1.35, { allGlass: true }),
      ...roomWalls(21.8, 0.6, 5.8, 5.2, 'south', 0.5, 1.35, { allGlass: true }),
      ...roomWalls(28.0, 0.6, 7.4, 5.8, 'south', 0.2, 1.6),
      // Enclosed department room (Finance & Legal)
      ...roomWalls(0.6, 8.2, 7.2, 7.8, 'east', 0.5, 1.6, { glassFront: true }),
      // 2 Leader offices
      ...roomWalls(0.6, 17.6, 4.5, 5.8, 'north', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(5.4, 17.6, 4.5, 5.8, 'north', 0.5, 1.25, { glassFront: true }),
    ],
    furniture: [
      ...core.furniture,
      // Server room racks (2 rows × 3 racks)
      { id: '1f-rack-1', kind: 'server_rack', x: 2.0, z: 2.1, w: 0.9, d: 1.1, collidable: true },
      { id: '1f-rack-2', kind: 'server_rack', x: 3.4, z: 2.1, w: 0.9, d: 1.1, collidable: true },
      { id: '1f-rack-3', kind: 'server_rack', x: 4.8, z: 2.1, w: 0.9, d: 1.1, collidable: true },
      { id: '1f-rack-4', kind: 'server_rack', x: 2.0, z: 4.4, w: 0.9, d: 1.1, collidable: true },
      { id: '1f-rack-5', kind: 'server_rack', x: 3.4, z: 4.4, w: 0.9, d: 1.1, collidable: true },
      { id: '1f-rack-6', kind: 'server_rack', x: 4.8, z: 4.4, w: 0.9, d: 1.1, collidable: true },
      // Conference rooms
      { id: '1f-conf-a', kind: 'conference_table', x: 11.3, z: 3.1, w: 3.2, d: 1.4, collidable: true },
      { id: '1f-conf-b', kind: 'conference_table', x: 24.7, z: 3.1, w: 3.2, d: 1.4, collidable: true },
      // Warehouse shelves
      { id: '1f-sh-1', kind: 'warehouse_shelf', x: 30.2, z: 2.0, w: 2.6, d: 0.85, collidable: true },
      { id: '1f-sh-2', kind: 'warehouse_shelf', x: 33.4, z: 2.0, w: 2.6, d: 0.85, collidable: true },
      { id: '1f-sh-3', kind: 'warehouse_shelf', x: 31.8, z: 4.4, w: 4.4, d: 0.85, collidable: true },
      // Reception desk & visitor sofa
      { id: '1f-rec-desk', kind: 'reception_desk', x: 17.1, z: 20.6, w: 4.2, d: 1.1, collidable: true },
      { id: '1f-rec-sofa', kind: 'sofa_set', x: 13.0, z: 20.5, w: 2.2, d: 1.8, collidable: true },
      // Lounge café
      { id: '1f-cafe-bar', kind: 'cafe_bar', x: 32.8, z: 20.8, w: 3.6, d: 1.0, collidable: true },
      { id: '1f-bistro-1', kind: 'bistro_table', x: 25.8, z: 20.4, w: 1.2, d: 1.2, collidable: true },
      { id: '1f-bistro-2', kind: 'bistro_table', x: 28.6, z: 20.4, w: 1.2, d: 1.2, collidable: true },
      { id: '1f-plant-1', kind: 'plant', x: 11.8, z: 18.2, w: 0.6, d: 0.6, collidable: false },
      { id: '1f-plant-2', kind: 'plant', x: 24.0, z: 18.2, w: 0.6, d: 0.6, collidable: false },
    ],
  }
}

function buildFloor2Blueprint(): OfficeFloorBlueprint {
  const core = sharedCoreWallsAndFurniture('2f')
  return {
    floorKey: '2f',
    floorNumber: 2,
    title: '2F · 核心研发与工程中心层',
    subtitle: '大型会议室 · 安全实验室 · 硬件测试室 · 3间研发Leader办 · 三大研发部',
    width: HQ_WIDTH,
    depth: HQ_DEPTH,
    pillars: SHARED_PILLARS,
    zones: [
      ...core.zones,
      {
        id: '2f-meet-big',
        label: '研发大会议室 · 穹顶厅',
        sublabel: '16人技术评审',
        kind: 'meeting',
        x: 0.6,
        z: 0.6,
        w: 9.2,
        d: 5.6,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '2f-meet-agile',
        label: '敏捷站会室',
        sublabel: 'Scrum Room',
        kind: 'meeting',
        x: 10.2,
        z: 0.6,
        w: 4.2,
        d: 5.2,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '2f-leader-1',
        label: '研发总监室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 21.8,
        z: 0.6,
        w: 4.3,
        d: 5.2,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '2f-leader-2',
        label: '首席架构师室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 26.4,
        z: 0.6,
        w: 4.3,
        d: 5.2,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '2f-leader-3',
        label: 'AI 负责人室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 31.0,
        z: 0.6,
        w: 4.4,
        d: 5.2,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '2f-sec-lab',
        label: '安全合规实验室',
        sublabel: '封闭房间 · 12人',
        kind: 'department_room',
        x: 0.6,
        z: 8.2,
        w: 7.2,
        d: 7.8,
        color: '#e0f2fe',
        darkColor: '#10283d',
      },
      {
        id: '2f-dept-infra',
        label: '基础架构部',
        sublabel: '开放办公区 · 16人',
        kind: 'department_open',
        x: 8.6,
        z: 8.2,
        w: 6.2,
        d: 7.8,
        color: '#dbeafe',
        darkColor: '#13243f',
      },
      {
        id: '2f-dept-platform',
        label: '平台研发部',
        sublabel: '开放办公区 · 24人',
        kind: 'department_open',
        x: 21.6,
        z: 8.2,
        w: 13.8,
        d: 7.8,
        color: '#d1fae5',
        darkColor: '#0e2d25',
      },
      {
        id: '2f-hw-lab',
        label: '硬件与测试室',
        sublabel: '封闭房间 · 9人',
        kind: 'department_room',
        x: 0.6,
        z: 17.6,
        w: 9.2,
        d: 5.8,
        color: '#e0e7ff',
        darkColor: '#1c2444',
      },
      {
        id: '2f-dept-ai',
        label: 'AI 算法工程部',
        sublabel: '开放办公区 · 8人',
        kind: 'department_open',
        x: 11.0,
        z: 17.6,
        w: 11.4,
        d: 5.8,
        color: '#fce7f3',
        darkColor: '#3b1530',
      },
      {
        id: '2f-pantry',
        label: '研发茶水休闲吧',
        sublabel: 'Pantry & Break',
        kind: 'lounge',
        x: 23.4,
        z: 17.6,
        w: 7.2,
        d: 5.8,
        color: '#ffedd5',
        darkColor: '#362115',
      },
      {
        id: '2f-storage',
        label: '研发备品库',
        sublabel: '测试样机仓库',
        kind: 'warehouse',
        x: 31.0,
        z: 17.6,
        w: 4.4,
        d: 5.8,
        color: '#fef3c7',
        darkColor: '#3b2b10',
      },
    ],
    walls: [
      ...core.walls,
      ...roomWalls(0.6, 0.6, 9.2, 5.6, 'south', 0.5, 1.8, { allGlass: true }),
      ...roomWalls(10.2, 0.6, 4.2, 5.2, 'south', 0.5, 1.25, { allGlass: true }),
      ...roomWalls(21.8, 0.6, 4.3, 5.2, 'south', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(26.4, 0.6, 4.3, 5.2, 'south', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(31.0, 0.6, 4.4, 5.2, 'south', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(0.6, 8.2, 7.2, 7.8, 'east', 0.5, 1.6, { glassFront: true }),
      ...roomWalls(0.6, 17.6, 9.2, 5.8, 'north', 0.5, 1.5, { glassFront: true }),
      ...roomWalls(31.0, 17.6, 4.4, 5.8, 'north', 0.5, 1.3),
    ],
    furniture: [
      ...core.furniture,
      { id: '2f-conf-big', kind: 'conference_table', x: 5.2, z: 3.3, w: 5.6, d: 1.6, collidable: true },
      { id: '2f-conf-sm', kind: 'bistro_table', x: 12.3, z: 3.1, w: 1.5, d: 1.5, collidable: true },
      { id: '2f-pantry-bar', kind: 'cafe_bar', x: 27.0, z: 21.6, w: 4.2, d: 0.9, collidable: true },
      { id: '2f-pantry-sofa', kind: 'sofa_set', x: 25.4, z: 19.3, w: 2.2, d: 1.4, collidable: true },
      { id: '2f-sh-1', kind: 'warehouse_shelf', x: 33.2, z: 19.6, w: 2.6, d: 0.8, collidable: true },
      { id: '2f-sh-2', kind: 'warehouse_shelf', x: 33.2, z: 21.6, w: 2.6, d: 0.8, collidable: true },
      { id: '2f-plant-1', kind: 'plant', x: 23.9, z: 18.2, w: 0.6, d: 0.6, collidable: false },
    ],
  }
}

function buildFloor3Blueprint(): OfficeFloorBlueprint {
  const core = sharedCoreWallsAndFurniture('3f')
  return {
    floorKey: '3f',
    floorNumber: 3,
    title: '3F · 老板办公区、高管与创新中心层',
    subtitle: '老板独立套间 · 董事会议室 · 3间高管办 · 战略数据室 · 空中休闲区',
    width: HQ_WIDTH,
    depth: HQ_DEPTH,
    pillars: SHARED_PILLARS,
    zones: [
      ...core.zones,
      {
        id: '3f-leader-1',
        label: 'CTO 办公室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 0.6,
        z: 0.6,
        w: 4.3,
        d: 5.2,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '3f-leader-2',
        label: '产品 VP 室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 5.2,
        z: 0.6,
        w: 4.3,
        d: 5.2,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '3f-leader-3',
        label: '增长 VP 室',
        sublabel: 'Leader 独立办',
        kind: 'leader',
        x: 9.8,
        z: 0.6,
        w: 4.4,
        d: 5.2,
        color: '#f3e8ff',
        darkColor: '#28183b',
      },
      {
        id: '3f-strategy-room',
        label: '战略与数据室',
        sublabel: '封闭房间 · 12人',
        kind: 'department_room',
        x: 21.8,
        z: 0.6,
        w: 7.4,
        d: 5.6,
        color: '#e0e7ff',
        darkColor: '#1c2444',
      },
      {
        id: '3f-sky-bar',
        label: '空中花房茶歇',
        sublabel: 'Sky Garden',
        kind: 'lounge',
        x: 29.6,
        z: 0.6,
        w: 5.8,
        d: 5.8,
        color: '#dcfce7',
        darkColor: '#102c24',
      },
      {
        id: '3f-dept-design',
        label: '产品与体验设计部',
        sublabel: '开放办公区 · 24人',
        kind: 'department_open',
        x: 0.8,
        z: 8.2,
        w: 14.0,
        d: 7.8,
        color: '#fce7f3',
        darkColor: '#3b1530',
      },
      {
        id: '3f-dept-growth',
        label: '商业化与市场增长部',
        sublabel: '开放办公区 · 26人',
        kind: 'department_open',
        x: 21.6,
        z: 8.2,
        w: 13.8,
        d: 7.4,
        color: '#dbeafe',
        darkColor: '#13243f',
      },
      {
        id: '3f-lounge-west',
        label: '高管休闲会客区',
        sublabel: 'Executive Lounge',
        kind: 'lounge',
        x: 0.6,
        z: 17.6,
        w: 11.4,
        d: 5.8,
        color: '#ffedd5',
        darkColor: '#362115',
      },
      {
        id: '3f-boardroom',
        label: '董事会议室',
        sublabel: '12人决策中心',
        kind: 'meeting',
        x: 12.6,
        z: 17.6,
        w: 10.6,
        d: 5.8,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '3f-boss-suite',
        label: '老板独立办公区 (CEO)',
        sublabel: '总裁套间 · 会客区',
        kind: 'boss',
        x: 23.8,
        z: 16.8,
        w: 11.6,
        d: 6.6,
        color: '#fef3c7',
        darkColor: '#3a2912',
      },
    ],
    walls: [
      ...core.walls,
      ...roomWalls(0.6, 0.6, 4.3, 5.2, 'south', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(5.2, 0.6, 4.3, 5.2, 'south', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(9.8, 0.6, 4.4, 5.2, 'south', 0.5, 1.25, { glassFront: true }),
      ...roomWalls(21.8, 0.6, 7.4, 5.6, 'south', 0.5, 1.5, { glassFront: true }),
      ...roomWalls(12.6, 17.6, 10.6, 5.8, 'north', 0.5, 1.8, { allGlass: true }),
      // Boss executive suite with wide double glass entry on north wall
      ...roomWalls(23.8, 16.8, 11.6, 6.6, 'north', 0.35, 1.9, { glassFront: true }),
    ],
    furniture: [
      ...core.furniture,
      { id: '3f-board-tbl', kind: 'conference_table', x: 17.9, z: 20.5, w: 6.0, d: 1.6, collidable: true },
      // CEO Executive Credenza/Bookcase + VIP Reception Sofa (CEO sits cleanly at CEO-001 executive desk)
      { id: '3f-boss-desk', kind: 'boss_desk', x: 34.4, z: 20.2, w: 0.75, d: 3.4, collidable: true },
      { id: '3f-boss-sofa', kind: 'sofa_set', x: 26.6, z: 20.5, w: 3.0, d: 2.0, collidable: true },
      // West Executive Lounge
      { id: '3f-lounge-sofa-1', kind: 'sofa_set', x: 3.4, z: 20.6, w: 2.8, d: 1.8, collidable: true },
      { id: '3f-lounge-bar', kind: 'cafe_bar', x: 9.0, z: 21.4, w: 3.6, d: 0.9, collidable: true },
      // Sky Garden
      { id: '3f-sky-tbl', kind: 'bistro_table', x: 32.5, z: 3.5, w: 1.5, d: 1.5, collidable: true },
      { id: '3f-plant-1', kind: 'plant', x: 30.4, z: 1.5, w: 0.6, d: 0.6, collidable: false },
      { id: '3f-plant-2', kind: 'plant', x: 34.4, z: 5.2, w: 0.6, d: 0.6, collidable: false },
      { id: '3f-plant-3', kind: 'plant', x: 24.6, z: 17.6, w: 0.6, d: 0.6, collidable: false },
    ],
  }
}

function buildFloor12Blueprint(): OfficeFloorBlueprint {
  // Sculpted polygonal curtain-wall silhouette traced directly from the 12F CAD architectural blueprint (56m x 42m)
  const perimeter: Array<[number, number]> = [
    [6.4, 7.2],
    [19.4, 7.2],
    [19.8, 5.6],
    [44.2, 1.8],
    [46.8, 2.2],
    [48.0, 4.4],
    [45.4, 15.6],
    [47.0, 16.4],
    [45.8, 19.6],
    [49.2, 34.6],
    [48.4, 37.2],
    [46.4, 38.0],
    [36.6, 36.2],
    [35.8, 37.6],
    [12.2, 40.6],
    [9.4, 39.8],
    [8.6, 37.4],
    [11.4, 28.0],
    [7.2, 26.8],
    [8.6, 19.8],
    [5.4, 11.4],
    [5.6, 8.6],
  ]

  // 13 circular concrete structural columns matching the solid black ● column grid in the CAD drawing
  const pillars: Array<{ x: number; z: number; circular?: boolean }> = [
    { x: 6.8, z: 9.2, circular: true },
    { x: 19.4, z: 9.0, circular: true },
    { x: 35.4, z: 5.2, circular: true },
    { x: 46.2, z: 3.8, circular: true },
    { x: 44.2, z: 15.0, circular: true },
    { x: 45.8, z: 24.4, circular: true },
    { x: 47.4, z: 36.4, circular: true },
    { x: 36.4, z: 35.0, circular: true },
    { x: 28.2, z: 36.6, circular: true },
    { x: 19.4, z: 38.0, circular: true },
    { x: 10.2, z: 38.8, circular: true },
    { x: 8.2, z: 18.0, circular: true },
    { x: 12.0, z: 27.6, circular: true },
  ]

  return {
    floorKey: '12f',
    floorNumber: 12,
    title: '12F · 总部旗舰层（CAD 实图转化）',
    subtitle: '双侧12梯核心筒 · 异形幕墙 · 前台大堂 · 多功能大会议室 · 总裁与高管套间 · 男女卫 · 全职能连排办公区',
    width: HQ12_WIDTH,
    depth: HQ12_DEPTH,
    perimeter,
    pillars,
    zones: [
      // Central Twin-Bank High-Rise Elevator Core (12 Elevators + Fire Stairs + AHU)
      {
        id: '12f-core-hall',
        label: '中央电梯核心筒 (12梯)',
        sublabel: '南北贯通梯厅 · LOGO 背景墙',
        kind: 'elevator',
        x: 29.4,
        z: 13.8,
        w: 3.8,
        d: 15.8,
        color: '#dbeafe',
        darkColor: '#172554',
      },
      {
        id: '12f-core-west',
        label: '西侧电梯井 & 消防楼梯',
        sublabel: '8梯核心井道',
        kind: 'elevator',
        x: 18.2,
        z: 14.0,
        w: 11.0,
        d: 15.4,
        color: '#e2e8f0',
        darkColor: '#1e293b',
      },
      {
        id: '12f-core-ahu',
        label: '空调机房 (AHU)',
        sublabel: '新风 / 弱电设备间',
        kind: 'server_room',
        x: 33.4,
        z: 14.2,
        w: 4.4,
        d: 4.4,
        color: '#cffafe',
        darkColor: '#0e3244',
      },
      {
        id: '12f-core-east',
        label: '东侧货梯 & 仓储配电',
        sublabel: '4梯 + 疏散梯',
        kind: 'warehouse',
        x: 33.4,
        z: 18.8,
        w: 4.4,
        d: 10.6,
        color: '#fef3c7',
        darkColor: '#362712',
      },

      // North Wing: NW Open + Medium Meeting + North Collab + Reception + Huddle Rooms + HR/Admin
      {
        id: '12f-nw-open',
        label: '西北综合办公区',
        sublabel: '开放连排 · 8席',
        kind: 'department_open',
        x: 7.4,
        z: 7.8,
        w: 11.4,
        d: 2.8,
        color: '#dbeafe',
        darkColor: '#13243f',
      },
      {
        id: '12f-nw-meeting',
        label: '中型会议室',
        sublabel: '10人玻璃会议室',
        kind: 'meeting',
        x: 14.0,
        z: 10.8,
        w: 5.2,
        d: 2.6,
        color: '#ede9fe',
        darkColor: '#251a45',
      },
      {
        id: '12f-n-collab',
        label: '研发协同办公区',
        sublabel: '开放办公 · 16席',
        kind: 'department_open',
        x: 20.0,
        z: 6.4,
        w: 6.8,
        d: 7.0,
        color: '#e0f2fe',
        darkColor: '#0f2940',
      },
      {
        id: '12f-reception',
        label: '前台与访客接待大堂',
        sublabel: 'Reception & Visitor Lounge',
        kind: 'reception',
        x: 27.2,
        z: 4.8,
        w: 11.0,
        d: 6.2,
        color: '#fef9c3',
        darkColor: '#332b10',
      },
      {
        id: '12f-n-huddle-l',
        label: '洽谈室 A',
        sublabel: '4人玻璃洽谈',
        kind: 'meeting',
        x: 27.0,
        z: 11.2,
        w: 2.4,
        d: 2.2,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '12f-n-huddle-r',
        label: '洽谈室 B / C',
        sublabel: '双联玻璃洽谈室',
        kind: 'meeting',
        x: 34.0,
        z: 11.2,
        w: 4.4,
        d: 2.2,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '12f-hr-admin',
        label: '人力资源与行政区',
        sublabel: '封闭隔断 · 12席',
        kind: 'department_room',
        x: 38.6,
        z: 3.6,
        w: 5.8,
        d: 5.0,
        color: '#fce7f3',
        darkColor: '#3b1530',
      },
      {
        id: '12f-hr-director',
        label: '人力行政总监室',
        sublabel: '独立办公室',
        kind: 'leader',
        x: 44.6,
        z: 3.6,
        w: 2.8,
        d: 5.0,
        color: '#f3e8ff',
        darkColor: '#2a1a42',
      },

      // East Wing: Ops Center + Male/Female WC + Finance/Legal + Exec Assistant
      {
        id: '12f-east-ops',
        label: '运营与业务中心',
        sublabel: '连排办公 · 20席',
        kind: 'department_open',
        x: 38.6,
        z: 9.2,
        w: 7.0,
        d: 8.8,
        color: '#dcfce7',
        darkColor: '#102c24',
      },
      {
        id: '12f-wc-male',
        label: '男卫生间 ♂',
        kind: 'wc_male',
        x: 39.2,
        z: 18.4,
        w: 6.0,
        d: 3.0,
        color: '#dbeafe',
        darkColor: '#142646',
      },
      {
        id: '12f-wc-female',
        label: '女卫生间 ♀',
        kind: 'wc_female',
        x: 39.2,
        z: 21.6,
        w: 6.4,
        d: 3.0,
        color: '#fce7f3',
        darkColor: '#3d1532',
      },
      {
        id: '12f-finance',
        label: '财务与法务中心',
        sublabel: '封闭房间 · 12席',
        kind: 'department_room',
        x: 38.8,
        z: 25.0,
        w: 7.6,
        d: 4.4,
        color: '#fef3c7',
        darkColor: '#3a2912',
      },
      {
        id: '12f-exec-assist',
        label: '总裁办与助理区',
        sublabel: '6席',
        kind: 'department_open',
        x: 38.6,
        z: 29.8,
        w: 8.6,
        d: 2.8,
        color: '#e0e7ff',
        darkColor: '#1c2444',
      },

      // West Wing: Engineering 1 + Pantry/Meeting + Engineering 2
      {
        id: '12f-west-eng1',
        label: '核心工程一区',
        sublabel: '连排工位 · 18席',
        kind: 'department_open',
        x: 7.4,
        z: 11.2,
        w: 10.2,
        d: 7.2,
        color: '#dbeafe',
        darkColor: '#13243f',
      },
      {
        id: '12f-west-pantry',
        label: '茶水吧 & 小会议室',
        sublabel: 'Pantry & Huddle',
        kind: 'lounge',
        x: 13.8,
        z: 19.6,
        w: 3.8,
        d: 7.2,
        color: '#ffedd5',
        darkColor: '#362115',
      },
      {
        id: '12f-west-eng2',
        label: '核心工程二区',
        sublabel: '连排工位 · 18席',
        kind: 'department_open',
        x: 8.8,
        z: 19.6,
        w: 4.8,
        d: 11.6,
        color: '#e0f2fe',
        darkColor: '#0f2940',
      },

      // South Wing: SW Large Boardroom + South Product/R&D Main Hall + 4 SE Executive Suites
      {
        id: '12f-boardroom',
        label: '大型多功能会议室',
        sublabel: '20人大会议室',
        kind: 'meeting',
        x: 10.4,
        z: 32.4,
        w: 5.6,
        d: 6.6,
        color: '#ede9fe',
        darkColor: '#241a46',
      },
      {
        id: '12f-south-hall',
        label: '产品与核心研发大厅',
        sublabel: '主力开放办公 · 54席',
        kind: 'department_open',
        x: 16.4,
        z: 30.2,
        w: 19.4,
        d: 8.4,
        color: '#dbeafe',
        darkColor: '#13243f',
      },
      {
        id: '12f-vp-1',
        label: '副总裁室 A',
        kind: 'leader',
        x: 36.8,
        z: 33.2,
        w: 2.5,
        d: 3.0,
        color: '#f3e8ff',
        darkColor: '#2a1a42',
      },
      {
        id: '12f-vp-2',
        label: '副总裁室 B',
        kind: 'leader',
        x: 39.4,
        z: 33.2,
        w: 2.5,
        d: 3.0,
        color: '#f3e8ff',
        darkColor: '#2a1a42',
      },
      {
        id: '12f-president',
        label: '总裁办公室',
        kind: 'leader',
        x: 42.0,
        z: 33.2,
        w: 2.7,
        d: 3.2,
        color: '#fef3c7',
        darkColor: '#3a2912',
      },
      {
        id: '12f-ceo-suite',
        label: '董事长办公室 (CEO)',
        sublabel: '独立套间 · 会客沙发',
        kind: 'boss',
        x: 44.8,
        z: 33.2,
        w: 3.2,
        d: 3.8,
        color: '#fef08a',
        darkColor: '#3f2e10',
      },
    ],
    walls: [
      // Central core outer enclosure (with North/South main elevator lobby portals)
      { x1: 18.0, z1: 13.8, x2: 29.4, z2: 13.8, height: 2.65, thickness: 0.24 },
      { x1: 33.2, z1: 13.8, x2: 38.0, z2: 13.8, height: 2.65, thickness: 0.24 },
      { x1: 18.0, z1: 29.6, x2: 29.4, z2: 29.6, height: 2.65, thickness: 0.24 },
      { x1: 33.2, z1: 29.6, x2: 38.0, z2: 29.6, height: 2.65, thickness: 0.24 },
      { x1: 18.0, z1: 13.8, x2: 18.0, z2: 29.6, height: 2.65, thickness: 0.24 },
      { x1: 38.0, z1: 13.8, x2: 38.0, z2: 29.6, height: 2.65, thickness: 0.24 },
      // Inner elevator lobby flanking walls (creating the signature walk-through central hall)
      { x1: 29.4, z1: 14.0, x2: 29.4, z2: 29.4, height: 2.65, thickness: 0.22 },
      { x1: 33.2, z1: 14.0, x2: 33.2, z2: 29.4, height: 2.65, thickness: 0.22 },
      // AHU / East core divider
      { x1: 33.4, z1: 18.6, x2: 37.8, z2: 18.6, height: 2.65, thickness: 0.2 },

      // NW Medium Conference Room (all glass)
      ...roomWalls(14.0, 10.8, 5.2, 2.6, 'north', 0.5, 1.3, { allGlass: true }),
      // North Reception Flanking Glass Huddle Rooms
      ...roomWalls(27.0, 11.2, 2.4, 2.2, 'north', 0.5, 1.0, { allGlass: true }),
      ...roomWalls(34.0, 11.2, 2.2, 2.2, 'north', 0.5, 1.0, { allGlass: true }),
      ...roomWalls(36.2, 11.2, 2.2, 2.2, 'north', 0.5, 1.0, { allGlass: true }),
      // NE HR & Admin + HR Director Suite
      ...roomWalls(38.6, 3.6, 5.8, 5.0, 'south', 0.28, 1.4, { glassFront: true }),
      ...roomWalls(44.6, 3.6, 2.8, 5.0, 'south', 0.5, 1.1, { glassFront: true }),

      // East Male & Female WC (solid privacy walls facing west corridor)
      ...roomWalls(39.2, 18.4, 6.0, 3.0, 'west', 0.5, 1.1, { height: 2.6 }),
      ...roomWalls(39.2, 21.6, 6.4, 3.0, 'west', 0.5, 1.1, { height: 2.6 }),
      // East Finance & Legal enclosed glass room
      ...roomWalls(38.8, 25.0, 7.6, 4.4, 'north', 0.25, 1.4, { glassFront: true }),

      // West Pantry & Small Meeting Room
      ...roomWalls(13.8, 23.0, 3.8, 3.8, 'west', 0.5, 1.2, { allGlass: true }),

      // SW Large Multi-Function Boardroom (glass front facing east)
      ...roomWalls(10.4, 32.4, 5.6, 6.6, 'east', 0.35, 1.8, { allGlass: true }),

      // SE Executive Suite Row (4 adjacent glass-front leadership offices facing north corridor)
      ...roomWalls(36.8, 33.2, 2.5, 3.0, 'north', 0.5, 1.0, { glassFront: true }),
      ...roomWalls(39.4, 33.2, 2.5, 3.0, 'north', 0.5, 1.0, { glassFront: true }),
      ...roomWalls(42.0, 33.2, 2.7, 3.2, 'north', 0.5, 1.1, { glassFront: true }),
      ...roomWalls(44.8, 33.2, 3.2, 3.8, 'north', 0.35, 1.2, { glassFront: true }),
    ],
    furniture: [
      // West 8-Elevator Bank (2 massive shaft modules) + East 4-Elevator Bank
      { id: '12f-elev-w1', kind: 'elevator_core', x: 24.8, z: 18.2, w: 6.2, d: 5.4, collidable: true },
      { id: '12f-elev-w2', kind: 'elevator_core', x: 24.8, z: 25.0, w: 6.2, d: 5.4, collidable: true },
      { id: '12f-elev-e1', kind: 'elevator_core', x: 35.6, z: 23.8, w: 3.6, d: 7.4, collidable: true },
      // AHU Mechanical / Network Units inside East Core AHU room
      { id: '12f-ahu-1', kind: 'server_rack', x: 34.8, z: 16.2, w: 1.0, d: 1.4, collidable: true },
      { id: '12f-ahu-2', kind: 'server_rack', x: 36.4, z: 16.2, w: 1.0, d: 1.4, collidable: true },

      // North Reception Desk & Visitor Lounge
      { id: '12f-reception-desk', kind: 'reception_desk', x: 31.8, z: 8.8, w: 3.6, d: 0.9, collidable: true },
      { id: '12f-reception-sofa', kind: 'sofa_set', x: 32.0, z: 6.2, w: 2.8, d: 1.6, collidable: true },
      { id: '12f-n-meeting-tbl', kind: 'conference_table', x: 28.4, z: 6.8, w: 2.0, d: 1.0, collidable: true },
      { id: '12f-huddle-a', kind: 'bistro_table', x: 28.2, z: 12.3, w: 1.2, d: 1.2, collidable: true },
      { id: '12f-huddle-b', kind: 'bistro_table', x: 35.1, z: 12.3, w: 1.2, d: 1.2, collidable: true },
      { id: '12f-huddle-c', kind: 'bistro_table', x: 37.3, z: 12.3, w: 1.2, d: 1.2, collidable: true },

      // NW Medium Conference Table
      { id: '12f-nw-conf', kind: 'conference_table', x: 16.6, z: 12.1, w: 3.4, d: 1.15, collidable: true },

      // East Male & Female WC Fixtures
      { id: '12f-wc-m', kind: 'wc_block_male', x: 42.4, z: 19.9, w: 3.2, d: 2.2, collidable: true },
      { id: '12f-wc-f', kind: 'wc_block_female', x: 42.6, z: 23.1, w: 3.2, d: 2.2, collidable: true },

      // West Pantry Cafe Bar & Small Conference Room
      { id: '12f-west-cafe', kind: 'cafe_bar', x: 15.7, z: 21.0, w: 2.4, d: 0.85, collidable: true },
      { id: '12f-west-conf', kind: 'conference_table', x: 15.7, z: 24.9, w: 2.2, d: 1.0, collidable: true },

      // SW Large 20-Seat Multi-Function Boardroom Table (oriented North-South matching CAD!)
      {
        id: '12f-boardroom-tbl',
        kind: 'conference_table',
        x: 13.2,
        z: 35.7,
        w: 4.8,
        d: 1.6,
        rotY: Math.PI / 2,
        collidable: true,
      },

      // Chairman / CEO Executive Credenza + Guest Sofa
      { id: '12f-ceo-sofa', kind: 'sofa_set', x: 46.4, z: 34.2, w: 2.0, d: 1.1, collidable: true },
      { id: '12f-ceo-credenza', kind: 'boss_desk', x: 47.5, z: 35.8, w: 0.55, d: 1.8, collidable: true },

      // Architectural Greenery Accent Plants
      { id: '12f-plant-1', kind: 'plant', x: 29.8, z: 10.2, w: 0.6, d: 0.6, collidable: false },
      { id: '12f-plant-2', kind: 'plant', x: 33.8, z: 10.2, w: 0.6, d: 0.6, collidable: false },
      { id: '12f-plant-3', kind: 'plant', x: 36.2, z: 31.4, w: 0.6, d: 0.6, collidable: false },
      { id: '12f-plant-4', kind: 'plant', x: 11.2, z: 33.2, w: 0.6, d: 0.6, collidable: false },
    ],
  }
}

const BLUEPRINTS: Record<'1f' | '2f' | '3f' | '12f', OfficeFloorBlueprint> = {
  '1f': buildFloor1Blueprint(),
  '2f': buildFloor2Blueprint(),
  '3f': buildFloor3Blueprint(),
  '12f': buildFloor12Blueprint(),
}

/** Resolve matching HQ architectural blueprint when viewing an enterprise HQ floor or 12F CAD floor */
export function resolveOfficeFloorBlueprint(
  floorId: string | undefined,
  width: number,
  depth: number,
): OfficeFloorBlueprint | null {
  if (width < 30 || depth < 20) return null
  const lower = (floorId ?? '').toLowerCase()
  if (lower.includes('12f') || lower.includes('floor-12') || width >= 50) return BLUEPRINTS['12f']
  if (lower.includes('3f') || lower.includes('floor-3')) return BLUEPRINTS['3f']
  if (lower.includes('2f') || lower.includes('floor-2')) return BLUEPRINTS['2f']
  if (lower.includes('1f') || lower.includes('floor-1') || lower.includes('hq')) {
    return BLUEPRINTS['1f']
  }
  return BLUEPRINTS['1f']
}

export function getAllHQBlueprints(): OfficeFloorBlueprint[] {
  return [BLUEPRINTS['1f'], BLUEPRINTS['2f'], BLUEPRINTS['3f']]
}

export function getFloor12CADBlueprint(): OfficeFloorBlueprint {
  return BLUEPRINTS['12f']
}

/** Convert all blueprint walls, pillars, elevator core & collidable furniture into AABB obstacles */
export function extractBlueprintObstacles(blueprint: OfficeFloorBlueprint | null): ObstacleAABB[] {
  if (!blueprint) return []
  const out: ObstacleAABB[] = []

  blueprint.walls.forEach((w, idx) => {
    const t = (w.thickness ?? 0.16) * 0.5
    out.push({
      id: `wall-${idx}`,
      minX: Math.min(w.x1, w.x2) - t,
      maxX: Math.max(w.x1, w.x2) + t,
      minZ: Math.min(w.z1, w.z2) - t,
      maxZ: Math.max(w.z1, w.z2) + t,
    })
  })

  blueprint.pillars.forEach((p, idx) => {
    const r = p.circular ? 0.5 : 0.3
    out.push({
      id: `pillar-${idx}`,
      minX: p.x - r,
      maxX: p.x + r,
      minZ: p.z - r,
      maxZ: p.z + r,
    })
  })

  blueprint.furniture.forEach((f) => {
    if (!f.collidable) return
    const rotated = Boolean(f.rotY && Math.abs(Math.sin(f.rotY)) > 0.7)
    const halfW = (rotated ? f.d : f.w) / 2
    const halfD = (rotated ? f.w : f.d) / 2
    out.push({
      id: `furn-${f.id}`,
      minX: f.x - halfW,
      maxX: f.x + halfW,
      minZ: f.z - halfD,
      maxZ: f.z + halfD,
    })
  })

  return out
}

/* -------------------------------------------------------------------------- */
/* Deterministic 200-Employee 3-Floor HQ Generator (62 + 72 + 66 = 200)       */
/* -------------------------------------------------------------------------- */

const SURNAMES = [
  '林', '周', '陈', '苏', '吴', '何', '许', '叶', '张', '李',
  '王', '刘', '杨', '赵', '黄', '徐', '孙', '胡', '朱', '高',
  '郭', '马', '罗', '梁', '宋', '郑', '谢', '韩', '唐', '冯',
]
const GIVEN = [
  '晓', '远', '默', '念', '澄', '安', '宁', '青', '宇', '晨',
  '涵', '博', '然', '川', '悦', '泽', '语', '明', '航', '嘉',
  '辰', '琪', '皓', '岚', '轩', '可', '言', '朗', '菲', '羽',
]

function makePersonName(index: number): string {
  if (index === 0) return '林晓'
  const s = SURNAMES[index % SURNAMES.length]
  const g = GIVEN[Math.floor(index / SURNAMES.length) * 3 % GIVEN.length + (index % 3) % GIVEN.length] ?? GIVEN[index % GIVEN.length]
  return `${s}${g}`
}

interface SeatClusterSpec {
  prefix: string
  startX: number
  startZ: number
  cols: number
  rows: number
  stepX: number
  stepZ: number
  limit?: number
}

function buildFloorDataset(
  id: string,
  name: string,
  floorKey: '1f' | '2f' | '3f' | '12f',
  floorNumber: 1 | 2 | 3 | 12,
  clusters: SeatClusterSpec[],
  leaders: Array<{ label: string; x: number; z: number; roleTitle: string }>,
  startPersonIdx: number,
  dimensions?: { width: number; depth: number },
): { floor: HQFloorDataset; nextPersonIdx: number } {
  const placements: ScenePlacement[] = []
  const people: HQFloorDataset['people'] = []
  let pIdx = startPersonIdx

  const addEmployeeSeat = (seatId: string, label: string, x: number, z: number, customName?: string) => {
    const userId = pIdx === 0 ? 'u-lin' : `u-emp-${String(pIdx + 1).padStart(3, '0')}`
    const displayName = customName ?? makePersonName(pIdx)
    const activity: 'active' | 'inactive' | 'unknown' =
      pIdx % 5 === 4 ? 'inactive' : pIdx % 13 === 12 ? 'unknown' : 'active'
    placements.push({
      id: seatId,
      label,
      kind: 'seat',
      x: Math.round(x * 100) / 100,
      y: Math.round(z * 100) / 100,
      userId,
      personName: displayName,
      activity,
    })
    people.push({ userId, displayName, activity })
    pIdx += 1
  }

  leaders.forEach((ldr, i) => {
    addEmployeeSeat(
      `${id}-ldr-${i + 1}`,
      ldr.label,
      ldr.x,
      ldr.z,
      `${makePersonName(pIdx)} (${ldr.roleTitle})`,
    )
  })

  for (const cluster of clusters) {
    let added = 0
    for (let r = 0; r < cluster.rows; r += 1) {
      for (let c = 0; c < cluster.cols; c += 1) {
        if (cluster.limit !== undefined && added >= cluster.limit) break
        const num = String(added + 1).padStart(2, '0')
        addEmployeeSeat(
          `${id}-${cluster.prefix.toLowerCase()}-${num}`,
          `${cluster.prefix}-${num}`,
          cluster.startX + c * cluster.stepX,
          cluster.startZ + r * cluster.stepZ,
        )
        added += 1
      }
    }
  }

  return {
    floor: {
      id,
      name,
      floorKey,
      floorNumber,
      kind: 'office',
      version: 4,
      width: dimensions?.width ?? HQ_WIDTH,
      depth: dimensions?.depth ?? HQ_DEPTH,
      placements,
      people,
    },
    nextPersonIdx: pIdx,
  }
}

let cachedHQFloors: HQFloorDataset[] | null = null
let cachedFloor12: HQFloorDataset | null = null

/** Generates the 3-floor, 200-employee Enterprise HQ dataset (1F: 62 + 2F: 72 + 3F: 66 = 200) */
export function getEnterpriseHQFloors(): HQFloorDataset[] {
  if (cachedHQFloors) return cachedHQFloors

  // 1F: 2 Leaders + 12 Finance Room + 16 Admin/Ops Open + 32 CS Open = 62
  const f1 = buildFloorDataset(
    'hq-1f',
    '1F · 大堂前台与基础运营层',
    '1f',
    1,
    [
      { prefix: 'FIN', startX: 1.8, startZ: 9.6, cols: 4, rows: 3, stepX: 1.55, stepZ: 2.25 },
      { prefix: 'OPS', startX: 9.6, startZ: 9.4, cols: 4, rows: 4, stepX: 1.45, stepZ: 1.75 },
      { prefix: 'CS', startX: 22.8, startZ: 9.4, cols: 8, rows: 4, stepX: 1.6, stepZ: 1.75 },
    ],
    [
      { label: 'LDR-101', x: 2.8, z: 20.6, roleTitle: '运营总监' },
      { label: 'LDR-102', x: 7.6, z: 20.6, roleTitle: '客服总监' },
    ],
    0,
  )

  // 2F: 3 Leaders + 12 SecLab Room + 9 HWLab Room + 16 Infra Open + 24 Platform Open + 8 AI Open = 72
  const f2 = buildFloorDataset(
    'hq-2f',
    '2F · 核心研发与工程中心层',
    '2f',
    2,
    [
      { prefix: 'SEC', startX: 1.8, startZ: 9.6, cols: 4, rows: 3, stepX: 1.55, stepZ: 2.25 },
      { prefix: 'HW', startX: 1.8, startZ: 19.2, cols: 5, rows: 2, stepX: 1.65, stepZ: 2.2, limit: 9 },
      { prefix: 'INF', startX: 9.6, startZ: 9.4, cols: 4, rows: 4, stepX: 1.45, stepZ: 1.75 },
      { prefix: 'DEV', startX: 22.8, startZ: 9.4, cols: 8, rows: 3, stepX: 1.6, stepZ: 2.25 },
      { prefix: 'AI', startX: 12.2, startZ: 19.2, cols: 4, rows: 2, stepX: 2.3, stepZ: 2.2 },
    ],
    [
      { label: 'LDR-201', x: 23.9, z: 3.1, roleTitle: '研发总监' },
      { label: 'LDR-202', x: 28.5, z: 3.1, roleTitle: '首席架构师' },
      { label: 'LDR-203', x: 33.1, z: 3.1, roleTitle: 'AI负责人' },
    ],
    f1.nextPersonIdx,
  )

  // 3F: 1 CEO + 3 Exec Leaders + 12 Strategy Room + 24 Design Open + 26 Growth Open = 66
  const f3 = buildFloorDataset(
    'hq-3f',
    '3F · 老板办公区与创新中心层',
    '3f',
    3,
    [
      { prefix: 'STR', startX: 22.9, startZ: 2.1, cols: 4, rows: 3, stepX: 1.6, stepZ: 1.5 },
      { prefix: 'UX', startX: 2.0, startZ: 9.4, cols: 8, rows: 3, stepX: 1.62, stepZ: 2.25 },
      { prefix: 'GRW', startX: 22.8, startZ: 9.4, cols: 7, rows: 4, stepX: 1.8, stepZ: 1.65, limit: 26 },
    ],
    [
      { label: 'CEO-001', x: 31.8, z: 20.6, roleTitle: 'CEO' },
      { label: 'LDR-301', x: 2.7, z: 3.1, roleTitle: 'CTO' },
      { label: 'LDR-302', x: 7.3, z: 3.1, roleTitle: '产品VP' },
      { label: 'LDR-303', x: 11.9, z: 3.1, roleTitle: '增长VP' },
    ],
    f2.nextPersonIdx,
  )

  cachedHQFloors = [f1.floor, f2.floor, f3.floor]
  return cachedHQFloors
}

/** Generates the 12F CAD architectural floor dataset (169 seats across all CAD wings & executive suites) */
export function getFloor12CADDataset(): HQFloorDataset {
  if (cachedFloor12) return cachedFloor12

  const f12 = buildFloorDataset(
    'hq-12f',
    '12F · 总部旗舰层（CAD 实图转化）',
    '12f',
    12,
    [
      // North-West Open Pods (8 seats)
      { prefix: 'NW', startX: 8.4, startZ: 9.0, cols: 8, rows: 1, stepX: 1.35, stepZ: 1.6 },
      // North-Center Collab Dept (16 seats)
      { prefix: 'NC', startX: 21.0, startZ: 7.8, cols: 4, rows: 4, stepX: 1.45, stepZ: 1.45 },
      // North-East HR & Admin Room (12 seats)
      { prefix: 'HR', startX: 39.6, startZ: 4.8, cols: 4, rows: 3, stepX: 1.3, stepZ: 1.45 },
      // East Operations Center (4 long rows, clear of East pillar at 44.2, 15.0 -> 20 seats)
      { prefix: 'OPSA', startX: 39.4, startZ: 10.6, cols: 6, rows: 2, stepX: 1.15, stepZ: 1.65 },
      { prefix: 'OPSB', startX: 39.4, startZ: 14.4, cols: 4, rows: 2, stepX: 1.15, stepZ: 2.2 },
      // East Finance & Legal Room (12 seats)
      { prefix: 'FIN', startX: 39.8, startZ: 26.4, cols: 6, rows: 2, stepX: 1.18, stepZ: 1.85 },
      // South-East Executive Assistants (6 seats)
      { prefix: 'EA', startX: 39.4, startZ: 31.3, cols: 6, rows: 1, stepX: 1.3, stepZ: 1.5 },
      // West Core Engineering 1 (18 seats)
      { prefix: 'W1A', startX: 8.2, startZ: 12.2, cols: 4, rows: 3, stepX: 1.32, stepZ: 1.85 },
      { prefix: 'W1B', startX: 14.2, startZ: 14.8, cols: 3, rows: 2, stepX: 1.3, stepZ: 1.85 },
      // West Core Engineering 2 (18 seats)
      { prefix: 'W2A', startX: 9.6, startZ: 20.6, cols: 3, rows: 4, stepX: 1.35, stepZ: 1.75 },
      { prefix: 'W2B', startX: 13.6, startZ: 28.6, cols: 3, rows: 2, stepX: 1.3, stepZ: 1.7 },
      // South Main Product & R&D Hall (54 seats across 3 connected bench banks)
      { prefix: 'PRDN', startX: 18.2, startZ: 31.2, cols: 12, rows: 1, stepX: 1.42, stepZ: 1.5 },
      { prefix: 'PRDW', startX: 17.6, startZ: 33.4, cols: 8, rows: 3, stepX: 1.25, stepZ: 1.65 },
      { prefix: 'PRDE', startX: 29.4, startZ: 33.4, cols: 6, rows: 3, stepX: 1.15, stepZ: 1.55 },
    ],
    [
      { label: 'CEO-1201', x: 46.1, z: 35.8, roleTitle: '董事长' },
      { label: 'LDR-1204', x: 43.3, z: 35.0, roleTitle: '总裁' },
      { label: 'LDR-1203', x: 40.6, z: 34.8, roleTitle: '副总裁 B' },
      { label: 'LDR-1202', x: 38.0, z: 34.8, roleTitle: '副总裁 A' },
      { label: 'LDR-1201', x: 46.0, z: 6.2, roleTitle: '人力行政总监' },
    ],
    200,
    { width: HQ12_WIDTH, depth: HQ12_DEPTH },
  )

  cachedFloor12 = f12.floor
  return cachedFloor12
}

/** Returns the 3 stacked HQ floors plus the 12F CAD flagship floor for the floor switcher bar */
export function getAllOfficeHQFloors(): HQFloorDataset[] {
  return [...getEnterpriseHQFloors(), getFloor12CADDataset()]
}
