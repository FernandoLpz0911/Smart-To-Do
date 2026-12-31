create table if not exists users (
    id            bigserial primary key,
    email         text not null unique,
    password_hash text not null,
    time_zone     text not null default 'UTC',
    created_at    timestamptz not null default now()
);

create table if not exists repeats (
    id         bigserial primary key,
    user_id    bigint not null references users(id),
    rule       text not null,
    starts_on  date not null,
    time_zone  text not null,
    ended_at   timestamptz
);

create table if not exists tasks (
    id         bigserial primary key,
    user_id    bigint not null references users(id),
    title      text not null,
    plan_when  text not null default '',
    due_on     date,
    due_time   text not null default '',
    state      text not null check (state in ('inbox','today','later','done','deleted')),
    repeat_id  bigint references repeats(id),
    created_at timestamptz not null default now()
);

create index if not exists tasks_user_state_idx on tasks (user_id, state);

-- The background job that copies a repeating task can run twice without making
-- two copies: the same repeat and day can exist only once.
create unique index if not exists tasks_repeat_due_uq
    on tasks (repeat_id, due_on) where repeat_id is not null;

create table if not exists events (
    id         bigserial primary key,
    user_id    bigint not null references users(id),
    task_id    bigint not null references tasks(id),
    kind       text not null,
    before     jsonb not null,
    after      jsonb not null,
    at         timestamptz not null default now()
);

create index if not exists events_user_idx on events (user_id, id);

-- A request key the server has already answered. A repeated request with the
-- same key gets the first answer back; a reused key with a different body is
-- refused.
create table if not exists request_keys (
    user_id    bigint not null references users(id),
    key        text not null,
    body_hash  text not null,
    response   jsonb not null,
    created_at timestamptz not null default now(),
    primary key (user_id, key)
);

create table if not exists sessions (
    token      text primary key,
    user_id    bigint not null references users(id),
    created_at timestamptz not null default now()
);
