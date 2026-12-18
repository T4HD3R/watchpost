import { useDraggable } from "@dnd-kit/core";
import {
  AlertCircle,
  Braces,
  Check,
  FileText,
  Heading,
  ListTree,
  Minus,
  MousePointerClick,
  PanelBottom,
  Paperclip,
  Plus,
} from "lucide-react";
import { type ComponentType, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { SearchField } from "@/components/watchpost/SearchField";
import { cn } from "@/lib/utils";
import { BLOCK_TYPES, type BlockType } from "./blockModel";
import type { TemplateVariableSpec } from "./variableCatalog";

export const BLOCK_ICONS: Record<
  BlockType,
  ComponentType<{ className?: string; strokeWidth?: number }>
> = {
  header: Heading,
  markdown: FileText,
  key_value: ListTree,
  attachments: Paperclip,
  callout: AlertCircle,
  button: MousePointerClick,
  divider: Minus,
  footer: PanelBottom,
};

interface PaletteItemProps {
  type: BlockType;
  disabled: boolean;
  onAdd: (type: BlockType) => void;
}

function PaletteBlockItem({ type, disabled, onAdd }: PaletteItemProps) {
  const { t } = useTranslation();
  const Icon = BLOCK_ICONS[type];
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({
    id: `palette:${type}`,
    data: { origin: "palette", blockType: type },
    disabled,
  });

  return (
    <div
      ref={setNodeRef}
      className={cn(
        "group flex items-center gap-1 rounded-lg border border-border bg-card px-2 py-2 transition-colors",
        !disabled && "hover:border-primary/40 hover:bg-accent/50",
        isDragging && "opacity-45",
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          "wp-drag-handle flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-primary",
          disabled && "pointer-events-none opacity-55",
        )}
        {...attributes}
        {...listeners}
      >
        <Icon className="size-3.5" strokeWidth={1.75} />
      </span>
      <Button
        type="button"
        variant="ghost"
        disabled={disabled}
        onClick={() => onAdd(type)}
        className="h-auto min-w-0 flex-1 justify-start gap-2 rounded-md px-1.5 py-0.5 text-start font-normal sm:h-auto"
      >
        <span className="min-w-0 flex-1">
          <span className="block truncate text-xs font-medium text-foreground">
            {t(`templates.blocks.${type}.label`)}
          </span>
          <span className="block truncate text-[0.7rem] text-muted-foreground">
            {t(`templates.blocks.${type}.desc`)}
          </span>
        </span>
        <Plus
          className="size-3.5 shrink-0 text-muted-foreground transition-colors group-hover:text-primary"
          strokeWidth={1.75}
          aria-hidden="true"
        />
      </Button>
    </div>
  );
}

export interface BlockPaletteProps {
  showBlocks: boolean;
  disabled: boolean;
  variables: TemplateVariableSpec[];
  onAddBlock: (type: BlockType) => void;
}

export function BlockPalette({ showBlocks, disabled, variables, onAddBlock }: BlockPaletteProps) {
  const { t } = useTranslation();
  const [varQuery, setVarQuery] = useState("");
  const [copiedPath, setCopiedPath] = useState<string | null>(null);

  const filteredVars = useMemo(() => {
    const q = varQuery.trim().toLowerCase();
    if (!q) return variables;
    return variables.filter(
      (v) =>
        v.path.toLowerCase().includes(q) ||
        v.description.toLowerCase().includes(q) ||
        v.group.toLowerCase().includes(q),
    );
  }, [varQuery, variables]);

  const handleVariableClick = async (spec: TemplateVariableSpec) => {
    try {
      await navigator.clipboard.writeText(spec.token);
      setCopiedPath(spec.path);
      window.setTimeout(() => setCopiedPath((prev) => (prev === spec.path ? null : prev)), 1400);
    } catch {
      // Clipboard may be restricted in non-secure contexts.
    }
  };

  return (
    <aside
      aria-label={t("templates.panes.palette")}
      className="wp-grid-frame flex min-w-0 flex-col gap-5 bg-muted/20 p-3.5"
    >
      {showBlocks ? (
        <section className="flex flex-col gap-2">
          <div>
            <h2 className="text-xs font-semibold text-foreground">
              {t("templates.palette.blocksHeading")}
            </h2>
            <p className="mt-0.5 text-[0.72rem] leading-snug text-muted-foreground">
              {t("templates.palette.blocksHint")}
            </p>
          </div>
          <div className="flex flex-col gap-1.5">
            {BLOCK_TYPES.map((type) => (
              <PaletteBlockItem key={type} type={type} disabled={disabled} onAdd={onAddBlock} />
            ))}
          </div>
        </section>
      ) : null}

      <section className={cn("flex flex-col gap-2.5", showBlocks && "border-t border-border pt-4")}>
        <div>
          <h2 className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <Braces className="size-3.5 text-primary" strokeWidth={1.75} aria-hidden="true" />
            <span>{t("templates.palette.variablesHeading")}</span>
          </h2>
          <p className="mt-0.5 text-[0.72rem] leading-snug text-muted-foreground">
            {t("templates.palette.variablesHint")}
          </p>
        </div>

        <SearchField
          size="sm"
          value={varQuery}
          onChange={setVarQuery}
          placeholder={t("templates.palette.searchVariables")}
          ariaLabel={t("templates.palette.searchVariables")}
          className="w-full min-w-0 max-w-full sm:w-full"
        />

        <div className="flex max-h-64 flex-col gap-1 overflow-y-auto pe-0.5 overscroll-contain">
          {filteredVars.length === 0 ? (
            <p className="py-2 text-xs text-muted-foreground">
              {t("templates.variables.noMatches")}
            </p>
          ) : (
            filteredVars.map((spec) => {
              const isCopied = copiedPath === spec.path;
              return (
                <Button
                  key={spec.path}
                  type="button"
                  variant="ghost"
                  onClick={() => void handleVariableClick(spec)}
                  className="h-auto w-full justify-between gap-2 rounded-md px-2 py-1.5 text-start font-normal sm:h-auto"
                >
                  <span className="min-w-0">
                    <span className="block truncate font-mono text-[0.72rem] font-medium text-foreground">
                      {spec.token}
                    </span>
                    <span className="block truncate text-[0.68rem] text-muted-foreground">
                      {spec.descriptionKey
                        ? t(spec.descriptionKey, { defaultValue: spec.description })
                        : spec.description}
                    </span>
                  </span>
                  {isCopied ? (
                    <Check
                      className="size-3.5 shrink-0 text-success-foreground"
                      strokeWidth={2}
                      aria-hidden="true"
                    />
                  ) : null}
                </Button>
              );
            })
          )}
        </div>
      </section>
    </aside>
  );
}
