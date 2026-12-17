//go:build !darwin

package main

// On Windows and Linux every supported browser goes through kooky.
func extraChromiumSessions(errs *[]error) []browserCandidate { return nil }
