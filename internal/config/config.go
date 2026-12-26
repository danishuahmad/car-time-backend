// Package config loads the program's settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
)

const defaultPort = 8080

// Config holds the program's settings.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port int
}

// Load reads the settings from the environment. An unset PORT means the
// default port. A PORT that is set but empty is an error, like any other value
// that is not a port number.
func Load() (Config, error) {
	value, ok := os.LookupEnv("PORT")
	if !ok {
		return Config{Port: defaultPort}, nil
	}

	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return Config{}, fmt.Errorf("invalid PORT %q: must be a number from 1 to 65535", value)
	}
	return Config{Port: int(port)}, nil
}
