// Copyright (c) 2026 The SLUG developers. ISC license.

// Package winat is the Windows counterpart of the descriptor-relative unix
// calls (openat, fstatat, linkat, renameat, unlinkat, mkdirat, flock and the
// owner-only mode checks) that SLUG's private on-disk stores are built on.
// Every name is one component opened relative to an
// already-open directory handle
// (NtCreateFile with OBJECT_ATTRIBUTES.RootDirectory), so a renamed or
// substituted ancestor is never re-resolved, and a name-surrogate reparse
// point (symbolic link, junction, mount point) is never followed: the
// Windows meaning of O_NOFOLLOW. Files and directories it creates carry an
// explicit protected DACL (this user, SYSTEM, Administrators): the Windows
// meaning of mode 0600/0700.
//
// Its code is compiled only on Windows; unix builds keep their unix code and
// never import it (this file only keeps the package non-empty elsewhere).
package winat
