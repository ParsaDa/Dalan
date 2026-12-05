//go:build linux

package service

import "syscall"

// openPacketSocket opens and closes the raw packet socket the pck, sni, l2tcp and faketcp carriers need.
func openPacketSocket() error {
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW, 0)
	if err != nil {
		return err
	}
	return syscall.Close(fd)
}
