//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework CoreLocation -framework Foundation

void instinctRequestLocation(void);
*/
import "C"

import (
	"errors"
	"sync"
	"time"
)

type fix struct {
	lat, lng float64
	code     int
}

var (
	locMu      sync.Mutex
	locWaiters []chan fix
)

//export instinctLocationResult
func instinctLocationResult(lat, lng C.double, code C.int) {
	locMu.Lock()
	ws := locWaiters
	locWaiters = nil
	locMu.Unlock()
	for _, w := range ws {
		w <- fix{float64(lat), float64(lng), int(code)}
	}
}

// currentLocation asks macOS where the computer is. The first time, macOS
// asks the person whether the app may use their location.
func currentLocation() (lat, lng float64, err error) {
	ch := make(chan fix, 1)
	locMu.Lock()
	locWaiters = append(locWaiters, ch)
	locMu.Unlock()
	C.instinctRequestLocation()
	select {
	case f := <-ch:
		switch f.code {
		case 0:
			return f.lat, f.lng, nil
		case 1:
			return 0, 0, errLocationDenied
		default:
			return 0, 0, errors.New("your location is not available right now")
		}
	case <-time.After(60 * time.Second): // leaves time to answer the macOS prompt
		return 0, 0, errors.New("finding your location took too long")
	}
}
