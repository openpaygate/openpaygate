import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  AdminBootSkeleton,
  CollapsibleSection,
  ConfirmDialog,
  DashboardSkeleton,
  Modal,
  ToastItem,
  ToastMessage,
  formatDurationHuman,
  safeFetchJSON,
} from './lib/ui';
import { copyToClipboard, safeHttpUrl } from './lib/utils';
import { CommandItem, CommandPalette, ShortcutsModal } from './components/CommandPalette';
import { OrderDrawer, WebhookDrawer } from './components/OrderDrawer';
import {
  IconAlert,
  IconCheck,
  IconCommand,
  IconCopy,
  IconDownload,
  IconExternal,
  IconFolder,
  IconLogOut,
  IconLogo,
  IconMoon,
  IconOverview,
  IconPlus,
  IconReceipt,
  IconRefresh,
  IconSearch,
  IconShield,
  IconSun,
  IconWallet,
  IconWebhook,
} from './icons';
import { AdminAuthView } from './admin/AdminAuthView';
import { buildOrdersExportURL, detectAddressFamily, readPageFromURL } from './admin/helpers';
import { ADMIN_I18N as I18N } from './admin/i18n';
import type { CatalogChain, ChainConfigItem, ChainConfigToken, Lang, ModalKind, NavPage, ScannerHealth } from './admin/types';
import { ChainsTab } from './admin/tabs/ChainsTab';
import { OrdersTab } from './admin/tabs/OrdersTab';
import { OrphansTab } from './admin/tabs/OrphansTab';
import { OverviewTab } from './admin/tabs/OverviewTab';
import { ProjectsTab } from './admin/tabs/ProjectsTab';
import { SecurityTab } from './admin/tabs/SecurityTab';
import { SettingsTab } from './admin/tabs/SettingsTab';
import { WalletsTab } from './admin/tabs/WalletsTab';
import { WebhooksTab } from './admin/tabs/WebhooksTab';

export default function AdminPage({
  theme,
  onToggleTheme,
  demoMode = false,
}: {
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
  demoMode?: boolean;
}) {
  const [lang, setLang] = useState<Lang>(() => {
    const saved = localStorage.getItem('opg_admin_lang');
    if (saved === 'en' || saved === 'zh') return saved;
    return navigator.language.toLowerCase().startsWith('zh') ? 'zh' : 'en';
  });
  const t = I18N[lang];
  const toggleLang = () => {
    const next: Lang = lang === 'zh' ? 'en' : 'zh';
    setLang(next);
    localStorage.setItem('opg_admin_lang', next);
  };

  const [initialized, setInitialized] = useState<boolean | null>(null);
  const [csrf, setCsrf] = useState('');
  const [authed, setAuthed] = useState(false);
  const [totpEnabled, setTotpEnabled] = useState(false);
  const [usingExampleKey, setUsingExampleKey] = useState(false);
  const [page, setPageState] = useState<NavPage>(readPageFromURL);
  const [modal, setModal] = useState<ModalKind>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [dashboardLoaded, setDashboardLoaded] = useState(false);

  // Spatial continuity: keep URL query synced with active tab, order filters, and inspector drawer.
  const setPage = (next: NavPage) => {
    setPageState(next);
    setSelectedRowIdx(-1);
    const url = new URL(window.location.href);
    if (next === 'overview') url.searchParams.delete('tab');
    else url.searchParams.set('tab', next);
    if (next !== 'orders') {
      url.searchParams.delete('q');
      url.searchParams.delete('status');
      url.searchParams.delete('project_id');
    }
    window.history.pushState({ tab: next }, '', url.toString());
  };

  const syncOrderIdToURL = (orderId: string | null) => {
    const url = new URL(window.location.href);
    if (orderId) url.searchParams.set('order_id', orderId);
    else url.searchParams.delete('order_id');
    window.history.replaceState(null, '', url.toString());
  };

  const openOrderDrawer = (o: any) => {
    setInspectedOrder(o);
    syncOrderIdToURL(o?.ID || null);
  };

  const closeOrderDrawer = () => {
    setInspectedOrder(null);
    syncOrderIdToURL(null);
  };

  useEffect(() => {
    const onPop = () => {
      const nextPage = readPageFromURL();
      const sp = new URLSearchParams(window.location.search);
      const q = sp.get('q') || '';
      const st = sp.get('status') || 'all';
      const projId = sp.get('project_id') || '';
      setPageState(nextPage);
      setOrderQuery(q);
      setOrderStatus(st);
      setOrderProjectId(projId);
      if (!sp.get('order_id')) setInspectedOrder(null);
      if (nextPage === 'orders') {
        void fetchOrders(q, st, 0, projId);
      }
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  // Auth form
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [totpCode, setTotpCode] = useState('');
  const [totpRequired, setTotpRequired] = useState(false);
  const [authErr, setAuthErr] = useState('');

  // Enhanced UX states: Toast/Undo, ConfirmDialog, Inspector Drawers, CommandPalette, Keyboard nav, Progressive disclosure
  const [toast, setToast] = useState<ToastMessage | null>(null);
  const [copiedKey, setCopiedKey] = useState('');
  const [pendingIds, setPendingIds] = useState<Set<string>>(() => new Set());
  const [confirmState, setConfirmState] = useState<{
    title: string;
    description: string;
    consequences?: string[];
    confirmLabel: string;
    danger?: boolean;
    onConfirm: () => Promise<void> | void;
  } | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const [inspectedOrder, setInspectedOrder] = useState<any | null>(null);
  const [inspectedWebhook, setInspectedWebhook] = useState<any | null>(null);
  const [cmdkOpen, setCmdkOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [selectedRowIdx, setSelectedRowIdx] = useState(-1);
  const [expandedChains, setExpandedChains] = useState<Record<string, boolean>>({});
  const [onboardingDismissed, setOnboardingDismissed] = useState<boolean>(() => localStorage.getItem('opg_onboarding_dismissed') === '1');
  const [secretTab, setSecretTab] = useState<'raw' | 'env' | 'easypay'>('raw');
  const orderSearchRef = useRef<HTMLInputElement>(null);
  const pendingUndoRef = useRef<{ timer: number; commit: (keepalive?: boolean) => void; undo: () => void } | null>(null);
  const toastTimerRef = useRef<number | null>(null);

  const [scanners, setScanners] = useState<ScannerHealth[]>([]);
  const [chainCatalog, setChainCatalog] = useState<CatalogChain[]>([]);
  const [chainConfigs, setChainConfigs] = useState<ChainConfigItem[]>([]);
  const [projects, setProjects] = useState<any[]>([]);
  const [wallets, setWallets] = useState<any[]>([]);
  const [orders, setOrders] = useState<any[]>([]);
  const [ordersTotal, setOrdersTotal] = useState(0);
  const [orderQuery, setOrderQuery] = useState(() => new URLSearchParams(window.location.search).get('q') || '');
  const [orderStatus, setOrderStatus] = useState(() => new URLSearchParams(window.location.search).get('status') || 'all');
  const [orderProjectId, setOrderProjectId] = useState(() => new URLSearchParams(window.location.search).get('project_id') || '');
  const [orderOffset, setOrderOffset] = useState(0);
  const orderLimit = 20;

  const [orphans, setOrphans] = useState<any[]>([]);
  const [webhooks, setWebhooks] = useState<any[]>([]);

  // Modal forms
  const [projName, setProjName] = useState('');
  const [webhookURL, setWebhookURL] = useState('');
  const [easyPayEnabled, setEasyPayEnabled] = useState(false);
  const [createdSecrets, setCreatedSecrets] = useState<any>(null);

  const [editProjID, setEditProjID] = useState('');
  const [editProjName, setEditProjName] = useState('');
  const [editProjWebhook, setEditProjWebhook] = useState('');
  const [editProjTTL, setEditProjTTL] = useState('1800');
  const [editProjGrace, setEditProjGrace] = useState('1800');

  const [walletProjID, setWalletProjID] = useState('');
  const [walletChain, setWalletChain] = useState('tron');
  const [walletAsset, setWalletAsset] = useState('USDT');
  const [walletAddr, setWalletAddr] = useState('');

  const [testProjID, setTestProjID] = useState('');
  const [testAmount, setTestAmount] = useState('19.90');
  const [testChain, setTestChain] = useState('');
  const [testAsset, setTestAsset] = useState('USDT');
  const [testCheckoutURL, setTestCheckoutURL] = useState('');

  // Chain / Token config modals
  const [editChain, setEditChain] = useState<ChainConfigItem | null>(null);
  const [editChainRPCs, setEditChainRPCs] = useState('');
  const [editChainAPIKey, setEditChainAPIKey] = useState('');
  const [editChainConfs, setEditChainConfs] = useState('15');
  const [editChainLookback, setEditChainLookback] = useState('20');
  const [editChainMaxRange, setEditChainMaxRange] = useState('200');
  const [editChainEnabled, setEditChainEnabled] = useState(true);
  const [rpcTestResult, setRpcTestResult] = useState<{ ok: boolean; latest_block?: number; latency_ms?: number; error?: string } | null>(null);
  const [rpcTesting, setRpcTesting] = useState(false);

  const [addTokenChain, setAddTokenChain] = useState<ChainConfigItem | null>(null);
  const [newTokSymbol, setNewTokSymbol] = useState('');
  const [newTokContract, setNewTokContract] = useState('');
  const [newTokDecimals, setNewTokDecimals] = useState('6');
  const [newTokAliases, setNewTokAliases] = useState('');
  const [newTokEnabled, setNewTokEnabled] = useState(true);
  const [probingToken, setProbingToken] = useState(false);

  const [newChainID, setNewChainID] = useState('');
  const [newChainName, setNewChainName] = useState('');
  const [newChainEVMID, setNewChainEVMID] = useState('');
  const [newChainStd, setNewChainStd] = useState('ERC-20');
  const [newChainRPCs, setNewChainRPCs] = useState('');
  const [newChainTxExp, setNewChainTxExp] = useState('');
  const [newChainTokExp, setNewChainTokExp] = useState('');
  const [newChainConfs, setNewChainConfs] = useState('20');
  const [newChainEnabled, setNewChainEnabled] = useState(true);

  const [bindOrderIDs, setBindOrderIDs] = useState<Record<string, string>>({});

  // System Settings state
  const [rateMarkupBps, setRateMarkupBps] = useState('0');
  const [rateOverridesText, setRateOverridesText] = useState('');
  const [tgEnabled, setTgEnabled] = useState(false);
  const [tgBotToken, setTgBotToken] = useState('');
  const [tgChatID, setTgChatID] = useState('');
  const [hasTgToken, setHasTgToken] = useState(false);
  const [scannerIntervalSec, setScannerIntervalSec] = useState('4');
  const [scannerIdleIntervalSec, setScannerIdleIntervalSec] = useState('15');
  const [previewFiat, setPreviewFiat] = useState('CNY');
  const [previewAmount, setPreviewAmount] = useState('100');
  const [ratePreview, setRatePreview] = useState<{
    fiat_currency: string;
    fiat_amount: string;
    fiat_per_usd: string;
    estimated_usd: string;
  } | null>(null);
  const [tgTesting, setTgTesting] = useState(false);

  // Security page state
  const [curPass, setCurPass] = useState('');
  const [newPass, setNewPass] = useState('');
  const [totpSetup, setTotpSetup] = useState<{ secret: string; otpauth_uri: string } | null>(null);
  const [totpVerifyCode, setTotpVerifyCode] = useState('');
  const [disableTotpPass, setDisableTotpPass] = useState('');

  const setPending = (key: string, on: boolean) => {
    setPendingIds((prev) => {
      const next = new Set(prev);
      if (on) next.add(key);
      else next.delete(key);
      return next;
    });
  };

  const showToast = (kind: 'success' | 'error', text: string) => {
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    const id = String(Date.now());
    setToast({ id, kind, text });
    toastTimerRef.current = window.setTimeout(() => setToast((cur) => (cur?.id === id ? null : cur)), 3600);
  };

  /** Undo-over-confirmation: optimistically apply UI change, delay commit for 5s with Undo button & Cmd/Ctrl+Z. */
  const scheduleUndoable = ({
    text,
    applyOptimistic,
    rollback,
    commit,
    durationMs = 5000,
  }: {
    text: string;
    applyOptimistic: () => void;
    rollback: () => void;
    commit: (keepalive?: boolean) => Promise<void>;
    durationMs?: number;
  }) => {
    // Flush any previous pending destructive action immediately before scheduling a new one.
    if (pendingUndoRef.current) {
      window.clearTimeout(pendingUndoRef.current.timer);
      const prevCommit = pendingUndoRef.current.commit;
      pendingUndoRef.current = null;
      prevCommit(false);
    }
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);

    applyOptimistic();

    const doCommit = (keepalive = false) => {
      pendingUndoRef.current = null;
      void commit(keepalive);
    };
    const doUndo = () => {
      if (pendingUndoRef.current) {
        window.clearTimeout(pendingUndoRef.current.timer);
        pendingUndoRef.current = null;
      }
      rollback();
      showToast('success', lang === 'zh' ? '已撤销操作' : 'Action undone');
    };

    const timer = window.setTimeout(() => {
      setToast((cur) => (cur?.kind === 'undo' ? null : cur));
      doCommit(false);
    }, durationMs);

    pendingUndoRef.current = { timer, commit: doCommit, undo: doUndo };
    setToast({
      id: String(Date.now()),
      kind: 'undo',
      text,
      undoLabel: lang === 'zh' ? '撤销' : 'Undo',
      durationMs,
      onUndo: doUndo,
    });
  };

  // Flush pending undoable commit with keepalive=true if user leaves page before timer completes.
  useEffect(() => {
    const onUnload = () => {
      if (pendingUndoRef.current) {
        window.clearTimeout(pendingUndoRef.current.timer);
        const fn = pendingUndoRef.current.commit;
        pendingUndoRef.current = null;
        fn(true);
      }
    };
    window.addEventListener('beforeunload', onUnload);
    return () => window.removeEventListener('beforeunload', onUnload);
  }, []);

  const copyVal = (key: string, val: string) => {
    void copyToClipboard(val);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(''), 1500);
  };

  const fetchOrders = async (q = orderQuery, st = orderStatus, off = orderOffset, projId = orderProjectId) => {
    const params = new URLSearchParams({
      limit: String(orderLimit),
      offset: String(off),
    });
    if (st && st !== 'all') params.set('status', st);
    if (q.trim()) params.set('q', q.trim());
    if (projId) params.set('project_id', projId);
    // Keep order filters reflected in URL for spatial continuity without polluting history stack.
    if (window.location.search.includes('tab=orders')) {
      const url = new URL(window.location.href);
      if (q.trim()) url.searchParams.set('q', q.trim());
      else url.searchParams.delete('q');
      if (st && st !== 'all') url.searchParams.set('status', st);
      else url.searchParams.delete('status');
      if (projId) url.searchParams.set('project_id', projId);
      else url.searchParams.delete('project_id');
      window.history.replaceState(null, '', url.toString());
    }
    const ordRes = await safeFetchJSON(`/admin/api/orders?${params.toString()}`);
    if (ordRes.ok) {
      setOrders(ordRes.data.items || []);
      setOrdersTotal(ordRes.data.total ?? (ordRes.data.items || []).length);
    }
  };

  type ResourceKey = 'health' | 'catalog' | 'chains' | 'settings' | 'projects' | 'wallets' | 'orphans' | 'webhooks' | 'orders';

  // Targeted resource refresh replaces the 11-request loadDashboard() waterfall after every single mutation.
  const refreshResources = async (targets: ResourceKey[]) => {
    const jobs: Promise<void>[] = [];
    for (const k of targets) {
      switch (k) {
        case 'health':
          jobs.push(safeFetchJSON('/admin/api/health/scanners').then((r) => { if (r.ok) setScanners(r.data.items || []); }));
          break;
        case 'catalog':
          jobs.push(safeFetchJSON('/admin/api/catalog/chains').then((r) => { if (r.ok) setChainCatalog(r.data.items || []); }));
          break;
        case 'chains':
          jobs.push(safeFetchJSON('/admin/api/chains').then((r) => { if (r.ok) setChainConfigs(r.data.items || []); }));
          break;
        case 'settings':
          jobs.push(safeFetchJSON('/admin/api/settings').then((r) => {
            if (!r.ok) return;
            setRateMarkupBps(String(r.data.rate_markup_bps ?? 0));
            const ov = r.data.rate_fixed_overrides || {};
            setRateOverridesText(Object.entries(ov).sort(([a], [b]) => a.localeCompare(b)).map(([ck, v]) => `${ck}=${v}`).join('\n'));
            setTgEnabled(Boolean(r.data.telegram_enabled));
            setTgChatID(r.data.telegram_chat_id || '');
            setHasTgToken(Boolean(r.data.has_telegram_token));
            setScannerIntervalSec(String(r.data.scanner_interval_seconds ?? 4));
            setScannerIdleIntervalSec(String(r.data.scanner_idle_interval_seconds ?? 15));
          }));
          break;
        case 'projects':
          jobs.push(safeFetchJSON('/admin/api/projects').then((r) => {
            if (!r.ok) return;
            const items = r.data.items || [];
            setProjects(items);
            if (items.length > 0) {
              setWalletProjID((prev) => prev || items[0].ID);
              setTestProjID((prev) => prev || items[0].ID);
            }
          }));
          break;
        case 'wallets':
          jobs.push(safeFetchJSON('/admin/api/wallets').then((r) => { if (r.ok) setWallets(r.data.items || []); }));
          break;
        case 'orphans':
          jobs.push(safeFetchJSON('/admin/api/transactions/unmatched').then((r) => { if (r.ok) setOrphans(r.data.items || []); }));
          break;
        case 'webhooks':
          jobs.push(safeFetchJSON('/admin/api/webhooks').then((r) => { if (r.ok) setWebhooks(r.data.items || []); }));
          break;
        case 'orders':
          jobs.push(fetchOrders());
          break;
      }
    }
    await Promise.all(jobs);
  };

  const loadDashboard = async () => {
    setRefreshing(true);
    try {
      const [st, me] = await Promise.all([safeFetchJSON('/admin/api/status'), safeFetchJSON('/admin/api/me')]);
      if (st.ok) setInitialized(Boolean(st.data.initialized));
      if (!me.ok) {
        setAuthed(false);
        return;
      }
      setCsrf(me.data.csrf_token || '');
      setTotpEnabled(Boolean(me.data.totp_enabled));
      setUsingExampleKey(Boolean(me.data.using_example_key));
      setAuthed(true);
      await refreshResources(['health', 'catalog', 'chains', 'settings', 'projects', 'wallets', 'orphans', 'webhooks', 'orders']);
      setDashboardLoaded(true);
    } finally {
      setRefreshing(false);
    }
  };

  useEffect(() => {
    loadDashboard();
  }, []);

  const selectedWalletChainMeta = useMemo(
    () => chainCatalog.find((c) => c.id === walletChain) || chainCatalog[0] || null,
    [chainCatalog, walletChain]
  );

  const selectedWalletTokenMeta = useMemo(
    () => selectedWalletChainMeta?.tokens.find((tk) => tk.symbol === walletAsset) || selectedWalletChainMeta?.tokens[0] || null,
    [selectedWalletChainMeta, walletAsset]
  );

  const selectedTestChainMeta = useMemo(
    () => chainCatalog.find((c) => c.id === testChain) || null,
    [chainCatalog, testChain]
  );

  const handleWalletChainChange = (nextChain: string) => {
    setWalletChain(nextChain);
    const meta = chainCatalog.find((c) => c.id === nextChain);
    if (meta && meta.tokens.length > 0 && !meta.tokens.some((tk) => tk.symbol === walletAsset)) {
      setWalletAsset(meta.tokens[0].symbol);
    }
  };

  const handleTestChainChange = (nextChain: string) => {
    setTestChain(nextChain);
    const meta = chainCatalog.find((c) => c.id === nextChain);
    if (meta && meta.tokens.length > 0 && !meta.tokens.some((tk) => tk.symbol === testAsset)) {
      setTestAsset(meta.tokens[0].symbol);
    }
  };

  const kpis = useMemo(() => {
    let paidCount = 0;
    let paidVolume = 0;
    for (const o of orders) {
      if (o.Status === 'paid' || o.Status === 'overpaid') {
        paidCount++;
        const n = parseFloat(o.PaidAmount || o.ExpectedAmount || '0');
        if (!Number.isNaN(n)) paidVolume += n;
      }
    }
    const enabledWallets = wallets.filter((w) => w.IsEnabled).length;
    return { paidCount, paidVolume, enabledWallets };
  }, [orders, wallets]);

  const doAuth = async (endpoint: '/admin/api/login' | '/admin/api/setup') => {
    setAuthErr('');
    const payload: any = { username, password };
    if (endpoint === '/admin/api/login' && totpCode.trim()) {
      payload.totp_code = totpCode.trim();
    }
    const res = await safeFetchJSON(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    if (!res.ok) {
      if (res.data.totp_required) {
        setTotpRequired(true);
      }
      setAuthErr(res.data.error || t.loginFailed);
      return;
    }
    if (endpoint === '/admin/api/setup') {
      setInitialized(true);
      await doAuth('/admin/api/login');
      return;
    }
    setPassword('');
    setTotpCode('');
    setTotpRequired(false);
    await loadDashboard();
  };

  const doDemoLogin = async () => {
    setAuthErr('');
    const res = await safeFetchJSON('/api/demo/admin-login', { method: 'POST' });
    if (!res.ok) {
      setAuthErr(res.data.error || 'Demo login failed');
      return;
    }
    await loadDashboard();
  };

  const logout = async () => {
    await safeFetchJSON('/admin/api/logout', { method: 'POST', headers: { 'X-CSRF-Token': csrf } });
    setAuthed(false);
    setDashboardLoaded(false);
  };

  // Unified CSRF-authenticated mutation helper eliminating ~350 lines of boilerplate and 11-request waterfalls.
  const apiMutate = async (
    url: string,
    method: 'POST' | 'PATCH' | 'DELETE',
    body?: any,
    errFallback = 'Request failed',
    keepalive = false
  ): Promise<any | null> => {
    const headers: Record<string, string> = { 'X-CSRF-Token': csrf };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    const res = await safeFetchJSON(url, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
      keepalive,
    });
    if (!res.ok) {
      if (!keepalive) showToast('error', res.data.error || errFallback);
      return null;
    }
    return res.data;
  };

  const createProject = async () => {
    const data = await apiMutate('/admin/api/projects', 'POST', { name: projName, webhook_url: webhookURL, easypay_enabled: easyPayEnabled }, 'Failed to create project');
    if (!data) return;
    setCreatedSecrets(data);
    setProjName('');
    setWebhookURL('');
    setEasyPayEnabled(false);
    setModal('show_secrets');
    showToast('success', `${data.name} created`);
    await refreshResources(['projects']);
  };

  const openEditProject = (p: any) => {
    setEditProjID(p.ID);
    setEditProjName(p.Name || '');
    setEditProjWebhook(p.WebhookURL || '');
    setEditProjTTL(String(p.OrderTTLSeconds || 1800));
    setEditProjGrace(String(p.GracePeriodSeconds ?? 1800));
    setModal('edit_project');
  };

  const saveEditProject = async () => {
    const data = await apiMutate(`/admin/api/projects/${editProjID}`, 'PATCH', {
      name: editProjName, webhook_url: editProjWebhook,
      order_ttl_seconds: parseInt(editProjTTL, 10), grace_period_seconds: parseInt(editProjGrace, 10),
    }, 'Update failed');
    if (!data) return;
    setModal(null);
    showToast('success', lang === 'zh' ? '项目配置已保存' : 'Project updated');
    await refreshResources(['projects']);
  };

  const rotateProjectSecrets = (p: any) => {
    setConfirmState({
      title: lang === 'zh' ? `轮换项目「${p.Name}」密钥` : `Rotate Secrets for "${p.Name}"`,
      description:
        lang === 'zh'
          ? '轮换后系统会立即生成一套新密钥并作废旧密钥，此操作不可撤销。'
          : 'This immediately generates fresh secrets and invalidates existing ones. This action cannot be undone.',
      consequences:
        lang === 'zh'
          ? [
              '当前 API Secret / Webhook Secret / EasyPay Secret 将立刻失效',
              '线上使用旧密钥发起的下单与回调验签将失败，请准备好同步更新业务端配置',
            ]
          : [
              'Current API Secret, Webhook Secret, and EasyPay Secret will stop working immediately',
              'Update your backend configuration right after rotation to prevent failed requests',
            ],
      confirmLabel: lang === 'zh' ? '确认立即轮换' : 'Rotate Secrets Now',
      danger: true,
      onConfirm: async () => {
        const data = await apiMutate(`/admin/api/projects/${p.ID}/rotate-secrets`, 'POST', undefined, 'Rotate failed');
        if (!data) return;
        setSecretTab('raw');
        setCreatedSecrets(data);
        setModal('show_secrets');
        showToast('success', lang === 'zh' ? '密钥已轮换，请立即保存新密钥' : 'Secrets rotated');
        await refreshResources(['projects']);
      },
    });
  };

  const toggleProjectEasyPay = async (p: any) => {
    const nextVal = !p.EasyPayEnabled;
    const prev = projects;
    setPending(`ep-${p.ID}`, true);
    setProjects((list) => list.map((item) => (item.ID === p.ID ? { ...item, EasyPayEnabled: nextVal } : item)));
    try {
      const data = await apiMutate(`/admin/api/projects/${p.ID}`, 'PATCH', { easypay_enabled: nextVal }, 'Update failed');
      if (!data) {
        setProjects(prev);
        return;
      }
      if (data.easypay_secret) {
        setSecretTab('easypay');
        setCreatedSecrets({ name: p.Name, api_key: p.APIKey, easypay_secret: data.easypay_secret });
        setModal('show_secrets');
      }
      showToast('success', `${p.Name} EasyPay ${nextVal ? 'ON' : 'OFF'}`);
      await refreshResources(['projects']);
    } finally {
      setPending(`ep-${p.ID}`, false);
    }
  };

  const addWallet = async () => {
    if (!walletProjID) return showToast('error', lang === 'zh' ? '请先选择所属项目' : 'Please select a project');
    const data = await apiMutate(`/admin/api/projects/${walletProjID}/wallets`, 'POST', { chain: walletChain, asset: walletAsset, address: walletAddr.trim() }, 'Failed to add wallet');
    if (!data) return;
    setWalletAddr('');
    setModal(null);
    showToast('success', `${walletChain.toUpperCase()} / ${walletAsset} added`);
    await refreshResources(['wallets']);
  };

  const toggleWallet = async (w: any) => {
    const nextVal = !w.IsEnabled;
    const prev = wallets;
    setPending(`w-${w.ID}`, true);
    setWallets((list) => list.map((item) => (item.ID === w.ID ? { ...item, IsEnabled: nextVal } : item)));
    try {
      if (!(await apiMutate(`/admin/api/wallets/${w.ID}`, 'PATCH', { is_enabled: nextVal }, 'Failed'))) {
        setWallets(prev);
        return;
      }
      showToast('success', lang === 'zh' ? `钱包已${nextVal ? '启用' : '停用'}` : 'Wallet updated');
      void refreshResources(['wallets']);
    } finally {
      setPending(`w-${w.ID}`, false);
    }
  };

  const deleteWallet = (w: any) => {
    const snapshot = wallets;
    scheduleUndoable({
      text: lang === 'zh' ? `已移除观察钱包 ${w.Chain.toUpperCase()}/${w.Asset}` : `Removed wallet ${w.Chain.toUpperCase()}/${w.Asset}`,
      applyOptimistic: () => setWallets((list) => list.filter((item) => item.ID !== w.ID)),
      rollback: () => setWallets(snapshot),
      commit: async (keepalive) => {
        if (!(await apiMutate(`/admin/api/wallets/${w.ID}`, 'DELETE', undefined, 'Delete failed', keepalive))) {
          setWallets(snapshot);
          return;
        }
        if (!keepalive) void refreshResources(['wallets']);
      },
    });
  };

  const createTestOrder = async () => {
    if (!testProjID) return showToast('error', lang === 'zh' ? '请先选择项目' : 'Please select a project');
    const data = await apiMutate('/admin/api/orders/test', 'POST', {
      project_id: testProjID, fiat_currency: 'USD', fiat_amount: testAmount,
      chain: testChain, asset: testChain ? testAsset : '',
    }, 'Failed to create test order');
    if (!data) return;
    setTestCheckoutURL(`/checkout/${data.checkout_token}`);
    showToast('success', `${data.order_id} created`);
    await refreshResources(['orders']);
  };

  const cancelOrder = (o: any) => {
    const snapshot = orders;
    const prevInspected = inspectedOrder;
    scheduleUndoable({
      text: lang === 'zh' ? `已取消订单 ${o.ID}` : `Cancelled order ${o.ID}`,
      applyOptimistic: () => {
        setOrders((list) => list.map((item) => (item.ID === o.ID ? { ...item, Status: 'cancelled' } : item)));
        if (inspectedOrder?.ID === o.ID) setInspectedOrder({ ...inspectedOrder, Status: 'cancelled' });
      },
      rollback: () => {
        setOrders(snapshot);
        if (prevInspected?.ID === o.ID) setInspectedOrder(prevInspected);
      },
      commit: async (keepalive) => {
        if (!(await apiMutate(`/admin/api/orders/${o.ID}/cancel`, 'POST', undefined, 'Cancel failed', keepalive))) {
          setOrders(snapshot);
          if (prevInspected?.ID === o.ID) setInspectedOrder(prevInspected);
          return;
        }
        if (!keepalive) void fetchOrders();
      },
    });
  };

  const markOrderPaid = (o: any) => {
    const proj = projects.find((p) => p.ID === o.ProjectID);
    setConfirmState({
      title: lang === 'zh' ? `人工确认订单已支付` : 'Manually Mark Order Paid',
      description:
        lang === 'zh'
          ? `确定将订单 ${o.ID}（${o.FiatAmount} ${o.FiatCurrency}）人工标记为已支付吗？`
          : `Mark order ${o.ID} (${o.FiatAmount} ${o.FiatCurrency}) as PAID manually?`,
      consequences: [
        lang === 'zh'
          ? `将立即触发 order.paid Webhook 回调${proj?.WebhookURL ? `至 ${proj.WebhookURL}` : ''}，通知业务系统发货`
          : `Immediately dispatches order.paid webhook${proj?.WebhookURL ? ` to ${proj.WebhookURL}` : ''} to fulfill the order`,
        lang === 'zh' ? '此操作具有外部副作用，确认后无法撤销' : 'This triggers external side effects and cannot be undone',
      ],
      confirmLabel: lang === 'zh' ? '确认已付并回调' : 'Mark Paid & Dispatch',
      danger: false,
      onConfirm: async () => {
        setPending(`paid-${o.ID}`, true);
        try {
          if (!(await apiMutate(`/admin/api/orders/${o.ID}/mark-paid`, 'POST', undefined, 'Action failed'))) return;
          setOrders((list) => list.map((item) => (item.ID === o.ID ? { ...item, Status: 'paid' } : item)));
          if (inspectedOrder?.ID === o.ID) setInspectedOrder({ ...inspectedOrder, Status: 'paid' });
          showToast('success', `${o.ID} marked paid`);
          await refreshResources(['orders', 'webhooks']);
        } finally {
          setPending(`paid-${o.ID}`, false);
        }
      },
    });
  };

  const bindOrphan = async (txID: string) => {
    const orderID = bindOrderIDs[txID];
    if (!orderID) return showToast('error', lang === 'zh' ? '请输入要关联的 Order ID' : 'Order ID is required');
    setPending(`bind-${txID}`, true);
    try {
      if (!(await apiMutate(`/admin/api/transactions/${txID}/bind`, 'POST', { order_id: orderID }, 'Bind failed'))) return;
      showToast('success', `Bound to ${orderID}`);
      await refreshResources(['orphans', 'orders', 'webhooks']);
    } finally {
      setPending(`bind-${txID}`, false);
    }
  };

  const resendWebhook = async (whID: string) => {
    const prev = webhooks;
    setPending(`wh-${whID}`, true);
    setWebhooks((list) => list.map((w) => (w.ID === whID ? { ...w, Status: 'delivering' } : w)));
    try {
      if (!(await apiMutate(`/admin/api/webhooks/${whID}/resend`, 'POST', undefined, 'Resend failed'))) {
        setWebhooks(prev);
        return;
      }
      showToast('success', lang === 'zh' ? '回调已重新加入投递队列' : `Webhook ${whID} requeued`);
      void refreshResources(['webhooks']);
    } finally {
      setPending(`wh-${whID}`, false);
    }
  };

  const changePassword = async () => {
    const data = await apiMutate('/admin/api/security/password', 'POST', { current_password: curPass, new_password: newPass }, 'Failed to update password');
    if (!data) return;
    if (data.csrf_token) setCsrf(data.csrf_token);
    setCurPass('');
    setNewPass('');
    showToast('success', lang === 'zh' ? '管理员密码已更新' : 'Password updated');
  };

  const startTOTPSetup = async () => {
    const data = await apiMutate('/admin/api/security/totp/setup', 'POST', undefined, 'Failed to setup TOTP');
    if (data) setTotpSetup(data);
  };

  const enableTOTP = async () => {
    if (!(await apiMutate('/admin/api/security/totp/enable', 'POST', { code: totpVerifyCode }, 'Invalid 2FA code'))) return;
    setTotpEnabled(true);
    setTotpSetup(null);
    setTotpVerifyCode('');
    showToast('success', lang === 'zh' ? '2FA 双重验证已启用' : '2FA enabled');
  };

  const disableTOTP = async () => {
    const data = await apiMutate('/admin/api/security/totp/disable', 'POST', { password: disableTotpPass }, 'Failed to disable 2FA');
    if (!data) return;
    if (data.csrf_token) setCsrf(data.csrf_token);
    setTotpEnabled(false);
    setDisableTotpPass('');
    showToast('success', lang === 'zh' ? '2FA 已关闭' : '2FA disabled');
  };

  const openEditChain = (c: ChainConfigItem) => {
    setEditChain(c);
    setEditChainRPCs((c.rpc_urls || []).join('\n'));
    setEditChainAPIKey('');
    setEditChainConfs(String(c.required_confirmations || 15));
    setEditChainLookback(String(c.reorg_lookback_blocks || 20));
    setEditChainMaxRange(String(c.max_scan_block_range || 200));
    setEditChainEnabled(c.is_enabled);
    setRpcTestResult(null);
    setModal('edit_chain');
  };

  const parseRPCList = (raw: string): string[] => raw.split(/[\n,]+/).map((s) => s.trim()).filter(Boolean);

  const saveEditChain = async () => {
    if (!editChain) return;
    const payload: any = {
      is_enabled: editChainEnabled, rpc_urls: parseRPCList(editChainRPCs), rpc_urls_set: true,
      required_confirmations: parseInt(editChainConfs, 10), reorg_lookback_blocks: parseInt(editChainLookback, 10),
      max_scan_block_range: parseInt(editChainMaxRange, 10),
    };
    if (editChainAPIKey.trim() !== '') payload.api_key = editChainAPIKey.trim();
    if (!(await apiMutate(`/admin/api/chains/${editChain.chain_id}`, 'PATCH', payload, 'Failed to update chain'))) return;
    setModal(null);
    showToast('success', lang === 'zh' ? `${editChain.name} 配置已热更新` : `${editChain.name} updated & reloaded`);
    await refreshResources(['chains', 'catalog', 'health']);
  };

  const toggleChainEnabled = async (c: ChainConfigItem) => {
    const next = !c.is_enabled;
    if (next && (!c.rpc_urls || c.rpc_urls.length === 0)) {
      openEditChain({ ...c, is_enabled: true });
      showToast('error', lang === 'zh' ? '请先配置至少一个 RPC 节点后再启用' : 'Configure at least one RPC URL first');
      return;
    }
    const snapshot = chainConfigs;
    if (!next) {
      scheduleUndoable({
        text: lang === 'zh' ? `已停用公链 ${c.name}` : `Disabled chain ${c.name}`,
        applyOptimistic: () =>
          setChainConfigs((list) =>
            list.map((item) => (item.chain_id === c.chain_id ? { ...item, is_enabled: false, scanner_active: false } : item))
          ),
        rollback: () => setChainConfigs(snapshot),
        commit: async (keepalive) => {
          if (!(await apiMutate(`/admin/api/chains/${c.chain_id}`, 'PATCH', { is_enabled: false }, 'Update failed', keepalive))) {
            setChainConfigs(snapshot);
            return;
          }
          if (!keepalive) void refreshResources(['chains', 'catalog', 'health']);
        },
      });
      return;
    }
    setPending(`ch-${c.chain_id}`, true);
    setChainConfigs((list) =>
      list.map((item) => (item.chain_id === c.chain_id ? { ...item, is_enabled: true, scanner_active: true } : item))
    );
    try {
      if (!(await apiMutate(`/admin/api/chains/${c.chain_id}`, 'PATCH', { is_enabled: true }, 'Update failed'))) {
        setChainConfigs(snapshot);
        return;
      }
      showToast('success', lang === 'zh' ? `${c.name} 已启用并启动扫块` : `${c.name} enabled`);
      void refreshResources(['chains', 'catalog', 'health']);
    } finally {
      setPending(`ch-${c.chain_id}`, false);
    }
  };

  const runTestChainRPC = async (chainID: string, customRPCs?: string[], customAPIKey?: string) => {
    setRpcTesting(true);
    setPending(`rpc-${chainID}`, true);
    setRpcTestResult(null);
    try {
      const body: any = {};
      if (customRPCs && customRPCs.length > 0) body.rpc_urls = customRPCs;
      if (customAPIKey && customAPIKey.trim() !== '') body.api_key = customAPIKey.trim();
      const res = await safeFetchJSON(`/admin/api/chains/${chainID}/test-rpc`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf }, body: JSON.stringify(body),
      });
      if (!res.ok) {
        const errText = res.data.error || 'RPC test failed';
        setRpcTestResult({ ok: false, error: errText });
        showToast('error', errText);
        return;
      }
      setRpcTestResult(res.data);
      if (res.data.ok) {
        showToast('success', lang === 'zh' ? `RPC 连通正常 · 区块 #${res.data.latest_block} (${res.data.latency_ms}ms)` : `RPC OK · Block #${res.data.latest_block} (${res.data.latency_ms}ms)`);
      } else {
        showToast('error', res.data.error || 'RPC unreachable');
      }
    } finally {
      setRpcTesting(false);
      setPending(`rpc-${chainID}`, false);
    }
  };

  const openAddToken = (c: ChainConfigItem) => {
    setAddTokenChain(c);
    setNewTokSymbol('');
    setNewTokContract('');
    setNewTokDecimals(c.chain_id === 'bsc' ? '18' : '6');
    setNewTokAliases('');
    setNewTokEnabled(true);
    setModal('add_token');
  };

  const probeNewToken = async () => {
    if (!addTokenChain || !newTokContract.trim()) return showToast('error', lang === 'zh' ? '请先输入合约地址' : 'Enter contract address first');
    setProbingToken(true);
    try {
      const data = await apiMutate(`/admin/api/chains/${addTokenChain.chain_id}/probe-token`, 'POST', { contract_address: newTokContract.trim() }, 'Probe failed');
      if (!data) return;
      if (data.symbol) setNewTokSymbol(data.symbol);
      if (data.decimals) setNewTokDecimals(String(data.decimals));
      showToast('success', lang === 'zh' ? `读取成功：${data.symbol} (${data.decimals} decimals)` : `Detected ${data.symbol} (${data.decimals} decimals)`);
    } finally {
      setProbingToken(false);
    }
  };

  const createCustomChain = async () => {
    const data = await apiMutate('/admin/api/chains', 'POST', {
      chain_id: newChainID.trim().toLowerCase(), name: newChainName.trim(),
      evm_chain_id: parseInt(newChainEVMID, 10), token_standard: newChainStd.trim() || 'ERC-20',
      rpc_urls: parseRPCList(newChainRPCs), explorer_tx_base_url: newChainTxExp.trim(),
      explorer_token_base_url: newChainTokExp.trim(), required_confirmations: parseInt(newChainConfs, 10) || 20,
      is_enabled: newChainEnabled,
    }, 'Failed to add chain');
    if (!data) return;
    setNewChainID(''); setNewChainName(''); setNewChainEVMID(''); setNewChainRPCs(''); setNewChainTxExp(''); setNewChainTokExp('');
    setModal(null);
    showToast('success', lang === 'zh' ? `公链 ${data.name} 已添加` : `Chain ${data.name} added`);
    await refreshResources(['chains', 'catalog', 'health']);
  };

  const createToken = async () => {
    if (!addTokenChain) return;
    const aliases = newTokAliases.split(',').map((s) => s.trim()).filter(Boolean);
    const data = await apiMutate(`/admin/api/chains/${addTokenChain.chain_id}/tokens`, 'POST', {
      symbol: newTokSymbol, contract_address: newTokContract, decimals: parseInt(newTokDecimals, 10), aliases, is_enabled: newTokEnabled,
    }, 'Failed to add token');
    if (!data) return;
    setModal(null);
    showToast('success', lang === 'zh' ? `${newTokSymbol.toUpperCase()} 已添加并热生效` : `Token ${newTokSymbol.toUpperCase()} added`);
    await refreshResources(['chains', 'catalog']);
  };

  const toggleTokenEnabled = async (tk: ChainConfigToken) => {
    const nextVal = !tk.is_enabled;
    const snapshot = chainConfigs;
    setPending(`tk-${tk.id}`, true);
    setChainConfigs((list) =>
      list.map((ch) =>
        ch.chain_id === tk.chain_id
          ? { ...ch, tokens: ch.tokens.map((item) => (item.id === tk.id ? { ...item, is_enabled: nextVal } : item)) }
          : ch
      )
    );
    try {
      if (!(await apiMutate(`/admin/api/tokens/${tk.id}`, 'PATCH', { is_enabled: nextVal }, 'Update failed'))) {
        setChainConfigs(snapshot);
        return;
      }
      showToast('success', lang === 'zh' ? `${tk.symbol} 已${nextVal ? '启用' : '停用'}` : `${tk.symbol} ${nextVal ? 'enabled' : 'disabled'}`);
      void refreshResources(['chains', 'catalog']);
    } finally {
      setPending(`tk-${tk.id}`, false);
    }
  };

  const deleteToken = (tk: ChainConfigToken) => {
    const snapshot = chainConfigs;
    scheduleUndoable({
      text: lang === 'zh' ? `已删除 ${tk.chain_id.toUpperCase()} 上的 ${tk.symbol}` : `Deleted ${tk.symbol} on ${tk.chain_id.toUpperCase()}`,
      applyOptimistic: () =>
        setChainConfigs((list) =>
          list.map((ch) =>
            ch.chain_id === tk.chain_id ? { ...ch, tokens: ch.tokens.filter((item) => item.id !== tk.id) } : ch
          )
        ),
      rollback: () => setChainConfigs(snapshot),
      commit: async (keepalive) => {
        if (!(await apiMutate(`/admin/api/tokens/${tk.id}`, 'DELETE', undefined, 'Delete failed', keepalive))) {
          setChainConfigs(snapshot);
          return;
        }
        if (!keepalive) void refreshResources(['chains', 'catalog']);
      },
    });
  };

  const parseOverridesText = (raw: string): Record<string, string> => {
    const out: Record<string, string> = {};
    for (const line of raw.split(/[\n,]+/)) {
      const trimmed = line.trim();
      const idx = trimmed.indexOf('=');
      if (idx > 0) {
        const code = trimmed.slice(0, idx).trim().toUpperCase();
        const val = trimmed.slice(idx + 1).trim();
        if (code && val) out[code] = val;
      }
    }
    return out;
  };

  const saveRateSettings = async () => {
    const bps = parseInt(rateMarkupBps, 10);
    if (Number.isNaN(bps) || bps < -5000 || bps > 5000) {
      return showToast('error', lang === 'zh' ? '加点必须在 -5000 到 5000 bps 之间' : 'Markup must be between -5000 and 5000 bps');
    }
    if (!(await apiMutate('/admin/api/settings', 'PATCH', { rate_markup_bps: bps, rate_fixed_overrides: parseOverridesText(rateOverridesText), overrides_set: true }, 'Failed to save rate settings'))) return;
    showToast('success', lang === 'zh' ? '汇率配置已保存并热生效' : 'FX rate settings saved & reloaded');
    await refreshResources(['settings']);
  };

  const runRatePreview = async () => {
    const data = await apiMutate('/admin/api/settings/rate-preview', 'POST', { fiat_currency: previewFiat, fiat_amount: previewAmount }, 'Rate preview failed');
    if (data) setRatePreview(data);
  };

  const saveTelegramSettings = async () => {
    const payload: any = { telegram_enabled: tgEnabled, telegram_chat_id: tgChatID };
    if (tgBotToken.trim() !== '') payload.telegram_bot_token = tgBotToken.trim();
    if (!(await apiMutate('/admin/api/settings', 'PATCH', payload, 'Failed to save Telegram settings'))) return;
    setTgBotToken('');
    showToast('success', lang === 'zh' ? 'Telegram 告警配置已保存并热生效' : 'Telegram settings saved & reloaded');
    await refreshResources(['settings']);
  };

  const sendTestTelegram = async () => {
    setTgTesting(true);
    try {
      const payload: any = {};
      if (tgBotToken.trim() !== '') payload.telegram_bot_token = tgBotToken.trim();
      if (tgChatID.trim() !== '') payload.telegram_chat_id = tgChatID.trim();
      const data = await apiMutate('/admin/api/settings/test-telegram', 'POST', payload, 'Telegram test failed');
      if (!data) return;
      if (!data.ok) {
        showToast('error', data.error || 'Telegram test failed');
        return;
      }
      showToast('success', lang === 'zh' ? '测试告警已发送到 Telegram！' : 'Test alert sent to Telegram!');
    } finally {
      setTgTesting(false);
    }
  };

  const saveScannerSettings = async () => {
    const active = parseInt(scannerIntervalSec, 10);
    const idle = parseInt(scannerIdleIntervalSec, 10);
    if (Number.isNaN(active) || active < 1 || active > 60) {
      return showToast(
        'error',
        lang === 'zh' ? '活跃扫块间隔必须在 1 到 60 秒之间' : 'Active scan interval must be between 1 and 60 seconds'
      );
    }
    if (Number.isNaN(idle) || idle < 1 || idle > 300) {
      return showToast(
        'error',
        lang === 'zh' ? '空闲轮询间隔必须在 1 到 300 秒之间' : 'Idle polling interval must be between 1 and 300 seconds'
      );
    }
    const effectiveIdle = Math.max(idle, active);
    if (effectiveIdle !== idle) {
      setScannerIdleIntervalSec(String(effectiveIdle));
    }
    if (
      !(await apiMutate(
        '/admin/api/settings',
        'PATCH',
        {
          scanner_interval_seconds: active,
          scanner_idle_interval_seconds: effectiveIdle,
        },
        'Failed to save scanner settings'
      ))
    )
      return;
    showToast(
      'success',
      lang === 'zh' ? '扫块频率配置已保存并立即热生效' : 'Scanner interval settings saved & hot-reloaded'
    );
    await refreshResources(['settings']);
  };

  const projectNameMap = useMemo(() => {
    const m = new Map<string, string>();
    for (const p of projects) m.set(p.ID, p.Name);
    return m;
  }, [projects]);
  const projectNameById = (id: string) => projectNameMap.get(id) || id;

  const pageMeta: Record<NavPage, { title: string; cta?: { label: string; onClick: () => void } }> = {
    overview: { title: t.titleOverview, cta: { label: t.ctaTestCheckout, onClick: () => { setTestCheckoutURL(''); setModal('create_test_order'); } } },
    projects: { title: t.titleProjects, cta: { label: t.ctaNewProject, onClick: () => setModal('create_project') } },
    wallets: { title: t.titleWallets, cta: { label: t.ctaAddWallet, onClick: () => setModal('add_wallet') } },
    chains: { title: t.titleChains, cta: { label: lang === 'zh' ? '新增 EVM 公链' : 'Add EVM Chain', onClick: () => setModal('add_chain') } },
    orders: { title: t.titleOrders, cta: { label: t.ctaTestOrder, onClick: () => { setTestCheckoutURL(''); setModal('create_test_order'); } } },
    orphans: { title: t.titleOrphans },
    webhooks: { title: t.titleWebhooks },
    settings: { title: t.titleSettings },
    security: { title: t.titleSecurity },
  };

  // Global Keyboard-First Engine (Cmd/Ctrl+K, Cmd/Ctrl+Z undo, G+* nav, /, N, R, ?, J/K/Enter)
  const gChordRef = useRef<number>(0);
  useEffect(() => {
    if (!authed) return;
    const isTyping = (target: EventTarget | null) => {
      const el = target as HTMLElement | null;
      if (!el) return false;
      const tag = el.tagName;
      return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable;
    };

    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdkOpen((v) => !v);
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z' && !isTyping(e.target) && pendingUndoRef.current) {
        e.preventDefault();
        pendingUndoRef.current.undo();
        return;
      }
      if (cmdkOpen || shortcutsOpen || modal || confirmState) return;
      if (isTyping(e.target)) return;

      const key = e.key.toLowerCase();
      if (e.key === '?' || (e.shiftKey && key === '/')) {
        e.preventDefault();
        setShortcutsOpen(true);
        return;
      }
      if (key === '/') {
        e.preventDefault();
        if (page !== 'orders') setPage('orders');
        window.setTimeout(() => orderSearchRef.current?.focus(), 30);
        return;
      }
      if (key === 'r' && !e.metaKey && !e.ctrlKey && Date.now() - gChordRef.current > 900) {
        e.preventDefault();
        void loadDashboard();
        return;
      }
      if (key === 'n' && !e.metaKey && !e.ctrlKey && !demoMode) {
        const cta = pageMeta[page]?.cta;
        if (cta) {
          e.preventDefault();
          cta.onClick();
        }
        return;
      }
      if (key === 'g' && !e.metaKey && !e.ctrlKey) {
        gChordRef.current = Date.now();
        return;
      }
      if (Date.now() - gChordRef.current < 900) {
        gChordRef.current = 0;
        const navMap: Record<string, NavPage> = {
          o: 'overview',
          d: 'orders',
          p: 'projects',
          w: 'wallets',
          c: 'chains',
          r: 'orphans',
          h: 'webhooks',
          s: 'settings',
        };
        if (navMap[key]) {
          e.preventDefault();
          setPage(navMap[key]);
          return;
        }
      }
      // List keyboard navigation (J/K/Enter) on Orders & Webhooks
      if (page === 'orders' || page === 'webhooks') {
        const list = page === 'orders' ? orders : webhooks;
        if (list.length === 0) return;
        if (key === 'j' || e.key === 'ArrowDown') {
          e.preventDefault();
          setSelectedRowIdx((idx) => Math.min(list.length - 1, idx + 1));
        } else if (key === 'k' || e.key === 'ArrowUp') {
          e.preventDefault();
          setSelectedRowIdx((idx) => Math.max(0, idx <= 0 ? 0 : idx - 1));
        } else if (e.key === 'Enter' && selectedRowIdx >= 0 && selectedRowIdx < list.length) {
          e.preventDefault();
          if (page === 'orders') openOrderDrawer(list[selectedRowIdx]);
          else setInspectedWebhook(list[selectedRowIdx]);
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [authed, page, cmdkOpen, shortcutsOpen, modal, confirmState, orders, webhooks, selectedRowIdx, demoMode]);

  const commandItems = useMemo<CommandItem[]>(() => {
    const gNav = lang === 'zh' ? '跳转页面' : 'Navigate';
    const gAct = lang === 'zh' ? '快捷操作' : 'Actions';
    const gPref = lang === 'zh' ? '偏好设置' : 'Preferences';
    return [
      { id: 'nav-overview', group: gNav, label: t.navOverview, keywords: 'overview dashboard home', shortcut: 'G O', icon: <IconOverview size={14} />, onSelect: () => setPage('overview') },
      { id: 'nav-orders', group: gNav, label: t.navOrders, keywords: 'orders payments', shortcut: 'G D', icon: <IconReceipt size={14} />, onSelect: () => setPage('orders') },
      { id: 'nav-projects', group: gNav, label: t.navProjects, keywords: 'projects api keys secrets', shortcut: 'G P', icon: <IconFolder size={14} />, onSelect: () => setPage('projects') },
      { id: 'nav-wallets', group: gNav, label: t.navWallets, keywords: 'wallets watch address', shortcut: 'G W', icon: <IconWallet size={14} />, onSelect: () => setPage('wallets') },
      { id: 'nav-chains', group: gNav, label: t.navChains, keywords: 'chains tokens rpc stablecoin', shortcut: 'G C', icon: <IconShield size={14} />, onSelect: () => setPage('chains') },
      { id: 'nav-orphans', group: gNav, label: t.navOrphans, keywords: 'orphans unmatched bind', shortcut: 'G R', icon: <IconAlert size={14} />, onSelect: () => setPage('orphans') },
      { id: 'nav-webhooks', group: gNav, label: t.navWebhooks, keywords: 'webhooks callback easypay', shortcut: 'G H', icon: <IconWebhook size={14} />, onSelect: () => setPage('webhooks') },
      { id: 'nav-settings', group: gNav, label: t.navSettings, keywords: 'settings fx rate telegram', shortcut: 'G S', icon: <IconRefresh size={14} />, onSelect: () => setPage('settings') },
      { id: 'nav-security', group: gNav, label: t.navSecurity, keywords: 'security password 2fa totp', icon: <IconShield size={14} />, onSelect: () => setPage('security') },
      ...(!demoMode
        ? [
            { id: 'act-project', group: gAct, label: t.ctaNewProject, keywords: 'new create project', icon: <IconPlus size={14} />, onSelect: () => { setPage('projects'); setModal('create_project'); } },
            { id: 'act-wallet', group: gAct, label: t.ctaAddWallet, keywords: 'add bind wallet', icon: <IconPlus size={14} />, onSelect: () => { setPage('wallets'); setModal('add_wallet'); } },
            { id: 'act-test', group: gAct, label: t.ctaTestOrder, keywords: 'test checkout order', icon: <IconPlus size={14} />, onSelect: () => { setTestCheckoutURL(''); setModal('create_test_order'); } },
            { id: 'act-chain', group: gAct, label: lang === 'zh' ? '新增 EVM 公链' : 'Add EVM Chain', keywords: 'add evm chain', icon: <IconPlus size={14} />, onSelect: () => { setPage('chains'); setModal('add_chain'); } },
          ]
        : []),
      { id: 'act-refresh', group: gAct, label: t.refresh, keywords: 'refresh reload sync', shortcut: 'R', icon: <IconRefresh size={14} />, onSelect: () => void loadDashboard() },
      { id: 'pref-theme', group: gPref, label: theme === 'light' ? (lang === 'zh' ? '切换到深色主题' : 'Switch to Dark Theme') : (lang === 'zh' ? '切换到浅色主题' : 'Switch to Light Theme'), keywords: 'theme dark light', icon: theme === 'light' ? <IconMoon size={14} /> : <IconSun size={14} />, onSelect: onToggleTheme },
      { id: 'pref-lang', group: gPref, label: lang === 'zh' ? 'Switch Language to English' : '切换界面语言为中文', keywords: 'language zh en', onSelect: toggleLang },
      { id: 'pref-keys', group: gPref, label: lang === 'zh' ? '查看全部快捷键' : 'View Keyboard Shortcuts', keywords: 'shortcuts help keys', shortcut: '?', onSelect: () => setShortcutsOpen(true) },
    ];
  }, [lang, theme, demoMode]);

  const onboardingSteps = useMemo(() => {
    const hasActiveChain = chainConfigs.some((c) => c.scanner_active);
    const hasProject = projects.length > 0;
    const hasWallet = wallets.some((w) => w.IsEnabled);
    const hasOrder = ordersTotal > 0;
    return [
      {
        id: 'chain',
        done: hasActiveChain,
        title: lang === 'zh' ? '1. 启用至少一条公链 RPC' : '1. Enable a Chain RPC',
        desc: lang === 'zh' ? '配置并启动扫块节点以监听链上入账' : 'Configure an RPC node to watch transfers',
        onClick: () => setPage('chains'),
      },
      {
        id: 'project',
        done: hasProject,
        title: lang === 'zh' ? '2. 创建商户项目' : '2. Create a Project',
        desc: lang === 'zh' ? '获取 API Key 与 Webhook 验签密钥' : 'Generate API & Webhook secrets',
        onClick: () => { setPage('projects'); if (!demoMode) setModal('create_project'); },
      },
      {
        id: 'wallet',
        done: hasWallet,
        title: lang === 'zh' ? '3. 绑定非托管观察钱包' : '3. Add Watch-Only Wallet',
        desc: lang === 'zh' ? '仅填公钥地址，资金 100% 直达自有钱包' : 'Public address only, zero private keys',
        onClick: () => { setPage('wallets'); if (!demoMode) setModal('add_wallet'); },
      },
      {
        id: 'order',
        done: hasOrder,
        title: lang === 'zh' ? '4. 创建测试收银台验证' : '4. Test Checkout Flow',
        desc: lang === 'zh' ? '生成一笔测试订单体验买家付款页' : 'Open a live checkout page to verify',
        onClick: () => { setTestCheckoutURL(''); if (!demoMode) setModal('create_test_order'); else setPage('orders'); },
      },
    ];
  }, [chainConfigs, projects, wallets, ordersTotal, lang, demoMode]);

  const onboardingDoneCount = onboardingSteps.filter((s) => s.done).length;
  const showOnboarding = !onboardingDismissed && onboardingDoneCount < onboardingSteps.length;

  const scannerLagLimit = (chain: string) => (chain.toLowerCase() === 'base' ? 250 : 50);
  const degradedScanners = useMemo(
    () => scanners.filter((s) => s.status !== 'healthy' || s.lag_blocks > scannerLagLimit(s.chain)),
    [scanners]
  );
  const failedWebhooksCount = useMemo(() => webhooks.filter((w) => w.Status === 'failed').length, [webhooks]);

  const liveInspectedOrder = useMemo(
    () => (inspectedOrder ? orders.find((o) => o.ID === inspectedOrder.ID) || inspectedOrder : null),
    [inspectedOrder, orders]
  );
  const liveInspectedWebhook = useMemo(
    () => (inspectedWebhook ? webhooks.find((w) => w.ID === inspectedWebhook.ID) || inspectedWebhook : null),
    [inspectedWebhook, webhooks]
  );

  // Restore order inspector drawer when landing on a deep-linked URL (?order_id=...).
  const deepLinkedOrderRef = useRef(false);
  useEffect(() => {
    if (!dashboardLoaded || deepLinkedOrderRef.current) return;
    deepLinkedOrderRef.current = true;
    const oid = new URLSearchParams(window.location.search).get('order_id');
    if (oid) {
      const found = orders.find((o) => o.ID === oid);
      if (found) setInspectedOrder(found);
    }
  }, [dashboardLoaded, orders]);

  // =========================================================================
  // Boot Loading / Login / First-time Setup View
  // =========================================================================
  if (initialized === null && !authed) {
    return <AdminBootSkeleton />;
  }

  if (!authed) {
    return (
      <AdminAuthView
        needSetup={initialized === false}
        demoMode={demoMode}
        lang={lang}
        theme={theme}
        t={t}
        username={username}
        setUsername={setUsername}
        password={password}
        setPassword={setPassword}
        totpRequired={totpRequired}
        totpCode={totpCode}
        setTotpCode={setTotpCode}
        authErr={authErr}
        onToggleLang={toggleLang}
        onToggleTheme={onToggleTheme}
        onSubmit={doAuth}
        onDemoLogin={doDemoLogin}
      />
    );
  }

  return (
    <div className="admin-shell">
      {/* Sidebar */}
      <aside className="sidebar">
        <div className="sidebar-brand">
          <IconLogo size={24} />
          <span className="sidebar-brand-title">OpenPayGate</span>
          <span className="sidebar-brand-tag">{demoMode ? 'Demo' : '0% Fee'}</span>
        </div>

        <nav className="sidebar-nav">
          <div className="nav-section-label">{t.secWorkspace}</div>
          <button className={`nav-item ${page === 'overview' ? 'active' : ''}`} onClick={() => setPage('overview')}>
            <span className="nav-item-left"><IconOverview /> {t.navOverview}</span>
          </button>

          <div className="nav-section-label">{t.secPayments}</div>
          <button className={`nav-item ${page === 'orders' ? 'active' : ''}`} onClick={() => setPage('orders')}>
            <span className="nav-item-left"><IconReceipt /> {t.navOrders}</span>
            <span className="nav-count">{ordersTotal}</span>
          </button>
          <button className={`nav-item ${page === 'projects' ? 'active' : ''}`} onClick={() => setPage('projects')}>
            <span className="nav-item-left"><IconFolder /> {t.navProjects}</span>
            <span className="nav-count">{projects.length}</span>
          </button>
          <button className={`nav-item ${page === 'wallets' ? 'active' : ''}`} onClick={() => setPage('wallets')}>
            <span className="nav-item-left"><IconWallet /> {t.navWallets}</span>
            <span className="nav-count">{wallets.length}</span>
          </button>
          <button className={`nav-item ${page === 'chains' ? 'active' : ''}`} onClick={() => setPage('chains')}>
            <span className="nav-item-left"><IconShield /> {t.navChains}</span>
            <span className="nav-count">
              {chainConfigs.filter((c) => c.scanner_active).length}/{chainConfigs.length}
            </span>
          </button>

          <div className="nav-section-label">{t.secOps}</div>
          <button className={`nav-item ${page === 'orphans' ? 'active' : ''}`} onClick={() => setPage('orphans')}>
            <span className="nav-item-left"><IconAlert /> {t.navOrphans}</span>
            {orphans.length > 0 && <span className="nav-count" style={{ background: 'var(--warn)', color: '#fff' }}>{orphans.length}</span>}
          </button>
          <button className={`nav-item ${page === 'webhooks' ? 'active' : ''}`} onClick={() => setPage('webhooks')}>
            <span className="nav-item-left"><IconWebhook /> {t.navWebhooks}</span>
            <span className="nav-count">{webhooks.length}</span>
          </button>
          <button className={`nav-item ${page === 'settings' ? 'active' : ''}`} onClick={() => setPage('settings')}>
            <span className="nav-item-left"><IconRefresh /> {t.navSettings}</span>
          </button>
          <button className={`nav-item ${page === 'security' ? 'active' : ''}`} onClick={() => setPage('security')}>
            <span className="nav-item-left"><IconShield /> {t.navSecurity}</span>
            {totpEnabled && <span className="nav-count" style={{ background: 'var(--success)', color: '#fff' }}>2FA</span>}
          </button>
        </nav>

        <div className="sidebar-footer">
          <button className="btn btn-ghost btn-sm" onClick={toggleLang}>
            {lang === 'zh' ? 'EN' : '中文'}
          </button>
          <button className="btn btn-ghost btn-sm" onClick={onToggleTheme} title={theme === 'light' ? t.dark : t.light}>
            {theme === 'light' ? <IconMoon size={14} /> : <IconSun size={14} />}
          </button>
          <button className="btn btn-ghost btn-sm" onClick={() => setShortcutsOpen(true)} title={lang === 'zh' ? '快捷键 (?)' : 'Shortcuts (?)'}>
            <span className="kbd">?</span>
          </button>
          <button className="btn btn-ghost btn-sm" onClick={logout}>
            <IconLogOut size={14} /> {t.logout}
          </button>
        </div>
      </aside>

      {/* Main Content */}
      <div className="main-area">
        <header className="topbar">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
            <h1 className="topbar-title">{pageMeta[page].title}</h1>
            {demoMode && (
              <span className="badge badge-neutral" title={lang === 'zh' ? '只读演示环境，仅支持查看与孤儿补单' : 'Read-only demo mode (orphan bind allowed)'}>
                {lang === 'zh' ? '只读演示' : 'Read-Only'}
              </span>
            )}
          </div>
          <div className="topbar-actions">
            <button
              type="button"
              className="cmdk-trigger-btn"
              onClick={() => setCmdkOpen(true)}
              title={lang === 'zh' ? '命令面板 (⌘/Ctrl+K)' : 'Command Palette (⌘/Ctrl+K)'}
            >
              <IconSearch size={13} />
              <span>{lang === 'zh' ? '指令 / 搜索...' : 'Command...'}</span>
              <span className="kbd"><IconCommand size={10} />K</span>
            </button>
            {page === 'orders' && (
              <a
                href={buildOrdersExportURL({
                  projectId: orderProjectId,
                  status: orderStatus !== 'all' ? orderStatus : '',
                  query: orderQuery.trim(),
                })}
                className="btn btn-secondary"
                style={{ textDecoration: 'none' }}
              >
                <IconDownload size={14} /> {t.exportCsv}
              </a>
            )}
            <button className="btn btn-secondary" onClick={loadDashboard} disabled={refreshing} title={lang === 'zh' ? '刷新 (R)' : 'Refresh (R)'}>
              <IconRefresh size={14} className={refreshing ? 'spin' : undefined} /> {refreshing ? t.syncing : t.refresh}
            </button>
            {pageMeta[page].cta && (
              <button
                className="btn btn-primary"
                disabled={demoMode}
                title={demoMode ? (lang === 'zh' ? '演示环境只读' : 'Read-only in demo mode') : `${pageMeta[page].cta.label} (N)`}
                onClick={pageMeta[page].cta.onClick}
              >
                <IconPlus size={14} /> {pageMeta[page].cta.label}
              </button>
            )}
          </div>
        </header>

        <main className="page-content">
          {usingExampleKey && (
            <div className="callout callout-danger" style={{ marginBottom: 16 }}>
              <IconAlert size={16} />
              <span>
                {lang === 'zh'
                  ? '安全高危警告：当前服务正在使用默认示例 APP_MASTER_KEY！上线生产前请务必使用 `openssl rand -hex 32` 生成独立随机密钥。'
                  : 'CRITICAL SECURITY WARNING: Server is running with the default example APP_MASTER_KEY! Generate a unique key via `openssl rand -hex 32` before production use.'}
              </span>
            </div>
          )}
          {!dashboardLoaded && <DashboardSkeleton />}
          {dashboardLoaded && page === 'overview' && (
            <OverviewTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              showOnboarding={showOnboarding}
              onboardingSteps={onboardingSteps}
              onboardingDoneCount={onboardingDoneCount}
              onDismissOnboarding={() => {
                setOnboardingDismissed(true);
                localStorage.setItem('opg_onboarding_dismissed', '1');
              }}
              orphans={orphans}
              degradedScanners={degradedScanners}
              failedWebhooksCount={failedWebhooksCount}
              chainConfigs={chainConfigs}
              scanners={scanners}
              scannerLagLimit={scannerLagLimit}
              kpis={kpis}
              ordersTotal={ordersTotal}
              wallets={wallets}
              projects={projects}
              orders={orders}
              setPage={setPage}
              openEditChain={openEditChain}
              openOrderDrawer={openOrderDrawer}
              onOpenTestOrder={() => {
                setTestCheckoutURL('');
                setModal('create_test_order');
              }}
            />
          )}
          {dashboardLoaded && page === 'projects' && (
            <ProjectsTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              projects={projects}
              copiedKey={copiedKey}
              pendingIds={pendingIds}
              copyVal={copyVal}
              openEditProject={openEditProject}
              toggleProjectEasyPay={toggleProjectEasyPay}
              rotateProjectSecrets={rotateProjectSecrets}
              onNewProject={() => setModal('create_project')}
            />
          )}
          {dashboardLoaded && page === 'wallets' && (
            <WalletsTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              wallets={wallets}
              chainCatalog={chainCatalog}
              chainConfigs={chainConfigs}
              pendingIds={pendingIds}
              projectNameById={projectNameById}
              setPage={setPage}
              openEditChain={openEditChain}
              toggleWallet={toggleWallet}
              deleteWallet={deleteWallet}
              onAddWallet={() => setModal('add_wallet')}
            />
          )}
          {dashboardLoaded && page === 'chains' && (
            <ChainsTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              chainConfigs={chainConfigs}
              expandedChains={expandedChains}
              setExpandedChains={setExpandedChains}
              pendingIds={pendingIds}
              copiedKey={copiedKey}
              copyVal={copyVal}
              runTestChainRPC={runTestChainRPC}
              openEditChain={openEditChain}
              openAddToken={openAddToken}
              toggleChainEnabled={toggleChainEnabled}
              toggleTokenEnabled={toggleTokenEnabled}
              deleteToken={deleteToken}
            />
          )}
          {dashboardLoaded && page === 'orders' && (
            <OrdersTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              orders={orders}
              ordersTotal={ordersTotal}
              projects={projects}
              orderProjectId={orderProjectId}
              setOrderProjectId={setOrderProjectId}
              orderQuery={orderQuery}
              setOrderQuery={setOrderQuery}
              orderStatus={orderStatus}
              setOrderStatus={setOrderStatus}
              orderOffset={orderOffset}
              setOrderOffset={setOrderOffset}
              orderLimit={orderLimit}
              orderSearchRef={orderSearchRef}
              selectedRowIdx={selectedRowIdx}
              setSelectedRowIdx={setSelectedRowIdx}
              pendingIds={pendingIds}
              fetchOrders={fetchOrders}
              openOrderDrawer={openOrderDrawer}
              markOrderPaid={markOrderPaid}
              cancelOrder={cancelOrder}
              onOpenTestOrder={() => {
                setTestCheckoutURL('');
                setModal('create_test_order');
              }}
            />
          )}
          {dashboardLoaded && page === 'orphans' && (
            <OrphansTab
              lang={lang}
              t={t}
              orphans={orphans}
              orders={orders}
              bindOrderIDs={bindOrderIDs}
              setBindOrderIDs={setBindOrderIDs}
              pendingIds={pendingIds}
              bindOrphan={bindOrphan}
            />
          )}
          {dashboardLoaded && page === 'webhooks' && (
            <WebhooksTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              webhooks={webhooks}
              selectedRowIdx={selectedRowIdx}
              setSelectedRowIdx={setSelectedRowIdx}
              setInspectedWebhook={setInspectedWebhook}
              pendingIds={pendingIds}
              resendWebhook={resendWebhook}
            />
          )}
          {dashboardLoaded && page === 'settings' && (
            <SettingsTab
              lang={lang}
              t={t}
              demoMode={demoMode}
              rateMarkupBps={rateMarkupBps}
              setRateMarkupBps={setRateMarkupBps}
              rateOverridesText={rateOverridesText}
              setRateOverridesText={setRateOverridesText}
              saveRateSettings={saveRateSettings}
              previewAmount={previewAmount}
              setPreviewAmount={setPreviewAmount}
              previewFiat={previewFiat}
              setPreviewFiat={setPreviewFiat}
              runRatePreview={runRatePreview}
              ratePreview={ratePreview}
              tgEnabled={tgEnabled}
              setTgEnabled={setTgEnabled}
              hasTgToken={hasTgToken}
              tgBotToken={tgBotToken}
              setTgBotToken={setTgBotToken}
              tgChatID={tgChatID}
              setTgChatID={setTgChatID}
              tgTesting={tgTesting}
              saveTelegramSettings={saveTelegramSettings}
              sendTestTelegram={sendTestTelegram}
              scannerIntervalSec={scannerIntervalSec}
              setScannerIntervalSec={setScannerIntervalSec}
              scannerIdleIntervalSec={scannerIdleIntervalSec}
              setScannerIdleIntervalSec={setScannerIdleIntervalSec}
              saveScannerSettings={saveScannerSettings}
            />
          )}
          {dashboardLoaded && page === 'security' && (
            <SecurityTab
              t={t}
              demoMode={demoMode}
              curPass={curPass}
              setCurPass={setCurPass}
              newPass={newPass}
              setNewPass={setNewPass}
              changePassword={changePassword}
              totpEnabled={totpEnabled}
              totpSetup={totpSetup}
              totpVerifyCode={totpVerifyCode}
              setTotpVerifyCode={setTotpVerifyCode}
              disableTotpPass={disableTotpPass}
              setDisableTotpPass={setDisableTotpPass}
              copiedKey={copiedKey}
              copyVal={copyVal}
              startTOTPSetup={startTOTPSetup}
              enableTOTP={enableTOTP}
              disableTOTP={disableTOTP}
            />
          )}
        </main>
      </div>

      {/* MODALS */}
      {modal === 'create_project' && (
        <Modal title={t.ctaNewProject} onClose={() => setModal(null)} onSubmit={createProject} footer={<><button className="btn btn-secondary" onClick={() => setModal(null)}>{t.cancel}</button><button className="btn btn-primary" onClick={createProject}>{t.confirm}</button></>}>
          <div className="field">
            <label>{lang === 'zh' ? '项目名称（将显示在买家收银台顶部）' : 'Project Name (shown on checkout)'}</label>
            <input className="input" value={projName} onChange={(e) => setProjName(e.target.value)} placeholder="My SaaS Store" />
          </div>
          <div className="field">
            <label>{lang === 'zh' ? '默认 Webhook 回调地址（可选）' : 'Default Webhook URL (optional)'}</label>
            <input className="input" value={webhookURL} onChange={(e) => setWebhookURL(e.target.value)} placeholder="https://example.com/api/webhook" />
          </div>
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
            <input type="checkbox" checked={easyPayEnabled} onChange={(e) => setEasyPayEnabled(e.target.checked)} />
            {lang === 'zh' ? '启用易支付协议兼容层（独角数卡 / V2Board 独立 MD5 密钥）' : 'Enable EasyPay Compatibility (isolated MD5 secret)'}
          </label>
        </Modal>
      )}

      {modal === 'edit_project' && (
        <Modal
          title={t.editProjTitle}
          onClose={() => setModal(null)}
          onSubmit={saveEditProject}
          footer={<><button className="btn btn-secondary" onClick={() => setModal(null)}>{t.cancel}</button><button className="btn btn-primary" onClick={saveEditProject}>{t.save}</button></>}
        >
          <div className="field"><label>Name</label><input className="input" value={editProjName} onChange={(e) => setEditProjName(e.target.value)} /></div>
          <div className="field"><label>Webhook URL</label><input className="input" value={editProjWebhook} onChange={(e) => setEditProjWebhook(e.target.value)} placeholder="https://..." /></div>
          <CollapsibleSection
            title={lang === 'zh' ? '超时与宽限期参数（高级）' : 'Order TTL & Grace Period (Advanced)'}
            summary={`${formatDurationHuman(editProjTTL, lang)} / ${formatDurationHuman(editProjGrace, lang)}`}
          >
            <div className="form-grid-2">
              <div className="field">
                <label>{t.orderTTL} <span className="mono" style={{ color: 'var(--primary)' }}>({formatDurationHuman(editProjTTL, lang)})</span></label>
                <input className="input mono" type="number" value={editProjTTL} onChange={(e) => setEditProjTTL(e.target.value)} />
              </div>
              <div className="field">
                <label>{t.gracePeriod} <span className="mono" style={{ color: 'var(--primary)' }}>({formatDurationHuman(editProjGrace, lang)})</span></label>
                <input className="input mono" type="number" value={editProjGrace} onChange={(e) => setEditProjGrace(e.target.value)} />
              </div>
            </div>
          </CollapsibleSection>
        </Modal>
      )}

      {modal === 'show_secrets' && createdSecrets && (() => {
        const origin = typeof window !== 'undefined' ? window.location.origin : '';
        const envSnippet = [
          `OPENPAYGATE_BASE_URL=${origin}`,
          createdSecrets.api_key ? `OPENPAYGATE_API_KEY=${createdSecrets.api_key}` : '',
          createdSecrets.api_secret ? `OPENPAYGATE_API_SECRET=${createdSecrets.api_secret}` : '',
          createdSecrets.webhook_secret ? `OPENPAYGATE_WEBHOOK_SECRET=${createdSecrets.webhook_secret}` : '',
          createdSecrets.easypay_secret ? `OPENPAYGATE_EASYPAY_SECRET=${createdSecrets.easypay_secret}` : '',
        ].filter(Boolean).join('\n');
        const easyPaySnippet = [
          `${lang === 'zh' ? '接口地址' : 'Gateway URL'}: ${origin}/easypay`,
          `${lang === 'zh' ? '商户 ID (PID)' : 'Merchant PID'}: ${createdSecrets.api_key || ''}`,
          `${lang === 'zh' ? '商户密钥 (MD5 Key)' : 'MD5 Key'}: ${createdSecrets.easypay_secret || ''}`,
        ].join('\n');
        return (
          <Modal title={lang === 'zh' ? '保存项目密钥（仅展示一次）' : 'Save Project Secrets (Shown Once)'} onClose={() => setModal(null)} footer={<button className="btn btn-primary" onClick={() => setModal(null)}>{t.close}</button>}>
            <div className="callout callout-warn">
              <IconAlert size={15} />
              <span>{lang === 'zh' ? '密钥以 AES-256-GCM 加密存储，关闭后无法再次查看明文（如丢失可在项目列表点击“轮换密钥”）。' : 'Secrets are encrypted with AES-256-GCM and shown only once. Use "Rotate Secrets" if lost.'}</span>
            </div>
            <div className="segmented" style={{ gridTemplateColumns: createdSecrets.easypay_secret ? 'repeat(3, 1fr)' : 'repeat(2, 1fr)' }}>
              <button type="button" className={secretTab === 'raw' ? 'active' : ''} onClick={() => setSecretTab('raw')}>
                {lang === 'zh' ? '原始密钥' : 'Raw Keys'}
              </button>
              <button type="button" className={secretTab === 'env' ? 'active' : ''} onClick={() => setSecretTab('env')}>
                .env
              </button>
              {createdSecrets.easypay_secret && (
                <button type="button" className={secretTab === 'easypay' ? 'active' : ''} onClick={() => setSecretTab('easypay')}>
                  EasyPay
                </button>
              )}
            </div>
            {secretTab === 'raw' &&
              [
                { k: 'api_key', label: 'API Key / EasyPay PID', val: createdSecrets.api_key },
                { k: 'api_secret', label: 'API Secret (HMAC)', val: createdSecrets.api_secret },
                { k: 'webhook_secret', label: 'Webhook Secret', val: createdSecrets.webhook_secret },
                { k: 'easypay_secret', label: 'EasyPay Secret (MD5)', val: createdSecrets.easypay_secret },
              ]
                .filter((x) => x.val)
                .map((item) => (
                  <div className="copy-field" key={item.k}>
                    <div style={{ minWidth: 0 }}>
                      <div className="copy-field-label">{item.label}</div>
                      <div className="copy-field-val mono" style={{ fontSize: 12 }}>{item.val}</div>
                    </div>
                    <button className="btn btn-secondary btn-sm" onClick={() => copyVal(item.k, item.val)}>
                      {copiedKey === item.k ? <IconCheck size={13} /> : <IconCopy size={13} />}
                    </button>
                  </div>
                ))}
            {secretTab === 'env' && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <pre className="demo-webhook-pre" style={{ fontSize: 12 }}>{envSnippet}</pre>
                <button className="btn btn-secondary btn-sm" onClick={() => copyVal('env-block', envSnippet)}>
                  {copiedKey === 'env-block' ? <IconCheck size={13} /> : <IconCopy size={13} />}
                  {copiedKey === 'env-block' ? (lang === 'zh' ? '已复制 .env 配置' : 'Copied .env') : lang === 'zh' ? '一键复制 .env 配置块' : 'Copy .env Block'}
                </button>
              </div>
            )}
            {secretTab === 'easypay' && createdSecrets.easypay_secret && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <pre className="demo-webhook-pre" style={{ fontSize: 12 }}>{easyPaySnippet}</pre>
                <button className="btn btn-secondary btn-sm" onClick={() => copyVal('ep-block', easyPaySnippet)}>
                  {copiedKey === 'ep-block' ? <IconCheck size={13} /> : <IconCopy size={13} />}
                  {copiedKey === 'ep-block' ? (lang === 'zh' ? '已复制 EasyPay 参数' : 'Copied EasyPay Config') : lang === 'zh' ? '一键复制 EasyPay 对接参数' : 'Copy EasyPay Config'}
                </button>
              </div>
            )}
          </Modal>
        );
      })()}

      {modal === 'add_wallet' && (() => {
        const addrInfo = detectAddressFamily(walletAddr);
        const handleAddrInput = (val: string) => {
          setWalletAddr(val);
          const det = detectAddressFamily(val);
          if (det.family === 'tron' && walletChain !== 'tron') {
            if (chainCatalog.some((c) => c.id === 'tron')) handleWalletChainChange('tron');
          } else if (det.family === 'solana' && walletChain !== 'solana') {
            if (chainCatalog.some((c) => c.id === 'solana')) handleWalletChainChange('solana');
          } else if (det.family === 'evm' && selectedWalletChainMeta && selectedWalletChainMeta.family !== 'evm') {
            const firstEvm = chainCatalog.find((c) => c.family === 'evm' && c.scanner_active) || chainCatalog.find((c) => c.family === 'evm');
            if (firstEvm) handleWalletChainChange(firstEvm.id);
          }
        };
        return (
          <Modal
            title={t.ctaAddWallet}
            onClose={() => setModal(null)}
            onSubmit={addrInfo.valid && walletAddr.trim() ? addWallet : undefined}
            footer={<><button className="btn btn-secondary" onClick={() => setModal(null)}>{t.cancel}</button><button className="btn btn-primary" disabled={!addrInfo.valid || !walletAddr.trim()} onClick={addWallet}>{t.confirm}</button></>}
          >
            <div className="field">
              <label>Project</label>
              <select className="select" value={walletProjID} onChange={(e) => setWalletProjID(e.target.value)}>
                <option value="">-- Select --</option>
                {projects.map((p) => <option key={p.ID} value={p.ID}>{p.Name} ({p.APIKey})</option>)}
              </select>
            </div>
            <div className="field">
              <label>
                {lang === 'zh' ? '收款公钥地址（粘贴后自动识别公链类型）' : 'Public Address (auto-detects chain family on paste)'}
              </label>
              <input
                className="input mono"
                value={walletAddr}
                onChange={(e) => handleAddrInput(e.target.value)}
                placeholder="Tron (T...), EVM (0x...), or Solana (Base58)"
              />
              {walletAddr.trim() && (
                <div style={{ fontSize: 11.5, color: addrInfo.valid ? 'var(--success)' : 'var(--danger)' }}>
                  {addrInfo.valid && addrInfo.family
                    ? lang === 'zh'
                      ? `✓ 已识别为 ${addrInfo.family.toUpperCase()} 公钥格式`
                      : `✓ Detected ${addrInfo.family.toUpperCase()} address format`
                    : lang === 'zh'
                      ? '地址格式无效：请检查是否为合法的 TRON (T...) / EVM (0x...) / Solana 公钥'
                      : 'Invalid address format — expected TRON (T...), EVM (0x...), or Solana Base58'}
                </div>
              )}
            </div>
            <div className="form-grid-2">
              <div className="field">
                <label>Chain</label>
                <select className="select" value={walletChain} onChange={(e) => handleWalletChainChange(e.target.value)}>
                  {chainCatalog.map((c) => (
                    <option key={c.id} value={c.id}>{c.name} ({c.token_standard}){!c.scanner_active ? (lang === 'zh' ? ' [未配RPC]' : ' [RPC Off]') : ''}</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label>Asset</label>
                <select className="select" value={walletAsset} onChange={(e) => setWalletAsset(e.target.value)}>
                  {(selectedWalletChainMeta?.tokens || [{ symbol: 'USDT' }, { symbol: 'USDC' }]).map((tk) => (
                    <option key={tk.symbol} value={tk.symbol}>{tk.symbol}</option>
                  ))}
                </select>
              </div>
            </div>
            {selectedWalletTokenMeta && (
              <div className="copy-field">
                <div style={{ minWidth: 0 }}>
                  <div className="copy-field-label">{lang === 'zh' ? '对应代币合约地址' : 'Token Contract'} ({selectedWalletTokenMeta.symbol} · {selectedWalletTokenMeta.decimals} decimals)</div>
                  <div className="copy-field-val mono" style={{ fontSize: 11.5 }}>{selectedWalletTokenMeta.contract_address}</div>
                </div>
                {safeHttpUrl(selectedWalletTokenMeta.explorer_token_url) && (
                  <a href={safeHttpUrl(selectedWalletTokenMeta.explorer_token_url)} target="_blank" rel="noreferrer" className="btn btn-ghost btn-sm" style={{ textDecoration: 'none', padding: '0 6px' }}><IconExternal size={13} /></a>
                )}
              </div>
            )}
            {selectedWalletChainMeta && !selectedWalletChainMeta.scanner_active && (
              <div className="callout callout-warn">
                <IconAlert size={15} />
                <span>{lang === 'zh' ? `当前未配置 ${selectedWalletChainMeta.name} 的 RPC 节点，配置 RPC 后自动生效。` : `${selectedWalletChainMeta.name} RPC scanner is not configured yet.`}</span>
              </div>
            )}
          </Modal>
        );
      })()}

      {modal === 'create_test_order' && (
        <Modal title={t.ctaTestOrder} onClose={() => setModal(null)} onSubmit={createTestOrder} footer={<><button className="btn btn-secondary" onClick={() => setModal(null)}>{t.close}</button><button className="btn btn-primary" onClick={createTestOrder}>{t.confirm}</button></>}>
          <div className="field">
            <label>Project</label>
            <select className="select" value={testProjID} onChange={(e) => setTestProjID(e.target.value)}>
              <option value="">-- Select --</option>
              {projects.map((p) => <option key={p.ID} value={p.ID}>{p.Name}</option>)}
            </select>
          </div>
          <div className="field"><label>Amount (USD)</label><input className="input mono" value={testAmount} onChange={(e) => setTestAmount(e.target.value)} placeholder="19.90" /></div>
          <div className="form-grid-2">
            <div className="field">
              <label>Chain (optional)</label>
              <select className="select" value={testChain} onChange={(e) => handleTestChainChange(e.target.value)}>
                <option value="">Payer Selects</option>
                {chainCatalog.filter((c) => c.scanner_active).map((c) => <option key={c.id} value={c.id}>{c.name} ({c.token_standard})</option>)}
              </select>
            </div>
            <div className="field">
              <label>Asset</label>
              <select className="select" value={testAsset} onChange={(e) => setTestAsset(e.target.value)} disabled={!testChain}>
                {(selectedTestChainMeta?.tokens || [{ symbol: 'USDT' }, { symbol: 'USDC' }]).map((tk) => <option key={tk.symbol} value={tk.symbol}>{tk.symbol}</option>)}
              </select>
            </div>
          </div>
          {testCheckoutURL && (
            <div className="callout callout-success" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
              <span>Checkout Ready!</span>
              <a href={testCheckoutURL} target="_blank" rel="noreferrer" className="btn btn-primary btn-sm" style={{ textDecoration: 'none' }}>{t.openCheckout} <IconExternal size={12} /></a>
            </div>
          )}
        </Modal>
      )}

      {modal === 'edit_chain' && editChain && (
        <Modal
          title={lang === 'zh' ? `配置 ${editChain.name} (${editChain.token_standard})` : `Configure ${editChain.name}`}
          onClose={() => setModal(null)}
          onSubmit={saveEditChain}
          footer={
            <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%' }}>
              <button className="btn btn-secondary" disabled={rpcTesting} onClick={() => runTestChainRPC(editChain.chain_id, parseRPCList(editChainRPCs), editChainAPIKey)}>
                {rpcTesting ? (lang === 'zh' ? '测试中...' : 'Testing...') : (lang === 'zh' ? '测试 RPC 连通性' : 'Test RPC')}
              </button>
              <div style={{ display: 'flex', gap: 8 }}>
                <button className="btn btn-secondary" onClick={() => setModal(null)}>{t.cancel}</button>
                <button className="btn btn-primary" onClick={saveEditChain}>{t.save}</button>
              </div>
            </div>
          }
        >
          <div className="field">
            <label>{lang === 'zh' ? 'RPC 节点列表（每行一个，支持自动故障切换）' : 'RPC URLs (one per line, auto-failover)'}</label>
            <textarea className="input mono" rows={3} style={{ height: 'auto', padding: '8px 10px', fontSize: 12 }} value={editChainRPCs} onChange={(e) => setEditChainRPCs(e.target.value)} placeholder="https://..." />
          </div>
          {editChain.family === 'tron' && (
            <div className="field">
              <label>TronGrid API Key {editChain.has_api_key ? (lang === 'zh' ? '（已加密存储，留空保持不变）' : '(saved encrypted; leave blank to keep)') : '(optional)'}</label>
              <input className="input mono" type="password" value={editChainAPIKey} onChange={(e) => setEditChainAPIKey(e.target.value)} placeholder="TRON-PRO-API-KEY" />
            </div>
          )}
          <div className="field">
            <label>{lang === 'zh' ? '安全确认区块数 (Confirmations)' : 'Required Confirmations'}</label>
            <input className="input mono" type="number" value={editChainConfs} onChange={(e) => setEditChainConfs(e.target.value)} />
          </div>
          <CollapsibleSection
            title={lang === 'zh' ? '高级扫块与防回滚参数' : 'Advanced Scanner & Reorg Tuning'}
            summary={`Lookback ${editChainLookback} · Range ${editChainMaxRange}`}
          >
            <div className="form-grid-2">
              <div className="field"><label>{lang === 'zh' ? 'Reorg 回溯块' : 'Reorg Lookback'}</label><input className="input mono" type="number" value={editChainLookback} onChange={(e) => setEditChainLookback(e.target.value)} /></div>
              <div className="field"><label>{lang === 'zh' ? '单次扫块跨度' : 'Max Scan Range'}</label><input className="input mono" type="number" value={editChainMaxRange} onChange={(e) => setEditChainMaxRange(e.target.value)} /></div>
            </div>
          </CollapsibleSection>
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
            <input type="checkbox" checked={editChainEnabled} onChange={(e) => setEditChainEnabled(e.target.checked)} />
            {lang === 'zh' ? '启用该链（保存后立即热启动扫块器并开放收银台）' : 'Enable this chain (hot-reloads scanner immediately)'}
          </label>
          {rpcTestResult && (
            <div className={`callout ${rpcTestResult.ok ? 'callout-success' : 'callout-danger'}`}>
              {rpcTestResult.ok ? <IconCheck size={15} /> : <IconAlert size={15} />}
              <span>{rpcTestResult.ok ? `${lang === 'zh' ? '连通成功 · 最新区块' : 'Connected · Latest block'} #${rpcTestResult.latest_block} (${rpcTestResult.latency_ms}ms)` : rpcTestResult.error}</span>
            </div>
          )}
        </Modal>
      )}

      {modal === 'add_token' && addTokenChain && (
        <Modal title={lang === 'zh' ? `添加稳定币到 ${addTokenChain.name}` : `Add Token to ${addTokenChain.name}`} onClose={() => setModal(null)} onSubmit={createToken} footer={<><button className="btn btn-secondary" onClick={() => setModal(null)}>{t.cancel}</button><button className="btn btn-primary" onClick={createToken}>{t.confirm}</button></>}>
          <div className="form-grid-2">
            <div className="field"><label>{lang === 'zh' ? '代币符号 (Symbol)' : 'Symbol'}</label><input className="input mono" value={newTokSymbol} onChange={(e) => setNewTokSymbol(e.target.value)} placeholder="USDC / DAI / FDUSD" /></div>
            <div className="field"><label>{lang === 'zh' ? '精度 (Decimals)' : 'Decimals'}</label><input className="input mono" type="number" value={newTokDecimals} onChange={(e) => setNewTokDecimals(e.target.value)} placeholder="6 or 18" /></div>
          </div>
          <div className="field">
            <label>{lang === 'zh' ? '合约地址 (Contract Address)' : 'Contract Address'}</label>
            <div style={{ display: 'flex', gap: 8 }}>
              <input className="input mono" style={{ flex: 1 }} value={newTokContract} onChange={(e) => setNewTokContract(e.target.value)} placeholder={addTokenChain.family === 'tron' ? 'T... (34 chars Base58)' : addTokenChain.family === 'solana' ? 'SPL Mint address (Base58)' : '0x... (42 chars hex)'} />
              <button className="btn btn-secondary btn-sm" disabled={probingToken || !addTokenChain.rpc_urls.length} onClick={probeNewToken}>{probingToken ? (lang === 'zh' ? '读取中...' : 'Probing...') : (lang === 'zh' ? '自动读取' : 'Auto-detect')}</button>
            </div>
          </div>
          <div className="field"><label>{lang === 'zh' ? '兼容别名（可选，逗号分隔，如 USDT）' : 'Aliases (optional, comma-separated)'}</label><input className="input mono" value={newTokAliases} onChange={(e) => setNewTokAliases(e.target.value)} placeholder="USDT" /></div>
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
            <input type="checkbox" checked={newTokEnabled} onChange={(e) => setNewTokEnabled(e.target.checked)} />
            {lang === 'zh' ? '立即启用该代币' : 'Enable token immediately'}
          </label>
        </Modal>
      )}

      {modal === 'add_chain' && (
        <Modal title={lang === 'zh' ? '新增自定义 EVM 公链' : 'Add Custom EVM Chain'} onClose={() => setModal(null)} onSubmit={createCustomChain} footer={<><button className="btn btn-secondary" onClick={() => setModal(null)}>{t.cancel}</button><button className="btn btn-primary" onClick={createCustomChain}>{t.confirm}</button></>}>
          <div className="form-grid-2">
            <div className="field"><label>{lang === 'zh' ? '链 ID（唯一标识）' : 'Chain ID (slug)'}</label><input className="input mono" value={newChainID} onChange={(e) => setNewChainID(e.target.value)} placeholder="optimism" /></div>
            <div className="field"><label>{lang === 'zh' ? '显示名称' : 'Display Name'}</label><input className="input" value={newChainName} onChange={(e) => setNewChainName(e.target.value)} placeholder="OP Mainnet" /></div>
          </div>
          <div className="form-grid-3">
            <div className="field"><label>EVM Chain ID</label><input className="input mono" type="number" value={newChainEVMID} onChange={(e) => setNewChainEVMID(e.target.value)} placeholder="10" /></div>
            <div className="field"><label>{lang === 'zh' ? '代币标准' : 'Standard'}</label><input className="input mono" value={newChainStd} onChange={(e) => setNewChainStd(e.target.value)} placeholder="ERC-20" /></div>
            <div className="field"><label>{lang === 'zh' ? '确认数' : 'Confirmations'}</label><input className="input mono" type="number" value={newChainConfs} onChange={(e) => setNewChainConfs(e.target.value)} placeholder="20" /></div>
          </div>
          <div className="field"><label>{lang === 'zh' ? 'RPC 节点列表（每行一个）' : 'RPC URLs (one per line)'}</label><textarea className="input mono" rows={2} style={{ height: 'auto', padding: '8px 10px', fontSize: 12 }} value={newChainRPCs} onChange={(e) => setNewChainRPCs(e.target.value)} placeholder="https://mainnet.optimism.io" /></div>
          <div className="form-grid-2">
            <div className="field"><label>{lang === 'zh' ? '交易浏览器前缀（可选）' : 'Tx Explorer Prefix'}</label><input className="input mono" value={newChainTxExp} onChange={(e) => setNewChainTxExp(e.target.value)} placeholder="https://optimistic.etherscan.io/tx/" /></div>
            <div className="field"><label>{lang === 'zh' ? '合约浏览器前缀（可选）' : 'Token Explorer Prefix'}</label><input className="input mono" value={newChainTokExp} onChange={(e) => setNewChainTokExp(e.target.value)} placeholder="https://optimistic.etherscan.io/token/" /></div>
          </div>
          <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
            <input type="checkbox" checked={newChainEnabled} onChange={(e) => setNewChainEnabled(e.target.checked)} />
            {lang === 'zh' ? '立即启用并启动扫块' : 'Enable and start scanner immediately'}
          </label>
        </Modal>
      )}

      {/* Inspector Drawers */}
      <OrderDrawer
        order={liveInspectedOrder}
        projectName={liveInspectedOrder ? projectNameById(liveInspectedOrder.ProjectID) : ''}
        webhooks={webhooks}
        lang={lang}
        copiedKey={copiedKey}
        demoMode={demoMode}
        pendingIds={pendingIds}
        onCopy={copyVal}
        onMarkPaid={markOrderPaid}
        onCancelOrder={cancelOrder}
        onResendWebhook={resendWebhook}
        onClose={closeOrderDrawer}
      />

      <WebhookDrawer
        webhook={liveInspectedWebhook}
        lang={lang}
        demoMode={demoMode}
        pendingIds={pendingIds}
        onResend={resendWebhook}
        onOpenOrder={(orderID) => {
          setInspectedWebhook(null);
          const found = orders.find((o) => o.ID === orderID);
          if (found) {
            openOrderDrawer(found);
          } else {
            setPage('orders');
            setOrderQuery(orderID);
            setOrderOffset(0);
            void fetchOrders(orderID, 'all', 0);
          }
        }}
        onClose={() => setInspectedWebhook(null)}
      />

      {/* High-Risk Semantic Confirm Dialog */}
      {confirmState && (
        <ConfirmDialog
          title={confirmState.title}
          description={confirmState.description}
          consequences={confirmState.consequences}
          confirmLabel={confirmState.confirmLabel}
          cancelLabel={t.cancel}
          danger={confirmState.danger}
          busy={confirmBusy}
          onCancel={() => !confirmBusy && setConfirmState(null)}
          onConfirm={async () => {
            setConfirmBusy(true);
            try {
              await confirmState.onConfirm();
              setConfirmState(null);
            } finally {
              setConfirmBusy(false);
            }
          }}
        />
      )}

      {/* Global Command Palette & Shortcuts Help */}
      <CommandPalette
        open={cmdkOpen}
        lang={lang}
        items={commandItems}
        onClose={() => setCmdkOpen(false)}
        onSearchOrder={(q) => {
          setPage('orders');
          setOrderQuery(q);
          setOrderStatus('all');
          setOrderOffset(0);
          void fetchOrders(q, 'all', 0);
        }}
      />

      <ShortcutsModal open={shortcutsOpen} lang={lang} onClose={() => setShortcutsOpen(false)} />

      {/* Floating Toast / Undo Toast */}
      {toast && <ToastItem toast={toast} onDismiss={() => setToast(null)} />}
    </div>
  );
}
