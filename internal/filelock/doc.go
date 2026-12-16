// Package filelock is an exclusive advisory lock on a file across
// processes: flock on Unix, LockFileEx on Windows. The OS releases it when
// the holder exits, so a crashed process never leaves a file locked.
package filelock

import (
	"errors"
	"time"
)

// ErrBusy is TryLock's and LockWithin's answer when another holder has the
// lock.
var ErrBusy = errors.New("held by another process")

// pollEvery is how often LockWithin tries again.
const pollEvery = 20 * time.Millisecond

// LockWithin takes the lock, waiting at most wait for another holder to let
// go; ErrBusy when it does not.
func LockWithin(path string, wait time.Duration) (unlock func(), err error) {
	deadline := time.Now().Add(wait)
	for {
		unlock, err := TryLock(path)
		if !errors.Is(err, ErrBusy) || !time.Now().Before(deadline) {
			return unlock, err
		}
		time.Sleep(min(pollEvery, time.Until(deadline)))
	}
}
