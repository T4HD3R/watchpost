import i18n from "@/i18n";

export interface TimezoneOption {
  /** Underlying IANA identifier stored in the backend (never shown raw to users). */
  value: string;
  /** Translation key under `timezones.*`. */
  labelKey: string;
  /** Extra search terms (cities, regions, abbreviations, IANA string) for filtering. */
  searchTerms: string;
}

export const TIMEZONE_OPTIONS: TimezoneOption[] = [
  {
    value: "Asia/Shanghai",
    labelKey: "timezones.beijing",
    searchTerms: "beijing shanghai china cst utc+8 +8 北京 上海 中国 东八区 Asia/Shanghai",
  },
  {
    value: "UTC",
    labelKey: "timezones.utc",
    searchTerms: "utc gmt greenwich coordinated universal time 协调世界时 格林威治 零时区",
  },
  {
    value: "Asia/Tokyo",
    labelKey: "timezones.tokyo",
    searchTerms: "tokyo japan jst utc+9 +9 东京 日本 东九区 Asia/Tokyo",
  },
  {
    value: "Asia/Singapore",
    labelKey: "timezones.singapore",
    searchTerms: "singapore sgt utc+8 +8 新加坡 Asia/Singapore",
  },
  {
    value: "Asia/Hong_Kong",
    labelKey: "timezones.hongKong",
    searchTerms: "hong kong hkt utc+8 +8 香港 Asia/Hong_Kong",
  },
  {
    value: "Asia/Taipei",
    labelKey: "timezones.taipei",
    searchTerms: "taipei taiwan cst utc+8 +8 台北 台湾 Asia/Taipei",
  },
  {
    value: "Asia/Seoul",
    labelKey: "timezones.seoul",
    searchTerms: "seoul korea kst utc+9 +9 首尔 韩国 Asia/Seoul",
  },
  {
    value: "Asia/Kolkata",
    labelKey: "timezones.kolkata",
    searchTerms: "india kolkata mumbai delhi ist utc+5:30 印度 孟买 新德里 Asia/Kolkata",
  },
  {
    value: "Asia/Dubai",
    labelKey: "timezones.dubai",
    searchTerms: "dubai uae gst utc+4 +4 迪拜 阿联酋 Asia/Dubai",
  },
  {
    value: "Europe/London",
    labelKey: "timezones.london",
    searchTerms: "london uk britain gmt bst utc+0 伦敦 英国 Europe/London",
  },
  {
    value: "Europe/Berlin",
    labelKey: "timezones.berlin",
    searchTerms: "berlin germany cet cest utc+1 柏林 德国 中欧 Europe/Berlin",
  },
  {
    value: "Europe/Paris",
    labelKey: "timezones.paris",
    searchTerms: "paris france cet cest utc+1 巴黎 法国 Europe/Paris",
  },
  {
    value: "America/New_York",
    labelKey: "timezones.usEastern",
    searchTerms: "new york us eastern est edt utc-5 纽约 美东 美国东部 America/New_York",
  },
  {
    value: "America/Chicago",
    labelKey: "timezones.usCentral",
    searchTerms: "chicago us central cst cdt utc-6 芝加哥 美中 美国中部 America/Chicago",
  },
  {
    value: "America/Denver",
    labelKey: "timezones.usMountain",
    searchTerms: "denver us mountain mst mdt utc-7 丹佛 美山 美国山地 America/Denver",
  },
  {
    value: "America/Los_Angeles",
    labelKey: "timezones.usPacific",
    searchTerms:
      "los angeles san francisco seattle us pacific pst pdt utc-8 洛杉矶 旧金山 美西 美国太平洋 America/Los_Angeles",
  },
  {
    value: "Australia/Sydney",
    labelKey: "timezones.sydney",
    searchTerms: "sydney australia aest aedt utc+10 悉尼 澳大利亚 Australia/Sydney",
  },
  {
    value: "Pacific/Auckland",
    labelKey: "timezones.auckland",
    searchTerms: "auckland new zealand nzst nzdt utc+12 奥克兰 新西兰 Pacific/Auckland",
  },
];

const PRESET_BY_IANA = new Map<string, TimezoneOption>(
  TIMEZONE_OPTIONS.map((opt) => [opt.value, opt]),
);

export function isValidTimezone(tz: string): boolean {
  const trimmed = tz.trim();
  if (!trimmed) return false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: trimmed });
    return true;
  } catch {
    return false;
  }
}

export function getBrowserTimezone(): string {
  try {
    const resolved = Intl.DateTimeFormat().resolvedOptions().timeZone;
    return resolved && isValidTimezone(resolved) ? resolved : "UTC";
  } catch {
    return "UTC";
  }
}

export function formatUtcOffset(tz: string, date: Date = new Date()): string {
  if (tz === "UTC" || tz === "Etc/UTC" || tz === "GMT") {
    return "UTC";
  }
  try {
    const parts = new Intl.DateTimeFormat("en-US", {
      timeZone: tz,
      timeZoneName: "shortOffset",
    }).formatToParts(date);
    const raw = parts.find((p) => p.type === "timeZoneName")?.value ?? "";
    if (!raw || raw === "GMT" || raw === "UTC") return "UTC";
    return raw.replace(/^GMT/, "UTC");
  } catch {
    return "UTC";
  }
}

/**
 * Formats an internal IANA timezone identifier into a human-friendly localized
 * label (e.g. `北京时间 (UTC+8)`, `Beijing Time (UTC+8)`, `协调世界时 (UTC)`),
 * never leaking raw `"Asia/Shanghai"` strings to end users.
 */
export function formatTimezoneLabel(
  tz: string | null | undefined,
  locale?: string,
  date?: Date,
): string {
  const normalized = (tz ?? "").trim() || "UTC";
  const resolvedLocale = locale || i18n.language || "en";
  const offset = formatUtcOffset(normalized, date);

  const preset = PRESET_BY_IANA.get(normalized);
  if (preset) {
    const name = i18n.t(preset.labelKey, { lng: resolvedLocale });
    return normalized === "UTC" ? `${name} (UTC)` : `${name} (${offset})`;
  }

  // Fallback for arbitrary valid IANA zones not in the curated preset list.
  if (isValidTimezone(normalized)) {
    try {
      const parts = new Intl.DateTimeFormat(resolvedLocale, {
        timeZone: normalized,
        timeZoneName: "longGeneric",
      }).formatToParts(date ?? new Date());
      const generic = parts.find((p) => p.type === "timeZoneName")?.value?.trim();
      if (generic) {
        return `${generic} (${offset})`;
      }
    } catch {
      // Fall through to city-name extraction.
    }
    const city = normalized.split("/").pop()?.replaceAll("_", " ") || normalized;
    return `${city} (${offset})`;
  }

  return normalized;
}
