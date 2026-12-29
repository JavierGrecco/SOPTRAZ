//go:build !windows

package windowsmigration

import (
	"io"
	"os"
)

type unsupportedMigrationBundleFileSystem struct{}

func newNativeBundleFileSystem() BundleFileSystem {
	return unsupportedMigrationBundleFileSystem{}
}

func (unsupportedMigrationBundleFileSystem) ValidateDirectory(string) error {
	return ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) ValidatePath(string, string, bool) error {
	return ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) MkdirTemp(string, string) (string, error) {
	return "", ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) Mkdir(string) error {
	return ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) Lstat(string) (os.FileInfo, error) {
	return nil, ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) OpenSource(string) (io.ReadCloser, error) {
	return nil, ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) CreateExclusive(string) (BundleSyncWriteCloser, error) {
	return nil, ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) OpenDestination(string) (io.ReadCloser, error) {
	return nil, ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) AvailableBytes(string) (uint64, error) {
	return 0, ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) Rename(string, string) error {
	return ErrBundleCaptureUnsupported
}

func (unsupportedMigrationBundleFileSystem) RemoveAll(string) error {
	return ErrBundleCaptureUnsupported
}
