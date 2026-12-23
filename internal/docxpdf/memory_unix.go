//go:build unix

package docxpdf

import "golang.org/x/sys/unix"

func reserve(size int) ([]byte, error) {
	return unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE|unix.MAP_NORESERVE)
}

func commit([]byte) error { return nil }

func release(room []byte) { _ = unix.Munmap(room) }

// block fills the place the next mapping would get, for good. It takes no memory.
func block(size int) {
	_, _ = unix.Mmap(-1, 0, size, unix.PROT_NONE, unix.MAP_ANON|unix.MAP_PRIVATE)
}

// ours tells whether the folder belongs to the user the program runs as.
func ours(dir string) bool {
	var s unix.Stat_t
	return unix.Lstat(dir, &s) == nil && int(s.Uid) == unix.Geteuid()
}
