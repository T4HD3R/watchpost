import { useMutation } from "@tanstack/react-query";
import { AlertCircle, Trash2, Upload } from "lucide-react";
import { type ChangeEvent, type FormEvent, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, toApiError, unwrap } from "@/api/client";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";
import { FormField } from "./FormControls";
import { ModalDialog } from "./ModalDialog";
import { useToast } from "./ToastBridge";
import { UserAvatar } from "./UserAvatar";

export interface ProfileDialogProps {
  open: boolean;
  onClose: () => void;
}

async function compressImageToDataURL(file: File): Promise<string> {
  const dataUrl = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ""));
    reader.onerror = () => reject(new Error("Failed to read image"));
    reader.readAsDataURL(file);
  });

  const img = await new Promise<HTMLImageElement>((resolve, reject) => {
    const el = new Image();
    el.onload = () => resolve(el);
    el.onerror = () => reject(new Error("Invalid image file"));
    el.src = dataUrl;
  });

  const size = 256;
  const canvas = document.createElement("canvas");
  canvas.width = size;
  canvas.height = size;
  const ctx = canvas.getContext("2d");
  if (!ctx) return dataUrl;

  const side = Math.min(img.width, img.height);
  const sx = (img.width - side) / 2;
  const sy = (img.height - side) / 2;
  ctx.drawImage(img, sx, sy, side, side, 0, 0, size, size);

  const webp = canvas.toDataURL("image/webp", 0.85);
  if (webp.startsWith("data:image/webp")) {
    return webp;
  }
  return canvas.toDataURL("image/jpeg", 0.85);
}

export function ProfileDialog({ open, onClose }: ProfileDialogProps) {
  const { t } = useTranslation();
  const { principal, refreshAuth } = useAuth();
  const { pushToast } = useToast();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [avatarUrl, setAvatarUrl] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [prevOpen, setPrevOpen] = useState(false);

  if (open && !prevOpen) {
    setPrevOpen(true);
    setDisplayName(principal?.display_name ?? "");
    setEmail(principal?.email ?? "");
    setAvatarUrl(principal?.avatar_url ?? "");
    setFormError(null);
  } else if (!open && prevOpen) {
    setPrevOpen(false);
  }

  const saveMutation = useMutation({
    mutationFn: async () =>
      unwrap(
        await api.PUT("/api/v1/auth/me", {
          body: {
            display_name: displayName.trim(),
            email: email.trim(),
            avatar_url: avatarUrl.trim(),
          },
        }),
      ),
    onSuccess: async () => {
      await refreshAuth();
      pushToast(t("profile.savedToast"), "success");
      onClose();
    },
    onError: (err) => {
      const apiErr = toApiError(err);
      setFormError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
    },
  });

  const handleFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    if (!file.type.startsWith("image/")) {
      setFormError(t("profile.invalidImage"));
      return;
    }
    setFormError(null);
    try {
      const compressed = await compressImageToDataURL(file);
      setAvatarUrl(compressed);
    } catch {
      setFormError(t("profile.invalidImage"));
    }
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setFormError(null);
    saveMutation.mutate();
  };

  const previewName = displayName.trim() || principal?.username || "Watchpost";

  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={t("profile.title")}
      description={t("profile.subtitle")}
      size="sm"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" form="profile-form" loading={saveMutation.isPending}>
            {t("common.save")}
          </Button>
        </>
      }
    >
      <form id="profile-form" onSubmit={handleSubmit} className="flex flex-col gap-5">
        {formError ? (
          <Alert variant="error">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{formError}</AlertTitle>
          </Alert>
        ) : null}

        <div className="flex items-center gap-4">
          <UserAvatar name={previewName} avatarUrl={avatarUrl} size="lg" className="rounded-xl" />
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" onClick={() => fileInputRef.current?.click()}>
                <Upload aria-hidden="true" />
                <span>{t("profile.uploadAvatar")}</span>
              </Button>
              {avatarUrl ? (
                <Button variant="ghost" size="sm" onClick={() => setAvatarUrl("")}>
                  <Trash2 aria-hidden="true" />
                  <span>{t("profile.removeAvatar")}</span>
                </Button>
              ) : null}
            </div>
            <p className="text-xs text-muted-foreground">{t("profile.avatarHint")}</p>
            <input
              ref={fileInputRef}
              type="file"
              accept="image/png,image/jpeg,image/webp,image/gif"
              className="hidden"
              onChange={(e) => void handleFileChange(e)}
            />
          </div>
        </div>

        <FormField id="profile-display-name" label={t("profile.nickname")}>
          <Input
            id="profile-display-name"
            maxLength={80}
            value={displayName}
            placeholder={t("profile.nicknamePlaceholder")}
            onChange={(e) => setDisplayName(e.target.value)}
          />
        </FormField>

        <FormField id="profile-email" label={t("auth.email")} optionalLabel={t("common.optional")}>
          <Input
            id="profile-email"
            type="email"
            maxLength={160}
            value={email}
            placeholder={t("profile.emailPlaceholder")}
            onChange={(e) => setEmail(e.target.value)}
          />
        </FormField>

        <FormField
          id="profile-avatar-url"
          label={t("profile.avatarUrl")}
          optionalLabel={t("common.optional")}
        >
          <Input
            id="profile-avatar-url"
            value={avatarUrl.startsWith("data:") ? "" : avatarUrl}
            placeholder={
              avatarUrl.startsWith("data:")
                ? t("profile.uploadedImagePlaceholder")
                : t("profile.avatarUrlPlaceholder")
            }
            onChange={(e) => setAvatarUrl(e.target.value)}
          />
        </FormField>
      </form>
    </ModalDialog>
  );
}
