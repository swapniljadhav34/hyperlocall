-- 0056: the door charge goes to the pilot.
--
-- A customer who refuses a direct-pay order at the door owes the charge to the pilot who made the
-- trip, never to HyperLocall: the store owes it when it kept it from a prepaid refund, the customer
-- when nothing was paid.
ALTER TABLE pilot_direct_dues DROP CONSTRAINT pilot_direct_dues_reason_check;
ALTER TABLE pilot_direct_dues ADD CONSTRAINT pilot_direct_dues_reason_check
    CHECK (reason IN ('free_delivery','trip_back','cancelled_ride','return_pickup','rto','refused_at_door'));
