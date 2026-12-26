<script setup lang="ts">
import { computed, ref } from "vue";
import { useData, withBase } from "vitepress";

const { page, frontmatter, theme, lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));
const copied = ref<"" | "markdown" | "prompt">("");
let timer: ReturnType<typeof setTimeout> | undefined;

interface SidebarItem {
  text?: string;
  link?: string;
  items?: SidebarItem[];
}

function normalizePath(path: string): string {
  return (
    path
      .replace(/\.md$/, "")
      .replace(/\/index$/, "")
      .replace(/\/+$/, "") || "/"
  );
}

const sectionLabel = computed(() => {
  if (frontmatter.value.layout === "home" || page.value.isNotFound) return "";
  const sidebar = theme.value.sidebar as SidebarItem[] | undefined;
  if (!Array.isArray(sidebar)) return "";

  const current = normalizePath(`/${page.value.relativePath}`);
  for (const group of sidebar) {
    if (!group.items) continue;
    for (const item of group.items) {
      if (item.link && normalizePath(item.link) === current) {
        return group.text ?? "";
      }
    }
  }
  return "";
});

const fallback = ref("");
async function copyPageText(mode: "markdown" | "prompt" = "markdown") {
  fallback.value = "";
  copied.value = "";
  try {
    const source = new URL(withBase("/manual/" + page.value.relativePath), window.location.origin)
      .href;
    const res = await fetch(source);
    if (!res.ok) throw Error("HTTP " + res.status);
    const body = await res.text();
    const text =
      mode === "markdown"
        ? body
        : (isZh.value
            ? "根据此版本手册执行只读检查。列出变更预演、验证与回滚步骤，不要输出密钥。"
            : "Use this release-matched manual for read-only checks. Preview mutations, verification and rollback; never expose secrets.") +
          "\n" +
          source +
          "\n\n" +
          body;
    try {
      await navigator.clipboard.writeText(text);
      copied.value = mode;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => (copied.value = ""), 1800);
    } catch {
      fallback.value = text;
    }
  } catch {
    fallback.value = isZh.value
      ? "无法读取同版本 Markdown。请刷新后重试。"
      : "Release-matched Markdown is unavailable. Refresh and retry.";
  }
}
</script>

<template>
  <div v-if="frontmatter.layout !== 'home' && !page.isNotFound" class="wp-doc-eyebrow">
    <span class="wp-doc-eyebrow-cat">{{ sectionLabel }}</span>
    <button
      type="button"
      class="wp-doc-copy-btn"
      :aria-label="isZh ? '复制本页 Markdown' : 'Copy page Markdown'"
      @click="copyPageText('markdown')"
    >
      <svg v-if="copied !== 'markdown'" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <rect
          x="5.5"
          y="5.5"
          width="7.5"
          height="8"
          rx="1"
          stroke="currentColor"
          stroke-width="1.3"
        />
        <path
          d="M10.5 5.5V3.5a1 1 0 0 0-1-1h-6a1 1 0 0 0-1 1v6.5a1 1 0 0 0 1 1h2"
          stroke="currentColor"
          stroke-width="1.3"
        />
      </svg>
      <svg v-else viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path
          d="m3.5 8.5 3 3 6-6.5"
          stroke="currentColor"
          stroke-width="1.5"
          stroke-linecap="round"
          stroke-linejoin="round"
        />
      </svg>
      <span>{{
        copied === "markdown"
          ? isZh
            ? "已复制"
            : "Copied"
          : isZh
            ? "复制 Markdown"
            : "Copy Markdown"
      }}</span></button
    ><button class="wp-doc-copy-btn" type="button" @click="copyPageText('prompt')">
      {{
        copied === "prompt"
          ? isZh
            ? "已复制"
            : "Copied"
          : isZh
            ? "复制 AI 提示词"
            : "Copy AI prompt"
      }}</button
    ><textarea
      v-if="fallback"
      readonly
      :value="fallback"
      :aria-label="isZh ? '复制文本' : 'Copy text'"
    />
  </div>
</template>

<style scoped>
.wp-doc-eyebrow {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-start;
  gap: 1rem;
  margin-bottom: 0.75rem;
}

.wp-doc-eyebrow-cat {
  font-size: 0.8125rem;
  font-weight: 500;
  color: var(--vp-c-brand-1);
  letter-spacing: -0.005em;
  line-height: 1.4;
}

.wp-doc-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
  height: 28px;
  padding: 0 0.625rem;
  border-radius: 4px;
  border: 1px solid var(--vp-c-border);
  background: var(--vp-c-bg);
  color: var(--vp-c-text-2);
  font-size: 0.75rem;
  font-weight: 500;
  line-height: 1;
  cursor: pointer;
  flex-shrink: 0;
  transition:
    border-color 0.15s ease,
    color 0.15s ease,
    background-color 0.15s ease;
}

.wp-doc-copy-btn:hover {
  border-color: var(--vp-c-text-3);
  color: var(--vp-c-text-1);
  background: var(--vp-c-bg-soft);
}

.wp-doc-copy-btn svg {
  width: 13px;
  height: 13px;
  flex-shrink: 0;
}
</style>
