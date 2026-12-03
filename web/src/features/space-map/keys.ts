import type { AssistantVisitQuery } from './api'

export interface AssistantVisitOwner {
  userId: string
  sessionGeneration: number
  authority: string
}

export const spaceMapKeys = {
  all: ['space-map'] as const,
  assistantVisits: (owner: AssistantVisitOwner, input: Omit<AssistantVisitQuery, 'cursor'>) =>
    [...spaceMapKeys.all, 'assistant-visits', owner, input] as const,
  floors: (userId: string) => [...spaceMapKeys.all, 'floors', userId] as const,
  floor: (userId: string, floorId: string) =>
    [...spaceMapKeys.all, 'floor', userId, floorId] as const,
  showcase: (userId: string, floorId: string, seatId: string) =>
    [...spaceMapKeys.all, 'showcase', userId, floorId, seatId] as const,
  showcaseAll: (userId: string) => [...spaceMapKeys.all, 'showcase', userId] as const,
  people: (userId: string, query: string) =>
    [...spaceMapKeys.all, 'people', userId, query] as const,
  resource: (userId: string, resourceKind: string, resourceId: string) =>
    [...spaceMapKeys.all, 'resource', userId, resourceKind, resourceId] as const,
}
