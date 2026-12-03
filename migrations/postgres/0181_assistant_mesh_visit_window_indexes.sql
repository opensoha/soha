-- The organization visit projection spans actors and uses a bounded creation
-- window. Existing participant-first indexes continue to serve self reads.
CREATE INDEX IF NOT EXISTS assistant_mesh_inquiries_visit_window
    ON assistant_mesh_inquiries (created_at DESC, id DESC) INCLUDE (caller_id, owner_id)
    WHERE caller_id <> owner_id;

CREATE INDEX IF NOT EXISTS assistant_mesh_delegations_visit_window
    ON assistant_mesh_delegations (created_at DESC, id DESC) INCLUDE (caller_id, owner_id)
    WHERE caller_id <> owner_id;
