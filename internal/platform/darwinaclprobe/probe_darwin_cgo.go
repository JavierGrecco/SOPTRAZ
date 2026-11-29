//go:build darwin && cgo

package darwinaclprobe

/*
#cgo CFLAGS: -D_DARWIN_C_SOURCE
#include <errno.h>
#include <membership.h>
#include <stdint.h>
#include <string.h>
#include <sys/types.h>
#include <sys/stat.h>
#include <sys/attr.h>
#include <sys/fcntl.h>
#include <sys/acl.h>
#include <unistd.h>

static int soptraz_check_acl_volume(int fd) {
	struct attrlist attributes;
	struct {
		uint32_t length;
		vol_capabilities_attr_t capabilities;
	} buffer;

	memset(&attributes, 0, sizeof(attributes));
	memset(&buffer, 0, sizeof(buffer));
	attributes.bitmapcount = ATTR_BIT_MAP_COUNT;
	attributes.volattr = ATTR_VOL_CAPABILITIES;

	if (fgetattrlist(fd, &attributes, &buffer, sizeof(buffer), 0) != 0) {
		return errno != 0 ? errno : EIO;
	}
	if (buffer.length < sizeof(buffer)) {
		return EIO;
	}

	const uint32_t acl_support = VOL_CAP_INT_EXTENDED_SECURITY;
	const uint32_t valid = buffer.capabilities.valid[VOL_CAPABILITIES_INTERFACES];
	const uint32_t enabled = buffer.capabilities.capabilities[VOL_CAPABILITIES_INTERFACES];
	if ((valid & acl_support) == 0) {
		return EOPNOTSUPP;
	}
	if ((enabled & acl_support) == 0) {
		return EOPNOTSUPP;
	}
	return 0;
}

static int soptraz_acl_property_present(int fd, int *present) {
	int volume_error = soptraz_check_acl_volume(fd);
	if (volume_error != 0) {
		return volume_error;
	}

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
	*present = valid != 0 ? 1 : 0;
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

// Test-only fixture: explicitly remove the ACL property from a temporary
// object using the public filesec removal marker. This avoids depending on
// ACL inheritance from the CI runner's temporary directory.
static int soptraz_remove_acl_for_test(int fd) {
	filesec_t security = filesec_init();
	if (security == NULL) {
		return errno != 0 ? errno : ENOMEM;
	}

	if (filesec_set_property(security, FILESEC_ACL, _FILESEC_REMOVE_ACL) != 0) {
		int saved_errno = errno != 0 ? errno : EIO;
		filesec_free(security);
		return saved_errno;
	}
	int result = fchmodx_np(fd, security);
	int saved_errno = errno;
	filesec_free(security);
	if (result != 0) {
		return saved_errno != 0 ? saved_errno : EIO;
	}
	return 0;
}

// Test-only control: persist a non-empty ACL that grants read-data to the
// file owner. This confirms the descriptor query detects an actual ACE.
static int soptraz_set_owner_read_acl_for_test(int fd) {
	acl_t acl = acl_init(0);
	if (acl == NULL) {
		return errno != 0 ? errno : ENOMEM;
	}

	acl_entry_t entry;
	if (acl_create_entry(&acl, &entry) != 0) {
		int saved_errno = errno != 0 ? errno : EIO;
		acl_free(acl);
		return saved_errno;
	}

	uuid_t owner_uuid;
	if (mbr_uid_to_uuid(getuid(), owner_uuid) != 0) {
		int saved_errno = errno != 0 ? errno : EIO;
		acl_free(acl);
		return saved_errno;
	}

	acl_permset_t permissions;
	if (acl_set_tag_type(entry, ACL_EXTENDED_ALLOW) != 0 ||
	    acl_set_qualifier(entry, owner_uuid) != 0 ||
	    acl_get_permset(entry, &permissions) != 0 ||
	    acl_clear_perms(permissions) != 0 ||
	    acl_add_perm(permissions, ACL_READ_DATA) != 0 ||
	    acl_set_permset(entry, permissions) != 0) {
		int saved_errno = errno != 0 ? errno : EIO;
		acl_free(acl);
		return saved_errno;
	}

	int result = acl_set_fd_np(fd, acl, ACL_TYPE_EXTENDED);
	int saved_errno = errno;
	acl_free(acl);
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

func removeACLForTest(file *os.File) error {
	if file == nil {
		return ErrInvalidFile
	}
	result := C.soptraz_remove_acl_for_test(C.int(file.Fd()))
	if result != 0 {
		return syscall.Errno(result)
	}
	return nil
}

func setOwnerReadACLForTest(file *os.File) error {
	if file == nil {
		return ErrInvalidFile
	}
	result := C.soptraz_set_owner_read_acl_for_test(C.int(file.Fd()))
	if result != 0 {
		return syscall.Errno(result)
	}
	return nil
}

