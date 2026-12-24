//go:build !darwin

package main

const hasNativeWindow = false

func runNativeWindow(*App, string) error { return nil }
