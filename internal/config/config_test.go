package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFlag_PrecedesEnv(t *testing.T) {
	t.Setenv("RUN_ADDRESS", "env-address")

	cfg := new(Config)
	require.NoError(t, parseFlag(cfg, []string{"-a", "flag-address"}))
	require.NoError(t, parseEnv(cfg))

	assert.Equal(t, "flag-address", cfg.RunAddress)
}

func TestParseEnv_FallsBackWhenFlagUnset(t *testing.T) {
	t.Setenv("RUN_ADDRESS", "env-address")
	t.Setenv("DATABASE_URI", "env-dsn")
	t.Setenv("ACCRUAL_SYSTEM_ADDRESS", "env-accrual")

	cfg := new(Config)
	require.NoError(t, parseFlag(cfg, nil))
	require.NoError(t, parseEnv(cfg))

	assert.Equal(t, "env-address", cfg.RunAddress)
	assert.Equal(t, "env-dsn", cfg.DatabaseURI)
	assert.Equal(t, "env-accrual", cfg.AccrualSystemAddress)
}

func TestValidate_MissingRunAddress(t *testing.T) {
	cfg := &Config{DatabaseURI: "dsn", AccrualSystemAddress: "addr"}

	err := validate(cfg)

	assert.Error(t, err)
}

func TestValidate_MissingDatabaseURI(t *testing.T) {
	cfg := &Config{RunAddress: "addr", AccrualSystemAddress: "addr"}

	err := validate(cfg)

	assert.Error(t, err)
}

func TestValidate_MissingAccrualSystemAddress(t *testing.T) {
	cfg := &Config{RunAddress: "addr", DatabaseURI: "dsn"}

	err := validate(cfg)

	assert.Error(t, err)
}

func TestValidate_AllPresent(t *testing.T) {
	cfg := &Config{RunAddress: "addr", DatabaseURI: "dsn", AccrualSystemAddress: "addr"}

	assert.NoError(t, validate(cfg))
}

func TestParseFlag_DefaultsJWTSecret(t *testing.T) {
	cfg := new(Config)
	require.NoError(t, parseFlag(cfg, nil))

	assert.Equal(t, defaultJWTSecret, cfg.JWTSecret)
}

func TestParseFlag_UnknownPositionalArgument(t *testing.T) {
	cfg := new(Config)

	err := parseFlag(cfg, []string{"unexpected-arg"})

	assert.Error(t, err)
}
