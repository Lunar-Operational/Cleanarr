package config

import "os"

// Load parses configuration from the process environment. STUB — owned by subagent 3.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom parses configuration using getenv (testable). Applies defaults and validates.
func LoadFrom(getenv func(string) string) (Config, error) { panic("TODO") }
