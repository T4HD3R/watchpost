import type { SupportedLocale } from "@/i18n";
import { cn } from "@/lib/utils";

export function FlagIcon({ locale, className }: { locale: SupportedLocale; className?: string }) {
  if (locale === "zh-CN") {
    return (
      <svg
        viewBox="0 0 24 18"
        aria-hidden="true"
        className={cn("h-3.5 w-4.5 shrink-0 rounded-[2px] ring-1 ring-black/10", className)}
      >
        <rect width="24" height="18" fill="#DE2910" />
        <polygon
          points="5,2.6 5.65,4.6 7.75,4.6 6.05,5.8 6.7,7.8 5,6.55 3.3,7.8 3.95,5.8 2.25,4.6 4.35,4.6"
          fill="#FFDE00"
        />
        <circle cx="9.6" cy="2.6" r="0.7" fill="#FFDE00" />
        <circle cx="11.2" cy="4.3" r="0.7" fill="#FFDE00" />
        <circle cx="11.2" cy="6.6" r="0.7" fill="#FFDE00" />
        <circle cx="9.6" cy="8.3" r="0.7" fill="#FFDE00" />
      </svg>
    );
  }

  return (
    <svg
      viewBox="0 0 24 18"
      aria-hidden="true"
      className={cn("h-3.5 w-4.5 shrink-0 rounded-[2px] ring-1 ring-black/10", className)}
    >
      <rect width="24" height="18" fill="#FFFFFF" />
      <rect y="0" width="24" height="1.5" fill="#B22234" />
      <rect y="3" width="24" height="1.5" fill="#B22234" />
      <rect y="6" width="24" height="1.5" fill="#B22234" />
      <rect y="9" width="24" height="1.5" fill="#B22234" />
      <rect y="12" width="24" height="1.5" fill="#B22234" />
      <rect y="15" width="24" height="1.5" fill="#B22234" />
      <rect width="10.5" height="9.6" fill="#3C3B6E" />
      <g fill="#FFFFFF">
        <circle cx="2.2" cy="2.1" r="0.6" />
        <circle cx="5.2" cy="2.1" r="0.6" />
        <circle cx="8.2" cy="2.1" r="0.6" />
        <circle cx="3.7" cy="4.1" r="0.6" />
        <circle cx="6.7" cy="4.1" r="0.6" />
        <circle cx="2.2" cy="6.1" r="0.6" />
        <circle cx="5.2" cy="6.1" r="0.6" />
        <circle cx="8.2" cy="6.1" r="0.6" />
        <circle cx="3.7" cy="8.0" r="0.6" />
        <circle cx="6.7" cy="8.0" r="0.6" />
      </g>
    </svg>
  );
}
