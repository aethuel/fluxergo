package main

import (
	"os"
	"strings"
)

// loadEnv reads settings such as the token from a file with lines like NAME=value. What is already set counts more.
func loadEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return // there does not have to be one
	}
	for line := range strings.Lines(string(data)) {
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if _, set := os.LookupEnv(name); found && !set && !strings.HasPrefix(name, "#") {
			_ = os.Setenv(name, strings.Trim(value, `"'`))
		}
	}
}
