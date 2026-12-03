-- Portal space map floors store the editable layout as JSON so a save is a
-- single revision-checked write. Cross-floor person-seat and resource-binding
-- uniqueness is enforced by the owning repository inside the save transaction.
CREATE TABLE IF NOT EXISTS public.space_map_floors (
    id text PRIMARY KEY CHECK (id ~ '^[A-Za-z0-9_-]{1,128}$'),
    name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    kind text NOT NULL CHECK (kind IN ('office', 'machine_room')),
    width double precision NOT NULL CHECK (width > 0),
    depth double precision NOT NULL CHECK (depth > 0),
    version integer NOT NULL CHECK (version > 0),
    placements jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(placements) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_space_map_floors_kind_name
    ON public.space_map_floors (kind, name, id);

-- Only the latest foreground signal per principal is retained. There is no
-- activity history, session token, or request detail in this table.
CREATE TABLE IF NOT EXISTS public.space_map_activity (
    user_id varchar(128) PRIMARY KEY,
    last_foreground_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_space_map_activity_last_foreground
    ON public.space_map_activity (last_foreground_at DESC);
