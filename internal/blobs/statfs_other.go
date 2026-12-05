//go:build !linux && !darwin

package blobs

func freeBytes(string) int64 { return -1 }
