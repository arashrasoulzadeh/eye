package service

import "testing"

func TestPageViewGroup(t *testing.T) {
 cases := []struct { dims map[string]any; mode, want string }{
  {map[string]any{"path":"/products/123?utm_source=x#fragment"}, "@smart_path", "/products/:id"},
  {map[string]any{"url":"https://example.com/products/456/reviews"}, "@smart_path", "/products/:id/reviews"},
  {map[string]any{"path":"/users/550e8400-e29b-41d4-a716-446655440000"}, "@smart_path", "/users/:id"},
  {map[string]any{"path":"/blog/hello-world"}, "@smart_path", "/blog/hello-world"},
  {map[string]any{"path":"/products/123"}, "@path", "/products/123"},
  {map[string]any{"title":"Pricing","path":"/pricing"}, "@page", "Pricing"},
  {map[string]any{"path":"/pricing"}, "@page", "/pricing"},
  {map[string]any{"url":"https://example.com"}, "@path", "(missing)"},
  {map[string]any{"path":"/"}, "@smart_path", "/"},
  {map[string]any{}, "@smart_path", "(missing)"},
 }
 for _, c := range cases {
  if got := pageViewGroup(c.dims,c.mode); got != c.want { t.Errorf("%v %s: got %q want %q",c.dims,c.mode,got,c.want) }
 }
}
