import { useDroppable } from "@dnd-kit/core";
import { SortableContext, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ChevronDown,
  Copy,
  GripVertical,
  LayoutTemplate,
  Plus,
  Trash2,
} from "lucide-react";
import { motion, useReducedMotion } from "motion/react";
import { useTranslation } from "react-i18next";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { EmptyPanel } from "@/components/watchpost/EmptyPanel";
import { cn } from "@/lib/utils";
import { BlockInspectorFields } from "./BlockInspectorFields";
import {
  blockSummaryPreview,
  type BlockType,
  type ContentBlock,
  findUndeclaredInBlock,
} from "./blockModel";
import { BLOCK_ICONS } from "./BlockPalette";
import type { TemplateVariableSpec } from "./variableCatalog";

interface SortableBlockCardProps {
  block: ContentBlock;
  index: number;
  total: number;
  expanded: boolean;
  disabled: boolean;
  undeclaredVars: string[];
  variables: TemplateVariableSpec[];
  onToggleExpand: () => void;
  onChangeProps: (nextProps: Record<string, unknown>) => void;
  onMove: (delta: -1 | 1) => void;
  onDuplicate: () => void;
  onDelete: () => void;
}

function SortableBlockCard({
  block,
  index,
  total,
  expanded,
  disabled,
  undeclaredVars,
  variables,
  onToggleExpand,
  onChangeProps,
  onMove,
  onDuplicate,
  onDelete,
}: SortableBlockCardProps) {
  const { t } = useTranslation();
  const reducedMotion = useReducedMotion();
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: block.id,
    data: { origin: "canvas", index },
    disabled,
  });

  const isKnownType = (block.type as BlockType) in BLOCK_ICONS;
  const Icon = isKnownType ? BLOCK_ICONS[block.type as BlockType] : AlertTriangle;
  const typeLabel = isKnownType
    ? t(`templates.blocks.${block.type as BlockType}.label`)
    : block.type || "unknown";
  const summary = blockSummaryPreview(block);

  const dndStyle = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  return (
    <div
      ref={setNodeRef}
      style={dndStyle}
      className={cn("relative", isDragging && "z-30 opacity-60")}
    >
      <motion.article
        layout={isDragging || reducedMotion ? false : "position"}
        transition={{ type: "spring", duration: 0.25, bounce: 0 }}
        aria-label={typeLabel}
        className={cn(
          "rounded-xl border bg-card transition-colors",
          expanded ? "border-primary/70 ring-1 ring-primary/15" : "border-border",
          undeclaredVars.length > 0 && !expanded && "border-warning/60",
        )}
      >
        <div className="flex items-center gap-1 px-2 py-2">
          {!disabled ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              aria-label={t("templates.blocks.dragHandle", { type: typeLabel })}
              className="wp-drag-handle size-7 shrink-0 text-muted-foreground hover:text-foreground [@media(pointer:coarse)]:size-9"
              {...attributes}
              {...listeners}
            >
              <GripVertical className="size-4" strokeWidth={1.75} aria-hidden="true" />
            </Button>
          ) : null}

          <Button
            type="button"
            variant="ghost"
            aria-expanded={expanded}
            aria-label={
              expanded
                ? t("templates.blocks.collapseBlock", { type: typeLabel })
                : t("templates.blocks.expandBlock", { type: typeLabel })
            }
            onClick={onToggleExpand}
            className="h-auto min-w-0 flex-1 justify-start gap-2 rounded-md px-1.5 py-1 text-start font-normal sm:h-auto"
          >
            <span
              className={cn(
                "flex size-7 shrink-0 items-center justify-center rounded-md",
                expanded ? "bg-primary/12 text-primary" : "bg-muted text-muted-foreground",
              )}
              aria-hidden="true"
            >
              <Icon className="size-3.5" strokeWidth={1.75} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="flex items-center gap-1.5">
                <span className="truncate whitespace-nowrap text-xs font-semibold text-foreground">
                  {typeLabel}
                </span>
                <span className="wp-tabular shrink-0 text-[0.68rem] text-muted-foreground">
                  #{index + 1}
                </span>
                {undeclaredVars.length > 0 ? (
                  <Badge variant="warning" size="sm">
                    <AlertTriangle aria-hidden="true" />
                    {undeclaredVars.length}
                  </Badge>
                ) : null}
              </span>
              <span className="mt-0.5 block truncate text-[0.72rem] text-muted-foreground">
                {summary}
              </span>
            </span>
            <ChevronDown
              data-open={expanded ? "true" : "false"}
              className="t-acc-chevron size-4 shrink-0 text-muted-foreground"
              strokeWidth={1.75}
              aria-hidden="true"
            />
          </Button>

          {!disabled ? (
            <div className="flex shrink-0 items-center gap-0.5 border-s border-border ps-1">
              <Button
                variant="ghost"
                size="icon-xs"
                disabled={index === 0}
                onClick={() => onMove(-1)}
                aria-label={t("templates.blocks.moveUp", { type: typeLabel })}
              >
                <ArrowUp aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon-xs"
                disabled={index === total - 1}
                onClick={() => onMove(1)}
                aria-label={t("templates.blocks.moveDown", { type: typeLabel })}
              >
                <ArrowDown aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon-xs"
                onClick={onDuplicate}
                aria-label={t("templates.blocks.duplicateBlock", { type: typeLabel })}
              >
                <Copy aria-hidden="true" />
              </Button>
              <Button
                variant="ghost"
                size="icon-xs"
                onClick={onDelete}
                aria-label={t("templates.blocks.deleteBlock", { type: typeLabel })}
                className="text-destructive-foreground hover:text-destructive-foreground"
              >
                <Trash2 aria-hidden="true" />
              </Button>
            </div>
          ) : null}
        </div>

        <div className="t-acc-panel" data-open={expanded ? "true" : "false"}>
          <div className="t-acc-panel-inner">
            {expanded ? (
              <div className="border-t border-border bg-muted/20 px-4 py-3.5">
                {undeclaredVars.length > 0 ? (
                  <Alert variant="warning" className="mb-3 py-2 text-xs">
                    <AlertTriangle aria-hidden="true" />
                    <AlertTitle className="font-mono text-xs">
                      {undeclaredVars.map((v) => `{{ ${v} }}`).join(", ")}
                    </AlertTitle>
                  </Alert>
                ) : null}
                <BlockInspectorFields
                  block={block}
                  disabled={disabled}
                  variables={variables}
                  onChangeProps={onChangeProps}
                />
              </div>
            ) : null}
          </div>
        </div>
      </motion.article>
    </div>
  );
}

export interface BlockCanvasProps {
  blocks: ContentBlock[];
  selectedBlockId: string | null;
  disabled: boolean;
  customVars: Record<string, unknown>;
  variables: TemplateVariableSpec[];
  onSelectBlock: (id: string | null) => void;
  onUpdateBlockProps: (id: string, nextProps: Record<string, unknown>) => void;
  onMoveBlock: (fromIdx: number, toIdx: number) => void;
  onDuplicateBlock: (id: string) => void;
  onDeleteBlock: (id: string) => void;
  onAddStarterBlock: () => void;
}

export function BlockCanvas({
  blocks,
  selectedBlockId,
  disabled,
  customVars,
  variables,
  onSelectBlock,
  onUpdateBlockProps,
  onMoveBlock,
  onDuplicateBlock,
  onDeleteBlock,
  onAddStarterBlock,
}: BlockCanvasProps) {
  const { t } = useTranslation();
  const { setNodeRef, isOver } = useDroppable({
    id: "canvas-dropzone",
  });

  if (blocks.length === 0) {
    return (
      <div
        ref={setNodeRef}
        className={cn(
          "rounded-xl transition-colors",
          isOver && "bg-primary/5 ring-2 ring-primary/50",
        )}
      >
        <EmptyPanel
          icon={<LayoutTemplate className="size-5" strokeWidth={1.75} />}
          title={t("templates.blocks.emptyCanvasTitle")}
          description={t("templates.blocks.emptyCanvasDesc")}
          action={
            !disabled ? (
              <Button variant="outline" onClick={onAddStarterBlock}>
                <Plus aria-hidden="true" />
                <span>{t("templates.blocks.addStarterHeader")}</span>
              </Button>
            ) : undefined
          }
        />
      </div>
    );
  }

  return (
    <div
      ref={setNodeRef}
      className={cn(
        "@container flex flex-col gap-2.5 rounded-xl p-1 transition-colors",
        isOver && "bg-primary/5",
      )}
    >
      <SortableContext items={blocks.map((b) => b.id)} strategy={verticalListSortingStrategy}>
        {blocks.map((blk, idx) => {
          const undeclared = findUndeclaredInBlock(blk, customVars);
          const expanded = selectedBlockId === blk.id;
          return (
            <SortableBlockCard
              key={blk.id}
              block={blk}
              index={idx}
              total={blocks.length}
              expanded={expanded}
              disabled={disabled}
              undeclaredVars={undeclared}
              variables={variables}
              onToggleExpand={() => onSelectBlock(expanded ? null : blk.id)}
              onChangeProps={(props) => onUpdateBlockProps(blk.id, props)}
              onMove={(delta) => onMoveBlock(idx, idx + delta)}
              onDuplicate={() => onDuplicateBlock(blk.id)}
              onDelete={() => onDeleteBlock(blk.id)}
            />
          );
        })}
      </SortableContext>
    </div>
  );
}
