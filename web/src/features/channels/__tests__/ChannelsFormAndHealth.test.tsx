import { describe, expect, it } from "vitest";
import {
  DRIVER_LIST,
  DRIVER_SCHEMAS,
  defaultConfigForDriver,
  splitDriverFields,
} from "../channelSchemas";
import { summarizeChannelHealth } from "../ChannelsPage";

describe("channelSchemas primary field visibility", () => {
  it("exposes at least one primary input for every registered channel driver", () => {
    for (const drv of DRIVER_LIST) {
      const schema = DRIVER_SCHEMAS[drv];
      const { primaryFields } = splitDriverFields(schema, defaultConfigForDriver(drv));
      expect(primaryFields.length, `driver ${drv} should have primary fields`).toBeGreaterThan(0);
    }
  });

  it("shows core SMTP fields and TLS controls on the primary panel", () => {
    const { primaryFields, optionalFields } = splitDriverFields(
      DRIVER_SCHEMAS.smtp,
      defaultConfigForDriver("smtp"),
    );
    const primaryKeys = primaryFields.map((f) => f.key);
    expect(primaryKeys).toEqual(
      expect.arrayContaining([
        "host",
        "port",
        "username",
        "password",
        "from_address",
        "starttls",
        "use_ssl",
      ]),
    );
    expect(optionalFields.map((f) => f.key)).toContain("timeout_seconds");
  });

  it("exposes webhook_url and bot_token on the primary panel for Slack", () => {
    const { primaryFields } = splitDriverFields(
      DRIVER_SCHEMAS.slack,
      defaultConfigForDriver("slack"),
    );
    expect(primaryFields.map((f) => f.key)).toEqual(
      expect.arrayContaining(["webhook_url", "bot_token"]),
    );
  });

  it("shows webhook auth credentials on the primary panel when an auth_type is chosen", () => {
    const bearer = splitDriverFields(DRIVER_SCHEMAS.webhook, { auth_type: "bearer" });
    expect(bearer.primaryFields.map((f) => f.key)).toContain("bearer_token");

    const basic = splitDriverFields(DRIVER_SCHEMAS.webhook, { auth_type: "basic" });
    expect(basic.primaryFields.map((f) => f.key)).toEqual(
      expect.arrayContaining(["basic_username", "basic_password"]),
    );

    const hmac = splitDriverFields(DRIVER_SCHEMAS.webhook, { auth_type: "hmac" });
    expect(hmac.primaryFields.map((f) => f.key)).toContain("hmac_secret");
  });
});

describe("summarizeChannelHealth", () => {
  it("does not count untested channels as healthy", () => {
    const summary = summarizeChannelHealth([
      { consecutive_failures: 0, last_success_at: undefined },
      { consecutive_failures: 0, last_success_at: undefined },
    ]);
    expect(summary).toEqual({
      total: 2,
      healthy: 0,
      untested: 2,
      failing: 0,
      healthyRatio: 0,
    });
  });

  it("separates healthy, untested, and failing channels accurately", () => {
    const summary = summarizeChannelHealth([
      { consecutive_failures: 0, last_success_at: "2026-12-18T00:00:00Z" },
      { consecutive_failures: 0, last_success_at: undefined },
      { consecutive_failures: 3, last_success_at: "2026-12-17T00:00:00Z" },
      { consecutive_failures: 0, last_success_at: "2026-12-18T01:00:00Z" },
    ]);
    expect(summary).toEqual({
      total: 4,
      healthy: 2,
      untested: 1,
      failing: 1,
      healthyRatio: 50,
    });
  });
});
