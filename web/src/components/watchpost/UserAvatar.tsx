import { useState } from "react";
import { cn } from "@/lib/utils";

export interface UserAvatarProps {
  name?: string | null;
  avatarUrl?: string | null;
  size?: "xs" | "sm" | "md" | "lg";
  className?: string;
}

const SIZE_MAP: Record<NonNullable<UserAvatarProps["size"]>, string> = {
  xs: "size-5 text-[10px]",
  sm: "size-6 text-xs",
  md: "size-8 text-sm",
  lg: "size-14 text-lg",
};

function initialsFrom(name?: string | null): string {
  const trimmed = (name ?? "").trim();
  if (!trimmed) return "W";
  const parts = trimmed.split(/\s+/);
  if (parts.length >= 2) {
    return `${parts[0][0] ?? ""}${parts[1][0] ?? ""}`.toUpperCase();
  }
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase();
}

export function UserAvatar({ name, avatarUrl, size = "sm", className }: UserAvatarProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const src = avatarUrl?.trim() || "";
  const showImage = Boolean(src) && failedSrc !== src;

  if (showImage) {
    return (
      <img
        src={src}
        alt={name || "User avatar"}
        onError={() => setFailedSrc(src)}
        className={cn(
          "shrink-0 rounded-md object-cover ring-1 ring-border",
          SIZE_MAP[size],
          className,
        )}
      />
    );
  }

  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-flex shrink-0 items-center justify-center rounded-md bg-primary/14 font-semibold text-primary",
        SIZE_MAP[size],
        className,
      )}
    >
      {initialsFrom(name)}
    </span>
  );
}
