import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import i18n, { translateErrorCode } from "@/i18n";
import { QueryErrorPanel } from "../QueryErrorPanel";
import { DeliveryStatusBadge } from "../StatusBadges";
import { TimezoneSelect } from "../TimezoneSelect";

describe("QueryErrorPanel", () => {
  it("renders translated error and invokes onRetry when Retry button is clicked", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();

    render(
      <QueryErrorPanel
        error={{ code: "ERR_INTERNAL", detail: "database busy" }}
        onRetry={onRetry}
      />,
    );

    expect(screen.getByText(/Could not load data/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Retry/i }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });
});

describe("TimezoneSelect", () => {
  it("displays localized human timezone label instead of raw IANA identifier", () => {
    render(<TimezoneSelect value="Asia/Shanghai" onChange={vi.fn()} />);

    const input = screen.getByRole("combobox");
    expect(input).toHaveValue("Beijing Time (UTC+8)");
    expect(input).not.toHaveValue("Asia/Shanghai");
  });
});

describe("DeliveryStatusBadge & translateErrorCode", () => {
  it("renders localized staged status badge", () => {
    render(<DeliveryStatusBadge status="staged" />);
    expect(screen.getByText(/Waiting \(Stage 2\)/i)).toBeInTheDocument();
  });

  it("localizes validation error details cleanly in zh-CN without mixed English", async () => {
    await i18n.changeLanguage("zh-CN");
    try {
      const msg = translateErrorCode("ERR_VALIDATION", "rule name is required", { field: "name" });
      expect(msg).toBe("名称：不能为空");
    } finally {
      await i18n.changeLanguage("en");
    }
  });

  it("preserves SMTP TLS diagnostic details on ERR_DELIVERY_TRANSIENT in both en and zh-CN", async () => {
    const detail = "SMTP STARTTLS failed: tls: first record does not look like a TLS handshake";

    const enMsg = translateErrorCode("ERR_DELIVERY_TRANSIENT", detail);
    expect(enMsg).toContain("temporary error");
    expect(enMsg).toContain(detail);

    await i18n.changeLanguage("zh-CN");
    try {
      const zhMsg = translateErrorCode("ERR_DELIVERY_TRANSIENT", detail);
      expect(zhMsg).toContain("目标服务暂时不可用");
      expect(zhMsg).toContain(detail);
    } finally {
      await i18n.changeLanguage("en");
    }
  });

  it("preserves concrete validation diagnostics such as invalid timezone names in zh-CN", async () => {
    await i18n.changeLanguage("zh-CN");
    try {
      const quotedTz = translateErrorCode("ERR_VALIDATION", 'invalid IANA timezone "Mars/Phobos"', {
        timezone: "Mars/Phobos",
      });
      expect(quotedTz).toContain("Mars/Phobos");
      expect(quotedTz).not.toBe("格式无效");

      const bareTz = translateErrorCode("ERR_VALIDATION", "invalid timezone", {
        field: "timezone",
        timezone: "Mars/Phobos",
      });
      expect(bareTz).toContain("时区");
      expect(bareTz).toContain("Mars/Phobos");

      const regexErr = translateErrorCode(
        "ERR_VALIDATION",
        "invalid path_pattern regex: missing closing ]",
        { field: "path_pattern" },
      );
      expect(regexErr).toContain("文件匹配规则");
      expect(regexErr).toContain("missing closing ]");
    } finally {
      await i18n.changeLanguage("en");
    }
  });
});
