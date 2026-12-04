package sysinfo

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
)

// ErrUnsupported marks a value the current platform cannot provide. It is
// permanent: consumers can hide the field rather than retry.
var ErrUnsupported = errors.New("unsupported on " + runtime.GOOS)

// unsupported wraps an error so that errors.Is(err, ErrUnsupported) holds
// while keeping the backend's own message.
func unsupported(err error) error {
	return fmt.Errorf("%w: %v", ErrUnsupported, err)
}

// errSink collects per-path errors from concurrent section goroutines.
type errSink struct {
	mu   sync.Mutex
	errs map[string]string
}

func (s *errSink) add(path string, err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errs == nil {
		s.errs = map[string]string{}
	}
	s.errs[path] = err.Error()
}

// result returns the collected map, nil when empty, so that Errors is
// omitted from JSON on a clean collection.
func (s *errSink) result() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.errs) == 0 {
		return nil
	}
	out := make(map[string]string, len(s.errs))
	for k, v := range s.errs {
		out[k] = v
	}
	return out
}
