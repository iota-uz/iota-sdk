//go:build unix

package persistence

import "syscall"

const openNoFollow = syscall.O_NOFOLLOW
