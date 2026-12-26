import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import {
  correctOnScreenGroup,
  fetchOnScreenGroups,
  type OnScreenFile,
  type OnScreenGroup,
  type OnScreenGroups,
  type OnScreenPerson,
} from "./api";
import { ot } from "./i18n";

const AUTOMATIC = "auto";

function automaticLabel(group: OnScreenGroup, people: OnScreenGroups["people"]): string {
  if (group.corrected) return ot("automatic");
  const person = group.person === undefined ? undefined : people[group.person];
  return `${ot("automatic")}: ${person?.name ?? ot("unknown")}`;
}

function personLabel(person: OnScreenPerson): string {
  return person.character ? `${person.name} (${person.character})` : person.name;
}

/** Lets an administrator say who each face found in a file is. */
export function OnScreenNames({ file, onClose }: { file: OnScreenFile; onClose: () => void }) {
  const client = useQueryClient();
  const queryKey = ["klos-onscreen", "groups", file.file_id];
  const { data, error } = useQuery({
    queryKey,
    queryFn: ({ signal }) => fetchOnScreenGroups(file.file_id, signal),
  });
  const correct = useMutation({
    mutationFn: ({ group, person }: { group: number; person: number | null }) =>
      correctOnScreenGroup(file.file_id, group, person),
    onSuccess: () =>
      Promise.all([
        client.invalidateQueries({ queryKey }),
        client.invalidateQueries({ queryKey: ["klos-onscreen", "watch"] }),
      ]),
    onError: (failure) => toast.error(ot("saveError"), { description: failure.message }),
  });

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{file.title}</DialogTitle>
          <DialogDescription>{ot("namesHelp")}</DialogDescription>
        </DialogHeader>
        {error ? <p className="text-destructive text-sm">{error.message}</p> : null}
        {!data && !error ? <Skeleton className="h-40 w-full" /> : null}
        {data?.groups.length === 0 ? (
          <p className="text-muted-foreground text-sm">{ot("noGroups")}</p>
        ) : null}
        <ul className="divide-border divide-y">
          {data?.groups.map((group) => (
            <li key={group.id} className="flex flex-wrap items-center gap-3 py-3">
              <div className="flex gap-1">
                {group.pictures.map((picture, index) => (
                  <img
                    key={index}
                    src={picture}
                    alt=""
                    className="size-14 rounded-md object-cover"
                  />
                ))}
              </div>
              <div className="min-w-48 flex-1 space-y-1">
                <select
                  aria-label={ot("names")}
                  className="border-input bg-background h-9 w-full rounded-md border px-2 text-sm"
                  disabled={correct.isPending}
                  value={group.corrected ? String(group.person ?? -1) : AUTOMATIC}
                  onChange={(event) =>
                    correct.mutate({
                      group: group.id,
                      person: event.target.value === AUTOMATIC ? null : Number(event.target.value),
                    })
                  }
                >
                  <option value={AUTOMATIC}>{automaticLabel(group, data.people)}</option>
                  <option value="-1">{ot("nobody")}</option>
                  {data.people.map((person, index) => (
                    <option key={index} value={index}>
                      {personLabel(person)}
                    </option>
                  ))}
                </select>
                <p className="text-muted-foreground text-xs">
                  {ot("onScreenFor", { minutes: Math.max(1, Math.round(group.seconds / 60)) })}
                </p>
              </div>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  );
}
