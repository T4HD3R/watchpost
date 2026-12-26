import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { api, unwrap } from "@/api/client";
import { Button } from "@/components/ui/button";
import { ShareDrawer } from "@/features/shares/ShareDrawer";
export function RecipientLink({ delivery, index }: { delivery: string; index: number }) {
  const { t } = useTranslation(),
    [show, set] = useState(false);
  const links = useQuery({
    queryKey: ["shares", "delivery", delivery],
    queryFn: async () =>
      unwrap(
        await api.GET("/api/v1/shares", {
          params: { query: { delivery_id: delivery, status: "active", limit: 100 } },
        }),
      ),
  });
  const count = links.data?.items?.length ?? 0;
  return (
    <div className="flex basis-full flex-wrap items-center gap-3 border-t border-border pt-2">
      <Button size="xs" variant="outline" onClick={() => set(true)}>
        <Link2 />
        {t("shares.create")}
      </Button>
      {count > 0 && (
        <Link
          className="text-xs text-primary underline"
          to={"/shares?delivery=" + encodeURIComponent(delivery)}
        >
          {t("shares.deliveryCount", { count })}
        </Link>
      )}
      {show && <ShareDrawer delivery={delivery} index={index} onClose={() => set(false)} />}
    </div>
  );
}
