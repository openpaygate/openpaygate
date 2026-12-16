import React, { useEffect, useState } from 'react';
import { safeHttpUrl } from '../lib/utils';
import { IconCheck, IconExternal } from '../icons';
import type { CheckoutStrings } from './i18n';
import type { CheckoutState, Lang } from './types';

export function ConfirmingPanel({ state, t }: { state: CheckoutState; t: CheckoutStrings }) {
  const progressPct =
    state.required_confirmations > 0
      ? Math.min(100, Math.round((state.confirmations / state.required_confirmations) * 100))
      : 0;

  return (
    <div className="qr-stage" style={{ alignItems: 'stretch', gap: 10 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 13.5 }}>
        <span style={{ fontWeight: 600 }}>{t.confirming}</span>
        <span className="badge badge-primary mono">
          {state.confirmations} / {state.required_confirmations}
        </span>
      </div>
      <div style={{ height: 8, borderRadius: 999, background: 'var(--border)', overflow: 'hidden' }}>
        <div
          style={{
            width: `${progressPct}%`,
            height: '100%',
            background: 'var(--primary)',
            transition: 'width 0.35s ease',
          }}
        />
      </div>
      {state.tx_hash && (
        <div className="mono" style={{ fontSize: 12, color: 'var(--muted)', wordBreak: 'break-all' }}>
          Tx: {state.tx_hash}
        </div>
      )}
      {safeHttpUrl(state.explorer_tx_url) && (
        <a
          href={safeHttpUrl(state.explorer_tx_url)}
          target="_blank"
          rel="noreferrer"
          style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 12.5, fontWeight: 500 }}
        >
          {t.viewExplorer} <IconExternal size={13} />
        </a>
      )}
    </div>
  );
}

export function PaidPanel({
  state,
  t,
  lang,
  demoMode,
}: {
  state: CheckoutState;
  t: CheckoutStrings;
  lang: Lang;
  demoMode: boolean;
}) {
  const isOverpaid = state.status === 'overpaid';
  const safeRedirect = safeHttpUrl(state.redirect_url);
  const [countdown, setCountdown] = useState(5);

  useEffect(() => {
    if (!safeRedirect || demoMode) return;
    setCountdown(5);
    const timer = window.setInterval(() => {
      setCountdown((prev) => {
        if (prev <= 1) {
          window.clearInterval(timer);
          window.location.href = safeRedirect;
          return 0;
        }
        return prev - 1;
      });
    }, 1000);
    return () => window.clearInterval(timer);
  }, [safeRedirect, demoMode]);

  return (
    <div className="qr-stage" style={{ gap: 10, padding: '26px 20px', textAlign: 'center' }}>
      <div
        style={{
          width: 48,
          height: 48,
          borderRadius: '999px',
          background: 'var(--success-soft)',
          color: 'var(--success)',
          border: '1px solid var(--success-border)',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
        }}
      >
        <IconCheck size={24} />
      </div>
      <div style={{ fontSize: 17, fontWeight: 700 }}>{t.paidTitle}</div>
      <div style={{ fontSize: 13, color: 'var(--muted)' }}>{t.paidSub}</div>
      {isOverpaid && state.paid_amount && (
        <div className="callout callout-success" style={{ width: '100%', justifyContent: 'center', fontSize: 12 }}>
          <span>
            {lang === 'zh' ? (
              <>
                {t.overpaidNote}（<strong className="mono">{state.paid_amount} {state.asset}</strong>）
              </>
            ) : (
              <>
                {t.overpaidNote} (<strong className="mono">{state.paid_amount} {state.asset}</strong>)
              </>
            )}
          </span>
        </div>
      )}
      {safeHttpUrl(state.explorer_tx_url) && (
        <a
          href={safeHttpUrl(state.explorer_tx_url)}
          target="_blank"
          rel="noreferrer"
          style={{ display: 'inline-flex', alignItems: 'center', gap: 5, fontSize: 12.5 }}
        >
          {t.viewExplorer} <IconExternal size={13} />
        </a>
      )}
      {safeRedirect && (
        <>
          <a href={safeRedirect} className="btn btn-primary btn-lg" style={{ marginTop: 6, width: '100%', textDecoration: 'none' }}>
            {t.returnMerchant}
          </a>
          {!demoMode && countdown > 0 && (
            <div style={{ fontSize: 11.5, color: 'var(--muted)' }}>
              {countdown} {t.redirectingIn}
            </div>
          )}
        </>
      )}
    </div>
  );
}

export function TerminalAlertPanels({
  state,
  t,
  lang,
  isUnderpaid,
  isExpired,
  isCancelled,
}: {
  state: CheckoutState;
  t: CheckoutStrings;
  lang: Lang;
  isUnderpaid: boolean;
  isExpired: boolean;
  isCancelled: boolean;
}) {
  return (
    <>
      {isUnderpaid && (
        <div className="callout callout-warn" style={{ flexDirection: 'column', gap: 6, padding: 16 }}>
          <strong style={{ fontSize: 14 }}>{t.underpaidTitle}</strong>
          <span>{t.underpaidHint}</span>
          {state.paid_amount && (
            <div className="mono" style={{ fontSize: 12, marginTop: 4 }}>
              {lang === 'zh' ? '已收到' : 'Received'}: <strong>{state.paid_amount} {state.asset}</strong> /{' '}
              {lang === 'zh' ? '应付' : 'Expected'}: <strong>{state.expected_amount} {state.asset}</strong>
            </div>
          )}
        </div>
      )}
      {isExpired && (
        <div className="callout callout-danger" style={{ flexDirection: 'column', gap: 6, padding: 16 }}>
          <strong style={{ fontSize: 14 }}>{t.expiredTitle}</strong>
          <span>{t.expiredHint}</span>
        </div>
      )}
      {isCancelled && (
        <div className="callout callout-danger" style={{ flexDirection: 'column', gap: 6, padding: 16 }}>
          <strong style={{ fontSize: 14 }}>{t.cancelledTitle}</strong>
          <span>{t.cancelledHint}</span>
        </div>
      )}
    </>
  );
}
