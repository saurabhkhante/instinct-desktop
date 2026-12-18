//go:build !darwin

package main

// On Windows and Linux the web view's own geolocation is used instead.
func currentLocation() (lat, lng float64, err error) { return 0, 0, errNoNativeLocation }
