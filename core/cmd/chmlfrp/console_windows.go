//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleOutput = kernel32.NewProc("SetConsoleOutputCP")
	procSetConsoleInput  = kernel32.NewProc("SetConsoleCP")
	user32               = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
)

// initConsole switches the console code pages to UTF-8 so Chinese text renders
// correctly in cmd.exe / Windows Terminal when the program is double-clicked.
func initConsole() {
	_, _, _ = procSetConsoleOutput.Call(65001)
	_, _, _ = procSetConsoleInput.Call(65001)
}

// showStartupError shows a blocking native message box so a fatal startup error
// is visible even when the console window closes immediately.
func showStartupError(title, text string) {
	t, err1 := syscall.UTF16PtrFromString(title)
	m, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return
	}
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}
