import React from 'react';
import { EmptyState, StatusBadge } from '../../lib/ui';
import { ChainDot, IconExternal, IconReceipt, IconSearch } from '../../icons';
import type { AdminStrings } from '../i18n';
import type { Lang } from '../types';

type OrdersTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  orders: any[];
  ordersTotal: number;
  projects: any[];
  orderProjectId: string;
  setOrderProjectId: (v: string) => void;
  orderQuery: string;
  setOrderQuery: (v: string) => void;
  orderStatus: string;
  setOrderStatus: (v: string) => void;
  orderOffset: number;
  setOrderOffset: (v: number) => void;
  orderLimit: number;
  orderSearchRef: React.RefObject<HTMLInputElement | null>;
  selectedRowIdx: number;
  setSelectedRowIdx: (i: number) => void;
  pendingIds: Set<string>;
  fetchOrders: (q?: string, st?: string, off?: number, projId?: string) => void;
  openOrderDrawer: (o: any) => void;
  markOrderPaid: (o: any) => void;
  cancelOrder: (o: any) => void;
  onOpenTestOrder: () => void;
};

export function OrdersTab({
  lang,
  t,
  demoMode,
  orders,
  ordersTotal,
  projects,
  orderProjectId,
  setOrderProjectId,
  orderQuery,
  setOrderQuery,
  orderStatus,
  setOrderStatus,
  orderOffset,
  setOrderOffset,
  orderLimit,
  orderSearchRef,
  selectedRowIdx,
  setSelectedRowIdx,
  pendingIds,
  fetchOrders,
  openOrderDrawer,
  markOrderPaid,
  cancelOrder,
  onOpenTestOrder,
}: OrdersTabProps) {
  return (
    <div className="panel">
      <div className="panel-header" style={{ flexWrap: 'wrap', gap: 12 }}>
        <div>
          <h3 className="panel-title">{t.titleOrders} ({ordersTotal})</h3>
          <div className="panel-subtitle">
            {lang === 'zh'
              ? '点击任意订单行展开详情抽屉 · 支持 / 搜索、J/K 选择、Enter 查看'
              : 'Click any row to inspect · Press / to search, J/K to navigate, Enter to inspect'}
          </div>
        </div>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
          <input
            ref={orderSearchRef}
            className="input"
            style={{ width: '100%', maxWidth: 230, flex: '1 1 170px', height: 34 }}
            value={orderQuery}
            onChange={(e) => setOrderQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                setOrderOffset(0);
                fetchOrders(orderQuery, orderStatus, 0, orderProjectId);
              }
            }}
            placeholder={t.searchPlaceholder}
          />
          {projects.length > 1 && (
            <select
              className="select"
              style={{ width: 150, height: 34 }}
              value={orderProjectId}
              onChange={(e) => {
                const next = e.target.value;
                setOrderProjectId(next);
                setOrderOffset(0);
                fetchOrders(orderQuery, orderStatus, 0, next);
              }}
            >
              <option value="">{t.allProjects}</option>
              {projects.map((p) => (
                <option key={p.ID} value={p.ID}>{p.Name}</option>
              ))}
            </select>
          )}
          <select
            className="select"
            style={{ width: 140, height: 34 }}
            value={orderStatus}
            onChange={(e) => {
              const next = e.target.value;
              setOrderStatus(next);
              setOrderOffset(0);
              fetchOrders(orderQuery, next, 0, orderProjectId);
            }}
          >
            <option value="all">{t.allStatus}</option>
            <option value="pending">{lang === 'zh' ? '待支付 (pending)' : 'pending'}</option>
            <option value="detected">{lang === 'zh' ? '已检测到 (detected)' : 'detected'}</option>
            <option value="confirming">{lang === 'zh' ? '确认中 (confirming)' : 'confirming'}</option>
            <option value="paid">{lang === 'zh' ? '已支付 (paid)' : 'paid'}</option>
            <option value="overpaid">{lang === 'zh' ? '超额支付 (overpaid)' : 'overpaid'}</option>
            <option value="underpaid">{lang === 'zh' ? '少付待核 (underpaid)' : 'underpaid'}</option>
            <option value="expired">{lang === 'zh' ? '已超时 (expired)' : 'expired'}</option>
            <option value="cancelled">{lang === 'zh' ? '已取消 (cancelled)' : 'cancelled'}</option>
          </select>
          <button
            className="btn btn-secondary btn-sm"
            onClick={() => {
              setOrderOffset(0);
              fetchOrders(orderQuery, orderStatus, 0, orderProjectId);
            }}
          >
            {t.searchBtn}
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr><th>Order ID</th><th>Merchant Order</th><th>Fiat</th><th>Chain / Asset</th><th>Expected</th><th>Status</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {orders.map((o, idx) => {
              const isTerminal = o.Status === 'paid' || o.Status === 'overpaid' || o.Status === 'cancelled';
              const canCancel = o.Status === 'created' || o.Status === 'pending';
              return (
                <tr
                  key={o.ID}
                  className={`row-clickable${selectedRowIdx === idx ? ' row-selected' : ''}`}
                  onClick={() => {
                    setSelectedRowIdx(idx);
                    openOrderDrawer(o);
                  }}
                >
                  <td className="mono" style={{ fontSize: 12 }}>{o.ID}</td>
                  <td style={{ fontWeight: 500 }}>{o.MerchantOrderID}</td>
                  <td className="mono">{o.FiatAmount} {o.FiatCurrency}</td>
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
                    <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
                      <a href={`/checkout/${o.CheckoutToken}`} target="_blank" rel="noreferrer" className="btn btn-ghost btn-sm" style={{ textDecoration: 'none' }}>
                        {t.openCheckout} <IconExternal size={12} />
                      </a>
                      {!isTerminal && (
                        <button className="btn btn-secondary btn-sm" disabled={demoMode || pendingIds.has(`paid-${o.ID}`)} onClick={() => markOrderPaid(o)}>
                          {t.markPaid}
                        </button>
                      )}
                      {canCancel && (
                        <button className="btn btn-danger btn-sm" disabled={demoMode} onClick={() => cancelOrder(o)}>
                          {t.cancelOrder}
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              );
            })}
            {orders.length === 0 && (
              <tr>
                <td colSpan={7}>
                  {orderQuery.trim() || orderStatus !== 'all' || orderProjectId ? (
                    <EmptyState
                      icon={<IconSearch size={20} />}
                      title={lang === 'zh' ? '没有匹配的订单' : 'No Matching Orders'}
                      description={lang === 'zh' ? '尝试调整搜索关键词或清空状态筛选。' : 'Try adjusting your query or clearing filters.'}
                      action={{
                        label: lang === 'zh' ? '清空筛选条件' : 'Clear Filters',
                        onClick: () => {
                          setOrderQuery('');
                          setOrderStatus('all');
                          setOrderProjectId('');
                          setOrderOffset(0);
                          void fetchOrders('', 'all', 0, '');
                        },
                      }}
                    />
                  ) : (
                    <EmptyState
                      icon={<IconReceipt size={20} />}
                      title={lang === 'zh' ? '还没有收款订单' : 'No Payment Orders Yet'}
                      description={lang === 'zh' ? '可通过 API 创建订单，或先发起一笔测试订单体验完整链路。' : 'Create orders via API or launch a test checkout order.'}
                      action={!demoMode ? { label: t.ctaTestOrder, onClick: onOpenTestOrder } : undefined}
                    />
                  )}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', padding: '12px 16px', borderTop: '1px solid var(--border)' }}>
        <span style={{ fontSize: 12.5, color: 'var(--muted)' }}>
          {ordersTotal > 0 ? `${orderOffset + 1} – ${Math.min(orderOffset + orders.length, ordersTotal)} / ${ordersTotal}` : '0 / 0'}
        </span>
        <div style={{ display: 'flex', gap: 8 }}>
          <button
            className="btn btn-secondary btn-sm"
            disabled={orderOffset === 0}
            onClick={() => {
              const next = Math.max(0, orderOffset - orderLimit);
              setOrderOffset(next);
              fetchOrders(orderQuery, orderStatus, next, orderProjectId);
            }}
          >
            {t.prevPage}
          </button>
          <button
            className="btn btn-secondary btn-sm"
            disabled={orderOffset + orderLimit >= ordersTotal}
            onClick={() => {
              const next = orderOffset + orderLimit;
              setOrderOffset(next);
              fetchOrders(orderQuery, orderStatus, next, orderProjectId);
            }}
          >
            {t.nextPage}
          </button>
        </div>
      </div>
    </div>
  );
}
