//go:build darwin && cgo

package darwinaclprobe

/*
#cgo CFLAGS: -D_DARWIN_C_SOURCE
#include <errno.h>
#include <sys/types.h>
#include <sys/stat.h>
#include <sys/fcntl.h>
#include <sys/acl.h>

static int soptraz_acl_property_present(int fd, int *present) {
	filesec_t security = filesec_init();
	if (security == NULL) {
		return errno != 0 ? errno : ENOMEM;
	}

	struct stat info;
	if (fstatx_np(fd, &info, security) != 0) {
		int saved_errno = errno != 0 ? errno : EIO;
		filesec_free(security);
		return saved_errno;
	}

	int valid = 0;
	if (filesec_query_property(security, FILESEC_ACL, &valid) != 0) {
		int saved_errno = errno != 0 ? errno : EIO;
		filesec_free(security);
		return saved_errno;
	}

	filesec_free(security);
	*present = valid;
	return 0;
}

// Test-only fixture: attach an explicit zero-entry extended ACL. This is
// intentionally separate from Inspect and is called only on a temporary file.
static int soptraz_set_empty_extended_acl(int fd) {
	acl_t empty_acl = acl_init(0);
	if (empty_acl == NULL) {
		return errno != 0 ? errno : ENOMEM;
	}

	int result = acl_set_fd_np(fd, empty_acl, ACL_TYPE_EXTENDED);
	int saved_errno = errno;
	acl_free(empty_acl);
	if (result != 0) {
		return saved_errno != 0 ? saved_errno : EIO;
	}
	return 0;
}
*/
import "C"

import (
	"fmt"
	"os"
	"syscall"
)

func inspectDescriptor(fd uintptr) (State, error) {
	if fd > uintptr(^uint32(0)>>1) {
		return StateUnknown, fmt.Errorf("%w: descriptor fuera de rango", ErrInvalidFile)
	}
	var present C.int
	result := C.soptraz_acl_property_present(C.int(fd), &present)
	if result != 0 {
		return StateUnknown, syscall.Errno(result)
	}
	switch present {
	case 0:
		return StateAbsent, nil
	case 1:
		return StatePresent, nil
	default:
		return StateUnknown, ErrInvalidACLState
	}
}

func setEmptyExtendedACLForTest(file *os.File) error {
	if file == nil {
		return ErrInvalidFile
	}
	result := C.soptraz_set_empty_extended_acl(C.int(file.Fd()))
	if result != 0 {
		return syscall.Errno(result)
	}
	return nil
}
