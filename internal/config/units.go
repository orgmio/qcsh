package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Duration time.Duration

func (d *Duration) UnmarshalText(data []byte) error {
	v, err := time.ParseDuration(string(data))
	*d = Duration(v)
	return err
}

type Size int

func (s *Size) UnmarshalText(data []byte) error {
	value := strings.ToLower(strings.TrimSpace(string(data)))
	for _, unit := range []struct {
		suffix string
		scale  int
	}{{"mib", 1 << 20}, {"mb", 1 << 20}, {"kib", 1024}, {"kb", 1024}, {"b", 1}, {"", 1}} {
		if n, ok := strings.CutSuffix(value, unit.suffix); ok {
			v, err := strconv.ParseUint(strings.TrimSpace(n), 10, 32)
			if err != nil || v > 1<<20 {
				return fmt.Errorf("invalid session.resume_buffer %q", data)
			}
			*s = Size(int(v) * unit.scale)
			return nil
		}
	}
	return fmt.Errorf("invalid size")
}
