package main

import "syscall"

// osName reads the version from the kernel's table: no program is started.
func osName() string {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return systemName(v)
}
