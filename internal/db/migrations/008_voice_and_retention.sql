-- Auto voice-to-voice replies, Sunday weekly digest tracking, and referral attribution.
ALTER TABLE users ADD COLUMN voice_reply INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN last_digest_week TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN referred_by INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN referral_rewarded INTEGER NOT NULL DEFAULT 0;
