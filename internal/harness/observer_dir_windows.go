//go:build windows

package harness

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// safeopen on Windows opens files only. Open each directory relative to
// the previous directory handle so archive enumeration cannot follow a junction.
func openMapDir(root, rel string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	h, err := windows.CreateFile(name, windows.FILE_GENERIC_READ, share, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(rel, `\`) {
		var info windows.ByHandleFileInformation
		if err := windows.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			windows.CloseHandle(h)
			return nil, ErrMapUnavailable
		}
		name, err := windows.NewNTUnicodeString(part)
		if err != nil {
			windows.CloseHandle(h)
			return nil, err
		}
		attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: h, ObjectName: name, Attributes: windows.OBJ_CASE_INSENSITIVE}
		attrs.Length = uint32(unsafe.Sizeof(attrs))
		var next windows.Handle
		var result windows.IO_STATUS_BLOCK
		err = windows.NtCreateFile(&next, windows.FILE_GENERIC_READ, &attrs, &result, nil, 0, share, windows.FILE_OPEN,
			windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
		windows.CloseHandle(h)
		if err != nil {
			return nil, err
		}
		h = next
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		windows.CloseHandle(h)
		return nil, ErrMapUnavailable
	}
	return os.NewFile(uintptr(h), rel), nil
}
