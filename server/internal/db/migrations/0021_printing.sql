-- 0021: Printing (go-live step 7). A customer uploads files, makes a print job (copies, sides, page
-- ranges, a note for the shop) and orders it as a basket line of the shop's printing offer. The
-- server counts the pages and sets the line's quantity; the app never does. Files are private, only
-- the customer and the shop of the order can read them, and they are deleted after delivery.

-- print_files: one uploaded file. storage_key is '' once the file is deleted (the row stays so the
-- order still shows what was printed).
CREATE TABLE print_files (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id),
    storage_key   TEXT NOT NULL DEFAULT '',
    file_name     TEXT NOT NULL CHECK (length(file_name) BETWEEN 1 AND 120),
    content_type  TEXT NOT NULL CHECK (content_type IN ('application/pdf','image/jpeg','image/png')),
    size_bytes    INT NOT NULL CHECK (size_bytes > 0),
    pages         INT NOT NULL CHECK (pages BETWEEN 1 AND 2000),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX print_files_user_idx ON print_files (user_id, created_at DESC);
CREATE INDEX print_files_live_idx ON print_files (created_at) WHERE deleted_at IS NULL;

-- print_jobs: what to print. pages is the billable pages for one copy (sum of the chosen ranges);
-- the order line's quantity is pages × copies. order_id is set when the job is ordered (once).
CREATE TABLE print_jobs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id),
    copies        INT NOT NULL CHECK (copies BETWEEN 1 AND 1000),
    sides         TEXT NOT NULL DEFAULT 'single' CHECK (sides IN ('single','double')),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    pages         INT NOT NULL CHECK (pages >= 1),
    order_id      UUID REFERENCES orders(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX print_jobs_user_idx ON print_jobs (user_id, created_at DESC);
CREATE INDEX print_jobs_order_idx ON print_jobs (order_id) WHERE order_id IS NOT NULL;

-- print_job_files: the files of a job, in print order, each with its page range ('' = all pages).
CREATE TABLE print_job_files (
    job_id        UUID NOT NULL REFERENCES print_jobs(id),
    position      INT NOT NULL CHECK (position BETWEEN 1 AND 20),
    file_id       UUID NOT NULL REFERENCES print_files(id),
    page_range    TEXT NOT NULL DEFAULT '' CHECK (length(page_range) <= 100),
    pages         INT NOT NULL CHECK (pages >= 1),
    PRIMARY KEY (job_id, position)
);
CREATE INDEX print_job_files_file_idx ON print_job_files (file_id);

-- order_items.print_job_id ties a basket line to its print job (shown on the shop's job sheet).
ALTER TABLE order_items ADD COLUMN print_job_id UUID REFERENCES print_jobs(id);
