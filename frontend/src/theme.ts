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

function rgbToHex(r: number, g: number, b: number): string {
  const clampByte = (v: number) => Math.max(0, Math.min(255, Math.round(v)));
  return (
    '#' +
    [clampByte(r), clampByte(g), clampByte(b)]
      .map((v) => v.toString(16).padStart(2, '0'))
      .join('')
  );
}

function srgbToLinear(channel255: number): number {
  const c = channel255 / 255;
  return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
}

function wcagLuminance(r: number, g: number, b: number): number {
  return 0.2126 * srgbToLinear(r) + 0.7152 * srgbToLinear(g) + 0.0722 * srgbToLinear(b);
}

function contrastRatio(lumA: number, lumB: number): number {
  const lighter = Math.max(lumA, lumB);
  const darker = Math.min(lumA, lumB);
  return (lighter + 0.05) / (darker + 0.05);
}

function shouldUseDarkText(r: number, g: number, b: number): boolean {
  const bgLum = wcagLuminance(r, g, b);
  const darkLum = wcagLuminance(20, 22, 26); // #14161a
  const whiteLum = 1.0;
  return contrastRatio(bgLum, darkLum) >= contrastRatio(bgLum, whiteLum);
}

export function deriveHarmoniousGlassColor(surfaceHex: string): string {
  const { r, g, b } = hexToRgb(surfaceHex);
  const isDarkSurface = !shouldUseDarkText(r, g, b);
  // Mix toward bright warm-white on dark/medium surfaces, or soft tinted mist on very light surfaces
  const mixTarget = isDarkSurface ? { r: 246, g: 252, b: 248 } : { r: 28, g: 34, b: 32 };
  const weight = isDarkSurface ? 0.62 : 0.72;
  return rgbToHex(
    r * (1 - weight) + mixTarget.r * weight,
    g * (1 - weight) + mixTarget.g * weight,
    b * (1 - weight) + mixTarget.b * weight
  );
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

  const isGlassLight = shouldUseDarkText(c1.r, c1.g, c1.b);
  const c1Fg = isGlassLight ? '#14161a' : '#ffffff';
  const c1Muted = isGlassLight ? 'rgba(20, 22, 26, 0.68)' : 'rgba(255, 255, 255, 0.76)';
  const c1Subtle = isGlassLight ? 'rgba(255, 255, 255, 0.52)' : 'rgba(255, 255, 255, 0.14)';
  const c1SubtleHover = isGlassLight ? 'rgba(255, 255, 255, 0.76)' : 'rgba(255, 255, 255, 0.24)';
  const c1Border = isGlassLight ? 'rgba(255, 255, 255, 0.84)' : 'rgba(255, 255, 255, 0.28)';
  const c1Hairline = isGlassLight ? 'rgba(20, 22, 26, 0.12)' : 'rgba(255, 255, 255, 0.18)';
  const c1Brightness = isGlassLight ? '1.12' : '1.0';

  const c2Lum = wcagLuminance(c2.r, c2.g, c2.b);
  const isSurfaceLight = shouldUseDarkText(c2.r, c2.g, c2.b);
  const isVeryDarkSurface = c2Lum < 0.05;

  const c2Fg = isSurfaceLight ? '#14161a' : '#ffffff';
  const c2Muted = isSurfaceLight ? 'rgba(20, 22, 26, 0.68)' : 'rgba(255, 255, 255, 0.80)';
  const c2Dim = isSurfaceLight ? 'rgba(20, 22, 26, 0.48)' : 'rgba(255, 255, 255, 0.58)';
  const c2Card = isSurfaceLight ? 'rgba(0, 0, 0, 0.065)' : 'rgba(255, 255, 255, 0.12)';
  const c2CardHover = isSurfaceLight ? 'rgba(0, 0, 0, 0.11)' : 'rgba(255, 255, 255, 0.20)';
  const c2Input = isSurfaceLight ? 'rgba(255, 255, 255, 0.78)' : 'rgba(255, 255, 255, 0.15)';
  const c2Border = 'transparent';
  const c2BorderStrong = isSurfaceLight ? 'rgba(20, 22, 26, 0.24)' : 'rgba(255, 255, 255, 0.44)';
  const c2Solid = `rgb(${c2.r}, ${c2.g}, ${c2.b})`;
  const c2SolidHover = isVeryDarkSurface
    ? `rgb(${Math.min(255, c2.r + 18)}, ${Math.min(255, c2.g + 18)}, ${Math.min(255, c2.b + 18)})`
    : `rgb(${Math.max(0, c2.r - 14)}, ${Math.max(0, c2.g - 14)}, ${Math.max(0, c2.b - 14)})`;
  const c2InvertBg = isSurfaceLight ? '#14161a' : '#ffffff';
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
