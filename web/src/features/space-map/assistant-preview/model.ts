import type {
  SpaceMapAssistantVisitDirection,
  SpaceMapAssistantVisitPage,
  SpaceMapAssistantVisitPerson,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type Translate = (chinese: string, english: string) => string

export interface VisitSceneNode {
  id: string
  position: [number, number, number]
}

export interface VisitScene {
  nodes: VisitSceneNode[]
  directions: SpaceMapAssistantVisitDirection[]
  nodeCapped: boolean
}

const SCENE_NODE_LIMIT = 28
const smallScenePositions: VisitSceneNode['position'][] = [
  [-1.62, 1.06, -1.36],
  [1.38, 0.98, -1.27],
  [-1.53, 0.53, 1.54],
  [1.72, 0.67, 1.67],
  [-3.06, 0.46, -0.12],
  [3.12, 0.58, 0.13],
]

function position(index: number, size: number): VisitSceneNode['position'] {
  if (size <= smallScenePositions.length) return smallScenePositions[index]
  const outerCount = Math.min(size, 16)
  const outer = index < outerCount
  const angle = outer
    ? index * 2 * Math.PI / outerCount
    : (index - outerCount + 0.5) * 2 * Math.PI / (size - outerCount)
  const multiplier = outer ? 1 : 0.54
  return [3.25 * Math.cos(angle) * multiplier, 0.5 + (index % 3) * 0.24, 2.08 * Math.sin(angle) * multiplier]
}

export function buildVisitScene(directions: SpaceMapAssistantVisitDirection[]): VisitScene {
  const ids = new Set<string>()
  const visible: SpaceMapAssistantVisitDirection[] = []
  for (const direction of directions.slice(0, 100)) {
    const pair = [direction.visitorUserId, direction.recipientUserId]
    const addition = pair.filter((id) => !ids.has(id)).length
    if (ids.size + addition > SCENE_NODE_LIMIT) continue
    pair.forEach((id) => ids.add(id))
    visible.push(direction)
  }
  const nodes = Array.from(ids, (id, index) => ({ id, position: position(index, ids.size) }))
  return { nodes, directions: visible, nodeCapped: visible.length < directions.length }
}

export function pagePeople(pages: SpaceMapAssistantVisitPage[]) {
  const people = new Map<string, SpaceMapAssistantVisitPerson>()
  for (const page of pages) {
    for (const person of page.people) people.set(person.userId, person)
  }
  return people
}

export function visitorOptions(page: SpaceMapAssistantVisitPage, searching: boolean) {
  const ids = new Set<string>()
  for (const direction of page.directions) ids.add(direction.visitorUserId)
  for (const record of page.records) ids.add(record.visitorUserId)
  return ids.size === 0 && searching ? page.people : page.people.filter((person) => ids.has(person.userId))
}

export function assistantName(person: SpaceMapAssistantVisitPerson | undefined, text: Translate) {
  return person
    ? text(`${person.displayName}的助手`, `${person.displayName}’s assistant`)
    : text('个人助手', 'Personal assistant')
}

export function recentWindow(days: number, now = new Date()) {
  return {
    from: new Date(now.getTime() - days * 86_400_000).toISOString(),
    until: now.toISOString(),
  }
}
