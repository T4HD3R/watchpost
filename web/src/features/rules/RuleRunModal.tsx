import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Play, Upload } from "lucide-react";
import { type ChangeEvent, type FormEvent, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  api,
  getStoredToken,
  notifyUnauthorized,
  type Schemas,
  toApiError,
  unwrap,
} from "@/api/client";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { FormField, LabeledSwitch, OptionSelect } from "@/components/watchpost/FormControls";
import { ModalDialog } from "@/components/watchpost/ModalDialog";
import { SegmentedTabs } from "@/components/watchpost/SegmentedTabs";
import { useToast } from "@/components/watchpost/ToastBridge";
import { translateErrorCode } from "@/i18n";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";

type Rule = Schemas["Rule"];
type Channel = Schemas["Channel"];
type SourceMode = "folder" | "upload";

function RuleRunForm({
  rule,
  channels,
  onClose,
}: {
  rule: Rule;
  channels: Channel[];
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const locale = i18n.language;

  const channelById = new Map(channels.map((c) => [c.id, c]));
  const ruleActions = rule.actions ?? [];
  const hasEmailAction = ruleActions.some(
    (a) => channelById.get(a.channel_id)?.category === "email",
  );
  const hasWebhookAction = ruleActions.some(
    (a) => channelById.get(a.channel_id)?.category === "webhook",
  );

  const [dryRun, setDryRun] = useState(false);
  const [sourceMode, setSourceMode] = useState<SourceMode>(
    rule.watch_source_id ? "folder" : "upload",
  );
  const [sourcePath, setSourcePath] = useState("");
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [variablesText, setVariablesText] = useState("");
  const [recipients, setRecipients] = useState("");
  const [urlOverride, setUrlOverride] = useState("");
  const [error, setError] = useState<string | null>(null);

  const previewFilesQuery = useQuery({
    queryKey: ["watch-sources", "preview-match", rule.watch_source_id, rule.path_pattern],
    enabled: Boolean(rule.watch_source_id) && sourceMode === "folder",
    queryFn: async () =>
      unwrap(
        await api.POST("/api/v1/watch-sources/preview-match", {
          body: {
            watch_source_id: rule.watch_source_id,
            path_pattern: rule.path_pattern || undefined,
            timezone: rule.timezone || "UTC",
          },
        }),
      ),
  });

  const matchedFiles = previewFilesQuery.data?.files ?? [];
  const basePath = previewFilesQuery.data?.base_path ?? "";

  const runMutation = useMutation({
    mutationFn: async () => {
      if (!rule.id) throw new Error("Missing rule ID");

      let parsedVars: Record<string, unknown> | undefined;
      const trimmedVars = variablesText.trim();
      if (trimmedVars) {
        try {
          const obj = JSON.parse(trimmedVars) as unknown;
          if (!obj || typeof obj !== "object" || Array.isArray(obj)) {
            throw new Error(t("rules.invalidJson"));
          }
          parsedVars = obj as Record<string, unknown>;
        } catch {
          throw new Error(t("rules.invalidJson"));
        }
      }

      const recipientList = recipients
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);

      if (sourceMode === "upload") {
        if (!uploadFile) {
          throw new Error(t("rules.runUploadRequired"));
        }
        const formData = new FormData();
        formData.append("file", uploadFile, uploadFile.name);
        if (dryRun) formData.append("dry_run", "true");
        if (parsedVars) formData.append("variables", JSON.stringify(parsedVars));
        if (hasEmailAction && recipientList.length > 0) {
          formData.append("recipients", recipientList.join(","));
        }
        if (hasWebhookAction && urlOverride.trim()) {
          formData.append("url_override", urlOverride.trim());
        }

        const headers = new Headers();
        const token = getStoredToken();
        if (token) headers.set("Authorization", `Bearer ${token}`);

        const resp = await fetch(`/api/v1/rules/${encodeURIComponent(rule.id)}/ingest`, {
          method: "POST",
          headers,
          body: formData,
        });
        if (resp.status === 401) {
          notifyUnauthorized();
        }
        const body = (await resp.json().catch(() => ({}))) as {
          deliveries?: unknown[];
          code?: string;
          detail?: string;
          title?: string;
        };
        if (!resp.ok) {
          throw toApiError(body, resp);
        }
        return { deliveries: body.deliveries ?? [] };
      }

      return unwrap(
        await api.POST("/api/v1/rules/{id}/run", {
          params: { path: { id: rule.id } },
          body: {
            dry_run: dryRun || undefined,
            source_path: sourcePath.trim() || undefined,
            variables: parsedVars,
            recipients: hasEmailAction && recipientList.length > 0 ? recipientList : undefined,
            url_override: hasWebhookAction && urlOverride.trim() ? urlOverride.trim() : undefined,
          },
        }),
      );
    },
    onSuccess: (res) => {
      void queryClient.invalidateQueries({ queryKey: ["deliveries"] });
      void queryClient.invalidateQueries({ queryKey: ["stats"] });
      void queryClient.invalidateQueries({ queryKey: ["rules"] });
      onClose();
      pushToast(
        dryRun
          ? t("dryRun.resultToast")
          : t("rules.runEnqueued", { count: res.deliveries?.length ?? 0 }),
        "success",
      );
    },
    onError: (err) => {
      if (err instanceof Error && !("code" in err)) {
        setError(err.message);
        return;
      }
      const apiErr = toApiError(err);
      setError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
    },
  });

  const handleFileChange = (e: ChangeEvent<HTMLInputElement>) => {
    setUploadFile(e.target.files?.[0] ?? null);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    runMutation.mutate();
  };

  return (
    <ModalDialog
      open
      onClose={onClose}
      title={t("rules.runModalTitle", { name: rule.name })}
      description={t("rules.runModalDesc")}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            type="submit"
            form="rule-run-form"
            variant="default"
            loading={runMutation.isPending}
          >
            <Play aria-hidden="true" />
            <span>{dryRun ? t("rules.runDryRunSubmit") : t("rules.runSubmit")}</span>
          </Button>
        </>
      }
    >
      <form id="rule-run-form" onSubmit={handleSubmit} className="flex flex-col gap-4">
        {error ? (
          <Alert variant="error">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{error}</AlertTitle>
          </Alert>
        ) : null}

        <LabeledSwitch
          id="run-dry-run"
          checked={dryRun}
          onChange={setDryRun}
          label={t("dryRun.switchLabel")}
          description={t("dryRun.switchDesc")}
        />

        <SegmentedTabs
          size="sm"
          ariaLabel={t("rules.runSourcePath")}
          value={sourceMode}
          onChange={setSourceMode}
          options={[
            { value: "folder", label: t("rules.runModeFolder") },
            { value: "upload", label: t("rules.runModeUpload") },
          ]}
        />

        {sourceMode === "folder" ? (
          <div className="flex flex-col gap-3">
            {rule.watch_source_id && matchedFiles.length > 0 ? (
              <FormField
                id="run-file-picker"
                label={t("rules.runSelectFile")}
                optionalLabel={t("common.optional")}
              >
                <OptionSelect
                  id="run-file-picker"
                  value={sourcePath}
                  onValueChange={setSourcePath}
                  options={[
                    { value: "", label: t("rules.runSelectFile") },
                    ...matchedFiles.map((f) => {
                      const fullPath = basePath
                        ? `${basePath.replace(/\/+$/, "")}/${f.relative_path}`
                        : f.relative_path;
                      return {
                        value: fullPath,
                        label: `${f.relative_path} (${formatBytes(f.size, locale)})`,
                      };
                    }),
                  ]}
                />
              </FormField>
            ) : null}

            <FormField
              id="run-source-path"
              label={t("rules.runSourcePath")}
              hint={t("rules.runSourcePathHint")}
              optionalLabel={t("common.optional")}
            >
              <Input
                id="run-source-path"
                className="font-mono"
                placeholder="./watch/reports/daily.csv"
                value={sourcePath}
                onChange={(e) => setSourcePath(e.target.value)}
              />
            </FormField>
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            <label
              htmlFor="run-upload-file"
              className={cn(buttonVariants({ variant: "outline" }), "w-fit cursor-pointer")}
            >
              <Upload aria-hidden="true" />
              <span>
                {uploadFile
                  ? `${uploadFile.name} (${formatBytes(uploadFile.size, locale)})`
                  : t("rules.runUploadFile")}
              </span>
            </label>
            <input
              id="run-upload-file"
              type="file"
              onChange={handleFileChange}
              className="sr-only"
            />
          </div>
        )}

        <FormField
          id="run-variables"
          label={t("rules.runVariables")}
          optionalLabel={t("common.optional")}
        >
          <Textarea
            id="run-variables"
            rows={2}
            className="font-mono text-xs"
            placeholder='{"environment": "staging"}'
            value={variablesText}
            onChange={(e) => setVariablesText(e.target.value)}
          />
        </FormField>

        {hasEmailAction ? (
          <FormField
            id="run-recipients"
            label={t("rules.runRecipients")}
            hint={t("rules.recipientsHint")}
            optionalLabel={t("common.optional")}
          >
            <Input
              id="run-recipients"
              placeholder="ops@example.org"
              value={recipients}
              onChange={(e) => setRecipients(e.target.value)}
            />
          </FormField>
        ) : null}

        {hasWebhookAction ? (
          <FormField
            id="run-url"
            label={t("rules.runUrlOverride")}
            optionalLabel={t("common.optional")}
          >
            <Input
              id="run-url"
              type="url"
              placeholder="https://hooks.example.org/test"
              value={urlOverride}
              onChange={(e) => setUrlOverride(e.target.value)}
            />
          </FormField>
        ) : null}
      </form>
    </ModalDialog>
  );
}

export function RuleRunModal({
  rule,
  channels = [],
  onClose,
}: {
  rule: Rule | null;
  channels?: Channel[];
  onClose: () => void;
}) {
  if (!rule) return null;
  return (
    <RuleRunForm key={rule.id ?? rule.name} rule={rule} channels={channels} onClose={onClose} />
  );
}
