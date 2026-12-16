import React, { Suspense, lazy, useEffect, useRef, useState } from 'react';
import { CheckoutSkeleton } from './lib/ui';
import { CountdownText, copyToClipboard } from './lib/utils';
import {
  ChainDot,
  IconAlert,
  IconCheck,
  IconClock,
  IconCopy,
  IconLogo,
  IconMoon,
  IconRefresh,
  IconSun,
} from './icons';
import { CHECKOUT_I18N } from './checkout/i18n';
import { PaymentStage } from './checkout/PaymentStage';
import { ConfirmingPanel, PaidPanel, TerminalAlertPanels } from './checkout/StatusPanels';
import type { CheckoutChannel, CheckoutState, Lang, PayMode } from './checkout/types';
import { executeBrowserWalletTransfer } from './checkout/wallet';

export type { CheckoutChannel, CheckoutState };

const DemoCheckoutPanel = lazy(() =>
  import('./DemoComponents').then((m) => ({ default: m.DemoCheckoutPanel }))
);

function renderAmountWithTail(amountStr: string) {
  const dotIdx = amountStr.indexOf('.');
  if (dotIdx === -1) return <span>{amountStr}</span>;
  return (
    <span>
      {amountStr.slice(0, dotIdx + 1)}
      <span className="amount-tail-highlight">{amountStr.slice(dotIdx + 1)}</span>
    </span>
  );
}

export default function CheckoutPage({
  token,
  theme,
  onToggleTheme,
  demoMode = false,
  lang: controlledLang,
  onToggleLang,
}: {
  token: string;
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
  demoMode?: boolean;
  lang?: Lang;
  onToggleLang?: () => void;
}) {
  const [internalLang, setInternalLang] = useState<Lang>(() => {
    const saved = localStorage.getItem('opg_lang') || localStorage.getItem('opg_admin_lang');
    if (saved === 'zh' || saved === 'en') return saved;
    return navigator.language.toLowerCase().startsWith('zh') ? 'zh' : 'en';
  });
  const lang: Lang = controlledLang ?? internalLang;
  const toggleLang = () => {
    if (onToggleLang) {
      onToggleLang();
      return;
    }
    const next: Lang = lang === 'zh' ? 'en' : 'zh';
    setInternalLang(next);
    localStorage.setItem('opg_lang', next);
    localStorage.setItem('opg_admin_lang', next);
  };

  const [payMode, setPayMode] = useState<PayMode>('transfer');
  const [state, setState] = useState<CheckoutState | null>(null);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState('');
  const [walletBusy, setWalletBusy] = useState(false);
  const [walletTxHash, setWalletTxHash] = useState('');
  const [walletErr, setWalletErr] = useState('');
  const [autoSelected, setAutoSelected] = useState(false);
  const [connMode, setConnMode] = useState<'live' | 'polling' | 'offline'>('live');
  const [selectingChannel, setSelectingChannel] = useState(false);
  const [optimisticChannel, setOptimisticChannel] = useState<{ chain: string; asset: string } | null>(null);
  const [reloadNonce, setReloadNonce] = useState(0);
  const [lastUsedChannel, setLastUsedChannel] = useState<string>(() => localStorage.getItem('opg_last_channel') || '');
  const terminalRef = useRef(false);

  const hasEVMWallet = typeof window !== 'undefined' && Boolean((window as any).ethereum);
  const hasTronWallet = typeof window !== 'undefined' && Boolean((window as any).tronWeb || (window as any).tronLink);
  const t = CHECKOUT_I18N[lang];

  useEffect(() => {
    let es: EventSource | null = null;
    let pollTimer: number | null = null;
    terminalRef.current = false;

    const isTerminalStatus = (s?: string) =>
      s === 'paid' || s === 'overpaid' || s === 'expired' || s === 'cancelled';

    const applyState = (next: CheckoutState) => {
      setState(next);
      setError('');
      if (isTerminalStatus(next.status)) {
        terminalRef.current = true;
        es?.close();
        if (pollTimer) {
          window.clearInterval(pollTimer);
          pollTimer = null;
        }
      }
    };

    const fetchState = async () => {
      if (terminalRef.current) return;
      try {
        const res = await fetch(`/v1/checkout/${token}/state`);
        if (!res.ok) throw new Error('Order not found');
        applyState((await res.json()) as CheckoutState);
        setConnMode((cur) => (cur === 'offline' ? 'polling' : cur));
      } catch (e: any) {
        if (!terminalRef.current) {
          setConnMode('offline');
        }
        setError(e.message || 'Failed to load checkout');
      }
    };

    if (typeof EventSource !== 'undefined') {
      setConnMode('live');
      es = new EventSource(`/v1/checkout/${token}/events`);
      es.onopen = () => setConnMode('live');
      es.onmessage = (ev) => {
        try {
          setConnMode('live');
          applyState(JSON.parse(ev.data) as CheckoutState);
        } catch {
          // ignore malformed frames
        }
      };
      es.onerror = () => {
        es?.close();
        if (!terminalRef.current && !pollTimer) {
          setConnMode('polling');
          fetchState();
          pollTimer = window.setInterval(fetchState, 4000);
        }
      };
    } else {
      setConnMode('polling');
      fetchState();
      pollTimer = window.setInterval(fetchState, 4000);
    }

    return () => {
      es?.close();
      if (pollTimer) window.clearInterval(pollTimer);
    };
  }, [token, reloadNonce]);

  const copyText = (key: string, val: string) => {
    void copyToClipboard(val);
    setCopied(key);
    setTimeout(() => setCopied(''), 1800);
  };

  const selectChannel = async (chain: string, asset: string) => {
    setError('');
    setWalletErr('');
    setWalletTxHash('');
    setOptimisticChannel({ chain, asset });
    setSelectingChannel(true);
    try {
      const res = await fetch(`/v1/checkout/${token}/select`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ chain, asset }),
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || 'Failed to select network');
        return;
      }
      setState(data);
      const key = `${chain}:${asset}`;
      setLastUsedChannel(key);
      localStorage.setItem('opg_last_channel', key);
    } catch (e: any) {
      setError(e?.message || 'Network error while switching channel');
    } finally {
      setOptimisticChannel(null);
      setSelectingChannel(false);
    }
  };

  useEffect(() => {
    if (
      !autoSelected &&
      state &&
      state.status === 'created' &&
      !state.receive_address &&
      state.available_channels &&
      state.available_channels.length === 1 &&
      (state.remaining_seconds || 0) > 0
    ) {
      setAutoSelected(true);
      const only = state.available_channels[0];
      void selectChannel(only.chain, only.asset);
    }
  }, [state, autoSelected]);

  const payWithWallet = async () => {
    if (!state) return;
    setWalletErr('');
    setWalletBusy(true);
    try {
      const txHash = await executeBrowserWalletTransfer(state, lang, {
        evm: t.noEVMWallet,
        tron: t.noTronWallet,
      });
      setWalletTxHash(txHash);
    } catch (e: any) {
      setWalletErr(e?.message || 'Transaction cancelled or failed');
    } finally {
      setWalletBusy(false);
    }
  };

  if (error && !state) {
    return (
      <div className="checkout-canvas">
        <div className="checkout-shell">
          <div className="checkout-card" style={{ padding: 28, textAlign: 'center', display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 10 }}>
            <div style={{ width: 42, height: 42, borderRadius: 12, background: 'var(--danger-soft)', color: 'var(--danger)', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
              <IconAlert size={20} />
            </div>
            <h3 style={{ margin: 0 }}>Checkout Error</h3>
            <p style={{ margin: 0, color: 'var(--muted)', fontSize: 13.5 }}>{error}</p>
            <button
              className="btn btn-secondary btn-sm"
              onClick={() => {
                setError('');
                setReloadNonce((n) => n + 1);
              }}
            >
              <IconRefresh size={13} /> {t.retryBtn}
            </button>
          </div>
        </div>
      </div>
    );
  }

  if (!state) {
    return <CheckoutSkeleton />;
  }

  const rawChannels = state.available_channels || [];
  const channels = lastUsedChannel
    ? [...rawChannels].sort((a, b) => {
        const aMatch = `${a.chain}:${a.asset}` === lastUsedChannel ? 0 : 1;
        const bMatch = `${b.chain}:${b.asset}` === lastUsedChannel ? 0 : 1;
        return aMatch - bMatch;
      })
    : rawChannels;

  const isLocallyExpired =
    (state.status === 'created' || state.status === 'pending') &&
    (state.expires_at ? Date.parse(state.expires_at) <= Date.now() : (state.remaining_seconds || 0) <= 0);
  const isPayable = (state.status === 'created' || state.status === 'pending') && !isLocallyExpired;
  const isCancelled = state.status === 'cancelled';
  const isUnderpaid = state.status === 'underpaid';
  const isExpired = state.status === 'expired' || isLocallyExpired;
  const isConfirming = state.status === 'detected' || state.status === 'confirming';
  const isPaid = state.status === 'paid' || state.status === 'overpaid';
  const stepConfirming = isConfirming || Boolean(walletTxHash);
  const merchantTitle = state.project_name || 'OpenPayGate';
  const networkDisplay = state.chain_name
    ? state.token_standard
      ? `${state.chain_name} (${state.token_standard})`
      : state.chain_name
    : state.chain.toUpperCase();
  const contractTail =
    state.contract_address && state.contract_address.length > 6
      ? `...${state.contract_address.slice(-6)}`
      : state.contract_address || '';
  const activeWalletDetected =
    state.chain_family === 'tron' ? hasTronWallet : state.chain_family === 'solana' ? false : hasEVMWallet;

  return (
    <div className="checkout-canvas">
      <div className="checkout-shell">
        <div className="checkout-card">
          {/* Header */}
          <div className="checkout-header">
            <div className="checkout-merchant">
              {state.project_name ? (
                <div className="merchant-avatar">{merchantTitle.slice(0, 1).toUpperCase()}</div>
              ) : (
                <IconLogo size={34} />
              )}
              <div style={{ minWidth: 0 }}>
                <div style={{ fontWeight: 600, fontSize: 14.5, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{merchantTitle}</div>
                <div className="mono" style={{ fontSize: 11.5, color: 'var(--muted)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{state.order_id}</div>
              </div>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
              {isPayable && (
                <span className="badge badge-neutral mono">
                  <IconClock size={12} />
                  <CountdownText expiresAt={state.expires_at} fallbackSeconds={state.remaining_seconds} active={isPayable} />
                </span>
              )}
              <button className="btn btn-ghost btn-sm" onClick={toggleLang} style={{ padding: '0 8px' }}>
                {lang === 'zh' ? 'EN' : '中文'}
              </button>
              <button className="btn btn-ghost btn-sm" onClick={onToggleTheme} aria-label="Toggle theme" style={{ padding: '0 7px' }}>
                {theme === 'light' ? <IconMoon size={14} /> : <IconSun size={14} />}
              </button>
            </div>
          </div>

          {/* Amount Banner */}
          <div className="checkout-amount-banner">
            <div style={{ minWidth: 0 }}>
              <div className="checkout-fiat">
                {t.fiatLabel} · {state.fiat_amount} {state.fiat_currency}
              </div>
              {state.expected_amount && state.asset ? (
                <>
                  <div className="checkout-crypto mono">
                    {renderAmountWithTail(state.expected_amount)}
                    <span className="checkout-crypto-unit">{state.asset}</span>
                  </div>
                  {isPayable && (
                    <div style={{ fontSize: 11.5, color: 'var(--muted)', marginTop: 4 }}>{t.exactTailHint}</div>
                  )}
                </>
              ) : (
                <div style={{ fontSize: 15, fontWeight: 600, color: 'var(--muted)', marginTop: 4 }}>
                  {selectingChannel ? t.switchingNet : t.selectNet}
                </div>
              )}
            </div>
            {isPayable && state.expected_amount && (
              <button className="btn btn-secondary btn-sm" onClick={() => copyText('amount', state.expected_amount)}>
                {copied === 'amount' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                {copied === 'amount' ? t.copied : t.copyAmount}
              </button>
            )}
          </div>

          {/* Main Body */}
          <div className="checkout-body">
            {!isExpired && !isCancelled && !isUnderpaid && (
              <div className="stepper">
                <div className={`step-item ${stepConfirming || isPaid ? 'done' : 'active'}`}>
                  <div className="step-bar" />
                  <span className="step-label">{t.step1}</span>
                </div>
                <div className={`step-item ${isPaid ? 'done' : stepConfirming ? 'active' : ''}`}>
                  <div className="step-bar" />
                  <span className="step-label">{t.step2}</span>
                </div>
                <div className={`step-item ${isPaid ? 'done' : ''}`}>
                  <div className="step-bar" />
                  <span className="step-label">{t.step3}</span>
                </div>
              </div>
            )}

            {isPayable && (
              <div>
                <div style={{ fontSize: 12, fontWeight: 600, color: 'var(--muted)', marginBottom: 8 }}>{t.selectNet}</div>
                {channels.length > 0 ? (
                  <div className="channel-pills">
                    {channels.map((c) => {
                      const active = optimisticChannel
                        ? optimisticChannel.chain === c.chain && optimisticChannel.asset === c.asset
                        : state.chain === c.chain && state.asset === c.asset;
                      const isLastUsed = lastUsedChannel === `${c.chain}:${c.asset}` && channels.length > 1;
                      return (
                        <button
                          key={`${c.chain}-${c.asset}`}
                          className={`channel-pill ${active ? 'active' : ''}`}
                          disabled={selectingChannel}
                          onClick={() => selectChannel(c.chain, c.asset)}
                        >
                          <ChainDot chain={c.chain} />
                          <span>{c.label}</span>
                          {isLastUsed && !active && (
                            <span style={{ fontSize: 10, opacity: 0.72 }}>· {t.lastUsed}</span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                ) : (
                  <div className="callout callout-warn">
                    <IconAlert size={15} />
                    <span>{t.noWallets}</span>
                  </div>
                )}
              </div>
            )}

            {error && (
              <div className="callout callout-danger">
                <IconAlert size={15} />
                <span>{error}</span>
              </div>
            )}

            {isPayable && state.receive_address && (
              <PaymentStage
                state={state}
                t={t}
                lang={lang}
                merchantTitle={merchantTitle}
                networkDisplay={networkDisplay}
                contractTail={contractTail}
                payMode={payMode}
                setPayMode={setPayMode}
                activeWalletDetected={activeWalletDetected}
                selectingChannel={selectingChannel}
                copied={copied}
                copyText={copyText}
                walletBusy={walletBusy}
                walletErr={walletErr}
                walletTxHash={walletTxHash}
                onPayWithWallet={payWithWallet}
                connMode={connMode}
                onRetryConnection={() => setReloadNonce((n) => n + 1)}
              />
            )}

            {isConfirming && <ConfirmingPanel state={state} t={t} />}
            {isPaid && <PaidPanel state={state} t={t} lang={lang} demoMode={demoMode} />}
            <TerminalAlertPanels
              state={state}
              t={t}
              lang={lang}
              isUnderpaid={isUnderpaid}
              isExpired={isExpired}
              isCancelled={isCancelled}
            />
          </div>
        </div>

        {demoMode && (
          <Suspense fallback={null}>
            <DemoCheckoutPanel orderId={state.order_id} checkoutToken={token} orderStatus={state.status} lang={lang} />
          </Suspense>
        )}

        <div className="checkout-footer">
          <IconLogo size={16} />
          <span>{t.trustFooter}</span>
        </div>
      </div>
    </div>
  );
}
