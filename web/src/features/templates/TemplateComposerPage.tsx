import {
  closestCenter,
  type CollisionDetection,
  DndContext,
  type DragEndEvent,
  DragOverlay,
  type DragStartEvent,
  KeyboardSensor,
  PointerSensor,
  pointerWithin,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import { sortableKeyboardCoordinates } from "@dnd-kit/sortable";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  Copy,
  History,
  RotateCcw,
  Save,
  SlidersHorizontal,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverPopup, PopoverTrigger } from "@/components/ui/popover";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { ChannelBrandIcon } from "@/components/watchpost/ChannelBrandIcon";
import { CopyButton } from "@/components/watchpost/CopyButton";
import { EmptyPanel } from "@/components/watchpost/EmptyPanel";
import { FormField, OptionSelect } from "@/components/watchpost/FormControls";
import { QueryErrorPanel } from "@/components/watchpost/QueryErrorPanel";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { useToast } from "@/components/watchpost/ToastBridge";
import { useViewNavigate } from "@/components/watchpost/viewTransition";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { cn } from "@/lib/utils";
import { BlockCanvas } from "./BlockCanvas";
import {
  type BlockType,
  cloneBlock,
  type ContentTemplate,
  createBlock,
  createStarterTemplate,
  findUndeclaredInBlock,
  findUndeclaredInText,
  normalizeBlocks,
  reorderBlocks,
} from "./blockModel";
import { BLOCK_ICONS, BlockPalette } from "./BlockPalette";
import { CodeTemplateEditor } from "./CodeTemplateEditor";
import { EmailPreviewPane } from "./EmailPreviewPane";
import { ImPlatformPreview } from "./ImPlatformPreview";
import { ImStructuredCardEditor } from "./ImStructuredCardEditor";
import { RevisionHistoryDrawer } from "./RevisionHistoryDrawer";
import {
  DEFAULT_IM_MARKDOWN,
  DEFAULT_IM_RAW_JSON,
  DEFAULT_SUMMARY_FIELDS,
  DEFAULT_WEBHOOK_JSON,
  IM_DRIVERS,
  type ImPreviewDriver,
  normalizeSummaryFields,
} from "./studioPresets";
import {
  buildDeclaredVariablesList,
  fileEventToContext,
  SAMPLE_CONTEXT_PRESETS,
} from "./variableCatalog";
import { VariableTextField } from "./VariableTextField";

type RenderOutput = Schemas["RenderOutput"];
type MobilePane = "palette" | "canvas" | "preview";

function slugifyKey(name: string): string {
  return name
    .toLowerCase()
    .trim()
    .replaceAll(/[^a-z0-9]+/g, "-")
    .replaceAll(/^-+|-+$/g, "")
    .slice(0, 48);
}

export function TemplateComposerPage() {
  const { id } = useParams();
  const [searchParams] = useSearchParams();
  const isNew = !id || id === "new";
  const rawCategory = searchParams.get("category");
  const initialCategory: "email" | "im" | "webhook" =
    rawCategory === "im" || rawCategory === "webhook" ? rawCategory : "email";

  const { t } = useTranslation();
  const viewNavigate = useViewNavigate();
  const templateQuery = useQuery({
    queryKey: ["templates", "detail", id],
    enabled: !isNew,
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/templates/{id}", { params: { path: { id: id ?? "" } } })),
  });

  if (!isNew && templateQuery.isLoading) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-14 w-full" />
        <div className="grid grid-cols-1 gap-4 xl:grid-cols-[13.5rem_minmax(0,1fr)_minmax(21rem,25.5rem)] 2xl:grid-cols-[15rem_minmax(0,1fr)_minmax(24rem,30rem)]">
          <Skeleton className="h-[560px] w-full" />
          <Skeleton className="h-[560px] w-full" />
          <Skeleton className="h-[560px] w-full" />
        </div>
      </div>
    );
  }

  if (!isNew && templateQuery.isError) {
    return (
      <div className="flex flex-col gap-6">
        <div>
          <Button
            variant="ghost"
            size="sm"
            render={
              <Link
                to="/templates"
                onClick={(e) => {
                  if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
                  e.preventDefault();
                  viewNavigate("/templates", "backward");
                }}
              />
            }
          >
            <ArrowLeft aria-hidden="true" />
            <span>{t("templates.backToList")}</span>
          </Button>
        </div>
        <QueryErrorPanel
          error={templateQuery.error}
          onRetry={() => void templateQuery.refetch()}
          isRetrying={templateQuery.isFetching}
        />
      </div>
    );
  }

  if (!isNew && !templateQuery.data) {
    return (
      <div className="flex flex-col gap-6">
        <div>
          <Button
            variant="ghost"
            size="sm"
            render={
              <Link
                to="/templates"
                onClick={(e) => {
                  if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
                  e.preventDefault();
                  viewNavigate("/templates", "backward");
                }}
              />
            }
          >
            <ArrowLeft aria-hidden="true" />
            <span>{t("templates.backToList")}</span>
          </Button>
        </div>
        <EmptyPanel
          icon={<AlertCircle className="size-5" strokeWidth={1.75} />}
          title={t("templates.notFound")}
          description={t("errors.ERR_NOT_FOUND")}
        />
      </div>
    );
  }

  const initialTemplate: ContentTemplate = (() => {
    if (!isNew) return templateQuery.data!;
    const starter = createStarterTemplate(initialCategory);
    if (initialCategory === "im") {
      return {
        ...starter,
        mode: "structured",
        format_config: { tone: "info", summary_fields: [...DEFAULT_SUMMARY_FIELDS] },
        markdown_tpl: starter.markdown_tpl || DEFAULT_IM_MARKDOWN,
        json_tpl: starter.json_tpl || DEFAULT_IM_RAW_JSON.feishu,
      };
    }
    if (initialCategory === "webhook") {
      return {
        ...starter,
        mode: "raw_json",
        json_tpl: starter.json_tpl || DEFAULT_WEBHOOK_JSON,
      };
    }
    return starter;
  })();
  // Key strictly by template ID (never version) so Save/Rollback/refetch preserves editor focus, draft, and lab state.
  const editorKey = isNew ? `new-${initialCategory}` : (id ?? "new");

  return (
    <TemplateComposerWorkspace key={editorKey} isNew={isNew} initialTemplate={initialTemplate} />
  );
}

interface WorkspaceProps {
  isNew: boolean;
  initialTemplate: ContentTemplate;
}

function TemplateComposerWorkspace({ isNew, initialTemplate }: WorkspaceProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;
  const { canOperate } = useAuth();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const viewNavigate = useViewNavigate();

  const [draft, setDraft] = useState<ContentTemplate>(() => ({
    ...initialTemplate,
    blocks: normalizeBlocks(initialTemplate.blocks),
  }));
  const [keyTouched, setKeyTouched] = useState(!isNew);
  const [dirty, setDirty] = useState(false);
  const [selectedBlockId, setSelectedBlockId] = useState<string | null>(
    () => normalizeBlocks(initialTemplate.blocks)[0]?.id ?? null,
  );
  const [mobilePane, setMobilePane] = useState<MobilePane>("canvas");
  const [revisionsOpen, setRevisionsOpen] = useState(false);
  const [liveAnnouncement, setLiveAnnouncement] = useState("");
  const [activeDragLabel, setActiveDragLabel] = useState<{ type: BlockType; label: string } | null>(
    null,
  );

  // Sample / Real FileContext & Variables lab state
  const [contextSource, setContextSource] = useState<"sample" | "event">("sample");
  const [selectedPresetId, setSelectedPresetId] = useState(SAMPLE_CONTEXT_PRESETS[0].id);
  const [selectedEventId, setSelectedEventId] = useState("");
  const [varsJson, setVarsJson] = useState(() =>
    JSON.stringify(SAMPLE_CONTEXT_PRESETS[0].variables, null, 2),
  );
  const [lastValidVars, setLastValidVars] = useState<Record<string, unknown>>(() => ({
    ...SAMPLE_CONTEXT_PRESETS[0].variables,
  }));

  const [renderOutput, setRenderOutput] = useState<RenderOutput | null>(null);
  const [imPreviewDriver, setImPreviewDriver] = useState<ImPreviewDriver>("feishu");
  const [imPreviewPayload, setImPreviewPayload] = useState<unknown>(null);
  const [imAdaptedMarkdown, setImAdaptedMarkdown] = useState("");
  const [isCompiling, setIsCompiling] = useState(false);
  const [compileError, setCompileError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const previewSeqRef = useRef(0);

  const imTone =
    typeof draft.format_config?.tone === "string" && draft.format_config.tone
      ? draft.format_config.tone
      : "info";
  const imSummaryFields = useMemo(() => {
    const raw = draft.format_config?.summary_fields;
    if (Array.isArray(raw) && raw.every((x) => typeof x === "string")) {
      return normalizeSummaryFields(raw as string[]);
    }
    return DEFAULT_SUMMARY_FIELDS;
  }, [draft.format_config]);

  useEffect(() => {
    const title = draft.name.trim() || (isNew ? t("templates.newTitle") : t("templates.editTitle"));
    document.title = `${title} · Watchpost`;
  }, [draft.name, isNew, t]);

  useEffect(() => {
    if (!dirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);

  const eventsQuery = useQuery({
    queryKey: ["events", "composer-picker"],
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/events", { params: { query: { limit: 20, offset: 0 } } })),
  });

  const revisionsQuery = useQuery({
    queryKey: ["templates", "revisions", draft.id],
    enabled: !isNew && Boolean(draft.id) && revisionsOpen,
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/templates/{id}/revisions", {
          params: { path: { id: draft.id ?? "" } },
        }),
      ),
  });

  const events = useMemo(() => eventsQuery.data?.items ?? [], [eventsQuery.data?.items]);
  const effectiveEventId = selectedEventId || events[0]?.id || "";

  const parseVarsObject = (raw: string): Record<string, unknown> | null => {
    const trimmed = raw.trim();
    if (!trimmed) return {};
    try {
      const parsed = JSON.parse(trimmed) as unknown;
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
      return parsed as Record<string, unknown>;
    } catch {
      return null;
    }
  };
  const parsedVars = useMemo(() => parseVarsObject(varsJson), [varsJson]);
  const varsInvalid = parsedVars === null;
  const effectiveVars = parsedVars ?? lastValidVars;
  const varsError = varsInvalid ? t("templates.preview.invalidVarsJson") : null;
  const handleVarsJsonChange = (nextRaw: string) => {
    setVarsJson(nextRaw);
    const parsed = parseVarsObject(nextRaw);
    if (parsed !== null) {
      setLastValidVars(parsed);
    }
  };

  const selectedEvent = useMemo(
    () =>
      contextSource === "event" ? (events.find((e) => e.id === effectiveEventId) ?? null) : null,
    [contextSource, effectiveEventId, events],
  );

  const activeFileContext = useMemo(() => {
    if (selectedEvent) return fileEventToContext(selectedEvent);
    const preset =
      SAMPLE_CONTEXT_PRESETS.find((p) => p.id === selectedPresetId) ?? SAMPLE_CONTEXT_PRESETS[0];
    return { file: preset.file, attachments: preset.attachments };
  }, [selectedEvent, selectedPresetId]);

  const variablesCatalog = useMemo(
    () => buildDeclaredVariablesList(effectiveVars, false),
    [effectiveVars],
  );

  // Instant client-side undeclared variable detection merged with server compilation result
  const undeclaredVariables = useMemo(() => {
    const found = new Set<string>(compileError ? [] : (renderOutput?.undeclared_variables ?? []));
    for (const v of findUndeclaredInText(draft.subject_tpl ?? "", effectiveVars)) {
      found.add(v);
    }
    if (draft.mode === "blocks") {
      for (const blk of draft.blocks ?? []) {
        for (const v of findUndeclaredInBlock(blk, effectiveVars)) {
          found.add(v);
        }
      }
    } else if (draft.mode === "markdown" || draft.mode === "structured") {
      for (const v of findUndeclaredInText(draft.markdown_tpl ?? "", effectiveVars)) {
        found.add(v);
      }
    } else if (draft.mode === "html") {
      for (const v of findUndeclaredInText(draft.html_tpl ?? "", effectiveVars)) {
        found.add(v);
      }
      for (const v of findUndeclaredInText(draft.text_tpl ?? "", effectiveVars)) {
        found.add(v);
      }
    } else if (draft.mode === "raw_json") {
      for (const v of findUndeclaredInText(draft.json_tpl ?? "", effectiveVars)) {
        found.add(v);
      }
    }
    return [...found].toSorted();
  }, [compileError, draft, effectiveVars, renderOutput?.undeclared_variables]);

  // Debounced live server preview compilation with AbortController cancellation
  useEffect(() => {
    const seq = previewSeqRef.current + 1;
    previewSeqRef.current = seq;
    const controller = new AbortController();

    const timer = window.setTimeout(async () => {
      setIsCompiling(true);
      try {
        if (draft.category === "im") {
          const imFormatMode =
            draft.mode === "structured" || draft.mode === "markdown" || draft.mode === "raw_json"
              ? draft.mode
              : "structured";
          const includeDownloadLink = imSummaryFields.includes("download_url");
          const previewAttachments = activeFileContext.attachments.map((att, idx) =>
            includeDownloadLink
              ? {
                  ...att,
                  download_url:
                    att.download_url ||
                    (idx === 0
                      ? "https://watchpost.local/d/tok_preview"
                      : `https://watchpost.local/d/tok_preview_${idx + 1}`),
                }
              : { ...att, download_url: undefined },
          );
          const res = unwrap(
            await api.POST("/api/v1/composer/preview", {
              body: {
                driver: imPreviewDriver,
                format_mode: imFormatMode,
                subject: draft.subject_tpl || "{{ rule.name }}",
                markdown_template: draft.markdown_tpl || DEFAULT_IM_MARKDOWN,
                raw_json_template: draft.json_tpl || DEFAULT_IM_RAW_JSON[imPreviewDriver],
                summary_fields: imSummaryFields,
                target_config: {
                  tone: imTone,
                  locale,
                  include_download_link: includeDownloadLink,
                },
                file: activeFileContext.file,
                attachments: previewAttachments,
                variables: effectiveVars,
              },
              signal: controller.signal,
            }),
          );
          if (previewSeqRef.current !== seq) return;
          setImPreviewPayload(res.payload ?? null);
          setImAdaptedMarkdown(res.adapted_markdown ?? "");
          setCompileError(null);
        } else {
          const res = unwrap(
            await api.POST("/api/v1/templates/preview", {
              body: {
                template: {
                  ...draft,
                  key: draft.key.trim() || "preview-draft",
                  name: draft.name.trim() || "Preview Draft",
                },
                file: activeFileContext.file,
                attachments: activeFileContext.attachments,
                variables: effectiveVars,
              },
              signal: controller.signal,
            }),
          );
          if (previewSeqRef.current !== seq) return;
          setRenderOutput(res);
          setCompileError(null);
        }
      } catch (err) {
        if (controller.signal.aborted || previewSeqRef.current !== seq) return;
        const apiErr = toApiError(err);
        setCompileError(apiErr.message || translateErrorCode(apiErr.code, apiErr.message));
      } finally {
        if (!controller.signal.aborted && previewSeqRef.current === seq) {
          setIsCompiling(false);
        }
      }
    }, 220);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [activeFileContext, draft, effectiveVars, imPreviewDriver, imSummaryFields, imTone, locale]);

  const updateDraft = (updater: (prev: ContentTemplate) => ContentTemplate) => {
    setDraft((prev) => updater(prev));
    setDirty(true);
  };

  const announce = (msg: string) => {
    setLiveAnnouncement("");
    requestAnimationFrame(() => setLiveAnnouncement(msg));
  };

  const handleCategoryChange = (nextCategory: string) => {
    if (
      isNew &&
      (nextCategory === "email" || nextCategory === "im" || nextCategory === "webhook")
    ) {
      const starter = createStarterTemplate(nextCategory);
      updateDraft((prev) => ({
        ...starter,
        name: prev.name,
        key: prev.key,
        ...(nextCategory === "im"
          ? {
              mode: "structured",
              format_config: { tone: "info", summary_fields: [...DEFAULT_SUMMARY_FIELDS] },
              markdown_tpl: starter.markdown_tpl || DEFAULT_IM_MARKDOWN,
              json_tpl: starter.json_tpl || DEFAULT_IM_RAW_JSON[imPreviewDriver],
            }
          : nextCategory === "webhook"
            ? {
                mode: "raw_json",
                json_tpl: starter.json_tpl || DEFAULT_WEBHOOK_JSON,
              }
            : {}),
      }));
      setSelectedBlockId(starter.blocks?.[0]?.id ?? null);
      return;
    }
    updateDraft((prev) => {
      let nextMode = prev.mode;
      if (nextCategory === "email" && !["blocks", "markdown", "html"].includes(nextMode)) {
        nextMode = "blocks";
      } else if (
        nextCategory === "im" &&
        !["structured", "markdown", "raw_json"].includes(nextMode)
      ) {
        nextMode = "markdown";
      } else if (nextCategory === "webhook") {
        nextMode = "raw_json";
      }
      return { ...prev, category: nextCategory, mode: nextMode };
    });
  };

  const availableModes = useMemo(() => {
    if (draft.category === "email") {
      return [
        { value: "blocks", label: t("templates.modes.blocks") },
        { value: "markdown", label: t("templates.modes.markdown") },
        { value: "html", label: t("templates.modes.html") },
      ];
    }
    if (draft.category === "im") {
      return [
        { value: "structured", label: t("templates.modes.structured") },
        { value: "markdown", label: t("templates.modes.markdown") },
        { value: "raw_json", label: t("templates.modes.raw_json") },
      ];
    }
    return [{ value: "raw_json", label: t("templates.modes.raw_json") }];
  }, [draft.category, t]);

  const categoryOptions = useMemo(
    () => [
      { value: "email", label: t("categories.email") },
      { value: "im", label: t("categories.im") },
      { value: "webhook", label: t("categories.webhook") },
    ],
    [t],
  );

  const themeOptions = useMemo(
    () => [
      { value: "clean", label: t("templates.themes.clean") },
      { value: "technical", label: t("templates.themes.technical") },
      { value: "branded", label: t("templates.themes.branded") },
    ],
    [t],
  );

  const blocks = draft.blocks ?? [];

  const handleAddBlock = (type: BlockType, insertAtIndex?: number) => {
    if (!canOperate) return;
    const newBlock = createBlock(type);
    updateDraft((prev) => {
      const current = prev.blocks ?? [];
      const selectedIdx = selectedBlockId ? current.findIndex((b) => b.id === selectedBlockId) : -1;
      const idx =
        insertAtIndex !== undefined
          ? Math.max(0, Math.min(insertAtIndex, current.length))
          : selectedIdx >= 0
            ? selectedIdx + 1
            : current.length;
      const nextBlocks = [...current];
      nextBlocks.splice(idx, 0, newBlock);
      return { ...prev, blocks: nextBlocks };
    });
    setSelectedBlockId(newBlock.id);
    setMobilePane("canvas");
    announce(t("templates.blocks.announcedAdded", { type: t(`templates.blocks.${type}.label`) }));
  };

  const handleUpdateBlockProps = (blockId: string, nextProps: Record<string, unknown>) => {
    updateDraft((prev) => ({
      ...prev,
      blocks: (prev.blocks ?? []).map((b) => (b.id === blockId ? { ...b, props: nextProps } : b)),
    }));
  };

  const handleMoveBlock = (fromIdx: number, toIdx: number) => {
    const movedBlock = blocks[fromIdx];
    if (!movedBlock || toIdx < 0 || toIdx >= blocks.length) return;
    updateDraft((prev) => ({
      ...prev,
      blocks: reorderBlocks(prev.blocks ?? [], fromIdx, toIdx),
    }));
    announce(
      t("templates.blocks.announcedMoved", {
        type: t(`templates.blocks.${movedBlock.type}.label`, { defaultValue: movedBlock.type }),
        position: toIdx + 1,
      }),
    );
  };

  const handleDuplicateBlock = (blockId: string) => {
    const idx = blocks.findIndex((b) => b.id === blockId);
    if (idx === -1) return;
    const copy = cloneBlock(blocks[idx]);
    updateDraft((prev) => {
      const list = [...(prev.blocks ?? [])];
      list.splice(idx + 1, 0, copy);
      return { ...prev, blocks: list };
    });
    setSelectedBlockId(copy.id);
    announce(
      t("templates.blocks.announcedAdded", {
        type: t(`templates.blocks.${copy.type}.label`, { defaultValue: copy.type }),
      }),
    );
  };

  const handleDeleteBlock = (blockId: string) => {
    const target = blocks.find((b) => b.id === blockId);
    updateDraft((prev) => ({
      ...prev,
      blocks: (prev.blocks ?? []).filter((b) => b.id !== blockId),
    }));
    if (selectedBlockId === blockId) {
      setSelectedBlockId(null);
    }
    if (target) {
      announce(
        t("templates.blocks.announcedRemoved", {
          type: t(`templates.blocks.${target.type}.label`, { defaultValue: target.type }),
        }),
      );
    }
  };

  const handleAddMissingVars = (paths: string[]) => {
    const next = { ...effectiveVars };
    for (const fullPath of paths) {
      if (!fullPath.startsWith("vars.")) continue;
      const key = fullPath.slice(5).split(".")[0];
      if (key && !(key in next)) {
        next[key] = `sample_${key}`;
      }
    }
    handleVarsJsonChange(JSON.stringify(next, null, 2));
  };

  // @dnd-kit sensors (Pointer + accessible KeyboardSensor)
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  // Require pointer-within-canvas for palette drops so releasing outside the canvas cancels cleanly.
  const collisionDetection: CollisionDetection = (args) => {
    const activeData = args.active.data.current as { origin?: string } | undefined;
    if (activeData?.origin === "palette") {
      return pointerWithin(args);
    }
    return closestCenter(args);
  };

  const handleDragStart = (event: DragStartEvent) => {
    const data = event.active.data.current as
      | { origin?: string; blockType?: BlockType; index?: number }
      | undefined;
    if (data?.origin === "palette" && data.blockType) {
      setActiveDragLabel({
        type: data.blockType,
        label: t(`templates.blocks.${data.blockType}.label`),
      });
    } else {
      const blk = blocks.find((b) => b.id === event.active.id);
      if (blk) {
        const bType = blk.type as BlockType;
        setActiveDragLabel({
          type: bType,
          label: t(`templates.blocks.${bType}.label`, { defaultValue: bType }),
        });
      }
    }
  };

  const handleDragCancel = () => {
    setActiveDragLabel(null);
  };

  const handleDragEnd = (event: DragEndEvent) => {
    setActiveDragLabel(null);
    const { active, over } = event;
    if (!over) return;

    const activeData = active.data.current as
      | { origin?: string; blockType?: BlockType }
      | undefined;

    if (activeData?.origin === "palette" && activeData.blockType) {
      const overIdx = blocks.findIndex((b) => b.id === over.id);
      handleAddBlock(activeData.blockType, overIdx >= 0 ? overIdx : blocks.length);
      return;
    }

    if (active.id !== over.id) {
      const oldIdx = blocks.findIndex((b) => b.id === active.id);
      const newIdx = blocks.findIndex((b) => b.id === over.id);
      if (oldIdx !== -1 && newIdx !== -1) {
        handleMoveBlock(oldIdx, newIdx);
      }
    }
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      const cleaned: ContentTemplate = {
        ...draft,
        name: draft.name.trim(),
        key: draft.key.trim(),
        theme: draft.theme || "clean",
      };
      if (isNew) {
        return unwrap(await api.POST("/api/v1/templates", { body: cleaned }));
      }
      return unwrap(
        await api.PUT("/api/v1/templates/{id}", {
          params: { path: { id: draft.id ?? "" } },
          body: cleaned,
        }),
      );
    },
    onSuccess: (saved) => {
      const normalized = { ...saved, blocks: normalizeBlocks(saved.blocks) };
      if (saved.id) {
        queryClient.setQueryData(["templates", "detail", saved.id], normalized);
        void queryClient.invalidateQueries({ queryKey: ["templates", "revisions", saved.id] });
      }
      void queryClient.invalidateQueries({ queryKey: ["templates"], exact: true });
      setDraft(normalized);
      setDirty(false);
      if (isNew && saved.id) {
        pushToast(t("templates.createdToast"), "success");
        navigate(`/templates/${saved.id}`, { replace: true });
      } else {
        pushToast(t("templates.savedToast", { version: saved.version ?? 1 }), "success");
      }
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      const msg = translateErrorCode(apiErr.code, apiErr.message, apiErr.params);
      if (apiErr.field) {
        setFieldErrors({ [apiErr.field]: msg });
      }
      pushToast(msg, "error");
    },
  });

  const duplicateMutation = useMutation({
    mutationFn: async () =>
      unwrap(
        await api.POST("/api/v1/templates/{id}/duplicate", {
          params: { path: { id: draft.id ?? "" } },
          body: {},
        }),
      ),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: ["templates"] });
      pushToast(t("templates.duplicatedToast"), "success");
      if (created.id) {
        viewNavigate(`/templates/${created.id}`, "forward");
      }
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      const msg = translateErrorCode(apiErr.code, apiErr.message, apiErr.params);
      if (apiErr.field) {
        setFieldErrors({ [apiErr.field]: msg });
      }
      pushToast(msg, "error");
    },
  });

  const rollbackMutation = useMutation({
    mutationFn: async (version: number) =>
      unwrap(
        await api.POST("/api/v1/templates/{id}/rollback", {
          params: { path: { id: draft.id ?? "" } },
          body: { version },
        }),
      ),
    onSuccess: (restored, version) => {
      const normalized = { ...restored, blocks: normalizeBlocks(restored.blocks) };
      if (restored.id) {
        queryClient.setQueryData(["templates", "detail", restored.id], normalized);
        void queryClient.invalidateQueries({ queryKey: ["templates", "revisions", restored.id] });
      }
      void queryClient.invalidateQueries({ queryKey: ["templates"], exact: true });
      setDraft(normalized);
      setDirty(false);
      setRevisionsOpen(false);
      pushToast(t("templates.rolledBackToast", { version }), "success");
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      const msg = translateErrorCode(apiErr.code, apiErr.message, apiErr.params);
      if (apiErr.field) {
        setFieldErrors({ [apiErr.field]: msg });
      }
      pushToast(msg, "error");
    },
  });

  const handleSave = () => {
    setFieldErrors({});
    if (!draft.name.trim()) {
      const msg = translateErrorCode("ERR_VALIDATION", "is required", { field: "name" });
      setFieldErrors({ name: msg });
      pushToast(msg, "error");
      return;
    }
    if (isNew && !draft.key.trim()) {
      const msg = translateErrorCode("ERR_VALIDATION", "is required", { field: "key" });
      setFieldErrors({ key: msg });
      pushToast(msg, "error");
      return;
    }
    saveMutation.mutate();
  };

  const isUntouchedImJsonPreset = (raw?: string) => {
    const trimmed = (raw ?? "").trim();
    if (!trimmed) return true;
    return Object.values(DEFAULT_IM_RAW_JSON).some((preset) => preset.trim() === trimmed);
  };

  const handleImPreviewDriverChange = (nextDriver: ImPreviewDriver) => {
    setImPreviewDriver(nextDriver);
    if (
      draft.category === "im" &&
      draft.mode === "raw_json" &&
      isUntouchedImJsonPreset(draft.json_tpl)
    ) {
      setDraft((prev) => ({
        ...prev,
        json_tpl: DEFAULT_IM_RAW_JSON[nextDriver],
      }));
    }
  };

  const renderContextLabPopover = () => (
    <Popover>
      <PopoverTrigger render={<Button type="button" variant="outline" size="xs" />}>
        <SlidersHorizontal aria-hidden="true" />
        <span>{t("templates.preview.contextButton")}</span>
      </PopoverTrigger>
      <PopoverPopup align="end" className="w-80 p-3.5">
        <div className="flex flex-col gap-3">
          <p className="text-xs font-semibold text-foreground">
            {t("templates.preview.contextTitle")}
          </p>
          <SegmentedTabs
            size="sm"
            ariaLabel={t("templates.preview.contextTitle")}
            value={contextSource}
            onChange={setContextSource}
            options={[
              { value: "sample", label: t("templates.preview.sourceSample") },
              { value: "event", label: t("templates.preview.sourceEvent") },
            ]}
          />
          {contextSource === "sample" ? (
            <FormField id="lab-preset" label={t("templates.preview.presetLabel")}>
              <OptionSelect
                id="lab-preset"
                value={selectedPresetId}
                onValueChange={(presetId) => {
                  setSelectedPresetId(presetId);
                  const found = SAMPLE_CONTEXT_PRESETS.find((p) => p.id === presetId);
                  if (found) handleVarsJsonChange(JSON.stringify(found.variables, null, 2));
                }}
                options={SAMPLE_CONTEXT_PRESETS.map((p) => ({
                  value: p.id,
                  label: t(p.labelKey, { defaultValue: p.label }),
                }))}
              />
            </FormField>
          ) : events.length === 0 ? (
            <p className="text-xs text-muted-foreground">{t("templates.preview.noEventsHint")}</p>
          ) : (
            <FormField id="lab-event" label={t("templates.preview.eventLabel")}>
              <OptionSelect
                id="lab-event"
                value={effectiveEventId}
                onValueChange={setSelectedEventId}
                options={events.map((ev) => ({
                  value: ev.id,
                  label: ev.relative_path || ev.path,
                }))}
              />
            </FormField>
          )}
          <FormField
            id="lab-vars"
            label={t("templates.preview.variablesLabel")}
            hint={t("templates.preview.variablesHint")}
            error={varsError ?? undefined}
          >
            <Textarea
              id="lab-vars"
              rows={4}
              className="font-mono text-xs"
              value={varsJson}
              onChange={(e) => handleVarsJsonChange(e.target.value)}
            />
          </FormField>
        </div>
      </PopoverPopup>
    </Popover>
  );

  const renderUndeclaredAlert = () =>
    undeclaredVariables.length > 0 ? (
      <Alert variant="warning">
        <AlertTriangle aria-hidden="true" />
        <AlertTitle>
          {undeclaredVariables.length === 1
            ? t("templates.warnings.undeclaredTitle", { count: 1 })
            : t("templates.warnings.undeclaredTitlePlural", { count: undeclaredVariables.length })}
        </AlertTitle>
        <AlertDescription className="flex flex-col gap-2">
          <div className="flex flex-wrap gap-1.5">
            {undeclaredVariables.map((v) => (
              <code
                key={v}
                className="rounded border border-warning/40 bg-warning/10 px-1.5 py-0.5 font-mono text-[11px]"
              >
                {`{{ ${v} }}`}
              </code>
            ))}
          </div>
          {undeclaredVariables.some((v) => v.startsWith("vars.")) ? (
            <Button
              type="button"
              variant="outline"
              size="xs"
              className="w-fit"
              onClick={() => handleAddMissingVars(undeclaredVariables)}
            >
              {t("templates.warnings.addMissingVars")}
            </Button>
          ) : null}
        </AlertDescription>
      </Alert>
    ) : null;

  const DragIcon = activeDragLabel ? BLOCK_ICONS[activeDragLabel.type] : null;
  const isBlocksMode = draft.category === "email" && draft.mode === "blocks";

  return (
    <div className="flex flex-col gap-4">
      {/* Studio Command Bar */}
      <header className="wp-grid-frame flex flex-col gap-3 px-4 py-3.5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Button
              variant="ghost"
              size="sm"
              render={
                <Link
                  to="/templates"
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
                    e.preventDefault();
                    viewNavigate("/templates", "backward");
                  }}
                />
              }
            >
              <ArrowLeft aria-hidden="true" />
              <span>{t("templates.backToList")}</span>
            </Button>
            <Separator orientation="vertical" className="h-4" />
            <h1 className="truncate text-lg font-semibold tracking-tight text-foreground">
              {draft.name.trim() || (isNew ? t("templates.newTitle") : t("templates.editTitle"))}
            </h1>
            {!isNew ? (
              <Badge variant="outline" className="wp-tabular">
                {t("templates.versionBadge", { version: draft.version ?? 1 })}
              </Badge>
            ) : null}
            {draft.is_builtin ? <Badge variant="info">{t("templates.builtinBadge")}</Badge> : null}
            {dirty ? <Badge variant="warning">{t("templates.unsavedBadge")}</Badge> : null}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {!isNew ? (
              <Button variant="outline" size="sm" onClick={() => setRevisionsOpen(true)}>
                <History aria-hidden="true" />
                <span>{t("templates.revisions.button")}</span>
              </Button>
            ) : null}
            {!isNew && canOperate ? (
              <Button
                variant="outline"
                size="sm"
                loading={duplicateMutation.isPending}
                onClick={() => duplicateMutation.mutate()}
              >
                <Copy aria-hidden="true" />
                <span>{t("common.duplicate")}</span>
              </Button>
            ) : null}
            {canOperate ? (
              <Button size="sm" loading={saveMutation.isPending} onClick={handleSave}>
                <Save aria-hidden="true" />
                <span>{isNew ? t("templates.create") : t("common.save")}</span>
              </Button>
            ) : null}
          </div>
        </div>

        {/* Metadata & Mode Controls Row */}
        <div className="grid grid-cols-1 gap-3 border-t border-border pt-3 sm:grid-cols-2 lg:grid-cols-5">
          <FormField
            id="tpl-name"
            label={t("templates.nameLabel")}
            error={fieldErrors.name}
            required
          >
            <Input
              id="tpl-name"
              disabled={!canOperate}
              aria-invalid={Boolean(fieldErrors.name) || undefined}
              placeholder={t("templates.namePlaceholder")}
              value={draft.name}
              onChange={(e) => {
                const nextName = e.target.value;
                setFieldErrors((prev) => ({ ...prev, name: "" }));
                updateDraft((prev) => ({
                  ...prev,
                  name: nextName,
                  key: isNew && !keyTouched ? slugifyKey(nextName) : prev.key,
                }));
              }}
            />
          </FormField>

          <FormField
            id="tpl-key"
            label={t("templates.keyLabel")}
            error={fieldErrors.key}
            required={isNew}
          >
            <Input
              id="tpl-key"
              disabled={!isNew || !canOperate}
              aria-invalid={Boolean(fieldErrors.key) || undefined}
              className="font-mono"
              placeholder={t("templates.keyPlaceholder")}
              value={draft.key}
              onChange={(e) => {
                setKeyTouched(true);
                setFieldErrors((prev) => ({ ...prev, key: "" }));
                updateDraft((prev) => ({ ...prev, key: e.target.value }));
              }}
            />
          </FormField>

          <FormField id="tpl-category" label={t("templates.categoryLabel")}>
            <OptionSelect
              id="tpl-category"
              disabled={!isNew || !canOperate}
              value={draft.category}
              onValueChange={handleCategoryChange}
              options={categoryOptions}
            />
          </FormField>

          <FormField id="tpl-mode" label={t("templates.modeLabel")}>
            <OptionSelect
              id="tpl-mode"
              disabled={!canOperate}
              value={draft.mode}
              onValueChange={(v) => updateDraft((prev) => ({ ...prev, mode: v }))}
              options={availableModes}
            />
          </FormField>

          {draft.category === "email" ? (
            <FormField id="tpl-theme" label={t("templates.themeLabel")}>
              <OptionSelect
                id="tpl-theme"
                disabled={!canOperate}
                value={draft.theme || "clean"}
                onValueChange={(v) => updateDraft((prev) => ({ ...prev, theme: v }))}
                options={themeOptions}
              />
            </FormField>
          ) : null}
        </div>
      </header>

      {/* Responsive pane switcher below xl */}
      <div className="xl:hidden">
        <SegmentedTabs
          ariaLabel={t("templates.panes.canvas")}
          value={mobilePane}
          onChange={setMobilePane}
          options={[
            { value: "palette", label: t("templates.panes.palette") },
            { value: "canvas", label: t("templates.panes.canvas") },
            { value: "preview", label: t("templates.panes.preview") },
          ]}
        />
      </div>

      {/* Live region announcing block additions/moves/deletions */}
      <output aria-live="polite" className="visually-hidden">
        {liveAnnouncement}
      </output>

      {/* 3-Pane Visual Content Composer Workspace */}
      <DndContext
        sensors={sensors}
        collisionDetection={collisionDetection}
        onDragStart={handleDragStart}
        onDragCancel={handleDragCancel}
        onDragEnd={handleDragEnd}
      >
        <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-[13.5rem_minmax(0,1fr)_minmax(21rem,25.5rem)] 2xl:grid-cols-[15rem_minmax(0,1fr)_minmax(24rem,30rem)]">
          {/* Pane 1: Block Library & Variables */}
          <div className={cn("min-w-0", mobilePane !== "palette" && "hidden xl:block")}>
            <BlockPalette
              showBlocks={isBlocksMode}
              disabled={!canOperate}
              variables={variablesCatalog}
              onAddBlock={(type) => handleAddBlock(type)}
            />
          </div>

          {/* Pane 2: Subject + Sortable Block Canvas OR Code Editor */}
          <div
            className={cn(
              "flex min-w-0 flex-col gap-3",
              mobilePane !== "canvas" && "hidden xl:flex",
            )}
          >
            {draft.category !== "webhook" ? (
              <div className="wp-grid-frame p-3.5">
                <FormField
                  id="tpl-subject"
                  label={
                    draft.category === "im"
                      ? t("studio.im.subjectLabel")
                      : t("templates.subjectLabel")
                  }
                >
                  <VariableTextField
                    id="tpl-subject"
                    disabled={!canOperate}
                    variables={variablesCatalog}
                    placeholder={t("templates.subjectPlaceholder")}
                    value={draft.subject_tpl ?? ""}
                    onChange={(v) => updateDraft((prev) => ({ ...prev, subject_tpl: v }))}
                  />
                </FormField>
              </div>
            ) : null}

            {isBlocksMode ? (
              <BlockCanvas
                blocks={blocks}
                selectedBlockId={selectedBlockId}
                disabled={!canOperate}
                customVars={effectiveVars}
                variables={variablesCatalog}
                onSelectBlock={setSelectedBlockId}
                onUpdateBlockProps={handleUpdateBlockProps}
                onMoveBlock={handleMoveBlock}
                onDuplicateBlock={handleDuplicateBlock}
                onDeleteBlock={handleDeleteBlock}
                onAddStarterBlock={() => handleAddBlock("header", 0)}
              />
            ) : draft.category === "im" && draft.mode === "structured" ? (
              <ImStructuredCardEditor
                tone={imTone}
                summaryFields={imSummaryFields}
                disabled={!canOperate}
                onChangeTone={(nextTone) =>
                  updateDraft((prev) => ({
                    ...prev,
                    format_config: { ...(prev.format_config ?? {}), tone: nextTone },
                  }))
                }
                onChangeSummaryFields={(nextFields) =>
                  updateDraft((prev) => ({
                    ...prev,
                    format_config: { ...(prev.format_config ?? {}), summary_fields: nextFields },
                  }))
                }
              />
            ) : (
              <CodeTemplateEditor
                mode={
                  (["markdown", "html", "raw_json", "structured"].includes(draft.mode)
                    ? draft.mode
                    : "markdown") as "markdown" | "html" | "raw_json" | "structured"
                }
                markdownTpl={draft.markdown_tpl ?? ""}
                htmlTpl={draft.html_tpl ?? ""}
                textTpl={draft.text_tpl ?? ""}
                jsonTpl={draft.json_tpl ?? ""}
                disabled={!canOperate}
                variables={variablesCatalog}
                onChangeMarkdown={(v) => updateDraft((prev) => ({ ...prev, markdown_tpl: v }))}
                onChangeHtml={(v) => updateDraft((prev) => ({ ...prev, html_tpl: v }))}
                onChangeText={(v) => updateDraft((prev) => ({ ...prev, text_tpl: v }))}
                onChangeJson={(v) => updateDraft((prev) => ({ ...prev, json_tpl: v }))}
              />
            )}
          </div>

          {/* Pane 3: Live Preview & Sample/Real FileContext Lab */}
          <div className={cn("min-w-0", mobilePane !== "preview" && "hidden xl:block")}>
            {draft.category === "im" ? (
              <div className="wp-grid-frame flex flex-col gap-3 p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-foreground">
                    {t("templates.preview.title")}
                  </h2>
                  <div className="flex items-center gap-2">
                    {isCompiling ? (
                      <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
                        <Spinner className="size-3.5 text-primary" />
                        <span>{t("templates.preview.compiling")}</span>
                      </span>
                    ) : null}
                    {draft.mode === "raw_json" && canOperate ? (
                      <Button
                        type="button"
                        variant="ghost"
                        size="xs"
                        onClick={() =>
                          updateDraft((prev) => ({
                            ...prev,
                            json_tpl: DEFAULT_IM_RAW_JSON[imPreviewDriver],
                          }))
                        }
                      >
                        <RotateCcw aria-hidden="true" />
                        <span>{t("studio.im.loadDriverPreset")}</span>
                      </Button>
                    ) : null}
                    {renderContextLabPopover()}
                  </div>
                </div>

                <SegmentedTabs
                  size="sm"
                  ariaLabel={t("studio.channelGroupLabel")}
                  value={imPreviewDriver}
                  onChange={handleImPreviewDriverChange}
                  options={IM_DRIVERS.map((drv) => ({
                    value: drv,
                    label: t(`drivers.${drv}`, { defaultValue: drv }),
                    icon: <ChannelBrandIcon driver={drv} size="xs" />,
                  }))}
                />

                {renderUndeclaredAlert()}

                {compileError ? (
                  <Alert variant="error">
                    <AlertCircle aria-hidden="true" />
                    <AlertTitle>{t("templates.preview.error")}</AlertTitle>
                    <AlertDescription>{compileError}</AlertDescription>
                  </Alert>
                ) : null}

                <ImPlatformPreview
                  driver={imPreviewDriver}
                  formatMode={
                    draft.mode === "structured" ||
                    draft.mode === "markdown" ||
                    draft.mode === "raw_json"
                      ? draft.mode
                      : "structured"
                  }
                  tone={imTone}
                  locale={locale}
                  payload={imPreviewPayload}
                  adaptedMarkdown={imAdaptedMarkdown}
                />
              </div>
            ) : draft.category === "webhook" ? (
              <div className="wp-grid-frame flex flex-col gap-3 p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h2 className="text-sm font-semibold text-foreground">
                    {t("studio.webhook.payloadPreview")}
                  </h2>
                  <div className="flex items-center gap-2">
                    {isCompiling ? <Spinner className="size-3.5 text-primary" /> : null}
                    {renderContextLabPopover()}
                    <CopyButton
                      size="xs"
                      value={renderOutput?.json || renderOutput?.text || "{}"}
                    />
                  </div>
                </div>
                {renderUndeclaredAlert()}
                {compileError ? (
                  <Alert variant="error">
                    <AlertCircle aria-hidden="true" />
                    <AlertTitle>{t("templates.preview.error")}</AlertTitle>
                    <AlertDescription>{compileError}</AlertDescription>
                  </Alert>
                ) : null}
                <pre className="max-h-[520px] overflow-auto rounded-lg border border-border bg-background p-3.5 font-mono text-xs leading-relaxed text-foreground">
                  {renderOutput?.json || renderOutput?.text || "{}"}
                </pre>
              </div>
            ) : (
              <EmailPreviewPane
                category={draft.category}
                mode={draft.mode}
                renderOutput={renderOutput}
                isCompiling={isCompiling}
                compileError={compileError}
                undeclaredVariables={undeclaredVariables}
                contextSource={contextSource}
                selectedPresetId={selectedPresetId}
                selectedEventId={effectiveEventId}
                events={events}
                varsJson={varsJson}
                varsError={varsError}
                onChangeContextSource={setContextSource}
                onChangePresetId={(presetId) => {
                  setSelectedPresetId(presetId);
                  const found = SAMPLE_CONTEXT_PRESETS.find((p) => p.id === presetId);
                  if (found) handleVarsJsonChange(JSON.stringify(found.variables, null, 2));
                }}
                onChangeEventId={setSelectedEventId}
                onChangeVarsJson={handleVarsJsonChange}
                onAddMissingVars={handleAddMissingVars}
              />
            )}
          </div>
        </div>

        <DragOverlay dropAnimation={null}>
          {activeDragLabel && DragIcon ? (
            <div className="inline-flex items-center gap-2 rounded-lg border border-primary bg-popover px-3 py-2 text-xs font-semibold text-foreground shadow-lg">
              <DragIcon className="size-3.5 text-primary" strokeWidth={1.75} aria-hidden="true" />
              <span>{activeDragLabel.label}</span>
            </div>
          ) : null}
        </DragOverlay>
      </DndContext>

      {!isNew ? (
        <RevisionHistoryDrawer
          open={revisionsOpen}
          onClose={() => setRevisionsOpen(false)}
          currentTemplate={draft}
          isDirty={dirty}
          revisions={revisionsQuery.data?.items ?? []}
          loading={revisionsQuery.isLoading}
          canOperate={canOperate}
          rollingBack={rollbackMutation.isPending}
          onRollback={async (version) => {
            await rollbackMutation.mutateAsync(version);
          }}
        />
      ) : null}
    </div>
  );
}
