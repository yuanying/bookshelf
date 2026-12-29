package workgit

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"

	"github.com/go-git/go-git/v6/plumbing"
	packutil "github.com/go-git/go-git/v6/plumbing/format/packfile/util"
	"github.com/go-git/go-git/v6/plumbing/protocol/capability"
	"github.com/go-git/go-git/v6/plumbing/protocol/packp"
	gitbinary "github.com/go-git/go-git/v6/utils/binary"
)

// Preflight the exact bytes passed to ReceivePack. PreReceive runs AFTER
// unpacking, and RawObjectWriter sees deltas only after reconstruction. Bound
// both zlib output and reconstructed sizes before letting go-git allocate.
func checkPack(body []byte, limit int64) error {
	// git's chunked transfer probe
	if string(body) == "0000" {
		return nil
	}
	r := bytes.NewReader(body)
	var updates packp.UpdateRequests
	if err := updates.Decode(r); err != nil {
		return errRejected
	}
	if updates.Capabilities.Supports(capability.PushOptions) {
		var options packp.PushOptions
		if err := options.Decode(r); err != nil {
			return errRejected
		}
	}
	if r.Len() == 0 {
		for _, cmd := range updates.Commands {
			if !cmd.New.IsZero() {
				return errRejected
			}
		}
		return nil
	}
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil || string(header[:4]) != "PACK" {
		return errRejected
	}
	count := binary.BigEndian.Uint32(header[8:])
	// bound metadata even for empty objects
	if count > 100000 {
		return errLimit
	}
	for range count {
		first, err := r.ReadByte()
		if err != nil {
			return errRejected
		}
		typ := packutil.ObjectType(first)
		size, err := packutil.VariableLengthSize(first, r)
		if err != nil || !typ.Valid() {
			return errRejected
		}
		if size > uint64(limit) {
			return errLimit
		}
		limit -= int64(size)
		switch typ {
		case plumbing.OFSDeltaObject:
			if _, err := gitbinary.ReadVariableWidthInt(r); err != nil {
				return errRejected
			}
		case plumbing.REFDeltaObject:
			if _, err := io.CopyN(io.Discard, r, 20); err != nil {
				return errRejected
			}
		}
		target, err := checkStream(r, int64(size), typ.IsDelta())
		if err != nil {
			return err
		}
		if target > uint64(limit) {
			return errLimit
		}
		limit -= int64(target)
	}
	// go-git verifies the SHA-1 trailer
	if r.Len() != 20 {
		return errRejected
	}
	return nil
}

func checkStream(r *bytes.Reader, size int64, delta bool) (uint64, error) {
	z, err := zlib.NewReader(r)
	if err != nil {
		return 0, errRejected
	}
	defer func() { _ = z.Close() }()
	limited := &io.LimitedReader{R: z, N: size + 1}
	var target uint64
	if delta {
		// The first two varints in the delta are the base and result lengths.
		br := bufio.NewReader(limited)
		if _, err := binary.ReadUvarint(br); err != nil {
			return 0, errRejected
		}
		target, err = binary.ReadUvarint(br)
		if err != nil {
			return 0, errRejected
		}
	}
	if _, err := io.Copy(io.Discard, limited); err != nil || limited.N != 1 {
		return 0, errRejected
	}
	return target, nil
}
