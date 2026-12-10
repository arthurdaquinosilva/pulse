//go:build !darwin && !linux

// Package platform selects the metrics.Source for the running OS.
package platform

import (
	"fmt"
	"runtime"

	"github.com/arthurdaquinosilva/pulse/internal/metrics"
)

// NewSource returns the native metrics source.
func NewSource() (metrics.Source, error) {
	return nil, fmt.Errorf("pulse does not support %s yet (macOS and Linux only)", runtime.GOOS)
}
