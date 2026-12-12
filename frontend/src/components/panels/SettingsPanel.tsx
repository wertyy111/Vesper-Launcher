import { useEffect, useState, type CSSProperties } from 'react';
import { photinoBridge } from '../../bridge';
import type { PanelRenderProps } from '../../types';
import { deriveHarmoniousGlassColor } from '../../theme';
import { PanelHeader } from '../common/PanelHeader';
import { ToggleCard } from '../common/ToggleCard';
import { InlineSelectField } from '../common/SelectFields';

export const SETTINGS_TAB_ITEMS = [
  { id: 'launcher', label: 'Лаунчер', subtitle: 'Основные пути и поведение' },
  { id: 'java', label: 'Java', subtitle: 'Версия и путь к Java' },
  { id: 'vesper', label: 'Vesper', subtitle: 'Поведение окна и звуки' },
  { id: 'launch', label: 'Запуск', subtitle: 'Память и типы сборок' },
  { id: 'language', label: 'Язык', subtitle: 'Язык клиента Minecraft' },
  { id: 'colors', label: 'Цвета', subtitle: 'Два базовых цвета интерфейса' }
];

function SettingsYesNoToggle({ label, hint, checked, field }: { label: string; hint: string; checked: boolean; field: string }) {
  return (
    <div className="settings-toggle-row">
      <div>
        <strong>{label}</strong>
        <p>{hint}</p>
      </div>
      <div className={`settings-segmented-toggle ${checked ? 'is-left-active' : 'is-right-active'}`} role="group" aria-label={label}>
        <button className={checked ? 'active' : ''} onClick={() => photinoBridge.sendCommand('settings.setToggle', { field, value: true })} type="button">Да</button>
        <button className={!checked ? 'active' : ''} onClick={() => photinoBridge.sendCommand('settings.setToggle', { field, value: false })} type="button">Нет</button>
      </div>
    </div>
  );
}

export function SettingsPanel({
  launcher,
  javaPathDraft,
  setJavaPathDraft,
  setJavaPathDirty,
  jvmArgsDraft,
  setJvmArgsDraft,
  setJvmArgsDirty,
  uiTheme,
  setUiTheme,
  resetUiTheme,
  activeSettingsTab,
  setActiveSettingsTab
}: PanelRenderProps) {
  const settings = launcher.settings;
  const activeTab = activeSettingsTab || 'launcher';
  const currentTabMeta = SETTINGS_TAB_ITEMS.find((t) => t.id === activeTab) ?? SETTINGS_TAB_ITEMS[0];

  const [memoryDraftMb, setMemoryDraftMb] = useState<number | null>(null);
  const minimumMemoryMb = Number(settings.minimumMemoryMb ?? 2048);
  const maximumMemoryMb = Number(settings.maximumMemoryMb ?? 12288);
  const storedMemoryMb = Number(settings.memoryMb ?? 4096);
  const displayedMemoryMb = Number(settings.displayedMemoryMb ?? storedMemoryMb);
  const isAutoMemoryEnabled = Boolean(settings.autoOptimizeMemory);
  const clampMemoryMb = (value: number) => Math.min(Math.max(value, minimumMemoryMb), maximumMemoryMb);
  const memorySliderValue = clampMemoryMb(isAutoMemoryEnabled ? displayedMemoryMb : memoryDraftMb ?? storedMemoryMb);
  const memoryLabelMb = isAutoMemoryEnabled ? displayedMemoryMb : memorySliderValue;
  const memoryRange = Math.max(maximumMemoryMb - minimumMemoryMb, 1);
  const memoryRangeProgress = ((memorySliderValue - minimumMemoryMb) / memoryRange) * 100;
  const memoryRangeStyle = { '--range-progress': `${memoryRangeProgress}%` } as CSSProperties;
  const opacityRangeProgress = ((uiTheme.glassOpacity - 0.15) / (0.85 - 0.15)) * 100;
  const opacityRangeStyle = { '--range-progress': `${opacityRangeProgress}%` } as CSSProperties;

  const pageClass = (tabId: string) => `wpf-settings-page settings-tab-page ${activeTab === tabId ? 'active' : ''}`;
  const isPageHidden = (tabId: string) => activeTab !== tabId;

  const commitMemoryMb = (value: number) => {
    if (isAutoMemoryEnabled) return;

    const normalizedValue = clampMemoryMb(value);
    setMemoryDraftMb(normalizedValue);
    photinoBridge.sendCommand('settings.setMemory', { value: normalizedValue });
  };

  useEffect(() => {
    if (isAutoMemoryEnabled) {
      setMemoryDraftMb(null);
      return;
    }

    if (memoryDraftMb !== null && memoryDraftMb === storedMemoryMb) {
      setMemoryDraftMb(null);
    }
  }, [isAutoMemoryEnabled, memoryDraftMb, storedMemoryMb]);

  return (
    <>
      <PanelHeader title={currentTabMeta.label} subtitle={currentTabMeta.subtitle} />

      <section className="wpf-section-shell settings-shell">
        <div className="settings-pages-stack">
          <div className={pageClass('launcher')} aria-hidden={isPageHidden('launcher')}>
            <InlineSelectField label="Форма входа" value={settings.loginFormPlacementId ?? 'center'} options={(settings.loginPlacementOptions ?? []) as Array<Record<string, any>>} onChange={(value) => photinoBridge.sendCommand('settings.setOption', { field: 'loginFormPlacementId', value })} />
            <div className="wpf-form-row">
              <span className="wpf-row-label">Java / JRE</span>
              <select className="launcher-select" value={settings.javaRuntimeMode ?? 'system'} onChange={(event) => photinoBridge.sendCommand('settings.setOption', { field: 'javaRuntimeMode', value: event.target.value })}>
                {((settings.javaRuntimeOptions ?? []) as Array<Record<string, any>>).map((option) => <option key={String(option.id)} value={String(option.id)}>{option.label}</option>)}
              </select>
              <button
                className="subtle-button"
                onClick={() => {
                  setActiveSettingsTab('java');
                  photinoBridge.sendCommand('settings.selectTab', { tabId: 'java' });
                }}
                type="button"
              >
                Настроить
              </button>
            </div>
            <div className="wpf-form-row">
              <span className="wpf-row-label">Папка игры</span>
              <input className="launcher-input" readOnly value={settings.displayedGameDirectory ?? ''} />
              <button className="subtle-button" onClick={() => photinoBridge.sendCommand('settings.openGameDirectory')} type="button">
                Открыть
              </button>
            </div>
            <InlineSelectField label="Папки" value={settings.launcherDirectoryViewId ?? 'current'} options={(settings.directoryViewOptions ?? []) as Array<Record<string, any>>} onChange={(value) => photinoBridge.sendCommand('settings.setOption', { field: 'launcherDirectoryViewId', value })} />
          </div>

          <div className={pageClass('java')} aria-hidden={isPageHidden('java')}>
            <div className="settings-toggle-row">
              <div>
                <strong>Режим Java</strong>
                <p>{settings.javaModeHint}</p>
              </div>
              <div className={`settings-segmented-toggle java-toggle ${settings.javaRuntimeMode === 'auto' ? 'is-left-active' : (settings.javaRuntimeMode === 'system' ? 'is-middle-active' : 'is-right-active')}`} role="group" aria-label="Режим Java">
                <button className={settings.javaRuntimeMode === 'auto' ? 'active' : ''} onClick={() => photinoBridge.sendCommand('settings.setOption', { field: 'javaRuntimeMode', value: 'auto' })} type="button">Авто</button>
                <button className={settings.javaRuntimeMode === 'system' ? 'active' : ''} onClick={() => photinoBridge.sendCommand('settings.setOption', { field: 'javaRuntimeMode', value: 'system' })} type="button">Система</button>
                <button className={settings.javaRuntimeMode === 'custom' ? 'active' : ''} onClick={() => photinoBridge.sendCommand('settings.setOption', { field: 'javaRuntimeMode', value: 'custom' })} type="button">Свой</button>
              </div>
            </div>
            <label className="field-label">
              Путь к Java
              <input
                className="launcher-input"
                value={javaPathDraft}
                onChange={(event) => {
                  setJavaPathDirty(true);
                  setJavaPathDraft(event.target.value);
                }}
                onBlur={() => {
                  setJavaPathDirty(false);
                  photinoBridge.sendCommand('settings.setText', { field: 'javaPath', value: javaPathDraft });
                }}
              />
            </label>
          </div>

          <div className={pageClass('vesper')} aria-hidden={isPageHidden('vesper')}>
            <ToggleCard label="Свернуть после запуска" hint={settings.autoMinimizeHint} checked={Boolean(settings.autoMinimizeOnLaunch)} onChange={(value) => photinoBridge.sendCommand('settings.setToggle', { field: 'autoMinimizeOnLaunch', value })} />
            <ToggleCard label="Вернуть окно после выхода" hint={settings.restoreHint} checked={Boolean(settings.restoreLauncherAfterGameExit)} onChange={(value) => photinoBridge.sendCommand('settings.setToggle', { field: 'restoreLauncherAfterGameExit', value })} />
            <ToggleCard label="Звуки интерфейса" hint="Звуки кнопок лаунчера." checked={Boolean(settings.clickSoundEnabled)} onChange={(value) => photinoBridge.sendCommand('settings.setToggle', { field: 'clickSoundEnabled', value })} />
          </div>

          <div className={pageClass('launch')} aria-hidden={isPageHidden('launch')}>
            <SettingsYesNoToggle label="Snapshot-версии" hint="Экспериментальные сборки Mojang." checked={Boolean(settings.showSnapshotVersions)} field="showSnapshotVersions" />
            <SettingsYesNoToggle label="Beta-версии" hint="Исторические beta-версии." checked={Boolean(settings.showBetaVersions)} field="showBetaVersions" />
            <SettingsYesNoToggle label="Alpha-версии" hint="Старые alpha-сборки." checked={Boolean(settings.showAlphaVersions)} field="showAlphaVersions" />
            <ToggleCard label="Авто память" hint={settings.autoMemoryHint} checked={isAutoMemoryEnabled} onChange={(value) => photinoBridge.sendCommand('settings.setToggle', { field: 'autoOptimizeMemory', value })} />
            <label className="field-label">
              Память: {memoryLabelMb} MB
              <input
                className="launcher-range"
                disabled={isAutoMemoryEnabled}
                min={minimumMemoryMb}
                max={maximumMemoryMb}
                step={256}
                style={memoryRangeStyle}
                type="range"
                value={memorySliderValue}
                onBlur={(event) => {
                  if (memoryDraftMb !== null) commitMemoryMb(Number(event.currentTarget.value));
                }}
                onChange={(event) => setMemoryDraftMb(clampMemoryMb(Number(event.currentTarget.value)))}
                onKeyUp={(event) => commitMemoryMb(Number(event.currentTarget.value))}
                onPointerUp={(event) => commitMemoryMb(Number(event.currentTarget.value))}
              />
            </label>
            <div className="settings-presets-row">
              {[4096, 6144, 8192].map((value) => (
                <button key={value} className={`chip-button ${storedMemoryMb === value ? 'active' : ''}`} disabled={isAutoMemoryEnabled} onClick={() => commitMemoryMb(value)} type="button">
                  {value / 1024} GB
                </button>
              ))}
            </div>
            <ToggleCard label="JVM аргументы" hint={settings.jvmArgsHint} checked={Boolean(settings.showJvmArgs)} onChange={(value) => photinoBridge.sendCommand('settings.setToggle', { field: 'showJvmArgs', value })} />
            {settings.showJvmArgs || jvmArgsDraft ? (
              <label className="field-label jvm-args-card">
                Аргументы JVM
                <textarea
                  className="launcher-textarea"
                  value={jvmArgsDraft}
                  onChange={(event) => {
                    setJvmArgsDirty(true);
                    setJvmArgsDraft(event.target.value);
                  }}
                  onBlur={() => {
                    setJvmArgsDirty(false);
                    photinoBridge.sendCommand('settings.setText', { field: 'extraJvmArgs', value: jvmArgsDraft });
                  }}
                />
              </label>
            ) : null}
          </div>

          <div className={pageClass('language')} aria-hidden={isPageHidden('language')}>
            <InlineSelectField label="Язык Minecraft" value={settings.minecraftLanguageCode ?? 'auto'} options={(settings.languageOptions ?? []) as Array<Record<string, any>>} onChange={(value) => photinoBridge.sendCommand('settings.setOption', { field: 'minecraftLanguageCode', value })} />
          </div>

          <div className={pageClass('colors')} aria-hidden={isPageHidden('colors')}>
            <div className="theme-colors-grid">
              <div className="theme-color-card">
                <div className="theme-color-card-info">
                  <strong>Цвет 1 — Стекло</strong>
                  <p>Левая плашка, внешняя рамка и промежуточная зона.</p>
                </div>
                <label className="theme-color-picker-wrap">
                  <input
                    className="theme-color-picker"
                    type="color"
                    value={uiTheme.glassColor}
                    onChange={(event) => setUiTheme({ ...uiTheme, glassColor: event.currentTarget.value })}
                  />
                  <span className="theme-color-hex">{uiTheme.glassColor.toUpperCase()}</span>
                </label>
              </div>

              <div className="theme-color-card">
                <div className="theme-color-card-info">
                  <strong>Цвет 2 — Основной</strong>
                  <p>Правая панель меню и кнопки управления слева.</p>
                </div>
                <label className="theme-color-picker-wrap">
                  <input
                    className="theme-color-picker"
                    type="color"
                    value={uiTheme.surfaceColor}
                    onChange={(event) => setUiTheme({ ...uiTheme, surfaceColor: event.currentTarget.value })}
                  />
                  <span className="theme-color-hex">{uiTheme.surfaceColor.toUpperCase()}</span>
                </label>
              </div>
            </div>

            <label className="field-label theme-opacity-row">
              <span>Прозрачность стекла: {Math.round(uiTheme.glassOpacity * 100)}%</span>
              <input
                className="launcher-range"
                min={0.15}
                max={0.85}
                step={0.02}
                style={opacityRangeStyle}
                type="range"
                value={uiTheme.glassOpacity}
                onChange={(event) => setUiTheme({ ...uiTheme, glassOpacity: Number(event.currentTarget.value) })}
              />
            </label>

            <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
              <button
                className="subtle-button"
                onClick={() => setUiTheme({ ...uiTheme, glassColor: deriveHarmoniousGlassColor(uiTheme.surfaceColor) })}
                type="button"
              >
                Подобрать стекло под основной цвет
              </button>
              <button className="subtle-button" onClick={resetUiTheme} type="button">
                Сбросить цвета по умолчанию
              </button>
            </div>
          </div>
        </div>
      </section>
    </>
  );
}
