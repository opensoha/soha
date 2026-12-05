import type {
  IdentityOutpost,
  IdentityOutpostInput,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type { IdentityOutpost, IdentityOutpostInput }
export type IdentityOutpostMode = IdentityOutpost['mode']

export interface IdentityOutpostFilters {
  mode?: IdentityOutpostMode | ''
  limit?: number
  offset?: number
}

export interface UpdateIdentityOutpostVariables {
  outpostId: string
  input: IdentityOutpostInput
}

export type {
  IdentityOutpostRuntime,
  IdentityOutpostRuntimeBindingInput,
  IdentityOutpostRuntimeControlInput,
  IdentityOutpostRuntimeMutationResult,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type OutpostRuntimeIntent =
  | {
      outpostId: string
      kind: 'bind'
      input: import('@opensoha/contracts/gen/ts/sohaapi').IdentityOutpostRuntimeBindingInput
    }
  | {
      outpostId: string
      kind: 'control'
      input: import('@opensoha/contracts/gen/ts/sohaapi').IdentityOutpostRuntimeControlInput
    }
