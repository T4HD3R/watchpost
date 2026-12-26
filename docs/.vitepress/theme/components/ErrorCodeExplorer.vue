<script setup lang="ts">
import { ref, computed } from "vue";
import { useData } from "vitepress";
import entries from "./error-data.json";
const q = ref(""),
  { lang } = useData(),
  zh = computed(() => lang.value.startsWith("zh"));
const rows = computed(() =>
  entries.filter((x) =>
    Object.values(x).join(" ").toLowerCase().includes(q.value.trim().toLowerCase()),
  ),
);
function advice(code: string) {
  const rules: [RegExp, string, string][] = [
    [
      /ATTACHMENT|SANDBOX|PATH/,
      "Verify the retained file, watch root and age policy. Check the service identity can read the source; do not broaden the sandbox.",
      "核对保留文件、监听根目录和文件时效。确认服务身份可读，不要放宽目录边界。",
    ],
    [
      /SSRF|PRIVATE|BLOCKED/,
      "Verify the approved destination and DNS with the service owner. Do not disable egress protection to make a test pass.",
      "与服务负责人核对目标和 DNS。不要为通过连通性测试而关闭出站防护。",
    ],
    [
      /AUTH|TOKEN|FORBIDDEN|PERMISSION/,
      "Use watchpost whoami --json and check the exact origin, role, rule scope and expiration. Rotate only the affected credential.",
      "用 watchpost whoami --json 核对实例、角色、规则范围和到期时间，仅轮换受影响的凭证。",
    ],
    [
      /QUOTA|LIMIT|SIZE|DISK/,
      "Check watchpost storage stats --json and available disk before retrying. A larger limit is not a substitute for capacity.",
      "先看 watchpost storage stats --json 和磁盘可用空间。调大限制不能替代容量。",
    ],
    [
      /CONFLICT|DUPLICATE|IDEMPOT/,
      "Inspect the existing object. For a declarative change, run a new diff; never retry an old plan hash.",
      "先检查已有对象。声明式变更应重新 diff，不要重复提交过期的计划哈希。",
    ],
    [
      /TEMPLATE|RENDER/,
      "Preview the exact template with a retained example and fix the named variable or syntax before resending.",
      "用留存样例预览同一模板，先修复变量或语法，再重新投递。",
    ],
    [
      /DELIVERY|CHANNEL|TIMEOUT|REMOTE|SMTP/,
      "Inspect attempts and the receiver. A timeout is ambiguous: verify whether the receiver accepted the request before redrive.",
      "检查尝试记录并与接收端核对。超时不代表未送达，重驱前应确认。",
    ],
  ];
  const row = rules.find((r) => r[0].test(code));
  return row
    ? row[zh.value ? 2 : 1]
    : zh.value
      ? "保留请求 ID，核对输入和认证范围。对于投递，先诊断最近尝试，再决定是否重试。"
      : "Keep the request ID, verify input and scope, and inspect the latest delivery attempt before choosing a retry.";
}
</script>
<template>
  <section class="ex">
    <label
      >{{ zh ? "搜索故障码或描述" : "Search by code or message"
      }}<input v-model="q" type="search" placeholder="ERR_"
    /></label>
    <p aria-live="polite">{{ rows.length }} {{ zh ? "条结果" : "results" }}</p>
    <details v-for="v in rows" :key="v.code">
      <summary><code>{{ v.code }}</code></summary>
      <p>{{ zh ? v.zh : v.en }}</p>
      <small>{{ advice(v.code) }}</small>
    </details>
  </section>
</template>
<style scoped>
.ex {
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  padding: 1rem;
}
.ex input {
  display: block;
  width: 100%;
  padding: 0.6rem;
  border: 1px solid var(--vp-c-divider);
  border-radius: 4px;
}
.ex details {
  border-top: 1px solid var(--vp-c-divider);
  padding: 0.5rem 0;
}
.ex summary {
  cursor: pointer;
}
</style>
