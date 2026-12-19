<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useData } from "vitepress";

const props = defineProps<{
  encoded: string;
}>();

const { isDark, lang } = useData();
const isZh = computed(() => lang.value.startsWith("zh"));
const svg = ref("");
const error = ref("");
const renderId = `wp-mermaid-${Math.random().toString(36).slice(2, 10)}`;

const source = computed(() => {
  if (typeof window === "undefined") return "";
  try {
    const bin = window.atob(props.encoded);
    const bytes = Uint8Array.from(bin, (ch) => ch.charCodeAt(0));
    return new TextDecoder("utf-8").decode(bytes);
  } catch {
    return "";
  }
});

async function renderDiagram() {
  if (typeof window === "undefined" || !source.value) return;
  try {
    const mermaid = (await import("mermaid")).default;
    const dark = isDark.value;
    mermaid.initialize({
      startOnLoad: false,
      securityLevel: "loose",
      fontFamily: "var(--vp-font-family-base)",
      flowchart: {
        htmlLabels: false,
        padding: 16,
        nodeSpacing: 36,
        rankSpacing: 46,
        useMaxWidth: true,
      },
      theme: "base",
      themeVariables: dark
        ? {
            darkMode: true,
            fontSize: "13px",
            background: "#131717",
            primaryColor: "#182121",
            primaryTextColor: "#edf1f1",
            primaryBorderColor: "#57B2B8",
            secondaryColor: "#141a1a",
            secondaryTextColor: "#cfd8d8",
            secondaryBorderColor: "#2c3a3b",
            tertiaryColor: "#0f1212",
            tertiaryTextColor: "#b8c4c4",
            tertiaryBorderColor: "#253031",
            lineColor: "#57B2B8",
            textColor: "#edf1f1",
            mainBkg: "#182121",
            nodeBorder: "#57B2B8",
            clusterBkg: "#0f1313",
            clusterBorder: "#263233",
            edgeLabelBackground: "#131717",
            actorBkg: "#182121",
            actorBorder: "#57B2B8",
            actorTextColor: "#edf1f1",
            signalColor: "#57B2B8",
            signalTextColor: "#edf1f1",
          }
        : {
            darkMode: false,
            fontSize: "13px",
            background: "#ffffff",
            primaryColor: "#f2f8f8",
            primaryTextColor: "#111616",
            primaryBorderColor: "#186066",
            secondaryColor: "#f7f9f9",
            secondaryTextColor: "#253031",
            secondaryBorderColor: "#c5d2d3",
            tertiaryColor: "#fafafa",
            tertiaryTextColor: "#354243",
            tertiaryBorderColor: "#d8e0e0",
            lineColor: "#186066",
            textColor: "#111616",
            mainBkg: "#f2f8f8",
            nodeBorder: "#186066",
            clusterBkg: "#fafcfc",
            clusterBorder: "#d2dddd",
            edgeLabelBackground: "#ffffff",
            actorBkg: "#f2f8f8",
            actorBorder: "#186066",
            actorTextColor: "#111616",
            signalColor: "#186066",
            signalTextColor: "#111616",
          },
    });

    const uniqueId = `${renderId}-${dark ? "d" : "l"}-${Date.now()}`;
    const result = await mermaid.render(uniqueId, source.value);
    svg.value = result.svg;
    error.value = "";
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
  }
}

onMounted(() => {
  void renderDiagram();
});

watch(isDark, () => {
  void renderDiagram();
});
</script>

<template>
  <ClientOnly>
    <figure class="wp-mermaid-frame">
      <div v-if="svg" class="wp-mermaid-svg" v-html="svg" />
      <pre v-else-if="error" class="wp-mermaid-fallback">{{ source }}</pre>
      <div v-else class="wp-mermaid-loading">
        {{ isZh ? "正在渲染架构图..." : "Rendering architecture diagram..." }}
      </div>
    </figure>
  </ClientOnly>
</template>
