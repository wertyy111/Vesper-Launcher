import type { CSSProperties } from 'react';
import type { HostSnapshot } from '../../types';

export function LoadingScreen({
  hostSnapshot,
  runtimeError,
  onRetry,
  splashMode = false,
  onCloseSplash
}: {
  hostSnapshot: HostSnapshot | null;
  runtimeError: string | null;
  onRetry: () => void;
  splashMode?: boolean;
  onCloseSplash?: () => void;
}) {
  const update = hostSnapshot?.update;
  const isIndeterminate = update?.isIndeterminate ?? true;
  const progressPercent = Math.max(0, Math.min(100, update?.progressPercent ?? 0));
  const errorText = runtimeError || hostSnapshot?.errorMessage;

  if (splashMode) {
    const hasExplicitPercent = !isIndeterminate && progressPercent > 0 && progressPercent < 100;
    const detailText = errorText
      ? errorText
      : hasExplicitPercent
        ? `${Math.round(progressPercent)}%`
        : (update?.detailMessage || 'Подключаемся к серверу обновлений...');

    return (
      <main
        className="vesper-splash-window"
        style={{ '--wails-draggable': 'drag' } as CSSProperties}
      >
        <button
          className="vesper-splash-close"
          type="button"
          aria-label="Закрыть"
          title="Закрыть"
          onClick={onCloseSplash}
        >
          ✕
        </button>

        <div className="vesper-splash-header">
          <h1 className="vesper-splash-title">Vesper Launcher</h1>
          <p className="vesper-splash-subtitle">Проверка обновлений и загрузка интерфейса</p>
        </div>

        <div className="vesper-splash-status">
          {update?.message || 'Проверяем обновления...'}
        </div>

        <div className="vesper-splash-detail">
          {detailText}
        </div>

        <div className="vesper-splash-track">
          <div
            className={`vesper-splash-fill ${isIndeterminate ? 'is-indeterminate' : ''}`}
            style={isIndeterminate ? undefined : { width: `${progressPercent}%` }}
          />
        </div>

        {errorText ? (
          <div className="vesper-splash-actions">
            <button
              type="button"
              className="vesper-splash-retry"
              onClick={onRetry}
            >
              Повторить
            </button>
          </div>
        ) : null}
      </main>
    );
  }

  return (
    <div className="loading-screen" style={{
      position: 'fixed', inset: 0,
      display: 'flex', flexDirection: 'column',
      alignItems: 'center', justifyContent: 'center',
      color: '#fff', zIndex: 9999,
      padding: '40px'
    }}>
      <div className="glass-panel" style={{ padding: '32px 36px', borderRadius: '20px', minWidth: '360px', textAlign: 'center', background: 'rgba(26, 26, 26, 0.78)' }}>
        <h1 style={{ marginBottom: '8px', fontSize: '22px', fontWeight: 600 }}>Vesper Launcher</h1>
        <p style={{ marginBottom: '20px', color: 'rgba(255, 255, 255, 0.65)', fontSize: '13px' }}>
          {update?.message || 'Запуск интерфейса...'}
        </p>

        <div className="classic-progress" style={{ width: '100%', height: '6px', background: 'rgba(255,255,255,0.15)', borderRadius: '999px', overflow: 'hidden', position: 'relative' }}>
          <div className="classic-progress-fill indeterminate" style={{ height: '100%', background: '#0a84ff', transition: 'width 0.2s ease', position: 'absolute' }} />
        </div>

        {errorText ? (
          <div style={{ marginTop: '18px', padding: '12px', background: 'rgba(220, 38, 38, 0.2)', color: '#f87171', borderRadius: '8px', fontSize: '13px' }}>
            <div>{errorText}</div>
            <button
              type="button"
              onClick={onRetry}
              style={{
                marginTop: '10px',
                padding: '8px 16px',
                border: '1px solid rgba(255,255,255,0.18)',
                borderRadius: '8px',
                background: '#0a84ff',
                color: '#fff',
                cursor: 'pointer'
              }}
            >
              Повторить
            </button>
          </div>
        ) : null}
      </div>
    </div>
  );
}
