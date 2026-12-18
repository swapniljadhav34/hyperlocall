-- Studio: the account, login and welcome screens are built from blocks too.
ALTER TABLE studio_docs DROP CONSTRAINT IF EXISTS studio_docs_page_check;
ALTER TABLE studio_docs ADD CONSTRAINT studio_docs_page_check CHECK (page IN ('shell','home','service','campaign','verticals','categories','category','search','product','store','brand','tag','checkout','activity','booking','account','login','welcome'));
