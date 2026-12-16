import React from 'react';
import { EmptyState } from '../../lib/ui';
import { safeHttpUrl } from '../../lib/utils';
import {
  ChainDot,
  IconAlert,
  IconCheck,
  IconChevronDown,
  IconChevronRight,
  IconCopy,
  IconExternal,
  IconPlus,
  IconRefresh,
} from '../../icons';
import type { AdminStrings } from '../i18n';
import type { ChainConfigItem, ChainConfigToken, Lang } from '../types';

type ChainsTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  chainConfigs: ChainConfigItem[];
  expandedChains: Record<string, boolean>;
  setExpandedChains: React.Dispatch<React.SetStateAction<Record<string, boolean>>>;
  pendingIds: Set<string>;
  copiedKey: string;
  copyVal: (key: string, val: string) => void;
  runTestChainRPC: (chainID: string) => void;
  openEditChain: (c: ChainConfigItem) => void;
  openAddToken: (c: ChainConfigItem) => void;
  toggleChainEnabled: (c: ChainConfigItem) => void;
  toggleTokenEnabled: (tk: ChainConfigToken) => void;
  deleteToken: (tk: ChainConfigToken) => void;
};

export function ChainsTab({
  lang,
  t,
  demoMode,
  chainConfigs,
  expandedChains,
  setExpandedChains,
  pendingIds,
  copiedKey,
  copyVal,
  runTestChainRPC,
  openEditChain,
  openAddToken,
  toggleChainEnabled,
  toggleTokenEnabled,
  deleteToken,
}: ChainsTabProps) {
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <div className="callout callout-warn">
        <IconAlert size={15} />
        <span>
          {lang === 'zh'
            ? '在此修改公链启停、RPC 节点、确认数或稳定币合约后会立即热重载扫块器与收银台，无需重启服务。未启用的公链默认折叠，点击即可展开。'
            : 'Changes hot-reload scanners and checkout immediately without restarting. Inactive chains are collapsed by default.'}
        </span>
      </div>
      {chainConfigs.map((c) => {
        const isExpanded = expandedChains[c.chain_id] ?? c.scanner_active;
        return (
          <div className="panel" key={c.chain_id} style={{ marginBottom: 0 }}>
            <div className="panel-header" style={{ flexWrap: 'wrap', gap: 12 }}>
              <button
                type="button"
                onClick={() => setExpandedChains((prev) => ({ ...prev, [c.chain_id]: !isExpanded }))}
                style={{
                  display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap',
                  background: 'transparent', border: 'none', padding: 0, cursor: 'pointer', textAlign: 'left', color: 'inherit',
                }}
                aria-expanded={isExpanded}
              >
                <span style={{ color: 'var(--muted)', display: 'inline-flex' }}>
                  {isExpanded ? <IconChevronDown size={15} /> : <IconChevronRight size={15} />}
                </span>
                <ChainDot chain={c.chain_id} />
                <div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <h3 className="panel-title" style={{ margin: 0 }}>{c.name}</h3>
                    <span className="badge badge-neutral mono">{c.token_standard}</span>
                    {c.evm_chain_id ? <span className="badge badge-neutral mono">ChainID {c.evm_chain_id}</span> : null}
                    <span className={c.scanner_active ? 'badge badge-success' : 'badge badge-neutral'}>
                      {c.scanner_active ? (lang === 'zh' ? '扫块运行中' : 'Scanner Live') : (lang === 'zh' ? '已停用' : 'Disabled')}
                    </span>
                    <span style={{ fontSize: 11.5, color: 'var(--muted)' }}>
                      {c.tokens.length} {lang === 'zh' ? '个代币' : 'tokens'}
                    </span>
                  </div>
                  <div className="panel-subtitle mono" style={{ marginTop: 4 }}>
                    RPC: {c.rpc_urls.length > 0 ? c.rpc_urls[0] : (lang === 'zh' ? '未配置' : 'Not configured')}
                    {c.rpc_urls.length > 1 ? ` (+${c.rpc_urls.length - 1})` : ''}
                    {' · '}
                    {lang === 'zh' ? `确认数 ${c.required_confirmations}` : `${c.required_confirmations} confs`}
                    {c.family === 'tron' && c.has_api_key ? ' · API Key ✓' : ''}
                  </div>
                </div>
              </button>
              <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                <button
                  className="btn btn-secondary btn-sm"
                  disabled={pendingIds.has(`rpc-${c.chain_id}`) || c.rpc_urls.length === 0}
                  onClick={() => runTestChainRPC(c.chain_id)}
                >
                  {pendingIds.has(`rpc-${c.chain_id}`) ? <IconRefresh size={12} className="spin" /> : null}
                  {lang === 'zh' ? '测试 RPC' : 'Test RPC'}
                </button>
                <button className="btn btn-secondary btn-sm" disabled={demoMode} onClick={() => openEditChain(c)}>
                  {lang === 'zh' ? '配置 RPC / 参数' : 'Configure'}
                </button>
                <button className="btn btn-secondary btn-sm" disabled={demoMode} onClick={() => openAddToken(c)}>
                  <IconPlus size={13} /> {lang === 'zh' ? '添加稳定币' : 'Add Token'}
                </button>
                <button
                  className={`btn btn-sm ${c.is_enabled ? 'btn-danger' : 'btn-primary'}`}
                  disabled={demoMode || pendingIds.has(`ch-${c.chain_id}`)}
                  onClick={() => toggleChainEnabled(c)}
                >
                  {c.is_enabled ? t.inactive : t.active}
                </button>
              </div>
            </div>
            {isExpanded && (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>{lang === 'zh' ? '币种' : 'Symbol'}</th>
                      <th>{lang === 'zh' ? '合约地址（支付页展示给用户核验）' : 'Contract Address'}</th>
                      <th>Decimals</th>
                      <th>{lang === 'zh' ? '状态' : 'Status'}</th>
                      <th>{lang === 'zh' ? '操作' : 'Actions'}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {c.tokens.map((tk) => (
                      <tr key={tk.id}>
                        <td style={{ fontWeight: 600 }}>
                          {tk.symbol}
                          {tk.aliases && tk.aliases.length > 0 && (
                            <span style={{ fontSize: 11, color: 'var(--muted)', fontWeight: 400, marginLeft: 6 }}>
                              ({tk.aliases.join(', ')})
                            </span>
                          )}
                        </td>
                        <td>
                          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                            <span className="mono" style={{ fontSize: 12 }}>{tk.contract_address}</span>
                            <button className="btn btn-ghost btn-sm" style={{ padding: '0 5px' }} onClick={() => copyVal(tk.id, tk.contract_address)}>
                              {copiedKey === tk.id ? <IconCheck size={12} /> : <IconCopy size={12} />}
                            </button>
                            {safeHttpUrl(tk.explorer_token_url) && (
                              <a
                                href={safeHttpUrl(tk.explorer_token_url)}
                                target="_blank"
                                rel="noreferrer"
                                className="btn btn-ghost btn-sm"
                                style={{ padding: '0 5px', textDecoration: 'none' }}
                              >
                                <IconExternal size={12} />
                              </a>
                            )}
                          </div>
                        </td>
                        <td className="mono">{tk.decimals}</td>
                        <td>
                          <span className={tk.is_enabled ? 'badge badge-success' : 'badge badge-neutral'}>
                            {tk.is_enabled ? t.active : t.inactive}
                          </span>
                        </td>
                        <td>
                          <div style={{ display: 'flex', gap: 6 }}>
                            <button className="btn btn-secondary btn-sm" disabled={demoMode || pendingIds.has(`tk-${tk.id}`)} onClick={() => toggleTokenEnabled(tk)}>
                              {tk.is_enabled ? t.inactive : t.active}
                            </button>
                            <button className="btn btn-danger btn-sm" disabled={demoMode} onClick={() => deleteToken(tk)}>
                              {t.delete}
                            </button>
                          </div>
                        </td>
                      </tr>
                    ))}
                    {c.tokens.length === 0 && (
                      <tr>
                        <td colSpan={5}>
                          <EmptyState
                            title={lang === 'zh' ? '该链尚未添加稳定币' : 'No Tokens Configured'}
                            action={!demoMode ? { label: lang === 'zh' ? '添加稳定币' : 'Add Token', onClick: () => openAddToken(c) } : undefined}
                          />
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
