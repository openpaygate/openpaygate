import React from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { IconCheck, IconCopy } from '../../icons';
import type { AdminStrings } from '../i18n';

type SecurityTabProps = {
  t: AdminStrings;
  demoMode: boolean;
  curPass: string;
  setCurPass: (v: string) => void;
  newPass: string;
  setNewPass: (v: string) => void;
  changePassword: () => void;
  totpEnabled: boolean;
  totpSetup: { secret: string; otpauth_uri: string } | null;
  totpVerifyCode: string;
  setTotpVerifyCode: (v: string) => void;
  disableTotpPass: string;
  setDisableTotpPass: (v: string) => void;
  copiedKey: string;
  copyVal: (key: string, val: string) => void;
  startTOTPSetup: () => void;
  enableTOTP: () => void;
  disableTOTP: () => void;
};

export function SecurityTab({
  t,
  demoMode,
  curPass,
  setCurPass,
  newPass,
  setNewPass,
  changePassword,
  totpEnabled,
  totpSetup,
  totpVerifyCode,
  setTotpVerifyCode,
  disableTotpPass,
  setDisableTotpPass,
  copiedKey,
  copyVal,
  startTOTPSetup,
  enableTOTP,
  disableTOTP,
}: SecurityTabProps) {
  return (
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(340px, 100%), 1fr))', gap: 18 }}>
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
                <input className="input mono" value={totpVerifyCode} onChange={(e) => setTotpVerifyCode(e.target.value)} placeholder="123456" />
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
  );
}
