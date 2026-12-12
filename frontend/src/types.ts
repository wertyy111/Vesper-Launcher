export interface HostSnapshot {
  phase: string;
  errorMessage?: string | null;
  update: {
    message?: string;
    detailMessage?: string;
    progressPercent?: number | null;
    isIndeterminate?: boolean;
    progressText?: string;
  };
  launcher?: LauncherSnapshot | null;
}

export interface LauncherSnapshot {
  activeSection: string;
  activeSettingsTab: string;
  isBusy: boolean;
  isGameRunning: boolean;
  canAccessFriends: boolean;
  notificationsCount: number;
  notifications?: Array<Record<string, any>>;
  updates?: Record<string, any>;
  news?: Array<Record<string, any>>;
  theme: Record<string, any>;
  main: Record<string, any>;
  account: Record<string, any>;
  settings: Record<string, any>;
  skin: Record<string, any>;
  background: Record<string, any>;
  mods: Record<string, any>;
  friends: Record<string, any>;
}

export interface HostEnvelope {
  type: 'snapshot' | 'error';
  data?: HostSnapshot;
  message?: string;
}

export interface VesperThemeConfig {
  glassColor: string;
  surfaceColor: string;
  glassOpacity: number;
}

export interface PanelRenderProps {
  launcher: LauncherSnapshot;
  accountForm: { mode: string; username: string; password: string };
  setAccountForm: (form: any) => void;
  setAccountDirty: (dirty: boolean) => void;
  submitAccount: () => void;
  friendDraft: string;
  setFriendDraft: (draft: string) => void;
  setFriendDirty: (dirty: boolean) => void;
  javaPathDraft: string;
  setJavaPathDraft: (draft: string) => void;
  setJavaPathDirty: (dirty: boolean) => void;
  jvmArgsDraft: string;
  setJvmArgsDraft: (draft: string) => void;
  setJvmArgsDirty: (dirty: boolean) => void;
  toggleSelectedMod: (projectId: string) => void;
  uiTheme: VesperThemeConfig;
  setUiTheme: (next: VesperThemeConfig) => void;
  resetUiTheme: () => void;
  activeSettingsTab: string;
  setActiveSettingsTab: (tabId: string) => void;
}
