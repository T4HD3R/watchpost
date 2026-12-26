import { defineConfig, type HeadConfig } from "vitepress";

function normalizeBase(raw: string): string {
  let value = raw.trim() || "/";
  if (!value.startsWith("/")) value = `/${value}`;
  if (!value.endsWith("/")) value = `${value}/`;
  return value;
}

const base = normalizeBase(process.env.DOCS_BASE ?? "/watchpost/");
const siteOrigin = "https://t4hd3r.github.io";
const siteBaseUrl = `${siteOrigin}${base}`;
const ogImageUrl = `${siteBaseUrl}og-card.png`;

function routePathFromRelative(relativePath: string): string {
  const clean = relativePath.replace(/\.md$/, "");
  if (clean === "index") return "";
  if (clean.endsWith("/index")) return clean.slice(0, -5);
  return clean;
}

function buildAlternateUrls(relativePath: string): { enUrl: string; zhUrl: string; isZh: boolean } {
  const isZh = relativePath.startsWith("zh/");
  const stripped = isZh ? relativePath.slice(3) : relativePath;
  const enRoute = routePathFromRelative(stripped);
  const zhRoute = enRoute ? `zh/${enRoute}` : "zh/";
  return {
    enUrl: `${siteBaseUrl}${enRoute}`,
    zhUrl: `${siteBaseUrl}${zhRoute}`,
    isZh,
  };
}

export default defineConfig({
  base,
  title: "Watchpost",
  cleanUrls: true,
  lastUpdated: true,
  ignoreDeadLinks: false,

  sitemap: {
    hostname: siteBaseUrl,
  },

  head: [
    ["link", { rel: "icon", type: "image/svg+xml", href: `${base}favicon.svg` }],
    ["link", { rel: "icon", sizes: "any", href: `${base}favicon.ico` }],
    ["link", { rel: "apple-touch-icon", href: `${base}apple-touch-icon.png` }],
    ["meta", { name: "theme-color", content: "#186066" }],
    ["meta", { property: "og:type", content: "website" }],
    ["meta", { property: "og:site_name", content: "Watchpost" }],
    ["meta", { property: "og:image", content: ogImageUrl }],
    ["meta", { name: "twitter:card", content: "summary_large_image" }],
    ["meta", { name: "twitter:image", content: ogImageUrl }],
  ],

  transformHead({ pageData }) {
    if (pageData.isNotFound || pageData.relativePath === "404.md") {
      return [["meta", { name: "robots", content: "noindex" }]];
    }
  },

  transformPageData(pageData) {
    pageData.frontmatter.head ??= [];
    const head = pageData.frontmatter.head as HeadConfig[];

    if (pageData.isNotFound || pageData.relativePath === "404.md") {
      head.push(["meta", { name: "robots", content: "noindex" }]);
      return;
    }

    const { enUrl, zhUrl, isZh } = buildAlternateUrls(pageData.relativePath);
    const canonicalUrl = isZh ? zhUrl : enUrl;
    const isHome = pageData.relativePath === "index.md" || pageData.relativePath === "zh/index.md";

    const fallbackDesc = isZh
      ? "Watchpost 是单文件、零外部依赖的开源自托管文件自动投递网关：监控目录、定时采集报表或接收 CI/CD 推送，自动发往邮件、飞书、钉钉、Slack、Discord、Telegram、S3 与 Webhook。"
      : "Watchpost is a single-binary, self-hosted file & artifact delivery gateway. Automatically deliver reports, backups, and CI/CD builds to Email, Slack, Feishu, DingTalk, Discord, Telegram, S3, and Webhooks.";

    const pageTitle = pageData.title
      ? isHome
        ? pageData.title
        : `${pageData.title} | Watchpost`
      : isZh
        ? "Watchpost — 开源自托管文件与报表自动投递网关"
        : "Watchpost — Automated File & Artifact Delivery Gateway";

    const pageDesc = pageData.description || fallbackDesc;

    const jsonLd = isHome
      ? {
          "@context": "https://schema.org",
          "@type": "SoftwareApplication",
          name: "Watchpost",
          applicationCategory: "DeveloperApplication",
          operatingSystem: "Linux, macOS, Windows, Docker",
          license: "https://github.com/T4HD3R/watchpost/blob/main/LICENSE",
          url: canonicalUrl,
          image: ogImageUrl,
          description: pageDesc,
          inLanguage: isZh ? "zh-CN" : "en-US",
          offers: {
            "@type": "Offer",
            price: "0",
            priceCurrency: "USD",
          },
          codeRepository: "https://github.com/T4HD3R/watchpost",
        }
      : {
          "@context": "https://schema.org",
          "@type": "TechArticle",
          headline: pageData.title || pageTitle,
          description: pageDesc,
          url: canonicalUrl,
          inLanguage: isZh ? "zh-CN" : "en-US",
          isPartOf: {
            "@type": "WebSite",
            name: "Watchpost",
            url: isZh ? `${siteBaseUrl}zh/` : siteBaseUrl,
          },
          author: {
            "@type": "Organization",
            name: "Watchpost Contributors",
            url: "https://github.com/T4HD3R/watchpost",
          },
        };

    head.push(
      ["link", { rel: "canonical", href: canonicalUrl }],
      ["link", { rel: "alternate", hreflang: "en", href: enUrl }],
      ["link", { rel: "alternate", hreflang: "zh-CN", href: zhUrl }],
      ["link", { rel: "alternate", hreflang: "x-default", href: enUrl }],
      ["meta", { property: "og:url", content: canonicalUrl }],
      ["meta", { property: "og:title", content: pageTitle }],
      ["meta", { property: "og:description", content: pageDesc }],
      ["meta", { property: "og:locale", content: isZh ? "zh_CN" : "en_US" }],
      ["meta", { property: "og:locale:alternate", content: isZh ? "en_US" : "zh_CN" }],
      ["meta", { name: "twitter:title", content: pageTitle }],
      ["meta", { name: "twitter:description", content: pageDesc }],
      ["script", { type: "application/ld+json" }, JSON.stringify(jsonLd)],
    );
  },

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
        return defaultFence
          ? defaultFence(tokens, idx, options, env, self)
          : self.renderToken(tokens, idx, options);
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

  locales: {
    root: {
      label: "English",
      lang: "en-US",
      title: "Watchpost",
      description:
        "Self-hosted file & artifact delivery gateway in one binary. Automatically watch folders, schedule report collection, or accept CI/CD uploads and deliver to Email, Slack, Feishu, DingTalk, Discord, Telegram, S3, and Webhooks.",
      themeConfig: {
        nav: [
          { text: "Guide", link: "/guide/what-is-watchpost", activeMatch: "^/guide/" },
          { text: "Channels", link: "/channels/overview", activeMatch: "^/channels/" },
          { text: "API, CLI & AI", link: "/api/overview", activeMatch: "^/api/" },
          { text: "Operations", link: "/operations/configuration", activeMatch: "^/operations/" },
          {
            text: "v1.0",
            items: [
              {
                text: "Changelog",
                link: "https://github.com/T4HD3R/watchpost/blob/main/CHANGELOG.md",
              },
              { text: "Releases", link: "https://github.com/T4HD3R/watchpost/releases" },
              { text: "OpenAPI 3.1 JSON", link: `${base}openapi.json`, target: "_blank" },
              {
                text: "Container Image (GHCR)",
                link: "https://github.com/T4HD3R/watchpost/pkgs/container/watchpost",
              },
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
            text: "Cookbook",
            collapsed: false,
            items: [
              { text: "Ship a database backup", link: "/cookbook/database-backups" },
              { text: "Deliver a large CI artifact", link: "/cookbook/ci-artifacts" },
              { text: "Check a daily report arrived", link: "/cookbook/daily-reports" },
              { text: "Deliver a protected client file", link: "/cookbook/customer-handoff" },
              { text: "Reconcile multiple instances", link: "/cookbook/fleet-gitops" },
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
            text: "API, CLI & AI",
            collapsed: false,
            items: [
              { text: "API Overview & Auth", link: "/api/overview" },
              { text: "HTTP Streaming Ingest", link: "/api/streaming-ingest" },
              { text: "API Endpoint Reference", link: "/api/reference" },
              { text: "Error codes", link: "/api/error-codes" },
              { text: "CLI Reference", link: "/api/cli" },
              { text: "Agent operations", link: "/operations/agent" },
            ],
          },
          {
            text: "Operations & Security",
            collapsed: false,
            items: [
              { text: "Configuration Reference", link: "/operations/configuration" },
              { text: "Security Model", link: "/operations/security" },
              { text: "Observability & Maintenance", link: "/operations/observability" },
              { text: "Backup & recovery", link: "/operations/recovery" },
              { text: "Declarative GitOps", link: "/operations/gitops" },
              { text: "Troubleshooting Runbook", link: "/operations/troubleshooting" },
            ],
          },
        ],

        editLink: {
          pattern: "https://github.com/T4HD3R/watchpost/edit/main/docs/:path",
          text: "Edit this page on GitHub",
        },

        footer: {
          message:
            'Released under the <a href="https://github.com/T4HD3R/watchpost/blob/main/LICENSE" target="_blank" rel="noreferrer">Apache-2.0 License</a>.',
          copyright: "Copyright © 2026 Watchpost Contributors",
        },
      },
    },

    zh: {
      label: "简体中文",
      lang: "zh-CN",
      link: "/zh/",
      title: "Watchpost",
      description:
        "单文件、零外部依赖的开源自托管文件与制品自动投递网关。支持目录监听、定时报表采集与 CI/CD 推送，可靠分发到邮件、飞书、钉钉、Slack、Discord、Telegram、S3 与 Webhook。",
      themeConfig: {
        nav: [
          { text: "使用指南", link: "/zh/guide/what-is-watchpost", activeMatch: "^/zh/guide/" },
          { text: "投递渠道", link: "/zh/channels/overview", activeMatch: "^/zh/channels/" },
          { text: "API 与 CLI", link: "/zh/api/overview", activeMatch: "^/zh/api/" },
          {
            text: "运维与安全",
            link: "/zh/operations/configuration",
            activeMatch: "^/zh/operations/",
          },
          {
            text: "v1.0",
            items: [
              {
                text: "更新日志",
                link: "https://github.com/T4HD3R/watchpost/blob/main/CHANGELOG.md",
              },
              { text: "版本发布", link: "https://github.com/T4HD3R/watchpost/releases" },
              { text: "OpenAPI 3.1 JSON", link: `${base}openapi.json`, target: "_blank" },
              {
                text: "容器镜像 (GHCR)",
                link: "https://github.com/T4HD3R/watchpost/pkgs/container/watchpost",
              },
            ],
          },
        ],

        sidebar: [
          {
            text: "使用指南",
            collapsed: false,
            items: [
              { text: "认识 Watchpost", link: "/zh/guide/what-is-watchpost" },
              { text: "60 秒快速上手", link: "/zh/guide/quickstart" },
              { text: "安装与生产部署", link: "/zh/guide/installation" },
              { text: "系统架构与数据流", link: "/zh/guide/architecture" },
              { text: "三种接入模式", link: "/zh/guide/ingest-modes" },
              { text: "消息模板与变量", link: "/zh/guide/templates-and-variables" },
              { text: "安全下载与制品保险库", link: "/zh/guide/signed-downloads" },
            ],
          },
          {
            text: "投递渠道（12 种驱动）",
            collapsed: false,
            items: [
              { text: "渠道总览", link: "/zh/channels/overview" },
              { text: "邮件渠道（5 种驱动）", link: "/zh/channels/email" },
              { text: "即时通讯（5 种驱动）", link: "/zh/channels/instant-messaging" },
              { text: "对象存储（S3 兼容）", link: "/zh/channels/object-storage" },
              { text: "Webhook 回调", link: "/zh/channels/webhook" },
            ],
          },
          {
            text: "API、CLI 与 AI",
            collapsed: false,
            items: [
              { text: "API 概览与认证", link: "/zh/api/overview" },
              { text: "HTTP 流式推送指南", link: "/zh/api/streaming-ingest" },
              { text: "API 接口参考", link: "/zh/api/reference" },
              { text: "错误码", link: "/zh/api/error-codes" },
              { text: "CLI 命令参考", link: "/zh/api/cli" },
              { text: "Agent 运维", link: "/zh/operations/agent" },
            ],
          },
          {
            text: "实战配方",
            collapsed: false,
            items: [
              { text: "推送数据库备份", link: "/zh/cookbook/database-backups" },
              { text: "分发大型 CI 制品", link: "/zh/cookbook/ci-artifacts" },
              { text: "验证每日报表是否送达", link: "/zh/cookbook/daily-reports" },
              { text: "面向客户的受控交付", link: "/zh/cookbook/customer-handoff" },
              { text: "多实例声明式同步", link: "/zh/cookbook/fleet-gitops" },
            ],
          },
          {
            text: "运维与安全",
            collapsed: false,
            items: [
              { text: "配置项全参考", link: "/zh/operations/configuration" },
              { text: "安全模型与边界", link: "/zh/operations/security" },
              { text: "监控指标与日常维护", link: "/zh/operations/observability" },
              { text: "备份与恢复", link: "/zh/operations/recovery" },
              { text: "声明式 GitOps", link: "/zh/operations/gitops" },
              { text: "故障排查手册", link: "/zh/operations/troubleshooting" },
            ],
          },
        ],

        outline: {
          level: [2, 3],
          label: "本页目录",
        },

        docFooter: {
          prev: "上一页",
          next: "下一页",
        },

        lastUpdated: {
          text: "最后更新于",
        },

        skipToContentLabel: "跳至主要内容",
        darkModeSwitchLabel: "主题外观",
        lightModeSwitchTitle: "切换到浅色模式",
        darkModeSwitchTitle: "切换到深色模式",
        sidebarMenuLabel: "导航菜单",
        returnToTopLabel: "回到顶部",
        langMenuLabel: "切换语言",

        editLink: {
          pattern: "https://github.com/T4HD3R/watchpost/edit/main/docs/:path",
          text: "在 GitHub 上编辑此页",
        },

        footer: {
          message:
            '基于 <a href="https://github.com/T4HD3R/watchpost/blob/main/LICENSE" target="_blank" rel="noreferrer">Apache-2.0 协议</a> 开源发布。',
          copyright: "Copyright © 2026 Watchpost Contributors",
        },
      },
    },
  },

  themeConfig: {
    logo: {
      light: "/brand/watchpost-lockup-light.svg",
      dark: "/brand/watchpost-lockup-dark.svg",
      alt: "Watchpost",
    },
    siteTitle: false,

    search: {
      provider: "local",
      options: {
        miniSearch: {
          options: {
            tokenize(text: string): string[] {
              const tokens: string[] = [];
              const re = /[A-Za-z0-9_]+|[\u3400-\u9FFF\uF900-\uFAFF]+/g;
              const seg =
                typeof Intl !== "undefined" && typeof Intl.Segmenter === "function"
                  ? new Intl.Segmenter("zh-CN", { granularity: "word" })
                  : null;
              let m: RegExpExecArray | null;
              while ((m = re.exec(text)) !== null) {
                const run = m[0];
                if (run.charCodeAt(0) < 0x3400) {
                  const lower = run.toLowerCase();
                  tokens.push(lower);
                  if (lower.includes("_")) {
                    for (const part of lower.split("_")) {
                      if (part) tokens.push(part);
                    }
                  }
                } else {
                  const runSeen = new Set<string>();
                  const emit = (tok: string) => {
                    if (tok && !runSeen.has(tok)) {
                      runSeen.add(tok);
                      tokens.push(tok);
                    }
                  };
                  if (seg) {
                    for (const s of seg.segment(run)) {
                      emit(s.segment);
                    }
                  }
                  if (run.length === 1) {
                    emit(run);
                  } else {
                    for (let i = 0; i < run.length - 1; i++) {
                      emit(run.slice(i, i + 2));
                    }
                  }
                }
              }
              return tokens;
            },
          },
          searchOptions: {
            combineWith: "AND",
            fuzzy: 0.2,
            prefix: true,
          },
        },
        locales: {
          zh: {
            translations: {
              button: {
                buttonText: "搜索文档",
                buttonAriaLabel: "搜索文档",
              },
              modal: {
                displayDetails: "显示详细列表",
                resetButtonTitle: "清除搜索条件",
                backButtonTitle: "关闭搜索",
                noResultsText: "未找到相关内容",
                footer: {
                  selectText: "选择",
                  selectKeyAriaLabel: "回车键",
                  navigateText: "切换",
                  navigateUpKeyAriaLabel: "上方向键",
                  navigateDownKeyAriaLabel: "下方向键",
                  closeText: "关闭",
                  closeKeyAriaLabel: "Esc 键",
                },
              },
            },
          },
        },
      },
    },

    outline: {
      level: [2, 3],
    },

    socialLinks: [{ icon: "github", link: "https://github.com/T4HD3R/watchpost" }],
  },
});
