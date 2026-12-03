import { mutationOptions, type QueryClient } from '@tanstack/react-query'
import type {
  ControlPlaneBackupConfigInput,
  ControlPlaneBackupConfigTestInput,
  ControlPlaneBackupCreateInput,
  ControlPlaneBackupRestoreInput,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { controlPlaneBackupApi } from './api'
import { controlPlaneBackupKeys } from './keys'

export interface RestoreBackupVariables {
  backupId: string
  input: ControlPlaneBackupRestoreInput
}

export const controlPlaneBackupMutations = {
  saveConfig: (queryClient: QueryClient) =>
    mutationOptions({
      mutationKey: controlPlaneBackupKeys.mutation('save-config'),
      mutationFn: (input: ControlPlaneBackupConfigInput) => controlPlaneBackupApi.saveConfig(input),
      onSuccess: (config) => {
        queryClient.setQueryData(controlPlaneBackupKeys.config(), config)
      },
    }),
  testConfig: () =>
    mutationOptions({
      mutationKey: controlPlaneBackupKeys.mutation('test-config'),
      mutationFn: (input: ControlPlaneBackupConfigTestInput) =>
        controlPlaneBackupApi.testConfig(input),
    }),
  create: (queryClient: QueryClient) =>
    mutationOptions({
      mutationKey: controlPlaneBackupKeys.mutation('create'),
      mutationFn: (input: ControlPlaneBackupCreateInput) => controlPlaneBackupApi.create(input),
      onSuccess: () => queryClient.invalidateQueries({ queryKey: controlPlaneBackupKeys.all }),
    }),
  restore: (queryClient: QueryClient) =>
    mutationOptions({
      mutationKey: controlPlaneBackupKeys.mutation('restore'),
      mutationFn: ({ backupId, input }: RestoreBackupVariables) =>
        controlPlaneBackupApi.restore(backupId, input),
      onSuccess: () => queryClient.invalidateQueries({ queryKey: controlPlaneBackupKeys.all }),
    }),
}
