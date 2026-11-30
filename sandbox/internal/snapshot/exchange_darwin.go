package snapshot

import "golang.org/x/sys/unix"

func ExchangeDirs(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
