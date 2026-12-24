import { lazy, Suspense } from "react";
import { useParams } from "react-router";

import { isPhotosLibraryType } from "@/components/admin/libraries/libraryTypes";
import { useUserLibraries } from "@/hooks/queries/libraries";
import LibraryPage from "@/pages/LibraryPage";

const PhotosPage = lazy(() => import("./photos/PhotosPage"));

/**
 * Kłos: /library/:libraryId shows a photo library's timeline and albums, and
 * every other library as Silo's library page.
 */
export default function LibraryRoute() {
  const { libraryId } = useParams<{ libraryId: string }>();
  const { data: libraries } = useUserLibraries();
  const id = Number(libraryId);
  const library = libraries?.find((l) => l.id === id);
  if (library && isPhotosLibraryType(library.type)) {
    return (
      <Suspense fallback={null}>
        <PhotosPage key={library.id} libraryId={library.id} libraryName={library.name} />
      </Suspense>
    );
  }
  return <LibraryPage />;
}
