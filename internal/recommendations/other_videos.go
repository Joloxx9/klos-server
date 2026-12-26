package recommendations

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// applyRecommendationAccess applies the profile's listed library access and keeps
// items of Other videos libraries (private videos) out of every
// recommendation candidate set.
func applyRecommendationAccess(keyColumn string, filter catalog.AccessFilter, conditions *[]string, args *[]any, argIdx *int) {
	catalog.ApplyListedLibraryAccessFilter(keyColumn, filter, conditions, args, argIdx)
	*conditions = append(*conditions, catalog.NotOtherVideoItemWhere(keyColumn))
}

// isOtherVideoItem reports whether itemID belongs to an Other videos library;
// such an item gets no More like this.
func (r *Repo) isOtherVideoItem(ctx context.Context, itemID string) bool {
	if r == nil || r.pool == nil || itemID == "" {
		return false
	}
	var yes bool
	if err := r.pool.QueryRow(ctx, `SELECT `+catalog.OtherVideoItemWhere("$1::text"), itemID).Scan(&yes); err != nil {
		return false
	}
	return yes
}
