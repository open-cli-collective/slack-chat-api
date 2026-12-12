// Package filelock is an exclusive advisory lock on a file across
// processes: flock on Unix, LockFileEx on Windows. The OS releases it when
// the holder exits, so a crashed process never leaves a file locked.
package filelock
