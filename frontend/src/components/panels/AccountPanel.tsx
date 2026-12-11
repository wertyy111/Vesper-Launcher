import { photinoBridge } from '../../bridge';
import type { PanelRenderProps } from '../../types';
import { AvatarImage } from '../common/AvatarImage';
import { PanelHeader } from '../common/PanelHeader';

const accountText = {
  title: 'Аккаунт Vesper',
  noAccount: 'Без аккаунта',
  cloudActive: 'Облачная сессия активна.',
  sessionInactive: 'Сессия не активна.',
  changeAvatar: 'Сменить аватар',
  editProfile: 'Сменить аккаунт',
  logout: 'Выйти',
  login: 'Вход',
  register: 'Регистрация',
  nickname: 'Ник',
  enterNickname: 'Введите ник (3–16 символов)',
  password: 'Пароль',
  enterPassword: 'Введите пароль',
  createAccount: 'Создать аккаунт',
  signIn: 'Войти',
  offlinePlay: 'Играть офлайн',
  microsoftSignIn: 'Войти через Microsoft',
};

export function AccountPanel({ launcher, accountForm, setAccountForm, setAccountDirty, submitAccount }: PanelRenderProps) {
  const account = launcher.account;
  const recentUsernames = (account.recentUsernames ?? []) as string[];
  const nickname = String(account.currentNickname || '').trim();
  const statusError = String(account.statusError || '').trim();
  const statusMessage = String(account.statusMessage || '').trim();
  const isSubmitting = Boolean(account.isSubmitting);
  const msaCode = String(account.microsoftDeviceCode || '').trim();
  const msaUri = String(account.microsoftVerificationUri || '').trim();

  const submitOffline = () => {
    const targetNick = String(accountForm.username || '').trim();
    setAccountDirty(false);
    photinoBridge.sendCommand('account.submit', {
      mode: 'offline',
      username: targetNick,
      password: '',
    });
    setAccountForm((prev: any) => ({ ...prev, password: '' }));
  };

  return (
    <>
      <PanelHeader title={accountText.title} subtitle={account.accountStateText} />

      <div className="avatar-summary account-avatar-summary">
        <AvatarImage
          className="avatar-preview"
          url={account.avatarUrl}
          placeholder={account.avatarPlaceholder}
          alt={nickname || 'avatar'}
        />
        <div>
          <h3>{nickname || accountText.noAccount}</h3>
          <p>{account.hasAuthenticatedSession ? String(account.accountStateText || accountText.cloudActive) : accountText.sessionInactive}</p>
        </div>
      </div>

      {statusError ? (
        <div
          role="alert"
          style={{
            marginBottom: '12px',
            padding: '10px 14px',
            borderRadius: '14px',
            background: 'rgba(229, 57, 53, 0.18)',
            border: '1px solid rgba(255, 110, 110, 0.4)',
            color: '#ffd6d6',
            fontSize: '12px',
            lineHeight: 1.4,
          }}
        >
          {statusError}
        </div>
      ) : null}

      {!statusError && statusMessage ? (
        <div
          style={{
            marginBottom: '12px',
            padding: '10px 14px',
            borderRadius: '14px',
            background: 'rgba(120, 195, 255, 0.14)',
            border: '1px solid rgba(155, 215, 255, 0.3)',
            color: '#e2f2ff',
            fontSize: '12px',
            lineHeight: 1.4,
          }}
        >
          <div>{statusMessage}</div>
          {msaCode ? (
            <div style={{ marginTop: '6px', display: 'flex', alignItems: 'center', gap: '8px', flexWrap: 'wrap' }}>
              <strong style={{ letterSpacing: '1.5px', fontSize: '14px', color: '#fff' }}>{msaCode}</strong>
              {msaUri ? (
                <button
                  type="button"
                  className="chip-button"
                  onClick={() => photinoBridge.sendCommand('shell.openexternalurl', { url: msaUri })}
                >
                  Открыть ссылку
                </button>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}

      {account.mode === 'summary' ? (
        <div className="stack-layout account-panel-v2">
          {account.canChangeAvatar ? (
            <button className="primary-button" onClick={() => photinoBridge.sendCommand('account.pickAvatar')} type="button">
              {accountText.changeAvatar}
            </button>
          ) : null}
          <button className="danger-button" onClick={() => photinoBridge.sendCommand('account.logout')} type="button">
            {accountText.logout}
          </button>
          {recentUsernames.length > 0 ? (
            <div className="chip-group">
              {recentUsernames.map((username) => (
                <button
                  key={username}
                  className="chip-button"
                  onClick={() => photinoBridge.sendCommand('account.selectRecentUsername', { username })}
                  type="button"
                >
                  {username}
                </button>
              ))}
            </div>
          ) : null}
        </div>
      ) : (
        <div className="stack-layout account-panel-v2">
          <div className={`account-segmented-toggle left-liquid-glass-button settings-liquid-glass-button ${accountForm.mode === 'login' ? 'is-left-active' : 'is-right-active'}`} role="group">
            <span className="settings-liquid-glass-layer liquid-glass-layer" aria-hidden="true" />
            <button
              className={accountForm.mode === 'login' ? 'active left-liquid-glass-content' : 'left-liquid-glass-content'}
              onClick={() => {
                setAccountDirty(false);
                setAccountForm((previous: any) => ({ ...previous, mode: 'login', password: '' }));
                photinoBridge.sendCommand('account.setMode', { mode: 'login' });
              }}
              type="button"
            >
              {accountText.login}
            </button>
            <button
              className={accountForm.mode === 'register' ? 'active left-liquid-glass-content' : 'left-liquid-glass-content'}
              onClick={() => {
                setAccountDirty(false);
                setAccountForm((previous: any) => ({ ...previous, mode: 'register', password: '' }));
                photinoBridge.sendCommand('account.setMode', { mode: 'register' });
              }}
              type="button"
            >
              {accountText.register}
            </button>
          </div>

          <label className="field-label">
            {accountText.nickname}
            <input
              className="launcher-input"
              name="vesper-nickname"
              autoComplete="off"
              autoCorrect="off"
              autoCapitalize="off"
              spellCheck="false"
              value={accountForm.username}
              onChange={(event) => {
                setAccountDirty(true);
                setAccountForm((previous: any) => ({ ...previous, username: event.target.value }));
              }}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  submitAccount();
                }
              }}
              placeholder={accountText.enterNickname}
            />
          </label>

          <label className="field-label">
            {accountText.password}
            <input
              className="launcher-input"
              name="vesper-password"
              type="password"
              autoComplete="new-password"
              value={accountForm.password}
              onChange={(event) => {
                setAccountDirty(true);
                setAccountForm((previous: any) => ({ ...previous, password: event.target.value }));
              }}
              onKeyDown={(event) => {
                if (event.key === 'Enter') {
                  submitAccount();
                }
              }}
              placeholder={accountText.enterPassword}
            />
          </label>

          {(() => {
            const label = accountForm.mode === 'register' ? accountText.createAccount : accountText.signIn;
            return (
              <button
                className="primary-button"
                disabled={isSubmitting}
                onClick={submitAccount}
                type="button"
              >
                {isSubmitting ? 'Подождите...' : label}
              </button>
            );
          })()}

          <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
            <button
              className="subtle-button"
              style={{ flex: 1 }}
              disabled={isSubmitting}
              onClick={submitOffline}
              type="button"
            >
              {accountText.offlinePlay}
            </button>
            <button
              className="subtle-button"
              style={{ flex: 1 }}
              disabled={isSubmitting}
              onClick={() => photinoBridge.sendCommand('account.microsoft')}
              type="button"
            >
              {accountText.microsoftSignIn}
            </button>
          </div>

          {recentUsernames.length > 0 ? (
            <div className="chip-group">
              {recentUsernames.map((username) => (
                <button
                  key={username}
                  className="chip-button"
                  onClick={() => {
                    setAccountDirty(true);
                    setAccountForm((previous: any) => ({ ...previous, username }));
                  }}
                  type="button"
                >
                  {username}
                </button>
              ))}
            </div>
          ) : null}
        </div>
      )}
    </>
  );
}
