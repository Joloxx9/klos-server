package catalog

// Other videos libraries (media_folders.plain_videos) hold private videos:
// every file is its own unmatched, match-ignored item (PlainVideoLinker). They
// are never matched, recommended, used as a taste signal or listed as
// needing a match.

// OtherVideoItemWhere is true when the item at contentIDExpr belongs to an
// Other videos library.
func OtherVideoItemWhere(contentIDExpr string) string {
	return `EXISTS (
		SELECT 1 FROM media_item_libraries ovl
		JOIN media_folders ovf ON ovf.id = ovl.media_folder_id
		WHERE ovl.content_id = ` + contentIDExpr + ` AND ovf.plain_videos)`
}

// NotOtherVideoItemWhere is true when the item at contentIDExpr belongs to no
// Other videos library.
func NotOtherVideoItemWhere(contentIDExpr string) string {
	return "NOT " + OtherVideoItemWhere(contentIDExpr)
}
