import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Download, Upload } from "lucide-react";
import { type ChangeEvent, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useToast } from "@/components/watchpost/ToastBridge";
import { translateErrorCode } from "@/i18n";
import { cn } from "@/lib/utils";

type ExportBundle = Schemas["ExportBundle"];
type ImportSummary = Schemas["ImportSummary"];

export function BackupSection() {
  const { t } = useTranslation();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();

  const [bundle, setBundle] = useState<ExportBundle | null>(null);
  const [fileName, setFileName] = useState<string | null>(null);
  const [parseError, setParseError] = useState<string | null>(null);
  const [summary, setSummary] = useState<ImportSummary | null>(null);
  const [exporting, setExporting] = useState(false);

  const handleExport = async () => {
    setExporting(true);
    try {
      const data = unwrap(await api.GET("/api/v1/settings/export"));
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `watchpost-export-${new Date().toISOString().slice(0, 10)}.json`;
      a.click();
      URL.revokeObjectURL(url);
      pushToast(t("settings.backup.exported"), "success");
    } catch (err) {
      const apiErr = toApiError(err);
      pushToast(translateErrorCode(apiErr.code, apiErr.message, apiErr.params), "error");
    } finally {
      setExporting(false);
    }
  };

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    setParseError(null);
    setSummary(null);
    const file = e.target.files?.[0];
    if (!file) {
      setBundle(null);
      setFileName(null);
      return;
    }
    setFileName(file.name);
    try {
      const text = await file.text();
      const parsed = JSON.parse(text) as ExportBundle;
      setBundle(parsed);
    } catch {
      setBundle(null);
      setParseError(t("rules.invalidJson"));
    }
  };

  const importMutation = useMutation({
    mutationFn: async (dryRun: boolean) => {
      if (!bundle) throw new Error("No bundle loaded");
      return unwrap(
        await api.POST("/api/v1/settings/import", {
          body: { dry_run: dryRun, bundle },
        }),
      );
    },
    onSuccess: (res) => {
      setSummary(res);
      if (!res.dry_run) {
        void queryClient.invalidateQueries();
        pushToast(t("common.saved"), "success");
      }
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      setParseError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
    },
  });

  const resourceKeys = ["watch_sources", "channels", "templates", "rules"] as const;

  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      <section className="wp-grid-frame flex flex-col justify-between p-5">
        <div>
          <h2 className="text-base font-semibold text-foreground">
            {t("settings.backup.exportTitle")}
          </h2>
          <p className="mt-1 text-sm leading-relaxed text-muted-foreground">
            {t("settings.backup.exportDesc")}
          </p>
        </div>
        <div className="mt-5">
          <Button loading={exporting} onClick={() => void handleExport()}>
            <Download aria-hidden="true" />
            <span>{t("settings.backup.exportAction")}</span>
          </Button>
        </div>
      </section>

      <section className="wp-grid-frame flex flex-col gap-4 p-5">
        <div>
          <h2 className="text-base font-semibold text-foreground">
            {t("settings.backup.importTitle")}
          </h2>
          <p className="mt-1 text-sm leading-relaxed text-muted-foreground">
            {t("settings.backup.importDesc")}
          </p>
        </div>

        <div className="flex flex-col gap-2">
          <label
            htmlFor="backup-file-input"
            className={cn(buttonVariants({ variant: "outline" }), "w-fit")}
          >
            <Upload aria-hidden="true" />
            <span>{fileName ?? t("settings.backup.selectFile")}</span>
          </label>
          <input
            id="backup-file-input"
            type="file"
            accept="application/json,.json"
            onChange={(e) => void handleFileChange(e)}
            className="sr-only"
          />
        </div>

        {parseError ? (
          <Alert variant="error">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{parseError}</AlertTitle>
          </Alert>
        ) : null}

        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            disabled={!bundle || importMutation.isPending}
            onClick={() => importMutation.mutate(true)}
          >
            {t("settings.backup.dryRunAction")}
          </Button>
          <Button
            disabled={!bundle || importMutation.isPending}
            loading={importMutation.isPending}
            onClick={() => importMutation.mutate(false)}
          >
            {t("settings.backup.applyAction")}
          </Button>
        </div>

        {summary ? (
          <div className="rounded-lg border border-border bg-muted/25 p-4 text-xs">
            <div className="mb-3 flex items-center justify-between gap-2">
              <span className="font-semibold text-foreground">
                {t("settings.backup.importResult")}
              </span>
              <Badge variant={summary.dry_run ? "warning" : "success"}>
                {summary.dry_run
                  ? t("settings.backup.dryRunBadge")
                  : t("settings.backup.appliedBadge")}
              </Badge>
            </div>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">{t("settings.backup.colResource")}</TableHead>
                  <TableHead className="h-8 text-end text-xs">
                    {t("settings.backup.created")}
                  </TableHead>
                  <TableHead className="h-8 text-end text-xs">
                    {t("settings.backup.updated")}
                  </TableHead>
                  <TableHead className="h-8 text-end text-xs">
                    {t("settings.backup.skipped")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody className="wp-tabular">
                {resourceKeys.map((k) => (
                  <TableRow key={k}>
                    <TableCell className="py-1.5 text-xs font-medium text-foreground">
                      {t(`settings.backup.resources.${k}`, { defaultValue: k })}
                    </TableCell>
                    <TableCell className="py-1.5 text-end text-xs text-success-foreground">
                      {summary.created?.[k] ?? 0}
                    </TableCell>
                    <TableCell className="py-1.5 text-end text-xs text-info-foreground">
                      {summary.updated?.[k] ?? 0}
                    </TableCell>
                    <TableCell className="py-1.5 text-end text-xs text-muted-foreground">
                      {summary.skipped?.[k] ?? 0}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {summary.warnings && summary.warnings.length > 0 ? (
              <>
                <Separator className="my-3" />
                <div>
                  <p className="font-semibold text-warning-foreground">
                    {t("settings.backup.warnings")}
                  </p>
                  <ul className="mt-1 list-disc space-y-0.5 ps-4 text-muted-foreground">
                    {summary.warnings.map((w, idx) => (
                      <li key={idx}>{w}</li>
                    ))}
                  </ul>
                </div>
              </>
            ) : null}
          </div>
        ) : null}
      </section>
    </div>
  );
}
