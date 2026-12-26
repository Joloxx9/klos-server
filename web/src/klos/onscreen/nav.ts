import { ScanFace } from "lucide-react";

import type { AdminNavItem } from "@/lib/adminNavigation";
import { ot } from "./i18n";

/** The Kłos page in the admin sidebar, under Playback. */
export const onScreenNavItem: AdminNavItem = {
  get label() {
    return ot("title");
  },
  get description() {
    return ot("description");
  },
  keywords: ["who is on screen", "cast", "actors", "faces", "intel gpu", "openvino"],
  icon: ScanFace,
  href: "/admin/onscreen",
};
