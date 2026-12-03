//go:build windows

package main

// Windows' Path is the user's environment (pathenv): no shell start files.
func addRC(string, string) ([]string, error) { return nil, nil }

func removeRC(string) []string { return nil }
