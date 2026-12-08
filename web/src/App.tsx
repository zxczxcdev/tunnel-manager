import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { Bookmark, Globe, Layers, Loader2, ShieldOff, X } from 'lucide-react';
import { api } from './api/client';
import { EradicateModal } from './components/EradicateModal';
import { HeaderStats } from './components/HeaderStats';
import { LivePortsTable } from './components/LivePortsTable';
import { LogDrawer } from './components/LogDrawer';
import { SavedProjectsView } from './components/SavedProjectsView';
import { SettingsModal } from './components/SettingsModal';
import { StartupWatchdogsView } from './components/StartupWatchdogsView';
import { TunnelsView } from './components/TunnelsView';
import type { EnrichedRoute, PortEntry, SavedProject, SavedProjectStatus, SystemSnapshot } from './types';

type ActiveTab = 'ports' | 'projects' | 'tunnels' | 'autostarts';

export const App: React.FC = () => {
  const [snapshot, setSnapshot] = useState<SystemSnapshot | null>(null);
  const [connectedSSE, setConnectedSSE] = useState(false);
  const [activeTab, setActiveTab] = useState<ActiveTab>('ports');
  const [searchQuery, setSearchQuery] = useState('');
  const [busyPort, setBusyPort] = useState<number | null>(null);
  const [busyProjectId, setBusyProjectId] = useState<string | null>(null);
  const [banner, setBanner] = useState<{ kind: 'error' | 'success'; text: string } | null>(null);

  const [settingsOpen, setSettingsOpen] = useState(false);
  const [logTarget, setLogTarget] = useState<{ streamId: string; title: string } | null>(null);
  const [qrModal, setQrModal] = useState<{ url: string; title: string } | null>(null);
  const [editingProject, setEditingProject] = useState<SavedProject | null>(null);
  const [eradicateTarget, setEradicateTarget] = useState<PortEntry | null>(null);
  const [routeModal, setRouteModal] = useState<{
    hostname: string;
    path: string;
    port: number;
  } | null>(null);
  const [savingModal, setSavingModal] = useState(false);

  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const showNotice = useCallback((kind: 'error' | 'success', text: string) => {
    setBanner({ kind, text });
    if (kind === 'success') {
      setTimeout(() => setBanner((prev) => (prev?.text === text ? null : prev)), 4000);
    }
  }, []);

  const refreshManual = useCallback(async () => {
    try {
      const snap = await api.getSnapshot();
      setSnapshot(snap);
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    }
  }, [showNotice]);

  // Connect live SSE stream
  useEffect(() => {
    refreshManual();
    const es = new EventSource('/api/events');
    es.addEventListener('snapshot', (ev) => {
      try {
        const data = JSON.parse((ev as MessageEvent).data) as SystemSnapshot;
        setSnapshot(data);
        setConnectedSSE(true);
      } catch {
        // ignore parse error
      }
    });
    es.onerror = () => setConnectedSSE(false);
    return () => es.close();
  }, [refreshManual]);

  // Ctrl+K shortcut for instant search
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        searchInputRef.current?.focus();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const filteredPorts = useMemo(() => {
    if (!snapshot) return [];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return snapshot.ports;
    return snapshot.ports.filter(
      (p) =>
        String(p.port).includes(q) ||
        p.projectName.toLowerCase().includes(q) ||
        p.workingDir.toLowerCase().includes(q) ||
        p.stack.toLowerCase().includes(q) ||
        p.processName.toLowerCase().includes(q) ||
        p.tunnels.some((t) => t.publicUrl.toLowerCase().includes(q))
    );
  }, [snapshot, searchQuery]);

  const filteredProjects = useMemo(() => {
    if (!snapshot) return [];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return snapshot.projects;
    return snapshot.projects.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.workingDir.toLowerCase().includes(q) ||
        String(p.port).includes(q)
    );
  }, [snapshot, searchQuery]);

  const filteredRoutes = useMemo(() => {
    if (!snapshot) return [];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return snapshot.routes;
    return snapshot.routes.filter(
      (r) =>
        r.publicUrl.toLowerCase().includes(q) ||
        String(r.targetPort).includes(q) ||
        (r.projectName ?? '').toLowerCase().includes(q) ||
        (r.workingDir ?? '').toLowerCase().includes(q)
    );
  }, [snapshot, searchQuery]);

  const handleStartQuickTunnel = async (port: number) => {
    setBusyPort(port);
    try {
      const res = await api.startQuickTunnel(port);
      if (res.publicUrl) {
        showNotice('success', `Quick Tunnel Port :${port} đã sẵn sàng: ${res.publicUrl}`);
      }
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setBusyPort(null);
    }
  };

  const handleStopQuickTunnel = async (port: number) => {
    setBusyPort(port);
    try {
      await api.stopQuickTunnel(port);
      showNotice('success', `Đã tắt Quick Tunnel trên port :${port}`);
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setBusyPort(null);
    }
  };

  const handleKillPort = async (entry: PortEntry) => {
    const ok = window.confirm(
      `Bạn có chắc muốn dừng tiến trình giữ Port :${entry.port}?\n\n` +
        `• Dự án: ${entry.projectName}\n` +
        `• Thư mục: ${entry.workingDir || '(không rõ)'}\n` +
        `• PID: ${entry.pid} (${entry.processName})`
    );
    if (!ok) return;
    try {
      await api.killPort(entry.port, entry.pid);
      showNotice('success', `Đã dừng PID ${entry.pid} trên port :${entry.port}`);
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    }
  };

  const handleAssignDomain = (entry?: PortEntry) => {
    if (!snapshot?.settings.hasApiToken || !snapshot?.settings.tunnelId) {
      showNotice(
        'error',
        'Hãy kết nối Cloudflare API Token trong phần Cài đặt trước khi thêm Subdomain Zero Trust.'
      );
      setSettingsOpen(true);
      return;
    }
    const zoneSuffix = snapshot.settings.defaultZone ? `.${snapshot.settings.defaultZone}` : '.example.com';
    const slug = entry
      ? entry.projectName
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, '-')
          .replace(/^-|-$/g, '')
      : 'app';
    setRouteModal({
      hostname: `${slug || 'app'}${zoneSuffix}`,
      path: '',
      port: entry?.port ?? 3000,
    });
  };

  const handleSaveProjectSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingProject) return;
    setSavingModal(true);
    try {
      await api.saveProject(editingProject);
      setEditingProject(null);
      showNotice('success', `Đã lưu dự án "${editingProject.name}"`);
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setSavingModal(false);
    }
  };

  const handleSaveRouteSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!routeModal) return;
    setSavingModal(true);
    try {
      await api.upsertZeroTrustRoute({
        hostname: routeModal.hostname,
        path: routeModal.path,
        port: routeModal.port,
      });
      setRouteModal(null);
      showNotice(
        'success',
        `Đã trỏ https://${routeModal.hostname} -> localhost:${routeModal.port} (tự động đồng bộ DNS)`
      );
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setSavingModal(false);
    }
  };

  const handleDeleteZTRoute = async (route: EnrichedRoute) => {
    const ok = window.confirm(
      `Xóa domain Zero Trust ${route.publicUrl}${route.path ? ` (${route.path})` : ''} khỏi Cloudflare Tunnel?`
    );
    if (!ok) return;
    try {
      await api.deleteZeroTrustRoute(route.hostname, route.path ?? '', true);
      showNotice('success', `Đã xóa domain ${route.hostname}`);
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    }
  };

  const handleStartSavedProject = async (id: string) => {
    setBusyProjectId(id);
    try {
      await api.startProject(id);
      showNotice('success', 'Đã khởi chạy dự án');
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setBusyProjectId(null);
    }
  };

  const handleStopSavedProject = async (p: SavedProjectStatus) => {
    setBusyProjectId(p.id);
    try {
      await api.stopProject(p.id, p.activePid ?? 0);
      showNotice('success', `Đã dừng dự án "${p.name}"`);
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setBusyProjectId(null);
    }
  };

  const handleDeleteSavedProject = async (id: string, name: string) => {
    if (!window.confirm(`Bỏ lưu dự án "${name}" khỏi danh sách?`)) return;
    try {
      await api.deleteProject(id);
      await refreshManual();
    } catch (err) {
      showNotice('error', err instanceof Error ? err.message : String(err));
    }
  };

  if (!snapshot) {
    return (
      <div className="min-h-screen bg-[#0F172A] text-slate-200 flex items-center justify-center gap-2.5">
        <Loader2 className="w-5 h-5 animate-spin text-orange-400" />
        <span className="text-sm font-medium">Đang quét Port, Thư mục dự án &amp; Cloudflare Tunnels...</span>
      </div>
    );
  }

  const lastUpdated = new Date(snapshot.generatedAt).toLocaleTimeString('vi-VN');

  return (
    <div className="min-h-screen bg-[#0F172A] text-slate-100 pb-12">
      <HeaderStats
        stats={snapshot.stats}
        connectors={snapshot.connectors}
        telegram={snapshot.settings.telegram}
        connectedSSE={connectedSSE}
        lastUpdated={lastUpdated}
        searchQuery={searchQuery}
        onSearchChange={setSearchQuery}
        searchInputRef={searchInputRef}
        onRefresh={refreshManual}
        onOpenSettings={() => setSettingsOpen(true)}
      />

      <main className="max-w-[1480px] mx-auto px-4 sm:px-6 pt-4 space-y-4">
        {banner && (
          <div
            className={`rounded-xl px-4 py-3 text-sm flex items-center justify-between border ${
              banner.kind === 'error'
                ? 'bg-red-950/50 border-red-500/40 text-red-200'
                : 'bg-emerald-950/50 border-emerald-500/40 text-emerald-200'
            }`}
          >
            <span>{banner.text}</span>
            <button
              type="button"
              onClick={() => setBanner(null)}
              aria-label="Đóng thông báo"
              className="cursor-pointer p-1 hover:opacity-80"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        )}

        {/* Primary navigation tabs */}
        <div className="flex items-center gap-2 border-b border-slate-800 pb-3">
          <button
            type="button"
            onClick={() => setActiveTab('ports')}
            className={`cursor-pointer inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-semibold transition-colors ${
              activeTab === 'ports'
                ? 'bg-slate-100 text-slate-950'
                : 'bg-[#1B2336] text-slate-300 hover:bg-slate-800 border border-slate-800'
            }`}
          >
            <Layers className="w-4 h-4" aria-hidden="true" />
            <span>Port &amp; Dự Án Đang Chạy</span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab('projects')}
            className={`cursor-pointer inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-semibold transition-colors ${
              activeTab === 'projects'
                ? 'bg-slate-100 text-slate-950'
                : 'bg-[#1B2336] text-slate-300 hover:bg-slate-800 border border-slate-800'
            }`}
          >
            <Bookmark className="w-4 h-4" aria-hidden="true" />
            <span>Dự Án Đã Lưu ({snapshot.projects.length})</span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab('tunnels')}
            className={`cursor-pointer inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-semibold transition-colors ${
              activeTab === 'tunnels'
                ? 'bg-slate-100 text-slate-950'
                : 'bg-[#1B2336] text-slate-300 hover:bg-slate-800 border border-slate-800'
            }`}
          >
            <Globe className="w-4 h-4" aria-hidden="true" />
            <span>Cloudflare Tunnels ({snapshot.routes.length})</span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab('autostarts')}
            className={`cursor-pointer inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-semibold transition-colors ${
              activeTab === 'autostarts'
                ? 'bg-slate-100 text-slate-950'
                : 'bg-[#1B2336] text-slate-300 hover:bg-slate-800 border border-slate-800'
            }`}
          >
            <ShieldOff className="w-4 h-4 text-orange-400" aria-hidden="true" />
            <span>Tự Khởi Chạy &amp; Watchdogs</span>
          </button>
        </div>

        {activeTab === 'ports' && (
          <LivePortsTable
            ports={filteredPorts}
            busyPort={busyPort}
            onStartQuickTunnel={handleStartQuickTunnel}
            onStopQuickTunnel={handleStopQuickTunnel}
            onAssignDomain={(entry) => handleAssignDomain(entry)}
            onPinProject={(entry) =>
              setEditingProject({
                id: entry.savedProjectId,
                name: entry.projectName,
                workingDir: entry.workingDir || entry.projectRoot,
                command: entry.commandLine ?? '',
                port: entry.port,
                autoTunnel: entry.tunnels.some((t) => t.kind === 'quick') ? 'quick' : 'none',
              })
            }
            onKillPort={handleKillPort}
            onEradicateProject={(entry) => setEradicateTarget(entry)}
            onOpenOS={(action, path) =>
              api.openInOS(action, path).catch((err) => showNotice('error', String(err)))
            }
            onShowQR={(url, title) => setQrModal({ url, title })}
          />
        )}

        {activeTab === 'projects' && (
          <SavedProjectsView
            projects={filteredProjects}
            busyId={busyProjectId}
            onStart={handleStartSavedProject}
            onStop={handleStopSavedProject}
            onEdit={(p) => setEditingProject({ ...p })}
            onNew={() =>
              setEditingProject({
                name: '',
                workingDir: '',
                command: 'npm run dev',
                port: 3000,
                autoTunnel: 'none',
              })
            }
            onDelete={handleDeleteSavedProject}
            onViewLogs={(streamId, title) => setLogTarget({ streamId, title })}
            onOpenExplorer={(dir) =>
              api.openInOS('explorer', dir).catch((err) => showNotice('error', String(err)))
            }
          />
        )}

        {activeTab === 'tunnels' && (
          <TunnelsView
            connectors={snapshot.connectors}
            routes={filteredRoutes}
            settings={snapshot.settings}
            onAddZTRoute={() => handleAssignDomain(undefined)}
            onDeleteZTRoute={handleDeleteZTRoute}
            onStopQuickTunnel={handleStopQuickTunnel}
            onOpenSettings={() => setSettingsOpen(true)}
            onOpenExplorer={(dir) =>
              api.openInOS('explorer', dir).catch((err) => showNotice('error', String(err)))
            }
            onShowQR={(url, title) => setQrModal({ url, title })}
            onViewTunnelLog={(streamId, title) => setLogTarget({ streamId, title })}
          />
        )}

        {activeTab === 'autostarts' && (
          <StartupWatchdogsView
            searchQuery={searchQuery}
            onNotice={showNotice}
            onChanged={refreshManual}
          />
        )}
      </main>

      {/* Save/Edit Project Modal */}
      {editingProject && (
        <div
          className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-xs flex items-center justify-center p-4"
          role="dialog"
          aria-modal="true"
        >
          <div className="w-full max-w-lg rounded-2xl bg-[#1B2336] border border-slate-700 shadow-2xl overflow-hidden">
            <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between bg-slate-900/70">
              <h2 className="text-base font-bold text-slate-100">
                {editingProject.id ? 'Chỉnh sửa Dự Án' : 'Lưu Dự Án vào Tunnel Manager'}
              </h2>
              <button
                type="button"
                onClick={() => setEditingProject(null)}
                className="cursor-pointer p-1.5 rounded-lg hover:bg-slate-800 text-slate-400"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <form onSubmit={handleSaveProjectSubmit} className="p-5 space-y-3.5 text-sm">
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">Tên dự án</label>
                <input
                  required
                  type="text"
                  value={editingProject.name}
                  onChange={(e) => setEditingProject({ ...editingProject, name: e.target.value })}
                  placeholder="VD: E-Commerce Frontend"
                  className="w-full px-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Thư mục dự án (Working Directory)
                </label>
                <input
                  required
                  type="text"
                  value={editingProject.workingDir}
                  onChange={(e) =>
                    setEditingProject({ ...editingProject, workingDir: e.target.value })
                  }
                  placeholder="VD: D:\Projects\my-webapp"
                  className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                />
              </div>
              <div className="grid grid-cols-3 gap-3">
                <div className="col-span-2">
                  <label className="block text-xs font-medium text-slate-300 mb-1">
                    Lệnh khởi chạy (Start Command)
                  </label>
                  <input
                    type="text"
                    value={editingProject.command}
                    onChange={(e) =>
                      setEditingProject({ ...editingProject, command: e.target.value })
                    }
                    placeholder="npm run dev"
                    className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-300 mb-1">Port</label>
                  <input
                    type="number"
                    min={0}
                    max={65535}
                    value={editingProject.port}
                    onChange={(e) =>
                      setEditingProject({ ...editingProject, port: Number(e.target.value) || 0 })
                    }
                    className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                  />
                </div>
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Tự động mở Cloudflare Tunnel khi bấm Chạy Dự Án
                </label>
                <select
                  value={editingProject.autoTunnel}
                  onChange={(e) =>
                    setEditingProject({
                      ...editingProject,
                      autoTunnel: e.target.value as 'none' | 'quick' | 'zerotrust',
                    })
                  }
                  className="w-full px-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                >
                  <option value="none">Không tự bật Tunnel</option>
                  <option value="quick">Tự động bật Quick Tunnel (*.trycloudflare.com)</option>
                  <option value="zerotrust">Gắn với Subdomain Zero Trust cố định</option>
                </select>
              </div>
              {editingProject.autoTunnel === 'zerotrust' && (
                <div>
                  <label className="block text-xs font-medium text-slate-300 mb-1">
                    Zero Trust Hostname
                  </label>
                  <input
                    type="text"
                    value={editingProject.tunnelHostname ?? ''}
                    onChange={(e) =>
                      setEditingProject({ ...editingProject, tunnelHostname: e.target.value })
                    }
                    placeholder="demo.example.com"
                    className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                  />
                </div>
              )}

              <div className="pt-2 flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setEditingProject(null)}
                  className="cursor-pointer px-4 py-2 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200"
                >
                  Hủy
                </button>
                <button
                  type="submit"
                  disabled={savingModal}
                  className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-xs font-semibold bg-orange-500 hover:bg-orange-400 text-slate-950 disabled:opacity-50"
                >
                  {savingModal && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                  <span>Lưu Dự Án</span>
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Add Zero Trust Domain Modal */}
      {routeModal && (
        <div
          className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-xs flex items-center justify-center p-4"
          role="dialog"
          aria-modal="true"
        >
          <div className="w-full max-w-md rounded-2xl bg-[#1B2336] border border-slate-700 shadow-2xl overflow-hidden">
            <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between bg-slate-900/70">
              <h2 className="text-base font-bold text-slate-100">Gắn Subdomain Zero Trust Mới</h2>
              <button
                type="button"
                onClick={() => setRouteModal(null)}
                className="cursor-pointer p-1.5 rounded-lg hover:bg-slate-800 text-slate-400"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <form onSubmit={handleSaveRouteSubmit} className="p-5 space-y-3.5 text-sm">
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Tên miền đầy đủ (Tự tạo CNAME DNS trên Cloudflare)
                </label>
                <input
                  required
                  type="text"
                  value={routeModal.hostname}
                  onChange={(e) => setRouteModal({ ...routeModal, hostname: e.target.value })}
                  placeholder="app.example.com"
                  className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium text-slate-300 mb-1">
                    Local Port
                  </label>
                  <input
                    required
                    type="number"
                    min={1}
                    max={65535}
                    value={routeModal.port}
                    onChange={(e) =>
                      setRouteModal({ ...routeModal, port: Number(e.target.value) || 0 })
                    }
                    className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-slate-300 mb-1">
                    Path Regex (Tùy chọn)
                  </label>
                  <input
                    type="text"
                    value={routeModal.path}
                    onChange={(e) => setRouteModal({ ...routeModal, path: e.target.value })}
                    placeholder="VD: ^/api (để trống = tất cả)"
                    className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                  />
                </div>
              </div>

              <div className="pt-2 flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setRouteModal(null)}
                  className="cursor-pointer px-4 py-2 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200"
                >
                  Hủy
                </button>
                <button
                  type="submit"
                  disabled={savingModal}
                  className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-xs font-semibold bg-emerald-500 hover:bg-emerald-400 text-slate-950 disabled:opacity-50"
                >
                  {savingModal && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                  <span>Tạo Subdomain</span>
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* QR Code Modal */}
      {qrModal && (
        <div
          className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-xs flex items-center justify-center p-4"
          onClick={() => setQrModal(null)}
          role="dialog"
          aria-modal="true"
        >
          <div
            className="rounded-2xl bg-[#1B2336] border border-slate-700 p-6 max-w-xs w-full text-center space-y-4 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-slate-100 truncate">{qrModal.title}</h3>
              <button
                type="button"
                onClick={() => setQrModal(null)}
                className="cursor-pointer p-1 rounded hover:bg-slate-800 text-slate-400"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="bg-white p-4 rounded-xl inline-block mx-auto">
              <QRCodeSVG value={qrModal.url} size={196} />
            </div>
            <a
              href={qrModal.url}
              target="_blank"
              rel="noreferrer"
              className="block font-mono text-xs text-orange-300 hover:underline break-all"
            >
              {qrModal.url}
            </a>
          </div>
        </div>
      )}

      <SettingsModal
        open={settingsOpen}
        settings={snapshot.settings}
        onClose={() => setSettingsOpen(false)}
        onSaved={refreshManual}
      />

      <LogDrawer
        streamId={logTarget?.streamId ?? null}
        title={logTarget?.title ?? ''}
        onClose={() => setLogTarget(null)}
      />

      <EradicateModal
        entry={eradicateTarget}
        onClose={() => setEradicateTarget(null)}
        onCompleted={refreshManual}
      />
    </div>
  );
};
