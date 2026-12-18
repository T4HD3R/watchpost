import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Schemas } from "@/api/client";
import { RevisionHistoryDrawer } from "../RevisionHistoryDrawer";

type ContentTemplate = Schemas["ContentTemplate"];
type TemplateRevision = Schemas["TemplateRevision"];

const v1Template: ContentTemplate = {
  id: "tpl_1",
  key: "ops-digest",
  name: "Ops Digest",
  category: "email",
  mode: "markdown",
  theme: "clean",
  subject_tpl: "Digest v1",
  markdown_tpl: "Hello v1",
  enabled: true,
  version: 1,
};

const v2Template: ContentTemplate = {
  ...v1Template,
  theme: "branded",
  subject_tpl: "Digest v2",
  markdown_tpl: "Hello v2",
  version: 2,
};

const revisions: TemplateRevision[] = [
  {
    id: "rev_2",
    template_id: "tpl_1",
    version: 2,
    snapshot: v2Template,
    created_by: "admin",
    created_at: "2026-11-23T10:15:00Z",
  },
  {
    id: "rev_1",
    template_id: "tpl_1",
    version: 1,
    snapshot: v1Template,
    created_by: "admin",
    created_at: "2026-11-23T09:00:00Z",
  },
];

describe("RevisionHistoryDrawer", () => {
  it("renders diff against an older revision and triggers confirmed rollback", async () => {
    const user = userEvent.setup();
    const onRollback = vi.fn();

    render(
      <RevisionHistoryDrawer
        open
        onClose={vi.fn()}
        currentTemplate={v2Template}
        revisions={revisions}
        loading={false}
        canOperate
        rollingBack={false}
        onRollback={onRollback}
      />,
    );

    // Defaults to comparing v1 against current v2
    expect(screen.getByText("v1 → v2")).toBeInTheDocument();
    expect(screen.getByText(/"Digest v1"/)).toBeInTheDocument();
    expect(screen.getByText(/"Digest v2"/)).toBeInTheDocument();

    // Revision cards keep auto height across breakpoints so multi-line cards never overlap
    const revButtons = screen
      .getAllByRole("button")
      .filter((btn) => btn.textContent?.includes("Saved by admin"));
    expect(revButtons).toHaveLength(2);
    for (const btn of revButtons) {
      expect(btn.className).toContain("h-auto");
      expect(btn.className).toContain("sm:h-auto");
      expect(btn.className).not.toContain("sm:h-8");
    }

    // Click rollback button -> opens ConfirmDialog -> confirm
    await user.click(screen.getByRole("button", { name: /Roll back to v1/i }));
    expect(screen.getByText(/Roll back to v1\?/i)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Restore v1/i }));
    expect(onRollback).toHaveBeenCalledWith(1);
  });
});
