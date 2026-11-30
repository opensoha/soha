-- Per-user onboarding state for the employee portal checklist. Missing rows
-- mean the guide is expanded and no step has been acknowledged manually.
CREATE TABLE IF NOT EXISTS portal_onboarding_progress (
    user_id VARCHAR(128) PRIMARY KEY,
    dismissed BOOLEAN NOT NULL DEFAULT FALSE,
    completed_steps_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_portal_onboarding_progress_updated_at
    ON portal_onboarding_progress (updated_at DESC);
