// Window title and PWA app badge helpers. Keeps the `(N)` prefix macOS Fyr.app's Dock badge parses.

export interface BadgeNavigator {
  setAppBadge?(count?: number): Promise<void>;
  clearAppBadge?(): Promise<void>;
}

export function formatWindowTitle(needsCount: number, context?: string | null): string {
  const label = context?.trim();
  const base = label ? `${label} · Fyr` : "Fyr";
  return needsCount > 0 ? `(${needsCount}) ${base}` : base;
}

export function syncAppBadge(needsCount: number, nav?: BadgeNavigator | null): void {
  const target = nav ?? (typeof navigator !== "undefined" ? (navigator as Navigator & BadgeNavigator) : null);
  if (!target) return;
  try {
    if (needsCount > 0) {
      if (typeof target.setAppBadge === "function") void target.setAppBadge(needsCount).catch(() => undefined);
    } else if (typeof target.clearAppBadge === "function") {
      void target.clearAppBadge().catch(() => undefined);
    }
  } catch {
    /* badge API not permitted in this context */
  }
}

export function syncWindowPresence(needsCount: number, context?: string | null): void {
  if (typeof document !== "undefined") document.title = formatWindowTitle(needsCount, context);
  syncAppBadge(needsCount);
}
