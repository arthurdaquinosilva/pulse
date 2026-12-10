//go:build linux

// Package platform selects the metrics.Source for the running OS.
package platform

import (
	"github.com/arthurdaquinosilva/pulse/internal/linux"
	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// NewSource returns the native metrics source.
func NewSource() (metrics.Source, error) { return linux.New(), nil }
