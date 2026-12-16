import React from 'react';
import { EmptyState } from '../../lib/ui';
import { ChainDot, IconWallet } from '../../icons';
import type { AdminStrings } from '../i18n';
import type { CatalogChain, ChainConfigItem, Lang, NavPage } from '../types';

type WalletsTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  wallets: any[];
  chainCatalog: CatalogChain[];
  chainConfigs: ChainConfigItem[];
  pendingIds: Set<string>;
  projectNameById: (id: string) => string;
  setPage: (p: NavPage) => void;
  openEditChain: (c: ChainConfigItem) => void;
  toggleWallet: (w: any) => void;
  deleteWallet: (w: any) => void;
  onAddWallet: () => void;
};

export function WalletsTab({
  lang,
  t,
  demoMode,
  wallets,
  chainCatalog,
  chainConfigs,
  pendingIds,
  projectNameById,
  setPage,
  openEditChain,
  toggleWallet,
  deleteWallet,
  onAddWallet,
}: WalletsTabProps) {
  return (
    <div className="panel">
      <div className="panel-header">
        <div>
          <h3 className="panel-title">{t.titleWallets}</h3>
          <div className="panel-subtitle">Watch-only public addresses · Zero private keys stored</div>
        </div>
      </div>
      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr><th>Project</th><th>Chain / Asset</th><th>Public Address</th><th>Mode</th><th>Status</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {wallets.map((w) => {
              const cm = chainCatalog.find((c) => c.id === w.Chain);
              const tm = cm?.tokens.find((tk) => tk.symbol === w.Asset);
              const cfg = chainConfigs.find((c) => c.chain_id === w.Chain);
              return (
                <tr key={w.ID}>
                  <td style={{ fontWeight: 500 }}>{projectNameById(w.ProjectID)}</td>
                  <td>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontWeight: 500 }}>
                        <ChainDot chain={w.Chain} /> {cm ? `${cm.name} (${cm.token_standard})` : w.Chain.toUpperCase()} / {w.Asset}
                      </span>
                      {tm && (
                        <span className="mono" style={{ fontSize: 11, color: 'var(--muted)' }}>
                          {tm.contract_address.slice(0, 8)}...{tm.contract_address.slice(-6)}
                        </span>
                      )}
                    </div>
                  </td>
                  <td className="mono" style={{ fontSize: 12 }}>{w.Address}</td>
                  <td><span className="badge badge-neutral">{w.Mode}</span></td>
                  <td>
                    <div style={{ display: 'flex', gap: 5, alignItems: 'center', flexWrap: 'wrap' }}>
                      <span className={w.IsEnabled ? 'badge badge-success' : 'badge badge-danger'}>
                        {w.IsEnabled ? t.active : t.inactive}
                      </span>
                      {cm && !cm.scanner_active && (
                        <button
                          type="button"
                          className="badge badge-warn"
                          style={{ cursor: 'pointer' }}
                          onClick={() => {
                            setPage('chains');
                            if (cfg) openEditChain(cfg);
                          }}
                          title={lang === 'zh' ? '该链未配置 RPC 扫块器，点击立即配置' : 'RPC scanner off; click to configure'}
                        >
                          {lang === 'zh' ? '未启扫块 · 去配置' : 'RPC Off · Fix'}
                        </button>
                      )}
                    </div>
                  </td>
                  <td>
                    <div style={{ display: 'flex', gap: 6 }}>
                      <button className="btn btn-secondary btn-sm" disabled={demoMode || pendingIds.has(`w-${w.ID}`)} onClick={() => toggleWallet(w)}>
                        {w.IsEnabled ? t.inactive : t.active}
                      </button>
                      <button className="btn btn-danger btn-sm" disabled={demoMode} onClick={() => deleteWallet(w)}>{t.delete}</button>
                    </div>
                  </td>
                </tr>
              );
            })}
            {wallets.length === 0 && (
              <tr>
                <td colSpan={6}>
                  <EmptyState
                    icon={<IconWallet size={20} />}
                    title={lang === 'zh' ? '尚未绑定观察钱包' : 'No Watch-Only Wallets'}
                    description={lang === 'zh' ? '只需填写您的冷钱包/热钱包公钥地址，系统绝不接触私钥。' : 'Add your own public wallet addresses — OpenPayGate never touches private keys.'}
                    action={!demoMode ? { label: t.ctaAddWallet, onClick: onAddWallet } : undefined}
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
