CREATE COLLATION ru_hr (provider = icu, locale = 'ru');

CREATE TABLE users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    login varchar(32) NOT NULL UNIQUE,
    password_hash text NOT NULL,
    role text NOT NULL DEFAULT 'pending' CHECK (role IN ('pending', 'hr', 'admin')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE departments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name varchar(100) COLLATE ru_hr NOT NULL UNIQUE CHECK (btrim(name) <> '')
);
CREATE UNIQUE INDEX departments_name_ci ON departments (lower(name));

CREATE TABLE positions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name varchar(100) COLLATE ru_hr NOT NULL UNIQUE CHECK (btrim(name) <> '')
);
CREATE UNIQUE INDEX positions_name_ci ON positions (lower(name));

CREATE TABLE employees (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    full_name varchar(150) COLLATE ru_hr NOT NULL CHECK (btrim(full_name) <> ''),
    personnel_no varchar(24) NOT NULL UNIQUE,
    department_id bigint NOT NULL REFERENCES departments(id) ON DELETE RESTRICT,
    position_id bigint NOT NULL REFERENCES positions(id) ON DELETE RESTRICT,
    hire_date date NOT NULL,
    status text NOT NULL CHECK (status IN ('active', 'leave', 'dismissed'))
);
CREATE INDEX employees_department_idx ON employees (department_id);
CREATE INDEX employees_position_idx ON employees (position_id);
CREATE INDEX employees_name_idx ON employees (full_name, id);
CREATE INDEX employees_hire_date_idx ON employees (hire_date, id);
