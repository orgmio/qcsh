//go:build !cgo && (linux || darwin)

package auth

const pamAvailable = false

func systemLogin(string, string, []byte) error { return denied }

func keyAccount(string, string) error { return denied }
