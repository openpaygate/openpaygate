import React, { useEffect, useMemo, useRef, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import {
  AdminBootSkeleton,
  CollapsibleSection,
  ConfirmDialog,
  DashboardSkeleton,
  EmptyState,
  Modal,
  StatusBadge,
  ToastItem,
  ToastMessage,
  formatDurationHuman,
  safeFetchJSON,
} from './lib/ui';
import { copyToClipboard, safeHttpUrl } from './lib/utils';
import { CommandItem, CommandPalette, ShortcutsModal } from './components/CommandPalette';
import { OrderDrawer, WebhookDrawer } from './components/OrderDrawer';
import {
  ChainDot,
  IconAlert,
  IconCheck,
  IconChevronDown,
  IconChevronRight,
  IconClose,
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
  IconSparkles,
  IconSun,
  IconWallet,
  IconWebhook,
} from './icons';

type Lang = 'zh' | 'en';

type ScannerHealth = {
  chain: string;
  status: string;
  latest_block: number;
  scanned_block: number;
  lag_blocks: number;
  last_error?: string;
};

type CatalogToken = {
  symbol: string;
  contract_address: string;
  decimals: number;
  explorer_token_url?: string;
};

type CatalogChain = {
  id: string;
  name: string;
  family: string;
  token_standard: string;
  evm_chain_id?: number;
  required_confirmations: number;
  scanner_active: boolean;
  tokens: CatalogToken[];
};

type ChainConfigToken = {
  id: string;
  chain_id: string;
  symbol: string;
  aliases: string[];
  contract_address: string;
  decimals: number;
  is_enabled: boolean;
  sort_order: number;
  explorer_token_url?: string;
};

type ChainConfigItem = {
  chain_id: string;
  name: string;
  family: string;
  token_standard: string;
  evm_chain_id?: number;
  explorer_tx_base_url: string;
  explorer_token_base_url: string;
  rpc_urls: string[];
  has_api_key: boolean;
  required_confirmations: number;
  reorg_lookback_blocks: number;
  max_scan_block_range: number;
  is_enabled: boolean;
  scanner_active: boolean;
  sort_order: number;
  tokens: ChainConfigToken[];
};

type NavPage = 'overview' | 'projects' | 'wallets' | 'chains' | 'orders' | 'orphans' | 'webhooks' | 'settings' | 'security';
type ModalKind =
  | null
  | 'create_project'
  | 'edit_project'
  | 'add_wallet'
  | 'create_test_order'
  | 'show_secrets'
  | 'edit_chain'
  | 'add_chain'
  | 'add_token';

const I18N = {
  zh: {
    setupTitle: '初始化管理员账号',
    loginTitle: '登录支付控制台',
    setupDesc: '首次启动网关，请设置管理员账号与至少 10 位的强密码。',
    loginDesc: '100% 非托管多链稳定币支付网关 · 资金直达自有钱包',
    username: '管理员用户名',
    password: '密码',
    totpCode: '2FA 动态验证码 (6 位)',
    totpPlaceholder: '输入 Authenticator 中的 6 位验证码',
    passSetupPlaceholder: '请设置至少 10 位强密码',
    passLoginPlaceholder: '输入管理员密码',
    setupBtn: '完成初始化并登录',
    loginBtn: '登录控制台',
    loginFailed: '登录失败，请检查账号和密码',
    secWorkspace: '工作台',
    secPayments: '收款管理',
    secOps: '风控与安全',
    navOverview: '概览总览',
    navOrders: '收款订单',
    navProjects: '商户项目',
    navWallets: '观察钱包',
    navChains: '链与稳定币',
    navOrphans: '孤儿补单',
    navWebhooks: '回调日志',
    navSettings: '运营设置',
    navSecurity: '安全与 2FA',
    dark: '深色',
    light: '浅色',
    logout: '退出',
    refresh: '刷新',
    syncing: '同步中',
    exportCsv: '导出 CSV',
    ctaTestCheckout: '创建测试收银台',
    ctaNewProject: '新建项目',
    ctaAddWallet: '绑定收款钱包',
    ctaTestOrder: '创建测试订单',
    titleOverview: '概览总览',
    titleProjects: '商户项目与密钥',
    titleWallets: '非托管观察钱包',
    titleChains: '公链与稳定币运营配置',
    titleOrders: '收款订单',
    titleOrphans: '孤儿入账与手动补单',
    titleWebhooks: 'Webhook / 易支付回调日志',
    titleSettings: '全局运营设置（汇率 / 告警）',
    titleSecurity: '管理员安全设置 (密码 / 2FA)',
    kpiVolume: '已确认收款总额 (当前页)',
    kpiVolumeSub: '0% 平台抽成 · 100% 直达钱包',
    kpiOrders: '总订单数',
    kpiOrdersSub: '支持多链自动确认与 Reorg 防护',
    kpiWallets: '在线观察钱包',
    kpiWalletsSub: '覆盖 {n} 个商户项目',
    kpiOrphans: '待核销孤儿入账',
    kpiOrphansSub: '金额偏差自动留痕，一键补单',
    scannerTitle: '链上扫块与 RPC 节点监控',
    scannerSub: '实时追踪各公链最新区块、扫描游标与延迟',
    scannerCount: '{n} 条链已接入',
    scannerEmpty: '尚未在环境变量或链配置中启用公链 RPC 节点（TRON / SOLANA / BSC / BASE 等）。',
    recentOrders: '最近订单动态',
    recentOrdersSub: '快速预览最新 8 笔收款订单',
    viewAll: '查看全部 →',
    searchPlaceholder: '搜索 Order ID / 商户单号 / 收款地址...',
    allStatus: '全部状态',
    searchBtn: '查询',
    prevPage: '上一页',
    nextPage: '下一页',
    cancel: '取消',
    confirm: '确认',
    close: '关闭',
    save: '保存',
    edit: '编辑',
    rotateSecrets: '轮换密钥',
    markPaid: '人工确认已付',
    cancelOrder: '取消订单',
    openCheckout: '收银台',
    awaitSelect: '待买家选择',
    enabled: '已开启',
    disabled: '关闭',
    active: '启用',
    inactive: '停用',
    delete: '删除',
    resend: '重新投递',
    bind: '补单',
    secChangePassTitle: '修改管理员密码',
    secChangePassSub: '建议使用 12 位以上高强度密码；若遗忘密码可通过 CLI `openpaygate reset-password` 重置。',
    curPassword: '当前密码',
    newPassword: '新密码（至少 10 位）',
    updatePassBtn: '更新密码',
    secTotpTitle: '双重身份验证 (TOTP 2FA)',
    secTotpSub: '使用 Google Authenticator / 1Password / Authy 扫描二维码，大幅提升后台安全性。',
    totpEnabledBadge: '已启用 2FA',
    totpDisabledBadge: '未启用',
    setupTotpBtn: '生成 2FA 二维码',
    verifyEnableTotp: '验证并启用 2FA',
    disableTotpBtn: '关闭 2FA',
    editProjTitle: '编辑项目参数',
    orderTTL: '订单有效期（秒，60–86400）',
    gracePeriod: '超时宽限期（秒，0–86400）',
  },
  en: {
    setupTitle: 'Initialize Admin Account',
    loginTitle: 'Sign In to Console',
    setupDesc: 'First-time setup: create an admin account with a strong password (>= 10 characters).',
    loginDesc: '100% Non-Custodial Multi-Chain Stablecoin Gateway · Direct to Your Wallet',
    username: 'Admin Username',
    password: 'Password',
    totpCode: '2FA Code (6 digits)',
    totpPlaceholder: 'Enter 6-digit code from Authenticator',
    passSetupPlaceholder: 'Strong password (>= 10 chars)',
    passLoginPlaceholder: 'Enter admin password',
    setupBtn: 'Complete Setup & Sign In',
    loginBtn: 'Sign In',
    loginFailed: 'Sign in failed. Please check credentials.',
    secWorkspace: 'Workspace',
    secPayments: 'Payments',
    secOps: 'Ops & Security',
    navOverview: 'Overview',
    navOrders: 'Orders',
    navProjects: 'Projects',
    navWallets: 'Wallets',
    navChains: 'Chains & Tokens',
    navOrphans: 'Orphans',
    navWebhooks: 'Webhooks',
    navSettings: 'Settings',
    navSecurity: 'Security & 2FA',
    dark: 'Dark',
    light: 'Light',
    logout: 'Sign Out',
    refresh: 'Refresh',
    syncing: 'Syncing',
    exportCsv: 'Export CSV',
    ctaTestCheckout: 'Test Checkout',
    ctaNewProject: 'New Project',
    ctaAddWallet: 'Add Wallet',
    ctaTestOrder: 'Create Test Order',
    titleOverview: 'Overview',
    titleProjects: 'Projects & Secrets',
    titleWallets: 'Watch-Only Wallets',
    titleChains: 'Chains & Stablecoins Config',
    titleOrders: 'Payment Orders',
    titleOrphans: 'Orphan Transfers & Manual Bind',
    titleWebhooks: 'Webhook / EasyPay Deliveries',
    titleSettings: 'System Settings (FX Rates / Alerts)',
    titleSecurity: 'Admin Security (Password / 2FA)',
    kpiVolume: 'Confirmed Volume (Page)',
    kpiVolumeSub: '0% fee · 100% direct to wallet',
    kpiOrders: 'Total Orders',
    kpiOrdersSub: 'Multi-chain confirmations + Reorg guard',
    kpiWallets: 'Active Wallets',
    kpiWalletsSub: 'Across {n} merchant projects',
    kpiOrphans: 'Unmatched Orphans',
    kpiOrphansSub: 'Amount mismatches captured for 1-click bind',
    scannerTitle: 'Chain Scanners & RPC Health',
    scannerSub: 'Real-time latest block, scan cursor, and block lag',
    scannerCount: '{n} chains active',
    scannerEmpty: 'No chain RPC URLs configured yet (TRON / SOLANA / BSC / BASE, etc.).',
    recentOrders: 'Recent Orders',
    recentOrdersSub: 'Latest 8 payment orders',
    viewAll: 'View All →',
    searchPlaceholder: 'Search Order ID / Merchant Order ID / Address...',
    allStatus: 'All Statuses',
    searchBtn: 'Search',
    prevPage: 'Prev',
    nextPage: 'Next',
    cancel: 'Cancel',
    confirm: 'Confirm',
    close: 'Close',
    save: 'Save',
    edit: 'Edit',
    rotateSecrets: 'Rotate Secrets',
    markPaid: 'Mark Paid',
    cancelOrder: 'Cancel',
    openCheckout: 'Checkout',
    awaitSelect: 'Awaiting selection',
    enabled: 'Enabled',
    disabled: 'Off',
    active: 'Active',
    inactive: 'Disabled',
    delete: 'Delete',
    resend: 'Resend',
    bind: 'Bind',
    secChangePassTitle: 'Change Admin Password',
    secChangePassSub: 'Use a strong password (>= 10 chars). If locked out, run CLI `openpaygate reset-password`.',
    curPassword: 'Current Password',
    newPassword: 'New Password (>= 10 chars)',
    updatePassBtn: 'Update Password',
    secTotpTitle: 'Two-Factor Authentication (TOTP 2FA)',
    secTotpSub: 'Scan QR with Google Authenticator / 1Password / Authy to protect your admin console.',
    totpEnabledBadge: '2FA Enabled',
    totpDisabledBadge: 'Not Enabled',
    setupTotpBtn: 'Setup 2FA QR Code',
    verifyEnableTotp: 'Verify & Enable 2FA',
    disableTotpBtn: 'Disable 2FA',
    editProjTitle: 'Edit Project Settings',
    orderTTL: 'Order TTL (seconds, 60–86400)',
    gracePeriod: 'Grace Period (seconds, 0–86400)',
  },
};

const VALID_PAGES: NavPage[] = ['overview', 'projects', 'wallets', 'chains', 'orders', 'orphans', 'webhooks', 'settings', 'security'];

function readPageFromURL(): NavPage {
  const tab = new URLSearchParams(window.location.search).get('tab');
  return tab && VALID_PAGES.includes(tab as NavPage) ? (tab as NavPage) : 'overview';
}

function detectAddressFamily(raw: string): { family: 'evm' | 'tron' | 'solana' | null; valid: boolean } {
  const v = raw.trim();
  if (!v) return { family: null, valid: true };
  if (/^0x[0-9a-fA-F]{40}$/.test(v)) return { family: 'evm', valid: true };
  if (/^T[1-9A-HJ-NP-Za-km-z]{33}$/.test(v)) return { family: 'tron', valid: true };
  if (/^[1-9A-HJ-NP-Za-km-z]{32,44}$/.test(v) && !v.startsWith('0x')) return { family: 'solana', valid: true };
  return { family: null, valid: false };
}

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
      setPageState(nextPage);
      setOrderQuery(q);
      setOrderStatus(st);
      if (!sp.get('order_id')) setInspectedOrder(null);
      if (nextPage === 'orders') {
        void fetchOrders(q, st, 0);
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

  const fetchOrders = async (q = orderQuery, st = orderStatus, off = orderOffset) => {
    const params = new URLSearchParams({
      limit: String(orderLimit),
      offset: String(off),
    });
    if (st && st !== 'all') params.set('status', st);
    if (q.trim()) params.set('q', q.trim());
    // Keep order filters reflected in URL for spatial continuity without polluting history stack.
    if (window.location.search.includes('tab=orders')) {
      const url = new URL(window.location.href);
      if (q.trim()) url.searchParams.set('q', q.trim());
      else url.searchParams.delete('q');
      if (st && st !== 'all') url.searchParams.set('status', st);
      else url.searchParams.delete('status');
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
    const needSetup = initialized === false;
    return (
      <div className="auth-page">
        <div className="auth-card">
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 22 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 10, color: 'var(--primary)' }}>
              <IconLogo size={26} />
              <span style={{ fontSize: 17, fontWeight: 700, color: 'var(--text)', letterSpacing: '-0.02em' }}>
                OpenPayGate
              </span>
            </div>
            <div style={{ display: 'flex', gap: 6 }}>
              <button className="btn btn-ghost btn-sm" onClick={toggleLang}>
                {lang === 'zh' ? 'EN' : '中文'}
              </button>
              <button className="btn btn-ghost btn-sm" onClick={onToggleTheme} aria-label="Toggle theme">
                {theme === 'light' ? <IconMoon size={15} /> : <IconSun size={15} />}
              </button>
            </div>
          </div>

          <h2 style={{ margin: '0 0 6px', fontSize: 19, fontWeight: 700 }}>
            {needSetup ? t.setupTitle : t.loginTitle}
          </h2>
          <p style={{ margin: '0 0 22px', fontSize: 13, color: 'var(--muted)', lineHeight: 1.5 }}>
            {needSetup ? t.setupDesc : t.loginDesc}
          </p>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div className="field">
              <label>{t.username}</label>
              <input className="input" value={username} onChange={(e) => setUsername(e.target.value)} placeholder="admin" />
            </div>
            <div className="field">
              <label>{t.password}</label>
              <input
                className="input"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && doAuth(needSetup ? '/admin/api/setup' : '/admin/api/login')}
                placeholder={needSetup ? t.passSetupPlaceholder : t.passLoginPlaceholder}
              />
            </div>

            {!needSetup && totpRequired && (
              <div className="field">
                <label>{t.totpCode}</label>
                <input
                  className="input mono"
                  value={totpCode}
                  onChange={(e) => setTotpCode(e.target.value)}
                  onKeyDown={(e) => e.key === 'Enter' && doAuth('/admin/api/login')}
                  placeholder={t.totpPlaceholder}
                  autoFocus
                />
              </div>
            )}

            {authErr && (
              <div className="callout callout-danger">
                <IconAlert size={15} />
                <span>{authErr}</span>
              </div>
            )}

            <button
              className="btn btn-primary btn-lg"
              style={{ width: '100%', marginTop: 4 }}
              onClick={() => doAuth(needSetup ? '/admin/api/setup' : '/admin/api/login')}
            >
              {needSetup ? t.setupBtn : t.loginBtn}
            </button>

            {demoMode && (
              <button
                className="btn btn-ghost btn-lg"
                style={{ width: '100%', borderColor: 'var(--primary)', color: 'var(--primary)' }}
                onClick={doDemoLogin}
              >
                {lang === 'zh' ? '🛡️ 一键免密进入只读演示后台' : '🛡️ One-Click Read-Only Demo Login'}
              </button>
            )}
          </div>

          <div style={{ marginTop: 22, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 6, fontSize: 12, color: 'var(--muted)' }}>
            <IconShield size={13} />
            <span>Zero Private Keys · Non-Custodial</span>
          </div>
        </div>
      </div>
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
              <a href="/admin/api/orders/export.csv" className="btn btn-secondary" style={{ textDecoration: 'none' }}>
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
          {/* OVERVIEW PAGE */}
          {!dashboardLoaded && <DashboardSkeleton />}
          {dashboardLoaded && page === 'overview' && (
            <>
              {/* Intent-Driven Onboarding Checklist */}
              {showOnboarding && (
                <div className="onboarding-card">
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <span style={{ color: 'var(--primary)', display: 'inline-flex' }}><IconSparkles size={16} /></span>
                      <div>
                        <div style={{ fontSize: 14.5, fontWeight: 600 }}>
                          {lang === 'zh' ? '快速启动向导 · 4 步完成首笔稳定币收款' : 'Quick Start · 4 Steps to Accept Stablecoins'}
                        </div>
                        <div style={{ fontSize: 12, color: 'var(--muted)' }}>
                          {lang === 'zh'
                            ? `已完成 ${onboardingDoneCount} / ${onboardingSteps.length} 步，点击任意卡片直接配置`
                            : `${onboardingDoneCount} of ${onboardingSteps.length} completed — click any step to configure`}
                        </div>
                      </div>
                    </div>
                    <button
                      className="btn btn-ghost btn-sm"
                      onClick={() => {
                        setOnboardingDismissed(true);
                        localStorage.setItem('opg_onboarding_dismissed', '1');
                      }}
                    >
                      {lang === 'zh' ? '暂不显示' : 'Dismiss'}
                    </button>
                  </div>
                  <div className="onboarding-steps">
                    {onboardingSteps.map((step) => (
                      <button
                        key={step.id}
                        type="button"
                        className={`onboarding-step ${step.done ? 'done' : ''}`}
                        onClick={step.onClick}
                      >
                        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, width: '100%' }}>
                          <span style={{ fontSize: 13, fontWeight: 600, color: 'var(--text)' }}>{step.title}</span>
                          {step.done && (
                            <span style={{ color: 'var(--success)', display: 'inline-flex', flexShrink: 0 }}>
                              <IconCheck size={14} />
                            </span>
                          )}
                        </div>
                        <span style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.45 }}>{step.desc}</span>
                      </button>
                    ))}
                  </div>
                </div>
              )}

              {/* Actionable Health Strip (only shown when attention is needed) */}
              {(orphans.length > 0 || degradedScanners.length > 0 || failedWebhooksCount > 0) && (
                <div className="health-strip">
                  {orphans.length > 0 && (
                    <button type="button" className="health-chip health-chip-warn" onClick={() => setPage('orphans')}>
                      <IconAlert size={14} />
                      <span>
                        {lang === 'zh' ? `${orphans.length} 笔孤儿入账待补单 → 去核销` : `${orphans.length} unmatched orphan(s) → Reconcile`}
                      </span>
                    </button>
                  )}
                  {degradedScanners.map((s) => (
                    <button
                      key={s.chain}
                      type="button"
                      className="health-chip health-chip-danger"
                      onClick={() => {
                        const cfg = chainConfigs.find((c) => c.chain_id === s.chain);
                        if (cfg) openEditChain(cfg);
                        else setPage('chains');
                      }}
                    >
                      <IconAlert size={14} />
                      <span>
                        {lang === 'zh'
                          ? `${s.chain.toUpperCase()} 扫块异常/延迟 ${s.lag_blocks} 块 → 检查 RPC`
                          : `${s.chain.toUpperCase()} scanner degraded (lag ${s.lag_blocks}) → Check RPC`}
                      </span>
                    </button>
                  ))}
                  {failedWebhooksCount > 0 && (
                    <button type="button" className="health-chip health-chip-danger" onClick={() => setPage('webhooks')}>
                      <IconWebhook size={14} />
                      <span>
                        {lang === 'zh' ? `${failedWebhooksCount} 条回调投递失败 → 查看重发` : `${failedWebhooksCount} failed webhook(s) → Inspect`}
                      </span>
                    </button>
                  )}
                </div>
              )}

              <div className="kpi-grid">
                <div className="kpi-card clickable" onClick={() => setPage('orders')} title={lang === 'zh' ? '点击查看全部订单' : 'View all orders'}>
                  <div className="kpi-label">{t.kpiVolume}</div>
                  <div className="kpi-value mono">${kpis.paidVolume.toFixed(2)}</div>
                  <div className="kpi-sub">{t.kpiVolumeSub}</div>
                </div>
                <div className="kpi-card clickable" onClick={() => setPage('orders')}>
                  <div className="kpi-label">{t.kpiOrders}</div>
                  <div className="kpi-value mono">{ordersTotal}</div>
                  <div className="kpi-sub">{t.kpiOrdersSub}</div>
                </div>
                <div className="kpi-card clickable" onClick={() => setPage('wallets')}>
                  <div className="kpi-label">{t.kpiWallets}</div>
                  <div className="kpi-value mono">{kpis.enabledWallets} <span style={{ fontSize: 15, color: 'var(--muted)', fontWeight: 500 }}>/ {wallets.length}</span></div>
                  <div className="kpi-sub">{t.kpiWalletsSub.replace('{n}', String(projects.length))}</div>
                </div>
                <div className="kpi-card clickable" onClick={() => setPage('orphans')}>
                  <div className="kpi-label">{t.kpiOrphans}</div>
                  <div className="kpi-value mono" style={{ color: orphans.length > 0 ? 'var(--warn)' : undefined }}>
                    {orphans.length}
                  </div>
                  <div className="kpi-sub">{t.kpiOrphansSub}</div>
                </div>
              </div>

              {/* Scanner Health */}
              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">{t.scannerTitle}</h3>
                    <div className="panel-subtitle">{t.scannerSub}</div>
                  </div>
                  <span className="badge badge-neutral">{t.scannerCount.replace('{n}', String(scanners.length))}</span>
                </div>
                {scanners.length > 0 ? (
                  <div className="scanner-grid">
                    {scanners.map((s) => {
                      const cfg = chainConfigs.find((c) => c.chain_id === s.chain);
                      return (
                        <div
                          className={`scanner-item ${cfg ? 'clickable' : ''}`}
                          key={s.chain}
                          onClick={() => cfg && openEditChain(cfg)}
                          title={cfg ? (lang === 'zh' ? '点击就地配置 RPC 参数' : 'Click to configure RPC') : undefined}
                        >
                          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
                            <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 600, fontSize: 13.5 }}>
                              <ChainDot chain={s.chain} />
                              <span>{s.chain.toUpperCase()}</span>
                            </div>
                            <StatusBadge status={s.status} lang={lang} />
                          </div>
                          <div className="mono" style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                            Cursor: {s.scanned_block} / Latest: {s.latest_block}
                          </div>
                          <div className="mono" style={{ fontSize: 11.5, color: s.lag_blocks > scannerLagLimit(s.chain) ? 'var(--warn)' : 'var(--muted)', marginTop: 3 }}>
                            Lag: {s.lag_blocks} blocks
                          </div>
                          {s.last_error && (
                            <div style={{ fontSize: 11.5, color: 'var(--danger)', marginTop: 6, wordBreak: 'break-word' }}>
                              {s.last_error}
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                ) : (
                  <EmptyState
                    icon={<IconShield size={20} />}
                    title={lang === 'zh' ? '尚未启用任何公链扫块器' : 'No Active Chain Scanners'}
                    description={t.scannerEmpty}
                    action={{ label: lang === 'zh' ? '前往配置公链 RPC' : 'Configure Chain RPCs', onClick: () => setPage('chains') }}
                  />
                )}
              </div>

              {/* Recent Orders */}
              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">{t.recentOrders}</h3>
                    <div className="panel-subtitle">{t.recentOrdersSub}</div>
                  </div>
                  <button className="btn btn-ghost btn-sm" onClick={() => setPage('orders')}>{t.viewAll}</button>
                </div>
                <div className="table-wrap">
                  <table className="data-table">
                    <thead>
                      <tr><th>Order ID</th><th>Merchant Order</th><th>Chain / Asset</th><th>Expected</th><th>Status</th><th>Checkout</th></tr>
                    </thead>
                    <tbody>
                      {orders.slice(0, 8).map((o) => (
                        <tr key={o.ID} className="row-clickable" onClick={() => openOrderDrawer(o)}>
                          <td className="mono" style={{ fontSize: 12 }}>{o.ID}</td>
                          <td style={{ fontWeight: 500 }}>{o.MerchantOrderID}</td>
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
                            <a href={`/checkout/${o.CheckoutToken}`} target="_blank" rel="noreferrer" style={{ display: 'inline-flex', alignItems: 'center', gap: 4, fontSize: 12.5 }}>
                              {t.openCheckout} <IconExternal size={12} />
                            </a>
                          </td>
                        </tr>
                      ))}
                      {orders.length === 0 && (
                        <tr>
                          <td colSpan={6}>
                            <EmptyState
                              icon={<IconReceipt size={20} />}
                              title={lang === 'zh' ? '暂无收款订单' : 'No Orders Yet'}
                              description={lang === 'zh' ? '创建一笔测试订单，即可立即体验非托管多链收银台。' : 'Create a test order to preview the non-custodial checkout flow.'}
                              action={!demoMode ? { label: t.ctaTestOrder, onClick: () => { setTestCheckoutURL(''); setModal('create_test_order'); } } : undefined}
                            />
                          </td>
                        </tr>
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            </>
          )}

          {/* PROJECTS PAGE */}
          {dashboardLoaded && page === 'projects' && (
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
                            action={!demoMode ? { label: t.ctaNewProject, onClick: () => setModal('create_project') } : undefined}
                          />
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {/* WALLETS PAGE */}
          {dashboardLoaded && page === 'wallets' && (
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
                            action={!demoMode ? { label: t.ctaAddWallet, onClick: () => setModal('add_wallet') } : undefined}
                          />
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {/* CHAINS & TOKENS CONFIG PAGE */}
          {dashboardLoaded && page === 'chains' && (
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
                              {c.scanner_active
                                ? (lang === 'zh' ? '扫块运行中' : 'Scanner Live')
                                : (lang === 'zh' ? '已停用' : 'Disabled')}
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
                                    <button
                                      className="btn btn-ghost btn-sm"
                                      style={{ padding: '0 5px' }}
                                      onClick={() => copyVal(tk.id, tk.contract_address)}
                                    >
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
          )}

          {/* ORDERS PAGE */}
          {dashboardLoaded && page === 'orders' && (
            <div className="panel">
              <div className="panel-header" style={{ flexWrap: 'wrap', gap: 12 }}>
                <div>
                  <h3 className="panel-title">{t.titleOrders} ({ordersTotal})</h3>
                  <div className="panel-subtitle">
                    {lang === 'zh' ? '点击任意订单行展开详情抽屉 · 支持 / 搜索、J/K 选择、Enter 查看' : 'Click any row to inspect · Press / to search, J/K to navigate, Enter to inspect'}
                  </div>
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                  <input
                    ref={orderSearchRef}
                    className="input"
                    style={{ width: '100%', maxWidth: 250, flex: '1 1 180px', height: 34 }}
                    value={orderQuery}
                    onChange={(e) => setOrderQuery(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        setOrderOffset(0);
                        fetchOrders(orderQuery, orderStatus, 0);
                      }
                    }}
                    placeholder={t.searchPlaceholder}
                  />
                  <select
                    className="select"
                    style={{ width: 140, height: 34 }}
                    value={orderStatus}
                    onChange={(e) => {
                      const next = e.target.value;
                      setOrderStatus(next);
                      setOrderOffset(0);
                      fetchOrders(orderQuery, next, 0);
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
                      fetchOrders(orderQuery, orderStatus, 0);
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
                          {orderQuery.trim() || orderStatus !== 'all' ? (
                            <EmptyState
                              icon={<IconSearch size={20} />}
                              title={lang === 'zh' ? '没有匹配的订单' : 'No Matching Orders'}
                              description={lang === 'zh' ? '尝试调整搜索关键词或清空状态筛选。' : 'Try adjusting your query or clearing filters.'}
                              action={{
                                label: lang === 'zh' ? '清空筛选条件' : 'Clear Filters',
                                onClick: () => {
                                  setOrderQuery('');
                                  setOrderStatus('all');
                                  setOrderOffset(0);
                                  void fetchOrders('', 'all', 0);
                                },
                              }}
                            />
                          ) : (
                            <EmptyState
                              icon={<IconReceipt size={20} />}
                              title={lang === 'zh' ? '还没有收款订单' : 'No Payment Orders Yet'}
                              description={lang === 'zh' ? '可通过 API 创建订单，或先发起一笔测试订单体验完整链路。' : 'Create orders via API or launch a test checkout order.'}
                              action={!demoMode ? { label: t.ctaTestOrder, onClick: () => { setTestCheckoutURL(''); setModal('create_test_order'); } } : undefined}
                            />
                          )}
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
              {/* Pagination Footer */}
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
                      fetchOrders(orderQuery, orderStatus, next);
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
                      fetchOrders(orderQuery, orderStatus, next);
                    }}
                  >
                    {t.nextPage}
                  </button>
                </div>
              </div>
            </div>
          )}

          {/* ORPHANS PAGE */}
          {dashboardLoaded && page === 'orphans' && (
            <div className="panel">
              <div className="panel-header">
                <div>
                  <h3 className="panel-title">{t.titleOrphans} ({orphans.length})</h3>
                  <div className="panel-subtitle">
                    {lang === 'zh' ? '系统已按同链同币与金额最接近程度智能排序候选订单' : 'Candidate orders are auto-ranked by chain, asset, and closest amount'}
                  </div>
                </div>
              </div>
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr><th>TxHash</th><th>Chain / Asset</th><th>Amount</th><th>Bind to Order</th></tr>
                  </thead>
                  <tbody>
                    {orphans.map((tx) => {
                      const txAmt = parseFloat(tx.Amount || '0') || 0;
                      const candidates = orders
                        .filter(
                          (o) =>
                            o.Status !== 'paid' &&
                            o.Status !== 'overpaid' &&
                            o.Status !== 'cancelled' &&
                            (!o.Chain || o.Chain === tx.Chain) &&
                            (!o.Asset || o.Asset === tx.Asset)
                        )
                        .map((o) => {
                          const exp = parseFloat(o.ExpectedAmount || o.FiatAmount || '0') || 0;
                          const diff = txAmt - exp;
                          return { order: o, diff, absDiff: Math.abs(diff) };
                        })
                        .sort((a, b) => a.absDiff - b.absDiff);
                      return (
                        <tr key={tx.ID}>
                          <td className="mono" style={{ fontSize: 12, maxWidth: 260, overflow: 'hidden', textOverflow: 'ellipsis' }} title={tx.TxHash}>
                            {tx.TxHash}
                          </td>
                          <td>
                            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                              <ChainDot chain={tx.Chain} /> {tx.Chain.toUpperCase()} / {tx.Asset}
                            </span>
                          </td>
                          <td className="mono" style={{ fontWeight: 600 }}>{tx.Amount}</td>
                          <td>
                            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                              {candidates.length > 0 && (
                                <select
                                  className="select"
                                  style={{ height: 32, maxWidth: 260, fontSize: 12 }}
                                  value={candidates.some((c) => c.order.ID === bindOrderIDs[tx.ID]) ? bindOrderIDs[tx.ID] : ''}
                                  onChange={(e) => setBindOrderIDs({ ...bindOrderIDs, [tx.ID]: e.target.value })}
                                >
                                  <option value="">{lang === 'zh' ? '选择智能推荐订单...' : 'Pick smart-ranked order...'}</option>
                                  {candidates.map(({ order: c, diff }, idx) => {
                                    const diffStr = `${diff >= 0 ? '+' : ''}${diff.toFixed(4)}`;
                                    return (
                                      <option key={c.ID} value={c.ID}>
                                        {idx === 0 ? (lang === 'zh' ? '★ 推荐 · ' : '★ Best · ') : ''}
                                        {c.MerchantOrderID} ({c.ExpectedAmount || c.FiatAmount} · Δ{diffStr})
                                      </option>
                                    );
                                  })}
                                </select>
                              )}
                              <input
                                className="input mono"
                                style={{ height: 32, width: 170 }}
                                placeholder="ord_..."
                                value={bindOrderIDs[tx.ID] || ''}
                                onChange={(e) => setBindOrderIDs({ ...bindOrderIDs, [tx.ID]: e.target.value })}
                              />
                              <button
                                className="btn btn-primary btn-sm"
                                disabled={pendingIds.has(`bind-${tx.ID}`)}
                                onClick={() => bindOrphan(tx.ID)}
                              >
                                {t.bind}
                              </button>
                            </div>
                          </td>
                        </tr>
                      );
                    })}
                    {orphans.length === 0 && (
                      <tr>
                        <td colSpan={4}>
                          <EmptyState
                            icon={<IconCheck size={20} />}
                            title={lang === 'zh' ? '暂无待核销的孤儿入账' : 'All Clear — No Unmatched Transfers'}
                            description={lang === 'zh' ? '所有链上入账均已精准自动匹配。若将来出现少付或超时入账，会自动留痕在此供一键补单。' : 'All on-chain transfers matched cleanly. Any underpaid or late transfers will appear here for 1-click reconciliation.'}
                          />
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {/* WEBHOOKS PAGE */}
          {dashboardLoaded && page === 'webhooks' && (
            <div className="panel">
              <div className="panel-header">
                <div>
                  <h3 className="panel-title">{t.titleWebhooks} ({webhooks.length})</h3>
                  <div className="panel-subtitle">
                    {lang === 'zh' ? '点击任意行查看完整投递错误与关联订单 · 指数退避重试' : 'Click any row to inspect full error details · Exponential backoff outbox'}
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
                        <td style={{ fontSize: 12, color: 'var(--muted)', maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{w.LastError || '-'}</td>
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
          )}

          {/* SYSTEM SETTINGS PAGE */}
          {dashboardLoaded && page === 'settings' && (
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(360px, 100%), 1fr))', gap: 18 }}>
              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">{lang === 'zh' ? '法币汇率与加点配置' : 'FX Exchange Rate Controls'}</h3>
                    <div className="panel-subtitle">
                      {lang === 'zh'
                        ? '用于 CNY / EUR 等非法币美元订单自动换算 USDT/USDC，保存后立即热生效'
                        : 'Controls live FX markup and fixed overrides for non-USD orders (hot-reloads immediately)'}
                    </div>
                  </div>
                </div>
                <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
                  <div className="field">
                    <label>
                      {lang === 'zh' ? '实时汇率加点 (bps，100 = +1.00%，支持 -5000 ~ 5000)' : 'Live FX Markup (bps, 100 = +1.00%)'}
                    </label>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
                      <input
                        className="input mono"
                        type="number"
                        value={rateMarkupBps}
                        onChange={(e) => setRateMarkupBps(e.target.value)}
                        style={{ maxWidth: 160 }}
                      />
                      <span className="badge badge-neutral mono">
                        {(() => {
                          const bps = parseInt(rateMarkupBps || '0', 10) || 0;
                          return `${bps >= 0 ? '+' : ''}${(bps / 100).toFixed(2)}%`;
                        })()}
                      </span>
                      <span className="mono" style={{ fontSize: 12, color: 'var(--muted)' }}>
                        {(() => {
                          const bps = parseInt(rateMarkupBps || '0', 10) || 0;
                          const sample = (100 * (1 + bps / 10000)).toFixed(2);
                          return lang === 'zh' ? `示例：$100 → $${sample}` : `e.g. $100 → $${sample}`;
                        })()}
                      </span>
                    </div>
                  </div>
                  <div className="field">
                    <label>
                      {lang === 'zh' ? '固定汇率覆盖（每行一个 CODE=RATE，如 CNY=7.30，留空则走实时汇率）' : 'Fixed Fiat-per-USD Overrides (one per line, e.g. CNY=7.30)'}
                    </label>
                    <textarea
                      className="input mono"
                      rows={3}
                      style={{ height: 'auto', padding: '8px 10px', fontSize: 12 }}
                      value={rateOverridesText}
                      onChange={(e) => setRateOverridesText(e.target.value)}
                      placeholder={'CNY=7.30\nEUR=0.92'}
                    />
                  </div>
                  <div>
                    <button className="btn btn-primary" disabled={demoMode} onClick={saveRateSettings}>
                      {lang === 'zh' ? '保存汇率配置' : 'Save FX Settings'}
                    </button>
                  </div>

                  <div style={{ borderTop: '1px solid var(--border)', paddingTop: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
                    <div style={{ fontSize: 12.5, fontWeight: 600 }}>
                      {lang === 'zh' ? '实时汇率试算（基于当前已保存配置）' : 'Live Rate Preview (Active Config)'}
                    </div>
                    <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                      <input
                        className="input mono"
                        style={{ width: 110 }}
                        value={previewAmount}
                        onChange={(e) => setPreviewAmount(e.target.value)}
                        placeholder="100"
                      />
                      <select className="select" style={{ width: 100 }} value={previewFiat} onChange={(e) => setPreviewFiat(e.target.value)}>
                        <option value="CNY">CNY</option>
                        <option value="EUR">EUR</option>
                        <option value="GBP">GBP</option>
                        <option value="HKD">HKD</option>
                        <option value="JPY">JPY</option>
                      </select>
                      <button className="btn btn-secondary btn-sm" onClick={runRatePreview}>
                        {lang === 'zh' ? '试算' : 'Calculate'}
                      </button>
                    </div>
                    {ratePreview && (
                      <div className="callout callout-success mono" style={{ fontSize: 12 }}>
                        <span>
                          {ratePreview.fiat_amount} {ratePreview.fiat_currency} ≈ <strong>{ratePreview.estimated_usd} USDT/USDC</strong> (1 USD ≈ {ratePreview.fiat_per_usd} {ratePreview.fiat_currency})
                        </span>
                      </div>
                    )}
                  </div>
                </div>
              </div>

              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">{lang === 'zh' ? 'Telegram 实时告警通知' : 'Telegram Instant Alerts'}</h3>
                    <div className="panel-subtitle">
                      {lang === 'zh'
                        ? '收款确认、链上重组 (Reorg) 及孤儿入账实时推送到指定群组或个人'
                        : 'Instant notifications for confirmed payments, reorgs, and orphan transfers'}
                    </div>
                  </div>
                  <span className={tgEnabled && hasTgToken ? 'badge badge-success' : 'badge badge-neutral'}>
                    {tgEnabled && hasTgToken ? t.enabled : t.disabled}
                  </span>
                </div>
                <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
                  <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13, cursor: 'pointer' }}>
                    <input type="checkbox" checked={tgEnabled} onChange={(e) => setTgEnabled(e.target.checked)} />
                    {lang === 'zh' ? '启用 Telegram 实时告警' : 'Enable Telegram Alerts'}
                  </label>
                  <div className="field">
                    <label>
                      Bot Token{' '}
                      {hasTgToken
                        ? (lang === 'zh' ? '（已 AES-256-GCM 加密存储，留空保持不变）' : '(saved encrypted; leave blank to keep)')
                        : '(from @BotFather)'}
                    </label>
                    <input
                      className="input mono"
                      type="password"
                      value={tgBotToken}
                      onChange={(e) => setTgBotToken(e.target.value)}
                      placeholder="123456:ABC-DEF..."
                    />
                  </div>
                  <div className="field">
                    <label>Chat ID</label>
                    <input
                      className="input mono"
                      value={tgChatID}
                      onChange={(e) => setTgChatID(e.target.value)}
                      placeholder="-1001234567890"
                    />
                  </div>
                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <button className="btn btn-primary" disabled={demoMode} onClick={saveTelegramSettings}>
                      {lang === 'zh' ? '保存告警配置' : 'Save Alert Settings'}
                    </button>
                    <button className="btn btn-secondary" disabled={demoMode || tgTesting} onClick={sendTestTelegram}>
                      {tgTesting ? (lang === 'zh' ? '发送中...' : 'Sending...') : (lang === 'zh' ? '发送测试消息' : 'Send Test Alert')}
                    </button>
                  </div>
                </div>
              </div>

              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">
                      {lang === 'zh' ? '扫块频率与空闲降频' : 'Scanner Polling & Idle Backoff'}
                    </h3>
                    <div className="panel-subtitle">
                      {lang === 'zh'
                        ? '调整有订单时的活跃扫块间隔与无待收款订单时的空闲降频间隔，保存后立即热生效'
                        : 'Configure active scan cadence and idle backoff interval when no orders are pending (hot-reloads immediately)'}
                    </div>
                  </div>
                  <span className="badge badge-neutral mono">
                    {scannerIntervalSec || '4'}s / {Math.max(parseInt(scannerIdleIntervalSec || '15', 10) || 15, parseInt(scannerIntervalSec || '4', 10) || 4)}s
                  </span>
                </div>
                <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
                  <div className="field">
                    <label>
                      {lang === 'zh'
                        ? '活跃扫块间隔（秒，1 ~ 60，存在待收款订单或追块时生效）'
                        : 'Active Scan Interval (seconds, 1..60, when orders are pending or catching up)'}
                    </label>
                    <input
                      className="input mono"
                      type="number"
                      min={1}
                      max={60}
                      value={scannerIntervalSec}
                      onChange={(e) => setScannerIntervalSec(e.target.value)}
                      style={{ maxWidth: 160 }}
                    />
                  </div>
                  <div className="field">
                    <label>
                      {lang === 'zh'
                        ? '空闲降频间隔（秒，1 ~ 300，无活跃订单且已追平最新块时生效；新订单激活时 0ms 唤醒）'
                        : 'Idle Polling Interval (seconds, 1..300, when idle & caught up; wakes in 0ms on new order)'}
                    </label>
                    <input
                      className="input mono"
                      type="number"
                      min={1}
                      max={300}
                      value={scannerIdleIntervalSec}
                      onChange={(e) => setScannerIdleIntervalSec(e.target.value)}
                      style={{ maxWidth: 160 }}
                    />
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.5 }}>
                    {lang === 'zh'
                      ? '提示：默认活跃 4 秒 / 空闲 15 秒可节省 70%+ 免费 RPC 额度；若空闲间隔小于活跃间隔，保存时将自动钳制为活跃间隔。'
                      : 'Tip: Default 4s active / 15s idle reduces free RPC usage by 70%+. If idle interval is below active interval, it will be clamped to the active interval.'}
                  </div>
                  <div>
                    <button className="btn btn-primary" disabled={demoMode} onClick={saveScannerSettings}>
                      {lang === 'zh' ? '保存扫块配置' : 'Save Scanner Settings'}
                    </button>
                  </div>
                </div>
              </div>
            </div>
          )}

          {/* SECURITY & 2FA PAGE */}
          {dashboardLoaded && page === 'security' && (
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(340px, 100%), 1fr))', gap: 18 }}>
              {/* Change Password */}
              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">{t.secChangePassTitle}</h3>
                    <div className="panel-subtitle">{t.secChangePassSub}</div>
                  </div>
                </div>
                <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
                  <div className="field">
                    <label>{t.curPassword}</label>
                    <input className="input" type="password" value={curPass} onChange={(e) => setCurPass(e.target.value)} />
                  </div>
                  <div className="field">
                    <label>{t.newPassword}</label>
                    <input className="input" type="password" value={newPass} onChange={(e) => setNewPass(e.target.value)} />
                  </div>
                  <div>
                    <button className="btn btn-primary" disabled={demoMode} onClick={changePassword}>{t.updatePassBtn}</button>
                  </div>
                </div>
              </div>

              {/* TOTP 2FA */}
              <div className="panel">
                <div className="panel-header">
                  <div>
                    <h3 className="panel-title">{t.secTotpTitle}</h3>
                    <div className="panel-subtitle">{t.secTotpSub}</div>
                  </div>
                  <span className={totpEnabled ? 'badge badge-success' : 'badge badge-neutral'}>
                    {totpEnabled ? t.totpEnabledBadge : t.totpDisabledBadge}
                  </span>
                </div>
                <div style={{ padding: 18, display: 'flex', flexDirection: 'column', gap: 14 }}>
                  {!totpEnabled && !totpSetup && (
                    <div>
                      <button className="btn btn-primary" disabled={demoMode} onClick={startTOTPSetup}>{t.setupTotpBtn}</button>
                    </div>
                  )}

                  {!totpEnabled && totpSetup && (
                    <>
                      <div style={{ display: 'flex', justifyContent: 'center', padding: 14, background: '#fff', borderRadius: 10, width: 'fit-content' }}>
                        <QRCodeSVG value={totpSetup.otpauth_uri} size={160} />
                      </div>
                      <div className="copy-field">
                        <div style={{ minWidth: 0 }}>
                          <div className="copy-field-label">Manual Secret</div>
                          <div className="copy-field-val mono" style={{ fontSize: 12 }}>{totpSetup.secret}</div>
                        </div>
                        <button className="btn btn-secondary btn-sm" onClick={() => copyVal('totp', totpSetup.secret)}>
                          {copiedKey === 'totp' ? <IconCheck size={13} /> : <IconCopy size={13} />}
                        </button>
                      </div>
                      <div className="field">
                        <label>{t.totpCode}</label>
                        <input
                          className="input mono"
                          value={totpVerifyCode}
                          onChange={(e) => setTotpVerifyCode(e.target.value)}
                          placeholder="123456"
                        />
                      </div>
                      <div>
                        <button className="btn btn-primary" disabled={demoMode} onClick={enableTOTP}>{t.verifyEnableTotp}</button>
                      </div>
                    </>
                  )}

                  {totpEnabled && (
                    <>
                      <div className="field">
                        <label>{t.curPassword}</label>
                        <input
                          className="input"
                          type="password"
                          value={disableTotpPass}
                          onChange={(e) => setDisableTotpPass(e.target.value)}
                          placeholder={t.passLoginPlaceholder}
                        />
                      </div>
                      <div>
                        <button className="btn btn-danger" disabled={demoMode} onClick={disableTOTP}>{t.disableTotpBtn}</button>
                      </div>
                    </>
                  )}
                </div>
              </div>
            </div>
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
