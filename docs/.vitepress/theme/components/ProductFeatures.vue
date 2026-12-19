<script setup lang="ts">
import { computed } from "vue";
import { useData } from "vitepress";

const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));

interface FeatureItem {
  id: string;
  index: string;
  title: string;
  details: string;
}

const features = computed<FeatureItem[]>(() =>
  isZh.value
    ? [
        {
          id: "deploy",
          index: "01",
          title: "60 秒单文件部署，零中间件负担",
          details:
            "单个轻量二进制自带 Web 控制台与内置存储，无需额外维护 Redis、PostgreSQL 或复杂消息队列。",
        },
        {
          id: "stream",
          index: "02",
          title: "小内存机器也能稳传 GB 级大文件",
          details:
            "全链路采用低内存磁盘直传，动辄数百 MB 或数 GB 的构建包与备份归档也不会引发内存飙升或容器 OOM。",
        },
        {
          id: "snapshot",
          index: "03",
          title: "源文件被覆盖或清理，重试依然不丢数据",
          details:
            "文件入队瞬间即锁定不可变副本，一份文件分发多渠道、经历多次失败重试都互不干扰。",
        },
        {
          id: "links",
          index: "04",
          title: "彻底告别 25 MB 邮箱退信",
          details:
            "大文件自动上传 S3/R2 或生成内置安全下载链接（支持断点续传与有效期），再自动把下载按钮送达邮箱和群聊。",
        },
        {
          id: "security",
          index: "05",
          title: "默认按生产安全标准设防",
          details:
            "严格限制可访问目录、防内网穿透探测、凭据加密存储，并为 CI/CD 提供仅限单条规则的最小权限推送密钥。",
        },
        {
          id: "channels",
          index: "06",
          title: "一套控制台打通 12 种交付渠道",
          details:
            "邮件、飞书、钉钉、Slack、Discord、Telegram、S3 对象存储与 Webhook 统一配置，自带备用渠道自动切换与审计日志。",
        },
      ]
    : [
        {
          id: "deploy",
          index: "01",
          title: "Deploy in 60 seconds, zero infrastructure bloat",
          details:
            "One self-contained binary ships with a built-in Web Console and embedded storage — no Redis, Postgres, or message brokers to babysit.",
        },
        {
          id: "stream",
          index: "02",
          title: "Ship multi-gigabyte files on a tiny VPS",
          details:
            "End-to-end streaming keeps worker memory flat (under 16 MiB) even when delivering huge build bundles, backups, or exports.",
        },
        {
          id: "snapshot",
          index: "03",
          title: "Reliable retries, even if source files vanish",
          details:
            "Watchpost locks an immutable snapshot the moment a file is queued, so folder cleanup or overnight rotations never corrupt retries.",
        },
        {
          id: "links",
          index: "04",
          title: "Never bounce a large attachment again",
          details:
            "Automatically turns oversized files into expiring, resumable download links via S3/R2 or the built-in download vault before alerting your team.",
        },
        {
          id: "security",
          index: "05",
          title: "Safe to self-host in production",
          details:
            "Locked to approved watch folders, shielded against SSRF, encrypted credentials at rest, OIDC login, and rule-scoped API keys for CI/CD.",
        },
        {
          id: "channels",
          index: "06",
          title: "One gateway for 12 delivery destinations",
          details:
            "Email, Slack, Feishu, DingTalk, Discord, Telegram, S3 object storage, and Webhooks with fallback routing, rate limits, and full audit trails.",
        },
      ],
);
</script>

<template>
  <div class="wp-feature-grid">
    <div v-for="item in features" :key="item.id" class="wp-feature-cell">
      <div class="wp-feature-meta" aria-hidden="true">
        <span class="wp-feature-glyph">
          <svg v-if="item.id === 'deploy'" viewBox="0 0 24 24" fill="none">
            <path d="M12 3 4 7.5 12 12l8-4.5L12 3Z" stroke="currentColor" stroke-width="1.65" stroke-linejoin="round" />
            <path d="M4 12.2 12 16.7l8-4.5M4 16.5 12 21l8-4.5" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <svg v-else-if="item.id === 'stream'" viewBox="0 0 24 24" fill="none">
            <path d="M3 8.5c2.2-2 4.3-2 6.5 0s4.3 2 6.5 0 3.5-1.6 5 0" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
            <path d="M3 13.5c2.2-2 4.3-2 6.5 0s4.3 2 6.5 0 3.5-1.6 5 0" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
            <path d="M3 18.5c2.2-2 4.3-2 6.5 0s4.3 2 6.5 0 3.5-1.6 5 0" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
          </svg>
          <svg v-else-if="item.id === 'snapshot'" viewBox="0 0 24 24" fill="none">
            <rect x="4" y="10" width="16" height="11" rx="2" stroke="currentColor" stroke-width="1.65" />
            <path d="M8 10V7a4 4 0 1 1 8 0v3" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
            <circle cx="12" cy="15.5" r="1.4" fill="currentColor" />
          </svg>
          <svg v-else-if="item.id === 'links'" viewBox="0 0 24 24" fill="none">
            <path d="M10 14a4 4 0 0 0 5.66 0l3-3a4 4 0 1 0-5.66-5.66l-1.5 1.5" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
            <path d="M14 10a4 4 0 0 0-5.66 0l-3 3a4 4 0 1 0 5.66 5.66l1.5-1.5" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
          </svg>
          <svg v-else-if="item.id === 'security'" viewBox="0 0 24 24" fill="none">
            <path d="M12 3 5 6v5.5c0 4.6 3 8.3 7 9.5 4-1.2 7-4.9 7-9.5V6l-7-3Z" stroke="currentColor" stroke-width="1.65" stroke-linejoin="round" />
            <path d="m9 12 2 2 4-4" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <svg v-else viewBox="0 0 24 24" fill="none">
            <circle cx="6" cy="12" r="2.4" stroke="currentColor" stroke-width="1.65" />
            <circle cx="18" cy="6" r="2.4" stroke="currentColor" stroke-width="1.65" />
            <circle cx="18" cy="18" r="2.4" stroke="currentColor" stroke-width="1.65" />
            <path d="m8.2 10.9 7.6-3.8M8.2 13.1l7.6 3.8" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" />
          </svg>
        </span>
        <span class="wp-feature-num">{{ item.index }}</span>
      </div>
      <h3>{{ item.title }}</h3>
      <p>{{ item.details }}</p>
    </div>
  </div>
</template>

<style scoped>
.wp-feature-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 1px;
  background: var(--vp-c-divider);
  border: 1px solid var(--vp-c-divider);
  border-radius: 4px;
  overflow: hidden;
  margin-top: 1.5rem;
}

@media (max-width: 959px) {
  .wp-feature-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 639px) {
  .wp-feature-grid {
    grid-template-columns: 1fr;
  }
}

.wp-feature-cell {
  padding: 1.5rem 1.55rem;
  background: var(--vp-c-bg);
}

.wp-feature-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 0.9rem;
}

.wp-feature-glyph {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--vp-c-brand-1);
}

.wp-feature-glyph svg {
  width: 18px;
  height: 18px;
}

.wp-feature-num {
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  color: var(--vp-c-text-3);
  font-variant-numeric: tabular-nums;
}

.wp-feature-cell h3 {
  font-family: var(--vp-font-family-display);
  font-size: 0.95rem;
  font-weight: 600;
  line-height: 1.4;
  letter-spacing: -0.012em;
  color: var(--vp-c-text-1);
  margin: 0 0 0.45rem;
}

.wp-feature-cell p {
  font-size: 0.855rem;
  line-height: 1.68;
  color: var(--vp-c-text-2);
  margin: 0;
}
</style>
