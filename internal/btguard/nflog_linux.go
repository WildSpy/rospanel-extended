package btguard

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// The kernel's nfnetlink_log messages (linux/netfilter/nfnetlink_log.h). It needs only
// CAP_NET_ADMIN, which the service has; a packet socket would need CAP_NET_RAW.
const (
	nflogPacket = unix.NFNL_SUBSYS_ULOG << 8
	nflogConfig = unix.NFNL_SUBSYS_ULOG<<8 | 1

	nflogAttrPayload = 9
	cfgAttrCmd       = 1 // value 1: bind to the group
	cfgAttrMode      = 2 // copy range, and value 2: copy the packet
	cfgAttrQThresh   = 5
)

// listen passes on the packets the rules log until ctx ends.
func listen(ctx context.Context, saw func(packet []byte)) error {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_NETFILTER)
	if err != nil {
		return os.NewSyscallError("socket", err)
	}
	if err := subscribe(fd); err != nil {
		_ = unix.Close(fd)
		return err
	}
	go func() {
		defer unix.Close(fd)
		buf := make([]byte, 64*1024)
		for ctx.Err() == nil {
			n, _, err := unix.Recvfrom(fd, buf, 0)
			switch {
			case err == nil:
				eachPacket(buf[:n], saw)
			// The timeout is there to look at ctx; ENOBUFS means that packets were lost.
			case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EINTR), errors.Is(err, unix.ENOBUFS):
			default:
				return
			}
		}
	}()
	return nil
}

func subscribe(fd int) error {
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return os.NewSyscallError("bind", err)
	}
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		return os.NewSyscallError("setsockopt", err)
	}
	buf := make([]byte, 64*1024)
	for _, attr := range [][]byte{
		nlAttr(cfgAttrCmd, []byte{1}),
		nlAttr(cfgAttrMode, []byte{0, 0, 1, 0, 2, 0}),
		nlAttr(cfgAttrQThresh, []byte{0, 0, 0, 1}), // each packet at once
	} {
		msg := make([]byte, unix.NLMSG_HDRLEN+4, 64)
		binary.BigEndian.PutUint16(msg[unix.NLMSG_HDRLEN+2:], logGroup)
		msg = append(msg, attr...)
		binary.NativeEndian.PutUint32(msg, uint32(len(msg)))
		binary.NativeEndian.PutUint16(msg[4:], nflogConfig)
		binary.NativeEndian.PutUint16(msg[6:], unix.NLM_F_REQUEST|unix.NLM_F_ACK)
		if err := unix.Sendto(fd, msg, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
			return os.NewSyscallError("sendto", err)
		}
		if err := ack(fd, buf); err != nil {
			return fmt.Errorf("nflog group %d: %w", logGroup, err)
		}
	}
	return nil
}

// ack reads up to the answer to a request; packets may already come before it.
func ack(fd int, buf []byte) error {
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return os.NewSyscallError("recvfrom", err)
		}
		if n >= unix.NLMSG_HDRLEN+4 && binary.NativeEndian.Uint16(buf[4:]) == unix.NLMSG_ERROR {
			if e := -int32(binary.NativeEndian.Uint32(buf[unix.NLMSG_HDRLEN:])); e != 0 {
				return unix.Errno(e)
			}
			return nil
		}
	}
}

func nlAttr(typ uint16, value []byte) []byte {
	b := make([]byte, 4, 4+len(value)+3)
	binary.NativeEndian.PutUint16(b, uint16(4+len(value)))
	binary.NativeEndian.PutUint16(b[2:], typ)
	b = append(b, value...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// eachPacket walks the messages of one datagram and hands out their payload attribute.
func eachPacket(b []byte, saw func([]byte)) {
	next := func(size int) { b = b[min((size+3)&^3, len(b)):] }
	for len(b) >= unix.NLMSG_HDRLEN {
		size := int(binary.NativeEndian.Uint32(b))
		if size < unix.NLMSG_HDRLEN || size > len(b) {
			return
		}
		if binary.NativeEndian.Uint16(b[4:]) == nflogPacket && size >= unix.NLMSG_HDRLEN+4 {
			for a := b[unix.NLMSG_HDRLEN+4 : size]; len(a) >= 4; {
				l := int(binary.NativeEndian.Uint16(a))
				if l < 4 || l > len(a) {
					break
				}
				if binary.NativeEndian.Uint16(a[2:])&0x3fff == nflogAttrPayload {
					saw(a[4:l])
				}
				a = a[min((l+3)&^3, len(a)):]
			}
		}
		next(size)
	}
}
