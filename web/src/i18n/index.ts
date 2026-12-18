import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import en from "./locales/en.json";
import zhCN from "./locales/zh-CN.json";

const LANG_STORAGE_KEY = "watchpost-locale";

export type SupportedLocale = "en" | "zh-CN";

function resolveInitialLocale(): SupportedLocale {
  try {
    const saved = localStorage.getItem(LANG_STORAGE_KEY);
    if (saved === "en" || saved === "zh-CN") {
      return saved;
    }
  } catch {
    // Ignore storage access failures.
  }
  return "en";
}

function syncDocumentLang(lang: string): void {
  if (typeof document !== "undefined") {
    document.documentElement.lang = lang;
  }
}

const initialLng = resolveInitialLocale();

void i18n.use(initReactI18next).init({
  resources: {
    en: { translation: en },
    "zh-CN": { translation: zhCN },
  },
  lng: initialLng,
  fallbackLng: "en",
  interpolation: {
    escapeValue: false,
  },
});

syncDocumentLang(initialLng);

i18n.on("languageChanged", (lng) => {
  syncDocumentLang(lng);
  try {
    localStorage.setItem(LANG_STORAGE_KEY, lng);
  } catch {
    // Ignore storage access failures.
  }
});

export function setAppLocale(locale: SupportedLocale): void {
  void i18n.changeLanguage(locale);
}

const GENERIC_DETAIL_RE =
  /^(validation failed|unprocessable entity|bad request|internal server error|request failed \(\d+\)|ERR_[A-Z0-9_]+)$/i;

const DETAIL_BEARING_CODES = new Set([
  "ERR_VALIDATION",
  "ERR_CHANNEL_CONFIG",
  "ERR_TEMPLATE_SYNTAX",
]);

const RUNTIME_DETAIL_CODES = new Set([
  "ERR_DELIVERY_TRANSIENT",
  "ERR_DELIVERY_PERMANENT",
  "ERR_OIDC_FAILED",
  "ERR_SSRF_BLOCKED",
  "ERR_PATH_OUTSIDE_SANDBOX",
  "ERR_ATTACHMENT_MISSING",
  "ERR_ATTACHMENT_TOO_LARGE",
  "ERR_ATTACHMENT_EXPIRED",
  "ERR_CONFLICT",
]);

const SIMPLE_REQUIRED_RE =
  /^(?:is required|cannot be empty|must not be empty|required|must be non-empty)$/i;
const SIMPLE_FIELD_REQUIRED_RE =
  /^(?:[a-z][a-z0-9_.\s-]{0,36}\s+)?(?:is required|cannot be empty|must not be empty)$/i;
const SIMPLE_DUPLICATE_RE = /^(?:already exists|duplicate|already in use|must be unique)$/i;
const SIMPLE_FIELD_DUPLICATE_RE =
  /^(?:[a-z][a-z0-9_.\s-]{0,36}\s+)?(?:already exists|already in use|must be unique)$/i;
const SIMPLE_INVALID_RE = /^(?:is invalid|invalid|invalid format|invalid value|malformed)$/i;
const SIMPLE_TOO_SHORT_RE = /^(?:too short|is too short|expected length >= \d+|must be >= \d+)$/i;
const SIMPLE_TOO_LONG_RE = /^(?:too long|is too long|expected length <= \d+|must be <= \d+)$/i;
const MULTI_CLAUSE_RE = /\b(?:and|or|either|at least|for|with|must start|must be|expected)\b/i;

function resolveFieldLabel(field: string): string {
  const key = `errors.fields.${field}`;
  if (i18n.exists(key)) {
    return i18n.t(key);
  }
  return field;
}

function appendMissingParamContext(detail: string, params?: Record<string, unknown>): string {
  if (!params) return detail;
  const diagnosticKeys = ["timezone", "pattern", "cron_expression", "driver"] as const;
  for (const key of diagnosticKeys) {
    const val = params[key];
    if (typeof val === "string") {
      const trimmed = val.trim();
      if (trimmed && !detail.includes(trimmed)) {
        return `${detail} (${trimmed})`;
      }
    }
  }
  return detail;
}

function localizeValidationDetail(
  detail: string,
  hasFieldLabel: boolean,
  params?: Record<string, unknown>,
): string {
  const enriched = appendMissingParamContext(detail, params);
  if (!i18n.language.startsWith("zh")) {
    return enriched;
  }
  const trimmed = enriched.trim();

  // Only replace plain single-field phrases; keep concrete backend diagnostics intact.
  if (SIMPLE_REQUIRED_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.required");
  }
  if (hasFieldLabel && SIMPLE_FIELD_REQUIRED_RE.test(trimmed) && !MULTI_CLAUSE_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.required");
  }
  if (SIMPLE_DUPLICATE_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.duplicate");
  }
  if (hasFieldLabel && SIMPLE_FIELD_DUPLICATE_RE.test(trimmed) && !MULTI_CLAUSE_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.duplicate");
  }
  if (SIMPLE_INVALID_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.invalid");
  }
  if (SIMPLE_TOO_SHORT_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.tooShort");
  }
  if (SIMPLE_TOO_LONG_RE.test(trimmed)) {
    return i18n.t("errors.validationReasons.tooLong");
  }
  return trimmed;
}

function stripTrailingSentencePunctuation(text: string): string {
  return text.replace(/[.。]+$/, "");
}

export function translateErrorCode(
  code: string | undefined,
  fallbackMessage: string | undefined,
  params?: Record<string, unknown>,
): string {
  const trimmedDetail = fallbackMessage?.trim() ?? "";
  const hasConcreteDetail =
    trimmedDetail.length > 0 && trimmedDetail !== code && !GENERIC_DETAIL_RE.test(trimmedDetail);

  const rawField =
    params && typeof params.field === "string" && params.field.trim()
      ? params.field.trim()
      : undefined;
  const fieldLabel = rawField ? resolveFieldLabel(rawField) : undefined;
  const sep = i18n.language.startsWith("zh") ? "：" : ": ";

  if (code && DETAIL_BEARING_CODES.has(code) && (hasConcreteDetail || fieldLabel)) {
    const detail = hasConcreteDetail
      ? localizeValidationDetail(trimmedDetail, Boolean(fieldLabel), params)
      : i18n.exists(`errors.${code}`)
        ? i18n.t(`errors.${code}`, params ?? {})
        : i18n.t("errors.ERR_VALIDATION");
    if (fieldLabel) {
      return `${fieldLabel}${sep}${detail}`;
    }
    return detail;
  }

  if (code) {
    const key = `errors.${code}`;
    if (i18n.exists(key)) {
      const translated = i18n.t(key, params ?? {});
      if (
        RUNTIME_DETAIL_CODES.has(code) &&
        hasConcreteDetail &&
        trimmedDetail.toLowerCase() !== translated.toLowerCase()
      ) {
        const combined = `${stripTrailingSentencePunctuation(translated)}${sep}${trimmedDetail}`;
        return fieldLabel ? `${fieldLabel}${sep}${combined}` : combined;
      }
      return fieldLabel ? `${fieldLabel}${sep}${translated}` : translated;
    }
  }
  if (fieldLabel && trimmedDetail) {
    return `${fieldLabel}${sep}${localizeValidationDetail(trimmedDetail, true, params)}`;
  }
  return trimmedDetail
    ? localizeValidationDetail(trimmedDetail, false, params)
    : i18n.t("errors.ERR_INTERNAL");
}

export default i18n;
