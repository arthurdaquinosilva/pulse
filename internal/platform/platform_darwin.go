//go:build darwin

// Package platform selects the metrics.Source for the running OS.
package platform

import (
	"github.com/arthurdaquinosilva/pulse/internal/darwin"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// NewSource returns the native metrics source.
func NewSource() (metrics.Source, error) { return darwin.New(), nil }
