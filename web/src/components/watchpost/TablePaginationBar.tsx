import { ChevronLeft, ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  Pagination,
  PaginationContent,
  PaginationItem,
  PaginationLink,
} from "@/components/ui/pagination";

export interface TablePaginationBarProps {
  offset: number;
  pageSize: number;
  count: number;
  total: number;
  onChangeOffset: (nextOffset: number) => void;
}

export function TablePaginationBar({
  offset,
  pageSize,
  count,
  total,
  onChangeOffset,
}: TablePaginationBarProps) {
  const { t } = useTranslation();
  const fromIdx = total === 0 ? 0 : offset + 1;
  const toIdx = Math.min(total, offset + count);
  const canPrev = offset > 0;
  const canNext = offset + pageSize < total;

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border bg-muted/20 px-4 py-3 text-xs text-muted-foreground">
      <span className="wp-tabular">
        {t("common.showingRange", { from: fromIdx, to: toIdx, total })}
      </span>
      <Pagination className="mx-0 w-auto justify-end">
        <PaginationContent>
          <PaginationItem>
            <PaginationLink
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={!canPrev}
                  onClick={() => onChangeOffset(Math.max(0, offset - pageSize))}
                />
              }
            >
              <ChevronLeft aria-hidden="true" />
              <span>{t("common.previous")}</span>
            </PaginationLink>
          </PaginationItem>
          <PaginationItem>
            <PaginationLink
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={!canNext}
                  onClick={() => onChangeOffset(offset + pageSize)}
                />
              }
            >
              <span>{t("common.next")}</span>
              <ChevronRight aria-hidden="true" />
            </PaginationLink>
          </PaginationItem>
        </PaginationContent>
      </Pagination>
    </div>
  );
}
