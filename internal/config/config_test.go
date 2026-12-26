package config_test

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/danishuahmad/car-time-backend/internal/config"
)

func TestLoadDefaultPort(t *testing.T) {
	t.Setenv("PORT", "") // restores the original value after the test
	if err := os.Unsetenv("PORT"); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
}

func TestLoadValidPort(t *testing.T) {
	for value, want := range map[string]int{"1": 1, "3000": 3000, "65535": 65535} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("PORT", value)
			cfg, err := config.Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Port != want {
				t.Errorf("Port = %d, want %d", cfg.Port, want)
			}
		})
	}
}

func TestLoadInvalidPort(t *testing.T) {
	values := []string{
		"", " ", "abc", "0", "-1", "+80", "65536", "99999999999999999999",
		"80.5", " 80", "80 ", "0x50", ":8080",
	}
	for _, value := range values {
		t.Run(strconv.Quote(value), func(t *testing.T) {
			t.Setenv("PORT", value)
			cfg, err := config.Load()
			if err == nil {
				t.Fatalf("Load() = %+v, want an error", cfg)
			}
			for _, want := range []string{"PORT", strconv.Quote(value)} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %s", err, want)
				}
			}
		})
	}
}
