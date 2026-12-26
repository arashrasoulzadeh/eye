package service

import (
	"fmt"
	"regexp"
	"strings"
)

var routeParameter = regexp.MustCompile(`^:[A-Za-z][A-Za-z0-9_]*$`)
var routeLiteral = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

func validatePageViewRoutes(routes []string) error {
	if len(routes) > 50 {
		return fmt.Errorf("at most 50 page view routes are allowed")
	}
	seen := make(map[string]bool)
	for _, route := range routes {
		if len(route) > 256 || !strings.HasPrefix(route, "/") || seen[route] {
			return fmt.Errorf("invalid or duplicate page view route")
		}
		seen[route] = true
		if route == "/" {
			continue
		}
		parts := strings.Split(route[1:], "/")
		if len(parts) > 32 {
			return fmt.Errorf("too many route segments")
		}
		for _, part := range parts {
			if !routeParameter.MatchString(part) && !routeLiteral.MatchString(part) {
				return fmt.Errorf("invalid page view route segment")
			}
		}
	}
	return nil
}

func pageViewRouteGroup(dims map[string]any, mode string, routes []string) string {
	if mode != "@smart_path" || len(routes) == 0 {
		return pageViewGroup(dims, mode)
	}
	path := pageViewGroup(dims, "@path")
	if path == "(missing)" {
		return path
	}
	parts := strings.Split(path, "/")
	for _, route := range routes {
		pattern := strings.Split(route, "/")
		if len(pattern) != len(parts) {
			continue
		}
		match := true
		for i, segment := range pattern {
			if segment != parts[i] && !(routeParameter.MatchString(segment) && parts[i] != "") {
				match = false
				break
			}
		}
		if match {
			return route
		}
	}
	return pageViewGroup(dims, mode)
}
