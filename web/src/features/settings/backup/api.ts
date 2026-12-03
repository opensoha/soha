import { api } from '@/services/api-client'
import type {
  ControlPlaneBackupConfigEnvelope,
  ControlPlaneBackupConfigInput,
  ControlPlaneBackupConfigTestInput,
  ControlPlaneBackupConnectionTestEnvelope,
  ControlPlaneBackupCreateInput,
  ControlPlaneBackupEnvelope,
  ControlPlaneBackupListEnvelope,
  ControlPlaneBackupRestoreEnvelope,
  ControlPlaneBackupRestoreInput,
} from '@opensoha/contracts/gen/ts/sohaapi'

const BACKUP_BASE = '/settings/backups'

export const controlPlaneBackupApi = {
  config: async () => {
    const response = await api.get<ControlPlaneBackupConfigEnvelope>(`${BACKUP_BASE}/config`)
    return response.data
  },
  saveConfig: async (input: ControlPlaneBackupConfigInput) => {
    const response = await api.put<ControlPlaneBackupConfigEnvelope>(`${BACKUP_BASE}/config`, input)
    return response.data
  },
  testConfig: async (input: ControlPlaneBackupConfigTestInput) => {
    const response = await api.post<ControlPlaneBackupConnectionTestEnvelope>(
      `${BACKUP_BASE}/config/test`,
      input,
    )
    return response.data
  },
  list: async (limit = 50) => {
    const response = await api.getEnvelope<ControlPlaneBackupListEnvelope>(
      `${BACKUP_BASE}?limit=${limit}`,
    )
    return response.items
  },
  create: async (input: ControlPlaneBackupCreateInput) => {
    const response = await api.post<ControlPlaneBackupEnvelope>(BACKUP_BASE, input)
    return response.data
  },
  restore: async (backupId: string, input: ControlPlaneBackupRestoreInput) => {
    const response = await api.post<ControlPlaneBackupRestoreEnvelope>(
      `${BACKUP_BASE}/${encodeURIComponent(backupId)}/restore`,
      input,
    )
    return response.data
  },
}
