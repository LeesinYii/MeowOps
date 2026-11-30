//go:build !windows

package perfhistory

import "time"

type Sample struct {
	At      time.Time `json:"at"`
	CPU     float64   `json:"cpu"`
	Memory  uint64    `json:"memory"`
	Disk    float64   `json:"disk"`
	Network float64   `json:"network"`
}

func Start(string) {}

func Samples(time.Time) []Sample { return nil }

func All() []Sample { return nil }

func Latest() (Sample, bool) { return Sample{}, false }
