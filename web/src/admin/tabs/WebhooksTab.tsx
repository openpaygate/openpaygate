import React from 'react';
import { EmptyState, StatusBadge } from '../../lib/ui';
import { IconRefresh, IconWebhook } from '../../icons';
import type { AdminStrings } from '../i18n';
import type { Lang } from '../types';

type WebhooksTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  webhooks: any[];
  selectedRowIdx: number;
  setSelectedRowIdx: (i: number) => void;
  setInspectedWebhook: (w: any) => void;
  pendingIds: Set<string>;
  resendWebhook: (whID: string) => void;
};

export function WebhooksTab({
  lang,
  t,
  demoMode,
  webhooks,
  selectedRowIdx,
  setSelectedRowIdx,
  setInspectedWebhook,
  pendingIds,
  resendWebhook,
}: WebhooksTabProps) {
  return (
    <div className="panel">
      <div className="panel-header">
        <div>
          <h3 className="panel-title">{t.titleWebhooks} ({webhooks.length})</h3>
          <div className="panel-subtitle">
            {lang === 'zh'
              ? '点击任意行查看完整投递错误与关联订单 · 指数退避重试'
              : 'Click any row to inspect full error details · Exponential backoff outbox'}
          </div>
        </div>
      </div>
      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr><th>Event</th><th>Order ID</th><th>Target URL</th><th>Status / HTTP</th><th>Tries</th><th>Error</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {webhooks.map((w, idx) => (
              <tr
                key={w.ID}
                className={`row-clickable${selectedRowIdx === idx ? ' row-selected' : ''}`}
                onClick={() => {
                  setSelectedRowIdx(idx);
                  setInspectedWebhook(w);
                }}
              >
                <td className="mono" style={{ fontSize: 12 }}>{w.EventType}</td>
                <td className="mono" style={{ fontSize: 12 }}>{w.OrderID}</td>
                <td className="mono" style={{ fontSize: 12, maxWidth: 240, overflow: 'hidden', textOverflow: 'ellipsis' }}>{w.TargetURL}</td>
                <td>
                  <StatusBadge status={w.Status} lang={lang} suffix={w.LastHTTPStatus ? `· ${w.LastHTTPStatus}` : undefined} />
                </td>
                <td className="mono">{w.AttemptCount}</td>
                <td style={{ fontSize: 12, color: 'var(--muted)', maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                  {w.LastError || '-'}
                </td>
                <td onClick={(e) => e.stopPropagation()}>
                  <button
                    className="btn btn-secondary btn-sm"
                    disabled={demoMode || pendingIds.has(`wh-${w.ID}`)}
                    onClick={() => resendWebhook(w.ID)}
                  >
                    {pendingIds.has(`wh-${w.ID}`) ? <IconRefresh size={12} className="spin" /> : null}
                    {t.resend}
                  </button>
                </td>
              </tr>
            ))}
            {webhooks.length === 0 && (
              <tr>
                <td colSpan={7}>
                  <EmptyState
                    icon={<IconWebhook size={20} />}
                    title={lang === 'zh' ? '暂无回调投递日志' : 'No Webhook Deliveries Yet'}
                    description={lang === 'zh' ? '当订单完成支付时，系统将自动发送 HMAC-SHA256 或 EasyPay 回调并记录在此。' : 'HMAC-SHA256 and EasyPay deliveries will appear here as orders are paid.'}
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
