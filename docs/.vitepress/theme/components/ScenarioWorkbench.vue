<script setup lang="ts">
import { computed, ref } from "vue";
import { useData, withBase } from "vitepress";
const { lang } = useData(),
  zh = computed(() => lang.value.startsWith("zh"));
const active = ref(0),
  status = ref("");
const scenarios = [
  [
    "Scheduled reports",
    "定时报表",
    'watchpost rules list --json\nwatchpost deliveries list --rule "$REPORT_RULE_ID" --json',
    "Check the scheduled rule and its most recent deliveries before assuming the report arrived.",
    "先定位定时规则并查看最近投递，不以任务已启动代替报表已送达。",
    "guide/ingest-modes",
  ],
  [
    "CI artifacts",
    "CI 制品",
    'watchpost push ./build.tar --rule "$RULE_ID"',
    "Large regular files use persisted offsets; an HTTP interruption does not restart the upload.",
    "大文件使用持久化偏移量，网络中断无需从零上传。",
    "api/streaming-ingest",
  ],
  [
    "SSH pipeline",
    "SSH 管道",
    'ssh build-host cat /srv/build/report.csv | watchpost push --rule "$RULE_ID" --name report.csv -',
    "Stream a file from a host you control. The sender does not need a temporary archive.",
    "从受控主机直接流式推送，不必创建中间归档。",
    "api/cli",
  ],
  [
    "Customer handoff",
    "客户交付",
    "watchpost quick-share report.pdf --ttl 24h --max-downloads 1 --password-env SHARE_PASSWORD",
    "A recipient sees the file only after entering the separate password. One fresh GET uses the allowance.",
    "收件人验证口令后才看到文件。一次新的下载请求会消耗配额。",
    "guide/signed-downloads",
  ],
  [
    "Agent operations",
    "Agent 运维",
    'watchpost deliveries diagnose --id "$DELIVERY_ID" --json\nwatchpost diff -f desired.yaml --json',
    "Inspect first. Preview configuration changes against a revision before applying.",
    "先巡检，再针对配置版本预演变更并应用。",
    "operations/agent",
  ],
];
const item = computed(() => scenarios[active.value]);
function keys(e: KeyboardEvent, i: number) {
  const k = e.key;
  let n =
    k === "ArrowRight"
      ? (i + 1) % 5
      : k === "ArrowLeft"
        ? (i + 4) % 5
        : k === "Home"
          ? 0
          : k === "End"
            ? 4
            : -1;
  if (n < 0) return;
  e.preventDefault();
  active.value = n;
  document.getElementById("wp-scenario-" + n)?.focus();
}
const prompt = computed(() =>
  zh.value
    ? "使用本版本 Watchpost 运维 Skill。只在回环地址启动并验证就绪，先只读巡检；列出拟变更、影响与回滚步骤。未明确授权不要签发链接、读取密钥或修改配置。"
    : "Use the Watchpost skill from this revision. Start on loopback and verify readiness. Inspect read-only first; list proposed changes, impact and rollback. Do not issue links, read secrets or change configuration without explicit authorization.",
);
async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value);
    status.value = zh.value ? "已复制" : "Copied";
  } catch {
    status.value = zh.value ? "请选中并复制下方文本" : "Select and copy the text below";
  }
}
</script>
<template>
  <section class="wp-workbench wp-home-section">
    <div class="wp-section-eyebrow">{{ zh ? "工作流" : "Workflows" }}</div>
    <h2 class="wp-section-title">
      {{ zh ? "从你的交付场景出发" : "Start with a delivery workflow" }}
    </h2>
    <div class="wb-tabs" role="tablist" :aria-label="zh ? '交付场景' : 'Delivery scenarios'">
      <button
        v-for="(s, i) in scenarios"
        :id="'wp-scenario-' + i"
        :key="i"
        role="tab"
        aria-controls="wp-scenario-panel"
        :tabindex="active === i ? 0 : -1"
        :aria-selected="active === i"
        @click="active = i"
        @keydown="keys($event, i)"
      >
        {{ s[zh ? 1 : 0] }}
      </button>
    </div>
    <article id="wp-scenario-panel" role="tabpanel" :aria-labelledby="'wp-scenario-' + active">
      <p>{{ item[zh ? 4 : 3] }}</p>
      <pre><code>{{item[2]}}</code></pre>
      <div class="wb-actions">
        <button @click="copy(item[2])">{{ zh ? "复制命令" : "Copy command" }}</button
        ><a :href="withBase('/' + (zh ? 'zh/' : '') + item[5])"
          >{{ zh ? "操作指南" : "Open guide" }} →</a
        >
      </div>
    </article>
    <h2 class="wp-section-title">
      {{ zh ? "交给 AI，仍由你掌控" : "Hand off operations, keep control" }}
    </h2>
    <ol class="wb-steps">
      <li>{{ zh ? "只读巡检" : "Read status" }}</li>
      <li>{{ zh ? "预演影响" : "Preview impact" }}</li>
      <li>{{ zh ? "授权后执行" : "Apply with scope" }}</li>
    </ol>
    <article>
      <p>{{ prompt }}</p>
      <div class="wb-actions">
        <button @click="copy(prompt)">{{ zh ? "复制接管提示词" : "Copy handoff prompt" }}</button
        ><a :href="withBase('/' + (zh ? 'zh/' : '') + 'operations/recovery')">{{
          zh ? "恢复手册" : "Recovery runbook"
        }}</a>
      </div>
    </article>
    <small role="status">{{ status }}</small>
  </section>
</template>
<style scoped>
.wp-workbench {
  max-width: 72rem;
  margin-inline: auto;
}
.wb-tabs,
.wb-actions,
.wb-steps {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
}
.wb-tabs {
  margin-block: 1.3rem 0.6rem;
}
.wb-tabs button,
.wb-actions button {
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  padding: 0.4rem 0.8rem;
  font-size: 0.86rem;
}
.wb-tabs [aria-selected="true"] {
  color: var(--vp-c-brand-1);
  border-color: var(--vp-c-brand-1);
}
article {
  padding: clamp(1rem, 3vw, 1.7rem);
  border: 1px solid var(--vp-c-divider);
  border-radius: 10px;
}
pre {
  max-width: 100%;
  overflow: auto;
  background: var(--vp-c-bg-soft);
  padding: 1rem;
  border-radius: 6px;
  line-height: 1.6;
  font-size: 0.85rem;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.wb-actions {
  align-items: center;
  margin-top: 0.9rem;
}
.wb-actions a {
  color: var(--vp-c-brand-1);
}
.wb-steps {
  list-style: none;
  counter-reset: steps;
  margin: 1.25rem 0;
}
.wb-steps li {
  counter-increment: steps;
  font-weight: 550;
}
.wb-steps li:before {
  content: counter(steps, decimal-leading-zero);
  font: 500 0.8rem monospace;
  color: var(--vp-c-brand-1);
  margin-right: 0.45rem;
}
.wb-steps li + li {
  margin-left: 0.6rem;
}
.wp-section-title:not(:first-of-type) {
  margin-top: 3rem;
}
</style>
