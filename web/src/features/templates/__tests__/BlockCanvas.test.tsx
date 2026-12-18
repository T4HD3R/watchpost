import { DndContext } from "@dnd-kit/core";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { BlockCanvas } from "../BlockCanvas";
import { cloneBlock, type ContentBlock, createBlock, reorderBlocks } from "../blockModel";
import { buildDeclaredVariablesList } from "../variableCatalog";

function CanvasHarness({
  initialBlocks,
  customVars = {},
}: {
  initialBlocks: ContentBlock[];
  customVars?: Record<string, unknown>;
}) {
  const [blocks, setBlocks] = useState<ContentBlock[]>(initialBlocks);
  const [selectedId, setSelectedId] = useState<string | null>(initialBlocks[0]?.id ?? null);
  const variables = buildDeclaredVariablesList(customVars);

  return (
    <DndContext>
      <BlockCanvas
        blocks={blocks}
        selectedBlockId={selectedId}
        disabled={false}
        customVars={customVars}
        variables={variables}
        onSelectBlock={setSelectedId}
        onUpdateBlockProps={(id, nextProps) =>
          setBlocks((prev) => prev.map((b) => (b.id === id ? { ...b, props: nextProps } : b)))
        }
        onMoveBlock={(fromIdx, toIdx) => setBlocks((prev) => reorderBlocks(prev, fromIdx, toIdx))}
        onDuplicateBlock={(id) =>
          setBlocks((prev) => {
            const idx = prev.findIndex((b) => b.id === id);
            if (idx === -1) return prev;
            const copy = cloneBlock(prev[idx]);
            const next = [...prev];
            next.splice(idx + 1, 0, copy);
            return next;
          })
        }
        onDeleteBlock={(id) => setBlocks((prev) => prev.filter((b) => b.id !== id))}
        onAddStarterBlock={() => setBlocks([createBlock("header")])}
      />
    </DndContext>
  );
}

describe("BlockCanvas", () => {
  it("reorders blocks via accessible move buttons and duplicates/removes blocks", async () => {
    const user = userEvent.setup();
    const header = createBlock("header");
    const button = createBlock("button");

    render(<CanvasHarness initialBlocks={[header, button]} />);

    // Move Header down so Action button becomes #1
    await user.click(screen.getByRole("button", { name: /Move Header banner block down/i }));
    const articles = screen.getAllByRole("article");
    expect(articles[0]).toHaveAccessibleName("Action button");
    expect(articles[1]).toHaveAccessibleName("Header banner");

    // Duplicate Action button
    await user.click(screen.getByRole("button", { name: /Duplicate Action button block/i }));
    expect(screen.getAllByRole("article")).toHaveLength(3);

    // Delete Header banner
    await user.click(screen.getByRole("button", { name: /Remove Header banner block/i }));
    expect(screen.getAllByRole("article")).toHaveLength(2);
  });

  it("inserts variables through {{ autocomplete and highlights undeclared paths", async () => {
    const user = userEvent.setup();
    const header = createBlock("header");
    header.props.title = "Dispatch ";

    render(<CanvasHarness initialBlocks={[header]} />);

    const titleInput = screen.getByLabelText(/^Title/i);
    await user.click(titleInput);
    await user.type(titleInput, "{{{{file.na");

    const listbox = await screen.findByRole("listbox");
    expect(listbox).toBeInTheDocument();

    await user.keyboard("{Enter}");
    expect(titleInput).toHaveValue("Dispatch {{ file.name }}");

    // Type an undeclared variable and confirm warning highlights appear
    await user.type(titleInput, " {{{{ vars.unknown_flag }}}}");
    expect(screen.getByText("{{ vars.unknown_flag }}")).toBeInTheDocument();
  });

  it("shows starter empty state when no blocks exist and allows adding a header block", async () => {
    const user = userEvent.setup();
    render(<CanvasHarness initialBlocks={[]} />);

    expect(screen.getByText("Start composing your email")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Add header block/i }));
    expect(screen.getAllByRole("article")).toHaveLength(1);
  });
});
