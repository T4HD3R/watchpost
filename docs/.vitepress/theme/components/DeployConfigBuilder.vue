<script setup lang="ts">
import { computed, ref } from "vue";
import { useData } from "vitepress";
const { lang } = useData(),
  zh = computed(() => lang.value.startsWith("zh"));
const mode = ref("binary"),
  proxy = ref("caddy"),
  domain = ref("files.example.org"),
  dir = ref("/var/lib/watchpost");
const ok = computed(
  () =>
    /^(?=.{1,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/i.test(domain.value) &&
    /^\/(?:[A-Za-z0-9_-]+\/)*[A-Za-z0-9_-]+$/.test(dir.value),
);
const copied = ref(false);
async function copyConfig() {
  try {
    await navigator.clipboard.writeText(config.value);
    copied.value = true;
    setTimeout(() => {
      copied.value = false;
    }, 1600);
  } catch {
    const sel = window.getSelection();
    const node = document.querySelector(".cfg pre");
    if (node && sel) {
      const range = document.createRange();
      range.selectNodeContents(node);
      sel.removeAllRanges();
      sel.addRange(range);
    }
  }
}
const config = computed(() => {
  const host = domain.value,
    d = dir.value;
  const service =
    mode.value === "binary"
      ? `mkdir -p '${d}/data' '${d}/inbox'
WATCHPOST_ENVIRONMENT=production WATCHPOST_WATCH_ROOTS='${d}/inbox' WATCHPOST_DATA_DIR='${d}/data' WATCHPOST_WEB_ORIGIN='https://${host}' watchpost serve --addr 127.0.0.1:8080`
      : mode.value === "compose"
        ? `services:
  watchpost:
    image: ghcr.io/t4hd3r/watchpost:${"\u0024"}{WATCHPOST_VERSION:?pin a verified version}
    ports: ["127.0.0.1:8080:8080"]
    volumes: ["${d}/data:/data", "${d}/inbox:/watch:ro"]
    restart: unless-stopped
    read_only: true
    tmpfs: ["/tmp"]
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    environment:
      WATCHPOST_HTTP_ADDR: 0.0.0.0:8080
      WATCHPOST_DATA_DIR: /data
      WATCHPOST_WATCH_ROOTS: /watch
      WATCHPOST_WEB_ORIGIN: https://${host}
      WATCHPOST_ENVIRONMENT: production`
        : `# /etc/systemd/system/watchpost.service.d/origin.conf
# Install deploy/watchpost.service from this revision first.
[Service]
Type=notify
Environment=WATCHPOST_WEB_ORIGIN=https://${host}
Environment=WATCHPOST_DATA_DIR=${d}/data
Environment=WATCHPOST_WATCH_ROOTS=${d}/inbox
ReadWritePaths=${d}
# Pre-create this path with service ownership or use the unit's StateDirectory.`;
  const edge =
    proxy.value === "caddy"
      ? `${host} {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}`
      : `# Within an existing TLS server block for ${host}
location / {
    client_max_body_size 2049m;
    proxy_http_version 1.1;
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_read_timeout 600s;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_pass http://127.0.0.1:8080;
}`;
  return (
    service +
    "\n\n" +
    edge +
    "\n\n# Verify locally after startup\nwatchpost status --url http://127.0.0.1:8080 --json"
  );
});
</script>
<template>
  <section class="cfg">
    <h3>{{ zh ? "生成部署配置" : "Build a deployment configuration" }}</h3>
    <div>
      <label
        >{{ zh ? "运行方式" : "Runtime"
        }}<select v-model="mode">
          <option value="binary">Binary</option>
          <option value="compose">Docker Compose</option>
          <option value="systemd">systemd</option>
        </select></label
      ><label
        >{{ zh ? "反向代理" : "Proxy"
        }}<select v-model="proxy">
          <option value="caddy">Caddy</option>
          <option value="nginx">Nginx</option>
        </select></label
      ><label>{{ zh ? "域名" : "Domain" }}<input v-model="domain" /></label
      ><label>{{ zh ? "数据根目录" : "State root" }}<input v-model="dir" /></label>
    </div>
    <template v-if="ok">
      <pre><code>{{config}}</code></pre>
      <button type="button" class="copy" @click="copyConfig">
        {{ copied ? (zh ? "已复制" : "Copied") : zh ? "复制配置" : "Copy configuration" }}
      </button></template
    >
    <p v-else role="alert">
      {{
        zh
          ? "请输入合法域名与无空格的绝对目录。"
          : "Enter a valid domain and a simple absolute directory."
      }}
    </p>
  </section>
</template>
<style scoped>
.cfg {
  border: 1px solid var(--vp-c-divider);
  padding: 1rem;
  border-radius: 8px;
}
.cfg > div {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(10rem, 1fr));
  gap: 0.6rem;
}
.cfg label {
  display: grid;
  font-size: 0.83rem;
}
.cfg .copy {
  border: 1px solid var(--vp-c-divider);
  border-radius: 4px;
  padding: 0.2rem 0.65rem;
  font-size: 0.84rem;
}
.cfg input,
.cfg select {
  border: 1px solid var(--vp-c-divider);
  padding: 0.4rem;
  border-radius: 4px;
  background: var(--vp-c-bg);
  color: var(--vp-c-text-1);
}
.cfg pre {
  padding: 0.8rem;
  overflow: auto;
  background: var(--vp-c-bg-soft);
  font-size: 0.8rem;
  max-width: 100%;
}
</style>
