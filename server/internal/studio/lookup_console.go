package studio

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Pick lists for the console's forms (dropdowns instead of typed ids). Unlike the Studio lists they
// include everything an admin may pick, not only what is live with stock.

// lookupAllCategories lists every active category at any depth, searchable, with its path as the
// label ("Footwear › Running shoes") and the service as the sub-line.
func (s *Service) lookupAllCategories(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `WITH RECURSIVE tree AS (
			SELECT c.id, c.name_en::text AS path, c.service_key FROM categories c WHERE c.parent_id IS NULL AND c.is_active
			UNION ALL
			SELECT k.id, t.path || ' › ' || k.name_en, k.service_key FROM categories k JOIN tree t ON k.parent_id = t.id WHERE k.is_active)
		SELECT id::text, path, service_key FROM tree
		WHERE ($1 = '' OR service_key = $1) AND ($2 = '' OR path ILIKE '%' || $2 || '%')
		ORDER BY path LIMIT $3`, a.vertical, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}

// lookupAllBrands lists every brand, searchable (verified brands say so).
func (s *Service) lookupAllBrands(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT b.id::text, b.name, CASE WHEN b.is_verified THEN 'Verified' ELSE '' END FROM brands b
		WHERE ($1 = '' OR b.name ILIKE '%' || $1 || '%') ORDER BY b.name LIMIT $2`, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}

// lookupAllStores lists every store whatever its status, searchable, with its status as the sub-line.
func (s *Service) lookupAllStores(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT st.id::text, st.name, st.status FROM stores st
		WHERE ($1 = '' OR st.name ILIKE '%' || $1 || '%') ORDER BY st.name LIMIT $2`, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}

// lookupPilots lists pilots by name or phone ending, with vehicle and status as the sub-line.
func (s *Service) lookupPilots(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT p.user_id::text, CASE WHEN p.name = '' THEN 'Pilot ' || right(coalesce(u.phone, ''), 4) ELSE p.name END,
			replace(p.vehicle_class, '_', ' ') || ' · ' || p.onboarding || ' · …' || right(coalesce(u.phone, ''), 4)
		FROM pilots p JOIN users u ON u.id = p.user_id
		WHERE ($1 = '' OR p.name ILIKE '%' || $1 || '%' OR coalesce(u.phone, '') LIKE '%' || $1) ORDER BY p.name LIMIT $2`, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}

// lookupCities lists active cities, searchable.
func (s *Service) lookupCities(ctx context.Context, a lookupArgs) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT ci.id::text, ci.name, CASE WHEN ci.is_active THEN 'GST state ' || ci.state_code ELSE 'Switched off' END FROM cities ci
		WHERE ($1 = '' OR ci.name ILIKE '%' || $1 || '%') ORDER BY ci.is_active DESC, ci.name LIMIT $2`, likeSafe(a.q), a.limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Item, error) {
		var it Item
		return it, row.Scan(&it.ID, &it.Label, &it.Sub)
	})
}
