<script setup lang="ts">
import { computed } from "vue";
import { useData, withBase } from "vitepress";

const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));

interface LogoItem {
  name: string;
  light: string;
  dark?: string;
}

interface EcosystemGroup {
  key: string;
  title: string;
  count: string;
  description: string;
  href: string;
  items: LogoItem[];
}

const groups = computed<EcosystemGroup[]>(() => {
  const prefix = isZh.value ? "/zh" : "";
  return isZh.value
    ? [
        {
          key: "email",
          title: "邮件投递",
          count: "5 种驱动",
          description:
            "支持可视化排版与流式附件，超出 25 MB 自动转为安全下载链接卡片，告别邮箱退信。",
          href: `${prefix}/channels/email`,
          items: [
            { name: "SMTP", light: "/icons/integrations/smtp.svg" },
            { name: "Resend", light: "/icons/integrations/resend-light.svg", dark: "/icons/integrations/resend-dark.svg" },
            { name: "SendGrid", light: "/icons/integrations/sendgrid.svg" },
            { name: "Mailgun", light: "/icons/integrations/mailgun.svg" },
            { name: "HTTP Mail", light: "/icons/integrations/http-mail.svg" },
          ],
        },
        {
          key: "im",
          title: "团队群聊与即时通讯",
          count: "5 种驱动",
          description:
            "统一消息工作台实时预览 5 大平台原生卡片，支持一键下载按钮及 Discord / Telegram 附件直传。",
          href: `${prefix}/channels/instant-messaging`,
          items: [
            { name: "Slack", light: "/icons/integrations/slack.svg" },
            { name: "飞书 / Lark", light: "/icons/integrations/feishu.svg" },
            { name: "钉钉", light: "/icons/integrations/dingtalk.svg" },
            { name: "Discord", light: "/icons/integrations/discord.svg" },
            { name: "Telegram", light: "/icons/integrations/telegram.svg" },
          ],
        },
        {
          key: "storage",
          title: "S3 兼容对象存储",
          count: "全云通用",
          description:
            "大文件自动分片上传并生成限时预签名下载链接，完成后自动把链接注入邮件与群通知。",
          href: `${prefix}/channels/object-storage`,
          items: [
            { name: "AWS S3", light: "/icons/integrations/aws-light.svg", dark: "/icons/integrations/aws-dark.svg" },
            { name: "Cloudflare R2", light: "/icons/integrations/cloudflare.svg" },
            { name: "MinIO", light: "/icons/integrations/minio.svg" },
            { name: "Backblaze B2", light: "/icons/integrations/backblaze.svg" },
            { name: "DO Spaces", light: "/icons/integrations/digitalocean.svg" },
          ],
        },
        {
          key: "webhook",
          title: "Webhook 与下游系统",
          count: "4 种载荷模式",
          description:
            "支持标准 JSON、自定义模板、原始文件流与 Multipart 上传，内置 OAuth2 自动续签与 HMAC 签名。",
          href: `${prefix}/channels/webhook`,
          items: [
            { name: "HTTP Webhook", light: "/icons/integrations/webhook.svg" },
            { name: "GitHub Actions", light: "/icons/integrations/github-light.svg", dark: "/icons/integrations/github-dark.svg" },
            { name: "GitLab CI", light: "/icons/integrations/gitlab.svg" },
          ],
        },
      ]
    : [
        {
          key: "email",
          title: "Email Delivery",
          count: "5 drivers",
          description:
            "Visual block & Markdown templates with streaming attachments and automatic download-link fallback above 25 MB.",
          href: `${prefix}/channels/email`,
          items: [
            { name: "SMTP", light: "/icons/integrations/smtp.svg" },
            { name: "Resend", light: "/icons/integrations/resend-light.svg", dark: "/icons/integrations/resend-dark.svg" },
            { name: "SendGrid", light: "/icons/integrations/sendgrid.svg" },
            { name: "Mailgun", light: "/icons/integrations/mailgun.svg" },
            { name: "HTTP Mail", light: "/icons/integrations/http-mail.svg" },
          ],
        },
        {
          key: "im",
          title: "Team Chat & IM",
          count: "5 drivers",
          description:
            "Author once with live 5-platform card previews, native download buttons, and streaming file uploads on Discord & Telegram.",
          href: `${prefix}/channels/instant-messaging`,
          items: [
            { name: "Slack", light: "/icons/integrations/slack.svg" },
            { name: "Feishu / Lark", light: "/icons/integrations/feishu.svg" },
            { name: "DingTalk", light: "/icons/integrations/dingtalk.svg" },
            { name: "Discord", light: "/icons/integrations/discord.svg" },
            { name: "Telegram", light: "/icons/integrations/telegram.svg" },
          ],
        },
        {
          key: "storage",
          title: "S3 Object Storage",
          count: "Any S3 cloud",
          description:
            "Automatic multipart uploads for large files and time-limited presigned URLs injected straight into Stage 2 notifications.",
          href: `${prefix}/channels/object-storage`,
          items: [
            { name: "AWS S3", light: "/icons/integrations/aws-light.svg", dark: "/icons/integrations/aws-dark.svg" },
            { name: "Cloudflare R2", light: "/icons/integrations/cloudflare.svg" },
            { name: "MinIO", light: "/icons/integrations/minio.svg" },
            { name: "Backblaze B2", light: "/icons/integrations/backblaze.svg" },
            { name: "DO Spaces", light: "/icons/integrations/digitalocean.svg" },
          ],
        },
        {
          key: "webhook",
          title: "Webhooks & CI/CD",
          count: "4 payload modes",
          description:
            "Deliver sanitized envelopes, custom JSON, raw binary streams, or multipart forms with Bearer, OAuth2, and HMAC signing.",
          href: `${prefix}/channels/webhook`,
          items: [
            { name: "HTTP Webhook", light: "/icons/integrations/webhook.svg" },
            { name: "GitHub Actions", light: "/icons/integrations/github-light.svg", dark: "/icons/integrations/github-dark.svg" },
            { name: "GitLab CI", light: "/icons/integrations/gitlab.svg" },
          ],
        },
      ];
});

const opsEcosystem: LogoItem[] = [
  { name: "Docker", light: "/icons/integrations/docker.svg" },
  { name: "SQLite", light: "/icons/integrations/sqlite.svg" },
  { name: "Prometheus", light: "/icons/integrations/prometheus.svg" },
  { name: "Grafana", light: "/icons/integrations/grafana.svg" },
  { name: "Keycloak", light: "/icons/integrations/keycloak.svg" },
  { name: "Auth0", light: "/icons/integrations/auth0.svg" },
];
</script>

<template>
  <div class="wp-eco-wrap">
    <div class="wp-eco-grid">
      <a
        v-for="group in groups"
        :key="group.key"
        :href="withBase(group.href)"
        class="wp-eco-cell"
      >
        <div class="wp-eco-cell-head">
          <h3>
            <span>{{ group.title }}</span>
            <span class="wp-eco-arrow" aria-hidden="true">&rarr;</span>
          </h3>
          <span class="wp-eco-count">{{ group.count }}</span>
        </div>
        <p class="wp-eco-desc">{{ group.description }}</p>
        <div class="wp-logo-list">
          <span v-for="item in group.items" :key="item.name" class="wp-logo-item">
            <img
              v-if="item.dark"
              :src="withBase(item.light)"
              :alt="item.name"
              class="wp-only-light"
            />
            <img
              v-if="item.dark"
              :src="withBase(item.dark)"
              :alt="item.name"
              class="wp-only-dark"
            />
            <img v-else :src="withBase(item.light)" :alt="item.name" />
            <span>{{ item.name }}</span>
          </span>
        </div>
      </a>
    </div>

    <div class="wp-ops-strip">
      <span class="wp-ops-label">
        {{ isZh ? "开箱融入现有基础设施" : "Fits straight into your stack" }}
      </span>
      <div class="wp-ops-logos">
        <span v-for="item in opsEcosystem" :key="item.name" class="wp-ops-item">
          <img
            v-if="item.dark"
            :src="withBase(item.light)"
            :alt="item.name"
            class="wp-only-light"
          />
          <img
            v-if="item.dark"
            :src="withBase(item.dark)"
            :alt="item.name"
            class="wp-only-dark"
          />
          <img v-else :src="withBase(item.light)" :alt="item.name" />
          <span>{{ item.name }}</span>
        </span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wp-eco-grid {
  display: grid;
  grid-template-columns: 1fr;
  gap: 1px;
  background: var(--vp-c-divider);
  border: 1px solid var(--vp-c-divider);
  border-radius: 4px;
  overflow: hidden;
  margin-top: 1.25rem;
}

@media (min-width: 720px) {
  .wp-eco-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.wp-eco-cell {
  display: flex;
  flex-direction: column;
  padding: 1.5rem 1.6rem;
  background: var(--vp-c-bg);
  text-decoration: none !important;
  transition: background-color 0.15s ease;
}

.wp-eco-cell:hover {
  background: var(--vp-c-bg-alt);
}

.wp-eco-cell-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 0.75rem;
  margin-bottom: 0.55rem;
}

.wp-eco-cell h3 {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  font-family: var(--vp-font-family-display);
  font-size: 0.98rem;
  font-weight: 600;
  letter-spacing: -0.012em;
  color: var(--vp-c-text-1);
  margin: 0;
}

.wp-eco-arrow {
  font-size: 0.85rem;
  color: var(--vp-c-text-3);
  transition:
    transform 0.15s ease,
    color 0.15s ease;
}

.wp-eco-cell:hover .wp-eco-arrow {
  color: var(--vp-c-brand-1);
  transform: translateX(2px);
}

.wp-eco-count {
  font-family: var(--vp-font-family-mono);
  font-size: 0.71rem;
  font-weight: 500;
  color: var(--vp-c-brand-1);
  flex-shrink: 0;
}

.wp-eco-desc {
  font-size: 0.855rem;
  line-height: 1.65;
  color: var(--vp-c-text-2);
  margin: 0 0 1.15rem;
  flex: 1;
}

.wp-logo-list {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem 1.1rem;
  padding-top: 0.85rem;
  border-top: 1px solid var(--vp-c-divider);
}

.wp-logo-item {
  display: inline-flex;
  align-items: center;
  gap: 0.42rem;
  font-size: 0.78rem;
  font-weight: 500;
  color: var(--vp-c-text-1);
}

.wp-logo-item img {
  width: 15px;
  height: 15px;
  object-fit: contain;
  flex-shrink: 0;
}

.wp-ops-strip {
  margin-top: 1rem;
  padding: 0.85rem 1.25rem;
  border-radius: 4px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-alt);
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 0.85rem;
}

.wp-ops-label {
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  font-weight: 500;
  color: var(--vp-c-text-3);
}

.wp-ops-logos {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem 1.15rem;
}

.wp-ops-item {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.78rem;
  font-weight: 500;
  color: var(--vp-c-text-2);
}

.wp-ops-item img {
  width: 14px;
  height: 14px;
  object-fit: contain;
}
</style>
