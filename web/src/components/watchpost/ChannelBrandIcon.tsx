import awsDarkIcon from "@/assets/icons/channels/aws-dark.svg";
import awsLightIcon from "@/assets/icons/channels/aws-light.svg";
import backblazeIcon from "@/assets/icons/channels/backblaze.svg";
import cloudflareIcon from "@/assets/icons/channels/cloudflare.svg";
import dingtalkIcon from "@/assets/icons/channels/dingtalk.svg";
import discordIcon from "@/assets/icons/channels/discord.svg";
import feishuIcon from "@/assets/icons/channels/feishu.svg";
import httpMailIcon from "@/assets/icons/channels/http-mail.svg";
import mailgunIcon from "@/assets/icons/channels/mailgun.svg";
import minioIcon from "@/assets/icons/channels/minio.svg";
import resendDarkIcon from "@/assets/icons/channels/resend-dark.svg";
import resendLightIcon from "@/assets/icons/channels/resend-light.svg";
import s3Icon from "@/assets/icons/channels/s3.svg";
import sendgridIcon from "@/assets/icons/channels/sendgrid.svg";
import slackIcon from "@/assets/icons/channels/slack.svg";
import smtpIcon from "@/assets/icons/channels/smtp.svg";
import telegramIcon from "@/assets/icons/channels/telegram.svg";
import webhookIcon from "@/assets/icons/channels/webhook.svg";
import { cn } from "@/lib/utils";

interface IconPair {
  light: string;
  dark?: string;
}

const DRIVER_ICONS: Record<string, IconPair> = {
  smtp: { light: smtpIcon },
  resend: { light: resendLightIcon, dark: resendDarkIcon },
  sendgrid: { light: sendgridIcon },
  mailgun: { light: mailgunIcon },
  http_mail: { light: httpMailIcon },
  slack: { light: slackIcon },
  feishu: { light: feishuIcon },
  dingtalk: { light: dingtalkIcon },
  discord: { light: discordIcon },
  telegram: { light: telegramIcon },
  s3: { light: s3Icon },
  webhook: { light: webhookIcon },
  aws: { light: awsLightIcon, dark: awsDarkIcon },
  cloudflare: { light: cloudflareIcon },
  minio: { light: minioIcon },
  backblaze: { light: backblazeIcon },
};

function extractHostname(endpoint: string): string | null {
  try {
    const normalized = endpoint.includes("://") ? endpoint : `https://${endpoint}`;
    return new URL(normalized).hostname.toLowerCase();
  } catch {
    return null;
  }
}

function matchesDomain(host: string, domain: string): boolean {
  return host === domain || host.endsWith(`.${domain}`);
}

function resolveIconPair(driver: string, endpoint?: string): IconPair {
  const key = driver.trim().toLowerCase();
  if (key === "s3" && endpoint) {
    const host = extractHostname(endpoint.trim());
    if (host) {
      if (matchesDomain(host, "r2.cloudflarestorage.com")) {
        return DRIVER_ICONS.cloudflare;
      }
      if (matchesDomain(host, "backblazeb2.com")) {
        return DRIVER_ICONS.backblaze;
      }
      if (host === "minio" || host.startsWith("minio.") || host.includes(".minio.")) {
        return DRIVER_ICONS.minio;
      }
      if (matchesDomain(host, "amazonaws.com")) {
        return DRIVER_ICONS.aws;
      }
    }
  }
  return DRIVER_ICONS[key] ?? DRIVER_ICONS.webhook;
}

const ICON_SIZES = {
  xs: "size-3.5",
  sm: "size-4",
  md: "size-5",
  lg: "size-6",
} as const;

const FRAME_SIZES = {
  xs: "size-5 rounded-md",
  sm: "size-7 rounded-lg",
  md: "size-8 rounded-lg",
  lg: "size-10 rounded-xl",
} as const;

export interface ChannelBrandIconProps {
  driver: string;
  endpoint?: string;
  size?: keyof typeof ICON_SIZES;
  framed?: boolean;
  className?: string;
}

export function ChannelBrandIcon({
  driver,
  endpoint,
  size = "sm",
  framed = false,
  className,
}: ChannelBrandIconProps) {
  const pair = resolveIconPair(driver, endpoint);
  const imgSize = ICON_SIZES[size];

  const graphic = pair.dark ? (
    <>
      <img
        src={pair.light}
        alt=""
        aria-hidden="true"
        className={cn(imgSize, "shrink-0 object-contain dark:hidden")}
      />
      <img
        src={pair.dark}
        alt=""
        aria-hidden="true"
        className={cn(imgSize, "hidden shrink-0 object-contain dark:block")}
      />
    </>
  ) : (
    <img
      src={pair.light}
      alt=""
      aria-hidden="true"
      className={cn(imgSize, "shrink-0 object-contain")}
    />
  );

  if (!framed) {
    return (
      <span className={cn("inline-flex shrink-0 items-center justify-center", className)}>
        {graphic}
      </span>
    );
  }

  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center justify-center border border-border/75 bg-background/80 shadow-xs dark:bg-muted/35",
        FRAME_SIZES[size],
        className,
      )}
    >
      {graphic}
    </span>
  );
}
