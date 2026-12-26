<script setup lang="ts">
import { computed, ref } from "vue";
import { useData, withBase } from "vitepress";

const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));

interface ShowcaseTab {
  id: "dashboard" | "channels" | "studio" | "deliveries" | "shares" | "agent" | "portal";
  label: string;
  caption: string;
  urlPath: string;
}

const tabs = computed<ShowcaseTab[]>(() =>
  isZh.value
    ? [
        {
          id: "dashboard",
          label: "实时总览仪表盘",
          caption: "一眼掌握投递成功率、7 日趋势、队列状态与最新落盘文件动态，无需外挂监控面板。",
          urlPath: "/dashboard",
        },
        {
          id: "channels",
          label: "12 渠道与健康度",
          caption:
            "集中管理邮件、飞书、钉钉、Slack、Discord、Telegram、S3 与 Webhook，一键连通性测试与限流。",
          urlPath: "/channels",
        },
        {
          id: "studio",
          label: "5 平台消息工作台",
          caption:
            "一份模板实时预览 Slack、飞书、钉钉、Discord、Telegram 原生卡片与下载按钮，零手写 JSON。",
          urlPath: "/templates",
        },
        {
          id: "deliveries",
          label: "投递审计与回溯",
          caption:
            "按规则、渠道与状态精准检索每一次投递，查看尝试明细、失败原因并支持一键安全重试。",
          urlPath: "/deliveries",
        },
        {
          id: "shares",
          label: "交付链接",
          caption: "按状态查找、延期或撤回链接，无需保存收件人的访问凭证。",
          urlPath: "/shares",
        },
        {
          id: "agent",
          label: "AI 与 CLI",
          caption: "先验证只读接入，然后为具体规则授权。配置文件不含凭证。",
          urlPath: "/settings",
        },
        {
          id: "portal",
          label: "收件人交付页",
          caption: "收件人可逐个下载文件、获取整包或检查校验和，无须进入控制台。",
          urlPath: "/share/…",
        },
      ]
    : [
        {
          id: "dashboard",
          label: "Live Dashboard",
          caption:
            "Track delivery health, 7-day volume curves, active rules, and recent file activity in one built-in console.",
          urlPath: "/dashboard",
        },
        {
          id: "channels",
          label: "12 Channels & Health",
          caption:
            "Manage Email, Slack, Feishu, DingTalk, Discord, Telegram, S3/R2, and Webhooks with live tests and rate limits.",
          urlPath: "/channels",
        },
        {
          id: "studio",
          label: "5-Platform Format Studio",
          caption:
            "Author one structured card or Markdown template and preview native output across 5 chat platforms live.",
          urlPath: "/templates",
        },
        {
          id: "deliveries",
          label: "Delivery Audit Trail",
          caption:
            "Inspect every delivery attempt, filter by rule or channel driver, review failures, and trigger safe retries.",
          urlPath: "/deliveries",
        },
        {
          id: "shares",
          label: "Shared links",
          caption:
            "Review access, extend a deadline or revoke a link without retaining its bearer URL.",
          urlPath: "/shares",
        },
        {
          id: "agent",
          label: "AI & CLI",
          caption:
            "Start with read-only diagnostics and grant a client access to one rule. Keep credentials out of project files.",
          urlPath: "/settings",
        },
        {
          id: "portal",
          label: "Recipient portal",
          caption:
            "Download individual files or a ZIP and verify checksums without signing into the console.",
          urlPath: "/share/…",
        },
      ],
);

const activeId = ref<ShowcaseTab["id"]>("dashboard");
const activeTab = computed(() => tabs.value.find((t) => t.id === activeId.value) ?? tabs.value[0]);

function onTabKeydown(event: KeyboardEvent, idx: number) {
  const list = tabs.value;
  let next = idx;
  if (event.key === "ArrowRight") next = (idx + 1) % list.length;
  else if (event.key === "ArrowLeft") next = (idx - 1 + list.length) % list.length;
  else if (event.key === "Home") next = 0;
  else if (event.key === "End") next = list.length - 1;
  else return;
  event.preventDefault();
  activeId.value = list[next].id;
  const el = document.getElementById(`wp-console-tab-${list[next].id}`);
  el?.focus();
}

const lightSrc = computed(() => {
  const loc = isZh.value ? "zh" : "en";
  return withBase(`/screenshots/${activeId.value}-${loc}-light.webp`);
});

const darkSrc = computed(() => {
  const loc = isZh.value ? "zh" : "en";
  return withBase(`/screenshots/${activeId.value}-${loc}-dark.webp`);
});
</script>

<template>
  <div class="wp-console-showcase">
    <div
      class="wp-console-tabs"
      role="tablist"
      :aria-label="isZh ? '控制台界面预览' : 'Web Console preview tabs'"
    >
      <button
        v-for="(tab, idx) in tabs"
        :id="`wp-console-tab-${tab.id}`"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="activeId === tab.id"
        aria-controls="wp-console-panel"
        :tabindex="activeId === tab.id ? 0 : -1"
        :class="['wp-console-tab', { active: activeId === tab.id }]"
        @click="activeId = tab.id"
        @keydown="onTabKeydown($event, idx)"
      >
        {{ tab.label }}
      </button>
    </div>

    <div id="wp-console-panel" role="tabpanel" :aria-labelledby="`wp-console-tab-${activeTab.id}`">
      <p class="wp-console-caption">{{ activeTab.caption }}</p>

      <div class="wp-console-frame">
        <div class="wp-console-bar">
          <span class="wp-console-route">{{ activeTab.urlPath }}</span>
          <span class="wp-console-mode">
            <span class="wp-only-light">{{ isZh ? "浅色视图" : "Light theme" }}</span>
            <span class="wp-only-dark">{{ isZh ? "深色视图" : "Dark theme" }}</span>
          </span>
        </div>
        <div class="wp-console-viewport">
          <img
            :key="lightSrc"
            :src="lightSrc"
            :alt="activeTab.label"
            class="wp-only-light"
            decoding="sync"
          />
          <img
            :key="darkSrc"
            :src="darkSrc"
            :alt="activeTab.label"
            class="wp-only-dark"
            decoding="sync"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wp-console-showcase {
  margin-top: 1.25rem;
}

.wp-console-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem;
  border-bottom: 1px solid var(--vp-c-divider);
}

.wp-console-tab {
  position: relative;
  border: none;
  background: transparent;
  color: var(--vp-c-text-3);
  font-size: 0.85rem;
  font-weight: 500;
  padding: 0.62rem 0.9rem 0.68rem;
  cursor: pointer;
  line-height: 1.25;
  transition: color 0.15s ease;
}

.wp-console-tab:first-child {
  padding-left: 0;
}

.wp-console-tab:hover {
  color: var(--vp-c-text-1);
}

.wp-console-tab.active {
  color: var(--vp-c-text-1);
}

.wp-console-tab.active::after {
  content: "";
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  background: var(--vp-c-brand-1);
}

.wp-console-tab:first-child.active::after {
  left: 0;
}

.wp-console-caption {
  margin: 0.95rem 0 1.2rem;
  font-size: 0.9rem;
  line-height: 1.65;
  color: var(--vp-c-text-2);
  max-width: 48rem;
}

.wp-console-frame {
  border-radius: 4px;
  border: 1px solid var(--vp-c-border);
  background: var(--vp-c-bg);
  overflow: hidden;
}

.wp-console-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0.5rem 0.9rem;
  border-bottom: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-alt);
}

.wp-console-route {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--vp-c-text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wp-console-mode {
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  color: var(--vp-c-text-2);
  opacity: 0.85;
  flex-shrink: 0;
}

.wp-console-viewport {
  aspect-ratio: 1440 / 860;
  background: var(--vp-c-bg);
  overflow: hidden;
}

.wp-console-viewport img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: top left;
}
</style>
