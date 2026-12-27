package geo

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// Kinds of a .dat database.
const (
	KindDomain = "domain" // geosite: categories of domains
	KindIP     = "ip"     // geoip: categories of networks
)

// maxEntryHead bounds what is held of one category: its code and first member, which is
// all that is read. The rest is skipped over, so a 100 MB file costs a buffer.
const maxEntryHead = 4 << 10

var errNotDat = errors.New("not a geosite/geoip database")

// readDat reads a database's kind and its categories (lowercased, sorted). The file is
// v2ray's GeoSiteList/GeoIPList protobuf: a flat sequence of length-delimited entries
// (field 1), each a category code (field 1, string) and its members (field 2). Anything
// else — an HTML page served with a 200, a truncated transfer — is an error.
func readDat(path string) (kind string, codes []string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		tag, err := r.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, err
		}
		size, err := binary.ReadUvarint(r)
		if tag != 0x0A || err != nil || size > 1<<31 {
			return "", nil, errNotDat
		}
		head, err := r.Peek(int(min(size, maxEntryHead)))
		if err != nil {
			return "", nil, fmt.Errorf("%w: the file is cut short", errNotDat)
		}
		code, k := entryHead(head)
		if code == "" {
			return "", nil, errNotDat
		}
		if k != "" {
			if kind == "" {
				kind = k
			} else if kind != k {
				return "", nil, errNotDat
			}
		}
		codes = append(codes, strings.ToLower(code))
		// bufio.Reader.Discard takes an int; size is bounded above.
		if _, err := r.Discard(int(size)); err != nil {
			return "", nil, fmt.Errorf("%w: the file is cut short", errNotDat)
		}
	}
	if len(codes) == 0 || kind == "" {
		return "", nil, errNotDat
	}
	slices.Sort(codes)
	return kind, slices.Compact(codes), nil
}

// entryHead reads a category's code and, off its first member, its kind: a domain keeps
// its text in field 2 (after an optional type in field 1), a network its address bytes
// in field 1. "" for a category with no members.
func entryHead(b []byte) (code, kind string) {
	v, rest, ok := lenField(b, 0x0A)
	if !ok {
		return "", ""
	}
	code = string(v)
	// The member may be cut by the head's bound; its first bytes are enough.
	if len(rest) == 0 || rest[0] != 0x12 {
		return code, ""
	}
	_, n := binary.Uvarint(rest[1:])
	if n <= 0 || len(rest) < 1+n+2 {
		return code, ""
	}
	member := rest[1+n:]
	switch {
	case member[0] == 0x0A && (member[1] == 4 || member[1] == 16):
		return code, KindIP
	case member[0] == 0x08 || member[0] == 0x12:
		return code, KindDomain
	}
	return code, ""
}

func lenField(b []byte, tag byte) (v, rest []byte, ok bool) {
	if len(b) == 0 || b[0] != tag {
		return nil, nil, false
	}
	l, n := binary.Uvarint(b[1:])
	if n <= 0 || l > uint64(len(b)-1-n) {
		return nil, nil, false
	}
	b = b[1+n:]
	return b[:l], b[l:], true
}
