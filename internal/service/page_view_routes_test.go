package service

import "testing"

func TestPageViewRouteTemplates(t *testing.T) {
	routes := []string{"/products/:product", "/products/sale", "/users/:user/orders/:order"}
	if err := validatePageViewRoutes(routes); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, want string }{
		{"/products/blue-shoes?ref=x", "/products/:product"},
		{"/users/ali/orders/123", "/users/:user/orders/:order"},
		{"/other/123", "/other/:id"},
		{"/products/blue-shoes/reviews", "/products/blue-shoes/reviews"},
	} {
		if got := pageViewRouteGroup(map[string]any{"path": tc.path}, "@smart_path", routes); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.path, got, tc.want)
		}
	}
	if got := pageViewRouteGroup(map[string]any{"path": "/products/blue-shoes"}, "@path", routes); got != "/products/blue-shoes" {
		t.Fatalf("exact path changed: %q", got)
	}
	for _, routes := range [][]string{{"products/:id"}, {"/a?x=1"}, {"/a/:bad-name"}, {"/a", "/a"}} {
		if err := validatePageViewRoutes(routes); err == nil {
			t.Errorf("accepted invalid routes %v", routes)
		}
	}
}
