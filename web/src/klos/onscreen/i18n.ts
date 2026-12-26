/**
 * Kłos on-screen strings: Polish and English follow the app language, every
 * other language reads English. They are not in Silo's shared catalog.
 */
import { appIntl } from "@/i18n";

const en = {
  onScreen: "On screen",
  close: "Close",
  title: "Who is on screen",
  description:
    "Recognises the cast in your movies and shows, so that pausing shows who is in the scene. Works only on an Intel GPU.",
  places: "Where it runs",
  placesHelp:
    "Each place analyses one file at a time, behind playback. A transcode node must run the Kłos image and see its Intel GPU (/dev/dri).",
  thisServer: "This server",
  ready: "Intel GPU ready",
  noGpu: "No Intel GPU, or not the Kłos image",
  offline: "Offline",
  libraries: "Libraries",
  librariesHelp: "The newest files go first. New files are added on their own.",
  progress: "{ready} of {total} ready",
  failedCount: "{count} failed",
  running: "Working on now",
  idle: "Nothing is being analysed.",
  pickBoth: "Turn on at least one library and one place to start.",
  recent: "Finished last",
  failed: "Failed",
  retry: "Try failed again",
  retried: "Queued: {count}",
  names: "Fix names",
  namesHelp:
    "Each row is one face found in the film. Pick who it is; players show the change at once.",
  automatic: "Automatic",
  nobody: "Nobody from the cast",
  unknown: "Not recognised",
  onScreenFor: "{minutes} min on screen",
  noGroups: "No faces were found in this file.",
  loadError: "Could not load the on-screen settings.",
  saveError: "Could not save.",
  licence:
    "On first use each place downloads about 420 MB. The InsightFace face models are for non-commercial use only.",
};

const pl: typeof en = {
  onScreen: "Na ekranie",
  close: "Zamknij",
  title: "Kto jest na ekranie",
  description:
    "Rozpoznaje obsadę w filmach i serialach, żeby po zatrzymaniu było widać, kto jest w scenie. Działa tylko na karcie Intela.",
  places: "Gdzie ma działać",
  placesHelp:
    "Każde miejsce analizuje jeden plik naraz, a odtwarzanie ma pierwszeństwo. Węzeł transkodujący musi mieć obraz Kłos i dostęp do karty Intela (/dev/dri).",
  thisServer: "Ten serwer",
  ready: "Karta Intela gotowa",
  noGpu: "Brak karty Intela albo to nie jest obraz Kłos",
  offline: "Niedostępny",
  libraries: "Biblioteki",
  librariesHelp: "Najpierw idą najnowsze pliki. Nowe dochodzą same.",
  progress: "Gotowe: {ready} z {total}",
  failedCount: "Nieudane: {count}",
  running: "Teraz analizowane",
  idle: "Nic nie jest teraz analizowane.",
  pickBoth: "Żeby zacząć, włącz co najmniej jedną bibliotekę i jedno miejsce.",
  recent: "Ostatnio gotowe",
  failed: "Nieudane",
  retry: "Ponów nieudane",
  retried: "Dodano do kolejki: {count}",
  names: "Popraw nazwiska",
  namesHelp:
    "Każdy wiersz to jedna twarz znaleziona w filmie. Wybierz, kto to jest. Odtwarzacze od razu pokażą zmianę.",
  automatic: "Automatycznie",
  nobody: "Nikt z obsady",
  unknown: "Nierozpoznana osoba",
  onScreenFor: "{minutes} min na ekranie",
  noGroups: "W tym pliku nie znaleziono twarzy.",
  loadError: "Nie udało się wczytać ustawień.",
  saveError: "Nie udało się zapisać.",
  licence:
    "Przy pierwszym użyciu każde miejsce pobiera około 420 MB. Modele twarzy InsightFace są tylko do użytku niekomercyjnego.",
};

export function ot(key: keyof typeof en, values?: Record<string, string | number>): string {
  let text = (appIntl().locale.toLowerCase().startsWith("pl") ? pl : en)[key];
  for (const [name, value] of Object.entries(values ?? {})) {
    text = text.replace(`{${name}}`, String(value));
  }
  return text;
}
