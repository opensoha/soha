-- One structured reuse-feedback snapshot per inquiry. The mutable snapshot is
-- replaced atomically; no free text or inquiry body is duplicated here.
ALTER TABLE assistant_mesh_inquiries
    ADD COLUMN IF NOT EXISTS reuse_feedback JSONB;

ALTER TABLE assistant_mesh_inquiries
    DROP CONSTRAINT IF EXISTS assistant_mesh_inquiries_reuse_feedback_object;
ALTER TABLE assistant_mesh_inquiries
    ADD CONSTRAINT assistant_mesh_inquiries_reuse_feedback_object
    CHECK (reuse_feedback IS NULL OR jsonb_typeof(reuse_feedback) = 'object');
