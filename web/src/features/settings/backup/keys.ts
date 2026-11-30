export const controlPlaneBackupKeys = {
  all: ['settings', 'backup'] as const,
  config: () => [...controlPlaneBackupKeys.all, 'config'] as const,
  records: (limit: number) => [...controlPlaneBackupKeys.all, 'records', limit] as const,
  mutation: (action: string) => [...controlPlaneBackupKeys.all, 'mutation', action] as const,
}
