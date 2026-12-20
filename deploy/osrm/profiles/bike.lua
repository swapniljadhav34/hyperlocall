-- HyperLocall motorbike profile for OSRM (most pilots ride motorbikes).
-- It is OSRM's own car profile with four changes:
--   * India drives on the left (turn costs follow it);
--   * access is read from motorcycle tags first, so roads closed to two-wheelers (some
--     expressways and flyovers) are avoided and lanes open only to them are used;
--   * a motorbike's size, so narrow lanes and low clearances do not block it;
--   * city motorbike speeds (the server also learns real ETA factors from finished rides).
-- prepare.sh mounts this file next to car.lua inside the OSRM image (/opt), so car.lua's own
-- libraries are found.

local car = dofile('/opt/car.lua')

-- setup returns the car settings with the motorbike changes.
local function setup()
  local profile = car.setup()
  profile.properties.left_hand_driving = true
  profile.properties.max_speed_for_map_matching = 100/3.6 -- 100 km/h in metres per second
  profile.access_tags_hierarchy = Sequence { 'motorcycle', 'motor_vehicle', 'vehicle', 'access' }
  profile.restrictions = Sequence { 'motorcycle', 'motor_vehicle', 'vehicle' }
  profile.vehicle_height = 1.5 -- metres
  profile.vehicle_width = 0.9 -- metres
  profile.vehicle_length = 2.1 -- metres
  profile.vehicle_weight = 300 -- kilograms, with rider and goods
  -- km/h on free roads; city traffic is learned from real rides.
  profile.speeds = Sequence {
    highway = {
      motorway = 60, motorway_link = 35,
      trunk = 55, trunk_link = 30,
      primary = 45, primary_link = 25,
      secondary = 40, secondary_link = 22,
      tertiary = 32, tertiary_link = 18,
      unclassified = 22, residential = 20,
      living_street = 10, service = 12
    }
  }
  return profile
end

return {
  setup = setup,
  process_way = car.process_way,
  process_node = car.process_node,
  process_turn = car.process_turn
}
