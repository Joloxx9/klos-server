import { useAppLanguage } from "@/i18n/hooks";

// Fork-only AI subtitle job screens are not in the shared translation
// catalog, so their Polish text lives here, keyed by the English source.
// Other languages show English.
const polish: Record<string, string> = {
  "AI subtitles": "Napisy AI",
  "Translations and transcriptions made by AI, across every profile.":
    "Tłumaczenia i transkrypcje robione przez AI, ze wszystkich profili.",
  "Last 24 hours": "Ostatnie 24 godziny",
  "Last 7 days": "Ostatnie 7 dni",
  "All time": "Od początku",
  Done: "Gotowe",
  Failed: "Błędy",
  Cancelled: "Anulowane",
  "In progress": "W toku",
  "Most translated into": "Najczęściej na język",
  "Running now": "Trwa teraz",
  "Recently finished": "Ostatnio zakończone",
  "Nothing is being translated right now.": "Teraz nic się nie tłumaczy.",
  "No AI subtitle jobs yet.": "Nie było jeszcze żadnych zadań napisów AI.",
  "Could not cancel the job.": "Nie udało się anulować zadania.",
  Translation: "Tłumaczenie",
  Transcription: "Transkrypcja",
  "Transcription + translation": "Transkrypcja + tłumaczenie",
  Waiting: "Czeka",
  Running: "W toku",
  Completed: "Gotowe",
  Stop: "Zatrzymaj",
  Stopping: "Zatrzymywanie",
  "Unknown title": "Nieznany tytuł",
  "File {id}": "Plik {id}",
  "by {name}": "zlecił(a) {name}",
  "started {time}": "start {time}",
  "finished {time}": "koniec {time}",
  "took {duration}": "trwało {duration}",
  "Show all ({count})": "Pokaż wszystkie ({count})",
  "Show less": "Pokaż mniej",
  "Loading subtitle": "Wczytywanie napisów",
  "Preparing audio": "Przygotowanie dźwięku",
  Transcribing: "Transkrypcja",
  Translating: "Tłumaczenie",
  Queued: "W kolejce",
};

export type SubtitleAiJobsText = (
  english: string,
  values?: Record<string, string | number>,
) => string;

/** Returns a translator that follows the app language. */
export function useSubtitleAiJobsText(): SubtitleAiJobsText {
  const language = useAppLanguage();
  const pl = language.toLowerCase().startsWith("pl");
  return (english, values) => {
    let text = (pl && polish[english]) || english;
    for (const [key, value] of Object.entries(values ?? {})) {
      text = text.replaceAll(`{${key}}`, String(value));
    }
    return text;
  };
}
