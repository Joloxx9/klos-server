import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { User, X } from "lucide-react";

import { useAppLanguage } from "@/i18n/hooks";
import { fetchOnScreen, peopleAt, type OnScreenPerson } from "./api";
import { ot } from "./i18n";

/** A pause this long is one to look at the screen, not a seek or a stall. */
const SHOW_AFTER_MS = 400;

function Face({ person }: { person: OnScreenPerson }) {
  const [broken, setBroken] = useState(false);
  return person.photo_url && !broken ? (
    <img
      src={person.photo_url}
      alt=""
      className="size-11 shrink-0 rounded-full object-cover object-[50%_20%]"
      onError={() => setBroken(true)}
    />
  ) : (
    <span className="flex size-11 shrink-0 items-center justify-center rounded-full bg-white/10">
      <User aria-hidden="true" className="size-5" />
    </span>
  );
}

/**
 * Who is on screen, shown while the player is paused. It asks the server on
 * the first pause, and stays away for a file that has not been analysed.
 */
export function OnScreenPanel({
  itemId,
  fileId,
  position,
  paused,
  hidden,
}: {
  itemId?: string;
  fileId?: number | null;
  /** Seconds from the start of the file. */
  position: number;
  paused: boolean;
  /** Something else has the same corner. */
  hidden: boolean;
}) {
  useAppLanguage();
  const [settled, setSettled] = useState(false);
  const [closed, setClosed] = useState(false);
  const [asked, setAsked] = useState(false);
  useEffect(() => {
    if (!paused) return;
    const timer = window.setTimeout(() => {
      setSettled(true);
      setAsked(true);
    }, SHOW_AFTER_MS);
    return () => {
      window.clearTimeout(timer);
      setSettled(false);
      setClosed(false);
    };
  }, [paused]);
  const { data } = useQuery({
    queryKey: ["klos-onscreen", "watch", itemId, fileId],
    queryFn: ({ signal }) => fetchOnScreen(itemId!, fileId!, signal),
    enabled: asked && !!itemId && !!fileId,
    staleTime: 10 * 60_000,
    retry: false,
  });
  if (!data || !paused || !settled || closed || hidden) return null;
  const people = peopleAt(data, position);
  if (people.length === 0) return null;
  return (
    <section
      aria-label={ot("title")}
      className="hud-panel absolute end-4 top-16 z-20 w-[min(17rem,calc(100%-2rem))] !min-w-0 sm:end-8 sm:top-20"
      style={{ maxHeight: "calc(100% - 6rem - max(var(--player-dock-clearance, 0px), 5rem))" }}
    >
      <div className="hud-panel-header">
        <h2 className="text-[0.8125rem] text-[var(--hud-ash)]">{ot("onScreen")}</h2>
        <button
          type="button"
          className="hud-icon-btn -me-2"
          aria-label={ot("close")}
          onClick={() => setClosed(true)}
        >
          <X />
        </button>
      </div>
      <ul className="hud-panel-scroll min-h-0">
        {people.map((person) => (
          <li
            key={`${person.id ?? person.name}:${person.character ?? ""}`}
            className="flex items-center gap-3 px-4 py-1.5"
          >
            <Face person={person} />
            <span className="min-w-0">
              <span dir="auto" className="block truncate text-sm font-semibold">
                {person.name}
              </span>
              {person.character ? (
                <span dir="auto" className="block truncate text-xs text-[var(--hud-ash)]">
                  {person.character}
                </span>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
