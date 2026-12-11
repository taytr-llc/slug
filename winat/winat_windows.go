// Copyright (c) 2026 The SLUG developers. ISC license.

//go:build windows

package winat

import (
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ErrName: a relative name must be exactly one component (no separator, no
// drive or alternate-data-stream colon, not "." or "..").
var ErrName = errors.New("winat: not a single path component")

// ErrReparse is syscall.ELOOP, the error unix O_NOFOLLOW gives for a link.
var ErrReparse error = syscall.ELOOP

const (
	statusReparsePointEncountered windows.NTStatus = 0xC000050B
	fileLinkInformation                            = 11 // FILE_INFORMATION_CLASS (x/sys's FileLinkInformation is the _EX value)
	fileRenameInformation                          = 10
	fileRenameInformationEx                        = 65
	fileDispositionInformation                     = 13
	fileDispositionInformationEx                   = 64
	nameSurrogate                                  = 0x20000000 // IsReparseTagNameSurrogate
	shareAll                                       = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	dirAccess                                      = windows.FILE_LIST_DIRECTORY | windows.FILE_TRAVERSE | windows.FILE_READ_ATTRIBUTES | windows.READ_CONTROL | windows.SYNCHRONIZE
)

// Info is what GetFileInformationByHandle reports about one open file.
type Info struct {
	Volume     uint32 // volume serial number
	Index      uint64 // file index (NTFS: the MFT reference)
	Size       int64
	LastWrite  int64 // FILETIME: 100 ns intervals since 1601-01-01 UTC
	Attributes uint32
	ReparseTag uint32 // only when FILE_ATTRIBUTE_REPARSE_POINT is set
	Links      uint32
}

// Surrogate reports a name-surrogate reparse point (symbolic link, junction,
// mount point): an entry that redirects to another name. Other reparse
// points (OneDrive/cloud placeholders, deduplicated files) are the file.
func (i Info) Surrogate() bool {
	return i.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 && i.ReparseTag&nameSurrogate != 0
}

// Dir reports a directory that is not a redirecting reparse point.
func (i Info) Dir() bool {
	return i.Attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 && !i.Surrogate()
}

// Regular reports a plain file: not a directory, device or redirecting
// reparse point.
func (i Info) Regular() bool {
	return i.Attributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_DEVICE) == 0 && !i.Surrogate()
}

// ModifiedNS is LastWrite as decimal nanoseconds since the Unix epoch.
func (i Info) ModifiedNS() string {
	n := new(big.Int).Sub(big.NewInt(i.LastWrite), big.NewInt(116444736000000000))
	return n.Mul(n, big.NewInt(100)).String()
}

func statHandle(h windows.Handle) (Info, error) {
	var d windows.ByHandleFileInformation
	if e := windows.GetFileInformationByHandle(h, &d); e != nil {
		return Info{}, e
	}
	i := Info{
		Volume:     d.VolumeSerialNumber,
		Index:      uint64(d.FileIndexHigh)<<32 | uint64(d.FileIndexLow),
		Size:       int64(d.FileSizeHigh)<<32 | int64(d.FileSizeLow),
		LastWrite:  int64(d.LastWriteTime.HighDateTime)<<32 | int64(d.LastWriteTime.LowDateTime),
		Attributes: d.FileAttributes,
		Links:      d.NumberOfLinks,
	}
	if i.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		var t struct{ Attributes, ReparseTag uint32 }
		if e := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&t)), uint32(unsafe.Sizeof(t))); e != nil {
			return Info{}, e
		}
		i.ReparseTag = t.ReparseTag
	}
	return i, nil
}

// Stat describes an open file or directory (fstat).
func Stat(f *os.File) (Info, error) {
	i, e := statHandle(windows.Handle(f.Fd()))
	runtime.KeepAlive(f)
	return i, e
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 255 && !strings.ContainsAny(name, "\\/:\x00")
}

func ntError(e error) error {
	if s, ok := e.(windows.NTStatus); ok {
		if s == statusReparsePointEncountered {
			return ErrReparse
		}
		// STATUS_OBJECT_NAME_NOT_FOUND -> ERROR_FILE_NOT_FOUND (os.IsNotExist),
		// STATUS_OBJECT_NAME_COLLISION -> ERROR_ALREADY_EXISTS (os.IsExist).
		return s.Errno()
	}
	return e
}

// ntOpen is openat: NtCreateFile of one component relative to dir. Every
// handle shares read, write and delete like a unix descriptor (no handle
// here blocks another rename or unlink) and is synchronous.
func ntOpen(dir *os.File, name string, access, disposition, options uint32, sd *windows.SECURITY_DESCRIPTOR) (windows.Handle, error) {
	if dir == nil || !validName(name) {
		return windows.InvalidHandle, ErrName
	}
	u, e := windows.NewNTUnicodeString(name)
	if e != nil {
		return windows.InvalidHandle, ErrName
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(dir.Fd()), ObjectName: u, Attributes: windows.OBJ_CASE_INSENSITIVE, SecurityDescriptor: sd}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var h windows.Handle
	var iosb windows.IO_STATUS_BLOCK
	e = windows.NtCreateFile(&h, access|windows.SYNCHRONIZE, &oa, &iosb, nil, windows.FILE_ATTRIBUTE_NORMAL, shareAll, disposition, options|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	runtime.KeepAlive(dir)
	runtime.KeepAlive(u)
	if e != nil {
		return windows.InvalidHandle, ntError(e)
	}
	return h, nil
}

// openEntry opens an existing name without following a name-surrogate
// reparse point (ErrReparse). A non-surrogate reparse point (a cloud
// placeholder) is opened again through its filter, and must be the same
// file, so its data reads as the user sees it.
func openEntry(dir *os.File, name string, access, options uint32) (windows.Handle, error) {
	h, e := ntOpen(dir, name, access, windows.FILE_OPEN, options|windows.FILE_OPEN_REPARSE_POINT, nil)
	if e != nil {
		return h, e
	}
	i, e := statHandle(h)
	if e != nil || i.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		if e != nil {
			windows.CloseHandle(h)
			return windows.InvalidHandle, e
		}
		return h, nil
	}
	windows.CloseHandle(h)
	if i.Surrogate() {
		return windows.InvalidHandle, ErrReparse
	}
	h, e = ntOpen(dir, name, access, windows.FILE_OPEN, options, nil)
	if e != nil {
		return h, e
	}
	if j, e := statHandle(h); e != nil || j.Volume != i.Volume || j.Index != i.Index || j.Surrogate() {
		windows.CloseHandle(h)
		return windows.InvalidHandle, ErrReparse
	}
	return h, nil
}

// Lstat describes the entry name in dir itself (fstatat AT_SYMLINK_NOFOLLOW):
// a link is reported as the link, never its target.
func Lstat(dir *os.File, name string) (Info, error) {
	h, e := ntOpen(dir, name, windows.FILE_READ_ATTRIBUTES, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT, nil)
	if e != nil {
		return Info{}, e
	}
	defer windows.CloseHandle(h)
	return statHandle(h)
}

// LstatOwnerOnly is Lstat plus OwnerOnly of the same entry (one handle).
func LstatOwnerOnly(dir *os.File, name string) (Info, bool, error) {
	h, e := ntOpen(dir, name, windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT, nil)
	if e != nil {
		return Info{}, false, e
	}
	defer windows.CloseHandle(h)
	i, e := statHandle(h)
	if e != nil {
		return Info{}, false, e
	}
	return i, ownerOnly(h), nil
}

// File open modes.
const (
	Read            = iota // an existing file, read only
	ReadWrite              // an existing file
	CreateExclusive        // a new file (FILE_CREATE: never an existing entry or link), owner-only DACL
	OpenOrCreate           // CreateExclusive, or else the existing file read-write
)

// OpenFile opens one file in dir (openat with O_NOFOLLOW). A created file
// gets the owner-only DACL, and its last-write time is fixed at creation
// for the life of this handle (SetFileTime -1): NTFS may otherwise move it
// when the handle is closed, and the pinned stores compare a stamp taken
// before close with one taken after.
func OpenFile(dir *os.File, name string, mode int) (*os.File, error) {
	const rw = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE
	var h windows.Handle
	var e error
	switch mode {
	case Read:
		h, e = openEntry(dir, name, windows.FILE_GENERIC_READ, windows.FILE_NON_DIRECTORY_FILE)
	case ReadWrite:
		h, e = openEntry(dir, name, rw, windows.FILE_NON_DIRECTORY_FILE)
	case CreateExclusive, OpenOrCreate:
		sd, se := privateSD(false)
		if se != nil {
			return nil, se
		}
		h, e = ntOpen(dir, name, rw, windows.FILE_CREATE, windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT, sd)
		if e == nil {
			never := windows.Filetime{LowDateTime: 0xFFFFFFFF, HighDateTime: 0xFFFFFFFF}
			if e = windows.SetFileTime(h, nil, nil, &never); e != nil {
				windows.CloseHandle(h)
				return nil, e
			}
		} else if mode == OpenOrCreate && os.IsExist(e) {
			h, e = openEntry(dir, name, rw, windows.FILE_NON_DIRECTORY_FILE)
		}
	default:
		return nil, ErrName
	}
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(h), name), nil
}

// OpenDir opens the directory name in dir (openat O_DIRECTORY|O_NOFOLLOW).
func OpenDir(dir *os.File, name string) (*os.File, error) {
	h, e := openEntry(dir, name, dirAccess, windows.FILE_DIRECTORY_FILE)
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(h), name), nil
}

// Split returns an absolute path's volume root (`C:\`, `\\server\share\`)
// and its components below it.
func Split(path string) (string, []string, bool) {
	vol := filepath.VolumeName(path)
	rest := path[len(vol):]
	if vol == "" || !strings.HasPrefix(rest, `\`) {
		return "", nil, false
	}
	var parts []string
	for _, p := range strings.Split(rest[1:], `\`) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return vol + `\`, parts, true
}

// OpenRoot opens a volume root returned by Split, as a directory handle the
// relative calls start from.
func OpenRoot(root string) (*os.File, error) {
	p, e := windows.UTF16PtrFromString(root)
	if e != nil {
		return nil, ErrName
	}
	h, e := windows.CreateFile(p, dirAccess, shareAll, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return nil, e
	}
	if i, e := statHandle(h); e != nil || !i.Dir() {
		windows.CloseHandle(h)
		return nil, errors.Join(ErrReparse, e)
	}
	return os.NewFile(uintptr(h), root), nil
}

// Mkdir creates the directory name in dir (mkdirat 0700): owner-only DACL,
// inherited by what is created inside it.
func Mkdir(dir *os.File, name string) error {
	sd, e := privateSD(true)
	if e != nil {
		return e
	}
	h, e := ntOpen(dir, name, windows.FILE_LIST_DIRECTORY, windows.FILE_CREATE, windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT, sd)
	if e != nil {
		return e
	}
	return windows.CloseHandle(h)
}

type nameInformation struct {
	Flags          uint32 // ReplaceIfExists (BOOLEAN) or the _EX classes' flags
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [windows.MAX_PATH]uint16
}

func newNameInformation(dir *os.File, name string, flags uint32) (*nameInformation, error) {
	p, e := windows.UTF16FromString(name)
	if e != nil || !validName(name) || len(p) > windows.MAX_PATH {
		return nil, ErrName
	}
	n := &nameInformation{Flags: flags, RootDirectory: windows.Handle(dir.Fd()), FileNameLength: uint32((len(p) - 1) * 2)}
	copy(n.FileName[:], p)
	return n, nil
}

func setInformation(h windows.Handle, p unsafe.Pointer, size uintptr, class uint32) error {
	var iosb windows.IO_STATUS_BLOCK
	return windows.NtSetInformationFile(h, &iosb, (*byte)(p), uint32(size), class)
}

func unsupported(e error) bool {
	return e == windows.STATUS_INVALID_INFO_CLASS || e == windows.STATUS_INVALID_PARAMETER || e == windows.STATUS_NOT_SUPPORTED
}

// Link adds the hard link name for old, both in dir (linkat): an existing
// name is never replaced (os.IsExist).
func Link(dir *os.File, old, name string) error {
	h, e := ntOpen(dir, old, windows.FILE_WRITE_ATTRIBUTES, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT, nil)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	n, e := newNameInformation(dir, name, 0)
	if e != nil {
		return e
	}
	e = setInformation(h, unsafe.Pointer(n), unsafe.Sizeof(*n), fileLinkInformation)
	runtime.KeepAlive(dir)
	if e != nil {
		return ntError(e)
	}
	return nil
}

// Rename moves old to name within dir, replacing name (renameat). POSIX
// semantics (Windows 10 1607+ on NTFS/ReFS) let it replace a file that is
// still open elsewhere, as on unix; the plain replace is the fallback.
func Rename(dir *os.File, old, name string) error {
	h, e := ntOpen(dir, old, windows.DELETE, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT, nil)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	n, e := newNameInformation(dir, name, windows.FILE_RENAME_REPLACE_IF_EXISTS|windows.FILE_RENAME_POSIX_SEMANTICS)
	if e != nil {
		return e
	}
	e = setInformation(h, unsafe.Pointer(n), unsafe.Sizeof(*n), fileRenameInformationEx)
	if unsupported(e) {
		n.Flags = 1 // ReplaceIfExists
		e = setInformation(h, unsafe.Pointer(n), unsafe.Sizeof(*n), fileRenameInformation)
	}
	runtime.KeepAlive(dir)
	if e != nil {
		return ntError(e)
	}
	return nil
}

// Remove unlinks the file name in dir (unlinkat; a directory is refused).
// POSIX semantics remove the name at once even while another handle is
// open, as on unix; the delete-on-last-close disposition is the fallback.
func Remove(dir *os.File, name string) error {
	h, e := ntOpen(dir, name, windows.DELETE|windows.FILE_READ_ATTRIBUTES, windows.FILE_OPEN, windows.FILE_OPEN_REPARSE_POINT|windows.FILE_NON_DIRECTORY_FILE, nil)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	flags := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS | windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE)
	e = setInformation(h, unsafe.Pointer(&flags), unsafe.Sizeof(flags), fileDispositionInformationEx)
	if unsupported(e) {
		flags = windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS
		e = setInformation(h, unsafe.Pointer(&flags), unsafe.Sizeof(flags), fileDispositionInformationEx)
	}
	if unsupported(e) {
		del := uint8(1) // FILE_DISPOSITION_INFORMATION.DeleteFile
		e = setInformation(h, unsafe.Pointer(&del), unsafe.Sizeof(del), fileDispositionInformation)
	}
	if e != nil {
		return ntError(e)
	}
	return nil
}

// SyncDir: Windows has no directory fsync (FlushFileBuffers on a directory
// handle is "Access is denied"); NTFS journals directory metadata itself.
// The handle must still be a directory.
func SyncDir(f *os.File) error {
	i, e := Stat(f)
	if e != nil {
		return e
	}
	if !i.Dir() {
		return errors.New("winat: not a directory")
	}
	return nil
}

// Lock takes an exclusive, non-blocking lock on f (flock LOCK_EX|LOCK_NB):
// LockFileEx over the whole range, held until f is closed. Like flock it
// conflicts with every other handle, in this process or another.
func Lock(f *os.File) error {
	var o windows.Overlapped
	e := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 0xFFFFFFFF, 0xFFFFFFFF, &o)
	runtime.KeepAlive(f)
	return e
}

// Well-known principals that may hold access to an owner-only entry
// besides the current user: they can read everything on the machine anyway
// (the unix counterpart is root). Same set as desktop/internal/userfs.
var trustedSIDs = []windows.WELL_KNOWN_SID_TYPE{
	windows.WinLocalSystemSid,           // S-1-5-18 SYSTEM
	windows.WinBuiltinAdministratorsSid, // S-1-5-32-544
	windows.WinCreatorOwnerRightsSid,    // S-1-3-4 OWNER RIGHTS
}

var (
	userOnce sync.Once
	userSID  *windows.SID
	trusted  []*windows.SID
	sdFile   *windows.SECURITY_DESCRIPTOR
	sdDir    *windows.SECURITY_DESCRIPTOR
	sdErr    error
)

func principals() {
	userOnce.Do(func() {
		if t, e := windows.OpenCurrentProcessToken(); e == nil {
			if u, e := t.GetTokenUser(); e == nil {
				userSID, _ = u.User.Sid.Copy()
			}
			t.Close()
		}
		for _, w := range trustedSIDs {
			if s, e := windows.CreateWellKnownSid(w); e == nil {
				trusted = append(trusted, s)
			}
		}
		if userSID == nil {
			sdErr = errors.New("winat: no user SID")
			return
		}
		u := userSID.String()
		if sdFile, sdErr = windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + u + ")(A;;FA;;;SY)(A;;FA;;;BA)"); sdErr == nil {
			sdDir, sdErr = windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + u + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
		}
	})
}

// privateSD is the protected owner-only DACL a created file or directory
// gets: full control for this user, SYSTEM and Administrators, nothing
// inherited from the parent (a directory passes it on to its children).
func privateSD(dir bool) (*windows.SECURITY_DESCRIPTOR, error) {
	principals()
	if sdErr != nil {
		return nil, sdErr
	}
	if dir {
		return sdDir, nil
	}
	return sdFile, nil
}

func isTrusted(s *windows.SID) bool {
	principals()
	if userSID != nil && windows.EqualSid(s, userSID) {
		return true
	}
	for _, t := range trusted {
		if windows.EqualSid(s, t) {
			return true
		}
	}
	return false
}

// ownerOnly is the Windows counterpart of mode 0600/0700 with this uid,
// read from the handle (never re-resolving a name): the owner is this user,
// SYSTEM or Administrators, and every allow entry of the DACL that applies
// to the object names only them or OWNER RIGHTS. A NULL or missing DACL
// (everyone) and any allow entry of another type (object, callback,
// conditional) are refused. Same rule as desktop/internal/userfs.Private.
func ownerOnly(h windows.Handle) bool {
	sd, e := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if e != nil {
		return false
	}
	owner, _, e := sd.Owner()
	if e != nil || owner == nil || !isTrusted(owner) {
		return false
	}
	dacl, _, e := sd.DACL()
	if e != nil || dacl == nil {
		return false
	}
	const allowed, denied, inheritOnly = 0, 1, 0x08
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil || ace == nil {
			return false
		}
		if ace.Header.AceFlags&inheritOnly != 0 || ace.Header.AceType == denied {
			continue
		}
		if ace.Header.AceType != allowed {
			return false
		}
		if ace.Mask != 0 && !isTrusted((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return false
		}
	}
	return true
}

// OwnerOnly reports whether the open file or directory is private to this
// user (see ownerOnly). The handle needs READ_CONTROL, which every handle
// from this package has except Lstat's.
func OwnerOnly(f *os.File) bool {
	ok := ownerOnly(windows.Handle(f.Fd()))
	runtime.KeepAlive(f)
	return ok
}
