// The command key in a shortcut hint, as this platform names it: ⌘ on a Mac (and iPad, iPhone), Ctrl elsewhere.
// The handlers take either key (metaKey || ctrlKey); only the label follows the platform.

const ua = typeof navigator === "undefined" ? "" : `${navigator.platform ?? ""} ${navigator.userAgent ?? ""}`;

export const isMac = /Mac|iPhone|iPad|iPod/.test(ua);

/** `mod("K")` is "⌘K" on a Mac and "Ctrl+K" elsewhere. */
export function mod(key: string, mac = isMac): string {
  return mac ? `⌘${key}` : `Ctrl+${key}`;
}
