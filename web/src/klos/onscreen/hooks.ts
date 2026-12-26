import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import {
  fetchOnScreenStatus,
  saveOnScreenSettings,
  type OnScreenPlace,
  type OnScreenStatus,
} from "./api";
import { ot } from "./i18n";

const STATUS_KEY = ["klos-onscreen", "admin"];

export function useOnScreenStatus() {
  return useQuery({
    queryKey: STATUS_KEY,
    queryFn: ({ signal }) => fetchOnScreenStatus(signal),
    refetchInterval: 5_000,
    retry: 1,
  });
}

/** Saves a change to what is on, over the settings last read. */
export function useOnScreenSettings(status: OnScreenStatus | undefined) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (change: { library?: string; place?: OnScreenPlace; enabled: boolean }) => {
      if (!status) return Promise.reject(new Error(ot("loadError")));
      return saveOnScreenSettings({
        library_ids: status.libraries
          .filter((l) => (l.id === change.library ? change.enabled : l.enabled))
          .map((l) => l.id),
        local: status.places.some(
          (p) => !p.node_id && (change.place && !change.place.node_id ? change.enabled : p.enabled),
        ),
        node_ids: status.places.flatMap((p) =>
          p.node_id && (p.node_id === change.place?.node_id ? change.enabled : p.enabled)
            ? [p.node_id]
            : [],
        ),
      });
    },
    onSuccess: async (next) => {
      await client.cancelQueries({ queryKey: STATUS_KEY });
      client.setQueryData(STATUS_KEY, next);
    },
    onError: (error) => toast.error(ot("saveError"), { description: error.message }),
  });
}
