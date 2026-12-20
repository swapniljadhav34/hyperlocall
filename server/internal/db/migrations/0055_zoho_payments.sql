-- Zoho Payments: a second online gateway beside Razorpay (UPI, cards, net banking), switched on in
-- the console's switchboard. Money reaches the platform first and the shop is paid in its payout,
-- exactly as with Razorpay; refunds go back through the gateway that took the money.
ALTER TABLE orders DROP CONSTRAINT orders_payment_method_check;
ALTER TABLE orders ADD CONSTRAINT orders_payment_method_check
    CHECK (payment_method IN ('upi_store','upi_at_door','cash','razorpay','upi_platform','exchange','none','zoho'));
ALTER TABLE payments DROP CONSTRAINT payments_provider_check;
ALTER TABLE payments ADD CONSTRAINT payments_provider_check
    CHECK (provider IN ('upi_store','upi_platform','upi_at_door','cash','razorpay','fake','bank','zoho'));
ALTER TABLE card_refunds ADD COLUMN provider TEXT NOT NULL DEFAULT 'razorpay' CHECK (provider IN ('razorpay','zoho'));
