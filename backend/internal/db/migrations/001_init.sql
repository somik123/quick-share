-- All times are UTC Unix seconds.

CREATE TABLE topics (
    id               INTEGER PRIMARY KEY,
    name             TEXT    NOT NULL UNIQUE,          -- lower case
    password_hash    TEXT    NOT NULL DEFAULT '',      -- argon2id; '' = open topic
    password_version INTEGER NOT NULL DEFAULT 1,       -- +1 on each change; old access cookies stop working
    created_at       INTEGER NOT NULL,
    last_activity_at INTEGER NOT NULL,
    created_by_ip    TEXT    NOT NULL DEFAULT '',
    empty_since      INTEGER,                          -- NULL while the topic has messages
    message_count    INTEGER NOT NULL DEFAULT 0,
    bytes_used       INTEGER NOT NULL DEFAULT 0,       -- files only
    version          INTEGER NOT NULL DEFAULT 1        -- +1 on any change; used for ETags
);

CREATE TABLE messages (
    id                INTEGER PRIMARY KEY AUTOINCREMENT, -- never reused: live-update cursor
    topic_id          INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    body              TEXT    NOT NULL,                  -- Markdown, or the encrypted envelope (base64)
    encrypted         INTEGER NOT NULL DEFAULT 0,
    author_name       TEXT    NOT NULL,
    avatar_seed       TEXT    NOT NULL,
    created_at        INTEGER NOT NULL,
    expires_at        INTEGER NOT NULL,
    ip                TEXT    NOT NULL DEFAULT '',
    delete_token_hash TEXT    NOT NULL
);
CREATE INDEX messages_topic ON messages (topic_id, id);
CREATE INDEX messages_expiry ON messages (expires_at);

CREATE TABLE files (
    id            TEXT    PRIMARY KEY,                -- random, URL-safe
    topic_id      INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    message_id    INTEGER REFERENCES messages(id) ON DELETE SET NULL, -- NULL until posted
    original_name TEXT    NOT NULL,
    stored_name   TEXT    NOT NULL UNIQUE,            -- random; path FILES_DIR/<first 2 chars>/<stored_name>
    size          INTEGER NOT NULL,
    mime          TEXT    NOT NULL,
    is_image      INTEGER NOT NULL DEFAULT 0,
    width         INTEGER NOT NULL DEFAULT 0,
    height        INTEGER NOT NULL DEFAULT 0,
    encrypted     INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    expires_at    INTEGER NOT NULL,                   -- orphan deadline until posted, then the message's expiry
    ip            TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX files_topic ON files (topic_id);
CREATE INDEX files_message ON files (message_id);
CREATE INDEX files_expiry ON files (expires_at);

CREATE TABLE blocks (
    id          INTEGER PRIMARY KEY,
    cidr        TEXT    NOT NULL UNIQUE,
    reason      TEXT    NOT NULL,
    auto        INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER,                              -- NULL = permanent
    block_count INTEGER NOT NULL DEFAULT 1,           -- automatic blocks so far (length doubles each time)
    hits        INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE allowlist (
    id         INTEGER PRIMARY KEY,
    cidr       TEXT    NOT NULL UNIQUE,
    note       TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

CREATE TABLE admin_sessions (
    token_hash   TEXT    PRIMARY KEY,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    ip           TEXT    NOT NULL DEFAULT '',
    user_agent   TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE activity (
    id     INTEGER PRIMARY KEY,
    at     INTEGER NOT NULL,
    kind   TEXT    NOT NULL,                          -- rate_limit, block, unblock, admin, ...
    ip     TEXT    NOT NULL DEFAULT '',
    detail TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX activity_at ON activity (at);
