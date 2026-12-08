export type Category = 'dev' | 'database' | 'tunnel' | 'system';

export interface TunnelBadge {
  id: string;
  kind: 'quick' | 'zerotrust';
  publicUrl: string;
  hostname: string;
  path?: string;
  managed: boolean;
  status: string;
}

export interface ConflictPeer {
  pid: number;
  processName: string;
  projectName: string;
  workingDir: string;
  addresses: string[];
}

export interface PortEntry {
  key: string;
  port: number;
  addresses: string[];
  pid: number;
  parentPid: number;
  processName: string;
  executablePath?: string;
  commandLine?: string;
  workingDir: string;
  projectRoot: string;
  projectName: string;
  stack: string;
  category: Category;
  memoryBytes: number;
  startedAt?: string;
  savedProjectId?: string;
  managedByApp: boolean;
  tunnels: TunnelBadge[];
  hasConflict: boolean;
  conflictPeers?: ConflictPeer[];
}

export interface SavedProject {
  id?: string;
  name: string;
  workingDir: string;
  command: string;
  port: number;
  autoTunnel: 'none' | 'quick' | 'zerotrust';
  tunnelHostname?: string;
  tunnelPath?: string;
  env?: Record<string, string>;
  createdAt?: string;
}

export interface SavedProjectStatus extends SavedProject {
  id: string;
  runState: 'stopped' | 'running_managed' | 'running_external' | 'error';
  activePid?: number;
  activePort?: number;
  startedAt?: string;
  lastError?: string;
  tunnels: TunnelBadge[];
  logStreamId: string;
}

export interface ConnectorInstance {
  pid: number;
  metricsPort: number;
  kind: 'zerotrust' | 'quick' | 'unknown';
  managed: boolean;
  ready: boolean;
  readyConnections: number;
  connectorId?: string;
  configVersion?: number;
  totalRequests: number;
  requestErrors: number;
  activeRequests: number;
}

export interface EnrichedRoute {
  id: string;
  kind: 'zerotrust' | 'quick';
  hostname: string;
  path?: string;
  publicUrl: string;
  service: string;
  targetPort: number;
  originOnline: boolean;
  connectorPid: number;
  managed: boolean;
  status: 'online' | 'offline_origin' | 'starting';
  projectName?: string;
  workingDir?: string;
  stack?: string;
}

export interface SafeTelegramView {
  enabled: boolean;
  hasBotToken: boolean;
  chatId?: string;
  alertOnPortConflict: boolean;
  alertOnOfflineOrigin: boolean;
  alertOnRecovery: boolean;
  lastAlertAt?: string;
  lastAlertError?: string;
}

export interface SafeSettingsView {
  daemonPort: number;
  hasApiToken: boolean;
  accountId?: string;
  accountName?: string;
  tunnelId?: string;
  tunnelName?: string;
  defaultZone?: string;
  autostartEnabled: boolean;
  telegram: SafeTelegramView;
}

export interface SnapshotStats {
  devPorts: number;
  activeTunnels: number;
  conflictPorts: number;
  offlineRoutes: number;
}

export interface SystemSnapshot {
  generatedAt: string;
  ports: PortEntry[];
  projects: SavedProjectStatus[];
  connectors: ConnectorInstance[];
  routes: EnrichedRoute[];
  settings: SafeSettingsView;
  stats: SnapshotStats;
}

export interface DiscoverySummary {
  accounts: { id: string; name: string }[];
  tunnels: { id: string; name: string; status: string }[];
  zones: { id: string; name: string }[];
  suggestedAccountId?: string;
  suggestedTunnelId?: string;
  matchedLocalService: boolean;
}

export interface WorkspaceCandidate {
  name: string;
  workingDir: string;
  command: string;
  stack: string;
}

export interface LogLine {
  ts: string;
  text: string;
}

export type MechanismKind =
  | 'watchdog_process'
  | 'target_process'
  | 'startup_file'
  | 'scheduled_task'
  | 'registry_run';

export interface PersistenceItem {
  id: string;
  kind: MechanismKind;
  name: string;
  location: string;
  command: string;
  detail?: string;
  pid?: number;
  taskFull?: string;
  filePath?: string;
  regHive?: string;
  regValue?: string;
  matchReason?: string;
  actionLabel: string;
}

export interface TargetQuery {
  port: number;
  pid: number;
  workingDir: string;
  projectRoot: string;
  projectName: string;
  hostnames?: string[];
}

export interface EradicateActionResult {
  id: string;
  name: string;
  success: boolean;
  needsAdmin?: boolean;
  message: string;
}

