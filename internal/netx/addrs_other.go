//go:build !linux && !windows

package netx

import "time"

// watchAddrs : sur macOS, une vérification par minute en attendant mieux (SCNetworkReachability).
func watchAddrs(fn func()) (stop func()) {
	t := time.NewTicker(time.Minute)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-t.C:
				fn()
			case <-done:
				t.Stop()
				return
			}
		}
	}()
	return func() { close(done) }
}
