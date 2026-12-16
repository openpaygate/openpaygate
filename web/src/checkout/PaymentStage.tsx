import React, { useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { CollapsibleSection } from '../lib/ui';
import { safeHttpUrl } from '../lib/utils';
import {
  ChainDot,
  IconAlert,
  IconCheck,
  IconCopy,
  IconExternal,
  IconQr,
  IconRefresh,
  IconShield,
  IconWallet,
  IconWifiOff,
} from '../icons';
import type { CheckoutStrings } from './i18n';
import type { CheckoutState, Lang, PayMode, QrMode } from './types';
import { buildPaymentURI, getMobileWalletLinks } from './wallet';

function renderContractAddress(addr: string) {
  if (!addr || addr.length <= 14) return addr;
  const head = addr.slice(0, 6);
  const mid = addr.slice(6, -6);
  const tail = addr.slice(-6);
  return (
    <>
      <strong style={{ color: 'var(--text)' }}>{head}</strong>
      <span style={{ opacity: 0.72 }}>{mid}</span>
      <strong style={{ color: 'var(--primary)' }}>{tail}</strong>
    </>
  );
}

type PaymentStageProps = {
  state: CheckoutState;
  t: CheckoutStrings;
  lang: Lang;
  merchantTitle: string;
  networkDisplay: string;
  contractTail: string;
  payMode: PayMode;
  setPayMode: (m: PayMode) => void;
  activeWalletDetected: boolean;
  selectingChannel: boolean;
  copied: string;
  copyText: (key: string, val: string) => void;
  walletBusy: boolean;
  walletErr: string;
  walletTxHash: string;
  onPayWithWallet: () => void;
  connMode: 'live' | 'polling' | 'offline';
  onRetryConnection: () => void;
};

export function PaymentStage({
  state,
  t,
  lang,
  merchantTitle,
  networkDisplay,
  contractTail,
  payMode,
  setPayMode,
  activeWalletDetected,
  selectingChannel,
  copied,
  copyText,
  walletBusy,
  walletErr,
  walletTxHash,
  onPayWithWallet,
  connMode,
  onRetryConnection,
}: PaymentStageProps) {
  const [qrMode, setQrMode] = useState<QrMode>('address');
  const paymentURI = buildPaymentURI(state, merchantTitle);
  const activeQrValue = qrMode === 'uri' && paymentURI ? paymentURI : state.receive_address;
  const pageUrl = typeof window !== 'undefined' ? window.location.href : '';
  const mobileLinks = pageUrl ? getMobileWalletLinks(state, pageUrl, merchantTitle) : [];

  const contractDisclosure = state.contract_address ? (
    <CollapsibleSection
      title={
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <IconShield size={13} />
          <span>{t.contractSummaryPrefix}</span>
          <code className="mono" style={{ fontWeight: 700, color: 'var(--primary)' }}>{contractTail}</code>
        </span>
      }
      summary={`${state.asset}${state.token_standard ? ` · ${state.token_standard}` : ''}`}
    >
      <div className="copy-field" style={{ background: 'var(--bg)', padding: '10px 12px' }}>
        <div style={{ minWidth: 0 }}>
          <div className="copy-field-label">{t.tokenContract}</div>
          <div className="copy-field-val mono" style={{ fontSize: 11.5 }}>
            {renderContractAddress(state.contract_address)}
          </div>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0 }}>
          <button className="btn btn-secondary btn-sm" onClick={() => copyText('contract', state.contract_address || '')}>
            {copied === 'contract' ? <IconCheck size={14} /> : <IconCopy size={14} />}
            {copied === 'contract' ? t.copied : t.copyContract}
          </button>
          {safeHttpUrl(state.explorer_token_url) && (
            <a
              href={safeHttpUrl(state.explorer_token_url)}
              target="_blank"
              rel="noreferrer"
              className="btn btn-ghost btn-sm"
              style={{ textDecoration: 'none', padding: '0 8px' }}
              title={t.verifyExplorer}
            >
              <IconExternal size={13} />
            </a>
          )}
        </div>
      </div>
      {state.asset === 'USDT0' && (
        <div style={{ fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.5 }}>{t.usdt0Hint}</div>
      )}
    </CollapsibleSection>
  ) : null;

  return (
    <div className={selectingChannel ? 'checkout-stage-syncing' : undefined} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <div className="segmented">
        <button className={payMode === 'transfer' ? 'active' : ''} onClick={() => setPayMode('transfer')}>
          <IconQr size={15} />
          <span>{t.modeTransfer}</span>
        </button>
        <button className={payMode === 'wallet' ? 'active' : ''} onClick={() => setPayMode('wallet')}>
          <IconWallet size={15} />
          <span>{t.modeWallet}</span>
          {activeWalletDetected && (
            <span className="badge badge-success" style={{ padding: '1px 6px', fontSize: 10 }}>
              {t.walletDetected}
            </span>
          )}
        </button>
      </div>

      {payMode === 'transfer' ? (
        <>
          <div className="qr-stage">
            {paymentURI && (
              <div style={{ display: 'flex', gap: 6, marginBottom: 10, flexWrap: 'wrap', justifyContent: 'center' }}>
                <button
                  type="button"
                  className={`btn btn-sm ${qrMode === 'address' ? 'btn-primary' : 'btn-secondary'}`}
                  onClick={() => setQrMode('address')}
                  style={{ height: 28, fontSize: 11.5 }}
                >
                  {t.qrAddressOnly}
                </button>
                <button
                  type="button"
                  className={`btn btn-sm ${qrMode === 'uri' ? 'btn-primary' : 'btn-secondary'}`}
                  onClick={() => setQrMode('uri')}
                  style={{ height: 28, fontSize: 11.5 }}
                >
                  {t.qrAutoFill}
                </button>
              </div>
            )}
            <div className="qr-frame">
              <QRCodeSVG value={activeQrValue} size={172} />
            </div>
            <div style={{ fontSize: 12, color: 'var(--muted)', marginTop: 10, textAlign: 'center' }}>
              {qrMode === 'uri' && paymentURI ? t.qrAutoFillHint : t.scanHint}
            </div>
          </div>

          <div className="copy-field">
            <div style={{ minWidth: 0 }}>
              <div className="copy-field-label" style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <ChainDot chain={state.chain} />
                <span>{t.depositAddr} ({networkDisplay})</span>
              </div>
              <div className="copy-field-val mono">{state.receive_address}</div>
            </div>
            <button className="btn btn-secondary btn-sm" onClick={() => copyText('addr', state.receive_address)}>
              {copied === 'addr' ? <IconCheck size={14} /> : <IconCopy size={14} />}
              {copied === 'addr' ? t.copied : t.copyAddr}
            </button>
          </div>

          {contractDisclosure}

          <CollapsibleSection title={t.exchangeToggle}>
            <div className="callout callout-warn" style={{ flexDirection: 'column', gap: 6, margin: 0 }}>
              <div style={{ display: 'flex', alignItems: 'flex-start', gap: 8 }}>
                <span style={{ flexShrink: 0, marginTop: 2, display: 'inline-flex' }}>
                  <IconAlert size={15} />
                </span>
                <span>
                  {lang === 'zh' ? (
                    <>
                      <strong>{t.wrongAssetWarnPrefix} {networkDisplay} {t.wrongAssetWarnMid} {state.asset}</strong>
                      {contractTail ? <>（{t.wrongAssetWarnTail} <code className="mono">{contractTail}</code>）</> : null}
                      。{t.exchangeWarn}
                    </>
                  ) : (
                    <>
                      <strong>{t.wrongAssetWarnPrefix} {state.asset} {t.wrongAssetWarnMid} {networkDisplay}</strong>
                      {contractTail ? <> ({t.wrongAssetWarnTail} <code className="mono">{contractTail}</code>)</> : null}
                      . {t.exchangeWarn}
                    </>
                  )}
                </span>
              </div>
            </div>
          </CollapsibleSection>
        </>
      ) : state.chain_family === 'solana' ? (
        <div className="qr-stage" style={{ alignItems: 'stretch', gap: 14 }}>
          <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.55 }}>{t.solanaPayDesc}</div>
          <div style={{ display: 'flex', justifyContent: 'center' }}>
            <div className="qr-frame">
              <QRCodeSVG value={paymentURI || state.receive_address} size={172} />
            </div>
          </div>
          {paymentURI && (
            <a href={paymentURI} className="btn btn-primary btn-lg" style={{ width: '100%', textDecoration: 'none' }}>
              <IconWallet size={16} />
              {t.connectAndPaySolana}
            </a>
          )}
          {mobileLinks.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ fontSize: 11.5, color: 'var(--muted)' }}>{t.mobileDeepLinkTitle}</div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                {mobileLinks.map((lnk) => (
                  <a
                    key={lnk.id}
                    href={lnk.href}
                    className="btn btn-secondary btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    {lnk.label} <IconExternal size={12} />
                  </a>
                ))}
              </div>
            </div>
          )}
        </div>
      ) : (
        <div className="qr-stage" style={{ alignItems: 'stretch', gap: 14 }}>
          <div style={{ fontSize: 13, color: 'var(--text-secondary)', lineHeight: 1.55 }}>{t.walletDesc}</div>
          <div className="copy-field" style={{ background: 'var(--surface)' }}>
            <div style={{ minWidth: 0 }}>
              <div className="copy-field-label">{networkDisplay} · {state.asset}</div>
              <div className="copy-field-val mono" style={{ fontSize: 12 }}>
                {state.receive_address}
              </div>
            </div>
          </div>
          {contractDisclosure}
          <button
            className="btn btn-primary btn-lg"
            disabled={walletBusy}
            onClick={onPayWithWallet}
            style={{ width: '100%' }}
          >
            <IconWallet size={16} />
            {walletBusy
              ? t.walletPaying
              : state.chain_family === 'tron'
                ? t.connectAndPayTron
                : t.connectAndPayEVM}
          </button>
          {mobileLinks.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ fontSize: 11.5, color: 'var(--muted)' }}>{t.mobileDeepLinkTitle}</div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                {mobileLinks.map((lnk) => (
                  <a
                    key={lnk.id}
                    href={lnk.href}
                    className="btn btn-secondary btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    {lnk.label} <IconExternal size={12} />
                  </a>
                ))}
              </div>
            </div>
          )}
          {walletErr && (
            <div className="callout callout-warn" style={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap' }}>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <IconAlert size={15} />
                <span>{walletErr}</span>
              </span>
              <button className="btn btn-secondary btn-sm" onClick={() => setPayMode('transfer')}>
                {t.modeTransfer}
              </button>
            </div>
          )}
          {walletTxHash && (
            <div className="callout callout-success" style={{ flexDirection: 'column', gap: 4 }}>
              <strong>{t.walletBroadcasted}</strong>
              <span className="mono" style={{ fontSize: 11.5, wordBreak: 'break-all' }}>{walletTxHash}</span>
            </div>
          )}
        </div>
      )}

      {/* Connection / Live Listening Status */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          gap: 8,
          fontSize: 12,
          color: connMode === 'offline' ? 'var(--danger)' : connMode === 'polling' ? 'var(--warn)' : 'var(--muted)',
        }}
      >
        {connMode === 'live' && (
          <>
            <span className="pulse-dot" />
            <span>{t.listening}</span>
          </>
        )}
        {connMode === 'polling' && (
          <>
            <IconRefresh size={13} className="spin" />
            <span>{t.connPolling}</span>
          </>
        )}
        {connMode === 'offline' && (
          <>
            <IconWifiOff size={13} />
            <span>{t.connOffline}</span>
            <button className="btn btn-ghost btn-sm" style={{ height: 24, padding: '0 8px' }} onClick={onRetryConnection}>
              {t.retryBtn}
            </button>
          </>
        )}
      </div>
    </div>
  );
}
