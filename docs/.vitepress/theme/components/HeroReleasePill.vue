<script setup lang="ts">
import { computed } from "vue";
import { useData } from "vitepress";

const { lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));
</script>

<template>
  <a
    class="wp-release-line"
    href="https://github.com/T4HD3R/watchpost/releases"
    target="_blank"
    rel="noreferrer"
  >
    <span class="wp-release-tag">v1.0</span>
    <span class="wp-release-copy">
      {{ isZh ? "开源单文件自托管 · Apache-2.0" : "Open-Source Self-Hosted · Apache-2.0" }}
    </span>
    <svg class="wp-release-arrow" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path
        d="M5.5 3.5 10 8l-4.5 4.5"
        stroke="currentColor"
        stroke-width="1.4"
        stroke-linecap="round"
        stroke-linejoin="round"
      />
    </svg>
  </a>
</template>

<style scoped>
.wp-release-line {
  display: inline-flex;
  align-items: center;
  gap: 0.5rem;
  margin-bottom: 1.1rem;
  padding: 0.25rem 0.55rem 0.25rem 0.3rem;
  border-radius: 4px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-alt);
  color: var(--vp-c-text-2);
  font-size: 0.78rem;
  font-weight: 450;
  line-height: 1.2;
  text-decoration: none;
  transition:
    border-color 0.15s ease,
    color 0.15s ease;
}

.wp-release-line:hover {
  border-color: var(--vp-c-border);
  color: var(--vp-c-text-1);
}

.wp-release-tag {
  font-family: var(--vp-font-family-mono);
  font-size: 0.7rem;
  font-weight: 500;
  padding: 0.12rem 0.4rem;
  border-radius: 3px;
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
}

.wp-release-arrow {
  width: 12px;
  height: 12px;
  color: var(--vp-c-text-3);
  transition:
    transform 0.15s ease,
    color 0.15s ease;
}

.wp-release-line:hover .wp-release-arrow {
  color: var(--vp-c-brand-1);
  transform: translateX(2px);
}
</style>
