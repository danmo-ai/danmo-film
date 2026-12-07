package jsonl

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func newID(prefix string, n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return prefix + time.Now().UTC().Format("20060102150405.000000000")
	}
	return prefix + hex.EncodeToString(buf)
}

func nowLocal() string {
	return time.Now().Format(time.RFC3339Nano)
}
