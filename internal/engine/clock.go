package engine

import "time"

// realClock is the default domain.Clock.
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
