import type { CSSProperties } from 'react';
import type { VesperThemeConfig } from './types';

const UI_THEME_STORAGE_KEY = 'vesper_ui_theme_v6';

export const DEFAULT_UI_THEME: VesperThemeConfig = {
  glassColor: '#fffbf7',
  surfaceColor: '#24a89e',
  glassOpacity: 0.78
};

function normalizeHex(input: unknown, fallback: string): string {
  const raw = String(input ?? '').trim();
  if (/^#[0-9a-fA-F]{6}$/.test(raw)) {
    return raw.toLowerCase();
  }
  return fallback;
}

function clampOpacity(input: unknown, fallback: number): number {
  const num = Number(input);
  if (!Number.isFinite(num)) return fallback;
  return Math.min(Math.max(Number(num.toFixed(2)), 0.14), 0.90);
}

function hexToRgb(hex: string): { r: number; g: number; b: number } {
  const clean = normalizeHex(hex, '#24a89e').slice(1);
  return {
    r: parseInt(clean.slice(0, 2), 16),
    g: parseInt(clean.slice(2, 4), 16),
    b: parseInt(clean.slice(4, 6), 16)
  };
}

function luminance(r: number, g: number, b: number): number {
  return (0.299 * r + 0.587 * g + 0.114 * b) / 255;
}

export function loadSavedUiTheme(): VesperThemeConfig {
  try {
    const raw = window.localStorage.getItem(UI_THEME_STORAGE_KEY);
    if (!raw) return DEFAULT_UI_THEME;
    const parsed = JSON.parse(raw) as Partial<VesperThemeConfig>;
    return {
      glassColor: normalizeHex(parsed.glassColor, DEFAULT_UI_THEME.glassColor),
      surfaceColor: normalizeHex(parsed.surfaceColor, DEFAULT_UI_THEME.surfaceColor),
      glassOpacity: clampOpacity(parsed.glassOpacity, DEFAULT_UI_THEME.glassOpacity)
    };
  } catch {
    return DEFAULT_UI_THEME;
  }
}

export function saveUiTheme(theme: VesperThemeConfig): void {
  try {
    window.localStorage.setItem(UI_THEME_STORAGE_KEY, JSON.stringify(theme));
  } catch {
    // ignore storage errors
  }
}

export function buildThemeCssVars(theme: VesperThemeConfig): CSSProperties {
  const c1 = hexToRgb(theme.glassColor);
  const c2 = hexToRgb(theme.surfaceColor);
  const c1Alpha = clampOpacity(theme.glassOpacity, DEFAULT_UI_THEME.glassOpacity);

  const c1Lum = luminance(c1.r, c1.g, c1.b);
  const isGlassLight = c1Lum >= 0.48;

  const c1Fg = isGlassLight ? '#15171c' : '#ffffff';
  const c1Muted = isGlassLight ? 'rgba(21, 23, 28, 0.68)' : 'rgba(255, 255, 255, 0.72)';
  const c1Subtle = isGlassLight ? 'rgba(255, 255, 255, 0.46)' : 'rgba(255, 255, 255, 0.14)';
  const c1SubtleHover = isGlassLight ? 'rgba(255, 255, 255, 0.72)' : 'rgba(255, 255, 255, 0.22)';
  const c1Border = isGlassLight ? 'rgba(255, 255, 255, 0.84)' : 'rgba(255, 255, 255, 0.26)';
  const c1Hairline = isGlassLight ? 'rgba(255, 255, 255, 0.66)' : 'rgba(255, 255, 255, 0.18)';
  const c1Brightness = isGlassLight ? '1.15' : '1.0';

  const c2Lum = luminance(c2.r, c2.g, c2.b);
  const isSurfaceLight = c2Lum >= 0.66;

  const c2Fg = isSurfaceLight ? '#16181c' : '#ffffff';
  const c2Muted = isSurfaceLight ? 'rgba(22, 24, 28, 0.64)' : 'rgba(255, 255, 255, 0.78)';
  const c2Dim = isSurfaceLight ? 'rgba(22, 24, 28, 0.46)' : 'rgba(255, 255, 255, 0.58)';
  const c2Card = isSurfaceLight ? 'rgba(0, 0, 0, 0.055)' : 'rgba(255, 255, 255, 0.12)';
  const c2CardHover = isSurfaceLight ? 'rgba(0, 0, 0, 0.095)' : 'rgba(255, 255, 255, 0.20)';
  const c2Input = isSurfaceLight ? 'rgba(255, 255, 255, 0.76)' : 'rgba(255, 255, 255, 0.15)';
  const c2Border = 'transparent';
  const c2BorderStrong = isSurfaceLight ? 'rgba(0, 0, 0, 0.24)' : 'rgba(255, 255, 255, 0.44)';
  const c2Solid = `rgb(${c2.r}, ${c2.g}, ${c2.b})`;
  const c2SolidHover = `rgb(${Math.max(0, c2.r - 12)}, ${Math.max(0, c2.g - 12)}, ${Math.max(0, c2.b - 12)})`;
  const c2InvertBg = isSurfaceLight ? '#16181c' : '#ffffff';
  const c2InvertFg = isSurfaceLight ? '#ffffff' : c2Solid;

  return {
    '--c1-bg': `rgba(${c1.r}, ${c1.g}, ${c1.b}, ${c1Alpha})`,
    '--c1-border': c1Border,
    '--c1-hairline': c1Hairline,
    '--c1-brightness': c1Brightness,
    '--c1-fg': c1Fg,
    '--c1-muted': c1Muted,
    '--c1-subtle': c1Subtle,
    '--c1-subtle-hover': c1SubtleHover,
    '--c2-solid': c2Solid,
    '--c2-solid-hover': c2SolidHover,
    '--c2-bg': c2Solid,
    '--c2-fg': c2Fg,
    '--c2-muted': c2Muted,
    '--c2-dim': c2Dim,
    '--c2-card': c2Card,
    '--c2-card-hover': c2CardHover,
    '--c2-input': c2Input,
    '--c2-border': c2Border,
    '--c2-border-strong': c2BorderStrong,
    '--c2-active-bg': isSurfaceLight ? 'rgba(0, 0, 0, 0.10)' : 'rgba(255, 255, 255, 0.24)',
    '--c2-invert-bg': c2InvertBg,
    '--c2-invert-fg': c2InvertFg,
    '--c2-accent': c2InvertBg,
    '--c2-accent-soft': c2CardHover,
    '--text': c2Fg,
    '--text-muted': c2Muted,
    '--text-dim': c2Dim
  } as CSSProperties;
}
