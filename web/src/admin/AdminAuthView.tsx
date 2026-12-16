import React from 'react';
import { IconAlert, IconLogo, IconMoon, IconShield, IconSun } from '../icons';
import type { AdminStrings } from './i18n';
import type { Lang } from './types';

type AdminAuthViewProps = {
  needSetup: boolean;
  demoMode: boolean;
  lang: Lang;
  theme: 'light' | 'dark';
  t: AdminStrings;
  username: string;
  setUsername: (v: string) => void;
  password: string;
  setPassword: (v: string) => void;
  totpRequired: boolean;
  totpCode: string;
  setTotpCode: (v: string) => void;
  authErr: string;
  onToggleLang: () => void;
  onToggleTheme: () => void;
  onSubmit: (endpoint: '/admin/api/login' | '/admin/api/setup') => void;
  onDemoLogin: () => void;
};

export function AdminAuthView({
  needSetup,
  demoMode,
  lang,
  theme,
  t,
  username,
  setUsername,
  password,
  setPassword,
  totpRequired,
  totpCode,
  setTotpCode,
  authErr,
  onToggleLang,
  onToggleTheme,
  onSubmit,
  onDemoLogin,
}: AdminAuthViewProps) {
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
            <button className="btn btn-ghost btn-sm" onClick={onToggleLang}>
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
              onKeyDown={(e) => e.key === 'Enter' && onSubmit(needSetup ? '/admin/api/setup' : '/admin/api/login')}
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
                onKeyDown={(e) => e.key === 'Enter' && onSubmit('/admin/api/login')}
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
            onClick={() => onSubmit(needSetup ? '/admin/api/setup' : '/admin/api/login')}
          >
            {needSetup ? t.setupBtn : t.loginBtn}
          </button>

          {demoMode && (
            <button
              className="btn btn-ghost btn-lg"
              style={{ width: '100%', borderColor: 'var(--primary)', color: 'var(--primary)' }}
              onClick={onDemoLogin}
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
