import type {
  DiscoverySummary,
  EradicateActionResult,
  PersistenceItem,
  SavedProject,
  SystemSnapshot,
  TargetQuery,
  WorkspaceCandidate,
} from '../types';

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }
  if (!res.ok) {
    const errMsg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${res.status}`;
    throw new Error(errMsg);
  }
  return data as T;
}

export const api = {
  getSnapshot: () => request<SystemSnapshot>('/api/snapshot'),

  killPort: (port: number, pid = 0) =>
    request<{ ok: boolean; killedPids: number[] }>('/api/ports/kill', {
      method: 'POST',
      body: JSON.stringify({ port, pid }),
    }),

  openInOS: (action: 'explorer' | 'vscode' | 'terminal', path: string) =>
    request<{ ok: boolean }>('/api/os/open', {
      method: 'POST',
      body: JSON.stringify({ action, path }),
    }),

  startQuickTunnel: (port: number) =>
    request<{ id: string; publicUrl: string; status: string }>('/api/tunnels/quick', {
      method: 'POST',
      body: JSON.stringify({ port }),
    }),

  stopQuickTunnel: (port: number) =>
    request<{ ok: boolean }>(`/api/tunnels/quick?port=${port}`, {
      method: 'DELETE',
    }),

  discoverZeroTrust: (apiToken: string) =>
    request<DiscoverySummary>('/api/tunnels/zerotrust/discover', {
      method: 'POST',
      body: JSON.stringify({ apiToken }),
    }),

  upsertZeroTrustRoute: (payload: {
    hostname: string;
    path?: string;
    port: number;
    protocol?: string;
  }) =>
    request<{ ok: boolean; dnsCreated: boolean }>('/api/tunnels/zerotrust/routes', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  deleteZeroTrustRoute: (hostname: string, path = '', removeDns = true) =>
    request<{ ok: boolean }>(
      `/api/tunnels/zerotrust/routes?hostname=${encodeURIComponent(hostname)}&path=${encodeURIComponent(path)}&removeDns=${removeDns}`,
      { method: 'DELETE' }
    ),

  saveProject: (proj: SavedProject) =>
    request<SavedProject>('/api/projects', {
      method: 'POST',
      body: JSON.stringify(proj),
    }),

  deleteProject: (id: string) =>
    request<{ ok: boolean }>(`/api/projects?id=${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  startProject: (id: string) =>
    request<{ ok: boolean }>('/api/projects/start', {
      method: 'POST',
      body: JSON.stringify({ id }),
    }),

  stopProject: (id: string, pid = 0) =>
    request<{ ok: boolean }>('/api/projects/stop', {
      method: 'POST',
      body: JSON.stringify({ id, pid }),
    }),

  scanWorkspace: (dir: string) =>
    request<WorkspaceCandidate[]>(`/api/projects/scan?dir=${encodeURIComponent(dir)}`),

  saveCloudflareSettings: (payload: {
    apiToken?: string;
    accountId: string;
    accountName: string;
    tunnelId: string;
    tunnelName: string;
    defaultZone: string;
  }) =>
    request<{ ok: boolean }>('/api/settings/cloudflare', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  setAutostart: (enabled: boolean) =>
    request<{ ok: boolean; enabled: boolean }>('/api/settings/autostart', {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),

  saveTelegramSettings: (payload: {
    enabled: boolean;
    botToken?: string;
    chatId: string;
    alertOnPortConflict: boolean;
    alertOnOfflineOrigin: boolean;
    alertOnRecovery: boolean;
  }) =>
    request<{ ok: boolean }>('/api/settings/telegram', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  testTelegram: (payload: { botToken?: string; chatId?: string }) =>
    request<{ ok: boolean }>('/api/settings/telegram/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listAllPersistence: () => request<PersistenceItem[]>('/api/eradicate/all'),

  scanTargetPersistence: (query: TargetQuery) =>
    request<{ items: PersistenceItem[] }>('/api/eradicate/scan', {
      method: 'POST',
      body: JSON.stringify(query),
    }),

  executeEradicate: (payload: {
    ids: string[];
    target?: TargetQuery;
    removeSavedProjectId?: string;
    elevate?: boolean;
  }) =>
    request<{ results: EradicateActionResult[] }>('/api/eradicate/execute', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
};
