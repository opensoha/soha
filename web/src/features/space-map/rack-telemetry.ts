import type { SpaceMapPlacement } from '@opensoha/contracts/gen/ts/sohaapi'

export type MachineRoomOverlayMode = 'standard' | 'load' | 'thermal' | 'network'
export type TelemetryHealth = 'healthy' | 'warning' | 'critical'

export interface DeviceTelemetryMetrics {
  placementId: string
  health: TelemetryHealth
  /** Prometheus host/exporter telemetry */
  cpuPct: number
  memPct: number
  tempC: number
  powerW: number
  load1m: number
  prometheusTarget: string
  /** SNMP interface & hardware sensor telemetry */
  snmpStatus: 'up' | 'degraded' | 'down'
  portsUp: number
  portsTotal: number
  rxMbps: number
  txMbps: number
  packetErrors: number
  fanRpm: number
}

export interface RackTelemetrySummary {
  rackId: string
  rackLabel: string
  health: TelemetryHealth
  usedUnits: number
  totalUnits: number
  mountedCount: number
  /** Aggregated Prometheus metrics */
  avgCpuPct: number
  avgMemPct: number
  powerKw: number
  powerCapKw: number
  inletTempC: number
  outletTempC: number
  /** Aggregated SNMP metrics */
  portsUp: number
  portsTotal: number
  rxGbps: number
  txGbps: number
  packetErrors: number
  psuStatus: string
  fanStatus: string
  promqlHint: string
  snmpOidHint: string
}

function stableHash(input: string): number {
  let h = 2166136261
  for (let i = 0; i < input.length; i += 1) {
    h ^= input.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return Math.abs(h)
}

export function telemetryColor(health: TelemetryHealth): string {
  if (health === 'critical') return '#ef4444'
  if (health === 'warning') return '#f59e0b'
  return '#10b981'
}

export function ratioColor(pct: number): string {
  if (pct >= 82) return '#ef4444'
  if (pct >= 65) return '#f59e0b'
  return '#10b981'
}

export function deriveDeviceTelemetry(
  device: Pick<SpaceMapPlacement, 'id' | 'label' | 'kind' | 'unitHeight'>,
): DeviceTelemetryMetrics {
  const seed = stableHash(`${device.id}:${device.label}`)
  const isGpu = /gpu|ai/i.test(device.label)
  const isSwitch = device.kind === 'switch'
  const isNet = device.kind === 'network_device'

  const cpuPct = isGpu
    ? 74 + (seed % 19)
    : isSwitch
      ? 24 + (seed % 26)
      : isNet
        ? 38 + (seed % 28)
        : 46 + (seed % 34)
  const memPct = isGpu
    ? 68 + (seed % 22)
    : isSwitch
      ? 36 + (seed % 24)
      : 52 + (seed % 32)
  const tempC = Math.round((isGpu ? 34.5 : isSwitch ? 28.2 : 25.4) * 10 + (seed % 75)) / 10
  const units = Math.max(1, device.unitHeight ?? (isSwitch ? 2 : 4))
  const powerW = isGpu
    ? 1850 + (seed % 650)
    : isSwitch
      ? 240 + (seed % 140)
      : units * 195 + (seed % 180)
  const portsTotal = isSwitch ? 48 : isNet ? 16 : 4
  const portsUp = isSwitch
    ? Math.max(18, portsTotal - (seed % 12))
    : isNet
      ? Math.max(6, portsTotal - (seed % 5))
      : Math.max(2, portsTotal - (seed % 2))
  const rxMbps = isSwitch
    ? 4800 + (seed % 9600)
    : isNet
      ? 1400 + (seed % 3200)
      : 420 + (seed % 1650)
  const txMbps = Math.round(rxMbps * (0.72 + ((seed % 45) / 100)))
  const packetErrors = seed % 7 === 0 ? 2 + (seed % 9) : 0
  const fanRpm = 4200 + (seed % 2800)

  const health: TelemetryHealth =
    cpuPct >= 86 || tempC >= 39 || packetErrors >= 6
      ? 'critical'
      : cpuPct >= 70 || tempC >= 33 || packetErrors > 0
        ? 'warning'
        : 'healthy'

  return {
    placementId: device.id,
    health,
    cpuPct,
    memPct,
    tempC,
    powerW,
    load1m: Math.round((cpuPct / 14 + 0.4) * 100) / 100,
    prometheusTarget: `${device.label.toLowerCase().replace(/[^a-z0-9-]+/g, '-')}:9100`,
    snmpStatus: packetErrors > 5 ? 'degraded' : 'up',
    portsUp,
    portsTotal,
    rxMbps,
    txMbps,
    packetErrors,
    fanRpm,
  }
}

export function deriveRackTelemetry(
  rack: Pick<SpaceMapPlacement, 'id' | 'label' | 'rackUnits'>,
  allPlacements: Array<
    Pick<SpaceMapPlacement, 'id' | 'label' | 'kind' | 'rackId' | 'unitHeight'>
  >,
): RackTelemetrySummary {
  const mounted = allPlacements.filter((item) => item.rackId === rack.id)
  const totalUnits = rack.rackUnits ?? 42
  const usedUnits = mounted.reduce((acc, item) => acc + Math.max(1, item.unitHeight ?? 1), 0)
  const seed = stableHash(rack.id)

  if (mounted.length === 0) {
    return {
      rackId: rack.id,
      rackLabel: rack.label,
      health: 'healthy',
      usedUnits: 0,
      totalUnits,
      mountedCount: 0,
      avgCpuPct: 8 + (seed % 10),
      avgMemPct: 12 + (seed % 12),
      powerKw: Math.round((0.45 + (seed % 40) / 100) * 100) / 100,
      powerCapKw: totalUnits >= 40 ? 12 : 6,
      inletTempC: 21.4,
      outletTempC: 23.6,
      portsUp: 2,
      portsTotal: 24,
      rxGbps: 0.4,
      txGbps: 0.3,
      packetErrors: 0,
      psuStatus: '2/2 Redundant OK',
      fanStatus: '4,200 RPM · Normal',
      promqlHint: `avg(1 - rate(node_cpu_seconds_total{mode="idle",rack="${rack.id}"}[5m])) * 100`,
      snmpOidHint: 'IF-MIB::ifHCInOctets · ENTITY-SENSOR-MIB::entPhySensorValue',
    }
  }

  const metrics = mounted.map((item) => deriveDeviceTelemetry(item))
  const avgCpuPct = Math.round(metrics.reduce((s, m) => s + m.cpuPct, 0) / metrics.length)
  const avgMemPct = Math.round(metrics.reduce((s, m) => s + m.memPct, 0) / metrics.length)
  const totalPowerW = metrics.reduce((s, m) => s + m.powerW, 0) + 320
  const powerKw = Math.round((totalPowerW / 1000) * 100) / 100
  const powerCapKw = totalUnits >= 40 ? 12 : 6
  const maxTemp = Math.max(...metrics.map((m) => m.tempC))
  const inletTempC = Math.round((21.2 + (seed % 22) / 10) * 10) / 10
  const outletTempC = Math.round(Math.max(inletTempC + 3.5, maxTemp) * 10) / 10
  const portsUp = metrics.reduce((s, m) => s + m.portsUp, 0)
  const portsTotal = metrics.reduce((s, m) => s + m.portsTotal, 0)
  const rxGbps = Math.round((metrics.reduce((s, m) => s + m.rxMbps, 0) / 1000) * 100) / 100
  const txGbps = Math.round((metrics.reduce((s, m) => s + m.txMbps, 0) / 1000) * 100) / 100
  const packetErrors = metrics.reduce((s, m) => s + m.packetErrors, 0)
  const avgFan = Math.round(metrics.reduce((s, m) => s + m.fanRpm, 0) / metrics.length)

  const health: TelemetryHealth = metrics.some((m) => m.health === 'critical')
    ? 'critical'
    : metrics.some((m) => m.health === 'warning') || powerKw / powerCapKw > 0.72
      ? 'warning'
      : 'healthy'

  return {
    rackId: rack.id,
    rackLabel: rack.label,
    health,
    usedUnits,
    totalUnits,
    mountedCount: mounted.length,
    avgCpuPct,
    avgMemPct,
    powerKw,
    powerCapKw,
    inletTempC,
    outletTempC,
    portsUp,
    portsTotal,
    rxGbps,
    txGbps,
    packetErrors,
    psuStatus: '2/2 Redundant OK',
    fanStatus: `${avgFan.toLocaleString()} RPM · ${health === 'healthy' ? 'Normal' : 'High'}`,
    promqlHint: `avg(1 - rate(node_cpu_seconds_total{mode="idle",rack="${rack.id}"}[5m])) * 100`,
    snmpOidHint: 'IF-MIB::ifHCInOctets · ENTITY-SENSOR-MIB::entPhySensorValue',
  }
}
