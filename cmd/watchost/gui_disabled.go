//go:build !windows || !gui

package main

const hasDesktop = false

func runDesktop() int { return 2 }
