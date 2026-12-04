package s3sync

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const recallAttributes = windows.FILE_ATTRIBUTE_OFFLINE | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS

var reopenFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

func desktopPath() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Desktop, windows.KF_FLAG_DEFAULT)
}

func skipSource(root *os.Root, path string, entry fs.DirEntry) (bool, error) {
	if !entry.IsDir() && entry.Type() != fs.ModeIrregular && !entry.Type().IsRegular() {
		return true, nil
	}
	info, err := entry.Info()
	if err != nil {
		return false, err
	}
	attrs := info.Sys().(*syscall.Win32FileAttributeData).FileAttributes
	if attrs&recallAttributes != 0 {
		return true, nil
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false, nil
	}
	file, err := root.OpenFile(path, os.O_RDONLY|windows.O_FILE_FLAG_OPEN_REPARSE_POINT|windows.O_FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return false, err
	}
	defer file.Close()
	_, allowed, err := localFileFlags(windows.Handle(file.Fd()), entry.IsDir())
	return !allowed, err
}

func openSource(root *os.Root, path string) (*os.File, error) {
	file, err := root.OpenFile(path, os.O_RDONLY|windows.O_FILE_FLAG_OPEN_REPARSE_POINT|windows.O_FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	flags, allowed, err := localFileFlags(windows.Handle(file.Fd()), false)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errors.New("the source is no longer a local file")
	}
	// Reopen the same file with read-only sharing while hashing and uploading.
	handle, _, err := reopenFile.Call(file.Fd(), windows.GENERIC_READ, windows.FILE_SHARE_READ, uintptr(flags))
	if windows.Handle(handle) == windows.InvalidHandle {
		return nil, fmt.Errorf("reopen file with read-only sharing: %w", err)
	}
	_, allowed, err = localFileFlags(windows.Handle(handle), false)
	if err == nil && !allowed {
		err = errors.New("the source is no longer a local file")
	}
	if err != nil {
		windows.CloseHandle(windows.Handle(handle))
		return nil, err
	}
	return os.NewFile(handle, path), nil
}

func localFileFlags(handle windows.Handle, directory bool) (uint32, bool, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return 0, false, fmt.Errorf("read file attributes: %w", err)
	}
	if (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory || info.FileAttributes&recallAttributes != 0 {
		return 0, false, nil
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return 0, true, nil
	}
	var reparse struct{ attributes, tag uint32 }
	err := windows.GetFileInformationByHandleEx(handle, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&reparse)), uint32(unsafe.Sizeof(reparse)))
	if err != nil {
		return 0, false, fmt.Errorf("read reparse tag: %w", err)
	}
	// Windows uses bits 12–15 to distinguish variants of the cloud reparse tag.
	const cloudTag = 0x9000001a
	return windows.FILE_FLAG_OPEN_NO_RECALL, reparse.tag&^0xf000 == cloudTag && reparse.attributes&recallAttributes == 0, nil
}
