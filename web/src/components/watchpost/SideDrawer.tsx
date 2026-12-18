import type { ReactNode } from "react";
import {
  Drawer,
  DrawerDescription,
  DrawerFooter,
  DrawerHeader,
  DrawerPanel,
  DrawerPopup,
  DrawerTitle,
} from "@/components/ui/drawer";
import { cn } from "@/lib/utils";

export interface SideDrawerProps {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  size?: "md" | "lg" | "xl";
  dismissible?: boolean;
  children: ReactNode;
  footer?: ReactNode;
}

const SIZE_CLASSES: Record<NonNullable<SideDrawerProps["size"]>, string> = {
  md: "max-w-lg",
  lg: "max-w-xl",
  xl: "max-w-3xl",
};

export function SideDrawer({
  open,
  onClose,
  title,
  description,
  size = "lg",
  dismissible = true,
  children,
  footer,
}: SideDrawerProps) {
  return (
    <Drawer
      open={open}
      position="right"
      onOpenChange={(next) => {
        if (!next && dismissible) onClose();
      }}
    >
      <DrawerPopup
        variant="straight"
        showCloseButton={dismissible}
        className={cn("w-full", SIZE_CLASSES[size])}
      >
        <DrawerHeader className="pb-3">
          <DrawerTitle>{title}</DrawerTitle>
          {description ? <DrawerDescription>{description}</DrawerDescription> : null}
        </DrawerHeader>
        <DrawerPanel className="pt-2">{children}</DrawerPanel>
        {footer ? <DrawerFooter>{footer}</DrawerFooter> : null}
      </DrawerPopup>
    </Drawer>
  );
}
