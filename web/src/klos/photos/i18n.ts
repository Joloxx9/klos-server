/**
 * Kłos photo library strings. They are not in the shared Silo translation
 * catalog; Polish and English follow the app language, every other language
 * reads English.
 */
import { appIntl } from "@/i18n";

const en = {
  photos: "Photos",
  albums: "Albums",
  all: "All",
  onlyPhotos: "Photos",
  onlyVideos: "Videos",
  onlyMotion: "Live & Motion",
  empty: "No photos yet. Add folders with photos and videos to the library and scan it.",
  emptyAlbum: "This album is empty.",
  loadError: "Could not load photos.",
  retry: "Try again",
  loadMore: "Load more",
  back: "Back",
  close: "Close",
  previous: "Previous",
  next: "Next",
  info: "Info",
  download: "Download",
  playMotion: "Play motion",
  live: "LIVE",
  motion: "MOTION",
  items: "{count} items",
  details: "Details",
  camera: "Camera",
  taken: "Taken",
  file: "File",
  size: "Size",
  dimensions: "Dimensions",
  location: "Location",
  openMap: "Open map",
  album: "Album",
  zoomIn: "Zoom in",
  zoomOut: "Fit to screen",
  topLevel: "All albums",
};

const pl: typeof en = {
  photos: "Zdjęcia",
  albums: "Albumy",
  all: "Wszystko",
  onlyPhotos: "Zdjęcia",
  onlyVideos: "Filmy",
  onlyMotion: "Ruchome",
  empty:
    "Nie ma jeszcze zdjęć. Dodaj do biblioteki foldery ze zdjęciami i filmami, a potem ją przeskanuj.",
  emptyAlbum: "Ten album jest pusty.",
  loadError: "Nie udało się wczytać zdjęć.",
  retry: "Spróbuj ponownie",
  loadMore: "Wczytaj więcej",
  back: "Wstecz",
  close: "Zamknij",
  previous: "Poprzednie",
  next: "Następne",
  info: "Informacje",
  download: "Pobierz",
  playMotion: "Odtwórz ruch",
  live: "LIVE",
  motion: "RUCH",
  items: "{count} elem.",
  details: "Szczegóły",
  camera: "Aparat",
  taken: "Data wykonania",
  file: "Plik",
  size: "Rozmiar",
  dimensions: "Wymiary",
  location: "Lokalizacja",
  openMap: "Otwórz mapę",
  album: "Album",
  zoomIn: "Powiększ",
  zoomOut: "Dopasuj do ekranu",
  topLevel: "Wszystkie albumy",
};

export type PhotoTextKey = keyof typeof en;

export function photoLocale(): string {
  return appIntl().locale;
}

export function pt(key: PhotoTextKey, values?: Record<string, string | number>): string {
  const table = photoLocale().toLowerCase().startsWith("pl") ? pl : en;
  let text = table[key];
  for (const [name, value] of Object.entries(values ?? {})) {
    text = text.replace(`{${name}}`, String(value));
  }
  return text;
}
