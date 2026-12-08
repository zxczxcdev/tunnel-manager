import React, { useState } from 'react';
import {
  Edit3,
  ExternalLink,
  FolderOpen,
  FolderSearch,
  Globe,
  Loader2,
  Play,
  Plus,
  ScrollText,
  Square,
  Trash2,
} from 'lucide-react';
import { api } from '../api/client';
import type { SavedProject, SavedProjectStatus, WorkspaceCandidate } from '../types';

interface SavedProjectsViewProps {
  projects: SavedProjectStatus[];
  onStart: (id: string) => void;
  onStop: (p: SavedProjectStatus) => void;
  onEdit: (p: SavedProject) => void;
  onNew: () => void;
  onDelete: (id: string, name: string) => void;
  onViewLogs: (streamId: string, title: string) => void;
  onOpenExplorer: (dir: string) => void;
  busyId: string | null;
}

export const SavedProjectsView: React.FC<SavedProjectsViewProps> = ({
  projects,
  onStart,
  onStop,
  onEdit,
  onNew,
  onDelete,
  onViewLogs,
  onOpenExplorer,
  busyId,
}) => {
  const [scanDir, setScanDir] = useState('');
  const [scanning, setScanning] = useState(false);
  const [candidates, setCandidates] = useState<WorkspaceCandidate[] | null>(null);
  const [scanErr, setScanErr] = useState('');

  const handleScan = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!scanDir.trim()) return;
    setScanning(true);
    setScanErr('');
    try {
      const res = await api.scanWorkspace(scanDir.trim());
      setCandidates(res);
    } catch (err) {
      setScanErr(err instanceof Error ? err.message : String(err));
    } finally {
      setScanning(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Toolbar & Workspace Scanner */}
      <div className="rounded-xl bg-[#1B2336] border border-slate-800 p-4 flex flex-col md:flex-row items-stretch md:items-center justify-between gap-3">
        <form onSubmit={handleScan} className="flex-1 flex flex-col sm:flex-row gap-2">
          <div className="relative flex-1">
            <FolderSearch
              className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2"
              aria-hidden="true"
            />
            <input
              type="text"
              value={scanDir}
              onChange={(e) => setScanDir(e.target.value)}
              placeholder="Quét thư mục chứa nhiều dự án (VD: D:\Projects hoặc C:\workspace)..."
              className="w-full pl-9 pr-3 py-2 text-sm rounded-lg bg-slate-950 border border-slate-700 text-slate-100 placeholder:text-slate-500 focus:outline-none focus:ring-2 focus:ring-orange-500"
            />
          </div>
          <button
            type="submit"
            disabled={scanning || !scanDir.trim()}
            className="cursor-pointer inline-flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-lg text-sm font-medium bg-slate-800 hover:bg-slate-700 text-slate-100 border border-slate-700 disabled:opacity-50"
          >
            {scanning ? <Loader2 className="w-4 h-4 animate-spin" /> : <FolderSearch className="w-4 h-4" />}
            <span>Quét Workspace</span>
          </button>
        </form>

        <button
          type="button"
          onClick={onNew}
          className="cursor-pointer inline-flex items-center justify-center gap-1.5 px-4 py-2 rounded-lg text-sm font-semibold bg-orange-500 hover:bg-orange-400 text-slate-950 transition-colors"
        >
          <Plus className="w-4 h-4" aria-hidden="true" />
          <span>Thêm Dự Án Mới</span>
        </button>
      </div>

      {scanErr && (
        <div className="rounded-lg bg-red-950/40 border border-red-500/40 px-4 py-2.5 text-sm text-red-300">
          {scanErr}
        </div>
      )}

      {candidates && (
        <div className="rounded-xl bg-slate-900/90 border border-orange-500/30 p-4 space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-orange-300">
              Tìm thấy {candidates.length} dự án trong {scanDir}
            </h3>
            <button
              type="button"
              onClick={() => setCandidates(null)}
              className="cursor-pointer text-xs text-slate-400 hover:text-slate-200"
            >
              Đóng kết quả
            </button>
          </div>
          {candidates.length === 0 ? (
            <p className="text-xs text-slate-400">
              Không tìm thấy package.json, pyproject.toml hay go.mod nào.
            </p>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
              {candidates.map((c) => (
                <div
                  key={c.workingDir}
                  className="p-3 rounded-lg bg-[#1B2336] border border-slate-800 flex items-center justify-between gap-3"
                >
                  <div className="min-w-0">
                    <div className="font-medium text-sm text-slate-100 truncate">{c.name}</div>
                    <div className="font-mono text-xs text-slate-400 truncate">{c.workingDir}</div>
                    <div className="font-mono text-[11px] text-emerald-400 mt-0.5">
                      {c.command || '(chưa có script mặc định)'}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() =>
                      onEdit({
                        name: c.name,
                        workingDir: c.workingDir,
                        command: c.command,
                        port: 0,
                        autoTunnel: 'none',
                      })
                    }
                    className="cursor-pointer shrink-0 px-2.5 py-1.5 rounded-lg text-xs font-semibold bg-orange-500/20 hover:bg-orange-500/30 text-orange-300 border border-orange-500/30"
                  >
                    + Lưu dự án
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Saved projects cards */}
      {projects.length === 0 ? (
        <div className="rounded-xl bg-[#1B2336] border border-slate-800 p-10 text-center space-y-2">
          <p className="text-slate-200 font-medium">Chưa có dự án nào được ghim</p>
          <p className="text-xs text-slate-400 max-w-lg mx-auto">
            Bạn có thể bấm biểu tượng Ghim ở bất kỳ dòng nào trong bảng Port Đang Chạy để lưu nhanh,
            hoặc quét thư mục Workspace ở thanh phía trên.
          </p>
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-3.5">
          {projects.map((p) => {
            const isRunning =
              p.runState === 'running_managed' || p.runState === 'running_external';
            const isBusy = busyId === p.id;

            return (
              <div
                key={p.id}
                className="rounded-xl bg-[#1B2336] border border-slate-800 p-4 flex flex-col justify-between gap-3 shadow-lg"
              >
                <div className="space-y-2">
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="flex items-center gap-2 flex-wrap">
                        <h3 className="text-base font-bold text-slate-100">{p.name}</h3>
                        {p.port > 0 && (
                          <span className="font-mono text-xs px-2 py-0.5 rounded bg-slate-950 text-sky-300 border border-slate-700">
                            :{p.port}
                          </span>
                        )}
                      </div>
                      <button
                        type="button"
                        onClick={() => onOpenExplorer(p.workingDir)}
                        className="cursor-pointer mt-1 inline-flex items-center gap-1 font-mono text-xs text-slate-400 hover:text-slate-200 text-left break-all"
                      >
                        <FolderOpen className="w-3.5 h-3.5 text-amber-400 shrink-0" />
                        <span>{p.workingDir}</span>
                      </button>
                    </div>

                    <span
                      className={`shrink-0 px-2.5 py-1 rounded-full text-xs font-semibold border ${
                        p.runState === 'running_managed'
                          ? 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30'
                          : p.runState === 'running_external'
                            ? 'bg-sky-500/15 text-sky-300 border-sky-500/30'
                            : p.runState === 'error'
                              ? 'bg-red-500/15 text-red-300 border-red-500/30'
                              : 'bg-slate-800 text-slate-400 border-slate-700'
                      }`}
                    >
                      {p.runState === 'running_managed'
                        ? `Đang chạy (PID ${p.activePid})`
                        : p.runState === 'running_external'
                          ? `Chạy ngoài IDE (PID ${p.activePid})`
                          : p.runState === 'error'
                            ? 'Lỗi khởi chạy'
                            : 'Đang tắt'}
                    </span>
                  </div>

                  {p.command && (
                    <div className="font-mono text-xs text-slate-300 bg-slate-950/80 px-3 py-1.5 rounded-lg border border-slate-800 truncate">
                      $ {p.command}
                    </div>
                  )}

                  {p.lastError && (
                    <div className="text-xs text-red-400 bg-red-950/30 border border-red-500/30 rounded-lg px-2.5 py-1.5">
                      {p.lastError}
                    </div>
                  )}

                  {p.tunnels.length > 0 && (
                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      {p.tunnels.map((t) => (
                        <a
                          key={t.id}
                          href={t.publicUrl}
                          target="_blank"
                          rel="noreferrer"
                          className="cursor-pointer inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg text-xs font-mono bg-emerald-950/40 text-emerald-300 border border-emerald-500/30 hover:border-emerald-400"
                        >
                          <Globe className="w-3.5 h-3.5" aria-hidden="true" />
                          <span>{t.publicUrl}</span>
                          <ExternalLink className="w-3 h-3 opacity-75" aria-hidden="true" />
                        </a>
                      ))}
                    </div>
                  )}
                </div>

                <div className="pt-2 border-t border-slate-800/80 flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    {!isRunning ? (
                      <button
                        type="button"
                        disabled={isBusy || !p.command}
                        onClick={() => onStart(p.id)}
                        className="cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold bg-emerald-500 hover:bg-emerald-400 text-slate-950 transition-colors disabled:opacity-50"
                      >
                        {isBusy ? (
                          <Loader2 className="w-3.5 h-3.5 animate-spin" />
                        ) : (
                          <Play className="w-3.5 h-3.5" />
                        )}
                        <span>Chạy Dự Án</span>
                      </button>
                    ) : (
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => onStop(p)}
                        className="cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold bg-red-500/20 hover:bg-red-500/30 text-red-300 border border-red-500/30 transition-colors disabled:opacity-50"
                      >
                        <Square className="w-3.5 h-3.5" />
                        <span>Dừng</span>
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => onViewLogs(p.logStreamId, p.name)}
                      className="cursor-pointer inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700"
                    >
                      <ScrollText className="w-3.5 h-3.5" />
                      <span>Console Log</span>
                    </button>
                  </div>

                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => onEdit(p)}
                      title="Chỉnh sửa cấu hình dự án"
                      aria-label={`Chỉnh sửa ${p.name}`}
                      className="cursor-pointer p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700"
                    >
                      <Edit3 className="w-3.5 h-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => onDelete(p.id, p.name)}
                      title="Bỏ lưu dự án"
                      aria-label={`Xóa ${p.name}`}
                      className="cursor-pointer p-1.5 rounded-lg bg-slate-800 hover:bg-red-500/20 text-slate-400 hover:text-red-300 border border-slate-700"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
