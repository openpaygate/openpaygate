import React from 'react';
import { EmptyState } from '../../lib/ui';
import { ChainDot, IconCheck } from '../../icons';
import type { AdminStrings } from '../i18n';
import type { Lang } from '../types';

type OrphansTabProps = {
  lang: Lang;
  t: AdminStrings;
  orphans: any[];
  orders: any[];
  bindOrderIDs: Record<string, string>;
  setBindOrderIDs: React.Dispatch<React.SetStateAction<Record<string, string>>>;
  pendingIds: Set<string>;
  bindOrphan: (txID: string) => void;
};

export function OrphansTab({
  lang,
  t,
  orphans,
  orders,
  bindOrderIDs,
  setBindOrderIDs,
  pendingIds,
  bindOrphan,
}: OrphansTabProps) {
  return (
    <div className="panel">
      <div className="panel-header">
        <div>
          <h3 className="panel-title">{t.titleOrphans} ({orphans.length})</h3>
          <div className="panel-subtitle">
            {lang === 'zh'
              ? '系统已按同链同币与金额最接近程度智能排序候选订单'
              : 'Candidate orders are auto-ranked by chain, asset, and closest amount'}
          </div>
        </div>
      </div>
      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr><th>TxHash</th><th>Chain / Asset</th><th>Amount</th><th>Bind to Order</th></tr>
          </thead>
          <tbody>
            {orphans.map((tx) => {
              const txAmt = parseFloat(tx.Amount || '0') || 0;
              const candidates = orders
                .filter(
                  (o) =>
                    o.Status !== 'paid' &&
                    o.Status !== 'overpaid' &&
                    o.Status !== 'cancelled' &&
                    (!o.Chain || o.Chain === tx.Chain) &&
                    (!o.Asset || o.Asset === tx.Asset)
                )
                .map((o) => {
                  const exp = parseFloat(o.ExpectedAmount || o.FiatAmount || '0') || 0;
                  const diff = txAmt - exp;
                  return { order: o, diff, absDiff: Math.abs(diff) };
                })
                .sort((a, b) => a.absDiff - b.absDiff);

              return (
                <tr key={tx.ID}>
                  <td className="mono" style={{ fontSize: 12, maxWidth: 260, overflow: 'hidden', textOverflow: 'ellipsis' }} title={tx.TxHash}>
                    {tx.TxHash}
                  </td>
                  <td>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                      <ChainDot chain={tx.Chain} /> {tx.Chain.toUpperCase()} / {tx.Asset}
                    </span>
                  </td>
                  <td className="mono" style={{ fontWeight: 600 }}>{tx.Amount}</td>
                  <td>
                    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                      {candidates.length > 0 && (
                        <select
                          className="select"
                          style={{ height: 32, maxWidth: 260, fontSize: 12 }}
                          value={candidates.some((c) => c.order.ID === bindOrderIDs[tx.ID]) ? bindOrderIDs[tx.ID] : ''}
                          onChange={(e) => setBindOrderIDs({ ...bindOrderIDs, [tx.ID]: e.target.value })}
                        >
                          <option value="">{lang === 'zh' ? '选择智能推荐订单...' : 'Pick smart-ranked order...'}</option>
                          {candidates.map(({ order: c, diff }, idx) => {
                            const diffStr = `${diff >= 0 ? '+' : ''}${diff.toFixed(4)}`;
                            return (
                              <option key={c.ID} value={c.ID}>
                                {idx === 0 ? (lang === 'zh' ? '★ 推荐 · ' : '★ Best · ') : ''}
                                {c.MerchantOrderID} ({c.ExpectedAmount || c.FiatAmount} · Δ{diffStr})
                              </option>
                            );
                          })}
                        </select>
                      )}
                      <input
                        className="input mono"
                        style={{ height: 32, width: 170 }}
                        placeholder="ord_..."
                        value={bindOrderIDs[tx.ID] || ''}
                        onChange={(e) => setBindOrderIDs({ ...bindOrderIDs, [tx.ID]: e.target.value })}
                      />
                      <button
                        className="btn btn-primary btn-sm"
                        disabled={pendingIds.has(`bind-${tx.ID}`)}
                        onClick={() => bindOrphan(tx.ID)}
                      >
                        {t.bind}
                      </button>
                    </div>
                  </td>
                </tr>
              );
            })}
            {orphans.length === 0 && (
              <tr>
                <td colSpan={4}>
                  <EmptyState
                    icon={<IconCheck size={20} />}
                    title={lang === 'zh' ? '暂无待核销的孤儿入账' : 'All Clear — No Unmatched Transfers'}
                    description={lang === 'zh' ? '所有链上入账均已精准自动匹配。若将来出现少付或超时入账，会自动留痕在此供一键补单。' : 'All on-chain transfers matched cleanly. Any underpaid or late transfers will appear here for 1-click reconciliation.'}
                  />
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
