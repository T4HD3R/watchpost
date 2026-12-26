import { h } from "vue";
import type { Theme } from "vitepress";
import DefaultTheme from "vitepress/theme";
import "@fontsource-variable/geist";
import "@fontsource/jetbrains-mono/400.css";
import "@fontsource/jetbrains-mono/500.css";
import ScenarioWorkbench from "./components/ScenarioWorkbench.vue";
import DeployConfigBuilder from "./components/DeployConfigBuilder.vue";
import ErrorCodeExplorer from "./components/ErrorCodeExplorer.vue";
import MermaidDiagram from "./MermaidDiagram.vue";
import DocPageEyebrow from "./components/DocPageEyebrow.vue";
import HeroReleasePill from "./components/HeroReleasePill.vue";
import HeroPipelineShowcase from "./components/HeroPipelineShowcase.vue";
import ConsoleShowcase from "./components/ConsoleShowcase.vue";
import IntegrationEcosystem from "./components/IntegrationEcosystem.vue";
import ChannelLogoStrip from "./components/ChannelLogoStrip.vue";
import ProductFeatures from "./components/ProductFeatures.vue";
import "./custom.css";

export default {
  extends: DefaultTheme,
  Layout() {
    return h(DefaultTheme.Layout, null, {
      "doc-before": () => h(DocPageEyebrow),
      "home-hero-info-before": () => h(HeroReleasePill),
      "home-hero-image": () => h(HeroPipelineShowcase),
    });
  },
  enhanceApp({ app }) {
    app.component("ScenarioWorkbench", ScenarioWorkbench);
    app.component("DeployConfigBuilder", DeployConfigBuilder);
    app.component("ErrorCodeExplorer", ErrorCodeExplorer);
    app.component("MermaidDiagram", MermaidDiagram);
    app.component("ConsoleShowcase", ConsoleShowcase);
    app.component("IntegrationEcosystem", IntegrationEcosystem);
    app.component("ChannelLogoStrip", ChannelLogoStrip);
    app.component("ProductFeatures", ProductFeatures);
  },
} satisfies Theme;
