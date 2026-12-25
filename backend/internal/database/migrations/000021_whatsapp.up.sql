-- When somebody agreed to reminders on WhatsApp. NULL: no messages.
ALTER TABLE users ADD COLUMN whatsapp_consent_at TIMESTAMP WITH TIME ZONE;
