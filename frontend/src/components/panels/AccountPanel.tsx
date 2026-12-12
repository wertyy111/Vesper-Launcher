import { photinoBridge } from '../../bridge';
import type { PanelRenderProps } from '../../types';
import { AvatarImage } from '../common/AvatarImage';
import { PanelHeader } from '../common/PanelHeader';
import { StatusGlyph } from '../common/StatusGlyph';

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
  const feedbackText = statusError || statusMessage;
  const feedbackKind: 'error' | 'cloud' | 'info' = statusError ? 'error' : 'info';
  const isAvatarFeedback = Boolean(
    feedbackText &&
    (account.mode === 'summary' || /аватар|облак/i.test(feedbackText))
  );
  const isFormFeedback = Boolean(feedbackText && !isAvatarFeedback && !msaCode);

  return (
    <>
      <PanelHeader title={accountText.title} subtitle={account.accountStateText} />

      <div className="avatar-summary account-avatar-summary vesper-badge-anchor">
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
        {isAvatarFeedback ? (
          <StatusGlyph
            kind={feedbackKind}
            tooltip={feedbackText}
            role={statusError ? 'alert' : 'status'}
          />
        ) : null}
      </div>

      {msaCode ? (
        <div
          style={{
            marginBottom: '10px',
            padding: '8px 12px',
            borderRadius: '12px',
            background: 'var(--c2-accent-soft)',
            border: '1px solid var(--c2-border-strong)',
            color: 'var(--c2-fg)',
            fontSize: '12px',
            display: 'flex',
            alignItems: 'center',
            gap: '8px',
            flexWrap: 'wrap',
          }}
        >
          <span title={statusMessage}>🔑</span>
          <strong style={{ letterSpacing: '1.5px', fontSize: '14px', color: 'var(--c2-fg)' }}>{msaCode}</strong>
          {msaUri ? (
            <button
              type="button"
              className="chip-button"
              onClick={() => photinoBridge.sendCommand('shell.openexternalurl', { url: msaUri })}
            >
              Открыть
            </button>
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
          <div className={`account-segmented-toggle ${accountForm.mode === 'login' ? 'is-left-active' : 'is-right-active'}`} role="group">
            <button
              className={accountForm.mode === 'login' ? 'active' : ''}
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
              className={accountForm.mode === 'register' ? 'active' : ''}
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
              <div className="vesper-badge-anchor" style={{ display: 'grid' }}>
                <button
                  className="primary-button"
                  disabled={isSubmitting}
                  onClick={submitAccount}
                  type="button"
                >
                  {isSubmitting ? 'Подождите...' : label}
                </button>
                {isFormFeedback ? (
                  <StatusGlyph
                    kind={feedbackKind}
                    tooltip={feedbackText}
                    role={statusError ? 'alert' : 'status'}
                  />
                ) : null}
              </div>
            );
          })()}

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
