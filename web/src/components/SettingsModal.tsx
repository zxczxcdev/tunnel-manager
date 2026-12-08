import React, { useState } from 'react';
import { CheckCircle2, KeyRound, Loader2, ShieldCheck, X } from 'lucide-react';
import { api } from '../api/client';
import type { DiscoverySummary, SafeSettingsView } from '../types';

interface SettingsModalProps {
  open: boolean;
  settings: SafeSettingsView;
  onClose: () => void;
  onSaved: () => void;
}

export const SettingsModal: React.FC<SettingsModalProps> = ({
  open,
  settings,
  onClose,
  onSaved,
}) => {
  const [apiToken, setApiToken] = useState('');
  const [accountId, setAccountId] = useState(settings.accountId ?? '');
  const [accountName, setAccountName] = useState(settings.accountName ?? '');
  const [tunnelId, setTunnelId] = useState(settings.tunnelId ?? '');
  const [tunnelName, setTunnelName] = useState(settings.tunnelName ?? '');
  const [defaultZone, setDefaultZone] = useState(settings.defaultZone ?? '');
  const [autostart, setAutostart] = useState(settings.autostartEnabled);

  const [discovery, setDiscovery] = useState<DiscoverySummary | null>(null);
  const [testing, setTesting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');

  if (!open) return null;

  const handleDiscover = async () => {
    setTesting(true);
    setError('');
    setMessage('');
    try {
      const res = await api.discoverZeroTrust(apiToken.trim());
      setDiscovery(res);
      if (res.suggestedAccountId) {
        setAccountId(res.suggestedAccountId);
        const acc = res.accounts.find((a) => a.id === res.suggestedAccountId);
        if (acc) setAccountName(acc.name);
      }
      if (res.suggestedTunnelId) {
        setTunnelId(res.suggestedTunnelId);
        const tun = res.tunnels.find((t) => t.id === res.suggestedTunnelId);
        if (tun) setTunnelName(tun.name);
      }
      if (!defaultZone && res.zones.length > 0) {
        setDefaultZone(res.zones[0].name);
      }
      setMessage(
        res.matchedLocalService
          ? 'Đã kết nối và tự động khớp đúng Zero Trust Tunnel đang chạy trên máy!'
          : 'Kết nối Cloudflare API thành công! Hãy kiểm tra Tunnel bên dưới và bấm Lưu.'
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setTesting(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError('');
    try {
      const payload: {
        apiToken?: string;
        accountId: string;
        accountName: string;
        tunnelId: string;
        tunnelName: string;
        defaultZone: string;
      } = {
        accountId,
        accountName,
        tunnelId,
        tunnelName,
        defaultZone,
      };
      if (apiToken.trim() !== '') {
        payload.apiToken = apiToken.trim();
      }
      await api.saveCloudflareSettings(payload);
      if (autostart !== settings.autostartEnabled) {
        await api.setAutostart(autostart);
      }
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-xs flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-label="Cài đặt hệ thống & Cloudflare API"
    >
      <div className="w-full max-w-lg rounded-2xl bg-[#1B2336] border border-slate-700 shadow-2xl overflow-hidden">
        <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between bg-slate-900/70">
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-5 h-5 text-orange-400" aria-hidden="true" />
            <h2 className="text-base font-bold text-slate-100">Cài đặt Hệ thống &amp; Zero Trust API</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Đóng cài đặt"
            className="cursor-pointer p-1.5 rounded-lg hover:bg-slate-800 text-slate-400 hover:text-slate-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handleSave} className="p-5 space-y-4 text-sm">
          <div className="space-y-1.5">
            <label htmlFor="cf-token" className="block text-xs font-semibold text-slate-300">
              Cloudflare API Token (Mã hóa bảo mật bằng Windows DPAPI)
            </label>
            <div className="flex gap-2">
              <div className="relative flex-1">
                <KeyRound
                  className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2"
                  aria-hidden="true"
                />
                <input
                  id="cf-token"
                  type="password"
                  value={apiToken}
                  onChange={(e) => setApiToken(e.target.value)}
                  placeholder={
                    settings.hasApiToken
                      ? '•••••••••••••••• (Đã lưu — để trống nếu giữ nguyên)'
                      : 'Nhập API Token (Cloudflare Tunnel:Edit + DNS:Edit)'
                  }
                  className="w-full pl-9 pr-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100 focus:outline-none focus:ring-2 focus:ring-orange-500"
                />
              </div>
              <button
                type="button"
                disabled={testing || (!apiToken.trim() && !settings.hasApiToken)}
                onClick={handleDiscover}
                className="cursor-pointer shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-semibold bg-orange-500/20 hover:bg-orange-500/30 text-orange-300 border border-orange-500/30 disabled:opacity-50"
              >
                {testing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>Kiểm tra &amp; Tự nhận diện</span>
              </button>
            </div>
            <p className="text-[11px] text-slate-400">
              Cần quyền Account &rarr; Cloudflare Tunnel:Edit và Zone &rarr; DNS:Edit để thêm/xóa subdomain tự động.
            </p>
          </div>

          {message && (
            <div className="rounded-lg bg-emerald-950/40 border border-emerald-500/40 px-3 py-2 text-xs text-emerald-300 flex items-center gap-2">
              <CheckCircle2 className="w-4 h-4 shrink-0" />
              <span>{message}</span>
            </div>
          )}

          {error && (
            <div className="rounded-lg bg-red-950/40 border border-red-500/40 px-3 py-2 text-xs text-red-300">
              {error}
            </div>
          )}

          {discovery ? (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-slate-400 mb-1">Account</label>
                <select
                  value={accountId}
                  onChange={(e) => {
                    setAccountId(e.target.value);
                    const found = discovery.accounts.find((a) => a.id === e.target.value);
                    if (found) setAccountName(found.name);
                  }}
                  className="w-full px-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                >
                  {discovery.accounts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-400 mb-1">
                  Zero Trust Tunnel
                </label>
                <select
                  value={tunnelId}
                  onChange={(e) => {
                    setTunnelId(e.target.value);
                    const found = discovery.tunnels.find((t) => t.id === e.target.value);
                    if (found) setTunnelName(found.name);
                  }}
                  className="w-full px-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                >
                  {discovery.tunnels.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name} ({t.status})
                    </option>
                  ))}
                </select>
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="block text-xs font-medium text-slate-400 mb-1">Account ID</label>
                <input
                  type="text"
                  value={accountId}
                  onChange={(e) => setAccountId(e.target.value)}
                  placeholder="Tự điền khi bấm Kiểm tra"
                  className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs font-medium text-slate-400 mb-1">Tunnel ID</label>
                <input
                  type="text"
                  value={tunnelId}
                  onChange={(e) => setTunnelId(e.target.value)}
                  placeholder="Tự điền khi bấm Kiểm tra"
                  className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                />
              </div>
            </div>
          )}

          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">
              Domain gốc mặc định (VD: example.com)
            </label>
            <input
              type="text"
              value={defaultZone}
              onChange={(e) => setDefaultZone(e.target.value)}
              placeholder="example.com"
              className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
            />
          </div>

          <label className="cursor-pointer flex items-center justify-between p-3 rounded-xl bg-slate-900/80 border border-slate-800">
            <div>
              <div className="text-xs font-semibold text-slate-200">
                Khởi động Tunnel Manager cùng Windows
              </div>
              <div className="text-[11px] text-slate-400">
                Chạy daemon ngầm tại http://127.0.0.1:{settings.daemonPort} ngay khi đăng nhập
              </div>
            </div>
            <input
              type="checkbox"
              checked={autostart}
              onChange={(e) => setAutostart(e.target.checked)}
              className="w-4 h-4 accent-orange-500 cursor-pointer"
            />
          </label>

          <div className="pt-2 flex items-center justify-end gap-2">
            <button
              type="button"
              onClick={onClose}
              className="cursor-pointer px-4 py-2 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200"
            >
              Hủy
            </button>
            <button
              type="submit"
              disabled={saving}
              className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-xs font-semibold bg-orange-500 hover:bg-orange-400 text-slate-950 disabled:opacity-50"
            >
              {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              <span>Lưu Cài Đặt</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
