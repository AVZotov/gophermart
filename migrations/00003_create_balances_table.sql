-- +goose Up
CREATE TABLE balances
(
    user_id         BIGINT PRIMARY KEY REFERENCES users (id) ON DELETE RESTRICT,
    current_cents   BIGINT NOT NULL DEFAULT 0,
    withdrawn_cents BIGINT NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE balances;
