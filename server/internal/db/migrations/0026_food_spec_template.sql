-- HyperLocall — 0026 Food cards carry the veg mark.
-- Cooked food and sweets use the "food" spec template (veg / non-veg / egg, serves, spice level,
-- allergens). Only categories still on the blank template change, so an admin's own choice stays.
UPDATE category_config g SET spec_template = 'food'
FROM categories c
WHERE c.id = g.category_id AND c.key IN ('meals', 'snacks_sweets') AND g.spec_template = '';
