import { photinoBridge } from '../../bridge';
import type { LauncherSnapshot } from '../../types';
import { PanelHeader } from '../common/PanelHeader';

export function NewsPanel({ launcher }: { launcher: LauncherSnapshot }) {
  const languageCode = String(launcher.settings?.minecraftLanguageCode || navigator.language || 'ru').toLowerCase();
  const isRussian = languageCode.startsWith('ru') || languageCode === 'auto';
  const news = (launcher.news ?? []) as Array<Record<string, any>>;

  return (
    <>
      <PanelHeader
        title={isRussian ? 'Новости' : 'News'}
        subtitle={isRussian ? 'Свежие анонсы и обновления Vesper.' : 'Latest Vesper announcements and updates.'}
      />

      <section className="wpf-section-shell settings-shell news-settings-shell">
        <div className="settings-pages-stack news-pages-stack">
          <div className="wpf-settings-page settings-tab-page active news-settings-page">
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
