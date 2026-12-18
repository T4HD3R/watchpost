import { AlertCircle, CheckCircle2, Clock, FileSearch, FolderSearch } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type Schemas, toApiError, unwrap } from "@/api/client";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { translateErrorCode } from "@/i18n";
import { formatBytes, formatRelativeTime } from "@/lib/format";

type PreviewMatchRequest = Schemas["Watch-sources-preview-matchRequest"];
type PreviewMatchResponse = Schemas["Watch-sources-preview-matchResponse"];

export interface PreviewMatchPanelProps {
  buildRequest: () => PreviewMatchRequest;
  disabled?: boolean;
}

export function PreviewMatchPanel({ buildRequest, disabled = false }: PreviewMatchPanelProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;

  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<PreviewMatchResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  const handlePreview = async () => {
    setLoading(true);
    setError(null);
    try {
      const res = unwrap(
        await api.POST("/api/v1/watch-sources/preview-match", {
          body: buildRequest(),
        }),
      );
      setResult(res);
    } catch (err) {
      const apiErr = toApiError(err);
      setError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
      setResult(null);
    } finally {
      setLoading(false);
    }
  };

  const files = result?.files ?? [];

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={disabled}
          loading={loading}
          onClick={() => void handlePreview()}
        >
          <FileSearch aria-hidden="true" />
          <span>{loading ? t("previewMatch.loading") : t("previewMatch.button")}</span>
        </Button>

        {result ? (
          <span className="wp-tabular text-xs text-muted-foreground">
            {t("previewMatch.matchedCount", { count: result.total_matched })}
          </span>
        ) : null}
      </div>

      {error ? (
        <Alert variant="error">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{error}</AlertTitle>
        </Alert>
      ) : null}

      {result ? (
        files.length === 0 ? (
          <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/30 px-3 py-2.5 text-xs text-muted-foreground">
            <FolderSearch className="size-3.5 shrink-0" aria-hidden="true" />
            <span>{t("previewMatch.empty")}</span>
          </div>
        ) : (
          <div className="max-h-56 overflow-auto rounded-lg border border-border bg-card">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">{t("previewMatch.colFile")}</TableHead>
                  <TableHead className="h-8 text-end text-xs">
                    {t("previewMatch.colSize")}
                  </TableHead>
                  <TableHead className="h-8 text-end text-xs">
                    {t("previewMatch.colModified")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {files.map((f) => (
                  <TableRow key={f.relative_path}>
                    <TableCell className="py-1.5 whitespace-normal">
                      <p className="font-mono text-xs text-foreground">
                        <bdi>{f.relative_path}</bdi>
                      </p>
                      <div className="mt-0.5 flex flex-wrap items-center gap-1.5">
                        {f.delivered_name &&
                        f.delivered_name !== f.relative_path.split("/").pop() ? (
                          <span className="font-mono text-[11px] text-primary">
                            → <bdi>{f.delivered_name}</bdi>
                          </span>
                        ) : null}
                        {!f.fresh ? (
                          <Badge variant="warning" size="sm">
                            <Clock aria-hidden="true" />
                            {t("previewMatch.staleBadge")}
                          </Badge>
                        ) : (
                          <span className="inline-flex items-center gap-1 text-[11px] text-success-foreground">
                            <CheckCircle2 className="size-3" aria-hidden="true" />
                          </span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="wp-tabular py-1.5 text-end text-xs text-muted-foreground">
                      {formatBytes(f.size, locale)}
                    </TableCell>
                    <TableCell className="wp-tabular py-1.5 text-end text-xs text-muted-foreground">
                      {formatRelativeTime(f.mod_time, locale)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )
      ) : null}
    </div>
  );
}
