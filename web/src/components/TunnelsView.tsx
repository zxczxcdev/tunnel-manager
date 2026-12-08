import React, { useMemo, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  CheckCircle2,
  CloudOff,
  ExternalLink,
  FolderOpen,
  Globe,
  Plus,
  QrCode,
  ScrollText,
  Settings,
  ShieldCheck,
  Trash2,
  XCircle,
} from 'lucide-react';
import type { ConnectorInstance, EnrichedRoute, SafeSettingsView } from '../types';

interface TunnelsViewProps {
  connectors: ConnectorInstance[];
  routes: EnrichedRoute[];
  settings: SafeSettingsView;
  onAddZTRoute: () => void;
  onDeleteZTRoute: (route: EnrichedRoute) => void;
  onStopQuickTunnel: (port: number) => void;
  onOpenSettings: () => void;
  onOpenExplorer: (dir: string) => void;
  onShowQR: (url: string, title: string) => void;
  onViewTunnelLog: (tunnelId: string, title: string) => void;
}

export const TunnelsView: React.FC<TunnelsViewProps> = ({
  connectors,
  routes,
  settings,
  onAddZTRoute,
  onDeleteZTRoute,
  onStopQuickTunnel,
  onOpenSettings,
  onOpenExplorer,
  onShowQR,
  onViewTunnelLog,
}) => {
  const ztRoutes = routes.filter((r) => r.kind === 'zerotrust');
  const quickRoutes = routes.filter((r) => r.kind === 'quick');
  const ztConn = connectors.find((c) => c.kind === 'zerotrust');

  const [sortField, setSortField] = useState<'port' | 'projectName' | 'hostname'>('port');
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('asc');

  const toggleSort = (f: 'port' | 'projectName' | 'hostname') => {
    if (sortField === f) {
      setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'));
    } else {
      setSortField(f);
      setSortDir('asc');
    }
  };

  const renderSortIcon = (f: 'port' | 'projectName' | 'hostname') => {
    if (sortField !== f) return <ArrowUpDown className="w-3.5 h-3.5 opacity-45" aria-hidden="true" />;
    return sortDir === 'asc' ? (
      <ArrowUp className="w-3.5 h-3.5 text-orange-400" aria-hidden="true" />
    ) : (
      <ArrowDown className="w-3.5 h-3.5 text-orange-400" aria-hidden="true" />
    );
  };

  const sortedZtRoutes = useMemo(() => {
    const arr = [...ztRoutes];
    arr.sort((a, b) => {
      let cmp = 0;
      if (sortField === 'projectName') {
        cmp = (a.projectName || '').localeCompare(b.projectName || '', 'vi', {
          sensitivity: 'base',
          numeric: true,
        });
      } else if (sortField === 'hostname') {
        cmp = a.hostname.localeCompare(b.hostname, 'vi', { sensitivity: 'base' });
      } else {
        cmp = a.targetPort - b.targetPort;
      }
      if (cmp === 0) cmp = a.targetPort - b.targetPort;
      return sortDir === 'asc' ? cmp : -cmp;
    });
    return arr;
  }, [ztRoutes, sortField, sortDir]);

  return (
    <div className="space-y-6">
      {/* Zero Trust Named Tunnel Section */}
      <section className="rounded-xl bg-[#1B2336] border border-slate-800 overflow-hidden shadow-lg">
        <div className="p-4 border-b border-slate-800 flex flex-wrap items-center justify-between gap-3 bg-slate-900/50">
          <div className="flex items-center gap-3">
            <div className="p-2 rounded-lg bg-emerald-500/15 text-emerald-400 border border-emerald-500/30">
              <ShieldCheck className="w-5 h-5" aria-hidden="true" />
            </div>
            <div>
              <h2 className="text-base font-bold text-slate-100">
                Cloudflare Zero Trust Named Tunnel
              </h2>
              <p className="text-xs text-slate-400">
                {ztConn
                  ? `PID ${ztConn.pid} (metrics :${ztConn.metricsPort}) · ${ztConn.readyConnections} HA conns · ${ztConn.totalRequests.toLocaleString()} requests (${ztConn.requestErrors} errors)`
                  : 'Chưa phát hiện Windows Service Cloudflared đang chạy'}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2">
            {settings.hasApiToken && settings.tunnelId ? (
              <button
                type="button"
                onClick={onAddZTRoute}
                className="cursor-pointer inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg text-xs font-semibold bg-emerald-500 hover:bg-emerald-400 text-slate-950 transition-colors"
              >
                <Plus className="w-4 h-4" aria-hidden="true" />
                <span>Thêm Subdomain Mới</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={onOpenSettings}
                className="cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-orange-300 border border-orange-500/30"
              >
                <Settings className="w-3.5 h-3.5" aria-hidden="true" />
                <span>Kết nối API Token để Thêm/Xóa Subdomain</span>
              </button>
            )}
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-slate-800 text-[11px] font-semibold uppercase tracking-wider text-slate-400 bg-slate-900/30">
                <th className="py-2.5 px-4">
                  <button
                    type="button"
                    onClick={() => toggleSort('hostname')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 uppercase tracking-wider"
                  >
                    <span>Public Domain &amp; Path</span>
                    {renderSortIcon('hostname')}
                  </button>
                </th>
                <th className="py-2.5 px-4">
                  <button
                    type="button"
                    onClick={() => toggleSort('port')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 uppercase tracking-wider"
                  >
                    <span>Local Service</span>
                    {renderSortIcon('port')}
                  </button>
                </th>
                <th className="py-2.5 px-4">Trạng thái Origin</th>
                <th className="py-2.5 px-4">
                  <button
                    type="button"
                    onClick={() => toggleSort('projectName')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 uppercase tracking-wider"
                  >
                    <span>Dự án &amp; Thư mục đang chạy</span>
                    {renderSortIcon('projectName')}
                  </button>
                </th>
                <th className="py-2.5 px-4 text-right">Thao tác</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80 text-sm">
              {sortedZtRoutes.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-8 text-center text-slate-400 text-xs">
                    Không có route Zero Trust nào đang hoạt động.
                  </td>
                </tr>
              ) : (
                sortedZtRoutes.map((r) => (
                  <tr key={r.id} className="hover:bg-slate-800/40">
                    <td className="py-3 px-4">
                      <div className="flex items-center gap-2">
                        <a
                          href={r.publicUrl}
                          target="_blank"
                          rel="noreferrer"
                          className="cursor-pointer font-mono font-semibold text-emerald-300 hover:underline inline-flex items-center gap-1"
                        >
                          <span>{r.publicUrl}</span>
                          <ExternalLink className="w-3.5 h-3.5 opacity-75" />
                        </a>
                        {r.path && (
                          <span className="font-mono text-xs px-1.5 py-0.5 rounded bg-slate-800 text-slate-300 border border-slate-700">
                            {r.path}
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="py-3 px-4 font-mono text-xs text-slate-300">{r.service}</td>
                    <td className="py-3 px-4">
                      {r.originOnline ? (
                        <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-xs font-medium bg-emerald-500/15 text-emerald-300 border border-emerald-500/30">
                          <CheckCircle2 className="w-3.5 h-3.5" />
                          Online (:{r.targetPort})
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-xs font-medium bg-amber-500/15 text-amber-300 border border-amber-500/30">
                          <CloudOff className="w-3.5 h-3.5" />
                          Offline Origin (:{r.targetPort} tắt)
                        </span>
                      )}
                    </td>
                    <td className="py-3 px-4">
                      {r.workingDir ? (
                        <div>
                          <div className="font-medium text-slate-100 text-xs">{r.projectName}</div>
                          <button
                            type="button"
                            onClick={() => onOpenExplorer(r.workingDir!)}
                            className="cursor-pointer inline-flex items-center gap-1 font-mono text-[11px] text-slate-400 hover:text-slate-200"
                          >
                            <FolderOpen className="w-3 h-3 text-amber-400" />
                            <span>{r.workingDir}</span>
                          </button>
                        </div>
                      ) : (
                        <span className="text-xs text-slate-500">—</span>
                      )}
                    </td>
                    <td className="py-3 px-4 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => onShowQR(r.publicUrl, r.hostname)}
                          title="Mã QR"
                          aria-label={`Mã QR cho ${r.hostname}`}
                          className="cursor-pointer p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700"
                        >
                          <QrCode className="w-3.5 h-3.5" />
                        </button>
                        {settings.hasApiToken && settings.tunnelId && (
                          <button
                            type="button"
                            onClick={() => onDeleteZTRoute(r)}
                            title="Xóa route này khỏi Zero Trust"
                            aria-label={`Xóa route ${r.hostname}`}
                            className="cursor-pointer p-1.5 rounded-lg bg-slate-800 hover:bg-red-500/20 text-slate-400 hover:text-red-300 border border-slate-700"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* Quick Tunnels Section */}
      <section className="rounded-xl bg-[#1B2336] border border-slate-800 overflow-hidden shadow-lg">
        <div className="p-4 border-b border-slate-800 flex items-center justify-between bg-slate-900/50">
          <div className="flex items-center gap-3">
            <div className="p-2 rounded-lg bg-orange-500/15 text-orange-400 border border-orange-500/30">
              <Globe className="w-5 h-5" aria-hidden="true" />
            </div>
            <div>
              <h2 className="text-base font-bold text-slate-100">
                Active Quick Tunnels (*.trycloudflare.com)
              </h2>
              <p className="text-xs text-slate-400">
                Bao gồm cả Quick Tunnel bật từ Dashboard lẫn lệnh cloudflared chạy ngoài terminal
              </p>
            </div>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-slate-800 text-[11px] font-semibold uppercase tracking-wider text-slate-400 bg-slate-900/30">
                <th className="py-2.5 px-4">TryCloudflare URL</th>
                <th className="py-2.5 px-4">Local Port</th>
                <th className="py-2.5 px-4">Dự án &amp; Thư mục</th>
                <th className="py-2.5 px-4">Nguồn chạy</th>
                <th className="py-2.5 px-4 text-right">Thao tác</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80 text-sm">
              {quickRoutes.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-8 text-center text-slate-400 text-xs">
                    Chưa có Quick Tunnel nào đang mở. Bạn có thể bật 1-click ngay ở tab Port Đang Chạy.
                  </td>
                </tr>
              ) : (
                quickRoutes.map((r) => (
                  <tr key={r.id} className="hover:bg-slate-800/40">
                    <td className="py-3 px-4">
                      {r.publicUrl ? (
                        <a
                          href={r.publicUrl}
                          target="_blank"
                          rel="noreferrer"
                          className="cursor-pointer font-mono font-semibold text-orange-300 hover:underline inline-flex items-center gap-1"
                        >
                          <span>{r.publicUrl}</span>
                          <ExternalLink className="w-3.5 h-3.5 opacity-75" />
                        </a>
                      ) : (
                        <span className="text-xs text-amber-300">Đang khởi tạo URL...</span>
                      )}
                    </td>
                    <td className="py-3 px-4 font-mono text-xs text-sky-300">:{r.targetPort}</td>
                    <td className="py-3 px-4">
                      {r.workingDir ? (
                        <div>
                          <div className="font-medium text-slate-100 text-xs">{r.projectName}</div>
                          <div className="font-mono text-[11px] text-slate-400">{r.workingDir}</div>
                        </div>
                      ) : (
                        <span className="text-xs text-slate-500">—</span>
                      )}
                    </td>
                    <td className="py-3 px-4 text-xs text-slate-400">
                      PID {r.connectorPid} · {r.managed ? 'Tunnel Manager' : 'Terminal ngoài'}
                    </td>
                    <td className="py-3 px-4 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        {r.publicUrl && (
                          <button
                            type="button"
                            onClick={() => onShowQR(r.publicUrl, `Port ${r.targetPort}`)}
                            title="Mã QR"
                            className="cursor-pointer p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700"
                          >
                            <QrCode className="w-3.5 h-3.5" />
                          </button>
                        )}
                        {r.managed && (
                          <button
                            type="button"
                            onClick={() => onViewTunnelLog(`tunnel:${r.id}`, `Quick Tunnel :${r.targetPort}`)}
                            title="Xem log cloudflared"
                            className="cursor-pointer p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700"
                          >
                            <ScrollText className="w-3.5 h-3.5" />
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => onStopQuickTunnel(r.targetPort)}
                          title="Dừng Quick Tunnel"
                          className="cursor-pointer p-1.5 rounded-lg bg-red-500/15 hover:bg-red-500/25 text-red-300 border border-red-500/30"
                        >
                          <XCircle className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
};
