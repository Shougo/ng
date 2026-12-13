package kitty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
)

// shmDir is where glibc's shm_open() and shm_unlink() keep POSIX shared
// memory objects on Linux.
var shmDir = "/dev/shm"

// maxShmRead bounds what is read from a shared memory object that holds a
// PNG (the size of raw data follows from s and v). It is kitty's limit on
// the data of one image.
const maxShmRead = 400_000_000

// errRead is the one answer for every failure to read a shared memory
// object, as kitty gives for files: the reason (no such object, not a
// regular file, too small) is not told to the client.
var errRead = errors.New("failed to read image file")

// readShm reads the data of a t=s transmission: name is the shared memory
// object, size and offset are the S and O keys (size 0 = up to the end),
// and at most limit bytes are read. Once opened, the object is unlinked,
// whether the read succeeds or not, as the protocol asks: it is the
// client's way to hand the data over.
func readShm(name string, size, offset, limit int) ([]byte, error) {
	path, ok := shmPath(name)
	if !ok || size < 0 || offset < 0 {
		return nil, errRead
	}
	// O_NOFOLLOW and O_CLOEXEC as shm_open() adds them; O_NONBLOCK so that
	// a FIFO put there cannot block ng (kitty does the same).
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errRead
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	_ = syscall.Unlink(path)

	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errRead
	}
	n := max(st.Size()-int64(offset), 0)
	if size > 0 {
		n = int64(size)
	}
	n = min(n, int64(limit))
	data := make([]byte, n)
	got, err := io.ReadFull(io.NewSectionReader(f, int64(offset), n), data)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, errRead
	}
	if size > 0 && int64(got) < n {
		return nil, errRead // smaller than the client said
	}
	// Otherwise a short object is not an error here: the format check
	// reports that there is too little data, as kitty does.
	return data[:got], nil
}

// shmPath returns the file of the shared memory object name, refusing the
// names glibc's shm_open() refuses: after the leading slashes, the name
// must be one path component.
func shmPath(name string) (string, bool) {
	n := strings.TrimLeft(name, "/")
	if n == "" || n == "." || n == ".." || len(n) > 255 || strings.ContainsAny(n, "/\x00") {
		return "", false
	}
	return shmDir + "/" + n, true
}

// shmName decodes the payload of a t=s transmission: the base64 name of
// the object.
func shmName(payload []byte) (string, error) {
	raw, err := decodeBase64(payload)
	if err != nil {
		return "", fmt.Errorf("shared memory name: %w", err)
	}
	return string(raw), nil
}
