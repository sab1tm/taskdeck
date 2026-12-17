package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func panelFile(dir, path string) string {
	return filepath.Join(dir, "panels", fmt.Sprintf("%x.lock", sha256.Sum256([]byte(path))))
}

// Each open panel holds a shared lock. The OS releases it even on abrupt exit.
func registerPanel(dir, path string) (*os.File, error) {
	name := panelFile(dir, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func active(dir, path string) (bool, error) {
	f, err := os.Open(panelFile(dir, path))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}
