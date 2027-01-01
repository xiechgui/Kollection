CREATE TABLE IF NOT EXISTS catalog (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1),
 revision INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO catalog(singleton) VALUES(1);

CREATE TABLE IF NOT EXISTS tags (
 id TEXT PRIMARY KEY NOT NULL,
 name TEXT NOT NULL,
 parent TEXT REFERENCES tags(id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX IF NOT EXISTS siblings ON tags(IFNULL(parent,''), name COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS properties (
 id TEXT PRIMARY KEY NOT NULL,
 owner TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
 name TEXT NOT NULL COLLATE NOCASE,
 kind TEXT NOT NULL,
 mode TEXT NOT NULL CHECK(mode IN ('single','set','list')),
 options TEXT NOT NULL,
 target TEXT REFERENCES tags(id) ON DELETE NO ACTION,
 reverse_name TEXT NOT NULL,
 extras TEXT NOT NULL,
 UNIQUE(owner,name)
);

CREATE TABLE IF NOT EXISTS items (
 id TEXT PRIMARY KEY NOT NULL,
 name TEXT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 revision INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS item_tags (
 item TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
 tag TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
 PRIMARY KEY(item,tag)
);
CREATE INDEX IF NOT EXISTS tagged ON item_tags(tag,item);

-- The position distinguishes repeated references with different credits.
CREATE TABLE IF NOT EXISTS entries (
 item TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
 property TEXT NOT NULL REFERENCES properties(id) ON DELETE CASCADE,
 position INTEGER NOT NULL,
 scalar TEXT,
 target TEXT REFERENCES items(id) ON DELETE NO ACTION,
 extras TEXT NOT NULL,
 CHECK((scalar IS NULL) != (target IS NULL)),
 PRIMARY KEY(item,property,position)
);
CREATE INDEX IF NOT EXISTS incoming ON entries(target,property) WHERE target IS NOT NULL;

CREATE INDEX IF NOT EXISTS items_updated ON items(updated_at DESC,id);
CREATE INDEX IF NOT EXISTS items_name ON items(name COLLATE NOCASE,id);
CREATE INDEX IF NOT EXISTS entries_by_property ON entries(property,item);

CREATE TABLE IF NOT EXISTS field_options (
 property TEXT PRIMARY KEY REFERENCES properties(id) ON DELETE CASCADE,
 read_only INTEGER NOT NULL, cover INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS previews (
 item TEXT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
 thumb BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS preferences (
 key TEXT PRIMARY KEY, value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS search_exclusions (
 property TEXT PRIMARY KEY REFERENCES properties(id) ON DELETE CASCADE
);
