import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { Loader2, RefreshCw, ShieldOff } from 'lucide-react';
import { api } from '../api/client';
import type { MechanismKind, PersistenceItem } from '../types';
import { kindBadge, KindIcon } from './EradicateModal';

interface StartupWatchdogsViewProps {
  searchQuery: string;
  onNotice: (kind: 'error' | 'success', text: string) => void;
  onChanged: () => void;
}

type KindFilter = 'all' | MechanismKind;

export const StartupWatchdogsView: React.FC<StartupWatchdogsViewProps> = ({
  searchQuery,
  onNotice,
  onChanged,
}) => {
  const [items, setItems] = useState<PersistenceItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [kindFilter, setKindFilter] = useState<KindFilter>('all');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api.listAllPersistence();
      setItems(list);
    } catch (err) {
      onNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [onNotice]);

  useEffect(() => {
    load();
  }, [load]);

  const filtered = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return items.filter((it) => {
      if (kindFilter !== 'all' && it.kind !== kindFilter) return false;
      if (!q) return true;
      return (
        it.name.toLowerCase().includes(q) ||
        it.command.toLowerCase().includes(q) ||
        it.location.toLowerCase().includes(q) ||
        (it.detail ?? '').toLowerCase().includes(q)
      );
    });
  }, [items, kindFilter, searchQuery]);

  const handleDisableSingle = async (item: PersistenceItem) => {
    const ok = window.confirm(
      `Bạn có chắc muốn vô hiệu hóa cơ chế tự khởi chạy này?\n\n` +
        `• Loại: ${item.kind}\n` +
        `• Tên: ${item.name}\n` +
        `• Lệnh: ${item.command}\n` +
        `• Hành động: ${item.actionLabel}`
    );
    if (!ok) return;

    setBusyId(item.id);
    try {
      const res = await api.executeEradicate({ ids: [item.id] });
      const first = res.results[0];
      if (first && !first.success) {
        if (first.needsAdmin) {
          const askAdmin = window.confirm(
            `Mục "${item.name}" yêu cầu quyền Administrator để vô hiệu hóa.\n\nBạn có muốn mở hộp thoại Windows UAC để cấp quyền thực thi ngay không?`
          );
          if (askAdmin) {
            const uacRes = await api.executeEradicate({ ids: [item.id], elevate: true });
            const uFirst = uacRes.results[0];
            if (uFirst && !uFirst.success) {
              onNotice('error', uFirst.message);
            } else {
              onNotice('success', uFirst?.message || `Đã vô hiệu hóa ${item.name} (UAC)`);
            }
          } else {
            onNotice('error', first.message);
          }
        } else {
          onNotice('error', first.message);
        }
      } else {
        onNotice('success', first?.message || `Đã vô hiệu hóa ${item.name}`);
      }
      await load();
      onChanged();
    } catch (err) {
      onNotice('error', err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const pills: { id: KindFilter; label: string }[] = [
    { id: 'all', label: `Tất cả (${items.length})` },
    {
      id: 'watchdog_process',
      label: `Watchdog Đang Chạy (${items.filter((i) => i.kind === 'watchdog_process').length})`,
    },
    {
      id: 'startup_file',
      label: `Windows Startup (${items.filter((i) => i.kind === 'startup_file').length})`,
    },
    {
      id: 'scheduled_task',
      label: `Task Scheduler (${items.filter((i) => i.kind === 'scheduled_task').length})`,
    },
    {
      id: 'registry_run',
      label: `Registry Run (${items.filter((i) => i.kind === 'registry_run').length})`,
    },
  ];

  return (
    <div className="space-y-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {pills.map((p) => {
            const active = kindFilter === p.id;
            return (
              <button
                key={p.id}
                type="button"
                onClick={() => setKindFilter(p.id)}
                className={`cursor-pointer px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors ${
                  active
                    ? 'bg-orange-500 text-slate-950 border-orange-400 font-semibold'
                    : 'bg-[#1B2336] text-slate-300 border-slate-800 hover:bg-slate-800'
                }`}
              >
                {p.label}
              </button>
            );
          })}
        </div>

        <button
          type="button"
          onClick={load}
          disabled={loading}
          className="cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          <span>Quét lại toàn máy</span>
        </button>
      </div>

      <div className="rounded-xl bg-[#1B2336] border border-slate-800 overflow-hidden shadow-xl">
        {loading ? (
          <div className="py-14 flex items-center justify-center gap-2 text-slate-300 text-sm">
            <Loader2 className="w-5 h-5 animate-spin text-orange-400" />
            <span>Đang quét Startup Folder, Registry Run, Task Scheduler &amp; Watchdog ngầm...</span>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="border-b border-slate-800 bg-slate-900/70 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                  <th className="py-3 px-4 w-44">Loại cơ chế</th>
                  <th className="py-3 px-4 min-w-[220px]">Tên Task / File / Tiến trình</th>
                  <th className="py-3 px-4 min-w-[380px]">Lệnh chạy &amp; Nội dung Script</th>
                  <th className="py-3 px-4 text-right w-44">Triệt tiêu</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80 text-sm">
                {filtered.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="py-10 text-center text-slate-400 text-xs">
                      Không có mục tự khởi chạy nào khớp với bộ lọc.
                    </td>
                  </tr>
                ) : (
                  filtered.map((it) => {
                    const badge = kindBadge(it.kind);
                    const isBusy = busyId === it.id;
                    return (
                      <tr key={it.id} className="hover:bg-slate-800/40">
                        <td className="py-3 px-4 align-top">
                          <span
                            className={`inline-flex items-center px-2.5 py-0.5 rounded-md text-xs font-semibold border ${badge.cls}`}
                          >
                            {badge.label}
                          </span>
                        </td>
                        <td className="py-3 px-4 align-top">
                          <div className="flex items-center gap-2 font-semibold text-slate-100">
                            <KindIcon kind={it.kind} />
                            <span>{it.name}</span>
                          </div>
                          {it.location && (
                            <div className="font-mono text-[11px] text-slate-400 mt-1 break-all">
                              {it.location}
                            </div>
                          )}
                        </td>
                        <td className="py-3 px-4 align-top space-y-1">
                          <div className="font-mono text-xs text-slate-200 bg-slate-950/75 px-2.5 py-1.5 rounded-lg border border-slate-800 break-all">
                            {it.command}
                          </div>
                          {it.detail && (
                            <div className="text-[11px] text-slate-400 break-all">{it.detail}</div>
                          )}
                        </td>
                        <td className="py-3 px-4 align-top text-right">
                          <button
                            type="button"
                            disabled={isBusy}
                            onClick={() => handleDisableSingle(it)}
                            className="cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold bg-red-500/15 hover:bg-red-500/25 text-red-300 border border-red-500/30 transition-colors disabled:opacity-50"
                          >
                            {isBusy ? (
                              <Loader2 className="w-3.5 h-3.5 animate-spin" />
                            ) : (
                              <ShieldOff className="w-3.5 h-3.5" />
                            )}
                            <span>Vô hiệu hóa</span>
                          </button>
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};
