//go:build !darwin

package main

// osName: Reel runs on macOS only; elsewhere the report says unknown.
func osName() string { return "" }
