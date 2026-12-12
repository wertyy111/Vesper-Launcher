import { startTransition, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type MouseEvent } from 'react';
import type { PointerEvent as ReactPointerEvent } from 'react';
import { photinoBridge } from './bridge';
import { buildThemeCssVars, DEFAULT_UI_THEME, loadSavedUiTheme, saveUiTheme } from './theme';
import type { HostSnapshot, PanelRenderProps, VesperThemeConfig } from './types';

import { AccountPanel } from './components/panels/AccountPanel';
import { SettingsPanel, SETTINGS_TAB_ITEMS } from './components/panels/SettingsPanel';
import { SkinPanel } from './components/panels/SkinPanel';
import { ModsPanel } from './components/panels/ModsPanel';
import { FriendsPanel } from './components/panels/FriendsPanel';
import { NotificationsPanel } from './components/panels/NotificationsPanel';
import { UpdatesPanel } from './components/panels/UpdatesPanel';
import { NewsPanel } from './components/panels/NewsPanel';
import { PackBuilderPanel } from './components/panels/PackBuilderPanel';
import { AvatarImage } from './components/common/AvatarImage';
import { LoadingScreen } from './components/common/LoadingScreen';
import { StatusGlyph } from './components/common/StatusGlyph';

const RESIZE_DIRECTIONS = ['top', 'right', 'bottom', 'left', 'top-left', 'top-right', 'bottom-left', 'bottom-right'];

const DIRECTION_TO_WAILS_EDGE: Record<string, string> = {
  top: 'n-resize',
  bottom: 's-resize',
  left: 'w-resize',
  right: 'e-resize',
  'top-left': 'nw-resize',
  'top-right': 'ne-resize',
  'bottom-left': 'sw-resize',
  'bottom-right': 'se-resize'
};

const MAX_RENDERED_VERSION_OPTIONS = 120;

const RAIL_PRIMARY_ITEMS = [
  { id: 'play', label: 'Играть' },
  { id: 'mods', label: 'Моды' },
  { id: 'skin', label: 'Скин' },
  { id: 'friends', label: 'Друзья' },
  { id: 'news', label: 'Новости' }
] as const;

function computeProportionalScale(winW: number, winH: number): number {
  const safeW = Math.max(winW || 1100, 320);
  const safeH = Math.max(winH || 720, 200);
  const rawScale = Math.min(safeW / 1100, safeH / 720);
  if (rawScale >= 0.96 && rawScale <= 1.08) {
    return 1;
  }
  const easedScale = rawScale > 1 ? 1 + (rawScale - 1) * 0.28 : rawScale;
  return Number(Math.max(0.86, Math.min(1.28, easedScale)).toFixed(3));
}

function RailIcon({ id }: { id: string }) {
  switch (id) {
    case 'play':
      return (
        <svg width="19" height="19" viewBox="0 0 24 24" fill="currentColor">
          <path d="M8 5.6v12.8c0 .85.94 1.37 1.66.91l9.94-6.4a1.08 1.08 0 0 0 0-1.82L9.66 4.69A1.08 1.08 0 0 0 8 5.6z" />
        </svg>
      );
    case 'mods':
      return (
        <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z" />
          <polyline points="3.27 6.96 12 12.01 20.73 6.96" />
          <line x1="12" y1="22.08" x2="12" y2="12" />
        </svg>
      );
    case 'skin':
      return (
        <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <path d="M20.38 3.46L16 2a4 4 0 0 1-8 0L3.62 3.46a2 2 0 0 0-1.34 2.23l.58 3.47a1 1 0 0 0 .99.84H6v10c0 1.1.9 2 2 2h8a2 2 0 0 0 2-2V10h2.15a1 1 0 0 0 .99-.84l.58-3.47a2 2 0 0 0-1.34-2.23z" />
        </svg>
      );
    case 'friends':
      return (
        <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2" />
          <circle cx="9" cy="7" r="4" />
          <path d="M23 21v-2a4 4 0 0 0-3-3.87" />
          <path d="M16 3.13a4 4 0 0 1 0 7.75" />
        </svg>
      );
    case 'news':
      return (
        <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <path d="M4 22h16a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v16a2 2 0 0 1-2 2Zm0 0a2 2 0 0 1-2-2v-9c0-1.1.9-2 2-2h2" />
          <path d="M18 14h-8" />
          <path d="M15 18h-5" />
          <path d="M10 6h8v4h-8V6Z" />
        </svg>
      );
    case 'notifications':
      return (
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9" />
          <path d="M13.73 21a2 2 0 0 1-3.46 0" />
        </svg>
      );
    case 'updates':
      return (
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
          <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
          <polyline points="7 10 12 15 17 10" />
          <line x1="12" y1="15" x2="12" y2="3" />
        </svg>
      );
    case 'settings':
    default:
      return (
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="12" cy="12" r="3" />
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
        </svg>
      );
  }
}

function App() {
  const [hostSnapshot, setHostSnapshot] = useState<HostSnapshot | null>(null);
  const [runtimeError, setRuntimeError] = useState<string | null>(null);
  const [uiScale, setUiScale] = useState<number>(() =>
    typeof window !== 'undefined' ? computeProportionalScale(window.innerWidth, window.innerHeight) : 1
  );
  const [uiTheme, setUiThemeState] = useState<VesperThemeConfig>(() =>
    typeof window !== 'undefined' ? loadSavedUiTheme() : DEFAULT_UI_THEME
  );
  const [activeSettingsTab, setActiveSettingsTab] = useState<string>('launcher');
  const [showPackBuilder, setShowPackBuilder] = useState(false);
  const [accountForm, setAccountForm] = useState({ mode: 'login', username: '', password: '' });
  const [accountDirty, setAccountDirty] = useState(false);
  const [friendDraft, setFriendDraft] = useState('');
  const [friendDirty, setFriendDirty] = useState(false);
  const [javaPathDraft, setJavaPathDraft] = useState('');
  const [javaPathDirty, setJavaPathDirty] = useState(false);
  const [jvmArgsDraft, setJvmArgsDraft] = useState('');
  const [jvmArgsDirty, setJvmArgsDirty] = useState(false);
  const [versionMenuOpen, setVersionMenuOpen] = useState(false);
  const [versionSearch, setVersionSearch] = useState('');
  const [versionMenuStyle, setVersionMenuStyle] = useState<CSSProperties>({});
  const versionPickerToggleRef = useRef<HTMLDivElement | null>(null);
  const clientReadySentRef = useRef(false);

  const setUiTheme = (next: VesperThemeConfig) => {
    setUiThemeState(next);
    saveUiTheme(next);
  };

  const resetUiTheme = () => {
    setUiThemeState(DEFAULT_UI_THEME);
    saveUiTheme(DEFAULT_UI_THEME);
  };

  const launcher = hostSnapshot?.launcher ?? null;
  const main = launcher?.main ?? {};
  const account = launcher?.account ?? {};
  const settings = launcher?.settings ?? {};
  const mods = launcher?.mods ?? {};
  const friends = launcher?.friends ?? {};
  const updates = launcher?.updates ?? {};
  const hostPhase = String(hostSnapshot?.phase || '').trim().toLowerCase();
  const isCompactSplashBounds = typeof window !== 'undefined' && window.innerWidth <= 520 && window.innerHeight <= 320;
  const isSplashWindow = hostPhase.startsWith('splash') || (!hostSnapshot && isCompactSplashBounds);
  const loadingState = !hostSnapshot || !launcher || (hostPhase !== '' && hostPhase !== 'ready');
  const rawActiveSection = launcher?.activeSection ?? 'none';
  const activeNavId = rawActiveSection === 'none' || rawActiveSection === 'play' || rawActiveSection === 'background'
    ? 'play'
    : rawActiveSection;
  const hasSpace2 = !loadingState && (activeNavId === 'play' || activeNavId === 'settings');

  useEffect(() => {
    const rawTab = String(settings.activeTab || '').trim();
    if (rawTab && rawTab !== 'glass' && activeSettingsTab === 'launcher') {
      setActiveSettingsTab(rawTab);
    }
  }, [settings.activeTab, activeSettingsTab]);

  useLayoutEffect(() => {
    document.documentElement.classList.toggle('vesper-splash-mode', isSplashWindow);
    return () => {
      document.documentElement.classList.remove('vesper-splash-mode');
    };
  }, [isSplashWindow]);

  const markClientUiReady = () => {
    if (clientReadySentRef.current) return;
    clientReadySentRef.current = true;
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        photinoBridge.sendCommand('client.uiReady');
      });
    });
  };

  useEffect(() => {
    return photinoBridge.subscribe((message) => {
      if (message.type === 'snapshot' && message.data) {
        startTransition(() => {
          setHostSnapshot(message.data ?? null);
          setRuntimeError(null);
        });
        return;
      }

      if (message.type === 'error') {
        const msg = message.message ?? 'Не удалось обработать команду shell.';
        setRuntimeError(msg);
        photinoBridge.sendCommand('telemetry.reportError', {
          source: 'frontend.bridge',
          severity: 'error',
          action: 'Ошибка ответа bridge',
          message: msg
        });
      }
    });
  }, []);

  useEffect(() => {
    const onWindowError = (event: ErrorEvent) => {
      photinoBridge.sendCommand('telemetry.reportError', {
        source: 'frontend.error',
        severity: 'error',
        action: 'Необработанная ошибка JS',
        message: event.message || 'Script error',
        stack: event.error?.stack || `${event.filename || ''}:${event.lineno || 0}:${event.colno || 0}`
      });
    };
    const onUnhandledRejection = (event: PromiseRejectionEvent) => {
      const reason = event.reason;
      const msg = reason instanceof Error ? reason.message : String(reason || 'Unhandled rejection');
      const stack = reason instanceof Error ? reason.stack || '' : '';
      photinoBridge.sendCommand('telemetry.reportError', {
        source: 'frontend.rejection',
        severity: 'error',
        action: 'Необработанное отклонение Promise',
        message: msg,
        stack
      });
    };
    window.addEventListener('error', onWindowError);
    window.addEventListener('unhandledrejection', onUnhandledRejection);
    return () => {
      window.removeEventListener('error', onWindowError);
      window.removeEventListener('unhandledrejection', onUnhandledRejection);
    };
  }, []);

  useEffect(() => {
    if (isSplashWindow) return;
    const updateStage = () => {
      setUiScale(computeProportionalScale(window.innerWidth, window.innerHeight));
    };
    updateStage();
    window.addEventListener('resize', updateStage, { passive: true });
    return () => {
      window.removeEventListener('resize', updateStage);
    };
  }, [isSplashWindow]);

  useLayoutEffect(() => {
    if (isSplashWindow) {
      document.documentElement.style.fontSize = '16px';
      return;
    }
    document.documentElement.style.fontSize = `${(16 * uiScale).toFixed(3)}px`;
    return () => {
      document.documentElement.style.fontSize = '';
    };
  }, [uiScale, isSplashWindow]);

  // Cut the native window down to the visible glass capsules so the transparent gaps
  // between them are not part of the window at all (no compositor blur / tint there).
  useEffect(() => {
    const wailsApp = (window as any).go?.main?.App;
    if (!wailsApp?.SetWindowShape) return;

    if (!isSplashWindow && loadingState) {
      wailsApp.SetWindowShape([]).catch(() => undefined);
      return;
    }

    const selector = isSplashWindow ? '.vesper-splash-window' : '.vesper-rail-capsule, .vesper-main-capsule';
    let frame = 0;
    let lastKey = '';
    const pushShape = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const nodes = document.querySelectorAll<HTMLElement>(selector);
        const rects = Array.from(nodes).map((node) => {
          const box = node.getBoundingClientRect();
          const radius = parseFloat(getComputedStyle(node).borderTopLeftRadius) || 0;
          return {
            x: Math.round(box.left),
            y: Math.round(box.top),
            w: Math.round(box.width),
            h: Math.round(box.height),
            r: Math.min(radius, box.width / 2, box.height / 2)
          };
        }).filter((r) => r.w > 0 && r.h > 0);
        const key = JSON.stringify(rects);
        if (key === lastKey) return;
        lastKey = key;
        wailsApp.SetWindowShape(rects).catch(() => undefined);
      });
    };

    pushShape();
    const observer = new ResizeObserver(pushShape);
    document.querySelectorAll(selector).forEach((node) => observer.observe(node));
    window.addEventListener('resize', pushShape, { passive: true });
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
      window.removeEventListener('resize', pushShape);
    };
  }, [isSplashWindow, loadingState, uiScale]);

  useEffect(() => {
    const userAgent = window.navigator.userAgent.toLowerCase();
    const platform = window.navigator.platform?.toLowerCase() || '';
    const platformClass = userAgent.includes('mac os') || userAgent.includes('macintosh') || platform.includes('mac')
      ? 'platform-macos'
      : userAgent.includes('linux') || platform.includes('linux')
        ? 'platform-linux'
        : 'platform-windows';

    document.documentElement.classList.add(platformClass);
    return () => document.documentElement.classList.remove(platformClass);
  }, []);

  useEffect(() => {
    photinoBridge.requestSnapshot();
  }, []);

  useEffect(() => {
    if (hostSnapshot) return;
    const timeoutId = window.setTimeout(() => {
      setRuntimeError('Лаунчер не получил данные от внутреннего сервиса. Нажмите «Повторить».');
    }, 12000);
    return () => window.clearTimeout(timeoutId);
  }, [hostSnapshot]);

  useEffect(() => {
    if (loadingState) return;

    let timeoutId = 0;
    let initialLoad = true;
    const publishWindowSize = () => {
      if (initialLoad) return;
      window.clearTimeout(timeoutId);
      timeoutId = window.setTimeout(() => {
        const w = Math.round(window.innerWidth);
        const h = Math.round(window.innerHeight);
        if (
          w < 900 || w > 3840 ||
          h < 580 || h > 2160 ||
          w >= (window.screen.availWidth - 80) ||
          h >= (window.screen.availHeight - 80)
        ) {
          return;
        }
        photinoBridge.sendCommand('host.windowSize', { width: w, height: h });
      }, 500);
    };

    const settleTimer = window.setTimeout(() => {
      initialLoad = false;
      window.addEventListener('resize', publishWindowSize);
    }, 2500);

    return () => {
      window.clearTimeout(settleTimer);
      window.clearTimeout(timeoutId);
      window.removeEventListener('resize', publishWindowSize);
    };
  }, [loadingState]);

  useEffect(() => {
    if (!launcher || accountDirty) return;
    setAccountForm((prev) => ({
      mode: account.mode === 'summary' ? prev.mode : account.mode ?? 'login',
      username: account.nicknameInput ?? '',
      password: ''
    }));
  }, [launcher, account.mode, account.nicknameInput, accountDirty]);

  useEffect(() => {
    if (!launcher || friendDirty) return;
    setFriendDraft(friends.friendNicknameInput ?? '');
  }, [launcher, friends.friendNicknameInput, friendDirty]);

  useEffect(() => {
    if (!launcher || javaPathDirty) return;
    setJavaPathDraft(settings.javaPath ?? '');
  }, [launcher, settings.javaPath, javaPathDirty]);

  useEffect(() => {
    if (!launcher || jvmArgsDirty) return;
    setJvmArgsDraft(settings.extraJvmArgs ?? '');
  }, [launcher, settings.extraJvmArgs, jvmArgsDirty]);

  useEffect(() => {
    if (!versionMenuOpen) return;

    const closeOnOutsidePointer = (event: PointerEvent) => {
      if ((event.target as HTMLElement | null)?.closest('.version-picker')) return;
      setVersionMenuOpen(false);
    };

    const closeOnEscape = (event: globalThis.KeyboardEvent) => {
      if (event.key === 'Escape') setVersionMenuOpen(false);
    };

    window.addEventListener('pointerdown', closeOnOutsidePointer);
    window.addEventListener('keydown', closeOnEscape);
    return () => {
      window.removeEventListener('pointerdown', closeOnOutsidePointer);
      window.removeEventListener('keydown', closeOnEscape);
    };
  }, [versionMenuOpen]);

  useLayoutEffect(() => {
    if (!versionMenuOpen) return;

    let rafId = 0;
    const computeGeometry = (): CSSProperties | null => {
      const toggle = versionPickerToggleRef.current;
      if (!toggle) return null;

      const rect = toggle.getBoundingClientRect();
      const space2El = toggle.closest('.vesper-space2');
      const space2Bottom = space2El ? space2El.getBoundingClientRect().bottom : window.innerHeight - 18;
      const maxBottom = Math.min(window.innerHeight - 18, space2Bottom - 6);
      const availableHeight = maxBottom - rect.top;
      const targetHeight = Math.min(Math.round(340 * uiScale), Math.max(toggle.offsetHeight || 42, Math.floor(availableHeight)));

      return { height: `${targetHeight}px` };
    };

    const initialGeometry = computeGeometry();
    const toggle = versionPickerToggleRef.current;
    if (initialGeometry && toggle) {
      setVersionMenuStyle({ height: `${toggle.offsetHeight}px` });
      rafId = window.requestAnimationFrame(() => setVersionMenuStyle(initialGeometry));
    }

    const handleResize = () => {
      const nextGeometry = computeGeometry();
      if (nextGeometry) setVersionMenuStyle(nextGeometry);
    };

    window.addEventListener('resize', handleResize);
    return () => {
      window.cancelAnimationFrame(rafId);
      window.removeEventListener('resize', handleResize);
    };
  }, [versionMenuOpen]);

  useEffect(() => {
    if (loadingState || isSplashWindow) return;
    markClientUiReady();
  }, [loadingState, isSplashWindow]);

  useEffect(() => {
    const rootEl = document.getElementById('root');
    if (rootEl) {
      rootEl.style.background = 'transparent';
      rootEl.style.width = '100%';
      rootEl.style.height = '100%';
      rootEl.style.borderRadius = '0px';
      rootEl.style.overflow = 'hidden';
    }
  }, []);

  const themeVars = useMemo(() => buildThemeCssVars(uiTheme), [uiTheme]);

  const navigateSection = (sectionId: string) => {
    setVersionMenuOpen(false);
    setShowPackBuilder(false);
    if (sectionId === 'play') {
      setHostSnapshot((prev) => {
        if (!prev?.launcher) return prev;
        return {
          ...prev,
          launcher: {
            ...prev.launcher,
            activeSection: 'none'
          }
        };
      });
      photinoBridge.sendCommand('shell.closeSection');
      return;
    }

    const nextSection = rawActiveSection === sectionId ? 'none' : sectionId;
    setHostSnapshot((prev) => {
      if (!prev?.launcher) return prev;
      return {
        ...prev,
        launcher: {
          ...prev.launcher,
          activeSection: nextSection
        }
      };
    });
    if (nextSection === 'none') {
      photinoBridge.sendCommand('shell.closeSection');
    } else {
      photinoBridge.sendCommand('shell.openSection', { section: sectionId });
    }
  };

  const handleActionClick = (action: () => void) => (event: MouseEvent<HTMLElement>) => {
    event.preventDefault();
    event.stopPropagation();
    action();
  };

  const startWindowDrag = (event: ReactPointerEvent<HTMLElement>) => {
    if (event.button !== 0 || event.detail > 1) return;
    if ((event.target as HTMLElement).closest('button, input, select, textarea, a, .vesper-no-drag, .version-picker')) return;
    photinoBridge.sendCommand('host.startDrag', {
      screenX: event.screenX,
      screenY: event.screenY
    });
  };

  const continueWindowDrag = (event: ReactPointerEvent<HTMLElement>) => {
    if (event.currentTarget.hasPointerCapture?.(event.pointerId)) {
      photinoBridge.sendCommand('host.continueDrag', {
        screenX: event.screenX,
        screenY: event.screenY
      });
    }
  };

  const endWindowDrag = (event: ReactPointerEvent<HTMLElement>) => {
    if (event.currentTarget.hasPointerCapture?.(event.pointerId)) {
      event.currentTarget.releasePointerCapture?.(event.pointerId);
    }
    photinoBridge.sendCommand('host.endDrag');
  };

  const startWindowResize = (event: MouseEvent<HTMLElement>, direction: string) => {
    if (event.button !== 0) return;
    const edge = DIRECTION_TO_WAILS_EDGE[direction];
    const w = window as any;
    if (edge) {
      if (w.wails?.flags) {
        w.wails.flags.resizeEdge = edge;
      }
      if (typeof w.WailsInvoke === 'function') {
        event.preventDefault();
        w.WailsInvoke(`resize:${edge}`);
        return;
      }
    }
    event.preventDefault();
    photinoBridge.sendCommand('host.startResize', { direction });
  };

  const submitAccount = () => {
    setAccountDirty(false);
    photinoBridge.sendCommand('account.submit', {
      mode: accountForm.mode,
      username: accountForm.username,
      password: accountForm.password
    });
    setAccountForm((prev) => ({ ...prev, password: '' }));
  };

  const toggleSelectedMod = (projectId: string) => {
    const selected = new Set<string>((mods.selectedProjectIds ?? []) as string[]);
    if (selected.has(projectId)) selected.delete(projectId);
    else selected.add(projectId);
    photinoBridge.sendCommand('mods.setSelectedProjects', { projectIds: Array.from(selected) });
  };

  const versionOptions = (main.availableVersions ?? main.versions ?? []) as Array<Record<string, any>>;
  const selectedVersionKey = String(main.selectedVersionKey ?? '');
  const selectedVersion = versionOptions.find((entry) => String(entry.key ?? '') === selectedVersionKey);
  const selectedVersionLabel = selectedVersion?.displayName ?? main.inlineVersionLabel ?? 'Версия не выбрана';
  const filteredVersionOptions = useMemo(() => {
    if (!versionSearch.trim()) return versionOptions;
    const query = versionSearch.trim().toLowerCase();
    return versionOptions.filter((entry) => String(entry.displayName || '').toLowerCase().includes(query));
  }, [versionOptions, versionSearch]);
  const visibleVersionOptions = useMemo(() => {
    const visible = filteredVersionOptions.slice(0, MAX_RENDERED_VERSION_OPTIONS);
    if (!selectedVersion || visible.some((entry) => String(entry.key ?? '') === selectedVersionKey)) {
      return visible;
    }
    return [selectedVersion, ...visible.slice(0, Math.max(0, MAX_RENDERED_VERSION_OPTIONS - 1))];
  }, [filteredVersionOptions, selectedVersion, selectedVersionKey]);
  const hiddenVersionOptionsCount = Math.max(0, filteredVersionOptions.length - visibleVersionOptions.length);

  const progressPercent = main.progressPercent ?? hostSnapshot?.update?.progressPercent ?? 0;
  const isProgressIndeterminate = Boolean(main.isProgressIndeterminate || hostSnapshot?.update?.isIndeterminate);
  const isVersionOperationActive = Boolean(main.isVersionOperationActive);
  const progressFillStyle = isProgressIndeterminate ? undefined : { width: `${progressPercent}%` };

  const playerDisplayName = String(account.currentNickname || main.nickname || main.usernameText || '').trim();
  const playerFieldText = playerDisplayName || 'Выбрать аккаунт';
  const incomingRequestsCount = ((friends.incomingRequests ?? friends.IncomingRequests ?? []) as Array<unknown>).length;
  const unreadNotificationsCount = Number(launcher?.notificationsCount || 0) + incomingRequestsCount;

  const isSelectedVersionInstalled = selectedVersion ? !!selectedVersion.isInstalled : false;
  const launchText = isVersionOperationActive
    ? (isSelectedVersionInstalled ? 'Запуск...' : 'Установка...')
    : (main.launchButtonText || (isSelectedVersionInstalled ? 'Играть' : 'Установить'));
  const rawStatus = String(main.statusText || runtimeError || hostSnapshot?.update?.message || '').trim();
  const displayStatus =
    rawStatus.includes('host.') ||
    rawStatus.includes('background.') ||
    rawStatus.includes('shell.') ||
    rawStatus.includes('main.') ||
    rawStatus.includes('сборки для разработки') ||
    rawStatus === 'Готов к запуску'
      ? ''
      : rawStatus;
  const rawProgress = String(main.progressText || hostSnapshot?.update?.detailMessage || '').trim();
  const displayProgress =
    rawProgress.includes('host.') ||
    rawProgress.includes('background.') ||
    rawProgress.includes('shell.') ||
    rawProgress.includes('main.') ||
    rawProgress.includes('сборки для разработки')
      ? ''
      : rawProgress;
  const isErrorOrAlertStatus =
    displayStatus.startsWith('Ошибка') ||
    displayStatus.startsWith('Игра завершилась') ||
    displayStatus.startsWith('Не удалось') ||
    displayStatus.startsWith('Сессия');
  const showLaunchAlert = !versionMenuOpen && !isVersionOperationActive && (Boolean(runtimeError) || isErrorOrAlertStatus) && Boolean(displayStatus);
  const launchTooltip = displayProgress || displayStatus || launchText;

  const panelProps: PanelRenderProps | null = launcher
    ? {
        launcher,
        accountForm,
        setAccountForm,
        setAccountDirty,
        submitAccount,
        friendDraft,
        setFriendDraft,
        setFriendDirty,
        javaPathDraft,
        setJavaPathDraft,
        setJavaPathDirty,
        jvmArgsDraft,
        setJvmArgsDraft,
        setJvmArgsDirty,
        toggleSelectedMod,
        uiTheme,
        setUiTheme,
        resetUiTheme,
        activeSettingsTab,
        setActiveSettingsTab
      }
    : null;

  if (isSplashWindow) {
    return (
      <LoadingScreen
        hostSnapshot={hostSnapshot}
        runtimeError={runtimeError}
        splashMode={true}
        onCloseSplash={() => photinoBridge.sendCommand('host.close')}
        onRetry={() => {
          setRuntimeError(null);
          photinoBridge.requestSnapshot();
        }}
      />
    );
  }

  return (
    <div className="app-shell" style={themeVars}>
      {loadingState ? (
        <LoadingScreen
          hostSnapshot={hostSnapshot}
          runtimeError={runtimeError}
          onRetry={() => {
            setRuntimeError(null);
            photinoBridge.requestSnapshot();
          }}
        />
      ) : (
        <div
          className="launcher-frame"
          onPointerDown={startWindowDrag}
          onPointerMove={continueWindowDrag}
          onPointerUp={endWindowDrag}
          onPointerCancel={endWindowDrag}
        >
          {RESIZE_DIRECTIONS.map((direction) => (
            <span
              key={direction}
              className={`window-resize-zone resize-${direction}`}
              onMouseDown={(event) => startWindowResize(event, direction)}
              onMouseEnter={() => {
                const w = window as any;
                const edge = DIRECTION_TO_WAILS_EDGE[direction];
                if (w.wails?.flags && edge) {
                  w.wails.flags.resizeEdge = edge;
                }
              }}
              onMouseLeave={() => {
                const w = window as any;
                if (w.wails?.flags) {
                  w.wails.flags.resizeEdge = undefined;
                }
              }}
              aria-hidden="true"
            />
          ))}

          <div className={`vesper-shell-stage ${hasSpace2 ? 'state-split' : 'state-expanded'}`}>
            {/* Space 1: Vertical Liquid Glass capsule (Color 1) with Color 2 buttons */}
            <aside className="vesper-rail-capsule" aria-label="Меню">
              <div className="vesper-rail-group">
                {RAIL_PRIMARY_ITEMS.map((item) => {
                  const isActive = activeNavId === item.id;
                  const showFriendsBadge = item.id === 'friends' && incomingRequestsCount > 0;
                  return (
                    <button
                      key={item.id}
                      className={`vesper-rail-btn ${isActive ? 'active' : ''}`}
                      onClick={handleActionClick(() => navigateSection(item.id))}
                      type="button"
                      title={item.label}
                      aria-label={item.label}
                    >
                      <RailIcon id={item.id} />
                      {showFriendsBadge ? <span className="vesper-rail-dot" aria-hidden="true" /> : null}
                    </button>
                  );
                })}
              </div>

              <div className="vesper-rail-bottom">
                {updates.isAvailable ? (
                  <button
                    className={`vesper-rail-btn utility ${activeNavId === 'updates' ? 'active' : ''}`}
                    onClick={handleActionClick(() => navigateSection('updates'))}
                    type="button"
                    title={`Обновление ${String(updates.version || '')}`}
                    aria-label="Обновление"
                  >
                    <RailIcon id="updates" />
                  </button>
                ) : null}

                <button
                  className={`vesper-rail-btn utility ${activeNavId === 'notifications' ? 'active' : ''}`}
                  onClick={handleActionClick(() => navigateSection('notifications'))}
                  type="button"
                  title="Уведомления"
                  aria-label="Уведомления"
                >
                  <RailIcon id="notifications" />
                  {unreadNotificationsCount > 0 ? <span className="vesper-rail-dot" aria-hidden="true" /> : null}
                </button>

                <button
                  className={`vesper-rail-btn utility ${activeNavId === 'settings' ? 'active' : ''}`}
                  onClick={handleActionClick(() => navigateSection('settings'))}
                  type="button"
                  title="Настройки"
                  aria-label="Настройки"
                >
                  <RailIcon id="settings" />
                </button>

                {/* Bottom circular account button (Image 3) */}
                <button
                  className={`vesper-rail-avatar-btn ${activeNavId === 'account' ? 'active' : ''}`}
                  onClick={handleActionClick(() => navigateSection('account'))}
                  type="button"
                  title={playerDisplayName ? `Аккаунт: ${playerDisplayName}` : 'Аккаунт'}
                  aria-label="Аккаунт"
                >
                  <AvatarImage
                    url={account.avatarUrl || '/assets/steve-head.png'}
                    placeholder={account.avatarPlaceholder}
                    alt={playerDisplayName || 'Vesper'}
                  />
                </button>
              </div>
            </aside>

            {/* Outer Liquid Glass Frame (Color 1) wrapping Space 2 & Space 3 */}
            <main className="vesper-main-capsule">
              {/* Space 2: Minimal utility strip between Space 1 and Space 3 */}
              <section className={`vesper-space2 ${hasSpace2 ? 'is-visible' : 'is-collapsed'}`} aria-hidden={!hasSpace2}>
                {activeNavId === 'play' ? (
                  <div className="vesper-space2-inner">
                    <div className="space2-head">
                      <span className="space2-title">Vesper</span>
                      <span className="space2-sub">Minecraft Java</span>
                    </div>

                    <div className="space2-controls">
                      <button
                        className="space2-field-btn"
                        onClick={handleActionClick(() => navigateSection('account'))}
                        type="button"
                      >
                        <span className="space2-field-label">Игрок</span>
                        <span className="space2-field-value">{playerFieldText}</span>
                      </button>

                      <div className="space2-version-row">
                        <div className={`version-picker ${versionMenuOpen ? 'open' : ''}`}>
                          <span
                            className={`version-picker-morph-glass ${versionMenuOpen ? 'is-expanded' : ''}`}
                            style={versionMenuOpen ? versionMenuStyle : undefined}
                            aria-hidden="true"
                          />
                          <div ref={versionPickerToggleRef} className="version-picker-toggle">
                            <input
                              className="version-picker-main-input"
                              type="text"
                              value={versionMenuOpen ? versionSearch : selectedVersionLabel}
                              placeholder={selectedVersionLabel}
                              onFocus={() => setVersionMenuOpen(true)}
                              onChange={(event) => {
                                setVersionSearch(event.target.value);
                                if (!versionMenuOpen) setVersionMenuOpen(true);
                              }}
                              onKeyDown={(event) => {
                                if (event.key === 'Escape') {
                                  setVersionMenuOpen(false);
                                  setVersionSearch('');
                                } else if (event.key === 'Enter' && visibleVersionOptions.length > 0) {
                                  const target = visibleVersionOptions[0];
                                  const key = String(target.key ?? '');
                                  const isTargetInstalled = !!target.isInstalled;
                                  setVersionMenuOpen(false);
                                  setVersionSearch('');
                                  setHostSnapshot((prev) => (prev && prev.launcher ? {
                                    ...prev,
                                    launcher: {
                                      ...prev.launcher,
                                      main: {
                                        ...prev.launcher.main,
                                        selectedVersionKey: key,
                                        inlineVersionLabel: String(target.displayName ?? selectedVersionLabel),
                                        launchButtonText: isTargetInstalled ? 'Играть' : 'Установить'
                                      }
                                    }
                                  } : prev));
                                  photinoBridge.sendCommand('main.selectVersionKey', { key });
                                }
                              }}
                            />
                            <button
                              className="select-chevron-button"
                              type="button"
                              aria-label="Список версий"
                              onClick={(event) => {
                                event.stopPropagation();
                                setVersionMenuOpen((prev) => !prev);
                              }}
                            >
                              <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.8" strokeLinecap="round" strokeLinejoin="round">
                                <polyline points="6 9 12 15 18 9" />
                              </svg>
                            </button>
                          </div>

                          <div
                            className={`version-picker-menu ${versionMenuOpen ? 'is-open' : 'is-closed'}`}
                            style={versionMenuStyle}
                            role="listbox"
                          >
                            <div className="version-picker-scroll">
                              <div className="version-picker-header">
                                <div className="version-picker-heading">
                                  <strong>Версии</strong>
                                  <span>{filteredVersionOptions.length}</span>
                                </div>
                                {versionSearch ? (
                                  <button
                                    type="button"
                                    className="version-picker-clear-search"
                                    onClick={() => setVersionSearch('')}
                                    aria-label="Очистить поиск"
                                  >
                                    ×
                                  </button>
                                ) : null}
                              </div>

                              {visibleVersionOptions.map((entry) => {
                                const key = String(entry.key ?? '');
                                const isSelected = key === selectedVersionKey;
                                const isInstalled = !!entry.isInstalled;
                                return (
                                  <button
                                    key={key}
                                    type="button"
                                    className={`version-picker-option ${isSelected ? 'selected' : ''}`}
                                    onClick={handleActionClick(() => {
                                      setVersionMenuOpen(false);
                                      setVersionSearch('');
                                      setHostSnapshot((prev) => (prev && prev.launcher ? {
                                        ...prev,
                                        launcher: {
                                          ...prev.launcher,
                                          main: {
                                            ...prev.launcher.main,
                                            selectedVersionKey: key,
                                            inlineVersionLabel: String(entry.displayName ?? selectedVersionLabel),
                                            launchButtonText: isInstalled ? 'Играть' : 'Установить'
                                          }
                                        }
                                      } : prev));
                                      photinoBridge.sendCommand('main.selectVersionKey', { key });
                                    })}
                                  >
                                    <span className="version-picker-option-label">
                                      <span>{entry.displayName}</span>
                                    </span>
                                    <span className="version-picker-option-actions">
                                      {isInstalled ? (
                                        <button
                                          className="version-delete-button"
                                          type="button"
                                          title="Удалить версию"
                                          aria-label={`Удалить версию ${entry.displayName}`}
                                          onClick={(event) => {
                                            event.stopPropagation();
                                            setHostSnapshot((prev) => {
                                              if (!prev?.launcher?.main?.versions) return prev;
                                              const updated = prev.launcher.main.versions.map((opt: any) =>
                                                String(opt.key) === key ? { ...opt, isInstalled: false } : opt
                                              );
                                              const isCurrent = key === prev.launcher.main.selectedVersionKey;
                                              return {
                                                ...prev,
                                                launcher: {
                                                  ...prev.launcher,
                                                  main: {
                                                    ...prev.launcher.main,
                                                    versions: updated,
                                                    availableVersions: updated,
                                                    launchButtonText: isCurrent ? 'Установить' : prev.launcher.main.launchButtonText
                                                  }
                                                }
                                              };
                                            });
                                            photinoBridge.sendCommand('main.deleteVersion', { key });
                                          }}
                                        >
                                          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
                                            <polyline points="3 6 5 6 21 6" />
                                            <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
                                            <line x1="10" y1="11" x2="10" y2="17" />
                                            <line x1="14" y1="11" x2="14" y2="17" />
                                          </svg>
                                        </button>
                                      ) : null}
                                      {isSelected ? (
                                        <span className="version-picker-option-check" aria-hidden="true">
                                          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
                                            <polyline points="5 12 10 17 19 7" />
                                          </svg>
                                        </span>
                                      ) : null}
                                    </span>
                                  </button>
                                );
                              })}
                              {hiddenVersionOptionsCount > 0 ? (
                                <span className="version-picker-empty">Показано {visibleVersionOptions.length} из {filteredVersionOptions.length}. Уточните поиск.</span>
                              ) : null}
                            </div>
                          </div>
                        </div>

                        <button
                          className="space2-icon-btn"
                          onClick={handleActionClick(() => photinoBridge.sendCommand('main.openProfileFolder'))}
                          type="button"
                          title="Папка профиля"
                          aria-label="Папка профиля"
                        >
                          <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round">
                            <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
                          </svg>
                        </button>
                      </div>

                      <div className="vesper-badge-anchor">
                        <button
                          className={`space2-launch-btn ${isVersionOperationActive ? 'is-busy' : ''}`}
                          onClick={handleActionClick(() => photinoBridge.sendCommand('main.launch'))}
                          title={launchTooltip}
                          type="button"
                          disabled={isVersionOperationActive}
                        >
                          <span className={`launch-button-progress ${isProgressIndeterminate ? 'indeterminate' : ''}`} style={progressFillStyle} />
                          <span className="launch-button-content">
                            {isVersionOperationActive ? <span className="launch-operation-spinner" aria-hidden="true" /> : null}
                            <span>{launchText}</span>
                          </span>
                        </button>
                        {showLaunchAlert ? (
                          <StatusGlyph
                            kind="error"
                            tooltip={displayStatus}
                            tooltipAlign="right"
                            role="alert"
                          />
                        ) : null}
                      </div>

                      {isVersionOperationActive && (displayProgress || displayStatus) ? (
                        <p className="space2-progress-caption">{displayProgress || displayStatus}</p>
                      ) : null}
                    </div>

                    <div className="space2-footer">
                      <button
                        className="space2-mini-link"
                        onClick={handleActionClick(() => {
                          photinoBridge.sendCommand('shell.openexternalurl', { url: 'https://t.me/VesperLauncher' });
                          window.open('https://t.me/VesperLauncher', '_blank');
                        })}
                        type="button"
                        title="Telegram"
                      >
                        Telegram
                      </button>
                      <button
                        className="space2-mini-link"
                        onClick={handleActionClick(() => {
                          photinoBridge.sendCommand('shell.openexternalurl', { url: 'https://discord.gg/P4Ayp2Rsb' });
                          window.open('https://discord.gg/P4Ayp2Rsb', '_blank');
                        })}
                        type="button"
                        title="Discord"
                      >
                        Discord
                      </button>
                    </div>
                  </div>
                ) : activeNavId === 'settings' ? (
                  <div className="vesper-space2-inner">
                    <div className="space2-head">
                      <span className="space2-title">Настройки</span>
                      <span className="space2-sub">Разделы</span>
                    </div>

                    <div className="space2-settings-nav">
                      {SETTINGS_TAB_ITEMS.map((tab) => (
                        <button
                          key={tab.id}
                          className={`space2-nav-item ${activeSettingsTab === tab.id ? 'active' : ''}`}
                          onClick={handleActionClick(() => {
                            setActiveSettingsTab(tab.id);
                            if (tab.id !== 'colors') {
                              photinoBridge.sendCommand('settings.selectTab', { tabId: tab.id });
                            }
                          })}
                          type="button"
                        >
                          {tab.label}
                        </button>
                      ))}
                    </div>
                  </div>
                ) : null}
              </section>

              {/* Space 3: Minimal Color 2 content surface */}
              <section className={`vesper-space3 ${activeNavId === 'mods' ? 'has-mods-panel' : ''}`}>
                <div className="space3-window-controls vesper-no-drag">
                  {updates.isAvailable && activeNavId !== 'updates' ? (
                    <button
                      className="space3-update-chip"
                      onClick={handleActionClick(() => navigateSection('updates'))}
                      type="button"
                    >
                      Обновление {String(updates.version || '')}
                    </button>
                  ) : null}
                  <button
                    className="space3-win-btn"
                    onClick={handleActionClick(() => photinoBridge.sendCommand('host.minimize'))}
                    type="button"
                    title="Свернуть"
                    aria-label="Свернуть"
                  >
                    <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round">
                      <line x1="5" y1="12" x2="19" y2="12" />
                    </svg>
                  </button>
                  <button
                    className="space3-win-btn close"
                    onClick={handleActionClick(() => photinoBridge.sendCommand('host.close'))}
                    type="button"
                    title="Закрыть"
                    aria-label="Закрыть"
                  >
                    <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round">
                      <line x1="6" y1="6" x2="18" y2="18" />
                      <line x1="18" y1="6" x2="6" y2="18" />
                    </svg>
                  </button>
                </div>

                <div className="space3-body">
                  {activeNavId === 'play' ? (
                    showPackBuilder ? (
                      <PackBuilderPanel onBack={() => setShowPackBuilder(false)} />
                    ) : (
                      <MinimalHomeHub
                        launcher={launcher}
                        playerDisplayName={playerDisplayName}
                        selectedVersionLabel={selectedVersionLabel}
                        isSelectedVersionInstalled={isSelectedVersionInstalled}
                        isVersionOperationActive={isVersionOperationActive}
                        displayProgress={displayProgress}
                        progressPercent={progressPercent}
                        navigateSection={navigateSection}
                        onOpenPackBuilder={() => setShowPackBuilder(true)}
                      />
                    )
                  ) : (
                    panelProps ? renderPanel(activeNavId, panelProps) : null
                  )}
                </div>
              </section>
            </main>
          </div>
        </div>
      )}
    </div>
  );
}

function getVersionArtwork(versionKey: string, versionLabel: string): string {
  const raw = `${versionKey} ${versionLabel}`.toLowerCase();
  const match = raw.match(/\b1\.(\d+)/);
  if (match) {
    const minor = Number(match[1]);
    if (minor >= 21) return '/assets/versions/v1_21.jpg';
    if (minor === 20) return '/assets/versions/v1_20.jpg';
    if (minor === 19) return '/assets/versions/v1_19.jpg';
    if (minor === 18 || minor === 17) return '/assets/versions/v1_18.jpg';
    if (minor === 16) return '/assets/versions/v1_16.jpg';
    return '/assets/versions/v_classic.jpg';
  }
  return '/assets/vesper-menu-art.jpg';
}

function MinimalHomeHub({
  launcher,
  selectedVersionLabel,
  isSelectedVersionInstalled,
  isVersionOperationActive,
  displayProgress,
  progressPercent,
  navigateSection,
  onOpenPackBuilder
}: {
  launcher: any;
  playerDisplayName: string;
  selectedVersionLabel: string;
  isSelectedVersionInstalled: boolean;
  isVersionOperationActive: boolean;
  displayProgress: string;
  progressPercent: number;
  navigateSection: (id: string) => void;
  onOpenPackBuilder: () => void;
}) {
  const selectedKey = String(launcher?.main?.selectedVersionKey ?? '');
  const isModpackSelected = selectedKey.startsWith('custom:') || selectedKey.startsWith('modpack:');
  const artworkSrc = getVersionArtwork(selectedKey, selectedVersionLabel);
  const versions = (launcher?.main?.versions ?? []) as Array<{ key: string; displayName: string; category?: string }>;
  const modpacks = versions.filter((v) => v.category === 'modpack');
  const installedModFiles = (launcher?.main?.installedModFiles ?? []) as Array<{ fileName: string; enabled: boolean }>;
  const installedResourcePacks = (launcher?.main?.installedResourcePacks ?? []) as Array<{ fileName: string; enabled: boolean }>;
  const installedShaders = (launcher?.main?.installedShaders ?? []) as Array<{ fileName: string; enabled: boolean }>;
  const [contentTab, setContentTab] = useState<'mod' | 'resourcepack' | 'shader'>('mod');

  const contentConfig = {
    mod: {
      items: installedModFiles,
      title: isModpackSelected ? 'Моды этой сборки' : 'Моды этой версии',
      emptyFolder: 'mods',
      emptyNoun: 'модов',
      addLabel: '+ Добавить моды',
      catalogLabel: 'Открыть каталог модов',
      catalogCategory: 'Моды',
      deleteTitle: 'Удалить мод',
      stripRegex: /\.jar(\.disabled)?$/i,
    },
    resourcepack: {
      items: installedResourcePacks,
      title: isModpackSelected ? 'Ресурспаки этой сборки' : 'Ресурспаки этой версии',
      emptyFolder: 'resourcepacks',
      emptyNoun: 'ресурспаков',
      addLabel: '+ Добавить ресурспаки',
      catalogLabel: 'Открыть каталог ресурспаков',
      catalogCategory: 'Ресурспаки',
      deleteTitle: 'Удалить ресурспак',
      stripRegex: /\.zip(\.disabled)?$|\.disabled$/i,
    },
    shader: {
      items: installedShaders,
      title: isModpackSelected ? 'Шейдеры этой сборки' : 'Шейдеры этой версии',
      emptyFolder: 'shaderpacks',
      emptyNoun: 'шейдеров',
      addLabel: '+ Добавить шейдеры',
      catalogLabel: 'Открыть каталог шейдеров',
      catalogCategory: 'Шейдеры',
      deleteTitle: 'Удалить шейдер',
      stripRegex: /\.zip(\.disabled)?$|\.disabled$/i,
    },
  }[contentTab];

  const openCatalogForTab = () => {
    photinoBridge.sendCommand('mods.selectCategory', { category: contentConfig.catalogCategory });
    navigateSection('mods');
  };

  return (
    <div className="minimal-home">
      <div className="minimal-hero">
        <img
          className="minimal-hero-art"
          src={artworkSrc}
          onError={(e) => {
            const img = e.currentTarget;
            if (!img.dataset.fallback) {
              img.dataset.fallback = '1';
              img.src = '/assets/vesper-menu-art.jpg';
            }
          }}
          alt={selectedVersionLabel}
        />
        <div className="minimal-hero-scrim" aria-hidden="true" />
        <div className="minimal-hero-content">
          <h1>{selectedVersionLabel}</h1>
          {isVersionOperationActive ? (
            <>
              <p className="minimal-status-line">
                {displayProgress || `Выполняется: ${Math.round(progressPercent)}%`}
              </p>
              <div className="minimal-progress-track">
                <div className="minimal-progress-fill" style={{ width: `${Math.min(100, Math.max(8, progressPercent || 15))}%` }} />
              </div>
            </>
          ) : null}
        </div>
      </div>

      <div className="minimal-workspace">
        <div className="minimal-ws-card minimal-mods-card">
          <div className="minimal-ws-head">
            <div>
              <strong>{`${contentConfig.title} (${contentConfig.items.length})`}</strong>
            </div>
            <div className="minimal-ws-actions">
              <button
                className="primary-button compact"
                type="button"
                onClick={onOpenPackBuilder}
              >
                + Создать сборку
              </button>
              <button
                className="subtle-button compact"
                type="button"
                onClick={openCatalogForTab}
              >
                {contentConfig.addLabel}
              </button>
            </div>
          </div>

          <div className="minimal-packs-strip" role="tablist" aria-label="Тип контента">
            <button
              type="button"
              role="tab"
              aria-selected={contentTab === 'mod'}
              className={`minimal-pack-chip ${contentTab === 'mod' ? 'active' : ''}`}
              onClick={() => setContentTab('mod')}
            >
              {`Моды (${installedModFiles.length})`}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={contentTab === 'resourcepack'}
              className={`minimal-pack-chip ${contentTab === 'resourcepack' ? 'active' : ''}`}
              onClick={() => setContentTab('resourcepack')}
            >
              {`Ресурспаки (${installedResourcePacks.length})`}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={contentTab === 'shader'}
              className={`minimal-pack-chip ${contentTab === 'shader' ? 'active' : ''}`}
              onClick={() => setContentTab('shader')}
            >
              {`Шейдеры (${installedShaders.length})`}
            </button>
          </div>

          <div className="minimal-mods-list">
            {contentConfig.items.length === 0 ? (
              <div className="minimal-mods-empty">
                <span>В папке <code>{contentConfig.emptyFolder}</code> пока нет {contentConfig.emptyNoun}</span>
                <button className="subtle-button compact" type="button" onClick={openCatalogForTab}>
                  {contentConfig.catalogLabel}
                </button>
              </div>
            ) : (
              contentConfig.items.map((item) => {
                const display = item.fileName.replace(contentConfig.stripRegex, '');
                return (
                  <div key={item.fileName} className={`minimal-mod-row ${item.enabled ? '' : 'disabled'}`}>
                    <span className="minimal-mod-name" title={item.fileName}>{display}</span>
                    <div className="minimal-mod-actions">
                      <button
                        type="button"
                        className={`minimal-mod-toggle ${item.enabled ? 'on' : ''}`}
                        onClick={() => photinoBridge.sendCommand('main.toggleModFile', { fileName: item.fileName, kind: contentTab })}
                      >
                        {item.enabled ? 'Вкл' : 'Выкл'}
                      </button>
                      <button
                        type="button"
                        className="minimal-mod-del"
                        title={contentConfig.deleteTitle}
                        aria-label={`Удалить ${display}`}
                        onClick={() => photinoBridge.sendCommand('main.deleteModFile', { fileName: item.fileName, kind: contentTab })}
                      >
                        ×
                      </button>
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

function renderPanel(section: string, props: PanelRenderProps) {
  switch (section) {
    case 'account': return <AccountPanel {...props} />;
    case 'settings': return <SettingsPanel {...props} />;
    case 'skin': return <SkinPanel {...props} />;
    case 'mods': return <ModsPanel {...props} />;
    case 'friends': return <FriendsPanel {...props} />;
    case 'notifications': return <NotificationsPanel {...props} />;
    case 'updates': return <UpdatesPanel launcher={props.launcher} />;
    case 'news': return <NewsPanel launcher={props.launcher} />;
    default: return null;
  }
}

export default App;
