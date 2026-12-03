package main

import (
	"errors"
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
	allowed, err := isLocalFile(windows.Handle(file.Fd()), entry.IsDir())
	return !allowed, err
}

func openSource(root *os.Root, path string) (*os.File, error) {
	file, err := root.OpenFile(path, os.O_RDONLY|windows.O_FILE_FLAG_OPEN_REPARSE_POINT|windows.O_FILE_FLAG_OPEN_NO_RECALL, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	allowed, err := isLocalFile(windows.Handle(file.Fd()), false)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errors.New("the source is no longer a local file")
	}
	// Reopen the same file with read-only sharing while hashing and uploading.
	handle, _, err := reopenFile.Call(file.Fd(), windows.GENERIC_READ, windows.FILE_SHARE_READ, windows.FILE_FLAG_OPEN_NO_RECALL)
	if windows.Handle(handle) == windows.InvalidHandle {
		return nil, err
	}
	allowed, err = isLocalFile(windows.Handle(handle), false)
	if err == nil && !allowed {
		err = errors.New("the source is no longer a local file")
	}
	if err != nil {
		windows.CloseHandle(windows.Handle(handle))
		return nil, err
	}
	return os.NewFile(handle, path), nil
}

func isLocalFile(handle windows.Handle, directory bool) (bool, error) {
	var info struct{ attributes, tag uint32 }
	err := windows.GetFileInformationByHandleEx(handle, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		return false, err
	}
	if (info.attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory || info.attributes&recallAttributes != 0 {
		return false, nil
	}
	// Windows uses bits 12–15 to distinguish variants of the cloud reparse tag.
	const cloudTag = 0x9000001a
	return info.attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || info.tag&^0xf000 == cloudTag, nil
}
