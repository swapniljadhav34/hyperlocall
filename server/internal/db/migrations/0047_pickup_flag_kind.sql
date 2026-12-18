-- Stage 1: the pickup geofence (delivery.pickup_radius_m) records a pilot who tries to collect an
-- order away from the store as 'far_from_pickup', next to the existing 'far_from_drop'.
ALTER TABLE pilot_location_flags DROP CONSTRAINT pilot_location_flags_kind_check;
ALTER TABLE pilot_location_flags ADD CONSTRAINT pilot_location_flags_kind_check
    CHECK (kind IN ('mock_location','impossible_jump','device_check_failed','far_from_drop','far_from_pickup','wrong_codes'));
