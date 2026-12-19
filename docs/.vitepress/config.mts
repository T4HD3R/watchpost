import { defineConfig } from "vitepress";

const base = process.env.DOCS_BASE ?? "/watchpost/";

export default defineConfig({
  base,
  lang: "en-US",
  title: "Watchpost",
  description:
    "Single-binary, zero-dependency, self-hosted File & Artifact Delivery Gateway with O(1) streaming, CAS Blob Vault, and 12 channel drivers.",
  lastUpdated: true,
  ignoreDeadLinks: false,

  head: [
    ["link", { rel: "icon", type: "image/svg+xml", href: `${base}favicon.svg` }],
    ["link", { rel: "icon", sizes: "any", href: `${base}favicon.ico` }],
    ["link", { rel: "apple-touch-icon", href: `${base}apple-touch-icon.png` }],
    ["meta", { name: "theme-color", content: "#186066" }],
    ["meta", { property: "og:type", content: "website" }],
    ["meta", { property: "og:title", content: "Watchpost — File & Artifact Delivery Gateway" }],
    [
      "meta",
      {
        property: "og:description",
        content:
          "Ingest files from watch folders, cron schedules, or HTTP streams. Snapshot once in CAS, stream with O(1) memory, and deliver to Email, IM, S3, and Webhooks.",
      },
    ],
    ["meta", { property: "og:image", content: "https://t4hd3r.github.io/watchpost/og-card.png" }],
    ["meta", { name: "twitter:card", content: "summary_large_image" }],
    ["meta", { name: "twitter:image", content: "https://t4hd3r.github.io/watchpost/og-card.png" }],
  ],

  markdown: {
    theme: {
      light: "github-light",
      dark: "github-dark",
    },
    config(md) {
      const defaultFence = md.renderer.rules.fence;
      md.renderer.rules.fence = (tokens, idx, options, env, self) => {
        const token = tokens[idx];
        const info = token.info.trim().split(/\s+/)[0];
        if (info === "mermaid") {
          const encoded = Buffer.from(token.content.trim(), "utf8").toString("base64");
          return `<MermaidDiagram encoded="${encoded}" />\n`;
        }
        return defaultFence ? defaultFence(tokens, idx, options, env, self) : self.renderToken(tokens, idx, options);
      };

      const defaultCodeInline = md.renderer.rules.code_inline;
      md.renderer.rules.code_inline = (tokens, idx, options, env, self) => {
        const token = tokens[idx];
        if (token.content.includes("{{")) {
          token.attrSet("v-pre", "");
        }
        return defaultCodeInline
          ? defaultCodeInline(tokens, idx, options, env, self)
          : self.renderToken(tokens, idx, options);
      };
    },
  },

  themeConfig: {
    logo: {
      light: "/brand/watchpost-lockup-light.svg",
      dark: "/brand/watchpost-lockup-dark.svg",
      alt: "Watchpost",
    },
    siteTitle: false,

    nav: [
      { text: "Guide", link: "/guide/what-is-watchpost", activeMatch: "/guide/" },
      { text: "Channels", link: "/channels/overview", activeMatch: "/channels/" },
      { text: "API & CLI", link: "/api/overview", activeMatch: "/api/" },
      { text: "Operations", link: "/operations/configuration", activeMatch: "/operations/" },
      {
        text: "v1.0",
        items: [
          { text: "Changelog", link: "https://github.com/T4HD3R/watchpost/blob/main/CHANGELOG.md" },
          { text: "Releases", link: "https://github.com/T4HD3R/watchpost/releases" },
          { text: "OpenAPI 3.1 JSON", link: `${base}openapi.json`, target: "_blank" },
          { text: "Container Image (GHCR)", link: "https://github.com/T4HD3R/watchpost/pkgs/container/watchpost" },
        ],
      },
    ],

    sidebar: [
      {
        text: "Guide",
        collapsed: false,
        items: [
          { text: "What is Watchpost?", link: "/guide/what-is-watchpost" },
          { text: "60-Second Quickstart", link: "/guide/quickstart" },
          { text: "Installation & Deployment", link: "/guide/installation" },
          { text: "Architecture & Data Flow", link: "/guide/architecture" },
          { text: "Ingest Modes", link: "/guide/ingest-modes" },
          { text: "Templates & Variables", link: "/guide/templates-and-variables" },
          { text: "Signed Downloads & Vault", link: "/guide/signed-downloads" },
        ],
      },
      {
        text: "Channels (12 Drivers)",
        collapsed: false,
        items: [
          { text: "Channel Overview", link: "/channels/overview" },
          { text: "Email (5 Drivers)", link: "/channels/email" },
          { text: "Instant Messaging (5 Drivers)", link: "/channels/instant-messaging" },
          { text: "Object Storage (S3)", link: "/channels/object-storage" },
          { text: "Webhook", link: "/channels/webhook" },
        ],
      },
      {
        text: "API & CLI",
        collapsed: false,
        items: [
          { text: "API Overview & Auth", link: "/api/overview" },
          { text: "HTTP Streaming Ingest", link: "/api/streaming-ingest" },
          { text: "API Endpoint Reference", link: "/api/reference" },
          { text: "CLI Reference", link: "/api/cli" },
        ],
      },
      {
        text: "Operations & Security",
        collapsed: false,
        items: [
          { text: "Configuration Reference", link: "/operations/configuration" },
          { text: "Security Model", link: "/operations/security" },
          { text: "Observability & Maintenance", link: "/operations/observability" },
          { text: "Troubleshooting Runbook", link: "/operations/troubleshooting" },
        ],
      },
    ],

    search: {
      provider: "local",
    },

    outline: {
      level: [2, 3],
    },

    editLink: {
      pattern: "https://github.com/T4HD3R/watchpost/edit/main/docs/:path",
      text: "Edit this page on GitHub",
    },

    socialLinks: [{ icon: "github", link: "https://github.com/T4HD3R/watchpost" }],

    footer: {
      message:
        'Released under the <a href="https://github.com/T4HD3R/watchpost/blob/main/LICENSE" target="_blank" rel="noreferrer">Apache-2.0 License</a>.',
      copyright: "Copyright © 2026 Watchpost Contributors",
    },
  },
});
