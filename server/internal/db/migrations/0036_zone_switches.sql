-- Live switches per zone that server-driven Legos follow: a rain alert, a hot-day note and a
-- "deliveries are slower" note. Ops turn them on in the Lego Studio (Live switches page); a row
-- means the switch is on, until `until` when it is set (it then ends by itself). Turning a switch
-- off deletes its row. Store-level switches (open or closed, busy, stock) stay with the store owner.
CREATE TABLE zone_switches (
    zone_id  BIGINT NOT NULL REFERENCES zones(id) ON DELETE CASCADE,
    key      TEXT NOT NULL CHECK (key IN ('rain', 'heat', 'busy')),
    until    TIMESTAMPTZ,
    set_by   TEXT NOT NULL CHECK (length(set_by) BETWEEN 1 AND 120),
    set_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (zone_id, key)
);
