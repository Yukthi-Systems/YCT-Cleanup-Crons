-- Copy of the production chat schema, used by the integration tests.
-- Keep in sync with the application's migrations: the tests rely on its
-- foreign keys and ON DELETE actions.

-- User info table
CREATE TABLE users (
    identity_id UUID PRIMARY KEY,
    email VARCHAR(255) UNIQUE NOT NULL,
    domain VARCHAR(255) NOT NULL,

    organization_id UUID NOT NULL,
    organization_name VARCHAR(250) NOT NULL,

    enable_file_sharing BOOLEAN NOT NULL,
    file_size_limit_mb INTEGER NOT NULL,
    enable_group_chat BOOLEAN NOT NULL,
    enable_direct_chat BOOLEAN NOT NULL,

    ui_info JSONB NOT NULL DEFAULT '{"theme": "light", "avatar_url": null}',
    settings JSONB NOT NULL DEFAULT '{"notifications": true, "auto_update": false}',
    profile_info JSONB NOT NULL DEFAULT '{"display_name": null, "bio": null, "avatar_url": null}',
    draft_messages JSONB NOT NULL DEFAULT '{}',
    sticky_notes JSONB NOT NULL DEFAULT '{}',
    account_status VARCHAR(10) NOT NULL DEFAULT 'OFFLINE',  -- OFFLINE, ONLINE, AWAY, DND

    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);


-- User Session management table
CREATE TABLE sessions (
    identity_id UUID NOT NULL REFERENCES users(identity_id) ON DELETE CASCADE,
    organization_id UUID NOT NULL,

    refresh_token UUID PRIMARY KEY,

    sso_token VARCHAR(50) NOT NULL,
    fcm_token TEXT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '30 days')
);


-- Conversation Abstraction (Core Primitive)
CREATE TABLE conversations (
    conversation_id UUID PRIMARY KEY,
    organization_id UUID NOT NULL,

    conversation_type VARCHAR(20) NOT NULL, -- DM, GROUP, CHANNEL_PUBLIC, CHANNEL_PRIVATE
    created_by_id UUID REFERENCES users(identity_id),

    meta_data JSONB NOT NULL DEFAULT '{"name": null, "description": null}',

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);


-- Conversation Membership (Unified)
CREATE TABLE conversation_members (
    conversation_id UUID NOT NULL REFERENCES conversations(conversation_id) ON DELETE CASCADE,
    identity_id UUID NOT NULL REFERENCES users(identity_id) ON DELETE CASCADE,

    member_role VARCHAR(10) DEFAULT 'MEMBER', -- OWNER, ADMIN, MEMBER
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    mention_count INTEGER NOT NULL DEFAULT 0, -- For tracking unread mentions
    last_read_message_id UUID NULL, -- For tracking read receipts
    last_read_at TIMESTAMPTZ NULL,

    PRIMARY KEY (conversation_id, identity_id)
);


-- Messages with Threading Support
CREATE TABLE messages (
    message_id UUID PRIMARY KEY,    -- Ferroid-based ULID for global uniqueness and easy ordering
    organization_id UUID NOT NULL,

    conversation_id UUID NOT NULL REFERENCES conversations(conversation_id) ON DELETE CASCADE,

    sender_id UUID NOT NULL REFERENCES users(identity_id) ON DELETE CASCADE,

    -- Single-level threading (replies to messages, Null for top-level messages)
    parent_message_id UUID NULL REFERENCES messages(message_id) ON DELETE CASCADE,

    -- Payload (Actual Message Content)
    content TEXT,

    -- Reactions stored as JSONB for flexibility
    reactions JSONB NOT NULL DEFAULT '{}',

    meta_data JSONB NOT NULL DEFAULT '{"attachments": [], "previous_edits": []}',

    -- Lifecycle
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    edited_at TIMESTAMPTZ NULL
);


-- Thread tracking
CREATE TABLE channel_threads (
    thread_root_message_id UUID NOT NULL REFERENCES messages(message_id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES conversations(conversation_id) ON DELETE CASCADE,
    organization_id UUID NOT NULL,

    identity_id UUID NOT NULL REFERENCES users(identity_id) ON DELETE CASCADE,

    mention_count INTEGER NOT NULL DEFAULT 0,
    last_read_message_id UUID NULL REFERENCES messages(message_id) ON DELETE SET NULL,
    last_read_at TIMESTAMPTZ NULL,

    PRIMARY KEY (identity_id, thread_root_message_id)
);


-- Files in conversation
CREATE TABLE conversation_files (
    file_id UUID PRIMARY KEY,
    organization_id UUID NOT NULL,

    conversation_id UUID NOT NULL REFERENCES conversations(conversation_id) ON DELETE CASCADE,

    uploader_id UUID REFERENCES users(identity_id) ON DELETE SET NULL,

    file_name TEXT NOT NULL,
    file_type TEXT NOT NULL,
    file_size_bytes BIGINT NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
