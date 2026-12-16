import React from 'react';
import { EmptyState, StatusBadge } from '../../lib/ui';
import {
  ChainDot,
  IconAlert,
  IconCheck,
  IconExternal,
  IconReceipt,
  IconShield,
  IconSparkles,
  IconWebhook,
} from '../../icons';
import type { AdminStrings } from '../i18n';
import type { ChainConfigItem, Lang, NavPage, ScannerHealth } from '../types';

type OnboardingStep = {
  id: string;
  title: string;
  desc: string;
  done: boolean;
  onClick: () => void;
};

type OverviewTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  showOnboarding: boolean;
  onboardingSteps: OnboardingStep[];
  onboardingDoneCount: number;
  onDismissOnboarding: () => void;
  orphans: any[];
  degradedScanners: ScannerHealth[];
  failedWebhooksCount: number;
  chainConfigs: ChainConfigItem[];
  scanners: ScannerHealth[];
  scannerLagLimit: (chainID: string) => number;
  kpis: { paidVolume: number; enabledWallets: number };
  ordersTotal: number;
  wallets: any[];
  projects: any[];
  orders: any[];
  setPage: (p: NavPage) => void;
  openEditChain: (c: ChainConfigItem) => void;
  openOrderDrawer: (o: any) => void;
  onOpenTestOrder: () => void;
};

export function OverviewTab({
  lang,
  t,
  demoMode,
  showOnboarding,
  onboardingSteps,
  onboardingDoneCount,
  onDismissOnboarding,
  orphans,
  degradedScanners,
  failedWebhooksCount,
  chainConfigs,
  scanners,
  scannerLagLimit,
  kpis,
  ordersTotal,
  wallets,
  projects,
  orders,
  setPage,
  openEditChain,
  openOrderDrawer,
  onOpenTestOrder,
}: OverviewTabProps) {
  return (
    <>
      {showOnboarding && (
        <div className="onboarding-card">
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <span style={{ color: 'var(--primary)', display: 'inline-flex' }}><IconSparkles size={16} /></span>
              <div>
                <div style={{ fontSize: 14.5, fontWeight: 600 }}>
                  {lang === 'zh' ? '快速启动向导 · 4 步完成首笔稳定币收款' : 'Quick Start · 4 Steps to Accept Stablecoins'}
                </div>
                <div style={{ fontSize: 12, color: 'var(--muted)' }}>
                  {lang === 'zh'
                    ? `已完成 ${onboardingDoneCount} / ${onboardingSteps.length} 步，点击任意卡片直接配置`
                    : `${onboardingDoneCount} of ${onboardingSteps.length} completed — click any step to configure`}
                </div>
              </div>
            </div>
            <button className="btn btn-ghost btn-sm" onClick={onDismissOnboarding}>
              {lang === 'zh' ? '暂不显示' : 'Dismiss'}
            </button>
          </div>
          <div className="onboarding-steps">
            {onboardingSteps.map((step) => (
              <button key={step.id} type="button" className={`onboarding-step ${step.done ? 'done' : ''}`} onClick={step.onClick}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, width: '100%' }}>
                  <span style={{ fontSize: 13, fontWeight: 600, color: 'var(--text)' }}>{step.title}</span>
                  {step.done && (
                    <span style={{ color: 'var(--success)', display: 'inline-flex', flexShrink: 0 }}>
                      <IconCheck size={14} />
                    </span>
                  )}
                </div>
                <span style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.45 }}>{step.desc}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      {(orphans.length > 0 || degradedScanners.length > 0 || failedWebhooksCount > 0) && (
        <div className="health-strip">
          {orphans.length > 0 && (
            <button type="button" className="health-chip health-chip-warn" onClick={() => setPage('orphans')}>
              <IconAlert size={14} />
              <span>
                {lang === 'zh' ? `${orphans.length} 笔孤儿入账待补单 → 去核销` : `${orphans.length} unmatched orphan(s) → Reconcile`}
              </span>
            </button>
          )}
          {degradedScanners.map((s) => (
            <button
              key={s.chain}
              type="button"
              className="health-chip health-chip-danger"
              onClick={() => {
                const cfg = chainConfigs.find((c) => c.chain_id === s.chain);
                if (cfg) openEditChain(cfg);
                else setPage('chains');
              }}
            >
              <IconAlert size={14} />
              <span>
                {lang === 'zh'
                  ? `${s.chain.toUpperCase()} 扫块异常/延迟 ${s.lag_blocks} 块 → 检查 RPC`
                  : `${s.chain.toUpperCase()} scanner degraded (lag ${s.lag_blocks}) → Check RPC`}
              </span>
            </button>
          ))}
          {failedWebhooksCount > 0 && (
            <button type="button" className="health-chip health-chip-danger" onClick={() => setPage('webhooks')}>
              <IconWebhook size={14} />
              <span>
                {lang === 'zh' ? `${failedWebhooksCount} 条回调投递失败 → 查看重发` : `${failedWebhooksCount} failed webhook(s) → Inspect`}
              </span>
            </button>
          )}
        </div>
      )}

      <div className="kpi-grid">
        <div className="kpi-card clickable" onClick={() => setPage('orders')} title={lang === 'zh' ? '点击查看全部订单' : 'View all orders'}>
          <div className="kpi-label">{t.kpiVolume}</div>
          <div className="kpi-value mono">${kpis.paidVolume.toFixed(2)}</div>
          <div className="kpi-sub">{t.kpiVolumeSub}</div>
        </div>
        <div className="kpi-card clickable" onClick={() => setPage('orders')}>
          <div className="kpi-label">{t.kpiOrders}</div>
          <div className="kpi-value mono">{ordersTotal}</div>
          <div className="kpi-sub">{t.kpiOrdersSub}</div>
        </div>
        <div className="kpi-card clickable" onClick={() => setPage('wallets')}>
          <div className="kpi-label">{t.kpiWallets}</div>
          <div className="kpi-value mono">
            {kpis.enabledWallets} <span style={{ fontSize: 15, color: 'var(--muted)', fontWeight: 500 }}>/ {wallets.length}</span>
          </div>
          <div className="kpi-sub">{t.kpiWalletsSub.replace('{n}', String(projects.length))}</div>
        </div>
        <div className="kpi-card clickable" onClick={() => setPage('orphans')}>
          <div className="kpi-label">{t.kpiOrphans}</div>
          <div className="kpi-value mono" style={{ color: orphans.length > 0 ? 'var(--warn)' : undefined }}>
            {orphans.length}
          </div>
          <div className="kpi-sub">{t.kpiOrphansSub}</div>
        </div>
      </div>

      <div className="panel">
        <div className="panel-header">
          <div>
            <h3 className="panel-title">{t.scannerTitle}</h3>
            <div className="panel-subtitle">{t.scannerSub}</div>
          </div>
          <span className="badge badge-neutral">{t.scannerCount.replace('{n}', String(scanners.length))}</span>
        </div>
        {scanners.length > 0 ? (
          <div className="scanner-grid">
            {scanners.map((s) => {
              const cfg = chainConfigs.find((c) => c.chain_id === s.chain);
              return (
                <div
                  className={`scanner-item ${cfg ? 'clickable' : ''}`}
                  key={s.chain}
                  onClick={() => cfg && openEditChain(cfg)}
                  title={cfg ? (lang === 'zh' ? '点击就地配置 RPC 参数' : 'Click to configure RPC') : undefined}
                >
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 600, fontSize: 13.5 }}>
                      <ChainDot chain={s.chain} />
                      <span>{s.chain.toUpperCase()}</span>
                    </div>
                    <StatusBadge status={s.status} lang={lang} />
                  </div>
                  <div className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                    Cursor: {s.scanned_block} / Latest: {s.latest_block}
                  </div>
                  <div className="mono" style={{ fontSize: 11.5, color: s.lag_blocks > scannerLagLimit(s.chain) ? 'var(--warn)' : 'var(--muted)', marginTop: 3 }}>
                    Lag: {s.lag_blocks} blocks
                  </div>
                  {s.last_error && (
                    <div style={{ fontSize: 11.5, color: 'var(--danger)', marginTop: 6, wordBreak: 'break-word' }}>
                      {s.last_error}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        ) : (
          <EmptyState
            icon={<IconShield size={20} />}
            title={lang === 'zh' ? '尚未启用任何公链扫块器' : 'No Active Chain Scanners'}
            description={t.scannerEmpty}
            action={{ label: lang === 'zh' ? '前往配置公链 RPC' : 'Configure Chain RPCs', onClick: () => setPage('chains') }}
          />
        )}
      </div>

      <div className="panel">
        <div className="panel-header">
          <div>
            <h3 className="panel-title">{t.recentOrders}</h3>
            <div className="panel-subtitle">{t.recentOrdersSub}</div>
          </div>
          <button className="btn btn-ghost btn-sm" onClick={() => setPage('orders')}>{t.viewAll}</button>
        </div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr><th>Order ID</th><th>Merchant Order</th><th>Chain / Asset</th><th>Expected</th><th>Status</th><th>Checkout</th></tr>
            </thead>
            <tbody>
              {orders.slice(0, 8).map((o) => (
                <tr key={o.ID} className="row-clickable" onClick={() => openOrderDrawer(o)}>
                  <td className="mono" style={{ fontSize: 12 }}>{o.ID}</td>
                  <td style={{ fontWeight: 500 }}>{o.MerchantOrderID}</td>
                  <td>
                    {o.Chain ? (
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                        <ChainDot chain={o.Chain} /> {o.Chain.toUpperCase()} / {o.Asset}
                      </span>
                    ) : <span style={{ color: 'var(--muted)' }}>{t.awaitSelect}</span>}
                  </td>
                  <td className="mono" style={{ fontWeight: 600 }}>{o.ExpectedAmount || '-'}</td>
                  <td><StatusBadge status={o.Status} lang={lang} /></td>
                  <td onClick={(e) => e.stopPropagation()}>
                    <a href={`/checkout/${o.CheckoutToken}`} target="_blank" rel="noreferrer" style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 12.5 }}>
                      {t.openCheckout} <IconExternal size={12} />
                    </a>
                  </td>
                </tr>
              ))}
              {orders.length === 0 && (
                <tr>
                  <td colSpan={6}>
                    <EmptyState
                      icon={<IconReceipt size={20} />}
                      title={lang === 'zh' ? '暂无收款订单' : 'No Orders Yet'}
                      description={lang === 'zh' ? '创建一笔测试订单，即可立即体验非托管多链收银台。' : 'Create a test order to preview the non-custodial checkout flow.'}
                      action={!demoMode ? { label: t.ctaTestOrder, onClick: onOpenTestOrder } : undefined}
                    />
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </>
  );
}
