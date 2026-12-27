package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

// pageViewDetails streams only the fields needed for page reports. Bounds apply
// to groups and distinct identities, and any loss is reported as truncated.
func (q *QueryService) pageViewDetails(ctx context.Context, in DimensionInput) (DimensionResult, error) {
	out := DimensionResult{Execution: "page_view_stream", Rows: []DimensionRow{}}
	if !in.FullRange || len(in.Types) != 1 || in.Types[0] != "page_view" || in.Operation != "count" ||
		(in.Group != "@smart_path" && in.Group != "@path" && in.Group != "@page") ||
		in.Split != "" || in.TimeBucket != "" || len(in.Filters) > 0 || in.FilterKey != "" ||
		in.Summary || in.IncludeTrend || in.DiscoverCorrelations || in.Correlate != "" || in.DrillGroup != nil ||
		(in.PageViewParent != nil && (in.Group != "@path" || len(*in.PageViewParent) > 2048)) {
		return out, fmt.Errorf("invalid page view detail scope")
	}
	if err := validatePageViewRoutes(in.PageViewRoutes); err != nil {
		return out, err
	}
	type bucket struct {
		row             DimensionRow
		users, sessions map[string]struct{}
	}
	// Repeated dimensions are common in page-view traffic. Cache only the
	// resolved group for this request, with strict entry and byte limits.
	resolved := make(map[string]string)
	resolvedBytes := 0
	resolve := func(raw string) string {
		if group, ok := resolved[raw]; ok {
			return group
		}
		var dims map[string]any
		group := ""
		if json.Unmarshal([]byte(raw), &dims) == nil {
			if in.PageViewParent == nil || pageViewRouteGroup(dims, "@smart_path", in.PageViewRoutes) == *in.PageViewParent {
				group = pageViewRouteGroup(dims, in.Group, in.PageViewRoutes)
			}
		}
		cost := len(raw) + len(group)
		if len(resolved) < 4096 && cost <= 4*1024*1024-resolvedBytes {
			resolved[raw] = group
			resolvedBytes += cost
		}
		return group
	}
	groups := map[string]*bucket{}
	identities, bytes := 0, 0
	addIdentity := func(set map[string]struct{}, id string) {
		if id == "" {
			return
		}
		if _, ok := set[id]; ok {
			return
		}
		if identities >= 200000 || bytes+len(id) > 8*1024*1024 {
			out.Truncated = true
			return
		}
		set[id] = struct{}{}
		identities++
		bytes += len(id)
	}
	err := q.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if q.SetTenantContext != nil {
			if err := q.SetTenantContext(tx, in.Tenant); err != nil {
				return err
			}
		}
		rows, err := tx.Model(&model.Event{}).Select("dims, user_id, session_id").
			Where("tenant_id = ? AND event_name = ? AND client_ts >= ? AND client_ts <= ?", in.Tenant, "page_view", in.From, in.To).Rows()
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			var raw, user, session sql.NullString
			if err := rows.Scan(&raw, &user, &session); err != nil {
				return err
			}
			out.Scanned++
			if len(raw.String) > 262144 {
				out.Truncated = true
				continue
			}
			group := resolve(raw.String)
			if group == "" || group == "(missing)" {
				continue
			}
			out.Matched++
			b := groups[group]
			if b == nil {
				if len(groups) >= 5000 || len(group) > 2048 || bytes+len(group) > 8*1024*1024 {
					out.Truncated = true
					continue
				}
				b = &bucket{row: DimensionRow{Group: group}, users: map[string]struct{}{}, sessions: map[string]struct{}{}}
				groups[group] = b
				bytes += len(group)
			}
			b.row.Count++
			b.row.Value++
			addIdentity(b.users, user.String)
			addIdentity(b.sessions, session.String)
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	for _, b := range groups {
		b.row.Users = len(b.users)
		b.row.Sessions = len(b.sessions)
		out.Rows = append(out.Rows, b.row)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Group < b.Group
	})
	if len(out.Rows) > 1000 {
		out.Rows = out.Rows[:1000]
		out.Truncated = true
	}
	return out, nil
}
