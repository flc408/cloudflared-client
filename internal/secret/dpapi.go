//go:build windows

package secret

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func Protect(plain []byte) ([]byte, error) {
	in := dataBlob(plain)
	var out windows.DataBlob
	if err := windows.CryptProtectData(in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

func Unprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, errors.New("empty ciphertext")
	}
	in := dataBlob(cipher)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	return takeBlob(&out), nil
}

func dataBlob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func takeBlob(b *windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(b.Data))))
	src := unsafe.Slice(b.Data, b.Size)
	dst := make([]byte, len(src))
	copy(dst, src)
	return dst
}
