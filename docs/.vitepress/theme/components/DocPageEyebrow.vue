<script setup lang="ts">
import { computed, ref } from "vue";
import { useData } from "vitepress";

const { page, frontmatter, theme, lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));
const copied = ref(false);

interface SidebarItem {
  text?: string;
  link?: string;
  items?: SidebarItem[];
}

function normalizePath(path: string): string {
  return path.replace(/\.md$/, "").replace(/\/index$/, "").replace(/\/+$/, "") || "/";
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

async function copyPageText() {
  if (typeof window === "undefined" || !navigator.clipboard) return;
  const docEl = document.querySelector(".vp-doc");
  if (!docEl) return;
  const title = page.value.title ? `# ${page.value.title}\n\n` : "";
  const url = `${window.location.origin}${window.location.pathname}\n\n`;
  const text = (docEl as HTMLElement).innerText?.trim() ?? "";
  try {
    await navigator.clipboard.writeText(`${title}${url}${text}`);
    copied.value = true;
    window.setTimeout(() => {
      copied.value = false;
    }, 1800);
  } catch {
    // Clipboard access may be blocked in insecure contexts.
  }
}
</script>

<template>
  <div v-if="sectionLabel" class="wp-doc-eyebrow">
    <span class="wp-doc-eyebrow-cat">{{ sectionLabel }}</span>
    <button
      type="button"
      class="wp-doc-copy-btn"
      :aria-label="isZh ? '复制本页正文' : 'Copy page content'"
      @click="copyPageText"
    >
      <svg v-if="!copied" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <rect x="5.5" y="5.5" width="7.5" height="8" rx="1" stroke="currentColor" stroke-width="1.3" />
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
      <span>{{ copied ? (isZh ? "已复制" : "Copied") : isZh ? "复制页面" : "Copy page" }}</span>
    </button>
  </div>
</template>

<style scoped>
.wp-doc-eyebrow {
  display: flex;
  align-items: center;
  justify-content: space-between;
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
