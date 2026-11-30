//go:build !windows

package config

// lock is a no-op: only one instance shares a settings file elsewhere.
func lock(string) (unlock func()) { return func() {} }
