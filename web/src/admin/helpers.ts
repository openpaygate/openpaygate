import type { NavPage } from './types';

export const VALID_PAGES: NavPage[] = [
  'overview',
  'projects',
  'wallets',
  'chains',
  'orders',
  'orphans',
  'webhooks',
  'settings',
  'security',
];

export function readPageFromURL(): NavPage {
  const tab = new URLSearchParams(window.location.search).get('tab');
  return tab && VALID_PAGES.includes(tab as NavPage) ? (tab as NavPage) : 'overview';
}

export function detectAddressFamily(raw: string): { family: 'evm' | 'tron' | 'solana' | null; valid: boolean } {
  const v = raw.trim();
  if (!v) return { family: null, valid: true };
  if (/^0x[0-9a-fA-F]{40}$/.test(v)) return { family: 'evm', valid: true };
  if (/^T[1-9A-HJ-NP-Za-km-z]{33}$/.test(v)) return { family: 'tron', valid: true };
  if (/^[1-9A-HJ-NP-Za-km-z]{32,44}$/.test(v) && !v.startsWith('0x')) return { family: 'solana', valid: true };
  return { family: null, valid: false };
}

export function buildOrdersExportURL(params: { projectId?: string; status?: string; query?: string }): string {
  const sp = new URLSearchParams();
  if (params.projectId) sp.set('project_id', params.projectId);
  if (params.status) sp.set('status', params.status);
  if (params.query) sp.set('q', params.query);
  const qs = sp.toString();
  return qs ? `/admin/api/orders/export.csv?${qs}` : '/admin/api/orders/export.csv';
}
