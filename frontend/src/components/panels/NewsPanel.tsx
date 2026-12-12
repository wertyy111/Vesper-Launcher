import { photinoBridge } from '../../bridge';
import type { LauncherSnapshot } from '../../types';
import { PanelHeader } from '../common/PanelHeader';

export function NewsPanel({ launcher }: { launcher: LauncherSnapshot }) {
  const languageCode = String(launcher.settings?.minecraftLanguageCode || navigator.language || 'ru').toLowerCase();
  const isRussian = languageCode.startsWith('ru') || languageCode === 'auto';
  const news = (launcher.news ?? []) as Array<Record<string, any>>;
  const updates = (launcher.updates ?? {}) as Record<string, any>;
  const currentVersion = String(updates.currentVersion || updates.version || '').trim();
  const latestVersion = String(updates.version || currentVersion).trim();
  const isAvailable = Boolean(updates.isAvailable);
  const isInstalling = Boolean(updates.isInstalling);
  const progressPercent = Math.min(Math.max(Number(updates.progressPercent ?? 0), 0), 100);

  return (
    <>
      <PanelHeader
        title={isRussian ? 'Новости' : 'News'}
        subtitle={
          currentVersion
            ? (isRussian ? `Версия лаунчера: v${currentVersion}` : `Launcher version: v${currentVersion}`)
            : (isRussian ? 'Свежие анонсы и обновления Vesper.' : 'Latest Vesper announcements and updates.')
        }
      />

      <section className="wpf-section-shell settings-shell news-settings-shell">
        <div className="settings-pages-stack news-pages-stack">
          <div className="wpf-settings-page settings-tab-page active news-settings-page">
            <article className="news-card" style={{ marginBottom: '12px' }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '12px', flexWrap: 'wrap' }}>
                <div>
                  <span className="news-card-badge">
                    {currentVersion ? `v${currentVersion}` : 'Vesper'}
                  </span>
                  <h3 className="news-card-title" style={{ marginTop: '6px' }}>
                    {isAvailable
                      ? (isRussian ? `Доступно обновление v${latestVersion}` : `Update v${latestVersion} available`)
                      : (isRussian ? 'Установлена последняя версия' : 'You are on the latest version')}
                  </h3>
                  <p className="news-card-text" style={{ marginTop: '4px' }}>
                    {isAvailable
                      ? String(updates.releaseNotes || updates.title || (isRussian ? 'Нажмите кнопку ниже, чтобы скачать и перезапустить лаунчер.' : 'Click below to download and restart.'))
                      : (isRussian ? `Текущая сборка v${currentVersion || '—'} актуальна.` : `Current build v${currentVersion || '—'} is up to date.`)}
                  </p>
                </div>

                <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
                  {isAvailable ? (
                    <button
                      type="button"
                      className="primary-button compact"
                      disabled={isInstalling}
                      onClick={() => photinoBridge.sendCommand('updates.install')}
                    >
                      {isInstalling
                        ? (isRussian ? `Обновляем (${progressPercent}%)...` : `Updating (${progressPercent}%)...`)
                        : (isRussian ? 'Обновить сейчас' : 'Update now')}
                    </button>
                  ) : (
                    <button
                      type="button"
                      className="subtle-button compact"
                      onClick={() => photinoBridge.sendCommand('updates.check')}
                    >
                      {isRussian ? 'Проверить' : 'Check'}
                    </button>
                  )}
                </div>
              </div>

              {isInstalling ? (
                <div className="updates-install-progress" style={{ marginTop: '10px' }} aria-label={`${progressPercent}%`}>
                  <div style={{ width: `${progressPercent}%` }} />
                  <span>{progressPercent}%</span>
                </div>
              ) : null}

              {updates.errorMessage ? (
                <p className="updates-error" style={{ marginTop: '8px' }}>{String(updates.errorMessage)}</p>
              ) : null}
            </article>

            <article className="news-card" style={{ marginBottom: '12px' }}>
              <span className="news-card-badge">{isRussian ? 'Важно' : 'Notice'}</span>
              <h3 className="news-card-title" style={{ marginTop: '6px' }}>
                {isRussian ? 'Логирование для поиска и фикса ошибок' : 'Error logging & diagnostics'}
              </h3>
              <p className="news-card-text" style={{ marginTop: '4px' }}>
                {isRussian
                  ? 'Для быстрого поиска и исправления багов лаунчер отправляет технические отчёты об ошибках (версия лаунчера и Minecraft, ОС, раздел и действие, на котором произошёл сбой). Пароли, токены и личные файлы не передаются.'
                  : 'To help find and fix bugs quickly, the launcher sends technical error reports (launcher/Minecraft version, OS, section, and action where the issue occurred). Passwords, tokens, and personal files are never transmitted.'}
              </p>
            </article>

            {news.length === 0 ? (
              <div className="news-empty-state">
                <p>{isRussian ? 'Новостей пока нет.' : 'No news available yet.'}</p>
              </div>
            ) : (
              news.map((item, idx) => (
                <article key={String(item.id || idx)} className="news-card">
                  {item.badge ? <span className="news-card-badge">{String(item.badge)}</span> : null}
                  <h3 className="news-card-title">{String(item.title || '')}</h3>
                  {item.publishedAt ? <p className="news-card-date">{String(item.publishedAt)}</p> : null}
                  <p className="news-card-text">{String(item.summary || '')}</p>
                  {item.contentUrl ? (
                    <div className="news-social-buttons">
                      <button
                        type="button"
                        className="news-social-btn"
                        onClick={() => photinoBridge.sendCommand('shell.openexternalurl', { url: String(item.contentUrl) })}
                      >
                        {isRussian ? 'Открыть подробнее' : 'Open details'}
                      </button>
                    </div>
                  ) : null}
                </article>
              ))
            )}
          </div>
        </div>
      </section>
    </>
  );
}
