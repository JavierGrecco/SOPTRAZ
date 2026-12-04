//go:build linux

package artifact

import "golang.org/x/sys/unix"

func renameNoReplaceAt(fromDirFD int, fromName string, toDirFD int, toName string) error {
	return unix.Renameat2(fromDirFD, fromName, toDirFD, toName, unix.RENAME_NOREPLACE)
}
