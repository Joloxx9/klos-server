import { useId } from "react";

import { Switch } from "@/components/ui/switch";
import { useAppLanguage } from "@/i18n/hooks";
import type { OnScreenPlace } from "./api";
import { ot } from "./i18n";
import { useOnScreenSettings, useOnScreenStatus } from "./hooks";

function placeState(place: OnScreenPlace): string {
  if (!place.online) return ot("offline");
  if (!place.capable) return ot("noGpu");
  return ot("ready");
}

/** A switch for this server and one for each transcode node. */
export function OnScreenPlaces({ titled = false }: { titled?: boolean }) {
  useAppLanguage();
  const base = useId();
  const { data: status } = useOnScreenStatus();
  const save = useOnScreenSettings(status);
  if (!status) return null;
  const help = titled ? `${ot("description")} ${ot("placesHelp")}` : ot("placesHelp");
  return (
    <section aria-labelledby={`${base}-title`} className="max-w-3xl space-y-3">
      <div className="space-y-1">
        <h2 id={`${base}-title`} className="text-lg font-semibold">
          {titled ? ot("title") : ot("places")}
        </h2>
        <p className="text-muted-foreground text-sm">{help}</p>
      </div>
      <ul className="surface-panel-subtle divide-border divide-y rounded-xl">
        {status.places.map((place) => {
          const id = `${base}-${place.node_id ?? "local"}`;
          return (
            <li key={id} className="flex items-center justify-between gap-4 px-4 py-3">
              <div className="min-w-0">
                <label htmlFor={id} className="block truncate text-sm font-medium">
                  {place.node_id ? place.name : ot("thisServer")}
                </label>
                <p
                  className={
                    place.enabled && !(place.online && place.capable)
                      ? "text-warning text-xs"
                      : "text-muted-foreground text-xs"
                  }
                >
                  {placeState(place)}
                </p>
                {place.enabled && place.error ? (
                  <p className="text-destructive text-xs break-words">{place.error}</p>
                ) : null}
              </div>
              <Switch
                id={id}
                checked={place.enabled}
                // A place that lost its GPU can still be turned off.
                disabled={save.isPending || (!place.enabled && !place.capable)}
                onCheckedChange={(enabled) => save.mutate({ place, enabled })}
              />
            </li>
          );
        })}
      </ul>
    </section>
  );
}
