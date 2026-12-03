-- Keep the team experience-card receipt with the reply; legacy rows default to no receipt.
ALTER TABLE assistant_mesh_inquiries
    ADD COLUMN IF NOT EXISTS shared_experience_card BOOLEAN NOT NULL DEFAULT FALSE;
