DELETE FROM notifications WHERE channel = 'whatsapp'; -- the older version would show them in the app
ALTER TABLE users DROP COLUMN whatsapp_consent_at;
