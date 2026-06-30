package subgo

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type CleanupPolicy string

const (
	CleanupNever    CleanupPolicy = "never"
	CleanupDaily    CleanupPolicy = "daily"
	CleanupWeekly   CleanupPolicy = "weekly"
	CleanupOnImport CleanupPolicy = "on-import"
)

func ParseCleanupPolicy(value string) (CleanupPolicy, error) {
	switch CleanupPolicy(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "_", "-"))) {
	case CleanupNever:
		return CleanupNever, nil
	case CleanupDaily:
		return CleanupDaily, nil
	case CleanupWeekly:
		return CleanupWeekly, nil
	case CleanupOnImport:
		return CleanupOnImport, nil
	default:
		return "", fmt.Errorf("unknown cleanup policy %q", value)
	}
}

func (p CleanupPolicy) Retention() time.Duration {
	switch p {
	case CleanupDaily:
		return 24 * time.Hour
	case CleanupWeekly:
		return 7 * 24 * time.Hour
	default:
		return 0
	}
}

type Config struct {
	ListenAddr        string
	DataFile          string
	SubscriptionToken string
	APIKey            string
	CleanupPolicy     CleanupPolicy
	CleanupInterval   time.Duration
	MaxRequestBytes   int64
}

func LoadConfig() (Config, error) {
	policy, err := ParseCleanupPolicy(envOr("CLEANUP_POLICY", string(CleanupNever)))
	if err != nil {
		return Config{}, err
	}

	interval, err := time.ParseDuration(envOr("CLEANUP_CHECK_INTERVAL", "1h"))
	if err != nil || interval <= 0 {
		return Config{}, errors.New("CLEANUP_CHECK_INTERVAL must be a positive Go duration, for example 1h")
	}

	config := Config{
		ListenAddr:        envOr("LISTEN_ADDR", ":8080"),
		DataFile:          envOr("DATA_FILE", "./data/nodes.json"),
		SubscriptionToken: strings.TrimSpace(os.Getenv("SUBSCRIPTION_TOKEN")),
		APIKey:            strings.TrimSpace(os.Getenv("API_KEY")),
		CleanupPolicy:     policy,
		CleanupInterval:   interval,
		MaxRequestBytes:   4 << 20,
	}

	if config.SubscriptionToken == "" {
		return Config{}, errors.New("SUBSCRIPTION_TOKEN is required")
	}
	if config.APIKey == "" {
		return Config{}, errors.New("API_KEY is required")
	}
	if config.SubscriptionToken == config.APIKey {
		return Config{}, errors.New("SUBSCRIPTION_TOKEN and API_KEY must be different")
	}
	return config, nil
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
