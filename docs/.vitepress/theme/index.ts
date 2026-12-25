import { h } from "vue";
import type { Theme } from "vitepress";
import DefaultTheme from "vitepress/theme";
import "@fontsource-variable/geist";
import "@fontsource/jetbrains-mono/400.css";
import "@fontsource/jetbrains-mono/500.css";
import MermaidDiagram from "./MermaidDiagram.vue";
import ChannelLogoStrip from "./components/ChannelLogoStrip.vue";
import DocPageEyebrow from "./components/DocPageEyebrow.vue";
import "./custom.css";

export default {
  extends: DefaultTheme,
  Layout() {
    return h(DefaultTheme.Layout, null, {
      "doc-before": () => h(DocPageEyebrow),
    });
  },
  enhanceApp({ app }) {
    app.component("MermaidDiagram", MermaidDiagram);
    app.component("ChannelLogoStrip", ChannelLogoStrip);
  },
} satisfies Theme;
