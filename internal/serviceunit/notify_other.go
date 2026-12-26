//go:build !linux

package serviceunit

import "context"

func Notify(string) error                                  { return nil }
func Reloading() error                                     { return nil }
func Watchdog(context.Context, func(context.Context) bool) {}
