package netx

import (
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

var notifyAddrChange = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("NotifyAddrChange")

// watchAddrs : Windows prévient quand une adresse change ; rien ne tourne en attendant.
func watchAddrs(fn func()) (stop func()) {
	var stopped atomic.Bool
	go func() {
		for !stopped.Load() {
			if r, _, _ := notifyAddrChange.Call(0, 0); r != 0 || stopped.Load() {
				return
			}
			time.Sleep(time.Second)
			fn()
		}
	}()
	return func() { stopped.Store(true) }
}
