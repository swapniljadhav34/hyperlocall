-- HyperLocall car profile for OSRM (three-wheelers and mini trucks, when the owner prepares the car
-- network instead of the motorbike one): OSRM's own car profile with left-hand driving for India.
-- prepare.sh mounts this file inside the OSRM image (/opt) under another name, so car.lua's own
-- libraries are found.

local car = dofile('/opt/car.lua')

-- setup returns the car settings with left-hand driving.
local function setup()
  local profile = car.setup()
  profile.properties.left_hand_driving = true
  return profile
end

return {
  setup = setup,
  process_way = car.process_way,
  process_node = car.process_node,
  process_turn = car.process_turn
}
