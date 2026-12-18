CREATE TABLE studio_docs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  page TEXT NOT NULL CHECK (page IN ('shell','home','service','campaign','verticals','categories','category','search','product','store','brand','tag','checkout','activity','booking')),
  page_ref TEXT NOT NULL DEFAULT '' CHECK (length(page_ref) <= 64),
  name TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 80),
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','proposed','approved','rejected','live','archived')),
  version INT NOT NULL CHECK (version >= 1),
  doc JSONB NOT NULL,
  note TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
  publish_at TIMESTAMPTZ,
  created_by TEXT NOT NULL,
  decided_by TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (page, page_ref, version)
);
CREATE UNIQUE INDEX studio_docs_one_live ON studio_docs (page, page_ref) WHERE status = 'live';
CREATE INDEX studio_docs_due ON studio_docs (publish_at) WHERE status = 'approved' AND publish_at IS NOT NULL;
CREATE TABLE studio_preview_tokens (
  token TEXT PRIMARY KEY,
  doc_id UUID NOT NULL REFERENCES studio_docs(id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ NOT NULL
);
