<script setup lang="ts">
import { computed } from "vue";
import { useData, withBase } from "vitepress";

const props = defineProps<{
  category: "all" | "email" | "im" | "storage" | "webhook";
}>();

const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));

interface BrandItem {
  name: string;
  zhName?: string;
  light: string;
  dark?: string;
}

const CATALOG: Record<Exclude<typeof props.category, "all">, BrandItem[]> = {
  email: [
    { name: "SMTP", light: "/icons/integrations/smtp.svg" },
    { name: "Resend", light: "/icons/integrations/resend-light.svg", dark: "/icons/integrations/resend-dark.svg" },
    { name: "SendGrid", light: "/icons/integrations/sendgrid.svg" },
    { name: "Mailgun", light: "/icons/integrations/mailgun.svg" },
    { name: "HTTP Mail", light: "/icons/integrations/http-mail.svg" },
  ],
  im: [
    { name: "Slack", light: "/icons/integrations/slack.svg" },
    { name: "Feishu / Lark", zhName: "飞书 / Lark", light: "/icons/integrations/feishu.svg" },
    { name: "DingTalk", zhName: "钉钉", light: "/icons/integrations/dingtalk.svg" },
    { name: "Discord", light: "/icons/integrations/discord.svg" },
    { name: "Telegram", light: "/icons/integrations/telegram.svg" },
  ],
  storage: [
    { name: "AWS S3", light: "/icons/integrations/aws-light.svg", dark: "/icons/integrations/aws-dark.svg" },
    { name: "Cloudflare R2", light: "/icons/integrations/cloudflare.svg" },
    { name: "MinIO", light: "/icons/integrations/minio.svg" },
    { name: "Backblaze B2", light: "/icons/integrations/backblaze.svg" },
    { name: "DigitalOcean Spaces", light: "/icons/integrations/digitalocean.svg" },
  ],
  webhook: [
    { name: "HTTP Webhook", light: "/icons/integrations/webhook.svg" },
    { name: "GitHub Actions", light: "/icons/integrations/github-light.svg", dark: "/icons/integrations/github-dark.svg" },
    { name: "GitLab CI", light: "/icons/integrations/gitlab.svg" },
  ],
};

const items = computed<BrandItem[]>(() => {
  if (props.category === "all") {
    return [
      ...CATALOG.email,
      ...CATALOG.im,
      ...CATALOG.storage.slice(0, 4),
      CATALOG.webhook[0],
    ];
  }
  return CATALOG[props.category];
});
</script>

<template>
  <div class="wp-channel-strip">
    <span v-for="item in items" :key="item.name" class="wp-channel-item">
      <img v-if="item.dark" :src="withBase(item.light)" :alt="item.name" class="wp-only-light" />
      <img v-if="item.dark" :src="withBase(item.dark)" :alt="item.name" class="wp-only-dark" />
      <img v-else :src="withBase(item.light)" :alt="item.name" />
      <span>{{ isZh && item.zhName ? item.zhName : item.name }}</span>
    </span>
  </div>
</template>

<style scoped>
.wp-channel-strip {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.55rem 1.15rem;
  padding: 0.78rem 0;
  margin: 0.9rem 0 1.5rem;
  border-top: 1px solid var(--vp-c-divider);
  border-bottom: 1px solid var(--vp-c-divider);
}

.wp-channel-item {
  display: inline-flex;
  align-items: center;
  gap: 0.42rem;
  font-size: 0.8rem;
  font-weight: 500;
  color: var(--vp-c-text-2);
}

.wp-channel-item img {
  width: 15px;
  height: 15px;
  object-fit: contain;
  flex-shrink: 0;
}
</style>
