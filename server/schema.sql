-- Single-store deployment: one account, many devices.
create table if not exists account (
  id int primary key default 1 check (id = 1),
  email text not null,
  password_hash text not null,
  created_at timestamptz not null default now(),
  password_changed_at timestamptz not null default now()
);

create table if not exists devices (
  id bigserial primary key,
  token_hash bytea not null unique,
  name text not null,
  platform text not null default '',
  device_key text not null,
  created_at timestamptz not null default now(),
  last_seen_at timestamptz not null default now(),
  last_ip text not null default '',
  revoked_at timestamptz
);

create table if not exists pairing_codes (
  code_hash bytea primary key,
  created_by bigint not null references devices (id) on delete cascade,
  expires_at timestamptz not null,
  used_at timestamptz
);

create table if not exists attempts (
  bucket text not null,
  at timestamptz not null default now()
);
create index if not exists attempts_bucket_at on attempts (bucket, at);

create sequence if not exists records_version;

-- kind, id and the JSON inside data follow the app's stored format (Portuguese field names),
-- so phones that already hold data keep working.
create table if not exists records (
  kind text not null,
  id text not null,
  data jsonb,
  m bigint not null,
  deleted boolean not null default false,
  device_key text not null default '',
  version bigint not null,
  updated_at timestamptz not null default now(),
  primary key (kind, id)
);
create index if not exists records_version_idx on records (version);

create table if not exists activity (
  id bigserial primary key,
  at timestamptz not null default now(),
  device_id bigint,
  action text not null,
  detail text not null default '',
  ip text not null default ''
);
create index if not exists activity_at on activity (at);

create table if not exists fiscal_certificate (
  id int primary key default 1 check (id = 1),
  pfx bytea not null,
  password bytea not null,
  holder text not null,
  cnpj text not null,
  valid_until bigint not null,
  updated_at timestamptz not null default now()
);
