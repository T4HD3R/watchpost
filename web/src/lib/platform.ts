interface NavigatorUAData {
  platform?: string;
}

/**
 * Returns true when running on an Apple platform (macOS, iOS, iPadOS) so
 * keyboard shortcut hints render `⌘K` instead of `Ctrl K`.
 */
export function isApplePlatform(): boolean {
  if (typeof navigator === "undefined") return false;
  const uaData = (navigator as Navigator & { userAgentData?: NavigatorUAData }).userAgentData;
  const raw = uaData?.platform || navigator.platform || navigator.userAgent || "";
  return /mac|iphone|ipad|ipod/i.test(raw);
}
