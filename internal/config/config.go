// Package config loads the program's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

const (
	defaultPort     = 8080
	defaultCarsFile = "cars.json"
)

// Config holds the program's settings.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port int
	// CarsFile is the path of the file that holds the cars.
	CarsFile string
}

// Load reads the settings from the environment. An unset variable means its
// default. A variable that is set but empty is an error, like any other invalid
// value.
func Load() (Config, error) {
	port, err := loadPort()
	if err != nil {
		return Config{}, err
	}
	carsFile, err := loadCarsFile()
	if err != nil {
		return Config{}, err
	}
	return Config{Port: port, CarsFile: carsFile}, nil
}

func loadPort() (int, error) {
	value, ok := os.LookupEnv("PORT")
	if !ok {
		return defaultPort, nil
	}
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return 0, fmt.Errorf("invalid PORT %q: must be a number from 1 to 65535", value)
	}
	return int(port), nil
}

func loadCarsFile() (string, error) {
	value, ok := os.LookupEnv("CARS_FILE")
	if !ok {
		return defaultCarsFile, nil
	}
	if value == "" {
		return "", errors.New("invalid CARS_FILE: must be a file path, not empty")
	}
	return value, nil
}
