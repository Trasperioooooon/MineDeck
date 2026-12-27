//go:build !darwin

package main

func macFallback(string, bool) {}
func macFatal(string)          {}
