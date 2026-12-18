import { History, RotateCcw } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import type { Schemas } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Drawer,
  DrawerDescription,
  DrawerFooter,
  DrawerHeader,
  DrawerPanel,
  DrawerPopup,
  DrawerTitle,
} from "@/components/ui/drawer";
import { Spinner } from "@/components/ui/spinner";
import { EmptyPanel } from "@/components/watchpost/EmptyPanel";
import { ConfirmDialog } from "@/components/watchpost/ModalDialog";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { computeLineDiff, serializeTemplateForDiff } from "./blockModel";

type ContentTemplate = Schemas["ContentTemplate"];
type TemplateRevision = Schemas["TemplateRevision"];

export interface RevisionHistoryDrawerProps {
  open: boolean;
  onClose: () => void;
  currentTemplate: ContentTemplate;
  isDirty?: boolean;
  revisions: TemplateRevision[];
  loading: boolean;
  canOperate: boolean;
  rollingBack: boolean;
  onRollback: (version: number) => Promise<void> | void;
}

export function RevisionHistoryDrawer({
  open,
  onClose,
  currentTemplate,
  isDirty = false,
  revisions,
  loading,
  canOperate,
  rollingBack,
  onRollback,
}: RevisionHistoryDrawerProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;
  const currentVersion = currentTemplate.version ?? 1;

  const defaultSelected = useMemo(() => {
    const older = revisions.find((r) => r.version !== currentVersion);
    return older?.version ?? revisions[0]?.version ?? null;
  }, [revisions, currentVersion]);

  const [selectedVersionOverride, setSelectedVersionOverride] = useState<number | null>(null);
  const [confirmVersion, setConfirmVersion] = useState<number | null>(null);

  const selectedVersion =
    selectedVersionOverride !== null && revisions.some((r) => r.version === selectedVersionOverride)
      ? selectedVersionOverride
      : defaultSelected;

  const selectedRevision = revisions.find((r) => r.version === selectedVersion) ?? null;

  // Compute diff only while the drawer is open to avoid per-keystroke work on hidden DOM.
  const diff = useMemo(() => {
    if (!open || !selectedRevision) return null;
    const revText = serializeTemplateForDiff(selectedRevision.snapshot);
    const curText = serializeTemplateForDiff(currentTemplate);
    return computeLineDiff(revText, curText);
  }, [open, currentTemplate, selectedRevision]);

  const targetVersionLabel = isDirty
    ? `v${currentVersion} (${t("templates.unsavedBadge")})`
    : `v${currentVersion}`;

  return (
    <>
      <Drawer
        open={open}
        position="right"
        onOpenChange={(next) => {
          if (!next) onClose();
        }}
      >
        <DrawerPopup showCloseButton className="max-w-3xl">
          <DrawerHeader>
            <DrawerTitle>{t("templates.revisions.title")}</DrawerTitle>
            <DrawerDescription>{t("templates.revisions.subtitle")}</DrawerDescription>
          </DrawerHeader>

          <DrawerPanel>
            {loading ? (
              <div className="flex items-center gap-2.5 py-8 text-sm text-muted-foreground">
                <Spinner className="size-4 text-primary" />
                <span>{t("app.loading")}</span>
              </div>
            ) : revisions.length === 0 ? (
              <EmptyPanel
                icon={<History className="size-5" strokeWidth={1.75} />}
                title={t("templates.revisions.title")}
                description={t("templates.revisions.empty")}
              />
            ) : (
              <div className="grid grid-cols-1 gap-4 lg:grid-cols-[14rem_minmax(0,1fr)]">
                {/* Revision timeline list */}
                <nav
                  aria-label={t("templates.revisions.title")}
                  className="flex min-w-0 flex-col gap-2"
                >
                  {revisions.map((rev) => {
                    const isSelected = rev.version === selectedVersion;
                    const isCurrent = rev.version === currentVersion;
                    return (
                      <Button
                        key={rev.id}
                        type="button"
                        variant="ghost"
                        aria-current={isSelected ? "true" : undefined}
                        onClick={() => setSelectedVersionOverride(rev.version)}
                        className={cn(
                          "flex h-auto w-full shrink-0 flex-col items-start justify-start gap-1 whitespace-normal rounded-lg border px-3 py-2.5 text-start font-normal sm:h-auto",
                          isSelected
                            ? "border-primary/70 bg-primary/8"
                            : "border-border bg-muted/25 hover:bg-accent/60",
                        )}
                      >
                        <div className="flex w-full items-center justify-between gap-2">
                          <span className="wp-tabular text-xs font-semibold text-foreground">
                            v{rev.version}
                          </span>
                          {isCurrent ? (
                            <Badge variant="default" size="sm">
                              {t("templates.revisions.currentBadge")}
                            </Badge>
                          ) : (
                            <Badge variant="secondary" size="sm">
                              {t(`templates.modes.${rev.snapshot.mode}`, {
                                defaultValue: rev.snapshot.mode,
                              })}
                            </Badge>
                          )}
                        </div>
                        <span className="text-[0.72rem] text-muted-foreground">
                          {t("templates.revisions.byActor", { actor: rev.created_by || "system" })}
                        </span>
                        <span className="wp-tabular text-[0.68rem] text-muted-foreground">
                          {formatDateTime(rev.created_at, locale)}
                        </span>
                      </Button>
                    );
                  })}
                </nav>

                {/* Line diff panel */}
                <div className="flex min-w-0 flex-col gap-2.5">
                  {diff && selectedRevision ? (
                    <>
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="wp-tabular text-xs font-semibold text-foreground">
                          v{selectedRevision.version} → {targetVersionLabel}
                        </span>
                        <div className="flex items-center gap-2">
                          <Badge variant="success" size="sm">
                            {t("templates.revisions.additions", { count: diff.additions })}
                          </Badge>
                          <Badge variant="error" size="sm">
                            {t("templates.revisions.deletions", { count: diff.deletions })}
                          </Badge>
                        </div>
                      </div>

                      {diff.additions === 0 && diff.deletions === 0 ? (
                        <p className="rounded-lg border border-border bg-muted/25 px-3.5 py-6 text-center text-xs text-muted-foreground">
                          {t("templates.revisions.noChanges", {
                            selected: selectedRevision.version,
                            current: currentVersion,
                          })}
                        </p>
                      ) : (
                        <div className="max-h-[60vh] overflow-auto rounded-lg border border-border bg-background font-mono text-xs overscroll-contain">
                          {diff.lines.map((line, idx) => (
                            <div
                              key={idx}
                              className={cn(
                                "grid grid-cols-[2.25rem_2.25rem_1.25rem_minmax(0,1fr)] items-baseline px-2 py-0.5 leading-relaxed",
                                line.kind === "added" && "bg-success/10 text-success-foreground",
                                line.kind === "removed" &&
                                  "bg-destructive/10 text-destructive-foreground",
                                line.kind === "context" && "text-muted-foreground",
                              )}
                            >
                              <span className="wp-tabular select-none pe-2 text-end text-[0.68rem] opacity-65">
                                {line.oldLine ?? ""}
                              </span>
                              <span className="wp-tabular select-none border-e border-border/60 pe-2 text-end text-[0.68rem] opacity-65">
                                {line.newLine ?? ""}
                              </span>
                              <span
                                className="select-none text-center font-semibold"
                                aria-hidden="true"
                              >
                                {line.kind === "added" ? "+" : line.kind === "removed" ? "−" : " "}
                              </span>
                              <span className="whitespace-pre-wrap break-all">{line.text}</span>
                            </div>
                          ))}
                        </div>
                      )}
                    </>
                  ) : null}
                </div>
              </div>
            )}
          </DrawerPanel>

          <DrawerFooter>
            <div className="flex w-full flex-wrap items-center justify-between gap-2">
              <div className="text-xs text-muted-foreground">
                {selectedRevision ? (
                  <span className="wp-tabular">
                    {t("templates.revisions.compareLabel", { version: currentVersion })} · v
                    {selectedRevision.version} → {targetVersionLabel}
                  </span>
                ) : null}
              </div>
              <div className="flex items-center gap-2">
                <Button variant="ghost" onClick={onClose}>
                  {t("common.close")}
                </Button>
                {canOperate && selectedRevision && selectedRevision.version !== currentVersion ? (
                  <Button
                    loading={rollingBack}
                    onClick={() => setConfirmVersion(selectedRevision.version)}
                  >
                    <RotateCcw aria-hidden="true" />
                    <span>
                      {t("templates.revisions.rollbackAction", {
                        version: selectedRevision.version,
                      })}
                    </span>
                  </Button>
                ) : null}
              </div>
            </div>
          </DrawerFooter>
        </DrawerPopup>
      </Drawer>

      <ConfirmDialog
        open={confirmVersion !== null}
        onClose={() => {
          if (!rollingBack) setConfirmVersion(null);
        }}
        onConfirm={() => {
          if (confirmVersion === null) return;
          const versionToRestore = confirmVersion;
          void Promise.resolve(onRollback(versionToRestore)).finally(() => {
            setConfirmVersion(null);
          });
        }}
        destructive={false}
        loading={rollingBack}
        title={t("templates.revisions.rollbackConfirmTitle", { version: confirmVersion ?? 1 })}
        body={t("templates.revisions.rollbackConfirmBody", { version: confirmVersion ?? 1 })}
        confirmLabel={t("templates.revisions.rollbackConfirmButton", {
          version: confirmVersion ?? 1,
        })}
      />
    </>
  );
}
