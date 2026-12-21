package netx

import (
	"time"

	"golang.org/x/sys/unix"
)

// watchAddrs : le noyau prévient quand une adresse change (Wi-Fi changé, câble branché) ; rien ne tourne en attendant.
func watchAddrs(fn func()) (stop func()) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return func() {}
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: unix.RTMGRP_IPV4_IFADDR | unix.RTMGRP_LINK}); err != nil {
		unix.Close(fd)
		return func() {}
	}
	var p [2]int
	if err := unix.Pipe2(p[:], unix.O_CLOEXEC); err != nil {
		unix.Close(fd)
		return func() {}
	}
	go func() {
		defer unix.Close(fd)
		defer unix.Close(p[0])
		buf := make([]byte, 16*1024)
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}, {Fd: int32(p[0]), Events: unix.POLLIN}}
		for {
			if _, err := unix.Poll(fds, -1); err == unix.EINTR {
				continue
			} else if err != nil || fds[1].Revents != 0 {
				return
			}
			time.Sleep(time.Second) // plusieurs changements arrivent d'un coup
			for {
				if _, _, err := unix.Recvfrom(fd, buf, unix.MSG_DONTWAIT); err != nil {
					break
				}
			}
			fn()
		}
	}()
	return func() { unix.Close(p[1]) }
}
