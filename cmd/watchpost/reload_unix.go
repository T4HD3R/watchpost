//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

func watchReload(c chan os.Signal) { signal.Notify(c, syscall.SIGHUP) }
