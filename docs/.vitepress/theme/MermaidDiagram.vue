<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useData } from "vitepress";

const props = defineProps<{
  encoded: string;
}>();

const { isDark } = useData();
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
            background: "#141e20",
            primaryColor: "#1b2c2f",
            primaryTextColor: "#ecf6f7",
            primaryBorderColor: "#57B2B8",
            secondaryColor: "#162426",
            secondaryTextColor: "#dcebec",
            secondaryBorderColor: "#2d4c50",
            tertiaryColor: "#0f1617",
            tertiaryTextColor: "#cfe3e5",
            tertiaryBorderColor: "#243b3f",
            lineColor: "#57B2B8",
            textColor: "#ecf6f7",
            mainBkg: "#1b2c2f",
            nodeBorder: "#57B2B8",
            clusterBkg: "#111b1d",
            clusterBorder: "#2b464a",
            edgeLabelBackground: "#141e20",
            actorBkg: "#1b2c2f",
            actorBorder: "#57B2B8",
            actorTextColor: "#ecf6f7",
            signalColor: "#57B2B8",
            signalTextColor: "#ecf6f7",
          }
        : {
            darkMode: false,
            fontSize: "13px",
            background: "#ffffff",
            primaryColor: "#e8f4f5",
            primaryTextColor: "#142325",
            primaryBorderColor: "#186066",
            secondaryColor: "#f3f9f9",
            secondaryTextColor: "#1c2f32",
            secondaryBorderColor: "#9cc5c8",
            tertiaryColor: "#f7fbfb",
            tertiaryTextColor: "#253b3e",
            tertiaryBorderColor: "#c5dfe1",
            lineColor: "#186066",
            textColor: "#142325",
            mainBkg: "#e8f4f5",
            nodeBorder: "#186066",
            clusterBkg: "#f7fbfb",
            clusterBorder: "#b7d6d9",
            edgeLabelBackground: "#ffffff",
            actorBkg: "#e8f4f5",
            actorBorder: "#186066",
            actorTextColor: "#142325",
            signalColor: "#186066",
            signalTextColor: "#142325",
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
      <div v-else class="wp-mermaid-loading">Rendering architecture diagram...</div>
    </figure>
  </ClientOnly>
</template>
