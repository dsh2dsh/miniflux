// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// Parser handles configuration parsing.
type Parser struct {
	opts *options
}

// NewParser returns a new Parser.
func NewParser() *Parser { return &Parser{opts: NewOptions()} }

func (self *Parser) WithFilename(filename string) error {
	return self.opts.WithFilename(filename)
}

// ParseEnvironmentVariables loads configuration values from environment
// variables.
func (self *Parser) ParseEnvironmentVariables() (*options, error) {
	if err := env.Parse(self.env()); err != nil {
		return nil, fmt.Errorf("config: failed parse env vars: %w", err)
	} else if err := self.opts.init(); err != nil {
		return nil, fmt.Errorf("config: failed parse options: %w", err)
	}
	return self.opts, nil
}

func (self *Parser) env() *envOptions { return &self.opts.env }

// ParseEnvFile loads configuration values from a local file and from
// environment variables after that.
func (self *Parser) ParseEnvFile(filename string) (*options, error) {
	if err := self.WithFilename(filename); err != nil {
		return nil, err
	}

	envMap, err := godotenv.Read(filename)
	if err != nil {
		return nil, fmt.Errorf("config: failed parse %q: %w", filename, err)
	}

	err = env.ParseWithOptions(self.env(), env.Options{Environment: envMap})
	if err != nil {
		return nil, fmt.Errorf("config: failed parse %q: %w", filename, err)
	}
	return self.ParseEnvironmentVariables()
}
