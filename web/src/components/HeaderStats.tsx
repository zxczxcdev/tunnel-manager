import React from 'react';
import {
  Activity,
  AlertTriangle,
  Bell,
  CloudOff,
  Globe,
  RefreshCw,
  Search,
  Server,
  Settings,
  ShieldCheck,
} from 'lucide-react';
import type { ConnectorInstance, SafeTelegramView, SnapshotStats } from '../types';

interface HeaderStatsProps {
  stats: SnapshotStats;
  connectors: ConnectorInstance[];
  telegram?: SafeTelegramView;
  connectedSSE: boolean;
  lastUpdated: string;
  searchQuery: string;
  onSearchChange: (v: string) => void;
  searchInputRef: React.RefObject<HTMLInputElement | null>;
  onRefresh: () => void;
  onOpenSettings: () => void;
}

export const HeaderStats: React.FC<HeaderStatsProps> = ({
  stats,
  connectors,
  telegram,
  connectedSSE,
  lastUpdated,
  searchQuery,
  onSearchChange,
  searchInputRef,
  onRefresh,
  onOpenSettings,
}) => {
  const ztConn = connectors.find((c) => c.kind === 'zerotrust');

  return (
    <header className="border-b border-slate-800 bg-slate-900/80 backdrop-blur-md sticky top-0 z-30">
      <div className="max-w-[1480px] mx-auto px-4 sm:px-6 py-3.5 flex flex-col gap-3.5">
        {/* Top bar */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div className="w-9 h-9 rounded-lg bg-gradient-to-br from-orange-500 to-amber-600 flex items-center justify-center shadow-lg shadow-orange-950/50">
              <Globe className="w-5 h-5 text-slate-950" aria-hidden="true" />
            </div>
            <div>
              <div className="flex items-center gap-2.5">
                <h1 className="text-base sm:text-lg font-bold tracking-tight text-slate-50">
                  Tunnel Manager
                </h1>
                <span
                  className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[11px] font-medium border ${
                    connectedSSE
                      ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/30'
                      : 'bg-amber-500/10 text-amber-400 border-amber-500/30'
                  }`}
                >
                  <span
                    className={`w-1.5 h-1.5 rounded-full ${
                      connectedSSE ? 'bg-emerald-400 animate-pulse motion-reduce:animate-none' : 'bg-amber-400'
                    }`}
                  />
                  {connectedSSE ? 'Realtime' : 'Reconnecting'}
                </span>
              </div>
              <p className="text-xs text-slate-400">
                Quản lý tập trung Port, Thư mục dự án &amp; Cloudflare Tunnels · Cập nhật {lastUpdated}
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2.5 flex-1 sm:flex-initial justify-end">
            <div className="relative w-full sm:w-72 md:w-80">
              <Search
                className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none"
                aria-hidden="true"
              />
              <input
                ref={searchInputRef}
                type="search"
                value={searchQuery}
                onChange={(e) => onSearchChange(e.target.value)}
                placeholder="Tìm port, thư mục, dự án, domain... (Ctrl+K)"
                aria-label="Tìm kiếm port, dự án, thư mục hoặc domain"
                className="w-full pl-9 pr-3 py-1.5 text-sm rounded-lg bg-slate-950/90 border border-slate-700/80 text-slate-100 placeholder:text-slate-500 focus:outline-none focus:ring-2 focus:ring-orange-500/60 focus:border-orange-500"
              />
            </div>

            <button
              type="button"
              onClick={onRefresh}
              title="Làm mới ngay"
              aria-label="Làm mới dữ liệu"
              className="cursor-pointer p-2 rounded-lg bg-slate-800/90 hover:bg-slate-700 text-slate-200 border border-slate-700 transition-colors focus:outline-none focus:ring-2 focus:ring-orange-500"
            >
              <RefreshCw className="w-4 h-4" aria-hidden="true" />
            </button>

            <button
              type="button"
              onClick={onOpenSettings}
              title={
                telegram?.enabled
                  ? 'Cài đặt (Cảnh báo Telegram đang BẬT)'
                  : 'Cài đặt Hệ thống & Bot Telegram'
              }
              className="cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800/90 hover:bg-slate-700 text-slate-200 text-sm font-medium border border-slate-700 transition-colors focus:outline-none focus:ring-2 focus:ring-orange-500"
            >
              {telegram?.enabled ? (
                <Bell
                  className={`w-4 h-4 ${telegram.lastAlertError ? 'text-red-400' : 'text-emerald-400'}`}
                  aria-hidden="true"
                />
              ) : (
                <Settings className="w-4 h-4" aria-hidden="true" />
              )}
              <span className="hidden sm:inline">Cài đặt</span>
            </button>
          </div>
        </div>

        {/* Metrics cards */}
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-2.5">
          <div className="rounded-xl bg-[#1B2336] border border-slate-800 px-3.5 py-2.5 flex items-center justify-between">
            <div>
              <p className="text-xs font-medium text-slate-400">Dev Ports Đang Mở</p>
              <p className="text-xl font-bold text-slate-50 font-mono mt-0.5">{stats.devPorts}</p>
            </div>
            <div className="p-2 rounded-lg bg-sky-500/10 text-sky-400 border border-sky-500/20">
              <Server className="w-4 h-4" aria-hidden="true" />
            </div>
          </div>

          <div className="rounded-xl bg-[#1B2336] border border-slate-800 px-3.5 py-2.5 flex items-center justify-between">
            <div>
              <p className="text-xs font-medium text-slate-400">Public Tunnels &amp; Domains</p>
              <p className="text-xl font-bold text-emerald-400 font-mono mt-0.5">
                {stats.activeTunnels}
              </p>
            </div>
            <div className="p-2 rounded-lg bg-emerald-500/10 text-emerald-400 border border-emerald-500/20">
              <Activity className="w-4 h-4" aria-hidden="true" />
            </div>
          </div>

          <div className="rounded-xl bg-[#1B2336] border border-slate-800 px-3.5 py-2.5 flex items-center justify-between">
            <div className="min-w-0">
              <p className="text-xs font-medium text-slate-400">Zero Trust Service</p>
              {ztConn ? (
                <p className="text-sm font-semibold text-emerald-400 truncate mt-1">
                  Online · {ztConn.readyConnections} kết nối HA (v{ztConn.configVersion ?? 0})
                </p>
              ) : (
                <p className="text-sm font-medium text-slate-400 mt-1">Không phát hiện service</p>
              )}
            </div>
            <div className="p-2 rounded-lg bg-orange-500/10 text-orange-400 border border-orange-500/20 shrink-0">
              <ShieldCheck className="w-4 h-4" aria-hidden="true" />
            </div>
          </div>

          <div
            className={`rounded-xl border px-3.5 py-2.5 flex items-center justify-between ${
              stats.conflictPorts > 0 || stats.offlineRoutes > 0
                ? 'bg-red-950/30 border-red-500/40'
                : 'bg-[#1B2336] border-slate-800'
            }`}
          >
            <div>
              <p className="text-xs font-medium text-slate-400">Cảnh báo Xung đột / Offline</p>
              <div className="flex items-center gap-3 mt-0.5">
                <span
                  className={`text-sm font-bold font-mono ${
                    stats.conflictPorts > 0 ? 'text-red-400' : 'text-slate-300'
                  }`}
                >
                  {stats.conflictPorts} trùng port
                </span>
                <span className="text-slate-600">·</span>
                <span
                  className={`text-sm font-bold font-mono ${
                    stats.offlineRoutes > 0 ? 'text-amber-400' : 'text-slate-300'
                  }`}
                >
                  {stats.offlineRoutes} lỗi 502
                </span>
              </div>
            </div>
            <div
              className={`p-2 rounded-lg border ${
                stats.conflictPorts > 0
                  ? 'bg-red-500/15 text-red-400 border-red-500/30'
                  : stats.offlineRoutes > 0
                    ? 'bg-amber-500/15 text-amber-400 border-amber-500/30'
                    : 'bg-slate-800 text-slate-400 border-slate-700'
              }`}
            >
              {stats.conflictPorts > 0 ? (
                <AlertTriangle className="w-4 h-4" aria-hidden="true" />
              ) : (
                <CloudOff className="w-4 h-4" aria-hidden="true" />
              )}
            </div>
          </div>
        </div>
      </div>
    </header>
  );
};
