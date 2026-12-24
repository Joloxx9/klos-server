package requests

import (
	"context"
	"errors"
	"testing"
)

// routeAdmin is an administrator viewer for the routing tests.
var routeAdmin = Viewer{UserID: 1, IsAdmin: true}

func TestRouteAdministrationRequiresAdmin(t *testing.T) {
	svc := newTestService(newFakeStore())
	member := Viewer{UserID: 2}
	if _, err := svc.ListRoutesAdmin(context.Background(), member); !errors.Is(err, ErrForbidden) {
		t.Fatalf("list: err = %v", err)
	}
	if _, err := svc.CreateRoute(context.Background(), member, Route{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("create: err = %v", err)
	}
	if _, err := svc.PreviewRoute(context.Background(), member, MediaTypeMovie, 1, 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("preview: err = %v", err)
	}
}

// A setup whose only server is marked 4K keeps it in Everything else's 4K
// slot; rules can still be added, and saving that fallback is valid.
func TestRulesAllowedWithFourKOnlyFallback(t *testing.T) {
	store := newFakeStore()
	in := routerInst("radarr-4k")
	in.PluginConfig = map[string]any{"service_kind": "radarr", "root_folder": "/movies", "is_4k": true}
	in.SupportedMediaTypes = []string{"movie"}
	store.integrations = append(store.integrations, in)
	fallback := Route{ID: FallbackRouteID(MediaTypeMovie), MediaType: MediaTypeMovie, Position: 1000,
		Name: fallbackRouteName, Enabled: true, IsFallback: true,
		UHD: RouteDestination{IntegrationID: "radarr-4k"}}
	store.routes = []Route{fallback}
	svc := newTestServiceWithTMDB(store, &fakeTMDBClient{})

	if err := svc.validateRoute(context.Background(), &fallback); err != nil {
		t.Fatalf("4K-only fallback: %v", err)
	}
	rule := Route{MediaType: MediaTypeMovie, Name: "Animation", Enabled: true,
		Conditions: RouteConditions{GenreIDs: []int{16}},
		UHD:        RouteDestination{IntegrationID: "radarr-4k", Overrides: map[string]any{"quality_profile_id": 13}}}
	if _, err := svc.CreateRoute(context.Background(), routeAdmin, rule); err != nil {
		t.Fatalf("create rule with 4K-only fallback: %v", err)
	}

	empty := fallback
	empty.UHD = RouteDestination{}
	if err := svc.validateRoute(context.Background(), &empty); err == nil {
		t.Fatal("fallback with no server: want a validation error")
	}
}
