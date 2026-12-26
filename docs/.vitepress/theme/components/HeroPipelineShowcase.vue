<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue";
import { useData, withBase } from "vitepress";

const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));

interface DestinationItem {
  id: string;
  label: string;
  detail: string;
  latency: string;
  iconLight: string;
  iconDark?: string;
}

interface Scenario {
  id: string;
  tab: string;
  triggerBadge: string;
  fileName: string;
  fileMeta: string;
  stageTag: string;
  destinations: DestinationItem[];
}

const scenarios = computed<Scenario[]>(() =>
  isZh.value
    ? [
        {
          id: "report",
          tab: "每日报表",
          triggerBadge: "定时采集 · 08:00",
          fileName: "daily-revenue-2026-12-19.pdf",
          fileMeta: "4.8 MB · 时效校验通过",
          stageTag: "锁定快照 · 自动签发 7 天下载链接",
          destinations: [
            {
              id: "resend",
              label: "管理层邮件",
              detail: "finance@company.com · 附 PDF",
              latency: "180ms",
              iconLight: "/icons/integrations/resend-light.svg",
              iconDark: "/icons/integrations/resend-dark.svg",
            },
            {
              id: "feishu",
              label: "飞书运营群",
              detail: "原生卡片 · 含一键下载按钮",
              latency: "142ms",
              iconLight: "/icons/integrations/feishu.svg",
            },
            {
              id: "r2",
              label: "Cloudflare R2",
              detail: "finance/2026/12/ 归档完成",
              latency: "310ms",
              iconLight: "/icons/integrations/cloudflare.svg",
            },
          ],
        },
        {
          id: "cicd",
          tab: "CI/CD 制品",
          triggerBadge: "HTTP 流式推送",
          fileName: "release-v2.4.0-linux-amd64.tar.gz",
          fileMeta: "380 MB · 恒定低内存直传",
          stageTag: "先传对象存储 · 再自动注入链接发群",
          destinations: [
            {
              id: "r2",
              label: "Cloudflare R2",
              detail: "分片直传完成 · 已生成签名链接",
              latency: "1.4s",
              iconLight: "/icons/integrations/cloudflare.svg",
            },
            {
              id: "slack",
              label: "Slack #releases",
              detail: "Block Kit 卡片 · 一键下载",
              latency: "165ms",
              iconLight: "/icons/integrations/slack.svg",
            },
            {
              id: "discord",
              label: "Discord #builds",
              detail: "Rich Embed 发布通知",
              latency: "190ms",
              iconLight: "/icons/integrations/discord.svg",
            },
          ],
        },
        {
          id: "archive",
          tab: "大文件备份",
          triggerBadge: "目录监听 · 落盘防抖",
          fileName: "nightly-warehouse-dump.tar.zst",
          fileMeta: "1.4 GB · 突破 25 MB 附件限制",
          stageTag: "自动降级为可断点续传的安全下载链接",
          destinations: [
            {
              id: "aws",
              label: "AWS S3 归档",
              detail: "分片上传完成 · 7 天有效链接",
              latency: "3.2s",
              iconLight: "/icons/integrations/aws-light.svg",
              iconDark: "/icons/integrations/aws-dark.svg",
            },
            {
              id: "dingtalk",
              label: "钉钉值班群",
              detail: "ActionCard · 附下载与校验和",
              latency: "154ms",
              iconLight: "/icons/integrations/dingtalk.svg",
            },
            {
              id: "webhook",
              label: "内部 ERP Webhook",
              detail: "HMAC-SHA256 签名回调",
              latency: "96ms",
              iconLight: "/icons/integrations/webhook.svg",
            },
          ],
        },
      ]
    : [
        {
          id: "report",
          tab: "Nightly Report",
          triggerBadge: "Schedule · 08:00",
          fileName: "daily-revenue-2026-12-19.pdf",
          fileMeta: "4.8 MB · Freshness verified",
          stageTag: "Snapshot locked · 7-day download link ready",
          destinations: [
            {
              id: "resend",
              label: "Executive Email",
              detail: "finance@company.com · PDF attached",
              latency: "180ms",
              iconLight: "/icons/integrations/resend-light.svg",
              iconDark: "/icons/integrations/resend-dark.svg",
            },
            {
              id: "feishu",
              label: "Feishu Ops Group",
              detail: "Native card · Download button",
              latency: "142ms",
              iconLight: "/icons/integrations/feishu.svg",
            },
            {
              id: "r2",
              label: "Cloudflare R2",
              detail: "Archived to finance/2026/12/",
              latency: "310ms",
              iconLight: "/icons/integrations/cloudflare.svg",
            },
          ],
        },
        {
          id: "cicd",
          tab: "CI/CD Artifact",
          triggerBadge: "HTTP Stream Push",
          fileName: "release-v2.4.0-linux-amd64.tar.gz",
          fileMeta: "380 MB · Streamed directly from disk",
          stageTag: "Upload to storage first · Inject link into alerts",
          destinations: [
            {
              id: "r2",
              label: "Cloudflare R2",
              detail: "Multipart upload · Presigned URL",
              latency: "1.4s",
              iconLight: "/icons/integrations/cloudflare.svg",
            },
            {
              id: "slack",
              label: "Slack #releases",
              detail: "Block Kit card · Direct download",
              latency: "165ms",
              iconLight: "/icons/integrations/slack.svg",
            },
            {
              id: "discord",
              label: "Discord #builds",
              detail: "Rich Embed release announcement",
              latency: "190ms",
              iconLight: "/icons/integrations/discord.svg",
            },
          ],
        },
        {
          id: "archive",
          tab: "Large Backup",
          triggerBadge: "Watch Folder · Settled",
          fileName: "nightly-warehouse-dump.tar.zst",
          fileMeta: "1.4 GB · Auto link fallback (>25 MB)",
          stageTag: "Resumable expiring download link minted",
          destinations: [
            {
              id: "aws",
              label: "AWS S3 Archive",
              detail: "Multipart upload · 7d signed link",
              latency: "3.2s",
              iconLight: "/icons/integrations/aws-light.svg",
              iconDark: "/icons/integrations/aws-dark.svg",
            },
            {
              id: "dingtalk",
              label: "DingTalk On-Call",
              detail: "ActionCard · Link + SHA-256",
              latency: "154ms",
              iconLight: "/icons/integrations/dingtalk.svg",
            },
            {
              id: "webhook",
              label: "ERP Webhook",
              detail: "HMAC-SHA256 signed callback",
              latency: "96ms",
              iconLight: "/icons/integrations/webhook.svg",
            },
          ],
        },
      ],
);

const activeIndex = ref(0);
const paused = ref(false);
let timer: ReturnType<typeof setInterval> | null = null;

const activeScenario = computed(() => scenarios.value[activeIndex.value] ?? scenarios.value[0]);

function selectScenario(idx: number) {
  activeIndex.value = idx;
  paused.value = true;
}

function onTabKeydown(event: KeyboardEvent, idx: number) {
  const len = scenarios.value.length;
  let next = idx;
  if (event.key === "ArrowRight") next = (idx + 1) % len;
  else if (event.key === "ArrowLeft") next = (idx - 1 + len) % len;
  else if (event.key === "Home") next = 0;
  else if (event.key === "End") next = len - 1;
  else return;
  event.preventDefault();
  selectScenario(next);
  const el = document.getElementById(`wp-hero-tab-${scenarios.value[next].id}`);
  el?.focus();
}

const brandMarkLight = withBase("/brand/watchpost-mark.svg");
const brandMarkDark = withBase("/brand/watchpost-mark-dark.svg");

onMounted(() => {
  const prefersReduced =
    typeof window !== "undefined" &&
    window.matchMedia &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (prefersReduced) return;

  timer = setInterval(() => {
    if (!paused.value) {
      activeIndex.value = (activeIndex.value + 1) % scenarios.value.length;
    }
  }, 5500);
});

onUnmounted(() => {
  if (timer) clearInterval(timer);
});
</script>

<template>
  <div
    class="wp-trace-frame"
    @mouseenter="paused = true"
    @mouseleave="paused = false"
    @focusin="paused = true"
    @focusout="paused = false"
  >
    <div class="wp-trace-header">
      <div
        class="wp-trace-tabs"
        role="tablist"
        :aria-label="isZh ? '典型交付场景' : 'Delivery scenarios'"
      >
        <button
          v-for="(sc, idx) in scenarios"
          :id="`wp-hero-tab-${sc.id}`"
          :key="sc.id"
          type="button"
          role="tab"
          :aria-selected="activeIndex === idx"
          aria-controls="wp-hero-panel"
          :tabindex="activeIndex === idx ? 0 : -1"
          :class="['wp-trace-tab', { active: activeIndex === idx }]"
          @click="selectScenario(idx)"
          @keydown="onTabKeydown($event, idx)"
        >
          {{ sc.tab }}
        </button>
      </div>
      <span class="wp-trace-label">{{ isZh ? "示例追踪" : "Example trace" }}</span>
    </div>

    <div
      id="wp-hero-panel"
      class="wp-trace-body"
      role="tabpanel"
      :aria-labelledby="`wp-hero-tab-${activeScenario.id}`"
    >
      <!-- Band 1: Source File -->
      <div class="wp-trace-source">
        <div class="wp-trace-meta-row">
          <span class="wp-trigger-meta">{{ activeScenario.triggerBadge }}</span>
          <span class="wp-captured-tag">{{ isZh ? "已捕获" : "Captured" }}</span>
        </div>
        <div class="wp-file-row">
          <svg class="wp-file-glyph" viewBox="0 0 18 18" fill="none" aria-hidden="true">
            <path
              d="M4.75 2.5h5.25L14 6.5v9a.75.75 0 0 1-.75.75h-8.5A.75.75 0 0 1 4 15.5V3.25a.75.75 0 0 1 .75-.75Z"
              stroke="currentColor"
              stroke-width="1.35"
              stroke-linejoin="round"
            />
            <path
              d="M10 2.5V6.5h4"
              stroke="currentColor"
              stroke-width="1.35"
              stroke-linejoin="round"
            />
          </svg>
          <div class="wp-file-info">
            <div class="wp-file-name">{{ activeScenario.fileName }}</div>
            <div class="wp-file-sub">{{ activeScenario.fileMeta }}</div>
          </div>
        </div>
      </div>

      <!-- Band 2: Watchpost Pipeline Stage -->
      <div class="wp-trace-stage">
        <img :src="brandMarkLight" alt="Watchpost" class="wp-stage-mark wp-only-light" />
        <img :src="brandMarkDark" alt="Watchpost" class="wp-stage-mark wp-only-dark" />
        <span class="wp-stage-name">Watchpost</span>
        <span class="wp-stage-sep" aria-hidden="true">/</span>
        <span class="wp-stage-note">{{ activeScenario.stageTag }}</span>
      </div>

      <!-- Band 3: Fan-out Destinations -->
      <div class="wp-trace-dests">
        <div
          v-for="dest in activeScenario.destinations"
          :key="`${activeScenario.id}-${dest.id}`"
          class="wp-dest-row"
        >
          <span class="wp-dest-logo">
            <img
              v-if="dest.iconDark"
              :src="withBase(dest.iconLight)"
              :alt="dest.label"
              class="wp-only-light"
            />
            <img
              v-if="dest.iconDark"
              :src="withBase(dest.iconDark)"
              :alt="dest.label"
              class="wp-only-dark"
            />
            <img v-else :src="withBase(dest.iconLight)" :alt="dest.label" />
          </span>
          <div class="wp-dest-info">
            <div class="wp-dest-title">{{ dest.label }}</div>
            <div class="wp-dest-detail">{{ dest.detail }}</div>
          </div>
          <div class="wp-dest-status">
            <span class="wp-status-ok">{{ isZh ? "已送达" : "Delivered" }}</span>
            <span class="wp-status-ms">{{ dest.latency }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wp-trace-frame {
  width: 100%;
  max-width: 530px;
  border-radius: 4px;
  border: 1px solid var(--vp-c-border);
  background: var(--vp-c-bg);
  overflow: hidden;
  text-align: left;
}

.wp-trace-header {
  display: flex;
  align-items: stretch;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0 1rem 0 0.75rem;
  border-bottom: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-alt);
}

.wp-trace-tabs {
  display: flex;
  align-items: stretch;
  gap: 0.25rem;
  min-width: 0;
}

.wp-trace-tab {
  position: relative;
  border: none;
  background: transparent;
  color: var(--vp-c-text-3);
  font-size: 0.78rem;
  font-weight: 500;
  padding: 0.68rem 0.65rem;
  cursor: pointer;
  line-height: 1.2;
  white-space: nowrap;
  transition: color 0.15s ease;
}

.wp-trace-tab:hover {
  color: var(--vp-c-text-1);
}

.wp-trace-tab.active {
  color: var(--vp-c-text-1);
}

.wp-trace-tab.active::after {
  content: "";
  position: absolute;
  left: 0.45rem;
  right: 0.45rem;
  bottom: -1px;
  height: 2px;
  background: var(--vp-c-brand-1);
}

.wp-trace-label {
  display: inline-flex;
  align-items: center;
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  font-weight: 500;
  color: var(--vp-c-text-3);
  letter-spacing: 0.04em;
  flex-shrink: 0;
}

.wp-trace-source {
  padding: 0.95rem 1.1rem;
  border-bottom: 1px solid var(--vp-c-divider);
}

.wp-trace-meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  margin-bottom: 0.55rem;
}

.wp-trigger-meta {
  font-family: var(--vp-font-family-mono);
  font-size: 0.71rem;
  font-weight: 500;
  color: var(--vp-c-brand-1);
}

.wp-captured-tag {
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  font-weight: 500;
  color: var(--vp-c-text-3);
  letter-spacing: 0.03em;
}

.wp-file-row {
  display: flex;
  align-items: flex-start;
  gap: 0.65rem;
}

.wp-file-glyph {
  width: 18px;
  height: 18px;
  color: var(--vp-c-text-3);
  margin-top: 2px;
  flex-shrink: 0;
}

.wp-file-info {
  min-width: 0;
}

.wp-file-name {
  font-family: var(--vp-font-family-mono);
  font-size: 0.8125rem;
  font-weight: 500;
  color: var(--vp-c-text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wp-file-sub {
  font-size: 0.75rem;
  color: var(--vp-c-text-3);
  margin-top: 2px;
}

.wp-trace-stage {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  padding: 0.6rem 1.1rem;
  background: var(--vp-c-bg-alt);
  border-bottom: 1px solid var(--vp-c-divider);
  min-width: 0;
}

.wp-stage-mark {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}

.wp-stage-name {
  font-size: 0.75rem;
  font-weight: 600;
  color: var(--vp-c-text-1);
  flex-shrink: 0;
}

.wp-stage-sep {
  color: var(--vp-c-text-3);
  font-size: 0.75rem;
  opacity: 0.6;
}

.wp-stage-note {
  font-size: 0.74rem;
  color: var(--vp-c-text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wp-trace-dests {
  display: flex;
  flex-direction: column;
}

.wp-dest-row {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 0.72rem 1.1rem;
  border-bottom: 1px solid var(--vp-c-divider);
  transition: background-color 0.12s ease;
}

.wp-dest-row:last-child {
  border-bottom: none;
}

.wp-dest-row:hover {
  background: var(--vp-c-bg-alt);
}

.wp-dest-logo {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  flex-shrink: 0;
}

.wp-dest-logo img {
  width: 17px;
  height: 17px;
  object-fit: contain;
}

.wp-dest-info {
  flex: 1;
  min-width: 0;
}

.wp-dest-title {
  font-size: 0.8125rem;
  font-weight: 500;
  color: var(--vp-c-text-1);
  line-height: 1.3;
}

.wp-dest-detail {
  font-size: 0.74rem;
  color: var(--vp-c-text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  margin-top: 1px;
}

.wp-dest-status {
  display: flex;
  align-items: baseline;
  gap: 0.55rem;
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
}

.wp-status-ok {
  font-size: 0.72rem;
  font-weight: 500;
  color: var(--vp-c-brand-1);
}

.wp-status-ms {
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  color: var(--vp-c-text-3);
  min-width: 3.1rem;
  text-align: right;
}

@media (max-width: 639px) {
  .wp-trace-label {
    display: none;
  }

  .wp-trace-header {
    padding: 0 0.5rem;
  }

  .wp-trace-tabs {
    width: 100%;
    justify-content: space-between;
  }

  .wp-trace-tab {
    flex: 1;
    text-align: center;
    padding: 0.65rem 0.35rem;
  }

  .wp-dest-status {
    flex-direction: column;
    align-items: flex-end;
    gap: 1px;
  }
}
</style>
