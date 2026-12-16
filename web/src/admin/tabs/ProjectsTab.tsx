import React from 'react';
import { EmptyState, formatDurationHuman } from '../../lib/ui';
import { IconCheck, IconCopy, IconFolder } from '../../icons';
import type { AdminStrings } from '../i18n';
import type { Lang } from '../types';

type ProjectsTabProps = {
  lang: Lang;
  t: AdminStrings;
  demoMode: boolean;
  projects: any[];
  copiedKey: string;
  pendingIds: Set<string>;
  copyVal: (key: string, val: string) => void;
  openEditProject: (p: any) => void;
  toggleProjectEasyPay: (p: any) => void;
  rotateProjectSecrets: (p: any) => void;
  onNewProject: () => void;
};

export function ProjectsTab({
  lang,
  t,
  demoMode,
  projects,
  copiedKey,
  pendingIds,
  copyVal,
  openEditProject,
  toggleProjectEasyPay,
  rotateProjectSecrets,
  onNewProject,
}: ProjectsTabProps) {
  return (
    <div className="panel">
      <div className="panel-header">
        <div>
          <h3 className="panel-title">{t.titleProjects}</h3>
          <div className="panel-subtitle">API Key · HMAC Webhook · EasyPay · Order TTL / Grace Period</div>
        </div>
      </div>
      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr><th>Name</th><th>API Key (PID)</th><th>Webhook URL</th><th>TTL / Grace</th><th>EasyPay</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {projects.map((p) => (
              <tr key={p.ID}>
                <td style={{ fontWeight: 600 }}>{p.Name}</td>
                <td>
                  <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                    <span className="mono" style={{ fontSize: 12 }}>{p.APIKey}</span>
                    <button className="btn btn-ghost btn-sm" style={{ padding: '0 6px' }} onClick={() => copyVal(p.ID, p.APIKey)}>
                      {copiedKey === p.ID ? <IconCheck size={13} /> : <IconCopy size={13} />}
                    </button>
                  </div>
                </td>
                <td className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)', maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis' }}>
                  {p.WebhookURL || '-'}
                </td>
                <td style={{ fontSize: 12 }} title={`${p.OrderTTLSeconds || 1800}s / ${p.GracePeriodSeconds ?? 1800}s`}>
                  <span className="mono">{formatDurationHuman(p.OrderTTLSeconds || 1800, lang)}</span>
                  <span style={{ color: 'var(--muted)' }}> / {formatDurationHuman(p.GracePeriodSeconds ?? 1800, lang)}</span>
                </td>
                <td>
                  <span className={p.EasyPayEnabled ? 'badge badge-success' : 'badge badge-neutral'}>
                    {p.EasyPayEnabled ? t.enabled : t.disabled}
                  </span>
                </td>
                <td>
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                    <button className="btn btn-secondary btn-sm" disabled={demoMode} onClick={() => openEditProject(p)}>{t.edit}</button>
                    <button className="btn btn-secondary btn-sm" disabled={demoMode || pendingIds.has(`ep-${p.ID}`)} onClick={() => toggleProjectEasyPay(p)}>
                      EasyPay {p.EasyPayEnabled ? 'OFF' : 'ON'}
                    </button>
                    <button className="btn btn-danger btn-sm" disabled={demoMode} onClick={() => rotateProjectSecrets(p)}>
                      {t.rotateSecrets}
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {projects.length === 0 && (
              <tr>
                <td colSpan={6}>
                  <EmptyState
                    icon={<IconFolder size={20} />}
                    title={lang === 'zh' ? '还没有商户项目' : 'No Merchant Projects'}
                    description={lang === 'zh' ? '每个项目拥有独立的 API Key、Webhook 密钥与观察钱包池，支持多站点隔离。' : 'Each project gets isolated API keys, webhook secrets, and watch-only wallets.'}
                    action={!demoMode ? { label: t.ctaNewProject, onClick: onNewProject } : undefined}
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
