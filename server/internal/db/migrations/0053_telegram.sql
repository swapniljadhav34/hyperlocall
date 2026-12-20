-- 0053: Telegram carries login codes and notifications (owner decision, Dec 2026: no SMS).
-- A phone is linked to a Telegram chat when the person shares their own number with the bot
-- (Telegram has already checked that number). One phone has one chat; one Telegram account has
-- one phone, so linking again replaces the older row.
CREATE TABLE telegram_links (
    phone             TEXT PRIMARY KEY CHECK (phone ~ '^\+91[6-9][0-9]{9}$'),
    chat_id           BIGINT NOT NULL,
    telegram_user_id  BIGINT NOT NULL UNIQUE,
    linked_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_sent_at      TIMESTAMPTZ
);
CREATE INDEX telegram_links_chat_idx ON telegram_links (chat_id);

-- Notes sent by Telegram are logged like push and WhatsApp.
ALTER TABLE message_log DROP CONSTRAINT IF EXISTS message_log_channel_check;
ALTER TABLE message_log ADD CONSTRAINT message_log_channel_check CHECK (channel IN ('fcm','apns','whatsapp','sms','telegram'));
