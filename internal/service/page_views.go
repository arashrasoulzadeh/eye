package service

import (
 "net/url"
 "regexp"
 "strings"
)

var pageID = regexp.MustCompile(`(?i)^(?:[0-9]+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{24})$`)

func pageViewGroup(dims map[string]any, mode string) string {
 if mode == "@page" {
  if title, ok := dims["title"].(string); ok && strings.TrimSpace(title) != "" { return strings.TrimSpace(title) }
 }
 raw, _ := dims["path"].(string)
 if raw == "" { raw, _ = dims["url"].(string) }
 u, err := url.Parse(raw)
 if err != nil || raw == "" || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") { return "(missing)" }
 path := u.EscapedPath()
 if path == "" { return "(missing)" }
 if !strings.HasPrefix(path, "/") { return "(missing)" }
 if mode != "@smart_path" { return path }
 parts := strings.Split(strings.TrimRight(path, "/"), "/")
 for i, part := range parts {
  if pageID.MatchString(part) { parts[i] = ":id" }
 }
 result := strings.Join(parts, "/")
 if result == "" { return "/" }
 return result
}
