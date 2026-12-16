import React from 'react';
import type { AdminStrings } from '../i18n';
import type { Lang } from '../types';

type SettingsTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  rateMarkupBps: string;
  setRateMarkupBps: (v: string) => void;
  rateOverridesText: string;
  setRateOverridesText: (v: string) => void;
  saveRateSettings: () => void;
  previewAmount: string;
  setPreviewAmount: (v: string) => void;
  previewFiat: string;
  setPreviewFiat: (v: string) => void;
  runRatePreview: () => void;
  ratePreview: any;
  tgEnabled: boolean;
  setTgEnabled: (v: boolean) => void;
  hasTgToken: boolean;
  tgBotToken: string;
  setTgBotToken: (v: string) => void;
  tgChatID: string;
  setTgChatID: (v: string) => void;
  tgTesting: boolean;
  saveTelegramSettings: () => void;
  sendTestTelegram: () => void;
  scannerIntervalSec: string;
  setScannerIntervalSec: (v: string) => void;
  scannerIdleIntervalSec: string;
  setScannerIdleIntervalSec: (v: string) => void;
  saveScannerSettings: () => void;
};

export function SettingsTab({
  lang,
  t,
  demoMode,
  rateMarkupBps,
  setRateMarkupBps,
  rateOverridesText,
  setRateOverridesText,
  saveRateSettings,
  previewAmount,
  setPreviewAmount,
  previewFiat,
  setPreviewFiat,
  runRatePreview,
  ratePreview,
  tgEnabled,
  setTgEnabled,
  hasTgToken,
  tgBotToken,
  setTgBotToken,
  tgChatID,
  setTgChatID,
  tgTesting,
  saveTelegramSettings,
  sendTestTelegram,
  scannerIntervalSec,
  setScannerIntervalSec,
  scannerIdleIntervalSec,
  setScannerIdleIntervalSec,
  saveScannerSettings,
}: SettingsTabProps) {
  const bps = parseInt(rateMarkupBps || '0', 10) || 0;
  const sample = (100 * (1 + bps / 10000)).toFixed(2);

  return (
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(360px, 100%), 1fr))', gap: 18 }}>
      <div className="panel">
        <div className="panel-header">
          <div>
            <h3 className="panel-title">{lang === 'zh' ? '法币汇率与加点配置' : 'FX Exchange Rate Controls'}</h3>
            <div className="panel-subtitle">
              {lang === 'zh'
                ? '用于 CNY / EUR 等非法币美元订单自动换算 USDT/USDC，保存后立即热生效'
                : 'Controls live FX markup and fixed overrides for non-USD orders (hot-reloads immediately)'}
            </div>
          </div>
        </div>
        <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="field">
            <label>
              {lang === 'zh' ? '实时汇率加点 (bps，100 = +1.00%，支持 -5000 ~ 5000)' : 'Live FX Markup (bps, 100 = +1.00%)'}
            </label>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
              <input
                className="input mono"
                type="number"
                value={rateMarkupBps}
                onChange={(e) => setRateMarkupBps(e.target.value)}
                style={{ maxWidth: 160 }}
              />
              <span className="badge badge-neutral mono">
                {`${bps >= 0 ? '+' : ''}${(bps / 100).toFixed(2)}%`}
              </span>
              <span className="mono" style={{ fontSize: 12, color: 'var(--muted)' }}>
                {lang === 'zh' ? `示例：$100 → $${sample}` : `e.g. $100 → $${sample}`}
              </span>
            </div>
          </div>
          <div className="field">
            <label>
              {lang === 'zh' ? '固定汇率覆盖（每行一个 CODE=RATE，如 CNY=7.30，留空则走实时汇率）' : 'Fixed Fiat-per-USD Overrides (one per line, e.g. CNY=7.30)'}
            </label>
            <textarea
              className="input mono"
              rows={3}
              style={{ height: 'auto', padding: '8px 10px', fontSize: 12 }}
              value={rateOverridesText}
              onChange={(e) => setRateOverridesText(e.target.value)}
              placeholder={'CNY=7.30\nEUR=0.92'}
            />
          </div>
          <div>
            <button className="btn btn-primary" disabled={demoMode} onClick={saveRateSettings}>
              {lang === 'zh' ? '保存汇率配置' : 'Save FX Settings'}
            </button>
          </div>

          <div style={{ borderTop: '1px solid var(--border)', paddingTop: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div style={{ fontSize: 12.5, fontWeight: 600 }}>
              {lang === 'zh' ? '实时汇率试算（基于当前已保存配置）' : 'Live Rate Preview (Active Config)'}
            </div>
            <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
              <input className="input mono" style={{ width: 110 }} value={previewAmount} onChange={(e) => setPreviewAmount(e.target.value)} placeholder="100" />
              <select className="select" style={{ width: 100 }} value={previewFiat} onChange={(e) => setPreviewFiat(e.target.value)}>
                <option value="CNY">CNY</option>
                <option value="EUR">EUR</option>
                <option value="GBP">GBP</option>
                <option value="HKD">HKD</option>
                <option value="JPY">JPY</option>
              </select>
              <button className="btn btn-secondary btn-sm" onClick={runRatePreview}>
                {lang === 'zh' ? '试算' : 'Calculate'}
              </button>
            </div>
            {ratePreview && (
              <div className="callout callout-success mono" style={{ fontSize: 12 }}>
                <span>
                  {ratePreview.fiat_amount} {ratePreview.fiat_currency} ≈ <strong>{ratePreview.estimated_usd} USDT/USDC</strong> (1 USD ≈ {ratePreview.fiat_per_usd} {ratePreview.fiat_currency})
                </span>
              </div>
            )}
          </div>
        </div>
      </div>

      <div className="panel">
        <div className="panel-header">
          <div>
            <h3 className="panel-title">{lang === 'zh' ? 'Telegram 实时告警通知' : 'Telegram Instant Alerts'}</h3>
            <div className="panel-subtitle">
              {lang === 'zh'
                ? '收款确认、链上重组 (Reorg) 及孤儿入账实时推送到指定群组或个人'
                : 'Instant notifications for confirmed payments, reorgs, and orphan transfers'}
            </div>
          </div>
          <span className={tgEnabled && hasTgToken ? 'badge badge-success' : 'badge badge-neutral'}>
            {tgEnabled && hasTgToken ? t.enabled : t.disabled}
          </span>
        </div>
        <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
            <input type="checkbox" checked={tgEnabled} onChange={(e) => setTgEnabled(e.target.checked)} />
            {lang === 'zh' ? '启用 Telegram 实时告警' : 'Enable Telegram Alerts'}
          </label>
          <div className="field">
            <label>
              Bot Token{' '}
              {hasTgToken
                ? (lang === 'zh' ? '（已 AES-256-GCM 加密存储，留空保持不变）' : '(saved encrypted; leave blank to keep)')
                : '(from @BotFather)'}
            </label>
            <input className="input mono" type="password" value={tgBotToken} onChange={(e) => setTgBotToken(e.target.value)} placeholder="123456:ABC-DEF..." />
          </div>
          <div className="field">
            <label>Chat ID</label>
            <input className="input mono" value={tgChatID} onChange={(e) => setTgChatID(e.target.value)} placeholder="-1001234567890" />
          </div>
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button className="btn btn-primary" disabled={demoMode} onClick={saveTelegramSettings}>
              {lang === 'zh' ? '保存告警配置' : 'Save Alert Settings'}
            </button>
            <button className="btn btn-secondary" disabled={demoMode || tgTesting} onClick={sendTestTelegram}>
              {tgTesting ? (lang === 'zh' ? '发送中...' : 'Sending...') : (lang === 'zh' ? '发送测试消息' : 'Send Test Alert')}
            </button>
          </div>
        </div>
      </div>

      <div className="panel">
        <div className="panel-header">
          <div>
            <h3 className="panel-title">{lang === 'zh' ? '扫块频率与空闲降频' : 'Scanner Polling & Idle Backoff'}</h3>
            <div className="panel-subtitle">
              {lang === 'zh'
                ? '调整有订单时的活跃扫块间隔与无待收款订单时的空闲降频间隔，保存后立即热生效'
                : 'Configure active scan cadence and idle backoff interval when no orders are pending (hot-reloads immediately)'}
            </div>
          </div>
          <span className="badge badge-neutral mono">
            {scannerIntervalSec || '4'}s / {Math.max(parseInt(scannerIdleIntervalSec || '15', 10) || 15, parseInt(scannerIntervalSec || '4', 10) || 4)}s
          </span>
        </div>
        <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="field">
            <label>
              {lang === 'zh'
                ? '活跃扫块间隔（秒，1 ~ 60，存在待收款订单或追块时生效）'
                : 'Active Scan Interval (seconds, 1..60, when orders are pending or catching up)'}
            </label>
            <input className="input mono" type="number" min={1} max={60} value={scannerIntervalSec} onChange={(e) => setScannerIntervalSec(e.target.value)} style={{ maxWidth: 160 }} />
          </div>
          <div className="field">
            <label>
              {lang === 'zh'
                ? '空闲降频间隔（秒，1 ~ 300，无活跃订单且已追平最新块时生效；新订单激活时 0ms 唤醒）'
                : 'Idle Polling Interval (seconds, 1..300, when idle & caught up; wakes in 0ms on new order)'}
            </label>
            <input className="input mono" type="number" min={1} max={300} value={scannerIdleIntervalSec} onChange={(e) => setScannerIdleIntervalSec(e.target.value)} style={{ maxWidth: 160 }} />
          </div>
          <div style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.5 }}>
            {lang === 'zh'
              ? '提示：默认活跃 4 秒 / 空闲 15 秒可节省 70%+ 免费 RPC 额度；若空闲间隔小于活跃间隔，保存时将自动钳制为活跃间隔。'
              : 'Tip: Default 4s active / 15s idle reduces free RPC usage by 70%+. If idle interval is below active interval, it will be clamped to the active interval.'}
          </div>
          <div>
            <button className="btn btn-primary" disabled={demoMode} onClick={saveScannerSettings}>
              {lang === 'zh' ? '保存扫块配置' : 'Save Scanner Settings'}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
