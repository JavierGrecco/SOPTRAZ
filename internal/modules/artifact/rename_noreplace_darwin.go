//go:build darwin

package artifact

import "golang.org/x/sys/unix"

func renameNoReplaceAt(fromDirFD int, fromName string, toDirFD int, toName string) error {
	return unix.RenameatxNp(fromDirFD, fromName, toDirFD, toName, unix.RENAME_EXCL)
}
