-- 0054: what the customer's UPI app said after paying (owner decision, Dec 2026: the customer never
-- types a UTR). The app reads the UPI app's reply (Status, txnId, ApprovalRefNo) and sends it; the
-- store sees it next to the amount and confirms in its own bank app. The reply is never trusted as
-- payment: only the store's (or finance's, or a signed bank) confirmation marks a payment paid.
ALTER TABLE payments
    ADD COLUMN app_result    TEXT CHECK (app_result IS NULL OR app_result IN ('success','failure','submitted','no_result')),
    ADD COLUMN app_txn_id    TEXT CHECK (app_txn_id IS NULL OR app_txn_id ~ '^[A-Za-z0-9._:-]{1,64}$'),
    ADD COLUMN app_result_at TIMESTAMPTZ;
